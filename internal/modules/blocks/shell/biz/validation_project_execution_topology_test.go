package shell

import (
	"context"
	"errors"
	"fmt"
	"github.com/muidea/workorch/internal/modules/blocks/shell/biz/toolchain"
	"github.com/muidea/workorch/internal/modules/blocks/shell/biz/toolchain/golang"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	cd "github.com/muidea/magicCommon/def"
	magicevent "github.com/muidea/magicCommon/event"
	basebiz "github.com/muidea/workorch/internal/modules/base/biz"
	modulecommon "github.com/muidea/workorch/internal/modules/blocks/shell/pkg/common"
	shellevents "github.com/muidea/workorch/internal/modules/blocks/shell/pkg/events"
	rc "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

func prepareProjectTopologyExecutionRequest(t *testing.T, adapterRef string, files map[string]string, counterFile string, harnessBodyFn func(nativeRef string) string) (toolchain.CommandRequest, rc.RuntimeValidationProofRequirementBinding) {
	t.Helper()
	root, internal := t.TempDir(), t.TempDir()
	_, multiReqTemplate, _ := conjunctiveSourceRequirement(t)
	recipe := runtimecontractOrIsolatedRecipe(adapterRef)
	reqModel := multiReqTemplate
	if adapterRef == modulecommon.ValidationRecipeAdapterProjectMultiFailureArtifact {
		reqModel.ValidationRecipeID = recipe.ID
	} else {
		reqModel = shellValidationProofRequirementForTest(t, recipe.ID, "topology-cwi")
	}
	reqModel.Hash = rc.StableRuntimeValidationProofRequirementHash(reqModel)

	checks, ok := shellValidationCheckAttestations(recipe, reqModel)
	if !ok || len(checks) == 0 {
		t.Fatalf("failed to bind check attestations for adapter %s", adapterRef)
	}
	target := shellValidationNativeCheckTargetRef(reqModel, checks...)
	allFiles := make(map[string]string, len(files)+1)
	for k, v := range files {
		allFiles[k] = v
	}
	if harnessBodyFn != nil {
		allFiles[target] = harnessBodyFn(checks[0].NativeCheckRef)
	}
	var refs []string
	for ref, body := range allFiles {
		writeNativeStructureSource(t, root, ref, body)
		refs = append(refs, ref)
	}
	slices.Sort(refs)
	binding, err := rc.RuntimeValidationProofRequirementBindingForRecipe(reqModel, recipe.ID, checks...)
	if err != nil {
		t.Fatal(err)
	}
	var reviewCode string
	binding.InputReview, reviewCode = shellInputReview(root, refs, binding)
	if binding.InputReview == nil {
		t.Fatalf("input review unavailable: %s", reviewCode)
	}
	request := toolchain.CommandRequest{
		WorkspaceID:                   "ws-topology",
		RunID:                         "run-topology",
		StepID:                        "dispatch/op",
		WorkspaceDeliverableDirectory: root,
		WorkspaceInternalDirectory:    internal,
		ValidationRecipeID:            recipe.ID,
		ValidationRecipes:             []rc.RuntimeValidationRecipe{recipe},
		Command:                       recipe.Command,
		Args:                          slices.Clone(recipe.Args),
		TimeoutMillis:                 recipe.TimeoutMillis,
		TargetRefs:                    []string{target},
		ValidationScopeTargetRefs:     refs,
		ValidationCheckAttestations:   checks,
		ValidationProofBinding:        binding,
		ManagedValidation: rc.RuntimeManagedValidation{
			RuntimeManaged: true,
			Kind:           rc.RuntimeBlockKindManagedValidationSession,
		},
	}
	if err := instrumentManagedValidationNativeChecks(&request); err != nil {
		t.Fatal(err)
	}
	_ = counterFile
	return request, binding
}

func runtimecontractOrIsolatedRecipe(adapterRef string) rc.RuntimeValidationRecipe {
	recipe := isolatedInputRecipe()
	recipe.ID = "recipe-" + strings.ReplaceAll(strings.TrimPrefix(adapterRef, "shell/"), "/", "-")
	recipe.AdapterRef = adapterRef
	recipe.InputReviewProtocolRef = rc.RuntimeValidationInputReviewProtocol
	recipe.TimeoutMillis = 60000
	return recipe
}

func TestProjectExecutionTopologyRunsInputTestOnceAndExcludesHarnessFromStages1And2(t *testing.T) {
	counterFile := filepath.Join(t.TempDir(), "executions.log")
	files := map[string]string{
		"go.mod":                 "module fixture\ngo 1.26\n",
		"delivery/value.go":      "package delivery\nfunc Value() int { return 4 }\n",
		"delivery/value_test.go": "package delivery\nimport \"testing\"\nfunc TestDeliverableValue(t *testing.T){if Value()!=4{t.Fatal(\"wrong\")}}\n",
	}
	request, _ := prepareProjectTopologyExecutionRequest(t, modulecommon.ValidationRecipeAdapterProjectMultiFailureDiagnostic, files, counterFile, func(nativeRef string) string {
		return fmt.Sprintf(`package checks
import (
	"os"
	"testing"
	delivery "fixture/delivery"
)
func %s(t *testing.T) {
	f, err := os.OpenFile(%q, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil { t.Fatal(err) }
	_, _ = f.WriteString("executed\n")
	_ = f.Close()
	if delivery.Value() != 4 { t.Fatal("unexpected value") }
}
`, nativeRef, counterFile)
	})

	execution, err := NewRuntimeAdapter().executeShellProjectScope(context.Background(), request, toolchain.RawScope{
		WorkspaceID: request.WorkspaceID, RunID: request.RunID, ExecutionKey: "topology-single-exec",
	})
	if err != nil || execution.Conjunction == nil || !execution.Conjunction.Complete {
		t.Fatalf("executeShellProjectScope failed: err=%v conjunction=%+v", err, execution.Conjunction)
	}
	if execution.Result.ValidationObservation == nil || execution.Result.ValidationObservation.ProofClass != rc.RuntimeValidationProofBehavioral {
		t.Fatalf("unexpected validation observation: %+v", execution.Result.ValidationObservation)
	}
	counterBytes, err := os.ReadFile(counterFile)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(counterBytes)), "\n")
	if len(lines) != 1 || lines[0] != "executed" {
		t.Fatalf("reviewed input_test.go executed %d times (want exactly 1): %q", len(lines), string(counterBytes))
	}
	store, err := openShellProjectRawStore(request.WorkspaceInternalDirectory)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	for i := 1; i <= 2; i++ {
		stage := execution.Conjunction.Stages[i]
		if stage.Identity.Scope != "root-module:deliverables" || stage.Tests != 1 || stage.PassedTests != 1 {
			t.Fatalf("deliverable stage %d unexpected: %+v", i, stage)
		}
		if !slices.Contains(stage.Argv, "./delivery/...") || slices.Contains(stage.Argv, "./...") {
			t.Fatalf("deliverable stage %d ran non-deliverable selector: %+v", i, stage.Argv)
		}
		raw, err := store.Read(context.Background(), toolchain.RawScope{
			WorkspaceID: request.WorkspaceID, RunID: request.RunID, ExecutionKey: "topology-single-exec",
			StageID: stage.Identity.ID, Stream: "stdout",
		}, stage.Stdout.Storage.Reference)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(raw.Raw), "workorch_validation/") {
			t.Fatalf("stage %s stdout leaked validation harness execution: %s", stage.Identity.ID, string(raw.Raw))
		}
	}
	stage3 := execution.Conjunction.Stages[3]
	if stage3.Identity.ID != "reviewed-cwi-behavior" || !slices.Contains(stage3.Argv, "-race") || stage3.Tests != 1 || stage3.PassedTests != 1 {
		t.Fatalf("stage 3 must run once with -race: %+v", stage3)
	}
}

