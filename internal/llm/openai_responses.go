package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/muidea/workorch/internal/netproxy"
)

// OpenAIResponsesProvider implements streaming over /v1/responses.
type OpenAIResponsesProvider struct {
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

// NewOpenAIResponsesProvider constructs a Responses API streaming provider.
func NewOpenAIResponsesProvider(name, baseURL, apiKey, model string, contextWindow, maxTokens int, timeout time.Duration) *OpenAIResponsesProvider {
	if name == "" {
		name = "openai-responses"
	}
	if baseURL == "" {
		baseURL = "https://api.openai.com/v1"
	}
	if contextWindow <= 0 {
		contextWindow = 128000
	}
	if maxTokens <= 0 {
		maxTokens = 16384
	}
	if timeout <= 0 {
		timeout = 180 * time.Second
	}
	return &OpenAIResponsesProvider{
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

func (p *OpenAIResponsesProvider) Name() string       { return p.name }
func (p *OpenAIResponsesProvider) ContextWindow() int { return p.contextWindow }

func (p *OpenAIResponsesProvider) endpoint() string {
	if strings.HasSuffix(p.baseURL, "/responses") {
		return p.baseURL
	}
	if strings.HasSuffix(p.baseURL, "/v1") {
		return p.baseURL + "/responses"
	}
	return p.baseURL + "/v1/responses"
}

func (p *OpenAIResponsesProvider) buildPayload(req ChatRequest) ([]byte, string, error) {
	model := req.Model
	if model == "" {
		model = p.model
	}
	var input []map[string]any
	for _, m := range req.Messages {
		switch m.Role {
		case RoleUser:
			hasImg := false
			for _, b := range m.Content {
				if b.Type == "image" && b.DataURL() != "" {
					hasImg = true
					break
				}
			}
			if !hasImg {
				input = append(input, map[string]any{"role": "user", "content": m.PlainText()})
			} else {
				var parts []map[string]any
				for _, b := range m.Content {
					switch b.Type {
					case "text":
						if b.Text != "" {
							parts = append(parts, map[string]any{"type": "input_text", "text": b.Text})
						}
					case "image":
						if url := b.DataURL(); url != "" {
							part := map[string]any{"type": "input_image", "image_url": url}
							if d := strings.TrimSpace(b.ImageDetail); d != "" {
								part["detail"] = d
							}
							parts = append(parts, part)
						}
					}
				}
				input = append(input, map[string]any{"role": "user", "content": parts})
			}
		case RoleAssistant:
			if txt := m.PlainText(); txt != "" {
				input = append(input, map[string]any{"role": "assistant", "content": txt})
			}
			for _, b := range m.Content {
				if b.Type == "tool_use" {
					input = append(input, map[string]any{
						"type":      "function_call",
						"call_id":   b.ToolCallID,
						"name":      b.ToolName,
						"arguments": b.Arguments,
					})
				}
			}
		case RoleTool:
			for _, b := range m.Content {
				if b.Type == "tool_result" {
					input = append(input, map[string]any{
						"type":    "function_call_output",
						"call_id": b.ToolCallID,
						"output":  b.Text,
					})
				}
			}
		}
	}
	var tools []map[string]any
	for _, t := range req.Tools {
		tools = append(tools, map[string]any{
			"type":        "function",
			"name":        t.Name,
			"description": t.Description,
			"parameters":  t.Parameters,
		})
	}
	maxTok := req.MaxTokens
	if maxTok <= 0 {
		maxTok = p.maxTokens
	}
	body := map[string]any{
		"model":             model,
		"input":             input,
		"stream":            true,
		"max_output_tokens": maxTok,
	}
	if req.SystemPrompt != "" {
		body["instructions"] = req.SystemPrompt
	}
	if len(tools) > 0 {
		body["tools"] = tools
	}
	if req.PromptCacheKey != "" {
		body["prompt_cache_key"] = req.PromptCacheKey
	}
	if req.ReasoningEffort != "" {
		body["reasoning"] = map[string]any{"effort": req.ReasoningEffort}
	}
	if req.Temperature != nil {
		body["temperature"] = *req.Temperature
	}
	raw, err := json.Marshal(body)
	return raw, model, err
}

func (p *OpenAIResponsesProvider) Stream(ctx context.Context, req ChatRequest, onChunk func(StreamChunk) error) (*Message, Usage, error) {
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

func (p *OpenAIResponsesProvider) streamOnce(ctx context.Context, model string, payload []byte, onChunk func(StreamChunk) error) (*Message, Usage, error) {
	reqCtx, guard := newIdleGuard(ctx, p.idleTimeout)
	defer guard.stop()

	httpReq, err := http.NewRequestWithContext(reqCtx, http.MethodPost, p.endpoint(), bytes.NewReader(payload))
	if err != nil {
		return nil, Usage{}, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Accept", "text/event-stream")
	if p.apiKey != "" {
		httpReq.Header.Set("Authorization", "Bearer "+p.apiKey)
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

	var textBuf, thinkBuf strings.Builder
	type callAcc struct {
		callID      string
		name        string
		outputIndex int
		args        strings.Builder
	}
	calls := make(map[string]*callAcc)
	callsByIdx := make(map[int]*callAcc)
	var callOrder []string
	var usage Usage
	completed := false
	status := ""

	ensureCall := func(itemID, callID, name string, outputIdx int, args string) *callAcc {
		key := itemID
		if key == "" {
			key = callID
		}
		if key == "" {
			key = fmt.Sprintf("idx_%d", outputIdx)
		}
		acc, ok := calls[key]
		if !ok {
			acc = &callAcc{callID: callID, name: name, outputIndex: outputIdx}
			calls[key] = acc
			callsByIdx[outputIdx] = acc
			callOrder = append(callOrder, key)
		} else {
			if acc.callID == "" && callID != "" {
				acc.callID = callID
			}
			if acc.name == "" && name != "" {
				acc.name = name
			}
		}
		if args != "" && acc.args.Len() == 0 {
			acc.args.WriteString(args)
		}
		return acc
	}

	bodyReader := &idleReader{r: resp.Body, ctx: reqCtx, guard: guard}
	err = readSSE(bodyReader, func(eventName, data string) error {
		if data == "[DONE]" {
			completed = true
			return errStopSSE
		}
		var ev struct {
			Type        string `json:"type"`
			Delta       string `json:"delta"`
			Text        string `json:"text"`
			ItemID      string `json:"item_id"`
			OutputIndex int    `json:"output_index"`
			Item        *struct {
				ID        string `json:"id"`
				Type      string `json:"type"`
				CallID    string `json:"call_id"`
				Name      string `json:"name"`
				Arguments string `json:"arguments"`
				Content   []struct {
					Type string `json:"type"`
					Text string `json:"text"`
				} `json:"content"`
			} `json:"item"`
			Arguments string `json:"arguments"`
			Response  *struct {
				Status string `json:"status"`
				Output []struct {
					ID        string `json:"id"`
					Type      string `json:"type"`
					CallID    string `json:"call_id"`
					Name      string `json:"name"`
					Arguments string `json:"arguments"`
					Content   []struct {
						Type string `json:"type"`
						Text string `json:"text"`
					} `json:"content"`
				} `json:"output"`
				Usage *struct {
					InputTokens        int `json:"input_tokens"`
					OutputTokens       int `json:"output_tokens"`
					InputTokensDetails struct {
						CachedTokens int `json:"cached_tokens"`
					} `json:"input_tokens_details"`
				} `json:"usage"`
			} `json:"response"`
			Error *struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if err := json.Unmarshal([]byte(data), &ev); err != nil {
			return &StreamDropError{Cause: fmt.Errorf("invalid responses SSE JSON: %w", err)}
		}
		evType := ev.Type
		if evType == "" {
			evType = eventName
		}
		switch evType {
		case "response.output_text.delta":
			if ev.Delta != "" {
				textBuf.WriteString(ev.Delta)
				if onChunk != nil {
					return onChunk(StreamChunk{TextDelta: ev.Delta})
				}
			}
		case "response.output_text.done":
			if ev.Text != "" && textBuf.Len() == 0 {
				textBuf.WriteString(ev.Text)
				if onChunk != nil {
					return onChunk(StreamChunk{TextDelta: ev.Text})
				}
			}
		case "response.reasoning_summary_text.delta", "response.reasoning_text.delta":
			if ev.Delta != "" {
				thinkBuf.WriteString(ev.Delta)
				if onChunk != nil {
					return onChunk(StreamChunk{ThinkingDelta: ev.Delta})
				}
			}
		case "response.output_item.added":
			if ev.Item != nil && ev.Item.Type == "function_call" {
				ensureCall(ev.Item.ID, ev.Item.CallID, ev.Item.Name, ev.OutputIndex, ev.Item.Arguments)
			}
		case "response.output_item.done":
			if ev.Item != nil {
				switch ev.Item.Type {
				case "function_call":
					ensureCall(ev.Item.ID, ev.Item.CallID, ev.Item.Name, ev.OutputIndex, ev.Item.Arguments)
				case "message":
					if textBuf.Len() == 0 {
						for _, c := range ev.Item.Content {
							if c.Type == "output_text" && c.Text != "" {
								textBuf.WriteString(c.Text)
								if onChunk != nil {
									if err := onChunk(StreamChunk{TextDelta: c.Text}); err != nil {
										return err
									}
								}
							}
						}
					}
				}
			}
		case "response.function_call_arguments.delta":
			if ev.Delta != "" {
				acc, ok := calls[ev.ItemID]
				if !ok {
					acc, ok = callsByIdx[ev.OutputIndex]
				}
				if ok {
					acc.args.WriteString(ev.Delta)
				}
			}
		case "response.function_call_arguments.done":
			if ev.Arguments != "" {
				acc, ok := calls[ev.ItemID]
				if !ok {
					acc, ok = callsByIdx[ev.OutputIndex]
				}
				if ok && acc.args.Len() == 0 {
					acc.args.WriteString(ev.Arguments)
				}
			}
		case "response.completed", "response.incomplete":
			completed = true
			if ev.Response != nil {
				status = ev.Response.Status
				// Fallback extraction if stream deltas were omitted by an upstream gateway.
				for oi, item := range ev.Response.Output {
					switch item.Type {
					case "function_call":
						ensureCall(item.ID, item.CallID, item.Name, oi, item.Arguments)
					case "message":
						if textBuf.Len() == 0 {
							for _, c := range item.Content {
								if c.Type == "output_text" && c.Text != "" {
									textBuf.WriteString(c.Text)
									if onChunk != nil {
										if err := onChunk(StreamChunk{TextDelta: c.Text}); err != nil {
											return err
										}
									}
								}
							}
						}
					}
				}
				if ev.Response.Usage != nil {
					usage = Usage{
						InputTokens:       ev.Response.Usage.InputTokens,
						CachedInputTokens: ev.Response.Usage.InputTokensDetails.CachedTokens,
						OutputTokens:      ev.Response.Usage.OutputTokens,
					}
					if onChunk != nil {
						u := usage
						if err := onChunk(StreamChunk{Usage: &u}); err != nil {
							return err
						}
					}
				}
			}
		case "response.failed", "error":
			msg := "responses stream failed"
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
	if !completed && textBuf.Len() == 0 && len(callOrder) == 0 {
		return nil, Usage{}, &StreamDropError{Cause: io.ErrUnexpectedEOF}
	}

	msg := &Message{Role: RoleAssistant}
	if thinkBuf.Len() > 0 {
		msg.Content = append(msg.Content, ContentBlock{Type: "thinking", Text: thinkBuf.String()})
	}
	if textBuf.Len() > 0 {
		msg.Content = append(msg.Content, ContentBlock{Type: "text", Text: textBuf.String()})
	}
	for _, key := range callOrder {
		acc := calls[key]
		args := acc.args.String()
		if args == "" {
			args = "{}"
		}
		block := ContentBlock{
			Type:       "tool_use",
			ToolCallID: acc.callID,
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
	if status == "incomplete" {
		stop = "max_tokens"
	} else if len(callOrder) > 0 {
		stop = "tool_use"
	}
	if onChunk != nil {
		if err := onChunk(StreamChunk{StopReason: stop}); err != nil {
			return nil, Usage{}, err
		}
	}
	return msg, usage, nil
}
