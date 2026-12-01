package inference

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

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
