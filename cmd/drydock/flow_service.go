package main

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Operations on the released service. Reads are immediate. Changes run only
// from an explicit button in the service card and are never offered to the
// model as something it can start.

type serviceView struct {
	Name, State, Started, Code, Image, Memory, CPU string
	Restarts                                       int
	Healthy, HasPrevious, Watch                    bool
	CheckedAt                                      time.Time
	Release                                        *flowRelease
	Checks                                         []serviceCheck `json:",omitempty"`
	Uptime                                         string         `json:",omitempty"`
	Alerts                                         string         `json:",omitempty"`
	Log                                            string         `json:",omitempty"`
	Command                                        string
	Facts                                          [][2]string       `json:",omitempty"`
	Host                                           *serviceHost      `json:",omitempty"`
	Parts                                          []servicePart     `json:",omitempty"`
	Incidents                                      []serviceIncident `json:",omitempty"`
	MS                                             int               `json:",omitempty"`
	Detail                                         string            `json:",omitempty"`
}
type serviceCheck struct {
	At, State, Code string
	MS              int
}

// The server as it is now, not as it was when it was chosen.
type serviceHost struct {
	Name, System, Up      string
	Load                  float64
	CPUs, Memory, MemFree int // MiB
	Disk, DiskFree        int // MiB
}

// A container that belongs to the app: the app itself, its databases, and the
// version kept for a rollback.
type servicePart struct{ Role, Name, State, Status, Image, Created string }

// Checks that failed one after the other.
type serviceIncident struct {
	From, To, Code string
	Checks         int
	Open           bool `json:",omitempty"`
}

var errNoRelease = errors.New("Nothing has been released from this project yet.")

// Work from the saved release, not from settings that may have changed since.
func (p *flowProject) serviceWork(rel *flowRelease) (*flowWork, error) {
	if rel == nil {
		return nil, errNoRelease
	}
	if p.Target == nil || flowProfileName(p.Target) != rel.Target {
		return nil, errors.New("This app was released to another machine. Select that machine to manage it.")
	}
	data := p.flowData
	data.Config.Environment = rel.Environment
	data.Config.Health = rel.Health
	data.Image = rel.Image
	data.Recipe = &flowRecipe{Kind: rel.Kind, Port: rel.Port, Health: rel.Health}
	return &flowWork{flowData: data, project: p, step: "service"}, nil
}

const serviceStatusScript = `hp=` + `$($D port "$NAME" "$PORT_IN/tcp" 2>/dev/null | head -n 1 | sed 's/.*://')
s=$($D inspect --format '{{.State.Status}}|{{.State.StartedAt}}|{{.RestartCount}}|{{.Image}}' "$NAME" 2>/dev/null)
say state "${s:-missing}"
code=""
if [ "$KIND" = service ] || [ "$KIND" = static ]; then
 t0=$(date +%s%N 2>/dev/null)
 [ -n "$hp" ] && code=$(probe "$hp" "${HEALTH:-/}")
 case "$t0" in *[!0-9]*|"") ;; *) say ms $(( ($(date +%s%N) - t0) / 1000000 ));; esac
fi
say code "$code"
good "${code:-000}" && say good 1
say previous "$($D inspect --format '{{.Image}}' "$NAME-previous" 2>/dev/null)"
say stats "$($D stats --no-stream --format '{{.MemUsage}}|{{.CPUPerc}}' "$NAME" 2>/dev/null)"
[ -f "$dir/watch.log" ] && tail -n 60 "$dir/watch.log" | sed 's/^/@@/'
[ -f "$dir/watch.log" ] && say uptime "$(awk '{n++; if ($2=="up") u++} END {if (n) printf "%.2f|%d", u*100/n, n}' "$dir/watch.log")"
if crontab -l 2>/dev/null | grep -qF "$dir/watch.sh"; then say watch 1; fi
[ -s "$dir/alert" ] && say alert "$(sed -n 1p "$dir/alert")"
$D ps -a --filter "name=^/?$NAME" --format '{{.Names}}|{{.State}}|{{.Status}}|{{.Image}}|{{.CreatedAt}}' 2>/dev/null | head -n 12 | sed 's/^/@part /'
if [ -r /proc/meminfo ]; then
 . /etc/os-release 2>/dev/null
 echo "@host $(hostname)|${PRETTY_NAME:-Linux}|$(cut -d. -f1 /proc/uptime)|$(cut -d' ' -f1 /proc/loadavg)|$(nproc 2>/dev/null || echo 1)|$(awk '/^MemTotal/ {t=$2} /^MemAvailable/ {a=$2} END {printf "%d|%d", t/1024, a/1024}' /proc/meminfo)|$(df -Pm "$HOME" | awk 'END {print $2 "|" $4}')"
fi
# Group failed checks that follow each other. The newest come last.
[ -f "$dir/watch.log" ] && awk '
 $2=="down" {if (!n) {from=$1} n++; to=$1; code=$3; next}
 n {print "@down " from "|" to "|" code "|" n "|0"; n=0}
 END {if (n) print "@down " from "|" to "|" code "|" n "|1"}' "$dir/watch.log" | tail -n 5
exit 0
`

