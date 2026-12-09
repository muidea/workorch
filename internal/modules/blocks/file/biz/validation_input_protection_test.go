package file

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	magicevent "github.com/muidea/magicCommon/event"
	fileevents "github.com/muidea/workorch/internal/modules/blocks/file/pkg/events"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

func TestFileOwnerFeasibilityEnforcesSealedInputExclusionsWithoutEffect(t *testing.T) {
	ctx := context.Background()
	hub := magicevent.NewHub(16)
	t.Cleanup(func() { hub.Terminate(ctx) })
	owner, err := New(hub, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := owner.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { owner.Teardown(ctx) })
	root := t.TempDir()
	// File only knows resource identities; it does not classify test filenames.
	for _, ref := range []string{"input.fixture", "implementation"} {
		if err := os.WriteFile(filepath.Join(root, ref), []byte("before"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	catalog, err := owner.runtimeAdapter.AcquireRuntimeOperationAdmissibility(root, "catalog", []string{runtimecontract.StepKindFileEdit}, nil, 4)
	if err != nil {
		t.Fatal(err)
	}
	for _, target := range []string{"input.fixture", "implementation"} {
		for range 2 {
			authorization := fileCandidateConformanceAuthorization(t, runtimecontract.StepKindFileEdit, runtimecontract.RuntimeOperationTargetPolicyExistingOwnerScope, "implementation")
			authorization.Target.OwnerScopeTargetRefs = append(authorization.Target.OwnerScopeTargetRefs, "input.fixture")
			authorization.Target.ExcludedTargetRefs = []string{"input.fixture"}
			authorization.AdmissibilitySnapshotRefs = []string{catalog.SnapshotID}
			authorization.RequireTargetRefs, authorization.TargetCardinality = true, runtimecontract.RuntimeOperationTargetCardinalityOne
			for _, source := range catalog.TargetParameterBindings {
				binding := runtimecontract.RuntimeTargetParameterBinding{Kind: source.Kind, Name: source.Name}
				for _, value := range source.Values {
					if value.TargetRef == "implementation" {
						binding.Values = append(binding.Values, value)
					}
				}
				authorization.TargetParameterBindings = append(authorization.TargetParameterBindings, binding)
			}
			before, after := "before", "after"
			operation := runtimecontract.RuntimeOperation{ID: "edit", Kind: runtimecontract.StepKindFileEdit, TargetRefs: []string{target}, Parameters: []runtimecontract.OperationParameter{{Name: "oldText", String: &before}, {Name: "newText", String: &after}}}
			preimages, err := runtimecontract.RuntimeCandidateTargetParameters(authorization, []string{"implementation"})
			if err != nil {
				t.Fatal(err)
			}
			operation.Parameters = append(operation.Parameters, preimages...)
			command := fileevents.ProbeRuntimeOperationFeasibilityCommand{WorkspaceID: "ws", RunID: "run", Transaction: runtimecontract.AuthorityTransaction{AuthoritySnapshotID: "authority"}, WorkspaceDeliverableDirectory: root, Operation: operation, OperationAuthorization: authorization, Admissibility: catalog, CandidateManifestHash: "manifest"}
			result := hub.Send(magicevent.NewEventWithContext(fileevents.TopicProbeRuntimeOperationFeasibility, runtimecontract.RuntimeModuleOrchestrator, ModuleID, magicevent.NewHeader(), ctx, command))
			data, resultErr := result.Get()
			if target == "input.fixture" {
				if resultErr == nil || !strings.Contains(resultErr.Error(), "target_outside_sealed_set") {
					t.Fatalf("input exclusion not enforced at target admission: data=%+v error=%v", data, resultErr)
				}
			} else if resultErr != nil {
				t.Fatal(resultErr)
			} else if observation, ok := data.(fileevents.ProbeRuntimeOperationFeasibilityResult); !ok || observation.Outcome != runtimecontract.RuntimeOwnerFeasibilityFeasible {
				t.Fatalf("ordinary implementation blocked: %+v", data)
			}
			content, err := os.ReadFile(filepath.Join(root, target))
			if err != nil || string(content) != before {
				t.Fatal("feasibility changed a durable file")
			}
		}
	}
}

func TestFileOwnerFeasibilityRejectsRevertedRejectedInputRevisionWithoutEffect(t *testing.T) {
	ctx := context.Background()
	hub := magicevent.NewHub(16)
	t.Cleanup(func() { hub.Terminate(ctx) })
	owner, err := New(hub, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := owner.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { owner.Teardown(ctx) })
	root := t.TempDir()
	target := "workorch_validation/project/cwi-040/input_test.go"
	rejectedBefore := "rejected content v1\n"
	current := "current content v2\n"
	novelAfter := "novel content v3\n"
	if err := os.MkdirAll(filepath.Join(root, filepath.Dir(target)), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, target), []byte(current), 0600); err != nil {
		t.Fatal(err)
	}
	catalog, err := owner.runtimeAdapter.AcquireRuntimeOperationAdmissibility(root, "catalog", []string{runtimecontract.StepKindFileEdit}, []string{target}, 4)
	if err != nil {
		t.Fatal(err)
	}

	currentHash := sha256Hex([]byte(current))
	rejectedHash := sha256Hex([]byte(rejectedBefore))
	subject := runtimecontract.RuntimeValidationInputReviewSubject{
		ProtocolRef: runtimecontract.RuntimeValidationInputReviewProtocol,
		Files: []runtimecontract.RuntimeValidationInputReviewFile{{
			TargetRef:   target,
			Content:     current,
			ContentHash: currentHash,
		}},
	}
	binding := runtimecontract.RuntimeValidationProofRequirementBinding{
		RequirementHash:    "req-hash",
		DefinitionRevision: "def-1",
		CoverageWorkItemID: "cwi-040",
		DeclarationRef:     "decl-cwi-040",
		ValidationRecipeID: "recipe-1",
		RequiredCheckRefs:  []string{"check-1"},
		CheckAttestations: []runtimecontract.RuntimeValidationCheckAttestationBinding{{
			RequiredCheckRef:       "check-1",
			ObservationProtocolRef: "file-review-test",
			NativeCheckRef:         "TestCheck1",
		}},
		InputReview: &subject,
	}
	binding.InputReview.Hash = runtimecontract.StableRuntimeValidationInputReviewSubjectHash(*binding.InputReview, binding)
	report := runtimecontract.RuntimeValidationInputReview{
		SubjectHash: binding.InputReview.Hash,
		Checks: []runtimecontract.RuntimeValidationInputCheckReview{{
			RequiredCheckRef: "check-1",
			Conclusion:       runtimecontract.RuntimeValidationInputConflict,
			Reason:           "current validation check conflicts",
			InputTargetRefs:  []string{target},
			Obligations: []runtimecontract.RuntimeValidationInputObligationReview{{
				CriterionText:   "criterion-1",
				Finding:         runtimecontract.RuntimeValidationInputConflicting,
				Reason:          "conflict",
				InputTargetRefs: []string{target},
			}},
		}},
	}
	revision := &runtimecontract.RuntimeValidationInputRevision{
		WorkspaceID:            "ws",
		RunID:                  "run",
		DefinitionSeedHash:     "seed",
		SourceManifestHash:     "manifest",
		SourceLogicalRequestID: "req-1",
		SourceDocumentHash:     "doc-1",
		OwnerModuleID:          ModuleID,
		InputTargetRefs:        []string{target},
		Binding:                binding,
		Report:                 report,
	}
	if err := revision.Validate(); err != nil {
		t.Fatalf("fixture input revision invalid: %v", err)
	}

	probe := func(newText string) fileevents.ProbeRuntimeOperationFeasibilityResult {
		authorization := fileCandidateConformanceAuthorization(t, runtimecontract.StepKindFileEdit, runtimecontract.RuntimeOperationTargetPolicyExactTarget, target)
		authorization.Target = runtimecontract.RuntimeOperationTargetAuthorization{
			Policy:          runtimecontract.RuntimeOperationTargetPolicyExactTarget,
			ExactTargetRefs: []string{target},
		}
		authorization.AdmissibilitySnapshotRefs = []string{catalog.SnapshotID}
		authorization.RequireTargetRefs, authorization.TargetCardinality = true, runtimecontract.RuntimeOperationTargetCardinalityOne
		authorization.InputRevision = revision.Clone()
		authorization.RejectedInputRevisionContents = []runtimecontract.RuntimeValidationInputRejectedContent{{
			TargetRef:   target,
			ContentHash: rejectedHash,
		}}
		authorization.CandidateConstraints = append(authorization.CandidateConstraints, runtimecontract.RuntimeInputStructureConstraint("newText"))
		authorization.TargetParameterBindings = nil
		for _, source := range catalog.TargetParameterBindings {
			binding := runtimecontract.RuntimeTargetParameterBinding{Kind: source.Kind, Name: source.Name}
			for _, value := range source.Values {
				if value.TargetRef == target {
					binding.Values = append(binding.Values, value)
				}
			}
			authorization.TargetParameterBindings = append(authorization.TargetParameterBindings, binding)
		}
		oldText := current
		operation := runtimecontract.RuntimeOperation{
			ID:         "edit",
			Kind:       runtimecontract.StepKindFileEdit,
			TargetRefs: []string{target},
			Parameters: []runtimecontract.OperationParameter{
				{Name: "oldText", String: &oldText},
				{Name: "newText", String: &newText},
			},
		}
		preimages, err := runtimecontract.RuntimeCandidateTargetParameters(authorization, []string{target})
		if err != nil {
			t.Fatal(err)
		}
		operation.Parameters = append(operation.Parameters, preimages...)
		cmd := fileevents.ProbeRuntimeOperationFeasibilityCommand{
			WorkspaceID: "ws", RunID: "run",
			Transaction:                   runtimecontract.AuthorityTransaction{AuthoritySnapshotID: "authority"},
			WorkspaceDeliverableDirectory: root,
			Operation:                     operation,
			OperationAuthorization:        authorization,
			Admissibility:                 catalog,
			CandidateManifestHash:         "manifest",
		}
		res := hub.Send(magicevent.NewEventWithContext(fileevents.TopicProbeRuntimeOperationFeasibility, runtimecontract.RuntimeModuleOrchestrator, ModuleID, magicevent.NewHeader(), ctx, cmd))
		data, resultErr := res.Get()
		if resultErr != nil {
			t.Fatalf("unexpected probe RPC error: %v", resultErr)
		}
		return data.(fileevents.ProbeRuntimeOperationFeasibilityResult)
	}

	reverted := probe(rejectedBefore)
	if reverted.Outcome != runtimecontract.RuntimeOwnerFeasibilityInfeasible ||
		reverted.ReplayProof != nil ||
		reverted.Feedback == nil ||
		reverted.Feedback.OriginalDiagnostic == nil ||
		reverted.Feedback.OriginalDiagnostic.OriginalCode != "validation_input_revision_reverts_rejected_content" ||
		ownerFeasibilityCategory(&runtimecontract.FailureFact{Code: reverted.Feedback.OriginalDiagnostic.OriginalCode}) != runtimecontract.RuntimeOwnerFeasibilityCategoryPolicyDisallowed {
		t.Fatalf("revert to rejected hash was not blocked cleanly: %+v", reverted)
	}
	onDisk, err := os.ReadFile(filepath.Join(root, target))
	if err != nil || string(onDisk) != current {
		t.Fatal("anti-revert feasibility check mutated disk")
	}

	novel := probe(novelAfter)
	if novel.Outcome != runtimecontract.RuntimeOwnerFeasibilityFeasible || novel.ReplayProof == nil || novel.ReplayProof.AfterHash != sha256Hex([]byte(novelAfter)) {
		t.Fatalf("novel postimage was blocked unexpectedly: %+v", novel)
	}
}
