package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	llmmodels "github.com/muidea/workorch/internal/modules/blocks/llm/pkg/models"
	"github.com/muidea/workorch/internal/pkg/common"
	rc "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

func cacheJSONValue(t testing.TB, raw []byte) any {
	t.Helper()
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		t.Fatal(err)
	}
	return value
}

func assertRuntimeCacheLayoutOperations(t *testing.T, input llmmodels.RuntimeCandidateRequest) {
	t.Helper()
	old, err := runtimeProviderRequest(input)
	if err != nil {
		t.Fatal(err)
	}
	expected := input.ExpectedDocument.Clone()
	expected.OperationsContextEncoding = rc.RuntimeOperationsContextEncoding
	input.ExpectedDocument = &expected
	modern, err := runtimeProviderRequest(input)
	if err != nil {
		t.Fatal(err)
	}
	if modern.Schema != old.Schema {
		t.Fatal("v4 changed strict transport grammar")
	}
	beforeShared := cacheJSONValue(t, []byte(old.PromptContext.Sections[3].Content)).(map[string]any)
	afterShared := cacheJSONValue(t, []byte(modern.PromptContext.Sections[3].Content)).(map[string]any)
	if !reflect.DeepEqual(beforeShared, afterShared) {
		t.Fatal("v4 changed C3 shared context")
	}
	before := cacheJSONValue(t, []byte(old.PromptContext.Sections[4].Content)).(map[string]any)
	after := cacheJSONValue(t, []byte(modern.PromptContext.Sections[4].Content)).(map[string]any)
	decision := after["decision"].(map[string]any)
	if decision["FocusRef"] != "context.focus" {
		t.Fatal("duplicate focus was not explicitly referenced")
	}
	if !reflect.DeepEqual(before, after) {
		t.Fatal("v4 lost or changed authority, constraint, source body or binding")
	}
	if !strings.HasPrefix(modern.PromptContext.Sections[4].Content, `{"outputContract":`) {
		t.Fatal("static outputContract does not lead C3.runtime-authority")
	}
	idxCtx := strings.Index(modern.PromptContext.Sections[4].Content, `,"context":`)
	idxDec := strings.Index(modern.PromptContext.Sections[4].Content, `,"decision":`)
	if idxCtx <= 0 || idxDec <= idxCtx {
		t.Fatalf("volatile decision precedes reusable context: ctx=%d dec=%d", idxCtx, idxDec)
	}
	for _, i := range []int{0, 1, 2, 3, 5, 6} {
		if modern.PromptContext.Sections[i].Content != old.PromptContext.Sections[i].Content {
			t.Fatalf("v4 changed section %d", i)
		}
	}
	for _, strict := range []bool{false, true} {
		modern.Config.Capabilities.JSONSchemaResponse = strict
		old.Config.Capabilities.JSONSchemaResponse = strict
		modern.RawTextOutput = !strict
		old.RawTextOutput = !strict
		if responsesPromptCacheKey(modern) != responsesPromptCacheKey(old) || responsesCacheSchemaScope(modern) != "runtime/operations-schema" {
			t.Fatal("C3 layout fragmented stable routing family")
		}
		if !reflect.DeepEqual(responsesTextForRequest(modern.Config.Capabilities, modern), responsesTextForRequest(old.Config.Capabilities, old)) {
			t.Fatal("new layout changed native transport schema")
		}
		firstInstr, first := responsesWirePayloadForRequest(&modern)
		secondInstr, second := responsesWirePayloadForRequest(&modern)
		if firstInstr != secondInstr || !bytes.Equal(first, second) {
			t.Fatal("snapshot recovery changed provider wire")
		}
	}
	broken := modern
	prompt := *modern.PromptContext
	prompt.Sections = append([]llmmodels.PromptSection(nil), prompt.Sections...)
	broken.PromptContext = &prompt
	prompt.Sections[4].Content = strings.Replace(prompt.Sections[4].Content, `"FocusRef":"context.focus"`, `"FocusRef":"other.focus"`, 1)
	budget := *modern.ContextBudget
	if validateRuntimeCandidateContextIntegrity(input.DefinitionContext, input.CandidateContext, input.CandidateManifest, 0, nil, &budget, &prompt) == nil {
		t.Fatal("foreign focus reference passed current-context guard")
	}
	limited := input
	ceiling := *input.CandidateContext.Resources.ProviderCeiling
	ceiling.MaxBytes = 1
	limited.CandidateContext.Resources.ProviderCeiling = &ceiling
	generation, err := (&Biz{}).GenerateCandidate(context.Background(), limited)
	if err == nil || !strings.Contains(err.Error(), "exceeds provider ceiling") || generation.Audit == nil || generation.Audit.ProviderSubmitted {
		t.Fatal("v4 bypassed operations ceiling before provider submission", err)
	}
}

