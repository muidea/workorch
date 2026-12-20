package shell

import (
	"context"
	"errors"
	"fmt"
	"github.com/muidea/workorch/internal/modules/blocks/shell/biz/toolchain"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	modulecommon "github.com/muidea/workorch/internal/modules/blocks/shell/pkg/common"
	"github.com/muidea/workorch/internal/pkg/common"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

// This is calibration of the owner observation protocol, not evidence that an
// arbitrary workspace implements MCP or that five real language servers pass.
const processBehaviorDelivery = `package main
import ("encoding/json"; "os")
func main() {
 var req struct { Language string }; if json.NewDecoder(os.Stdin).Decode(&req)!=nil { os.Exit(2) }
 path := "src/"+req.Language+"/symbol";
 if req.Language == "rust" { path = "RUST_PATH" }
 _ = json.NewEncoder(os.Stdout).Encode(map[string]any{"path":path,"line":3})
}
`

func TestEntrypointBehaviorObservesBuiltGoProcessWithoutRewritingInputs(t *testing.T) {
	const native = "TestWorkOrchCWI_PROCESS"
	for _, tc := range []struct {
		name, body, implementation string
		pass, observed             bool
	}{
		{"five protocol inputs", `for _, lang := range languages { verify(t, bin, lang) }`, "src/rust/symbol", true, true},
		{"one language wrong", `for _, lang := range languages { verify(t, bin, lang) }`, "wrong/symbol", false, true},
		{"build only", `if _,e:=os.Stat(bin); e!=nil { t.Fatal(e) }`, "src/rust/symbol", false, false},
		{"external process only", `if out,e:=exec.Command("go","version").Output(); e!=nil || len(out)==0 { t.Fatal("external command") }`, "src/rust/symbol", false, false},
		{"external process fails", `if out,e:=exec.Command("go","version").Output(); e!=nil || len(out)==0 { t.Fatal("external command") }; t.Fatal("backend definition returned null")`, "src/rust/symbol", false, false},
		{"original check fails", `for _, lang := range languages { verify(t, bin, lang) }`, "src/rust/symbol", false, true},
		{"required dependency skipped", `t.Run("rust",func(t *testing.T){ t.Skip("backend unavailable") }); verify(t,bin,"go")`, "src/rust/symbol", false, true},
		{"instrumentation disabled", `os.Setenv("GOCOVERDIR",t.TempDir()); verify(t,bin,"go")`, "src/rust/symbol", false, false},
		{"source changed inside sandbox", `verify(t,bin,"go"); if e:=os.WriteFile("../cmd/delivery/main.go",[]byte("package main\nfunc main(){}"),0600); e!=nil { t.Fatal(e) }`, "src/rust/symbol", false, false},
		{"wrong native check unselected", `if len(languages)!=5 { t.Fatal("fixture") }`, "src/rust/symbol", false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			original := fmt.Sprintf("package fixture\nimport \"testing\"\nfunc %s(t *testing.T){ if false { t.Fatal(\"original assertion\") } }", native)
			if tc.name == "original check fails" {
				original = strings.Replace(original, "if false", "if true", 1)
			}
			workspace := newGoValidationWorkspace(t, original)
			implementation := strings.ReplaceAll(processBehaviorDelivery, "RUST_PATH", tc.implementation)
			writeNativeStructureSource(t, workspace, "cmd/delivery/main.go", implementation)
			target := shellSupplementTargetRef(native)
			input := fmt.Sprintf(`package checks
import ("bytes"; "encoding/json"; "os"; "os/exec"; "path/filepath"; "testing")
const line = 3
var languages = []string{"go","rust","python","typescript","shell"}
type response struct { Path string; Line int }
func verify(t *testing.T, bin, language string) {
 t.Helper(); cmd:=exec.Command(bin); cmd.Stdin=bytes.NewBufferString("{\"Language\":\""+language+"\"}")
 out,e:=cmd.Output(); if e!=nil { t.Fatal(e) }; var got response
 if json.Unmarshal(out,&got)!=nil || got.Path!="src/"+language+"/symbol" || got.Line!=line { t.Fatalf("invalid protocol response for %%s",language) }
}
func %s(t *testing.T) {
 bin:=filepath.Join(t.TempDir(),"delivery"); build:=exec.Command("go","build","-buildvcs=false","-o",bin,"./cmd/delivery"); build.Dir=".."
 if out,e:=build.CombinedOutput(); e!=nil { t.Fatalf("build: %%v %%s",e,out) }; _=os.Stat
 %s
}
`, shellSupplementCheckRef(native), tc.body)
			writeNativeStructureSource(t, workspace, target, input)
			refs := []string{"go.mod", "fixture_test.go", "cmd/delivery/main.go", target}
			base := runtimecontract.RuntimeValidationCheckAttestationBinding{RequiredCheckRef: "check", NativeCheckRef: native, ObservationProtocolRef: shellGoEntrypointObservationProtocolRef}
			checks := shellValidationSupplementAttestations([]runtimecontract.RuntimeValidationCheckAttestationBinding{base}, refs)
			if inspection := inspectShellNativeValidationChecks(workspace, refs, checks); inspection.Code != "" {
				t.Fatalf("unchanged helper-based input not ready: %+v", inspection)
			}
			request := toolchain.CommandRequest{WorkspaceDeliverableDirectory: workspace, ValidationRecipeID: "entrypoint", Command: "go", Args: []string{"test", "./..."}, TimeoutMillis: 60000,
				TargetRefs: []string{"fixture_test.go"}, ValidationScopeTargetRefs: refs, ValidationCheckAttestations: checks,
				ManagedValidation: runtimecontract.RuntimeManagedValidation{RuntimeManaged: true, Kind: runtimecontract.RuntimeBlockKindManagedValidationSession}}
			if err := instrumentManagedValidationNativeChecks(&request); err != nil {
				t.Fatal(err)
			}
			result, err := NewRuntimeAdapter().ExecuteOperation(context.Background(), request)
			passed := err == nil && result.Evidence.Quality == common.EvidenceQualityValid && result.ValidationObservation != nil && runtimecontract.RuntimeValidationAttestationPassed(*result.ValidationObservation, checks[0])
			if passed != tc.pass || (len(result.WorkspaceProcessBehaviorTargetRefs) != 0) != tc.observed {
				t.Fatalf("pass=%t targets=%v want=%t/%t code=%s observationError=%v err=%v stderr=%s", passed, result.WorkspaceProcessBehaviorTargetRefs, tc.pass, tc.observed, result.FailureCode, result.WorkspaceProcessBehaviorError, err, result.Stderr)
			}
			if result.ValidationObservation == nil || result.ValidationObservation.ObservationProtocolRef != shellGoEntrypointObservationProtocolRef {
				t.Fatal("lost sealed v4 identity")
			}
			if tc.name == "five protocol inputs" {
				checkEntrypointReconciliation(t, request)
			}
			if tc.name == "external process fails" && result.ValidationFailureDiagnostic != nil && len(result.ValidationFailureDiagnostic.TargetRefs) != 0 {
				t.Fatal("backend-only failure manufactured a delivery repair target")
			}
			if !tc.pass && result.ValidationFailureDiagnostic != nil && result.ValidationFailureDiagnostic.InputAddition != (runtimecontract.RuntimeValidationInputAddition{}) {
				t.Fatal("ineffective supplement authorized a repeated input addition")
			}
			if tc.name == "one language wrong" && (result.ValidationFailureDiagnostic == nil || !reflect.DeepEqual(result.ValidationFailureDiagnostic.TargetRefs, []string{"cmd/delivery/main.go"})) {
				t.Fatalf("failed behavior did not identify the implementation independently: %+v", result.ValidationFailureDiagnostic)
			}
			for ref, want := range map[string]string{"fixture_test.go": original, target: input, "cmd/delivery/main.go": implementation} {
				body, readErr := os.ReadFile(filepath.Join(workspace, ref))
				if readErr != nil || string(body) != want {
					t.Fatalf("validation rewrote %s", ref)
				}
			}
			for _, resource := range result.ValidationResources {
				if resource.Kind == "scratch_dir" {
					if _, err := os.Stat(resource.Path); !os.IsNotExist(err) {
						t.Fatal("process coverage escaped session cleanup")
					}
				}
			}
		})
	}
}

