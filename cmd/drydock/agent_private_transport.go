package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"regexp"
	"strconv"
	"strings"

	"drydock/internal/servicerelease"
)

const privateTransportFile = ".drydock/agent-private-release.json"

var privateControlSocket = regexp.MustCompile("^/run/user/[1-9][0-9]*/drydock-private-control/control[.]sock$")

type privateTransportBinding struct {
	releaseBinding
	Profile, Socket string
	Intent          servicerelease.PrivateIntent
}

func readPrivateTransport(in agentBatchRequest) (privateTransportBinding, error) {
	var b privateTransportBinding
	disk, err := os.Lstat(privateTransportFile)
	if err != nil || !disk.Mode().IsRegular() || disk.Mode().Perm()&0077 != 0 || disk.Size() > 4096 {
		return b, errors.New("no valid private release controller registration")
	}
	f, err := os.Open(privateTransportFile)
	if err != nil {
		return b, err
	}
	defer f.Close()
	d := json.NewDecoder(io.LimitReader(f, 4097))
	d.DisallowUnknownFields()
	if d.Decode(&b) != nil || d.Decode(new(any)) != io.EOF || !privateControlSocket.MatchString(b.Socket) ||
		!servicerelease.ValidPrivateIntent(b.Intent) || b.Intent.Repo != in.Repo || b.Intent.Revision != in.Revision || b.Profile != in.Profile {
		return privateTransportBinding{}, errors.New("private release registration does not match")
	}
	p, ok, err := loadSSHProfile(in.Target)
	if err != nil || !ok || !terminalProfileMatches(p, in.Target, in.Profile, in.Auth) || p.User != b.User || p.Host != b.Host || p.Port != b.Port {
		return privateTransportBinding{}, errors.New("private release SSH profile changed")
	}
	return b, nil
}
func privateTransportCall(ctx context.Context, execute agentRunnerExecute, in agentBatchRequest, b privateTransportBinding, apply bool) ([]byte, error) {
	if !privateControlSocket.MatchString(b.Socket) || !servicerelease.ValidPrivateIntent(b.Intent) || b.Profile != in.Profile {
		return nil, errors.New("unverified private release transport")
	}
	script := "exec /usr/bin/sudo -n -H -u drydock-rehearse /usr/bin/env -i PATH=/usr/bin:/bin /usr/bin/curl --disable --silent --show-error --fail --noproxy '*' --max-time "
	if apply {
		script += "108"
	} else {
		script += "7"
	}
	script += " --unix-socket " + runnerShellArg(b.Socket)
	if apply {
		raw, err := json.Marshal(b.Intent)
		if err != nil {
			return nil, err
		}
		script += " --request POST --header 'Content-Type: application/json' --data-binary " + runnerShellArg(string(raw)) + " http://localhost/apply"
	} else {
		script += " http://localhost/status"
	}
	out, err := execute(ctx, in.Target, script, in.Profile, in.Auth)
	if err != nil || out.Status != "completed" || len(out.Output) > 4096 {
		return nil, errors.New("private release controller did not return a verified response")
	}
	return []byte(out.Output), nil
}
func privatePlan(b privateTransportBinding) serviceReleasePlan {
	p := b.Intent.Plan
	destination := b.User + "@" + b.Host
	if b.Port != 22 {
		destination += ":" + strconv.Itoa(b.Port)
	}
	raw, _ := json.Marshal(b)
	return serviceReleasePlan{Binding: digestString(string(raw)), Service: p.Service, Previous: p.Previous, Candidate: p.Candidate, Image: b.Intent.Image, Destination: destination, Generation: b.Intent.Reviewed.Generation}
}
func resolvePrivateService(ctx context.Context, in agentBatchRequest) (serviceReleasePlan, error) {
	b, err := readPrivateTransport(in)
	if err != nil {
		return serviceReleasePlan{}, err
	}
	raw, err := privateTransportCall(ctx, executeBoundTargetCommand, in, b, false)
	var exact servicerelease.PrivateIntent
	if err != nil || json.Unmarshal(raw, &exact) != nil || exact != b.Intent {
		return serviceReleasePlan{}, errors.New("live control identity or route generation did not match")
	}
	return privatePlan(b), nil
}
func applyPrivateService(ctx context.Context, in agentBatchRequest, approved serviceReleasePlan) (servicerelease.Result, error) {
	b, err := readPrivateTransport(in)
	if err != nil || privatePlan(b) != approved {
		return servicerelease.Result{}, errors.New("approved private service registration changed")
	}
	raw, err := privateTransportCall(ctx, executeBoundTargetCommand, in, b, true)
	var result servicerelease.Result
	if err != nil || json.Unmarshal(raw, &result) != nil || result.Previous != approved.Previous || result.Candidate != approved.Candidate || strings.TrimSpace(result.State) == "" {
		return servicerelease.Result{}, errors.New("could not verify private release response")
	}
	if result.State != "verified" {
		return result, errors.New("private release did not verify")
	}
	return result, nil
}
