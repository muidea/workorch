package shell

import (
	"context"
	"fmt"
	"github.com/muidea/workorch/internal/modules/blocks/shell/biz/toolchain"
	"github.com/muidea/workorch/internal/modules/blocks/shell/biz/toolchain/golang"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	modulecommon "github.com/muidea/workorch/internal/modules/blocks/shell/pkg/common"
	"github.com/muidea/workorch/internal/pkg/common"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

func TestProjectMultiFailureSourcePublicationIsExactAndProtectsOriginalTests(t *testing.T) {
	recipe, requirement, _ := conjunctiveSourceRequirement(t)
	recipe.AdapterRef = modulecommon.ValidationRecipeAdapterProjectMultiFailureDiagnostic
	recipe.InputReviewProtocolRef = runtimecontract.RuntimeValidationInputReviewProtocol
	checks, ok := shellValidationCheckAttestations(recipe, requirement)
	if !ok {
		t.Fatal("v8 mapping missing")
	}
	root := t.TempDir()
	target := shellValidationNativeCheckTargetRef(requirement, checks...)
	files := map[string]string{"go.mod": "module fixture\ngo 1.26\n", target: conjunctiveSourceInput(checks, requirement.SourceObligationChecks[1].CheckRef, `if delivery.Compute(4)!=11 {t.Fatal("B")}`), "delivery/value.go": "package delivery\nfunc Compute(n int) int {return n+7}\n", "delivery/production_test.go": "package delivery\nimport \"testing\"\nfunc TestProduction(t *testing.T){if Compute(4)!=11{t.Fatal(\"wrong\")}}\n"}
	var refs []string
	for ref, body := range files {
		writeNativeStructureSource(t, root, ref, body)
		refs = append(refs, ref)
	}
	slices.Sort(refs)
	manifest := shellTestWorkspaceManifestBinding("source-publication", refs)
	surfaces := shellValidationSurfaces([]runtimecontract.RuntimeValidationRecipe{recipe}, []runtimecontract.RuntimeValidationRecipe{recipe}, []runtimecontract.RuntimeValidationRecipe{recipe}, []runtimecontract.RuntimeValidationProofRequirement{requirement}, manifest, "policy", root)
	if len(surfaces) != 1 || len(surfaces[0].ProofRequirementBindings) != 1 {
		t.Fatalf("actual owner publication missing: %+v", surfaces)
	}
	binding := surfaces[0].ProofRequirementBindings[0]
	if binding.Validate() != nil || binding.InputReview.DiagnosticSourceContractRef != runtimecontract.RuntimeValidationDiagnosticSourceReviewV1 {
		t.Fatal("source publication not version bound")
	}
	if slices.Contains(surfaces[0].InputTargetRefs, "delivery/production_test.go") || slices.Contains(surfaces[0].InputTargetRefs, "delivery/value.go") || !slices.Contains(surfaces[0].InputTargetRefs, target) {
		t.Fatal("workorch_validation protection or deliverable role lost")
	}
	for _, file := range binding.InputReview.Files {
		if file.TargetRef == "delivery/value.go" {
			t.Fatal("mutable implementation became immutable input")
		}
	}
	for _, source := range binding.InputReview.DiagnosticSources {
		if source.NativeCaseRef == "fixture/delivery/TestProduction" {
			t.Fatal("adjacent execution input became a current-CWI semantic obligation")
		}
	}
	plan := binding.InputReview.ExecutionPlan
	if plan == nil || len(plan.Stages) != 4 || plan.TimeoutMillis != recipe.TimeoutMillis {
		t.Fatal("owner publication lost its complete execution method")
	}
	request := toolchain.CommandRequest{WorkspaceID: "ws", RunID: "run", StepID: "dispatch/op", WorkspaceDeliverableDirectory: root, WorkspaceInternalDirectory: t.TempDir(), ValidationRecipeID: recipe.ID, ValidationRecipes: []runtimecontract.RuntimeValidationRecipe{recipe}, Command: recipe.Command, Args: recipe.Args, TimeoutMillis: recipe.TimeoutMillis, TargetRefs: []string{target}, ValidationScopeTargetRefs: refs, ValidationCheckAttestations: checks, ValidationProofBinding: binding, ManagedValidation: runtimecontract.RuntimeManagedValidation{RuntimeManaged: true, Kind: runtimecontract.RuntimeBlockKindManagedValidationSession}}
	if err := instrumentManagedValidationNativeChecks(&request); err != nil {
		t.Fatal(err)
	}
	executed, executeErr := NewRuntimeAdapter().executeShellProjectScope(context.Background(), request, toolchain.RawScope{WorkspaceID: "ws", RunID: "run", ExecutionKey: "published-method"})
	if executeErr != nil || executed.Conjunction == nil || !executed.Conjunction.Complete {
		t.Fatalf("published method did not actually complete: %v status=%s code=%s", executeErr, executed.Result.Status, executed.Result.FailureCode)
	}
	found := false
	for _, source := range executed.Conjunction.NativeSources {
		found = found || source.NativeCaseRef == "fixture/delivery/TestProduction" && source.InputTargetRef == "delivery/production_test.go" && source.InputContentHash == runtimecontract.RuntimeValidationInputContentHash(files["delivery/production_test.go"])
	}
	if !found {
		t.Fatal("actual project execution lost its adjacent native source")
	}
	for i, method := range plan.Stages {
		stage := executed.Conjunction.Stages[i]
		argv := slices.Clone(stage.Argv[1:])
		if i == 1 || i == 2 {
			if !slices.Contains(method.Instrumentation, "exclude_validation_harness") {
				t.Fatalf("stage %s missing exclude_validation_harness instrumentation: %+v", method.Identity.ID, method)
			}
			if method.Identity != stage.Identity || stage.Argv[0] != method.Command ||
				!slices.Equal(method.Args[:len(method.Args)-1], argv[:len(method.Args)-1]) ||
				!slices.Equal(argv[len(method.Args)-1:], []string{"./delivery/..."}) {
				t.Fatalf("published deliverable stage differs from actual OS execution: %+v / %+v", method, stage)
			}
			continue
		}
		if i == 3 {
			// The plan declares instrumentation by kind. Only owner-private
			// scratch path arguments are added when this operation is prepared.
			argv = slices.DeleteFunc(argv, func(arg string) bool {
				return strings.HasPrefix(arg, "-coverpkg=") || strings.HasPrefix(arg, "-covermode=") || strings.HasPrefix(arg, "-coverprofile=") || strings.HasPrefix(arg, "-exec=")
			})
		}
		if method.Identity != stage.Identity || stage.Argv[0] != method.Command || !slices.Equal(method.Args, argv) {
			t.Fatalf("published stage differs from actual OS execution: %+v / %+v", method, stage)
		}
	}
	writeNativeStructureSource(t, root, "delivery/value.go", strings.Replace(files["delivery/value.go"], "n+7", "n+8", 1))
	current, code := shellInputReview(root, refs, binding)
	if code != "" || current.Hash != binding.InputReview.Hash {
		t.Fatal("legitimate implementation repair changed immutable test subject", code)
	}
	for _, protocol := range []string{"", "unsupported-review-contract"} {
		unsupported := recipe
		unsupported.InputReviewProtocolRef = protocol
		if shellProjectRecipeDeclared(unsupported) {
			t.Fatal("project adapter accepted unreviewed sources")
		}
	}
}

func TestProjectMultiFailureDiagnosticActualSourcesAndBehavior(t *testing.T) {
	for _, scenario := range []string{"final-stage-failure", "changed-cases", "diagnostic-pass", "diagnostic-pass-no-behavior", "diagnostic-missing-subcase", "native-source-channel", "interleaved-output", "large-output", "dynamic-observation", "isolated-overlap", "cancel-overlap", "diagnostic-capacity", "exact", "disjoint", "unobserved", "partial-unobserved", "missing-assertion", "over-capacity", "skip", "drift", "missing-source", "changed-assertion", "additive-input-test", "legacy"} {
		t.Run(scenario, func(t *testing.T) {
			root, internal := t.TempDir(), t.TempDir()
			recipe := isolatedInputRecipe()
			recipe.AdapterRef = modulecommon.ValidationRecipeAdapterProjectMultiFailureDiagnostic
			recipe.InputReviewProtocolRef = runtimecontract.RuntimeValidationInputReviewProtocol
			requirement := shellValidationProofRequirementForTest(t, recipe.ID, "diagnostic-cwi")
			checks, ok := shellValidationCheckAttestations(recipe, requirement)
			if !ok {
				t.Fatal("v8 mapping missing")
			}
			target := shellValidationNativeCheckTargetRef(requirement, checks...)
			files := map[string]string{"go.mod": "module fixture\ngo 1.26\n", "delivery/value.go": "package delivery\nfunc Value() int{return 3}\n", target: fmt.Sprintf("package checks\nimport(\"testing\"; delivery \"fixture/delivery\")\nfunc %s(t *testing.T){if delivery.Value()!=4{t.Fatal(\"WORKORCH_ASSERTION_V1 code=value_mismatch expected=4 actual=3\")}}\n", checks[0].NativeCheckRef), "delivery/value_test.go": "package delivery\nimport \"testing\"\nfunc TestProduction(t *testing.T){if Value()!=4{t.Fatal(\"WORKORCH_ASSERTION_V1 code=value_mismatch expected=4 actual=3\")}}\n"}
			if scenario == "final-stage-failure" {
				files[target] = strings.Replace(files[target], "if delivery.Value()!=4", `if actual:=delivery.Value(); testing.CoverMode()!="" && actual!=4`, 1)
				files["delivery/value_test.go"] = "package delivery\nimport \"testing\"\nfunc TestProduction(t *testing.T){if Value()!=3{t.Fatal(\"wrong fixture\")}}\n"
			}
			if scenario == "native-source-channel" {
				for _, ref := range []string{target, "delivery/value_test.go"} {
					body := strings.Replace(files[ref], `"testing"`, `"testing";"os";"os/exec"`, 1)
					if ref == "delivery/value_test.go" {
						body = strings.Replace(body, `import "testing";"os";"os/exec"`, `import("testing";"os";"os/exec")`, 1)
					}
					body = strings.Replace(body, "(t *testing.T){", "(t *testing.T){if managedNativeSource(t){return};", 1)
					files[ref] = body + managedNativeSourceTestHelper
				}
			}
			if scenario == "dynamic-observation" {
				files["delivery/value_test.go"] = `package delivery
import("testing";"time")
func TestProduction(t *testing.T){
 for i:=0;i<80;i++ { t.Logf("ordinary observation elapsed=%d",time.Now().UnixNano()) }
 if Value()!=4 { t.Fatal("stable expected=4 actual=3") }
}
`
			}
			barrier := ""
			if scenario == "isolated-overlap" || scenario == "cancel-overlap" {
				barrier = t.TempDir()
				files["delivery/value_test.go"] = fmt.Sprintf(`package delivery
import("testing";"os";"path/filepath";"time")
func exercise(t *testing.T,name,other string){
 f,err:=os.OpenFile("source.lock",os.O_CREATE|os.O_EXCL|os.O_WRONLY,0600)
 if err!=nil {t.Fatal("diagnostic workspace was shared")};f.Close();defer os.Remove("source.lock")
 if testing.CoverMode()!="" {
  root:=%q
  if err:=os.WriteFile(filepath.Join(root,name),[]byte("ready"),0600);err!=nil {t.Fatal(err)}
  until:=time.Now().Add(5*time.Second)
  for {if _,err:=os.Stat(filepath.Join(root,other));err==nil {break};if time.Now().After(until){t.Fatal("independent diagnostics did not overlap")};time.Sleep(time.Millisecond)}
 }
 if %t && testing.CoverMode()!="" {for {time.Sleep(time.Millisecond)}}
 if Value()!=4 {t.Fatal("stable original failure")}
}
func TestProduction(t *testing.T){exercise(t,"first","second")}
func TestOther(t *testing.T){exercise(t,"second","first")}
`, barrier, scenario == "cancel-overlap")
			}

			if scenario == "diagnostic-capacity" {
				files["delivery/value_test.go"] = `package delivery
import "testing"
func TestProduction(t *testing.T){
 if testing.CoverMode()!="" {for n:=0;n<80;n++ {t.Errorf("independent failure %d",n)}}
 if Value()!=4 {t.Fatal("stable original failure")}
}
`
			}
			if scenario == "missing-assertion" {
				files["delivery/value_test.go"] = "package delivery\nimport \"testing\"\nfunc TestProduction(t *testing.T){if Value()!=4{t.Fail()}}\n"
			}
			if scenario == "over-capacity" {
				for i := 0; i < 6; i++ {
					files[fmt.Sprintf("delivery/extra%d_test.go", i)] = fmt.Sprintf("package delivery\nimport \"testing\"\nfunc TestExtra%d(t *testing.T){if Value()!=4{t.Fatal(\"extra failure\")}}\n", i)
				}
			}
			if scenario == "interleaved-output" {
				files["delivery/value_test.go"] = strings.Replace(files["delivery/value_test.go"], `import "testing"`, `import("testing";"fmt")`, 1)
				files["delivery/value_test.go"] = strings.Replace(files["delivery/value_test.go"], "if Value()!=4", `t.Log("ordinary source log");fmt.Println("unrelated process output");if Value()!=4`, 1)
			}
			if scenario == "large-output" {
				files["delivery/value_test.go"] = strings.Replace(files["delivery/value_test.go"], `import "testing"`, `import("testing";"strings")`, 1)
				files["delivery/value_test.go"] = strings.Replace(files["delivery/value_test.go"], "if Value()!=4", `for range 600 {t.Log(strings.Repeat("x",4096))};if Value()!=4`, 1)
			}
			if scenario == "additive-input-test" {
				files[target] += "func TestAdditive(t *testing.T){if delivery.Value()!=4{t.Fatal(\"WORKORCH_ASSERTION_V1 code=value_mismatch expected=4 actual=3\")}}\n"
				files["delivery/value_test.go"] = "package delivery\nimport \"testing\"\nfunc TestProduction(t *testing.T){if Value()!=3{t.Fatal(\"wrong fixture\")}}\n"
				if inspection := inspectShellNativeValidationChecks(root, nil, checks); inspection.Code == "" {
					t.Fatal("absent original must not be ready")
				}
			}
			if scenario == "disjoint" {
				files["delivery/other.go"] = "package delivery\nfunc Other() int{return 2}\n"
				files["delivery/value_test.go"] = "package delivery\nimport \"testing\"\nfunc TestProduction(t *testing.T){if Other()!=4{t.Fatal(\"WORKORCH_ASSERTION_V1 code=other_mismatch expected=4 actual=2\")}}\n"
				files["delivery/second_test.go"] = "package delivery\nimport \"testing\"\nfunc TestSecond(t *testing.T){if Value()!=4{t.Fatal(\"WORKORCH_ASSERTION_V1 code=value_mismatch expected=4 actual=3\")}}\n"
			}
			if scenario == "partial-unobserved" {
				files["delivery/unobserved_test.go"] = "package delivery\nimport \"testing\"\nfunc TestUnobserved(t *testing.T){t.Fatal(\"WORKORCH_ASSERTION_V1 code=value_mismatch expected=4 actual=3\")}\n"
			}
			if scenario == "unobserved" {
				files["delivery/value_test.go"] = "package delivery\nimport \"testing\"\nfunc TestProduction(t *testing.T){t.Fatal(\"WORKORCH_ASSERTION_V1 code=value_mismatch expected=4 actual=3\")}\n"
			}
			if scenario == "skip" {
				files["delivery/skip_test.go"] = "package delivery\nimport \"testing\"\nfunc TestSkipped(t *testing.T){t.Skip(\"unfinished\")}\n"
			}
			if scenario == "diagnostic-pass" || scenario == "diagnostic-pass-no-behavior" || scenario == "diagnostic-missing-subcase" {
				files["delivery/value_test.go"] = `package delivery
import "testing"
func TestProduction(t *testing.T){
 t.Run("measured",func(t *testing.T){
  actual:=Value()
  if testing.CoverMode()=="" && actual!=4 {t.Fatalf("expected=4 actual=%d",actual)}
 })
}
`
				if scenario == "diagnostic-pass-no-behavior" {
					files["delivery/value_test.go"] = strings.Replace(files["delivery/value_test.go"], "actual:=Value()", "actual:=3", 1)
				}
				if scenario == "diagnostic-missing-subcase" {
					files["delivery/value_test.go"] = strings.Replace(files["delivery/value_test.go"], " t.Run", " if testing.CoverMode()!=\"\" {return};t.Run", 1)
				}
			}
			if scenario == "changed-cases" {
				files["delivery/value_test.go"] = `package delivery
import "testing"
func TestProduction(t *testing.T){
 t.Run("first",func(t *testing.T){if Value()!=4 {t.Fatal("first failed")}})
 t.Run("second",func(t *testing.T){if actual:=Value(); testing.CoverMode()=="" && actual!=4 {t.Fatal("second failed")}})
}
`
			}
			if scenario == "changed-assertion" {
				files["delivery/value_test.go"] = "package delivery\nimport(\"testing\";\"os\";\"strings\")\nfunc TestProduction(t *testing.T){if Value()!=4{if strings.Contains(os.Getenv(\"GOFLAGS\"),\"-cover\"){t.Fatal(\"changed assertion\")};t.Fatal(\"original assertion\")}}\n"
			}
			var refs []string
			for ref, body := range files {
				writeNativeStructureSource(t, root, ref, body)
				refs = append(refs, ref)
			}
			slices.Sort(refs)
			binding, err := runtimecontract.RuntimeValidationProofRequirementBindingForRecipe(requirement, recipe.ID, checks...)
			if err != nil {
				t.Fatal(err)
			}
			var reviewCode string
			binding.InputReview, reviewCode = shellInputReview(root, refs, binding)
			if binding.InputReview == nil {
				t.Fatal("complete project input not observed", reviewCode)
			}
			// This is a direct owner producer fixture, not a Core binding/credit test.
			if scenario == "drift" {
				writeNativeStructureSource(t, root, target, files[target]+"// changed after review\n")
			}
			if scenario == "missing-source" {
				binding.InputReview.DiagnosticSources = nil
				binding.InputReview.Hash = runtimecontract.StableRuntimeValidationInputReviewSubjectHash(*binding.InputReview, binding)
			}
			if scenario == "legacy" {
				recipe.AdapterRef = modulecommon.ValidationRecipeAdapterProjectFailureDiagnostic
				checks, _ = shellValidationCheckAttestations(recipe, requirement)
			}
			request := toolchain.CommandRequest{WorkspaceID: "ws", RunID: "run", StepID: "dispatch/op", WorkspaceDeliverableDirectory: root, WorkspaceInternalDirectory: internal, ValidationRecipeID: recipe.ID, ValidationRecipes: []runtimecontract.RuntimeValidationRecipe{recipe}, Command: recipe.Command, Args: recipe.Args, TimeoutMillis: 60000, TargetRefs: []string{target}, ValidationScopeTargetRefs: refs, ValidationCheckAttestations: checks, ValidationProofBinding: binding, ManagedValidation: runtimecontract.RuntimeManagedValidation{RuntimeManaged: true, Kind: runtimecontract.RuntimeBlockKindManagedValidationSession}}
			if err := instrumentManagedValidationNativeChecks(&request); err != nil {
				t.Fatal(err)
			}
			executionContext := context.Background()
			var joined chan bool
			if scenario == "cancel-overlap" {
				child, cancel := context.WithCancel(executionContext)
				defer cancel()
				executionContext = child
				joined = make(chan bool, 1)
				go func() {
					timer := time.NewTimer(15 * time.Second)
					defer timer.Stop()
					ticker := time.NewTicker(time.Millisecond)
					defer ticker.Stop()
					for {
						select {
						case <-timer.C:
							cancel()
							joined <- false
							return
						case <-ticker.C:
							_, a := os.Stat(filepath.Join(barrier, "first"))
							_, b := os.Stat(filepath.Join(barrier, "second"))
							if a == nil && b == nil {
								cancel()
								joined <- true
								return
							}
						}
					}
				}()
			}
			result, err := NewRuntimeAdapter().executeShellProjectScope(executionContext, request, toolchain.RawScope{WorkspaceID: "ws", RunID: "run", ExecutionKey: "multi-failure/" + scenario})
			if joined != nil {
				if result.Conjunction == nil {
					t.Fatal("cancelled diagnostic stage history missing")
				}
				if !<-joined {
					t.Fatal("cancellation did not observe both independently running diagnostics")
				}
				isolated := 0
				for _, stage := range result.Conjunction.Stages {
					if stage.DiagnosticIsolationRef != "" {
						isolated++
					}
				}
				if isolated < 2 || result.Result.ValidationFailureDiagnostic != nil {
					t.Fatal("cancelled independent jobs lost joined history or published attribution without complete output storage")
				}
				for _, resource := range result.Result.ValidationResources {
					if resource.Status != "released" {
						t.Fatal("cancelled workspace/process lifetime was not drained")
					}
				}
			}
			if err == nil || result.Conjunction == nil || result.Conjunction.Complete || result.Result.Evidence.Quality == common.EvidenceQualityValid || result.Conjunction.Validate() != nil {
				t.Fatalf("failed project credited or lost: err=%v conjunction=%+v", err, result.Conjunction)
			}
			wantDiagnostic := scenario == "final-stage-failure" || scenario == "diagnostic-pass" || scenario == "changed-assertion" || scenario == "changed-cases" || scenario == "native-source-channel" || scenario == "dynamic-observation" || scenario == "isolated-overlap" || scenario == "interleaved-output" || scenario == "large-output" || scenario == "exact" || scenario == "disjoint" || scenario == "additive-input-test"
			diagnostic := result.Result.ValidationFailureDiagnostic
			if wantDiagnostic {
				if diagnostic == nil || diagnostic.Unavailability != "" {
					t.Fatalf("%s lost complete attribution: %+v", scenario, diagnostic)
				}
			} else if scenario != "legacy" && scenario != "cancel-overlap" {
				if diagnostic == nil || diagnostic.Unavailability == "" || len(diagnostic.TargetRefs) != 0 || diagnostic.Class != runtimecontract.ValidationDiagnosticOutputInconclusive || result.Result.Evidence.Validation == nil {
					t.Fatalf("%s lost explicit diagnostic rejection: %+v", scenario, diagnostic)
				}
				expected := map[string]runtimecontract.RuntimeValidationDiagnosticUnavailability{
					"unobserved": runtimecontract.ValidationDiagnosticBehaviorUnobserved, "partial-unobserved": runtimecontract.ValidationDiagnosticBehaviorUnobserved,
					"missing-assertion": runtimecontract.ValidationDiagnosticAssertionsUnavailable, "over-capacity": runtimecontract.ValidationDiagnosticCapacityExceeded,
					"skip": runtimecontract.ValidationDiagnosticSourcesUnavailable, "drift": runtimecontract.ValidationDiagnosticInputChanged, "missing-source": runtimecontract.ValidationDiagnosticInputChanged,
					"diagnostic-pass-no-behavior": runtimecontract.ValidationDiagnosticBehaviorUnobserved,
					"diagnostic-missing-subcase":  runtimecontract.ValidationDiagnosticReproductionUnavailable,
					"diagnostic-capacity":         runtimecontract.ValidationDiagnosticCapacityExceeded,
					"cancel-overlap":              runtimecontract.ValidationDiagnosticExecutionUnavailable,
				}[scenario]
				if scenario == "diagnostic-capacity" && diagnostic.OwnerCode != "validation_failure_assertion_count_exceeded" {
					t.Fatalf("independent capacity lost exact owner cause: %+v", diagnostic)
				}
				if diagnostic.Unavailability != expected {
					t.Fatalf("%s misclassified cause: got=%s want=%s", scenario, diagnostic.Unavailability, expected)
				}
			} else if diagnostic != nil {
				t.Fatalf("legacy fixture unexpectedly attributed: %+v", diagnostic)
			}
			if scenario == "partial-unobserved" {
				attributed := 0
				for _, stage := range result.Conjunction.Stages {
					if stage.DiagnosticSourceRef != "" {
						attributed++
					}
				}
				if attributed != 1 || !reflect.DeepEqual(result.Conjunction.BehaviorTargetRefs, []string{"delivery/value.go"}) || result.Result.Evidence.Validation == nil {
					t.Fatal("later unknown erased real earlier source attribution")
				}
				if err := runtimecontract.ValidateRuntimeValidationDiagnosticFailureObservation(result.Result.Evidence.Validation, binding, refs, nil, nil); err != nil {
					t.Fatal("partial historical source facts cannot be preserved", err)
				}
			}
			if wantDiagnostic {
				feedback := runtimecontract.ProjectRuntimeValidationExecutionFeedback(result.Result.Evidence.Validation)
				if scenario != "final-stage-failure" && scenario != "additive-input-test" && len(feedback.FailedSourceInputs) == 0 || feedback.SourceInputFailure != "" || feedback.Validate() != nil {
					t.Fatal("new failure lost the applicable adjacent source body")
				}
				for _, file := range feedback.FailedSourceInputs {
					if file.Content != files[file.TargetRef] || file.ContentHash != runtimecontract.RuntimeValidationInputContentHash(files[file.TargetRef]) {
						t.Fatal("failure feedback rewrote original source bytes")
					}
				}
				if len(feedback.FailedSourceInputs) != 0 {
					changed := result.Result.Evidence.Validation.Clone()
					changed.ExecutionConjunction.FailedSourceInputs[0].Content += "\nchanged"
					if runtimecontract.ValidateRuntimeValidationDiagnosticExecution(changed, binding, refs) == nil {
						t.Fatal("failed source body drift admitted")
					}
					missing := result.Result.Evidence.Validation.Clone()
					missing.ExecutionConjunction.FailedSourceInputs = nil
					if runtimecontract.ValidateRuntimeValidationDiagnosticExecution(missing, binding, refs) == nil {
						t.Fatal("missing applicable failed source body admitted")
					}
					missing.ExecutionConjunction.SourceInputFailure = "validation_failure_input_capacity_exceeded"
					incomplete := runtimecontract.ProjectRuntimeValidationExecutionFeedback(&missing)
					if !incomplete.FailureDetailsIncomplete || incomplete.SourceInputFailure == "" || len(incomplete.FailedChecks) == 0 {
						t.Fatal("explicit source omission hid the known original failure")
					}
				}
				wantTargets := []string{"delivery/value.go"}
				if scenario == "disjoint" {
					wantTargets = []string{"delivery/other.go", "delivery/value.go"}
				}
				if result.Result.Evidence.Validation == nil || result.Result.Evidence.Validation.ObservationProtocolRef != shellProjectMultiFailureDiagnosticProtocolRef || result.Result.Evidence.Validation.ExecutionConjunction == nil || !reflect.DeepEqual(result.Result.Evidence.Validation.ExecutionConjunction, result.Conjunction) {
					t.Fatal("receipt projection dropped source-specific conjunction or downgraded protocol")
				}
				wantStages := 3
				diagnosticStart, origin := 2, "project-test"
				if scenario == "disjoint" || scenario == "isolated-overlap" {
					wantStages = 4
				}
				if scenario == "final-stage-failure" {
					wantStages, diagnosticStart, origin = 4, 4, "reviewed-cwi-behavior"
				}
				if scenario == "additive-input-test" {
					wantStages, diagnosticStart, origin = 6, 4, "reviewed-cwi-behavior"
				}
				if len(result.Conjunction.Stages) != wantStages || !reflect.DeepEqual(result.Result.ValidationFailureDiagnostic.TargetRefs, wantTargets) || !reflect.DeepEqual(result.Conjunction.BehaviorTargetRefs, wantTargets) {
					t.Fatal("missing independent source attribution")
				}
				if scenario == "final-stage-failure" {
					stage := result.Conjunction.Stages[3]
					if stage.DiagnosticSourceRef == "" || stage.DiagnosticOriginStageID != "reviewed-cwi-behavior" ||
						stage.DiagnosticIsolationRef != "" ||
						stage.DiagnosticReproduction != runtimecontract.ValidationReproductionDirectOrigin ||
						!reflect.DeepEqual(stage.BehaviorTargetRefs, wantTargets) ||
						stage.Stdout.Storage == nil || stage.Stdout.Storage.Reference == "" {
						t.Fatalf("final-stage-failure direct_origin facts invalid: %+v", stage)
					}
				}
				failureObs := runtimecontract.RuntimeValidationFailureObservation{
					DiagnosticClass:     result.Result.ValidationFailureDiagnostic.Class,
					CandidateTargetRefs: slices.Clone(result.Result.ValidationFailureDiagnostic.TargetRefs),
					DiagnosticHash:      runtimecontract.StableRuntimeValidationFailureObservationDiagnosticHash(*result.Result.ValidationFailureDiagnostic, refs),
				}
				if err := runtimecontract.ValidateRuntimeValidationDiagnosticFailureObservation(result.Result.Evidence.Validation, binding, refs, &failureObs, result.Result.ValidationFailureDiagnostic); err != nil {
					t.Fatalf("%s rejected by orchestrator receipt failure observation contract: %v", scenario, err)
				}
				for _, stage := range result.Conjunction.Stages[diagnosticStart:] {
					wantRelation := runtimecontract.ValidationReproductionExact
					for _, source := range result.Conjunction.NativeSources {
						if source.SourceRef == stage.DiagnosticSourceRef && source.NativeCaseRef == "fixture/delivery/TestProduction" {
							if scenario == "changed-assertion" || scenario == "changed-cases" {
								wantRelation = runtimecontract.ValidationReproductionChanged
							}
							if scenario == "diagnostic-pass" {
								wantRelation = runtimecontract.ValidationReproductionAbsent
							}
						}
					}
					if stage.DiagnosticReproduction != wantRelation {
						t.Fatalf("diagnostic relation lost: %s != %s", stage.DiagnosticReproduction, wantRelation)
					}

					wantSourceTargets := []string{"delivery/value.go"}
					if scenario == "disjoint" {
						for _, source := range result.Conjunction.NativeSources {
							if source.SourceRef == stage.DiagnosticSourceRef && source.NativeCaseRef == "fixture/delivery/TestProduction" {
								wantSourceTargets = []string{"delivery/other.go"}
							}
						}
					}
					if stage.DiagnosticSourceRef == "" || stage.DiagnosticIsolationRef == "" || stage.DiagnosticOriginStageID != origin || !reflect.DeepEqual(stage.BehaviorTargetRefs, wantSourceTargets) || stage.Stdout.Storage == nil || stage.Stdout.Storage.Reference == "" {
						t.Fatal("source-specific real behavior/raw fact missing")
					}
				}
			}
			if scenario == "large-output" {
				stage := result.Conjunction.Stages[1]
				if !stage.Stdout.Complete || stage.Stdout.SavedBytes < 2000000 || stage.Stdout.Storage == nil {
					t.Fatal("late failure raw incomplete")
				}
				store, err := openShellProjectRawStore(internal)
				if err != nil {
					t.Fatal(err)
				}
				defer store.Close()
				raw, err := store.Read(context.Background(), toolchain.RawScope{WorkspaceID: "ws", RunID: "run", ExecutionKey: "multi-failure/" + scenario, StageID: stage.Identity.ID, Stream: "stdout"}, stage.Stdout.Storage.Reference)
				if err != nil || !strings.Contains(string(raw.Raw[65536:]), "value_mismatch expected=4 actual=3") {
					t.Fatal("late assertion lost", err)
				}
			}
			failureIndex, failureStage := 1, "project-test"
			if scenario == "final-stage-failure" || scenario == "additive-input-test" {
				failureIndex, failureStage = 3, "reviewed-cwi-behavior"
				for _, stage := range result.Conjunction.Stages[:3] {
					if stage.ExitCode != 0 || stage.KnownFailure || !stage.TerminalComplete {
						t.Fatal("final-stage fixture failed before the exact instrumented check")
					}
				}
			}
			if result.Conjunction.Stages[failureIndex].Identity.ID != failureStage || !result.Conjunction.Stages[failureIndex].KnownFailure {
				t.Fatal("original failure erased")
			}
		})
	}
}

// The diagnostic shares the original operation context; cancellation must not
// be reported as a timeout or change the known original execution failure.
func TestProjectMultiFailureDiagnosticContextDisposition(t *testing.T) {
	for _, timeout := range []bool{false, true} {
		var ctx context.Context
		if timeout {
			var cancel context.CancelFunc
			ctx, cancel = context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
			defer cancel()
		} else {
			var cancel context.CancelFunc
			ctx, cancel = context.WithCancel(context.Background())
			cancel()
		}
		baseline := toolchain.CommandResult{ValidationObservation: &runtimecontract.RuntimeValidationObservation{FailedChecks: []string{"native"}}}
		stages, _, got := runShellProjectMultiFailureDiagnostic(ctx, t.TempDir(), nil, toolchain.CommandRequest{}, &golang.ProjectStageFact{ID: "project-test", ExitCode: 1}, 2, baseline)
		want := runtimecontract.ValidationDiagnosticExecutionUnavailable
		if timeout {
			want = runtimecontract.ValidationDiagnosticDeadlineExceeded
		}
		if got == nil || got.ValidationFailureDiagnostic == nil || got.ValidationFailureDiagnostic.Unavailability != want || got.ValidationFailureDiagnostic.ExitCode != 1 || len(stages) != 0 || !reflect.DeepEqual(got.ValidationObservation.FailedChecks, baseline.ValidationObservation.FailedChecks) {
			t.Fatalf("timeout=%t lost exact disposition: %+v", timeout, got)
		}
	}
}

func TestProjectMultiFailureProtectedInputAssertionCapacityAttribution(t *testing.T) {
	for _, tc := range []struct {
		name           string
		inProtected    bool
		wantTargetType string
	}{
		{name: "protected_input_overflow", inProtected: true, wantTargetType: runtimecontract.ValidationEvidenceTargetValidationInput},
		{name: "deliverable_test_overflow", inProtected: false, wantTargetType: runtimecontract.ValidationEvidenceTargetValidationOutput},
	} {
		t.Run(tc.name, func(t *testing.T) {
			recipe, requirement, _ := conjunctiveSourceRequirement(t)
			recipe.AdapterRef = modulecommon.ValidationRecipeAdapterProjectMultiFailureDiagnostic
			checks, ok := shellValidationCheckAttestations(recipe, requirement)
			if !ok || len(checks) < 2 {
				t.Fatalf("expected multi-check attestations, got %d", len(checks))
			}
			root, internal := t.TempDir(), t.TempDir()
			target := shellValidationNativeCheckTargetRef(requirement, checks...)
			protectedFailBody := `if delivery.Compute(4) != 11 { t.Fatal("wrong") }`
			deliverableTestBody := "package delivery\nimport \"testing\"\nfunc TestProduction(t *testing.T) { if Compute(4) != 11 { t.Fatal(\"short failure\") } }\n"
			if tc.inProtected {
				protectedFailBody = `if delivery.Compute(4) == 11 { t.Fatalf("unbounded diff:\n%s", strings.Repeat("d", 17000)) }`
				deliverableTestBody = "package delivery\nimport \"testing\"\nfunc TestProduction(t *testing.T) { if Compute(4) != 11 { t.Fatal(\"wrong\") } }\n"
			} else {
				deliverableTestBody = "package delivery\nimport (\"testing\"; \"strings\")\nfunc TestProduction(t *testing.T) { if Compute(4) == 11 { t.Fatalf(\"deliverable overflow:\\n%s\", strings.Repeat(\"d\", 17000)) } }\n"
			}
			var src strings.Builder
			src.WriteString("package checks\nimport (\"testing\"; \"strings\"; delivery \"fixture/delivery\")\nvar _ = strings.Repeat\n")
			for i, c := range checks {
				if i == 0 {
					fmt.Fprintf(&src, "func %s(t *testing.T) { %s }\n", c.NativeCheckRef, protectedFailBody)
				} else {
					fmt.Fprintf(&src, "func %s(t *testing.T) { if delivery.Compute(4) != 11 { t.Fatal(\"ok\") } }\n", c.NativeCheckRef)
				}
			}
			files := map[string]string{
				"go.mod":                 "module fixture\ngo 1.26\n",
				"delivery/value.go":      "package delivery\nfunc Compute(v int) int { return v + 7 }\n",
				"delivery/value_test.go": deliverableTestBody,
				target:                   src.String(),
			}
			var refs []string
			for ref, body := range files {
				writeNativeStructureSource(t, root, ref, body)
				refs = append(refs, ref)
			}
			slices.Sort(refs)
			manifest := shellTestWorkspaceManifestBinding("cap-attr-"+tc.name, refs)
			surfaces := shellValidationSurfaces([]runtimecontract.RuntimeValidationRecipe{recipe}, []runtimecontract.RuntimeValidationRecipe{recipe}, []runtimecontract.RuntimeValidationRecipe{recipe}, []runtimecontract.RuntimeValidationProofRequirement{requirement}, manifest, "policy", root)
			if len(surfaces) != 1 || len(surfaces[0].ProofRequirementBindings) != 1 {
				t.Fatalf("missing binding: %+v", surfaces)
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
			execCtx := runtimecontract.RuntimeOperationExecutionContext{
				WorkspaceID: "ws", RunID: "run", DispatchID: "dispatch", OperationID: "op",
				WorkspaceDeliverableDirectory: root, WorkspaceInternalDirectory: internal,
				Execution: runtimecontract.RuntimeOperationExecutionEnvelope{
					ExecutionKey: runtimecontract.StableRuntimeOperationExecutionKey("ws", "run", "dispatch", "op"),
					Fence:        1, OperationHash: "op-hash", AuthorityHash: "auth-hash",
					ExpectedEffectScope: runtimecontract.RuntimeEffectEphemeralSession, IdempotencyClass: runtimecontract.RuntimeOperationIdempotencyAtMostOnce,
				},
			}
			got, err := NewRuntimeAdapter().executeShellProjectConjunction(context.Background(), req, execCtx)
			if err == nil || got.Result.ValidationFailureDiagnostic == nil {
				t.Fatalf("expected failure diagnostic, err=%v got=%+v", err, got.Result)
			}
			diag := got.Result.ValidationFailureDiagnostic
			if diag.Unavailability != runtimecontract.ValidationDiagnosticCapacityExceeded || diag.OwnerCode != "validation_failure_assertion_body_exceeded" {
				t.Fatalf("unexpected unavailability/code: %+v", diag)
			}
			if diag.RecommendedEvidenceTargetType != tc.wantTargetType {
				t.Fatalf("RecommendedEvidenceTargetType = %q, want %q (locations=%+v)", diag.RecommendedEvidenceTargetType, tc.wantTargetType, diag.FailureLocations)
			}
			wantLoc := target
			if !tc.inProtected {
				wantLoc = "delivery/value_test.go"
			}
			if len(diag.FailureLocations) != 1 || diag.FailureLocations[0].TargetRef != wantLoc {
				t.Fatalf("unexpected FailureLocations: %+v (want %q)", diag.FailureLocations, wantLoc)
			}
			if len(got.Result.ValidationObservation.CheckFailures) != 0 {
				t.Fatalf("truncated assertion leaked into CheckFailures: %+v", got.Result.ValidationObservation.CheckFailures)
			}
		})
	}
}

func TestProjectMultiFailureProtectedInputOverflowMaskingAndBaselineBoundary(t *testing.T) {
	t.Run("over16_protected_dedup_and_cap", func(t *testing.T) {
		recipe, requirement, _ := conjunctiveSourceRequirement(t)
		recipe.AdapterRef = modulecommon.ValidationRecipeAdapterProjectMultiFailureDiagnostic
		checks, ok := shellValidationCheckAttestations(recipe, requirement)
		if !ok || len(checks) < 2 {
			t.Fatalf("expected multi-check attestations, got %d", len(checks))
		}
		root, internal := t.TempDir(), t.TempDir()
		target := shellValidationNativeCheckTargetRef(requirement, checks...)

		var src strings.Builder
		src.WriteString("package checks\nimport (\"testing\"; delivery \"fixture/z_deliverable\")\n")
		for i, c := range checks {
			if i == 0 {
				fmt.Fprintf(&src, "func %s(t *testing.T) {\n", c.NativeCheckRef)
				// Emit >16 repeated loop errors on one line PLUS 66 distinct lines so detail
				// limit (64) overflows in the protected package only.
				fmt.Fprintf(&src, "\tfor rep := 0; rep < 3; rep++ { t.Errorf(\"dup-line\") }\n")
				for k := 0; k < 66; k++ {
					fmt.Fprintf(&src, "\tif delivery.Compute(4) == 11 { t.Errorf(\"prot-err-%02d\") }\n", k)
				}
				src.WriteString("}\n")
			} else {
				fmt.Fprintf(&src, "func %s(t *testing.T) { if delivery.Compute(4) != 11 { t.Fatal(\"ok\") } }\n", c.NativeCheckRef)
			}
		}
		files := map[string]string{
			"go.mod":                      "module fixture\ngo 1.26\n",
			"z_deliverable/value.go":      "package delivery\nfunc Compute(v int) int { return v + 7 }\n",
			"z_deliverable/value_test.go": "package delivery\nimport \"testing\"\nfunc TestDeliverablePass(t *testing.T) { if Compute(4) != 11 { t.Fatal(\"pass\") } }\n",
			target:                        src.String(),
		}
		var refs []string
		for ref, body := range files {
			writeNativeStructureSource(t, root, ref, body)
			refs = append(refs, ref)
		}
		slices.Sort(refs)
		manifest := shellTestWorkspaceManifestBinding("cap-dedup", refs)
		surfaces := shellValidationSurfaces([]runtimecontract.RuntimeValidationRecipe{recipe}, []runtimecontract.RuntimeValidationRecipe{recipe}, []runtimecontract.RuntimeValidationRecipe{recipe}, []runtimecontract.RuntimeValidationProofRequirement{requirement}, manifest, "policy", root)
		if len(surfaces) != 1 || len(surfaces[0].ProofRequirementBindings) != 1 {
			t.Fatalf("missing binding: %+v", surfaces)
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
		execCtx := runtimecontract.RuntimeOperationExecutionContext{
			WorkspaceID: "ws", RunID: "run", DispatchID: "dispatch", OperationID: "op",
			WorkspaceDeliverableDirectory: root, WorkspaceInternalDirectory: internal,
			Execution: runtimecontract.RuntimeOperationExecutionEnvelope{
				ExecutionKey: runtimecontract.StableRuntimeOperationExecutionKey("ws", "run", "dispatch", "op"),
				Fence:        1, OperationHash: "op-hash", AuthorityHash: "auth-hash",
				ExpectedEffectScope: runtimecontract.RuntimeEffectEphemeralSession, IdempotencyClass: runtimecontract.RuntimeOperationIdempotencyAtMostOnce,
			},
		}
		got, err := NewRuntimeAdapter().executeShellProjectConjunction(context.Background(), req, execCtx)
		if err == nil || got.Result.ValidationFailureDiagnostic == nil {
			t.Fatalf("expected failure diagnostic, err=%v got=%+v", err, got.Result)
		}
		diag := got.Result.ValidationFailureDiagnostic
		if diag.Unavailability != runtimecontract.ValidationDiagnosticCapacityExceeded || diag.OwnerCode != "validation_failure_assertion_count_exceeded" {
			t.Fatalf("unexpected diagnostic: %+v", diag)
		}
		if diag.RecommendedEvidenceTargetType != runtimecontract.ValidationEvidenceTargetValidationInput {
			t.Fatalf("pure protected count overflow should recommend validation_input, got %q", diag.RecommendedEvidenceTargetType)
		}
		if len(diag.FailureLocations) != runtimecontract.RuntimeValidationFailureLocationMaxCount {
			t.Fatalf("expected %d capped failure locations, got %d", runtimecontract.RuntimeValidationFailureLocationMaxCount, len(diag.FailureLocations))
		}
		seen := map[runtimecontract.RuntimeValidationFailureLocation]struct{}{}
		for _, loc := range diag.FailureLocations {
			if _, dup := seen[loc]; dup {
				t.Fatalf("duplicate FailureLocation leaked: %+v", loc)
			}
			seen[loc] = struct{}{}
		}
	})

	t.Run("mixed_over16_protected_and_deliverable_stays_validation_output", func(t *testing.T) {
		recipe, requirement, _ := conjunctiveSourceRequirement(t)
		checks, ok := shellValidationCheckAttestations(recipe, requirement)
		if !ok || len(checks) == 0 {
			t.Fatalf("expected check attestations")
		}
		target := shellValidationNativeCheckTargetRef(requirement, checks...)
		req := toolchain.CommandRequest{ValidationCheckAttestations: checks}

		// Build 18 protected locations sorting BEFORE z_deliverable/value_test.go so
		// truncation to 16 entries drops z_deliverable/value_test.go.
		var locs []runtimecontract.RuntimeValidationFailureLocation
		for i := 0; i < 18; i++ {
			locs = append(locs, runtimecontract.RuntimeValidationFailureLocation{TargetRef: target, Line: i + 1, Message: fmt.Sprintf("err-%02d", i)})
		}
		pureBaseline := toolchain.CommandResult{
			ValidationObservation:        &runtimecontract.RuntimeValidationObservation{FailureDetailsTruncated: true},
			ValidationFailureDetailIssue: &toolchain.FailureDetailIssue{Code: "validation_failure_assertion_count_exceeded", Capacity: true},
		}
		if !shellIsProtectedInputAssertionCapacityOverflow(runtimecontract.ValidationDiagnosticCapacityExceeded, "validation_failure_assertion_count_exceeded", pureBaseline, req, locs, context.Background()) {
			t.Fatal("pure >16 protected locations should attribute to validation_input")
		}

		// Adding a deliverable location at the end (19th, beyond display cap 16) OR in
		// untruncated overflowTargetRefs must force fail-closed validation_output.
		mixedLocs := append(slices.Clone(locs), runtimecontract.RuntimeValidationFailureLocation{TargetRef: "z_deliverable/value_test.go", Line: 9, Message: "deliverable"})
		if len(finalizeShellValidationFailureLocations(mixedLocs)) != runtimecontract.RuntimeValidationFailureLocationMaxCount {
			t.Fatal("expected display locations to cap at 16")
		}
		if shellIsProtectedInputAssertionCapacityOverflow(runtimecontract.ValidationDiagnosticCapacityExceeded, "validation_failure_assertion_count_exceeded", pureBaseline, req, mixedLocs, context.Background()) {
			t.Fatal("mixed >16 protected + deliverable in untruncated locations must stay validation_output")
		}
		overflowMapBaseline := toolchain.CommandResult{
			ValidationObservation: &runtimecontract.RuntimeValidationObservation{FailureDetailsTruncated: true},
			ValidationFailureDetailIssue: &toolchain.FailureDetailIssue{
				Code:               "validation_failure_assertion_count_exceeded",
				Capacity:           true,
				OverflowTargetRefs: map[string]struct{}{target: {}, "z_deliverable/value_test.go": {}},
			},
		}
		if shellIsProtectedInputAssertionCapacityOverflow(runtimecontract.ValidationDiagnosticCapacityExceeded, "validation_failure_assertion_count_exceeded", overflowMapBaseline, req, locs, context.Background()) {
			t.Fatal("deliverable target in overflowTargetRefs must force validation_output")
		}
	})

	t.Run("baseline_untruncated_blocks_validation_input_attribution", func(t *testing.T) {
		recipe, requirement, _ := conjunctiveSourceRequirement(t)
		checks, ok := shellValidationCheckAttestations(recipe, requirement)
		if !ok || len(checks) == 0 {
			t.Fatalf("expected check attestations")
		}
		target := shellValidationNativeCheckTargetRef(requirement, checks...)
		req := toolchain.CommandRequest{ValidationCheckAttestations: checks}
		locs := []runtimecontract.RuntimeValidationFailureLocation{{TargetRef: target, Line: 10, Message: "overflow"}}
		baseline := toolchain.CommandResult{
			ValidationObservation:        &runtimecontract.RuntimeValidationObservation{FailureDetailsTruncated: false},
			ValidationFailureDetailIssue: &toolchain.FailureDetailIssue{Code: "validation_failure_assertion_body_exceeded", Capacity: true},
		}
		if shellIsProtectedInputAssertionCapacityOverflow(runtimecontract.ValidationDiagnosticCapacityExceeded, "validation_failure_assertion_body_exceeded", baseline, req, locs, context.Background()) {
			t.Fatal("baseline with FailureDetailsTruncated=false must never recommend validation_input")
		}
		// Positive control: once FailureDetailsTruncated=true, protected location is attributed.
		baseline.ValidationObservation.FailureDetailsTruncated = true
		if !shellIsProtectedInputAssertionCapacityOverflow(runtimecontract.ValidationDiagnosticCapacityExceeded, "validation_failure_assertion_body_exceeded", baseline, req, locs, context.Background()) {
			t.Fatal("baseline with FailureDetailsTruncated=true and protected location should recommend validation_input")
		}
	})
}

func TestProjectMultiFailureStage3SingleSourceReuseGuardrails(t *testing.T) {
	recipe, requirement, _ := conjunctiveSourceRequirement(t)
	recipe.AdapterRef = modulecommon.ValidationRecipeAdapterProjectMultiFailureDiagnostic
	recipe.InputReviewProtocolRef = runtimecontract.RuntimeValidationInputReviewProtocol
	checks, ok := shellValidationCheckAttestations(recipe, requirement)
	if !ok || len(checks) == 0 {
		t.Fatal("expected check attestations")
	}
	pkgPath := filepath.Dir(shellValidationNativeCheckTargetRef(requirement, checks...))
	target := shellValidationNativeCheckTargetRef(requirement, checks...)

	setupEnv := func(t *testing.T, extraNativeTestInStdout bool, withBehaviorTargets bool, sourcesUnchanged bool) (string, toolchain.CommandRequest, golang.ProjectStageFact, toolchain.CommandResult) {
		t.Helper()
		root := t.TempDir()
		var src strings.Builder
		src.WriteString("package checks\nimport (\"testing\"; delivery \"fixture/delivery\")\n")
		for i, c := range checks {
			if i == 0 {
				fmt.Fprintf(&src, "func %s(t *testing.T) { if delivery.V() != 2 { t.Fatal(\"WORKORCH_ASSERTION_V1 code=mismatch expected=2 actual=1\") } }\n", c.NativeCheckRef)
			} else {
				fmt.Fprintf(&src, "func %s(t *testing.T) { if delivery.V() != 1 { t.Fatal(\"ok\") } }\n", c.NativeCheckRef)
			}
		}
		files := map[string]string{
			"go.mod":          "module fixture\ngo 1.26\n",
			"delivery/val.go": "package delivery\nfunc V() int { return 1 }\n",
			target:            src.String(),
		}
		var refs []string
		for rel, body := range files {
			writeNativeStructureSource(t, root, rel, body)
			refs = append(refs, rel)
		}
		slices.Sort(refs)
		manifest := shellTestWorkspaceManifestBinding("stage3-reuse-manifest", refs)
		surfaces := shellValidationSurfaces([]runtimecontract.RuntimeValidationRecipe{recipe}, []runtimecontract.RuntimeValidationRecipe{recipe}, []runtimecontract.RuntimeValidationRecipe{recipe}, []runtimecontract.RuntimeValidationProofRequirement{requirement}, manifest, "policy", root)
		if len(surfaces) != 1 || len(surfaces[0].ProofRequirementBindings) != 1 {
			t.Fatalf("unexpected surfaces: %+v", surfaces)
		}
		binding := surfaces[0].ProofRequirementBindings[0]
		request := toolchain.CommandRequest{
			WorkspaceDeliverableDirectory: root,
			ValidationRecipeID:            recipe.ID,
			ValidationRecipes:             []runtimecontract.RuntimeValidationRecipe{recipe},
			Command:                       "go", Args: []string{"test", "-json", "-count=1", "-run", "^(" + checks[0].NativeCheckRef + ")$", "./" + pkgPath}, TimeoutMillis: 60000,
			TargetRefs: []string{target}, ValidationScopeTargetRefs: refs, ValidationCheckAttestations: checks,
			ValidationProofBinding:  binding,
			ValidationNativeSources: binding.InputReview.DiagnosticSources,
		}
		sourceHash, err := shellProjectSourceSetHash(root)
		if err != nil {
			t.Fatal(err)
		}

		stdout := newShellProjectRawBuffer()
		_, _ = fmt.Fprintf(stdout, `{"Action":"run","Package":"fixture/%s","Test":"%s"}`+"\n", pkgPath, checks[0].NativeCheckRef)
		_, _ = fmt.Fprintf(stdout, `{"Action":"output","Package":"fixture/%s","Test":"%s","Output":"=== RUN   %s\n"}`+"\n", pkgPath, checks[0].NativeCheckRef, checks[0].NativeCheckRef)
		_, _ = fmt.Fprintf(stdout, `{"Action":"output","Package":"fixture/%s","Test":"%s","Output":"    %s:10: WORKORCH_ASSERTION_V1 code=mismatch expected=2 actual=1\n"}`+"\n", pkgPath, checks[0].NativeCheckRef, filepath.Base(target))
		_, _ = fmt.Fprintf(stdout, `{"Action":"fail","Package":"fixture/%s","Test":"%s","Elapsed":0.01}`+"\n", pkgPath, checks[0].NativeCheckRef)
		if extraNativeTestInStdout {
			_, _ = fmt.Fprintf(stdout, `{"Action":"run","Package":"fixture/%s","Test":"TestExtraSibling"}`+"\n", pkgPath)
			_, _ = fmt.Fprintf(stdout, `{"Action":"pass","Package":"fixture/%s","Test":"TestExtraSibling","Elapsed":0.01}`+"\n", pkgPath)
		}
		_, _ = fmt.Fprintf(stdout, `{"Action":"fail","Package":"fixture/%s","Elapsed":0.02}`+"\n", pkgPath)

		original := golang.ProjectStageFact{
			ID: "reviewed-cwi-behavior", ExitCode: 1, Started: true, KnownFailure: true, TerminalComplete: true,
			Stdout: golang.F_shellProjectRawBufferFact(stdout), Stderr: golang.F_shellProjectRawBufferFact(newShellProjectRawBuffer()),
			SourceBefore: sourceHash, SourceAfter: sourceHash,
		}
		baseline := shellBaseOutput(request, "go", request.Args, root, "", "go")
		baseline.Status, baseline.ExitCode = "failed", 1
		baseline.Stdout = string(original.Stdout.Raw)
		attachShellValidationObservation(&baseline, "go", request.Args, recipe.ID, true)
		attachShellValidationCheckFailures(&baseline, request)
		baseline.ValidationSourcesUnchanged = sourcesUnchanged
		if withBehaviorTargets {
			baseline.WorkspaceBehaviorTargetRefs = []string{"delivery/val.go"}
		}
		return root, request, original, baseline
	}

	t.Run("single_source_stage3_reuses_directly_even_under_tight_budget", func(t *testing.T) {
		root, request, original, baseline := setupEnv(t, false, true, true)
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		stages, specs, diagRes := runShellProjectMultiFailureDiagnostic(ctx, root, nil, request, &original, 4, baseline)
		if len(stages) != 0 || len(specs) != 0 || diagRes == nil || diagRes.ValidationFailureDiagnostic != nil {
			t.Fatalf("expected direct Stage 3 reuse without diagnostic rerun/unavailability, got stages=%d diag=%+v", len(stages), diagRes)
		}
		if original.DiagnosticSourceRef == "" || original.DiagnosticOriginStageID != "reviewed-cwi-behavior" ||
			original.DiagnosticIsolationRef != "" ||
			original.DiagnosticReproduction != runtimecontract.ValidationReproductionDirectOrigin ||
			!reflect.DeepEqual(original.BehaviorTargetRefs, []string{"delivery/val.go"}) {
			t.Fatalf("missing direct_origin attribution on reused Stage 3: %+v", original)
		}
		if !reflect.DeepEqual(diagRes.WorkspaceBehaviorTargetRefs, []string{"delivery/val.go"}) {
			t.Fatalf("lost Stage 3 behavior targets: %+v", diagRes.WorkspaceBehaviorTargetRefs)
		}
	})

	t.Run("other_package_event_does_not_reuse_stage3", func(t *testing.T) {
		root, request, original, baseline := setupEnv(t, false, true, true)
		extra := append([]byte(nil), original.Stdout.Raw...)
		extra = append(extra, []byte(`{"Action":"pass","Package":"fixture/other","Elapsed":0.01}`+"\n")...)
		rawBuf := newShellProjectRawBuffer()
		_, _ = rawBuf.Write(extra)
		original.Stdout = golang.F_shellProjectRawBufferFact(rawBuf)
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		stages, _, diagRes := runShellProjectMultiFailureDiagnostic(ctx, root, nil, request, &original, 4, baseline)
		if len(stages) != 0 || diagRes == nil || diagRes.ValidationFailureDiagnostic == nil ||
			diagRes.ValidationFailureDiagnostic.Unavailability != runtimecontract.ValidationDiagnosticDeadlineExceeded {
			t.Fatalf("expected tight-budget fallback to deadline_exceeded when other package event is present, got stages=%d diagRes=%+v", len(stages), diagRes)
		}
	})

	t.Run("incomplete_stage3_fact_does_not_reuse", func(t *testing.T) {
		_, request, baseOriginal, baseline := setupEnv(t, false, true, true)
		want, ok := shellProjectMultiFailedCases(baseOriginal, request.ValidationNativeSources)
		if !ok {
			t.Fatal("expected valid base Stage 3 failed cases")
		}
		for _, tc := range []struct {
			name   string
			mutate func(*golang.ProjectStageFact)
		}{
			{name: "timed_out", mutate: func(s *golang.ProjectStageFact) { s.TimedOut = true }},
			{name: "stdout_incomplete", mutate: func(s *golang.ProjectStageFact) { s.Stdout.Complete = false }},
			{name: "source_changed", mutate: func(s *golang.ProjectStageFact) { s.SourceAfter = "different-hash" }},
		} {
			t.Run(tc.name, func(t *testing.T) {
				mutated := baseOriginal
				tc.mutate(&mutated)
				if shellProjectStage3SingleFailedSourceReusable(&mutated, request.ValidationNativeSources, want, baseline, true) {
					t.Fatalf("expected incomplete Stage 3 (%s) not to be reusable", tc.name)
				}
			})
		}
	})

	for _, tc := range []struct {
		name             string
		extraSiblingTest bool
		withBehavior     bool
		sourcesUnchanged bool
	}{
		{name: "multi_source_stage3_does_not_bypass_isolated_diagnostic", extraSiblingTest: true, withBehavior: true, sourcesUnchanged: true},
		{name: "missing_stage3_behavior_does_not_reuse_without_observation", extraSiblingTest: false, withBehavior: false, sourcesUnchanged: true},
		{name: "changed_sources_does_not_reuse_stage3", extraSiblingTest: false, withBehavior: true, sourcesUnchanged: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root, request, original, baseline := setupEnv(t, tc.extraSiblingTest, tc.withBehavior, tc.sourcesUnchanged)
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			stages, _, diagRes := runShellProjectMultiFailureDiagnostic(ctx, root, nil, request, &original, 4, baseline)
			if len(stages) != 0 || diagRes == nil || diagRes.ValidationFailureDiagnostic == nil ||
				diagRes.ValidationFailureDiagnostic.Unavailability != runtimecontract.ValidationDiagnosticDeadlineExceeded {
				t.Fatalf("expected tight-budget fallback to deadline_exceeded rather than unsafe Stage 3 reuse, got stages=%d diagRes=%+v", len(stages), diagRes)
			}
		})
	}
}
