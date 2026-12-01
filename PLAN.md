# PLAN.md — GitHub-native, test-first Go agent

## 1. Objective

Build a public GitHub repository containing a minimal-footprint, resumable
software-development agent implemented in Go.

All orchestration, inference, builds, verification, state storage, and review
runs execute through GitHub Actions using standard public GitHub-hosted Linux
runners. No Python runtime, local inference host, self-hosted runner, external
agent framework, or external database is required.

The agent uses:
- NVIDIA Nemotron 3 Nano 4B Q4_K_M for planning and reasoning-based review.
- Qwen3-4B-Instruct-2507 Q4_K_M for bounded implementation and tool use.
- llama.cpp as the CPU inference server.
- A trusted Go controller for policy enforcement and state transitions.
- GitHub repository commits for durable state and approved contracts.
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
- Isolated deterministic verification.
- Reasoning-based implementation review.
- GitHub-backed checkpoints and resumable workflow dispatch.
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

```text
.github/workflows/
  build-runtime.yml
  build-nemotron.yml
  build-qwen.yml
  build-controller.yml
  validate-agent.yml
  agent-cycle.yml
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

cmd/agent/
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

tasks/
  T001/
    requirements.json
    contract.json
    PLAN.md
    state.json
    acceptance/
    reviews/
    evidence/

docs/
  architecture.md
  operations.md
  security.md
```

The top-level PLAN.md is the implementation roadmap.
Each task's PLAN.md is a readable rendering of its approved contract and state.
Structured JSON, not Markdown checkboxes, is the authoritative task state.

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

Unresolved: select and independently validate the exact GGUF source for both
models. Do not invent filenames, digests, or revisions.

## 6. Required workflow responsibilities

| Workflow | Responsibility |
|---|---|
| build-runtime.yml | Build/test/publish the pinned CPU runtime |
| build-nemotron.yml | Build/test/publish Nemotron with verified GGUF |
| build-qwen.yml | Build/test/publish Qwen with verified GGUF |
| build-controller.yml | Build/test/publish the trusted Go executable/image |
| validate-agent.yml | Validate Go, schemas, policy, prompts, and workflow changes |
| agent-cycle.yml | Execute one bounded planning, implementation, or review phase |
| verify-candidate.yml | Run approved checks in a restricted environment |

Share model-image build logic through a reusable workflow or shared build
scripts. Expose named Nemotron and Qwen entry points.

Contributor PR validation is read-only and cannot publish images, mutate state,
dispatch privileged agent tasks, or replace trusted controller artifacts.

Publishing occurs only from authorized trusted revisions. Pin third-party
Actions to reviewed full commit SHAs.

Do not rely on a bot commit triggering the next workflow. Use explicit dispatch
or another deliberately configured orchestration mechanism.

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
The controller counts input after chat-template rendering, includes tool
schemas/results, and reserves output plus a safety margin.
Reject over-budget input or compact it explicitly without losing requirements.
Reject truncated plans, patches, tool arguments, and review verdicts.

Do not configure 32K–262K output as a default. The exact selected 4B model's
documented context is not evidence of a 1M output capability.

## 8. Go controller design

Prefer the Go standard library. Add dependencies only for a justified,
reviewed requirement.

Modules:
- controller: deterministic phase/state transitions.
- inference: bounded HTTP requests and optional streaming to llama-server.
- contracts: schema and semantic validation, requirement/test mapping.
- tools: allowlisted file inspection and patch proposals.
- verification: fixed checks and isolated execution coordination.
- evidence: immutable provenance and source/contract binding.
- state: versioned checkpoints and event history.
- github: contents, commits, PRs, artifacts, dispatch, and concurrency handling.

Suggested command boundaries:
- plan
- review-contract
- implement
- verify
- review-implementation
- approve-contract
- accept
- resume

Approval and acceptance are controller decisions. Neither model can directly
invoke authoritative state mutation.

## 9. Task state machine

```text
SPECIFYING
  -> CONTRACT_REVIEW
  -> BASELINE_VALIDATION
  -> CONTRACT_READY
  -> IMPLEMENTING
  -> VERIFYING
  -> IMPLEMENTATION_REVIEW
       -> STEP_ACCEPTED -> next step
       -> NEEDS_CHANGES -> IMPLEMENTING
       -> CONTRACT_AMENDMENT -> CONTRACT_REVIEW
       -> BLOCKED
  -> FINAL_VERIFICATION
  -> COMPLETE
```

State records:
- Schema version and task identifier.
- Requirements, contract, prompt, profile, and policy revisions.
- Runtime/model digests.
- Current phase and step.
- Candidate source commit.
- Attempt/revision counts.
- Pending action and idempotency key.
- Evidence references and next action.
- Last committed checkpoint revision.

