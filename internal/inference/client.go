package inference

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/groovy-sky/gossoon/internal/config"
)

var (
	ErrInvalidModelOutput  = errors.New("decode structured model result")
	ErrToolCallTruncated   = errors.New("tool call response was truncated at max_tokens")
	ErrCompletionTruncated = errors.New("completion was truncated")
)

type TokenUsage struct {
	Requests         int `json:"requests"`
	PromptTokens     int `json:"prompt_tokens"`
	CompletionTokens int `json:"completion_tokens"`
	TotalTokens      int `json:"total_tokens"`
}

func (u *TokenUsage) Add(delta TokenUsage) {
	u.Requests += delta.Requests
	u.PromptTokens += delta.PromptTokens
	u.CompletionTokens += delta.CompletionTokens
	u.TotalTokens += delta.TotalTokens
}

type Client struct {
	Endpoint     string
	HTTPClient   *http.Client
	MaxInput     int
	MaxOutput    int
	SafetyTokens int
	OnUsage      func(TokenUsage)
	OnExchange   func(Exchange)
}

// Exchange is one chat completion request and its raw reply, for run logs.
type Exchange struct {
	Request, Response []byte
	Duration          time.Duration
	Err               error
}

func (c Client) report(request, response []byte, started time.Time, err error) {
	if c.OnExchange != nil {
		c.OnExchange(Exchange{Request: request, Response: response, Duration: time.Since(started), Err: err})
	}
}

func (c Client) recordUsage(promptTokens, completionTokens, totalTokens int) {
	if c.OnUsage == nil {
		return
	}
	if totalTokens == 0 {
		totalTokens = promptTokens + completionTokens
	}
	c.OnUsage(TokenUsage{
		Requests:         1,
		PromptTokens:     promptTokens,
		CompletionTokens: completionTokens,
		TotalTokens:      totalTokens,
	})
}

