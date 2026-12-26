package main

import (
	"archive/tar"
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Scripts are how Drydock does everything that is not a standard build and
// release: a Compose stack, an Ansible playbook, OpenTofu, kubectl, a database
// repair or a look at a log. The model or the person writes one in chat. It
// runs only after a person approves those exact bytes for that exact machine,
// and its output goes back into the conversation.
//
// All scripts of a project share one working folder on the machine, so state
// files, checkouts and generated files are still there for the next script.

const (
	scriptOnServer   = "server"
	scriptOnComputer = "computer"
	scriptBodyMax    = 24 << 10
	scriptOutputMax  = 16 << 10
	scriptTimeout    = 60 * time.Minute
)

type flowScript struct {
	ID, Title string
	Why, Undo string            `json:",omitempty"`
	On        string            // server or computer
	Source    bool              `json:",omitempty"` // put a copy of the project in source/
	Body      string            // starts with a shebang line
	Files     map[string]string `json:",omitempty"`
	By        string            // model or you
	State     string            // proposed, running, done, failed, stopped, unknown or dismissed
	Digest    string
	Reads     bool     `json:",omitempty"` // Drydock checked that it only reads
	Warnings  []string `json:",omitempty"`
	Share     bool     // the model may read the output
	Where     string   `json:",omitempty"` // the machine it ran on
	Exit      int      `json:",omitempty"`
	Output    string   `json:",omitempty"`
	Saved     string   `json:",omitempty"`
	At        time.Time
	Started   *time.Time `json:",omitempty"`
	Ended     *time.Time `json:",omitempty"`
}

type flowScriptInput struct {
	ID, Digest, Where, Title, Body string
	Share, Reads                   bool
}

var scriptFence = regexp.MustCompile("(?s)^\\s*```([^\\n`]*)\\n(.*?)\\n?[ \\t]*```")
var scriptFileName = regexp.MustCompile(`(?i)(?:^|\s)(?:file|title|path|name)\s*[:=]\s*["']?([\w./@+-]+)`)

// splitFlowScript takes a proposed script out of a reply. The body and its
// files come as ordinary code blocks, which models write more reliably than
// scripts inside JSON strings.
func splitFlowScript(s string) (string, *flowScript) {
	i := strings.LastIndex(s, "DRYDOCK_SCRIPT")
	if i < 0 || i > 0 && !strings.ContainsRune("\n `*", rune(s[i-1])) {
		return s, nil
	}
	rest := s[i+len("DRYDOCK_SCRIPT"):]
	var head struct {
		Title, Why, On, Undo string
		Source               bool
	}
	if k := strings.IndexByte(rest, '{'); k >= 0 && k < 24 {
		dec := json.NewDecoder(strings.NewReader(rest[k:]))
		if dec.Decode(&head) == nil {
			rest = rest[k+int(dec.InputOffset()):]
		} else if n := strings.IndexByte(rest, '\n'); n >= 0 {
			rest = rest[n:]
		}
	}
	rest = strings.TrimLeft(rest, " `*")
	c := &flowScript{Title: head.Title, Why: head.Why, Undo: head.Undo, On: head.On, Source: head.Source, By: "model", Files: map[string]string{}}
	for {
		m := scriptFence.FindStringSubmatchIndex(rest)
		if m == nil {
			// Allow a short line such as "compose.yml:" between two blocks.
			next := strings.Index(rest, "```")
			if next < 0 || next > 160 || strings.Contains(rest[:next], "DRYDOCK_PLAN") {
				break
			}
			if m = scriptFence.FindStringSubmatchIndex(rest[next:]); m == nil {
				break
			}
			rest = rest[next:]
		}
		info, text := strings.TrimSpace(rest[m[2]:m[3]]), rest[m[4]:m[5]]
		rest = rest[m[1]:]
		if f := scriptFileName.FindStringSubmatch(info); f != nil {
			c.Files[strings.TrimPrefix(f[1], "./")] = strings.TrimRight(text, "\n") + "\n"
		} else if c.Body == "" {
			c.Body = scriptShebang(info, text)
		}
	}
	text := strings.TrimRight(s[:i], " \n`*")
	if k := strings.Index(rest, "DRYDOCK_PLAN"); k >= 0 {
		text += "\n" + rest[k:]
	}
	if c.Body == "" {
		return text, nil
	}
	return text, c
}

func scriptShebang(lang, body string) string {
	body = strings.TrimSpace(strings.ReplaceAll(body, "\r\n", "\n")) + "\n"
	if strings.HasPrefix(body, "#!") {
		return body
	}
	strict := !regexp.MustCompile(`(?m)^\s*set -[a-z]*e`).MatchString(body)
	switch strings.ToLower(strings.TrimSpace(strings.SplitN(lang+" ", " ", 2)[0])) {
	case "python", "python3", "py":
		return "#!/usr/bin/env python3\n" + body
	case "sh", "posix":
		if strict {
			body = "set -eu\n" + body
		}
		return "#!/bin/sh\n" + body
	}
	if strict {
		body = "set -euo pipefail\n" + body
	}
	return "#!/usr/bin/env bash\n" + body
}

var scriptInterpreter = regexp.MustCompile(`^#!\s*/(?:usr/)?(?:local/)?bin/(?:env )?(?:bash|sh|zsh|python3?|node|ruby|perl|ansible-playbook)(?: -[a-zA-Z]+)*\n`)

// A reference such as $TOKEN or {{ vault_token }} is not a secret value.
var scriptReference = regexp.MustCompile(`([:=]\s*["']?)(?:\\?\$|\{\{|<|%\{|process\.env|os\.environ|os\.getenv).*`)

func scriptSecret(text string) bool {
	for _, line := range strings.Split(text, "\n") {
		if sensitiveFlow(scriptReference.ReplaceAllString(line, "")) {
			return true
		}
	}
	return false
}

func (c *flowScript) check() error {
	c.Title = strings.Join(strings.Fields(flowClip(c.Title, 90)), " ")
	c.Why, c.Undo = flowClip(strings.TrimSpace(c.Why), 400), flowClip(strings.TrimSpace(c.Undo), 400)
	if c.Title == "" {
		c.Title = "Run a script"
	}
	switch strings.ToLower(c.On) {
	case scriptOnComputer, "local", "here", "this computer":
		c.On = scriptOnComputer
	default:
		c.On = scriptOnServer
	}
	if len(c.Body) > scriptBodyMax || !scriptInterpreter.MatchString(c.Body) || strings.ContainsRune(c.Body, 0) {
		return errors.New("The script must start with a known interpreter line and stay under 24 KB.")
	}
	total := 0
	if len(c.Files) > 16 {
		return errors.New("A script can bring up to 16 files.")
	}
	for name, text := range c.Files {
		total += len(text)
		if !flowValidPath(name) || strings.HasPrefix(name, ".run/") || strings.HasPrefix(name, "source/") || total > 160<<10 || strings.ContainsRune(text, 0) {
			return errors.New("The file " + flowClip(name, 60) + " can’t be used in the working folder.")
		}
		if scriptSecret(text) {
			return errors.New("The file " + name + " contains what looks like a secret value. Read it from a variable instead.")
		}
	}
	if scriptSecret(c.Body) {
		return errors.New("The script contains what looks like a secret value. Read it from a variable instead.")
	}
	raw, _ := json.Marshal([]any{c.On, c.Source, c.Body, c.Files})
	c.Digest = digestString(string(raw))
	c.Reads = len(c.Files) == 0 && !c.Source && scriptReads(c.Body)
	c.Warnings = scriptWarnings(c.Body, c.Files)
	return nil
}

// Facts a reviewer should not have to spot alone. They come from the text of
// the script, never from what the model says about it.
var scriptDangers = []struct {
	pattern *regexp.Regexp
	what    string
}{
	{regexp.MustCompile(`\brm\s+(?:-\w+\s+)*-\w*[rR]`), "deletes folders"},
	{regexp.MustCompile(`\bfind\b.*\s-delete\b`), "deletes files"},
	{regexp.MustCompile(`\b(?:mkfs(?:\.\w+)?|wipefs|fdisk|parted|sgdisk)\b|\bdd\b.*\bof=/dev/`), "writes to a disk directly"},
	{regexp.MustCompile(`(?i)\bdrop\s+(?:table|database|schema|user|role)\b|\btruncate\s+table\b|\bdelete\s+from\b|\bflushall\b|dropDatabase`), "deletes database data"},
	{regexp.MustCompile(`\bdocker\s+(?:system|volume)\s+prune\b|\bdocker\s+volume\s+rm\b|\bcompose\b.*\bdown\b.*(?:-v\b|--volumes)`), "deletes Docker data"},
	{regexp.MustCompile(`\b(?:terraform|tofu)\s+(?:\S+\s+)*destroy\b|\bcloudformation\s+delete-stack\b|\bcdk\s+destroy\b|\bpulumi\s+destroy\b`), "destroys infrastructure"},
	{regexp.MustCompile(`\b(?:terraform|tofu)\b.*-auto-approve|\bpulumi\s+up\b.*--yes`), "changes infrastructure without its own confirmation"},
	{regexp.MustCompile(`\bkubectl\b.*\bdelete\b|\bhelm\s+(?:uninstall|delete)\b`), "deletes cluster resources"},
	{regexp.MustCompile(`\b(?:aws|gcloud|az)\b.*\b(?:delete|terminate|remove|rb)\b`), "deletes cloud resources"},
	{regexp.MustCompile(`\b(?:reboot|shutdown|poweroff|halt)\b|\bsystemctl\s+(?:reboot|poweroff)\b`), "restarts or turns off the machine"},
	{regexp.MustCompile(`\bufw\b.*\b(?:enable|deny|default|reset)\b|\biptables\b\s+-[FPAI]|\bnft\b.*\b(?:flush|add|delete)\b|\bfirewall-cmd\b.*--(?:add|remove)`), "changes the firewall, which can cut off SSH"},
	{regexp.MustCompile(`sshd_config|authorized_keys|\bpasswd\b|\buser(?:add|del|mod)\b|\bvisudo\b|/etc/sudoers`), "changes who can sign in"},
	{regexp.MustCompile(`\b(?:curl|wget)\b[^|;\n]*\|\s*(?:sudo\s+)?(?:-\w+\s+)*(?:ba|z)?sh\b`), "runs code straight from the internet"},
	{regexp.MustCompile(`\bchmod\s+(?:-\w+\s+)*0?777\b`), "lets every account change files"},
	{regexp.MustCompile(`\bgit\s+push\b.*(?:--force|-f\b)`), "overwrites a Git branch"},
	{regexp.MustCompile(`\b(?:base64\s+(?:-d|--decode)|eval)\b`), "runs text that is not visible here"},
}

func scriptWarnings(body string, files map[string]string) []string {
	var out []string
	scan := func(name, text string) {
		for i, line := range strings.Split(text, "\n") {
			if t := strings.TrimSpace(line); t == "" || strings.HasPrefix(t, "#") {
				continue
			}
			for _, d := range scriptDangers {
				if d.pattern.MatchString(line) && len(out) < 8 {
					where := "Line " + strconv.Itoa(i+1)
					if name != "" {
						where = name + ", line " + strconv.Itoa(i+1)
					}
					out = append(out, where+" "+d.what+".")
				}
			}
		}
	}
	scan("", body)
	for _, name := range sortedKeys(files) {
		scan(name, files[name])
	}
	return out
}

// Commands that can only print, with the exact options and arguments that are
// known to be harmless. Everything else waits for approval, including reading
// ordinary files, which can hold passwords, and name lookups, which can carry
// data to another machine.
type scriptReadRule struct{ options, args string }

const (
	readNumber = `\d{1,6}`
	readName   = `[\w][\w.@:-]*`
	readPlace  = `[~\w/.@:+-]+` // Used only where the contents are not printed.
	readLog    = `/var/log/[\w./*?@:+-]+|/etc/(?:os-release|hostname|hosts|resolv\.conf|fstab|timezone|issue|debian_version|redhat-release)|/proc/(?:cpuinfo|meminfo|loadavg|uptime|version|mounts|swaps|diskstats|net/dev)`
	readTime   = `[\w:.+-]+(?: [\w:]+){0,2}`
	readAny    = `(?s).*`
	psFields   = `(?:pid|ppid|user|uid|pcpu|pmem|%cpu|%mem|rss|vsz|stat|start|etime|etimes|time|comm|cmd|args|command|nlwp|lstart)`
	kubeKinds  = `(?:pods?|po|deploy(?:ments?)?|svc|services?|nodes?|no|ing(?:ress(?:es)?)?|jobs?|cronjobs?|ds|daemonsets?|sts|statefulsets?|rs|replicasets?|events?|ns|namespaces?|pvc|pv|hpa|endpoints|all)`
)

var scriptReadRules = compileReadRules(map[string]scriptReadRule{
	"df":       {`-[hHTiPlak]+`, readPlace},
	"du":       {`-[shackxmS]+|-d\d*|--max-depth=\d+`, readPlace},
	"ls":       {`-[lahtrS1RdFisAX]+|--full-time`, readPlace},
	"stat":     {``, readPlace},
	"readlink": {`-f`, readPlace},
	"basename": {``, readPlace},
	"dirname":  {``, readPlace},
	"free":     {`-[hbkmgtw]+`, ``},
	"uptime":   {`-[ps]`, ``},
	"nproc":    {`--all`, ``},
	"lscpu":    {``, ``},
	"lsblk":    {`-[fampd]+`, ``},
	"uname":    {`-[asrmnpov]+`, ``},
	"whoami":   {``, ``},
	"id":       {`-[ugGn]+`, readName},
	"hostname": {`-[fIsd]`, ``},
	"date":     {`-u|-R|-Is`, `\+.*`},
	"true":     {``, ``},
	"echo":     {readAny, readAny},
	"printf":   {readAny, readAny},
	"sleep":    {``, `\d|10`},
	"last":     {`-n|-\d{1,3}|-[axwF]+`, `\d{1,3}`},
	"which":    {``, readName},
	"pgrep":    {`-[aflxc]+`, readName},
	"ps":       {`-ef|-e|-A|-eo|-Ao|-o|-p|-C|-u|-ww|-efww|--no-headers|--sort=-?` + psFields, `aux|auxf|auxww|axf|ax|` + readNumber + `|` + psFields + `(?:,` + psFields + `)*`},
	"ss":       {`-[tulnpaxsemoiH46]+`, ``},
	"netstat":  {`-[tulnpasri]+`, ``},
	"lsof":     {`-nP|-n|-P|-i(?:TCP|UDP)?(?::\d+)?|-sTCP:LISTEN`, ``},
	"vmstat":   {`-[swSM]+`, ``},
	"iostat":   {`-[xdhm]+`, ``},
	"cat":      {``, readLog},
	"head":     {`-n|-\d+|-n\d+|-q`, readNumber + `|` + readLog},
	"tail":     {`-n|-\d+|-n\d+|-q`, readNumber + `|` + readLog},
	"wc":       {`-[lwcm]+`, readLog},
	"grep":     {`-[EFivnwcoqhHs]+|-[mABC]\d*|--color=never`, ``}, // See scriptGrep.
	"cut":      {`-d.?|-f[\d,-]+|-c[\d,-]+|-s|-f|-c`, `.|[\d,-]+`},
	"tr":       {`-[dsc]+`, readAny},
	"uniq":     {`-[cdui]+`, ``}, // A second argument would be written to.
	"sort":     {`-[rnhuVf]+|-k(?:\d+(?:,\d+)?[nrhV]*)?`, `\d+(?:,\d+)?[nrhV]*`},

	"systemctl status":          {`--no-pager|-l|--full|-n|-n\d+|--lines=\d+`, readName},
	"systemctl is-active":       {``, readName},
	"systemctl is-enabled":      {``, readName},
	"systemctl is-failed":       {``, readName},
	"systemctl list-units":      {`--no-pager|--failed|--all|-a|--plain|--no-legend|--state=[\w,]+|--type=[\w,]+`, ``},
	"systemctl list-unit-files": {`--no-pager|--no-legend|--state=[\w,]+|--type=[\w,]+`, ``},
	"systemctl list-timers":     {`--no-pager|--all|-a|--no-legend`, ``},
	"journalctl":                {`--no-pager|-n|-n\d+|--lines=\d+|-u|--unit=` + readName + `|-p|--priority=\w+|--since|--until|--since=` + readTime + `|--until=` + readTime + `|-b|-k|-x|-e|-r|-xe|-q|--disk-usage|--list-boots`, readTime},

	"docker ps":              {`-a|-q|-aq|-s|-n|--all|--no-trunc|--format|--filter|--format=.*|--filter=.*`, readAny},
	"docker images":          {`-a|-q|--no-trunc|--digests|--format|--filter|--format=.*|--filter=.*`, readAny},
	"docker stats":           {`--no-stream|--no-trunc|--format|--format=.*|-a`, readAny},
	"docker logs":            {`--tail|--tail=\d+|-n|-n\d+|--since|--since=` + readTime + `|--until|--until=` + readTime + `|-t|--timestamps`, readName},
	"docker port":            {``, readName},
	"docker version":         {``, ``},
	"docker info":            {``, ``},
	"docker system df":       {`-v`, ``},
	"docker volume ls":       {`-q`, ``},
	"docker network ls":      {`-q`, ``},
	"docker compose version": {``, ``},
	"docker compose ls":      {`-a|--all`, ``},
	"docker compose ps":      {`-a|-q|--all|--format|--format=.*`, readAny},
	"docker compose images":  {``, readName},
	"docker compose logs":    {`--tail|--tail=\d+|-n|--since|--since=` + readTime + `|-t|--timestamps|--no-color|--no-log-prefix`, readName},

	"kubectl version":   {`--client`, ``},
	"kubectl get":       {`-A|--all-namespaces|-n|--namespace=` + readName + `|-o|--no-headers|--show-labels|-owide|-oname`, readName},
	"kubectl top":       {`-A|--all-namespaces|-n|--namespace=` + readName + `|--no-headers|--containers`, readName},
	"kubectl logs":      {`--tail=\d+|--since=\w+|-n|--namespace=` + readName + `|-c|-p|--previous|--timestamps`, `[\w][\w./-]*`},
	"helm list":         {`-A|-a|-n|--namespace=` + readName + ``, readName},
	"helm history":      {`-n|--namespace=` + readName + ``, readName},
	"helm version":      {``, ``},
	"tofu version":      {``, ``},
	"terraform version": {``, ``},

	"ip a": {}, "ip addr": {}, "ip address": {}, "ip r": {}, "ip route": {}, "ip link": {}, "ip -br a": {}, "ip -br addr": {}, "ip -br link": {}, "ip -4 a": {}, "ip -4 addr": {}, "ip -6 addr": {},
	"ip addr show": {``, readName}, "ip route show": {}, "ip link show": {``, readName},
})

type scriptReadCheck struct{ options, args *regexp.Regexp }

func compileReadRules(rules map[string]scriptReadRule) map[string]scriptReadCheck {
	out := map[string]scriptReadCheck{}
	for name, r := range rules {
		// An empty list must match nothing, not everything.
		c := scriptReadCheck{}
		if r.options != "" {
			c.options = regexp.MustCompile(`^(?:` + r.options + `)$`)
		}
		if r.args != "" {
			c.args = regexp.MustCompile(`^(?:` + r.args + `)$`)
		}
		out[name] = c
	}
	return out
}

var scriptPrivatePath = regexp.MustCompile(`(?i)\.env|\.pem|\.key\b|id_rsa|id_ed25519|\.ssh|\.aws|\.kube|\.docker/config|shadow|\.netrc|credential|secret|password|token|environ|/\.drydock/|\.\.`)
var scriptLogPath = regexp.MustCompile(`^(?:` + readLog + `)$`)

// scriptReads accepts a small, obvious subset of shell. Anything it does not
// fully understand is treated as a change and waits for approval.
func scriptReads(body string) bool {
	lines := strings.Split(body, "\n")
	if !regexp.MustCompile(`^#!\s*/(?:usr/)?bin/(?:env )?(?:ba)?sh$`).MatchString(strings.TrimSpace(lines[0])) {
		return false
	}
	seen := false
	for _, line := range lines[1:] {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") || regexp.MustCompile(`^set [-+][a-z]+(?: pipefail)?$`).MatchString(line) {
			continue
		}
		commands, ok := scriptCommands(line)
		if !ok {
			return false
		}
		for _, words := range commands {
			if !scriptReader(words) {
				return false
			}
			seen = true
		}
	}
	return seen
}

