// Package servicerelease coordinates a private candidate cutover. It does not
// grant approval, execute arbitrary commands, publish an endpoint, or implement
// a production runtime. The adapter must isolate candidates and enforce atomic
// compare-and-swap and immutable release identities at the target.
package servicerelease

import (
	"context"
	"errors"
	"regexp"
	"time"
)

var digest = regexp.MustCompile("^sha256:[a-f0-9]{64}$")
var attemptID = regexp.MustCompile("^[a-f0-9]{24}$")
var serviceID = regexp.MustCompile("^[a-z][a-z0-9-]{0,47}$")

// Previous and Candidate are digests of immutable release manifests, not tags.
type Plan struct {
	Service, Previous, Candidate, Attempt string
}

// Runtime probes must verify both the expected immutable release identity and
// health, not just HTTP success. DiscardCandidate must atomically refuse to
// remove active resources or resources not owned by the supplied attempt.
type Runtime interface {
	Active(context.Context, string) (string, error)
	PrepareCandidate(context.Context, string, string, string) error
	ProbeCandidate(context.Context, string, string, string) error
	Swap(context.Context, string, string, string) error
	ProbeActive(context.Context, string, string) error
	DiscardCandidate(context.Context, string, string, string) error
}

type Result struct {
	State               string
	Previous, Candidate string
	CleanupVerified     bool
}

var ErrStale = errors.New("the active release no longer matches the approved previous image")
var ErrInvalid = errors.New("a private service and two different immutable images are required")

// Apply runs only after the caller consumes approval for this exact plan and
// independently verifies both the deployment target and rehearsal receipt.
func Apply(ctx context.Context, r Runtime, p Plan) (Result, error) {
	out := Result{State: "blocked", Previous: p.Previous, Candidate: p.Candidate}
	if !serviceID.MatchString(p.Service) || !attemptID.MatchString(p.Attempt) || !digest.MatchString(p.Previous) || !digest.MatchString(p.Candidate) || p.Previous == p.Candidate {
		return out, ErrInvalid
	}
	bounded, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	active, err := r.Active(bounded, p.Service)
	if err != nil {
		return out, err
	}
	if active != p.Previous {
		return out, ErrStale
	}
	if err := r.ProbeActive(bounded, p.Service, p.Previous); err != nil {
		return out, errors.Join(errors.New("previous release is not healthy"), err)
	}
	if err := r.PrepareCandidate(bounded, p.Service, p.Candidate, p.Attempt); err != nil {
		return recoverCandidate(ctx, r, p, out, err)
	}
	if err := r.ProbeCandidate(bounded, p.Service, p.Candidate, p.Attempt); err != nil {
		return recoverCandidate(ctx, r, p, out, err)
	}
	if err := r.Swap(bounded, p.Service, p.Previous, p.Candidate); err != nil {
		return recoverCandidate(ctx, r, p, out, err)
	}
	if err := r.ProbeActive(bounded, p.Service, p.Candidate); err != nil {
		return recoverCandidate(ctx, r, p, out, err)
	}
	if err := bounded.Err(); err != nil {
		return recoverCandidate(ctx, r, p, out, err)
	}
	out.State = "verified"
	return out, nil
}

func recoverCandidate(ctx context.Context, r Runtime, p Plan, out Result, cause error) (Result, error) {
	restore, cancel := context.WithTimeout(context.WithoutCancel(ctx), 20*time.Second)
	defer cancel()
	out.State = "recovery-unverified"
	active, err := r.Active(restore, p.Service)
	if err != nil {
		return out, errors.Join(cause, err)
	}
	switch active {
	case p.Candidate:
		if err := r.Swap(restore, p.Service, p.Candidate, p.Previous); err != nil {
			return out, errors.Join(cause, err)
		}
	case p.Previous:
	default:
		return out, errors.Join(cause, ErrStale)
	}
	if err := r.ProbeActive(restore, p.Service, p.Previous); err != nil {
		return out, errors.Join(cause, err)
	}
	out.State = "previous-verified"
	if err := r.DiscardCandidate(restore, p.Service, p.Candidate, p.Attempt); err != nil {
		return out, errors.Join(cause, err)
	}
	if err := restore.Err(); err != nil {
		return out, errors.Join(cause, err)
	}
	out.CleanupVerified = true
	return out, cause
}
