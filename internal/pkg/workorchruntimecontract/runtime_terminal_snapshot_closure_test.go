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
