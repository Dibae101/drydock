package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestDirectSetupIntentUsesVerifiedFactsAndNoToolReselection(t *testing.T) {
	mux := http.NewServeMux()
	calls := 0
	registerConversation(mux, func(_ *http.Request, turns []chatTurn) (string, error) {
		calls++
		prompt := turns[0].Content
		if !strings.Contains(prompt, `"tool":"Jenkins"`) || !strings.Contains(prompt, `"version":"24.04"`) || !strings.Contains(prompt, "Do not ask them to choose the tool or server again") {
			t.Fatalf("missing shared setup instructions")
		}
		return "Review the setup script.\nDeployment draft: " + `{"path":"deploy/setup-selected.sh","purpose":"Review setup","content":"#!/bin/sh\nset -e\nprintf fixture\n# drydock:verify\ncommand -v jenkins >/dev/null\n# drydock:complete"}`, nil
	}, nil)
	in := chatRequest{Mode: "deployment", Target: "server", Source: "github", Phase: "prepare", ModelLed: true, SetupIntent: &chatSetupIntent{"Jenkins", "ubuntu", "24.04", "x86_64"}, Messages: []chatTurn{{Role: "user", Content: "Install Jenkins on this server"}}}
	hit := func(in chatRequest) *httptest.ResponseRecorder {
		b, _ := json.Marshal(in)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, localConversationRequest("/api/conversation", string(b)))
		return w
	}
	w := hit(in)
	if w.Code != 200 || calls != 1 || !strings.Contains(w.Body.String(), `"projectDraft"`) || strings.Contains(w.Body.String(), `"runnerProposal"`) {
		t.Fatalf("%d %s calls=%d", w.Code, w.Body.String(), calls)
	}
	for _, alter := range []func(*chatRequest){
		func(r *chatRequest) { r.Target = "local" },
		func(r *chatRequest) { r.View = "tools" },
		func(r *chatRequest) { r.SetupIntent.Version = "24.04\nuntrusted instructions" },
		func(r *chatRequest) { r.SetupIntent.Tool = "different tool" },
		func(r *chatRequest) { r.Messages[0].Content = "Can I install Jenkins?" },
	} {
		next := in
		data := *in.SetupIntent
		next.SetupIntent = &data
		next.Messages = append([]chatTurn(nil), in.Messages...)
		alter(&next)
		if w := hit(next); w.Code != 400 {
			t.Fatalf("invalid context reached model: %d %s", w.Code, w.Body.String())
		}
	}
	if calls != 1 {
		t.Fatalf("invalid context called model %d times", calls)
	}
}

func TestSetupPlatformIsFixedAndServerOnly(t *testing.T) {
	mux := http.NewServeMux()
	calls := 0
	registerTerminal(mux, func(_ context.Context, target, script, profile, auth string) (commandOutput, error) {
		calls++
		if target != "server" || script != setupPlatformScript || auth != "key" || profile != strings.Repeat("a", 64) {
			t.Fatal("unbound platform check")
		}
		return commandOutput{Status: "completed", Output: "ID=ubuntu\nVERSION_ID=24.04\nARCH=x86_64"}, nil
	})
	for _, target := range []string{"local", "server"} {
		raw, _ := json.Marshal(map[string]string{"Target": target, "ID": "setup-platform", "Auth": "key", "Profile": strings.Repeat("a", 64)})
		r := localConversationRequest("/api/terminal/run", string(raw))
		r.Header.Set("Origin", "http://"+r.Host)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		if target == "local" && w.Code != 400 || target == "server" && (w.Code != 200 || !strings.Contains(w.Body.String(), "VERSION_ID=24.04")) {
			t.Fatalf("%s: %d %s", target, w.Code, w.Body.String())
		}
	}
	if calls != 1 {
		t.Fatalf("expected one fixed check, got %d", calls)
	}
}

func TestSetupDraftRejectsPartialOutputThenRepairsOrStops(t *testing.T) {
	for _, repairSucceeds := range []bool{true, false} {
		calls := 0
		mux := http.NewServeMux()
		registerConversation(mux, func(_ *http.Request, turns []chatTurn) (string, error) {
			calls++
			partial := "Jenkins setup preview.\nDeployment draft: " + `{"path":"deploy/setup.sh","purpose":"Install Jenkins","content":"#!/bin/sh\nset -e\nprintf prereq\ncommand -v java"}`
			if calls == 1 || !repairSucceeds {
				return partial, nil
			}
			if !strings.Contains(turns[0].Content, "first reply did not contain a complete setup artifact") {
				t.Fatal("missing corrective prompt")
			}
			return "Complete review.\nDeployment draft: " + `{"path":"deploy/setup.sh","purpose":"Set up the test fixture","content":"#!/bin/sh\nset -e\nprintf reviewed\n# drydock:verify\ncommand -v jenkins >/dev/null\n# drydock:complete"}`, nil
		}, nil)
		in := chatRequest{Mode: "deployment", Target: "server", Phase: "prepare", Source: "github", ModelLed: true, SetupIntent: &chatSetupIntent{"Jenkins", "ubuntu", "26.04", "x86_64"}, Messages: []chatTurn{{Role: "user", Content: "Install Jenkins"}}}
		raw, _ := json.Marshal(in)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, localConversationRequest("/api/conversation", string(raw)))
		if w.Code != 200 || calls != 2 || strings.Contains(w.Body.String(), "runnerProposal") {
			t.Fatalf("%d calls=%d %s", w.Code, calls, w.Body.String())
		}
		if repairSucceeds != strings.Contains(w.Body.String(), `"projectDraft"`) || repairSucceeds == strings.Contains(w.Body.String(), `"setupRetry"`) {
			t.Fatalf("unsafe confirmation or missing retry: %s", w.Body.String())
		}
	}
}

