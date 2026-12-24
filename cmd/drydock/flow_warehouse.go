package main

import (
	"archive/zip"
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"time"

	"drydock/examples/warehouse"
)

// This adapter can run exactly the shipped exercise, never arbitrary code from
// an uploaded ZIP. A different application still needs a registered builder.
var warehouseDeployment, warehouseSources = warehouseAssets()

func warehouseAssets() (map[string][]byte, map[string][]byte) {
	deploy, source := map[string][]byte{}, map[string][]byte{}
	err := fs.WalkDir(warehouse.Files, ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			return nil
		}
		data, err := warehouse.Files.ReadFile(name)
		if err != nil {
			return err
		}
		if path, ok := strings.CutPrefix(name, "src/"); ok {
			source[path] = data
		} else {
			deploy[name] = data
		}
		return nil
	})
	if err != nil {
		panic(err)
	}
	return deploy, source
}

type warehouseRun struct {
	ID, Trust, RehearsalPlan, ReleasePlan string
	Closed                                bool
}

func warehouseID(run string) string  { return "ddw-" + run[:8] }
func (p *flowProject) labOpen() bool { return p.Lab != nil && !p.Lab.Closed }
func warehouseConfig() flowConfig {
	return flowConfig{Warehouse: true, Goal: "deploy", Environment: "lab", Build: "dotnet", Component: "Warehouse.Api", Port: 8127, Health: "/ready", CI: "jenkins", Docker: true, Monitor: true, Objective: "Validate the private warehouse sample, verify rollback and remove the disposable stack."}
}
func (p *flowProject) warehouseMatches() bool {
	if len(p.Files) != len(warehouseSources) || p.Snapshot == "" {
		return false
	}
	seen := map[string]bool{}
	for _, f := range p.Files {
		data, ok := warehouseSources[f.Path]
		if !ok || seen[f.Path] || f.Excluded || digestString(string(data)) != f.Hash {
			return false
		}
		seen[f.Path] = true
	}
	return true
}
func (p *flowProject) selectWarehouse(in flowInput) error {
	if in.Version != p.Version || p.Active != "" || p.labOpen() || p.Preview != "" {
		return errChanged
	}
	if p.Snapshot == "" {
		var buf bytes.Buffer
		z := zip.NewWriter(&buf)
		var names []string
		for name := range warehouseSources {
			names = append(names, name)
		}
		slices.Sort(names)
		for _, name := range names {
			f, e := z.Create(name)
			if e != nil {
				return e
			}
			if _, e = f.Write(warehouseSources[name]); e != nil {
				return e
			}
		}
		if e := z.Close(); e != nil {
			return e
		}
		if e := p.importSource(buf.Bytes(), "", digestString(buf.String()), "Warehouse lab", in.Kind == "shared"); e != nil {
			return e
		}
	}
	if !p.warehouseMatches() {
		return errors.New("This lab accepts only the seven original warehouse files. Open a new project to try it.")
	}
	if p.Target != nil && !isSSHTarget(p.Target.Target) {
		return errors.New("Select an Ubuntu SSH server for the private lab.")
	}
	return p.configure(warehouseConfig(), "warehouse")
}

type warehousePhase struct{ id, play, title, tool, detail, success string }

// A failed initial plan has no applied objects. After a restart or a driver
// update require fresh consent for re-planning, then verify the live image
// and empty namespace in plan.yml before accepting the new saved plan.
func (p *flowProject) reviewReplan(in flowInput) error {
	if p.Version != in.Version || !p.labOpen() || !p.Config.Warehouse || p.Active != "" || p.Target == nil ||
		p.statusOf("build") != "verified" || !agentBatchImageID.MatchString(p.Image) ||
		p.statusOf("plan") != "unknown" && p.statusOf("plan") != "blocked" ||
		p.statusOf("rehearsal") != "planned" || p.Lab.RehearsalPlan != "" ||
		p.Lab.ID != warehouseID(p.Run) || !p.warehouseMatches() {
		return errChanged
	}
	if err := p.verifySourceFiles(); err != nil {
		return err
	}
	if digestString(string(prettyFlow(p.Deploy))) != p.Digest {
		return errChanged
	}
	for _, f := range p.Deploy {
		data, err := readFlow(p.dir, f.Path, 512<<10)
		if err != nil || digestString(string(data)) != f.Hash {
			return errChanged
		}
	}
	prof, err := flowProfile(p.Target)
	if err != nil {
		return err
	}
	old := p.flowData
	p.Version++
	p.Status = "review"
	p.Steps = slices.Clone(p.Steps)
	p.step("plan", "review", "Review a new Terraform plan for the original image.")
	p.Review = nil
	p.pending = nil
	if err := p.saveDeployment(old, "replan"); err != nil {
		return err
	}
	p.pending = &flowTicket{token: p.Lab.Trust}
	p.Review = &flowReview{ID: flowID(), Kind: "plan", Title: "Retry Terraform planning", Detail: prof.label() + " · " + p.Lab.ID + "\nUse the current bundled playbook with the original source and server. Check image " + p.Image + " and require an unused namespace. Generate a new plan only. Rehearsal still requires approval.", Digest: p.Digest, Expires: time.Now().Add(10 * time.Minute)}
	return p.save()
}

