package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"path"
	"regexp"
	"strings"
	"time"
)

type integration struct {
	ID, Label, Category, Mode, Guide, Summary string
	executable, pkg                           string
}

var integrations = []integration{
	{"docker", "Docker & Compose", "Containers", "docker", "https://docs.docker.com/engine/install/", "Container engine and Compose.", "docker", ""},
	{"pulumi", "Pulumi", "Infrastructure", "guided", "https://www.pulumi.com/docs/install/", "Infrastructure as code. Choose the project runtime and state backend separately.", "pulumi", ""},
	{"opentofu", "OpenTofu", "Infrastructure", "guided", "https://opentofu.org/docs/intro/install/", "Infrastructure plans and approval before apply.", "tofu", ""},
	{"ansible", "Ansible", "Configuration", "apt", "https://docs.ansible.com/ansible/latest/installation_guide/intro_installation.html", "Configure Linux hosts with playbooks.", "ansible", "ansible"},
	{"jenkins", "Jenkins", "CI/CD", "guided", "https://www.jenkins.io/doc/book/installing/linux/", "Controller install needs compatible Java and a separately reviewed service setup.", "jenkins", ""},
	{"gitlab-runner", "GitLab Runner", "CI/CD", "guided", "https://docs.gitlab.com/runner/install/linux-repository/", "Runner installation and registration are separate. Does not install a GitLab server.", "gitlab-runner", ""},
	{"gitlab", "GitLab Self-Managed", "CI/CD", "guided", "https://docs.gitlab.com/install/", "Separate GitLab server installation. Requires its own capacity, storage, and backup plan.", "gitlab-ctl", ""},
	{"github-actions", "GitHub Actions Runner", "CI/CD", "guided", "https://docs.github.com/actions/hosting-your-own-runners/managing-self-hosted-runners/adding-self-hosted-runners", "Hosted runners need no server install. Self-hosted runners need separate repository enrollment.", "", ""},
	{"git", "Git", "Source control", "apt", "https://git-scm.com/download/linux", "Version control. Does not clone or run repository code.", "git", "git"},
	{"gh", "GitHub CLI", "Source control", "apt", "https://cli.github.com/manual/", "GitHub CLI; account authorization is separate.", "gh", "gh"},
	{"python3", "Python 3", "Runtime", "apt", "https://docs.python.org/3/using/unix.html", "Ubuntu’s Python runtime; project dependencies remain separate.", "python3", "python3"},
	{"node", "Node.js", "Runtime", "apt", "https://nodejs.org/en/download", "Ubuntu’s Node.js package; check the project’s version constraints.", "node", "nodejs"},
	{"go", "Go", "Runtime", "apt", "https://go.dev/doc/install", "Ubuntu’s Go toolchain.", "go", "golang-go"},
	{"java", "Java 21 runtime", "Runtime", "apt", "https://openjdk.org/projects/jdk/21/", "Headless Java 21 runtime, not the full JDK.", "java", "openjdk-21-jre-headless"},
	{"Rscript", "R", "Runtime", "apt", "https://cran.r-project.org/", "Ubuntu’s R runtime.", "Rscript", "r-base"},
	{"cargo", "Rust / Cargo", "Runtime", "apt", "https://www.rust-lang.org/tools/install", "Ubuntu’s Rust package manager and toolchain.", "cargo", "cargo"},
	{"cc", "C compiler", "Runtime", "apt", "https://gcc.gnu.org/", "Ubuntu’s GCC compiler.", "gcc", "gcc"},
	{"c++", "C++ compiler", "Runtime", "apt", "https://gcc.gnu.org/", "Ubuntu’s G++ compiler.", "g++", "g++"},
	{"dotnet", ".NET", "Runtime", "guided", "https://learn.microsoft.com/dotnet/core/install/linux-ubuntu", "Choose the SDK version required by the project before planning.", "dotnet", ""},
	{"make", "Make", "Build tools", "apt", "https://www.gnu.org/software/make/", "Build tasks from a Makefile.", "make", "make"},
	{"cmake", "CMake", "Build tools", "apt", "https://cmake.org/download/", "C and C++ build configuration.", "cmake", "cmake"},
	{"terraform", "Terraform", "Infrastructure", "guided", "https://developer.hashicorp.com/terraform/install", "Declarative infrastructure. Review a plan before applying it.", "terraform", ""},
	{"packer", "Packer", "Infrastructure", "guided", "https://developer.hashicorp.com/packer/install", "Build reproducible machine images before provisioning.", "packer", ""},
	{"kubectl", "Kubernetes CLI", "Delivery", "guided", "https://kubernetes.io/docs/tasks/tools/", "Inspect or operate a configured Kubernetes cluster. The CLI does not create a cluster.", "kubectl", ""},
	{"helm", "Helm", "Delivery", "guided", "https://helm.sh/docs/intro/install/", "Package and release Kubernetes workloads using charts.", "helm", ""},
	{"kustomize", "Kustomize", "Delivery", "guided", "https://kubernetes.io/docs/tasks/manage-kubernetes-objects/kustomization/", "Compose environment-specific Kubernetes manifests without templating.", "kustomize", ""},
	{"argocd", "Argo CD", "Delivery", "guided", "https://argo-cd.readthedocs.io/en/stable/getting_started/", "Reconcile Kubernetes deployments from Git. Checking the CLI does not confirm a controller.", "argocd", ""},
	{"flux", "Flux", "Delivery", "guided", "https://fluxcd.io/flux/installation/", "Reconcile Kubernetes workloads from Git, Helm, or OCI sources.", "flux", ""},
	{"nomad", "Nomad", "Delivery", "guided", "https://developer.hashicorp.com/nomad/install", "Schedule containers and other workloads on a Nomad cluster.", "nomad", ""},
	{"tekton", "Tekton", "CI", "guided", "https://tekton.dev/docs/installation/", "Run pipeline tasks on Kubernetes. The tkn check detects only the CLI.", "tkn", ""},
	{"buildkite", "Buildkite Agent", "CI", "guided", "https://buildkite.com/docs/agent/v3", "Run Buildkite pipeline jobs on your own machine. Enrollment is separate.", "buildkite-agent", ""},
	{"buildah", "Buildah", "Containers", "apt", "https://buildah.io/", "Build OCI container images without a running Docker daemon.", "buildah", "buildah"},
	{"podman", "Podman", "Containers", "apt", "https://podman.io/docs/installation", "Build and run OCI containers. Rootless setup is separate.", "podman", "podman"},
	{"skopeo", "Skopeo", "Registries & artifacts", "apt", "https://github.com/containers/skopeo", "Inspect and copy OCI images between registries. Authentication is separate.", "skopeo", "skopeo"},
	{"ghcr", "GitHub Container Registry", "Registries & artifacts", "guided", "https://docs.github.com/packages/working-with-a-github-packages-registry/working-with-the-container-registry", "Store OCI images near GitHub code. Connect credentials separately.", "", ""},
	{"harbor", "Harbor", "Registries & artifacts", "guided", "https://goharbor.io/docs/", "Self-host an OCI registry with identity and artifact policies.", "", ""},
	{"prometheus", "Prometheus", "Monitoring", "guided", "https://prometheus.io/docs/prometheus/latest/installation/", "Scrape metrics and evaluate alert rules.", "prometheus", ""},
	{"grafana", "Grafana", "Monitoring", "guided", "https://grafana.com/docs/grafana/latest/setup-grafana/installation/", "Visualize operational metrics, logs, and traces.", "grafana", ""},
	{"otel", "OpenTelemetry Collector", "Monitoring", "guided", "https://opentelemetry.io/docs/collector/installation/", "Receive, process, and export telemetry to observability backends.", "otelcol", ""},
	{"loki", "Grafana Loki", "Monitoring", "guided", "https://grafana.com/docs/loki/latest/setup/", "Aggregate and query application logs.", "loki", ""},
	{"alertmanager", "Alertmanager", "Monitoring", "guided", "https://prometheus.io/docs/alerting/latest/alertmanager/", "Group and route monitoring alerts.", "alertmanager", ""},
	{"jaeger", "Jaeger", "Monitoring", "guided", "https://www.jaegertracing.io/docs/", "Collect and explore distributed traces.", "jaeger", ""},
	{"cloudwatch", "Amazon CloudWatch", "Monitoring", "guided", "https://docs.aws.amazon.com/AmazonCloudWatch/latest/monitoring/WhatIsCloudWatch.html", "Monitor AWS resources and applications. Cloud access authorization is separate.", "", ""},
	{"azure-monitor", "Azure Monitor", "Monitoring", "guided", "https://learn.microsoft.com/azure/azure-monitor/fundamentals/overview", "Collect metrics, logs, and traces from Azure and connected workloads.", "", ""},
	{"trivy", "Trivy", "Security & quality", "guided", "https://trivy.dev/latest/getting-started/installation/", "Scan approved images and source inputs for known issues.", "trivy", ""},
	{"syft", "Syft", "Security & quality", "guided", "https://oss.anchore.com/docs/overview/", "Generate software bills of materials.", "syft", ""},
	{"caddy", "Caddy", "Edge & networking", "apt", "https://caddyserver.com/docs/install", "Serve HTTP and proxy traffic. The package may start a service; routing, DNS, and TLS remain separate.", "caddy", "caddy"},
	{"nginx", "NGINX", "Edge & networking", "guided", "https://nginx.org/en/docs/", "Reverse proxy and static web server. Install is separate from safe exposure.", "nginx", ""},
	{"ruby", "Ruby", "Runtime", "apt", "https://www.ruby-lang.org/en/documentation/installation/", "Ubuntu’s Ruby runtime; use the project’s locked dependencies.", "ruby", "ruby"},
	{"php", "PHP CLI", "Runtime", "apt", "https://www.php.net/manual/en/install.unix.php", "Ubuntu’s PHP command-line runtime, not a web server or FPM setup.", "php", "php-cli"},
	{"shellcheck", "ShellCheck", "Security & quality", "apt", "https://www.shellcheck.net/", "Check shell scripts locally without executing them.", "shellcheck", "shellcheck"},
}

