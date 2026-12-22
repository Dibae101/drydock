package rehearsal

import (
	"slices"
	"strings"
	"testing"
)

func TestBatchConfinedAndPinned(t *testing.T) {
	req := Request{Workspace: "test-workspace", Revision: strings.Repeat("a", 40), Target: "test-host", Image: "sha256:" + strings.Repeat("b", 64), RunID: strings.Repeat("c", 24)}
	obs := RuntimeEvidence{Rootless: true, Dedicated: true, ImageID: req.Image}
	a, err := PrepareBatch(req, obs)
	if err != nil {
		t.Fatal(err)
	}
	for _, flag := range []string{"--network=none", "--read-only", "--pull=never", "--rm", "--cap-drop=ALL", "--no-healthcheck", "no-new-privileges", "--pids-limit"} {
		if !slices.Contains(a.Arguments, flag) {
			t.Fatal("missing isolation flag", flag)
		}
	}
	if a.Arguments[len(a.Arguments)-1] != req.Image {
		t.Fatal("image must be the final argv item")
	}
	req.Target = "different-host"
	b, err := PrepareBatch(req, obs)
	if err != nil || a.Fingerprint == b.Fingerprint {
		t.Fatal("target change must change fingerprint")
	}
	for _, unsafe := range []RuntimeEvidence{
		{Rootless: false, Dedicated: true, ImageID: req.Image},
		{Rootless: true, Dedicated: false, ImageID: req.Image},
		{Rootless: true, Dedicated: true, ImageID: req.Image, DeclaredVolumes: 1},
		{Rootless: true, Dedicated: true, ImageID: "sha256:" + strings.Repeat("d", 64)},
	} {
		if _, err := PrepareBatch(req, unsafe); err == nil {
			t.Fatal("accepted unsafe runtime or image")
		}
	}
	req.Image = "example:latest"
	obs.ImageID = req.Image
	if _, err := PrepareBatch(req, obs); err == nil {
		t.Fatal("accepted mutable image tag")
	}
}

func TestBatchResultCannotClaimFalseSuccess(t *testing.T) {
	inv := Invocation{Fingerprint: strings.Repeat("a", 64)}
	pass := BatchResult{Fingerprint: inv.Fingerprint, Started: true, CleanupVerified: true}
	if err := ValidateBatchResult(inv, pass); err != nil {
		t.Fatal(err)
	}
	for label, change := range map[string]func(*BatchResult){
		"different approval": func(r *BatchResult) { r.Fingerprint = strings.Repeat("b", 64) },
		"did not start":      func(r *BatchResult) { r.Started = false },
		"timeout":            func(r *BatchResult) { r.TimedOut = true },
		"failed":             func(r *BatchResult) { r.ExitCode = 23 },
		"cleanup unknown":    func(r *BatchResult) { r.CleanupVerified = false },
	} {
		result := pass
		change(&result)
		if ValidateBatchResult(inv, result) == nil {
			t.Fatalf("invalid passing receipt: %s", label)
		}
	}
}
