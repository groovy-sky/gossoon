# gossoon

`gossoon` is a GitHub-native, test-first software-development agent. A trusted
Go controller owns planning state, contract assembly, proposal boundaries, and
persistence. The model writes files in a bounded workspace; it does not embed
source code or acceptance-test files in a contract response.

One model, Qwen3.5-9B, is used for two roles. `plan` creates a small JSON draft,
a compiling Go scaffold, and one test specification per step. `work` sends one
request per attempt for each step and feeds networkless verifier output into the
next one. Thinking is off, except on retries after a failed attempt.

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

`skeleton` turns a task in plain words into a Go file skeleton without anyone
approving a design. A running llama.cpp server designs the program; the command
writes types, function stubs, example tests and `TASK.md`, and keeps only a
skeleton that passes `go vet`. It is separate from the issue flow.

```sh
go run ./cmd/skeleton -task "build a CLI calculator" -out /tmp/calc
go run ./cmd/skeleton -spec /tmp/calc/spec.json -out /tmp/calc-again
```

The design covers the smallest first version and uses only the standard library.
The expected values in the examples come from the model and can be wrong. The
examples run code the model chose, so run them in a sandbox.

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
- Planning sessions return small JSON records. Implementation replies are whole
  files in code blocks, which the controller saves through the bounded
  `coreutils_*` MCP server; the model is given no tools.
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