func TestEntrypointProcessObservationRejectsUnboundArtifacts(t *testing.T) {
	for _, tc := range []struct{ name, filename, body string }{
		{"stdout marker", "WORKORCH_CHECK_PASSED", "passed"},
		{"incomplete counter", "covcounters.fake", "incomplete"},
		{"incomplete metadata", "covmeta.fake", "incomplete"},
		{"oversized", "covmeta.large", strings.Repeat("x", maxNativeCheckSourceBytes+1)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			writeNativeStructureSource(t, dir, tc.filename, tc.body)
			if targets, err := shellProcessBehaviorTargets(context.Background(), "go", t.TempDir(), dir, nil, nil); err == nil || len(targets) != 0 {
				t.Fatal("incomplete/unbound artifacts became execution evidence")
			}
		})
	}
	t.Run("file bound", func(t *testing.T) {
		dir := t.TempDir()
		for i := 0; i <= maxShellProcessCoverageFiles; i++ {
			writeNativeStructureSource(t, dir, fmt.Sprintf("covmeta.%d", i), "bounded")
		}
		if targets, err := shellProcessBehaviorTargets(context.Background(), "go", t.TempDir(), dir, nil, nil); err == nil || len(targets) != 0 {
			t.Fatal("unbounded observation supplied execution evidence")
		}
	})
	t.Run("symlink", func(t *testing.T) {
		dir, outside := t.TempDir(), t.TempDir()
		writeNativeStructureSource(t, outside, "cover", "data")
		if err := os.Symlink(filepath.Join(outside, "cover"), filepath.Join(dir, "covmeta.link")); err != nil {
			t.Fatal(err)
		}
		if targets, err := shellProcessBehaviorTargets(context.Background(), "go", t.TempDir(), dir, nil, nil); err == nil || len(targets) != 0 {
			t.Fatal("symlink became owner execution evidence")
		}
	})
}

