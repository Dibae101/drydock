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

## Desktop preview

Drydock Desktop bundles the whole workspace and local engine in one Mac or Windows app. It runs in its own window; there is no hosted site or separately installed service. Desktop keeps its own local workspace data; the browser preview retains its separate data. Chat still requires a configured model service. On macOS, choose **Connect local Muse** from the app menu, select your existing local gateway token file, then reopen Drydock. The app remembers the file location, not the token itself.

For development and UI testing, build the bundled Go engine and launch with `npm start -- --force-renderer-accessibility` from `desktop/`. You do not need to package or publish a release to test changes. After rebuilding the engine, use **Settings → Refresh local build**. This development-only control does not contact GitHub; changes to Electron itself still require restarting the development app.

Download a published desktop preview from [GitHub Releases](https://github.com/Dibae101/drydock/releases). The first package targets Apple silicon, Intel Macs, and Windows x64. **Settings → Check for updates** compares your build with the latest published desktop preview. Preview builds are installed manually; silent updates are not enabled for unsigned packages.

Local read-only Terminal checks are built in. On Mac, the existing SSH workflow uses local OpenSSH. Windows uses native PowerShell for local checks; in-app Windows SSH verification is not supported in this preview.