func TestCacheLayoutKeepsExactScalarsArrayOrderAndSourceBodies(t *testing.T) {
	raw := []byte(`{"schema":{"properties":{"manifestHash":{"const":"old"},"prospectiveConstraintRefs":{"items":{"enum":["repository-state-snapshot:capability-state-old"]},"type":"array"},"value":{"type":"string"}}},"manifest":{"hash":"change"},"outputInstruction":"original","planStep":"proof_batch","definitionSeed":{"hash":"stable"},"runId":"r","workspaceId":"w","extra":{"number":9007199254740993,"empty":[],"absent":null,"ordered":["z","a"],"source":"{\"manifestHash\":\"untrusted\"}\n<&>"}}`)
	out, err := cacheLayoutJSON(raw, "semantic-authority")
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(cacheJSONValue(t, raw), cacheJSONValue(t, out)) {
		t.Fatal("layout changed JSON values")
	}
	if len(out) != len(raw) || !bytes.Contains(out, []byte("9007199254740993")) {
		t.Fatal("layout re-encoded scalar or changed size")
	}
	again, err := cacheLayoutJSON(out, "semantic-authority")
	if err != nil || !bytes.Equal(again, out) {
		t.Fatal("layout is not deterministic/idempotent")
	}
	changed := bytes.Replace(raw, []byte(`"const":"old"`), []byte(`"const":"new"`), 1)
	next, err := cacheLayoutJSON(changed, "semantic-authority")
	if err != nil {
		t.Fatal(err)
	}
	if sharedCacheBytes(out, next) <= sharedCacheBytes(raw, changed) {
		t.Fatal("current manifest const still splits reusable schema first")
	}
	prospectiveChanged := bytes.Replace(raw, []byte("capability-state-old"), []byte("capability-state-new"), 1)
	prospectiveNext, err := cacheLayoutJSON(prospectiveChanged, "semantic-authority")
	if err != nil {
		t.Fatal(err)
	}
	if sharedCacheBytes(out, prospectiveNext) <= bytes.Index(out, []byte(`"value":`)) {
		t.Fatalf("prospectiveConstraintRefs enum drifted ahead of stable schema properties: shared=%d valuePos=%d out=%s", sharedCacheBytes(out, prospectiveNext), bytes.Index(out, []byte(`"value":`)), out)
	}
	for _, bad := range []string{`{"x":1,"x":2}`, `{"x":[{"a":1,"a":2}]}`, `{} {}`, `{"x":`} {
		if _, err := cacheLayoutJSON([]byte(bad), "semantic-authority"); err == nil {
			t.Fatal("ambiguous compiler JSON accepted")
		}
	}
}

func sharedCacheBytes(a, b []byte) int {
	n := min(len(a), len(b))
	for i := 0; i < n; i++ {
		if a[i] != b[i] {
			return i
		}
	}
	return n
}

func TestCacheLayoutSemanticPreservesContractsAndRejectsUnknownVersion(t *testing.T) {
	input := runtimeSemanticRequestWithExpectedDocument(t)
	original, err := runtimeSemanticPlanProviderRequest(input)
	if err != nil {
		t.Fatal(err)
	}
	expected := input.ExpectedDocument.Clone()
	expected.SemanticContextEncoding = rc.RuntimeSemanticContextEncoding
	expected.Hash = rc.StableRuntimeExpectedDocumentHash(expected)
	input.ExpectedDocument = &expected
	modern, err := runtimeSemanticPlanProviderRequest(input)
	if err != nil {
		t.Fatal(err)
	}
	if modern.Schema != original.Schema {
		t.Fatal("semantic strict transport schema changed")
	}
	for i := range original.PromptContext.Sections {
		a, b := original.PromptContext.Sections[i], modern.PromptContext.Sections[i]
		if a.Role != b.Role || a.ID != b.ID {
			t.Fatal("message role/section changed")
		}
		if i == 3 || i == 4 {
			if !reflect.DeepEqual(cacheJSONValue(t, []byte(a.Content)), cacheJSONValue(t, []byte(b.Content))) {
				t.Fatal("semantic current context changed")
			}
		} else if a.Content != b.Content {
			t.Fatalf("semantic C%d changed", i)
		}
	}
	if responsesPromptCacheKey(modern) != responsesPromptCacheKey(original) {
		t.Fatal("C3 layout changed prefix key")
	}
	input.ExpectedDocument.SemanticContextEncoding = "unknown"
	if _, err := runtimeSemanticPlanProviderRequest(input); err == nil {
		t.Fatal("unsupported semantic context encoding accepted")
	}
}

