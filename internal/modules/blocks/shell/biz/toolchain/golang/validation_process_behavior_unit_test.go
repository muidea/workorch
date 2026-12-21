package golang

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/muidea/workorch/internal/modules/blocks/shell/biz/toolchain"
	modulecommon "github.com/muidea/workorch/internal/modules/blocks/shell/pkg/common"
	"github.com/muidea/workorch/internal/pkg/common"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

func TestEntrypointInputContractRejectsRunnerAndInitializerEffects(t *testing.T) {
	const native = "TestWorkOrchCWI_SHAPE"
	for _, extra := range []string{"func init() {}", "func TestMain(m *testing.M) {}", "var value = func() int { return 1 }()", "func TestReplacement(t *testing.T) {}", "type R struct{}; func (R) helper() {}"} {
		t.Run(extra, func(t *testing.T) {
			root := t.TempDir()
			writeNativeStructureSource(t, root, "original_test.go", "package fixture\nimport \"testing\"\nfunc "+native+"(t *testing.T) { t.Fatal(\"original\") }")
			target := shellSupplementTargetRef(native)
			writeNativeStructureSource(t, root, target, "package checks\nimport \"testing\"\nfunc "+shellSupplementCheckRef(native)+"(t *testing.T) { t.Fatal(\"supplement\") }\n"+extra)
			checks := shellValidationSupplementAttestations([]runtimecontract.RuntimeValidationCheckAttestationBinding{{RequiredCheckRef: "check", NativeCheckRef: native, ObservationProtocolRef: shellGoEntrypointObservationProtocolRef}}, []string{target})
			if got := inspectShellNativeValidationChecks(root, []string{"original_test.go", target}, checks); got.Code == "" {
				t.Fatal("unsafe input supplied readiness")
			}
		})
	}
}

func TestInstrumentationDefectASTScannerIgnoresGetenvAndLocatesOverwrites(t *testing.T) {
	_, _, checks := conjunctiveSourceRequirement(t)
	target := shellReviewedNativeCheckTarget(checks[0].NativeCheckRef)
	scanDir := t.TempDir()
	writeNativeStructureSource(t, scanDir, target, fmt.Sprintf(`package checks
import (
	"os"
	"testing"
)
func %s(t *testing.T) {
	if os.Getenv("GOCOVERDIR") != "" {
		_ = os.Getenv("GOFLAGS")
	}
	_ = os.Setenv("GOFLAGS", "-trimpath")
	_ = map[string]string{"GOFLAGS": "-trimpath"}
	_ = append(os.Environ(), "GOFLAGS=-trimpath")
	_ = []string{"build", "-cover", "./cmd/app"}
	_ = os.Setenv("GOCOVERDIR", t.TempDir())
}
`, checks[0].NativeCheckRef))
	locs := shellProcessBehaviorInstrumentationDefectLocations(scanDir, checks, fmt.Errorf("mode: set"))
	if len(locs) != 5 {
		t.Fatalf("expected 5 exact defect locations (and zero false positive for Getenv), got %+v", locs)
	}
	wantLines := []int{10, 11, 12, 13, 14}
	for i, loc := range locs {
		if loc.TargetRef != target || loc.Line != wantLines[i] {
			t.Fatalf("loc[%d] = %+v, want TargetRef=%q Line=%d", i, loc, target, wantLines[i])
		}
	}
}

func TestProjectAdapterSummaryDoesNotReplaceOriginalRawOutput(t *testing.T) {
	output := toolchain.CommandResult{FailureCode: "validation_project_stage_failed", Stage: "project-test", ExitCode: 1, Stdout: "原 stdout\x00\xff", Stderr: "原 stderr\r\n", ValidationObservation: &runtimecontract.RuntimeValidationObservation{ObservationProtocolRef: shellProjectConjunctionProtocolRef}}
	before := output
	message := enrichShellFailureMessage("provider text must remain private", output)
	if message != "复合验证阶段事实：code=validation_project_stage_failed; stage=project-test; exitCode=1" || before.Stdout != output.Stdout || before.Stderr != output.Stderr || before.ValidationObservation != output.ValidationObservation {
		t.Fatal("project summary copied/rewrote raw diagnostic or changed original result")
	}
}

