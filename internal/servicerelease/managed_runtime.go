package servicerelease

import (
	"context"
	"errors"
)

// CandidateSupervisor is a trusted host adapter to approved artifacts. It
// accepts no model-supplied commands, environment, paths or listeners.
// Stop must be idempotent and target only resources owned by Plan.Attempt,
// including any resources created before Start returned an error.
type CandidateSupervisor interface {
	Start(context.Context, Plan) (*UnixUpstream, error)
	Stop(context.Context, Plan) error
}

type ManagedRuntime struct {
	*PreparedRuntime
	supervisor     CandidateSupervisor
	startRequested bool
}

func NewManagedRuntime(router *Router, plan Plan, reviewed Snapshot, supervisor CandidateSupervisor, routedProbe func(context.Context, string) error) (*ManagedRuntime, error) {
	if supervisor == nil {
		return nil, ErrInvalid
	}
	base, err := newPreparedRuntime(router, plan, reviewed, routedProbe)
	if err != nil {
		return nil, err
	}
	return &ManagedRuntime{PreparedRuntime: base, supervisor: supervisor}, nil
}
func (r *ManagedRuntime) PrepareCandidate(ctx context.Context, service, id, attempt string) error {
	if service != r.plan.Service || id != r.plan.Candidate || attempt != r.plan.Attempt || r.startRequested {
		return ErrInvalid
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if r.router.Current() != r.original {
		return ErrStale
	}
	r.startRequested = true
	upstream, err := r.supervisor.Start(ctx, r.plan)
	if err != nil {
		return err
	}
	if upstream == nil {
		return errors.New("candidate supervisor did not supply a private upstream")
	}
	r.candidate = upstream
	return r.PreparedRuntime.PrepareCandidate(ctx, service, id, attempt)
}
func (r *ManagedRuntime) DiscardCandidate(ctx context.Context, service, id, attempt string) error {
	if err := r.PreparedRuntime.DiscardCandidate(ctx, service, id, attempt); err != nil {
		return err
	}
	if !r.startRequested {
		return nil
	}
	if r.router.Current().Digest == id {
		return errors.New("refusing to stop the active candidate")
	}
	if err := r.supervisor.Stop(ctx, r.plan); err != nil {
		return err
	}
	r.startRequested = false
	return nil
}

var _ Runtime = (*ManagedRuntime)(nil)
