package main

import (
	"archive/tar"
	"archive/zip"
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// The container driver builds and runs any application folder on the selected
// machine. It needs Docker there and nothing registered in advance. Scripts
// are fixed. Project values enter them only as validated, quoted arguments.

const shipDriver = "container"
const shipTimeout = 60 * time.Minute

var shipServices = []string{"postgres", "mysql", "redis", "mongodb"}
var shipSlug = regexp.MustCompile(`[^a-z0-9]+`)
var shipDomain = regexp.MustCompile(`^(?:[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z]{2,63}$`)
var shipEnvName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,63}$`)
var shipOutput = regexp.MustCompile(`^/?[a-zA-Z0-9_.][a-zA-Z0-9_./-]{0,159}$`)
var shipBuildEnv = regexp.MustCompile(`^(VITE_|NEXT_PUBLIC_|REACT_APP_|PUBLIC_|NUXT_PUBLIC_|GATSBY_|EXPO_PUBLIC_)`)

// What is currently serving. It is written only after a verified release and
// lets a later session check, restart or roll back the same container.
type flowRelease struct {
	Kind, Image, Run, Revision, Environment, Address, Domain string
	Target                                                   string
	Port, HostPort                                           int
	Health                                                   string
	At                                                       time.Time
	Previous                                                 string `json:",omitempty"`
	Watch                                                    bool   `json:",omitempty"`
	Digest                                                   string
}

func (c flowConfig) ships() bool { return c.Driver == shipDriver }

// Keep the driver a pure function of the saved choices, so the plan shown to
// the user and the one executed can never disagree.
func flowDriver(c flowConfig, t *targetCheck) string {
	if c.Warehouse || len(c.Tasks) > 0 || c.CI != "" || c.Goal != "build" && c.Goal != "rehearse" && c.Goal != "deploy" || t == nil {
		return ""
	}
	if t.Target == cloudTarget {
		return cloudDriver
	}
	if t.Target == "local" && (runtime.GOOS == "windows" || c.Build == "static" && c.Kind == "" && !c.Docker) {
		return ""
	}
	return shipDriver
}

func validateShip(c flowConfig) error {
	if c.Driver != "" && c.Driver != shipDriver && c.Driver != cloudDriver {
		return errors.New("Choose a supported deployment method.")
	}
	if c.Kind != "" && !slices.Contains(flowKinds, c.Kind) {
		return errors.New("Choose service, static, worker, job or artifact as the application type.")
	}
	if c.Template != "" {
		if len(c.Template) > 48<<10 || !cloudTemplateText.MatchString(c.Template) {
			return errors.New("The template must be a CloudFormation or SAM template of up to 48 KB.")
		}
		if dockerfileSecret.MatchString(c.Template) {
			return errors.New("The template contains something that looks like a secret. Use a parameter with NoEcho and enter the value in Secret values.")
		}
	}
	if c.Dockerfile != "" {
		if err := validDockerfile(c.Dockerfile); err != nil {
			return err
		}
	}
	if len(c.Env) > 60 {
		return errors.New("Use up to 60 plain environment values.")
	}
	for k, v := range c.Env {
		if !shipEnvName.MatchString(k) || len(v) > 2000 || strings.ContainsAny(v, "\r\n\x00") {
			return errors.New("Use simple names and single-line values for environment settings.")
		}
		if sensitiveFlow(k+"="+v) || sensitiveFlow(v) {
			return errors.New(k + " looks like a secret. Save it in Secret values instead of the project settings.")
		}
	}
	for _, id := range c.Services {
		if !slices.Contains(shipServices, id) {
			return errors.New("Managed services are postgres, mysql, redis and mongodb.")
		}
	}
	if len(c.Services) > len(shipServices) || c.HostPort != 0 && (c.HostPort < 1024 || c.HostPort > 65535) || c.Expose != "" && c.Expose != "private" && c.Expose != "public" {
		return errors.New("Use a server port from 1024 to 65535 and private or public access.")
	}
	if c.Domain != "" && !shipDomain.MatchString(c.Domain) {
		return errors.New("Enter a domain such as app.example.com, without https:// or a path.")
	}
	if c.Output != "" && (!shipOutput.MatchString(c.Output) || strings.Contains(c.Output, "..")) {
		return errors.New("Use a simple folder for the build output, for example dist.")
	}
	if len(c.Migrate) > 12 {
		return errors.New("Keep the migration command to 12 arguments.")
	}
	if len(c.Volumes) > 8 {
		return errors.New("Use up to 8 data folders.")
	}
	for _, v := range c.Volumes {
		if !path.IsAbs(v) || path.Clean(v) != v || strings.Count(v, "/") < 1 || v == "/" || !shipOutput.MatchString(v) || slices.Contains([]string{"/etc", "/usr", "/bin", "/sbin", "/lib", "/proc", "/sys", "/dev", "/app"}, v) {
			return errors.New("Use an absolute data folder inside the container, for example /data.")
		}
	}
	for _, arg := range c.Migrate {
		if arg == "" || len(arg) > 200 || strings.ContainsAny(arg, "\r\n\x00") || sensitiveFlow(arg) {
			return errors.New("The migration command has an empty, multi-line or secret argument.")
		}
	}
	return nil
}
func flowProduction(env string) bool {
	return env == "prod" || env == "live" || strings.HasPrefix(env, "production")
}

func shipAppName(name, id string) string {
	slug := strings.Trim(shipSlug.ReplaceAllString(strings.ToLower(path.Base(strings.TrimSuffix(name, ".zip"))), "-"), "-")
	if len(slug) > 24 {
		slug = strings.Trim(slug[:24], "-")
	}
	if slug == "" {
		slug = "app"
	}
	return slug + "-" + id[:6]
}
func (d *flowData) shipName() string { return "dd-" + d.App + "-" + d.Config.Environment }

func shipQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

type shipReport map[string]string

// Results use a random prefix per call. Application output can contain any
// text and still cannot imitate a result.
const shipPrelude = `set -u
umask 077
export LC_ALL=C PATH="$PATH:/usr/local/bin:/opt/homebrew/bin:/snap/bin:/usr/sbin"
say() { printf '%s%s=%s\n' "$MARK" "$1" "$2"; }
D=docker
command -v docker >/dev/null 2>&1 || { say error missing; exit 90; }
if ! docker info >/dev/null 2>&1; then
 if sudo -n docker info >/dev/null 2>&1; then D="sudo -n docker"; else say error daemon; exit 90; fi
