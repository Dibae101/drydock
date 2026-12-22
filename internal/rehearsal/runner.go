package rehearsal

import (
	"context"
	"errors"
	"time"
)

// BatchRuntime is implemented by a trusted isolated runtime adapter, never by
// model code or the client. It must use a dedicated daemon pinned across these
// operations, honor contexts, and only inspect/remove the named labeled run.
type BatchRuntime interface {
	Inspect(context.Context, Request) (RuntimeEvidence, error)
	Run(context.Context, Invocation) (started bool, exitCode int, err error)
	RemoveAndVerify(context.Context, string) (removedOrAbsent bool, err error)
}

const runLimit = 90 * time.Second
const cleanupLimit = 15 * time.Second

// RunBatch is called only after rehearsal consent. Release approval is separate.
// Cleanup uses a short independent context so that cancellation of the client or
// run cannot turn a leaked resource into a successful rehearsal.
func RunBatch(ctx context.Context, runtime BatchRuntime, req Request) (Invocation, BatchResult, error) {
	var result BatchResult
	if err := ctx.Err(); err != nil {
		return Invocation{}, result, err
	}
	bounded, cancel := context.WithTimeout(ctx, runLimit)
	defer cancel()
	evidence, err := runtime.Inspect(bounded, req)
	if err != nil {
		return Invocation{}, result, err
	}
	inv, err := PrepareBatch(req, evidence)
	if err != nil {
		return Invocation{}, result, err
	}
	if err := bounded.Err(); err != nil {
		return inv, result, err
	}
	result.Fingerprint = inv.Fingerprint
	result.Started, result.ExitCode, err = runtime.Run(bounded, inv)
	result.TimedOut = errors.Is(bounded.Err(), context.DeadlineExceeded) || errors.Is(err, context.DeadlineExceeded)
	aborted := bounded.Err()
	cleanup, cancelCleanup := context.WithTimeout(context.WithoutCancel(ctx), cleanupLimit)
	defer cancelCleanup()
	removed, cleanupErr := runtime.RemoveAndVerify(cleanup, req.RunID)
	result.CleanupVerified = removed && cleanupErr == nil && cleanup.Err() == nil
	return inv, result, errors.Join(err, aborted, cleanupErr, ValidateBatchResult(inv, result))
}
