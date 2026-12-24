package agent

import (
	"context"

	"github.com/muidea/workorch/internal/llm"
	"github.com/muidea/workorch/internal/permission"
	"github.com/muidea/workorch/internal/session"
)

// EventType enumerates the 9 unified UI / ACP events emitted by the ReAct engine.
type EventType string

const (
	EventSessionMeta      EventType = "session_meta"
	EventTurnStart        EventType = "turn_start"
	EventTextDelta        EventType = "text_delta"
	EventThinkingDelta    EventType = "thinking_delta"
	EventToolCall         EventType = "tool_call"
	EventToolResult       EventType = "tool_result"
	EventTodoUpdated      EventType = "todo_updated"
	EventApprovalRequired EventType = "approval_required"
	EventTurnEnd          EventType = "turn_end"
)

// Event carries typed payload fields corresponding to Type.
type Event struct {
	Type        EventType
	SessionID   string
	TurnIndex   int
	Step        int
	Text        string // text_delta | thinking_delta
	Reset       bool   // thinking_delta: reset buffered thinking before a retried attempt
	ToolCallID  string
	ToolName    string
	Arguments   string // raw JSON for tool_call
	Summary     string // human-readable summary for tool_call
	Diff        string // unified diff preview for tool_call / approval_required
	TargetPath  string
	OldText     *string // nil when creating a new file
	NewText     string
	HasFileDiff bool
	IsError     bool
	Output      string // tool_result
	Todos       []session.TodoItem
	Approval    *permission.ApprovalRequest
	StopReason  string // turn_end: "end_turn" | "max_tokens" | "paused_max_loop" | "cancelled"
	Usage       llm.Usage
	Mode        string // session_meta
	Model       string // session_meta
	CWD         string // session_meta
}

// EventSink receives streaming events for TUI or ACP v1 projection.
type EventSink interface {
	Emit(ctx context.Context, ev Event) error
}

// NoopEventSink discards all events.
type NoopEventSink struct{}

func (NoopEventSink) Emit(context.Context, Event) error { return nil }

// FuncEventSink adapts a callback into an EventSink.
type FuncEventSink func(ctx context.Context, ev Event) error

func (f FuncEventSink) Emit(ctx context.Context, ev Event) error {
	if f == nil {
		return nil
	}
	return f(ctx, ev)
}

// RunTurnResult summarizes one completed Engine.RunTurn invocation.
type RunTurnResult struct {
	StopReason string // "end_turn" | "max_tokens" | "paused_max_loop" | "cancelled"
	Usage      llm.Usage
	Steps      int
}
