package main

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os/exec"
	"runtime"
	"strings"
	"time"
	"unicode"
)

type targetCommand struct {
	ID      string
	Label   string
	Command string
	script  string
}

var targetCommands = []targetCommand{
	{"system", "Operating system and architecture", "uname -srm", "uname -srm"},
	{"disk", "Workspace disk usage", "df -h .", "df -h ."},
	{"uptime", "System uptime", "uptime", "uptime"},
	{"runtimes", "Find installed tools", "Check the selected target's PATH", `for tool in docker python3 node go java jenkins git Rscript cc make; do
 if command -v "$tool" >/dev/null 2>&1; then printf '%s: found\n' "$tool"; else printf '%s: not found\n' "$tool"; fi
done`},
	{"docker-version", "Docker and Compose versions", "docker --version; docker compose version", `if command -v docker >/dev/null 2>&1; then
 docker --version
 docker compose version
else
 printf '%s\n' 'Docker CLI not found.'
fi`},
	{"docker-service", "Docker service status (Linux)", "systemctl is-active docker", `if command -v systemctl >/dev/null 2>&1; then
 systemctl is-active docker
else
 printf '%s\n' 'systemd is not available on this target.'
fi`},
}

type commandOutput struct {
	Status string
	Output string
}

type boundedTerminalWriter struct {
	text      []byte
	truncated bool
}

func (b *boundedTerminalWriter) Write(p []byte) (int, error) {
	const limit = 12 << 10
	n := len(p)
	if room := limit - len(b.text); len(p) > room {
		p = p[:room]
		b.truncated = true
	}
	b.text = append(b.text, p...)
	return n, nil
}

var errCommandProfile = errors.New("SSH profile not available")

func executeTargetCommand(ctx context.Context, target, script string) (commandOutput, error) {
	return executeBoundTargetCommand(ctx, target, script, "", "")
}
func terminalProfileMatches(profile sshProfile, target, scope, auth string) bool {
	return profile.scope(target) == scope && (auth == "agent" && profile.Agent || auth == "key" && !profile.Agent)
}
func executeBoundTargetCommand(ctx context.Context, target, script, scope, auth string) (commandOutput, error) {
	var cmd *exec.Cmd
	switch target {
	case "local":
		if runtime.GOOS == "windows" {
			var err error
			cmd, err = windowsTerminalCommand(ctx, script)
			if err != nil {
				return commandOutput{}, err
			}
			break
		}
		cmd = exec.CommandContext(ctx, "/bin/sh", "-s")
		cmd.Env = []string{"PATH=/usr/bin:/bin:/usr/sbin:/sbin:/opt/homebrew/bin:/usr/local/bin", "LC_ALL=C"}
	case "server", "aws", "azure":
		profile, ok, err := loadSSHProfile(target)
		if !ok || err != nil {
			return commandOutput{}, errCommandProfile
		}
		if scope != "" && !terminalProfileMatches(profile, target, scope, auth) {
			return commandOutput{}, errDifferentSSHProfile
		}
		cmd = exec.CommandContext(ctx, "/usr/bin/ssh", append(profile.args(), "/bin/sh", "-s")...)
	default:
		return commandOutput{}, errCommandProfile
	}
	if target != "local" || runtime.GOOS != "windows" {
		cmd.Stdin = strings.NewReader("export LC_ALL=C\n" + script + "\n")
	}
	var bounded boundedTerminalWriter
	cmd.Stdout = &bounded
	cmd.Stderr = io.Discard
	cmd.WaitDelay = time.Second
	err := cmd.Run()
	output := strings.Map(func(r rune) rune {
		if r == '\n' || r == '\t' || (unicode.IsPrint(r) && !unicode.Is(unicode.Cf, r)) {
			return r
		}
		return -1
	}, string(bounded.text))
	if bounded.truncated {
		output += "\n[Output truncated]"
	}
	reply := commandOutput{Status: "completed", Output: strings.TrimSpace(output)}
	if err == nil {
		return reply, nil
	}
	if ctx.Err() != nil {
		return commandOutput{}, ctx.Err()
	}
	if reply.Output != "" {
		reply.Status = "nonzero"
		return reply, nil
	}
	return commandOutput{}, err
}

func registerTerminal(mux *http.ServeMux, execute func(context.Context, string, string, string, string) (commandOutput, error)) {
	slots := make(chan struct{}, 2)
	mux.HandleFunc("GET /api/terminal/commands", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Drydock-Conversation") != "1" || !workspaceLoopback(r.Host) {
			http.Error(w, "Local workspace request required.", http.StatusForbidden)
			return
		}
		conversationJSON(w, targetCommands)
	})
	mux.HandleFunc("POST /api/terminal/run", func(w http.ResponseWriter, r *http.Request) {
		if !dockerLocalOrigin(r) {
			http.Error(w, "Run checks from the local workspace.", http.StatusForbidden)
			return
		}
		var in struct {
			Target  string
			ID      string
			Profile string
			Auth    string
		}
		if !decodeLocalJSON(w, r, &in) {
			return
		}
		if in.Target != "local" && !isSSHTarget(in.Target) {
			http.Error(w, "Choose a server.", http.StatusBadRequest)
			return
		}
		var script string
		for _, item := range targetCommands {
			if item.ID == in.ID {
				script = item.script
				break
			}
		}
		if script == "" {
			http.Error(w, "Choose a read-only command from the list.", http.StatusBadRequest)
			return
		}
		if in.Target != "local" && (!profileScopePattern.MatchString(in.Profile) || (in.Auth != "agent" && in.Auth != "key")) {
			http.Error(w, "Verify the exact SSH profile before running a command.", http.StatusConflict)
			return
		}
		if in.Target == "local" && (in.Profile != "" || in.Auth != "") {
			http.Error(w, "Local checks do not use an SSH profile.", http.StatusBadRequest)
			return
		}
		select {
		case slots <- struct{}{}:
			defer func() { <-slots }()
		default:
			http.Error(w, "The terminal is busy. Try again shortly.", http.StatusTooManyRequests)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		defer cancel()
		result, err := execute(ctx, in.Target, script, in.Profile, in.Auth)
		if errors.Is(err, errDifferentSSHProfile) {
			http.Error(w, "The saved SSH profile changed. Verify the intended server before retrying.", http.StatusConflict)
			return
		}
		if errors.Is(err, errCommandProfile) {
			http.Error(w, "This SSH target is not configured.", http.StatusConflict)
			return
		}
		if errors.Is(err, context.DeadlineExceeded) {
			http.Error(w, "The target did not respond in time.", http.StatusGatewayTimeout)
			return
		}
		if err != nil {
			http.Error(w, "Could not complete the command. Recheck the target.", http.StatusBadGateway)
			return
		}
		conversationJSON(w, result)
	})
}
