package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"drydock/internal/changegate"
)

const aptFlags = "-o APT::Get::AllowUnauthenticated=false -o Acquire::AllowInsecureRepositories=false --no-install-recommends --no-remove"
const ubuntuGuard = `set -eu
export LC_ALL=C
. /etc/os-release
[ "$ID" = ubuntu ] && [ "$(uname -m)" = x86_64 ]
`

type integrationPackage struct{ release, pkg, version, transaction string }
type integrationPlan struct {
	ID, Tool, Target, Host, State, Detail, Package, Recipe, Digest string
	Warning                                                        string
	Terminal                                                       []dockerTerminalEvent
	spec                                                           integrationPackage
	scope                                                          changegate.Scope
	validated, dryRun                                              changegate.Check
}
type integrationInstallDeps struct {
	resolve       func(string) ([]string, string, string, error)
	resolveScoped func(string, string, string) ([]string, string, string, error)
	remote        func(context.Context, []string, string, ...string) (string, error)
	rehearse      func(context.Context, integrationPackage) error
}

func candidateScript(i integration) string {
	return ubuntuGuard + fmt.Sprintf(`
if command -v '%s' >/dev/null 2>&1; then printf 'present\n'; exit 0; fi
printf '%%s\n' "$VERSION_ID"
apt-cache policy '%s' | awk '/Candidate:/ {print $2; exit}'
`, i.executable, i.pkg)
}
func aptSimulation(s integrationPackage) string {
	return "apt-get -s " + aptFlags + " install '" + s.pkg + "=" + s.version + "'"
}
func simulationLines(raw string) (string, error) {
	if len(raw) > 32<<10 {
		return "", fmt.Errorf("simulation output too long")
	}
	var lines []string
	for _, line := range strings.Split(raw, "\n") {
		if strings.HasPrefix(line, "Remv ") || strings.HasPrefix(line, "Purg ") {
			return "", fmt.Errorf("package removal not permitted")
		}
		if strings.HasPrefix(line, "Inst ") {
			// APT encloses the candidate version and source in parentheses.
			// Match only package and version; preserve order to fail closed on drift.
			name, version, ok := parseInstallLine(line)
			if !ok {
				return "", fmt.Errorf("unrecognized APT transaction")
			}
			lines = append(lines, name+" "+version)
		}
	}
	if len(lines) == 0 || len(lines) > 200 {
		return "", fmt.Errorf("no bounded installation was found")
	}
	return strings.Join(lines, "\n"), nil
}
func parseInstallLine(line string) (string, string, bool) {
	a := strings.Fields(line)
	if len(a) < 3 || a[0] != "Inst" {
		return "", "", false
	}
	name := a[1]
	if strings.ContainsAny(name, "'\"; `$\\") {
		return "", "", false
	}
	for _, part := range a[2:] {
		if strings.HasPrefix(part, "(") {
			version := strings.TrimSuffix(strings.TrimPrefix(part, "("), ")")
			return name, version, packageVersion.MatchString(version)
		}
	}
	return "", "", false
}
func verifyPackageScript(i integration) string {
	return fmt.Sprintf("set -eu\ncommand -v '%s' >/dev/null 2>&1\ndpkg-query -W -f='${db:Status-Status} ${Version}\\n' '%s'\n", i.executable, i.pkg)
}
func approvedIntegrationRecipe(i integration, s integrationPackage) string {
	return ubuntuGuard + fmt.Sprintf(`
[ "$VERSION_ID" = '%s' ]
if [ "$(dpkg-query -W -f='${db:Status-Status} ${Version}' '%s' 2>/dev/null || true)" = 'installed %s' ] &&
 command -v '%s' >/dev/null 2>&1; then
 printf 'unchanged\n'
 exit 0
fi
simulation=$(%s)
actual=$(printf '%%s\n' "$simulation" | awk '
 /^Remv |^Purg / { bad=1 }
 /^Inst / { for(i=3;i<=NF;i++) if($i ~ /^\(/){v=$i;sub(/^\(/,"",v);sub(/\)$/,"",v);print $2 " " v;break} }
 END { if(bad)exit 1 }
')
[ "$actual" = '%s' ]
sudo -n env DEBIAN_FRONTEND=noninteractive apt-get -y %s install '%s=%s' >/dev/null
printf 'applied\n'
`, s.release, s.pkg, s.version, i.executable, aptSimulation(s), s.transaction, aptFlags, s.pkg, s.version)
}
func rehearseIntegrationPackage(ctx context.Context, s integrationPackage) error {
	image, cli, socket := os.Getenv("DRYDOCK_DOCKER_REHEARSAL_IMAGE_ID"), os.Getenv("DRYDOCK_DOCKER_REHEARSAL_CLI"), os.Getenv("DRYDOCK_DOCKER_REHEARSAL_SOCKET")
	if !imageDigest.MatchString(image) || !filepath.IsAbs(cli) || !filepath.IsAbs(socket) {
		return fmt.Errorf("Configure a pinned local Ubuntu rehearsal before approving an install.")
	}
	if info, err := os.Stat(socket); err != nil || info.Mode()&os.ModeSocket == 0 {
		return fmt.Errorf("The configured local rehearsal socket is unavailable.")
	}
	script := ubuntuGuard + "[ \"$VERSION_ID\" = '" + s.release + "' ]\n" + aptSimulation(s)
	cmd := exec.CommandContext(ctx, cli, "--host", "unix://"+socket, "run", "--rm", "--pull=never", "--platform=linux/amd64", "--network=none", "--read-only", "--cap-drop=ALL", "--security-opt=no-new-privileges", "--pids-limit=64", "--memory=256m", "--user=65534:65534", "--entrypoint=/bin/sh", image, "-c", script)
	cmd.Env = []string{"PATH=/usr/bin:/bin"}
	var output boundedTerminalWriter
	cmd.Stdout = &output
	if err := cmd.Run(); err != nil || output.truncated {
		return fmt.Errorf("The local Ubuntu rehearsal did not pass. Approval stays locked.")
	}
	actual, err := simulationLines(string(output.text))
	if err != nil || actual != s.transaction {
		return fmt.Errorf("Local and server package transactions differ. Approval stays locked.")
	}
	return nil
}
func registerIntegrationInstaller(mux *http.ServeMux, d integrationInstallDeps) {
	var mu sync.Mutex
	plans := map[string]*integrationPlan{}
	planning := make(chan struct{}, 2)
	mux.HandleFunc("POST /api/integrations/plan", func(w http.ResponseWriter, r *http.Request) {
		if !dockerLocalOrigin(r) {
			http.Error(w, "Local workspace request required.", 403)
			return
		}
		var in struct{ Target, ID, Profile, Auth string }
		if !decodeLocalJSON(w, r, &in) {
			return
		}
		i, ok := getIntegration(in.ID)
		if !ok || !validIntegrationTarget(in.Target) {
			http.Error(w, "Choose a registered tool and target.", 400)
			return
		}
		p := integrationPlan{Tool: i.Label, Target: in.Target, State: "blocked"}
		reply := func(detail string) { p.Detail = detail; conversationJSON(w, p) }
		if i.Mode != "apt" {
			reply("This tool has no enabled Ubuntu package installer. Use its dedicated workflow or setup guide.")
			return
		}
		if in.Target == "local" {
			reply("Automatic package application requires a configured Ubuntu x86-64 SSH target, not this computer.")
			return
		}
		select {
		case planning <- struct{}{}:
			defer func() { <-planning }()
		default:
			http.Error(w, "Install planning is busy.", 429)
			return
		}
		resolve := d.resolve
		if in.Profile != "" || in.Auth != "" {
			if d.resolveScoped == nil || !isSSHTarget(in.Target) || !profileScopePattern.MatchString(in.Profile) || (in.Auth != "agent" && in.Auth != "key") {
				http.Error(w, "The selected SSH profile is not valid.", 409)
				return
			}
			resolve = func(target string) ([]string, string, string, error) {
				return d.resolveScoped(target, in.Profile, in.Auth)
			}
		}
		args, host, binding, err := resolve(in.Target)
		if err != nil {
			reply("No trusted SSH target is configured.")
			return
		}
		p.Host = host
		ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
		defer cancel()
		raw, err := d.remote(ctx, args, candidateScript(i))
		if err != nil {
			reply("Could not check the selected Ubuntu target. No changes made.")
			return
		}
		if raw == "present" {
			p.State = "unchanged"
			reply(i.Label + " was found on the selected target. No install was attempted; compatibility was not checked.")
			return
		}
		parts := strings.Fields(raw)
		if len(parts) != 2 || !ubuntuVersion.MatchString(parts[0]) || !packageVersion.MatchString(parts[1]) {
			reply("No exact package candidate was found in the target's configured APT sources.")
			return
		}
		p.spec = integrationPackage{release: parts[0], pkg: i.pkg, version: parts[1]}
		p.Package = i.pkg + "=" + parts[1]
		if i.ID == "caddy" {
			p.Warning = "The Caddy package may enable or start its HTTP service and listen on the target. This plan does not change firewall rules, DNS, or configure a route for your application."
		}

		const banner = "No packages were downloaded or installed."
		simulated, err := d.remote(ctx, args, ubuntuGuard+aptSimulation(p.spec))
		if err != nil {
			reply("Target package simulation did not pass. " + banner)
			return
		}
		p.spec.transaction, err = simulationLines(simulated)
		if err != nil {
			reply("Target package transaction could not be validated. " + banner)
			return
		}
		p.Recipe = approvedIntegrationRecipe(i, p.spec)
		syntax := exec.CommandContext(ctx, "/bin/sh", "-n")
		syntax.Stdin = strings.NewReader(p.Recipe)
		if err := syntax.Run(); err != nil {
			reply("The planned recipe did not pass local shell validation.")
			return
		}
		p.Digest = digestString(p.Recipe + "\x00" + in.ID)
		p.scope = changegate.Scope{Revision: digestString(p.Recipe), PlanDigest: p.Digest, TargetID: "ssh:" + binding, Operation: "host.configure"}
		p.validated = changegate.Check{Kind: "validate", Scope: p.scope, Passed: true, LocalOnly: true, RecordedAt: time.Now().UTC()}
		if err = d.rehearse(ctx, p.spec); err != nil {
			reply("Target simulation passed. " + err.Error())
			return
		}
		p.dryRun = changegate.Check{Kind: "dry_run", Scope: p.scope, Passed: true, LocalOnly: true, RecordedAt: time.Now().UTC()}
		id := make([]byte, 16)
		if _, err = rand.Read(id); err != nil {
			http.Error(w, "Could not bind the plan.", 500)
			return
		}
		p.ID = hex.EncodeToString(id)
		p.State = "awaiting-approval"
		p.Detail = "Local rehearsal matched the target package transaction. Review the exact code and target."
		mu.Lock()
		for id, old := range plans {
			if old.State != "installing" && time.Since(old.dryRun.RecordedAt) > time.Hour {
				delete(plans, id)
			}
		}
		if len(plans) >= 32 {
			mu.Unlock()
			http.Error(w, "Too many pending plans.", 429)
			return
		}
		stored := p
		plans[p.ID] = &stored
		mu.Unlock()
		conversationJSON(w, p)
	})
	mux.HandleFunc("POST /api/integrations/approve", func(w http.ResponseWriter, r *http.Request) {
		if !dockerLocalOrigin(r) {
			http.Error(w, "Local workspace request required.", 403)
			return
		}
		var in struct{ ID, Digest, Host string }
		if !decodeLocalJSON(w, r, &in) {
			return
		}
		mu.Lock()
		p := plans[in.ID]
		if p == nil || p.State != "awaiting-approval" || p.Digest != in.Digest || p.Host != in.Host || time.Since(p.dryRun.RecordedAt) > 10*time.Minute {
			mu.Unlock()
			http.Error(w, "Plan expired, changed, or was already used.", 409)
			return
		}
		args, host, binding, err := d.resolve(p.Target)
		now := time.Now().UTC()
		approval := changegate.Approval{Scope: p.scope, ApprovedAt: now, ExpiresAt: now.Add(10 * time.Minute)}
		if err != nil || host != p.Host || "ssh:"+binding != p.scope.TargetID || changegate.Eligible(now, p.scope, p.validated, p.dryRun, approval) != nil {
			mu.Unlock()
			http.Error(w, "The reviewed target or approval no longer matches.", 409)
			return
		}
		if _, busy := activePackageInstalls.LoadOrStore(host, true); busy {
			mu.Unlock()
			http.Error(w, "Another package install is active on this target.", 409)
			return
		}
		p.State, p.Detail = "installing", "Approved. Rechecking the package transaction before installing."
		p.Terminal = []dockerTerminalEvent{{At: now, Text: p.Detail}}
		snapshot := *p
		mu.Unlock()
		go func() {
			defer activePackageInstalls.Delete(host)
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
			output, applyErr := d.remote(ctx, args, snapshot.Recipe)
			cancel()
			mu.Lock()
			p.Terminal = append(append([]dockerTerminalEvent(nil), p.Terminal...), dockerTerminalEvent{At: time.Now().UTC(), Text: "Running an independent package and executable check."})
			mu.Unlock()
			i, _ := getIntegrationTool(snapshot.Tool)
			verifyCtx, finish := context.WithTimeout(context.Background(), 12*time.Second)
			got, verifyErr := d.remote(verifyCtx, args, verifyPackageScript(i))
			finish()
			mu.Lock()
			defer mu.Unlock()
			if applyErr == nil && verifyErr == nil && got == "installed "+p.spec.version && (output == "applied" || output == "unchanged") {
				if output == "unchanged" {
					p.State, p.Detail = "unchanged", "The approved package version was already present. No changes made."
				} else {
					p.State, p.Detail = "verified", "Verified the installed package version and executable."
				}
			} else {
				p.State, p.Detail = "unverified", "The requested package was not independently verified. Check the target before retrying."
			}
			p.Terminal = append(append([]dockerTerminalEvent(nil), p.Terminal...), dockerTerminalEvent{At: time.Now().UTC(), Text: p.Detail})
		}()
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(202)
		conversationJSON(w, snapshot)
	})
	mux.HandleFunc("GET /api/integrations/status", func(w http.ResponseWriter, r *http.Request) {
		if !integrationRead(r) {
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
		out := *p
		mu.Unlock()
		conversationJSON(w, out)
	})
}
func getIntegrationTool(label string) (integration, bool) {
	for _, item := range integrations {
		if item.Label == label {
			return item, true
		}
	}
	return integration{}, false
}