func (p *flowProject) serviceStatus(ctx context.Context) (*serviceView, error) {
	p.Lock()
	rel := p.Release
	w, err := p.serviceWork(rel)
	p.Unlock()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	if rel.cloud() {
		return w.cloudStatus(ctx, rel)
	}
	v := &serviceView{Name: w.shipName(), Release: rel, CheckedAt: time.Now().UTC(), Command: "docker inspect " + w.shipName()}
	report, err := w.shipExec(ctx, serviceStatusScript, nil, func(line string) {
		if v.detail(line) {
			return
		}
		if text, ok := strings.CutPrefix(line, "@@"); ok {
			if f := strings.Fields(text); len(f) >= 3 {
				c := serviceCheck{At: f[0], State: f[1], Code: f[2]}
				if len(f) > 3 {
					c.MS, _ = strconv.Atoi(f[3])
				}
				v.Checks = append(v.Checks, c)
			}
		}
	})
	if err != nil {
		return nil, err
	}
	parts := strings.Split(report["state"], "|")
	v.State = parts[0]
	if len(parts) == 4 {
		v.Started, v.Image = parts[1], parts[3]
		v.Restarts, _ = strconv.Atoi(parts[2])
	}
	v.Code = report["code"]
	v.MS, _ = strconv.Atoi(report["ms"])
	v.HasPrevious = report["previous"] != ""
	v.Watch = report["watch"] == "1"
	v.Alerts = report["alert"]
	v.Memory, v.CPU, _ = strings.Cut(report["stats"], "|")
	if share, n, ok := strings.Cut(report["uptime"], "|"); ok {
		v.Uptime = strings.TrimSuffix(share, ".00") + "% of " + n + " checks"
		if n == "1" {
			v.Uptime = strings.TrimSuffix(v.Uptime, "s")
		}
	}
	v.Healthy = v.State == "running" && (rel.Kind == "worker" || report["good"] == "1")
	if rel.Kind == "job" {
		v.Healthy = v.State == "exited"
	}
	return v, nil
}

// detail reads one line of the status script that describes the app's
// containers, its server or a past outage.
func (v *serviceView) detail(line string) bool {
	number := func(s string) int { n, _ := strconv.Atoi(strings.TrimSpace(s)); return n }
	if text, ok := strings.CutPrefix(line, "@part "); ok {
		if f := strings.Split(text, "|"); len(f) == 5 {
			role, found := strings.CutPrefix(f[0], v.Name)
			role = strings.TrimPrefix(role, "-")
			if !found || role == "" && f[0] != v.Name || strings.Contains(role, "-") {
				return true // A container of another app whose name starts the same way.
			}
			v.Parts = append(v.Parts, servicePart{Role: firstOf(role, "app"), Name: f[0], State: f[1], Status: f[2], Image: f[3], Created: f[4]})
		}
		return true
	}
	if text, ok := strings.CutPrefix(line, "@host "); ok {
		if f := strings.Split(text, "|"); len(f) == 9 {
			h := &serviceHost{Name: f[0], System: f[1], CPUs: number(f[4]), Memory: number(f[5]), MemFree: number(f[6]), Disk: number(f[7]), DiskFree: number(f[8])}
			h.Load, _ = strconv.ParseFloat(f[3], 64)
			if up := number(f[2]); up > 0 {
				h.Up = time.Now().UTC().Add(-time.Duration(up) * time.Second).Format(time.RFC3339)
			}
			v.Host = h
		}
		return true
	}
	if text, ok := strings.CutPrefix(line, "@down "); ok {
		if f := strings.Split(text, "|"); len(f) == 5 {
			v.Incidents = append(v.Incidents, serviceIncident{From: f[0], To: f[1], Code: f[2], Checks: number(f[3]), Open: f[4] == "1"})
		}
		return true
	}
	return false
}

