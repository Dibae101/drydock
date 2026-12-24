package rehearsal

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"slices"
)

var runnerSocket = regexp.MustCompile("^/run/user/[1-9][0-9]*/drydock-rehearsal/docker[.]sock$")
var runnerDaemonID = regexp.MustCompile("^[A-Za-z0-9][A-Za-z0-9:-]{7,95}$")

const dedicatedRunnerLabel = "dev.drydock.role=rehearsal"

// DockerRegistration is trusted operator configuration, never data accepted
// from a deployment plan. The isolated daemon must have its own pinned ID.
type DockerRegistration struct {
	Socket, DaemonID     string
	CLI, AppArmorProfile string
}

// DockerQuery runs the fixed Docker argv without a shell, returns bounded
// output and must not inherit a conflicting Docker context or arbitrary flags.
type DockerQuery func(context.Context, []string) ([]byte, error)

func ValidDockerRegistration(reg DockerRegistration) bool {
	return runnerSocket.MatchString(reg.Socket) && runnerDaemonID.MatchString(reg.DaemonID) &&
		(reg.CLI == "" || reg.CLI == "/usr/bin/docker" || reg.CLI == "/opt/drydock-rehearsal/bin/docker") && validAppArmorProfile(reg.AppArmorProfile)
}

// DockerCLI returns the fixed executable location selected by the operator.
func (reg DockerRegistration) DockerCLI() string {
	if reg.CLI == "" {
		return "/usr/bin/docker"
	}
	return reg.CLI
}

// ValidateDockerDaemon accepts only the registered, limited rootless daemon.
func ValidateDockerDaemon(reg DockerRegistration, raw []byte) error {
	if !ValidDockerRegistration(reg) || len(raw) > 64<<10 {
		return errors.New("invalid rehearsal daemon identity")
	}
	var info struct {
		ID                                  string
		SecurityOptions, Labels             []string
		MemoryLimit, CPUCfsQuota, PidsLimit bool
	}
	if json.Unmarshal(raw, &info) != nil || info.ID != reg.DaemonID ||
		!slices.Contains(info.SecurityOptions, "name=rootless") || !slices.Contains(info.Labels, dedicatedRunnerLabel) {
		return errors.New("the runtime is not the registered dedicated rootless daemon")
	}
	if !info.MemoryLimit || !info.CPUCfsQuota || !info.PidsLimit {
		return errors.New("the rehearsal daemon does not enforce required CPU, memory and process limits")
	}
	return nil
}

func ProbeDocker(ctx context.Context, reg DockerRegistration, query DockerQuery, req Request) (RuntimeEvidence, error) {
	if !ValidDockerRegistration(reg) || query == nil {
		return RuntimeEvidence{}, errors.New("register a dedicated rehearsal daemon first")
	}
	if !imageID.MatchString(req.Image) {
		return RuntimeEvidence{}, errors.New("select an immutable local image")
	}
	ask := func(args ...string) ([]byte, error) {
		raw, err := query(ctx, append([]string{"--host", "unix://" + reg.Socket}, args...))
		if err != nil {
			return nil, err
		}
		if len(raw) > 64<<10 {
			return nil, errors.New("runtime inspection exceeded the response limit")
		}
		return raw, nil
	}
	raw, err := ask("info", "--format", "{{json .}}")
	if err != nil {
		return RuntimeEvidence{}, err
	}
	if err := ValidateDockerDaemon(reg, raw); err != nil {
		return RuntimeEvidence{}, err
	}
	raw, err = ask("image", "inspect", "--format", "{{json .}}", req.Image)
	if err != nil {
		return RuntimeEvidence{}, err
	}
	var image struct {
		ID     string
		Config *struct{ Volumes map[string]json.RawMessage }
	}
	if json.Unmarshal(raw, &image) != nil || image.ID != req.Image || image.Config == nil || len(image.Config.Volumes) > 0 {
		return RuntimeEvidence{}, errors.New("local image inspection did not match the safe rehearsal image")
	}
	return RuntimeEvidence{Rootless: true, Dedicated: true, ImageID: image.ID, AppArmorProfile: reg.AppArmorProfile}, nil
}
