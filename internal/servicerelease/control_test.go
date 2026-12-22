package servicerelease

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPrivateControlRejectsUnregisteredStaleAndReplay(t *testing.T) {
	p := Plan{Service: "fixture", Previous: "sha256:" + strings.Repeat("a", 64), Candidate: "sha256:" + strings.Repeat("b", 64), Attempt: strings.Repeat("c", 24)}
	snap := Snapshot{p.Previous, 1}
	intent := PrivateIntent{Repo: "fixture/service", Revision: strings.Repeat("d", 40), Image: "sha256:" + strings.Repeat("e", 64), Plan: p, Reviewed: snap}
	runs := 0
	h := PrivateControl(intent, func() Snapshot { return snap }, func(_ context.Context, got PrivateIntent) (Result, error) {
		if got != intent {
			t.Fatal("controller allowed a change to the registered intent")
		}
		runs++
		return Result{State: "verified", Previous: p.Previous, Candidate: p.Candidate}, nil
	})
	request := func(method, path string, v PrivateIntent) int {
		body, _ := json.Marshal(v)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(method, path, strings.NewReader(string(body))))
		return w.Code
	}
	if code := request("GET", "/status", intent); code != 200 || runs != 0 {
		t.Fatal("status unexpectedly ran a release")
	}
	changed := intent
	changed.Plan.Attempt = strings.Repeat("f", 24)
	if code := request("POST", "/apply", changed); code != 409 || runs != 0 {
		t.Fatal("unregistered attempt was accepted")
	}
	snap.Generation = 2
	if code := request("POST", "/apply", intent); code != 409 || runs != 0 {
		t.Fatal("stale route was accepted")
	}
	snap = intent.Reviewed
	if code := request("POST", "/apply", intent); code != 200 || runs != 1 {
		t.Fatalf("exact release %d %d", code, runs)
	}
	if code := request("POST", "/apply", intent); code != 409 || runs != 1 {
		t.Fatal("controller accepted release replay")
	}
}
