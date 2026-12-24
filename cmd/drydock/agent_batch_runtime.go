package main

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"drydock/internal/rehearsal"
)

type agentRunnerExecute func(context.Context, string, string, string, string) (commandOutput, error)
type agentBatchRuntime struct {
	binding      agentRunnerCheck
	registration rehearsal.DockerRegistration
	request      rehearsal.Request
	execute      agentRunnerExecute
	evidence     rehearsal.RuntimeEvidence
}

var safeRunnerRunID = regexp.MustCompile("^[a-f0-9]{24}$")
var safeDockerID = regexp.MustCompile("^[a-f0-9]{64}$")

func runnerShellArg(value string) string {
	return "'" + strings.ReplaceAll(value, "'", "'\"'\"'") + "'"
}
func (a *agentBatchRuntime) call(ctx context.Context, args []string, suffix string) (commandOutput, error) {
	if !rehearsal.ValidDockerRegistration(a.registration) || len(args) < 2 || args[0] != "--host" || args[1] != "unix://"+a.registration.Socket {
		return commandOutput{}, errors.New("rehearsal command was not bound to the dedicated runner")
	}
	quoted := make([]string, 0, len(args))
	for _, arg := range args {
		quoted = append(quoted, runnerShellArg(arg))
	}
	script := "/usr/bin/sudo -n -H -u drydock-rehearse /usr/bin/env -i PATH=/usr/bin:/bin /usr/bin/timeout -k 3s 60s " + a.registration.DockerCLI() + " " + strings.Join(quoted, " ") + suffix
	return a.execute(ctx, a.binding.Target, script, a.binding.Profile, a.binding.Auth)
}
func (a *agentBatchRuntime) query(ctx context.Context, args []string) ([]byte, error) {
	if len(args) == 5 && args[2] == "info" && args[3] == "--format" {
		args[4] = runnerDockerInfoFormat
	}
	if len(args) == 7 && args[2] == "image" && args[3] == "inspect" && args[4] == "--format" {
		args[5] = `{"Id":{{json .Id}},"Config":{"Volumes":{{json (index .Config "Volumes")}}}}`
	}
	result, err := a.call(ctx, args, "")
	if err != nil || result.Status != "completed" {
		return nil, errors.New("dedicated runner inspection failed")
	}
	return []byte(result.Output), nil
}
func (a *agentBatchRuntime) Inspect(ctx context.Context, request rehearsal.Request) (rehearsal.RuntimeEvidence, error) {
	if request != a.request {
		return rehearsal.RuntimeEvidence{}, errors.New("rehearsal request changed")
	}
	got, err := rehearsal.ProbeDocker(ctx, a.registration, a.query, request)
	if err == nil {
		a.evidence = got
	}
	return got, err
}
func (a *agentBatchRuntime) Run(ctx context.Context, inv rehearsal.Invocation) (bool, int, error) {
	expected, err := rehearsal.PrepareBatch(a.request, a.evidence)
	if err != nil || expected.Fingerprint != inv.Fingerprint || !sameArgs(expected.Arguments, inv.Arguments) {
		return false, -1, errors.New("the prepared rehearsal no longer matches")
	}
	// Container output cannot forge a status receipt; it is discarded here.
	result, err := a.call(ctx, append([]string{"--host", "unix://" + a.registration.Socket}, expected.Arguments...), " >/dev/null 2>&1\nrc=$?\nprintf 'drydock-exit:%s\\n' \"$rc\"\n")
	if err != nil || result.Status != "completed" {
		return false, -1, errors.New("rehearsal transport failed")
	}
	const prefix = "drydock-exit:"
	line := strings.TrimSpace(result.Output)
	if !strings.HasPrefix(line, prefix) {
		return false, -1, errors.New("missing rehearsal exit status")
	}
	rc, err := strconv.Atoi(strings.TrimPrefix(line, prefix))
	if err != nil || rc < 0 || rc > 255 {
		return false, -1, errors.New("invalid rehearsal exit status")
	}
	if rc == 124 || rc == 137 {
		return false, rc, context.DeadlineExceeded
	}
	return rc != 125 && rc != 126 && rc != 127, rc, nil
}
func sameArgs(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
func (a *agentBatchRuntime) RemoveAndVerify(ctx context.Context, id string) (bool, error) {
	if id != a.request.RunID || !safeRunnerRunID.MatchString(id) {
		return false, errors.New("cleanup run identity did not match")
	}
	host := []string{"--host", "unix://" + a.registration.Socket}
	ask := func(args ...string) (string, error) {
		raw, err := a.query(ctx, append(append([]string{}, host...), args...))
		return strings.TrimSpace(string(raw)), err
	}
	info, err := ask("info", "--format", "{{json .}}")
	if err != nil || rehearsal.ValidateDockerDaemon(a.registration, []byte(info)) != nil {
		return false, errors.New("could not verify the dedicated runner for cleanup")
	}
	name := "drydock-rehearse-" + id
	list := func() (string, error) { return ask("ps", "-aq", "--no-trunc", "--filter", "name=^/"+name+"$") }
	container, err := list()
	if err != nil {
		return false, err
	}
	if container == "" {
		return true, nil
	}
	if !safeDockerID.MatchString(container) {
		return false, errors.New("unexpected cleanup lookup result")
	}
	label, err := ask("inspect", "--format", `{{index .Config.Labels "dev.drydock.rehearsal"}}`, container)
	if err != nil || label != id {
		return false, errors.New("refusing to remove a container without this run's label")
	}
	if _, err = ask("rm", "-f", container); err != nil {
		return false, err
	}
	left, err := list()
	if err != nil || left != "" {
		return false, fmt.Errorf("rehearsal container removal was not verified")
	}
	return true, nil
}
