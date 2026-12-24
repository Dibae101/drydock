# Warehouse test receipt

## Integrated run through Electron

Run `ddw-1534c68f` on 24 December 2026 exercised the built-in workflow driver and real infrastructure. The harness used a private workspace and a loopback test port. It selected the supplied server through the saved SSH profile and clicked Drydock’s approval controls. The source was the bundled seven-file sample. No public repository was created.

| Evidence | Result |
| --- | --- |
| Setup and build | Real SSH check, seven images, single-node Kubernetes and Jenkins with eight specification checks |
| Image | `sha256:46cf8a7b21e70a0142383de516cedb44a87520379cb988120f0be87564dff28d` |
| Initial plan | Two expressions containing `Plan:` were parsed as YAML mappings. No resources were applied. The model’s automatic failure summary was interrupted when the test harness exited. |
| Retry | After fixing YAML and restarting, the retry gate checked the saved image and empty namespace. Revision 4 generated a fresh rehearsal plan with SHA-256 `a08eca2ae18ea12a6d30f31f53e91c4d12fa0ab760f0fba5b56a754aeb0e2776`. |
| Rehearsal | 16 resources added, four deployments ready, pod image matched, 100 units in stock |
| Release | API-only promotion using plan SHA-256 `6a2a48c6dedccde3e796648d7b45607d36fd35dd7637a3d943b6189ab4ae52d1` |
| Verification | Five HTTP assertions and both Grafana panels passed. SQL returned `96\|1\|1`. Prometheus and the Grafana data source agreed. |
| Drill | The rejected pod returned 503, the good revision served requests, Terraform restored the configuration, and the final plan showed no drift. |
| Teardown | Drydock verified removal. An independent SSH check at 20:29 UTC confirmed no lab directories, mounts or listeners, an inactive engine, unchanged forwarding settings and 36 GiB free. |
| Conversation | A live Muse response explained the result and cleanup in 20.7 seconds. All 12 steps remained verified across a UI reload. [View the screenshot](verified.png). |

## Initial standalone playbook run

Observed on 24 December 2026 UTC in the disposable run `ddw-r5bqhzu4`. This is a manually condensed record of the test, including its failed attempts. It describes historical observations.

| Evidence | Result |
| --- | --- |
| Source | Seven files in a local ZIP. SHA-256 matched each staged file. The application entry point `Warehouse.Api/Program.cs` had SHA-256 `e101fe4cb27743650277751bc26d939a367e939f902a5666718744cf33ef4400`. |
| Drydock | Inferred `Warehouse.Api`, .NET and port 8127. SSH verified a Linux host with two CPUs. Two live Muse planning answers used 13 of 13 text sections. |
| Execution | An operator ran the example Ansible playbook in phases. Terraform controlled Kubernetes objects. The desktop workflow did not run the infrastructure. |
| Jenkins 2.580.3 | Build 1 failed because ICU was missing. Packaging stopped. Build 2 with invariant globalization in the CI container passed eight checks using .NET SDK 10.0.405. |
| Published assembly | `Warehouse.Api.dll` SHA-256 `a8cf3528defd0fab94010bc917f29230e5a1f1adbc4a30e256e5576f78cccf6d` |
| Runtime | Built image and restored pod both reported `sha256:0e7254313168656091ab4061823897ee32ae1ed8d8e37129533e70b396b8ab03`. |
| Terraform 1.11.4 on Kubernetes 1.34.0 | Rehearsal created 16 resources. All four deployments became ready. No external ingress. Stock started at 100 units of PUMP-7. |
| Approval | Missing run approval was rejected with zero changes. Supplying the lab run ID allowed one in-place API change. |
| POST /reservations | HTTP 201 for four units, 200 for an identical replay, 409 for a conflicting replay, 409 for overselling and 400 for zero quantity. |
| PostgreSQL 17.12 | Direct SQL before and after recovery showed 96 units, one committed reservation and one dispatch. |
| Prometheus 3.5.0 and Grafana 12.2.0 | Target up, dispatched count and reservations via the Grafana data source all returned 1. The dashboard API served Reservations and Dispatched panels. |
| Fault drill | The same image with a broken readiness setting returned HTTP 503. Kubernetes kept the old replica serving. Ansible triggered automatic Terraform rollback to the live configuration. The faulty pod disappeared, the live database check passed, and the Terraform plan had no changes. |
| Teardown | Terraform destroyed all 16 resources. A Docker network namespace mount needed a second cleanup pass. At 20:01 UTC the engine was inactive, test directories and listeners were gone, and root disk free space was back to 36 GiB. No test application remains running. |
