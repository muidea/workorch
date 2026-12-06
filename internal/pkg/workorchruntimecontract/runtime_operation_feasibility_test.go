package workorchruntimecontract

import (
	"errors"
	"strings"
	"testing"
)

func mustRuntimeOperationAuthorizationIdentity(t *testing.T, kind string) RuntimeCandidateOperationManifest {
	t.Helper()
	descriptor, ok := RuntimeOperationDescriptorForKind(kind)
	if !ok {
		t.Fatalf("runtime operation authorization identity has unknown kind %q", kind)
	}
	return RuntimeCandidateOperationManifest{
		Kind: descriptor.Kind, OwnerModuleID: descriptor.OwnerModuleID,
		OperationContractRevision: RuntimeOperationContractRevision(),
		Target: RuntimeOperationTargetAuthorization{
			Policy:            RuntimeOperationTargetPolicyExistingOwnerScope,
			OwnerSelectorRefs: []string{"test/owner-feasibility"},
		},
	}.Normalized()
}

func TestValidateRuntimeOperationFeasibilityRequestRequiresSealedIdentity(t *testing.T) {
	inventory, err := NewRuntimeOperationAdmissibility(
		"admissibility-file", RuntimeModuleFile, []string{StepKindFileEdit}, []string{"target.txt"}, nil, nil, "revision-v2",
	)
	if err != nil {
		t.Fatal(err)
	}
	authorization := mustRuntimeOperationAuthorizationIdentity(t, StepKindFileEdit)
	oldText, newText := "old", "new"
	base := RuntimeOperationFeasibilityRequest{
		WorkspaceID: "ws-v2", RunID: "run-v2", Transaction: AuthorityTransaction{AuthoritySnapshotID: "snapshot-v2"},
		WorkspaceDeliverableDirectory: t.TempDir(), Admissibility: inventory,
		CandidateManifestHash: "manifest-n5", OperationAuthorization: authorization,
		Operation: RuntimeOperation{ID: "edit-1", Kind: StepKindFileEdit, TargetRefs: []string{"target.txt"}, Parameters: []OperationParameter{
			{Name: "oldText", String: &oldText}, {Name: "newText", String: &newText},
		}},
	}
	if err := ValidateRuntimeOperationFeasibilityRequest(base, RuntimeModuleFile); err != nil {
		t.Fatalf("valid sealed feasibility command rejected: %v", err)
	}

	missingHash := base
	missingHash.CandidateManifestHash = ""
	if err := ValidateRuntimeOperationFeasibilityRequest(missingHash, RuntimeModuleFile); err == nil || !strings.Contains(err.Error(), "manifest hash") {
		t.Fatalf("missing manifest hash error = %v", err)
	}

	missingAuth := base
	missingAuth.OperationAuthorization = RuntimeCandidateOperationManifest{}
	if err := ValidateRuntimeOperationFeasibilityRequest(missingAuth, RuntimeModuleFile); err == nil || !strings.Contains(err.Error(), "operation authorization") {
		t.Fatalf("missing authorization error = %v", err)
	}
	missingTargetAuthorization := base
	missingTargetAuthorization.OperationAuthorization.Target = RuntimeOperationTargetAuthorization{}
	if err := ValidateRuntimeOperationFeasibilityRequest(missingTargetAuthorization, RuntimeModuleFile); err == nil || !strings.Contains(err.Error(), "target authorization") {
		t.Fatalf("missing target authorization error = %v", err)
	}

	wrongOwner := base
	if err := ValidateRuntimeOperationFeasibilityRequest(wrongOwner, RuntimeModuleShell); err == nil {
		t.Fatal("wrong owner receiver accepted sealed file command")
	}
}

