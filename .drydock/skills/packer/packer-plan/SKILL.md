---
name: packer-plan
description: Use to plan Packer work within an existing Drydock project.
---

# Packer · plan

Review builders, source image and temporary resource cleanup. Inspect *.pkr.hcl,*.pkr.json in the pinned source or generated plan. Treat matches as leads and confirm the component before choosing defaults.

## Scope and handoff

1. Confirm the current goal, stage, source revision and target. Respect the selected stopping point.
2. Use scripts/check.py for project preflight. It takes JSON containing id, revision, target (boolean), files (candidate paths) and operations (registered Tool and Stage). A path match or installed executable alone cannot verify a release.
3. Use only the registered stage and action or a built-in driver. Keep declarations in the project deployment directory. Review changes, affected resources and rollback limits before approval.
4. Summarize what was observed, which check is still missing and the smallest next action. Keep credentials and private shell text out of chat.

## Expected evidence

Match the new image ID and region to the manifest and check for orphaned resources.

[Tool documentation](https://developer.hashicorp.com/packer/install)