func getIntegration(id string) (integration, bool) {
	for _, entry := range integrations {
		if entry.ID == id {
			return entry, true
		}
	}
	if entry, ok := lookupWorkspaceTool(id); ok {
		return entry.integration(), true
	}
	return integration{}, false
}

type integrationCheckTarget struct{ Target, Profile, Auth string }

var integrationScopePattern = regexp.MustCompile(`^[a-f0-9]{64}$`)
var pulumiDirectoryPattern = regexp.MustCompile(`^/[a-zA-Z0-9_.-]+(?:/[a-zA-Z0-9_.-]+)*$`)
var pulumiStackPattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]*(?:/[a-zA-Z0-9][a-zA-Z0-9_.-]*){0,2}$`)

func validIntegrationCheckTarget(input integrationCheckTarget) bool {
	if input.Target == "local" {
		return input.Profile == "" && input.Auth == ""
	}
	return (input.Target == "server" || input.Target == "aws" || input.Target == "azure") &&
		integrationScopePattern.MatchString(input.Profile) && (input.Auth == "agent" || input.Auth == "key")
}

func pulumiStackProbe(directory, stack string) (string, bool) {
	if len(directory) > 240 || len(stack) > 160 || !pulumiDirectoryPattern.MatchString(directory) || path.Clean(directory) != directory ||
		!pulumiStackPattern.MatchString(stack) {
		return "", false
	}
	// Only the identity lookup runs. Suppress stack output and backend diagnostics;
	// never export state, read configuration values, refresh, select, or apply.
	return fmt.Sprintf(`if ! cd '%s' 2>/dev/null || { [ ! -f Pulumi.yaml ] && [ ! -f Pulumi.yml ]; }; then
 printf 'not-project\n'
