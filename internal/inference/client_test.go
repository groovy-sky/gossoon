package inference

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/groovy-sky/gossoon/internal/config"
)

func TestCompleteStructuredRejectsTruncation(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/apply-template":
			_ = json.NewEncoder(w).Encode(map[string]any{"prompt": "rendered"})
			return
		case "/tokenize":
			_ = json.NewEncoder(w).Encode(map[string]any{"tokens": []int{1, 2}})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"id": "completion-id", "object": "chat.completion", "created": 1, "model": "nemotron",
			"choices": []any{map[string]any{
				"message":       map[string]any{"role": "assistant", "content": `{"value":"x"}`},
				"finish_reason": "length",
			}},
			"usage": map[string]any{},
		})
	}))
	defer server.Close()
	client := Client{Endpoint: server.URL, MaxInput: 1000, MaxOutput: 1000, SafetyTokens: 64}
	var result struct {
		Value string `json:"value"`
	}
	profile := config.Profile{MaxOutputTokens: 100, ContextTokens: 1000, TimeoutSeconds: 1, RepeatPenalty: 1}
	_, err := client.CompleteStructured(context.Background(), profile, "system", []byte(`{}`), []byte(`{"type":"object"}`), &result)
	if err == nil {
		t.Fatal("expected truncation to fail")
	}
}

func TestCompleteStructuredRejectsUnknownResultField(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/apply-template":
			_ = json.NewEncoder(w).Encode(map[string]any{"prompt": "rendered"})
			return
		case "/tokenize":
			_ = json.NewEncoder(w).Encode(map[string]any{"tokens": []int{1, 2}})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []any{map[string]any{
				"message":       map[string]any{"role": "assistant", "content": `{"value":"x","extra":true}`},
				"finish_reason": "stop",
			}},
			"usage": map[string]any{"prompt_tokens": 10},
		})
	}))
	defer server.Close()
	client := Client{Endpoint: server.URL, MaxInput: 1000, MaxOutput: 1000, SafetyTokens: 64}
	var result struct {
		Value string `json:"value"`
	}
	profile := config.Profile{MaxOutputTokens: 100, ContextTokens: 1000, TimeoutSeconds: 1, RepeatPenalty: 1}
	_, err := client.CompleteStructured(context.Background(), profile, "system", []byte(`{}`), []byte(`{"type":"object"}`), &result)
	if err == nil {
		t.Fatal("expected unknown result field to fail")
	}
}

func TestCountChatTokensUsesRenderedPrompt(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/apply-template":
			_ = json.NewEncoder(w).Encode(map[string]any{"prompt": "<rendered>"})
		case "/tokenize":
			_ = json.NewEncoder(w).Encode(map[string]any{"tokens": []int{1, 2, 3}})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	client := Client{Endpoint: server.URL, MaxInput: 1000}
	count, err := client.CountChatTokens(context.Background(), []Message{{Role: "user", Content: "hello"}})
	if err != nil {
		t.Fatal(err)
	}
	if count != 3 {
		t.Fatalf("count = %d", count)
	}
}

func TestRunToolLoopDiscoversAndExecutesCoreutilsTools(t *testing.T) {
	toolExecuted := false
	turn := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/tools":
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{
					"tool": "coreutils_ls",
					"definition": map[string]any{
						"type": "function",
						"function": map[string]any{
							"name":        "coreutils_ls",
							"description": "List directory",
							"parameters":  map[string]any{"type": "object", "properties": map[string]any{}},
						},
					},
				},
				{
					"tool": "unrelated_tool",
					"definition": map[string]any{
						"type": "function",
						"function": map[string]any{
							"name": "unrelated_tool",
						},
					},
				},
			})
		case r.Method == http.MethodPost && r.URL.Path == "/tools":
			var req struct {
				Tool string `json:"tool"`
			}
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				t.Errorf("decode tool exec: %v", err)
			}
			if req.Tool != "coreutils_ls" {
				t.Errorf("unexpected tool call %q", req.Tool)
			}
			toolExecuted = true
			_ = json.NewEncoder(w).Encode(map[string]any{"plain_text_response": `{"success":true,"output":"README.md\n"}`})
		case r.URL.Path == "/apply-template":
			_ = json.NewEncoder(w).Encode(map[string]any{"prompt": "rendered"})
		case r.URL.Path == "/tokenize":
			_ = json.NewEncoder(w).Encode(map[string]any{"tokens": []int{1, 2, 3}})
		case r.URL.Path == "/v1/chat/completions":
			turn++
			if turn == 1 {
				_ = json.NewEncoder(w).Encode(map[string]any{
					"choices": []any{map[string]any{
						"finish_reason": "tool_calls",
						"message": map[string]any{
							"role": "assistant",
							"tool_calls": []any{map[string]any{
								"id":   "call_1",
								"type": "function",
								"function": map[string]any{
									"name":      "coreutils_ls",
									"arguments": `{}`,
								},
							}},
						},
					}},
				})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"choices": []any{map[string]any{
					"finish_reason": "stop",
					"message":       map[string]any{"role": "assistant", "content": "Done inspecting."},
				}},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	client := Client{Endpoint: server.URL, MaxInput: 100000, MaxOutput: 100000, SafetyTokens: 64}
	profile := config.Profile{MaxOutputTokens: 256, ContextTokens: 4096, TimeoutSeconds: 5, RepeatPenalty: 1}
	msgs, calls, err := client.RunToolLoop(context.Background(), profile, []Message{
		{Role: "system", Content: "sys"},
		{Role: "user", Content: "inspect"},
	}, ToolLoopOptions{Prefix: "coreutils_", MaxRounds: 4, MaxToolCalls: 8})
	if err != nil {
		t.Fatalf("RunToolLoop failed: %v", err)
	}
	if !toolExecuted || calls != 1 {
		t.Fatalf("expected 1 tool call executed, got executed=%v calls=%d", toolExecuted, calls)
	}
	if len(msgs) != 5 {
		t.Fatalf("expected 5 conversation messages (sys, user, assistant+tool_call, tool, assistant), got %d", len(msgs))
	}
}

