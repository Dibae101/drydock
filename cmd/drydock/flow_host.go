package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// Only the shipped catalog may contribute package names or executable probes.
// Local catalog additions are explanatory until an adapter is registered.
func hostTools(c flowConfig) []string {
	ids := slices.Clone(c.Tools)
	if c.CI == "jenkins" {
		ids = append(ids, "jenkins")
	}
	if c.Docker || c.ships() {
		ids = append(ids, "docker")
	}
	slices.Sort(ids)
	return slices.Compact(ids)
}
func shippedTool(id string) integration {
	for _, tool := range integrations {
		if tool.ID == id {
			return tool
		}
	}
	return integration{}
}

type flowMap = map[string]any

func flowPlaybook(c flowConfig) []flowMap {
	var tasks []flowMap
	add := func(name, module string, args flowMap) {
		tasks = append(tasks, flowMap{"name": name, "ansible.builtin." + module: args})
	}
	add("Require Ubuntu with systemd", "assert", flowMap{"that": []string{"ansible_facts['distribution'] == 'Ubuntu'", "ansible_facts['service_mgr'] == 'systemd'", "ansible_facts['distribution_major_version'] | int >= 22"}})
	packages := []string{}
	for _, id := range hostTools(c) {
		tool := shippedTool(id)
		if tool.Mode == "apt" && tool.pkg != "" {
			packages = append(packages, tool.pkg)
		}
		if id == "docker" {
			packages = append(packages, "docker.io", "docker-buildx")
		}
	}
	if c.CI == "jenkins" {
		add("Inspect installed packages", "package_facts", flowMap{"manager": "auto"})
		add("Protect existing Jenkins installations", "assert", flowMap{"that": []string{"'jenkins' not in ansible_facts['packages']"}})
		packages = append(packages, "ca-certificates", "openjdk-21-jre-headless", "fontconfig")
	}
	if len(packages) > 0 {
		add("Install selected Ubuntu packages", "apt", flowMap{"name": packages, "state": "present", "update_cache": true, "cache_valid_time": 3600, "allow_change_held_packages": false, "fail_on_autoremove": true})
	}
	if c.Docker || c.ships() {
		add("Start Docker", "systemd_service", flowMap{"name": "docker", "state": "started", "enabled": true})
	}
	if c.CI == "jenkins" {
		add("Prepare the apt keyring", "file", flowMap{"path": "/etc/apt/keyrings", "state": "directory", "mode": "0755"})
		add("Download Jenkins signing key", "get_url", flowMap{"url": "https://pkg.jenkins.io/debian-stable/jenkins.io-2026.key", "dest": "/etc/apt/keyrings/jenkins-keyring.asc", "mode": "0644"})
		add("Register Jenkins LTS repository", "apt_repository", flowMap{"repo": "deb [signed-by=/etc/apt/keyrings/jenkins-keyring.asc] https://pkg.jenkins.io/debian-stable binary/", "filename": "jenkins", "state": "present"})
		add("Create private service configuration", "file", flowMap{"path": "/etc/systemd/system/jenkins.service.d", "state": "directory", "mode": "0755"})
		add("Bind Jenkins to loopback before first start", "copy", flowMap{"dest": "/etc/systemd/system/jenkins.service.d/90-drydock.conf", "mode": "0644", "content": "[Service]\nEnvironment=\"JENKINS_LISTEN_ADDRESS=127.0.0.1\"\nEnvironment=\"JENKINS_PORT=8080\"\n"})
		add("Download and install Jenkins LTS without autostart", "apt", flowMap{"name": "jenkins", "state": "present", "policy_rc_d": 101, "fail_on_autoremove": true})
		add("Start private Jenkins", "systemd_service", flowMap{"name": "jenkins", "daemon_reload": true, "enabled": true, "state": "started"})
		add("Verify Jenkins login over loopback", "uri", flowMap{"url": "http://127.0.0.1:8080/login", "status_code": 200, "use_proxy": false, "follow_redirects": "none"})
	}
	return []flowMap{{"name": "Drydock managed host", "hosts": "managed", "become": true, "gather_facts": true, "tasks": tasks}}
}
func flowAnsible() string {
	if f, e := exec.LookPath("ansible-playbook"); e == nil && filepath.IsAbs(f) {
		return f
	}
	paths := []string{"/opt/homebrew/bin/ansible-playbook", "/usr/local/bin/ansible-playbook"}
	if home, err := os.UserConfigDir(); err == nil && filepath.IsAbs(home) {
		paths = append(paths, filepath.Join(home, "Drydock", "ansible", "bin", "ansible-playbook"))
	}
	for _, f := range paths {
		if st, e := os.Stat(f); e == nil && st.Mode().IsRegular() && st.Mode().Perm()&0111 != 0 {
			return f
		}
	}
	return ""
}
func flowProfile(t *targetCheck) (sshProfile, error) {
	prof, ok, err := boundSSHProfile(t.Target, t.SSHScope, t.SSHAuth)
	if err != nil || !ok || !terminalProfileMatches(prof, t.Target, t.SSHScope, t.SSHAuth) {
		return sshProfile{}, errDifferentSSHProfile
	}
	return prof, nil
}