// scriptCommands splits one line into commands and words. It refuses
// substitutions, variables, redirections to files, background jobs and
// anything else that needs a real shell parser.
func scriptCommands(line string) ([][]string, bool) {
	for _, quiet := range []string{"2>/dev/null", "2> /dev/null", ">/dev/null", "2>&1"} {
		line = strings.ReplaceAll(line, quiet, " ")
	}
	var commands [][]string
	var words []string
	var word strings.Builder
	open, quote := false, byte(0)
	end := func() {
		if open {
			words = append(words, word.String())
		}
		word.Reset()
		open = false
	}
	for i := 0; i < len(line); i++ {
		c := line[i]
		switch {
		case quote != 0:
			if c == quote {
				quote = 0
			} else if quote == '"' && (c == '$' || c == '`' || c == '\\') {
				return nil, false
			} else {
				word.WriteByte(c)
			}
		case c == '\'' || c == '"':
			quote, open = c, true
		case c == ' ' || c == '\t':
			end()
		case c == '|' || c == ';' || c == '&':
			if c == '&' && (i+1 >= len(line) || line[i+1] != '&') {
				return nil, false
			}
			if c != ';' && i+1 < len(line) && line[i+1] == c {
				i++
			}
			end()
			if len(words) == 0 {
				return nil, false
			}
			commands = append(commands, words)
			words = nil
		case strings.IndexByte("$`\\<>(){}!#", c) >= 0:
			return nil, false
		case strings.IndexByte("*?[]", c) >= 0 && !strings.HasPrefix(word.String(), "/var/log/"):
			// A pattern could name any file, such as a private key.
			return nil, false
		default:
			word.WriteByte(c)
			open = true
		}
	}
	if quote != 0 {
		return nil, false
	}
	end()
	if len(words) > 0 {
		commands = append(commands, words)
	}
	return commands, len(commands) > 0
}

