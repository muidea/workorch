package shell

import (
	"context"
	"fmt"
	"github.com/muidea/workorch/internal/modules/blocks/shell/biz/toolchain"
	"reflect"
	"slices"
	"strings"
	"testing"

	modulecommon "github.com/muidea/workorch/internal/modules/blocks/shell/pkg/common"
	"github.com/muidea/workorch/internal/pkg/common"
	rc "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

func TestSequentialCWIReviewScopePreservesAllProjectExecutions(t *testing.T) {
	root := t.TempDir()
	writeNativeStructureSource(t, root, "go.mod", "module fixture\ngo 1.26.7\n")
	writeNativeStructureSource(t, root, "delivery/value.go", "package delivery\nfunc Value()int{return 4}\n")
	writeNativeStructureSource(t, root, "delivery/value_test.go", "package delivery\nimport \"testing\"\nfunc TestDeliveryValue(t *testing.T){if Value()!=4{t.Fatal(\"value is not four\")}}\n")
	refs := []string{"go.mod", "delivery/value.go", "delivery/value_test.go"}
	recipe := isolatedInputRecipe()
	recipe.AdapterRef = modulecommon.ValidationRecipeAdapterProjectMultiFailureDiagnostic
	recipe.InputReviewProtocolRef = rc.RuntimeValidationInputReviewProtocol
	var previous rc.RuntimeValidationProofRequirementBinding
	var previousRequirement rc.RuntimeValidationProofRequirement
	var original *rc.RuntimeValidationInputReviewSubject
	var firstTarget, secondTarget string
	var firstRequest toolchain.CommandRequest
	var firstCopied []toolchain.CopiedInput
	for ordinal := 0; ordinal < 2; ordinal++ {
		requirement := shellValidationProofRequirementForTest(t, recipe.ID, common.CoverageWorkItemID(fmt.Sprintf("cwi-%d", ordinal)))
		checks, ok := shellValidationCheckAttestations(recipe, requirement)
		if !ok {
			t.Fatal("missing native mapping")
		}
		binding, err := rc.RuntimeValidationProofRequirementBindingForRecipe(requirement, recipe.ID, checks...)
		if err != nil {
			t.Fatal(err)
		}
		target := shellValidationNativeCheckTargetRef(requirement, checks...)
		body := fmt.Sprintf("package checks\nimport(\"testing\";\"os\";\"os/exec\";delivery \"fixture/delivery\")\n%s\nfunc %s(t *testing.T){if managedNativeSource(t){return};if delivery.Value()!=4{t.Fatal(\"value is not four\")}}\n/*%s*/\n", managedNativeSourceTestHelper, checks[0].NativeCheckRef, strings.Repeat("x", 140000))
		writeNativeStructureSource(t, root, target, body)
		refs = append(refs, target)
		slices.Sort(refs)
		binding.InputReview, _ = shellInputReviewForRequirement(root, refs, binding, requirement)
		if binding.InputReview == nil || len(binding.InputReview.Files) != 2 || len(binding.InputReview.DiagnosticSources) != 1 {
			t.Fatal("review did not retain exactly the complete applicable package and module input")
		}
		if original != nil {
			reobserved, code := shellInputReviewForRequirement(root, refs, previous, previousRequirement)
			if code != "" || !reflect.DeepEqual(original, reobserved) {
				t.Fatal("adding an unrelated CWI changed the prior semantic subject", code)
			}
		}
		original, previous, previousRequirement = binding.InputReview, binding, requirement
		request := toolchain.CommandRequest{WorkspaceID: "ws-sequential", RunID: "run-sequential", StepID: common.StepID("dispatch/" + fmt.Sprint(ordinal)),
			WorkspaceDeliverableDirectory: root, WorkspaceInternalDirectory: t.TempDir(), ValidationRecipeID: recipe.ID, ValidationRecipes: []rc.RuntimeValidationRecipe{recipe},
			Command: recipe.Command, Args: slices.Clone(recipe.Args), TimeoutMillis: 60000, TargetRefs: []string{target}, ValidationScopeTargetRefs: slices.Clone(refs),
			ValidationCheckAttestations: checks, ValidationProofBinding: binding, ManagedValidation: rc.RuntimeManagedValidation{RuntimeManaged: true, Kind: rc.RuntimeBlockKindManagedValidationSession}}
		if err := instrumentManagedValidationNativeChecks(&request); err != nil {
			t.Fatal(err)
		}
		execution, err := NewRuntimeAdapter().executeShellProjectScope(context.Background(), request, toolchain.RawScope{WorkspaceID: request.WorkspaceID, RunID: request.RunID, ExecutionKey: "operation-" + fmt.Sprint(ordinal)})
		if err != nil || execution.Conjunction == nil || !execution.Conjunction.Complete || len(execution.Conjunction.NativeSources) != 2 {
			t.Fatalf("sequential execution %d: %v result=%+v", ordinal, err, execution.Conjunction)
		}
		if ordinal == 0 {
			firstTarget = target
			firstRequest = request
			firstCopied = slices.Clone(execution.Result.ValidationCopiedInputs)
		} else {
			secondTarget = target
			for _, src := range execution.Conjunction.NativeSources {
				if src.InputTargetRef == firstTarget {
					t.Fatalf("sibling CWI harness leaked into NativeSources: %s", firstTarget)
				}
			}
			for _, ci := range execution.Result.ValidationCopiedInputs {
				if ci.TargetRef == firstTarget {
					t.Fatalf("sibling CWI harness leaked into ValidationCopiedInputs: %s", firstTarget)
				}
			}
		}
		if err := rc.ValidateRuntimeValidationDiagnosticExecution(*execution.Result.Evidence.Validation, binding, refs); err != nil {
			t.Fatal(err)
		}
		for _, mutate := range []func(*rc.RuntimeValidationObservation){
			func(o *rc.RuntimeValidationObservation) {
				for i := range o.ExecutionConjunction.NativeSources {
					source := &o.ExecutionConjunction.NativeSources[i]
					if source.InputTargetRef == target {
						source.InputContentHash = rc.RuntimeValidationInputContentHash("different input")
					}
				}
			},
			func(o *rc.RuntimeValidationObservation) {
				o.ExecutionConjunction.NativeSources[0].InputTargetRef = "outside/sealed/scope"
			},
		} {
			changed := execution.Result.Evidence.Validation.Clone()
			mutate(&changed)
			if rc.ValidateRuntimeValidationDiagnosticExecution(changed, binding, refs) == nil {
				t.Fatal("successful execution admitted altered input provenance")
			}
		}
		for _, stage := range execution.Conjunction.Stages[1:3] {
			if stage.Tests != 1 || len(stage.NativeExecutions) != 0 {
				t.Fatalf("fresh deliverable test/race unexpected test/native execution counts: tests=%d native=%d", stage.Tests, len(stage.NativeExecutions))
			}
		}
		if stage := execution.Conjunction.Stages[3]; stage.Tests != 1 || len(stage.NativeExecutions) != 1 {
			t.Fatalf("reviewed CWI final stage unexpected test/native execution counts: tests=%d native=%d", stage.Tests, len(stage.NativeExecutions))
		}
	}
	deps0, err := shellValidationOwnerDependencies("definition", firstRequest, firstCopied)
	if err != nil {
		t.Fatal(err)
	}
	writeNativeStructureSource(t, root, secondTarget, "// edited unrelated sibling harness\n")
	obsInputs, missing, err := observeShellValidationCopiedInputs(context.Background(), root, deps0)
	if err != nil || missing {
		t.Fatalf("cwi-0 copied inputs unexpectedly missing after adding/editing cwi-1: missing=%v err=%v", missing, err)
	}
	reDeps0, err := shellValidationOwnerDependencies("definition", firstRequest, obsInputs)
	if err != nil || reDeps0.SetHash != deps0.SetHash {
		t.Fatalf("cwi-0 owner dependencies drifted after adding/editing sibling CWI: got=%s want=%s err=%v", reDeps0.SetHash, deps0.SetHash, err)
	}
	writeNativeStructureSource(t, root, "delivery/value.go", "package delivery\nfunc Value()int{return 9}\n")
	changedInputs, missingChanged, err := observeShellValidationCopiedInputs(context.Background(), root, deps0)
	if err != nil || missingChanged {
		t.Fatalf("re-observing mutated project source failed: missing=%v err=%v", missingChanged, err)
	}
	changedDeps0, err := shellValidationOwnerDependencies("definition", firstRequest, changedInputs)
	if err != nil || changedDeps0.SetHash == deps0.SetHash {
		t.Fatalf("mutating delivery/value.go did not invalidate cwi-0 owner dependencies: got=%s err=%v", changedDeps0.SetHash, err)
	}
}
