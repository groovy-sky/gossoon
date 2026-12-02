package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRunInferValidatesAndRepairsContract(t *testing.T) {
	repoRoot := filepath.Clean(filepath.Join("..", ".."))
	dir := t.TempDir()
	taskPath := filepath.Join(dir, "task.json")
	outPath := filepath.Join(dir, "contract.json")

	taskJSON := `{
  "task_id": "fixture-greeter",
  "requirements": ["Return a greeting."],
  "source_revision": "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
}`
	if err := os.WriteFile(taskPath, []byte(taskJSON), 0o600); err != nil {
		t.Fatal(err)
	}

	invalidContract := `{
  "schema_version": 1,
  "task_id": "fixture-greeter",
  "requirements": [{"id": "R1", "text": "Return a greeting."}],
  "acceptance_tests": [{"id": "T1", "command_id": "go-test", "requirement_ids": ["R1"], "step": 1, "baseline": "fail"}],
  "test_files": [{"path": "test_files/go_test_greeter.go", "content": "[placeholder]", "command_id": "go-test", "step": 1}],
  "steps": [{"id": 1, "summary": "Implement", "editable_paths": ["workspace/fixture"], "check_ids": ["go-test"]}]
}`
	validContract := `{
  "schema_version": 1,
  "task_id": "fixture-greeter",
  "requirements": [{"id": "R1", "text": "Return a greeting."}],
  "acceptance_tests": [{"id": "T1", "command_id": "go-test", "requirement_ids": ["R1"], "step": 1, "baseline": "fail"}],
  "test_files": [{"path": "workspace/fixture/greeter_test.go", "content": "package fixture\n", "command_id": "go-test", "step": 1}],
  "steps": [{"id": 1, "summary": "Implement", "editable_paths": ["workspace/fixture"], "check_ids": ["go-test"]}]
}`

	calls := 0
	var secondUserPrompt string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/apply-template":
			_ = json.NewEncoder(w).Encode(map[string]any{"prompt": "rendered"})
			return
		case "/tokenize":
			_ = json.NewEncoder(w).Encode(map[string]any{"tokens": []int{1, 2, 3}})
			return
		case "/v1/chat/completions":
			calls++
			var req struct {
				Messages []struct {
					Role    string `json:"role"`
					Content string `json:"content"`
				} `json:"messages"`
			}
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				t.Errorf("decode completion request: %v", err)
			}
			if calls == 2 && len(req.Messages) >= 2 {
				secondUserPrompt = req.Messages[1].Content
			}
			content := invalidContract
			if calls >= 2 {
				content = validContract
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"choices": []any{map[string]any{
					"message":       map[string]any{"role": "assistant", "content": content},
					"finish_reason": "stop",
				}},
				"usage": map[string]any{"prompt_tokens": 10, "completion_tokens": 20},
			})
			return
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	err := runInfer([]string{
		"--root", repoRoot,
		"--endpoint", server.URL,
		"--role", "planner",
		"--prompt", filepath.Join(repoRoot, "prompts", "planner.txt"),
		"--task", taskPath,
		"--input", taskPath,
		"--schema", filepath.Join(repoRoot, "schemas", "contract.schema.json"),
		"--kind", "contract",
		"--out", outPath,
		"--max-attempts", "3",
	})
	if err != nil {
		t.Fatalf("runInfer should succeed after repair retry: %v", err)
	}
	if calls != 2 {
		t.Fatalf("expected 2 completion calls, got %d", calls)
	}
	if !strings.Contains(secondUserPrompt, "test_files/go_test_greeter.go") {
		t.Errorf("expected repair feedback to include invalid path error, got: %s", secondUserPrompt)
	}
	data, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatalf("read output contract: %v", err)
	}
	if !strings.Contains(string(data), "workspace/fixture/greeter_test.go") {
		t.Errorf("unexpected output contract: %s", data)
	}
}

