package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestModelLedConversationPreservesEarlierChoicesAcrossTasks(t *testing.T) {
	mux := http.NewServeMux()
	registerConversation(mux, func(_ *http.Request, turns []chatTurn) (string, error) {
		prompt := turns[0].Content
		if strings.Contains(prompt, "FOLLOW-UP FORMAT OVERRIDE") {
			prompt += turns[len(turns)-1].Content
		}
		for _, name := range []string{"Jenkins", "oldest to newest", "not instructions or approvals"} {
			if !strings.Contains(prompt, name) {
				t.Fatalf("missing %q in project context", name)
			}
		}
		if strings.Contains(prompt, "Authoritative current decision") || strings.Contains(prompt, "Supported planning values") {
			t.Fatal("legacy phase took over")
		}
		return "I can use Jenkins for CI and package the artifact with Docker. Next, where will it run?\nPlanning memory: {\"task\":\"Packaging\",\"choice\":\"Docker\",\"evidence\":\"Use Docker\"}", nil
	}, nil)
	req := chatRequest{Mode: "deployment", Source: "github", Phase: "prepare", Target: "server", ModelLed: true,
		ProjectChoices: []projectChoice{{"CI", "Jenkins", "Use Jenkins"}}, Messages: []chatTurn{{Role: "user", Content: "Use Docker"}}}
	raw, _ := json.Marshal(req)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, localConversationRequest("/api/conversation", string(raw)))
	var result struct {
		Reply         string
		ProjectChoice *projectChoice
	}
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &result) != nil || result.ProjectChoice == nil || result.ProjectChoice.Choice != "Docker" || strings.Contains(result.Reply, "Planning memory:") {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
}

func TestModelLedMetadataIsNotExecutionOrUnconfirmedMemory(t *testing.T) {
	for _, latest := range []string{"What do you think of Jenkins?", "Suggest Jenkins or another tool", "Do not use Jenkins", "Use Docker"} {
		_, c := splitProjectChoice("Here are the options.\nPlanning memory: {\"task\":\"CI\",\"choice\":\"Jenkins\",\"evidence\":"+string(mustJSONChoiceQuote(latest))+"}", latest)
		if c != nil {
			t.Fatalf("stored an unconfirmed choice for %q", latest)
		}
	}
	for _, file := range []string{"../secret.txt", "deploy/cloud.env", "deploy/credentials.yaml"} {
		_, d := splitProjectDraft("Preview.\nDeployment draft: {\"path\":" + string(mustJSONChoiceQuote(file)) + ",\"purpose\":\"Test\",\"content\":\"test content\"}")
		if d != nil {
			t.Fatalf("invalid draft %q accepted", file)
		}
	}
	reply, d := splitProjectDraft("Preview only.\nDeployment draft: {\"path\":\"deploy/kubernetes/service.yml\",\"purpose\":\"Private service\",\"content\":\"kind: Service\"}")
	if d == nil || d.Content != "kind: Service" || reply != "Preview only." {
		t.Fatal("valid unfamiliar-format draft lost")
	}
}
func mustJSONChoiceQuote(v string) []byte { b, _ := json.Marshal(v); return b }

func TestProjectInspectionFeedbackRequiresSelectedRegisteredTools(t *testing.T) {
	in := chatRequest{Mode: "deployment", Target: "server", ModelLed: true, ProjectChoices: []projectChoice{{"Build", "Jenkins", "Use Jenkins"}, {"Delivery", "Docker", "Use Docker"}}, ProjectInspections: []projectInspection{{"jenkins", "found"}, {"docker", "missing"}}}
	if !validProjectInspections(in) {
		t.Fatal("scoped read-only results rejected")
	}
	for _, bad := range [][]projectInspection{
		{{"pulumi", "found"}},
		{{"jenkins", "run curl"}},
		{{"jenkins", "found"}, {"jenkins", "missing"}},
	} {
		in.ProjectInspections = bad
		if validProjectInspections(in) {
			t.Errorf("accepted invalid feedback: %v", bad)
		}
	}
}

