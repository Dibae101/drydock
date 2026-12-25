---
name: otel-verify
description: Use to verify OpenTelemetry Collector work within an existing Drydock project.
---

# OpenTelemetry Collector · verify

Follow a fresh trace or metric through export to the backend and inspect dropped records. Record missing evidence as unknown. Never retry a write if the result was lost. Inspect the original attempt and use only the reviewed recovery plan.

## Scope and handoff

1. Confirm the current goal, stage, source revision and target. Respect the selected stopping point.
2. Use scripts/check.py for project preflight. It takes JSON containing id, revision, target (boolean), files (candidate paths) and operations (registered Tool and Stage). A path match or installed executable alone cannot verify a release.
3. Use only the registered stage and action or a built-in driver. Keep declarations in the project deployment directory. Review changes, affected resources and rollback limits before approval.
4. Summarize what was observed, which check is still missing and the smallest next action. Keep credentials and private shell text out of chat.

## Expected evidence

Follow a fresh trace or metric through export to the backend and inspect dropped records.

[Tool documentation](https://opentelemetry.io/docs/collector/installation/)
