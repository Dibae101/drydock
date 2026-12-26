package main

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func workflowFixture(t *testing.T, model textChat) (*flowServer, *flowProject) {
	t.Helper()
	s := registerWorkflows(http.NewServeMux(), filepath.Join(t.TempDir(), "projects"), model, &agentEvidenceStore{})
	p, e := s.create("")
	if e != nil {
		t.Fatal(e)
	}
	return s, p
}
func workflowZIP(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for path, text := range files {
		f, e := z.Create(path)
		if e != nil {
			t.Fatal(e)
		}
		if _, e = f.Write([]byte(text)); e != nil {
			t.Fatal(e)
		}
	}
	if e := z.Close(); e != nil {
		t.Fatal(e)
	}
	return b.Bytes()
}
func flowRequest(body []byte) *http.Request {
	r := httptest.NewRequest("POST", "http://127.0.0.1:8765/api/workflow", bytes.NewReader(body))
	r.Header.Set("Origin", "http://"+r.Host)
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("X-Drydock-Conversation", "1")
	return r
}
func flowCall(t *testing.T, s *flowServer, in flowInput) flowData {
	t.Helper()
	w := httptest.NewRecorder()
	s.mux.ServeHTTP(w, flowRequest(prettyFlow(in)))
	if w.Code != 200 {
		t.Fatalf("%s: %d %s", in.Action, w.Code, w.Body.String())
	}
	var v flowData
	if e := json.Unmarshal(w.Body.Bytes(), &v); e != nil {
		t.Fatal(e)
	}
	return v
}
func flowWait(t *testing.T, p *flowProject, status string) flowData {
	t.Helper()
	limit := time.Now().Add(6 * time.Second)
	for {
		p.Lock()
		var v flowData
		err := json.Unmarshal(p.snapshot(), &v)
		p.Unlock()
		if err != nil {
			t.Fatal(err)
		}
		if v.Status == status && v.Active == "" {
			return v
		}
		if time.Now().After(limit) {
			t.Fatalf("want %s, got %s: %#v", status, v.Status, v.Steps)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

type workflowTransport func(*http.Request) (*http.Response, error)

func (f workflowTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestFlowImportContextAndMemory(t *testing.T) {
	pin := strings.Repeat("a", 40)
	archive := workflowZIP(t, map[string]string{
		"app-" + pin + "/Jenkinsfile":      "pipeline { agent none }",
		"app-" + pin + "/compose.yml":      "services: {}",
		"app-" + pin + "/api/Dockerfile":   "EXPOSE 8181",
		"app-" + pin + "/api/package.json": `{"name":"store-api"}`,
		"app-" + pin + "/api/.env":         "TOKEN=hidden-value",
		"app-" + pin + "/api/main.js":      "// password=hidden-value\nconsole.log(1)",
	})
	var count int
	s, p := workflowFixture(t, func(r *http.Request, turns []chatTurn) (string, error) {
		count++
		req := turns[1].Content
		for _, want := range []string{"api/package.json", "compose.yml", "Jenkinsfile", "Dockerfile", "references/design.md p.1", "keep private", pin, "store-api"} {
			if !strings.Contains(req, want) {
				t.Errorf("missing %q", want)
			}
		}
		for _, priv := range []string{"hidden-value", "local-only", "private-notes.txt", "api/.env"} {
			if strings.Contains(req, priv) {
				t.Errorf("leak: %s", priv)
			}
		}
		if count == 1 {
			return "Current evidence says to keep it private.\nDRYDOCK_PLAN {broken metadata", nil
		}
		return "Use /ready.\nDRYDOCK_PLAN {\"Health\":\"/ready\",\"Suggestions\":[\"Why /ready?\"]}", nil
	})
	s.client.Transport = workflowTransport(func(r *http.Request) (*http.Response, error) {
		var data []byte
		switch r.URL.String() {
		case "https://api.github.com/repos/demo/shop/commits?per_page=1":
			data = []byte(`[{"sha":"` + pin + `"}]`)
		case "https://codeload.github.com/demo/shop/zip/" + pin:
			data = archive
		default:
			t.Fatalf("request %s", r.URL)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(data))}, nil
	})
	v := flowCall(t, s, flowInput{Action: "github", ID: p.ID, Repo: "https://github.com/demo/shop"})
	if v.Config.Build != "node" || v.Config.Port != 8181 || v.Config.CI != "jenkins" || v.Config.Component != "api" {
		t.Fatalf("defaults: %+v", v.Config)
	}
	if err := p.addReference(t.Context(), "design.md", []byte("keep private"), true); err != nil {
		t.Fatal(err)
	}
	if err := p.addReference(t.Context(), "private-notes.txt", []byte("local-only"), false); err != nil {
		t.Fatal(err)
	}
	in := flowInput{Action: "chat", ID: p.ID, Message: "Use Jenkins, no Docker", Turn: flowID(), Version: p.Version}
	v = flowCall(t, s, in)
	flowCall(t, s, in)
	if count != 1 || v.Config.Docker || v.Turns[0].Reply != "Current evidence says to keep it private." || v.Turns[0].Draft != nil {
		t.Fatal("reply lost or side effect duplicated")
	}
	in.Message = "What should I use for a health check?"
	in.Version = v.Version
	in.Turn = flowID()
	v = flowCall(t, s, in)
	if v.Turns[1].Draft == nil || v.Turns[1].Draft.Health != "/ready" || v.Version != in.Version || v.Config.Health != "" {
		t.Fatal("suggestion must remain a draft")
	}
	s2 := registerWorkflows(http.NewServeMux(), s.root, nil, &agentEvidenceStore{})
	restored := flowCall(t, s2, flowInput{Action: "state", ID: p.ID})
	if restored.Config.Docker || len(restored.Turns) != 2 || restored.Revision != pin || len(restored.Decisions) == 0 {
		t.Fatal("memory did not survive restart")
	}
	if err := writeFlow(p.dir, p.sourcePath("api/main.js"), []byte("changed")); err != nil {
		t.Fatal(err)
	}
	in.Turn = flowID()
	if err := p.chat(flowRequest(nil), in); err == nil || count != 2 {
		t.Fatal("answered from stale source")
	}
}

func TestFlowBoundaries(t *testing.T) {
	s, p := workflowFixture(t, nil)
	for _, name := range []string{"../escape", "/tmp/out", "source/../x", "bad\\name"} {
		if err := writeFlow(p.dir, name, []byte("bad")); err == nil {
			t.Fatal(name)
		}
	}
	if e := os.Symlink(t.TempDir(), filepath.Join(p.dir, "link")); e == nil {
		if e = writeFlow(p.dir, "link/out", nil); e == nil {
			t.Fatal("symlink escaped")
		}
	}
	if p.importSource(workflowZIP(t, map[string]string{"../secret": "not safe"}), "", strings.Repeat("e", 64), "zip", false) == nil {
		t.Fatal("unsafe archive accepted")
	}
	w := httptest.NewRecorder()
	r := flowRequest(prettyFlow(flowInput{Action: "list"}))
	r.Header.Set("Origin", "https://other.example")
	s.mux.ServeHTTP(w, r)
	if w.Code != 403 {
		t.Fatal(w.Code)
	}
	if p.validate(flowConfig{Goal: "deploy", Environment: "../invalid"}) == nil {
		t.Fatal("environment escaped")
	}
	if e := p.chat(flowRequest(nil), flowInput{Message: "password=unsafe", Turn: flowID()}); e == nil {
		t.Fatal("accepted a secret")
	}
}
func TestFlowLocalReleaseAndChangedApproval(t *testing.T) {
	s, p := workflowFixture(t, nil)
	zipdata := workflowZIP(t, map[string]string{"site/index.html": "local fixture", "site/style.css": "body{}"})
	path := "http://127.0.0.1:8765/api/workflow/upload?id=" + p.ID + "&kind=source&name=site.zip&version=0"
	req := httptest.NewRequest("POST", path, bytes.NewReader(zipdata))
	req.Header = flowRequest(nil).Header
	w := httptest.NewRecorder()
	s.mux.ServeHTTP(w, req)
	if w.Code != 200 {
		t.Fatal(w.Body.String())
	}
	turns, _, e := p.contextFor("read", &flowTurn{})
	if e != nil || strings.Contains(turns[1].Content, "local fixture") {
		t.Fatal("private code sent to model")
	}
	v := flowCall(t, s, flowInput{Action: "target", Target: "local", ID: p.ID, Version: p.Version})
	flowCall(t, s, flowInput{Action: "review", ID: v.ID, Version: v.Version})
	v = flowWait(t, p, "review")
	if v.Review.Kind != "release" || v.Image == "" || v.Preview != "" {
		t.Fatal("unexpected release")
	}
	in := flowInput{Action: "approve", ID: v.ID, Review: v.Review.ID, Version: v.Version}
	file := v.Deploy[0].Path
	original, _ := readFlow(p.dir, file, 512<<10)
	if e = writeFlow(p.dir, file, []byte("{}")); e != nil {
		t.Fatal(e)
	}
	if p.dispatch(in) == nil {
		t.Fatal("drift accepted")
	}
	if e = writeFlow(p.dir, file, original); e != nil {
		t.Fatal(e)
	}
	if p.dispatch(in) == nil {
		t.Fatal("stale approval accepted after drift")
	}
	flowCall(t, s, flowInput{Action: "review", ID: v.ID, Version: v.Version})
	v = flowWait(t, p, "review")
	in.Review = v.Review.ID
	flowCall(t, s, in)
	v = flowWait(t, p, "complete")
	if p.dispatch(in) == nil {
		t.Fatal("approval replay")
	}
	res, e := http.Get(v.Preview)
	if e != nil {
		t.Fatal(e)
	}
	got, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if string(got) != "local fixture" || !strings.Contains(res.Header.Get("Content-Security-Policy"), "sandbox") {
		t.Fatal("wrong static release")
	}
	v = flowCall(t, s, flowInput{ID: v.ID, Action: "stop", Version: v.Version})
	if v.Preview != "" {
		t.Fatal("still serving")
	}
}
func TestFlowControllerChain(t *testing.T) {
	s, p := workflowFixture(t, nil)
	p.Target = &targetCheck{Target: "server", Reachable: true, SSHScope: strings.Repeat("a", 64), SSHAuth: "agent"}
	rev := strings.Repeat("b", 40)
	if err := p.importSource(workflowZIP(t, map[string]string{"repo/app/go.mod": "module app"}), "owner/demo", rev, "demo", true); err != nil {
		t.Fatal(err)
	}
	c := p.Config
	c.CI = "registered"
	if err := p.configure(c, "settings"); err != nil {
		t.Fatal(err)
	}
	image := "sha256:" + strings.Repeat("9", 64)
	var builds atomic.Int32
	s.mux.HandleFunc("/api/agent/", func(w http.ResponseWriter, r *http.Request) {
		var in agentBatchRequest
		if !decodeLocalJSON(w, r, &in) || in.Revision != rev || in.Profile != strings.Repeat("a", 64) {
			t.Error("missing binding")
			return
		}
		if strings.HasSuffix(r.URL.Path, "/preview") {
			conversationJSON(w, flowReceipt{Ticket: "private", Expires: time.Now().Add(time.Minute), Runner: "test", Image: image, Plan: serviceReleasePlan{Image: image, Previous: "initial", Candidate: "new"}})
			return
		}
		if in.Ticket != "private" {
			t.Error("no single use ticket")
		}
		switch r.URL.Path {
		case "/api/agent/build/run":
			builds.Add(1)
			fmt.Fprintln(w, `{"line":"Building the approved revision"}`)
			w.(http.Flusher).Flush()
			fmt.Fprintf(w, `{"result":{"Status":"build-reported","Image":"%s"}}`, image)
			w.(http.Flusher).Flush()
		case "/api/agent/rehearsal/run":
			conversationJSON(w, flowReceipt{Status: "passed", CleanupVerified: true})
		case "/api/agent/service-release/apply":
			conversationJSON(w, flowReceipt{Status: "previous-verified"})
		default:
			t.Errorf("unexpected runner path %s", r.URL.Path)
		}
	})
	flowCall(t, s, flowInput{Action: "review", ID: p.ID, Version: p.Version})
	for _, step := range []string{"build", "rehearsal", "release"} {
		v := flowWait(t, p, "review")
		if v.Review.Kind != step || strings.Contains(string(prettyFlow(v)), `"Ticket":`) {
			t.Fatal("wrong review")
		}
		flowCall(t, s, flowInput{Action: "approve", ID: v.ID, Review: v.Review.ID, Version: v.Version})
	}
	v := flowWait(t, p, "restored")
	if builds.Load() != 1 || v.Review != nil || !strings.Contains(string(prettyFlow(v.Events)), "Building the approved revision") {
		t.Fatal("lost task evidence")
	}
}
func TestFlowChatWhileBusy(t *testing.T) {
	started, finish := make(chan struct{}), make(chan struct{})
	_, p := workflowFixture(t, func(_ *http.Request, _ []chatTurn) (string, error) {
		close(started)
		<-finish
		return "A useful response.\nDRYDOCK_PLAN {\"CI\":\"jenkins\"}", nil
	})
	done := make(chan error, 1)
	go func() { done <- p.chat(flowRequest(nil), flowInput{Turn: flowID(), Message: "Explain the plan"}) }()
	<-started
	p.Lock()
	c := p.Config
	c.Goal = "setup"
	c.Tools = []string{"git"}
	if e := p.configure(c, "settings"); e != nil {
		t.Fatal(e)
	}
	p.Unlock()
	close(finish)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if p.Turns[0].Draft != nil || p.Turns[0].Reply != "A useful response." {
		t.Fatal("stale directive or lost prose")
	}
}
func TestFlowMCP(t *testing.T) {
	_, p := workflowFixture(t, nil)
	called := 0
	bridge := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var msg struct {
			Method string
			ID     int
		}
		if json.NewDecoder(r.Body).Decode(&msg) != nil {
			t.Error("invalid request")
		}
		called++
		var result any
		switch msg.Method {
		case "initialize":
			result = flowMap{"protocolVersion": "2025-06-18", "capabilities": flowMap{"tools": flowMap{}}}
		case "notifications/initialized":
			w.WriteHeader(202)
			return
		case "tools/list":
			result = flowMap{"tools": []flowMap{{"name": "drydock_loki_status", "annotations": flowMap{"readOnlyHint": true}}}}
		case "tools/call":
			result = flowMap{"structuredContent": flowObservation{Service: "api", Image: "image", Revision: "revision", At: time.Now(), Healthy: true, Count: 2}}
		default:
			t.Error(msg.Method)
		}
		conversationJSON(w, flowMap{"jsonrpc": "2.0", "id": msg.ID, "result": result})
	}))
	defer bridge.Close()
	w := flowWork{project: p, flowData: flowData{Revision: "revision", Image: "image"}}
	reg := flowBridge{Service: "api", Tool: "loki", Endpoint: bridge.URL}
	v, err := w.readMCP(context.Background(), reg)
	if err != nil || v.Count != 2 || called != 4 {
		t.Fatal("MCP verification failed", err)
	}
}

