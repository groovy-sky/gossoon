# Architecture

Gossoon separates model sessions, disposable evidence, and authoritative
persistence. Protected `main`, its workflows, schemas, prompts, profiles,
policy, and controller are trusted. Issue text, planner drafts, test files,
model-written code, command output, and artifacts are untrusted data.

## Refs

Each issue maps to one deterministic UUID and task ID:

- `gossoon/state/<job-guid>` is an orphan state-only branch.
- `agent/<task-id>/<job-guid>` starts from the reviewed `main` commit and
  receives one final candidate commit.

The state branch contains `requirements.json`, the original task snapshot,
`draft.json`, the frozen `contract.json`, acceptance files, evidence, proposal,
`PLAN.md`, and `state.json`.

## Planning

The planner command runs one Qwen model server for the job:

1. A fresh planner session returns a grammar-constrained draft with at most
   eight steps. The draft contains no step IDs, test IDs, source code, check
   commands, or baseline predictions.
2. The controller validates complete requirement coverage.
3. For each step, a fresh planner session writes one `_test.go` file through
   the bounded MCP filesystem server and returns only its path and summary.
4. The controller freezes each test, assigns `1..N` and `T1..TN`, assigns the
   trusted Go checks, reads the source from disk, and emits a contract.
5. `verify-candidate.yml` materializes the test files on a disposable main
   checkout and records baseline evidence. Baseline failure is expected.
6. Persistence stores the contract in state and swaps to
   `gossoon:awaiting-approval`.

No model output is copied from JSON into Go source. The on-disk file is the
acceptance artifact.

## Approval and implementation

After a maintainer adds `gossoon:approved`, the work command:

1. Loads the frozen task and contract from the expected state SHA.
2. Materializes tests cumulatively through the current step.
3. Asks the model for whole files, showing it the current files of the project,
   so that it needs no tools.
4. Saves each file in the bounded workspace. If the first step's tests only
   check folders and documentation, the controller creates them itself and goes
   straight to the checks; the model runs only if they fail.
5. Runs trusted checks in a verifier container with `--network=none`,
   `--read-only`, dropped capabilities, no credentials, and no new privileges.
6. Sends a new request with the current files and the bounded failure log, up to
   the configured attempt limit.
7. Repeats for the next step.
8. Synthesizes a proposal by diffing the final workspace against the untouched
   base. Frozen test files cannot enter the proposal.

The in-job feedback result is advisory. `verify-candidate.yml` then fetches the
candidate and control trees without credentials, applies the complete
proposal, materializes every frozen test, hashes the tree, and produces the
authoritative evidence.

Model source selection and image immutability are separate. Qwen and Nemotron
lock files select the mutable Hugging Face `latest` (`main`) source. During an
image build, the build workflow resolves that selector to one commit and validates
the exact LFS checksum, file size, and chat-template metadata. The published
image remains immutable and is identified by its GHCR digest.

## Persistence

The `gossoon-persist` environment is the only job that receives the App token.
The controller:

- verifies the observed state SHA and candidate SHA;
- verifies the frozen task, draft, and contract relationship;
- validates the final evidence against the materialized candidate tree;
- compares every protected path with trusted `main`;
- commits the proposal to the candidate branch;
- records final state and evidence with compare-and-swap;
- opens the pull request and only then swaps the phase label to `done`.

## State machine

```text
SPECIFYING
  plan_ready -> AWAITING_APPROVAL
                   approve -> IMPLEMENTING
                              verification_ready -> VERIFYING
                                                     checks_passed -> COMPLETE
                                                     checks_failed -> BLOCKED
```

Any nonterminal phase may block on an explicit controller error. State schema 3
does not contain workflow dispatches, pending labels, or per-step handoffs.
