package acp

import (
	"encoding/json"

	"github.com/muidea/workorch/internal/config"
	"github.com/muidea/workorch/internal/mcpclient"
)

const ProtocolVersion = 1

// Standard JSON-RPC 2.0 error codes.
const (
	ErrCodeParseError     = -32700
	ErrCodeInvalidRequest = -32600
	ErrCodeMethodNotFound = -32601
	ErrCodeInvalidParams  = -32602
	ErrCodeInternalError  = -32603
)

type RPCMessage struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *RPCError       `json:"error,omitempty"`
}

type RPCError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func (e *RPCError) Error() string {
	if e == nil {
		return ""
	}
	return e.Message
}

// InitializeParams is sent by the ACP client on connection start.
type InitializeParams struct {
	ProtocolVersion    int                `json:"protocolVersion"`
	ClientCapabilities ClientCapabilities `json:"clientCapabilities,omitempty"`
	ClientInfo         *PeerInfo          `json:"clientInfo,omitempty"`
	Meta               map[string]any     `json:"_meta,omitempty"`
}

type ClientCapabilities struct {
	FS       *ClientFSCaps `json:"fs,omitempty"`
	Terminal bool          `json:"terminal,omitempty"`
}

type ClientFSCaps struct {
	ReadTextFile  bool `json:"readTextFile,omitempty"`
	WriteTextFile bool `json:"writeTextFile,omitempty"`
}

type PeerInfo struct {
	Name    string `json:"name"`
	Title   string `json:"title,omitempty"`
	Version string `json:"version"`
}

type AuthMethod struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
}

type InitializeResult struct {
	ProtocolVersion   int               `json:"protocolVersion"`
	AgentInfo         PeerInfo          `json:"agentInfo"`
	AgentCapabilities AgentCapabilities `json:"agentCapabilities"`
	AuthMethods       []AuthMethod      `json:"authMethods"`
}

type AgentCapabilities struct {
	LoadSession         bool                `json:"loadSession"`
	PromptCapabilities  PromptCapabilities  `json:"promptCapabilities"`
	MCPCapabilities     MCPCapabilities     `json:"mcpCapabilities"`
	SessionCapabilities SessionCapabilities `json:"sessionCapabilities"`
	Meta                map[string]any      `json:"_meta,omitempty"`
}

type PromptCapabilities struct {
	Image           bool `json:"image"`
	Audio           bool `json:"audio"`
	EmbeddedContext bool `json:"embeddedContext"`
}

type MCPCapabilities struct {
	HTTP bool `json:"http"`
	SSE  bool `json:"sse"`
}

type SessionCapabilities struct {
	List   *struct{} `json:"list,omitempty"`
	Resume *struct{} `json:"resume,omitempty"`
	Close  *struct{} `json:"close,omitempty"`
}

type ModeInfo struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
}

type SessionModeState struct {
	CurrentModeID  string     `json:"currentModeId"`
	AvailableModes []ModeInfo `json:"availableModes"`
}

type EnvVariable struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

type HTTPHeader struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// MCPServerParam matches the ACP v1 McpServer schema (stdio / http / sse).
type MCPServerParam struct {
	Type    string        `json:"type,omitempty"`
	Name    string        `json:"name"`
	Command string        `json:"command,omitempty"`
	Args    []string      `json:"args,omitempty"`
	Env     []EnvVariable `json:"env,omitempty"`
	URL     string        `json:"url,omitempty"`
	Headers []HTTPHeader  `json:"headers,omitempty"`
}

func toMCPServerConfig(p MCPServerParam) mcpclient.ServerConfig {
	var env map[string]string
	if len(p.Env) > 0 {
		env = make(map[string]string, len(p.Env))
		for _, kv := range p.Env {
			if kv.Name != "" {
				env[kv.Name] = kv.Value
			}
		}
	}
	var headers map[string]string
	if len(p.Headers) > 0 {
		headers = make(map[string]string, len(p.Headers))
		for _, kv := range p.Headers {
			if kv.Name != "" {
				headers[kv.Name] = kv.Value
			}
		}
	}
	transport := p.Type
	if transport == "" {
		if p.Command != "" {
			transport = "stdio"
		} else if p.URL != "" {
			transport = "http"
		}
	}
	return mcpclient.ServerConfig{
		Name:      p.Name,
		Transport: transport,
		Command:   p.Command,
		Args:      p.Args,
		Env:       env,
		URL:       p.URL,
		Headers:   headers,
	}
}

type SessionNewParams struct {
	CWD        string           `json:"cwd"`
	MCPServers []MCPServerParam `json:"mcpServers,omitempty"`
	Meta       map[string]any   `json:"_meta,omitempty"`
}

