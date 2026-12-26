package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"
)

type targetCheck struct {
	Target         string          `json:"target"`
	CheckedAt      time.Time       `json:"checkedAt"`
	Reachable      bool            `json:"reachable"`
	Ready          bool            `json:"ready"`
	OS             string          `json:"os,omitempty"`
	Architecture   string          `json:"architecture,omitempty"`
	CPU            int             `json:"cpu,omitempty"`
	RAMGiB         float64         `json:"ramGiB,omitempty"`
	DiskGiB        float64         `json:"diskGiB,omitempty"`
	Tools          map[string]bool `json:"tools,omitempty"`
	DockerVersion  string          `json:"dockerVersion,omitempty"`
	ComposeVersion string          `json:"composeVersion,omitempty"`
	DockerService  string          `json:"dockerService,omitempty"`
	SSHScope       string          `json:"sshScope,omitempty"`
	SSHAuth        string          `json:"sshAuth,omitempty"`
	Gaps           []string        `json:"gaps"`
	// Set only for a cloud account.
	AWSProfile string `json:"awsProfile,omitempty"`
	Region     string `json:"region,omitempty"`
	Account    string `json:"account,omitempty"`
	Role       string `json:"role,omitempty"`
}

var toolVersion = regexp.MustCompile(`^v?[0-9]+\.[0-9]+\.[0-9]+[A-Za-z0-9.+~_-]{0,48}$`)

var sshHost = regexp.MustCompile("^[A-Za-z0-9][A-Za-z0-9.-]{0,252}$")
var sshUser = regexp.MustCompile("^[A-Za-z_][A-Za-z0-9_.-]{0,63}$")

func validSSHHost(host, user string) bool {
	return sshHost.MatchString(host) && sshUser.MatchString(user)
}

const linuxProbe = `set -e
uname -s
uname -m
getconf _NPROCESSORS_ONLN
awk '$1=="MemTotal:" {print $2*1024}' /proc/meminfo
df -Pk . | awk 'END {printf "%.0f\n",$4*1024}'
for t in docker python3 java jenkins node go Rscript cc c++ make cmake cargo dotnet ruby php; do if command -v "$t" >/dev/null; then echo "$t"; fi; done
if command -v docker >/dev/null; then
  docker --version 2>/dev/null | awk '{gsub(/,/, "", $3); if ($3 != "") print "docker_version=" $3}'
  docker compose version 2>/dev/null | awk '{if ($4 != "") print "compose_version=" $4}'
  if systemctl is-active --quiet docker; then echo docker_service=active; else echo docker_service=not-active; fi
fi`

