package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"drydock/internal/changegate"
)

//go:embed preflight/docker-install.sh
var dockerInstallScript string

//go:embed preflight/docker-versions.sh
var dockerVersionsScript string

var packageVersion = regexp.MustCompile("^[0-9][A-Za-z0-9.+:~_-]{0,100}$")
var ubuntuVersion = regexp.MustCompile("^[0-9]{2}\\.[0-9]{2}$")
var imageDigest = regexp.MustCompile("^sha256:[a-f0-9]{64}$")

var activePackageInstalls sync.Map

type dockerSpec struct{ Ubuntu, Engine, Compose string }
type dockerTerminalEvent struct {
	At   time.Time
	Text string
}
type dockerInstallation struct {
	ID, Target, Host, State, Detail, Digest, Recipe string
	Packages                                        []string
	Terminal                                        []dockerTerminalEvent
	spec                                            dockerSpec
	scope                                           changegate.Scope
	validated, dryRun                               changegate.Check
	created                                         time.Time
}
type dockerInstallDeps struct {
	resolve  func(string) ([]string, string, string, error)
	remote   func(context.Context, []string, string, ...string) (string, error)
	rehearse func(context.Context, dockerSpec) error
	install  func(context.Context, []string, func(string), ...string) (string, error)
}

func digestString(s string) string { h := sha256.Sum256([]byte(s)); return hex.EncodeToString(h[:]) }
func boundDockerTarget(target string) ([]string, string, string, error) {
	return boundPackageTarget(target, "", "")
}
func boundPackageTarget(target, scope, auth string) ([]string, string, string, error) {
	profile, ok, err := loadSSHProfile(target)
	if !ok || err != nil || ((scope != "" || auth != "") && !terminalProfileMatches(profile, target, scope, auth)) {
		return nil, "", "", fmt.Errorf("SSH target is not configured")
	}
	f, err := os.Open(profile.Trust)
	if err != nil {
		return nil, "", "", fmt.Errorf("unable to bind the trusted host")
	}
	defer f.Close()
	trusted, err := io.ReadAll(io.LimitReader(f, (1<<20)+1))
	if err != nil || len(trusted) == 0 || len(trusted) > 1<<20 {
		return nil, "", "", fmt.Errorf("unable to bind the trusted host")
	}
	args := profile.args()
	return args, profile.label(), digestString(strings.Join(args, "\x00") + "\x00" + string(trusted)), nil
}
func dockerSSH(ctx context.Context, args []string, script string, params ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "/usr/bin/ssh", append(append(append([]string{}, args...), "/bin/sh", "-s", "--"), params...)...)
	cmd.Stdin = strings.NewReader(script)
	b, err := cmd.Output()
	return strings.TrimSpace(string(b)), err
}

// Translate only fixed recipe markers. Never forward raw SSH or package-manager output.
var dockerRecipeMarkers = map[string]string{
	"drydock:checking":   "Remote shell started. Checking Ubuntu release and Docker readiness.",
	"drydock:simulating": "Remote APT is simulating the exact approved package versions.",
	"drydock:installing": "Remote APT is installing the approved Docker and Compose packages.",
	"drydock:service":    "Remote systemd is enabling and starting Docker.",
	"drydock:unchanged":  "Remote shell found Docker already ready; no packages changed.",
}

type dockerMarkerWriter struct {
	line     []byte
	overflow bool
	emit     func(string)
}

