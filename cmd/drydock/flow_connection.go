package main

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"time"
)

// Capacity is evidence about a past check. Liveness belongs to this process
// and this exact target selection. Never save it in a plan or approval digest.
type sshObservation struct {
	Reachable bool      `json:"reachable"`
	CheckedAt time.Time `json:"checkedAt"`
	Detail    string    `json:"detail,omitempty"`
	target    *targetCheck
}

func pingSSH(ctx context.Context, t *targetCheck) string {
	profile, err := flowProfile(t)
	if err != nil {
		return "The saved SSH profile is missing or has changed. Select the correct server and verify it again."
	}
	if profile.Agent && os.Getenv("SSH_AUTH_SOCK") == "" {
		return "The SSH agent is unavailable. Load the key and reconnect, or choose a local key file."
	}
	ctx, cancel := context.WithTimeout(ctx, 7*time.Second)
	defer cancel()
	// Verify host key, authentication and session creation. A listening TCP
	// port is insufficient. No capacity scan, shell input or tool discovery.
	cmd := exec.CommandContext(ctx, "/usr/bin/ssh", append(profile.args(), "true")...)
	cmd.Env = append(os.Environ(), "LC_ALL=C")
	if _, err := cmd.Output(); err != nil {
		return sshReadinessHint(err, ctx.Err())
	}
	return ""
}

func (p *flowProject) checkConnection(ctx context.Context, in flowInput, ping func(context.Context, *targetCheck) string) (*sshObservation, error) {
	p.Lock()
	t := p.Target
	if t == nil || !isSSHTarget(t.Target) || t.Target != in.Target || t.SSHScope != in.Profile || t.SSHAuth != in.Auth {
		p.Unlock()
		return nil, errDifferentSSHProfile
	}
	p.checkSequence++
	seq := p.checkSequence
	p.Unlock()

	detail := ping(ctx, t)
	p.Lock()
	defer p.Unlock()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if t != p.Target || seq != p.checkSequence {
		return nil, errChanged
	}
	p.live = &sshObservation{target: t, CheckedAt: time.Now().UTC(), Reachable: detail == "", Detail: detail}
	return p.live, nil
}

// Caller holds the project lock. A successful observation has a short lifetime.
// A failed one must be cleared by a successful check before starting new work.
func (p *flowProject) connectionStatus() string {
	if p.Target == nil || p.live == nil || p.live.target != p.Target {
		return "unverified"
	}
	if !p.live.Reachable {
		return "disconnected"
	}
	if time.Since(p.live.CheckedAt) > 35*time.Second {
		return "unverified"
	}
	return "connected"
}

var errOffline = errors.New("The SSH connection is unavailable. Check the server connection before trying again.")