func TestFlowPlaybook(t *testing.T) {
	b := prettyFlow(flowPlaybook(flowConfig{CI: "jenkins", Docker: true, Tools: []string{"git"}}))
	for _, required := range []string{"ansible.builtin.apt", "JENKINS_LISTEN_ADDRESS=127.0.0.1", "policy_rc_d", "ansible.builtin.uri", "docker.io"} {
		if !bytes.Contains(b, []byte(required)) {
			t.Errorf("missing %s", required)
		}
	}
	if bytes.Contains(b, []byte("ansible.builtin.shell")) || bytes.Contains(b, []byte("ansible.builtin.command")) {
		t.Error("imperative playbook")
	}
	bin := flowAnsible()
	if bin != "" {
		if err := validateHostPlan(t.Context(), bin, b); err != nil {
			t.Fatal(err)
		}
	}
}

func TestFlowReconcile(t *testing.T) {
	_, p := workflowFixture(t, nil)
	if e := p.configure(p.Config, "settings"); e != nil {
		t.Fatal(e)
	}
	c := p.Config
	c.CI = "jenkins"
	name := "deploy/environments/staging/settings.json"
	if writeFlow(p.dir, name, prettyFlow(c)) != nil {
		t.Fatal("write")
	}
	v, err := p.inspectDeploy()
	if err != nil || v.Config == nil || len(v.Changes) != 1 {
		t.Fatal("no diff")
	}
	in := flowInput{Action: "reconcile", Hash: v.Hash, Version: p.Version, Kind: "adopt"}
	if err = p.reconcile(in); err != nil {
		t.Fatal(err)
	}
	if p.Config.CI != "jenkins" || p.Version != 2 || p.verifyInputs() != nil {
		t.Fatal("not regenerated")
	}
	if p.reconcile(in) == nil {
		t.Fatal("unexpected second adoption")
	}
	if b, err := readFlow(p.dir, ".internal/recovered/"+v.Hash+"/"+name, 10240); err != nil || !bytes.Equal(b, prettyFlow(c)) {
		t.Fatal("recovery copy missing")
	}
}
func TestFlowArchiveOptInAndFollowup(t *testing.T) {
	gateway := "http://127.0.0.1:12988/v1/chat/completions"
	t.Setenv("DRYDOCK_ARCHIVE_GATEWAY", gateway)
	var calls int
	_, p := workflowFixture(t, func(r *http.Request, turns []chatTurn) (string, error) {
		calls++
		msg := map[string]any{}
		attachFlowArchive(r, modelProvider{name: "compatible", endpoint: "https://elsewhere.invalid"}, msg)
		if len(msg) > 0 {
			t.Error("archive sent to wrong destination")
		}
		attachFlowArchive(r, modelProvider{name: "compatible", endpoint: gateway}, msg)
		raw := msg["drydock_archive"].(flowMap)["data"].([]byte)
		z, e := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
		if e != nil || len(z.File) != 2 {
			t.Fatal("archive policy")
		}
		if strings.Contains(turns[1].Content, "internal-value") {
			t.Fatal("example value escaped")
		}
		if calls == 1 {
			return "I need to check the other file.\nDRYDOCK_PLAN {\"Read\":[\"source/docs.txt\",\"source/.env\"]}", nil
		}
		if len(turns) != 4 || !strings.Contains(turns[3].Content, "settings detail") || strings.Contains(turns[3].Content, "unshared") {
			t.Fatal("file read scope")
		}
		return "Read the extra file.", nil
	})
	b := workflowZIP(t, map[string]string{"docs.txt": "settings detail", ".env": "unshared", ".env.example": "SERVICE_URL=internal-value"})
	if err := p.importSource(b, "", digestString(string(b)), "app.zip", true); err != nil {
		t.Fatal(err)
	}
	if err := p.chat(flowRequest(nil), flowInput{Version: p.Version, Message: "Review the documentation", Turn: flowID()}); err != nil {
		t.Fatal(err)
	}
	if calls != 2 || p.Turns[0].Reply != "Read the extra file." || !strings.Contains(p.Turns[0].ContextMode, "ZIP") {
		t.Fatal("missing response")
	}
}

