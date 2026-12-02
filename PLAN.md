# PLAN.md — GitHub-native, test-first Go agent (`gossoon`)

## 1. Objective

Build a public GitHub repository containing a minimal-footprint, resumable
software-development agent implemented in Go (`gossoon`).

All orchestration, inference, builds, verification, state storage, and review
runs execute through GitHub Actions using standard public GitHub-hosted Linux
runners. No Python runtime, local inference host, self-hosted runner, external
agent framework, or external database is required.

The agent uses:
- NVIDIA Nemotron 3 Nano 4B Q4_K_M for planning and progress/implementation evaluation.
- Qwen3-4B-Instruct-2507 Q4_K_M for bounded implementation and tool use.
- llama.cpp as the CPU inference server.
- A trusted Go controller (`gossoon`) that drives the LLM, enforces policy,
  evaluates results, and owns all state transitions and workflow dispatches.
- Isolated per-job Git refs keyed by `job_guid`: a trusted state ref
  (`gossoon/state/<job-guid>`) for contracts, frozen tests, and `state.json`,
  and a separate candidate branch (`agent/<task-id>/<job-guid>`) for code edits.
- Separate Planner and Doer GitHub Actions workflows (always dispatched on
  protected `main`) that hand off control in a bounded Planner -> Doer ->
  Planner evaluation loop, backed by a scheduled watchdog for crash recovery.
- GHCR for reproducible runtime/model images.
- GitHub Actions artifacts for detailed logs and evidence.

The system prioritizes correctness and resumability over inference speed.
Extra available time is spent on bounded verification and correction cycles,
not unlimited output generation or unbounded autonomous execution.

## 2. Scope and non-goals

### Required
- Reproducible CPU llama.cpp image builds.
- Separate Nemotron and Qwen model-image workflows.
- Exact model/runtime/version locks and checksum verification.
- Test-first planner.
- Contract validation and reasoning-based contract review.
- Tool-using Go doer with enforced file permissions.
- Isolated deterministic verification for both planner and doer phases.
- Reasoning-based implementation review.
- Per-job Git state refs (`job_guid`), separate Planner <-> Doer workflow handoff,
  and watchdog-driven crash recovery.
- A generated task dropdown maintained by a separate workflow that scans
  `workspace/**/task.json` and opens a reviewed PR for workflow-menu changes.
- Explicit approval and escalation policies.
- Tests for the controller and workflows themselves.

### Not required initially
- GPU inference, multimodal input, or multi-architecture images.
- A web UI, general-purpose unrestricted shell agent, or external database.
- Concurrent execution of dependent steps.
- Keeping both models resident in one job.
- Unlimited retries or automatic requirement changes.
- Running contributor-generated code in privileged jobs.

## 3. Trust model

The trusted computing boundary contains:
- Controller source and its release binary/image.
- Workflows from the protected default branch.
- Operator-authored policy.
- Approved task requirements and contract revisions.
- Reviewed runtime/model locks.

Model output, task attachments, source comments, issue text, candidate patches,
generated tests, test reports, and downloaded artifacts are untrusted proposals
or data. They never override controller policy.

Public repository content must contain no secrets. Logs, prompts, state, and
artifacts are public information unless explicitly configured otherwise.

Use one public repository initially, with strict logical separation between
trusted control files and generated candidate content. A separate control
repository may be added later if operational isolation requires it.

## 4. Repository layout

Protected `main` branch (trusted control plane + defined editable target):

```text
.github/workflows/
  build-runtime.yml
  build-nemotron.yml
  build-qwen.yml
  build-controller.yml
  validate-agent.yml
  agent-planner.yml
  agent-doer.yml
  agent-watchdog.yml
  sync-task-menu.yml
  verify-candidate.yml

containers/
  runtime.Dockerfile
  model.Dockerfile
  controller.Dockerfile
  verifier.Dockerfile

models/
  nemotron.lock.json
  qwen.lock.json

profiles/
  planner.json
  contract-reviewer.json
  executor.json
  implementation-reviewer.json

prompts/
  planner.txt
  contract-reviewer.txt
  doer.txt
  implementation-reviewer.txt

schemas/
  task.schema.json
  contract.schema.json
  doer-result.schema.json
  review.schema.json
  evidence.schema.json
  state.schema.json

policy/
  tools.json
  protected-paths.json
  approvals.json
  limits.json

cmd/gossoon/
internal/
  controller/
  inference/
  contracts/
  tools/
  verification/
  evidence/
  state/
  github/

tests/
  fixtures/
  integration/

workspace/               # Explicit editable target tree for initial single-repo tasks

docs/
  architecture.md
  operations.md
  security.md
```

Per-job Git refs (strictly separating trusted state from candidate code):

1. **Trusted state ref** (`gossoon/state/<job-guid>`, orphan state-only branch,
   writable only by the trusted persistence job via repository ruleset):

```text
requirements.json
task-source.json
contract.json
PLAN.md
state.json
acceptance/
reviews/
evidence/
```

