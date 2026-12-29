package cliflags

import "errors"

type Options struct {
	Upper  bool
	Trim   bool
	Number bool
	Prefix string
	Limit  int
}

func ParseArgs(args []string) (Options, []string, error) {
	return Options{}, nil, errors.New("not implemented")
}
