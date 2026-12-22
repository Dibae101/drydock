package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"time"

	"drydock/internal/servicerelease"
)

type settings struct {
	Intent                                                                           servicerelease.PrivateIntent
	StateDir, RuntimeDir, CandidateDir, PreviousDir, PreviousSocket, PreviousAttempt string
}

var controllerDir = regexp.MustCompile("^/run/user/[1-9][0-9]*/drydock-private-control$")

func readSettings(path string) (settings, error) {
	var cfg settings
	st, err := os.Lstat(path)
	if err != nil || !st.Mode().IsRegular() || st.Mode().Perm()&0022 != 0 || st.Size() > 4096 {
		return cfg, errors.New("invalid operator configuration")
	}
	f, err := os.Open(path)
	if err != nil {
		return cfg, err
	}
	defer f.Close()
	d := json.NewDecoder(io.LimitReader(f, 4097))
	d.DisallowUnknownFields()
	if d.Decode(&cfg) != nil || d.Decode(new(any)) != io.EOF || !servicerelease.ValidPrivateIntent(cfg.Intent) || !controllerDir.MatchString(cfg.RuntimeDir) {
		return settings{}, errors.New("invalid private controller configuration")
	}
	for _, dir := range []string{cfg.StateDir, cfg.RuntimeDir, cfg.PreviousDir} {
		info, err := os.Lstat(dir)
		if !filepath.IsAbs(dir) || err != nil || !info.IsDir() || info.Mode().Perm()&0077 != 0 {
			return settings{}, errors.New("controller requires private directories")
		}
	}
	if cfg.CandidateDir != filepath.Join(filepath.Dir(cfg.RuntimeDir), "drydock-sv-"+cfg.Intent.Plan.Attempt) {
		return settings{}, errors.New("candidate socket directory does not match the reviewed attempt")
	}
	return cfg, nil
}

func listenPrivate(dir, name string) (*net.UnixListener, error) {
	path := filepath.Join(dir, name)
	l, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		return nil, err
	}
	if err := os.Chmod(path, 0600); err != nil {
		_ = l.Close()
		return nil, err
	}
	return l, nil
}

func run(path string) error {
	cfg, err := readSettings(path)
	if err != nil {
		return err
	}
	p := cfg.Intent.Plan
	previous, err := servicerelease.NewUnixUpstream(cfg.PreviousDir, cfg.PreviousSocket)
	if err != nil {
		return err
	}
	slots := []servicerelease.Registration{{Digest: p.Previous, Attempt: cfg.PreviousAttempt, Handler: previous}}
	// A restarted controller can reattach a still-running candidate only at the fixed socket.
	if candidate, err := servicerelease.NewUnixUpstream(cfg.CandidateDir, "candidate-"+p.Attempt+".sock"); err == nil {
		slots = append(slots, servicerelease.Registration{Digest: p.Candidate, Attempt: p.Attempt, Handler: candidate})
	}
	router, err := servicerelease.OpenDurableRouter(filepath.Join(cfg.StateDir, "route.json"), p.Previous, slots)
	if err != nil {
		return err
	}
	defer router.Close()
	data, err := listenPrivate(cfg.RuntimeDir, "route.sock")
	if err != nil {
		return err
	}
	defer data.Close()
	control, err := listenPrivate(cfg.RuntimeDir, "control.sock")
	if err != nil {
		return err
	}
	defer control.Close()
	routed, err := servicerelease.NewUnixUpstream(cfg.RuntimeDir, "route.sock")
	if err != nil {
		return err
	}
	dataServer := &http.Server{Handler: router, ReadHeaderTimeout: 3 * time.Second, IdleTimeout: 10 * time.Second}
	controlServer := &http.Server{Handler: servicerelease.PrivateControl(cfg.Intent, router.Current, func(ctx context.Context, in servicerelease.PrivateIntent) (servicerelease.Result, error) {
		svc, err := servicerelease.NewSystemdSupervisor(in.Plan, cfg.CandidateDir, func(ctx context.Context, argv []string) (string, error) {
			cmd := exec.CommandContext(ctx, "/usr/bin/systemctl", argv...)
			cmd.Env = []string{"PATH=/usr/bin:/bin", "LC_ALL=C", "XDG_RUNTIME_DIR=" + filepath.Dir(cfg.RuntimeDir), "DBUS_SESSION_BUS_ADDRESS=unix:path=" + filepath.Join(filepath.Dir(cfg.RuntimeDir), "bus")}
			b, err := cmd.Output()
			if err != nil {
				return "", errors.New("dedicated user service manager request failed")
			}
			return strings.TrimSpace(string(b)), nil
		})
		if err != nil {
			return servicerelease.Result{}, err
		}
		runtime, err := servicerelease.NewManagedRuntime(router, in.Plan, in.Reviewed, svc, routed.ProbeRouted)
		if err != nil {
			return servicerelease.Result{}, err
		}
		return servicerelease.Apply(ctx, runtime, in.Plan)
	}), ReadHeaderTimeout: 3 * time.Second, IdleTimeout: 10 * time.Second}
	reports := make(chan error, 2)
	go func() { reports <- dataServer.Serve(data) }()
	go func() { reports <- controlServer.Serve(control) }()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	select {
	case <-ctx.Done():
		shutdown, cancel := context.WithTimeout(context.Background(), 25*time.Second)
		defer cancel()
		return errors.Join(controlServer.Shutdown(shutdown), dataServer.Shutdown(shutdown))
	case err := <-reports:
		_ = controlServer.Close()
		_ = dataServer.Close()
		return err
	}
}
func main() {
	if len(os.Args) != 3 || os.Args[1] != "--config" || !filepath.IsAbs(os.Args[2]) {
		fmt.Fprintln(os.Stderr, "usage: drydock-private-controller --config /absolute/operator-settings.json")
		os.Exit(2)
	}
	if err := run(os.Args[2]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
