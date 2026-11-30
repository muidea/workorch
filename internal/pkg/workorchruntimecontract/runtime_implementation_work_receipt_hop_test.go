package workorchruntimecontract

import (
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/muidea/workorch/internal/pkg/common"
)

func TestImplementationWorkReceiptEvidenceRequiresExactExecutionDispatchHop(t *testing.T) {
	ledger, _ := implementationWorkLedgerFixture(t)
	set := implementationWorkReceiptFixture(t, &ledger)
	round := ledger.Rounds[0].Clone()
	round.CompletedReceiptSetHash = ""
	round.GovernanceDispatchIDs = []string{"previous-authorized-dispatch"}
	round.Hash = StableRuntimeImplementationWorkRoundHash(round)

	member := set.Members[0]
	member.Evidence.DispatchID = round.GovernanceDispatchIDs[0]
	member.Execution.EvidenceFactHash = StableRuntimeEvidenceFactHash(member.Evidence)
	// 两个 hop 均在同轮授权历史中，且各自 hash 完整；证据仍必须来自该 execution 的 exact hop。
	if _, err := ValidateRuntimeImplementationWorkReceiptSet(round, []RuntimeImplementationWorkReceiptMember{member}); err == nil {
		t.Fatal("effect evidence borrowed another authorized dispatch hop")
	}

	member.Evidence.DispatchID = round.DispatchID
	member.Execution.EvidenceFactHash = StableRuntimeEvidenceFactHash(member.Evidence)
	if _, err := ValidateRuntimeImplementationWorkReceiptSet(round, []RuntimeImplementationWorkReceiptMember{member}); err != nil {
		t.Fatalf("exact current execution dispatch rejected: %v", err)
	}

	member.Execution.ExecutionKey = StableRuntimeOperationExecutionKey(round.WorkspaceID, round.RunID, round.GovernanceDispatchIDs[0], member.Operation.ID)
	member.Receipt.ExecutionKey = member.Execution.ExecutionKey
	member.Execution.OwnerReceiptHash = StableRuntimeOperationReceiptHash(member.Receipt)
	member.Execution.AuthorityHash = StableRuntimeOperationExecutionAuthorityHash(member.Execution)
	member.DispatchID = round.GovernanceDispatchIDs[0]
	member.Evidence.DispatchID = round.GovernanceDispatchIDs[0]
	member.Execution.EvidenceFactHash = StableRuntimeEvidenceFactHash(member.Evidence)
	if _, err := ValidateRuntimeImplementationWorkReceiptSet(round, []RuntimeImplementationWorkReceiptMember{member}); err != nil {
		t.Fatalf("exact original execution dispatch rejected: %v", err)
	}
}

