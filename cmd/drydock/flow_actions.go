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
	if t.Target == cloudTarget {
		return "aws:" + t.Account + ":" + t.Region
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

// A projection for chat and the task editor. Do not include MCP addresses,
// credentials, method names or unvalidated policy text.
type executionHint struct {
	flowTask
	Source, Recovery, OnRequest bool
}

type flowInventory struct {
	AnsibleOperations []executionHint
	Capabilities      []flowTask
	ExecutionSkills   []executionInfo
	AnsibleAvailable  bool
	JenkinsBuild      *jenkinsPolicy `json:",omitempty"`
}

func (s *flowServer) capabilities(id string, t *targetCheck) flowInventory {
	catalog := s.executionCatalog(id, t)
	inventory := flowInventory{Capabilities: catalog.tasks, ExecutionSkills: catalog.packs, AnsibleAvailable: flowAnsible() != ""}
	for _, task := range catalog.tasks {
		if r, ok := catalog.routes[task]; ok {
			inventory.AnsibleOperations = append(inventory.AnsibleOperations, executionHint{task, r.op.Source, len(r.op.Rollback) > 0, r.op.OnRequest})
		}
		if task.Tool == "jenkins" && task.Stage == "build" && catalog.bridges[task.Tool].BuildProof.valid() {
			inventory.JenkinsBuild = catalog.bridges[task.Tool].BuildProof
		}
	}
	return inventory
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
	Attempt                                                                                           string `json:",omitempty"`
	Project, Profile, Service, Repository, Revision, Environment, Component, Run, Step, Digest, Image string
	Task                                                                                              flowTask
}
type flowTaskResult struct {
	Jenkins                        *jenkinsObservation `json:",omitempty"`
	Request                        flowTaskRequest
	Plan, Summary, State, Artifact string
	At                             time.Time
	Healthy, Restored              bool
	ChecksPassed, ChecksFailed     int
	CheckTypes                     []string `json:",omitempty"`
	TemporaryServiceRemoved        bool     `json:",omitempty"`
}

// Receipt text comes from a separate tool. Show bounded counts instead of
// copying arbitrary tool output (including potential secrets) into chat.
func (r flowTaskResult) checkEvidence() (string, bool) {
	if r.ChecksFailed != 0 || r.ChecksPassed < 0 || r.ChecksPassed > 10000000 {
		return "", false
	}
	var text string
	switch r.ChecksPassed {
	case 0: // legacy receipt
	case 1:
		text = " · 1 check passed"
	default:
		text = fmt.Sprintf(" · %d checks passed", r.ChecksPassed)
	}
	if len(r.CheckTypes) > 0 {
		if len(r.CheckTypes) != r.ChecksPassed {
			return "", false
		}
		// Only these fixed labels can enter the evidence bundle.
		names := map[string]string{"tests": "test suite", "artifact": "artifact digest", "readiness": "service readiness", "request": "application request"}
		counts := make(map[string]int)
		var order []string
		for _, id := range r.CheckTypes {
			if names[id] == "" {
				return "", false
			}
			if counts[id] == 0 {
				order = append(order, id)
			}
			counts[id]++
		}
		var labels []string
		for _, id := range order {
			label := names[id]
			if counts[id] > 1 {
				label = fmt.Sprintf("%s × %d", label, counts[id])
			}
			labels = append(labels, label)
		}
		text += " (" + strings.Join(labels, ", ") + ")"
	}
	if r.TemporaryServiceRemoved {
		if r.Request.Task.Stage != "verify" && r.Request.Task.Stage != "rehearse" {
			return "", false
		}
		text += " · temporary service removed"
	}
	return text, true
}

type flowTaskConnection struct {
	executor *ansibleExecution
	reg      flowBridge
	action   flowActionBinding
	session  flowMCPSession
	binding  string
}

// Discover the methods for the remaining sequence before allowing a write.
// Use the same session for the current operation, and bind the preview to
// every selected registration and method schema, including later steps.
func (w *flowWork) preflightTasks(ctx context.Context) (flowTaskConnection, error) {
	var current flowTaskConnection
	catalog := w.project.server.executionCatalog(w.ID, w.Target)
	var runner *ansibleExecution
	sessions := map[string]flowMCPSession{}
	var selection []string
	started := false
	for i, task := range w.Config.Tasks {
		if taskStep(i) == w.step {
			started = true
		}
		if !started {
			continue
		}
		route, native := catalog.routes[task]
		if catalog.conflicts[task] {
			return current, catalog.unavailable(task)
		}
		if w.ExecutionPins[taskStep(i)] != route.pin() {
			return current, fmt.Errorf("%s execution skill or access changed. Check the skill, then save a new workflow revision.", task.Tool)
		}
		if native {
			if route.op.Source && w.Snapshot == "" {
				return current, fmt.Errorf("%s requires a pinned repository or project ZIP.", task.Tool)
			}
			if runner == nil {
				var err error
				runner, err = resolveAnsibleExecution()
				if err != nil {
					return current, err
				}
			}
			selection = append(selection, digestString(string(prettyFlow(task))+route.info.SHA256+runner.identity))
			if taskStep(i) == w.step {
				chosen := *runner
				chosen.route = route
				current.executor = &chosen
				current.reg = flowBridge{Profile: flowProfileName(w.Target), Service: task.Tool}
			}
			continue
		}
		reg := catalog.bridges[task.Tool]
		var action flowActionBinding
		for _, a := range reg.Actions {
			if a.Stage == task.Stage && a.Action == task.Action {
				action = a
				break
			}
		}
		if action.Preview == "" {
			return current, catalog.unavailable(task)
		}
		if task.Stage == "build" && (strings.EqualFold(task.Tool, "jenkins") || reg.BuildProof != nil) {
			if err := w.pinJenkins(reg.BuildProof); err != nil {
				return current, err
			}
		}
		session, ok := sessions[reg.Endpoint]
		if !ok {
			if err := w.openMCP(ctx, reg, &session); err != nil {
				return current, fmt.Errorf("Could not inspect the %s connector. Check its connection before running.", task.Tool)
			}
			sessions[reg.Endpoint] = session
		}
		preview, apply := session.tools[action.Preview], session.tools[action.Apply]
		if !preview.Annotations.ReadOnlyHint || apply.Name == "" {
			return current, fmt.Errorf("%s / %s needs a read-only preview and an advertised apply method. No operation started.", task.Tool, task.Action)
		}
		selection = append(selection, digestString(string(prettyFlow(flowMap{"task": task, "registration": reg, "preview": preview, "apply": apply}))))
		if taskStep(i) == w.step {
			current = flowTaskConnection{reg: reg, action: action, session: session}
		}
	}
	if !started {
		return current, errChanged
	}
	current.binding = digestString(strings.Join(selection, ""))
	return current, nil
}

func (w *flowWork) runTask(ctx context.Context, task flowTask) flowOutcome {
	if isSSHTarget(w.Target.Target) {
		if _, err := flowProfile(w.Target); err != nil {
			return flowBlocked("Reconnect the approved SSH profile.")
		}
	}
	conn, err := w.preflightTasks(ctx)
	if err != nil {
		return flowBlocked(err.Error())
	}
	reg, action := conn.reg, conn.action
	if slices.Contains([]string{"rehearse", "deploy", "verify"}, task.Stage) && !agentBatchImageID.MatchString(w.Image) {
		return flowBlocked("The build did not supply a verified artifact digest.")
	}
	req := flowTaskRequest{Project: w.ID, Profile: reg.Profile, Service: reg.Service, Repository: w.Repo, Revision: w.Revision, Environment: w.Config.Environment, Component: w.Config.Component, Run: w.Run, Step: w.step, Digest: w.Digest, Image: w.Image, Task: task}
	readOnly := w.ticket == nil
	proof := task.Stage == "build" && reg.BuildProof != nil
	if proof {
		if readOnly {
			req.Attempt = flowID()
		} else {
			req.Attempt = w.ticket.attempt
		}
	}
	method := action.Preview
	args := flowMap{"request": req}
	binding := digestString(conn.binding + string(prettyFlow(req)))
	if !readOnly {
		if w.ticket.binding != binding {
			return flowBlocked("Tool registration, schema or request changed. Review the task again.")
		}
		args["plan"] = w.ticket.token
		method = action.Apply
		if proof {
			if !flowIDPattern.MatchString(req.Attempt) {
				return flowBlocked("Review the Jenkins build again.")
			}
			selection := flowMap{"Schema": jenkinsProofSchema, "Request": req, "Plan": w.ticket.token, "Binding": binding, "Skill": jenkinsSkill.Version}
			if writeFlow(w.project.dir, "runs/"+w.Run+"/skills/"+w.step+"-"+req.Attempt+".request.json", prettyFlow(selection)) != nil {
				return flowBlocked("Could not save the approved request. No job started.")
			}
		}
	}
	var res flowTaskResult
	if conn.executor != nil {
		res, err = conn.executor.execute(ctx, w, req, binding)
		if err != nil {
			if errors.Is(err, errExecutionUnknown) {
				return flowUnknown(err.Error())
			}
			return flowBlocked(err.Error())
		}
	} else {
		err = w.invokeMCP(conn.session, reg, method, args, readOnly, &res)
	}
	age := time.Since(res.At)
	if err != nil || res.Request != req || age < 0 || age > 5*time.Minute || !flowPlanDigest.MatchString(res.Plan) {
		if readOnly {
			return flowBlocked("No matching current tool preview. Check the tool registration and selected revision.")
		}
		return flowUnknown("The tool did not return a matching receipt. Inspect the target before retrying.")
	}
	if readOnly {
		if res.State != "preview" || len(res.Summary) > 900 || strings.TrimSpace(res.Summary) == "" || sensitiveFlow(res.Summary) {
			return flowBlocked("A short, credential-free preview is required before approving this action.")
		}
		detail := fmt.Sprintf("%s · %s · %s · %s\n%s\nPlan %s", task.Stage, reg.Service, w.Config.Environment, w.Target.Target, res.Summary, res.Plan)
		if proof {
			policy := reg.BuildProof
			output := "matching artifact digest"
			if policy.TestsOnly {
				output = "tests only, no artifact"
			}
			detail += fmt.Sprintf("\nJenkins %s · %s · at least %d passing tests, zero failures · %s\nCheckout %s", policy.Version, policy.Job, policy.MinTests, output, w.Revision)
		}
		if w.Image != "" {
			detail += "\nArtifact " + w.Image
		}
		return flowApproval("Review "+task.Tool+" · "+task.Action, detail,
			flowTicket{token: res.Plan, binding: binding, attempt: req.Attempt}, time.Now().Add(5*time.Minute))
	}
	if res.Plan != w.ticket.token {
		return flowUnknown("Tool returned a different plan identity. Check target state.")
	}
	if conn.executor != nil && res.State == "failed" {
		return flowOutcome{state: "failed", detail: task.Tool + " failed its health check. Inspect the target and review the skill before retrying."}
	}
	if res.State == "restored" && res.Restored && res.Healthy && (task.Stage == "deploy" || task.Stage == "verify") {
		return flowOutcome{state: "restored", detail: task.Tool + " confirmed recovery of the previous version."}
	}
	checks, ok := res.checkEvidence()
	if !ok {
		return flowUnknown("The tool reported failed checks or inconsistent counts. Inspect the target before retrying.")
	}
	if res.State != "verified" || !res.Healthy || res.Restored {
		return flowUnknown("The tool has not verified success. Inspect the target before retrying.")
	}
	if task.Stage == "build" {
		if proof {
			return w.verifyJenkins(ctx, reg.BuildProof, res)
		}
		if !agentBatchImageID.MatchString(res.Artifact) {
			return flowUnknown("Build completed without an artifact SHA-256 digest.")
		}
		return flowOutcome{state: "verified", detail: task.Tool + " produced " + res.Artifact + checks, image: res.Artifact}
	}
	if w.Image != "" && res.Artifact != w.Image {
		return flowUnknown("Tool receipt did not match the selected artifact.")
	}
	if conn.executor != nil {
		return flowDone(fmt.Sprintf("%s verified %s%s.", task.Tool, task.Action, checks))
	}
	return flowDone(fmt.Sprintf("%s verified %s for %s%s.", task.Tool, task.Action, reg.Service, checks))
}
func taskStep(i int) string { return fmt.Sprintf("tool-%02d", i+1) }
