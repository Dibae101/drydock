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

// This opt-in test exercises only model drafting. It neither contacts a
// deployment server nor saves generated YAML.
func TestLiveComposeDraftWithExternalCredentialReferences(t *testing.T) {
	if os.Getenv("DRYDOCK_LIVE_COMPOSE_DRAFT") != "1" {
		t.Skip("opt-in local model test")
	}
	mux := http.NewServeMux()
	registerConversation(mux, museCompletion(fixedClient(40*time.Second)), nil)
	body := `{"mode":"deployment","phase":"prepare","target":"server","source":"github","projectName":"fixture/java-service","draftKind":"compose","repoReview":"A Maven Java 17 service uses MySQL Connector/J. The application should use a private isolated database environment and no public listeners. Artifact path, image pin and secret values are unconfirmed.","memory":{"decisions":{"java-runtime":"17","database":"mysql","infrastructure":"existing","build":"manual","delivery":"docker","monitoring":"existing","exposure":"private"}},"messages":[{"role":"user","content":"Preview the next requested local deployment file: deploy/compose.yaml"}]}`
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, localConversationRequest("/api/conversation", body))
	if w.Code != 200 {
		t.Fatalf("live draft rejected: HTTP %d", w.Code)
	}
	var draft struct{ Path, Content string }
	if json.Unmarshal(w.Body.Bytes(), &draft) != nil || draft.Path != "deploy/compose.yaml" ||
		!strings.Contains(draft.Content, "services:") || draftContainsCredential(draft.Content) {
		t.Fatal("live response did not produce a reviewable Compose draft")
	}
	t.Log("live Muse Compose draft passed the review-only credential check; nothing saved or deployed")
}
