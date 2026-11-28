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
func setCandidateFixtureSections(p *models.ProviderRequest, authCtx runtimeCandidateAuthorityProjection, output runtimeCandidateOutputContractProjection, tailJSON string) {
	shared, volatile := splitRuntimeCandidateAuthorityContext(authCtx)
	compactRuntimeCandidateSharedFiles(&shared, &output)
	compactRuntimeCandidateVolatileTargetSnapshots(&volatile, runtimeCandidateSharedFileBodySources(shared.SharedFiles))
	sharedJSON, _ := json.Marshal(shared)
	authority, _ := json.Marshal(struct {
		Context        runtimeCandidateVolatileContextProjection `json:"context"`
		OutputContract runtimeCandidateOutputContractProjection  `json:"outputContract"`
		Decision       struct{ FocusRef string }                 `json:"decision"`
	}{volatile, output, struct{ FocusRef string }{"context.focus"}})
	p.PromptContext.Sections = []models.PromptSection{
		{ID: "C0.runtime-candidate-contract", Role: "system", DisplayOrder: 0, Content: runtimeCandidateContractCatalogCurrent()},
		p.PromptContext.Sections[1],
		p.PromptContext.Sections[2],
		{ID: "C3.runtime-shared-context", Role: "user", DisplayOrder: 3, Content: string(sharedJSON)},
		{ID: "C3.runtime-authority", Role: "user", DisplayOrder: 4, Content: string(authority)},
		{ID: "C4.execution-tail", Role: "user", DisplayOrder: 5, Content: tailJSON},
		p.PromptContext.Sections[len(p.PromptContext.Sections)-1],
	}
}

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
	}
	c.Resources.ProviderCeiling = semantic.SemanticContext.ProviderCeiling
	c.Resources.OperationAdmissibilities = []rc.RuntimeOperationAdmissibility{{PrerequisiteID: "catalog", SnapshotID: "snapshot", OwnerModuleID: "owner", ValidationSurfaces: []rc.RuntimeValidationSurface{{ID: "recipe", GenerationContext: &rc.RuntimeValidationGenerationContext{Files: []rc.RuntimeValidationInputReviewFile{files[0]}}, ProofRequirementBindings: []rc.RuntimeValidationProofRequirementBinding{{CoverageWorkItemID: "cwi", RequirementHash: "requirement", RequiredCheckRefs: []string{"check"}}}}}}}
	m := rc.RuntimeCandidateContractManifest{Hash: "manifest", RequiredOperationSequence: []rc.RuntimeRequiredOperationVariant{{RequirementID: "one", TargetRef: "reviewed"}, {RequirementID: "two", TargetRef: "work-only"}},
		ImplementationWorkingBinding: &rc.RuntimeImplementationWorkingBinding{IntentBinding: &rc.RuntimeImplementationWorkIntentBinding{Source: rc.RuntimeImplementationWorkPurposeChoice{ScopeRequestID: "scope"}, Intent: &rc.RuntimeImplementationIntent{ContentHash: source.Hash()}}},
		Operations:                   []rc.RuntimeCandidateOperationManifest{{Kind: rc.StepKindFileEdit, InputRevision: revision}},
	}
	output := runtimeCandidateOutputContractProjection{OperationContracts: []runtimeCandidateOperationContractProjection{{Kind: rc.StepKindFileEdit, InputRevision: projectedRevision}}}
	authCtx := runtimeCandidateAuthorityContextProjection(c, m)
	sharedForSources, _ := splitRuntimeCandidateAuthorityContext(authCtx)
	outputForSources := output
	compactRuntimeCandidateSharedFiles(&sharedForSources, &outputForSources)
	tail := buildRuntimeCandidateExecutionTailProjection(c, 0, nil, m, nil)
	before, _ := json.Marshal(tail)
	compactRuntimeCandidateFiles(&tail, runtimeCandidateSharedFileBodySources(sharedForSources.SharedFiles))
	raw, _ := json.Marshal(tail)
	setCandidateFixtureSections(&p, authCtx, output, string(raw))
	var original runtimeCandidateExecutionTailProjection
	if err := json.Unmarshal(before, &original); err != nil {
		t.Fatal(err)
	}
	r := models.RuntimeCandidateRequest{DocumentKind: rc.RuntimeProviderDocumentOperations, CandidateContext: c, CandidateManifest: m}
	// The semantic fixture stores its definition in the semantic context.
	r.DefinitionContext = semantic.SemanticContext.Definition
	return r, p, original
}

