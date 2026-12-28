package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/groovy-sky/gossoon/internal/inference"
)

// exchangeRecorder saves every model request and reply under dir/model and
// prints one line per reply, so a failed run shows what the model did.
func exchangeRecorder(dir string) func(inference.Exchange) {
	count := 0
	return func(exchange inference.Exchange) {
		count++
		var reply struct {
			Choices []struct {
				FinishReason string `json:"finish_reason"`
				Message      struct {
					inference.Message
					Reasoning string `json:"reasoning_content"`
				}
			}
			Usage struct {
				PromptTokens     int `json:"prompt_tokens"`
				CompletionTokens int `json:"completion_tokens"`
			}
		}
		_ = json.Unmarshal(exchange.Response, &reply)
		seconds := exchange.Duration.Round(time.Second)
		var text strings.Builder
		switch {
		case exchange.Err != nil:
			// Quoted so that server or model text cannot inject log commands.
			fmt.Fprintf(os.Stderr, "gossoon: model reply %d failed after %s: %q\n", count, seconds, exchange.Err)
			fmt.Fprintf(&text, "failed: %v\n", exchange.Err)
		case len(reply.Choices) == 1:
			choice := reply.Choices[0]
			fmt.Fprintf(os.Stderr, "gossoon: model reply %d: %d prompt + %d output tokens in %s, finish=%q, thinking=%t\n",
				count, reply.Usage.PromptTokens, reply.Usage.CompletionTokens, seconds, choice.FinishReason,
				choice.Message.Reasoning != "")
			if choice.Message.Reasoning != "" {
				fmt.Fprintf(&text, "<think>\n%s\n</think>\n", choice.Message.Reasoning)
			}
			text.WriteString(choice.Message.Content)
			for _, call := range choice.Message.ToolCalls {
				fmt.Fprintf(&text, "\ntool call %s %s\n", call.Function.Name, call.Function.Arguments)
			}
		default:
			fmt.Fprintf(os.Stderr, "gossoon: model reply %d is not a completion (%s)\n", count, seconds)
			text.Write(exchange.Response)
		}

		var request struct{ Messages []inference.Message }
		_ = json.Unmarshal(exchange.Request, &request)
		var prompt strings.Builder
		for _, message := range request.Messages {
			fmt.Fprintf(&prompt, "===== %s =====\n%s\n", message.Role, message.Content)
		}

		folder := filepath.Join(dir, "model")
		if err := os.MkdirAll(folder, 0o755); err != nil {
			fmt.Fprintf(os.Stderr, "gossoon: record model reply: %v\n", err)
			return
		}
		for suffix, content := range map[string]string{"prompt.txt": prompt.String(), "reply.txt": text.String()} {
			name := filepath.Join(folder, fmt.Sprintf("%03d-%s", count, suffix))
			if err := os.WriteFile(name, []byte(content), 0o600); err != nil {
				fmt.Fprintf(os.Stderr, "gossoon: record model reply: %v\n", err)
			}
		}
	}
}
