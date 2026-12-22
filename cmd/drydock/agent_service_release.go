package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"net/http"
	"regexp"
	"sync"
	"time"

	"drydock/internal/rehearsal"
	"drydock/internal/servicerelease"
)

type serviceReleasePlan struct {
	Service, Previous, Candidate, Image, Destination, Binding string
	Generation                                                uint64
}

type serviceReleaseReceipt struct {
	request    rehearsal.Request
	invocation rehearsal.Invocation
	result     rehearsal.BatchResult
	expires    time.Time
}
type serviceReleasePending struct {
	binding            agentBatchRequest
	plan               serviceReleasePlan
	receiptFingerprint string
	expires            time.Time
}
type agentServiceGate struct {
	mu       sync.Mutex
	receipts map[agentBatchRequest]serviceReleaseReceipt
	pending  map[string]serviceReleasePending
}

const rehearsalEvidenceLifetime = 10 * time.Minute

var registeredServiceName = regexp.MustCompile("^[a-z][a-z0-9-]{0,47}$")

func (g *agentServiceGate) record(in agentBatchRequest, req rehearsal.Request, inv rehearsal.Invocation, result rehearsal.BatchResult) {
	if in.Ticket != "" || req.Workspace != in.Repo || req.Revision != in.Revision || req.Target != in.Profile || rehearsal.ValidateBatchResult(inv, result) != nil {
		return
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.receipts == nil {
		g.receipts = map[agentBatchRequest]serviceReleaseReceipt{}
	}
	now := time.Now()
	for key, receipt := range g.receipts {
		if !now.Before(receipt.expires) {
			delete(g.receipts, key)
		}
	}
	if len(g.receipts) >= 24 {
		for key := range g.receipts {
			delete(g.receipts, key)
			break
		}
	}
	g.receipts[in] = serviceReleaseReceipt{req, inv, result, now.Add(rehearsalEvidenceLifetime)}
}
func (g *agentServiceGate) snapshot(in agentBatchRequest, image string) (serviceReleaseReceipt, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	receipt, ok := g.receipts[in]
	if !ok || !time.Now().Before(receipt.expires) || receipt.request.Image != image ||
		rehearsal.ValidateBatchResult(receipt.invocation, receipt.result) != nil {
		return serviceReleaseReceipt{}, errors.New("Run a successful rehearsal for this exact image, source revision and server first.")
	}
	return receipt, nil
}

func registerAgentServiceRelease(mux *http.ServeMux, g *agentServiceGate, verifySource func(agentBatchRequest) bool, loadImage func(agentBatchRequest) (string, error),
	resolve func(context.Context, agentBatchRequest) (serviceReleasePlan, error), apply func(context.Context, agentBatchRequest, serviceReleasePlan) (servicerelease.Result, error)) {
	slots := make(chan struct{}, 1)
	parse := func(w http.ResponseWriter, r *http.Request, in *agentBatchRequest) bool {
		if !dockerLocalOrigin(r) {
			http.Error(w, "Open the local workspace.", 403)
			return false
		}
		if !decodeLocalJSON(w, r, in) {
			return false
		}
		repo, ok := parsePublicRepo("https://github.com/" + in.Repo)
		if !ok || repo != in.Repo || !reviewRevision.MatchString(in.Revision) || !isSSHTarget(in.Target) || !profileScopePattern.MatchString(in.Profile) || (in.Auth != "agent" && in.Auth != "key") {
			http.Error(w, "Choose a reviewed repository and verified Linux target.", 400)
			return false
		}
		return true
	}
	get := func(w http.ResponseWriter, r *http.Request, in agentBatchRequest) (serviceReleasePlan, serviceReleaseReceipt, bool) {
		if !verifySource(in) {
			http.Error(w, "Review this source revision before approving a release.", 409)
			return serviceReleasePlan{}, serviceReleaseReceipt{}, false
		}
		image, err := loadImage(in)
		if err != nil || !agentBatchImageID.MatchString(image) {
			http.Error(w, "No matching reviewed image is registered.", 409)
			return serviceReleasePlan{}, serviceReleaseReceipt{}, false
		}
		receipt, err := g.snapshot(in, image)
		if err != nil {
			http.Error(w, err.Error(), 409)
			return serviceReleasePlan{}, serviceReleaseReceipt{}, false
		}
		if resolve == nil || apply == nil {
			http.Error(w, "Rehearsal passed, but this build has no connected service-release adapter. Nothing can be deployed from this card.", 409)
			return serviceReleasePlan{}, serviceReleaseReceipt{}, false
		}
		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		defer cancel()
		plan, err := resolve(ctx, in)
		if err != nil || !registeredServiceName.MatchString(plan.Service) || !agentBatchImageID.MatchString(plan.Previous) || !agentBatchImageID.MatchString(plan.Candidate) ||
			plan.Previous == plan.Candidate || plan.Image != image || plan.Generation == 0 || !profileScopePattern.MatchString(plan.Binding) || !safeAgentText(plan.Destination, 160) {
			http.Error(w, "The registered service, route or release image could not be verified.", 409)
			return serviceReleasePlan{}, serviceReleaseReceipt{}, false
		}
		return plan, receipt, true
	}
	mux.HandleFunc("POST /api/agent/service-release/preview", func(w http.ResponseWriter, r *http.Request) {
		var in agentBatchRequest
		if !parse(w, r, &in) {
			return
		}
		if in.Ticket != "" {
			http.Error(w, "Invalid release preview.", 400)
			return
		}
		plan, receipt, ok := get(w, r, in)
		if !ok {
			return
		}
		var random [32]byte
		if _, err := rand.Read(random[:]); err != nil {
			http.Error(w, "Could not prepare release approval.", 500)
			return
		}
		id := hex.EncodeToString(random[:])
		now := time.Now()
		expires := now.Add(2 * time.Minute)
		if receipt.expires.Before(expires) {
			expires = receipt.expires
		}
		g.mu.Lock()
		defer g.mu.Unlock()
		if g.pending == nil {
			g.pending = map[string]serviceReleasePending{}
		}
		for key, p := range g.pending {
			if !now.Before(p.expires) {
				delete(g.pending, key)
			}
		}
		if len(g.pending) >= 12 {
			http.Error(w, "Too many outstanding release approvals.", 429)
			return
		}
		g.pending[id] = serviceReleasePending{in, plan, receipt.invocation.Fingerprint, expires}
		conversationJSON(w, struct {
			Ticket  string
			Plan    serviceReleasePlan
			Expires time.Time
		}{id, plan, expires})
	})
	mux.HandleFunc("POST /api/agent/service-release/apply", func(w http.ResponseWriter, r *http.Request) {
		var in agentBatchRequest
		if !parse(w, r, &in) {
			return
		}
		select {
		case slots <- struct{}{}:
			defer func() { <-slots }()
		default:
			http.Error(w, "A private release is already running.", 429)
			return
		}
		ticket := in.Ticket
		in.Ticket = ""
		g.mu.Lock()
		pending, found := g.pending[ticket]
		delete(g.pending, ticket)
		g.mu.Unlock()
		if !found || !time.Now().Before(pending.expires) || in != pending.binding {
			http.Error(w, "Release approval expired, was used, or no longer matches.", 409)
			return
		}
		plan, receipt, ok := get(w, r, in)
		if !ok {
			return
		}
		if plan != pending.plan || receipt.invocation.Fingerprint != pending.receiptFingerprint {
			http.Error(w, "The reviewed release, route or rehearsal changed. Review again.", 409)
			return
		}
		_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(115 * time.Second))
		result, err := apply(r.Context(), in, plan)
		status := "unverified"
		if err == nil && result.State == "verified" && result.Candidate == plan.Candidate && result.Previous == plan.Previous {
			status = "deployed-verified"
		}
		if err != nil && result.State == "previous-verified" && result.Previous == plan.Previous {
			status = "previous-verified"
		}
		conversationJSON(w, struct {
			Status          string
			CleanupVerified bool
		}{status, result.CleanupVerified})
	})
}