func TestCacheLayoutParallelWorkspaceProfilesKeepDistinctContexts(t *testing.T) {
	for _, scenario := range []struct{ workspace, goal string }{{"customer-a", "compute a schedule"}, {"customer-b", "analyze an archive"}, {"customer-c", "plan a landscape"}, {"customer-d", "draft a syllabus"}} {
		t.Run(scenario.workspace, func(t *testing.T) {
			t.Parallel()
			input := runtimeSemanticProviderTestRequest(t)
			c := &input.SemanticContext
			c.WorkspaceID, c.RunID = common.WorkspaceID(scenario.workspace), common.RunID("run-"+scenario.workspace)
			c.Definition.Revision = "definition-" + scenario.workspace
			c.Definition.GoalDefinition = scenario.goal
			c.Activation.ExecutionContract.ProfileContracts = []rc.RuntimeProfileContract{{ID: "profile-" + scenario.workspace, AcceptanceDimensions: []rc.RuntimeAcceptanceDimension{{ID: "criterion", Description: scenario.goal}}}}
			seed, err := rc.CompileRuntimeDefinitionSeed(c.Definition, c.Activation, c.DefinitionSeed.CoverageItems, c.DefinitionSeed.Slices)
			if err != nil {
				t.Fatal(err)
			}
			c.DefinitionSeed = seed
			input.SemanticManifest.WorkspaceID, input.SemanticManifest.RunID = c.WorkspaceID, c.RunID
			input.SemanticManifest.DefinitionRevision, input.SemanticManifest.DefinitionSeedHash = c.Definition.Revision, seed.Hash
			input.SemanticManifest.Hash = rc.StableRuntimeSemanticPlanManifestHash(input.SemanticManifest)
			input.StablePrefixHash = rc.StableRuntimeCandidatePrefixHashWithExecutionContract(c.Definition, c.Activation.ExecutionContract)
			refreshSemanticProgressForTest(t, &input)
			input.ExpectedDocument = &rc.RuntimeExpectedDocumentContract{SemanticContextEncoding: rc.RuntimeSemanticContextEncoding, MaxOutputTokens: c.ProviderCeiling.EffectiveMaxOutputTokens}
			original, err := runtimeSemanticPlanProviderRequest(input)
			if err != nil {
				t.Fatal(err)
			}
			input.ExpectedDocument.SemanticContextEncoding = rc.RuntimeSemanticContextEncoding
			r, err := runtimeSemanticPlanProviderRequest(input)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(cacheJSONValue(t, []byte(original.PromptContext.Sections[3].Content)), cacheJSONValue(t, []byte(r.PromptContext.Sections[3].Content))) {
				t.Fatal("concurrent renderer changed context")
			}
			if r.WorkspaceID != scenario.workspace || !strings.Contains(r.PromptContext.Sections[1].Content, scenario.goal) || !strings.Contains(r.PromptContext.Sections[2].Content, "profile-"+scenario.workspace) {
				t.Fatal("concurrent renderer lost exact workspace/profile context")
			}
			before := responsesPromptCacheKey(r)
			if responsesPromptCacheKey(r) != responsesPromptCacheKey(original) {
				t.Fatal("current authority polluted stable scope")
			}
			foreign := r
			foreign.WorkspaceID = "foreign"
			if responsesPromptCacheKey(foreign) == before {
				t.Fatal("workspace scopes collapsed")
			}
			altered := r
			copyPrompt := *r.PromptContext
			copyPrompt.Sections = append([]llmmodels.PromptSection(nil), r.PromptContext.Sections...)
			altered.PromptContext = &copyPrompt
			copyPrompt.Sections[1].Content = "different profile and goal"
			if responsesPromptCacheKey(altered) == before {
				t.Fatal("profile/definition content collapsed")
			}
			replay, err := runtimeSemanticPlanProviderRequest(input)
			instrR, inR := responsesWirePayloadForRequest(&r)
			instrReplay, inReplay := responsesWirePayloadForRequest(&replay)
			if err != nil || instrR != instrReplay || !bytes.Equal(inR, inReplay) {
				t.Fatal("concurrent recovery changed exact provider input", err)
			}
		})
	}
}

