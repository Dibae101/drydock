package servicerelease

import (
	"context"
	"errors"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

var unitInvocation = regexp.MustCompile("^[a-f0-9]{32}$")

const fixedUnitDir = "/etc/systemd/user"

// UnitManager executes fixed argv under the dedicated service user's systemd
// manager. The transport must not use a shell, inherit untrusted DBus settings,
// or run commands as root. Units are installed by a trusted operator, not Chat.
type UnitManager func(context.Context, []string) (string, error)
type SystemdSupervisor struct {
	mu              sync.Mutex
	plan            Plan
	directory, unit string
	manager         UnitManager
	attempted       bool
	invocation      string
}

func NewSystemdSupervisor(plan Plan, socketDir string, manager UnitManager) (*SystemdSupervisor, error) {
	if !serviceID.MatchString(plan.Service) || !attemptID.MatchString(plan.Attempt) ||
		!digest.MatchString(plan.Previous) || !digest.MatchString(plan.Candidate) || plan.Previous == plan.Candidate ||
		!filepath.IsAbs(socketDir) || manager == nil {
		return nil, ErrInvalid
	}
	return &SystemdSupervisor{plan: plan, directory: socketDir, unit: "drydock-try-" + plan.Attempt + ".service", manager: manager}, nil
}

type systemdState struct{ load, active, invocation, pid, fragment, reload string }

func (s *SystemdSupervisor) read(ctx context.Context) (systemdState, error) {
	var out systemdState
	result, err := s.manager(ctx, []string{"--user", "show", "--no-pager", "--property=LoadState,ActiveState,InvocationID,MainPID,FragmentPath,NeedDaemonReload", "--", s.unit})
	if err != nil {
		return out, err
	}
	if len(result) > 2048 {
		return out, errors.New("unit inspection response too large")
	}
	vals := map[string]string{}
	for _, line := range strings.Split(strings.TrimSpace(result), "\n") {
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			return out, errors.New("invalid unit state")
		}
		if _, present := vals[k]; present {
			return out, errors.New("duplicate unit state property")
		}
		vals[k] = v
	}
	out = systemdState{vals["LoadState"], vals["ActiveState"], vals["InvocationID"], vals["MainPID"], vals["FragmentPath"], vals["NeedDaemonReload"]}
	if out.load != "loaded" || out.fragment != filepath.Join(fixedUnitDir, s.unit) || out.reload != "no" {
		return out, errors.New("unit is not the registered operator-installed service")
	}
	return out, nil
}
func (s *SystemdSupervisor) Start(ctx context.Context, p Plan) (*UnixUpstream, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if p != s.plan || s.attempted {
		return nil, ErrInvalid
	}
	state, err := s.read(ctx)
	if err != nil {
		return nil, err
	}
	if state.active != "inactive" || state.pid != "0" || state.invocation != "" {
		return nil, errors.New("reserved release unit is already active or was used")
	}
	s.attempted = true
	if _, err = s.manager(ctx, []string{"--user", "start", "--", s.unit}); err != nil {
		return nil, errors.Join(errors.New("supervisor start result is uncertain"), err)
	}
	state, err = s.read(ctx)
	if err != nil {
		return nil, err
	}
	if !unitInvocation.MatchString(state.invocation) {
		return nil, errors.New("could not identify the started release invocation")
	}
	s.invocation = state.invocation
	if state.active != "active" || state.pid == "0" || state.pid == "" {
		return nil, errors.New("candidate service did not start")
	}
	// The private application may need time to initialize before opening its socket.
	ready, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	for {
		upstream, err := NewUnixUpstream(s.directory, "candidate-"+p.Attempt+".sock")
		if err == nil {
			current, err := s.read(ready)
			if err != nil || current.invocation != s.invocation || current.active != "active" {
				return nil, errors.New("candidate changed while becoming ready")
			}
			return upstream, nil
		}
		select {
		case <-ready.Done():
			return nil, errors.Join(errors.New("candidate did not open its private socket"), ready.Err())
		case <-time.After(80 * time.Millisecond):
		}
	}
}
func (s *SystemdSupervisor) Stop(ctx context.Context, p Plan) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if p != s.plan {
		return ErrInvalid
	}
	if !s.attempted {
		return nil
	}
	state, err := s.read(ctx)
	if err != nil {
		return err
	}
	if state.active == "inactive" && state.pid == "0" && (state.invocation == "" || state.invocation == s.invocation) {
		return nil
	}
	if s.invocation == "" || state.invocation != s.invocation {
		return errors.New("refusing to stop an unverified or changed unit invocation")
	}
	if _, err = s.manager(ctx, []string{"--user", "stop", "--", s.unit}); err != nil {
		return err
	}
	state, err = s.read(ctx)
	if err != nil {
		return err
	}
	if state.active != "inactive" || state.pid != "0" || (state.invocation != "" && state.invocation != s.invocation) {
		return errors.New("could not verify the candidate unit has stopped")
	}
	return nil
}

var _ CandidateSupervisor = (*SystemdSupervisor)(nil)
