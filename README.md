<img src="cmd/drydock/web/drydock.svg" width="52" height="52" alt="Drydock logo">

# Drydock

A local-first DevOps workbench for inspecting projects, checking targets, and planning deployments.

## Quick start

Requires Go 1.23 or newer. From the checkout:

```sh
go run ./cmd/drydock serve
```

Open [Drydock on your computer](http://127.0.0.1:8765). Import a ZIP or preview a GitHub repo, then choose this computer or configure an existing AWS or Azure Linux VM.

- **Project files** shows imported ZIP contents. **Deployment files** holds local drafts; it is not a remote file browser.
- Target checks are read-only. Supported package changes require rehearsal and explicit approval. This preview does not run general application deployments.
- Run `make demo` for the offline Parcel rehearsal, or `make test` for the test suite.

[Deployment guide](deploy/README.md) · [Private GitHub setup](deploy/README.md#preview-a-private-github-checkout-locally)
