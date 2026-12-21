package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestDockerInstallOnlyAfterMatchingRehearsalAndSingleApproval(t *testing.T) {
	mux := http.NewServeMux()
	calls := make(chan bool, 2)
	binding := "fixture-binding"
	ready := false
	localPass := false
	registerDockerInstall(mux, dockerInstallDeps{
		func(string) ([]string, string, string, error) {
			return []string{"fixture"}, "ubuntu.example", binding, nil
		},
		func(_ context.Context, _ []string, script string, args ...string) (string, error) {
			switch script {
			case dockerPackageProbe:
				if ready {
					return "installed", nil
				}
				return "simulated\n3", nil
			case dockerVersionsScript:
				return "26.04\n29.1.3\n2.40.3", nil
			case dockerInstallScript:
				if strings.Join(args, " ") != "26.04 29.1.3 2.40.3" {
					t.Error(args)
				}
				ready = true
				calls <- true
				return "applied", nil
			default:
				t.Error("Unknown script")
				return "", nil
			}
		},
		func(_ context.Context, _ dockerSpec) error {
			if localPass {
				return nil
			}
			return context.DeadlineExceeded
		},
	})
	post := func(path, origin string, v any) (int, dockerInstallation) {
		body, _ := json.Marshal(v)
		r := localConversationRequest(path, string(body))
		r.Header.Set("Origin", origin)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		var p dockerInstallation
		_ = json.Unmarshal(w.Body.Bytes(), &p)
		return w.Code, p
	}
	origin := "http://127.0.0.1:8765"
	target := map[string]string{"target": "aws"}
	if code, _ := post("/api/docker/plan", "http://outside.example", target); code != 403 {
		t.Fatal(code)
	}
	if code, p := post("/api/docker/plan", origin, target); code != 200 || p.State != "blocked" || p.ID != "" {
		t.Fatal(code, p.State)
	}
	localPass = true
	_, plan := post("/api/docker/plan", origin, target)
	if plan.State != "awaiting-approval" || plan.ID == "" || len(plan.Packages) != 2 {
		t.Fatal(plan)
	}
	approve := map[string]string{"id": plan.ID, "digest": "bad", "host": plan.Host}
	if code, _ := post("/api/docker/approve", origin, approve); code != 409 {
		t.Fatal(code)
	}
	approve["digest"] = plan.Digest
	binding = "changed"
	if code, _ := post("/api/docker/approve", origin, approve); code != 409 {
		t.Fatal(code)
	}
	binding = "fixture-binding"
	if code, _ := post("/api/docker/approve", origin, approve); code != 202 {
		t.Fatal(code)
	}
	if code, _ := post("/api/docker/approve", origin, approve); code != 409 {
		t.Fatal(code)
	}
	select {
	case <-calls:
	case <-time.After(time.Second):
		t.Fatal("approved install didn't run")
	}
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		r := httptest.NewRequest("GET", origin+"/api/docker/install-status?id="+plan.ID, nil)
		r.Header.Set("X-Drydock-Conversation", "1")
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		var p dockerInstallation
		_ = json.Unmarshal(w.Body.Bytes(), &p)
		if p.State == "verified" {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("independent verification was not recorded")
}
