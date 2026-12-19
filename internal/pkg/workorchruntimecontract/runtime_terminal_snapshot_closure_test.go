package workorchruntimecontract

import (
	"fmt"
	"strings"
	"testing"
)

func TestRuntimeCapabilityStateSnapshotPendingTargetRefsContract(t *testing.T) {
	base := RuntimeCapabilityStateSnapshot{
		RequirementID:       "cap-git",
		AcquisitionKey:      "acquisition/git",
		AcquisitionBinding:  "acquisition/git",
		OwnerModuleID:       RuntimeModuleGit,
		CapabilityStateKind: "repository_state",
		SubjectRef:          "workspace_deliverable",
		ObservedRevision:    "git-state-v2/repository/rev-1",
		ContentHash:         "hash-1",
		Disposition:         RuntimeCapabilityStateSequenceRequired,
		RequiredOperationSequence: []RuntimeRequiredOperationVariant{
			{RequirementID: "stage-changes", Kind: StepKindGitWrite, VariantID: "add"},
			{RequirementID: "create-commit", Kind: StepKindGitWrite, VariantID: "commit", DependsOnRequirementIDs: []string{"stage-changes"}},
		},
		QueryReceiptRef: "receipt/git",
	}
	base.SnapshotID = StableRuntimeCapabilityStateSnapshotID(base)

	emptyNormalized := NormalizeRuntimeCapabilityStateSnapshots([]RuntimeCapabilityStateSnapshot{base})
	if len(emptyNormalized) != 1 || emptyNormalized[0].PendingTargetRefs != nil {
		t.Fatalf("empty PendingTargetRefs should normalize to nil: %+v", emptyNormalized)
	}
	if StableRuntimeCapabilityStateSnapshotID(emptyNormalized[0]) != base.SnapshotID {
		t.Fatalf("empty PendingTargetRefs altered legacy SnapshotID")
	}

	withPending := base
	withPending.PendingTargetRefs = []string{"  workorch_validation/b.go ", "cmd/main.go", "cmd/main.go"}
	norm := NormalizeRuntimeCapabilityStateSnapshots([]RuntimeCapabilityStateSnapshot{withPending})[0]
	if len(norm.PendingTargetRefs) != 2 || norm.PendingTargetRefs[0] != "cmd/main.go" || norm.PendingTargetRefs[1] != "workorch_validation/b.go" {
		t.Fatalf("normalized PendingTargetRefs = %+v, want sorted unique", norm.PendingTargetRefs)
	}
	withPendingID := StableRuntimeCapabilityStateSnapshotID(norm)
	if withPendingID == base.SnapshotID {
		t.Fatalf("PendingTargetRefs must advance SnapshotID")
	}
	if StableRuntimeCapabilityStateHash([]RuntimeCapabilityStateSnapshot{base}) == StableRuntimeCapabilityStateHash([]RuntimeCapabilityStateSnapshot{norm}) {
		t.Fatalf("PendingTargetRefs must advance CapabilityStateHash")
	}

	tooMany := make([]string, 1025)
	for i := range tooMany {
		tooMany[i] = fmt.Sprintf("file-%04d.go", i)
	}
	for name, bad := range map[string][]string{
		"empty entry": {"a.go", "   "},
		"untrimmed":   {" a.go"},
		"control":     {"a\x00.go"},
		"too long":    {strings.Repeat("x", 2049)},
		"over 1024":   tooMany,
	} {
		t.Run(name, func(t *testing.T) {
			if err := validateCapabilityStatePendingTargetRefs(bad); err == nil {
				t.Fatalf("expected invalid pendingTargetRefs %s to fail", name)
			}
		})
	}
}