var warehousePhases = []warehousePhase{
	{"lab-setup", "infra", "Private infrastructure", "ansible", "Review temporary tools and the private engine", "Isolated engine and Terraform ready."},
	{"images", "images", "Container images", "docker", "Download and check seven images", "Verified seven image digests."},
	{"cluster", "cluster", "Kubernetes", "kubernetes", "Create a single private kind node", "Kubernetes node ready. Database and monitoring images loaded."},
	{"build", "ci", "Jenkins build", "jenkins", "Build .NET 10, run specifications and package the API", "Jenkins passed 8 checks and published the image."},
	{"plan", "plan", "Terraform plan", "terraform", "Inspect the proposed resources", "16 additions · no changes or deletions."},
	{"rehearsal", "rehearse", "Rehearsal", "terraform", "Review the saved plan before applying it", "Database and API ready · 100 units · release changes the API only."},
	{"release", "release", "Private release", "kubernetes", "Review the rehearsed image and promotion", "Live revision serving /ready with a healthy database."},
	{"verify", "verify", "Application and monitoring", "prometheus", "Test transactions, PostgreSQL, Prometheus and Grafana", "Five HTTP checks passed · 96 units · 1 reservation · 1 dispatch · both Grafana panels verified."},
	{"recover", "recover", "Rollback drill", "terraform", "Reject an unhealthy replica while the good one serves", "HTTP 503 triggered recovery · stock preserved · no Terraform changes pending."},
	{"destroy", "destroy", "Lab cleanup", "ansible", "Remove this run’s temporary resources", "Test engine stopped. No lab worktree or runtime remains."},
}

func (w *flowWork) warehouse(ctx context.Context) flowOutcome {
	var phase warehousePhase
	for _, v := range warehousePhases {
		if v.id == w.step {
			phase = v
			break
		}
	}
	if phase.id == "" || w.Target == nil || !isSSHTarget(w.Target.Target) {
		return flowBlocked("Choose a verified Ubuntu SSH server for this exercise.")
	}
	prof, e := flowProfile(w.Target)
	if e != nil {
		return flowBlocked("The SSH profile changed. Reconnect the original server.")
	}
	hosts, e := os.ReadFile(prof.Trust)
	if e != nil || len(hosts) == 0 {
		return flowBlocked("Cannot read the pinned SSH host keys.")
	}
	trust := digestString(prof.scope(w.Target.Target) + "\x00" + string(hosts))
	id := warehouseID(w.Run)
	target := prof.User + "@" + prof.label() + " · " + id
	approval := func(title, detail, token string) flowOutcome {
		return flowApproval(title, target+"\n"+detail, flowTicket{token: token}, time.Now().Add(10*time.Minute))
	}
	if w.Lab != nil && (w.Lab.ID != id || w.Lab.Trust != trust || w.Lab.Closed) {
		return flowBlocked("The lab identity or SSH trust changed. Restore the original profile before continuing.")
	}
	bin := flowAnsible()
	if bin == "" {
		return flowBlocked("Install Ansible Core on the Drydock computer and make ansible-playbook available on PATH.")
	}
	if phase.play == "infra" && w.ticket == nil {
		if w.Lab != nil {
			return flowBlocked("Review cleanup of the previous attempt first.")
		}
		if _, err := w.warehousePlay(ctx, bin, prof, phase, true); err != nil {
			return flowBlocked(err.Error())
		}
		return approval("Set up the private warehouse lab", "Use sudo to start a temporary Docker engine and privileged kind node. Download seven images, build the bundled .NET solution in a disposable Jenkins controller with host networking and prepare a Terraform plan. Loopback ports 16443 and 18080. Use a disposable Ubuntu x86-64 host. No public ingress. Cleanup is available after setup.", trust)
	}
	if w.Lab == nil {
		return flowBlocked("Review the lab setup first.")
	}
	if w.manualCleanup && w.ticket == nil {
		return approval("Remove the private warehouse lab", "Stop this run and remove its cluster, database, test containers, transient engine and marked directories. This discards the sample data.", trust)
	}
	if phase.play == "rehearse" || phase.play == "release" {
		digest := w.Lab.RehearsalPlan
		if phase.play == "release" {
			digest = w.Lab.ReleasePlan
		}
		if !flowPlanDigest.MatchString(digest) || !agentBatchImageID.MatchString(w.Image) {
			return flowBlocked("Missing saved plan or tested image. Clean up and start a new lab.")
		}
		if w.ticket == nil {
			proof := "\nImage " + w.Image + "\nSaved plan " + digest
			if phase.play == "rehearse" {
				return approval("Apply the rehearsal plan", "Create 16 Terraform resources, including PostgreSQL, the API, Prometheus and Grafana. Check readiness and initial stock. Prepare the release plan."+proof, digest)
			}
			return approval("Promote and verify privately", "Update only the API deployment. Verify HTTP, SQL and telemetry. Restore the rehearsed configuration on failure. Exercise an HTTP 503 rollback, then automatically destroy the disposable stack and its data."+proof, digest)
		}
		if w.ticket.token != digest {
			return flowBlocked("The saved plan changed. Review it again.")
		}
	}
	receipt, err := w.warehousePlay(ctx, bin, prof, phase, false)
	if err != nil {
		return flowUnknown(err.Error())
	}
	if receipt == "restored" {
		return flowOutcome{state: "restored", detail: "Validation failed. Terraform restored the rehearsal configuration and verified readiness. Review cleanup."}
	}
	result := flowDone(phase.success)
	switch phase.play {
	case "ci":
		result.image = "sha256:" + receipt
		result.detail += " " + result.image
	case "plan":
		w.Lab.RehearsalPlan = receipt
	case "rehearse":
		w.Lab.ReleasePlan = receipt
	}
	return result
}

