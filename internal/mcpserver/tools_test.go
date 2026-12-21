package mcpserver

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/groovy-sky/gossoon/internal/mcpproto"
)

func TestWriteFileRequiresExplicitOverwriteOrAppend(t *testing.T) {
	workspace := t.TempDir()
	server := newTestServer(t, workspace)

	body := call(t, server, "write_file", `{"path":"notes.txt","content":"one\n"}`)
	if body["success"] != true {
		t.Fatalf("write_file create failed: %v", body)
	}
	content, err := os.ReadFile(filepath.Join(workspace, "notes.txt"))
	if err != nil {
		t.Fatalf("read notes.txt: %v", err)
	}
	if string(content) != "one\n" {
		t.Fatalf("unexpected create content: %q", string(content))
	}

	if body := call(t, server, "write_file", `{"path":"notes.txt","content":"two\n"}`); body["error"] != mcpproto.ErrorInvalidArguments {
		t.Fatalf("expected overwrite rejection, got %v", body)
	}

	body = call(t, server, "write_file", `{"path":"notes.txt","content":"two\n","overwrite":true}`)
	if body["success"] != true {
		t.Fatalf("overwrite failed: %v", body)
	}
	content, err = os.ReadFile(filepath.Join(workspace, "notes.txt"))
	if err != nil {
		t.Fatalf("read overwritten notes.txt: %v", err)
	}
	if string(content) != "two\n" {
		t.Fatalf("unexpected overwrite content: %q", string(content))
	}

	body = call(t, server, "write_file", `{"path":"notes.txt","content":"three\n","append":true}`)
	if body["success"] != true {
		t.Fatalf("append failed: %v", body)
	}
	content, err = os.ReadFile(filepath.Join(workspace, "notes.txt"))
	if err != nil {
		t.Fatalf("read appended notes.txt: %v", err)
	}
	if string(content) != "two\nthree\n" {
		t.Fatalf("unexpected append content: %q", string(content))
	}

	if body := call(t, server, "write_file", `{"path":"notes.txt","content":"x","append":true,"overwrite":true}`); body["error"] != mcpproto.ErrorInvalidArguments {
		t.Fatalf("expected append+overwrite rejection, got %v", body)
	}
}

func TestWriteFileAppliesBoundsAndPathConfinement(t *testing.T) {
	server := newTestServer(t, t.TempDir())
	if body := call(t, server, "write_file", `{"path":"../outside.txt","content":"x"}`); body["error"] != mcpproto.ErrorWorkspaceViolation {
		t.Fatalf("expected workspace violation, got %v", body)
	}
	oversized := strings.Repeat("a", DefaultLimits().MaxFileWriteBytes+1)
	body := call(t, server, "write_file", `{"path":"big.txt","content":"`+oversized+`"}`)
	if body["error"] != mcpproto.ErrorInvalidArguments {
		t.Fatalf("expected oversized content rejection, got %v", body)
	}
}

func TestFindSearchesRecursivelyWithTypesAndLimits(t *testing.T) {
	workspace := t.TempDir()
	mustMkdir(t, filepath.Join(workspace, "a", "b"))
	mustWrite(t, filepath.Join(workspace, "a", "alpha.txt"), "alpha")
	mustWrite(t, filepath.Join(workspace, "a", "beta.md"), "beta")
	mustWrite(t, filepath.Join(workspace, "a", "b", "bravo.md"), "bravo")

	server := newTestServer(t, workspace)
	body := call(t, server, "find", `{"path":"a","name":"b","max_results":10}`)
	if body["success"] != true {
		t.Fatalf("find failed: %v", body)
	}
	output, _ := body["output"].(string)
	if !strings.Contains(output, "a/b/") {
		t.Fatalf("expected directory marker in output, got %q", output)
	}
	if !strings.Contains(output, "a/beta.md") {
		t.Fatalf("expected matching file in output, got %q", output)
	}

	body = call(t, server, "find", `{"path":"a","name":"*.md","match_mode":"glob","max_results":1}`)
	if body["success"] != true {
		t.Fatalf("glob find failed: %v", body)
	}
	if body["truncated"] != true {
		t.Fatalf("expected truncated=true for max_results cap, got %v", body)
	}
	output, _ = body["output"].(string)
	if output == "" {
		t.Fatal("expected at least one glob match")
	}

	if body := call(t, server, "find", `{"path":"../","name":"x"}`); body["error"] != mcpproto.ErrorWorkspaceViolation {
		t.Fatalf("expected workspace violation for find path, got %v", body)
	}
}

func TestGrepSupportsPathOrTextInputs(t *testing.T) {
	workspace := t.TempDir()
	mustWrite(t, filepath.Join(workspace, "README.md"), "TODO one\nskip\nTODO two\n")
	server := newTestServer(t, workspace)

	body := call(t, server, "grep", `{"path":"README.md","pattern":"TODO"}`)
	if body["success"] != true {
		t.Fatalf("grep path failed: %v", body)
	}
	output, _ := body["output"].(string)
	if !strings.Contains(output, "1:TODO one") || !strings.Contains(output, "3:TODO two") {
		t.Fatalf("unexpected path grep output: %q", output)
	}

	body = call(t, server, "grep", `{"text":"TODO one\nskip\nTODO two\n","pattern":"TODO","max_matches":1}`)
	if body["success"] != true {
		t.Fatalf("grep text failed: %v", body)
	}
	if body["truncated"] != true {
		t.Fatalf("expected text grep truncation at max_matches, got %v", body)
	}
	output, _ = body["output"].(string)
	if output != "1:TODO one\n" {
		t.Fatalf("unexpected text grep output: %q", output)
	}

	if body := call(t, server, "grep", `{"path":"README.md","text":"TODO","pattern":"TODO"}`); body["error"] != mcpproto.ErrorInvalidArguments {
		t.Fatalf("expected path+text rejection, got %v", body)
	}
	if body := call(t, server, "grep", `{"pattern":"TODO"}`); body["error"] != mcpproto.ErrorInvalidArguments {
		t.Fatalf("expected missing input rejection, got %v", body)
	}
}

