package main

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// A fake executable exercises staging and the actual subprocess/receipt parser.
// Nothing in this test connects to a machine or downloads an image.
func labFixture(t *testing.T, scenario string) (*flowServer, *flowProject) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("POSIX Ansible controller")
	}
	t.Chdir(t.TempDir())
	root := t.TempDir()
	prof := sshProfile{Host: "lab.example", User: "ubuntu", Port: 22, Key: root + "/test-key", Trust: root + "/known_hosts"}
	if err := os.WriteFile(prof.Trust, []byte("test only"), 0600); err != nil {
		t.Fatal(err)
	}
	for k, v := range map[string]string{"SSH_HOST": prof.Host, "SSH_USER": prof.User, "SSH_KEY": prof.Key, "KNOWN_HOSTS": prof.Trust} {
		t.Setenv("DRYDOCK_SERVER_"+k, v)
	}
	t.Setenv("PATH", root+":"+os.Getenv("PATH"))
	script := `#!/bin/sh
set -eu
test -s lab/terraform/main.tf
test -s lab/site.yml
test -s inventory.yml
test -z "${DRYDOCK_MUSE_TOKEN-}"
case "$*" in *--syntax-check*) exit 0 ;; esac
phase=$(awk -F'"' '/"phase":/{print $4}' inputs.json)
run=$(awk -F'"' '/"run_id":/{print $4}' inputs.json)
echo "TASK [Check run marker] ****"
echo "DO_NOT_LOG_RAW_OUTPUT"
proof=ok
case "$phase" in
ci) test -s src/Warehouse.Api/Program.cs; proof=HASH ;;
plan) proof=PLAN ;;
rehearse) grep -q 'PLAN' inputs.json; grep -q 'sha256:HASH' inputs.json; proof=LIVE ;;
release) grep -q 'LIVE' inputs.json; grep -q "approve_run.*$run" inputs.json ;;
recover) grep -q "approve_run.*$run" inputs.json ;;
destroy) grep -q "destroy_run.*$run" inputs.json ;;
esac
SCENARIO
printf '    "msg": "DRYDOCK_RECEIPT %s %s %s"\n' "$run" "$phase" "$proof"
echo "drydock_test               : ok=19   changed=5   unreachable=0    failed=0    skipped=1    rescued=0    ignored=0"
`
	script = strings.NewReplacer("HASH", strings.Repeat("a", 64), "PLAN", strings.Repeat("b", 64), "LIVE", strings.Repeat("c", 64), "SCENARIO", scenario).Replace(script)
	if e := os.WriteFile(filepath.Join(root, "ansible-playbook"), []byte(script), 0700); e != nil {
		t.Fatal(e)
	}
	s, p := workflowFixture(t, nil)
	flowCall(t, s, flowInput{Action: "warehouse", ID: p.ID, Kind: "shared"})
	p.Target = &targetCheck{Target: "server", Reachable: true, SSHScope: prof.scope("server"), SSHAuth: "key"}
	if err := p.configure(p.Config, "target"); err != nil {
		t.Fatal(err)
	}
	return s, p
}
func approveLab(t *testing.T, s *flowServer, d flowData, kind string) {
	t.Helper()
	if d.Review == nil || d.Review.Kind != kind {
		t.Fatalf("wanted %s, got %#v", kind, d.Review)
	}
	flowCall(t, s, flowInput{Action: "approve", ID: d.ID, Version: d.Version, Review: d.Review.ID})
}
func TestWarehouseDelivery(t *testing.T) {
	for _, test := range []struct{ name, script, status string }{
		{"complete", "", "complete"},
		{"restore", `if [ "$phase" = "verify" ]; then proof=restored; fi`, "restored"},
		{"wrong receipt", `if [ "$phase" = "infra" ]; then run=invalid; fi`, "unknown"},
		{"missing receipt", `if [ "$phase" = "infra" ]; then exit 0; fi`, "unknown"},
	} {
		t.Run(test.name, func(t *testing.T) {
			s, p := labFixture(t, test.script)
			flowCall(t, s, flowInput{Action: "review", ID: p.ID, Version: p.Version})
			d := flowWait(t, p, "review")
			if d.Lab != nil || !d.Config.Warehouse || d.Config.Health != "/ready" {
				t.Fatal("unsafe initial state")
			}
			approveLab(t, s, d, "lab-setup")
			if test.status != "unknown" {
				d = flowWait(t, p, "review")
				if !strings.Contains(d.Review.Detail, strings.Repeat("b", 64)) || !strings.Contains(d.Review.Detail, d.Image) {
					t.Fatal("missing rehearsal proof")
				}
				if err := p.configure(warehouseConfig(), "settings"); err == nil {
					t.Fatal("allowed reconfiguration during lab")
				}
				approveLab(t, s, d, "rehearsal")
				d = flowWait(t, p, "review")
				if !strings.Contains(d.Review.Detail, strings.Repeat("c", 64)) {
					t.Fatal("release plan missing")
				}
				approveLab(t, s, d, "release")
			}
			d = flowWait(t, p, test.status)
			if strings.Contains(string(prettyFlow(d)), "DO_NOT_LOG_RAW_OUTPUT") {
				t.Fatal("raw output leaked")
			}
			if test.status == "complete" {
				if !d.Lab.Closed || d.Image != "sha256:"+strings.Repeat("a", 64) {
					t.Fatal("wrong image or missing cleanup")
				}
				for _, v := range d.Steps {
					if v.State != "verified" {
						t.Fatal(v)
					}
				}
			} else {
				if d.Lab.Closed || p.statusOf("recover") != "planned" {
					t.Fatal("advanced despite failure")
				}
				flowCall(t, s, flowInput{Action: "lab-cleanup", ID: d.ID, Version: d.Version})
				approveLab(t, s, flowWait(t, p, "review"), "destroy")
				if !flowWait(t, p, "cleaned").Lab.Closed {
					t.Fatal("cleanup missing")
				}
			}
		})
	}
}
func TestWarehouseGuards(t *testing.T) {
	s, p := labFixture(t, "")
	p.Files[0].Hash = "modified"
	if p.warehouseMatches() || p.validate(warehouseConfig()) == nil {
		t.Fatal("untrusted sources accepted")
	}
	p.Files[0].Hash = digestString(string(warehouseSources[p.Files[0].Path]))
	flowCall(t, s, flowInput{Action: "review", ID: p.ID, Version: p.Version})
	d := flowWait(t, p, "review")
	stale := flowInput{Action: "approve", ID: d.ID, Version: d.Version, Review: d.Review.ID}
	approveLab(t, s, d, "lab-setup")
	d = flowWait(t, p, "review")
	if p.dispatch(stale) == nil {
		t.Fatal("setup ticket reused")
	}
	if err := writeFlow(p.dir, "deploy/environments/lab/lab/site.yml", []byte("modified")); err != nil {
		t.Fatal(err)
	}
	if err := p.dispatch(flowInput{Action: "approve", ID: d.ID, Version: d.Version, Review: d.Review.ID}); err == nil {
		t.Fatal("approved a modified deployment")
	}
	// Restart. A fresh explicit cleanup is allowed with the original profile,
	// even with damaged local project data. Do not resume remote work.
	s = registerWorkflows(http.NewServeMux(), s.root, nil, &agentEvidenceStore{})
	var err error
	p, err = s.project(d.ID)
	if err != nil {
		t.Fatal(err)
	}
	if p.dispatch(flowInput{Action: "review", ID: d.ID, Version: d.Version}) == nil {
		t.Fatal("unexpected restart")
	}
	flowCall(t, s, flowInput{Action: "lab-cleanup", ID: p.ID, Version: p.Version})
	d = flowWait(t, p, "review")
	if err = os.WriteFile(os.Getenv("DRYDOCK_SERVER_KNOWN_HOSTS"), []byte("different key"), 0600); err != nil {
		t.Fatal(err)
	}
	approveLab(t, s, d, "destroy")
	if flowWait(t, p, "blocked").Lab.Closed {
		t.Fatal("cleaned different host")
	}
}
func TestWarehouseNoSourceSharingByDefault(t *testing.T) {
	s, p := workflowFixture(t, nil)
	d := flowCall(t, s, flowInput{Action: "warehouse", ID: p.ID})
	if d.SourceShare || !d.Config.Warehouse || d.Config.CI != "jenkins" || len(d.Files) != 7 {
		t.Fatal("wrong sample or consent")
	}
	var v struct{ WarehouseAvailable bool }
	if err := json.Unmarshal(p.snapshot(), &v); err != nil || !v.WarehouseAvailable {
		t.Fatal("UI has no matching lab signal")
	}
	if err := p.verifyInputs(); err != nil {
		t.Fatal(err)
	}
}

