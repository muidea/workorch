package orchestrator

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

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
	"github.com/muidea/workorch/internal/pkg/repository"
	filerepository "github.com/muidea/workorch/internal/pkg/repository/file"
	"github.com/muidea/workorch/internal/pkg/repository/memory"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

type casFailOnceValidationCompileRunsRepo struct {
	repository.RunRepository
	injected atomic.Bool
}

func (r *casFailOnceValidationCompileRunsRepo) CompareAndSwapRuntimeState(ctx context.Context, item *runmodel.Run, expectedRunRevision uint64, expectedRuntimeRevision uint64) error {
	if item != nil && item.RuntimeState != nil &&
		item.RuntimeState.Decision.State == runtimecontract.ConvergenceStateNeedValidation &&
		len(item.RuntimeState.CandidateAttempts) > 0 &&
		item.RuntimeState.CandidateAttempts[len(item.RuntimeState.CandidateAttempts)-1].CompiledValidation != nil &&
		r.injected.CompareAndSwap(false, true) {
		current, err := r.RunRepository.GetByWorkspaceID(ctx, item.WorkspaceID, item.ID)
		if err != nil {
			return err
		}
		concurrent := *current
		stateCopy := current.RuntimeState.CloneRaw()
		stateCopy.StateRevision = expectedRuntimeRevision + 1
		concurrent.RuntimeState = &stateCopy
		concurrent.Revision = expectedRunRevision
		if casErr := r.RunRepository.CompareAndSwapRuntimeState(ctx, &concurrent, expectedRunRevision, expectedRuntimeRevision); casErr != nil {
			return casErr
		}
		return fmt.Errorf("%w: injected CAS conflict during deterministic validation compile", common.ErrConflict)
	}
	return r.RunRepository.CompareAndSwapRuntimeState(ctx, item, expectedRunRevision, expectedRuntimeRevision)
}