func TestCacheLayoutSemanticRejectsStaleUnknownAndOverBudgetBeforeSubmission(t *testing.T) {
	for _, scenario := range []struct {
		name, message string
		mutate        func(*llmmodels.RuntimeCandidateRequest)
	}{
		{"stale_prefix", "stable prefix mismatch", func(r *llmmodels.RuntimeCandidateRequest) { r.StablePrefixHash = "foreign-prefix" }},
		{"unknown_renderer", "unsupported semantic context encoding", func(r *llmmodels.RuntimeCandidateRequest) { r.ExpectedDocument.SemanticContextEncoding = "unknown" }},
		{"over_budget", "exceeds provider ceiling", func(r *llmmodels.RuntimeCandidateRequest) { r.SemanticContext.ProviderCeiling.MaxBytes = 1 }},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			request := runtimeSemanticRequestWithExpectedDocument(t)
			request.ExpectedDocument.SemanticContextEncoding = rc.RuntimeSemanticContextEncoding
			scenario.mutate(&request)
			generation, err := (&Biz{}).GenerateCandidate(context.Background(), request)
			if err == nil || !strings.Contains(err.Error(), scenario.message) || generation.Audit == nil || generation.Audit.ProviderSubmitted {
				t.Fatal("v4 failed to reject before physical submission", err)
			}
		})
	}
}