func TestRuntimeTerminationSupersedesUnsealedConvergenceContract(t *testing.T) {
	completed := RuntimeDecision{
		State:    ConvergenceStateComplete,
		Terminal: &RuntimeTerminalDecision{Code: "coverage_satisfied", Summary: "done"},
		AuthoritySnapshot: AuthoritySnapshot{
			ID: "authority-1", WorkspaceID: "ws-1", RunID: "run-1",
		},
	}
	failed := RuntimeDecision{
		State:             ConvergenceStateFailed,
		Terminal:          &RuntimeTerminalDecision{Code: "failed", Summary: "failed"},
		AuthoritySnapshot: completed.AuthoritySnapshot,
	}
	nonTerminal := RuntimeDecision{
		State:             ConvergenceStateNeedStateChange,
		AuthoritySnapshot: completed.AuthoritySnapshot,
	}

	// Default SupersedesUnsealedConvergence=false preserves strict mutual exclusion.
	plainTerm := &RuntimeTerminationRecord{
		Kind: RuntimeTerminationSuperseded, RequestedBy: "blocks/run", Reason: "restart", Revision: 5,
	}
	if _, _, err := DeriveRuntimeTerminalOutcome(completed, plainTerm); err == nil {
		t.Fatalf("expected non-superseding termination + complete decision to fail")
	}
	if err := ValidateRuntimeStateTerminalDeliveryLedger(completed, plainTerm, nil, RuntimeRecoveryLedger{}); err == nil {
		t.Fatalf("expected delivery ledger to reject non-superseding termination + complete decision")
	}

	supersede := &RuntimeTerminationRecord{
		Kind: RuntimeTerminationSuperseded, RequestedBy: "blocks/run", Reason: "restart unsealed", Revision: 5,
		SupersedesUnsealedConvergence: true,
	}
	outcome, terminal, err := DeriveRuntimeTerminalOutcome(completed, supersede)
	if err != nil || !terminal || outcome.Kind != TerminalOutcomeKindSuperseded {
		t.Fatalf("DeriveRuntimeTerminalOutcome(complete + SupersedesUnsealedConvergence) = (%+v, %t, %v)", outcome, terminal, err)
	}
	if err := ValidateRuntimeStateTerminalDeliveryLedger(completed, supersede, nil, RuntimeRecoveryLedger{
		RetiredTerminalDeliveryLease: RuntimeDriveLease{
			WorkspaceID: "ws-1", RunID: "run-1", AggregateRevision: 4, RecoveryGeneration: 2,
			Reason: RuntimeDriveLeaseReasonPersistedPending, FailureSignature: "sig", DueAt: "2026-12-18T00:00:00Z", State: RuntimeDriveLeaseRunning,
		},
	}); err != nil {
		t.Fatalf("expected delivery ledger to allow SupersedesUnsealedConvergence on complete with retired lease: %v", err)
	}

	for name, bad := range map[string]RuntimeDecision{
		"failed":       failed,
		"non-terminal": nonTerminal,
	} {
		t.Run(name, func(t *testing.T) {
			if _, _, err := DeriveRuntimeTerminalOutcome(bad, supersede); err == nil {
				t.Fatalf("expected SupersedesUnsealedConvergence with %s decision to fail", name)
			}
		})
	}
}

