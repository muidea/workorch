package llm

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

func inputRevisionProviderFixture(t *testing.T) *runtimecontract.RuntimeValidationInputRevision {
	request := runtimeInputReviewProviderFixture(t)
	binding := request.SemanticManifest.OwnerCatalogs[0].ValidationSurfaces[0].ProofRequirementBindings[0]
	method := request.SemanticManifest.OwnerCatalogs[0].ValidationRecipes[0]
	binding.InputReview.Recipe = &method
	binding.InputReview.Hash = runtimecontract.StableRuntimeValidationInputReviewSubjectHash(*binding.InputReview, binding)
	report := runtimecontract.RuntimeValidationInputReview{SubjectHash: binding.InputReview.Hash}
	for _, check := range binding.RequiredCheckRefs {
		report.Checks = append(report.Checks, runtimecontract.RuntimeValidationInputCheckReview{RequiredCheckRef: check, Conclusion: runtimecontract.RuntimeValidationInputConflict, Reason: "The input omits the original required assertion.", InputTargetRefs: []string{binding.InputReview.Files[0].TargetRef}, Obligations: []runtimecontract.RuntimeValidationInputObligationReview{{CriterionText: request.SemanticManifest.CoverageItems[0].TargetText, Finding: runtimecontract.RuntimeValidationInputMissing, Reason: "The input omits the original required assertion.", InputTargetRefs: []string{binding.InputReview.Files[0].TargetRef}}}})
	}
	v := &runtimecontract.RuntimeValidationInputRevision{WorkspaceID: request.SemanticContext.WorkspaceID, RunID: request.SemanticContext.RunID, DefinitionSeedHash: request.SemanticContext.DefinitionSeed.Hash, SourceManifestHash: "original-manifest", SourceLogicalRequestID: "original-request", SourceDocumentHash: "original-rejected-report", OwnerModuleID: runtimecontract.RuntimeModuleFile, Recipe: &method, Binding: binding, Report: report, InputTargetRefs: []string{binding.InputReview.Files[0].TargetRef}}
	if err := v.Validate(); err != nil {
		t.Fatal(err)
	}
	return v
}

func TestRuntimeInputRevisionCompleteC3StablePrefixAndClosedPurpose(t *testing.T) {
	for _, purpose := range []bool{true, false} {
		t.Run(map[bool]string{true: "purpose", false: "work"}[purpose], func(t *testing.T) {
			v := inputRevisionProviderFixture(t)
			request := runtimeSemanticWorkProviderRequestForTest(t, purpose, v)
			provider, err := runtimeSemanticPlanProviderRequest(request)
			if err != nil {
				t.Fatal(err)
			}
			authority := mustParseSemanticC3(t, provider.PromptContext)
			projected := authority.Manifest.ImplementationPurpose
			if !purpose {
				projected = authority.Manifest.ProofObligations[0].ImplementationWork
			}
			if projected == nil || len(projected.InputCoverageRevisionTasks) != len(v.Report.Checks) || projected.InputRevision == nil || projected.TerminalEvidenceCredit || !reflect.DeepEqual(projected.InputRevision, inputRevisionForProvider(request.SemanticManifest.ProofObligations[0].ImplementationWork.Scope.Request.InputRevision)) {
				t.Fatal("C3 lost exact original input/review or claimed credit")
			}
			if purpose {
				var schema struct {
					Properties map[string]json.RawMessage `json:"properties"`
				}
				if err := json.Unmarshal([]byte(provider.Schema), &schema); err != nil {
					t.Fatal(err)
				}
				var choice struct {
					Enum []string `json:"enum"`
				}
				if err := json.Unmarshal(schema.Properties["implementationPurpose"], &choice); err != nil || !reflect.DeepEqual(choice.Enum, []string{string(runtimecontract.RuntimeImplementationWorkPurposeEffect), string(runtimecontract.RuntimeImplementationWorkPurposeInconclusive)}) {
					t.Fatal("input revision permits unchanged terminal branch", err)
				}
			}

			if !reflect.DeepEqual(projected.InputCoverageRevisionTasks[0].UnresolvedObligationIndexes, []int{0}) || projected.InputCoverageRevisionTasks[0].CheckIndex != 0 || projected.InputCoverageRevisionTasks[0].RequiredCheckRef != v.Report.Checks[0].RequiredCheckRef {
				t.Fatal("coverage worklist lost original finding indexes")
			}

			v.Report.Checks[0].Reason = "The exact original input still lacks its behavioral assertion."
			changed := runtimeSemanticWorkProviderRequestForTest(t, purpose, v)
			after, err := runtimeSemanticPlanProviderRequest(changed)
			if err != nil {
				t.Fatal(err)
			}
			for i := 0; i < 3; i++ {
				if provider.PromptContext.Sections[i].Content != after.PromptContext.Sections[i].Content {
					t.Fatal("volatile review drifted stable C0-C2")
				}
			}
			if provider.PromptContext.Sections[4].Content == after.PromptContext.Sections[4].Content {
				t.Fatal("fresh findings omitted from C3")
			}
			projected.InputCoverageRevisionTasks = nil
			setSemanticC3(t, provider.PromptContext, authority)
			if validateRuntimeSemanticContextIntegrity(request.SemanticContext, request.SemanticManifest, 0, nil, nil, provider.ContextBudget, provider.PromptContext) == nil {
				t.Fatal("lost coverage revision worklist passed exact C3 integrity")
			}
			projected.InputRevision.Report.Checks[0].Reason = "mutated projection"
			if request.SemanticManifest.ProofObligations[0].ImplementationWork.Scope.Request.InputRevision.Report.Checks[0].Reason == "mutated projection" {
				t.Fatal("provider projection aliases owner authority")
			}
		})
	}
}

