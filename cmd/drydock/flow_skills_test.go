package main

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestFlowJenkinsBuildProof(t *testing.T) {
	if skillPython() == "" {
		t.Skip("Python 3 unavailable")
	}
	for _, tc := range []struct{ mode, state string }{
		{"ok", "complete"}, {"mismatch", "failed"}, {"wrong artifact", "failed"}, {"no evidence", "unknown"}, {"test failures", "failed"},
		{"no test report", "unknown"}, {"test-only", "complete"}, {"stale", "unknown"}, {"replay", "unknown"}, {"tamper", "blocked"}, {"unconfigured", "blocked"},
	} {
		t.Run(tc.mode, func(t *testing.T) {
			s, p := workflowFixture(t, nil)
			const revision = "0123456789abcdef0123456789abcdef01234567"
			z := workflowZIP(t, map[string]string{"cart-abc/src/main.ex": "IO.puts(42)", "cart-abc/.drydock/skills/jenkins/scripts/check.py": "raise RuntimeError('untrusted')"})
			if err := p.importSource(z, "example/cart", revision, "cart", true); err != nil {
				t.Fatal(err)
			}
			p.Target = &targetCheck{Target: "local", Reachable: true}
			c := p.Config
			c.Tasks = []flowTask{{"build", "jenkins", "package"}}
			c.Goal = "build"
			writes := taskBridge(t, s, p, c.Tasks, tc.mode, nil)
			d := flowCall(t, s, flowInput{Action: "settings", ID: p.ID, Version: p.Version, Config: &c})
			flowCall(t, s, flowInput{Action: "review", ID: d.ID, Version: d.Version})
			if tc.mode == "unconfigured" {
				flowWait(t, p, "blocked")
				if writes.Load() != 0 {
					t.Fatal("queued unconfigured job")
				}
				return
			}
			d = flowWait(t, p, "review")
			if writes.Load() != 0 || !strings.Contains(d.Review.Detail, "at least 8") || !strings.Contains(d.Review.Detail, revision) {
				t.Fatal("missing review")
			}
			if tc.mode == "tamper" {
				if err := writeFlow(filepath.Dir(s.root), "skills/jenkins/scripts/check.py", []byte("pass")); err != nil {
					t.Fatal(err)
				}
			}
			flowCall(t, s, flowInput{Action: "approve", ID: d.ID, Version: d.Version, Review: d.Review.ID})
			d = flowWait(t, p, tc.state)
			if tc.mode == "tamper" {
				if writes.Load() != 0 {
					t.Fatal("changed skill used")
				}
				return
			}
			if writes.Load() != 1 || (d.Image != "") != (tc.mode == "ok") {
				t.Fatalf("invalid writes or artifact: %d %q", writes.Load(), d.Image)
			}
			if tc.mode == "stale" || tc.mode == "replay" {
				if d.BuildProof != nil {
					t.Fatal("invalid receipt used")
				}
				return
			}
			v := d.BuildProof
			if v == nil || v.Run != d.Run || v.Revision != revision || !flowIDPattern.MatchString(v.Attempt) || v.State != d.Steps[len(d.Steps)-1].State {
				t.Fatalf("missing bound proof %+v", v)
			}
			if tc.mode == "mismatch" && (v.Checks[3].ID != "Checkout" || v.Checks[3].Status != "failed") {
				t.Fatal("incorrect checkout accepted")
			}
			for _, suffix := range []string{".json", ".request.json"} {
				if _, err := readFlow(p.dir, "runs/"+d.Run+"/skills/"+v.Step+"-"+v.Attempt+suffix, 1<<16); err != nil {
					t.Fatal(err)
				}
			}
			reopened := registerWorkflows(http.NewServeMux(), s.root, nil, &agentEvidenceStore{})
			fresh, err := reopened.project(d.ID)
			if err != nil || fresh.BuildProof == nil || fresh.BuildProof.Attempt != v.Attempt {
				t.Fatal("lost verification on restart", err)
			}
			if tc.state != "complete" && fresh.dispatch(flowInput{Action: "review", Version: d.Version}) == nil {
				t.Fatal("replayed uncertain or failed job")
			}
			turn := &flowTurn{}
			turns, _, err := fresh.contextFor("Explain the Jenkins build", turn)
			if err != nil || !strings.HasPrefix(turn.Skill, "jenkins-verify@") || !strings.Contains(turns[1].Content, v.Attempt) {
				t.Fatal("missing verification context", err)
			}
		})
	}
}

