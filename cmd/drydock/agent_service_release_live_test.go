package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

func TestAgentServiceReleaseLiveStaticFixture(t *testing.T) {
	directory := os.Getenv("DRYDOCK_LIVE_SERVICE_FIXTURE_WORKSPACE")
	if directory == "" {
		t.Skip("requires disposable private release fixture")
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
	if err != nil || !ok {
		t.Fatal("missing verified SSH profile")
	}
	auth := "key"
	if p.Agent {
		auth = "agent"
	}
	in := agentBatchRequest{agentRunnerCheck: agentRunnerCheck{Target: "server", Auth: auth, Profile: p.scope("server")},
		Repo: "cloudacademy/static-website-example", Revision: "00b7876cb6ca83e618d722e8061982be4202dd4d"}
	binding, err := readPrivateTransport(in)
	if err != nil || binding.Intent.Plan.Service != "static-fixture" {
		t.Fatal("the disposable static fixture is not registered")
	}
	ghReq := httptest.NewRequest("GET", "http://127.0.0.1:8765", nil)
	rev, files, err := publicRepoExcerpts(ghReq, fixedClient(6*time.Second), in.Repo)
	if err != nil || rev != in.Revision || len(files) == 0 {
		t.Fatalf("source revision no longer matches: %s %v", rev, err)
	}
	evidence := &agentEvidenceStore{}
	evidence.remember(in.Repo, rev, files)
	gate := &agentServiceGate{}
	mux := http.NewServeMux()
	registerAgentBatch(mux, agentBatchSource(evidence), loadAgentRunner, loadAgentBatchImage, executeBoundTargetCommand, gate.record)
	registerAgentServiceRelease(mux, gate, agentBatchSource(evidence), loadAgentBatchImage, resolvePrivateService, applyPrivateService)
	if w := serviceReleaseHTTP(mux, "preview", in); w.Code != 409 {
		t.Fatalf("release unexpectedly allowed before rehearsal: %d", w.Code)
	}
	batch := in
	batch.Ticket = batchFixtureTicket(t, mux, in)
	run := batchHTTP(mux, "run", batch)
	if run.Code != 200 || !strings.Contains(run.Body.String(), `"Status":"passed"`) || !strings.Contains(run.Body.String(), `"CleanupVerified":true`) {
		t.Fatalf("rehearsal %d %s", run.Code, run.Body.String())
	}
	preview := serviceReleaseHTTP(mux, "preview", in)
	var ready struct {
		Ticket string
		Plan   serviceReleasePlan
	}
	if preview.Code != 200 || json.Unmarshal(preview.Body.Bytes(), &ready) != nil || ready.Plan.Candidate != binding.Intent.Plan.Candidate || ready.Plan.Image != binding.Intent.Image {
		t.Fatalf("release preview %d %s", preview.Code, preview.Body.String())
	}
	in.Ticket = ready.Ticket
	applied := serviceReleaseHTTP(mux, "apply", in)
	if applied.Code != 200 || !strings.Contains(applied.Body.String(), `"Status":"deployed-verified"`) {
		t.Fatalf("apply %d %s", applied.Code, applied.Body.String())
	}
	replay := serviceReleaseHTTP(mux, "apply", in)
	if replay.Code != 409 {
		t.Fatalf("release replay %d", replay.Code)
	}
	t.Logf("exact rehearsal: %s; private release: %s; replay rejected", run.Body.String(), applied.Body.String())
}
