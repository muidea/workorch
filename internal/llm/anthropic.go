package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/muidea/workorch/internal/netproxy"
)

// AnthropicProvider implements streaming over Anthropic Messages API (/v1/messages).
type AnthropicProvider struct {
	name          string
	baseURL       string
	apiKey        string
	model         string
	contextWindow int
	maxTokens     int
	idleTimeout   time.Duration
	client        *http.Client
	retry         RetryPolicy
}

// NewAnthropicProvider constructs an Anthropic Messages streaming provider.
func NewAnthropicProvider(name, baseURL, apiKey, model string, contextWindow, maxTokens int, timeout time.Duration) *AnthropicProvider {
	if name == "" {
		name = "anthropic"
	}
	if baseURL == "" {
		baseURL = "https://api.anthropic.com"
	}
	if contextWindow <= 0 {
		contextWindow = 200000
	}
	if maxTokens <= 0 {
		maxTokens = 16384
	}
	if timeout <= 0 {
		timeout = 180 * time.Second
	}
	return &AnthropicProvider{
		name:          name,
		baseURL:       strings.TrimRight(baseURL, "/"),
		apiKey:        apiKey,
		model:         model,
		contextWindow: contextWindow,
		maxTokens:     maxTokens,
		idleTimeout:   timeout,
		client:        netproxy.NewHTTPClient(0),
	}
}

func (p *AnthropicProvider) Name() string       { return p.name }
func (p *AnthropicProvider) ContextWindow() int { return p.contextWindow }

func (p *AnthropicProvider) endpoint() string {
	if strings.HasSuffix(p.baseURL, "/messages") {
		return p.baseURL
	}
	if strings.HasSuffix(p.baseURL, "/v1") {
		return p.baseURL + "/messages"
	}
	return p.baseURL + "/v1/messages"
}

func (p *AnthropicProvider) buildPayload(req ChatRequest) ([]byte, string, error) {
	model := req.Model
	if model == "" {
		model = p.model
	}
	var msgs []map[string]any
	appendUserBlocks := func(blocks []map[string]any) {
		if len(blocks) == 0 {
			return
		}
		if len(msgs) > 0 && msgs[len(msgs)-1]["role"] == "user" {
			if prev, ok := msgs[len(msgs)-1]["content"].([]map[string]any); ok {
				msgs[len(msgs)-1]["content"] = append(prev, blocks...)
				return
			}
		}
		msgs = append(msgs, map[string]any{
			"role":    "user",
			"content": blocks,
		})
	}
	for _, m := range req.Messages {
		switch m.Role {
		case RoleUser:
			var blocks []map[string]any
			for _, b := range m.Content {
				switch b.Type {
				case "text":
					if b.Text != "" {
						blocks = append(blocks, map[string]any{"type": "text", "text": b.Text})
					}
				case "image":
					if mime, data, ok := b.Base64Parts(); ok {
						blocks = append(blocks, map[string]any{
							"type": "image",
							"source": map[string]any{
								"type":       "base64",
								"media_type": mime,
								"data":       data,
							},
						})
					} else if u := strings.TrimSpace(b.ImageURL); u != "" {
						blocks = append(blocks, map[string]any{
							"type":   "image",
							"source": map[string]any{"type": "url", "url": u},
						})
					}
				}
			}
			if len(blocks) == 0 {
				blocks = append(blocks, map[string]any{"type": "text", "text": m.PlainText()})
			}
			appendUserBlocks(blocks)
		case RoleAssistant:
			var blocks []map[string]any
			for _, b := range m.Content {
				switch b.Type {
				case "text":
					blocks = append(blocks, map[string]any{"type": "text", "text": b.Text})
				case "thinking":
					if b.Signature != "" {
						blocks = append(blocks, map[string]any{
							"type":      "thinking",
							"thinking":  b.Text,
							"signature": b.Signature,
						})
					}
				case "tool_use":
					blocks = append(blocks, map[string]any{
						"type":  "tool_use",
						"id":    b.ToolCallID,
						"name":  b.ToolName,
						"input": marshalRawOrEmpty(b.Arguments),
					})
				}
			}
			msgs = append(msgs, map[string]any{"role": "assistant", "content": blocks})
		case RoleTool:
			var blocks []map[string]any
			for _, b := range m.Content {
				if b.Type == "tool_result" {
					blocks = append(blocks, map[string]any{
						"type":        "tool_result",
						"tool_use_id": b.ToolCallID,
						"content":     b.Text,
						"is_error":    b.IsError,
					})
				}
			}
			appendUserBlocks(blocks)
		}
	}
	// Mark the latest cacheable message block ephemeral so multi-step conversations
	// reuse the entire prior history prefix alongside system and tool definitions.
	// Skip thinking and empty text blocks per Anthropic's cache_control rules.
	markTailDone := false
	for i := len(msgs) - 1; i >= 0 && !markTailDone; i-- {
		blocks, ok := msgs[i]["content"].([]map[string]any)
		if !ok {
			continue
		}
		for j := len(blocks) - 1; j >= 0; j-- {
			bt, _ := blocks[j]["type"].(string)
			if bt == "thinking" {
				continue
			}
			if bt == "text" {
				if txt, _ := blocks[j]["text"].(string); txt == "" {
					continue
				}
			}
			blocks[j]["cache_control"] = map[string]any{"type": "ephemeral"}
			markTailDone = true
			break
		}
	}
	var tools []map[string]any
	for i, t := range req.Tools {
		item := map[string]any{
			"name":         t.Name,
			"description":  t.Description,
			"input_schema": t.Parameters,
		}
		// Mark the last tool definition ephemeral to maximize KV prefix cache reuse.
		if i == len(req.Tools)-1 {
			item["cache_control"] = map[string]any{"type": "ephemeral"}
		}
		tools = append(tools, item)
	}
	maxTok := req.MaxTokens
	if maxTok <= 0 {
		maxTok = p.maxTokens
	}
	body := map[string]any{
		"model":      model,
		"max_tokens": maxTok,
		"messages":   msgs,
		"stream":     true,
	}
	if req.SystemPrompt != "" {
		body["system"] = []map[string]any{
			{
				"type":          "text",
				"text":          req.SystemPrompt,
				"cache_control": map[string]any{"type": "ephemeral"},
			},
		}
	}
	if len(tools) > 0 {
		body["tools"] = tools
	}
	if req.Temperature != nil {
		body["temperature"] = *req.Temperature
	}
	raw, err := json.Marshal(body)
	return raw, model, err
}

