package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestProviderRequiresExplicitCheckAndUse(t *testing.T) {
	old := desktopSecret
	desktopSecret = ""
	t.Cleanup(func() { desktopSecret = old })
	const token = "dummy-provider-key-066"
	const dummyProject = "PRIVATE_PROJECT_SENTINEL"
	var calls int
	client := fixedClient(time.Second)
	client.Transport = connectorTransport(func(req *http.Request) (*http.Response, error) {
		calls++
		if req.URL.String() != "https://openrouter.ai/api/v1/chat/completions" || req.Header.Get("Authorization") != "Bearer "+token {
			t.Fatal("wrong provider endpoint or header")
		}
		body, _ := io.ReadAll(req.Body)
		if calls == 1 && strings.Contains(string(body), dummyProject) {
			t.Fatal("test prompt included project data")
		}
		if calls == 2 && !strings.Contains(string(body), dummyProject) {
			t.Fatal("configured provider did not get the requested chat")
		}
		return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{"choices":[{"message":{"content":"DRYDOCK_OK"}}]}`))}, nil
	})
	models := &modelConnection{}
	fallback := func(*http.Request, []chatTurn) (string, error) {
		t.Fatal("unexpected implicit fallback")
		return "", nil
	}
	done := models.completion(fallback, client, true)
	req := httptest.NewRequest("POST", "http://127.0.0.1:8765/api/conversation", nil)
	turns := []chatTurn{{Role: "user", Content: dummyProject}}
	if _, err := done(req, turns); !errors.Is(err, errModelConnectionRequired) {
		t.Fatal("model ran without a ready connection")
	}
	mux := http.NewServeMux()
	registerModelProviders(mux, models, true, client)
	call := func(body modelProviderInput, origin string, want int) map[string]any {
		t.Helper()
		data, _ := json.Marshal(body)
		r := httptest.NewRequest("POST", "http://127.0.0.1:8765/api/model/connection", strings.NewReader(string(data)))
		r.Header.Set("Origin", origin)
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-Drydock-Conversation", "1")
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		if w.Code != want || strings.Contains(w.Body.String(), token) {
			t.Fatalf("bad response status %d", w.Code)
		}
		out := map[string]any{}
		_ = json.Unmarshal(w.Body.Bytes(), &out)
		return out
	}
	const origin = "http://127.0.0.1:8765"
	input := modelProviderInput{Action: "test", Provider: "openrouter", Model: "vendor/model", Token: token}
	call(input, "https://outside.invalid", 403)
	if tested := call(input, origin, 200); tested["state"] != "connected" || tested["ready"] != false || tested["canUse"] != true {
		t.Fatal("testing silently switched the active model")
	}
	if restored := call(modelProviderInput{Action: "status"}, origin, 200); restored["pendingProvider"] != "openrouter" || restored["pendingModel"] != "vendor/model" || restored["ready"] != false || restored["canUse"] != true {
		t.Fatal("a completed test could not be resumed")
	}
	if _, err := done(req, turns); !errors.Is(err, errModelConnectionRequired) || calls != 1 {
		t.Fatal("test alone unlocked chat")
	}
	if selected := call(modelProviderInput{Action: "use"}, origin, 200); selected["activeProvider"] != "openrouter" || selected["ready"] != true {
		t.Fatal("selection failed")
	}
	if reply, err := done(req, turns); err != nil || reply != "DRYDOCK_OK" || calls != 2 {
		t.Fatal("selected provider did not process chat")
	}
	call(modelProviderInput{Action: "reset"}, origin, 200)
	if _, err := done(req, turns); !errors.Is(err, errModelConnectionRequired) {
		t.Fatal("reset left chat enabled")
	}
}

func TestModelEndpointPolicyAndAnthropicFormat(t *testing.T) {
	for _, address := range []string{"http://10.1.2.3:4444/v1", "http://127.0.0.1:8766/api", "https://a:b@example.org/v1", "https://example.org/v1?token=x", "https://example.org/v1/../api"} {
		if _, ok := resolveModelProvider(modelProviderInput{Provider: "compatible", BaseURL: address, Model: "test"}); ok {
			t.Fatal("unsafe endpoint accepted")
		}
	}
	if p, ok := resolveModelProvider(modelProviderInput{Provider: "compatible", BaseURL: "http://localhost:11434/v1", Model: "test"}); !ok || p.endpoint != "http://127.0.0.1:11434/v1/chat/completions" {
		t.Fatal("local Ollama-compatible endpoint not resolved")
	}
	if _, ok := resolveModelProvider(modelProviderInput{Provider: "openai", BaseURL: "https://outside.example/v1", Model: "test", Token: "dummy"}); ok {
		t.Fatal("fixed provider destination override accepted")
	}
	p, ok := resolveModelProvider(modelProviderInput{Provider: "anthropic", Model: "claude-test", Token: "dummy-claude-key"})
	if !ok {
		t.Fatal("Claude provider rejected")
	}
	client := fixedClient(time.Second)
	client.Transport = connectorTransport(func(req *http.Request) (*http.Response, error) {
		if req.URL.String() != "https://api.anthropic.com/v1/messages" || req.Header.Get("x-api-key") != "dummy-claude-key" || req.Header.Get("anthropic-version") != "2023-06-01" {
			t.Fatal("bad Anthropic request")
		}
		var payload map[string]any
		if json.NewDecoder(req.Body).Decode(&payload) != nil || payload["system"] != "fixture system" {
			t.Fatal("bad Anthropic message shape")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"content":[{"type":"text","text":"fixture response"}]}`))}, nil
	})
	req := httptest.NewRequest("POST", "http://127.0.0.1:8765/", nil)
	answer, err := p.complete(req, client, []chatTurn{{Role: "system", Content: "fixture system"}, {Role: "user", Content: "fixture user"}}, false)
	if err != nil || answer != "fixture response" {
		t.Fatal("Anthropic response not parsed")
	}
}

func TestMuseCompatibleDeadlinesAndTimeoutReporting(t *testing.T) {
	p, ok := resolveModelProvider(modelProviderInput{Provider: "compatible", BaseURL: "http://localhost:8780/v1", Model: "muse-spark-1.3"})
	if !ok || p.endpoint != museGatewayURL {
		t.Fatal("local gateway was not resolved")
	}
	for _, tc := range []struct {
		name, header string
		sample       bool
		status       int
		err          error
	}{
		{"sample transport timeout", "50000", true, 0, context.DeadlineExceeded},
		{"chat gateway timeout", "85000", false, http.StatusGatewayTimeout, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := fixedClient(time.Second)
			client.Transport = connectorTransport(func(r *http.Request) (*http.Response, error) {
				if got := r.Header.Get("x-muse-timeout-ms"); got != tc.header {
					t.Fatalf("wrong gateway timeout: %q", got)
				}
				if tc.err != nil {
					return nil, tc.err
				}
				return &http.Response{StatusCode: tc.status, Body: io.NopCloser(strings.NewReader("test fixture"))}, nil
			})
			r := httptest.NewRequest("POST", "http://127.0.0.1:8766", nil)
			_, err := p.complete(r, client, []chatTurn{{Role: "user", Content: "sample"}}, tc.sample)
			if !errors.Is(err, context.DeadlineExceeded) {
				t.Fatalf("deadline was hidden: %v", err)
			}
		})
	}
	if modelTestDeadline <= 50*time.Second || modelReplyDeadline <= 85*time.Second {
		t.Fatal("Drydock must wait longer than the local gateway")
	}
}