Every transition has explicit preconditions and a durable event.
A fresh invocation resumes from committed state, not an assumed runner workspace.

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
- Submit patches tied to the current source revision.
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
- propose_patch(base_revision, patch)
- request_checks(check_ids)

request_checks queues trusted verification; it does not execute privileged
commands inside the inference job.

Enforce permissions in Go. Normalize paths, reject traversal and symlinks,
limit file sizes, validate revisions, and validate every proposed change.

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

Repository state is authoritative; local runner state is temporary.
Use a dedicated trusted state branch or otherwise serialized state commits.
Keep candidate implementation on separate branches/PRs.

Persist milestones and concise decisions in Git:
- Approved requirements/contracts/tests.
- Phase transitions.
- Candidate/evidence references.
- Review verdicts and amendment history.

Use Actions artifacts for verbose logs, not as the only durable task memory.
If artifact retention expires, either retained evidence supports audit or the
candidate must be reverified before acceptance.

Use the Go GitHub client to:
- Read trusted state at an exact revision.
- Publish approved state updates with conflict detection.
- Create/update candidate branches and PRs.
- Retrieve bounded artifacts.
- Dispatch the next authorized phase.

Serialize writers per task and refuse blind overwrites.
Use short-lived, least-privilege tokens; cross-job writes belong to trusted
persistence jobs that never execute candidate content.

Never blindly restore an untrusted artifact over the trusted checkout.
Validate artifact paths, sizes, schemas, hashes, candidate revision, and policy.

## 16. Crash recovery and idempotency

Checkpoint after each durable phase, before ending the workflow.
Record pending external actions with deterministic idempotency keys.
On resume:
- Reconcile pending PR/commit/dispatch actions.
- Recover evidence only if revisions match.
- Do not repeat ambiguous consequential actions automatically.
- Reject stale reviews and results.
- Do not treat a model process restart as loss of task memory.

Do not persist model-internal inference state or unlimited transcripts.
Persist actionable summaries, structured progress, decisions, and evidence.

## 17. Public-repository security requirements

- Restrict agent dispatch and mutation to authorized maintainers.
- Treat issue text and PR content as untrusted input.
- Contributor PR workflows are read-only.
- Never execute candidate code under a privileged pull_request_target path.
- Keep checkout credentials out of candidate/test jobs.
- Separate inference, candidate execution, review, and persistence privileges.
- Protect trusted default-branch workflows and policy.
- Prevent the agent from modifying its own execution permissions.
- Validate image provenance and use digest-pinned images.
- Do not make attacker-provided artifact metadata authoritative.
- Avoid prompt/log/state exposure of credentials or private data.
- Record all mutation decisions and permission violations.

## 18. Evaluation plan

Benchmark both exact GGUF/runtime combinations before enabling autonomy.

Image acceptance:
- Server loads and becomes ready within deadline.
- Basic inference produces a valid response.
- Structured tool calls parse correctly.
- Tool-result continuation works.
- Nemotron thinking configuration behaves as intended.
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

### M0 — Specification and trust boundary
- [ ] Freeze requirements, threat model, and operator policy.
- [ ] Define schemas and state transitions.
- [ ] Select exact GGUF sources and verify licensing/provenance.
- [ ] Define isolated runner/container boundaries.
Acceptance: reviewed architecture, schemas, and explicit unresolved decisions.

### M1 — Reproducible inference images
- [ ] Implement runtime build workflow and Dockerfile.
- [ ] Implement Nemotron build workflow.
- [ ] Implement Qwen build workflow.
- [ ] Verify checksums, licenses, server startup, inference, and tool parsing.
- [ ] Publish public GHCR images and record immutable digests.
Acceptance: both exact images pass compatibility and resource benchmarks.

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
- [ ] Write path, symlink, patch, and allowlist tests first.
- [ ] Implement read_files and propose_patch.
- [ ] Implement queued verification requests.
- [ ] Implement attempt limits and evidence-based retries.
Acceptance: forbidden changes and arbitrary command requests are rejected.

### M5 — Isolated verification and review
- [ ] Write evidence/staleness and activation tests first.
- [ ] Implement trusted checks and expected-test execution validation.
- [ ] Implement fresh-context implementation review.
- [ ] Implement controller acceptance and final full-suite gate.
Acceptance: stale evidence, missing tests, and protected-file changes block.

### M6 — GitHub persistence and resume
- [ ] Write mocked GitHub API tests first.
- [ ] Implement state commits, candidate PRs, dispatch, and conflict handling.
- [ ] Implement artifact validation and evidence references.
- [ ] Implement pending-action reconciliation.
Acceptance: crashes resume without duplicate writes or stale acceptance.

### M7 — Public workflow hardening
- [ ] Separate read-only generation/testing from privileged persistence.
- [ ] Pin Actions and images; restrict authorized entry points.
- [ ] Validate no secret or write token reaches candidate execution.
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