func TestFlowJenkinsOnlyAndRestart(t *testing.T) {
	s, p := workflowFixture(t, nil)
	c := flowIntent(flowConfig{Goal: "deploy", Docker: true, Monitor: true, Logs: true, Environment: "staging", Tools: []string{"git"}}, "Set up Jenkins only")
	if c.CI != "jenkins" || c.Goal != "setup" || c.Docker || c.Monitor || c.Logs || len(c.Tools) != 0 {
		t.Fatal("unexpected extra work")
	}
	p.Target = &targetCheck{Target: "local", OS: "test", Reachable: true}
	if e := p.configure(c, "chat"); e != nil {
		t.Fatal(e)
	}
	if len(p.Steps) != 2 || p.Steps[1].Tool != "jenkins" || p.statusOf("release") != "" {
		t.Fatalf("wrong scope: %+v", p.Steps)
	}
	p.Active = "host"
	p.step("host", "running", "Checking Jenkins")
	p.pending = &flowTicket{token: "unused"}
	p.Review = &flowReview{ID: flowID(), Kind: "host", Digest: p.Digest}
	if e := p.save(); e != nil {
		t.Fatal(e)
	}
	again := registerWorkflows(http.NewServeMux(), s.root, nil, &agentEvidenceStore{})
	v := flowCall(t, again, flowInput{Action: "state", ID: p.ID})
	if v.Active != "" || v.Review != nil || v.Status != "paused" || v.Steps[1].State != "unknown" || v.Steps[1].Attempt != 1 {
		t.Fatalf("bad restart: %+v", v.Steps)
	}
	flowCall(t, again, flowInput{Action: "resume", ID: p.ID, Version: v.Version})
	restored, e := again.project(p.ID)
	if e != nil || restored.dispatch(flowInput{Action: "review", Version: v.Version}) == nil {
		t.Fatal("must reconcile instead of replaying")
	}
}

