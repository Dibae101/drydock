package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"
)

func TestLiveModelInterpretsOfferedDatabaseLocation(t *testing.T) {
	if os.Getenv("DRYDOCK_LIVE_MODEL_CHOICE") != "1" {
		t.Skip("opt-in local planning fixture")
	}
	mux := http.NewServeMux()
	registerConversation(mux, museCompletion(fixedClient(40*time.Second)), nil)
	body := `{"mode":"deployment","phase":"prepare","focus":"database-location","openQuestion":"Where should MySQL run?","target":"server","source":"github","projectName":"fixture/service","repoReview":"A Java 17 Maven application requires MySQL.","memory":{"decisions":{"java-runtime":"17","database":"mysql"}},"messages":[{"role":"assistant","content":"Where should MySQL run? Suggested replies: MySQL on the verified server; Managed/external MySQL."},{"role":"user","content":"MySQL on the verified server"}]}`
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, localConversationRequest("/api/conversation", body))
	if w.Code != 200 {
		t.Fatalf("model reply unavailable: HTTP %d", w.Code)
	}
	var result struct {
		PlanChoice *planChoiceHint `json:"planChoice"`
	}
	if json.Unmarshal(w.Body.Bytes(), &result) != nil || result.PlanChoice == nil || result.PlanChoice.Field != "database-location" || result.PlanChoice.Value != "same-server" {
		t.Fatal("model did not return the validated active placement decision")
	}
	t.Log("model interpreted one offered placement choice; no deployment or other decision was applied")
}

// A live model-authored task is advisory and tied to the current question;
// no feature is opened and no deployment action is authorized by this test.
func TestLiveModelAuthorsOneTaskWithFeature(t *testing.T) {
	if os.Getenv("DRYDOCK_LIVE_MODEL_CHOICE") != "1" {
		t.Skip("opt-in local planning fixture")
	}
	mux := http.NewServeMux()
	registerConversation(mux, museCompletion(fixedClient(40*time.Second)), nil)
	body := `{"mode":"deployment","phase":"prepare","guide":"sequence","focus":"build","eligibleDecisions":["build"],"target":"server","source":"github","projectName":"fixture/service","repoReview":"A Java 17 Maven app needs a build and test artifact.","memory":{"decisions":{"java-runtime":"17","database":"mysql","database-location":"same-server","infrastructure":"existing"}},"messages":[{"role":"user","content":"Ask the active planning decision."}]}`
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, localConversationRequest("/api/conversation", body))
	if w.Code != 200 {
		t.Fatalf("model task HTTP %d", w.Code)
	}
	var result struct {
		NextTask *modelNextTask `json:"nextTask"`
		Reply    string
	}
	if json.Unmarshal(w.Body.Bytes(), &result) != nil || result.NextTask == nil || result.NextTask.Title == "" || !modelTaskFeatures[result.NextTask.Feature] {
		t.Fatal("live model did not return one validated task")
	}
	t.Logf("one model-authored task validated; feature %s (not executed)", result.NextTask.Feature)
}

func TestLiveMuseSelectsOneEligibleQuestion(t *testing.T) {
	if os.Getenv("DRYDOCK_LIVE_MODEL_CHOICE") != "1" {
		t.Skip("opt-in local planning fixture")
	}
	mux := http.NewServeMux()
	registerConversation(mux, museCompletion(fixedClient(40*time.Second)), nil)
	body := `{"mode":"deployment","phase":"prepare","guide":"sequence","focus":"java-runtime","eligibleDecisions":["java-runtime","database"],"target":"server","source":"github","projectName":"fixture/service","repoReview":"A Java 17 Maven app requires MySQL. Both runtime and database decisions remain open.","memory":{"decisions":{}},"messages":[{"role":"user","content":"Choose and ask the next single setup question."}]}`
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, localConversationRequest("/api/conversation", body))
	if w.Code != 200 {
		t.Fatalf("model-selected question unavailable: HTTP %d", w.Code)
	}
	var result struct {
		NextTask *modelNextTask `json:"nextTask"`
		Reply    string
	}
	if json.Unmarshal(w.Body.Bytes(), &result) != nil || result.NextTask == nil || (result.NextTask.Field != "java-runtime" && result.NextTask.Field != "database") {
		t.Fatal("model did not select one eligible decision")
	}
	t.Logf("Muse selected %s; no decision or action was applied", result.NextTask.Field)
}

func TestLiveMuseInterpretsNativeDatabaseAndBasicMonitoring(t *testing.T) {
	if os.Getenv("DRYDOCK_LIVE_MODEL_CHOICE") != "1" {
		t.Skip("opt-in local planning fixture")
	}
	mux := http.NewServeMux()
	registerConversation(mux, museCompletion(fixedClient(40*time.Second)), nil)
	for _, f := range []struct {
		field, expected, question, choice string
		memory                            map[string]string
	}{
		{"database-mode", "native", "Should the database be a native Linux service or separate container?", "Native database service", map[string]string{"java-runtime": "17", "database": "mysql", "database-location": "same-server"}},
		{"monitoring", "basic", "How should we observe the service?", "Container logs and health checks", map[string]string{"java-runtime": "17", "database": "mysql", "database-location": "same-server", "database-mode": "native", "infrastructure": "existing", "build": "manual", "delivery": "docker"}},
	} {
		t.Run(f.field, func(t *testing.T) {
			body, _ := json.Marshal(map[string]any{"mode": "deployment", "phase": "prepare", "focus": f.field, "target": "server", "source": "github", "projectName": "fixture/service", "repoReview": "A Java 17 Maven app requires MySQL. No deployment has occurred.", "openQuestion": f.question, "memory": map[string]any{"decisions": f.memory}, "messages": []chatTurn{{Role: "assistant", Content: f.question}, {Role: "user", Content: f.choice}}})
			w := httptest.NewRecorder()
			mux.ServeHTTP(w, localConversationRequest("/api/conversation", string(body)))
			var res struct {
				PlanChoice *planChoiceHint `json:"planChoice"`
			}
			if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &res) != nil || res.PlanChoice == nil || res.PlanChoice.Field != f.field || res.PlanChoice.Value != f.expected {
				t.Fatalf("model did not interpret exact %s option (HTTP %d)", f.field, w.Code)
			}
			t.Logf("Validated %s/%s, no execution", f.field, f.expected)
		})
	}
}