elif ! command -v pulumi >/dev/null 2>&1; then
 printf 'missing\n'
elif PULUMI_SKIP_UPDATE_CHECK=true pulumi stack --non-interactive --show-name --stack '%s' >/dev/null 2>&1; then
 printf 'reachable\n'
else
 printf 'unverified\n'
fi`, directory, stack), true
}

type integrationCommand func(context.Context, string, string, string, string) (commandOutput, error)

func registerPulumiStackCheck(mux *http.ServeMux, run integrationCommand, slots chan struct{}) {
	mux.HandleFunc("POST /api/integrations/pulumi-stack", func(w http.ResponseWriter, r *http.Request) {
		if !dockerLocalOrigin(r) {
			http.Error(w, "Local workspace request required.", 403)
			return
		}
		var in struct {
			integrationCheckTarget
			Directory, Stack string
		}
		if !decodeLocalJSON(w, r, &in) {
			return
		}
		script, ok := pulumiStackProbe(in.Directory, in.Stack)
		if !ok || in.Target == "local" || !validIntegrationCheckTarget(in.integrationCheckTarget) {
			http.Error(w, "Choose the verified SSH target, an absolute Pulumi project folder, and an exact stack name.", 400)
			return
		}
		select {
		case slots <- struct{}{}:
			defer func() { <-slots }()
		default:
			http.Error(w, "Tool checks are busy. Try again shortly.", 429)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		defer cancel()
		result, err := run(ctx, in.Target, script, in.Profile, in.Auth)
		if err != nil || result.Status != "completed" {
			http.Error(w, "The bound SSH target could not be checked.", 502)
			return
		}
		label := strings.TrimSpace(result.Output)
		messages := map[string]string{
			"reachable":   "Pulumi could access the named stack. No state values, outputs, or secrets were read back; no changes were applied.",
			"unverified":  "Pulumi could not verify access to that stack. Check the backend sign-in, permissions, and exact stack name.",
			"not-project": "No Pulumi project file was found in that folder.",
			"missing":     "The Pulumi CLI was not found on the target.",
		}
		if messages[label] == "" {
			http.Error(w, "No trustworthy stack-check result.", 502)
			return
		}
		conversationJSON(w, commandOutput{Status: label, Output: messages[label]})
	})
}

func serveIntegrations(mux *http.ServeMux) {
	registerWorkspaceTools(mux)
	slots := make(chan struct{}, 2)
	registerPulumiStackCheck(mux, executeBoundTargetCommand, slots)
	mux.HandleFunc("GET /api/integrations/catalog", func(w http.ResponseWriter, r *http.Request) {
		if !integrationRead(r) {
			http.Error(w, "Local workspace request required.", 403)
			return
		}
		catalog, err := workspaceIntegrations()
		if err != nil {
			http.Error(w, "The workspace tool catalog is invalid. Correct the private catalog before loading Tools.", 409)
			return
		}
		conversationJSON(w, catalog)
	})
	registerIntegrationCheck(mux, executeBoundTargetCommand, slots)
}

func registerIntegrationCheck(mux *http.ServeMux, run integrationCommand, slots chan struct{}) {
	mux.HandleFunc("POST /api/integrations/check", func(w http.ResponseWriter, r *http.Request) {
		if !dockerLocalOrigin(r) {
			http.Error(w, "Local workspace request required.", 403)
			return
		}
		var in struct {
			integrationCheckTarget
			ID string
		}
		if !decodeLocalJSON(w, r, &in) {
			return
		}
		item, ok := getIntegration(in.ID)
		if !ok || !validIntegrationCheckTarget(in.integrationCheckTarget) {
			http.Error(w, "Choose a registered tool and target.", 400)
			return
		}
		if item.executable == "" {
			conversationJSON(w, commandOutput{Status: "manual", Output: item.Summary})
			return
		}
		select {
		case slots <- struct{}{}:
			defer func() { <-slots }()
		default:
			http.Error(w, "Tool checks are busy. Try again shortly.", 429)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		defer cancel()
		result, err := probeIntegration(ctx, run, item, in.integrationCheckTarget)
		if err != nil {
			http.Error(w, err.Error(), 502)
			return
		}
		conversationJSON(w, result)
	})
}
func integrationRead(r *http.Request) bool {
	return workspaceLoopback(r.Host) && r.Header.Get("X-Drydock-Conversation") == "1"
}
func validIntegrationTarget(target string) bool {
	return target == "local" || target == "aws" || target == "azure"
}

// Share the same fixed executable check between the catalog and project chat.
// The caller supplies an existing target binding and a validated catalog item.
func probeIntegration(ctx context.Context, run integrationCommand, item integration, in integrationCheckTarget) (commandOutput, error) {
	if !workspaceExecutable.MatchString(item.executable) || !validIntegrationCheckTarget(in) {
		return commandOutput{}, errors.New("Choose a registered executable and verified target.")
	}
	script := fmt.Sprintf("if command -v '%s' >/dev/null 2>&1; then printf 'found\\n'; else printf 'missing\\n'; fi", item.executable)
	result, err := run(ctx, in.Target, script, in.Profile, in.Auth)
	if err != nil || result.Status != "completed" {
		return commandOutput{}, errors.New("Tool availability could not be checked on this target.")
	}
	switch strings.TrimSpace(result.Output) {
	case "found":
		return commandOutput{Status: "found", Output: item.Label + " was found on the selected target. Setup and authentication were not checked."}, nil
	case "missing":
		return commandOutput{Status: "missing", Output: item.Label + " was not found on the selected target's PATH."}, nil
	default:
		return commandOutput{}, errors.New("No trustworthy tool availability result.")
	}
}
