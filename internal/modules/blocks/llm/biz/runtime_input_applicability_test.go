package llm

import (
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"

	models "github.com/muidea/workorch/internal/modules/blocks/llm/pkg/models"
	"github.com/muidea/workorch/internal/pkg/common"
	rc "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

func TestCandidateCorpusApplicabilityUsesSealedTaskAndPreservesDependencies(t *testing.T) {
	body := "complete implementation\r\n必要依赖"
	surface := rc.RuntimeValidationSurface{ID: "recipe", GenerationContext: &rc.RuntimeValidationGenerationContext{Files: []rc.RuntimeValidationInputReviewFile{{TargetRef: "dependency", Content: body, ContentHash: rc.RuntimeValidationInputContentHash(body)}}}, ProofRequirementBindings: []rc.RuntimeValidationProofRequirementBinding{{CoverageWorkItemID: "cwi", RequirementHash: "requirement", RequiredCheckRefs: []string{"check"}}}}
	catalog := rc.RuntimeOperationAdmissibility{PrerequisiteID: "catalog", OwnerModuleID: "owner", SnapshotID: "snapshot", ValidationSurfaces: []rc.RuntimeValidationSurface{surface}}
	c := rc.RuntimeCandidateContext{Focus: rc.CoverageFocus{CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi"}}, Resources: rc.RuntimeResourceFacts{OperationAdmissibilities: []rc.RuntimeOperationAdmissibility{catalog}}}
	before, _ := json.Marshal(c)
	for _, state := range []rc.ConvergenceState{rc.ConvergenceStateNeedPrerequisite, rc.ConvergenceStateNeedStateChange, rc.ConvergenceStateNeedValidation, rc.ConvergenceStateNeedAssessment, rc.ConvergenceStateNeedGovernance} {
		c.RequiredState = state
		v := runtimeCandidateApplicableGenerationContexts(c, rc.RuntimeCandidateContractManifest{})
		if state == rc.ConvergenceStateNeedStateChange {
			if len(v) != 1 || v[0].Context.Files[0].Content != body || v[0].CoverageInstruction != runtimeCorpusObservationInstruction {
				t.Fatal("implementation lost source/dependency or received generation instruction")
			}
			v[0].Context.Files[0].Content = "caller mutation"
		} else if len(v) != 0 || len(runtimeCandidateApplicablePreparations(c)) != 0 {
			t.Fatal("unrelated task received generation materials", state)
		}
	}
	c.RequiredState = rc.ConvergenceStateNeedStateChange
	revision := rc.RuntimeCandidateContractManifest{ImplementationWorkingBinding: &rc.RuntimeImplementationWorkingBinding{InputRevision: &rc.RuntimeValidationInputRevision{Binding: rc.RuntimeValidationProofRequirementBinding{ValidationRecipeID: "recipe"}}}}
	revised := runtimeCandidateApplicableGenerationContexts(c, revision)
	if len(revised) != 1 || !strings.HasPrefix(revised[0].CoverageInstruction, "Prepare actual assertions") {
		t.Fatal("ready binding revision lost generation task")
	}
	revision.ImplementationWorkingBinding.InputRevision.Binding.ValidationRecipeID = "foreign-recipe"
	revised = runtimeCandidateApplicableGenerationContexts(c, revision)
	if len(revised) != 1 || revised[0].CoverageInstruction != runtimeCorpusObservationInstruction {
		t.Fatal("foreign recipe assigned generation task")
	}
	c.RequiredState = ""
	after, _ := json.Marshal(c)
	if string(after) != string(before) {
		t.Fatal("projection changed owner input")
	}
}

func TestCandidateFeedbackIsCausalAndDoesNotUseRecentCutoff(t *testing.T) {
	c := rc.RuntimeCandidateContext{Focus: rc.CoverageFocus{ID: "focus", CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi"}, RequiredEvidenceKinds: []string{rc.EvidenceKindValidation}}, Failure: &rc.FailureFact{Signature: "exact-failure"}}
	values := []rc.EvidenceFact{{ID: "causal", FailureSignature: "exact-failure"}, {ID: "related", CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi"}}}
	for i := 0; i < 100; i++ {
		values = append(values, rc.EvidenceFact{ID: common.EvidenceRecordID("other"), CoverageWorkItemIDs: []common.CoverageWorkItemID{"other-cwi"}})
	}
	got := runtimeCandidateRelevantEvidence(c, values)
	if len(got) != 2 || got[0].ID != "causal" || got[1].ID != "related" {
		t.Fatal("causal source lost or unrelated history retained")
	}
	c.Assessments = []rc.RuntimeAssessmentFact{{ID: "related", FocusID: "focus"}, {ID: "foreign", CoverageWorkItemIDs: []common.CoverageWorkItemID{"other-cwi"}}}
	if got := runtimeCandidateRelevantAssessments(c); len(got) != 1 || got[0].ID != "related" {
		t.Fatal("assessment scope was ignored")
	}
}

func TestOrdinaryOrderOmitsHistoryButRejectsItsInjection(t *testing.T) {
	r := runtimeSemanticProviderTestRequest(t)
	r.SemanticContext.PlanStep = rc.RuntimeSemanticPlanStepCoverageOrder
	r.SemanticContext.BatchID = ""
	r.SemanticContext.BatchCoverageWorkItemIDs = nil
	refreshSemanticProgressForTest(t, &r)
	p, err := runtimeProviderRequest(r)
	if err != nil {
		t.Fatal(err)
	}
	for i, s := range p.PromptContext.Sections {
		if s.ID != "C4.semantic-tail" {
			continue
		}
		if strings.Contains(s.Content, `"executionHistory"`) {
			t.Fatal("ordering exposed receipt history")
		}
		var tail runtimeSemanticTailProjection
		if err := json.Unmarshal([]byte(s.Content), &tail); err != nil {
			t.Fatal(err)
		}
		tail.ExecutionHistory = rc.RuntimeSemanticExecutionHistory{Hash: "unrelated-injected-history"}
		raw, _ := json.Marshal(tail)
		p.PromptContext.Sections[i].Content = string(raw)
	}
	if err := validateRuntimeSemanticContextIntegrity(r.SemanticContext, r.SemanticManifest, 0, nil, nil, p.ContextBudget, p.PromptContext); err == nil || !strings.Contains(err.Error(), "semantic_execution_history") {
		t.Fatal("unrelated receipt injection passed", err)
	}
}

func TestCandidateLocalFilesExpandExactlyAndRejectWrongSource(t *testing.T) {
	body := strings.Repeat("完整源文\r\n", 1000)
	hash := rc.RuntimeValidationInputContentHash(body)
	contexts := []runtimeValidationGenerationContextProjection{{Context: &rc.RuntimeValidationGenerationContext{Files: []rc.RuntimeValidationInputReviewFile{{TargetRef: "a", ContentHash: hash, Content: body}}}}}
	source := runtimeCandidateExecutionTailProjection{ImplementationWorkContent: &rc.RuntimeCandidateWorkContent{Snapshots: []rc.TargetSnapshot{{TargetRef: "a", ContentHash: hash, Content: body}}}}
	compactedSources := func() []runtimeChangeReviewBodySource {
		var s runtimeCandidateSharedContextProjection
		s.ValidationGenerationContexts = contexts
		compactRuntimeCandidateSharedFiles(&s, nil)
		return runtimeCandidateSharedFileBodySources(s.SharedFiles)
	}
	makePrompt := func() *models.PromptContext {
		var p runtimeCandidateAuthorityProjection
		p.ValidationGenerationContexts = contexts
		shared, volatile := splitRuntimeCandidateAuthorityContext(p)
		compactRuntimeCandidateSharedFiles(&shared, nil)
		sharedRaw, _ := json.Marshal(shared)
		authRaw, _ := json.Marshal(struct {
			Context        runtimeCandidateVolatileContextProjection `json:"context"`
			OutputContract runtimeCandidateOutputContractProjection  `json:"outputContract"`
		}{Context: volatile})
		return &models.PromptContext{Sections: []models.PromptSection{
			{ID: "C3.runtime-shared-context", Content: string(sharedRaw)},
			{ID: "C3.runtime-authority", Content: string(authRaw)},
		}}
	}
	clone := func() runtimeCandidateExecutionTailProjection {
		raw, _ := json.Marshal(source)
		var tail runtimeCandidateExecutionTailProjection
		json.Unmarshal(raw, &tail)
		return tail
	}
	for _, change := range []string{"none", "missing", "duplicate", "scope", "hash", "text", "mixed", "rule"} {
		t.Run(change, func(t *testing.T) {
			tail := clone()
			compactRuntimeCandidateWorkFiles(&tail, compactedSources())
			if len(tail.WorkFileRefs) != 1 || tail.ImplementationWorkContent.Snapshots[0].Content != "" {
				t.Fatal("exact duplicate not shared")
			}
			prompt := makePrompt()
			switch change {
			case "missing":
				prompt.Sections = nil
			case "duplicate":
				tail.WorkFileRefs = append(tail.WorkFileRefs, tail.WorkFileRefs[0])
			case "scope":
				tail.WorkFileRefs[0].Source = "C3.runtime-shared-context.sharedFiles[1].content"
			case "hash":
				tail.ImplementationWorkContent.Snapshots[0].ContentHash = "foreign"
			case "text":
				prompt.Sections[0].Content = strings.Replace(prompt.Sections[0].Content, "完整源文", "篡改源文", 1)
			case "mixed":
				tail.ImplementationWorkContent.Snapshots[0].Content = "mixed"
			case "rule":
				tail.ReferenceRule = "claimed rule"
			}
			err := expandRuntimeCandidateFiles(&tail, prompt)
			if change == "none" {
				tail.WorkFileRefs = nil
				tail.ReferenceRule = ""
				if err != nil || !reflect.DeepEqual(tail, source) {
					t.Fatal("expansion changed original", err)
				}
			} else if err == nil {
				t.Fatal("bad reference accepted", change)
			}
		})
	}
	if contexts[0].Context.Files[0].Content != body || source.ImplementationWorkContent.Snapshots[0].Content != body {
		t.Fatal("compaction changed source")
	}
	tail := clone()
	tail.ImplementationWorkContent.Snapshots[0].Content = "different before image"
	compactRuntimeCandidateWorkFiles(&tail, compactedSources())
	if len(tail.WorkFileRefs) != 0 {
		t.Fatal("different before image shared by target/hash alone")
	}
	tail = clone()
	compactRuntimeCandidateWorkFiles(&tail, compactedSources())
	raw, _ := json.Marshal(tail)
	prompt := makePrompt()
	section := models.PromptSection{ID: "C4.execution-tail", Content: string(raw)}
	prompt.Sections = append(prompt.Sections, section)
	m := runtimeProviderContextSectionMetrics(section, prompt)
	if m.LocalReferences != 1 || m.ExpandedBytes <= m.BodyBytes {
		t.Fatal("exact reference accounting lost", m)
	}
}

func TestCandidateStageGateRejectsInapplicableCorpusAndUnrelatedEvidence(t *testing.T) {
	semantic := runtimeSemanticProviderTestRequest(t)
	provider, err := runtimeProviderRequest(semantic)
	if err != nil {
		t.Fatal(err)
	}
	c := rc.RuntimeCandidateContext{WorkspaceID: semantic.SemanticContext.WorkspaceID, RunID: semantic.SemanticContext.RunID, RequiredState: rc.ConvergenceStateNeedAssessment, Focus: rc.CoverageFocus{ID: "focus", CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi"}}}
	c.Resources.ProviderCeiling = semantic.SemanticContext.ProviderCeiling
	for _, change := range []string{"none", "corpus", "evidence"} {
		candProvider := provider
		prompt := *provider.PromptContext
		prompt.Sections = append([]models.PromptSection(nil), prompt.Sections...)
		candProvider.PromptContext = &prompt
		actual := runtimeCandidateAuthorityContextProjection(c, rc.RuntimeCandidateContractManifest{})
		if change == "corpus" {
			actual.ValidationGenerationContexts = []runtimeValidationGenerationContextProjection{{OwnerModuleID: "injected"}}
		}
		tail := buildRuntimeCandidateExecutionTailProjection(c, 0, nil, rc.RuntimeCandidateContractManifest{}, nil)
		if change == "evidence" {
			tail.AcceptedEvidence = []runtimeCandidateProviderSafeEvidenceProjection{{ID: "foreign"}}
		}
		tailRaw, _ := json.Marshal(tail)
		setCandidateFixtureSections(&candProvider, actual, runtimeCandidateOutputContractProjection{}, string(tailRaw))
		budget := *provider.ContextBudget
		err := validateRuntimeCandidateContextIntegrity(semantic.SemanticContext.Definition, c, rc.RuntimeCandidateContractManifest{}, 0, nil, &budget, &prompt)
		if (err == nil) != (change == "none") {
			t.Fatal("stage gate did not enforce exact selection", change, err)
		}
	}
}

func TestCandidateInputAdditionGenerationContextIncludesSiblingFilesAndCompactsCleanly(t *testing.T) {
	t.Parallel()
	baseRevReq := runtimeInputReviewProviderFixture(t)
	sameDirInput := makeTestReviewFile("workorch_validation/project/pkg1/input_test.go", "package pkg1\nfunc helperForCheck() {}\n"+strings.Repeat("// sibling padding\n", 80))
	sameDirHelper := makeTestReviewFile("workorch_validation/project/pkg1/helper_test.go", "package pkg1\nfunc anotherHelper() {}\n"+strings.Repeat("// helper padding\n", 80))
	unrelatedRootDoc := makeTestReviewFile("PRD.md", "# Unrelated root doc\n")
	otherDirFile := makeTestReviewFile("workorch_validation/project/other/other_test.go", "package other\n")
	otherCWIFile := makeTestReviewFile("workorch_validation/project/pkg1/other_cwi_test.go", "package pkg1\nfunc foreignCWI() {}\n")
	genCorpusFile := makeTestReviewFile("pkg/deliverable/app.go", "package deliverable\nfunc Run() int { return 4 }\n")

	shellAdmissibility := baseRevReq.SemanticManifest.OwnerCatalogs[0].Clone()
	binding := shellAdmissibility.ValidationSurfaces[0].ProofRequirementBindings[0].Clone()
	cwiID := binding.CoverageWorkItemID
	checkAttestation := binding.CheckAttestations[0]
	targetRef := "workorch_validation/project/pkg1/behavior_check_test.go"
	addition := rc.RuntimeValidationInputAddition{
		RequiredCheckRef:       checkAttestation.RequiredCheckRef,
		OriginalNativeCheckRef: checkAttestation.NativeCheckRef,
		NativeCheckRef:         checkAttestation.NativeCheckRef + "_Behavior",
		TargetRef:              targetRef,
		ContentContractRef:     "shell/go-test-input/supplement/v1",
		ContentRequirements:    "execute workspace Go behavior directly",
	}
	binding.CheckAttestations[0].SupplementalNativeCheckRef = addition.NativeCheckRef
	binding.InputReview = &rc.RuntimeValidationInputReviewSubject{
		ProtocolRef:     rc.RuntimeValidationInputReviewProtocol,
		EvaluationScope: rc.RuntimeValidationInputSemantics,
		Files:           []rc.RuntimeValidationInputReviewFile{unrelatedRootDoc, otherDirFile, sameDirHelper, sameDirInput},
	}
	binding.InputReview.Hash = rc.StableRuntimeValidationInputReviewSubjectHash(*binding.InputReview, binding)

	otherReq := runtimeValidationProofRequirementForLLMTest(
		t,
		baseRevReq.SemanticManifest.DefinitionRevision,
		"cwi-other",
		"dod-other",
		"other criterion",
		rc.CanonicalRuntimeDefinitionEvidenceDeclarationRef("dodItem", "dod-other"),
		shellAdmissibility.ValidationSurfaces[0].ID,
	)
	otherBinding, err := rc.RuntimeValidationProofRequirementBindingForRecipe(
		otherReq,
		shellAdmissibility.ValidationSurfaces[0].ID,
		rc.RuntimeValidationCheckAttestationBinding{
			RequiredCheckRef:       otherReq.RequiredCheckRefs[0],
			ObservationProtocolRef: checkAttestation.ObservationProtocolRef,
			NativeCheckRef:         "TestOtherNative",
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	otherBinding.InputReview = &rc.RuntimeValidationInputReviewSubject{
		ProtocolRef:     rc.RuntimeValidationInputReviewProtocol,
		EvaluationScope: rc.RuntimeValidationInputSemantics,
		Files:           []rc.RuntimeValidationInputReviewFile{otherCWIFile},
	}
	otherBinding.InputReview.Hash = rc.StableRuntimeValidationInputReviewSubjectHash(*otherBinding.InputReview, otherBinding)

	shellAdmissibility.ValidationSurfaces[0].CheckRefs = append(append([]string(nil), binding.RequiredCheckRefs...), otherBinding.RequiredCheckRefs...)
	shellAdmissibility.ValidationSurfaces[0].GenerationContext = &rc.RuntimeValidationGenerationContext{
		Version:          rc.RuntimeValidationGenerationContextVersion,
		ContractRef:      "owner/generation-corpus",
		ObservedRevision: shellAdmissibility.ObservedRevision,
		Outcome:          rc.RuntimeValidationGenerationContextComplete,
		Files:            []rc.RuntimeValidationInputReviewFile{genCorpusFile},
	}
	shellAdmissibility.ValidationSurfaces[0].ProofRequirementBindings = []rc.RuntimeValidationProofRequirementBinding{binding, otherBinding}
	shellAdmissibility.SnapshotID = rc.StableRuntimeOperationAdmissibilitySnapshotID(shellAdmissibility)

	candCtx := rc.RuntimeCandidateContext{
		WorkspaceID:        baseRevReq.SemanticContext.WorkspaceID,
		RunID:              baseRevReq.SemanticContext.RunID,
		DefinitionRevision: baseRevReq.SemanticContext.Definition.Revision,
		RequiredState:      rc.ConvergenceStateNeedStateChange,
		Focus: rc.CoverageFocus{
			ID:                    "focus-1",
			CoverageWorkItemIDs:   []common.CoverageWorkItemID{cwiID},
			ProspectiveTargetRefs: []string{targetRef},
		},
		Failure: &rc.FailureFact{
			Signature: "behavior-unobserved",
			ValidationDiagnostic: &rc.ValidationFailureDiagnostic{
				SchemaVersion:                 rc.ValidationFailureDiagnosticSchemaVersion,
				Class:                         rc.ValidationDiagnosticOutputInconclusive,
				OwnerCode:                     "validation_workspace_behavior_unobserved",
				RecommendedEvidenceTargetType: rc.ValidationEvidenceTargetValidationOutput,
				InputAddition:                 addition,
			},
		},
	}
	candCtx.Resources.ProviderCeiling = baseRevReq.SemanticContext.ProviderCeiling
	candCtx.Resources.OperationAdmissibilities = []rc.RuntimeOperationAdmissibility{shellAdmissibility}

	// 1. Unit projection checks: generate=true + sorted same-dir sibling files + CWI isolation.
	contexts := runtimeCandidateApplicableGenerationContexts(candCtx, rc.RuntimeCandidateContractManifest{})
	if len(contexts) != 1 {
		t.Fatalf("expected 1 generation context, got %d", len(contexts))
	}
	if !strings.HasPrefix(contexts[0].CoverageInstruction, "Prepare actual assertions") || contexts[0].CoverageInstruction == runtimeCorpusObservationInstruction {
		t.Fatalf("inputAddition did not switch CoverageInstruction to generation instruction: %q", contexts[0].CoverageInstruction)
	}
	wantExisting := []rc.RuntimeValidationInputReviewFile{sameDirHelper, sameDirInput}
	if !reflect.DeepEqual(contexts[0].ExistingInputFiles, wantExisting) {
		t.Fatalf("ExistingInputFiles mismatch: got=%+v want=%+v", contexts[0].ExistingInputFiles, wantExisting)
	}

	// 2. Non-inputAddition checks must omit ExistingInputFiles and keep observation instruction.
	for _, tweak := range []func(*rc.RuntimeCandidateContext){
		func(c *rc.RuntimeCandidateContext) { c.Failure = nil },
		func(c *rc.RuntimeCandidateContext) {
			c.Focus.ProspectiveTargetRefs = []string{"other/dir/file_test.go"}
		},
	} {
		nonAdd := candCtx
		tweak(&nonAdd)
		otherCtxs := runtimeCandidateApplicableGenerationContexts(nonAdd, rc.RuntimeCandidateContractManifest{})
		if len(otherCtxs) != 1 || len(otherCtxs[0].ExistingInputFiles) != 0 || otherCtxs[0].CoverageInstruction != runtimeCorpusObservationInstruction {
			t.Fatalf("non-inputAddition request kept ExistingInputFiles or generation instruction: %+v", otherCtxs)
		}
	}

	// 3. Full runtimeProviderRequest + C3 compaction + C0~C2 stability + metrics + lossless expansion/integrity.
	renderAdditionRequest := func(withAddition bool) (models.RuntimeCandidateRequest, models.ProviderRequest) {
		targetRole := "validation_input_supplement"
		selection := rc.RuntimeTargetSelection{
			PrerequisiteID:        "target-selection-1",
			OwnerModuleID:         rc.RuntimeModuleFile,
			TargetRole:            targetRole,
			SelectorRef:           "workspace-relative-new-file-target",
			SelectorOwnerRef:      rc.RuntimeModuleFile,
			SelectorSubjectRef:    targetRole,
			SelectorCandidateRefs: []string{targetRef},
			Disposition:           rc.RuntimeTargetSelectionCreate,
			ProspectiveTargetRef:  targetRef,
			ObservedRevision:      "tree-1",
		}
		selection.SnapshotID = rc.StableRuntimeTargetSelectionSnapshotID(selection)
		fileInventory := rc.RuntimeOperationAdmissibility{
			PrerequisiteID: "file-adm",
			OwnerModuleID:  rc.RuntimeModuleFile,
			OperationKinds: []string{rc.StepKindFileWrite},
			OperationVariants: []rc.RuntimeOperationAdmissibilityVariant{{
				Kind:                  rc.StepKindFileWrite,
				AllowedTargetPolicies: []rc.RuntimeOperationTargetPolicy{rc.RuntimeOperationTargetPolicyProspectiveOwnerTarget},
				SelectorRefs:          []string{"workspace-relative-new-file-target"},
				ConstraintRefs:        []string{"workspace-relative-path"},
			}},
			SelectorRefs:     []string{"workspace-relative-new-file-target"},
			ConstraintRefs:   []string{"workspace-relative-path"},
			ObservedRevision: "file-rev-1",
		}
		fileInventory.SnapshotID = rc.StableRuntimeOperationAdmissibilitySnapshotID(fileInventory)

		definition := baseRevReq.SemanticContext.Definition
		definition.CapabilityContract = []string{rc.StepKindFileWrite}
		execution := rc.RuntimeExecutionContract{StateChangePolicy: rc.RuntimeStateChangeAllowedButNotRequired}
		prefix := rc.StableRuntimeCandidatePrefixHashWithExecutionContract(definition, execution)

		facts := rc.RuntimeFacts{
			WorkspaceID:        baseRevReq.SemanticContext.WorkspaceID,
			RunID:              baseRevReq.SemanticContext.RunID,
			DefinitionRevision: definition.Revision,
			EvidenceRevision:   rc.InitialRuntimeEvidenceRevision,
			Focus: rc.CoverageFocus{
				ID:                    "focus-1",
				CoverageWorkItemIDs:   []common.CoverageWorkItemID{cwiID},
				ProspectiveTargetRefs: []string{targetRef},
				TargetRole:            targetRole,
			},
			Coverage:     []rc.RuntimeCoverageItemFact{{ID: cwiID, State: rc.RuntimeCoverageItemStateOpen}},
			Capabilities: rc.RuntimeCapabilities{StateChangeKinds: []string{rc.StepKindFileWrite}},
			Resources: rc.RuntimeResourceFacts{
				ProviderCeiling:          baseRevReq.SemanticContext.ProviderCeiling,
				TargetSelection:          &selection,
				OperationAdmissibilities: []rc.RuntimeOperationAdmissibility{shellAdmissibility, fileInventory},
			},
			Activation: rc.RuntimeActivationContext{
				ProviderSelection: rc.ProviderInferenceSelection{Target: baseRevReq.SemanticContext.ProviderCeiling.Selection.Target},
				ExecutionContract: execution,
			},
		}
		if withAddition {
			failureCopy := candCtx.Failure.Clone()
			facts.Failure = &failureCopy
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
		c := rc.RuntimeCandidateContextForDecision(facts, decision, nil)
		manifest := runtimeCandidateManifestForRequest(t, decision, c)
		wire, err := rc.BuildRuntimeCandidateWireContract(manifest)
		if err != nil {
			t.Fatal(err)
		}
		expected := rc.RuntimeExpectedDocumentContract{
			SchemaVersion:             rc.RuntimeExpectedDocumentSchemaCurrent,
			DocumentKind:              rc.RuntimeProviderDocumentOperations,
			OperationsContextEncoding: rc.RuntimeOperationsContextEncoding,
			ManifestHash:              manifest.Hash,
			WireContractHash:          wire.Hash,
			LogicalRequestID:          "nsc-addition-test",
			StablePrefixHash:          prefix,
			MaxOutputTokens:           c.Resources.ProviderCeiling.EffectiveMaxOutputTokens,
			MaxRecoveryAttempts:       1,
		}
		expected.Hash = rc.StableRuntimeExpectedDocumentHash(expected)
		req := models.RuntimeCandidateRequest{
			DocumentKind:      rc.RuntimeProviderDocumentOperations,
			RequestIdentity:   rc.RuntimeCandidateRequestIdentity{LogicalRequestID: expected.LogicalRequestID},
			Decision:          decision,
			Transaction:       decision.AuthorityTransaction(),
			StablePrefixHash:  prefix,
			ExpectedDocument:  &expected,
			CandidateManifest: manifest,
			DefinitionContext: definition,
			CandidateContext:  c,
		}
		providerReq, err := runtimeProviderRequest(req)
		if err != nil {
			t.Fatalf("runtimeProviderRequest(withAddition=%t): %v", withAddition, err)
		}
		return req, providerReq
	}

	reqWithout, pWithout := renderAdditionRequest(false)
	reqWith, pWith := renderAdditionRequest(true)
	if reqWithout.StablePrefixHash != reqWith.StablePrefixHash {
		t.Fatalf("ExistingInputFiles caused StablePrefixHash drift: %q vs %q", reqWithout.StablePrefixHash, reqWith.StablePrefixHash)
	}
	for i := 0; i < 3; i++ {
		if pWithout.PromptContext.Sections[i].Content != pWith.PromptContext.Sections[i].Content {
			t.Fatalf("ExistingInputFiles changed C%d prefix section", i)
		}
	}

	var shared runtimeCandidateSharedContextProjection
	if err := json.Unmarshal([]byte(pWith.PromptContext.Sections[3].Content), &shared); err != nil {
		t.Fatal(err)
	}
	if shared.SharedFileReferenceRule != runtimeCandidateSharedFileReferenceRule || len(shared.SharedFiles) != 3 {
		t.Fatalf("unexpected sharedFiles count/rule for ExistingInputFiles: rule=%q count=%d", shared.SharedFileReferenceRule, len(shared.SharedFiles))
	}
	gen := shared.ValidationGenerationContexts[0]
	if len(gen.ExistingInputFileRefs) != 2 || len(gen.ExistingInputFiles) != 2 ||
		gen.ExistingInputFiles[0].Content != "" || gen.ExistingInputFiles[1].Content != "" {
		t.Fatalf("ExistingInputFiles were not compacted into ExistingInputFileRefs: %+v", gen)
	}
	if err := validateRuntimeCandidateContextIntegrity(reqWith.DefinitionContext, reqWith.CandidateContext, reqWith.CandidateManifest, 0, nil, pWith.ContextBudget, pWith.PromptContext); err != nil {
		t.Fatalf("candidate context integrity rejected compacted ExistingInputFiles: %v", err)
	}
	metrics := runtimeProviderContextSectionMetrics(pWith.PromptContext.Sections[3], pWith.PromptContext)
	if metrics.LocalReferences != len(gen.FileRefs)+len(gen.ExistingInputFileRefs) || metrics.ExpandedBytes <= metrics.BodyBytes {
		t.Fatalf("metrics did not account for ExistingInputFileRefs expansion: %+v", metrics)
	}

	// Tampering an ExistingInputFileRef hash must be rejected cleanly by expandRuntimeCandidateGenerationFileRefs.
	sources := runtimeCandidateSharedFileBodySources(shared.SharedFiles)
	tampered := slices.Clone(shared.ValidationGenerationContexts)
	tampered[0].ExistingInputFiles = slices.Clone(gen.ExistingInputFiles)
	tampered[0].ExistingInputFiles[0].ContentHash = strings.Repeat("e", 64)
	if err := expandRuntimeCandidateGenerationFileRefs(tampered, sources, nil); err == nil {
		t.Fatal("tampered ExistingInputFiles ContentHash passed expansion")
	}
}
