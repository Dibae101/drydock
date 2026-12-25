# Jenkins build evidence

Reviewed on 24 December 2026 for Drydock's Jenkins version 2 connector contract. Check the installed controller and plugin versions before using a job. These notes describe required observations for Drydock. A connector must source them from its trusted worker or controller.

## Controller and worker

Use the [Jenkins Linux installation guide](https://www.jenkins.io/doc/book/installing/linux/) to check the selected distribution, Java prerequisite and service manager. An installed package does not establish that an agent has an executor or the requested build environment. Drydock defaults to a private controller. Review the host playbook before changing it.

## Job and checkout

Read the [Remote Access API](https://www.jenkins.io/doc/book/using/remote-access-api/) for the exact job and numbered run. Do not use the latest build when several users can queue jobs. An accepted queue item is still pending. Use the [Git plugin environment variables](https://plugins.jenkins.io/git/#environment-variables) for the checkout that produced the artifact. With several checkouts, correlate the worker's actual repository and commit with the reviewed component. A requested branch, queued parameter or echoed input is insufficient. For ZIP input the worker checks the original archive digest before unpacking.

## Test and artifact evidence

The [Jenkinsfile test stage](https://www.jenkins.io/doc/book/pipeline/jenkinsfile/#test) and [JUnit options](https://www.jenkins.io/doc/pipeline/steps/junit/) explain report collection and empty results. Count executed passes separately from skipped tests. Require the reviewed minimum and zero failures. Inspect the report location if counts are missing.

Use the [Jenkinsfile build stage](https://www.jenkins.io/doc/book/pipeline/jenkinsfile/#build) for archiving. Drydock requires a SHA-256 digest from the worker or registry for the actual published output. Compare it with the artifact on the operation receipt. A file name or successful job conclusion cannot substitute for this check. A tests-only policy must be selected before the job starts.
