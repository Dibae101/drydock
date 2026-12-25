---
name: kotlin-plan
description: Use to plan Kotlin work within an existing Drydock project.
---

# Kotlin · plan

Identify Gradle module, Kotlin plugin and JVM target. Inspect *.kt,*.kts,build.gradle* in the pinned source or generated plan. Treat matches as leads and confirm the component before choosing defaults.

## Scope and handoff

1. Confirm the current goal, stage, source revision and target. Respect the selected stopping point.
2. Use scripts/check.py for project preflight. It takes JSON containing id, revision, target (boolean), files (candidate paths) and operations (registered Tool and Stage). A path match or installed executable alone cannot verify a release.
3. Use only the registered stage and action or a built-in driver. Keep declarations in the project deployment directory. Review changes, affected resources and rollback limits before approval.
4. Summarize what was observed, which check is still missing and the smallest next action. Keep credentials and private shell text out of chat.

## Expected evidence

Confirm platform-specific tests and packaged output for that module.

[Tool documentation](https://kotlinlang.org/docs/home.html)