type ConfigOptionValue struct {
	Value       string `json:"value"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
}

type ConfigOption struct {
	ID           string              `json:"id"`
	Name         string              `json:"name"`
	Description  string              `json:"description,omitempty"`
	Category     string              `json:"category,omitempty"`
	Type         string              `json:"type"`
	CurrentValue string              `json:"currentValue"`
	Options      []ConfigOptionValue `json:"options"`
}

// ModelDescriptor exposes non-secret per-model parameters over ACP _meta.
type ModelDescriptor struct {
	ID              string `json:"id"`
	ContextWindow   int    `json:"contextWindow,omitempty"`
	MaxTokens       int    `json:"maxTokens,omitempty"`
	ReasoningEffort string `json:"reasoningEffort,omitempty"`
}

// ProviderDescriptor exposes non-secret provider metadata and capabilities over ACP _meta.
type ProviderDescriptor struct {
	Name         string                      `json:"name"`
	DefaultModel string                      `json:"defaultModel,omitempty"`
	Models       []ModelDescriptor           `json:"models,omitempty"`
	Capabilities config.ProviderCapabilities `json:"capabilities"`
}

// SkillDescriptor exposes non-secret discovered skill metadata over ACP _meta.
type SkillDescriptor struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Version     string `json:"version,omitempty"`
	Scope       string `json:"scope,omitempty"`
	Path        string `json:"path"`
}

type SessionResult struct {
	SessionID     string            `json:"sessionId"`
	Modes         *SessionModeState `json:"modes,omitempty"`
	ConfigOptions []ConfigOption    `json:"configOptions,omitempty"`
	Meta          map[string]any    `json:"_meta,omitempty"`
}

type SetConfigOptionResult struct {
	ConfigOptions []ConfigOption `json:"configOptions"`
	Meta          map[string]any `json:"_meta,omitempty"`
}

type SessionLoadParams struct {
	SessionID  string           `json:"sessionId"`
	CWD        string           `json:"cwd,omitempty"`
	MCPServers []MCPServerParam `json:"mcpServers,omitempty"`
	Meta       map[string]any   `json:"_meta,omitempty"`
}

type SessionListParams struct {
	CWD string `json:"cwd,omitempty"`
}

type SessionListResult struct {
	Sessions []SessionListItem `json:"sessions"`
}

type SessionListItem struct {
	SessionID string `json:"sessionId"`
	CWD       string `json:"cwd"`
	Title     string `json:"title,omitempty"`
	UpdatedAt string `json:"updatedAt"`
}

type SessionCloseParams struct {
	SessionID string `json:"sessionId"`
}

type SessionSetModeParams struct {
	SessionID string `json:"sessionId"`
	ModeID    string `json:"modeId"`
}

type SessionSetConfigOptionParams struct {
	SessionID string `json:"sessionId"`
	ConfigID  string `json:"configId"`
	Value     string `json:"value"`
}

type EmbeddedResource struct {
	URI      string `json:"uri"`
	MIMEType string `json:"mimeType,omitempty"`
	Text     string `json:"text,omitempty"`
	Blob     string `json:"blob,omitempty"`
}

type PromptContentBlock struct {
	Type        string            `json:"type"`
	Text        string            `json:"text,omitempty"`
	URI         string            `json:"uri,omitempty"`
	Data        string            `json:"data,omitempty"`
	Detail      string            `json:"detail,omitempty"`
	Name        string            `json:"name,omitempty"`
	Title       string            `json:"title,omitempty"`
	Description string            `json:"description,omitempty"`
	MIMEType    string            `json:"mimeType,omitempty"`
	Resource    *EmbeddedResource `json:"resource,omitempty"`
}

type SessionPromptParams struct {
	SessionID string               `json:"sessionId"`
	Prompt    []PromptContentBlock `json:"prompt"`
}

type SessionPromptResult struct {
	StopReason string `json:"stopReason"`
}

type SessionCancelParams struct {
	SessionID string `json:"sessionId"`
}

// Agent -> Client session/update notification payload.
type SessionUpdateParams struct {
	SessionID string `json:"sessionId"`
	Update    any    `json:"update"`
}

type ToolCallLocation struct {
	Path string `json:"path"`
	Line int    `json:"line,omitempty"`
}

// Agent -> Client session/request_permission payload.
type RequestPermissionParams struct {
	SessionID string             `json:"sessionId"`
	ToolCall  PermissionToolCall `json:"toolCall"`
	Options   []PermissionOption `json:"options"`
}

type PermissionToolCall struct {
	ToolCallID string             `json:"toolCallId"`
	Title      string             `json:"title,omitempty"`
	Kind       string             `json:"kind,omitempty"`
	Status     string             `json:"status,omitempty"`
	Content    []any              `json:"content,omitempty"`
	Locations  []ToolCallLocation `json:"locations,omitempty"`
}

type PermissionOption struct {
	OptionID string `json:"optionId"`
	Name     string `json:"name"`
	Kind     string `json:"kind"` // "allow_once" | "allow_always" | "reject_once"
}

type RequestPermissionResult struct {
	Outcome struct {
		Outcome  string `json:"outcome"` // "selected" | "cancelled"
		OptionID string `json:"optionId,omitempty"`
		Reason   string `json:"reason,omitempty"`
	} `json:"outcome"`
}