func TestWarehouseActivity(t *testing.T) {
	for raw, expected := range map[string]string{
		`"8 reservation checks passed",`:                             "8 reservation checks passed",
		`"msg": "up{job=\"warehouse\"} = 1"`:                         `up{job="warehouse"} = 1`,
		`"Candidate HTTP 503",`:                                      "Candidate HTTP 503",
		`"msg": "PostgreSQL stock|reservations|dispatched = 96|1|1"`: "PostgreSQL stock|reservations|dispatched = 96|1|1",
		`"msg": "Candidate HTTP 503 private diagnostics"`:            "",
		`"msg": "untrusted free text"`:                               "",
	} {
		if got := warehouseFact(raw); got != expected {
			t.Errorf("wrong fact for %q: %q", raw, got)
		}
	}
	if warehouseImage("changed: [drydock_test] => (item=postgres:17-alpine)") == "" || warehouseImage("changed: [drydock_test] => (item=untrusted)") != "" {
		t.Fatal("unexpected image evidence")
	}
}

func TestWarehousePausedCleanup(t *testing.T) {
	s, p := labFixture(t, "")
	flowCall(t, s, flowInput{Action: "review", ID: p.ID, Version: p.Version})
	d := flowWait(t, p, "review")
	approveLab(t, s, d, "lab-setup")
	flowCall(t, s, flowInput{Action: "stop", ID: d.ID, Version: d.Version})
	d = flowWait(t, p, "stopped")
	if d.Lab == nil || d.Lab.Closed || p.statusOf("images") == "verified" {
		t.Fatal("advanced after stop")
	}
	flowCall(t, s, flowInput{Action: "lab-cleanup", ID: d.ID, Version: d.Version})
	approveLab(t, s, flowWait(t, p, "review"), "destroy")
	d = flowWait(t, p, "cleaned")
	if p.dispatch(flowInput{Action: "review", ID: d.ID, Version: d.Version}) == nil {
		t.Fatal("resumed an already removed lab")
	}
}

