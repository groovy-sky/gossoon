# Implementation Plan: Go Code File Comparison MVP

## 1. Objective

Build a dependency-free Go CLI that compares two UTF-8 code files and reports exact byte equality, Levenshtein edit distance, and normalized textual similarity.

**Non-goal:** proving correctness, semantic equivalence, or plagiarism. A high similarity score is not a probability of equivalent behavior.

## 2. MVP Scope

- Accept two file paths.
- Preserve formatting, comments, punctuation, and capitalization.
- Reject invalid UTF-8.
- Report exact byte equality separately from textual similarity.
- Compute rune-based Levenshtein distance.
- Emit stable, indented JSON.
- Support a configurable similarity threshold.
- Bound file size and computational work.
- Never execute the input code or modify either file.

Out of scope: AST comparison, comment removal, automatic whitespace normalization, directory comparison, line diffs, semantic analysis, and RapidFuzz API/score compatibility.

## 3. CLI Contract

```bash
codecompare [flags] file_a file_b
codecompare -threshold 95 original.go modified.go
```

Flags must precede file paths when using the standard Go flag parser.

| Flag | Default | Purpose |
|---|---:|---|
| `-threshold` | `90` | Similarity threshold, inclusive, from 0 to 100 |
| `-max-cells` | `25000000` | Maximum rune-pair comparisons |
| `-max-bytes` | `2097152` | Maximum bytes per input file |

The defaults are starting safety limits, not performance guarantees. Benchmark before changing them.

### Output

```json
{
  "file_a": "original.go",
  "file_b": "modified.go",
  "exact_match": false,
  "edit_distance": 1,
  "similarity": 99.5,
  "threshold": 95,
  "meets_threshold": true
}
```

This example is illustrative; the actual score depends on input lengths.

- Keep JSON keys stable.
- Emit one JSON object to stdout on success.
- Emit errors to stderr with no partial result.
- Preserve full numeric precision in JSON.
- `meets_threshold` means textual similarity only.

### Exit codes

- `0`: comparison completed, even if below threshold.
- `1`: file, encoding, resource-limit, or computation error.
- `2`: invalid arguments or flag values.
- Help exits successfully.

A below-threshold result is not a verification failure. A future CI-specific flag may add separate exit behavior.

## 4. Project Layout

```text
codecompare/
├── go.mod
├── main.go
├── internal/
│   ├── cli/
│   │   ├── cli.go
│   │   └── cli_test.go
│   └── compare/
│       ├── compare.go
│       ├── compare_test.go
│       ├── input.go
│       └── input_test.go
├── testdata/
├── README.md
└── PLAN.md
```

Use only the standard library. Keep CLI parsing separate from comparison logic so tests do not need to call `os.Exit`.

## 5. Comparison Design

### Input handling

1. Parse and validate flags and exactly two paths.
2. Require regular files; exclude directories and special devices.
3. Read each input using a bounded read of at most `max-bytes + 1`.
4. Reject oversized input even if file metadata underreported its size.
5. Validate UTF-8 before conversion to runes.
6. Preserve all bytes; do not normalize line endings or Unicode.

A file can change while being read. The MVP compares the bytes actually read; it does not guarantee an atomic snapshot across both files.

### Exact equality

Compare the original byte slices. If identical, return distance `0` and similarity `100` without running dynamic programming.

File size and UTF-8 checks still apply to identical files.

### Edit distance

Implement Levenshtein distance over Unicode code points:

- Insertion cost: `1`.
- Deletion cost: `1`.
- Substitution cost: `0` for equal runes, otherwise `1`.
- No special transposition operation.
- Use a single dynamic-programming row.
- Put the shorter sequence on the row dimension.

Working memory is O(min(n, m)); time is O(n × m). Input buffers and rune slices additionally require O(n + m) storage.

Fast-path empty inputs. Optionally trim common prefixes and suffixes before dynamic programming, while retaining original lengths for scoring.

### Work limit

Before allocating the DP row, verify the effective rune-pair count fits `max-cells`.

Use division rather than multiplying lengths to avoid overflow:

```text
if m > 0 and n > maxCells / m: reject
```

The work limit is an operation-count bound, not a wall-clock timeout.

### Similarity

```text
similarity = 100 × (1 − distance / max(originalRuneLengths))
```

- Both empty: `100`.
- One empty: `0`.
- Equal inputs: `100`.
- Threshold comparison: `similarity >= threshold`.

This is an explicitly defined normalized Levenshtein score, not a promise to reproduce RapidFuzz's `fuzz.ratio`.

## 6. Implementation Milestones

### Milestone 1 — Scaffold and contract

