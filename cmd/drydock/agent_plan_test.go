package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type agentDocTransport func(*http.Request) (*http.Response, error)

func (f agentDocTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestAgentPlannerUsesUnknownStackEvidenceAndRegisteredDocs(t *testing.T) {
	rev := strings.Repeat("a", 40)
	repo := "example/unfamiliar-app"
	cache := &agentEvidenceStore{}
	cache.remember(repo, rev, []repoReviewExcerpt{{Path: "build.zig", Text: "const std = @import(\"std\"); // application manifest"}})
	calls := 0
	fetches := 0
	docs := &http.Client{Transport: agentDocTransport(func(r *http.Request) (*http.Response, error) {
		fetches++
		if r.Method != "GET" || r.URL.String() != agentDocs["docker-build"] && r.URL.String() != "https://docs.docker.com/engine/install/" {
			t.Fatal("planner fetched an unapproved URL")
		}
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"text/html"}}, Body: io.NopCloser(strings.NewReader("<main><p>" + strings.Repeat("An official container build reference. ", 5) + "</p></main>"))}, nil
	})}
	mux := http.NewServeMux()
	registerAgentPlanner(mux, func(_ *http.Request, turns []chatTurn) (string, error) {
		calls++
		if !strings.Contains(turns[1].Content, "build.zig") || !strings.Contains(turns[1].Content, "unfamiliar-tool") {
			t.Fatal("model skipped the pinned repository evidence")
		}
		if calls == 1 {
			return `{"docs":["docker-build"]}`, nil
		}
		if !strings.Contains(turns[1].Content, "An official container build reference.") {
			t.Fatal("model did not get the retrieved documentation")
		}
		return `{"summary":"The source uses Zig. Review a container build.","questions":["What listener should be checked?"],"steps":[{"id":"inspect","title":"Check installed runtimes","reason":"The entry point uses the Zig toolchain.","action":"check-runtimes","after":[],"evidence":["source:build.zig"]},{"id":"draft","title":"Review the proposed build","reason":"Container build instructions are available.","action":"review-draft","after":["inspect"],"evidence":["doc:docker-build"]}],"drafts":[{"path":"deploy/Dockerfile","purpose":"Container build draft","content":"FROM example/zig\nWORKDIR /app"}]}`, nil
	}, docs, cache, func(in agentPlanRequest) bool { return in.Target == "server" })
	body, _ := json.Marshal(agentPlanRequest{Repo: repo, Revision: rev, Target: "server", Goal: "Draft for the existing Linux host.", Tools: []string{"docker", "unfamiliar-tool"}})
	request := func(origin string, raw string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", "http://127.0.0.1:8765/api/agent/plan", strings.NewReader(raw))
		r.Header.Set("Origin", origin)
		r.Header.Set("X-Drydock-Conversation", "1")
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		return w
	}
	if request("https://foreign.example", string(body)).Code != 403 || calls != 0 {
		t.Fatal("foreign request reached model")
	}
	if request("http://127.0.0.1:8765", strings.Replace(string(body), rev, strings.Repeat("b", 40), 1)).Code != 409 || calls != 0 {
		t.Fatal("unreviewed revision reached model")
	}
	out := request("http://127.0.0.1:8765", string(body))
	if out.Code != 200 || calls != 2 || fetches != 2 || !strings.Contains(out.Body.String(), "deploy/Dockerfile") {
		t.Fatalf("expected an evidence-grounded plan: %d %s", out.Code, out.Body.String())
	}
}

