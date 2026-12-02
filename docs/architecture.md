# Architecture

`gossoon` separates proposals, isolated verification, and authoritative
persistence. Workflows and policy on protected `main` are trusted. Task text,
model output, candidate code, generated tests, and artifacts are untrusted
evidence.

## Per-job refs

Every initial task has one controller-generated UUID derived from the exact task
file bytes. The first 128 bits of the SHA-256 digest are formatted as a UUID
with RFC variant/version bits set. Changing the task file creates a new job
identity; approvals and downstream handoffs carry the UUID stored in
`state.json`.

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
only. `AWAITING_APPROVAL` is a durable terminal checkpoint until an authorized
maintainer resumes the job. The state machine has cycle, attempt, and contract
revision ceilings enforced by `policy/limits.json`.

## Privilege split

Planner and Doer workflows each have:

1. **infer**: read-only permissions, digest-pinned controller/model images,
   and bounded proposal artifacts.
2. **verify**: `permissions: {}`, a disposable candidate copy, no network, no
   repository credentials, dropped Linux capabilities, and a read-only
   container filesystem except temporary scratch mounts.
3. **persist-and-dispatch**: an Environment-scoped short-lived GitHub App
   token, optimistic ref updates, and main-only dispatch as its final action.

GitHub App writes use compare-and-swap on the observed branch SHA. A moved ref
or changed frozen hash aborts the handoff.

## Inference boundary

`internal/inference` renders the exact chat template through
`/apply-template`, tokenizes that rendered prompt through `/tokenize`, reserves
output and safety capacity, and rejects a request before generation when the
context budget would overflow. Final responses use grammar/JSON-schema
constrained decoding and strict Go decoding.

Model and chat-template revisions plus GGUF SHA-256 checksums are frozen in
`models/*.lock.json`. Runtime and model image digests are recorded only after
the corresponding GHCR build has produced them.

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