func (p *flowProject) serviceLogs(ctx context.Context, lines int) (*serviceView, error) {
	p.Lock()
	rel := p.Release
	w, err := p.serviceWork(rel)
	p.Unlock()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 40*time.Second)
	defer cancel()
	if rel.cloud() {
		return w.cloudLogs(ctx, rel)
	}
	var out []string
	_, err = w.shipExec(ctx, `$D logs --timestamps --tail `+strconv.Itoa(lines)+` "$NAME" 2>&1; exit 0`, nil, func(line string) {
		if len(out) < 2000 {
			if sensitiveFlow(line) {
				line = "[Sensitive output omitted]"
			}
			out = append(out, line)
		}
	})
	if err != nil {
		return nil, err
	}
	v := &serviceView{Name: w.shipName(), Release: rel, CheckedAt: time.Now().UTC(), Log: strings.Join(out, "\n"), Command: fmt.Sprintf("docker logs --tail %d %s", lines, w.shipName())}
	if v.Log == "" {
		v.Detail = "The app has not written any output."
	}
	return v, nil
}

var serviceChanges = map[string][2]string{
	"restart":  {"docker restart NAME", "Restarted the app."},
	"stop":     {"docker stop NAME", "Stopped the app."},
	"start":    {"docker start NAME", "Started the app."},
	"rollback": {"docker stop NAME && docker start NAME-previous", "Rolled back to the previous version."},
	"remove":   {"docker rm -f NAME NAME-previous", "Removed the app. Databases and their volumes were kept."},
	"unwatch":  {"crontab (remove the Drydock check)", "Stopped the health checks and alerts."},
	"test":     {"sh watch.sh test", "Sent a test alert."},
}

func (p *flowProject) serviceAction(ctx context.Context, in flowInput) (any, error) {
	switch in.Kind {
	case "status":
		return p.serviceStatus(ctx)
	case "logs":
		return p.serviceLogs(ctx, 200)
	case "check":
		return nil, p.checkRelease(ctx, in)
	}
	p.Lock()
	cloud := p.Release.cloud()
	p.Unlock()
	if cloud {
		return nil, p.exclusive(in, func(w *flowWork) error {
			// Follow the whole change even if the window closes.
			ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 40*time.Minute)
			defer cancel()
			done, err := w.cloudService(ctx, in)
			if err != nil {
				return err
			}
			p.Lock()
			p.event("result", "service", "aws", done)
			p.Unlock()
			return nil
		})
	}
	change, ok := serviceChanges[in.Kind]
	if !ok {
		return nil, errors.New("Unsupported service request.")
	}
	return nil, p.exclusive(in, func(w *flowWork) error {
		w.log("command", "docker", strings.ReplaceAll(change[0], "NAME", w.shipName()))
		l := w.shipLogger("docker")
		report, _, err := w.shipRun(ctx, serviceScripts[in.Kind], nil, l.line, nil)
		l.close("service-" + in.Kind)
		if err != nil {
			return err
		}
		if report["ok"] != "1" {
			return errors.New(firstOf(report["why"], "The change did not finish as expected. Check the app's status and log."))
		}
		p.Lock()
		defer p.Unlock()
		rel := p.Release
		switch in.Kind {
		case "rollback":
			rel.Image, rel.Previous = report["image"], rel.Image
			rel.Revision = ""
			rel.At = time.Now().UTC()
		case "remove":
			p.Release = nil
			if p.statusOf("release") == "verified" && p.Config.Environment == rel.Environment {
				p.step("release", "planned", "The app was removed from the server.")
				p.Status = "planning"
			}
		case "unwatch":
			rel.Watch = false
		}
		p.event("result", "service", "docker", change[1])
		return nil
	})
}

