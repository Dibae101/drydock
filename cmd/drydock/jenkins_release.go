package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"
)

var registeredReleaseScript = releaseBootstrapCommand("release_assets") + "[ $? -eq 0 ] || exit 1\nexec sudo -n -H -u drydock-ci /opt/drydock-komickart/chat-release"

const releaseRepo = "Dibae101/KomicKart"
const releaseRevision = "d02dc20268b4fdac9b06152f5d2e31670cee7aac"

const simpleStepsRepo = "Dibae101/Simple_Steps"
const simpleStepsRevision = "daae598ace61b2f11003b8bb3d5767693aa5e60e"

type releaseRecipe struct{ Repo, Revision, Job, Binding, Script string }

var localReleaseRecipes = map[string]releaseRecipe{
	strings.ToLower(releaseRepo): {releaseRepo, releaseRevision, "komickart", ".drydock/komickart-release.json", registeredReleaseScript},
	strings.ToLower(simpleStepsRepo): {simpleStepsRepo, simpleStepsRevision, "simple-steps", ".drydock/simple-steps-release.json",
		releaseBootstrapCommand("simple_steps_assets") + "[ $? -eq 0 ] || exit 1\nexec sudo -n -H -u drydock-steps-ci /opt/drydock-simple-steps/chat-release"},
}

func releaseRecipeFor(in releaseRequest) (releaseRecipe, bool) {
	recipe, ok := localReleaseRecipes[strings.ToLower(in.Repo)]
	return recipe, ok && recipe.Revision == in.Revision
}

type releaseRequest struct{ Target, Profile, Auth, Repo, Revision, Ticket string }
type releasePlan struct {
	request releaseRequest
	expires time.Time
	host    string
}
type releaseBinding struct {
	Host, User string
	Port       int
}

func readReleaseBinding(path string) (releaseBinding, error) {
	var b releaseBinding
	info, err := os.Lstat(path)
	if err != nil {
		return b, err
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 || info.Size() > 1024 {
		return b, errors.New("invalid release registration")
	}
	file, err := os.ReadFile(path)
	if err != nil {
		return b, err
	}
	err = json.Unmarshal(file, &b)
	if err != nil || !validSSHAddress(b.Host) || b.User == "" || b.Port < 1 || b.Port > 65535 {
		return b, errors.New("invalid release registration")
	}
	return b, nil
}

func validateRegisteredRelease(in releaseRequest) (string, error) {
	recipe, registered := releaseRecipeFor(in)
	if !registered {
		return "", errors.New("This GitHub revision has no approved release recipe. Source review and planning are still available.")
	}
	if !isSSHTarget(in.Target) || !profileScopePattern.MatchString(in.Profile) {
		return "", errors.New("Verify the registered Linux target first.")
	}
	b, err := readReleaseBinding(recipe.Binding)
	if err != nil {
		return "", errors.New("This workspace has no Linux target registered for this release.")
	}
	p, ok, err := loadSSHProfile(in.Target)
	if err != nil || !ok || !terminalProfileMatches(p, in.Target, in.Profile, in.Auth) || p.Host != b.Host || p.User != b.User || p.Port != b.Port {
		return "", errors.New("Verify the registered SSH profile before running this release.")
	}
	return p.User + "@" + p.label(), nil
}

func registerJenkinsRelease(mux *http.ServeMux, validate func(releaseRequest) (string, error), execute func(context.Context, string, string, string, string) (commandOutput, error)) {
	var mu sync.Mutex
	var currentTicket string
	var plan releasePlan
	running := make(chan struct{}, 1)
	parse := func(w http.ResponseWriter, r *http.Request, in *releaseRequest) bool {
		if !dockerLocalOrigin(r) {
			http.Error(w, "Open the local workspace.", http.StatusForbidden)
			return false
		}
		return decodeLocalJSON(w, r, in)
	}
	mux.HandleFunc("POST /api/release/plan", func(w http.ResponseWriter, r *http.Request) {
		var in releaseRequest
		if !parse(w, r, &in) {
			return
		}
		if in.Ticket != "" {
			http.Error(w, "Invalid approval request.", 400)
			return
		}
		recipe, ok := releaseRecipeFor(in)
		if !ok {
			http.Error(w, "This GitHub revision has no approved release recipe.", 409)
			return
		}
		host, err := validate(in)
		if err != nil {
			http.Error(w, err.Error(), 409)
			return
		}
		var token [24]byte
		if _, err := rand.Read(token[:]); err != nil {
			http.Error(w, "Could not prepare approval.", 500)
			return
		}
		ticket := hex.EncodeToString(token[:])
		mu.Lock()
		currentTicket = ticket
		plan = releasePlan{in, time.Now().Add(2 * time.Minute), host}
		mu.Unlock()
		conversationJSON(w, map[string]string{"Ticket": ticket, "Host": host, "Repo": recipe.Repo, "Revision": recipe.Revision, "Job": recipe.Job})
	})
	mux.HandleFunc("POST /api/release/run", func(w http.ResponseWriter, r *http.Request) {
		var in releaseRequest
		if !parse(w, r, &in) {
			return
		}
		ticket := in.Ticket
		in.Ticket = ""
		mu.Lock()
		pending := plan
		approved := ticket != "" && ticket == currentTicket && in == pending.request && time.Now().Before(pending.expires)
		if approved {
			currentTicket = ""
		}
		mu.Unlock()
		if !approved {
			http.Error(w, "Review the current release before retrying.", 409)
			return
		}
		recipe, ok := releaseRecipeFor(in)
		if !ok {
			http.Error(w, "The approved release recipe is unavailable.", 409)
			return
		}
		host, err := validate(in)
		if err != nil || host != pending.host {
			http.Error(w, "The verified target changed. Review again.", 409)
			return
		}
		select {
		case running <- struct{}{}:
			defer func() { <-running }()
		default:
			http.Error(w, "A release is already running.", 429)
			return
		}
		f, ok := w.(http.Flusher)
		if !ok {
			http.Error(w, "Live progress is unavailable.", 503)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 5*time.Minute)
		defer cancel()
		_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(5*time.Minute + 5*time.Second))
		w.Header().Set("Content-Type", terminalStreamType)
		w.Header().Set("Cache-Control", "no-store")
		enc := json.NewEncoder(w)
		send := func(e terminalStreamEvent) {
			if enc.Encode(e) != nil {
				cancel()
				return
			}
			f.Flush()
		}
		line := "Connecting to the verified release server: " + host
		send(terminalStreamEvent{Line: &line})
		ctx = context.WithValue(ctx, terminalEmitterKey{}, func(line string) { send(terminalStreamEvent{Line: &line}) })
		result, err := execute(ctx, in.Target, recipe.Script, in.Profile, in.Auth)
		if err != nil {
			send(terminalStreamEvent{Error: "Release status unavailable. Check the Jenkins job before retrying."})
			return
		}
		send(terminalStreamEvent{Result: &result})
	})
}
