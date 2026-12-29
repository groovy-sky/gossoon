package cliflags

import (
	"bufio"
	"fmt"
	"io"
)

func Run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	opts, pos, err := ParseArgs(args)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 2
	}
	var lines []string
	if len(pos) > 0 {
		lines = pos
	} else if stdin != nil {
		sc := bufio.NewScanner(stdin)
		for sc.Scan() {
			lines = append(lines, sc.Text())
		}
		if err := sc.Err(); err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
	}
	for _, line := range TransformLines(lines, opts) {
		fmt.Fprintln(stdout, line)
	}
	return 0
}
