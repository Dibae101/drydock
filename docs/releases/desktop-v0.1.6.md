## What changed

- Chat carries forward confirmed project decisions and shows deployment milestones based on the plan and actual results.
- A direct tool setup request can check the selected SSH host and prepare a reviewable setup script without asking the user to choose the tool again.
- Reviewed scripts can run from Chat without saving a deployment file first. Chat shows streamed output and the exit result. Execution still requires approval for the exact script and target.

This preview replaces the unpublished v0.1.5 build after fixing a Windows-only test failure. Credential storage behavior is unchanged.

## Known limitations

- The planning flow can ask too many questions. An unexpected desktop exit was observed; its cause has not been confirmed.
- Full application deployments through the desktop UI are not yet verified. This is a test preview, not a production-ready deployment release.

Apple silicon, Intel Mac and Windows x64 installers are unsigned. Install manually and use the SHA-256 checksum file to verify your download.
