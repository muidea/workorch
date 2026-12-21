package golang

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	modulecommon "github.com/muidea/workorch/internal/modules/blocks/shell/pkg/common"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

func TestIsolatedInputScopeFailsClosedWithoutChangingLegacy(t *testing.T) {
	recipe := isolatedInputRecipe()
	requirement := shellValidationProofRequirementForTest(t, recipe.ID, "cwi-scope")
	checks, _ := shellValidationCheckAttestations(recipe, requirement)
	target := shellValidationNativeCheckTargetRef(requirement, checks...)
	pkg := filepath.ToSlash(filepath.Dir(target))
	base := fmt.Sprintf("package checks\nimport \"testing\"\nfunc %s(t *testing.T){ if false { t.Fatal(\"assert\") } }", checks[0].NativeCheckRef)
	binding, _ := runtimecontract.RuntimeValidationProofRequirementBindingForRecipe(requirement, recipe.ID, checks...)
	for _, scenario := range []string{"bytes", "files", "symlink", "nested-module", "ancestor-module", "nested-package", "helper-init", "helper-syntax", "cross-harness"} {
		t.Run(scenario, func(t *testing.T) {
			root := t.TempDir()
			writeNativeStructureSource(t, root, target, base)
			ref, content := pkg+"/helper.go", "package checks\n"
			refs, want := []string{target}, "validation_input_review_capacity_exceeded"
			switch scenario {
			case "bytes":
				content += strings.Repeat(" ", runtimecontract.RuntimeValidationInputReviewMaxBytes)
			case "files":
				for i := range runtimecontract.RuntimeValidationInputReviewMaxFiles {
					file := fmt.Sprintf("%s/fixture-%d.txt", pkg, i)
					writeNativeStructureSource(t, root, file, "fixture")
					refs = append(refs, file)
				}
			case "symlink":
				ref, want = pkg+"/link.txt", "validation_input_review_source_unavailable"
				if err := os.Symlink(filepath.Join(root, target), filepath.Join(root, ref)); err != nil {
					t.Fatal(err)
				}
			case "nested-module":
				ref, content, want = pkg+"/go.mod", "module nested\n", "validation_input_review_scope_unsupported"
			case "ancestor-module":
				ref, content, want = "workorch_validation/go.mod", "module ancestor\n", "validation_input_review_scope_unsupported"
			case "nested-package":
				ref, want = pkg+"/helper/helper.go", "validation_input_review_scope_unsupported"
			case "helper-init":
				content += "func init(){}\n"
				want = "native_check_versioned_contract_invalid"
			case "helper-syntax":
				content += "func broken(\n"
				want = "native_check_source_invalid"
			case "cross-harness":
				content += "import _ \"fixture/workorch_validation/v3\"\n"
				want = "native_check_versioned_contract_invalid"
			}
			if scenario != "symlink" {
				writeNativeStructureSource(t, root, ref, content)
			}
			refs = append(refs, ref)
			if scenario == "helper-init" || scenario == "helper-syntax" || scenario == "cross-harness" {
				if got := inspectShellNativeValidationChecks(root, refs, checks); got.Code != want {
					t.Fatalf("unsupported check accepted: %+v", got)
				}
			} else if _, code := shellInputReview(root, refs, binding); code != want {
				t.Fatalf("incomplete review accepted: %s != %s", code, want)
			}
		})
	}
	missingRoot := t.TempDir()
	prep, contentRequirements, ready, ok := shellValidationProofPreparation(missingRoot, runtimecontract.WorkspaceManifest{Revision: "empty"}, "catalog", false, recipe, requirement, checks)
	if !ok || ready || prep.Validate() != nil || prep.ContentContractRef != shellIsolatedInputContentContractRef || contentRequirements == "" || prep.TargetRef != target {
		t.Fatalf("create-only input contract unavailable: %+v", prep)
	}
	legacy := recipe
	legacy.AdapterRef = modulecommon.ValidationRecipeAdapterReviewedEntrypoint
	oldChecks, _ := shellValidationCheckAttestations(legacy, requirement)
	oldPrep, oldContentRequirements, _, _ := shellValidationProofPreparation(missingRoot, runtimecontract.WorkspaceManifest{Revision: "empty"}, "catalog", false, legacy, requirement, oldChecks)
	if oldPrep.ContentContractRef != "" || oldContentRequirements != "" || oldChecks[0].ObservationProtocolRef != shellGoEntrypointObservationProtocolRef || !strings.HasSuffix(oldChecks[0].NativeCheckRef, "_EntrypointInput") {
		t.Fatal("legacy sealed contract silently upgraded")
	}
}

func TestIsolatedInputSourceMembershipCannotOmitOnDiskInputs(t *testing.T) {
	for _, scenario := range []string{"helper", "fixture", "root-module", "removed-input", "directory-symlink", "unlisted-ancestor-module"} {
		t.Run(scenario, func(t *testing.T) {
			root, recipe := t.TempDir(), isolatedInputRecipe()
			requirement := shellValidationProofRequirementForTest(t, recipe.ID, "cwi-membership")
			checks, _ := shellValidationCheckAttestations(recipe, requirement)
			target := shellValidationNativeCheckTargetRef(requirement, checks...)
			writeNativeStructureSource(t, root, "go.mod", "module fixture\ngo 1.26\n")
			writeNativeStructureSource(t, root, target, fmt.Sprintf("package checks\nimport \"testing\"\nfunc %s(t *testing.T){ if false {t.Fatal(\"assert\")} }", checks[0].NativeCheckRef))
			refs, want := []string{"go.mod", target}, "validation_input_review_source_set_changed"
			binding, _ := runtimecontract.RuntimeValidationProofRequirementBindingForRecipe(requirement, recipe.ID, checks...)
			if _, code := shellInputReview(root, refs, binding); code != "" {
				t.Fatal(code)
			}
			pkg := filepath.ToSlash(filepath.Dir(target))
			switch scenario {
			case "helper":
				writeNativeStructureSource(t, root, pkg+"/unlisted.go", "package checks\nconst value=1\n")
			case "fixture":
				writeNativeStructureSource(t, root, pkg+"/fixtures/expected.txt", "expected")
			case "root-module":
				refs = refs[1:]
			case "removed-input":
				if err := os.Remove(filepath.Join(root, target)); err != nil {
					t.Fatal(err)
				}
			case "directory-symlink":
				if err := os.Symlink(t.TempDir(), filepath.Join(root, pkg, "fixtures")); err != nil {
					t.Fatal(err)
				}
				want = "validation_input_review_source_unavailable"
			case "unlisted-ancestor-module":
				writeNativeStructureSource(t, root, "workorch_validation/go.mod", "module ancestor\n")
				want = "validation_input_review_scope_unsupported"
			}
			if _, code := shellInputReview(root, refs, binding); code != want {
				t.Fatalf("review accepted mismatched manifest: %s != %s", code, want)
			}
			if inspection := inspectShellNativeValidationChecks(root, refs, checks); inspection.Code != want {
				t.Fatalf("execution readiness accepted mismatched manifest: %+v", inspection)
			}
		})
	}
}