fi
dir="$HOME/.drydock/apps/$NAME"
state() { $D inspect --format '{{.State.Status}} {{.RestartCount}}' "$1" 2>/dev/null; }
probe() {
 if command -v curl >/dev/null 2>&1; then curl --noproxy '*' -s -o /dev/null -m 5 -w '%{http_code}' "http://127.0.0.1:$1$2" 2>/dev/null
 elif command -v python3 >/dev/null 2>&1; then python3 - "$1" "$2" <<'PY' 2>/dev/null
import http.client,sys
c=http.client.HTTPConnection("127.0.0.1",int(sys.argv[1]),timeout=5)
c.request("GET",sys.argv[2]);print(c.getresponse().status,end="")
PY
 else wget -q -O /dev/null -T 5 "http://127.0.0.1:$1$2" >/dev/null 2>&1 && printf 200 || printf 000; fi
}
# Without a health path, any answer below 500 shows that the server is up.
good() { case "$1" in 2??|3??) return 0;; 4??) [ -z "$HEALTH" ];; *) return 1;; esac; }
# Wait for a healthy response. Stop early when the container has exited.
healthy() {
 n=0; code=000; refused=0
 while [ $n -lt "$3" ]; do
  set -- "$1" "$2" "$3" $(state "$1")
  case "${4:-gone}" in running|created) ;; *) code=exited; return 1;; esac
  [ "${5:-0}" -gt 2 ] 2>/dev/null && { code=restarting; return 1; }
  if [ "$KIND" = worker ]; then
   [ $n -ge 10 ] && [ "${5:-0}" = 0 ] && { code=running; return 0; }
  else
   code=$(probe "$2" "${HEALTH:-/}"); good "${code:-000}" && return 0
   # A steady 4xx is an answer, not a slow start.
   case "$code" in 4??) refused=$((refused+1)); [ $refused -ge 15 ] && return 1;; esac
  fi
  n=$((n+1)); sleep 1
 done
 return 1
}
`

func (w *flowWork) shipExec(ctx context.Context, script string, stdin io.Reader, onLine func(string)) (shipReport, error) {
	report, _, err := w.shipRun(ctx, script, stdin, onLine, nil)
	return report, err
}

func (w *flowWork) shipCommand(ctx context.Context, script string) (*exec.Cmd, string, error) {
	mark := "::" + flowID() + " "
	c, r := w.Config, w.Recipe
	kind, health, port := "service", c.Health, 0
	if r != nil {
		kind, health, port = r.Kind, r.Health, r.Port
	}
	vars := [][2]string{{"MARK", mark}, {"NAME", w.shipName()}, {"RUN", w.Run}, {"KIND", kind}, {"HEALTH", health}, {"PORT_IN", strconv.Itoa(port)}, {"IMAGE", w.Image}, {"SERVICES", strings.Join(c.Services, " ")}}
	var head strings.Builder
	for _, v := range vars {
		head.WriteString(v[0] + "=" + shipQuote(v[1]) + "\n")
	}
	full := head.String() + shipPrelude + script
	var cmd *exec.Cmd
	switch {
	case w.Target.Target == "local":
		cmd = exec.CommandContext(ctx, "/bin/sh", "-c", full)
		for _, k := range []string{"HOME", "DOCKER_HOST", "DOCKER_CONFIG", "XDG_RUNTIME_DIR", "TMPDIR"} {
			if v := os.Getenv(k); v != "" {
				cmd.Env = append(cmd.Env, k+"="+v)
			}
		}
		cmd.Env = append(cmd.Env, "PATH=/usr/bin:/bin:/usr/sbin:/sbin:/opt/homebrew/bin:/usr/local/bin")
	case isSSHTarget(w.Target.Target):
		profile, err := flowProfile(w.Target)
		if err != nil {
			return nil, "", errors.New("The saved SSH profile changed. Reconnect the server before continuing.")
		}
		args := append([]string{"-o", "ServerAliveInterval=15", "-o", "ServerAliveCountMax=8"}, profile.args()...)
		cmd = exec.CommandContext(ctx, "/usr/bin/ssh", append(args, "exec /bin/sh -c "+shipQuote(full))...)
		cmd.Env = append(os.Environ(), "LC_ALL=C")
	default:
		return nil, "", errors.New("Choose this computer or a Linux server.")
	}
	return cmd, mark, nil
}

var errShipLost = errors.New("The connection ended before the result arrived.")

func (w *flowWork) shipRun(ctx context.Context, script string, stdin io.Reader, onLine func(string), binary io.Writer) (shipReport, int, error) {
	cmd, mark, err := w.shipCommand(ctx, script)
	if err != nil {
		return nil, -1, err
	}
	cmd.Stdin = stdin
	cmd.WaitDelay = 5 * time.Second
	report := shipReport{}
	pr, pw := io.Pipe()
	if binary != nil {
		cmd.Stdout, cmd.Stderr = binary, pw
	} else {
		cmd.Stdout, cmd.Stderr = pw, pw
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		scan := bufio.NewReaderSize(pr, 64<<10)
		for {
			line, err := scan.ReadString('\n')
			line = strings.TrimRight(line, "\r\n")
			if i := strings.LastIndexByte(line, '\r'); i >= 0 {
				line = line[i+1:]
			}
			if v, ok := strings.CutPrefix(line, mark); ok {
				key, value, _ := strings.Cut(v, "=")
				report[key] = value
			} else if strings.TrimSpace(line) != "" && onLine != nil {
				onLine(flowClip(cleanTerminalLine(line), 600))
			}
			if err != nil {
				return
			}
		}
	}()
	err = cmd.Run()
	pw.Close()
	<-done
	if ctx.Err() != nil {
		return report, -1, ctx.Err()
	}
	code := 0
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		code = exit.ExitCode()
	} else if err != nil {
		return report, -1, errShipLost
	}
	if code == 255 && w.Target.Target != "local" {
		return report, code, errShipLost
	}
	switch report["error"] {
	case "missing":
		return report, code, errors.New("Docker is not installed on this machine.")
	case "daemon":
		return report, code, errors.New("Docker is installed, but this account cannot use it. Start Docker, or allow this account to use Docker or passwordless sudo.")
	}
	return report, code, nil
}

// Collect output into small batches. Each update rewrites the project file, so
// a chatty build must not trigger one write per line.
type shipLog struct {
	sync.Mutex
	w       *flowWork
	tool    string
	pending []string
	full    bytes.Buffer
	stop    chan struct{}
	done    chan struct{}
}

func (w *flowWork) shipLogger(tool string) *shipLog {
	l := &shipLog{w: w, tool: tool, stop: make(chan struct{}), done: make(chan struct{})}
	go func() {
		defer close(l.done)
		tick := time.NewTicker(700 * time.Millisecond)
		defer tick.Stop()
		for {
			select {
			case <-tick.C:
				l.flush()
			case <-l.stop:
				l.flush()
				return
			}
		}
	}()
	return l
}

// BuildKit repeats step numbers and timings on every line, and some package
// managers warn about running as root, which is normal inside a build.
var shipNoise = regexp.MustCompile(`^#[0-9]+ (?:[0-9]+\.[0-9]+ ?|sha256:|resolving|transferring|extracting|exporting |naming to|unpacking|DONE|CACHED)`)
var shipStamp = regexp.MustCompile(`^(?:#[0-9]+ )?(?:[0-9]+\.[0-9]{2,3} ?)?`)
var shipSkip = regexp.MustCompile(`(?i)running pip as the 'root' user|^\s*$|━━━|notice\] a new release of pip|update-notifier|^sha256:|^extracting|^resolve `)

func shipTidy(s string) string {
	noisy := shipNoise.MatchString(s)
	s = shipStamp.ReplaceAllString(s, "")
	if shipSkip.MatchString(s) || noisy && (strings.HasPrefix(s, "DONE") || strings.HasPrefix(s, "transferring") || strings.HasPrefix(s, "exporting") || strings.HasPrefix(s, "unpacking") || strings.HasPrefix(s, "naming to") || strings.HasPrefix(s, "CACHED")) {
		return ""
	}
	return s
}

