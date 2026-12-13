package runtime

import (
	"context"
	magicevent "github.com/muidea/magicCommon/event"
	filebiz "github.com/muidea/workorch/internal/modules/blocks/file/biz"
	"github.com/muidea/workorch/internal/pkg/common"
	rc "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
	"os"
	"path/filepath"
	"testing"
)

func TestImplementationRepeatedStateGuardUsesRealEffectsAcrossReload(t *testing.T) {
	ctx := context.Background()
	hub := magicevent.NewHub(16)
	t.Cleanup(func() { hub.Terminate(ctx) })
	file, err := filebiz.New(hub, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err = file.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { file.Teardown(ctx) })
	directory := t.TempDir()
	if err = os.WriteFile(filepath.Join(directory, "target.txt"), []byte("state A"), 0600); err != nil {
		t.Fatal(err)
	}
	owner := &implementationWorkRealFileFixture{hub: hub, directory: directory, maxRepeatedStates: 2, contentForRound: func(n int) string {
		if n%2 == 0 {
			return "state A"
		}
		return "state B"
	}}
	var a RuntimeAggregate
	for n := 1; n <= 4; n++ {
		a = implementationWorkPrivatePipeline(t, rc.RuntimeImplementationWorkPurposeEffect, []string{"target.txt"}, owner)
		if a.Facts.Failure != nil || len(a.ImplementationWork.Rounds) != n {
			t.Fatal("guard counted effective ordinal", n)
		}
		a = refreshImplementationHistoryTestOwners(t, owner, a)
	}
	before := a.CloneRaw()
	// Verify SemanticWorkContext exposes RepeatedWorkPriorOrdinals on repeated states without mutating Manifest.Hash.
	for _, g := range before.SemanticPlanning.AllHistory() {
		if g.Reason == rc.RuntimeSemanticPlanningRetirementImplementationPurpose &&
			g.Snapshot.Manifest != nil &&
			len(g.Snapshot.Manifest.ProofObligations) == 1 &&
			g.Snapshot.Manifest.ProofObligations[0].ImplementationWork != nil &&
			g.Snapshot.Manifest.ProofObligations[0].ImplementationWork.RepeatedWorkStates > 0 {
			checkAgg := before.CloneRaw()
			checkAgg.SemanticPlanning.Manifest = g.Snapshot.Manifest
			workCtx, ctxErr := SemanticWorkContext(checkAgg, *g.Snapshot.Manifest)
			if ctxErr != nil {
				t.Fatalf("SemanticWorkContext on repeated round failed: %v", ctxErr)
			}
			if len(workCtx.RepeatedWorkPriorOrdinals) != g.Snapshot.Manifest.ProofObligations[0].ImplementationWork.RepeatedWorkStates {
				t.Fatalf("SemanticWorkContext.RepeatedWorkPriorOrdinals = %v, want len %d", workCtx.RepeatedWorkPriorOrdinals, g.Snapshot.Manifest.ProofObligations[0].ImplementationWork.RepeatedWorkStates)
			}
		}
	}
	failed := implementationWorkPrivatePipeline(t, rc.RuntimeImplementationWorkPurposeStalled, []string{"target.txt"}, owner)
	if len(failed.ImplementationWork.Rounds) != 4 || failed.Facts.Failure == nil || failed.Facts.Failure.Code != "implementation_work_repeated_state_exhausted" || failed.Facts.Failure.Class != rc.FailureClassNoProgressExhausted {
		t.Fatal("cycle did not stop before extra effect", failed.Facts.Failure)
	}
	if len(failed.OperationReceipts) != len(before.OperationReceipts) || failed.Decision.State != rc.ConvergenceStateFailed {
		t.Fatal("cycle guard created effects or lost terminal")
	}
	if err = failed.Validate(); err != nil {
		t.Fatal("reload lost original repetition sources", err)
	}
	tampered := failed.CloneRaw()
	for n := range tampered.SemanticPlanning.History {
		s := &tampered.SemanticPlanning.History[n].Snapshot
		if s.Manifest == nil {
			continue
		}
		for j := range s.Manifest.ProofObligations {
			w := s.Manifest.ProofObligations[j].ImplementationWork
			if w != nil && w.PurposeChoiceOnly && !w.EffectAvailable {
				w.RepeatedWorkStates = 0
				w.EffectAvailable = true
				s.Manifest.Hash = rc.StableRuntimeSemanticPlanManifestHash(*s.Manifest)
			}
		}
	}
	if err = tampered.Validate(); err == nil {
		t.Fatal("forged reset accepted")
	}
}

