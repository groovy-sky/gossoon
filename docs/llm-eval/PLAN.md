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
    start/                 # files that already exist
    examples_test.go       # visible examples, used for retry feedback
    hidden_test.go         # scoring only, never shown to the model
    solution/              # reference answer, used to validate the task
cmd/gossoon/eval.go        # "gossoon eval" and "gossoon eval report"
.github/workflows/eval-validate.yml
.github/workflows/eval-images.yml
.github/workflows/eval.yml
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

## 8. Workflow: validate tasks (`eval-validate.yml`)

Each `start/` and `solution/` has its own `go.mod`.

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
      - name: Tests must fail on start and pass on solution
        run: |
          for task in eval/tasks/*/; do
            for kind in start solution; do
              dir=$(mktemp -d)
              cp -r "$task$kind/." "$task"*_test.go "$dir"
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

## 9. Workflow: publish model images (`eval-images.yml`)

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

## 10. Workflow: evaluate (`eval.yml`)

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

## 11. Reading results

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

## 12. Order of work

| Step | Work | Done when |
|---|---|---|
| 1 | Three tasks and `eval-validate.yml` | workflow passes |
| 2 | `eval-images.yml` | baseline and one other image published |
| 3 | `gossoon eval`, report and `eval.yml` | one task produces a table |
| 4 | Check assumptions below | each confirmed or config dropped |
| 5 | Remaining tasks, then the three stages | a decision with numbers |

A workflow with `workflow_dispatch` can be started only after its file is on
`main`.

Check in step 4, from the logs of short `eval.yml` runs:

- A later llama.cpp flag overrides the earlier one in `start-model.sh`.
- The pinned llama.cpp loads each model and its chat template.
- `enable_thinking` has an effect on each model that should support it.
