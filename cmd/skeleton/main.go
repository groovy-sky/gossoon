// Command skeleton turns a task written in plain words into a Go file skeleton:
// types, function stubs and example tests. A local llama.cpp server designs the
// program; the files are written and compile-checked by this command.
//
//	go run ./cmd/skeleton -task "build a CLI calculator" -out /tmp/calc
//
// The example tests run code chosen by the model, so run them in a sandbox.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"sort"
	"strings"

	"github.com/groovy-sky/gossoon/internal/config"
	"github.com/groovy-sky/gossoon/internal/inference"
	"github.com/groovy-sky/gossoon/internal/skeleton"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "skeleton:", err)
		os.Exit(1)
	}
}

func run() error {
	task := flag.String("task", "", "what to build, in plain words")
	taskFile := flag.String("task-file", "", "read the task from this file")
	specFile := flag.String("spec", "", "build from a saved spec.json instead of asking the model")
	out := flag.String("out", "", "new or empty folder for the skeleton (required)")
	endpoint := flag.String("endpoint", "http://127.0.0.1:8080", "llama.cpp server")
	attempts := flag.Int("attempts", 3, "designs to try until one compiles")
	think := flag.Bool("think", false, "let the model think before designing")
	maxTokens := flag.Int("max-tokens", 4096, "longest reply")
	timeout := flag.Int("timeout", 1800, "seconds allowed for one reply")
	flag.Parse()
	if *out == "" {
		return errors.New("-out is required")
	}
	if *taskFile != "" {
		data, err := os.ReadFile(*taskFile)
		if err != nil {
			return err
		}
		*task = string(data)
	}

	ctx := context.Background()
	var result skeleton.Result
	if *specFile != "" {
		data, err := os.ReadFile(*specFile)
		if err != nil {
			return err
		}
		if err := json.Unmarshal(data, &result.Spec); err != nil {
			return fmt.Errorf("read %s: %w", *specFile, err)
		}
		if result.Files, err = skeleton.Render(result.Spec); err != nil {
			return err
		}
		if err := skeleton.Check(ctx, result.Files); err != nil {
			return err
		}
	} else {
		if strings.TrimSpace(*task) == "" {
			return errors.New("give -task, -task-file or -spec")
		}
		client := inference.Client{Endpoint: *endpoint, MaxInput: 256 << 10, MaxOutput: 256 << 10, SafetyTokens: 512}
		profile := config.Profile{
			Temperature: 0.3, TopP: 0.9, TopK: 20, RepeatPenalty: 1,
			MaxOutputTokens: *maxTokens, ContextTokens: 16384,
			EnableThinking: *think, TimeoutSeconds: *timeout,
		}
		var err error
		result, err = skeleton.Generate(ctx, client, profile, *task, *attempts, func(format string, args ...any) {
			fmt.Fprintf(os.Stderr, "skeleton: "+format+"\n", args...)
		})
		if err != nil {
			return err
		}
	}
	if err := skeleton.Write(*out, *task, result); err != nil {
		return err
	}
	names := make([]string, 0, len(result.Files))
	for name := range result.Files {
		names = append(names, name)
	}
	sort.Strings(names)
	fmt.Printf("%s\nwritten to %s: %s\n", result.Spec.Design, *out, strings.Join(names, " "))
	return nil
}
