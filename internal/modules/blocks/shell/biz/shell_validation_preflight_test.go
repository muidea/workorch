package shell

import (
	"context"
	"github.com/muidea/workorch/internal/modules/blocks/shell/biz/toolchain"
	"github.com/muidea/workorch/internal/modules/blocks/shell/biz/toolchain/golang"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/muidea/workorch/internal/pkg/common"
	runtimemodel "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

func TestRuntimeAdapterSemanticValidationPreflightRejectsMissingTests(t *testing.T) {
	workspace := t.TempDir()
	writeGoModuleForValidationTest(t, workspace)
	recipe := runtimemodel.RuntimeValidationRecipe{ID: "go-tests", Command: "go", Args: []string{"test", "./..."}}
	err := NewRuntimeAdapter().PreflightRuntimeSemanticValidationRecipe(workspace, recipe, nil)
	if err == nil || !strings.Contains(err.Error(), "no *_test.go files found") {
		t.Fatalf("expected semantic owner preflight to reject missing tests, got %v", err)
	}
}

func TestRuntimeAdapterSemanticValidationPreflightRejectsMissingSealedTarget(t *testing.T) {
	workspace := t.TempDir()
	writeGoModuleForValidationTest(t, workspace)
	if err := os.WriteFile(filepath.Join(workspace, "existing_test.go"), []byte("package main\nimport \"testing\"\nfunc TestExisting(t *testing.T) {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	recipe := runtimemodel.RuntimeValidationRecipe{ID: "go-tests", Command: "go", Args: []string{"test", "./..."}}
	err := NewRuntimeAdapter().PreflightRuntimeSemanticValidationRecipe(workspace, recipe, []string{"missing_test.go"})
	if err == nil || !strings.Contains(err.Error(), `validation target "missing_test.go" does not exist`) {
		t.Fatalf("expected semantic owner preflight to reject missing sealed target, got %v", err)
	}
}

func TestExecuteOperationValidationPreflightRejectsMissingDeclaredTarget(t *testing.T) {
	dir := t.TempDir()
	writeGoModuleForValidationTest(t, dir)
	if err := os.WriteFile(filepath.Join(dir, "main_test.go"), []byte("package main\nimport \"testing\"\nfunc TestHealthz(t *testing.T) {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	result, err := NewRuntimeAdapter().ExecuteOperation(context.Background(), toolchain.CommandRequest{
		WorkspaceDeliverableDirectory: dir,
		Command:                       "go",
		Args:                          []string{"test", "-v", "./..."},
		TargetRefs:                    []string{"missing_test.go"},
	})
	if err == nil || result.Stage != "shell_validation_preflight_failed" || result.FailureCode != "validation_target_missing" ||
		!strings.Contains(result.FailureMessage, "does not exist") {
		t.Fatalf("missing declared validation target result=%+v err=%v", result, err)
	}
}

func TestExecuteOperationValidationPreflightReturnsStructuredFailure(t *testing.T) {
	dir := t.TempDir()
	writeGoModuleForValidationTest(t, dir)
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte("package main\nfunc main() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	adapter := NewRuntimeAdapter()
	result, err := adapter.ExecuteOperation(context.Background(), toolchain.CommandRequest{
		WorkspaceDeliverableDirectory: dir,
		Command:                       "go",
		Args:                          []string{"test", "./...", "-run", "TestHealthz"},
	})
	if err == nil {
		t.Fatal("expected preflight failure")
	}
	if result.Stage != "shell_validation_preflight_failed" {
		t.Fatalf("stage = %q", result.Stage)
	}
	if result.FailureCode != "validation_target_missing" {
		t.Fatalf("failure code = %q", result.FailureCode)
	}
	if !strings.Contains(result.FailureMessage, "no *_test.go files found") && !strings.Contains(err.Error(), "no *_test.go files found") {
		t.Fatalf("message = %q err = %v", result.FailureMessage, err)
	}
	if !strings.Contains(err.Error(), common.ErrInvalidArgument.Error()) && err != common.ErrInvalidArgument {
		// wrapped invalid argument is fine
		if !strings.Contains(strings.ToLower(err.Error()), "invalid") {
			t.Fatalf("unexpected error class: %v", err)
		}
	}
}

func writeGoModuleForValidationTest(t *testing.T, directory string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(directory, "go.mod"), []byte("module example.com/workorch-shell-validation\n\ngo 1.26\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestLiveWorkspaceGoTestPreflight(t *testing.T) {
	root := "/home/rangh/aispace/workorch/.workorch-workspaces/ws-09c99cd1ce52f6b1"
	if _, err := os.Stat(root); err != nil {
		t.Skip(err)
	}
	err := golang.ValidateShellValidationPreflight(root, "go", []string{"test", "-v", "-run", "TestHealthz", "./cmd/proxy"}, toolchain.CommandRequest{})
	if err == nil {
		t.Fatal("expected missing tests on live workspace")
	}
	t.Log(err)
	adapter := NewRuntimeAdapter()
	result, err := adapter.ExecuteOperation(context.Background(), toolchain.CommandRequest{
		WorkspaceDeliverableDirectory: root,
		Command:                       "go",
		Args:                          []string{"test", "-v", "-run", "TestHealthz", "./cmd/proxy"},
	})
	t.Logf("stage=%s code=%s msg=%s err=%v", result.Stage, result.FailureCode, result.FailureMessage, err)
	if result.FailureCode != "validation_target_missing" {
		t.Fatalf("want validation_target_missing got %q", result.FailureCode)
	}
}
