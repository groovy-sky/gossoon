# PLAN.md — Issue-driven Planner -> Doer -> Planner chain

## 1. Goal

Replace the `workflow_dispatch` handoff between `agent-planner.yml` and
`agent-doer.yml` with an issue-driven chain:

- one issue is one job;
- a label wakes the next workflow up;
- the state branch stays the only authority.

Status: implementation complete. Live GitHub App/ruleset/label cutover and the
real end-to-end run remain operator actions.

Unchanged: the Go controller owns every transition; the phases and limits in
`internal/state` and `policy/limits.json`; the two refs per job
(`gossoon/state/<job-guid>`, `agent/<task-id>/<job-guid>`); the
infer / verify / persist privilege split; `verify-candidate.yml`; images,
model locks, prompts, profiles, and the contract, review, and evidence schemas.

## 2. Rules

1. **One issue, one job.** `task_id` is `issue-<number>`. `job_guid` is
   `state.TaskGUID("<owner>/<repo>#<number>")`. Both branches are therefore
   computable from the issue number, and workflows pass no identity inputs.
   To change requirements after planning, open a new issue.
2. **Labels are signals, state is truth.** A label only starts a workflow. The
   workflow loads `state.json` and continues only when the phase is the one
   that label expects. Otherwise it exits green and changes nothing.
3. **Signal last.** The persist job commits state first. Adding the next label
   is its final API call.
4. **Issue text is untrusted and read once.** The Planner snapshots it into the
   state branch at plan time. Later edits to the issue are ignored.
5. **Workflows run from `main`.** `issues` events only run workflow files from
   the default branch, so candidate and state branches cannot supply them.

## 3. Labels

| Label | Added by | Starts | `state.json` must be |
| --- | --- | --- | --- |
| `gossoon:plan` | maintainer | Planner `start` | absent (no state branch) |
| `gossoon:awaiting-approval` | App | nothing | `AWAITING_APPROVAL` |
| `gossoon:approved` | maintainer | Planner `approve` | `AWAITING_APPROVAL` |
| `gossoon:do` | App | Doer | `DISPATCH_DOER` |
| `gossoon:review` | App | Planner `evaluate` | `DISPATCH_PLANNER` |
| `gossoon:done` | App | nothing | `COMPLETE` |
| `gossoon:blocked` | App | nothing | `BLOCKED` |

An issue carries one phase label at a time. To move on, the controller removes
the other `gossoon:*` labels and then adds the new one. Adding a label that is
already present fires no event, so a retry of the same phase (Doer attempt 2)
also removes and re-adds it.

The issue form adds the marker label `gossoon`, which starts nothing. Open
issues with that label are the task list.

## 4. Flow

```text
maintainer adds gossoon:plan
  Planner start: snapshot issue -> contract -> contract review -> baseline checks
    state AWAITING_APPROVAL            label gossoon:awaiting-approval

maintainer reads the contract comment and adds gossoon:approved
  Planner approve
    state DISPATCH_DOER                label gossoon:do

  Doer: one step -> isolated checks -> commit candidate and evidence
    checks failed, attempts left       state DISPATCH_DOER      label gossoon:do
    otherwise                          state DISPATCH_PLANNER   label gossoon:review

  Planner evaluate: review the diff and re-run the checks
    step accepted, more steps          state DISPATCH_DOER      label gossoon:do
    needs changes, attempts left       state DISPATCH_DOER      label gossoon:do
    contract issue                     state AWAITING_APPROVAL  label gossoon:awaiting-approval
    last step accepted                 state COMPLETE           label gossoon:done
    blocked or out of attempts         state BLOCKED            label gossoon:blocked
```

On `COMPLETE` the controller opens a pull request from
`agent/issue-<number>/<job-guid>` to `main` with `Closes #<number>`. A human
reviews and merges it.

## 5. Workflow shape

Both workflows use `on: issues: types: [labeled]` and four jobs:

