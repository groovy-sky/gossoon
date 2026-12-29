package cliflags

import (
	"fmt"
	"strings"
)

func TransformLines(lines []string, opts Options) []string {
	n := len(lines)
	if opts.Limit > 0 && opts.Limit < n {
		n = opts.Limit
	}
	out := make([]string, n)
	for i := 0; i < n; i++ {
		s := lines[i]
		if opts.Trim {
			s = strings.TrimSpace(s)
		}
		if opts.Upper {
			s = strings.ToUpper(s)
		}
		if opts.Prefix != "" {
			s = opts.Prefix + s
		}
		if opts.Number {
			s = fmt.Sprintf("%d: %s", i+1, s)
		}
		out[i] = s
	}
	return out
}