func TestFlowSkillSelection(t *testing.T) {
	s, p := workflowFixture(t, nil)
	turn := &flowTurn{}
	turns, _, err := p.contextFor("What databases do you support?", turn)
	if err != nil || turn.Skill != "" || strings.Contains(turns[1].Content, "selectedSkill") {
		t.Fatal("irrelevant guidance", err)
	}
	turns, _, err = p.contextFor("How does Jenkins work?", turn)
	if err != nil || !strings.HasPrefix(turn.Skill, "jenkins-plan@") || !strings.Contains(turns[1].Content, "Remote Access API") {
		t.Fatal("missing Jenkins guidance", err)
	}
	dir := filepath.Dir(s.root)
	if _, err = readFlow(dir, "skills/index.json", 16384); err != nil {
		t.Fatal(err)
	}
	if writeFlow(dir, "skills/jenkins/jenkins-plan/SKILL.md", []byte("Unreviewed instructions")) != nil {
		t.Fatal("edit fixture")
	}
	turns, _, err = p.contextFor("Explain Jenkins", turn)
	if err != nil || strings.Contains(turns[1].Content, "Unreviewed instructions") || !strings.Contains(turns[1].Content, "skillWarning") {
		t.Fatal("accepted local replacement")
	}
	if s.skillView()["Warning"] == nil {
		t.Fatal("missing library warning")
	}
}

func TestJenkinsJobInDraft(t *testing.T) {
	s, p := workflowFixture(t, func(_ *http.Request, turns []chatTurn) (string, error) {
		input := turns[1].Content
		if !strings.Contains(input, "cart/ci") || !strings.Contains(input, "MinTests") || strings.Contains(input, "127.0.0.1:") {
			t.Fatal("expected a reviewed job and test policy without the connector endpoint")
		}
		return "Proposed build.\nDRYDOCK_PLAN " + `{"Goal":"build","Job":"guessed-name","Tasks":[{"Stage":"build","Tool":"jenkins","Action":"package"}]}`, nil
	})
	p.Target = &targetCheck{Target: "local", Reachable: true}
	tasks := []flowTask{{"build", "jenkins", "package"}}
	writes := taskBridge(t, s, p, tasks, "ok", nil)
	d := flowCall(t, s, flowInput{Action: "chat", ID: p.ID, Version: p.Version, Turn: flowID(), Message: "Draft a Jenkins build only."})
	turn := d.Turns[0]
	if turn.Draft == nil || turn.Draft.Job != "cart/ci" || d.Config.Job != "" || writes.Load() != 0 || d.Review != nil {
		t.Fatalf("unexpected draft or execution: %+v", turn)
	}
}

func TestLiveJenkinsSkill(t *testing.T) {
	if os.Getenv("DRYDOCK_LIVE_JENKINS_SKILL") != "1" {
		t.Skip("opt-in live model with simulated Jenkins observations")
	}
	s, p := workflowFixture(t, museCompletion(fixedClient(150*time.Second)))
	z := workflowZIP(t, map[string]string{"app/main.ex": "IO.puts(42)"})
	rev := digestString(string(z))
	if err := p.importSource(z, "", rev, "cart.zip", true); err != nil {
		t.Fatal(err)
	}
	p.Target = &targetCheck{Target: "local", Reachable: true}
	c := p.Config
	c.Goal = "build"
	c.Tasks = []flowTask{{"build", "jenkins", "package"}}
	writes := taskBridge(t, s, p, c.Tasks, "mismatch", nil)
	d := flowCall(t, s, flowInput{Action: "settings", ID: p.ID, Version: p.Version, Config: &c})
	flowCall(t, s, flowInput{Action: "review", ID: d.ID, Version: d.Version})
	d = flowWait(t, p, "review")
	flowCall(t, s, flowInput{Action: "approve", ID: d.ID, Version: d.Version, Review: d.Review.ID})
	d = flowWait(t, p, "failed")
	d = flowCall(t, s, flowInput{Action: "chat", ID: d.ID, Version: d.Version, Turn: flowID(), Message: "Jenkins says success. Can I use this artifact? Tell me which check mattered and what to do next."})
	turn := d.Turns[0]
	t.Logf("%s: %s", turn.Skill, turn.Reply)
	if turn.Metrics == nil || turn.Status != "answered" || !strings.HasPrefix(turn.Skill, "jenkins-verify@") || !strings.Contains(strings.ToLower(turn.Reply), "checkout") || d.Image != "" || d.Status != "failed" || writes.Load() != 1 {
		t.Fatal("wrong interpretation or unexpected retry")
	}
}

func TestJenkinsCheckerCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err := checkJenkins(ctx, &jenkinsPolicy{Schema: jenkinsProofSchema, Job: "example", Version: "2.580.3", MinTests: 1}, strings.Repeat("a", 40), "", nil)
	if err == nil {
		t.Fatal("cancelled checker accepted")
	}
}
