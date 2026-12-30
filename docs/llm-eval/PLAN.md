# Plan: comparing LLMs on Go code with GitHub Actions

## 1. Goal

Answer one question with data: **which model and settings solve the most Go tasks
on a free GitHub runner (4 vCPU, 16 GB, no GPU, 6 h per job)?**

Single runs are not enough. The same model has produced correct code in one run
and broken code in the next.

Everything is built, run and reported by GitHub Actions. No local machine is
needed: workflows are started from the Actions tab.

## 2. Rules that protect the agent

- Evaluation images are never tagged `latest`, and `vars.GOSSOON_QWEN_IMAGE` is
  not changed.
- Image builds and evaluations run on `workflow_dispatch` only. No new workflow
  uses secrets beyond `GITHUB_TOKEN`.
- Generated code runs only in a container with no network, a read-only source
  mount, and memory and time limits.
- Pushing harness code to `main` rebuilds the controller and blocks issues that
  are in progress. Finish or close them first.

## 3. Layout

```text
eval/
  models.json              # per model: repository, revision, filename, sha256,
                           # size, chat_template_sha256
  configs/<id>.json        # image + server flags + request settings
  tasks/<id>/
    task.md                # what the model sees: signatures and a few examples
    start/                 # files that already exist: stubs with signatures
    hints/                 # start/ plus behavior comments on each function
    examples_test.go       # visible examples, used for retry feedback
    hidden_test.go         # scoring only, never shown to the model
    solution/              # reference answer, used to validate the task
cmd/gossoon/eval.go        # "gossoon eval" and "gossoon eval report"
.github/workflows/eval-validate.yml
.github/workflows/eval-images.yml
.github/workflows/eval.yml
.github/workflows/eval-speed.yml
```

## 4. Tasks

Start with 12 standard-library tasks:

| Level | Tasks |
|---|---|
| Easy | stack, Roman numerals, word count, semver compare |
| Medium | RPN evaluator, interval merge, LRU cache, bank account errors, matrix rotate |
| Multi-file | CLI with flags, log filter, rate limiter with injected clock |

`hidden_test.go` is a table test of behavior: normal cases, edge cases and
errors. It does not check test names or file counts.

A task is accepted only if its tests **pass** on `solution/` and **fail** on
`start/`. `eval-validate.yml` checks this without a model.

Retry feedback comes from compile errors, `go vet` and the visible examples
only. Feeding back hidden test failures would reveal the answers.

## 5. What the evaluation job runs

`go run ./cmd/gossoon eval`, the same way `agent.yml` runs the agent. For each
task and sample it does this:

1. Copy `start/` to a temporary workspace.
2. Ask the model and save the reply with the existing `saveFiles` code, so the
   score reflects the model as the agent would use it.
3. Run `go test -json` and `go vet` in the verifier image.
4. Retry with feedback up to `max_attempts`.
5. Run the hidden tests once on the final code.

One JSON line per sample: config, task, sample, seed, attempts, compiled, vet
clean, hidden cases passed and total, output tokens, seconds, finish reason,
controller repairs, image digest, CPU model. Keep every prompt and reply as an
artifact. Each line is written as soon as its sample ends, so a stopped job keeps
its finished results.

Code change needed: send `seed` in the inference request (not sent today).

## 6. Models

All are GGUF files small enough for the runner.

| ID | Repository / quantization | File size | Why |
|---|---|---:|---|
| q35-9b-q4 | unsloth/Qwen3.5-9B-GGUF Q4_K_M | 5.7 GB | baseline (current) |
| q35-9b-q6 | same, Q6_K | 7.5 GB | does less compression help? |
| q35-4b-q8 | unsloth/Qwen3.5-4B-GGUF Q8_0 | 4.5 GB | faster, so more attempts |
| q25c-7b-q4 | Qwen/Qwen2.5-Coder-7B-Instruct-GGUF Q4_K_M | 4.7 GB | code-specific, no thinking mode |
| q3-14b-q4 | unsloth/Qwen3-14B-GGUF Q4_K_M | 9.0 GB | larger, slow reference |
| g4-12b-q4 | unsloth/gemma-4-12b-it-GGUF Q4_K_M | 7.1 GB | optional non-Qwen check |
| q35-9b-mtp | unsloth/Qwen3.5-9B-MTP-GGUF Q4_K_M | 5.9 GB | MTP drafting heads built in |

Not included: Qwen3.6 27B and 35B (16.8 GB or more) and Qwen4 (not supported by
the pinned llama.cpp).

