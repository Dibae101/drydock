package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestTerminalDispatchesOnlyFixedReadOnlyCommands(t *testing.T) {
	mux := http.NewServeMux()
	calls := 0
	registerTerminal(mux, func(_ context.Context, target, script, scope, auth string) (commandOutput, error) {
		calls++
		if (target != "aws" && target != "server") || script != "uname -srm" || scope != strings.Repeat("a", 64) || auth != "agent" {
			t.Fatalf("unexpected dispatch: %q %q", target, script)
		}
		return commandOutput{Status: "completed", Output: "Linux example"}, nil
	})
	send := func(host, origin, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", "http://"+host+"/api/terminal/run", strings.NewReader(body))
		r.Header.Set("X-Drydock-Conversation", "1")
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Origin", origin)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		return w
	}
	host := "127.0.0.1:8765"
	origin := "http://" + host
	for _, test := range []struct {
		host, origin, body string
		want               int
	}{
		{"outside.example", "http://outside.example", `{"target":"aws","id":"system"}`, 403},
		{host, "", `{"target":"aws","id":"system"}`, 403},
		{host, origin, `{"target":"invalid","id":"system"}`, 400},
		{host, origin, `{"target":"aws","id":"system"}`, 409},
		{host, origin, `{"target":"server","id":"system"}`, 409},
		{host, origin, `{"target":"aws","id":"not-in-catalog"}`, 400},
		{host, origin, `{"target":"aws","id":"system","command":"user supplied"}`, 400},
	} {
		if got := send(test.host, test.origin, test.body).Code; got != test.want {
			t.Fatalf("got %d want %d", got, test.want)
		}
	}
	if calls != 0 {
		t.Fatalf("rejected request reached execution")
	}
	res := send(host, origin, `{"target":"aws","id":"system","auth":"agent","profile":"`+strings.Repeat("a", 64)+`"}`)
	if res.Code != 200 || calls != 1 || !strings.Contains(res.Body.String(), "Linux example") {
		t.Fatalf("missing command result: %d %s", res.Code, res.Body.String())
	}
	res = send(host, origin, `{"target":"server","id":"system","auth":"agent","profile":"`+strings.Repeat("a", 64)+`"}`)
	if res.Code != 200 || calls != 2 {
		t.Fatalf("generic server did not use bounded terminal dispatch: %d %s", res.Code, res.Body.String())
	}
}

func TestTerminalLocalSystemReadAndOutputCap(t *testing.T) {
	result, err := executeTargetCommand(context.Background(), "local", "uname -srm")
	if err != nil || result.Status != "completed" || result.Output == "" {
		t.Fatalf("system read: %+v, %v", result, err)
	}
	var bounded boundedTerminalWriter
	data := []byte(strings.Repeat("x", 14<<10))
	if n, err := bounded.Write(data); n != len(data) || err != nil || !bounded.truncated || len(bounded.text) != 12<<10 {
		t.Fatalf("output cap failed")
	}
}

func TestTerminalProfileMatchesVerifiedDestination(t *testing.T) {
	original := sshProfile{Host: "fixture.example", User: "test", Port: 22, Agent: true}
	scope := original.scope("aws")
	if !terminalProfileMatches(original, "aws", scope, "agent") {
		t.Fatal("same profile rejected")
	}
	changed := original
	changed.Host = "other.example"
	if terminalProfileMatches(changed, "aws", scope, "agent") ||
		terminalProfileMatches(original, "azure", scope, "agent") ||
		terminalProfileMatches(original, "aws", scope, "key") {
		t.Fatal("changed profile accepted")
	}
}