func TestEntrypointContractReobservesHistoricalInputOnlyForNewAdapter(t *testing.T) {
	recipe := runtimecontract.RuntimeValidationRecipe{ID: "native", Command: "go", Args: []string{"test", "./..."}, AdapterRef: modulecommon.ValidationRecipeAdapterProjectNative}
	requirement := shellValidationProofRequirementForTest(t, recipe.ID, "cwi-existing-input")
	old, _ := shellValidationCheckAttestations(recipe, requirement)
	root := t.TempDir()
	writeNativeStructureSource(t, root, "original_test.go", fmt.Sprintf("package checks\nimport \"testing\"\nfunc %s(t *testing.T) { if false { t.Fatal(\"original\") } }", old[0].NativeCheckRef))
	target := shellSupplementTargetRef(old[0].NativeCheckRef)
	writeNativeStructureSource(t, root, target, fmt.Sprintf("package checks\nimport \"testing\"\nconst expected=1\nfunc verify(t *testing.T) { if expected!=1 { t.Fatal(\"bad\") } }\nfunc %s(t *testing.T){ verify(t) }", shellSupplementCheckRef(old[0].NativeCheckRef)))
	binding := shellTestWorkspaceManifestBinding("same-tree", []string{"go.mod", "original_test.go", target})
	for _, adapter := range []string{modulecommon.ValidationRecipeAdapterProjectNative, modulecommon.ValidationRecipeAdapterProjectEntrypoint, modulecommon.ValidationRecipeAdapterProjectNative} {
		recipe.AdapterRef = adapter
		surfaces := shellValidationSurfaces([]runtimecontract.RuntimeValidationRecipe{recipe}, []runtimecontract.RuntimeValidationRecipe{recipe}, []runtimecontract.RuntimeValidationRecipe{recipe}, []runtimecontract.RuntimeValidationProofRequirement{requirement}, binding, "current-catalog", root)
		if len(surfaces) != 1 || surfaces[0].Validate() != nil || len(surfaces[0].ProofRequirementPreparations) != 0 {
			t.Fatal("input reuse invented a preparation or invalid surface")
		}
		if adapter == modulecommon.ValidationRecipeAdapterProjectNative {
			if len(surfaces[0].ProofRequirementUnavailabilities) != 1 || len(surfaces[0].ProofRequirementBindings) != 0 {
				t.Fatal("old activation silently acquired new input semantics")
			}
		} else if len(surfaces[0].ProofRequirementUnavailabilities) != 0 || len(surfaces[0].ProofRequirementBindings) != 1 || surfaces[0].ProofRequirementBindings[0].CheckAttestations[0].ObservationProtocolRef != shellGoEntrypointObservationProtocolRef {
			t.Fatal("fresh explicit adapter did not bind the unchanged conjunctive inputs")
		}
	}
}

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