var labReceipt = regexp.MustCompile(`^"msg": "DRYDOCK_RECEIPT (ddw-[a-f0-9]{8}) ([a-z]+) ([a-f0-9]{64}|ok|restored)"$`)
var labRecap = regexp.MustCompile(`^drydock_test\s+:\s+ok=[1-9][0-9]*\s+changed=[0-9]+\s+unreachable=0\s+failed=0\s+.*ignored=0$`)
var warehouseEvidence = regexp.MustCompile(`^(?:[0-9]+ reservation checks passed|Finished: (?:SUCCESS|FAILURE)|Build succeeded\.|Plan: [0-9]+ to add, [0-9]+ to change, [0-9]+ to destroy\.|Apply complete! Resources: [0-9]+ added, [0-9]+ changed, [0-9]+ destroyed\.|Destroy complete! Resources: [0-9]+ destroyed\.|No changes\. Your infrastructure matches the configuration\.|Candidate HTTP [0-9]{3}|PostgreSQL stock\|reservations\|dispatched = [0-9]+\|[0-9]+\|[0-9]+|(?:up\{job="warehouse"\}|warehouse_dispatched|warehouse_reservations) = [0-9]+)$`)

// Accept only known, fully matched facts from Ansible debug output. Source,
// inventory, arbitrary error text and credential values stay outside the log.
func warehouseFact(line string) string {
	line = strings.TrimSuffix(strings.TrimPrefix(line, `"msg": `), ",")
	if len(line) > 240 || !strings.HasPrefix(line, `"`) {
		return ""
	}
	var fact string
	if json.Unmarshal([]byte(line), &fact) != nil || !warehouseEvidence.MatchString(fact) {
		return ""
	}
	return fact
}

func warehouseImage(line string) string {
	label, ok := strings.CutPrefix(line, "changed: [drydock_test] => (item=")
	if !ok {
		return ""
	}
	for _, allowed := range []string{"kindest/node:v1.34.0", "mcr.microsoft.com/dotnet/sdk:10.0", "mcr.microsoft.com/dotnet/aspnet:10.0", "jenkins/jenkins:lts-jdk21", "postgres:17-alpine", "prom/prometheus:v3.5.0", "grafana/grafana:12.2.0"} {
		if label == allowed+")" {
			return "docker pull " + allowed + " · downloaded"
		}
	}
	return ""
}

var labTasks = func() map[string]bool {
	valid := map[string]bool{}
	for name, data := range warehouseDeployment {
		if !strings.HasSuffix(name, ".yml") {
			continue
		}
		for _, line := range strings.Split(string(data), "\n") {
			title, ok := strings.CutPrefix(strings.TrimSpace(line), "- name: ")
			if ok && !strings.Contains(title, "{{") {
				valid[title] = true
			}
		}
	}
	return valid
}()

