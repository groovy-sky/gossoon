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
go run ./cmd/gossoon sync-task-menu --root .
go run ./cmd/gossoon verify --root . --checks go-test,go-vet \
  --candidate-sha "$(git rev-parse HEAD)" --out evidence.json
```

`start` derives `job_guid` from the exact task-file SHA-256 when
`--job-guid` is omitted. An initial Planner workflow uses the same derivation;
approval and downstream handoffs pass the stored GUID explicitly.

Run local verification with:

```sh
go test ./...
go vet ./...
```

## Layout

- `cmd/gossoon`: trusted command-line controller
- `internal/`: state, contract, inference, tool, evidence, verification, and
  GitHub orchestration
- `schemas/`: strict controller data schemas
- `policy/`: non-overridable execution and approval limits
- `profiles/`, `prompts/`: versioned role configuration
- `models/`: checksum-pinned model and runtime inputs
- `containers/`, `.github/workflows/`: reproducible images and Actions control
  plane
- `workspace/`: the only candidate-editable tree
- `docs/`: architecture, operations, and security documentation

See [PLAN.md](PLAN.md) for the implementation roadmap and current external
deployment prerequisites. See [docs/architecture.md](docs/architecture.md)
for the control/state design, [docs/security.md](docs/security.md) for the
required repository/App/ruleset setup, and [docs/operations.md](docs/operations.md)
for image publication, approval, and recovery procedures.