func TestRunInferRejectsPersistentlyInvalidContract(t *testing.T) {
	repoRoot := filepath.Clean(filepath.Join("..", ".."))
	dir := t.TempDir()
	taskPath := filepath.Join(dir, "task.json")
	outPath := filepath.Join(dir, "contract.json")

	taskJSON := `{
  "task_id": "fixture-greeter",
  "requirements": ["Return a greeting."],
  "source_revision": "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
}`
	if err := os.WriteFile(taskPath, []byte(taskJSON), 0o600); err != nil {
		t.Fatal(err)
	}

	invalidContract := `{
  "schema_version": 1,
  "task_id": "fixture-greeter",
  "requirements": [{"id": "R1", "text": "Return a greeting."}],
  "acceptance_tests": [{"id": "T1", "command_id": "go-test", "requirement_ids": ["R1"], "step": 1, "baseline": "fail"}],
  "test_files": [{"path": "test_files/go_test_greeter.go", "content": "[placeholder]", "command_id": "go-test", "step": 1}],
  "steps": [{"id": 1, "summary": "Implement", "editable_paths": ["workspace/fixture"], "check_ids": ["go-test"]}]
}`

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/apply-template":
			_ = json.NewEncoder(w).Encode(map[string]any{"prompt": "rendered"})
		case "/tokenize":
			_ = json.NewEncoder(w).Encode(map[string]any{"tokens": []int{1, 2, 3}})
		case "/v1/chat/completions":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"choices": []any{map[string]any{
					"message":       map[string]any{"role": "assistant", "content": invalidContract},
					"finish_reason": "stop",
				}},
				"usage": map[string]any{"prompt_tokens": 10, "completion_tokens": 20},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	err := runInfer([]string{
		"--root", repoRoot,
		"--endpoint", server.URL,
		"--role", "planner",
		"--prompt", filepath.Join(repoRoot, "prompts", "planner.txt"),
		"--input", taskPath,
		"--schema", filepath.Join(repoRoot, "schemas", "contract.schema.json"),
		"--kind", "contract",
		"--out", outPath,
		"--max-attempts", "2",
	})
	if err == nil {
		t.Fatal("expected persistently invalid contract to fail")
	}
	if _, statErr := os.Stat(outPath); !os.IsNotExist(statErr) {
		t.Fatalf("invalid contract must not be written to output path: %v", statErr)
	}
}

func TestRunInferSpecializesSchemaAndNormalizesContract(t *testing.T) {
	repoRoot := filepath.Clean(filepath.Join("..", ".."))
	dir := t.TempDir()
	taskPath := filepath.Join(dir, "task.json")
	outPath := filepath.Join(dir, "contract.json")

	taskJSON := `{
  "task_id": "golang-cli-tetris",
  "requirements": ["First requirement.", "Second requirement."],
  "source_revision": "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
}`
	if err := os.WriteFile(taskPath, []byte(taskJSON), 0o600); err != nil {
		t.Fatal(err)
	}

	// Simulate model punctuation drift + double-escaped Go newlines in test_files.
	modelOutput := `{
  "schema_version": 1,
  "task_id": "golang-cli-tetris",
  "requirements": [
    {"id": "R1", "text": "First requirement,"},
    {"id": "R2", "text": "Second requirement,"}
  ],
  "acceptance_tests": [
    {"id": "T1", "command_id": "go-test", "requirement_ids": ["R1", "R2"], "step": 1, "baseline": "fail"}
  ],
  "test_files": [
    {"path": "workspace/tetris/game_test.go", "content": "package tetris\\n\\nimport \"testing\"\\n\\nfunc TestGame(t *testing.T) {}\\n", "command_id": "go-test", "step": 1}
  ],
  "steps": [
    {"id": 1, "summary": "Implement", "editable_paths": ["workspace/tetris"], "check_ids": ["go-test"]}
  ]
}`

	var sentSchema map[string]any
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/apply-template":
			_ = json.NewEncoder(w).Encode(map[string]any{"prompt": "rendered"})
		case "/tokenize":
			_ = json.NewEncoder(w).Encode(map[string]any{"tokens": []int{1, 2, 3}})
		case "/v1/chat/completions":
			calls++
			var req struct {
				ResponseFormat struct {
					JSONSchema struct {
						Schema map[string]any `json:"schema"`
					} `json:"json_schema"`
				} `json:"response_format"`
			}
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				t.Errorf("decode completion request: %v", err)
			}
			sentSchema = req.ResponseFormat.JSONSchema.Schema
			_ = json.NewEncoder(w).Encode(map[string]any{
				"choices": []any{map[string]any{
					"message":       map[string]any{"role": "assistant", "content": modelOutput},
					"finish_reason": "stop",
				}},
				"usage": map[string]any{"prompt_tokens": 10, "completion_tokens": 20},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	err := runInfer([]string{
		"--root", repoRoot,
		"--endpoint", server.URL,
		"--role", "planner",
		"--prompt", filepath.Join(repoRoot, "prompts", "planner.txt"),
		"--task", taskPath,
		"--input", taskPath,
		"--schema", filepath.Join(repoRoot, "schemas", "contract.schema.json"),
		"--kind", "contract",
		"--out", outPath,
	})
	if err != nil {
		t.Fatalf("runInfer should normalize punctuation drift and double-escaped Go on first attempt: %v", err)
	}
	if calls != 1 {
		t.Fatalf("expected 1 inference call, got %d", calls)
	}
	props := sentSchema["properties"].(map[string]any)
	reqs := props["requirements"].(map[string]any)
	if reqs["minItems"] != float64(2) || reqs["maxItems"] != float64(2) {
		t.Errorf("expected specialized schema to enforce minItems=maxItems=2, got %v/%v", reqs["minItems"], reqs["maxItems"])
	}
	if err := runValidateContract([]string{"--task", taskPath, "--contract", outPath}); err != nil {
		t.Fatalf("written contract failed validate-contract: %v", err)
	}
}