func TestRunToolLoopRespectsMaxTurnTokens(t *testing.T) {
	var seenMaxTokens int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/tools":
			_ = json.NewEncoder(w).Encode([]any{
				map[string]any{
					"tool":        "coreutils_write_file",
					"description": "Write file",
					"parameters":  map[string]any{"type": "object", "properties": map[string]any{}},
				},
			})
		case "/apply-template":
			_ = json.NewEncoder(w).Encode(map[string]any{"prompt": "rendered"})
		case "/tokenize":
			_ = json.NewEncoder(w).Encode(map[string]any{"tokens": []int{1, 2, 3}})
		case "/v1/chat/completions":
			var req Request
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				t.Errorf("decode request: %v", err)
			}
			seenMaxTokens = req.MaxTokens
			_ = json.NewEncoder(w).Encode(map[string]any{
				"choices": []any{map[string]any{
					"finish_reason": "stop",
					"message":       map[string]any{"role": "assistant", "content": "ok"},
				}},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	client := Client{Endpoint: server.URL, MaxInput: 100000, MaxOutput: 100000, SafetyTokens: 64}
	profile := config.Profile{MaxOutputTokens: 4096, ContextTokens: 16384, TimeoutSeconds: 5, RepeatPenalty: 1}
	_, _, err := client.RunToolLoop(context.Background(), profile, []Message{
		{Role: "system", Content: "sys"},
		{Role: "user", Content: "write test"},
	}, ToolLoopOptions{Prefix: "coreutils_", MaxRounds: 1, MaxToolCalls: 1, MaxTurnTokens: 1024})
	if err != nil {
		t.Fatalf("RunToolLoop failed: %v", err)
	}
	if seenMaxTokens != 1024 {
		t.Fatalf("max_tokens = %d, want 1024", seenMaxTokens)
	}
}

func TestFoldHistoryPreservesPrefixAndTailWhileCompactingOlderOutputs(t *testing.T) {
	largeOutput := strings.Repeat("line of old output\n", 30)
	recentOutput := strings.Repeat("recent output\n", 30)
	messages := []Message{
		{Role: "system", Content: "system prompt"},
		{Role: "user", Content: "step assignment"},
		{Role: "assistant", ToolCalls: []ToolCall{{ID: "call_1", Function: ToolCallFunction{Name: "coreutils_cat"}}}},
		{Role: "tool", ToolCallID: "call_1", Content: largeOutput},
		{Role: "user", Content: "The isolated feedback checks did not pass. Fix:\n" + largeOutput},
		{Role: "assistant", ToolCalls: []ToolCall{{ID: "call_2", Function: ToolCallFunction{Name: "coreutils_go_check"}}}},
		{Role: "tool", ToolCallID: "call_2", Content: recentOutput},
	}

	folded := FoldHistory(messages, 2)
	if folded[0].Content != "system prompt" || folded[1].Content != "step assignment" {
		t.Fatalf("prefix was mutated: %+v", folded[:2])
	}
	if !strings.Contains(folded[3].Content, `"folded":true`) || !strings.Contains(folded[3].Content, `"coreutils_cat"`) {
		t.Fatalf("older large tool output was not folded: %q", folded[3].Content)
	}
	if !strings.Contains(folded[4].Content, "folded: prior verification feedback") {
		t.Fatalf("older verification feedback was not folded: %q", folded[4].Content)
	}
	if folded[6].Content != recentOutput {
		t.Fatalf("recent tail tool output should not be folded: %q", folded[6].Content)
	}
}

func TestRunToolLoopRetriesOnceOnTimeoutThenBreaks(t *testing.T) {
	t.Run("retries_once_with_halved_max_tokens_and_recovers", func(t *testing.T) {
		var mu sync.Mutex
		var seenMaxTokens []int
		attempt := 0
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/tools":
				_ = json.NewEncoder(w).Encode([]any{
					map[string]any{"tool": "coreutils_ls", "description": "list", "parameters": map[string]any{"type": "object"}},
				})
			case "/apply-template":
				_ = json.NewEncoder(w).Encode(map[string]any{"prompt": "rendered"})
			case "/tokenize":
				_ = json.NewEncoder(w).Encode(map[string]any{"tokens": []int{1, 2}})
			case "/v1/chat/completions":
				var req Request
				_ = json.NewDecoder(r.Body).Decode(&req)
				mu.Lock()
				attempt++
				cur := attempt
				seenMaxTokens = append(seenMaxTokens, req.MaxTokens)
				mu.Unlock()
				if cur == 1 {
					select {
					case <-time.After(150 * time.Millisecond):
					case <-r.Context().Done():
					}
					return
				}
				_ = json.NewEncoder(w).Encode(map[string]any{
					"choices": []any{map[string]any{
						"finish_reason": "stop",
						"message":       map[string]any{"role": "assistant", "content": "done"},
					}},
				})
			default:
				http.NotFound(w, r)
			}
		}))
		defer server.Close()

		client := Client{
			Endpoint:     server.URL,
			HTTPClient:   &http.Client{Timeout: 50 * time.Millisecond},
			MaxInput:     100000,
			MaxOutput:    100000,
			SafetyTokens: 64,
		}
		profile := config.Profile{MaxOutputTokens: 2048, ContextTokens: 16384, TimeoutSeconds: 1, RepeatPenalty: 1}
		msgs, _, err := client.RunToolLoop(context.Background(), profile, []Message{
			{Role: "system", Content: "sys"},
			{Role: "user", Content: "work"},
		}, ToolLoopOptions{Prefix: "coreutils_", MaxRounds: 2, MaxToolCalls: 2})
		if err != nil {
			t.Fatalf("expected recovery after single timeout, got err=%v", err)
		}
		mu.Lock()
		gotTokens := append([]int(nil), seenMaxTokens...)
		mu.Unlock()
		if len(gotTokens) != 2 || gotTokens[0] != 2048 || gotTokens[1] != 1024 {
			t.Fatalf("seen max_tokens = %v, want [2048 1024]", gotTokens)
		}
		if msgs[len(msgs)-1].Content != "done" {
			t.Fatalf("expected recovered assistant message, got %+v", msgs)
		}
	})

	t.Run("breaks_after_second_timeout_without_error", func(t *testing.T) {
		var mu sync.Mutex
		attempts := 0
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/tools":
				_ = json.NewEncoder(w).Encode([]any{
					map[string]any{"tool": "coreutils_ls", "description": "list", "parameters": map[string]any{"type": "object"}},
				})
			case "/apply-template":
				_ = json.NewEncoder(w).Encode(map[string]any{"prompt": "rendered"})
			case "/tokenize":
				_ = json.NewEncoder(w).Encode(map[string]any{"tokens": []int{1, 2}})
			case "/v1/chat/completions":
				mu.Lock()
				attempts++
				mu.Unlock()
				select {
				case <-time.After(150 * time.Millisecond):
				case <-r.Context().Done():
				}
			default:
				http.NotFound(w, r)
			}
		}))
		defer server.Close()

		client := Client{
			Endpoint:     server.URL,
			HTTPClient:   &http.Client{Timeout: 50 * time.Millisecond},
			MaxInput:     100000,
			MaxOutput:    100000,
			SafetyTokens: 64,
		}
		profile := config.Profile{MaxOutputTokens: 2048, ContextTokens: 16384, TimeoutSeconds: 1, RepeatPenalty: 1}
		_, _, err := client.RunToolLoop(context.Background(), profile, []Message{
			{Role: "system", Content: "sys"},
			{Role: "user", Content: "work"},
		}, ToolLoopOptions{Prefix: "coreutils_", MaxRounds: 3, MaxToolCalls: 2})
		if err != nil {
			t.Fatalf("expected graceful break on second timeout, got err=%v", err)
		}
		mu.Lock()
		gotAttempts := attempts
		mu.Unlock()
		if gotAttempts != 2 {
			t.Fatalf("completion attempts = %d, want 2", gotAttempts)
		}
	})
}

