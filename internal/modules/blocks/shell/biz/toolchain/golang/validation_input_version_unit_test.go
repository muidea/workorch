package golang

import (
	"reflect"
	"strings"
	"testing"

	modulecommon "github.com/muidea/workorch/internal/modules/blocks/shell/pkg/common"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

func TestVersionedValidationInputDoesNotBorrowLegacyNativeIdentity(t *testing.T) {
	requirement := runtimecontract.RuntimeValidationProofRequirement{Hash: "requirement", RequiredCheckRefs: []string{"workorch-cwi-check-1234"}}
	recipe := runtimecontract.RuntimeValidationRecipe{ID: "validation", Command: "go", Args: []string{"test", "./..."}, AdapterRef: modulecommon.ValidationRecipeAdapterProjectEntrypoint}
	legacy, ok := shellValidationCheckAttestations(recipe, requirement)
	if !ok {
		t.Fatal("legacy mapping missing")
	}
	recipe.AdapterRef = modulecommon.ValidationRecipeAdapterReviewedEntrypoint
	current, ok := shellValidationCheckAttestations(recipe, requirement)
	if !ok || current[0].RequiredCheckRef != legacy[0].RequiredCheckRef || current[0].NativeCheckRef == legacy[0].NativeCheckRef {
		t.Fatal("input version changed requirement or reused old proof identity")
	}
	unchangedRecipe := recipe
	unchangedRecipe.AdapterRef = modulecommon.ValidationRecipeAdapterProjectEntrypoint
	if replay, ok := shellValidationCheckAttestations(unchangedRecipe, requirement); !ok || !reflect.DeepEqual(replay, legacy) {
		t.Fatal("new adapter upgraded a legacy activation mapping")
	}
	multiple := requirement.Clone()
	multiple.RequiredCheckRefs = append(multiple.RequiredCheckRefs, "workorch-cwi-check-5678")
	if _, ok := shellValidationCheckAttestations(recipe, multiple); ok {
		t.Fatal("single-input adapter advertised a partial multi-check acquisition")
	}
	root := newGoValidationWorkspace(t, "package fixture\nimport \"testing\"\nfunc "+legacy[0].NativeCheckRef+"(t *testing.T){ t.Fatal(\"old backend-only check\") }")
	refs := []string{"go.mod", "fixture_test.go"}
	inspection := inspectShellNativeValidationChecks(root, refs, current)
	if inspection.Code != "native_check_missing" || !shellNativeCheckInspectionPreparable(inspection, requirement, refs, current) {
		t.Fatalf("old input blocked independent acquisition: %+v", inspection)
	}
	if got := inspectShellNativeValidationChecks(root, refs, legacy); got.Code != "" {
		t.Fatalf("old adapter changed: %+v", got)
	}
	target := shellValidationNativeCheckTargetRef(requirement, current...)
	if !strings.HasPrefix(target, "workorch_validation/entrypoint/") || target == shellValidationNativeCheckTargetRef(requirement) {
		t.Fatal("input target not versioned")
	}
	writeNativeStructureSource(t, root, "wrong_test.go", "package fixture\nimport \"testing\"\nfunc "+current[0].NativeCheckRef+"(t *testing.T){ t.Fatal(\"wrong location\") }")
	if got := inspectShellNativeValidationChecks(root, append(refs, "wrong_test.go"), current); got.Code != "native_check_versioned_out_of_scope" {
		t.Fatalf("wrong versioned input location admitted: %+v", got)
	}
}
