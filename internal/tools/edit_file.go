package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/muidea/workorch/internal/permission"
)

type EditFileTool struct {
	fence    *permission.PathFence
	delegate FSDelegate
}

func NewEditFileTool(fence *permission.PathFence, delegate FSDelegate) *EditFileTool {
	return &EditFileTool{fence: fence, delegate: delegate}
}

func (t *EditFileTool) Name() string { return "edit_file" }
func (t *EditFileTool) Description() string {
	return "Replace an exact text snippet in an existing file. Fails if old_string is missing or ambiguous unless replace_all is true."
}
func (t *EditFileTool) JSONSchema() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"path":        map[string]any{"type": "string", "description": "Path to existing file."},
			"old_string":  map[string]any{"type": "string", "description": "Exact existing text to replace."},
			"new_string":  map[string]any{"type": "string", "description": "Replacement text."},
			"replace_all": map[string]any{"type": "boolean", "description": "Replace all occurrences."},
		},
		"required": []string{"path", "old_string", "new_string"},
	}
}
func (t *EditFileTool) IsReadOnly(json.RawMessage) bool { return false }

type editFileArgs struct {
	Path       string `json:"path"`
	OldString  string `json:"old_string"`
	NewString  string `json:"new_string"`
	ReplaceAll bool   `json:"replace_all"`
}

func computeEdit(content string, a editFileArgs) (string, int, error) {
	if a.OldString == "" {
		return "", 0, fmt.Errorf("old_string must not be empty")
	}
	count := strings.Count(content, a.OldString)
	if count == 0 {
		return "", 0, fmt.Errorf("old_string not found in %s", a.Path)
	}
	if count > 1 && !a.ReplaceAll {
		return "", 0, fmt.Errorf("old_string matched %d times in %s; provide more context or set replace_all=true", count, a.Path)
	}
	if a.ReplaceAll {
		return strings.ReplaceAll(content, a.OldString, a.NewString), count, nil
	}
	return strings.Replace(content, a.OldString, a.NewString, 1), 1, nil
}

func (t *EditFileTool) readCurrent(ctx context.Context, absPath string) (string, error) {
	if t.delegate != nil {
		content, used, err := t.delegate.ReadTextFile(ctx, absPath, 0, 0)
		if used && err == nil {
			return content, nil
		}
		if used && err != nil && !errors.Is(err, ErrDelegateUnavailable) {
			return "", err
		}
	}
	data, err := os.ReadFile(absPath)
	if err != nil {
		return "", err
	}
	return string(data), nil
}

func (t *EditFileTool) Preview(ctx context.Context, args json.RawMessage) (PreviewInfo, error) {
	var a editFileArgs
	if err := json.Unmarshal(args, &a); err != nil {
		return PreviewInfo{}, err
	}
	abs, inWS, err := t.fence.Resolve(a.Path)
	if err != nil {
		return PreviewInfo{}, err
	}
	risk := "low"
	if !inWS {
		risk = "high"
	}
	diff := ""
	var oldPtr *string
	newText := ""
	hasFileDiff := false
	if current, rerr := t.readCurrent(ctx, abs); rerr == nil {
		if updated, _, cerr := computeEdit(current, a); cerr == nil {
			diff = UnifiedDiff(a.Path, current, updated)
			oldCopy := current
			oldPtr = &oldCopy
			newText = updated
			hasFileDiff = true
		}
	}
	return PreviewInfo{
		Summary:        "edit " + a.Path,
		Diff:           diff,
		RiskLevel:      risk,
		TargetPath:     abs,
		OutOfWorkspace: !inWS,
		OldText:        oldPtr,
		NewText:        newText,
		HasFileDiff:    hasFileDiff,
	}, nil
}

func (t *EditFileTool) Execute(ctx context.Context, args json.RawMessage) (ToolResult, error) {
	var a editFileArgs
	if err := json.Unmarshal(args, &a); err != nil {
		return errorResult("invalid edit_file args: %v", err), nil
	}
	abs, _, err := t.fence.Resolve(a.Path)
	if err != nil {
		return errorResult("%v", err), nil
	}
	if t.fence.IsDenied(abs) {
		return errorResult("%v", fmt.Errorf("%w: %s", permission.ErrPathDenied, a.Path)), nil
	}
	current, err := t.readCurrent(ctx, abs)
	if err != nil {
		return errorResult("read %s: %v", a.Path, err), nil
	}
	updated, count, err := computeEdit(current, a)
	if err != nil {
		return errorResult("%v", err), nil
	}
	if t.delegate != nil {
		used, derr := t.delegate.WriteTextFile(ctx, abs, updated)
		if used && derr == nil {
			return ToolResult{Output: fmt.Sprintf("edited %s (%d replacement(s))", a.Path, count)}, nil
		}
		if used && derr != nil && !errors.Is(derr, ErrDelegateUnavailable) {
			return errorResult("write %s via client: %v", a.Path, derr), nil
		}
	}
	perm := os.FileMode(0o644)
	if info, serr := os.Stat(abs); serr == nil {
		perm = info.Mode().Perm()
	}
	if err := atomicWriteFile(abs, []byte(updated), perm); err != nil {
		return errorResult("write %s: %v", a.Path, err), nil
	}
	return ToolResult{Output: fmt.Sprintf("edited %s (%d replacement(s))", a.Path, count)}, nil
}

func atomicWriteFile(absPath string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(absPath)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".workorch-tmp-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(perm); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, absPath); err != nil {
		return err
	}
	cleanup = false
	return nil
}
