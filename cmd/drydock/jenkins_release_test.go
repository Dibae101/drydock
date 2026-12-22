package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRegisteredReleaseRequiresOneUseTargetBoundApproval(t *testing.T) {
	mux := http.NewServeMux()
	calls := 0
	changed := false
	valid := releaseRequest{Target: "server", Profile: strings.Repeat("a", 64), Auth: "agent", Repo: releaseRepo, Revision: releaseRevision}
	registerJenkinsRelease(mux, func(in releaseRequest) (string, error) {
		if changed || in != valid {
			return "", errors.New("target not registered")
		}
		return "deploy@fixture", nil
	}, func(ctx context.Context, target, script, scope, auth string) (commandOutput, error) {
		calls++
		if target != valid.Target || script != registeredReleaseScript || scope != valid.Profile || auth != valid.Auth {
			t.Fatal("unexpected release dispatch")
		}
		ctx.Value(terminalEmitterKey{}).(func(string))("queued release")
		return commandOutput{Status: "completed"}, nil
	})
	send := func(path, origin string, in releaseRequest) *httptest.ResponseRecorder {
		data, err := json.Marshal(in)
		if err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequest("POST", "http://127.0.0.1:8765/api/release/"+path, bytes.NewReader(data))
		r.Header.Set("X-Drydock-Conversation", "1")
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Origin", origin)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		return w
	}
	const local = "http://127.0.0.1:8765"
	if send("plan", "https://outside.example", valid).Code != 403 || send("run", local, valid).Code != 409 {
		t.Fatal("unapproved request succeeded")
	}
	approve := func() releaseRequest {
		w := send("plan", local, valid)
		if w.Code != 200 {
			t.Fatalf("plan: %d %s", w.Code, w.Body.String())
		}
		var plan map[string]string
		if err := json.Unmarshal(w.Body.Bytes(), &plan); err != nil {
			t.Fatal(err)
		}
		in := valid
		in.Ticket = plan["Ticket"]
		return in
	}
	in := approve()
	wrong := in
	wrong.Profile = strings.Repeat("b", 64)
	if send("run", local, wrong).Code != 409 || calls != 0 {
		t.Fatal("retargeted approval executed")
	}
	changed = true
	if send("run", local, in).Code != 409 || calls != 0 {
		t.Fatal("changed verification executed")
	}
	changed = false
	in = approve()
	w := send("run", local, in)
	if w.Code != 200 || calls != 1 || !strings.Contains(w.Body.String(), "queued release") || !strings.Contains(w.Body.String(), "completed") {
		t.Fatalf("missing real stream: %s", w.Body.String())
	}
	if send("run", local, in).Code != 409 || calls != 1 {
		t.Fatal("approval replay executed")
	}
}

func TestReleaseRecipesAreIsolatedByProjectAndRevision(t *testing.T) {
	komi, ok := releaseRecipeFor(releaseRequest{Repo: releaseRepo, Revision: releaseRevision})
	if !ok {
		t.Fatal("missing KomicKart recipe")
	}
	steps, ok := releaseRecipeFor(releaseRequest{Repo: simpleStepsRepo, Revision: simpleStepsRevision})
	if !ok {
		t.Fatal("missing Simple Steps recipe")
	}
	if komi.Job == steps.Job || komi.Binding == steps.Binding || komi.Script == steps.Script {
		t.Fatal("release recipes share a project-specific execution identity")
	}
	for _, bad := range []releaseRequest{
		{Repo: simpleStepsRepo, Revision: releaseRevision},
		{Repo: releaseRepo, Revision: simpleStepsRevision},
		{Repo: "example/java-project", Revision: simpleStepsRevision},
	} {
		if _, ok := releaseRecipeFor(bad); ok {
			t.Fatal("a mismatched or unregistered recipe was allowed to deploy")
		}
	}
}
