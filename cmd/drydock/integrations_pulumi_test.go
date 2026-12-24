package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPulumiStackCheckBindsProfileAndReturnsOnlySummary(t *testing.T) {
	saved := desktopSecret
	desktopSecret = ""
	t.Cleanup(func() { desktopSecret = saved })
	const fixturePath = "/home/ubuntu/shop"
	const fixtureStack = "team/shop/dev"
	profile := strings.Repeat("a", 64)
	saw := 0
	mux := http.NewServeMux()
	registerPulumiStackCheck(mux, func(ctx context.Context, target, script, scope, auth string) (commandOutput, error) {
		saw++
		if target != "server" || scope != profile || auth != "agent" {
			t.Fatal("wrong target binding")
		}
		if _, ok := ctx.Deadline(); !ok {
			t.Fatal("unbounded stack check")
		}
		if !strings.Contains(script, "cd '"+fixturePath+"'") || !strings.Contains(script, "--show-name --stack '"+fixtureStack+"' >/dev/null") ||
			strings.Contains(script, "--show-secrets") || strings.Contains(script, "stack export") || strings.Contains(script, "stack select") {
			t.Fatal("unexpected stack probe")
		}
		return commandOutput{Status: "completed", Output: "reachable"}, nil
	}, make(chan struct{}, 1))
	send := func(target, profile, directory, stack string) *httptest.ResponseRecorder {
		body := fmt.Sprintf(`{"target":%q,"profile":%q,"auth":"agent","directory":%q,"stack":%q}`, target, profile, directory, stack)
		req := httptest.NewRequest("POST", "http://127.0.0.1:8765/api/integrations/pulumi-stack", strings.NewReader(body))
		req.Header.Set("X-Drydock-Conversation", "1")
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", "http://127.0.0.1:8765")
		out := httptest.NewRecorder()
		mux.ServeHTTP(out, req)
		return out
	}
	for _, bad := range []struct{ target, profile, directory, stack string }{
		{"server", "", fixturePath, fixtureStack}, {"server", profile, "/home/../tmp", fixtureStack},
		{"server", profile, fixturePath, "dev; something"}, {"local", profile, fixturePath, fixtureStack},
	} {
		if got := send(bad.target, bad.profile, bad.directory, bad.stack); got.Code != 400 {
			t.Fatal("invalid stack request did not fail closed", got.Code)
		}
	}
	if saw != 0 {
		t.Fatal("invalid request ran a probe")
	}
	got := send("server", profile, fixturePath, fixtureStack)
	if got.Code != 200 || saw != 1 || !strings.Contains(got.Body.String(), "could access the named stack") || strings.Contains(got.Body.String(), fixtureStack) {
		t.Fatal("unexpected stack check result", got.Code, got.Body.String())
	}
}
