package main

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
)

// Tasks are portable, declarative operation identifiers. A project can keep
// a proposed plan even before the corresponding bridge has been installed.
type flowTask struct{ Stage, Tool, Action string }
type flowActionBinding struct{ Stage, Action, Preview, Apply string }

var flowIdentifier = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.+-]{0,63}$`)
var flowStackLabel = regexp.MustCompile(`^[\pL\pN.+#][\pL\pN .+#_/-]{0,79}$`)
var flowStages = []string{"setup", "build", "rehearse", "deploy", "verify"}
var flowPlanDigest = regexp.MustCompile("^[0-9a-f]{64}$")

func flowProfileName(t *targetCheck) string {
	if t == nil {
		return ""
	}
	if t.Target == "local" {
		return "local"
	}
	return t.SSHScope
}

func validFlowActions(actions []flowActionBinding) bool {
	seen := map[string]bool{}
	for _, a := range actions {
		tag := a.Stage + "/" + a.Action
		if !slices.Contains(flowStages, a.Stage) || seen[tag] || !flowIdentifier.MatchString(a.Action) || !flowIdentifier.MatchString(a.Preview) || !flowIdentifier.MatchString(a.Apply) || a.Preview == a.Apply {
			return false
		}
		seen[tag] = true
	}
	return true
}
func (s *flowServer) capabilities(id string, t *targetCheck) []flowTask {
	var tasks []flowTask
	if t == nil {
		return nil
	}
	for _, reg := range flowBridges(s.root, id, flowProfileName(t)) {
		for _, a := range reg.Actions {
			tasks = append(tasks, flowTask{a.Stage, reg.Tool, a.Action})
		}
	}
	return tasks
}

func validateFlowTasks(c flowConfig) error {
	for _, label := range []string{c.Language, c.Framework} {
		if label != "" && (!flowStackLabel.MatchString(label) || sensitiveFlow(label)) {
			return errors.New("Use a short language or framework name without credentials.")
		}
	}
	if len(c.Tasks) == 0 {
		return nil
	}
	if len(c.Tasks) > 20 || c.Goal == "analyze" || c.Warehouse {
		return errors.New("Choose a runnable scope and up to 20 tool tasks.")
	}
	invalid := errors.New("Use ordered setup, build, rehearse, deploy and verify tasks within the selected scope. Include exactly one build and rehearsal before a deployment.")
	seen := map[flowTask]bool{}
	counts := map[string]int{}
	last := -1
	maxStage := slices.Index(flowStages, c.Goal)
	if c.Goal == "deploy" {
		maxStage = 4
	}
	for _, t := range c.Tasks {
		index := slices.Index(flowStages, t.Stage)
		if index < 0 || index < last || index > maxStage || !flowIdentifier.MatchString(t.Tool) || !flowIdentifier.MatchString(t.Action) || seen[t] {
			return invalid
		}
		last = index
		seen[t] = true
		counts[t.Stage]++
	}
	for i, stage := range flowStages {
		if i > 0 && i <= maxStage && i < 4 && counts[stage] != 1 {
			return invalid
		}
	}
	if c.Goal == "deploy" && counts["verify"] == 0 {
		return invalid
	}
	return nil
}

// Only a registered bridge receives the operation identity. Repository files,
// shell commands and model prose are never passed to its execution method.
type flowTaskRequest struct {
	Project, Profile, Service, Repository, Revision, Environment, Component, Run, Step, Digest, Image string
	Task                                                                                              flowTask
}
type flowTaskResult struct {
	Request                        flowTaskRequest
	Plan, Summary, State, Artifact string
	At                             time.Time
	Healthy, Restored              bool
}

func (w *flowWork) runTask(ctx context.Context, task flowTask) flowOutcome {
	if isSSHTarget(w.Target.Target) {
		if _, err := flowProfile(w.Target); err != nil {
			return flowBlocked("Reconnect the approved SSH profile.")
		}
	}
	reg, err := w.bridge(task.Tool)
	var action flowActionBinding
	for _, a := range reg.Actions {
		if a.Action == task.Action && a.Stage == task.Stage {
			action = a
		}
	}
	if err != nil || action.Preview == "" {
		return flowBlocked(fmt.Sprintf("No registered MCP action for %s / %s / %s on this target. Connect it in workflow-connectors.json or revise the plan.", task.Stage, task.Tool, task.Action))
	}
	if slices.Contains([]string{"rehearse", "deploy", "verify"}, task.Stage) && !agentBatchImageID.MatchString(w.Image) {
		return flowBlocked("The build did not supply a verified artifact digest.")
	}
	req := flowTaskRequest{w.ID, reg.Profile, reg.Service, w.Repo, w.Revision, w.Config.Environment, w.Config.Component, w.Run, w.step, w.Digest, w.Image, task}
	readOnly := w.ticket == nil
	method := action.Preview
	args := flowMap{"request": req}
	binding := digestString(string(prettyFlow(reg)) + string(prettyFlow(req)))
	if !readOnly {
		if w.ticket.binding != binding {
			return flowBlocked("Tool registration or request changed. Review the task again.")
		}
		args["plan"] = w.ticket.token
		method = action.Apply
	}
	var res flowTaskResult
	err = w.callMCP(ctx, reg, method, args, readOnly, &res)
	age := time.Since(res.At)
	if err != nil || res.Request != req || age < 0 || age > 5*time.Minute || !flowPlanDigest.MatchString(res.Plan) {
		if readOnly {
			return flowBlocked("No matching current MCP preview. Check the tool registration and selected revision.")
		}
		return flowUnknown("The tool did not return a matching receipt. Inspect the target before retrying.")
	}
	if readOnly {
		if res.State != "preview" || len(res.Summary) > 900 || strings.TrimSpace(res.Summary) == "" || sensitiveFlow(res.Summary) {
			return flowBlocked("A short, credential-free preview is required before approving this action.")
		}
		detail := fmt.Sprintf("%s · %s · %s · %s\n%s\nPlan %s", task.Stage, reg.Service, w.Config.Environment, w.Target.Target, res.Summary, res.Plan)
		if w.Image != "" {
			detail += "\nArtifact " + w.Image
		}
		return flowApproval("Review "+task.Tool+" · "+task.Action, detail,
			flowTicket{token: res.Plan, binding: binding}, time.Now().Add(5*time.Minute))
	}
	if res.Plan != w.ticket.token {
		return flowUnknown("Tool returned a different plan identity. Check target state.")
	}
	if res.State == "restored" && res.Restored && res.Healthy && (task.Stage == "deploy" || task.Stage == "verify") {
		return flowOutcome{state: "restored", detail: task.Tool + " confirmed recovery of the previous version."}
	}
	if res.State != "verified" || !res.Healthy || res.Restored {
		return flowUnknown("The tool has not verified success. Inspect the target before retrying.")
	}
	if task.Stage == "build" {
		if !agentBatchImageID.MatchString(res.Artifact) {
			return flowUnknown("Build completed without an artifact SHA-256 digest.")
		}
		return flowOutcome{state: "verified", detail: task.Tool + " produced " + res.Artifact, image: res.Artifact}
	}
	if w.Image != "" && res.Artifact != w.Image {
		return flowUnknown("Tool receipt did not match the selected artifact.")
	}
	return flowDone(fmt.Sprintf("%s verified %s for %s.", task.Tool, task.Action, reg.Service))
}
func taskStep(i int) string { return fmt.Sprintf("tool-%02d", i+1) }
