# Task: Multi-File CLI with Flags

Implement a line-processing CLI library across `flags.go`, `transform.go`, and `run.go` (`package cliflags`) using only the Go standard library.

## Required API

```go
package cliflags

type Options struct {
	Upper   bool
	Trim    bool
	Number  bool
	Prefix  string
	Limit   int // <= 0 means no limit
}

func ParseArgs(args []string) (Options, []string, error)
func TransformLines(lines []string, opts Options) []string
func Run(args []string, stdin io.Reader, stdout, stderr io.Writer) int
```

## Behavior

- `ParseArgs(args)` parses flags using `flag.NewFlagSet("cliflags", flag.ContinueOnError)` with output discarded (`io.Discard`):
  - `-upper` (bool): convert each line to uppercase (`strings.ToUpper`).
  - `-trim` (bool): trim leading and trailing whitespace (`strings.TrimSpace`) from each line.
  - `-number` (bool): prepend 1-based line numbers formatted as `"%d: %s"` (after trim/upper/prefix).
  - `-prefix` (string): prepend `Prefix` to each line (after trim/upper, before line numbering).
  - `-limit` (int): maximum number of output lines; if `< 0`, return an error. `0` means unlimited.
  - Returns `(opts, positionalArgs, err)`.
- `TransformLines(lines, opts)` applies transformations in order:
  1. If `opts.Limit > 0` and `len(lines) > opts.Limit`, keep only the first `opts.Limit` lines.
  2. For each line: apply `Trim`, then `Upper`, then `Prefix`, then `Number` (`fmt.Sprintf("%d: %s", i+1, line)`).
  3. Does not mutate `lines`.
- `Run(args, stdin, stdout, stderr)`:
  - Parses `args` with `ParseArgs`. On error, writes an error message to `stderr` and returns exit code `2`.
  - If positional arguments are provided, treat each positional argument as an input line; otherwise read lines from `stdin` (using `bufio.Scanner`).
  - Transforms the lines with `TransformLines`, writes each output line followed by `\n` to `stdout`, and returns `0`.
  - If reading `stdin` fails, writes error to `stderr` and returns `1`.
