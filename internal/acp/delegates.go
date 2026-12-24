package acp

import (
	"context"
	"encoding/json"
	"errors"
	"runtime"
	"time"

	"github.com/muidea/workorch/internal/agent"
	"github.com/muidea/workorch/internal/permission"
	"github.com/muidea/workorch/internal/tools"
)

const delegateCleanupTimeout = 5 * time.Second

func toolKindForTool(name string) string {
	switch name {
	case "read_file":
		return "read"
	case "write_file", "edit_file":
		return "edit"
	case "glob", "grep":
		return "search"
	case "shell", "git":
		return "execute"
	case "web_fetch":
		return "fetch"
	case "subagent":
		return "think"
	default:
		return "other"
	}
}

func parseRawJSON(raw string) any {
	if raw == "" {
		return nil
	}
	var v any
	if err := json.Unmarshal([]byte(raw), &v); err == nil {
		return v
	}
	return raw
}

func buildDiffContent(path string, oldText *string, newText string) map[string]any {
	return map[string]any{
		"type":    "diff",
		"path":    path,
		"oldText": oldText,
		"newText": newText,
	}
}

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
				"content":  it.Content,
				"priority": "medium",
				"status":   it.Status,
			})
		}
		update = map[string]any{
			"sessionUpdate": "plan",
			"entries":       entries,
		}
	case agent.EventToolCall:
		title := ev.Summary
		if title == "" {
			title = ev.ToolName
		}
		u := map[string]any{
			"sessionUpdate": "tool_call",
			"toolCallId":    ev.ToolCallID,
			"title":         title,
			"kind":          toolKindForTool(ev.ToolName),
			"status":        "in_progress",
		}
		if raw := parseRawJSON(ev.Arguments); raw != nil {
			u["rawInput"] = raw
		}
		if ev.TargetPath != "" {
			u["locations"] = []ToolCallLocation{{Path: ev.TargetPath}}
		}
		if ev.HasFileDiff && ev.TargetPath != "" {
			u["content"] = []any{buildDiffContent(ev.TargetPath, ev.OldText, ev.NewText)}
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
			"rawOutput":     ev.Output,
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
	onCancel  func()
}

func NewACPApprover(tr *Transport, sessionID string, onCancel func()) *ACPApprover {
	return &ACPApprover{transport: tr, sessionID: sessionID, onCancel: onCancel}
}

