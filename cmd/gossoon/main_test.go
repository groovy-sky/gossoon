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
	if !strings.Contains(secondUserPrompt, "task_id: fixture-greeter") || !strings.Contains(secondUserPrompt, "- R1: Return a greeting.") {
		t.Errorf("expected normalized plain-text task prompt, got: %s", secondUserPrompt)
	}
	if strings.Contains(secondUserPrompt, "source_revision") {
		t.Errorf("expected source_revision to be filtered out of LLM prompt, got: %s", secondUserPrompt)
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

func TestRunInferPlannerHydratesWorkspaceTestFileAndDoerSynthesizesWorkspaceEdits(t *testing.T) {
	repoRoot := filepath.Clean(filepath.Join("..", ".."))
	dir := t.TempDir()
	baseRev := strings.Repeat("a", 40)

	// 1. Planner writes valid Go test directly to workspace in-process via coreutils_write_file, then returns contract.
	plannerWorkspace := filepath.Join(dir, "planner-workspace")
	if err := os.MkdirAll(filepath.Join(plannerWorkspace, "greeter"), 0o755); err != nil {
		t.Fatal(err)
	}
	validTestSrc := "package greeter\n\nimport \"testing\"\n\nfunc TestGreet(t *testing.T) {}\n"
	taskPath := filepath.Join(dir, "task.json")
	contractOut := filepath.Join(dir, "contract.json")
	if err := os.WriteFile(taskPath, []byte(`{"task_id":"fixture-greeter","requirements":["Return a greeting."],"source_revision":"`+baseRev+`"}`), 0o600); err != nil {
		t.Fatal(err)
	}

	plannerCalls := 0
	var plannerToolCount int
	plannerServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/tools":
			t.Errorf("in-process MCP mode must not call remote /tools endpoint")
			http.Error(w, "unexpected remote /tools call", http.StatusInternalServerError)
		case r.URL.Path == "/apply-template":
			_ = json.NewEncoder(w).Encode(map[string]any{"prompt": "rendered"})
		case r.URL.Path == "/tokenize":
			_ = json.NewEncoder(w).Encode(map[string]any{"tokens": []int{1, 2, 3}})
		case r.URL.Path == "/v1/chat/completions":
			plannerCalls++
			var req struct {
				Tools []any `json:"tools"`
			}
			_ = json.NewDecoder(r.Body).Decode(&req)
			if plannerCalls == 1 {
				plannerToolCount = len(req.Tools)
				argsJSON, _ := json.Marshal(map[string]any{
					"path":      "greeter/greeter_test.go",
					"content":   validTestSrc,
					"overwrite": true,
				})
				_ = json.NewEncoder(w).Encode(map[string]any{
					"choices": []any{map[string]any{
						"finish_reason": "tool_calls",
						"message": map[string]any{
							"role": "assistant",
							"tool_calls": []any{map[string]any{
								"id":       "call_1",
								"type":     "function",
								"function": map[string]any{"name": "coreutils_write_file", "arguments": string(argsJSON)},
							}},
						},
					}},
					"usage": map[string]any{"prompt_tokens": 100, "completion_tokens": 20},
				})
				return
			}
			if plannerCalls == 2 {
				_ = json.NewEncoder(w).Encode(map[string]any{
					"choices": []any{map[string]any{
						"finish_reason": "stop",
						"message":       map[string]any{"role": "assistant", "content": "Wrote test file."},
					}},
					"usage": map[string]any{"prompt_tokens": 140, "completion_tokens": 10},
				})
				return
			}
			// Final structured contract has broken Go in JSON; should hydrate from workspace disk file written in-process.
			_ = json.NewEncoder(w).Encode(map[string]any{
				"choices": []any{map[string]any{
					"finish_reason": "stop",
					"message": map[string]any{
						"role": "assistant",
						"content": `{
  "schema_version": 1,
  "task_id": "fixture-greeter",
  "requirements": [{"id": "R1", "text": "Return a greeting."}],
  "acceptance_tests": [{"id": "T1", "command_id": "go-test", "requirement_ids": ["R1"], "step": 1, "baseline": "fail"}],
  "test_files": [{"path": "workspace/greeter/greeter_test.go", "content": "invalid go", "command_id": "go-test", "step": 1}],
  "steps": [{"id": 1, "summary": "Implement", "editable_paths": ["workspace/greeter"], "check_ids": ["go-test"]}]
}`,
					},
				}},
				"usage": map[string]any{"prompt_tokens": 10, "completion_tokens": 20},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer plannerServer.Close()

	if err := runInfer([]string{
		"--root", repoRoot,
		"--endpoint", plannerServer.URL,
		"--role", "planner",
		"--prompt", filepath.Join(repoRoot, "prompts", "planner.txt"),
		"--task", taskPath,
		"--input", taskPath,
		"--schema", filepath.Join(repoRoot, "schemas", "contract.schema.json"),
		"--use-mcp-tools",
		"--workspace-dir", plannerWorkspace,
		"--kind", "contract",
		"--out", contractOut,
	}); err != nil {
		t.Fatalf("planner runInfer failed: %v", err)
	}
	if plannerToolCount != 6 {
		t.Fatalf("expected compact planner tool set of 6 tools, got %d", plannerToolCount)
	}

	// 2. Doer writes implementation in-process via coreutils_write_file and returns empty edits; runInfer synthesizes edits.
	baseWorkspace := filepath.Join(dir, "base-workspace")
	doerWorkspace := filepath.Join(dir, "doer-workspace")
	if err := os.MkdirAll(filepath.Join(baseWorkspace, "greeter"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(doerWorkspace, "greeter"), 0o755); err != nil {
		t.Fatal(err)
	}
	// Pre-materialized frozen test file (must be excluded from synthesized edits).
	if err := os.WriteFile(filepath.Join(doerWorkspace, "greeter", "greeter_test.go"), []byte(validTestSrc), 0o444); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(baseWorkspace, "greeter", "existing.go"), []byte("package greeter\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(doerWorkspace, "greeter", "existing.go"), []byte("package greeter\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	doerInput := filepath.Join(dir, "doer-input.json")
	proposalOut := filepath.Join(dir, "proposal.json")
	if err := os.WriteFile(doerInput, []byte(`{"assigned_step":1}`), 0o600); err != nil {
		t.Fatal(err)
	}

	doerCalls := 0
	var doerToolCount int
	doerServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/tools":
			t.Errorf("in-process MCP mode must not call remote /tools endpoint")
			http.Error(w, "unexpected remote /tools call", http.StatusInternalServerError)
		case r.URL.Path == "/apply-template":
			_ = json.NewEncoder(w).Encode(map[string]any{"prompt": "rendered"})
		case r.URL.Path == "/tokenize":
			_ = json.NewEncoder(w).Encode(map[string]any{"tokens": []int{1, 2, 3}})
		case r.URL.Path == "/v1/chat/completions":
			doerCalls++
			var req struct {
				Tools []any `json:"tools"`
			}
			_ = json.NewDecoder(r.Body).Decode(&req)
			if doerCalls == 1 {
				doerToolCount = len(req.Tools)
				newArgs, _ := json.Marshal(map[string]any{
					"path":    "greeter/greeter.go",
					"content": "package greeter\n\nfunc Greet() string { return \"hello\" }\n",
				})
				modArgs, _ := json.Marshal(map[string]any{
					"path":      "greeter/existing.go",
					"content":   "package greeter\n\nfunc Hello() string { return \"hi\" }\n",
					"overwrite": true,
				})
				_ = json.NewEncoder(w).Encode(map[string]any{
					"choices": []any{map[string]any{
						"finish_reason": "tool_calls",
						"message": map[string]any{
							"role": "assistant",
							"tool_calls": []any{
								map[string]any{"id": "call_1", "type": "function", "function": map[string]any{"name": "coreutils_write_file", "arguments": string(newArgs)}},
								map[string]any{"id": "call_2", "type": "function", "function": map[string]any{"name": "coreutils_write_file", "arguments": string(modArgs)}},
							},
						},
					}},
					"usage": map[string]any{"prompt_tokens": 100, "completion_tokens": 20},
				})
				return
			}
			if doerCalls == 2 {
				_ = json.NewEncoder(w).Encode(map[string]any{
					"choices": []any{map[string]any{
						"finish_reason": "stop",
						"message":       map[string]any{"role": "assistant", "content": "Wrote implementation files."},
					}},
					"usage": map[string]any{"prompt_tokens": 150, "completion_tokens": 10},
				})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"choices": []any{map[string]any{
					"finish_reason": "stop",
					"message": map[string]any{
						"role":    "assistant",
						"content": `{"status":"ready_for_verification","summary":"implemented greeter","edits":[],"check_ids":["go-test"]}`,
					},
				}},
				"usage": map[string]any{"prompt_tokens": 10, "completion_tokens": 20},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer doerServer.Close()

	if err := runInfer([]string{
		"--root", repoRoot,
		"--endpoint", doerServer.URL,
		"--role", "executor",
		"--prompt", filepath.Join(repoRoot, "prompts", "doer.txt"),
		"--input", doerInput,
		"--contract", contractOut,
		"--schema", filepath.Join(repoRoot, "schemas", "doer-result.schema.json"),
		"--use-mcp-tools",
		"--workspace-dir", doerWorkspace,
		"--base-workspace-dir", baseWorkspace,
		"--base-revision", baseRev,
		"--kind", "doer-result",
		"--out", proposalOut,
	}); err != nil {
		t.Fatalf("doer runInfer failed: %v", err)
	}
	if doerToolCount != 7 {
		t.Fatalf("expected compact executor tool set of 7 tools, got %d", doerToolCount)
	}

	// Verify synthesized proposal applies cleanly via trusted apply-proposal.
	candidateRoot := filepath.Join(dir, "candidate")
	if err := os.MkdirAll(filepath.Join(candidateRoot, "workspace", "greeter"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(candidateRoot, "workspace", "greeter", "existing.go"), []byte("package greeter\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := runApplyProposal([]string{
		"--root", candidateRoot,
		"--control-root", repoRoot,
		"--proposal", proposalOut,
		"--task", taskPath,
		"--contract", contractOut,
		"--step", "1",
		"--expected-revision", baseRev,
		"--actual-revision", baseRev,
	}); err != nil {
		t.Fatalf("runApplyProposal failed on synthesized workspace edits: %v", err)
	}
	gotNew, err := os.ReadFile(filepath.Join(candidateRoot, "workspace", "greeter", "greeter.go"))
	if err != nil || !strings.Contains(string(gotNew), "func Greet()") {
		t.Fatalf("expected synthesized new file greeter.go, got %q err=%v", gotNew, err)
	}
	gotMod, err := os.ReadFile(filepath.Join(candidateRoot, "workspace", "greeter", "existing.go"))
	if err != nil || !strings.Contains(string(gotMod), "func Hello()") {
		t.Fatalf("expected synthesized modified file existing.go, got %q err=%v", gotMod, err)
	}
}
