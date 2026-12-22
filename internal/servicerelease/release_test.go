package servicerelease

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
)

type fakeRuntime struct {
	p                Plan
	active, scenario string
	calls            []string
	cancel           context.CancelFunc
}

var simulatedFailure = errors.New("simulated failure")

func (r *fakeRuntime) Active(context.Context, string) (string, error) {
	r.calls = append(r.calls, "inspect")
	return r.active, nil
}
func (r *fakeRuntime) PrepareCandidate(context.Context, string, string, string) error {
	r.calls = append(r.calls, "stage")
	return nil
}
func (r *fakeRuntime) ProbeCandidate(context.Context, string, string, string) error {
	r.calls = append(r.calls, "candidate-health")
	if r.scenario == "candidate-fails" {
		return simulatedFailure
	}
	return nil
}
func (r *fakeRuntime) Swap(ctx context.Context, _ string, old, new string) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if r.active != old {
		return ErrStale
	}
	if new == r.p.Previous && r.scenario == "rollback-fails" {
		return simulatedFailure
	}
	r.calls = append(r.calls, "switch")
	r.active = new
	if old == r.p.Previous {
		switch r.scenario {
		case "unknown-switch":
			return simulatedFailure
		case "cancel-after-switch":
			r.cancel()
		case "other-release":
			r.active = "sha256:" + strings.Repeat("c", 64)
		}
	}
	return nil
}
func (r *fakeRuntime) ProbeActive(ctx context.Context, _ string, want string) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	r.calls = append(r.calls, "active-health")
	if r.active != want {
		return ErrStale
	}
	if want == r.p.Candidate && (r.scenario == "route-fails" || r.scenario == "rollback-fails") {
		return simulatedFailure
	}
	return nil
}
func (r *fakeRuntime) DiscardCandidate(_ context.Context, _ string, id, attempt string) error {
	if attempt != r.p.Attempt {
		return errors.New("wrong attempt")
	}
	if r.active == id {
		return errors.New("attempted to delete an active release")
	}
	r.calls = append(r.calls, "discard")
	return nil
}
func TestPrivateReleaseAndRollback(t *testing.T) {
	p := Plan{Service: "fixture", Attempt: strings.Repeat("d", 24), Previous: "sha256:" + strings.Repeat("a", 64), Candidate: "sha256:" + strings.Repeat("b", 64)}
	for _, tc := range []struct {
		name, state string
		cleanup     bool
		switches    int
	}{
		{"success", "verified", false, 1},
		{"candidate-fails", "previous-verified", true, 0},
		{"route-fails", "previous-verified", true, 2},
		{"unknown-switch", "previous-verified", true, 2},
		{"cancel-after-switch", "previous-verified", true, 2},
		{"rollback-fails", "recovery-unverified", false, 1},
		{"other-release", "recovery-unverified", false, 1},
		{"stale", "blocked", false, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			r := fakeRuntime{p: p, active: p.Previous, scenario: tc.name, cancel: cancel}
			if tc.name == "stale" {
				r.active = "sha256:" + strings.Repeat("c", 64)
			}
			got, err := Apply(ctx, &r, p)
			if got.State != tc.state || got.CleanupVerified != tc.cleanup || (err == nil) != (tc.name == "success") {
				t.Fatalf("result=%+v err=%v calls=%v", got, err, r.calls)
			}
			n := 0
			for _, call := range r.calls {
				if call == "switch" {
					n++
				}
			}
			if n != tc.switches {
				t.Fatal("wrong number of switches")
			}
			if tc.state == "previous-verified" && r.active != p.Previous {
				t.Fatal("failed to restore previous digest")
			}
			if tc.name == "stale" && slices.Contains(r.calls, "stage") {
				t.Fatal("staged a stale release")
			}
			if tc.state == "recovery-unverified" && slices.Contains(r.calls, "discard") {
				t.Fatal("unsafe deletion during uncertain recovery")
			}
		})
	}
}
