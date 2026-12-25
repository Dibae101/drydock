---
name: jenkins-verify
description: Interpret Jenkins results for the selected job and build number, including missing evidence and failed checkout checks.
---

Use recorded observations only. Keep installation, build and release outcomes separate. Identify the job and build number. Compare the observed checkout against the pinned revision. For an uploaded archive, use its content digest. Inspect required test counts and the output artifact digest.

A failed check withholds the artifact. Missing, stale or inconsistent evidence means the outcome is unknown. Explain which observation is missing and suggest inspecting the original build. Never queue another build just to look up an existing result.

Report the exact check that failed, expected and observed values when available, and the next in-scope action. For a verified build-only request, stop. The private warehouse lab and standard runner have separate evidence contracts. Report only the checks those paths recorded.

See references/jenkins.md for build metadata and test evidence.
