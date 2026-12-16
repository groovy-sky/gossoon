# gossoon

`gossoon` is a GitHub-native, test-first software-development agent. A trusted
Go controller owns planning state, contract assembly, proposal boundaries, and
persistence. The model writes files in a bounded workspace; it does not embed
source code or acceptance-test files in a contract response.

One model, Qwen2.5-Coder-14B-Instruct, is used for two roles. Planner and implementation
work always run in fresh conversations. `plan` first creates a small JSON draft,
then opens one isolated test-writing session per step. `work` opens one
implementation session per step and feeds networkless verifier output back into
that step's session.

## Commands

```sh
go run ./cmd/gossoon validate --root .
go run ./cmd/gossoon start --task task.json --state state.json
go run ./cmd/gossoon plan --root . --task task.json \
  --workspace-dir /tmp/workspace --artifacts artifacts
go run ./cmd/gossoon work --root . --task task.json \
  --contract contract.json --candidate-root /tmp/candidate \
  --base-root /path/to/base --base-revision <sha> \
  --verifier-image ghcr.io/example/gossoon-verifier@sha256:<digest>
go run ./cmd/gossoon verify --root . --checks go-test,go-vet \
  --contract contract.json --candidate-sha "$(git rev-parse HEAD)" \
  --out /tmp/gossoon-evidence.json
```

## Issue flow

Maintainers drive the only two human-triggered labels:

1. Add `gossoon:plan`. The agent freezes requirements, assembles disk-backed
   tests, measures the baseline, and stores an approval checkpoint.
2. Review the contract comment and add `gossoon:approved`. One workflow run
   implements every step, verifies the final proposal, commits the candidate
   branch, and opens a pull request.

The remaining phase labels (`gossoon:awaiting-approval`, `gossoon:done`, and
`gossoon:blocked`) are controller status. Labels wake the workflow; the state
branch remains authoritative.

## Trust boundary

- `workspace/` is the only model-editable tree.
- Model sessions return small JSON records and write source or tests through
  the bounded `coreutils_*` MCP server.
- Step IDs, test IDs, check IDs, requirement mappings, and contract assembly
  are controller-owned.
- In-job checks are disposable feedback in `--network=none` verifier
  containers.
- A separate `verify-candidate.yml` job produces the authoritative evidence.
- A GitHub App token is minted only in the `gossoon-persist` environment after
  verification.

## Layout

- `cmd/gossoon`: trusted CLI and Go orchestration for `plan` and `work`
- `internal/contracts`: draft and contract assembly and validation
- `internal/controller`: protected paths, evidence, and authoritative
  persistence
- `internal/inference`, `internal/mcpserver`: bounded model/tool boundary
- `.github/workflows/agent.yml`: the single issue-driven agent workflow
- `.github/workflows/verify-candidate.yml`: isolated final verification
- `schemas/`, `policy/`, `profiles/`, `prompts/`: versioned control-plane data
- `models/qwen.lock.json`, `models/nemotron.lock.json`: latest-tracking model
  selectors; each build resolves and checksums the current immutable source
- `workspace/`: the only candidate-editable tree
- `docs/`: architecture, operations, and security

The agent uses Qwen at runtime. Nemotron remains available as a separately
buildable and acceptance-tested model image.

Run local validation with:

```sh
go mod tidy
git diff --exit-code -- go.mod go.sum
go vet ./...
go test -race ./...
```
