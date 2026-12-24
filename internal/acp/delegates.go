package acp

import (
	"context"

	"github.com/muidea/workorch/internal/agent"
	"github.com/muidea/workorch/internal/permission"
)

// ACPEventSink implements agent.EventSink by forwarding events as session/update notifications.
type ACPEventSink struct {
	transport *Transport
	sessionID string
}

func NewACPEventSink(tr *Transport, sessionID string) *ACPEventSink {
	return &ACPEventSink{transport: tr, sessionID: sessionID}
}

func (s *ACPEventSink) Emit(_ context.Context, ev agent.Event) error {
	var update any
	switch ev.Type {
	case agent.EventTextDelta:
		update = map[string]any{
			"sessionUpdate": "agent_message_chunk",
			"content":       map[string]any{"type": "text", "text": ev.Text},
		}
	case agent.EventThinkingDelta:
		update = map[string]any{
			"sessionUpdate": "agent_thought_chunk",
			"content":       map[string]any{"type": "text", "text": ev.Text},
		}
	case agent.EventTodoUpdated:
		entries := make([]map[string]any, 0, len(ev.Todos))
		for _, it := range ev.Todos {
			entries = append(entries, map[string]any{
				"id":      it.ID,
				"content": it.Content,
				"status":  it.Status,
			})
		}
		update = map[string]any{
			"sessionUpdate": "plan",
			"entries":       entries,
		}
	case agent.EventToolCall:
		u := map[string]any{
			"sessionUpdate": "tool_call",
			"toolCallId":    ev.ToolCallID,
			"title":         ev.Summary,
			"kind":          ev.ToolName,
			"status":        "in_progress",
		}
		if ev.Diff != "" {
			u["content"] = []map[string]any{{"type": "diff", "diff": ev.Diff}}
		}
		update = u
	case agent.EventToolResult:
		status := "completed"
		if ev.IsError {
			status = "failed"
		}
		update = map[string]any{
			"sessionUpdate": "tool_call_update",
			"toolCallId":    ev.ToolCallID,
			"status":        status,
			"content":       []map[string]any{{"type": "content", "content": map[string]any{"type": "text", "text": ev.Output}}},
		}
	default:
		return nil
	}
	return s.transport.Notify("session/update", SessionUpdateParams{
		SessionID: s.sessionID,
		Update:    update,
	})
}

// ACPApprover implements permission.Approver via reverse session/request_permission calls.
type ACPApprover struct {
	transport *Transport
	sessionID string
}

func NewACPApprover(tr *Transport, sessionID string) *ACPApprover {
	return &ACPApprover{transport: tr, sessionID: sessionID}
}

func (a *ACPApprover) Approve(ctx context.Context, req permission.ApprovalRequest) (permission.ApprovalResponse, error) {
	params := RequestPermissionParams{
		SessionID: a.sessionID,
		ToolCall: PermissionToolCall{
			ToolCallID: req.ToolCallID,
			Title:      req.Summary,
			Kind:       req.ToolName,
			Diff:       req.DiffPreview,
			RiskLevel:  req.RiskLevel,
		},
		Options: []PermissionOption{
			{OptionID: "allow_once", Name: "Allow once", Kind: "allow_once"},
			{OptionID: "allow_session", Name: "Allow for session", Kind: "allow_always"},
			{OptionID: "deny", Name: "Deny", Kind: "reject_once"},
		},
	}
	var res RequestPermissionResult
	if err := a.transport.Call(ctx, "session/request_permission", params, &res); err != nil {
		return permission.ApprovalResponse{Decision: permission.DecisionDeny, Reason: err.Error()}, err
	}
	if res.Outcome.Outcome != "selected" {
		return permission.ApprovalResponse{Decision: permission.DecisionDeny, Reason: res.Outcome.Reason}, nil
	}
	switch res.Outcome.OptionID {
	case "allow_once":
		return permission.ApprovalResponse{Decision: permission.DecisionAllowOnce}, nil
	case "allow_session":
		return permission.ApprovalResponse{Decision: permission.DecisionAllowSession}, nil
	default:
		return permission.ApprovalResponse{Decision: permission.DecisionDeny, Reason: res.Outcome.Reason}, nil
	}
}