func scriptReader(words []string) bool {
	if len(words) > 1 && words[0] == "sudo" {
		words = words[1:]
		if words[0] == "-n" && len(words) > 1 {
			words = words[1:]
		}
	}
	// "docker compose -p shop ps" is "docker compose ps" for one project.
	if len(words) > 4 && words[0] == "docker" && words[1] == "compose" && words[2] == "-p" && !strings.HasPrefix(words[3], "-") {
		words = append([]string{"docker", "compose"}, words[4:]...)
	}
	for n := min(3, len(words)); n > 0; n-- {
		rule, ok := scriptReadRules[strings.Join(words[:n], " ")]
		if !ok {
			continue
		}
		name, args := strings.Join(words[:n], " "), words[n:]
		var plain []string
		for _, a := range args {
			if scriptPrivatePath.MatchString(a) && name != "echo" && name != "grep" {
				return false
			}
			if strings.HasPrefix(a, "-") && len(a) > 1 {
				if rule.options == nil || !rule.options.MatchString(a) {
					return false
				}
				continue
			}
			plain = append(plain, a)
			if name != "grep" && (rule.args == nil || !rule.args.MatchString(a)) {
				return false
			}
		}
		switch name {
		case "grep":
			return scriptGrep(args)
		case "docker stats":
			return slices.Contains(args, "--no-stream")
		case "kubectl get":
			return scriptKubeGet(args)
		case "kubectl top":
			return len(plain) > 0 && regexp.MustCompile(`^(?:pods?|po|nodes?|no)$`).MatchString(plain[0])
		}
		return true
	}
	return false
}

