package main

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"time"
)

//go:embed skills/preflight.py
var preflightProgram string

type skillEntry struct {
	ID, Label, Category, Guide, Version string
	skillRule
	Check, Setup, Private bool
}

var builtinSkills = func() []skillEntry {
	list := make([]skillEntry, 0, len(integrations)+len(extraSkills))
	for _, tool := range append(slices.Clone(integrations), extraSkills...) {
		rule := skillRules[tool.ID]
		if tool.ID == "jenkins" {
			rule = skillRule{"Jenkinsfile*", "Confirm the registered job, controller version, checkout and minimum passing tests", "Match the job receipt, checkout, test counts and artifact to the approved build"}
		}
		list = append(list, skillEntry{tool.ID, tool.Label, tool.Category, tool.Guide, "1.0.0", rule, tool.executable != "", tool.Mode == "apt" || tool.ID == "jenkins" || tool.ID == "docker", false})
	}
	return list
}()

func skillLibrary() []skillEntry {
	list := slices.Clone(builtinSkills)
	entries, err := readWorkspaceToolsAt(workspaceToolsPath)
	if err == nil {
		for _, t := range entries {
			if slices.ContainsFunc(list, func(s skillEntry) bool { return s.ID == t.ID }) {
				continue
			}
			list = append(list, skillEntry{ID: t.ID, Label: t.Label, Guide: t.Guide, Category: t.Category, Private: true, Check: t.Executable != "", Setup: false, skillRule: skillRule{Prepare: "Inspect the local tool definition and confirm the operation registered for this target", Evidence: "Require a result bound to the selected operation, target and current revision"}})
		}
	}
	return list
}

func (e skillEntry) guide(verify bool) string {
	action, instructions := "plan", e.Prepare+". Inspect "+e.Patterns+" in the pinned source or generated plan. Treat matches as leads and confirm the component before choosing defaults."
	if verify {
		action, instructions = "verify", e.Evidence+". Record missing evidence as unknown. Never retry a write if the result was lost. Inspect the original attempt and use only the reviewed recovery plan."
	}
	id := strings.ReplaceAll(strings.ToLower(e.ID), "++", "pp")
	return fmt.Sprintf(`---
name: %s-%s
description: Use to %s %s work within an existing Drydock project.
---

# %s · %s

%s

## Scope and handoff

1. Confirm the current goal, stage, source revision and target. Respect the selected stopping point.
2. Use scripts/check.py for project preflight. It takes JSON containing id, revision, target (boolean), files (candidate paths) and operations (registered Tool and Stage). A path match or installed executable alone cannot verify a release.
3. Use only the registered stage and action or a built-in driver. Keep declarations in the project deployment directory. Review changes, affected resources and rollback limits before approval.
4. Summarize what was observed, which check is still missing and the smallest next action. Keep credentials and private shell text out of chat.

## Expected evidence

%s.

[Tool documentation](%s)
`, id, action, action, e.Label, e.Label, action, instructions, e.Evidence, e.Guide)
}

func (e skillEntry) assets() (flowSkillManifest, map[string][]byte) {
	policy, _ := json.Marshal(map[string]any{"id": e.ID, "patterns": strings.Split(e.Patterns, ","), "prepare": e.Prepare, "evidence": e.Evidence})
	files := map[string][]byte{
		e.ID + "-plan/SKILL.md": []byte(e.guide(false)), e.ID + "-verify/SKILL.md": []byte(e.guide(true)),
		"scripts/check.py": []byte(strings.Replace(preflightProgram, "__POLICY__", string(policy), 1)),
	}
	m := flowSkillManifest{Tool: e.ID, Version: e.Version, Schema: "preflight/v1", Files: map[string]string{}, Compatibility: "Project preflight only"}
	for k, b := range files {
		m.Files[k] = digestString(string(b))
	}
	files["manifest.json"] = prettyFlow(m)
	return m, files
}

