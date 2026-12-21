package golang

import (
	"reflect"
	"testing"

	modulecommon "github.com/muidea/workorch/internal/modules/blocks/shell/pkg/common"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

func TestShellCurrentCompositionPublishesOriginalDeclarationsWithoutExecution(t *testing.T) {
	recipe, requirement, _ := conjunctiveSourceRequirement(t)
	recipe.AdapterRef = modulecommon.ValidationRecipeAdapterProjectConjunction
	recipe.InputReviewProtocolRef = runtimecontract.RuntimeValidationInputReviewProtocol
	item := runtimecontract.RuntimeCoverageItem{ID: requirement.CoverageWorkItemID, SourceScope: requirement.SourceScope, SourceID: requirement.SourceID, TargetText: "original criterion"}
	rules := []runtimecontract.RuntimeLineageAssertionRule{{Ref: "delivery", Kind: runtimecontract.RuntimeLineageDeliveryAcknowledgements, ConsumptionPoint: runtimecontract.RuntimeProofPhasePostTerminalDelivery}}
	var err error
	requirement.LineageAssertions, err = runtimecontract.CompileRuntimeLineageAssertions(rules, requirement.DeclarationRef, item)
	if err != nil {
		t.Fatal(err)
	}
	requirement.Hash = runtimecontract.StableRuntimeValidationProofRequirementHash(requirement)
	checks, supported := shellValidationCheckAttestations(recipe, requirement)
	if !supported {
		t.Fatal("current project adapter unavailable")
	}
	target := shellValidationNativeCheckTargetRef(requirement, checks...)
	directory := t.TempDir()
	writeNativeStructureSource(t, directory, "go.mod", "module fixture\ngo 1.26\n")
	writeNativeStructureSource(t, directory, target, conjunctiveSourceInput(checks, requirement.SourceObligationChecks[1].CheckRef, `if delivery.Compute(4)!=11 {t.Fatal("B")}`))
	manifest := shellTestWorkspaceManifestBinding("composition", []string{"go.mod", target})
	surfaces := shellValidationSurfaces([]runtimecontract.RuntimeValidationRecipe{recipe}, []runtimecontract.RuntimeValidationRecipe{recipe}, []runtimecontract.RuntimeValidationRecipe{recipe}, []runtimecontract.RuntimeValidationProofRequirement{requirement}, manifest, "policy", directory)
	if len(surfaces) != 1 || len(surfaces[0].ProofRequirementBindings) != 1 {
		t.Fatalf("missing original subject: %+v", surfaces)
	}
	binding := surfaces[0].ProofRequirementBindings[0]
	if err := binding.Validate(); err != nil {
		t.Fatal(err)
	}
	if binding.InputReview.ProtocolRef != runtimecontract.RuntimeValidationInputReviewProtocol || !reflect.DeepEqual(binding.InputReview.LineageAssertions, requirement.LineageAssertions) {
		t.Fatal("owner altered Definition consumers")
	}
	binding.InputReview.LineageAssertions[0].SourceTextHash = "changed"
	if surfaces[0].ProofRequirementBindings[0].InputReview.LineageAssertions[0].SourceTextHash == requirement.LineageAssertions[0].SourceTextHash {
		t.Fatal("test did not mutate owner subject")
	}
	if requirement.LineageAssertions[0].SourceTextHash == "changed" {
		t.Fatal("owner leaked caller declaration slice")
	}
	for _, adapter := range []string{modulecommon.ValidationRecipeAdapterIsolatedEntrypoint, modulecommon.ValidationRecipeAdapterConjunctiveEntrypoint} {
		reviewed := recipe
		reviewed.AdapterRef = adapter
		if len(resolveRuntimeValidationRecipeDeclarations([]runtimecontract.RuntimeValidationRecipe{reviewed}, manifest.Manifest)) != 1 {
			t.Fatal("current review contract rejected independent reviewed adapter")
		}
	}
}

func TestShellPreparationPublishesLineageAssertionsForInputReviewRecipe(t *testing.T) {
	recipe, requirement, _ := conjunctiveSourceRequirement(t)
	recipe.AdapterRef = modulecommon.ValidationRecipeAdapterProjectConjunction
	recipe.InputReviewProtocolRef = runtimecontract.RuntimeValidationInputReviewProtocol
	item := runtimecontract.RuntimeCoverageItem{ID: requirement.CoverageWorkItemID, SourceScope: requirement.SourceScope, SourceID: requirement.SourceID, TargetText: "original criterion"}
	rules := []runtimecontract.RuntimeLineageAssertionRule{{
		Ref:                 "template-final-result-summary",
		Kind:                runtimecontract.RuntimeLineageTerminalResultIndex,
		ConsumptionPoint:    runtimecontract.RuntimeProofPhasePostTerminalDelivery,
		TerminalContractRef: runtimecontract.RuntimeTerminalReceiptProofContract,
	}}
	var err error
	requirement.LineageAssertions, err = runtimecontract.CompileRuntimeLineageAssertions(rules, requirement.DeclarationRef, item)
	if err != nil {
		t.Fatal(err)
	}
	requirement.Hash = runtimecontract.StableRuntimeValidationProofRequirementHash(requirement)

	// Omit the target test file so Shell publishes ProofRequirementPreparations instead of ProofRequirementBindings.
	directory := t.TempDir()
	writeNativeStructureSource(t, directory, "go.mod", "module fixture\ngo 1.26\n")
	manifest := shellTestWorkspaceManifestBinding("composition-prep", []string{"go.mod"})

	surfaces := shellValidationSurfaces([]runtimecontract.RuntimeValidationRecipe{recipe}, []runtimecontract.RuntimeValidationRecipe{recipe}, []runtimecontract.RuntimeValidationRecipe{recipe}, []runtimecontract.RuntimeValidationProofRequirement{requirement}, manifest, "policy", directory)
	if len(surfaces) != 1 || len(surfaces[0].ProofRequirementPreparations) != 1 {
		t.Fatalf("missing preparation surface: %+v", surfaces)
	}
	prep := surfaces[0].ProofRequirementPreparations[0]
	if err := prep.Validate(); err != nil {
		t.Fatalf("preparation.Validate: %v", err)
	}
	if !reflect.DeepEqual(prep.LineageAssertions, requirement.LineageAssertions) {
		t.Fatalf("preparation LineageAssertions = %+v, want %+v", prep.LineageAssertions, requirement.LineageAssertions)
	}
	prep.LineageAssertions[0].SourceTextHash = "changed"
	if requirement.LineageAssertions[0].SourceTextHash == "changed" {
		t.Fatal("preparation leaked caller LineageAssertions slice")
	}

	plainRecipe := recipe
	plainRecipe.AdapterRef = ""
	plainRecipe.InputReviewProtocolRef = ""
	plainSurfaces := shellValidationSurfaces([]runtimecontract.RuntimeValidationRecipe{plainRecipe}, []runtimecontract.RuntimeValidationRecipe{plainRecipe}, []runtimecontract.RuntimeValidationRecipe{plainRecipe}, []runtimecontract.RuntimeValidationProofRequirement{requirement}, manifest, "policy", directory)
	if len(plainSurfaces) != 1 || len(plainSurfaces[0].ProofRequirementPreparations) != 1 {
		t.Fatalf("missing non-review preparation surface: %+v", plainSurfaces)
	}
	if len(plainSurfaces[0].ProofRequirementPreparations[0].LineageAssertions) != 0 {
		t.Fatalf("non-input-review recipe unexpectedly published preparation LineageAssertions: %+v", plainSurfaces[0].ProofRequirementPreparations[0].LineageAssertions)
	}
}
