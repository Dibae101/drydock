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

func batchHTTP(mux *http.ServeMux, mode string, in agentBatchRequest) *httptest.ResponseRecorder {
	data, _ := json.Marshal(in)
	r := httptest.NewRequest("POST", "http://127.0.0.1:8765/api/agent/rehearsal/"+mode, strings.NewReader(string(data)))
	r.Header.Set("Origin", "http://127.0.0.1:8765")
	r.Header.Set("X-Drydock-Conversation", "1")
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	return w
}
func batchFixtureRequest() agentBatchRequest {
	return agentBatchRequest{agentRunnerCheck: agentRunnerCheck{Target: "server", Profile: strings.Repeat("a", 64), Auth: "agent"}, Repo: "fixture/rehearsal-test", Revision: strings.Repeat("b", 40)}
}
func batchFixtureTicket(t *testing.T, mux *http.ServeMux, in agentBatchRequest) string {
	t.Helper()
	w := batchHTTP(mux, "preview", in)
	var p struct{ Ticket string }
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &p) != nil || len(p.Ticket) != 64 {
		t.Fatalf("preview %d: %s", w.Code, w.Body.String())
	}
	return p.Ticket
}

func TestAgentBatchRequiresExactSingleUseApproval(t *testing.T) {
	in := batchFixtureRequest()
	reg := rehearsal.DockerRegistration{Socket: "/run/user/1234/drydock-rehearsal/docker.sock", DaemonID: "fixture-daemon-1"}
	image := "sha256:" + strings.Repeat("c", 64)
	launch := 0
	calls := 0
	mux := http.NewServeMux()
	registerAgentBatch(mux, func(agentBatchRequest) bool { return true }, func(agentRunnerCheck) (rehearsal.DockerRegistration, error) { return reg, nil }, func(agentBatchRequest) (string, error) { return image, nil }, func(_ context.Context, target, script, profile, auth string) (commandOutput, error) {
		calls++
		if target != in.Target || profile != in.Profile || auth != in.Auth || !strings.Contains(script, "drydock-rehearse") || strings.Contains(script, "/var/run/docker.sock") {
			t.Fatal("runner escaped its scope")
		}
		output := ""
		switch {
		case strings.Contains(script, "'info'"):
			output = `{"ID":"fixture-daemon-1","SecurityOptions":["name=rootless"],"Labels":["dev.drydock.role=rehearsal"],"MemoryLimit":true,"CPUCfsQuota":true,"PidsLimit":true}`
		case strings.Contains(script, "'image'"):
			output = `{"Id":"` + image + `","Config":{"Volumes":null}}`
		case strings.Contains(script, "'run'"):
			launch++
			for _, flag := range []string{"--network=none", "--pull=never", "--read-only", image} {
				if !strings.Contains(script, flag) {
					t.Fatal("missing exact safety flag", flag)
				}
			}
			output = "drydock-exit:0"
		case strings.Contains(script, "'ps'"):
		default:
			t.Fatal("unexpected remote command")
		}
		return commandOutput{Status: "completed", Output: output}, nil
	})
	if w := batchHTTP(mux, "run", in); w.Code != 409 || calls != 0 {
		t.Fatalf("unapproved rehearsal %d", w.Code)
	}
	altered := in
	altered.Ticket = batchFixtureTicket(t, mux, in)
	altered.Revision = strings.Repeat("d", 40)
	if w := batchHTTP(mux, "run", altered); w.Code != 409 || calls != 0 {
		t.Fatalf("changed revision %d", w.Code)
	}
	in.Ticket = batchFixtureTicket(t, mux, in)
	if calls != 0 {
		t.Fatal("preview contacted runner")
	}
	w := batchHTTP(mux, "run", in)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"Status":"passed"`) || launch != 1 {
		t.Fatalf("run %d: %s", w.Code, w.Body.String())
	}
	if w := batchHTTP(mux, "run", in); w.Code != 409 || launch != 1 {
		t.Fatalf("replayed rehearsal %d", w.Code)
	}
}

func TestAgentBatchLiveFixture(t *testing.T) {
	directory, img := os.Getenv("DRYDOCK_AGENT_RUNNER_LIVE_WORKSPACE"), os.Getenv("DRYDOCK_AGENT_BATCH_FIXTURE_IMAGE")
	if directory == "" || img == "" {
		t.Skip("requires opt-in operator-prepared synthetic image")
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
		t.Fatal("missing saved Linux profile")
	}
	in := batchFixtureRequest()
	in.Profile = p.scope("server")
	if !p.Agent {
		in.Auth = "key"
	}
	mux := http.NewServeMux()
	registerAgentBatch(mux, func(req agentBatchRequest) bool { return req.Repo == in.Repo && req.Revision == in.Revision }, loadAgentRunner, func(agentBatchRequest) (string, error) { return img, nil }, executeBoundTargetCommand)
	in.Ticket = batchFixtureTicket(t, mux, in)
	w := batchHTTP(mux, "run", in)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"Status":"passed"`) || !strings.Contains(w.Body.String(), `"CleanupVerified":true`) {
		t.Fatalf("actual rehearsal %d: %s", w.Code, w.Body.String())
	}
	t.Log(w.Body.String())
}
