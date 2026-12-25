---
name: github-actions-verify
description: Use to verify GitHub Actions Runner work within an existing Drydock project.
---

# GitHub Actions Runner · verify

Compare run head SHA, required jobs, conclusion and artifacts with the selected commit. Record missing evidence as unknown. Never retry a write if the result was lost. Inspect the original attempt and use only the reviewed recovery plan.

## Scope and handoff

1. Confirm the current goal, stage, source revision and target. Respect the selected stopping point.
2. Use scripts/check.py for project preflight. It takes JSON containing id, revision, target (boolean), files (candidate paths) and operations (registered Tool and Stage). A path match or installed executable alone cannot verify a release.
3. Use only the registered stage and action or a built-in driver. Keep declarations in the project deployment directory. Review changes, affected resources and rollback limits before approval.
4. Summarize what was observed, which check is still missing and the smallest next action. Keep credentials and private shell text out of chat.

## Expected evidence

Compare run head SHA, required jobs, conclusion and artifacts with the selected commit.

[Tool documentation](https://docs.github.com/actions/hosting-your-own-runners/managing-self-hosted-runners/adding-self-hosted-runners)