// One change at a time, using the same slot as the workflow steps.
func (p *flowProject) exclusive(in flowInput, run func(*flowWork) error) error {
	p.Lock()
	if in.Version != p.Version {
		p.Unlock()
		return errChanged
	}
	if p.Active != "" {
		p.Unlock()
		return errFlowBusy
	}
	w, err := p.serviceWork(p.Release)
	if err != nil {
		p.Unlock()
		return err
	}
	if p.connectionStatus() == "disconnected" && isSSHTarget(p.Target.Target) {
		p.Unlock()
		return errOffline
	}
	select {
	case p.server.execution <- struct{}{}:
	default:
		p.Unlock()
		return errors.New("Another workflow is running. Retry when it finishes.")
	}
	p.Active = "service"
	_ = p.save()
	p.Unlock()
	defer func() {
		p.Lock()
		<-p.server.execution
		p.Active = ""
		_ = p.save()
		p.Unlock()
	}()
	return run(w)
}

const servicePort = `hp() { $D port "$1" "$PORT_IN/tcp" 2>/dev/null | head -n 1 | sed 's/.*://'; }
up() { healthy "$1" "$(hp "$1")" 90; }
trap '' HUP PIPE
`

var serviceScripts = map[string]string{
	"restart": servicePort + `rm -f "$dir/paused"
$D restart -t 20 "$NAME" >/dev/null 2>&1 && up "$NAME" && say ok 1 || say why "The app did not become healthy after the restart. Read its log."
`,
	"start": servicePort + `rm -f "$dir/paused"
$D start "$NAME" >/dev/null 2>&1 && up "$NAME" && say ok 1 || say why "The app did not become healthy. Read its log."
`,
	// A deliberate stop must not raise an alert or be undone by self-healing.
	"stop": `[ -d "$dir" ] && : > "$dir/paused"
$D stop -t 20 "$NAME" >/dev/null 2>&1 && say ok 1
`,
	// Swap the two versions. Put the current one back if the older one fails.
	"rollback": servicePort + `$D inspect "$NAME-previous" >/dev/null 2>&1 || { say why "No earlier version is kept on this server."; exit 0; }
$D stop -t 20 "$NAME" >/dev/null 2>&1
$D rename "$NAME" "$NAME-swap" && $D rename "$NAME-previous" "$NAME" && $D start "$NAME" >/dev/null 2>&1
if up "$NAME"; then $D rename "$NAME-swap" "$NAME-previous"; say image "$($D inspect --format '{{.Image}}' "$NAME")"; say ok 1
else
 $D stop "$NAME" >/dev/null 2>&1; $D rename "$NAME" "$NAME-previous"; $D rename "$NAME-swap" "$NAME"; $D start "$NAME" >/dev/null 2>&1
 if up "$NAME"; then say why "The earlier version failed its check. The current version is running again."
 else say why "Neither version passed its check. Read the app's log now."; fi
fi
`,
	"remove": `$D rm -f "$NAME" "$NAME-previous" "$NAME-rehearsal" >/dev/null 2>&1
crontab -l 2>/dev/null | grep -vF "$dir/watch.sh" | crontab - 2>/dev/null
rm -f "$dir/env" "$dir/alert" "$dir/watch.sh" "$HOME/.drydock/proxy/sites/$NAME.caddy"
$D exec drydock-proxy caddy reload --config /etc/caddy/Caddyfile >/dev/null 2>&1
[ -z "$($D ps -aq --filter "name=^$NAME$")" ] && say ok 1
`,
	"unwatch": `crontab -l 2>/dev/null | grep -vF "$dir/watch.sh" | crontab - 2>/dev/null
crontab -l 2>/dev/null | grep -qF "$dir/watch.sh" || say ok 1
`,
	"test": `[ -s "$dir/alert" ] || { say why "No alert address is saved. Set up alerts first."; exit 0; }
if sh "$dir/watch.sh" test; then say ok 1; else say why "The alert address did not accept the message. Check it and try again."; fi
`,
}