func TestUnverifiedEffectCheckpointRequiresTerminalProofAndResetsAfterReopen(t *testing.T) {
	_, _, base := implementationWorkPurposeController(t)
	cwi := base.Facts.Focus.CoverageWorkItemIDs[0]

	base.Facts.DefinitionFocuses[0].ImplementationWorkPolicy.MaxUnverifiedEffectRounds = 2
	base.Facts.Activation.ExecutionContract.ProfileContracts[0].EvidenceRequirements[0].ImplementationWorkPolicy.MaxUnverifiedEffectRounds = 2
	runtimeTestSealCurrentPolicies(&base.Facts)

	previewReq, err := NextRuntimeImplementationWorkScopeRequest(base)
	if err != nil || previewReq == nil {
		t.Fatalf("NextRuntimeImplementationWorkScopeRequest = (%+v, %v)", previewReq, err)
	}
	selection := rc.RuntimeTargetSelection{
		PrerequisiteID: previewReq.RequestID, OwnerModuleID: previewReq.Policy.OwnerModuleID, TargetRole: "implementation_work",
		SelectorRef: previewReq.Policy.TargetSelectorRef, SelectorOwnerRef: previewReq.Policy.TargetSelectorOwnerRef,
		SelectorSubjectRef: previewReq.Policy.TargetSelectorSubjectRef, SelectorCandidateRefs: previewReq.Policy.TargetSelectorCandidateRefs,
		Disposition: rc.RuntimeTargetSelectionSelected, TargetRefs: []string{"target.txt"}, CandidateTargetRefs: []string{"target.txt"},
		CandidateCount: 1, ObservedRevision: previewReq.ManifestBinding.Manifest.Revision,
	}
	selection.SnapshotID = rc.StableRuntimeTargetSelectionSnapshotID(selection)
	selObs := previewReq.ManifestBinding.Observation
	selObs.PrerequisiteID, selObs.Kind, selObs.ContentHash = previewReq.RequestID, rc.PrerequisiteKindTargetSelection, selection.SnapshotID
	selObs.ObservationID = rc.StableRuntimePrerequisiteObservationID(selObs)
	preview := rc.RuntimeImplementationWorkScopePreview{
		Request: *previewReq,
		Observation: &rc.RuntimeImplementationWorkScopeObservation{
			Request: *previewReq, Selection: selection, Observation: selObs,
			Content: &rc.RuntimeImplementationWorkContent{
				ProtocolRef: rc.RuntimeImplementationWorkContentV1, ManifestRevision: selection.ObservedRevision,
				Snapshots: []rc.TargetSnapshot{{TargetRef: "target.txt", Content: "v1", ContentHash: rc.RuntimeValidationInputContentHash("v1"), ContentState: rc.SnapshotContentStateComplete, Size: 2}},
			},
		},
	}

	compileAt := func(choices []rc.RuntimeImplementationWorkPurposeChoice, reopens []rc.RuntimeImplementationWorkReopen) rc.RuntimeSemanticPlanManifest {
		t.Helper()
		manifest, err := rc.CompileRuntimeSemanticImplementationPurposeManifest(
			base.Facts.WorkspaceID, base.Facts.RunID, base.Definition, base.Facts.DefinitionSeed,
			base.Facts.DefinitionFocuses, base.Facts.Activation.ExecutionContract,
			base.Facts.Resources.OperationAdmissibilities, preview, nil, choices, reopens,
		)
		if err != nil {
			t.Fatal(err)
		}
		return manifest
	}

	twoEffects := []rc.RuntimeImplementationWorkPurposeChoice{
		{CoverageWorkItemID: cwi, ScopeRequestID: "req-1", Purpose: rc.RuntimeImplementationWorkPurposeEffect},
		{CoverageWorkItemID: cwi, ScopeRequestID: "req-2", Purpose: rc.RuntimeImplementationWorkPurposeEffect},
	}
	mCheckpoint := compileAt(twoEffects, nil)
	workCheckpoint := mCheckpoint.ProofObligations[0].ImplementationWork
	if workCheckpoint.UnverifiedEffectRounds != 2 || !workCheckpoint.UnverifiedEffectCheckpointRequired || workCheckpoint.EffectAvailable {
		t.Fatalf("expected checkpoint after 2 unverified effects, got %+v", workCheckpoint)
	}

	// terminal_proof is accepted; implementation_stalled and implementation_effect are rejected.
	doc := rc.RuntimeSemanticPlanDocument{
		SchemaVersion: rc.RuntimeSemanticPlanDocumentSchemaCurrent, ManifestHash: mCheckpoint.Hash,
		DefinitionSeedHash: mCheckpoint.DefinitionSeedHash, PlanStep: rc.RuntimeSemanticPlanStepCoverageOrder,
		CoverageOrder: []common.CoverageWorkItemID{cwi}, ImplementationPurpose: rc.RuntimeImplementationWorkPurposeStalled,
		ImplementationIntent: &rc.RuntimeImplementationIntent{
			DeclarationRef: mCheckpoint.ProofObligations[0].DeclarationRef,
			ContentHash:    workCheckpoint.Scope.Content.Hash(),
			RemainingWork:  "verify work", Reason: "checkpoint reached",
			RequirementReviews: []rc.RuntimeImplementationRequirementReview{{RequirementRef: mCheckpoint.ProofObligations[0].DeclarationRef, WorkRequired: true}},
		},
	}
	if err := doc.ValidateAgainstManifest(mCheckpoint); err == nil {
		t.Fatal("checkpoint unexpectedly allowed implementation_stalled")
	}
	doc.ImplementationPurpose = rc.RuntimeImplementationWorkPurposeTerminal
	doc.ImplementationIntent.RequirementReviews[0].WorkRequired = false
	if err := doc.ValidateAgainstManifest(mCheckpoint); err != nil {
		t.Fatalf("checkpoint rejected terminal_proof: %v", err)
	}

	// After failure-backed reopen watermark, UnverifiedEffectRounds resets to 0 for a fresh wave.
	reopens := []rc.RuntimeImplementationWorkReopen{{CoverageWorkItemID: cwi, AfterPurposeChoiceCount: len(twoEffects)}}
	mFresh := compileAt(twoEffects, reopens)
	workFresh := mFresh.ProofObligations[0].ImplementationWork
	if workFresh.UnverifiedEffectRounds != 0 || workFresh.UnverifiedEffectCheckpointRequired || !workFresh.EffectAvailable {
		t.Fatalf("expected fresh wave after reopen watermark, got %+v", workFresh)
	}

	// Disabled checkpoint (MaxUnverifiedEffectRounds == 0) preserves 0 count across prior ordinary effects (in-flight run replay safety).
	disabledBase := base.CloneRaw()
	disabledBase.Facts.DefinitionFocuses[0].ImplementationWorkPolicy.MaxUnverifiedEffectRounds = 0
	disabledBase.Facts.Activation.ExecutionContract.ProfileContracts[0].EvidenceRequirements[0].ImplementationWorkPolicy.MaxUnverifiedEffectRounds = 0
	runtimeTestSealCurrentPolicies(&disabledBase.Facts)
	disabledReq, err := NextRuntimeImplementationWorkScopeRequest(disabledBase)
	if err != nil || disabledReq == nil {
		t.Fatalf("disabled NextRuntimeImplementationWorkScopeRequest = (%+v, %v)", disabledReq, err)
	}
	disabledSel := selection
	disabledSel.PrerequisiteID = disabledReq.RequestID
	disabledSel.SnapshotID = rc.StableRuntimeTargetSelectionSnapshotID(disabledSel)
	disabledObs := selObs
	disabledObs.PrerequisiteID = disabledReq.RequestID
	disabledObs.ContentHash = disabledSel.SnapshotID
	disabledObs.ObservationID = rc.StableRuntimePrerequisiteObservationID(disabledObs)
	disabledPreview := rc.RuntimeImplementationWorkScopePreview{
		Request: *disabledReq,
		Observation: &rc.RuntimeImplementationWorkScopeObservation{
			Request: *disabledReq, Selection: disabledSel, Observation: disabledObs,
			Content: preview.Observation.Content.Clone(),
		},
	}
	mDisabled, err := rc.CompileRuntimeSemanticImplementationPurposeManifest(
		disabledBase.Facts.WorkspaceID, disabledBase.Facts.RunID, disabledBase.Definition, disabledBase.Facts.DefinitionSeed,
		disabledBase.Facts.DefinitionFocuses, disabledBase.Facts.Activation.ExecutionContract,
		disabledBase.Facts.Resources.OperationAdmissibilities, disabledPreview, nil, twoEffects, nil,
	)
	if err != nil {
		t.Fatalf("disabled checkpoint CompileRuntimeSemanticImplementationPurposeManifest failed: %v", err)
	}
	workDisabled := mDisabled.ProofObligations[0].ImplementationWork
	if workDisabled.UnverifiedEffectRounds != 0 || workDisabled.UnverifiedEffectCheckpointRequired || !workDisabled.EffectAvailable {
		t.Fatalf("disabled checkpoint unexpectedly counted prior effects: %+v", workDisabled)
	}
}