// Probes have fixed, read-only output. No repository or model strings are
// interpolated into commands. Existing Jenkins controllers are never adopted.
func (w *flowWork) hostCheck(ctx context.Context) (string, error) {
	t := w.Target
	missing := []string{}
	for _, id := range hostTools(w.Config) {
		tool := shippedTool(id)
		if id == "jenkins" && w.ticket == nil {
			if bridge, e := w.bridge(id); e == nil {
				obs, e := w.readMCP(ctx, bridge)
				if e != nil || !obs.Healthy {
					return "", errors.New("The registered Jenkins MCP bridge did not confirm controller health. No new controller was installed.")
				}
				w.log("result", id, "Registered Jenkins controller verified through MCP.")
				continue
			}
		}
		if tool.executable == "" && id != "jenkins" {
			return "", fmt.Errorf("%s requires a registered adapter. No installation was requested.", id)
		}
		script := "command -v '" + tool.executable + "' >/dev/null 2>&1 && echo found || echo missing"
		description := "command -v " + tool.executable
		if id == "jenkins" {
			description = "Inspect Jenkins service and private listener on 127.0.0.1:8080"
			script = `if command -v jenkins >/dev/null || test -d /var/lib/jenkins || systemctl cat jenkins >/dev/null 2>&1; then
 if systemctl is-active --quiet jenkins && ss -lntH 'sport = :8080' | awk '{print $4}' | grep -qx '127.0.0.1:8080' && ! ss -lntH 'sport = :8080' | awk '{print $4}' | grep -qvx '127.0.0.1:8080'; then echo found; else echo existing; fi
elif command -v ss >/dev/null && test -n "$(ss -lntH 'sport = :8080')"; then echo occupied; else echo missing; fi`
		} else if id == "docker" {
			description = "docker info · daemon connectivity"
			// A fresh install leaves Docker usable through sudo only. The driver
			// uses the same fallback, so this is a working installation.
			script = "if command -v docker >/dev/null; then { docker info >/dev/null 2>&1 || sudo -n docker info >/dev/null 2>&1; } && echo found || echo existing; else echo missing; fi"
		}
		w.log("command", id, description)
		res, e := executeBoundTargetCommand(ctx, t.Target, script, t.SSHScope, t.SSHAuth)
		if e != nil || res.Status != "completed" {
			return "", fmt.Errorf("Could not verify %s on this target.", id)
		}
		switch strings.TrimSpace(res.Output) {
		case "found":
			w.log("result", id, tool.Label+" detected on the selected machine.")
		case "existing":
			return "", fmt.Errorf("An existing %s installation needs attention. Check service health, permissions and network binding before continuing.", id)
		case "occupied":
			return "", errors.New("Port 8080 is occupied. No service was changed.")
		case "missing":
			w.log("result", id, tool.Label+" is missing.")
			if id != "docker" && id != "jenkins" && tool.Mode != "apt" {
				return "", fmt.Errorf("%s has no managed installer. See %s", id, tool.Guide)
			}
			missing = append(missing, id)
		default:
			return "", errors.New("Unexpected host check output.")
		}
	}
	return strings.Join(missing, ", "), nil
}
func validateHostPlan(ctx context.Context, bin string, playbook []byte) error {
	dir, err := os.MkdirTemp("", "drydock-validate-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	if e := writeFlow(dir, "site.json", playbook); e != nil {
		return e
	}
	cmd := exec.CommandContext(ctx, bin, "--syntax-check", "-i", "managed,", "site.json")
	cmd.Dir = dir
	cmd.Env = ansibleEnv(dir, bin)
	if cmd.Run() != nil {
		return errors.New("Ansible could not validate this playbook. Check the local Ansible version and modules.")
	}
	return nil
}
func ansibleEnv(dir, bin string) []string {
	return []string{"HOME=" + dir, "PATH=" + filepath.Dir(bin) + ":/usr/bin:/bin:/usr/local/bin:/opt/homebrew/bin", "ANSIBLE_HOST_KEY_CHECKING=True", "ANSIBLE_NOCOLOR=1", "ANSIBLE_SSH_EXECUTABLE=/usr/bin/ssh", "LC_ALL=C.UTF-8"}
}

// Build the inventory from the freshly bound local profile. No callbacks,
// inventory or plugins from the source checkout are loaded.
func stageInventory(dir, name string, prof sshProfile) error {
	for _, s := range []string{prof.Key, prof.Trust, prof.User} {
		if strings.ContainsAny(s, "'\"{}!#\\\n\r\t") {
			return errors.New("This SSH profile needs an Ansible-compatible identity and known-hosts path.")
		}
	}
	args := prof.args()
	args = args[:len(args)-6]
	for i, s := range args {
		args[i] = "'" + s + "'"
	}
	host := flowMap{"ansible_connection": "ssh", "ansible_host": prof.Host, "ansible_user": prof.User, "ansible_port": prof.Port, "ansible_ssh_args": strings.Join(args, " "), "ansible_python_interpreter": "/usr/bin/python3"}
	return writeFlow(dir, "inventory.yml", prettyFlow(flowMap{"all": flowMap{"hosts": flowMap{name: host}}}))
}

