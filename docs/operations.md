# Operations

## One-time setup

1. Protect `main`, require reviewed workflow/policy/model changes, and create the
   `ghcr-publish` and `gossoon-persist` Environments restricted to `main`.
2. Install the GitHub App described in [security.md](security.md).
3. Add the App variables/secrets to `gossoon-persist`:
   - variable `GOSSOON_APP_ID`;
   - secret `GOSSOON_APP_PRIVATE_KEY`.
4. Add repository rulesets for `gossoon/state/**` and `agent/**` so only the App
   can push. Ensure the App cannot bypass `main`.
5. Create the `gossoon` marker and all phase labels:
   `gossoon:plan`, `gossoon:awaiting-approval`, `gossoon:approved`,
   `gossoon:do`, `gossoon:review`, `gossoon:done`, and `gossoon:blocked`.
6. Run `Build llama runtime` on protected `main`. Record the immutable image
   digest and make the GHCR package public.
7. Run `Build Nemotron image` and `Build Qwen image` with an optional
   `runtime_tag` (tag only, such as `caea914e`; blank uses `latest`). Each
   selects `ghcr.io/<repository-owner>/gossoon-runtime:<tag>`. The jobs fail
   unless startup,
   tokenization, constrained JSON, and tool-call acceptance pass. Make both
   packages public and record their digests.
8. Update reviewed deployment variables with GHCR image references:
   - `GOSSOON_RUNTIME_IMAGE`;
   - `GOSSOON_NEMOTRON_IMAGE`;
   - `GOSSOON_QWEN_IMAGE`;
   - `GOSSOON_CONTROLLER_IMAGE`;
   - `GOSSOON_VERIFIER_IMAGE`.
9. Run `Build controller`. Its output must match the protected `main` commit
   that publishes the image variables.

Image references may use a tag such as
`ghcr.io/groovy-sky/gossoon-nemotron:latest`, omit the tag
(`ghcr.io/groovy-sky/gossoon-controller`, which Docker treats as `:latest`),
or pin a SHA-256 digest. The same formats apply to all five image variables.
Nemotron and Qwen builds accept only a runtime tag.
The referenced package/tag must already exist and
be public. The controller and model build workflows publish both commit-pinned
tags and a mutable `latest` tag. The runtime build publishes its versioned tag
and `latest`; run it before using the model builds' default runtime tag.
Model commit tags use the lock's quantization with lowercase letters and
hyphens (for example, `Q4_K_M` becomes `q4-k-m-<commit-sha>`).
Planner and doer jobs wait up to ten minutes for a model container's health
endpoint. They stop immediately if the container exits and include its logs on
startup failure. Published model images start llama.cpp with the 16K context
required by the checked-in role profiles. Inference is non-streaming on CPU
runners, so each profile's `timeout_seconds` allows its full
`max_output_tokens` at roughly 6 tokens/s (planner 25 minutes, other roles 15
minutes), and infer job timeouts cover readiness plus all requests. Containers that write files later
read by runner steps (inference outputs and verifier evidence) run as the
runner's UID/GID so their private output files remain readable on the host.

Digest pins remain recommended for reproducibility. Tags are mutable and may
resolve to different contents across jobs or retries. With tagged or untagged
inputs, the stored `runtime_digest`, `model_digest`, and image provenance
values record the configured references, not resolved immutable digests.

The `runtime_digest` fields in the model locks remain
`deployment-generated` until the runtime and model compatibility builds exist.
Replace them in a reviewed lock update; never invent a digest.

## Start a job

Create an issue with the Gossoon task form. Enter one requirement per line and
add `gossoon:plan` after reviewing it. The Planner reads the issue event once,
creates an immutable task snapshot, and derives `task_id = issue-<number>` and
the job UUID from `<owner>/<repo>#<number>`. Editing the issue later does not
change the snapshot.

The planner freezes the contract/test sources after review and baseline
verification, then records `AWAITING_APPROVAL` without dispatching the doer.

## Approve

Read the issue status comment and state ref, then review `contract.json`,
`acceptance/`, reviews, and baseline evidence. A user with `maintain` or
`admin` repository permission adds `gossoon:approved`. Planner, Doer, and
Planner reviews now continue by swapping labels. No workflow accepts task or
job identity as an input. Do not manually push either per-job ref.

## Recovery

`Agent watchdog` runs every 20 minutes. It:

1. lists `gossoon/state/*`;
2. loads `state.json` at each ref head;
3. matches the exact issue/label run name to recent workflow runs;
4. leaves active handoffs alone;
5. CAS-updates and removes/re-adds stale handoff labels until the retry
   ceiling;
6. records `BLOCKED` when the ceiling is exhausted, the issue is closed, or
   state is ambiguous.

Manual recovery can remove and re-add the current phase label. Never delete or
recreate a state ref
blindly; inspect the immutable event history and evidence first.

## Model or runtime updates

1. Select an upstream reference and verify its license. Nemotron remains
   revision- and checksum-pinned. Qwen intentionally uses `main` without a
   GGUF or chat-template checksum so that each build fetches the latest model.
2. Update the lock and sampler profile in a reviewed PR.
3. Build the new runtime/model digest and run the image acceptance checks.
4. Benchmark both 8K/16K contexts and repeated fixed tasks.
5. Update deployment variables only after the image passes.
6. Keep old digests available until all jobs bound to them finish.
