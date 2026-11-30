package orchestrator

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	cd "github.com/muidea/magicCommon/def"
	magicevent "github.com/muidea/magicCommon/event"
	decisionmodule "github.com/muidea/workorch/internal/modules/blocks/decision"
	decisionbiz "github.com/muidea/workorch/internal/modules/blocks/decision/biz"
	filemodule "github.com/muidea/workorch/internal/modules/blocks/file"
	filebiz "github.com/muidea/workorch/internal/modules/blocks/file/biz"
	llmevents "github.com/muidea/workorch/internal/modules/blocks/llm/pkg/events"
	resultmodule "github.com/muidea/workorch/internal/modules/blocks/result"
	resultbiz "github.com/muidea/workorch/internal/modules/blocks/result/biz"
	runmodule "github.com/muidea/workorch/internal/modules/blocks/run"
	runmodel "github.com/muidea/workorch/internal/modules/blocks/run/pkg/models"
	shellcommon "github.com/muidea/workorch/internal/modules/blocks/shell/pkg/common"
	orchestratorevents "github.com/muidea/workorch/internal/modules/kernel/orchestrator/pkg/events"
	workspacemodule "github.com/muidea/workorch/internal/modules/kernel/workspace"
	"github.com/muidea/workorch/internal/pkg/common"
	filerepository "github.com/muidea/workorch/internal/pkg/repository/file"
	"github.com/muidea/workorch/internal/pkg/repository/memory"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

