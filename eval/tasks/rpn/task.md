# Task: Reverse Polish Notation Evaluator

Implement an integer Reverse Polish Notation (RPN) expression evaluator in `rpn.go` (`package rpn`) using only the Go standard library.

## Required API

```go
package rpn

func Eval(expr string) (int64, error)
```

## Behavior

- Tokens in `expr` are separated by ASCII whitespace (`strings.Fields`).
- Supported binary operators: `+`, `-`, `*`, `/`, `%`, popping `b` then `a` and pushing `a op b` (Go integer division/remainder truncating toward zero).
- Supported unary operators: `neg` (negate top), `abs` (absolute value of top).
- Supported stack operators: `dup` (duplicate top), `swap` (swap top two elements).
- Integer literals are base-10 signed 64-bit integers (`strconv.ParseInt(tok, 10, 64)`).
- Return a non-nil error on:
  - empty expression (no tokens),
  - unknown token,
  - insufficient operands on the stack,
  - division or modulo by zero,
  - expression that does not leave exactly 1 value on the stack.

## Examples

- `Eval("3 4 + 2 *")` -> `14, nil`
- `Eval("5 1 2 + 4 * + 3 -")` -> `14, nil`
- `Eval("4 0 /")` -> `0, error`