func runDeterministicValidationDriveScenario(t *testing.T, ambiguousMultiTarget, injectCompileCASConflict bool) {
	t.Helper()
	ctx := context.Background()
	hub := magicevent.NewHub(32)
	t.Cleanup(func() { hub.Terminate(ctx) })
	root := t.TempDir()
	deliverable, internalDir := filepath.Join(root, "workspace"), filepath.Join(root, "internal")
	if err := os.MkdirAll(deliverable, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(internalDir, 0o755); err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		"go.mod":  "module example.com/workorch-det-val\n\ngo 1.26\n",
		"main.go": "package main\n\nfunc Value() int { return 41 }\n",
		"a_test.go": `package main

import "testing"

func TestA(t *testing.T) {
	if Value() != 42 {
		t.Fatalf("unexpected value")
	}
}
`,
	}
	if ambiguousMultiTarget {
		files["b_test.go"] = `package main

import "testing"

func TestB(t *testing.T) {
	if Value() != 42 {
		t.Fatalf("unexpected value B")
	}
}
`
	}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(deliverable, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	bootstrap := runtimeGroundedTargetSequenceBootstrap()
	if ambiguousMultiTarget {
		// existing_owner_scope with multiple test files (a_test.go, b_test.go)
		// and unpinned validation target forces CompileRuntimeDeterministicValidationCandidate
		// to return false so need_validation falls back cleanly to the LLM lane.
		bootstrap.Definition.CapabilityContract = []string{runtimecontract.StepKindFileRead, runtimecontract.RuntimeBlockKindManagedValidationSession}
		bootstrap.DefinitionFocuses[0] = runtimecontract.RuntimeDefinitionFocus{
			ID: "focus-v2", SliceID: "slice-v2", CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-v2"},
			RequiredEvidenceKinds: []string{runtimecontract.EvidenceKindValidation},
			AcceptedStepKinds:     []string{runtimecontract.RuntimeBlockKindManagedValidationSession},
			TargetSelectorRef:     "workspace-validation-target", TargetSelectorOwnerRef: runtimecontract.RuntimeModuleShell, TargetSelectorSubjectRef: "workspace_deliverable",
			RequireAssessment: true,
		}
		bootstrap.Slices[0].RequiredEvidenceKinds = []string{runtimecontract.EvidenceKindValidation}
		bootstrap.Requirements = []runtimecontract.RuntimeRequirement{
			{Kind: runtimecontract.PrerequisiteKindProviderCeiling, OwnerModuleID: runtimecontract.RuntimeModuleLLM, MinimumBytes: 64 * 1024, Reason: "semantic planning provider ceiling"},
			{Kind: runtimecontract.PrerequisiteKindCapability, OwnerModuleID: runtimecontract.RuntimeModuleShell, CapabilityClass: runtimecontract.RuntimeCapabilityClassValidation, RequiredCapabilities: []string{runtimecontract.RuntimeBlockKindManagedValidationSession}, Reason: "Shell validation capability"},
			{Kind: runtimecontract.PrerequisiteKindOperationAdmissibility, OwnerModuleID: runtimecontract.RuntimeModuleFile, RequiredCapabilities: []string{runtimecontract.StepKindFileRead}, Reason: "File workspace catalog"},
			{Kind: runtimecontract.PrerequisiteKindOperationAdmissibility, OwnerModuleID: runtimecontract.RuntimeModuleShell, RequiredCapabilities: []string{runtimecontract.RuntimeBlockKindManagedValidationSession}, Reason: "Shell owner inventory"},
		}
		runtimeTestDeclareExactManagedValidationOwnerFact(&bootstrap, "cwi-v2", "grounded-target-validation", false)
		bootstrap = runtimeTestBootstrapWithBindings(bootstrap)
	} else {
		bootstrap.Definition.CapabilityContract = []string{runtimecontract.StepKindFileEdit, runtimecontract.StepKindFileWrite, runtimecontract.RuntimeBlockKindManagedValidationSession}
		bootstrap.DefinitionFocuses[0].TargetSelectorRef = "file/workspace_deliverable"
		bootstrap.DefinitionFocuses[0].AcceptedStepKinds = []string{runtimecontract.StepKindFileEdit, runtimecontract.RuntimeBlockKindManagedValidationSession}
		bootstrap = runtimeTestBootstrapWithReboundBindings(bootstrap)
	}
	runtimeTestPrepareNativeValidationThroughOwners(t, bootstrap, deliverable)

	var runs repository.RunRepository = filerepository.NewRunRepository(filepath.Join(root, "runs.json"))
	if injectCompileCASConflict {
		runs = &casFailOnceValidationCompileRunsRepo{RunRepository: runs}
	}
	workspaces := filerepository.NewWorkspaceRepository(filepath.Join(root, "workspaces.json"))
	results := filerepository.NewResultRepository(filepath.Join(root, "results.json"))
	if err := runs.Create(ctx, &runmodel.Run{
		ID: "run-v2", WorkspaceID: "ws-v2", GoalID: bootstrap.Definition.GoalID, DoDID: bootstrap.Definition.DoDID,
		DefinitionRevision: bootstrap.Definition.Revision, RuntimeBootstrap: &bootstrap,
		ReconciliationScope: runtimecontract.RuntimeCWIReconciliationScopeCurrentRun, State: common.RunStateActive,
	}); err != nil {
		t.Fatal(err)
	}
	if err := workspaces.Create(ctx, runtimeWorkspaceForPersistedRunTest(t, ctx, runs, "ws-v2", "run-v2", deliverable, internalDir)); err != nil {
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
	resultOwner := resultmodule.New()
	if err := resultOwner.Configure(resultbiz.Dependencies{OwnerRepositories: testResultOwnerRepositories(results, memory.NewArtifactRepository()), EventHub: hub}); err != nil {
		t.Fatal(err)
	}
	if err := resultOwner.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = resultOwner.Stop(ctx) })
	fileOwner := filemodule.New()
	if err := fileOwner.Configure(filebiz.Dependencies{EventHub: hub}); err != nil {
		t.Fatal(err)
	}
	if err := fileOwner.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = fileOwner.Stop(ctx) })
	startRuntimeManagedValidationTestOwner(t, hub)
	startRuntimeReceiptTestOwner(t, hub)
	startRuntimeProviderCeilingTestOwner(t, hub)

	var stateChangeLLMCalls, validationLLMCalls, assessmentLLMCalls atomic.Int64
	llmObserver := magicevent.NewSimpleObserver(runtimecontract.RuntimeModuleLLM, hub)
	llmObserver.Subscribe(llmevents.TopicRequestRuntimeCandidate, func(event magicevent.Event, result magicevent.Result) {
		command := event.Data().(llmevents.RequestRuntimeCandidateCommand)
		if command.DocumentKind == runtimecontract.RuntimeProviderDocumentSemanticPlan {
			doc := runtimecontract.RuntimeSemanticPlanDocument{
				SchemaVersion:      runtimecontract.RuntimeSemanticPlanDocumentSchemaCurrent,
				ManifestHash:       command.SemanticManifest.Hash,
				DefinitionSeedHash: command.SemanticManifest.DefinitionSeedHash,
				PlanStep:           command.SemanticContext.PlanStep,
			}
			if command.SemanticContext.PlanStep == runtimecontract.RuntimeSemanticPlanStepCoverageOrder {
				for _, obligation := range command.SemanticManifest.ProofObligations {
					doc.CoverageOrder = append(doc.CoverageOrder, obligation.CoverageWorkItemID)
				}
			} else {
				proposals := make([]runtimecontract.RuntimeSemanticProofProposal, 0, len(command.SemanticContext.BatchCoverageWorkItemIDs))
				for _, id := range command.SemanticContext.BatchCoverageWorkItemIDs {
					proposals = append(proposals, runtimecontract.RuntimeSemanticProofProposal{
						CoverageWorkItemID:    id,
						OwnerModuleID:         runtimecontract.RuntimeModuleShell,
						OperationKind:         runtimecontract.RuntimeBlockKindManagedValidationSession,
						Target:                runtimecontract.RuntimeOperationTargetAuthorization{Policy: runtimecontract.RuntimeOperationTargetPolicyExistingOwnerScope, OwnerSelectorRefs: []string{"workspace-validation-target"}},
						RequiredEvidenceKinds: []string{runtimecontract.EvidenceKindValidation},
						RequiredEffectScopes:  []runtimecontract.RuntimeEffectScope{runtimecontract.RuntimeEffectEphemeralSession},
						ValidationRecipeID:    "grounded-target-validation",
						DeclarationRef:        command.SemanticManifest.ProofObligations[0].DeclarationRef,
					})
				}
				doc.BatchID = command.SemanticContext.BatchID
				doc.BatchSequence = command.SemanticContext.BatchSequence
				doc.BatchCoverageWorkItemIDs = command.SemanticContext.BatchCoverageWorkItemIDs
				doc.Proposals = proposals
			}
			payload, err := runtimecontract.EncodeRuntimeSemanticPlanPayloadWithManifest(command.SemanticManifest, doc)
			if err != nil {
				t.Fatal(err)
			}
			result.Set(runtimeProviderResultWithAuditForTest(command, llmevents.RequestRuntimeCandidateResult{
				DocumentKind: command.DocumentKind, RequestIdentity: command.RequestIdentity,
				ExpectedDocumentHash: runtimeExpectedDocumentHash(command.ExpectedDocument),
				DocumentOutcome:      runtimeCompleteDocumentOutcome(command.ExpectedDocument, payload),
			}), nil)
			return
		}
		switch command.Decision.State {
		case runtimecontract.ConvergenceStateNeedStateChange:
			stateChangeLLMCalls.Add(1)
			oldText, newText := "return 41", "return 42"
			result.Set(runtimeCandidateResultForTest(t, command, runtimecontract.RuntimeCandidate{
				StateChange: &runtimecontract.StateChangeCandidate{Operations: []runtimecontract.StateChangingOperation{{Operation: runtimecontract.RuntimeOperation{
					ID: "edit-main", Kind: runtimecontract.StepKindFileEdit,
					BindingRefs: []string{command.Decision.Focus.CoverageEvidenceBindings[0].ID},
					TargetRefs:  []string{"main.go"},
					Parameters:  []runtimecontract.OperationParameter{{Name: "oldText", String: &oldText}, {Name: "newText", String: &newText}},
				}}}},
			}), nil)
		case runtimecontract.ConvergenceStateNeedValidation:
			validationLLMCalls.Add(1)
			result.Set(runtimeCandidateResultForTest(t, command, runtimeManagedShellValidationCandidate("validate-det", "cwi-v2", "a_test.go", "grounded-target-validation")), nil)
		case runtimecontract.ConvergenceStateNeedAssessment:
			assessmentLLMCalls.Add(1)
			refs := make([]string, 0, len(command.CandidateContext.Evidence.Accepted))
			for _, evidence := range command.CandidateContext.Evidence.Accepted {
				refs = append(refs, string(evidence.ID))
			}
			result.Set(runtimeCandidateResultForTest(t, command, runtimecontract.RuntimeCandidate{
				Assessment: &runtimecontract.AssessmentCandidate{
					FocusID: command.Decision.Focus.ID, CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-v2"},
					Disposition: runtimecontract.AssessmentDispositionSatisfied, Summary: "validated by shell",
					Items:        []runtimecontract.RuntimeAssessmentItemFact{{CoverageWorkItemID: "cwi-v2", Satisfied: true, EvidenceRefs: refs}},
					EvidenceRefs: refs,
				},
			}), nil)
		default:
			t.Errorf("unexpected candidate state %s", command.Decision.State)
		}
	})
	t.Cleanup(func() { llmObserver.Unsubscribe(llmevents.TopicRequestRuntimeCandidate) })

	if !ambiguousMultiTarget {
		runtimeTestPersistBootstrappedOperationFixture(t, ctx, hub, "ws-v2", "run-v2", bootstrap)
	} else {
		// Force Value() to match TestA & TestB directly so validation-only mode passes Shell execution.
		if err := os.WriteFile(filepath.Join(deliverable, "main.go"), []byte("package main\n\nfunc Value() int { return 42 }\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	module := newRuntimeGroundedTargetSequenceModule(t, hub, runtimeStateRepository{hub: hub})
	driveObserver := magicevent.NewSimpleObserver(ModuleID, hub)
	driveObserver.Subscribe(orchestratorevents.TopicOrchestratorDriveRuntime, module.handleRuntimeDrive)
	t.Cleanup(func() { driveObserver.Unsubscribe(orchestratorevents.TopicOrchestratorDriveRuntime) })

	if injectCompileCASConflict {
		if _, err := DriveRuntime(ctx, hub, orchestratorevents.DriveRuntimeCommand{WorkspaceID: "ws-v2", RunID: "run-v2"}); !errors.Is(err, common.ErrConflict) {
			t.Fatalf("expected DriveRuntime to propagate CAS conflict without falling back to LLM, got err=%v", err)
		}
		if validationLLMCalls.Load() != 0 {
			t.Fatalf("CAS conflict during deterministic compile fell through to LLM need_validation (%d calls)", validationLLMCalls.Load())
		}
	}

	completed, err := DriveRuntime(ctx, hub, orchestratorevents.DriveRuntimeCommand{WorkspaceID: "ws-v2", RunID: "run-v2"})
	if err != nil || completed.State != runtimecontract.ConvergenceStateComplete || completed.Terminal == nil {
		t.Fatalf("drive completion=%+v terminal=%+v err=%v", completed, completed.Terminal, err)
	}
	persisted, err := runs.GetByWorkspaceID(ctx, "ws-v2", "run-v2")
	if err != nil || persisted.RuntimeState == nil {
		t.Fatalf("persisted run=%+v err=%v", persisted, err)
	}
	state := persisted.RuntimeState

	wantValidationLLMCalls := int64(0)
	if ambiguousMultiTarget {
		wantValidationLLMCalls = 1
	}
	if validationLLMCalls.Load() != wantValidationLLMCalls {
		t.Fatalf("need_validation LLM calls=%d, want %d (ambiguous=%t)", validationLLMCalls.Load(), wantValidationLLMCalls, ambiguousMultiTarget)
	}
	if assessmentLLMCalls.Load() != 0 {
		t.Fatalf("expected 0 need_assessment LLM calls for clean managed validation proof, got %d", assessmentLLMCalls.Load())
	}
	compiledAssessments := 0
	for _, attempt := range state.CandidateAttempts {
		if attempt.State == runtimecontract.RuntimeCandidateAttemptStateAccepted && attempt.CompiledAssessment != nil &&
			attempt.CompiledAssessment.Rule == runtimecontract.RuntimeDeterministicAssessmentRuleOwnerProofSatisfied {
			compiledAssessments++
		}
	}
	if compiledAssessments != 1 {
		t.Fatalf("accepted compiled assessment attempts=%d, want 1", compiledAssessments)
	}

	validationReceipts := 0
	for _, receipt := range state.OperationReceipts {
		if receipt.Evidence.Validation != nil && receipt.Outcome == runtimecontract.RuntimeOperationOutcomeAccepted {
			validationReceipts++
		}
	}
	if validationReceipts != 1 {
		t.Fatalf("expected 1 accepted real Shell validation receipt, got %d", validationReceipts)
	}
	compiledAttempts := 0
	for _, attempt := range state.CandidateAttempts {
		if attempt.State == runtimecontract.RuntimeCandidateAttemptStateAccepted && attempt.CompiledValidation != nil {
			compiledAttempts++
		}
	}
	wantCompiled := 1
	if ambiguousMultiTarget {
		wantCompiled = 0
	}
	if compiledAttempts != wantCompiled {
		t.Fatalf("accepted compiled validation attempts=%d, want %d", compiledAttempts, wantCompiled)
	}
}

func TestDriveRuntimeDeterministicValidationSkipsLLMAndExecutesRealShell(t *testing.T) {
	runDeterministicValidationDriveScenario(t, false, false)
}

func TestDriveRuntimeDeterministicValidationCASConflictPropagatesWithoutCallingLLM(t *testing.T) {
	runDeterministicValidationDriveScenario(t, false, true)
}

func TestDriveRuntimeDeterministicValidationFallsBackToLLMOnAmbiguousTargets(t *testing.T) {
	runDeterministicValidationDriveScenario(t, true, false)
}

func TestDriveRuntimeMultiFileValidationInputReviewReusesConsistentHistory(t *testing.T) {
	bootstrap := runtimeBootstrap()
	bootstrap.Definition.CapabilityContract = []string{runtimecontract.RuntimeBlockKindManagedValidationSession}
	bootstrap.Activation.EvidencePolicies = []runtimecontract.RuntimeEvidencePolicy{runtimeTestNativeGoValidationPolicy("multi-file-review")}
	coverageItems := []runtimecontract.RuntimeCoverageItem{
		{ID: "cwi-1", SliceID: "slice-1", SourceScope: "dodItem", SourceID: "dod-1", TargetText: "check first behavior", Order: 1},
		{ID: "cwi-2", SliceID: "slice-2", SourceScope: "dodItem", SourceID: "dod-2", TargetText: "check second behavior", Order: 2},
	}
	bootstrap.Slices = []runtimecontract.RuntimeAcceptanceSlice{
		{ID: "slice-1", CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-1"}, RequiredEvidenceKinds: []string{runtimecontract.EvidenceKindValidation}},
		{ID: "slice-2", CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-2"}, RequiredEvidenceKinds: []string{runtimecontract.EvidenceKindValidation}},
	}
	bootstrap.DefinitionFocuses = []runtimecontract.RuntimeDefinitionFocus{
		{
			ID: "focus-1", SliceID: "slice-1", AssessmentScope: "dodItem", AssessmentID: "dod-1", AssessmentText: "check first behavior",
			CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-1"}, RequiredEvidenceKinds: []string{runtimecontract.EvidenceKindValidation},
			AcceptedStepKinds: []string{runtimecontract.RuntimeBlockKindManagedValidationSession}, EvidenceDeclarationRef: "definition/dodItem/dod-1",
			ValidationRecipeID: "multi-file-review", RequiredCheckRefs: []string{"check/multi-1"}, RequireAssessment: true,
		},
		{
			ID: "focus-2", SliceID: "slice-2", AssessmentScope: "dodItem", AssessmentID: "dod-2", AssessmentText: "check second behavior",
			CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-2"}, RequiredEvidenceKinds: []string{runtimecontract.EvidenceKindValidation},
			AcceptedStepKinds: []string{runtimecontract.RuntimeBlockKindManagedValidationSession}, EvidenceDeclarationRef: "definition/dodItem/dod-2",
			ValidationRecipeID: "multi-file-review", RequiredCheckRefs: []string{"check/multi-2"}, RequireAssessment: true,
		},
	}
	seed, err := runtimecontract.CompileRuntimeDefinitionSeed(bootstrap.Definition, bootstrap.Activation, coverageItems, bootstrap.Slices)
	if err != nil {
		t.Fatal(err)
	}
	requirements, err := runtimecontract.CompileRuntimeValidationProofRequirements(bootstrap.Definition.Revision, coverageItems, bootstrap.DefinitionFocuses)
	if err != nil || len(requirements) != 2 {
		t.Fatalf("compile validation requirements: len=%d err=%v", len(requirements), err)
	}
	fileA := runtimecontract.RuntimeValidationInputReviewFile{
		TargetRef: "a_test.go", Content: "package main\nfunc TestA() {}\n", ContentHash: runtimecontract.RuntimeValidationInputContentHash("package main\nfunc TestA() {}\n"),
	}
	fileB := runtimecontract.RuntimeValidationInputReviewFile{
		TargetRef: "b_test.go", Content: "package main\nfunc TestB() {}\n", ContentHash: runtimecontract.RuntimeValidationInputContentHash("package main\nfunc TestB() {}\n"),
	}
	bindings := make([]runtimecontract.RuntimeValidationProofRequirementBinding, 0, len(requirements))
	allCheckRefs := make([]string, 0, len(requirements))
	for reqIdx, req := range requirements {
		attestations := make([]runtimecontract.RuntimeValidationCheckAttestationBinding, 0, len(req.RequiredCheckRefs))
		for idx, cr := range req.RequiredCheckRefs {
			attestations = append(attestations, runtimecontract.RuntimeValidationCheckAttestationBinding{
				RequiredCheckRef: cr, ObservationProtocolRef: "test/protocol", NativeCheckRef: fmt.Sprintf("TestNative_%d_%d", reqIdx, idx),
			})
		}
		binding, err := runtimecontract.RuntimeValidationProofRequirementBindingForRecipe(req, "multi-file-review", attestations...)
		if err != nil {
			t.Fatal(err)
		}
		binding.InputReview = &runtimecontract.RuntimeValidationInputReviewSubject{
			ProtocolRef: runtimecontract.RuntimeValidationInputReviewProtocol,
			Files:       []runtimecontract.RuntimeValidationInputReviewFile{fileA, fileB},
		}
		binding.InputReview.Hash = runtimecontract.StableRuntimeValidationInputReviewSubjectHash(*binding.InputReview, binding)
		bindings = append(bindings, binding)
		allCheckRefs = append(allCheckRefs, req.RequiredCheckRefs...)
	}
	catalog := runtimecontract.RuntimeOperationAdmissibility{
		PrerequisiteID:       "shell-multi-file-catalog",
		OwnerModuleID:        runtimecontract.RuntimeModuleShell,
		OperationKinds:       []string{runtimecontract.RuntimeBlockKindManagedValidationSession},
		TargetRefs:           []string{"main.go", "a_test.go", "b_test.go"},
		SelectorRefs:         []string{"workspace-validation-target"},
		ObservedRevision:     "shell-rev-multi",
		ValidationRecipes:    []runtimecontract.RuntimeValidationRecipe{{ID: "multi-file-review", AdapterRef: "shell/review", Command: "go", Args: []string{"test", "./..."}, InputReviewProtocolRef: runtimecontract.RuntimeValidationInputReviewProtocol}},
		ValidationRecipeRefs: []string{"multi-file-review"},
		ValidationSurfaces: []runtimecontract.RuntimeValidationSurface{{
			ID: "multi-file-review", OwnerModuleID: runtimecontract.RuntimeModuleShell, OperationKind: runtimecontract.RuntimeBlockKindManagedValidationSession,
			Readiness: runtimecontract.RuntimeValidationSurfaceReady, InputSchemaHash: "schema-multi", InputBindingRef: "input-multi",
			CheckRefs: allCheckRefs, ProofApplicability: runtimecontract.RuntimeValidationProofDirect, ProofRequirementBindings: bindings,
			EffectScope: runtimecontract.RuntimeEffectEphemeralSession, IdempotencyClass: runtimecontract.RuntimeOperationIdempotencyAtMostOnce,
		}},
		OperationPolicies: []runtimecontract.RuntimeOperationPolicyFact{{
			ID: "policy-multi", OwnerModuleID: runtimecontract.RuntimeModuleShell, OperationKind: runtimecontract.RuntimeBlockKindManagedValidationSession,
			EffectScope: runtimecontract.RuntimeEffectEphemeralSession, IdempotencyClass: runtimecontract.RuntimeOperationIdempotencyAtMostOnce,
		}},
		AcquisitionBinding: "acq-multi",
	}
	catalog.SnapshotID = runtimecontract.StableRuntimeOperationAdmissibilitySnapshotID(catalog)

	manifest, err := runtimecontract.CompileRuntimeSemanticPlanManifest("ws-multi", "run-multi", bootstrap.Definition, seed, bootstrap.DefinitionFocuses, bootstrap.Activation.ExecutionContract, []runtimecontract.RuntimeOperationAdmissibility{catalog})
	if err != nil {
		t.Fatal(err)
	}

	orderDoc := runtimecontract.RuntimeSemanticPlanDocument{
		SchemaVersion: runtimecontract.RuntimeSemanticPlanDocumentSchemaCurrent, ManifestHash: manifest.Hash, DefinitionSeedHash: manifest.DefinitionSeedHash,
		PlanStep: runtimecontract.RuntimeSemanticPlanStepCoverageOrder, CoverageOrder: []common.CoverageWorkItemID{"cwi-1"},
	}
	batch1 := runtimecontract.RuntimeSemanticPlanBatch{
		BatchID: "batch-1", ManifestHash: manifest.Hash, DefinitionSeedHash: manifest.DefinitionSeedHash,
		CoverageOrderHash: runtimecontract.StableRuntimeSemanticPlanCoverageOrderHash(orderDoc), Sequence: 0,
		CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-1"}, RequestLogicalID: "req-1",
		State: runtimecontract.RuntimeSemanticPlanBatchRequesting,
	}.Normalized()

	// First round has NO prior consistent ValidationInputReview history: must call proof_batch LLM.
	if _, _, ok := runtimecontract.CompileRuntimeSingletonProofBatchWithHistory(manifest, batch1, nil); ok {
		t.Fatal("first-time ValidationInputReview must not be skipped before LLM review exists")
	}

	// Simulate committed first-time LLM consistent ValidationInputReview in multi-file workspace.
	review := &runtimecontract.RuntimeValidationInputReview{SubjectHash: bindings[0].InputReview.Hash}
	for _, cr := range bindings[0].RequiredCheckRefs {
		review.Checks = append(review.Checks, runtimecontract.RuntimeValidationInputCheckReview{
			RequiredCheckRef: cr, Conclusion: runtimecontract.RuntimeValidationInputConsistent,
			Reason:          "Multi-file workspace inputs retain original criterion.",
			InputTargetRefs: []string{"a_test.go", "b_test.go"},
			Obligations: []runtimecontract.RuntimeValidationInputObligationReview{{
				CriterionText: "check first behavior", Finding: runtimecontract.RuntimeValidationInputCovered,
				Reason: "Covered across test files.", InputTargetRefs: []string{"a_test.go", "b_test.go"},
			}},
		})
	}
	prop1 := runtimecontract.RuntimeSemanticProofProposal{
		CoverageWorkItemID: "cwi-1", OwnerModuleID: runtimecontract.RuntimeModuleShell, OperationKind: runtimecontract.RuntimeBlockKindManagedValidationSession,
		Target:                runtimecontract.RuntimeOperationTargetAuthorization{Policy: runtimecontract.RuntimeOperationTargetPolicyExistingOwnerScope, OwnerSelectorRefs: []string{"workspace-validation-target"}},
		RequiredEvidenceKinds: []string{runtimecontract.EvidenceKindValidation}, RequiredEffectScopes: []runtimecontract.RuntimeEffectScope{runtimecontract.RuntimeEffectEphemeralSession},
		ValidationRecipeID: "multi-file-review", DeclarationRef: manifest.ProofObligations[0].DeclarationRef,
		ValidationInputReview: review,
	}
	doc1 := runtimecontract.RuntimeSemanticPlanDocument{
		SchemaVersion: runtimecontract.RuntimeSemanticPlanDocumentSchemaCurrent, ManifestHash: manifest.Hash, DefinitionSeedHash: manifest.DefinitionSeedHash,
		PlanStep: runtimecontract.RuntimeSemanticPlanStepProofBatch, BatchID: "batch-1", BatchSequence: 0,
		BatchCoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-1"}, Proposals: []runtimecontract.RuntimeSemanticProofProposal{prop1},
	}.Normalized()
	batch1.DocumentHash = runtimecontract.StableRuntimeSemanticPlanDocumentHash(doc1)
	batch1.State = runtimecontract.RuntimeSemanticPlanBatchAccepted
	batch1.Hash = runtimecontract.StableRuntimeSemanticPlanBatchHash(batch1)
	gen1 := runtimecontract.RuntimeSemanticPlanningGeneration{
		RetiredAtStateRevision: 10,
		Reason:                 runtimecontract.RuntimeSemanticPlanningRetirementCWIReopened,
		ReopenedCoverageIDs:    []common.CoverageWorkItemID{"cwi-1"},
		Snapshot: runtimecontract.RuntimeSemanticPlanningLedger{
			SchemaVersion:         runtimecontract.RuntimeSemanticPlanningLedgerSchemaCurrent,
			DefinitionSeedHash:    manifest.DefinitionSeedHash,
			Phase:                 runtimecontract.RuntimeSemanticPlanningFeasibilityRequired,
			Manifest:              &manifest,
			LogicalRequestID:      "req-1",
			CoverageOrderDocument: &orderDoc,
			Document:              &orderDoc,
			DocumentHash:          runtimecontract.StableRuntimeSemanticPlanDocumentHash(orderDoc),
			Batches:               []runtimecontract.RuntimeSemanticPlanBatch{batch1},
			BatchDocuments:        []runtimecontract.RuntimeSemanticPlanDocument{doc1},
		},
	}

	// Repeat round for the same CWI in a later generation with multi-file selector compiles deterministically with 0 LLM proof_batch calls.
	manifest2 := manifest.Clone()
	manifest2.OwnerCatalogs[0].ObservedRevision = "shell-rev-multi-2"
	manifest2.OwnerCatalogs[0].SnapshotID = runtimecontract.StableRuntimeOperationAdmissibilitySnapshotID(manifest2.OwnerCatalogs[0])
	manifest2.Hash = runtimecontract.StableRuntimeSemanticPlanManifestHash(manifest2)
	orderDoc2 := orderDoc.Clone()
	orderDoc2.ManifestHash = manifest2.Hash
	batch2 := runtimecontract.RuntimeSemanticPlanBatch{
		BatchID: "batch-2", ManifestHash: manifest2.Hash, DefinitionSeedHash: manifest2.DefinitionSeedHash,
		CoverageOrderHash: runtimecontract.StableRuntimeSemanticPlanCoverageOrderHash(orderDoc2), Sequence: 0,
		CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-1"}, RequestLogicalID: "req-2",
		State: runtimecontract.RuntimeSemanticPlanBatchRequesting,
	}.Normalized()
	compiledDoc, compiledBatch, ok := runtimecontract.CompileRuntimeSingletonProofBatchWithHistory(manifest2, batch2, []runtimecontract.RuntimeSemanticPlanningGeneration{gen1})
	if !ok || len(compiledDoc.Proposals) != 1 || compiledBatch == nil {
		t.Fatalf("expected deterministic reuse of selector target in multi-file workspace, ok=%t doc=%+v compiled=%+v", ok, compiledDoc, compiledBatch)
	}
	gotReview := compiledDoc.Proposals[0].ValidationInputReview
	if gotReview == nil || len(gotReview.Checks) == 0 || !strings.Contains(strings.Join(gotReview.Checks[0].InputTargetRefs, ","), "b_test.go") {
		t.Fatalf("reused multi-file ValidationInputReview lost InputTargetRefs: %+v", gotReview)
	}
}

func TestDriveRuntimeReopenedRegressionValidationReusesTargetWithoutProofBatchOrValidationLLM(t *testing.T) {
	ctx := context.Background()
	hub := magicevent.NewHub(32)
	t.Cleanup(func() { hub.Terminate(ctx) })
	root := t.TempDir()
	deliverable, internalDir := filepath.Join(root, "workspace"), filepath.Join(root, "internal")
	if err := os.MkdirAll(deliverable, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(internalDir, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, content := range map[string]string{
		"go.mod": "module example.com/workorch-reopen-val\n\ngo 1.26\n",
		"main.go": `package main

func Value() int { return 42 }
func Helper() int { return 1 }
`,
		"a_test.go": `package main

import "testing"

func TestA(t *testing.T) {
	if Value() != 42 {
		t.Fatalf("unexpected value A")
	}
}
`,
		"b_test.go": `package main

import "testing"

func TestB(t *testing.T) {
	if Value() != 42 {
		t.Fatalf("unexpected value B")
	}
}
`,
	} {
		if err := os.WriteFile(filepath.Join(deliverable, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	bootstrap := runtimeGroundedTargetSequenceBootstrap()
	bootstrap.Definition.CapabilityContract = []string{
		runtimecontract.StepKindFileRead,
		runtimecontract.StepKindFileEdit,
		runtimecontract.RuntimeBlockKindManagedValidationSession,
	}
	bootstrap.Slices = []runtimecontract.RuntimeAcceptanceSlice{
		{ID: "slice-v1", CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-v1"}, RequiredEvidenceKinds: []string{runtimecontract.EvidenceKindValidation}},
		{ID: "slice-edit", CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-edit"}, RequiredEvidenceKinds: []string{runtimecontract.EvidenceKindStateChange}},
	}
	bootstrap.CoverageItems = []runtimecontract.RuntimeCoverageItem{
		{ID: "cwi-v1", SliceID: "slice-v1", SourceScope: "dodItem", SourceID: "dod-v1", TargetText: "validate TestA", Order: 1},
		{
			ID: "cwi-edit", SliceID: "slice-edit", SourceScope: "dodItem", SourceID: "dod-edit", TargetText: "update helper", Order: 2,
			ReopenDependencies: []runtimecontract.RuntimeCoverageReopenDependency{{
				CoverageWorkItemID:   "cwi-v1",
				TriggerEvidenceKinds: []string{runtimecontract.EvidenceKindStateChange},
			}},
		},
	}
	bootstrap.DefinitionFocuses = []runtimecontract.RuntimeDefinitionFocus{
		{
			ID: "focus-v1", SliceID: "slice-v1", AssessmentScope: "dodItem", AssessmentID: "dod-v1", AssessmentText: "validate TestA",
			CoverageWorkItemIDs:   []common.CoverageWorkItemID{"cwi-v1"},
			RequiredEvidenceKinds: []string{runtimecontract.EvidenceKindValidation},
			AcceptedStepKinds:     []string{runtimecontract.RuntimeBlockKindManagedValidationSession},
			TargetSelectorRef:     "workspace-validation-target", TargetSelectorOwnerRef: runtimecontract.RuntimeModuleShell, TargetSelectorSubjectRef: "workspace_deliverable",
			RequireAssessment: true,
		},
		{
			ID: "focus-edit", SliceID: "slice-edit", AssessmentScope: "dodItem", AssessmentID: "dod-edit", AssessmentText: "update helper",
			CoverageWorkItemIDs:   []common.CoverageWorkItemID{"cwi-edit"},
			RequiredEvidenceKinds: []string{runtimecontract.EvidenceKindStateChange},
			AcceptedStepKinds:     []string{runtimecontract.StepKindFileEdit},
			TargetRole:            "deliverable", TargetDiscoverySources: []string{runtimecontract.RuntimeValidationDiscoverySourceWorkspaceManifest},
			TargetSelectorRef: "file/workspace_deliverable", TargetSelectorOwnerRef: runtimecontract.RuntimeModuleFile, TargetSelectorSubjectRef: "deliverable",
			RequireTargetGrounding: true, RequireAssessment: true,
		},
	}
	bootstrap.Requirements = []runtimecontract.RuntimeRequirement{
		{Kind: runtimecontract.PrerequisiteKindProviderCeiling, OwnerModuleID: runtimecontract.RuntimeModuleLLM, MinimumBytes: 64 * 1024, Reason: "semantic planning provider ceiling"},
		{Kind: runtimecontract.PrerequisiteKindCapability, OwnerModuleID: runtimecontract.RuntimeModuleFile, CapabilityClass: runtimecontract.RuntimeCapabilityClassStateChange, RequiredCapabilities: []string{runtimecontract.StepKindFileEdit}},
		{Kind: runtimecontract.PrerequisiteKindCapability, OwnerModuleID: runtimecontract.RuntimeModuleShell, CapabilityClass: runtimecontract.RuntimeCapabilityClassValidation, RequiredCapabilities: []string{runtimecontract.RuntimeBlockKindManagedValidationSession}},
		{Kind: runtimecontract.PrerequisiteKindOperationAdmissibility, OwnerModuleID: runtimecontract.RuntimeModuleFile, RequiredCapabilities: []string{runtimecontract.StepKindFileRead, runtimecontract.StepKindFileEdit}, Reason: "File inventory"},
		{Kind: runtimecontract.PrerequisiteKindOperationAdmissibility, OwnerModuleID: runtimecontract.RuntimeModuleShell, RequiredCapabilities: []string{runtimecontract.RuntimeBlockKindManagedValidationSession}, Reason: "Shell inventory"},
	}
	runtimeTestDeclareExactManagedValidationOwnerFact(&bootstrap, "cwi-v1", "grounded-target-validation", false)
	bootstrap = runtimeTestBootstrapWithBindings(bootstrap)
	runtimeTestPrepareNativeValidationThroughOwners(t, bootstrap, deliverable)

	runs := filerepository.NewRunRepository(filepath.Join(root, "runs.json"))
	workspaces := filerepository.NewWorkspaceRepository(filepath.Join(root, "workspaces.json"))
	results := filerepository.NewResultRepository(filepath.Join(root, "results.json"))
	if err := runs.Create(ctx, &runmodel.Run{
		ID: "run-reopen", WorkspaceID: "ws-reopen", GoalID: bootstrap.Definition.GoalID, DoDID: bootstrap.Definition.DoDID,
		DefinitionRevision: bootstrap.Definition.Revision, RuntimeBootstrap: &bootstrap,
		ReconciliationScope: runtimecontract.RuntimeCWIReconciliationScopeCurrentRun, State: common.RunStateActive,
	}); err != nil {
		t.Fatal(err)
	}
	if err := workspaces.Create(ctx, runtimeWorkspaceForPersistedRunTest(t, ctx, runs, "ws-reopen", "run-reopen", deliverable, internalDir)); err != nil {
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
	resultOwner := resultmodule.New()
	if err := resultOwner.Configure(resultbiz.Dependencies{OwnerRepositories: testResultOwnerRepositories(results, memory.NewArtifactRepository()), EventHub: hub}); err != nil {
		t.Fatal(err)
	}
	if err := resultOwner.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = resultOwner.Stop(ctx) })
	fileOwner := filemodule.New()
	if err := fileOwner.Configure(filebiz.Dependencies{EventHub: hub}); err != nil {
		t.Fatal(err)
	}
	if err := fileOwner.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = fileOwner.Stop(ctx) })
	startRuntimeManagedValidationTestOwner(t, hub)
	startRuntimeReceiptTestOwner(t, hub)
	startRuntimeProviderCeilingTestOwner(t, hub)

	var proofBatchLLMCallsForVal atomic.Int64
	var validationLLMCalls, assessmentLLMCalls atomic.Int64
	llmObserver := magicevent.NewSimpleObserver(runtimecontract.RuntimeModuleLLM, hub)
	llmObserver.Subscribe(llmevents.TopicRequestRuntimeCandidate, func(event magicevent.Event, result magicevent.Result) {
		command := event.Data().(llmevents.RequestRuntimeCandidateCommand)
		if command.DocumentKind == runtimecontract.RuntimeProviderDocumentSemanticPlan {
			doc := runtimecontract.RuntimeSemanticPlanDocument{
				SchemaVersion:      runtimecontract.RuntimeSemanticPlanDocumentSchemaCurrent,
				ManifestHash:       command.SemanticManifest.Hash,
				DefinitionSeedHash: command.SemanticManifest.DefinitionSeedHash,
				PlanStep:           command.SemanticContext.PlanStep,
			}
			if command.SemanticContext.PlanStep == runtimecontract.RuntimeSemanticPlanStepCoverageOrder {
				doc.CoverageOrder = []common.CoverageWorkItemID{"cwi-v1", "cwi-edit"}
			} else {
				var proposals []runtimecontract.RuntimeSemanticProofProposal
				for _, id := range command.SemanticContext.BatchCoverageWorkItemIDs {
					var declRef string
					for _, ob := range command.SemanticManifest.ProofObligations {
						if ob.CoverageWorkItemID == id {
							declRef = ob.DeclarationRef
						}
					}
					if id == "cwi-v1" {
						proofBatchLLMCallsForVal.Add(1)
						proposals = append(proposals, runtimecontract.RuntimeSemanticProofProposal{
							CoverageWorkItemID:    "cwi-v1",
							OwnerModuleID:         runtimecontract.RuntimeModuleShell,
							OperationKind:         runtimecontract.RuntimeBlockKindManagedValidationSession,
							Target:                runtimecontract.RuntimeOperationTargetAuthorization{Policy: runtimecontract.RuntimeOperationTargetPolicyExistingOwnerScope, OwnerScopeTargetRefs: []string{"a_test.go"}},
							RequiredEvidenceKinds: []string{runtimecontract.EvidenceKindValidation},
							RequiredEffectScopes:  []runtimecontract.RuntimeEffectScope{runtimecontract.RuntimeEffectEphemeralSession},
							ValidationRecipeID:    "grounded-target-validation",
							DeclarationRef:        declRef,
						})
					} else {
						proposals = append(proposals, runtimecontract.RuntimeSemanticProofProposal{
							CoverageWorkItemID:    "cwi-edit",
							OwnerModuleID:         runtimecontract.RuntimeModuleFile,
							OperationKind:         runtimecontract.StepKindFileEdit,
							Target:                runtimecontract.RuntimeOperationTargetAuthorization{Policy: runtimecontract.RuntimeOperationTargetPolicyExactTarget, ExactTargetRefs: []string{"main.go"}},
							RequiredEvidenceKinds: []string{runtimecontract.EvidenceKindStateChange},
							RequiredEffectScopes:  []runtimecontract.RuntimeEffectScope{runtimecontract.RuntimeEffectWorkspaceDurable},
							DeclarationRef:        declRef,
						})
					}
				}
				doc.BatchID = command.SemanticContext.BatchID
				doc.BatchSequence = command.SemanticContext.BatchSequence
				doc.BatchCoverageWorkItemIDs = command.SemanticContext.BatchCoverageWorkItemIDs
				doc.Proposals = proposals
			}
			payload, err := runtimecontract.EncodeRuntimeSemanticPlanPayloadWithManifest(command.SemanticManifest, doc)
			if err != nil {
				t.Fatal(err)
			}
			result.Set(runtimeProviderResultWithAuditForTest(command, llmevents.RequestRuntimeCandidateResult{
				DocumentKind: command.DocumentKind, RequestIdentity: command.RequestIdentity,
				ExpectedDocumentHash: runtimeExpectedDocumentHash(command.ExpectedDocument),
				DocumentOutcome:      runtimeCompleteDocumentOutcome(command.ExpectedDocument, payload),
			}), nil)
			return
		}
		switch command.Decision.State {
		case runtimecontract.ConvergenceStateNeedStateChange:
			oldText, newText := "Helper() int { return 1 }", "Helper() int { return 2 }"
			result.Set(runtimeCandidateResultForTest(t, command, runtimecontract.RuntimeCandidate{
				StateChange: &runtimecontract.StateChangeCandidate{Operations: []runtimecontract.StateChangingOperation{{Operation: runtimecontract.RuntimeOperation{
					ID: "edit-helper", Kind: runtimecontract.StepKindFileEdit,
					BindingRefs: []string{command.Decision.Focus.CoverageEvidenceBindings[0].ID},
					TargetRefs:  []string{"main.go"},
					Parameters:  []runtimecontract.OperationParameter{{Name: "oldText", String: &oldText}, {Name: "newText", String: &newText}},
				}}}},
			}), nil)
		case runtimecontract.ConvergenceStateNeedValidation:
			validationLLMCalls.Add(1)
			result.Set(runtimeCandidateResultForTest(t, command, runtimeManagedShellValidationCandidate("validate-reopen", "cwi-v1", "a_test.go", "grounded-target-validation")), nil)
		case runtimecontract.ConvergenceStateNeedAssessment:
			assessmentLLMCalls.Add(1)
			cwi := command.Decision.Focus.CoverageWorkItemIDs[0]
			refs := make([]string, 0, len(command.CandidateContext.Evidence.Accepted))
			for _, evidence := range command.CandidateContext.Evidence.Accepted {
				refs = append(refs, string(evidence.ID))
			}
			result.Set(runtimeCandidateResultForTest(t, command, runtimecontract.RuntimeCandidate{
				Assessment: &runtimecontract.AssessmentCandidate{
					FocusID: command.Decision.Focus.ID, CoverageWorkItemIDs: []common.CoverageWorkItemID{cwi},
					Disposition: runtimecontract.AssessmentDispositionSatisfied, Summary: "satisfied",
					Items:        []runtimecontract.RuntimeAssessmentItemFact{{CoverageWorkItemID: cwi, Satisfied: true, EvidenceRefs: refs}},
					EvidenceRefs: refs,
				},
			}), nil)
		default:
			t.Errorf("unexpected candidate state %s", command.Decision.State)
		}
	})
	t.Cleanup(func() { llmObserver.Unsubscribe(llmevents.TopicRequestRuntimeCandidate) })

	module := newRuntimeGroundedTargetSequenceModule(t, hub, runtimeStateRepository{hub: hub})
	driveObserver := magicevent.NewSimpleObserver(ModuleID, hub)
	driveObserver.Subscribe(orchestratorevents.TopicOrchestratorDriveRuntime, module.handleRuntimeDrive)
	t.Cleanup(func() { driveObserver.Unsubscribe(orchestratorevents.TopicOrchestratorDriveRuntime) })

	completed, err := DriveRuntime(ctx, hub, orchestratorevents.DriveRuntimeCommand{WorkspaceID: "ws-reopen", RunID: "run-reopen"})
	if err != nil || completed.State != runtimecontract.ConvergenceStateComplete || completed.Terminal == nil {
		t.Fatalf("drive completion=%+v terminal=%+v err=%v", completed, completed.Terminal, err)
	}
	if proofBatchLLMCallsForVal.Load() != 1 {
		t.Fatalf("expected cwi-v1 proof_batch LLM to run only on 1st round and reuse target on reopen, got %d calls", proofBatchLLMCallsForVal.Load())
	}
	if validationLLMCalls.Load() != 0 {
		t.Fatalf("expected 0 need_validation LLM calls across both initial and reopened runs, got %d", validationLLMCalls.Load())
	}
	if assessmentLLMCalls.Load() != 1 {
		t.Fatalf("expected 1 need_assessment LLM call (cwi-edit state_change) with 0 LLM calls on clean managed-validation cwi-v1 (initial + reopened), got %d", assessmentLLMCalls.Load())
	}

	persisted, err := runs.GetByWorkspaceID(ctx, "ws-reopen", "run-reopen")
	if err != nil || persisted.RuntimeState == nil {
		t.Fatalf("persisted run=%+v err=%v", persisted, err)
	}
	state := persisted.RuntimeState
	reusedTargetCompiled := 0
	for _, batch := range state.SemanticPlanning.CompiledProofBatches {
		if batch.Rule == runtimecontract.RuntimeSemanticCompiledProofBatchRuleSingletonUniqueDirectValidationSurfaceReusedTarget {
			reusedTargetCompiled++
		}
	}
	if reusedTargetCompiled != 1 {
		t.Fatalf("expected 1 reused-target compiled proof batch on reopened generation, got %d (%+v)", reusedTargetCompiled, state.SemanticPlanning.CompiledProofBatches)
	}
	compiledAssessments := 0
	for _, attempt := range state.CandidateAttempts {
		if attempt.State == runtimecontract.RuntimeCandidateAttemptStateAccepted && attempt.CompiledAssessment != nil {
			compiledAssessments++
		}
	}
	if compiledAssessments != 2 {
		t.Fatalf("expected 2 accepted CompiledAssessment attempts on clean managed-validation cwi-v1 (initial + reopened), got %d", compiledAssessments)
	}
	validationReceipts := 0
	for _, receipt := range state.OperationReceipts {
		if receipt.Evidence.Validation != nil && receipt.Outcome == runtimecontract.RuntimeOperationOutcomeAccepted {
			validationReceipts++
		}
	}
	if validationReceipts != 2 {
		t.Fatalf("expected 2 real Shell validation receipts (initial + reopened), got %d", validationReceipts)
	}
}