func TestValidateRuntimeOperationFeasibilityRequestUsesSealedTargetAuthorization(t *testing.T) {
	exactInventory, err := NewRuntimeOperationAdmissibility(
		"admissibility-file-exact", RuntimeModuleFile, []string{StepKindFileEdit},
		[]string{"go.mod", "main.go", "semantic_test.go"}, nil, nil, "revision-exact",
	)
	if err != nil {
		t.Fatal(err)
	}
	exactAuthorization := mustRuntimeOperationAuthorizationIdentity(t, StepKindFileEdit)
	exactAuthorization.RequireTargetRefs = true
	exactAuthorization.Target = RuntimeOperationTargetAuthorization{
		Policy:          RuntimeOperationTargetPolicyExactTarget,
		ExactTargetRefs: []string{"go.mod", "main.go", "semantic_test.go"},
	}
	request := RuntimeOperationFeasibilityRequest{
		WorkspaceID: "ws-target-auth", RunID: "run-target-auth",
		Transaction:                   AuthorityTransaction{AuthoritySnapshotID: "snapshot-target-auth"},
		WorkspaceDeliverableDirectory: t.TempDir(),
		Operation: RuntimeOperation{
			ID: "edit-main", Kind: StepKindFileEdit, TargetRefs: []string{"main.go"},
		},
		Admissibility: exactInventory, CandidateManifestHash: "manifest-target-auth", OperationAuthorization: exactAuthorization,
	}
	if err := ValidateRuntimeOperationFeasibilityRequest(request, RuntimeModuleFile); err != nil {
		t.Fatalf("exact multi-target authorization rejected legal singleton subset: %v", err)
	}

	outside := request
	outside.Operation.TargetRefs = []string{"outside.go"}
	err = ValidateRuntimeOperationFeasibilityRequest(outside, RuntimeModuleFile)
	var outsideFinding *RuntimeOperationTargetAuthorizationError
	if !errors.As(err, &outsideFinding) || outsideFinding.Actual != "outside.go" {
		t.Fatalf("outside feasibility target finding=%+v err=%v", outsideFinding, err)
	}

	empty := request
	empty.Operation.TargetRefs = nil
	err = ValidateRuntimeOperationFeasibilityRequest(empty, RuntimeModuleFile)
	var emptyFinding *RuntimeOperationTargetAuthorizationError
	if !errors.As(err, &emptyFinding) || emptyFinding.Actual != "missing_targetRefs" {
		t.Fatalf("empty feasibility target finding=%+v err=%v", emptyFinding, err)
	}

	prospectiveInventory, err := NewRuntimeOperationAdmissibility(
		"admissibility-file-prospective", RuntimeModuleFile, []string{StepKindFileWrite},
		nil, []string{"workspace-relative-create"}, []string{"workspace-relative-path"}, "revision-prospective",
	)
	if err != nil {
		t.Fatal(err)
	}
	prospectiveAuthorization := mustRuntimeOperationAuthorizationIdentity(t, StepKindFileWrite)
	prospectiveAuthorization.RequireTargetRefs = true
	prospectiveAuthorization.Target = RuntimeOperationTargetAuthorization{
		Policy:            RuntimeOperationTargetPolicyProspectiveOwnerTarget,
		OwnerSelectorRefs: []string{"workspace-relative-create"}, ProspectiveConstraintRefs: []string{"workspace-relative-path"},
		ProspectiveTargetRefs: []string{"main.go", "semantic_test.go"},
	}
	prospective := request
	prospective.Operation = RuntimeOperation{ID: "write-main", Kind: StepKindFileWrite, TargetRefs: []string{"main.go"}}
	prospective.Admissibility = prospectiveInventory
	prospective.OperationAuthorization = prospectiveAuthorization
	if err := ValidateRuntimeOperationFeasibilityRequest(prospective, RuntimeModuleFile); err != nil {
		t.Fatalf("prospective singleton feasibility target rejected: %v", err)
	}
	prospective.Operation.TargetRefs = []string{"main.go", "semantic_test.go"}
	err = ValidateRuntimeOperationFeasibilityRequest(prospective, RuntimeModuleFile)
	var singletonFinding *RuntimeOperationTargetAuthorizationError
	if !errors.As(err, &singletonFinding) || !strings.Contains(singletonFinding.Error(), "prospective_exact_singleton_required") {
		t.Fatalf("prospective non-singleton finding=%+v err=%v", singletonFinding, err)
	}
}

