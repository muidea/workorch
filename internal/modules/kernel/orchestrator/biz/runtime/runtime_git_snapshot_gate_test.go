package runtime

import (
	"context"
	"errors"
	"testing"

	"github.com/muidea/workorch/internal/pkg/common"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

func TestSM2BlocksAssessmentAndCompleteWhileCapabilityStateSequenceRequired(t *testing.T) {
	facts := multiOperationFixtureFacts(t)
	facts.StateChange = runtimecontract.RuntimeStateChangeLedger{Required: false, Satisfied: true}
	facts = runtimeTestFactsWithCurrentFocusBindings(t, facts, runtimecontract.RuntimeDefinitionContext{StartupInputHash: "startup-input-test", Revision: facts.DefinitionRevision})
	facts = runtimeTestFactsWithCanonicalCWIProjection(t, facts)
	facts.Focus.RequireAssessment = false
	for i := range facts.DefinitionFocuses {
		facts.DefinitionFocuses[i].RequireAssessment = false
	}

	seq := []runtimecontract.RuntimeRequiredOperationVariant{
		{RequirementID: "op-a", Kind: runtimecontract.StepKindFileWrite, TargetRef: "a.txt"},
		{RequirementID: "op-b", Kind: runtimecontract.StepKindFileWrite, TargetRef: "b.txt", DependsOnRequirementIDs: []string{"op-a"}},
	}
	facts.Prerequisites.Satisfied = append(facts.Prerequisites.Satisfied, runtimecontract.RuntimePrerequisite{
		ID: "cap-state-seq", Kind: runtimecontract.PrerequisiteKindCapabilityState,
		OwnerModuleID: runtimecontract.RuntimeModuleFile, CapabilityStateKind: "test_operation_sequence", SubjectRef: "workspace_deliverable",
	})
	facts.Resources.CapabilityStates = []runtimecontract.RuntimeCapabilityStateSnapshot{{
		RequirementID: "cap-state-seq", AcquisitionKey: "acq-seq", OwnerModuleID: runtimecontract.RuntimeModuleFile,
		CapabilityStateKind: "test_operation_sequence", SubjectRef: "workspace_deliverable",
		ObservedRevision: "rev-dirty", ContentHash: "dirty-hash",
		Disposition:               runtimecontract.RuntimeCapabilityStateSequenceRequired,
		RequiredOperationSequence: seq, QueryReceiptRef: "rec-1",
	}}
	facts.Resources.CapabilityStates[0].SnapshotID = runtimecontract.StableRuntimeCapabilityStateSnapshotID(facts.Resources.CapabilityStates[0])

	// Inject an accepted state_change evidence for this binding (simulating partial state change).
	facts.Evidence.Accepted = []runtimecontract.EvidenceFact{{
		ID: "ev-partial", Kind: runtimecontract.EvidenceKindStateChange, FocusID: facts.Focus.ID,
		SubjectRef: "op-a", SourceRef: "receipt/partial", DispatchID: "d-1", OperationID: "op-a",
		BindingRefs: []string{facts.Focus.CoverageEvidenceBindings[0].ID}, CoverageWorkItemIDs: []common.CoverageWorkItemID{facts.Focus.CoverageWorkItemIDs[0]},
		Revision: "runtime-evidence-00000000000000000001",
	}}
	facts.EvidenceRevision = "runtime-evidence-00000000000000000001"
	facts = facts.Normalized()

	decision, err := ReduceRuntimeState(facts, nil)
	if err != nil {
		t.Fatalf("ReduceRuntimeState(dirty): %v", err)
	}
	if decision.State != runtimecontract.ConvergenceStateNeedStateChange || len(decision.RequiredOutput.RequiredOperationSequence) != 2 {
		t.Fatalf("expected need_state_change with sequence while CapabilityState is SequenceRequired, got state=%s seq=%+v", decision.State, decision.RequiredOutput.RequiredOperationSequence)
	}
	if msg := canonicalAssessmentEvidenceQualityFailureForPurpose(RuntimeAggregate{Facts: facts}, facts.Focus.CoverageWorkItemIDs[0], []string{"ev-partial"}, runtimecontract.RuntimeAssessmentPurposeDefinitionProof); msg == "" {
		t.Fatalf("expected assessment quality gate to reject satisfied claim while CapabilityState is SequenceRequired")
	}

	// Once CapabilityState refreshes to Ready, SM-2 advances normally to complete.
	facts.Resources.CapabilityStates[0].Disposition = runtimecontract.RuntimeCapabilityStateReady
	facts.Resources.CapabilityStates[0].RequiredOperationSequence = nil
	facts.Resources.CapabilityStates[0].ObservedRevision = "rev-clean"
	facts.Resources.CapabilityStates[0].ContentHash = "clean-hash"
	facts.Resources.CapabilityStates[0].SnapshotID = runtimecontract.StableRuntimeCapabilityStateSnapshotID(facts.Resources.CapabilityStates[0])

	readyDecision, err := ReduceRuntimeState(facts, nil)
	if err != nil {
		t.Fatalf("ReduceRuntimeState(ready): %v", err)
	}
	if readyDecision.State != runtimecontract.ConvergenceStateComplete {
		t.Fatalf("expected complete after CapabilityState refreshed Ready, got state=%s", readyDecision.State)
	}
}

func TestSM2PreCompleteChecksTerminalSnapshotSources(t *testing.T) {
	facts := multiOperationFixtureFacts(t)
	facts.StateChange = runtimecontract.RuntimeStateChangeLedger{Required: false, Satisfied: true}
	facts = runtimeTestFactsWithCurrentFocusBindings(t, facts, runtimecontract.RuntimeDefinitionContext{StartupInputHash: "startup-input-test", Revision: facts.DefinitionRevision})
	facts = runtimeTestFactsWithCanonicalCWIProjection(t, facts)
	facts.Focus.RequireAssessment = false

	cwiID := facts.Focus.CoverageWorkItemIDs[0]
	rule := runtimecontract.RuntimeLineageAssertionRule{
		Ref: "snapshot-rule", Kind: runtimecontract.RuntimeLineageTerminalOwnerSnapshot,
		ConsumptionPoint:    runtimecontract.RuntimeProofPhasePostTerminalDelivery,
		TerminalContractRef: runtimecontract.RuntimeTerminalSnapshotProofContract,
		OwnerModuleID:       runtimecontract.RuntimeModuleGit, OperationKind: runtimecontract.StepKindGitWrite,
		OperationVariantID: "commit", RequiredEffectScope: runtimecontract.RuntimeEffectWorkspaceDurable,
		ReceiptSourceScope: "dodItem", ReceiptSourceID: string(cwiID),
		ValidationSourceScope: "dodItem", ValidationSourceID: "cwi-val",
	}
	facts.Activation.ExecutionContract.ProfileContracts = []runtimecontract.RuntimeProfileContract{{
		ID: "default",
		EvidenceRequirements: []runtimecontract.RuntimeProfileEvidenceRequirement{{
			ID: string(cwiID), Scope: "dodItem", TargetRole: "deliverable",
			LineageAssertions: []runtimecontract.RuntimeLineageAssertionRule{rule},
		}},
	}}
	facts.DefinitionSeed.CoverageItems = []runtimecontract.RuntimeCoverageItem{{
		ID: cwiID, SliceID: facts.Focus.SliceID, SourceScope: "dodItem", SourceID: string(cwiID), TargetText: "deliver",
	}}
	facts.DefinitionFocuses = []runtimecontract.RuntimeDefinitionFocus{{
		ID: facts.Focus.ID, SliceID: facts.Focus.SliceID, AssessmentScope: "dodItem", AssessmentID: string(cwiID),
		CoverageWorkItemIDs: []common.CoverageWorkItemID{cwiID}, RequiredEvidenceKinds: []string{runtimecontract.EvidenceKindStateChange},
		LineageAssertions: []runtimecontract.RuntimeLineageAssertionRule{rule},
	}}
	facts.Evidence.Accepted = []runtimecontract.EvidenceFact{{
		ID: "ev-1", Kind: runtimecontract.EvidenceKindStateChange, FocusID: facts.Focus.ID,
		SubjectRef: "op-1", SourceRef: "receipt/1", DispatchID: "d-1", OperationID: "op-1",
		BindingRefs: []string{facts.Focus.CoverageEvidenceBindings[0].ID}, CoverageWorkItemIDs: []common.CoverageWorkItemID{cwiID},
		Revision: "runtime-evidence-00000000000000000001",
	}}
	facts.EvidenceRevision = "runtime-evidence-00000000000000000001"
	facts = facts.Normalized()

	agg := RuntimeAggregate{Facts: facts}
	_, decision, err := reduceRuntimeAggregateWithDirective(agg, facts, nil)
	if err != nil {
		t.Fatalf("reduceRuntimeAggregateWithDirective: %v", err)
	}
	if decision.State != runtimecontract.ConvergenceStateFailed || decision.Terminal == nil || decision.Terminal.Code != "terminal_snapshot_source_incomplete" {
		t.Fatalf("expected failed(terminal_snapshot_source_incomplete) when snapshot sources absent, got state=%s terminal=%+v", decision.State, decision.Terminal)
	}
}

func newRealCompleteAggregateControllerForTest(t *testing.T, runID string) (*RuntimeController, RuntimeAggregate) {
	t.Helper()
	ctx := context.Background()
	repo := &controllerRepository{}
	controller, err := NewRuntimeController(repo)
	if err != nil {
		t.Fatal(err)
	}
	facts := controllerFacts()
	facts.RunID = common.RunID(runID)
	facts.Focus.RequireAssessment = true
	aggregate := runtimeTestInitializeAndSealSemanticContract(t, ctx, controller, facts, controllerDefinition(), nil)
	facts = aggregate.Facts
	if _, err := controller.BeginCandidateAttemptForTest(ctx, facts.WorkspaceID, facts.RunID, 0, "stable-prefix"); err != nil {
		t.Fatal(err)
	}
	candidate := runtimeTestBindCandidateToFacts(t, facts, runtimecontract.RuntimeCandidate{StateChange: &runtimecontract.StateChangeCandidate{Operations: []runtimecontract.StateChangingOperation{{Operation: runtimecontract.RuntimeOperation{
		ID: "write-1", Kind: "file/write", CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-v2"}, TargetRefs: []string{"target.txt"}, Parameters: runtimeFileWriteParameters("state"),
	}}}}})
	if err := RecordFixtureCandidateFeasibilities(ctx, controller, facts.WorkspaceID, facts.RunID, 0, candidate); err != nil {
		t.Fatal(err)
	}
	sealed, err := controller.AcceptCandidateAttempt(ctx, facts.WorkspaceID, facts.RunID, 0, candidate)
	if err != nil {
		t.Fatal(err)
	}
	operationID := runtimeTestActiveOperationID(t, sealed, 0)
	commitEvidence := ExecutionEvidence{
		EventID: "event-1", WorkspaceID: facts.WorkspaceID, RunID: facts.RunID, DispatchID: sealed.ActiveDispatch.ID,
		AuthoritySnapshotID: sealed.ActiveDispatch.Transaction.AuthoritySnapshotID, OperationID: operationID,
		Kind: runtimecontract.EvidenceKindStateChange, Status: ExecutionEvidenceStatusAccepted,
	}
	ownerRevs := (runtimecontract.RuntimeOwnerRevisionSet{
		DefinitionRevision: facts.DefinitionRevision,
		Entries: []runtimecontract.RuntimeOwnerRevisionRef{{
			OwnerKind:       "capability",
			OwnerInstanceID: runtimecontract.RuntimeModuleFile + "/" + string(facts.WorkspaceID),
			ResourceKind:    string(runtimecontract.RuntimeResourceWorkspaceTarget),
			ResourceID:      "target.txt",
			Revision:        "fixture-bytes-rev-1",
			DependencyHash:  "fixture-file-write-selector",
		}},
	}).WithHash()
	commitEvidence.Evidence.OwnerRevisionSet = &ownerRevs
	attachRuntimeTestOwnerReceipt(t, repo.aggregate, &commitEvidence)
	evidence, err := controller.commitEvidence(ctx, commitEvidence)
	if err != nil || evidence.Aggregate.Decision.State != runtimecontract.ConvergenceStateNeedAssessment {
		t.Fatalf("assessment authority = %+v err=%v", evidence.Aggregate.Decision, err)
	}
	if _, err := controller.BeginCandidateAttemptForTest(ctx, facts.WorkspaceID, facts.RunID, 0, "assessment-prefix"); err != nil {
		t.Fatal(err)
	}
	if _, err := controller.AcceptCandidateAttempt(ctx, facts.WorkspaceID, facts.RunID, 0, runtimecontract.RuntimeCandidate{Assessment: &runtimecontract.AssessmentCandidate{
		FocusID: evidence.Aggregate.Facts.Focus.ID, CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-v2"}, Disposition: runtimecontract.AssessmentDispositionSatisfied,
		Summary: "current focus is satisfied", EvidenceRefs: []string{"event-1"},
	}}); err != nil {
		t.Fatal(err)
	}
	completed, err := controller.commitAssessment(ctx, facts.WorkspaceID, facts.RunID)
	if err != nil || completed.Decision.State != runtimecontract.ConvergenceStateComplete {
		t.Fatalf("commitAssessment = (%s, err=%v)", completed.Decision.State, err)
	}
	return controller, completed
}

func TestRequestTerminationSupersedesUnsealedCompleteOnlyWithoutSealOrAcks(t *testing.T) {
	ctx := context.Background()
	controller, agg := newRealCompleteAggregateControllerForTest(t, "run-unsealed")

	terminated, err := controller.requestTermination(ctx, agg.Facts.WorkspaceID, agg.Facts.RunID, runtimecontract.RuntimeTerminationCancelled, "blocks/run", "operator cancel unsealed")
	if err != nil {
		t.Fatalf("requestTermination(unsealed complete): %v", err)
	}
	if terminated.Termination == nil || !terminated.Termination.SupersedesUnsealedConvergence || terminated.Decision.State != runtimecontract.ConvergenceStateComplete {
		t.Fatalf("expected SupersedesUnsealedConvergence=true preserving Decision, got term=%+v state=%s", terminated.Termination, terminated.Decision.State)
	}
	// Idempotent replay with identical intent succeeds.
	replayed, err := controller.requestTermination(ctx, agg.Facts.WorkspaceID, agg.Facts.RunID, runtimecontract.RuntimeTerminationCancelled, "blocks/run", "operator cancel unsealed")
	if err != nil || replayed.StateRevision != terminated.StateRevision {
		t.Fatalf("idempotent replay = (rev=%d, err=%v), want rev=%d nil", replayed.StateRevision, err, terminated.StateRevision)
	}

	// Sealed complete cannot accept administrative termination.
	sealedController, sealedAgg := newRealCompleteAggregateControllerForTest(t, "run-sealed")
	if _, err := sealedController.driveDelivery.sealTerminalMaterial(ctx, sealedAgg.Facts.WorkspaceID, sealedAgg.Facts.RunID); err != nil {
		t.Fatalf("sealTerminalMaterial(sealed): %v", err)
	}
	if _, err := sealedController.requestTermination(ctx, sealedAgg.Facts.WorkspaceID, sealedAgg.Facts.RunID, runtimecontract.RuntimeTerminationCancelled, "blocks/run", "cancel"); !errors.Is(err, common.ErrConflict) {
		t.Fatalf("expected ErrConflict for sealed complete run, got %v", err)
	}
}

func TestRequestTerminationClearsPriorCompletedRecoveryLedgerAndCanonicalLease(t *testing.T) {
	ctx := context.Background()
	completedDeliveryID := func(agg RuntimeAggregate) string {
		outcome, terminal, err := DeriveTerminalOutcome(agg.Decision, nil)
		if err != nil || !terminal {
			t.Fatalf("DeriveTerminalOutcome(completed) = (%+v, %t, %v)", outcome, terminal, err)
		}
		return runtimecontract.StableTerminalDeliveryID(agg.Facts.WorkspaceID, agg.Facts.RunID, agg.Decision.AuthoritySnapshot.ID, outcome)
	}
	staleCompletedRecovery := func(deliveryID string) runtimecontract.RuntimeRecoveryLedger {
		return runtimecontract.RuntimeRecoveryLedger{
			TerminalDeliveryAttempts: 5,
			TerminalDeliveryRequest: runtimecontract.RuntimeTerminalDeliveryRecoveryRequest{
				RequestID:             runtimecontract.StableRuntimeTerminalDeliveryRecoveryRequestID(deliveryID, 4),
				TerminalDeliveryID:    deliveryID,
				FailedLeaseGeneration: 4,
			},
			TerminalDeliveryIntervention: runtimecontract.RuntimeTerminalDeliveryRecoveryRequest{
				RequestID:             runtimecontract.StableRuntimeTerminalDeliveryRecoveryRequestID(deliveryID, 5),
				TerminalDeliveryID:    deliveryID,
				FailedLeaseGeneration: 5,
			},
		}
	}

	for _, withCanonicalLease := range []bool{false, true} {
		name := "intervention_only"
		if withCanonicalLease {
			name = "with_running_canonical_terminal_delivery_lease"
		}
		t.Run("fresh_supersede_"+name, func(t *testing.T) {
			controller, agg := newRealCompleteAggregateControllerForTest(t, "run-fresh-"+name)
			repo := controller.repository.(*controllerRepository)
			priorID := completedDeliveryID(agg)
			repo.aggregate.Facts.Recovery = runtimecontract.RuntimeRecoveryLedger{
				TerminalDeliveryAttempts: 4,
				TerminalDeliveryRequest: runtimecontract.RuntimeTerminalDeliveryRecoveryRequest{
					RequestID:             runtimecontract.StableRuntimeTerminalDeliveryRecoveryRequestID(priorID, 3),
					TerminalDeliveryID:    priorID,
					FailedLeaseGeneration: 3,
				},
			}
			if !withCanonicalLease {
				repo.aggregate.Facts.Recovery = staleCompletedRecovery(priorID)
			} else {
				repo.aggregate.DriveLease = &runtimecontract.RuntimeDriveLease{
					WorkspaceID:        agg.Facts.WorkspaceID,
					RunID:              agg.Facts.RunID,
					AggregateRevision:  agg.StateRevision,
					RecoveryGeneration: 4,
					Reason:             runtimecontract.RuntimeDriveLeaseReasonDeliveryRetry,
					FailureSignature:   "terminal-delivery",
					RecoveryRequestID:  repo.aggregate.Facts.Recovery.TerminalDeliveryRequest.RequestID,
					DueAt:              "2026-12-18T12:00:00Z",
					State:              runtimecontract.RuntimeDriveLeaseRunning,
				}
			}
			terminated, err := controller.requestTermination(ctx, agg.Facts.WorkspaceID, agg.Facts.RunID, runtimecontract.RuntimeTerminationSuperseded, "blocks/run", "workspace execution restart/restart-fresh")
			if err != nil {
				t.Fatalf("requestTermination(fresh supersede %s): %v", name, err)
			}
			recovery := terminated.Facts.Recovery.Normalized()
			if !terminated.Termination.SupersedesUnsealedConvergence ||
				terminated.DriveLease != nil ||
				recovery.TerminalDeliveryAttempts != 0 ||
				recovery.TerminalDeliveryRequest != (runtimecontract.RuntimeTerminalDeliveryRecoveryRequest{}) ||
				recovery.TerminalDeliveryIntervention != (runtimecontract.RuntimeTerminalDeliveryRecoveryRequest{}) ||
				runtimecontract.RuntimeDriveLeasePresent(recovery.RetiredTerminalDeliveryLease) {
				t.Fatalf("expected clean recovery ledger and cleared canonical lease, got lease=%+v recovery=%+v", terminated.DriveLease, recovery)
			}
			if _, err := controller.driveDelivery.sealTerminalMaterial(ctx, agg.Facts.WorkspaceID, agg.Facts.RunID); err != nil {
				t.Fatalf("sealTerminalMaterial after fresh supersede: %v", err)
			}
		})
	}

	t.Run("persisted_supersedes_unsealed_with_stale_completed_ledger_heals_on_replay", func(t *testing.T) {
		controller, agg := newRealCompleteAggregateControllerForTest(t, "run-persisted-115")
		repo := controller.repository.(*controllerRepository)
		priorID := completedDeliveryID(agg)
		repo.aggregate.StateRevision++
		repo.aggregate.Termination = &runtimecontract.RuntimeTerminationRecord{
			Kind:                          runtimecontract.RuntimeTerminationSuperseded,
			RequestedBy:                   "blocks/run",
			Reason:                        "workspace execution restart/restart-old",
			Revision:                      repo.aggregate.StateRevision,
			RequestedAt:                   "2026-12-18T13:37:36Z",
			SupersedesUnsealedConvergence: true,
		}
		repo.aggregate.Facts.Recovery = staleCompletedRecovery(priorID)

		// Sealing before clearing stale completed recovery must fail closed.
		if _, err := controller.driveDelivery.sealTerminalMaterial(ctx, agg.Facts.WorkspaceID, agg.Facts.RunID); err == nil {
			t.Fatal("expected sealTerminalMaterial to fail while stale completed recovery remains")
		}

		// Idempotent replay with matching Termination clears stale completed ledger in 1 CAS.
		healed, err := controller.requestTermination(ctx, agg.Facts.WorkspaceID, agg.Facts.RunID, runtimecontract.RuntimeTerminationSuperseded, "blocks/run", "workspace execution restart/restart-old")
		if err != nil {
			t.Fatalf("requestTermination(heal replay): %v", err)
		}
		if healed.StateRevision != repo.aggregate.StateRevision ||
			healed.Facts.Recovery.TerminalDeliveryAttempts != 0 ||
			healed.Facts.Recovery.TerminalDeliveryRequest != (runtimecontract.RuntimeTerminalDeliveryRecoveryRequest{}) ||
			healed.Facts.Recovery.TerminalDeliveryIntervention != (runtimecontract.RuntimeTerminalDeliveryRecoveryRequest{}) {
			t.Fatalf("expected healed recovery ledger after replay, got rev=%d recovery=%+v", healed.StateRevision, healed.Facts.Recovery)
		}

		// Subsequent replay without stale recovery stays zero-write.
		savesBefore := repo.saves
		second, err := controller.requestTermination(ctx, agg.Facts.WorkspaceID, agg.Facts.RunID, runtimecontract.RuntimeTerminationSuperseded, "blocks/run", "workspace execution restart/restart-old")
		if err != nil || second.StateRevision != healed.StateRevision || repo.saves != savesBefore {
			t.Fatalf("second replay = (rev=%d, saves=%d->%d, err=%v), want zero-write", second.StateRevision, savesBefore, repo.saves, err)
		}
		if _, err := controller.driveDelivery.sealTerminalMaterial(ctx, agg.Facts.WorkspaceID, agg.Facts.RunID); err != nil {
			t.Fatalf("sealTerminalMaterial after heal replay: %v", err)
		}
	})
}