// A zero subprocess exit alone is insufficient. Match the run, phase, output
// type and clean one-host recap. Never copy arbitrary tool stdout into Chat.
func (w *flowWork) warehousePlay(ctx context.Context, bin string, prof sshProfile, phase warehousePhase, syntax bool) (string, error) {
	dir, e := os.MkdirTemp("", "drydock-lab-")
	if e != nil {
		return "", e
	}
	defer os.RemoveAll(dir)
	if e = stageInventory(dir, "drydock_test", prof); e != nil {
		return "", e
	}
	for name, data := range warehouseDeployment {
		if e = writeFlow(dir, name, data); e != nil {
			return "", e
		}
	}
	if phase.play == "ci" {
		for name, data := range warehouseSources {
			if e = writeFlow(dir, "src/"+name, data); e != nil {
				return "", e
			}
		}
	}
	id := warehouseID(w.Run)
	vars := map[string]string{"run_id": id, "phase": phase.play}
	if phase.play == "release" || phase.play == "recover" {
		vars["approve_run"] = id
	}
	if phase.play == "destroy" {
		vars["destroy_run"] = id
	}
	if phase.play == "release" || phase.play == "rehearse" {
		vars["expected_plan"] = w.ticket.token
	}
	if w.Image != "" {
		vars["expected_image"] = w.Image
	}
	if e = writeFlow(dir, "inputs.json", prettyFlow(vars)); e != nil {
		return "", e
	}
	args := []string{"-i", "inventory.yml", "lab/site.yml", "-e", "@inputs.json"}
	label := "ansible-playbook lab/site.yml · " + phase.play + " · " + id
	if syntax {
		args = append(args, "--syntax-check")
		label = "ansible-playbook --syntax-check · warehouse lab"
	}
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Dir = dir
	cmd.Env = append(ansibleEnv(dir, bin), "ANSIBLE_PIPELINING=True", "ANSIBLE_DISPLAY_SKIPPED_HOSTS=False", "PYTHONUNBUFFERED=1")
	if prof.Agent {
		cmd.Env = append(cmd.Env, "SSH_AUTH_SOCK="+os.Getenv("SSH_AUTH_SOCK"))
	}
	w.log("command", phase.tool, label)
	if syntax {
		if cmd.Run() != nil {
			return "", errors.New("Ansible could not validate the bundled warehouse playbook. Check Ansible Core and the SSH profile.")
		}
		return "", nil
	}
	out, e := cmd.StdoutPipe()
	if e != nil || cmd.Start() != nil {
		return "", errors.New("Could not start Ansible. Check the local installation.")
	}
	task, proof := "Initialize "+phase.title, ""
	recap, invalid := false, false
	scan := bufio.NewScanner(out)
	scan.Buffer(make([]byte, 4096), 1<<20)
	for scan.Scan() {
		line := strings.TrimSpace(scan.Text())
		if fact := warehouseFact(line); fact != "" {
			w.log("result", phase.tool, fact)
		}
		if phase.play == "images" {
			if fact := warehouseImage(line); fact != "" {
				w.log("result", "docker", fact)
			}
		}
		if rest, ok := strings.CutPrefix(line, "TASK ["); ok {
			if title, _, ok := strings.Cut(rest, "]"); ok && labTasks[title] {
				task = title
				w.log("running", phase.tool, title)
			}
		}
		if match := labReceipt.FindStringSubmatch(line); match != nil {
			if proof != "" || match[1] != id || match[2] != phase.play {
				invalid = true
			}
			proof = match[3]
		}
		if labRecap.MatchString(line) {
			recap = true
		}
	}
	if scan.Err() != nil {
		_ = cmd.Process.Kill()
	}
	if e = cmd.Wait(); e != nil || scan.Err() != nil {
		return "", fmt.Errorf("Ansible stopped at %q. Check the private target and review cleanup for %s.", task, id)
	}
	wantHash := phase.play == "ci" || phase.play == "plan" || phase.play == "rehearse"
	valid := wantHash && flowPlanDigest.MatchString(proof) || !wantHash && proof == "ok" || proof == "restored" && (phase.play == "release" || phase.play == "verify")
	if !recap || invalid || !valid {
		return "", errors.New("Ansible did not return a matching phase receipt and clean recap. Inspect the lab before cleanup.")
	}
	return proof, nil
}