func TestWarehouseReplanKeepsBuiltImage(t *testing.T) {
	s, p := labFixture(t, "")
	flowCall(t, s, flowInput{Action: "review", ID: p.ID, Version: p.Version})
	approveLab(t, s, flowWait(t, p, "review"), "lab-setup")
	d := flowWait(t, p, "review")
	if p.reviewReplan(flowInput{Version: d.Version}) == nil {
		t.Fatal("overwrote a saved plan")
	}
	// Represent an engine interruption after CI but before any plan receipt.
	p.Lock()
	p.Review = nil
	p.pending = nil
	p.Lab.RehearsalPlan = ""
	p.step("plan", "unknown", "Interrupted before rehearsal.")
	p.step("rehearsal", "planned", "Check the saved plan.")
	err := p.save()
	p.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	s = registerWorkflows(http.NewServeMux(), s.root, nil, &agentEvidenceStore{})
	p, err = s.project(d.ID)
	if err != nil {
		t.Fatal(err)
	}
	retry := flowCall(t, s, flowInput{Action: "lab-replan", ID: d.ID, Version: d.Version})
	if retry.Run != d.Run || retry.Image != d.Image || retry.Version != d.Version+1 || retry.Digest == d.Digest {
		t.Fatal("replan changed the run or reused old approval inputs")
	}
	approveLab(t, s, retry, "plan")
	review := flowWait(t, p, "review")
	if review.Review.Kind != "rehearsal" || review.Lab.RehearsalPlan == "" {
		t.Fatal("expected fresh saved plan and review")
	}
}

func TestWarehouseRejectsLocalBeforeImport(t *testing.T) {
	_, p := workflowFixture(t, nil)
	p.Target = &targetCheck{Target: "local", Reachable: true}
	before := p.Version
	if err := p.selectWarehouse(flowInput{Version: before}); err == nil {
		t.Fatal("local lab accepted")
	}
	if p.Version != before || p.Snapshot != "" || len(p.Files) > 0 || p.Config.Warehouse {
		t.Fatal("unsupported target changed project")
	}
}
