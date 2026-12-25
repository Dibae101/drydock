package main

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func grantTestSkill(t *testing.T, s *flowServer, p *flowProject, skill executionSkill) string {
	t.Helper()
	dir := filepath.Dir(s.root)
	b := prettyFlow(skill)
	name := "skills/" + skill.Tool + "/execution.json"
	if err := writeFlow(dir, name, b); err != nil {
		t.Fatal(err)
	}
	grant := executionGrant{p.ID, "local", skill.Tool, digestString(string(b))}
	if err := writeFlow(dir, "workflow-executors.json", prettyFlow([]executionGrant{grant})); err != nil {
		t.Fatal(err)
	}
	return name
}

func TestExecutionSkillGit(t *testing.T) {
	if flowAnsible() == "" {
		t.Skip("requires ansible-playbook")
	}
	s, p := workflowFixture(t, nil)
	p.Target = &targetCheck{Target: "local", Reachable: true}
	c := p.Config
	c.Goal = "setup"
	c.Tasks = []flowTask{{"setup", "git", "check-version"}}
	if err := p.configure(c, "user"); err != nil {
		t.Fatal(err)
	}
	flowCall(t, s, flowInput{Action: "review", ID: p.ID, Version: p.Version})
	d := flowWait(t, p, "review")
	if !strings.Contains(d.Review.Detail, "git --version") {
		t.Fatal(d.Review)
	}
	flowCall(t, s, flowInput{Action: "approve", ID: p.ID, Version: p.Version, Review: d.Review.ID})
	flowWait(t, p, "complete")
}

func sampleExecutionSkill() executionSkill {
	return executionSkill{"drydock/execution/v1", "aurora-cli", "1.0", []executionOp{{
		Stage: "setup", Action: "inspect", Summary: "Look for the release file.",
		Apply:  []flowMap{{"ansible.builtin.stat": flowMap{"path": "{{ playbook_dir }}/site.json"}, "register": "checked"}},
		Verify: []flowMap{{"ansible.builtin.set_fact": flowMap{"drydock_healthy": "{{ checked.stat.exists }}"}}},
	}}}
}

func TestExecutionTrust(t *testing.T) {
	s, p := workflowFixture(t, nil)
	p.Target = &targetCheck{Target: "local", Reachable: true}
	skill := sampleExecutionSkill()
	name := grantTestSkill(t, s, p, skill)
	task := flowTask{"setup", skill.Tool, "inspect"}
	dir := filepath.Dir(s.root)
	if !slices.Contains(s.capabilities(p.ID, p.Target).Capabilities, task) || slices.Contains(s.capabilities("other", p.Target).Capabilities, task) || slices.Contains(s.capabilities(p.ID, &targetCheck{Target: "ssh", SSHScope: "other"}).Capabilities, task) {
		t.Fatal("scope mismatch")
	}
	c := p.Config
	c.Goal = "setup"
	c.Tasks = []flowTask{task}
	if err := p.configure(c, "user"); err != nil {
		t.Fatal(err)
	}
	if err := p.verifyInputs(); err != nil {
		t.Fatal(err)
	}
	if err := writeFlow(dir, name, append(prettyFlow(skill), ' ')); err != nil {
		t.Fatal(err)
	}
	if slices.Contains(s.capabilities(p.ID, p.Target).Capabilities, task) {
		t.Fatal("accepted changed skill")
	}
	if _, _, err := p.contextFor("what changed?", &flowTurn{}); err != nil {
		t.Fatal("chat should still work", err)
	}
	if outcome := (&flowWork{project: p, flowData: p.flowData, step: taskStep(0)}).runTask(context.Background(), task); outcome.state != "blocked" || !strings.Contains(outcome.detail, "access changed") {
		t.Fatal(outcome)
	}
	grantTestSkill(t, s, p, skill)
	taskBridge(t, s, p, c.Tasks, "ok", nil)
	if slices.Contains(s.capabilities(p.ID, p.Target).Capabilities, task) {
		t.Fatal("ambiguous operation")
	}
	w := flowWork{project: p, flowData: p.flowData, step: taskStep(0)}
	if _, err := w.preflightTasks(context.Background()); err == nil {
		t.Fatal("preflight accepted conflict")
	}
	if err := os.Remove(filepath.Join(dir, "workflow-connectors.json")); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(filepath.Join(dir, "workflow-executors.json"), 0644); err != nil {
		t.Fatal(err)
	}
	if slices.Contains(s.capabilities(p.ID, p.Target).Capabilities, task) {
		t.Fatal("accepted public grants")
	}
}

