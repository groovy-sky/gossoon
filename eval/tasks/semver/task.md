# Task: SemVer Compare

Implement Semantic Versioning 2.0.0 parsing and comparison in `semver.go` (`package semver`) using only the Go standard library.

## Required API

```go
package semver

type Version struct {
	Major      int
	Minor      int
	Patch      int
	Prerelease string
	Build      string
}

func Parse(s string) (Version, error)
func Compare(a, b Version) int
func CompareStrings(a, b string) (int, error)
```

## Behavior

- `Parse(s)` parses a SemVer 2.0.0 string `MAJOR.MINOR.PATCH[-PRERELEASE][+BUILD]` (no leading `v`).
  - `MAJOR`, `MINOR`, `PATCH` must be non-negative integers without leading zeros (except `"0"` itself).
  - Optional `-PRERELEASE` is dot-separated non-empty identifiers of `[0-9A-Za-z-]`; numeric-only identifiers must not have leading zeros (except `"0"`).
  - Optional `+BUILD` is dot-separated non-empty identifiers of `[0-9A-Za-z-]`.
  - Return a non-nil error on any invalid version string.
- `Compare(a, b)` returns `-1` if `a < b`, `0` if `a == b`, `+1` if `a > b` according to SemVer 2.0.0 precedence:
  - Compare `Major`, then `Minor`, then `Patch`.
  - A version without prerelease has higher precedence than one with prerelease (`1.0.0 > 1.0.0-alpha`).
  - Prerelease identifiers are compared dot-by-dot: numeric identifiers compare numerically, non-numeric compare lexically in ASCII order, numeric < non-numeric, and a shorter set of identifiers has lower precedence if all preceding identifiers are equal.
  - Build metadata (`+...`) MUST be ignored when determining precedence.
- `CompareStrings(a, b)` parses both strings and returns `Compare(va, vb)` or an error if either is invalid.
