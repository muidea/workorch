package tools

import (
	"context"
	"encoding/json"
	"strings"
)

// SubagentRunner executes a read-only research prompt and returns a concise summary.
type SubagentRunner func(ctx context.Context, prompt string) (string, error)

// SubagentTool delegates read-only codebase exploration to a bounded child agent loop.
type SubagentTool struct {
	runner SubagentRunner
}

func NewSubagentTool(runner SubagentRunner) *SubagentTool {
	return &SubagentTool{runner: runner}
}

func (t *SubagentTool) Name() string { return "subagent" }
func (t *SubagentTool) Description() string {
	return "Spawn a read-only subagent to explore the repository and return a concise summary."
}
func (t *SubagentTool) JSONSchema() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"prompt": map[string]any{"type": "string", "description": "Focused read-only research question or task."},
		},
		"required": []string{"prompt"},
	}
}
func (t *SubagentTool) IsReadOnly(json.RawMessage) bool { return true }

type subagentArgs struct {
	Prompt string `json:"prompt"`
}

func (t *SubagentTool) Preview(_ context.Context, args json.RawMessage) (PreviewInfo, error) {
	var a subagentArgs
	if err := json.Unmarshal(args, &a); err != nil {
		return PreviewInfo{}, err
	}
	return PreviewInfo{Summary: "subagent: " + a.Prompt, RiskLevel: "low"}, nil
}

func (t *SubagentTool) Execute(ctx context.Context, args json.RawMessage) (ToolResult, error) {
	var a subagentArgs
	if err := json.Unmarshal(args, &a); err != nil {
		return errorResult("invalid subagent args: %v", err), nil
	}
	if strings.TrimSpace(a.Prompt) == "" {
		return errorResult("prompt is required"), nil
	}
	if t.runner == nil {
		return errorResult("subagent runner is not configured"), nil
	}
	out, err := t.runner(ctx, a.Prompt)
	if err != nil {
		return errorResult("subagent failed: %v", err), nil
	}
	return ToolResult{Output: TruncateOutput(out)}, nil
}
