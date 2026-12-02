package inference

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/groovy-sky/gossoon/internal/config"
)

var ErrInvalidModelOutput = errors.New("decode structured model result")

type Client struct {
	Endpoint     string
	HTTPClient   *http.Client
	MaxInput     int
	MaxOutput    int
	SafetyTokens int
}

type Message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type Request struct {
	Messages           []Message      `json:"messages"`
	Temperature        float64        `json:"temperature"`
	TopP               float64        `json:"top_p"`
	TopK               int            `json:"top_k,omitempty"`
	MinP               float64        `json:"min_p"`
	RepeatPenalty      float64        `json:"repeat_penalty"`
	MaxTokens          int            `json:"max_tokens"`
	Stream             bool           `json:"stream"`
	ChatTemplateKwargs map[string]any `json:"chat_template_kwargs,omitempty"`
	ResponseFormat     any            `json:"response_format,omitempty"`
}

type Completion struct {
	Choices []struct {
		Message struct {
			Role    string `json:"role"`
			Content string `json:"content"`
		} `json:"message"`
		FinishReason string `json:"finish_reason"`
	} `json:"choices"`
	Usage struct {
		PromptTokens     int `json:"prompt_tokens"`
		CompletionTokens int `json:"completion_tokens"`
		TotalTokens      int `json:"total_tokens"`
	} `json:"usage"`
}

type StructuredResult struct {
	Raw              []byte
	PromptTokens     int
	CompletionTokens int
	FinishReason     string
}

func (c Client) CompleteStructured(ctx context.Context, profile config.Profile, systemPrompt string, taskData []byte, schema json.RawMessage, dst any) (StructuredResult, error) {
	messages := []Message{
		{Role: "system", Content: systemPrompt},
		{Role: "user", Content: string(taskData)},
	}
	return c.CompleteStructuredMessages(ctx, profile, messages, schema, dst)
}

func (c Client) CompleteStructuredMessages(ctx context.Context, profile config.Profile, messages []Message, schema json.RawMessage, dst any) (StructuredResult, error) {
	if c.MaxInput <= 0 || c.MaxOutput <= 0 {
		return StructuredResult{}, fmt.Errorf("positive input and output limits are required")
	}
	if len(messages) == 0 {
		return StructuredResult{}, fmt.Errorf("at least one inference message is required")
	}
	totalInput := 0
	for _, msg := range messages {
		totalInput += len(msg.Content)
	}
	if totalInput > c.MaxInput {
		return StructuredResult{}, fmt.Errorf("inference input exceeds %d bytes", c.MaxInput)
	}
	if profile.MaxOutputTokens <= 0 || profile.ContextTokens <= 0 {
		return StructuredResult{}, fmt.Errorf("profile output and context token limits are required")
	}
	request := Request{
		Messages:      messages,
		Temperature:   profile.Temperature,
		TopP:          profile.TopP,
		MinP:          profile.MinP,
		RepeatPenalty: profile.RepeatPenalty,
		MaxTokens:     profile.MaxOutputTokens,
		Stream:        false,
		ChatTemplateKwargs: map[string]any{
			"enable_thinking": profile.EnableThinking,
		},
		ResponseFormat: map[string]any{
			"type": "json_schema",
			"json_schema": map[string]any{
				"name":   "gossoon_result",
				"strict": true,
				"schema": json.RawMessage(schema),
			},
		},
	}
	promptTokens, err := c.CountChatTokens(ctx, request.Messages)
	if err != nil {
		return StructuredResult{}, err
	}
	if promptTokens+profile.MaxOutputTokens > profile.ContextTokens-c.SafetyTokens {
		return StructuredResult{}, fmt.Errorf("inference token budget exceeded: prompt=%d output=%d context=%d safety=%d",
			promptTokens, profile.MaxOutputTokens, profile.ContextTokens, c.SafetyTokens)
	}
	if profile.TopK >= 0 {
		request.TopK = profile.TopK
	}
	body, err := json.Marshal(request)
	if err != nil {
		return StructuredResult{}, fmt.Errorf("marshal inference request: %w", err)
	}
	if len(body) > c.MaxInput {
		return StructuredResult{}, fmt.Errorf("renderable inference request exceeds %d bytes", c.MaxInput)
	}
	endpoint, err := joinEndpoint(c.Endpoint, "/v1/chat/completions")
	if err != nil {
		return StructuredResult{}, err
	}
	httpClient := c.HTTPClient
	if httpClient == nil {
		httpClient = &http.Client{Timeout: time.Duration(profile.TimeoutSeconds) * time.Second}
	}
	httpRequest, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return StructuredResult{}, fmt.Errorf("create inference request: %w", err)
	}
	httpRequest.Header.Set("Content-Type", "application/json")
	response, err := httpClient.Do(httpRequest)
	if err != nil {
		return StructuredResult{}, fmt.Errorf("call inference server: %w", err)
	}
	defer response.Body.Close()
	data, err := io.ReadAll(io.LimitReader(response.Body, int64(c.MaxOutput+1)))
	if err != nil {
		return StructuredResult{}, fmt.Errorf("read inference response: %w", err)
	}
	if len(data) > c.MaxOutput {
		return StructuredResult{}, fmt.Errorf("inference response exceeds %d bytes", c.MaxOutput)
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return StructuredResult{}, fmt.Errorf("inference server returned %s: %s", response.Status, strings.TrimSpace(string(data)))
	}
	var completion Completion
	if err := json.Unmarshal(data, &completion); err != nil {
		return StructuredResult{}, fmt.Errorf("decode completion: %w", err)
	}
	if len(completion.Choices) != 1 {
		return StructuredResult{}, fmt.Errorf("expected one completion choice, got %d", len(completion.Choices))
	}
	choice := completion.Choices[0]
	if choice.FinishReason == "" {
		return StructuredResult{}, fmt.Errorf("completion is missing finish_reason")
	}
	if choice.FinishReason == "length" {
		return StructuredResult{}, fmt.Errorf("completion was truncated")
	}
	if choice.FinishReason != "stop" {
		return StructuredResult{}, fmt.Errorf("unexpected finish_reason %q", choice.FinishReason)
	}
	if completion.Usage.PromptTokens+profile.MaxOutputTokens > profile.ContextTokens-c.SafetyTokens {
		return StructuredResult{}, fmt.Errorf("inference token budget exceeded: prompt=%d output=%d context=%d safety=%d",
			completion.Usage.PromptTokens, profile.MaxOutputTokens, profile.ContextTokens, c.SafetyTokens)
	}
	raw := []byte(choice.Message.Content)
	if err := config.Decode(raw, dst); err != nil {
		return StructuredResult{}, fmt.Errorf("%w: %v", ErrInvalidModelOutput, err)
	}
	return StructuredResult{
		Raw:              raw,
		PromptTokens:     completion.Usage.PromptTokens,
		CompletionTokens: completion.Usage.CompletionTokens,
		FinishReason:     choice.FinishReason,
	}, nil
}

