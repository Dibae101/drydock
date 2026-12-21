<img src="cmd/drydock/web/drydock.svg" width="64" height="64" alt="Drydock logo">

# Drydock

Drydock is a local-first DevOps workbench for rehearsing a change and exporting a patch with evidence.

The bundled Parcel demo uses a deterministic offline workflow and an independent static check. The demo detects a bad database service name, proposes one bounded correction, and rechecks the corrected fixture in memory. It does not launch containers, run project code, contact a model, or mutate a source repository.

Requires Go 1.23+. From this directory:

```sh
make test
make demo
```

See [deployment setup](deploy/README.md) for the code-first workflow. The offline fixture check is not evidence of a live application or database test.

Local dashboard: run `go run ./cmd/drydock serve`, then open http://127.0.0.1:8765 on the same computer. It displays real offline fixture results, not a live service test. The preview is bound to loopback only.

Dashboard runs are saved locally under `.drydock/runs`. Select a saved run to reopen its evidence without rerunning it.

Read-only project inventory: `go run ./cmd/drydock inspect /path/to/project`.
The report detects known manifest filenames and notes traversal limits. It does not read file contents, follow symbolic links, copy or upload the project, or execute anything from it. It is a CLI preview; opening projects in the dashboard and creating a disposable source snapshot are separate next steps.

For an existing AWS or Azure Linux VM, open **Cloud Platforms → SSH connection setup**. Enter the server's IP or DNS name, its SSH username and port, and choose the local SSH agent or a local private-key path. Copy the steps into Terminal on the computer running Drydock. Verify the host fingerprint through a trusted source before accepting it. The CLI saves the connection settings only after strict SSH succeeds. Then click **Test connection in Drydock** to check that exact server. No key contents or passwords are requested, and passing the check never approves an install or deployment.

Use an SSH agent with an authorized public key if you do not have a PEM. The Drydock process must share access to the agent. If you have no authorized SSH credential, ask your administrator for access. AWS Session Manager, EC2 Instance Connect and Azure Bastion are documented manual access paths, not integrated Drydock transports.

Profiles are private to the local checkout. Existing environment-based profiles still work: set `DRYDOCK_AWS_SSH_HOST`, `DRYDOCK_AWS_SSH_USER`, `DRYDOCK_AWS_SSH_KEY` (absolute local path), and `DRYDOCK_AWS_KNOWN_HOSTS` (absolute path to a verified host record), or the equivalent `AZURE` variables. Tool availability is based on command discovery, not live service health.

Server setup is a guided chat. Type local, AWS, or Azure to request the read-only check. Voice dictation is optional and only starts when the browser can process speech on-device; it drafts text and never auto-sends. The read-only checks and deployment decisions are deterministic. Optional live chat can use a configured local Muse endpoint; it does not approve or execute commands.

### Integration workflow

Drydock keeps target checks, source discovery, infrastructure planning, CI, CD, URL verification, and monitoring distinct. The Tool Library lists both wired actions and guided setup; an entry is not a claim that an installer or deployment exists.

- **Connect and inspect:** choose Local, AWS, or Azure and verify the target. Read-only terminal commands run on the named machine. Public GitHub scans report file-based signals without running repository code.
- **Choose tools:** repo markers can point to Pulumi, Jenkins, GitLab CI, or GitHub Actions. The optional library also covers infrastructure, runtimes, builds, delivery, registries, and monitoring. Checking for an executable does not verify a service, credentials, or runner enrollment.
- **Review a package:** supported Ubuntu x86-64 packages use the target's configured APT sources. Drydock resolves the exact version, simulates the transaction, and shows the planned recipe. Applying requires the same transaction in a pinned disposable local rehearsal and explicit approval for the exact recipe and target. Set the trusted local CLI/socket and preloaded Ubuntu image via `DRYDOCK_DOCKER_REHEARSAL_CLI`, `DRYDOCK_DOCKER_REHEARSAL_SOCKET`, and `DRYDOCK_DOCKER_REHEARSAL_IMAGE_ID`. If that fixture is absent or the transaction differs, approval stays locked. An already-present executable does not trigger reinstallation.
- **Deploy, verify, monitor:** the workflow map describes the remaining stages. External controllers, runner enrollment, deployment execution, and application-specific URL verification are not implied by a package install. The Parcel fixture is offline, and a Docker-ready target is not evidence that an app was deployed.

Server Files are browser-local drafts scoped to the verified target and project, not an SSH file browser. An unverified target hides its drafts without deleting them.

### Preview a private GitHub checkout locally

Use your normal Git sign-in to clone the private repository and check out the branch you want to preview. From the Drydock checkout, create the ignored file `.drydock/local-repo-preview.json` with mode `0600`:

```json
{
  "Repo": "your-org/your-repo",
  "Checkout": "/absolute/path/to/your/local/checkout",
  "Branch": "your-test-branch",
  "AppDir": "optional-path-to-app"
}
```

Leave `AppDir` empty for an app at the repository root. Paste the repository's GitHub URL in deployment chat after choosing a target. Drydock verifies the local origin and branch and classifies **committed filenames** at the current commit. It does not fetch, inspect file contents, run build scripts, send repository data to the model, or collect GitHub credentials. To preview a newer revision, update the checkout using your own Git workflow.