func TestRuntimeInputRevisionOperationsReceiveFullOriginalInputAndFeedback(t *testing.T) {
	v := inputRevisionProviderFixture(t)
	projection := runtimeCandidateOperationContractsForManifest([]runtimecontract.RuntimeCandidateOperationManifest{{Kind: runtimecontract.StepKindFileEdit, InputRevision: v}}, runtimecontract.RuntimeCandidateWireContract{})
	raw, err := json.Marshal(projection)
	if err != nil {
		t.Fatal(err)
	}
	for _, value := range []string{"inputRevision", v.SourceDocumentHash, v.Report.Checks[0].Reason, v.Binding.InputReview.Files[0].ContentHash, "fresh independent input review", "no validation credit"} {
		if !strings.Contains(string(raw), value) {
			t.Fatalf("operations C3 omitted %s", value)
		}
	}
	projection[0].InputRevision.Binding.InputReview.Files[0].Content = "mutated"
	if v.Binding.InputReview.Files[0].Content == "mutated" {
		t.Fatal("operation projection aliases raw input")
	}
}

func TestInputRevisionProviderMethodOmitsAllowanceButRetainsOriginalSources(t *testing.T) {
	for _, purpose := range []bool{true, false} {
		request := runtimeSemanticWorkProviderSourceRequestForTest(t, purpose, 4, inputRevisionProviderFixture(t))
		before, _ := json.Marshal(request)
		provider, err := runtimeSemanticPlanProviderRequest(request)
		if err != nil {
			t.Fatal(err)
		}
		for _, section := range provider.PromptContext.Sections {
			if strings.Contains(section.Content, "maxInputRevisionsPerCWI") {
				t.Fatal("retired allowance leaked into executable projection", section)
			}
		}
		after, _ := json.Marshal(request)
		if string(before) != string(after) {
			t.Fatal("provider projection mutated original transaction")
		}
		source := request.SemanticManifest.ProofObligations[0].ImplementationWork
		projected, err := runtimeSemanticImplementationWorkForProvider(source)
		if err != nil {
			t.Fatal(err)
		}
		if source.Scope.Request.Policy.MaxInputRevisionsPerCWI != 4 || projected.Policy.MaxInputRevisionsPerCWI != 0 || projected.PolicyHash != source.PolicyHash || !reflect.DeepEqual(projected.InputRevision, inputRevisionForProvider(source.Scope.Request.InputRevision)) {
			t.Fatal("source authority or full original review changed")
		}
	}
}

