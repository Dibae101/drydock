package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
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

func TestTerminalStreamsOutputBeforeExit(t *testing.T) {
	mux := http.NewServeMux()
	finish := make(chan struct{})
	registerTerminal(mux, func(ctx context.Context, target, script, scope, auth string) (commandOutput, error) {
		if target != "local" || script != "uname -srm" {
			return commandOutput{}, errCommandProfile
		}
		emit, ok := ctx.Value(terminalEmitterKey{}).(func(string))
		if !ok {
			return commandOutput{}, errCommandProfile
		}
		writer := boundedTerminalWriter{emit: emit}
		_, _ = writer.Write([]byte("first "))
		_, _ = writer.Write([]byte("line\n"))
		select {
		case <-ctx.Done():
			return commandOutput{}, ctx.Err()
		case <-finish:
		}
		_, _ = writer.Write([]byte("last line"))
		return commandOutput{Status: "completed", Output: writer.finish()}, nil
	})
	server := httptest.NewServer(mux)
	defer server.Close()
	client := server.Client()
	client.Timeout = 2 * time.Second
	req, err := http.NewRequest(http.MethodPost, server.URL+"/api/terminal/run", strings.NewReader(`{"target":"local","id":"system"}`))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Drydock-Conversation", "1")
	req.Host = "127.0.0.1:8765" // production loopback origin, on httptest’s ephemeral socket
	req.Header.Set("Origin", "http://"+req.Host)
	req.Header.Set("Accept", terminalStreamType)
	res, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != 200 || res.Header.Get("Content-Type") != terminalStreamType {
		t.Fatalf("unexpected response %d %s", res.StatusCode, res.Header.Get("Content-Type"))
	}
	dec := json.NewDecoder(res.Body)
	var frame terminalStreamEvent
	if err := dec.Decode(&frame); err != nil || frame.Line == nil || *frame.Line != "first line" || frame.Result != nil {
		t.Fatalf("expected flushed line before exit, got %+v (%v)", frame, err)
	}
	close(finish)
	frame = terminalStreamEvent{}
	if err := dec.Decode(&frame); err != nil || frame.Line == nil || *frame.Line != "last line" {
		t.Fatalf("expected final partial line, got %+v (%v)", frame, err)
	}
	frame = terminalStreamEvent{}
	if err := dec.Decode(&frame); err != nil || frame.Result == nil || frame.Result.Output != "first line\nlast line" || frame.Result.Status != "completed" {
		t.Fatalf("expected final result, got %+v (%v)", frame, err)
	}
}