func TestImplementationWorkReceiptProjectionDerivesHopFromExecutionNotEvidence(t *testing.T) {
	ledger, _ := implementationWorkLedgerFixture(t)
	set := implementationWorkReceiptFixture(t, &ledger)
	round := ledger.Rounds[0].Clone()
	round.CompletedReceiptSetHash = ""
	round.GovernanceDispatchIDs = []string{"previous-authorized-dispatch"}
	round.Hash = StableRuntimeImplementationWorkRoundHash(round)
	member := set.Members[0]
	member.Evidence.DispatchID = round.GovernanceDispatchIDs[0]
	member.Execution.EvidenceFactHash = StableRuntimeEvidenceFactHash(member.Evidence)
	dispatch := RuntimeDispatchRecord{ID: round.DispatchID, Candidate: RuntimeCandidate{StateChange: &StateChangeCandidate{Operations: []StateChangingOperation{{Operation: member.Operation}}}}, OperationExecutions: []RuntimeOperationExecutionRecord{member.Execution}}
	facts := RuntimeFacts{WorkspaceID: round.WorkspaceID, RunID: round.RunID, Evidence: EvidenceLedger{Accepted: []EvidenceFact{member.Evidence}}}
	members, err := RuntimeImplementationWorkReceiptMembers(dispatch, []RuntimeOperationReceipt{member.Receipt}, facts, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(members) != 1 || members[0].DispatchID != round.DispatchID {
		t.Fatal("projector copied effect dispatch from evidence instead of original execution")
	}
	if _, err := ValidateRuntimeImplementationWorkReceiptSet(round, members); err == nil {
		t.Fatal("coordinately rehashed evidence from another authorized hop accepted")
	}

	// 治理保留原 execution key；effect 归属于 exact resume fence 对应的授权 dispatch。
	member.Execution.ExecutionKey = StableRuntimeOperationExecutionKey(round.WorkspaceID, round.RunID, round.GovernanceDispatchIDs[0], member.Operation.ID)
	member.Execution.Fence = 2
	member.Receipt.ExecutionKey, member.Receipt.Fence = member.Execution.ExecutionKey, member.Execution.Fence
	member.Execution.OwnerReceiptHash = StableRuntimeOperationReceiptHash(member.Receipt)
	member.Execution.AuthorityHash = StableRuntimeOperationExecutionAuthorityHash(member.Execution)
	member.Evidence.DispatchID = round.DispatchID
	member.Execution.EvidenceFactHash = StableRuntimeEvidenceFactHash(member.Evidence)
	dispatch.OperationExecutions = []RuntimeOperationExecutionRecord{member.Execution}
	facts.Evidence.Accepted = []EvidenceFact{member.Evidence}
	grant := RuntimeOperationGovernanceGrant{ResolutionID: "resolution-hop", ResolutionHash: strings.Repeat("a", 64), ApprovalID: "approval-hop", ExecutionKey: member.Execution.ExecutionKey,
		GovernanceFence: 1, ResumeFence: 2, ResumeDispatchID: round.DispatchID, DependencyKind: string(GovernanceApproval), SubjectRef: "work-hop", RequestedAction: "execute", AuthorizationHash: "authorization-hop", GovernanceReceiptHash: "blocked-hop"}
	bindings := []RuntimeOperationGovernanceBinding{{State: RuntimeOperationGovernanceBindingGranted, OperationID: member.Operation.ID, ExecutionKey: member.Execution.ExecutionKey, Grant: &grant}}
	members, err = RuntimeImplementationWorkReceiptMembers(dispatch, []RuntimeOperationReceipt{member.Receipt}, facts, bindings)
	if err != nil || len(members) != 1 || members[0].DispatchID != round.DispatchID {
		t.Fatalf("exact resume hop projection: %+v err=%v", members, err)
	}
	if _, err := ValidateRuntimeImplementationWorkReceiptSet(round, members); err != nil {
		t.Fatalf("authorized original-key resumed effect rejected: %v", err)
	}
	members, err = RuntimeImplementationWorkReceiptMembers(dispatch, []RuntimeOperationReceipt{member.Receipt}, facts, append(bindings, bindings[0]))
	if err == nil {
		t.Fatal("duplicate original governance hop accepted")
	}
}

func TestImplementationWorkReceiptChainMultiOpAndMultiHopGovernance(t *testing.T) {
	ledger, _ := implementationWorkLedgerFixture(t)
	round := ledger.Rounds[0].Clone()
	d0, d1, d2 := "dispatch-0", "dispatch-1", "dispatch-2"
	targets := []string{"resource-a", "resource-b", "resource-c"}
	round.ScopeRequest.Policy.MaxTargetsPerRound = 3
	round.ScopeRequest.Policy.TargetSelectorCandidateRefs = slices.Clone(targets)
	round.ScopeRequest.ManifestBinding.Manifest.TargetRefs = slices.Clone(targets)
	round.ScopeRequest.RequestID = implementationWorkScopeRequestID(round.ScopeRequest)
	round.PolicyHash = StableRuntimeImplementationWorkPolicyHash(round.ScopeRequest.Policy)
	round.ScopeObservation.Request = round.ScopeRequest.Clone()
	round.ScopeObservation.Selection.Disposition = RuntimeTargetSelectionScope
	round.ScopeObservation.Selection.PrerequisiteID = round.ScopeRequest.RequestID
	round.ScopeObservation.Selection.SelectorCandidateRefs = slices.Clone(targets)
	round.ScopeObservation.Selection.CandidateCount = len(targets)
	round.ScopeObservation.Selection.CandidateTargetRefs = slices.Clone(targets)
	round.ScopeObservation.Selection.TargetRefs = slices.Clone(targets)
	round.ScopeObservation.Selection.SnapshotID = StableRuntimeTargetSelectionSnapshotID(round.ScopeObservation.Selection)
	round.ScopeObservation.Observation.PrerequisiteID = round.ScopeRequest.RequestID
	round.ScopeObservation.Observation.ContentHash = round.ScopeObservation.Selection.SnapshotID
	round.ScopeObservation.Observation.ObservationID = StableRuntimePrerequisiteObservationID(round.ScopeObservation.Observation)
	round.ScopeObservation.Content.Snapshots = nil
	for _, target := range targets {
		round.ScopeObservation.Content.Snapshots = append(round.ScopeObservation.Content.Snapshots, workContentSnapshot(target, "initial "+target))
	}
	proposal := round.WorkingBinding.Proposals[0]
	proposal.Target.OwnerScopeTargetRefs = slices.Clone(targets)
	round.WorkingBinding.Proposals = []RuntimeSemanticProofProposal{proposal}
	round.WorkingBinding.IntentBinding.Source.ScopeRequestID = round.ScopeRequest.RequestID
	round.WorkingBinding.IntentBinding.Intent.ContentHash = round.ScopeObservation.Content.Hash()
	round.WorkingBinding.OwnerCatalog.TargetRefs = slices.Clone(targets)
	round.WorkingBinding.OwnerCatalog.SnapshotID = StableRuntimeOperationAdmissibilitySnapshotID(round.WorkingBinding.OwnerCatalog)
	round.WorkingBinding.CatalogObservation.ContentHash = round.WorkingBinding.OwnerCatalog.SnapshotID
	round.WorkingBinding.CatalogObservation.ObservationID = StableRuntimePrerequisiteObservationID(round.WorkingBinding.CatalogObservation)
	round.WorkingBinding.Feasibilities[0].ProposalHash = StableRuntimeSemanticProofProposalHash(proposal)
	round.WorkingBinding.Feasibilities[0].CatalogSnapshotID = round.WorkingBinding.OwnerCatalog.SnapshotID
	round.WorkingBinding.Feasibilities[0].CatalogObservationID = round.WorkingBinding.CatalogObservation.ObservationID
	round.WorkingBinding.Feasibilities[0].TargetRefs = slices.Clone(targets)
	round.WorkingBinding.Hash = StableRuntimeImplementationWorkingBindingHash(*round.WorkingBinding)

	dep := round.WorkingBinding.CatalogObservation.Dependencies[0]
	makeOp := func(id, target string) RuntimeOperation {
		content := "content-" + id
		return RuntimeOperation{
			ID:         id,
			Kind:       StepKindFileWrite,
			TargetRefs: []string{target},
			Parameters: []OperationParameter{{Name: "content", String: &content}},
		}.Normalized()
	}
	op1 := makeOp("op-1", "resource-a")
	op2 := makeOp("op-2", "resource-b")
	op3 := makeOp("op-3", "resource-c")
	candidate := RuntimeCandidate{StateChange: &StateChangeCandidate{Operations: []StateChangingOperation{
		{Operation: op1}, {Operation: op2}, {Operation: op3},
	}}}

	makeReceipt := func(op RuntimeOperation, key string, fence uint64, beforeRev, afterRev string) RuntimeOperationReceipt {
		return RuntimeOperationReceipt{
			OperationID:         op.ID,
			ExecutionKey:        key,
			Fence:               fence,
			Outcome:             RuntimeOperationOutcomeAccepted,
			ObservedEffectScope: RuntimeEffectWorkspaceDurable,
			Changed:             true,
			TargetRefs:          slices.Clone(op.TargetRefs),
			BeforeHash:          "before-" + op.ID,
			AfterHash:           "after-" + op.ID,
			Evidence:            RuntimeOperationEvidence{ContentHash: "after-" + op.ID, Quality: common.EvidenceQualityValid, EvidenceRefs: []string{"runtime-receipt/" + key}},
			ResourceChanges:     []RuntimeResourceChange{{OwnerModuleID: dep.OwnerModuleID, Domain: dep.Domain, SubjectRef: dep.SubjectRef, BeforeRevision: beforeRev, AfterRevision: afterRev}},
		}.Normalized()
	}
	makeEvidence := func(id, dispatchID string, op RuntimeOperation, receipt RuntimeOperationReceipt) EvidenceFact {
		return EvidenceFact{
			ID:           common.EvidenceRecordID(id),
			Kind:         EvidenceKindStateChange,
			DispatchID:   dispatchID,
			OperationID:  op.ID,
			SourceRef:    "runtime-receipt/" + receipt.ExecutionKey,
			TargetRefs:   slices.Clone(op.TargetRefs),
			ContentHash:  receipt.Evidence.ContentHash,
			Quality:      common.EvidenceQualityValid,
			EvidenceRefs: []string{"runtime-receipt/" + receipt.ExecutionKey},
		}
	}
	makeExec := func(op RuntimeOperation, key string, fence uint64, claimedAt string, state RuntimeOperationExecutionState, receipt RuntimeOperationReceipt, ev EvidenceFact) RuntimeOperationExecutionRecord {
		exec := RuntimeOperationExecutionRecord{
			OperationID:             op.ID,
			OperationHash:           StableRuntimeOperationHash(op),
			ExecutionKey:            key,
			Fence:                   fence,
			ExpectedEffectScope:     RuntimeEffectWorkspaceDurable,
			IdempotencyClass:        RuntimeOperationIdempotencyAtMostOnce,
			AdmissibilitySnapshotID: round.WorkingBinding.OwnerCatalog.SnapshotID,
			AcquisitionBinding:      round.WorkingBinding.OwnerCatalog.AcquisitionBinding,
			State:                   state,
			ClaimedAt:               claimedAt,
			OwnerReceiptRef:         "runtime-receipt/" + receipt.ExecutionKey,
			OwnerReceiptHash:        StableRuntimeOperationReceiptHash(receipt),
			EvidenceFactID:          ev.ID,
			EvidenceFactHash:        StableRuntimeEvidenceFactHash(ev),
		}
		if state == OperationExecutionOwnerCommitted {
			exec.EvidenceFactID = ""
			exec.EvidenceFactHash = ""
		}
		exec.AuthorityHash = StableRuntimeOperationExecutionAuthorityHash(exec)
		return exec
	}

	key1 := StableRuntimeOperationExecutionKey(round.WorkspaceID, round.RunID, d0, op1.ID)
	r1 := makeReceipt(op1, key1, 1, dep.Revision, "rev-1")
	ev1 := makeEvidence("ev-op-1", d0, op1, r1)
	ex1 := makeExec(op1, key1, 1, RuntimeOperationClaimMarkerInitial, OperationExecutionEvidenceCommitted, r1, ev1)

	key2 := StableRuntimeOperationExecutionKey(round.WorkspaceID, round.RunID, d0, op2.ID)
	r2 := makeReceipt(op2, key2, 2, "rev-1", "rev-2")
	ev2 := makeEvidence("ev-op-2", d1, op2, r2)
	ex2 := makeExec(op2, key2, 2, RuntimeOperationClaimMarkerGovernanceEffectStarted, OperationExecutionEvidenceCommitted, r2, ev2)

	key3 := StableRuntimeOperationExecutionKey(round.WorkspaceID, round.RunID, d1, op3.ID)
	r3 := makeReceipt(op3, key3, 2, "rev-2", "rev-3")
	ev3 := makeEvidence("ev-op-3", d2, op3, r3)
	ex3OwnerOnly := makeExec(op3, key3, 2, RuntimeOperationClaimMarkerGovernanceEffectStarted, OperationExecutionOwnerCommitted, r3, ev3)

	bindings := []RuntimeOperationGovernanceBinding{
		{
			State:       RuntimeOperationGovernanceBindingGranted,
			OperationID: op2.ID, ExecutionKey: key2, Fence: 1,
			Grant: &RuntimeOperationGovernanceGrant{
				ResolutionID: "res-2", ResolutionHash: strings.Repeat("b", 64), ApprovalID: "app-2",
				ExecutionKey: key2, GovernanceFence: 1, ResumeFence: 2, ResumeDispatchID: d1,
				DependencyKind: string(GovernanceApproval), SubjectRef: "resource-b",
				RequestedAction: StepKindFileWrite, AuthorizationHash: "auth-2", GovernanceReceiptHash: "gov-2",
			},
		},
		{
			State:       RuntimeOperationGovernanceBindingGranted,
			OperationID: op3.ID, ExecutionKey: key3, Fence: 1,
			Grant: &RuntimeOperationGovernanceGrant{
				ResolutionID: "res-3", ResolutionHash: strings.Repeat("c", 64), ApprovalID: "app-3",
				ExecutionKey: key3, GovernanceFence: 1, ResumeFence: 2, ResumeDispatchID: d2,
				DependencyKind: string(GovernanceApproval), SubjectRef: "resource-c",
				RequestedAction: StepKindFileWrite, AuthorizationHash: "auth-3", GovernanceReceiptHash: "gov-3",
			},
		},
	}

	preDispatch := round.Clone()
	preDispatch.Hash = StableRuntimeImplementationWorkRoundHash(preDispatch)
	dispatch := RuntimeDispatchRecord{
		ID:                           d2,
		WorkspaceID:                  round.WorkspaceID,
		RunID:                        round.RunID,
		Transaction:                  AuthorityTransaction{State: ConvergenceStateNeedStateChange},
		CandidateManifestHash:        "manifest-hash",
		CandidateHash:                StableRuntimeCandidateHash(candidate),
		Candidate:                    candidate,
		ImplementationWorkCommitment: &preDispatch,
		State:                        RuntimeDispatchStateSealed,
		CompletedOperationIDs:        []string{op1.ID, op2.ID},
		OperationExecutions:          []RuntimeOperationExecutionRecord{ex1, ex2, ex3OwnerOnly},
		OperationAuthorityHash:       StableRuntimeOperationExecutionAuthoritiesHash([]RuntimeOperationExecutionRecord{ex1, ex2, ex3OwnerOnly}),
	}
	dispatch.DispatchAuthorityHash = StableRuntimeDispatchAuthorityHash(dispatch)

	round.DispatchID = d2
	round.DispatchAuthorityHash = dispatch.DispatchAuthorityHash
	round.GovernanceDispatchIDs = []string{d0, d1}
	round.Hash = StableRuntimeImplementationWorkRoundHash(round)

	receipts := []RuntimeOperationReceipt{r1, r2, r3}
	facts := RuntimeFacts{WorkspaceID: round.WorkspaceID, RunID: round.RunID, Evidence: EvidenceLedger{Accepted: []EvidenceFact{ev1, ev2}}}

	for _, targetReceipt := range receipts {
		disposition, err := RuntimeImplementationWorkDispositionForDispatchReceipt(round, dispatch, receipts, facts, bindings, targetReceipt)
		if err != nil || disposition != "" {
			t.Fatalf("valid multi-op/multi-hop receipt %s rejected: disposition=%q err=%v", targetReceipt.OperationID, disposition, err)
		}
	}

	negativeCases := []struct {
		name   string
		mutate func(*RuntimeDispatchRecord, *RuntimeOperationExecutionRecord, *RuntimeOperationReceipt, *[]RuntimeOperationGovernanceBinding)
	}{
		{
			name: "fence-1 claims governance marker",
			mutate: func(_ *RuntimeDispatchRecord, e1 *RuntimeOperationExecutionRecord, _ *RuntimeOperationReceipt, _ *[]RuntimeOperationGovernanceBinding) {
				e1.ClaimedAt = RuntimeOperationClaimMarkerGovernanceEffectStarted
			},
		},
		{
			name: "fence-1 has spurious grant",
			mutate: func(_ *RuntimeDispatchRecord, _ *RuntimeOperationExecutionRecord, _ *RuntimeOperationReceipt, b *[]RuntimeOperationGovernanceBinding) {
				spurious := (*b)[0]
				sg := *spurious.Grant
				sg.ExecutionKey = key1
				sg.GovernanceFence = 0
				sg.ResumeFence = 1
				sg.ResumeDispatchID = d1
				spurious.OperationID = op1.ID
				spurious.ExecutionKey = key1
				spurious.Grant = &sg
				*b = append(*b, spurious)
			},
		},
		{
			name: "fence-2 lacks grant",
			mutate: func(_ *RuntimeDispatchRecord, _ *RuntimeOperationExecutionRecord, _ *RuntimeOperationReceipt, b *[]RuntimeOperationGovernanceBinding) {
				*b = (*b)[1:] // drop grant for op-2
			},
		},
		{
			name: "owner-committed predecessor cross-dispatch op1",
			mutate: func(d *RuntimeDispatchRecord, e1 *RuntimeOperationExecutionRecord, _ *RuntimeOperationReceipt, _ *[]RuntimeOperationGovernanceBinding) {
				e1.State = OperationExecutionOwnerCommitted
				e1.EvidenceFactID, e1.EvidenceFactHash = "", ""
			},
		},
		{
			name: "owner-committed earlier governance hop op2",
			mutate: func(d *RuntimeDispatchRecord, _ *RuntimeOperationExecutionRecord, _ *RuntimeOperationReceipt, _ *[]RuntimeOperationGovernanceBinding) {
				d.OperationExecutions[1].State = OperationExecutionOwnerCommitted
				d.OperationExecutions[1].EvidenceFactID, d.OperationExecutions[1].EvidenceFactHash = "", ""
			},
		},
		{
			name: "fence-2 grant resumes on own origin dispatch",
			mutate: func(_ *RuntimeDispatchRecord, _ *RuntimeOperationExecutionRecord, _ *RuntimeOperationReceipt, b *[]RuntimeOperationGovernanceBinding) {
				g := *(*b)[0].Grant
				g.ResumeDispatchID = d0
				(*b)[0].Grant = &g
			},
		},
	}
	for _, tc := range negativeCases {
		t.Run("reject/"+tc.name, func(t *testing.T) {
			dCopy := dispatch.Clone()
			rCopy := slices.Clone(receipts)
			bCopy := slices.Clone(bindings)
			e1 := &dCopy.OperationExecutions[0]
			targetReceipt := r1
			if strings.Contains(tc.name, "op2") || strings.Contains(tc.name, "fence-2") {
				targetReceipt = r2
			}
			tc.mutate(&dCopy, e1, &targetReceipt, &bCopy)
			if tc.name == "fence-1 claims governance marker" || strings.Contains(tc.name, "owner-committed") {
				if tc.name == "owner-committed earlier governance hop op2" {
					targetReceipt = r2
				}
			}
			// Notice spurious-grant test triggers on op-1 even when targetReceipt=r1.
			if tc.name == "fence-1 has spurious grant" {
				targetReceipt = r1
			}
			if _, err := RuntimeImplementationWorkDispositionForDispatchReceipt(round, dCopy, rCopy, facts, bCopy, targetReceipt); err == nil {
				t.Fatalf("case %q was accepted unexpectedly", tc.name)
			}
		})
	}

	// Promote op-3 to EvidenceCommitted and verify full collective receipt projection + JSON reload.
	ex3 := makeExec(op3, key3, 2, RuntimeOperationClaimMarkerGovernanceEffectStarted, OperationExecutionEvidenceCommitted, r3, ev3)
	dispatch.OperationExecutions = []RuntimeOperationExecutionRecord{ex1, ex2, ex3}
	dispatch.CompletedOperationIDs = []string{op1.ID, op2.ID, op3.ID}
	dispatch.OperationAuthorityHash = StableRuntimeOperationExecutionAuthoritiesHash(dispatch.OperationExecutions)
	dispatch.State = RuntimeDispatchStateCommitted
	facts.Evidence.Accepted = []EvidenceFact{ev1, ev2, ev3}

	members, err := RuntimeImplementationWorkReceiptMembers(dispatch, receipts, facts, bindings)
	if err != nil {
		t.Fatalf("multi-hop receipt members failed: %v", err)
	}
	wantHops := []string{d0, d1, d2}
	for i, wantHop := range wantHops {
		if members[i].DispatchID != wantHop {
			t.Fatalf("member[%d] DispatchID = %q, want %q", i, members[i].DispatchID, wantHop)
		}
	}
	setHash, err := ValidateRuntimeImplementationWorkReceiptSet(round, members)
	if err != nil || setHash == "" {
		t.Fatalf("ValidateRuntimeImplementationWorkReceiptSet failed: %v", err)
	}

	// Verify JSON reload reproduces identical disposition and collective receipt hash.
	roundBytes, _ := json.Marshal(round)
	dispatchBytes, _ := json.Marshal(dispatch)
	receiptsBytes, _ := json.Marshal(receipts)
	factsBytes, _ := json.Marshal(facts)
	bindingsBytes, _ := json.Marshal(bindings)
	var rLoad RuntimeImplementationWorkRound
	var dLoad RuntimeDispatchRecord
	var recLoad []RuntimeOperationReceipt
	var fLoad RuntimeFacts
	var bLoad []RuntimeOperationGovernanceBinding
	if err := json.Unmarshal(roundBytes, &rLoad); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(dispatchBytes, &dLoad); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(receiptsBytes, &recLoad); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(factsBytes, &fLoad); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(bindingsBytes, &bLoad); err != nil {
		t.Fatal(err)
	}
	reloadedMembers, err := RuntimeImplementationWorkReceiptMembers(dLoad, recLoad, fLoad, bLoad)
	if err != nil || !reflect.DeepEqual(reloadedMembers, members) {
		t.Fatalf("reloaded members mismatch: err=%v", err)
	}
	reloadedHash, err := ValidateRuntimeImplementationWorkReceiptSet(rLoad, reloadedMembers)
	if err != nil || reloadedHash != setHash {
		t.Fatalf("reloaded receipt set hash = %q want %q, err=%v", reloadedHash, setHash, err)
	}
}
