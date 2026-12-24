package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
)

// ErrDelegateUnavailable signals that an editor delegate does not support the requested
// method and callers may seamlessly fall back to local execution.
var ErrDelegateUnavailable = errors.New("delegate unavailable")

// MaxOutputBytes bounds every tool result fed back into the LLM context (16KB).
const MaxOutputBytes = 16 * 1024

// PreviewInfo describes the impact of a tool call before execution (for approval UI/ACP).
type PreviewInfo struct {
	Summary        string
	Diff           string
	RiskLevel      string // "low" | "medium" | "high"
	TargetPath     string
	OutOfWorkspace bool
	OldText        *string // nil when creating a new file
	NewText        string
	HasFileDiff    bool
}

// ToolResult is returned by Tool.Execute. Errors, unknown tools, and non-zero
// exit codes are reported via IsError=true so the model can self-heal.
type ToolResult struct {
	Output  string
	IsError bool
}

// Tool is the single-point registered atomic tool contract.
type Tool interface {
	Name() string
	Description() string
	JSONSchema() map[string]any
	IsReadOnly(args json.RawMessage) bool
	Preview(ctx context.Context, args json.RawMessage) (PreviewInfo, error)
	Execute(ctx context.Context, args json.RawMessage) (ToolResult, error)
}

// FSDelegate allows ACP mode to optionally delegate text file I/O to the client editor.
// Returning ErrDelegateUnavailable falls back seamlessly to local disk access.
type FSDelegate interface {
	ReadTextFile(ctx context.Context, absPath string, line, limit int) (string, bool, error)
	WriteTextFile(ctx context.Context, absPath string, content string) (bool, error)
}

// TerminalDelegate allows ACP mode to optionally delegate shell execution to the client editor.
type TerminalDelegate interface {
	RunCommand(ctx context.Context, command, cwd string) (output string, exitCode int, used bool, err error)
}

// TruncateOutput bounds tool output to MaxOutputBytes while preserving head and tail context.
func TruncateOutput(s string) string {
	if len(s) <= MaxOutputBytes {
		return s
	}
	head := MaxOutputBytes / 2
	tail := MaxOutputBytes / 2
	marker := fmt.Sprintf("\n... [truncated %d bytes] ...\n", len(s)-head-tail)
	if head+len(marker)+tail > MaxOutputBytes {
		adj := (len(marker) + 1) / 2
		head -= adj
		tail -= adj
	}
	if head < 0 {
		head = 0
	}
	if tail < 0 {
		tail = 0
	}
	return s[:head] + marker + s[len(s)-tail:]
}

func errorResult(format string, args ...any) ToolResult {
	return ToolResult{
		Output:  TruncateOutput(fmt.Sprintf(format, args...)),
		IsError: true,
	}
}