func (l *shipLog) line(s string) {
	s = shipTidy(s)
	if s == "" {
		return
	}
	if sensitiveFlow(s) {
		s = "[Sensitive output omitted]"
	}
	l.Lock()
	defer l.Unlock()
	if l.full.Len() < 4<<20 {
		l.full.WriteString(s + "\n")
	}
	l.pending = append(l.pending, s)
}
func (l *shipLog) flush() {
	l.Lock()
	lines := l.pending
	l.pending = nil
	l.Unlock()
	if len(lines) == 0 {
		return
	}
	skipped := 0
	for len(lines) > 14 {
		lines = lines[1:]
		skipped++
	}
	for i := range lines {
		lines[i] = flowClip(lines[i], 160)
	}
	text := strings.Join(lines, "\n")
	if skipped > 0 {
		text = fmt.Sprintf("… %d earlier lines are in the full log\n", skipped) + text
	}
	l.w.log("output", l.tool, text)
}
func (l *shipLog) close(name string) {
	close(l.stop)
	<-l.done
	_ = writeFlow(l.w.project.dir, "runs/"+l.w.Run+"/"+name+".log", l.full.Bytes())
}
func (l *shipLog) tail(n int) string {
	l.Lock()
	defer l.Unlock()
	lines := strings.Split(strings.TrimSpace(l.full.String()), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n")
}

// Keep the evidence a model needs to explain a failure and propose a fix.
func (w *flowWork) shipFailure(l *shipLog) {
	w.project.Lock()
	defer w.project.Unlock()
	if w.project.Run == w.Run {
		w.project.Failure = &flowFailure{Step: w.step, Log: flowClip(safeFlowText(l.tail(60)), 6000), At: time.Now().UTC(), Version: w.Version}
	}
}

type flowFailure struct {
	Step, Log string
	At        time.Time
	Version   int
}

var shipWithhold = regexp.MustCompile(`(?i)(^|/)(\.git|\.ssh|\.aws|\.drydock)(/|$)|\.(pem|p12|pfx|key|jks|keystore|kdbx|tfstate|tfvars)$|(^|/)(id_rsa|id_ed25519|\.netrc)$`)

func shipWithheld(name string) bool {
	base := strings.ToLower(path.Base(name))
	return shipWithhold.MatchString(name) || strings.HasPrefix(base, ".env") && !isEnvExample(base)
}

// Pack from the pinned archive. Extracted files have no executable bits, and
// wrappers such as mvnw or an entrypoint script need them.
func (w *flowWork) shipArchive(out io.Writer) (files int, withheld []string, err error) {
	raw, err := readFlow(w.project.dir, "source/"+w.Snapshot+"/repository.zip", maxProjectZIP)
	if err != nil {
		return 0, nil, errChanged
	}
	z, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		return 0, nil, errChanged
	}
	known := map[string]string{}
	for _, f := range w.Files {
		known[f.Path] = f.Hash
	}
	gz := gzip.NewWriter(out)
	t := tar.NewWriter(gz)
	add := func(name string, mode int64, data []byte) error {
		if err := t.WriteHeader(&tar.Header{Name: name, Mode: mode, Size: int64(len(data)), Typeflag: tar.TypeReg, Format: tar.FormatPAX}); err != nil {
			return err
		}
		_, err := t.Write(data)
		return err
	}
	prefix := ""
	if w.Recipe.Context != "." && w.Recipe.Context != "" {
		prefix = w.Recipe.Context + "/"
	}
	for _, f := range z.File {
		name, ok := strings.CutPrefix(strings.TrimSuffix(f.Name, "/"), w.SourcePrefix)
		if !ok || f.FileInfo().IsDir() || !strings.HasPrefix(name, prefix) {
			continue
		}
		rel := strings.TrimPrefix(name, prefix)
		if shipWithheld(name) {
			withheld = append(withheld, name)
			continue
		}
		r, e := f.Open()
		if e != nil {
			return 0, nil, errChanged
		}
		data, e := io.ReadAll(io.LimitReader(r, maxExpandedProject))
		r.Close()
		if e != nil {
			return 0, nil, errChanged
		}
		if f.Mode()&os.ModeSymlink != 0 {
			link := string(data)
			if joined := path.Join(path.Dir(rel), link); path.IsAbs(link) || strings.HasPrefix(joined, "..") || !flowValidPath(joined) {
				continue
			}
			if e = t.WriteHeader(&tar.Header{Name: "ctx/" + rel, Linkname: link, Mode: 0777, Typeflag: tar.TypeSymlink}); e != nil {
				return 0, nil, e
			}
			continue
		}
		hash, listed := known[name]
		if !listed {
			continue
		}
		if digestString(string(data)) != hash {
			return 0, nil, errChanged
		}
		mode := int64(0644)
		if f.Mode()&0111 != 0 || bytes.HasPrefix(data, []byte("#!")) {
			mode = 0755
		}
		files++
		if e = add("ctx/"+rel, mode, data); e != nil {
			return 0, nil, e
		}
	}
	if files == 0 {
		return 0, nil, errors.New("The selected application folder has no files to build.")
	}
	for _, name := range sortedKeys(w.Recipe.Files) {
		if err = add("ctx/"+name, 0644, []byte(w.Recipe.Files[name])); err != nil {
			return 0, nil, err
		}
	}
	if w.Recipe.Dockerfile != "" {
		if err = add("Dockerfile", 0644, []byte(w.Recipe.Dockerfile)); err != nil {
			return 0, nil, err
		}
	}
	if err = t.Close(); err == nil {
		err = gz.Close()
	}
	return files, withheld, err
}

func (w *flowWork) shipWhere() string {
	if w.Target.Target == "local" {
		return "this computer"
	}
	if profile, err := flowProfile(w.Target); err == nil {
		return profile.User + "@" + profile.label()
	}
	return "the selected server"
}

func (w *flowWork) ship(ctx context.Context) flowOutcome {
	if w.Recipe == nil {
		return flowBlocked(errNoRecipe.Error())
	}
	switch w.step {
	case "build":
		return w.shipBuild(ctx)
	case "rehearsal":
		return w.shipRehearse(ctx)
	case "release":
		return w.shipRelease(ctx)
	case "monitor":
		return w.shipWatch(ctx)
	case "logs":
		return w.shipLogs(ctx)
	}
	return flowBlocked("This step is not part of the container workflow.")
}

func shipBytes(n int64) string {
	if n < 1<<20 {
		return fmt.Sprintf("%d KiB", max(1, n>>10))
	}
	return fmt.Sprintf("%.1f MiB", float64(n)/(1<<20))
}

func (w *flowWork) shipBuild(ctx context.Context) flowOutcome {
	r := w.Recipe
	var pack bytes.Buffer
	files, withheld, err := w.shipArchive(&pack)
	if err != nil {
		return flowBlocked(err.Error())
	}
	tag := w.shipName() + ":" + w.Run[:12]
	binding := digestString(string(prettyFlow(r)) + digestString(pack.String()) + w.shipName())
	if w.ticket == nil {
		w.log("command", "docker", "docker info")
		report, err := w.shipExec(ctx, `say id "$($D info --format '{{.ID}}')"
say version "$($D version --format '{{.Server.Version}}')"
say free "$(df -Pk "$HOME" | awk 'END {print $4}')"
`, nil, nil)
		if err != nil {
			return flowBlocked(err.Error())
		}
		if report["version"] == "" {
			return flowBlocked("Docker did not report its version. Check the Docker service on this machine.")
		}
		w.log("result", "docker", "Docker "+report["version"]+" is ready.")
		if free, _ := strconv.ParseInt(report["free"], 10, 64); free > 0 && free < 2<<20 {
			return flowBlocked("Less than 2 GiB of disk space is free on this machine. Free some space before building.")
		}
		recipe := map[string]string{"repository": "the repository's " + r.File, "generated": "a Dockerfile written for " + shipLanguage(w.Config.Build), "custom": "the Dockerfile from this workflow"}[r.Origin]
		detail := fmt.Sprintf("Build %s on %s from %s.\n%d files · %s · revision %s", tag, w.shipWhere(), recipe, files, shipBytes(int64(pack.Len())), w.Revision[:12])
		if len(withheld) > 0 {
			detail += "\nLeft out because they can hold credentials: " + strings.Join(withheld[:min(4, len(withheld))], ", ")
			if len(withheld) > 4 {
				detail += fmt.Sprintf(" and %d more", len(withheld)-4)
			}
		}
		for _, note := range r.Notes {
			detail += "\n" + note
		}
		detail += "\nThe build runs the project's own code inside Docker. Nothing is released."
		return flowApproval("Build the application", detail, flowTicket{token: report["id"], binding: binding}, time.Now().Add(15*time.Minute))
	}
	if w.ticket.binding != binding {
		return flowBlocked(errChanged.Error())
	}
	file := "ctx/" + r.File
	if r.Dockerfile != "" {
		file = "Dockerfile"
	}
	args := ""
	for _, k := range sortedKeys(w.Config.Env) {
		if shipBuildEnv.MatchString(k) {
			args += " --build-arg " + shipQuote(k+"="+w.Config.Env[k])
		}
	}
	l := w.shipLogger("docker")
	w.log("command", "docker", "docker build -t "+tag+" -f "+r.File+" "+r.Context)
	report, code, err := w.shipRun(ctx, `[ "$($D info --format '{{.ID}}')" = `+shipQuote(w.ticket.token)+` ] || { say error changed; exit 91; }
src="$dir/src-$RUN"; rm -rf "$src"; mkdir -p "$src" || exit 92
trap 'rm -rf "$src"' EXIT
# The folder above stays private. Inside it, apps that run as another user must
# be able to read their own files.
(umask 022; tar -xzf - -C "$src") || { say error unpack; exit 92; }
P=""; $D buildx version >/dev/null 2>&1 && P="--progress=plain"
$D build $P --label io.drydock.app="$NAME" --label io.drydock.run="$RUN"`+args+` -t `+shipQuote(tag)+` -f "$src"/`+shipQuote(file)+` "$src/ctx" 2>&1
code=$?
say code $code
[ $code = 0 ] || exit 93
say image "$($D image inspect --format '{{.Id}}' `+shipQuote(tag)+`)"
say size "$($D image inspect --format '{{.Size}}' `+shipQuote(tag)+`)"
say ports "$($D image inspect --format '{{range $p, $_ := .Config.ExposedPorts}}{{$p}} {{end}}' `+shipQuote(tag)+` 2>/dev/null)"
`, &pack, l.line, nil)
	l.close("build")
	if err != nil {
		if errors.Is(err, errShipLost) || ctx.Err() != nil {
			// A lost build changes nothing that serves traffic.
			return flowBlocked("The build was interrupted. Nothing was released. Check the connection and build again.")
		}
		return flowBlocked(err.Error())
	}
	if report["error"] == "changed" {
		return flowBlocked("Docker on this machine changed after the review. Review the build again.")
	}
	if code != 0 || !agentBatchImageID.MatchString(report["image"]) {
		w.shipFailure(l)
		return flowBlocked("The build failed. " + shipBuildHint(l.tail(120)) + " Nothing was released.")
	}
	size, _ := strconv.ParseInt(report["size"], 10, 64)
	w.Image = report["image"]
	if r.Kind == "artifact" {
		return w.shipArtifacts(ctx, tag)
	}
	detail := "Built " + tag + " · " + shipBytes(size) + " · " + report["image"][:19]
	if r.Origin == "repository" && w.Config.Port == 0 && report["ports"] != "" {
		// Prefer what the image declares over a guess from source text.
		first, _, _ := strings.Cut(strings.Fields(report["ports"])[0], "/")
		if port, e := strconv.Atoi(first); e == nil && port != r.Port && !slices.Contains(strings.Fields(strings.ReplaceAll(report["ports"], "/tcp", "")), strconv.Itoa(r.Port)) {
			return flowOutcome{state: "verified", detail: detail + " · port " + first, image: report["image"], port: port}
		}
	}
	return flowOutcome{state: "verified", detail: detail, image: report["image"]}
}