2. **Candidate code branch** (`agent/<task-id>/<job-guid>`, branched from a
   reviewed `main` commit):
   - Contains only doer edits under the policy-approved target tree (initially
     `workspace/`; external-repository targeting may be added later).
   - Never stores `state.json`, frozen contracts, or control-plane edits, so
     candidate PRs against `main` stay free of state/control-plane drift.

The top-level `PLAN.md` on `main` is the implementation roadmap.
Each job's `PLAN.md` on `gossoon/state/<job-guid>` is a readable rendering of
its approved contract and state. Structured JSON (`state.json`), not Markdown
checkboxes, is the authoritative per-job state.

Workflows, controller binaries/images, policy, prompts, and schemas are always
loaded from protected `main`—never from a candidate or state branch.

## 5. Image build architecture

Build a shared llama.cpp CPU runtime and two model-specific images:

```text
pinned llama.cpp source + pinned build base
                  |
          llama-runtime@digest
             /            \
    nemotron@digest    qwen@digest
```

### Runtime build
- Pin the llama.cpp commit and base-image digest.
- Compile only required server/runtime components.
- Use portable CPU settings suitable for the selected hosted runner.
- Do not blindly use build-host-native CPU optimization.
- Record source commit, compiler, build options, and image digest.
- Publish only after runtime tests pass.

### Model builds
- Bake the exact GGUF into each model-specific image.
- Download from an explicit source repository and revision.
- Verify expected SHA-256 before building.
- Include required license/attribution and provenance.
- Reuse the runtime layer rather than rebuilding it per model.
- Use immutable tags for discovery; execution always selects a digest.
- Keep weights outside ordinary source commits.
- Make public GHCR package visibility an explicit operational step.

Each model lock includes:
- Official model identifier.
- GGUF repository, exact revision, and exact filename.
- File checksum and quantization.
- Runtime digest.
- Chat-template provenance/hash.
- License/provenance reference.
- Expected server compatibility checks.

Selected and revision-locked:
- Nemotron: `nvidia/NVIDIA-Nemotron-3-Nano-4B-GGUF` at
  `ba223d14e45525f7fae81db77ea8cabeb2fc6c25`, official NVIDIA source.
- Qwen: `Xylolabs/Qwen3-4B-Instruct-2507-GGUF` at
  `e255f408554c7935bb22aee3f21d1ed4f5e1d232`, Apache-2.0 provenance from the
  listed upstream Qwen model.

Exact filenames, byte sizes, GGUF SHA-256 values, and chat-template SHA-256
values are recorded in `models/`. Runtime and model image digests remain
deployment-generated until their trusted GHCR workflows publish them; those
values must not be invented.

## 6. Required workflow responsibilities

| Workflow | Responsibility |
|---|---|
| build-runtime.yml | Build/test/publish the pinned CPU runtime |
| build-nemotron.yml | Build/test/publish Nemotron with verified GGUF |
| build-qwen.yml | Build/test/publish Qwen with verified GGUF |
| build-controller.yml | Build/test/publish the trusted `gossoon` Go executable/image |
| validate-agent.yml | Validate Go, schemas, policy, prompts, and workflow changes |
| agent-planner.yml | Run Nemotron via `gossoon` (`infer` -> isolated `verify` -> trusted `persist-and-dispatch`): plan/freeze contract, validate baseline/final checks, evaluate doer progress, and dispatch `agent-doer.yml` (or stop) |
| agent-doer.yml | Run Qwen via `gossoon` (`infer` -> isolated `verify` -> trusted `persist-and-dispatch`): execute one bounded step, run isolated checks, fast-path retry on failed checks or hand off to `agent-planner.yml` |
| agent-watchdog.yml | Scheduled/manual recovery workflow scanning `gossoon/state/*` refs for stale, crashed, or cancelled pending dispatches |
| sync-task-menu.yml | Discover `workspace/**/task.json` and open a reviewed PR containing generated Planner task dropdown options |
| verify-candidate.yml | Reusable/isolated workflow running approved checks with `permissions: {}` and `--network=none` |

Share model-image build logic through a reusable workflow or shared build
scripts. Expose named Nemotron and Qwen entry points.

### Planner <-> Doer workflow handoff

Both `agent-planner.yml` and `agent-doer.yml` use the same 3-job privilege split:
1. `infer` (read-only): runs `gossoon` + model container; outputs structured
   proposal/edits as a bounded artifact. Never holds write credentials.
2. `verify` (isolated, `verify-candidate.yml`, `permissions: {}`, `--network=none`):
   runs baseline validation or final verification in `agent-planner.yml`, and
   step verification in `agent-doer.yml`. Never holds secrets or write tokens.
3. `persist-and-dispatch` (trusted, Environment-scoped to `main`): validates
   artifacts and frozen hashes, commits to `gossoon/state/<job-guid>` and/or
   `agent/<task-id>/<job-guid>`, and performs `workflow_dispatch` as its final step.