// The first plain word of grep is the pattern. Everything after it is a file.
func scriptGrep(args []string) bool {
	pattern, count := false, false
	for _, a := range args {
		if strings.HasPrefix(a, "-") && len(a) > 1 {
			count = regexp.MustCompile(`^-[mABC]$`).MatchString(a)
			continue
		}
		switch {
		case count && regexp.MustCompile(`^\d+$`).MatchString(a):
		case !pattern:
			pattern = true
		case !scriptLogPath.MatchString(a) || scriptPrivatePath.MatchString(a):
			return false
		}
		count = false
	}
	return pattern
}

var scriptKubeKinds = regexp.MustCompile(`^` + kubeKinds + `(?:,` + kubeKinds + `)*$`)

// Full manifests contain environment values, so only the table is a plain read.
func scriptKubeGet(args []string) bool {
	kind := false
	for i, a := range args {
		if a == "-o" {
			if i+1 >= len(args) || args[i+1] != "wide" && args[i+1] != "name" {
				return false
			}
		}
		if strings.HasPrefix(a, "-") || i > 0 && (args[i-1] == "-o" || args[i-1] == "-n") {
			continue
		}
		if !kind && !scriptKubeKinds.MatchString(a) {
			return false
		}
		kind = true
	}
	return kind
}

// Working out where a script runs.
func (p *flowProject) scriptWhere(c *flowScript) (string, error) {
	if c.On == scriptOnComputer {
		return "this computer", nil
	}
	if p.Target == nil {
		return "", errors.New("Connect a server first.")
	}
	switch {
	case p.Target.Target == "local":
		return "this computer", nil
	case isSSHTarget(p.Target.Target):
		profile, err := flowProfile(p.Target)
		if err != nil {
			return "", errors.New("The saved SSH profile changed. Connect the server again.")
		}
		return profile.User + "@" + profile.label(), nil
	}
	return "this computer", nil // An AWS account: its command line runs here.
}

func (p *flowProject) scriptAt(id string) *flowScript {
	for i := range p.Scripts {
		if p.Scripts[i].ID == id {
			return &p.Scripts[i]
		}
	}
	return nil
}

func (p *flowProject) proposedScript() *flowScript {
	if n := len(p.Scripts); n > 0 && p.Scripts[n-1].State == "proposed" {
		return &p.Scripts[n-1]
	}
	return nil
}

