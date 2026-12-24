package acp

import (
	"encoding/json"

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
	Version string `json:"version"`
}

type InitializeResult struct {
	ProtocolVersion   int               `json:"protocolVersion"`
	AgentInfo         PeerInfo          `json:"agentInfo"`
	AgentCapabilities AgentCapabilities `json:"agentCapabilities"`
}

type AgentCapabilities struct {
	LoadSession         bool                `json:"loadSession"`
	SessionCapabilities SessionCapabilities `json:"sessionCapabilities"`
	Modes               []ModeInfo          `json:"modes"`
	SystemPrompt        SystemPromptCaps    `json:"systemPrompt"`
}

type SessionCapabilities struct {
	List   bool `json:"list"`
	Resume bool `json:"resume"`
	Close  bool `json:"close"`
}

type ModeInfo struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
}

type SystemPromptCaps struct {
	Append   bool `json:"append"`
	Override bool `json:"override"`
}

type SystemPromptParam struct {
	Append   string `json:"append,omitempty"`
	Override string `json:"override,omitempty"`
}

type SessionNewParams struct {
	CWD          string                   `json:"cwd"`
	MCPServers   []mcpclient.ServerConfig `json:"mcpServers,omitempty"`
	Mode         string                   `json:"mode,omitempty"`
	SystemPrompt *SystemPromptParam       `json:"systemPrompt,omitempty"`
}

type SessionResult struct {
	SessionID     string         `json:"sessionId"`
	CWD           string         `json:"cwd"`
	Mode          string         `json:"mode"`
	ConfigOptions []ConfigOption `json:"configOptions,omitempty"`
}

type ConfigOption struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	CurrentValue string `json:"currentValue"`
}

type SessionLoadParams struct {
	SessionID string `json:"sessionId"`
	CWD       string `json:"cwd,omitempty"`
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

type PromptContentBlock struct {
	Type string `json:"type"`
	Text string `json:"text,omitempty"`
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

// Agent -> Client session/request_permission payload.
type RequestPermissionParams struct {
	SessionID string             `json:"sessionId"`
	ToolCall  PermissionToolCall `json:"toolCall"`
	Options   []PermissionOption `json:"options"`
}

type PermissionToolCall struct {
	ToolCallID string `json:"toolCallId"`
	Title      string `json:"title"`
	Kind       string `json:"kind,omitempty"`
	Diff       string `json:"diff,omitempty"`
	RiskLevel  string `json:"riskLevel,omitempty"`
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