// A lost connection leaves the server to finish on its own. Read the receipt
// it wrote instead of repeating the release.
func (p *flowProject) checkRelease(ctx context.Context, in flowInput) error {
	p.Lock()
	if in.Version != p.Version || p.Active != "" || !p.Config.ships() || p.statusOf("release") != "unknown" || p.Recipe == nil {
		p.Unlock()
		return errChanged
	}
	w := &flowWork{flowData: p.flowData, project: p, step: "release"}
	p.Unlock()
	report, err := w.shipExec(ctx, `grep -q "^run=$RUN$" "$dir/last" 2>/dev/null && say result "$(sed -n 's/^result=//p' "$dir/last")"
say port "$($D port "$NAME" "$PORT_IN/tcp" 2>/dev/null | head -n 1 | sed 's/.*://')"
say image "$($D inspect --format '{{.Image}}' "$NAME" 2>/dev/null)"
say state "$($D inspect --format '{{.State.Status}}' "$NAME" 2>/dev/null)"
`, nil, nil)
	if err != nil {
		return err
	}
	p.Lock()
	defer p.Unlock()
	if in.Version != p.Version || p.Active != "" {
		return errChanged
	}
	state, detail := "unknown", "The server has no result for this release yet. If it is still working, check again in a minute."
	switch report["result"] {
	case "ok", "0":
		if report["image"] == w.Image {
			state, detail = "verified", "The server finished the release and its health check passed."
			port, _ := strconv.Atoi(report["port"])
			p.Release = &flowRelease{Kind: w.Recipe.Kind, Image: w.Image, Run: w.Run, Revision: w.Revision, Environment: w.Config.Environment, Domain: w.Config.Domain, Target: flowProfileName(w.Target), Port: w.Recipe.Port, HostPort: port, Health: w.Recipe.Health, At: time.Now().UTC(), Address: shipAddress(w.Config, port, w.Target), Digest: w.Digest}
		}
	case "restored":
		state, detail = "restored", "The new version failed its check. The server restored the previous version."
	case "removed":
		state, detail = "failed", "The new version failed its check and was removed."
	case "down":
		state, detail = "failed", "The release failed and the previous version did not pass its check. Read the app's log now."
	}
	p.step("release", state, detail)
	p.Status = state
	return p.save()
}

// ---- health checks and alerts that keep running when this computer is off ----

type alertInput struct {
	URL  string
	Heal bool
}

func validAlert(raw string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || len(raw) > 1000 || strings.ContainsAny(raw, " '\"\\\r\n\t`$") {
		return "", errors.New("Enter the full https:// address of a Slack, Discord, ntfy or other webhook.")
	}
	host := strings.ToLower(u.Hostname())
	switch {
	case host == "hooks.slack.com":
		return "Slack", nil
	case host == "discord.com" || host == "discordapp.com":
		return "Discord", nil
	case host == "ntfy.sh" || strings.HasPrefix(host, "ntfy."):
		return "ntfy", nil
	case strings.HasSuffix(host, ".webhook.office.com") || strings.HasSuffix(host, ".logic.azure.com"):
		return "Teams", nil
	}
	return "Webhook", nil
}