func TestStructuralInputProjectionExcludesUnrelatedAuthorityAndReusesExactContent(t *testing.T) {
	original := inputRevisionProviderFixture(t)
	files := append([]runtimecontract.RuntimeValidationInputReviewFile(nil), original.Binding.InputReview.Files...)
	binding := original.Binding.Clone()
	binding.InputReview = nil
	diagnostic := &runtimecontract.RuntimeOriginalDiagnostic{OriginalCode: "owner_structure_invalid", OriginalMessage: "  exact owner diagnostic\n"}
	source := &runtimecontract.RuntimeValidationInputRevision{Recipe: original.Recipe, Binding: binding, InputTargetRefs: original.InputTargetRefs, OwnerModuleID: original.OwnerModuleID, OwnerObservation: &runtimecontract.RuntimeValidationInputRevisionObservation{Observation: runtimecontract.RuntimePrerequisiteObservation{ObservationID: "original-observation"}, Catalog: runtimecontract.RuntimeOperationAdmissibility{SnapshotID: "original-catalog", ValidationSurfaces: []runtimecontract.RuntimeValidationSurface{{ProofRequirementUnavailabilities: []runtimecontract.RuntimeValidationProofUnavailability{{Requirement: runtimecontract.RuntimeValidationProofRequirement{Hash: binding.RequirementHash}, OriginalDiagnostic: diagnostic, Maintenance: &runtimecontract.RuntimeValidationInputMaintenance{Recipe: original.Recipe, Binding: binding, Files: files}}}}, {ID: "unrelated-CWI-authority-must-stay-owner-only"}}}}}
	before, _ := json.Marshal(source)
	p := inputRevisionForProvider(source)
	raw, _ := json.Marshal(p)
	if strings.Contains(string(raw), "unrelated-CWI-authority") || p.Report != nil || p.Observation == nil || !reflect.DeepEqual(p.Observation.Files, files) || !reflect.DeepEqual(p.Observation.OriginalDiagnostic, diagnostic) {
		t.Fatal("structural projection lost original input/diagnostic or leaked unrelated catalog")
	}
	after, _ := json.Marshal(source)
	if string(before) != string(after) {
		t.Fatal("projection rewrote original owner source")
	}
	p.Observation.Files[0].Content = "mutated"
	p.Observation.OriginalDiagnostic.OriginalMessage = "mutated"
	after, _ = json.Marshal(source)
	if string(before) != string(after) {
		t.Fatal("projection aliases owner authority")
	}
}

func TestInputRevisionCapacityIsExactC3AndTamperingIsRejected(t *testing.T) {
	for _, purpose := range []bool{true, false} {
		request := runtimeSemanticWorkProviderRequestForTest(t, purpose, inputRevisionProviderFixture(t))
		provider, err := runtimeSemanticPlanProviderRequest(request)
		if err != nil {
			t.Fatal(err)
		}
		authority := mustParseSemanticC3(t, provider.PromptContext)
		work := authority.Manifest.ImplementationPurpose
		if !purpose {
			work = authority.Manifest.ProofObligations[0].ImplementationWork
		}
		want := request.SemanticManifest.ProofObligations[0].ImplementationWork.Scope.Request.InputRevision.Capacity()
		if !reflect.DeepEqual(work.InputRevision.Capacity, want) || len(want.Targets) == 0 || want.Targets[0].MaxPostimageBytes != want.RemainingBytes+want.Targets[0].Bytes {
			t.Fatal("missing exact owner-selected replacement capacity")
		}
		work.InputRevision.Capacity.Targets[0].MaxPostimageBytes++
		setSemanticC3(t, provider.PromptContext, authority)
		if validateRuntimeSemanticContextIntegrity(request.SemanticContext, request.SemanticManifest, 0, nil, nil, provider.ContextBudget, provider.PromptContext) == nil {
			t.Fatal("rendered capacity drift passed the sealed C3 gate")
		}
	}
}

func TestInputRevisionAntiOscillationC3RuleAndStablePrefix(t *testing.T) {
	for _, purposeOnly := range []bool{false, true} {
		req := runtimeSemanticWorkProviderRequestForTest(t, purposeOnly, inputRevisionProviderFixture(t))
		provider, err := runtimeSemanticPlanProviderRequest(req)
		if err != nil {
			t.Fatal(err)
		}
		authority := mustParseSemanticC3(t, provider.PromptContext)
		wantTag := "proof_implementation_work"
		if purposeOnly {
			wantTag = "purpose_input_revision"
		}
		if !strings.Contains(authority.OutputInstruction, wantTag) {
			t.Fatalf("C3 outputInstruction missing %s selector (purposeOnly=%v): %q", wantTag, purposeOnly, authority.OutputInstruction)
		}
		c0 := provider.PromptContext.Sections[0].Content
		if !strings.Contains(c0, "read_only_ephemeral_copy") ||
			!strings.Contains(c0, "bounded read-only checks") ||
			!strings.Contains(c0, "unbounded multi-file diffs") {
			t.Fatalf("C0 contract missing WorkspaceMutation/bounded-diagnostic guidance (purposeOnly=%v)", purposeOnly)
		}
		for _, forbidden := range []string{"read-only diff diagnostics", "instead of filename-only"} {
			if strings.Contains(c0, forbidden) {
				t.Fatalf("C0 contract retained contradictory clause %q (purposeOnly=%v)", forbidden, purposeOnly)
			}
		}
	}
}
