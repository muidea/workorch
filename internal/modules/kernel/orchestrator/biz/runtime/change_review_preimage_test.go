package runtime

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/muidea/workorch/internal/pkg/common"
	rc "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

func executionPreimageFixture() (RuntimeAggregate, []rc.RuntimeValidationInputReviewFile) {
	a, files := changeReviewFixture()
	a.OperationReceipts = a.OperationReceipts[:1]
	a.CompletedDispatches = a.CompletedDispatches[:1]
	files = files[:1]
	target := files[0].TargetRef
	before := "package main\r\nfunc old() {}\r\n"
	beforeHash := rc.RuntimeValidationInputContentHash(before)
	patchType, oldText, newText := "text_replace", "old", "updated"
	op := rc.RuntimeOperation{
		ID:         a.OperationReceipts[0].OperationID,
		Kind:       rc.RuntimeBlockKindPatchApply,
		TargetRefs: []string{target},
		Parameters: []rc.OperationParameter{
			{Name: "patchType", String: &patchType},
			{Name: "oldText", String: &oldText},
			{Name: "newText", String: &newText},
		},
	}
	a.OperationReceipts[0].BeforeHash = beforeHash
	d := &a.CompletedDispatches[0]
	d.State = rc.RuntimeDispatchStateCommitted
	d.Transaction = rc.AuthorityTransaction{AuthoritySnapshotID: "auth-1", FocusID: "focus-1"}
	d.Candidate = rc.RuntimeCandidate{StateChange: &rc.StateChangeCandidate{Operations: []rc.StateChangingOperation{{Operation: op}}}}
	d.CandidateHash = rc.StableRuntimeCandidateHash(d.Candidate)
	d.CandidateManifestHash = "manifest-1"
	d.OperationExecutions = []rc.RuntimeOperationExecutionRecord{{
		OperationID:             op.ID,
		OperationHash:           rc.StableRuntimeOperationHash(op),
		ExecutionKey:            a.OperationReceipts[0].ExecutionKey,
		ExpectedEffectScope:     rc.RuntimeEffectWorkspaceDurable,
		IdempotencyClass:        rc.RuntimeOperationIdempotencySafeToReplay,
		AdmissibilitySnapshotID: "admissibility:file",
		AcquisitionBinding:      "binding:file",
		ReplayProof: &rc.RuntimeOperationReplayProof{
			OwnerModuleID:           rc.RuntimeModuleFile,
			OperationID:             op.ID,
			TargetRefs:              []string{target},
			BeforeHash:              beforeHash,
			AfterHash:               files[0].ContentHash,
			AdmissibilitySnapshotID: "admissibility:file",
			AcquisitionBinding:      "binding:file",
		},
		Preimage:         &rc.RuntimeValidationInputReviewFile{TargetRef: target, ContentHash: beforeHash, Content: before},
		State:            rc.OperationExecutionEvidenceCommitted,
		Fence:            1,
		OwnerReceiptRef:  "runtime-receipt/" + a.OperationReceipts[0].ExecutionKey,
		OwnerReceiptHash: rc.StableRuntimeOperationReceiptHash(a.OperationReceipts[0]),
	}}
	d.OperationExecutions[0].AuthorityHash = rc.StableRuntimeOperationExecutionAuthorityHash(d.OperationExecutions[0])
	return a, files
}

