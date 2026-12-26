package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"
)

var flowEnv = regexp.MustCompile(`^[a-z][a-z0-9-]{0,31}$`)
var flowJob = regexp.MustCompile(`^[a-zA-Z0-9._-]+(/[a-zA-Z0-9._-]+)*$`)
var flowBinding = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,39}$`)
var flowHealth = regexp.MustCompile(`^/[a-zA-Z0-9/_.-]{0,180}$`)
var flowBuildCommands = map[string]string{"dotnet": "dotnet build --configuration Release && dotnet test --configuration Release --no-build", "maven": "mvn -B verify", "node": "npm ci && npm test", "go": "go test ./...", "python": "python -m pytest", "static": "test -f index.html", "docker": "docker build --check ."}

func (p *flowProject) validate(c flowConfig) error {
	if err := validateFlowTasks(c); err != nil {
		return err
	}
	if c.Warehouse && (!p.warehouseMatches() || !slices.Equal(prettyFlow(c), prettyFlow(warehouseConfig()))) {
		return errors.New("The warehouse lab requires the unmodified sample and its fixed private configuration.")
	}
	if len(c.Objective) > 6000 || sensitiveFlow(c.Objective) || !slices.Contains([]string{"setup", "analyze", "build", "rehearse", "deploy"}, c.Goal) || !flowEnv.MatchString(c.Environment) || c.Port < 0 || c.Port > 65535 ||
		c.Health != "" && (!flowHealth.MatchString(c.Health) || path.Clean(c.Health) != c.Health) ||
		c.Component != "" && !slices.Contains(p.Components, c.Component) && !p.sourceDirectory(c.Component) ||
		c.Build != "" && !flowIdentifier.MatchString(c.Build) ||
		c.CI != "" && c.CI != "jenkins" && c.CI != "registered" ||
		c.Job != "" && (!flowJob.MatchString(c.Job) || len(c.Job) > 160 || path.Clean(c.Job) != c.Job || strings.Contains(c.Job, "..")) {
		return errors.New("Review the component, job, environment, build, port and health path. Leave secret values out of project settings.")
	}
	if err := validateShip(c); err != nil {
		return err
	}
	for key, v := range c.Bindings {
		if !slices.Contains(p.Required, key) || !flowBinding.MatchString(v) {
			return errors.New("Use a short lowercase credential alias for each binding.")
		}
	}
	if len(c.Tools) > 10 {
		return fsInvalidTool
	}
	for _, id := range c.Tools {
		if _, ok := getIntegration(id); !ok {
			return fsInvalidTool
		}
	}
	return nil
}

var fsInvalidTool = errors.New("Select up to ten registered tools.")

func (p *flowProject) resetSteps() {
	p.Steps = nil
	add := func(id, name, tool, detail string, done bool) {
		st := "planned"
		if done {
			st = "verified"
		}
		p.Steps = append(p.Steps, flowStep{id, name, tool, st, detail, 0})
	}
	t := p.Target
	target := "Choose a computer or verified SSH profile"
	if t != nil && t.Target == cloudTarget {
		target = "Account " + t.Account + " · " + t.Region + " · " + t.Role
	} else if t != nil {
		target = fmt.Sprintf("%s · %s · %d CPU · %.1f GiB free", t.OS, t.Architecture, t.CPU, t.DiskGiB)
	}
	if p.Config.Goal != "analyze" {
		add("infra", "Infrastructure", "ansible", target, t != nil && t.Reachable)
	}
	source := "Add a GitHub repository or a project ZIP"
	if p.Snapshot != "" {
		source = fmt.Sprintf("%d files · %s", len(p.Files), p.Revision[:12])
	}
	if p.Config.Goal != "setup" || p.Snapshot != "" {
		add("github", "Project source", "github", source, p.Snapshot != "")
	}
	if p.Config.Goal == "analyze" {
		return
	}
	if p.Config.Warehouse {
		for _, phase := range warehousePhases {
			add(phase.id, phase.title, phase.tool, phase.detail, false)
		}
		return
	}
	if len(p.Config.Tasks) > 0 {
		for i, task := range p.Config.Tasks {
			add(taskStep(i), task.Stage+" · "+task.Tool, task.Tool, task.Action+" · requires a registered operation", false)
		}
		return
	}
	if p.Config.CI == "jenkins" || len(p.Config.Tools) > 0 || p.Config.Docker || p.Config.ships() {
		label, icon := "Host configuration", "ansible"
		if p.Config.CI == "jenkins" {
			label, icon = "Jenkins setup", "jenkins"
		} else if p.Config.ships() && len(p.Config.Tools) == 0 {
			label, icon = "Docker", "docker"
		}
		add("host", label, icon, "Inspect existing services before applying any change", false)
	}
	if p.Config.Goal == "setup" {
		return
	}
	if p.Config.ships() {
		p.shipSteps(add)
		return
	}
	if p.Config.clouds() {
		p.cloudSteps(add)
		return
	}
	if t != nil && t.Target == "local" && p.Config.Build == "static" && p.Config.CI != "jenkins" {
		add("build", "Package site", "", "Assemble static assets without executing code", false)
		if p.Config.Goal == "build" {
			return
		}
		add("rehearsal", "Rehearsal", "", "Compare local HTTP response and verify cleanup", false)
		if p.Config.Goal == "rehearse" {
			return
		}
		add("release", "Private preview", "", "Review and serve on this computer for 20 minutes", false)
		return
	}
	ci := p.Config.CI
	if ci == "" {
		ci = "registered"
	}
	add("build", "Continuous integration", ci, "Build the pinned source on an isolated runner", false)
	if p.Config.Goal == "build" {
		return
	}
	add("rehearsal", "Rehearsal", "docker", "Run the exact image and verify cleanup", false)
	if p.Config.Goal == "rehearse" {
		return
	}
	add("release", "Continuous delivery", "docker", "Private cutover, health checks and recovery", false)
	if p.Config.Monitor {
		add("monitor", "Monitoring", "prometheus", "Verify a fresh service metric", false)
	}
	if p.Config.Logs {
		add("logs", "Logging", "grafana", "Check for recent service logs", false)
	}
}
func (p *flowProject) statusOf(id string) string {
	for _, s := range p.Steps {
		if s.ID == id {
			return s.State
		}
	}
	return ""
}
func (p *flowProject) configure(c flowConfig, origin string) error {
	if p.labOpen() {
		return errors.New("Clean up the current lab before changing the target or project revision.")
	}
	if err := p.validate(c); err != nil {
		return err
	}
	if origin != "restore" {
		for _, f := range p.Deploy {
			b, err := readFlow(p.dir, f.Path, 512<<10)
			if err != nil || digestString(string(b)) != f.Hash {
				return errors.New("Deployment files changed on disk. Use Files → Review changes to reconcile the revision.")
			}
		}
	}
	old := p.flowData
	p.Lab = nil
	p.labSession = false
	p.Version++
	p.Image = ""
	p.BuildProof = nil
	c.Driver = flowDriver(c, p.Target)
	p.Config = c
	p.followPlace(old.Config.Environment)
	p.pending = nil
	p.Review = nil
	p.Run = flowID()
	p.Failure, p.Artifacts = nil, nil
	p.deriveRecipe()
	p.resetSteps()
	if p.Status != "paused" && p.Status != "stopped" {
		p.Status = "planning"
	}
	return p.saveDeployment(old, origin)
}
func (p *flowProject) saveDeployment(old flowData, origin string) error {
	c := p.Config
	p.ExecutionPins = nil
	if len(c.Tasks) > 0 {
		catalog := p.server.executionCatalog(p.ID, p.Target)
		p.ExecutionPins = map[string]executionPin{}
		for i, t := range c.Tasks {
			if r, ok := catalog.routes[t]; ok {
				p.ExecutionPins[taskStep(i)] = r.pin()
			}
		}
	}
	files := p.renderDeploy()
	p.Deploy = nil
	for name, data := range files {
		p.Deploy = append(p.Deploy, flowFile{name, digestString(string(data)), len(data), false})
	}
	slices.SortFunc(p.Deploy, func(a, b flowFile) int { return strings.Compare(a.Path, b.Path) })
	p.Digest = digestString(string(prettyFlow(p.Deploy)))
	freeze := ".internal/revisions/" + p.Digest + "/"
	for name, data := range files {
		if err := writeFlow(p.dir, freeze+name, data); err != nil {
			p.flowData = old
			return err
		}
	}
	for name, data := range files {
		if err := writeFlow(p.dir, name, data); err != nil {
			p.flowData = old
			return err
		}
	}
	for _, f := range old.Deploy {
		if _, ok := files[f.Path]; !ok && strings.HasPrefix(f.Path, "deploy/") {
			if root, e := flowRoot(p.dir, f.Path); e == nil {
				_ = root.Remove(f.Path)
				root.Close()
			}
		}
	}
	if err := writeFlow(p.dir, "runs/"+p.Run+"/selected-inputs.json", prettyFlow(p.Deploy)); err != nil {
		p.flowData = old
		return err
	}
	var previous, current map[string]any
	_ = json.Unmarshal(prettyFlow(old.Config), &previous)
	_ = json.Unmarshal(prettyFlow(c), &current)
	for k, v := range current {
		if fmt.Sprint(v) != fmt.Sprint(previous[k]) {
			p.remember(k, flowClip(fmt.Sprint(v), 600), origin)
		}
	}
	_ = writeFlow(p.dir, "memory/decisions.json", prettyFlow(p.Decisions))
	p.event("plan", "", "", fmt.Sprintf("Workflow revision %d · %d deployment files · %s", p.Version, len(files), p.Digest[:10]))
	return p.save()
}
func (p *flowProject) renderDeploy() map[string][]byte {
	c := p.Config
	files := map[string][]byte{}
	base := "deploy/environments/" + c.Environment + "/"
	files[base+"settings.json"] = prettyFlow(c)
	steps := []string{}
	for _, st := range p.Steps {
		steps = append(steps, st.ID)
	}
	scope := ""
	if p.Target != nil {
		scope = p.Target.Target + ":" + flowProfileName(p.Target)
	}
	files["deploy/workflow.json"] = prettyFlow(map[string]any{"schema": "drydock/v1", "project": p.ID, "source": p.Repo, "revision": p.Revision, "target": scope, "steps": steps, "settings": base + "settings.json", "references": p.References, "version": p.Version})
	if c.Warehouse {
		for name, data := range warehouseDeployment {
			files[base+name] = data
		}
		return files
	}
	if len(c.Tasks) > 0 {
		for i, task := range c.Tasks {
			files[base+"tasks/"+taskStep(i)+".json"] = executionTaskFile(c, p.Revision, task, p.ExecutionPins[taskStep(i)])
		}
		return files
	}
	if c.ships() {
		p.renderShip(files, base)
		return files
	}
	if c.clouds() {
		p.renderCloud(files, base)
		return files
	}
	if p.statusOf("host") != "" {
		files[base+"hosts/site.json"] = prettyFlow(flowPlaybook(c))
	}
	if p.Target != nil && p.Target.Target == "local" && c.Build == "static" && c.CI != "jenkins" && p.statusOf("build") != "" {
		files[base+"ci/build.json"] = prettyFlow(flowMap{"component": c.Component, "output": "site.zip", "source": p.Revision, "provider": "static"})
		files[base+"delivery/release.json"] = prettyFlow(flowMap{"artifact": "site.zip", "interface": "127.0.0.1", "healthPath": "/", "ttlSeconds": int(staticPreviewTTL.Seconds()), "scripts": false})
	} else if p.statusOf("build") != "" {
		files[base+"ci/build.json"] = prettyFlow(map[string]any{"provider": c.CI, "recipe": c.Build, "component": c.Component, "job": c.Job, "commit": p.Revision, "output": "image", "release": false})
		if c.CI == "jenkins" && flowBuildCommands[c.Build] != "" && flowJob.MatchString(c.Component) && strings.Count(p.Repo, "/") == 1 && reviewRevision.MatchString(p.Revision) {
			files[base+"ci/Jenkinsfile"] = []byte("pipeline {\n  agent { label 'drydock-isolated' }\n  options { skipDefaultCheckout() }\n  stages {\n    stage('Checkout') { steps { checkout scmGit(branches: [[name: '" + p.Revision + "']], userRemoteConfigs: [[url: 'https://github.com/" + p.Repo + ".git']]) } }\n    stage('Verify') { steps { dir('" + c.Component + "') { sh '" + flowBuildCommands[c.Build] + "' } } }\n  }\n}\n")
		}
		files[base+"delivery/release.json"] = prettyFlow(map[string]any{"private": true, "healthPath": c.Health, "port": c.Port, "artifact": "registered-build", "requireCleanRehearsal": true, "onFailure": "restore-and-verify", "environmentRefs": c.Bindings})
	}
	if p.statusOf("release") == "" {
		delete(files, base+"delivery/release.json")
	}
	if p.statusOf("rehearsal") != "" {
		adapter := "isolated-batch"
		if p.Target != nil && p.Target.Target == "local" && c.Build == "static" && c.CI != "jenkins" {
			adapter = "static-loopback"
		}
		files[base+"delivery/rehearsal.json"] = prettyFlow(flowMap{"adapter": adapter, "source": p.Revision, "useBuiltArtifact": true, "requireCleanup": true})
	}
	if p.statusOf("monitor") != "" {
		files[base+"monitoring/check.json"] = prettyFlow(map[string]string{"type": "prometheus", "query": "up", "scope": "selected service"})
	}
	if p.statusOf("logs") != "" {
		files[base+"logging/check.json"] = prettyFlow(map[string]string{"type": "loki", "scope": "selected service", "window": "5m"})
	}
	return files
}
func (p *flowProject) verifyInputs() error {
	if len(p.Deploy) == 0 || digestString(string(prettyFlow(p.Deploy))) != p.Digest {
		return errChanged
	}
	expected := p.renderDeploy()
	if len(expected) != len(p.Deploy) {
		return errChanged
	}
	for _, f := range p.Deploy {
		b, e := readFlow(p.dir, f.Path, 512<<10)
		if e != nil || digestString(string(b)) != f.Hash || string(expected[f.Path]) != string(b) {
			return errors.New("Deployment inputs changed. Use Files → Review changes before running.")
		}
	}
	return p.verifySourceFiles()
}
func (p *flowProject) verifySourceFiles() error {
	for _, f := range p.Files {
		b, e := readFlow(p.dir, p.sourcePath(f.Path), maxExpandedProject)
		if e != nil || digestString(string(b)) != f.Hash {
			return errors.New("Source no longer matches the saved snapshot. Refresh the project first.")
		}
	}
	for _, ref := range p.References {
		b, e := readFlow(p.dir, "references/"+ref.ID+"/original/"+ref.Name, maxProjectZIP)
		if e != nil || digestString(string(b)) != ref.Hash {
			return errors.New("A reference changed. Reattach the current document.")
		}
	}
	return nil
}
func (p *flowProject) refresh() error {
	if err := p.verifyInputs(); err != nil {
		return err
	}
	p.event("notice", "", "", "Source, references and deployment files match the recorded revision.")
	return p.save()
}
func (p *flowProject) target(r *http.Request, in flowInput) error {
	check := &targetCheck{Target: in.Target, CheckedAt: time.Now().UTC()}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	if in.Target == "local" {
		if localCheck(ctx, check) != nil {
			return errors.New("Could not verify this computer.")
		}
	} else if in.Target == cloudTarget {
		check.AWSProfile, check.Region = in.Profile, in.Auth
		long, stop := context.WithTimeout(r.Context(), 25*time.Second)
		defer stop()
		if err := checkAWSAccount(long, check); err != nil {
			return err
		}
		return p.selectCheckedTarget(check, in.Version)
	} else if isSSHTarget(in.Target) && profileScopePattern.MatchString(in.Profile) && (in.Auth == "agent" || in.Auth == "key") {
		ok, e := sshCheck(ctx, check, in.Profile, in.Auth)
		if !ok || e != nil {
			return errors.New("Verify the SSH connection and try again.")
		}
	} else {
		return errors.New("Select a verified target.")
	}
	assessCaps(check)
	return p.selectCheckedTarget(check, in.Version)
}

// Only called with a successful capacity probe from this request. Loading a
// project never passes here, even if the saved report says Reachable.
func (p *flowProject) selectCheckedTarget(check *targetCheck, version int) error {
	p.Lock()
	defer p.Unlock()
	if version != p.Version || p.Active != "" {
		return errChanged
	}
	if p.Config.Warehouse && !isSSHTarget(check.Target) {
		return errors.New("The private warehouse lab requires an Ubuntu SSH target.")
	}
	old := p.Target
	p.Target = check
	if old != nil && old.Target == check.Target && flowProfileName(old) == flowProfileName(check) && old.SSHAuth == check.SSHAuth && old.AWSProfile == check.AWSProfile && check.Target != cloudTarget {
		p.step("infra", "verified", fmt.Sprintf("%s · %d CPUs · %.1f GiB free", check.OS, check.CPU, check.DiskGiB))
		if err := p.save(); err != nil {
			p.Target = old
			return err
		}
	} else if err := p.configure(p.Config, "target"); err != nil {
		p.Target = old
		return err
	}
	// Publish the just-completed SSH check before the automatic model turn.
	// The UI heartbeat can supersede it, and the normal expiry still applies.
	p.checkSequence++
	p.live = nil
	if isSSHTarget(check.Target) && check.Reachable {
		p.live = &sshObservation{target: check, Reachable: true, CheckedAt: check.CheckedAt}
	}
	return nil
}
