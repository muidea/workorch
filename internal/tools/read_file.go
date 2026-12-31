package tools

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/muidea/workorch/internal/permission"
)

type ReadFileTool struct {
	fence    *permission.PathFence
	delegate FSDelegate
}

func NewReadFileTool(fence *permission.PathFence, delegate FSDelegate) *ReadFileTool {
	return &ReadFileTool{fence: fence, delegate: delegate}
}

func (t *ReadFileTool) Name() string { return "read_file" }
func (t *ReadFileTool) Description() string {
	return "Read a UTF-8 text file with 1-based line numbers. Supports optional start_line and end_line."
}
func (t *ReadFileTool) JSONSchema() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"path":       map[string]any{"type": "string", "description": "File path (relative to workspace cwd or absolute)."},
			"start_line": map[string]any{"type": "integer", "description": "1-based start line (inclusive)."},
			"end_line":   map[string]any{"type": "integer", "description": "1-based end line (inclusive)."},
		},
		"required": []string{"path"},
	}
}
func (t *ReadFileTool) IsReadOnly(json.RawMessage) bool { return true }

type readFileArgs struct {
	Path      string `json:"path"`
	StartLine int    `json:"start_line"`
	EndLine   int    `json:"end_line"`
}

func (t *ReadFileTool) Preview(_ context.Context, args json.RawMessage) (PreviewInfo, error) {
	var a readFileArgs
	if err := json.Unmarshal(args, &a); err != nil {
		return PreviewInfo{}, err
	}
	abs, inWS, inRO, err := t.fence.ResolveReadOnly(a.Path)
	if err != nil {
		return PreviewInfo{}, err
	}
	return PreviewInfo{
		Summary:        "read " + a.Path,
		RiskLevel:      "low",
		TargetPath:     abs,
		OutOfWorkspace: !(inWS || inRO),
	}, nil
}

func (t *ReadFileTool) Execute(ctx context.Context, args json.RawMessage) (ToolResult, error) {
	var a readFileArgs
	if err := json.Unmarshal(args, &a); err != nil {
		return errorResult("invalid read_file args: %v", err), nil
	}
	if strings.TrimSpace(a.Path) == "" {
		return errorResult("path is required"), nil
	}
	abs, inWS, inRO, err := t.fence.ResolveReadOnly(a.Path)
	if err != nil {
		return errorResult("%v", err), nil
	}
	if t.fence.IsDenied(abs) {
		return errorResult("%v", fmt.Errorf("%w: %s", permission.ErrPathDenied, a.Path)), nil
	}

	var data []byte
	// Skip ACP client delegation for read-only-root-only files (e.g. global skills)
	// so host workspace sandboxes never reject legitimate machine-global SKILL.md reads.
	if t.delegate != nil && (!inRO || inWS) {
		limit := 0
		if a.StartLine > 0 && a.EndLine >= a.StartLine {
			limit = a.EndLine - a.StartLine + 1
		}
		content, used, derr := t.delegate.ReadTextFile(ctx, abs, a.StartLine, limit)
		if used && derr == nil {
			return ToolResult{Output: formatSlicedLines(content, max(1, a.StartLine))}, nil
		}
		if used && derr != nil && !errors.Is(derr, ErrDelegateUnavailable) {
			return errorResult("read %s via client: %v", a.Path, derr), nil
		}
	}
	data, err = os.ReadFile(abs)
	if err != nil {
		return errorResult("read %s: %v", a.Path, err), nil
	}
	if bytes.IndexByte(data[:min(len(data), 8192)], 0) >= 0 {
		return errorResult("cannot read binary file %s", a.Path), nil
	}
	return ToolResult{Output: formatNumberedLines(string(data), a.StartLine, a.EndLine)}, nil
}

// formatSlicedLines numbers content that is already sliced starting at startLine.
func formatSlicedLines(content string, startLine int) string {
	if content == "" {
		return ""
	}
	if startLine < 1 {
		startLine = 1
	}
	lines := strings.Split(strings.ReplaceAll(content, "\r\n", "\n"), "\n")
	var b strings.Builder
	for i, line := range lines {
		fmt.Fprintf(&b, "%d: %s\n", startLine+i, line)
	}
	return b.String()
}

func formatNumberedLines(content string, start, end int) string {
	lines := strings.Split(strings.ReplaceAll(content, "\r\n", "\n"), "\n")
	if start < 1 {
		start = 1
	}
	if end < 1 || end > len(lines) {
		end = len(lines)
	}
	if start > len(lines) {
		return ""
	}
	var b strings.Builder
	for i := start; i <= end; i++ {
		fmt.Fprintf(&b, "%d: %s\n", i, lines[i-1])
	}
	return b.String()
}