func TestFlowPDFPages(t *testing.T) {
	// Small, independently constructed two-page fixture. No system font or network dependency.
	var raw bytes.Buffer
	raw.WriteString("%PDF-1.4\n")
	offsets := []int{0}
	obj := func(data string) {
		n := len(offsets)
		offsets = append(offsets, raw.Len())
		fmt.Fprintf(&raw, "%d 0 obj\n%s\nendobj\n", n, data)
	}
	obj("<< /Type /Catalog /Pages 2 0 R >>")
	obj("<< /Type /Pages /Count 2 /Kids [3 0 R 4 0 R] >>")
	for i := 0; i < 2; i++ {
		obj(fmt.Sprintf("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Resources << /Font << /F1 5 0 R >> >> /Contents %d 0 R >>", i+6))
	}
	obj("<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>")
	for _, text := range []string{"Use port 8443", "Check health at /ready"} {
		stream := "BT /F1 12 Tf 72 720 Td (" + text + ") Tj ET\n"
		obj(fmt.Sprintf("<< /Length %d >>\nstream\n%sendstream", len(stream), stream))
	}
	xref := raw.Len()
	fmt.Fprintf(&raw, "xref\n0 %d\n0000000000 65535 f \n", len(offsets))
	for _, at := range offsets[1:] {
		fmt.Fprintf(&raw, "%010d 00000 n \n", at)
	}
	fmt.Fprintf(&raw, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(offsets), xref)
	_, p := workflowFixture(t, nil)
	if e := p.addReference(t.Context(), "design.pdf", raw.Bytes(), true); e != nil {
		if strings.Contains(e.Error(), "Poppler") {
			t.Skip("pdftotext unavailable")
		}
		t.Fatal(e)
	}
	if p.References[0].Pages != 2 {
		t.Fatal("page count")
	}
	turns, files, e := p.contextFor("Where should I check health?", &flowTurn{})
	if e != nil || !strings.Contains(strings.Join(files, ","), "references/design.pdf p.2") || !strings.Contains(turns[1].Content, "/ready") {
		t.Fatal("PDF evidence missing", files, e)
	}
	in := flowInput{Version: p.Version, File: p.References[0].ID}
	if e = p.removeReference(in); e != nil {
		t.Fatal(e)
	}
	turns, _, e = p.contextFor("Where should I check health?", &flowTurn{})
	if e != nil || strings.Contains(turns[1].Content, "/ready") {
		t.Fatal("removed reference still in context")
	}
}

