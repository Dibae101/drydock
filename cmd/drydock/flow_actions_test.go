package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

var testToolPlan = []flowTask{
	{"setup", "opentofu", "prepare"},
	{"build", "mix", "package"},
	{"rehearse", "podman", "rehearsal"},
	{"deploy", "nomad", "promote"},
	{"verify", "victoriametrics", "health"},
}

func TestUnfamiliarStackEvidence(t *testing.T) {
	for _, example := range []struct{ first, second, want string }{
		{"apps/cart/manifest.nu", "apps/cart/config/custom.nu", "apps/cart"},
		{"apps/cart/main.nu", "apps/cart-v2/main.nu", "apps"},
		{"services/app/main.nu", "config/setup.nu", "."},
		{"wrapper/main.nu", "wrapper/custom.nu", "wrapper"},
	} {
		roots, _, _ := analyzeFlow(map[string]string{example.first: "", example.second: ""})
		if !slices.Equal(roots, []string{example.want}) {
			t.Errorf("inferred %v, want %q", roots, example.want)
		}
	}
	_, p := workflowFixture(t, nil)
	z := workflowZIP(t, map[string]string{
		"src/large.data":  strings.Repeat("sample data\n", 12000),
		"src/large.lock":  strings.Repeat("dependencies = []\n", 3500),
		"src/main.nu":     "serve(port: 4782)",
		"src/deps.nu":     "dependencies = [web-framework]",
		"src/private.pem": "do not include",
	})
	if err := p.importSource(z, "", digestString(string(z)), "unfamiliar.zip", true); err != nil {
		t.Fatal(err)
	}
	turn := &flowTurn{}
	turns, files, err := p.contextFor("Identify the application", turn)
	if err != nil || turn.Included >= turn.Eligible || !slices.Contains(files, "source/src/main.nu") || !slices.Contains(files, "source/src/deps.nu") {
		t.Fatal("missing stack evidence from a partial bundle", files, err)
	}
	if strings.Contains(turns[1].Content, "private.pem") || strings.Contains(turns[1].Content, "do not include") {
		t.Fatal("included private file")
	}
}

func TestFlowTaskLimits(t *testing.T) {
	for _, bad := range [][]flowTask{
		{{"build", "mix; rm", "package"}},
		{{"build", "mix", "echo unsafe"}},
		{{"build", "mix", "package"}, {"deploy", "nomad", "promote"}},
		{{"verify", "nomad", "health"}, {"build", "mix", "package"}},
		testToolPlan[:4],
	} {
		if validateFlowTasks(flowConfig{Goal: "deploy", Tasks: bad}) == nil {
			t.Fatalf("accepted %v", bad)
		}
	}
	if validateFlowTasks(flowConfig{Goal: "build", Tasks: testToolPlan}) == nil {
		t.Fatal("ignored maximum scope")
	}
	if validateFlowTasks(flowConfig{Goal: "deploy", Tasks: testToolPlan, Language: "Elixir", Framework: "Phoenix"}) != nil {
		t.Fatal("rejected a new stack")
	}
	if validFlowActions([]flowActionBinding{{"build", "package", "same", "same"}}) {
		t.Fatal("write allowed as preview")
	}
}

func prepareTaskFixture(t *testing.T, model textChat, mode string) (*flowServer, *flowProject, *atomic.Int32) {
	t.Helper()
	s, p := workflowFixture(t, model)
	z := workflowZIP(t, map[string]string{
		"apps/cart/mix.exs":                  "defmodule Cart.MixProject do\nuse Mix.Project\ndefp deps, do: [{:phoenix, \"~> 1.7\"}]\nend",
		"apps/cart/lib/cart_web/endpoint.ex": "defmodule CartWeb.Endpoint do\nuse Phoenix.Endpoint, otp_app: :cart\nend",
		"apps/cart/config/runtime.exs":       "config :cart, CartWeb.Endpoint, http: [port: 4182]",
	})
	if err := p.importSource(z, "", digestString(string(z)), "cart.zip", true); err != nil {
		t.Fatal(err)
	}
	p.Target = &targetCheck{Target: "local", Reachable: true, OS: "Linux"}
	if err := p.configure(p.Config, "target"); err != nil {
		t.Fatal(err)
	}
	return s, p, taskBridge(t, s, p, testToolPlan, mode, nil)
}