// ClientFSDelegate optionally delegates file reads/writes to the ACP client.
type ClientFSDelegate struct {
	transport  *Transport
	sessionID  string
	allowRead  bool
	allowWrite bool
}

func NewClientFSDelegate(tr *Transport, sessionID string, caps ClientCapabilities) *ClientFSDelegate {
	if caps.FS == nil || (!caps.FS.ReadTextFile && !caps.FS.WriteTextFile) {
		return nil
	}
	return &ClientFSDelegate{
		transport:  tr,
		sessionID:  sessionID,
		allowRead:  caps.FS.ReadTextFile,
		allowWrite: caps.FS.WriteTextFile,
	}
}

func (d *ClientFSDelegate) ReadTextFile(ctx context.Context, absPath string, line, limit int) (string, bool, error) {
	if d == nil || !d.allowRead {
		return "", false, nil
	}
	params := map[string]any{
		"sessionId": d.sessionID,
		"path":      absPath,
	}
	if line > 0 {
		params["line"] = line
	}
	if limit > 0 {
		params["limit"] = limit
	}
	var res struct {
		Content string `json:"content"`
	}
	if err := d.transport.Call(ctx, "fs/read_text_file", params, &res); err != nil {
		return "", false, err
	}
	return res.Content, true, nil
}

func (d *ClientFSDelegate) WriteTextFile(ctx context.Context, absPath string, content string) (bool, error) {
	if d == nil || !d.allowWrite {
		return false, nil
	}
	params := map[string]any{
		"sessionId": d.sessionID,
		"path":      absPath,
		"content":   content,
	}
	if err := d.transport.Call(ctx, "fs/write_text_file", params, nil); err != nil {
		return false, err
	}
	return true, nil
}

// ClientTerminalDelegate optionally delegates shell commands to ACP client terminal/* methods.
type ClientTerminalDelegate struct {
	transport *Transport
	sessionID string
	enabled   bool
}

func NewClientTerminalDelegate(tr *Transport, sessionID string, caps ClientCapabilities) *ClientTerminalDelegate {
	if !caps.Terminal {
		return nil
	}
	return &ClientTerminalDelegate{transport: tr, sessionID: sessionID, enabled: true}
}

func (d *ClientTerminalDelegate) RunCommand(ctx context.Context, command, cwd string) (string, int, bool, error) {
	if d == nil || !d.enabled {
		return "", 0, false, nil
	}
	var createRes struct {
		TerminalID string `json:"terminalId"`
	}
	err := d.transport.Call(ctx, "terminal/create", map[string]any{
		"sessionId": d.sessionID,
		"command":   command,
		"cwd":       cwd,
	}, &createRes)
	if err != nil || createRes.TerminalID == "" {
		return "", 0, false, err
	}
	defer func() {
		_ = d.transport.Call(context.Background(), "terminal/release", map[string]any{
			"sessionId":  d.sessionID,
			"terminalId": createRes.TerminalID,
		}, nil)
	}()

	var waitRes struct {
		ExitCode int `json:"exitCode"`
	}
	if err := d.transport.Call(ctx, "terminal/wait_for_exit", map[string]any{
		"sessionId":  d.sessionID,
		"terminalId": createRes.TerminalID,
	}, &waitRes); err != nil {
		_ = d.transport.Call(context.Background(), "terminal/kill", map[string]any{
			"sessionId":  d.sessionID,
			"terminalId": createRes.TerminalID,
		}, nil)
		return "", -1, true, err
	}
	var outRes struct {
		Output string `json:"output"`
	}
	_ = d.transport.Call(context.Background(), "terminal/output", map[string]any{
		"sessionId":  d.sessionID,
		"terminalId": createRes.TerminalID,
	}, &outRes)
	return outRes.Output, waitRes.ExitCode, true, nil
}
