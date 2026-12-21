package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestDockerPreflightCannotApplyAndRejectsLocalTargets(t *testing.T) {
	m := http.NewServeMux()
	calls := 0
	registerDockerPreflight(m, func(_ context.Context, target string) (string, error) {
		calls++
		if target != "aws" {
			t.Fatal(target)
		}
		return "simulated\n7\n", nil
	})
	for _, tt := range []struct {
		path, body string
		want       int
	}{
		{"/api/docker/preflight", `{"target":"aws"}`, 200},
		{"/api/docker/preflight", `{"target":"local"}`, 400},
		{"/api/docker/preflight", `{"target":"aws","command":"uname"}`, 400},
		{"/api/docker/install", `{"target":"aws"}`, 404},
	} {
		w := httptest.NewRecorder()
		m.ServeHTTP(w, localConversationRequest(tt.path, tt.body))
		if w.Code != tt.want {
			t.Fatalf("status %d want %d: %s", w.Code, tt.want, w.Body.String())
		}
		if tt.want == 200 && !strings.Contains(w.Body.String(), `"packageChanges":7`) {
			t.Fatalf("Missing simulation result %s", w.Body.String())
		}
	}
	if calls != 1 {
		t.Fatal(calls)
	}
}
func TestDockerPreflightResponseIsStrict(t *testing.T) {
	for _, bad := range []string{"installed extra", "simulated -2", "simulated 10000", "unexpected"} {
		if _, _, err := parseDockerPreflight(bad); err == nil {
			t.Fatalf("accepted %q", bad)
		}
	}
	if state, _, err := parseDockerPreflight("installed\n"); err != nil || state != "installed" {
		t.Fatal(state, err)
	}
	if !strings.Contains(dockerPackageProbe, "apt-get -s --no-install-recommends --no-remove install docker.io docker-compose-v2") {
		t.Fatal("probe must only simulate package changes")
	}
}
