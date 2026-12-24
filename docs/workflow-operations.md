# Using Drydock workflows

## Start with a local project

1. Choose **Project ZIP** and select a ZIP with a single site containing `index.html` and optional CSS or image assets. A wrapping directory is fine. Choose whether your connected model may read filtered source text.
2. Select **This computer**. The workflow packages the site, starts an isolated loopback rehearsal, compares its HTTP response with the saved index, and stops the rehearsal.
3. Select **Review release**. Inspect the files and archive digest. Approve to start a separate verified private preview. Use **Open preview** or **Stop preview** in Chat. The preview runs for at most 20 minutes in the current engine process. It disables scripts and does not expose a public service.
4. Ask Chat what it found or expand the activity for an individual step. Model access is optional for the local workflow. Desktop model configuration lives in **Models**. The browser preview uses the existing local Muse integration.

For a public repository, paste the repository root or full commit URL with the whole instruction in one message, for example `Deploy https://github.com/owner/project privately using Jenkins and Docker. Skip logging.` Drydock resolves the default branch to a commit, downloads that commit's ZIP and indexes it. The project name and snapshot are visible in Chat. **Files → Local project folder → Refresh from GitHub** resolves a new commit. Use a new project for unrelated repositories.

**Settings** controls the scope, environment, app root, build recipe, CI, port, health path, tools and optional observation checks. Select **Analysis only** for source inspection or **Tool setup only** for an existing host. **Stop after the build** and **Stop after rehearsal** leave the release step out of the workflow and its deployment files. Inferred environment names are candidates. Use aliases only. The current private controller cannot inject arbitrary environment bindings, so a release with such bindings stops. Never paste secret values in Chat or attach credentials.

## Private warehouse lab

Choose **Try warehouse lab** or type `Try warehouse lab` in a new project. The built-in driver accepts only the seven matching sample files. A matching ZIP also shows **Use warehouse lab**. Other projects continue through the standard workflow. See the [lab guide](../examples/warehouse/README.md) for requirements, scope and teardown.

Three approval screens separate setup, rehearsal and promotion. **Clean up lab** is available between steps if you abandon the run. **Stop after step** allows the active Ansible invocation to settle first. After an engine restart, review cleanup on the original SSH profile. If initial planning failed before Drydock accepted a plan, **Retry planning** offers a separate review that rechecks the existing image and unused namespace. Keep the project and profile until cleanup succeeds.

## Storage and evidence

Each managed project lives under `.drydock/projects/<id>` relative to the running engine's workspace. Desktop uses its own app data workspace. Copy the full path from **Files**. Classic projects remain separate. Access them through **Project → Open classic workspace**.

| Location | Contents |
| --- | --- |
| `source/<snapshot>/` | Original ZIP, extracted tree, file manifest and filtered `analysis.zip` |
| `references/<id>/` | Original reference, redacted extracted pages and metadata |
| `deploy/workflow.json` | Pinned source, target scope, ordered steps, reference identities and settings path |
| `deploy/environments/<environment>/` | Settings, optional Ansible playbook, build and delivery declarations, optional checks and generated CI example |
| `memory/decisions.json` | Recent choices with their origins |
| `runs/<run>/` | File selection, ordered operation events, local site archive when applicable |
| `.internal/` | Snapshots of generated files and copies of external edits preserved during reconciliation |
| `project.json` | Current workflow, chat history, file metadata, decisions and recent activity |

Project files are local, persistent and unencrypted. Treat the entire folder as private. ZIP limits are 16 MiB compressed, 64 MiB expanded and 1,500 entries. Links and unsafe paths are rejected. Text references are limited to 2 MiB. PDF extraction requires Poppler's `pdftotext`, a searchable document, and at most 2 MiB of extracted text. Scanned pages need an OCR export. **Remove** deletes the reference and clears that conversation. It cannot retract requests already sent to a provider. **Clear conversation** leaves project files, settings and decision history intact.

A configuration change creates a new revision. Drydock validates the selected inputs before preparing a step and again before approval. For external edits, open **Files → Review changes**. A valid settings-only edit can be adopted. Other edits can be archived and regenerated from the last selected configuration. Arbitrary edited commands cannot become executable through this path.

## Chat and model input

A message carries the current goal, settings, recent decisions and dialogue, active task, machine facts, recent operation summaries, and ranked evidence. Shared code and references are read from disk with content checks. File paths and PDF pages are listed under the reply. Text selection has a 42,000-byte evidence budget. A model can ask for one extra pass over up to three eligible source paths. Omitted files and unshared references remain outside the evidence. Context metadata, including file counts, inferred environment names and selected app paths, can still be included.