// addScript records a proposal. A newer one replaces an older one that nobody
// ran. The caller holds the lock.
func (p *flowProject) addScript(c *flowScript) error {
	if err := c.check(); err != nil {
		return err
	}
	p.Scripts = slices.DeleteFunc(p.Scripts, func(s flowScript) bool { return s.State == "proposed" })
	c.ID, c.State, c.At = flowID(), "proposed", time.Now().UTC()
	c.Share = p.SourceShare || !p.Private
	p.Scripts = append(p.Scripts, *c)
	if len(p.Scripts) > 40 {
		p.Scripts = p.Scripts[len(p.Scripts)-40:]
	}
	for i := range p.Scripts[:max(0, len(p.Scripts)-4)] {
		// The full output stays in its file.
		p.Scripts[i].Output = lastBytes(p.Scripts[i].Output, 1500)
	}
	return nil
}

func lastBytes(s string, n int) string {
	if len(s) <= n {
		return s
	}
	s = s[len(s)-n:]
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[i+1:]
	}
	return "…\n" + s
}

var scriptTyped = regexp.MustCompile("(?s)^\\s*(?:(?:run|execute)(?: this| the following)?[: ]*\\n?)?```([\\w-]*)\\n(.+?)```\\s*$")
var scriptInline = regexp.MustCompile("(?is)^\\s*(?:run|execute)\\s+`([^`\\n]+)`[.\\s]*$")

// typedScript recognizes a command or script that the person wrote themselves.
func typedScript(msg string) *flowScript {
	c := &flowScript{By: "you", On: scriptOnServer}
	if t, ok := strings.CutPrefix(strings.TrimSpace(msg), "$ "); ok {
		c.Body = strings.ReplaceAll(t, "\n$ ", "\n")
	} else if m := scriptInline.FindStringSubmatch(msg); m != nil {
		c.Body = m[1]
	} else if m := scriptTyped.FindStringSubmatch(msg); m != nil {
		c.Body = scriptShebang(m[1], m[2])
	} else {
		return nil
	}
	first := ""
	for _, l := range strings.Split(c.Body, "\n") {
		if l = strings.TrimSpace(l); l != "" && !strings.HasPrefix(l, "#") && !strings.HasPrefix(l, "set -") {
			first = l
			break
		}
	}
	c.Title = flowClip(first, 80)
	if !strings.HasPrefix(c.Body, "#!") {
		// Keep going after a command that finds nothing, as a terminal does.
		c.Body = "#!/usr/bin/env bash\n" + strings.TrimSpace(c.Body) + "\n"
	}
	return c
}

func (p *flowProject) scriptAction(in flowInput) error {
	if in.Kind == "propose" {
		c := typedScript(in.Message)
		if c == nil {
			return errors.New("Type a command after $, or paste a script in a code block.")
		}
		p.Lock()
		if p.Active != "" {
			p.Unlock()
			return errFlowBusy
		}
		err := p.addScript(c)
		if err == nil {
			err = p.save()
		}
		var auto *flowScriptInput
		if err == nil {
			auto = p.autoRead(p.proposedScript())
		}
		p.Unlock()
		if auto != nil {
			return p.runScript(*auto)
		}
		return err
	}
	if in.Script == nil {
		return errChanged
	}
	req := *in.Script
	switch in.Kind {
	case "run":
		return p.runScript(req)
	case "check":
		return p.followScript(req)
	}
	p.Lock()
	defer p.Unlock()
	if in.Kind == "reads" {
		p.AutoRead = req.Reads
		text := "Every script waits for your approval."
		if req.Reads {
			text = "Checks that only read now run without asking. Anything else still waits for you."
		}
		p.event("notice", "", "", text)
		return p.save()
	}
	c := p.scriptAt(req.ID)
	if c == nil {
		return errChanged
	}
	switch in.Kind {
	case "stop":
		if c.State != "running" || p.Active != "script" || p.cancel == nil {
			return errChanged
		}
		p.cancel()
	case "dismiss":
		if c.State != "proposed" {
			return errChanged
		}
		c.State = "dismissed"
	case "edit":
		if c.State != "proposed" {
			return errChanged
		}
		next := *c
		next.Body, next.By = scriptShebang("", req.Body), "you"
		if err := next.check(); err != nil {
			return err
		}
		*c = next
	case "again":
		if c.State == "proposed" || c.State == "running" || p.Active != "" {
			return errChanged
		}
		next := flowScript{Title: c.Title, Why: c.Why, Undo: c.Undo, On: c.On, Source: c.Source, Body: c.Body, Files: c.Files, By: c.By}
		if err := p.addScript(&next); err != nil {
			return err
		}
	default:
		return errChanged
	}
	return p.save()
}

// autoRead returns the request that runs a proposal without asking. Only a
// standing choice by the person and Drydock's own check allow it.
func (p *flowProject) autoRead(c *flowScript) *flowScriptInput {
	if c == nil || !p.AutoRead || !c.Reads || c.On != scriptOnServer || p.Active != "" || p.Target == nil {
		return nil
	}
	where, err := p.scriptWhere(c)
	if err != nil {
		return nil
	}
	return &flowScriptInput{ID: c.ID, Digest: c.Digest, Where: where, Share: c.Share}
}

func (p *flowProject) scriptWork(c *flowScript, where string) (*flowWork, error) {
	now, err := p.scriptWhere(c)
	if err != nil {
		return nil, err
	}
	if now != where {
		return nil, errors.New("The machine changed after you read the script. Check it again.")
	}
	if p.Active != "" {
		return nil, errFlowBusy
	}
	if now != "this computer" && p.connectionStatus() == "disconnected" {
		return nil, errOffline
	}
	if c.Source && p.Snapshot == "" {
		return nil, errors.New("This script needs the project’s code. Add a repository or a ZIP first.")
	}
	var snapshot flowData
	if json.Unmarshal(prettyFlow(p.flowData), &snapshot) != nil {
		return nil, errChanged
	}
	select {
	case p.server.execution <- struct{}{}:
	default:
		return nil, errors.New("Another workflow is running. Retry when it finishes.")
	}
	return &flowWork{flowData: snapshot, project: p, step: "script"}, nil
}

