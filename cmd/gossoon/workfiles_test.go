package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/groovy-sky/gossoon/internal/config"
	"github.com/groovy-sky/gossoon/internal/inference"
)

func TestParseFileBlocks(t *testing.T) {
	reply := strings.Join([]string{
		"Here are the files.",
		"### rpn/core/core.go", "```go", "package core", "```",
		"**`core_test.go`**:", "", "```", "package core", "```",
		"```go", "// File: rpn/core/eval.go", "package core", "```",
		"```go rpn/core/stack.go", "package core", "```",
		"### rpn/README.md", "~~~~", "Run it:", "```bash", "go run .", "```", "~~~~",
		"### rpn/dirs/.gitkeep", "```", "```",
		// Ignored: a fragment, a command, and a block without a path.
		"The bug in core.go is here:", "```go", "return 0", "```",
		"Then test core_test.go:", "```bash", "go test ./...", "```",
		"```go", "package core", "```",
	}, "\n")
	got, cut := parseFileBlocks(reply)
	want := []fileBlock{
		{"rpn/core/core.go", "package core\n"},
		{"core_test.go", "package core\n"},
		{"rpn/core/eval.go", "// File: rpn/core/eval.go\npackage core\n"},
		{"rpn/core/stack.go", "package core\n"},
		{"rpn/README.md", "Run it:\n```bash\ngo run .\n```\n"},
		{"rpn/dirs/.gitkeep", ""},
	}
	if cut || !reflect.DeepEqual(got, want) {
		t.Fatalf("cut=%v got %q", cut, got)
	}
	if got, cut := parseFileBlocks("### a.go\n```go\npackage a\n"); !cut || got != nil {
		t.Fatalf("unterminated block: cut=%v got %q", cut, got)
	}
}

