package golang

import (
	"fmt"
	"strings"
	"testing"

	"github.com/muidea/workorch/internal/modules/blocks/shell/biz/toolchain"
	rc "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

func TestShellStage3ContractViolationASTAndFailClosedGuards(t *testing.T) {
	recipe, requirement, checks := conjunctiveSourceRequirement(t)
	_ = recipe
	target := shellReviewedNativeCheckTarget(checks[0].NativeCheckRef)
	dir := t.TempDir()
	writeNativeStructureSource(t, dir, target, fmt.Sprintf(`package checks
import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)
func %s(t *testing.T) {
	tmpOut := filepath.Join(t.TempDir(), "ok-bin")
	_ = exec.Command("go", "build", "-o", tmpOut, "./cmd/app").Run()
	_ = os.WriteFile(filepath.Join(t.TempDir(), "ok.txt"), []byte("ok"), 0o600)
	_ = exec.Command("make", "build").Run()
	_ = exec.Command("go", "build", "./cmd/app").Run()
	_ = exec.Command("go", "build", "-o", "bin/app", "./cmd/app").Run()
	_ = os.WriteFile("template.txt", []byte("dirty"), 0o600)
}
`, checks[0].NativeCheckRef))
	request := toolchain.CommandRequest{
		Command:                       "go",
		Args:                          []string{"test", "-v", "./..."},
		WorkspaceDeliverableDirectory: dir,
		ValidationCheckAttestations:   checks,
		ManagedValidation:             rc.RuntimeManagedValidation{RuntimeManaged: true, Kind: rc.RuntimeBlockKindManagedValidationSession},
	}
	baseStage := ProjectStageFact{
		ID: "reviewed-cwi-behavior", ExitCode: 0, Started: true,
		Stdout: toolchain.RawFact{Complete: true}, Stderr: toolchain.RawFact{Complete: true},
		FailureCode:        "validation_project_source_changed",
		ChangedSourcePaths: []string{"added:bin/ai-proxy"},
	}
	// Pass an empty sandbox directory to prove AST scans the immutable WorkspaceDeliverableDirectory.
	diag := shellStage3InputContractViolationDiagnostic(request, baseStage, t.TempDir())
	if diag == nil || len(diag.FailureLocations) != 4 {
		t.Fatalf("expected exact 4 AST locations (make, bare go build, -o bin/app, template.txt WriteFile) and 0 temp-dir false positives, got: %+v", diag)
	}
	wantLines := []int{12, 13, 14, 15}
	for i, loc := range diag.FailureLocations {
		if loc.Line != wantLines[i] {
			t.Fatalf("FailureLocations[%d].Line = %d, want %d (%+v)", i, loc.Line, wantLines[i], diag.FailureLocations)
		}
	}
	if !strings.Contains(diag.FailureLocations[0].Message, "make") ||
		!strings.Contains(diag.FailureLocations[1].Message, "go build") ||
		!strings.Contains(diag.FailureLocations[2].Message, "go build") ||
		!strings.Contains(diag.FailureLocations[3].Message, "os.WriteFile") {
		t.Fatalf("unexpected AST messages: %+v", diag.FailureLocations)
	}

	nativeStage := baseStage
	nativeStage.FailureCode = "validation_native_source_duplicate"
	nativeStage.NativeSourceFailure = "validation_native_source_duplicate"
	nativeStage.ChangedSourcePaths = nil
	if d := shellStage3InputContractViolationDiagnostic(request, nativeStage, dir); d == nil || d.OwnerCode != "validation_native_source_duplicate" || len(d.FailureLocations) == 0 {
		t.Fatalf("expected native source violation diagnostic, got: %+v", d)
	}

	emptyDir := t.TempDir()
	writeNativeStructureSource(t, emptyDir, target, fmt.Sprintf(`package checks
import myos "os"
import . "syscall"
import "testing"
func %s(t *testing.T) {
	fn := myos.Exit
	_ = fn
	Exit(0)
}
`, checks[0].NativeCheckRef))
	exitStage := ProjectStageFact{
		ID: "reviewed-cwi-behavior", ExitCode: 0, Started: true,
		Stdout: toolchain.RawFact{Complete: true}, Stderr: toolchain.RawFact{Complete: true},
		FailureCode: "validation_project_test_empty",
	}
	exitReq := request
	exitReq.WorkspaceDeliverableDirectory = emptyDir
	exitDiag := shellStage3InputContractViolationDiagnostic(exitReq, exitStage, emptyDir)
	if exitDiag == nil || len(exitDiag.FailureLocations) < 3 {
		t.Fatalf("expected FuncDecl + function-value os.Exit + dot-import syscall.Exit FailureLocations on validation_project_test_empty, got: %+v", exitDiag)
	}
	foundOSExitLoc, foundSyscallExitLoc := false, false
	for _, loc := range exitDiag.FailureLocations {
		if loc.Line == 6 && strings.Contains(loc.Message, "os.Exit") {
			foundOSExitLoc = true
		}
		if loc.Line == 8 && strings.Contains(loc.Message, "syscall.Exit") {
			foundSyscallExitLoc = true
		}
	}
	if !foundOSExitLoc || !foundSyscallExitLoc {
		t.Fatalf("missing line-6 os.Exit (%v) or line-8 syscall.Exit (%v) in %+v", foundOSExitLoc, foundSyscallExitLoc, exitDiag.FailureLocations)
	}

	// Clean non-contract-violation and host/infra/truncation/timeout/sourceErr conditions must remain nil (fail-closed).
	for name, mutate := range map[string]func(*ProjectStageFact){
		"timed_out":         func(s *ProjectStageFact) { s.TimedOut = true },
		"stdout_incomplete": func(s *ProjectStageFact) { s.Stdout.Complete = false },
		"stderr_incomplete": func(s *ProjectStageFact) { s.Stderr.Complete = false },
		"cleanup_failed":    func(s *ProjectStageFact) { s.CleanupFailed = true },
		"pure_known_failure": func(s *ProjectStageFact) {
			s.KnownFailure = true
			s.ExitCode = 1
			s.FailureCode = "validation_project_stage_failed"
			s.ChangedSourcePaths = nil
		},
		"known_failure_parent_invalid": func(s *ProjectStageFact) {
			s.KnownFailure = true
			s.ExitCode = 1
			s.FailureCode = "validation_project_stage_failed"
			s.NativeSourceFailure = "validation_native_source_parent_invalid"
			s.ChangedSourcePaths = nil
		},
		"known_failure_peer_invalid": func(s *ProjectStageFact) {
			s.KnownFailure = true
			s.ExitCode = 1
			s.FailureCode = "validation_project_stage_failed"
			s.NativeSourceFailure = "validation_native_source_peer_invalid"
			s.ChangedSourcePaths = nil
		},
		"known_failure_raw_capacity": func(s *ProjectStageFact) {
			s.KnownFailure = true
			s.ExitCode = 1
			s.FailureCode = "validation_project_stage_failed"
			s.NativeSourceFailure = "validation_native_source_raw_capacity_exceeded"
			s.ChangedSourcePaths = nil
		},
		"known_failure_exec_child_timeout": func(s *ProjectStageFact) {
			s.KnownFailure = true
			s.ExitCode = 1
			s.FailureCode = "validation_project_stage_failed"
			s.NativeSourceFailure = "validation_native_source_execution_incomplete"
			s.ChangedSourcePaths = nil
			s.NativeExecutions = []NativeExecutionFact{{
				Identity: rc.RuntimeValidationNativeExecution{TimedOut: true},
				Stdout:   toolchain.RawFact{Complete: true},
				Stderr:   toolchain.RawFact{Complete: true},
			}}
		},
		"empty_diff":                func(s *ProjectStageFact) { s.ChangedSourcePaths = nil },
		"infra_capacity":            func(s *ProjectStageFact) { s.FailureCode = "validation_native_source_raw_capacity_exceeded" },
		"timeout_code":              func(s *ProjectStageFact) { s.FailureCode = "validation_project_timeout" },
		"execution_sources_changed": func(s *ProjectStageFact) { s.FailureCode = "validation_execution_sources_changed" },
	} {
		s := baseStage
		mutate(&s)
		if got := shellStage3InputContractViolationDiagnostic(request, s, dir); got != nil {
			t.Fatalf("fail-closed case %q unexpectedly produced diagnostic: %+v", name, got)
		}
	}

	// FailureDetailsTruncated must also stay fail-closed.
	truncatedObs := &rc.RuntimeValidationObservation{FailureDetailsTruncated: true}
	knownSourceStage := baseStage
	knownSourceStage.KnownFailure = true
	knownSourceStage.ExitCode = 1
	knownSourceStage.FailureCode = "validation_project_stage_failed"
	knownSourceStage.SourceBefore = "before-hash"
	knownSourceStage.SourceAfter = "after-hash"
	if got := shellStage3InputContractViolationDiagnostic(request, knownSourceStage, dir, truncatedObs); got != nil {
		t.Fatalf("FailureDetailsTruncated unexpectedly produced diagnostic: %+v", got)
	}
	if got := shellStage3InputContractViolationDiagnostic(request, knownSourceStage, dir); got == nil || got.OwnerCode != "validation_project_source_changed" || got.ExitCode != 1 {
		t.Fatalf("KnownFailure + ChangedSourcePaths lost contract violation: %+v", got)
	}
	_ = requirement
}

func TestShellDeliverableStageHygieneViolationIgnoresUnknownNonZeroExit(t *testing.T) {
	request := toolchain.CommandRequest{
		Command:            "go",
		Args:               []string{"test", "-json", "./..."},
		ValidationRecipeID: "recipe-1",
		ManagedValidation:  rc.RuntimeManagedValidation{RuntimeManaged: true, Kind: rc.RuntimeBlockKindManagedValidationSession},
	}
	stage := ProjectStageFact{
		ID:           "project-test",
		Started:      true,
		ExitCode:     2,
		KnownFailure: false,
		Stdout:       toolchain.RawFact{Complete: true},
		Stderr:       toolchain.RawFact{Complete: true},
		SkippedTests: []string{"TestOptional"},
	}
	if diag := shellDeliverableStageHygieneViolationDiagnostic(request, stage); diag != nil {
		t.Fatalf("expected nil hygiene diagnostic for unknown non-zero exit with skip, got %+v", diag)
	}
	stage.KnownFailure = true
	if diag := shellDeliverableStageHygieneViolationDiagnostic(request, stage); diag == nil || diag.OwnerCode != "validation_deliverable_test_hygiene_violation" {
		t.Fatalf("expected hygiene diagnostic for KnownFailure + skip, got %+v", diag)
	}
}
