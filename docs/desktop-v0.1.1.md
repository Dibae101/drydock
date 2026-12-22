# Drydock Desktop 0.1.1 preview

- Model-authored, one-question-at-a-time planning tasks, with the project-scoped decision history in the task map.
- GitHub SSH-style repository links, source review, visible saved SSH connection checks, and improved chat layout.
- Explicit native database versus separate database-container choices; basic container logs and health checks are distinct from reusing existing monitoring.
- Separate `/btw` help, review-only Dockerfile and Compose drafts, and support for bare environment-variable references rather than literal credentials.
- Guarded rehearsal and private release/rollback development adapters tested with disposable fixtures.

**Preview limitations:** Drydock does not yet execute arbitrary project deployments end-to-end. In particular, native database provisioning, secure credential collection/injection, generic artifact builds, and multi-service deployment from generated plans remain unfinished. Local drafts can contain unresolved placeholders. A passing plan or saved draft is not a running deployment.

The desktop packages are unsigned and not notarized; install manually.
