package cliflags

import (
	"flag"
	"fmt"
	"io"
)

type Options struct {
	Upper  bool
	Trim   bool
	Number bool
	Prefix string
	Limit  int
}

func ParseArgs(args []string) (Options, []string, error) {
	fs := flag.NewFlagSet("cliflags", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	var opts Options
	fs.BoolVar(&opts.Upper, "upper", false, "uppercase lines")
	fs.BoolVar(&opts.Trim, "trim", false, "trim whitespace")
	fs.BoolVar(&opts.Number, "number", false, "number lines")
	fs.StringVar(&opts.Prefix, "prefix", "", "line prefix")
	fs.IntVar(&opts.Limit, "limit", 0, "max lines")
	if err := fs.Parse(args); err != nil {
		return Options{}, nil, err
	}
	if opts.Limit < 0 {
		return Options{}, nil, fmt.Errorf("limit must be non-negative, got %d", opts.Limit)
	}
	return opts, fs.Args(), nil
}
