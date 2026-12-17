package runtime

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"slices"
	"strings"
	"testing"

	shellcommon "github.com/muidea/workorch/internal/modules/blocks/shell/pkg/common"
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/runtimeprofiledecode"
	"github.com/muidea/workorch/internal/pkg/workorchdefaults"
	rc "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

func loadDefaultSoftwareDevDoDRepairConvergenceForTest(t *testing.T) (rc.RuntimeValidationFailureRepairConvergence, rc.RuntimeImplementationWorkPolicy) {
	t.Helper()
	templates, err := workorchdefaults.BuiltinWorkspaceTemplateDefaults()
	if err != nil {
		t.Fatalf("load builtin templates: %v", err)
	}
	for _, tpl := range templates {
		if tpl.ID != "software-dev" {
			continue
		}
		profiles := runtimeprofiledecode.Decode(tpl.ContextHints["profileContracts"])
		for _, profile := range profiles {
			if profile.ID != "software-dev" {
				continue
			}
			for _, req := range profile.EvidenceRequirements {
				if req.Scope == "dodItem" && req.ID == "*" && req.ValidationFailureRepairConvergence != nil && req.ImplementationWorkPolicy != nil {
					return req.ValidationFailureRepairConvergence.Clone(), req.ImplementationWorkPolicy.Clone()
				}
			}
		}
	}
	t.Fatal("default software-dev template dodItem repair convergence missing")
	return rc.RuntimeValidationFailureRepairConvergence{}, rc.RuntimeImplementationWorkPolicy{}
}

func validationMatrixFixture(
	t *testing.T,
	convergence rc.RuntimeValidationFailureRepairConvergence,
	implPolicy rc.RuntimeImplementationWorkPolicy,
	diag *rc.ValidationFailureDiagnostic,
	withFailureObservation bool,
	withFailedChecks bool,
	withIncompleteChecks bool,
	withInputAddition bool,
	withInputRepair bool,
	oversizeFeedback bool,
) (*durableRuntimeStateRepository, *DispatchCoordinator, ExecutionEvidence) {
	t.Helper()
	inputContent := "package fixture\nfunc originalInput() {}\n"
	a := runtimeValidationFailureRepairAggregateForTest(t, convergence, func(a *RuntimeAggregate) {
		a.Facts.Resources.ProviderCeiling = semanticRequestTestCeiling(a.Facts)
		a.Facts.Capabilities.GovernanceKinds = []string{rc.RuntimeBlockKindDecisionRequest}
		validationTargets := []string{"main.go", "go.mod", "go.sum"}
		if withInputRepair {
			validationTargets = append(validationTargets, "input.go")
		}
		a.Facts.Focus.TargetRefs = validationTargets
		for i := range a.Facts.Resources.OperationAdmissibilities {
			if a.Facts.Resources.OperationAdmissibilities[i].OwnerModuleID == rc.RuntimeModuleShell {
				a.Facts.Resources.OperationAdmissibilities[i].TargetRefs = validationTargets
				a.Facts.Resources.OperationAdmissibilities[i].SnapshotID = rc.StableRuntimeOperationAdmissibilitySnapshotID(a.Facts.Resources.OperationAdmissibilities[i])
			}
		}
		policy := implPolicy.Clone()
		policy.TargetSelectorCandidateRefs = []string{"input.go", "main.go"}
		a.Facts.DefinitionFocuses[0].ImplementationWorkPolicy = &policy
		a.Facts.Activation.ExecutionContract.ProfileContracts = []rc.RuntimeProfileContract{{
			ID: "software-dev",
			EvidenceRequirements: []rc.RuntimeProfileEvidenceRequirement{{
				ID:                                 "*",
				Scope:                              "dodItem",
				RequiredEvidenceKinds:              []string{rc.EvidenceKindValidation},
				AcceptedStepKinds:                  []string{rc.RuntimeBlockKindManagedValidationSession},
				ImplementationWorkPolicy:           &policy,
				ValidationFailureRepairConvergence: &convergence,
			}},
		}}
		a.Facts.Capabilities.StateChangeKinds = append(a.Facts.Capabilities.StateChangeKinds, rc.StepKindFileEdit, rc.StepKindFileWrite, rc.RuntimeBlockKindPatchApply)
		a.Definition.CapabilityContract = append(a.Definition.CapabilityContract, rc.StepKindFileEdit, rc.StepKindFileWrite, rc.RuntimeBlockKindPatchApply)
	})
	a.SemanticPlanning = rc.RuntimeSemanticPlanningLedger{}
	runtimeTestEnsureSemanticPlanningLedger(t, &a, func(a *RuntimeAggregate) {
		for i := range a.Facts.Resources.OperationAdmissibilities {
			c := &a.Facts.Resources.OperationAdmissibilities[i]
			if c.OwnerModuleID != rc.RuntimeModuleShell {
				continue
			}
			c.TargetRefs = []string{"main.go", "go.mod", "go.sum"}
			if withInputRepair {
				c.TargetRefs = append(c.TargetRefs, "input.go")
			}
			for j := range c.ValidationSurfaces {
				c.ValidationSurfaces[j].InputTargetRefs = []string{"input.go"}
				c.ValidationSurfaces[j].InputTargetOwnerModuleID = rc.RuntimeModuleFile
				for k := range c.ValidationSurfaces[j].ProofRequirementBindings {
					b := &c.ValidationSurfaces[j].ProofRequirementBindings[k]
					if withInputRepair && len(b.CheckAttestations) > 0 && b.CheckAttestations[0].SupplementalNativeCheckRef == "" {
						b.CheckAttestations[0].SupplementalNativeCheckRef = b.CheckAttestations[0].NativeCheckRef + "_Behavior"
					}
					b.InputReview = &rc.RuntimeValidationInputReviewSubject{
						ProtocolRef:     rc.RuntimeValidationInputReviewProtocol,
						EvaluationScope: rc.RuntimeValidationInputSemantics,
						Files: []rc.RuntimeValidationInputReviewFile{{
							TargetRef:   "input.go",
							Content:     inputContent,
							ContentHash: rc.RuntimeValidationInputContentHash(inputContent),
						}},
					}
					b.InputReview.Hash = rc.StableRuntimeValidationInputReviewSubjectHash(*b.InputReview, *b)
				}
			}
			c.ValidationRecipes[0].InputReviewProtocolRef = rc.RuntimeValidationInputReviewProtocol
			c.ValidationRecipes[0].AdapterRef = "owner/review"
			c.SnapshotID = rc.StableRuntimeOperationAdmissibilitySnapshotID(*c)
		}
	})
	runtimeTestProjectSemanticBindingPreimages(t, &a)
	runtimeTestSealCanonicalCWILedger(t, &a)
	a.Decision = mustReduceRuntimeState(t, a.Facts)

	repo := &durableRuntimeStateRepository{aggregate: a}
	coordinator, err := NewDispatchCoordinator(repo)
	if err != nil {
		t.Fatal(err)
	}
	candidate := validationCandidate()
	candidate.Validation.Operations[0].Operation.TargetRefs = []string{"main.go", "go.mod", "go.sum"}
	if withInputRepair {
		candidate.Validation.Operations[0].Operation.TargetRefs = append(candidate.Validation.Operations[0].Operation.TargetRefs, "input.go")
	}
	sealed := sealCandidateForTest(t, repo, candidate)
	evidence := runtimeRejectedValidationEvidenceForTest(t, sealed, "matrix-rejection", diag.Class)
	diagCopy := diag.Clone()
	binding := sealed.Facts.Focus.CoverageEvidenceBindings[0]
	if withInputAddition {
		diagCopy.InputAddition = rc.RuntimeValidationInputAddition{
			RequiredCheckRef:       binding.Proofs[0].RequiredCheckRefs[0],
			OriginalNativeCheckRef: binding.Proofs[0].ValidationCheckAttestations[0].NativeCheckRef,
			NativeCheckRef:         binding.Proofs[0].ValidationCheckAttestations[0].NativeCheckRef + "_Behavior",
			TargetRef:              "workorch_validation/supplement/check_test.go",
			ContentContractRef:     "shell/go-test-input/supplement/v1",
			ContentRequirements:    "add exact behavior check",
		}
	}
	if withInputRepair {
		diagCopy.TargetRefs = []string{"input.go"}
		diagCopy.InputLocations = []rc.RuntimeValidationInputLocation{{TargetRef: "input.go", Line: 2, Column: 6, Code: "undefined_identifier", Symbol: "originalInput"}}
		diagCopy.InputRepair = &rc.RuntimeValidationInputRepair{
			ContractRef:                "shell/validation-input/unambiguous-data-symbol-case/v1",
			RequiredCheckRef:           binding.Proofs[0].RequiredCheckRefs[0],
			ObservationProtocolRef:     binding.Proofs[0].ValidationCheckAttestations[0].ObservationProtocolRef,
			OriginalNativeCheckRef:     binding.Proofs[0].ValidationCheckAttestations[0].NativeCheckRef,
			SupplementalNativeCheckRef: binding.Proofs[0].ValidationCheckAttestations[0].SupplementalNativeCheckRef,
			TargetRef:                  "input.go",
			BeforeHash:                 rc.RuntimeValidationInputContentHash(inputContent),
			AfterHash:                  rc.RuntimeValidationInputContentHash("package fixture\nfunc originalinput() {}\n"),
			Corrections:                []rc.RuntimeValidationInputSymbolCorrection{{Line: 2, Column: 6, Before: "originalInput", After: "originalinput"}},
		}
	}
	sealedScope, err := runtimeValidationScopeTargetRefs(*sealed.ActiveDispatch, sealed.ActiveDispatch.Candidate.Validation.Operations[0].Operation)
	if err != nil {
		t.Fatal(err)
	}
	if withFailureObservation {
		observation := rc.RuntimeValidationFailureObservation{
			WorkspaceID:               sealed.Facts.WorkspaceID,
			RunID:                     sealed.Facts.RunID,
			AuthoritySnapshotID:       sealed.ActiveDispatch.Transaction.AuthoritySnapshotID,
			DispatchID:                sealed.ActiveDispatch.ID,
			OperationID:               evidence.OperationID,
			FailureSignature:          evidence.Failure.Signature,
			TargetRole:                sealed.ActiveDispatch.FocusTargetRole,
			DiagnosticClass:           diagCopy.Class,
			CandidateTargetRefs:       append([]string(nil), diagCopy.TargetRefs...),
			ValidationScopeTargetRefs: sealedScope,
		}
		observation.DiagnosticHash = rc.StableRuntimeValidationFailureObservationDiagnosticHash(diagCopy, observation.ValidationScopeTargetRefs)
		evidence.Failure.ValidationFailureObservation = &observation
	} else {
		evidence.Failure.ValidationFailureObservation = nil
	}
	evidence.Failure.ValidationDiagnostic = &diagCopy
	attachRuntimeTestOwnerReceipt(t, &repo.aggregate, &evidence)
	obs := evidence.Receipt.Evidence.Validation
	check := obs.ExecutedChecks[0]
	if withIncompleteChecks {
		obs.PassedChecks = nil
		obs.IncompleteChecks = []string{check}
	}
	if withFailedChecks {
		obs.PassedChecks = nil
		obs.FailedChecks = []string{check}
		obs.FailureDetailProtocolRef = rc.RuntimeValidationFailureDetailProtocol
		body := "expected 4, got 3"
		if oversizeFeedback {
			// Exceed 64KiB SemanticExecutionFeedback capacity using CheckFailures.
			for i := 0; i < 6; i++ {
				chunk := fmt.Sprintf("check-%d: %s", i, strings.Repeat("x", rc.RuntimeValidationAssertionMaxBytes-32))
				sum := sha256.Sum256([]byte(chunk))
				checkID := fmt.Sprintf("%s-%d", check, i)
				if i > 0 {
					obs.ExecutedChecks = append(obs.ExecutedChecks, checkID)
					obs.FailedChecks = append(obs.FailedChecks, checkID)
				} else {
					checkID = check
				}
				obs.CheckFailures = append(obs.CheckFailures, rc.RuntimeValidationCheckFailure{
					CheckRef:       checkID,
					CaseRef:        checkID,
					TargetRef:      "input.go",
					Line:           i + 1,
					DiagnosticHash: hex.EncodeToString(sum[:]),
					ComparisonHash: hex.EncodeToString(sum[:]),
					AssertionText:  chunk,
				})
			}
		} else {
			sum := sha256.Sum256([]byte(body))
			obs.CheckFailures = []rc.RuntimeValidationCheckFailure{{
				CheckRef:       check,
				CaseRef:        check,
				TargetRef:      "input.go",
				Line:           2,
				DiagnosticHash: hex.EncodeToString(sum[:]),
				ComparisonHash: hex.EncodeToString(sum[:]),
				AssertionText:  body,
			}}
		}
	}
	deps := rc.CloneRuntimeOwnerRevisionSet(evidence.Receipt.Evidence.OwnerRevisionSet)
	if deps == nil {
		deps = &rc.RuntimeOwnerRevisionSet{DefinitionRevision: a.Definition.Revision}
	}
	deps.Entries = append(deps.Entries, rc.RuntimeOwnerRevisionRef{
		OwnerKind:       "capability",
		OwnerInstanceID: rc.RuntimeModuleShell + "/" + string(a.Facts.WorkspaceID),
		ResourceKind:    string(rc.RuntimeResourceWorkspaceTarget),
		ResourceID:      "input.go",
		Revision:        rc.RuntimeValidationInputContentHash(inputContent),
		DependencyHash:  strings.Repeat("a", 64),
	})
	*deps = deps.WithHash()
	evidence.Receipt.Evidence.OwnerRevisionSet = deps
	for i := range repo.aggregate.OperationReceipts {
		if repo.aggregate.OperationReceipts[i].ExecutionKey == evidence.Receipt.ExecutionKey {
			repo.aggregate.OperationReceipts[i] = evidence.Receipt.Clone()
		}
	}
	for i := range repo.aggregate.ActiveDispatch.OperationExecutions {
		repo.aggregate.ActiveDispatch.OperationExecutions[i].OwnerReceiptHash = rc.StableRuntimeOperationReceiptHash(*evidence.Receipt)
	}
	return repo, coordinator, evidence
}