// Keep the original Jenkins manifest in the index for older workspaces.
// Private catalog entries never become trusted Python or skill instructions.
func libraryIndex() []byte {
	index := []any{jenkinsSkill}
	for _, e := range builtinSkills {
		if e.ID == "jenkins" {
			continue
		}
		index = append(index, flowMap{"Tool": e.ID, "Version": e.Version, "Schema": "preflight/v1"})
	}
	return prettyFlow(index)
}
func (s *flowServer) materializeSkills(only string) error {
	if err := s.checkSkills(); err != nil {
		return err
	}
	s.skillMu.Lock()
	defer s.skillMu.Unlock()
	dir := filepath.Dir(s.root)
	if only == "" || only == "git" {
		const file = "skills/git/execution.json"
		if _, err := readFlow(dir, file, 128<<10); errors.Is(err, fs.ErrNotExist) {
			if err = writeFlow(dir, file, gitExecution); err != nil {
				return errors.New("Could not prepare the Git execution skill.")
			}
		}
	}
	for _, e := range builtinSkills {
		if e.ID == "jenkins" || only != "" && only != e.ID {
			continue
		}
		_, files := e.assets()
		for name, content := range files {
			file := "skills/" + e.ID + "/" + name
			b, err := readFlow(dir, file, 64<<10)
			if errors.Is(err, fs.ErrNotExist) {
				if writeFlow(dir, file, content) == nil {
					continue
				}
			}
			if err != nil || !bytes.Equal(b, content) {
				return fmt.Errorf("Check %s. Preserve local edits and restore the bundled file to run this check.", file)
			}
		}
	}
	return nil
}

// Session-only context contains neither raw command output nor local paths.
type skillInspection struct {
	Tool, Kind, Result string
	Version            int
	At                 time.Time
}

