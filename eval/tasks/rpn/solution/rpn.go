package rpn

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
)

func Eval(expr string) (int64, error) {
	tokens := strings.Fields(expr)
	if len(tokens) == 0 {
		return 0, errors.New("empty expression")
	}
	var stack []int64
	for _, tok := range tokens {
		switch tok {
		case "+", "-", "*", "/", "%":
			if len(stack) < 2 {
				return 0, fmt.Errorf("operator %q requires 2 operands", tok)
			}
			b := stack[len(stack)-1]
			a := stack[len(stack)-2]
			stack = stack[:len(stack)-2]
			var res int64
			switch tok {
			case "+":
				res = a + b
			case "-":
				res = a - b
			case "*":
				res = a * b
			case "/":
				if b == 0 {
					return 0, errors.New("division by zero")
				}
				res = a / b
			case "%":
				if b == 0 {
					return 0, errors.New("modulo by zero")
				}
				res = a % b
			}
			stack = append(stack, res)
		case "neg":
			if len(stack) < 1 {
				return 0, errors.New("neg requires 1 operand")
			}
			stack[len(stack)-1] = -stack[len(stack)-1]
		case "abs":
			if len(stack) < 1 {
				return 0, errors.New("abs requires 1 operand")
			}
			if stack[len(stack)-1] < 0 {
				stack[len(stack)-1] = -stack[len(stack)-1]
			}
		case "dup":
			if len(stack) < 1 {
				return 0, errors.New("dup requires 1 operand")
			}
			stack = append(stack, stack[len(stack)-1])
		case "swap":
			if len(stack) < 2 {
				return 0, errors.New("swap requires 2 operands")
			}
			n := len(stack)
			stack[n-1], stack[n-2] = stack[n-2], stack[n-1]
		default:
			v, err := strconv.ParseInt(tok, 10, 64)
			if err != nil {
				return 0, fmt.Errorf("unknown token %q", tok)
			}
			stack = append(stack, v)
		}
	}
	if len(stack) != 1 {
		return 0, fmt.Errorf("expression left %d values on stack", len(stack))
	}
	return stack[0], nil
}