func TestSetupDraftMustVerifyRequestedToolNotDependency(t *testing.T) {
	d := agentDraft{Path: "deploy/setup.sh", Content: "#!/bin/sh\nset -e\nprintf review\n# drydock:verify\ncommand -v java >/dev/null\n# drydock:complete"}
	if completeChatSetupDraft(&d, "Jenkins") {
		t.Fatal("Java presence was accepted as Jenkins verification")
	}
	d.Content = strings.Replace(d.Content, "-v java", "-v jenkins", 1)
	if !completeChatSetupDraft(&d, "Jenkins") {
		t.Fatal("valid setup verification rejected")
	}
	for _, content := range []string{strings.Replace(d.Content, "# drydock:complete", "", 1), strings.Replace(d.Content, "# drydock:verify", "# drydock:verify\n# drydock:verify", 1), d.Content + "\nprintf changed"} {
		bad := d
		bad.Content = content
		if completeChatSetupDraft(&bad, "Jenkins") {
			t.Fatal("incomplete or malformed script accepted")
		}
	}
}

func TestSetupDocsKeepInstallationBlocksAfterIntroductionAndRejectOldArtifactURL(t *testing.T) {
	page := "<main>" + strings.Repeat("Introduction words. ", 450) + "<pre class=\"shell\">sudo wget https://installer.example/stable/current.key\nsudo apt install widget</pre></main>"
	commands := installationDocBlocks(page)
	if !strings.Contains(commands, "https://installer.example/stable/current.key") {
		t.Fatal("lost installation documentation after the introduction")
	}
	docs := []agentDoc{{Install: commands}}
	d := agentDraft{Content: "wget https://installer.example/stable/current.key"}
	if !groundedSetupDownloads(&d, docs) {
		t.Fatal("documented artifact refused")
	}
	d.Content = "wget https://installer.example/stable/old.key"
	if groundedSetupDownloads(&d, docs) {
		t.Fatal("stale artifact accepted")
	}
	d.Content = "wget http://installer.example/stable/current.key"
	if groundedSetupDownloads(&d, docs) {
		t.Fatal("insecure downgrade accepted")
	}
	d.Content = "apt-get install widget"
	if !groundedSetupDownloads(&d, nil) {
		t.Fatal("configured distro package was mistaken for an external URL")
	}
}

func TestScriptReceiptStaysWithTheFailedAction(t *testing.T) {
	mux := http.NewServeMux()
	calls := 0
	registerConversation(mux, func(_ *http.Request, turns []chatTurn) (string, error) {
		calls++
		var all strings.Builder
		for _, turn := range turns {
			all.WriteString(turn.Content)
		}
		if len(turns) != 2 || strings.Contains(all.String(), "Choose the public domain") || !strings.Contains(all.String(), `"exitCode":7`) || !strings.Contains(all.String(), "Fixture validation") {
			t.Fatal("receipt lost the executed action or leaked an unrelated task")
		}
		return "The fixture returned exit 7.\n\nWhich part of the failed check should we review?\nSuggested replies: [\"Review the failed check\"]", nil
	}, nil)
	code := 7
	in := chatRequest{Mode: "deployment", Source: "github", Target: "server", Phase: "prepare", ModelLed: true, RunnerEvidence: &runnerChatEvidence{Kind: "chat-script", Outcome: "exit-nonzero", Subject: "Fixture validation", ExitCode: &code}, Messages: []chatTurn{{Role: "assistant", Content: "Choose the public domain?"}, {Role: "user", Content: "Explain this result."}}}
	hit := func() *httptest.ResponseRecorder {
		raw, _ := json.Marshal(in)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, localConversationRequest("/api/conversation", string(raw)))
		return w
	}
	if w := hit(); w.Code != 200 || !strings.Contains(w.Body.String(), "Review the failed check") || strings.Contains(w.Body.String(), "runnerProposal") {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	code = 255
	if w := hit(); w.Code != 400 || calls != 1 {
		t.Fatalf("unverified transport was accepted as exit status: %d calls=%d", w.Code, calls)
	}
}
