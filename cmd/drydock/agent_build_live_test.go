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

// This fixture uses a separately configured isolated runner. A private
// cutover is only exercised when explicitly enabled for a disposable route.
func TestAgentBuildAndRehearseLive(t *testing.T) {
	dir := os.Getenv("DRYDOCK_AGENT_BUILD_LIVE_WORKSPACE")
	if dir == "" {
		t.Skip("requires an operator-owned isolated fixture runner")
	}
	previous, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err = os.Chdir(previous); err != nil {
			t.Error(err)
		}
	}()
	profile, ok, err := loadSSHProfile("server")
	if !ok || err != nil {
		t.Fatal("verified fixture target unavailable")
	}
	in := agentBatchRequest{agentRunnerCheck: agentRunnerCheck{Target: "server", Profile: profile.scope("server"), Auth: "key"}, Repo: "cloudacademy/static-website-example", Revision: "00b7876cb6ca83e618d722e8061982be4202dd4d"}
	if profile.Agent {
		in.Auth = "agent"
	}
	evidence := &agentEvidenceStore{}
	req := httptest.NewRequest("GET", "http://127.0.0.1:8765", nil)
	rev, files, err := publicRepoExcerpts(req, fixedClient(7*time.Second), in.Repo)
	if err != nil || rev != in.Revision || len(files) == 0 {
		t.Fatalf("pinned fixture source was not verified: %v", err)
	}
	evidence.remember(in.Repo, rev, files)
	source := agentBatchSource(evidence)
	mux := http.NewServeMux()
	book, builder := newAgentBuildBook(), defaultAgentBuilder()
	registerAgentBuild(mux, book, source, builder)
	lookup := func(got agentBatchRequest) (string, error) { return book.image(got, builder.resolve) }
	gate := &agentServiceGate{}
	registerAgentBatch(mux, source, loadAgentRunner, lookup, executeBoundTargetCommand, gate.record)
	registerAgentServiceRelease(mux, gate, source, lookup, resolvePrivateService, applyPrivateService)
	post := func(path string, in agentBatchRequest, want int) map[string]string {
		t.Helper()
		data, _ := json.Marshal(in)
		r := localConversationRequest("/api/agent/build/"+path, string(data))
		r.Header.Set("Origin", "http://127.0.0.1:8765")
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("build %s: %d %s", path, w.Code, w.Body.String())
		}
		var out map[string]string
		if want == 200 && json.Unmarshal(w.Body.Bytes(), &out) != nil {
			t.Fatal("unrecognized build receipt")
		}
		return out
	}
	if w := batchHTTP(mux, "preview", in); w.Code != 409 {
		t.Fatal("rehearsal allowed before test build")
	}
	build := in
	build.Ticket = post("preview", in, 200)["Ticket"]
	result := post("run", build, 200)
	if result["Status"] != "build-reported" || !agentBatchImageID.MatchString(result["Image"]) {
		t.Fatal("exact image receipt missing")
	}
	post("run", build, 409)
	t.Log("verified live build image:", result["Image"])
	releaseFixture := os.Getenv("DRYDOCK_AGENT_BUILD_LIVE_PRIVATE_RELEASE") == "1"
	if releaseFixture {
		if w := serviceReleaseHTTP(mux, "preview", in); w.Code != 409 {
			t.Fatal("private release allowed before rehearsal")
		}
	}
	trial := in
	trial.Ticket = batchFixtureTicket(t, mux, in)
	w := batchHTTP(mux, "run", trial)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"Status":"passed"`) || !strings.Contains(w.Body.String(), `"CleanupVerified":true`) {
		t.Fatalf("same-image rehearsal: %d %s", w.Code, w.Body.String())
	}
	t.Log("same-image rehearsal:", w.Body.String())
	if releaseFixture {
		preview := serviceReleaseHTTP(mux, "preview", in)
		var approved struct {
			Ticket string
			Plan   serviceReleasePlan
		}
		if preview.Code != 200 || json.Unmarshal(preview.Body.Bytes(), &approved) != nil || approved.Plan.Image != result["Image"] || approved.Plan.Candidate != result["Image"] {
			t.Fatalf("private cutover preview did not match the built image: %d %s", preview.Code, preview.Body.String())
		}
		in.Ticket = approved.Ticket
		w = serviceReleaseHTTP(mux, "apply", in)
		if w.Code != 200 || !strings.Contains(w.Body.String(), `"Status":"deployed-verified"`) {
			t.Fatalf("private cutover: %d %s", w.Code, w.Body.String())
		}
		t.Log("private Docker cutover:", w.Body.String())
		if w = serviceReleaseHTTP(mux, "apply", in); w.Code != 409 {
			t.Fatal("private release approval replay was accepted")
		}
	}
}