func (p *flowProject) runScript(req flowScriptInput) error {
	p.Lock()
	defer p.Unlock()
	c := p.scriptAt(req.ID)
	if c == nil || c.State != "proposed" || c.Digest != req.Digest {
		return errors.New("The script changed after you read it. Check it again before it runs.")
	}
	w, err := p.scriptWork(c, req.Where)
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	c.State, c.Started, c.Where, c.Share, c.Output = "running", &now, req.Where, req.Share, ""
	number := 1
	for _, s := range p.Scripts {
		if s.Saved != "" {
			number++
		}
	}
	c.Saved = fmt.Sprintf("scripts/%02d-%s-%s", number, scriptSlug(c.Title), c.ID[:6])
	p.saveScript(*c)
	how := "Approved a script"
	if p.AutoRead && c.Reads {
		how = "Ran a check by your setting"
	}
	p.event("script", "", "", how+" on "+c.Where+": "+c.Title)
	p.startScript(w, *c, "start")
	return p.save()
}

// followScript finds out what happened to a script when the connection or
// Drydock itself went away while it ran.
func (p *flowProject) followScript(req flowScriptInput) error {
	p.Lock()
	defer p.Unlock()
	c := p.scriptAt(req.ID)
	if c == nil || c.State != "unknown" {
		return errChanged
	}
	w, err := p.scriptWork(c, c.Where)
	if err != nil {
		return err
	}
	c.State, c.Output = "running", ""
	p.startScript(w, *c, "follow")
	return p.save()
}

var scriptWords = regexp.MustCompile(`[^a-z0-9]+`)

func scriptSlug(s string) string {
	return firstOf(strings.Trim(flowClip(scriptWords.ReplaceAllString(strings.ToLower(s), "-"), 36), "-…"), "script")
}

// Every script that runs is also a file, so it can be read, reused and
// committed later.
func (p *flowProject) saveScript(c flowScript) {
	name := "run.sh"
	if strings.Contains(strings.SplitN(c.Body, "\n", 2)[0], "python") {
		name = "run.py"
	}
	_ = writeFlow(p.dir, c.Saved+"/"+name, []byte(c.Body))
	for _, f := range sortedKeys(c.Files) {
		_ = writeFlow(p.dir, c.Saved+"/"+f, []byte(c.Files[f]))
	}
}

func (p *flowProject) startScript(w *flowWork, c flowScript, mode string) {
	p.Active = "script"
	ctx, cancel := context.WithTimeout(context.Background(), scriptTimeout)
	p.cancel = cancel
	go func() {
		defer cancel()
		state, exit, output := w.execScript(ctx, c, mode)
		p.Lock()
		<-p.server.execution
		p.Active, p.cancel = "", nil
		follow := false
		if s := p.scriptAt(c.ID); s != nil {
			end := time.Now().UTC()
			s.State, s.Exit, s.Output, s.Ended = state, exit, lastBytes(output, scriptOutputMax), &end
			_ = writeFlow(p.dir, s.Saved+"/output.log", []byte(output))
			p.event("script", "", "", map[string]string{"done": "Finished", "failed": "Failed with exit code " + strconv.Itoa(exit), "stopped": "Stopped", "unknown": "Lost contact with"}[state]+": "+s.Title)
			follow = s.Share && (state == "done" || state == "failed") && p.server.complete != nil
		}
		version := p.Version
		_ = p.save()
		p.Unlock()
		if follow {
			request, _ := http.NewRequestWithContext(context.Background(), "POST", "http://127.0.0.1/", nil)
			_ = p.respond(request, flowInput{Turn: flowID(), Version: version, Message: scriptQuestion(c.Title, state, exit)}, true)
		}
	}()
}

func scriptQuestion(title, state string, exit int) string {
	return fmt.Sprintf("The script %q %s with exit code %d. Read its output in scripts. Say in plain words what it shows and answer what the person asked for. If something is still left to do for that request, propose the next script. If it failed, propose a corrected one. If the request is finished, say so and stop.", title, map[string]string{"done": "finished", "failed": "failed"}[state], exit)
}

const scriptPrelude = `umask 077
if locale -a 2>/dev/null | grep -qi '^c\.utf-\{0,1\}8$'; then export LC_ALL=C.UTF-8; else export LC_ALL=C; fi
export PATH="$PATH:/usr/local/bin:/opt/homebrew/bin:/snap/bin:/usr/sbin:/sbin:$HOME/.local/bin"
say() { printf '\n%s%s=%s\n' "$MARK" "$1" "$2"; }
W="$HOME/.drydock/work/$NAME"; R="$W/.run/$ID"
`

// Only the parent folder is private. Containers run as other users and must be
// able to read the files that are mounted into them.
const scriptUpload = `mkdir -p "$HOME/.drydock/work" && chmod 700 "$HOME/.drydock/work" || { say error write; exit 0; }
umask 022
mkdir -p "$R" && cd "$W" && tar xzf - || { say error write; exit 0; }
if [ -d .run/source.new/ctx ]; then rm -rf source && mv .run/source.new/ctx source; fi
rm -rf .run/source.new
chmod 700 "$R/run"
# Keep the folder of the 20 newest scripts.
ls -1t .run | tail -n +21 | while read -r old; do rm -rf ".run/$old"; done
say ok 1
`

// The script runs in its own session and writes to a file. It survives a lost
// connection, and a second call can follow it from the start.
const scriptRun = `umask 022
cd "$W" 2>/dev/null || { say error folder; exit 0; }
if [ "$MODE" = start ]; then
 [ -e "$R/pid" ] && { say error started; exit 0; }
 : > "$R/log"
 if command -v setsid >/dev/null 2>&1; then
  setsid sh -c 'echo $$ > "$1/pid"; cd "$2"; "$1/run" </dev/null >> "$1/log" 2>&1; echo $? > "$1/exit.new"; mv "$1/exit.new" "$1/exit"' sh "$R" "$W" >/dev/null 2>&1 </dev/null &
 else
  perl -e 'use POSIX (); POSIX::setsid(); exec @ARGV' sh -c 'echo $$ > "$1/pid"; cd "$2"; "$1/run" </dev/null >> "$1/log" 2>&1; echo $? > "$1/exit.new"; mv "$1/exit.new" "$1/exit"' sh "$R" "$W" >/dev/null 2>&1 </dev/null &
 fi
fi
[ -e "$R/log" ] || { say error folder; exit 0; }
off=0; gone=0; tick=0
while :; do
 over=0; [ -e "$R/exit" ] && over=1
 size=$(wc -c < "$R/log" | tr -d ' ')
 if [ "$size" -gt "$off" ]; then tail -c "+$((off+1))" "$R/log" | head -c "$((size-off))"; off=$size; fi
 [ $over = 1 ] && break
 p=$(cat "$R/pid" 2>/dev/null)
 if [ -n "$p" ] && ! kill -0 "$p" 2>/dev/null; then
  gone=$((gone+1)); [ $gone -ge 4 ] && { say error gone; exit 0; }
 fi
 tick=$((tick+1)); if [ $tick -lt 20 ]; then sleep 0.2 2>/dev/null || sleep 1; else sleep 1; fi
done
say exit "$(cat "$R/exit")"
`