```text
manual/authorized start (controller derives job_guid from task-file hash)
        |
        v
  agent-planner.yml (dispatched on ref: main)
    [infer (Nemotron)] -> [verify (isolated, baseline/final)] -> [persist-and-dispatch]
    - creates/loads gossoon/state/<job-guid> and agent/<task-id>/<job-guid>
    - verifies frozen contract/test hashes on every load
    - plans & freezes contract (initial) OR evaluates passing doer diff + evidence
    - commits updated state.json to gossoon/state/<job-guid>
    - if next step / retry authorized -> final step dispatches agent-doer.yml on ref: main
    - if COMPLETE / BLOCKED / AWAITING_APPROVAL -> stops (no dispatch)
        |
        | workflow_dispatch (ref: main; inputs: task_id, job_guid, expected_state_sha, idempotency_key)
        v
  agent-doer.yml (dispatched on ref: main)
    [infer (Qwen)] -> [verify (isolated)] -> [persist-and-dispatch]
    - loads gossoon/state/<job-guid> at expected_state_sha (rejects mismatch)
    - runs Qwen for one bounded step; applies validated edits to target tree
    - runs isolated verification job (permissions: {}, --network=none)
    - trusted persist job commits candidate diff (agent/...) + evidence & state (gossoon/state/...)
    - if checks failed & attempts remain -> fast-path re-dispatches agent-doer.yml (skips Nemotron)
    - if checks passed, attempts exhausted, or contract_issue -> dispatches agent-planner.yml on ref: main
        |
        +------> back to agent-planner.yml (or retry agent-doer.yml)
```

Orchestration and security rules:
- **Always dispatch on `ref: main`:** Every `workflow_dispatch` call targets
  `ref: main` so workflow definitions, controller images, policy, and prompts
  are never loaded from candidate or state branches. `task_id`, `job_guid`,
  `expected_state_sha`, and `idempotency_key` are passed strictly as inputs.
- **Per-job concurrency and `job_guid`:** an initial Planner start derives
  `job_guid` in the controller from the exact task-file bytes and the SHA-256
  digest. Planner start concurrency serializes on the selected `task_file`
  because workflow-level concurrency expressions cannot call `hashFiles`;
  approvals and paired handoffs carry the stored `job_guid` explicitly. The
  Doer always requires the authoritative `job_guid`. Both paths use a
  `cancel-in-progress: false` per-job concurrency group.
  and embed `idempotency_key` in `run-name` so in-flight or prior dispatches
  can be discovered by the watchdog.
- **No commits after dispatch:** `workflow_dispatch` is strictly the last step
  of `persist-and-dispatch`. `expected_state_sha` is the commit SHA of
  `gossoon/state/<job-guid>` passed in the dispatch; the receiver claims the
  handoff by advancing that ref. Because GitHub keeps at most one pending run
  per concurrency group, any run cancelled by a duplicate dispatch is recovered
  by `agent-watchdog.yml`.
- **Scoped GitHub App token:** Because `GITHUB_TOKEN` cannot trigger downstream
  `workflow_dispatch` runs, `persist-and-dispatch` mints a short-lived GitHub
  App installation token from credentials stored in a GitHub Actions
  **Environment restricted to `main`** (never as a plain repository secret).
  - App permissions: `actions: write`, `contents: write`, `pull_requests: write`.
  - Explicitly **no `workflows` permission**, so GitHub rejects any push
    touching `.github/workflows/`.
  - The App must **not** be allowed to bypass branch protection on `main`.
  - Repository rulesets restrict pushes to `gossoon/state/**` and `agent/**`
    to the App, and `on: push` workflows explicitly exclude `agent/**` and
    `gossoon/state/**` so App pushes do not trigger unintended CI runs.
- **Separate workflow-menu maintainer:** `sync-task-menu.yml` uses a different
  Environment-scoped App with Workflows permission only for reviewed
  `automation/task-menu/**` pull requests. It cannot bypass `main` and its
  credentials are never available to Planner, Doer, persistence, or candidate
  execution jobs.
- Never rely on a bot commit triggering the next workflow.
- Contributor PR validation is read-only and cannot publish images, mutate state,
  dispatch privileged agent tasks, or replace trusted controller artifacts.
- Publishing occurs only from authorized trusted revisions. Pin third-party
  Actions to reviewed full commit SHAs.

## 7. Inference configuration

Use distinct role profiles outside the model images.

Vendor baseline identified during research for the exact selected models:
- Nemotron reasoning: temperature 1.0, top_p 0.95.
- Nemotron tool calling: temperature 0.6, top_p 0.95.
- Qwen3-4B-Instruct-2507: temperature 0.7, top_p 0.8, top_k 20, min_p 0.
- Qwen3-4B-Instruct-2507 is non-thinking-only.
- Nemotron supports reasoning-enabled/disabled template behavior, which must
  be verified in the exact GGUF and pinned llama.cpp build.

Revalidate these baselines against pinned primary documentation before locking
the implementation. Example API snippets are not necessarily recommendations.

