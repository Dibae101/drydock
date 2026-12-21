package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestTroubleshootingLanes(t *testing.T) {
	mux := http.NewServeMux()
	modelCalls := 0
	registerTroubleshooting(mux, func(r *http.Request, turn []chatTurn) (string, error) {
		modelCalls++
		if !strings.Contains(turn[0].Content, "Jenkins") {
			t.Fatal("wrong feature reached model")
		}
		return "", fmt.Errorf("offline")
	})
	call := func(feature, msg, origin string) (int, string) {
		req := httptest.NewRequest("POST", "http://localhost:8765/api/troubleshoot", strings.NewReader(`{"feature":"`+feature+`","messages":[{"role":"user","content":"`+msg+`"}]}`))
		req.Header.Set("Origin", origin)
		req.Header.Set("X-Drydock-Conversation", "1")
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, req)
		return w.Code, w.Body.String()
	}
	origin := "http://localhost:8765"
	status, body := call("ssh", "The agent has no identities.", origin)
	if status != 200 || !strings.Contains(body, "drag") || !strings.Contains(body, "./my-server.pem") || strings.Contains(body, "YOUR_PRIVATE_KEY") {
		t.Fatalf("SSH answer %d %s", status, body)
	}
	if modelCalls != 0 {
		t.Fatal("deterministic SSH answer called model")
	}
	status, body = call("tool:jenkins", "Can this run?", origin)
	if status != 200 || !strings.Contains(body, "Jenkins") || strings.Contains(body, "ssh-add") {
		t.Fatalf("tool answer %d %s", status, body)
	}
	status, _ = call("tool:unknown", "hello", origin)
	if status != 400 {
		t.Fatal(status)
	}
	status, _ = call("ssh", "password: not-a-real-password", origin)
	if status != 400 {
		t.Fatal(status)
	}
	status, _ = call("ssh", "hi", "https://other.example")
	if status != 403 {
		t.Fatal(status)
	}
	if modelCalls != 1 {
		t.Fatal("unexpected model calls", modelCalls)
	}
}
