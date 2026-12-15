package orchestrator

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	fileevents "github.com/muidea/workorch/internal/modules/blocks/file/pkg/events"
	llmevents "github.com/muidea/workorch/internal/modules/blocks/llm/pkg/events"
	shellevents "github.com/muidea/workorch/internal/modules/blocks/shell/pkg/events"
	workspaceevents "github.com/muidea/workorch/internal/modules/kernel/workspace/pkg/events"

	magicevent "github.com/muidea/magicCommon/event"
	"github.com/muidea/workorch/internal/modules/kernel/orchestrator/biz/internal/requestcontent"
	"github.com/muidea/workorch/internal/modules/kernel/orchestrator/biz/internal/semanticplan"
	runtime "github.com/muidea/workorch/internal/modules/kernel/orchestrator/biz/runtime"
	"github.com/muidea/workorch/internal/pkg/common"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

type countingRuntimeSemanticDriveRepository struct {
	delegate *runtimeDriveRepository
	saves    int
}

func (r *countingRuntimeSemanticDriveRepository) Load(ctx context.Context, workspaceID common.WorkspaceID, runID common.RunID) (runtime.RuntimeAggregate, error) {
	return r.delegate.Load(ctx, workspaceID, runID)
}

func (r *countingRuntimeSemanticDriveRepository) Save(ctx context.Context, aggregate runtime.RuntimeAggregate, expectedRevision uint64) error {
	if err := r.delegate.Save(ctx, aggregate, expectedRevision); err != nil {
		return err
	}
	r.saves++
	return nil
}

func TestRuntimeSemanticPrerequisitePathUsesCapabilityStateBeforeAdmissibility(t *testing.T) {
	pending := []runtimecontract.RuntimePrerequisite{
		{ID: "git-admissibility", Kind: runtimecontract.PrerequisiteKindOperationAdmissibility, OwnerModuleID: runtimecontract.RuntimeModuleGit},
		{ID: "git-state", Kind: runtimecontract.PrerequisiteKindCapabilityState, OwnerModuleID: runtimecontract.RuntimeModuleGit, CapabilityStateKind: "repository_state"},
	}
	if !runtimeSemanticPrerequisitesPending(pending) {
		t.Fatal("semantic prerequisite path did not recognize owner prerequisites")
	}
	ordered := runtimeOrderedPrerequisites(pending)
	if len(ordered) != 2 || ordered[0].Kind != runtimecontract.PrerequisiteKindCapabilityState || ordered[1].Kind != runtimecontract.PrerequisiteKindOperationAdmissibility {
		t.Fatalf("semantic prerequisite order = %+v, want capability state before admissibility", ordered)
	}
}

func TestSemanticOwnerFeasibilityTerminalCodeUsesTypedStatusOnly(t *testing.T) {
	if got := semanticOwnerFeasibilityTerminalCode(runtimecontract.RuntimeSemanticFeasibilityPrerequisiteRequired); got != "semantic_owner_prerequisite_required" {
		t.Fatalf("semantic prerequisite terminal code = %q", got)
	}
	if got := semanticOwnerFeasibilityTerminalCode(runtimecontract.RuntimeSemanticFeasibilityInfeasible); got != "semantic_owner_feasibility_infeasible" {
		t.Fatalf("semantic infeasible terminal code = %q", got)
	}
}

func TestRuntimeSemanticPrerequisitePathPublishesFileCatalogBeforeShellValidationInventory(t *testing.T) {
	pending := []runtimecontract.RuntimePrerequisite{
		{ID: "shell-admissibility", Kind: runtimecontract.PrerequisiteKindOperationAdmissibility, OwnerModuleID: runtimecontract.RuntimeModuleShell},
		{ID: "file-admissibility", Kind: runtimecontract.PrerequisiteKindOperationAdmissibility, OwnerModuleID: runtimecontract.RuntimeModuleFile},
		{ID: "file-manifest", Kind: runtimecontract.PrerequisiteKindManifest, OwnerModuleID: runtimecontract.RuntimeModuleFile},
	}
	ordered := runtimeOrderedPrerequisites(pending)
	if len(ordered) != 3 || ordered[0].Kind != runtimecontract.PrerequisiteKindManifest || ordered[1].OwnerModuleID != runtimecontract.RuntimeModuleFile || ordered[2].OwnerModuleID != runtimecontract.RuntimeModuleShell {
		t.Fatalf("semantic prerequisite order = %+v, want File manifest/catalog before Shell validation inventory", ordered)
	}
}

func TestRuntimeSemanticActiveFeasibilityDocumentUsesBoundedBatch(t *testing.T) {
	order := runtimecontract.RuntimeSemanticPlanDocument{
		PlanStep:      runtimecontract.RuntimeSemanticPlanStepCoverageOrder,
		CoverageOrder: []common.CoverageWorkItemID{"cwi-001"},
	}
	proof := runtimecontract.RuntimeSemanticPlanDocument{
		PlanStep:                 runtimecontract.RuntimeSemanticPlanStepProofBatch,
		BatchID:                  "batch-001",
		BatchCoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-001"},
		CoverageOrder:            []common.CoverageWorkItemID{"cwi-001"},
		Proposals: []runtimecontract.RuntimeSemanticProofProposal{{
			CoverageWorkItemID: "cwi-001",
		}},
	}
	document, found := runtimeSemanticActiveFeasibilityDocument(runtimecontract.RuntimeSemanticPlanningLedger{
		Document:       &order,
		ActiveBatchID:  proof.BatchID,
		BatchDocuments: []runtimecontract.RuntimeSemanticPlanDocument{proof},
	})
	if !found || document.PlanStep != runtimecontract.RuntimeSemanticPlanStepProofBatch || len(document.Proposals) != 1 || document.Proposals[0].CoverageWorkItemID != "cwi-001" {
		t.Fatalf("active feasibility document = %+v found=%t, want bounded proof batch", document, found)
	}
}

func TestRuntimeSemanticOrderAcceptedRetirementHandsRequiredPhaseBackToOuterDrive(t *testing.T) {
	ctx := context.Background()
	aggregate := runtimeAggregate(t, 1)
	const dependentID common.CoverageWorkItemID = "cwi-dependent"
	dependentFocus := aggregate.Facts.Focus.Normalized()
	dependentFocus.ID = "focus-dependent"
	dependentFocus.CoverageWorkItemIDs = []common.CoverageWorkItemID{dependentID}
	dependentFocus.CoverageEvidenceBindings = nil
	dependentFocus.AssessmentScope = "dodItem"
	dependentFocus.AssessmentID = "dod-dependent"
	dependentFocus.AssessmentText = "deliver dependent coverage"
	aggregate.Facts.RemainingFocuses = []runtimecontract.CoverageFocus{dependentFocus}
	aggregate.Facts.Coverage = append(aggregate.Facts.Coverage, runtimecontract.RuntimeCoverageItemFact{
		ID: dependentID, SliceID: dependentFocus.SliceID, SourceScope: "dodItem", SourceID: "dod-dependent",
		TargetText: "deliver dependent coverage", State: runtimecontract.RuntimeCoverageItemStateOpen,
		PrerequisiteCoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-v2"},
	})
	// Re-enter the test activation constructor so both CWI rows receive the
	// same canonical initialization as production before the first manifest is
	// sealed. The dependent is blocked and therefore absent from that manifest.
	aggregate.Facts.CWILedgerSchemaVersion = ""
	aggregate.SemanticPlanning = runtimecontract.RuntimeSemanticPlanningLedger{}
	aggregate = runtimeTestAggregateWithSemanticPlanning(t, aggregate)
	if aggregate.SemanticPlanning.Manifest == nil || len(aggregate.SemanticPlanning.Manifest.CoverageItems) != 1 ||
		aggregate.SemanticPlanning.Manifest.CoverageItems[0].ID != "cwi-v2" || len(aggregate.Facts.RemainingFocuses) != 1 {
		t.Fatalf("stale-order fixture did not seal only prerequisite CWI: ledger=%+v focuses=%+v", aggregate.SemanticPlanning, aggregate.Facts.RemainingFocuses)
	}

	sealedLedger := aggregate.SemanticPlanning.Clone()
	order := sealedLedger.CoverageOrderDocument.Clone()
	manifest := sealedLedger.Manifest.Clone()
	batchFeasibility := runtimecontract.RuntimeSemanticPlanBatchFeasibilityResult{
		BatchID: sealedLedger.Batches[0].BatchID, BatchHash: sealedLedger.Batches[0].Hash,
		DocumentHash:  sealedLedger.Batches[0].DocumentHash,
		Feasibilities: append([]runtimecontract.RuntimeSemanticProofFeasibility(nil), sealedLedger.Feasibilities...),
	}
	batchFeasibility.Hash = runtimecontract.StableRuntimeSemanticPlanBatchFeasibilityResultHash(batchFeasibility)
	orderLedger := runtimecontract.RuntimeSemanticPlanningLedger{
		SchemaVersion: sealedLedger.SchemaVersion, Phase: runtimecontract.RuntimeSemanticPlanningOrderAccepted,
		DefinitionSeedHash: sealedLedger.DefinitionSeedHash, Manifest: &manifest,
		StablePrefixHash: sealedLedger.StablePrefixHash, LogicalRequestID: "stale-order-request",
		CoverageOrderDocument: &order, Document: &order,
		DocumentHash:            runtimecontract.StableRuntimeSemanticPlanDocumentHash(order),
		Batches:                 append([]runtimecontract.RuntimeSemanticPlanBatch(nil), sealedLedger.Batches...),
		NextBatchSequence:       sealedLedger.NextBatchSequence,
		CompletedBatchIDs:       append([]string(nil), sealedLedger.CompletedBatchIDs...),
		BatchFeasibilityResults: []runtimecontract.RuntimeSemanticPlanBatchFeasibilityResult{batchFeasibility},
		BatchDocuments:          append([]runtimecontract.RuntimeSemanticPlanDocument(nil), sealedLedger.BatchDocuments...),
	}
	if err := orderLedger.Validate(); err != nil {
		t.Fatalf("stale-order ledger fixture: %v", err)
	}

	// Model the owner-local cut point immediately before EligibleFocusProjected:
	// the prerequisite binding is durably settled and the dependent is now the
	// unbound current focus, while the previously accepted order is still the
	// active semantic generation.
	settledFocus := aggregate.Facts.Focus.Normalized()
	dependentFocus = aggregate.Facts.RemainingFocuses[0].Normalized()
	dependentFocus.ID = "semantic-pending/" + string(dependentID)
	dependentFocus.CoverageEvidenceBindings = nil
	aggregate.Facts.Focus = dependentFocus
	aggregate.Facts.RemainingFocuses = nil
	aggregate.Facts.CompletedFocuses = append(aggregate.Facts.CompletedFocuses, settledFocus)
	for index := range aggregate.Facts.Coverage {
		item := &aggregate.Facts.Coverage[index]
		switch item.ID {
		case "cwi-v2":
			item.State = runtimecontract.RuntimeCoverageItemStateSatisfied
			item.CWIConvergenceState = runtimecontract.RuntimeCWIConvergenceStateSettled
		case dependentID:
			item.FocusID = dependentFocus.ID
			item.CWIConvergenceState = runtimecontract.RuntimeCWIConvergenceStatePlanning
		}
	}
	aggregate.SemanticPlanning = orderLedger
	facts, decision, err := runtime.ReduceRuntimeStateWithDirective(aggregate.Facts, nil, aggregate.CoverageProofLineage)
	if err != nil {
		t.Fatalf("reduce stale-order cut point: %v", err)
	}
	aggregate.Facts, aggregate.Decision = facts, decision
	if err := aggregate.Validate(); err != nil {
		t.Fatalf("stale-order cut point is invalid: %v", err)
	}

	repository := &runtimeDriveRepository{aggregate: aggregate}
	owner := newRuntimeTestOwner()
	if err := owner.ConfigureRuntimeRepository(repository); err != nil {
		t.Fatal(err)
	}
	hub := magicevent.NewHub(8)
	t.Cleanup(func() { hub.Terminate(ctx) })
	module := newTestBiz(owner, hub, nil)

	beforeRevision := aggregate.StateRevision
	retired, err := module.driveRuntimeSemanticOrderAccepted(ctx, aggregate, orderLedger)
	if err != nil {
		t.Fatal(err)
	}
	if retired.StateRevision != beforeRevision+1 || retired.SemanticPlanning.Phase != runtimecontract.RuntimeSemanticPlanningRequired ||
		retired.SemanticPlanning.Manifest != nil || len(retired.SemanticPlanning.History) != 1 ||
		retired.SemanticPlanning.History[0].Reason != runtimecontract.RuntimeSemanticPlanningRetirementEligibleClosureChanged ||
		len(retired.SemanticPlanning.History[0].ChangedCoverageIDs) != 1 || retired.SemanticPlanning.History[0].ChangedCoverageIDs[0] != dependentID {
		t.Fatalf("post-event semantic retirement was not handed to outer drive: %+v", retired.SemanticPlanning)
	}

	// A stale replay is rejected by the private event identity fence and cannot
	// append a second retirement or mutate the persisted revision.
	if _, err := module.driveRuntimeSemanticOrderAccepted(ctx, aggregate, orderLedger); err == nil || !strings.Contains(err.Error(), "stale") {
		t.Fatalf("stale semantic order replay error = %v", err)
	}
	persisted, err := repository.Load(ctx, aggregate.Facts.WorkspaceID, aggregate.Facts.RunID)
	if err != nil || persisted.StateRevision != retired.StateRevision || len(persisted.SemanticPlanning.History) != 1 {
		t.Fatalf("stale replay mutated retired generation: aggregate=%+v err=%v", persisted.SemanticPlanning, err)
	}
}

