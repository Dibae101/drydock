package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"drydock/internal/buildlog"
)

// Tickets are process-local and consumed before dispatch. A restart leaves
// durable evidence, never reusable authorization.
type flowTicket struct{ token, missing, binding, attempt string }
type flowOutcome struct {
	proof                *flowBuildProof
	state, detail, image string
	review               *flowReview
	release              *flowRelease
	artifacts            []string
	port                 int
	needs                bool
	ticket               *flowTicket
}

func flowDone(msg string) flowOutcome    { return flowOutcome{state: "verified", detail: msg} }
func flowBlocked(msg string) flowOutcome { return flowOutcome{state: "blocked", detail: msg} }
func flowUnknown(msg string) flowOutcome { return flowOutcome{state: "unknown", detail: msg} }
func flowApproval(title, detail string, t flowTicket, expires time.Time) flowOutcome {
	return flowOutcome{state: "review", detail: title, review: &flowReview{ID: flowID(), Title: title, Detail: detail, Expires: expires}, ticket: &t}
}

type flowWork struct {
	flowData
	project       *flowProject
	step          string
	ticket        *flowTicket
	playbook      []byte
	manualCleanup bool
}

func (p *flowProject) dispatch(in flowInput) error {
	p.Lock()
	defer p.Unlock()
	cleanup := p.labOpen() && (in.Action == "lab-cleanup" || in.Action == "approve" && p.Review != nil && p.Review.Kind == "destroy")
	replan := p.labOpen() && in.Action == "approve" && p.Review != nil && p.Review.Kind == "plan"
	if p.Version != in.Version || !cleanup && (p.Status == "paused" || p.Status == "stopped") {
		return errChanged
	}
	if !cleanup && (in.Action == "lab-cleanup" || p.labOpen() && !p.labSession && !replan || p.Lab != nil && p.Lab.Closed && p.Status == "cleaned") {
		return errors.New("Lab session unavailable. Review cleanup before starting a new run.")
	}
	if p.Active != "" {
		return errFlowBusy
	}
	if p.Config.Goal != "analyze" && (p.Target == nil || !p.Target.Reachable) {
		return errors.New("Choose a verified target first.")
	}
	if !cleanup && p.Config.Goal != "analyze" && p.connectionStatus() == "disconnected" {
		return errOffline
	}
	if p.Snapshot == "" && p.Config.Goal != "setup" {
		return errors.New("Add a repository or ZIP first.")
	}
	// Cleanup uses only embedded files and the original server identity. It
	// must remain available even if local source or deployment files changed.
	var inputErr error
	if !cleanup {
		inputErr = p.verifyInputs()
	}
	if inputErr != nil {
		if p.Review != nil {
			p.step(p.Review.Kind, "blocked", "Inputs changed. Prepare a new review.")
			p.Review = nil
			p.pending = nil
			p.Status = "blocked"
			_ = p.save()
		}
		return inputErr
	}
	var id string
	for _, s := range p.Steps {
		if cleanup {
			id = "destroy"
			break
		}
		if s.ID == "infra" || s.ID == "github" || s.State == "verified" {
			continue
		}
		if s.State == "unknown" || s.State == "restored" || s.State == "failed" {
			return errors.New("Reconcile the previous attempt with the target, then save a new revision before retrying.")
		}
		id = s.ID
		break
	}
	if id == "" && in.Action == "approve" {
		return errChanged
	}
	if id == "" && p.Config.Goal == "setup" && p.statusOf("host") == "" && len(p.Config.Tasks) == 0 {
		return errors.New("Choose a host tool to set up.")
	}
	if id == "" {
		p.Status = "complete"
		p.event("result", "", "", "All tasks in this scope are complete.")
		return p.save()
	}
	var ticket *flowTicket
	if in.Action == "approve" {
		r := p.Review
		if r == nil || r.ID != in.Review || r.Kind != id || r.Digest != p.Digest || p.pending == nil || !time.Now().Before(r.Expires) {
			return errors.New("Approval expired or the plan changed. Review this step again.")
		}
		ticket = p.pending
	} else if !cleanup && p.Review != nil && time.Now().Before(p.Review.Expires) {
		return nil
	}
	// Freeze the exact selected files. Read from the approved revision, never
	// launch a command using mutable source checkout paths.
	var snapshot flowData
	if json.Unmarshal(prettyFlow(p.flowData), &snapshot) != nil {
		return errChanged
	}
	w := &flowWork{flowData: snapshot, project: p, step: id, ticket: ticket, manualCleanup: cleanup}
	if id == "host" {
		name := "deploy/environments/" + p.Config.Environment + "/hosts/site.json"
		b, e := readFlow(p.dir, name, 512<<10)
		if e != nil || !bytes.Equal(b, prettyFlow(flowPlaybook(p.Config))) {
			return errChanged
		}
		w.playbook = b
	}
	select {
	case p.server.execution <- struct{}{}:
	default:
		return errors.New("Another workflow is running. Retry when it finishes.")
	}
	if ticket != nil {
		if replan {
			p.labSession = true
		}
		how := "Approved "
		if in.Kind == "auto" {
			how = "Approved by your setting: "
		}
		p.event("approval", id, "", how+id+" · "+p.Digest[:12]+" · "+in.Review)
		if p.Config.Warehouse && id == "lab-setup" {
			p.Lab = &warehouseRun{ID: warehouseID(p.Run), Trust: ticket.token}
			w.Lab = &warehouseRun{ID: p.Lab.ID, Trust: p.Lab.Trust}
			p.labSession = true
		}
	}
	p.pending = nil
	p.Review = nil
	p.Status = "running"
	p.Active = id
	msg := "Inspecting prerequisites"
	if ticket != nil {
		msg = "Starting approved operation · " + p.Digest[:10]
	}
	p.step(id, "running", msg)
	if err := p.save(); err != nil {
		p.Active = ""
		p.Status = "paused"
		<-p.server.execution
		return err
	}
	limit := 12 * time.Minute
	if p.Config.managed() && id != "host" {
		limit = shipTimeout
	}
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	p.cancel = cancel
	go func() {
		defer cancel()
		result := w.run(ctx)
		if ctx.Err() != nil && result.state != "verified" && result.state != "restored" {
			result = flowUnknown("Interrupted. Check the actual target before retrying.")
		}
		p.Lock()
		<-p.server.execution
		p.Active = ""
		p.cancel = nil
		control := p.Status == "paused" || p.Status == "stopped"
		if result.review != nil {
			if control {
				result.state = "planned"
				result.detail = "Review again after resuming."
			} else {
				result.review.Kind = id
				result.review.Digest = w.Digest
				p.Review = result.review
				p.pending = result.ticket
			}
		}
		if result.image != "" {
			p.Image = result.image
		}
		if result.artifacts != nil {
			p.Artifacts = result.artifacts
		}
		if result.port > 0 && p.Recipe != nil {
			p.Recipe.Port = result.port
		}
		if result.release != nil {
			result.release.Watch = p.Release != nil && p.Release.Watch && p.Release.Environment == result.release.Environment
			p.Release = result.release
		}
		if result.state == "verified" {
			p.Failure = nil
		}
		if result.proof != nil {
			p.BuildProof = result.proof
		}
		if w.Config.Warehouse && w.Lab != nil {
			p.Lab = w.Lab
			if id == "destroy" && result.state == "verified" {
				p.Lab.Closed = true
				p.labSession = false
				if cleanup {
					result.state = "cleaned"
				}
			}
		}
		p.step(id, result.state, result.detail)
		if !control {
			p.Status = result.state
		}
		advance := !control && result.state == "verified"
		finishedLab := w.Config.Warehouse && id == "destroy" && p.Lab != nil && p.Lab.Closed
		explain := !control && (finishedLab || result.state == "blocked" || result.state == "failed" || result.state == "restored" || result.state == "unknown" || ticket != nil && result.state == "verified") && len(p.Turns) > 0 && p.Turns[len(p.Turns)-1].Status == "answered"
		if w.Config.managed() {
			// A missing setting has its own form, and the same failure twice
			// needs no second explanation. Ordinary progress speaks for itself.
			said := id + "\x00" + result.detail
			explain = !control && !result.needs && result.state != "verified" && result.review == nil && said != p.explained
			if explain {
				p.explained = said
			}
		}
		if e := p.save(); e != nil {
			advance = false
			explain = false
			p.Status = "paused"
		}
		review := ""
		if p.Review != nil && p.Status == "review" && result.review != nil && p.approves(id) {
			review = p.Review.ID
		}
		p.Unlock()
		if review != "" {
			_ = p.dispatch(flowInput{Action: "approve", Version: w.Version, Review: review, Kind: "auto"})
		}
		if advance {
			if err := p.dispatch(flowInput{Action: "review", Version: w.Version}); err != nil {
				p.Lock()
				if p.Version == w.Version && p.Status == "verified" {
					p.Status = "blocked"
					p.event("notice", id, "", err.Error())
					_ = p.save()
				}
				p.Unlock()
			}
		}
		if explain {
			request, _ := http.NewRequestWithContext(ctx, "POST", "http://127.0.0.1/", nil)
			message := "Explain the recorded " + id + " result and the next in-scope step. Do not perform an operation."
			if w.Config.managed() && result.state != "verified" {
				message = failureQuestion(id)
			}
			if finishedLab {
				message = "Summarize the lab checks that actually completed, any unverified or restored steps, and the final cleanup status. Do not perform any operations."
			}
			_ = p.respond(request, flowInput{Turn: flowID(), Version: w.Version, Message: message}, true)
		}
	}()
	return nil
}
func (w *flowWork) log(kind, tool, message string) {
	p := w.project
	p.Lock()
	defer p.Unlock()
	if p.Run != w.Run || p.Active != w.step {
		return
	}
	p.event(kind, w.step, tool, safeFlowText(message))
	_ = p.save()
}
func (w *flowWork) run(ctx context.Context) flowOutcome {
	if w.Config.Warehouse {
		return w.warehouse(ctx)
	}
	if len(w.Config.Tasks) > 0 {
		for i, task := range w.Config.Tasks {
			if w.step == taskStep(i) {
				return w.runTask(ctx, task)
			}
		}
		return flowBlocked("The selected step is not in this approved task plan.")
	}
	if w.Config.ships() && w.step != "host" {
		return w.ship(ctx)
	}
	if w.Config.clouds() {
		return w.cloud(ctx)
	}
	switch w.step {
	case "host":
		return w.host(ctx)
	case "monitor", "logs":
		return w.observe(ctx)
	case "build", "rehearsal", "release":
		if w.Target.Target == "local" && w.Config.Build == "static" {
			return w.localStatic(ctx)
		}
		return w.delivery(ctx)
	}
	return flowBlocked("This step has no registered adapter.")
}

