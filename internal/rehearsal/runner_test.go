package rehearsal

import (
	"context"
	"errors"
	"strings"
	"testing"
)

type testRuntime struct {
	evidence RuntimeEvidence
	run      func(context.Context, Invocation) (bool, int, error)
	remove   func(context.Context, string) (bool, error)
}

func (r testRuntime) Inspect(context.Context, Request) (RuntimeEvidence, error) {
	return r.evidence, nil
}
func (r testRuntime) Run(ctx context.Context, inv Invocation) (bool, int, error) {
	return r.run(ctx, inv)
}
func (r testRuntime) RemoveAndVerify(ctx context.Context, id string) (bool, error) {
	return r.remove(ctx, id)
}

func TestRunnerCleansUpAfterCancellationAndFailsClosed(t *testing.T) {
	req := Request{Workspace: "test", Revision: strings.Repeat("a", 40), Target: "test", Image: "sha256:" + strings.Repeat("b", 64), RunID: strings.Repeat("c", 24)}
	for _, scenario := range []string{"success", "cancelled", "nonzero", "cleanup-unverified", "unverified-daemon"} {
		t.Run(scenario, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			called, cleaned := false, false
			runtime := testRuntime{
				evidence: RuntimeEvidence{Rootless: true, Dedicated: scenario != "unverified-daemon", ImageID: req.Image},
				run: func(_ context.Context, inv Invocation) (bool, int, error) {
					called = true
					if len(inv.Arguments) == 0 || inv.Arguments[len(inv.Arguments)-1] != req.Image {
						t.Fatal("wrong image")
					}
					if scenario == "cancelled" {
						cancel()
						return true, -1, context.Canceled
					}
					if scenario == "nonzero" {
						return true, 23, nil
					}
					return true, 0, nil
				},
				remove: func(ctx context.Context, id string) (bool, error) {
					cleaned = true
					if ctx.Err() != nil || id != req.RunID {
						t.Fatal("cleanup must remain available and scoped")
					}
					return scenario != "cleanup-unverified", nil
				},
			}
			_, got, err := RunBatch(ctx, runtime, req)
			if scenario == "success" && (err != nil || !got.CleanupVerified) {
				t.Fatalf("run failed: %v", err)
			}
			if scenario != "success" && err == nil {
				t.Fatal("unsafe rehearsal treated as success")
			}
			if scenario == "unverified-daemon" && (called || cleaned) {
				t.Fatal("touched unverified daemon")
			}
			if scenario != "unverified-daemon" && (!called || !cleaned) {
				t.Fatal("did not run cleanup")
			}
			if scenario == "cancelled" && !errors.Is(err, context.Canceled) {
				t.Fatal("lost cancellation")
			}
		})
	}
}
