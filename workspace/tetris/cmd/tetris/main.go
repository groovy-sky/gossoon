package cmd

import (
	"fmt"
	"os"
)

func main() {
	fmt.Println("Tetris CLI")
	if len(os.Args) > 1 {
		fmt.Printf("Unknown flag: %s\n", os.Args[1])
	}
}
