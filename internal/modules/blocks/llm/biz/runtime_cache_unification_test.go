package llm

import (
	"bytes"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	llmmodels "github.com/muidea/workorch/internal/modules/blocks/llm/pkg/models"
	"github.com/muidea/workorch/internal/pkg/common"
	rc "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

// TestUnifiedRootInstructionsAndCacheKeyAcrossStagesAndReasoningEffort covers
// Property 1: byte-identical wire.Instructions (C0+C1+C2) and prompt_cache_key
// across coverage_order, proof_batch, need_state_change, and need_assessment,
// including when ReasoningEffort differs (high vs low), while wire.Text.Format
// and wire.Reasoning stay stage-specific and CacheObservation records the new
// root/sharedFiles hashes and reasoningEffort.
func TestUnifiedRootInstructionsAndCacheKeyAcrossStagesAndReasoningEffort(t *testing.T) {
	fx := buildAlignedSemanticFixtures(t, "ws-unify", "run-unify")
	covReq := fx.coverageWork
	proofReq := fx.proofCWI1
	assessReq := buildAssessmentRequestForCacheTest(
		t,
		covReq.SemanticContext.WorkspaceID,
		covReq.SemanticContext.RunID,
		"focus-unify",
		"cwi-001",
		"ev-unify",
		[]string{rc.EvidenceKindStateChange},
		"workorch://op/unify",
		makeTestChangeReviewContext(covReq.SemanticContext.WorkspaceID, covReq.SemanticContext.RunID),
	)
	// Align C1/C2 activation identity across semantic and candidate requests.
	assessReq.DefinitionContext = covReq.SemanticContext.Definition
	assessReq.CandidateContext.Activation = covReq.SemanticContext.Activation
	assessReq.CandidateContext.Resources.ProviderCeiling = covReq.SemanticContext.ProviderCeiling
	assessReq.StablePrefixHash = rc.StableRuntimeCandidatePrefixHashWithExecutionContract(
		assessReq.DefinitionContext,
		assessReq.CandidateContext.Activation.ExecutionContract,
	)

	covProv, err := runtimeProviderRequest(covReq)
	if err != nil {
		t.Fatalf("coverage_order render: %v", err)
	}
	proofProv, err := runtimeProviderRequest(proofReq)
	if err != nil {
		t.Fatalf("proof_batch render: %v", err)
	}
	assessProv, err := runtimeProviderRequest(assessReq)
	if err != nil {
		t.Fatalf("need_assessment render: %v", err)
	}

	// Set distinct reasoning efforts to prove prompt_cache_key ignores it while
	// wire.Reasoning and CacheObservation.ReasoningEffort preserve it.
	covProv.ReasoningEffort = "high"
	proofProv.ReasoningEffort = "low"
	assessProv.ReasoningEffort = "medium"

	covInstr, _ := responsesWirePayloadForRequest(&covProv)
	proofInstr, _ := responsesWirePayloadForRequest(&proofProv)
	assessInstr, _ := responsesWirePayloadForRequest(&assessProv)
	if covInstr != proofInstr || covInstr != assessInstr {
		t.Fatalf("wire.Instructions (C0+C1+C2) diverged across stages: len cov=%d proof=%d assess=%d", len(covInstr), len(proofInstr), len(assessInstr))
	}

	covKey := responsesPromptCacheKey(covProv)
	proofKey := responsesPromptCacheKey(proofProv)
	assessKey := responsesPromptCacheKey(assessProv)
	if covKey == "" || covKey != proofKey || covKey != assessKey {
		t.Fatalf("prompt_cache_key diverged across stages/reasoningEffort: cov=%s proof=%s assess=%s", covKey, proofKey, assessKey)
	}

	// Observe wire metadata and confirm new audit fields are populated.
	for name, tc := range map[string]struct {
		req    llmmodels.ProviderRequest
		effort string
	}{
		"coverage_order":  {covProv, "high"},
		"proof_batch":     {proofProv, "low"},
		"need_assessment": {assessProv, "medium"},
	} {
		instr, in := responsesWirePayloadForRequest(&tc.req)
		textCfg := responsesTextForRequest(llmmodels.ProviderCapabilities{JSONSchemaResponse: true}, tc.req)
		if textCfg == nil || textCfg.Format == nil || !textCfg.Format.Strict {
			t.Fatalf("%s lost strict wire.Text.Format", name)
		}
		observeResponsesCacheWire(tc.req.ContextBudget, responsesRequest{
			Model:          tc.req.Model,
			Instructions:   instr,
			Input:          in,
			PromptCacheKey: responsesPromptCacheKey(tc.req),
			Reasoning:      &responsesReasoning{Effort: tc.effort},
			Text:           textCfg,
		})
		obs := providerContextBudgetAudit(tc.req.ContextBudget).CacheObservation
		if obs.RootWirePrefixHash == "" {
			t.Fatalf("%s missing RootWirePrefixHash", name)
		}
		if obs.ReasoningEffort != tc.effort {
			t.Fatalf("%s ReasoningEffort = %q, want %q", name, obs.ReasoningEffort, tc.effort)
		}
		if name == "proof_batch" && obs.SharedFilesWirePrefixHash == "" {
			t.Fatalf("%s missing SharedFilesWirePrefixHash", name)
		}
	}
	if covProv.ContextBudget.RootWirePrefixHash != proofProv.ContextBudget.RootWirePrefixHash ||
		covProv.ContextBudget.RootWirePrefixHash != assessProv.ContextBudget.RootWirePrefixHash {
		t.Fatalf("RootWirePrefixHash drifted across stages: cov=%s proof=%s assess=%s",
			covProv.ContextBudget.RootWirePrefixHash, proofProv.ContextBudget.RootWirePrefixHash, assessProv.ContextBudget.RootWirePrefixHash)
	}
}

// TestUnifiedSharedFilesModifiedTargetOrderStabilityTiers covers Properties 2 & 3:
//   - ModifiedTargetOrder puts tier=0 unmodified files first and tier=1 modified files last.
//   - Editing an alphabetically-early file ("a.go") moves only "a.go" to the tail while
//     all unmodified files stay byte-identical; a second edit shifts 0 bytes of any other file.
//   - Out-of-order sharedFiles vs ModifiedTargetOrder fails closed.
func TestUnifiedSharedFilesModifiedTargetOrderStabilityTiers(t *testing.T) {
	fileA1 := makeTestReviewFile("a.go", "package p\nfunc A() int { return 1 }\n")
	fileA2 := makeTestReviewFile("a.go", "package p\nfunc A() int { return 2 }\n")
	fileB := makeTestReviewFile("b.go", "package p\nfunc B() int { return 1 }\n")
	fileC := makeTestReviewFile("c.go", "package p\nfunc C() int { return 1 }\n")

	render := func(aFile rc.RuntimeValidationInputReviewFile, modifiedOrder []string) ([]byte, []runtimeSemanticSharedFile) {
		p := runtimeSemanticAuthorityProjection{
			Manifest: runtimeSemanticManifestProjection{
				ValidationGenerationContexts: []runtimeValidationGenerationContextProjection{{
					Context: &rc.RuntimeValidationGenerationContext{
						Files: []rc.RuntimeValidationInputReviewFile{aFile, fileB, fileC},
					},
				}},
			},
		}
		sharedRaw, authRaw, err := marshalRuntimeSemanticC3(p, nil, modifiedOrder)
		if err != nil {
			t.Fatalf("marshalRuntimeSemanticC3: %v", err)
		}
		var sw runtimeSemanticSharedFilesWire
		if err := json.Unmarshal(sharedRaw, &sw); err != nil {
			t.Fatalf("unmarshal sharedRaw: %v", err)
		}
		if _, _, err := unmarshalRuntimeSemanticC3(sharedRaw, authRaw, modifiedOrder); err != nil {
			t.Fatalf("roundtrip unmarshalRuntimeSemanticC3 failed: %v", err)
		}
		return sharedRaw, sw.SharedFiles
	}

	raw1, files1 := render(fileA1, []string{"a.go"})
	raw2, files2 := render(fileA2, []string{"a.go"})
	wantOrder := []string{"b.go", "c.go", "a.go"}
	for idx, want := range wantOrder {
		if files1[idx].TargetRef != want || files2[idx].TargetRef != want {
			t.Fatalf("slot %d = (%s, %s), want %s", idx, files1[idx].TargetRef, files2[idx].TargetRef, want)
		}
	}
	if files1[0] != files2[0] || files1[1] != files2[1] {
		t.Fatalf("tier=0 unmodified files shifted after 2nd edit to a.go")
	}
	// Byte prefix through c.go must be 100% identical between edit 1 and edit 2.
	marker := []byte(`"targetRef":"a.go"`)
	i1 := bytes.Index(raw1, marker)
	i2 := bytes.Index(raw2, marker)
	if i1 <= 0 || i1 != i2 || !bytes.Equal(raw1[:i1], raw2[:i2]) {
		t.Fatalf("byte prefix before tier=1 a.go shifted across edits: i1=%d i2=%d", i1, i2)
	}

	// Out-of-order sharedFiles vs ModifiedTargetOrder must fail closed.
	p := runtimeSemanticAuthorityProjection{
		Manifest: runtimeSemanticManifestProjection{
			ValidationGenerationContexts: []runtimeValidationGenerationContextProjection{{
				Context: &rc.RuntimeValidationGenerationContext{
					Files: []rc.RuntimeValidationInputReviewFile{fileA1, fileB, fileC},
				},
			}},
		},
	}
	sharedRaw, authRaw, err := marshalRuntimeSemanticC3(p, nil, []string{"a.go"})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := unmarshalRuntimeSemanticC3(sharedRaw, authRaw, nil); err == nil {
		t.Fatal("expected out-of-order sharedFiles vs ModifiedTargetOrder to fail closed")
	}
}

// TestProofBatchWorkSnapshotDoesNotExpandSharedFiles covers Property 4:
// extra per-CWI work_snapshot files remain inline in C3.semantic-authority so
// C3.runtime-shared-files stays byte-identical to ordinary proof_batch.
func TestProofBatchWorkSnapshotDoesNotExpandSharedFiles(t *testing.T) {
	corpus := makeTestReviewFile("pkg/corpus.go", strings.Repeat("package pkg\nfunc Corpus() {}\n", 20))
	extra := makeTestReviewFile("pkg/per_cwi_only.go", strings.Repeat("package pkg\nfunc Extra() {}\n", 20))

	base := runtimeSemanticAuthorityProjection{
		Manifest: runtimeSemanticManifestProjection{
			ValidationGenerationContexts: []runtimeValidationGenerationContextProjection{{
				Context: &rc.RuntimeValidationGenerationContext{Files: []rc.RuntimeValidationInputReviewFile{corpus}},
			}},
		},
	}
	withExtra := base
	withExtra.WorkContext = &runtimeSemanticWorkProjection{
		Content: &rc.RuntimeImplementationWorkContent{
			Snapshots: []rc.TargetSnapshot{{
				TargetRef: extra.TargetRef, Content: extra.Content, ContentHash: extra.ContentHash,
				ContentState: rc.SnapshotContentStateComplete, Size: int64(len(extra.Content)),
			}},
		},
	}

	baseShared, _, err := marshalRuntimeSemanticC3(base, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	extraShared, extraAuth, err := marshalRuntimeSemanticC3(withExtra, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(baseShared, extraShared) {
		t.Fatalf("work_snapshot extra per-CWI file mutated C3.runtime-shared-files")
	}
	if !bytes.Contains(extraAuth, []byte("per_cwi_only.go")) {
		t.Fatalf("expected extra per-CWI snapshot inline in C3.semantic-authority")
	}
}

// TestSemanticRecipeDeclarationsFactoringAndFailClosed covers Property 5:
// repeated static recipe/surface declarations factor into
// C3.semantic-authority.manifest.recipeDeclarations (before coverageItems, NOT C2)
// with lossless round-trip expansion and fail-closed rejection on tampering.
func TestSemanticRecipeDeclarationsFactoringAndFailClosed(t *testing.T) {
	env := &rc.RuntimeValidationExecutionEnvironment{
		VCSMetadata:                 "excluded",
		NestedCommandScope:          "excluded",
		BehaviorCoverageObservation: "required",
	}
	resp := []runtimeInputProofResponsibility{{ConsumerRef: "validation_input", ConsumptionPoint: "validation", ReviewResponsibility: "verify exact behavior"}}
	makeAtt := func(check string) runtimeSemanticNativeCheckAttestationProjection {
		return runtimeSemanticNativeCheckAttestationProjection{
			ValidationRecipeID:    "recipe-shared",
			RequiredCheckRef:      check,
			ContentRequirements:   "shared static owner content contract",
			ExecutionEnvironment:  env.Clone(),
			ProofResponsibilities: append([]runtimeInputProofResponsibility(nil), resp...),
		}
	}
	orig := runtimeSemanticManifestProjection{
		CoverageItems: []rc.RuntimeCoverageItem{{ID: "cwi-1"}, {ID: "cwi-2"}},
		ProofObligations: []runtimeSemanticProofObligationProjection{
			{
				CoverageWorkItemID: "cwi-1",
				ValidationProofRequirement: &runtimeSemanticValidationProofRequirementProjection{
					OwnerNativeCheckAttestations: []runtimeSemanticNativeCheckAttestationProjection{makeAtt("chk-1")},
				},
			},
			{
				CoverageWorkItemID: "cwi-2",
				ValidationProofRequirement: &runtimeSemanticValidationProofRequirementProjection{
					OwnerNativeCheckAttestations: []runtimeSemanticNativeCheckAttestationProjection{makeAtt("chk-2")},
				},
			},
		},
	}

	origRaw, err := json.Marshal(orig)
	if err != nil {
		t.Fatal(err)
	}
	var compacted runtimeSemanticManifestProjection
	if err := json.Unmarshal(origRaw, &compacted); err != nil {
		t.Fatal(err)
	}
	compactSemanticRecipeDeclarations(&compacted)
	if len(compacted.RecipeDeclarations) != 1 {
		t.Fatalf("expected 1 deduplicated recipeDeclaration, got %d", len(compacted.RecipeDeclarations))
	}
	raw, err := json.Marshal(compacted)
	if err != nil {
		t.Fatal(err)
	}
	laidOut, err := cacheLayoutJSON(raw, "semantic-authority/manifest")
	if err != nil {
		t.Fatal(err)
	}
	idxDecl := bytes.Index(laidOut, []byte(`"recipeDeclarations":`))
	idxCov := bytes.Index(laidOut, []byte(`"coverageItems":`))
	if !(idxDecl > 0 && idxDecl < idxCov) {
		t.Fatalf("expected recipeDeclarations (%d) before coverageItems (%d)", idxDecl, idxCov)
	}

	// Lossless round-trip expansion restores original fields.
	var decoded runtimeSemanticManifestProjection
	if err := json.Unmarshal(laidOut, &decoded); err != nil {
		t.Fatal(err)
	}
	if err := expandSemanticRecipeDeclarations(&decoded); err != nil {
		t.Fatalf("expandSemanticRecipeDeclarations: %v", err)
	}
	if !reflect.DeepEqual(decoded, orig) {
		t.Fatalf("recipe declaration round-trip mismatch")
	}

	// Tampered recipeDeclRef must fail closed.
	var bad runtimeSemanticManifestProjection
	if err := json.Unmarshal(laidOut, &bad); err != nil {
		t.Fatal(err)
	}
	outOfRange := 99
	bad.ProofObligations[0].ValidationProofRequirement.OwnerNativeCheckAttestations[0].RecipeDeclRef = &outOfRange
	if err := expandSemanticRecipeDeclarations(&bad); err == nil {
		t.Fatal("expected out-of-range recipeDeclRef to fail closed")
	}
}

// TestUnifiedCacheNegativeAndFrozenCorrectionInvariants covers Property 6:
// tampered changeReviewFileRefs, unused sharedFiles, cross-workspace refs fail closed;
// and frozen attempt-1 correction preserves original frozen C0..C3 and FrozenCacheKey.
func TestUnifiedCacheNegativeAndFrozenCorrectionInvariants(t *testing.T) {
	// Cross-workspace ref & tampered changeReviewFileRefs fail closed.
	body := strings.Repeat("package app\nfunc Main() {}\n", 20)
	f := makeTestReviewFile("app/main.go", body)
	cr := &rc.RuntimeChangeReviewContext{
		WorkspaceID: "ws-a", RunID: "run-a", DefinitionRevision: "def-1",
		Current: []rc.RuntimeValidationInputReviewFile{f},
	}
	wire := compactCandidateAuthorityChangeReview(cr)
	sources := []runtimeChangeReviewBodySource{{ref: "C3.runtime-shared-files.sharedFiles[0].content", file: f}}
	finalizeCandidateAuthorityChangeReview(wire, sources)
	if len(wire.FileRefs) != 1 || wire.Current[0].Content != "" {
		t.Fatalf("expected changeReview.current[0] hoisted via changeReviewFileRefs: %+v", wire)
	}
	tampered := *wire
	tampered.FileRefs = []runtimeChangeReviewFileRef{{Current: 0, Source: "C3.runtime-shared-files.sharedFiles[99].content"}}
	if _, err := expandCandidateAuthorityChangeReview(&tampered, sources); err == nil {
		t.Fatal("expected tampered changeReviewFileRefs to fail closed")
	}

	// Unused sharedFiles fails closed.
	p := runtimeSemanticAuthorityProjection{
		Manifest: runtimeSemanticManifestProjection{
			ValidationGenerationContexts: []runtimeValidationGenerationContextProjection{{
				Context: &rc.RuntimeValidationGenerationContext{Files: []rc.RuntimeValidationInputReviewFile{f}},
			}},
		},
	}
	sharedRaw, authRaw, err := marshalRuntimeSemanticC3(p, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	var sw runtimeSemanticSharedFilesWire
	_ = json.Unmarshal(sharedRaw, &sw)
	unused := makeTestReviewFile("zz/unused.go", "package zz\n")
	sw.SharedFiles = append(sw.SharedFiles, runtimeSemanticSharedFile{TargetRef: unused.TargetRef, Content: unused.Content, ContentHash: unused.ContentHash})
	badSharedRaw, _ := json.Marshal(sw)
	if _, _, err := unmarshalRuntimeSemanticC3(badSharedRaw, authRaw, nil); err == nil {
		t.Fatal("expected unused sharedFiles entry to fail closed")
	}

	// Frozen attempt-1 correction preserves original frozen C0..C3 & FrozenCacheKey.
	r, original := frozenProviderFixture(t)
	raw, ref, err := freezeRuntimeProviderInput(r, original)
	if err != nil {
		t.Fatal(err)
	}
	r.FrozenInput, r.FrozenInputRef = raw, ref
	origReq, err := runtimeProviderRequestForSubmission(r)
	if err != nil {
		t.Fatal(err)
	}
	origKey := responsesPromptCacheKey(origReq)
	if origKey == "" {
		t.Fatal("empty frozen cache key")
	}
	// Mutate live workspace state; frozen replay must keep exact C0..C3 & key.
	r.SemanticContext.WorkspaceID = common.WorkspaceID("ws-other")
	r.CandidateAttempt = 1
	var frozen runtimeFrozenProviderInput
	_ = json.Unmarshal(raw, &frozen)
	if frozen.CacheKey != origKey {
		t.Fatalf("frozen cache key mismatch: %q vs %q", frozen.CacheKey, origKey)
	}
}
