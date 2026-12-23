package orchestrator

import (
	"context"
	"slices"
	"testing"

	magicevent "github.com/muidea/magicCommon/event"
	fileevents "github.com/muidea/workorch/internal/modules/blocks/file/pkg/events"
	llmevents "github.com/muidea/workorch/internal/modules/blocks/llm/pkg/events"
	shellevents "github.com/muidea/workorch/internal/modules/blocks/shell/pkg/events"
	runtime "github.com/muidea/workorch/internal/modules/kernel/orchestrator/biz/runtime"
	workspaceevents "github.com/muidea/workorch/internal/modules/kernel/workspace/pkg/events"
	"github.com/muidea/workorch/internal/pkg/common"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

func TestRuntimeSemanticBatchPackingCleanSameSliceSealsInOneBatch(t *testing.T) {
	ctx := context.Background()
	hub := magicevent.NewHub(32)
	t.Cleanup(func() { hub.Terminate(ctx) })

	cwi1 := common.CoverageWorkItemID("cwi-pack-1")
	cwi2 := common.CoverageWorkItemID("cwi-pack-2")

	bootstrap := runtimeBootstrap()
	bootstrap.Definition.CapabilityContract = []string{
		runtimecontract.StepKindFileEdit,
		runtimecontract.RuntimeBlockKindManagedValidationSession,
	}
	bootstrap.Slices = []runtimecontract.RuntimeAcceptanceSlice{{
		ID:                    "slice-pack",
		CoverageWorkItemIDs:   []common.CoverageWorkItemID{cwi1, cwi2},
		RequiredEvidenceKinds: []string{runtimecontract.EvidenceKindStateChange, runtimecontract.EvidenceKindValidation},
	}}
	bootstrap.CoverageItems = []runtimecontract.RuntimeCoverageItem{
		{ID: cwi1, SliceID: "slice-pack", SourceScope: "dodItem", SourceID: "dod/pack-1", TargetText: "pack one passes", Order: 1},
		{ID: cwi2, SliceID: "slice-pack", SourceScope: "dodItem", SourceID: "dod/pack-2", TargetText: "pack two passes", Order: 2},
	}
	makeDefFocus := func(id string, cwi common.CoverageWorkItemID, dodID, text, recipe, check string) runtimecontract.RuntimeDefinitionFocus {
		return runtimecontract.RuntimeDefinitionFocus{
			ID:                     id,
			SliceID:                "slice-pack",
			CoverageWorkItemIDs:    []common.CoverageWorkItemID{cwi},
			RequiredEvidenceKinds:  []string{runtimecontract.EvidenceKindStateChange, runtimecontract.EvidenceKindValidation},
			AcceptedStepKinds:      []string{runtimecontract.StepKindFileEdit, runtimecontract.RuntimeBlockKindManagedValidationSession},
			ValidationRecipeID:     recipe,
			RequiredCheckRefs:      []string{check},
			AssessmentScope:        "dodItem",
			AssessmentID:           dodID,
			AssessmentText:         text,
			EvidenceDeclarationRef: runtimecontract.CanonicalRuntimeDefinitionEvidenceDeclarationRef("dodItem", dodID),
		}
	}
	bootstrap.DefinitionFocuses = []runtimecontract.RuntimeDefinitionFocus{
		makeDefFocus("focus-pack-1", cwi1, "dod/pack-1", "pack one passes", "recipe/pack-val", "check/pack-1"),
		makeDefFocus("focus-pack-2", cwi2, "dod/pack-2", "pack two passes", "recipe/pack-val", "check/pack-2"),
	}
	bootstrap.Requirements = nil
	bootstrap = runtimeTestBootstrapWithReboundBindings(bootstrap)

	facts, err := bootstrap.InitialFacts("ws-pack", "run-pack")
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
		PrerequisiteID: "semantic-file-pack", OwnerModuleID: runtimecontract.RuntimeModuleFile,
		OperationKinds: []string{runtimecontract.StepKindFileEdit}, TargetRefs: []string{"target.txt"},
		OperationVariants: []runtimecontract.RuntimeOperationAdmissibilityVariant{{
			Kind:                  runtimecontract.StepKindFileEdit,
			AllowedTargetPolicies: []runtimecontract.RuntimeOperationTargetPolicy{runtimecontract.RuntimeOperationTargetPolicyExactTarget},
		}},
		ObservedRevision: "file-rev-pack-1",
	}
	fileCatalog.SnapshotID = runtimecontract.StableRuntimeOperationAdmissibilitySnapshotID(fileCatalog)
	shellCatalog := runtimecontract.RuntimeOperationAdmissibility{
		PrerequisiteID:       "semantic-shell-pack",
		OwnerModuleID:        runtimecontract.RuntimeModuleShell,
		OperationKinds:       []string{runtimecontract.RuntimeBlockKindManagedValidationSession},
		TargetRefs:           []string{"target.txt"},
		ValidationRecipeRefs: []string{"recipe/pack-val"},
		ValidationRecipes:    []runtimecontract.RuntimeValidationRecipe{{ID: "recipe/pack-val", Command: "true"}},
		ValidationSurfaces: []runtimecontract.RuntimeValidationSurface{{
			ID: "recipe/pack-val", OwnerModuleID: runtimecontract.RuntimeModuleShell,
			OperationKind: runtimecontract.RuntimeBlockKindManagedValidationSession,
			Readiness:     runtimecontract.RuntimeValidationSurfaceReady, InputSchemaHash: "pack-schema-v1", InputBindingRef: "pack-input-v1",
			CheckRefs: []string{"check/pack-1", "check/pack-2"}, ProofApplicability: runtimecontract.RuntimeValidationProofDirect,
			EffectScope: runtimecontract.RuntimeEffectEphemeralSession, IdempotencyClass: runtimecontract.RuntimeOperationIdempotencyAtMostOnce,
		}},
		OperationPolicies: []runtimecontract.RuntimeOperationPolicyFact{{
			ID: "pack-managed-val-policy", OwnerModuleID: runtimecontract.RuntimeModuleShell,
			OperationKind: runtimecontract.RuntimeBlockKindManagedValidationSession,
			EffectScope:   runtimecontract.RuntimeEffectEphemeralSession, IdempotencyClass: runtimecontract.RuntimeOperationIdempotencyAtMostOnce,
		}},
		ObservedRevision: "shell-rev-pack-1",
	}
	shellCatalog.SnapshotID = runtimecontract.StableRuntimeOperationAdmissibilitySnapshotID(shellCatalog)
	facts.Resources.OperationAdmissibilities = []runtimecontract.RuntimeOperationAdmissibility{fileCatalog, shellCatalog}
	facts, err = runtimeTestBindExactManagedValidationProofFacts(facts)
	if err != nil {
		t.Fatalf("bind pack proof facts: %v", err)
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
	filePrereqObs := magicevent.NewSimpleObserver(runtimecontract.RuntimeModuleFile, hub)
	filePrereqObs.Subscribe(fileevents.TopicAcquireRuntimeOperationAdmissibility, func(event magicevent.Event, result magicevent.Result) {
		cmd := event.Data().(fileevents.AcquireRuntimeOperationAdmissibilityCommand)
		adm := reboundFile.Clone()
		adm.PrerequisiteID = cmd.PrerequisiteID
		adm.SnapshotID = runtimecontract.StableRuntimeOperationAdmissibilitySnapshotID(adm)
		obs := runtimeFileAdmissibilityObservation(adm)
		result.Set(fileevents.AcquireRuntimeOperationAdmissibilityResult{
			Acquisition: runtimecontract.RuntimeOperationAdmissibilityAcquisition{
				WorkspaceID:         cmd.WorkspaceID,
				RunID:               cmd.RunID,
				AuthoritySnapshotID: cmd.AuthoritySnapshotID,
				Admissibility:       adm,
				Observation:         obs,
			},
		}, nil)
	})
	t.Cleanup(func() { filePrereqObs.Unsubscribe(fileevents.TopicAcquireRuntimeOperationAdmissibility) })
	facts.Resources.TargetSnapshots = []runtimecontract.TargetSnapshot{{
		TargetRef: "target.txt", ContentHash: "pack-target-v1", ContentState: runtimecontract.SnapshotContentStateComplete,
	}}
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

	var proofBatchCalls int
	var seenBatchIDs [][]common.CoverageWorkItemID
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
		document := runtimecontract.RuntimeSemanticPlanDocument{
			SchemaVersion: runtimecontract.RuntimeSemanticPlanDocumentSchemaCurrent,
			ManifestHash:  command.SemanticManifest.Hash, DefinitionSeedHash: command.SemanticManifest.DefinitionSeedHash,
			PlanStep: command.SemanticContext.PlanStep,
		}
		if command.SemanticContext.PlanStep == runtimecontract.RuntimeSemanticPlanStepCoverageOrder {
			document.CoverageOrder = []common.CoverageWorkItemID{cwi1, cwi2}
		} else {
			proofBatchCalls++
			batchIDs := append([]common.CoverageWorkItemID(nil), command.SemanticContext.BatchCoverageWorkItemIDs...)
			seenBatchIDs = append(seenBatchIDs, batchIDs)
			document.BatchID = command.SemanticContext.BatchID
			document.BatchSequence = command.SemanticContext.BatchSequence
			document.BatchCoverageWorkItemIDs = batchIDs
			declByCWI := make(map[common.CoverageWorkItemID]string, len(command.SemanticManifest.ProofObligations))
			for _, ob := range command.SemanticManifest.ProofObligations {
				declByCWI[ob.CoverageWorkItemID] = runtimecontract.RuntimeSemanticCurrentDeclarationRef(ob)
			}
			for _, id := range batchIDs {
				declRef := declByCWI[id]
				document.Proposals = append(document.Proposals,
					runtimecontract.RuntimeSemanticProofProposal{
						CoverageWorkItemID: id, OwnerModuleID: runtimecontract.RuntimeModuleFile, OperationKind: runtimecontract.StepKindFileEdit,
						Target: runtimecontract.RuntimeOperationTargetAuthorization{
							Policy: runtimecontract.RuntimeOperationTargetPolicyExactTarget, ExactTargetRefs: []string{"target.txt"},
						},
						RequiredEvidenceKinds: []string{runtimecontract.EvidenceKindStateChange},
						RequiredEffectScopes:  []runtimecontract.RuntimeEffectScope{runtimecontract.RuntimeEffectWorkspaceDurable},
						DeclarationRef:        declRef,
					},
					runtimecontract.RuntimeSemanticProofProposal{
						CoverageWorkItemID: id, OwnerModuleID: runtimecontract.RuntimeModuleShell, OperationKind: runtimecontract.RuntimeBlockKindManagedValidationSession,
						Target: runtimecontract.RuntimeOperationTargetAuthorization{
							Policy: runtimecontract.RuntimeOperationTargetPolicyExactTarget, ExactTargetRefs: []string{"target.txt"},
						},
						RequiredEvidenceKinds: []string{runtimecontract.EvidenceKindValidation},
						RequiredEffectScopes:  []runtimecontract.RuntimeEffectScope{runtimecontract.RuntimeEffectEphemeralSession},
						ValidationRecipeID:    "recipe/pack-val",
						DeclarationRef:        declRef,
					},
				)
			}
		}
		payload, encodeErr := runtimecontract.EncodeRuntimeSemanticPlanPayloadWithManifest(command.SemanticManifest, document)
		if encodeErr != nil {
			t.Errorf("encode semantic pack document: %v", encodeErr)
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

	workspaceObserver := magicevent.NewSimpleObserver(workspaceevents.CommandDestination, hub)
	workspaceObserver.Subscribe(workspaceevents.TopicWorkspaceCommandGet, func(_ magicevent.Event, result magicevent.Result) {
		result.Set(workspaceevents.WorkspaceResult{Workspace: &workspaceevents.Workspace{
			ID: aggregate.Facts.WorkspaceID, DeliverableDirectory: t.TempDir(), InternalDirectory: t.TempDir(),
		}}, nil)
	})
	t.Cleanup(func() { workspaceObserver.Unsubscribe(workspaceevents.TopicWorkspaceCommandGet) })

	fileObserver := magicevent.NewSimpleObserver(runtimecontract.RuntimeModuleFile, hub)
	fileObserver.Subscribe(fileevents.TopicProbeRuntimeSemanticProofFeasibility, func(event magicevent.Event, result magicevent.Result) {
		command := event.Data().(fileevents.ProbeRuntimeSemanticProofFeasibilityCommand)
		obsResult, obsErr := fileevents.NewRuntimeSemanticProofFeasibilityResult(command, runtimecontract.RuntimeSemanticFeasibilityFeasible, command.OwnerCatalog.ObservedRevision, append([]string(nil), command.Proposal.Target.ExactTargetRefs...), nil)
		if obsErr != nil {
			t.Errorf("file probe: %v", obsErr)
			return
		}
		result.Set(obsResult, nil)
	})
	t.Cleanup(func() { fileObserver.Unsubscribe(fileevents.TopicProbeRuntimeSemanticProofFeasibility) })

	shellObserver := magicevent.NewSimpleObserver(runtimecontract.RuntimeModuleShell, hub)
	shellObserver.Subscribe(shellevents.TopicProbeRuntimeSemanticProofFeasibility, func(event magicevent.Event, result magicevent.Result) {
		command := event.Data().(shellevents.ProbeRuntimeSemanticProofFeasibilityCommand)
		var checks []string
		for _, surface := range command.OwnerCatalog.ValidationSurfaces {
			if surface.ID != command.Proposal.ValidationRecipeID {
				continue
			}
			for _, b := range surface.ProofRequirementBindings {
				if b.CoverageWorkItemID == command.Proposal.CoverageWorkItemID {
					checks = append([]string(nil), b.RequiredCheckRefs...)
					break
				}
			}
		}
		obsResult, obsErr := shellevents.NewRuntimeSemanticProofFeasibilityResult(command, runtimecontract.RuntimeSemanticFeasibilityFeasible, command.OwnerCatalog.ObservedRevision, append([]string(nil), command.Proposal.Target.ExactTargetRefs...), nil)
		if obsErr != nil {
			t.Errorf("shell probe: %v", obsErr)
			return
		}
		obsResult.Observation.ValidationRecipeID = command.Proposal.ValidationRecipeID
		obsResult.Observation.RequiredCheckRefs = checks
		result.Set(obsResult, nil)
	})
	t.Cleanup(func() { shellObserver.Unsubscribe(shellevents.TopicProbeRuntimeSemanticProofFeasibility) })

	module := newRuntimeGroundedTargetSequenceModule(t, hub, repo)
	current := aggregate
	for step := 0; step < 12 && current.SemanticPlanning.Phase != runtimecontract.RuntimeSemanticPlanningSealed; step++ {
		next, stepErr := module.driveRuntimeSemanticPlanning(ctx, current)
		if stepErr != nil {
			t.Fatalf("drive step %d from phase %q: %v", step, current.SemanticPlanning.Phase, stepErr)
		}
		current = next
	}
	if current.SemanticPlanning.Phase != runtimecontract.RuntimeSemanticPlanningSealed {
		t.Fatalf("expected RuntimeSemanticPlanningSealed, got phase=%q", current.SemanticPlanning.Phase)
	}
	if proofBatchCalls != 1 || len(seenBatchIDs) != 1 || !slices.Equal(seenBatchIDs[0], []common.CoverageWorkItemID{cwi1, cwi2}) {
		t.Fatalf("expected 1 packed proof_batch call for [%s %s], got calls=%d batches=%v", cwi1, cwi2, proofBatchCalls, seenBatchIDs)
	}
	if len(current.SemanticPlanning.Batches) != 1 {
		t.Fatalf("expected 1 sealed batch, got %d", len(current.SemanticPlanning.Batches))
	}
	for _, row := range current.Facts.Coverage {
		if row.ID == cwi1 || row.ID == cwi2 {
			if row.CurrentBindingRef == nil || row.CWIConvergenceState != runtimecontract.RuntimeCWIConvergenceStateBound {
				t.Fatalf("CWI %s not bound after packed seal: %+v", row.ID, row)
			}
		}
	}
	if _, err := runtime.AdmitRuntimeOwnerStateRecord(runtimeStateRecordFromAggregate(current)); err != nil {
		t.Fatalf("cold reload AdmitRuntimeOwnerStateRecord failed after packed seal: %v", err)
	}
}

func TestRuntimeSemanticBatchPackingInputReviewConflictTriggersInputRevision(t *testing.T) {
	ctx := context.Background()
	hub := magicevent.NewHub(32)
	t.Cleanup(func() { hub.Terminate(ctx) })

	cwi1 := common.CoverageWorkItemID("cwi-rev-1")
	cwi2 := common.CoverageWorkItemID("cwi-rev-2")
	targetText1 := "review one passes"
	targetText2 := "review two passes"

	policy := runtimecontract.RuntimeImplementationWorkPolicy{
		ProtocolRef:              runtimecontract.RuntimeImplementationWorkProtocolV1,
		InputRevisionProtocolRef: runtimecontract.RuntimeValidationInputRevisionProtocolV1,
		OwnerModuleID:            runtimecontract.RuntimeModuleFile,
		AllowedOperations:        []runtimecontract.RuntimeOperationVariantRef{{Kind: runtimecontract.StepKindFileEdit}},
		AllowedTargetPolicies:    []runtimecontract.RuntimeOperationTargetPolicy{runtimecontract.RuntimeOperationTargetPolicyExistingOwnerScope},
		TargetSelectorRef:        runtimecontract.RuntimeImplementationWorkFileWorkspaceDeliverableSelectorRef,
		TargetSelectorOwnerRef:   "profile/rev-pack",
		TargetSelectorSubjectRef: "original-input",
		MaxRepeatedWorkStates:    2,
		MaxTargetsPerRound:       1,
		RequireFreshObservation:  true,
		RequireFreshValidation:   true,
		ProtectValidationInputs:  true,
	}

	bootstrap := runtimeBootstrap()
	bootstrap.Definition.CapabilityContract = []string{runtimecontract.StepKindFileEdit, runtimecontract.RuntimeBlockKindManagedValidationSession}
	bootstrap.Slices = []runtimecontract.RuntimeAcceptanceSlice{{
		ID:                    "slice-rev",
		CoverageWorkItemIDs:   []common.CoverageWorkItemID{cwi1, cwi2},
		RequiredEvidenceKinds: []string{runtimecontract.EvidenceKindValidation},
	}}
	bootstrap.CoverageItems = []runtimecontract.RuntimeCoverageItem{
		{ID: cwi1, SliceID: "slice-rev", SourceScope: "dodItem", SourceID: "dod/rev-1", TargetText: targetText1, Order: 1},
		{ID: cwi2, SliceID: "slice-rev", SourceScope: "dodItem", SourceID: "dod/rev-2", TargetText: targetText2, Order: 2},
	}
	makeDefFocus := func(id string, cwi common.CoverageWorkItemID, dodID, text, check string) runtimecontract.RuntimeDefinitionFocus {
		p := policy
		return runtimecontract.RuntimeDefinitionFocus{
			ID:                       id,
			SliceID:                  "slice-rev",
			CoverageWorkItemIDs:      []common.CoverageWorkItemID{cwi},
			RequiredEvidenceKinds:    []string{runtimecontract.EvidenceKindValidation},
			AcceptedStepKinds:        []string{runtimecontract.RuntimeBlockKindManagedValidationSession},
			ValidationRecipeID:       "recipe/rev-val",
			RequiredCheckRefs:        []string{check},
			AssessmentScope:          "dodItem",
			AssessmentID:             dodID,
			AssessmentText:           text,
			EvidenceDeclarationRef:   runtimecontract.CanonicalRuntimeDefinitionEvidenceDeclarationRef("dodItem", dodID),
			ImplementationWorkPolicy: &p,
		}
	}
	bootstrap.DefinitionFocuses = []runtimecontract.RuntimeDefinitionFocus{
		makeDefFocus("focus-rev-1", cwi1, "dod/rev-1", targetText1, "check/rev-1"),
		makeDefFocus("focus-rev-2", cwi2, "dod/rev-2", targetText2, "check/rev-2"),
	}
	pCopy := policy
	bootstrap.Activation.ExecutionContract.ProfileContracts = []runtimecontract.RuntimeProfileContract{{
		ID: "rev-pack",
		EvidenceRequirements: []runtimecontract.RuntimeProfileEvidenceRequirement{
			{ID: "*", Scope: "dodItem", RequiredEvidenceKinds: []string{runtimecontract.EvidenceKindValidation}, AcceptedStepKinds: []string{runtimecontract.RuntimeBlockKindManagedValidationSession}, ImplementationWorkPolicy: &pCopy},
		},
	}}
	bootstrap.Requirements = []runtimecontract.RuntimeRequirement{
		{Kind: runtimecontract.PrerequisiteKindCapability, OwnerModuleID: runtimecontract.RuntimeModuleFile, CapabilityClass: runtimecontract.RuntimeCapabilityClassStateChange, RequiredCapabilities: []string{runtimecontract.StepKindFileEdit}},
		{Kind: runtimecontract.PrerequisiteKindOperationAdmissibility, OwnerModuleID: runtimecontract.RuntimeModuleFile, RequiredCapabilities: []string{runtimecontract.StepKindFileEdit}, Reason: "File inventory"},
	}
	bootstrap = runtimeTestBootstrapWithReboundBindings(bootstrap)

	facts, err := bootstrap.InitialFacts("ws-rev-pack", "run-rev-pack")
	if err != nil {
		t.Fatal(err)
	}
	facts.Focus.CoverageEvidenceBindings = nil
	facts.Focus.TargetRefs = []string{"input.go"}
	facts.Capabilities = runtimecontract.RuntimeCapabilities{
		StateChangeKinds: []string{runtimecontract.StepKindFileEdit},
		ValidationKinds:  []string{runtimecontract.RuntimeBlockKindManagedValidationSession},
	}
	fileCatalog := runtimecontract.RuntimeOperationAdmissibility{
		PrerequisiteID: "semantic-file-rev", OwnerModuleID: runtimecontract.RuntimeModuleFile,
		OperationKinds: []string{runtimecontract.StepKindFileEdit}, TargetRefs: []string{"input.go"},
		OperationVariants: []runtimecontract.RuntimeOperationAdmissibilityVariant{{
			Kind:                  runtimecontract.StepKindFileEdit,
			AllowedTargetPolicies: []runtimecontract.RuntimeOperationTargetPolicy{runtimecontract.RuntimeOperationTargetPolicyExistingOwnerScope},
		}},
		ObservedRevision: "file-rev-1",
	}
	fileCatalog.SnapshotID = runtimecontract.StableRuntimeOperationAdmissibilitySnapshotID(fileCatalog)
	shellCatalog := runtimecontract.RuntimeOperationAdmissibility{
		PrerequisiteID:       "semantic-shell-rev",
		OwnerModuleID:        runtimecontract.RuntimeModuleShell,
		OperationKinds:       []string{runtimecontract.RuntimeBlockKindManagedValidationSession},
		TargetRefs:           []string{"input.go"},
		ValidationRecipeRefs: []string{"recipe/rev-val"},
		ValidationRecipes:    []runtimecontract.RuntimeValidationRecipe{{ID: "recipe/rev-val", Command: "true", AdapterRef: "owner/review"}},
		ValidationSurfaces: []runtimecontract.RuntimeValidationSurface{{
			ID: "recipe/rev-val", OwnerModuleID: runtimecontract.RuntimeModuleShell,
			OperationKind: runtimecontract.RuntimeBlockKindManagedValidationSession,
			Readiness:     runtimecontract.RuntimeValidationSurfaceReady, InputSchemaHash: "rev-schema-v1", InputBindingRef: "rev-input-v1",
			InputTargetRefs: []string{"input.go"}, InputTargetOwnerModuleID: runtimecontract.RuntimeModuleFile,
			CheckRefs: []string{"check/rev-1", "check/rev-2"}, ProofApplicability: runtimecontract.RuntimeValidationProofDirect,
			EffectScope: runtimecontract.RuntimeEffectEphemeralSession, IdempotencyClass: runtimecontract.RuntimeOperationIdempotencyAtMostOnce,
		}},
		OperationPolicies: []runtimecontract.RuntimeOperationPolicyFact{{
			ID: "rev-managed-val-policy", OwnerModuleID: runtimecontract.RuntimeModuleShell,
			OperationKind: runtimecontract.RuntimeBlockKindManagedValidationSession,
			EffectScope:   runtimecontract.RuntimeEffectEphemeralSession, IdempotencyClass: runtimecontract.RuntimeOperationIdempotencyAtMostOnce,
		}},
		ObservedRevision: "shell-rev-1",
	}
	shellCatalog.SnapshotID = runtimecontract.StableRuntimeOperationAdmissibilitySnapshotID(shellCatalog)
	facts.Resources.OperationAdmissibilities = []runtimecontract.RuntimeOperationAdmissibility{shellCatalog}
	facts, err = runtimeTestBindExactManagedValidationProofFacts(facts)
	if err != nil {
		t.Fatalf("bind rev proof facts: %v", err)
	}
	// Attach InputReview subjects to BOTH CWIs on the same surface.
	for i := range facts.Resources.OperationAdmissibilities {
		c := &facts.Resources.OperationAdmissibilities[i]
		if c.OwnerModuleID != runtimecontract.RuntimeModuleShell {
			continue
		}
		for j := range c.ValidationRecipes {
			c.ValidationRecipes[j].InputReviewProtocolRef = runtimecontract.RuntimeValidationInputReviewProtocol
		}
		for j := range c.ValidationSurfaces {
			for k := range c.ValidationSurfaces[j].ProofRequirementBindings {
				b := &c.ValidationSurfaces[j].ProofRequirementBindings[k]
				content := "package fixture\n// original independent input\n"
				b.InputReview = &runtimecontract.RuntimeValidationInputReviewSubject{
					ProtocolRef:     runtimecontract.RuntimeValidationInputReviewProtocol,
					EvaluationScope: runtimecontract.RuntimeValidationInputSemantics,
					Files:           []runtimecontract.RuntimeValidationInputReviewFile{{TargetRef: "input.go", Content: content, ContentHash: runtimecontract.RuntimeValidationInputContentHash(content)}},
				}
				b.InputReview.Hash = runtimecontract.StableRuntimeValidationInputReviewSubjectHash(*b.InputReview, *b)
			}
		}
		c.SnapshotID = runtimecontract.StableRuntimeOperationAdmissibilitySnapshotID(*c)
	}
	// Sync proof requirement binding hashes inside Focus/Coverage if needed via rebound catalog.
	var reboundShell runtimecontract.RuntimeOperationAdmissibility
	for _, cat := range facts.Resources.OperationAdmissibilities {
		if cat.OwnerModuleID == runtimecontract.RuntimeModuleShell {
			reboundShell = cat
		}
	}
	reboundFile := fileCatalog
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
	facts.Resources.PrerequisiteObservations = []runtimecontract.RuntimePrerequisiteObservation{shellObs}
	facts.Prerequisites.Satisfied = []runtimecontract.RuntimePrerequisite{shellPrereq}
	filePrereqObs := magicevent.NewSimpleObserver(runtimecontract.RuntimeModuleFile, hub)
	filePrereqObs.Subscribe(fileevents.TopicAcquireRuntimeOperationAdmissibility, func(event magicevent.Event, result magicevent.Result) {
		cmd := event.Data().(fileevents.AcquireRuntimeOperationAdmissibilityCommand)
		adm := reboundFile.Clone()
		adm.PrerequisiteID = cmd.PrerequisiteID
		adm.SnapshotID = runtimecontract.StableRuntimeOperationAdmissibilitySnapshotID(adm)
		obs := runtimeFileAdmissibilityObservation(adm)
		result.Set(fileevents.AcquireRuntimeOperationAdmissibilityResult{
			Acquisition: runtimecontract.RuntimeOperationAdmissibilityAcquisition{
				WorkspaceID:         cmd.WorkspaceID,
				RunID:               cmd.RunID,
				AuthoritySnapshotID: cmd.AuthoritySnapshotID,
				Admissibility:       adm,
				Observation:         obs,
			},
		}, nil)
	})
	t.Cleanup(func() { filePrereqObs.Unsubscribe(fileevents.TopicAcquireRuntimeOperationAdmissibility) })
	facts.Resources.TargetSnapshots = []runtimecontract.TargetSnapshot{{
		TargetRef: "input.go", ContentHash: "rev-target-v1", ContentState: runtimecontract.SnapshotContentStateComplete,
	}}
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
	// Mark pre-validation implementation purpose settled as terminal_proof so
	// driveRuntimeSemanticPlanning proceeds directly to ordinary proof planning
	// (with both cwi-rev-1 and cwi-rev-2 carrying InputReview != nil).
	aggregate.ImplementationWork.PurposeChoices = []runtimecontract.RuntimeImplementationWorkPurposeChoice{{
		CoverageWorkItemID:   cwi1,
		ScopeRequestID:       "scope-pre-review",
		SemanticManifestHash: "manifest-pre-review",
		LogicalRequestID:     "req-pre-review",
		DocumentHash:         "doc-pre-review",
		Purpose:              runtimecontract.RuntimeImplementationWorkPurposeTerminal,
	}}
	repo.aggregate = aggregate

	var proofBatchIDs [][]common.CoverageWorkItemID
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
		document := runtimecontract.RuntimeSemanticPlanDocument{
			SchemaVersion: runtimecontract.RuntimeSemanticPlanDocumentSchemaCurrent,
			ManifestHash:  command.SemanticManifest.Hash, DefinitionSeedHash: command.SemanticManifest.DefinitionSeedHash,
			PlanStep: command.SemanticContext.PlanStep,
		}
		if command.SemanticContext.PlanStep == runtimecontract.RuntimeSemanticPlanStepCoverageOrder {
			document.CoverageOrder = []common.CoverageWorkItemID{cwi1, cwi2}
		} else {
			batchIDs := append([]common.CoverageWorkItemID(nil), command.SemanticContext.BatchCoverageWorkItemIDs...)
			proofBatchIDs = append(proofBatchIDs, batchIDs)
			document.BatchID = command.SemanticContext.BatchID
			document.BatchSequence = command.SemanticContext.BatchSequence
			document.BatchCoverageWorkItemIDs = batchIDs
			for _, id := range batchIDs {
				var declRef, criterion string
				for _, ob := range command.SemanticManifest.ProofObligations {
					if ob.CoverageWorkItemID == id {
						declRef = runtimecontract.RuntimeSemanticCurrentDeclarationRef(ob)
					}
				}
				for _, item := range command.SemanticManifest.CoverageItems {
					if item.ID == id {
						criterion = item.TargetText
					}
				}
				prop := runtimecontract.RuntimeSemanticProofProposal{
					CoverageWorkItemID: id, OwnerModuleID: runtimecontract.RuntimeModuleShell, OperationKind: runtimecontract.RuntimeBlockKindManagedValidationSession,
					Target: runtimecontract.RuntimeOperationTargetAuthorization{
						Policy: runtimecontract.RuntimeOperationTargetPolicyExactTarget, ExactTargetRefs: []string{"input.go"},
					},
					RequiredEvidenceKinds: []string{runtimecontract.EvidenceKindValidation},
					RequiredEffectScopes:  []runtimecontract.RuntimeEffectScope{runtimecontract.RuntimeEffectEphemeralSession},
					ValidationRecipeID:    "recipe/rev-val",
					DeclarationRef:        declRef,
				}
				binding, ok := runtimecontract.RuntimeSemanticValidationInputReviewBinding(prop, command.SemanticManifest.OwnerCatalogs)
				if !ok || binding.InputReview == nil {
					t.Errorf("missing InputReview binding for %s", id)
					return
				}
				checks := make([]runtimecontract.RuntimeValidationInputCheckReview, 0, len(binding.RequiredCheckRefs))
				for _, reqCheck := range binding.RequiredCheckRefs {
					checks = append(checks, runtimecontract.RuntimeValidationInputCheckReview{
						RequiredCheckRef: reqCheck,
						Conclusion:       runtimecontract.RuntimeValidationInputConflict,
						Reason:           "input assertion conflicts with criterion",
						InputTargetRefs:  []string{"input.go"},
						Obligations: []runtimecontract.RuntimeValidationInputObligationReview{{
							CriterionText:   criterion,
							Finding:         runtimecontract.RuntimeValidationInputConflicting,
							Reason:          "contradicts original criterion",
							InputTargetRefs: []string{"input.go"},
						}},
					})
				}
				prop.ValidationInputReview = &runtimecontract.RuntimeValidationInputReview{
					SubjectHash: binding.InputReview.Hash,
					Checks:      checks,
				}
				document.Proposals = append(document.Proposals, prop)
			}
		}
		payload, encodeErr := runtimecontract.EncodeRuntimeSemanticPlanPayloadWithManifest(command.SemanticManifest, document)
		if encodeErr != nil {
			t.Errorf("encode semantic review conflict document: %v", encodeErr)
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

	workspaceObserver := magicevent.NewSimpleObserver(workspaceevents.CommandDestination, hub)
	workspaceObserver.Subscribe(workspaceevents.TopicWorkspaceCommandGet, func(_ magicevent.Event, result magicevent.Result) {
		result.Set(workspaceevents.WorkspaceResult{Workspace: &workspaceevents.Workspace{
			ID: aggregate.Facts.WorkspaceID, DeliverableDirectory: t.TempDir(), InternalDirectory: t.TempDir(),
		}}, nil)
	})
	t.Cleanup(func() { workspaceObserver.Unsubscribe(workspaceevents.TopicWorkspaceCommandGet) })

	module := newRuntimeGroundedTargetSequenceModule(t, hub, repo)
	current := aggregate
	retiredForInputRevision := false
	for step := 0; step < 10 && current.Decision.Terminal == nil; step++ {
		next, stepErr := module.driveRuntimeSemanticPlanning(ctx, current)
		if stepErr != nil {
			t.Fatalf("drive step %d from phase %q: %v", step, current.SemanticPlanning.Phase, stepErr)
		}
		current = next
		for _, g := range current.SemanticPlanning.History {
			if g.Reason == runtimecontract.RuntimeSemanticPlanningRetirementInputRevision {
				retiredForInputRevision = true
				break
			}
		}
		if retiredForInputRevision {
			break
		}
	}
	if len(proofBatchIDs) == 0 || !slices.Equal(proofBatchIDs[0], []common.CoverageWorkItemID{cwi1}) {
		t.Fatalf("InputReview CWI must stay singleton in proof_batch, got batches=%v phase=%s decision=%s terminal=%+v",
			proofBatchIDs, current.SemanticPlanning.Phase, current.Decision.State, current.Decision.Terminal)
	}
	if !retiredForInputRevision {
		t.Fatalf("expected InputReview conflict to retire for InputRevision, got phase=%q terminal=%+v history=%+v",
			current.SemanticPlanning.Phase, current.Decision.Terminal, current.SemanticPlanning.History)
	}
	if current.Decision.Terminal != nil || current.SemanticPlanning.Phase != runtimecontract.RuntimeSemanticPlanningRequired {
		t.Fatalf("expected non-terminal Required phase after InputRevision retirement, got phase=%q terminal=%+v",
			current.SemanticPlanning.Phase, current.Decision.Terminal)
	}
}
