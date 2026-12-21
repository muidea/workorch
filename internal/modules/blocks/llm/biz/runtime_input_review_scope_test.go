package llm

import (
	"strings"
	"testing"

	rc "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

func TestInputReviewSemanticScopeIsCompleteInC3(t *testing.T) {
	request := runtimeInputReviewProviderFixture(t)
	before, err := runtimeProviderRequest(request)
	if err != nil {
		t.Fatal(err)
	}
	catalog := &request.SemanticManifest.OwnerCatalogs[0]
	binding := &catalog.ValidationSurfaces[0].ProofRequirementBindings[0]
	binding.InputReview.EvaluationScope = rc.RuntimeValidationInputSemantics
	binding.InputReview.Hash = rc.StableRuntimeValidationInputReviewSubjectHash(*binding.InputReview, *binding)
	catalog.SnapshotID = rc.StableRuntimeOperationAdmissibilitySnapshotID(*catalog)
	request.SemanticManifest.Hash = rc.StableRuntimeSemanticPlanManifestHash(request.SemanticManifest)
	refreshSemanticProgressForTest(t, &request)
	current, err := runtimeProviderRequest(request)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i <= 2; i++ {
		if before.PromptContext.Sections[i].Content != current.PromptContext.Sections[i].Content {
			t.Fatalf("scope changed stable C%d", i)
		}
	}
	projection := mustParseSemanticC3(t, current.PromptContext)
	review := &projection.Manifest.ProofObligations[0].ValidationProofRequirement.InputReviews[0]
	c0 := current.PromptContext.Sections[0].Content
	if review.EvaluationScope != rc.RuntimeValidationInputSemantics || !strings.Contains(projection.OutputInstruction, "input_review_semantics") || !strings.Contains(c0, "uncertaintyKind=semantic_information_missing") || !strings.Contains(c0, "aggregate elapsed time") {
		t.Fatal("declared stage or complete instructions missing")
	}
	review.EvaluationScope = ""
	setSemanticC3(t, current.PromptContext, projection)
	if validateRuntimeSemanticContextIntegrity(request.SemanticContext, request.SemanticManifest, 0, nil, nil, current.ContextBudget, current.PromptContext) == nil {
		t.Fatal("lost stage boundary admitted by rendered integrity gate")
	}
}
