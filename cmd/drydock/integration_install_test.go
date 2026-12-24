package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestIntegrationInstallerBindsExactRecipeToMatchingApproval(t *testing.T) {
	mux := http.NewServeMux()
	var mutations atomic.Int32
	rehearsal := false
	binding := strings.Repeat("c", 64)
	var recipe string
	scopedCalls := 0
	expectedProfile := strings.Repeat("e", 64)
	registerIntegrationInstaller(mux, integrationInstallDeps{
		resolve: func(string) ([]string, string, string, error) { return nil, "integration.example", binding, nil },
		resolveScoped: func(target, profile, auth string) ([]string, string, string, error) {
			scopedCalls++
			if target != "aws" || profile != expectedProfile || auth != "agent" {
				return nil, "", "", context.Canceled
			}
			return nil, "integration.example", binding, nil
		},
		remote: func(_ context.Context, _ []string, script string, _ ...string) (string, error) {
			switch {
			case strings.Contains(script, "apt-cache policy"):
				return "26.04\n1:2.51.0-1", nil
			case strings.Contains(script, "sudo -n"):
				if script != recipe {
					t.Error("apply differs from reviewed code")
				}
				mutations.Add(1)
				return "applied", nil
			case strings.Contains(script, "dpkg-query"):
				return "installed 1:2.51.0-1", nil
			default:
				return "Inst git (1:2.51.0-1 Ubuntu:26.04 [amd64])\n", nil
			}
		},
		rehearse: func(_ context.Context, s integrationPackage) error {
			if s.transaction != "git 1:2.51.0-1" {
				t.Errorf("unexpected transaction %s", s.transaction)
			}
			if !rehearsal {
				return context.DeadlineExceeded
			}
			return nil
		},
	})
	origin := "http://127.0.0.1:8765"
	post := func(path string, v any) (int, integrationPlan) {
		data, _ := json.Marshal(v)
		r := localConversationRequest("/api/integrations/"+path, string(data))
		r.Header.Set("Origin", origin)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		var plan integrationPlan
		_ = json.Unmarshal(w.Body.Bytes(), &plan)
		return w.Code, plan
	}
	if _, p := post("plan", map[string]string{"target": "aws", "id": "pulumi"}); p.State != "blocked" || p.Recipe != "" {
		t.Fatal("guided tool gained installer")
	}
	if _, p := post("plan", map[string]string{"target": "aws", "id": "git"}); p.State != "blocked" || p.ID != "" || p.Recipe == "" {
		t.Fatal("failed rehearsal should keep review only")
	}
	rehearsal = true
	if _, p := post("plan", map[string]string{"target": "aws", "id": "git", "profile": strings.Repeat("f", 64), "auth": "agent"}); p.State != "blocked" || p.ID != "" || p.Recipe != "" {
		t.Fatal("profile mismatch acquired a plan", p)
	}
	_, p := post("plan", map[string]string{"target": "aws", "id": "git", "profile": expectedProfile, "auth": "agent"})
	if scopedCalls != 2 {
		t.Fatal("package plan bypassed profile resolution")
	}
	if p.State != "awaiting-approval" || p.Package != "git=1:2.51.0-1" {
		t.Fatal(p)
	}
	recipe = p.Recipe
	approval := map[string]string{"id": p.ID, "digest": "wrong", "host": p.Host}
	if code, _ := post("approve", approval); code != 409 {
		t.Fatal(code)
	}
	approval["digest"] = p.Digest
	binding = strings.Repeat("d", 64)
	if code, _ := post("approve", approval); code != 409 {
		t.Fatal(code)
	}
	if mutations.Load() != 0 {
		t.Fatal("rejected plan ran")
	}
	binding = strings.Repeat("c", 64)
	if code, _ := post("approve", approval); code != 202 {
		t.Fatal(code)
	}
	if code, _ := post("approve", approval); code != 409 {
		t.Fatal(code)
	}
	for deadline := time.Now().Add(time.Second); time.Now().Before(deadline); {
		r := httptest.NewRequest("GET", origin+"/api/integrations/status?id="+p.ID, nil)
		r.Header.Set("X-Drydock-Conversation", "1")
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		var state integrationPlan
		_ = json.Unmarshal(w.Body.Bytes(), &state)
		if state.State == "verified" {
			if mutations.Load() != 1 || len(state.Terminal) < 3 {
				t.Fatal("missing verified execution")
			}
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("no verified package result")
}

func TestIntegrationSimulationRejectsRemovalsAndScopesRepoRecommendations(t *testing.T) {
	if _, err := simulationLines("Inst git (1.2 Ubuntu)\nRemv openssh-server [1]"); err == nil {
		t.Fatal("admitted removal")
	}
	if _, err := simulationLines("Inst git (not-a-version Ubuntu)"); err == nil {
		t.Fatal("admitted invalid version")
	}
	signals := repoIntegrations([]repoEntry{{Name: "Pulumi.yaml", Type: "file"}, {Name: ".gitlab-ci.yml", Type: "dir"}, {Name: ".github/workflows", Type: "file"}, {Name: ".github/workflows", Type: "file"}})
	if strings.Join(signals, ",") != "pulumi,github-actions" {
		t.Fatal(signals)
	}
}
