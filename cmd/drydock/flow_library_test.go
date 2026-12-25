package main

import (
	"bytes"
	"context"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestSkillLibraryIntegrity(t *testing.T) {
	s, p := workflowFixture(t, nil)
	dir := filepath.Dir(s.root)
	if err := writeFlow(dir, "skills/index.json", prettyFlow([]flowSkillManifest{jenkinsSkill})); err != nil {
		t.Fatal(err)
	}
	if err := s.materializeSkills(""); err != nil {
		t.Fatal(err)
	}
	if b, err := readFlow(dir, "skills/index.json", 16384); err != nil || !bytes.Equal(b, libraryIndex()) {
		t.Fatal("expected migrated index")
	}
	found := map[string]bool{}
	for _, e := range builtinSkills {
		if found[e.ID] || e.Patterns == "" || e.Prepare == "" || e.Evidence == "" || !strings.HasPrefix(e.Guide, "https://") {
			t.Fatalf("missing or duplicate profile %q", e.ID)
		}
		found[e.ID] = true
		if e.ID == "jenkins" {
			continue
		}
		m, _ := e.assets()
		for path, hash := range m.Files {
			b, err := readFlow(dir, "skills/"+e.ID+"/"+path, 65536)
			if err != nil || digestString(string(b)) != hash {
				t.Fatal("wrong pinned bytes for", e.ID, path)
			}
		}
	}
	for _, tool := range integrations {
		if !found[tool.ID] {
			t.Fatal("missing", tool.ID)
		}
	}
	t.Log("Bundled skills", len(found))
	if skillPython() == "" {
		t.Skip("Python unavailable")
	}
	p.Files = []flowFile{{Path: "src/Program.cs"}, {Path: "app/web.csproj"}, {Path: "private/other.csproj", Excluded: true}}
	p.Revision = strings.Repeat("a", 40)
	p.Target = &targetCheck{Target: "local", Reachable: true}
	in := flowInput{ID: p.ID, Version: p.Version, Name: "dotnet"}
	r, err := p.skillCheck(context.Background(), in)
	if err != nil || !r.Pinned || !r.Target || !slices.Equal(r.Signals, []string{"app/web.csproj"}) || len(r.Stages) > 0 {
		t.Fatal("invalid evidence", r, err)
	}
	in.Name = "../dotnet"
	if _, err := p.skillCheck(context.Background(), in); err == nil {
		t.Fatal("accepted a path")
	}
	in.Name = "dotnet"
	if err := writeFlow(dir, "skills/dotnet/scripts/check.py", []byte("user edits")); err != nil {
		t.Fatal(err)
	}
	if _, err := p.skillCheck(context.Background(), in); err == nil {
		t.Fatal("accepted altered checker")
	}
	if b, _ := readFlow(dir, "skills/dotnet/scripts/check.py", 100); string(b) != "user edits" {
		t.Fatal("overwrote local edits")
	}
	if err := writeFlow(dir, "skills/index.json", []byte("edited")); err != nil {
		t.Fatal(err)
	}
	if s.checkSkills() == nil {
		t.Fatal("accepted edited index")
	}
}
func TestWorkflowCardContext(t *testing.T) {
	s, p := workflowFixture(t, func(_ *http.Request, turns []chatTurn) (string, error) {
		if !strings.Contains(turns[1].Content, `"inspectedTool":"terraform"`) || !strings.Contains(turns[1].Content, "state lineage") || !strings.Contains(turns[1].Content, "ready replicas") {
			t.Error("missing relevant tool context")
		}
		return "Review Kubernetes.\nDRYDOCK_PLAN " + `{"View":"tools","ViewTool":"kubectl"}`, nil
	})
	msg := flowInput{Action: "chat", ID: p.ID, Turn: flowID(), Message: "How does that apply to Kubernetes?", View: "tools", ViewTool: "terraform"}
	d := flowCall(t, s, msg)
	turn := d.Turns[0]
	if turn.View != "tools" || turn.ViewTool != "kubectl" || turn.Draft != nil || !slices.Contains(turn.Skills, "terraform") || !slices.Contains(turn.Skills, "kubectl") {
		t.Fatal(turn)
	}
	s.complete = func(_ *http.Request, turns []chatTurn) (string, error) {
		if strings.Contains(turns[1].Content, "forged-name") {
			t.Error("untrusted context passed through")
		}
		return "Done.\nDRYDOCK_PLAN " + `{"View":"approve","ViewTool":"../../shell"}`, nil
	}
	msg.Turn = flowID()
	msg.ViewTool = "forged-name"
	d = flowCall(t, s, msg)
	if d.Turns[1].View != "" || d.Turns[1].ViewTool != "" || d.Active != "" || d.Review != nil {
		t.Fatal("untrusted model action accepted")
	}
}

func TestInspectionBoundToCurrentWorkspace(t *testing.T) {
	_, p := workflowFixture(t, nil)
	p.Target = &targetCheck{Target: "local", Reachable: true}
	input := flowInput{Name: "git", Version: p.Version, Target: "ignored", Profile: "ignored", Auth: "ignored"}
	run := func(ctx context.Context, target, script, profile, auth string) (commandOutput, error) {
		if target != "local" || profile != "" || auth != "" || !strings.Contains(script, "command -v 'git'") {
			t.Fatal("browser selected an arbitrary probe")
		}
		return commandOutput{Status: "completed", Output: "found\n"}, nil
	}
	check, err := p.targetToolCheck(context.Background(), input, run)
	if err != nil || check.Status != "found" {
		t.Fatal(err, check)
	}
	for _, current := range []bool{true, false} {
		data := map[string]any{}
		p.toolContext("What does this mean?", &flowTurn{fromTool: "git"}, data)
		if (data["latestInspection"] != nil) != current {
			t.Fatal("inspection was missing or stale")
		}
		p.Version++
	}
	if _, err = p.targetToolCheck(context.Background(), input, run); err == nil {
		t.Fatal("accepted stale inspection")
	}
}
