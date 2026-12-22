package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"regexp"
	"sync"
	"time"

	"drydock/internal/rehearsal"
)

const agentBatchImagesFile = ".drydock/agent-rehearsal-images.json"

var agentBatchImageID = regexp.MustCompile("^sha256:[0-9a-f]{64}$")

type agentBatchRequest struct {
	agentRunnerCheck
	Repo, Revision, Ticket string
}
type agentBatchImage struct{ Repo, Revision, Image, Profile string }
type agentBatchPending struct {
	request      agentBatchRequest
	prepared     rehearsal.Request
	registration rehearsal.DockerRegistration
	expires      time.Time
}

func loadAgentBatchImage(in agentBatchRequest) (string, error) {
	info, err := os.Lstat(agentBatchImagesFile)
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 || info.Size() > 16<<10 {
		return "", errors.New("No reviewed image is registered for this project revision.")
	}
	f, err := os.Open(agentBatchImagesFile)
	if err != nil {
		return "", errors.New("Could not read the reviewed image registration.")
	}
	defer f.Close()
	d := json.NewDecoder(io.LimitReader(f, (16<<10)+1))
	d.DisallowUnknownFields()
	var items []agentBatchImage
	if d.Decode(&items) != nil || d.Decode(new(any)) != io.EOF || len(items) > 24 {
		return "", errors.New("Invalid reviewed image registration.")
	}
	var image string
	for _, item := range items {
		if item.Repo == in.Repo && item.Revision == in.Revision && item.Profile == in.Profile {
			if image != "" || !agentBatchImageID.MatchString(item.Image) {
				return "", errors.New("Ambiguous or invalid reviewed image registration.")
			}
			image = item.Image
		}
	}
	if image == "" {
		return "", errors.New("No reviewed image is registered for this project revision and target.")
	}
	return image, nil
}
func registerAgentBatch(mux *http.ServeMux, verifySource func(agentBatchRequest) bool, loadRunner func(agentRunnerCheck) (rehearsal.DockerRegistration, error), loadImage func(agentBatchRequest) (string, error), execute agentRunnerExecute, record ...func(agentBatchRequest, rehearsal.Request, rehearsal.Invocation, rehearsal.BatchResult)) {
	var mu sync.Mutex
	pending := map[string]agentBatchPending{}
	slots := make(chan struct{}, 1)
	parse := func(w http.ResponseWriter, r *http.Request, in *agentBatchRequest) bool {
		if !dockerLocalOrigin(r) {
			http.Error(w, "Open the local workspace.", 403)
			return false
		}
		if !decodeLocalJSON(w, r, in) {
			return false
		}
		repo, ok := parsePublicRepo("https://github.com/" + in.Repo)
		if !ok || repo != in.Repo || !reviewRevision.MatchString(in.Revision) || !isSSHTarget(in.Target) || !profileScopePattern.MatchString(in.Profile) || (in.Auth != "agent" && in.Auth != "key") {
			http.Error(w, "Choose a reviewed GitHub revision and verified Linux target.", 400)
			return false
		}
		return true
	}
	mux.HandleFunc("POST /api/agent/rehearsal/preview", func(w http.ResponseWriter, r *http.Request) {
		var in agentBatchRequest
		if !parse(w, r, &in) {
			return
		}
		if in.Ticket != "" || !verifySource(in) {
			http.Error(w, "Review the same repository revision in this Chat first.", 409)
			return
		}
		reg, err := loadRunner(in.agentRunnerCheck)
		if err != nil || !rehearsal.ValidDockerRegistration(reg) {
			http.Error(w, "Verify the registered rehearsal runner first.", 409)
			return
		}
		image, err := loadImage(in)
		if err != nil || !agentBatchImageID.MatchString(image) {
			http.Error(w, "No reviewed image is registered for this project revision and target.", 409)
			return
		}
		var randBytes [44]byte
		if _, err = rand.Read(randBytes[:]); err != nil {
			http.Error(w, "Could not prepare rehearsal approval.", 500)
			return
		}
		id := hex.EncodeToString(randBytes[:32])
		runID := hex.EncodeToString(randBytes[32:])
		expires := time.Now().Add(3 * time.Minute)
		req := rehearsal.Request{Workspace: in.Repo, Revision: in.Revision, Target: in.Profile, Image: image, RunID: runID}
		mu.Lock()
		defer mu.Unlock()
		for key, v := range pending {
			if time.Now().After(v.expires) {
				delete(pending, key)
			}
		}
		if len(pending) >= 12 {
			http.Error(w, "Too many pending rehearsal approvals.", 429)
			return
		}
		pending[id] = agentBatchPending{in, req, reg, expires}
		destination := in.Target
		if p, found, err := loadSSHProfile(in.Target); err == nil && found && terminalProfileMatches(p, in.Target, in.Profile, in.Auth) {
			destination = p.User + "@" + p.label()
		}
		conversationJSON(w, struct {
			Ticket, Image, Destination string
			Expires                    time.Time
		}{id, image, destination, expires})
	})
	mux.HandleFunc("POST /api/agent/rehearsal/run", func(w http.ResponseWriter, r *http.Request) {
		var in agentBatchRequest
		if !parse(w, r, &in) {
			return
		}
		select {
		case slots <- struct{}{}:
			defer func() { <-slots }()
		default:
			http.Error(w, "A rehearsal is already running.", 429)
			return
		}
		ticket := in.Ticket
		in.Ticket = ""
		mu.Lock()
		p, ok := pending[ticket]
		delete(pending, ticket)
		mu.Unlock()
		if !ok || !time.Now().Before(p.expires) || p.request != in || !verifySource(in) {
			http.Error(w, "This rehearsal approval expired, was used, or no longer matches.", 409)
			return
		}
		reg, err := loadRunner(in.agentRunnerCheck)
		if err != nil || reg != p.registration {
			http.Error(w, "The registered runner changed.", 409)
			return
		}
		image, err := loadImage(in)
		if err != nil || image != p.prepared.Image {
			http.Error(w, "The registered image changed.", 409)
			return
		}
		_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(110 * time.Second))
		runtime := &agentBatchRuntime{registration: reg, binding: in.agentRunnerCheck, request: p.prepared, execute: execute}
		inv, result, err := rehearsal.RunBatch(r.Context(), runtime, p.prepared)
		status := "passed"
		if err != nil {
			status = "failed"
		} else if len(record) > 0 && record[0] != nil {
			record[0](in, p.prepared, inv, result)
		}
		conversationJSON(w, struct {
			Status                             string
			Started, TimedOut, CleanupVerified bool
			ExitCode                           int
		}{status, result.Started, result.TimedOut, result.CleanupVerified, result.ExitCode})
	})
}
func agentBatchSource(cache *agentEvidenceStore) func(agentBatchRequest) bool {
	return func(in agentBatchRequest) bool { return len(cache.get(in.Repo, in.Revision)) > 0 }
}
