package llm

import (
	"context"
	"encoding/json"
	"strings"
)

// Role identifies the speaker of a Message.
type Role string

const (
	RoleSystem    Role = "system"
	RoleUser      Role = "user"
	RoleAssistant Role = "assistant"
	RoleTool      Role = "tool"
)

// ContentBlock represents one structured unit within a Message.
type ContentBlock struct {
	Type        string `json:"type"` // "text" | "thinking" | "tool_use" | "tool_result" | "image" | "file"
	Text        string `json:"text,omitempty"`
	Signature   string `json:"signature,omitempty"` // Anthropic thinking signature
	ToolCallID  string `json:"tool_call_id,omitempty"`
	ToolName    string `json:"tool_name,omitempty"`
	Arguments   string `json:"arguments,omitempty"` // raw JSON
	IsError     bool   `json:"is_error,omitempty"`
	ImageURL    string `json:"image_url,omitempty"`
	MIMEType    string `json:"mime_type,omitempty"`
	ImageData   string `json:"image_data,omitempty"`
	ImageDetail string `json:"image_detail,omitempty"` // "low" | "high" | "original" | "auto"
	FileID      string `json:"file_id,omitempty"`
	FileData    string `json:"file_data,omitempty"`
	FileName    string `json:"filename,omitempty"`
}

// DataURL returns a usable image URL (http(s) URL or data:<mime>;base64,<data>).
func (b ContentBlock) DataURL() string {
	if u := strings.TrimSpace(b.ImageURL); u != "" {
		return u
	}
	if d := strings.TrimSpace(b.ImageData); d != "" {
		if strings.HasPrefix(d, "data:") {
			return d
		}
		mime := strings.TrimSpace(b.MIMEType)
		if mime == "" {
			mime = "image/png"
		}
		return "data:" + mime + ";base64," + d
	}
	return ""
}

// Base64Parts extracts (mimeType, rawBase64, true) from ImageData/MIMEType or a data URL.
func (b ContentBlock) Base64Parts() (mimeType, base64Data string, ok bool) {
	if d := strings.TrimSpace(b.ImageData); d != "" {
		if strings.HasPrefix(d, "data:") {
			return parseDataURL(d)
		}
		mime := strings.TrimSpace(b.MIMEType)
		if mime == "" {
			mime = "image/png"
		}
		return mime, d, true
	}
	if u := strings.TrimSpace(b.ImageURL); strings.HasPrefix(u, "data:") {
		return parseDataURL(u)
	}
	return "", "", false
}

func parseDataURL(u string) (mimeType, base64Data string, ok bool) {
	rest := strings.TrimPrefix(u, "data:")
	semi := strings.Index(rest, ";base64,")
	if semi < 0 {
		return "", "", false
	}
	mime := strings.TrimSpace(rest[:semi])
	if mime == "" {
		mime = "image/png"
	}
	data := strings.TrimSpace(rest[semi+len(";base64,"):])
	if data == "" {
		return "", "", false
	}
	return mime, data, true
}

// Message is the provider-agnostic conversation message.
type Message struct {
	Role            Role              `json:"role"`
	Content         []ContentBlock    `json:"content"`
	ServerToolCalls []json.RawMessage `json:"server_tool_calls,omitempty"`
	Annotations     []json.RawMessage `json:"annotations,omitempty"`
	Title           string            `json:"title,omitempty"`
	Refusal         string            `json:"refusal,omitempty"`
}

// TextMessage constructs a simple single-text-block Message.
func TextMessage(role Role, text string) Message {
	return Message{
		Role:    role,
		Content: []ContentBlock{{Type: "text", Text: text}},
	}
}

// PlainText concatenates all text blocks in a Message.
func (m Message) PlainText() string {
	var out string
	for _, b := range m.Content {
		if b.Type == "text" {
			out += b.Text
		}
	}
	return out
}

// ToolUses returns all tool_use blocks in order.
func (m Message) ToolUses() []ContentBlock {
	var out []ContentBlock
	for _, b := range m.Content {
		if b.Type == "tool_use" {
			out = append(out, b)
		}
	}
	return out
}

// Usage tracks token counts including provider-reported prompt cache hits.
type Usage struct {
	InputTokens           int `json:"input_tokens"`
	CachedInputTokens     int `json:"cached_input_tokens"`
	OutputTokens          int `json:"output_tokens"`
	ReasoningTokens       int `json:"reasoning_tokens,omitempty"`
	ServerToolSearch      int `json:"server_tool_search,omitempty"`
	ServerToolFetch       int `json:"server_tool_fetch,omitempty"`
	ServerToolImageSearch int `json:"server_tool_image_search,omitempty"`
}

// Add accumulates another Usage into u.
func (u *Usage) Add(other Usage) {
	u.InputTokens += other.InputTokens
	u.CachedInputTokens += other.CachedInputTokens
	u.OutputTokens += other.OutputTokens
	u.ReasoningTokens += other.ReasoningTokens
	u.ServerToolSearch += other.ServerToolSearch
	u.ServerToolFetch += other.ServerToolFetch
	u.ServerToolImageSearch += other.ServerToolImageSearch
}

// StreamChunk delivers incremental streaming deltas from a Provider.
type StreamChunk struct {
	TextDelta       string
	ThinkingDelta   string
	RefusalDelta    string
	Title           string
	ServerToolEvent json.RawMessage
	ResetThinking   bool          // Signals UI to clear buffered thinking before a retried attempt
	ToolCallDelta   *ContentBlock // complete or incremental tool_use
	Usage           *Usage
	StopReason      string // "end_turn" | "tool_use" | "max_tokens" | "refusal"
}

// ToolSpec describes a tool schema sent to the LLM.
type ToolSpec struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Parameters  map[string]any `json:"parameters"`
	Strict      bool           `json:"strict,omitempty"`
}

// ChatRequest is the normalized streaming request payload.
type ChatRequest struct {
	Model           string
	SystemPrompt    string
	Messages        []Message
	Tools           []ToolSpec
	MaxTokens       int
	Temperature     *float64
	TopP            *float64
	Stop            []string
	ResponseFormat  string // "" | "text" | "json_object"
	ReasoningEffort string
	PromptCacheKey  string
	UserID          string
	EnableTitle     bool
}

// Provider streams assistant completions from a single LLM backend.
type Provider interface {
	Name() string
	ContextWindow() int
	// Stream handles 429/5xx/SSE-drop exponential backoff retries (<=3 retries, 1s->3s->8s, <=60s budget).
	Stream(ctx context.Context, req ChatRequest, onChunk func(StreamChunk) error) (*Message, Usage, error)
}

// MarshalJSONRaw returns raw JSON string or "{}" when empty.
func marshalRawOrEmpty(s string) json.RawMessage {
	if s == "" {
		return json.RawMessage("{}")
	}
	raw := json.RawMessage(s)
	if json.Valid(raw) {
		return raw
	}
	b, _ := json.Marshal(map[string]string{"_raw": s})
	return b
}