func TestSaveFilesWritesBlocksAndRecordsReply(t *testing.T) {
	reply := "### core.go\n```go\npackage core\n\nfunc Eval() int {\n\treturn 1\n}\n```\n" +
		"### rpn/core/step_test.go\n```go\npackage core\n```\n"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/apply-template":
			_ = json.NewEncoder(w).Encode(map[string]any{"prompt": "p"})
		case "/tokenize":
			_ = json.NewEncoder(w).Encode(map[string]any{"tokens": []int{1}})
		default:
			_ = json.NewEncoder(w).Encode(modelResponse(reply, "stop", nil))
		}
	}))
	defer server.Close()

	dir := t.TempDir()
	workspace := filepath.Join(dir, "workspace")
	if err := os.MkdirAll(filepath.Join(workspace, "rpn", "core"), 0o755); err != nil {
		t.Fatal(err)
	}
	client := inference.Client{Endpoint: server.URL, MaxInput: 1 << 20, MaxOutput: 1 << 20, OnExchange: exchangeRecorder(dir)}
	profile := config.Profile{MaxOutputTokens: 100, ContextTokens: 4096, TimeoutSeconds: 5}
	notes, err := saveFiles(context.Background(), &client, profile, "system", "request", workspace, mcpToolScope{
		allowedWriteDirs: []string{"rpn/core"}, frozenPaths: map[string]bool{"rpn/core/step_test.go": true}, autoOverwrite: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(notes, "rpn/core/step_test.go was not saved") {
		t.Fatalf("notes should report the frozen test: %q", notes)
	}
	if data, err := os.ReadFile(filepath.Join(workspace, "rpn", "core", "core.go")); err != nil || !strings.Contains(string(data), "return 1") {
		t.Fatalf("core.go not saved: %v %q", err, data)
	}
	recorded, err := os.ReadFile(filepath.Join(dir, "model", "001-reply.txt"))
	if err != nil || string(recorded) != reply {
		t.Fatalf("reply not recorded: %v %q", err, recorded)
	}
}

func TestCombineCopies(t *testing.T) {
	workspace := t.TempDir()
	if err := os.MkdirAll(filepath.Join(workspace, "a"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workspace, "a", "b.go"), []byte("package a\n\nvar ErrElsewhere = 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	full := fileBlock{"a/a.go", "package a\n\nfunc Eval() error { return ErrZero }\n\nfunc split() {}\n"}
	fragment := fileBlock{"a/a.go", "package a\n\nvar ErrElsewhere error\n"}
	more := fileBlock{"a/a.go", "package a\n\nvar ErrZero error\n"}
	other := fileBlock{"a/README.md", "# a\n"}

	got, repeated := combineCopies(workspace, []fileBlock{full, other, more})
	if len(got) != 2 || got[1] != other || !reflect.DeepEqual(repeated, []string{"a/a.go"}) {
		t.Fatalf("unexpected files: %q %q", got, repeated)
	}
	for _, want := range []string{"func Eval()", "func split()", "var ErrZero error"} {
		if !strings.Contains(got[0].content, want) {
			t.Fatalf("missing %q:\n%s", want, got[0].content)
		}
	}
	// A declaration that another file of the package has is not copied back.
	if got, _ := combineCopies(workspace, []fileBlock{full, fragment}); strings.Contains(got[0].content, "ErrElsewhere") {
		t.Fatalf("duplicated a sibling declaration:\n%s", got[0].content)
	}
	revised := fileBlock{"a/a.go", "package a\n\nfunc Eval() error { return nil }\n\nfunc split() {}\n"}
	if got, _ := combineCopies(workspace, []fileBlock{full, revised}); !reflect.DeepEqual(got, []fileBlock{revised}) {
		t.Fatalf("a revision must win: %q", got)
	}
}

func TestSaveFilesThinkingGetsMoreRoomAndIgnoresDrafts(t *testing.T) {
	reply := "```go core.go\npackage draft\n```\n</think>\n```go core.go\npackage core\n```\n"
	var sent struct {
		MaxTokens int             `json:"max_tokens"`
		Kwargs    map[string]bool `json:"chat_template_kwargs"`
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/apply-template":
			_ = json.NewEncoder(w).Encode(map[string]any{"prompt": "p"})
		case "/tokenize":
			_ = json.NewEncoder(w).Encode(map[string]any{"tokens": []int{1}})
		default:
			_ = json.NewDecoder(r.Body).Decode(&sent)
			_ = json.NewEncoder(w).Encode(modelResponse(reply, "stop", nil))
		}
	}))
	defer server.Close()

	workspace := t.TempDir()
	client := inference.Client{Endpoint: server.URL, MaxInput: 1 << 20, MaxOutput: 1 << 20}
	for _, tc := range []struct{ context, wantTokens int }{
		{4096, 200},
		{200, 100}, // no room to double the output, so no thinking
	} {
		profile := config.Profile{MaxOutputTokens: 100, ContextTokens: tc.context, TimeoutSeconds: 5, EnableThinking: true}
		if _, err := saveFiles(context.Background(), &client, profile, "system", "request", workspace, mcpToolScope{
			allowedWriteDirs: []string{"core"}, autoOverwrite: true,
		}); err != nil {
			t.Fatal(err)
		}
		if sent.MaxTokens != tc.wantTokens || sent.Kwargs["enable_thinking"] != (tc.wantTokens == 200) {
			t.Fatalf("context %d: max_tokens=%d kwargs=%v", tc.context, sent.MaxTokens, sent.Kwargs)
		}
		if data, err := os.ReadFile(filepath.Join(workspace, "core", "core.go")); err != nil || string(data) != "package core\n" {
			t.Fatalf("core.go = %q err=%v", data, err)
		}
		if err := os.Remove(filepath.Join(workspace, "core", "core.go")); err != nil {
			t.Fatal(err)
		}
	}
}

