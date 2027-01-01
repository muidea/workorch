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

// GeminiProvider implements streaming over Gemini streamGenerateContent?alt=sse.
type GeminiProvider struct {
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

// NewGeminiProvider constructs a Gemini SSE streaming provider.
func NewGeminiProvider(name, baseURL, apiKey, model string, contextWindow, maxTokens int, timeout time.Duration) *GeminiProvider {
	if name == "" {
		name = "gemini"
	}
	if baseURL == "" {
		baseURL = "https://generativelanguage.googleapis.com"
	}
	if contextWindow <= 0 {
		contextWindow = 1000000
	}
	if maxTokens <= 0 {
		maxTokens = 16384
	}
	if timeout <= 0 {
		timeout = 180 * time.Second
	}
	return &GeminiProvider{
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

func (p *GeminiProvider) Name() string       { return p.name }
func (p *GeminiProvider) ContextWindow() int { return p.contextWindow }

func (p *GeminiProvider) endpoint(model string) string {
	return fmt.Sprintf("%s/v1beta/models/%s:streamGenerateContent?alt=sse", p.baseURL, model)
}

func (p *GeminiProvider) buildPayload(req ChatRequest) ([]byte, string, error) {
	model := req.Model
	if model == "" {
		model = p.model
	}
	var contents []map[string]any
	appendUserParts := func(parts []map[string]any) {
		if len(parts) == 0 {
			return
		}
		if len(contents) > 0 && contents[len(contents)-1]["role"] == "user" {
			if prev, ok := contents[len(contents)-1]["parts"].([]map[string]any); ok {
				contents[len(contents)-1]["parts"] = append(prev, parts...)
				return
			}
		}
		contents = append(contents, map[string]any{
			"role":  "user",
			"parts": parts,
		})
	}
	for _, m := range req.Messages {
		switch m.Role {
		case RoleUser:
			var parts []map[string]any
			for _, b := range m.Content {
				switch b.Type {
				case "text":
					if b.Text != "" {
						parts = append(parts, map[string]any{"text": b.Text})
					}
				case "image":
					if mime, data, ok := b.Base64Parts(); ok {
						parts = append(parts, map[string]any{
							"inlineData": map[string]any{
								"mimeType": mime,
								"data":     data,
							},
						})
					} else if u := strings.TrimSpace(b.ImageURL); u != "" {
						mime := strings.TrimSpace(b.MIMEType)
						if mime == "" {
							mime = "image/png"
						}
						parts = append(parts, map[string]any{
							"fileData": map[string]any{
								"mimeType": mime,
								"fileUri":  u,
							},
						})
					}
				}
			}
			if len(parts) == 0 {
				parts = append(parts, map[string]any{"text": m.PlainText()})
			}
			appendUserParts(parts)
		case RoleAssistant:
			var parts []map[string]any
			for _, b := range m.Content {
				switch b.Type {
				case "text":
					parts = append(parts, map[string]any{"text": b.Text})
				case "tool_use":
					parts = append(parts, map[string]any{
						"functionCall": map[string]any{
							"name": b.ToolName,
							"args": marshalRawOrEmpty(b.Arguments),
						},
					})
				}
			}
			contents = append(contents, map[string]any{"role": "model", "parts": parts})
		case RoleTool:
			var parts []map[string]any
			for _, b := range m.Content {
				if b.Type == "tool_result" {
					parts = append(parts, map[string]any{
						"functionResponse": map[string]any{
							"name":     b.ToolName,
							"response": map[string]any{"output": b.Text, "is_error": b.IsError},
						},
					})
				}
			}
			appendUserParts(parts)
		}
	}
	body := map[string]any{"contents": contents}
	if req.SystemPrompt != "" {
		body["systemInstruction"] = map[string]any{
			"parts": []map[string]any{{"text": req.SystemPrompt}},
		}
	}
	if len(req.Tools) > 0 {
		var decls []map[string]any
		for _, t := range req.Tools {
			decls = append(decls, map[string]any{
				"name":        t.Name,
				"description": t.Description,
				"parameters":  t.Parameters,
			})
		}
		body["tools"] = []map[string]any{{"functionDeclarations": decls}}
	}
	maxTok := req.MaxTokens
	if maxTok <= 0 {
		maxTok = p.maxTokens
	}
	genCfg := map[string]any{"maxOutputTokens": maxTok}
	if req.Temperature != nil {
		genCfg["temperature"] = *req.Temperature
	}
	body["generationConfig"] = genCfg
	raw, err := json.Marshal(body)
	return raw, model, err
}

func (p *GeminiProvider) Stream(ctx context.Context, req ChatRequest, onChunk func(StreamChunk) error) (*Message, Usage, error) {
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

func (p *GeminiProvider) streamOnce(ctx context.Context, model string, payload []byte, onChunk func(StreamChunk) error) (*Message, Usage, error) {
	reqCtx, guard := newIdleGuard(ctx, p.idleTimeout)
	defer guard.stop()

	httpReq, err := http.NewRequestWithContext(reqCtx, http.MethodPost, p.endpoint(model), bytes.NewReader(payload))
	if err != nil {
		return nil, Usage{}, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Accept", "text/event-stream")
	if p.apiKey != "" {
		httpReq.Header.Set("x-goog-api-key", p.apiKey)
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
	var toolCalls []ContentBlock
	var usage Usage
	finishReason := ""

	bodyReader := &idleReader{r: resp.Body, ctx: reqCtx, guard: guard}
	err = readSSE(bodyReader, func(_, data string) error {
		var ev struct {
			Candidates []struct {
				Content struct {
					Parts []struct {
						Text         string `json:"text"`
						Thought      bool   `json:"thought"`
						FunctionCall *struct {
							Name string          `json:"name"`
							Args json.RawMessage `json:"args"`
						} `json:"functionCall"`
					} `json:"parts"`
				} `json:"content"`
				FinishReason string `json:"finishReason"`
			} `json:"candidates"`
			UsageMetadata *struct {
				PromptTokenCount        int `json:"promptTokenCount"`
				CachedContentTokenCount int `json:"cachedContentTokenCount"`
				CandidatesTokenCount    int `json:"candidatesTokenCount"`
			} `json:"usageMetadata"`
		}
		if err := json.Unmarshal([]byte(data), &ev); err != nil {
			return &StreamDropError{Cause: fmt.Errorf("invalid gemini SSE JSON: %w", err)}
		}
		if ev.UsageMetadata != nil {
			usage = Usage{
				InputTokens:       ev.UsageMetadata.PromptTokenCount,
				CachedInputTokens: ev.UsageMetadata.CachedContentTokenCount,
				OutputTokens:      ev.UsageMetadata.CandidatesTokenCount,
			}
		}
		for _, cand := range ev.Candidates {
			for _, part := range cand.Content.Parts {
				if part.FunctionCall != nil {
					args := string(part.FunctionCall.Args)
					if args == "" {
						args = "{}"
					}
					b := ContentBlock{
						Type:       "tool_use",
						ToolCallID: fmt.Sprintf("gem_call_%d", len(toolCalls)+1),
						ToolName:   part.FunctionCall.Name,
						Arguments:  args,
					}
					toolCalls = append(toolCalls, b)
					if onChunk != nil {
						bc := b
						if err := onChunk(StreamChunk{ToolCallDelta: &bc}); err != nil {
							return err
						}
					}
					continue
				}
				if part.Text == "" {
					continue
				}
				if part.Thought {
					thinkBuf.WriteString(part.Text)
					if onChunk != nil {
						if err := onChunk(StreamChunk{ThinkingDelta: part.Text}); err != nil {
							return err
						}
					}
				} else {
					textBuf.WriteString(part.Text)
					if onChunk != nil {
						if err := onChunk(StreamChunk{TextDelta: part.Text}); err != nil {
							return err
						}
					}
				}
			}
			if cand.FinishReason != "" {
				finishReason = cand.FinishReason
			}
		}
		return nil
	})
	if err != nil {
		return nil, Usage{}, err
	}
	if finishReason == "" && textBuf.Len() == 0 && thinkBuf.Len() == 0 && len(toolCalls) == 0 {
		return nil, Usage{}, &StreamDropError{Cause: io.ErrUnexpectedEOF}
	}

	msg := &Message{Role: RoleAssistant}
	if thinkBuf.Len() > 0 {
		msg.Content = append(msg.Content, ContentBlock{Type: "thinking", Text: thinkBuf.String()})
	}
	if textBuf.Len() > 0 {
		msg.Content = append(msg.Content, ContentBlock{Type: "text", Text: textBuf.String()})
	}
	msg.Content = append(msg.Content, toolCalls...)

	stop := "end_turn"
	if finishReason == "MAX_TOKENS" {
		stop = "max_tokens"
	} else if len(toolCalls) > 0 {
		stop = "tool_use"
	}
	if onChunk != nil {
		u := usage
		if err := onChunk(StreamChunk{Usage: &u, StopReason: stop}); err != nil {
			return nil, Usage{}, err
		}
	}
	return msg, usage, nil
}