func (p *AnthropicProvider) Stream(ctx context.Context, req ChatRequest, onChunk func(StreamChunk) error) (*Message, Usage, error) {
	raw, model, err := p.buildPayload(req)
	if err != nil {
		return nil, Usage{}, err
	}
	var finalMsg *Message
	var finalUsage Usage
	tracker := newChunkTracker(onChunk)
	err = runWithRetry(ctx, p.retry, func() error {
		tracker.beginAttempt()
		msg, usage, err := p.streamOnce(ctx, model, raw, tracker.callback())
		if err != nil {
			return tracker.wrapErr(err)
		}
		finalMsg = msg
		finalUsage = usage
		return nil
	})
	return finalMsg, finalUsage, err
}

func (p *AnthropicProvider) streamOnce(ctx context.Context, model string, payload []byte, onChunk func(StreamChunk) error) (*Message, Usage, error) {
	reqCtx, guard := newIdleGuard(ctx, p.idleTimeout)
	defer guard.stop()

	httpReq, err := http.NewRequestWithContext(reqCtx, http.MethodPost, p.endpoint(), bytes.NewReader(payload))
	if err != nil {
		return nil, Usage{}, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Accept", "text/event-stream")
	httpReq.Header.Set("anthropic-version", "2023-06-01")
	if p.apiKey != "" {
		httpReq.Header.Set("x-api-key", p.apiKey)
	}
	resp, err := p.client.Do(httpReq)
	if err != nil {
		return nil, Usage{}, wrapIdleError(reqCtx, err)
	}
	defer resp.Body.Close()
	guard.touch()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, maxErrorBodyBytes))
		return nil, Usage{}, newHTTPStatusError(p.name, model, resp.StatusCode, resp.Header.Get("Retry-After"), len(payload), body)
	}

	type toolAcc struct {
		id   string
		name string
		args strings.Builder
	}
	var textBuf, thinkBuf, sigBuf strings.Builder
	tools := make(map[int]*toolAcc)
	var usage Usage
	stopReason := ""
	sawMessageStart := false

	bodyReader := &idleReader{r: resp.Body, ctx: reqCtx, guard: guard}
	err = readSSE(bodyReader, func(eventName, data string) error {
		var ev struct {
			Type    string `json:"type"`
			Index   int    `json:"index"`
			Message *struct {
				Usage *struct {
					InputTokens              int `json:"input_tokens"`
					CacheReadInputTokens     int `json:"cache_read_input_tokens"`
					CacheCreationInputTokens int `json:"cache_creation_input_tokens"`
					OutputTokens             int `json:"output_tokens"`
				} `json:"usage"`
			} `json:"message"`
			ContentBlock *struct {
				Type string `json:"type"`
				ID   string `json:"id"`
				Name string `json:"name"`
			} `json:"content_block"`
			Delta *struct {
				Type        string `json:"type"`
				Text        string `json:"text"`
				Thinking    string `json:"thinking"`
				Signature   string `json:"signature"`
				PartialJSON string `json:"partial_json"`
				StopReason  string `json:"stop_reason"`
			} `json:"delta"`
			Usage *struct {
				OutputTokens int `json:"output_tokens"`
			} `json:"usage"`
			Error *struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if err := json.Unmarshal([]byte(data), &ev); err != nil {
			return &StreamDropError{Cause: fmt.Errorf("invalid anthropic SSE JSON: %w", err)}
		}
		evType := ev.Type
		if evType == "" {
			evType = eventName
		}
		switch evType {
		case "message_start":
			sawMessageStart = true
			if ev.Message != nil && ev.Message.Usage != nil {
				u := ev.Message.Usage
				usage.InputTokens = u.InputTokens + u.CacheReadInputTokens + u.CacheCreationInputTokens
				usage.CachedInputTokens = u.CacheReadInputTokens
			}
		case "content_block_start":
			if ev.ContentBlock != nil && ev.ContentBlock.Type == "tool_use" {
				tools[ev.Index] = &toolAcc{id: ev.ContentBlock.ID, name: ev.ContentBlock.Name}
			}
		case "content_block_delta":
			if ev.Delta == nil {
				return nil
			}
			switch ev.Delta.Type {
			case "text_delta":
				textBuf.WriteString(ev.Delta.Text)
				if onChunk != nil && ev.Delta.Text != "" {
					return onChunk(StreamChunk{TextDelta: ev.Delta.Text})
				}
			case "thinking_delta":
				thinkBuf.WriteString(ev.Delta.Thinking)
				if onChunk != nil && ev.Delta.Thinking != "" {
					return onChunk(StreamChunk{ThinkingDelta: ev.Delta.Thinking})
				}
			case "signature_delta":
				sigBuf.WriteString(ev.Delta.Signature)
			case "input_json_delta":
				if acc, ok := tools[ev.Index]; ok {
					acc.args.WriteString(ev.Delta.PartialJSON)
				}
			}
		case "message_delta":
			if ev.Delta != nil && ev.Delta.StopReason != "" {
				stopReason = ev.Delta.StopReason
			}
			if ev.Usage != nil {
				usage.OutputTokens = ev.Usage.OutputTokens
			}
		case "error":
			msg := "anthropic stream error"
			if ev.Error != nil && ev.Error.Message != "" {
				msg = ev.Error.Message
			}
			return &StreamDropError{Cause: fmt.Errorf("%s", msg)}
		}
		return nil
	})
	if err != nil {
		return nil, Usage{}, err
	}
	if !sawMessageStart && stopReason == "" && textBuf.Len() == 0 && len(tools) == 0 {
		return nil, Usage{}, &StreamDropError{Cause: io.ErrUnexpectedEOF}
	}

	msg := &Message{Role: RoleAssistant}
	if thinkBuf.Len() > 0 {
		msg.Content = append(msg.Content, ContentBlock{Type: "thinking", Text: thinkBuf.String(), Signature: sigBuf.String()})
	}
	if textBuf.Len() > 0 {
		msg.Content = append(msg.Content, ContentBlock{Type: "text", Text: textBuf.String()})
	}
	indices := make([]int, 0, len(tools))
	for idx := range tools {
		indices = append(indices, idx)
	}
	sort.Ints(indices)
	for _, idx := range indices {
		acc := tools[idx]
		args := acc.args.String()
		if args == "" {
			args = "{}"
		}
		block := ContentBlock{
			Type:       "tool_use",
			ToolCallID: acc.id,
			ToolName:   acc.name,
			Arguments:  args,
		}
		msg.Content = append(msg.Content, block)
		if onChunk != nil {
			b := block
			if err := onChunk(StreamChunk{ToolCallDelta: &b}); err != nil {
				return nil, Usage{}, err
			}
		}
	}
	stop := "end_turn"
	switch stopReason {
	case "max_tokens":
		stop = "max_tokens"
	case "tool_use":
		stop = "tool_use"
	default:
		if len(tools) > 0 {
			stop = "tool_use"
		}
	}
	if onChunk != nil {
		u := usage
		if err := onChunk(StreamChunk{Usage: &u, StopReason: stop}); err != nil {
			return nil, Usage{}, err
		}
	}
	return msg, usage, nil
}
