package runtime

import (
	"context"
	"fmt"
	"testing"

	"github.com/muidea/workorch/internal/pkg/common"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

type evidenceCommitCountingRepository struct {
	aggregate RuntimeAggregate
	loads     int
	saves     int
}

func (r *evidenceCommitCountingRepository) Load(_ context.Context, workspaceID common.WorkspaceID, runID common.RunID) (RuntimeAggregate, error) {
	r.loads++
	if r.aggregate.Facts.WorkspaceID != workspaceID || r.aggregate.Facts.RunID != runID {
		return RuntimeAggregate{}, common.ErrNotFound
	}
	return r.aggregate.CloneRaw(), nil
}

func (r *evidenceCommitCountingRepository) Save(_ context.Context, aggregate RuntimeAggregate, expectedRevision uint64) error {
	r.saves++
	if r.aggregate.StateRevision != expectedRevision {
		return fmt.Errorf("%w: runtime aggregate revision changed", common.ErrConflict)
	}
	r.aggregate = aggregate.CloneRaw()
	return nil
}

func (r *evidenceCommitCountingRepository) resetCounts() {
	r.loads = 0
	r.saves = 0
}

func TestCommitEvidenceKeepsIndependentPreimageLoadsAndOneTransitionCAS(t *testing.T) {
	seed := &durableRuntimeStateRepository{aggregate: stateChangeAggregate(t)}
	sealed := sealCandidateForTest(t, seed, stateChangeCandidate())
	operationID := runtimeTestActiveOperationID(t, sealed, 0)
	repository := &evidenceCommitCountingRepository{aggregate: seed.aggregate}
	coordinator, err := NewDispatchCoordinator(repository)
	if err != nil {
		t.Fatal(err)
	}
	evidence := ExecutionEvidence{
		EventID: "event-transaction-count", WorkspaceID: "ws-1", RunID: "run-1",
		DispatchID: sealed.ActiveDispatch.ID, AuthoritySnapshotID: sealed.ActiveDispatch.Transaction.AuthoritySnapshotID,
		OperationID: operationID, Kind: runtimecontract.EvidenceKindStateChange, Status: ExecutionEvidenceStatusAccepted,
	}
	attachRuntimeTestOwnerReceipt(t, &repository.aggregate, &evidence)

	committed, err := coordinator.commitEvidence(context.Background(), evidence)
	if err != nil || committed.Disposition != CommitDispositionCommitted {
		t.Fatalf("commit evidence = %+v err=%v", committed, err)
	}
	if repository.loads != 2 || repository.saves != 1 {
		t.Fatalf("committed owner calls: loads=%d saves=%d, want 2/1", repository.loads, repository.saves)
	}

	repository.resetCounts()
	duplicate, err := coordinator.commitEvidence(context.Background(), evidence)
	if err != nil || duplicate.Disposition != CommitDispositionDuplicate {
		t.Fatalf("duplicate evidence = %+v err=%v", duplicate, err)
	}
	if repository.loads != 1 || repository.saves != 0 {
		t.Fatalf("duplicate owner calls: loads=%d saves=%d, want 1/0", repository.loads, repository.saves)
	}

	repository.resetCounts()
	stale, err := coordinator.commitEvidence(context.Background(), ExecutionEvidence{
		EventID: "event-transaction-stale", WorkspaceID: "ws-1", RunID: "run-1",
		DispatchID: sealed.ActiveDispatch.ID, AuthoritySnapshotID: "authority-stale",
		OperationID: operationID, Kind: runtimecontract.EvidenceKindStateChange, Status: ExecutionEvidenceStatusAccepted,
	})
	if err != nil || stale.Disposition != CommitDispositionStale {
		t.Fatalf("stale evidence = %+v err=%v", stale, err)
	}
	if repository.loads != 2 || repository.saves != 1 {
		t.Fatalf("stale owner calls: loads=%d saves=%d, want 2/1", repository.loads, repository.saves)
	}
}

func TestExistingOwnerSnapshotDoesNotSatisfyStateChangeOrMutateResources(t *testing.T) {
	snapID := "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	rootID := "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	digest := "cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc"
	addr := &runtimecontract.RuntimeEvidenceContentAddress{
		Algorithm: runtimecontract.RuntimeEvidenceDigestSHA256, Digest: digest, Ref: "snapshot/v1/" + digest,
	}
	revSet := (&runtimecontract.RuntimeOwnerRevisionSet{
		DefinitionRevision: "def-1",
		Entries: []runtimecontract.RuntimeOwnerRevisionRef{{
			OwnerKind: "capability", OwnerInstanceID: "owner/ws", ResourceKind: "object",
			ResourceID: snapID, SnapshotID: snapID,
			Revision:       "dddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddd",
			DependencyHash: "eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee",
		}},
	}).WithHash()
	receipt := runtimecontract.RuntimeOperationReceipt{
		ExecutionKey:        "exec/ws/run/d/op",
		Fence:               1,
		OperationID:         "op-1",
		Outcome:             runtimecontract.RuntimeOperationOutcomeAccepted,
		ObservedEffectScope: runtimecontract.RuntimeEffectWorkspaceDurable,
		Changed:             false,
		BeforeHash:          snapID,
		AfterHash:           snapID,
		Evidence: runtimecontract.RuntimeOperationEvidence{
			Summary:          "verified existing snapshot",
			ContentHash:      digest,
			ContentAddress:   addr,
			EvidenceRefs:     []string{addr.Ref},
			OwnerRevisionSet: &revSet,
			OwnerSnapshot: &runtimecontract.RuntimeOwnerSnapshotIdentity{
				ProtocolRef: runtimecontract.RuntimeTerminalOwnerSnapshotProtocol,
				SnapshotID:  snapID, RootSnapshotID: rootID,
			},
		},
	}.Normalized()
	if !runtimecontract.RuntimeReceiptIsVerifiedExistingOwnerSnapshot(receipt) {
		t.Fatal("fixture must satisfy RuntimeReceiptIsVerifiedExistingOwnerSnapshot")
	}
	if runtimeReceiptMutatedResources(receipt) {
		t.Fatal("existing unchanged owner snapshot must report zero resource mutation")
	}
	agg := RuntimeAggregate{
		Facts: runtimecontract.RuntimeFacts{
			StateChange: runtimecontract.RuntimeStateChangeLedger{Required: true, Satisfied: false},
			Focus:       runtimecontract.CoverageFocus{CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-1"}},
		},
	}
	fact := runtimecontract.EvidenceFact{
		ID: "ev-existing-snap", Kind: runtimecontract.EvidenceKindStateChange,
		CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-1"},
	}
	applyAcceptedEvidenceStateChange(&agg, fact, &receipt)
	if agg.Facts.StateChange.Satisfied {
		t.Fatal("existing unchanged owner snapshot must NOT satisfy StateChange.Required")
	}
	// Contrast: a real changed durable receipt satisfies StateChange.Required.
	changedReceipt := receipt
	changedReceipt.Changed = true
	changedReceipt.BeforeHash = "1111111111111111111111111111111111111111"
	changedReceipt.Evidence.OwnerSnapshot = nil
	if !runtimeReceiptMutatedResources(changedReceipt) {
		t.Fatal("changed durable receipt must report resource mutation")
	}
	applyAcceptedEvidenceStateChange(&agg, fact, &changedReceipt)
	if !agg.Facts.StateChange.Satisfied {
		t.Fatal("changed durable receipt must satisfy StateChange.Required")
	}
}
