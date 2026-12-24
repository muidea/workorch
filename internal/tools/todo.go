package tools

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/muidea/workorch/internal/session"
)

// TodoTool updates the session's structured task checklist.
type TodoTool struct {
	onUpdate func(items []session.TodoItem)
}

func NewTodoTool(onUpdate func(items []session.TodoItem)) *TodoTool {
	return &TodoTool{onUpdate: onUpdate}
}

func (t *TodoTool) Name() string { return "update_todo_list" }
func (t *TodoTool) Description() string {
	return "Create or replace the structured todo checklist for the current task."
}
func (t *TodoTool) JSONSchema() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"todos": map[string]any{
				"type": "array",
				"items": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"id":      map[string]any{"type": "string"},
						"content": map[string]any{"type": "string"},
						"status":  map[string]any{"type": "string", "enum": []string{"pending", "in_progress", "completed"}},
					},
					"required": []string{"id", "content", "status"},
				},
			},
		},
		"required": []string{"todos"},
	}
}
func (t *TodoTool) IsReadOnly(json.RawMessage) bool { return true }

type todoArgs struct {
	Todos []session.TodoItem `json:"todos"`
}

func (t *TodoTool) Preview(_ context.Context, _ json.RawMessage) (PreviewInfo, error) {
	return PreviewInfo{Summary: "update todo list", RiskLevel: "low"}, nil
}

func (t *TodoTool) Execute(_ context.Context, args json.RawMessage) (ToolResult, error) {
	var a todoArgs
	if err := json.Unmarshal(args, &a); err != nil {
		return errorResult("invalid update_todo_list args: %v", err), nil
	}
	for i := range a.Todos {
		switch a.Todos[i].Status {
		case "pending", "in_progress", "completed":
		default:
			a.Todos[i].Status = "pending"
		}
	}
	if t.onUpdate != nil {
		t.onUpdate(a.Todos)
	}
	return ToolResult{Output: fmt.Sprintf("updated todo list (%d item(s))", len(a.Todos))}, nil
}
