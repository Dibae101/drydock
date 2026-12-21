# Server changes as code

Drydock should generate reviewable, versioned changes before running them. The proposed split is:
- OpenTofu/Terraform configuration for cloud instances, networks, storage, and policies.
- Ansible playbooks for configuring an existing machine, including package and service state.
- Docker Compose YAML for a repeatable application stack and disposable rehearsal.
- Small versioned scripts for probes and orchestration that are not declarative. Review and record the exact command, target, result, and revision.

The existing AWS test machine is not managed by this repository. Do not import, apply, or recreate it by default. The target YAML in this folder is illustrative only. Keep private keys, secret values, and infrastructure state out of source control.

## Required sequence
1. Select and check the target using read-only diagnostics.
2. Generate files and review the source revision, rendered plan, and exact target. Prompt text is not executable.
3. Validate locally and run a tool-specific local dry run or disposable rehearsal. Keep those observations with the plan. Tool steps that cannot be proved locally must be marked blocked, not silently treated as passed.
4. Ask for fresh approval bound to that source revision, plan, operation, and target. Any edit or target change invalidates the approval.
5. Only a future bounded runner may apply the approved plan and independently verify the result. No arbitrary shell action or server apply is exposed by this preview.

`ansible/docker-runner.yaml` captures the intended Docker setup as a candidate playbook. It has not been run or validated by Ansible here. A later check-mode against a remote target still requires separate permission; it is not a local rehearsal or proof of a successful apply. The already-installed Docker packages were verified previously, not installed by this playbook.

The workspace file panel renders only the server deployment artifacts in the curated preview. The Docker readiness script records the read-only checks used to verify the existing runner. The earlier AWS checks ran as equivalent diagnostics; the newly saved script has only been syntax-checked so far, and the Ansible playbook has not been applied.

### Docker install card

The existing Ubuntu amd64 SSH target is checked first. If Docker Engine and
Compose already respond, the card makes no changes. Otherwise it resolves the
two Ubuntu package candidate versions and shows the versioned install script.
A local package rehearsal is required before the browser can approve and apply
that exact plan. Configure `DRYDOCK_DOCKER_REHEARSAL_CLI` (absolute Docker CLI
path), `DRYDOCK_DOCKER_REHEARSAL_SOCKET` (absolute local Unix socket path), and
`DRYDOCK_DOCKER_REHEARSAL_IMAGE_ID` (preloaded Ubuntu amd64 image ID as
`sha256:...`). The image must contain APT indexes for the same Ubuntu release
and package versions. Use a disposable, trusted local runtime. The rehearsal
does not pull images, use networking, mount host files, or install packages.
It checks dependency resolution, not daemon startup. If it cannot run, approval
stays blocked.

After approval, Drydock revalidates the target binding, reruns the exact package
simulation, applies only the selected versions with no removals, and independently
checks Docker/Compose. Plans are short-lived and approval is single-use. A timed
out or unverified install can have partial changes; check the target before retrying.

## Preview a private GitHub checkout locally

Use your normal Git sign-in to clone the private repository and check out the branch you want to preview. From the Drydock checkout, create the ignored file `.drydock/local-repo-preview.json` with mode `0600`:

```json
{
  "Repo": "your-org/your-repo",
  "Checkout": "/absolute/path/to/your/local/checkout",
  "Branch": "your-test-branch",
  "AppDir": "optional-path-to-app"
}
```

Leave `AppDir` empty for an app at the repository root. Paste the repository’s GitHub URL in deployment chat. You can do this before or after choosing a deployment target. Drydock verifies the local origin and branch and classifies **committed filenames** at the current commit. It does not fetch, inspect file contents, run build scripts, send repository data to the model, or collect GitHub credentials. To preview a newer revision, update the checkout using your own Git workflow.

## SSH profiles and diagnostics

From **Cloud Platforms → SSH connection setup**, enter the host, username, and port. Use a local SSH agent or a local private-key path. Verify the host fingerprint through a trusted source before saving. Drydock does not ask for the key contents or password; a passing connection check is not approval to install anything.

Existing environment-based profiles accept `DRYDOCK_AWS_SSH_HOST`, `DRYDOCK_AWS_SSH_USER`, `DRYDOCK_AWS_SSH_KEY` (absolute local path), and `DRYDOCK_AWS_KNOWN_HOSTS` (absolute path to a verified host record), or the equivalent `AZURE` variables. Tool discovery is not a service health check.

Use `go run ./cmd/drydock inspect /path/to/project` for a read-only manifest filename inventory. Offline demo evidence is saved in `.drydock/runs`. Neither check runs project code.
