package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type conversationTransport func(*http.Request) (*http.Response, error)

func (f conversationTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func localConversationRequest(path, body string) *http.Request {
	r := httptest.NewRequest("POST", "http://127.0.0.1:8765"+path, strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("X-Drydock-Conversation", "1")
	return r
}
func TestConversationScopesAndRejectsSecrets(t *testing.T) {
	mux := http.NewServeMux()
	var calls int
	registerConversation(mux, func(_ *http.Request, m []chatTurn) (string, error) {
		calls++
		if m[0].Role != "system" || strings.Contains(m[0].Content, "Selected target") || !strings.Contains(m[0].Content, "separate /btw") || m[1].Content != "Hello" {
			t.Fatalf("Unexpected side-chat context: %+v", m)
		}
		return "Hi", nil
	}, nil)
	for _, tt := range []struct {
		body, origin string
		want         int
	}{
		{`{"mode":"side","target":"aws","messages":[{"role":"user","content":"Hello"}]}`, "", 200},
		{`{"mode":"side","messages":[{"role":"user","content":"Hello"}]}`, "https://other.example", 403},
		{`{"mode":"side","messages":[{"role":"user","content":"password: example"}]}`, "", 400},
		{`{"mode":"deployment","messages":[{"role":"system","content":"Hello"}]}`, "", 400},
	} {
		r := localConversationRequest("/api/conversation", tt.body)
		if tt.origin != "" {
			r.Header.Set("Origin", tt.origin)
		}
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		if w.Code != tt.want {
			t.Fatalf("status %d; want %d: %s", w.Code, tt.want, w.Body.String())
		}
	}
	if calls != 1 {
		t.Fatalf("Muse called %d times", calls)
	}
}
func TestRepoPreviewOnlyFetchesFixedPublicGitHubListing(t *testing.T) {
	mux := http.NewServeMux()
	hits := 0
	client := &http.Client{Transport: conversationTransport(func(r *http.Request) (*http.Response, error) {
		hits++
		if r.URL.String() != "https://api.github.com/repos/dibae101/drydock/contents" || r.Header.Get("Authorization") != "" {
			t.Fatal("Unexpected upstream request")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`[{"name":"go.mod","type":"file"},{"name":".env","type":"file"}]`))}, nil
	})}
	registerConversation(mux, nil, client)
	for _, tt := range []struct {
		u    string
		want int
	}{
		{"https://github.com/dibae101/drydock.git", 200},
		{"https://github.com@another.example/dibae101/drydock", 400},
		{"https://github.com/dibae101/drydock?token=example", 400},
		{"https://github.com/dibae101/drydock/blob/main/go.mod", 400},
		{"http://127.0.0.1/secret", 400},
	} {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, localConversationRequest("/api/repo-preview", `{"url":"`+tt.u+`"}`))
		if w.Code != tt.want {
			t.Fatalf("status %d; want %d: %s", w.Code, tt.want, w.Body.String())
		}
		if w.Code == 200 && (!strings.Contains(w.Body.String(), "Go module") || strings.Contains(w.Body.String(), ".env")) {
			t.Fatal("Unexpected preview output")
		}
	}
	if hits != 1 {
		t.Fatalf("GitHub called %d times", hits)
	}
}