const scriptStop = `p=$(cat "$R/pid" 2>/dev/null)
# Shells disagree on how to signal a process group, so try both forms and
# believe only what is left running.
hit() { kill "-$1" "-$p" 2>/dev/null || kill -s "$1" -- "-$p" 2>/dev/null; }
if [ -n "$p" ] && [ ! -e "$R/exit" ]; then
 hit TERM; n=0
 while hit 0 && [ $n -lt 8 ]; do n=$((n+1)); sleep 1; done
 hit KILL; sleep 0.2 2>/dev/null
 if hit 0; then say error alive; exit 0; fi
 [ -e "$R/exit" ] || echo 143 > "$R/exit"
fi
say ok 1
`

func (w *flowWork) scriptCommand(ctx context.Context, c flowScript, mode, script string) (*exec.Cmd, string, error) {
	mark := "::" + flowID() + " "
	app := firstOf(w.App, shipAppName(w.Name, w.ID))
	vars := [][2]string{{"MARK", mark}, {"NAME", app}, {"ID", c.ID}, {"MODE", mode}}
	var head strings.Builder
	for _, v := range vars {
		head.WriteString(v[0] + "=" + shipQuote(v[1]) + "\n")
	}
	// Names of things Drydock already manages, for scripts that need them.
	give := [][2]string{{"DRYDOCK_ENVIRONMENT", w.Config.Environment}}
	if r := w.Release; r != nil && w.Config.ships() {
		name := "dd-" + w.App + "-" + r.Environment
		give = append(give, [2]string{"DRYDOCK_APP", name}, [2]string{"DRYDOCK_PORT", strconv.Itoa(r.HostPort)})
	}
	for _, v := range give {
		head.WriteString("export " + v[0] + "=" + shipQuote(v[1]) + "\n")
	}
	if w.Release != nil && w.Config.ships() {
		head.WriteString("export DRYDOCK_APP_ENV=\"$HOME/.drydock/apps/$DRYDOCK_APP/env\"\n")
	}
	full := head.String() + scriptPrelude + script
	if c.Where != "this computer" {
		profile, err := flowProfile(w.Target)
		if err != nil {
			return nil, "", errors.New("The saved SSH profile changed. Reconnect the server before continuing.")
		}
		args := append([]string{"-o", "ServerAliveInterval=15", "-o", "ServerAliveCountMax=8"}, profile.args()...)
		cmd := exec.CommandContext(ctx, "/usr/bin/ssh", append(args, "exec /bin/sh -c "+shipQuote(full))...)
		cmd.Env = append(os.Environ(), "LC_ALL=C")
		return cmd, mark, nil
	}
	cmd := exec.CommandContext(ctx, "/bin/sh", "-c", full)
	for _, k := range []string{"HOME", "USER", "SHELL", "TMPDIR", "SSH_AUTH_SOCK", "DOCKER_HOST", "DOCKER_CONFIG", "XDG_RUNTIME_DIR", "KUBECONFIG", "HTTPS_PROXY", "HTTP_PROXY", "NO_PROXY", "SSL_CERT_FILE"} {
		if v := os.Getenv(k); v != "" {
			cmd.Env = append(cmd.Env, k+"="+v)
		}
	}
	if t := w.Target; t != nil && t.Target == cloudTarget {
		cmd.Env = append(cmd.Env, "AWS_PROFILE="+t.AWSProfile, "AWS_REGION="+t.Region, "AWS_DEFAULT_REGION="+t.Region, "AWS_PAGER=")
	}
	cmd.Env = append(cmd.Env, "PATH=/usr/bin:/bin:/usr/sbin:/sbin:/opt/homebrew/bin:/usr/local/bin")
	return cmd, mark, nil
}