func TestProjectArtifactContentContractBoundsAndScopeRules(t *testing.T) {
	for _, adapter := range []string{
		modulecommon.ValidationRecipeAdapterProjectMultiFailureDiagnostic,
		modulecommon.ValidationRecipeAdapterProjectMultiFailureArtifact,
	} {
		combined := strings.TrimSpace(
			shellProjectContentRequirements(adapter) +
				shellValidationDeclaredDeadlineRequirement(300000) +
				shellAssertionFeedbackRequirements,
		)
		if len(combined) > 4096 {
			t.Fatalf("%s content contract bytes = %d, exceed max 4096", adapter, len(combined))
		}
		if err := (runtimecontract.RuntimeValidationContentContract{Ref: shellProjectContentContractRef(adapter), Requirements: combined}).Validate(); err != nil {
			t.Fatalf("%s combined content contract invalid: %v", adapter, err)
		}
	}
	artifactCombined := strings.TrimSpace(
		shellProjectContentRequirements(modulecommon.ValidationRecipeAdapterProjectMultiFailureArtifact) +
			shellValidationDeclaredDeadlineRequirement(300000) +
			shellAssertionFeedbackRequirements,
	)
	if !strings.Contains(artifactCombined, "post_terminal_delivery") {
		t.Fatal("artifact content contract missing post_terminal_delivery precondition rule")
	}
	if len(shellProjectReviewScopeRequirements) > runtimecontract.RuntimeValidationInputReviewMaxScopeBytes {
		t.Fatalf("scope requirements bytes = %d, exceed max %d", len(shellProjectReviewScopeRequirements), runtimecontract.RuntimeValidationInputReviewMaxScopeBytes)
	}
	if !strings.Contains(shellProjectReviewScopeRequirements, "RequireBehavior=false") {
		t.Fatal("scope requirements missing RequireBehavior=false post_terminal_delivery rule")
	}
	for name, scopeReq := range map[string]string{
		"multi_failure":          shellProjectMultiFailureRequirements,
		"multi_failure_artifact": shellProjectMultiFailureArtifactReviewRequirements,
	} {
		if len(scopeReq) > runtimecontract.RuntimeValidationInputReviewMaxScopeBytes {
			t.Fatalf("%s scope requirements bytes = %d, exceed max %d", name, len(scopeReq), runtimecontract.RuntimeValidationInputReviewMaxScopeBytes)
		}
	}
	if !strings.Contains(shellProjectMultiFailureRequirements, "if C1 needs subprocesses/root files locate go.mod via os.Getwd()") {
		t.Fatal("multi-failure review scope missing C1-scoped os.Getwd() guard")
	}
	if !strings.Contains(shellProjectMultiFailureArtifactReviewRequirements, "With post_terminal_delivery consumers (RequireBehavior=false)") {
		t.Fatal("multi-failure artifact review scope missing post_terminal_delivery precondition rule")
	}
}

func TestProjectPackageClosureLiteralTraversalGuard(t *testing.T) {
	for _, allowed := range []string{"...", "...truncated", "prefix...", "echo '...' done", "foo.../bar"} {
		if shellLiteralMayTraverseParent(allowed) {
			t.Fatalf("shellLiteralMayTraverseParent(%q) = true, want false", allowed)
		}
	}
	for _, blocked := range []string{"..", "../secret", "pkg/../secret", "..\\secret", "--dir=../out", "-I../outside", "-L..\\lib", "%s../secret", "@../file"} {
		if !shellLiteralMayTraverseParent(blocked) {
			t.Fatalf("shellLiteralMayTraverseParent(%q) = false, want true", blocked)
		}
	}
}

