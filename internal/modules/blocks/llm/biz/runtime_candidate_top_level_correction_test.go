package llm

import (
	"strings"
	"testing"

	llmmodels "github.com/muidea/workorch/internal/modules/blocks/llm/pkg/models"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

func TestRuntimeCandidateRetryForManifestRendersTopLevelFocusIDReplacement(t *testing.T) {
	const (
		goodFocus = "semantic-focus-613f80638ff4575470c2-adac19dc3ed73d7f2e2c"
		typoFocus = "semantic-focus-613f80638ff4575470c2-adac19dc3ed73d7e2e2c"
	)
	assessPolicy, _ := runtimecontract.RuntimeConvergenceEffectPolicyFor(runtimecontract.ConvergenceStateNeedAssessment)
	manifest := runtimecontract.RuntimeCandidateContractManifest{
		Revision:               runtimecontract.RuntimeCandidateContractManifestRevision,
		State:                  runtimecontract.ConvergenceStateNeedAssessment,
		EffectPolicy:           assessPolicy,
		AllowedTopLevelFields:  []string{"focusId", "sliceId", "coverageWorkItemIds", "disposition", "items", "gap", "summary", "evidenceRefs", "artifactRefs"},
		RequiredTopLevelFields: []string{"focusId", "coverageWorkItemIds", "disposition", "summary"},
		Bindings: []runtimecontract.CoverageEvidenceBinding{
			{
				ID:                 "binding-026",
				FocusID:            goodFocus,
				CoverageWorkItemID: "cwi-026",
			},
		},
	}
	manifest.Hash = runtimecontract.StableRuntimeCandidateContractManifestHash(manifest)

	objectives := []runtimecontract.RuntimeCandidateCorrectionObjective{runtimecontract.RuntimeCandidateCorrectionSupplyRequiredField}
	witness := runtimecontract.RuntimeCandidateCorrectionWitness{
		Dimension:        runtimecontract.RuntimeCandidateCorrectionWitnessSchemaField,
		Path:             "$.focusId",
		RejectedValue:    typoFocus,
		AlternativeValue: goodFocus,
	}
	observation := &runtimecontract.RuntimeCandidateCorrectionObservation{
		Class:     runtimecontract.RuntimeCandidateFailureClassSchema,
		Code:      "candidate_schema_invalid",
		Signature: "candidate-schema-invalid",
		Diagnostic: &runtimecontract.RuntimeCandidateFailureDiagnostic{
			Path:         "$.focusId",
			Actual:       typoFocus,
			Allowed:      []string{goodFocus},
			ManifestHash: manifest.Hash,
			Objectives:   objectives,
		},
		SealedCorrectionHash: runtimecontract.StableRuntimeCandidateSealedCorrectionHash(manifest.Hash, objectives, &witness),
	}
	correction := &llmmodels.RuntimeCandidateCorrectionInput{
		Objectives:   objectives,
		ManifestHash: manifest.Hash,
		Witness:      witness,
	}

	if err := correction.ValidateAgainstObservation(manifest, *observation); err != nil {
		t.Fatalf("ValidateAgainstObservation failed: %v", err)
	}
	retry := runtimeCandidateRetryForManifest(1, observation, manifest, correction)
	if retry == nil {
		t.Fatal("expected non-nil retry projection for top-level focusId replacement")
	}
	if !strings.Contains(retry.Instruction, "invalid top-level field value at $.focusId") ||
		!strings.Contains(retry.Instruction, typoFocus) ||
		!strings.Contains(retry.Instruction, goodFocus) {
		t.Fatalf("unexpected retry instruction: %q", retry.Instruction)
	}
}
