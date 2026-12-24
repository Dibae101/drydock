package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"time"

	"drydock/internal/rehearsal"
)

const runnerDockerInfoFormat = `{"ID":{{json .ID}},"SecurityOptions":{{json .SecurityOptions}},"Labels":{{json .Labels}},"MemoryLimit":{{json .MemoryLimit}},"CPUCfsQuota":{{json .CPUCfsQuota}},"PidsLimit":{{json .PidsLimit}}}`

const agentRunnerRegistrationFile = ".drydock/agent-rehearsal-runner.json"

type agentRunnerBinding struct {
	releaseBinding
	rehearsal.DockerRegistration
}
type agentRunnerCheck struct{ Target, Profile, Auth string }

func loadAgentRunner(in agentRunnerCheck) (rehearsal.DockerRegistration, error) {
	var b agentRunnerBinding
	if !isSSHTarget(in.Target) || !profileScopePattern.MatchString(in.Profile) {
		return b.DockerRegistration, errors.New("Verify the selected Linux connection first.")
	}
	info, err := os.Lstat(agentRunnerRegistrationFile)
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 || info.Size() > 2048 {
		return b.DockerRegistration, errors.New("No dedicated rehearsal runner is registered for this workspace.")
	}
	f, err := os.Open(agentRunnerRegistrationFile)
	if err != nil {
		return b.DockerRegistration, errors.New("The runner registration cannot be read.")
	}
	defer f.Close()
	d := json.NewDecoder(io.LimitReader(f, 2049))
	d.DisallowUnknownFields()
	if d.Decode(&b) != nil || d.Decode(new(any)) != io.EOF || !rehearsal.ValidDockerRegistration(b.DockerRegistration) {
		return rehearsal.DockerRegistration{}, errors.New("The dedicated runner registration is invalid.")
	}
	profile, ok, err := loadSSHProfile(in.Target)
	if err != nil || !ok || !terminalProfileMatches(profile, in.Target, in.Profile, in.Auth) || profile.Host != b.Host || profile.User != b.User || profile.Port != b.Port {
		return rehearsal.DockerRegistration{}, errors.New("The verified connection does not match the registered runner.")
	}
	return b.DockerRegistration, nil
}

// Only the fixed engine information query can run during a preview.
func verifyRegisteredAgentDaemon(ctx context.Context, in agentRunnerCheck, reg rehearsal.DockerRegistration, execute agentRunnerExecute) error {
	if !rehearsal.ValidDockerRegistration(reg) {
		return errors.New("The dedicated runner registration is invalid.")
	}
	script := `exec /usr/bin/sudo -n -H -u drydock-rehearse /usr/bin/env -i PATH=/usr/bin:/bin ` + reg.DockerCLI() + ` --host 'unix://` + reg.Socket + `' info --format ` + runnerShellArg(runnerDockerInfoFormat)
	result, err := execute(ctx, in.Target, script, in.Profile, in.Auth)
	if err != nil || result.Status != "completed" || rehearsal.ValidateDockerDaemon(reg, []byte(result.Output)) != nil {
		return errors.New("The registered isolated container runtime could not be verified.")
	}
	return nil
}

func registerAgentRunnerCheck(mux *http.ServeMux, load func(agentRunnerCheck) (rehearsal.DockerRegistration, error), execute func(context.Context, string, string, string, string) (commandOutput, error)) {
	slots := make(chan struct{}, 1)
	mux.HandleFunc("POST /api/agent/runner", func(w http.ResponseWriter, r *http.Request) {
		if !dockerLocalOrigin(r) {
			http.Error(w, "Open the local workspace.", 403)
			return
		}
		var in agentRunnerCheck
		if !decodeLocalJSON(w, r, &in) {
			return
		}
		if !isSSHTarget(in.Target) || !profileScopePattern.MatchString(in.Profile) || (in.Auth != "agent" && in.Auth != "key") {
			http.Error(w, "Verify the selected Linux connection first.", 400)
			return
		}
		reg, err := load(in)
		if err != nil {
			http.Error(w, err.Error(), 409)
			return
		}
		if !rehearsal.ValidDockerRegistration(reg) {
			http.Error(w, "The dedicated runner registration is invalid.", 409)
			return
		}
		select {
		case slots <- struct{}{}:
			defer func() { <-slots }()
		default:
			http.Error(w, "Runner check already in progress.", 429)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		defer cancel()
		if err := verifyRegisteredAgentDaemon(ctx, in, reg, execute); err != nil {
			http.Error(w, err.Error()+" No rehearsal ran.", 502)
			return
		}
		latest, err := load(in)
		if err != nil || latest != reg {
			http.Error(w, "The verified runner registration changed.", 409)
			return
		}
		conversationJSON(w, struct{ Status string }{"ready"})
	})
}
