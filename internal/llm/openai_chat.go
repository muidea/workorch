package llm

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"time"
)

const (
	maxSSELineBytes   = 4 * 1024 * 1024
	maxErrorBodyBytes = 1 * 1024 * 1024
)

// OpenAIChatProvider implements streaming over /v1/chat/completions
// (compatible with OpenAI, DeepSeek, and ai-proxy).
type OpenAIChatProvider struct {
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

// NewOpenAIChatProvider constructs a chat-completions streaming provider.
func NewOpenAIChatProvider(name, baseURL, apiKey, model string, contextWindow, maxTokens int, timeout time.Duration) *OpenAIChatProvider {
	if name == "" {
		name = "openai"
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
	return &OpenAIChatProvider{
		name:          name,
		baseURL:       strings.TrimRight(baseURL, "/"),
		apiKey:        apiKey,
		model:         model,
		contextWindow: contextWindow,
		maxTokens:     maxTokens,
		idleTimeout:   timeout,
		client:        &http.Client{},
	}
}

func (p *OpenAIChatProvider) Name() string       { return p.name }
func (p *OpenAIChatProvider) ContextWindow() int { return p.contextWindow }

func (p *OpenAIChatProvider) endpoint() string {
	if strings.HasSuffix(p.baseURL, "/chat/completions") {
		return p.baseURL
	}
	if strings.HasSuffix(p.baseURL, "/v1") {
		return p.baseURL + "/chat/completions"
	}
	return p.baseURL + "/v1/chat/completions"
}

type oaiChatReq struct {
	Model           string         `json:"model"`
	Messages        []oaiChatMsg   `json:"messages"`
	Tools           []oaiToolDef   `json:"tools,omitempty"`
	Stream          bool           `json:"stream"`
	StreamOptions   *oaiStreamOpts `json:"stream_options,omitempty"`
	MaxTokens       int            `json:"max_tokens,omitempty"`
	Temperature     *float64       `json:"temperature,omitempty"`
	ReasoningEffort string         `json:"reasoning_effort,omitempty"`
	PromptCacheKey  string         `json:"prompt_cache_key,omitempty"`
}

type oaiStreamOpts struct {
	IncludeUsage bool `json:"include_usage"`
}

type oaiChatMsg struct {
	Role             string        `json:"role"`
	Content          any           `json:"content,omitempty"`
	ToolCalls        []oaiToolCall `json:"tool_calls,omitempty"`
	ToolCallID       string        `json:"tool_call_id,omitempty"`
	ReasoningContent string        `json:"reasoning_content,omitempty"`
}

type oaiToolDef struct {
	Type     string     `json:"type"`
	Function oaiFuncDef `json:"function"`
}

type oaiFuncDef struct {
	Name        string         `json:"name"`
	Description string         `json:"description,omitempty"`
	Parameters  map[string]any `json:"parameters,omitempty"`
}

type oaiToolCall struct {
	Index    int         `json:"index,omitempty"`
	ID       string      `json:"id,omitempty"`
	Type     string      `json:"type,omitempty"`
	Function oaiFuncCall `json:"function"`
}

type oaiFuncCall struct {
	Name      string `json:"name,omitempty"`
	Arguments string `json:"arguments,omitempty"`
}

func (p *OpenAIChatProvider) buildPayload(req ChatRequest) ([]byte, string, error) {
	model := req.Model
	if model == "" {
		model = p.model
	}
	msgs := make([]oaiChatMsg, 0, len(req.Messages)+1)
	if req.SystemPrompt != "" {
		msgs = append(msgs, oaiChatMsg{Role: "system", Content: req.SystemPrompt})
	}
	for _, m := range req.Messages {
		switch m.Role {
		case RoleSystem:
			msgs = append(msgs, oaiChatMsg{Role: "system", Content: m.PlainText()})
		case RoleUser:
			msgs = append(msgs, oaiChatMsg{Role: "user", Content: m.PlainText()})
		case RoleAssistant:
			var text, thinking strings.Builder
			var calls []oaiToolCall
			for _, b := range m.Content {
				switch b.Type {
				case "text":
					text.WriteString(b.Text)
				case "thinking":
					thinking.WriteString(b.Text)
				case "tool_use":
					calls = append(calls, oaiToolCall{
						ID:   b.ToolCallID,
						Type: "function",
						Function: oaiFuncCall{
							Name:      b.ToolName,
							Arguments: b.Arguments,
						},
					})
				}
			}
			om := oaiChatMsg{Role: "assistant", ToolCalls: calls}
			if text.Len() > 0 {
				om.Content = text.String()
			}
			if thinking.Len() > 0 {
				om.ReasoningContent = thinking.String()
			}
			msgs = append(msgs, om)
		case RoleTool:
			for _, b := range m.Content {
				if b.Type == "tool_result" {
					msgs = append(msgs, oaiChatMsg{
						Role:       "tool",
						ToolCallID: b.ToolCallID,
						Content:    b.Text,
					})
				}
			}
		}
	}

	var tools []oaiToolDef
	for _, t := range req.Tools {
		tools = append(tools, oaiToolDef{
			Type: "function",
			Function: oaiFuncDef{
				Name:        t.Name,
				Description: t.Description,
				Parameters:  t.Parameters,
			},
		})
	}
	maxTok := req.MaxTokens
	if maxTok <= 0 {
		maxTok = p.maxTokens
	}
	payload := oaiChatReq{
		Model:           model,
		Messages:        msgs,
		Tools:           tools,
		Stream:          true,
		StreamOptions:   &oaiStreamOpts{IncludeUsage: true},
		MaxTokens:       maxTok,
		Temperature:     req.Temperature,
		ReasoningEffort: req.ReasoningEffort,
		PromptCacheKey:  req.PromptCacheKey,
	}
	raw, err := json.Marshal(payload)
	return raw, model, err
}

func (p *OpenAIChatProvider) Stream(ctx context.Context, req ChatRequest, onChunk func(StreamChunk) error) (*Message, Usage, error) {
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

type oaiStreamEvent struct {
	Choices []struct {
		Delta struct {
			Content          string        `json:"content"`
			ReasoningContent string        `json:"reasoning_content"`
			ToolCalls        []oaiToolCall `json:"tool_calls"`
		} `json:"delta"`
		FinishReason string `json:"finish_reason"`
	} `json:"choices"`
	Usage *struct {
		PromptTokens        int `json:"prompt_tokens"`
		CompletionTokens    int `json:"completion_tokens"`
		PromptCacheHitToken int `json:"prompt_cache_hit_tokens"` // DeepSeek
		PromptTokensDetails struct {
			CachedTokens int `json:"cached_tokens"` // OpenAI
		} `json:"prompt_tokens_details"`
	} `json:"usage"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
}

func (p *OpenAIChatProvider) streamOnce(ctx context.Context, model string, payload []byte, onChunk func(StreamChunk) error) (*Message, Usage, error) {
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
	type toolAcc struct {
		id   string
		name string
		args strings.Builder
	}
	calls := make(map[int]*toolAcc)
	var usage Usage
	sawDone := false
	finishReason := ""

	bodyReader := &idleReader{r: resp.Body, ctx: reqCtx, guard: guard}
	err = readSSE(bodyReader, func(_, data string) error {
		if data == "[DONE]" {
			sawDone = true
			return errStopSSE
		}
		var ev oaiStreamEvent
		if err := json.Unmarshal([]byte(data), &ev); err != nil {
			return &StreamDropError{Cause: fmt.Errorf("invalid chat SSE JSON: %w", err)}
		}
		if ev.Error != nil && ev.Error.Message != "" {
			return &StreamDropError{Cause: fmt.Errorf("upstream SSE error: %s", ev.Error.Message)}
		}
		if ev.Usage != nil {
			cached := ev.Usage.PromptTokensDetails.CachedTokens
			if ev.Usage.PromptCacheHitToken > cached {
				cached = ev.Usage.PromptCacheHitToken
			}
			usage = Usage{
				InputTokens:       ev.Usage.PromptTokens,
				CachedInputTokens: cached,
				OutputTokens:      ev.Usage.CompletionTokens,
			}
			if onChunk != nil {
				u := usage
				if err := onChunk(StreamChunk{Usage: &u}); err != nil {
					return err
				}
			}
		}
		for _, ch := range ev.Choices {
			if ch.Delta.ReasoningContent != "" {
				thinkBuf.WriteString(ch.Delta.ReasoningContent)
				if onChunk != nil {
					if err := onChunk(StreamChunk{ThinkingDelta: ch.Delta.ReasoningContent}); err != nil {
						return err
					}
				}
			}
			if ch.Delta.Content != "" {
				textBuf.WriteString(ch.Delta.Content)
				if onChunk != nil {
					if err := onChunk(StreamChunk{TextDelta: ch.Delta.Content}); err != nil {
						return err
					}
				}
			}
			for _, tc := range ch.Delta.ToolCalls {
				acc, ok := calls[tc.Index]
				if !ok {
					acc = &toolAcc{}
					calls[tc.Index] = acc
				}
				if tc.ID != "" {
					acc.id = tc.ID
				}
				if tc.Function.Name != "" {
					acc.name += tc.Function.Name
				}
				if tc.Function.Arguments != "" {
					acc.args.WriteString(tc.Function.Arguments)
				}
			}
			if ch.FinishReason != "" {
				finishReason = ch.FinishReason
			}
		}
		return nil
	})
	if err != nil {
		return nil, Usage{}, err
	}
	if !sawDone && finishReason == "" && textBuf.Len() == 0 && len(calls) == 0 {
		return nil, Usage{}, &StreamDropError{Cause: io.ErrUnexpectedEOF}
	}

	msg := &Message{Role: RoleAssistant}
	if thinkBuf.Len() > 0 {
		msg.Content = append(msg.Content, ContentBlock{Type: "thinking", Text: thinkBuf.String()})
	}
	if textBuf.Len() > 0 {
		msg.Content = append(msg.Content, ContentBlock{Type: "text", Text: textBuf.String()})
	}
	indices := make([]int, 0, len(calls))
	for idx := range calls {
		indices = append(indices, idx)
	}
	sort.Ints(indices)
	for _, idx := range indices {
		acc := calls[idx]
		block := ContentBlock{
			Type:       "tool_use",
			ToolCallID: acc.id,
			ToolName:   acc.name,
			Arguments:  acc.args.String(),
		}
		if block.Arguments == "" {
			block.Arguments = "{}"
		}
		msg.Content = append(msg.Content, block)
		if onChunk != nil {
			b := block
			if err := onChunk(StreamChunk{ToolCallDelta: &b}); err != nil {
				return nil, Usage{}, err
			}
		}
	}

	stop := mapFinishReason(finishReason, len(calls) > 0)
	if onChunk != nil {
		if err := onChunk(StreamChunk{StopReason: stop}); err != nil {
			return nil, Usage{}, err
		}
	}
	return msg, usage, nil
}

func mapFinishReason(raw string, hasTools bool) string {
	switch raw {
	case "length", "max_tokens":
		return "max_tokens"
	case "tool_calls", "function_call":
		return "tool_use"
	default:
		if hasTools {
			return "tool_use"
		}
		return "end_turn"
	}
}

var errStopSSE = fmt.Errorf("stop sse")

// readSSE parses standard Server-Sent Events (event: / data: lines delimited by blank lines).
func readSSE(r io.Reader, handle func(event, data string) error) error {
	br := bufio.NewReaderSize(r, 64*1024)
	var eventName string
	var dataLines []string

	flush := func() error {
		if len(dataLines) == 0 {
			eventName = ""
			return nil
		}
		data := strings.Join(dataLines, "\n")
		ev := eventName
		eventName = ""
		dataLines = dataLines[:0]
		return handle(ev, data)
	}

	for {
		line, err := readLineBounded(br, maxSSELineBytes)
		if line != "" {
			line = strings.TrimRight(line, "\r\n")
			switch {
			case line == "":
				if ferr := flush(); ferr != nil {
					if ferr == errStopSSE {
						return nil
					}
					return ferr
				}
			case strings.HasPrefix(line, ":"):
				// comment / heartbeat
			case strings.HasPrefix(line, "event:"):
				eventName = strings.TrimSpace(strings.TrimPrefix(line, "event:"))
			case strings.HasPrefix(line, "data:"):
				dataLines = append(dataLines, strings.TrimSpace(strings.TrimPrefix(line, "data:")))
			}
		}
		if err != nil {
			if err == io.EOF {
				if ferr := flush(); ferr != nil && ferr != errStopSSE {
					return ferr
				}
				return nil
			}
			return &StreamDropError{Cause: err}
		}
	}
}

func readLineBounded(br *bufio.Reader, limit int) (string, error) {
	var buf []byte
	for {
		frag, err := br.ReadSlice('\n')
		if len(buf)+len(frag) > limit {
			return "", fmt.Errorf("SSE line exceeds %d bytes", limit)
		}
		buf = append(buf, frag...)
		if err == bufio.ErrBufferFull {
			continue
		}
		return string(buf), err
	}
}
