---
name: elasticsearch-plan
description: Use to plan Elasticsearch work within an existing Drydock project.
---

# Elasticsearch · plan

Confirm cluster identity, index lifecycle, mappings and shard capacity. Inspect elasticsearch.yml,*index*.json in the pinned source or generated plan. Treat matches as leads and confirm the component before choosing defaults.

## Scope and handoff

1. Confirm the current goal, stage, source revision and target. Respect the selected stopping point.
2. Use scripts/check.py for project preflight. It takes JSON containing id, revision, target (boolean), files (candidate paths) and operations (registered Tool and Stage). A path match or installed executable alone cannot verify a release.
3. Use only the registered stage and action or a built-in driver. Keep declarations in the project deployment directory. Review changes, affected resources and rollback limits before approval.
4. Summarize what was observed, which check is still missing and the smallest next action. Keep credentials and private shell text out of chat.

## Expected evidence

Verify expected shard allocation and a fresh test document query for the intended index.

[Tool documentation](https://www.elastic.co/docs/)
