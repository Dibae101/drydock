# Server changes as code

Drydock should generate reviewable, versioned changes before running them. The proposed split is:
- OpenTofu/Terraform configuration for cloud instances, networks, storage, and policies.
- Ansible playbooks for configuring an existing machine, including package and service state.
- Docker Compose YAML for a repeatable application stack and disposable rehearsal.
- Small versioned scripts for probes and orchestration that are not declarative. Review and record the exact command, target, result, and revision.

The existing AWS test machine is not managed by this repository. Do not import, apply, or recreate it by default. The target YAML in this folder is illustrative only. Keep private keys, secret values, and infrastructure state out of source control.

## Required sequence
1. Select and check the target using read-only diagnostics.
2. Generate files and review the source revision, rendered plan, and exact target. Prompt text is not executable.
3. Validate locally and run a tool-specific local dry run or disposable rehearsal. Keep those observations with the plan. Tool steps that cannot be proved locally must be marked blocked, not silently treated as passed.
4. Ask for fresh approval bound to that source revision, plan, operation, and target. Any edit or target change invalidates the approval.
5. Only a future bounded runner may apply the approved plan and independently verify the result. No arbitrary shell action or server apply is exposed by this preview.

`ansible/docker-runner.yaml` captures the intended Docker setup as a candidate playbook. It has not been run or validated by Ansible here. A later check-mode against a remote target still requires separate permission; it is not a local rehearsal or proof of a successful apply. The already-installed Docker packages were verified previously, not installed by this playbook.

The workspace file panel renders only the server deployment artifacts in the curated preview. The Docker readiness script records the read-only checks used to verify the existing runner. The earlier AWS checks ran as equivalent diagnostics; the newly saved script has only been syntax-checked so far, and the Ansible playbook has not been applied.
