# Security

## Privilege boundaries

The single agent workflow has four trust zones:

1. `resolve` reads the issue and state with `contents: read` and `issues: read`.
   It authorizes `gossoon:plan`, `gossoon:auto`, and `gossoon:approved`.
2. `infer` reads trusted control state, starts one model container, and creates
   untrusted artifacts. It has no repository write credential and cannot call
   the GitHub App.
3. `verify` has `permissions: {}`. It fetches public refs without a token and
   executes in a networkless verifier container.
4. `persist` is Environment-scoped. It mints the short-lived App token only
   after authoritative evidence exists and performs CAS updates.

Do not add the App private key, write token, or workflow permission to an
earlier job.

## Model filesystem boundary

Model file access goes through an in-process MCP server rooted at the candidate
`workspace/`. It has no direct repository or host path access. The server
rejects absolute paths, traversal, symlinks, oversized reads/writes, and
unsupported tool arguments. The implementation step gives the model no tools:
the controller reads file paths from its reply and writes them through the same
server and checks.

The planner test session can write only through the bounded server, and the
controller accepts only the one test file it names under the assigned step.
Contract source is read from disk by the controller. Work sessions return no
source in JSON; the controller synthesizes a diff after all file writes.

Acceptance files are chmod read-only before implementation sessions.

## Candidate execution

In-run feedback and final verification run candidate code with:

- no network;
- no GitHub token;
- a read-only container root filesystem;
- temporary Go caches;
- dropped Linux capabilities;
- `no-new-privileges`;
- bounded output and per-check timeouts.

Feedback evidence is not authoritative. It only helps the current model
session fix a step. The final reusable verification job recreates the candidate
from a Git ref, applies the proposal, and computes the tree hash.

## Persistence rules

- `main` is never checked out from untrusted candidate state for a workflow
  definition.
- The state and candidate refs are checked against their observed SHAs.
- The contract, task, and draft must agree.
- Evidence must bind task ID, step, candidate tree hash, contract hash, and the
  complete trusted check set.
- Every protected control-plane path must match the trusted tree byte-for-byte.
- The completion pull request is created after the candidate and state commits.
- The `done` label is the final issue API call.

## Repository policy

Protect `main` from direct pushes. Restrict `gossoon/state/**` and `agent/**`
to the GitHub App. Do not grant the App Workflows or Actions write permission.
It needs Issues, Contents, Pull requests, and Actions read access only.

The `gossoon:plan`, `gossoon:auto`, and `gossoon:approved` labels must be usable
only by approval-authorized collaborators.