func TestRuntimeSemanticOrderAcceptedValidationRepairKeepsScopeAndRejectsMissingReceiptOnRedrive(t *testing.T) {
	ctx := context.Background()
	convergence := runtimecontract.RuntimeValidationFailureRepairConvergence{
		ID: "incident-validation-repair",
		Routes: []runtimecontract.RuntimeValidationFailureRepairRoute{{
			ID: "build-failure-to-file", TriggerOwnerModuleID: runtimecontract.RuntimeModuleShell,
			TriggerOperationKind:   runtimecontract.RuntimeBlockKindManagedValidationSession,
			TriggerDiagnosticClass: runtimecontract.ValidationDiagnosticBuildFailed, TriggerEvidenceTargetType: runtimecontract.ValidationEvidenceTargetFailureSurface,
			TriggerOwnerDiagnosticCode: "shell_exit_nonzero", RepairEvidenceKind: runtimecontract.EvidenceKindStateChange,
			RepairOwnerModuleID: runtimecontract.RuntimeModuleFile, RepairOperationKinds: []string{runtimecontract.StepKindFileWrite},
			RepairTargetPolicy: runtimecontract.RuntimeOperationTargetPolicyProspectiveOwnerTarget,
			RepairTargetRole:   "implementation", RepairDeclarationTargetSelectorRef: "profile/workspace-deliverable",
			RepairDeclarationTargetSelectorOwnerRef: "incident-profile", RepairDeclarationTargetSelectorSubjectRef: "dodItem/cwi-001",
			RepairOperationTargetSelectorRef: "file/workspace-relative-new-target",
		}},
		RequireFreshValidation: true,
		MaxAttempts:            2,
	}
	if err := convergence.Validate(); err != nil {
		t.Fatal(err)
	}

	bootstrap := runtimeBootstrap()
	coverageIDs := []common.CoverageWorkItemID{"cwi-001", "cwi-002", "cwi-003", "cwi-004"}
	bootstrap.Definition.CapabilityContract = []string{runtimecontract.StepKindFileWrite, runtimecontract.RuntimeBlockKindManagedValidationSession}
	bootstrap.DefinitionFocuses = make([]runtimecontract.RuntimeDefinitionFocus, 0, len(coverageIDs))
	bootstrap.CoverageItems = make([]runtimecontract.RuntimeCoverageItem, 0, len(coverageIDs))
	bootstrap.Slices[0].CoverageWorkItemIDs = append([]common.CoverageWorkItemID(nil), coverageIDs...)
	bootstrap.Slices[0].RequiredEvidenceKinds = []string{runtimecontract.EvidenceKindStateChange, runtimecontract.EvidenceKindValidation}
	for index, coverageID := range coverageIDs {
		focus := runtimecontract.RuntimeDefinitionFocus{
			ID: "incident-focus-" + string(coverageID), SliceID: bootstrap.Slices[0].ID,
			CoverageWorkItemIDs:   []common.CoverageWorkItemID{coverageID},
			RequiredEvidenceKinds: []string{runtimecontract.EvidenceKindStateChange},
		}
		if index == 0 {
			focus.RequiredEvidenceKinds = []string{runtimecontract.EvidenceKindValidation}
			focus.AcceptedStepKinds = []string{runtimecontract.RuntimeBlockKindManagedValidationSession}
			focus.ValidationRecipeID = "incident-managed-validation"
			focus.AssessmentScope = "dodItem"
			focus.AssessmentID = "dod/cwi-001"
			focus.AssessmentText = "validation succeeds"
			focus.ValidationFailureRepairConvergence = &convergence
		}
		bootstrap.DefinitionFocuses = append(bootstrap.DefinitionFocuses, focus)
		bootstrap.CoverageItems = append(bootstrap.CoverageItems, runtimecontract.RuntimeCoverageItem{
			ID: coverageID, SliceID: bootstrap.Slices[0].ID, SourceScope: "dodItem", SourceID: "dod/" + string(coverageID), Order: index + 1,
		})
	}
	bootstrap.Requirements = nil
	bootstrap = runtimeTestBootstrapWithBindings(bootstrap)
	facts, err := bootstrap.InitialFacts("ws-repair-scope", "run-repair-scope")
	if err != nil {
		t.Fatal(err)
	}

	fileCatalog := runtimecontract.RuntimeOperationAdmissibility{
		PrerequisiteID: "file-repair-catalog", OwnerModuleID: runtimecontract.RuntimeModuleFile,
		OperationKinds: []string{runtimecontract.StepKindFileWrite},
		SelectorRefs:   []string{"file/workspace-relative-new-target"},
		ConstraintRefs: []string{"workspace-relative-path", "new-target-requires-owner-selector"},
		OperationVariants: []runtimecontract.RuntimeOperationAdmissibilityVariant{{
			Kind: runtimecontract.StepKindFileWrite,
			AllowedTargetPolicies: []runtimecontract.RuntimeOperationTargetPolicy{
				runtimecontract.RuntimeOperationTargetPolicyProspectiveOwnerTarget,
			},
			SelectorRefs: []string{"file/workspace-relative-new-target"}, ConstraintRefs: []string{"workspace-relative-path", "new-target-requires-owner-selector"},
		}},
		ObservedRevision: "file-repair-revision",
	}
	fileCatalog.SnapshotID = runtimecontract.StableRuntimeOperationAdmissibilitySnapshotID(fileCatalog)
	shellCatalog := runtimecontract.RuntimeOperationAdmissibility{
		PrerequisiteID: "shell-validation-catalog", OwnerModuleID: runtimecontract.RuntimeModuleShell,
		OperationKinds: []string{runtimecontract.RuntimeBlockKindManagedValidationSession}, TargetRefs: []string{"main.go"},
		ValidationRecipes: []runtimecontract.RuntimeValidationRecipe{{ID: "incident-managed-validation", Command: "true"}},
		ValidationSurfaces: []runtimecontract.RuntimeValidationSurface{{
			ID: "incident-managed-validation", OwnerModuleID: runtimecontract.RuntimeModuleShell,
			OperationKind: runtimecontract.RuntimeBlockKindManagedValidationSession,
			Readiness:     runtimecontract.RuntimeValidationSurfaceReady, InputSchemaHash: "incident-validation-input-v1",
			InputBindingRef: "incident-validation-input", CheckRefs: []string{"check/incident-validation"},
			ProofApplicability: runtimecontract.RuntimeValidationProofDirect, EffectScope: runtimecontract.RuntimeEffectEphemeralSession,
			IdempotencyClass: runtimecontract.RuntimeOperationIdempotencySafeToReplay,
		}},
		ObservedRevision: "shell-validation-revision",
	}
	shellCatalog.SnapshotID = runtimecontract.StableRuntimeOperationAdmissibilitySnapshotID(shellCatalog)
	facts.Resources.OperationAdmissibilities = []runtimecontract.RuntimeOperationAdmissibility{fileCatalog, shellCatalog}
	facts.Capabilities.StateChangeKinds = []string{runtimecontract.StepKindFileWrite}
	facts.Capabilities.ValidationKinds = []string{runtimecontract.RuntimeBlockKindManagedValidationSession}
	facts, err = runtimeTestBindExactManagedValidationProofFacts(facts)
	if err != nil {
		t.Fatalf("bind incident validation owner proof: %v", err)
	}
	facts.Resources.ProviderCeiling = &runtimecontract.ProviderCeiling{
		Selection:           facts.Activation.ProviderSelection,
		ContextWindowTokens: 32768, ProviderMaxOutputTokens: 8192, EffectiveMaxOutputTokens: 4096,
		MaxInputTokens: 28672, MaxBytes: 128 * 1024, CapabilityRevision: "incident-capability-v1", ConfigurationRevision: "incident-config-v1",
	}
	facts.Prerequisites.Pending = nil
	facts.Prerequisites.Satisfied = nil
	facts.Resources.PrerequisiteObservations = nil
	for _, catalog := range facts.Resources.OperationAdmissibilities {
		prerequisite := runtimeOperationAdmissibilityPrerequisite(catalog)
		observation := runtimecontract.RuntimePrerequisiteObservation{
			PrerequisiteID: prerequisite.ID, Kind: prerequisite.Kind, OwnerModuleID: prerequisite.OwnerModuleID,
			ContentHash: catalog.SnapshotID, Dependencies: []runtimecontract.RuntimeFreshnessDependency{{
				Domain: runtimecontract.RuntimeResourceOwnerCatalog, OwnerModuleID: catalog.OwnerModuleID,
				SubjectRef: catalog.PrerequisiteID, Revision: catalog.ObservedRevision,
			}},
		}
		observation.ObservationID = runtimecontract.StableRuntimePrerequisiteObservationID(observation)
		facts.Prerequisites.Satisfied = append(facts.Prerequisites.Satisfied, prerequisite)
		facts.Resources.PrerequisiteObservations = append(facts.Resources.PrerequisiteObservations, observation)
	}
	facts = facts.Normalized()

	baseRepository := &runtimeDriveRepository{}
	controller, err := runtime.NewRuntimeController(baseRepository)
	if err != nil {
		t.Fatal(err)
	}
	aggregate, err := runtimeTestControllerInitialize(controller, ctx, facts, bootstrap.Definition, nil)
	if err != nil {
		t.Fatal(err)
	}
	eligible := runtimecontract.RuntimeCWIsEligibleForPlanning(aggregate.Facts)
	if len(eligible) != len(coverageIDs) {
		t.Fatalf("incident fixture globally eligible CWI = %v, want %v", eligible, coverageIDs)
	}
	repairInput := runtimecontract.RuntimeValidationFailureRepairGenerationInput{
		CoverageWorkItemID: "cwi-001", FailedFocusID: "incident-focus-cwi-001", FailureSignature: "incident-validation-failure",
		TriggerOwnerModuleID: runtimecontract.RuntimeModuleShell, TriggerOperationKind: runtimecontract.RuntimeBlockKindManagedValidationSession,
		TriggerDiagnosticClass:     runtimecontract.ValidationDiagnosticBuildFailed,
		TriggerEvidenceTargetType:  runtimecontract.ValidationEvidenceTargetFailureSurface,
		TriggerOwnerDiagnosticCode: "shell_exit_nonzero",
	}
	manifest, err := runtimecontract.CompileRuntimeSemanticPlanManifestForCoverageWithValidationFailureRepair(
		aggregate.Facts.WorkspaceID, aggregate.Facts.RunID, aggregate.Definition, aggregate.Facts.DefinitionSeed,
		aggregate.Facts.DefinitionFocuses, aggregate.Facts.Activation.ExecutionContract,
		aggregate.Facts.Resources.OperationAdmissibilities, []common.CoverageWorkItemID{"cwi-001"}, repairInput,
	)
	if err != nil {
		t.Fatal(err)
	}
	order := runtimecontract.RuntimeSemanticPlanDocument{
		SchemaVersion: runtimecontract.RuntimeSemanticPlanDocumentSchemaCurrent,
		ManifestHash:  manifest.Hash, DefinitionSeedHash: manifest.DefinitionSeedHash,
		PlanStep: runtimecontract.RuntimeSemanticPlanStepCoverageOrder, CoverageOrder: []common.CoverageWorkItemID{"cwi-001"},
	}
	if err := order.ValidateAgainstManifest(manifest); err != nil {
		t.Fatal(err)
	}
	orderLedger := aggregate.SemanticPlanning.Clone()
	orderLedger.Phase = runtimecontract.RuntimeSemanticPlanningOrderAccepted
	orderLedger.Manifest = &manifest
	orderLedger.StablePrefixHash = "incident-repair-prefix"
	orderLedger.LogicalRequestID = "incident-repair-order-request"
	orderLedger.CoverageOrderDocument = &order
	orderLedger.Document = &order
	orderLedger.DocumentHash = runtimecontract.StableRuntimeSemanticPlanDocumentHash(order)
	orderLedger.PendingCoverageIDs = append([]common.CoverageWorkItemID(nil), order.CoverageOrder...)
	if err := orderLedger.Validate(); err != nil {
		t.Fatal(err)
	}
	aggregate.SemanticPlanning = orderLedger
	if err := aggregate.Validate(); err != nil {
		t.Fatalf("incident repair aggregate: %v", err)
	}
	baseRepository.aggregate = aggregate

	countingRepository := &countingRuntimeSemanticDriveRepository{delegate: baseRepository}
	owner := newRuntimeTestOwner()
	if err := owner.ConfigureRuntimeRepository(countingRepository); err != nil {
		t.Fatal(err)
	}
	hub := magicevent.NewHub(16)
	t.Cleanup(func() { hub.Terminate(ctx) })
	providerCalls := 0
	providerObserver := magicevent.NewSimpleObserver(runtimecontract.RuntimeModuleLLM, hub)
	providerObserver.Subscribe(llmevents.TopicRequestRuntimeCandidate, func(event magicevent.Event, result magicevent.Result) {
		providerCalls++
		command, ok := event.Data().(llmevents.RequestRuntimeCandidateCommand)
		if !ok || command.DocumentKind != runtimecontract.RuntimeProviderDocumentSemanticPlan || command.SemanticContext.PlanStep != runtimecontract.RuntimeSemanticPlanStepProofBatch {
			t.Errorf("unexpected repair provider command: %+v", event.Data())
			result.Set(llmevents.RequestRuntimeCandidateResult{}, nil)
			return
		}
		repair := command.SemanticManifest.ProofObligations[0].ValidationFailureRepair.Normalized()
		document := runtimecontract.RuntimeSemanticPlanDocument{
			SchemaVersion: runtimecontract.RuntimeSemanticPlanDocumentSchemaCurrent,
			ManifestHash:  command.SemanticManifest.Hash, DefinitionSeedHash: command.SemanticManifest.DefinitionSeedHash,
			PlanStep: runtimecontract.RuntimeSemanticPlanStepProofBatch,
			BatchID:  command.SemanticContext.BatchID, BatchSequence: command.SemanticContext.BatchSequence,
			BatchCoverageWorkItemIDs: append([]common.CoverageWorkItemID(nil), command.SemanticContext.BatchCoverageWorkItemIDs...),
			Proposals: []runtimecontract.RuntimeSemanticProofProposal{{
				CoverageWorkItemID: "cwi-001", OwnerModuleID: repair.RepairOwnerModuleID,
				OperationKind: repair.RepairOperationKinds[0],
				Target: runtimecontract.RuntimeOperationTargetAuthorization{
					Policy: repair.RepairTargetPolicy, OwnerSelectorRefs: []string{repair.RepairOperationTargetSelectorRef},
					ProspectiveConstraintRefs: append([]string(nil), repair.RepairConstraintRefs...), ProspectiveTargetRefs: []string{"main.go"},
				},
				RequiredEvidenceKinds: []string{runtimecontract.EvidenceKindStateChange},
				RequiredEffectScopes:  []runtimecontract.RuntimeEffectScope{runtimecontract.RuntimeEffectWorkspaceDurable},
				DeclarationRef:        repair.ConvergenceID,
			}},
		}
		payload, encodeErr := runtimecontract.EncodeRuntimeSemanticPlanPayloadWithManifest(command.SemanticManifest, document)
		if encodeErr != nil {
			t.Errorf("encode repair semantic document: %v", encodeErr)
			result.Set(llmevents.RequestRuntimeCandidateResult{}, nil)
			return
		}
		result.Set(runtimeProviderResultWithAuditForTest(command, llmevents.RequestRuntimeCandidateResult{
			DocumentKind: command.DocumentKind, RequestIdentity: command.RequestIdentity,
			ExpectedDocumentHash: command.ExpectedDocument.Hash, DocumentOutcome: runtimeCompleteDocumentOutcome(command.ExpectedDocument, payload),
		}), nil)
	})
	t.Cleanup(func() { providerObserver.Unsubscribe(llmevents.TopicRequestRuntimeCandidate) })
	module := newTestBiz(owner, hub, nil)

	initialGenerationID := runtimecontract.StableRuntimeSemanticGenerationID(manifest.Hash, orderLedger.LogicalRequestID)
	projected, err := module.submitRuntimeInternalEvent(ctx, runtime.RuntimeInternalEvent{
		Kind:  runtime.RuntimeInternalEventEligibleFocusProjected,
		Scope: runtime.RuntimeInternalEventScope{WorkspaceID: aggregate.Facts.WorkspaceID, RunID: aggregate.Facts.RunID},
		Authority: &runtime.RuntimeInternalAuthorityPayload{
			SemanticOrderManifestHash: manifest.Hash,
			SemanticCoverageOrder:     append([]common.CoverageWorkItemID(nil), order.CoverageOrder...),
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	projectedLedger := projected.Aggregate.SemanticPlanning.Clone()
	if projected.Aggregate.StateRevision != aggregate.StateRevision || projectedLedger.Phase != runtimecontract.RuntimeSemanticPlanningOrderAccepted ||
		projectedLedger.Manifest == nil || projectedLedger.Manifest.Hash != manifest.Hash || len(projectedLedger.History) != 0 ||
		runtimecontract.StableRuntimeSemanticGenerationID(projectedLedger.Manifest.Hash, projectedLedger.LogicalRequestID) != initialGenerationID ||
		countingRepository.saves != 0 {
		t.Fatalf("repair eligible-focus projection changed generation: ledger=%+v saves=%d", projectedLedger, countingRepository.saves)
	}

	batched, err := module.driveRuntimeSemanticOrderAccepted(ctx, aggregate, orderLedger)
	if err != nil {
		t.Fatal(err)
	}
	if batched.SemanticPlanning.Phase != runtimecontract.RuntimeSemanticPlanningProofBatchRequestOpen || batched.SemanticPlanning.Manifest == nil ||
		batched.SemanticPlanning.Manifest.Hash != manifest.Hash || len(batched.SemanticPlanning.History) != 0 || len(batched.SemanticPlanning.Batches) != 1 ||
		batched.SemanticPlanning.ActiveBatchID == "" || batched.SemanticPlanning.Batches[0].RequestLogicalID == "" ||
		len(batched.SemanticPlanning.Batches[0].CoverageWorkItemIDs) != 1 || batched.SemanticPlanning.Batches[0].CoverageWorkItemIDs[0] != "cwi-001" ||
		len(batched.CandidateRequestSessions) != 0 || providerCalls != 0 || countingRepository.saves != 1 || initialGenerationID == "" {
		t.Fatalf("repair proof-batch transition drifted: ledger=%+v sessions=%d provider=%d saves=%d", batched.SemanticPlanning, len(batched.CandidateRequestSessions), providerCalls, countingRepository.saves)
	}
	batchID := batched.SemanticPlanning.ActiveBatchID
	requestID := batched.SemanticPlanning.Batches[0].RequestLogicalID

	requested, err := module.driveRuntimeSemanticPlanning(ctx, batched)
	if err != nil {
		t.Fatalf("request repair proof batch with decision=%+v: %v", batched.Decision, err)
	}
	// This synthetic order fixture intentionally has no rejected owner receipt.
	// Scope projection remains valid, but it cannot authorize a provider request.
	if requested.SemanticPlanning.Phase != runtimecontract.RuntimeSemanticPlanningFailed || len(requested.SemanticPlanning.History) != 0 ||
		len(requested.SemanticPlanning.Batches) != 1 || requested.SemanticPlanning.ActiveBatchID != batchID ||
		requested.SemanticPlanning.Batches[0].RequestLogicalID != requestID || len(requested.CandidateRequestSessions) != 0 ||
		providerCalls != 0 || countingRepository.saves != 2 || requested.Facts.Failure == nil ||
		!strings.Contains(requested.Facts.Failure.Message, "repair trigger lineage") {
		t.Fatalf("repair without receipt was not rejected before provider session: ledger=%+v sessions=%d provider=%d saves=%d failure=%+v", requested.SemanticPlanning, len(requested.CandidateRequestSessions), providerCalls, countingRepository.saves, requested.Facts.Failure)
	}
	revision := requested.StateRevision
	saves := countingRepository.saves

	// A worker replay carrying the pre-CAS OrderAccepted aggregate must reload
	// owner state. It observes the recorded contract failure and returns without a
	// second projection, batch, request session, provider call, or CAS.
	for replay := 0; replay < 2; replay++ {
		replayed, replayErr := module.driveRuntimeSemanticPlanning(ctx, aggregate)
		if replayErr != nil {
			t.Fatalf("repair order replay %d: %v", replay, replayErr)
		}
		if replayed.StateRevision != revision || replayed.SemanticPlanning.Phase != runtimecontract.RuntimeSemanticPlanningFailed ||
			len(replayed.SemanticPlanning.History) != 0 || len(replayed.SemanticPlanning.Batches) != 1 ||
			replayed.SemanticPlanning.ActiveBatchID != batchID || replayed.SemanticPlanning.Batches[0].RequestLogicalID != requestID ||
			len(replayed.CandidateRequestSessions) != 0 || providerCalls != 0 || countingRepository.saves != saves {
			t.Fatalf("repair order replay %d created duplicate work: ledger=%+v sessions=%d provider=%d saves=%d", replay, replayed.SemanticPlanning, len(replayed.CandidateRequestSessions), providerCalls, countingRepository.saves)
		}
	}
}

func TestRuntimeSemanticCorrectionExpectedDocumentKeepsPlanStepAndBatch(t *testing.T) {
	aggregate := runtimeAggregate(t, 1)
	manifest := runtimecontract.RuntimeSemanticPlanManifest{Hash: "manifest-1"}
	aggregate.SemanticPlanning.Manifest = &manifest
	aggregate.SemanticPlanning.Attempt = 1

	coverageExpected, err := runtime.SemanticExpectedDocument(aggregate)
	if err != nil {
		t.Fatal(err)
	}
	if coverageExpected.PlanStep != runtimecontract.RuntimeSemanticPlanStepCoverageOrder || coverageExpected.CorrectionAttempt != 1 || coverageExpected.BatchID != "" {
		t.Fatalf("coverage-order correction expected document = %+v", coverageExpected)
	}

	batch := runtimecontract.RuntimeSemanticPlanBatch{
		BatchID: "batch-0", Sequence: 0, CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-v2"}, CoverageOrderHash: "order-1",
	}
	aggregate.SemanticPlanning.ActiveBatchID = batch.BatchID
	aggregate.SemanticPlanning.Batches = []runtimecontract.RuntimeSemanticPlanBatch{batch}
	batchExpected, err := runtime.SemanticExpectedDocument(aggregate)
	if err != nil {
		t.Fatal(err)
	}
	if batchExpected.PlanStep != runtimecontract.RuntimeSemanticPlanStepProofBatch || batchExpected.CorrectionAttempt != 1 || batchExpected.BatchID != batch.BatchID || batchExpected.BatchSequence != 0 || len(batchExpected.BatchCoverageWorkItemIDs) != 1 || batchExpected.BatchCoverageWorkItemIDs[0] != "cwi-v2" {
		t.Fatalf("proof-batch correction expected document = %+v", batchExpected)
	}
}

func TestRuntimeSemanticCorrectionDiagnosticBindsProofBatchWithoutReclassifyingOrder(t *testing.T) {
	diagnostic := runtimecontract.RuntimeOriginalDiagnostic{
		FieldViolations: []runtimecontract.RuntimeFieldViolation{{Path: "$.proposals", Actual: "missing_required"}},
	}
	manifest := runtimecontract.RuntimeSemanticPlanManifest{CoverageItems: []runtimecontract.RuntimeCoverageItem{{ID: "cwi-002"}, {ID: "cwi-001"}}}
	expected := runtimecontract.RuntimeExpectedDocumentContract{
		PlanStep:                 runtimecontract.RuntimeSemanticPlanStepProofBatch,
		BatchCoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-002", "cwi-001"},
	}
	got := runtimeSemanticCorrectionDiagnostic(diagnostic, manifest, expected)
	if len(got.SemanticViolations) != 1 || got.SemanticViolations[0].Kind != runtimecontract.RuntimeSemanticContractViolationProofBatchDocument ||
		got.SemanticViolations[0].Path != "$.proposals" || len(got.SemanticViolations[0].RequiredCoverageWorkItemIDs) != 2 ||
		got.SemanticViolations[0].RequiredCoverageWorkItemIDs[0] != "cwi-002" || got.SemanticViolations[0].RequiredCoverageWorkItemIDs[1] != "cwi-001" {
		t.Fatalf("proof-batch correction diagnostic = %+v", got)
	}
	orderExpected := expected
	orderExpected.PlanStep = runtimecontract.RuntimeSemanticPlanStepCoverageOrder
	order := runtimeSemanticCorrectionDiagnostic(diagnostic, manifest, orderExpected)
	if len(order.SemanticViolations) != 1 || order.SemanticViolations[0].Kind != runtimecontract.RuntimeSemanticContractViolationCoverageOrderDocument ||
		order.SemanticViolations[0].Path != "$.proposals" || order.SemanticViolations[0].Actual != "missing_required" ||
		len(order.SemanticViolations[0].RequiredCoverageWorkItemIDs) != 2 {
		t.Fatalf("coverage-order structural diagnostic = %+v", order)
	}
}

func TestRuntimeSemanticDriveUsesPersistedRequestSessionAndExcludesRetiredGenerationFromProviderCommand(t *testing.T) {
	ctx := context.Background()
	hub := magicevent.NewHub(32)
	t.Cleanup(func() { hub.Terminate(ctx) })
	bootstrap := runtimeBootstrap()
	facts, err := bootstrap.InitialFacts("ws-v2", "run-v2")
	if err != nil {
		t.Fatal(err)
	}
	repository := &runtimeDriveRepository{}
	controller, err := runtime.NewRuntimeController(repository)
	if err != nil {
		t.Fatal(err)
	}
	aggregate, err := runtimeTestControllerInitialize(controller, ctx, facts, bootstrap.Definition, bootstrap.Requirements)
	if err != nil {
		t.Fatal(err)
	}
	aggregate.Facts.Resources.ProviderCeiling = &runtimecontract.ProviderCeiling{
		Selection:           runtimecontract.ProviderInferenceSelection{Target: aggregate.Facts.Activation.ProviderSelection.Target},
		ContextWindowTokens: 8192, ProviderMaxOutputTokens: 4096, EffectiveMaxOutputTokens: 2048,
		MaxInputTokens: 4096, MaxBytes: 65536, CapabilityRevision: "cap-1", ConfigurationRevision: "config-1",
	}
	catalog := runtimecontract.RuntimeOperationAdmissibility{
		PrerequisiteID: "semantic-file", OwnerModuleID: runtimecontract.RuntimeModuleFile,
		OperationKinds: []string{runtimecontract.StepKindFileEdit}, TargetRefs: []string{"target.txt"},
		SelectorRefs: []string{"workspace-relative-new-file-target"}, ConstraintRefs: []string{"workspace-relative-path"},
		OperationVariants: []runtimecontract.RuntimeOperationAdmissibilityVariant{{
			Kind: runtimecontract.StepKindFileEdit,
			AllowedTargetPolicies: []runtimecontract.RuntimeOperationTargetPolicy{
				runtimecontract.RuntimeOperationTargetPolicyExactTarget,
				runtimecontract.RuntimeOperationTargetPolicyProspectiveOwnerTarget,
			},
			SelectorRefs: []string{"workspace-relative-new-file-target"}, ConstraintRefs: []string{"workspace-relative-path"},
		}},
		ObservedRevision: "file-revision-1",
	}
	catalog.SnapshotID = runtimecontract.StableRuntimeOperationAdmissibilitySnapshotID(catalog)
	aggregate.Facts.Focus.TargetRefs = []string{"target.txt"}
	aggregate.Facts.Resources.OperationAdmissibilities = []runtimecontract.RuntimeOperationAdmissibility{catalog}
	aggregate.Facts.Prerequisites.Satisfied = []runtimecontract.RuntimePrerequisite{runtimeOperationAdmissibilityPrerequisite(catalog)}
	aggregate.Facts.Resources.PrerequisiteObservations = []runtimecontract.RuntimePrerequisiteObservation{runtimeFileAdmissibilityObservation(catalog)}
	aggregate.Facts.Resources.TargetSnapshots = []runtimecontract.TargetSnapshot{{
		TargetRef: "target.txt", ContentHash: "semantic-session-target-v1", ContentState: runtimecontract.SnapshotContentStateComplete,
	}}
	const retiredHistorySentinel = "retired-semantic-history-must-not-reach-provider"
	// The retired generation is test-only history. Detach its facts before the
	// semantic projection mutates CWI rows so active authority remains intact.
	retiredAggregate := aggregate
	retiredAggregate.Facts = aggregate.Facts.Normalized()
	retired := runtimeTestAggregateWithSemanticPlanning(t, retiredAggregate)
	if retired.SemanticPlanning.Manifest == nil || len(retired.SemanticPlanning.Manifest.OwnerCatalogs) == 0 {
		t.Fatalf("retired semantic fixture has no owner catalog: %+v", retired.SemanticPlanning)
	}
	retiredSnapshot := retired.SemanticPlanning.Clone()
	retiredSnapshot.History = nil
	aggregate.SemanticPlanning.History = []runtimecontract.RuntimeSemanticPlanningGeneration{{
		RetiredAtStateRevision: 1,
		Reason:                 runtimecontract.RuntimeSemanticPlanningRetirementResourceInvalidated,
		InvalidationSignatures: []string{retiredHistorySentinel},
		PrerequisiteIDs:        []string{retiredSnapshot.Manifest.OwnerCatalogs[0].PrerequisiteID},
		Snapshot:               retiredSnapshot,
	}}
	if err := aggregate.Validate(); err != nil {
		t.Fatalf("semantic history fixture is invalid: %v", err)
	}
	repository.aggregate = aggregate

	module := newRuntimeGroundedTargetSequenceModule(t, hub, repository)
	llmObserver := magicevent.NewSimpleObserver(runtimecontract.RuntimeModuleLLM, hub)
	requestCount := 0
	proofManifestHash := ""
	proofStablePrefixHash := ""
	proofBatchID := ""
	llmObserver.Subscribe(llmevents.TopicRequestRuntimeCandidate, func(event magicevent.Event, result magicevent.Result) {
		command := event.Data().(llmevents.RequestRuntimeCandidateCommand)
		if command.DocumentKind != runtimecontract.RuntimeProviderDocumentSemanticPlan || command.CandidateManifest.Hash != "" || command.CandidateContext.WorkspaceID != "" {
			t.Errorf("semantic request leaked operations authority: %+v", command)
			return
		}
		encoded, encodeErr := json.Marshal(command)
		if encodeErr != nil {
			t.Errorf("marshal semantic provider command: %v", encodeErr)
			return
		}
		if strings.Contains(string(encoded), retiredHistorySentinel) {
			t.Errorf("retired semantic history leaked into provider command: %s", encoded)
			return
		}
		wantStablePrefix := runtimecontract.StableRuntimeCandidatePrefixHashWithExecutionContract(command.SemanticContext.Definition, command.SemanticContext.Activation.ExecutionContract)
		if command.StablePrefixHash != wantStablePrefix {
			t.Errorf("semantic provider stable prefix = %q, want current definition/execution prefix %q", command.StablePrefixHash, wantStablePrefix)
			return
		}
		requestCount++
		item := command.SemanticManifest.CoverageItems[0]
		document := runtimecontract.RuntimeSemanticPlanDocument{
			SchemaVersion: runtimecontract.RuntimeSemanticPlanDocumentSchemaCurrent,
			ManifestHash:  command.SemanticManifest.Hash, DefinitionSeedHash: command.SemanticManifest.DefinitionSeedHash,
			PlanStep: command.SemanticContext.PlanStep,
		}
		if command.SemanticContext.PlanStep == runtimecontract.RuntimeSemanticPlanStepCoverageOrder {
			document.CoverageOrder = []common.CoverageWorkItemID{item.ID}
		} else if command.SemanticContext.PlanStep == runtimecontract.RuntimeSemanticPlanStepProofBatch {
			if len(repository.aggregate.CandidateRequestSessions) < 1 {
				t.Errorf("proof-batch provider call preceded persisted expected-document session: %+v", repository.aggregate.CandidateRequestSessions)
				return
			}
			if command.CandidateAttempt == 0 {
				proofManifestHash = command.SemanticManifest.Hash
				proofStablePrefixHash = command.StablePrefixHash
				proofBatchID = command.SemanticContext.BatchID
			} else if command.CandidateAttempt != 1 || command.SemanticManifest.Hash != proofManifestHash || command.StablePrefixHash != proofStablePrefixHash || command.SemanticContext.BatchID != proofBatchID || command.SemanticCorrectionDirective == nil || command.SemanticCorrectionObservation == nil {
				t.Errorf("semantic correction changed immutable request identity or lost typed rejection: %+v", command)
				return
			}
			document.BatchID = command.SemanticContext.BatchID
			document.BatchSequence = command.SemanticContext.BatchSequence
			document.BatchCoverageWorkItemIDs = append([]common.CoverageWorkItemID(nil), command.SemanticContext.BatchCoverageWorkItemIDs...)
			proposal := runtimecontract.RuntimeSemanticProofProposal{
				CoverageWorkItemID: item.ID, OwnerModuleID: runtimecontract.RuntimeModuleFile,
				OperationKind: runtimecontract.StepKindFileEdit,
				Target: runtimecontract.RuntimeOperationTargetAuthorization{
					Policy:            runtimecontract.RuntimeOperationTargetPolicyProspectiveOwnerTarget,
					OwnerSelectorRefs: []string{"workspace-relative-new-file-target"}, ProspectiveConstraintRefs: []string{"workspace-relative-path"},
					ProspectiveTargetRefs: []string{"new-target.txt"},
				},
				RequiredEvidenceKinds: []string{runtimecontract.EvidenceKindStateChange},
				RequiredEffectScopes:  []runtimecontract.RuntimeEffectScope{runtimecontract.RuntimeEffectWorkspaceDurable},
				DeclarationRef:        runtimecontract.RuntimeSemanticCurrentDeclarationRef(command.SemanticManifest.ProofObligations[0]),
			}
			if command.CandidateAttempt == 1 {
				proposal.Target = runtimecontract.RuntimeOperationTargetAuthorization{
					Policy: runtimecontract.RuntimeOperationTargetPolicyExactTarget, ExactTargetRefs: []string{"target.txt"},
				}
			}
			document.Proposals = []runtimecontract.RuntimeSemanticProofProposal{proposal}
		}
		payload, encodeErr := runtimecontract.EncodeRuntimeSemanticPlanPayloadWithManifest(command.SemanticManifest, document)
		if encodeErr != nil {
			t.Errorf("encode semantic document: %v", encodeErr)
			return
		}
		if command.SemanticContext.PlanStep == runtimecontract.RuntimeSemanticPlanStepProofBatch && command.CandidateAttempt == 0 {
			payload = []byte(strings.Replace(string(payload), `"prospectiveTargetRefs":["new-target.txt"]`, `"prospectiveTargetRefs":["target.txt"]`, 1))
		}
		result.Set(runtimeProviderResultWithAuditForTest(command, llmevents.RequestRuntimeCandidateResult{
			DocumentKind: command.DocumentKind, RequestIdentity: command.RequestIdentity,
			ExpectedDocumentHash: command.ExpectedDocument.Hash, DocumentOutcome: runtimeCompleteDocumentOutcome(command.ExpectedDocument, payload),
		}), nil)
	})
	t.Cleanup(func() { llmObserver.Unsubscribe(llmevents.TopicRequestRuntimeCandidate) })

	workspaceObserver := magicevent.NewSimpleObserver(workspaceevents.CommandDestination, hub)
	workspaceObserver.Subscribe(workspaceevents.TopicWorkspaceCommandGet, func(event magicevent.Event, result magicevent.Result) {
		command, ok := event.Data().(workspaceevents.GetWorkspaceCommand)
		if !ok || command.WorkspaceID != aggregate.Facts.WorkspaceID {
			t.Errorf("semantic workspace read command = %#v", event.Data())
			return
		}
		result.Set(workspaceevents.WorkspaceResult{Workspace: &workspaceevents.Workspace{
			ID: aggregate.Facts.WorkspaceID, DeliverableDirectory: t.TempDir(), InternalDirectory: t.TempDir(),
		}}, nil)
	})
	t.Cleanup(func() { workspaceObserver.Unsubscribe(workspaceevents.TopicWorkspaceCommandGet) })

	ownerProbeCalls := 0
	fileObserver := magicevent.NewSimpleObserver(runtimecontract.RuntimeModuleFile, hub)
	fileObserver.Subscribe(fileevents.TopicProbeRuntimeSemanticProofFeasibility, func(event magicevent.Event, result magicevent.Result) {
		ownerProbeCalls++
		command, ok := event.Data().(fileevents.ProbeRuntimeSemanticProofFeasibilityCommand)
		if !ok {
			t.Errorf("semantic File feasibility command = %#v", event.Data())
			return
		}
		observation, observationErr := fileevents.NewRuntimeSemanticProofFeasibilityResult(
			command, runtimecontract.RuntimeSemanticFeasibilityFeasible, command.OwnerCatalog.ObservedRevision,
			append([]string(nil), command.Proposal.Target.ExactTargetRefs...), nil,
		)
		if observationErr != nil {
			t.Errorf("semantic File feasibility result: %v", observationErr)
			return
		}
		result.Set(observation, nil)
	})
	t.Cleanup(func() { fileObserver.Unsubscribe(fileevents.TopicProbeRuntimeSemanticProofFeasibility) })

	started, err := module.driveRuntimeSemanticPlanning(ctx, aggregate)
	if err != nil {
		t.Fatal(err)
	}
	if started.SemanticPlanning.Phase != runtimecontract.RuntimeSemanticPlanningRequestOpen || started.SemanticPlanning.LogicalRequestID == "" || len(started.CandidateRequestSessions) != 0 || requestCount != 0 {
		t.Fatalf("semantic intent was not sealed independently of preflight/session creation: %+v", started.SemanticPlanning)
	}
	evaluated, err := module.driveRuntimeSemanticPlanning(ctx, started)
	if err != nil {
		t.Fatal(err)
	}
	if evaluated.SemanticPlanning.Phase != runtimecontract.RuntimeSemanticPlanningOrderAccepted || evaluated.SemanticPlanning.Document == nil || requestCount != 0 || evaluated.SemanticPlanning.CompiledOrder == nil || len(evaluated.CandidateAttempts) != 0 || evaluated.ActiveDispatch != nil {
		t.Fatalf("semantic document crossed into operation authority: ledger=%+v requests=%d", evaluated.SemanticPlanning, requestCount)
	}
	batched, err := module.driveRuntimeSemanticPlanning(ctx, evaluated)
	if err != nil {
		t.Fatal(err)
	}
	if batched.SemanticPlanning.Phase != runtimecontract.RuntimeSemanticPlanningProofBatchRequestOpen || len(batched.CandidateRequestSessions) != 0 || batched.SemanticPlanning.LogicalRequestID == started.SemanticPlanning.LogicalRequestID || requestCount != 0 {
		t.Fatalf("semantic proof batch was not persisted before request-session creation: ledger=%+v sessions=%+v requests=%d", batched.SemanticPlanning, batched.CandidateRequestSessions, requestCount)
	}
	proofObserved, err := module.driveRuntimeSemanticPlanning(ctx, batched)
	if err != nil {
		t.Fatal(err)
	}
	if proofObserved.SemanticPlanning.Phase != runtimecontract.RuntimeSemanticPlanningCorrectionRequired || proofObserved.SemanticPlanning.Attempt != 1 || len(proofObserved.SemanticPlanning.Rejections) != 1 || len(proofObserved.CandidateRequestSessions) != 1 || requestCount != 1 {
		t.Fatalf("contradictory proof did not open one bounded correction: ledger=%+v sessions=%+v requests=%d", proofObserved.SemanticPlanning, proofObserved.CandidateRequestSessions, requestCount)
	}
	corrected, err := module.driveRuntimeSemanticPlanning(ctx, proofObserved)
	if err != nil {
		t.Fatal(err)
	}
	if corrected.SemanticPlanning.Phase != runtimecontract.RuntimeSemanticPlanningFeasibilityRequired || corrected.SemanticPlanning.Attempt != 1 || len(corrected.SemanticPlanning.Rejections) != 1 || requestCount != 2 || len(corrected.CandidateAttempts) != 0 || corrected.ActiveDispatch != nil || ownerProbeCalls != 0 {
		t.Fatalf("corrected proof lost bounded lineage or crossed into operation/probe authority: ledger=%+v requests=%d probes=%d", corrected.SemanticPlanning, requestCount, ownerProbeCalls)
	}
	acceptedBatchRequestID := corrected.SemanticPlanning.Batches[0].RequestLogicalID
	correctionRequestID := corrected.SemanticPlanning.LogicalRequestID
	if acceptedBatchRequestID == "" || correctionRequestID == "" || acceptedBatchRequestID == correctionRequestID {
		t.Fatalf("semantic correction collapsed batch generation and request-session identities: batch=%q correction=%q", acceptedBatchRequestID, correctionRequestID)
	}
	feasibilityComplete, err := module.driveRuntimeSemanticPlanning(ctx, corrected)
	if err != nil {
		t.Fatal(err)
	}
	if feasibilityComplete.SemanticPlanning.Phase != runtimecontract.RuntimeSemanticPlanningProofBatchFeasibilityComplete || ownerProbeCalls != 1 {
		t.Fatalf("corrected semantic proof did not persist one owner fact: phase=%q probes=%d", feasibilityComplete.SemanticPlanning.Phase, ownerProbeCalls)
	}
	sealed, err := module.driveRuntimeSemanticPlanning(ctx, feasibilityComplete)
	if err != nil {
		t.Fatal(err)
	}
	if sealed.SemanticPlanning.Phase != runtimecontract.RuntimeSemanticPlanningSealed || len(sealed.SemanticPlanning.BatchFeasibilityResults) != 1 || len(sealed.Facts.Focus.CoverageEvidenceBindings) != 1 ||
		requestCount != 2 || ownerProbeCalls != 1 || len(sealed.CandidateAttempts) != 0 || sealed.ActiveDispatch != nil {
		t.Fatalf("corrected semantic drive did not seal atomically without operation authority: ledger=%+v requests=%d probes=%d", sealed.SemanticPlanning, requestCount, ownerProbeCalls)
	}
	acceptedBatch := sealed.SemanticPlanning.Batches[0]
	acceptedDocument := sealed.SemanticPlanning.BatchDocuments[0]
	wantFocuses, _, err := runtimecontract.CompileRuntimeSemanticBindings(
		*sealed.SemanticPlanning.Manifest, acceptedBatchRequestID, acceptedDocument, sealed.SemanticPlanning.Feasibilities,
	)
	if err != nil {
		t.Fatal(err)
	}
	if acceptedBatch.RequestLogicalID != acceptedBatchRequestID || sealed.SemanticPlanning.LogicalRequestID != correctionRequestID ||
		!runtimecontract.RuntimeCoverageEvidenceBindingProjectionsEqual(sealed.Facts.Focus.CoverageEvidenceBindings, wantFocuses[0].CoverageEvidenceBindings) {
		t.Fatalf("semantic seal changed batch/correction lineage: batch=%q correction=%q bindings=%+v", acceptedBatch.RequestLogicalID, sealed.SemanticPlanning.LogicalRequestID, sealed.Facts.Focus.CoverageEvidenceBindings)
	}
	reloaded, err := repository.Load(ctx, sealed.Facts.WorkspaceID, sealed.Facts.RunID)
	if err != nil {
		t.Fatal(err)
	}
	restarted := newRuntimeGroundedTargetSequenceModule(t, hub, repository)
	replayed, err := restarted.driveRuntimeSemanticPlanning(ctx, reloaded)
	if err != nil {
		t.Fatalf("fresh-load corrected semantic preimage failed: %v", err)
	}
	if replayed.StateRevision != sealed.StateRevision || requestCount != 2 || ownerProbeCalls != 1 ||
		!runtimecontract.RuntimeCoverageEvidenceBindingProjectionsEqual(replayed.Facts.Focus.CoverageEvidenceBindings, wantFocuses[0].CoverageEvidenceBindings) {
		t.Fatalf("fresh-load replay repeated semantic work or changed binding: revision=%d/%d requests=%d probes=%d", replayed.StateRevision, sealed.StateRevision, requestCount, ownerProbeCalls)
	}
}

func TestRuntimeSemanticDriveClosesProviderSessionBeforeSemanticTerminal(t *testing.T) {
	ctx := context.Background()
	hub := magicevent.NewHub(32)
	t.Cleanup(func() { hub.Terminate(ctx) })
	bootstrap := runtimeSemanticProviderOrderBootstrap()
	facts, err := bootstrap.InitialFacts("ws-v2", "run-v2")
	if err != nil {
		t.Fatal(err)
	}
	repository := &runtimeDriveRepository{}
	controller, err := runtime.NewRuntimeController(repository)
	if err != nil {
		t.Fatal(err)
	}
	aggregate, err := runtimeTestControllerInitialize(controller, ctx, facts, bootstrap.Definition, bootstrap.Requirements)
	if err != nil {
		t.Fatal(err)
	}
	aggregate.Facts.Resources.ProviderCeiling = &runtimecontract.ProviderCeiling{
		Selection:           runtimecontract.ProviderInferenceSelection{Target: aggregate.Facts.Activation.ProviderSelection.Target},
		ContextWindowTokens: 8192, ProviderMaxOutputTokens: 4096, EffectiveMaxOutputTokens: 2048,
		MaxInputTokens: 4096, MaxBytes: 65536, CapabilityRevision: "cap-1", ConfigurationRevision: "config-1",
	}
	catalog := runtimecontract.RuntimeOperationAdmissibility{PrerequisiteID: "semantic-file", OwnerModuleID: runtimecontract.RuntimeModuleFile, OperationKinds: []string{runtimecontract.StepKindFileEdit}, TargetRefs: []string{"target.txt"}, ObservedRevision: "file-revision-1"}
	catalog.SnapshotID = runtimecontract.StableRuntimeOperationAdmissibilitySnapshotID(catalog)
	aggregate.Facts.Resources.OperationAdmissibilities = []runtimecontract.RuntimeOperationAdmissibility{catalog}
	repository.aggregate = aggregate
	module := newRuntimeGroundedTargetSequenceModule(t, hub, repository)
	providerCalls := 0
	llmObserver := magicevent.NewSimpleObserver(runtimecontract.RuntimeModuleLLM, hub)
	llmObserver.Subscribe(llmevents.TopicRequestRuntimeCandidate, func(event magicevent.Event, result magicevent.Result) {
		providerCalls++
		command := event.Data().(llmevents.RequestRuntimeCandidateCommand)
		result.Set(runtimeProviderResultWithAuditForTest(command, llmevents.RequestRuntimeCandidateResult{
			DocumentKind: command.DocumentKind, RequestIdentity: command.RequestIdentity,
			ExpectedDocumentHash: command.ExpectedDocument.Hash,
			Feedback: runtimeProviderFeedbackForTest(t, command, runtimecontract.RuntimeCandidateFailure{
				Class: runtimecontract.RuntimeCandidateFailureClassContract, Code: "semantic_provider_protocol_invalid",
				Signature: "semantic-provider-protocol-invalid", Reason: "provider returned an invalid semantic envelope",
			}),
		}), nil)
	})
	t.Cleanup(func() { llmObserver.Unsubscribe(llmevents.TopicRequestRuntimeCandidate) })

	started, err := module.driveRuntimeSemanticPlanning(ctx, aggregate)
	if err != nil {
		t.Fatal(err)
	}
	failed, err := module.driveRuntimeSemanticPlanning(ctx, started)
	if err != nil {
		t.Fatal(err)
	}
	if providerCalls != 1 || failed.SemanticPlanning.Phase != runtimecontract.RuntimeSemanticPlanningFailed || failed.Decision.Terminal == nil || len(failed.CandidateRequestSessions) != 1 || failed.Facts.Failure == nil || failed.Facts.Failure.Class != runtimecontract.FailureClassProviderProtocol {
		t.Fatalf("semantic provider failure did not seal one terminal lineage: %+v", failed)
	}
	session := failed.CandidateRequestSessions[0]
	if session.State != runtimecontract.RuntimeCandidateRequestSessionTerminal || session.ProviderSubmitted || session.LastOutcome.Class != runtimecontract.RuntimeCandidateRequestOutcomeProviderProtocol || session.LastOutcome.Code != "semantic_provider_protocol_invalid" || session.LastOutcome.Signature != "semantic-provider-protocol-invalid" || len(failed.CandidateAttempts) != 0 || failed.ActiveDispatch != nil {
		t.Fatalf("semantic terminal retained open provider or operation work: session=%+v aggregate=%+v", session, failed)
	}
	reloaded, err := repository.Load(ctx, failed.Facts.WorkspaceID, failed.Facts.RunID)
	if err != nil {
		t.Fatal(err)
	}
	restarted := newRuntimeGroundedTargetSequenceModule(t, hub, repository)
	replayed, err := restarted.driveRuntimeSemanticPlanning(ctx, reloaded)
	if err != nil {
		t.Fatal(err)
	}
	if providerCalls != 1 || replayed.StateRevision != failed.StateRevision || replayed.Facts.Failure == nil || replayed.Facts.Failure.OriginalDiagnostic == nil || replayed.Facts.Failure.OriginalDiagnostic.OriginalCode != "semantic_provider_protocol_invalid" || replayed.Facts.Failure.OriginalDiagnostic.Signature != "semantic-provider-protocol-invalid" {
		t.Fatalf("semantic fresh reload changed exact failure or replayed provider: providerCalls=%d aggregate=%+v", providerCalls, replayed)
	}
}

func TestRuntimeSemanticProviderTerminalUsesOnlyStableCategory(t *testing.T) {
	tests := []struct {
		category runtimecontract.RuntimeFeedbackCategory
		class    runtimecontract.RuntimeCandidateRequestOutcomeClass
		code     string
	}{
		{category: runtimecontract.RuntimeFeedbackCategoryProviderAuthentication, class: runtimecontract.RuntimeCandidateRequestOutcomeProviderAuthentication, code: "semantic_provider_authentication"},
		{category: runtimecontract.RuntimeFeedbackCategoryProviderConfiguration, class: runtimecontract.RuntimeCandidateRequestOutcomeProviderConfiguration, code: "semantic_provider_configuration"},
		{category: runtimecontract.RuntimeFeedbackCategoryProviderProtocol, class: runtimecontract.RuntimeCandidateRequestOutcomeProviderProtocol, code: "semantic_provider_contract_error"},
	}
	for _, tt := range tests {
		class, code, ok := runtimeSemanticProviderTerminal(tt.category)
		if !ok || class != tt.class || code != tt.code {
			t.Fatalf("semantic provider category %q = (%q, %q, %t)", tt.category, class, code, ok)
		}
	}
	if _, _, ok := runtimeSemanticProviderTerminal(runtimecontract.RuntimeFeedbackCategoryProviderTransient); ok {
		t.Fatal("transient provider feedback must use bounded recovery, not direct terminalization")
	}
}

func TestRuntimeSemanticDriveNoDocumentUsesBoundedRequestRecovery(t *testing.T) {
	ctx := context.Background()
	hub := magicevent.NewHub(32)
	t.Cleanup(func() { hub.Terminate(ctx) })
	bootstrap := runtimeSemanticProviderOrderBootstrap()
	facts, err := bootstrap.InitialFacts("ws-v2", "run-v2")
	if err != nil {
		t.Fatal(err)
	}
	repository := &runtimeDriveRepository{}
	controller, err := runtime.NewRuntimeController(repository)
	if err != nil {
		t.Fatal(err)
	}
	aggregate, err := runtimeTestControllerInitialize(controller, ctx, facts, bootstrap.Definition, bootstrap.Requirements)
	if err != nil {
		t.Fatal(err)
	}
	aggregate.Facts.Resources.ProviderCeiling = &runtimecontract.ProviderCeiling{
		Selection:           runtimecontract.ProviderInferenceSelection{Target: aggregate.Facts.Activation.ProviderSelection.Target},
		ContextWindowTokens: 8192, ProviderMaxOutputTokens: 4096, EffectiveMaxOutputTokens: 2048,
		MaxInputTokens: 4096, MaxBytes: 65536, CapabilityRevision: "cap-1", ConfigurationRevision: "config-1",
	}
	catalog := runtimecontract.RuntimeOperationAdmissibility{PrerequisiteID: "semantic-file", OwnerModuleID: runtimecontract.RuntimeModuleFile, OperationKinds: []string{runtimecontract.StepKindFileEdit}, TargetRefs: []string{"target.txt"}, ObservedRevision: "file-revision-1"}
	catalog.SnapshotID = runtimecontract.StableRuntimeOperationAdmissibilitySnapshotID(catalog)
	aggregate.Facts.Resources.OperationAdmissibilities = []runtimecontract.RuntimeOperationAdmissibility{catalog}
	repository.aggregate = aggregate
	module := newRuntimeGroundedTargetSequenceModule(t, hub, repository)
	providerCalls := 0
	llmObserver := magicevent.NewSimpleObserver(runtimecontract.RuntimeModuleLLM, hub)
	llmObserver.Subscribe(llmevents.TopicRequestRuntimeCandidate, func(event magicevent.Event, result magicevent.Result) {
		providerCalls++
		command := event.Data().(llmevents.RequestRuntimeCandidateCommand)
		if command.DocumentKind != runtimecontract.RuntimeProviderDocumentSemanticPlan {
			t.Errorf("semantic empty-document request kind = %q", command.DocumentKind)
		}
		budget := command.SemanticContext.ExecutionBudget
		if err := budget.Validate(command.SemanticContext, command.SemanticManifest); err != nil {
			t.Fatalf("recovery request lost its budget snapshot: %v", err)
		}
		physical := budget.PhysicalDimensions[0]
		if physical.Confirmed+physical.Reserved+physical.Unknown != int64(providerCalls-1) || physical.Remaining != physical.Limit-int64(providerCalls-1) || budget.VisibleProofBatches[0].Used != 0 {
			t.Fatal("document recovery refunded physical use or invented a proof batch")
		}
		if command.SemanticCorrectionObservation != nil || command.SemanticCorrectionDirective != nil {
			t.Errorf("no-document recovery crossed into semantic correction: observation=%+v directive=%+v", command.SemanticCorrectionObservation, command.SemanticCorrectionDirective)
		}
		outcome := runtimeProviderFinalOutputMissingOutcome(command.ExpectedDocument)
		if providerCalls == 1 {
			outcome = runtimeProviderInvalidDocumentOutcome(command.ExpectedDocument, []byte("semantic prose"))
		}
		result.Set(runtimeProviderResultWithAuditForTest(command, llmevents.RequestRuntimeCandidateResult{
			DocumentKind: command.DocumentKind, RequestIdentity: command.RequestIdentity,
			ExpectedDocumentHash: command.ExpectedDocument.Hash,
			DocumentOutcome:      outcome,
		}), nil)
	})
	t.Cleanup(func() { llmObserver.Unsubscribe(llmevents.TopicRequestRuntimeCandidate) })

	started, err := module.driveRuntimeSemanticPlanning(ctx, aggregate)
	if err != nil {
		t.Fatal(err)
	}
	recovering, err := module.driveRuntimeSemanticPlanning(ctx, started)
	if err != nil {
		t.Fatal(err)
	}
	if providerCalls != 1 || recovering.SemanticPlanning.Attempt != 0 || recovering.SemanticPlanning.CorrectionDirective != nil || len(recovering.SemanticPlanning.Rejections) != 0 {
		t.Fatalf("semantic no-document response entered semantic correction: calls=%d aggregate=%+v", providerCalls, recovering)
	}
	failed, err := module.driveRuntimeSemanticPlanning(ctx, recovering)
	if err != nil {
		t.Fatal(err)
	}
	if providerCalls != 2 || failed.SemanticPlanning.Phase != runtimecontract.RuntimeSemanticPlanningFailed ||
		failed.Decision.State != runtimecontract.ConvergenceStateFailed || failed.Decision.Terminal == nil ||
		failed.Decision.Terminal.Code != "semantic_contract_failed" || failed.Facts.Failure == nil ||
		failed.Facts.Failure.Class != runtimecontract.FailureClassCandidateDocumentRecoveryExhausted ||
		failed.Facts.Failure.Code != "semantic_contract_failed" || failed.Facts.Failure.OriginalDiagnostic == nil ||
		failed.Facts.Failure.OriginalDiagnostic.OriginalCode != "semantic_document_recovery_exhausted" ||
		len(failed.CandidateAttempts) != 0 || failed.ActiveDispatch != nil || failed.Facts.Recovery != aggregate.Facts.Recovery {
		t.Fatalf("semantic no-document response did not exhaust request recovery: calls=%d phase=%s decision=%s terminal=%+v failure=%+v attempts=%d activeDispatch=%t recoveryChanged=%t sessions=%+v",
			providerCalls, failed.SemanticPlanning.Phase, failed.Decision.State, failed.Decision.Terminal, failed.Facts.Failure,
			len(failed.CandidateAttempts), failed.ActiveDispatch != nil, failed.Facts.Recovery != aggregate.Facts.Recovery, failed.CandidateRequestSessions)
	}
	if len(failed.CandidateRequestSessions) != 1 {
		t.Fatalf("semantic empty-document sessions = %+v", failed.CandidateRequestSessions)
	}
	session := failed.CandidateRequestSessions[0]
	if session.State != runtimecontract.RuntimeCandidateRequestSessionTerminal || session.ProviderSubmitted ||
		session.LastOutcome.Class != runtimecontract.RuntimeCandidateRequestOutcomeDocumentRecoveryExhausted ||
		session.DocumentRecoveryOutcomes != 2 || session.NextSequence != 3 || session.LastDocumentFraming == nil ||
		session.LastDocumentFraming.Disposition != runtimecontract.RuntimeProviderDocumentEmpty || session.ExpectedDocument == nil || session.ExpectedDocument.MaxRecoveryAttempts != 1 {
		t.Fatalf("semantic no-document recovery session = %+v", session)
	}

	reloaded, err := repository.Load(ctx, failed.Facts.WorkspaceID, failed.Facts.RunID)
	if err != nil {
		t.Fatal(err)
	}
	replayed, err := newRuntimeGroundedTargetSequenceModule(t, hub, repository).driveRuntimeSemanticPlanning(ctx, reloaded)
	if err != nil {
		t.Fatal(err)
	}
	if providerCalls != 2 || replayed.StateRevision != failed.StateRevision || replayed.Facts.Recovery != failed.Facts.Recovery {
		t.Fatalf("semantic empty-document terminal replayed provider or entered recovery: calls=%d aggregate=%+v", providerCalls, replayed)
	}
}

func TestRuntimeSemanticFalseUndeclaredPrerequisiteUsesCorrectionAcrossRestart(t *testing.T) {
	ctx := context.Background()
	hub := magicevent.NewHub(32)
	t.Cleanup(func() { hub.Terminate(ctx) })
	requirement := runtimecontract.RuntimeOwnerFactRequirement{
		OwnerModuleID: runtimecontract.RuntimeModuleShell,
		FactKind:      runtimecontract.RuntimeOwnerFactSelectableValidationSurface,
		OperationKind: runtimecontract.RuntimeBlockKindManagedValidationSession,
	}
	bootstrap := runtimeSemanticProviderOrderBootstrap()
	bootstrap.Definition.CapabilityContract = append(bootstrap.Definition.CapabilityContract, runtimecontract.RuntimeBlockKindManagedValidationSession)
	bootstrap.DefinitionFocuses[0].RequiredEvidenceKinds = runtimeTestNormalizeStrings(append(
		bootstrap.DefinitionFocuses[0].RequiredEvidenceKinds,
		runtimecontract.EvidenceKindValidation,
	))
	bootstrap.DefinitionFocuses[0].AcceptedStepKinds = runtimeTestNormalizeStrings(append(
		bootstrap.DefinitionFocuses[0].AcceptedStepKinds,
		runtimecontract.RuntimeBlockKindManagedValidationSession,
	))
	bootstrap.DefinitionFocuses[0].ValidationRecipeID = "recipe/managed-validation"
	bootstrap.DefinitionFocuses[0].RequiredOwnerFacts = []runtimecontract.RuntimeOwnerFactRequirement{requirement}
	bootstrap.DefinitionFocuses[0].OwnerFactConvergences = []runtimecontract.RuntimeOwnerFactConvergence{{Requirement: requirement, RequirePreexisting: true}}
	bootstrap = runtimeTestBootstrapWithReboundBindings(bootstrap)
	// This test exercises the provider's generic typed claim that a declared
	// owner fact is absent. The claim wire intentionally carries no CWI proof
	// hash, so retain the generic Definition requirement while the independent
	// Shell surface below still carries its exact CWI proof binding.
	bootstrap.DefinitionFocuses[0].RequiredOwnerFacts[0].ValidationProofRequirementHash = ""
	bootstrap.DefinitionFocuses[0].OwnerFactConvergences[0].Requirement.ValidationProofRequirementHash = ""
	facts, err := bootstrap.InitialFacts("ws-v2", "run-v2")
	if err != nil {
		t.Fatal(err)
	}
	repository := &runtimeDriveRepository{}
	controller, err := runtime.NewRuntimeController(repository)
	if err != nil {
		t.Fatal(err)
	}
	aggregate, err := runtimeTestControllerInitialize(controller, ctx, facts, bootstrap.Definition, bootstrap.Requirements)
	if err != nil {
		t.Fatal(err)
	}
	aggregate.Facts.Resources.ProviderCeiling = &runtimecontract.ProviderCeiling{
		Selection:           runtimecontract.ProviderInferenceSelection{Target: aggregate.Facts.Activation.ProviderSelection.Target},
		ContextWindowTokens: 8192, ProviderMaxOutputTokens: 4096, EffectiveMaxOutputTokens: 2048,
		MaxInputTokens: 4096, MaxBytes: 65536, CapabilityRevision: "cap-1", ConfigurationRevision: "config-1",
	}
	shellCatalog := runtimecontract.RuntimeOperationAdmissibility{
		PrerequisiteID: "semantic-shell", OwnerModuleID: runtimecontract.RuntimeModuleShell,
		OperationKinds: []string{runtimecontract.RuntimeBlockKindManagedValidationSession},
		TargetRefs:     []string{"workspace"}, ValidationRecipeRefs: []string{"recipe/managed-validation"},
		ValidationRecipes: []runtimecontract.RuntimeValidationRecipe{{ID: "recipe/managed-validation", Command: "true"}},
		ValidationSurfaces: []runtimecontract.RuntimeValidationSurface{{
			ID: "recipe/managed-validation", OwnerModuleID: runtimecontract.RuntimeModuleShell,
			OperationKind: runtimecontract.RuntimeBlockKindManagedValidationSession,
			Readiness:     runtimecontract.RuntimeValidationSurfaceReady, InputSchemaHash: "managed-validation-schema-v1",
			InputBindingRef: "managed-validation-input-v1", CheckRefs: []string{"check/managed-validation"},
			ProofApplicability: runtimecontract.RuntimeValidationProofDirect,
			EffectScope:        runtimecontract.RuntimeEffectEphemeralSession, IdempotencyClass: runtimecontract.RuntimeOperationIdempotencyAtMostOnce,
		}},
		OperationPolicies: []runtimecontract.RuntimeOperationPolicyFact{{
			ID: "managed-validation-policy", OwnerModuleID: runtimecontract.RuntimeModuleShell,
			OperationKind: runtimecontract.RuntimeBlockKindManagedValidationSession,
			EffectScope:   runtimecontract.RuntimeEffectEphemeralSession, IdempotencyClass: runtimecontract.RuntimeOperationIdempotencyAtMostOnce,
		}},
		ObservedRevision: "shell-catalog-v1",
	}
	shellCatalog.SnapshotID = runtimecontract.StableRuntimeOperationAdmissibilitySnapshotID(shellCatalog)
	fileCatalog := runtimecontract.RuntimeOperationAdmissibility{
		PrerequisiteID: "semantic-file", OwnerModuleID: runtimecontract.RuntimeModuleFile,
		OperationKinds: []string{runtimecontract.StepKindFileEdit}, TargetRefs: []string{"target.txt"}, ObservedRevision: "file-catalog-v1",
	}
	fileCatalog.SnapshotID = runtimecontract.StableRuntimeOperationAdmissibilitySnapshotID(fileCatalog)
	aggregate.Facts.Resources.OperationAdmissibilities = []runtimecontract.RuntimeOperationAdmissibility{fileCatalog, shellCatalog}
	aggregate.Facts, err = runtimeTestBindExactManagedValidationProofFacts(aggregate.Facts)
	if err != nil {
		t.Fatalf("bind false-gap validation owner proof: %v", err)
	}
	repository.aggregate = aggregate

	providerCalls := 0
	initialManifestHash, initialStablePrefixHash := "", ""
	llmObserver := magicevent.NewSimpleObserver(runtimecontract.RuntimeModuleLLM, hub)
	llmObserver.Subscribe(llmevents.TopicRequestRuntimeCandidate, func(event magicevent.Event, result magicevent.Result) {
		providerCalls++
		command := event.Data().(llmevents.RequestRuntimeCandidateCommand)
		if command.DocumentKind != runtimecontract.RuntimeProviderDocumentSemanticPlan || command.SemanticContext.PlanStep != runtimecontract.RuntimeSemanticPlanStepCoverageOrder {
			t.Errorf("false-gap test received unexpected provider command: %+v", command)
			return
		}
		var payload []byte
		var encodeErr error
		if command.CandidateAttempt == 0 {
			initialManifestHash, initialStablePrefixHash = command.SemanticManifest.Hash, command.StablePrefixHash
			gap := runtimecontract.RuntimeDefinitionGapProviderDocument{
				DocumentKind: runtimecontract.RuntimeProviderDocumentSemanticPlan, SchemaVersion: runtimecontract.RuntimeSemanticPlanDocumentSchemaCurrent,
				ManifestHash: command.SemanticManifest.Hash, DefinitionSeedHash: command.SemanticManifest.DefinitionSeedHash,
				ResultKind: runtimecontract.RuntimeDefinitionGapResultKind, PlanStep: runtimecontract.RuntimeSemanticPlanStepCoverageOrder,
				GapKind:           runtimecontract.RuntimeDefinitionGapUndeclaredPrerequisite,
				OffendingItemRefs: []string{string(command.SemanticManifest.CoverageItems[0].ID)},
				PrerequisiteClaims: []runtimecontract.RuntimeDefinitionGapPrerequisiteClaim{{
					CoverageWorkItemID: command.SemanticManifest.CoverageItems[0].ID, OwnerModuleID: requirement.OwnerModuleID,
					FactKind: requirement.FactKind, OperationKind: requirement.OperationKind,
				}},
				DiagnosticMessage: "No selectable validation surface is currently published.",
			}
			payload, encodeErr = json.Marshal(gap)
		} else {
			if command.CandidateAttempt != 1 || command.SemanticCorrectionObservation == nil || command.SemanticCorrectionDirective == nil ||
				command.SemanticManifest.Hash != initialManifestHash || command.StablePrefixHash != initialStablePrefixHash {
				t.Errorf("false gap did not preserve one typed correction: %+v", command)
				return
			}
			order := make([]common.CoverageWorkItemID, 0, len(command.SemanticManifest.CoverageItems))
			for _, item := range command.SemanticManifest.CoverageItems {
				order = append(order, item.ID)
			}
			payload, encodeErr = runtimecontract.EncodeRuntimeSemanticPlanPayloadWithManifest(command.SemanticManifest, runtimecontract.RuntimeSemanticPlanDocument{
				SchemaVersion: runtimecontract.RuntimeSemanticPlanDocumentSchemaCurrent,
				ManifestHash:  command.SemanticManifest.Hash, DefinitionSeedHash: command.SemanticManifest.DefinitionSeedHash,
				PlanStep: runtimecontract.RuntimeSemanticPlanStepCoverageOrder, CoverageOrder: order,
			})
		}
		if encodeErr != nil {
			t.Errorf("encode false-gap provider document: %v", encodeErr)
			return
		}
		result.Set(runtimeProviderResultWithAuditForTest(command, llmevents.RequestRuntimeCandidateResult{
			DocumentKind: command.DocumentKind, RequestIdentity: command.RequestIdentity,
			ExpectedDocumentHash: command.ExpectedDocument.Hash, DocumentOutcome: runtimeCompleteDocumentOutcome(command.ExpectedDocument, payload),
		}), nil)
	})
	t.Cleanup(func() { llmObserver.Unsubscribe(llmevents.TopicRequestRuntimeCandidate) })

	module := newRuntimeGroundedTargetSequenceModule(t, hub, repository)
	started, err := module.driveRuntimeSemanticPlanning(ctx, aggregate)
	if err != nil {
		t.Fatal(err)
	}
	correcting, err := module.driveRuntimeSemanticPlanning(ctx, started)
	if err != nil {
		t.Fatal(err)
	}
	if providerCalls == 0 {
		if correcting.SemanticPlanning.Failure != nil {
			t.Fatalf("semantic fixture failed before provider: %+v", *correcting.SemanticPlanning.Failure)
		}
		t.Fatalf("semantic fixture stopped before provider without a typed failure: phase=%q", correcting.SemanticPlanning.Phase)
	}
	if providerCalls != 1 || correcting.SemanticPlanning.Phase != runtimecontract.RuntimeSemanticPlanningCorrectionRequired ||
		correcting.SemanticPlanning.Attempt != 1 || correcting.SemanticPlanning.CorrectionDirective == nil ||
		len(correcting.SemanticPlanning.Rejections) != 1 || correcting.DefinitionClarification != nil ||
		correcting.Decision.State == runtimecontract.ConvergenceStateNeedGovernance || len(correcting.GovernanceRequests) != 0 ||
		correcting.ActiveDispatch != nil || len(correcting.CandidateAttempts) != 0 {
		t.Fatalf("false undeclared prerequisite escaped pure correction admission: calls=%d aggregate=%+v", providerCalls, correcting)
	}
	reloaded, err := repository.Load(ctx, correcting.Facts.WorkspaceID, correcting.Facts.RunID)
	if err != nil {
		t.Fatal(err)
	}
	accepted, err := newRuntimeGroundedTargetSequenceModule(t, hub, repository).driveRuntimeSemanticPlanning(ctx, reloaded)
	if err != nil {
		t.Fatal(err)
	}
	if providerCalls != 2 || accepted.SemanticPlanning.Phase != runtimecontract.RuntimeSemanticPlanningOrderAccepted ||
		accepted.SemanticPlanning.Attempt != 1 || len(accepted.SemanticPlanning.Rejections) != 1 ||
		accepted.DefinitionClarification != nil || accepted.Decision.State == runtimecontract.ConvergenceStateNeedGovernance ||
		len(accepted.GovernanceRequests) != 0 || accepted.ActiveDispatch != nil || len(accepted.CandidateAttempts) != 0 {
		t.Fatalf("false-gap correction did not resume the same semantic generation after restart: calls=%d aggregate=%+v", providerCalls, accepted)
	}
}

func TestRuntimeSemanticDriveBodyIdleExhaustionReloadsWithoutProviderReplay(t *testing.T) {
	ctx := context.Background()
	hub := magicevent.NewHub(32)
	t.Cleanup(func() { hub.Terminate(ctx) })
	bootstrap := runtimeSemanticProviderOrderBootstrap()
	facts, err := bootstrap.InitialFacts("ws-v2", "run-v2")
	if err != nil {
		t.Fatal(err)
	}
	facts.RecoveryPolicy.MaxProviderTransportAttempts = 1
	repository := &runtimeDriveRepository{}
	controller, err := runtime.NewRuntimeController(repository)
	if err != nil {
		t.Fatal(err)
	}
	aggregate, err := runtimeTestControllerInitialize(controller, ctx, facts, bootstrap.Definition, bootstrap.Requirements)
	if err != nil {
		t.Fatal(err)
	}
	aggregate.Facts.Resources.ProviderCeiling = &runtimecontract.ProviderCeiling{
		Selection:           runtimecontract.ProviderInferenceSelection{Target: aggregate.Facts.Activation.ProviderSelection.Target},
		ContextWindowTokens: 8192, ProviderMaxOutputTokens: 4096, EffectiveMaxOutputTokens: 2048,
		MaxInputTokens: 4096, MaxBytes: 65536, CapabilityRevision: "cap-1", ConfigurationRevision: "config-1",
	}
	catalog := runtimecontract.RuntimeOperationAdmissibility{PrerequisiteID: "semantic-file", OwnerModuleID: runtimecontract.RuntimeModuleFile, OperationKinds: []string{runtimecontract.StepKindFileEdit}, TargetRefs: []string{"target.txt"}, ObservedRevision: "file-revision-1"}
	catalog.SnapshotID = runtimecontract.StableRuntimeOperationAdmissibilitySnapshotID(catalog)
	aggregate.Facts.Resources.OperationAdmissibilities = []runtimecontract.RuntimeOperationAdmissibility{catalog}
	repository.aggregate = aggregate
	module := newRuntimeGroundedTargetSequenceModule(t, hub, repository)
	clock := time.Date(2026, 11, 23, 8, 0, 0, 0, time.UTC)
	module.nowFn = func() time.Time { return clock }
	wantDueAt := clock.Add(runtimecontract.RuntimeProviderTransportBackoff(1)).Format(time.RFC3339Nano)
	providerCalls := 0
	llmObserver := magicevent.NewSimpleObserver(runtimecontract.RuntimeModuleLLM, hub)
	llmObserver.Subscribe(llmevents.TopicRequestRuntimeCandidate, func(event magicevent.Event, result magicevent.Result) {
		providerCalls++
		command := event.Data().(llmevents.RequestRuntimeCandidateCommand)
		result.Set(runtimeProviderResultWithAuditForTest(command, llmevents.RequestRuntimeCandidateResult{
			DocumentKind: command.DocumentKind, RequestIdentity: command.RequestIdentity,
			ExpectedDocumentHash: command.ExpectedDocument.Hash,
			Feedback: runtimeProviderFeedbackForTest(t, command, runtimecontract.RuntimeCandidateFailure{
				Class: runtimecontract.RuntimeCandidateFailureClassProviderTransient, Code: "provider_body_idle_timeout",
				Signature: "semantic-provider-body-idle/exact", Reason: "semantic provider body became idle",
			}),
		}), nil)
	})
	t.Cleanup(func() { llmObserver.Unsubscribe(llmevents.TopicRequestRuntimeCandidate) })

	started, err := module.driveRuntimeSemanticPlanning(ctx, aggregate)
	if err != nil {
		t.Fatal(err)
	}
	pending, err := module.driveRuntimeSemanticPlanning(ctx, started)
	if err != nil {
		t.Fatal(err)
	}
	if providerCalls != 1 || pending.Facts.Recovery.ProviderTransportAttempts != 1 || len(pending.CandidateRequestSessions) != 1 || pending.CandidateRequestSessions[0].State != runtimecontract.RuntimeCandidateRequestSessionTransportPending || pending.CandidateRequestSessions[0].TransportRetryDueAt != wantDueAt || pending.Facts.Failure != nil {
		t.Fatalf("semantic body-idle did not consume one atomic recovery allowance: calls=%d aggregate=%+v", providerCalls, pending)
	}
	clock = clock.Add(time.Second)
	_, earlyErr := module.driveRuntimeSemanticPlanning(ctx, pending)
	var retryPending *runtimeProviderTransportRetryPendingError
	if !errors.As(earlyErr, &retryPending) || providerCalls != 1 || retryPending.DueAt != wantDueAt {
		t.Fatalf("semantic early retry err=%v calls=%d, want *runtimeProviderTransportRetryPendingError dueAt=%s", earlyErr, providerCalls, wantDueAt)
	}
	clock = clock.Add(time.Second)
	failed, err := module.driveRuntimeSemanticPlanning(ctx, pending)
	if err != nil {
		t.Fatal(err)
	}
	session := failed.CandidateRequestSessions[0]
	if providerCalls != 2 || failed.SemanticPlanning.Phase != runtimecontract.RuntimeSemanticPlanningFailed || failed.Decision.State != runtimecontract.ConvergenceStateFailed || failed.Facts.Failure == nil || failed.Facts.Failure.OriginalDiagnostic == nil || failed.Facts.Failure.OriginalDiagnostic.OriginalCode != "provider_body_idle_timeout" || failed.Facts.Failure.OriginalDiagnostic.Signature != "semantic-provider-body-idle/exact" || session.State != runtimecontract.RuntimeCandidateRequestSessionTerminal || session.TransportRetryDueAt != "" || session.LastOutcome.Class != runtimecontract.RuntimeCandidateRequestOutcomeProviderTransient || session.LastOutcome.Code != "provider_body_idle_timeout" || session.LastOutcome.Signature != "semantic-provider-body-idle/exact" || session.TransportOutcomes != 2 || len(failed.CandidateAttempts) != 0 || failed.ActiveDispatch != nil {
		t.Fatalf("semantic body-idle exhaustion lost exact atomic terminal: calls=%d aggregate=%+v", providerCalls, failed)
	}
	reloaded, err := repository.Load(ctx, failed.Facts.WorkspaceID, failed.Facts.RunID)
	if err != nil {
		t.Fatal(err)
	}
	restarted := newRuntimeGroundedTargetSequenceModule(t, hub, repository)
	replayed, err := restarted.driveRuntimeSemanticPlanning(ctx, reloaded)
	if err != nil {
		t.Fatal(err)
	}
	if providerCalls != 2 || replayed.StateRevision != failed.StateRevision || replayed.Facts.Failure == nil || replayed.Facts.Failure.OriginalDiagnostic == nil || replayed.Facts.Failure.OriginalDiagnostic.OriginalCode != "provider_body_idle_timeout" {
		t.Fatalf("semantic body-idle fresh reload replayed provider or changed failure: calls=%d aggregate=%+v", providerCalls, replayed)
	}
}

func TestRuntimeSemanticDriveMissingCatalogObservationReopensGenerationWithoutOwnerProbe(t *testing.T) {
	ctx := context.Background()
	hub := magicevent.NewHub(32)
	t.Cleanup(func() { hub.Terminate(ctx) })

	bootstrap := runtimeBootstrap()
	facts, err := bootstrap.InitialFacts("ws-v2", "run-v2")
	if err != nil {
		t.Fatal(err)
	}
	repository := &runtimeDriveRepository{}
	controller, err := runtime.NewRuntimeController(repository)
	if err != nil {
		t.Fatal(err)
	}
	aggregate, err := runtimeTestControllerInitialize(controller, ctx, facts, bootstrap.Definition, bootstrap.Requirements)
	if err != nil {
		t.Fatal(err)
	}
	aggregate = runtimeTestAggregateWithSemanticPlanning(t, aggregate)
	if aggregate.SemanticPlanning.Manifest == nil || aggregate.SemanticPlanning.Document == nil || len(aggregate.SemanticPlanning.Document.Proposals) == 0 {
		t.Fatalf("sealed semantic fixture has no proposal: %+v", aggregate.SemanticPlanning)
	}
	catalog := aggregate.SemanticPlanning.Manifest.OwnerCatalogs[0].Normalized()
	aggregate.Facts.Resources.OperationAdmissibilities = []runtimecontract.RuntimeOperationAdmissibility{catalog}
	// Deliberately omit the prerequisite observation. The sealed manifest is
	// therefore stale even though the admissibility catalog itself is present.
	aggregate.Facts.Resources.PrerequisiteObservations = nil
	repository.aggregate = aggregate

	workspaceObserver := magicevent.NewSimpleObserver(workspaceevents.CommandDestination, hub)
	workspaceObserver.Subscribe(workspaceevents.TopicWorkspaceCommandGet, func(_ magicevent.Event, result magicevent.Result) {
		result.Set(workspaceevents.WorkspaceResult{Workspace: &workspaceevents.Workspace{
			ID: "ws-v2", DeliverableDirectory: t.TempDir(), InternalDirectory: t.TempDir(),
		}}, nil)
	})
	t.Cleanup(func() { workspaceObserver.Unsubscribe(workspaceevents.TopicWorkspaceCommandGet) })

	ownerProbeCalls := 0
	fileObserver := magicevent.NewSimpleObserver(runtimecontract.RuntimeModuleFile, hub)
	fileObserver.Subscribe(fileevents.TopicProbeRuntimeSemanticProofFeasibility, func(_ magicevent.Event, result magicevent.Result) {
		ownerProbeCalls++
		result.Set(nil, nil)
	})
	t.Cleanup(func() { fileObserver.Unsubscribe(fileevents.TopicProbeRuntimeSemanticProofFeasibility) })

	module := newRuntimeGroundedTargetSequenceModule(t, hub, repository)
	proposal := aggregate.SemanticPlanning.Document.Proposals[0]
	beforeRevision := aggregate.StateRevision
	updated, err := module.probeRuntimeSemanticProposal(ctx, aggregate, proposal)
	if err != nil {
		t.Fatal(err)
	}
	if ownerProbeCalls != 0 {
		t.Fatalf("missing catalog observation called capability owner %d time(s)", ownerProbeCalls)
	}
	if updated.SemanticPlanning.Phase != runtimecontract.RuntimeSemanticPlanningRequired {
		t.Fatalf("missing observation did not reopen a fresh semantic generation: %+v", updated.SemanticPlanning)
	}
	if len(updated.SemanticPlanning.History) != 1 || updated.SemanticPlanning.History[0].Snapshot.Manifest == nil ||
		updated.SemanticPlanning.History[0].Snapshot.Manifest.Hash != aggregate.SemanticPlanning.Manifest.Hash {
		t.Fatalf("missing observation did not retain the retired generation: %+v", updated.SemanticPlanning.History)
	}
	if updated.StateRevision != beforeRevision+1 || updated.Facts.Recovery.PrerequisiteRefreshes != aggregate.Facts.Recovery.PrerequisiteRefreshes ||
		len(updated.PrerequisiteInvalidations) != len(aggregate.PrerequisiteInvalidations) {
		t.Fatalf("missing observation changed an unrelated recovery/invalidation ledger: before=%+v after=%+v", aggregate, updated)
	}
}

func TestRuntimeSemanticDriveFailsOnlyAfterPersistedCatalogRefreshBudgetIsExhausted(t *testing.T) {
	ctx := context.Background()
	hub := magicevent.NewHub(32)
	t.Cleanup(func() { hub.Terminate(ctx) })
	bootstrap := runtimeBootstrap()
	facts, err := bootstrap.InitialFacts("ws-v2", "run-v2")
	if err != nil {
		t.Fatal(err)
	}
	facts.RecoveryPolicy.MaxPrerequisiteRefreshes = 1
	facts.Resources.ProviderCeiling = &runtimecontract.ProviderCeiling{
		Selection: facts.Activation.ProviderSelection, ContextWindowTokens: 8192,
		ProviderMaxOutputTokens: 4096, EffectiveMaxOutputTokens: 4096,
		MaxInputTokens: 4096, MaxBytes: 65536, CapabilityRevision: "cap-1", ConfigurationRevision: "config-1",
	}
	facts.Recovery.PrerequisiteRefreshes = 1
	catalog := runtimecontract.RuntimeOperationAdmissibility{
		PrerequisiteID: "semantic-file", OwnerModuleID: runtimecontract.RuntimeModuleFile,
		OperationKinds: []string{runtimecontract.StepKindFileEdit}, TargetRefs: []string{"target.txt"}, ObservedRevision: "file-revision-1",
	}
	catalog.SnapshotID = runtimecontract.StableRuntimeOperationAdmissibilitySnapshotID(catalog)
	prerequisite := runtimecontract.RuntimePrerequisite{
		ID: catalog.PrerequisiteID, Kind: runtimecontract.PrerequisiteKindOperationAdmissibility,
		OwnerModuleID: runtimecontract.RuntimeModuleFile, RequiredCapabilities: []string{runtimecontract.StepKindFileEdit},
	}
	observation := runtimecontract.RuntimePrerequisiteObservation{
		PrerequisiteID: prerequisite.ID, Kind: prerequisite.Kind, OwnerModuleID: prerequisite.OwnerModuleID, ContentHash: catalog.SnapshotID,
		Dependencies: []runtimecontract.RuntimeFreshnessDependency{{
			Domain: runtimecontract.RuntimeResourceWorkspaceTree, OwnerModuleID: runtimecontract.RuntimeModuleFile,
			SubjectRef: "workspace_deliverable", Revision: catalog.ObservedRevision,
		}},
	}
	observation.ObservationID = runtimecontract.StableRuntimePrerequisiteObservationID(observation)
	facts.Resources.OperationAdmissibilities = []runtimecontract.RuntimeOperationAdmissibility{catalog}
	facts.Resources.PrerequisiteObservations = []runtimecontract.RuntimePrerequisiteObservation{observation}
	facts.Prerequisites.Satisfied = append(facts.Prerequisites.Satisfied, prerequisite)
	repository := &runtimeDriveRepository{}
	controller, err := runtime.NewRuntimeController(repository)
	if err != nil {
		t.Fatal(err)
	}
	aggregate, err := runtimeTestControllerInitialize(controller, ctx, facts, bootstrap.Definition, bootstrap.Requirements)
	if err != nil {
		t.Fatal(err)
	}
	manifest, err := runtimecontract.CompileRuntimeSemanticPlanManifest(
		aggregate.Facts.WorkspaceID, aggregate.Facts.RunID, aggregate.Definition, aggregate.Facts.DefinitionSeed,
		aggregate.Facts.DefinitionFocuses,
		aggregate.Facts.Activation.ExecutionContract, aggregate.Facts.Resources.OperationAdmissibilities,
	)
	if err != nil {
		t.Fatal(err)
	}
	proposal := runtimecontract.RuntimeSemanticProofProposal{
		CoverageWorkItemID: manifest.CoverageItems[0].ID, OwnerModuleID: runtimecontract.RuntimeModuleFile,
		OperationKind: runtimecontract.StepKindFileEdit,
		Target: runtimecontract.RuntimeOperationTargetAuthorization{
			Policy: runtimecontract.RuntimeOperationTargetPolicyExactTarget, ExactTargetRefs: []string{"target.txt"},
		},
		RequiredEvidenceKinds: []string{runtimecontract.EvidenceKindStateChange},
		RequiredEffectScopes:  []runtimecontract.RuntimeEffectScope{runtimecontract.RuntimeEffectWorkspaceDurable},
		DeclarationRef:        runtimecontract.RuntimeSemanticCurrentDeclarationRef(manifest.ProofObligations[0]),
	}
	order := runtimecontract.RuntimeSemanticPlanDocument{
		SchemaVersion: runtimecontract.RuntimeSemanticPlanDocumentSchemaCurrent, ManifestHash: manifest.Hash,
		DefinitionSeedHash: manifest.DefinitionSeedHash, PlanStep: runtimecontract.RuntimeSemanticPlanStepCoverageOrder,
		CoverageOrder: []common.CoverageWorkItemID{manifest.CoverageItems[0].ID},
	}
	if err := order.ValidateAgainstManifest(manifest); err != nil {
		t.Fatal(err)
	}
	stablePrefixHash := runtimecontract.StableRuntimeCandidatePrefixHashWithExecutionContract(aggregate.Definition, aggregate.Facts.Activation.ExecutionContract)
	logicalID := runtimeSemanticLogicalRequestID(aggregate, stablePrefixHash, manifest.Hash, "")
	result, err := controller.ApplyInternalEvent(ctx, runtime.RuntimeInternalEvent{
		Kind: runtime.RuntimeInternalEventSemanticPlanRequestStarted, Scope: runtime.RuntimeInternalEventScope{WorkspaceID: aggregate.Facts.WorkspaceID, RunID: aggregate.Facts.RunID}, Transaction: &runtime.RuntimeInternalTransactionPayload{SemanticManifest: &manifest, StablePrefixHash: stablePrefixHash, LogicalRequestID: logicalID},
	})
	if err != nil {
		t.Fatal(err)
	}
	aggregate = result.Aggregate
	expected, err := runtime.SemanticExpectedDocument(aggregate)
	if err != nil {
		t.Fatal(err)
	}
	aggregate, session, err := runtimeTestControllerEnsureCandidateRequestWithExpected(controller, ctx, aggregate.Facts.WorkspaceID, aggregate.Facts.RunID, stablePrefixHash, manifest.Hash, "", expected)
	if err != nil {
		t.Fatal(err)
	}
	physicalCallID := runtimecontract.StableRuntimeCandidatePhysicalCallID(session.LogicalRequestID, 1)
	aggregate, err = runtimeTestControllerMarkCandidateRequestSubmitted(controller, ctx, aggregate.Facts.WorkspaceID, aggregate.Facts.RunID, session.LogicalRequestID, 1, physicalCallID)
	if err != nil {
		t.Fatal(err)
	}
	aggregate, err = runtimeTestControllerCompleteCandidateDocument(controller, ctx, aggregate.Facts.WorkspaceID, aggregate.Facts.RunID, session.LogicalRequestID, physicalCallID)
	if err != nil {
		t.Fatal(err)
	}
	result, err = controller.ApplyInternalEvent(ctx, runtime.RuntimeInternalEvent{
		Kind: runtime.RuntimeInternalEventSemanticPlanEvaluated, Scope: runtime.RuntimeInternalEventScope{WorkspaceID: aggregate.Facts.WorkspaceID, RunID: aggregate.Facts.RunID}, Transaction: &runtime.RuntimeInternalTransactionPayload{SemanticDocument: &order, LogicalRequestID: session.LogicalRequestID},
	})
	if err != nil {
		t.Fatal(err)
	}
	aggregate = result.Aggregate
	batch, err := semanticplan.CompileFocusBatch(
		manifest, order, 0, "semantic-budget-proof-request", aggregate.Facts.Focus.CoverageWorkItemIDs,
		aggregate.SemanticPlanning.PendingCoverageIDs, 1,
	)
	if err != nil {
		t.Fatal(err)
	}
	result, err = controller.ApplyInternalEvent(ctx, runtime.RuntimeInternalEvent{
		Kind: runtime.RuntimeInternalEventSemanticPlanBatchCompiled, Scope: runtime.RuntimeInternalEventScope{WorkspaceID: aggregate.Facts.WorkspaceID, RunID: aggregate.Facts.RunID}, Transaction: &runtime.RuntimeInternalTransactionPayload{SemanticPlanBatch: &batch},
	})
	if err != nil {
		t.Fatal(err)
	}
	aggregate = result.Aggregate
	proof := runtimecontract.RuntimeSemanticPlanDocument{
		SchemaVersion: runtimecontract.RuntimeSemanticPlanDocumentSchemaCurrent, ManifestHash: manifest.Hash,
		DefinitionSeedHash: manifest.DefinitionSeedHash, PlanStep: runtimecontract.RuntimeSemanticPlanStepProofBatch,
		BatchID: batch.BatchID, BatchSequence: batch.Sequence,
		BatchCoverageWorkItemIDs: append([]common.CoverageWorkItemID(nil), batch.CoverageWorkItemIDs...),
		Proposals:                []runtimecontract.RuntimeSemanticProofProposal{proposal},
	}
	if err := proof.ValidateAgainstManifest(manifest); err != nil {
		t.Fatal(err)
	}
	result, err = controller.ApplyInternalEvent(ctx, runtime.RuntimeInternalEvent{
		Kind: runtime.RuntimeInternalEventSemanticPlanEvaluated, Scope: runtime.RuntimeInternalEventScope{WorkspaceID: aggregate.Facts.WorkspaceID, RunID: aggregate.Facts.RunID}, Transaction: &runtime.RuntimeInternalTransactionPayload{SemanticDocument: &proof, LogicalRequestID: batch.RequestLogicalID},
	})
	if err != nil {
		t.Fatal(err)
	}
	result, err = controller.ApplyInternalEvent(ctx, runtime.RuntimeInternalEvent{
		Kind: runtime.RuntimeInternalEventSemanticFeasibilityRequired, Scope: runtime.RuntimeInternalEventScope{WorkspaceID: aggregate.Facts.WorkspaceID, RunID: aggregate.Facts.RunID}, Authority: &runtime.RuntimeInternalAuthorityPayload{},
	})
	if err != nil {
		t.Fatal(err)
	}
	aggregate = result.Aggregate
	diagnostic := runtimecontract.RuntimeOriginalDiagnostic{
		SchemaVersion: runtimecontract.RuntimeOriginalDiagnosticSchemaCurrent, OwnerModuleID: runtimecontract.RuntimeModuleFile,
		OriginalClass: "semantic_feasibility", OriginalCode: "semantic_catalog_stale",
		OriginalMessage: "owner catalog remained stale after bounded refresh", Signature: "semantic-feasibility/file/budget-stale",
		ExpectedRevision: "file-revision-1", ObservedRevision: "file-revision-2",
	}
	feasibility := runtimecontract.RuntimeSemanticProofFeasibility{
		SchemaVersion: runtimecontract.RuntimeSemanticFeasibilitySchemaCurrent, ManifestHash: manifest.Hash,
		DefinitionSeedHash: manifest.DefinitionSeedHash, CoverageWorkItemID: proposal.CoverageWorkItemID,
		ProposalHash: runtimecontract.StableRuntimeSemanticProofProposalHash(proposal), OwnerModuleID: proposal.OwnerModuleID,
		CatalogSnapshotID: catalog.SnapshotID, CatalogObservationID: observation.ObservationID,
		Status: runtimecontract.RuntimeSemanticFeasibilityStale, ObservedRevision: "file-revision-2", OriginalDiagnostic: &diagnostic,
	}
	result, err = controller.ApplyInternalEvent(ctx, runtime.RuntimeInternalEvent{
		Kind: runtime.RuntimeInternalEventSemanticFeasibilityObserved, Scope: runtime.RuntimeInternalEventScope{WorkspaceID: aggregate.Facts.WorkspaceID, RunID: aggregate.Facts.RunID}, Authority: &runtime.RuntimeInternalAuthorityPayload{SemanticBatchID: aggregate.SemanticPlanning.FeasibilityBatchID, SemanticFeasibilities: []runtimecontract.RuntimeSemanticProofFeasibility{feasibility}},
	})
	if err != nil {
		t.Fatal(err)
	}
	aggregate = result.Aggregate
	module := newRuntimeGroundedTargetSequenceModule(t, hub, repository)
	failed, err := module.driveRuntimeSemanticPlanning(ctx, aggregate)
	if err != nil {
		t.Fatal(err)
	}
	if failed.SemanticPlanning.Phase != runtimecontract.RuntimeSemanticPlanningFailed || failed.SemanticPlanning.Failure == nil ||
		failed.SemanticPlanning.Failure.OriginalMessage != diagnostic.OriginalMessage || failed.Decision.Terminal == nil ||
		failed.Facts.Recovery.PrerequisiteRefreshes != 1 || len(failed.CandidateAttempts) != 0 || failed.ActiveDispatch != nil ||
		len(failed.PrerequisiteInvalidations) != 0 {
		t.Fatalf("semantic catalog refresh exhaustion lost diagnostic or created side effects: %+v", failed)
	}
}

// Use a real multi-item ordering choice to exercise provider session failure,
// correction and recovery. A singleton ordinary order belongs to the owner
// compiler and must neither consume a provider call nor create a fake session.
func runtimeSemanticProviderOrderBootstrap() runtimecontract.RuntimeBootstrap {
	b := runtimeBootstrap()
	b.CoverageItems = append(b.CoverageItems, runtimecontract.RuntimeCoverageItem{ID: "cwi-v3", SliceID: b.Slices[0].ID, SourceScope: "test", SourceID: "cwi-v3", TargetText: "independent second criterion", Order: 1})
	b.Slices[0].CoverageWorkItemIDs = append(b.Slices[0].CoverageWorkItemIDs, "cwi-v3")
	focus := b.DefinitionFocuses[0].Normalized()
	focus.ID = "focus-v3"
	focus.CoverageWorkItemIDs = []common.CoverageWorkItemID{"cwi-v3"}
	b.DefinitionFocuses = append(b.DefinitionFocuses, focus)
	return runtimeTestBootstrapWithReboundBindings(b)
}

func TestRuntimeSemanticDriveCompilesSingletonProofBatchWithoutProviderAndSealsWithOwnerProbe(t *testing.T) {
	ctx := context.Background()
	hub := magicevent.NewHub(32)
	t.Cleanup(func() { hub.Terminate(ctx) })
	bootstrap := runtimeBootstrap()
	bootstrap.Definition.CapabilityContract = []string{runtimecontract.RuntimeBlockKindManagedValidationSession}
	bootstrap.Slices[0].RequiredEvidenceKinds = []string{runtimecontract.EvidenceKindValidation}
	bootstrap.CoverageItems = []runtimecontract.RuntimeCoverageItem{{
		ID: "cwi-singleton-val", SliceID: bootstrap.Slices[0].ID, SourceScope: "dodItem", SourceID: "dod/singleton-val", Order: 1,
	}}
	bootstrap.Slices[0].CoverageWorkItemIDs = []common.CoverageWorkItemID{"cwi-singleton-val"}
	bootstrap.DefinitionFocuses = []runtimecontract.RuntimeDefinitionFocus{{
		ID: "focus-singleton-val", SliceID: bootstrap.Slices[0].ID,
		CoverageWorkItemIDs:    []common.CoverageWorkItemID{"cwi-singleton-val"},
		RequiredEvidenceKinds:  []string{runtimecontract.EvidenceKindValidation},
		AcceptedStepKinds:      []string{runtimecontract.RuntimeBlockKindManagedValidationSession},
		ValidationRecipeID:     "recipe/singleton-validation",
		RequiredCheckRefs:      []string{"check/singleton-validation"},
		AssessmentScope:        "dodItem",
		AssessmentID:           "dod/singleton-val",
		AssessmentText:         "singleton validation passes",
		EvidenceDeclarationRef: runtimecontract.CanonicalRuntimeDefinitionEvidenceDeclarationRef("dodItem", "dod/singleton-val"),
		RequireAssessment:      true,
	}}
	bootstrap.Requirements = nil
	bootstrap = runtimeTestBootstrapWithReboundBindings(bootstrap)

	facts, err := bootstrap.InitialFacts("ws-v2", "run-v2")
	if err != nil {
		t.Fatal(err)
	}
	facts.Focus.CoverageEvidenceBindings = nil
	facts.Capabilities = runtimecontract.RuntimeCapabilities{
		ValidationKinds: []string{runtimecontract.RuntimeBlockKindManagedValidationSession},
	}
	shellCatalog := runtimecontract.RuntimeOperationAdmissibility{
		PrerequisiteID:       "semantic-shell-singleton",
		OwnerModuleID:        runtimecontract.RuntimeModuleShell,
		OperationKinds:       []string{runtimecontract.RuntimeBlockKindManagedValidationSession},
		SelectorRefs:         []string{"workspace-validation-target"},
		ValidationRecipeRefs: []string{"recipe/singleton-validation"},
		ValidationRecipes:    []runtimecontract.RuntimeValidationRecipe{{ID: "recipe/singleton-validation", Command: "true"}},
		ValidationSurfaces: []runtimecontract.RuntimeValidationSurface{{
			ID: "recipe/singleton-validation", OwnerModuleID: runtimecontract.RuntimeModuleShell,
			OperationKind: runtimecontract.RuntimeBlockKindManagedValidationSession,
			Readiness:     runtimecontract.RuntimeValidationSurfaceReady, InputSchemaHash: "singleton-schema-v1", InputBindingRef: "singleton-input-v1",
			CheckRefs: []string{"check/singleton-validation"}, ProofApplicability: runtimecontract.RuntimeValidationProofDirect,
			EffectScope: runtimecontract.RuntimeEffectEphemeralSession, IdempotencyClass: runtimecontract.RuntimeOperationIdempotencyAtMostOnce,
		}},
		OperationPolicies: []runtimecontract.RuntimeOperationPolicyFact{{
			ID: "singleton-managed-val-policy", OwnerModuleID: runtimecontract.RuntimeModuleShell,
			OperationKind: runtimecontract.RuntimeBlockKindManagedValidationSession,
			EffectScope:   runtimecontract.RuntimeEffectEphemeralSession, IdempotencyClass: runtimecontract.RuntimeOperationIdempotencyAtMostOnce,
		}},
		ObservedRevision: "shell-catalog-singleton-v1",
	}
	shellCatalog.SnapshotID = runtimecontract.StableRuntimeOperationAdmissibilitySnapshotID(shellCatalog)
	facts.Resources.OperationAdmissibilities = []runtimecontract.RuntimeOperationAdmissibility{shellCatalog}
	facts, err = runtimeTestBindExactManagedValidationProofFacts(facts)
	if err != nil {
		t.Fatalf("bind singleton validation proof facts: %v", err)
	}
	shellCatalog = facts.Resources.OperationAdmissibilities[0]
	prereq := runtimecontract.RuntimePrerequisite{
		ID: shellCatalog.PrerequisiteID, Kind: runtimecontract.PrerequisiteKindOperationAdmissibility,
		OwnerModuleID: runtimecontract.RuntimeModuleShell, RequiredCapabilities: []string{runtimecontract.RuntimeBlockKindManagedValidationSession},
	}
	obs := runtimecontract.RuntimePrerequisiteObservation{
		PrerequisiteID: prereq.ID, Kind: prereq.Kind, OwnerModuleID: prereq.OwnerModuleID, ContentHash: shellCatalog.SnapshotID,
		Dependencies: []runtimecontract.RuntimeFreshnessDependency{{
			Domain: runtimecontract.RuntimeResourceOwnerCatalog, OwnerModuleID: runtimecontract.RuntimeModuleShell,
			SubjectRef: "shell_policy", Revision: shellCatalog.ObservedRevision,
		}},
	}
	obs.ObservationID = runtimecontract.StableRuntimePrerequisiteObservationID(obs)
	facts.Resources.PrerequisiteObservations = []runtimecontract.RuntimePrerequisiteObservation{obs}
	facts.Prerequisites.Satisfied = []runtimecontract.RuntimePrerequisite{prereq}
	facts.Resources.ProviderCeiling = &runtimecontract.ProviderCeiling{
		Selection:           runtimecontract.ProviderInferenceSelection{Target: facts.Activation.ProviderSelection.Target},
		ContextWindowTokens: 8192, ProviderMaxOutputTokens: 4096, EffectiveMaxOutputTokens: 2048,
		MaxInputTokens: 4096, MaxBytes: 65536, CapabilityRevision: "cap-1", ConfigurationRevision: "config-1",
	}

	repository := &runtimeDriveRepository{}
	controller, err := runtime.NewRuntimeController(repository)
	if err != nil {
		t.Fatal(err)
	}
	aggregate, err := runtimeTestControllerInitialize(controller, ctx, facts, bootstrap.Definition, bootstrap.Requirements)
	if err != nil {
		t.Fatal(err)
	}
	repository.aggregate = aggregate
	module := newRuntimeGroundedTargetSequenceModule(t, hub, repository)

	requestCount := 0
	llmObserver := magicevent.NewSimpleObserver(runtimecontract.RuntimeModuleLLM, hub)
	llmObserver.Subscribe(llmevents.TopicRequestRuntimeCandidate, func(_ magicevent.Event, result magicevent.Result) {
		requestCount++
		t.Errorf("unexpected LLM provider call during deterministic singleton proof-batch drive")
	})
	t.Cleanup(func() { llmObserver.Unsubscribe(llmevents.TopicRequestRuntimeCandidate) })

	workspaceObserver := magicevent.NewSimpleObserver(workspaceevents.CommandDestination, hub)
	workspaceObserver.Subscribe(workspaceevents.TopicWorkspaceCommandGet, func(_ magicevent.Event, result magicevent.Result) {
		result.Set(workspaceevents.WorkspaceResult{Workspace: &workspaceevents.Workspace{
			ID: aggregate.Facts.WorkspaceID, DeliverableDirectory: t.TempDir(), InternalDirectory: t.TempDir(),
		}}, nil)
	})
	t.Cleanup(func() { workspaceObserver.Unsubscribe(workspaceevents.TopicWorkspaceCommandGet) })

	ownerProbeCalls := 0
	shellObserver := magicevent.NewSimpleObserver(runtimecontract.RuntimeModuleShell, hub)
	shellObserver.Subscribe(shellevents.TopicProbeRuntimeSemanticProofFeasibility, func(event magicevent.Event, result magicevent.Result) {
		ownerProbeCalls++
		command := event.Data().(shellevents.ProbeRuntimeSemanticProofFeasibilityCommand)
		var checks []string
		for _, surface := range command.OwnerCatalog.ValidationSurfaces {
			if surface.ID == command.Proposal.ValidationRecipeID && len(surface.ProofRequirementBindings) > 0 {
				checks = append([]string(nil), surface.ProofRequirementBindings[0].RequiredCheckRefs...)
				break
			}
		}
		obsResult, obsErr := shellevents.NewRuntimeSemanticProofFeasibilityResult(
			command, runtimecontract.RuntimeSemanticFeasibilityFeasible, command.OwnerCatalog.ObservedRevision,
			nil, nil,
		)
		if obsErr != nil {
			t.Errorf("shell semantic feasibility result: %v", obsErr)
			return
		}
		obsResult.Observation.ValidationRecipeID = command.Proposal.ValidationRecipeID
		obsResult.Observation.RequiredCheckRefs = checks
		result.Set(obsResult, nil)
	})
	t.Cleanup(func() { shellObserver.Unsubscribe(shellevents.TopicProbeRuntimeSemanticProofFeasibility) })

	initialBudget := aggregate.ExecutionBudget
	current := aggregate
	for step := 0; step < 8 && current.SemanticPlanning.Phase != runtimecontract.RuntimeSemanticPlanningSealed; step++ {
		next, stepErr := module.driveRuntimeSemanticPlanning(ctx, current)
		if stepErr != nil {
			t.Fatalf("semantic drive step %d from phase %q failed: %v", step, current.SemanticPlanning.Phase, stepErr)
		}
		current = next
	}
	if current.SemanticPlanning.Phase != runtimecontract.RuntimeSemanticPlanningSealed ||
		requestCount != 0 ||
		ownerProbeCalls != 1 ||
		len(current.CandidateRequestSessions) != 0 ||
		current.SemanticPlanning.CompiledOrder == nil ||
		len(current.SemanticPlanning.CompiledProofBatches) != 1 ||
		current.SemanticPlanning.CompiledProofBatches[0].Rule != runtimecontract.RuntimeSemanticCompiledProofBatchRuleSingletonUniqueDirectValidationSurface ||
		!reflect.DeepEqual(current.ExecutionBudget, initialBudget) ||
		len(current.Facts.Focus.CoverageEvidenceBindings) != 1 {
		t.Fatalf("singleton proof batch drive did not seal with 0 LLM calls and 1 owner probe: phase=%q requests=%d probes=%d compiled=%+v bindings=%+v",
			current.SemanticPlanning.Phase, requestCount, ownerProbeCalls, current.SemanticPlanning.CompiledProofBatches, current.Facts.Focus.CoverageEvidenceBindings)
	}
}

func TestRuntimeSemanticDriveBatchesMultiProposalFeasibilityInOneCASAndStopsEarlyOnFailure(t *testing.T) {
	ctx := context.Background()
	hub := magicevent.NewHub(32)
	t.Cleanup(func() { hub.Terminate(ctx) })

	bootstrap := runtimeBootstrap()
	bootstrap.Definition.CapabilityContract = []string{runtimecontract.StepKindFileEdit, runtimecontract.RuntimeBlockKindManagedValidationSession}
	bootstrap.Slices[0].RequiredEvidenceKinds = []string{runtimecontract.EvidenceKindStateChange, runtimecontract.EvidenceKindValidation}
	bootstrap.DefinitionFocuses[0].RequiredEvidenceKinds = []string{runtimecontract.EvidenceKindStateChange, runtimecontract.EvidenceKindValidation}
	bootstrap.DefinitionFocuses[0].AcceptedStepKinds = []string{runtimecontract.StepKindFileEdit, runtimecontract.RuntimeBlockKindManagedValidationSession}
	bootstrap.DefinitionFocuses[0].ValidationRecipeID = "recipe/wave-drive-val"
	bootstrap.DefinitionFocuses[0].RequiredCheckRefs = []string{"check/wave-drive-val"}
	bootstrap.DefinitionFocuses[0].AssessmentScope = "dodItem"
	bootstrap.DefinitionFocuses[0].AssessmentID = "dod/wave-drive-val"
	bootstrap.DefinitionFocuses[0].AssessmentText = "wave drive validation passes"
	bootstrap.DefinitionFocuses[0].EvidenceDeclarationRef = runtimecontract.CanonicalRuntimeDefinitionEvidenceDeclarationRef("dodItem", "dod/wave-drive-val")
	bootstrap.Requirements = nil
	bootstrap = runtimeTestBootstrapWithReboundBindings(bootstrap)

	facts, err := bootstrap.InitialFacts("ws-v2", "run-v2")
	if err != nil {
		t.Fatal(err)
	}
	facts.Focus.CoverageEvidenceBindings = nil
	facts.Focus.TargetRefs = []string{"target.txt"}
	facts.Capabilities = runtimecontract.RuntimeCapabilities{
		StateChangeKinds: []string{runtimecontract.StepKindFileEdit},
		ValidationKinds:  []string{runtimecontract.RuntimeBlockKindManagedValidationSession},
	}
	fileCatalog := runtimecontract.RuntimeOperationAdmissibility{
		PrerequisiteID: "semantic-file-wave", OwnerModuleID: runtimecontract.RuntimeModuleFile,
		OperationKinds: []string{runtimecontract.StepKindFileEdit}, TargetRefs: []string{"target.txt"},
		OperationVariants: []runtimecontract.RuntimeOperationAdmissibilityVariant{{
			Kind: runtimecontract.StepKindFileEdit,
			AllowedTargetPolicies: []runtimecontract.RuntimeOperationTargetPolicy{
				runtimecontract.RuntimeOperationTargetPolicyExactTarget,
			},
		}},
		ObservedRevision: "file-rev-wave-drive-1",
	}
	fileCatalog.SnapshotID = runtimecontract.StableRuntimeOperationAdmissibilitySnapshotID(fileCatalog)
	shellCatalog := runtimecontract.RuntimeOperationAdmissibility{
		PrerequisiteID:       "semantic-shell-wave",
		OwnerModuleID:        runtimecontract.RuntimeModuleShell,
		OperationKinds:       []string{runtimecontract.RuntimeBlockKindManagedValidationSession},
		TargetRefs:           []string{"target.txt"},
		ValidationRecipeRefs: []string{"recipe/wave-drive-val"},
		ValidationRecipes:    []runtimecontract.RuntimeValidationRecipe{{ID: "recipe/wave-drive-val", Command: "true"}},
		ValidationSurfaces: []runtimecontract.RuntimeValidationSurface{{
			ID: "recipe/wave-drive-val", OwnerModuleID: runtimecontract.RuntimeModuleShell,
			OperationKind: runtimecontract.RuntimeBlockKindManagedValidationSession,
			Readiness:     runtimecontract.RuntimeValidationSurfaceReady, InputSchemaHash: "wave-drive-schema-v1", InputBindingRef: "wave-drive-input-v1",
			CheckRefs: []string{"check/wave-drive-val"}, ProofApplicability: runtimecontract.RuntimeValidationProofDirect,
			EffectScope: runtimecontract.RuntimeEffectEphemeralSession, IdempotencyClass: runtimecontract.RuntimeOperationIdempotencyAtMostOnce,
		}},
		OperationPolicies: []runtimecontract.RuntimeOperationPolicyFact{{
			ID: "wave-drive-managed-val-policy", OwnerModuleID: runtimecontract.RuntimeModuleShell,
			OperationKind: runtimecontract.RuntimeBlockKindManagedValidationSession,
			EffectScope:   runtimecontract.RuntimeEffectEphemeralSession, IdempotencyClass: runtimecontract.RuntimeOperationIdempotencyAtMostOnce,
		}},
		ObservedRevision: "shell-rev-wave-drive-1",
	}
	shellCatalog.SnapshotID = runtimecontract.StableRuntimeOperationAdmissibilitySnapshotID(shellCatalog)
	facts.Resources.OperationAdmissibilities = []runtimecontract.RuntimeOperationAdmissibility{fileCatalog, shellCatalog}
	facts, err = runtimeTestBindExactManagedValidationProofFacts(facts)
	if err != nil {
		t.Fatalf("bind wave drive proof facts: %v", err)
	}
	var reboundFile, reboundShell runtimecontract.RuntimeOperationAdmissibility
	for _, cat := range facts.Resources.OperationAdmissibilities {
		if cat.OwnerModuleID == runtimecontract.RuntimeModuleFile {
			reboundFile = cat
		} else if cat.OwnerModuleID == runtimecontract.RuntimeModuleShell {
			reboundShell = cat
		}
	}
	filePrereq := runtimeOperationAdmissibilityPrerequisite(reboundFile)
	fileObs := runtimeFileAdmissibilityObservation(reboundFile)
	shellPrereq := runtimecontract.RuntimePrerequisite{
		ID: reboundShell.PrerequisiteID, Kind: runtimecontract.PrerequisiteKindOperationAdmissibility,
		OwnerModuleID: runtimecontract.RuntimeModuleShell, RequiredCapabilities: []string{runtimecontract.RuntimeBlockKindManagedValidationSession},
	}
	shellObs := runtimecontract.RuntimePrerequisiteObservation{
		PrerequisiteID: shellPrereq.ID, Kind: shellPrereq.Kind, OwnerModuleID: shellPrereq.OwnerModuleID, ContentHash: reboundShell.SnapshotID,
		Dependencies: []runtimecontract.RuntimeFreshnessDependency{{
			Domain: runtimecontract.RuntimeResourceOwnerCatalog, OwnerModuleID: runtimecontract.RuntimeModuleShell,
			SubjectRef: "shell_policy", Revision: reboundShell.ObservedRevision,
		}},
	}
	shellObs.ObservationID = runtimecontract.StableRuntimePrerequisiteObservationID(shellObs)
	facts.Resources.PrerequisiteObservations = []runtimecontract.RuntimePrerequisiteObservation{fileObs, shellObs}
	facts.Prerequisites.Satisfied = []runtimecontract.RuntimePrerequisite{filePrereq, shellPrereq}
	facts.Resources.TargetSnapshots = []runtimecontract.TargetSnapshot{{
		TargetRef: "target.txt", ContentHash: "wave-drive-target-v1", ContentState: runtimecontract.SnapshotContentStateComplete,
	}}
	facts.Resources.ProviderCeiling = &runtimecontract.ProviderCeiling{
		Selection:           runtimecontract.ProviderInferenceSelection{Target: facts.Activation.ProviderSelection.Target},
		ContextWindowTokens: 8192, ProviderMaxOutputTokens: 4096, EffectiveMaxOutputTokens: 2048,
		MaxInputTokens: 4096, MaxBytes: 65536, CapabilityRevision: "cap-1", ConfigurationRevision: "config-1",
	}

	setupRepo := &runtimeDriveRepository{}
	controller, err := runtime.NewRuntimeController(setupRepo)
	if err != nil {
		t.Fatal(err)
	}
	aggregate, err := runtimeTestControllerInitialize(controller, ctx, facts, bootstrap.Definition, bootstrap.Requirements)
	if err != nil {
		t.Fatal(err)
	}
	setupRepo.aggregate = aggregate

	llmObserver := magicevent.NewSimpleObserver(runtimecontract.RuntimeModuleLLM, hub)
	llmObserver.Subscribe(llmevents.TopicPreflightRuntimeCandidate, func(event magicevent.Event, result magicevent.Result) {
		command := event.Data().(llmevents.PreflightRuntimeCandidateCommand)
		result.Set(withRuntimePreflightSnapshotForTest(command, llmevents.PreflightRuntimeCandidateResult{
			Transaction: command.Transaction, DocumentKind: command.DocumentKind,
			Feedback: runtimePreflightFeedbackForTest(t, command, ""),
		}), nil)
	})
	llmObserver.Subscribe(llmevents.TopicRequestRuntimeCandidate, func(event magicevent.Event, result magicevent.Result) {
		command := event.Data().(llmevents.RequestRuntimeCandidateCommand)
		item := command.SemanticManifest.CoverageItems[0]
		document := runtimecontract.RuntimeSemanticPlanDocument{
			SchemaVersion: runtimecontract.RuntimeSemanticPlanDocumentSchemaCurrent,
			ManifestHash:  command.SemanticManifest.Hash, DefinitionSeedHash: command.SemanticManifest.DefinitionSeedHash,
			PlanStep: command.SemanticContext.PlanStep,
		}
		if command.SemanticContext.PlanStep == runtimecontract.RuntimeSemanticPlanStepCoverageOrder {
			document.CoverageOrder = []common.CoverageWorkItemID{item.ID}
		} else {
			declRef := runtimecontract.RuntimeSemanticCurrentDeclarationRef(command.SemanticManifest.ProofObligations[0])
			document.BatchID = command.SemanticContext.BatchID
			document.BatchSequence = command.SemanticContext.BatchSequence
			document.BatchCoverageWorkItemIDs = append([]common.CoverageWorkItemID(nil), command.SemanticContext.BatchCoverageWorkItemIDs...)
			document.Proposals = []runtimecontract.RuntimeSemanticProofProposal{
				{
					CoverageWorkItemID: item.ID, OwnerModuleID: runtimecontract.RuntimeModuleFile, OperationKind: runtimecontract.StepKindFileEdit,
					Target: runtimecontract.RuntimeOperationTargetAuthorization{
						Policy: runtimecontract.RuntimeOperationTargetPolicyExactTarget, ExactTargetRefs: []string{"target.txt"},
					},
					RequiredEvidenceKinds: []string{runtimecontract.EvidenceKindStateChange},
					RequiredEffectScopes:  []runtimecontract.RuntimeEffectScope{runtimecontract.RuntimeEffectWorkspaceDurable},
					DeclarationRef:        declRef,
				},
				{
					CoverageWorkItemID: item.ID, OwnerModuleID: runtimecontract.RuntimeModuleShell, OperationKind: runtimecontract.RuntimeBlockKindManagedValidationSession,
					Target: runtimecontract.RuntimeOperationTargetAuthorization{
						Policy: runtimecontract.RuntimeOperationTargetPolicyExactTarget, ExactTargetRefs: []string{"target.txt"},
					},
					RequiredEvidenceKinds: []string{runtimecontract.EvidenceKindValidation},
					RequiredEffectScopes:  []runtimecontract.RuntimeEffectScope{runtimecontract.RuntimeEffectEphemeralSession},
					ValidationRecipeID:    "recipe/wave-drive-val",
					DeclarationRef:        declRef,
				},
			}
		}
		payload, encodeErr := runtimecontract.EncodeRuntimeSemanticPlanPayloadWithManifest(command.SemanticManifest, document)
		if encodeErr != nil {
			t.Errorf("encode semantic wave document: %v", encodeErr)
			return
		}
		result.Set(runtimeProviderResultWithAuditForTest(command, llmevents.RequestRuntimeCandidateResult{
			DocumentKind: command.DocumentKind, RequestIdentity: command.RequestIdentity,
			ExpectedDocumentHash: runtimeExpectedDocumentHash(command.ExpectedDocument),
			DocumentOutcome:      runtimeCompleteDocumentOutcome(command.ExpectedDocument, payload),
		}), nil)
	})
	t.Cleanup(func() {
		llmObserver.Unsubscribe(llmevents.TopicPreflightRuntimeCandidate)
		llmObserver.Unsubscribe(llmevents.TopicRequestRuntimeCandidate)
	})

	workspaceGets := 0
	workspaceObserver := magicevent.NewSimpleObserver(workspaceevents.CommandDestination, hub)
	workspaceObserver.Subscribe(workspaceevents.TopicWorkspaceCommandGet, func(_ magicevent.Event, result magicevent.Result) {
		workspaceGets++
		result.Set(workspaceevents.WorkspaceResult{Workspace: &workspaceevents.Workspace{
			ID: aggregate.Facts.WorkspaceID, DeliverableDirectory: t.TempDir(), InternalDirectory: t.TempDir(),
		}}, nil)
	})
	t.Cleanup(func() { workspaceObserver.Unsubscribe(workspaceevents.TopicWorkspaceCommandGet) })

	setupModule := newRuntimeGroundedTargetSequenceModule(t, hub, setupRepo)
	preWave := aggregate
	for step := 0; step < 8 && preWave.SemanticPlanning.Phase != runtimecontract.RuntimeSemanticPlanningFeasibilityRequired; step++ {
		next, stepErr := setupModule.driveRuntimeSemanticPlanning(ctx, preWave)
		if stepErr != nil {
			t.Fatalf("drive setup step %d from phase %q: %v", step, preWave.SemanticPlanning.Phase, stepErr)
		}
		preWave = next
	}
	if preWave.SemanticPlanning.Phase != runtimecontract.RuntimeSemanticPlanningFeasibilityRequired {
		t.Fatalf("did not reach FeasibilityRequired: phase=%q", preWave.SemanticPlanning.Phase)
	}

	returnInfeasibleOwner := ""
	fileProbeCalls, shellProbeCalls := 0, 0
	fileObserver := magicevent.NewSimpleObserver(runtimecontract.RuntimeModuleFile, hub)
	fileObserver.Subscribe(fileevents.TopicProbeRuntimeSemanticProofFeasibility, func(event magicevent.Event, result magicevent.Result) {
		fileProbeCalls++
		command := event.Data().(fileevents.ProbeRuntimeSemanticProofFeasibilityCommand)
		status := runtimecontract.RuntimeSemanticFeasibilityFeasible
		var diag *runtimecontract.RuntimeOriginalDiagnostic
		targets := append([]string(nil), command.Proposal.Target.ExactTargetRefs...)
		if returnInfeasibleOwner == runtimecontract.RuntimeModuleFile {
			status = runtimecontract.RuntimeSemanticFeasibilityInfeasible
			targets = nil
			diag = &runtimecontract.RuntimeOriginalDiagnostic{
				SchemaVersion: runtimecontract.RuntimeOriginalDiagnosticSchemaCurrent, OwnerModuleID: runtimecontract.RuntimeModuleFile,
				OriginalClass: "feasibility", OriginalCode: "target_missing", OriginalMessage: "target missing in wave", Signature: "file/target-missing",
			}
		}
		obsResult, obsErr := fileevents.NewRuntimeSemanticProofFeasibilityResult(command, status, command.OwnerCatalog.ObservedRevision, targets, diag)
		if obsErr != nil {
			t.Errorf("file semantic feasibility result: %v", obsErr)
			return
		}
		result.Set(obsResult, nil)
	})
	t.Cleanup(func() { fileObserver.Unsubscribe(fileevents.TopicProbeRuntimeSemanticProofFeasibility) })

	shellObserver := magicevent.NewSimpleObserver(runtimecontract.RuntimeModuleShell, hub)
	shellObserver.Subscribe(shellevents.TopicProbeRuntimeSemanticProofFeasibility, func(event magicevent.Event, result magicevent.Result) {
		shellProbeCalls++
		command := event.Data().(shellevents.ProbeRuntimeSemanticProofFeasibilityCommand)
		var checks []string
		for _, surface := range command.OwnerCatalog.ValidationSurfaces {
			if surface.ID == command.Proposal.ValidationRecipeID && len(surface.ProofRequirementBindings) > 0 {
				checks = append([]string(nil), surface.ProofRequirementBindings[0].RequiredCheckRefs...)
				break
			}
		}
		status := runtimecontract.RuntimeSemanticFeasibilityFeasible
		var diag *runtimecontract.RuntimeOriginalDiagnostic
		targets := append([]string(nil), command.Proposal.Target.ExactTargetRefs...)
		if returnInfeasibleOwner == runtimecontract.RuntimeModuleShell {
			status = runtimecontract.RuntimeSemanticFeasibilityInfeasible
			targets = nil
			checks = nil
			diag = &runtimecontract.RuntimeOriginalDiagnostic{
				SchemaVersion: runtimecontract.RuntimeOriginalDiagnosticSchemaCurrent, OwnerModuleID: runtimecontract.RuntimeModuleShell,
				OriginalClass: "feasibility", OriginalCode: "validation_surface_unavailable", OriginalMessage: "validation surface unavailable in wave", Signature: "shell/validation-surface-unavailable",
			}
		}
		obsResult, obsErr := shellevents.NewRuntimeSemanticProofFeasibilityResult(command, status, command.OwnerCatalog.ObservedRevision, targets, diag)
		if obsErr != nil {
			t.Errorf("shell semantic feasibility result: %v", obsErr)
			return
		}
		obsResult.Observation.ValidationRecipeID = command.Proposal.ValidationRecipeID
		obsResult.Observation.RequiredCheckRefs = checks
		result.Set(obsResult, nil)
	})
	t.Cleanup(func() { shellObserver.Unsubscribe(shellevents.TopicProbeRuntimeSemanticProofFeasibility) })

	t.Run("both_feasible_wave_one_cas_one_workspace_read", func(t *testing.T) {
		workspaceGets, fileProbeCalls, shellProbeCalls = 0, 0, 0
		returnInfeasibleOwner = ""
		countingRepo := &countingRuntimeSemanticDriveRepository{delegate: &runtimeDriveRepository{aggregate: preWave.CloneRaw()}}
		driveModule := newRuntimeGroundedTargetSequenceModule(t, hub, countingRepo)
		afterWave, waveErr := driveModule.driveRuntimeSemanticFeasibility(ctx, preWave.CloneRaw())
		if waveErr != nil {
			t.Fatal(waveErr)
		}
		if workspaceGets != 1 || fileProbeCalls != 1 || shellProbeCalls != 1 || countingRepo.saves != 1 ||
			len(afterWave.SemanticPlanning.Feasibilities) != 2 ||
			afterWave.SemanticPlanning.Phase != runtimecontract.RuntimeSemanticPlanningProofBatchFeasibilityComplete {
			t.Fatalf("semantic wave drive ws=%d file=%d shell=%d saves=%d phase=%q feas=%d",
				workspaceGets, fileProbeCalls, shellProbeCalls, countingRepo.saves, afterWave.SemanticPlanning.Phase, len(afterWave.SemanticPlanning.Feasibilities))
		}
	})

	t.Run("first_infeasible_stops_early_and_persists_one_cas", func(t *testing.T) {
		workspaceGets, fileProbeCalls, shellProbeCalls = 0, 0, 0
		returnInfeasibleOwner = preWave.SemanticPlanning.BatchDocuments[0].Proposals[0].OwnerModuleID
		countingRepo := &countingRuntimeSemanticDriveRepository{delegate: &runtimeDriveRepository{aggregate: preWave.CloneRaw()}}
		driveModule := newRuntimeGroundedTargetSequenceModule(t, hub, countingRepo)
		afterEarly, earlyErr := driveModule.driveRuntimeSemanticFeasibility(ctx, preWave.CloneRaw())
		if earlyErr != nil {
			t.Fatal(earlyErr)
		}
		totalProbes := fileProbeCalls + shellProbeCalls
		if workspaceGets != 1 || totalProbes != 1 || countingRepo.saves != 1 ||
			len(afterEarly.SemanticPlanning.Feasibilities) != 1 ||
			afterEarly.SemanticPlanning.Phase != runtimecontract.RuntimeSemanticPlanningFeasibilityRequired ||
			afterEarly.SemanticPlanning.Feasibilities[0].OwnerModuleID != returnInfeasibleOwner {
			t.Fatalf("semantic early-stop drive ws=%d totalProbes=%d (file=%d shell=%d) saves=%d phase=%q feas=%+v",
				workspaceGets, totalProbes, fileProbeCalls, shellProbeCalls, countingRepo.saves, afterEarly.SemanticPlanning.Phase, afterEarly.SemanticPlanning.Feasibilities)
		}
	})
}

func TestRuntimeSemanticImplementationIntentCorrectionConvergesAttempt1(t *testing.T) {
	runLoop := func(t *testing.T, failAttempt1 bool) {
		t.Helper()
		ctx := context.Background()
		hub := magicevent.NewHub(32)
		t.Cleanup(func() { hub.Terminate(ctx) })

		bootstrap := runtimeBootstrap()
		policy := runtimecontract.RuntimeImplementationWorkPolicy{
			ProtocolRef:              runtimecontract.RuntimeImplementationWorkProtocolV1,
			OwnerModuleID:            runtimecontract.RuntimeModuleFile,
			AllowedOperations:        []runtimecontract.RuntimeOperationVariantRef{{Kind: runtimecontract.StepKindFileEdit}},
			AllowedTargetPolicies:    []runtimecontract.RuntimeOperationTargetPolicy{runtimecontract.RuntimeOperationTargetPolicyExistingOwnerScope},
			TargetSelectorRef:        runtimecontract.RuntimeImplementationWorkFileWorkspaceDeliverableSelectorRef,
			TargetSelectorOwnerRef:   "profile/work",
			TargetSelectorSubjectRef: "implementation",
			MaxRepeatedWorkStates:    2,
			MaxTargetsPerRound:       1,
			RequireFreshObservation:  true,
			RequireFreshValidation:   true,
			ProtectValidationInputs:  true,
		}
		bootstrap.Definition.CapabilityContract = append(bootstrap.Definition.CapabilityContract, runtimecontract.StepKindFileEdit, runtimecontract.RuntimeBlockKindManagedValidationSession)
		bootstrap.Slices[0].RequiredEvidenceKinds = []string{runtimecontract.EvidenceKindValidation}
		bootstrap.CoverageItems[0].SourceScope = "dodItem"
		bootstrap.CoverageItems[0].SourceID = "dod/015"
		bootstrap.CoverageItems[0].TargetText = "RSS <= 30MB"
		item := bootstrap.CoverageItems[0]
		inventory := (runtimecontract.RuntimeSourceObligationInventory{
			SchemaVersion:      runtimecontract.RuntimeSourceObligationInventorySchemaCurrent,
			CandidateHash:      "candidate-015",
			SpecificationHash:  "spec-015",
			DefinitionRevision: bootstrap.Definition.Revision,
			StartupInputHash:   bootstrap.Definition.StartupInputHash,
			Sources: []runtimecontract.RuntimeDefinitionSource{
				{CandidateItemRef: "goal-source", ItemRef: "formal-goal", SourceScope: "goal", SourceID: "goal", Text: bootstrap.Definition.GoalDefinition},
				{CandidateItemRef: "dod-source", ItemRef: "formal-dod", SourceScope: item.SourceScope, SourceID: item.SourceID, Text: item.TargetText},
			},
			Requirements: []runtimecontract.RuntimeSourceRequirement{{
				ID: "req-015", DimensionID: "dim-015", Required: true, SourceKind: "USER_EXPLICIT", SourceItemRefs: []string{"dod-source"}, Text: "RSS <= 30MB",
			}},
			Obligations: []runtimecontract.RuntimeSourceObligation{{
				ID: "obl-015", RequirementID: "req-015", DoDItemRefs: []string{"dod-source"}, Text: "RSS <= 30MB",
			}},
			Verifications: []runtimecontract.RuntimeSourceVerification{{
				ID: "ver-015", ObligationID: "obl-015", Declaration: "DoD-015", ProfileID: "work", EvidenceRequirementID: "*", Scope: item.SourceScope,
			}},
		}).WithHash()
		checks, err := runtimecontract.CompileRuntimeSourceObligationChecks(inventory, item)
		if err != nil {
			t.Fatal(err)
		}
		if len(checks) != 1 {
			t.Fatalf("expected 1 compiled source obligation check, got %d", len(checks))
		}
		check := checks[0]
		bootstrap.Definition.SourceObligations = &inventory
		bootstrap.CoverageItems[0].SourceObligationChecks = checks
		bootstrap.Activation.ExecutionContract.ProfileContracts = []runtimecontract.RuntimeProfileContract{{
			ID: "work",
			EvidenceRequirements: []runtimecontract.RuntimeProfileEvidenceRequirement{{
				ID:                       "*",
				Scope:                    "dodItem",
				RequiredEvidenceKinds:    []string{runtimecontract.EvidenceKindValidation},
				AcceptedStepKinds:        []string{runtimecontract.RuntimeBlockKindManagedValidationSession},
				ImplementationWorkPolicy: &policy,
			}},
		}}
		bootstrap.DefinitionFocuses[0].RequiredEvidenceKinds = []string{runtimecontract.EvidenceKindValidation}
		bootstrap.DefinitionFocuses[0].AcceptedStepKinds = []string{runtimecontract.RuntimeBlockKindManagedValidationSession}
		bootstrap.DefinitionFocuses[0].ValidationRecipeID = "recipe/015"
		bootstrap.DefinitionFocuses[0].ImplementationWorkPolicy = &policy
		bootstrap.Requirements = append(bootstrap.Requirements,
			runtimecontract.RuntimeRequirement{
				Kind: runtimecontract.PrerequisiteKindManifest, OwnerModuleID: runtimecontract.RuntimeModuleFile,
			},
			runtimecontract.RuntimeRequirement{
				Kind: runtimecontract.PrerequisiteKindOperationAdmissibility, OwnerModuleID: runtimecontract.RuntimeModuleFile,
				RequiredCapabilities: []string{runtimecontract.StepKindFileEdit},
			},
			runtimecontract.RuntimeRequirement{
				Kind: runtimecontract.PrerequisiteKindOperationAdmissibility, OwnerModuleID: runtimecontract.RuntimeModuleShell,
				RequiredCapabilities: []string{runtimecontract.RuntimeBlockKindManagedValidationSession},
			},
		)
		bootstrap = runtimeTestBootstrapWithReboundBindings(bootstrap)
		if err := bootstrap.Validate(); err != nil {
			t.Fatal(err)
		}

		facts, err := bootstrap.InitialFacts("ws-v2", "run-v2")
		if err != nil {
			t.Fatal(err)
		}
		repository := &runtimeDriveRepository{}
		controller, err := runtime.NewRuntimeController(repository)
		if err != nil {
			t.Fatal(err)
		}
		aggregate, err := runtimeTestControllerInitialize(controller, ctx, facts, bootstrap.Definition, bootstrap.Requirements)
		if err != nil {
			t.Fatal(err)
		}
		var filePrereqID, shellPrereqID string
		manifestPrereqID := "manifest-work"
		for _, p := range aggregate.Facts.Prerequisites.Pending {
			aggregate.Facts.Prerequisites.Satisfied = append(aggregate.Facts.Prerequisites.Satisfied, p)
			if p.Kind == runtimecontract.PrerequisiteKindOperationAdmissibility && p.OwnerModuleID == runtimecontract.RuntimeModuleFile {
				filePrereqID = p.ID
			}
			if p.Kind == runtimecontract.PrerequisiteKindOperationAdmissibility && p.OwnerModuleID == runtimecontract.RuntimeModuleShell {
				shellPrereqID = p.ID
			}
			if p.Kind == runtimecontract.PrerequisiteKindManifest && p.OwnerModuleID == runtimecontract.RuntimeModuleFile {
				manifestPrereqID = p.ID
			}
		}
		aggregate.Facts.Prerequisites.Pending = nil
		aggregate.Facts.Capabilities.StateChangeKinds = []string{runtimecontract.StepKindFileEdit}
		aggregate.Facts.Capabilities.ValidationKinds = []string{runtimecontract.RuntimeBlockKindManagedValidationSession}
		aggregate.Facts.Resources.ProviderCeiling = &runtimecontract.ProviderCeiling{
			Selection:           runtimecontract.ProviderInferenceSelection{Target: aggregate.Facts.Activation.ProviderSelection.Target},
			ContextWindowTokens: 8192, ProviderMaxOutputTokens: 4096, EffectiveMaxOutputTokens: 2048,
			MaxInputTokens: 4096, MaxBytes: 65536, CapabilityRevision: "cap-1", ConfigurationRevision: "config-1",
		}
		fileCatalog := runtimecontract.RuntimeOperationAdmissibility{
			PrerequisiteID: filePrereqID, OwnerModuleID: runtimecontract.RuntimeModuleFile,
			OperationKinds: []string{runtimecontract.StepKindFileEdit}, TargetRefs: []string{"target.txt"},
			SelectorRefs: []string{runtimecontract.RuntimeImplementationWorkFileWorkspaceDeliverableSelectorRef}, ObservedRevision: "file-catalog-v1",
		}
		fileCatalog.SnapshotID = runtimecontract.StableRuntimeOperationAdmissibilitySnapshotID(fileCatalog)
		shellCatalog := runtimecontract.RuntimeOperationAdmissibility{
			PrerequisiteID: shellPrereqID, OwnerModuleID: runtimecontract.RuntimeModuleShell,
			OperationKinds: []string{runtimecontract.RuntimeBlockKindManagedValidationSession}, TargetRefs: []string{"target.txt"},
			ObservedRevision: "shell-catalog-v1",
		}
		shellCatalog.SnapshotID = runtimecontract.StableRuntimeOperationAdmissibilitySnapshotID(shellCatalog)
		fileCatObs := runtimecontract.RuntimePrerequisiteObservation{
			PrerequisiteID: filePrereqID, Kind: runtimecontract.PrerequisiteKindOperationAdmissibility, OwnerModuleID: runtimecontract.RuntimeModuleFile, ContentHash: fileCatalog.SnapshotID,
			Dependencies: []runtimecontract.RuntimeFreshnessDependency{{OwnerModuleID: runtimecontract.RuntimeModuleFile, Domain: runtimecontract.RuntimeResourceWorkspaceTree, SubjectRef: "workspace_deliverable", Revision: "file-catalog-v1"}},
		}
		fileCatObs.ObservationID = runtimecontract.StableRuntimePrerequisiteObservationID(fileCatObs)
		shellCatObs := runtimecontract.RuntimePrerequisiteObservation{
			PrerequisiteID: shellPrereqID, Kind: runtimecontract.PrerequisiteKindOperationAdmissibility, OwnerModuleID: runtimecontract.RuntimeModuleShell, ContentHash: shellCatalog.SnapshotID,
			Dependencies: []runtimecontract.RuntimeFreshnessDependency{{OwnerModuleID: runtimecontract.RuntimeModuleShell, Domain: runtimecontract.RuntimeResourceOwnerCatalog, SubjectRef: "managed_validation_session", Revision: "shell-catalog-v1"}},
		}
		shellCatObs.ObservationID = runtimecontract.StableRuntimePrerequisiteObservationID(shellCatObs)
		manifestObs := runtimecontract.RuntimePrerequisiteObservation{
			PrerequisiteID: manifestPrereqID, Kind: runtimecontract.PrerequisiteKindManifest, OwnerModuleID: runtimecontract.RuntimeModuleFile, ContentHash: "file-catalog-v1",
			Dependencies: []runtimecontract.RuntimeFreshnessDependency{{OwnerModuleID: runtimecontract.RuntimeModuleFile, Domain: runtimecontract.RuntimeResourceWorkspaceTree, SubjectRef: "workspace_deliverable", Revision: "file-catalog-v1"}},
		}
		manifestObs.ObservationID = runtimecontract.StableRuntimePrerequisiteObservationID(manifestObs)
		aggregate.Facts.Resources.Manifest = &runtimecontract.WorkspaceManifest{Revision: "file-catalog-v1", TargetRefs: []string{"target.txt"}}
		aggregate.Facts.Resources.OperationAdmissibilities = []runtimecontract.RuntimeOperationAdmissibility{fileCatalog, shellCatalog}
		aggregate.Facts.Resources.PrerequisiteObservations = []runtimecontract.RuntimePrerequisiteObservation{manifestObs, fileCatObs, shellCatObs}
		aggregate.Facts, aggregate.Decision, err = runtime.ReduceRuntimeStateWithDirective(aggregate.Facts, nil)
		if err != nil {
			t.Fatal(err)
		}
		scopeRequest, err := runtimecontract.CompileRuntimeImplementationWorkScopeRequest(
			facts.WorkspaceID, facts.RunID, aggregate.Decision.AuthoritySnapshot.ID,
			bootstrap.DefinitionSeed, []runtimecontract.RuntimeDefinitionFocus{bootstrap.DefinitionFocuses[0]},
			bootstrap.Activation.ExecutionContract.ProfileContracts, bootstrap.DefinitionSeed.CoverageItems[0].ID,
			runtimecontract.RuntimeWorkspaceManifestBinding{Manifest: runtimecontract.WorkspaceManifest{Revision: "file-catalog-v1", TargetRefs: []string{"target.txt"}}, Observation: manifestObs},
		)
		if err != nil {
			t.Fatal(err)
		}
		selection := runtimecontract.RuntimeTargetSelection{
			PrerequisiteID: scopeRequest.RequestID, OwnerModuleID: policy.OwnerModuleID, TargetRole: "implementation_work",
			SelectorRef: policy.TargetSelectorRef, SelectorOwnerRef: policy.TargetSelectorOwnerRef, SelectorSubjectRef: policy.TargetSelectorSubjectRef,
			SelectorCandidateRefs: policy.TargetSelectorCandidateRefs, Disposition: runtimecontract.RuntimeTargetSelectionSelected,
			TargetRefs: []string{"target.txt"}, CandidateTargetRefs: []string{"target.txt"}, CandidateCount: 1, ObservedRevision: "file-catalog-v1",
		}
		selection.SnapshotID = runtimecontract.StableRuntimeTargetSelectionSnapshotID(selection)
		selObs := runtimecontract.RuntimePrerequisiteObservation{
			PrerequisiteID: scopeRequest.RequestID, Kind: runtimecontract.PrerequisiteKindTargetSelection, OwnerModuleID: policy.OwnerModuleID, ContentHash: selection.SnapshotID,
			Dependencies: []runtimecontract.RuntimeFreshnessDependency{{OwnerModuleID: runtimecontract.RuntimeModuleFile, Domain: runtimecontract.RuntimeResourceWorkspaceTree, SubjectRef: "workspace_deliverable", Revision: "file-catalog-v1"}},
		}
		selObs.ObservationID = runtimecontract.StableRuntimePrerequisiteObservationID(selObs)
		if err := runtimecontract.ValidateRuntimeImplementationWorkInputCatalogs(aggregate.Facts, aggregate.Definition.CapabilityContract); err != nil {
			t.Fatal(err)
		}
		scopeObs := runtimecontract.RuntimeImplementationWorkScopeObservation{
			Request: scopeRequest, Selection: selection, Observation: selObs,
			Content: &runtimecontract.RuntimeImplementationWorkContent{
				ProtocolRef: runtimecontract.RuntimeImplementationWorkContentV1, ManifestRevision: "file-catalog-v1",
				Snapshots: []runtimecontract.TargetSnapshot{{TargetRef: "target.txt", Content: "package main\n", ContentHash: runtimecontract.RuntimeValidationInputContentHash("package main\n"), ContentState: runtimecontract.SnapshotContentStateComplete, Size: 13}},
			},
		}
		manifest, err := runtimecontract.CompileRuntimeSemanticImplementationPurposeManifest(
			facts.WorkspaceID, facts.RunID, bootstrap.Definition, bootstrap.DefinitionSeed,
			[]runtimecontract.RuntimeDefinitionFocus{bootstrap.DefinitionFocuses[0]}, bootstrap.Activation.ExecutionContract,
			[]runtimecontract.RuntimeOperationAdmissibility{fileCatalog, shellCatalog},
			runtimecontract.RuntimeImplementationWorkScopePreview{Request: scopeRequest, Observation: &scopeObs}, nil, nil, nil,
		)
		if err != nil {
			t.Fatal(err)
		}
		repository.aggregate = aggregate

		providerCalls := 0
		var seenDirective *runtimecontract.RuntimeSemanticCorrectionDirective
		llmObserver := magicevent.NewSimpleObserver(runtimecontract.RuntimeModuleLLM, hub)
		llmObserver.Subscribe(llmevents.TopicPreflightRuntimeCandidate, func(event magicevent.Event, result magicevent.Result) {
			command := event.Data().(llmevents.PreflightRuntimeCandidateCommand)
			result.Set(withRuntimePreflightSnapshotForTest(command, llmevents.PreflightRuntimeCandidateResult{
				Transaction: command.Transaction, DocumentKind: command.DocumentKind,
				Feedback: runtimePreflightFeedbackForTest(t, command, ""),
			}), nil)
		})
		llmObserver.Subscribe(llmevents.TopicRequestRuntimeCandidate, func(event magicevent.Event, result magicevent.Result) {
			providerCalls++
			command := event.Data().(llmevents.RequestRuntimeCandidateCommand)
			order := []common.CoverageWorkItemID{command.SemanticManifest.CoverageItems[0].ID}
			var ref string
			var diagMsg any
			if command.CandidateAttempt == 0 {
				// Simulate cwi-015 defect: provider uses declarationRef instead of check.CheckRef.
				ref = command.SemanticManifest.ProofObligations[0].DeclarationRef
			} else {
				if command.SemanticCorrectionDirective == nil || len(command.SemanticCorrectionDirective.Violations) == 0 {
					t.Errorf("attempt 1 missing SemanticCorrectionDirective: %+v", command)
					return
				}
				cloned := command.SemanticCorrectionDirective.Clone()
				seenDirective = &cloned
				if failAttempt1 {
					ref = command.SemanticManifest.ProofObligations[0].DeclarationRef
					diagMsg = "invalid non-null message"
				} else {
					ref = command.SemanticCorrectionDirective.Violations[0].Required[0]
				}
			}
			raw, mErr := json.Marshal(map[string]any{
				"documentKind":             runtimecontract.RuntimeProviderDocumentSemanticPlan,
				"schemaVersion":            runtimecontract.RuntimeSemanticPlanDocumentSchemaCurrent,
				"manifestHash":             command.SemanticManifest.Hash,
				"definitionSeedHash":       command.SemanticManifest.DefinitionSeedHash,
				"planStep":                 runtimecontract.RuntimeSemanticPlanStepCoverageOrder,
				"coverageOrder":            order,
				"proposals":                []any{},
				"batchId":                  nil,
				"batchSequence":            nil,
				"batchCoverageWorkItemIds": nil,
				"implementationPurpose":    string(runtimecontract.RuntimeImplementationWorkPurposeEffect),
				"implementationIntent": map[string]any{
					"remainingWork":           "implement bounded RSS goal",
					"reason":                  "original criterion pending",
					"requirementReviews":      []map[string]any{{"requirementRef": ref, "workRequired": true}},
					"selectedRequirementRefs": []string{ref},
				},
				"diagnosticMessage": diagMsg,
			})
			if mErr != nil {
				t.Errorf("marshal provider doc: %v", mErr)
				return
			}
			result.Set(runtimeProviderResultWithAuditForTest(command, llmevents.RequestRuntimeCandidateResult{
				DocumentKind:         command.DocumentKind,
				RequestIdentity:      command.RequestIdentity,
				ExpectedDocumentHash: runtimeExpectedDocumentHash(command.ExpectedDocument),
				DocumentOutcome:      runtimeCompleteDocumentOutcome(command.ExpectedDocument, raw),
			}), nil)
		})
		t.Cleanup(func() {
			llmObserver.Unsubscribe(llmevents.TopicPreflightRuntimeCandidate)
			llmObserver.Unsubscribe(llmevents.TopicRequestRuntimeCandidate)
		})

		module := newRuntimeGroundedTargetSequenceModule(t, hub, repository)
		agg := repository.aggregate.CloneRaw()
		agg.ImplementationWork.ScopePreview = &runtimecontract.RuntimeImplementationWorkScopePreview{Request: scopeRequest, Observation: &scopeObs}
		stablePrefixHash := runtimecontract.StableRuntimeCandidatePrefixHashWithExecutionContract(agg.Definition, agg.Facts.Activation.ExecutionContract)
		agg.SemanticPlanning = runtimecontract.RuntimeSemanticPlanningLedger{
			SchemaVersion:      runtimecontract.RuntimeSemanticPlanningLedgerSchemaCurrent,
			DefinitionSeedHash: bootstrap.DefinitionSeed.Hash,
			Manifest:           &manifest,
			Phase:              runtimecontract.RuntimeSemanticPlanningRequestOpen,
			Attempt:            0,
			StablePrefixHash:   stablePrefixHash,
		}
		reqHash, reqErr := runtime.SemanticRequestIdentityHash(agg.SemanticPlanning)
		if reqErr != nil {
			t.Fatal(reqErr)
		}
		agg.SemanticPlanning.LogicalRequestID = runtimeSemanticLogicalRequestID(agg, stablePrefixHash, manifest.Hash, reqHash)
		if err := agg.Validate(); err != nil {
			t.Fatal(err)
		}
		repository.aggregate = agg

		after0, err := module.driveRuntimeSemanticPlanning(ctx, repository.aggregate.CloneRaw())
		if err != nil {
			t.Fatalf("attempt 0 drive error: %v", err)
		}
		if providerCalls != 1 || after0.SemanticPlanning.Phase != runtimecontract.RuntimeSemanticPlanningCorrectionRequired || after0.SemanticPlanning.Attempt != 1 {
			t.Fatalf("expected attempt 0 rejection to persist correction_required Attempt=1, got calls=%d phase=%s attempt=%d failure=%+v", providerCalls, after0.SemanticPlanning.Phase, after0.SemanticPlanning.Attempt, after0.Facts.Failure)
		}
		if after0.SemanticPlanning.CorrectionDirective == nil || len(after0.SemanticPlanning.CorrectionDirective.Violations) != 1 ||
			after0.SemanticPlanning.CorrectionDirective.Violations[0].Kind != runtimecontract.RuntimeSemanticContractViolationImplementationIntent ||
			after0.SemanticPlanning.CorrectionDirective.Violations[0].Path != "$.implementationIntent.requirementReviews" ||
			!reflect.DeepEqual(after0.SemanticPlanning.CorrectionDirective.Violations[0].Required, []string{check.CheckRef}) {
			t.Fatalf("expected exact implementation_intent CorrectionDirective, got %+v", after0.SemanticPlanning.CorrectionDirective)
		}

		after1, err := module.driveRuntimeSemanticPlanning(ctx, after0)
		if err != nil {
			t.Fatalf("attempt 1 drive error: %v", err)
		}
		if seenDirective == nil || len(seenDirective.Violations) != 1 || seenDirective.Violations[0].Required[0] != check.CheckRef {
			t.Fatalf("attempt 1 provider did not receive exact CheckRef correction: %+v", seenDirective)
		}
		if failAttempt1 {
			if after1.SemanticPlanning.Phase != runtimecontract.RuntimeSemanticPlanningCorrectionRequired || after1.SemanticPlanning.Attempt != 2 ||
				after1.SemanticPlanning.CorrectionDirective == nil || len(after1.SemanticPlanning.Rejections) != 2 {
				t.Fatalf("expected distinct second rejection ($.diagnosticMessage) to advance to Attempt=2, got phase=%s attempt=%d rejections=%d failure=%+v", after1.SemanticPlanning.Phase, after1.SemanticPlanning.Attempt, len(after1.SemanticPlanning.Rejections), after1.Facts.Failure)
			}
			// Repeating the same $.diagnosticMessage violation on attempt 2 must stall fail-closed immediately.
			after2, err := module.driveRuntimeSemanticPlanning(ctx, after1)
			if err != nil {
				t.Fatalf("attempt 2 drive error: %v", err)
			}
			if providerCalls != 3 || after2.SemanticPlanning.Phase != runtimecontract.RuntimeSemanticPlanningFailed || after2.Facts.Failure == nil ||
				after2.Facts.Failure.Code != "semantic_contract_failed" ||
				after2.Facts.Failure.Class != runtimecontract.FailureClassCandidateExhausted ||
				after2.SemanticPlanning.Attempt != 2 ||
				after2.Facts.Failure.OriginalDiagnostic == nil ||
				!strings.Contains(after2.Facts.Failure.OriginalDiagnostic.OriginalMessage, "must_be_null_for_plan_step") {
				t.Fatalf("expected fail-closed semantic_plan_correction_stalled on repeated violation, got calls=%d phase=%s attempt=%d failure=%+v", providerCalls, after2.SemanticPlanning.Phase, after2.SemanticPlanning.Attempt, after2.Facts.Failure)
			}
			return
		}
		if providerCalls != 2 || after1.SemanticPlanning.Phase != runtimecontract.RuntimeSemanticPlanningOrderAccepted || after1.Facts.Failure != nil {
			t.Fatalf("attempt 1 correction did not converge: calls=%d phase=%s failure=%+v", providerCalls, after1.SemanticPlanning.Phase, after1.Facts.Failure)
		}
		if after1.SemanticPlanning.CoverageOrderDocument == nil || after1.SemanticPlanning.CoverageOrderDocument.ImplementationIntent == nil ||
			after1.SemanticPlanning.CoverageOrderDocument.ImplementationIntent.RequirementReviews[0].RequirementRef != check.CheckRef {
			t.Fatalf("converged CoverageOrderDocument did not record exact checkRef: %+v", after1.SemanticPlanning.CoverageOrderDocument)
		}
	}

	t.Run("converges_after_implementation_intent_correction", func(t *testing.T) { runLoop(t, false) })
	t.Run("attempt1_still_invalid_fails_closed", func(t *testing.T) { runLoop(t, true) })
}

func TestRuntimeSemanticCorrectionPreservesMultipleNullOnlyFieldViolations(t *testing.T) {
	bootstrap := runtimeBootstrap()
	facts, err := bootstrap.InitialFacts("ws-multi-null", "run-multi-null")
	if err != nil {
		t.Fatal(err)
	}
	catalog := runtimecontract.RuntimeOperationAdmissibility{
		PrerequisiteID:   "semantic-file",
		OwnerModuleID:    runtimecontract.RuntimeModuleFile,
		OperationKinds:   []string{runtimecontract.StepKindFileEdit},
		TargetRefs:       []string{"target.txt"},
		ObservedRevision: "file-revision-1",
	}
	catalog.SnapshotID = runtimecontract.StableRuntimeOperationAdmissibilitySnapshotID(catalog)
	manifest, err := runtimecontract.CompileRuntimeSemanticPlanManifest(
		facts.WorkspaceID,
		facts.RunID,
		bootstrap.Definition,
		bootstrap.DefinitionSeed,
		bootstrap.DefinitionFocuses,
		bootstrap.Activation.ExecutionContract,
		[]runtimecontract.RuntimeOperationAdmissibility{catalog},
	)
	if err != nil {
		t.Fatal(err)
	}
	payload, err := json.Marshal(map[string]any{
		"documentKind":             runtimecontract.RuntimeProviderDocumentSemanticPlan,
		"schemaVersion":            runtimecontract.RuntimeSemanticPlanDocumentSchemaCurrent,
		"manifestHash":             manifest.Hash,
		"definitionSeedHash":       manifest.DefinitionSeedHash,
		"planStep":                 runtimecontract.RuntimeSemanticPlanStepCoverageOrder,
		"coverageOrder":            []common.CoverageWorkItemID{manifest.CoverageItems[0].ID},
		"proposals":                []any{},
		"batchId":                  nil,
		"batchSequence":            nil,
		"batchCoverageWorkItemIds": []string{string(manifest.CoverageItems[0].ID)},
		"implementationPurpose":    nil,
		"implementationIntent":     nil,
		"resultKind":               nil,
		"gapKind":                  nil,
		"offendingItemRefs":        nil,
		"prerequisiteClaims":       nil,
		"diagnosticMessage":        "No definition clarification required.",
	})
	if err != nil {
		t.Fatal(err)
	}
	rawBefore := bytes.Clone(payload)
	_, decodeErr := runtimecontract.DecodeRuntimeSemanticPlanPayloadWithManifest(manifest, payload)
	if decodeErr == nil {
		t.Fatal("expected invalid multi-violation coverage_order payload to be rejected")
	}
	if !bytes.Equal(rawBefore, payload) {
		t.Fatal("decode mutated raw payload bytes")
	}

	expected := runtimecontract.RuntimeExpectedDocumentContract{
		SchemaVersion:       runtimecontract.RuntimeExpectedDocumentSchemaCurrent,
		DocumentKind:        runtimecontract.RuntimeProviderDocumentSemanticPlan,
		PlanStep:            runtimecontract.RuntimeSemanticPlanStepCoverageOrder,
		ManifestHash:        manifest.Hash,
		DefinitionSeedHash:  manifest.DefinitionSeedHash,
		LogicalRequestID:    "semantic-multi-null-test",
		StablePrefixHash:    "stable-prefix-multi-null",
		CorrectionAttempt:   1,
		MaxOutputTokens:     4096,
		MaxRecoveryAttempts: 1,
	}
	expected.Hash = runtimecontract.StableRuntimeExpectedDocumentHash(expected)

	diagnostic := runtimeSemanticPayloadDiagnostic(decodeErr)
	diagnostic = runtimeSemanticCorrectionDiagnostic(diagnostic, manifest, expected)
	if len(diagnostic.FieldViolations) != 2 || len(diagnostic.SemanticViolations) != 2 {
		t.Fatalf("expected 2 field and semantic violations, got field=%d semantic=%d (%+v)", len(diagnostic.FieldViolations), len(diagnostic.SemanticViolations), diagnostic)
	}

	observation, obsErr := requestcontent.ProjectRuntimeSemanticCorrectionObservation(&diagnostic)
	if obsErr != nil {
		t.Fatalf("ProjectRuntimeSemanticCorrectionObservation: %v", obsErr)
	}
	directive, dirErr := runtimecontract.DeriveRuntimeSemanticCorrectionDirective(manifest, expected, expected.StablePrefixHash, *observation)
	if dirErr != nil {
		t.Fatalf("DeriveRuntimeSemanticCorrectionDirective: %v", dirErr)
	}
	if len(directive.Violations) != 2 {
		t.Fatalf("expected 2 directive violations, got %d (%+v)", len(directive.Violations), directive.Violations)
	}
	wantPaths := []string{"$.batchCoverageWorkItemIds", "$.diagnosticMessage"}
	for idx, v := range directive.Violations {
		if v.Kind != runtimecontract.RuntimeSemanticContractViolationCoverageOrderDocument ||
			v.Path != wantPaths[idx] || v.Actual != "must_be_null_for_plan_step" {
			t.Fatalf("directive.Violations[%d] = %+v, want kind=coverage_order_document path=%q actual=must_be_null_for_plan_step", idx, v, wantPaths[idx])
		}
	}
}

func setupRuntimeProofBatchCorrectionDriveFixture(t *testing.T) (magicevent.Hub, *runtimeDriveRepository, *Biz, runtimecontract.RuntimeOperationAdmissibility) {
	t.Helper()
	ctx := context.Background()
	hub := magicevent.NewHub(32)
	t.Cleanup(func() { hub.Terminate(ctx) })

	bootstrap := runtimeBootstrap()
	bootstrap.Definition.CapabilityContract = []string{runtimecontract.StepKindFileEdit}
	bootstrap.Slices[0].RequiredEvidenceKinds = []string{runtimecontract.EvidenceKindStateChange}
	bootstrap.DefinitionFocuses[0].RequiredEvidenceKinds = []string{runtimecontract.EvidenceKindStateChange}
	bootstrap.DefinitionFocuses[0].AcceptedStepKinds = []string{runtimecontract.StepKindFileEdit}
	bootstrap.DefinitionFocuses[0].AssessmentScope = "dodItem"
	bootstrap.DefinitionFocuses[0].AssessmentID = "dod/cwi-035"
	bootstrap.DefinitionFocuses[0].AssessmentText = "cwi-035 multi-step semantic proof"
	bootstrap.DefinitionFocuses[0].EvidenceDeclarationRef = runtimecontract.CanonicalRuntimeDefinitionEvidenceDeclarationRef("dodItem", "dod/cwi-035")
	bootstrap.Requirements = nil
	bootstrap = runtimeTestBootstrapWithReboundBindings(bootstrap)

	facts, err := bootstrap.InitialFacts("ws-cwi035", "run-cwi035")
	if err != nil {
		t.Fatal(err)
	}
	facts.Focus.CoverageEvidenceBindings = nil
	facts.Focus.TargetRefs = []string{"target.txt", "other.txt"}
	facts.Capabilities = runtimecontract.RuntimeCapabilities{
		StateChangeKinds: []string{runtimecontract.StepKindFileEdit},
	}
	fileCatalog := runtimecontract.RuntimeOperationAdmissibility{
		PrerequisiteID: "semantic-file-cwi035", OwnerModuleID: runtimecontract.RuntimeModuleFile,
		OperationKinds: []string{runtimecontract.StepKindFileEdit}, TargetRefs: []string{"target.txt", "other.txt"},
		OperationVariants: []runtimecontract.RuntimeOperationAdmissibilityVariant{{
			Kind:                  runtimecontract.StepKindFileEdit,
			AllowedTargetPolicies: []runtimecontract.RuntimeOperationTargetPolicy{runtimecontract.RuntimeOperationTargetPolicyExactTarget},
		}},
		ObservedRevision: "file-rev-cwi035-1",
	}
	fileCatalog.SnapshotID = runtimecontract.StableRuntimeOperationAdmissibilitySnapshotID(fileCatalog)
	facts.Resources.OperationAdmissibilities = []runtimecontract.RuntimeOperationAdmissibility{fileCatalog}
	facts.Prerequisites.Satisfied = []runtimecontract.RuntimePrerequisite{runtimeOperationAdmissibilityPrerequisite(fileCatalog)}
	facts.Resources.PrerequisiteObservations = []runtimecontract.RuntimePrerequisiteObservation{runtimeFileAdmissibilityObservation(fileCatalog)}
	facts.Resources.TargetSnapshots = []runtimecontract.TargetSnapshot{
		{TargetRef: "target.txt", ContentHash: "cwi035-target-v1", ContentState: runtimecontract.SnapshotContentStateComplete},
		{TargetRef: "other.txt", ContentHash: "cwi035-other-v1", ContentState: runtimecontract.SnapshotContentStateComplete},
	}
	facts.Resources.ProviderCeiling = &runtimecontract.ProviderCeiling{
		Selection:           runtimecontract.ProviderInferenceSelection{Target: facts.Activation.ProviderSelection.Target},
		ContextWindowTokens: 8192, ProviderMaxOutputTokens: 4096, EffectiveMaxOutputTokens: 2048,
		MaxInputTokens: 4096, MaxBytes: 65536, CapabilityRevision: "cap-1", ConfigurationRevision: "config-1",
	}

	repo := &runtimeDriveRepository{}
	controller, err := runtime.NewRuntimeController(repo)
	if err != nil {
		t.Fatal(err)
	}
	aggregate, err := runtimeTestControllerInitialize(controller, ctx, facts, bootstrap.Definition, bootstrap.Requirements)
	if err != nil {
		t.Fatal(err)
	}
	repo.aggregate = aggregate
	module := newRuntimeGroundedTargetSequenceModule(t, hub, repo)
	cur := repo.aggregate.CloneRaw()
	for step := 0; step < 6 && cur.SemanticPlanning.Phase != runtimecontract.RuntimeSemanticPlanningProofBatchRequestOpen; step++ {
		cur, err = module.driveRuntimeSemanticPlanning(ctx, cur)
		if err != nil {
			t.Fatalf("advance fixture to proof_batch_request_open step %d (phase=%s): %v", step, cur.SemanticPlanning.Phase, err)
		}
	}
	if cur.SemanticPlanning.Phase != runtimecontract.RuntimeSemanticPlanningProofBatchRequestOpen {
		t.Fatalf("fixture did not reach proof_batch_request_open: phase=%s", cur.SemanticPlanning.Phase)
	}
	repo.aggregate = cur
	return hub, repo, module, fileCatalog
}

func TestRuntimeSemanticProofBatchCWI035TwoStepRecoveryAndBudget(t *testing.T) {
	ctx := context.Background()
	hub, repo, module, _ := setupRuntimeProofBatchCorrectionDriveFixture(t)

	var seenAttempts []int
	var seenLogicalIDs []string
	llmObserver := magicevent.NewSimpleObserver(runtimecontract.RuntimeModuleLLM, hub)
	llmObserver.Subscribe(llmevents.TopicRequestRuntimeCandidate, func(event magicevent.Event, result magicevent.Result) {
		command := event.Data().(llmevents.RequestRuntimeCandidateCommand)
		seenAttempts = append(seenAttempts, command.CandidateAttempt)
		seenLogicalIDs = append(seenLogicalIDs, command.RequestIdentity.LogicalRequestID)
		cwiID := command.SemanticContext.BatchCoverageWorkItemIDs[0]
		declRef := command.SemanticManifest.ProofObligations[0].DeclarationRef

		proposal := map[string]any{
			"coverageWorkItemId":    string(cwiID),
			"ownerModuleId":         runtimecontract.RuntimeModuleFile,
			"operationKind":         runtimecontract.StepKindFileEdit,
			"target":                map[string]any{"policy": string(runtimecontract.RuntimeOperationTargetPolicyExactTarget), "exactTargetRefs": []string{"target.txt"}},
			"requiredEvidenceKinds": []string{runtimecontract.EvidenceKindStateChange},
			"declarationRef":        declRef,
		}
		doc := map[string]any{
			"documentKind":             runtimecontract.RuntimeProviderDocumentSemanticPlan,
			"schemaVersion":            runtimecontract.RuntimeSemanticPlanDocumentSchemaCurrent,
			"manifestHash":             command.SemanticManifest.Hash,
			"definitionSeedHash":       command.SemanticManifest.DefinitionSeedHash,
			"planStep":                 runtimecontract.RuntimeSemanticPlanStepProofBatch,
			"batchId":                  command.SemanticContext.BatchID,
			"batchSequence":            command.SemanticContext.BatchSequence,
			"batchCoverageWorkItemIds": command.SemanticContext.BatchCoverageWorkItemIDs,
			"proposals":                []any{proposal},
		}
		switch command.CandidateAttempt {
		case 0:
			// Exact cwi-035 attempt 0 failure: inputTargetRefs misplaced directly on checks[0].
			proposal["validationInputReview"] = map[string]any{
				"checks": []map[string]any{{
					"requiredCheckRef": "check/cwi-035",
					"conclusion":       runtimecontract.RuntimeValidationInputConsistent,
					"reason":           "criteria covered",
					"inputTargetRefs":  []string{"target.txt"},
					"obligations": []map[string]any{{
						"criterionText":   "cwi-035",
						"finding":         runtimecontract.RuntimeValidationInputCovered,
						"reason":          "matched",
						"inputTargetRefs": []string{"target.txt"},
					}},
				}},
			}
		case 1:
			// Exact cwi-035 attempt 1 failure: fixed checks[0].inputTargetRefs, typo $.implementPurpose at top level.
			if command.SemanticCorrectionDirective == nil || len(command.SemanticCorrectionDirective.Violations) != 1 ||
				command.SemanticCorrectionDirective.Violations[0].Path != "$.proposals[0].validationInputReview.checks[0].inputTargetRefs" {
				t.Errorf("attempt 1 missing expected checks[0].inputTargetRefs directive: %+v", command.SemanticCorrectionDirective)
				return
			}
			doc["implementPurpose"] = nil
		case 2:
			// Attempt 2 omits all nullOnly cross-branch keys and fixes $.implementPurpose -> converges cleanly.
			if command.SemanticCorrectionDirective == nil || command.SemanticCorrectionDirective.Attempt != 2 ||
				len(command.SemanticCorrectionDirective.Violations) != 1 ||
				command.SemanticCorrectionDirective.Violations[0].Path != "$.implementPurpose" {
				t.Errorf("attempt 2 missing expected $.implementPurpose directive: %+v", command.SemanticCorrectionDirective)
				return
			}
		default:
			t.Errorf("unexpected attempt %d", command.CandidateAttempt)
			return
		}
		raw, mErr := json.Marshal(doc)
		if mErr != nil {
			t.Errorf("marshal doc: %v", mErr)
			return
		}
		result.Set(runtimeProviderResultWithAuditForTest(command, llmevents.RequestRuntimeCandidateResult{
			DocumentKind:         command.DocumentKind,
			RequestIdentity:      command.RequestIdentity,
			ExpectedDocumentHash: runtimeExpectedDocumentHash(command.ExpectedDocument),
			DocumentOutcome:      runtimeCompleteDocumentOutcome(command.ExpectedDocument, raw),
		}), nil)
	})
	t.Cleanup(func() {
		llmObserver.Unsubscribe(llmevents.TopicRequestRuntimeCandidate)
	})

	cur := repo.aggregate.CloneRaw()
	beforeSemanticBudget, err := runtimecontract.RuntimeBudgetRemaining(cur.ExecutionBudget, runtimecontract.RuntimeBudgetDimensionSemanticCorrection)
	if err != nil {
		t.Fatalf("before semantic budget: %v", err)
	}
	for step := 0; step < 3; step++ {
		cur, err = module.driveRuntimeSemanticPlanning(ctx, cur)
		if err != nil {
			t.Fatalf("drive step %d error: %v", step, err)
		}
	}
	if !reflect.DeepEqual(seenAttempts, []int{0, 1, 2}) {
		t.Fatalf("seenAttempts = %v, want [0 1 2]", seenAttempts)
	}
	if len(seenLogicalIDs) != 3 || seenLogicalIDs[0] == seenLogicalIDs[1] || seenLogicalIDs[1] == seenLogicalIDs[2] || seenLogicalIDs[0] == seenLogicalIDs[2] {
		t.Fatalf("expected 3 distinct LogicalRequestIDs, got %v", seenLogicalIDs)
	}
	// Verify persisted frozen preflight inputs for attempt 1 & 2 both carried attempt 0's frozen base ref (BaseFrozenInput has json:"-").
	_, frozenBaseRaw, loadBaseErr := module.evidence.ArtifactContinuations.GetAssembled(ctx, runtimecontract.StableRuntimeCandidateRequestContentID(providerInputContentKey(seenLogicalIDs[0])))
	if loadBaseErr != nil || frozenBaseRaw == "" {
		t.Fatalf("load attempt-0 frozen input failed: %v", loadBaseErr)
	}
	for attemptIdx := 1; attemptIdx <= 2; attemptIdx++ {
		_, content, loadErr := module.evidence.ArtifactContinuations.GetAssembled(ctx, runtimecontract.StableRuntimeCandidateRequestContentID(providerInputContentKey(seenLogicalIDs[attemptIdx])))
		if loadErr != nil {
			t.Fatalf("load attempt-%d frozen input failed: %v", attemptIdx, loadErr)
		}
		var frozenCmd llmevents.PreflightRuntimeCandidateCommand
		if err := json.Unmarshal([]byte(content), &frozenCmd); err != nil {
			t.Fatalf("unmarshal attempt-%d preflight command: %v", attemptIdx, err)
		}
		if frozenCmd.BaseFrozenInputRef == nil {
			t.Fatalf("attempt %d missing BaseFrozenInputRef", attemptIdx)
		}
		if err := frozenCmd.BaseFrozenInputRef.ValidateContent([]byte(frozenBaseRaw)); err != nil {
			t.Fatalf("attempt %d BaseFrozenInputRef did not match attempt 0 frozen bytes: %v", attemptIdx, err)
		}
	}
	if cur.SemanticPlanning.Phase != runtimecontract.RuntimeSemanticPlanningFeasibilityRequired ||
		cur.SemanticPlanning.Attempt != 2 || len(cur.SemanticPlanning.Rejections) != 2 || cur.Facts.Failure != nil {
		t.Fatalf("expected attempt-2 proof_batch convergence to feasibility_required, got phase=%s attempt=%d rejections=%d failure=%+v", cur.SemanticPlanning.Phase, cur.SemanticPlanning.Attempt, len(cur.SemanticPlanning.Rejections), cur.Facts.Failure)
	}
	afterSemanticBudget, err := runtimecontract.RuntimeBudgetRemaining(cur.ExecutionBudget, runtimecontract.RuntimeBudgetDimensionSemanticCorrection)
	if err != nil {
		t.Fatalf("after semantic budget: %v", err)
	}
	if consumed := beforeSemanticBudget - afterSemanticBudget; consumed != 2 {
		t.Fatalf("semantic_correction budget consumed = %d, want 2 (before=%d after=%d)", consumed, beforeSemanticBudget, afterSemanticBudget)
	}
}

func TestRuntimeSemanticProofBatchConvergesAtAttemptCeiling(t *testing.T) {
	ctx := context.Background()
	hub, repo, module, _ := setupRuntimeProofBatchCorrectionDriveFixture(t)

	var seenAttempts []int
	var seenLogicalIDs []string
	badFields := []string{"$.typo0", "$.typo1", "$.typo2"}
	llmObserver := magicevent.NewSimpleObserver(runtimecontract.RuntimeModuleLLM, hub)
	llmObserver.Subscribe(llmevents.TopicRequestRuntimeCandidate, func(event magicevent.Event, result magicevent.Result) {
		command := event.Data().(llmevents.RequestRuntimeCandidateCommand)
		seenAttempts = append(seenAttempts, command.CandidateAttempt)
		seenLogicalIDs = append(seenLogicalIDs, command.RequestIdentity.LogicalRequestID)
		cwiID := command.SemanticContext.BatchCoverageWorkItemIDs[0]
		doc := map[string]any{
			"documentKind":             runtimecontract.RuntimeProviderDocumentSemanticPlan,
			"schemaVersion":            runtimecontract.RuntimeSemanticPlanDocumentSchemaCurrent,
			"manifestHash":             command.SemanticManifest.Hash,
			"definitionSeedHash":       command.SemanticManifest.DefinitionSeedHash,
			"planStep":                 runtimecontract.RuntimeSemanticPlanStepProofBatch,
			"batchId":                  command.SemanticContext.BatchID,
			"batchSequence":            command.SemanticContext.BatchSequence,
			"batchCoverageWorkItemIds": command.SemanticContext.BatchCoverageWorkItemIDs,
			"proposals": []any{map[string]any{
				"coverageWorkItemId":    string(cwiID),
				"ownerModuleId":         runtimecontract.RuntimeModuleFile,
				"operationKind":         runtimecontract.StepKindFileEdit,
				"target":                map[string]any{"policy": string(runtimecontract.RuntimeOperationTargetPolicyExactTarget), "exactTargetRefs": []string{"target.txt"}},
				"requiredEvidenceKinds": []string{runtimecontract.EvidenceKindStateChange},
				"declarationRef":        command.SemanticManifest.ProofObligations[0].DeclarationRef,
			}},
		}
		if command.CandidateAttempt < runtimecontract.RuntimeMaxSemanticCorrectionAttempts {
			if command.CandidateAttempt >= 1 && (command.SemanticCorrectionDirective == nil || command.SemanticCorrectionDirective.Attempt != command.CandidateAttempt || command.SemanticCorrectionDirective.Violations[0].Path != badFields[command.CandidateAttempt-1]) {
				t.Errorf("attempt %d missing expected directive for %q: %+v", command.CandidateAttempt, badFields[command.CandidateAttempt-1], command.SemanticCorrectionDirective)
				return
			}
			doc[strings.TrimPrefix(badFields[command.CandidateAttempt], "$.")] = "bad"
		} else {
			if command.SemanticCorrectionDirective == nil || command.SemanticCorrectionDirective.Attempt != 3 || command.SemanticCorrectionDirective.Violations[0].Path != badFields[2] {
				t.Errorf("attempt 3 missing expected directive for %q: %+v", badFields[2], command.SemanticCorrectionDirective)
				return
			}
		}
		raw, err := json.Marshal(doc)
		if err != nil {
			t.Errorf("marshal doc: %v", err)
			return
		}
		result.Set(runtimeProviderResultWithAuditForTest(command, llmevents.RequestRuntimeCandidateResult{
			DocumentKind:         command.DocumentKind,
			RequestIdentity:      command.RequestIdentity,
			ExpectedDocumentHash: runtimeExpectedDocumentHash(command.ExpectedDocument),
			DocumentOutcome:      runtimeCompleteDocumentOutcome(command.ExpectedDocument, raw),
		}), nil)
	})
	t.Cleanup(func() { llmObserver.Unsubscribe(llmevents.TopicRequestRuntimeCandidate) })

	cur := repo.aggregate.CloneRaw()
	beforeSemanticBudget, err := runtimecontract.RuntimeBudgetRemaining(cur.ExecutionBudget, runtimecontract.RuntimeBudgetDimensionSemanticCorrection)
	if err != nil {
		t.Fatalf("before semantic budget: %v", err)
	}
	for step := 0; step <= runtimecontract.RuntimeMaxSemanticCorrectionAttempts; step++ {
		cur, err = module.driveRuntimeSemanticPlanning(ctx, cur)
		if err != nil {
			t.Fatalf("drive step %d error: %v", step, err)
		}
	}
	if !reflect.DeepEqual(seenAttempts, []int{0, 1, 2, 3}) {
		t.Fatalf("seenAttempts = %v, want [0 1 2 3]", seenAttempts)
	}
	_, frozenBaseRaw, loadBaseErr := module.evidence.ArtifactContinuations.GetAssembled(ctx, runtimecontract.StableRuntimeCandidateRequestContentID(providerInputContentKey(seenLogicalIDs[0])))
	if loadBaseErr != nil || frozenBaseRaw == "" {
		t.Fatalf("load attempt-0 frozen input failed: %v", loadBaseErr)
	}
	for attemptIdx := 1; attemptIdx <= runtimecontract.RuntimeMaxSemanticCorrectionAttempts; attemptIdx++ {
		_, content, loadErr := module.evidence.ArtifactContinuations.GetAssembled(ctx, runtimecontract.StableRuntimeCandidateRequestContentID(providerInputContentKey(seenLogicalIDs[attemptIdx])))
		if loadErr != nil {
			t.Fatalf("load attempt-%d frozen input failed: %v", attemptIdx, loadErr)
		}
		var frozenCmd llmevents.PreflightRuntimeCandidateCommand
		if err := json.Unmarshal([]byte(content), &frozenCmd); err != nil {
			t.Fatalf("unmarshal attempt-%d preflight command: %v", attemptIdx, err)
		}
		if frozenCmd.BaseFrozenInputRef == nil || frozenCmd.BaseFrozenInputRef.ValidateContent([]byte(frozenBaseRaw)) != nil {
			t.Fatalf("attempt %d BaseFrozenInputRef did not match attempt 0 frozen bytes", attemptIdx)
		}
	}
	if cur.SemanticPlanning.Phase != runtimecontract.RuntimeSemanticPlanningFeasibilityRequired ||
		cur.SemanticPlanning.Attempt != 3 || len(cur.SemanticPlanning.Rejections) != 3 || cur.Facts.Failure != nil {
		t.Fatalf("expected attempt-3 ceiling convergence to feasibility_required, got phase=%s attempt=%d rejections=%d failure=%+v", cur.SemanticPlanning.Phase, cur.SemanticPlanning.Attempt, len(cur.SemanticPlanning.Rejections), cur.Facts.Failure)
	}
	afterSemanticBudget, err := runtimecontract.RuntimeBudgetRemaining(cur.ExecutionBudget, runtimecontract.RuntimeBudgetDimensionSemanticCorrection)
	if err != nil {
		t.Fatalf("after semantic budget: %v", err)
	}
	if consumed := beforeSemanticBudget - afterSemanticBudget; consumed != 3 {
		t.Fatalf("semantic_correction budget consumed = %d, want 3 (before=%d after=%d)", consumed, beforeSemanticBudget, afterSemanticBudget)
	}
}

func TestRuntimeSemanticCorrectionStalledEarlyStopAndRetryExhausted(t *testing.T) {
	runScenario := func(t *testing.T, badFieldsByAttempt []string, wantCalls int, wantAttempt int) {
		t.Helper()
		ctx := context.Background()
		hub, repo, module, _ := setupRuntimeProofBatchCorrectionDriveFixture(t)

		calls := 0
		llmObserver := magicevent.NewSimpleObserver(runtimecontract.RuntimeModuleLLM, hub)
		llmObserver.Subscribe(llmevents.TopicPreflightRuntimeCandidate, func(event magicevent.Event, result magicevent.Result) {
			command := event.Data().(llmevents.PreflightRuntimeCandidateCommand)
			result.Set(withRuntimePreflightSnapshotForTest(command, llmevents.PreflightRuntimeCandidateResult{
				Transaction: command.Transaction, DocumentKind: command.DocumentKind,
				Feedback: runtimePreflightFeedbackForTest(t, command, ""),
			}), nil)
		})
		llmObserver.Subscribe(llmevents.TopicRequestRuntimeCandidate, func(event magicevent.Event, result magicevent.Result) {
			calls++
			command := event.Data().(llmevents.RequestRuntimeCandidateCommand)
			cwiID := command.SemanticContext.BatchCoverageWorkItemIDs[0]
			doc := map[string]any{
				"documentKind":             runtimecontract.RuntimeProviderDocumentSemanticPlan,
				"schemaVersion":            runtimecontract.RuntimeSemanticPlanDocumentSchemaCurrent,
				"manifestHash":             command.SemanticManifest.Hash,
				"definitionSeedHash":       command.SemanticManifest.DefinitionSeedHash,
				"planStep":                 runtimecontract.RuntimeSemanticPlanStepProofBatch,
				"batchId":                  command.SemanticContext.BatchID,
				"batchSequence":            command.SemanticContext.BatchSequence,
				"batchCoverageWorkItemIds": command.SemanticContext.BatchCoverageWorkItemIDs,
				"proposals": []any{map[string]any{
					"coverageWorkItemId":    string(cwiID),
					"ownerModuleId":         runtimecontract.RuntimeModuleFile,
					"operationKind":         runtimecontract.StepKindFileEdit,
					"target":                map[string]any{"policy": string(runtimecontract.RuntimeOperationTargetPolicyExactTarget), "exactTargetRefs": []string{"target.txt"}},
					"requiredEvidenceKinds": []string{runtimecontract.EvidenceKindStateChange},
					"declarationRef":        command.SemanticManifest.ProofObligations[0].DeclarationRef,
				}},
			}
			doc[badFieldsByAttempt[command.CandidateAttempt]] = "bad"
			raw, err := json.Marshal(doc)
			if err != nil {
				t.Errorf("marshal doc: %v", err)
				return
			}
			result.Set(runtimeProviderResultWithAuditForTest(command, llmevents.RequestRuntimeCandidateResult{
				DocumentKind:         command.DocumentKind,
				RequestIdentity:      command.RequestIdentity,
				ExpectedDocumentHash: runtimeExpectedDocumentHash(command.ExpectedDocument),
				DocumentOutcome:      runtimeCompleteDocumentOutcome(command.ExpectedDocument, raw),
			}), nil)
		})
		t.Cleanup(func() {
			llmObserver.Unsubscribe(llmevents.TopicPreflightRuntimeCandidate)
			llmObserver.Unsubscribe(llmevents.TopicRequestRuntimeCandidate)
		})

		cur := repo.aggregate.CloneRaw()
		for i := 0; i < len(badFieldsByAttempt); i++ {
			var err error
			cur, err = module.driveRuntimeSemanticPlanning(ctx, cur)
			if err != nil {
				t.Fatalf("drive step %d error: %v", i, err)
			}
		}
		if calls != wantCalls || cur.SemanticPlanning.Phase != runtimecontract.RuntimeSemanticPlanningFailed || cur.Facts.Failure == nil ||
			cur.Facts.Failure.Code != "semantic_contract_failed" ||
			cur.Facts.Failure.Class != runtimecontract.FailureClassCandidateExhausted ||
			cur.SemanticPlanning.Attempt != wantAttempt {
			t.Fatalf("got calls=%d phase=%s attempt=%d failure=%+v, want calls=%d attempt=%d class=%s", calls, cur.SemanticPlanning.Phase, cur.SemanticPlanning.Attempt, cur.Facts.Failure, wantCalls, wantAttempt, runtimecontract.FailureClassCandidateExhausted)
		}
	}

	t.Run("same_violation_on_attempt1_stalls_immediately", func(t *testing.T) {
		runScenario(t, []string{"typoA", "typoA"}, 2, 1)
	})
	t.Run("oscillating_violation_on_attempt2_stalls_immediately", func(t *testing.T) {
		runScenario(t, []string{"typoA", "typoB", "typoA"}, 3, 2)
	})
	t.Run("four_distinct_failures_exhausts_at_ceiling", func(t *testing.T) {
		runScenario(t, []string{"typoA", "typoB", "typoC", "typoD"}, 4, 3)
	})
}