func TestExecutionSkillEndToEnd(t *testing.T) {
	if flowAnsible() == "" {
		t.Skip("requires ansible-playbook")
	}
	for _, rollback := range []bool{false, true} {
		t.Run(map[bool]string{true: "rollback", false: "release"}[rollback], func(t *testing.T) {
			s, p := workflowFixture(t, nil)
			content := "pinned release\n"
			z := workflowZIP(t, map[string]string{"index.html": content, "secret.pem": "private"})
			if err := p.importSource(z, "", digestString(string(z)), "web.zip", true); err != nil {
				t.Fatal(err)
			}
			p.Target = &targetCheck{Target: "local", Reachable: true}
			skill := sampleExecutionSkill()
			dest := filepath.Join(t.TempDir(), "site.html")
			c := p.Config
			c.Goal = "deploy"
			for _, stage := range flowStages[1:] {
				op := executionOp{Stage: stage, Action: "publish-" + stage, Summary: "Check a local file digest.", Source: stage != "verify"}
				path := "{{ drydock_source }}/index.html"
				if stage == "deploy" {
					op.Apply = append(op.Apply, flowMap{"ansible.builtin.copy": flowMap{"src": path, "dest": dest, "mode": "0600"}})
				}
				if stage == "deploy" || stage == "verify" {
					path = dest
				}
				op.Apply = append(op.Apply, flowMap{"ansible.builtin.stat": flowMap{"path": path, "checksum_algorithm": "sha256"}, "register": "file"})
				healthy := "{{ file.stat.exists and (drydock_image == '' or drydock_image == 'sha256:' ~ file.stat.checksum) }}"
				if stage == "verify" && rollback {
					healthy = "{{ file.stat.size == 0 }}"
					op.Rollback = []flowMap{{"ansible.builtin.file": flowMap{"path": dest, "state": "absent"}}}
					op.VerifyRollback = []flowMap{{"ansible.builtin.stat": flowMap{"path": dest}, "register": "recover"}, {"ansible.builtin.set_fact": flowMap{"drydock_restored": "{{ not recover.stat.exists }}"}}}
				}
				op.Verify = []flowMap{{"ansible.builtin.set_fact": flowMap{"drydock_healthy": healthy, "drydock_artifact": "sha256:{{ file.stat.checksum }}"}}}
				skill.Operations = append(skill.Operations, op)
			}
			for _, op := range skill.Operations {
				c.Tasks = append(c.Tasks, flowTask{op.Stage, skill.Tool, op.Action})
			}
			grantTestSkill(t, s, p, skill)
			if err := p.configure(c, "user"); err != nil {
				t.Fatal(err)
			}
			flowCall(t, s, flowInput{Action: "review", ID: p.ID, Version: p.Version})
			for i := range c.Tasks {
				d := flowWait(t, p, "review")
				if d.Review.Kind != taskStep(i) {
					t.Fatal(d.Review)
				}
				if _, err := os.Stat(dest); i < 4 && !os.IsNotExist(err) {
					t.Fatal("early deployment")
				}
				flowCall(t, s, flowInput{Action: "approve", ID: p.ID, Version: p.Version, Review: d.Review.ID})
			}
			d := flowWait(t, p, map[bool]string{true: "restored", false: "complete"}[rollback])
			b, err := os.ReadFile(dest)
			if d.Image != "sha256:"+digestString(content) || rollback && !os.IsNotExist(err) || !rollback && string(b) != content {
				t.Fatal("invalid release state", d.Image, err)
			}
		})
	}
}

// Only the fixed, disposable file check below may run, even if the live
// model proposes other actions. The test explicitly approves that one check.
func TestLiveExecutionSkill(t *testing.T) {
	if os.Getenv("DRYDOCK_LIVE_EXECUTION") != "1" {
		t.Skip("opt-in local Muse and Ansible")
	}
	s, p := workflowFixture(t, museCompletion(fixedClient(150*time.Second)))
	d := flowCall(t, s, flowInput{Action: "target", ID: p.ID, Version: p.Version, Target: "local"})
	skill := sampleExecutionSkill()
	grantTestSkill(t, s, p, skill)
	d = flowCall(t, s, flowInput{Action: "chat", ID: d.ID, Version: d.Version, Turn: flowID(), Message: "Draft a setup-only task workflow that inspects aurora-cli on this computer using its registered operation. No installs, builds or deployments."})
	turn := d.Turns[len(d.Turns)-1]
	if turn.Metrics == nil || turn.Draft == nil || turn.Draft.Goal != "setup" || !slices.Equal(turn.Draft.Tasks, []flowTask{{"setup", "aurora-cli", "inspect"}}) || d.Review != nil || d.Active != "" {
		t.Fatalf("Unexpected suggestion %q %s", turn.Reply, prettyFlow(turn.Draft))
	}
	t.Logf("Muse %dms %q", turn.Metrics.ElapsedMS, turn.Reply)
	d = flowCall(t, s, flowInput{Action: "settings", ID: d.ID, Version: d.Version, Config: turn.Draft})
	flowCall(t, s, flowInput{Action: "review", ID: d.ID, Version: d.Version})
	review := flowWait(t, p, "review")
	flowCall(t, s, flowInput{Action: "clear-chat", ID: d.ID, Version: d.Version})
	flowCall(t, s, flowInput{Action: "approve", ID: d.ID, Version: d.Version, Review: review.Review.ID})
	flowWait(t, p, "complete")
}

