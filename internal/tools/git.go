package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/muidea/workorch/internal/permission"
)

type GitTool struct {
	fence   *permission.PathFence
	timeout time.Duration
}

func NewGitTool(fence *permission.PathFence) *GitTool {
	return &GitTool{fence: fence, timeout: 60 * time.Second}
}

func (t *GitTool) Name() string { return "git" }
func (t *GitTool) Description() string {
	return "Run a git subcommand in the workspace. Read-only subcommands (status, diff, log, show, branch listing) run without approval."
}
func (t *GitTool) JSONSchema() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"args": map[string]any{
				"type":        "array",
				"items":       map[string]any{"type": "string"},
				"description": "Arguments passed to git, e.g. ['status', '-s'] or ['diff', '--stat'].",
			},
			"dir": map[string]any{
				"type":        "string",
				"description": "Optional repository directory inside allowed workspace roots (defaults to workspace cwd).",
			},
		},
		"required": []string{"args"},
	}
}

type gitArgs struct {
	Args []string `json:"args"`
	Dir  string   `json:"dir,omitempty"`
}

func (t *GitTool) resolveDir(rawDir string) (absDir string, inWS bool, err error) {
	return t.fence.Resolve(strings.TrimSpace(rawDir))
}

func (t *GitTool) IsReadOnly(args json.RawMessage) bool {
	var a gitArgs
	if err := json.Unmarshal(args, &a); err != nil || len(a.Args) == 0 {
		return false
	}
	sub := strings.ToLower(strings.TrimSpace(a.Args[0]))
	switch sub {
	case "status", "diff", "log", "show", "rev-parse", "ls-files", "blame":
		return true
	case "branch":
		for _, flag := range a.Args[1:] {
			switch flag {
			case "-d", "-D", "-m", "-M", "-c", "-C", "--delete", "--move", "--copy", "--set-upstream-to":
				return false
			}
			if !strings.HasPrefix(flag, "-") {
				return false
			}
		}
		return true
	default:
		return false
	}
}

func (t *GitTool) Preview(_ context.Context, args json.RawMessage) (PreviewInfo, error) {
	var a gitArgs
	if err := json.Unmarshal(args, &a); err != nil {
		return PreviewInfo{}, err
	}
	absDir, inWS, err := t.resolveDir(a.Dir)
	if err != nil {
		return PreviewInfo{}, err
	}
	risk := "low"
	if !t.IsReadOnly(args) {
		risk = "medium"
		joined := strings.Join(a.Args, " ")
		if strings.Contains(joined, "push") || strings.Contains(joined, "reset --hard") || strings.Contains(joined, "clean -fd") {
			risk = "high"
		}
	}
	if !inWS {
		risk = "high"
	}
	return PreviewInfo{
		Summary:        "git " + strings.Join(a.Args, " "),
		RiskLevel:      risk,
		TargetPath:     absDir,
		OutOfWorkspace: !inWS,
	}, nil
}

func (t *GitTool) Execute(ctx context.Context, args json.RawMessage) (ToolResult, error) {
	var a gitArgs
	if err := json.Unmarshal(args, &a); err != nil {
		return errorResult("invalid git args: %v", err), nil
	}
	if len(a.Args) == 0 {
		return errorResult("args is required"), nil
	}
	absDir, inWS, err := t.resolveDir(a.Dir)
	if err != nil {
		return errorResult("%v", err), nil
	}
	if t.fence.IsDenied(absDir) {
		return errorResult("%v", fmt.Errorf("%w: %s", permission.ErrPathDenied, a.Dir)), nil
	}
	if !inWS {
		return errorResult("git dir %q is outside allowed workspace roots", a.Dir), nil
	}
	runCtx, cancel := context.WithTimeout(ctx, t.timeout)
	defer cancel()
	output, exitCode, timedOut, err := runProcessGroup(runCtx, absDir, "git", a.Args...)
	if timedOut {
		return errorResult("git command timed out or cancelled\n%s", output), nil
	}
	if err != nil {
		return errorResult("git exit code %d\n%s", exitCode, output), nil
	}
	if output == "" {
		output = fmt.Sprintf("git %s succeeded (no output)", a.Args[0])
	}
	return ToolResult{Output: output}, nil
}