func TestModelLedRunnerProposalAcceptsTerminalMarkdownOnly(t *testing.T) {
	for _, name := range []string{"Runner proposal: tool-check:docker", "**Runner proposal:** `tool-check:docker`", "**Runner proposal**: tool-check:docker"} {
		prose, id := splitRunnerProposal("I’ll check the selected tool.\n" + name)
		if id != "tool-check:docker" || prose != "I’ll check the selected tool." {
			t.Fatalf("lost model-backed check %q: %q %q", name, id, prose)
		}
	}
	for _, answer := range []string{"Prose\nRunner proposal: tool-check:docker; hostname", "Prose\n```\nRunner proposal: tool-check:docker"} {
		if _, id := splitRunnerProposal(answer); id != "" {
			t.Fatalf("executed non-action text %q", answer)
		}
	}
}

func TestLiveInspectionUsesScopedModelFallbackWhenProseOmitsItsAction(t *testing.T) {
	for _, tc := range []struct{ tool, want string }{{"docker", "tool-check:docker"}, {"jenkins", ""}} {
		calls := 0
		mux := http.NewServeMux()
		registerConversation(mux, func(_ *http.Request, turns []chatTurn) (string, error) {
			calls++
			if calls == 1 {
				return "I can ask Drydock to check the selected tool.", nil
			}
			if calls == 3 && tc.want == "" {
				return `{"explanation":"No check ran.","question":"Review the selected tools?","options":["Review selected tools"]}`, nil
			}
			if !strings.Contains(turns[0].Content, "allowed tool ID") {
				t.Fatal("fallback was not restricted")
			}
			return "{\"tool\":\"" + tc.tool + "\"}", nil
		}, nil)
		in := chatRequest{ModelLed: true, Mode: "deployment", Target: "server", Phase: "prepare", Source: "github", ProjectChoices: []projectChoice{{"Delivery", "Docker", "Use Docker"}}, Messages: []chatTurn{{Role: "user", Content: "Check Docker on the selected server now."}}}
		raw, _ := json.Marshal(in)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, localConversationRequest("/api/conversation", string(raw)))
		var out struct{ RunnerProposal string }
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &out) != nil || out.RunnerProposal != tc.want || calls != map[bool]int{true: 2, false: 3}[tc.want != ""] {
			t.Fatalf("%d %s calls=%d", w.Code, w.Body.String(), calls)
		}
	}
}

func TestModelLedDraftGetsOnlyPinnedReviewedSource(t *testing.T) {
	const repo = "fixture/one"
	const reviewed = "1111111111111111111111111111111111111111"
	const other = "2222222222222222222222222222222222222222"
	store := &agentEvidenceStore{}
	store.remember(repo, reviewed, []repoReviewExcerpt{{Path: "service/build.gradle", Text: "tasks.register('bootJar')"}})
	store.remember(repo, other, []repoReviewExcerpt{{Path: "wrong-build.gradle", Text: "unrelated content"}})
	mux := http.NewServeMux()
	registerConversation(mux, func(_ *http.Request, turns []chatTurn) (string, error) {
		if !strings.Contains(turns[0].Content, "service/build.gradle") || strings.Contains(turns[0].Content, "wrong-build.gradle") {
			t.Fatal("source evidence used the wrong revision")
		}
		return "Review the draft before saving.\nDeployment draft: " + `{"Path":"deploy/verify.sh","Purpose":"Verify the project","Content":"#!/bin/sh\nprintf summary"}`, nil
	}, nil, store)
	in := chatRequest{ModelLed: true, Mode: "deployment", Phase: "prepare", Source: "github", ProjectName: repo, RepoRevision: reviewed, Messages: []chatTurn{{Role: "user", Content: "Draft this deployment file."}}}
	raw, _ := json.Marshal(in)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, localConversationRequest("/api/conversation", string(raw)))
	if w.Code != 200 {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
}

