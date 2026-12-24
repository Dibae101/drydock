package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"testing"
)

func TestChatScriptReviewRequiresMatchingOneUseTargetAndScript(t *testing.T) {
	mux := http.NewServeMux()
	binding := "trusted-profile"
	runs := 0
	var entered, release chan struct{}
	script := "#!/bin/bash\nprintf '%s\\n' fixture"
	resolve := func(target, profile, auth string) ([]string, string, string, error) {
		return nil, "fixture target", binding, nil
	}
	run := func(ctx context.Context, target, body, profile, auth string) (commandOutput, error) {
		runs++
		if entered != nil {
			close(entered)
			<-release
		}
		if target != "server" || !strings.Contains(body, script) || !strings.Contains(body, "/bin/bash -s") {
			t.Fatalf("wrong reviewed execution: %s", body)
		}
		ctx.Value(terminalEmitterKey{}).(func(string))("fixture")
		return commandOutput{Status: "completed", Output: "never forward raw aggregate"}, nil
	}
	registerChatScripts(mux, resolve, run)
	scope := map[string]string{"Target": "server", "Profile": "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", "Auth": "key", "Repo": "fixture/project", "Revision": strings.Repeat("b", 40)}
	call := func(path string, more map[string]string) *httptest.ResponseRecorder {
		req := map[string]string{}
		for k, v := range scope {
			req[k] = v
		}
		for k, v := range more {
			req[k] = v
		}
		raw, _ := json.Marshal(req)
		r := localConversationRequest("/api/chat-script/"+path, string(raw))
		r.Header.Set("Accept", terminalStreamType)
		r.Header.Set("Origin", "http://"+r.Host)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		return w
	}
	review := func() map[string]string {
		w := call("review", map[string]string{"Script": script})
		var out map[string]string
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &out) != nil || out["Ticket"] == "" {
			t.Fatalf("%d %s", w.Code, w.Body.String())
		}
		return map[string]string{"Ticket": out["Ticket"], "Digest": out["Digest"]}
	}
	first := review()
	if runs != 0 {
		t.Fatal("preview ran a script")
	}
	if w := call("run", map[string]string{"Ticket": first["Ticket"], "Digest": "changed"}); w.Code != 409 {
		t.Fatalf("accepted changed script: %d", w.Code)
	}
	scope["Revision"] = strings.Repeat("c", 40)
	if w := call("run", first); w.Code != 409 {
		t.Fatalf("accepted changed source revision: %d", w.Code)
	}
	scope["Revision"] = strings.Repeat("b", 40)
	scope["Auth"] = "agent"
	if w := call("run", first); w.Code != 409 {
		t.Fatalf("accepted changed SSH auth: %d", w.Code)
	}
	scope["Auth"] = "key"
	binding = "changed-target"
	if w := call("run", first); w.Code != 409 {
		t.Fatalf("accepted changed host key: %d", w.Code)
	}
	second := review()
	if w := call("run", second); w.Code != 200 || !strings.Contains(w.Body.String(), `"line":"fixture"`) || !strings.Contains(w.Body.String(), `"Status":"completed"`) || strings.Contains(w.Body.String(), "raw aggregate") {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	if w := call("run", second); w.Code != 409 || runs != 1 {
		t.Fatalf("replayed script: %d runs=%d", w.Code, runs)
	}
	third, fourth := review(), review()
	entered, release = make(chan struct{}), make(chan struct{})
	done := make(chan *httptest.ResponseRecorder, 1)
	go func() { done <- call("run", third) }()
	<-entered
	if w := call("run", fourth); w.Code != 409 {
		t.Fatalf("concurrent install should stop: %d", w.Code)
	}
	close(release)
	if w := <-done; w.Code != 200 {
		t.Fatalf("first approved run failed: %d", w.Code)
	}
	entered = nil
	if w := call("run", fourth); w.Code != 200 || runs != 3 {
		t.Fatalf("busy rejection consumed the other review: %d runs=%d", w.Code, runs)
	}
}

func TestReviewedRunnerDistinguishesSilentFailureFromUnknownTransport(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("native Windows has a separate fixed-script catalog")
	}
	for _, tc := range []struct {
		script, want string
		code         int
	}{
		{"exit 0", "completed", 0}, {"exit 7", "nonzero", 7}, {"exit 255", "", 255},
	} {
		ctx := context.WithValue(context.Background(), exactScriptExitKey{}, true)
		out, err := executeBoundTargetCommand(ctx, "local", tc.script, "", "")
		if tc.want == "" {
			if err == nil {
				t.Fatal("ambiguous 255 reported as verified")
			}
			continue
		}
		if err != nil || out.Status != tc.want || out.ExitCode == nil || *out.ExitCode != tc.code {
			t.Fatalf("%s: %+v %v", tc.script, out, err)
		}
	}
}
