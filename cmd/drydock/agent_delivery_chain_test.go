package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"drydock/internal/rehearsal"
	"drydock/internal/servicerelease"
)

// Exercise the actual endpoint handoff and receipt chain with an in-memory
// runtime. A passing fixture does not establish live deployment readiness.
func TestAgentDeliveryReceiptChain(t *testing.T) {
	in := batchFixtureRequest()
	sha := func(c string) string { return "sha256:" + strings.Repeat(c, 64) }
	reg := rehearsal.DockerRegistration{Socket: "/run/user/1234/drydock-rehearsal/docker.sock", DaemonID: "fixture-daemon-1", CLI: "/opt/drydock-rehearsal/bin/docker", AppArmorProfile: "drydock-offline-fixture"}
	target := agentBuildTarget{"fixture.example", strings.Repeat("c", 64), reg.DaemonID, reg}
	buildImage, launchedImage := sha("d"), ""
	applied, builds := 0, 0
	mux := http.NewServeMux()
	book := newAgentBuildBook()
	gate := &agentServiceGate{}
	source := func(got agentBatchRequest) bool { return got == in }
	resolve := func(agentBatchRequest) (agentBuildTarget, error) { return target, nil }
	lookup := func(got agentBatchRequest) (string, error) { return book.image(got, resolve) }
	registerAgentBuild(mux, book, source, agentBuildConnector{
		resolve: resolve,
		inspect: func(context.Context) (agentBuildRunner, error) {
			return agentBuildRunner{"fixture", "v1", reg.DaemonID}, nil
		},
		probe: func(context.Context, agentBatchRequest, agentBuildTarget) error { return nil },
		build: func(_ context.Context, req agentBuildInput) (agentBuildReceipt, error) {
			builds++
			return agentBuildReceipt{req, buildImage, "built"}, nil
		},
	})
	registerAgentBatch(mux, source, func(agentRunnerCheck) (rehearsal.DockerRegistration, error) { return reg, nil }, lookup,
		func(_ context.Context, _, script, _, _ string) (commandOutput, error) {
			var out string
			switch {
			case strings.Contains(script, "'info'"):
				out = `{"ID":"fixture-daemon-1","SecurityOptions":["name=rootless"],"Labels":["dev.drydock.role=rehearsal"],"MemoryLimit":true,"CPUCfsQuota":true,"PidsLimit":true}`
			case strings.Contains(script, "'image'"):
				out = `{"Id":"` + buildImage + `","Config":{"Volumes":null}}`
			case strings.Contains(script, "'run'"):
				if !strings.Contains(script, buildImage) || !strings.Contains(script, reg.CLI) || !strings.Contains(script, "apparmor="+reg.AppArmorProfile) {
					t.Fatal("rehearsal did not run the built image")
				}
				launchedImage = buildImage
				out = "drydock-exit:0"
			case strings.Contains(script, "'ps'"):
			default:
				return commandOutput{}, errors.New("unexpected runtime operation")
			}
			return commandOutput{Status: "completed", Output: out}, nil
		}, gate.record)
	registerAgentServiceRelease(mux, gate, source, lookup,
		func(context.Context, agentBatchRequest) (serviceReleasePlan, error) {
			return serviceReleasePlan{Service: "fixture", Previous: sha("a"), Candidate: sha("b"), Image: buildImage, Destination: "private test route", Binding: strings.Repeat("e", 64), Generation: 1}, nil
		},
		func(_ context.Context, _ agentBatchRequest, plan serviceReleasePlan) (servicerelease.Result, error) {
			if plan.Image != launchedImage {
				t.Fatal("the release image was not rehearsed")
			}
			applied++
			return servicerelease.Result{State: "verified", Previous: plan.Previous, Candidate: plan.Candidate}, nil
		})
	post := func(path, ticket string, want int) map[string]json.RawMessage {
		t.Helper()
		req := in
		req.Ticket = ticket
		body, _ := json.Marshal(req)
		r := localConversationRequest("/api/agent/"+path, string(body))
		r.Header.Set("Origin", "http://127.0.0.1:8765")
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s gave %d, want %d: %s", path, w.Code, want, w.Body.String())
		}
		var out map[string]json.RawMessage
		if want == 200 && json.Unmarshal(w.Body.Bytes(), &out) != nil {
			t.Fatalf("%s returned invalid JSON", path)
		}
		return out
	}
	ticket := func(path string) string {
		t.Helper()
		var s string
		if json.Unmarshal(post(path, "", 200)["Ticket"], &s) != nil || s == "" {
			t.Fatalf("%s omitted approval", path)
		}
		return s
	}
	post("rehearsal/preview", "", 409)
	post("service-release/preview", "", 409)
	post("build/run", ticket("build/preview"), 200)
	post("service-release/preview", "", 409)
	post("rehearsal/run", ticket("rehearsal/preview"), 200)
	stale := ticket("service-release/preview")
	buildImage = sha("f")
	post("build/run", ticket("build/preview"), 200)
	post("service-release/apply", stale, 409)
	if applied != 0 {
		t.Fatal("release applied a replacement build without a new rehearsal")
	}
	post("rehearsal/run", ticket("rehearsal/preview"), 200)
	release := ticket("service-release/preview")
	if status := string(post("service-release/apply", release, 200)["Status"]); status != `"deployed-verified"` {
		t.Fatal(status)
	}
	post("service-release/apply", release, 409)
	if applied != 1 || builds != 2 {
		t.Fatalf("got %d release attempts and %d builds", applied, builds)
	}
}
