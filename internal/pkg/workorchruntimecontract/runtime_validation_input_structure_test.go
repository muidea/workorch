package workorchruntimecontract

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/muidea/workorch/internal/pkg/common"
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
	if err := ValidateRuntimeInputStructureRecord(string(v.WorkspaceID), string(v.RunID), manifest, operation, record, txn); err != nil {
		t.Fatal(err)
	}
	delivery := operation.Clone()
	delivery.TargetRefs = []string{"delivery-dependency"}
	ordinary := record
	ordinary.InputStructure, ordinary.ReplayProof = nil, nil
	if _, required, err := RuntimeInputStructureConstraintForOperation(delivery, manifest.Operations[0]); err != nil || required {
		t.Fatal("ordinary delivery edit was treated as validation-input code", err)
	}
	if err := ValidateRuntimeInputStructureRecord(string(v.WorkspaceID), string(v.RunID), manifest, delivery, ordinary, txn); err != nil {
		t.Fatal("ordinary feasibility could not retain input-revision causality", err)
	}
	if ValidateRuntimeInputStructureRecord(string(v.WorkspaceID), string(v.RunID), manifest, delivery, record, txn) == nil {
		t.Fatal("input structure evidence was borrowed for a delivery dependency")
	}
	frozen := manifest.Clone()
	frozen.Operations[0].CandidateConstraints = nil
	original := record
	original.InputStructure = nil
	if err := ValidateRuntimeInputStructureRecord(string(v.WorkspaceID), string(v.RunID), frozen, operation, original, txn); err != nil {
		t.Fatal("changed already-frozen transaction", err)
	}
	if ValidateRuntimeInputStructureRecord(string(v.WorkspaceID), string(v.RunID), frozen, operation, record, txn) == nil {
		t.Fatal("undeclared fact became authority")
	}
	raw, _ := json.Marshal(record)
	var restored RuntimeCandidateFeasibilityRecord
	if err := json.Unmarshal(raw, &restored); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(record, restored) || ValidateRuntimeInputStructureRecord(string(v.WorkspaceID), string(v.RunID), manifest, operation, restored, txn) != nil {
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
	if ValidateRuntimeInputStructureRecord(string(v.WorkspaceID), string(v.RunID), manifest, operation, restored, txn) == nil {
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
	if err := ValidateRuntimeInputStructureRecord(string(v.WorkspaceID), string(v.RunID), manifest, operation, capRecord, txn); err != nil {
		t.Fatalf("capacity violation record rejected: %v", err)
	}

	downgraded := capRecord
	downgradedObs := *capRecord.Observation
	downgradedViolation := *capRecord.Observation.CandidateConstraintViolation
	downgradedViolation.ActualShape = RuntimeOperationCandidateActualShapeInputStructureInvalid
	downgradedObs.CandidateConstraintViolation = &downgradedViolation
	downgraded.Observation = &downgradedObs
	if ValidateRuntimeInputStructureRecord(string(v.WorkspaceID), string(v.RunID), manifest, operation, downgraded, txn) == nil {
		t.Fatal("capacity rejection downgraded to authorized_input_structure_invalid passed validation")
	}

	syntaxFact := capFact
	syntaxFact.Code = "native_check_source_invalid"
	upgraded := capRecord
	upgraded.InputStructure = &syntaxFact
	if ValidateRuntimeInputStructureRecord(string(v.WorkspaceID), string(v.RunID), manifest, operation, upgraded, txn) == nil {
		t.Fatal("syntax rejection paired with authorized_input_capacity_exceeded passed validation")
	}
}

func TestInputPreparationManifestAndStructureValidation(t *testing.T) {
	prep := &RuntimeValidationInputPreparation{
		RequirementHash:         "req-hash-prep",
		DefinitionRevision:      "def-rev-1",
		CoverageWorkItemID:      "cwi-prep",
		ValidationOwnerModuleID: RuntimeModuleShell,
		TargetOwnerModuleID:     RuntimeModuleFile,
		TargetRef:               "checks/cwi-prep/input.case",
		CheckAttestations: []RuntimeValidationCheckAttestationBinding{{
			RequiredCheckRef:       "check/unit",
			ObservationProtocolRef: "owner/check-json/v1",
			NativeCheckRef:         "NativeCheck_Prep",
			ExecutionStagesHash:    StableRuntimeValidationExecutionStagesHash([]RuntimeValidationExecutionStageIdentity{{ID: "stage-a", Scope: "package", RequireTests: true}}),
		}},
		MaxBytes: RuntimeValidationDiagnosticSourceMaxBytes,
	}
	if err := prep.Validate(); err != nil {
		t.Fatalf("valid InputPreparation rejected: %v", err)
	}
	badPrep := prep.Clone()
	badPrep.CheckAttestations = nil
	if badPrep.Validate() == nil {
		t.Fatal("InputPreparation without CheckAttestations accepted")
	}
	if !prep.TargetsInput([]string{prep.TargetRef}) || prep.TargetsInput([]string{"checks/other.case"}) {
		t.Fatal("TargetsInput mismatch")
	}

	post := RuntimeValidationInputReviewFile{
		TargetRef:   prep.TargetRef,
		Content:     "valid check content\n",
		ContentHash: RuntimeValidationInputContentHash("valid check content\n"),
	}
	proof := RuntimeOperationReplayProof{
		OwnerModuleID:           RuntimeModuleFile,
		OperationID:             "write-prep",
		TargetRefs:              []string{prep.TargetRef},
		BeforeHash:              "",
		AfterHash:               post.ContentHash,
		AdmissibilitySnapshotID: "file-catalog",
		AcquisitionBinding:      "file-acq",
	}
	if !prep.MatchesReplayProof(&proof) {
		t.Fatal("MatchesReplayProof rejected valid create proof")
	}
	overwriteProof := proof
	overwriteProof.BeforeHash = RuntimeValidationInputContentHash("existing content")
	if prep.MatchesReplayProof(&overwriteProof) {
		t.Fatal("MatchesReplayProof must reject non-empty BeforeHash overwrite proof")
	}

	txn := AuthorityTransaction{AuthoritySnapshotID: "auth-prep"}
	operation := RuntimeOperation{ID: "write-prep", Kind: StepKindFileWrite, TargetRefs: []string{prep.TargetRef}}
	req := RuntimeInputStructureRequestForPreparation("ws-prep", "run-prep", txn, "manifest-prep", operation, prep, proof, post)
	if err := req.Validate(); err != nil {
		t.Fatalf("preparation structure request rejected: %v", err)
	}
	overCapContent := "//" + strings.Repeat("c", RuntimeValidationDiagnosticSourceMaxBytes+128)
	overCapPost := RuntimeValidationInputReviewFile{TargetRef: prep.TargetRef, Content: overCapContent, ContentHash: RuntimeValidationInputContentHash(overCapContent)}
	overCapProof := proof
	overCapProof.AfterHash = overCapPost.ContentHash
	overCapReq := RuntimeInputStructureRequestForPreparation("ws-prep", "run-prep", txn, "manifest-prep", operation, prep, overCapProof, overCapPost)
	if err := overCapReq.Validate(); err != nil {
		t.Fatalf("oversized preparation postimage within transport limit rejected: %v", err)
	}
	tooLargeContent := "//" + strings.Repeat("d", RuntimeValidationInputStructureTransportMaxBytes+1)
	tooLargePost := RuntimeValidationInputReviewFile{TargetRef: prep.TargetRef, Content: tooLargeContent, ContentHash: RuntimeValidationInputContentHash(tooLargeContent)}
	tooLargeProof := proof
	tooLargeProof.AfterHash = tooLargePost.ContentHash
	if RuntimeInputStructureRequestForPreparation("ws-prep", "run-prep", txn, "manifest-prep", operation, prep, tooLargeProof, tooLargePost).Validate() == nil {
		t.Fatal("postimage exceeding RuntimeValidationInputStructureTransportMaxBytes should fail Validate()")
	}
	rev, _ := inputRevisionFixture(t)
	both := req
	both.Revision = rev
	if both.Validate() == nil {
		t.Fatal("request with both Revision and Preparation accepted")
	}

	fact := RuntimeValidationInputStructureObservation{
		OwnerModuleID: RuntimeModuleShell,
		RequestHash:   req.Hash(),
		Proof:         proof,
		Postimage:     post,
	}
	if err := fact.ValidateForRequest(req); err != nil {
		t.Fatalf("observation ValidateForRequest failed: %v", err)
	}

	// BuildRuntimeCandidateContractManifest attaches InputPreparation and structure
	// constraint for prospective StepKindFileWrite / patch/apply:file_write.
	fileCatalog := RuntimeOperationAdmissibility{
		PrerequisiteID:     "file-cat",
		OwnerModuleID:      RuntimeModuleFile,
		ObservedRevision:   "tree-1",
		AcquisitionBinding: "file-acq",
		OperationKinds:     []string{StepKindFileWrite, RuntimeBlockKindPatchApply},
		SelectorRefs:       []string{"file/workspace-relative-new-target"},
		ConstraintRefs:     []string{"file/single-target"},
		OperationVariants: []RuntimeOperationAdmissibilityVariant{
			{Kind: StepKindFileWrite, AllowedTargetPolicies: []RuntimeOperationTargetPolicy{RuntimeOperationTargetPolicyProspectiveOwnerTarget}, SelectorRefs: []string{"file/workspace-relative-new-target"}, ConstraintRefs: []string{"file/single-target"}},
			{Kind: RuntimeBlockKindPatchApply, VariantID: "file_write", AllowedTargetPolicies: []RuntimeOperationTargetPolicy{RuntimeOperationTargetPolicyProspectiveOwnerTarget}, SelectorRefs: []string{"file/workspace-relative-new-target"}, ConstraintRefs: []string{"file/single-target"}},
		},
	}
	fileCatalog.SnapshotID = StableRuntimeOperationAdmissibilitySnapshotID(fileCatalog)
	shellCatalog := RuntimeOperationAdmissibility{
		PrerequisiteID: "shell-cat",
		OwnerModuleID:  RuntimeModuleShell,
		OperationKinds: []string{RuntimeBlockKindManagedValidationSession},
		ValidationSurfaces: []RuntimeValidationSurface{{
			ID: "recipe-1", OwnerModuleID: RuntimeModuleShell, OperationKind: RuntimeBlockKindManagedValidationSession,
			Readiness: RuntimeValidationSurfacePrerequisiteRequired, InputTargetOwnerModuleID: RuntimeModuleFile,
			ProofRequirementPreparations: []RuntimeValidationProofPreparation{{
				RequirementHash:    prep.RequirementHash,
				DefinitionRevision: prep.DefinitionRevision,
				CoverageWorkItemID: prep.CoverageWorkItemID,
				DeclarationRef:     "definition/dodItem/prep",
				ValidationRecipeID: "recipe-1",
				TargetRef:          prep.TargetRef,
				CheckAttestations:  prep.CheckAttestations,
			}},
		}},
	}
	decision := RuntimeDecision{
		State: ConvergenceStateNeedStateChange,
		AuthoritySnapshot: AuthoritySnapshot{
			ID: "auth-prep", DefinitionRevision: prep.DefinitionRevision,
		},
		Focus: CoverageFocus{
			ID:                       "focus-prep",
			CoverageWorkItemIDs:      []common.CoverageWorkItemID{prep.CoverageWorkItemID},
			RequiredEvidenceKinds:    []string{EvidenceKindStateChange},
			TargetSelectorRef:        "file/workspace-relative-new-target",
			TargetSelectorOwnerRef:   RuntimeModuleFile,
			TargetSelectorSubjectRef: "workspace_deliverable",
			ProspectiveTargetRefs:    []string{prep.TargetRef},
			CoverageEvidenceBindings: []CoverageEvidenceBinding{{
				ID: "bind-prep", CoverageWorkItemID: prep.CoverageWorkItemID, FocusID: "focus-prep", DefinitionRevision: prep.DefinitionRevision,
				DeclarationRef:    "definition/dodItem/prep",
				TargetSelectorRef: "file/workspace-relative-new-target", TargetSelectorOwnerRef: RuntimeModuleFile, TargetSelectorSubjectRef: "workspace_deliverable",
				ProspectiveTargetRefs: []string{prep.TargetRef},
				Proofs: []CoverageEvidenceProof{{
					EvidenceKind:          EvidenceKindStateChange,
					RequiredEffectScopes:  []RuntimeEffectScope{RuntimeEffectWorkspaceDurable},
					AllowedOperationKinds: []string{StepKindFileWrite},
				}},
			}},
		},
		RequiredOutput: RequiredOutputContract{
			CoverageWorkItemIDs:   []common.CoverageWorkItemID{prep.CoverageWorkItemID},
			AcceptedKinds:         []string{StepKindFileWrite},
			RequiredEvidenceKinds: []string{EvidenceKindStateChange},
			RequiredEffectScopes:  []RuntimeEffectScope{RuntimeEffectWorkspaceDurable},
			AcceptedEffectScopes:  []RuntimeEffectScope{RuntimeEffectWorkspaceDurable},
		},
	}
	decision.Focus.CoverageEvidenceBindings[0].Hash = StableCoverageEvidenceBindingHash(decision.Focus.CoverageEvidenceBindings[0])
	manifest, err := BuildRuntimeCandidateContractManifest(decision, RuntimeCandidateManifestOwnerFacts{
		OperationAdmissibilities: []RuntimeOperationAdmissibility{fileCatalog, shellCatalog},
	})
	if err != nil {
		t.Fatalf("BuildRuntimeCandidateContractManifest: %v", err)
	}
	if err := ValidateRuntimeCandidateContractManifestRawCanonical(manifest); err != nil {
		t.Fatalf("manifest raw canonical check failed: %v", err)
	}

	writeOpManifest, ok := runtimeCandidatePayloadOperationManifest(manifest, StepKindFileWrite)
	if !ok || writeOpManifest.InputPreparation == nil {
		t.Fatalf("StepKindFileWrite manifest missing InputPreparation: %+v", writeOpManifest)
	}
	c, reqd, err := RuntimeInputStructureConstraintForOperation(operation, writeOpManifest)
	if err != nil || !reqd || c.ParameterName != "content" {
		t.Fatalf("StepKindFileWrite structure constraint missing: c=%+v reqd=%t err=%v", c, reqd, err)
	}

	// Unrelated ordinary target does NOT trigger structure probe.
	otherOp := RuntimeOperation{ID: "write-other", Kind: StepKindFileWrite, TargetRefs: []string{"pkg/other.go"}}
	if _, otherReqd, err := RuntimeInputStructureConstraintForOperation(otherOp, writeOpManifest); err != nil || otherReqd {
		t.Fatalf("unrelated file/write triggered structure probe: reqd=%t err=%v", otherReqd, err)
	}

	record := RuntimeCandidateFeasibilityRecord{
		OperationID: "write-prep", AdmissibilitySnapshotID: "file-catalog", AcquisitionBinding: "file-acq",
		CandidateManifestHash: manifest.Hash,
		Observation:           &RuntimeOwnerFeasibilityObservation{Outcome: RuntimeOwnerFeasibilityFeasible},
		ReplayProof:           &proof,
		InputStructure:        &fact,
	}
	reqForManifest := RuntimeInputStructureRequestForPreparation("ws-prep", "run-prep", txn, manifest.Hash, operation, prep, proof, post)
	fact.RequestHash = reqForManifest.Hash()
	record.InputStructure = &fact
	if err := ValidateRuntimeInputStructureRecord("ws-prep", "run-prep", manifest, operation, record, txn); err != nil {
		t.Fatalf("ValidateRuntimeInputStructureRecord(InputPreparation) failed: %v", err)
	}
	tampered := record
	tampered.InputStructure = nil
	if ValidateRuntimeInputStructureRecord("ws-prep", "run-prep", manifest, operation, tampered, txn) == nil {
		t.Fatal("missing InputStructure passed for InputPreparation")
	}
	frozen := manifest.Clone()
	for i := range frozen.Operations {
		frozen.Operations[i].CandidateConstraints = nil
	}
	if err := ValidateRuntimeInputStructureRecord("ws-prep", "run-prep", frozen, operation, tampered, txn); err != nil {
		t.Fatalf("frozen undeclared manifest broke: %v", err)
	}
}

func TestInputPreparationScopingAndWorkingBinding(t *testing.T) {
	targetRef := "checks/shared_validation_test.go"
	fileCatalog := RuntimeOperationAdmissibility{
		PrerequisiteID: "file-cat", OwnerModuleID: RuntimeModuleFile, ObservedRevision: "tree-1", AcquisitionBinding: "file-acq",
		OperationKinds: []string{StepKindFileWrite},
		SelectorRefs:   []string{"file/workspace-relative-new-target"}, ConstraintRefs: []string{"file/single-target"},
		OperationVariants: []RuntimeOperationAdmissibilityVariant{{
			Kind: StepKindFileWrite, AllowedTargetPolicies: []RuntimeOperationTargetPolicy{RuntimeOperationTargetPolicyProspectiveOwnerTarget},
			SelectorRefs: []string{"file/workspace-relative-new-target"}, ConstraintRefs: []string{"file/single-target"},
		}},
	}
	fileCatalog.SnapshotID = StableRuntimeOperationAdmissibilitySnapshotID(fileCatalog)
	stageHash := StableRuntimeValidationExecutionStagesHash([]RuntimeValidationExecutionStageIdentity{{ID: "stage-a", Scope: "package", RequireTests: true}})
	prep1 := RuntimeValidationProofPreparation{
		RequirementHash: RuntimeValidationProofRequirementHashPrefix + "cwi-1", DefinitionRevision: "def-1", CoverageWorkItemID: "cwi-1",
		DeclarationRef: "definition/dodItem/1", ValidationRecipeID: "recipe-1", TargetRef: targetRef,
		CheckAttestations: []RuntimeValidationCheckAttestationBinding{{
			RequiredCheckRef: "check/1", ObservationProtocolRef: "owner/v1", NativeCheckRef: "NativeCheck_One", ExecutionStagesHash: stageHash,
		}},
	}
	prep2 := RuntimeValidationProofPreparation{
		RequirementHash: RuntimeValidationProofRequirementHashPrefix + "cwi-2", DefinitionRevision: "def-1", CoverageWorkItemID: "cwi-2",
		DeclarationRef: "definition/dodItem/2", ValidationRecipeID: "recipe-1", TargetRef: targetRef,
		CheckAttestations: []RuntimeValidationCheckAttestationBinding{{
			RequiredCheckRef: "check/2", ObservationProtocolRef: "owner/v1", NativeCheckRef: "NativeCheck_Two", ExecutionStagesHash: stageHash,
		}},
	}
	shellCatalog := RuntimeOperationAdmissibility{
		PrerequisiteID: "shell-cat", OwnerModuleID: RuntimeModuleShell,
		OperationKinds: []string{RuntimeBlockKindManagedValidationSession},
		ValidationSurfaces: []RuntimeValidationSurface{{
			ID: "recipe-1", OwnerModuleID: RuntimeModuleShell, OperationKind: RuntimeBlockKindManagedValidationSession,
			Readiness: RuntimeValidationSurfacePrerequisiteRequired, InputTargetOwnerModuleID: RuntimeModuleFile,
			ProofRequirementPreparations: []RuntimeValidationProofPreparation{prep1, prep2},
		}},
	}
	shellCatalog.SnapshotID = StableRuntimeOperationAdmissibilitySnapshotID(shellCatalog)

	decisionFor := func(cwi common.CoverageWorkItemID, defRev string) RuntimeDecision {
		reqFact := RuntimeOwnerFactRequirement{
			OwnerModuleID: RuntimeModuleShell, FactKind: RuntimeOwnerFactSelectableValidationSurface,
			OperationKind: RuntimeBlockKindManagedValidationSession, ValidationProofRequirementHash: RuntimeValidationProofRequirementHashPrefix + string(cwi),
		}
		d := RuntimeDecision{
			State:             ConvergenceStateNeedStateChange,
			AuthoritySnapshot: AuthoritySnapshot{ID: "auth", DefinitionRevision: defRev},
			Focus: CoverageFocus{
				ID: "focus-" + string(cwi), CoverageWorkItemIDs: []common.CoverageWorkItemID{cwi},
				RequiredEvidenceKinds: []string{EvidenceKindStateChange},
				TargetSelectorRef:     "file/workspace-relative-new-target", TargetSelectorOwnerRef: RuntimeModuleFile, TargetSelectorSubjectRef: "workspace_deliverable",
				ProspectiveTargetRefs: []string{targetRef},
				RequiredOwnerFacts:    []RuntimeOwnerFactRequirement{reqFact},
				OwnerFactConvergences: []RuntimeOwnerFactConvergence{{
					Requirement: reqFact, MissingTrigger: RuntimeOwnerFactMissingTrigger,
					ProspectiveSatisfactionContractRef: "shell/selectable-validation-surface/prospective-workspace-manifest/v1",
					AcquisitionOwnerModuleID:           RuntimeModuleFile, AcquisitionOperationKind: StepKindFileWrite,
					AcquisitionTargetPolicy: RuntimeOperationTargetPolicyProspectiveOwnerTarget, AcquisitionTargetSelectorRef: "file/workspace-relative-new-target",
					TargetSelectorRef: "file/workspace_deliverable", TargetSelectorOwnerRef: "test-profile", TargetSelectorSubjectRef: "validation_preparation",
					ReobserveOwnerModuleID: RuntimeModuleShell, ReobserveFactKind: RuntimeOwnerFactSelectableValidationSurface, MaxAcquisitionAttempts: 1,
				}},
				CoverageEvidenceBindings: []CoverageEvidenceBinding{{
					ID: "bind-" + string(cwi), CoverageWorkItemID: cwi, FocusID: "focus-" + string(cwi), DefinitionRevision: defRev,
					DeclarationRef:    "definition/dodItem/" + string(cwi),
					TargetSelectorRef: "file/workspace-relative-new-target", TargetSelectorOwnerRef: RuntimeModuleFile, TargetSelectorSubjectRef: "workspace_deliverable",
					ProspectiveTargetRefs: []string{targetRef},
					Proofs: []CoverageEvidenceProof{{
						EvidenceKind: EvidenceKindStateChange, RequiredEffectScopes: []RuntimeEffectScope{RuntimeEffectWorkspaceDurable}, AllowedOperationKinds: []string{StepKindFileWrite},
					}},
				}},
			},
			RequiredOutput: RequiredOutputContract{
				CoverageWorkItemIDs: []common.CoverageWorkItemID{cwi}, AcceptedKinds: []string{StepKindFileWrite},
				RequiredEvidenceKinds: []string{EvidenceKindStateChange},
				RequiredEffectScopes:  []RuntimeEffectScope{RuntimeEffectWorkspaceDurable}, AcceptedEffectScopes: []RuntimeEffectScope{RuntimeEffectWorkspaceDurable},
			},
		}
		d.Focus.CoverageEvidenceBindings[0].Hash = StableCoverageEvidenceBindingHash(d.Focus.CoverageEvidenceBindings[0])
		return d
	}

	ownerFacts := RuntimeCandidateManifestOwnerFacts{OperationAdmissibilities: []RuntimeOperationAdmissibility{fileCatalog, shellCatalog}}
	m1, err := BuildRuntimeCandidateContractManifest(decisionFor("cwi-1", "def-1"), ownerFacts)
	if err != nil {
		t.Fatal(err)
	}
	op1, ok := runtimeCandidatePayloadOperationManifest(m1, StepKindFileWrite)
	if !ok || op1.InputPreparation == nil || op1.InputPreparation.CoverageWorkItemID != "cwi-1" || op1.InputPreparation.RequirementHash != RuntimeValidationProofRequirementHashPrefix+"cwi-1" {
		t.Fatalf("multi-CWI shared target did not bind exact cwi-1 InputPreparation: %+v", op1.InputPreparation)
	}

	mForeign, err := BuildRuntimeCandidateContractManifest(decisionFor("cwi-3", "def-1"), ownerFacts)
	if err != nil {
		t.Fatal(err)
	}
	if opForeign, ok := runtimeCandidatePayloadOperationManifest(mForeign, StepKindFileWrite); !ok || opForeign.InputPreparation != nil {
		t.Fatalf("foreign CWI unexpectedly bound another CWI's InputPreparation: %+v", opForeign.InputPreparation)
	}

	mStaleDef, err := BuildRuntimeCandidateContractManifest(decisionFor("cwi-1", "def-2"), ownerFacts)
	if err != nil {
		t.Fatal(err)
	}
	if opStale, ok := runtimeCandidatePayloadOperationManifest(mStaleDef, StepKindFileWrite); !ok || opStale.InputPreparation != nil {
		t.Fatalf("stale DefinitionRevision unexpectedly bound InputPreparation: %+v", opStale.InputPreparation)
	}

	ledger, _ := implementationWorkLedgerFixture(t)
	workingBinding := RuntimeImplementationWorkingBinding{
		IntentBinding:      ledger.Rounds[0].WorkingBinding.IntentBinding.Clone(),
		OwnerCatalog:       fileCatalog,
		CatalogObservation: RuntimePrerequisiteObservation{ObservationID: "work-catalog-observation"},
		Proposals: []RuntimeSemanticProofProposal{{
			OperationKind: StepKindFileWrite,
			Target: RuntimeOperationTargetAuthorization{
				Policy: RuntimeOperationTargetPolicyProspectiveOwnerTarget, ProspectiveTargetRefs: []string{targetRef},
			},
		}},
	}
	workingBinding.Hash = StableRuntimeImplementationWorkingBindingHash(workingBinding)
	dWork := decisionFor("cwi-1", "def-1")
	dWork.RequiredOutput.CoverageWorkItemIDs = nil
	dWork.RequiredOutput.ImplementationWorkBindingHash = workingBinding.Hash
	dWork.RequiredOutput.RequiredOperationSequence = []RuntimeRequiredOperationVariant{{RequirementID: "req-op-1", Kind: StepKindFileWrite}}
	mWork, err := BuildRuntimeCandidateContractManifest(dWork, RuntimeCandidateManifestOwnerFacts{
		OperationAdmissibilities:     []RuntimeOperationAdmissibility{fileCatalog, shellCatalog},
		ImplementationWorkingBinding: &workingBinding,
	})
	if err != nil {
		t.Fatalf("BuildRuntimeCandidateContractManifest(workingBinding): %v", err)
	}
	opWork, ok := runtimeCandidatePayloadOperationManifest(mWork, StepKindFileWrite)
	if !ok || opWork.InputPreparation == nil || opWork.InputPreparation.CoverageWorkItemID != "cwi-1" {
		t.Fatalf("ordinary ImplementationWorkingBinding lost InputPreparation: %+v", opWork.InputPreparation)
	}
}
