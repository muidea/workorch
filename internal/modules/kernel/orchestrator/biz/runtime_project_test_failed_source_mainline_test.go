package orchestrator

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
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
	shellcommon "github.com/muidea/workorch/internal/modules/blocks/shell/pkg/common"
	governancemodule "github.com/muidea/workorch/internal/modules/kernel/governance"
	orchestratorevents "github.com/muidea/workorch/internal/modules/kernel/orchestrator/pkg/events"
	workspacemodule "github.com/muidea/workorch/internal/modules/kernel/workspace"
	"github.com/muidea/workorch/internal/pkg/common"
	filerepository "github.com/muidea/workorch/internal/pkg/repository/file"
	"github.com/muidea/workorch/internal/pkg/repository/memory"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

// Full mainline with real Run, Workspace, Receipt, File, Shell, Result,
// Decision, and Orchestrator owners:
//   - Broken unrelated orphan workorch_validation harness stays write-protected
//     and isolated from sandbox execution.
//   - Failing deliverable lint_test.go stays writable (NOT in InputTargetRefs
//     or ExcludedTargetRefs) -> repaired directly as ordinary deliverable ->
//     fresh validation exposes subject.go formatting defect -> FailureInputReview
//     consistent -> ReopenImplementationWork fixes subject.go -> fresh
//     validation and assessment satisfy CWI without deadlock.
func TestDriveRuntimeProjectTestFailedSourceInputClosureAndOrphanIsolation(t *testing.T) {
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
		InputRevisionProtocolRef: runtimecontract.RuntimeValidationInputRevisionProtocolV1,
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
			ID:                                        "artifact-validation-failure-to-file-edit",
			TriggerOwnerModuleID:                      runtimecontract.RuntimeModuleShell,
			TriggerOperationKind:                      runtimecontract.RuntimeBlockKindManagedValidationSession,
			TriggerDiagnosticClass:                    runtimecontract.ValidationDiagnosticTestFailed,
			TriggerEvidenceTargetType:                 runtimecontract.ValidationEvidenceTargetFailureSurface,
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
		}, {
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
		Kind: runtimecontract.PrerequisiteKindCapability, OwnerModuleID: runtimecontract.RuntimeModuleGovernance,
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
	if err := os.WriteFile(filepath.Join(directory, "lint_test.go"), []byte("package fixture\n\nimport \"testing\"\n\nfunc TestProjectLint(t *testing.T) {\n\tt.Fatal(\"stale project lint rule\")\n}\n"), 0644); err != nil {
		t.Fatal(err)
	}
	orphanTarget := "workorch_validation/project/2d63f640cf1d727b6bceef65dab88c74e2cb579c53f3ca7189917f62b3f8f572/input_test.go"
	orphanBody := "package broken_orphan\nfunc broken(\n"
	if err := os.MkdirAll(filepath.Join(directory, filepath.Dir(orphanTarget)), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(directory, orphanTarget), []byte(orphanBody), 0644); err != nil {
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
		OwnerRepositories: testResultOwnerRepositories(results, memory.NewArtifactRepository()),
		EventHub:          hub,
	}); err != nil {
		t.Fatal(err)
	}
	if err := resultOwner.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = resultOwner.Stop(ctx) })

	decisionOwner := governancemodule.New()
	if err := decisionOwner.Configure(orchestratorDecisionGovernanceDeps(testDecisionOwnerRepositories(memory.NewDecisionTicketRepository(), memory.NewDecisionResolutionRepository()), hub)); err != nil {
		t.Fatal(err)
	}
	if err := decisionOwner.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = decisionOwner.Stop(ctx) })

	var providerCalls atomic.Int64
	purposeCalls := 0
	failureInputReviewCalls := 0
	editedLintTest := false
	subjectFixed := false

	provider := magicevent.NewSimpleObserver(runtimecontract.RuntimeModuleLLM, hub)
	provider.Subscribe(llmevents.TopicRequestRuntimeCandidate, func(event magicevent.Event, result magicevent.Result) {
		providerCalls.Add(1)
		command := event.Data().(llmevents.RequestRuntimeCandidateCommand)
		if command.DocumentKind == runtimecontract.RuntimeProviderDocumentSemanticPlan {
			document := validationInputAdditionMainlineSemanticDocument(command, "helper.go")
			failureReview := command.SemanticManifest.FailureInputReview

			if failureReview == nil {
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
						if rev := w.Scope.Request.InputRevision; rev != nil {
							result.Set(nil, cd.NewError(cd.Unexpected, fmt.Sprintf("deliverable lint_test.go unexpectedly triggered InputRevision: %+v", rev)))
							return
						}
						if !slices.Contains(w.ExcludedTargetRefs, orphanTarget) || slices.Contains(w.ExcludedTargetRefs, "lint_test.go") {
							result.Set(nil, cd.NewError(cd.Unexpected, fmt.Sprintf("unexpected ExcludedTargetRefs: %v", w.ExcludedTargetRefs)))
							return
						}
						if !subjectFixed && editedLintTest {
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
						} else if !editedLintTest {
							document.ImplementationPurpose = runtimecontract.RuntimeImplementationWorkPurposeTerminal
							document.ImplementationIntent.SelectedRequirementRefs = nil
							document.ImplementationIntent.RemainingWork = "No remaining implementation; initial validation must independently test project."
							for i := range document.ImplementationIntent.RequirementReviews {
								document.ImplementationIntent.RequirementReviews[i].WorkRequired = false
							}
						} else {
							document.ImplementationPurpose = runtimecontract.RuntimeImplementationWorkPurposeTerminal
							document.ImplementationIntent.SelectedRequirementRefs = nil
							document.ImplementationIntent.RemainingWork = "Formatting fixed in reopened implementation round; fresh validation must establish acceptance."
							for i := range document.ImplementationIntent.RequirementReviews {
								document.ImplementationIntent.RequirementReviews[i].WorkRequired = false
							}
						}
						break
					} else if document.PlanStep == runtimecontract.RuntimeSemanticPlanStepProofBatch {
						targetRef := "subject.go"
						if w.Scope.Request.InputRevision != nil {
							targetRef = "lint_test.go"
						}
						document.Proposals = []runtimecontract.RuntimeSemanticProofProposal{{
							CoverageWorkItemID:    o.CoverageWorkItemID,
							OwnerModuleID:         runtimecontract.RuntimeModuleFile,
							OperationKind:         runtimecontract.StepKindFileEdit,
							DeclarationRef:        runtimecontract.RuntimeSemanticCurrentDeclarationRef(o),
							RequiredEvidenceKinds: []string{runtimecontract.EvidenceKindStateChange},
							RequiredEffectScopes:  []runtimecontract.RuntimeEffectScope{runtimecontract.RuntimeEffectWorkspaceDurable},
							Target: runtimecontract.RuntimeOperationTargetAuthorization{
								Policy:               runtimecontract.RuntimeOperationTargetPolicyExistingOwnerScope,
								OwnerScopeTargetRefs: []string{targetRef},
							},
						}}
						break
					}
				}
			}

			for i := range document.Proposals {
				proposal := &document.Proposals[i]
				binding, found := runtimecontract.RuntimeSemanticValidationInputReviewBinding(*proposal, command.SemanticManifest.OwnerCatalogs)
				if !found {
					continue
				}
				conclusion := runtimecontract.RuntimeValidationInputConsistent
				finding := runtimecontract.RuntimeValidationInputCovered
				reason := "The input validates formatting of workspace deliverables without bypassing original requirements."
				var depTargets []string
				if failureReview != nil {
					failureInputReviewCalls++
					if editedLintTest && failureReview.Feedback.Validation != nil && len(failureReview.Feedback.Validation.FailedSourceInputs) != 0 {
						result.Set(nil, cd.NewError(cd.Unexpected, fmt.Sprintf("did not expect FailedSourceInputs after fixing lint_test.go, got %+v", failureReview.Feedback.Validation.FailedSourceInputs)))
						return
					}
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
						RequiredCheckRef:     check,
						Conclusion:           conclusion,
						Reason:               reason,
						InputTargetRefs:      []string{inputTarget},
						DependencyTargetRefs: depTargets,
						Obligations: []runtimecontract.RuntimeValidationInputObligationReview{{
							CriterionText:     criterion,
							Finding:           finding,
							Reason:            reason,
							InputTargetRefs:   []string{inputTarget},
							ProofConsumerRefs: runtimecontract.RuntimeValidationProofConsumerRefs(*binding.InputReview),
						}},
					})
				}
				for _, source := range binding.InputReview.DiagnosticSources {
					review.DiagnosticSources = append(review.DiagnosticSources, runtimecontract.RuntimeValidationDiagnosticSourceReview{
						SourceRef:       source.SourceRef,
						Conclusion:      runtimecontract.RuntimeValidationInputConsistent,
						Reason:          "Diagnostic source executes check without modifying deliverables.",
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
			if b := command.CandidateManifest.ImplementationWorkingBinding; b != nil {
				target, oldText, newText = "subject.go", "return   4", "return 4"
				subjectFixed = true
			} else if len(command.CandidateManifest.Operations) > 0 && slices.Contains(command.CandidateManifest.Operations[0].Target.AllowedTargetRefs(), "lint_test.go") {
				target = "lint_test.go"
				oldText = "\tt.Fatal(\"stale project lint rule\")"
				newText = "\tif DeliveredValue() != 4 { t.Fatal(\"unexpected value\") }"
				editedLintTest = true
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
		var orig any
		if state.Facts.Failure != nil {
			orig = state.Facts.Failure.OriginalDiagnostic
		}
		t.Fatalf("expected completed state, got %s failure=%+v orig=%+v terminal=%+v", state.Decision.State, state.Facts.Failure, orig, state.Decision.Terminal)
	}
	if state.Facts.Failure != nil {
		t.Fatalf("expected cleared failure after completion, got %+v", state.Facts.Failure)
	}
	if len(state.ImplementationWork.Reopens) != 1 || state.ImplementationWork.Reopens[0].RouteID != "artifact-validation-failure-to-implementation-work" {
		t.Fatalf("expected 1 implementation work reopen, got %+v", state.ImplementationWork.Reopens)
	}
	if len(state.ImplementationWork.Rounds) != 1 || state.ImplementationWork.Rounds[0].CompletedReceiptSetHash == "" || state.ImplementationWork.Rounds[0].ScopeRequest.InputRevision != nil {
		t.Fatalf("expected 1 reopened implementation work round without InputRevision, got %+v", state.ImplementationWork.Rounds)
	}
	if len(state.RepairSurfaceConfirmations) != 1 || !editedLintTest {
		t.Fatalf("expected 1 repair surface confirmation for deliverable lint_test.go (edited=%t), got %+v", editedLintTest, state.RepairSurfaceConfirmations)
	}
	if purposeCalls != 3 {
		t.Fatalf("expected 3 purpose calls (terminal -> reopened effect -> terminal), got %d", purposeCalls)
	}
	if failureInputReviewCalls != 2 {
		t.Fatalf("expected 2 FailureInputReview calls (consistent on lint_test.go -> file/edit, then consistent on subject.go -> reopen), got %d", failureInputReviewCalls)
	}

	orphanDisk, err := os.ReadFile(filepath.Join(directory, orphanTarget))
	if err != nil || string(orphanDisk) != orphanBody {
		t.Fatalf("orphan workorch_validation file modified or removed: content=%q err=%v", string(orphanDisk), err)
	}

	callsAtCompletion := providerCalls.Load()
	if _, err := module.driveRuntimeLocked(ctx, orchestratorevents.DriveRuntimeCommand{WorkspaceID: "ws-v2", RunID: "run-v2"}); err != nil {
		t.Fatalf("restart/recovery driveRuntimeLocked failed: %v", err)
	}
	if providerCalls.Load() != callsAtCompletion {
		t.Fatalf("restart/recovery issued extra provider calls: %d -> %d", callsAtCompletion, providerCalls.Load())
	}
}