// Reuse the very same preview and single-use run handlers as the standalone
// runner UI, including their profile, source, daemon and cleanup checks.
type flowResponse struct {
	bytes.Buffer
	header http.Header
	code   int
	onLine func(string)
	result []byte
}

func (r *flowResponse) Header() http.Header { return r.header }
func (r *flowResponse) WriteHeader(n int)   { r.code = n }
func (r *flowResponse) Flush() {
	var e buildlog.Event
	if json.Unmarshal(r.Bytes(), &e) != nil {
		r.code = 502
		return
	}
	r.Reset()
	if buildlog.Safe(e.Line) {
		r.onLine(e.Line)
	}
	if len(e.Result) > 0 {
		r.result = e.Result
	}
	if e.Error != "" {
		r.code = 502
		r.WriteString(e.Error)
	}
}

type flowReceipt struct {
	Ticket, Runner, Host, Destination, Image, Status string
	CleanupVerified                                  bool
	Plan                                             serviceReleasePlan
	Expires                                          time.Time
}

func (w *flowWork) agent(ctx context.Context, in agentBatchRequest) (flowReceipt, error) {
	endpoint := map[string]string{"build": "build", "rehearsal": "rehearsal", "release": "service-release"}[w.step]
	action := "preview"
	if w.ticket != nil {
		action = "run"
		if w.step == "release" {
			action = "apply"
		}
		in.Ticket = w.ticket.token
	}
	origin := "http://127.0.0.1:" + previewPort
	if desktopSecret != "" {
		origin = "http://127.0.0.1:8766"
	}
	req, _ := http.NewRequestWithContext(ctx, "POST", origin+"/api/agent/"+endpoint+"/"+action, bytes.NewReader(prettyFlow(in)))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", origin)
	req.Header.Set("X-Drydock-Conversation", "1")
	if w.step == "build" && action == "run" {
		req.Header.Set("Accept", buildlog.MediaType)
	}
	res := &flowResponse{header: http.Header{}, onLine: func(v string) { w.log("output", w.Config.CI, v) }}
	w.log("command", w.Config.CI, "Registered runner · "+endpoint+" / "+action+" · "+w.Revision[:12])
	w.project.server.mux.ServeHTTP(res, req)
	var result flowReceipt
	if res.code >= 400 {
		if res.code == 404 || res.Len() == 0 {
			return result, errors.New("This target has no available runner for this operation.")
		}
		return result, errors.New(flowClip(safeFlowText(strings.TrimSpace(res.String())), 500))
	}
	b := res.Bytes()
	if res.result != nil {
		b = res.result
	}
	if json.Unmarshal(b, &result) != nil {
		return result, errors.New("Incomplete runner receipt. Inspect target state.")
	}
	return result, nil
}
func (w *flowWork) delivery(ctx context.Context) flowOutcome {
	if w.Repo == "" || !reviewRevision.MatchString(w.Revision) {
		return flowBlocked("ZIP sources stay local. A remote build needs a pinned public GitHub commit.")
	}
	if !isSSHTarget(w.Target.Target) {
		return flowBlocked("Choose a registered Linux SSH runner for this build. Local execution is limited to static websites.")
	}
	if len(w.Components) > 1 && w.Config.Component == "" {
		return flowBlocked("Choose the deployable app root in Workflow settings.")
	}
	if w.step == "release" && len(w.Config.Bindings) > 0 {
		return flowBlocked("The private controller cannot inject credential aliases. No release was attempted.")
	}
	var evidence []repoReviewExcerpt
	for _, f := range w.Files {
		if f.Excluded {
			continue
		}
		b, e := readFlow(w.project.dir, "source/"+w.Snapshot+"/tree/"+w.SourcePrefix+f.Path, 512<<10)
		if e != nil || digestString(string(b)) != f.Hash {
			return flowBlocked(errChanged.Error())
		}
		evidence = append(evidence, repoReviewExcerpt{f.Path, flowClip(flowSourceText(f.Path, string(b)), 1200), len(b) > 1200})
		if len(evidence) == 8 {
			break
		}
	}
	if len(evidence) == 0 {
		return flowBlocked("This revision has no eligible source files.")
	}
	w.project.server.cache.remember(w.Repo, w.Revision, evidence)
	in := agentBatchRequest{agentRunnerCheck{w.Target.Target, w.Target.SSHScope, w.Target.SSHAuth}, w.Repo, w.Revision, ""}
	result, err := w.agent(ctx, in)
	if err != nil {
		if w.ticket != nil {
			return flowUnknown(err.Error())
		}
		return flowBlocked(err.Error())
	}
	if w.ticket == nil {
		if result.Ticket == "" || !time.Now().Before(result.Expires) {
			return flowBlocked("No current runner preview.")
		}
		t := flowTicket{token: result.Ticket}
		switch w.step {
		case "build":
			if w.Config.CI == "jenkins" && result.Runner != "jenkins" && !strings.HasPrefix(result.Runner, "jenkins-") {
				return flowBlocked("Select a registered Jenkins builder or change the CI provider. No job was queued.")
			}
			if w.Config.Job != "" && w.Config.Job != result.Runner {
				return flowBlocked("The selected job must match the registered builder name.")
			}
			return flowApproval("Build the pinned commit", fmt.Sprintf("%s · %s\n%s on %s. The operator’s registered recipe controls this build. Generated CI files are available for review.", w.Repo, w.Revision, result.Runner, result.Host), t, result.Expires)
		case "rehearsal":
			if result.Image != w.Image || !agentBatchImageID.MatchString(w.Image) {
				return flowBlocked("The built image changed. Prepare a new build.")
			}
			return flowApproval("Rehearse this image", result.Image+"\nRun the isolated batch on "+result.Destination+" and check cleanup.", t, result.Expires)
		case "release":
			plan := result.Plan
			if plan.Image != w.Image || !agentBatchImageID.MatchString(w.Image) {
				return flowBlocked("The rehearsed image changed. Review a new rehearsal.")
			}
			return flowApproval("Deploy privately", fmt.Sprintf("%s on %s · generation %d\nImage %s\nPrevious %s\nCandidate %s\nUse the registered private route and health policy. Restore and verify the previous version if the candidate fails.", plan.Service, plan.Destination, plan.Generation, plan.Image, plan.Previous, plan.Candidate), t, result.Expires)
		}
	}
	switch w.step {
	case "build":
		if result.Status == "build-reported" && agentBatchImageID.MatchString(result.Image) {
			return flowOutcome{state: "verified", detail: "Runner returned image " + result.Image, image: result.Image}
		}
	case "rehearsal":
		if result.Status == "passed" && result.CleanupVerified {
			return flowDone("Image rehearsal passed. Cleanup verified.")
		}
		if result.CleanupVerified {
			return flowBlocked("Rehearsal failed. Cleanup verified. No deployment started.")
		}
	case "release":
		if result.Status == "deployed-verified" {
			return flowDone("Private release verified by the service controller.")
		}
		if result.Status == "previous-verified" {
			return flowOutcome{state: "restored", detail: "Candidate failed. The previous version was restored and verified."}
		}
	}
	return flowUnknown("No verified outcome. Check the controller and cleanup before retrying.")
}