// callScript runs one of the fixed scripts above and separates its results
// from the output of the person's script.
func (w *flowWork) callScript(ctx context.Context, c flowScript, mode, script string, stdin io.Reader, onLine func(string)) (shipReport, error) {
	cmd, mark, err := w.scriptCommand(ctx, c, mode, script)
	if err != nil {
		return nil, err
	}
	cmd.Stdin, cmd.WaitDelay = stdin, 5*time.Second
	report := shipReport{}
	pr, pw := io.Pipe()
	cmd.Stdout, cmd.Stderr = pw, pw
	done := make(chan struct{})
	go func() {
		defer close(done)
		scan := bufio.NewReaderSize(pr, 64<<10)
		blank := 0
		for {
			line, err := scan.ReadString('\n')
			ended := strings.HasSuffix(line, "\n")
			line = strings.TrimRight(line, "\r\n")
			if i := strings.LastIndexByte(line, '\r'); i >= 0 {
				line = line[i+1:]
			}
			if v, ok := strings.CutPrefix(line, mark); ok {
				key, value, _ := strings.Cut(v, "=")
				report[key] = value
				blank = 0
			} else if line == "" && ended {
				blank++
			} else if line != "" && onLine != nil {
				for ; blank > 0; blank-- {
					onLine("")
				}
				onLine(flowClip(cleanTerminalLine(line), 2000))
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
		return report, ctx.Err()
	}
	if err != nil && len(report) == 0 {
		return report, errShipLost
	}
	return report, nil
}

func (w *flowWork) scriptArchive(c flowScript, out io.Writer) error {
	gz := gzip.NewWriter(out)
	t := tar.NewWriter(gz)
	add := func(name string, mode int64, data []byte) error {
		if err := t.WriteHeader(&tar.Header{Name: name, Mode: mode, Size: int64(len(data)), Typeflag: tar.TypeReg, Format: tar.FormatPAX}); err != nil {
			return err
		}
		_, err := t.Write(data)
		return err
	}
	if err := add(".run/"+c.ID+"/run", 0700, []byte(c.Body)); err != nil {
		return err
	}
	for _, name := range sortedKeys(c.Files) {
		mode := int64(0644)
		if strings.HasPrefix(c.Files[name], "#!") {
			mode = 0755
		}
		if err := add(name, mode, []byte(c.Files[name])); err != nil {
			return err
		}
	}
	if c.Source {
		// The same filtered copy that a build receives, for the whole project.
		all := *w
		all.Recipe = &flowRecipe{Context: "."}
		var raw bytes.Buffer
		if _, _, err := all.shipArchive(&raw); err != nil {
			return err
		}
		in, err := gzip.NewReader(&raw)
		if err != nil {
			return err
		}
		for r := tar.NewReader(in); ; {
			h, err := r.Next()
			if err == io.EOF {
				break
			}
			if err != nil {
				return err
			}
			h.Name = path.Join(".run/source.new", h.Name)
			if err = t.WriteHeader(h); err != nil {
				return err
			}
			if _, err = io.Copy(t, r); err != nil {
				return err
			}
		}
	}
	if err := t.Close(); err != nil {
		return err
	}
	return gz.Close()
}

func (w *flowWork) execScript(ctx context.Context, c flowScript, mode string) (state string, exit int, output string) {
	l := &scriptLog{w: w, id: c.ID}
	fail := func(message string) (string, int, string) {
		l.line(message)
		return "failed", 1, l.text()
	}
	if mode == "start" {
		var packed bytes.Buffer
		if err := w.scriptArchive(c, &packed); err != nil {
			return fail("The files could not be prepared. " + err.Error() + " Nothing ran.")
		}
		report, err := w.callScript(ctx, c, mode, scriptUpload, &packed, l.line)
		if ctx.Err() != nil {
			return "stopped", 0, l.text()
		}
		if err != nil || report["ok"] != "1" {
			return fail("The working folder could not be written on " + c.Where + ". Nothing ran.")
		}
	}
	stop := make(chan struct{})
	go l.pump(stop)
	report, err := w.callScript(ctx, c, mode, scriptRun, nil, l.line)
	close(stop)
	if ctx.Err() != nil {
		why := "Stopped by you."
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			why = "Stopped after 60 minutes."
		}
		quit, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if report, err := w.callScript(quit, c, mode, scriptStop, nil, nil); err != nil || report["ok"] != "1" {
			l.line("Drydock asked it to stop but could not confirm it. Check it on " + c.Where + ".")
			return "unknown", 0, l.text()
		}
		l.line(why)
		return "stopped", 143, l.text()
	}
	if code, bad := strconv.Atoi(report["exit"]); err == nil && bad == nil {
		if code == 0 {
			return "done", 0, l.text()
		}
		return "failed", code, l.text()
	}
	switch report["error"] {
	case "folder":
		return fail("This script is no longer in the working folder on " + c.Where + ".")
	case "gone":
		return fail("The script ended without a result. The machine may have restarted.")
	}
	return "unknown", 0, l.text()
}

// scriptLog shows output as it arrives. Each update rewrites the project file,
// so lines are collected first.
type scriptLog struct {
	sync.Mutex
	w     *flowWork
	id    string
	shown int
	full  bytes.Buffer
}

func (l *scriptLog) line(s string) {
	if sensitiveFlow(s) {
		s = "[Sensitive output omitted]"
	}
	l.Lock()
	defer l.Unlock()
	if l.full.Len() < 4<<20 {
		l.full.WriteString(s + "\n")
	}
}

func (l *scriptLog) text() string {
	l.Lock()
	defer l.Unlock()
	return l.full.String()
}

func (l *scriptLog) pump(stop chan struct{}) {
	tick := time.NewTicker(700 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-stop:
			return
		case <-tick.C:
			text := l.text()
			if len(text) == l.shown {
				continue
			}
			l.shown = len(text)
			p := l.w.project
			p.Lock()
			if s := p.scriptAt(l.id); s != nil && s.State == "running" {
				s.Output = lastBytes(text, scriptOutputMax)
				p.Seq++
				_ = p.save()
			}
			p.Unlock()
		}
	}
}

// scriptContext gives the model the recent scripts and what they printed.
func (p *flowProject) scriptContext(data map[string]any) {
	var out []flowMap
	recent := lastFlow(p.Scripts, 6)
	for i, s := range recent {
		if s.State == "dismissed" {
			continue
		}
		newest := i == len(recent)-1
		m := flowMap{"title": s.Title, "state": s.State, "on": firstOf(s.Where, s.On), "writtenBy": s.By}
		if s.Ended != nil {
			m["exitCode"] = s.Exit
		}
		m["script"] = flowClip(s.Body, map[bool]int{true: 4000, false: 500}[newest])
		if newest && len(s.Files) > 0 {
			files := flowMap{}
			for _, name := range sortedKeys(s.Files) {
				files[name] = flowClip(s.Files[name], 2500)
			}
			m["files"] = files
		}
		if s.Output != "" {
			if s.Share {
				m["output"] = lastBytes(safeFlowText(s.Output), map[bool]int{true: 9000, false: 900}[newest])
			} else {
				m["output"] = "Not shared by the person."
			}
		}
		out = append(out, m)
	}
	if len(out) > 0 {
		data["scripts"] = out
	}
	if p.AutoRead {
		data["readOnlyChecksRunAtOnce"] = true
	}
}

const scriptPrompt = `

Doing work with scripts
You are the person's hands on the machine. Building and releasing this project is built in. For everything else, write a script: installing or configuring software, Docker Compose, Ansible, OpenTofu or Terraform, kubectl and Helm, nginx, systemd, cron, CI runners, databases, backups, users, networking, performance, debugging and looking around. Never answer such a request with commands to copy. Propose a script, and Drydock runs it after the person approves.
Write one or two sentences first: what it does and why. Then, on its own line, DRYDOCK_SCRIPT and a JSON object with Title (under 8 words), Why, On ("server", or "computer" for tools that belong on the person's own computer, such as the AWS command line), Source (true when it needs the project's code, which is then in source/), and Undo (how to reverse it, if it changes something). After that, one code block with the script. Then one code block per file it needs, opened with the language and file:NAME, for example ` + "```yaml file:compose.yml" + `. Files go into the working folder, where the script starts. Put configuration in files, not in echo commands, so it can be reviewed and kept.
Rules for scripts:
- One script per answer. Do one useful piece of work, then read its result before the next. When you do not know the state of the machine, look first with a script that only reads.
- bash with set -euo pipefail, no prompts, safe to run twice, and end with a command that proves it worked. Use sudo -n when root is needed. Install what is missing first, from the system's package manager or the vendor's official source, for the machine in machine.
- The working folder is kept between scripts, so tool state and earlier files are still there. scripts lists what already ran and what it printed. Do not repeat work that succeeded.
- For Terraform, OpenTofu, Ansible, Helm and Kubernetes, show the plan, diff or check mode first. Apply in the next script, after the person has seen it.
- Never write a secret value. Generate one on the machine into a file with mode 600, or read it from a variable or from $DRYDOCK_APP_ENV, and never print it. $DRYDOCK_APP and $DRYDOCK_PORT name the released container and its port on 127.0.0.1.
- Before anything that deletes data, take a backup in the same script and say where it is.
- Do not say that a script ran unless scripts shows its result. Do not use DRYDOCK_SCRIPT for questions, or for a build, test, release, restart or rollback of this project.
- When the request is finished, say so in one sentence without another script.`