func assessCaps(s *targetCheck) {
	if s.CPU < 2 {
		s.Gaps = append(s.Gaps, "This rehearsal needs at least 2 CPU cores.")
	}
	if s.RAMGiB < 4 {
		s.Gaps = append(s.Gaps, "This rehearsal needs at least 4 GiB of RAM.")
	}
	if s.DiskGiB < 20 {
		s.Gaps = append(s.Gaps, "This rehearsal needs at least 20 GiB of free workspace disk.")
	}
	s.Ready = s.Reachable && len(s.Gaps) == 0
}
func parseLinux(s *targetCheck, output string) error {
	fields := strings.Fields(output)
	if len(fields) < 5 || fields[0] != "Linux" {
		return fmt.Errorf("invalid readiness result")
	}
	cpu, e1 := strconv.Atoi(fields[2])
	ram, e2 := strconv.ParseFloat(fields[3], 64)
	disk, e3 := strconv.ParseFloat(fields[4], 64)
	if e1 != nil || e2 != nil || e3 != nil || !(cpu > 0 && cpu < 10000 && ram > 0 && ram < 1e16 && disk >= 0 && disk < 1e17) {
		return fmt.Errorf("invalid capacity result")
	}
	s.OS, s.Architecture, s.CPU, s.RAMGiB, s.DiskGiB = fields[0], fields[1], cpu, ram/(1<<30), disk/(1<<30)
	s.Tools = map[string]bool{}
	for _, v := range fields[5:] {
		name, value, ok := strings.Cut(v, "=")
		if ok && toolVersion.MatchString(value) {
			switch name {
			case "docker_version":
				s.DockerVersion = value
			case "compose_version":
				s.ComposeVersion = value
			}
		}
		if name == "docker_service" && (value == "active" || value == "not-active") {
			s.DockerService = value
		}
		switch v {
		case "docker", "python3", "java", "jenkins", "node", "go", "Rscript", "cc", "c++", "make", "cmake", "cargo", "dotnet", "ruby", "php":
			s.Tools[v] = true
		}
	}
	s.Reachable = true
	return nil
}
func localCheck(ctx context.Context, s *targetCheck) error {
	if runtime.GOOS == "windows" {
		return windowsLocalTarget(ctx, s)
	}
	if runtime.GOOS == "linux" {
		b, err := exec.CommandContext(ctx, "/bin/sh", "-c", linuxProbe).Output()
		if err != nil {
			return err
		}
		return parseLinux(s, string(b))
	}
	if runtime.GOOS != "darwin" {
		return fmt.Errorf("platform not supported")
	}
	b, err := exec.CommandContext(ctx, "/usr/sbin/sysctl", "-n", "hw.memsize").Output()
	if err != nil {
		return err
	}
	ram, err := strconv.ParseUint(strings.TrimSpace(string(b)), 10, 64)
	if err != nil {
		return err
	}
	b, err = exec.CommandContext(ctx, "/bin/df", "-Pk", ".").Output()
	if err != nil {
		return err
	}
	lines := strings.Split(strings.TrimSpace(string(b)), "\n")
	values := strings.Fields(lines[len(lines)-1])
	if len(values) < 5 {
		return fmt.Errorf("invalid local disk result")
	}
	disk, err := strconv.ParseUint(values[3], 10, 64)
	if err != nil {
		return err
	}
	s.OS, s.Architecture, s.CPU, s.RAMGiB, s.DiskGiB = "macOS", runtime.GOARCH, runtime.NumCPU(), float64(ram)/(1<<30), float64(disk)/(1<<20)
	s.Tools = map[string]bool{}
	for _, v := range []string{"docker", "python3", "java", "jenkins", "node", "go", "Rscript", "cc", "c++", "make", "cmake", "cargo", "dotnet", "ruby", "php"} {
		_, err := exec.LookPath(v)
		s.Tools[v] = err == nil
	}
	if s.Tools["docker"] {
		if b, err := exec.CommandContext(ctx, "docker", "--version").Output(); err == nil {
			f := strings.Fields(string(b))
			if len(f) > 2 {
				v := strings.TrimSuffix(f[2], ",")
				if toolVersion.MatchString(v) {
					s.DockerVersion = v
				}
			}
		}
		if b, err := exec.CommandContext(ctx, "docker", "compose", "version").Output(); err == nil {
			f := strings.Fields(string(b))
			if len(f) > 3 && toolVersion.MatchString(f[3]) {
				s.ComposeVersion = f[3]
			}
		}
		// Do not use the user's current Docker context: it could be remote.
	}
	s.Reachable = true
	return nil
}
func sshProfileArgs(target string) ([]string, bool, error) {
	profile, configured, err := loadSSHProfile(target)
	if !configured || err != nil {
		return nil, configured, err
	}
	return profile.args(), true, nil
}
func sshCheck(ctx context.Context, s *targetCheck, scope, auth string) (bool, error) {
	profile, configured, err := boundSSHProfile(s.Target, scope, auth)
	if err != nil {
		return configured, errors.New("Drydock could not read the saved SSH profile. Open SSH setup and verify the intended connection settings.")
	}
	if !configured {
		return false, nil
	}
	if scope != "" && (profile.scope(s.Target) != scope || profile.Agent != (auth == "agent")) {
		return true, errDifferentSSHProfile
	}
	if profile.Agent && os.Getenv("SSH_AUTH_SOCK") == "" {
		return true, errors.New("Drydock cannot see your SSH agent. Use a local key file or start Drydock from the Terminal session with the loaded key.")
	}
	cmd := exec.CommandContext(ctx, "/usr/bin/ssh", append(profile.args(), linuxProbe)...)
	cmd.Env = append(os.Environ(), "LC_ALL=C")
	b, err := cmd.Output()
	if err != nil {
		return true, errors.New(sshReadinessHint(err, ctx.Err()))
	}
	if err := parseLinux(s, string(b)); err != nil {
		return true, errors.New("SSH responded, but Drydock could not read the Linux readiness report. Check that this is a Linux server and its non-interactive shell does not print extra output.")
	}
	s.SSHScope, s.SSHAuth = profile.scope(s.Target), "key"
	if profile.Agent {
		s.SSHAuth = "agent"
	}
	return true, nil
}

