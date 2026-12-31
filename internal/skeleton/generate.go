package skeleton

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/groovy-sky/gossoon/internal/config"
	"github.com/groovy-sky/gossoon/internal/inference"
)

var (
	//go:embed prompt.txt
	prompt string
	//go:embed schema.json
	schema []byte
)

// Result is a skeleton that compiles.
type Result struct {
	Spec  Spec
	Files map[string]string
}

// Generate asks the model for a design of the task until the skeleton made from
// it compiles. Each failure is sent back with the design that caused it.
func Generate(ctx context.Context, client inference.Client, profile config.Profile, task string,
	attempts int, logf func(string, ...any)) (Result, error) {
	request := []inference.Message{{Role: "system", Content: prompt}, {Role: "user", Content: task}}
	messages := request
	var last error
	for attempt := 1; attempt <= attempts; attempt++ {
		started := time.Now()
		var spec Spec
		reply, err := client.CompleteStructuredMessages(ctx, profile, messages, schema, &spec)
		logf("attempt %d: %d output tokens in %s", attempt, reply.CompletionTokens, time.Since(started).Round(time.Second))
		var problem string
		switch {
		case errors.Is(err, inference.ErrCompletionTruncated):
			last, problem = err, "Your reply was too long and was cut off. Design a smaller first version with fewer examples."
		case errors.Is(err, inference.ErrInvalidModelOutput):
			last, problem = err, "Your reply was not valid JSON for the schema: "+err.Error()
		case err != nil:
			return Result{}, err
		default:
			files, err := Render(spec)
			if err == nil {
				err = Check(ctx, files)
			}
			if err == nil {
				return Result{Spec: spec, Files: files}, nil
			}
			last, problem = err, "The files made from your design do not compile. Send the whole design again, corrected:\n"+err.Error()
		}
		logf("attempt %d rejected: %v", attempt, last)
		messages = request
		if len(reply.Raw) > 0 && !errors.Is(err, inference.ErrCompletionTruncated) {
			messages = append(messages[:2:2], inference.Message{Role: "assistant", Content: string(reply.Raw)})
		}
		messages = append(messages[:len(messages):len(messages)], inference.Message{Role: "user", Content: problem})
	}
	return Result{}, fmt.Errorf("no usable design after %d attempts: %w", attempts, last)
}

// Check compiles the files, tests included, without running any of them.
func Check(ctx context.Context, files map[string]string) error {
	dir, err := os.MkdirTemp("", "skeleton-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	if err := write(dir, files); err != nil {
		return err
	}
	command := exec.CommandContext(ctx, "go", "vet", "./...")
	command.Dir = dir
	command.Env = append(os.Environ(), "CGO_ENABLED=0", "GOPROXY=off", "GOWORK=off", "GOFLAGS=")
	output, err := command.CombinedOutput()
	if err != nil {
		lines := strings.Split(strings.TrimSpace(strings.ReplaceAll(string(output), dir+string(filepath.Separator), "")), "\n")
		return fmt.Errorf("go vet: %s", strings.Join(lines[:min(len(lines), 15)], "\n"))
	}
	return nil
}

// Write saves the skeleton with its design into dir, which must be new or empty.
func Write(dir, task string, result Result) error {
	entries, err := os.ReadDir(dir)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if len(entries) > 0 {
		return fmt.Errorf("%s is not empty", dir)
	}
	spec, err := json.MarshalIndent(result.Spec, "", "  ")
	if err != nil {
		return err
	}
	files := map[string]string{
		"spec.json": string(spec) + "\n",
		"TASK.md": "# Task\n\n" + strings.TrimSpace(task) + "\n\n## Design\n\n" + strings.TrimSpace(result.Spec.Design) +
			"\n\nImplement every function marked TODO in `" + result.Spec.Package + "/` so that `go test ./...` passes.\n" +
			"Keep the signatures, and do not edit `examples_test.go`.\n",
	}
	for name, content := range result.Files {
		files[name] = content
	}
	return write(dir, files)
}

func write(dir string, files map[string]string) error {
	names := make([]string, 0, len(files))
	for name := range files {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		target := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(target, []byte(files[name]), 0o644); err != nil {
			return err
		}
	}
	return nil
}
