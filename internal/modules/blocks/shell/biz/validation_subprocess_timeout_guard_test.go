package shell

import (
	"context"
	"errors"
	"fmt"
	"github.com/muidea/workorch/internal/modules/blocks/shell/biz/toolchain"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestShellProjectStageTimeoutKillsProcessGroup(t *testing.T) {
	dir := t.TempDir()
	pidFile := filepath.Join(dir, "descendant.pid")
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/workorch-timeout-guard\n\ngo 1.26\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	testSource := fmt.Sprintf(`package timeoutguard

import (
	"os"
	"os/exec"
	"strconv"
	"testing"
)

func TestHungDescendant(t *testing.T) {
	// Inherit stdout/stderr pipe and stay asleep longer than the stage deadline.
	cmd := exec.Command("sh", "-c", "sleep 60")
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(%q, []byte(strconv.Itoa(cmd.Process.Pid)), 0o644); err != nil {
		t.Fatal(err)
	}
	_ = cmd.Wait()
}
`, pidFile)
	if err := os.WriteFile(filepath.Join(dir, "hang_test.go"), []byte(testSource), 0o644); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	start := time.Now()
	fact, err := runShellProjectStage(ctx, dir, nil, toolchain.StageSpec{
		ID:           "project-test",
		Scope:        "root-module:deliverables",
		Args:         []string{"test", "-json", "-count=1", "./..."},
		JSON:         true,
		RequireTests: true,
	})
	elapsed := time.Since(start)
	if err == nil || !fact.TimedOut || fact.FailureCode != "validation_project_timeout" {
		t.Fatalf("expected validation_project_timeout on hung process group, got fact=%+v err=%v", fact, err)
	}
	if elapsed > 12*time.Second {
		t.Fatalf("timeout guard took too long to unwind hung process group: %s", elapsed)
	}

	if rawPID, readErr := os.ReadFile(pidFile); readErr == nil {
		pid, convErr := strconv.Atoi(strings.TrimSpace(string(rawPID)))
		if convErr == nil && pid > 0 {
			killErr := syscall.Kill(pid, 0)
			if !errors.Is(killErr, syscall.ESRCH) {
				_ = syscall.Kill(pid, syscall.SIGKILL)
				t.Fatalf("hung descendant pid=%d survived process-group cleanup: kill(0)=%v", pid, killErr)
			}
		}
	}
}

func TestGitCommandOutputCancelsPromptlyOnExpiredContext(t *testing.T) {
	dir := t.TempDir()
	expired, cancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer cancel()
	start := time.Now()
	if out := gitCommandOutput(expired, dir, "status"); out != "" {
		t.Fatalf("expected empty output on expired ctx, got %q", out)
	}
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("expired gitCommandOutput took too long: %s", elapsed)
	}
}

func TestNativeChannelExpiredContextRejectsWithoutSpawningChild(t *testing.T) {
	if args, ok := shellNativeChildArgs(context.Background(), "TestExample"); ok || len(args) != 0 {
		t.Fatalf("expected ctx without deadline to be rejected, got args=%v ok=%t", args, ok)
	}
	expiredCtx, cancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer cancel()
	if args, ok := shellNativeChildArgs(expiredCtx, "TestExample"); ok || len(args) != 0 {
		t.Fatalf("expected expired ctx to be rejected, got args=%v ok=%t", args, ok)
	}
	canceledCtx, cancelFn := context.WithTimeout(context.Background(), 10*time.Second)
	cancelFn()
	if args, ok := shellNativeChildArgs(canceledCtx, "TestExample"); ok || len(args) != 0 {
		t.Fatalf("expected canceled ctx to be rejected, got args=%v ok=%t", args, ok)
	}
	validCtx, validCancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer validCancel()
	args, ok := shellNativeChildArgs(validCtx, "TestExample")
	if !ok || !slices.Contains(args, "-test.run=^TestExample$") {
		t.Fatalf("expected valid child args on positive deadline, got args=%v ok=%t", args, ok)
	}
}
