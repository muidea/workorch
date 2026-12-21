package llm

import (
	"strings"
	"testing"

	rc "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

func TestInputRevisionPurposeRetainsOwnerObservationMethodAndDeliveryWork(t *testing.T) {
	v := inputRevisionProviderFixture(t)
	v.Binding.InputReview.ScopeContractRef = "owner/review-scope"
	v.Binding.InputReview.ScopeRequirements = "Reviewed tests may execute a freshly built delivery process with owner instrumentation and the original shared deadline."
	v.Binding.InputReview.Hash = rc.StableRuntimeValidationInputReviewSubjectHash(*v.Binding.InputReview, v.Binding)
	v.Report.SubjectHash = v.Binding.InputReview.Hash
	r := runtimeSemanticWorkProviderRequestForTest(t, true, v)
	p, err := runtimeSemanticPlanProviderRequest(r)
	if err != nil {
		t.Fatal(err)
	}
	a := mustParseSemanticC3(t, p.PromptContext)
	got := a.Manifest.ImplementationPurpose.InputRevision.Binding.InputReview
	if got.ScopeRequirements != v.Binding.InputReview.ScopeRequirements || got.ScopeContractRef != v.Binding.InputReview.ScopeContractRef {
		t.Fatal("purpose lost the original owner's legal observation method")
	}
	for _, rule := range []string{"purpose_input_revision", "shared_work_refs"} {
		if !strings.Contains(a.OutputInstruction, rule) {
			t.Fatalf("purpose selector omitted %s: %s", rule, a.OutputInstruction)
		}
	}
	c0 := findPromptSection(t, p.PromptContext, runtimeContractSectionID).Content
	for _, rule := range []string{"create/correct required delivery dependencies", "does not confine delivery work", "current edit targets do not define execution permissions"} {
		if !strings.Contains(c0, rule) {
			t.Fatalf("C0 contract still confines dependency work or guesses execution authority: %s", rule)
		}
	}
	got.ScopeRequirements += " altered"
	sharedRaw, authRaw, err := marshalRuntimeSemanticC3(a, nil, r.SemanticContext.ModifiedTargetOrder)
	if err != nil {
		t.Fatal(err)
	}
	p.PromptContext.Sections[3].Content = string(sharedRaw)
	p.PromptContext.Sections[4].Content = string(authRaw)
	if validateRuntimeSemanticContextIntegrity(r.SemanticContext, r.SemanticManifest, 0, nil, nil, p.ContextBudget, p.PromptContext) == nil {
		t.Fatal("rendered owner method tampering was accepted")
	}
}

func TestDependencyTaskProjectionAndIntegrityUseExactOwnerScope(t *testing.T) {
	revision := inputRevisionProviderFixture(t)
	for n := range revision.Report.Checks {
		revision.Report.Checks[n].DependencyTargetRefs = []string{"delivery-dependency"}
	}
	r := runtimeSemanticWorkProviderRequestForTest(t, true, revision)
	p, err := runtimeProviderRequest(r)
	if err != nil {
		t.Fatal(err)
	}
	a := mustParseSemanticC3(t, p.PromptContext)
	w := a.Manifest.ImplementationPurpose
	if w == nil || len(w.DependencyTasks) != len(revision.Report.Checks) || w.DependencyTasks[0].TargetRef != "delivery-dependency" || w.DependencyTasks[0].PresentInOwnerManifest {
		t.Fatal("dependency projection omitted current owner membership")
	}
	if len(w.DependencyTasks[0].CandidatePolicies) != 0 {
		t.Fatal("existing-only fixture invented prospective authority")
	}
	w.DependencyTasks[0].CandidatePolicies = []rc.RuntimeOperationTargetPolicy{rc.RuntimeOperationTargetPolicyProspectiveOwnerTarget}
	sharedRaw, authRaw, err := marshalRuntimeSemanticC3(a, nil, r.SemanticContext.ModifiedTargetOrder)
	if err != nil {
		t.Fatal(err)
	}
	p.PromptContext.Sections[3].Content = string(sharedRaw)
	p.PromptContext.Sections[4].Content = string(authRaw)
	if validateRuntimeSemanticContextIntegrity(r.SemanticContext, r.SemanticManifest, 0, nil, nil, p.ContextBudget, p.PromptContext) == nil {
		t.Fatal("provider projection forged dependency eligibility")
	}
}
