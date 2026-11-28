package llm

import (
	"bytes"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	models "github.com/muidea/workorch/internal/modules/blocks/llm/pkg/models"
	rc "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

func frozenProviderFixture(t *testing.T) (models.RuntimeCandidateRequest, models.ProviderRequest) {
	t.Helper()
	r := runtimeSemanticWorkProviderRequestForTest(t, true)
	logical := r.RequestIdentity.LogicalRequestID
	if logical == "" {
		logical = "frozen-logical"
		r.RequestIdentity.LogicalRequestID = logical
	}
	e := rc.RuntimeExpectedDocumentContract{SchemaVersion: rc.RuntimeExpectedDocumentSchemaCurrent, DocumentKind: r.DocumentKind, PlanStep: r.SemanticContext.PlanStep, SemanticContextEncoding: rc.RuntimeSemanticContextEncoding, ManifestHash: r.SemanticManifest.Hash, DefinitionSeedHash: r.SemanticManifest.DefinitionSeedHash, LogicalRequestID: logical, StablePrefixHash: r.StablePrefixHash, MaxOutputTokens: r.SemanticContext.ProviderCeiling.EffectiveMaxOutputTokens, MaxRecoveryAttempts: 1}
	e.Hash = rc.StableRuntimeExpectedDocumentHash(e)
	r.ExpectedDocument = &e
	p, err := runtimeProviderRequest(r)
	if err != nil {
		t.Fatal(err)
	}
	return r, p
}

func TestFrozenProviderInputAndRuntimeReservationUseSameModelCapacity(t *testing.T) {
	r, _ := frozenProviderFixture(t)
	c := r.SemanticContext.ProviderCeiling
	c.ContextWindowTokens, c.ProviderMaxOutputTokens, c.EffectiveMaxOutputTokens = 700000, 180000, 180000
	c.MaxInputTokens, c.MaxBytes = 390000, 1560000
	r.ExpectedDocument.MaxOutputTokens = 180000
	r.ExpectedDocument.Hash = rc.StableRuntimeExpectedDocumentHash(*r.ExpectedDocument)
	p, err := runtimeProviderRequest(r)
	if err != nil {
		t.Fatal(err)
	}
	raw, ref, err := freezeRuntimeProviderInput(r, p)
	if err != nil {
		t.Fatal(err)
	}
	r.FrozenInput, r.FrozenInputRef = raw, ref
	restored, err := runtimeProviderRequestForSubmission(r)
	if err != nil {
		t.Fatal(err)
	}
	ledger, _ := rc.NewRuntimeExecutionBudgetLedger(rc.DefaultRuntimeExecutionBudgetPolicy())
	specs, err := rc.RuntimeProviderBudgetAllocationSpecs(ledger, c, r.ExpectedDocument.MaxOutputTokens, r.DocumentKind, 0, 1, r.RequestIdentity.LogicalRequestID, "physical")
	if err != nil {
		t.Fatal(err)
	}
	for _, spec := range specs {
		switch spec.Dimension {
		case rc.RuntimeBudgetDimensionProviderInputToken:
			if spec.ReservedAmount != int64(restored.ContextBudget.ContextWindowTokens) {
				t.Fatal("frozen input and reservation capacity differ")
			}
		case rc.RuntimeBudgetDimensionProviderOutputToken:
			if spec.ReservedAmount != int64(restored.MaxOutputTokens) || restored.MaxOutputTokens != 180000 {
				t.Fatal("output retained a fixed 131072 ceiling")
			}
		}
	}
	if restored.ContextBudget.CachePlan.RenderedStablePrefixHash != p.ContextBudget.CachePlan.RenderedStablePrefixHash {
		t.Fatal("budget changed stable prefix")
	}
}
func TestFrozenProviderInputRestoresExactMessagesWithoutRerender(t *testing.T) {
	r, p := frozenProviderFixture(t)
	raw, ref, err := freezeRuntimeProviderInput(r, p)
	if err != nil {
		t.Fatal(err)
	}
	r.FrozenInput = raw
	r.FrozenInputRef = ref
	origInstructions, origInput := splitResponsesSectionMessages(sectionMessages(p, false))
	original, _ := json.Marshal(origInput)
	// A new mutable observation must not enter an existing request, even if a
	// current renderer would correctly reject its incomplete metadata.
	r.SemanticContext.WorkContext.Content.Snapshots[0].Content = "different mutable bytes"
	replay, err := runtimeProviderRequestForSubmission(r)
	if err != nil {
		t.Fatal(err)
	}
	if replay.ContextBudget.CachePlan.StablePrefixHash != r.StablePrefixHash || replay.ContextBudget.CachePlan.RenderedStablePrefixHash != p.ContextBudget.CachePlan.RenderedStablePrefixHash {
		t.Fatal("freeze changed Runtime commitment or rendered prefix audit identity")
	}
	if replay.Model != r.SemanticContext.ProviderCeiling.Selection.Target.ModelID || replay.MaxOutputTokens != r.ExpectedDocument.MaxOutputTokens {
		t.Fatal("freeze did not bind actual provider model/output ceiling")
	}
	replayInstructions, replayInput := responsesWirePayloadForRequest(&replay)
	if replayInstructions != origInstructions || !bytes.Equal(original, replayInput) {
		t.Fatal("restart changed exact provider message bytes")
	}
	replay.PromptContext.Sections[0].Content = "caller mutation"
	second, err := runtimeProviderRequestForSubmission(r)
	if err != nil || second.PromptContext.Sections[0].Content == "caller mutation" {
		t.Fatal("frozen source aliases return values", err)
	}
	for _, kind := range []string{"missing", "corrupt", "size", "workspace", "logical", "expected", "ceiling"} {
		t.Run(kind, func(t *testing.T) {
			bad := r
			bad.SemanticContext = r.SemanticContext.Clone()
			bad.FrozenInputRef = ref.Clone()
			switch kind {
			case "missing":
				bad.FrozenInput = nil
			case "corrupt":
				bad.FrozenInput = append(append([]byte(nil), raw...), byte(' '))
			case "size":
				bad.FrozenInputRef.Bytes++
			case "workspace":
				bad.SemanticContext.WorkspaceID = "foreign"
			case "logical":
				bad.RequestIdentity.LogicalRequestID = "foreign"
			case "expected":
				e := bad.ExpectedDocument.Clone()
				e.Hash = "foreign"
				bad.ExpectedDocument = &e
			case "ceiling":
				bad.SemanticContext.ProviderCeiling.MaxBytes++
			}
			if _, err := runtimeProviderRequestForSubmission(bad); err == nil {
				t.Fatal("missing/foreign frozen input accepted")
			}
		})
	}
}
func TestFrozenCorrectionPreservesBasePrefixWireAndSchema(t *testing.T) {
	r, p := frozenProviderFixture(t)
	raw, ref, err := freezeRuntimeProviderInput(r, p)
	if err != nil {
		t.Fatal(err)
	}
	r.BaseFrozenInput = raw
	r.BaseFrozenInputRef = ref
	e := r.ExpectedDocument.Clone()
	e.CorrectionAttempt = 1
	e.LogicalRequestID = "correction"
	e.Hash = rc.StableRuntimeExpectedDocumentHash(e)
	r.ExpectedDocument = &e
	r.RequestIdentity.LogicalRequestID = e.LogicalRequestID
	// Simulate changed built-in rendering between the original submission and
	// a permitted correction. Only the new C4/C5 input is selected for correction.
	p.PromptContext.Sections[0].Content = "new built-in prose"
	p.PromptContext.Sections[3].Content = "new shared layout"
	p.PromptContext.Sections[4].Content = "new layout"
	p.PromptContext.Sections[5].Content = `{"correction":"exact original finding"}`
	p.Schema = `{"changed":true}`
	corrected, correctedRef, err := freezeRuntimeProviderInput(r, p)
	if err != nil {
		t.Fatal(err)
	}
	r.FrozenInput, r.FrozenInputRef = corrected, correctedRef
	replay, err := runtimeProviderRequestForSubmission(r)
	if err != nil {
		t.Fatal(err)
	}
	var base runtimeFrozenProviderInput
	json.Unmarshal(raw, &base)
	if replay.Schema != base.Request.Schema || replay.FrozenCacheKey != base.CacheKey {
		t.Fatal("correction changed sealed schema/routing identity")
	}
	var actual, prior []responsesInputMessage
	json.Unmarshal(replay.FrozenSectionMessages, &actual)
	json.Unmarshal(base.Messages, &prior)
	a, _ := json.Marshal(actual[:5])
	b, _ := json.Marshal(prior[:5])
	if !bytes.Equal(a, b) {
		t.Fatal("correction changed C0-C3 physical bytes")
	}
	if !strings.Contains(actual[5].Content[0].Text, "exact original finding") {
		t.Fatal("correction input lost")
	}
}

func TestFrozenInputRejectsForeignCorrectionBaseAndChangedWire(t *testing.T) {
	r, p := frozenProviderFixture(t)
	raw, ref, err := freezeRuntimeProviderInput(r, p)
	if err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{"workspace", "manifest", "batch", "ceiling", "attempt"} {
		t.Run("correction/"+field, func(t *testing.T) {
			bad := r
			e := r.ExpectedDocument.Clone()
			e.CorrectionAttempt = 1
			e.LogicalRequestID = "correction"
			e.Hash = rc.StableRuntimeExpectedDocumentHash(e)
			bad.ExpectedDocument = &e
			bad.RequestIdentity.LogicalRequestID = e.LogicalRequestID
			bad.BaseFrozenInput = raw
			bad.BaseFrozenInputRef = ref
			var base runtimeFrozenProviderInput
			json.Unmarshal(raw, &base)
			switch field {
			case "workspace":
				base.Request.WorkspaceID = "foreign"
			case "manifest":
				base.ManifestHash = "foreign"
			case "batch":
				base.Expected.BatchCoverageWorkItemIDs = append(base.Expected.BatchCoverageWorkItemIDs, "foreign")
			case "ceiling":
				base.Ceiling.MaxBytes++
			case "attempt":
				base.Expected.CorrectionAttempt = 1
			}
			bad.BaseFrozenInput, _ = json.Marshal(base)
			bad.BaseFrozenInputRef = &rc.RuntimeProviderInputRef{Bytes: len(bad.BaseFrozenInput), Hash: rc.RuntimeProviderInputHash(bad.BaseFrozenInput)}
			if _, _, err := freezeRuntimeProviderInput(bad, p); err == nil {
				t.Fatal("foreign correction base accepted")
			}
		})
	}
	for _, field := range []string{"text", "role", "block", "unknown", "trailing", "expected"} {
		t.Run("wire/"+field, func(t *testing.T) {
			bad := r
			var f runtimeFrozenProviderInput
			json.Unmarshal(raw, &f)
			var messages []responsesInputMessage
			json.Unmarshal(f.Messages, &messages)
			switch field {
			case "text":
				messages[0].Content[0].Text += "changed"
			case "role":
				messages[0].Role = "user"
			case "block":
				messages[0].Content[0].Type = "unknown"
			case "expected":
				f.Expected.MaxOutputTokens++
			}
			f.Messages, _ = json.Marshal(messages)
			bad.FrozenInput, _ = json.Marshal(f)
			if field == "unknown" {
				bad.FrozenInput = append(bad.FrozenInput[:len(bad.FrozenInput)-1], []byte(`,"unrecognized":true}`)...)
			}
			if field == "trailing" {
				bad.FrozenInput = append(bad.FrozenInput, []byte(` {}`)...)
			}
			bad.FrozenInputRef = &rc.RuntimeProviderInputRef{Bytes: len(bad.FrozenInput), Hash: rc.RuntimeProviderInputHash(bad.FrozenInput)}
			if _, err := runtimeProviderRequestForSubmission(bad); err == nil {
				t.Fatal("changed frozen wire accepted")
			}
		})
	}
}

func TestFrozenPhysicalLayoutSurvivesCurrentBreakpointOptimization(t *testing.T) {
	r, p := frozenProviderFixture(t)
	raw, _, err := freezeRuntimeProviderInput(r, p)
	if err != nil {
		t.Fatal(err)
	}
	var frozen runtimeFrozenProviderInput
	if err := json.Unmarshal(raw, &frozen); err != nil {
		t.Fatal(err)
	}
	var messages []responsesInputMessage
	if err := json.Unmarshal(frozen.Messages, &messages); err != nil {
		t.Fatal(err)
	}
	// A persisted original layout may have one authority block and no C3 hint.
	// This is the same current frozen-input contract, never a renderer selector.
	messages[3].Content = []responsesInputContent{{Type: "input_text", Text: joinResponsesBlocks(messages[3].Content)}}
	frozen.Messages, _ = json.Marshal(messages)
	raw, _ = json.Marshal(frozen)
	r.FrozenInput = raw
	r.FrozenInputRef = &rc.RuntimeProviderInputRef{Hash: rc.RuntimeProviderInputHash(raw), Bytes: len(raw)}
	restored, err := runtimeProviderRequestForSubmission(r)
	if err != nil {
		t.Fatal(err)
	}
	restoredInstr, restoredIn := responsesWirePayloadForRequest(&restored)
	wantInstr, wantMsgs := splitResponsesSectionMessages(messages)
	wantIn, _ := json.Marshal(wantMsgs)
	if restoredInstr != wantInstr || !bytes.Equal(restoredIn, wantIn) {
		t.Fatal("restored input adopted new layout")
	}
	if restored.ContextBudget.CachePlan.CacheKey != frozen.CacheKey {
		t.Fatal("restored audit lost frozen cache key")
	}
	r.BaseFrozenInput, r.BaseFrozenInputRef = raw, r.FrozenInputRef
	e := r.ExpectedDocument.Clone()
	e.CorrectionAttempt = 1
	e.LogicalRequestID = "correction"
	e.Hash = rc.StableRuntimeExpectedDocumentHash(e)
	r.ExpectedDocument = &e
	r.RequestIdentity.LogicalRequestID = e.LogicalRequestID
	corrected, _, err := freezeRuntimeProviderInput(r, p)
	if err != nil {
		t.Fatal(err)
	}
	var result runtimeFrozenProviderInput
	json.Unmarshal(corrected, &result)
	var actual []responsesInputMessage
	json.Unmarshal(result.Messages, &actual)
	a, _ := json.Marshal(actual[:4])
	b, _ := json.Marshal(messages[:4])
	if !bytes.Equal(a, b) {
		t.Fatal("correction replaced original physical layout")
	}
}

func TestFrozenPromptSchemaIsNotRecompactedOnSubmissionOrCorrection(t *testing.T) {
	r, current := frozenProviderFixture(t)
	raw, _, err := freezeRuntimeProviderInput(r, current)
	if err != nil {
		t.Fatal(err)
	}
	var frozen runtimeFrozenProviderInput
	if err := json.Unmarshal(raw, &frozen); err != nil {
		t.Fatal(err)
	}
	// Simulate the original complete, unshared prompt grammar. The original
	// transaction stays frozen even though a fresh render now shares subtrees.
	authority := mustParseSemanticC3(t, frozen.Request.PromptContext)
	authority.Schema = json.RawMessage(frozen.Request.Schema)
	setSemanticC3(t, frozen.Request.PromptContext, authority)
	sharedBody := frozen.Request.PromptContext.Sections[3].Content
	authBody := frozen.Request.PromptContext.Sections[4].Content
	var messages []responsesInputMessage
	if err := json.Unmarshal(frozen.Messages, &messages); err != nil {
		t.Fatal(err)
	}
	messages[3].Content = []responsesInputContent{{Type: "input_text", Text: "### C3.semantic-shared-files\n" + sharedBody}}
	messages[4].Type = ""
	messages[4].Content = []responsesInputContent{
		{Type: "input_text", Text: "### C3.semantic-authority\n" + authBody[:16]},
		{Type: "input_text", Text: authBody[16:]},
	}
	frozen.Messages, _ = json.Marshal(messages)
	raw, _ = json.Marshal(frozen)
	r.FrozenInput = raw
	r.FrozenInputRef = &rc.RuntimeProviderInputRef{Hash: rc.RuntimeProviderInputHash(raw), Bytes: len(raw)}
	restored, err := runtimeProviderRequestForSubmission(r)
	if err != nil {
		t.Fatal(err)
	}
	restoredInstr, restoredIn := responsesWirePayloadForRequest(&restored)
	wantInstr, wantMsgs := splitResponsesSectionMessages(messages)
	wantIn, _ := json.Marshal(wantMsgs)
	if restoredInstr != wantInstr || !bytes.Equal(restoredIn, wantIn) {
		t.Fatal("submission recompiled original prompt schema")
	}
	r.BaseFrozenInput, r.BaseFrozenInputRef = raw, r.FrozenInputRef
	e := r.ExpectedDocument.Clone()
	e.CorrectionAttempt, e.LogicalRequestID = 1, "schema-correction"
	e.Hash = rc.StableRuntimeExpectedDocumentHash(e)
	r.ExpectedDocument, r.RequestIdentity.LogicalRequestID = &e, e.LogicalRequestID
	corrected, _, err := freezeRuntimeProviderInput(r, current)
	if err != nil {
		t.Fatal(err)
	}
	var result runtimeFrozenProviderInput
	if err := json.Unmarshal(corrected, &result); err != nil {
		t.Fatal(err)
	}
	var actual []responsesInputMessage
	if err := json.Unmarshal(result.Messages, &actual); err != nil {
		t.Fatal(err)
	}
	if result.Request.PromptContext.Sections[3].Content != sharedBody || result.Request.PromptContext.Sections[4].Content != authBody || !reflect.DeepEqual(actual[:5], messages[:5]) || result.Request.Schema != frozen.Request.Schema {
		t.Fatal("correction recompiled original prompt/transport schema")
	}
}