Proposed deployment limits, not vendor recommendations:

| Role | Model | Temperature | Top-p | Output cap |
|---|---|---:|---:|---:|
| Planner | Nemotron, reasoning enabled | 1.0 | 0.95 | 8,192 |
| Contract reviewer | Nemotron, fresh reasoning context | 1.0 | 0.95 | 4,096 |
| Implementation reviewer | Nemotron, fresh reasoning context | 1.0 | 0.95 | 4,096 |
| Executor | Qwen Instruct | 0.7 | 0.8 | 4,096 |

Initial runtime experiment:
- Explicit Ubuntu runner label, initially ubuntu-24.04.
- CPU inference; approximately four generation threads as a starting point.
- One inference request/slot.
- Context experiments at 8,192 and 16,384 tokens.
- Only the phase's required model image pulled and loaded.
- Bounded request, phase, and workflow deadlines.

Explicitly configure all relevant samplers. Do not let unnoticed llama.cpp
defaults introduce additional top-k/min-p or repetition filtering.
Nemotron additional-filter choices require benchmarking; do not attribute them
to NVIDIA unless the pinned documentation supports them.

Context capacity is not output length.
Because `/tokenize` alone does not apply the model's chat template, the
controller must count tokens on the exact chat-template-rendered prompt (via
the pinned server's template/tokenization support verified in M1), including
tool schemas/results, and reserve output plus a safety margin.
Use `llama-server` grammar/JSON-schema constrained decoding (`response_format`)
for structured final outputs so 4B models reliably produce schema-valid JSON,
while validating strictly in Go (`DisallowUnknownFields` plus semantic checks).
M1 must explicitly test whether constrained JSON output works cleanly alongside
Nemotron's reasoning mode in the pinned `llama.cpp` build; if not, separate the
reasoning pass from the constrained JSON extraction pass.
Reject over-budget input or compact it explicitly without losing requirements.
Reject truncated plans, edits, tool arguments, and review verdicts.

Do not configure 32K–262K output as a default. The exact selected 4B model's
documented context is not evidence of a 1M output capability.

## 8. Go controller design

Prefer the Go standard library. Add dependencies only for a justified,
reviewed requirement.

Modules:
- controller: deterministic phase/state transitions.
- inference: bounded HTTP requests and optional streaming to llama-server.
- contracts: schema and semantic validation, requirement/test mapping.
- tools: allowlisted file inspection and structured edit proposals (`propose_edit`).
- verification: fixed checks and isolated execution coordination.
- evidence: immutable provenance and source/contract binding.
- state: versioned checkpoints and event history.
- github: contents, commits, PRs, artifacts, dispatch, and concurrency handling.

Suggested command boundaries:
- start
- plan
- review-contract
- implement
- verify
- evaluate
- approve
- dispatch
- watchdog
- resume

Approval and acceptance are controller decisions. Neither model can directly
invoke authoritative state mutation.

## 9. Task state machine (per-job state ref, keyed by `job_guid`)

```text
[agent-planner.yml] (infer -> verify -> persist-and-dispatch)
  SPECIFYING
    -> CONTRACT_REVIEW
    -> BASELINE_VALIDATION (isolated verify)
    -> AWAITING_APPROVAL (when policy requires human approval; stop until approved)
    -> CONTRACT_READY
    -> DISPATCH_DOER  ------------------> [agent-doer.yml] (infer -> verify -> persist-and-dispatch)
                                            IMPLEMENTING
                                              -> VERIFYING (isolated verify)
                                              -> checks failed & attempts left?
                                                   yes -> NEEDS_CHANGES -> DISPATCH_DOER (fast-path, skips Nemotron)
                                                   no  -> DOER_DONE -> DISPATCH_PLANNER
                                                                             |
[agent-planner.yml] <--------------------------------------------------------+
  EVALUATING (IMPLEMENTATION_REVIEW)
    -> STEP_ACCEPTED -> (more steps? DISPATCH_DOER : FINAL_VERIFICATION (isolated verify) -> COMPLETE)
    -> NEEDS_CHANGES -> (attempts left? DISPATCH_DOER : BLOCKED)
    -> CONTRACT_AMENDMENT -> CONTRACT_REVIEW
    -> AWAITING_APPROVAL (stop until human approval resumes loop)
    -> BLOCKED (stop, no dispatch)
```

Human approval mechanism:
- Transitions into `AWAITING_APPROVAL` commit state and stop without dispatching.
- An authorized maintainer approves via a manual `workflow_dispatch` on
  `agent-planner.yml` (`ref: main`, `action: approve`, `job_guid`,
  `expected_state_sha`)—optionally gated by a GitHub Actions Environment with
  required reviewers—which records the human approval decision in `state.json`
  and resumes the loop.

State records (stored in `state.json` on trusted ref `gossoon/state/<job-guid>`):
- Schema version, `task_id`, `job_guid`, `state_branch`, and `candidate_branch`.
- Requirements, contract, prompt, profile, and policy revisions (from `main`),
  plus frozen contract and acceptance-test SHA-256 hashes verified on every load.
- Runtime/model digests.
- Current phase, step, and total cycle count (hard ceiling against runaway loops).
- Candidate commit SHA on `agent/<task-id>/<job-guid>`.
- Attempt/revision counts.
- Pending dispatch target, timestamp, and deterministic `idempotency_key`.
- Evidence references and next action.

Note: `state.json` cannot contain its own commit SHA. `expected_state_sha` is
the `gossoon/state/<job-guid>` branch head SHA passed in the `workflow_dispatch`
payload. The sender must not commit again after dispatching; the receiver
verifies `expected_state_sha` matches the current ref head and claims the
handoff by committing the next state transition.

Every transition has explicit preconditions and a durable event.
A fresh workflow invocation loads state from `gossoon/state/<job-guid>` at
`expected_state_sha` and never assumes a persisted runner workspace.

## 10. Planner responsibilities and prompt contract

Planner inputs:
- Authoritative requirements.
- Exact repository revision.
- Relevant files, existing APIs, and project conventions.
- Operator file permissions and dependency policy.
- Resource limits and output schema.

Planner must:
- Identify ambiguities and missing evidence.
- Define observable behavior and interfaces before tests.
- Propose acceptance tests before production implementation.
- Map every requirement to tests or an explicit manual check.
- Cover normal behavior, invalid input, boundaries, and relevant failures.
- Prefer deterministic fixtures and no unnecessary live services.
- Propose small dependency-ordered steps and exact editable paths.
- Distinguish expected baseline failures from already-existing behavior.
- Return a structured proposal, not an unrestricted reasoning transcript.
- Block when ambiguity changes required behavior.
- Never claim to have read files or executed tests without evidence.

Planner must not:
- Implement production code.
- Weaken existing tests.
- Invent requirements, repository APIs, or dependency availability.
- Change controller policy, workflows, model locks, or approval rules.
- Claim its own proposal is approved.

Save the complete prompt and version it. Supply task evidence as separate data,
not by interpolating it into the trusted system instructions.

## 11. Acceptance tests written before implementation

The planner proposes the full acceptance contract before the doer starts.
A fresh-context contract reviewer checks:
- Whether tests match user requirements.
- Whether assertions are meaningful.
- Whether coverage includes important failure behavior.
- Whether interfaces exist or are explicitly proposed.
- Whether tests avoid implementation-specific assumptions.
- Whether expected results have a defensible oracle.

Baseline validation:
1. Validate schemas, paths, and permission boundaries.
2. Compile the test harness, using approved interface stubs if necessary.
3. Run tests against the baseline in isolation.
4. Record tests that pass, tests that fail, and failure reasons.
5. Reject invalid harnesses and unexplained failures.
6. Freeze the approved contract and test hashes.

A compiler error alone is not proof that a behavioral test detects its defect.
Not every new test must fail if its behavior already exists.

### Multi-step test activation

Do not require every future-step test to pass before accepting the first step.

All acceptance tests are authored and frozen in advance. The trusted contract
maps test files/cases to steps and defines which checks activate at each gate.

At step N run:
- Baseline regression checks.
- Approved acceptance checks for completed steps.
- Approved checks for step N.

At final verification run all approved acceptance checks and the full suite.

Future-step tests must not break compilation or accidentally execute early.
Design package/harness boundaries and activation selection before implementation.
Prefer external behavioral harnesses for future interfaces where needed.
Start with one coherent step per contract if staged activation is not yet sound.

Only the trusted controller selects activation; the doer cannot alter tags,
commands, selection, assertions, or test files.

## 12. Doer responsibilities and prompt contract

Doer receives:
- One approved step.
- Exact source and contract revisions.
- Relevant code and tests.
- Exact editable production paths.
- Available tool schemas and resource limits.
- Actual failure excerpts from prior attempts.

Doer must:
- Implement the smallest change satisfying the step.
- Preserve unrelated behavior.
- Use permitted dependencies and existing conventions.
- Inspect missing files through allowed tools.
- Submit structured edits (`propose_edit`) tied to the current source revision.
- Report blocked or contract_issue when appropriate.
- Report readiness for verification, never authoritative completion.
- Use actual evidence, never claim tests ran when they did not.

Doer must not:
- Edit protected contracts, acceptance tests, policy, workflows, or model locks.
- Skip tests or weaken assertions.
- Special-case test fixtures merely to create apparent success.
- Execute arbitrary shell commands or unauthorized network operations.
- Implement unrelated/future steps.

Initial tools:
- read_files(paths)
- propose_edit(base_revision, file_path, edits) — structured exact search/replace
  blocks or bounded whole-file replacement (more reliable for 4B models than raw
  unified diffs with line numbers)
- request_checks(check_ids)

request_checks queues trusted verification; it does not execute privileged
commands inside the inference job.

Enforce permissions in Go. Normalize paths, reject traversal and symlinks,
limit file sizes, validate revisions, and validate every proposed edit.
After isolated verification completes, the trusted `persist-and-dispatch` job
in `agent-doer.yml` commits the candidate changes to `agent/<task-id>/<job-guid>`
and the evidence/state to `gossoon/state/<job-guid>`. If checks failed and
attempt budget remains, `gossoon` fast-paths directly to `NEEDS_CHANGES` and
re-dispatches `agent-doer.yml` with the failure excerpt (skipping Nemotron);
otherwise it dispatches `agent-planner.yml` on `ref: main` for evaluation.

## 13. Verification and implementation review

Verification executes fixed commands selected by trusted check identifiers,
not model-generated shell strings.

Evidence includes:
- Task/step ID.
- Requirements and contract revision.
- Candidate commit/tree hash.
- Runtime, prompt, profile, and policy revisions.
- Workflow/job/run identifiers.
- Command/check IDs and exit status.
- Expected tests actually executed.
- Timeout/truncation status.
- Full-log artifact references.
- Concise findings.

Run candidate code and generated tests without write credentials or secrets.
Use restricted disposable execution with no Docker socket, unnecessary host
mounts, or network access. A container or hosted VM is not automatically a
sufficient sandbox; document the actual isolation boundary.

A fresh-context Nemotron reviewer receives:
- Original requirements.
- Approved contract.
- Exact candidate diff.
- Actual checks and evidence.
- Relevant outputs and unresolved assumptions.

Reviewer returns:
- approve
- needs_changes
- contract_issue
- blocked

It must identify requirement-specific findings and must not accept solely
because the doer says done. Fresh context is role separation, not independent
verification.

Controller acceptance requires:
- Required checks passed and expected tests ran.
- Protected artifacts unchanged.
- Evidence matches the exact candidate and contract.
- Reviewer approval.
- Any required human approvals.
- Final full-suite verification before task completion.

Passing tests is evidence, not proof that all requirements were correctly
captured or that generated code cannot manipulate a weak harness.

## 14. Contract amendments and human escalation

Wrong tests or requirements use a separate amendment path:
1. Record the defect and conflicting requirement.
2. Reviewer evaluates it.
3. Planner proposes a justified new contract revision.
4. Obtain human approval for changed requested behavior.
5. Revalidate baseline/harness.
6. Re-run candidate verification against the new contract.

Never silently weaken tests to accommodate an implementation.

Initial proposed limits:
- One bounded step per doer assignment.
- Three attempts per step.
- Two contract revisions before escalation.
- Bounded model rounds, tool calls, input/output, and wall-clock time.
- Human approval for consequential external actions.

Limits are policy, not prompt suggestions.

## 15. GitHub persistence and orchestration

Per-job state on `gossoon/state/<job-guid>` is authoritative; local runner
state is temporary. Separating `gossoon/state/<job-guid>` (trusted state,
frozen contracts, acceptance tests, reviews, evidence) from
`agent/<task-id>/<job-guid>` (candidate edits under the allowed target tree)
keeps protected `main` free of mutable runtime commits and prevents candidate
PRs from mixing untrusted code with trusted state. Workflows, controller
binaries, policy, and prompts are always read from protected `main`.

Persist milestones and concise decisions on `gossoon/state/<job-guid>`:
- Approved requirements/contracts/tests and their frozen SHA-256 hashes.
- Phase transitions and cycle/attempt counters (`state.json`).
- Candidate commit SHA and evidence references.
- Review verdicts, human approvals, and amendment history.

Use Actions artifacts for verbose logs, not as the only durable task memory.
If artifact retention expires, either retained evidence supports audit or the
candidate must be reverified before acceptance.

Use the Go GitHub client to:
- Create `gossoon/state/<job-guid>` and `agent/<task-id>/<job-guid>` from a
  reviewed base commit on `main` using the controller-derived `job_guid`.
- Read state from `gossoon/state/<job-guid>` at `expected_state_sha` (refuse
  stale, diverged, or hash-mismatched state).
- Publish state and candidate updates with optimistic concurrency / conflict
  detection (Git ref compare-and-swap).
- Open or update a candidate PR from `agent/<task-id>/<job-guid>` when ready
  for human review.
- Retrieve bounded artifacts.
- Dispatch the paired workflow (`agent-planner.yml` <-> `agent-doer.yml`)
  strictly on `ref: main` as the final step of `persist-and-dispatch` using a
  short-lived GitHub App token after verifying cycle/attempt budgets.

Serialize writers per `job_guid` (via GitHub Actions `concurrency:` plus Git
ref compare-and-swap) and refuse blind overwrites.
Use short-lived, least-privilege tokens from an Environment restricted to
`main`; cross-job writes and workflow dispatches belong exclusively to trusted
`persist-and-dispatch` jobs that never execute candidate content.

Never blindly restore an untrusted artifact over the trusted checkout.
Validate artifact paths, sizes, schemas, hashes, candidate revision, and policy.

## 16. Crash recovery and idempotency

Checkpoint to `gossoon/state/<job-guid>` after each durable phase, before
dispatching the next workflow, and make no further commits after dispatch.
Record pending dispatches with a timestamp and deterministic `idempotency_key`,
and embed `idempotency_key` in the dispatched workflow's `run-name`.

`agent-watchdog.yml` runs on a schedule (and on manual dispatch) to scan active
`gossoon/state/*` refs for stale pending dispatches or cancelled queued runs:
- Checks recent workflow runs matching the `idempotency_key` in `run-name`.
- If a run is still in progress, leaves it alone.
- If the handoff was lost, timed out, or cancelled and retry budget remains,
  re-dispatches the target workflow on `ref: main` with the same `expected_state_sha`.
- If retry budget is exhausted or state is ambiguous, transitions the job to
  `BLOCKED` so a maintainer can inspect and resume.

On resume:
- Reconcile pending PR/commit/dispatch actions.
- Recover evidence only if revisions and frozen hashes match.
- Do not repeat ambiguous consequential actions automatically.
- Reject stale reviews and results.
- Do not treat a model process restart as loss of task memory.

Do not persist model-internal inference state or unlimited transcripts.
Persist actionable summaries, structured progress, decisions, and evidence.

## 17. Public-repository security requirements

- Restrict agent dispatch and mutation to authorized maintainers.
- Always dispatch `agent-planner.yml` and `agent-doer.yml` on `ref: main`.
- Store GitHub App credentials in a GitHub Actions Environment restricted to
  `main`, never as plain repository secrets; omit the `workflows` permission
  and deny bypass of `main` branch protection.
- Protect `gossoon/state/**` and `agent/**` with repository rulesets so only
  the trusted App can push, and exclude those refs from `on: push` CI triggers.
- Treat issue text and PR content as untrusted input.
- Contributor PR workflows are read-only.
- Never execute candidate code under a privileged pull_request_target path.
- Keep checkout credentials out of candidate/test jobs (in both planner and doer).
- Separate inference, candidate execution, review, and persistence privileges.
- Protect trusted default-branch workflows and policy.
- Prevent the agent from modifying its own execution permissions.
- Validate image provenance and prefer digest-pinned images. Workflow image
  inputs also accept GHCR tags and untagged references (implicit `latest`).
- Do not make attacker-provided artifact metadata authoritative.
- Avoid prompt/log/state exposure of credentials or private data.
- Record all mutation decisions and permission violations.

## 18. Evaluation plan

Benchmark both exact GGUF/runtime combinations before enabling autonomy.

Image acceptance:
- Server loads and becomes ready within deadline.
- Basic inference produces a valid response.
- Chat-template-aware token counting matches actual server prompt tokens.
- Structured tool calls parse correctly.
- Tool-result continuation works.
- Nemotron thinking configuration behaves as intended, including whether
  grammar/JSON-schema constrained decoding works alongside reasoning mode.
- Complete structured final outputs are produced.
- Truncation and malformed responses are rejected.
- Context fits measured memory limits.

Configuration experiments:
- Vendor sampling baseline versus explicit lower-temperature candidate.
- 4K versus 8K planner output allowance.
- 8K versus 16K context.
- Repeated fixed tasks, not one favorable run.

Measure:
- Requirement/test coverage and test validity.
- Successful tasks and valid tool arguments.
- Implementation correctness.
- Incorrect reviewer approval rate.
- Retry counts and contract amendments.
- Latency, tokens, memory, disk usage, and workflow completion.
- Resume reliability and stale-evidence rejection.

Check current hosted-runner, job, registry, artifact, and usage limits before
final deployment. Do not assume free public compute is unlimited per-job runtime.

## 19. Test-first implementation milestones

All boxes start unchecked. Mark complete only with revision-bound evidence.

### Current implementation status

The controller, strict assets, two-ref persistence client, bounded tools,
isolation workflow, watchdog, model build workflows, and local M1.5 handoff
scaffold are implemented in this repository. `go test -race ./...`, `go vet
./...`, `go run ./cmd/gossoon validate --root .`, module-tidiness checks, and
workflow YAML parsing pass locally.

External acceptance remains outstanding and intentionally unchecked below:
GitHub Environments/App/rulesets must be configured by an operator; GHCR images
must actually be built, compatibility-tested, benchmarked, and published; and a
representative hosted-runner task must produce auditable end-to-end evidence.
The public workflows are designed to fail closed until GHCR image variables and
those operator-managed controls exist.

### M0 — Specification and trust boundary
- [ ] Freeze requirements, threat model, editable target boundary (`workspace/`), and operator policy.
- [ ] Clean up module path and Go version in `go.mod` and align `README.md`.
- [ ] Define schemas, two-ref layout (`gossoon/state/<job-guid>` + `agent/<task-id>/<job-guid>`), and `job_guid` state transitions including `AWAITING_APPROVAL`.
- [ ] Select exact GGUF sources and verify licensing/provenance.
- [ ] Define isolated runner/container boundaries and offline Go test dependency strategy.
- [ ] Configure Environment-scoped GitHub App (restricted to `main`, no `workflows` permission) and rulesets for `gossoon/state/**` and `agent/**`.
Acceptance: reviewed architecture, schemas, and explicit unresolved decisions.

### M1 — Reproducible inference images
- [ ] Implement runtime build workflow and Dockerfile.
- [ ] Implement Nemotron build workflow (with runner disk-space hygiene).
- [ ] Implement Qwen build workflow (with runner disk-space hygiene).
- [ ] Verify checksums, licenses, server startup, chat-template-aware token counting, Nemotron reasoning + constrained JSON compatibility, inference, and tool parsing.
- [ ] Publish public GHCR images and record immutable digests.
Acceptance: both exact images pass compatibility and resource benchmarks.

### M1.5 — Thin vertical slice (viability gate)
- [ ] Build a deliberately minimal, owner-triggered prototype (fixed fixture task under `workspace/`, minimal CLI + single-step Planner -> Doer -> isolated verify -> Planner evaluate loop, before full M2–M6 hardening).
- [ ] Measure wall-clock time, JSON validity, `propose_edit` success rate, and review accuracy on hosted runners.
Acceptance: proves 4B models and Planner <-> Doer handoff are viable before investing in M2–M8 hardening.

### M2 — Trusted Go controller core
- [ ] Write tests first for schemas and state transitions.
- [ ] Implement atomic checkpoints and revision checks.
- [ ] Implement bounded inference client and response validation.
- [ ] Reject unknown fields, malformed tool arguments, and truncation.
- [ ] Implement prompt/profile/policy provenance.
Acceptance: controller tests pass; no model can directly transition to accepted.

### M3 — Test-first planner and contract review
- [ ] Version planner and reviewer prompts.
- [ ] Implement structured contract generation.
- [ ] Enforce operator permissions independently of planner output.
- [ ] Validate requirement/test mapping and test activation.
- [ ] Implement baseline validation and contract approval.
Acceptance: valid contract freezes before implementation; invalid tests block.

### M4 — Go doer and bounded tools
- [ ] Write path, symlink, edit, and allowlist tests first.
- [ ] Implement read_files and propose_edit.
- [ ] Implement queued verification requests.
- [ ] Implement attempt limits and evidence-based retries.
Acceptance: forbidden changes and arbitrary command requests are rejected.

### M5 — Isolated verification and review
- [ ] Write evidence/staleness and activation tests first.
- [ ] Implement trusted checks and expected-test execution validation.
- [ ] Implement fresh-context implementation review.
- [ ] Implement controller acceptance and final full-suite gate.
Acceptance: stale evidence, missing tests, and protected-file changes block.

### M6 — GitHub persistence, watchdog, and resume
- [ ] Write mocked GitHub API tests first.
- [ ] Implement state commits (`gossoon/state/<job-guid>`), candidate commits/PRs (`agent/<task-id>/<job-guid>`), `ref: main` dispatch, and conflict handling.
- [ ] Implement artifact validation and evidence references.
- [ ] Implement `agent-watchdog.yml` and pending-action reconciliation.
Acceptance: crashes, timeouts, and cancelled queued runs resume without duplicate writes or stale acceptance.

### M7 — Public workflow hardening
- [ ] Separate read-only generation/testing from Environment-scoped trusted persistence in both `agent-planner.yml` and `agent-doer.yml`.
- [ ] Pin Actions and images; restrict authorized entry points and enforce `gossoon/state/**` + `agent/**` rulesets.
- [ ] Keep the persistence App without Workflows permission; use a separate
      Environment-scoped workflow-sync App restricted to reviewed
      `automation/task-menu/**` updates.
- [ ] Validate no secret or write token reaches candidate execution and no `on: push` loop triggers on App pushes.
- [ ] Test malicious paths, artifacts, tool calls, and prompt injection.
Acceptance: contributor input cannot publish, modify policy, or accept work.

### M8 — End-to-end release
- [ ] Run representative tasks through all phases.
- [ ] Exercise failed tests, wrong contracts, timeout, crash, and resume.
- [ ] Record benchmark results and operating limits.
- [ ] Document deployment, recovery, approvals, and model updates.
Acceptance: reproducible image-to-completion flow with auditable evidence.

## 20. Definition of done

The system is complete only when:
- Both model-image workflows produce tested, digest-pinned public images.
- All required Go components are implemented and tested.
- Planner writes acceptance tests before implementation.
- Approved contracts and tests cannot be weakened by the doer.
- Staged checks and final verification operate correctly.
- Reviews and acceptance bind to exact revisions.
- GitHub state resumes after interrupted runs.
- Untrusted candidate execution cannot obtain mutation credentials.
- Public contributor input cannot alter the trust boundary.
- Limits, failures, amendments, and human escalation are explicit.
- End-to-end workflow evidence demonstrates the above.

No model verdict alone is sufficient evidence of completion.