func TestCacheLayoutP15SemanticManifestAndVGCOrderingPreservesPrefix(t *testing.T) {
	baseShared := []byte(`{"sharedFiles":[{"contentHash":"shared-hash-1","content":"shared file body","targetRef":"shared.go"}],"contextEncoding":"semantic/shared-work","definitionSeed":{"hash":"seed-1"},"runId":"run-1","workspaceId":"ws-1"}`)
	laidOutShared, err := cacheLayoutJSON(baseShared, "semantic-shared-files")
	if err != nil {
		t.Fatalf("cacheLayoutJSON shared: %v", err)
	}
	if len(laidOutShared) != len(baseShared) || !reflect.DeepEqual(cacheJSONValue(t, baseShared), cacheJSONValue(t, laidOutShared)) {
		t.Fatalf("semantic-shared-files layout changed JSON values or size")
	}
	idxSharedWS := bytes.Index(laidOutShared, []byte(`"workspaceId":`))
	idxSharedSeed := bytes.Index(laidOutShared, []byte(`"definitionSeed":`))
	idxSharedFiles := bytes.Index(laidOutShared, []byte(`"sharedFiles":`))
	idxSharedTarget := bytes.Index(laidOutShared, []byte(`"targetRef":`))
	idxSharedContent := bytes.Index(laidOutShared, []byte(`"content":`))
	idxSharedHash := bytes.Index(laidOutShared, []byte(`"contentHash":"shared-hash-1"`))
	if !(idxSharedWS > 0 && idxSharedWS < idxSharedSeed && idxSharedSeed < idxSharedFiles && idxSharedFiles < idxSharedTarget && idxSharedTarget < idxSharedContent && idxSharedContent < idxSharedHash) {
		t.Fatalf("unexpected semantic-shared-files order: ws=%d seed=%d files=%d target=%d content=%d hash=%d", idxSharedWS, idxSharedSeed, idxSharedFiles, idxSharedTarget, idxSharedContent, idxSharedHash)
	}

	base := []byte(`{"schema":{"properties":{"value":{"type":"string"},"prospectiveConstraintRefs":{"items":{"enum":["repository-state-snapshot:capability-state-old"]}}}},"intentRefs":[{"work":-1,"round":0}],"sharedFileRefs":[{"scope":"generation","slot":0,"shared":0}],"referenceRule":"rule-stable","manifest":{"implementationPurpose":{"ordinal":1},"proofObligations":[{"id":"obl-old"}],"hash":"manifest-old","failureInputReviewSubjectHash":"subject-old","coverageItems":[{"id":"cwi-old"}],"validationGenerationContexts":[{"requirementHashes":["req-old"],"catalogSnapshotId":"snap-old","validationRecipeId":"recipe-1","ownerModuleId":"blocks/shell","coverageInstruction":"inst","requiredCoverage":["cwi-old"],"context":{"ObservedRevision":"rev-old","Files":[{"contentHash":"filehash-old","content":"package p\nfunc F() {}\n","targetRef":"a.go"}]}}],"ownerCatalogs":[{"id":"cat-stable"}],"allowedTargetPolicies":["exact_target"],"allowedOperationKinds":["validation/managed_session"],"allowedOwnerModuleIds":["blocks/shell"],"operationContractRevision":"op-1","definitionSeedHash":"seed-1","definitionRevision":"def-1","schemaVersion":"v1"},"batchCoverageWorkItemIds":["cwi-old"],"batchSequence":0,"batchId":"batch-old","outputInstruction":"instr-old","planStep":"proof_batch"}`)

	laidOut, err := cacheLayoutJSON(base, "semantic-authority")
	if err != nil {
		t.Fatalf("cacheLayoutJSON: %v", err)
	}
	if !reflect.DeepEqual(cacheJSONValue(t, base), cacheJSONValue(t, laidOut)) {
		t.Fatal("semantic-authority layout changed JSON values")
	}
	if len(laidOut) != len(base) {
		t.Fatalf("semantic-authority changed encoded length %d vs %d", len(laidOut), len(base))
	}
	again, err := cacheLayoutJSON(laidOut, "semantic-authority")
	if err != nil || !bytes.Equal(again, laidOut) {
		t.Fatalf("semantic-authority layout is not idempotent: err=%v", err)
	}
	// Verify manifest/referenceRule precede planStep/outputInstruction/schema,
	// ownerCatalogs/validationGenerationContexts precede coverageItems/hash/proofObligations,
	// and validationGenerationContexts[].context precedes requiredCoverage/catalogSnapshotId/requirementHashes.
	idxManifest := bytes.Index(laidOut, []byte(`"manifest":`))
	idxRule := bytes.Index(laidOut, []byte(`"referenceRule":`))
	idxPlanStep := bytes.Index(laidOut, []byte(`"planStep":`))
	idxOutputInstr := bytes.Index(laidOut, []byte(`"outputInstruction":`))
	idxSchema := bytes.Index(laidOut, []byte(`"schema":`))
	idxOwnerCatalogs := bytes.Index(laidOut, []byte(`"ownerCatalogs":`))
	idxVGC := bytes.Index(laidOut, []byte(`"validationGenerationContexts":`))
	idxCoverageItems := bytes.Index(laidOut, []byte(`"coverageItems":`))
	idxFailureSubj := bytes.Index(laidOut, []byte(`"failureInputReviewSubjectHash":`))
	idxManifestHash := bytes.Index(laidOut, []byte(`"hash":"manifest-old"`))
	idxProofObl := bytes.Index(laidOut, []byte(`"proofObligations":`))
	idxFileContent := bytes.Index(laidOut, []byte(`"content":"package p\nfunc F() {}\n"`))
	idxReqCov := bytes.Index(laidOut, []byte(`"requiredCoverage":`))
	if !(idxRule > 0 && idxRule < idxManifest && idxManifest < idxPlanStep && idxPlanStep < idxOutputInstr && idxOutputInstr < idxSchema) {
		t.Fatalf("unexpected semantic-authority top key order: rule=%d manifest=%d step=%d instr=%d schema=%d", idxRule, idxManifest, idxPlanStep, idxOutputInstr, idxSchema)
	}
	if !(idxOwnerCatalogs > idxManifest && idxOwnerCatalogs < idxVGC && idxVGC < idxCoverageItems && idxCoverageItems < idxFailureSubj && idxFailureSubj < idxManifestHash && idxManifestHash < idxProofObl) {
		t.Fatalf("unexpected semantic manifest key order: cats=%d vgc=%d cov=%d subj=%d hash=%d obl=%d", idxOwnerCatalogs, idxVGC, idxCoverageItems, idxFailureSubj, idxManifestHash, idxProofObl)
	}
	if !(idxFileContent > idxVGC && idxFileContent < idxReqCov) {
		t.Fatalf("expected VGC file content (%d) before requiredCoverage (%d)", idxFileContent, idxReqCov)
	}

	mutated := string(base)
	for oldVal, newVal := range map[string]string{
		"capability-state-old": "capability-state-new",
		"manifest-old":         "manifest-new",
		"subject-old":          "subject-new",
		"cwi-old":              "cwi-new",
		"instr-old":            "instr-new",
		"obl-old":              "obl-new",
		"snap-old":             "snap-new",
		"req-old":              "req-new",
		"rev-old":              "rev-new",
		"filehash-old":         "filehash-new",
		"batch-old":            "batch-new",
	} {
		mutated = strings.ReplaceAll(mutated, oldVal, newVal)
	}
	laidOutMutated, err := cacheLayoutJSON([]byte(mutated), "semantic-authority")
	if err != nil {
		t.Fatalf("cacheLayoutJSON mutated: %v", err)
	}
	shared := sharedCacheBytes(laidOut, laidOutMutated)
	wantStableThrough := idxFileContent + len(`"content":"package p\nfunc F() {}\n"`)
	if shared < wantStableThrough {
		t.Fatalf("semantic prefix diverged at %d, want >= %d (before contentHash/ObservedRevision/requiredCoverage/coverageItems/manifest.hash/schema)", shared, wantStableThrough)
	}
}