// The watch runs from the server account's own crontab. It uses no secrets
// except the alert address, which stays in a private file next to it.
const watchProgram = `#!/bin/sh
# Drydock health check for one app. Remove it from Drydock or with crontab -e.
export LC_ALL=C PATH="$PATH:/usr/local/bin:/snap/bin:/usr/sbin"
umask 077
cd "$(dirname "$0")" || exit 1
. ./watch.conf
D=docker; docker info >/dev/null 2>&1 || D="sudo -n docker"
send() { # title message
 [ -s alert ] || return 0
 kind=$(sed -n 1p alert); address=$(sed -n 2p alert); text="$1 · $2"
 case "$kind" in
 ntfy) curl -fsS -m 10 -H "Title: $1" -d "$2" "$address" >/dev/null;;
 Discord) printf '{"content":"%s"}' "$text" | curl -fsS -m 10 -H 'Content-Type: application/json' --data-binary @- "$address" >/dev/null;;
 Slack|Teams) printf '{"text":"%s"}' "$text" | curl -fsS -m 10 -H 'Content-Type: application/json' --data-binary @- "$address" >/dev/null;;
 *) printf '{"app":"%s","title":"%s","message":"%s","host":"%s","at":"%s"}' "$NAME" "$1" "$2" "$(hostname)" "$(date -u +%Y-%m-%dT%H:%M:%SZ)" | curl -fsS -m 10 -H 'Content-Type: application/json' --data-binary @- "$address" >/dev/null;;
 esac
}
[ -f paused ] && [ "${1:-}" != test ] && exit 0
if [ "${1:-}" = test ]; then send "$NAME: test alert" "Alerts from Drydock are working."; exit $?; fi
now=$(date -u +%Y-%m-%dT%H:%M:%SZ)
status=$($D inspect --format '{{.State.Status}}' "$NAME" 2>/dev/null)
result=down; code=${status:-missing}; ms=0
if [ "$status" = running ]; then
 if [ "$KIND" = worker ]; then result=up; code=running
 else
  port=$($D port "$NAME" "$PORT/tcp" 2>/dev/null | head -n 1 | sed 's/.*://')
  out=$(curl --noproxy '*' -s -o /dev/null -m 10 -w '%{http_code} %{time_total}' "http://127.0.0.1:$port${HEALTH:-/}" 2>/dev/null)
  code=${out%% *}; ms=$(printf '%s' "${out##* }" | awk '{printf "%d",$1*1000}')
  case "$code" in 2??|3??) result=up;; 4??) [ -z "$HEALTH" ] && result=up;; esac
 fi
fi
echo "$now $result $code $ms" >> watch.log
[ "$(wc -l < watch.log)" -gt 10080 ] && { tail -n 8640 watch.log > watch.tmp && mv -f watch.tmp watch.log; }
fails=$(cat fails 2>/dev/null || echo 0)
if [ "$result" = down ]; then
 fails=$((fails+1)); echo "$fails" > fails
 [ "$fails" -eq 2 ] && send "$NAME is down" "Two checks failed. Last result: $code."
 if [ "$HEAL" = 1 ] && [ "$fails" -eq 3 ]; then $D restart -t 20 "$NAME" >/dev/null 2>&1 && send "$NAME was restarted" "Drydock restarted it after three failed checks."; fi
else
 [ "$fails" -ge 2 ] && send "$NAME has recovered" "It answered $code after $fails failed checks."
 echo 0 > fails
fi
restarts=$($D inspect --format '{{.RestartCount}}' "$NAME" 2>/dev/null || echo 0)
last=$(cat restarts 2>/dev/null || echo 0)
[ "${restarts:-0}" -gt "$last" ] && [ "$fails" -lt 2 ] && send "$NAME crashed and restarted" "Docker has restarted it $restarts times."
echo "${restarts:-0}" > restarts
errors=$($D logs --since 60s "$NAME" 2>&1 | grep -ciE '\b(error|exception|fatal|panic)\b')
if [ "${errors:-0}" -ge 20 ]; then
 [ -n "$(find errors-sent -mmin -30 2>/dev/null)" ] || { touch errors-sent; send "$NAME is logging errors" "$errors error lines in the last minute."; }
fi
used=$(df -Pk . | awk 'END {sub("%","",$5); print $5}')
if [ "${used:-0}" -ge 90 ]; then
 [ -n "$(find disk-sent -mmin -720 2>/dev/null)" ] || { touch disk-sent; send "$(hostname) disk is ${used}% full" "Free some space soon."; }
fi
exit 0
`

func (w *flowWork) watchInput(alert string, heal bool) string {
	conf := "NAME=" + shipQuote(w.shipName()) + "\nKIND=" + shipQuote(w.Recipe.Kind) + "\nPORT=" + strconv.Itoa(w.Recipe.Port) + "\nHEALTH=" + shipQuote(w.Recipe.Health) + "\nHEAL=" + map[bool]string{true: "1", false: "0"}[heal] + "\n"
	// Three parts with fixed separators. The alert part is empty to keep the
	// address already saved on the server.
	return watchProgram + "\n#--conf--\n" + conf + "\n#--alert--\n" + alert
}