func TestValidationFailureConvergenceMatrixAgainstDefaultProfile(t *testing.T) {
	convergence, implPolicy := loadDefaultSoftwareDevDoDRepairConvergenceForTest(t)

	type matrixCase struct {
		name                 string
		diag                 rc.ValidationFailureDiagnostic
		withObs              bool
		withFailedChecks     bool
		withIncompleteChecks bool
		withAddition         bool
		withInputRepair      bool
		oversizeFeedback     bool
		incompleteDetails    bool
		submitConsistent     bool
		submitConflict       bool
		wantTerminalCode     string
		wantAwaitConfirm     bool
		wantPendingWork      bool
		wantInputReview      bool
		wantInputRevision    bool
		wantReopenRoute      string
	}

	cases := []matrixCase{
		{
			name: "source_compile_failed_observed",
			diag: rc.ValidationFailureDiagnostic{
				SchemaVersion: rc.ValidationFailureDiagnosticSchemaVersion, Class: rc.ValidationDiagnosticBuildFailed,
				OwnerCode: shellcommon.ValidationDiagnosticCodeSourceCompileFailed, RecommendedEvidenceTargetType: rc.ValidationEvidenceTargetFailureSurface,
				Stage: "project-test", Operation: rc.RuntimeBlockKindManagedValidationSession, CommandKind: "go", ExitCode: 1,
				TargetRefs: []string{"main.go"},
			},
			withObs:          true,
			wantAwaitConfirm: true,
		},
		{
			name: "module_manifest_parse_failed_observed",
			diag: rc.ValidationFailureDiagnostic{
				SchemaVersion: rc.ValidationFailureDiagnosticSchemaVersion, Class: rc.ValidationDiagnosticBuildFailed,
				OwnerCode: shellcommon.ValidationDiagnosticCodeModuleManifestParseFailed, RecommendedEvidenceTargetType: rc.ValidationEvidenceTargetFailureSurface,
				Stage: "project-build", Operation: rc.RuntimeBlockKindManagedValidationSession, CommandKind: "go", ExitCode: 1,
				TargetRefs: []string{"go.mod"},
			},
			withObs:          true,
			wantAwaitConfirm: true,
		},
		{
			name: "source_compile_over_capacity_reopens_work",
			diag: rc.ValidationFailureDiagnostic{
				SchemaVersion: rc.ValidationFailureDiagnosticSchemaVersion, Class: rc.ValidationDiagnosticBuildFailed,
				OwnerCode: shellcommon.ValidationDiagnosticCodeSourceCompileFailed, RecommendedEvidenceTargetType: rc.ValidationEvidenceTargetValidationOutput,
				Stage: "project-build", Operation: rc.RuntimeBlockKindManagedValidationSession, CommandKind: "go", ExitCode: 1,
				FailureLocations: []rc.RuntimeValidationFailureLocation{{TargetRef: "main.go", Line: 1, Column: 1, Message: "undefined: x"}},
			},
			wantReopenRoute: "source-compile-over-capacity-to-implementation-work",
		},
		{
			name: "protected_input_compile_failed_reviews_then_reopens_on_consistent",
			diag: rc.ValidationFailureDiagnostic{
				SchemaVersion: rc.ValidationFailureDiagnosticSchemaVersion, Class: rc.ValidationDiagnosticBuildFailed,
				OwnerCode: shellcommon.ValidationDiagnosticCodeInputCompileFailed, RecommendedEvidenceTargetType: rc.ValidationEvidenceTargetValidationInput,
				Stage: "project-test", Operation: rc.RuntimeBlockKindManagedValidationSession, CommandKind: "go", ExitCode: 1,
				FailureLocations: []rc.RuntimeValidationFailureLocation{{TargetRef: "input.go", Line: 2, Column: 1, Message: "undefined: Delivered"}},
			},
			submitConsistent: true,
			wantReopenRoute:  "validation-input-compile-failure-to-implementation-work",
		},
		{
			name: "protected_input_compile_failed_reviews_then_input_revision_on_conflict",
			diag: rc.ValidationFailureDiagnostic{
				SchemaVersion: rc.ValidationFailureDiagnosticSchemaVersion, Class: rc.ValidationDiagnosticBuildFailed,
				OwnerCode: shellcommon.ValidationDiagnosticCodeInputCompileFailed, RecommendedEvidenceTargetType: rc.ValidationEvidenceTargetValidationInput,
				Stage: "project-test", Operation: rc.RuntimeBlockKindManagedValidationSession, CommandKind: "go", ExitCode: 1,
				FailureLocations: []rc.RuntimeValidationFailureLocation{{TargetRef: "input.go", Line: 2, Column: 1, Message: "newline in string literal"}},
			},
			submitConflict:    true,
			wantInputRevision: true,
		},
		{
			name: "input_symbol_case_mismatch_keeps_attested_patch_route",
			diag: rc.ValidationFailureDiagnostic{
				SchemaVersion: rc.ValidationFailureDiagnosticSchemaVersion, Class: rc.ValidationDiagnosticBuildFailed,
				OwnerCode: "validation_input_symbol_case_mismatch", RecommendedEvidenceTargetType: rc.ValidationEvidenceTargetValidationInput,
				Stage: "ordinary-test", Operation: rc.RuntimeBlockKindManagedValidationSession, CommandKind: "go", ExitCode: 1,
			},
			withObs:          true,
			withInputRepair:  true,
			wantAwaitConfirm: true,
		},
		{
			name: "test_failed_observed_reviews_then_awaits_confirmation",
			diag: rc.ValidationFailureDiagnostic{
				SchemaVersion: rc.ValidationFailureDiagnosticSchemaVersion, Class: rc.ValidationDiagnosticTestFailed,
				OwnerCode: shellcommon.ValidationDiagnosticCodeTestFailed, RecommendedEvidenceTargetType: rc.ValidationEvidenceTargetBehaviorEvidence,
				Stage: "reviewed-cwi-behavior", Operation: rc.RuntimeBlockKindManagedValidationSession, CommandKind: "go", ExitCode: 1,
				TargetRefs: []string{"main.go"},
			},
			withObs:          true,
			withFailedChecks: true,
			submitConsistent: true,
			wantAwaitConfirm: true,
		},
		{
			name: "artifact_validation_failed_observed_reviews_then_awaits_confirmation",
			diag: rc.ValidationFailureDiagnostic{
				SchemaVersion: rc.ValidationFailureDiagnosticSchemaVersion, Class: rc.ValidationDiagnosticTestFailed,
				OwnerCode: shellcommon.ValidationDiagnosticCodeArtifactValidationFailed, RecommendedEvidenceTargetType: rc.ValidationEvidenceTargetFailureSurface,
				Stage: "project-test", Operation: rc.RuntimeBlockKindManagedValidationSession, CommandKind: "go", ExitCode: 1,
				TargetRefs: []string{"main.go"},
			},
			withObs:          true,
			withFailedChecks: true,
			submitConsistent: true,
			wantAwaitConfirm: true,
		},
		{
			name: "artifact_validation_unattributed_reviews_then_reopens",
			diag: rc.ValidationFailureDiagnostic{
				SchemaVersion: rc.ValidationFailureDiagnosticSchemaVersion, Class: rc.ValidationDiagnosticTestFailed,
				OwnerCode: shellcommon.ValidationDiagnosticCodeArtifactValidationFailed, RecommendedEvidenceTargetType: rc.ValidationEvidenceTargetValidationOutput,
				Stage: "project-test", Operation: rc.RuntimeBlockKindManagedValidationSession, CommandKind: "go", ExitCode: 1,
			},
			withFailedChecks: true,
			submitConsistent: true,
			wantReopenRoute:  "artifact-validation-failure-to-implementation-work",
		},
		{
			name: "test_failure_unattributed_reviews_then_reopens",
			diag: rc.ValidationFailureDiagnostic{
				SchemaVersion: rc.ValidationFailureDiagnosticSchemaVersion, Class: rc.ValidationDiagnosticTestFailed,
				OwnerCode: "validation_test_failure_unattributed", RecommendedEvidenceTargetType: rc.ValidationEvidenceTargetValidationOutput,
				Stage: "project-test", Operation: rc.RuntimeBlockKindManagedValidationSession, CommandKind: "go", ExitCode: 1,
			},
			withFailedChecks: true,
			submitConsistent: true,
			wantReopenRoute:  "test-failure-unattributed-to-implementation-work",
		},
		{
			name: "behavior_unobserved_reviews_then_reopens",
			diag: rc.ValidationFailureDiagnostic{
				SchemaVersion: rc.ValidationFailureDiagnosticSchemaVersion, Class: rc.ValidationDiagnosticOutputInconclusive,
				Unavailability: rc.ValidationDiagnosticBehaviorUnobserved,
				OwnerCode:      "validation_failure_behavior_unobserved", RecommendedEvidenceTargetType: rc.ValidationEvidenceTargetValidationOutput,
				Stage: "project-test", Operation: rc.RuntimeBlockKindManagedValidationSession, CommandKind: "go", ExitCode: 1,
			},
			withFailedChecks: true,
			submitConsistent: true,
			wantReopenRoute:  "behavior-unobserved-to-implementation-work",
		},
		{
			name: "reproduction_unavailable_reviews_then_reopens",
			diag: rc.ValidationFailureDiagnostic{
				SchemaVersion: rc.ValidationFailureDiagnosticSchemaVersion, Class: rc.ValidationDiagnosticOutputInconclusive,
				Unavailability: rc.ValidationDiagnosticReproductionUnavailable,
				OwnerCode:      "validation_failure_reproduction_unavailable", RecommendedEvidenceTargetType: rc.ValidationEvidenceTargetValidationOutput,
				Stage: "project-test", Operation: rc.RuntimeBlockKindManagedValidationSession, CommandKind: "go", ExitCode: 1,
			},
			withFailedChecks: true,
			submitConsistent: true,
			wantReopenRoute:  "reproduction-unavailable-to-implementation-work",
		},
		{
			name: "sources_over_capacity_reviews_then_reopens",
			diag: rc.ValidationFailureDiagnostic{
				SchemaVersion: rc.ValidationFailureDiagnosticSchemaVersion, Class: rc.ValidationDiagnosticOutputInconclusive,
				Unavailability: rc.ValidationDiagnosticCapacityExceeded,
				OwnerCode:      "validation_failure_sources_over_capacity", RecommendedEvidenceTargetType: rc.ValidationEvidenceTargetValidationOutput,
				Stage: "project-test", Operation: rc.RuntimeBlockKindManagedValidationSession, CommandKind: "go", ExitCode: 1,
			},
			withFailedChecks: true,
			submitConsistent: true,
			wantReopenRoute:  "sources-over-capacity-to-implementation-work",
		},
		{
			name: "sources_over_capacity_with_oversize_feedback_falls_back_to_reopen",
			diag: rc.ValidationFailureDiagnostic{
				SchemaVersion: rc.ValidationFailureDiagnosticSchemaVersion, Class: rc.ValidationDiagnosticOutputInconclusive,
				Unavailability: rc.ValidationDiagnosticCapacityExceeded,
				OwnerCode:      "validation_failure_sources_over_capacity", RecommendedEvidenceTargetType: rc.ValidationEvidenceTargetValidationOutput,
				Stage: "project-test", Operation: rc.RuntimeBlockKindManagedValidationSession, CommandKind: "go", ExitCode: 1,
			},
			withFailedChecks: true,
			oversizeFeedback: true,
			wantReopenRoute:  "sources-over-capacity-to-implementation-work",
		},
		{
			name: "sources_over_capacity_with_incomplete_details_remains_terminal",
			diag: rc.ValidationFailureDiagnostic{
				SchemaVersion: rc.ValidationFailureDiagnosticSchemaVersion, Class: rc.ValidationDiagnosticOutputInconclusive,
				Unavailability: rc.ValidationDiagnosticCapacityExceeded,
				OwnerCode:      "validation_failure_sources_over_capacity", RecommendedEvidenceTargetType: rc.ValidationEvidenceTargetValidationOutput,
				Stage: "project-test", Operation: rc.RuntimeBlockKindManagedValidationSession, CommandKind: "go", ExitCode: 1,
			},
			withFailedChecks:  true,
			oversizeFeedback:  true,
			incompleteDetails: true,
			wantTerminalCode:  "validation_failure_feedback_capacity_exceeded",
		},
		{
			name: "missing_behavior_to_new_validation_input_prospective",
			diag: rc.ValidationFailureDiagnostic{
				SchemaVersion: rc.ValidationFailureDiagnosticSchemaVersion, Class: rc.ValidationDiagnosticOutputInconclusive,
				OwnerCode: "validation_workspace_behavior_unobserved", RecommendedEvidenceTargetType: rc.ValidationEvidenceTargetValidationOutput,
				Stage: "ordinary-test", Operation: rc.RuntimeBlockKindManagedValidationSession, CommandKind: "go", ExitCode: 1,
			},
			withAddition:    true,
			wantPendingWork: true,
		},
		{
			name: "supplement_behavior_unobserved_reviews_then_input_revision_on_conflict",
			diag: rc.ValidationFailureDiagnostic{
				SchemaVersion: rc.ValidationFailureDiagnosticSchemaVersion, Class: rc.ValidationDiagnosticOutputInconclusive,
				Unavailability: rc.ValidationDiagnosticBehaviorUnobserved,
				OwnerCode:      "validation_workspace_behavior_supplement_unobserved", RecommendedEvidenceTargetType: rc.ValidationEvidenceTargetValidationOutput,
				Stage: "reviewed-cwi-behavior", Operation: rc.RuntimeBlockKindManagedValidationSession, CommandKind: "go", ExitCode: 1,
			},
			withIncompleteChecks: true,
			submitConflict:       true,
			wantInputRevision:    true,
		},
		{
			name: "supplement_behavior_unobserved_consistent_stays_fail_closed",
			diag: rc.ValidationFailureDiagnostic{
				SchemaVersion: rc.ValidationFailureDiagnosticSchemaVersion, Class: rc.ValidationDiagnosticOutputInconclusive,
				Unavailability: rc.ValidationDiagnosticBehaviorUnobserved,
				OwnerCode:      "validation_workspace_behavior_supplement_unobserved", RecommendedEvidenceTargetType: rc.ValidationEvidenceTargetValidationOutput,
				Stage: "reviewed-cwi-behavior", Operation: rc.RuntimeBlockKindManagedValidationSession, CommandKind: "go", ExitCode: 1,
			},
			withIncompleteChecks: true,
			submitConsistent:     true,
			wantTerminalCode:     runtimeValidationFailureDiagnosticUnavailable,
		},
		{
			name: "behavior_unverifiable_reviews_then_input_revision_on_conflict",
			diag: rc.ValidationFailureDiagnostic{
				SchemaVersion: rc.ValidationFailureDiagnosticSchemaVersion, Class: rc.ValidationDiagnosticOutputInconclusive,
				Unavailability: rc.ValidationDiagnosticBehaviorUnobserved,
				OwnerCode:      "validation_workspace_behavior_unverifiable", RecommendedEvidenceTargetType: rc.ValidationEvidenceTargetValidationOutput,
				Stage: "project-test-race", Operation: rc.RuntimeBlockKindManagedValidationSession, CommandKind: "go", ExitCode: 1,
			},
			withIncompleteChecks: true,
			submitConflict:       true,
			wantInputRevision:    true,
		},
		{
			name: "behavior_unverifiable_consistent_stays_fail_closed",
			diag: rc.ValidationFailureDiagnostic{
				SchemaVersion: rc.ValidationFailureDiagnosticSchemaVersion, Class: rc.ValidationDiagnosticOutputInconclusive,
				Unavailability: rc.ValidationDiagnosticBehaviorUnobserved,
				OwnerCode:      "validation_workspace_behavior_unverifiable", RecommendedEvidenceTargetType: rc.ValidationEvidenceTargetValidationOutput,
				Stage: "project-test-race", Operation: rc.RuntimeBlockKindManagedValidationSession, CommandKind: "go", ExitCode: 1,
			},
			withIncompleteChecks: true,
			submitConsistent:     true,
			wantTerminalCode:     runtimeValidationFailureDiagnosticUnavailable,
		},
		{
			name: "behavior_unverifiable_without_unavailability_stays_fail_closed",
			diag: rc.ValidationFailureDiagnostic{
				SchemaVersion: rc.ValidationFailureDiagnosticSchemaVersion, Class: rc.ValidationDiagnosticOutputInconclusive,
				OwnerCode: "validation_workspace_behavior_unverifiable", RecommendedEvidenceTargetType: rc.ValidationEvidenceTargetValidationOutput,
				Stage: "project-test-race", Operation: rc.RuntimeBlockKindManagedValidationSession, CommandKind: "go", ExitCode: 1,
			},
			withIncompleteChecks: true,
			wantTerminalCode:     "validation_failure_repair_route_unavailable",
		},
		{
			name: "protected_input_contract_violation_reviews_then_input_revision_on_conflict",
			diag: rc.ValidationFailureDiagnostic{
				SchemaVersion: rc.ValidationFailureDiagnosticSchemaVersion, Class: rc.ValidationDiagnosticContractViolation,
				OwnerCode: "validation_project_source_changed", RecommendedEvidenceTargetType: rc.ValidationEvidenceTargetValidationInput,
				Stage: "project-behavior", Operation: rc.RuntimeBlockKindManagedValidationSession, CommandKind: "go", ExitCode: 0,
				FailureLocations: []rc.RuntimeValidationFailureLocation{{TargetRef: "input.go", Line: 12, Message: "validation test modified workspace file"}},
			},
			withIncompleteChecks: true,
			submitConflict:       true,
			wantInputRevision:    true,
		},
		{
			name: "protected_input_contract_violation_consistent_stays_fail_closed",
			diag: rc.ValidationFailureDiagnostic{
				SchemaVersion: rc.ValidationFailureDiagnosticSchemaVersion, Class: rc.ValidationDiagnosticContractViolation,
				OwnerCode: "validation_project_source_changed", RecommendedEvidenceTargetType: rc.ValidationEvidenceTargetValidationInput,
				Stage: "project-behavior", Operation: rc.RuntimeBlockKindManagedValidationSession, CommandKind: "go", ExitCode: 0,
				FailureLocations: []rc.RuntimeValidationFailureLocation{{TargetRef: "input.go", Line: 12, Message: "validation test modified workspace file"}},
			},
			withIncompleteChecks: true,
			submitConsistent:     true,
			wantTerminalCode:     "validation_failure_repair_route_unavailable",
		},
		{
			name: "deliverable_test_hygiene_violation_reopens_implementation_work",
			diag: rc.ValidationFailureDiagnostic{
				SchemaVersion: rc.ValidationFailureDiagnosticSchemaVersion, Class: rc.ValidationDiagnosticOutputInconclusive,
				OwnerCode: "validation_deliverable_test_hygiene_violation", RecommendedEvidenceTargetType: rc.ValidationEvidenceTargetValidationOutput,
				Stage: "project-test", Operation: rc.RuntimeBlockKindManagedValidationSession, CommandKind: "go", ExitCode: 0,
				FailureLocations: []rc.RuntimeValidationFailureLocation{{TargetRef: "deliverable_test.go", Line: 8, Message: "deliverable test called t.Skip"}},
			},
			withIncompleteChecks: true,
			wantReopenRoute:      "deliverable-test-hygiene-to-implementation-work",
		},
		{
			name: "deadline_exceeded_with_locations_reviews_then_reopens",
			diag: rc.ValidationFailureDiagnostic{
				SchemaVersion: rc.ValidationFailureDiagnosticSchemaVersion, Class: rc.ValidationDiagnosticOutputInconclusive,
				Unavailability: rc.ValidationDiagnosticDeadlineExceeded,
				OwnerCode:      "validation_failure_deadline_exceeded", RecommendedEvidenceTargetType: rc.ValidationEvidenceTargetValidationOutput,
				Stage: "reviewed-cwi-behavior", Operation: rc.RuntimeBlockKindManagedValidationSession, CommandKind: "go", ExitCode: 1,
				FailureLocations: []rc.RuntimeValidationFailureLocation{{TargetRef: "input.go", Line: 122, Message: "missing deliverable behavior"}},
			},
			withFailedChecks: true,
			submitConsistent: true,
			wantReopenRoute:  "diagnostic-deadline-exceeded-to-implementation-work",
		},
		{
			name: "deadline_exceeded_without_locations_consistent_stays_fail_closed",
			diag: rc.ValidationFailureDiagnostic{
				SchemaVersion: rc.ValidationFailureDiagnosticSchemaVersion, Class: rc.ValidationDiagnosticOutputInconclusive,
				Unavailability: rc.ValidationDiagnosticDeadlineExceeded,
				OwnerCode:      "validation_failure_deadline_exceeded", RecommendedEvidenceTargetType: rc.ValidationEvidenceTargetValidationOutput,
				Stage: "reviewed-cwi-behavior", Operation: rc.RuntimeBlockKindManagedValidationSession, CommandKind: "go", ExitCode: 1,
			},
			withFailedChecks: true,
			submitConsistent: true,
			wantTerminalCode: runtimeValidationFailureDiagnosticUnavailable,
		},
		{
			name: "execution_unavailable_with_locations_consistent_stays_fail_closed",
			diag: rc.ValidationFailureDiagnostic{
				SchemaVersion: rc.ValidationFailureDiagnosticSchemaVersion, Class: rc.ValidationDiagnosticOutputInconclusive,
				Unavailability: rc.ValidationDiagnosticExecutionUnavailable,
				OwnerCode:      "validation_failure_execution_unavailable", RecommendedEvidenceTargetType: rc.ValidationEvidenceTargetValidationOutput,
				Stage: "reviewed-cwi-behavior", Operation: rc.RuntimeBlockKindManagedValidationSession, CommandKind: "go", ExitCode: 1,
				FailureLocations: []rc.RuntimeValidationFailureLocation{{TargetRef: "input.go", Line: 122, Message: "sandbox unavailable"}},
			},
			withFailedChecks: true,
			submitConsistent: true,
			wantTerminalCode: runtimeValidationFailureDiagnosticUnavailable,
		},
		{
			name: "deadline_exceeded_with_locations_conflict_unlocks_input_revision",
			diag: rc.ValidationFailureDiagnostic{
				SchemaVersion: rc.ValidationFailureDiagnosticSchemaVersion, Class: rc.ValidationDiagnosticOutputInconclusive,
				Unavailability: rc.ValidationDiagnosticDeadlineExceeded,
				OwnerCode:      "validation_failure_deadline_exceeded", RecommendedEvidenceTargetType: rc.ValidationEvidenceTargetValidationOutput,
				Stage: "reviewed-cwi-behavior", Operation: rc.RuntimeBlockKindManagedValidationSession, CommandKind: "go", ExitCode: 1,
				FailureLocations: []rc.RuntimeValidationFailureLocation{{TargetRef: "input.go", Line: 122, Message: "input defect"}},
			},
			withFailedChecks:  true,
			submitConflict:    true,
			wantInputRevision: true,
		},
		{
			name: "deadline_exceeded_timed_out_stays_fail_closed",
			diag: rc.ValidationFailureDiagnostic{
				SchemaVersion: rc.ValidationFailureDiagnosticSchemaVersion, Class: rc.ValidationDiagnosticOutputInconclusive,
				Unavailability: rc.ValidationDiagnosticDeadlineExceeded,
				OwnerCode:      "validation_failure_deadline_exceeded", RecommendedEvidenceTargetType: rc.ValidationEvidenceTargetValidationOutput,
				Stage: "reviewed-cwi-behavior", Operation: rc.RuntimeBlockKindManagedValidationSession, CommandKind: "go", ExitCode: 1,
				TimedOut:         true,
				FailureLocations: []rc.RuntimeValidationFailureLocation{{TargetRef: "input.go", Line: 122, Message: "timed out"}},
			},
			withFailedChecks: true,
			submitConsistent: true,
			wantTerminalCode: runtimeValidationFailureDiagnosticUnavailable,
		},
		{
			name: "deadline_exceeded_policy_violation_stays_fail_closed",
			diag: rc.ValidationFailureDiagnostic{
				SchemaVersion: rc.ValidationFailureDiagnosticSchemaVersion, Class: rc.ValidationDiagnosticOutputInconclusive,
				Unavailability: rc.ValidationDiagnosticDeadlineExceeded,
				OwnerCode:      "validation_failure_deadline_exceeded", RecommendedEvidenceTargetType: rc.ValidationEvidenceTargetValidationOutput,
				Stage: "reviewed-cwi-behavior", Operation: rc.RuntimeBlockKindManagedValidationSession, CommandKind: "go", ExitCode: 1,
				CommandPolicyViolation: true,
				FailureLocations:       []rc.RuntimeValidationFailureLocation{{TargetRef: "input.go", Line: 122, Message: "policy violation"}},
			},
			withFailedChecks: true,
			submitConsistent: true,
			wantTerminalCode: runtimeValidationFailureDiagnosticUnavailable,
		},
		{
			name: "checksum_create_candidate_prospective",
			diag: rc.ValidationFailureDiagnostic{
				SchemaVersion: rc.ValidationFailureDiagnosticSchemaVersion, Class: rc.ValidationDiagnosticDependencyMismatch,
				OwnerCode: shellcommon.ValidationDiagnosticCodeModuleChecksumCreate, RecommendedEvidenceTargetType: rc.ValidationEvidenceTargetDependencyContract,
				Stage: "project-build", Operation: rc.RuntimeBlockKindManagedValidationSession, CommandKind: "go", ExitCode: 1,
			},
			wantPendingWork: true,
		},
		{
			name: "checksum_update_observed",
			diag: rc.ValidationFailureDiagnostic{
				SchemaVersion: rc.ValidationFailureDiagnosticSchemaVersion, Class: rc.ValidationDiagnosticDependencyMismatch,
				OwnerCode: shellcommon.ValidationDiagnosticCodeModuleChecksumUpdate, RecommendedEvidenceTargetType: rc.ValidationEvidenceTargetDependencyContract,
				Stage: "project-build", Operation: rc.RuntimeBlockKindManagedValidationSession, CommandKind: "go", ExitCode: 1,
				TargetRefs: []string{"go.sum"},
			},
			withObs:          true,
			wantAwaitConfirm: true,
		},
		{
			name: "input_changed_remains_terminal",
			diag: rc.ValidationFailureDiagnostic{
				SchemaVersion: rc.ValidationFailureDiagnosticSchemaVersion, Class: rc.ValidationDiagnosticOutputInconclusive,
				Unavailability: rc.ValidationDiagnosticInputChanged,
				OwnerCode:      "validation_failure_input_changed", RecommendedEvidenceTargetType: rc.ValidationEvidenceTargetValidationOutput,
				Stage: "project-test", Operation: rc.RuntimeBlockKindManagedValidationSession, CommandKind: "go", ExitCode: 1,
			},
			wantTerminalCode: runtimeValidationFailureDiagnosticUnavailable,
		},
		{
			name: "assertions_unavailable_remains_terminal",
			diag: rc.ValidationFailureDiagnostic{
				SchemaVersion: rc.ValidationFailureDiagnosticSchemaVersion, Class: rc.ValidationDiagnosticOutputInconclusive,
				Unavailability: rc.ValidationDiagnosticAssertionsUnavailable,
				OwnerCode:      "validation_failure_assertions_unavailable", RecommendedEvidenceTargetType: rc.ValidationEvidenceTargetValidationOutput,
				Stage: "project-test", Operation: rc.RuntimeBlockKindManagedValidationSession, CommandKind: "go", ExitCode: 1,
			},
			wantTerminalCode: runtimeValidationFailureDiagnosticUnavailable,
		},
		{
			name: "command_invalid_unrecoverable_route_unavailable",
			diag: rc.ValidationFailureDiagnostic{
				SchemaVersion: rc.ValidationFailureDiagnosticSchemaVersion, Class: rc.ValidationDiagnosticCommandInvalid,
				OwnerCode: "validation_command_policy_violation", RecommendedEvidenceTargetType: rc.ValidationEvidenceTargetCommandContract,
				Stage: "project-test", Operation: rc.RuntimeBlockKindManagedValidationSession, CommandKind: "go", ExitCode: 1,
			},
			wantTerminalCode: "validation_failure_repair_route_unavailable",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			repo, coordinator, evidence := validationMatrixFixture(
				t, convergence, implPolicy, &tc.diag,
				tc.withObs, tc.withFailedChecks, tc.withIncompleteChecks, tc.withAddition, tc.withInputRepair, tc.oversizeFeedback,
			)
			if tc.incompleteDetails {
				evidence.Receipt.Evidence.Validation.FailureDetailsTruncated = true
				for i := range repo.aggregate.OperationReceipts {
					if repo.aggregate.OperationReceipts[i].ExecutionKey == evidence.Receipt.ExecutionKey {
						repo.aggregate.OperationReceipts[i] = evidence.Receipt.Clone()
					}
				}
				for i := range repo.aggregate.ActiveDispatch.OperationExecutions {
					repo.aggregate.ActiveDispatch.OperationExecutions[i].OwnerReceiptHash = rc.StableRuntimeOperationReceiptHash(*evidence.Receipt)
				}
			}
			committed, err := coordinator.commitEvidence(context.Background(), evidence)
			if err != nil {
				t.Fatalf("commitEvidence failed: %v", err)
			}
			a := committed.Aggregate
			if tc.submitConsistent {
				if a.SemanticPlanning.FailureInputReview == nil {
					t.Fatalf("expected FailureInputReview before consistent submission, state=%s terminal=%+v failure=%+v", a.Decision.State, a.Decision.Terminal, a.Facts.Failure)
				}
				_, a = runtimeSubmitFailureInputReportForTest(t, repo, rc.RuntimeValidationInputConsistent)
			}
			if tc.submitConflict {
				if a.SemanticPlanning.FailureInputReview == nil {
					t.Fatalf("expected FailureInputReview before conflict submission, state=%s terminal=%+v failure=%+v", a.Decision.State, a.Decision.Terminal, a.Facts.Failure)
				}
				_, a = runtimeSubmitFailureInputReportForTest(t, repo, rc.RuntimeValidationInputConflict)
			}
			if a.Decision.Terminal != nil && a.Decision.Terminal.Code == "repair_surface_unavailable" {
				t.Fatalf("matrix case unexpectedly hit repair_surface_unavailable: %+v", a.Decision.Terminal)
			}
			switch {
			case tc.wantTerminalCode != "":
				if a.Decision.Terminal == nil || a.Decision.Terminal.Code != tc.wantTerminalCode {
					t.Fatalf("expected terminal code %q, got terminal=%+v state=%s", tc.wantTerminalCode, a.Decision.Terminal, a.Decision.State)
				}
			case tc.wantReopenRoute != "":
				if a.Decision.Terminal != nil || len(a.ImplementationWork.Reopens) != 1 || a.ImplementationWork.Reopens[0].RouteID != tc.wantReopenRoute {
					t.Fatalf("expected reopen route %q, got reopens=%+v terminal=%+v failure=%+v", tc.wantReopenRoute, a.ImplementationWork.Reopens, a.Decision.Terminal, a.Facts.Failure)
				}
			case tc.wantInputRevision:
				pendingRev, revErr := rc.PendingRuntimeValidationInputRevision(a.SemanticPlanning, a.ImplementationWork, a.Facts.Focus.CoverageWorkItemIDs[0])
				if revErr != nil || pendingRev == nil || !slices.Contains(pendingRev.InputTargetRefs, "input.go") || len(a.ImplementationWork.Reopens) != 0 || a.Decision.Terminal != nil {
					t.Fatalf("expected InputRevision unlocking input.go without reopen/terminal, got rev=%+v err=%v reopens=%+v terminal=%+v", pendingRev, revErr, a.ImplementationWork.Reopens, a.Decision.Terminal)
				}
			case tc.wantAwaitConfirm:
				if a.Decision.Terminal != nil || a.Facts.Failure == nil || a.Facts.Failure.ValidationFailureObservation == nil {
					t.Fatalf("expected awaiting repair surface confirmation, got state=%s terminal=%+v failure=%+v", a.Decision.State, a.Decision.Terminal, a.Facts.Failure)
				}
			case tc.wantPendingWork:
				if a.Decision.Terminal != nil || !runtimeValidationFailureRepairAwaitsSemanticBinding(a.Facts) {
					t.Fatalf("expected prospective repair generation, got state=%s terminal=%+v directive=%+v", a.Decision.State, a.Decision.Terminal, a.Facts.RepairDirective)
				}
			}
		})
	}
}