func taskBridge(t *testing.T, s *flowServer, p *flowProject, tasks []flowTask, mode string, build func(flowTaskRequest) string) *atomic.Int32 {
	t.Helper()
	writes := new(atomic.Int32)
	var lists atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var call struct {
			ID     int
			Method string
			Params struct {
				Name      string
				Arguments struct {
					Request flowTaskRequest
					Plan    string
				}
			}
		}
		if e := json.NewDecoder(r.Body).Decode(&call); e != nil {
			t.Error(e)
			return
		}
		var result any
		switch call.Method {
		case "initialize":
			result = flowMap{"protocolVersion": "2025-06-18", "capabilities": flowMap{"tools": flowMap{}}}
		case "notifications/initialized":
			w.WriteHeader(202)
			return
		case "tools/list":
			methods := []flowMap{{"name": "preview", "annotations": flowMap{"readOnlyHint": mode != "unsafe"}}, {"name": "apply"}}
			if mode == "schema" && lists.Add(1) > 1 {
				methods[1]["inputSchema"] = flowMap{"type": "object", "required": []string{"new"}}
			}
			if mode == "preview-only" {
				methods = methods[:1]
			}
			result = flowMap{"tools": methods}
		case "tools/call":
			req := call.Params.Arguments.Request
			v := flowTaskResult{Request: req, Plan: digestString(string(prettyFlow(req))), State: "preview", Summary: "Check the pinned test artifact", At: time.Now().UTC()}
			if build != nil {
				v.Summary = "Compile the fixed Swift inventory fixture and verify its output."
			}
			if call.Params.Name == "apply" {
				if call.Params.Arguments.Plan != v.Plan {
					t.Error("plan mismatch")
					w.WriteHeader(400)
					return
				}
				writes.Add(1)
				v.Healthy = true
				v.State = "verified"
				v.Artifact = req.Image
				if req.Task.Stage == "build" {
					if build != nil {
						v.Artifact = build(req)
					} else {
						v.Artifact = "sha256:" + strings.Repeat("a", 64)
					}
					if req.Task.Tool == "jenkins" {
						passed, failed := 8, 0
						v.Jenkins = &jenkinsObservation{Version: "2.580.3", Job: "cart/ci", Number: 42, Result: "SUCCESS", Checkout: req.Revision, Passed: &passed, Failed: &failed, Artifact: v.Artifact}
						switch mode {
						case "mismatch":
							v.Jenkins.Checkout = strings.Repeat("b", len(req.Revision))
						case "no test report":
							v.Jenkins.Passed = nil
						case "test failures":
							failed = 1
						case "wrong artifact":
							v.Jenkins.Artifact = "sha256:" + strings.Repeat("d", 64)
						case "no evidence":
							v.Jenkins = nil
						case "test-only":
							v.Artifact = ""
							v.Jenkins.Artifact = ""
						case "stale":
							v.At = v.At.Add(-time.Hour)
						case "replay":
							v.Request.Attempt = flowID()
						}
					}
				}
				if mode == "changed" {
					v.Request.Revision = "wrong"
				}
				if mode == "restore" && req.Task.Stage == "deploy" {
					v.State = "restored"
					v.Restored = true
				}
			} else if call.Params.Name != "preview" {
				t.Error("unknown method")
			}
			result = flowMap{"structuredContent": v}
		default:
			t.Error(call.Method)
		}
		conversationJSON(w, flowMap{"jsonrpc": "2.0", "id": call.ID, "result": result})
	}))
	t.Cleanup(server.Close)
	var registry []flowBridge
	for _, task := range tasks {
		reg := flowBridge{Project: p.ID, Profile: "local", Service: "cart", Tool: task.Tool, Endpoint: server.URL, Actions: []flowActionBinding{{task.Stage, task.Action, "preview", "apply"}}}
		if task.Tool == "jenkins" && mode != "unconfigured" {
			reg.BuildProof = &jenkinsPolicy{Schema: jenkinsProofSchema, Job: "cart/ci", Version: "2.580.3", MinTests: 8, TestsOnly: mode == "test-only"}
		}
		registry = append(registry, reg)
	}
	if e := os.WriteFile(filepath.Join(filepath.Dir(s.root), "workflow-connectors.json"), prettyFlow(registry), 0600); e != nil {
		t.Fatal(e)
	}
	return writes
}