var shipHints = []struct {
	match *regexp.Regexp
	text  string
}{
	{regexp.MustCompile(`(?i)no space left on device`), "The server ran out of disk space."},
	{regexp.MustCompile(`(?i)port is already allocated|address already in use`), "The server port is used by another program. Choose a different server port in Workflow settings."},
	{regexp.MustCompile(`(?i)toomanyrequests|pull rate limit`), "Docker Hub is limiting downloads from this server. Wait, or sign in to a registry on the server."},
	{regexp.MustCompile(`(?i)failed to resolve|manifest unknown|pull access denied|failed to do request`), "A base image could not be downloaded."},
	{regexp.MustCompile(`(?i)npm ci. can only install|lock ?file.*(out of date|not up to date|out of sync)|frozen-lockfile`), "The lockfile does not match package.json."},
	{regexp.MustCompile(`(?i)\bsignal: killed|exit code: 137|out of memory|heap out of memory`), "The build ran out of memory on this server."},
	{regexp.MustCompile(`(?i)COPY failed|failed to compute cache key|not found: not found`), "The Dockerfile copies a file that is not in the build folder."},
	{regexp.MustCompile(`(?i)could not find a version|no matching distribution|unsupported engine|requires a different python|toolchain not available|go\.mod requires go`), "A dependency needs a different language version."},
	{regexp.MustCompile(`(?i)ETIMEDOUT|EAI_AGAIN|could not resolve host|temporary failure in name resolution|connection timed out`), "The server could not download a dependency. Check its internet access."},
}

func shipBuildHint(log string) string {
	for _, h := range shipHints {
		if h.match.MatchString(log) {
			return h.text
		}
	}
	if line := shipErrorLine(log); line != "" {
		return "The log says: " + strings.TrimRight(line, ". ") + "."
	}
	return "Read the last lines of the log, or ask what went wrong."
}

var shipErrorWord = regexp.MustCompile(`(?i)\b(error|fatal|failed|exception|cannot|not found|no such|undefined|unresolved)\b`)
var shipErrorNoise = regexp.MustCompile(`(?i)complete log of this run|failed to (build|solve)|did not complete successfully|^npm (error|err!) (code|errno|syscall|path)|^\s*(at |File ")|deprecat|0 errors|^>>>|npm (warn|notice)`)

