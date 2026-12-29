# Task: Roman Numerals

Implement Roman numeral conversion in `roman.go` (`package roman`) using only the Go standard library.

## Required API

```go
package roman

func ToRoman(n int) (string, error)
func FromRoman(s string) (int, error)
```

## Behavior

- `ToRoman(n)` converts integers in `[1, 3999]` to canonical uppercase Roman numerals using standard subtractive notation (`IV`, `IX`, `XL`, `XC`, `CD`, `CM`). Return a non-nil error for `n < 1` or `n > 3999`.
- `FromRoman(s)` parses a canonical uppercase Roman numeral representing an integer in `[1, 3999]`. Return a non-nil error for empty strings, lowercase or invalid characters, non-canonical forms (such as `IIII`, `VV`, `IC`, `XM`, `IIV`, `VX`), or values outside `[1, 3999]`.
- For every `n` in `[1, 3999]`, `FromRoman(ToRoman(n))` must equal `n`.

## Examples

- `ToRoman(1994)` -> `"MCMXCIV", nil`
- `ToRoman(0)` -> `"", error`
- `FromRoman("XLII")` -> `42, nil`
- `FromRoman("IIII")` -> `0, error`
