package llmaudit

import (
	"testing"

	"github.com/muidea/workorch/internal/pkg/workorcheventpayload"
)

func TestContextBudgetPayloadCarriesBoundedSectionIntegrityMetadata(t *testing.T) {
	budget := ContextBudget{
		ProviderID: "ai-proxy", ModelID: "model-a", ProviderSubmitted: false,
		IncludedSections:  []string{"C0.runtime", "C1.goal-dod", "C3.authority"},
		OmittedSections:   []string{"C5.large-refs"},
		RedactedPaths:     []string{"activation.memories[0].content"},
		ProtectedFields:   []string{"P0.goalDefinition", "P4.targetSnapshots"},
		IntegrityWarnings: []string{"P4 target snapshot missing"},
		SourceRefs:        []string{"runtime://definition/rev-1", "runtime://authority/snapshot-1"},
		SectionHashes: []ContextSection{{
			ID: "C3.runtime-authority", Hash: "sha256:authority", SizeBytes: 42, SourceRefs: []string{"runtime://focus/focus-1"},
		}},
	}
	payload := budget.Payload()
	if submitted, ok := payload.Bool("providerSubmitted"); !ok || submitted {
		t.Fatalf("providerSubmitted = %v, %v", submitted, ok)
	}
	processing, _ := payload.Object("processing")
	if values, ok := processing.StringSlice("protectedFields"); !ok || len(values) != 2 || values[1] != "P4.targetSnapshots" {
		t.Fatalf("protectedFields = %v, %v", values, ok)
	}
	if values, ok := processing.StringSlice("sourceRefs"); !ok || len(values) != 2 || values[0] != "runtime://definition/rev-1" {
		t.Fatalf("sourceRefs = %v, %v", values, ok)
	}
	for _, forbidden := range []string{"prompt", "snapshotContent", "credential", "endpoint"} {
		if _, found := payload.Field(forbidden); found {
			t.Fatalf("audit payload leaked forbidden %q: %+v", forbidden, payload)
		}
	}
	field, ok := payload.Field("sectionHashes")
	if !ok || len(field.Array) != 1 {
		t.Fatalf("sectionHashes = %+v, %v", field, ok)
	}
	section := field.Array[0]
	if section.Object == nil {
		t.Fatalf("section hash is not an object: %+v", section)
	}
	sectionPayload := workorcheventpayload.Payload{Fields: section.Object}
	if id, ok := sectionPayload.String("id"); !ok || id != "C3.runtime-authority" {
		t.Fatalf("section id = %q, %v", id, ok)
	}
}

func TestContextBudgetPayloadOmitsEmptyOptionalMetadataWithoutLosingPopulatedFields(t *testing.T) {
	budget := ContextBudget{
		ProviderID:       "ai-proxy",
		ModelID:          "gpt-6.1-sol",
		ProfileMode:      "typed-ceiling",
		CapabilitySource: "sealed_ceiling",
		IncludedSections: []string{"C0", "C5"},
		SectionHashes: []ContextSection{
			{
				ID: "C0.runtime-contract", Hash: "sha256:c0", SizeBytes: 100, BodyBytes: 100, ExpandedBytes: 100,
			},
			{
				ID: "C3.semantic-authority", Hash: "sha256:c3", SizeBytes: 200, BodyBytes: 150, ExpandedBytes: 300,
				LocalReferences: 2, Applicability: "current_request_authority", SourceRefs: []string{"runtime://authority/1"},
				Components: []ContextComponent{{Path: "manifest", Bytes: 120, Applicability: "included", Reason: "current_phase_input", Source: "C3.semantic-authority"}},
			},
		},
	}
	payload := budget.Payload()
	for _, omitted := range []string{"capabilityRevision", "configurationRevision", "stablePrefixHash", "renderedStablePrefixHash", "cacheStrategy", "contextGateAction", "contextGateReason", "budgetFailureClass"} {
		if _, found := payload.Field(omitted); found {
			t.Fatalf("empty optional string %q should be omitted: %+v", omitted, payload)
		}
	}
	processing, ok := payload.Object("processing")
	if !ok {
		t.Fatal("processing group missing")
	}
	if got, ok := processing.StringSlice("includedSections"); !ok || len(got) != 2 {
		t.Fatalf("includedSections = %v, %v", got, ok)
	}
	for _, omitted := range []string{"normalizedSections", "compressedSections", "omittedSections", "redactedPaths", "protectedFields", "integrityWarnings", "sourceRefs"} {
		if _, found := processing.Field(omitted); found {
			t.Fatalf("empty processing array %q should be omitted", omitted)
		}
	}
	// When no processing arrays are populated, processing object itself is omitted.
	emptyProcPayload := ContextBudget{ProviderID: "ai-proxy", ModelID: "gpt-6.1-sol"}.Payload()
	if _, found := emptyProcPayload.Field("processing"); found {
		t.Fatal("empty processing group should be omitted")
	}
	sectionsField, ok := payload.Field("sectionHashes")
	if !ok || len(sectionsField.Array) != 2 {
		t.Fatalf("sectionHashes = %+v, %v", sectionsField, ok)
	}
	c0 := workorcheventpayload.Payload{Fields: sectionsField.Array[0].Object}
	for _, omitted := range []string{"applicability", "localReferences", "sourceRefs", "componentPaths", "componentApplicability", "componentReasons", "componentSources", "componentBytes"} {
		if _, found := c0.Field(omitted); found {
			t.Fatalf("zero-component section emitted empty field %q", omitted)
		}
	}
	c3 := workorcheventpayload.Payload{Fields: sectionsField.Array[1].Object}
	if paths, ok := c3.StringSlice("componentPaths"); !ok || len(paths) != 1 || paths[0] != "manifest" {
		t.Fatalf("populated section lost componentPaths: %v, %v", paths, ok)
	}
	if localRefs, ok := c3.Int64("localReferences"); !ok || localRefs != 2 {
		t.Fatalf("localReferences = %d, %v", localRefs, ok)
	}
}
