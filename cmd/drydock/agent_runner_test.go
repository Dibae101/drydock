package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"drydock/internal/rehearsal"
)

func agentRunnerHTTP(mux *http.ServeMux, in agentRunnerCheck, origin string) *httptest.ResponseRecorder {
	body, _ := json.Marshal(in)
	r := httptest.NewRequest("POST", "http://127.0.0.1:8765/api/agent/runner", strings.NewReader(string(body)))
	r.Header.Set("Origin", origin)
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("X-Drydock-Conversation", "1")
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	return w
}

func TestAgentRunnerCheckOnlyUsesPinnedReadOnlyCommand(t *testing.T) {
	reg := rehearsal.DockerRegistration{Socket: "/run/user/7890/drydock-rehearsal/docker.sock", DaemonID: "fixture-daemon-1"}
	in := agentRunnerCheck{Target: "server", Profile: strings.Repeat("a", 64), Auth: "agent"}
	calls := 0
	mux := http.NewServeMux()
	registerAgentRunnerCheck(mux, func(got agentRunnerCheck) (rehearsal.DockerRegistration, error) {
		if got != in {
			return rehearsal.DockerRegistration{}, errDifferentSSHProfile
		}
		return reg, nil
	}, func(_ context.Context, target, cmd, profile, auth string) (commandOutput, error) {
		calls++
		if target != in.Target || profile != in.Profile || auth != in.Auth || !strings.Contains(cmd, "'unix://"+reg.Socket+"' info --format") || strings.Contains(cmd, "/var/run/docker.sock") {
			t.Fatal("readiness check attempted an unregistered command")
		}
		return commandOutput{Status: "completed", Output: `{"ID":"fixture-daemon-1","SecurityOptions":["name=rootless"],"Labels":["dev.drydock.role=rehearsal"],"MemoryLimit":true,"CPUCfsQuota":true,"PidsLimit":true}`}, nil
	})
	const local = "http://127.0.0.1:8765"
	if w := agentRunnerHTTP(mux, in, "https://foreign.example"); w.Code != 403 || calls != 0 {
		t.Fatalf("foreign origin: %d", w.Code)
	}
	wrong := in
	wrong.Target = "aws"
	if w := agentRunnerHTTP(mux, wrong, local); w.Code != 409 || calls != 0 {
		t.Fatalf("wrong target: %d", w.Code)
	}
	if w := agentRunnerHTTP(mux, in, local); w.Code != 200 || calls != 1 || !strings.Contains(w.Body.String(), "ready") {
		t.Fatalf("check %d %s", w.Code, w.Body.String())
	}
}

func TestAgentRunnerCheckLive(t *testing.T) {
	directory := os.Getenv("DRYDOCK_AGENT_RUNNER_LIVE_WORKSPACE")
	if directory == "" {
		t.Skip("opt-in live read-only runner check")
	}
	previous, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(directory); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.Chdir(previous); err != nil {
			t.Error(err)
		}
	})
	p, ok, err := loadSSHProfile("server")
	if !ok || err != nil {
		t.Fatal("missing Linux profile")
	}
	auth := "key"
	if p.Agent {
		auth = "agent"
	}
	mux := http.NewServeMux()
	registerAgentRunnerCheck(mux, loadAgentRunner, executeBoundTargetCommand)
	w := agentRunnerHTTP(mux, agentRunnerCheck{Target: "server", Profile: p.scope("server"), Auth: auth}, "http://127.0.0.1:8765")
	if w.Code != 200 || !strings.Contains(w.Body.String(), "ready") {
		t.Fatalf("live check %d: %s", w.Code, w.Body.String())
	}
}
