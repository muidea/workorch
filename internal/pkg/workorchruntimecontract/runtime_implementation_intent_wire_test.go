package workorchruntimecontract

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestImplementationWireDerivesExactFrozenIdentityAndRejectsEchoes(t *testing.T) {
	m, d := reviewedImplementationPurposeFixture(t, false)
	raw, err := EncodeRuntimeSemanticPlanPayloadWithManifest(m, d)
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		t.Fatal(err)
	}
	var intent map[string]json.RawMessage
	_ = json.Unmarshal(fields["implementationIntent"], &intent)
	for _, field := range []string{"declarationRef", "contentHash"} {
		if _, ok := intent[field]; ok {
			t.Fatal("derived identity leaked to provider output", field)
		}
	}
	var previous map[string]json.RawMessage
	_ = json.Unmarshal(intent["previousRoundReview"], &previous)
	for _, field := range []string{"dispatchId", "receiptSetHash"} {
		if _, ok := previous[field]; ok {
			t.Fatal("derived receipt leaked to provider output", field)
		}
	}
	for n := 0; n < 2; n++ {
		decoded, err := DecodeRuntimeSemanticPlanPayloadWithManifest(m, raw)
		if err != nil || !reflect.DeepEqual(decoded.ImplementationIntent, d.ImplementationIntent) {
			t.Fatalf("frozen identity replay differs: %v", err)
		}
	}
	for _, field := range []string{"declarationRef", "contentHash", "dispatchId", "receiptSetHash"} {
		t.Run(field, func(t *testing.T) {
			var envelope map[string]any
			_ = json.Unmarshal(raw, &envelope)
			i := envelope["implementationIntent"].(map[string]any)
			if field == "dispatchId" || field == "receiptSetHash" {
				i = i["previousRoundReview"].(map[string]any)
			}
			i[field] = "provider-guessed-authority"
			bad, _ := json.Marshal(envelope)
			if _, err := DecodeRuntimeSemanticPlanPayloadWithManifest(m, bad); err == nil {
				t.Fatal("provider supplied derived authority")
			}
		})
	}
	// Removing a real semantic judgment still fails; removing identity echoes
	// never supplies a readiness or previous-round judgment on the model's behalf.
	delete(intent, "previousRoundReview")
	fields["implementationIntent"], _ = json.Marshal(intent)
	bad, _ := json.Marshal(fields)
	if _, err := DecodeRuntimeSemanticPlanPayloadWithManifest(m, bad); err == nil {
		t.Fatal("missing semantic review was derived")
	}
}

