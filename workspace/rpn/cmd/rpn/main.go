package main

import (
	"fmt"
	"github.com/groovy-sky/gossoon/workspace/rpn/core"
	"os"
)

func main() {
	args := os.Args[1:]
	if len(args) == 0 {
		fmt.Println("Usage: rpn [expression]")
		os.Exit(1)
	}

	// Check for flags first
	for _, arg := range args {
		if arg == "--help" {
			fmt.Println("RPN Calculator - Evaluate reverse Polish notation expressions.")
			fmt.Println("Usage: rpn [expression]")
			return
		}
		if len(arg) > 2 && arg[:2] == "--" {
			// Treat any other flag starting with -- as an unknown flag
			os.Exit(1)
		}
	}

	// If we reach here, the first non-flag argument is the expression
	expression := args[0]
	result, err := core.Eval(expression)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}

	fmt.Println(result)
}
