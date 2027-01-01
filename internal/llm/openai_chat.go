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

	"github.com/muidea/workorch/internal/netproxy"
)

const (
	maxSSELineBytes   = 4 * 1024 * 1024
	maxErrorBodyBytes = 1 * 1024 * 1024
)

// OpenAIChatOptions holds optional sampling and DeepSeek Chat Completions extensions.
type OpenAIChatOptions struct {
	Protocol    string // wire protocol ("openai" | "deepseek" | "ai-proxy")
	Temperature *float64
	TopP        *float64
	StrictTools bool
	WebSearch   bool
	ReadURL     bool
	SafetyCheck string // "" | "low" | "high"
	AutoTitle   bool
	UserID      string
}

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
	opts          OpenAIChatOptions
}

// SetChatOptions updates optional sampling and DeepSeek extension settings.
func (p *OpenAIChatProvider) SetChatOptions(opts OpenAIChatOptions) {
	p.opts = opts
}

func (p *OpenAIChatProvider) isDeepSeek() bool {
	return strings.EqualFold(p.opts.Protocol, "deepseek") ||
		strings.EqualFold(p.name, "deepseek") ||
		strings.Contains(strings.ToLower(p.baseURL), "deepseek.com")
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
		client:        netproxy.NewHTTPClient(0),
	}
}

func (p *OpenAIChatProvider) Name() string       { return p.name }
func (p *OpenAIChatProvider) ContextWindow() int { return p.contextWindow }

func (p *OpenAIChatProvider) endpoint() string {
	if strings.HasSuffix(p.baseURL, "/chat/completions") {
		return p.baseURL
	}
	if strings.HasSuffix(p.baseURL, "/v1") || strings.HasSuffix(p.baseURL, "/beta") {
		return p.baseURL + "/chat/completions"
	}
	return p.baseURL + "/v1/chat/completions"
}

type oaiThinking struct {
	Type string `json:"type"` // "enabled" | "disabled"
}

type oaiResponseFormat struct {
	Type string `json:"type"` // "text" | "json_object"
}

type oaiSafetyCheck struct {
	Level string `json:"level"` // "low" | "high"
}

type oaiTitleOpt struct {
	Enabled bool `json:"enabled"`
}

type oaiChatReq struct {
	Model           string             `json:"model"`
	Messages        []oaiChatMsg       `json:"messages"`
	Tools           []any              `json:"tools,omitempty"`
	Stream          bool               `json:"stream"`
	StreamOptions   *oaiStreamOpts     `json:"stream_options,omitempty"`
	MaxTokens       int                `json:"max_tokens,omitempty"`
	Temperature     *float64           `json:"temperature,omitempty"`
	TopP            *float64           `json:"top_p,omitempty"`
	Stop            []string           `json:"stop,omitempty"`
	ResponseFormat  *oaiResponseFormat `json:"response_format,omitempty"`
	Thinking        *oaiThinking       `json:"thinking,omitempty"`
	ReasoningEffort string             `json:"reasoning_effort,omitempty"`
	SafetyCheck     *oaiSafetyCheck    `json:"safety_check,omitempty"`
	Title           *oaiTitleOpt       `json:"title,omitempty"`
	PromptCacheKey  string             `json:"prompt_cache_key,omitempty"`
	UserID          string             `json:"user_id,omitempty"`
}

type oaiStreamOpts struct {
	IncludeUsage bool `json:"include_usage"`
}

type oaiChatMsg struct {
	Role             string            `json:"role"`
	Content          any               `json:"content"`
	ToolCalls        []oaiToolCall     `json:"tool_calls,omitempty"`
	ToolCallID       string            `json:"tool_call_id,omitempty"`
	ReasoningContent string            `json:"reasoning_content,omitempty"`
	ServerToolCalls  []json.RawMessage `json:"server_tool_calls,omitempty"`
}

type oaiToolDef struct {
	Type     string     `json:"type"`
	Function oaiFuncDef `json:"function"`
}

