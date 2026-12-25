package main

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// An execution skill is trusted operator code. Discovery only parses data.
// Neither project imports nor model replies can install or grant a skill.
//
//go:embed skills/git-execution.json
var gitExecution []byte

type executionGrant struct{ Project, Profile, Tool, SHA256 string }
type executionSkill struct {
	Schema, Tool, Version string
	Operations            []executionOp
}
type executionOp struct {
	Stage, Action, Summary                  string
	DashboardPort                           int
	Source, OnRequest                       bool
	Apply, Verify, Rollback, VerifyRollback []flowMap
}
type executionInfo struct {
	Tool, Version, SHA256, Problem string
	NeedsGrant                     bool
}
type executionRoute struct {
	info executionInfo
	op   executionOp
}
type executionCatalog struct {
	packs     []executionInfo
	routes    map[flowTask]executionRoute
	bridges   map[string]flowBridge
	conflicts map[flowTask]bool
	tasks     []flowTask
}

func strictExecutionJSON(b []byte, dst any) bool {
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	d.UseNumber()
	return d.Decode(dst) == nil && d.Decode(new(any)) == io.EOF
}

func validExecutionSkill(id string, skill executionSkill) bool {
	if skill.Schema != "drydock/execution/v1" || skill.Tool != id || !flowIdentifier.MatchString(skill.Version) || len(skill.Operations) == 0 || len(skill.Operations) > 20 {
		return false
	}
	seen := map[flowTask]bool{}
	for _, op := range skill.Operations {
		task := flowTask{op.Stage, id, op.Action}
		if seen[task] || !slices.Contains(flowStages, op.Stage) || !flowIdentifier.MatchString(op.Action) || strings.TrimSpace(op.Summary) == "" || len(op.Summary) > 360 || sensitiveFlow(op.Summary) || (op.Stage == "build" && strings.EqualFold(id, "jenkins")) {
			return false
		}
		seen[task] = true
		if op.DashboardPort != 0 && !validViewPort(op.DashboardPort) {
			return false
		}
		if len(op.Apply) == 0 || len(op.Verify) == 0 || (len(op.Rollback) > 0) != (len(op.VerifyRollback) > 0) || len(op.Rollback) > 0 && op.Stage != "deploy" && op.Stage != "verify" {
			return false
		}
		for _, group := range [][]flowMap{op.Apply, op.Verify, op.Rollback, op.VerifyRollback} {
			for _, step := range group {
				if len(step) == 0 {
					return false
				}
			}
		}
	}
	return true
}

func executionGrants(dir string) []executionGrant {
	const file = "workflow-executors.json"
	st, err := os.Lstat(filepath.Join(dir, file))
	if err != nil || !st.Mode().IsRegular() || st.Mode().Perm()&0077 != 0 {
		return nil
	}
	b, err := readFlow(dir, file, 64<<10)
	var grants []executionGrant
	if err != nil || !strictExecutionJSON(b, &grants) {
		return nil
	}
	return grants
}

// Use one resolver for chat, deployment files and execution. Only an exact
// stage/tool/action collision is ambiguous. Different drivers may share a tool.
func (s *flowServer) executionCatalog(project string, target *targetCheck) executionCatalog {
	c := executionCatalog{routes: map[flowTask]executionRoute{}, bridges: map[string]flowBridge{}, conflicts: map[flowTask]bool{}}
	profile := flowProfileName(target)
	if profile != "" {
		for _, reg := range flowBridges(s.root, project, profile) {
			c.bridges[reg.Tool] = reg
			for _, a := range reg.Actions {
				c.tasks = append(c.tasks, flowTask{a.Stage, reg.Tool, a.Action})
			}
		}
	}
	dir := filepath.Dir(s.root)
	grants := executionGrants(dir)
	ids := []string{"git"}
	folder := filepath.Join(dir, "skills")
	if st, err := os.Lstat(folder); err == nil && st.IsDir() {
		entries, _ := os.ReadDir(folder)
		for _, e := range entries {
			id := e.Name()
			if e.IsDir() && id != "git" && id == strings.ToLower(id) && flowIdentifier.MatchString(id) && !sensitiveFlow(id) {
				if _, err := os.Lstat(filepath.Join(folder, id, "execution.json")); !errors.Is(err, fs.ErrNotExist) {
					ids = append(ids, id)
				}
			}
		}
	}
	for _, id := range ids {
		b, err := readFlow(dir, "skills/"+id+"/execution.json", 128<<10)
		if errors.Is(err, fs.ErrNotExist) {
			if id != "git" {
				continue
			}
			b, err = gitExecution, nil
		}
		info := executionInfo{Tool: id, SHA256: digestString(string(b))}
		var skill executionSkill
		switch {
		case err != nil || !strictExecutionJSON(b, &skill) || !validExecutionSkill(id, skill):
			info.Problem = "Check execution.json, its schema, action names and verification steps."
		case profile == "":
			info.Problem = "Choose a target to check access."
		case !bytes.Equal(b, gitExecution) && !slices.Contains(grants, executionGrant{project, profile, id, info.SHA256}):
			info.NeedsGrant = true
			info.Problem = "Review the skill and grant its exact SHA-256 for this project and target in workflow-executors.json."
		default:
			info.Version = skill.Version
			for _, op := range skill.Operations {
				task := flowTask{op.Stage, id, op.Action}
				if slices.Contains(c.tasks, task) {
					c.conflicts[task] = true
					c.tasks = slices.DeleteFunc(c.tasks, func(t flowTask) bool { return t == task })
					info.Problem = "An action has both MCP and Ansible providers. Remove the duplicate registration."
					continue
				}
				c.routes[task] = executionRoute{info, op}
				c.tasks = append(c.tasks, task)
			}
		}
		c.packs = append(c.packs, info)
	}
	return c
}

func (c executionCatalog) unavailable(t flowTask) error {
	if c.conflicts[t] {
		return errors.New("Both MCP and Ansible provide this operation. Remove the duplicate registration before running.")
	}
	for _, pack := range c.packs {
		if pack.Tool == t.Tool && pack.Problem != "" {
			return fmt.Errorf("%s · %s", t.Tool, pack.Problem)
		}
	}
	return fmt.Errorf("No registered MCP action or trusted execution skill for %s / %s / %s on this target. Connect it or revise the plan.", t.Stage, t.Tool, t.Action)
}

// Persist only the selected identity and permissions. A revoked grant must
// stop execution without making historical project files unreadable in chat.
type executionPin struct {
	SHA256, Version  string
	Source, Recovery bool
	DashboardPort    int
}

func (r executionRoute) pin() executionPin {
	return executionPin{r.info.SHA256, r.info.Version, r.op.Source, len(r.op.Rollback) > 0, r.op.DashboardPort}
}
func executionTaskFile(c flowConfig, revision string, task flowTask, pin executionPin) []byte {
	item := flowMap{"operation": task, "revision": revision, "component": c.Component, "environment": c.Environment, "approval": "required", "transport": "registered-mcp"}
	if pin.SHA256 != "" {
		item["transport"] = "ansible"
		item["skill"] = pin
	}
	return prettyFlow(item)
}
