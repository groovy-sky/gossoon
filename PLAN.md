# Gossoon plan

## Implemented architecture

1. One Qwen model serves both planner and executor profiles. Qwen and Nemotron
   image builds both track the repositories' latest (`main`) source revision.
2. The planner first returns a schema-constrained draft containing only step
   summaries, editable paths, and requirement IDs.
3. The controller assigns every step/test ID and trusted check ID.
4. One fresh planner session writes exactly one acceptance-test file for each
   step (including Go `os.ReadFile` assertions for documentation/non-code
   steps). Rejected Go tests are fed back with line numbers on retry so the
   planner can repair syntax or validation errors directly. The controller
   reads the file from disk and assembles `contract.json`.
5. One `agent.yml` workflow handles `gossoon:plan` and `gossoon:approved`.
6. The work command uses a fresh implementation session per step, with a
   networkless verifier feedback loop inside the same job.
7. A single final proposal is rechecked in `verify-candidate.yml`.
8. Persistence compares state and candidate refs, commits once, opens a pull
   request, and swaps the final issue label.
9. The text parser, source-escape repair, reviewer model, per-step handoff
   labels, and watchdog workflow are removed.

## State

- `SPECIFYING`: planning is in progress locally in the workflow.
- `AWAITING_APPROVAL`: the immutable contract and baseline evidence are frozen.
- `IMPLEMENTING`: the approved task is being implemented in one run.
- `VERIFYING`: the final proposal is being accepted.
- `COMPLETE`: candidate branch, state, and pull request are persisted.
- `BLOCKED`: explicit terminal failure.

State schema 3 has no pending dispatch target. A failed before-persistence run
does not create a handoff; operators retry by removing and re-adding the same
human label.

## Remaining operator tasks

- Configure the `ghcr-publish` and `gossoon-persist` environments.
- Set `GOSSOON_QWEN_IMAGE`, `GOSSOON_RUNTIME_IMAGE`,
  `GOSSOON_CONTROLLER_IMAGE`, and `GOSSOON_VERIFIER_IMAGE`.
- Create the labels `gossoon`, `gossoon:plan`, `gossoon:approved`,
  `gossoon:awaiting-approval`, `gossoon:done`, and `gossoon:blocked`.
- Keep `main`, `gossoon/state/**`, and `agent/**` protected by the documented
  rulesets.
- Exercise a live issue from plan through pull request.

## Next improvements

- Evaluate stronger coding models without changing the control-plane protocol.
- Add resumable work checkpoints if the bounded 360-minute run proves too short
  for real tasks.
- Add language-specific test runners behind the same trusted check registry.