func TestProjectExecutionTopologyZeroNativeTestsNonGoAndFailClosedDeliverables(t *testing.T) {
	t.Run("zero-native-test-deliverable", func(t *testing.T) {
		files := map[string]string{
			"go.mod":            "module fixture\ngo 1.26\n",
			"delivery/value.go": "package delivery\nfunc Value() int { return 4 }\n",
		}
		request, _ := prepareProjectTopologyExecutionRequest(t, modulecommon.ValidationRecipeAdapterProjectMultiFailureDiagnostic, files, "", func(nativeRef string) string {
			return fmt.Sprintf("package checks\nimport (\"testing\"; delivery \"fixture/delivery\")\nfunc %s(t *testing.T){if delivery.Value()!=4{t.Fatal(\"wrong\")}}\n", nativeRef)
		})
		execution, err := NewRuntimeAdapter().executeShellProjectScope(context.Background(), request, toolchain.RawScope{
			WorkspaceID: request.WorkspaceID, RunID: request.RunID, ExecutionKey: "zero-native-tests",
		})
		if err != nil || execution.Conjunction == nil || !execution.Conjunction.Complete {
			t.Fatalf("zero-native-test workspace rejected: err=%v conjunction=%+v", err, execution.Conjunction)
		}
		if execution.Result.ValidationObservation == nil || execution.Result.ValidationObservation.ProofClass != rc.RuntimeValidationProofBehavioral {
			t.Fatalf("missing behavioral proof on zero-native-test workspace: %+v", execution.Result.ValidationObservation)
		}
		for _, idx := range []int{1, 2} {
			if st := execution.Conjunction.Stages[idx]; st.Tests != 0 || st.PassedTests != 0 || st.Identity.RequireTests {
				t.Fatalf("stage %d zero-native-test state unexpected: %+v", idx, st)
			}
		}
		if st3 := execution.Conjunction.Stages[3]; st3.Tests != 1 || st3.PassedTests != 1 {
			t.Fatalf("stage 3 did not run reviewed CWI: %+v", st3)
		}
	})

	t.Run("non-go-artifact", func(t *testing.T) {
		root, internal := t.TempDir(), t.TempDir()
		_, multiReqTemplate, _ := conjunctiveSourceRequirement(t)
		recipe := runtimecontractOrIsolatedRecipe(modulecommon.ValidationRecipeAdapterProjectMultiFailureArtifact)
		boundReq := multiReqTemplate
		boundReq.ValidationRecipeID = recipe.ID
		boundReq.Hash = rc.StableRuntimeValidationProofRequirementHash(boundReq)
		checks, ok := shellValidationCheckAttestations(recipe, boundReq)
		if !ok {
			t.Fatal("missing artifact checks")
		}
		target := shellValidationNativeCheckTargetRef(boundReq, checks...)
		var src strings.Builder
		src.WriteString("package checks\nimport (\"os\"; \"strings\"; \"testing\")\n")
		for _, c := range checks {
			fmt.Fprintf(&src, "func %s(t *testing.T){b,err:=os.ReadFile(\"../../../docs/spec.md\");if err!=nil||!strings.Contains(string(b),\"REQ-1\"){t.Fatal(\"missing REQ-1\")}}\n", c.NativeCheckRef)
		}
		files := map[string]string{
			"go.mod":       "module fixture\ngo 1.26\n",
			"docs/spec.md": "REQ-1: specification artifact\n",
			target:         src.String(),
		}
		var refs []string
		for ref, body := range files {
			writeNativeStructureSource(t, root, ref, body)
			refs = append(refs, ref)
		}
		slices.Sort(refs)
		binding, err := rc.RuntimeValidationProofRequirementBindingForRecipe(boundReq, recipe.ID, checks...)
		if err != nil {
			t.Fatal(err)
		}
		binding.InputReview, _ = shellInputReview(root, refs, binding)
		if binding.InputReview == nil {
			t.Fatal("artifact input review missing")
		}
		request := toolchain.CommandRequest{
			WorkspaceID: "ws-artifact", RunID: "run-artifact", StepID: "dispatch/op",
			WorkspaceDeliverableDirectory: root, WorkspaceInternalDirectory: internal,
			ValidationRecipeID: recipe.ID, ValidationRecipes: []rc.RuntimeValidationRecipe{recipe},
			Command: recipe.Command, Args: slices.Clone(recipe.Args), TimeoutMillis: recipe.TimeoutMillis,
			TargetRefs: []string{target}, ValidationScopeTargetRefs: refs, ValidationCheckAttestations: checks,
			ValidationProofBinding: binding,
			ManagedValidation:      rc.RuntimeManagedValidation{RuntimeManaged: true, Kind: rc.RuntimeBlockKindManagedValidationSession},
		}
		if err := instrumentManagedValidationNativeChecks(&request); err != nil {
			t.Fatal(err)
		}
		execution, err := NewRuntimeAdapter().executeShellProjectScope(context.Background(), request, toolchain.RawScope{
			WorkspaceID: request.WorkspaceID, RunID: request.RunID, ExecutionKey: "non-go-artifact",
		})
		if err != nil || execution.Conjunction == nil || !execution.Conjunction.Complete {
			t.Fatalf("pure non-Go artifact workspace failed: err=%v conjunction=%+v", err, execution.Conjunction)
		}
		if execution.Result.ValidationObservation == nil || execution.Result.ValidationObservation.ProofClass != rc.RuntimeValidationProofExecuted {
			t.Fatalf("unexpected artifact proof class: %+v", execution.Result.ValidationObservation)
		}
	})

	for _, bad := range []struct {
		name     string
		testFile string
		wantCode string
	}{
		{name: "deliverable-empty-test-file", testFile: "package delivery\n", wantCode: "validation_project_test_empty"},
		{name: "deliverable-skipped-test", testFile: "package delivery\nimport \"testing\"\nfunc TestSkipped(t *testing.T){t.Skip(\"skipped\")}\n", wantCode: "validation_project_test_skipped"},
	} {
		t.Run(bad.name, func(t *testing.T) {
			files := map[string]string{
				"go.mod":               "module fixture\ngo 1.26\n",
				"delivery/value.go":    "package delivery\nfunc Value() int { return 4 }\n",
				"delivery/bad_test.go": bad.testFile,
			}
			request, _ := prepareProjectTopologyExecutionRequest(t, modulecommon.ValidationRecipeAdapterProjectMultiFailureDiagnostic, files, "", func(nativeRef string) string {
				return fmt.Sprintf("package checks\nimport (\"testing\"; delivery \"fixture/delivery\")\nfunc %s(t *testing.T){if delivery.Value()!=4{t.Fatal(\"wrong\")}}\n", nativeRef)
			})
			execution, err := NewRuntimeAdapter().executeShellProjectScope(context.Background(), request, toolchain.RawScope{
				WorkspaceID: request.WorkspaceID, RunID: request.RunID, ExecutionKey: bad.name,
			})
			if err == nil || execution.Conjunction == nil || execution.Conjunction.Complete || len(execution.Conjunction.Stages) < 2 || execution.Conjunction.Stages[1].FailureCode != bad.wantCode {
				t.Fatalf("%s did not fail closed as %s: err=%v stages=%+v", bad.name, bad.wantCode, err, execution.Conjunction)
			}
		})
	}
}