## 7. Settings

Change one setting at a time from the baseline.

| Setting | Baseline | Also try | Where |
|---|---|---|---|
| Thinking | on retries | off, always | request |
| Thinking budget | 2048 | 1024, 4096 | server flag |
| Temperature | 0.3 | 0.0, 0.7 | request |
| Repeat penalty | 1.1 | 1.0 | request |
| Max attempts | 3 | 5 | harness |

Example config:

```json
{
  "id": "q35-9b-q4-budget4096",
  "model": "q35-9b-q4",
  "server_args": ["--reasoning-budget", "4096"],
  "profile": {
    "temperature": 0.3, "top_p": 0.9, "top_k": 20, "repeat_penalty": 1.1,
    "max_output_tokens": 2048, "context_tokens": 16384,
    "enable_thinking": false, "retry_thinking": true, "timeout_seconds": 1500
  },
  "max_attempts": 3
}
```

## 8. Experiments

### 8.1 With and without MTP

Add to `eval/models.json` and build it with `eval-images.yml`:

```json
"q35-9b-mtp": {
  "repository": "unsloth/Qwen3.5-9B-MTP-GGUF",
  "revision": "9716a636ee4bddc3fed678220b7a33dd2a4160ae",
  "filename": "Qwen3.5-9B-Q4_K_M.gguf",
  "sha256": "e8dd94817e95d6c0939102049d068418269978377b13616c4726235e232841fe",
  "size": 5868826976,
  "chat_template_sha256": "8452ca85cb1e0ff04304c02f417a53305d5ba17f6eb9d5693343ad8355f985a8"
}
```

Compare setups with the **same model file**, because it differs from the baseline
file. Runners have different CPUs, so all setups run one after another in one
job. Each task is measured twice: writing new code and rewriting a file.

```yaml
name: Benchmark speculative decoding
on:
  workflow_dispatch:
    inputs:
      model:
        default: "q35-9b-mtp"
      tasks:
        default: "roman semver wordcount"
permissions:
  contents: read
  packages: read
jobs:
  bench:
    runs-on: ubuntu-24.04
    timeout-minutes: 180
    env:
      MODEL: ${{ inputs.model }}
      TASKS: ${{ inputs.tasks }}
    steps:
      - uses: actions/checkout@3d3c42e5aac5ba805825da76410c181273ba90b1
      - uses: docker/login-action@8aa5831fb8d48d8f76594c7ddde61ae58019f550
        with:
          registry: ghcr.io
          username: ${{ github.actor }}
          password: ${{ secrets.GITHUB_TOKEN }}
      - name: Same prompts, four server setups
        run: |
          [[ "$MODEL" =~ ^[a-z0-9-]+$ && "$TASKS" =~ ^[a-z0-9\ ]+$ ]]
          short=$(jq -er --arg m "$MODEL" '.[$m].revision[:12]' eval/models.json)
          image="ghcr.io/$GITHUB_REPOSITORY_OWNER/gossoon-eval-model:$MODEL-$short"
          mkdir -p results
          {
            echo "CPU: $(lscpu | sed -n 's/^Model name: *//p')"
            echo
            echo "| Setup | Task | Kind | Tokens | Tokens/s | Drafted | Accepted |"
            echo "|---|---|---|---:|---:|---:|---:|"
          } >> "$GITHUB_STEP_SUMMARY"
          for setup in none draft-mtp ngram-mod draft-mtp,ngram-mod; do
            docker run -d --name model --network=host "$image" \
              --spec-type "$setup" --spec-draft-n-max 6
            bash scripts/wait-for-model.sh model
            for task in $TASKS; do
              for kind in new rewrite; do
                prompt=$(cat "eval/tasks/$task/task.md")
                if [ "$kind" = rewrite ]; then
                  prompt+=$'\n\nAdd a doc comment to every function and send the whole file:\n'
                  prompt+=$(cat "eval/tasks/$task/solution/"*.go)
                fi
                jq -n --arg p "$prompt" '{messages: [{role: "user", content: $p}],
                    temperature: 0.3, seed: 1, max_tokens: 1024,
                    chat_template_kwargs: {enable_thinking: false}}' |
                  curl -fsS http://127.0.0.1:8080/v1/chat/completions \
                    -H 'Content-Type: application/json' --data-binary @- > reply.json
                jq -r --arg s "$setup" --arg t "$task" --arg k "$kind" '.timings
                  | "| \($s) | \($t) | \($k) | \(.predicted_n) | \(.predicted_per_second * 100 | round / 100) | \(.draft_n // 0) | \(.draft_n_accepted // 0) |"' \
                  reply.json >> "$GITHUB_STEP_SUMMARY"
                cp reply.json "results/$setup-$task-$kind.json"
              done
            done
            docker logs model > "results/server-$setup.log" 2>&1
            docker rm -f model
          done
      - uses: actions/upload-artifact@ea165f8d65b6e75b540449e92b4886f43607fa02
        if: always()
        with:
          name: speed-${{ inputs.model }}
          path: results/
```

