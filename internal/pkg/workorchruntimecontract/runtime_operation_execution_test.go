package workorchruntimecontract

import (
	"testing"

	"github.com/muidea/workorch/internal/pkg/common"
)

func TestCloneRuntimeOperationExecutionContextDetachesNestedValues(t *testing.T) {
	proof := RuntimeOperationReplayProof{OwnerModuleID: RuntimeModuleFile, OperationID: "write-1", TargetRefs: []string{"a.go"}, BeforeHash: "before", AfterHash: "after", AdmissibilitySnapshotID: "admissibility-1"}
	envelope := runtimeOperationExecutionEnvelopeForTest(RuntimeOperation{ID: "write-1"}, "exec/ws/run/dispatch/write-1", 1, RuntimeEffectWorkspaceDurable, RuntimeOperationIdempotencyAtMostOnce, "admissibility-1", "", &proof)
	input := RuntimeOperationExecutionContext{
		Execution:   envelope,
		WorkspaceID: "ws", RunID: "run", DispatchID: "dispatch", OperationID: "write-1",
		CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-1"}, TargetRefs: []string{"a.go"},
		EvidencePolicies: []RuntimeEvidencePolicy{{ID: "policy-1", AppliesTo: StepKindFileWrite, ArgsContain: []string{"arg"}, CoverageRequirements: []RuntimeCoverageEvidenceRequirement{{ID: "coverage-1", Scope: "direct", TargetRefs: []string{"a.go"}}}}},
	}

	cloned := CloneRuntimeOperationExecutionContext(input)
	cloned.CoverageWorkItemIDs[0] = "cwi-2"
	cloned.TargetRefs[0] = "b.go"
	cloned.Execution.ReplayProof.TargetRefs[0] = "b.go"
	cloned.EvidencePolicies[0].ArgsContain[0] = "changed"
	cloned.EvidencePolicies[0].CoverageRequirements[0].TargetRefs[0] = "b.go"

	if input.CoverageWorkItemIDs[0] != "cwi-1" || input.TargetRefs[0] != "a.go" || input.Execution.ReplayProof.TargetRefs[0] != "a.go" ||
		input.EvidencePolicies[0].ArgsContain[0] != "arg" || input.EvidencePolicies[0].CoverageRequirements[0].TargetRefs[0] != "a.go" {
		t.Fatalf("clone mutated source context: %+v", input)
	}
}

func TestRuntimeOperationExecutionEnvelopeRejectsUnboundAcquisitionIdentity(t *testing.T) {
	envelope := runtimeOperationExecutionEnvelopeForTest(RuntimeOperation{ID: "operation"}, "exec/ws/run/dispatch/operation", 1, RuntimeEffectNone, RuntimeOperationIdempotencySafeToReplay, "", "capability-state/ws/run/web/0", nil)
	if err := envelope.Validate(); err == nil {
		t.Fatal("execution envelope accepted acquisition binding without owner catalog snapshot")
	}
	envelope.AdmissibilitySnapshotID = "operation-admissibility-1"
	envelope.AuthorityHash = StableRuntimeOperationExecutionAuthorityHash(RuntimeOperationExecutionRecord{
		OperationID: "operation", OperationHash: envelope.OperationHash, ExecutionKey: envelope.ExecutionKey, ExpectedEffectScope: envelope.ExpectedEffectScope,
		IdempotencyClass: envelope.IdempotencyClass, AdmissibilitySnapshotID: envelope.AdmissibilitySnapshotID, AcquisitionBinding: envelope.AcquisitionBinding,
	})
	if err := envelope.Validate(); err != nil {
		t.Fatalf("bound execution envelope: %v", err)
	}
}

func TestRuntimeOperationExecutionEnvelopeRejectsUnresolvedEffectScope(t *testing.T) {
	content := "sealed content"
	operation := RuntimeOperation{ID: "write-1", Kind: StepKindFileWrite, TargetRefs: []string{"target.txt"}, Parameters: []OperationParameter{{Name: "content", String: &content}}}
	baseline := runtimeOperationExecutionEnvelopeForTest(operation, "exec/ws/run/dispatch/write-1", 1, RuntimeEffectWorkspaceDurable, RuntimeOperationIdempotencyAtMostOnce, "", "", nil)
	if err := baseline.Validate(); err != nil {
		t.Fatal(err)
	}
	for name, scope := range map[string]RuntimeEffectScope{
		"missing": "", "invalid": "future_effect", "unknown": RuntimeEffectUnknown,
	} {
		t.Run(name, func(t *testing.T) {
			invalid := baseline
			invalid.ExpectedEffectScope = scope
			if err := invalid.Validate(); err == nil {
				t.Fatalf("execution envelope accepted unresolved effect scope %q", scope)
			}
		})
	}
	for name, idempotency := range map[string]RuntimeOperationIdempotencyClass{
		"missing": "", "invalid": "future_class", "unknown": RuntimeOperationIdempotencyUnknown,
	} {
		t.Run("idempotency "+name, func(t *testing.T) {
			invalid := baseline
			invalid.IdempotencyClass = idempotency
			if err := invalid.Validate(); err == nil {
				t.Fatalf("execution envelope accepted unresolved idempotency class %q", idempotency)
			}
		})
	}
}

