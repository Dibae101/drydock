// Package rehearsal prepares bounded commands. It neither approves nor executes
// them. The runtime adapter must verify its dedicated daemon and inspected image
// immediately before an approved invocation; model text cannot supply either.
package rehearsal

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"regexp"
)

var imageID = regexp.MustCompile("^sha256:[0-9a-f]{64}$")
var appArmorProfile = regexp.MustCompile("^[a-z0-9][a-z0-9.-]{0,47}$")

func validAppArmorProfile(profile string) bool {
	return profile == "" || (profile != "unconfined" && appArmorProfile.MatchString(profile))
}

var runID = regexp.MustCompile("^[0-9a-f]{24}$")

type Request struct {
	Workspace, Revision, Target, Image, RunID string
}

type RuntimeEvidence struct {
	Rootless, Dedicated bool
	ImageID             string
	AppArmorProfile     string
	DeclaredVolumes     int
}

type Invocation struct {
	Arguments   []string
	Fingerprint string
}

// PrepareBatch confines a prebuilt fixture to a one-shot container. This is not
// a build operation or a service deployment; the caller enforces wall-clock
// timeout and labeled cleanup independently of the Docker client process.
func PrepareBatch(req Request, observed RuntimeEvidence) (Invocation, error) {
	if !observed.Rootless || !observed.Dedicated {
		return Invocation{}, errors.New("a verified dedicated rootless Docker daemon is required")
	}
	if !imageID.MatchString(req.Image) || observed.ImageID != req.Image || observed.DeclaredVolumes != 0 || !validAppArmorProfile(observed.AppArmorProfile) {
		return Invocation{}, errors.New("a verified immutable local image without declared volumes is required")
	}
	if req.Workspace == "" || len(req.Workspace) > 160 || !regexp.MustCompile("^[0-9a-f]{40}$").MatchString(req.Revision) ||
		req.Target == "" || len(req.Target) > 160 || !runID.MatchString(req.RunID) {
		return Invocation{}, errors.New("a pinned workspace, source, target and generated run identifier are required")
	}
	args := []string{"run", "--rm", "--pull=never", "--name", "drydock-rehearse-" + req.RunID,
		"--label", "dev.drydock.rehearsal=" + req.RunID,
		"--network=none", "--read-only", "--tmpfs", "/tmp:rw,noexec,nosuid,nodev,size=32m",
		"--user", "65532:65532", "--cap-drop=ALL", "--security-opt", "no-new-privileges",
		"--pids-limit", "48", "--memory", "384m", "--cpus", "1", "--no-healthcheck",
		"--log-driver", "none"}
	if observed.AppArmorProfile != "" {
		args = append(args, "--security-opt", "apparmor="+observed.AppArmorProfile)
	}
	args = append(args, req.Image)
	encoded, err := json.Marshal(struct {
		Request   Request
		Arguments []string
	}{req, args})
	if err != nil {
		return Invocation{}, err
	}
	sum := sha256.Sum256(encoded)
	return Invocation{Arguments: args, Fingerprint: hex.EncodeToString(sum[:])}, nil
}

// BatchResult is formed from runner observations, not model or UI claims.
type BatchResult struct {
	Fingerprint                        string
	Started, TimedOut, CleanupVerified bool
	ExitCode                           int
}

// ValidateBatchResult records no approval. A passing result is only evidence
// that this exact bounded rehearsal completed successfully and was cleaned up.
func ValidateBatchResult(inv Invocation, observed BatchResult) error {
	if !shaFingerprint.MatchString(inv.Fingerprint) || observed.Fingerprint != inv.Fingerprint {
		return errors.New("rehearsal result does not match the prepared invocation")
	}
	if !observed.Started || observed.TimedOut || observed.ExitCode != 0 {
		return errors.New("the rehearsal did not run successfully")
	}
	if !observed.CleanupVerified {
		return errors.New("rehearsal cleanup was not verified")
	}
	return nil
}

var shaFingerprint = regexp.MustCompile("^[0-9a-f]{64}$")