Keep a setup only if it is at least 20% faster on **new code**, which is most of
what the agent writes. Then run `eval.yml` with it once to confirm that pass@N has
not dropped. If the server fails to start with `draft-mtp`, the pinned llama.cpp
cannot use this file.

### 8.2 Which pipeline steps help

The current eval already skips planning, gives the model stubs and asks for no
tests. These variants change one thing at a time to show what each is worth.

| Variant | Planning | Workspace at start | Model writes |
|---|---|---|---|
| `bare` | none | `go.mod` only | code |
| `planned` | model writes stubs first | `go.mod` only | stubs, then code |
| `stubs` (current baseline) | none | `start/` | code |
| `hints` | none | `hints/` | code |
| `tests` | none | `start/` | code and its own tests |

| Compare | Answers |
|---|---|
| `stubs` with `bare` | does a code skeleton help? |
| `planned` with `bare` | is planning worth its time for simple tasks? |
| `hints` with `stubs` | do per-function descriptions and import lists help? |
| `tests` with `stubs` | what does requiring unit tests cost? |

`hints/` is a copy of `start/` with a comment on each type and function:

```go
// Parse reads MAJOR.MINOR.PATCH[-PRERELEASE][+BUILD].
// Errors: empty parts, leading zeros, characters outside [0-9A-Za-z-].
// Uses: errors, strconv, strings.
func Parse(s string) (Version, error) {
	return Version{}, errors.New("not implemented")
}
```

- Imports are listed in comments, because unused imports do not compile.
- Hints only restate `task.md`. Adding cases would leak the hidden tests.

Harness changes:

1. Add `"pipeline": {"workspace": "start", "plan": false, "unit_tests": false}`
   to the configs. These defaults match today's behavior.
2. `workspace` is `empty`, `start` or `hints`.
3. `plan` adds one request before the first attempt: write only signatures,
   comments and zero-value bodies. This approximates the agent's planner; it is
   not the planner itself. Count its time and tokens.
4. `unit_tests` asks for tests, which then also drive retries, as in the agent.
   Afterwards run those tests against `solution/` and record failures as
   **wrong tests**.

Run `q35-9b-q4` with `roman`, `semver`, `wordcount`, `rpn`, `intervals` and
`lru`, 3 samples, one task per shard. `stack` is left out because it always
passes. With 18 samples per variant, trust only differences of about 30 points;
repeat closer pairs with 5 samples.

If `stubs` or `hints` win, give the agent the same path for issues labelled
`simple`: Go code builds the stubs from an `## API` block and copies the issue's
behavior rules into comments, with no planner and no required tests.

## 9. Workflow: validate tasks (`eval-validate.yml`)

Each `start/`, `hints/` and `solution/` has its own `go.mod`.

```yaml
name: Validate eval tasks
on:
  workflow_dispatch:
  pull_request:
    paths: ["eval/**"]
permissions:
  contents: read
jobs:
  validate:
    runs-on: ubuntu-24.04
    steps:
      - uses: actions/checkout@3d3c42e5aac5ba805825da76410c181273ba90b1
      - uses: actions/setup-go@4dc6199c7b1a012772edbd06daecab0f50c9053c
        with:
          go-version-file: go.mod
      - name: Tests must fail on start and hints, and pass on solution
        run: |
          for task in eval/tasks/*/; do
            for kind in start hints solution; do
              [ -d "$task$kind" ] || continue
              dir=$(mktemp -d)
              cp -r "$task$kind/." "$task"*_test.go "$dir"
              (cd "$dir" && go test -run '^$' ./...)  # must compile
              if (cd "$dir" && go test ./...); then got=pass; else got=fail; fi
              want=fail
              if [ "$kind" = solution ]; then want=pass; fi
              if [ "$got" != "$want" ]; then
                echo "::error::$task $kind: tests $got, expected $want"
                exit 1
              fi
            done
          done
```