func TestImplementationIntentEmptyOptionalSlicesCanonicalizeToNil(t *testing.T) {
	m, d := reviewedImplementationPurposeFixture(t, false)
	raw, err := EncodeRuntimeSemanticPlanPayloadWithManifest(m, d)
	if err != nil {
		t.Fatal(err)
	}

	mutateIntent := func(mutate func(doc map[string]any, intent map[string]any)) []byte {
		var envelope map[string]any
		if err := json.Unmarshal(raw, &envelope); err != nil {
			t.Fatal(err)
		}
		intent := envelope["implementationIntent"].(map[string]any)
		mutate(envelope, intent)
		out, err := json.Marshal(envelope)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}

	// 1. implementation_effect with "dependencyTargetRefs": [] matches original nil-slice intent and hash.
	effectEmptyDeps := mutateIntent(func(_ map[string]any, intent map[string]any) {
		intent["dependencyTargetRefs"] = []any{}
	})
	decodedEffect, err := DecodeRuntimeSemanticPlanPayloadWithManifest(m, effectEmptyDeps)
	if err != nil {
		t.Fatalf("decode effect with empty dependencyTargetRefs: %v", err)
	}
	if decodedEffect.ImplementationIntent.DependencyTargetRefs != nil {
		t.Fatalf("expected nil DependencyTargetRefs, got %#v", decodedEffect.ImplementationIntent.DependencyTargetRefs)
	}
	if !reflect.DeepEqual(decodedEffect.ImplementationIntent, d.ImplementationIntent) {
		t.Fatalf("decoded effect intent mismatch:\ngot:  %#v\nwant: %#v", decodedEffect.ImplementationIntent, d.ImplementationIntent)
	}
	if StableRuntimeSemanticPlanDocumentHash(decodedEffect) != StableRuntimeSemanticPlanDocumentHash(d) {
		t.Fatal("empty dependencyTargetRefs drifted document hash")
	}

	// 2. terminal_proof with empty [] vs null for selectedRequirementRefs and dependencyTargetRefs.
	setTerminal := func(emptyArrays bool) []byte {
		return mutateIntent(func(doc map[string]any, intent map[string]any) {
			doc["implementationPurpose"] = string(RuntimeImplementationWorkPurposeTerminal)
			reviews := intent["requirementReviews"].([]any)
			for i := range reviews {
				reviews[i].(map[string]any)["workRequired"] = false
			}
			prev := intent["previousRoundReview"].(map[string]any)
			prev["outcome"] = string(RuntimeImplementationRoundAddressed)
			prev["reason"] = "preceding round addressed all work"
			intent["uncertainty"] = nil
			if emptyArrays {
				intent["selectedRequirementRefs"] = []any{}
				intent["dependencyTargetRefs"] = []any{}
			} else {
				intent["selectedRequirementRefs"] = nil
				intent["dependencyTargetRefs"] = nil
			}
		})
	}
	decodedTermEmpty, err := DecodeRuntimeSemanticPlanPayloadWithManifest(m, setTerminal(true))
	if err != nil {
		t.Fatalf("decode terminal_proof with empty arrays: %v", err)
	}
	decodedTermNull, err := DecodeRuntimeSemanticPlanPayloadWithManifest(m, setTerminal(false))
	if err != nil {
		t.Fatalf("decode terminal_proof with null arrays: %v", err)
	}
	if decodedTermEmpty.ImplementationIntent.SelectedRequirementRefs != nil || decodedTermEmpty.ImplementationIntent.DependencyTargetRefs != nil {
		t.Fatalf("terminal_proof retained non-nil empty slice: %#v", decodedTermEmpty.ImplementationIntent)
	}
	if !reflect.DeepEqual(decodedTermEmpty, decodedTermNull) {
		t.Fatalf("terminal_proof [] and null decoded differently:\nempty: %#v\nnull:  %#v", decodedTermEmpty.ImplementationIntent, decodedTermNull.ImplementationIntent)
	}

	// 3. implementation_inconclusive with empty arrays including uncertainty.targetRefs: [].
	inconclusiveRaw := mutateIntent(func(doc map[string]any, intent map[string]any) {
		doc["implementationPurpose"] = string(RuntimeImplementationWorkPurposeInconclusive)
		intent["selectedRequirementRefs"] = []any{}
		intent["dependencyTargetRefs"] = []any{}
		intent["uncertainty"] = map[string]any{
			"kind":       RuntimeImplementationSemanticInformationMissing,
			"targetRefs": []any{},
		}
	})
	decodedInconclusive, err := DecodeRuntimeSemanticPlanPayloadWithManifest(m, inconclusiveRaw)
	if err != nil {
		t.Fatalf("decode inconclusive with empty arrays: %v", err)
	}
	if decodedInconclusive.ImplementationIntent.Uncertainty == nil || decodedInconclusive.ImplementationIntent.Uncertainty.TargetRefs != nil {
		t.Fatalf("expected nil uncertainty.TargetRefs, got %#v", decodedInconclusive.ImplementationIntent.Uncertainty)
	}
	if decodedInconclusive.ImplementationIntent.SelectedRequirementRefs != nil || decodedInconclusive.ImplementationIntent.DependencyTargetRefs != nil {
		t.Fatalf("inconclusive retained non-nil empty slice: %#v", decodedInconclusive.ImplementationIntent)
	}

	// 4. Clone preserves nil optional slices and JSON round-trip stays equal.
	for name, candidate := range map[string]*RuntimeImplementationIntent{
		"effect":       decodedEffect.ImplementationIntent.Clone(),
		"terminal":     decodedTermEmpty.ImplementationIntent.Clone(),
		"inconclusive": decodedInconclusive.ImplementationIntent.Clone(),
	} {
		if candidate.DependencyTargetRefs != nil {
			t.Fatalf("%s Clone turned nil DependencyTargetRefs into non-nil: %#v", name, candidate)
		}
		if name != "effect" && candidate.SelectedRequirementRefs != nil {
			t.Fatalf("%s Clone turned nil SelectedRequirementRefs into non-nil: %#v", name, candidate)
		}
		if candidate.Uncertainty != nil && candidate.Uncertainty.TargetRefs != nil {
			t.Fatalf("%s Clone turned nil uncertainty.TargetRefs into non-nil: %#v", name, candidate.Uncertainty)
		}
		encodedCandidate, err := json.Marshal(candidate)
		if err != nil {
			t.Fatal(err)
		}
		var roundTripped RuntimeImplementationIntent
		if err := json.Unmarshal(encodedCandidate, &roundTripped); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(&roundTripped, candidate) {
			t.Fatalf("%s JSON round-trip mismatch:\ngot:  %#v\nwant: %#v", name, &roundTripped, candidate)
		}
	}
}
