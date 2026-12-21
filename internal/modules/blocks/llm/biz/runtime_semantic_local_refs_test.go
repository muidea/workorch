package llm

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	rc "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

func TestSemanticLocalAliasesPreserveConflictBeforeContentAndIntent(t *testing.T) {
	text := strings.Repeat("完整当前 input `a`\n", 200)
	intent := &rc.RuntimeImplementationIntent{DeclarationRef: "original", RemainingWork: "actual missing work", Reason: "original reason"}
	prev := &rc.RuntimeImplementationRoundReviewSource{Ordinal: 17, DispatchID: "dispatch-17", ReceiptSetHash: "set-17", IntentBinding: &rc.RuntimeImplementationWorkIntentBinding{Intent: intent.Clone()}, Before: []rc.TargetSnapshot{{TargetRef: "input", Content: "different preimage"}}}
	input := rc.RuntimeValidationInputReviewFile{TargetRef: "input", ContentHash: "exact-hash", Content: text}
	p := runtimeSemanticAuthorityProjection{WorkContext: &runtimeSemanticWorkProjection{Content: &rc.RuntimeImplementationWorkContent{Snapshots: []rc.TargetSnapshot{{TargetRef: input.TargetRef, ContentHash: input.ContentHash, Content: input.Content}}}, PriorRounds: []runtimeSemanticWorkRoundProjection{{Ordinal: 17, DispatchID: "dispatch-17", ReceiptSetHash: "set-17", Intent: intent}}}, Manifest: runtimeSemanticManifestProjection{ImplementationPurpose: &runtimeSemanticImplementationWorkProjection{PreviousRound: prev, InputRevision: &runtimeInputRevisionProjection{Binding: rc.RuntimeValidationProofRequirementBinding{InputReview: &rc.RuntimeValidationInputReviewSubject{Files: []rc.RuntimeValidationInputReviewFile{input, {TargetRef: "input", ContentHash: "old-hash", Content: text + "old"}}}}}}, ValidationGenerationContexts: []runtimeValidationGenerationContextProjection{{Context: &rc.RuntimeValidationGenerationContext{Files: []rc.RuntimeValidationInputReviewFile{input}}}}}}
	before, _ := json.Marshal(runtimeSemanticAuthorityInline(p))
	sharedRaw, authRaw, err := marshalRuntimeSemanticC3(p, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	var sharedWire runtimeSemanticSharedFilesWire
	var wire runtimeSemanticAuthoritySectionWire
	_ = json.Unmarshal(sharedRaw, &sharedWire)
	_ = json.Unmarshal(authRaw, &wire)
	if len(sharedWire.SharedFiles) != 1 || len(wire.SharedFileRefs) != 3 || len(wire.IntentRefs) != 1 ||
		!strings.Contains(string(authRaw), "different preimage") || !strings.Contains(string(authRaw), "old-hash") ||
		strings.Contains(string(sharedRaw), "old-hash") {
		t.Fatalf("did not isolate per-CWI inputRevision or share exact corpus: shared=%d refs=%d intent=%d", len(sharedWire.SharedFiles), len(wire.SharedFileRefs), len(wire.IntentRefs))
	}
	_, expanded, err := unmarshalRuntimeSemanticC3(sharedRaw, authRaw, nil)
	if err != nil || !reflect.DeepEqual(p, expanded) {
		t.Fatal("exact source expansion failed", err)
	}
	after, _ := json.Marshal(runtimeSemanticAuthorityInline(p))
	if string(before) != string(after) {
		t.Fatal("owner source mutated")
	}
	for _, kind := range []string{"missing", "wrong-shared", "mixed", "duplicate", "foreign-round", "orphan-shared", "missing-rule"} {
		t.Run(kind, func(t *testing.T) {
			var sw runtimeSemanticSharedFilesWire
			var w runtimeSemanticAuthoritySectionWire
			_ = json.Unmarshal(sharedRaw, &sw)
			_ = json.Unmarshal(authRaw, &w)
			switch kind {
			case "missing":
				w.WorkContext.Content = nil
			case "wrong-shared":
				w.SharedFileRefs[0].Shared = 19
			case "mixed":
				w.Manifest.ImplementationPurpose.InputRevision.Binding.InputReview.Files[0].Content = "different"
			case "duplicate":
				w.SharedFileRefs = append(w.SharedFileRefs, w.SharedFileRefs[0])
			case "foreign-round":
				w.WorkContext.PriorRounds[0].DispatchID = "foreign"
			case "orphan-shared":
				sw.SharedFiles = append(sw.SharedFiles, runtimeSemanticSharedFile{TargetRef: "zz-orphan.go", Content: text + "extra", ContentHash: "extra-hash"})
			case "missing-rule":
				w.ReferenceRule = ""
			}
			badShared, _ := json.Marshal(sw)
			badAuth, _ := json.Marshal(w)
			if _, _, err := unmarshalRuntimeSemanticC3(badShared, badAuth, nil); err == nil {
				t.Fatal("untrusted local reference accepted", kind)
			}
		})
	}
}
func TestOrdinaryOrderDoesNotRequestImplementationIntent(t *testing.T) {
	r := runtimeSemanticWorkProviderRequestForTest(t, false)
	r.SemanticContext.PlanStep = rc.RuntimeSemanticPlanStepCoverageOrder
	r.SemanticContext.BatchID = ""
	r.SemanticContext.BatchCoverageWorkItemIDs = nil
	instruction := runtimeSemanticSharedWorkOutputInstruction(r.SemanticContext, r.SemanticManifest)
	if strings.Contains(instruction, "implementationIntent") || strings.Contains(instruction, "requirementReviews") || runtimeSemanticVisibleWorkContext(r.SemanticContext, r.SemanticManifest) != nil {
		t.Fatal("ordinary ordering acquired implementation rules/body")
	}
	schema, err := rc.RuntimeSemanticPlanJSONSchemaForRequest(r.SemanticManifest, rc.RuntimeSemanticPlanStepCoverageOrder, "", 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(schema, `"implementationIntent"`) {
		t.Fatal("ordinary order schema gained intent")
	}
	purpose := runtimeSemanticWorkProviderRequestForTest(t, true)
	if !strings.Contains(runtimeSemanticSharedWorkOutputInstruction(purpose.SemanticContext, purpose.SemanticManifest), "shared_work_refs") || !strings.Contains(runtimeContractCatalog(), "implementationIntent") {
		t.Fatal("real purpose lost mandatory intent rule")
	}
}

func TestStructuralInputLocalReferenceExpandsExactOriginalBytes(t *testing.T) {
	content := strings.Repeat("original malformed input\n", 200)
	f := rc.RuntimeValidationInputReviewFile{TargetRef: "checks/input", Content: content, ContentHash: rc.RuntimeValidationInputContentHash(content)}
	p := runtimeSemanticAuthorityProjection{WorkContext: &runtimeSemanticWorkProjection{Content: &rc.RuntimeImplementationWorkContent{Snapshots: []rc.TargetSnapshot{{TargetRef: f.TargetRef, ContentHash: f.ContentHash, Content: f.Content}}}}, Manifest: runtimeSemanticManifestProjection{ImplementationPurpose: &runtimeSemanticImplementationWorkProjection{InputRevision: &runtimeInputRevisionProjection{Observation: &runtimeInputRevisionObservationProjection{Files: []rc.RuntimeValidationInputReviewFile{f}}}}}}
	inline, _ := json.Marshal(runtimeSemanticAuthorityInline(p))
	sharedRaw, authRaw, err := marshalRuntimeSemanticC3(p, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	var sw runtimeSemanticSharedFilesWire
	var w runtimeSemanticAuthoritySectionWire
	if err := json.Unmarshal(sharedRaw, &sw); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(authRaw, &w); err != nil || len(sw.SharedFiles) != 1 || len(w.SharedFileRefs) != 2 || len(sharedRaw)+len(authRaw) >= len(inline) {
		t.Fatalf("structural input did not reuse its exact shared corpus: err=%v shared=%d refs=%d", err, len(sw.SharedFiles), len(w.SharedFileRefs))
	}
	_, expanded, err := unmarshalRuntimeSemanticC3(sharedRaw, authRaw, nil)
	if err != nil || !reflect.DeepEqual(p, expanded) {
		t.Fatal("structural source expansion differs from original", err)
	}
	t.Logf("fixture C3 inline=%d bytes, physical=%d bytes; expanded source remains exact", len(inline), len(sharedRaw)+len(authRaw))
	for _, kind := range []string{"missing source", "other target", "other version", "mixed content", "duplicate"} {
		t.Run(kind, func(t *testing.T) {
			var bad runtimeSemanticAuthoritySectionWire
			if err := json.Unmarshal(authRaw, &bad); err != nil {
				t.Fatal(err)
			}
			switch kind {
			case "missing source":
				bad.WorkContext.Content.Snapshots = nil
			case "other target":
				bad.WorkContext.Content.Snapshots[0].TargetRef = "another/input"
			case "other version":
				bad.WorkContext.Content.Snapshots[0].ContentHash = "new-version"
			case "mixed content":
				bad.Manifest.ImplementationPurpose.InputRevision.Observation.Files[0].Content = "another input"
			case "duplicate":
				bad.SharedFileRefs = append(bad.SharedFileRefs, bad.SharedFileRefs[0])
			}
			bytes, _ := json.Marshal(bad)
			if _, _, err := unmarshalRuntimeSemanticC3(sharedRaw, bytes, nil); err == nil {
				t.Fatal("non-exact structural alias accepted")
			}
		})
	}
}

func TestGenerationAliasesRetainExactReviewAndEarlierGenerationSources(t *testing.T) {
	first := rc.RuntimeValidationInputReviewFile{TargetRef: "source-a", ContentHash: "hash-a", Content: strings.Repeat("original a\n", 100)}
	second := rc.RuntimeValidationInputReviewFile{TargetRef: "source-b", ContentHash: "hash-b", Content: strings.Repeat("original b\n", 100)}
	p := runtimeSemanticAuthorityProjection{Manifest: runtimeSemanticManifestProjection{
		ProofObligations: []runtimeSemanticProofObligationProjection{{ValidationProofRequirement: &runtimeSemanticValidationProofRequirementProjection{InputReviews: []runtimeSemanticInputReviewProjection{{Files: []rc.RuntimeValidationInputReviewFile{first}}}}}},
		ValidationGenerationContexts: []runtimeValidationGenerationContextProjection{
			{Context: &rc.RuntimeValidationGenerationContext{Files: []rc.RuntimeValidationInputReviewFile{first, second}}},
			{Context: &rc.RuntimeValidationGenerationContext{Files: []rc.RuntimeValidationInputReviewFile{second, {TargetRef: second.TargetRef, ContentHash: "changed", Content: second.Content + "actual change"}}}},
		},
	}}
	sharedRaw, authRaw, err := marshalRuntimeSemanticC3(p, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	var sw runtimeSemanticSharedFilesWire
	if err := json.Unmarshal(sharedRaw, &sw); err != nil {
		t.Fatal(err)
	}
	var w runtimeSemanticAuthoritySectionWire
	if err := json.Unmarshal(authRaw, &w); err != nil {
		t.Fatal(err)
	}
	if len(sw.SharedFiles) != 3 || len(w.SharedFileRefs) != 5 {
		t.Fatalf("exact sources were not shared via sharedFiles: shared=%d refs=%d", len(sw.SharedFiles), len(w.SharedFileRefs))
	}
	// Switching per-CWI input_review to a non-corpus file must leave C3.semantic-shared-files byte-identical.
	switchedReview := p
	switchedReview.Manifest.ProofObligations = []runtimeSemanticProofObligationProjection{{
		ValidationProofRequirement: &runtimeSemanticValidationProofRequirementProjection{
			InputReviews: []runtimeSemanticInputReviewProjection{{
				Files: []rc.RuntimeValidationInputReviewFile{{
					TargetRef:   "checks/cwi_only_review_test.go",
					ContentHash: "cwi-only-hash",
					Content:     first.Content + "cwi-only",
				}},
			}},
		},
	}}
	switchedSharedRaw, switchedAuthRaw, err := marshalRuntimeSemanticC3(switchedReview, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if string(switchedSharedRaw) != string(sharedRaw) {
		t.Fatalf("per-CWI input_review change mutated C3.runtime-shared-files")
	}
	if _, switchedExpanded, err := unmarshalRuntimeSemanticC3(switchedSharedRaw, switchedAuthRaw, nil); err != nil || !reflect.DeepEqual(switchedReview, switchedExpanded) {
		t.Fatalf("switched per-CWI inline input_review roundtrip failed: err=%v", err)
	}
	_, expanded, err := unmarshalRuntimeSemanticC3(sharedRaw, authRaw, nil)
	if err != nil || !reflect.DeepEqual(p, expanded) {
		t.Fatal("generation sources did not expand exactly", err)
	}
	for _, kind := range []string{"missing-review", "wrong-hash", "wrong-target", "unsorted-shared", "mixed", "duplicate", "rule", "hoisted-authority", "extra-shared-field"} {
		t.Run(kind, func(t *testing.T) {
			var badShared runtimeSemanticSharedFilesWire
			var bad runtimeSemanticAuthoritySectionWire
			_ = json.Unmarshal(sharedRaw, &badShared)
			_ = json.Unmarshal(authRaw, &bad)
			switch kind {
			case "missing-review":
				bad.Manifest.ProofObligations[0].ValidationProofRequirement.InputReviews = nil
			case "wrong-hash":
				bad.Manifest.ValidationGenerationContexts[1].Context.Files[0].ContentHash = "foreign"
			case "wrong-target":
				bad.Manifest.ValidationGenerationContexts[1].Context.Files[0].TargetRef = "foreign"
			case "unsorted-shared":
				badShared.SharedFiles[0], badShared.SharedFiles[1] = badShared.SharedFiles[1], badShared.SharedFiles[0]
			case "mixed":
				bad.Manifest.ProofObligations[0].ValidationProofRequirement.InputReviews[0].Files[0].Content = "inline"
			case "duplicate":
				bad.SharedFileRefs = append(bad.SharedFileRefs, bad.SharedFileRefs[1])
			case "rule":
				bad.ReferenceRule = "unknown"
			}
			bs, _ := json.Marshal(badShared)
			ba, _ := json.Marshal(bad)
			if kind == "hoisted-authority" {
				ba = []byte(strings.Replace(string(ba), "{", `{"sharedFiles":[],`, 1))
			}
			if kind == "extra-shared-field" {
				bs = []byte(strings.Replace(string(bs), "{", `{"manifest":{},`, 1))
			}
			if _, _, err := unmarshalRuntimeSemanticC3(bs, ba, nil); err == nil {
				t.Fatal("untrusted shared file alias accepted", kind)
			}
		})
	}
}