## 10. Workflow: publish model images (`eval-images.yml`)

One image per model file, built from the existing `containers/model.Dockerfile`.
Settings are passed at `docker run`, so they need no rebuild. Revisions are
pinned because the production lock follows `latest`, which would make results
impossible to compare.

```yaml
name: Build eval images
on:
  workflow_dispatch:
    inputs:
      models:
        description: "JSON list of model IDs from eval/models.json"
        default: '["q35-9b-q4"]'
permissions:
  contents: read
  packages: write
env:
  # Pin one runtime digest for the whole study.
  RUNTIME_IMAGE: ghcr.io/groovy-sky/gossoon-runtime@sha256:<digest>
jobs:
  build:
    runs-on: ubuntu-24.04
    timeout-minutes: 180
    strategy:
      fail-fast: false
      matrix:
        model: ${{ fromJSON(inputs.models) }}
    steps:
      - uses: actions/checkout@3d3c42e5aac5ba805825da76410c181273ba90b1
      - name: Free disk and read the pinned model
        id: pin
        env:
          ID: ${{ matrix.model }}
        run: |
          [[ "$ID" =~ ^[a-z0-9-]+$ ]]
          sudo rm -rf /usr/share/dotnet /opt/ghc /usr/local/lib/android
          jq -r --arg id "$ID" '.[$id] // error("unknown model")
            | to_entries[] | "\(.key)=\(.value)"' eval/models.json >> "$GITHUB_OUTPUT"
          jq -r --arg id "$ID" '"short=" + .[$id].revision[:12]' eval/models.json >> "$GITHUB_OUTPUT"
      - uses: docker/setup-buildx-action@e468171a9de216ec08956ac3ada2f0791b6bd435
      - uses: docker/login-action@8aa5831fb8d48d8f76594c7ddde61ae58019f550
        with:
          registry: ghcr.io
          username: ${{ github.actor }}
          password: ${{ secrets.GITHUB_TOKEN }}
      - uses: docker/build-push-action@c3c9e263c25d99ce0380d002d59b67737d91b0dc
        id: build
        with:
          context: .
          file: containers/model.Dockerfile
          push: true
          tags: ghcr.io/${{ github.repository_owner }}/gossoon-eval-model:${{ matrix.model }}-${{ steps.pin.outputs.short }}
          build-args: |
            RUNTIME_IMAGE=${{ env.RUNTIME_IMAGE }}
            MODEL_REPOSITORY=${{ steps.pin.outputs.repository }}
            MODEL_REVISION=${{ steps.pin.outputs.revision }}
            MODEL_FILENAME=${{ steps.pin.outputs.filename }}
            MODEL_SHA256=${{ steps.pin.outputs.sha256 }}
            MODEL_SIZE=${{ steps.pin.outputs.size }}
            CHAT_TEMPLATE_SHA256=${{ steps.pin.outputs.chat_template_sha256 }}
            MODEL_NAME=${{ matrix.model }}
            MODEL_LOCK=eval/models.json
      - name: Acceptance
        env:
          IMAGE: ghcr.io/${{ github.repository_owner }}/gossoon-eval-model@${{ steps.build.outputs.digest }}
        run: |
          docker run -d --name model --network=host "$IMAGE"
          bash scripts/wait-for-model.sh model
          curl -fsS http://127.0.0.1:8080/v1/chat/completions \
            -H 'Content-Type: application/json' \
            -d '{"messages":[{"role":"user","content":"Reply OK"}],"max_tokens":16}' |
            jq -e '.choices[0].message' >/dev/null
```

## 11. Workflow: evaluate (`eval.yml`)