func TestValidationRepairBudgetAllowsDistinctForwardProgressButStopsRepeatedNoProgress(t *testing.T) {
	convergence, _ := loadDefaultSoftwareDevDoDRepairConvergenceForTest(t)
	if convergence.MaxAttempts != 10 {
		t.Fatalf("expected default MaxAttempts=10, got %d", convergence.MaxAttempts)
	}
	facts := rc.RuntimeFacts{
		Repair: rc.RuntimeRepairLedger{
			FocusID:         "focus-1",
			RepairAttempts:  5,
			NoProgressCount: 0,
		},
	}
	if validationFailureRepairBudgetExhausted(facts, convergence) {
		t.Fatal("distinct forward progress (5 attempts, 0 no-progress) prematurely exhausted")
	}

	facts.Repair.NoProgressCount = runtimeValidationRepairNoProgressLimit
	if !validationFailureRepairBudgetExhausted(facts, convergence) {
		t.Fatal("repeated no-progress loop did not exhaust repair budget")
	}

	legacy := convergence
	legacy.MaxAttempts = 2
	legacyFacts := rc.RuntimeFacts{
		Repair: rc.RuntimeRepairLedger{
			FocusID:         "focus-1",
			RepairAttempts:  2,
			NoProgressCount: 2,
		},
	}
	if validationFailureRepairBudgetExhausted(legacyFacts, legacy) {
		t.Fatal("legacy 2-attempt policy broke at attempt 2")
	}
	legacyFacts.Repair.RepairAttempts = 3
	if !validationFailureRepairBudgetExhausted(legacyFacts, legacy) {
		t.Fatal("exceeding MaxAttempts failed to exhaust")
	}
}

