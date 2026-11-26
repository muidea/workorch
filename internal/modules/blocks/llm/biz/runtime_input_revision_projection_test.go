package llm

import (
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/muidea/workorch/internal/pkg/common"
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
			var authority runtimeSemanticAuthorityProjection
			if err := json.Unmarshal([]byte(provider.PromptContext.Sections[3].Content), &authority); err != nil {
				t.Fatal(err)
			}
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
			if provider.PromptContext.Sections[3].Content == after.PromptContext.Sections[3].Content {
				t.Fatal("fresh findings omitted from C3")
			}
			projected.InputCoverageRevisionTasks = nil
			corrupt, err := json.Marshal(authority)
			if err != nil {
				t.Fatal(err)
			}
			provider.PromptContext.Sections[3].Content = string(corrupt)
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
		var authority runtimeSemanticAuthorityProjection
		if err := json.Unmarshal([]byte(provider.PromptContext.Sections[3].Content), &authority); err != nil {
			t.Fatal(err)
		}
		work := authority.Manifest.ImplementationPurpose
		if !purpose {
			work = authority.Manifest.ProofObligations[0].ImplementationWork
		}
		want := request.SemanticManifest.ProofObligations[0].ImplementationWork.Scope.Request.InputRevision.Capacity()
		if !reflect.DeepEqual(work.InputRevision.Capacity, want) || len(want.Targets) == 0 || want.Targets[0].MaxPostimageBytes != want.RemainingBytes+want.Targets[0].Bytes {
			t.Fatal("missing exact owner-selected replacement capacity")
		}
		work.InputRevision.Capacity.Targets[0].MaxPostimageBytes++
		raw, err := json.Marshal(authority)
		if err != nil {
			t.Fatal(err)
		}
		provider.PromptContext.Sections[3].Content = string(raw)
		if validateRuntimeSemanticContextIntegrity(request.SemanticContext, request.SemanticManifest, 0, nil, nil, provider.ContextBudget, provider.PromptContext) == nil {
			t.Fatal("rendered capacity drift passed the sealed C3 gate")
		}
	}
}

