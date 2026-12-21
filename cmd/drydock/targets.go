package main

import (
	"context"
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
	Gaps           []string        `json:"gaps"`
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
	name := strings.ToUpper(target)
	host, user := os.Getenv("DRYDOCK_"+name+"_SSH_HOST"), os.Getenv("DRYDOCK_"+name+"_SSH_USER")
	key, trust := os.Getenv("DRYDOCK_"+name+"_SSH_KEY"), os.Getenv("DRYDOCK_"+name+"_KNOWN_HOSTS")
	if host == "" || user == "" || key == "" || trust == "" {
		return nil, false, nil
	}
	if !validSSHHost(host, user) || !strings.HasPrefix(key, "/") || !strings.HasPrefix(trust, "/") {
		return nil, true, fmt.Errorf("invalid SSH profile")
	}
	// Credentials and destinations are configured by the operator outside the web UI.
	// User input never becomes an SSH destination, local option, or a shell command.
	args := []string{"-F", "/dev/null", "-o", "BatchMode=yes", "-o", "ConnectTimeout=5", "-o", "ConnectionAttempts=1", "-o", "StrictHostKeyChecking=yes", "-o", "GlobalKnownHostsFile=/dev/null", "-o", "UserKnownHostsFile=" + trust, "-o", "IdentitiesOnly=yes", "-o", "ClearAllForwardings=yes", "-o", "ForwardAgent=no", "-o", "ForwardX11=no", "-i", key, "-l", user, "--", host}
	return args, true, nil
}
func sshCheck(ctx context.Context, s *targetCheck) (bool, error) {
	args, configured, err := sshProfileArgs(s.Target)
	if !configured || err != nil {
		return configured, err
	}
	b, err := exec.CommandContext(ctx, "/usr/bin/ssh", append(args, linuxProbe)...).Output()
	if err != nil {
		return true, err
	}
	return true, parseLinux(s, string(b))
}

func registerTargets(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/readiness", func(w http.ResponseWriter, r *http.Request) {
		name := r.URL.Query().Get("target")
		if name != "local" && name != "aws" && name != "azure" {
			http.Error(w, "choose local, aws or azure", 400)
			return
		}
		// Explicit web UI click, with a same-origin header; no cross-site probes.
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
			configured, err := sshCheck(ctx, &s)
			if !configured {
				s.Gaps = append(s.Gaps, "SSH profile is not configured. Add the host, SSH username, key file path, and verified host record locally.")
			}
			if err != nil {
				s.Gaps = append(s.Gaps, "Could not verify the SSH target. Check connectivity, the configured key, and the trusted host record.")
			}
		}
		if s.Reachable {
			assessCaps(&s)
		}
		jsonReply(w, s)
	})
}
