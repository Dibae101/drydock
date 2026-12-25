# Extend Drydock with an execution skill

A workflow can combine Ansible skills and registered MCP actions. Every step is identified by stage, tool ID and action. Drydock discovers these at runtime, shows the available operations in chat and checks the remaining sequence before dispatching a step. A catalog profile by itself provides guidance only.

## Try a check

1. Install Ansible on the computer running Drydock. Make sure Drydock can find `ansible-playbook`. Select a local computer or a connected SSH target.
2. Type **Run Git workflow** in Chat. Choose **Review workflow**, confirm the setup-only scope and save the revision.
3. Review **check-version** and approve the step. The [bundled skill](../../cmd/drydock/skills/git-execution.json) checks the output of `git --version`. Installation is a separate choice.
4. Open **Logs** to see the command and result. The project keeps the approved input identity and a bounded receipt for confirmed Ansible results.

## Add another tool

Use the workspace containing the current project's `.drydock/projects` folder. Desktop and the web development server can use different workspaces.

1. Review [local-status/execution.json](local-status/execution.json). It checks an existing HTTP service on the selected machine. Adapt the URL, expected result and dashboard port to your service.
2. Put the file at `.drydock/skills/local-status/execution.json` in that workspace. Use a matching lowercase tool ID and folder name. The runtime reads this directory independently of the project ZIP or GitHub checkout.
3. Ask **Show local-status skills**. Open **Local trust entry**. Check the displayed SHA-256 against the exact bytes you reviewed. On macOS, use `shasum -a 256 .drydock/skills/local-status/execution.json`.
4. Append the displayed object to the JSON array in `.drydock/workflow-executors.json`. Create the file with owner-only access if needed, preserve other grants and use mode `0600`. Each grant applies to one project, one target profile and one exact skill file.
5. Choose **Refresh access**. Review and approve the task. A confirmed HTTP 200 enables **View local-status** on Desktop. You can also ask **Open local-status dashboard**. The page opens read-only. Interactive access has its own warning.

An example grants file uses placeholder values.

```json
[
  {
    "Project": "<project ID>",
    "Profile": "local",
    "Tool": "local-status",
    "SHA256": "<64 lowercase hex characters>"
  }
]
```

**Treat a skill as code with your account's permissions.** Ansible can run local programs, contact other systems and change the target. Review every module, lookup, delegated operation, dependency and recovery step. Use a dedicated runner for untrusted builds. Keep credentials out of skill files. The file hash covers the skill definition only. The control node, its installed collections, tool binaries and external services remain trusted dependencies.

Remove the grant to prevent future starts. Editing the file requires reviewing its new hash, renewing the grant and saving the workflow again. A grant does not approve any individual execution or cancel work already underway.

## Authoring contract

Use schema `drydock/execution/v1`, a tool ID, version and 1–20 operations. Keep the file under 128 KiB. Each operation needs a unique stage and action pair, a short credential-free summary, and nonempty `Apply` and `Verify` arrays of Ansible tasks. The engine generates a single play targeting `managed`. Use declarative modules for changes. Keep dynamic user input out of commands.

| Field | Meaning |
| --- | --- |
| `Stage` | One of `setup`, `build`, `rehearse`, `deploy`, `verify` |
| `Action` | Short operation ID such as `check-health` |
| `OnRequest` | Exclude standalone diagnostics from general model planning until the tool is mentioned, selected or configured |
| `Source` | Copy eligible pinned source files to a temporary directory on the controller. Excluded files, secrets and large or binary inputs are omitted by the project filter |
| `DashboardPort` | Optional HTTP loopback port for the desktop viewer. Reserved ports are rejected |
| `Rollback` and `VerifyRollback` | Optional paired task lists for deploy or verify operations. They run only after a confirmed unhealthy observation |

The play receives `drydock_project`, `drydock_run`, `drydock_step`, `drydock_revision`, `drydock_environment` and `drydock_image`. A source operation also receives `drydock_source` on the controller and `drydock_component` for simple component paths. Each execution gets a fresh temporary folder. Keep build artifacts in a durable registry or store addressed by digest.

- Finish verification by setting boolean `drydock_healthy` from an actual observation. An earlier value from the apply phase is cleared.
- A build must return `drydock_artifact` as `sha256:` followed by 64 lowercase hex characters. Rehearsal, deployment and verification must independently observe and return the same digest. Jenkins builds still require the existing MCP build proof.
- For an expected negative probe, collect the observation and return false. If recovery was approved, verify the previous state and set boolean `drydock_restored` in `VerifyRollback`. The workflow stops after restoration.
- Errors, missing evidence, interruption and mismatched digests can leave the result unknown. Inspect the actual target before starting a new revision. Drydock never assumes that a lost result means a safe retry.

A deployment has optional setup tasks, one build, one rehearsal, one deploy and at least one verify task. Shorter scopes stop at setup, build or rehearsal. A plan has at most 20 tasks. Use **Settings → Tool workflow** to mix providers. If both providers claim the same operation, remove the duplicate. The review binds the current request and remaining providers. An Ansible preview describes the pinned tasks. It does not simulate an infrastructure diff.

## Tests

With Ansible available, run `go test ./cmd/drydock -run '^TestExecution' -count=1`. The suite uses temporary projects, a local file deployment, a rollback drill and a loopback MCP fixture. The optional `TestLiveExecutionSkill` uses the configured local Muse gateway when `DRYDOCK_LIVE_EXECUTION=1`.