const watchInstall = `command -v crontab >/dev/null 2>&1 || { say why "This server has no cron service. Install the cron package, then try again."; exit 0; }
command -v curl >/dev/null 2>&1 || { say why "The health check needs curl on this server."; exit 0; }
mkdir -p "$dir"
awk -v d="$dir" 'BEGIN {f=d "/watch.sh.new"} /^#--conf--$/ {f=d "/watch.conf"; next} /^#--alert--$/ {f=d "/alert.new"; next} {print > f}' || { say why "Could not write the health check."; exit 0; }
mv -f "$dir/watch.sh.new" "$dir/watch.sh"
if [ -s "$dir/alert.new" ]; then mv -f "$dir/alert.new" "$dir/alert"; else rm -f "$dir/alert.new"; fi
{ crontab -l 2>/dev/null | grep -vF "$dir/watch.sh"; echo "* * * * * /bin/sh $dir/watch.sh >/dev/null 2>&1"; } | crontab - || { say why "This account cannot edit its crontab."; exit 0; }
sh "$dir/watch.sh"
say line "$(tail -n 1 "$dir/watch.log")"
crontab -l | grep -qF "$dir/watch.sh" && say ok 1
if ! pgrep -x cron >/dev/null 2>&1 && ! pgrep -x crond >/dev/null 2>&1; then say idle 1; fi
`

func (w *flowWork) installWatch(ctx context.Context, alert string, heal bool) (string, error) {
	w.log("command", "prometheus", "crontab · check "+w.shipName()+" every minute")
	report, err := w.shipExec(ctx, watchInstall, strings.NewReader(w.watchInput(alert, heal)), nil)
	if err != nil {
		return "", err
	}
	if report["ok"] != "1" {
		return "", errors.New(firstOf(report["why"], "Could not install the health check."))
	}
	detail := "The server checks the app every minute"
	if report["idle"] == "1" {
		return "", errors.New("The health check is installed, but the cron service is not running on this server. Start it, then try again.")
	}
	if f := strings.Fields(report["line"]); len(f) > 2 {
		detail += ". First result: " + f[1] + " · " + f[2]
	}
	return detail + ".", nil
}

func (w *flowWork) shipWatch(ctx context.Context) flowOutcome {
	if w.ticket == nil {
		return flowApproval("Turn on monitoring", "Add one line to this server account's crontab that checks "+w.shipName()+" every minute.\nIt records health and response time, and watches for crashes, error bursts and a full disk. It keeps working when this computer is off.\nAdd an alert address in the service card to get messages in Slack, Discord, Teams or ntfy.", flowTicket{binding: w.Image}, time.Now().Add(15*time.Minute))
	}
	detail, err := w.installWatch(ctx, "", false)
	if err != nil {
		return flowBlocked(err.Error())
	}
	p := w.project
	p.Lock()
	if p.Release != nil {
		p.Release.Watch = true
	}
	p.Unlock()
	return flowDone(detail)
}

func (w *flowWork) shipLogs(ctx context.Context) flowOutcome {
	w.log("command", "docker", "docker logs --tail 20 "+w.shipName())
	n := 0
	_, err := w.shipExec(ctx, `$D logs --tail 20 "$NAME" 2>&1; exit 0`, nil, func(string) { n++ })
	if err != nil {
		return flowBlocked(err.Error())
	}
	if n == 0 {
		return flowDone("Logging works, but the app has not written anything yet. Drydock keeps up to 50 MB of output.")
	}
	return flowDone("The app's output is readable. Drydock keeps up to 50 MB of it.")
}

// The alert address is a credential, so it arrives through the private form.
func (p *flowProject) setAlerts(ctx context.Context, version int, in alertInput) error {
	alert := ""
	if in.URL != "" {
		kind, err := validAlert(in.URL)
		if err != nil {
			return err
		}
		alert = kind + "\n" + strings.TrimSpace(in.URL) + "\n"
	}
	return p.exclusive(flowInput{Version: version}, func(w *flowWork) error {
		if w.Recipe.Kind == "job" {
			return errors.New("Monitoring needs an app that keeps running.")
		}
		detail, err := w.installWatch(ctx, alert, in.Heal)
		if err != nil {
			return err
		}
		p.Lock()
		p.Release.Watch = true
		p.event("result", "service", "prometheus", detail)
		p.Unlock()
		return nil
	})
}