func (p *flowProject) recordInspection(in flowInput, kind, result string) error {
	p.Lock()
	defer p.Unlock()
	if in.Version != p.Version {
		return errors.New("The workflow changed during the check. Refresh the tool for the new revision.")
	}
	p.lastInspection = &skillInspection{Tool: in.Name, Kind: kind, Result: result, Version: p.Version, At: time.Now().UTC()}
	return nil
}
func (p *flowProject) targetToolCheck(ctx context.Context, in flowInput, run integrationCommand) (commandOutput, error) {
	item, ok := getIntegration(in.Name)
	if !ok || item.executable == "" {
		return commandOutput{}, errors.New("Choose a tool with a registered executable.")
	}
	p.Lock()
	t := p.Target
	if in.Version != p.Version || t == nil || !t.Reachable {
		p.Unlock()
		return commandOutput{}, errors.New("Verify the target for this workflow revision before checking tools.")
	}
	binding := integrationCheckTarget{Target: t.Target, Profile: t.SSHScope, Auth: t.SSHAuth}
	p.Unlock()
	select {
	case p.server.skillSlots <- struct{}{}:
		defer func() { <-p.server.skillSlots }()
	default:
		return commandOutput{}, errors.New("Tool checks are busy. Try again shortly.")
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	result, err := probeIntegration(ctx, run, item, binding)
	if err != nil {
		return commandOutput{}, err
	}
	return result, p.recordInspection(in, "executable on PATH", result.Status)
}

type preflightResult struct {
	Tool, Next      string
	Signals, Stages []string
	Pinned, Target  bool
}

func (p *flowProject) skillCheck(ctx context.Context, in flowInput) (preflightResult, error) {
	var out preflightResult
	i := slices.IndexFunc(builtinSkills, func(e skillEntry) bool { return e.ID == in.Name && e.ID != "jenkins" })
	if i < 0 {
		return out, errors.New("Select a bundled project preflight skill. Jenkins uses its build receipt.")
	}
	e := builtinSkills[i]
	if err := p.server.materializeSkills(e.ID); err != nil {
		return out, err
	}
	p.Lock()
	if p.Version != in.Version {
		p.Unlock()
		return out, errors.New("The project changed. Refresh the skill before checking.")
	}
	if len(p.Deploy) > 0 {
		if err := p.verifyInputs(); err != nil {
			p.Unlock()
			return out, err
		}
	}
	var names = []string{}
	patterns := strings.Split(e.Patterns, ",")
	for _, set := range [][]flowFile{p.Files, p.Deploy} {
		for _, f := range set {
			if len(names) >= 256 {
				break
			}
			if f.Excluded || len(f.Path) > 300 {
				continue
			}
			for _, pattern := range patterns {
				if match, _ := path.Match(pattern, path.Base(f.Path)); match {
					names = append(names, f.Path)
					break
				}
			}
		}
	}
	ops := p.server.capabilities(p.ID, p.Target).Capabilities
	data := prettyFlow(flowMap{"id": e.ID, "files": names, "target": p.Target != nil && p.Target.Reachable, "revision": p.Revision, "operations": append([]flowTask{}, ops...)})
	p.Unlock()
	select {
	case p.server.skillSlots <- struct{}{}:
		defer func() { <-p.server.skillSlots }()
	default:
		return out, errors.New("Another skill is checking this workspace. Retry shortly.")
	}
	_, assets := e.assets()
	b, err := runSkillPython(ctx, string(assets["scripts/check.py"]), data)
	if err != nil || json.Unmarshal(b, &out) != nil || out.Tool != e.ID {
		return preflightResult{}, errors.New("Could not validate the project evidence. Check Python 3 on the Drydock computer and refresh the project.")
	}
	summary := fmt.Sprintf("Checked %d candidate filenames (up to six). Pinned source %t. Verified target %t. Registered stages %d. No deployment was performed.", len(out.Signals), out.Pinned, out.Target, len(out.Stages))
	return out, p.recordInspection(in, "project preflight", summary)
}

func runSkillPython(ctx context.Context, program string, data []byte) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	bin := skillPython()
	if bin == "" {
		return nil, errors.New("Python 3 unavailable")
	}
	dir, err := os.MkdirTemp("", "drydock-check-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	cmd := exec.CommandContext(ctx, bin, "-I", "-B", "-S", "-c", program)
	cmd.Dir = dir
	cmd.Env = []string{"HOME=" + dir, "TMPDIR=" + dir, "PATH=" + filepath.Dir(bin)}
	if runtime.GOOS == "windows" {
		cmd.Env = append(cmd.Env, "SystemRoot="+os.Getenv("SystemRoot"))
	}
	cmd.Stdin = bytes.NewReader(data)
	b, err := cmd.Output()
	if err != nil || len(b) > 8192 {
		return nil, errors.New("Incomplete skill output")
	}
	return b, nil
}

var skillWord = regexp.MustCompile(`[a-z0-9.+#-]+`)
var skillAliases = map[string]string{"mix": "elixir", "asp.net core": "aspnet", "spring boot": "spring", "c#": "dotnet", "js": "javascript", "ts": "typescript", "kubernetes": "kubectl", "k8s": "kubectl", "postgresql": "postgres", "python": "python3", "rust": "cargo", "golang": "go", "next.js": "nextjs", "node.js": "node", ".net": "dotnet", "asp.net": "aspnet", "opentelemetry": "otel", "tofu": "opentofu", "jenkinsfile": "jenkins"}

func knownSkill(id string) bool {
	return id != "" && !sensitiveFlow(id) && slices.ContainsFunc(skillLibrary(), func(e skillEntry) bool { return id == e.ID })
}
func (p *flowProject) toolContext(message string, turn *flowTurn, data map[string]any) {
	entries := skillLibrary()
	byID := map[string]skillEntry{}
	var ids, installers []string
	for _, e := range entries {
		byID[strings.ToLower(e.ID)] = e
		if e.Setup {
			installers = append(installers, e.ID)
		}
		if len(ids) < 128 && !sensitiveFlow(e.ID) {
			ids = append(ids, e.ID)
		}
	}
	if check := p.lastInspection; check != nil && check.Version == p.Version && time.Since(check.At) < 15*time.Minute && (turn.fromTool == check.Tool || strings.Contains(strings.ToLower(message), strings.ToLower(check.Tool))) {
		data["latestInspection"] = check
	}
	data["toolCatalog"] = ids
	data["hostInstallers"] = installers
	var selected []flowMap
	seen := map[string]bool{}
	selectTool := func(id string) {
		id = strings.ToLower(id)
		if alias := skillAliases[id]; alias != "" {
			id = alias
		}
		e, ok := byID[id]
		if !ok || seen[id] || id == "jenkins" || len(selected) >= 4 || sensitiveFlow(id) {
			return
		}
		seen[id] = true
		if e.Private {
			selected = append(selected, flowMap{"id": e.ID, "workspaceTool": true, "check": e.Check})
			return
		}
		mode := "plan"
		if turn.Automatic {
			mode = "verify"
		}
		selected = append(selected, flowMap{"id": e.ID, "version": e.Version, "mode": mode, "lookFor": e.Patterns, "prepare": e.Prepare, "evidence": e.Evidence})
		turn.Skills = append(turn.Skills, e.ID)
	}
	for _, word := range skillWord.FindAllString(strings.ToLower(message), -1) {
		word = strings.TrimRight(word, ".")
		if word != "go" || strings.Contains(message, "Go") || strings.Contains(message, "go.mod") {
			selectTool(word)
		}
	}
	selectTool(turn.fromTool)
	for _, step := range p.Steps {
		if step.ID == p.Active {
			selectTool(step.Tool)
		}
	}
	if p.Snapshot != "" {
		for _, id := range []string{p.Config.Build, p.Config.Language, p.Config.Framework} {
			selectTool(id)
		}
	}
	if len(selected) > 0 {
		data["toolGuidance"] = selected
	}
}
