package servicerelease

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"regexp"
	"sync"
)

var sourceCommit = regexp.MustCompile("^[a-f0-9]{40}$")
var sourceRepo = regexp.MustCompile("^[a-zA-Z0-9_.-]{1,100}/[a-zA-Z0-9_.-]{1,100}$")

// PrivateIntent is a server-installed, operator-reviewed release binding.
// The adapter compares the whole value rather than trusting a client plan.
type PrivateIntent struct {
	Repo, Revision, Image string
	Plan                  Plan
	Reviewed              Snapshot
}

func ValidPrivateIntent(in PrivateIntent) bool {
	p := in.Plan
	return sourceRepo.MatchString(in.Repo) && sourceCommit.MatchString(in.Revision) && digest.MatchString(in.Image) &&
		serviceID.MatchString(p.Service) && attemptID.MatchString(p.Attempt) && digest.MatchString(p.Previous) && digest.MatchString(p.Candidate) && p.Previous != p.Candidate &&
		in.Reviewed.Digest == p.Previous && in.Reviewed.Generation > 0
}

// PrivateControl is only for an operator-owned Unix socket. It provides no
// authentication on its own; never attach it to a TCP or public listener.
func PrivateControl(intent PrivateIntent, current func() Snapshot, run func(context.Context, PrivateIntent) (Result, error)) http.Handler {
	mux := http.NewServeMux()
	var mu sync.Mutex
	used := false
	write := func(w http.ResponseWriter, v any) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		_ = json.NewEncoder(w).Encode(v)
	}
	ready := func() bool {
		return ValidPrivateIntent(intent) && run != nil && current != nil && !used && current() == intent.Reviewed
	}
	mux.HandleFunc("GET /status", func(w http.ResponseWriter, _ *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if !ready() {
			http.Error(w, "The exact private release is not ready.", 409)
			return
		}
		write(w, intent)
	})
	mux.HandleFunc("POST /apply", func(w http.ResponseWriter, r *http.Request) {
		var requested PrivateIntent
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
		decoder.DisallowUnknownFields()
		if decoder.Decode(&requested) != nil || decoder.Decode(new(any)) != io.EOF || requested != intent {
			http.Error(w, "Private release intent did not match.", 409)
			return
		}
		mu.Lock()
		if !ready() {
			mu.Unlock()
			http.Error(w, "The exact private release is not ready.", 409)
			return
		}
		used = true
		mu.Unlock()
		result, err := run(r.Context(), intent)
		if err != nil && result.State != "previous-verified" {
			result.State = "unverified"
		}
		write(w, result)
	})
	return mux
}