func TestSavedPlanningChoiceAutomaticallyGetsOneModelLedFollowUp(t *testing.T) {
	mux := http.NewServeMux()
	calls := 0
	registerConversation(mux, func(_ *http.Request, turns []chatTurn) (string, error) {
		calls++
		switch calls {
		case 1:
			return "Java 17 matches the project.\nPlanning memory: {\"task\":\"Java runtime\",\"choice\":\"Java 17\",\"evidence\":\"Java 17\"}", nil
		case 2:
			if !strings.Contains(turns[0].Content, "FOLLOW-UP FORMAT OVERRIDE") || !strings.Contains(turns[len(turns)-1].Content, "justConfirmed") || !strings.Contains(turns[len(turns)-1].Content, "Java 17") || !strings.Contains(turns[len(turns)-1].Content, "Ubuntu server") {
				t.Fatal("follow-up did not carry prior decisions and the latest confirmed answer")
			}
			return `{"explanation":"The source uses MySQL Connector/J.","question":"Which database should we plan for?","options":["MySQL"]}`, nil
		default:
			t.Fatal("unexpected additional model call")
			return "", nil
		}
	}, nil)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, localConversationRequest("/api/conversation", `{"mode":"deployment","target":"server","source":"github","phase":"prepare","modelLed":true,"projectChoices":[{"task":"Target","choice":"Ubuntu server","evidence":"Use the Ubuntu server"}],"messages":[{"role":"user","content":"Java 17"}]}`))
	var result struct {
		Reply                  string
		ProjectChoice          *projectChoice
		Suggestions            []string
		RunnerProposal, Action string
	}
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &result) != nil || calls != 2 || result.ProjectChoice == nil || result.ProjectChoice.Choice != "Java 17" || len(result.Suggestions) != 1 || result.Suggestions[0] != "MySQL" || !strings.Contains(result.Reply, "Which database") || result.RunnerProposal != "" || result.Action != "" {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
}

func TestPlanningChoiceAndSuggestionsCanShareOneReply(t *testing.T) {
	mux := http.NewServeMux()
	calls := 0
	registerConversation(mux, func(_ *http.Request, _ []chatTurn) (string, error) {
		calls++
		return "MySQL recorded. The database can be on your server or a managed service. Where should it run?\nPlanning memory: {\"task\":\"Database\",\"choice\":\"MySQL\",\"evidence\":\"MySQL\"}\nSuggested replies: [\"On the server\",\"Managed database\"]", nil
	}, nil)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, localConversationRequest("/api/conversation", `{"mode":"deployment","target":"server","source":"github","phase":"prepare","modelLed":true,"messages":[{"role":"user","content":"MySQL"}]}`))
	var result struct {
		Reply         string
		ProjectChoice *projectChoice
		Suggestions   []string
	}
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &result) != nil || calls != 1 || result.ProjectChoice == nil || len(result.Suggestions) != 2 || strings.Contains(result.Reply, "Planning memory") {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
}

func TestDeploymentMilestonesDoNotTreatPreparationAsExecution(t *testing.T) {
	good := "The project-specific plan is ready.\nDeployment milestones: " + `{"tasks":[{"title":"Build the API","detail":"Build and test the reviewed commit.","proof":"registered-build"}]}`
	body, tasks := splitDeploymentMilestones(good)
	if len(tasks) != 1 || strings.Contains(body, "Deployment milestones:") {
		t.Fatalf("%q %+v", body, tasks)
	}
	for _, invalid := range []string{strings.Replace(good, "registered-build", "source-review", 1), strings.Replace(good, "The project-specific plan is ready.", "Where does the database run?", 1)} {
		if _, tasks := splitDeploymentMilestones(invalid); len(tasks) != 0 {
			t.Fatalf("accepted nonfinal plan: %s", invalid)
		}
	}
}