// Classify OpenSSH errors without sending raw command output to the browser.
func sshReadinessHint(err, contextErr error) string {
	if errors.Is(contextErr, context.DeadlineExceeded) {
		return "The SSH check timed out. Confirm the server is running and its SSH port is reachable from this computer."
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		stderr := strings.ToLower(string(exit.Stderr))
		switch {
		case strings.Contains(stderr, "remote host identification has changed"):
			return "The server presented a different host key. Stop and confirm its fingerprint with your administrator before trusting it."
		case strings.Contains(stderr, "host key verification failed"), strings.Contains(stderr, "no host key is known"):
			return "Drydock could not verify the host fingerprint. Compare it with a trusted source and complete the Terminal fingerprint step."
		case strings.Contains(stderr, "permission denied (publickey"), strings.Contains(stderr, "too many authentication failures"), strings.Contains(stderr, "agent refused operation"):
			return "SSH sign-in was rejected. Check the SSH username and select the matching local private key, or load it into the SSH agent. This is separate from the host fingerprint."
		case strings.Contains(stderr, "timed out"), strings.Contains(stderr, "no route to host"), strings.Contains(stderr, "network is unreachable"):
			return "This computer could not reach the saved SSH port. Check that the server is running and its firewall or security group allows SSH from here."
		case strings.Contains(stderr, "connection refused"):
			return "The saved SSH port refused the connection. Confirm the port and that the SSH service is running."
		case strings.Contains(stderr, "could not resolve hostname"):
			return "This computer could not resolve the saved hostname. Check the server address and DNS."
		case strings.Contains(stderr, "identity file"), strings.Contains(stderr, "load key"), strings.Contains(stderr, "bad permissions"):
			return "Drydock could not load the saved local SSH key. Check its path, permissions, and whether it needs to be loaded into the SSH agent."
		}
		if exit.ExitCode() != 255 {
			return "SSH ran the check, but the server did not complete the Linux readiness commands. Check the server’s non-interactive shell and standard Linux utilities."
		}
	}
	return "Could not verify the SSH target. Check network access, the saved credential, and the trusted host fingerprint."
}

var errDifferentSSHProfile = fmt.Errorf("the requested SSH profile does not match the saved profile")
var profileScopePattern = regexp.MustCompile(`^[a-f0-9]{64}$`)

func registerTargets(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/readiness", func(w http.ResponseWriter, r *http.Request) {
		name := r.URL.Query().Get("target")
		if name != "local" && !isSSHTarget(name) {
			http.Error(w, "choose local, server, aws or azure", 400)
			return
		}
		// Require the workspace header for manual checks and bound refreshes.
		if r.Header.Get("X-Drydock-Check") != "readiness" {
			http.Error(w, "readiness action required", 403)
			return
		}
		s := targetCheck{Target: name, CheckedAt: time.Now().UTC(), Gaps: []string{}}
		ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
		defer cancel()
		if name == "local" {
			if localCheck(ctx, &s) != nil {
				s.Gaps = append(s.Gaps, "Could not read local capacity on this machine.")
			}
		} else {
			scope, auth := r.URL.Query().Get("profile"), r.URL.Query().Get("auth")
			if scope != "" && (!profileScopePattern.MatchString(scope) || auth != "agent" && auth != "key") {
				http.Error(w, "invalid SSH profile check", http.StatusBadRequest)
				return
			}
			if r.URL.Query().Get("mode") == "connection" {
				if scope == "" {
					http.Error(w, "a saved SSH profile is required", http.StatusBadRequest)
					return
				}
				s.SSHScope, s.SSHAuth = scope, auth
				detail := pingSSH(ctx, &s)
				jsonReply(w, sshObservation{CheckedAt: time.Now().UTC(), Reachable: detail == "", Detail: detail})
				return
			}
			configured, err := sshCheck(ctx, &s, scope, auth)
			if !configured {
				s.Gaps = append(s.Gaps, "SSH profile is not configured. Open Cloud Platforms → SSH connection setup in Drydock.")
			}
			if err == errDifferentSSHProfile {
				s.Gaps = append(s.Gaps, "This server or sign-in method does not match the saved profile. Open SSH setup and choose the intended saved profile or verify and save new settings.")
			} else if err != nil {
				s.Gaps = append(s.Gaps, err.Error())
			}
		}
		if s.Reachable {
			assessCaps(&s)
		}
		jsonReply(w, s)
	})
}
