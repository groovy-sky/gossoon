package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/groovy-sky/gossoon/internal/config"
	"github.com/groovy-sky/gossoon/internal/inference"
)

type localEvalVerifier struct{}

func (localEvalVerifier) RunGoTestJSON(ctx context.Context, dir string) (evalCheckOutcome, error) {
	cmd := exec.CommandContext(ctx, "go", "test", "-json", "-count=1", "./...")
	cmd.Dir = dir
	out, _ := cmd.CombinedOutput()
	return parseGoTestJSON(out), nil
}

func (localEvalVerifier) RunGoVet(ctx context.Context, dir string) (bool, string, error) {
	cmd := exec.CommandContext(ctx, "go", "vet", "./...")
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	text := strings.TrimSpace(string(out))
	return err == nil && text == "", text, nil
}

func TestParseGoTestJSONLeafCounting(t *testing.T) {
	raw := strings.Join([]string{
		`{"Action":"run","Package":"eval/stack","Test":"TestStack"}`,
		`{"Action":"run","Package":"eval/stack","Test":"TestStack/a"}`,
		`{"Action":"pass","Package":"eval/stack","Test":"TestStack/a"}`,
		`{"Action":"run","Package":"eval/stack","Test":"TestStack/b"}`,
		`{"Action":"output","Package":"eval/stack","Test":"TestStack/b","Output":"    stack_test.go:10: boom\n"}`,
		`{"Action":"fail","Package":"eval/stack","Test":"TestStack/b"}`,
		`{"Action":"fail","Package":"eval/stack","Test":"TestStack"}`,
		`{"Action":"fail","Package":"eval/stack"}`,
	}, "\n")
	got := parseGoTestJSON([]byte(raw))
	if !got.Compiled {
		t.Fatal("expected Compiled=true")
	}
	if got.Passed != 1 || got.Total != 2 {
		t.Fatalf("Passed/Total = %d/%d, want 1/2", got.Passed, got.Total)
	}
	if got.AllPass {
		t.Fatal("expected AllPass=false")
	}
	if !strings.Contains(got.Output, "boom") {
		t.Fatalf("expected failure output to contain 'boom', got %q", got.Output)
	}
}

func TestParseGoTestJSONCompileFailure(t *testing.T) {
	raw := strings.Join([]string{
		`{"Action":"build-output","Package":"eval/stack","Output":"./stack.go:5:1: syntax error\n"}`,
		`{"Action":"build-fail","Package":"eval/stack"}`,
		`{"Action":"fail","Package":"eval/stack","FailedBuild":"eval/stack"}`,
	}, "\n")
	got := parseGoTestJSON([]byte(raw))
	if got.Compiled {
		t.Fatal("expected Compiled=false")
	}
	if got.AllPass {
		t.Fatal("expected AllPass=false")
	}
	if !strings.Contains(got.Output, "syntax error") {
		t.Fatalf("expected syntax error in output, got %q", got.Output)
	}
}

