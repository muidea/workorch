package golang

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

func TestShellAssertionComparisonNormalizesOnlyOwnedTemporaryNoise(t *testing.T) {
	a := "built /tmp/workorch-shell-validation-123/tmp/TestBridge987654321/001/bridge: expected output, got none"
	b := "built /tmp/workorch-shell-validation-456/tmp/TestBridge123456789/001/bridge: expected output, got none"
	want := shellAssertionComparisonHash(a, "/tmp/workorch-shell-validation-123")
	if want != shellAssertionComparisonHash(b, "/tmp/workorch-shell-validation-456") {
		t.Fatal("same assertion changed identity with sandbox and testing temporary paths")
	}
	for _, changed := range []string{
		strings.Replace(b, "got none", "got a different result", 1),
		strings.Replace(b, "/bridge:", "/another-binary:", 1),
		strings.Replace(b, "/001/", "/002/", 1),
		strings.Replace(b, "/tmp/workorch-shell-validation-456/", "/tmp/another-owner/", 1),
		strings.Replace(b, "built /tmp", "built /outside/tmp", 1),
		strings.Replace(b, "-456/", "-456-neighbor/", 1),
	} {
		if want == shellAssertionComparisonHash(changed, "/tmp/workorch-shell-validation-456") {
			t.Fatalf("non-noise change disappeared: %s", changed)
		}
	}
	if shellAssertionComparisonHash(a, "") == shellAssertionComparisonHash(b, "") {
		t.Fatal("unobserved scratch paths were guessed")
	}
	for _, scratch := range []string{"/", filepath.Clean(os.TempDir()), "relative/scratch"} {
		if shellAssertionComparisonHash(a, scratch) != shellAssertionComparisonHash(a, "") {
			t.Fatal("broad or unresolved scratch path normalized unrelated text")
		}
	}
	if shellAssertionComparisonHash(`binary="`+a+`", again=[`+a+`]`, "/tmp/workorch-shell-validation-123") !=
		shellAssertionComparisonHash(`binary="`+b+`", again=[`+b+`]`, "/tmp/workorch-shell-validation-456") {
		t.Fatal("multiple quoted owner paths did not normalize consistently")
	}
}

func TestShellReportedAssertionRejectsRawValuesAndAmbiguousGrammar(t *testing.T) {
	for _, input := range []string{
		"raw expected private-token got private-value",
		"WORKORCH_ASSERTION_V1 code=shape_mismatch expected=private-token observed=array",
		"WORKORCH_ASSERTION_V1 code=shape_mismatch expected=object observed=https://private.example",
		"WORKORCH_ASSERTION_V1 code=shape_mismatch expected=object observed=object",
		"WORKORCH_ASSERTION_V1 code=shape_mismatch expected=object observed=array extra=private",
		"WORKORCH_ASSERTION_V1 code=unknown expected=object observed=array",
		"WORKORCH_ASSERTION_V1 code=presence_mismatch expected=object observed=array",
		"WORKORCH_ASSERTION_V1 code=shape_mismatch expected=object expected=array",
	} {
		if shellReportedAssertion(input) != (runtimecontract.RuntimeValidationReportedAssertion{}) {
			t.Fatalf("unsafe/ambiguous assertion report accepted: %q", input)
		}
	}
}
