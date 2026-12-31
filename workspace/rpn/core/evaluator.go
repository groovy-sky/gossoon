package core

import (
	"errors"
	"strconv"
	"strings"
)

// Eval processes RPN expressions using +, -, *, /.
func Eval(expression string) (int, error) {
	tokens := strings.Fields(expression)
	stack := NewStack()

	for _, token := range tokens {
		switch token {
		case "+":
			val2, err2 := stack.Pop()
			if err2 != nil {
				return 0, errors.New("malformed expression")
			}
			val1, err1 := stack.Pop()
			if err1 != nil {
				return 0, errors.New("malformed expression")
			}
			stack.Push(val1 + val2)
		case "-":
			val2, err2 := stack.Pop()
			if err2 != nil {
				return 0, errors.New("malformed expression")
			}
			val1, err1 := stack.Pop()
			if err1 != nil {
				return 0, errors.New("malformed expression")
			}
			stack.Push(val1 - val2)
		case "*":
			val2, err2 := stack.Pop()
			if err2 != nil {
				return 0, errors.New("malformed expression")
			}
			val1, err1 := stack.Pop()
			if err1 != nil {
				return 0, errors.New("malformed expression")
			}
			stack.Push(val1 * val2)
		case "/":
			val2, err2 := stack.Pop()
			if err2 != nil {
				return 0, errors.New("malformed expression")
			}
			val1, err1 := stack.Pop()
			if err1 != nil {
				return 0, errors.New("malformed expression")
			}
			if val2 == 0 {
				return 0, errors.New("division by zero")
			}
			stack.Push(val1 / val2)
		default:
			val, err := strconv.Atoi(token)
			if err != nil {
				return 0, errors.New("unknown token: " + token)
			}
			stack.Push(val)
		}
	}

	if stack.Len() != 1 {
		return 0, errors.New("malformed expression")
	}

	finalVal, _ := stack.Pop()
	return finalVal, nil
}
