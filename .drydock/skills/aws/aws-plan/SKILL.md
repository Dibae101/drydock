---
name: aws-plan
description: Use to plan AWS work within an existing Drydock project.
---

# AWS · plan

Select a named SSO profile and region without storing keys in chat. Inspect *.tf,template.y*ml in the pinned source or generated plan. Treat matches as leads and confirm the component before choosing defaults.

## Scope and handoff

1. Confirm the current goal, stage, source revision and target. Respect the selected stopping point.
2. Use scripts/check.py for project preflight. It takes JSON containing id, revision, target (boolean), files (candidate paths) and operations (registered Tool and Stage). A path match or installed executable alone cannot verify a release.
3. Use only the registered stage and action or a built-in driver. Keep declarations in the project deployment directory. Review changes, affected resources and rollback limits before approval.
4. Summarize what was observed, which check is still missing and the smallest next action. Keep credentials and private shell text out of chat.

## Expected evidence

Check expected role, account and VPC read permission separately.

[Tool documentation](https://docs.aws.amazon.com/cli/latest/userguide/cli-configure-sso.html)
