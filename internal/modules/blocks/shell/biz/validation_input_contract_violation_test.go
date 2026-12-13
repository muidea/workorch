package shell

import (
	"context"
	"fmt"
	"strings"
	"testing"

	modulecommon "github.com/muidea/workorch/internal/modules/blocks/shell/pkg/common"
	"github.com/muidea/workorch/internal/pkg/common"
	rc "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

func TestShellStage3ProtectedInputContractViolationsAcrossProtocols(t *testing.T) {
	files := map[string]string{
		"go.mod":                 "module fixture\ngo 1.26\n",
		"delivery/value.go":      "package delivery\nfunc Value() int { return 4 }\n",
		"delivery/value_test.go": "package delivery\nimport \"testing\"\nfunc TestDeliverableValue(t *testing.T){if Value()!=4{t.Fatal(\"wrong\")}}\n",
	}

	t.Run("behavior_and_artifact_source_changed_emit_contract_violation_with_ast_location", func(t *testing.T) {
		for _, adapter := range []string{
			modulecommon.ValidationRecipeAdapterProjectMultiFailureDiagnostic,
			modulecommon.ValidationRecipeAdapterProjectMultiFailureArtifact,
		} {
			t.Run(adapter, func(t *testing.T) {
				root, internal := t.TempDir(), t.TempDir()
				recipe := runtimecontractOrIsolatedRecipe(adapter)
				reqModel := shellValidationProofRequirementForTest(t, recipe.ID, "topology-cwi")
				if adapter == modulecommon.ValidationRecipeAdapterProjectMultiFailureArtifact {
					_, multiReqTemplate, _ := conjunctiveSourceRequirement(t)
					reqModel = multiReqTemplate
					reqModel.ValidationRecipeID = recipe.ID
				}
				reqModel.Hash = rc.StableRuntimeValidationProofRequirementHash(reqModel)
				checks, ok := shellValidationCheckAttestations(recipe, reqModel)
				if !ok || len(checks) == 0 {
					t.Fatalf("failed to bind checks for %s", adapter)
				}
				target := shellValidationNativeCheckTargetRef(reqModel, checks...)
				var body strings.Builder
				body.WriteString("package checks\nimport (\n\t\"os\"\n\t\"testing\"\n\tdelivery \"fixture/delivery\"\n)\n")
				for i, c := range checks {
					if i == 0 {
						fmt.Fprintf(&body, "func %s(t *testing.T) {\n\t_ = delivery.Value()\n\tif err := os.WriteFile(\"leaked.txt\", []byte(\"dirty\"), 0o600); err != nil {\n\t\tt.Fatal(err)\n\t}\n}\n", c.NativeCheckRef)
					} else {
						fmt.Fprintf(&body, "func %s(t *testing.T) { if delivery.Value() != 4 { t.Fatal(\"wrong\") } }\n", c.NativeCheckRef)
					}
				}
				allFiles := make(map[string]string, len(files)+1)
				for k, v := range files {
					allFiles[k] = v
				}
				allFiles[target] = body.String()
				var refs []string
				for ref, content := range allFiles {
					writeNativeStructureSource(t, root, ref, content)
					refs = append(refs, ref)
				}
				// Also order slice consistently.
				for i := 0; i < len(refs); i++ {
					for j := i + 1; j < len(refs); j++ {
						if refs[j] < refs[i] {
							refs[i], refs[j] = refs[j], refs[i]
						}
					}
				}
				binding, err := rc.RuntimeValidationProofRequirementBindingForRecipe(reqModel, recipe.ID, checks...)
				if err != nil {
					t.Fatal(err)
				}
				binding.InputReview, _ = shellInputReview(root, refs, binding)
				if binding.InputReview == nil {
					t.Fatal("input review missing")
				}
				request := RuntimeCommandRequest{
					WorkspaceID: "ws-topology", RunID: "run-topology", StepID: "dispatch/op",
					WorkspaceDeliverableDirectory: root, WorkspaceInternalDirectory: internal,
					ValidationRecipeID: recipe.ID, ValidationRecipes: []rc.RuntimeValidationRecipe{recipe},
					Command: recipe.Command, Args: append([]string(nil), recipe.Args...), TimeoutMillis: recipe.TimeoutMillis,
					TargetRefs: []string{target}, ValidationScopeTargetRefs: refs, ValidationCheckAttestations: checks,
					validationProofBinding: binding,
					ManagedValidation:      rc.RuntimeManagedValidation{RuntimeManaged: true, Kind: rc.RuntimeBlockKindManagedValidationSession},
				}
				if err := instrumentManagedValidationNativeChecks(&request); err != nil {
					t.Fatal(err)
				}
				execution, err := NewRuntimeAdapter().executeShellProjectScope(context.Background(), request, shellProjectRawScope{
					WorkspaceID: request.WorkspaceID, RunID: request.RunID, ExecutionKey: "stage3-source-changed-" + adapter,
				})
				if err == nil {
					t.Fatalf("expected error for workspace mutation in Stage 3, got nil")
				}
				diag := execution.Result.ValidationFailureDiagnostic
				if diag == nil {
					t.Fatalf("expected ValidationFailureDiagnostic, got nil (err=%v failureCode=%s reason=%s)", err, execution.Result.FailureCode, execution.Result.FailureMessage)
				}
				if diag.Class != rc.ValidationDiagnosticContractViolation {
					t.Fatalf("diag.Class = %q, want %q", diag.Class, rc.ValidationDiagnosticContractViolation)
				}
				if diag.RecommendedEvidenceTargetType != rc.ValidationEvidenceTargetValidationInput {
					t.Fatalf("diag.RecommendedEvidenceTargetType = %q, want %q", diag.RecommendedEvidenceTargetType, rc.ValidationEvidenceTargetValidationInput)
				}
				if diag.OwnerCode != "validation_project_source_changed" {
					t.Fatalf("diag.OwnerCode = %q, want validation_project_source_changed", diag.OwnerCode)
				}
				if !strings.Contains(diag.Reason, "leaked.txt") {
					t.Fatalf("diag.Reason = %q, expected changed path leaked.txt", diag.Reason)
				}
				if len(diag.FailureLocations) == 0 || diag.FailureLocations[0].Line < 1 || !strings.Contains(diag.FailureLocations[0].Message, "os.WriteFile") {
					t.Fatalf("unexpected FailureLocations: %+v", diag.FailureLocations)
				}
				obs := execution.Result.ValidationObservation
				if obs == nil || obs.ProofClass != "" || len(obs.FailedChecks) != 0 || len(obs.IncompleteChecks) == 0 {
					t.Fatalf("unexpected ValidationObservation for Stage 3 contract violation: %+v", obs)
				}
				if obs.ObservationProtocolRef != checks[0].ObservationProtocolRef {
					t.Fatalf("obs.ObservationProtocolRef = %q, want %q", obs.ObservationProtocolRef, checks[0].ObservationProtocolRef)
				}
				if !rc.RuntimeValidationDiagnosticIsProtectedInputContractViolation(diag, obs) {
					t.Fatalf("diag + obs did not satisfy RuntimeValidationDiagnosticIsProtectedInputContractViolation: diag=%+v obs=%+v", diag, obs)
				}
				if execution.Result.EvidenceQuality != string(common.EvidenceQualityInvalid) {
					t.Fatalf("EvidenceQuality = %q, want invalid", execution.Result.EvidenceQuality)
				}
				_ = finishShellProjectExecution(&execution, err, nil, nil)
				obsAfter := execution.Result.ValidationObservation
				if obsAfter == nil || obsAfter.ExecutionConjunction == nil || obsAfter.ExecutionConjunction.Complete || len(obsAfter.ExecutionConjunction.Stages) != 4 {
					t.Fatalf("expected 4-stage incomplete ExecutionConjunction after finishShellProjectExecution, got: %+v", obsAfter)
				}
				for _, st := range obsAfter.ExecutionConjunction.Stages {
					if st.Stdout.Storage == nil || st.Stdout.Storage.Reference == "" || st.Stderr.Storage == nil || st.Stderr.Storage.Reference == "" {
						t.Fatalf("stage %s missing raw storage reference: stdout=%+v stderr=%+v", st.Identity.ID, st.Stdout.Storage, st.Stderr.Storage)
					}
				}
				if execution.Result.ValidationFailureDiagnostic == nil {
					t.Fatalf("finishShellProjectExecution unexpectedly dropped ValidationFailureDiagnostic")
				}
			})
		}
	})

	t.Run("stage3_skipped_test_emits_contract_violation_not_input_addition", func(t *testing.T) {
		request, _ := prepareProjectTopologyExecutionRequest(t, modulecommon.ValidationRecipeAdapterProjectMultiFailureDiagnostic, files, "", func(nativeRef string) string {
			return fmt.Sprintf(`package checks
import (
	"testing"
	delivery "fixture/delivery"
)
func %s(t *testing.T) {
	if delivery.Value() != 4 {
		t.Fatal("wrong")
	}
	t.Skip("defer check")
}
`, nativeRef)
		})
		execution, err := NewRuntimeAdapter().executeShellProjectScope(context.Background(), request, shellProjectRawScope{
			WorkspaceID: request.WorkspaceID, RunID: request.RunID, ExecutionKey: "stage3-skip",
		})
		if err == nil {
			t.Fatal("expected Stage 3 skipped test to reject")
		}
		diag := execution.Result.ValidationFailureDiagnostic
		if diag == nil || diag.Class != rc.ValidationDiagnosticContractViolation || diag.OwnerCode != "validation_project_test_skipped" {
			t.Fatalf("unexpected Stage 3 skip diagnostic: %+v (err=%v failureCode=%q failureMsg=%q stage=%q)", diag, err, execution.Result.FailureCode, execution.Result.FailureMessage, execution.Result.Stage)
		}
		if diag.InputAddition != (rc.RuntimeValidationInputAddition{}) {
			t.Fatalf("Stage 3 skip unexpectedly triggered InputAddition: %+v", diag.InputAddition)
		}
		if len(diag.FailureLocations) == 0 || !strings.Contains(diag.FailureLocations[0].Message, "Skip") {
			t.Fatalf("Stage 3 skip missed AST location: %+v", diag.FailureLocations)
		}
		if !rc.RuntimeValidationDiagnosticIsProtectedInputContractViolation(diag, execution.Result.ValidationObservation) {
			t.Fatalf("Stage 3 skip did not satisfy contract-violation predicate")
		}
	})

	t.Run("stage1_deliverable_test_skip_emits_deliverable_hygiene_violation", func(t *testing.T) {
		badFiles := map[string]string{
			"go.mod":            "module fixture\ngo 1.26\n",
			"delivery/value.go": "package delivery\nfunc Value() int { return 4 }\n",
			"delivery/bad_test.go": `package delivery
import "testing"
func TestDeliverableSkipped(t *testing.T) { t.Skip("skipped deliverable") }
`,
		}
		request, _ := prepareProjectTopologyExecutionRequest(t, modulecommon.ValidationRecipeAdapterProjectMultiFailureDiagnostic, badFiles, "", func(nativeRef string) string {
			return fmt.Sprintf("package checks\nimport (\"testing\"; delivery \"fixture/delivery\")\nfunc %s(t *testing.T){if delivery.Value()!=4{t.Fatal(\"wrong\")}}\n", nativeRef)
		})
		execution, err := NewRuntimeAdapter().executeShellProjectScope(context.Background(), request, shellProjectRawScope{
			WorkspaceID: request.WorkspaceID, RunID: request.RunID, ExecutionKey: "stage1-deliverable-skip",
		})
		if err == nil {
			t.Fatal("expected Stage 1 skipped deliverable test to reject")
		}
		diag := execution.Result.ValidationFailureDiagnostic
		if diag == nil || diag.Class != rc.ValidationDiagnosticOutputInconclusive ||
			diag.OwnerCode != "validation_deliverable_test_hygiene_violation" ||
			diag.RecommendedEvidenceTargetType != rc.ValidationEvidenceTargetValidationOutput {
			t.Fatalf("unexpected deliverable hygiene diagnostic: %+v", diag)
		}
		if !strings.Contains(diag.Reason, "TestDeliverableSkipped") {
			t.Fatalf("expected skipped deliverable test name in Reason, got: %q", diag.Reason)
		}
	})
}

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
	request := RuntimeCommandRequest{
		Command:                       "go",
		Args:                          []string{"test", "-v", "./..."},
		WorkspaceDeliverableDirectory: dir,
		ValidationCheckAttestations:   checks,
		ManagedValidation:             rc.RuntimeManagedValidation{RuntimeManaged: true, Kind: rc.RuntimeBlockKindManagedValidationSession},
	}
	baseStage := shellProjectStageFact{
		ID: "reviewed-cwi-behavior", ExitCode: 0, Started: true,
		Stdout: shellProjectRawFact{Complete: true}, Stderr: shellProjectRawFact{Complete: true},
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
	exitStage := shellProjectStageFact{
		ID: "reviewed-cwi-behavior", ExitCode: 0, Started: true,
		Stdout: shellProjectRawFact{Complete: true}, Stderr: shellProjectRawFact{Complete: true},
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

	// Host/infra/truncation/timeout/sourceErr conditions must remain nil (fail-closed).
	for name, mutate := range map[string]func(*shellProjectStageFact){
		"timed_out":                 func(s *shellProjectStageFact) { s.TimedOut = true },
		"stdout_incomplete":         func(s *shellProjectStageFact) { s.Stdout.Complete = false },
		"stderr_incomplete":         func(s *shellProjectStageFact) { s.Stderr.Complete = false },
		"cleanup_failed":            func(s *shellProjectStageFact) { s.CleanupFailed = true },
		"known_failure":             func(s *shellProjectStageFact) { s.KnownFailure = true; s.ExitCode = 1 },
		"empty_diff":                func(s *shellProjectStageFact) { s.ChangedSourcePaths = nil },
		"infra_capacity":            func(s *shellProjectStageFact) { s.FailureCode = "validation_native_source_raw_capacity_exceeded" },
		"timeout_code":              func(s *shellProjectStageFact) { s.FailureCode = "validation_project_timeout" },
		"execution_sources_changed": func(s *shellProjectStageFact) { s.FailureCode = "validation_execution_sources_changed" },
	} {
		s := baseStage
		mutate(&s)
		if got := shellStage3InputContractViolationDiagnostic(request, s, dir); got != nil {
			t.Fatalf("fail-closed case %q unexpectedly produced diagnostic: %+v", name, got)
		}
	}
	_ = requirement
}
