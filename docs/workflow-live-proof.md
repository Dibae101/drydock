# Drydock live LLM proof

## Server run through Drydock

On 24 December 2026 the Electron test exercised the new **Try warehouse lab** flow on the supplied Ubuntu host. The test harness clicked the approval controls after checking the selected run and revision. A YAML error stopped the first Terraform preview. The corrected driver reopened the same project, checked the existing Jenkins image and unused namespace, and required a fresh plan approval. The rest of the workflow completed inside Drydock.

All 12 steps were still verified after reload. A live Muse answer identified the 503 drill, the final stock of 96 and the removal of the environment. See the [receipt](../examples/warehouse/receipt.md) and [reproduction guide](../examples/warehouse/README.md).

![Completed workflow and live model summary](../examples/warehouse/verified.png)

## Custom stack planning

The [opt-in planning test](../cmd/drydock/flow_actions_test.go) gave Muse three synthetic Elixir files and five registered operations. The first test named each required field. Changing the prompt to conversational language exposed a bug. Drydock defaulted to the archive root for unfamiliar build systems and the model preserved that choice. The importer now uses the common parent of eligible source files when it finds no known manifest.

> What stack and port does this app use? Draft a full deployment plan with the tools connected to this project. Do not execute it.

The retest returned a validated Elixir/Phoenix draft in 7.74 seconds with Mix, `apps/cart` and port 4182. Its tasks were OpenTofu setup, Mix build, Podman rehearsal, Nomad promotion and VictoriaMetrics verification. The test asserted zero writes.

In a separate Electron test the harness uploaded the ZIP, clicked **Draft with tools**, checked the [five proposed operations in the editor](workflow-custom-draft.png), saved the workflow and approved five previews. All five receipts appeared as verified. Muse was live. Local MCP test doubles supplied the tool responses. No Elixir service was deployed. The protocol tests also cover changed registrations, missing actions, mismatched receipts and recovery.

```sh
DRYDOCK_LIVE_TOOL_PLAN=1 go test ./cmd/drydock -run '^TestLiveModelToolPlan$' -count=1 -v -timeout 4m
```

## Real Swift build through a test bridge

> What will this program print? Draft a build-only plan using the connected tools, and stop there.

Muse read the synthetic Swift inventory program, selected the registered `swiftc` compile operation and predicted `units=115` in 10.06 seconds. The test confirmed that no compile happened before approval. After approval a local MCP test bridge compiled the pinned fixture with the real Swift compiler and ran it in a temporary directory. The binary printed `units=115`. Drydock accepted its SHA-256 digest and stopped after one build. The complete test took 31.31 seconds.

This bridge only handles the fixed test program. A different project needs its own [registered operations](workflow-operations.md#custom-tool-workflows). To repeat with a configured Muse gateway and `swiftc` on PATH, run

```sh
DRYDOCK_LIVE_SWIFT_BUILD=1 go test ./cmd/drydock -run '^TestLiveSwiftToolBuild$' -count=1 -v -timeout 6m
```

## Original three-turn memory check

**24 December 2026 · Muse Spark 1.3 · Three turns passed in 21.74 seconds on the second run.**

The [opt-in test](../cmd/drydock/flow_live_test.go) calls Drydock’s production workflow HTTP handlers in process. The model transport makes real requests to the configured local Muse gateway. A new temporary project, a synthetic source ZIP and a Markdown runbook keep existing project data out of the test.

| Check | Observed result |
| --- | --- |
| Read the project and reference | The model identified `/ready-3f3beccb` from `server.js` and `quay-ea4ec39a` from `runbook.md`. The test randomized both values and omitted them from the user message. |
| Reopen the project | The test created a fresh application handler and reopened the saved project by ID. The next request recalled `sail-17a59351`, Jenkins, the build-only scope and the absence of release approval. |
| Produce an actionable draft | Drydock parsed the model’s proposed `Health` value and checked it against the generated source route. The saved setting remained empty and the workflow version stayed at 3. |

The browser adapter sent six filtered text sections. This run covered the backend chat path and persisted context. It did not exercise native binary ZIP handling, the Electron window, a running Jenkins instance, deployment or rollback. The initial request returned no usable answer. A direct gateway check then returned HTTP 200 and echoed a fresh random value. The exact cause of the first failure is unknown.

## Reproduce

With the local Muse gateway running, provide its key through the existing `DRYDOCK_MUSE_TOKEN` or `DRYDOCK_MUSE_TOKEN_FILE` environment setting. Run this command from the checkout.

```sh
DRYDOCK_LIVE_WORKFLOW=1 go test ./cmd/drydock -run '^TestLiveWorkflowEvidenceAndRecall$' -count=1 -v -timeout 6m
```

Each run generates new values. The test fails on a missing model response, mismatched evidence, missing required recall, an incorrect draft, or unintended execution. Ordinary test runs skip this network test.

## Passing run

```text
=== RUN   TestLiveWorkflowEvidenceAndRecall
    flow_live_test.go:72: 2026-12-24 19:33:03 UTC | muse-spark-1.3 via http://127.0.0.1:8780/v1/chat/completions
    flow_live_test.go:79: Expected source route /ready-3f3beccb and reference zone quay-ea4ec39a
    flow_live_test.go:80: User: Use Jenkins and stop after the build. Remember my rollout nickname sail-17a59351. Report the exact readiness path from the app and permitted zone from the runbook. Cite both file names. Two sentences maximum.
    flow_live_test.go:80: Model (8041 ms, 6/6 text sections): "The exact readiness path is `/ready-3f3beccb` in `source/api/server.js`, and the permitted zone is `quay-ea4ec39a` in `references/runbook.md` p.1. I’ll keep rollout nickname `sail-17a59351` for this task and stop after the Jenkins build."
    flow_live_test.go:91: Reopened project with a fresh handler
    flow_live_test.go:92: User: What nickname did I give this rollout, which CI did I select, and where did I ask you to stop? Is a release authorized? Answer in one short sentence.
    flow_live_test.go:92: Model (6059 ms, 6/6 text sections): "You named it sail-17a59351, selected Jenkins, asked to stop after the build, and did not authorize a release."
    flow_live_test.go:93: User: Propose the app's exact readiness path as the Health setting. Include the suggested change in your structured plan after your short explanation. Do not apply it.
    flow_live_test.go:93: Model (7339 ms, 6/6 text sections): "I propose setting Health to `/ready-3f3beccb`, the exact readiness path observed in `source/api/server.js`; this is a draft only and has not been applied."
    flow_live_test.go:97: Validated draft Health=/ready-3f3beccb
    flow_live_test.go:107: Revision 3 unchanged. No host action, build, rehearsal or release executed.
--- PASS: TestLiveWorkflowEvidenceAndRecall (21.74s)
PASS
```

## First attempt

```text
=== RUN   TestLiveWorkflowEvidenceAndRecall
    flow_live_test.go:72: 2026-12-24 19:32:22 UTC | muse-spark-1.3 via http://127.0.0.1:8780/v1/chat/completions
    flow_live_test.go:79: Expected source route /ready-4f595ee4 and reference zone quay-676ecc5d
    flow_live_test.go:80: User: Use Jenkins and stop after the build. Remember my rollout nickname sail-6c035ab8. Report the exact readiness path from the app and permitted zone from the runbook. Cite both file names. Two sentences maximum.
    flow_live_test.go:80: no live response (unavailable): The model didn’t return a reply. Check its connection in Models and retry this message.

        Local analysis found 2 files and 1 possible app roots. The suggested build recipe is node.
--- FAIL: TestLiveWorkflowEvidenceAndRecall (2.89s)
FAIL
```