func TestDriveRuntimeArtifactValidationFailureReopensImplementationWork(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	hub := magicevent.NewHub(32)
	t.Cleanup(func() { hub.Terminate(ctx) })

	root := t.TempDir()
	directory, internalDir := filepath.Join(root, "workspace"), filepath.Join(root, "internal")
	for _, path := range []string{directory, internalDir} {
		if err := os.MkdirAll(path, 0755); err != nil {
			t.Fatal(err)
		}
	}

	bootstrap := validationInputAdditionMainlineBootstrap()
	bootstrap.Activation.EvidencePolicies[0].RecipeAdapterRef = shellcommon.ValidationRecipeAdapterProjectMultiFailureArtifact
	bootstrap.Activation.EvidencePolicies[0].RecipeInputReviewProtocolRef = runtimecontract.RuntimeValidationInputReviewProtocol

	implPolicy := runtimecontract.RuntimeImplementationWorkPolicy{
		ProtocolRef:              runtimecontract.RuntimeImplementationWorkProtocolV1,
		OwnerModuleID:            runtimecontract.RuntimeModuleFile,
		AllowedOperations:        []runtimecontract.RuntimeOperationVariantRef{{Kind: runtimecontract.StepKindFileEdit}},
		AllowedTargetPolicies:    []runtimecontract.RuntimeOperationTargetPolicy{runtimecontract.RuntimeOperationTargetPolicyExistingOwnerScope},
		TargetSelectorRef:        runtimecontract.RuntimeImplementationWorkFileWorkspaceDeliverableSelectorRef,
		TargetSelectorOwnerRef:   "mainline-profile",
		TargetSelectorSubjectRef: "dodItem_implementation",
		MaxRepeatedWorkStates:    2,
		MaxTargetsPerRound:       1,
		RequireFreshObservation:  true,
		RequireFreshValidation:   true,
		ProtectValidationInputs:  true,
	}.Normalized()

	convergence := runtimecontract.RuntimeValidationFailureRepairConvergence{
		ID:                     "artifact-validation-repair",
		RequireFreshValidation: true,
		MaxAttempts:            2,
		Routes: []runtimecontract.RuntimeValidationFailureRepairRoute{{
			ID:                                        "artifact-validation-failure-to-implementation-work",
			TriggerOwnerModuleID:                      runtimecontract.RuntimeModuleShell,
			TriggerOperationKind:                      runtimecontract.RuntimeBlockKindManagedValidationSession,
			TriggerDiagnosticClass:                    runtimecontract.ValidationDiagnosticTestFailed,
			TriggerEvidenceTargetType:                 runtimecontract.ValidationEvidenceTargetValidationOutput,
			TriggerOwnerDiagnosticCode:                shellcommon.ValidationDiagnosticCodeArtifactValidationFailed,
			RepairEvidenceKind:                        runtimecontract.EvidenceKindStateChange,
			RepairOwnerModuleID:                       runtimecontract.RuntimeModuleFile,
			RepairOperationKinds:                      []string{runtimecontract.StepKindFileEdit},
			RepairTargetPolicy:                        runtimecontract.RuntimeOperationTargetPolicyExistingOwnerScope,
			RepairTargetRole:                          "deliverable_implementation",
			RepairDeclarationTargetSelectorRef:        runtimecontract.RuntimeImplementationWorkFileWorkspaceDeliverableSelectorRef,
			RepairDeclarationTargetSelectorOwnerRef:   "mainline-profile",
			RepairDeclarationTargetSelectorSubjectRef: "dodItem_implementation",
			RepairOperationTargetSelectorRef:          "workspace-relative-existing-file-target",
			ReopenImplementationWork:                  true,
		}},
	}.Normalized()

	bootstrap.DefinitionFocuses[1].RequireExecutableBehaviorEvidence = false
	bootstrap.DefinitionFocuses[1].ImplementationWorkPolicy = &implPolicy
	bootstrap.DefinitionFocuses[1].ValidationFailureRepairConvergence = &convergence

	bootstrap.Activation.ExecutionContract.ProfileContracts[0].EvidenceRequirements[0].TargetRefs = []string{"helper.go"}
	req := &bootstrap.Activation.ExecutionContract.ProfileContracts[0].EvidenceRequirements[1]
	req.RequireExecutableBehaviorEvidence = false
	req.ImplementationWorkPolicy = &implPolicy
	req.ValidationFailureRepairConvergence = &convergence

	bootstrap.Definition.CapabilityContract = append(bootstrap.Definition.CapabilityContract, runtimecontract.RuntimeBlockKindDecisionRequest)
	bootstrap.Requirements = append(bootstrap.Requirements, runtimecontract.RuntimeRequirement{
		Kind: runtimecontract.PrerequisiteKindCapability, OwnerModuleID: runtimecontract.RuntimeModuleDecision,
		CapabilityClass: runtimecontract.RuntimeCapabilityClassGovernance, RequiredCapabilities: []string{runtimecontract.RuntimeBlockKindDecisionRequest},
	})
	bootstrap = runtimeTestBootstrapWithBindings(bootstrap)

	preparations := runtimeTestPrepareNativeValidationThroughOwners(t, bootstrap, directory)
	requirements, err := runtimecontract.CompileRuntimeValidationProofRequirements(bootstrap.Definition.Revision, bootstrap.CoverageItems, bootstrap.DefinitionFocuses)
	if err != nil || len(requirements) != 1 {
		t.Fatalf("compile validation requirements: count=%d err=%v", len(requirements), err)
	}
	preparation := preparations[requirements[0].Hash]
	inputTarget := preparation.TargetRef

	if err := os.WriteFile(filepath.Join(directory, "helper.go"), []byte("package fixture\nfunc Helper() int { return 2 }\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(directory, "subject.go"), []byte("package fixture\n\nfunc DeliveredValue() int { return   4 }\n"), 0644); err != nil {
		t.Fatal(err)
	}
	var testSource strings.Builder
	testSource.WriteString(`package workorch_validation

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func checkSubjectFormatted(t *testing.T) {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	dir := wd
	for {
		if _, statErr := os.Stat(filepath.Join(dir, "go.mod")); statErr == nil {
			break
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("go.mod not found")
		}
		dir = parent
	}
	cmd := exec.Command("gofmt", "-l", "subject.go")
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("gofmt invocation error: %v %s", err, strings.TrimSpace(string(out)))
	}
	if trimmed := strings.TrimSpace(string(out)); trimmed != "" {
		t.Fatalf("gofmt formatting check failed for files: %s", trimmed)
	}
}
`)
	for _, attestation := range preparation.CheckAttestations {
		fmt.Fprintf(&testSource, "\nfunc %s(t *testing.T) {\n\tcheckSubjectFormatted(t)\n}\n", attestation.NativeCheckRef)
	}
	if err := os.WriteFile(filepath.Join(directory, inputTarget), []byte(testSource.String()), 0644); err != nil {
		t.Fatal(err)
	}

	runs := filerepository.NewRunRepository(filepath.Join(root, "runs.json"))
	workspaces := filerepository.NewWorkspaceRepository(filepath.Join(root, "workspaces.json"))
	if err := runs.Create(ctx, &runmodel.Run{
		ID: "run-v2", WorkspaceID: "ws-v2", GoalID: "goal-v2", DoDID: "dod-v2",
		DefinitionRevision: bootstrap.Definition.Revision, RuntimeBootstrap: &bootstrap,
		ReconciliationScope: runtimecontract.RuntimeCWIReconciliationScopeCurrentRun, State: common.RunStateActive,
	}); err != nil {
		t.Fatal(err)
	}
	if err := workspaces.Create(ctx, runtimeWorkspaceForPersistedRunTest(t, ctx, runs, "ws-v2", "run-v2", directory, internalDir)); err != nil {
		t.Fatal(err)
	}

	runOwner := runmodule.New()
	if err := runOwner.Configure(runOwnerTestDependencies(runs, nil, nil, hub)); err != nil {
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
	results := memory.NewResultRepository()
	if err := resultOwner.Configure(resultbiz.Dependencies{
		OwnerRepositories: testResultOwnerRepositories(results, memory.NewArtifactRepository(), memory.NewResultWorkspaceDeletionRepository()),
		EventHub:          hub,
	}); err != nil {
		t.Fatal(err)
	}
	if err := resultOwner.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = resultOwner.Stop(ctx) })

	decisionOwner := decisionmodule.New()
	if err := decisionOwner.Configure(decisionbiz.Dependencies{
		OwnerRepositories: testDecisionOwnerRepositories(memory.NewDecisionTicketRepository(), memory.NewDecisionResolutionRepository(), memory.NewDecisionWorkspaceDeletionRepository()),
		EventHub:          hub,
	}); err != nil {
		t.Fatal(err)
	}
	if err := decisionOwner.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = decisionOwner.Stop(ctx) })

	purposeCalls := 0
	provider := magicevent.NewSimpleObserver(runtimecontract.RuntimeModuleLLM, hub)
	provider.Subscribe(llmevents.TopicRequestRuntimeCandidate, func(event magicevent.Event, result magicevent.Result) {
		command := event.Data().(llmevents.RequestRuntimeCandidateCommand)
		if command.DocumentKind == runtimecontract.RuntimeProviderDocumentSemanticPlan {
			document := validationInputAdditionMainlineSemanticDocument(command, "helper.go")
			for _, o := range command.SemanticManifest.ProofObligations {
				if o.CoverageWorkItemID != "cwi-2" || o.ImplementationWork == nil {
					continue
				}
				w := o.ImplementationWork
				if w.PurposeChoiceOnly {
					if w.Scope.Content == nil {
						result.Set(nil, cd.NewError(cd.Unexpected, "expected File scope content for implementation work purpose choice"))
						return
					}
					purposeCalls++
					intent := implementationWorkIntentForTest(command.SemanticManifest)
					if intent == nil {
						result.Set(nil, cd.NewError(cd.Unexpected, "implementationWorkIntentForTest returned nil"))
						return
					}
					document.ImplementationIntent = intent
					switch purposeCalls {
					case 1:
						document.ImplementationPurpose = runtimecontract.RuntimeImplementationWorkPurposeTerminal
						document.ImplementationIntent.SelectedRequirementRefs = nil
						document.ImplementationIntent.RemainingWork = "No remaining implementation; artifact validation must independently establish acceptance."
						for i := range document.ImplementationIntent.RequirementReviews {
							document.ImplementationIntent.RequirementReviews[i].WorkRequired = false
						}
					case 2:
						seenArtifactRejection := false
						for _, obs := range command.SemanticContext.ExecutionHistory.Receipts {
							if obs.ObservedState == runtimecontract.RuntimeOperationOutcomeRejected &&
								obs.Diagnostic != nil &&
								obs.Diagnostic.ValidationDiagnostic != nil &&
								obs.Diagnostic.ValidationDiagnostic.OwnerCode == shellcommon.ValidationDiagnosticCodeArtifactValidationFailed &&
								obs.Validation != nil &&
								len(obs.Validation.CheckFailures) > 0 {
								seenArtifactRejection = true
								break
							}
						}
						if !seenArtifactRejection {
							result.Set(nil, cd.NewError(cd.Unexpected, "reopened purpose choice lacked rejected artifact validation observation in executionHistory"))
							return
						}
						document.ImplementationPurpose = runtimecontract.RuntimeImplementationWorkPurposeEffect
					default:
						document.ImplementationPurpose = runtimecontract.RuntimeImplementationWorkPurposeTerminal
						document.ImplementationIntent.SelectedRequirementRefs = nil
						document.ImplementationIntent.RemainingWork = "Formatting fixed in implementation round; fresh artifact validation must independently establish acceptance."
						for i := range document.ImplementationIntent.RequirementReviews {
							document.ImplementationIntent.RequirementReviews[i].WorkRequired = false
						}
					}
					break
				} else if document.PlanStep == runtimecontract.RuntimeSemanticPlanStepProofBatch {
					document.Proposals = []runtimecontract.RuntimeSemanticProofProposal{{
						CoverageWorkItemID:    o.CoverageWorkItemID,
						OwnerModuleID:         runtimecontract.RuntimeModuleFile,
						OperationKind:         runtimecontract.StepKindFileEdit,
						DeclarationRef:        runtimecontract.RuntimeSemanticCurrentDeclarationRef(o),
						RequiredEvidenceKinds: []string{runtimecontract.EvidenceKindStateChange},
						RequiredEffectScopes:  []runtimecontract.RuntimeEffectScope{runtimecontract.RuntimeEffectWorkspaceDurable},
						Target: runtimecontract.RuntimeOperationTargetAuthorization{
							Policy:               runtimecontract.RuntimeOperationTargetPolicyExistingOwnerScope,
							OwnerScopeTargetRefs: []string{"subject.go"},
						},
					}}
					break
				}
			}

			for i := range document.Proposals {
				proposal := &document.Proposals[i]
				binding, found := runtimecontract.RuntimeSemanticValidationInputReviewBinding(*proposal, command.SemanticManifest.OwnerCatalogs)
				if !found {
					continue
				}
				review := &runtimecontract.RuntimeValidationInputReview{SubjectHash: binding.InputReview.Hash}
				for _, check := range binding.RequiredCheckRefs {
					var criterion string
					for _, coverage := range command.SemanticManifest.CoverageItems {
						if coverage.ID == proposal.CoverageWorkItemID {
							criterion = coverage.TargetText
							for _, source := range coverage.SourceObligationChecks {
								if source.CheckRef == check {
									criterion = source.Criterion
								}
							}
						}
					}
					review.Checks = append(review.Checks, runtimecontract.RuntimeValidationInputCheckReview{
						RequiredCheckRef: check,
						Conclusion:       runtimecontract.RuntimeValidationInputConsistent,
						Reason:           "Confirm whether this check validates formatting of workspace deliverable without bypassing original requirements.",
						InputTargetRefs:  []string{inputTarget},
						Obligations: []runtimecontract.RuntimeValidationInputObligationReview{{
							CriterionText:     criterion,
							Finding:           runtimecontract.RuntimeValidationInputCovered,
							Reason:            "The check directly invokes gofmt on deliverable files.",
							InputTargetRefs:   []string{inputTarget},
							ProofConsumerRefs: runtimecontract.RuntimeValidationProofConsumerRefs(*binding.InputReview),
						}},
					})
				}
				for _, source := range binding.InputReview.DiagnosticSources {
					review.DiagnosticSources = append(review.DiagnosticSources, runtimecontract.RuntimeValidationDiagnosticSourceReview{
						SourceRef:       source.SourceRef,
						Conclusion:      runtimecontract.RuntimeValidationInputConsistent,
						Reason:          "Diagnostic source executes the artifact check without modifying deliverables.",
						InputTargetRefs: []string{source.InputTargetRef},
					})
				}
				proposal.ValidationInputReview = review
			}

			payload, encErr := runtimecontract.EncodeRuntimeSemanticPlanPayloadWithManifest(command.SemanticManifest, document)
			if encErr != nil {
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
			target, oldText, newText := "helper.go", "return 2", "return 4"
			if command.CandidateManifest.ImplementationWorkingBinding != nil {
				target, oldText, newText = "subject.go", "return   4", "return 4"
			}
			candidate.StateChange = &runtimecontract.StateChangeCandidate{
				Operations: []runtimecontract.StateChangingOperation{{
					Operation: runtimecontract.RuntimeOperation{
						ID:                  "edit-deliverable",
						Kind:                runtimecontract.StepKindFileEdit,
						TargetRefs:          []string{target},
						CoverageWorkItemIDs: command.Decision.Focus.CoverageWorkItemIDs,
						Parameters: []runtimecontract.OperationParameter{
							{Name: "oldText", String: &oldText},
							{Name: "newText", String: &newText},
						},
					},
				}},
			}
		case runtimecontract.ConvergenceStateNeedValidation:
			candidate = runtimeManagedShellValidationCandidate("validate", command.Decision.Focus.CoverageWorkItemIDs[0], "subject.go", "behavior-validation")
		case runtimecontract.ConvergenceStateNeedAssessment:
			candidate = runtimeSatisfiedAssessmentCandidate(command, "exact owner evidence satisfies coverage")
		default:
			result.Set(nil, cd.NewError(cd.Unexpected, "unexpected provider action "+string(command.Decision.State)))
			return
		}
		result.Set(runtimeCandidateResultForTest(t, command, candidate), nil)
	})
	t.Cleanup(func() { provider.Unsubscribe(llmevents.TopicRequestRuntimeCandidate) })

	owner := newRuntimeTestOwner()
	if err := owner.ConfigureRuntimeRepository(runtimeStateRepository{hub: hub}); err != nil {
		t.Fatal(err)
	}
	module := newTestBiz(owner, hub, &recordingBackgroundRoutine{})
	module.evidenceRecords = memory.NewEvidenceRecordRepository()

	if _, err := module.driveRuntimeLocked(ctx, orchestratorevents.DriveRuntimeCommand{WorkspaceID: "ws-v2", RunID: "run-v2"}); err != nil {
		t.Fatalf("driveRuntimeLocked: %v", err)
	}

	state, err := module.loadRuntime(ctx, "ws-v2", "run-v2")
	if err != nil {
		t.Fatal(err)
	}
	if err := state.Validate(); err != nil {
		t.Fatalf("final aggregate invalid: %v", err)
	}
	if state.Decision.State != runtimecontract.ConvergenceStateComplete {
		t.Fatalf("expected completed state, got %s failure=%+v terminal=%+v", state.Decision.State, state.Facts.Failure, state.Decision.Terminal)
	}
	if state.Facts.Failure != nil {
		t.Fatalf("expected cleared failure after completion, got %+v", state.Facts.Failure)
	}
	if len(state.ImplementationWork.Reopens) != 1 {
		t.Fatalf("expected 1 implementation work reopen, got %+v", state.ImplementationWork.Reopens)
	}
	reopen := state.ImplementationWork.Reopens[0]
	if reopen.RouteID != "artifact-validation-failure-to-implementation-work" || reopen.AfterPurposeChoiceCount < 1 {
		t.Fatalf("unexpected reopen ledger entry: %+v", reopen)
	}
	if len(state.ImplementationWork.Rounds) != 1 || state.ImplementationWork.Rounds[0].CompletedReceiptSetHash == "" {
		t.Fatalf("expected 1 completed implementation work round after reopen, got %+v", state.ImplementationWork.Rounds)
	}
	if len(state.RepairSurfaceConfirmations) != 0 {
		t.Fatalf("expected no repair surface confirmation on reopen flow, got %+v", state.RepairSurfaceConfirmations)
	}
	if purposeCalls != 3 {
		t.Fatalf("expected 3 implementation work purpose choices (terminal -> effect -> terminal), got %d", purposeCalls)
	}

	rejectedArtifactReceipt := false
	acceptedValidationAfterRound := false
	for _, receipt := range state.OperationReceipts {
		if receipt.Evidence.Validation == nil {
			continue
		}
		if receipt.Outcome == runtimecontract.RuntimeOperationOutcomeRejected {
			if receipt.Feedback != nil && receipt.Feedback.OriginalDiagnostic != nil &&
				receipt.Feedback.OriginalDiagnostic.ValidationDiagnostic != nil &&
				receipt.Feedback.OriginalDiagnostic.ValidationDiagnostic.OwnerCode == shellcommon.ValidationDiagnosticCodeArtifactValidationFailed &&
				receipt.Evidence.Validation != nil && receipt.Evidence.Validation.ExecutionConjunction != nil {
				hasDiagNonBehaviorStage := false
				for _, stage := range receipt.Evidence.Validation.ExecutionConjunction.Stages {
					if stage.DiagnosticSourceRef != "" && !stage.Identity.RequireBehavior {
						hasDiagNonBehaviorStage = true
						break
					}
				}
				if hasDiagNonBehaviorStage {
					rejectedArtifactReceipt = true
				}
			}
		} else if receipt.Outcome == runtimecontract.RuntimeOperationOutcomeAccepted {
			acceptedValidationAfterRound = true
		}
	}
	if !rejectedArtifactReceipt {
		t.Fatal("expected rejected validation receipt with artifact_validation_failed and non-behavior diagnostic stage")
	}
	if !acceptedValidationAfterRound {
		t.Fatal("expected accepted validation receipt after reopened implementation work edit")
	}
}