func TestNewRuntimeOperationFeasibilityObservationEnforcesOuterXOR(t *testing.T) {
	inventory, err := NewRuntimeOperationAdmissibility(
		"admissibility-file", RuntimeModuleFile, []string{StepKindFileEdit}, []string{"target.txt"}, nil, nil, "revision-v2",
	)
	if err != nil {
		t.Fatal(err)
	}
	authorization := mustRuntimeOperationAuthorizationIdentity(t, StepKindFileEdit)
	path := "target.txt"
	command := RuntimeOperationFeasibilityRequest{
		WorkspaceID: "ws-v2", RunID: "run-v2", Transaction: AuthorityTransaction{AuthoritySnapshotID: "snapshot-v2"},
		WorkspaceDeliverableDirectory: t.TempDir(), Admissibility: inventory, CapabilityStateBinding: inventory.AcquisitionBinding,
		CandidateManifestHash: "manifest-n5", OperationAuthorization: authorization,
		Operation: RuntimeOperation{ID: "edit-1", Kind: StepKindFileEdit, TargetRefs: []string{path}},
	}

	feasible, err := NewRuntimeOperationFeasibilityObservation(command, "", nil, nil, nil, nil)
	if err != nil || feasible.Outcome != RuntimeOwnerFeasibilityFeasible || feasible.Feedback != nil || feasible.Stale != nil || feasible.CandidateManifestHash != "manifest-n5" {
		t.Fatalf("feasible observation = %+v err=%v", feasible, err)
	}

	failure := RuntimeOperationInfeasibleFailure(command.Operation, "operation_target_missing", "not currently feasible")
	infeasible, err := NewRuntimeOperationFeasibilityObservation(command, RuntimeOwnerFeasibilityCategoryResourceAbsent, failure, nil, nil, nil)
	if err != nil || infeasible.Outcome != RuntimeOwnerFeasibilityInfeasible || infeasible.Stale != nil || infeasible.Feedback == nil {
		t.Fatalf("infeasible observation = %+v err=%v", infeasible, err)
	}
	if infeasible.Feedback.Domain != RuntimeFeedbackDomainFeasibility || infeasible.Feedback.StableCategory != RuntimeFeedbackCategory(RuntimeOwnerFeasibilityCategoryResourceAbsent) ||
		infeasible.Feedback.WorkspaceID != command.WorkspaceID || infeasible.Feedback.RunID != command.RunID || infeasible.Feedback.AuthoritySnapshotID != command.Transaction.AuthoritySnapshotID ||
		infeasible.Feedback.OriginalDiagnostic == nil || infeasible.Feedback.OriginalDiagnostic.OwnerModuleID != RuntimeModuleFile || infeasible.Feedback.OriginalDiagnostic.OperationID != command.Operation.ID ||
		infeasible.Feedback.OriginalDiagnostic.OriginalCode != failure.Code || infeasible.Feedback.OriginalDiagnostic.OriginalMessage != failure.Message {
		t.Fatalf("infeasible feedback lost owner diagnostic: %+v", infeasible.Feedback)
	}
	contradiction := infeasible
	contradictionFeedback := infeasible.Feedback.CloneOriginal()
	contradiction.Feedback = &contradictionFeedback
	contradiction.Feedback.StableCategory = RuntimeFeedbackCategory(RuntimeOwnerFeasibilityCategoryPolicyDisallowed)
	contradiction.Feedback.OriginalDiagnostic.OriginalCode = "operation_target_exists"
	contradiction.Feedback.OriginalDiagnostic.ObservedRevision = inventory.ObservedRevision
	contradiction.OwnerPolicy = RuntimeOwnerPolicyIdentity{
		OwnerModuleID: RuntimeModuleFile, PolicyRevision: "file-policy-v1", CatalogSnapshotID: inventory.SnapshotID,
	}
	contradiction.ConstraintImpact = RuntimeOwnerFeasibilityConstraintImpactSealedTargetAuthorizationContradicted
	contradiction, err = NormalizeRuntimeOperationFeasibilityObservation(contradiction)
	if err != nil {
		t.Fatalf("explicit operation contradiction rejected: %v", err)
	}
	ownerContradiction, err := RuntimeOwnerFeasibilityObservationFromOperation(contradiction)
	if err != nil || !ownerContradiction.SealedTargetAuthorizationContradicted() || ownerContradiction.OwnerPolicy != contradiction.OwnerPolicy {
		t.Fatalf("operation contradiction conversion = %+v err=%v", ownerContradiction, err)
	}
	missingObservedRevision := contradiction
	missingRevisionFeedback := contradiction.Feedback.CloneOriginal()
	missingObservedRevision.Feedback = &missingRevisionFeedback
	missingObservedRevision.Feedback.OriginalDiagnostic.ObservedRevision = ""
	if _, err := NormalizeRuntimeOperationFeasibilityObservation(missingObservedRevision); err == nil {
		t.Fatal("operation contradiction without observed revision was accepted")
	}
	unknownImpact := contradiction
	unknownImpact.ConstraintImpact = "owner_private_transition"
	if _, err := NormalizeRuntimeOperationFeasibilityObservation(unknownImpact); err == nil {
		t.Fatal("unknown operation constraint impact was accepted")
	}
	tampered := infeasible
	tamperedFeedback := infeasible.Feedback.CloneOriginal()
	tampered.Feedback = &tamperedFeedback
	tampered.Feedback.StableCategory = "new_unmapped_category"
	if _, err := NormalizeRuntimeOperationFeasibilityObservation(tampered); err == nil {
		t.Fatal("feasibility result accepted an unknown canonical stable category")
	}
	originalChanged := infeasible
	originalChangedFeedback := infeasible.Feedback.CloneOriginal()
	originalChanged.Feedback = &originalChangedFeedback
	originalChanged.Feedback.OriginalDiagnostic.OriginalCode = "producer-specific-code"
	normalizedOriginal, err := NormalizeRuntimeOperationFeasibilityObservation(originalChanged)
	if err != nil || normalizedOriginal.Feedback.OriginalDiagnostic.OriginalCode != "producer-specific-code" {
		t.Fatalf("feasibility result did not preserve producer diagnostic: %+v err=%v", normalizedOriginal.Feedback, err)
	}

	stale := &RuntimePrerequisiteStale{
		PrerequisiteID: inventory.PrerequisiteID, ObservationID: "observation-file",
		OwnerModuleID: RuntimeModuleFile, Domain: RuntimeResourceWorkspaceTree,
		SubjectRef: "workspace_deliverable", ExpectedRevision: "revision-v2", ObservedRevision: "revision-v3",
		Reason: "workspace tree revision drifted",
	}
	staleResult, err := NewRuntimeOperationFeasibilityObservation(command, "", nil, stale, nil, nil)
	if err != nil || staleResult.Outcome != RuntimeOwnerFeasibilityStale || staleResult.Feedback != nil || staleResult.Stale == nil {
		t.Fatalf("stale observation = %+v err=%v", staleResult, err)
	}

	if _, err := NewRuntimeOperationFeasibilityObservation(command, RuntimeOwnerFeasibilityCategoryPolicyDisallowed, failure, stale, nil, nil); err == nil {
		t.Fatal("stale+failure mixed observation accepted")
	}
	if _, err := NormalizeRuntimeOperationFeasibilityObservation(RuntimeOperationFeasibilityObservation{OperationID: command.Operation.ID, AdmissibilitySnapshotID: inventory.SnapshotID}); err == nil {
		t.Fatal("observation without outcome accepted")
	}
	unknown := RuntimeOperationInfeasibleFailure(command.Operation, "file_unmapped_code", "not currently feasible")
	if _, err := NewRuntimeOperationFeasibilityObservation(command, "", unknown, nil, nil, nil); err == nil {
		t.Fatal("unclassified owner feasibility result accepted without a typed defect category")
	}
	defect, err := NewRuntimeOperationFeasibilityObservation(command, RuntimeOwnerFeasibilityCategoryOwnerContractDefect, unknown, nil, nil, nil)
	if err != nil || defect.Outcome != RuntimeOwnerFeasibilityContractDefect || defect.Feedback == nil || defect.FailureCategory() != RuntimeOwnerFeasibilityCategoryOwnerContractDefect {
		t.Fatalf("typed owner contract defect = %+v err=%v", defect, err)
	}
	if defect.Feedback.OriginalDiagnostic == nil || defect.Feedback.OriginalDiagnostic.OriginalCode != unknown.Code || defect.Feedback.OriginalDiagnostic.OriginalMessage != unknown.Message {
		t.Fatalf("typed owner contract defect lost original diagnostic: %+v", defect.Feedback)
	}
	ownerObservation, err := RuntimeOwnerFeasibilityObservationFromOutcome(defect.Outcome, defect.Feedback, nil, nil)
	if err != nil || ownerObservation.Outcome != RuntimeOwnerFeasibilityContractDefect || ownerObservation.Feedback == nil || ownerObservation.Feedback.OriginalDiagnostic.OriginalCode != unknown.Code {
		t.Fatalf("typed owner contract defect observation = %+v err=%v", ownerObservation, err)
	}
}