type oaiFuncDef struct {
	Name        string         `json:"name"`
	Description string         `json:"description,omitempty"`
	Parameters  map[string]any `json:"parameters,omitempty"`
	Strict      bool           `json:"strict,omitempty"`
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

func sanitizeDeepSeekUserID(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	var b strings.Builder
	b.Grow(min(len(raw), 512))
	for _, r := range raw {
		if b.Len() >= 512 {
			break
		}
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' || r == '-' {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	return b.String()
}

func buildOpenAIContentParts(blocks []ContentBlock) any {
	hasRich := false
	for _, b := range blocks {
		if b.Type == "image" || b.Type == "file" {
			hasRich = true
			break
		}
	}
	if !hasRich {
		var text strings.Builder
		for _, b := range blocks {
			if b.Type == "text" {
				text.WriteString(b.Text)
			}
		}
		return text.String()
	}
	parts := make([]any, 0, len(blocks))
	for _, b := range blocks {
		switch b.Type {
		case "text":
			if b.Text != "" {
				parts = append(parts, map[string]any{"type": "text", "text": b.Text})
			}
		case "image":
			if url := b.DataURL(); url != "" {
				img := map[string]any{"url": url}
				if d := strings.TrimSpace(b.ImageDetail); d != "" {
					img["detail"] = d
				}
				parts = append(parts, map[string]any{"type": "image_url", "image_url": img})
			}
		case "file":
			fid := strings.TrimSpace(b.FileID)
			fdata := strings.TrimSpace(b.FileData)
			if fid != "" && fdata == "" {
				parts = append(parts, map[string]any{"type": "file", "file_id": fid})
			} else if fdata != "" && fid == "" {
				fobj := map[string]any{"type": "file", "file_data": fdata}
				if fn := strings.TrimSpace(b.FileName); fn != "" {
					fobj["filename"] = fn
				}
				parts = append(parts, fobj)
			}
		}
	}
	if len(parts) == 0 {
		return ""
	}
	return parts
}

func deepCopyValue(v any) any {
	switch tv := v.(type) {
	case map[string]any:
		cp := make(map[string]any, len(tv))
		for k, val := range tv {
			cp[k] = deepCopyValue(val)
		}
		return cp
	case []any:
		cp := make([]any, len(tv))
		for i, val := range tv {
			cp[i] = deepCopyValue(val)
		}
		return cp
	case []string:
		cp := make([]string, len(tv))
		copy(cp, tv)
		return cp
	default:
		return v
	}
}

func makeTypeNullable(prop map[string]any) {
	tVal, ok := prop["type"]
	if !ok {
		return
	}
	switch tv := tVal.(type) {
	case string:
		if tv != "null" {
			prop["type"] = []any{tv, "null"}
		}
	case []any:
		for _, el := range tv {
			if s, ok := el.(string); ok && s == "null" {
				return
			}
		}
		prop["type"] = append(tv, "null")
	case []string:
		for _, s := range tv {
			if s == "null" {
				return
			}
		}
		out := make([]any, 0, len(tv)+1)
		for _, s := range tv {
			out = append(out, s)
		}
		out = append(out, "null")
		prop["type"] = out
	}
}

func normalizeStrictNode(node map[string]any) map[string]any {
	if node == nil {
		return nil
	}
	props, hasProps := node["properties"].(map[string]any)
	typ, _ := node["type"].(string)
	if typ == "object" || hasProps {
		node["additionalProperties"] = false
		reqSet := make(map[string]bool)
		switch r := node["required"].(type) {
		case []string:
			for _, k := range r {
				reqSet[k] = true
			}
		case []any:
			for _, el := range r {
				if k, ok := el.(string); ok {
					reqSet[k] = true
				}
			}
		}
		if hasProps {
			keys := make([]string, 0, len(props))
			for k := range props {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			for _, k := range keys {
				if pm, ok := props[k].(map[string]any); ok {
					pm = normalizeStrictNode(pm)
					if !reqSet[k] {
						makeTypeNullable(pm)
					}
					props[k] = pm
				}
			}
			node["required"] = keys
		}
	}
	if items, ok := node["items"].(map[string]any); ok {
		node["items"] = normalizeStrictNode(items)
	}
	return node
}

// normalizeStrictSchema returns a deep copy of raw normalized for OpenAI/DeepSeek strict tool mode:
// every object sets additionalProperties=false, and optional properties become nullable and required.
func normalizeStrictSchema(raw map[string]any) map[string]any {
	if raw == nil {
		return nil
	}
	cp := deepCopyValue(raw).(map[string]any)
	return normalizeStrictNode(cp)
}

func (p *OpenAIChatProvider) buildPayload(req ChatRequest) ([]byte, string, error) {
	model := req.Model
	if model == "" {
		model = p.model
	}
	isDS := p.isDeepSeek()
	msgs := make([]oaiChatMsg, 0, len(req.Messages)+1)
	if req.SystemPrompt != "" {
		msgs = append(msgs, oaiChatMsg{Role: "system", Content: req.SystemPrompt})
	}
	for _, m := range req.Messages {
		switch m.Role {
		case RoleSystem:
			msgs = append(msgs, oaiChatMsg{Role: "system", Content: m.PlainText()})
		case RoleUser:
			msgs = append(msgs, oaiChatMsg{Role: "user", Content: buildOpenAIContentParts(m.Content)})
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
			om := oaiChatMsg{
				Role:            "assistant",
				Content:         text.String(),
				ToolCalls:       calls,
				ServerToolCalls: m.ServerToolCalls,
			}
			if thinking.Len() > 0 {
				om.ReasoningContent = thinking.String()
			}
			msgs = append(msgs, om)
		case RoleTool:
			for _, b := range m.Content {
				if b.Type != "tool_result" {
					continue
				}
				var content any = b.Text
				if url := b.DataURL(); url != "" {
					img := map[string]any{"url": url}
					if d := strings.TrimSpace(b.ImageDetail); d != "" {
						img["detail"] = d
					}
					var parts []any
					if b.Text != "" {
						parts = append(parts, map[string]any{"type": "text", "text": b.Text})
					}
					parts = append(parts, map[string]any{"type": "image_url", "image_url": img})
					content = parts
				}
				msgs = append(msgs, oaiChatMsg{
					Role:       "tool",
					ToolCallID: b.ToolCallID,
					Content:    content,
				})
			}
		}
	}

	var tools []any
	for _, t := range req.Tools {
		strict := t.Strict || p.opts.StrictTools
		params := t.Parameters
		if strict {
			params = normalizeStrictSchema(params)
		}
		tools = append(tools, oaiToolDef{
			Type: "function",
			Function: oaiFuncDef{
				Name:        t.Name,
				Description: t.Description,
				Parameters:  params,
				Strict:      strict,
			},
		})
	}
	if isDS {
		if p.opts.WebSearch {
			tools = append(tools, map[string]any{"type": "deepseek_web_search"})
		}
		if p.opts.ReadURL {
			tools = append(tools, map[string]any{"type": "deepseek_read_url"})
		}
	}
	maxTok := req.MaxTokens
	if maxTok <= 0 {
		maxTok = p.maxTokens
	}
	temp := req.Temperature
	if temp == nil {
		temp = p.opts.Temperature
	}
	topP := req.TopP
	if topP == nil {
		topP = p.opts.TopP
	}
	payload := oaiChatReq{
		Model:         model,
		Messages:      msgs,
		Tools:         tools,
		Stream:        true,
		StreamOptions: &oaiStreamOpts{IncludeUsage: true},
		MaxTokens:     maxTok,
		Temperature:   temp,
		TopP:          topP,
		Stop:          req.Stop,
	}
	if rf := strings.TrimSpace(req.ResponseFormat); rf == "text" || rf == "json_object" {
		payload.ResponseFormat = &oaiResponseFormat{Type: rf}
	}
	effort := strings.ToLower(strings.TrimSpace(req.ReasoningEffort))
	if effort == "none" {
		payload.ReasoningEffort = "none"
		if isDS {
			payload.Thinking = &oaiThinking{Type: "disabled"}
		}
	} else if effort != "" {
		payload.ReasoningEffort = effort
		if isDS {
			payload.Thinking = &oaiThinking{Type: "enabled"}
		}
	}
	if isDS {
		uid := strings.TrimSpace(req.UserID)
		if uid == "" {
			uid = strings.TrimSpace(p.opts.UserID)
		}
		if uid == "" {
			uid = strings.TrimSpace(req.PromptCacheKey)
		}
		payload.UserID = sanitizeDeepSeekUserID(uid)
		if p.opts.SafetyCheck == "low" || p.opts.SafetyCheck == "high" {
			payload.SafetyCheck = &oaiSafetyCheck{Level: p.opts.SafetyCheck}
		}
		if req.EnableTitle || (p.opts.AutoTitle && len(req.Messages) == 1) {
			payload.Title = &oaiTitleOpt{Enabled: true}
		}
	} else {
		payload.PromptCacheKey = req.PromptCacheKey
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
			Content          string            `json:"content"`
			ReasoningContent string            `json:"reasoning_content"`
			Refusal          string            `json:"refusal"`
			Title            string            `json:"title"`
			Annotations      []json.RawMessage `json:"annotations"`
			ServerToolCalls  []json.RawMessage `json:"server_tool_calls"`
			ServerToolEvent  json.RawMessage   `json:"server_tool_event"`
			ToolCalls        []oaiToolCall     `json:"tool_calls"`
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
		CompletionTokensDetails struct {
			ReasoningTokens int `json:"reasoning_tokens"`
		} `json:"completion_tokens_details"`
		ServerToolUse *struct {
			ToolSearch      int `json:"tool_search"`
			ToolFetch       int `json:"tool_fetch"`
			ToolImageSearch int `json:"tool_image_search"`
		} `json:"server_tool_use"`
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

	var textBuf, thinkBuf, refusalBuf strings.Builder
	var title string
	var annotations, serverToolCalls []json.RawMessage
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
				ReasoningTokens:   ev.Usage.CompletionTokensDetails.ReasoningTokens,
			}
			if ev.Usage.ServerToolUse != nil {
				usage.ServerToolSearch = ev.Usage.ServerToolUse.ToolSearch
				usage.ServerToolFetch = ev.Usage.ServerToolUse.ToolFetch
				usage.ServerToolImageSearch = ev.Usage.ServerToolUse.ToolImageSearch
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
			if ch.Delta.Refusal != "" {
				refusalBuf.WriteString(ch.Delta.Refusal)
				if onChunk != nil {
					if err := onChunk(StreamChunk{RefusalDelta: ch.Delta.Refusal}); err != nil {
						return err
					}
				}
			}
			if ch.Delta.Title != "" {
				title = ch.Delta.Title
				if onChunk != nil {
					if err := onChunk(StreamChunk{Title: ch.Delta.Title}); err != nil {
						return err
					}
				}
			}
			if len(ch.Delta.Annotations) > 0 {
				annotations = append(annotations, ch.Delta.Annotations...)
			}
			if len(ch.Delta.ServerToolCalls) > 0 {
				serverToolCalls = append(serverToolCalls, ch.Delta.ServerToolCalls...)
			}
			if len(ch.Delta.ServerToolEvent) > 0 && onChunk != nil {
				if err := onChunk(StreamChunk{ServerToolEvent: ch.Delta.ServerToolEvent}); err != nil {
					return err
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
	if finishReason == "insufficient_system_resource" || finishReason == "aborted" {
		return nil, Usage{}, &StreamDropError{Cause: fmt.Errorf("upstream terminated stream: finish_reason=%s", finishReason)}
	}
	if !sawDone && finishReason == "" && textBuf.Len() == 0 && refusalBuf.Len() == 0 && len(calls) == 0 {
		return nil, Usage{}, &StreamDropError{Cause: io.ErrUnexpectedEOF}
	}

	msg := &Message{
		Role:            RoleAssistant,
		ServerToolCalls: serverToolCalls,
		Annotations:     annotations,
		Title:           title,
		Refusal:         refusalBuf.String(),
	}
	if thinkBuf.Len() > 0 {
		msg.Content = append(msg.Content, ContentBlock{Type: "thinking", Text: thinkBuf.String()})
	}
	if textBuf.Len() > 0 {
		msg.Content = append(msg.Content, ContentBlock{Type: "text", Text: textBuf.String()})
	} else if refusalBuf.Len() > 0 && len(calls) == 0 {
		msg.Content = append(msg.Content, ContentBlock{Type: "text", Text: refusalBuf.String()})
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
	if refusalBuf.Len() > 0 && textBuf.Len() == 0 && len(calls) == 0 {
		stop = "refusal"
	}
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
	case "content_filter":
		return "refusal"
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