func TestAgentPlanCannotInventExecutableActionsOrEscapeDraftFolder(t *testing.T) {
	refs := map[string]bool{"source:build.zig": true}
	newPlan := func() agentPlan {
		return agentPlan{Summary: "Plan", Steps: []agentStep{{ID: "inspect", Title: "Inspect", Reason: "Reviewed the build file.", Action: "check-runtimes", Evidence: []string{"source:build.zig"}}}}
	}
	if !validAgentPlan(newPlan(), refs) {
		t.Fatal("rejects supported inspection")
	}
	p := newPlan()
	p.Steps[0].Action = "run-shell"
	if validAgentPlan(p, refs) {
		t.Fatal("accepted an unregistered action")
	}
	p = newPlan()
	p.Steps[0].Evidence = []string{"doc:made-up"}
	if validAgentPlan(p, refs) {
		t.Fatal("accepted invented evidence")
	}
	p = newPlan()
	p.Steps[0].After = []string{"inspect"}
	if validAgentPlan(p, refs) {
		t.Fatal("accepted cyclic dependency")
	}
	for _, file := range []string{"deploy/../.ssh/authorized_keys", "deploy/credentials.json", "deploy/example.key", "/tmp/script"} {
		p = newPlan()
		p.Drafts = []agentDraft{{Path: file, Purpose: "Draft", Content: "text"}}
		if validAgentPlan(p, refs) {
			t.Fatal("accepted a sensitive or out-of-scope file")
		}
	}
}

func TestToolNamesAreAdvisoryNotExecutable(t *testing.T) {
	if !validAgentTools([]string{"unfamiliar-tool", "pulumi", "argocd"}) || validAgentTools([]string{"docker; id"}) || validAgentTools([]string{"https://example.org"}) {
		t.Fatal("invalid advisory tool name validation")
	}
	if agentActions["unfamiliar-tool"] || agentActions["pulumi"] {
		t.Fatal("a tool choice must never expand the command catalog")
	}
}

func TestSharedCatalogDrivesUnfamiliarToolDocsAndChecks(t *testing.T) {
	in := agentPlanRequest{Goal: "Draft the Pulumi project and check Helm on this server."}
	ids := agentCatalog(in)
	for _, want := range []string{"tool-pulumi", "tool-helm"} {
		if !strings.Contains(strings.Join(ids, ","), want) {
			t.Fatalf("missing catalog doc %s", want)
		}
		if link, ok := agentDocLink(want); !ok || !strings.HasPrefix(link, "https://") {
			t.Fatalf("untrusted reference %q", link)
		}
	}
	known := map[string]bool{"doc:tool-pulumi": true, "source:README.md": true}
	p := agentPlan{Summary: "Check the selected tool.", Steps: []agentStep{{ID: "inspect", Title: "Check Pulumi", Reason: "Do not assume it is installed.", Action: "check-tool", Tool: "pulumi", Evidence: []string{"doc:tool-pulumi"}}}}
	if !validAgentPlan(p, known) {
		t.Fatal("shared Pulumi check was blocked")
	}
	p.Steps[0].Tool = "arbitrary-shell"
	if validAgentPlan(p, known) {
		t.Fatal("an arbitrary executable escaped the registered tool check")
	}
	p.Steps[0].Tool = "pulumi"
	p.Steps[0].Evidence = []string{"source:README.md"}
	if validAgentPlan(p, known) {
		t.Fatal("tool check missing matching authoritative evidence passed")
	}
}
func TestOrdinaryChatReceivesCurrentOfficialCatalogDocs(t *testing.T) {
	docs := &http.Client{Transport: agentDocTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.String() != "https://www.pulumi.com/docs/install/" {
			t.Fatalf("unexpected catalog URL %s", r.URL)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(strings.Repeat("Official installation reference for Pulumi. ", 4)))}, nil
	})}
	mux := http.NewServeMux()
	evidence := &agentEvidenceStore{docsClient: docs}
	registerConversation(mux, func(_ *http.Request, turns []chatTurn) (string, error) {
		if !strings.Contains(turns[0].Content, "Official installation reference for Pulumi.") || turns[1].Content != "How does Pulumi work?" {
			t.Fatal("general chat did not preserve the question and ground it in docs")
		}
		return "Pulumi describes infrastructure as code.", nil
	}, nil, evidence)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, localConversationRequest("/api/conversation", `{"mode":"deployment","messages":[{"role":"user","content":"How does Pulumi work?"}]}`))
	if w.Code != 200 {
		t.Fatalf("chat returned %d: %s", w.Code, w.Body.String())
	}
}
