# Operations

## Required repository configuration

Create the labels:

- `gossoon` (marker)
- `gossoon:plan`
- `gossoon:auto` (optional: runs plan → work → verify → persist end-to-end without pausing for manual contract approval)
- `gossoon:approved`
- `gossoon:awaiting-approval`
- `gossoon:done`
- `gossoon:blocked`

Only `gossoon` belongs in the issue form. The maintainer-triggered labels
(`gossoon:plan`, `gossoon:auto`, and `gossoon:approved`) are added after opening
the issue.

Configure these repository variables:

- `GOSSOON_RUNTIME_IMAGE`
- `GOSSOON_QWEN_IMAGE`
- `GOSSOON_NEMOTRON_IMAGE` (optional; used by the model acceptance workflow)
- `GOSSOON_CONTROLLER_IMAGE`
- `GOSSOON_VERIFIER_IMAGE`

The values must be GHCR references and should preferably be pinned by digest.
The planner and executor use the same Qwen image.

Create `ghcr-publish` and `gossoon-persist` Environments. Store the GitHub App
ID and private key only for `gossoon-persist`.

After deploying this release:

- remove obsolete `gossoon:do` and `gossoon:review` labels;
- remove the old planner, doer, and watchdog workflows from any deployment
  branch, if present;
- finish or abandon existing state-schema-v2 jobs before cutover. There is no
  automatic v2-to-v3 migration.

## Image publication

`build-runtime.yml` publishes the pinned llama.cpp runtime. `build-qwen.yml`
and `build-nemotron.yml` call `build-model.yml`.

The model lock files track `latest`, which means the Hugging Face `main`
branch. At build time, `build-model.yml` resolves `main` to a 40-character
commit, reads the model's LFS SHA-256 and size from that exact commit, hashes
the chat-template metadata, and passes the resolved values into the Docker
build. The resulting image tag includes the source revision, and the accepted
image is promoted to `latest` only after compatibility checks pass.

`build-controller.yml` publishes both controller and verifier images with
immutable SHA tags and `latest` aliases.

Rebuild the controller after changes to `cmd/`, `internal/`, schemas, prompts,
profiles, policy, or workflows that are consumed by the image.

## Start a task

1. Open the Gossoon task issue form with one requirement per line.
2. Wait for repository validation.
3. Add `gossoon:plan` as an authorized maintainer (or `gossoon:auto` to continue
   straight from planning into implementation and PR creation when each stage
   succeeds).
4. For `gossoon:plan`, review the contract comment and state branch at
   `AWAITING_APPROVAL`, then add `gossoon:approved`.

The resulting candidate pull request closes the original issue.

## Recovery

There is no automatic label handoff between agent steps.

- If planning fails before persistence, remove and re-add `gossoon:plan`.
- If planning persisted state but the issue-label swap failed, use the state
  status comment to confirm `AWAITING_APPROVAL`, then add `gossoon:approved`.
- If work or final verification fails before persistence, remove and re-add
  `gossoon:approved`. The authoritative state remains at the approval
  checkpoint.
- If persistence fails after creating a candidate commit but before committing
  state, inspect both refs before retrying; the candidate-ref CAS will prevent
  an unnoticed overwrite.
- If an issue is closed, open a new issue. The original state branch stays
  immutable.
- If a final state and pull request exist but the `done` label is missing,
  add `gossoon:done` manually after checking the pull request.

Failed model attempts are uploaded in `proposal-debug`, including each raw
draft/test/work result and feedback evidence.

## What the model did

Every request and reply is saved in the `proposal` artifact
(`proposal-debug` when the run fails) under `runs/<guid>/model/` as
`NNN-prompt.txt` and `NNN-reply.txt`. The `infer` log prints one line per reply
with its token counts, duration, and finish reason.

## Diagnosing slow runs

The `infer` job prints a `resources` line every minute and saves them in
`resource-usage.log`, next to `model-server.log`, in the `proposal` artifact
(`proposal-debug` when the run fails). Compare a slow run with a fast one:

- `mem_avail_mb` near zero, rising `major_faults`, `psi_mem` or `psi_io`: the
  model no longer fits in memory and is being re-read from disk.
- `steal_pct` above zero, or a different `cpu` in the first line: the runner
  itself is slower.
- `model_cpu` well below 100% per thread while `psi_cpu` is high: other
  processes, such as Go builds, are competing for cores.

## Local validation

```sh
go run ./cmd/gossoon validate --root .
go mod tidy
git diff --exit-code -- go.mod go.sum
go vet ./...
go test -race ./...
```
