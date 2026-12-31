# RPN Calculator

A simple command-line tool to evaluate Reverse Polish Notation (RPN) expressions.

## Usage

Run the calculator by providing an RPN expression as a single argument:

```bash
go run ./workspace/rpn/cmd/rpn "3 4 +"
```

## Examples

The following example evaluates `3 + 4` using RPN notation:

```bash
go run ./workspace/rpn/cmd/rpn "3 4 +"
# Output: 7
```

## Options

- `--help`: Display help information.
