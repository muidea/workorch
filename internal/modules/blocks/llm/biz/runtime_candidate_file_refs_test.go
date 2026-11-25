package llm

import (
	"bytes"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	models "github.com/muidea/workorch/internal/modules/blocks/llm/pkg/models"
	"github.com/muidea/workorch/internal/pkg/common"
	rc "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

// The reference fixture exercises the three independent input roles without
// depending on local docs, a live workspace or provider calls. The full owner
// and renderer admission paths have their own contract fixtures.
func candidateBodyReferenceFixture(t *testing.T, structural bool) (models.RuntimeCandidateRequest, models.ProviderRequest, runtimeCandidateExecutionTailProjection) {
	t.Helper()
	semantic := runtimeSemanticProviderTestRequest(t)
	p, err := runtimeProviderRequest(semantic)
	if err != nil {
		t.Fatal(err)
	}
	file := func(target, body string) rc.RuntimeValidationInputReviewFile {
		body = t.Name() + "\r\n" + body
		return rc.RuntimeValidationInputReviewFile{TargetRef: target, ContentHash: rc.RuntimeValidationInputContentHash(body), Content: body}
	}
	files := []rc.RuntimeValidationInputReviewFile{
		file("generation", strings.Repeat("source corpus\r\n", 1000)),
		file("reviewed", strings.Repeat("完整输入\r\n", 1000)),
		file("work-only", strings.Repeat("work snapshot\n", 1500)),
		file("dependency", "complete unchanged dependency"),
	}
	revision := &rc.RuntimeValidationInputRevision{SourceLogicalRequestID: "original-review", SourceDocumentHash: "original-report", Binding: rc.RuntimeValidationProofRequirementBinding{InputReview: &rc.RuntimeValidationInputReviewSubject{Files: []rc.RuntimeValidationInputReviewFile{files[1]}}}}
	projectedRevision := inputRevisionForProvider(revision)
	if structural {
		// Structural maintenance uses the current owner observation, not the old
		// binding. Keep the old preimage intact and distinct in the request.
		projectedRevision.Binding.InputReview.Files[0] = file("reviewed", "different historical preimage")
		projectedRevision.Observation = &runtimeInputRevisionObservationProjection{ObservationID: "observation", Files: []rc.RuntimeValidationInputReviewFile{files[1]}}
	}
	source := &rc.RuntimeImplementationWorkContent{ProtocolRef: rc.RuntimeImplementationWorkContentV1, ManifestRevision: "tree"}
	for _, f := range files {
		source.Snapshots = append(source.Snapshots, rc.TargetSnapshot{TargetRef: f.TargetRef, ContentHash: f.ContentHash, Content: f.Content, ContentState: rc.SnapshotContentStateComplete, Size: int64(len(f.Content))})
	}
	c := rc.RuntimeCandidateContext{WorkspaceID: semantic.SemanticContext.WorkspaceID, RunID: semantic.SemanticContext.RunID, RequiredState: rc.ConvergenceStateNeedStateChange,
		Focus: rc.CoverageFocus{ID: "focus", CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi"}}, ImplementationWorkContent: source,
		ChangeReview: &rc.RuntimeChangeReviewContext{WorkspaceID: semantic.SemanticContext.WorkspaceID, RunID: semantic.SemanticContext.RunID, Current: files},
	}
	c.Resources.ProviderCeiling = semantic.SemanticContext.ProviderCeiling
	c.Resources.OperationAdmissibilities = []rc.RuntimeOperationAdmissibility{{PrerequisiteID: "catalog", SnapshotID: "snapshot", OwnerModuleID: "owner", ValidationSurfaces: []rc.RuntimeValidationSurface{{ID: "recipe", GenerationContext: &rc.RuntimeValidationGenerationContext{Files: []rc.RuntimeValidationInputReviewFile{files[0]}}, ProofRequirementBindings: []rc.RuntimeValidationProofRequirementBinding{{CoverageWorkItemID: "cwi", RequirementHash: "requirement", RequiredCheckRefs: []string{"check"}}}}}}}
	baseline := file("reviewed", "distinct original before image\r\n")
	op := rc.RuntimeOperation{ID: "original", Kind: rc.StepKindFileEdit, TargetRefs: []string{"reviewed"}, Parameters: []rc.OperationParameter{{Name: "before", String: &baseline.Content}, {Name: "after", String: &files[1].Content}}}
	c.ChangeReview.Changes = []rc.RuntimeChangeReviewOperation{{TargetRef: "reviewed", Operation: op, OperationHash: rc.StableRuntimeOperationHash(op), Baseline: &baseline}}
	m := rc.RuntimeCandidateContractManifest{Hash: "manifest", RequiredOperationSequence: []rc.RuntimeRequiredOperationVariant{{RequirementID: "one", TargetRef: "reviewed"}, {RequirementID: "two", TargetRef: "work-only"}},
		ImplementationWorkingBinding: &rc.RuntimeImplementationWorkingBinding{IntentBinding: &rc.RuntimeImplementationWorkIntentBinding{Source: rc.RuntimeImplementationWorkPurposeChoice{ScopeRequestID: "scope"}, Intent: &rc.RuntimeImplementationIntent{ContentHash: source.Hash()}}},
		Operations:                   []rc.RuntimeCandidateOperationManifest{{Kind: rc.StepKindFileEdit, InputRevision: revision}},
	}
	output := runtimeCandidateOutputContractProjection{OperationContracts: []runtimeCandidateOperationContractProjection{{Kind: rc.StepKindFileEdit, InputRevision: projectedRevision}}}
	authority, _ := json.Marshal(struct {
		Context  runtimeCandidateAuthorityProjection      `json:"context"`
		Output   runtimeCandidateOutputContractProjection `json:"outputContract"`
		Decision struct{ FocusRef string }                `json:"decision"`
	}{runtimeCandidateAuthorityContextProjection(c, m), output, struct{ FocusRef string }{"context.focus"}})
	tail := buildRuntimeCandidateExecutionTailProjection(c, 0, nil, m, nil)
	before, _ := json.Marshal(tail)
	compactRuntimeCandidateFiles(&tail, runtimeCandidateAuthorityBodySources(output, runtimeCandidateApplicableGenerationContexts(c, m)))
	raw, _ := json.Marshal(tail)
	p.PromptContext.Sections[3].ID, p.PromptContext.Sections[3].Content = "C3.runtime-authority", string(authority)
	p.PromptContext.Sections[4].ID, p.PromptContext.Sections[4].Content = "C4.execution-tail", string(raw)
	var original runtimeCandidateExecutionTailProjection
	if err := json.Unmarshal(before, &original); err != nil {
		t.Fatal(err)
	}
	r := models.RuntimeCandidateRequest{DocumentKind: rc.RuntimeProviderDocumentOperations, CandidateContext: c, CandidateManifest: m}
	// The semantic fixture stores its definition in the semantic context.
	r.DefinitionContext = semantic.SemanticContext.Definition
	return r, p, original
}

func TestCandidateRequestLocalBodiesRoundtripAndAccounting(t *testing.T) {
	for _, structural := range []bool{false, true} {
		t.Run(map[bool]string{false: "semantic-review", true: "owner-observation"}[structural], func(t *testing.T) {
			t.Parallel()
			r, p, original := candidateBodyReferenceFixture(t, structural)
			var tail runtimeCandidateExecutionTailProjection
			json.Unmarshal([]byte(p.PromptContext.Sections[4].Content), &tail)
			if len(tail.WorkFileRefs) != 1 || len(tail.ChangeReviewFileRefs) != 3 || len(tail.ChangeReviewValueRefs) == 0 {
				t.Fatal("three input roles did not share exact bodies", tail.WorkFileRefs, tail.ChangeReviewFileRefs)
			}
			if len(tail.ImplementationWorkContent.Snapshots) != 2 || len(tail.ChangeReview.Current) != 4 || len(r.CandidateContext.ImplementationWorkContent.Snapshots) != 4 {
				t.Fatal("selected work targets changed review/dependency scope")
			}
			if err := expandRuntimeCandidateFiles(&tail, p.PromptContext); err != nil {
				t.Fatal(err)
			}
			for _, ch := range tail.ChangeReview.Changes {
				if rc.StableRuntimeOperationHash(ch.Operation) != ch.OperationHash {
					t.Fatal("historical operation or preimage changed")
				}
			}
			count := len(tail.WorkFileRefs) + len(tail.ChangeReviewFileRefs) + len(tail.ChangeReviewBaselineRefs) + len(tail.ChangeReviewValueRefs)
			tail.WorkFileRefs, tail.ChangeReviewFileRefs, tail.ChangeReviewBaselineRefs, tail.ChangeReviewValueRefs, tail.ReferenceRule = nil, nil, nil, nil, ""
			if !reflect.DeepEqual(tail, original) {
				t.Fatal("local reuse changed full original values")
			}
			expanded, _ := json.Marshal(original)
			metrics := runtimeProviderContextSectionMetrics(p.PromptContext.Sections[4], p.PromptContext)
			if metrics.LocalReferences != count || metrics.ExpandedBytes != len(expanded) || metrics.BodyBytes != len(p.PromptContext.Sections[4].Content) || metrics.ExpandedBytes <= metrics.BodyBytes {
				t.Fatal("request accounting did not use the same expansion", metrics)
			}
			if _, err := runtimeCandidateExecutionTailForIntegrity(r.CandidateContext, r.CandidateManifest, p.PromptContext); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestCandidateRequestLocalBodiesRejectBrokenReferences(t *testing.T) {
	for _, name := range []string{"missing-C3", "duplicate-C3", "missing-source", "wrong-target", "wrong-hash", "changed-source", "work-cycle", "review-cycle", "duplicate-work", "duplicate-review", "mixed-work", "lost-work-ref", "lost-review-ref", "lost-value-ref", "foreign-source", "unknown-rule"} {
		t.Run(name, func(t *testing.T) {
			r, p, _ := candidateBodyReferenceFixture(t, false)
			var tail runtimeCandidateExecutionTailProjection
			json.Unmarshal([]byte(p.PromptContext.Sections[4].Content), &tail)
			switch name {
			case "missing-C3":
				p.PromptContext.Sections[3].ID = "absent"
			case "duplicate-C3":
				p.PromptContext.Sections = append(p.PromptContext.Sections, p.PromptContext.Sections[3])
			case "missing-source":
				p.PromptContext.Sections[3].Content = `{}`
			case "wrong-target":
				tail.ImplementationWorkContent.Snapshots[0].TargetRef = "foreign"
			case "wrong-hash":
				tail.ImplementationWorkContent.Snapshots[0].ContentHash = "foreign"
			case "changed-source":
				p.PromptContext.Sections[3].Content = strings.ReplaceAll(p.PromptContext.Sections[3].Content, "完整输入", "篡改输入")
			case "work-cycle":
				tail.WorkFileRefs[0].Source = "C4.implementationWorkContent.snapshots[0].Content"
			case "review-cycle":
				tail.ChangeReviewFileRefs[0].Source = "C4.changeReview.current[0].content"
			case "duplicate-work":
				tail.WorkFileRefs = append(tail.WorkFileRefs, tail.WorkFileRefs[0])
			case "duplicate-review":
				tail.ChangeReviewFileRefs = append(tail.ChangeReviewFileRefs, tail.ChangeReviewFileRefs[0])
			case "mixed-work":
				tail.ImplementationWorkContent.Snapshots[0].Content = "also inline"
			case "lost-work-ref":
				tail.WorkFileRefs, tail.ReferenceRule = nil, ""
			case "lost-review-ref":
				tail.ChangeReviewFileRefs = nil
			case "lost-value-ref":
				tail.ChangeReviewValueRefs = nil
			case "foreign-source":
				tail.WorkFileRefs[0].Source = "other-workspace/C3/input"
			case "unknown-rule":
				tail.ReferenceRule = "unrecognized"
			}
			raw, _ := json.Marshal(tail)
			p.PromptContext.Sections[4].Content = string(raw)
			if validateRuntimeCandidateContextIntegrity(r.DefinitionContext, r.CandidateContext, r.CandidateManifest, 0, nil, p.ContextBudget, p.PromptContext) == nil {
				t.Fatal("corrupt encoding admitted", name)
			}
		})
	}
}

func TestCandidateRevisionSourcesRejectRehashedOrForeignOriginals(t *testing.T) {
	r, p, _ := candidateBodyReferenceFixture(t, false)
	if err := validateRuntimeCandidateContextIntegrity(r.DefinitionContext, r.CandidateContext, r.CandidateManifest, 0, nil, p.ContextBudget, p.PromptContext); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"body-and-hash", "report", "recipe", "logical", "scope", "owner", "unexpected"} {
		t.Run(name, func(t *testing.T) {
			var authority struct {
				Output runtimeCandidateOutputContractProjection `json:"outputContract"`
			}
			json.Unmarshal([]byte(p.PromptContext.Sections[3].Content), &authority)
			v := authority.Output.OperationContracts[0].InputRevision
			switch name {
			case "body-and-hash":
				v.Binding.InputReview.Files[0].Content += "new"
				v.Binding.InputReview.Files[0].ContentHash = rc.RuntimeValidationInputContentHash(v.Binding.InputReview.Files[0].Content)
			case "report":
				v.Report = &rc.RuntimeValidationInputReview{Checks: []rc.RuntimeValidationInputCheckReview{{Reason: "changed semantic finding"}}}
			case "recipe":
				v.Recipe = &rc.RuntimeValidationRecipe{TimeoutMillis: 600000}
			case "logical":
				v.SourceLogicalRequestID = "foreign-review"
			case "scope":
				v.InputTargetRefs = []string{"another-input"}
			case "owner":
				authority.Output.OperationContracts[0].OwnerModuleID = "foreign-owner"
			case "unexpected":
				authority.Output.OperationContracts = append(authority.Output.OperationContracts, authority.Output.OperationContracts[0])
			}
			if runtimeCandidateInputRevisionSourcesMatch(r.CandidateManifest, authority.Output.OperationContracts) {
				t.Fatal("rendered original replaced sealed source", name)
			}
		})
	}
}

func TestCandidateLocalReferencesFreezeCorrectionAndRecovery(t *testing.T) {
	r, p, _ := candidateBodyReferenceFixture(t, false)
	r.StablePrefixHash = rc.StableRuntimeCandidatePrefixHashWithExecutionContract(r.DefinitionContext, r.CandidateContext.Activation.ExecutionContract)
	e := rc.RuntimeExpectedDocumentContract{SchemaVersion: rc.RuntimeExpectedDocumentSchemaCurrent, DocumentKind: r.DocumentKind, OperationsContextEncoding: rc.RuntimeOperationsContextEncoding, ManifestHash: r.CandidateManifest.Hash, WireContractHash: "sealed-wire", LogicalRequestID: "request", StablePrefixHash: r.StablePrefixHash, MaxOutputTokens: r.CandidateContext.Resources.ProviderCeiling.EffectiveMaxOutputTokens, MaxRecoveryAttempts: 1}
	e.Hash = rc.StableRuntimeExpectedDocumentHash(e)
	r.ExpectedDocument, r.RequestIdentity.LogicalRequestID = &e, e.LogicalRequestID
	small := r
	ceiling := *r.CandidateContext.Resources.ProviderCeiling
	ceiling.MaxBytes = 1000
	small.CandidateContext.Resources.ProviderCeiling = &ceiling
	if _, _, err := freezeRuntimeProviderInput(small, p); err == nil || !strings.Contains(err.Error(), "exceeds sealed ceiling") {
		t.Fatal("genuine capacity failure was relaxed", err)
	}
	raw, ref, err := freezeRuntimeProviderInput(r, p)
	if err != nil {
		t.Fatal(err)
	}
	r.FrozenInput, r.FrozenInputRef = raw, ref
	first, err := runtimeProviderRequestForSubmission(r)
	if err != nil {
		t.Fatal(err)
	}
	stale := r
	newContract := e.Clone()
	newContract.ManifestHash = "new-revision-manifest"
	newContract.Hash = rc.StableRuntimeExpectedDocumentHash(newContract)
	stale.ExpectedDocument = &newContract
	if _, err := runtimeProviderRequestForSubmission(stale); err == nil {
		t.Fatal("old frozen bytes accepted for a new manifest revision")
	}
	// Recovery consumes only the original frozen wire; current observations
	// cannot replace its source, despite a matching path in the new workspace.
	for _, foreign := range []bool{false, true} {
		current := r
		current.CandidateContext.ChangeReview = r.CandidateContext.ChangeReview.Clone()
		current.CandidateContext.ChangeReview.Current[0].Content = "new observation"
		if foreign {
			current.CandidateContext.WorkspaceID = "foreign"
		}
		restored, err := runtimeProviderRequestForSubmission(current)
		if foreign {
			if err == nil {
				t.Fatal("foreign frozen request admitted")
			}
		} else if err != nil || !bytes.Equal(responsesWireInputForRequest(&restored), responsesWireInputForRequest(&first)) {
			t.Fatal("recovery re-rendered body references", err)
		}
	}
	r.BaseFrozenInput, r.BaseFrozenInputRef = raw, ref
	e = e.Clone()
	e.CorrectionAttempt = 1
	e.LogicalRequestID = "correction"
	e.Hash = rc.StableRuntimeExpectedDocumentHash(e)
	r.ExpectedDocument, r.RequestIdentity.LogicalRequestID = &e, e.LogicalRequestID
	// Correcting C4 composes with the actual old C3. A new source layout must
	// not silently replace that prefix, and refs into it must still resolve.
	p.PromptContext.Sections[3].Content = `{}`
	corrected, correctedRef, err := freezeRuntimeProviderInput(r, p)
	if err != nil {
		t.Fatal(err)
	}
	r.FrozenInput, r.FrozenInputRef = corrected, correctedRef
	restored, err := runtimeProviderRequestForSubmission(r)
	if err != nil || restored.PromptContext.Sections[3].Content != first.PromptContext.Sections[3].Content || restored.PromptContext.Sections[4].Content != first.PromptContext.Sections[4].Content {
		t.Fatal("correction did not preserve local source composition", err)
	}
	var broken runtimeCandidateExecutionTailProjection
	json.Unmarshal([]byte(p.PromptContext.Sections[4].Content), &broken)
	broken.WorkFileRefs[0].Source = "C3.outputContract.operationContracts[1].inputRevision.Binding.InputReview.Files[0].content"
	bad, _ := json.Marshal(broken)
	p.PromptContext.Sections[4].Content = string(bad)
	if _, _, err := freezeRuntimeProviderInput(r, p); err == nil {
		t.Fatal("correction reference into fresh/foreign source admitted")
	}
}

func TestCandidateCorrectionConsumesOriginalFrozenProjection(t *testing.T) {
	r, p, _ := candidateBodyReferenceFixture(t, false)
	r.StablePrefixHash = rc.StableRuntimeCandidatePrefixHashWithExecutionContract(r.DefinitionContext, r.CandidateContext.Activation.ExecutionContract)
	e := rc.RuntimeExpectedDocumentContract{SchemaVersion: rc.RuntimeExpectedDocumentSchemaCurrent, DocumentKind: r.DocumentKind, OperationsContextEncoding: rc.RuntimeOperationsContextEncoding, ManifestHash: r.CandidateManifest.Hash, WireContractHash: "sealed-wire", LogicalRequestID: "request", StablePrefixHash: r.StablePrefixHash, MaxOutputTokens: r.CandidateContext.Resources.ProviderCeiling.EffectiveMaxOutputTokens, MaxRecoveryAttempts: 1}
	e.Hash = rc.StableRuntimeExpectedDocumentHash(e)
	r.ExpectedDocument, r.RequestIdentity.LogicalRequestID = &e, e.LogicalRequestID
	raw, _, err := freezeRuntimeProviderInput(r, p)
	if err != nil {
		t.Fatal(err)
	}
	// Represent a committed source whose renderer did not include the newly
	// derived capacity view. No old renderer or alternate protocol is loaded:
	// recovery/correction must consume exactly this owner-referenced original.
	var original runtimeFrozenProviderInput
	if err := json.Unmarshal(raw, &original); err != nil {
		t.Fatal(err)
	}
	var authority map[string]json.RawMessage
	json.Unmarshal([]byte(original.Request.PromptContext.Sections[3].Content), &authority)
	var output runtimeCandidateOutputContractProjection
	json.Unmarshal(authority["outputContract"], &output)
	encoded, _ := json.Marshal(output)
	var tree map[string]any
	json.Unmarshal(encoded, &tree)
	delete(tree["operationContracts"].([]any)[0].(map[string]any)["inputRevision"].(map[string]any), "Capacity")
	authority["outputContract"], _ = json.Marshal(tree)
	body, _ := json.Marshal(authority)
	original.Request.PromptContext.Sections[3].Content = string(body)
	var messages []responsesInputMessage
	json.Unmarshal(original.Messages, &messages)
	messages[3].Content = messages[3].Content[:1]
	messages[3].Content[0].Text = "### " + original.Request.PromptContext.Sections[3].ID + "\n" + string(body)
	original.Messages, _ = json.Marshal(messages)
	raw, _ = json.Marshal(original)
	ref := &rc.RuntimeProviderInputRef{Hash: rc.RuntimeProviderInputHash(raw), Bytes: len(raw)}
	r.FrozenInput, r.FrozenInputRef = raw, ref
	if _, err := runtimeProviderRequestForSubmission(r); err != nil {
		t.Fatal("original input could not be submitted without rendering", err)
	}
	r.BaseFrozenInput, r.BaseFrozenInputRef = raw, ref
	e = e.Clone()
	e.CorrectionAttempt, e.LogicalRequestID = 1, "correction"
	e.Hash = rc.StableRuntimeExpectedDocumentHash(e)
	r.ExpectedDocument, r.RequestIdentity.LogicalRequestID = &e, e.LogicalRequestID
	corrected, correctedRef, err := freezeRuntimeProviderInput(r, p)
	if err != nil {
		t.Fatal("correction rejudged committed C3 with the current projection", err)
	}
	r.FrozenInput, r.FrozenInputRef = corrected, correctedRef
	restored, err := runtimeProviderRequestForSubmission(r)
	if err != nil || restored.PromptContext.Sections[3].Content != string(body) {
		t.Fatal("correction replaced the original prefix", err)
	}
	var tail runtimeCandidateExecutionTailProjection
	json.Unmarshal([]byte(p.PromptContext.Sections[4].Content), &tail)
	tail.ChangeReview.Current[0].ContentHash = "tampered"
	broken, _ := json.Marshal(tail)
	p.PromptContext.Sections[4].Content = string(broken)
	if _, _, err := freezeRuntimeProviderInput(r, p); err == nil {
		t.Fatal("new correction tail bypassed original source integrity")
	}
}

func TestRuntimeCandidateTargetSnapshotRefsDeduplicateAndPreserveFailureLocations(t *testing.T) {
	r, p, _ := candidateBodyReferenceFixture(t, false)
	genFile := r.CandidateContext.Resources.OperationAdmissibilities[0].ValidationSurfaces[0].GenerationContext.Files[0]
	var authority struct {
		Context        runtimeCandidateAuthorityProjection      `json:"context"`
		OutputContract runtimeCandidateOutputContractProjection `json:"outputContract"`
		Decision       struct{ FocusRef string }                `json:"decision"`
	}
	if err := json.Unmarshal([]byte(p.PromptContext.Sections[3].Content), &authority); err != nil {
		t.Fatal(err)
	}
	authority.Context.Resources.TargetSnapshots = []rc.TargetSnapshot{
		{TargetRef: genFile.TargetRef, ContentHash: genFile.ContentHash, Content: genFile.Content, ContentState: rc.SnapshotContentStateComplete, Size: int64(len(genFile.Content))},
		{TargetRef: "distinct.go", ContentHash: rc.RuntimeValidationInputContentHash("package distinct\n"), Content: "package distinct\n", ContentState: rc.SnapshotContentStateComplete, Size: 17},
	}
	compactRuntimeCandidateAuthorityTargetSnapshots(&authority.Context, authority.OutputContract)
	if len(authority.Context.Resources.TargetSnapshotRefs) != 1 || authority.Context.Resources.TargetSnapshotRefs[0].Snapshot != 0 || authority.Context.Resources.TargetSnapshotRefs[0].Source == "" {
		t.Fatalf("expected TargetSnapshotRefs to deduplicate snapshot 0 against validationGenerationContexts, got %+v", authority.Context.Resources.TargetSnapshotRefs)
	}
	if len(authority.Context.Resources.TargetSnapshots) != 2 || authority.Context.Resources.TargetSnapshots[0].Content != "" || authority.Context.Resources.TargetSnapshots[1].Content != "package distinct\n" {
		t.Fatalf("expected snapshot 0 content compacted and snapshot 1 retained inline, got %+v", authority.Context.Resources.TargetSnapshots)
	}
	compacted, _ := json.Marshal(authority)
	p.PromptContext.Sections[3].Content = string(compacted)
	var expanded runtimeCandidateAuthorityProjection
	if err := json.Unmarshal([]byte(compacted), &struct {
		Context *runtimeCandidateAuthorityProjection `json:"context"`
	}{&expanded}); err != nil {
		t.Fatal(err)
	}
	if err := expandRuntimeCandidateAuthorityTargetSnapshots(&expanded, authority.OutputContract); err != nil {
		t.Fatalf("expandRuntimeCandidateAuthorityTargetSnapshots failed: %v", err)
	}
	if expanded.Resources.TargetSnapshots[0].Content != genFile.Content {
		t.Fatal("expanded TargetSnapshots[0].Content did not match exact generation corpus content")
	}
	projectedFailure := runtimeProviderSafeFailure(&rc.FailureFact{
		Code:  "validation_project_stage_failed",
		Class: rc.FailureClassBuildFailure,
		ValidationDiagnostic: &rc.ValidationFailureDiagnostic{
			Class:      rc.ValidationDiagnosticBuildFailed,
			OwnerCode:  "source_compile_failed",
			TargetRefs: []string{genFile.TargetRef},
			FailureLocations: []rc.RuntimeValidationFailureLocation{
				{TargetRef: genFile.TargetRef, Line: 12, Column: 5, Message: "undefined symbol"},
			},
		},
	})
	rawFailure, _ := json.Marshal(projectedFailure)
	if !strings.Contains(string(rawFailure), "undefined symbol") || !strings.Contains(string(rawFailure), `"line":12`) {
		t.Fatalf("expected FailureLocations in failure projection, got %s", rawFailure)
	}
	r.CandidateContext.Resources.TargetSnapshots = []rc.TargetSnapshot{
		{TargetRef: genFile.TargetRef, ContentHash: genFile.ContentHash, Content: genFile.Content, ContentState: rc.SnapshotContentStateComplete, Size: int64(len(genFile.Content))},
		{TargetRef: "distinct.go", ContentHash: rc.RuntimeValidationInputContentHash("package distinct\n"), Content: "package distinct\n", ContentState: rc.SnapshotContentStateComplete, Size: 17},
	}
	if err := validateRuntimeCandidateContextIntegrity(r.DefinitionContext, r.CandidateContext, r.CandidateManifest, r.CandidateAttempt, r.CandidateCorrectionObservation, p.ContextBudget, p.PromptContext); err != nil {
		t.Fatalf("valid compacted C3 failed integrity check: %v", err)
	}
	authority.Context.Resources.TargetSnapshotRefs[0].Source = "C3.context.resources.targetSnapshots[0].Content"
	tampered, _ := json.Marshal(authority)
	p.PromptContext.Sections[3].Content = string(tampered)
	if err := validateRuntimeCandidateContextIntegrity(r.DefinitionContext, r.CandidateContext, r.CandidateManifest, r.CandidateAttempt, r.CandidateCorrectionObservation, p.ContextBudget, p.PromptContext); err == nil {
		t.Fatal("expected self-referential TargetSnapshotRefs source to fail integrity check")
	}
}

func TestCandidateChangeReviewBaselinesCompactLosslesslyAcrossDispatches(t *testing.T) {
	r, p, _ := candidateBodyReferenceFixture(t, false)
	v1 := strings.Repeat("initial large implementation\r\n", 150)
	v2 := strings.Repeat("revised large implementation\r\n", 150)
	v1Hash := rc.RuntimeValidationInputContentHash(v1)
	v2Hash := rc.RuntimeValidationInputContentHash(v2)
	target := r.CandidateContext.ChangeReview.Current[1].TargetRef
	currentBody := r.CandidateContext.ChangeReview.Current[1].Content
	currentHash := r.CandidateContext.ChangeReview.Current[1].ContentHash
	op0 := rc.RuntimeOperation{ID: "op-0", Kind: rc.StepKindFileWrite, TargetRefs: []string{target}, Parameters: []rc.OperationParameter{{Name: "content", String: &v1}}}
	op1 := rc.RuntimeOperation{ID: "op-1", Kind: rc.StepKindFileEdit, TargetRefs: []string{target}, Parameters: []rc.OperationParameter{{Name: "oldText", String: &v1}, {Name: "newText", String: &v2}}}
	op2 := rc.RuntimeOperation{ID: "op-2", Kind: rc.StepKindFileEdit, TargetRefs: []string{target}, Parameters: []rc.OperationParameter{{Name: "oldText", String: &v2}, {Name: "newText", String: &currentBody}}}
	r.CandidateContext.ChangeReview.Changes = []rc.RuntimeChangeReviewOperation{
		{TargetRef: target, OperationID: op0.ID, Operation: op0, OperationHash: rc.StableRuntimeOperationHash(op0), AfterHash: v1Hash},
		{TargetRef: target, OperationID: op1.ID, Operation: op1, OperationHash: rc.StableRuntimeOperationHash(op1), BeforeHash: v1Hash, AfterHash: v2Hash, Baseline: &rc.RuntimeValidationInputReviewFile{TargetRef: target, Content: v1, ContentHash: v1Hash}},
		{TargetRef: target, OperationID: op2.ID, Operation: op2, OperationHash: rc.StableRuntimeOperationHash(op2), BeforeHash: v2Hash, AfterHash: currentHash, Baseline: &rc.RuntimeValidationInputReviewFile{TargetRef: target, Content: v2, ContentHash: v2Hash}},
	}
	originalTail := buildRuntimeCandidateExecutionTailProjection(r.CandidateContext, 0, nil, r.CandidateManifest, nil)
	compactTail := buildRuntimeCandidateExecutionTailProjection(r.CandidateContext, 0, nil, r.CandidateManifest, nil)
	output := runtimeCandidateOutputContractProjection{OperationContracts: []runtimeCandidateOperationContractProjection{{Kind: rc.StepKindFileEdit, InputRevision: inputRevisionForProvider(r.CandidateManifest.Operations[0].InputRevision)}}}
	compactRuntimeCandidateFiles(&compactTail, runtimeCandidateAuthorityBodySources(output, runtimeCandidateApplicableGenerationContexts(r.CandidateContext, r.CandidateManifest)))
	if len(compactTail.ChangeReviewBaselineRefs) != 2 ||
		compactTail.ChangeReviewBaselineRefs[0].Change != 1 || compactTail.ChangeReviewBaselineRefs[0].SourceKind != "parameter" || compactTail.ChangeReviewBaselineRefs[0].SourceIndex != 0 || compactTail.ChangeReviewBaselineRefs[0].SourceParameter != 0 ||
		compactTail.ChangeReviewBaselineRefs[1].Change != 2 || compactTail.ChangeReviewBaselineRefs[1].SourceKind != "parameter" || compactTail.ChangeReviewBaselineRefs[1].SourceIndex != 1 || compactTail.ChangeReviewBaselineRefs[1].SourceParameter != 1 {
		t.Fatalf("expected baselines 1 and 2 to reference prior operation parameters, got %+v", compactTail.ChangeReviewBaselineRefs)
	}
	rawTail, _ := json.Marshal(compactTail)
	p.PromptContext.Sections[4].Content = string(rawTail)
	if err := validateRuntimeCandidateContextIntegrity(r.DefinitionContext, r.CandidateContext, r.CandidateManifest, 0, nil, p.ContextBudget, p.PromptContext); err != nil {
		t.Fatalf("valid baseline ref tail failed integrity check: %v", err)
	}
	expanded, err := runtimeCandidateExecutionTailForIntegrity(r.CandidateContext, r.CandidateManifest, p.PromptContext)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(expanded.ChangeReview, originalTail.ChangeReview) {
		t.Fatal("expanded candidate changeReview differs from original")
	}
	compactTail.ChangeReviewBaselineRefs[0].SourceIndex = compactTail.ChangeReviewBaselineRefs[0].Change
	tamperedRaw, _ := json.Marshal(compactTail)
	p.PromptContext.Sections[4].Content = string(tamperedRaw)
	if err := validateRuntimeCandidateContextIntegrity(r.DefinitionContext, r.CandidateContext, r.CandidateManifest, 0, nil, p.ContextBudget, p.PromptContext); err == nil {
		t.Fatal("expected cyclic baseline ref to fail integrity check")
	}
}

func TestCandidateFailedSourceInputsBodyRefRoundtripAndOperationRule(t *testing.T) {
	r, p, _ := candidateBodyReferenceFixture(t, false)
	failedTarget := "delivery/lint_test.go"
	failedBody := strings.Repeat("package delivery\n// failed project lint source\r\n", 10)
	failedFile := rc.RuntimeValidationInputReviewFile{
		TargetRef:   failedTarget,
		Content:     failedBody,
		ContentHash: rc.RuntimeValidationInputContentHash(failedBody),
	}

	withoutFailed := runtimeCandidateOperationContractsForManifest(r.CandidateManifest.Operations, rc.RuntimeCandidateWireContract{})
	for _, rule := range withoutFailed[0].Rules {
		if strings.Contains(rule, "inputRevision.failedSourceInputs") {
			t.Fatalf("unexpected failedSourceInputs rule when FailedSourceInputs is empty: %s", rule)
		}
	}

	revWithFailed := r.CandidateManifest.Operations[0].InputRevision.Clone()
	revWithFailed.FailedSourceInputs = []rc.RuntimeValidationInputReviewFile{failedFile}
	revWithFailed.InputTargetRefs = append(revWithFailed.InputTargetRefs, failedTarget)
	revWithFailed.Report.Checks = []rc.RuntimeValidationInputCheckReview{{
		RequiredCheckRef:     "check-1",
		Conclusion:           rc.RuntimeValidationInputConflict,
		Reason:               "project test failed",
		InputTargetRefs:      []string{revWithFailed.Binding.InputReview.Files[0].TargetRef},
		DependencyTargetRefs: []string{failedTarget},
	}}
	manifests := []rc.RuntimeCandidateOperationManifest{{
		Kind:          r.CandidateManifest.Operations[0].Kind,
		OwnerModuleID: r.CandidateManifest.Operations[0].OwnerModuleID,
		Target:        r.CandidateManifest.Operations[0].Target,
		InputRevision: revWithFailed,
	}}

	withFailed := runtimeCandidateOperationContractsForManifest(manifests, rc.RuntimeCandidateWireContract{})
	hasRule := false
	for _, rule := range withFailed[0].Rules {
		if strings.Contains(rule, "inputRevision.failedSourceInputs") {
			hasRule = true
		}
	}
	if !hasRule {
		t.Fatal("missing inputRevision.failedSourceInputs rule when FailedSourceInputs is non-empty")
	}

	output := runtimeCandidateOutputContractProjection{OperationContracts: withFailed}
	sources := runtimeCandidateAuthorityBodySources(output, nil)
	wantSource := "C3.outputContract.operationContracts[0].inputRevision.failedSourceInputs[0].content"
	foundSource := false
	for _, src := range sources {
		if src.ref == wantSource && reflect.DeepEqual(src.file, failedFile) {
			foundSource = true
		}
	}
	if !foundSource {
		t.Fatalf("runtimeCandidateAuthorityBodySources omitted FailedSourceInputs source %s: %+v", wantSource, sources)
	}

	r.CandidateContext.ImplementationWorkContent.Snapshots = []rc.TargetSnapshot{{
		TargetRef:    failedFile.TargetRef,
		ContentHash:  failedFile.ContentHash,
		Content:      failedFile.Content,
		ContentState: rc.SnapshotContentStateComplete,
		Size:         int64(len(failedFile.Content)),
	}}
	bindingCopy := r.CandidateManifest.ImplementationWorkingBinding.Clone()
	intentCopy := bindingCopy.IntentBinding.Intent.Clone()
	intentCopy.ContentHash = r.CandidateContext.ImplementationWorkContent.Hash()
	bindingCopy.IntentBinding.Intent = intentCopy
	manifestForTail := r.CandidateManifest
	manifestForTail.ImplementationWorkingBinding = &bindingCopy
	manifestForTail.RequiredOperationSequence = []rc.RuntimeRequiredOperationVariant{{RequirementID: "one", TargetRef: failedFile.TargetRef}}
	compactTail := buildRuntimeCandidateExecutionTailProjection(r.CandidateContext, 0, nil, manifestForTail, nil)
	compactRuntimeCandidateFiles(&compactTail, sources)
	if len(compactTail.WorkFileRefs) != 1 || compactTail.WorkFileRefs[0].Source != wantSource || compactTail.ImplementationWorkContent.Snapshots[0].Content != "" {
		t.Fatalf("WorkFileRefs did not compact against FailedSourceInputs source: %+v", compactTail.WorkFileRefs)
	}

	// Render updated C3 outputContract + C4 compacted tail, verify lossless expand and integrity match.
	var c3 struct {
		Context  json.RawMessage                          `json:"context"`
		Decision json.RawMessage                          `json:"decision"`
		Output   runtimeCandidateOutputContractProjection `json:"outputContract"`
	}
	if err := json.Unmarshal([]byte(p.PromptContext.Sections[3].Content), &c3); err != nil {
		t.Fatal(err)
	}
	c3.Output = output
	c3Raw, _ := json.Marshal(c3)
	c4Raw, _ := json.Marshal(compactTail)
	promptCopy := *p.PromptContext
	promptCopy.Sections = append([]models.PromptSection(nil), p.PromptContext.Sections...)
	promptCopy.Sections[3].Content = string(c3Raw)
	promptCopy.Sections[4].Content = string(c4Raw)

	var decodedTail runtimeCandidateExecutionTailProjection
	_ = json.Unmarshal(c4Raw, &decodedTail)
	if err := expandRuntimeCandidateFiles(&decodedTail, &promptCopy); err != nil {
		t.Fatalf("expandRuntimeCandidateFiles failed on FailedSourceInputs source: %v", err)
	}
	if decodedTail.ImplementationWorkContent.Snapshots[0].Content != failedFile.Content {
		t.Fatal("expanded WorkSnapshot content differs from original FailedSourceInputs bytes")
	}

	tempManifest := r.CandidateManifest
	tempManifest.Operations = manifests
	if !runtimeCandidateInputRevisionSourcesMatch(tempManifest, output.OperationContracts) {
		t.Fatal("runtimeCandidateInputRevisionSourcesMatch rejected matching FailedSourceInputs")
	}
	tamperedContracts := append([]runtimeCandidateOperationContractProjection(nil), output.OperationContracts...)
	tamperedRev := inputRevisionForProvider(revWithFailed)
	tamperedRev.FailedSourceInputs[0].Content += "tampered"
	tamperedRev.FailedSourceInputs[0].ContentHash = rc.RuntimeValidationInputContentHash(tamperedRev.FailedSourceInputs[0].Content)
	tamperedContracts[0].InputRevision = tamperedRev
	if runtimeCandidateInputRevisionSourcesMatch(tempManifest, tamperedContracts) {
		t.Fatal("runtimeCandidateInputRevisionSourcesMatch accepted tampered FailedSourceInputs")
	}
}
