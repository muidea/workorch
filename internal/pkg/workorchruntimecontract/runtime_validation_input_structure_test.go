package workorchruntimecontract

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestInputStructureExactSourceReplayAndAdmission(t *testing.T) {
	v, _ := inputRevisionFixture(t)
	f := v.InputFiles()[0]
	post := RuntimeValidationInputReviewFile{TargetRef: f.TargetRef, Content: "changed actual input", ContentHash: RuntimeValidationInputContentHash("changed actual input")}
	proof := RuntimeOperationReplayProof{OwnerModuleID: v.OwnerModuleID, OperationID: "edit", TargetRefs: []string{f.TargetRef}, BeforeHash: f.ContentHash, AfterHash: post.ContentHash, AdmissibilitySnapshotID: "catalog", AcquisitionBinding: "acquisition"}
	operation := RuntimeOperation{ID: "edit", Kind: StepKindFileEdit, TargetRefs: []string{f.TargetRef}}
	txn := AuthorityTransaction{AuthoritySnapshotID: "authority"}
	request := RuntimeInputStructureRequest(string(v.WorkspaceID), string(v.RunID), txn, "manifest", operation, v, proof, post)
	fact := RuntimeValidationInputStructureObservation{OwnerModuleID: RuntimeModuleShell, RequestHash: request.Hash(), Proof: proof, Postimage: post}
	if err := fact.ValidateForRequest(request); err != nil {
		t.Fatal(err)
	}
	contract, _ := RuntimeOperationContractForKind(operation.Kind)
	manifest := RuntimeCandidateContractManifest{Hash: "manifest", Operations: []RuntimeCandidateOperationManifest{{Kind: operation.Kind, OwnerModuleID: RuntimeModuleFile, InputRevision: v, Parameters: contract.Parameters, CandidateConstraints: []RuntimeOperationCandidateConstraint{RuntimeInputStructureConstraint("newText")}}}}
	record := RuntimeCandidateFeasibilityRecord{OperationID: "edit", AdmissibilitySnapshotID: "catalog", AcquisitionBinding: "acquisition", CandidateManifestHash: "manifest", Observation: &RuntimeOwnerFeasibilityObservation{Outcome: RuntimeOwnerFeasibilityFeasible}, ReplayProof: &proof, InputStructure: &fact}
	if err := ValidateRuntimeInputStructureRecord(manifest, operation, record, txn); err != nil {
		t.Fatal(err)
	}
	delivery := operation.Clone()
	delivery.TargetRefs = []string{"delivery-dependency"}
	ordinary := record
	ordinary.InputStructure, ordinary.ReplayProof = nil, nil
	if _, required, err := RuntimeInputStructureConstraintForOperation(delivery, manifest.Operations[0]); err != nil || required {
		t.Fatal("ordinary delivery edit was treated as validation-input code", err)
	}
	if err := ValidateRuntimeInputStructureRecord(manifest, delivery, ordinary, txn); err != nil {
		t.Fatal("ordinary feasibility could not retain input-revision causality", err)
	}
	if ValidateRuntimeInputStructureRecord(manifest, delivery, record, txn) == nil {
		t.Fatal("input structure evidence was borrowed for a delivery dependency")
	}
	frozen := manifest.Clone()
	frozen.Operations[0].CandidateConstraints = nil
	original := record
	original.InputStructure = nil
	if err := ValidateRuntimeInputStructureRecord(frozen, operation, original, txn); err != nil {
		t.Fatal("changed already-frozen transaction", err)
	}
	if ValidateRuntimeInputStructureRecord(frozen, operation, record, txn) == nil {
		t.Fatal("undeclared fact became authority")
	}
	raw, _ := json.Marshal(record)
	var restored RuntimeCandidateFeasibilityRecord
	if err := json.Unmarshal(raw, &restored); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(record, restored) || ValidateRuntimeInputStructureRecord(manifest, operation, restored, txn) != nil {
		t.Fatal("fresh load lost exact join")
	}
	for name, mutate := range map[string]func(*RuntimeValidationInputStructureRequest){
		"workspace":   func(r *RuntimeValidationInputStructureRequest) { r.WorkspaceID = "other" },
		"run":         func(r *RuntimeValidationInputStructureRequest) { r.RunID = "other" },
		"manifest":    func(r *RuntimeValidationInputStructureRequest) { r.CandidateManifestHash = "other" },
		"transaction": func(r *RuntimeValidationInputStructureRequest) { r.Transaction.AuthoritySnapshotID = "other" },
		"preimage":    func(r *RuntimeValidationInputStructureRequest) { r.Proof.BeforeHash = "stale" },
		"postimage":   func(r *RuntimeValidationInputStructureRequest) { r.Postimage.Content += "\n" },
		"target":      func(r *RuntimeValidationInputStructureRequest) { r.Operation.TargetRefs = []string{"other"} },
	} {
		t.Run(name, func(t *testing.T) {
			r := RuntimeInputStructureRequest(request.WorkspaceID, request.RunID, txn, "manifest", operation, v, proof, post)
			mutate(&r)
			if fact.ValidateForRequest(r) == nil {
				t.Fatal("stale/foreign facts accepted")
			}
		})
	}
	restored.InputStructure = nil
	if ValidateRuntimeInputStructureRecord(manifest, operation, restored, txn) == nil {
		t.Fatal("missing observation became feasible")
	}
	copied := cloneRuntimeCandidateFeasibilities([]RuntimeCandidateFeasibilityRecord{record})
	copied[0].InputStructure.Proof.TargetRefs[0] = "changed"
	if record.InputStructure.Proof.TargetRefs[0] != f.TargetRef {
		t.Fatal("clone aliases original fact")
	}
}