func TestProjectConjunctionBehaviorUnverifiableGOFLAGSOverrideVsFailClosedBoundaries(t *testing.T) {
	recipe, requirement, _ := conjunctiveSourceRequirement(t)
	recipe.AdapterRef = modulecommon.ValidationRecipeAdapterProjectMultiFailureDiagnostic
	checks, ok := shellValidationCheckAttestations(recipe, requirement)
	if !ok || len(checks) == 0 {
		t.Fatalf("expected project check attestations, got ok=%v len=%d", ok, len(checks))
	}
	target := shellValidationNativeCheckTargetRef(requirement, checks...)

	runConjunction := func(t *testing.T, testBody string) (toolchain.CommandRequest, toolchain.CommandResult, error) {
		t.Helper()
		root, internal := t.TempDir(), t.TempDir()
		var src strings.Builder
		src.WriteString("package checks\nimport (\"os\"; \"os/exec\"; \"path/filepath\"; \"strings\"; \"testing\"; delivery \"fixture/delivery\")\n")
		fmt.Fprintf(&src, "func checkEntry(t *testing.T) {\n%s\n}\n", testBody)
		for _, c := range checks {
			fmt.Fprintf(&src, "func %s(t *testing.T) { checkEntry(t) }\n", c.NativeCheckRef)
		}
		files := map[string]string{
			"go.mod":            "module fixture\ngo 1.26\n",
			"delivery/value.go": "package delivery\nfunc Compute(v int) int { return v + 7 }\n",
			"cmd/app/main.go":   "package main\nimport (\"fmt\"; \"fixture/delivery\")\nfunc main() { fmt.Print(delivery.Compute(4)) }\n",
			target:              src.String(),
		}
		var refs []string
		for ref, body := range files {
			writeNativeStructureSource(t, root, ref, body)
			refs = append(refs, ref)
		}
		manifest := shellTestWorkspaceManifestBinding("unverifiable-manifest", refs)
		surfaces := shellValidationSurfaces([]runtimecontract.RuntimeValidationRecipe{recipe}, []runtimecontract.RuntimeValidationRecipe{recipe}, []runtimecontract.RuntimeValidationRecipe{recipe}, []runtimecontract.RuntimeValidationProofRequirement{requirement}, manifest, "policy", root)
		if len(surfaces) != 1 || len(surfaces[0].ProofRequirementBindings) != 1 {
			t.Fatalf("missing project binding: %+v", surfaces)
		}
		req := toolchain.CommandRequest{
			WorkspaceID: "ws", RunID: "run", StepID: "dispatch/op",
			WorkspaceDeliverableDirectory: root, WorkspaceInternalDirectory: internal,
			ValidationRecipeID: recipe.ID, ValidationRecipes: []runtimecontract.RuntimeValidationRecipe{recipe},
			Command: recipe.Command, Args: recipe.Args, TimeoutMillis: 60000,
			TargetRefs: []string{target}, ValidationScopeTargetRefs: refs, ValidationCheckAttestations: checks,
			ValidationProofBinding: surfaces[0].ProofRequirementBindings[0],
			ManagedValidation:      runtimecontract.RuntimeManagedValidation{RuntimeManaged: true, Kind: runtimecontract.RuntimeBlockKindManagedValidationSession},
		}
		if err := resolveManagedValidationRecipe(&req); err != nil {
			t.Fatal(err)
		}
		execution := runtimecontract.RuntimeOperationExecutionContext{
			WorkspaceID: "ws", RunID: "run", DispatchID: "dispatch", OperationID: "op",
			WorkspaceDeliverableDirectory: root, WorkspaceInternalDirectory: internal,
			Execution: runtimecontract.RuntimeOperationExecutionEnvelope{
				ExecutionKey: runtimecontract.StableRuntimeOperationExecutionKey("ws", "run", "dispatch", "op"),
				Fence:        1, OperationHash: "op-hash", AuthorityHash: "auth-hash",
				ExpectedEffectScope: runtimecontract.RuntimeEffectEphemeralSession, IdempotencyClass: runtimecontract.RuntimeOperationIdempotencyAtMostOnce,
			},
		}
		res, err := NewRuntimeAdapter().executeShellProjectConjunction(context.Background(), req, execution)
		return req, res.Result, err
	}

	t.Run("goflags_override_marks_reviewable_behavior_unobserved", func(t *testing.T) {
		_, res, err := runConjunction(t, `
	_ = delivery.Compute(4)
	bin := filepath.Join(t.TempDir(), "app")
	build := exec.Command("go", "build", "-buildvcs=false", "-cover", "-o", bin, "./cmd/app")
	build.Dir = "../../.."
	build.Env = append(os.Environ(), "GOFLAGS=-trimpath")
	if out, bErr := build.CombinedOutput(); bErr != nil {
		t.Fatalf("build: %v %s", bErr, out)
	}
	if out, rErr := exec.Command(bin).Output(); rErr != nil || strings.TrimSpace(string(out)) != "11" {
		t.Fatalf("run: err=%v out=%s", rErr, out)
	}`)
		if err == nil || res.ValidationFailureDiagnostic == nil {
			t.Fatalf("expected failure diagnostic, got err=%v res=%+v", err, res)
		}
		diag := res.ValidationFailureDiagnostic
		if diag.OwnerCode != "validation_workspace_behavior_unverifiable" ||
			diag.Class != runtimecontract.ValidationDiagnosticOutputInconclusive ||
			diag.Unavailability != runtimecontract.ValidationDiagnosticBehaviorUnobserved ||
			diag.RecommendedEvidenceTargetType != runtimecontract.ValidationEvidenceTargetValidationOutput ||
			len(diag.TargetRefs) != 0 || diag.TargetRejection != nil {
			t.Fatalf("unexpected unverifiable diagnostic: %+v", diag)
		}
		if diag.Reason == "validation_workspace_behavior_unverifiable" || (!strings.Contains(diag.Reason, "mode: set") && !strings.Contains(diag.Reason, "covdata")) {
			t.Fatalf("expected diagnostic Reason to surface coverage/mode cause, got %q", diag.Reason)
		}
		if len(diag.FailureLocations) < 2 {
			t.Fatalf("expected at least 2 AST-located instrumentation FailureLocations (GOFLAGS + -cover), got %+v", diag.FailureLocations)
		}
		var sawGOFLAGS, sawBareCover bool
		for _, loc := range diag.FailureLocations {
			if loc.TargetRef != target || loc.Line < 1 {
				t.Fatalf("unexpected FailureLocation target/line: %+v", loc)
			}
			if strings.Contains(loc.Message, "GOFLAGS") {
				sawGOFLAGS = true
			}
			if strings.Contains(loc.Message, "-cover") {
				sawBareCover = true
			}
		}
		if !sawGOFLAGS || !sawBareCover {
			t.Fatalf("expected FailureLocations for both GOFLAGS overwrite and bare -cover, got %+v", diag.FailureLocations)
		}
		fb, fbErr := runtimecontract.RuntimeFeedbackFromFailureFact(
			runtimecontract.RuntimeFeedbackScope{WorkspaceID: "ws", RunID: "run", AuthoritySnapshotID: "auth-1", DispatchID: "dispatch"},
			runtimecontract.RuntimeFeedbackDomainOperation,
			runtimecontract.RuntimeFeedbackCategorySemanticRejection,
			runtimecontract.RuntimeModuleShell,
			runtimecontract.FailureFact{
				Class:                runtimecontract.FailureClassExecutionFailure,
				Code:                 diag.OwnerCode,
				Message:              diag.Reason,
				Signature:            "sig-unverifiable",
				ValidationDiagnostic: diag,
			},
		)
		if fbErr != nil {
			t.Fatalf("RuntimeFeedbackFromFailureFact: %v", fbErr)
		}
		projected, projErr := runtimecontract.ProjectRuntimeSemanticExecutionDiagnostic(&fb, runtimecontract.RuntimeModuleShell)
		if projErr != nil || projected == nil || projected.ValidationDiagnostic == nil ||
			projected.ValidationDiagnostic.Unavailability != runtimecontract.ValidationDiagnosticBehaviorUnobserved ||
			len(projected.ValidationDiagnostic.FailureLocations) != len(diag.FailureLocations) {
			t.Fatalf("expected FailureInputReview diagnostic projection to keep behavior_unobserved and FailureLocations, got projected=%+v err=%v", projected, projErr)
		}
	})

	t.Run("instrumentation_defect_ast_scanner_ignores_getenv_and_locates_overwrites", func(t *testing.T) {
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
	})

	t.Run("sandbox_source_mutation_stays_fail_closed", func(t *testing.T) {
		_, res, err := runConjunction(t, `
	_ = delivery.Compute(4)
	if wErr := os.WriteFile("../../../delivery/value.go", []byte("package delivery\nfunc Compute(v int) int { return v + 8 }\n"), 0o644); wErr != nil {
		t.Fatal(wErr)
	}`)
		if err == nil || res.ValidationFailureDiagnostic == nil {
			t.Fatalf("expected fail-closed diagnostic on source mutation, got err=%v", err)
		}
		if res.ValidationFailureDiagnostic.Unavailability != "" {
			t.Fatalf("source mutation must stay fail-closed without Unavailability, got %+v", res.ValidationFailureDiagnostic)
		}
	})

	t.Run("output_truncated_stays_fail_closed", func(t *testing.T) {
		req := toolchain.CommandRequest{
			Command: "go", Args: []string{"test", "./..."},
			ValidationCheckAttestations: checks,
			ValidationScopeTargetRefs:   []string{"go.mod", "delivery/value.go", target},
		}
		out := toolchain.CommandResult{
			ExitCode:                      0,
			OutputTruncated:               true,
			FailureCode:                   "validation_workspace_behavior_unverifiable",
			FailureReason:                 "validation_workspace_behavior_unverifiable",
			EvidenceQuality:               string(common.EvidenceQualityInconclusive),
			EvidenceReason:                "workspace deliverable behavior observation could not be verified because validation output was truncated",
			ValidationSourcesUnchanged:    true,
			WorkspaceProcessBehaviorError: fmt.Errorf("workspace behavior coverage header is \"mode: set\""),
		}
		attachShellValidationFailureDiagnostic(&out, req, "go", 0, false, false, fmt.Errorf("%s", out.EvidenceReason))
		if out.ValidationFailureDiagnostic == nil {
			t.Fatal("expected ValidationFailureDiagnostic")
		}
		if out.ValidationFailureDiagnostic.Unavailability != "" {
			t.Fatalf("truncated output must stay fail-closed without Unavailability, got %+v", out.ValidationFailureDiagnostic)
		}
		if out.ValidationFailureDiagnostic.Reason != out.EvidenceReason {
			t.Fatalf("expected truncated reason preserved, got %q", out.ValidationFailureDiagnostic.Reason)
		}
	})

	t.Run("covdata_timeout_and_cancel_stay_fail_closed", func(t *testing.T) {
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
		for _, ctxErr := range []error{context.DeadlineExceeded, context.Canceled} {
			out := toolchain.CommandResult{
				ExitCode:                      0,
				FailureCode:                   "validation_workspace_behavior_unverifiable",
				FailureReason:                 "validation_workspace_behavior_unverifiable",
				EvidenceQuality:               string(common.EvidenceQualityInconclusive),
				EvidenceReason:                fmt.Sprintf("workspace deliverable behavior observation could not be verified (process behavior coverage conversion failed: %v)", ctxErr),
				ValidationSourcesUnchanged:    true,
				WorkspaceProcessBehaviorError: fmt.Errorf("process behavior coverage conversion failed: %w", ctxErr),
			}
			attachShellValidationFailureDiagnostic(&out, req, "go", 0, false, false, fmt.Errorf("%s", out.EvidenceReason))
			if out.ValidationFailureDiagnostic == nil || out.ValidationFailureDiagnostic.Unavailability != "" {
				t.Fatalf("covdata %v must stay fail-closed without Unavailability, got %+v", ctxErr, out.ValidationFailureDiagnostic)
			}
		}
	})

	t.Run("capacity_and_host_io_errors_stay_fail_closed", func(t *testing.T) {
		req := toolchain.CommandRequest{
			Command: "go", Args: []string{"test", "./..."},
			ValidationCheckAttestations: checks,
			ValidationScopeTargetRefs:   []string{"go.mod", "delivery/value.go", target},
		}
		for _, errCause := range []error{
			fmt.Errorf("process behavior observation exceeds file bound"),
			os.ErrPermission,
			fmt.Errorf("process behavior coverage conversion cleanup failed"),
			fmt.Errorf("workspace module identity is unavailable"),
		} {
			out := toolchain.CommandResult{
				ExitCode:                      0,
				FailureCode:                   "validation_workspace_behavior_unverifiable",
				FailureReason:                 "validation_workspace_behavior_unverifiable",
				EvidenceQuality:               string(common.EvidenceQualityInconclusive),
				EvidenceReason:                fmt.Sprintf("workspace deliverable behavior observation could not be verified (%v)", errCause),
				ValidationSourcesUnchanged:    true,
				WorkspaceProcessBehaviorError: errCause,
			}
			attachShellValidationFailureDiagnostic(&out, req, "go", 0, false, false, fmt.Errorf("%s", out.EvidenceReason))
			if out.ValidationFailureDiagnostic == nil || out.ValidationFailureDiagnostic.Unavailability != "" {
				t.Fatalf("non-instrumentation error %v must stay fail-closed without Unavailability, got %+v", errCause, out.ValidationFailureDiagnostic)
			}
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
	})
}