```yaml
name: Evaluate models
on:
  workflow_dispatch:
    inputs:
      configs:
        description: "JSON list of config IDs"
        default: '["q35-9b-q4-base"]'
      shards:
        description: "JSON list of comma-separated task groups"
        default: '["stack,roman,wordcount,semver"]'
      samples:
        default: "3"
permissions:
  contents: read
  packages: read
jobs:
  eval:
    runs-on: ubuntu-24.04
    timeout-minutes: 360
    strategy:
      fail-fast: false
      matrix:
        config: ${{ fromJSON(inputs.configs) }}
        shard: ${{ fromJSON(inputs.shards) }}
    env:
      CONFIG: ${{ matrix.config }}
      TASKS: ${{ matrix.shard }}
      SAMPLES: ${{ inputs.samples }}
    steps:
      - uses: actions/checkout@3d3c42e5aac5ba805825da76410c181273ba90b1
      - uses: actions/setup-go@4dc6199c7b1a012772edbd06daecab0f50c9053c
        with:
          go-version-file: go.mod
          cache: true
      - uses: docker/login-action@8aa5831fb8d48d8f76594c7ddde61ae58019f550
        with:
          registry: ghcr.io
          username: ${{ github.actor }}
          password: ${{ secrets.GITHUB_TOKEN }}
      - name: Start the model
        run: |
          [[ "$CONFIG" =~ ^[a-z0-9-]+$ ]]
          sudo rm -rf /usr/share/dotnet /opt/ghc /usr/local/lib/android
          file="eval/configs/$CONFIG.json"
          model=$(jq -er .model "$file")
          short=$(jq -er --arg m "$model" '.[$m].revision[:12]' eval/models.json)
          mapfile -t args < <(jq -r '.server_args[]' "$file")
          docker run -d --name model --network=host \
            "ghcr.io/$GITHUB_REPOSITORY_OWNER/gossoon-eval-model:$model-$short" "${args[@]}"
          bash scripts/wait-for-model.sh model
      - name: Evaluate
        timeout-minutes: 330
        run: |
          go run ./cmd/gossoon eval --config "eval/configs/$CONFIG.json" \
            --tasks "$TASKS" --samples "$SAMPLES" \
            --verifier-image "ghcr.io/$GITHUB_REPOSITORY_OWNER/gossoon-verifier:latest" \
            --out results/results.jsonl
      - uses: actions/upload-artifact@ea165f8d65b6e75b540449e92b4886f43607fa02
        if: always()
        with:
          name: eval-${{ matrix.config }}-${{ strategy.job-index }}
          path: results/
  report:
    needs: eval
    if: always()
    runs-on: ubuntu-24.04
    steps:
      - uses: actions/checkout@3d3c42e5aac5ba805825da76410c181273ba90b1
      - uses: actions/setup-go@4dc6199c7b1a012772edbd06daecab0f50c9053c
        with:
          go-version-file: go.mod
          cache: true
      - uses: actions/download-artifact@634f93cb2916e3fdff6788551b99b062d0335ce0
        with:
          pattern: eval-*
          path: results
      - run: go run ./cmd/gossoon eval report results >> "$GITHUB_STEP_SUMMARY"
```

The step timeout is shorter than the job timeout, so results are still uploaded.
Estimate, from about 5 tokens/s measured with the 9B Q4 model: 3 to 11 minutes
per reply. A 12-sample job should take 2 to 4 hours. Slower models need smaller
shards.

## 12. Reading results

| Metric | Meaning |
|---|---|
| pass@1 | all hidden cases pass on the first attempt |
| pass@N | all pass within the attempt limit (main score) |
| compile rate | final code builds |
| case rate | hidden cases passed, gives partial credit |
| minutes per solved task | total time divided by tasks solved |

With 36 samples, a 50% pass rate is uncertain by about 16 points either way.
Treat smaller differences as noise.

1. **Screen:** every config, 6 tasks, 1 sample. Drop only clear failures.
2. **Compare:** best 3 configs, 12 tasks, 3 samples.
3. **Confirm:** winner against baseline, 5 samples.

Switch production only if the winner is at least 15 points better on pass@N and
a full step still fits the job limit. Change `models/qwen.lock.json` or
`profiles/executor.json` in a separate commit.

## 13. Order of work

| Step | Work | Done when |
|---|---|---|
| 1 | Three tasks and `eval-validate.yml` | workflow passes |
| 2 | `eval-images.yml` | baseline and one other image published |
| 3 | `gossoon eval`, report and `eval.yml` | one task produces a table |
| 4 | Check assumptions below | each confirmed or config dropped |
| 5 | Remaining tasks, then the three stages | a decision with numbers |
| 6 | MTP image and `eval-speed.yml` (8.1) | tokens/s table for four setups |
| 7 | `pipeline` setting, `hints/` for six tasks (8.2) | five variants compared |
| 8 | `simple` issue path in the agent | only if step 7 shows a gain |

Steps 6 and 7 are independent. Step 6 is much smaller, so do it first.

A workflow with `workflow_dispatch` can be started only after its file is on
`main`.

Check in step 4, from the logs of short `eval.yml` runs:

- A later llama.cpp flag overrides the earlier one in `start-model.sh`.
- The pinned llama.cpp loads each model and its chat template.
- `enable_thinking` has an effect on each model that should support it.
