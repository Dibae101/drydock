# Drydock

Drydock is a local-first DevOps workbench for rehearsing a change and exporting a patch with evidence.

This initial milestone implements a deterministic offline workflow and an independent static check of the bundled Parcel fixture. The demo detects a bad database service name, proposes one bounded correction, and rechecks the corrected fixture in memory. It does not launch containers, run project code, contact a model, or mutate a source repository.

Requires Go 1.23+. From this directory:

```sh
make test
make demo
```

See [the build guide](DevOps-Agent-Build-Guide.md). Next: durable run history, read-only project import, and a real isolated runner and verifier. The fixture check is not evidence of a live application or database test.

Local dashboard: run `go run ./cmd/drydock serve`, then open http://127.0.0.1:8765 on the same computer. It displays real offline fixture results, not a live service test. The preview is bound to loopback only.

Dashboard runs are saved locally under `.drydock/runs`. Select a saved run to reopen its evidence without rerunning it.

Read-only project inventory: `go run ./cmd/drydock inspect /path/to/project`.
The report detects known manifest filenames and notes traversal limits. It does not read file contents, follow symbolic links, copy or upload the project, or execute anything from it. It is a CLI preview; opening projects in the dashboard and creating a disposable source snapshot are separate next steps.