func TestValidateRuntimeStateTerminalDeliveryLedgerAndSealBoundaries(t *testing.T) {
	source := terminalSourceObligationFixture(t)
	source.Decision.AuthoritySnapshot.WorkspaceID = source.Facts.WorkspaceID
	source.Decision.AuthoritySnapshot.RunID = source.Facts.RunID
	source.Decision.AuthoritySnapshot.DefinitionRevision = source.Facts.DefinitionRevision
	source.Decision.AuthoritySnapshot.EvidenceRevision = source.Facts.EvidenceRevision

	completedOutcome, terminal, err := DeriveRuntimeTerminalOutcome(source.Decision, nil)
	if err != nil || !terminal {
		t.Fatalf("DeriveRuntimeTerminalOutcome(completed) = (%+v, %t, %v)", completedOutcome, terminal, err)
	}
	completedDeliveryID := StableTerminalDeliveryID(source.Facts.WorkspaceID, source.Facts.RunID, source.Decision.AuthoritySnapshot.ID, completedOutcome)
	completedReq := RuntimeTerminalDeliveryRecoveryRequest{
		RequestID:             StableRuntimeTerminalDeliveryRecoveryRequestID(completedDeliveryID, 4),
		TerminalDeliveryID:    completedDeliveryID,
		FailedLeaseGeneration: 4,
	}
	completedInt := RuntimeTerminalDeliveryRecoveryRequest{
		RequestID:             StableRuntimeTerminalDeliveryRecoveryRequestID(completedDeliveryID, 5),
		TerminalDeliveryID:    completedDeliveryID,
		FailedLeaseGeneration: 5,
	}
	supersede := &RuntimeTerminationRecord{
		Kind:                          RuntimeTerminationSuperseded,
		RequestedBy:                   "blocks/run",
		Reason:                        "restart unsealed",
		Revision:                      source.StateRevision + 1,
		SupersedesUnsealedConvergence: true,
	}

	// Unsealed 0-ACK SupersedesUnsealedConvergence temporarily tolerates the exact
	// superseded completed delivery ID so persisted pre-cleanup states can still
	// load and heal, while forged IDs and post-ACK states are strictly rejected.
	tolerable := RuntimeRecoveryLedger{
		TerminalDeliveryAttempts:     5,
		TerminalDeliveryRequest:      completedReq,
		TerminalDeliveryIntervention: completedInt,
	}
	if err := ValidateRuntimeStateTerminalDeliveryLedger(source.Decision, supersede, nil, tolerable); err != nil {
		t.Fatalf("expected unsealed 0-ACK SupersedesUnsealedConvergence with prior completed ledger to pass: %v", err)
	}

	forgedID := "terminal-delivery:forged/completed/other"
	forged := RuntimeRecoveryLedger{
		TerminalDeliveryAttempts: 5,
		TerminalDeliveryRequest: RuntimeTerminalDeliveryRecoveryRequest{
			RequestID:             StableRuntimeTerminalDeliveryRecoveryRequestID(forgedID, 4),
			TerminalDeliveryID:    forgedID,
			FailedLeaseGeneration: 4,
		},
	}
	if err := ValidateRuntimeStateTerminalDeliveryLedger(source.Decision, supersede, nil, forged); err == nil || !strings.Contains(err.Error(), "recovery request does not match") {
		t.Fatalf("expected forged delivery request to fail, got %v", err)
	}
	forgedInt := RuntimeRecoveryLedger{
		TerminalDeliveryAttempts: 5,
		TerminalDeliveryIntervention: RuntimeTerminalDeliveryRecoveryRequest{
			RequestID:             StableRuntimeTerminalDeliveryRecoveryRequestID(forgedID, 5),
			TerminalDeliveryID:    forgedID,
			FailedLeaseGeneration: 5,
		},
	}
	if err := ValidateRuntimeStateTerminalDeliveryLedger(source.Decision, supersede, nil, forgedInt); err == nil || !strings.Contains(err.Error(), "intervention does not match") {
		t.Fatalf("expected forged intervention to fail, got %v", err)
	}

	supersededOutcome, _, err := DeriveRuntimeTerminalOutcome(source.Decision, supersede)
	if err != nil {
		t.Fatal(err)
	}
	supersededDeliveryID := StableTerminalDeliveryID(source.Facts.WorkspaceID, source.Facts.RunID, source.Decision.AuthoritySnapshot.ID, supersededOutcome)
	acked := []RuntimeDeliveryAcknowledgement{{
		Owner:               RuntimeDeliveryOwnerResult,
		WorkspaceID:         source.Facts.WorkspaceID,
		RunID:               source.Facts.RunID,
		TerminalDeliveryID:  supersededDeliveryID,
		AuthoritySnapshotID: source.Decision.AuthoritySnapshot.ID,
		CausationID:         "terminal-delivery/" + supersededDeliveryID,
		ResultID:            RuntimeTerminalResultID(source.Facts.WorkspaceID, source.Facts.RunID),
		AcknowledgedState:   RuntimeDeliveryAcknowledgedResultRecorded,
		Outcome:             supersededOutcome,
	}}
	if err := ValidateRuntimeStateTerminalDeliveryLedger(source.Decision, supersede, acked, tolerable); err == nil {
		t.Fatalf("expected ACKed SupersedesUnsealedConvergence with prior completed ledger to fail")
	}

	// Incremental write transition gate (CompileRuntimeOwnerStateTransition) must
	// enforce ValidateRuntimeStateTerminalDeliveryLedger and reject forged
	// delivery ledgers even when TerminalMaterialSeal stays nil.
	base := source.Clone()
	base.Facts.Recovery = tolerable
	forgedNext := base.Clone()
	forgedNext.StateRevision++
	forgedNext.Termination = &RuntimeTerminationRecord{
		Kind:                          RuntimeTerminationSuperseded,
		RequestedBy:                   "blocks/run",
		Reason:                        "restart unsealed",
		Revision:                      forgedNext.StateRevision,
		SupersedesUnsealedConvergence: true,
	}
	forgedNext.Facts.Recovery = forged
	incErr := CompileRuntimeOwnerStateTransition(base, RuntimeOwnerStateSourceImage{
		Converted:      &forgedNext,
		AggregateJoins: func(*RuntimeOwnerInvariantSourceGate) error { return nil },
	})
	if incErr == nil || !strings.Contains(incErr.Error(), "recovery request does not match") {
		t.Fatalf("expected incremental write transition rejection for forged recovery ledger, got %v", incErr)
	}

	// Changing DeliveryAcknowledgements without changing TerminalMaterialSeal must
	// also be rejected by ValidateRuntimeStateTerminalDeliveryLedger on incremental write.
	ackedNext := base.Clone()
	ackedNext.StateRevision++
	ackedNext.Termination = supersede
	ackedNext.DeliveryAcknowledgements = acked
	ackWriteErr := CompileRuntimeOwnerStateTransition(base, RuntimeOwnerStateSourceImage{
		Converted:      &ackedNext,
		AggregateJoins: func(*RuntimeOwnerInvariantSourceGate) error { return nil },
	})
	if ackWriteErr == nil || !strings.Contains(ackWriteErr.Error(), "recovery request does not match") {
		t.Fatalf("expected incremental write transition rejection for ACKed stale recovery, got %v", ackWriteErr)
	}

	// Sealed TerminalMaterialSeal must reject non-empty prior completed recovery
	// fields in either Facts.Recovery or seal.RecoveryLedger.
	cleanForSeal := source.Clone()
	cleanForSeal.StateRevision++
	cleanForSeal.Termination = supersede
	material, err := DeriveRuntimeTerminalResultMaterialFromState(cleanForSeal)
	if err != nil {
		t.Fatal(err)
	}
	seal := RuntimeTerminalMaterialSeal{
		Identity: RuntimeTerminalDeliveryIdentity{
			TerminalDeliveryID:  supersededDeliveryID,
			WorkspaceID:         cleanForSeal.Facts.WorkspaceID,
			RunID:               cleanForSeal.Facts.RunID,
			AuthoritySnapshotID: cleanForSeal.Decision.AuthoritySnapshot.ID,
			DefinitionRevision:  cleanForSeal.Facts.DefinitionRevision,
			EvidenceRevision:    cleanForSeal.Facts.EvidenceRevision,
			DispatchID:          cleanForSeal.Decision.AuthoritySnapshot.ID,
			Outcome:             supersededOutcome,
		},
		GenerationStateRevision: cleanForSeal.StateRevision,
		RecoveryPolicy:          cleanForSeal.Facts.RecoveryPolicy,
		RecoveryLedger:          cleanForSeal.Facts.Recovery,
		Material:                material.CloneRaw(),
	}
	seal.MaterialHash, err = seal.Material.CanonicalHash()
	if err != nil {
		t.Fatal(err)
	}
	if err := ValidateRuntimeTerminalMaterialSeal(&seal, cleanForSeal); err != nil {
		t.Fatalf("clean supersede seal should validate: %v", err)
	}
	staleRecord := cleanForSeal.Clone()
	staleRecord.Facts.Recovery = tolerable
	if err := ValidateRuntimeTerminalMaterialSeal(&seal, staleRecord); err == nil || !strings.Contains(err.Error(), "seal recovery ledger") {
		t.Fatalf("expected seal with stale Facts.Recovery to fail, got %v", err)
	}
	staleSealRecord := cleanForSeal.Clone()
	staleSealRecord.Facts.Recovery = tolerable
	staleSealMat, err := DeriveRuntimeTerminalResultMaterialFromState(staleSealRecord)
	if err != nil {
		t.Fatal(err)
	}
	staleSeal := seal.CloneRaw()
	staleSeal.RecoveryLedger = tolerable
	staleSeal.Material = staleSealMat
	staleSeal.Material.RuntimeCloseout.RecoveryLedger = tolerable
	staleSeal.MaterialHash, err = staleSeal.Material.CanonicalHash()
	if err != nil {
		t.Fatal(err)
	}
	if err := ValidateRuntimeTerminalMaterialSeal(&staleSeal, staleSealRecord); err == nil || !strings.Contains(err.Error(), "seal recovery ledger") {
		t.Fatalf("expected seal carrying stale RecoveryLedger to fail, got %v", err)
	}
}
