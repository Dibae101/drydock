package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestChatReportsMeasuredTimeAndProviderUsage(t *testing.T) {
	for _, tc := range []struct {
		name, provider, payload string
		want                    [3]int64
	}{
		{"compatible", "compatible", `{"choices":[{"message":{"content":"Ready for the next step."}}],"usage":{"prompt_tokens":22,"completion_tokens":5,"total_tokens":27}}`, [3]int64{22, 5, 27}},
		{"anthropic", "anthropic", `{"content":[{"type":"text","text":"Ready for the next step."}],"usage":{"input_tokens":10,"cache_creation_input_tokens":3,"cache_read_input_tokens":12,"output_tokens":5}}`, [3]int64{25, 5, 30}},
		{"provider omits usage", "compatible", `{"choices":[{"message":{"content":"Ready for the next step."}}]}`, [3]int64{-1, -1, -1}},
		{"malformed usage does not hide reply", "compatible", `{"choices":[{"message":{"content":"Ready for the next step."}}],"usage":{"prompt_tokens":"invalid"}}`, [3]int64{-1, -1, -1}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := &http.Client{Transport: conversationTransport(func(*http.Request) (*http.Response, error) {
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(tc.payload))}, nil
			})}
			provider := modelProvider{name: tc.provider, endpoint: "http://127.0.0.1:17890/v1/chat/completions", model: "fixture"}
			mux := http.NewServeMux()
			registerConversation(mux, func(r *http.Request, turns []chatTurn) (string, error) {
				return provider.complete(r, client, turns, false)
			}, nil)
			w := httptest.NewRecorder()
			mux.ServeHTTP(w, localConversationRequest("/api/conversation", `{"mode":"deployment","guide":"connected","target":"server","messages":[{"role":"user","content":"What should I do next?"}]}`))
			var got struct {
				Reply   string
				Metrics *modelReplyMetrics
			}
			if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &got) != nil || got.Metrics == nil || got.Metrics.ElapsedMS < 0 || got.Reply != "Ready for the next step." {
				t.Fatalf("unexpected response %d %s", w.Code, w.Body.String())
			}
			if tc.want[0] < 0 {
				if got.Metrics.Tokens != nil {
					t.Fatal("missing token counts were invented")
				}
				return
			}
			u := got.Metrics.Tokens
			if u == nil || u.Input == nil || u.Output == nil || u.Total == nil || [3]int64{*u.Input, *u.Output, *u.Total} != tc.want {
				t.Fatalf("wrong token counts: %s", w.Body.String())
			}
		})
	}
}