func (w *flowWork) applyHost(ctx context.Context) error {
	prof, err := flowProfile(w.Target)
	if err != nil {
		return err
	}
	bin := flowAnsible()
	if bin == "" {
		return errors.New("Install Ansible on the computer running Drydock first.")
	}
	dir, err := os.MkdirTemp("", "drydock-host-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	if err := stageInventory(dir, "managed", prof); err != nil {
		return err
	}
	if writeFlow(dir, "site.json", w.playbook) != nil {
		return errors.New("Could not stage approved Ansible inputs.")
	}
	var plays []struct{ Tasks []struct{ Name string } }
	if json.Unmarshal(w.playbook, &plays) != nil || len(plays) != 1 {
		return errChanged
	}
	cmd := exec.CommandContext(ctx, bin, "-i", "inventory.yml", "site.json")
	cmd.Dir = dir
	cmd.Env = ansibleEnv(dir, bin)
	if prof.Agent {
		cmd.Env = append(cmd.Env, "SSH_AUTH_SOCK="+os.Getenv("SSH_AUTH_SOCK"))
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	w.log("command", "ansible", "ansible-playbook -i inventory.yml site.json")
	if cmd.Start() != nil {
		return errors.New("Could not start Ansible.")
	}
	scan := bufio.NewScanner(out)
	task := "Gather host facts"
	for scan.Scan() {
		line := scan.Text()
		if strings.HasPrefix(line, "TASK [") {
			for _, t := range plays[0].Tasks {
				if strings.HasPrefix(line, "TASK ["+t.Name+"]") {
					task = t.Name
					w.log("running", "ansible", task)
				}
			}
		} else if strings.HasPrefix(line, "changed: [managed]") || strings.HasPrefix(line, "ok: [managed]") {
			w.log("result", "ansible", task+" · "+strings.Split(line, ":")[0])
		}
	}
	if scan.Err() != nil {
		_ = cmd.Process.Kill()
	}
	if cmd.Wait() != nil || scan.Err() != nil {
		return fmt.Errorf("Ansible interrupted at %q. Check Python, sudo and host state before retrying.", task)
	}
	return nil
}
func (w *flowWork) host(ctx context.Context) flowOutcome {
	if w.ticket != nil {
		missing, err := w.hostCheck(ctx)
		if err != nil || missing != w.ticket.missing {
			return flowBlocked("Host state changed. Inspect the target and review again.")
		}
		if err = w.applyHost(ctx); err != nil {
			return flowUnknown(err.Error())
		}
	}
	missing, err := w.hostCheck(ctx)
	if err != nil {
		return flowBlocked(err.Error())
	}
	if missing == "" {
		return flowDone("Verified selected tools on the target.")
	}
	if w.ticket != nil {
		return flowUnknown("Installation returned but verification is incomplete for " + missing + ".")
	}
	if !isSSHTarget(w.Target.Target) {
		return flowBlocked("Missing " + missing + ". Managed installation requires a verified Ubuntu SSH target.")
	}
	w.log("command", "ansible", "Check Ubuntu, Python, systemd and noninteractive privileges")
	const readiness = `if grep -qx 'ID=ubuntu' /etc/os-release && command -v python3 >/dev/null && command -v ss >/dev/null && test -d /run/systemd/system && (test "$(id -u)" = 0 || sudo -n -l >/dev/null 2>&1); then echo ready; else echo unavailable; fi`
	ready, e := executeBoundTargetCommand(ctx, w.Target.Target, readiness, w.Target.SSHScope, w.Target.SSHAuth)
	if e != nil || ready.Status != "completed" || strings.TrimSpace(ready.Output) != "ready" {
		return flowBlocked("This playbook needs Ubuntu, Python 3, systemd, ss and noninteractive sudo. Check host permissions.")
	}
	if flowAnsible() == "" {
		return flowBlocked("Missing " + missing + ". Install ansible-playbook on the Drydock computer to apply the generated playbook.")
	}
	prof, err := flowProfile(w.Target)
	if err != nil {
		return flowBlocked(err.Error())
	}
	if w.Config.CI == "jenkins" && !strings.Contains(missing, "jenkins") {
		return flowBlocked("Existing Jenkins is protected. Configure the remaining packages separately.")
	}
	w.log("command", "ansible", "ansible-playbook --syntax-check -i managed, site.json")
	if e := validateHostPlan(ctx, flowAnsible(), w.playbook); e != nil {
		return flowBlocked(e.Error())
	}
	w.log("result", "ansible", "Generated playbook passed syntax validation.")
	return flowApproval("Apply host configuration", "Install "+missing+" on "+prof.User+"@"+prof.label()+" using Ansible with sudo. Review hosts/site.json for packages, service starts and repository changes. No automatic uninstall.", flowTicket{missing: missing}, time.Now().Add(5*time.Minute))
}