func TestFlowCustomToolExecution(t *testing.T) {
	for _, mode := range []string{"ok", "unsafe", "changed", "restore", "disconnected", "rebound", "schema", "preview-only"} {
		t.Run(mode, func(t *testing.T) {
			s, p, writes := prepareTaskFixture(t, nil, mode)
			c := p.Config
			c.Language = "Elixir"
			c.Framework = "Phoenix"
			c.Build = "mix"
			c.Component = "apps/cart"
			c.Tasks = slices.Clone(testToolPlan)
			if mode == "disconnected" {
				c.Tasks[4].Tool = "unavailable"
			}
			d := flowCall(t, s, flowInput{Action: "settings", ID: p.ID, Version: p.Version, Config: &c})
			flowCall(t, s, flowInput{Action: "review", ID: d.ID, Version: d.Version})
			if mode == "unsafe" || mode == "disconnected" || mode == "preview-only" {
				flowWait(t, p, "blocked")
				if writes.Load() != 0 {
					t.Fatal("unexpected write")
				}
				return
			}
			for i := range c.Tasks {
				d = flowWait(t, p, "review")
				if writes.Load() != int32(i) || d.Review.Kind != taskStep(i) {
					t.Fatal("out of order write or review")
				}
				if mode == "rebound" {
					file := filepath.Join(filepath.Dir(s.root), "workflow-connectors.json")
					data, err := os.ReadFile(file)
					if err != nil {
						t.Fatal(err)
					}
					if err = os.WriteFile(file, []byte(strings.ReplaceAll(string(data), `"cart"`, `"other"`)), 0600); err != nil {
						t.Fatal(err)
					}
				}
				flowCall(t, s, flowInput{Action: "approve", ID: d.ID, Version: d.Version, Review: d.Review.ID})
				if mode == "rebound" || mode == "schema" {
					flowWait(t, p, "blocked")
					if writes.Load() != 0 {
						t.Fatal("changed registry used")
					}
					return
				}
				if mode == "changed" {
					flowWait(t, p, "unknown")
					return
				}
				if mode == "restore" && i == 3 {
					flowWait(t, p, "restored")
					if writes.Load() != 4 {
						t.Fatal("tool ran after rollback")
					}
					return
				}
			}
			d = flowWait(t, p, "complete")
			if writes.Load() != 5 || !agentBatchImageID.MatchString(d.Image) {
				t.Fatal("missing approvals or image")
			}
		})
	}
}

func TestLiveModelToolPlan(t *testing.T) {
	if os.Getenv("DRYDOCK_LIVE_TOOL_PLAN") != "1" {
		t.Skip("opt-in live model planning with a loopback test MCP registration")
	}
	s, p, writes := prepareTaskFixture(t, museCompletion(fixedClient(150*time.Second)), "ok")
	msg := "What stack and port does this app use? Draft a full deployment plan with the tools connected to this project. Do not execute it."
	d := flowCall(t, s, flowInput{Action: "chat", ID: p.ID, Version: p.Version, Message: msg, Turn: flowID()})
	if len(d.Turns) != 1 || d.Turns[0].Status != "answered" || d.Turns[0].Metrics == nil {
		t.Fatal("no model answer")
	}
	turn := d.Turns[0]
	t.Logf("Live model %dms %q, draft %s", turn.Metrics.ElapsedMS, turn.Reply, prettyFlow(turn.Draft))
	v := turn.Draft
	if v == nil || !strings.Contains(strings.ToLower(v.Language), "elixir") || !strings.Contains(strings.ToLower(v.Framework), "phoenix") || v.Component != "apps/cart" || v.Port != 4182 || !slices.Equal(v.Tasks, testToolPlan) {
		t.Fatal("model did not return the expected project and task evidence")
	}
	if writes.Load() != 0 || d.Review != nil || d.Active != "" {
		t.Fatal("unexpected operation")
	}
}

