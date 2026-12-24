package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/muidea/workorch/internal/permission"
)

type WriteFileTool struct {
	fence    *permission.PathFence
	delegate FSDelegate
}

func NewWriteFileTool(fence *permission.PathFence, delegate FSDelegate) *WriteFileTool {
	return &WriteFileTool{fence: fence, delegate: delegate}
}

func (t *WriteFileTool) Name() string { return "write_file" }
func (t *WriteFileTool) Description() string {
	return "Create or overwrite a text file atomically (automatically creates parent directories)."
}
func (t *WriteFileTool) JSONSchema() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"path":    map[string]any{"type": "string", "description": "Target file path."},
			"content": map[string]any{"type": "string", "description": "Full UTF-8 content to write."},
		},
		"required": []string{"path", "content"},
	}
}
func (t *WriteFileTool) IsReadOnly(json.RawMessage) bool { return false }

type writeFileArgs struct {
	Path    string `json:"path"`
	Content string `json:"content"`
}

func (t *WriteFileTool) readCurrent(ctx context.Context, absPath string) (string, bool) {
	if t.delegate != nil {
		content, used, err := t.delegate.ReadTextFile(ctx, absPath, 0, 0)
		if used && err == nil {
			return content, true
		}
		if used && err != nil && !errors.Is(err, ErrDelegateUnavailable) {
			return "", false
		}
	}
	data, rerr := os.ReadFile(absPath)
	if rerr != nil {
		return "", false
	}
	return string(data), true
}

func (t *WriteFileTool) Preview(ctx context.Context, args json.RawMessage) (PreviewInfo, error) {
	var a writeFileArgs
	if err := json.Unmarshal(args, &a); err != nil {
		return PreviewInfo{}, err
	}
	abs, inWS, err := t.fence.Resolve(a.Path)
	if err != nil {
		return PreviewInfo{}, err
	}
	old, existed := t.readCurrent(ctx, abs)
	var oldPtr *string
	if existed {
		oldCopy := old
		oldPtr = &oldCopy
	}
	risk := "medium"
	if !inWS {
		risk = "high"
	}
	return PreviewInfo{
		Summary:        "write " + a.Path,
		Diff:           UnifiedDiff(a.Path, old, a.Content),
		RiskLevel:      risk,
		TargetPath:     abs,
		OutOfWorkspace: !inWS,
		OldText:        oldPtr,
		NewText:        a.Content,
		HasFileDiff:    true,
	}, nil
}

func (t *WriteFileTool) Execute(ctx context.Context, args json.RawMessage) (ToolResult, error) {
	var a writeFileArgs
	if err := json.Unmarshal(args, &a); err != nil {
		return errorResult("invalid write_file args: %v", err), nil
	}
	if strings.TrimSpace(a.Path) == "" {
		return errorResult("path is required"), nil
	}
	abs, _, err := t.fence.Resolve(a.Path)
	if err != nil {
		return errorResult("%v", err), nil
	}
	if t.fence.IsDenied(abs) {
		return errorResult("%v", fmt.Errorf("%w: %s", permission.ErrPathDenied, a.Path)), nil
	}
	if t.delegate != nil {
		used, derr := t.delegate.WriteTextFile(ctx, abs, a.Content)
		if used && derr == nil {
			return ToolResult{Output: fmt.Sprintf("wrote %s (%d bytes)", a.Path, len(a.Content))}, nil
		}
		if used && derr != nil && !errors.Is(derr, ErrDelegateUnavailable) {
			return errorResult("write %s via client: %v", a.Path, derr), nil
		}
	}
	perm := os.FileMode(0o644)
	if info, serr := os.Stat(abs); serr == nil {
		perm = info.Mode().Perm()
	}
	if err := atomicWriteFile(abs, []byte(a.Content), perm); err != nil {
		return errorResult("write %s: %v", a.Path, err), nil
	}
	return ToolResult{Output: fmt.Sprintf("wrote %s (%d bytes)", a.Path, len(a.Content))}, nil
}