func TestValidationInputSupplementNotReadyASTGuards(t *testing.T) {
	const native = "TestWorkOrchCWI_INPUT"
	for _, tc := range []struct {
		name  string
		body  string
		extra string
	}{
		{name: "deleted assertions", body: `_ = delivery.DeliveredValue(4)`},
		{name: "test main override", body: `if delivery.DeliveredValue(4)!=11 { t.Fatal("delivery") }`, extra: `func TestMain(m *testing.M) { os.Exit(0) }`},
		{name: "initialization override", body: `if delivery.DeliveredValue(4)!=11 { t.Fatal("delivery") }`, extra: `func init() { os.Exit(0) }`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			original := fmt.Sprintf("package fixture\nimport \"testing\"\nfunc %s(t *testing.T){}\n", native)
			workspace := newGoValidationWorkspace(t, original)
			writeNativeStructureSource(t, workspace, "fixture.go", "package fixture\nfunc DeliveredValue(v int) int { return v+7 }\n")
			base := runtimecontract.RuntimeValidationCheckAttestationBinding{RequiredCheckRef: "check", NativeCheckRef: native, ObservationProtocolRef: shellGoBehaviorObservationProtocolRef}
			target := shellSupplementTargetRef(native)
			content := fmt.Sprintf("package checks\nimport (\"testing\"; \"os\"; delivery \"example.com/workorch-validation-fixture\")\nfunc %s(t *testing.T) { _=os.Exit; _=delivery.DeliveredValue; %s }\n%s\n", shellSupplementCheckRef(native), tc.body, tc.extra)
			writeNativeStructureSource(t, workspace, target, content)
			refs := []string{"go.mod", "fixture.go", "fixture_test.go", target}
			checks := shellValidationSupplementAttestations([]runtimecontract.RuntimeValidationCheckAttestationBinding{base}, refs)
			if inspection := inspectShellNativeValidationChecks(workspace, refs, checks); inspection.Code == "" {
				t.Fatalf("expected invalid supplement %s to be rejected by readiness check", tc.name)
			}
		})
	}
}

func TestProcessBehaviorInstrumentationSentinelBoundaries(t *testing.T) {
	_, _, checks := conjunctiveSourceRequirement(t)
	target := shellReviewedNativeCheckTarget(checks[0].NativeCheckRef)

	wsDir := t.TempDir()
	writeNativeStructureSource(t, wsDir, "go.mod", "module fixture\ngo 1.26\n")
	covDir := t.TempDir()
	writeNativeStructureSource(t, covDir, "covmeta.1", "dummy-meta")
	writeNativeStructureSource(t, covDir, "covcounters.1", "dummy-counters")

	expiredCtx, cancelExpired := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer cancelExpired()
	if _, err := shellProcessBehaviorTargets(expiredCtx, "go", wsDir, covDir, os.Environ(), []string{"go.mod"}); !errors.Is(err, context.DeadlineExceeded) || errors.Is(err, errShellProcessBehaviorInstrumentationDefect) {
		t.Fatalf("expected wrapped DeadlineExceeded without instrumentation sentinel, got %v", err)
	}

	canceledCtx, cancelFn := context.WithCancel(context.Background())
	cancelFn()
	if _, err := shellProcessBehaviorTargets(canceledCtx, "go", wsDir, covDir, os.Environ(), []string{"go.mod"}); !errors.Is(err, context.Canceled) || errors.Is(err, errShellProcessBehaviorInstrumentationDefect) {
		t.Fatalf("expected wrapped Canceled without instrumentation sentinel, got %v", err)
	}

	req := toolchain.CommandRequest{
		Command: "go", Args: []string{"test", "./..."},
		ValidationCheckAttestations: checks,
		ValidationScopeTargetRefs:   []string{"go.mod", "delivery/value.go", target},
	}
	reviewable := toolchain.CommandResult{
		ExitCode:                      0,
		FailureCode:                   "validation_workspace_behavior_unverifiable",
		FailureReason:                 "validation_workspace_behavior_unverifiable",
		EvidenceQuality:               string(common.EvidenceQualityInconclusive),
		EvidenceReason:                "workspace deliverable behavior observation could not be verified (mode: set)",
		ValidationSourcesUnchanged:    true,
		WorkspaceProcessBehaviorError: fmt.Errorf("%w: workspace behavior coverage header is \"mode: set\"", errShellProcessBehaviorInstrumentationDefect),
	}
	attachShellValidationFailureDiagnostic(&reviewable, req, "go", 0, false, false, fmt.Errorf("%s", reviewable.EvidenceReason))
	if reviewable.ValidationFailureDiagnostic == nil || reviewable.ValidationFailureDiagnostic.Unavailability != runtimecontract.ValidationDiagnosticBehaviorUnobserved {
		t.Fatalf("expected instrumentation sentinel error to expose behavior_unobserved, got %+v", reviewable.ValidationFailureDiagnostic)
	}
}