func TestExecuteEvalRetryThinkingSeedAndHiddenIsolation(t *testing.T) {
	repoRoot, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	solutionBytes, err := os.ReadFile(filepath.Join(repoRoot, "eval", "tasks", "stack", "solution", "stack.go"))
	if err != nil {
		t.Fatal(err)
	}

	var calls int
	var seenSeeds []int
	var seenThinking []bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/apply-template":
			_ = json.NewEncoder(w).Encode(map[string]any{"prompt": "rendered"})
		case "/tokenize":
			_ = json.NewEncoder(w).Encode(map[string]any{"tokens": []int{1, 2, 3}})
		case "/v1/chat/completions":
			calls++
			var body struct {
				Seed               *int                   `json:"seed"`
				Messages           []inference.Message    `json:"messages"`
				ChatTemplateKwargs map[string]interface{} `json:"chat_template_kwargs"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Errorf("decode request: %v", err)
			}
			if body.Seed != nil {
				seenSeeds = append(seenSeeds, *body.Seed)
			}
			if think, ok := body.ChatTemplateKwargs["enable_thinking"].(bool); ok {
				seenThinking = append(seenThinking, think)
			}
			for _, m := range body.Messages {
				if strings.Contains(m.Content, "TestStackHidden") {
					t.Errorf("hidden_test.go leaked into prompt!")
				}
			}

			var content string
			if calls == 1 {
				// Attempt 1: buggy implementation that compiles but fails examples_test.go
				content = "### stack.go\n```go\npackage stack\n\ntype Stack[T any] struct{}\nfunc New[T any]() *Stack[T] { return &Stack[T]{} }\nfunc (s *Stack[T]) Push(v T) {}\nfunc (s *Stack[T]) Pop() (T, bool) { var z T; return z, false }\nfunc (s *Stack[T]) Peek() (T, bool) { var z T; return z, false }\nfunc (s *Stack[T]) Len() int { return 999 }\nfunc (s *Stack[T]) Clear() {}\n```\n"
			} else {
				// Attempt 2: working solution
				content = "### stack.go\n```go\n" + string(solutionBytes) + "```\n"
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"choices": []any{map[string]any{
					"message":       map[string]any{"role": "assistant", "content": content},
					"finish_reason": "stop",
				}},
				"usage": map[string]any{"prompt_tokens": 50, "completion_tokens": 120, "total_tokens": 170},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	outDir := t.TempDir()
	outPath := filepath.Join(outDir, "results.jsonl")
	cfg := evalConfig{
		ID:          "test-cfg",
		Model:       "q35-9b-q4",
		MaxAttempts: 3,
		Profile: config.Profile{
			Temperature:     0.3,
			TopP:            0.9,
			TopK:            20,
			RepeatPenalty:   1.1,
			MaxOutputTokens: 2048,
			ContextTokens:   16384,
			EnableThinking:  false,
			RetryThinking:   true,
			TimeoutSeconds:  30,
		},
	}

	err = executeEval(context.Background(), evalRunOptions{
		cfg:         cfg,
		tasksDir:    filepath.Join(repoRoot, "eval", "tasks"),
		taskIDs:     []string{"stack"},
		samples:     1,
		seedBase:    7,
		outPath:     outPath,
		imageDigest: "sha256:testdigest",
		cpuModel:    "test-cpu",
		client: inference.Client{
			Endpoint:     server.URL,
			MaxInput:     256 << 10,
			MaxOutput:    256 << 10,
			SafetyTokens: 64,
		},
		verifier: localEvalVerifier{},
	})
	if err != nil {
		t.Fatalf("executeEval failed: %v", err)
	}

	if calls != 2 {
		t.Fatalf("model calls = %d, want 2", calls)
	}
	if len(seenSeeds) != 2 || seenSeeds[0] != 7 || seenSeeds[1] != 7 {
		t.Fatalf("seenSeeds = %v, want [7 7]", seenSeeds)
	}
	if len(seenThinking) != 2 || seenThinking[0] || !seenThinking[1] {
		t.Fatalf("seenThinking = %v, want [false true]", seenThinking)
	}

	data, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatal(err)
	}
	var got evalSampleResult
	if err := json.Unmarshal(bytes.TrimSpace(data), &got); err != nil {
		t.Fatalf("unmarshal jsonl: %v", err)
	}
	if got.Config != "test-cfg" || got.Task != "stack" || got.Sample != 1 || got.Seed != 7 {
		t.Fatalf("unexpected metadata: %+v", got)
	}
	if got.Attempts != 2 || !got.Compiled || !got.VetClean {
		t.Fatalf("unexpected status: %+v", got)
	}
	if got.HiddenTotal == 0 || got.HiddenPassed != got.HiddenTotal {
		t.Fatalf("hidden = %d/%d, want all passed", got.HiddenPassed, got.HiddenTotal)
	}
	if got.OutputTokens != 240 || got.FinishReason != "stop" || got.ImageDigest != "sha256:testdigest" {
		t.Fatalf("unexpected stats: %+v", got)
	}

	if len(got.AttemptLog) != 2 || got.AttemptLog[0].ExamplesPassed || !got.AttemptLog[1].ExamplesPassed {
		t.Fatalf("attempt log = %+v, want a failed then a passed attempt", got.AttemptLog)
	}
	if _, err := os.Stat(filepath.Join(outDir, "transcripts", "stack", "sample-01", "final", "stack.go")); err != nil {
		t.Errorf("final code not kept: %v", err)
	}

	// Verify transcripts were saved as artifacts.
	for _, name := range []string{"001-prompt.txt", "001-reply.txt", "002-prompt.txt", "002-reply.txt"} {
		p := filepath.Join(outDir, "transcripts", "stack", "sample-01", "model", name)
		if _, err := os.Stat(p); err != nil {
			t.Errorf("missing transcript %s: %v", p, err)
		}
	}
}

func TestRunEvalReport(t *testing.T) {
	dir := t.TempDir()
	sub := filepath.Join(dir, "eval-cfg-a-0")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	lines := []evalSampleResult{
		{Config: "cfg-a", Task: "stack", Sample: 1, Attempts: 1, Compiled: true, VetClean: true, HiddenPassed: 6, HiddenTotal: 6, OutputTokens: 100, Seconds: 60, ControllerRepairs: 1},
		{Config: "cfg-a", Task: "roman", Sample: 1, Attempts: 2, Compiled: true, VetClean: true, HiddenPassed: 10, HiddenTotal: 10, OutputTokens: 300, Seconds: 180, ControllerRepairs: 2},
		{Config: "cfg-a", Task: "rpn", Sample: 1, Attempts: 3, Compiled: false, VetClean: false, HiddenPassed: 0, HiddenTotal: 4, OutputTokens: 200, Seconds: 120, ControllerRepairs: 0,
			AttemptLog: []evalAttempt{{FinishReason: "length"}, {FinishReason: "stop"}, {FinishReason: "timeout"}}},
	}
	var buf bytes.Buffer
	for _, l := range lines {
		b, _ := json.Marshal(l)
		buf.Write(b)
		buf.WriteByte('\n')
	}
	if err := os.WriteFile(filepath.Join(sub, "results.jsonl"), buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}

	var out bytes.Buffer
	if err := runEvalReport([]string{dir}, &out); err != nil {
		t.Fatalf("runEvalReport failed: %v", err)
	}
	report := out.String()
	for _, want := range []string{
		"| cfg-a | 3 | 33.3% | 66.7% | 66.7% | 66.7% | 80.0% | 3.00 | 200 | 3 | 2 |",
		"### Per-Task pass@N",
		"| cfg-a | 1/1 | 0/1 | 1/1 |",
	} {
		if !strings.Contains(report, want) {
			t.Errorf("report missing %q:\n%s", want, report)
		}
	}
}

func TestEvalModelsAndConfigsValid(t *testing.T) {
	repoRoot, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	var models map[string]struct {
		Repository         string `json:"repository"`
		Revision           string `json:"revision"`
		Filename           string `json:"filename"`
		SHA256             string `json:"sha256"`
		Size               int64  `json:"size"`
		ChatTemplateSHA256 string `json:"chat_template_sha256"`
	}
	if err := config.DecodeFile(filepath.Join(repoRoot, "eval", "models.json"), &models); err != nil {
		t.Fatalf("decode eval/models.json: %v", err)
	}
	if len(models) == 0 {
		t.Fatal("eval/models.json is empty")
	}
	for id, m := range models {
		if m.Repository == "" || len(m.Revision) != 40 || m.Filename == "" || len(m.SHA256) != 64 || m.Size <= 0 || len(m.ChatTemplateSHA256) != 64 {
			t.Errorf("model %q has incomplete metadata: %+v", id, m)
		}
	}

	entries, err := os.ReadDir(filepath.Join(repoRoot, "eval", "configs"))
	if err != nil {
		t.Fatalf("read eval/configs: %v", err)
	}
	if len(entries) == 0 {
		t.Fatal("no eval configs found")
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		var cfg evalConfig
		if err := config.DecodeFile(filepath.Join(repoRoot, "eval", "configs", e.Name()), &cfg); err != nil {
			t.Errorf("decode %s: %v", e.Name(), err)
			continue
		}
		if err := cfg.validate(); err != nil {
			t.Errorf("validate %s: %v", e.Name(), err)
		}
		wantID := strings.TrimSuffix(e.Name(), ".json")
		if cfg.ID != wantID {
			t.Errorf("%s: id=%q, want %q", e.Name(), cfg.ID, wantID)
		}
		if _, ok := models[cfg.Model]; !ok {
			t.Errorf("%s: unknown model %q", e.Name(), cfg.Model)
		}
	}
}
