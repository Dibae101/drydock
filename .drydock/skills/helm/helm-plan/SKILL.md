---
name: helm-plan
description: Use to plan Helm work within an existing Drydock project.
---

# Helm · plan

Check chart dependencies, release namespace and redacted rendered changes. Inspect Chart.yaml,Chart.lock,values*.y*ml in the pinned source or generated plan. Treat matches as leads and confirm the component before choosing defaults.

## Scope and handoff

1. Confirm the current goal, stage, source revision and target. Respect the selected stopping point.
2. Use scripts/check.py for project preflight. It takes JSON containing id, revision, target (boolean), files (candidate paths) and operations (registered Tool and Stage). A path match or installed executable alone cannot verify a release.
3. Use only the registered stage and action or a built-in driver. Keep declarations in the project deployment directory. Review changes, affected resources and rollback limits before approval.
4. Summarize what was observed, which check is still missing and the smallest next action. Keep credentials and private shell text out of chat.

## Expected evidence

Compare release revision, deployed status, workloads and health tests.

[Tool documentation](https://helm.sh/docs/intro/install/)