func candidateAssessmentChangeReviewFixture(t *testing.T) (models.RuntimeCandidateRequest, models.ProviderRequest, runtimeCandidateExecutionTailProjection) {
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
		file("reviewed", strings.Repeat("完整输入\r\n", 1000)),
		file("other-reviewed", strings.Repeat("独立审查目标原文\r\n", 200)),
	}
	revision := &rc.RuntimeValidationInputRevision{
		SourceLogicalRequestID: "original-review",
		SourceDocumentHash:     "original-report",
		Binding:                rc.RuntimeValidationProofRequirementBinding{InputReview: &rc.RuntimeValidationInputReviewSubject{Files: []rc.RuntimeValidationInputReviewFile{files[0]}}},
	}
	projectedRevision := inputRevisionForProvider(revision)
	baseline := file("reviewed", strings.Repeat("distinct original before image\r\n", 20))
	op0 := rc.RuntimeOperation{
		ID:         "op-0",
		Kind:       rc.StepKindFileWrite,
		TargetRefs: []string{"reviewed"},
		Parameters: []rc.OperationParameter{{Name: "content", String: &baseline.Content}},
	}
	op1 := rc.RuntimeOperation{
		ID:         "op-1",
		Kind:       rc.StepKindFileEdit,
		TargetRefs: []string{"reviewed"},
		Parameters: []rc.OperationParameter{{Name: "before", String: &baseline.Content}, {Name: "after", String: &files[0].Content}},
	}
	c := rc.RuntimeCandidateContext{
		WorkspaceID:   semantic.SemanticContext.WorkspaceID,
		RunID:         semantic.SemanticContext.RunID,
		RequiredState: rc.ConvergenceStateNeedAssessment,
		Focus:         rc.CoverageFocus{ID: "focus", CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi"}},
		ChangeReview: &rc.RuntimeChangeReviewContext{
			WorkspaceID: semantic.SemanticContext.WorkspaceID,
			RunID:       semantic.SemanticContext.RunID,
			Current:     files,
			Changes: []rc.RuntimeChangeReviewOperation{
				{TargetRef: "reviewed", OperationID: op0.ID, Operation: op0, OperationHash: rc.StableRuntimeOperationHash(op0), AfterHash: baseline.ContentHash},
				{TargetRef: "reviewed", OperationID: op1.ID, Operation: op1, OperationHash: rc.StableRuntimeOperationHash(op1), BeforeHash: baseline.ContentHash, AfterHash: files[0].ContentHash, Baseline: &baseline},
			},
		},
	}
	c.Resources.ProviderCeiling = semantic.SemanticContext.ProviderCeiling
	m := rc.RuntimeCandidateContractManifest{
		Hash:       "manifest",
		Operations: []rc.RuntimeCandidateOperationManifest{{Kind: rc.StepKindFileEdit, InputRevision: revision}},
	}
	output := runtimeCandidateOutputContractProjection{OperationContracts: []runtimeCandidateOperationContractProjection{{Kind: rc.StepKindFileEdit, InputRevision: projectedRevision}}}
	authCtx := runtimeCandidateAuthorityContextProjection(c, m)
	sharedForSources, _ := splitRuntimeCandidateAuthorityContext(authCtx)
	outputForSources := output
	compactRuntimeCandidateSharedFiles(&sharedForSources, &outputForSources)
	tail := buildRuntimeCandidateExecutionTailProjection(c, 0, nil, m, nil)
	before, _ := json.Marshal(tail)
	compactRuntimeCandidateFiles(&tail, runtimeCandidateSharedFileBodySources(sharedForSources.SharedFiles))
	raw, _ := json.Marshal(tail)
	setCandidateFixtureSections(&p, authCtx, output, string(raw))
	var original runtimeCandidateExecutionTailProjection
	if err := json.Unmarshal(before, &original); err != nil {
		t.Fatal(err)
	}
	r := models.RuntimeCandidateRequest{DocumentKind: rc.RuntimeProviderDocumentOperations, CandidateContext: c, CandidateManifest: m}
	r.DefinitionContext = semantic.SemanticContext.Definition
	return r, p, original
}

func TestCandidateRequestLocalBodiesRoundtripAndAccounting(t *testing.T) {
	for _, structural := range []bool{false, true} {
		t.Run(map[bool]string{false: "semantic-review", true: "owner-observation"}[structural], func(t *testing.T) {
			t.Parallel()
			r, p, original := candidateBodyReferenceFixture(t, structural)
			var tail runtimeCandidateExecutionTailProjection
			json.Unmarshal([]byte(p.PromptContext.Sections[5].Content), &tail)
			if len(tail.WorkFileRefs) != 1 || tail.ChangeReviewRef != "" || tail.ChangeReview != nil {
				t.Fatal("state change did not restrict refs to work bodies without changeReview", tail.WorkFileRefs, tail.ChangeReviewRef)
			}
			if len(tail.ImplementationWorkContent.Snapshots) != 2 || len(r.CandidateContext.ImplementationWorkContent.Snapshots) != 4 {
				t.Fatal("selected work targets changed review/dependency scope")
			}
			if err := expandRuntimeCandidateFiles(&tail, p.PromptContext); err != nil {
				t.Fatal(err)
			}
			count := len(tail.WorkFileRefs)
			tail.WorkFileRefs, tail.ReferenceRule = nil, ""
			if !reflect.DeepEqual(tail, original) {
				t.Fatal("local reuse changed full original values")
			}
			expanded, _ := json.Marshal(original)
			metrics := runtimeProviderContextSectionMetrics(p.PromptContext.Sections[5], p.PromptContext)
			if metrics.LocalReferences != count || metrics.ExpandedBytes != len(expanded) || metrics.BodyBytes != len(p.PromptContext.Sections[5].Content) || metrics.ExpandedBytes <= metrics.BodyBytes {
				t.Fatal("request accounting did not use the same expansion", metrics)
			}
			if _, err := runtimeCandidateExecutionTailForIntegrity(r.CandidateContext, r.CandidateManifest, p.PromptContext); err != nil {
				t.Fatal(err)
			}
		})
	}
	t.Run("assessment", func(t *testing.T) {
		t.Parallel()
		r, p, original := candidateAssessmentChangeReviewFixture(t)
		var shared runtimeCandidateSharedContextProjection
		if err := json.Unmarshal([]byte(p.PromptContext.Sections[3].Content), &shared); err != nil {
			t.Fatal(err)
		}
		if shared.ChangeReview == nil || len(shared.ChangeReview.BaselineRefs) != 1 || len(shared.ChangeReview.ValueRefs) == 0 {
			t.Fatalf("assessment C3 did not compact ChangeReview baselines/values: %+v", shared.ChangeReview)
		}
		var tail runtimeCandidateExecutionTailProjection
		json.Unmarshal([]byte(p.PromptContext.Sections[5].Content), &tail)
		if len(tail.WorkFileRefs) != 0 || tail.ChangeReview != nil || tail.ChangeReviewRef != candidateChangeReviewRef {
			t.Fatalf("assessment C4 did not reference C3.runtime-shared-context.changeReview cleanly: work=%+v cr=%+v ref=%q", tail.WorkFileRefs, tail.ChangeReview, tail.ChangeReviewRef)
		}
		if err := expandRuntimeCandidateFiles(&tail, p.PromptContext); err != nil {
			t.Fatal(err)
		}
		for _, ch := range tail.ChangeReview.Changes {
			if rc.StableRuntimeOperationHash(ch.Operation) != ch.OperationHash {
				t.Fatal("historical operation or preimage changed")
			}
		}
		if !reflect.DeepEqual(tail.ChangeReview, r.CandidateContext.ChangeReview) {
			t.Fatal("C3 changeReview expansion differs from original ChangeReview")
		}
		tail.ChangeReviewRef = ""
		original.ChangeReviewRef = ""
		original.ChangeReview = tail.ChangeReview
		if !reflect.DeepEqual(tail, original) {
			t.Fatal("local reuse changed full original assessment tail")
		}
		expanded, _ := json.Marshal(original)
		metrics := runtimeProviderContextSectionMetrics(p.PromptContext.Sections[5], p.PromptContext)
		if metrics.LocalReferences != 1 || metrics.ExpandedBytes != len(expanded) || metrics.BodyBytes != len(p.PromptContext.Sections[5].Content) || metrics.ExpandedBytes <= metrics.BodyBytes {
			t.Fatal("request accounting did not use C4.changeReviewRef expansion", metrics)
		}
		c3Metrics := runtimeProviderContextSectionMetrics(p.PromptContext.Sections[3], p.PromptContext)
		c3Refs := len(shared.ChangeReview.BaselineRefs) + len(shared.ChangeReview.ValueRefs)
		if c3Metrics.LocalReferences != c3Refs || c3Metrics.ExpandedBytes <= c3Metrics.BodyBytes {
			t.Fatal("C3 request accounting did not include ChangeReview baseline/value expansion", c3Metrics)
		}
		if _, err := runtimeCandidateExecutionTailForIntegrity(r.CandidateContext, r.CandidateManifest, p.PromptContext); err != nil {
			t.Fatal(err)
		}
	})
}