```text
resolve -> infer -> verify -> persist-and-signal
```

`resolve` is new and read-only. It:

- runs only for this workflow's labels on an open issue; any other label event
  ends as a skipped run;
- for `gossoon:plan` and `gossoon:approved`, checks through the
  collaborator-permission API that the sender holds a role listed in
  `policy/approvals.json` (GitHub `maintain` or `admin`);
- derives `task_id` and `job_guid`, reads the state branch head, and compares
  the phase with the label;
- outputs `action`, `task_id`, `job_guid`, and `state_sha`, or `proceed=false`
  so the remaining jobs are skipped and the run stays green.

`gossoon:do` and `gossoon:review` need no sender check. They authorize nothing
that `state.json` has not already decided.

`infer` and `verify` are unchanged apart from taking their values from
`resolve` instead of dispatch inputs.

`persist-and-signal` replaces `persist-and-dispatch`. It keeps the
compare-and-swap commit on `state_sha`, then updates the status comment and
swaps the phase label with the App token.

Concurrency: the group is `gossoon-issue-<number>` only when the label is one
of the workflow's own trigger labels. Every other label event gets a per-run
group. GitHub keeps a single pending run per group, so an unrelated label must
not be able to replace a waiting handoff.

## 6. Issue as task

- `.github/ISSUE_TEMPLATE/gossoon-task.yml` is an issue form with one
  `Requirements` field, one requirement per line.
- A new controller command, `task-from-issue`, reads `$GITHUB_EVENT_PATH` and
  writes a `task.json` that satisfies the existing `schemas/task.schema.json`:
  `task_id` `issue-<number>`, the requirement lines, `source_revision` set to
  the `main` commit of the run, and no attachments.
- It rejects an empty list and enforces count and size caps from policy.
- Workflows never interpolate `${{ github.event.issue.* }}` text into `run:`
  scripts. Only the controller reads the event file.
- `requirements.json` and `task-source.json` on the state branch come from this
  snapshot, and its SHA-256 is recorded in provenance.

The App keeps one status comment per issue and edits it in place: phase, step,
attempt, state branch and SHA, candidate branch, run link, and next action. At
`AWAITING_APPROVAL` it also lists the contract steps and acceptance-test paths.
Model-written text is length-capped and placed in code blocks.

## 7. State changes

- `state.json` gains `issue_number`.
- `pending_dispatch.target` holds a label (`gossoon:do`, `gossoon:review`)
  instead of a workflow file name.
- `schema_version` becomes 2. There is no migration: finish or abandon v1 jobs
  before the cutover.

## 8. Recovery

- **Duplicate or late label:** the phase does not match, so the run is a no-op.
- **Lost signal** (crash between the state commit and the label, or a cancelled
  pending run): `agent-watchdog.yml` finds a pending handoff older than 20
  minutes with no active run for that issue, bumps the attempt counter with
  compare-and-swap, and re-applies the label. After the retry ceiling it
  records `BLOCKED`. A maintainer can also remove and re-add the label by hand.
- **Planning failed before a state branch existed:** remove and re-add
  `gossoon:plan`.
- **Issue closed before completion:** `resolve` refuses to continue and the
  watchdog records `BLOCKED`. Open a new issue to start again.

Run names carry the issue number and label, for example
`Doer #12 (gossoon:do)`, so the watchdog can match active runs. The match is on
the exact issue number, not a substring.

## 9. Security changes

- GitHub App permissions: add Issues read/write; reduce Actions to read-only,
  because nothing is dispatched any more. Contents and Pull requests stay
  read/write. Still no Workflows permission and no bypass of `main`.
- Delete the `gossoon-workflow-sync` App, its Environment, and the
  `automation/task-menu/**` ruleset.
- Trigger labels never appear in an issue template. A template label is applied
  when the issue is opened, without a maintainer decision, so only the
  non-trigger `gossoon` marker is allowed there.