func (w *dockerMarkerWriter) Write(b []byte) (int, error) {
	for _, c := range b {
		if c == '\n' {
			if !w.overflow {
				if text, ok := dockerRecipeMarkers[string(bytes.TrimSuffix(w.line, []byte{'\r'}))]; ok {
					w.emit(text)
				}
			}
			w.line = w.line[:0]
			w.overflow = false
		} else if len(w.line) < 128 && !w.overflow {
			w.line = append(w.line, c)
		} else {
			w.overflow = true
		}
	}
	return len(b), nil
}
func dockerSSHInstall(ctx context.Context, args []string, emit func(string), params ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "/usr/bin/ssh", append(append(append([]string{}, args...), "/bin/sh", "-s", "--"), params...)...)
	cmd.Stdin = strings.NewReader(dockerInstallScript)
	cmd.Stderr = &dockerMarkerWriter{emit: emit}
	b, err := cmd.Output()
	return strings.TrimSpace(string(b)), err
}
func parseDockerSpec(out string) (dockerSpec, error) {
	a := strings.Fields(out)
	if len(a) != 3 || !ubuntuVersion.MatchString(a[0]) || !packageVersion.MatchString(a[1]) || !packageVersion.MatchString(a[2]) {
		return dockerSpec{}, fmt.Errorf("Ubuntu package versions were not determined")
	}
	return dockerSpec{a[0], a[1], a[2]}, nil
}
func (s dockerSpec) packages() []string {
	return []string{"docker.io=" + s.Engine, "docker-compose-v2=" + s.Compose}
}
func localDockerRehearsal(ctx context.Context, s dockerSpec) error {
	image := os.Getenv("DRYDOCK_DOCKER_REHEARSAL_IMAGE_ID")
	cli := os.Getenv("DRYDOCK_DOCKER_REHEARSAL_CLI")
	socket := os.Getenv("DRYDOCK_DOCKER_REHEARSAL_SOCKET")
	if !imageDigest.MatchString(image) || !filepath.IsAbs(cli) || !filepath.IsAbs(socket) {
		return fmt.Errorf("No pinned local Ubuntu rehearsal is configured. Install stays locked.")
	}
	info, err := os.Stat(socket)
	if err != nil || info.Mode()&os.ModeSocket == 0 {
		return fmt.Errorf("The configured local Docker socket is unavailable. Install stays locked.")
	}
	// A preloaded image must contain the matching release's exact APT indexes.
	// No pull, host mounts, credentials, network, or privileged execution.
	script := "set -eu; . /etc/os-release; [ \"$ID\" = ubuntu ]; [ \"$VERSION_ID\" = \"$1\" ]; [ \"$(uname -m)\" = x86_64 ]; apt-get -s --no-install-recommends --no-remove install \"docker.io=$2\" \"docker-compose-v2=$3\" >/dev/null"
	cmd := exec.CommandContext(ctx, cli, "--host", "unix://"+socket, "run", "--rm", "--pull=never", "--platform=linux/amd64", "--network=none", "--read-only", "--cap-drop=ALL", "--security-opt=no-new-privileges", "--pids-limit=64", "--memory=256m", "--user=65534:65534", "--entrypoint=/bin/sh", image, "-c", script, "drydock", s.Ubuntu, s.Engine, s.Compose)
	// A minimal environment prevents picking up the user's Docker context or auth.
	cmd.Env = []string{"PATH=/usr/bin:/bin"}
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("Local Ubuntu package rehearsal did not pass. Install stays locked.")
	}
	return nil
}

