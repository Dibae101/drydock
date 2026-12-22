package rehearsal

import (
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestReleaseApprovalBoundToPassingRehearsalAndManifest(t *testing.T) {
	var book ApprovalBook
	req := Request{Workspace: "test-workspace", Revision: strings.Repeat("a", 40), Target: "test-host", Image: "sha256:" + strings.Repeat("b", 64), RunID: strings.Repeat("c", 24)}
	runtime := RuntimeEvidence{Rootless: true, Dedicated: true, ImageID: req.Image}
	manifest := strings.Repeat("d", 64)
	now := time.Date(2026, 12, 21, 20, 0, 0, 0, time.UTC)
	inv, err := PrepareBatch(req, runtime)
	if err != nil {
		t.Fatal(err)
	}
	result := BatchResult{Fingerprint: inv.Fingerprint, Started: true, CleanupVerified: true}
	issue := func() string {
		id, err := book.IssueAfterConfirmation(req, runtime, result, manifest, now)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	failed := result
	failed.ExitCode = 1
	if _, err := book.IssueAfterConfirmation(req, runtime, failed, manifest, now); err == nil {
		t.Fatal("approved failed rehearsal")
	}
	for name, run := range map[string]func(string) error{
		"different target": func(id string) error {
			changed := req
			changed.Target = "another-host"
			return book.Consume(id, changed, runtime, manifest, now)
		},
		"different source": func(id string) error {
			changed := req
			changed.Revision = strings.Repeat("f", 40)
			return book.Consume(id, changed, runtime, manifest, now)
		},
		"different files": func(id string) error { return book.Consume(id, req, runtime, strings.Repeat("f", 64), now) },
		"expired":         func(id string) error { return book.Consume(id, req, runtime, manifest, now.Add(approvalLifetime)) },
	} {
		id := issue()
		if run(id) == nil || book.Consume(id, req, runtime, manifest, now) == nil {
			t.Fatal("accepted or failed to retire", name)
		}
	}
	id := issue()
	var success atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if book.Consume(id, req, runtime, manifest, now) == nil {
				success.Add(1)
			}
		}()
	}
	wg.Wait()
	if success.Load() != 1 {
		t.Fatalf("expected exactly one consumption, got %d", success.Load())
	}
}
