package integration_test

import (
	"encoding/json"
	"reflect"
	"slices"
	"testing"

	"github.com/muidea/workorch/internal/pkg/common"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

func TestImplementationWorkFullflowAssessmentConsumesPublishedFocusReference(t *testing.T) {
	focus := runtimecontract.CoverageFocus{ID: "original-focus", CoverageWorkItemIDs: []common.CoverageWorkItemID{"original-cwi"}}
	for _, tc := range []struct {
		name, ref string
		inline    bool
		wantError bool
	}{
		{name: "current reference", ref: "context.focus"},
		{name: "retired inline renderer", inline: true, wantError: true},
		{name: "missing focus", wantError: true},
		{name: "unknown reference", ref: "other.focus", wantError: true},
		{name: "duplicate focus", ref: "context.focus", inline: true, wantError: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			decision := map[string]any{}
			if tc.ref != "" {
				decision["FocusRef"] = tc.ref
			}
			if tc.inline {
				decision["Focus"] = focus
			}
			values := map[string]any{"decision": decision, "outputContract": map[string]any{"state": runtimecontract.ConvergenceStateNeedAssessment}, "context": map[string]any{"focus": focus, "allowedAcceptedEvidenceRefs": []string{"exact-owner-evidence"}}}
			raw := map[string]json.RawMessage{}
			for key, value := range values {
				data, err := json.Marshal(value)
				if err != nil {
					t.Fatal(err)
				}
				raw[key] = data
			}
			payload, _, err := (&implementationWorkFullflowProvider{}).candidate(raw)
			if (err != nil) != tc.wantError {
				t.Fatalf("provider fixture error=%v", err)
			}
			if tc.wantError {
				return
			}
			candidate, err := runtimecontract.DecodeRuntimeCandidatePayload(runtimecontract.ConvergenceStateNeedAssessment, payload)
			if err != nil {
				t.Fatal(err)
			}
			if candidate.Assessment == nil || candidate.Assessment.FocusID != focus.ID || !reflect.DeepEqual(candidate.Assessment.CoverageWorkItemIDs, focus.CoverageWorkItemIDs) {
				t.Fatal("published focus identity lost")
			}
		})
	}
}

func TestImplementationWorkFullflowReviewUsesExactIndependentSourceCriteria(t *testing.T) {
	var validation implementationWorkFullflowValidation
	// Use the actual provider-safe wire names, not the Runtime struct encoding.
	err := json.Unmarshal([]byte(`{"requiredCheckRefs":["workorch-obligation-check-A","workorch-obligation-check-B","profile"],"sourceObligationChecks":[{"checkRef":"workorch-obligation-check-A","criterion":"A CLI 输出 4","declaration":"执行 CLI 并检查 4"},{"checkRef":"workorch-obligation-check-B","criterion":"B Git owner receipt 独立确认","declaration":"查询实际 Git owner receipt"}]}`), &validation)
	if err != nil {
		t.Fatal(err)
	}
	files := []runtimecontract.RuntimeValidationInputReviewFile{{TargetRef: "checks/delivery_test.go", Content: implementationWorkFullflowInput("checks/delivery_test.go", []string{"TestDelivery"}, "共同 CWI")}}
	refs := []string{files[0].TargetRef}
	for _, test := range []struct {
		check, criterion, conclusion string
	}{
		{"workorch-obligation-check-A", "A CLI 输出 4", runtimecontract.RuntimeValidationInputConsistent},
		{"workorch-obligation-check-B", "B Git owner receipt 独立确认", runtimecontract.RuntimeValidationInputInconclusive},
		{"profile", "共同 CWI", runtimecontract.RuntimeValidationInputConsistent},
	} {
		t.Run(test.check, func(t *testing.T) {
			item, err := implementationWorkFullflowReviewCheck(&validation, test.check, "共同 CWI", runtimecontract.RuntimeValidationInputReviewProtocol, files, "isolated package", refs, nil)
			if err != nil || item.Conclusion != test.conclusion || len(item.Obligations) != 1 || item.Obligations[0].CriterionText != test.criterion {
				t.Fatalf("independent source review drifted: %+v err=%v", item, err)
			}
		})
	}
	// Even a behavioral criterion cannot prove a declaration requiring owner facts.
	validation.SourceChecks[0].Declaration = "查询真实 Git owner receipt"
	item, err := implementationWorkFullflowReviewCheck(&validation, validation.Checks[0], "共同 CWI", runtimecontract.RuntimeValidationInputReviewProtocol, files, "isolated package", refs, nil)
	if err != nil || item.Conclusion != runtimecontract.RuntimeValidationInputInconclusive {
		t.Fatal("source declaration authority was ignored")
	}
	validation.SourceChecks = validation.SourceChecks[:1]
	if _, err := implementationWorkFullflowReviewCheck(&validation, validation.Checks[1], "共同 CWI", runtimecontract.RuntimeValidationInputReviewProtocol, files, "isolated package", refs, nil); err == nil {
		t.Fatal("missing source criterion fell back to shared CWI")
	}
	validation.SourceChecks = append(validation.SourceChecks, validation.SourceChecks[0])
	if _, err := implementationWorkFullflowReviewCheck(&validation, validation.Checks[0], "共同 CWI", runtimecontract.RuntimeValidationInputReviewProtocol, files, "isolated package", refs, nil); err == nil {
		t.Fatal("duplicate source identity accepted")
	}
}