type ToolCallFunction struct {
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

type ToolCall struct {
	ID       string           `json:"id,omitempty"`
	Type     string           `json:"type,omitempty"`
	Function ToolCallFunction `json:"function"`
}

type Message struct {
	Role       string     `json:"role"`
	Content    string     `json:"content,omitempty"`
	ToolCallID string     `json:"tool_call_id,omitempty"`
	ToolCalls  []ToolCall `json:"tool_calls,omitempty"`
}

// ToolExecutor discovers and runs tools for a tool-calling loop, either
// in-process against a local workspace or remotely via llama-server's /tools.
type ToolExecutor interface {
	DiscoverTools(ctx context.Context, prefix string, allowed []string) ([]any, error)
	ExecuteTool(ctx context.Context, name, rawArgs string) (string, error)
}

type ToolLoopOptions struct {
	Prefix         string
	AllowedTools   []string
	MaxRounds      int
	MaxToolCalls   int
	MaxTurnTokens  int
	LocalExecutor  ToolExecutor
	FirstRoundTool string
}

type Request struct {
	Messages           []Message      `json:"messages"`
	Tools              []any          `json:"tools,omitempty"`
	ToolChoice         any            `json:"tool_choice,omitempty"`
	ParallelToolCalls  *bool          `json:"parallel_tool_calls,omitempty"`
	Temperature        float64        `json:"temperature"`
	TopP               float64        `json:"top_p"`
	TopK               int            `json:"top_k,omitempty"`
	MinP               float64        `json:"min_p"`
	RepeatPenalty      float64        `json:"repeat_penalty"`
	MaxTokens          int            `json:"max_tokens"`
	Seed               *int           `json:"seed,omitempty"`
	Stream             bool           `json:"stream"`
	ChatTemplateKwargs map[string]any `json:"chat_template_kwargs,omitempty"`
	ResponseFormat     any            `json:"response_format,omitempty"`
}

type Completion struct {
	Choices []struct {
		Message struct {
			Role      string     `json:"role"`
			Content   string     `json:"content"`
			ToolCalls []ToolCall `json:"tool_calls,omitempty"`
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
	responseFormat := map[string]any{
		"type": "json_schema",
		"json_schema": map[string]any{
			"name":   "gossoon_result",
			"strict": true,
			"schema": json.RawMessage(schema),
		},
	}
	result, err := c.completeMessages(ctx, profile, messages, responseFormat)
	if err != nil {
		return result, err
	}
	if err := config.Decode(result.Raw, dst); err != nil {
		return result, fmt.Errorf("%w: %v", ErrInvalidModelOutput, err)
	}
	return result, nil
}

// CompleteTextMessages executes a plain-text completion without JSON-schema
// response_format constraints, while preserving token budget and truncation checks.
func (c Client) CompleteTextMessages(ctx context.Context, profile config.Profile, messages []Message) (StructuredResult, error) {
	return c.completeMessages(ctx, profile, messages, nil)
}

func (c Client) completeMessages(ctx context.Context, profile config.Profile, messages []Message, responseFormat any) (StructuredResult, error) {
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
		Messages:       messages,
		Temperature:    profile.Temperature,
		TopP:           profile.TopP,
		MinP:           profile.MinP,
		RepeatPenalty:  profile.RepeatPenalty,
		MaxTokens:      profile.MaxOutputTokens,
		Seed:           profile.Seed,
		Stream:         false,
		ResponseFormat: responseFormat,
		ChatTemplateKwargs: map[string]any{
			"enable_thinking": profile.EnableThinking,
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
	started := time.Now()
	response, err := httpClient.Do(httpRequest)
	if err != nil {
		c.report(body, nil, started, err)
		return StructuredResult{}, fmt.Errorf("call inference server: %w", err)
	}
	defer response.Body.Close()
	data, err := io.ReadAll(io.LimitReader(response.Body, int64(c.MaxOutput+1)))
	c.report(body, data, started, err)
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
	c.recordUsage(completion.Usage.PromptTokens, completion.Usage.CompletionTokens, completion.Usage.TotalTokens)
	choice := completion.Choices[0]
	if choice.FinishReason == "" {
		return StructuredResult{}, fmt.Errorf("completion is missing finish_reason")
	}
	result := StructuredResult{
		Raw:              []byte(choice.Message.Content),
		PromptTokens:     completion.Usage.PromptTokens,
		CompletionTokens: completion.Usage.CompletionTokens,
		FinishReason:     choice.FinishReason,
	}
	if choice.FinishReason == "length" {
		return result, ErrCompletionTruncated
	}
	if choice.FinishReason != "stop" {
		return result, fmt.Errorf("unexpected finish_reason %q", choice.FinishReason)
	}
	if completion.Usage.PromptTokens+profile.MaxOutputTokens > profile.ContextTokens-c.SafetyTokens {
		return result, fmt.Errorf("inference token budget exceeded: prompt=%d output=%d context=%d safety=%d",
			completion.Usage.PromptTokens, profile.MaxOutputTokens, profile.ContextTokens, c.SafetyTokens)
	}
	return result, nil
}

func (c Client) CountChatTokens(ctx context.Context, messages []Message) (int, error) {
	return c.CountChatTokensWithTools(ctx, messages, nil)
}

func (c Client) CountChatTokensWithTools(ctx context.Context, messages []Message, tools []any) (int, error) {
	applyURL, err := joinEndpoint(c.Endpoint, "/apply-template")
	if err != nil {
		return 0, err
	}
	payload := map[string]any{
		"messages":              messages,
		"add_generation_prompt": true,
	}
	if len(tools) > 0 {
		payload["tools"] = tools
	}
	applyBody, err := json.Marshal(payload)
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

func (c Client) DiscoverTools(ctx context.Context, prefix string, allowed ...string) ([]any, error) {
	toolsURL, err := joinEndpoint(c.Endpoint, "/tools")
	if err != nil {
		return nil, err
	}
	httpClient := c.HTTPClient
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 30 * time.Second}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, toolsURL, nil)
	if err != nil {
		return nil, fmt.Errorf("create tools request: %w", err)
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("fetch /tools: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return nil, nil
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("/tools returned %s", resp.Status)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, fmt.Errorf("read /tools response: %w", err)
	}
	var decoded any
	if err := json.Unmarshal(data, &decoded); err != nil {
		return nil, fmt.Errorf("decode /tools JSON: %w", err)
	}
	var items []any
	switch typed := decoded.(type) {
	case []any:
		items = typed
	case map[string]any:
		if list, ok := typed["tools"].([]any); ok {
			items = list
		} else if list, ok := typed["data"].([]any); ok {
			items = list
		}
	}
	allowedSet := make(map[string]bool, len(allowed))
	for _, name := range allowed {
		if trimmed := strings.TrimSpace(name); trimmed != "" {
			allowedSet[trimmed] = true
		}
	}
	result := make([]any, 0, len(items))
	for _, raw := range items {
		item, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		adapted, name, ok := adaptLlamaTool(item)
		if !ok {
			continue
		}
		if prefix != "" && !strings.HasPrefix(name, prefix) {
			continue
		}
		if len(allowedSet) > 0 && !allowedSet[name] && !allowedSet[strings.TrimPrefix(name, prefix)] {
			continue
		}
		result = append(result, adapted)
	}
	sort.SliceStable(result, func(i, j int) bool {
		left := result[i].(map[string]any)["function"].(map[string]any)["name"].(string)
		right := result[j].(map[string]any)["function"].(map[string]any)["name"].(string)
		return left < right
	})
	return result, nil
}

func adaptLlamaTool(item map[string]any) (map[string]any, string, bool) {
	if def, ok := item["definition"].(map[string]any); ok {
		if fn, ok := def["function"].(map[string]any); ok {
			if name, _ := fn["name"].(string); strings.TrimSpace(name) != "" {
				if _, hasParams := fn["parameters"].(map[string]any); !hasParams {
					fn["parameters"] = map[string]any{"type": "object", "properties": map[string]any{}, "additionalProperties": true}
				}
				return map[string]any{"type": "function", "function": fn}, name, true
			}
		}
	}
	if kind, _ := item["type"].(string); kind == "function" {
		if fn, ok := item["function"].(map[string]any); ok {
			if name, _ := fn["name"].(string); strings.TrimSpace(name) != "" {
				if _, hasParams := fn["parameters"].(map[string]any); !hasParams {
					fn["parameters"] = map[string]any{"type": "object", "properties": map[string]any{}, "additionalProperties": true}
				}
				return map[string]any{"type": "function", "function": fn}, name, true
			}
		}
	}
	name, _ := item["tool"].(string)
	if strings.TrimSpace(name) == "" {
		name, _ = item["name"].(string)
	}
	if strings.TrimSpace(name) == "" {
		return nil, "", false
	}
	desc, _ := item["description"].(string)
	var params map[string]any
	for _, key := range []string{"parameters", "input_schema", "inputSchema", "arguments", "schema"} {
		if candidate, ok := item[key].(map[string]any); ok {
			params = candidate
			break
		}
	}
	if params == nil {
		params = map[string]any{"type": "object", "properties": map[string]any{}, "additionalProperties": true}
	}
	return map[string]any{
		"type": "function",
		"function": map[string]any{
			"name":        name,
			"description": desc,
			"parameters":  params,
		},
	}, name, true
}

func (c Client) ExecuteTool(ctx context.Context, name, rawArgs string) (string, error) {
	toolsURL, err := joinEndpoint(c.Endpoint, "/tools")
	if err != nil {
		return "", err
	}
	params := json.RawMessage("{}")
	trimmed := strings.TrimSpace(rawArgs)
	if trimmed != "" && json.Valid([]byte(trimmed)) {
		params = json.RawMessage(trimmed)
	}
	body, err := json.Marshal(map[string]any{
		"tool":   name,
		"params": params,
	})
	if err != nil {
		return "", fmt.Errorf("marshal tool request: %w", err)
	}
	httpClient := c.HTTPClient
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 60 * time.Second}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, toolsURL, bytes.NewReader(body))
	if err != nil {
		return "", fmt.Errorf("create tool call request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := httpClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("execute tool %s: %w", name, err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return "", fmt.Errorf("read tool %s response: %w", name, err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("tool %s returned %s: %s", name, resp.Status, strings.TrimSpace(string(data)))
	}
	var decoded map[string]any
	if err := json.Unmarshal(data, &decoded); err == nil {
		for _, key := range []string{"plain_text_response", "result", "content"} {
			if text, ok := decoded[key].(string); ok {
				return text, nil
			}
		}
	}
	return strings.TrimSpace(string(data)), nil
}

func (c Client) RunToolLoop(ctx context.Context, profile config.Profile, initialMessages []Message, opts ToolLoopOptions) ([]Message, int, error) {
	if c.MaxInput <= 0 || c.MaxOutput <= 0 {
		return nil, 0, fmt.Errorf("positive input and output limits are required")
	}
	prefix := opts.Prefix
	if prefix == "" {
		prefix = "coreutils_"
	}
	maxRounds := opts.MaxRounds
	if maxRounds <= 0 {
		maxRounds = 8
	}
	maxToolCalls := opts.MaxToolCalls
	if maxToolCalls <= 0 {
		maxToolCalls = 32
	}

	var tools []any
	var err error
	if opts.LocalExecutor != nil {
		tools, err = opts.LocalExecutor.DiscoverTools(ctx, prefix, opts.AllowedTools)
	} else {
		tools, err = c.DiscoverTools(ctx, prefix, opts.AllowedTools...)
	}
	if err != nil {
		return nil, 0, err
	}
	if len(tools) == 0 {
		return append([]Message(nil), initialMessages...), 0, nil
	}

	endpoint, err := joinEndpoint(c.Endpoint, "/v1/chat/completions")
	if err != nil {
		return nil, 0, err
	}
	httpClient := c.HTTPClient
	if httpClient == nil {
		httpClient = &http.Client{Timeout: time.Duration(profile.TimeoutSeconds) * time.Second}
	}

	messages := append([]Message(nil), initialMessages...)
	totalCalls := 0
	turnMaxTokens := profile.MaxOutputTokens
	if turnMaxTokens > 2048 {
		turnMaxTokens = 2048
	}
	if opts.MaxTurnTokens > 0 && opts.MaxTurnTokens < turnMaxTokens {
		turnMaxTokens = opts.MaxTurnTokens
	}

	// Check initial prompt budget (including tool definitions) once before round 0;
	// subsequent rounds use exact usage reported by llama-server to avoid 2 extra
	// HTTP round-trips per turn and to include tool-schema tokens accurately.
	promptTokens, err := c.CountChatTokensWithTools(ctx, messages, tools)
	if err != nil {
		return nil, 0, err
	}
	estimatedTokens := promptTokens
	timeouts := 0
	roundTemp := profile.Temperature
	repeatCounts := make(map[string]int)

	for round := 0; round < maxRounds && totalCalls < maxToolCalls; round++ {
		if round > 0 {
			messages = FoldHistory(messages, 4)
		}
		if estimatedTokens+profile.MaxOutputTokens > profile.ContextTokens-c.SafetyTokens {
			break
		}

		var toolChoice any = "auto"
		var parallelToolCalls *bool
		if round == 0 && opts.FirstRoundTool != "" {
			toolChoice = map[string]any{
				"type":     "function",
				"function": map[string]any{"name": opts.FirstRoundTool},
			}
			disableParallel := false
			parallelToolCalls = &disableParallel
		}
		request := Request{
			Messages:          messages,
			Tools:             tools,
			ToolChoice:        toolChoice,
			ParallelToolCalls: parallelToolCalls,
			Temperature:       roundTemp,
			TopP:              profile.TopP,
			MinP:          profile.MinP,
			RepeatPenalty: profile.RepeatPenalty,
			MaxTokens:     turnMaxTokens,
			Seed:          profile.Seed,
			Stream:        false,
			ChatTemplateKwargs: map[string]any{
				"enable_thinking": profile.EnableThinking,
			},
		}
		if profile.TopK >= 0 {
			request.TopK = profile.TopK
		}
		body, err := json.Marshal(request)
		if err != nil {
			return nil, totalCalls, fmt.Errorf("marshal tool-loop request: %w", err)
		}
		if len(body) > c.MaxInput {
			break
		}
		httpRequest, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
		if err != nil {
			return nil, totalCalls, fmt.Errorf("create tool-loop request: %w", err)
		}
		httpRequest.Header.Set("Content-Type", "application/json")
		started := time.Now()
		response, err := httpClient.Do(httpRequest)
		if err != nil {
			c.report(body, nil, started, err)
			if isClientTimeout(ctx, err) {
				if timeouts++; timeouts == 1 {
					turnMaxTokens = halvedTurnMaxTokens(turnMaxTokens)
					round--
					continue
				}
				break // let verification judge the files written so far
			}
			return nil, totalCalls, fmt.Errorf("call inference server (tool loop): %w", err)
		}
		data, readErr := io.ReadAll(io.LimitReader(response.Body, int64(c.MaxOutput+1)))
		response.Body.Close()
		c.report(body, data, started, readErr)
		if readErr != nil {
			if isClientTimeout(ctx, readErr) {
				if timeouts++; timeouts == 1 {
					turnMaxTokens = halvedTurnMaxTokens(turnMaxTokens)
					round--
					continue
				}
				break // let verification judge the files written so far
			}
			return nil, totalCalls, fmt.Errorf("read tool-loop response: %w", readErr)
		}
		if len(data) > c.MaxOutput {
			return nil, totalCalls, fmt.Errorf("tool-loop response exceeds %d bytes", c.MaxOutput)
		}
		if response.StatusCode < 200 || response.StatusCode >= 300 {
			return nil, totalCalls, fmt.Errorf("inference server returned %s: %s", response.Status, strings.TrimSpace(string(data)))
		}
		var completion Completion
		if err := json.Unmarshal(data, &completion); err != nil {
			return nil, totalCalls, fmt.Errorf("decode tool-loop completion: %w", err)
		}
		if len(completion.Choices) != 1 {
			return nil, totalCalls, fmt.Errorf("expected one tool-loop choice, got %d", len(completion.Choices))
		}
		c.recordUsage(completion.Usage.PromptTokens, completion.Usage.CompletionTokens, completion.Usage.TotalTokens)
		if completion.Usage.PromptTokens+completion.Usage.CompletionTokens > 0 {
			estimatedTokens = completion.Usage.PromptTokens + completion.Usage.CompletionTokens
		}
		choice := completion.Choices[0]
		if choice.FinishReason == "tool_calls" && len(choice.Message.ToolCalls) > 0 {
			executedCalls := make([]ToolCall, 0, len(choice.Message.ToolCalls))
			toolMessages := make([]Message, 0, len(choice.Message.ToolCalls))
			maxRepeatThisRound := 0
			repeatedTool := ""
			for idx, tc := range choice.Message.ToolCalls {
				if totalCalls >= maxToolCalls {
					break
				}
				if tc.ID == "" {
					tc.ID = fmt.Sprintf("call_%d_%d", round+1, idx)
				}
				if tc.Type == "" {
					tc.Type = "function"
				}
				var toolOut string
				var execErr error
				if opts.LocalExecutor != nil {
					toolOut, execErr = opts.LocalExecutor.ExecuteTool(ctx, tc.Function.Name, tc.Function.Arguments)
				} else {
					toolOut, execErr = c.ExecuteTool(ctx, tc.Function.Name, tc.Function.Arguments)
				}
				if execErr != nil {
					toolOut = fmt.Sprintf(`{"success":false,"error":"tool_error","message":%q}`, execErr.Error())
				}
				if sig := repeatedToolFailureSignature(tc.Function.Name, tc.Function.Arguments, toolOut, execErr); sig != "" {
					repeatCounts[sig]++
					if repeatCounts[sig] > maxRepeatThisRound {
						maxRepeatThisRound = repeatCounts[sig]
						repeatedTool = tc.Function.Name
					}
				} else if isMutatingToolName(tc.Function.Name) && !isFailedToolOutput(toolOut) {
					clear(repeatCounts)
				}
				const maxToolMessageBytes = 8 << 10
				if len(toolOut) > maxToolMessageBytes {
					toolOut = toolOut[:maxToolMessageBytes]
				}
				estimatedTokens += len(toolOut)/4 + 16
				executedCalls = append(executedCalls, tc)
				toolMessages = append(toolMessages, Message{
					Role:       "tool",
					ToolCallID: tc.ID,
					Content:    toolOut,
				})
				totalCalls++
			}
			if maxRepeatThisRound == 2 && len(toolMessages) > 0 {
				roundTemp += 0.3
				if roundTemp > 1.0 {
					roundTemp = 1.0
				}
				steer := fmt.Sprintf("\n[controller note: tool %s repeated the same failure twice with no workspace changes; do NOT repeat that call — choose a different file path or approach]", repeatedTool)
				toolMessages[len(toolMessages)-1].Content += steer
				estimatedTokens += len(steer)/4 + 16
			}
			messages = append(messages, Message{
				Role:      "assistant",
				Content:   choice.Message.Content,
				ToolCalls: executedCalls,
			})
			messages = append(messages, toolMessages...)
			if maxRepeatThisRound >= 3 {
				break
			}
			continue
		}
		if choice.FinishReason == "length" && len(choice.Message.ToolCalls) == 0 {
			if round+1 < maxRounds {
				messages = append(messages, Message{
					Role:    "user",
					Content: "Your previous tool call was truncated at max_tokens. Make a smaller, focused edit or split into smaller functions.",
				})
				continue
			}
			return messages, totalCalls, fmt.Errorf("%w (%d); produce a shorter, more concise response", ErrToolCallTruncated, turnMaxTokens)
		}
		if strings.TrimSpace(choice.Message.Content) != "" {
			messages = append(messages, Message{
				Role:    "assistant",
				Content: choice.Message.Content,
			})
		}
		break
	}
	return messages, totalCalls, nil
}

const foldToolMinBytes = 240

// FoldHistory compacts superseded tool outputs and older verification feedback
// in conversation history while keeping the system/assignment prefix (first 2
// messages) and the most recent keepTail messages untouched for KV-cache reuse
// and immediate context.
func FoldHistory(messages []Message, keepTail int) []Message {
	if keepTail < 0 {
		keepTail = 0
	}
	cutoff := len(messages) - keepTail
	if cutoff <= 2 {
		return messages
	}
	toolNameByID := make(map[string]string)
	for _, msg := range messages {
		if msg.Role == "assistant" {
			for _, tc := range msg.ToolCalls {
				if tc.ID != "" && tc.Function.Name != "" {
					toolNameByID[tc.ID] = tc.Function.Name
				}
			}
		}
	}
	out := make([]Message, len(messages))
	copy(out, messages)
	for i := 2; i < cutoff; i++ {
		switch out[i].Role {
		case "tool":
			if len(out[i].Content) > foldToolMinBytes && !strings.HasPrefix(out[i].Content, `{"folded":true`) {
				toolName := toolNameByID[out[i].ToolCallID]
				if toolName == "" {
					toolName = "tool"
				}
				out[i].Content = fmt.Sprintf(`{"folded":true,"tool":%q,"original_bytes":%d}`, toolName, len(out[i].Content))
			}
		case "user":
			if strings.HasPrefix(out[i].Content, "The isolated feedback checks did not pass.") {
				out[i].Content = "[folded: prior verification feedback superseded by newer attempt]"
			}
		}
	}
	return out
}

func isMutatingToolName(name string) bool {
	base := name
	if idx := strings.LastIndex(name, "_"); idx >= 0 {
		// Handle coreutils_write_file, coreutils_edit_file, coreutils_mkdir, etc.
		base = strings.TrimPrefix(name, "coreutils_")
	}
	switch base {
	case "write_file", "edit_file", "mkdir", "mv", "cp", "rm", "touch":
		return true
	default:
		return false
	}
}

func isFailedToolOutput(toolOut string) bool {
	var parsed struct {
		Success *bool `json:"success"`
	}
	if err := json.Unmarshal([]byte(toolOut), &parsed); err == nil && parsed.Success != nil && !*parsed.Success {
		return true
	}
	return false
}

func repeatedToolFailureSignature(toolName, rawArgs, toolOut string, execErr error) string {
	if execErr != nil {
		return toolName + "\x00err\x00" + execErr.Error()
	}
	if strings.HasSuffix(toolName, "go_test_func") {
		var parsed struct {
			Success bool `json:"success"`
			Cached  bool `json:"cached"`
		}
		if err := json.Unmarshal([]byte(toolOut), &parsed); err == nil && !parsed.Success && parsed.Cached {
			return toolName + "\x00cached_fail\x00" + strings.TrimSpace(rawArgs)
		}
	}
	return ""
}

func isClientTimeout(ctx context.Context, err error) bool {
	if err == nil || ctx.Err() != nil {
		return false
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	var netErr net.Error
	return errors.As(err, &netErr) && netErr.Timeout()
}

func halvedTurnMaxTokens(current int) int {
	const minTurnTokens = 256
	if current <= minTurnTokens {
		return current
	}
	half := current / 2
	if half < minTurnTokens {
		return minTurnTokens
	}
	return half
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
