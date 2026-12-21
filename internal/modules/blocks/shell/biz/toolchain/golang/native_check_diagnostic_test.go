package golang

import (
	"fmt"
	"github.com/muidea/workorch/internal/modules/blocks/shell/biz/toolchain"
	"reflect"
	"strings"
	"testing"

	modulecommon "github.com/muidea/workorch/internal/modules/blocks/shell/pkg/common"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

func TestNativeCheckUnavailableReportsExactCauseAndAcceptsReachableHelper(t *testing.T) {
	recipe := runtimecontract.RuntimeValidationRecipe{ID: "native", Command: "go", Args: []string{"test", "./..."}, AdapterRef: modulecommon.ValidationRecipeAdapterProjectNative}
	requirement := shellValidationProofRequirementForTest(t, "", "cwi-helper")
	attestations, ok := shellValidationCheckAttestations(recipe, requirement)
	if !ok || len(attestations) != 1 {
		t.Fatal("missing exact native-check fixture")
	}
	check := attestations[0].NativeCheckRef
	workspace := newGoValidationWorkspace(t, fmt.Sprintf("package fixture\nimport \"testing\"\nfunc %s(t *testing.T) { t.Run(\"required\", func(child *testing.T) { verify(child) }) }\n", check))
	manifest := shellTestWorkspaceManifestBinding("tree-helper-missing", []string{"fixture.go", "fixture_test.go", "go.mod"}).Manifest
	preparation, _, ready, supported := shellValidationProofPreparation(workspace, manifest, "catalog-before", true, recipe, requirement, attestations)
	if ready || supported || preparation.OriginalDiagnostic != nil {
		t.Fatalf("unresolved existing check advertised a create-only remedy: %+v", preparation)
	}
	surfaces := shellValidationSurfaces([]runtimecontract.RuntimeValidationRecipe{recipe}, []runtimecontract.RuntimeValidationRecipe{recipe}, []runtimecontract.RuntimeValidationRecipe{recipe}, []runtimecontract.RuntimeValidationProofRequirement{requirement}, runtimecontract.RuntimeWorkspaceManifestBinding{Manifest: manifest}, "catalog-before", workspace)
	if len(surfaces) != 1 || len(surfaces[0].ProofRequirementUnavailabilities) != 1 || len(surfaces[0].ProofRequirementPreparations) != 0 {
		t.Fatalf("unresolved helper lost its exact unavailability: %+v", surfaces)
	}
	diagnostic := surfaces[0].ProofRequirementUnavailabilities[0].OriginalDiagnostic
	if diagnostic.OwnerModuleID != toolchain.ModuleID || diagnostic.ObservedRevision != "catalog-before" || diagnostic.OriginalCode != "native_check_assertion_unresolved" ||
		!strings.Contains(diagnostic.OriginalMessage, check) || !strings.Contains(diagnostic.OriginalMessage, requirement.Hash) ||
		!reflect.DeepEqual(diagnostic.TargetRefs, []string{"fixture_test.go"}) {
		t.Fatalf("preparation lost exact owner/check/source identity: %+v", diagnostic)
	}
	fields := make(map[string]string)
	for _, violation := range diagnostic.FieldViolations {
		fields[violation.Path] = violation.Actual
	}
	if fields["workspaceManifest.revision"] != manifest.Revision || fields["preparation.targetRef"] != "" || fields["nativeCheckRef"] != check {
		t.Fatalf("preparation identities were conflated: %v", fields)
	}
	writeNativeStructureSource(t, workspace, "helpers_test.go", "package fixture\nimport \"testing\"\nfunc verify(t *testing.T) { if 1 != 1 { t.Fatal(\"bad\") } }\n")
	manifest.TargetRefs = append(manifest.TargetRefs, "helpers_test.go")
	manifest.Revision = "tree-helper-ready"
	preparation, _, ready, supported = shellValidationProofPreparation(workspace, manifest, "catalog-after", true, recipe, requirement, attestations)
	if !ready || !supported || preparation.TargetRef != "" || preparation.OriginalDiagnostic != nil {
		t.Fatalf("resolved helper requested another acquisition: %+v ready=%t supported=%t", preparation, ready, supported)
	}
}

func TestNativeCheckDiagnosticBoundsTargetsWithoutExportingSource(t *testing.T) {
	requirement := shellValidationProofRequirementForTest(t, "", "cwi-ambiguous")
	var refs []string
	for index := 0; index <= runtimecontract.RuntimeFailureTargetObservationMaxTargetRefs; index++ {
		refs = append(refs, fmt.Sprintf("checks/check-%02d_test.go", index))
	}
	diagnostic := shellNativeCheckReadinessDiagnostic(toolchain.NativeCheckInspection{Code: "native_check_ambiguous", CheckRef: "TestWorkOrchCWI_A", TargetRefs: refs}, requirement, runtimecontract.WorkspaceManifest{Revision: "tree"}, "catalog", "checks/new_test.go")
	if err := diagnostic.Validate(); err != nil {
		t.Fatal(err)
	}
	if !diagnostic.Truncated || diagnostic.OmittedReason == "" || len(diagnostic.TargetRefs) != runtimecontract.RuntimeFailureTargetObservationMaxTargetRefs {
		t.Fatalf("unbounded diagnostic: %+v", diagnostic)
	}
}

func TestNativeCheckAcceptsNamedSubtestAndTestingTBHelperAndRejectsNonAssertingNegativeCases(t *testing.T) {
	recipe := runtimecontract.RuntimeValidationRecipe{
		ID:                     "project-native",
		Command:                "go",
		Args:                   []string{"test", "-v", "./..."},
		AdapterRef:             modulecommon.ValidationRecipeAdapterProjectConjunction,
		InputReviewProtocolRef: runtimecontract.RuntimeValidationInputReviewProtocol,
	}
	requirement := shellValidationProofRequirementForTest(t, recipe.ID, "cwi-named-subtest")
	attestations, ok := shellValidationCheckAttestations(recipe, requirement)
	if !ok || len(attestations) != 1 {
		t.Fatalf("missing conjunctive project native-check fixture: ok=%t len=%d", ok, len(attestations))
	}
	check := attestations[0].NativeCheckRef
	pkg := shellProjectNativePackage(check)
	targetRef := pkg + "/input_test.go"
	runCheck := func(t *testing.T, source string) toolchain.NativeCheckInspection {
		t.Helper()
		return inspectShellNativeValidationSources([]string{targetRef}, attestations, func(ref string) ([]byte, error) {
			if ref != targetRef {
				return nil, fmt.Errorf("unexpected target %s", ref)
			}
			return []byte(source), nil
		})
	}

	t.Run("named subtest and testing.TB helper pass", func(t *testing.T) {
		source := fmt.Sprintf(`package fixture_test

import "testing"

func %s(t *testing.T) {
	t.Run("fallback_success_records_actual_provider", testFallbackSuccess)
	t.Run("second_case", testSecondCase)
}

func testFallbackSuccess(t *testing.T) {
	assertProviderRecorded(t, "ok")
}

func testSecondCase(t *testing.T) {
	t.Log("secondary path")
}

func assertProviderRecorded(tb testing.TB, got string) {
	tb.Helper()
	if got == "" {
		tb.Fatalf("expected non-empty provider")
	}
}
`, check)
		got := runCheck(t, source)
		if got.Code != "" {
			t.Fatalf("expected named subtest + testing.TB helper to pass structural inspection, got %+v", got)
		}
	})

	t.Run("named subtest without assertions is rejected", func(t *testing.T) {
		source := fmt.Sprintf(`package fixture_test

import "testing"

func %s(t *testing.T) {
	t.Run("no_assert", testNoAssert)
}

func testNoAssert(t *testing.T) {
	t.Helper()
	t.Log("only logs")
}
`, check)
		got := runCheck(t, source)
		if got.Code != "native_check_assertion_unresolved" {
			t.Fatalf("expected native_check_assertion_unresolved, got %+v", got)
		}
	})

	t.Run("named subtest with wrong signature is rejected", func(t *testing.T) {
		for _, tc := range []struct {
			name string
			sig  string
		}{
			{name: "returns value", sig: "func testWrong(t *testing.T) bool { t.Fatalf(\"x\"); return true }"},
			{name: "extra param", sig: "func testWrong(t *testing.T, extra int) { t.Fatalf(\"x\") }"},
			{name: "testing.TB subtest", sig: "func testWrong(t testing.TB) { t.Fatalf(\"x\") }"},
		} {
			t.Run(tc.name, func(t *testing.T) {
				source := fmt.Sprintf("package fixture_test\n\nimport \"testing\"\n\nfunc %s(t *testing.T) {\n\tt.Run(\"wrong\", testWrong)\n}\n\n%s\n", check, tc.sig)
				got := runCheck(t, source)
				if got.Code != "native_check_assertion_unresolved" {
					t.Fatalf("expected native_check_assertion_unresolved for %s, got %+v", tc.name, got)
				}
			})
		}
	})

	t.Run("entrypoint with testing.TB parameter is rejected", func(t *testing.T) {
		source := fmt.Sprintf(`package fixture_test

import "testing"

func %s(t testing.TB) {
	t.Fatalf("must not pass with testing.TB entrypoint")
}
`, check)
		got := runCheck(t, source)
		if got.Code != "native_check_signature_invalid" {
			t.Fatalf("expected native_check_signature_invalid, got %+v", got)
		}
	})

	t.Run("testing.TB helper calling Run or *testing.T helper is rejected", func(t *testing.T) {
		for _, tc := range []struct {
			name   string
			source string
		}{
			{
				name: "testing.TB calls Run",
				source: fmt.Sprintf(`package fixture_test

import "testing"

func %s(t *testing.T) {
	helperTB(t)
}

func helperTB(tb testing.TB) {
	tb.Run("illegal", func(inner *testing.T) { inner.Fatalf("bad") })
}
`, check),
			},
			{
				name: "testing.TB passed to *testing.T helper",
				source: fmt.Sprintf(`package fixture_test

import "testing"

func %s(t *testing.T) {
	helperTB(t)
}

func helperTB(tb testing.TB) {
	needT(tb)
}

func needT(inner *testing.T) {
	inner.Fatalf("bad")
}
`, check),
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				got := runCheck(t, tc.source)
				if got.Code != "native_check_assertion_unresolved" {
					t.Fatalf("expected native_check_assertion_unresolved for %s, got %+v", tc.name, got)
				}
			})
		}
	})

	t.Run("uninvoked helper or closure holding assertion is rejected", func(t *testing.T) {
		source := fmt.Sprintf(`package fixture_test

import "testing"

func %s(t *testing.T) {
	_ = func(inner *testing.T) { inner.Fatalf("uninvoked") }
}

func uninvokedHelper(tb testing.TB) {
	tb.Fatalf("uninvoked helper")
}
`, check)
		got := runCheck(t, source)
		if got.Code != "native_check_assertion_unresolved" {
			t.Fatalf("expected native_check_assertion_unresolved, got %+v", got)
		}
	})
}