func TestCacheLayoutP15OperationsContextPlacesVGCBeforeIntentAndResources(t *testing.T) {
	baseShared := []byte(`{"changeReview":{"changeReviewValueRefs":[{"change":0}],"changes":[{"targetRef":"main.go","id":"chg-old"}],"definitionRevision":"def-1","workspaceId":"ws-1","runId":"run-1","current":[{"content":"current body","targetRef":"main.go"}]},"activation":{"contract":"stable"},"requiredState":"need_state_change","definitionRevision":"def-1","runId":"run-1","workspaceId":"ws-1"}`)

	laidOutShared, err := cacheLayoutJSON(baseShared, "operations-shared")
	if err != nil {
		t.Fatalf("cacheLayoutJSON operations-shared: %v", err)
	}
	if !reflect.DeepEqual(cacheJSONValue(t, baseShared), cacheJSONValue(t, laidOutShared)) || len(laidOutShared) != len(baseShared) {
		t.Fatal("operations-shared layout changed JSON values or encoded length")
	}
	idxAct := bytes.Index(laidOutShared, []byte(`"activation":`))
	idxCR := bytes.Index(laidOutShared, []byte(`"changeReview":`))
	idxCRCurrent := bytes.Index(laidOutShared, []byte(`"current":`))
	idxCRChanges := bytes.Index(laidOutShared, []byte(`"changes":`))
	if !(idxAct > 0 && idxAct < idxCR && idxCRCurrent > idxCR && idxCRCurrent < idxCRChanges) {
		t.Fatalf("unexpected operations-shared key order: act=%d cr=%d cur=%d chg=%d", idxAct, idxCR, idxCRCurrent, idxCRChanges)
	}

	mutatedShared := strings.ReplaceAll(string(baseShared), "chg-old", "chg-new")
	laidOutMutatedShared, err := cacheLayoutJSON([]byte(mutatedShared), "operations-shared")
	if err != nil {
		t.Fatalf("cacheLayoutJSON mutated operations-shared: %v", err)
	}
	sharedBytes := sharedCacheBytes(laidOutShared, laidOutMutatedShared)
	wantStableThrough := idxCRCurrent + len(`"current":[{"targetRef":"main.go","content":"current body"}]`)
	if sharedBytes < wantStableThrough {
		t.Fatalf("operations-shared prefix diverged at %d, want >= %d", sharedBytes, wantStableThrough)
	}

	baseAuth := []byte(`{"transaction":{"authoritySnapshotId":"snap-1"},"decision":{"State":"need_state_change"},"outputContract":{"manifestHash":"mh-1","wireContractHash":"wh-1","state":"need_state_change","schema":{"type":"object"},"forbiddenTopLevelFields":["foo"]},"context":{"focus":{"id":"focus-old"},"evidenceRevision":"ev-old","resources":{"budget":"b-old"},"validationGenerationContexts":[{"requirementHashes":["req-old"],"catalogSnapshotId":"cat-snap-old","requiredCoverage":["cwi-old"],"validationRecipeId":"recipe-1","ownerModuleId":"blocks/shell","context":{"ObservedRevision":"obs-old","Files":[{"contentHash":"fh-old","content":"package main\nfunc main() {}\n","targetRef":"main.go"}]}}],"targetSelectionInstruction":"select-target","allowedAcceptedEvidenceRefs":["ref-old"],"validationProofPreparations":[{"check":"prep-old"}],"implementationIntent":{"remainingWork":"work-old"},"requiredEvidenceKinds":["state_change"],"requiredEffectScopes":["workspace_durable"]}}`)
	laidOutAuth, err := cacheLayoutJSON(baseAuth, "operations")
	if err != nil {
		t.Fatalf("cacheLayoutJSON operations: %v", err)
	}
	if !reflect.DeepEqual(cacheJSONValue(t, baseAuth), cacheJSONValue(t, laidOutAuth)) || len(laidOutAuth) != len(baseAuth) {
		t.Fatal("operations layout changed JSON values or encoded length")
	}
	idxOutputContract := bytes.Index(laidOutAuth, []byte(`"outputContract":`))
	idxOutState := bytes.Index(laidOutAuth, []byte(`"state":`))
	idxOutManifestHash := bytes.Index(laidOutAuth, []byte(`"manifestHash":`))
	idxContext := bytes.Index(laidOutAuth, []byte(`"context":`))
	idxDecision := bytes.Index(laidOutAuth, []byte(`"decision":`))
	idxTx := bytes.Index(laidOutAuth, []byte(`"transaction":`))
	if !(idxOutputContract > 0 && idxOutputContract < idxOutState && idxOutState < idxOutManifestHash && idxOutManifestHash < idxContext && idxContext < idxDecision && idxDecision < idxTx) {
		t.Fatalf("unexpected operations top/outputContract order: out=%d state=%d mhash=%d ctx=%d dec=%d tx=%d", idxOutputContract, idxOutState, idxOutManifestHash, idxContext, idxDecision, idxTx)
	}
	idxReqScopes := bytes.Index(laidOutAuth, []byte(`"requiredEffectScopes":`))
	idxReqKinds := bytes.Index(laidOutAuth, []byte(`"requiredEvidenceKinds":`))
	idxIntent := bytes.Index(laidOutAuth, []byte(`"implementationIntent":`))
	idxPreps := bytes.Index(laidOutAuth, []byte(`"validationProofPreparations":`))
	idxAllowedRefs := bytes.Index(laidOutAuth, []byte(`"allowedAcceptedEvidenceRefs":`))
	idxSelInstr := bytes.Index(laidOutAuth, []byte(`"targetSelectionInstruction":`))
	idxVGC := bytes.Index(laidOutAuth, []byte(`"validationGenerationContexts":`))
	idxFileContent := bytes.Index(laidOutAuth, []byte(`"content":"package main\nfunc main() {}\n"`))
	idxReqCov := bytes.Index(laidOutAuth, []byte(`"requiredCoverage":`))
	idxResources := bytes.Index(laidOutAuth, []byte(`"resources":`))
	idxEvRev := bytes.Index(laidOutAuth, []byte(`"evidenceRevision":`))
	idxFocus := bytes.Index(laidOutAuth, []byte(`"focus":`))
	if !(idxReqScopes > idxContext && idxReqScopes < idxReqKinds && idxReqKinds < idxIntent && idxIntent < idxPreps && idxPreps < idxAllowedRefs && idxAllowedRefs < idxSelInstr && idxSelInstr < idxVGC && idxVGC < idxFileContent && idxFileContent < idxReqCov && idxReqCov < idxResources && idxResources < idxEvRev && idxEvRev < idxFocus) {
		t.Fatalf("unexpected operations/context key order: scopes=%d kinds=%d intent=%d preps=%d refs=%d sel=%d vgc=%d file=%d reqCov=%d res=%d ev=%d focus=%d", idxReqScopes, idxReqKinds, idxIntent, idxPreps, idxAllowedRefs, idxSelInstr, idxVGC, idxFileContent, idxReqCov, idxResources, idxEvRev, idxFocus)
	}
}