type stubToolExecutor struct {
	fn func(ctx context.Context, name, rawArgs string) (string, error)
}

func (s stubToolExecutor) DiscoverTools(context.Context, string, []string) ([]any, error) {
	return []any{
		map[string]any{
			"type": "function",
			"function": map[string]any{
				"name":        "coreutils_write_file",
				"description": "write",
				"parameters":  map[string]any{"type": "object"},
			},
		},
	}, nil
}

func (s stubToolExecutor) ExecuteTool(ctx context.Context, name, rawArgs string) (string, error) {
	return s.fn(ctx, name, rawArgs)
}

func TestRunToolLoopSwitchesApproachOnSecondRepeatAndBreaksOnThird(t *testing.T) {
	var mu sync.Mutex
	var temps []float64
	var sawSteer bool
	round := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/apply-template":
			_ = json.NewEncoder(w).Encode(map[string]any{"prompt": "rendered"})
		case "/tokenize":
			_ = json.NewEncoder(w).Encode(map[string]any{"tokens": []int{1, 2}})
		case "/v1/chat/completions":
			var req Request
			_ = json.NewDecoder(r.Body).Decode(&req)
			mu.Lock()
			round++
			temps = append(temps, req.Temperature)
			for _, m := range req.Messages {
				if m.Role == "tool" && strings.Contains(m.Content, "repeated the same failure twice") {
					sawSteer = true
				}
			}
			mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{
				"choices": []any{map[string]any{
					"finish_reason": "tool_calls",
					"message": map[string]any{
						"role": "assistant",
						"tool_calls": []any{map[string]any{
							"id":   "call_1",
							"type": "function",
							"function": map[string]any{
								"name":      "coreutils_write_file",
								"arguments": `{"path":"tetris/core/step_01_test.go","content":"x"}`,
							},
						}},
					},
				}},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	exec := stubToolExecutor{
		fn: func(context.Context, string, string) (string, error) {
			return "", errors.New(`write_file path "tetris/core/step_01_test.go" is a frozen acceptance test`)
		},
	}
	client := Client{Endpoint: server.URL, MaxInput: 100000, MaxOutput: 100000, SafetyTokens: 64}
	profile := config.Profile{Temperature: 0.3, MaxOutputTokens: 2048, ContextTokens: 16384, TimeoutSeconds: 5, RepeatPenalty: 1}
	_, calls, err := client.RunToolLoop(context.Background(), profile, []Message{
		{Role: "system", Content: "sys"},
		{Role: "user", Content: "work"},
	}, ToolLoopOptions{Prefix: "coreutils_", MaxRounds: 8, MaxToolCalls: 16, LocalExecutor: exec})
	if err != nil {
		t.Fatalf("RunToolLoop failed: %v", err)
	}
	if calls != 3 {
		t.Fatalf("tool calls = %d, want 3 (break on 3rd identical failure)", calls)
	}
	mu.Lock()
	defer mu.Unlock()
	if !sawSteer {
		t.Fatal("expected steering user message after 2nd identical failure")
	}
	if len(temps) != 3 || temps[0] != 0.3 || temps[1] != 0.3 || temps[2] <= temps[1] {
		t.Fatalf("expected temperature bump before 3rd attempt, got %v", temps)
	}
}

func TestCompleteTextMessagesSendsSeedWhenSet(t *testing.T) {
	var seen []map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/apply-template":
			_ = json.NewEncoder(w).Encode(map[string]any{"prompt": "rendered"})
		case "/tokenize":
			_ = json.NewEncoder(w).Encode(map[string]any{"tokens": []int{1, 2}})
		case "/v1/chat/completions":
			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Errorf("decode request: %v", err)
			}
			seen = append(seen, body)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"choices": []any{map[string]any{
					"message":       map[string]any{"role": "assistant", "content": "ok"},
					"finish_reason": "stop",
				}},
				"usage": map[string]any{"prompt_tokens": 2, "completion_tokens": 1, "total_tokens": 3},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	client := Client{Endpoint: server.URL, MaxInput: 10000, MaxOutput: 10000, SafetyTokens: 64}
	profile := config.Profile{MaxOutputTokens: 100, ContextTokens: 1000, TimeoutSeconds: 5, RepeatPenalty: 1}
	if _, err := client.CompleteTextMessages(context.Background(), profile, []Message{{Role: "user", Content: "hi"}}); err != nil {
		t.Fatalf("without seed: %v", err)
	}
	seed := 42
	profile.Seed = &seed
	if _, err := client.CompleteTextMessages(context.Background(), profile, []Message{{Role: "user", Content: "hi"}}); err != nil {
		t.Fatalf("with seed: %v", err)
	}
	if len(seen) != 2 {
		t.Fatalf("got %d requests, want 2", len(seen))
	}
	if _, ok := seen[0]["seed"]; ok {
		t.Fatalf("expected seed to be omitted when nil, got %v", seen[0]["seed"])
	}
	if got, ok := seen[1]["seed"].(float64); !ok || int(got) != 42 {
		t.Fatalf("expected seed=42, got %#v", seen[1]["seed"])
	}
}