func TestValidationNoProgressLimitStopsRepeatedSameCauseAcrossReopenAndBuildInput(t *testing.T) {
	convergence, implPolicy := loadDefaultSoftwareDevDoDRepairConvergenceForTest(t)
	buildDiag := rc.ValidationFailureDiagnostic{
		SchemaVersion:                 rc.ValidationFailureDiagnosticSchemaVersion,
		Class:                         rc.ValidationDiagnosticBuildFailed,
		OwnerCode:                     shellcommon.ValidationDiagnosticCodeInputCompileFailed,
		RecommendedEvidenceTargetType: rc.ValidationEvidenceTargetValidationInput,
		Stage:                         "project-test",
		Operation:                     rc.RuntimeBlockKindManagedValidationSession,
		CommandKind:                   "go",
		ExitCode:                      1,
		FailureLocations: []rc.RuntimeValidationFailureLocation{{
			TargetRef: "input.go",
			Line:      2,
			Column:    1,
			Message:   "undefined: Delivered",
		}},
	}
	repo, _, firstEvidence := validationMatrixFixture(t, convergence, implPolicy, &buildDiag, false, false, false, false, false, false)

	// Record 3 historical occurrences across bindings (preserving original receipts & dispatches)
	// as occurs when ReopenImplementationWork seals fresh bindings cleanly.
	bindingID := repo.aggregate.Facts.Focus.CoverageEvidenceBindings[0].ID
	baseDispatch := repo.aggregate.ActiveDispatch.Clone()
	baseReceipt := firstEvidence.Receipt.Clone()
	if baseReceipt.Feedback == nil {
		baseReceipt.Feedback = &rc.RuntimeFeedback{
			Domain:         rc.RuntimeFeedbackDomainOperation,
			StableCategory: rc.RuntimeFeedbackCategorySemanticRejection,
			WorkspaceID:    repo.aggregate.Facts.WorkspaceID,
			RunID:          repo.aggregate.Facts.RunID,
			DispatchID:     baseDispatch.ID,
		}
	}
	if baseReceipt.Feedback.OriginalDiagnostic == nil {
		baseReceipt.Feedback.OriginalDiagnostic = &rc.RuntimeOriginalDiagnostic{
			SchemaVersion: rc.RuntimeOriginalDiagnosticSchemaCurrent,
			OwnerModuleID: rc.RuntimeModuleShell,
			OperationID:   firstEvidence.OperationID,
			OriginalClass: string(firstEvidence.Failure.Class),
			OriginalCode:  firstEvidence.Failure.Code,
			Signature:     firstEvidence.Failure.Signature,
		}
	}
	diagCopy := buildDiag.Clone()
	baseReceipt.Feedback.OriginalDiagnostic.ValidationDiagnostic = &diagCopy
	repo.aggregate.Facts.Evidence.Rejected = nil
	repo.aggregate.OperationReceipts = nil
	repo.aggregate.CompletedDispatches = nil
	for i := 1; i <= runtimeValidationRepairNoProgressLimit; i++ {
		dispatchID := fmt.Sprintf("hist-dispatch-%d", i)
		evID := common.EvidenceRecordID(fmt.Sprintf("hist-ev-%d", i))
		rev := fmt.Sprintf("runtime-evidence-%020d", i)
		d := baseDispatch.Clone()
		d.ID = dispatchID
		r := baseReceipt.Clone()
		r.ExecutionKey = rc.StableRuntimeOperationExecutionKey(repo.aggregate.Facts.WorkspaceID, repo.aggregate.Facts.RunID, dispatchID, firstEvidence.OperationID)
		if r.Feedback != nil {
			r.Feedback.DispatchID = dispatchID
		}
		d.OperationExecutions[0].ExecutionKey = r.ExecutionKey
		d.OperationExecutions[0].OwnerReceiptHash = rc.StableRuntimeOperationReceiptHash(r)
		valObs := firstEvidence.Receipt.Evidence.Validation.Clone()
		repo.aggregate.CompletedDispatches = append(repo.aggregate.CompletedDispatches, d)
		repo.aggregate.OperationReceipts = append(repo.aggregate.OperationReceipts, r)
		repo.aggregate.Facts.Evidence.Rejected = append(repo.aggregate.Facts.Evidence.Rejected, rc.EvidenceFact{
			ID:               evID,
			Kind:             rc.EvidenceKindValidation,
			FocusID:          fmt.Sprintf("semantic-focus-reopen-%d", i),
			DispatchID:       dispatchID,
			OperationID:      firstEvidence.OperationID,
			Revision:         rev,
			BindingRefs:      []string{bindingID},
			FailureClass:     firstEvidence.Failure.Class,
			FailureCode:      firstEvidence.Failure.Code,
			FailureSignature: firstEvidence.Failure.Signature,
			Validation:       &valObs,
		})
	}

	// Simulate post-reopen Focus reset having zeroed Repair.NoProgressCount and RepairAttempts.
	repo.aggregate.Facts.Repair = rc.RuntimeRepairLedger{
		FocusID:         "semantic-focus-reopen-next",
		SliceID:         repo.aggregate.Facts.Focus.SliceID,
		RepairAttempts:  0,
		NoProgressCount: 0,
	}
	repo.aggregate.Facts.Focus.ID = "semantic-focus-reopen-next"
	repo.aggregate.ActiveDispatch.Transaction.FocusID = "semantic-focus-reopen-next"

	if validationFailureRepairBudgetExhausted(repo.aggregate.Facts, convergence) {
		t.Fatal("per-focus budget alone should still appear reset after reopen")
	}

	// 4th occurrence with the same validation_input_compile_failed cause must be rejected as no-progress.
	fourthValObs := firstEvidence.Receipt.Evidence.Validation.Clone()
	fourthFact := rc.EvidenceFact{
		ID:               "ev-4",
		Kind:             rc.EvidenceKindValidation,
		FocusID:          repo.aggregate.Facts.Focus.ID,
		DispatchID:       repo.aggregate.ActiveDispatch.ID,
		OperationID:      firstEvidence.OperationID,
		Revision:         fmt.Sprintf("runtime-evidence-%020d", runtimeValidationRepairNoProgressLimit+1),
		BindingRefs:      []string{bindingID},
		FailureClass:     firstEvidence.Failure.Class,
		FailureCode:      firstEvidence.Failure.Code,
		FailureSignature: firstEvidence.Failure.Signature,
		Validation:       &fourthValObs,
	}
	if !validationFailureRepairBudgetExhaustedForEvidence(repo.aggregate, fourthFact, &buildDiag, convergence) {
		t.Fatal("expected repeated validation_input_compile_failed across reopens to exhaust after 3 repeats")
	}

	// Applying fourth rejection through rejectedExecutionRepairLedger increments NoProgressCount even on reopened focus.
	gap := rejectedExecutionAssessmentGap(repo.aggregate.Facts, fourthFact, *firstEvidence.Failure)
	ledger, err := rejectedExecutionRepairLedger(repo.aggregate.Facts, firstEvidence, repo.aggregate.ActiveDispatch.Candidate.Validation.Operations[0].Operation, fourthFact, *firstEvidence.Failure, gap, firstEvidence.Failure.Signature, repo.aggregate)
	if err != nil {
		t.Fatal(err)
	}
	if ledger.NoProgressCount != 1 {
		t.Fatalf("expected cross-reopen same-cause rejection to increment NoProgressCount to 1, got %d", ledger.NoProgressCount)
	}

	// Distinct failure location/message keeps advancing instead of exhausting.
	distinctDiag := buildDiag.Clone()
	distinctDiag.FailureLocations = []rc.RuntimeValidationFailureLocation{{
		TargetRef: "input.go",
		Line:      9,
		Column:    2,
		Message:   "syntax error: unexpected EOF",
	}}
	if validationFailureRepairBudgetExhaustedForEvidence(repo.aggregate, fourthFact, &distinctDiag, convergence) {
		t.Fatal("distinct build failure cause falsely exhausted")
	}
}