// Quote the first line that names the cause. The end of a log is usually the
// build tool repeating that something failed.
func shipErrorLine(log string) string {
	for _, line := range strings.Split(log, "\n") {
		line = strings.TrimSpace(line)
		if len(line) > 8 && shipErrorWord.MatchString(line) && !shipErrorNoise.MatchString(line) && !sensitiveFlow(line) {
			return flowClip(line, 220)
		}
	}
	return ""
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

// Copy build outputs back to the project. Desktop apps, command-line tools and
// libraries end here because they have no server to release to.
func (w *flowWork) shipArtifacts(ctx context.Context, tag string) flowOutcome {
	out := w.Recipe.Output
	if out == "" {
		out = "dist"
	}
	if !strings.HasPrefix(out, "/") {
		out = "/app/" + out
	}
	w.log("command", "docker", "docker cp "+tag+":"+out+" → runs/"+w.Run+"/artifacts.tar.gz")
	data := &flowLimited{max: 512 << 20}
	_, code, err := w.shipRun(ctx, `c=$($D create `+shipQuote(tag)+` true) || exit 94
trap '$D rm -f "$c" >/dev/null 2>&1' EXIT
$D cp "$c":`+shipQuote(out)+` - | gzip -c
`, nil, func(s string) { w.log("output", "docker", s) }, data)
	if err != nil {
		return flowBlocked("Could not copy the build output. " + err.Error())
	}
	names, sum, e := inspectShipArtifacts(data.data.Bytes())
	if code != 0 || e != nil || len(names) == 0 {
		return flowBlocked("The build finished, but " + out + " has no files. Set Build output to the folder the build writes to.")
	}
	if writeFlow(w.project.dir, "runs/"+w.Run+"/artifacts.tar.gz", data.data.Bytes()) != nil {
		return flowBlocked("Could not save the build output on this computer.")
	}
	return flowOutcome{state: "verified", image: w.Image, artifacts: names,
		detail: fmt.Sprintf("Built %d %s · %s · sha256:%s", len(names), map[bool]string{true: "file", false: "files"}[len(names) == 1], shipBytes(int64(data.data.Len())), sum[:12])}
}
func inspectShipArtifacts(raw []byte) ([]string, string, error) {
	gz, err := gzip.NewReader(bytes.NewReader(raw))
	if err != nil {
		return nil, "", err
	}
	t := tar.NewReader(gz)
	var names []string
	for {
		h, err := t.Next()
		if err == io.EOF {
			return names, digestString(string(raw)), nil
		}
		if err != nil {
			return nil, "", err
		}
		if h.Typeflag == tar.TypeReg && len(names) < 200 {
			names = append(names, h.Name+" · "+shipBytes(h.Size))
		}
	}
}

// ---- environment ----

func (w *flowWork) shipSecretNames() []string {
	names := slices.Clone(w.SecretNames)
	for k := range w.Config.Bindings {
		names = append(names, k)
	}
	slices.Sort(names)
	return slices.Compact(names)
}

// Values travel over the SSH channel's input, never in a command line, a log,
// a project file or a model request. The server keeps them in a private file.
func (w *flowWork) shipEnvironment() (input string, missing []string) {
	var b strings.Builder
	values := w.project.server.secrets.values(w.ID, w.Config.Environment)
	for _, k := range sortedKeys(w.Config.Env) {
		b.WriteString(k + "=" + w.Config.Env[k] + "\n")
	}
	if w.Recipe.Port > 0 && w.Config.Env["PORT"] == "" {
		b.WriteString("PORT=" + strconv.Itoa(w.Recipe.Port) + "\n")
	}
	if hosts := w.shipHosts(); hosts != "" {
		b.WriteString("DRYDOCK_HOSTS=" + hosts + "\n")
	}
	for _, k := range w.shipSecretNames() {
		if v, ok := values[k]; ok {
			b.WriteString(k + "=" + v + "\n")
		} else {
			missing = append(missing, k)
		}
	}
	return b.String(), missing
}

// Frameworks that check the Host header need the published address.
func (w *flowWork) shipHosts() string {
	if w.Config.Domain != "" {
		return w.Config.Domain
	}
	if w.Config.Expose == "public" && isSSHTarget(w.Target.Target) {
		if profile, err := flowProfile(w.Target); err == nil {
			return profile.Host
		}
	}
	return ""
}

const shipServicesScript = `mkdir -p "$dir" && chmod 700 "$HOME/.drydock" "$dir" || { say error write; exit 95; }
$D network inspect "$NAME" >/dev/null 2>&1 || $D network create --label io.drydock.app="$NAME" "$NAME" 2>&1 >/dev/null || { say error network; exit 95; }
touch "$dir/services.env"
svc() { # name image volume-path env...
 s="$NAME-$1"; i="$2"; v="$3"; shift 3
 if [ -z "$($D ps -aq --filter "name=^$s$")" ]; then
  echo "Start $s"
  $D run -d --name "$s" --label io.drydock.app="$NAME" --label io.drydock.role=service --network "$NAME" --restart unless-stopped --log-driver json-file --log-opt max-size=10m --log-opt max-file=2 -v "$s-data:$v" "$@" "$i" 2>&1 || return 1
 else $D start "$s" >/dev/null || return 1; fi
}
ready() { n=0; while [ $n -lt 60 ]; do "$@" >/dev/null 2>&1 && return 0; n=$((n+1)); sleep 1; done; return 1; }
pw() { od -An -N18 -tx1 /dev/urandom | tr -d ' \n'; }
have() { grep -q "^$1=" "$dir/services.env"; }
for s in $SERVICES; do
 case "$s" in
 postgres)
  have PGPASSWORD || { p=$(pw); h="$NAME-postgres"; printf 'DATABASE_URL=postgresql://app:%s@%s:5432/app\nPOSTGRES_URL=postgresql://app:%s@%s:5432/app\nPGHOST=%s\nPGPORT=5432\nPGUSER=app\nPGPASSWORD=%s\nPGDATABASE=app\nPOSTGRES_HOST=%s\nPOSTGRES_PORT=5432\nPOSTGRES_USER=app\nPOSTGRES_PASSWORD=%s\nPOSTGRES_DB=app\nDB_HOST=%s\nDB_PORT=5432\nDB_USER=app\nDB_USERNAME=app\nDB_PASSWORD=%s\nDB_NAME=app\nDB_DATABASE=app\n' "$p" "$h" "$p" "$h" "$h" "$p" "$h" "$p" "$h" "$p" >> "$dir/services.env"; }
  svc postgres postgres:17-alpine /var/lib/postgresql/data --env-file "$dir/services.env" || { say error service; exit 96; }
  ready $D exec "$NAME-postgres" pg_isready -U app -d app || { say error service; exit 96; } ;;
 mysql)
  have MYSQL_PASSWORD || { p=$(pw); h="$NAME-mysql"; printf 'MYSQL_HOST=%s\nMYSQL_PORT=3306\nMYSQL_USER=app\nMYSQL_PASSWORD=%s\nMYSQL_DATABASE=app\nMYSQL_URL=mysql://app:%s@%s:3306/app\nMYSQL_ROOT_PASSWORD=%s\n' "$h" "$p" "$p" "$h" "$(pw)" >> "$dir/services.env"
   have DATABASE_URL || printf 'DATABASE_URL=mysql://app:%s@%s:3306/app\nDB_HOST=%s\nDB_PORT=3306\nDB_USER=app\nDB_USERNAME=app\nDB_PASSWORD=%s\nDB_NAME=app\nDB_DATABASE=app\n' "$p" "$h" "$h" "$p" >> "$dir/services.env"; }
  svc mysql mysql:8.4 /var/lib/mysql --env-file "$dir/services.env" || { say error service; exit 96; }
  ready $D exec "$NAME-mysql" sh -c 'mysqladmin ping -h 127.0.0.1 -uapp -p"$MYSQL_PASSWORD"' || { say error service; exit 96; } ;;
 redis)
  have REDIS_URL || { h="$NAME-redis"; printf 'REDIS_URL=redis://%s:6379\nREDIS_HOST=%s\nREDIS_PORT=6379\n' "$h" "$h" >> "$dir/services.env"; }
  svc redis redis:8-alpine /data || { say error service; exit 96; }
  ready $D exec "$NAME-redis" redis-cli ping || { say error service; exit 96; } ;;
 mongodb)
  have MONGO_URL || { h="$NAME-mongodb"; printf 'MONGO_URL=mongodb://%s:27017/app\nMONGODB_URI=mongodb://%s:27017/app\nMONGO_HOST=%s\n' "$h" "$h" "$h" >> "$dir/services.env"; }
  svc mongodb mongo:8 /data/db || { say error service; exit 96; }
  ready $D exec "$NAME-mongodb" mongosh --quiet --eval 'db.runCommand({ping:1})' || { say error service; exit 96; } ;;
 esac
done
`

// Merge order: managed services, plain settings, then private values. A value
// that is not in memory is reused from the file kept on the server.
const shipEnvScript = `cat > "$dir/env.in" || { say error write; exit 95; }
{ grep -v '^MYSQL_ROOT_PASSWORD=' "$dir/services.env"; cat "$dir/env.in"; } > "$dir/env.next"
for k in $KEEP; do
 line=$(grep -h "^$k=" "$dir/env" 2>/dev/null | tail -n 1)
 [ -n "$line" ] || { say missing "$k"; rm -f "$dir/env.in" "$dir/env.next"; exit 97; }
 printf '%s\n' "$line" >> "$dir/env.next"
done
rm -f "$dir/env.in"
`
const shipRunFlags = `--label io.drydock.app="$NAME" --label io.drydock.run="$RUN" --network "$NAME" --env-file "$dir/env.next" --init --pids-limit 2048 --security-opt no-new-privileges --log-driver json-file --log-opt max-size=10m --log-opt max-file=5`

func (w *flowWork) shipCheckSecrets(ctx context.Context, missing []string) (string, error) {
	if len(missing) == 0 {
		return "", nil
	}
	script := "for k in " + strings.Join(missing, " ") + "; do grep -q \"^$k=\" \"$dir/env\" 2>/dev/null || lost=\"${lost:-} $k\"; done; say lost \"${lost:-}\"\n"
	report, err := w.shipExec(ctx, script, nil, nil)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(report["lost"]), nil
}

func (w *flowWork) shipRehearse(ctx context.Context) flowOutcome {
	r := w.Recipe
	if r.Kind == "artifact" {
		return flowDone("The build output is ready. This kind of project has no service to rehearse.")
	}
	if !agentBatchImageID.MatchString(w.Image) {
		return flowBlocked("Build the application first.")
	}
	env, missing := w.shipEnvironment()
	if needs := w.openNeeds(); len(needs) > 0 {
		return shipAsk(needs)
	}
	if w.ticket == nil {
		lost, err := w.shipCheckSecrets(ctx, missing)
		if err != nil {
			return flowBlocked(err.Error())
		}
		if lost != "" {
			return flowBlocked("Add values for " + strings.Join(strings.Fields(lost), ", ") + " in Secret values, then continue.")
		}
		detail := "Start a temporary copy on " + w.shipWhere() + " and "
		switch r.Kind {
		case "worker":
			detail += "check that it keeps running for 10 seconds."
		case "job":
			detail += "run it once. It must exit successfully."
		default:
			detail += "check " + firstOf(r.Health, "/") + " on port " + strconv.Itoa(r.Port) + "."
		}
		if len(w.Config.Services) > 0 {
			detail += "\nCreate or reuse on the server: " + strings.Join(w.Config.Services, ", ") + ". Data is kept in Docker volumes."
		}
		if names := w.shipSecretNames(); len(names) > 0 {
			detail += "\nUses your saved values: " + strings.Join(names, ", ") + ". Any outside service they point to is reachable from this copy."
		}
		if len(r.Migrate) > 0 {
			if w.shipIsolated() {
				detail += "\nTests migrations on temporary data: " + strings.Join(r.Migrate, " ")
			} else {
				detail += "\nMigrations are not tested, because they would change your outside database."
			}
		}
		detail += "\nThe temporary copy is removed afterwards. Live traffic is not affected."
		return flowApproval("Rehearse the new version", detail, flowTicket{binding: w.Image}, time.Now().Add(15*time.Minute))
	}
	if w.ticket.binding != w.Image {
		return flowBlocked(errChanged.Error())
	}
	l := w.shipLogger("docker")
	defer func() { l.close("rehearsal") }()
	w.log("command", "docker", "docker run --rm --name "+w.shipName()+"-rehearsal "+w.Image[:19])
	volumes, drop := "", ""
	for _, v := range r.Volumes {
		name := `"$NAME"-rehearsal` + shipVolume(v)
		volumes += " -v " + name + ":" + shipQuote(v)
		drop += "$D volume rm -f " + name + " >/dev/null 2>&1\n"
	}
	run := `T="$NAME-rehearsal"
$D rm -f "$T" >/dev/null 2>&1
` + drop + shipRehearsalData
	if len(r.Migrate) > 0 && w.shipIsolated() {
		run += `echo "Test migrations on temporary data"
$D run --rm --name "$T-migrate" ` + shipRunFlags + volumes + ` "$IMAGE" ` + shipArgs(r.Migrate) + ` 2>&1 || { ` + strings.ReplaceAll(drop, "\n", "; ") + `rm -f "$dir/env.next"; say error migrate; exit 99; }
`
	}
	if r.Kind == "job" {
		run += `$D run --name "$T" ` + shipRunFlags + volumes + ` "$IMAGE" 2>&1; code=$?
$D rm -f "$T" >/dev/null 2>&1; rm -f "$dir/env.next"
say code "$code"; [ "$code" = 0 ] && say ok 1
`
	} else {
		publish := `-p "127.0.0.1::$PORT_IN"`
		if r.Kind == "worker" {
			publish = ""
		}
		run += `$D run -d --name "$T" ` + publish + ` ` + shipRunFlags + volumes + ` "$IMAGE" 2>&1 || { $D rm -f "$T" >/dev/null 2>&1; say error start; exit 98; }
hp=0; [ "$KIND" = worker ] || hp=$($D port "$T" "$PORT_IN/tcp" 2>/dev/null | head -n 1 | sed 's/.*://')
if healthy "$T" "${hp:-0}" 120; then say ok 1; fi
say code "$code"
$D logs --tail 40 "$T" 2>&1
$D rm -f "$T" >/dev/null 2>&1; rm -f "$dir/env.next"
[ -z "$($D ps -aq --filter "name=^$T$")" ] && say clean 1
`
	}
	run += drop
	report, _, err := w.shipRun(ctx, "KEEP="+shipQuote(strings.Join(missing, " "))+"\n"+shipServicesScript+shipEnvScript+run, strings.NewReader(env), l.line, nil)
	if err != nil {
		return flowBlocked("The rehearsal was interrupted. The live version was not touched. " + err.Error())
	}
	if report["ok"] == "1" {
		what := "HTTP " + report["code"] + " from " + firstOf(r.Health, "/")
		if r.Kind == "worker" {
			what = "It stayed running without restarts"
		} else if r.Kind == "job" {
			what = "It exited successfully"
		}
		return flowDone("Rehearsal passed. " + what + ". The temporary copy was removed.")
	}
	w.shipFailure(l)
	return flowBlocked(shipStartHint(report, r, l.tail(60)) + " The live version was not touched.")
}

// Name exactly what is missing and where the code reads it.
func shipAsk(needs []flowNeed) flowOutcome {
	names := make([]string, len(needs))
	for i, n := range needs {
		names[i] = n.Name
	}
	return flowOutcome{state: "blocked", needs: true, detail: fmt.Sprintf("Your app needs %d setting%s before it can start: %s. It reads %s in %s. Enter the values to continue.", len(needs), map[bool]string{true: "", false: "s"}[len(needs) == 1], strings.Join(names, ", "), map[bool]string{true: "it", false: "them"}[len(needs) == 1], needs[0].File)}
}
func shipVolume(p string) string {
	return "-vol-" + strings.Trim(shipSlug.ReplaceAllString(strings.ToLower(p), "-"), "-")
}
func shipArgs(args []string) string {
	quoted := make([]string, len(args))
	for i, a := range args {
		quoted[i] = shipQuote(a)
	}
	return strings.Join(quoted, " ")
}

var shipDataName = regexp.MustCompile(`(?i)(database|^db_|_db_|mysql|postgres|^pg|mongo|dsn|sqlalchemy)`)

// A rehearsal must never change live data. Managed databases and volumes get
// temporary copies of their names. An outside database cannot be isolated.
func (w *flowWork) shipIsolated() bool {
	return !slices.ContainsFunc(w.shipSecretNames(), shipDataName.MatchString)
}

const shipRehearsalData = `for s in $SERVICES; do
 case "$s" in
 postgres) $D exec "$NAME-postgres" psql -q -U app -d app -c 'DROP DATABASE IF EXISTS rehearsal WITH (FORCE)' -c 'CREATE DATABASE rehearsal' 2>&1 || { say error service; exit 96; };;
 mysql) $D exec "$NAME-mysql" sh -c 'mysql -uroot -p"$MYSQL_ROOT_PASSWORD" -e "DROP DATABASE IF EXISTS rehearsal; CREATE DATABASE rehearsal; GRANT ALL ON rehearsal.* TO app"' 2>/dev/null || { say error service; exit 96; };;
 mongodb) $D exec "$NAME-mongodb" mongosh --quiet rehearsal --eval 'db.dropDatabase()' >/dev/null 2>&1;;
 esac
done
sed -e 's#^\(DATABASE_URL=.*@[^/]*-postgres:5432/\)app$#\1rehearsal#' -e 's#^\(POSTGRES_URL=.*/\)app$#\1rehearsal#' -e 's#^\(DATABASE_URL=.*@[^/]*-mysql:3306/\)app$#\1rehearsal#' -e 's#^\(MYSQL_URL=.*/\)app$#\1rehearsal#' -e 's#^\(MONGO[A-Z_]*=mongodb://.*/\)app$#\1rehearsal#' -e 's#^\(REDIS_URL=redis://[^/]*\)$#\1/1#' -e 's#^\(PGDATABASE\)=app$#\1=rehearsal#' -e 's#^\(POSTGRES_DB\)=app$#\1=rehearsal#' -e 's#^\(MYSQL_DATABASE\)=app$#\1=rehearsal#' -e 's#^\(DB_NAME\)=app$#\1=rehearsal#' -e 's#^\(DB_DATABASE\)=app$#\1=rehearsal#' "$dir/env.next" > "$dir/env.tmp" && mv -f "$dir/env.tmp" "$dir/env.next"
`

// shipLanguage is the recipe's name as people write it.
func shipLanguage(build string) string {
	if name, ok := map[string]string{"python": "Python", "node": "Node.js", "go": "Go", "java": "Java", "dotnet": ".NET", "ruby": "Ruby", "php": "PHP", "rust": "Rust", "elixir": "Elixir", "deno": "Deno", "static": "a static site"}[build]; ok {
		return name
	}
	return build
}

func firstOf(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

func shipStartHint(report shipReport, r *flowRecipe, log string) string {
	switch {
	case report["missing"] != "":
		return "The server has no value for " + report["missing"] + ". Add it in Secret values."
	case report["error"] == "network":
		if strings.Contains(log, "address pools") {
			return "Docker on this server has no free network addresses left. Remove networks that nothing uses with docker network prune, then try again."
		}
		return "Docker could not create a network for the app. " + shipBuildHint(log)
	case report["error"] == "write":
		return "The server could not save the app's files. Check its free disk space and the permissions of the .drydock folder."
	case report["error"] == "service":
		return "A managed database or cache did not start. Read its log on the server."
	case report["error"] == "start":
		return "Docker could not start the container. " + shipBuildHint(log)
	case report["error"] == "backup":
		return "The backup of your data failed, so the release stopped. Check the free disk space on the server, then try again."
	case report["error"] == "migrate":
		return "The migration command failed, so the release stopped."
	case report["code"] == "exited" || report["code"] == "restarting":
		text := "The app stopped right after it started."
		if report["code"] == "restarting" {
			text = "The app keeps crashing and restarting."
		}
		if line := shipCrashLine(log); line != "" {
			return text + " The log says: " + strings.TrimRight(line, ". ") + "."
		}
		return text + " Read its last log lines."
	case r.Kind == "job":
		return "The job exited with code " + report["code"] + "."
	case report["code"] == "000" || report["code"] == "":
		return fmt.Sprintf("Nothing answered on port %d. Check that the app listens on 0.0.0.0 and on the port in Workflow settings.", r.Port)
	}
	return fmt.Sprintf("%s returned HTTP %s. Set the right health path in Workflow settings, or fix the app.", firstOf(r.Health, "/"), report["code"])
}

var shipCrash = regexp.MustCompile(`^(?:[A-Za-z_.]*(?:Error|Exception|Warning)\b.*|panic: .*|thread '.*' panicked.*|Error: .*|npm error (?:Missing|code|Error).*|fatal: .*)$`)

// The last exception line usually names the cause of a crash.
func shipCrashLine(log string) string {
	lines := strings.Split(log, "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		line := strings.TrimSpace(lines[i])
		if shipCrash.MatchString(line) && !sensitiveFlow(line) {
			return flowClip(line, 220)
		}
	}
	return shipErrorLine(log)
}

func (w *flowWork) shipRelease(ctx context.Context) flowOutcome {
	r, c := w.Recipe, w.Config
	if !agentBatchImageID.MatchString(w.Image) {
		return flowBlocked("Build the application first.")
	}
	env, missing := w.shipEnvironment()
	service := r.Kind == "service" || r.Kind == "static"
	if w.ticket == nil {
		w.log("command", "docker", "docker ps --filter name="+w.shipName())
		report, err := w.shipExec(ctx, `want=`+strconv.Itoa(c.HostPort)+`
say image "$($D image inspect --format '{{.Id}}' "$IMAGE" 2>/dev/null)"
say old "$($D inspect --format '{{.Image}}' "$NAME" 2>/dev/null)"
now=$($D port "$NAME" "$PORT_IN/tcp" 2>/dev/null | head -n 1 | sed 's/.*://')
used() {
 if $D ps -a --format '{{.Ports}}' | grep -q ":$1->"; then return 0; fi
 if [ -r /proc/net/tcp ]; then cat /proc/net/tcp /proc/net/tcp6 2>/dev/null | awk -v p="$(printf '%04X' "$1")" '$4=="0A" && $2 ~ ":" p "$" {f=1} END {exit !f}'
 elif command -v lsof >/dev/null 2>&1; then lsof -nP -iTCP:"$1" -sTCP:LISTEN >/dev/null 2>&1
 else return 1; fi
}
if [ "$KIND" = service ] || [ "$KIND" = static ]; then
 if [ "$want" != 0 ]; then p=$want; [ "$p" = "$now" ] || ! used "$p" || { say busy "$p"; exit 0; }
 elif [ -n "$now" ]; then p=$now
 else p=$PORT_IN; [ "$p" -ge 1024 ] || p=8080
  while used "$p"; do p=$((p+1)); done; fi
 say port "$p"
fi
`, nil, nil)
		if err != nil {
			return flowBlocked(err.Error())
		}
		if report["image"] != w.Image {
			return flowBlocked("The rehearsed image is no longer on this machine. Build it again.")
		}
		if report["busy"] != "" {
			return flowBlocked("Port " + report["busy"] + " is already used by another program on this machine. Choose a different server port in Workflow settings.")
		}
		if needs := w.openNeeds(); len(needs) > 0 {
			return shipAsk(needs)
		}
		lost, err := w.shipCheckSecrets(ctx, missing)
		if err != nil {
			return flowBlocked(err.Error())
		}
		if lost != "" {
			return flowBlocked("Add values for " + strings.Join(strings.Fields(lost), ", ") + " in Secret values, then continue.")
		}
		detail := fmt.Sprintf("%s · %s on %s\nRevision %s · image %s", c.Environment, w.App, w.shipWhere(), w.Revision[:12], w.Image[:19])
		if service {
			detail += "\n" + shipAccess(c, report["port"], w.Target.Target)
		} else if r.Kind == "job" {
			detail += "\nRun the job once and record its result."
		}
		if len(r.Migrate) > 0 {
			detail += "\nFirst run in the new version: " + strings.Join(r.Migrate, " ") + ". Rolling back the app does not undo database changes."
		}
		if slices.Contains(c.Services, "postgres") || len(r.Volumes) > 0 {
			what := []string{}
			if slices.Contains(c.Services, "postgres") {
				what = append(what, "the PostgreSQL database")
			}
			if len(r.Volumes) > 0 {
				what = append(what, "the data folders "+strings.Join(r.Volumes, ", "))
			}
			detail += "\nBefore it switches, the server backs up " + strings.Join(what, " and ") + ". It keeps the last 5. If a backup fails, nothing is released."
		}
		for _, id := range []string{"mysql", "mongodb"} {
			if slices.Contains(c.Services, id) {
				detail += "\nCheck this: Drydock does not back up " + map[string]string{"mysql": "MySQL", "mongodb": "MongoDB"}[id] + ". Make your own backup first."
			}
		}
		if report["old"] != "" && r.Kind != "job" {
			detail += "\nReplaces the running version. Expect a few seconds of downtime. If the new version fails its check, Drydock starts the old one again."
		} else if r.Kind != "job" {
			detail += "\nThis is the first release here. If it fails its check, Drydock removes it."
		}
		return flowApproval("Release to "+c.Environment, detail, flowTicket{token: report["port"], binding: digestString(w.Image + report["old"])}, time.Now().Add(15*time.Minute))
	}
	l := w.shipLogger("docker")
	defer func() { l.close("release") }()
	head := "KEEP=" + shipQuote(strings.Join(missing, " ")) + "\nHOSTPORT=" + shipQuote(w.ticket.token) + "\nDOMAIN=" + shipQuote(c.Domain) + "\nBIND=" + shipQuote(shipBind(c)) + "\n"
	guard := `IMG=$($D image inspect --format '{{.Id}}' "$IMAGE" 2>/dev/null)
have=$($D inspect --format '{{.Image}}' "$NAME" 2>/dev/null)
[ "$(printf '%s%s' "$IMG" "$have" | { sha256sum 2>/dev/null || shasum -a 256; } | cut -d' ' -f1)" = ` + shipQuote(w.ticket.binding) + ` ] || { say error changed; exit 91; }
# A dropped connection must not leave the service half switched.
trap '' HUP PIPE
`
	migrate := ""
	if slices.Contains(c.Services, "postgres") {
		migrate += `mkdir -p "$dir/backups"
$D exec "$NAME-postgres" pg_dump -U app -Fc app > "$dir/backups/$RUN.dump" && [ -s "$dir/backups/$RUN.dump" ] || { rm -f "$dir/env.next" "$dir/backups/$RUN.dump"; say error backup; exit 98; }
say backup "$RUN.dump"
ls -t "$dir"/backups/*.dump 2>/dev/null | tail -n +6 | while read -r f; do rm -f "$f"; done
`
	}
	volumes := ""
	for _, v := range r.Volumes {
		slug := shipVolume(v)
		volumes += ` -v "$NAME"` + slug + ":" + shipQuote(v)
		migrate += `mkdir -p "$dir/backups"
if $D volume inspect "$NAME"` + slug + ` >/dev/null 2>&1; then
 $D run --rm --network none --entrypoint tar -v "$NAME"` + slug + ":" + shipQuote(v) + `:ro "$IMAGE" -czf - ` + shipQuote(v) + ` > "$dir/backups/$RUN` + slug + `.tgz" && gzip -t "$dir/backups/$RUN` + slug + `.tgz" || { rm -f "$dir/env.next" "$dir/backups/$RUN` + slug + `.tgz"; say error backup; exit 98; }
 say backup data
 ls -t "$dir"/backups/*` + slug + `.tgz 2>/dev/null | tail -n +6 | while read -r f; do rm -f "$f"; done
fi
`
	}
	if len(r.Migrate) > 0 {
		migrate += `echo "Run migrations"
$D run --rm --name "$NAME-migrate" ` + shipRunFlags + volumes + ` "$IMAGE" ` + shipArgs(r.Migrate) + ` 2>&1 || { rm -f "$dir/env.next"; say error migrate; exit 99; }
`
	}
	var body string
	if r.Kind == "job" {
		w.log("command", "docker", "docker run --rm "+w.Image[:19])
		body = `$D rm -f "$NAME" >/dev/null 2>&1
$D run --name "$NAME" ` + shipRunFlags + volumes + ` "$IMAGE" 2>&1; code=$?
mv -f "$dir/env.next" "$dir/env"
say code "$code"; [ "$code" = 0 ] && say ok 1
printf 'run=%s\nresult=%s\n' "$RUN" "$code" > "$dir/last"
`
	} else {
		w.log("command", "docker", "docker run -d --name "+w.shipName()+" --restart unless-stopped "+w.Image[:19])
		publish := `-p "$BIND:$HOSTPORT:$PORT_IN"`
		if !service {
			publish = ""
		}
		body = `had=""; [ -n "$have" ] && had=1
rm -f "$dir/paused"
if [ -n "$had" ]; then
 echo "Stop the running version"
 $D stop -t 20 "$NAME" >/dev/null 2>&1
 $D rm -f "$NAME-previous" >/dev/null 2>&1
 $D rename "$NAME" "$NAME-previous" || { $D start "$NAME" >/dev/null 2>&1; say error rename; exit 98; }
fi
echo "Start the new version"
$D run -d --name "$NAME" --network-alias app ` + publish + ` --restart unless-stopped ` + shipRunFlags + volumes + ` "$IMAGE" 2>&1
started=$?; won=""; [ $started = 0 ] || say error start
if [ $started = 0 ] && healthy "$NAME" "${HOSTPORT:-0}" 120; then
 first=$(state "$NAME"); sleep 3
 if [ "$(state "$NAME")" = "$first" ]; then won=1; say ok 1; mv -f "$dir/env.next" "$dir/env"; printf 'run=%s\nresult=ok\n' "$RUN" > "$dir/last"; fi
fi
say code "${code:-}"
if [ -z "$won" ]; then
 $D logs --tail 40 "$NAME" 2>&1
 $D rm -f "$NAME" >/dev/null 2>&1; rm -f "$dir/env.next"
 if [ -n "$had" ]; then
  echo "Start the previous version again"
  $D rename "$NAME-previous" "$NAME" && $D start "$NAME" >/dev/null 2>&1
  if healthy "$NAME" "${HOSTPORT:-0}" 60; then say restored 1; r=restored; else r=down; fi
 else say removed 1; r=removed; fi
 printf 'run=%s\nresult=%s\n' "$RUN" "$r" > "$dir/last"
 exit 0
fi
[ -n "$had" ] && say previous "$($D inspect --format '{{.Image}}' "$NAME-previous" 2>/dev/null)"
$D images --filter label=io.drydock.app="$NAME" --format '{{.CreatedAt}}|{{.Repository}}:{{.Tag}}' | sort -r | cut -d'|' -f2 | tail -n +4 | while read -r old; do $D rmi "$old" >/dev/null 2>&1; done
` + shipProxyScript
	}
	report, _, err := w.shipRun(ctx, head+guard+shipServicesScript+shipEnvScript+migrate+body, strings.NewReader(env), l.line, nil)
	if err != nil {
		return flowUnknown("The connection was lost during the release. The server finishes or restores on its own. Choose Check result to see what happened.")
	}
	if report["error"] == "changed" {
		return flowBlocked("The running version changed after the review. Review the release again.")
	}
	return w.shipSettled(report, l)
}

func shipBind(c flowConfig) string {
	if c.Expose == "public" && c.Domain == "" {
		return "0.0.0.0"
	}
	return "127.0.0.1"
}
func shipAccess(c flowConfig, port, target string) string {
	switch {
	case c.Domain != "":
		return "Serve https://" + c.Domain + " through a managed Caddy proxy on ports 80 and 443. Point the domain's DNS at this server first."
	case c.Expose == "public" && target != "local":
		return "Open to the internet on port " + port + " without HTTPS. The server's firewall must also allow this port."
	case target == "local":
		return "Serve on this computer at http://127.0.0.1:" + port
	}
	return "Private to the server at 127.0.0.1:" + port + ". Open it from Drydock's Tool view."
}

const shipProxyScript = `if [ -n "$DOMAIN" ]; then
 P="$HOME/.drydock/proxy"; mkdir -p "$P/sites"
 [ -f "$P/Caddyfile" ] || printf 'import /etc/caddy/sites/*.caddy\n' > "$P/Caddyfile"
 printf '%s {\n encode gzip\n reverse_proxy %s:%s\n}\n' "$DOMAIN" "$NAME" "$PORT_IN" > "$P/sites/$NAME.caddy"
 chmod -R go+rX "$P"
 $D network inspect drydock-proxy >/dev/null 2>&1 || $D network create drydock-proxy >/dev/null
 if [ -z "$($D ps -aq --filter 'name=^drydock-proxy$')" ]; then
  echo "Start the HTTPS proxy"
  $D run -d --name drydock-proxy --label io.drydock.role=proxy --network drydock-proxy --restart unless-stopped -p 80:80 -p 443:443 -p 443:443/udp -v "$P:/etc/caddy:ro" -v drydock-proxy-data:/data caddy:2 2>&1 || say proxy failed
 fi
 $D start drydock-proxy >/dev/null 2>&1
 $D network connect "$NAME" drydock-proxy >/dev/null 2>&1
 sleep 1
 if $D exec drydock-proxy caddy reload --config /etc/caddy/Caddyfile 2>&1; then say proxy ok; else say proxy failed; fi
else
 S="$HOME/.drydock/proxy/sites/$NAME.caddy"
 [ -f "$S" ] && rm -f "$S" && $D exec drydock-proxy caddy reload --config /etc/caddy/Caddyfile >/dev/null 2>&1
fi
`

func (w *flowWork) shipSettled(report shipReport, l *shipLog) flowOutcome {
	r, c := w.Recipe, w.Config
	if report["ok"] == "1" {
		port, _ := strconv.Atoi(w.ticket.token)
		rel := &flowRelease{Kind: r.Kind, Image: w.Image, Run: w.Run, Revision: w.Revision, Environment: c.Environment, Domain: c.Domain, Target: flowProfileName(w.Target), Port: r.Port, HostPort: port, Health: r.Health, At: time.Now().UTC(), Previous: report["previous"], Address: shipAddress(c, port, w.Target), Digest: w.Digest}
		detail := "Released to " + c.Environment + ". "
		switch r.Kind {
		case "job":
			detail = "The job ran and exited successfully."
		case "worker":
			detail += "The worker is running."
		default:
			detail += "HTTP " + report["code"] + " from " + firstOf(r.Health, "/") + "."
			if rel.Address != "" {
				detail += " " + rel.Address
			}
		}
		if report["proxy"] == "failed" {
			detail += " The app works, but the HTTPS proxy did not start. Check that ports 80 and 443 are free."
			rel.Domain, rel.Address = "", shipAddress(flowConfig{}, port, w.Target)
		}
		return flowOutcome{state: "verified", detail: detail, release: rel}
	}
	w.shipFailure(l)
	hint := shipStartHint(report, r, l.tail(60))
	switch {
	case report["restored"] == "1":
		return flowOutcome{state: "restored", detail: hint + " The previous version is running again and passed its check."}
	case report["removed"] == "1" || report["error"] == "migrate" || report["error"] == "backup" || report["missing"] != "" || slices.Contains([]string{"service", "network", "write"}, report["error"]) || r.Kind == "job":
		if (slices.Contains([]string{"backup", "network", "write"}, report["error"]) || report["error"] == "migrate") && w.Release != nil && r.Kind != "job" {
			return flowOutcome{state: "failed", detail: hint + " The version that was running was not replaced."}
		}
		return flowOutcome{state: "failed", detail: hint + " No new version is running."}
	}
	return flowUnknown(hint + " Drydock could not confirm that the previous version is serving. Check the server now.")
}
func shipAddress(c flowConfig, port int, t *targetCheck) string {
	switch {
	case port == 0:
		return ""
	case c.Domain != "":
		return "https://" + c.Domain
	case t.Target == "local":
		return "http://127.0.0.1:" + strconv.Itoa(port)
	case c.Expose == "public":
		if profile, err := flowProfile(t); err == nil {
			return "http://" + profile.Host + ":" + strconv.Itoa(port)
		}
	}
	return "127.0.0.1:" + strconv.Itoa(port) + " on the server"
}