func TestRuntimeOperationExecutionEnvelopeRejectsReplayProofAuthorityDrift(t *testing.T) {
	proof := RuntimeOperationReplayProof{
		OwnerModuleID: RuntimeModuleFile, OperationID: "write-1", TargetRefs: []string{"target.txt"},
		BeforeHash: "before", AfterHash: "after", AdmissibilitySnapshotID: "catalog-1", AcquisitionBinding: "binding-1",
	}
	envelope := runtimeOperationExecutionEnvelopeForTest(RuntimeOperation{ID: "write-1"}, "exec/ws/run/dispatch/write-1", 1, RuntimeEffectWorkspaceDurable, RuntimeOperationIdempotencyAtMostOnce, "catalog-1", "binding-1", &proof)
	if err := envelope.Validate(); err != nil {
		t.Fatal(err)
	}
	drifted := envelope
	drifted.AdmissibilitySnapshotID = "catalog-2"
	if err := drifted.Validate(); err == nil {
		t.Fatal("execution envelope accepted replay proof from another catalog")
	}
	drifted = envelope
	drifted.AcquisitionBinding = "binding-2"
	if err := drifted.Validate(); err == nil {
		t.Fatal("execution envelope accepted replay proof from another acquisition")
	}
}

func TestValidateRuntimeOperationExecutionAuthorityRejectsVariantAndHashDrift(t *testing.T) {
	patchType := "file_write"
	content := "updated"
	operation := RuntimeOperation{ID: "patch-1", Kind: RuntimeBlockKindPatchApply, TargetRefs: []string{"target.txt"}, Parameters: []OperationParameter{
		{Name: "patchType", String: &patchType}, {Name: "content", String: &content},
	}}
	envelope := runtimeOperationExecutionEnvelopeForTest(operation, "exec/ws/run/dispatch/patch-1", 1, RuntimeEffectWorkspaceDurable, RuntimeOperationIdempotencySafeToReplay, "", "", nil)
	if err := ValidateRuntimeOperationExecutionAuthority(operation, envelope, nil); err != nil {
		t.Fatal(err)
	}
	driftedClass := envelope
	driftedClass.IdempotencyClass = RuntimeOperationIdempotencyAtMostOnce
	if err := ValidateRuntimeOperationExecutionAuthority(operation, driftedClass, nil); err == nil {
		t.Fatal("owner preflight accepted idempotency drift")
	}
	driftedHash := envelope
	driftedHash.AuthorityHash = "different"
	if err := ValidateRuntimeOperationExecutionAuthority(operation, driftedHash, nil); err == nil {
		t.Fatal("owner preflight accepted authority hash drift")
	}
}

func runtimeOperationExecutionEnvelopeForTest(operation RuntimeOperation, executionKey string, fence uint64, effect RuntimeEffectScope, idempotency RuntimeOperationIdempotencyClass, catalogID, acquisition string, proof *RuntimeOperationReplayProof) RuntimeOperationExecutionEnvelope {
	operationHash := StableRuntimeOperationHash(operation)
	record := RuntimeOperationExecutionRecord{
		OperationID: operation.ID, OperationHash: operationHash, ExecutionKey: executionKey, ExpectedEffectScope: effect, IdempotencyClass: idempotency,
		AdmissibilitySnapshotID: catalogID, AcquisitionBinding: acquisition, ReplayProof: proof,
	}
	return RuntimeOperationExecutionEnvelope{
		ExecutionKey: executionKey, Fence: fence, OperationHash: operationHash, ExpectedEffectScope: effect, IdempotencyClass: idempotency,
		AuthorityHash: StableRuntimeOperationExecutionAuthorityHash(record), AdmissibilitySnapshotID: catalogID, AcquisitionBinding: acquisition, ReplayProof: proof,
	}
}

