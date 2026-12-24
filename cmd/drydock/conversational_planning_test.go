package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPlanningKeepsNaturalReplyWithoutModelMetadata(t *testing.T) {
	const request = `{"mode":"deployment","phase":"prepare","guide":"sequence","focus":"java-runtime","eligibleDecisions":["java-runtime","database"],"target":"server","messages":[{"role":"user","content":"Continue the deployment plan."}]}`
	for _, tc := range []struct {
		title, reply string
		binding      bool
	}{
		{"plain text", "The source is reviewed. Which Java version does the app require?", false},
		{"unknown field", "Which Java version should we use?\nNext task: {\"title\":\"Java version\",\"feature\":\"none\",\"field\":\"unknown\"}", false},
		{"valid Markdown metadata", "Which Java version should we use?\n**Next task:** {\"title\":\"Java version\",\"feature\":\"none\",\"field\":\"java-runtime\"}", true},
	} {
		t.Run(tc.title, func(t *testing.T) {
			mux := http.NewServeMux()
			registerConversation(mux, func(*http.Request, []chatTurn) (string, error) { return tc.reply, nil }, nil)
			w := httptest.NewRecorder()
			mux.ServeHTTP(w, localConversationRequest("/api/conversation", request))
			var out struct {
				Reply                string
				NextTask             *modelNextTask
				KeepPlanningQuestion bool
				Metrics              *modelReplyMetrics
			}
			if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &out) != nil || !strings.Contains(out.Reply, "Which Java version") || strings.Contains(out.Reply, "Next task:") || out.Metrics == nil || ((out.NextTask != nil) != tc.binding) || (out.KeepPlanningQuestion == tc.binding) {
				t.Fatalf("unexpected result %d %s", w.Code, w.Body.String())
			}
		})
	}
}
func TestUpdateQuestionAnswersInContextWithoutRecordingPlanningChoice(t *testing.T) {
	mux := http.NewServeMux()
	registerConversation(mux, func(_ *http.Request, turns []chatTurn) (string, error) {
		if !strings.Contains(turns[0].Content, "Answer it directly as an ordinary chat reply") || !strings.Contains(turns[0].Content, "Last unanswered question") {
			t.Fatal("update did not receive instructions and plan context")
		}
		return "The server is verified. No release has run.\nPlan choice: {\"field\":\"build\",\"value\":\"jenkins\",\"evidence\":\"update\"}", nil
	}, nil)
	for _, question := range []string{"What is the update?", "Give me an update"} {
		w := httptest.NewRecorder()
		msg, _ := json.Marshal(chatRequest{Mode: "deployment", Phase: "prepare", Target: "server", Focus: "build", OpenQuestion: "What should build and test the release?", Messages: []chatTurn{{Role: "user", Content: question}}})
		mux.ServeHTTP(w, localConversationRequest("/api/conversation", string(msg)))
		var out struct {
			Reply                string
			KeepPlanningQuestion bool
			PlanChoice           *planChoiceHint
			Action               string
		}
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &out) != nil || !out.KeepPlanningQuestion || out.PlanChoice != nil || out.Action != "" || out.Reply != "The server is verified. No release has run." {
			t.Fatalf("unexpected update reply %d %s", w.Code, w.Body.String())
		}
	}
}

func TestDeliveryReplyKeepsModelTitleAndMarkdownSuggestions(t *testing.T) {
	mux := http.NewServeMux()
	registerConversation(mux, func(*http.Request, []chatTurn) (string, error) {
		return "With Jenkins building the release, what fits your server?\nHow would you like to deliver and run it?\n**Next task:** {\"title\":\"Choose delivery approach\",\"feature\":\"none\",\"field\":\"delivery\"}\n**Suggested replies:** [\"Use Docker Compose\",\"Use a native service\",\"Use Kubernetes\"]", nil
	}, nil)
	const body = `{"mode":"deployment","phase":"prepare","guide":"sequence","focus":"delivery","eligibleDecisions":["delivery"],"target":"server","memory":{"decisions":{"infrastructure":"existing","build":"jenkins"}},"messages":[{"role":"user","content":"Continue"}]}`
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, localConversationRequest("/api/conversation", body))
	var result struct {
		Reply       string
		NextTask    *modelNextTask
		Suggestions []string
	}
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &result) != nil || result.NextTask == nil || result.NextTask.Title != "Choose delivery approach" || len(result.Suggestions) != 3 || result.Suggestions[0] != "Use Docker Compose" || strings.Contains(result.Reply, "Suggested replies") {
		t.Fatalf("unexpected delivery response %d %s", w.Code, w.Body.String())
	}
}
