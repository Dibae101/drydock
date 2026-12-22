package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func TestLiveAgentWithNovelStack(t *testing.T) {
	if os.Getenv("DRYDOCK_AGENT_LIVE_PLAN") != "1" {
		t.Skip("opt-in local Muse test")
	}
	rev := strings.Repeat("7", 40)
	repo := "fixture/zig-http-service"
	cache := &agentEvidenceStore{}
	cache.remember(repo, rev, []repoReviewExcerpt{
		{Path: "build.zig", Text: "const std = @import(\"std\"); pub fn build(b: *std.Build) void { const exe=b.addExecutable(.{ .name=\"status-service\", .root_source_file=b.path(\"src/main.zig\") }); b.installArtifact(exe); }"},
		{Path: "src/main.zig", Text: "Starts a minimal HTTP status service on loopback port 8080. GET /health reports readiness. No database is referenced."},
		{Path: "README.md", Text: "For this fixture, Zig 0.14 builds it via zig build -Doptimize=ReleaseSafe. Run zig-out/bin/status-service. Never bind publicly."},
	})
	mux := http.NewServeMux()
	registerAgentPlanner(mux, museCompletion(fixedClient(49e9)), fixedClient(6e9), cache, func(agentPlanRequest) bool { return true })
	data, _ := json.Marshal(agentPlanRequest{Repo: repo, Revision: rev, Target: "server", Goal: "Draft a private test deployment plan using Docker. Keep the plan and drafts short; do not run anything.", Tools: []string{"docker"}})
	r := httptest.NewRequest("POST", "http://127.0.0.1:8765/api/agent/plan", strings.NewReader(string(data)))
	r.Header.Set("Origin", "http://127.0.0.1:8765")
	r.Header.Set("X-Drydock-Conversation", "1")
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	if w.Code != 200 {
		t.Fatalf("live plan rejected: %d %s", w.Code, w.Body.String())
	}
	var got struct {
		Plan    agentPlan
		Docs    []agentDoc
		Missing []string
	}
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || len(got.Plan.Steps) == 0 {
		t.Fatal("missing validated plan")
	}
	t.Logf("live unfamiliar-runtime plan validated: %d steps, %d drafts, %d retrieved documents, %d unavailable", len(got.Plan.Steps), len(got.Plan.Drafts), len(got.Docs), len(got.Missing))
}

func TestLiveAgentFitsDeploymentShape(t *testing.T) {
	if os.Getenv("DRYDOCK_AGENT_LIVE_PLAN") != "1" {
		t.Skip("opt-in local Muse test")
	}
	for _, tc := range []struct {
		name, goal string
		files      []repoReviewExcerpt
	}{
		{"single-python", "Plan one manually invoked batch job; no web listener, database or daemon. No changes.", []repoReviewExcerpt{
			{Path: "resize_images.py", Text: "import pathlib\nif __name__ == '__main__':\n    print(len(list(pathlib.Path('/workspace/input').glob('*.png'))))"},
		}},
		{"java-service", "Plan a private Java service in containers; prepare one short draft file; no server changes.", []repoReviewExcerpt{
			{Path: "services/status/pom.xml", Text: "<project><modelVersion>4.0.0</modelVersion><groupId>fixture</groupId><artifactId>status</artifactId><version>1.0</version><properties><maven.compiler.release>21</maven.compiler.release></properties></project>"},
			{Path: "services/status/src/main/java/fixture/Status.java", Text: "package fixture; public class Status { public static void main(String[] args) throws Exception { var server = com.sun.net.httpserver.HttpServer.create(new java.net.InetSocketAddress(8080), 0); server.createContext(\"/health\", exchange -> {exchange.sendResponseHeaders(200,-1);exchange.close();}); server.start(); } }"},
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			rev := strings.Repeat("b", 40)
			repo := "fixture/" + tc.name
			cache := &agentEvidenceStore{}
			cache.remember(repo, rev, tc.files)
			mux := http.NewServeMux()
			muse := museCompletion(fixedClient(49e9))
			registerAgentPlanner(mux, func(r *http.Request, turns []chatTurn) (string, error) {
				raw, err := muse(r, turns)
				if strings.HasPrefix(turns[0].Content, "You are Drydock agent planner") {
					var plan agentPlan
					t.Logf("synthetic response: bytes=%d strictJSON=%t", len(raw), decodeAgentOutput(raw, &plan))
					if !decodeAgentOutput(raw, &plan) && safeAgentText(raw, 6000) {
						t.Logf("synthetic response starts: %q", agentPreviewText(raw, 240))
					}
					if len(plan.Steps) > 0 {
						for _, step := range plan.Steps {
							t.Logf("synthetic action=%q evidence=%q", step.Action, step.Evidence)
						}
					}
				}
				return raw, err
			}, fixedClient(6e9), cache, func(agentPlanRequest) bool { return true })
			body, _ := json.Marshal(agentPlanRequest{Repo: repo, Revision: rev, Target: "server", Goal: tc.goal, Tools: []string{"docker"}})
			r := httptest.NewRequest("POST", "http://127.0.0.1:8765/api/agent/plan", strings.NewReader(string(body)))
			r.Header.Set("Origin", "http://127.0.0.1:8765")
			r.Header.Set("X-Drydock-Conversation", "1")
			r.Header.Set("Content-Type", "application/json")
			w := httptest.NewRecorder()
			mux.ServeHTTP(w, r)
			if w.Code != 200 {
				t.Fatalf("plan rejected: %d %s", w.Code, w.Body.String())
			}
			var got struct{ Plan agentPlan }
			if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || len(got.Plan.Steps) == 0 {
				t.Fatal("missing validated plan")
			}
			cited := false
			for _, step := range got.Plan.Steps {
				for _, id := range step.Evidence {
					if id == "source:"+tc.files[0].Path {
						cited = true
					}
				}
			}
			if !cited {
				t.Fatal("plan did not cite the pinned input")
			}
			if tc.name == "single-python" {
				for _, draft := range got.Plan.Drafts {
					lower := strings.ToLower(draft.Content)
					for _, unexpected := range []string{"expose ", "ports:", "gunicorn", "uvicorn"} {
						if strings.Contains(lower, unexpected) {
							t.Fatalf("batch job draft unexpectedly configures a web service: %q", unexpected)
						}
					}
				}
			}
			t.Logf("%s: %d validated steps, %d draft files", got.Plan.Summary, len(got.Plan.Steps), len(got.Plan.Drafts))
		})
	}
}