func TestValidationNoProgressLimitStopsRepeatedUnobservedSupplementAcrossRevisions(t *testing.T) {
	convergence, implPolicy := loadDefaultSoftwareDevDoDRepairConvergenceForTest(t)
	for _, ownerCode := range []string{
		"validation_workspace_behavior_supplement_unobserved",
		"validation_workspace_behavior_unverifiable",
	} {
		t.Run(ownerCode, func(t *testing.T) {
			suppDiag := rc.ValidationFailureDiagnostic{
				SchemaVersion:                 rc.ValidationFailureDiagnosticSchemaVersion,
				Class:                         rc.ValidationDiagnosticOutputInconclusive,
				Unavailability:                rc.ValidationDiagnosticBehaviorUnobserved,
				OwnerCode:                     ownerCode,
				RecommendedEvidenceTargetType: rc.ValidationEvidenceTargetValidationOutput,
				Stage:                         "reviewed-cwi-behavior",
				Operation:                     rc.RuntimeBlockKindManagedValidationSession,
				CommandKind:                   "go",
				ExitCode:                      1,
			}
			repo, _, firstEvidence := validationMatrixFixture(t, convergence, implPolicy, &suppDiag, false, false, true, false, false, false)

			bindingID := repo.aggregate.Facts.Focus.CoverageEvidenceBindings[0].ID
			baseDispatch := repo.aggregate.ActiveDispatch.Clone()
			baseReceipt := firstEvidence.Receipt.Clone()
			if baseReceipt.Feedback == nil {
				baseReceipt.Feedback = &rc.RuntimeFeedback{
					Domain:         rc.RuntimeFeedbackDomainOperation,
					StableCategory: rc.RuntimeFeedbackCategorySemanticRejection,
					WorkspaceID:    repo.aggregate.Facts.WorkspaceID,
					RunID:          repo.aggregate.Facts.RunID,
					DispatchID:     baseDispatch.ID,
				}
			}
			if baseReceipt.Feedback.OriginalDiagnostic == nil {
				baseReceipt.Feedback.OriginalDiagnostic = &rc.RuntimeOriginalDiagnostic{
					SchemaVersion: rc.RuntimeOriginalDiagnosticSchemaCurrent,
					OwnerModuleID: rc.RuntimeModuleShell,
					OperationID:   firstEvidence.OperationID,
					OriginalClass: string(firstEvidence.Failure.Class),
					OriginalCode:  firstEvidence.Failure.Code,
					Signature:     firstEvidence.Failure.Signature,
				}
			}
			diagCopy := suppDiag.Clone()
			baseReceipt.Feedback.OriginalDiagnostic.ValidationDiagnostic = &diagCopy
			repo.aggregate.Facts.Evidence.Rejected = nil
			repo.aggregate.OperationReceipts = nil
			repo.aggregate.CompletedDispatches = nil
			for i := 1; i <= runtimeValidationRepairNoProgressLimit; i++ {
				dispatchID := fmt.Sprintf("hist-supp-dispatch-%d", i)
				evID := common.EvidenceRecordID(fmt.Sprintf("hist-supp-ev-%d", i))
				rev := fmt.Sprintf("runtime-evidence-%020d", i)
				d := baseDispatch.Clone()
				d.ID = dispatchID
				r := baseReceipt.Clone()
				r.ExecutionKey = rc.StableRuntimeOperationExecutionKey(repo.aggregate.Facts.WorkspaceID, repo.aggregate.Facts.RunID, dispatchID, firstEvidence.OperationID)
				if r.Feedback != nil {
					r.Feedback.DispatchID = dispatchID
				}
				d.OperationExecutions[0].ExecutionKey = r.ExecutionKey
				d.OperationExecutions[0].OwnerReceiptHash = rc.StableRuntimeOperationReceiptHash(r)
				valObs := firstEvidence.Receipt.Evidence.Validation.Clone()
				repo.aggregate.CompletedDispatches = append(repo.aggregate.CompletedDispatches, d)
				repo.aggregate.OperationReceipts = append(repo.aggregate.OperationReceipts, r)
				repo.aggregate.Facts.Evidence.Rejected = append(repo.aggregate.Facts.Evidence.Rejected, rc.EvidenceFact{
					ID:               evID,
					Kind:             rc.EvidenceKindValidation,
					FocusID:          fmt.Sprintf("semantic-focus-revision-%d", i),
					DispatchID:       dispatchID,
					OperationID:      firstEvidence.OperationID,
					Revision:         rev,
					BindingRefs:      []string{bindingID},
					FailureClass:     firstEvidence.Failure.Class,
					FailureCode:      firstEvidence.Failure.Code,
					FailureSignature: firstEvidence.Failure.Signature,
					Validation:       &valObs,
				})
			}

			repo.aggregate.Facts.Repair = rc.RuntimeRepairLedger{
				FocusID:         "semantic-focus-revision-next",
				SliceID:         repo.aggregate.Facts.Focus.SliceID,
				RepairAttempts:  0,
				NoProgressCount: 0,
			}
			repo.aggregate.Facts.Focus.ID = "semantic-focus-revision-next"
			repo.aggregate.ActiveDispatch.Transaction.FocusID = "semantic-focus-revision-next"

			fourthObs := firstEvidence.Receipt.Evidence.Validation.Clone()
			fourthFact := rc.EvidenceFact{
				ID:               "ev-supp-4",
				Kind:             rc.EvidenceKindValidation,
				FocusID:          repo.aggregate.Facts.Focus.ID,
				DispatchID:       repo.aggregate.ActiveDispatch.ID,
				OperationID:      firstEvidence.OperationID,
				Revision:         fmt.Sprintf("runtime-evidence-%020d", runtimeValidationRepairNoProgressLimit+1),
				BindingRefs:      []string{bindingID},
				FailureClass:     firstEvidence.Failure.Class,
				FailureCode:      firstEvidence.Failure.Code,
				FailureSignature: firstEvidence.Failure.Signature,
				Validation:       &fourthObs,
			}
			if !validationFailureRepairBudgetExhaustedForEvidence(repo.aggregate, fourthFact, &suppDiag, convergence) {
				t.Fatalf("expected repeated %s across revisions to exhaust after 3 identical repeats", ownerCode)
			}

			distinctObs := fourthObs.Clone()
			distinctObs.IncompleteChecks = []string{"other-incomplete-check"}
			distinctFact := fourthFact
			distinctFact.Validation = &distinctObs
			if validationFailureRepairBudgetExhaustedForEvidence(repo.aggregate, distinctFact, &suppDiag, convergence) {
				t.Fatalf("distinct IncompleteChecks set falsely exhausted for %s", ownerCode)
			}
		})
	}
}