func TestImplementationWorkFullflowReviewCompositionPreservesOrdinaryAndTypedConsumers(t *testing.T) {
	const criterion = "最终 CLI 输出4；同一原CWI两轮工作，真实失败后修复，全部交付确认"
	rules := []runtimecontract.RuntimeLineageAssertionRule{
		{Ref: "rounds", Kind: runtimecontract.RuntimeLineageCompletedWorkRounds, ConsumptionPoint: runtimecontract.RuntimeProofPhaseExecution, MinCompletedRounds: 2},
		{Ref: "repair", Kind: runtimecontract.RuntimeLineageRepairThenFreshValidation, ConsumptionPoint: runtimecontract.RuntimeProofPhaseExecution},
		{Ref: "delivery", Kind: runtimecontract.RuntimeLineageDeliveryAcknowledgements, ConsumptionPoint: runtimecontract.RuntimeProofPhasePostTerminalDelivery},
	}
	assertions, err := runtimecontract.CompileRuntimeLineageAssertions(rules, "original-declaration", runtimecontract.RuntimeCoverageItem{ID: "original-cwi", SourceScope: "dodItem", SourceID: "original-dod", TargetText: criterion})
	if err != nil {
		t.Fatal(err)
	}
	validation := implementationWorkFullflowValidation{Checks: []string{"check"}}
	files := []runtimecontract.RuntimeValidationInputReviewFile{{TargetRef: "checks/delivery_test.go", Content: implementationWorkFullflowInput("checks/delivery_test.go", []string{"TestDelivery"}, criterion)}}
	refs := []string{files[0].TargetRef}
	scope := "Current requirement review; wording is not a method identity."
	plan := &runtimecontract.RuntimeValidationExecutionPlan{Stages: []runtimecontract.RuntimeValidationPlannedStage{
		{Command: "go", Args: []string{"build", "./..."}, Identity: runtimecontract.RuntimeValidationExecutionStageIdentity{Scope: "root-module:./..."}},
		{Command: "go", Args: []string{"test", "-json", "-count=1", "./..."}, Identity: runtimecontract.RuntimeValidationExecutionStageIdentity{Scope: "root-module:deliverables"}},
		{Command: "go", Args: []string{"test", "-race", "-json", "-count=1", "./..."}, Identity: runtimecontract.RuntimeValidationExecutionStageIdentity{Scope: "root-module:deliverables"}},
		{Command: "go", Args: []string{"test", "-race", "./checks"}, Identity: runtimecontract.RuntimeValidationExecutionStageIdentity{RequireTests: true, RequireBehavior: true}, RequiredCheckRefs: []string{"check"}},
	}}
	review := func(input []runtimecontract.RuntimeValidationInputReviewFile, consumers []runtimecontract.RuntimeLineageAssertion) runtimecontract.RuntimeValidationInputCheckReview {
		t.Helper()
		item, err := implementationWorkFullflowReviewCheck(&validation, "check", criterion, runtimecontract.RuntimeValidationInputReviewProtocol, input, scope, refs, plan, consumers)
		if err != nil {
			t.Fatal(err)
		}
		return item
	}
	// A complete-suite obligation cannot be supplied by prose or an isolated plan.
	for _, invalid := range []*runtimecontract.RuntimeValidationExecutionPlan{nil, {Stages: plan.Stages[:3]}} {
		got, err := implementationWorkFullflowReviewCheck(&validation, "check", "完整工程", runtimecontract.RuntimeValidationInputReviewProtocol, files, "Root build/test/race and independent reviewed CWI behavior remain mandatory", refs, invalid, assertions)
		if err != nil || got.Conclusion != runtimecontract.RuntimeValidationInputInconclusive {
			t.Fatal("prose replaced a complete typed execution method", err)
		}
	}
	isolated := plan.Clone()
	isolated.Stages[1].Args = []string{"test", "./checks"}
	if implementationWorkFullflowHasProjectPlan(&isolated) {
		t.Fatal("isolated test became root all-of")
	}
	unscoped := plan.Clone()
	unscoped.Stages[1].Identity.Scope = "root-module:./..."
	if implementationWorkFullflowHasProjectPlan(&unscoped) {
		t.Fatal("unscoped stage became deliverable project plan")
	}
	noRace := plan.Clone()
	noRace.Stages[3].Args = []string{"test", "./checks"}
	if implementationWorkFullflowHasProjectPlan(&noRace) {
		t.Fatal("non-race CWI stage accepted as complete project plan")
	}
	got, err := implementationWorkFullflowReviewCheck(&validation, "check", "完整工程", runtimecontract.RuntimeValidationInputReviewProtocol, files, scope, refs, plan, assertions)
	if err != nil || got.Conclusion != runtimecontract.RuntimeValidationInputConsistent {
		t.Fatal("complete typed plan depended on prompt wording", err)
	}
	item := review(files, assertions)
	if item.Conclusion != runtimecontract.RuntimeValidationInputConsistent || len(item.Obligations) != 1 || item.Obligations[0].CriterionText != criterion || !slices.Equal(item.Obligations[0].ProofConsumerRefs, []string{"delivery", "repair", "rounds", runtimecontract.RuntimeValidationInputConsumer}) {
		t.Fatalf("composition changed criterion or omitted consumer: %+v", item)
	}
	for index := range assertions {
		missing := slices.Clone(assertions)
		missing = slices.Delete(missing, index, index+1)
		if review(files, missing).Conclusion != runtimecontract.RuntimeValidationInputInconclusive {
			t.Fatal("missing Runtime/terminal consumer bypassed by input")
		}
	}
	if review([]runtimecontract.RuntimeValidationInputReviewFile{{TargetRef: refs[0], Content: "// PASS"}}, assertions).Conclusion != runtimecontract.RuntimeValidationInputConflict {
		t.Fatal("typed lineage replaced ordinary engineering proof")
	}
	drifted := slices.Clone(assertions)
	drifted[1].CoverageWorkItemID = "other-cwi"
	if review(files, drifted).Conclusion != runtimecontract.RuntimeValidationInputConflict {
		t.Fatal("cross-CWI assertion substituted without original subject")
	}
	drifted = slices.Clone(assertions)
	drifted[0].Rule.MinCompletedRounds = 1
	drifted[0].RuleHash = runtimecontract.StableRuntimeLineageAssertionRuleHash(drifted[0].Rule)
	if review(files, drifted).Conclusion != runtimecontract.RuntimeValidationInputConflict {
		t.Fatal("rehashed single-round rule weakened two-round criterion")
	}
	if _, err := implementationWorkFullflowReviewCheck(&validation, "check", criterion, "unsupported-review-contract", files, scope, refs, plan, assertions); err == nil {
		t.Fatal("unknown review contract silently carried composite declarations")
	}
}