Public GitHub code is eligible by default. Local ZIP and reference text require explicit sharing. The archive excludes common credential files, dependencies, binaries and files over 512 KiB. Filtering reduces risk and cannot detect every secret. Model text is kept separate from optional structured suggestions. Review proposed settings in the sheet. Neither source instructions nor a model response can approve an operation.

Standard providers receive text excerpts. For a **custom** compatible gateway that explicitly implements the following extension, set `DRYDOCK_ARCHIVE_GATEWAY` in the engine environment to the exact configured chat completions URL. Matching requests may then include a `drydock_archive` object with `name`, `content_type`, `revision`, `sha256` and Base64 `data` for the filtered ZIP. The gateway must unpack and analyze it. A sent ZIP does not establish that the provider read every file. Leave the variable unset for ordinary chat APIs.

## Existing Linux targets

Set up SSH through **Choose server**. Use a trusted profile with a pinned host key. Drydock checks the selected host and inspects requested tools before proposing installation. It does not provision a new VM. The warehouse lab uses Terraform for its Kubernetes resources. General infrastructure provisioning and cloud IAM remain outside this adapter.

- Host installation uses the generated `hosts/site.json` playbook. Use a recent Ansible Core on the Drydock computer and Ubuntu 22.04 or later with systemd, Python 3, `ss` and appropriate noninteractive privileges on the target. A syntax check runs before the host review. Review all packages and service effects, including Docker when selected. Installation is limited to supported catalog packages, Docker and fresh Jenkins controllers. Unsupported tools stop with guidance.
- The Jenkins playbook uses the [Jenkins package repository](https://www.jenkins.io/doc/book/installing/linux/) and a [systemd configuration override](https://www.jenkins.io/doc/book/system-administration/systemd-services/) to bind the service to `127.0.0.1:8080`. It checks the login endpoint and leaves initial administrative setup to the operator. An existing controller is protected. Jenkins setup does not create credentials, jobs or an isolated builder. An interrupted package change has no automatic uninstall.
- Standard remote delivery uses the [registered build runner, dedicated rehearsal daemon and private controller](agentic-deployment.md#registered-build-runner-protocol). The builder must be registered for the selected repository, commit, profile and daemon. The Jenkins selection expects an operator-provided Jenkins adapter named `jenkins` or `jenkins-…`. A configured builder name must match. The generated Jenkinsfile is a pinned checkout and verification example. Publishing it or creating a job is outside this workflow.
- The operator's registered driver and controller own the actual build, network binding and health policy. The project recipe, port and path describe desired configuration and do not reconfigure those external services. Remote release requires approval for the exact private route and rehearsed artifact. The service controller handles candidate verification and recovery. A verified previous version is shown as **restored**. Uncertain results stop further work. Post-release monitoring failures are reported separately.
- **Pause** prevents another step from starting. **Stop** cancels local work and can leave remote work uncertain. Reconcile the actual target before retrying. A reload reconnects to the engine. An engine restart invalidates pending approvals and records interrupted operations as unknown. Use **Repeat rehearsal** if the prior release receipt expired.

## Custom tool workflows

The language, framework and build recipe fields accept new names without a code change. The model can select a real source directory even when no built-in manifest recognizer knows the stack. The initial guess in that case is the common directory of the eligible files.

1. Import the source and choose a target. If you already shared the code and select a new target with registered operations, Drydock asks the model for a draft during planning.
2. Choose **Draft with tools** in the workflow panel or tell Chat what to do, for example `What stack and port does this app use? Draft a full deployment plan with the tools connected to this project.` You can also narrow the request to `Build only. Stop before rehearsal.`
3. Choose **Review suggested changes** and inspect **Tool workflow**. Check the directory, scope, order and registration status. **Save workflow revision** records the settings and prepares a preview. A custom list replaces the standard delivery steps. Each operation has a separate declaration under `deploy/environments/<environment>/tasks/`.
4. Check each preview before approving it. The language and framework are project context. The bridge controls the actual recipe. The [live test report](workflow-live-proof.md) distinguishes the Elixir planning and UI tests from the real Swift compiler and .NET deployment tests.

Custom workflows support up to 20 operations. A full deployment has optional setup tasks, then a build, rehearsal, deployment and one or more verification tasks. For narrower scopes, stop at the selected stage. Removing the task list restores the standard path. Changing source revision clears the selected custom tasks and returns the project to analysis.

### Register a tool

An operator adds an entry to the private `.drydock/workflow-connectors.json` array. The project ID is the project directory name. Use `local` for this computer or the SSH scope after the first colon in the `target` field of `deploy/workflow.json`. Use the same loopback, permissions and protocol requirements as the read-only bridge below. A registration is specific to the project, target and tool. Group all actions for the same tool in one registration. Store credentials in the bridge. The following example assumes a local service that implements the two named methods.

```json
[
  {
    "Project": "replace-with-project-id",
    "Profile": "local",
    "Tool": "mix",
    "Endpoint": "http://127.0.0.1:9109/mcp",
    "Service": "cart",
    "Actions": [
      {"Stage": "build", "Action": "package", "Preview": "cart_preview", "Apply": "cart_build"}
    ]
  }
]
```

The model sees only registered stage, tool and action identifiers. It can also propose an unregistered operation. Drydock marks it as missing and stops at that step. A human approves each preview. Chat cannot register endpoints or grant execution rights.

### Implement a bridge

1. Advertise the configured methods in `tools/list`. The preview must declare `annotations.readOnlyHint=true`. Implement a read-only preview of a fixed, project-specific recipe. The bridge is responsible for access controls, validating inputs and loading the pinned source. For a ZIP this requires a local operator mapping to the source snapshot. The adapter does not send raw files, commands or credentials.
2. Both methods receive `arguments.request`. The exact fields are `Project`, `Profile`, `Service`, `Repository`, `Revision`, `Environment`, `Component`, `Run`, `Step`, `Digest`, `Image` and `Task`. The task contains `Stage`, `Tool` and `Action`. For an uploaded ZIP, `Revision` is the archive digest. Treat these fields as data and validate them against local policy.
3. Return JSON-RPC `result.structuredContent` with the exact `Request`, a hexadecimal SHA-256 `Plan`, a short credential-free `Summary`, an RFC 3339 `At` timestamp and `State` set to `preview`. Approval is single-use and expires after five minutes. The bridge must refuse a stale or changed plan. Bind the plan to the exact intended change, target and source.
4. The apply method additionally receives `arguments.plan`. Echo `Request` and `Plan` with fresh `At`, `State` set to `verified` and `Healthy` set to true after verification. Build must supply `Artifact` as `sha256:` followed by 64 lowercase hex digits. Later stages must confirm that same artifact. The deployment bridge owns its health checks and automatic recovery. For confirmed recovery, return `State` set to `restored` with both `Healthy` and `Restored` true. Drydock stops the chain after recovery or an uncertain result.

These are Drydock-specific operation contracts. Arbitrary third-party servers may need a bridge. The [custom workflow tests](../cmd/drydock/flow_actions_test.go) contain a local protocol example. No external Mix, Nomad or Podman installation is bundled.

## Read-only MCP bridges

Drydock supports a narrow [Streamable HTTP](https://modelcontextprotocol.io/specification/2025-06-18/basic/transports) JSON bridge. An operator can create `.drydock/workflow-connectors.json` with owner-only permissions (`0600` on Unix). Use the project ID from its folder, the SSH scope from the selected `deploy/workflow.json` target after the first colon, and a trusted loopback bridge. Keep bridge credentials outside the project.

```json
[
  {
    "Project": "replace-with-project-id",
    "Profile": "replace-with-ssh-scope",
    "Tool": "prometheus",
    "Service": "shop-api",
    "Endpoint": "http://127.0.0.1:9108/mcp"
  }
]
```

Supported registrations are `jenkins`, `prometheus` and `loki`. The bridge must accept protocol version `2025-06-18`, return JSON for requests, acknowledge initialization with HTTP 202 and advertise the matching read-only tool `drydock_jenkins_status`, `drydock_prometheus_status` or `drydock_loki_status`. The client supplies `service`, `revision` and `image`. Return `structuredContent` with the same values, an RFC 3339 `at` timestamp, Boolean `healthy` and integer `count`. A monitoring or logging check requires positive matching evidence no older than five minutes. A registered Jenkins bridge verifies the existing controller. Without it, Jenkins detection uses native host checks.

Entries without `Actions` remain read-only. The client accepts JSON responses. Server-sent events are unsupported. Only the operator can register a bridge URL and methods.

## Verification

Run `go test -race ./...` and `node --test tests/*.cjs`. When `ansible-playbook` is on the path, `TestFlowPlaybook` also runs a local syntax check. The server tests use temporary directories, local HTTP listeners and fake model, GitHub, MCP and runner responses. Live infrastructure requires separate operator validation.

The Jenkins icon is from [Simple Icons](https://github.com/simple-icons/simple-icons/blob/develop/icons/jenkins.svg).
