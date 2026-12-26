<img src="cmd/drydock/web/drydock.svg" width="52" height="52" alt="Drydock logo">

# Drydock

A local-first DevOps workbench for inspecting projects, checking targets, and planning deployments.

## Quick start

Requires Go 1.25 or newer for rooted project file operations. From the checkout, run

```sh
go run ./cmd/drydock serve
```

Open [Drydock on your computer](http://127.0.0.1:8765). Paste a link to your code, then connect a Linux server or an AWS account. Chat shows each step and tells you when it needs something. See [how to deploy](docs/deploying.md) and [what works today](docs/plan.md).

While you change Drydock itself, use `sh scripts/dev.sh`. It rebuilds and restarts the workspace when a source file changes.

- Try the local path with a ZIP containing a plain `index.html`. Drydock packages it and rehearses on loopback. Approve the private preview to serve it for up to 20 minutes.
- Open **Files** for project source, reference uploads and generated deployment declarations. **Workflow settings** collects overrides in one form. **Project** lists saved workspaces and keeps the classic workspace accessible separately.
- Any Linux server with Docker works, and Drydock can install Docker on Ubuntu after you approve it. Registered runners, Jenkins and Ansible operations are optional. The [workflow operator guide](docs/workflow-operations.md) covers those.
- Run `make demo` for the offline Parcel rehearsal, or `make test` for the test suite.
- Select **Try warehouse lab** to exercise the bundled .NET sample with Jenkins, Terraform, Kubernetes, PostgreSQL, Prometheus and Grafana on a disposable Ubuntu SSH target. See the [lab guide](examples/warehouse/README.md) before starting.
- To run a local check, select a target and type **Run Git workflow**. See [execution skills](examples/execution-skills/README.md) to add an Ansible-backed tool, grant project access and connect a dashboard.
- For other stacks, ask Chat to propose a tool workflow. **Settings → Tool workflow** shows proposed operations and their registration status. See [custom MCP actions](docs/workflow-operations.md#custom-tool-workflows) for the bridge contract.

[Deployment guide](deploy/README.md) · [Private GitHub setup](deploy/README.md#preview-a-private-github-checkout-locally)

## Desktop preview

Drydock Desktop bundles the whole workspace and local engine in one Mac or Windows app. It runs in its own window; there is no hosted site or separately installed service. Desktop keeps its own local workspace data; the browser preview retains its separate data. Chat still requires a configured model service. On macOS, choose **Connect local Muse** from the app menu, select your existing local gateway token file, then reopen Drydock. The app remembers the file location, not the token itself.

For development and UI testing, build the bundled Go engine and launch with `npm start -- --force-renderer-accessibility` from `desktop/`. You do not need to package or publish a release to test changes. After rebuilding the engine, use **Settings → Refresh local build**. This development-only control does not contact GitHub; changes to Electron itself still require restarting the development app.

Download a published desktop preview from [GitHub Releases](https://github.com/Dibae101/drydock/releases). The first package targets Apple silicon, Intel Macs, and Windows x64. **Settings → Check for updates** compares your build with the latest published desktop preview. Preview builds are installed manually; silent updates are not enabled for unsigned packages.

Local read-only Terminal checks are built in. On Mac, the existing SSH workflow uses local OpenSSH. Windows uses native PowerShell for local checks; in-app Windows SSH verification is not supported in this preview.

For EC2 SSH, keep the two checks separate:

1. **Server identity:** In EC2, select the instance and open **Actions → Monitor and troubleshoot → Get system log**. Find **SSH HOST KEY FINGERPRINTS**, not **SSH HOST KEY KEYS** or **Authorized keys**. Paste only the complete value starting with `SHA256:`, up to the next space. Leave out the leading number, `root@…` comment, and key type.
2. **Sign-in:** Use the correct account (typically `ubuntu` for an Ubuntu EC2 image) and choose the local PEM for the instance's EC2 key pair. Check **Instance details → Key pair name**. Never paste the PEM contents. A sign-in rejection is separate from a host fingerprint mismatch; check the username and PEM before retrying.
