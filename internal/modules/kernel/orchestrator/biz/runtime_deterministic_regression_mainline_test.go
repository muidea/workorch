package orchestrator

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	cd "github.com/muidea/magicCommon/def"
	magicevent "github.com/muidea/magicCommon/event"
	filemodule "github.com/muidea/workorch/internal/modules/blocks/file"
	filebiz "github.com/muidea/workorch/internal/modules/blocks/file/biz"
	llmevents "github.com/muidea/workorch/internal/modules/blocks/llm/pkg/events"
	resultmodule "github.com/muidea/workorch/internal/modules/blocks/result"
	resultbiz "github.com/muidea/workorch/internal/modules/blocks/result/biz"
	runmodule "github.com/muidea/workorch/internal/modules/blocks/run"
	runmodel "github.com/muidea/workorch/internal/modules/blocks/run/pkg/models"
	orchestratorevents "github.com/muidea/workorch/internal/modules/kernel/orchestrator/pkg/events"
	workspacemodule "github.com/muidea/workorch/internal/modules/kernel/workspace"
	"github.com/muidea/workorch/internal/pkg/common"
	filerepository "github.com/muidea/workorch/internal/pkg/repository/file"
	"github.com/muidea/workorch/internal/pkg/repository/memory"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

type recordedDeterministicRegressionLLMCall struct {
	DocumentKind runtimecontract.RuntimeProviderDocumentKind
	PlanStep     runtimecontract.RuntimeSemanticPlanStep
	Decision     runtimecontract.ConvergenceState
	FocusCWIs    []common.CoverageWorkItemID
	Reopened     bool
}

