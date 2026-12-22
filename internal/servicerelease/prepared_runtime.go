package servicerelease

import (
	"context"
	"errors"
)

// PreparedRuntime is an operation-scoped adapter for two services already
// started and vetted by the operator. It never launches processes or creates
// listeners. routedProbe must independently inspect the actual private route,
// including its selected identity and HTTP health.
type PreparedRuntime struct {
	router             *Router
	plan               Plan
	original, expected Snapshot
	candidate          *UnixUpstream
	routedProbe        func(context.Context, string) error
	prepared           bool
}

func NewPreparedRuntime(router *Router, plan Plan, reviewed Snapshot, candidate *UnixUpstream, routedProbe func(context.Context, string) error) (*PreparedRuntime, error) {
	if candidate == nil {
		return nil, ErrInvalid
	}
	r, err := newPreparedRuntime(router, plan, reviewed, routedProbe)
	if err != nil {
		return nil, err
	}
	r.candidate = candidate
	return r, nil
}

func newPreparedRuntime(router *Router, plan Plan, reviewed Snapshot, routedProbe func(context.Context, string) error) (*PreparedRuntime, error) {
	if router == nil || routedProbe == nil || !serviceID.MatchString(plan.Service) ||
		!attemptID.MatchString(plan.Attempt) || !digest.MatchString(plan.Previous) || !digest.MatchString(plan.Candidate) || plan.Previous == plan.Candidate || reviewed.Digest != plan.Previous {
		return nil, ErrInvalid
	}
	if router.Current() != reviewed {
		return nil, ErrStale
	}
	return &PreparedRuntime{router: router, plan: plan, original: reviewed, expected: reviewed, routedProbe: routedProbe}, nil
}
func (r *PreparedRuntime) Active(ctx context.Context, service string) (string, error) {
	if service != r.plan.Service {
		return "", ErrInvalid
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	return r.router.Current().Digest, nil
}
func (r *PreparedRuntime) PrepareCandidate(ctx context.Context, service, id, attempt string) error {
	if service != r.plan.Service || id != r.plan.Candidate || attempt != r.plan.Attempt {
		return ErrInvalid
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if r.router.Current() != r.original {
		return ErrStale
	}
	if err := r.router.Register(id, attempt, r.candidate); err != nil {
		return err
	}
	r.prepared = true
	return nil
}
func (r *PreparedRuntime) ProbeCandidate(ctx context.Context, service, id, attempt string) error {
	if service != r.plan.Service || id != r.plan.Candidate || attempt != r.plan.Attempt || !r.prepared {
		return ErrInvalid
	}
	return r.candidate.Probe(ctx, id)
}
func (r *PreparedRuntime) Swap(ctx context.Context, service, from, to string) error {
	if service != r.plan.Service || !r.prepared || r.expected.Digest != from ||
		!((from == r.plan.Previous && to == r.plan.Candidate) || (from == r.plan.Candidate && to == r.plan.Previous)) {
		return ErrStale
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	next, err := r.router.Switch(r.expected, to)
	if !errors.Is(err, ErrStale) && next.Digest == to && next.Generation == r.expected.Generation+1 {
		r.expected = next
	}
	return err
}
func (r *PreparedRuntime) ProbeActive(ctx context.Context, service, id string) error {
	if service != r.plan.Service || (id != r.plan.Previous && id != r.plan.Candidate) {
		return ErrInvalid
	}
	expected := r.expected
	if expected.Digest != id || r.router.Current() != expected {
		return ErrStale
	}
	if err := r.routedProbe(ctx, id); err != nil {
		return err
	}
	if r.router.Current() != expected {
		return ErrStale
	}
	return nil
}
func (r *PreparedRuntime) DiscardCandidate(ctx context.Context, service, id, attempt string) error {
	if service != r.plan.Service || id != r.plan.Candidate || attempt != r.plan.Attempt {
		return ErrInvalid
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if !r.prepared {
		return nil
	}
	if err := r.router.Discard(id, attempt); err != nil {
		return err
	}
	r.prepared = false
	return nil
}
