# gossoon

`gossoon` is a GitHub-native, test-first software-development agent. A trusted
Go controller separates model proposals from authoritative state transitions,
uses a two-ref layout for state and candidate code, and runs candidate
verification without repository credentials or network access.

This repository is the trusted control plane. The initial model-editable target
is [`workspace/`](workspace/). Production policy never authorizes models to
change workflows, schemas, policy, prompts, model locks, or controller code.

## Commands

```sh
go run ./cmd/gossoon validate --root .
go run ./cmd/gossoon start --task task.json --state state.json
go run ./cmd/gossoon task-guid --task task.json
go run ./cmd/gossoon task-from-issue --event event.json \
  --source-revision "$(git rev-parse HEAD)" --out task.json
go run ./cmd/gossoon verify --root . --checks go-test,go-vet \
  --candidate-sha "$(git rev-parse HEAD)" --out evidence.json
```

Local `start` derives `job_guid` from the exact task-file SHA-256 when
`--job-guid` is omitted. Production jobs use issue-derived identity:
`task_id` is `issue-<number>` and `job_guid` is the UUID derived from
`<owner>/<repo>#<number>`.

Create a task from the Gossoon issue form and add `gossoon:plan`. The Planner
freezes a contract and switches the issue to `gossoon:awaiting-approval`.
Maintainer labels then drive approval, Doer work, Planner evaluation, and
completion. State on `gossoon/state/<job-guid>` remains authoritative; labels
only wake workflows.

Run local verification with:

```sh
go test ./...
go vet ./...
```

## Layout

- `cmd/gossoon`: trusted command-line controller
- `cmd/coreutils-mcp`: standalone bounded coreutils MCP server binary bundled in
  model images at `/usr/local/bin/coreutils-mcp`
- `internal/`: state, contract, inference, tool, coreutils MCP, evidence,
  verification, and GitHub orchestration
- `schemas/`: strict controller data schemas
- `policy/`: non-overridable execution and approval limits
- `profiles/`, `prompts/`: versioned role configuration
- `models/`: locked runtime inputs and model source configuration; Qwen follows
  the latest upstream `main`, while Nemotron remains checksum-pinned
- `containers/`, `.github/workflows/`: accepted images and Actions control plane
- `workspace/`: the only candidate-editable tree
- `docs/`: architecture, operations, and security documentation

See [PLAN.md](PLAN.md) for the roadmap and remaining live-repository cutover
steps. See [docs/architecture.md](docs/architecture.md)
for the control/state design, [docs/security.md](docs/security.md) for the
required repository/App/ruleset setup, and [docs/operations.md](docs/operations.md)
for image publication, approval, and recovery procedures.