func dockerLocalOrigin(r *http.Request) bool {
	if !workspaceLoopback(r.Host) {
		return false
	}
	return r.Header.Get("Origin") == "http://"+r.Host
}
func registerDockerInstall(mux *http.ServeMux, d dockerInstallDeps) {
	var mu sync.Mutex
	plans := map[string]*dockerInstallation{}
	send := func(w http.ResponseWriter, p *dockerInstallation) { conversationJSON(w, p) }
	mux.HandleFunc("POST /api/docker/plan", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Target string }
		if !dockerLocalOrigin(r) {
			http.Error(w, "Open the local Drydock workspace to plan an install.", 403)
			return
		}
		if !decodeLocalJSON(w, r, &in) {
			return
		}
		if !isSSHTarget(in.Target) {
			http.Error(w, "Only a configured Ubuntu SSH target is supported.", 400)
			return
		}
		p := &dockerInstallation{Target: in.Target, State: "blocked"}
		args, host, binding, err := d.resolve(in.Target)
		if err != nil {
			p.Detail = "No verified SSH target is configured."
			send(w, p)
			return
		}
		p.Host = host
		ctx, cancel := context.WithTimeout(r.Context(), 18*time.Second)
		defer cancel()
		pre, err := d.remote(ctx, args, dockerPackageProbe)
		if err != nil {
			p.Detail = "Could not complete the target preflight."
			send(w, p)
			return
		}
		state, _, err := parseDockerPreflight(pre)
		if err != nil {
			p.Detail = "No trustworthy preflight result."
			send(w, p)
			return
		}
		if state == "installed" {
			p.State = "unchanged"
			p.Detail = "Docker and Compose are already installed and the daemon responded. Nothing to install."
			send(w, p)
			return
		}
		if state != "simulated" {
			p.Detail = "Target is unsupported or Ubuntu could not simulate the package install."
			send(w, p)
			return
		}
		raw, err := d.remote(ctx, args, dockerVersionsScript)
		if err != nil {
			p.Detail = "Could not resolve exact Ubuntu package versions."
			send(w, p)
			return
		}
		spec, err := parseDockerSpec(raw)
		if err != nil {
			p.Detail = err.Error()
			send(w, p)
			return
		}
		p.spec = spec
		p.Packages = spec.packages()
		p.Recipe = dockerInstallScript
		p.Digest = digestString(p.Recipe + "\x00" + strings.Join([]string{spec.Ubuntu, spec.Engine, spec.Compose}, "\x00"))
		p.scope = changegate.Scope{Revision: digestString(p.Recipe), PlanDigest: p.Digest, TargetID: "ssh:" + binding, Operation: "host.configure"}
		p.created = time.Now().UTC()
		p.validated = changegate.Check{Kind: "validate", Scope: p.scope, Passed: true, LocalOnly: true, RecordedAt: p.created}
		if err := d.rehearse(ctx, spec); err != nil {
			p.Detail = err.Error()
			send(w, p)
			return
		}
		p.dryRun = changegate.Check{Kind: "dry_run", Scope: p.scope, Passed: true, LocalOnly: true, RecordedAt: time.Now().UTC()}
		id := make([]byte, 16)
		if _, err = rand.Read(id); err != nil {
			http.Error(w, "Could not seal install plan.", 500)
			return
		}
		p.ID = hex.EncodeToString(id)
		p.State = "awaiting-approval"
		p.Detail = "Local Ubuntu package rehearsal passed. Review exact versions and approve the named server."
		mu.Lock()
		for key, plan := range plans {
			if plan.State != "installing" && time.Since(plan.created) > time.Hour {
				delete(plans, key)
			}
		}
		if len(plans) >= 32 {
			mu.Unlock()
			http.Error(w, "Too many install plans; try later.", 429)
			return
		}
		plans[p.ID] = p
		snapshot := *p
		mu.Unlock()
		send(w, &snapshot)
	})
	mux.HandleFunc("POST /api/docker/approve", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ ID, Digest, Host string }
		if !dockerLocalOrigin(r) {
			http.Error(w, "Open the local Drydock workspace to approve.", 403)
			return
		}
		if !decodeLocalJSON(w, r, &in) {
			return
		}
		mu.Lock()
		p := plans[in.ID]
		if p == nil || p.State != "awaiting-approval" || p.Digest != in.Digest || p.Host != in.Host || time.Since(p.dryRun.RecordedAt) > 10*time.Minute {
			mu.Unlock()
			http.Error(w, "Plan expired, changed, or was already used. Prepare it again.", 409)
			return
		}
		for _, other := range plans {
			if other.Host == p.Host && other.State == "installing" {
				mu.Unlock()
				http.Error(w, "An install is already active for this server.", 409)
				return
			}
		}
		args, host, binding, err := d.resolve(p.Target)
		if err != nil || host != p.Host || "ssh:"+binding != p.scope.TargetID {
			mu.Unlock()
			http.Error(w, "SSH profile changed. Prepare a new plan.", 409)
			return
		}
		now := time.Now().UTC()
		approval := changegate.Approval{Scope: p.scope, ApprovedAt: now, ExpiresAt: now.Add(10 * time.Minute)}
		if changegate.Eligible(now, p.scope, p.validated, p.dryRun, approval) != nil {
			mu.Unlock()
			http.Error(w, "Local rehearsal and approval must match this plan.", 409)
			return
		}
		if _, busy := activePackageInstalls.LoadOrStore(host, true); busy {
			mu.Unlock()
			http.Error(w, "Another package install is active on this target.", 409)
			return
		}
		p.State = "installing"
		p.Detail = "Approved. Installing only the reviewed Docker packages, then checking the daemon."
		p.Terminal = append(p.Terminal, dockerTerminalEvent{now, "Approval accepted. Connecting to the reviewed SSH target."})
		snapshot := *p
		mu.Unlock()
		go func() {
			defer activePackageInstalls.Delete(host)
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
			emit := func(text string) {
				mu.Lock()
				defer mu.Unlock()
				if len(p.Terminal) < 16 {
					next := append([]dockerTerminalEvent(nil), p.Terminal...)
					p.Terminal = append(next, dockerTerminalEvent{time.Now().UTC(), text})
				}
			}
			var output string
			var installErr error
			if d.install != nil {
				output, installErr = d.install(ctx, args, emit, p.spec.Ubuntu, p.spec.Engine, p.spec.Compose)
			} else {
				output, installErr = d.remote(ctx, args, dockerInstallScript, p.spec.Ubuntu, p.spec.Engine, p.spec.Compose)
			}
			cancel()
			emit("Running an independent Docker daemon and Compose check.")
			verifyCtx, finish := context.WithTimeout(context.Background(), 12*time.Second)
			after, verifyErr := d.remote(verifyCtx, args, dockerPackageProbe)
			finish()
			mu.Lock()
			defer mu.Unlock()
			if installErr == nil && verifyErr == nil && after == "installed" && (output == "applied" || output == "unchanged") {
				p.State = "verified"
				p.Detail = "Independent check passed: Docker daemon and Compose are responding."
				if output == "unchanged" {
					p.State = "unchanged"
					p.Detail = "Docker was already ready at execution time. No changes were made."
				}
			} else {
				p.State = "unverified"
				p.Detail = "The install did not return a verified result. Check server status before retrying; partial changes are possible."
			}
			p.Terminal = append(append([]dockerTerminalEvent(nil), p.Terminal...), dockerTerminalEvent{time.Now().UTC(), p.Detail})
		}()
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusAccepted)
		send(w, &snapshot)
	})
	mux.HandleFunc("GET /api/docker/install-status", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Drydock-Conversation") != "1" || !workspaceLoopback(r.Host) {
			http.Error(w, "Local workspace request required.", 403)
			return
		}
		mu.Lock()
		p := plans[r.URL.Query().Get("id")]
		if p == nil {
			mu.Unlock()
			http.NotFound(w, r)
			return
		}
		snapshot := *p
		mu.Unlock()
		send(w, &snapshot)
	})
}