func TestCandidateRequestLocalBodiesRejectBrokenReferences(t *testing.T) {
	for _, name := range []string{"missing-C3", "duplicate-C3", "missing-source", "wrong-target", "wrong-hash", "changed-source", "work-cycle", "review-cycle", "duplicate-work", "duplicate-review", "mixed-work", "inline-review", "wrong-review-ref", "missing-c3-review", "lost-work-ref", "lost-review-ref", "lost-value-ref", "foreign-source", "unknown-rule"} {
		t.Run(name, func(t *testing.T) {
			var r models.RuntimeCandidateRequest
			var p models.ProviderRequest
			switch name {
			case "review-cycle", "duplicate-review", "inline-review", "wrong-review-ref", "missing-c3-review", "lost-review-ref", "lost-value-ref":
				r, p, _ = candidateAssessmentChangeReviewFixture(t)
			default:
				r, p, _ = candidateBodyReferenceFixture(t, false)
			}
			var tail runtimeCandidateExecutionTailProjection
			json.Unmarshal([]byte(p.PromptContext.Sections[5].Content), &tail)
			var shared runtimeCandidateSharedContextProjection
			json.Unmarshal([]byte(p.PromptContext.Sections[3].Content), &shared)
			var c3 struct {
				Context  runtimeCandidateVolatileContextProjection `json:"context"`
				Output   runtimeCandidateOutputContractProjection  `json:"outputContract"`
				Decision json.RawMessage                           `json:"decision"`
			}
			json.Unmarshal([]byte(p.PromptContext.Sections[4].Content), &c3)
			switch name {
			case "missing-C3":
				p.PromptContext.Sections[4].ID = "absent"
			case "duplicate-C3":
				p.PromptContext.Sections = append(p.PromptContext.Sections, p.PromptContext.Sections[4])
			case "missing-source":
				p.PromptContext.Sections[3].Content = `{}`
				p.PromptContext.Sections[4].Content = `{}`
			case "wrong-target":
				tail.ImplementationWorkContent.Snapshots[0].TargetRef = "foreign"
			case "wrong-hash":
				tail.ImplementationWorkContent.Snapshots[0].ContentHash = "foreign"
			case "changed-source":
				p.PromptContext.Sections[3].Content = strings.ReplaceAll(p.PromptContext.Sections[3].Content, "完整输入", "篡改输入")
				p.PromptContext.Sections[4].Content = strings.ReplaceAll(p.PromptContext.Sections[4].Content, "完整输入", "篡改输入")
			case "work-cycle":
				tail.WorkFileRefs[0].Source = "C4.implementationWorkContent.snapshots[0].Content"
			case "review-cycle":
				shared.ChangeReview.ValueRefs[0].SourceIndex = len(shared.ChangeReview.Changes)
			case "duplicate-work":
				tail.WorkFileRefs = append(tail.WorkFileRefs, tail.WorkFileRefs[0])
			case "duplicate-review":
				shared.ChangeReview.BaselineRefs = append(shared.ChangeReview.BaselineRefs, shared.ChangeReview.BaselineRefs[0])
			case "mixed-work":
				tail.ImplementationWorkContent.Snapshots[0].Content = "also inline"
			case "inline-review":
				tail.ChangeReview = r.CandidateContext.ChangeReview.Clone()
			case "wrong-review-ref":
				tail.ChangeReviewRef = "other.changeReview"
			case "missing-c3-review":
				shared.ChangeReview = nil
			case "lost-work-ref":
				tail.WorkFileRefs, tail.ReferenceRule = nil, ""
			case "lost-review-ref":
				tail.ChangeReviewRef = ""
			case "lost-value-ref":
				shared.ChangeReview.ValueRefs = nil
			case "foreign-source":
				tail.WorkFileRefs[0].Source = "other-workspace/C3/input"
			case "unknown-rule":
				tail.ReferenceRule = "unrecognized"
			}
			if name != "missing-C3" && name != "missing-source" && name != "changed-source" {
				rawShared, _ := json.Marshal(shared)
				p.PromptContext.Sections[3].Content = string(rawShared)
				rawC3, _ := json.Marshal(c3)
				p.PromptContext.Sections[4].Content = string(rawC3)
			}
			raw, _ := json.Marshal(tail)
			p.PromptContext.Sections[5].Content = string(raw)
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
			_, _, expandedOutput, _, err := runtimeCandidateAuthorityFromPrompt(p.PromptContext)
			if err != nil {
				t.Fatal(err)
			}
			v := expandedOutput.OperationContracts[0].InputRevision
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
				expandedOutput.OperationContracts[0].OwnerModuleID = "foreign-owner"
			case "unexpected":
				expandedOutput.OperationContracts = append(expandedOutput.OperationContracts, expandedOutput.OperationContracts[0])
			}
			if runtimeCandidateInputRevisionSourcesMatch(r.CandidateManifest, expandedOutput.OperationContracts) {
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
		current.CandidateContext.ImplementationWorkContent = r.CandidateContext.ImplementationWorkContent.Clone()
		current.CandidateContext.ImplementationWorkContent.Snapshots[0].Content = "new observation"
		if foreign {
			current.CandidateContext.WorkspaceID = "foreign"
		}
		restored, err := runtimeProviderRequestForSubmission(current)
		if foreign {
			if err == nil {
				t.Fatal("foreign frozen request admitted")
			}
		} else if err != nil {
			t.Fatal("recovery re-rendered body references", err)
		} else {
			rInstr, rIn := responsesWirePayloadForRequest(&restored)
			fInstr, fIn := responsesWirePayloadForRequest(&first)
			if rInstr != fInstr || !bytes.Equal(rIn, fIn) {
				t.Fatal("recovery re-rendered body references")
			}
		}
	}
	t.Run("assessment frozen ChangeReview recovery", func(t *testing.T) {
		assessReq, assessPrompt, _ := candidateAssessmentChangeReviewFixture(t)
		assessReq.StablePrefixHash = rc.StableRuntimeCandidatePrefixHashWithExecutionContract(assessReq.DefinitionContext, assessReq.CandidateContext.Activation.ExecutionContract)
		assessContract := rc.RuntimeExpectedDocumentContract{SchemaVersion: rc.RuntimeExpectedDocumentSchemaCurrent, DocumentKind: assessReq.DocumentKind, OperationsContextEncoding: rc.RuntimeOperationsContextEncoding, ManifestHash: assessReq.CandidateManifest.Hash, WireContractHash: "sealed-wire", LogicalRequestID: "request", StablePrefixHash: assessReq.StablePrefixHash, MaxOutputTokens: assessReq.CandidateContext.Resources.ProviderCeiling.EffectiveMaxOutputTokens, MaxRecoveryAttempts: 1}
		assessContract.Hash = rc.StableRuntimeExpectedDocumentHash(assessContract)
		assessReq.ExpectedDocument, assessReq.RequestIdentity.LogicalRequestID = &assessContract, assessContract.LogicalRequestID
		assessRaw, assessRef, err := freezeRuntimeProviderInput(assessReq, assessPrompt)
		if err != nil {
			t.Fatal(err)
		}
		assessReq.FrozenInput, assessReq.FrozenInputRef = assessRaw, assessRef
		assessFirst, err := runtimeProviderRequestForSubmission(assessReq)
		if err != nil {
			t.Fatal(err)
		}
		changedAssess := assessReq
		changedAssess.CandidateContext.ChangeReview = assessReq.CandidateContext.ChangeReview.Clone()
		changedAssess.CandidateContext.ChangeReview.Current[0].Content = "new observation"
		replayedAssess, err := runtimeProviderRequestForSubmission(changedAssess)
		if err != nil {
			t.Fatalf("assessment ChangeReview recovery re-rendered body references: %v", err)
		}
		raInstr, raIn := responsesWirePayloadForRequest(&replayedAssess)
		afInstr, afIn := responsesWirePayloadForRequest(&assessFirst)
		if raInstr != afInstr || !bytes.Equal(raIn, afIn) {
			t.Fatalf("assessment ChangeReview recovery re-rendered body references")
		}
	})
	r.BaseFrozenInput, r.BaseFrozenInputRef = raw, ref
	e = e.Clone()
	e.CorrectionAttempt = 1
	e.LogicalRequestID = "correction"
	e.Hash = rc.StableRuntimeExpectedDocumentHash(e)
	r.ExpectedDocument, r.RequestIdentity.LogicalRequestID = &e, e.LogicalRequestID
	// Correcting C4 composes with the actual old C3. A new source layout must
	// not silently replace that prefix, and refs into it must still resolve.
	p.PromptContext.Sections[3].Content = `{}`
	p.PromptContext.Sections[4].Content = `{}`
	corrected, correctedRef, err := freezeRuntimeProviderInput(r, p)
	if err != nil {
		t.Fatal(err)
	}
	r.FrozenInput, r.FrozenInputRef = corrected, correctedRef
	restored, err := runtimeProviderRequestForSubmission(r)
	if err != nil || restored.PromptContext.Sections[3].Content != first.PromptContext.Sections[3].Content || restored.PromptContext.Sections[4].Content != first.PromptContext.Sections[4].Content || restored.PromptContext.Sections[5].Content != first.PromptContext.Sections[5].Content {
		t.Fatal("correction did not preserve local source composition", err)
	}
	var broken runtimeCandidateExecutionTailProjection
	json.Unmarshal([]byte(p.PromptContext.Sections[5].Content), &broken)
	broken.WorkFileRefs[0].Source = "C3.outputContract.operationContracts[1].inputRevision.Binding.InputReview.Files[0].content"
	bad, _ := json.Marshal(broken)
	p.PromptContext.Sections[5].Content = string(bad)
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
	json.Unmarshal([]byte(original.Request.PromptContext.Sections[4].Content), &authority)
	var output runtimeCandidateOutputContractProjection
	json.Unmarshal(authority["outputContract"], &output)
	encoded, _ := json.Marshal(output)
	var tree map[string]any
	json.Unmarshal(encoded, &tree)
	delete(tree["operationContracts"].([]any)[0].(map[string]any)["inputRevision"].(map[string]any), "Capacity")
	authority["outputContract"], _ = json.Marshal(tree)
	body, _ := json.Marshal(authority)
	original.Request.PromptContext.Sections[4].Content = string(body)
	var messages []responsesInputMessage
	json.Unmarshal(original.Messages, &messages)
	messages[4].Content = messages[4].Content[:1]
	messages[4].Content[0].Text = "### " + original.Request.PromptContext.Sections[4].ID + "\n" + string(body)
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
	if err != nil || restored.PromptContext.Sections[4].Content != string(body) {
		t.Fatal("correction replaced the original prefix", err)
	}
	var tail runtimeCandidateExecutionTailProjection
	json.Unmarshal([]byte(p.PromptContext.Sections[5].Content), &tail)
	tail.ImplementationWorkContent.Snapshots[0].ContentHash = "tampered"
	broken, _ := json.Marshal(tail)
	p.PromptContext.Sections[5].Content = string(broken)
	if _, _, err := freezeRuntimeProviderInput(r, p); err == nil {
		t.Fatal("new correction tail bypassed original source integrity")
	}
}

func TestRuntimeCandidateTargetSnapshotRefsDeduplicateAndPreserveFailureLocations(t *testing.T) {
	r, p, _ := candidateBodyReferenceFixture(t, false)
	genFile := r.CandidateContext.Resources.OperationAdmissibilities[0].ValidationSurfaces[0].GenerationContext.Files[0]
	sharedFiles, merged, _, _, err := runtimeCandidateAuthorityFromPrompt(p.PromptContext)
	if err != nil {
		t.Fatal(err)
	}
	var authority struct {
		Context        runtimeCandidateVolatileContextProjection `json:"context"`
		OutputContract runtimeCandidateOutputContractProjection  `json:"outputContract"`
		Decision       struct{ FocusRef string }                 `json:"decision"`
	}
	if err := json.Unmarshal([]byte(p.PromptContext.Sections[4].Content), &authority); err != nil {
		t.Fatal(err)
	}
	merged.Resources.TargetSnapshots = []rc.TargetSnapshot{
		{TargetRef: genFile.TargetRef, ContentHash: genFile.ContentHash, Content: genFile.Content, ContentState: rc.SnapshotContentStateComplete, Size: int64(len(genFile.Content))},
		{TargetRef: "distinct.go", ContentHash: rc.RuntimeValidationInputContentHash("package distinct\n"), Content: "package distinct\n", ContentState: rc.SnapshotContentStateComplete, Size: 17},
	}
	_, volatile := splitRuntimeCandidateAuthorityContext(*merged)
	compactRuntimeCandidateVolatileTargetSnapshots(&volatile, runtimeCandidateSharedFileBodySources(sharedFiles))
	if len(volatile.Resources.TargetSnapshotRefs) != 1 || volatile.Resources.TargetSnapshotRefs[0].Snapshot != 0 || volatile.Resources.TargetSnapshotRefs[0].Source == "" {
		t.Fatalf("expected TargetSnapshotRefs to deduplicate snapshot 0 against sharedFiles, got %+v", volatile.Resources.TargetSnapshotRefs)
	}
	if len(volatile.Resources.TargetSnapshots) != 2 || volatile.Resources.TargetSnapshots[0].Content != "" || volatile.Resources.TargetSnapshots[1].Content != "package distinct\n" {
		t.Fatalf("expected snapshot 0 content compacted and snapshot 1 retained inline, got %+v", volatile.Resources.TargetSnapshots)
	}
	authority.Context.Resources = volatile.Resources
	compacted, _ := json.Marshal(authority)
	p.PromptContext.Sections[4].Content = string(compacted)
	expandedShared, expandedPtr, _, _, err := runtimeCandidateAuthorityFromPrompt(p.PromptContext)
	if err != nil {
		t.Fatal(err)
	}
	if err := expandRuntimeCandidateAuthorityTargetSnapshots(expandedPtr, runtimeCandidateSharedFileBodySources(expandedShared)); err != nil {
		t.Fatalf("expandRuntimeCandidateAuthorityTargetSnapshots failed: %v", err)
	}
	if expandedPtr.Resources.TargetSnapshots[0].Content != genFile.Content {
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
	p.PromptContext.Sections[4].Content = string(tampered)
	if err := validateRuntimeCandidateContextIntegrity(r.DefinitionContext, r.CandidateContext, r.CandidateManifest, r.CandidateAttempt, r.CandidateCorrectionObservation, p.ContextBudget, p.PromptContext); err == nil {
		t.Fatal("expected self-referential TargetSnapshotRefs source to fail integrity check")
	}
}

func TestCandidateChangeReviewBaselinesCompactLosslesslyAcrossDispatches(t *testing.T) {
	r, p, _ := candidateAssessmentChangeReviewFixture(t)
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
	authorityContext := runtimeCandidateAuthorityContextProjection(r.CandidateContext, r.CandidateManifest)
	if authorityContext.ChangeReview == nil || len(authorityContext.ChangeReview.BaselineRefs) != 2 ||
		authorityContext.ChangeReview.BaselineRefs[0].Change != 1 || authorityContext.ChangeReview.BaselineRefs[0].SourceKind != "parameter" || authorityContext.ChangeReview.BaselineRefs[0].SourceIndex != 0 || authorityContext.ChangeReview.BaselineRefs[0].SourceParameter != 0 ||
		authorityContext.ChangeReview.BaselineRefs[1].Change != 2 || authorityContext.ChangeReview.BaselineRefs[1].SourceKind != "parameter" || authorityContext.ChangeReview.BaselineRefs[1].SourceIndex != 1 || authorityContext.ChangeReview.BaselineRefs[1].SourceParameter != 1 {
		t.Fatalf("expected C3 baselines 1 and 2 to reference prior operation parameters, got %+v", authorityContext.ChangeReview)
	}
	output := runtimeCandidateOutputContractProjection{OperationContracts: []runtimeCandidateOperationContractProjection{{Kind: rc.StepKindFileEdit, InputRevision: inputRevisionForProvider(r.CandidateManifest.Operations[0].InputRevision)}}}
	tail := buildRuntimeCandidateExecutionTailProjection(r.CandidateContext, 0, nil, r.CandidateManifest, nil)
	if tail.ChangeReview != nil || tail.ChangeReviewRef != candidateChangeReviewRef {
		t.Fatalf("expected C4 changeReviewRef only, got ref=%q inline=%+v", tail.ChangeReviewRef, tail.ChangeReview)
	}
	rawTail, _ := json.Marshal(tail)
	setCandidateFixtureSections(&p, authorityContext, output, string(rawTail))
	if err := validateRuntimeCandidateContextIntegrity(r.DefinitionContext, r.CandidateContext, r.CandidateManifest, 0, nil, p.ContextBudget, p.PromptContext); err != nil {
		t.Fatalf("valid C3 baseline ref assessment failed integrity check: %v", err)
	}
	expanded, err := runtimeCandidateExecutionTailForIntegrity(r.CandidateContext, r.CandidateManifest, p.PromptContext)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(expanded.ChangeReview, r.CandidateContext.ChangeReview) {
		t.Fatal("expanded candidate changeReview differs from original")
	}
	authorityContext.ChangeReview.BaselineRefs[0].SourceIndex = authorityContext.ChangeReview.BaselineRefs[0].Change
	setCandidateFixtureSections(&p, authorityContext, output, string(rawTail))
	if err := validateRuntimeCandidateContextIntegrity(r.DefinitionContext, r.CandidateContext, r.CandidateManifest, 0, nil, p.ContextBudget, p.PromptContext); err == nil {
		t.Fatal("expected cyclic baseline ref in C3 to fail integrity check")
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
	sharedForFailed := runtimeCandidateSharedContextProjection{}
	outputCompacted := output
	compactRuntimeCandidateSharedFiles(&sharedForFailed, &outputCompacted)
	sources := runtimeCandidateSharedFileBodySources(sharedForFailed.SharedFiles)
	foundSource := ""
	for _, src := range sources {
		if reflect.DeepEqual(src.file, failedFile) {
			foundSource = src.ref
		}
	}
	if foundSource == "" {
		t.Fatalf("sharedFiles omitted FailedSourceInputs file %+v: %+v", failedFile, sources)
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
	if len(compactTail.WorkFileRefs) != 1 || compactTail.WorkFileRefs[0].Source != foundSource || compactTail.ImplementationWorkContent.Snapshots[0].Content != "" {
		t.Fatalf("WorkFileRefs did not compact against sharedFiles source: %+v", compactTail.WorkFileRefs)
	}

	// Render updated C3 shared-context + C3 outputContract + C4 compacted tail, verify lossless expand and integrity match.
	c4Raw, _ := json.Marshal(compactTail)
	authorityContext := runtimeCandidateAuthorityContextProjection(r.CandidateContext, manifestForTail)
	authorityContext.ValidationGenerationContexts = nil
	promptCopy := *p.PromptContext
	promptCopy.Sections = append([]models.PromptSection(nil), p.PromptContext.Sections...)
	pCopy := models.ProviderRequest{PromptContext: &promptCopy}
	setCandidateFixtureSections(&pCopy, authorityContext, output, string(c4Raw))

	var decodedTail runtimeCandidateExecutionTailProjection
	_ = json.Unmarshal(c4Raw, &decodedTail)
	if err := expandRuntimeCandidateFiles(&decodedTail, pCopy.PromptContext); err != nil {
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

func TestCandidateChangeReviewExcludedOnNonAssessmentStages(t *testing.T) {
	reviewBody := "current body\n"
	review := &rc.RuntimeChangeReviewContext{
		WorkspaceID:        "ws-1",
		RunID:              "run-1",
		DefinitionRevision: "definition-1",
		Current: []rc.RuntimeValidationInputReviewFile{{
			TargetRef:   "artifact.txt",
			Content:     reviewBody,
			ContentHash: rc.RuntimeValidationInputContentHash(reviewBody),
		}},
	}
	for _, state := range []rc.ConvergenceState{
		rc.ConvergenceStateNeedStateChange,
		rc.ConvergenceStateNeedValidation,
		rc.ConvergenceStateNeedGovernance,
	} {
		t.Run("integrity_"+string(state), func(t *testing.T) {
			r, p, _ := candidateBodyReferenceFixture(t, false)
			badCtx := r.CandidateContext
			badCtx.RequiredState = state
			badCtx.ChangeReview = review.Clone()
			err := validateRuntimeCandidateContextIntegrity(r.DefinitionContext, badCtx, r.CandidateManifest, 0, nil, p.ContextBudget, p.PromptContext)
			if err == nil || !strings.Contains(err.Error(), "P4.change_review_applicability") {
				t.Fatalf("state %q with non-nil ChangeReview was not rejected by integrity gate: %v", state, err)
			}
		})
	}

	target := rc.ProviderModelTarget{ProviderID: "ai-proxy", ModelID: "model-1"}
	selection := rc.RuntimeTargetSelection{
		PrerequisiteID:        "target-selection-1",
		OwnerModuleID:         rc.RuntimeModuleFile,
		TargetRole:            "deliverable",
		SelectorRef:           "workspace-relative-new-file-target",
		SelectorOwnerRef:      rc.RuntimeModuleFile,
		SelectorSubjectRef:    "deliverable",
		SelectorCandidateRefs: []string{"artifact.txt"},
		Disposition:           rc.RuntimeTargetSelectionCreate,
		ProspectiveTargetRef:  "artifact.txt",
		ObservedRevision:      "tree-1",
	}
	selection.SnapshotID = rc.StableRuntimeTargetSelectionSnapshotID(selection)
	fileInventory := rc.RuntimeOperationAdmissibility{
		PrerequisiteID: "file-admissibility-1",
		OwnerModuleID:  rc.RuntimeModuleFile,
		OperationKinds: []string{rc.StepKindFileWrite},
		OperationVariants: []rc.RuntimeOperationAdmissibilityVariant{{
			Kind:                  rc.StepKindFileWrite,
			AllowedTargetPolicies: []rc.RuntimeOperationTargetPolicy{rc.RuntimeOperationTargetPolicyProspectiveOwnerTarget},
			SelectorRefs:          []string{"workspace-relative-new-file-target"},
			ConstraintRefs:        []string{"workspace-relative-path", "new-target-requires-owner-selector"},
		}},
		SelectorRefs:     []string{"workspace-relative-new-file-target"},
		ConstraintRefs:   []string{"workspace-relative-path", "new-target-requires-owner-selector"},
		ObservedRevision: "file-revision-1",
	}
	fileInventory.SnapshotID = rc.StableRuntimeOperationAdmissibilitySnapshotID(fileInventory)
	facts := rc.RuntimeFacts{
		WorkspaceID:        "ws-1",
		RunID:              "run-1",
		DefinitionRevision: "definition-1",
		EvidenceRevision:   rc.InitialRuntimeEvidenceRevision,
		Focus: rc.CoverageFocus{
			ID:                  "focus-1",
			CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-1"},
			TargetRole:          "deliverable",
		},
		Coverage:     []rc.RuntimeCoverageItemFact{{ID: "cwi-1", State: rc.RuntimeCoverageItemStateOpen}},
		Capabilities: rc.RuntimeCapabilities{StateChangeKinds: []string{rc.StepKindFileWrite}},
		Resources: rc.RuntimeResourceFacts{
			ProviderCeiling: &rc.ProviderCeiling{
				Selection:                rc.ProviderInferenceSelection{Target: target},
				ContextWindowTokens:      8192,
				ProviderMaxOutputTokens:  4096,
				EffectiveMaxOutputTokens: 2048,
				MaxInputTokens:           4096,
				MaxBytes:                 96 * 1024,
				CapabilityRevision:       "cap-1",
				ConfigurationRevision:    "config-1",
			},
			TargetSelection:          &selection,
			OperationAdmissibilities: []rc.RuntimeOperationAdmissibility{fileInventory},
		},
		Activation: rc.RuntimeActivationContext{
			ProviderSelection: rc.ProviderInferenceSelection{Target: target},
			ExecutionContract: rc.RuntimeExecutionContract{StateChangePolicy: rc.RuntimeStateChangeAllowedButNotRequired},
		},
	}
	sealRuntimeProviderTestPolicies(&facts)
	bindRuntimeCandidateTestSelection(&facts, selection)
	bindRuntimeCandidateTestFocus(t, &facts, rc.ConvergenceStateNeedStateChange, []string{rc.StepKindFileWrite})
	decision, err := rc.SealRuntimeDecision(facts, rc.RuntimeDecision{
		State: rc.ConvergenceStateNeedStateChange,
		Focus: facts.Focus,
		RequiredOutput: rc.RequiredOutputContract{
			AcceptedKinds:        []string{rc.StepKindFileWrite},
			AcceptedEffectScopes: []rc.RuntimeEffectScope{rc.RuntimeEffectWorkspaceDurable},
			RequiredEffectScopes: []rc.RuntimeEffectScope{rc.RuntimeEffectWorkspaceDurable},
			CoverageWorkItemIDs:  facts.Focus.CoverageWorkItemIDs,
		},
	}, 0)
	if err != nil {
		t.Fatal(err)
	}
	candCtx := rc.RuntimeCandidateContextForDecision(facts, decision, nil)
	manifest := runtimeCandidateManifestForRequest(t, decision, candCtx)
	candCtx.ChangeReview = review.Clone()
	definition := rc.RuntimeDefinitionContext{
		StartupInputHash:   "startup-input-test",
		Revision:           "definition-1",
		GoalID:             "goal-1",
		GoalDefinition:     "goal",
		DoDID:              "dod-1",
		DoDDefinition:      "dod",
		CapabilityContract: []string{rc.StepKindFileWrite},
	}
	req := models.RuntimeCandidateRequest{
		DocumentKind:      rc.RuntimeProviderDocumentOperations,
		Decision:          decision,
		Transaction:       decision.AuthorityTransaction(),
		StablePrefixHash:  rc.StableRuntimeCandidatePrefixHashWithExecutionContract(definition, facts.Activation.ExecutionContract),
		CandidateManifest: manifest,
		DefinitionContext: definition,
		CandidateContext:  candCtx,
	}
	if _, err := runtimeProviderRequest(req); err == nil || !strings.Contains(err.Error(), "excluded for non-assessment stage") {
		t.Fatalf("runtimeOperationsProviderRequest admitted ChangeReview on NeedStateChange: %v", err)
	}
}

func TestCandidateOperationContractInputRevisionFileRefsRoundtripAndRejectTampering(t *testing.T) {
	r, p, _ := candidateBodyReferenceFixture(t, false)
	sharedFile := r.CandidateContext.Resources.OperationAdmissibilities[0].ValidationSurfaces[0].GenerationContext.Files[0]
	rev := r.CandidateManifest.Operations[0].InputRevision.Clone()
	rev.Binding.InputReview.Files = append([]rc.RuntimeValidationInputReviewFile{sharedFile}, rev.Binding.InputReview.Files...)
	r.CandidateManifest.Operations[0].InputRevision = rev

	authorityContext := runtimeCandidateAuthorityContextProjection(r.CandidateContext, r.CandidateManifest)
	outputContract := runtimeCandidateOutputContractProjection{
		OperationContracts: []runtimeCandidateOperationContractProjection{{
			Kind:          rc.StepKindFileEdit,
			InputRevision: inputRevisionForProvider(rev),
		}},
	}
	sharedForCompact, _ := splitRuntimeCandidateAuthorityContext(authorityContext)
	outputForCompact := outputContract
	compactRuntimeCandidateSharedFiles(&sharedForCompact, &outputForCompact)

	tail := buildRuntimeCandidateExecutionTailProjection(r.CandidateContext, 0, nil, r.CandidateManifest, nil)
	compactRuntimeCandidateFiles(&tail, runtimeCandidateSharedFileBodySources(sharedForCompact.SharedFiles))
	tailBytes, err := json.Marshal(tail)
	if err != nil {
		t.Fatal(err)
	}
	setCandidateFixtureSections(&p, authorityContext, outputContract, string(tailBytes))

	var renderedShared runtimeCandidateSharedContextProjection
	if err := json.Unmarshal([]byte(p.PromptContext.Sections[3].Content), &renderedShared); err != nil {
		t.Fatal(err)
	}
	if renderedShared.SharedFileReferenceRule != runtimeCandidateSharedFileReferenceRule || len(renderedShared.SharedFiles) != 2 {
		t.Fatalf("expected C3.runtime-shared-context.sharedFiles with 2 entries, got rule=%q files=%d", renderedShared.SharedFileReferenceRule, len(renderedShared.SharedFiles))
	}
	if len(renderedShared.ValidationGenerationContexts) != 1 || len(renderedShared.ValidationGenerationContexts[0].FileRefs) != 1 ||
		renderedShared.ValidationGenerationContexts[0].Context.Files[0].Content != "" {
		t.Fatalf("expected generation file compacted via fileRefs, got %+v", renderedShared.ValidationGenerationContexts)
	}

	var c3 struct {
		Context        runtimeCandidateVolatileContextProjection `json:"context"`
		OutputContract runtimeCandidateOutputContractProjection  `json:"outputContract"`
	}
	if err := json.Unmarshal([]byte(p.PromptContext.Sections[4].Content), &c3); err != nil {
		t.Fatal(err)
	}
	projRev := c3.OutputContract.OperationContracts[0].InputRevision
	if projRev == nil || len(projRev.FileRefs) != 2 || projRev.FileRefs[0].Slot != 0 || projRev.FileRefs[1].Slot != 1 || projRev.FileReferenceRule != runtimeCandidateInputRevisionFileReferenceRule {
		t.Fatalf("expected inputRevision fileRefs slots [0,1] compaction, got %+v", projRev)
	}
	if projRev.Binding.InputReview.Files[0].Content != "" || projRev.Binding.InputReview.Files[1].Content != "" {
		t.Fatalf("expected both inputRevision files cleared via sharedFiles, got %+v", projRev.Binding.InputReview.Files)
	}

	sharedMetrics := runtimeProviderContextSectionMetrics(p.PromptContext.Sections[3], p.PromptContext)
	if sharedMetrics.LocalReferences < 1 || sharedMetrics.ExpandedBytes <= sharedMetrics.BodyBytes {
		t.Fatalf("expected C3 shared-context metrics to account for generation fileRefs expansion, got %+v", sharedMetrics)
	}
	metrics := runtimeProviderContextSectionMetrics(p.PromptContext.Sections[4], p.PromptContext)
	if metrics.LocalReferences < 2 || metrics.ExpandedBytes <= metrics.BodyBytes {
		t.Fatalf("expected C3 metrics to account for inputRevision fileRefs expansion, got %+v", metrics)
	}

	if err := validateRuntimeCandidateContextIntegrity(r.DefinitionContext, r.CandidateContext, r.CandidateManifest, 0, nil, p.ContextBudget, p.PromptContext); err != nil {
		t.Fatalf("valid compacted inputRevision failed integrity: %v", err)
	}

	for _, tc := range []struct {
		name   string
		mutate func(*runtimeInputRevisionProjection)
	}{
		{"wrong rule", func(rev *runtimeInputRevisionProjection) { rev.FileReferenceRule = "tampered" }},
		{"missing rule", func(rev *runtimeInputRevisionProjection) { rev.FileReferenceRule = "" }},
		{"duplicate slot", func(rev *runtimeInputRevisionProjection) {
			rev.FileRefs = append(rev.FileRefs, rev.FileRefs[0])
		}},
		{"out of bounds slot", func(rev *runtimeInputRevisionProjection) { rev.FileRefs[0].Slot = 99 }},
		{"non-empty slot plus ref", func(rev *runtimeInputRevisionProjection) {
			rev.Binding.InputReview.Files[0].Content = sharedFile.Content
		}},
		{"foreign source path", func(rev *runtimeInputRevisionProjection) {
			rev.FileRefs[0].Source = "C4.implementationWorkContent.snapshots[0].Content"
		}},
		{"mismatched target", func(rev *runtimeInputRevisionProjection) { rev.Binding.InputReview.Files[0].TargetRef = "other.go" }},
		{"mismatched hash", func(rev *runtimeInputRevisionProjection) {
			rev.Binding.InputReview.Files[0].ContentHash = "tampered-hash"
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var authority map[string]json.RawMessage
			_ = json.Unmarshal([]byte(p.PromptContext.Sections[4].Content), &authority)
			var out runtimeCandidateOutputContractProjection
			_ = json.Unmarshal(authority["outputContract"], &out)
			tc.mutate(out.OperationContracts[0].InputRevision)
			authority["outputContract"], _ = json.Marshal(out)
			tamperedBytes, _ := json.Marshal(authority)
			badPrompt := *p.PromptContext
			badPrompt.Sections = append([]models.PromptSection(nil), p.PromptContext.Sections...)
			badPrompt.Sections[4].Content = string(tamperedBytes)
			if err := validateRuntimeCandidateContextIntegrity(r.DefinitionContext, r.CandidateContext, r.CandidateManifest, 0, nil, p.ContextBudget, &badPrompt); err == nil {
				t.Fatalf("tampered inputRevision fileRefs case %q passed integrity", tc.name)
			}
		})
	}

	for _, tc := range []struct {
		name   string
		mutate func(shared *runtimeCandidateSharedContextProjection, rawAuth map[string]json.RawMessage)
	}{
		{"unsorted sharedFiles", func(shared *runtimeCandidateSharedContextProjection, _ map[string]json.RawMessage) {
			shared.SharedFiles[0], shared.SharedFiles[1] = shared.SharedFiles[1], shared.SharedFiles[0]
		}},
		{"duplicate sharedFiles", func(shared *runtimeCandidateSharedContextProjection, _ map[string]json.RawMessage) {
			shared.SharedFiles = append(shared.SharedFiles, shared.SharedFiles[1])
		}},
		{"unused sharedFiles", func(shared *runtimeCandidateSharedContextProjection, _ map[string]json.RawMessage) {
			shared.SharedFiles = append(shared.SharedFiles, runtimeSemanticSharedFile{
				TargetRef: "zzz/unused.go", Content: "package zzz\n", ContentHash: rc.RuntimeValidationInputContentHash("package zzz\n"),
			})
		}},
		{"missing sharedFileReferenceRule", func(shared *runtimeCandidateSharedContextProjection, _ map[string]json.RawMessage) {
			shared.SharedFileReferenceRule = ""
		}},
		{"wrong sharedFileReferenceRule", func(shared *runtimeCandidateSharedContextProjection, _ map[string]json.RawMessage) {
			shared.SharedFileReferenceRule = "tampered-rule"
		}},
		{"tampered generation fileRefs", func(shared *runtimeCandidateSharedContextProjection, _ map[string]json.RawMessage) {
			shared.ValidationGenerationContexts[0].FileRefs[0].Source = "C3.runtime-shared-context.sharedFiles[1].content"
		}},
		{"hoisted sharedFiles in authority.context", func(shared *runtimeCandidateSharedContextProjection, rawAuth map[string]json.RawMessage) {
			var authCtx map[string]json.RawMessage
			_ = json.Unmarshal(rawAuth["context"], &authCtx)
			b, _ := json.Marshal(shared.SharedFiles)
			authCtx["sharedFiles"] = b
			rawAuth["context"], _ = json.Marshal(authCtx)
		}},
	} {
		t.Run("shared_"+tc.name, func(t *testing.T) {
			var shared runtimeCandidateSharedContextProjection
			_ = json.Unmarshal([]byte(p.PromptContext.Sections[3].Content), &shared)
			var rawAuth map[string]json.RawMessage
			_ = json.Unmarshal([]byte(p.PromptContext.Sections[4].Content), &rawAuth)
			tc.mutate(&shared, rawAuth)
			sharedBytes, _ := json.Marshal(shared)
			authBytes, _ := json.Marshal(rawAuth)
			badPrompt := *p.PromptContext
			badPrompt.Sections = append([]models.PromptSection(nil), p.PromptContext.Sections...)
			badPrompt.Sections[3].Content = string(sharedBytes)
			badPrompt.Sections[4].Content = string(authBytes)
			if err := validateRuntimeCandidateContextIntegrity(r.DefinitionContext, r.CandidateContext, r.CandidateManifest, 0, nil, p.ContextBudget, &badPrompt); err == nil {
				t.Fatalf("tampered sharedFiles case %q passed integrity", tc.name)
			}
		})
	}
}