// The model picks the action. Only this fixed example bridge has authority
// to compile, and only after it matches the pinned fixture and approval.
func TestLiveSwiftToolBuild(t *testing.T) {
	if os.Getenv("DRYDOCK_LIVE_SWIFT_BUILD") != "1" {
		t.Skip("opt-in Muse and local Swift compiler exercise")
	}
	swiftc, err := exec.LookPath("swiftc")
	if err != nil {
		t.Fatal("install the Swift compiler before opting in")
	}
	const source = `struct Stock {
    let initial: Int
    let reservations: [Int]
    var remaining: Int { initial - reservations.reduce(0, +) }
}
let stock = Stock(initial: 137, reservations: [4, 11, 7])
print("units=\(stock.remaining)")
`
	dir := t.TempDir()
	s, p := workflowFixture(t, museCompletion(fixedClient(150*time.Second)))
	z := workflowZIP(t, map[string]string{"inventory/main.swift": source})
	rev := digestString(string(z))
	if err = p.importSource(z, "", rev, "swift.zip", true); err != nil {
		t.Fatal(err)
	}
	d := flowCall(t, s, flowInput{Action: "target", Target: "local", ID: p.ID, Version: p.Version})
	task := flowTask{"build", "swiftc", "compile"}
	writes := taskBridge(t, s, p, []flowTask{task}, "", func(req flowTaskRequest) string {
		if req.Revision != rev || req.Task != task || req.Project != d.ID {
			return ""
		}
		if e := os.WriteFile(filepath.Join(dir, "main.swift"), []byte(source), 0600); e != nil {
			t.Error(e)
			return ""
		}
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		cmd := exec.CommandContext(ctx, swiftc, "-module-cache-path", filepath.Join(dir, "cache"), "main.swift", "-o", "stock")
		cmd.Dir = dir
		cmd.Env = []string{"HOME=" + dir, "TMPDIR=" + dir, "PATH=/usr/bin:/bin:/usr/local/bin:/opt/homebrew/bin"}
		if b, e := cmd.CombinedOutput(); e != nil {
			t.Errorf("compiler failed: %s", flowClip(string(b), 300))
			return ""
		}
		run := exec.CommandContext(ctx, filepath.Join(dir, "stock"))
		run.Dir = dir
		run.Env = cmd.Env
		if b, e := run.Output(); e != nil || string(b) != "units=115\n" {
			t.Error("unexpected inventory result")
			return ""
		}
		b, e := os.ReadFile(filepath.Join(dir, "stock"))
		if e != nil {
			t.Error(e)
			return ""
		}
		return "sha256:" + digestString(string(b))
	})
	d = flowCall(t, s, flowInput{Action: "chat", ID: d.ID, Version: d.Version, Turn: flowID(), Message: "What will this program print? Draft a build-only plan using the connected tools, and stop there."})
	turn := d.Turns[len(d.Turns)-1]
	c := turn.Draft
	if c == nil || c.Goal != "build" || !strings.EqualFold(c.Language, "Swift") || !slices.Equal(c.Tasks, []flowTask{task}) || !strings.Contains(turn.Reply, "115") || turn.Metrics == nil {
		t.Fatalf("unexpected proposal: %s %s", turn.Reply, prettyFlow(c))
	}
	t.Logf("Muse %dms: %q", turn.Metrics.ElapsedMS, turn.Reply)
	d = flowCall(t, s, flowInput{Action: "settings", ID: d.ID, Version: d.Version, Config: c})
	flowCall(t, s, flowInput{Action: "review", ID: d.ID, Version: d.Version})
	review := flowWait(t, p, "review")
	if writes.Load() != 0 || review.Review.Kind != taskStep(0) {
		t.Fatal("unexpected preapproval execution")
	}
	// Keep automatic summaries out of this build-only assertion.
	flowCall(t, s, flowInput{Action: "clear-chat", ID: d.ID, Version: d.Version})
	flowCall(t, s, flowInput{Action: "approve", ID: d.ID, Version: d.Version, Review: review.Review.ID})
	deadline := time.Now().Add(75 * time.Second)
	for time.Now().Before(deadline) {
		p.Lock()
		status, image := p.Status, p.Image
		p.Unlock()
		if status == "complete" && writes.Load() == 1 && agentBatchImageID.MatchString(image) {
			t.Logf("Swift binary returned units=115, image %s, one approved build", image)
			return
		}
		if status == "unknown" || status == "blocked" {
			t.Fatal(status)
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatal("compiler did not finish")
}

func TestToolCheckEvidence(t *testing.T) {
	for _, tc := range []struct {
		passed, failed int
		want           string
		valid          bool
	}{
		{0, 0, "", true}, {1, 0, " · 1 check passed", true}, {4, 0, " · 4 checks passed", true},
		{3, 1, "", false}, {-1, 0, "", false}, {0, -1, "", false}, {10000001, 0, "", false},
	} {
		receipt := flowTaskResult{ChecksPassed: tc.passed, ChecksFailed: tc.failed, Summary: "do not pass this arbitrary string into chat"}
		if text, ok := receipt.checkEvidence(); ok != tc.valid || text != tc.want {
			t.Errorf("counts %d / %d gave %q, %t", tc.passed, tc.failed, text, ok)
		}
	}
}

func TestToolReceiptCheckLabels(t *testing.T) {
	r := flowTaskResult{Request: flowTaskRequest{Task: flowTask{Stage: "verify"}}, ChecksPassed: 4, CheckTypes: []string{"artifact", "readiness", "request", "request"}, TemporaryServiceRemoved: true}
	if text, ok := r.checkEvidence(); !ok || !strings.Contains(text, "service readiness, application request × 2") || !strings.Contains(text, "temporary service removed") {
		t.Fatalf("%s %v", text, ok)
	}
	r.Request.Task.Stage = "deploy"
	if _, ok := r.checkEvidence(); ok {
		t.Fatal("accepted a deleted service as a deployment")
	}
	r.TemporaryServiceRemoved = false
	r.ChecksPassed = 2
	if _, ok := r.checkEvidence(); ok {
		t.Fatal("accepted inconsistent check counts")
	}
	r.ChecksPassed = 4
	r.CheckTypes[0] = "arbitrary content"
	if _, ok := r.checkEvidence(); ok {
		t.Fatal("accepted untrusted prose")
	}
}
