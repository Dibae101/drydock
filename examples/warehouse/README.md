# Warehouse deployment exercise

[Live test receipt](receipt.md) · [Drydock screenshot](analysis.png) · [Terraform](lab/terraform/main.tf) · [Ansible phases](lab/site.yml) · [Live model tests](../../cmd/drydock/warehouse_live_test.go)

This example runs a .NET 10 inventory service, a reservation rules library and an executable specification suite. Each reservation uses a PostgreSQL transaction and an idempotency key. A background worker marks orders dispatched. Verification compares HTTP responses, SQL rows and application metrics read through Prometheus and Grafana.

## Run from Drydock

Use a disposable Ubuntu x86-64 host. The exercise starts a temporary Docker engine, a privileged kind node and a single-use Jenkins controller with host networking. It downloads seven container images and tools over HTTPS. Jenkins and Kubernetes bind to loopback. PostgreSQL, the API, Grafana and Prometheus have cluster-only services. The test does not create an internet-facing application.

1. Open a new project and choose **Try warehouse lab**, or type `Try warehouse lab` in Chat. The matching sample ZIP also offers **Use warehouse lab**. The built-in path verifies all seven file hashes. It never runs a playbook from the uploaded source.
2. Optionally share the sample text with your connected model. Select **Prepare lab workflow**. Review the workflow and generated deployment files under **Files**. The lab has fixed settings. Use **Settings → Return to standard workflow** before starting or after cleanup if you want a different recipe.
3. Choose **Linux server via SSH** and verify the profile. Use noninteractive sudo and pinned host keys. Ansible Core must be available locally. Drydock checks PATH, Homebrew, `/usr/local/bin` and the `Drydock/ansible/bin` directory under the user configuration folder.
4. **Review lab setup** authorizes temporary infrastructure, the Jenkins job and Terraform planning. Expand **Activity** in Chat for ongoing task results. **Review rehearsal** applies the saved 16-resource plan and checks the running image against the Jenkins image ID.
5. **Review release** promotes the rehearsed image, tests the API, SQL and telemetry, runs the deliberate 503 drill, then removes the disposable environment. An unsuccessful live promotion or application check attempts to restore the rehearsed configuration. A restored status is a failed release. Review cleanup separately.
6. **Clean up lab** lets you abandon a run between steps. It requires confirmation before deleting the sample database. Keep the original profile, known-hosts file and project until the cleanup step finishes. An interrupted lab cannot silently resume after an engine restart. Use the new cleanup review instead.

The project retains `runs/<run>/events.ndjson`, the deployment declarations, source snapshot and conversation. Workflow approval tickets are single-use and expire after ten minutes. The server stores the Terraform state and credentials in a root-only run directory until teardown. The UI never needs the database password.

If the initial Terraform plan fails before any rehearsal, **Retry planning** asks for approval to regenerate the plan while preserving the run ID and Jenkins image. Drydock checks the original SSH trust, local file hashes, built image and empty namespace. This retry does not apply Terraform. If Drydock already accepted a rehearsal plan or a later step failed, inspect the result and use **Clean up lab**.

[See the completed 12-step UI run](verified.png) and [its deployment evidence](receipt.md).

## Initial playbook test on 24 December 2026

Drydock processed a local ZIP, detected the web project, verified the selected SSH host, and sent filtered project text and a short runbook to Muse Spark 1.3. The first model turn identified the app, port, endpoints, database binding and requested tools in 6.97 seconds. The second identified `REJECT_CANDIDATE` and HTTP 503 in 6.08 seconds. Both requests included all 13 eligible sections. A separate post-run test supplied [the receipt](receipt.md) as a reference. The answer took 8.22 seconds and correctly reported recovery, 96 units, 16 resources removed and no remaining application.

The SSH check and the live model conversation used the workflow backend. I ran a separate, project-specific playbook to perform the build and deployment on the same server. Jenkins built, checked and published the assembly. Ansible packaged it and orchestrated the exercise. Terraform managed the namespace, credentials, configuration, services and workloads. The release gate accepted the run ID as a test acknowledgment. The operator supplied it after reviewing the rehearsal plan. This exercised neither a human click in the desktop approval dialog nor a signed production approval.

An isolated Electron window also imported the seven-file ZIP through **Project ZIP**, submitted the default analysis prompt, attached `receipt.md` through **Files**, and retained both live answers on reload. The preview used a separate port and fresh workspace with no server credentials. The first answer suggested `/ready` and the second distinguished the historical test from the open project. The screenshot shows this independent UI check. Only project source is verified there.

![Source and live model response in the Drydock workflow view](analysis.png)

### Boundaries