- No `pull_request_target` and no comment commands. Labels are the only
  human input, and applying one requires repository triage rights or higher.
- The App token is still minted only in the `gossoon-persist` Environment
  restricted to `main`, and never reaches `resolve`, `infer`, or `verify`.

## 10. Removed

- `workflow_dispatch` inputs on both agent workflows.
- `Client.Dispatch` and the `dispatch` command.
- `sync-task-menu.yml`, `internal/taskmenu`, the `sync-task-menu` command, its
  step in `validate-agent.yml`, its entry in `RequireControllerPaths`, and the
  dropdown markers in `agent-planner.yml`.

`workspace/**/task.json` stay as fixtures for local `gossoon start` and tests.
Their validation moves into `gossoon validate`.

## 11. Milestones

Each milestone is test-first and ends with `go run ./cmd/gossoon validate
--root .`, `go vet ./...`, and `go test -race ./...` passing.

### M1 — Controller
- [x] `task-from-issue` with parser, caps, and tests.
- [x] Issue-derived `job_guid` and `task_id`.
- [x] GitHub client: swap phase label, upsert status comment, read sender role,
      open the completion pull request.
- [x] State schema v2 (`issue_number`, label targets).
- [x] Persist functions signal by label instead of dispatching.
- [x] Watchdog re-signals and blocks closed or exhausted jobs.

### M2 — Workflows
- [x] `issues: labeled` triggers, the `resolve` job, and label-aware
      concurrency in both agent workflows.
- [x] `persist-and-signal` with signal-last ordering.
- [x] Issue form.
- [x] `tests/workflows_test.go`: privilege boundaries, no issue text in `run:`
      scripts, sender check on `plan` and `approved`, no dispatch inputs.
- [x] Remove the task menu (section 10).

### M3 — Operator setup and documentation
- [ ] Apply section 12 in the live GitHub repository.
- [x] Update `README.md`, `docs/architecture.md`, `docs/operations.md`, and
      `docs/security.md`.

### M4 — End to end
- [ ] Run the fixture greeter task from a live issue through to a pull request.
- [x] Exercise with controller/mock-API tests: failed checks with retry,
      `needs_changes`, a duplicate or stale label, a lost signal, an
      unauthorized `gossoon:approved`, and a closed issue.

## 12. Operator setup

1. GitHub App: Issues read/write, Contents read/write, Pull requests
   read/write, Actions read-only. No Workflows permission.
2. Create the labels from section 3 and the `gossoon` marker.
3. Keep the `ghcr-publish` and `gossoon-persist` Environments. If
   `gossoon-persist` has required reviewers, every persist job waits for one;
   with label approvals they are optional.
4. Keep the rulesets that restrict `gossoon/state/**` and `agent/**` to the
   App.
5. Remove the workflow-sync App, Environment, and ruleset.
6. Image variables are unchanged: `GOSSOON_RUNTIME_IMAGE`,
   `GOSSOON_NEMOTRON_IMAGE`, `GOSSOON_QWEN_IMAGE`, `GOSSOON_CONTROLLER_IMAGE`,
   and `GOSSOON_VERIFIER_IMAGE`.

## 13. Trade-offs accepted

- Every label event on any issue starts both workflows; the one that does not
  match ends as a skipped run.
- Re-planning needs a new issue.
- Issues are the only entry point. There is no manual dispatch fallback.

## 14. Definition of done

- Adding `gossoon:plan` to a form issue freezes a contract and stops at
  `AWAITING_APPROVAL`.
- `gossoon:approved` from an authorized maintainer runs Planner -> Doer ->
  Planner with no further input until `COMPLETE` or `BLOCKED`.
- No workflow accepts job identity as an input.
- Editing the issue after planning changes nothing.
- A repeated or out-of-order label never changes state.
- A lost signal is recovered by the watchdog or by re-adding the label.
- A completed job opens a pull request that closes the issue.
- The App holds neither Actions write nor Workflows permission.