func TestProjectExecutionTopologyNestedGoCommandsAndBuiltBinaryInStage3(t *testing.T) {
	counterFile := filepath.Join(t.TempDir(), "stage3-nested.log")
	files := map[string]string{
		"go.mod":            "module fixture\ngo 1.26\n",
		"cmd/app/main.go":   "package main\nimport (\"fmt\"; \"fixture/delivery\")\nfunc main(){fmt.Printf(\"value=%d\\n\", delivery.Value())}\n",
		"delivery/value.go": "package delivery\nfunc Value() int { return 4 }\n",
	}
	request, _ := prepareProjectTopologyExecutionRequest(t, modulecommon.ValidationRecipeAdapterProjectMultiFailureDiagnostic, files, counterFile, func(nativeRef string) string {
		return fmt.Sprintf(`package checks
import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)
func runCmd(t *testing.T, dir, name string, args ...string) string {
	t.Helper()
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%%s %%v failed: %%v\n%%s", name, args, err, string(out))
	}
	return string(out)
}
func %s(t *testing.T) {
	f, err := os.OpenFile(%q, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil { t.Fatal(err) }
	_, _ = f.WriteString("stage3\n")
	_ = f.Close()

	cwd, err := os.Getwd()
	if err != nil { t.Fatal(err) }
	root := filepath.Clean(filepath.Join(cwd, "..", "..", ".."))
	bin := filepath.Join(t.TempDir(), "app")
	runCmd(t, root, "go", "build", "-buildvcs=false", "-o", bin, "./cmd/app")
	out := runCmd(t, t.TempDir(), bin)
	if !strings.Contains(out, "value=4") {
		t.Fatalf("unexpected binary output: %%s", out)
	}
	runCmd(t, root, "go", "test", "-count=1", "./delivery/...")
	runCmd(t, root, "go", "test", "-race", "-count=1", "./delivery/...")
	runCmd(t, root, "go", "vet", "./delivery/...")
}
`, nativeRef, counterFile)
	})

	execution, err := NewRuntimeAdapter().executeShellProjectScope(context.Background(), request, toolchain.RawScope{
		WorkspaceID: request.WorkspaceID, RunID: request.RunID, ExecutionKey: "stage3-nested-go",
	})
	if err != nil || execution.Conjunction == nil || !execution.Conjunction.Complete {
		t.Fatalf("Stage 3 nested Go commands failed: err=%v code=%s stdout=%s stderr=%s", err, execution.Result.FailureCode, execution.Result.Stdout, execution.Result.Stderr)
	}
	counterBytes, err := os.ReadFile(counterFile)
	if err != nil {
		t.Fatal(err)
	}
	if lines := strings.Split(strings.TrimSpace(string(counterBytes)), "\n"); len(lines) != 1 {
		t.Fatalf("Stage 3 nested commands executed harness %d times (want 1)", len(lines))
	}
	if execution.Result.ValidationObservation == nil || execution.Result.ValidationObservation.ProofClass != rc.RuntimeValidationProofBehavioral {
		t.Fatalf("missing behavioral coverage from built child binary: %+v", execution.Result.ValidationObservation)
	}
	if !slices.Contains(execution.Conjunction.BehaviorTargetRefs, "cmd/app/main.go") ||
		!slices.Contains(execution.Conjunction.BehaviorTargetRefs, "delivery/value.go") {
		t.Fatalf("built child binary coverage missing cmd/app or delivery: %+v", execution.Conjunction.BehaviorTargetRefs)
	}
}