func TestSaveFilesCapsThinkingBudgetAndAllowsPartialHeadroom(t *testing.T) {
	reply := "### core/core.go\n```go\npackage core\n```\n"
	var promptTokens int
	var sent struct {
		MaxTokens int             `json:"max_tokens"`
		Kwargs    map[string]bool `json:"chat_template_kwargs"`
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/apply-template":
			_ = json.NewEncoder(w).Encode(map[string]any{"prompt": "p"})
		case "/tokenize":
			_ = json.NewEncoder(w).Encode(map[string]any{"tokens": make([]int, promptTokens)})
		default:
			_ = json.NewDecoder(r.Body).Decode(&sent)
			_ = json.NewEncoder(w).Encode(modelResponse(reply, "stop", nil))
		}
	}))
	defer server.Close()

	workspace := t.TempDir()
	client := inference.Client{Endpoint: server.URL, MaxInput: 1 << 20, MaxOutput: 1 << 20, SafetyTokens: 512}
	for _, tc := range []struct {
		name         string
		promptTokens int
		wantTokens   int
		wantThinking bool
	}{
		{"caps_extra_at_reasoning_budget", 5928, 6144, true},
		{"allows_partial_headroom_on_10k_prompt", 10386, 5422, true},
		{"disables_when_room_too_tight", 11000, 4096, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			promptTokens = tc.promptTokens
			profile := config.Profile{MaxOutputTokens: 4096, ContextTokens: 16384, TimeoutSeconds: 5, EnableThinking: true}
			if _, err := saveFiles(context.Background(), &client, profile, "system", "request", workspace, mcpToolScope{
				allowedWriteDirs: []string{"core"}, autoOverwrite: true,
			}); err != nil {
				t.Fatal(err)
			}
			if sent.MaxTokens != tc.wantTokens || sent.Kwargs["enable_thinking"] != tc.wantThinking {
				t.Fatalf("prompt=%d: max_tokens=%d (want %d) enable_thinking=%v (want %v)",
					tc.promptTokens, sent.MaxTokens, tc.wantTokens, sent.Kwargs["enable_thinking"], tc.wantThinking)
			}
			if err := os.Remove(filepath.Join(workspace, "core", "core.go")); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestFileContextDependencyMapAndExportedAPIs(t *testing.T) {
	root := t.TempDir()
	write := func(rel, content string) {
		t.Helper()
		full := filepath.Join(root, "workspace", filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("demo/model/model.go", "package model\n\ntype Cell string\n\nfunc secretModel() { _ = \"MODEL_BODY\" }\n")
	write("demo/core/core.go", "package core\n\nimport \"github.com/groovy-sky/gossoon/workspace/demo/model\"\n\nfunc Next(c model.Cell) model.Cell {\n\t// CORE_BODY\n\treturn c\n}\n")
	write("demo/core/core_test.go", "package core\n\nimport \"testing\"\n\nfunc TestCore(t *testing.T) { _ = \"CORE_TEST_BODY\" }\n")
	write("demo/unused/unused.go", "package unused\n\nfunc NeverUsed() { _ = \"UNUSED_BODY\" }\n")
	write("demo/cmd/demo/main.go", "package main\n\nimport \"github.com/groovy-sky/gossoon/workspace/demo/core\"\n\nfunc main() { _ = core.Next(\"X\") }\n")

	got, err := fileContext(root, []string{"demo/cmd/demo"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	// Direct and transitive dependencies appear as read-only exported APIs without bodies or tests.
	for _, want := range []string{
		"### demo/core/core.go (read-only exported API)",
		"func Next(c model.Cell) model.Cell",
		"### demo/model/model.go (read-only exported API)",
		"type Cell string",
		"### demo/cmd/demo/main.go",
		`core.Next("X")`,
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("fileContext missing %q:\n%s", want, got)
		}
	}
	// Unrelated package, sibling *_test.go, and read-only function bodies are excluded.
	for _, unwanted := range []string{"CORE_BODY", "CORE_TEST_BODY", "MODEL_BODY", "NeverUsed", "demo/unused"} {
		if strings.Contains(got, unwanted) {
			t.Fatalf("fileContext leaked %q:\n%s", unwanted, got)
		}
	}
	// Read-only APIs come before editable files for KV-cache reuse across retries.
	if strings.Index(got, "demo/core/core.go") > strings.Index(got, "demo/cmd/demo/main.go") {
		t.Fatalf("expected read-only dependency APIs before editable files:\n%s", got)
	}

	// Attempt 1 fallback: when editable cmd/ package has no local imports yet, non-cmd siblings are exposed as APIs.
	write("demo/cmd/demo/main.go", "package main\n\nfunc main() {}\n")
	fallback, err := fileContext(root, []string{"demo/cmd/demo"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(fallback, "### demo/core/core.go (read-only exported API)") ||
		strings.Contains(fallback, "CORE_BODY") ||
		strings.Contains(fallback, "CORE_TEST_BODY") {
		t.Fatalf("unexpected fallback fileContext:\n%s", fallback)
	}
}