func TestInputStructureCapacityActualShapeAndValidation(t *testing.T) {
	if got := RuntimeInputStructureViolationActualShape("validation_input_review_capacity_exceeded"); got != RuntimeOperationCandidateActualShapeInputCapacityExceeded {
		t.Fatalf("capacity violation mapped to %q, want %q", got, RuntimeOperationCandidateActualShapeInputCapacityExceeded)
	}
	if got := RuntimeInputStructureViolationActualShape("native_check_source_invalid"); got != RuntimeOperationCandidateActualShapeInputStructureInvalid {
		t.Fatalf("syntax violation mapped to %q, want %q", got, RuntimeOperationCandidateActualShapeInputStructureInvalid)
	}

	constraint := RuntimeInputStructureConstraint("newText")
	capViolation := RuntimeOperationCandidateConstraintViolation{
		ConstraintRef:    constraint.Ref,
		ParameterName:    constraint.ParameterName,
		RequiredShape:    constraint.RequiredShape,
		ActualShape:      RuntimeOperationCandidateActualShapeInputCapacityExceeded,
		TargetRef:        "input_test.go",
		ObservedRevision: "rev-1",
	}
	if err := capViolation.Validate(); err != nil {
		t.Fatalf("input_structure capacity violation rejected: %v", err)
	}
	wrongRequired := capViolation
	wrongRequired.RequiredShape = RuntimeOperationCandidateRequiredShapeTextReplaceApplicableToObservedTarget
	if wrongRequired.Validate() == nil {
		t.Fatal("authorized_input_capacity_exceeded accepted for text_replace constraint")
	}

	witness := RuntimeCandidateCorrectionWitness{
		Dimension:        RuntimeCandidateCorrectionWitnessOwnerConstraint,
		OperationKind:    StepKindFileEdit,
		Path:             "$.operations[0].parameters[name=newText]",
		ConstraintRef:    constraint.Ref,
		RejectedValue:    string(RuntimeOperationCandidateActualShapeInputCapacityExceeded),
		AlternativeValue: string(constraint.RequiredShape),
	}
	if err := witness.Validate(); err != nil {
		t.Fatalf("owner-constraint witness rejected authorized_input_capacity_exceeded: %v", err)
	}

	v, _ := inputRevisionFixture(t)
	f := v.InputFiles()[0]
	post := RuntimeValidationInputReviewFile{TargetRef: f.TargetRef, Content: "oversized replacement", ContentHash: RuntimeValidationInputContentHash("oversized replacement")}
	proof := RuntimeOperationReplayProof{OwnerModuleID: v.OwnerModuleID, OperationID: "edit", TargetRefs: []string{f.TargetRef}, BeforeHash: f.ContentHash, AfterHash: post.ContentHash, AdmissibilitySnapshotID: "catalog", AcquisitionBinding: "acquisition"}
	operation := RuntimeOperation{ID: "edit", Kind: StepKindFileEdit, TargetRefs: []string{f.TargetRef}}
	txn := AuthorityTransaction{AuthoritySnapshotID: "authority"}
	request := RuntimeInputStructureRequest(string(v.WorkspaceID), string(v.RunID), txn, "manifest", operation, v, proof, post)
	contract, _ := RuntimeOperationContractForKind(operation.Kind)
	manifest := RuntimeCandidateContractManifest{
		Hash: "manifest",
		Operations: []RuntimeCandidateOperationManifest{{
			Kind: operation.Kind, OwnerModuleID: RuntimeModuleFile, InputRevision: v, Parameters: contract.Parameters,
			CandidateConstraints: []RuntimeOperationCandidateConstraint{constraint},
		}},
	}

	capFact := RuntimeValidationInputStructureObservation{
		OwnerModuleID: RuntimeModuleShell,
		RequestHash:   request.Hash(),
		Proof:         proof,
		Postimage:     post,
		Code:          "validation_input_review_capacity_exceeded",
		TargetRefs:    []string{f.TargetRef},
	}
	capRecord := RuntimeCandidateFeasibilityRecord{
		OperationID: "edit", AdmissibilitySnapshotID: "catalog", AcquisitionBinding: "acquisition", CandidateManifestHash: "manifest",
		Observation: &RuntimeOwnerFeasibilityObservation{
			Outcome: RuntimeOwnerFeasibilityCandidateConstraintViolated,
			CandidateConstraintViolation: &RuntimeOperationCandidateConstraintViolation{
				ConstraintRef: constraint.Ref, ParameterName: constraint.ParameterName, RequiredShape: constraint.RequiredShape,
				ActualShape: RuntimeOperationCandidateActualShapeInputCapacityExceeded, TargetRef: f.TargetRef, ObservedRevision: "rev-1",
			},
		},
		InputStructure: &capFact,
	}
	if err := ValidateRuntimeInputStructureRecord(manifest, operation, capRecord, txn); err != nil {
		t.Fatalf("capacity violation record rejected: %v", err)
	}

	downgraded := capRecord
	downgradedObs := *capRecord.Observation
	downgradedViolation := *capRecord.Observation.CandidateConstraintViolation
	downgradedViolation.ActualShape = RuntimeOperationCandidateActualShapeInputStructureInvalid
	downgradedObs.CandidateConstraintViolation = &downgradedViolation
	downgraded.Observation = &downgradedObs
	if ValidateRuntimeInputStructureRecord(manifest, operation, downgraded, txn) == nil {
		t.Fatal("capacity rejection downgraded to authorized_input_structure_invalid passed validation")
	}

	syntaxFact := capFact
	syntaxFact.Code = "native_check_source_invalid"
	upgraded := capRecord
	upgraded.InputStructure = &syntaxFact
	if ValidateRuntimeInputStructureRecord(manifest, operation, upgraded, txn) == nil {
		t.Fatal("syntax rejection paired with authorized_input_capacity_exceeded passed validation")
	}
}
