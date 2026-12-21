package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCloudSetupUsesOfficialStepsAndIsolatedContext(t *testing.T) {
	mux := http.NewServeMux()
	calls := 0
	registerCloudSetup(mux, func(_ *http.Request, turns []chatTurn) (string, error) {
		calls++
		if len(turns) != 2 || turns[0].Role != "system" || !strings.Contains(turns[0].Content, "docs.aws.amazon.com") ||
			!strings.Contains(turns[1].Content, "When should I refresh?") {
			t.Fatalf("missing scoped setup context")
		}
		return "Refresh after browser sign-in finishes.", nil
	})
	send := func(provider, question string) (int, map[string]any) {
		body, _ := json.Marshal(map[string]any{"provider": provider, "messages": []chatTurn{{Role: "user", Content: question}}})
		req := localConversationRequest("/api/cloud/setup-chat", string(body))
		req.Header.Set("Origin", "http://127.0.0.1:8765")
		out := httptest.NewRecorder()
		mux.ServeHTTP(out, req)
		var doc map[string]any
		_ = json.Unmarshal(out.Body.Bytes(), &doc)
		return out.Code, doc
	}
	if code, data := send("aws", "Show me the sign-in steps."); code != 200 || data["GuideOnly"] != true || calls != 0 {
		t.Fatalf("offline guide failed: %d", code)
	}
	if code, _ := send("fake", "When should I refresh?"); code != 400 || calls != 0 {
		t.Fatalf("unknown provider reached model")
	}
	if code, _ := send("aws", "AWS_SECRET_ACCESS_KEY=should-not-be-sent"); code != 400 || calls != 0 {
		t.Fatalf("credential reached model")
	}
	if code, data := send("aws", "When should I refresh?"); code != 200 || data["GuideOnly"] != false || calls != 1 || data["Reply"] != "Refresh after browser sign-in finishes." {
		t.Fatalf("guided reply failed: %d %#v", code, data)
	}
}
