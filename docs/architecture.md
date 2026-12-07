# Architecture

`gossoon` separates proposals, isolated verification, and authoritative
persistence. Workflows and policy on protected `main` are trusted. Task text,
model output, candidate code, generated tests, and artifacts are untrusted
evidence.

## Per-job refs

Every issue task has one controller-generated UUID derived from the immutable
identity string `<owner>/<repo>#<issue-number>`. The first 128 bits of its
SHA-256 digest are formatted as a UUID with RFC variant/version bits set.
`task_id` is `issue-<number>`. Local fixture tasks continue to support
file-hash identity for offline testing.

- `gossoon/state/<job-guid>` is an orphan state-only branch containing the
  original `task-source.json`, revision-bound `requirements.json`, the frozen
  `contract.json`, acceptance tests, reviews, evidence, `PLAN.md`, and
  `state.json`.
- `agent/<task-id>/<job-guid>` branches from a reviewed `main` commit and
  contains only approved candidate changes below `workspace/`.

The state branch must not contain candidate production files, and the candidate
branch must not contain authoritative `state.json` or frozen test files.

## State machine

The Go controller owns all transitions. Models return schema-valid proposals
only. State schema 2 includes the source issue and uses labels as pending
handoff targets. `AWAITING_APPROVAL` is a durable checkpoint until an
authorized maintainer adds `gossoon:approved`. The state machine has cycle,
attempt, task-size, and contract-revision ceilings enforced by policy.

Issue labels only wake workflows. Each workflow resolves the label from the
event, derives identity, reads `state.json`, checks the expected phase, and
otherwise exits without changing state. `gossoon:plan` and
`gossoon:approved` additionally require a sender role from
`policy/approvals.json`.

## Privilege split

Planner and Doer workflows each have:

1. **resolve**: read-only issue/state access, no App secret, and an early
   phase/authorization check.
2. **infer**: read-only permissions, digest-pinned controller/model images,
   and bounded proposal artifacts.
3. **verify**: `permissions: {}`, a disposable candidate copy, no network, no
   repository credentials, dropped Linux capabilities, and a read-only
   container filesystem except temporary scratch mounts.
4. **persist-and-signal**: an Environment-scoped short-lived GitHub App
   token, optimistic ref updates, a status comment, and the next phase label as
   its final API call.

GitHub App writes use compare-and-swap on the observed branch SHA. A moved ref
or changed frozen hash aborts the handoff. On completion, the persistence
controller opens a pull request whose body closes the source issue, then
signals `gossoon:done`.

## Inference boundary

`internal/inference` renders the exact chat template through
`/apply-template`, tokenizes that rendered prompt through `/tokenize`, reserves
output and safety capacity, and rejects a request before generation when the
context budget would overflow. Final responses use grammar/JSON-schema
constrained decoding and strict Go decoding.

Model and chat-template references are recorded in `models/*.lock.json`.
Nemotron also has immutable revisions and GGUF SHA-256 checksums. Qwen
intentionally follows upstream `main` without model or chat-template checksums,
so each build downloads the latest file and relies on compatibility acceptance
to validate it. Runtime and model image digests are recorded only after the
corresponding GHCR build has produced them.

## Verification evidence

The verifier applies a structured edit proposal to a disposable candidate copy,
materializes frozen acceptance files, hashes the resulting tree, and runs only
trusted check IDs. Candidate execution cannot select shell commands, tests, or
network access. Evidence binds the task, step, contract hash, candidate
revision/tree hash, check commands, exit status, timeout/truncation state, and
output hash.

Passing tests remain evidence rather than proof. A fresh implementation-review
context must approve requirement satisfaction before the controller accepts a
step, and final verification is required before completion.