- [ ] Initialize Go module.
- [ ] Establish the supported Go version in `go.mod` and CI.
- [ ] Create comparison and CLI packages.
- [ ] Define result struct and CLI defaults.
- [ ] Document exit codes and JSON fields.

**Done when:** the project builds and help describes the contract.

### Milestone 2 — Safe input loading

- [ ] Implement regular-file validation.
- [ ] Implement bounded reads.
- [ ] Validate UTF-8.
- [ ] Return contextual errors containing the affected path.
- [ ] Test empty, oversized, invalid, missing, and directory inputs.

**Done when:** invalid inputs fail predictably without partial JSON.

### Milestone 3 — Comparison engine

- [ ] Implement byte-equality fast path.
- [ ] Implement rune-based Levenshtein distance.
- [ ] Implement empty-input fast paths.
- [ ] Enforce the work limit with overflow-safe arithmetic.
- [ ] Compute normalized similarity and threshold result.
- [ ] Optionally trim common prefixes/suffixes with dedicated tests.

**Done when:** known distances and edge cases pass unit tests.

### Milestone 4 — CLI integration

- [ ] Use a dedicated `flag.FlagSet`.
- [ ] Reject nonfinite thresholds, out-of-range values, and nonpositive limits.
- [ ] Require exactly two positional paths.
- [ ] Serialize one indented JSON result.
- [ ] Map usage errors and runtime errors to documented exit codes.
- [ ] Keep `main` thin and CLI execution testable.

**Done when:** end-to-end tests cover successful and unsuccessful invocations.

### Milestone 5 — Validation and release

- [ ] Add fuzz tests and benchmarks.
- [ ] Run formatting, tests, race checks, and vet.
- [ ] Document installation, examples, limitations, and resource limits.
- [ ] Build the CLI and smoke-test against fixture files.
- [ ] Publish only after all acceptance criteria pass.

## 7. Testing Plan

### Algorithm cases

| Inputs | Expected distance |
|---|---:|
| empty / empty | 0 |
| `abc` / empty | 3 |
| `abc` / `abc` | 0 |
| `abc` / `ab` | 1 |
| `abc` / `axc` | 1 |
| `kitten` / `sitting` | 3 |
| `猫` / `犬` | 1 |

Also test:

- Unicode and combining marks without normalization.
- CRLF versus LF differences.
- Whitespace-only and comment-only changes.
- Operator changes such as `>` versus `<`.
- Threshold equality and threshold boundaries.
- Equal files bypassing the computational limit.
- Work limits immediately below, at, and above the allowed count.

### Properties and fuzzing

For bounded valid UTF-8 strings:

- `distance(a, a) == 0`.
- `distance(a, b) == distance(b, a)`.
- `abs(len(a)-len(b)) <= distance(a,b) <= max(len(a),len(b))`, using rune lengths.
- Similarity stays in `[0, 100]`.
- Results match a simple full-matrix reference implementation.

Limit fuzz-input length to avoid quadratic test workloads.

### CLI and file tests

- Valid JSON and expected field types.
- Below-threshold results still exit `0`.
- Missing or extra arguments.
- Invalid numeric flags, including NaN and infinity.
- Missing paths, directories, oversized inputs, and invalid UTF-8.
- Help output and exit status.
- No stdout JSON on error.
- Inputs remain unchanged after comparison.

### Benchmarks

Measure runtime and allocations for:

- Identical files.
- Short strings with small edits.
- Completely different strings.
- Unicode strings.
- Inputs near the computational limit.
- Files with long shared prefixes and suffixes if trimming is implemented.

Record environment and input sizes. Do not claim RapidFuzz-level performance without direct benchmarks.

## 8. Quality Commands

```bash
gofmt -w .
go test ./...
go test -race ./...
go vet ./...
go test ./internal/compare -bench=. -benchmem
go build -o codecompare .
./codecompare -threshold 95 testdata/original.go testdata/modified.go
```

Add a bounded fuzzing command once the fuzz target is named.

## 9. Acceptance Criteria

- [ ] Builds without third-party dependencies.
- [ ] Produces the documented JSON schema.
- [ ] Reports exact equality independently of similarity.
- [ ] Computes correct rune-based distances for tested cases.
- [ ] Preserves source text without unsafe normalization.
- [ ] Rejects invalid UTF-8 and oversized inputs.
- [ ] Enforces overflow-safe computational limits.
- [ ] Never executes or modifies input code.
- [ ] Uses documented stdout, stderr, and exit-code behavior.
- [ ] Tests, race checks, and vet pass.
- [ ] Documentation clearly distinguishes textual similarity from verification.
