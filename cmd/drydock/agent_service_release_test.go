package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"drydock/internal/rehearsal"
	"drydock/internal/servicerelease"
)

func serviceReleaseHTTP(mux *http.ServeMux, path string, in agentBatchRequest) *httptest.ResponseRecorder {
	data, _ := json.Marshal(in)
	r := httptest.NewRequest("POST", "http://127.0.0.1:8765/api/agent/service-release/"+path, strings.NewReader(string(data)))
	r.Header.Set("Origin", "http://127.0.0.1:8765")
	r.Header.Set("X-Drydock-Conversation", "1")
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	return w
}
func TestAgentServiceReleaseRequiresExactEvidenceAndApproval(t *testing.T) {
	in := batchFixtureRequest()
	sha := func(c string) string { return "sha256:" + strings.Repeat(c, 64) }
	image := sha("c")
	evidence := &agentServiceGate{}
	req := rehearsal.Request{Workspace: in.Repo, Revision: in.Revision, Target: in.Profile, Image: image, RunID: strings.Repeat("a", 24)}
	inv, err := rehearsal.PrepareBatch(req, rehearsal.RuntimeEvidence{Rootless: true, Dedicated: true, ImageID: image})
	if err != nil {
		t.Fatal(err)
	}
	result := rehearsal.BatchResult{Fingerprint: inv.Fingerprint, Started: true, CleanupVerified: true}
	plan := serviceReleasePlan{Service: "fixture", Previous: sha("a"), Candidate: sha("b"), Image: image, Destination: "registered Linux test host", Binding: strings.Repeat("d", 64), Generation: 2}
	applied := 0
	mux := http.NewServeMux()
	registerAgentServiceRelease(mux, evidence, func(agentBatchRequest) bool { return true }, func(agentBatchRequest) (string, error) { return image, nil },
		func(context.Context, agentBatchRequest) (serviceReleasePlan, error) { return plan, nil },
		func(_ context.Context, got agentBatchRequest, passed serviceReleasePlan) (servicerelease.Result, error) {
			applied++
			if got != in || passed != plan {
				t.Fatal("applied wrong release")
			}
			return servicerelease.Result{State: "verified", Previous: passed.Previous, Candidate: passed.Candidate}, nil
		})
	if w := serviceReleaseHTTP(mux, "preview", in); w.Code != 409 {
		t.Fatal("preview accepted without rehearsal")
	}
	failed := result
	failed.CleanupVerified = false
	evidence.record(in, req, inv, failed)
	if w := serviceReleaseHTTP(mux, "preview", in); w.Code != 409 {
		t.Fatal("accepted failed cleanup")
	}
	evidence.record(in, req, inv, result)
	disabled := http.NewServeMux()
	registerAgentServiceRelease(disabled, evidence, func(agentBatchRequest) bool { return true }, func(agentBatchRequest) (string, error) { return image, nil }, nil, nil)
	if w := serviceReleaseHTTP(disabled, "preview", in); w.Code != 409 || !strings.Contains(w.Body.String(), "no connected service-release adapter") {
		t.Fatalf("unchecked runtime: %d %s", w.Code, w.Body.String())
	}
	getTicket := func() string {
		t.Helper()
		w := serviceReleaseHTTP(mux, "preview", in)
		var out struct{ Ticket string }
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &out) != nil || len(out.Ticket) != 64 {
			t.Fatalf("preview %d %s", w.Code, w.Body.String())
		}
		return out.Ticket
	}
	changed := in
	changed.Ticket = getTicket()
	plan.Generation++
	if w := serviceReleaseHTTP(mux, "apply", changed); w.Code != 409 || applied != 0 {
		t.Fatal("applied after a route change")
	}
	changed.Ticket = getTicket()
	image = sha("d")
	if w := serviceReleaseHTTP(mux, "apply", changed); w.Code != 409 || applied != 0 {
		t.Fatal("applied a different image")
	}
	image = req.Image
	ready := in
	ready.Ticket = getTicket()
	if w := serviceReleaseHTTP(mux, "apply", ready); w.Code != 200 || !strings.Contains(w.Body.String(), "deployed-verified") || applied != 1 {
		t.Fatalf("guarded apply %d: %s", w.Code, w.Body.String())
	}
	if w := serviceReleaseHTTP(mux, "apply", ready); w.Code != 409 || applied != 1 {
		t.Fatal("reused release approval")
	}
}
