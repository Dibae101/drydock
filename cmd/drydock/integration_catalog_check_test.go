package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestEachCatalogToolUsesTheSharedAvailabilityCheck(t *testing.T) {
	for _, tool := range integrations {
		t.Run(tool.ID, func(t *testing.T) {
			mux := http.NewServeMux()
			calls := 0
			reply := commandOutput{Status: "completed", Output: "found"}
			profile := strings.Repeat("a", 64)
			registerIntegrationCheck(mux, func(_ context.Context, target, script, scope, auth string) (commandOutput, error) {
				calls++
				expected := "if command -v '" + tool.executable + "' >/dev/null 2>&1; then printf 'found\\n'; else printf 'missing\\n'; fi"
				if script != expected || target != "server" || scope != profile || auth != "agent" {
					t.Fatalf("tool check did not preserve reviewed scope: %q", script)
				}
				return reply, nil
			}, make(chan struct{}, 1))
			check := func(origin, scope string, wantCode int, wantState string) {
				t.Helper()
				body, _ := json.Marshal(struct{ ID, Target, Profile, Auth string }{tool.ID, "server", scope, "agent"})
				r := localConversationRequest("/api/integrations/check", string(body))
				r.Header.Set("Origin", origin)
				w := httptest.NewRecorder()
				mux.ServeHTTP(w, r)
				if w.Code != wantCode {
					t.Fatalf("got %d, want %d: %s", w.Code, wantCode, w.Body.String())
				}
				if wantState != "" {
					var result commandOutput
					if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil || result.Status != wantState {
						t.Fatalf("got %q, want %q: %v", result.Status, wantState, err)
					}
				}
			}
			origin := "http://127.0.0.1:8765"
			check("https://elsewhere.example", profile, 403, "")
			check(origin, "unverified", 400, "")
			if calls != 0 {
				t.Fatal("invalid request reached the executor")
			}
			if tool.executable == "" {
				check(origin, profile, 200, "manual")
				if calls != 0 {
					t.Fatal("tool with no CLI check reached the executor")
				}
				return
			}
			check(origin, profile, 200, "found")
			reply.Output = "missing"
			check(origin, profile, 200, "missing")
			reply = commandOutput{Status: "failed", Output: "found"}
			check(origin, profile, 502, "")
			if calls != 3 {
				t.Fatalf("got %d checks, want three", calls)
			}
		})
	}
}