func TestRuntimeOperationExecutionAndFeasibilityPreimageContracts(t *testing.T) {
	before := "  line1\n\tline2 \n"
	beforeHash := RuntimeValidationInputContentHash(before)
	afterHash := RuntimeValidationInputContentHash("updated\n")
	patchType := "text_replace"
	oldText, newText := before, "updated\n"
	patchOp := RuntimeOperation{
		ID: "edit-1", Kind: RuntimeBlockKindPatchApply, TargetRefs: []string{"pkg/main.go"},
		Parameters: []OperationParameter{
			{Name: "patchType", String: &patchType},
			{Name: "oldText", String: &oldText},
			{Name: "newText", String: &newText},
		},
	}
	editOp := RuntimeOperation{
		ID: "edit-1", Kind: StepKindFileEdit, TargetRefs: []string{"pkg/main.go"},
		Parameters: []OperationParameter{
			{Name: "oldText", String: &oldText},
			{Name: "newText", String: &newText},
		},
	}
	proof := RuntimeOperationReplayProof{
		OwnerModuleID: RuntimeModuleFile, OperationID: "edit-1", TargetRefs: []string{"pkg/main.go"},
		BeforeHash: beforeHash, AfterHash: afterHash, AdmissibilitySnapshotID: "catalog-1", AcquisitionBinding: "binding-1",
	}
	preimage := &RuntimeValidationInputReviewFile{TargetRef: "pkg/main.go", ContentHash: beforeHash, Content: before}
	record := RuntimeOperationExecutionRecord{
		OperationID: "edit-1", OperationHash: StableRuntimeOperationHash(patchOp),
		ExecutionKey: "exec/ws/run/dispatch/edit-1", ExpectedEffectScope: RuntimeEffectWorkspaceDurable,
		IdempotencyClass: RuntimeOperationIdempotencySafeToReplay, AdmissibilitySnapshotID: "catalog-1",
		AcquisitionBinding: "binding-1", ReplayProof: &proof, Preimage: preimage, State: OperationExecutionSealed,
	}
	record.AuthorityHash = StableRuntimeOperationExecutionAuthorityHash(record)
	if err := record.Validate(); err != nil {
		t.Fatalf("valid execution record with preimage rejected: %v", err)
	}
	withoutPreimage := record
	withoutPreimage.Preimage = nil
	if StableRuntimeOperationExecutionAuthorityHash(withoutPreimage) != record.AuthorityHash {
		t.Fatal("AuthorityHash drifted when Preimage was present vs absent")
	}
	patchEnvelope := RuntimeOperationExecutionEnvelope{
		ExecutionKey: record.ExecutionKey, Fence: 1, OperationHash: record.OperationHash,
		ExpectedEffectScope: record.ExpectedEffectScope, IdempotencyClass: record.IdempotencyClass,
		AuthorityHash: record.AuthorityHash, AdmissibilitySnapshotID: record.AdmissibilitySnapshotID,
		AcquisitionBinding: record.AcquisitionBinding, ReplayProof: record.ReplayProof,
	}
	if err := ValidateRuntimeOperationExecutionAuthority(patchOp, patchEnvelope, nil); err != nil {
		t.Fatalf("patch/apply envelope authority check failed with Preimage on execution record: %v", err)
	}
	cloned := record.Clone()
	cloned.Preimage.Content = "mutated"
	if record.Preimage.Content != before {
		t.Fatalf("Clone did not isolate Preimage: %q", record.Preimage.Content)
	}

	rawCloned := cloneRuntimeOperationExecutionRecordRaw(record)
	rawCloned.Preimage.ContentHash = "other"
	if record.Preimage.ContentHash != beforeHash {
		t.Fatalf("raw clone did not isolate Preimage: %q", record.Preimage.ContentHash)
	}

	feasibility := RuntimeCandidateFeasibilityRecord{
		OperationID: "edit-1", AdmissibilitySnapshotID: "catalog-1", AcquisitionBinding: "binding-1",
		CandidateManifestHash: "manifest-1",
		Observation:           &RuntimeOwnerFeasibilityObservation{Outcome: RuntimeOwnerFeasibilityFeasible},
		ReplayProof:           &proof,
		Preimage:              cloneRuntimeValidationInputReviewFile(preimage),
	}
	if err := ValidateRuntimeCandidateFeasibilityRecords([]RuntimeCandidateFeasibilityRecord{feasibility}); err != nil {
		t.Fatalf("valid feasibility record with preimage rejected: %v", err)
	}

	obs, err := NormalizeRuntimeOperationFeasibilityObservation(RuntimeOperationFeasibilityObservation{
		OperationID: "edit-1", AdmissibilitySnapshotID: "catalog-1", CapabilityStateBinding: "binding-1",
		CandidateManifestHash: "manifest-1", Outcome: RuntimeOwnerFeasibilityFeasible,
		ReplayProof: &proof, Preimage: cloneRuntimeValidationInputReviewFile(preimage),
	})
	if err != nil {
		t.Fatalf("valid observation with preimage rejected: %v", err)
	}
	if obs.Preimage == nil || obs.Preimage.Content != before {
		t.Fatalf("observation Preimage altered: %+v", obs.Preimage)
	}

	ordinaryEdit := RuntimeOperationExecutionRecord{
		OperationID: "edit-1", OperationHash: StableRuntimeOperationHash(editOp),
		ExecutionKey: "exec/ws/run/dispatch/edit-1", ExpectedEffectScope: RuntimeEffectWorkspaceDurable,
		IdempotencyClass: RuntimeOperationIdempotencyAtMostOnce, AdmissibilitySnapshotID: "catalog-1",
		AcquisitionBinding: "binding-1", Preimage: cloneRuntimeValidationInputReviewFile(preimage), State: OperationExecutionSealed,
	}
	ordinaryEdit.AuthorityHash = StableRuntimeOperationExecutionAuthorityHash(ordinaryEdit)
	if err := ordinaryEdit.Validate(); err != nil {
		t.Fatalf("valid file/edit execution record without replay proof rejected: %v", err)
	}
	editEnvelope := RuntimeOperationExecutionEnvelope{
		ExecutionKey: ordinaryEdit.ExecutionKey, Fence: 1, OperationHash: ordinaryEdit.OperationHash,
		ExpectedEffectScope: ordinaryEdit.ExpectedEffectScope, IdempotencyClass: ordinaryEdit.IdempotencyClass,
		AuthorityHash: ordinaryEdit.AuthorityHash, AdmissibilitySnapshotID: ordinaryEdit.AdmissibilitySnapshotID,
		AcquisitionBinding: ordinaryEdit.AcquisitionBinding,
	}
	if err := ValidateRuntimeOperationExecutionAuthority(editOp, editEnvelope, nil); err != nil {
		t.Fatalf("file/edit envelope authority check failed with Preimage on execution record: %v", err)
	}

	for name, mutate := range map[string]func(*RuntimeOperationExecutionRecord){
		"create_only_empty_before_hash": func(r *RuntimeOperationExecutionRecord) {
			p := *r.ReplayProof
			p.BeforeHash = ""
			r.ReplayProof = &p
		},
		"hash_mismatch": func(r *RuntimeOperationExecutionRecord) {
			p := *r.Preimage
			p.Content += " "
			r.Preimage = &p
		},
		"target_mismatch": func(r *RuntimeOperationExecutionRecord) {
			p := *r.Preimage
			p.TargetRef = "other.go"
			r.Preimage = &p
		},
		"invalid_utf8": func(r *RuntimeOperationExecutionRecord) {
			bad := "\xff\xfe"
			r.Preimage = &RuntimeValidationInputReviewFile{TargetRef: "pkg/main.go", ContentHash: RuntimeValidationInputContentHash(bad), Content: bad}
		},
		"noncanonical_target": func(r *RuntimeOperationExecutionRecord) {
			p := *r.Preimage
			p.TargetRef = " pkg/main.go "
			r.Preimage = &p
		},
	} {
		t.Run("reject_"+name, func(t *testing.T) {
			invalid := record.Clone()
			mutate(&invalid)
			invalid.AuthorityHash = StableRuntimeOperationExecutionAuthorityHash(invalid)
			if err := invalid.Validate(); err == nil {
				t.Fatalf("expected execution record with %s preimage defect to fail", name)
			}
		})
	}

	stale := &RuntimePrerequisiteStale{
		PrerequisiteID: "prereq-1", ObservationID: "obs-1", OwnerModuleID: RuntimeModuleFile,
		Domain: RuntimeResourceWorkspaceTree, SubjectRef: "pkg/main.go",
		ExpectedRevision: "rev-1", ObservedRevision: "rev-2", Reason: "drifted",
	}
	infeasible := RuntimeOperationFeasibilityObservation{
		OperationID: "edit-1", AdmissibilitySnapshotID: "catalog-1", CandidateManifestHash: "manifest-1",
		Outcome: RuntimeOwnerFeasibilityStale, Stale: stale,
		Preimage: cloneRuntimeValidationInputReviewFile(preimage),
	}
	if _, err := NormalizeRuntimeOperationFeasibilityObservation(infeasible); err == nil {
		t.Fatal("expected non-feasible observation carrying Preimage to fail")
	}
	infeasibleRecord := feasibility
	infeasibleRecord.Observation = &RuntimeOwnerFeasibilityObservation{Outcome: RuntimeOwnerFeasibilityStale, Stale: stale}
	infeasibleRecord.ReplayProof = nil
	if err := ValidateRuntimeCandidateFeasibilityRecords([]RuntimeCandidateFeasibilityRecord{infeasibleRecord}); err == nil {
		t.Fatal("expected non-feasible candidate feasibility record carrying Preimage to fail")
	}
}