func TestChangeReviewConsumesExecutionPreimageWithoutWorkRoundOrCandidateSession(t *testing.T) {
	a, files := executionPreimageFixture()
	if a.CompletedDispatches[0].ImplementationWorkCommitment != nil || len(a.CandidateRequestSessions) != 0 || len(a.CandidateAttempts) != 0 {
		t.Fatal("fixture must have nil work commitment and empty candidate sessions/attempts")
	}
	c, err := ChangeReviewContext(a, files)
	if err != nil {
		t.Fatalf("ChangeReviewContext failed: %v", err)
	}
	if len(c.Changes) != 1 || c.Changes[0].Baseline == nil || c.Changes[0].Baseline.Content != "package main\r\nfunc old() {}\r\n" {
		t.Fatalf("unexpected change review baseline: %+v", c.Changes)
	}

	surface := rc.RuntimeValidationSurface{
		GenerationContext:            &rc.RuntimeValidationGenerationContext{Files: files},
		ProofRequirementPreparations: []rc.RuntimeValidationProofPreparation{{CoverageWorkItemID: "cwi-1"}},
	}
	catalog := rc.RuntimeOperationAdmissibility{ValidationSurfaces: []rc.RuntimeValidationSurface{surface}}

	candidate, err := CandidateChangeReviewContext(a, rc.RuntimeCandidateContext{
		RequiredState: rc.ConvergenceStateNeedAssessment,
		Focus:         rc.CoverageFocus{CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-1"}},
		Resources:     rc.RuntimeResourceFacts{OperationAdmissibilities: []rc.RuntimeOperationAdmissibility{catalog}},
	})
	if err != nil || candidate == nil || !reflect.DeepEqual(c.Changes, candidate.Changes) {
		t.Fatalf("CandidateChangeReviewContext failed: got=%+v err=%v", candidate, err)
	}

	semantic, err := SemanticChangeReviewContext(a, rc.RuntimeSemanticPlanRequestContext{
		PlanStep: rc.RuntimeSemanticPlanStepCoverageOrder,
		WorkContext: &rc.RuntimeSemanticWorkContext{
			Content: &rc.RuntimeImplementationWorkContent{
				ProtocolRef:      rc.RuntimeImplementationWorkContentV1,
				ManifestRevision: "tree-1",
				Snapshots: []rc.TargetSnapshot{{
					TargetRef: files[0].TargetRef, Content: files[0].Content, ContentHash: files[0].ContentHash,
					ContentState: rc.SnapshotContentStateComplete, Size: int64(len(files[0].Content)),
				}},
			},
		},
	}, rc.RuntimeSemanticPlanManifest{
		OwnerFactDependencyCatalogs: []rc.RuntimeOperationAdmissibility{catalog},
		ProofObligations: []rc.RuntimeSemanticProofObligation{{
			CoverageWorkItemID: "cwi-1",
			ImplementationWork: &rc.RuntimeSemanticImplementationWork{PurposeChoiceOnly: true},
		}},
	})
	if err != nil || semantic == nil || !reflect.DeepEqual(c.Changes, semantic.Changes) {
		t.Fatalf("SemanticChangeReviewContext failed: got=%+v err=%v", semantic, err)
	}

	// Legacy auxiliary/work-round sources alone cannot satisfy ChangeReviewContext
	// once execution.Preimage is absent.
	noPreimage := a.CloneRaw()
	noPreimage.CompletedDispatches[0].OperationExecutions[0].Preimage = nil
	noPreimage.CompletedDispatches[0].ImplementationWorkCommitment = &rc.RuntimeImplementationWorkRound{
		ScopeObservation: &rc.RuntimeImplementationWorkScopeObservation{
			Content: &rc.RuntimeImplementationWorkContent{
				Snapshots: []rc.TargetSnapshot{{
					TargetRef: files[0].TargetRef, Content: "package main\r\nfunc old() {}\r\n", ContentHash: a.OperationReceipts[0].BeforeHash,
					ContentState: rc.SnapshotContentStateComplete,
				}},
			},
		},
	}
	if _, err := ChangeReviewContext(noPreimage, files); err == nil {
		t.Fatal("expected ChangeReviewContext without execution.Preimage to fail closed")
	}
}

func TestChangeReviewGovernanceResumePreservesExecutionPreimage(t *testing.T) {
	a, files := executionPreimageFixture()
	source := a.CompletedDispatches[0].Clone()
	// Simulate source dispatch before execution receipt was committed on the
	// continuation dispatch, exercising real governanceResumeAuthorityFeasibilities.
	hop1Feasibilities := governanceResumeAuthorityFeasibilities(source)
	if len(hop1Feasibilities) != 1 || hop1Feasibilities[0].Preimage == nil || hop1Feasibilities[0].Preimage.Content != "package main\r\nfunc old() {}\r\n" {
		t.Fatalf("governanceResumeAuthorityFeasibilities dropped Preimage: %+v", hop1Feasibilities)
	}

	resume1 := source.Clone()
	resume1.ID = "dispatch-resume-1"
	resume1.Transaction.FocusID = "focus-resume-1"
	resume1.OperationExecutions = sealOperationExecutionRecords(
		source.WorkspaceID, source.RunID, resume1.ID,
		source.Candidate, rc.RuntimeActivationContext{}, hop1Feasibilities,
	)
	hop2Feasibilities := governanceResumeAuthorityFeasibilities(resume1)
	resume2 := resume1.Clone()
	resume2.ID = "dispatch-resume-2"
	resume2.Transaction.FocusID = "focus-resume-2"
	resume2.OperationExecutions = sealOperationExecutionRecords(
		source.WorkspaceID, source.RunID, resume2.ID,
		source.Candidate, rc.RuntimeActivationContext{}, hop2Feasibilities,
	)
	if len(resume2.OperationExecutions) != 1 || resume2.OperationExecutions[0].Preimage == nil {
		t.Fatalf("two-hop governance continuation lost execution Preimage: %+v", resume2.OperationExecutions)
	}

	a.OperationReceipts[0].ExecutionKey = resume2.OperationExecutions[0].ExecutionKey
	resume2.OperationExecutions[0].Fence = 1
	resume2.OperationExecutions[0].State = rc.OperationExecutionEvidenceCommitted
	resume2.OperationExecutions[0].OwnerReceiptRef = "runtime-receipt/" + a.OperationReceipts[0].ExecutionKey
	resume2.OperationExecutions[0].OwnerReceiptHash = rc.StableRuntimeOperationReceiptHash(a.OperationReceipts[0])
	source.OperationExecutions = nil
	a.CompletedDispatches = []rc.RuntimeDispatchRecord{source, resume2}

	c, err := ChangeReviewContext(a, files)
	if err != nil || len(c.Changes) != 1 || c.Changes[0].Baseline == nil || c.Changes[0].Baseline.Content != "package main\r\nfunc old() {}\r\n" {
		t.Fatalf("governance continuation ChangeReviewContext failed: %+v err=%v", c, err)
	}

	raw, err := json.Marshal(a)
	if err != nil {
		t.Fatal(err)
	}
	var restored RuntimeAggregate
	if err := json.Unmarshal(raw, &restored); err != nil {
		t.Fatal(err)
	}
	again, err := ChangeReviewContext(restored, files)
	if err != nil || !reflect.DeepEqual(c, again) {
		t.Fatalf("JSON reload drifted ChangeReviewContext: err=%v", err)
	}

	restored.CompletedDispatches[1].OperationExecutions[0].Preimage.Content += "tampered"
	if _, err := ChangeReviewContext(restored, files); err == nil {
		t.Fatal("tampered execution.Preimage was accepted after reload")
	}
}
