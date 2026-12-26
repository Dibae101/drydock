package main

import (
	"bytes"
	"context"
	"encoding/json"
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
	{"runtimes", "Find installed tools", "Check the selected target's PATH", `for tool in docker python3 node go java git dotnet Rscript cc make; do
 if command -v "$tool" >/dev/null 2>&1; then printf '%s: found\n' "$tool"; else printf '%s: not found\n' "$tool"; fi
done`},
	{"docker-containers", "Running containers", "docker ps --format '{{.ID}} {{.Status}}'", `if ! command -v docker >/dev/null 2>&1; then
 printf '%s\n' 'Docker CLI is not installed on this account’s PATH. Check the selected server or review Docker setup.'
 exit 1
fi
docker ps --format '{{.ID}} {{.Status}}' 2>/dev/null || { printf '%s\n' 'Docker engine unavailable. Check service status and access for this account.'; exit 1; }`},
	{"docker-images", "Local image IDs", "docker image ls --format '{{.ID}} {{.Size}}'", `if ! command -v docker >/dev/null 2>&1; then
 printf '%s\n' 'Docker CLI is not installed on this account’s PATH. Check the selected server or review Docker setup.'
 exit 1
fi
docker image ls --format '{{.ID}} {{.Size}}' 2>/dev/null || { printf '%s\n' 'Docker engine unavailable. Check service status and access for this account.'; exit 1; }`},
	{"docker-version", "Docker and Compose versions", "docker --version; docker compose version", `if command -v docker >/dev/null 2>&1; then
 docker --version
 docker compose version
else
 printf '%s\n' 'Docker CLI not found.'
fi`},
	{"jenkins-service", "Jenkins service status", "systemctl is-active jenkins", `if command -v systemctl >/dev/null 2>&1; then
 if systemctl is-active --quiet jenkins; then printf '%s\n' 'Jenkins system service: active'; else printf '%s\n' 'Jenkins system service: not verified'; fi
else
 printf '%s\n' 'Jenkins system service: not verified'
fi`},
	{"docker-service", "Docker service status (Linux)", "systemctl is-active docker", `if command -v systemctl >/dev/null 2>&1; then
 systemctl is-active docker
else
 printf '%s\n' 'systemd is not available on this target.'
fi`},
}

const setupPlatformScript = `LC_ALL=C
test -r /etc/os-release || exit 1
awk -F= '$1 == "ID" || $1 == "VERSION_ID" { gsub(/^"|"$/, "", $2); if ($2 ~ /^[a-zA-Z0-9._-]+$/) print $1 "=" $2 }' /etc/os-release
printf 'ARCH='
uname -m`

type commandOutput struct {
	Status   string
	Output   string
	ExitCode *int `json:",omitempty"`
}

type exactScriptExitKey struct{}

type boundedTerminalWriter struct {
	text      []byte
	truncated bool
	streamed  int
	emit      func(string)
}

func (b *boundedTerminalWriter) Write(p []byte) (int, error) {
	const limit = 12 << 10
	n := len(p)
	if room := limit - len(b.text); len(p) > room {
		p = p[:room]
		b.truncated = true
	}
	b.text = append(b.text, p...)
	if b.emit != nil {
		for {
			i := bytes.IndexByte(b.text[b.streamed:], '\n')
			if i < 0 {
				break
			}
			stop := b.streamed + i
			b.emit(cleanTerminalLine(string(b.text[b.streamed:stop])))
			b.streamed = stop + 1
		}
	}
	return n, nil
}

type terminalEmitterKey struct{}

func cleanTerminalLine(line string) string {
	line = strings.Map(func(r rune) rune {
		if r == '\t' || (unicode.IsPrint(r) && !unicode.Is(unicode.Cf, r)) {
			return r
		}
		return -1
	}, line)
	if secretPattern.MatchString(line) {
		return "[Sensitive output omitted]"
	}
	return line
}

func (b *boundedTerminalWriter) finish() string {
	parts := strings.Split(string(b.text), "\n")
	for i := range parts {
		parts[i] = cleanTerminalLine(parts[i])
	}
	if b.truncated {
		// The last line may have been cut in the middle of sensitive text.
		if len(b.text) > 0 && b.text[len(b.text)-1] != '\n' {
			parts = parts[:len(parts)-1]
		}
		parts = append(parts, "[Output truncated]")
	} else if b.emit != nil && b.streamed < len(b.text) {
		b.emit(cleanTerminalLine(string(b.text[b.streamed:])))
	}
	return strings.TrimSpace(strings.Join(parts, "\n"))
}

const terminalStreamType = "application/x-ndjson"

type terminalStreamEvent struct {
	Line   *string        `json:"line,omitempty"`
	Result *commandOutput `json:"result,omitempty"`
	Error  string         `json:"error,omitempty"`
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
		profile, ok, err := boundSSHProfile(target, scope, auth)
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
	emit, _ := ctx.Value(terminalEmitterKey{}).(func(string))
	bounded := boundedTerminalWriter{emit: emit}
	cmd.Stdout = &bounded
	cmd.Stderr = io.Discard
	cmd.WaitDelay = time.Second
	err := cmd.Run()
	reply := commandOutput{Status: "completed", Output: bounded.finish()}
	if exact, _ := ctx.Value(exactScriptExitKey{}).(bool); exact {
		if ctx.Err() != nil {
			return commandOutput{}, ctx.Err()
		}
		if err == nil {
			code := 0
			reply.ExitCode = &code
			return reply, nil
		}
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			code := exit.ExitCode()
			if code > 0 && code < 255 {
				reply.Status = "nonzero"
				reply.ExitCode = &code
				return reply, nil
			}
		}
		// SSH exit 255 can mean transport loss, so never call it script failure.
		return commandOutput{}, err
	}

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
		if in.ID == "setup-platform" && isSSHTarget(in.Target) {
			script = setupPlatformScript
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
		streaming := r.Header.Get("Accept") == terminalStreamType
		var send func(terminalStreamEvent)
		if streaming {
			flusher, ok := w.(http.Flusher)
			if !ok {
				http.Error(w, "Live output is not available on this connection.", http.StatusServiceUnavailable)
				return
			}
			w.Header().Set("Content-Type", terminalStreamType)
			w.Header().Set("Cache-Control", "no-store")
			enc := json.NewEncoder(w)
			send = func(event terminalStreamEvent) {
				if enc.Encode(event) != nil {
					cancel()
					return
				}
				flusher.Flush()
			}
			ctx = context.WithValue(ctx, terminalEmitterKey{}, func(line string) { send(terminalStreamEvent{Line: &line}) })
		}
		fail := func(message string, status int) {
			if streaming {
				send(terminalStreamEvent{Error: message})
			} else {
				http.Error(w, message, status)
			}
		}
		result, err := execute(ctx, in.Target, script, in.Profile, in.Auth)
		switch {
		case errors.Is(err, errDifferentSSHProfile):
			fail("The saved SSH profile changed. Verify the intended server before retrying.", http.StatusConflict)
		case errors.Is(err, errCommandProfile):
			fail("This SSH target is not configured.", http.StatusConflict)
		case errors.Is(err, context.DeadlineExceeded):
			fail("The target did not respond in time.", http.StatusGatewayTimeout)
		case err != nil:
			fail("Could not complete the command. Recheck the target.", http.StatusBadGateway)
		case streaming:
			send(terminalStreamEvent{Result: &result})
		default:
			conversationJSON(w, result)
		}
	})
}