func TestShellEventHubQueryValidationExecutionEnvironment(t *testing.T) {
	ctx := context.Background()
	hub := magicevent.NewHub(16)
	t.Cleanup(func() { hub.Terminate(ctx) })
	owner := &Biz{Base: basebiz.New(ModuleID, hub, nil), runtimeAdapter: NewRuntimeAdapter()}
	if err := owner.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { owner.Teardown(ctx) })

	sendQuery := func(source string, cmd shellevents.QueryValidationExecutionEnvironmentCommand) (shellevents.QueryValidationExecutionEnvironmentResult, error) {
		resp := hub.Send(magicevent.NewEventWithContext(shellevents.TopicQueryValidationExecutionEnvironment, source, ModuleID, magicevent.NewHeader(), ctx, cmd))
		if resp == nil {
			return shellevents.QueryValidationExecutionEnvironmentResult{}, errors.New("nil response")
		}
		if err := resp.Error(); err != nil {
			return shellevents.QueryValidationExecutionEnvironmentResult{}, err
		}
		val, err := resp.Get()
		if err != nil {
			return shellevents.QueryValidationExecutionEnvironmentResult{}, err
		}
		res, ok := val.(shellevents.QueryValidationExecutionEnvironmentResult)
		if !ok {
			return shellevents.QueryValidationExecutionEnvironmentResult{}, fmt.Errorf("unexpected response type %T", val)
		}
		return res, nil
	}

	adapters := []string{
		modulecommon.ValidationRecipeAdapterProjectMultiFailureDiagnostic,
		modulecommon.ValidationRecipeAdapterProjectMultiFailureArtifact,
	}
	for _, src := range []string{authoringApplicationSource, rc.RuntimeModuleOrchestrator} {
		cmd := shellevents.QueryValidationExecutionEnvironmentCommand{WorkspaceID: "ws-env", AdapterRefs: adapters}
		res, err := sendQuery(src, cmd)
		if err != nil || res.ValidateFor(cmd) != nil {
			t.Fatalf("authorized query from %s failed: err=%v validate=%v", src, err, res.ValidateFor(cmd))
		}
		if len(res.AdapterBoundaries) != 2 {
			t.Fatalf("boundary count = %d, want 2", len(res.AdapterBoundaries))
		}
		bDiag := res.AdapterBoundaries[0]
		if bDiag.AdapterRef != modulecommon.ValidationRecipeAdapterProjectMultiFailureDiagnostic ||
			!bDiag.RequiresBehaviorCoverage ||
			bDiag.ExecutionEnvironment.BehaviorCoverageObservation != rc.RuntimeValidationCoverageObservationInProcessOrBuiltChild ||
			bDiag.ExecutionEnvironment.VCSMetadata != rc.RuntimeValidationVCSMetadataExcluded ||
			bDiag.ExecutionEnvironment.NestedCommandScope != rc.RuntimeValidationNestedCommandScopeExcludedHarness ||
			bDiag.ExecutionEnvironment.ProcessEnvironment != rc.RuntimeValidationProcessEnvironmentSanitizedEphemeralHome ||
			bDiag.ExecutionEnvironment.ExternalExecutionScope != rc.RuntimeValidationExternalExecutionLocalWorkspaceOnly {
			t.Fatalf("unexpected diagnostic adapter boundary: %+v", bDiag)
		}
		bArt := res.AdapterBoundaries[1]
		if bArt.AdapterRef != modulecommon.ValidationRecipeAdapterProjectMultiFailureArtifact ||
			bArt.RequiresBehaviorCoverage ||
			bArt.ExecutionEnvironment.BehaviorCoverageObservation != rc.RuntimeValidationCoverageObservationNotRequired ||
			bArt.ExecutionEnvironment.ProcessEnvironment != rc.RuntimeValidationProcessEnvironmentSanitizedEphemeralHome ||
			bArt.ExecutionEnvironment.ExternalExecutionScope != rc.RuntimeValidationExternalExecutionLocalWorkspaceOnly {
			t.Fatalf("unexpected artifact adapter boundary: %+v", bArt)
		}
	}

	emptyCmd := shellevents.QueryValidationExecutionEnvironmentCommand{WorkspaceID: "ws-empty"}
	if emptyRes, err := sendQuery(authoringApplicationSource, emptyCmd); err != nil || emptyRes.ValidateFor(emptyCmd) != nil || len(emptyRes.AdapterBoundaries) != 0 {
		t.Fatalf("empty adapter query failed: res=%+v err=%v", emptyRes, err)
	}

	for _, bad := range []shellevents.QueryValidationExecutionEnvironmentCommand{
		{WorkspaceID: "", AdapterRefs: adapters},
		{WorkspaceID: "ws-bad", AdapterRefs: []string{"shell/unknown-adapter"}},
	} {
		if _, err := sendQuery(authoringApplicationSource, bad); err == nil {
			t.Fatalf("invalid query %+v was accepted", bad)
		}
	}

	// Verify sysctl observation propagates through the EventHub query on Linux.
	if runtime.GOOS == "linux" {
		restoreRead := golang.F_setShellReadProcFile(shellReadProcFile)
		restoreStat := golang.F_setShellStatProcPath(shellStatProcPath)
		t.Cleanup(func() {
			restoreRead()
			restoreStat()
		})
		for _, tc := range []struct {
			name string
			path string
			val  string
			want string
		}{
			{"apparmor_restricted", "/proc/sys/kernel/apparmor_restrict_unprivileged_userns", "1\n", rc.RuntimeValidationUserNamespaceRestricted},
			{"clone_restricted", "/proc/sys/kernel/unprivileged_userns_clone", "0\n", rc.RuntimeValidationUserNamespaceRestricted},
			{"sysctl_allowed", "/proc/sys/kernel/apparmor_restrict_unprivileged_userns", "0\n", rc.RuntimeValidationUserNamespaceAllowed},
		} {
			golang.F_setShellReadProcFile(func(p string) ([]byte, error) {
				if p == tc.path {
					return []byte(tc.val), nil
				}
				return nil, os.ErrNotExist
			})
			golang.F_setShellStatProcPath(func(string) (os.FileInfo, error) { return nil, os.ErrNotExist })
			res, err := sendQuery(authoringApplicationSource, shellevents.QueryValidationExecutionEnvironmentCommand{WorkspaceID: "ws-sysctl", AdapterRefs: adapters})
			if err != nil || res.ExecutionEnvironment.UnprivilegedUserNamespace != tc.want {
				t.Fatalf("sysctl parity %s failed: res=%+v err=%v", tc.name, res, err)
			}
			for _, b := range res.AdapterBoundaries {
				if b.ExecutionEnvironment.UnprivilegedUserNamespace != tc.want {
					t.Fatalf("adapter %s sysctl parity failed: %+v", b.AdapterRef, b.ExecutionEnvironment)
				}
			}
		}
	}

	// Double-check unauthorized caller error code stays IllegalParam.
	resp := hub.Send(magicevent.NewEventWithContext(shellevents.TopicQueryValidationExecutionEnvironment, "blocks/file", ModuleID, magicevent.NewHeader(), ctx, shellevents.QueryValidationExecutionEnvironmentCommand{WorkspaceID: "ws"}))
	if resp == nil || resp.Error() == nil || resp.Error().Code != cd.IllegalParam {
		t.Fatalf("unauthorized sender error = %#v, want IllegalParam", resp)
	}
}
