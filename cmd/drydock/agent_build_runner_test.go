package main

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"drydock/internal/rehearsal"
)

func TestAgentBuildUsesExactApprovalAndPreservesImageForRehearsal(t *testing.T) {
	in := agentBatchRequest{agentRunnerCheck: agentRunnerCheck{Target: "server", Profile: strings.Repeat("a", 64), Auth: "agent"}, Repo: "owner/service", Revision: strings.Repeat("b", 40)}
	target := agentBuildTarget{"fixture.example", strings.Repeat("c", 64), "private-daemon", rehearsal.DockerRegistration{}}
	runner := agentBuildRunner{"fixture-builder", "v1", target.Daemon}
	built := 0
	badReceipt := false
	badRuntime := false
	image := "sha256:" + strings.Repeat("d", 64)
	d := agentBuildConnector{
		resolve: func(agentBatchRequest) (agentBuildTarget, error) { return target, nil },
		inspect: func(context.Context) (agentBuildRunner, error) { return runner, nil },
		probe: func(context.Context, agentBatchRequest, agentBuildTarget) error {
			if badRuntime {
				return context.DeadlineExceeded
			}
			return nil
		},
		build: func(_ context.Context, req agentBuildInput) (agentBuildReceipt, error) {
			built++
			if req.Repo != in.Repo || req.Revision != in.Revision || req.Profile != in.Profile || req.Run == "" || req.Generation != runner.Generation || req.Daemon != target.Daemon {
				t.Errorf("build scope was not exact: %#v", req)
			}
			if badReceipt {
				req.Revision = strings.Repeat("f", 40)
			}
			return agentBuildReceipt{req, image, "built"}, nil
		},
	}
	b := newAgentBuildBook()
	mux := http.NewServeMux()
	registerAgentBuild(mux, b, func(in agentBatchRequest) bool { return in.Revision == strings.Repeat("b", 40) }, d)
	post := func(kind string, req agentBatchRequest) (int, map[string]string) {
		t.Helper()
		raw, _ := json.Marshal(req)
		w := httptest.NewRecorder()
		httpReq := localConversationRequest("/api/agent/build/"+kind, string(raw))
		httpReq.Header.Set("Origin", "http://127.0.0.1:8765")
		mux.ServeHTTP(w, httpReq)
		var out map[string]string
		_ = json.Unmarshal(w.Body.Bytes(), &out)
		return w.Code, out
	}
	badRuntime = true
	if code, _ := post("preview", in); code != 409 || built != 0 {
		t.Fatal("unavailable runtime received a build preview", code)
	}
	badRuntime = false
	code, preview := post("preview", in)
	if code != 200 || preview["Runner"] != runner.Name || built != 0 {
		t.Fatal(code, preview, built)
	}
	approved := in
	approved.Ticket = preview["Ticket"]
	other := approved
	other.Profile = strings.Repeat("e", 64)
	if code, _ = post("run", other); code != 409 {
		t.Fatal("scope change was accepted", code)
	}
	runner.Generation = "v2"
	if code, _ = post("run", approved); code != 409 || built != 0 {
		t.Fatal("changed runner received build", code, built)
	}
	_, preview = post("preview", in)
	approved.Ticket = preview["Ticket"]
	badReceipt = true
	if code, _ = post("run", approved); code != 502 || built != 1 {
		t.Fatal("unbound receipt was accepted", code, built)
	}
	if len(b.images) != 0 {
		t.Fatal("unverified image was cached")
	}
	badReceipt = false
	_, preview = post("preview", in)
	approved.Ticket = preview["Ticket"]
	if code, _ = post("run", approved); code != 200 || built != 2 {
		t.Fatal("approved build did not return receipt", code, built)
	}
	if code, _ = post("run", approved); code != 409 || built != 2 {
		t.Fatal("reused approval fired", code, built)
	}
	got, err := b.image(in, d.resolve)
	if err != nil || got != image {
		t.Fatal("build image not available for rehearsal", got, err)
	}
	target.Identity = strings.Repeat("f", 64)
	if _, err = b.image(in, d.resolve); err == nil {
		t.Fatal("built image matched a changed target")
	}
}

func TestBuildRunnerRoundTripOverPrivateSocket(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses a private Unix socket")
	}
	dir, err := os.MkdirTemp("/tmp", "dd-build.")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	socket := filepath.Join(dir, "build-runner.sock")
	listener, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	if err := os.Chmod(socket, 0600); err != nil {
		t.Fatal(err)
	}
	image := "sha256:" + strings.Repeat("4", 64)
	router := http.NewServeMux()
	router.HandleFunc("GET /v1/status", func(w http.ResponseWriter, r *http.Request) {
		conversationJSON(w, agentBuildRunner{"test-builder", "v1", "sandbox"})
	})
	router.HandleFunc("POST /v1/build", func(w http.ResponseWriter, r *http.Request) {
		var input agentBuildInput
		if json.NewDecoder(r.Body).Decode(&input) != nil || input.Repo != "owner/project" || input.Run != "approved-run" || input.Daemon != "sandbox" {
			http.Error(w, "different input", 400)
			return
		}
		conversationJSON(w, agentBuildReceipt{input, image, "built"})
	})
	svc := &http.Server{Handler: router}
	defer svc.Close()
	go func() { _ = svc.Serve(listener) }()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	var status agentBuildRunner
	if err := buildSocketRequestAt(ctx, dir, "/v1/status", nil, &status); err != nil || status.Name != "test-builder" {
		t.Fatal(status, err)
	}
	input := agentBuildInput{Repo: "owner/project", Revision: strings.Repeat("a", 40), Run: "approved-run", Generation: "v1", Daemon: "sandbox"}
	var result agentBuildReceipt
	if err := buildSocketRequestAt(ctx, dir, "/v1/build", input, &result); err != nil || result.agentBuildInput != input || result.Image != image {
		t.Fatal(result, err)
	}
	if err := os.Chmod(socket, 0666); err != nil {
		t.Fatal(err)
	}
	if err := buildSocketRequestAt(ctx, dir, "/v1/status", nil, &status); err == nil {
		t.Fatal("nonprivate socket was accepted")
	}
}