func TestFlowStopConditions(t *testing.T) {
	_, p := workflowFixture(t, nil)
	for _, example := range []struct{ msg, goal, last string }{
		{"Build only", "build", "build"},
		{"Deploy the API but stop after rehearsal", "rehearse", "rehearsal"},
		{"Rehearse but do not deploy", "rehearse", "rehearsal"},
		{"Do not deploy", "analyze", "github"},
	} {
		c := flowIntent(flowConfig{Goal: "deploy", Monitor: true, Logs: true, Environment: "staging"}, example.msg)
		if c.Goal != example.goal {
			t.Fatalf("wrong goal for %q: %s", example.msg, c.Goal)
		}
		if e := p.configure(c, "chat"); e != nil {
			t.Fatal(e)
		}
		if p.Steps[len(p.Steps)-1].ID != example.last {
			t.Fatal("scope escaped", p.Steps)
		}
		for _, file := range p.Deploy {
			if strings.HasSuffix(file.Path, "release.json") {
				t.Fatal("unexpected release file")
			}
		}
	}
}

func TestGuidanceNeverSpeaksOrActsForUser(t *testing.T) {
	_, p := workflowFixture(t, func(_ *http.Request, turns []chatTurn) (string, error) {
		if !strings.Contains(turns[1].Content, flowGuidance["tools"]) {
			t.Error("wrong built-in prompt")
		}
		return "Consider Go.\nDRYDOCK_PLAN {\"Language\":\"Go\",\"View\":\"settings\",\"Next\":\"inspect\"}", nil
	})
	req := httptest.NewRequest("POST", "/api/workflow", nil)
	in := flowInput{Kind: "tools", Version: p.Version, Turn: flowID(), Message: "approve"}
	if err := p.chat(req, in); err == nil {
		t.Fatal("arbitrary hidden message accepted")
	}
	in.Message = ""
	if err := p.chat(req, in); err != nil {
		t.Fatal(err)
	}
	turn := p.Turns[0]
	if turn.Guidance != "tools" || turn.Draft == nil || turn.Draft.Language != "Go" || turn.View != "" || p.Version != in.Version || p.Config.Language != "" || p.Active != "" || p.Review != nil {
		t.Fatalf("guidance changed workflow or lost draft: %+v", turn)
	}
	bundle, _, err := p.contextFor("next", &flowTurn{})
	if err != nil || strings.Contains(bundle[1].Content, flowGuidance["tools"]) || !strings.Contains(bundle[1].Content, "Consider Go.") {
		t.Fatal("history must retain the answer without fabricating a user request", err)
	}
}