func TestExecutionSkillScope(t *testing.T) {
	s, p := workflowFixture(t, nil)
	p.Target = &targetCheck{Target: "local", Reachable: true}
	skill := sampleExecutionSkill()
	grantTestSkill(t, s, p, skill)
	for _, test := range []struct {
		message  string
		explicit bool
	}{{"Plan a deployment from GitHub", false}, {"Inspect Git.", true}} {
		turns, _, err := p.contextFor(test.message, &flowTurn{})
		if err != nil {
			t.Fatal(err)
		}
		data := turns[1].Content
		if strings.Contains(data, "check-version") != test.explicit || !strings.Contains(data, "aurora-cli") || strings.Contains(data, "ansible.builtin") || strings.Contains(data, "playbook_dir") {
			t.Fatal("incorrect operation scope or private data exposed")
		}
	}
	for _, bad := range []executionOp{
		{Stage: "build", Action: "compile", Summary: "No verification", Apply: skill.Operations[0].Apply},
		{Stage: "setup", Action: "run", Summary: "Bad dashboard", DashboardPort: 8766, Apply: skill.Operations[0].Apply, Verify: skill.Operations[0].Verify},
		{Stage: "deploy", Action: "release", Summary: "Incomplete recovery", Apply: skill.Operations[0].Apply, Verify: skill.Operations[0].Verify, Rollback: skill.Operations[0].Apply},
		skill.Operations[0],
	} {
		invalid := skill
		invalid.Operations = append(slices.Clone(skill.Operations), bad)
		if validExecutionSkill(skill.Tool, invalid) {
			t.Fatal("unsafe operation accepted")
		}
	}
}

func TestExecutionMixedProviders(t *testing.T) {
	if flowAnsible() == "" {
		t.Skip("requires ansible-playbook")
	}
	for _, revoke := range []bool{false, true} {
		s, p, writes := prepareTaskFixture(t, nil, "ok")
		skill := sampleExecutionSkill()
		grantTestSkill(t, s, p, skill)
		c := p.Config
		c.Tasks = append([]flowTask{{"setup", skill.Tool, "inspect"}}, testToolPlan[1:]...)
		if err := p.configure(c, "user"); err != nil {
			t.Fatal(err)
		}
		flowCall(t, s, flowInput{Action: "review", ID: p.ID, Version: p.Version})
		for i := range c.Tasks {
			d := flowWait(t, p, "review")
			if d.Review.Kind != taskStep(i) {
				t.Fatal("invalid order")
			}
			if revoke {
				if err := os.Remove(filepath.Join(filepath.Dir(s.root), "workflow-executors.json")); err != nil {
					t.Fatal(err)
				}
			}
			flowCall(t, s, flowInput{Action: "approve", ID: d.ID, Version: d.Version, Review: d.Review.ID})
			if revoke {
				break
			}
		}
		if revoke {
			flowWait(t, p, "blocked")
			if writes.Load() != 0 {
				t.Fatal("MCP ran after grant revocation")
			}
			if _, err := os.Stat(filepath.Join(p.dir, "runs", p.Run, "skills", "tool-01.receipt.json")); !os.IsNotExist(err) {
				t.Fatal("revoked operation ran")
			}
		} else {
			flowWait(t, p, "complete")
			if writes.Load() != 4 {
				t.Fatal("incomplete mixed workflow")
			}
		}
	}
}

func TestExecutionRequiresFreshEvidence(t *testing.T) {
	if flowAnsible() == "" {
		t.Skip("requires ansible-playbook")
	}
	for _, skipped := range []bool{false, true} {
		s, p := workflowFixture(t, nil)
		p.Target = &targetCheck{Target: "local", Reachable: true}
		skill := sampleExecutionSkill()
		skill.Operations[0].Apply = []flowMap{{"ansible.builtin.set_fact": flowMap{"drydock_healthy": true}}}
		skill.Operations[0].Verify = []flowMap{{"ansible.builtin.set_fact": flowMap{"drydock_healthy": false}, "when": !skipped}}
		grantTestSkill(t, s, p, skill)
		c := p.Config
		c.Goal = "setup"
		c.Tasks = []flowTask{{"setup", skill.Tool, "inspect"}}
		if err := p.configure(c, "user"); err != nil {
			t.Fatal(err)
		}
		flowCall(t, s, flowInput{Action: "review", ID: p.ID, Version: p.Version})
		d := flowWait(t, p, "review")
		flowCall(t, s, flowInput{Action: "approve", ID: d.ID, Version: d.Version, Review: d.Review.ID})
		flowWait(t, p, map[bool]string{false: "failed", true: "unknown"}[skipped])
		if err := p.dispatch(flowInput{Action: "review", Version: d.Version}); err == nil {
			t.Fatal("unsafe retry")
		}
	}
}