- In the first run an operator ran the playbook directly. The [subsequent integrated run](receipt.md#integrated-run-through-electron) exercised the built-in driver and streamed progress in Drydock. Neither run tested GitHub download, a binary ZIP model payload, MCP integration or a public endpoint.
- All workloads shared one disposable kind node. Jenkins was a separate, single-use loopback controller. CI used invariant globalization because the Jenkins image lacked ICU. The runtime used the normal ASP.NET image. This fixture does not test locale-dependent behavior.
- The fault drill changed the readiness configuration of the same image. It tested automatic restoration and routing while one healthy replica remained. It did not test switching to a new binary, data migration recovery, continuous availability or node loss.
- PostgreSQL used a pod-local empty directory. Stock survived an API rollback. Database replacement and teardown discard it. The Grafana viewer was anonymous within the private lab. Do not expose these services publicly.
- The SSH host key was recorded on first contact and pinned for subsequent connections. It was not compared with a separately supplied fingerprint.

## Reproduce the analysis locally

Run these commands from the checkout root. Use a fresh ZIP and only these seven synthetic files. The generated archive is ignored by Git.

```sh
(
  cd examples/warehouse/src
  zip -X ../warehouse.zip Warehouse.slnx \
    Warehouse.Api/Program.cs Warehouse.Api/Warehouse.Api.csproj \
    Warehouse.Core/Reservation.cs Warehouse.Core/Warehouse.Core.csproj \
    Warehouse.Specs/Program.cs Warehouse.Specs/Warehouse.Specs.csproj
)
go test ./cmd/drydock -run '^TestWarehouseSource$' -count=1 -v
```

In Drydock choose **Project ZIP**, select `examples/warehouse/warehouse.zip` and allow filtered model analysis. Expect root `Warehouse.Api`, recipe `dotnet` and port `8127`. The app needs a `PGPASSWORD` binding. `PGHOST` defaults to `postgres`. The test environment supplies the release and fault flags. Choose **Files → Attach reference** to add `receipt.md`. Do not upload an SSH key, inventory, kubeconfig or Terraform state.

For the live checks configure the local Muse gateway through `DRYDOCK_MUSE_TOKEN` or `DRYDOCK_MUSE_TOKEN_FILE`. The receipt test uses the archived evidence and requires no server. The plan test additionally performs a read-only SSH verification using the selected `server` profile or `DRYDOCK_SERVER_SSH_HOST`, `DRYDOCK_SERVER_SSH_USER`, `DRYDOCK_SERVER_SSH_KEY` and `DRYDOCK_SERVER_KNOWN_HOSTS`. Supply paths for the last two variables.

```sh
DRYDOCK_LIVE_RECEIPT=1 go test ./cmd/drydock -run '^TestLiveWarehouseReceipt$' -count=1 -v -timeout 4m
DRYDOCK_LIVE_WAREHOUSE=1 go test ./cmd/drydock -run '^TestLiveWarehousePlan$' -count=1 -v -timeout 6m
```

## Reproduce the server exercise manually

Use a fresh disposable Ubuntu x86-64 VM with systemd, Python 3, outbound HTTPS, noninteractive sudo and unused loopback ports 16443 and 18080. The tested host had two CPUs, 8 GiB of memory and 36 GiB of free disk. The controller used Ansible Core 2.20.12. Run only this trusted fixture. kind uses a privileged container and the build controller has host networking. The example pulls tagged images and records their digests. Tags can change.

Create an inventory outside the checkout. Use a new run ID matching `ddw-` followed by eight lowercase letters or digits and a verified SSH known-hosts file. Keep the value of `RUN` below identical to the inventory.

```yaml
all:
  hosts:
    drydock_test:
      ansible_host: server.example.org
      ansible_user: ubuntu
      ansible_ssh_private_key_file: /absolute/path/to/test-key
      ansible_ssh_common_args: "-o StrictHostKeyChecking=yes -o UserKnownHostsFile=/absolute/path/to/known_hosts -o IdentitiesOnly=yes -o ForwardAgent=no"
      ansible_python_interpreter: /usr/bin/python3
      run_id: ddw-example1
```

Run the following phases in order. Stop on any unexpected failure. Keep `destroy` available for cleanup even if the exercise stops early.

```sh
INVENTORY=/absolute/path/to/inventory.yml
PLAY=examples/warehouse/lab/site.yml
RUN=ddw-example1
ansible-playbook -i "$INVENTORY" "$PLAY" -e phase=infra
ansible-playbook -i "$INVENTORY" "$PLAY" -e phase=images
ansible-playbook -i "$INVENTORY" "$PLAY" -e phase=cluster
ansible-playbook -i "$INVENTORY" "$PLAY" -e phase=ci
ansible-playbook -i "$INVENTORY" "$PLAY" -e phase=plan
```

Review the 16 proposed resources. `rehearse` applies the saved plan, checks all four deployments, requires 100 units and prepares the one-resource promotion. A release without `approve_run` must stop before changing anything. Supply the matching run ID only after the release plan has been reviewed.

```sh
ansible-playbook -i "$INVENTORY" "$PLAY" -e phase=rehearse
ansible-playbook -i "$INVENTORY" "$PLAY" -e phase=release -e "approve_run=$RUN"
ansible-playbook -i "$INVENTORY" "$PLAY" -e phase=verify
ansible-playbook -i "$INVENTORY" "$PLAY" -e phase=recover -e "approve_run=$RUN"
```

Run `verify` once per fresh database. Its first write expects HTTP 201. A repeated execution encounters the existing request. During `recover` an intentional failed readiness assertion triggers Ansible rescue. Require `failed=0`, `rescued=1`, `96|1|1` from SQL and a clean final Terraform plan. The ordinary release phase alone does not perform this fault drill.

Always destroy the test after collecting evidence. The engine has a two-hour runtime limit which does not remove files. The cleanup play checks a root-owned marker and remaining mounts before deleting the two run-specific directories.

```sh
ansible-playbook -i "$INVENTORY" "$PLAY" -e phase=destroy -e "destroy_run=$RUN"
```