func (c Client) CountChatTokens(ctx context.Context, messages []Message) (int, error) {
	applyURL, err := joinEndpoint(c.Endpoint, "/apply-template")
	if err != nil {
		return 0, err
	}
	applyBody, err := json.Marshal(map[string]any{
		"messages":              messages,
		"add_generation_prompt": true,
	})
	if err != nil {
		return 0, err
	}
	httpClient := c.HTTPClient
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 30 * time.Second}
	}
	renderRequest, err := http.NewRequestWithContext(ctx, http.MethodPost, applyURL, bytes.NewReader(applyBody))
	if err != nil {
		return 0, err
	}
	renderRequest.Header.Set("Content-Type", "application/json")
	renderResponse, err := httpClient.Do(renderRequest)
	if err != nil {
		return 0, fmt.Errorf("render chat template: %w", err)
	}
	defer renderResponse.Body.Close()
	if renderResponse.StatusCode < 200 || renderResponse.StatusCode >= 300 {
		return 0, fmt.Errorf("apply-template returned %s", renderResponse.Status)
	}
	var rendered struct {
		Prompt string `json:"prompt"`
	}
	renderData, err := io.ReadAll(io.LimitReader(renderResponse.Body, int64(c.MaxInput+1)))
	if err != nil {
		return 0, err
	}
	if len(renderData) > c.MaxInput {
		return 0, fmt.Errorf("rendered prompt exceeds input limit")
	}
	if err := config.Decode(renderData, &rendered); err != nil {
		return 0, fmt.Errorf("decode rendered prompt: %w", err)
	}
	tokenURL, err := joinEndpoint(c.Endpoint, "/tokenize")
	if err != nil {
		return 0, err
	}
	tokenBody, err := json.Marshal(map[string]any{"content": rendered.Prompt})
	if err != nil {
		return 0, err
	}
	tokenRequest, err := http.NewRequestWithContext(ctx, http.MethodPost, tokenURL, bytes.NewReader(tokenBody))
	if err != nil {
		return 0, err
	}
	tokenRequest.Header.Set("Content-Type", "application/json")
	tokenResponse, err := httpClient.Do(tokenRequest)
	if err != nil {
		return 0, fmt.Errorf("tokenize rendered prompt: %w", err)
	}
	defer tokenResponse.Body.Close()
	if tokenResponse.StatusCode < 200 || tokenResponse.StatusCode >= 300 {
		return 0, fmt.Errorf("tokenize returned %s", tokenResponse.Status)
	}
	var tokenized struct {
		Tokens []int `json:"tokens"`
	}
	if err := json.NewDecoder(io.LimitReader(tokenResponse.Body, int64(c.MaxInput))).Decode(&tokenized); err != nil {
		return 0, fmt.Errorf("decode tokenization: %w", err)
	}
	return len(tokenized.Tokens), nil
}

func joinEndpoint(base, suffix string) (string, error) {
	parsed, err := url.Parse(base)
	if err != nil {
		return "", fmt.Errorf("invalid inference endpoint: %w", err)
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return "", fmt.Errorf("inference endpoint must use http or https")
	}
	return strings.TrimRight(parsed.String(), "/") + suffix, nil
}