func (a *ACPApprover) Approve(ctx context.Context, req permission.ApprovalRequest) (permission.ApprovalResponse, error) {
	tc := PermissionToolCall{
		ToolCallID: req.ToolCallID,
		Title:      req.Summary,
		Kind:       toolKindForTool(req.ToolName),
		Status:     "pending",
	}
	if req.TargetPath != "" {
		tc.Locations = []ToolCallLocation{{Path: req.TargetPath}}
	}
	if req.HasFileDiff && req.TargetPath != "" {
		tc.Content = []any{buildDiffContent(req.TargetPath, req.OldText, req.NewText)}
	} else if req.DiffPreview != "" {
		tc.Content = []any{map[string]any{
			"type":    "content",
			"content": map[string]any{"type": "text", "text": req.DiffPreview},
		}}
	}

	params := RequestPermissionParams{
		SessionID: a.sessionID,
		ToolCall:  tc,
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
	if res.Outcome.Outcome == "cancelled" {
		if a.onCancel != nil {
			a.onCancel()
		}
		return permission.ApprovalResponse{Decision: permission.DecisionDeny, Reason: "cancelled"}, context.Canceled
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
	isReadOnly func() bool
}

func NewClientFSDelegate(tr *Transport, sessionID string, caps ClientCapabilities, isReadOnly func() bool) *ClientFSDelegate {
	hasFS := caps.FS != nil && (caps.FS.ReadTextFile || caps.FS.WriteTextFile)
	if !hasFS && isReadOnly == nil {
		return nil
	}
	allowRead := caps.FS != nil && caps.FS.ReadTextFile
	allowWrite := caps.FS != nil && caps.FS.WriteTextFile
	return &ClientFSDelegate{
		transport:  tr,
		sessionID:  sessionID,
		allowRead:  allowRead,
		allowWrite: allowWrite,
		isReadOnly: isReadOnly,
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
		var rpcErr *RPCError
		if errors.As(err, &rpcErr) && rpcErr.Code == ErrCodeMethodNotFound {
			return "", false, tools.ErrDelegateUnavailable
		}
		return "", true, err
	}
	return res.Content, true, nil
}

func (d *ClientFSDelegate) WriteTextFile(ctx context.Context, absPath string, content string) (bool, error) {
	if d != nil && d.isReadOnly != nil && d.isReadOnly() {
		return true, errors.New("permission mode is read_only: write operations are disabled")
	}
	if d == nil || !d.allowWrite {
		return false, nil
	}
	params := map[string]any{
		"sessionId": d.sessionID,
		"path":      absPath,
		"content":   content,
	}
	if err := d.transport.Call(ctx, "fs/write_text_file", params, nil); err != nil {
		var rpcErr *RPCError
		if errors.As(err, &rpcErr) && rpcErr.Code == ErrCodeMethodNotFound {
			return false, tools.ErrDelegateUnavailable
		}
		return true, err
	}
	return true, nil
}

// ClientTerminalDelegate optionally delegates shell commands to ACP client terminal/* methods.
type ClientTerminalDelegate struct {
	transport  *Transport
	sessionID  string
	enabled    bool
	isReadOnly func() bool
}

func NewClientTerminalDelegate(tr *Transport, sessionID string, caps ClientCapabilities, isReadOnly func() bool) *ClientTerminalDelegate {
	if !caps.Terminal && isReadOnly == nil {
		return nil
	}
	return &ClientTerminalDelegate{
		transport:  tr,
		sessionID:  sessionID,
		enabled:    caps.Terminal,
		isReadOnly: isReadOnly,
	}
}

func acpTerminalShell(command string) (string, []string) {
	if runtime.GOOS == "windows" {
		return "powershell", []string{"-NoProfile", "-Command", command}
	}
	return "bash", []string{"-c", command}
}

func (d *ClientTerminalDelegate) RunCommand(ctx context.Context, command, cwd string) (string, int, bool, error) {
	if d != nil && d.isReadOnly != nil && d.isReadOnly() {
		return "", -1, true, errors.New("permission mode is read_only: shell execution is disabled")
	}
	if d == nil || !d.enabled {
		return "", 0, false, nil
	}
	shName, shArgs := acpTerminalShell(command)
	var createRes struct {
		TerminalID string `json:"terminalId"`
	}
	err := d.transport.Call(ctx, "terminal/create", map[string]any{
		"sessionId":       d.sessionID,
		"command":         shName,
		"args":            shArgs,
		"cwd":             cwd,
		"outputByteLimit": tools.MaxOutputBytes,
	}, &createRes)
	if err != nil {
		var rpcErr *RPCError
		if errors.As(err, &rpcErr) && rpcErr.Code == ErrCodeMethodNotFound {
			return "", 0, false, tools.ErrDelegateUnavailable
		}
		return "", -1, true, err
	}
	if createRes.TerminalID == "" {
		return "", -1, true, errors.New("terminal/create returned empty terminalId")
	}
	defer func() {
		relCtx, relCancel := context.WithTimeout(context.Background(), delegateCleanupTimeout)
		defer relCancel()
		_ = d.transport.Call(relCtx, "terminal/release", map[string]any{
			"sessionId":  d.sessionID,
			"terminalId": createRes.TerminalID,
		}, nil)
	}()

	var waitRes struct {
		ExitCode *int   `json:"exitCode"`
		Signal   string `json:"signal"`
	}
	if err := d.transport.Call(ctx, "terminal/wait_for_exit", map[string]any{
		"sessionId":  d.sessionID,
		"terminalId": createRes.TerminalID,
	}, &waitRes); err != nil {
		killCtx, killCancel := context.WithTimeout(context.Background(), delegateCleanupTimeout)
		_ = d.transport.Call(killCtx, "terminal/kill", map[string]any{
			"sessionId":  d.sessionID,
			"terminalId": createRes.TerminalID,
		}, nil)
		killCancel()

		var outRes struct {
			Output string `json:"output"`
		}
		outCtx, outCancel := context.WithTimeout(context.Background(), delegateCleanupTimeout)
		_ = d.transport.Call(outCtx, "terminal/output", map[string]any{
			"sessionId":  d.sessionID,
			"terminalId": createRes.TerminalID,
		}, &outRes)
		outCancel()
		return outRes.Output, -1, true, err
	}

	var outRes struct {
		Output string `json:"output"`
	}
	outCtx, outCancel := context.WithTimeout(context.Background(), delegateCleanupTimeout)
	_ = d.transport.Call(outCtx, "terminal/output", map[string]any{
		"sessionId":  d.sessionID,
		"terminalId": createRes.TerminalID,
	}, &outRes)
	outCancel()

	code := 0
	out := outRes.Output
	if waitRes.ExitCode != nil {
		code = *waitRes.ExitCode
	} else if waitRes.Signal != "" {
		code = -1
		sigNote := "[terminated by signal " + waitRes.Signal + "]"
		if out == "" {
			out = sigNote
		} else {
			out += "\n" + sigNote
		}
	}
	return out, code, true, nil
}
