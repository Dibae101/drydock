package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAgentFeedbackScopedAndAdvisory(t *testing.T) {
	rev := strings.Repeat("c", 40)
	const repo = "sample/unfamiliar"
	evidence := &agentEvidenceStore{}
	evidence.remember(repo, rev, []repoReviewExcerpt{{Path: "README.md", Text: "Build the project."}})
	mux := http.NewServeMux()
	calls := 0
	modelReply := `{"summary":"Docker was not found on this server.","question":"Would you like to review the Docker setup options?"}`
	registerAgentFeedback(mux, func(_ *http.Request, turns []chatTurn) (string, error) {
		calls++
		prompt := turns[1].Content
		for _, value := range []string{"check-os", "check-docker", "nonzero", "command not found", "jenkins", "Private container plan."} {
			if !strings.Contains(prompt, value) {
				t.Fatalf("missing %q in model context", value)
			}
		}
		for _, value := range []string{"private-profile-binding", "private-auth-binding", "secret-value"} {
			if strings.Contains(prompt, value) {
				t.Fatalf("sent sensitive %q", value)
			}
		}
		return modelReply, nil
	}, evidence, func(in agentPlanRequest) bool {
		return in.Target == "server" && in.Profile == "private-profile-binding"
	})
	in := agentFeedbackRequest{
		agentPlanRequest: agentPlanRequest{Repo: repo, Revision: rev, Target: "server", Profile: "private-profile-binding", Auth: "private-auth-binding", Goal: "Prepare a private release.", Tools: []string{"jenkins"}},
		PlanSummary:      "Private container plan.",
		Observations:     []agentObservation{{Action: "check-os", Status: "completed", Output: "token=secret-value"}, {Action: "check-docker", Status: "nonzero", Output: "command not found"}},
	}
	request := func(in agentFeedbackRequest) *httptest.ResponseRecorder {
		body, _ := json.Marshal(in)
		r := httptest.NewRequest("POST", "http://127.0.0.1:8765/api/agent/feedback", strings.NewReader(string(body)))
		r.Header.Set("Origin", "http://127.0.0.1:8765")
		r.Header.Set("X-Drydock-Conversation", "1")
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		return w
	}
	stale := in
	stale.Revision = strings.Repeat("a", 40)
	if w := request(stale); w.Code != 409 || calls != 0 {
		t.Fatalf("stale input: %d", w.Code)
	}
	invalid := in
	invalid.Observations = []agentObservation{{Action: "run-shell", Status: "completed"}}
	if w := request(invalid); w.Code != 400 || calls != 0 {
		t.Fatalf("invalid action: %d", w.Code)
	}
	if w := request(in); w.Code != 200 || calls != 1 || !strings.Contains(w.Body.String(), "setup options") {
		t.Fatalf("feedback: %d %s", w.Code, w.Body.String())
	}
	modelReply = `{"summary":"A proposed change","question":"Proceed?","command":"not allowed"}`
	if w := request(in); w.Code != 502 {
		t.Fatalf("unexpected model field accepted: %d", w.Code)
	}
}
