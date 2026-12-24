package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"syscall"
	"time"

	"github.com/muidea/workorch/internal/permission"
)

const defaultShellTimeout = 120 * time.Second

type ShellTool struct {
	fence    *permission.PathFence
	delegate TerminalDelegate
	timeout  time.Duration
}

func NewShellTool(fence *permission.PathFence, delegate TerminalDelegate, timeout time.Duration) *ShellTool {
	if timeout <= 0 {
		timeout = defaultShellTimeout
	}
	return &ShellTool{fence: fence, delegate: delegate, timeout: timeout}
}

func (t *ShellTool) Name() string { return "shell" }
func (t *ShellTool) Description() string {
	return "Execute a shell command in the workspace using bash -c with process-group termination on timeout/cancel."
}
func (t *ShellTool) JSONSchema() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"command":         map[string]any{"type": "string", "description": "Shell command line to run."},
			"timeout_seconds": map[string]any{"type": "integer", "description": "Optional timeout in seconds (default 120)."},
		},
		"required": []string{"command"},
	}
}
func (t *ShellTool) IsReadOnly(json.RawMessage) bool { return false }

type shellArgs struct {
	Command        string `json:"command"`
	TimeoutSeconds int    `json:"timeout_seconds"`
}

func (t *ShellTool) Preview(_ context.Context, args json.RawMessage) (PreviewInfo, error) {
	var a shellArgs
	if err := json.Unmarshal(args, &a); err != nil {
		return PreviewInfo{}, err
	}
	risk := "medium"
	lower := strings.ToLower(a.Command)
	for _, kw := range []string{"rm -rf", "sudo ", "mkfs", "dd if=", "chmod -r", "curl ", "wget ", "git push"} {
		if strings.Contains(lower, kw) {
			risk = "high"
			break
		}
	}
	return PreviewInfo{
		Summary:    a.Command,
		RiskLevel:  risk,
		TargetPath: t.fence.Root(),
	}, nil
}

func (t *ShellTool) Execute(ctx context.Context, args json.RawMessage) (ToolResult, error) {
	var a shellArgs
	if err := json.Unmarshal(args, &a); err != nil {
		return errorResult("invalid shell args: %v", err), nil
	}
	if strings.TrimSpace(a.Command) == "" {
		return errorResult("command is required"), nil
	}
	timeout := t.timeout
	if a.TimeoutSeconds > 0 {
		timeout = time.Duration(a.TimeoutSeconds) * time.Second
	}
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	if t.delegate != nil {
		if out, code, used, derr := t.delegate.RunCommand(runCtx, a.Command, t.fence.Root()); used {
			if derr != nil {
				return errorResult("terminal delegate failed: %v\n%s", derr, out), nil
			}
			if code != 0 {
				return ToolResult{Output: TruncateOutput(fmt.Sprintf("exit code %d\n%s", code, out)), IsError: true}, nil
			}
			return ToolResult{Output: TruncateOutput(out)}, nil
		}
	}

	output, exitCode, timedOut, err := runProcessGroup(runCtx, t.fence.Root(), "bash", "-c", a.Command)
	if timedOut {
		return errorResult("command timed out or cancelled\n%s", output), nil
	}
	if err != nil {
		return errorResult("exit code %d\n%s", exitCode, output), nil
	}
	if output == "" {
		output = "(no output)"
	}
	return ToolResult{Output: output}, nil
}

// RunShellCommand executes command via bash -c in its own process group with a timeout.
// It is shared by the LLM shell tool and TUI local !<cmd> execution.
func RunShellCommand(ctx context.Context, dir, command string, timeout time.Duration) (output string, exitCode int, cancelled bool, err error) {
	if timeout <= 0 {
		timeout = defaultShellTimeout
	}
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	return runProcessGroup(runCtx, dir, "bash", "-c", command)
}

// runProcessGroup launches name args... in its own process group (Setpgid: true)
// and kills the entire group with SIGKILL if ctx is cancelled.
func runProcessGroup(ctx context.Context, dir, name string, args ...string) (output string, exitCode int, cancelled bool, err error) {
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	buf := NewLogBuffer(MaxOutputBytes)
	cmd.Stdout = buf
	cmd.Stderr = buf

	if err := cmd.Start(); err != nil {
		return err.Error(), -1, false, err
	}
	pgid := cmd.Process.Pid
	waitCh := make(chan error, 1)
	go func() {
		waitCh <- cmd.Wait()
	}()

	select {
	case werr := <-waitCh:
		if werr != nil {
			var ee *exec.ExitError
			if errors.As(werr, &ee) {
				return buf.String(), ee.ExitCode(), false, werr
			}
			return buf.String(), -1, false, werr
		}
		return buf.String(), 0, false, nil
	case <-ctx.Done():
		_ = syscall.Kill(-pgid, syscall.SIGKILL)
		<-waitCh
		return buf.String(), -1, true, ctx.Err()
	}
}