func TestMkdirIsRecursiveIdempotentAndBounded(t *testing.T) {
	workspace := t.TempDir()
	outside := t.TempDir()
	mustWrite(t, filepath.Join(workspace, "regular.txt"), "data")
	if err := os.Symlink(outside, filepath.Join(workspace, "escape")); err != nil {
		t.Fatal(err)
	}
	server := newTestServer(t, workspace)

	// Recursive creation creates missing parent directories.
	body := call(t, server, "mkdir", `{"path":"tetris/cmd/tetris"}`)
	if body["success"] != true {
		t.Fatalf("recursive mkdir failed: %v", body)
	}
	if info, err := os.Stat(filepath.Join(workspace, "tetris", "cmd", "tetris")); err != nil || !info.IsDir() {
		t.Fatalf("expected directory to exist, err=%v", err)
	}

	// Idempotent on existing directory.
	body = call(t, server, "mkdir", `{"path":"tetris"}`)
	if body["success"] != true {
		t.Fatalf("idempotent mkdir failed: %v", body)
	}

	// Rejects existing regular file.
	if body := call(t, server, "mkdir", `{"path":"regular.txt"}`); body["error"] != mcpproto.ErrorInvalidArguments {
		t.Fatalf("expected existing file rejection, got %v", body)
	}

	// Rejects traversal and symlink escapes.
	if body := call(t, server, "mkdir", `{"path":"../outside-dir"}`); body["error"] != mcpproto.ErrorWorkspaceViolation {
		t.Fatalf("expected traversal rejection, got %v", body)
	}
	if body := call(t, server, "mkdir", `{"path":"escape/nested/dir"}`); body["error"] != mcpproto.ErrorWorkspaceViolation {
		t.Fatalf("expected symlink escape rejection, got %v", body)
	}
	if _, err := os.Stat(filepath.Join(outside, "nested")); !os.IsNotExist(err) {
		t.Fatalf("expected symlink escape not to create directory outside workspace")
	}
}

func TestEditFileAndGoQualityTools(t *testing.T) {
	workspace := t.TempDir()
	mustMkdir(t, filepath.Join(workspace, "demo"))
	srcPath := filepath.Join(workspace, "demo", "calc.go")
	mustWrite(t, srcPath, `package demo

import (
"fmt"
"os"
)

func Add(a, b int) int {
unused := 123
return a + b
}
`)
	server := newTestServer(t, workspace)

	// go_check flags unused imports, unused local vars, and formatting.
	checkBody := call(t, server, "go_check", `{"path":"demo"}`)
	if checkBody["success"] != true || !strings.Contains(checkBody["output"].(string), `declared and not used: "unused"`) {
		t.Fatalf("unexpected go_check output: %v", checkBody)
	}

	// go_cleanup removes unused var & imports and formats with gofmt.
	cleanBody := call(t, server, "go_cleanup", `{"path":"demo/calc.go"}`)
	if cleanBody["success"] != true {
		t.Fatalf("go_cleanup failed: %v", cleanBody)
	}
	cleanedBytes, err := os.ReadFile(srcPath)
	if err != nil {
		t.Fatal(err)
	}
	cleaned := string(cleanedBytes)
	if strings.Contains(cleaned, "unused") || strings.Contains(cleaned, `"fmt"`) || strings.Contains(cleaned, `"os"`) {
		t.Fatalf("go_cleanup did not clean file:\n%s", cleaned)
	}

	// edit_file replaces one exact match and rejects non-unique or missing matches.
	editBody := call(t, server, "edit_file", `{"path":"demo/calc.go","old_text":"return a + b","new_text":"sum := a + b\n\treturn sum"}`)
	if editBody["success"] != true {
		t.Fatalf("edit_file failed: %v", editBody)
	}
	if missing := call(t, server, "edit_file", `{"path":"demo/calc.go","old_text":"does not exist","new_text":"x"}`); missing["error"] != mcpproto.ErrorInvalidArguments {
		t.Fatalf("expected missing old_text error, got %v", missing)
	}

	// go_outline reports functions and line counts.
	outlineBody := call(t, server, "go_outline", `{"path":"demo"}`)
	if outlineBody["success"] != true || !strings.Contains(outlineBody["output"].(string), "func Add") {
		t.Fatalf("unexpected go_outline output: %v", outlineBody)
	}

	// go_cleanup on a directory cleans writable .go files and skips read-only (frozen) tests.
	frozenPath := filepath.Join(workspace, "demo", "frozen_test.go")
	mustWrite(t, frozenPath, "package demo\nimport \"testing\"\nfunc TestFrozen(t *testing.T){t.Helper()}\n")
	if err := os.Chmod(frozenPath, 0o444); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(frozenPath, 0o600)
	dirClean := call(t, server, "go_cleanup", `{"path":"demo"}`)
	if dirClean["success"] != true {
		t.Fatalf("directory go_cleanup failed: %v", dirClean)
	}
	if strings.Contains(dirClean["output"].(string), "frozen_test.go") {
		t.Fatalf("directory go_cleanup should skip read-only frozen files: %v", dirClean)
	}
}

func mustWrite(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

func mustMkdir(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(path, 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", path, err)
	}
}
