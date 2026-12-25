---
name: jenkins-plan
description: Plan Jenkins setup or a pinned build when the project uses Jenkins or the user asks about it.
---

Use the current scope and project evidence. For a question, explain the relevant choice and stop. A Jenkinsfile is a clue about the pipeline. It never authorizes running it.

1. Identify the source revision, component, build tool, test reports and expected deliverable from the project. Name the files that justify each choice. Respect a build-only or setup-only request.
2. Distinguish a reachable controller, a permitted job and a compatible worker. Reuse a working controller. If an installation is required, show the host playbook preview. An existing service or port conflict needs inspection before any replacement.
3. Match the selected job with a registered operation. Prefer a Jenkins build with checkout evidence when available. Installation alone cannot create a worker or prove the pipeline works. Never ask for a token in chat.
4. Show the proposed job, revision, required tests, artifact policy and any missing connection in one short card. A test-only job cannot produce a deployable build. Keep release and rehearsal outside a build-only scope.

Consult references/jenkins.md for source references and controller checks.
