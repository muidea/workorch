package shell

import (
	"context"
	"github.com/muidea/workorch/internal/modules/blocks/shell/biz/toolchain"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFinalizeShellResultPreservesRawOutputOutsideFailureSummary(t *testing.T) {
	exit := int64(2)
	output := toolchain.CommandResult{
		Status:        "failed",
		Stage:         "shell_command_failed",
		Command:       "go",
		Args:          []string{"test", "./..."},
		ExitCode:      exit,
		Stdout:        "ok package",
		Stderr:        "FAIL: TestHealthz\npackage path not found",
		FailureCode:   "shell_exit_nonzero",
		FailureReason: "shell_exit_nonzero",
	}
	result, err := finalizeShellResult(output, context.DeadlineExceeded)
	_ = err
	if result.FailureCode != "shell_exit_nonzero" {
		t.Fatalf("failure code = %q", result.FailureCode)
	}
	if strings.Contains(result.FailureMessage, "stderr=") || strings.Contains(result.FailureMessage, "FAIL: TestHealthz") || result.Stdout != output.Stdout || result.Stderr != output.Stderr {
		t.Fatal("failure summary copied raw output or original output was changed")
	}
	if result.Evidence.Summary == "" || result.Evidence.Summary == "failed" {
		t.Fatalf("evidence summary should carry diagnostics, got %q", result.Evidence.Summary)
	}
	if result.Evidence.ExitCode == nil || *result.Evidence.ExitCode != 2 {
		t.Fatalf("evidence exit code = %v", result.Evidence.ExitCode)
	}
}

func TestExecuteOperationNonzeroExitSetsStructuredFailure(t *testing.T) {
	dir := t.TempDir()
	// false always exits 1
	adapter := NewRuntimeAdapter()
	result, err := adapter.ExecuteOperation(context.Background(), toolchain.CommandRequest{
		WorkspaceDeliverableDirectory: dir,
		Command:                       "false",
	})
	if err == nil {
		t.Fatal("expected nonzero exit error")
	}
	if result.FailureCode != "shell_exit_nonzero" && result.FailureReason != "shell_exit_nonzero" {
		// command_not_found is also acceptable if false is missing, but usually present
		if result.FailureCode == "command_not_found" {
			t.Skip("false command unavailable in environment")
		}
		t.Fatalf("failure code = %q reason = %q", result.FailureCode, result.FailureReason)
	}
	if !strings.Contains(result.FailureMessage, "exit") && !strings.Contains(result.FailureMessage, "exitCode=") {
		t.Fatalf("failure message = %q", result.FailureMessage)
	}
	_ = os.WriteFile(filepath.Join(dir, "keep"), []byte("x"), 0o644)
}