func TestFailedSourceInputsProjectionCompactExpandAndRenderedIntegrity(t *testing.T) {
	failedBody := strings.Repeat("package delivery\n// failed project lint source\n", 50)
	failedFile := runtimecontract.RuntimeValidationInputReviewFile{
		TargetRef:   "delivery/lint_test.go",
		Content:     failedBody,
		ContentHash: runtimecontract.RuntimeValidationInputContentHash(failedBody),
	}

	t.Run("projection isolation and FileRefs in-place roundtrip", func(t *testing.T) {
		v := inputRevisionProviderFixture(t)
		v.FailedSourceInputs = []runtimecontract.RuntimeValidationInputReviewFile{failedFile}
		v.InputTargetRefs = append(v.InputTargetRefs, failedFile.TargetRef)
		slices.Sort(v.InputTargetRefs)
		v.Report.Checks[0].DependencyTargetRefs = []string{failedFile.TargetRef}
		if err := v.Validate(); err != nil {
			t.Fatal(err)
		}

		p := inputRevisionForProvider(v)
		if !reflect.DeepEqual(p.FailedSourceInputs, v.FailedSourceInputs) {
			t.Fatal("inputRevisionForProvider lost FailedSourceInputs")
		}
		p.FailedSourceInputs[0].Content = "mutated"
		if v.FailedSourceInputs[0].Content == "mutated" {
			t.Fatal("inputRevisionForProvider aliases FailedSourceInputs")
		}

		// Keep primary file short so MarshalJSON compacts FailedSourceInputs[0] at slot index len(Files).
		shortPrimary := "package checks\n"
		p = inputRevisionForProvider(v)
		p.Binding.InputReview.Files[0].Content = shortPrimary
		p.Binding.InputReview.Files[0].ContentHash = runtimecontract.RuntimeValidationInputContentHash(shortPrimary)
		primaryLen := len(p.Binding.InputReview.Files)

		proj := runtimeSemanticAuthorityProjection{
			Schema: json.RawMessage(`{}`),
			WorkContext: &runtimeSemanticWorkProjection{
				Content: &runtimecontract.RuntimeImplementationWorkContent{
					Snapshots: []runtimecontract.TargetSnapshot{{
						TargetRef:    failedFile.TargetRef,
						ContentHash:  failedFile.ContentHash,
						Content:      failedFile.Content,
						ContentState: runtimecontract.SnapshotContentStateComplete,
						Size:         int64(len(failedFile.Content)),
					}},
				},
			},
			Manifest: runtimeSemanticManifestProjection{
				ImplementationPurpose: &runtimeSemanticImplementationWorkProjection{InputRevision: p},
			},
		}
		inline, err := json.Marshal(runtimeSemanticAuthorityInline(proj))
		if err != nil {
			t.Fatal(err)
		}
		raw, err := json.Marshal(proj)
		if err != nil {
			t.Fatal(err)
		}
		var wire runtimeSemanticAuthorityWire
		if err := json.Unmarshal(raw, &wire); err != nil {
			t.Fatal(err)
		}
		foundFailedRef := false
		for _, ref := range wire.SharedFileRefs {
			if ref.Scope == semanticSharedFileScopeInputRevision && ref.Owner == -1 && ref.Slot == primaryLen &&
				wire.SharedFiles[ref.Shared].TargetRef == failedFile.TargetRef && wire.SharedFiles[ref.Shared].ContentHash == failedFile.ContentHash {
				foundFailedRef = true
			}
		}
		if len(wire.SharedFiles) != 2 || len(wire.SharedFileRefs) != 3 || !foundFailedRef || len(raw) >= len(inline) {
			t.Fatalf("FailedSourceInputs not compacted via SharedFileRefs in-place: shared=%d refs=%+v raw=%d inline=%d", len(wire.SharedFiles), wire.SharedFileRefs, len(raw), len(inline))
		}
		var expanded runtimeSemanticAuthorityProjection
		if err := json.Unmarshal(raw, &expanded); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(proj, expanded) {
			t.Fatal("FileRefs expansion on FailedSourceInputs differs from original")
		}

		for _, tamper := range []string{"wrong hash", "wrong target", "mixed inline"} {
			t.Run(tamper, func(t *testing.T) {
				var bad runtimeSemanticAuthorityWire
				_ = json.Unmarshal(raw, &bad)
				switch tamper {
				case "wrong hash":
					bad.WorkContext.Content.Snapshots[0].ContentHash = "wrong-hash"
				case "wrong target":
					bad.WorkContext.Content.Snapshots[0].TargetRef = "other/file_test.go"
				case "mixed inline":
					bad.Manifest.ImplementationPurpose.InputRevision.FailedSourceInputs[0].Content = "inline"
				}
				badBytes, _ := json.Marshal(bad)
				var dst runtimeSemanticAuthorityProjection
				if err := json.Unmarshal(badBytes, &dst); err == nil {
					t.Fatalf("tampered FileRefs for FailedSourceInputs (%s) accepted", tamper)
				}
			})
		}
	})

	for _, purpose := range []bool{true, false} {
		t.Run("rendered integrity "+map[bool]string{true: "purpose", false: "work"}[purpose], func(t *testing.T) {
			baseReq := runtimeSemanticWorkProviderRequestForTest(t, purpose, inputRevisionProviderFixture(t))
			baseProvider, err := runtimeSemanticPlanProviderRequest(baseReq)
			if err != nil {
				t.Fatal(err)
			}

			req := runtimeSemanticWorkProviderRequestForTest(t, purpose, inputRevisionProviderFixture(t))
			ctx := &req.SemanticContext
			work := req.SemanticManifest.ProofObligations[0].ImplementationWork
			scope := work.Scope.Clone()
			rev := scope.Request.InputRevision.Clone()
			rev.FailedSourceInputs = []runtimecontract.RuntimeValidationInputReviewFile{failedFile}
			rev.InputTargetRefs = []string{failedFile.TargetRef, "main.go"}
			slices.Sort(rev.InputTargetRefs)
			rev.Report.Checks[0].DependencyTargetRefs = []string{failedFile.TargetRef}
			item := ctx.DefinitionSeed.CoverageItems[0]
			focus := runtimecontract.RuntimeDefinitionFocus{
				ID: "focus-work", SliceID: item.SliceID, AssessmentScope: item.SourceScope, AssessmentID: item.SourceID, AssessmentText: item.TargetText,
				CoverageWorkItemIDs: []common.CoverageWorkItemID{item.ID}, EvidenceDeclarationRef: "definition/dodItem/" + item.SourceID,
				RequiredEvidenceKinds: []string{runtimecontract.EvidenceKindValidation}, AcceptedStepKinds: []string{runtimecontract.RuntimeBlockKindManagedValidationSession},
				ImplementationWorkPolicy: ctx.Activation.ExecutionContract.ProfileContracts[0].EvidenceRequirements[0].ImplementationWorkPolicy,
			}
			focuses := []runtimecontract.RuntimeDefinitionFocus{focus}
			sources := runtimecontract.RuntimeImplementationWorkScopeSources{
				WorkspaceID:         ctx.WorkspaceID,
				RunID:               ctx.RunID,
				AuthoritySnapshotID: scope.Request.AuthoritySnapshotID,
				Seed:                ctx.DefinitionSeed,
				Focuses:             focuses,
				Profiles:            ctx.Activation.ExecutionContract.ProfileContracts,
				CoverageWorkItemID:  scope.Request.CoverageWorkItemID,
				ManifestBinding:     scope.Request.ManifestBinding,
				InputRevision:       rev,
			}
			scopeRequest, err := sources.Compile()
			if err != nil {
				t.Fatal(err)
			}
			scope.Request = scopeRequest
			scope.Selection.PrerequisiteID = scopeRequest.RequestID
			scope.Selection.SnapshotID = runtimecontract.StableRuntimeTargetSelectionSnapshotID(scope.Selection)
			scope.Observation.PrerequisiteID = scopeRequest.RequestID
			scope.Observation.ContentHash = scope.Selection.SnapshotID
			scope.Observation.ObservationID = runtimecontract.StableRuntimePrerequisiteObservationID(scope.Observation)

			var manifest runtimecontract.RuntimeSemanticPlanManifest
			if purpose {
				manifest, err = runtimecontract.CompileRuntimeSemanticImplementationPurposeManifest(ctx.WorkspaceID, ctx.RunID, ctx.Definition, ctx.DefinitionSeed, focuses, ctx.Activation.ExecutionContract, req.SemanticManifest.OwnerCatalogs, runtimecontract.RuntimeImplementationWorkScopePreview{Request: scopeRequest, Observation: &scope}, nil)
			} else {
				round := runtimecontract.RuntimeImplementationWorkRound{
					WorkspaceID: ctx.WorkspaceID, RunID: ctx.RunID,
					StartupInputHash: ctx.Definition.StartupInputHash, DefinitionSeedHash: ctx.DefinitionSeed.Hash,
					CoverageWorkItemID: scopeRequest.CoverageWorkItemID, PolicyHash: runtimecontract.StableRuntimeImplementationWorkPolicyHash(scopeRequest.Policy),
					Ordinal: 1, ScopeRequest: scopeRequest, ScopeObservation: &scope,
				}
				round.Hash = runtimecontract.StableRuntimeImplementationWorkRoundHash(round)
				manifest, err = runtimecontract.CompileRuntimeSemanticPlanManifestForImplementationWork(ctx.WorkspaceID, ctx.RunID, ctx.Definition, ctx.DefinitionSeed, focuses, ctx.Activation.ExecutionContract, req.SemanticManifest.OwnerCatalogs, round)
			}
			if err != nil {
				t.Fatal(err)
			}
			req.SemanticManifest = manifest
			ctx.WorkContext.Content = scope.Content.Clone()
			ctx.CoverageProgress, err = runtimecontract.BuildRuntimeSemanticCoverageProgress(*ctx, manifest, runtimecontract.RuntimeFacts{WorkspaceID: ctx.WorkspaceID, RunID: ctx.RunID, DefinitionRevision: ctx.Definition.Revision, DefinitionSeed: ctx.DefinitionSeed, EvidenceRevision: "evidence-1", Coverage: runtimecontract.InitialRuntimeCoverageFacts(ctx.DefinitionSeed.CoverageItems)}, 1)
			if err != nil {
				t.Fatal(err)
			}
			ctx.ExecutionHistory, err = runtimecontract.BuildRuntimeSemanticExecutionHistory(*ctx, manifest, 0, nil)
			if err != nil {
				t.Fatal(err)
			}
			budget, err := runtimecontract.BuildRuntimeExecutionBudgetView(ctx.WorkspaceID, ctx.RunID, 1, runtimecontract.RuntimeExecutionBudgetLedger{Policy: runtimecontract.DefaultRuntimeExecutionBudgetPolicy()}, "", "")
			if err != nil {
				t.Fatal(err)
			}
			ctx.ExecutionBudget, err = runtimecontract.BuildRuntimeSemanticExecutionBudget(*ctx, manifest, budget, nil, nil)
			if err != nil {
				t.Fatal(err)
			}

			provider, err := runtimeSemanticPlanProviderRequest(req)
			if err != nil {
				t.Fatal(err)
			}
			if err := validateRuntimeSemanticContextIntegrity(req.SemanticContext, req.SemanticManifest, 0, nil, nil, provider.ContextBudget, provider.PromptContext); err != nil {
				t.Fatalf("Rendered integrity failed with FailedSourceInputs: %v", err)
			}
			for i := 0; i < 3; i++ {
				if provider.PromptContext.Sections[i].Content != baseProvider.PromptContext.Sections[i].Content {
					t.Fatalf("FailedSourceInputs drifted stable section C%d", i)
				}
			}

			var authority runtimeSemanticAuthorityProjection
			if err := json.Unmarshal([]byte(provider.PromptContext.Sections[3].Content), &authority); err != nil {
				t.Fatal(err)
			}
			if purpose {
				authority.Manifest.ImplementationPurpose.InputRevision.FailedSourceInputs[0].Content += "tampered"
			} else {
				authority.Manifest.ProofObligations[0].ImplementationWork.InputRevision.FailedSourceInputs[0].Content += "tampered"
			}
			rawMutated, _ := json.Marshal(authority)
			provider.PromptContext.Sections[3].Content = string(rawMutated)
			if validateRuntimeSemanticContextIntegrity(req.SemanticContext, req.SemanticManifest, 0, nil, nil, provider.ContextBudget, provider.PromptContext) == nil {
				t.Fatal("mutated FailedSourceInputs in C3 passed integrity check")
			}
		})
	}
}