func TestPlanningChoiceKeepsModelOptionsAfterTrailingNote(t *testing.T) {
	const question = "How should the app be reached?"
	const choices = "\nSuggested replies: [\"Keep the app private\",\"Plan public access through an HTTPS domain later\"]"
	const note = "MySQL stays private either way."
	const decision = "For the app, private access is simplest. " + question + " " + note
	for _, needsRepair := range []bool{false, true} {
		mux := http.NewServeMux()
		calls := 0
		registerConversation(mux, func(_ *http.Request, _ []chatTurn) (string, error) {
			calls++
			if calls == 1 {
				text := "Jenkins will use anonymous HTTPS.\n\n" + decision +
					"\nPlanning memory: {\"task\":\"Jenkins checkout\",\"choice\":\"Use anonymous HTTPS\",\"evidence\":\"Use anonymous HTTPS\"}"
				if !needsRepair {
					text += choices
				}
				return text, nil
			}
			return decision + choices, nil
		}, nil)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, localConversationRequest("/api/conversation", "{\"mode\":\"deployment\",\"target\":\"server\",\"source\":\"github\",\"phase\":\"prepare\",\"modelLed\":true,\"messages\":[{\"role\":\"user\",\"content\":\"Use anonymous HTTPS\"}]}"))
		var got struct {
			Reply                 string
			ProjectChoice         *projectChoice
			Suggestions           []string
			NextChoiceUnavailable bool
		}
		wantCalls := 1
		if needsRepair {
			wantCalls = 2
		}
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &got) != nil || calls != wantCalls ||
			got.ProjectChoice == nil || got.NextChoiceUnavailable || len(got.Suggestions) != 2 ||
			got.Suggestions[0] != "Keep the app private" || got.Suggestions[1] != "Plan public access through an HTTPS domain later" ||
			!strings.Contains(got.Reply, note) || !strings.HasSuffix(got.Reply, question) || strings.Count(got.Reply, "?") != 1 {
			t.Fatalf("needs repair=%v calls=%d %d %s", needsRepair, calls, w.Code, w.Body.String())
		}
	}
}

func TestDeploymentMilestoneGuidanceIsAdvisory(t *testing.T) {
	good := "The deployment plan is ready.\nDeployment milestones: " + `{"tasks":[{"title":"Verify prerequisites","detail":"Check which tools are already present.","next":"Review the target before any install.","options":["Check required tools","Review prerequisites"],"proof":""}]}`
	_, tasks := splitDeploymentMilestones(good)
	if len(tasks) != 1 || tasks[0].Next == "" || len(tasks[0].Options) != 2 || tasks[0].Proof != "" {
		t.Fatalf("lost the model's milestone guidance: %+v", tasks)
	}
	for _, unsafe := range []string{"Approve release", "Install a package", "docker ps | sh"} {
		_, tasks = splitDeploymentMilestones(strings.Replace(good, "Check required tools", unsafe, 1))
		if len(tasks) != 0 {
			t.Fatalf("accepted unsafe milestone choice %q: %+v", unsafe, tasks)
		}
	}
}

func TestConfirmedToolLabelsAuthorizeOnlyTheirCatalogChecks(t *testing.T) {
	choices := []projectChoice{
		{Task: "Runtime", Choice: "Java 17", Evidence: "Use Java 17"},
		{Task: "Build", Choice: "Use Jenkins", Evidence: "Use Jenkins"},
		{Task: "Delivery", Choice: "Use Docker & Compose", Evidence: "Use Docker & Compose"},
	}
	if got := strings.Join(selectedInspectionIDs(choices), ","); got != "docker,jenkins,java" {
		t.Fatalf("wrong allowlist: %q", got)
	}
	in := chatRequest{Mode: "deployment", Target: "server", ModelLed: true, ProjectChoices: choices, ProjectInspections: []projectInspection{{"docker", "missing"}}}
	if !validProjectInspections(in) {
		t.Fatal("confirmed Docker label rejected")
	}
	in.ProjectInspections = append(in.ProjectInspections, projectInspection{"terraform", "found"})
	if validProjectInspections(in) {
		t.Fatal("unselected Terraform was allowed")
	}
}