func runDriveRuntimeDeterministicRegressionScenario(t *testing.T, breakBehavior bool) {
	t.Helper()
	ctx := context.Background()
	hub := magicevent.NewHub(32)
	t.Cleanup(func() { hub.Terminate(ctx) })

	root := t.TempDir()
	deliverable, internalDir := filepath.Join(root, "workspace"), filepath.Join(root, "internal")
	for _, dir := range []string{deliverable, internalDir} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(deliverable, "go.mod"), []byte("module example.com/workorch-det-regression\n\ngo 1.26\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(deliverable, "app"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(deliverable, "app", "app.go"), []byte("package app\n\nfunc Value() int { return 42 }\nfunc Helper() int { return 1 }\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	workspaceID := common.WorkspaceID("ws-det-reg")
	runID := common.RunID("run-det-reg")
	defRevision := "def-det-reg-v1"

	bootstrap := runtimeGroundedTargetSequenceBootstrap()
	bootstrap.Definition.Revision = defRevision
	bootstrap.Definition.CapabilityContract = []string{
		runtimecontract.StepKindFileRead,
		runtimecontract.StepKindFileEdit,
		runtimecontract.RuntimeBlockKindManagedValidationSession,
	}
	bootstrap.ConvergencePolicy.MaxValidationOnlyRetriesPerFocus = 0
	bootstrap.Slices = []runtimecontract.RuntimeAcceptanceSlice{
		{
			ID:                    "slice-1",
			CoverageWorkItemIDs:   []common.CoverageWorkItemID{"cwi-1"},
			RequiredEvidenceKinds: []string{runtimecontract.EvidenceKindValidation},
		},
		{
			ID:                    "slice-2",
			CoverageWorkItemIDs:   []common.CoverageWorkItemID{"cwi-2"},
			RequiredEvidenceKinds: []string{runtimecontract.EvidenceKindStateChange},
		},
	}
	bootstrap.CoverageItems = []runtimecontract.RuntimeCoverageItem{
		{
			ID:          "cwi-1",
			SliceID:     "slice-1",
			SourceScope: "dodItem",
			SourceID:    "dod-1",
			TargetText:  "verify Value() returns 42",
			Order:       1,
		},
		{
			ID:          "cwi-2",
			SliceID:     "slice-2",
			SourceScope: "dodItem",
			SourceID:    "dod-2",
			TargetText:  "update main.go implementation",
			Order:       2,
		},
	}
	failureConvergence := runtimecontract.RuntimeValidationFailureRepairConvergence{
		ID:                     "regression-failure-repair",
		RequireFreshValidation: true,
		MaxAttempts:            1,
		Routes: []runtimecontract.RuntimeValidationFailureRepairRoute{{
			ID:                                        "unmatched-artifact-only-route",
			TriggerOwnerModuleID:                      runtimecontract.RuntimeModuleShell,
			TriggerOperationKind:                      runtimecontract.RuntimeBlockKindManagedValidationSession,
			TriggerDiagnosticClass:                    runtimecontract.ValidationDiagnosticOutputInconclusive,
			TriggerEvidenceTargetType:                 runtimecontract.ValidationEvidenceTargetValidationOutput,
			TriggerOwnerDiagnosticCode:                "validation_workspace_behavior_unobserved",
			RepairEvidenceKind:                        runtimecontract.EvidenceKindStateChange,
			RepairOwnerModuleID:                       runtimecontract.RuntimeModuleFile,
			RepairOperationKinds:                      []string{runtimecontract.StepKindFileWrite},
			RepairTargetPolicy:                        runtimecontract.RuntimeOperationTargetPolicyProspectiveOwnerTarget,
			RepairTargetRole:                          "validation_input_supplement",
			RepairDeclarationTargetSelectorRef:        "file/workspace_deliverable",
			RepairDeclarationTargetSelectorOwnerRef:   "det-reg-profile",
			RepairDeclarationTargetSelectorSubjectRef: "behavior-input",
			RepairOperationTargetSelectorRef:          "workspace-relative-new-file-target",
			RequireInputAddition:                      true,
		}},
	}.Normalized()
	bootstrap.DefinitionFocuses = []runtimecontract.RuntimeDefinitionFocus{
		{
			ID:                                 "focus-1",
			SliceID:                            "slice-1",
			AssessmentScope:                    "dodItem",
			AssessmentID:                       "dod-1",
			AssessmentText:                     "verify Value() returns 42",
			CoverageWorkItemIDs:                []common.CoverageWorkItemID{"cwi-1"},
			RequiredEvidenceKinds:              []string{runtimecontract.EvidenceKindValidation},
			AcceptedStepKinds:                  []string{runtimecontract.RuntimeBlockKindManagedValidationSession},
			ValidationRecipeID:                 "grounded-target-validation",
			TargetRole:                         "deliverable",
			RequireTargetGrounding:             true,
			RequireExecutableBehaviorEvidence:  true,
			RequireAssessment:                  true,
			ValidationFailureRepairConvergence: &failureConvergence,
			EvidenceDeclarationRef:             runtimecontract.CanonicalRuntimeDefinitionEvidenceDeclarationRef("dodItem", "dod-1"),
		},
		{
			ID:                     "focus-2",
			SliceID:                "slice-2",
			AssessmentScope:        "dodItem",
			AssessmentID:           "dod-2",
			AssessmentText:         "update app/app.go implementation",
			CoverageWorkItemIDs:    []common.CoverageWorkItemID{"cwi-2"},
			RequiredEvidenceKinds:  []string{runtimecontract.EvidenceKindStateChange},
			AcceptedStepKinds:      []string{runtimecontract.StepKindFileEdit},
			TargetRole:             "deliverable",
			RequireTargetGrounding: true,
			RequireAssessment:      true,
			EvidenceDeclarationRef: runtimecontract.CanonicalRuntimeDefinitionEvidenceDeclarationRef("dodItem", "dod-2"),
		},
	}
	bootstrap.Requirements = []runtimecontract.RuntimeRequirement{
		{Kind: runtimecontract.PrerequisiteKindProviderCeiling, OwnerModuleID: runtimecontract.RuntimeModuleLLM, MinimumBytes: 64 * 1024, Reason: "semantic planning provider ceiling"},
		{Kind: runtimecontract.PrerequisiteKindCapability, OwnerModuleID: runtimecontract.RuntimeModuleFile, CapabilityClass: runtimecontract.RuntimeCapabilityClassStateChange, RequiredCapabilities: []string{runtimecontract.StepKindFileEdit}},
		{Kind: runtimecontract.PrerequisiteKindCapability, OwnerModuleID: runtimecontract.RuntimeModuleShell, CapabilityClass: runtimecontract.RuntimeCapabilityClassValidation, RequiredCapabilities: []string{runtimecontract.RuntimeBlockKindManagedValidationSession}},
		{Kind: runtimecontract.PrerequisiteKindOperationAdmissibility, OwnerModuleID: runtimecontract.RuntimeModuleFile, RequiredCapabilities: []string{runtimecontract.StepKindFileRead, runtimecontract.StepKindFileEdit}, Reason: "File inventory"},
		{Kind: runtimecontract.PrerequisiteKindOperationAdmissibility, OwnerModuleID: runtimecontract.RuntimeModuleShell, RequiredCapabilities: []string{runtimecontract.RuntimeBlockKindManagedValidationSession}, Reason: "Shell inventory"},
	}
	runtimeTestDeclareExactManagedValidationOwnerFact(&bootstrap, "cwi-1", "grounded-target-validation", false)
	bootstrap = runtimeTestBootstrapWithBindings(bootstrap)

	preparations := runtimeTestPrepareNativeValidationThroughOwners(t, bootstrap, deliverable)
	requirements, err := runtimecontract.CompileRuntimeValidationProofRequirements(bootstrap.Definition.Revision, bootstrap.CoverageItems, bootstrap.DefinitionFocuses)
	if err != nil || len(requirements) != 1 {
		t.Fatalf("compile validation requirements: count=%d err=%v", len(requirements), err)
	}
	preparation := preparations[requirements[0].Hash]
	inputTarget := preparation.TargetRef

	var testSource strings.Builder
	testSource.WriteString("package workorch_validation\n\nimport (\n\t\"testing\"\n\n\t\"example.com/workorch-det-regression/app\"\n)\n")
	for _, attestation := range preparation.CheckAttestations {
		fmt.Fprintf(&testSource, "\nfunc %s(t *testing.T) {\n\tif app.Value() != 42 {\n\t\tt.Fatalf(\"expected app.Value() == 42, got %%d\", app.Value())\n\t}\n}\n", attestation.NativeCheckRef)
	}
	if err := os.WriteFile(filepath.Join(deliverable, inputTarget), []byte(testSource.String()), 0o600); err != nil {
		t.Fatal(err)
	}

	runs := filerepository.NewRunRepository(filepath.Join(root, "runs.json"))
	workspaces := filerepository.NewWorkspaceRepository(filepath.Join(root, "workspaces.json"))
	if err := runs.Create(ctx, &runmodel.Run{
		ID:                  runID,
		WorkspaceID:         workspaceID,
		GoalID:              bootstrap.Definition.GoalID,
		DoDID:               bootstrap.Definition.DoDID,
		DefinitionRevision:  defRevision,
		RuntimeBootstrap:    &bootstrap,
		ReconciliationScope: runtimecontract.RuntimeCWIReconciliationScopeCurrentRun,
		State:               common.RunStateActive,
	}); err != nil {
		t.Fatal(err)
	}
	if err := workspaces.Create(ctx, runtimeWorkspaceForPersistedRunTest(t, ctx, runs, workspaceID, runID, deliverable, internalDir)); err != nil {
		t.Fatal(err)
	}

	runOwner := runmodule.New()
	if err := runOwner.Configure(runOwnerTestDependencies(runs, hub)); err != nil {
		t.Fatal(err)
	}
	if err := runOwner.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = runOwner.Stop(ctx) })

	workspaceOwner := workspacemodule.New()
	if err := workspaceOwner.Configure(workspaceOwnerTestDependencies(hub, workspaces, workspaces, memory.NewGoalRepository(), memory.NewDoDRepository(), memory.NewWorkspaceTemplateRepository())); err != nil {
		t.Fatal(err)
	}
	if err := workspaceOwner.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = workspaceOwner.Stop(ctx) })

	startRuntimeReceiptTestOwner(t, hub)
	fileOwner := filemodule.New()
	if err := fileOwner.Configure(filebiz.Dependencies{EventHub: hub}); err != nil {
		t.Fatal(err)
	}
	if err := fileOwner.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = fileOwner.Stop(ctx) })

	shellOwner := startRuntimeManagedValidationTestOwner(t, hub)
	t.Cleanup(func() { _ = shellOwner.Stop(ctx) })
	startRuntimeProviderCeilingTestOwner(t, hub)

	resultOwner := resultmodule.New()
	results := filerepository.NewResultRepository(filepath.Join(root, "results.json"))
	if err := resultOwner.Configure(resultbiz.Dependencies{
		OwnerRepositories: testResultOwnerRepositories(results, memory.NewArtifactRepository()),
		EventHub:          hub,
	}); err != nil {
		t.Fatal(err)
	}
	if err := resultOwner.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = resultOwner.Stop(ctx) })

	var (
		mu                sync.Mutex
		sawCWI2Assessment bool
		calls             []recordedDeterministicRegressionLLMCall
	)
	provider := magicevent.NewSimpleObserver(runtimecontract.RuntimeModuleLLM, hub)
	provider.Subscribe(llmevents.TopicRequestRuntimeCandidate, func(event magicevent.Event, result magicevent.Result) {
		command := event.Data().(llmevents.RequestRuntimeCandidateCommand)

		mu.Lock()
		reopened := sawCWI2Assessment
		if command.Decision.State == runtimecontract.ConvergenceStateNeedAssessment &&
			len(command.Decision.Focus.CoverageWorkItemIDs) == 1 &&
			command.Decision.Focus.CoverageWorkItemIDs[0] == "cwi-2" {
			sawCWI2Assessment = true
		}
		calls = append(calls, recordedDeterministicRegressionLLMCall{
			DocumentKind: command.DocumentKind,
			PlanStep:     command.SemanticContext.PlanStep,
			Decision:     command.Decision.State,
			FocusCWIs:    append([]common.CoverageWorkItemID(nil), command.Decision.Focus.CoverageWorkItemIDs...),
			Reopened:     reopened,
		})
		mu.Unlock()

		if command.DocumentKind == runtimecontract.RuntimeProviderDocumentSemanticPlan {
			document := runtimecontract.RuntimeSemanticPlanDocument{
				SchemaVersion:      runtimecontract.RuntimeSemanticPlanDocumentSchemaCurrent,
				ManifestHash:       command.SemanticManifest.Hash,
				DefinitionSeedHash: command.SemanticManifest.DefinitionSeedHash,
				PlanStep:           command.SemanticContext.PlanStep,
			}
			if document.PlanStep == runtimecontract.RuntimeSemanticPlanStepCoverageOrder {
				document.CoverageOrder = []common.CoverageWorkItemID{"cwi-1", "cwi-2"}
			} else {
				document.BatchID = command.SemanticContext.BatchID
				document.BatchSequence = command.SemanticContext.BatchSequence
				document.BatchCoverageWorkItemIDs = append([]common.CoverageWorkItemID(nil), command.SemanticContext.BatchCoverageWorkItemIDs...)
				for _, coverageID := range document.BatchCoverageWorkItemIDs {
					for _, obligation := range command.SemanticManifest.ProofObligations {
						if obligation.CoverageWorkItemID != coverageID {
							continue
						}
						switch coverageID {
						case "cwi-1":
							document.Proposals = append(document.Proposals, runtimecontract.RuntimeSemanticProofProposal{
								CoverageWorkItemID:    "cwi-1",
								OwnerModuleID:         runtimecontract.RuntimeModuleShell,
								OperationKind:         runtimecontract.RuntimeBlockKindManagedValidationSession,
								ValidationRecipeID:    "grounded-target-validation",
								DeclarationRef:        runtimecontract.RuntimeSemanticCurrentDeclarationRef(obligation),
								RequiredEvidenceKinds: []string{runtimecontract.EvidenceKindValidation},
								RequiredEffectScopes:  []runtimecontract.RuntimeEffectScope{runtimecontract.RuntimeEffectEphemeralSession},
								Target: runtimecontract.RuntimeOperationTargetAuthorization{
									Policy:          runtimecontract.RuntimeOperationTargetPolicyExactTarget,
									ExactTargetRefs: []string{inputTarget},
								},
							})
						case "cwi-2":
							document.Proposals = append(document.Proposals, runtimecontract.RuntimeSemanticProofProposal{
								CoverageWorkItemID:    "cwi-2",
								OwnerModuleID:         runtimecontract.RuntimeModuleFile,
								OperationKind:         runtimecontract.StepKindFileEdit,
								DeclarationRef:        runtimecontract.RuntimeSemanticCurrentDeclarationRef(obligation),
								RequiredEvidenceKinds: []string{runtimecontract.EvidenceKindStateChange},
								RequiredEffectScopes:  []runtimecontract.RuntimeEffectScope{runtimecontract.RuntimeEffectWorkspaceDurable},
								Target: runtimecontract.RuntimeOperationTargetAuthorization{
									Policy:          runtimecontract.RuntimeOperationTargetPolicyExactTarget,
									ExactTargetRefs: []string{"app/app.go"},
								},
							})
						}
					}
				}
			}
			payload, encErr := runtimecontract.EncodeRuntimeSemanticPlanPayloadWithManifest(command.SemanticManifest, document)
			if encErr != nil {
				t.Errorf("EncodeRuntimeSemanticPlanPayloadWithManifest(%s): %v", document.PlanStep, encErr)
				result.Set(nil, cd.NewError(cd.Unexpected, encErr.Error()))
				return
			}
			result.Set(runtimeProviderResultWithAuditForTest(command, llmevents.RequestRuntimeCandidateResult{
				DocumentKind:         command.DocumentKind,
				RequestIdentity:      command.RequestIdentity,
				ExpectedDocumentHash: runtimeExpectedDocumentHash(command.ExpectedDocument),
				DocumentOutcome:      runtimeCompleteDocumentOutcome(command.ExpectedDocument, payload),
			}), nil)
			return
		}

		var candidate runtimecontract.RuntimeCandidate
		switch command.Decision.State {
		case runtimecontract.ConvergenceStateNeedStateChange:
			oldText, newText := "func Helper() int { return 1 }", "func Helper() int { return 2 }"
			if breakBehavior {
				oldText, newText = "func Value() int { return 42 }", "func Value() int { return 99 }"
			}
			candidate.StateChange = &runtimecontract.StateChangeCandidate{
				Operations: []runtimecontract.StateChangingOperation{{
					Operation: runtimecontract.RuntimeOperation{
						ID:                  "edit-main",
						Kind:                runtimecontract.StepKindFileEdit,
						TargetRefs:          []string{"app/app.go"},
						CoverageWorkItemIDs: command.Decision.Focus.CoverageWorkItemIDs,
						Parameters: []runtimecontract.OperationParameter{
							{Name: "oldText", String: &oldText},
							{Name: "newText", String: &newText},
						},
					},
				}},
			}
		case runtimecontract.ConvergenceStateNeedValidation:
			candidate = runtimeManagedShellValidationCandidate("validate-cwi1", "cwi-1", inputTarget, "grounded-target-validation")
		case runtimecontract.ConvergenceStateNeedAssessment:
			candidate = runtimeSatisfiedAssessmentCandidate(command, "initial round assessment satisfied")
		default:
			result.Set(nil, cd.NewError(cd.Unexpected, "unexpected LLM candidate state "+string(command.Decision.State)))
			return
		}
		result.Set(runtimeCandidateResultForTest(t, command, candidate), nil)
	})
	t.Cleanup(func() { provider.Unsubscribe(llmevents.TopicRequestRuntimeCandidate) })

	module := newRuntimeGroundedTargetSequenceModule(t, hub, runtimeStateRepository{hub: hub})
	driveObserver := magicevent.NewSimpleObserver(ModuleID, hub)
	driveObserver.Subscribe(orchestratorevents.TopicOrchestratorDriveRuntime, module.handleRuntimeDrive)
	t.Cleanup(func() { driveObserver.Unsubscribe(orchestratorevents.TopicOrchestratorDriveRuntime) })

	driveRes, driveErr := DriveRuntime(ctx, hub, orchestratorevents.DriveRuntimeCommand{
		WorkspaceID: workspaceID,
		RunID:       runID,
	})
	if driveErr != nil && !breakBehavior {
		if diagState, loadErr := module.loadRuntime(ctx, workspaceID, runID); loadErr == nil {
			t.Fatalf("DriveRuntime: %v (decision=%s receipts=%+v)", driveErr, diagState.Decision.State, diagState.OperationReceipts)
		}
		t.Fatalf("DriveRuntime: %v", driveErr)
	}

	state, err := module.loadRuntime(ctx, workspaceID, runID)
	if err != nil {
		t.Fatal(err)
	}
	if err := state.Validate(); err != nil {
		t.Fatalf("final aggregate invalid: %v", err)
	}

	reopenedLLMCalls := 0
	for _, call := range calls {
		if call.Reopened {
			reopenedLLMCalls++
		}
	}
	if reopenedLLMCalls != 0 {
		t.Fatalf("expected 0 LLM calls during reopened pass across coverage_order/proof_batch/need_validation/need_assessment, got %d (%+v)", reopenedLLMCalls, calls)
	}

	var cwi1 runtimecontract.RuntimeCoverageItemFact
	for _, row := range state.Facts.Coverage {
		if row.ID == "cwi-1" {
			cwi1 = row
			break
		}
	}
	if len(cwi1.ReopenLineage) != 1 || len(cwi1.ReopenedByEvidenceRefs) != 1 {
		t.Fatalf("expected cwi-1 to have 1 applicability reopen lineage/trigger, got %+v (decision=%s terminal=%+v failure=%+v planning=%s calls=%+v)",
			cwi1, state.Decision.State, state.Decision.Terminal, state.Facts.Failure, state.SemanticPlanning.Phase, calls)
	}

	compiledValidationCount := 0
	compiledAssessmentCount := 0
	for _, attempt := range state.CandidateAttempts {
		if attempt.State == runtimecontract.RuntimeCandidateAttemptStateAccepted && attempt.CompiledValidation != nil {
			compiledValidationCount++
		}
		if attempt.State == runtimecontract.RuntimeCandidateAttemptStateAccepted && attempt.CompiledAssessment != nil {
			compiledAssessmentCount++
			if attempt.CompiledAssessment.Rule != runtimecontract.RuntimeDeterministicAssessmentRuleOwnerProofSatisfied {
				t.Fatalf("unexpected compiled assessment rule: %+v", attempt.CompiledAssessment)
			}
		}
	}

	validationReceipts := 0
	rejectedValidationReceipts := 0
	for _, receipt := range state.OperationReceipts {
		if receipt.Evidence.Validation == nil {
			continue
		}
		validationReceipts++
		if receipt.Outcome == runtimecontract.RuntimeOperationOutcomeRejected {
			rejectedValidationReceipts++
		}
	}

	if !breakBehavior {
		if state.Decision.State != runtimecontract.ConvergenceStateComplete {
			t.Fatalf("expected completed run after clean regression revalidation, got %s failure=%+v terminal=%+v", state.Decision.State, state.Facts.Failure, state.Decision.Terminal)
		}
		if compiledValidationCount != 2 {
			t.Fatalf("expected 2 compiled validation attempts (initial + reopened), got %d", compiledValidationCount)
		}
		if compiledAssessmentCount != 2 {
			t.Fatalf("expected 2 accepted CompiledAssessment (initial Wave 0 cwi-1 + reopened cwi-1), got %d", compiledAssessmentCount)
		}
		if validationReceipts != 2 || rejectedValidationReceipts != 0 {
			t.Fatalf("expected 2 passed validation receipts, got total=%d rejected=%d", validationReceipts, rejectedValidationReceipts)
		}
		if len(state.Facts.Assessments) != 3 {
			t.Fatalf("expected 3 RuntimeAssessmentFacts (1 LLM + 2 deterministic), got %d (%+v)", len(state.Facts.Assessments), state.Facts.Assessments)
		}
		adjudicationCount := 0
		for _, dispatch := range state.CompletedDispatches {
			if dispatch.AssessmentAdjudication != nil {
				adjudicationCount++
			}
		}
		if adjudicationCount != 3 {
			t.Fatalf("expected 3 persisted RuntimeAssessmentAdjudications, got %d", adjudicationCount)
		}
		if err := module.deliverRuntimeTerminal(ctx, state); err != nil {
			t.Fatalf("deliverRuntimeTerminal: %v", err)
		}
		persistedResults, err := results.ListByRun(common.ContextWithRuntimeWorkspaceID(ctx, workspaceID), runID)
		if err != nil {
			t.Fatalf("results.ListByRun: %v", err)
		}
		if len(persistedResults) == 0 {
			t.Fatalf("expected formal Result persisted for completed Run (driveRes=%+v)", driveRes)
		}
		return
	}

	// Fail path: initial clean Wave 0 cwi-1 compiles deterministically; reopened Shell validation failed -> 0 reopened CompiledAssessment, transitions cleanly to failure/repair.
	if state.Decision.State == runtimecontract.ConvergenceStateComplete {
		t.Fatalf("expected failed run when regression validation failed, got complete")
	}
	reopenedCompiledAssessmentCount := 0
	for _, attempt := range state.CandidateAttempts {
		if attempt.State == runtimecontract.RuntimeCandidateAttemptStateAccepted &&
			attempt.CompiledAssessment != nil &&
			attempt.CompiledAssessment.ReopenTriggerRef != "" {
			reopenedCompiledAssessmentCount++
		}
	}
	if reopenedCompiledAssessmentCount != 0 {
		t.Fatalf("expected 0 reopened CompiledAssessment when reopened validation failed, got %d", reopenedCompiledAssessmentCount)
	}
	if validationReceipts != 2 || rejectedValidationReceipts == 0 {
		t.Fatalf("expected initial pass + reopened failed Shell validation receipt, got total=%d rejected=%d", validationReceipts, rejectedValidationReceipts)
	}
	if state.Facts.Failure == nil || cwi1.State == runtimecontract.RuntimeCoverageItemStateSatisfied {
		t.Fatalf("expected unsettled cwi-1 with Failure recorded, got state=%s failure=%+v", cwi1.State, state.Facts.Failure)
	}
}

func TestDriveRuntimeDeterministicRegressionReopenedCWIZeroLLMCalls(t *testing.T) {
	runDriveRuntimeDeterministicRegressionScenario(t, false)
}

func TestDriveRuntimeDeterministicRegressionReopenedFailureSkipsCompiledAssessment(t *testing.T) {
	runDriveRuntimeDeterministicRegressionScenario(t, true)
}
