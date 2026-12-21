package shell

import (
	"context"
	"fmt"
	"github.com/muidea/workorch/internal/modules/blocks/shell/biz/toolchain"
	"slices"
	"testing"

	modulecommon "github.com/muidea/workorch/internal/modules/blocks/shell/pkg/common"
	rc "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

func TestProjectExecutionLatencyPackageRunsStage3WithoutRaceAndWithCountCovermode(t *testing.T) {
	files := map[string]string{
		"go.mod":                 "module fixture\ngo 1.26\n",
		"delivery/value.go":      "package delivery\nfunc Value() int { return 42 }\n",
		"delivery/value_test.go": "package delivery\nimport \"testing\"\nfunc TestDeliverableValue(t *testing.T){if Value()!=42{t.Fatal(\"wrong\")}}\n",
	}
	request, binding := prepareProjectTopologyExecutionRequest(t, modulecommon.ValidationRecipeAdapterProjectMultiFailureDiagnostic, files, "", func(nativeRef string) string {
		return fmt.Sprintf(`package checks
import (
	"testing"
	"time"
	delivery "fixture/delivery"
)
func %s(t *testing.T) {
	start := time.Now()
	got := delivery.Value()
	samples := []time.Duration{time.Since(start)}
	if got != 42 || samples[0] > 5*time.Second+0*time.Millisecond {
		t.Fatalf("unexpected result: got=%%d sample=%%v", got, samples[0])
	}
}
`, nativeRef)
	})

	if binding.InputReview == nil {
		t.Fatal("missing InputReview")
	}
	plan := binding.InputReview.ExecutionPlan
	if plan == nil || len(plan.Stages) != 4 {
		t.Fatalf("unexpected execution plan: %+v", plan)
	}
	if !slices.Contains(plan.Stages[2].Instrumentation, "race") {
		t.Fatalf("expected Stage 2 project-race instrumentation to retain race: %+v", plan.Stages[2].Instrumentation)
	}
	if slices.Contains(plan.Stages[3].Instrumentation, "race") {
		t.Fatalf("expected Stage 3 latency benchmark instrumentation to omit race: %+v", plan.Stages[3].Instrumentation)
	}
	if !slices.Contains(plan.Stages[3].Instrumentation, "coverage_behavior") || !slices.Contains(plan.Stages[3].Instrumentation, "process_behavior") {
		t.Fatalf("expected Stage 3 instrumentation to preserve coverage/process behavior: %+v", plan.Stages[3].Instrumentation)
	}

	execution, err := NewRuntimeAdapter().executeShellProjectScope(context.Background(), request, toolchain.RawScope{
		WorkspaceID: request.WorkspaceID, RunID: request.RunID, ExecutionKey: "topology-latency-exec",
	})
	if err != nil || execution.Conjunction == nil || !execution.Conjunction.Complete {
		t.Fatalf("latency package execution failed: err=%v conjunction=%+v", err, execution.Conjunction)
	}
	if execution.Result.ValidationObservation == nil || execution.Result.ValidationObservation.ProofClass != rc.RuntimeValidationProofBehavioral {
		t.Fatalf("unexpected validation observation: %+v", execution.Result.ValidationObservation)
	}
	if !slices.Contains(execution.Result.WorkspaceBehaviorTargetRefs, "delivery/value.go") ||
		!slices.Contains(execution.Conjunction.BehaviorTargetRefs, "delivery/value.go") {
		t.Fatalf("missing behavior target ref delivery/value.go: result=%+v conjunction=%+v", execution.Result.WorkspaceBehaviorTargetRefs, execution.Conjunction.BehaviorTargetRefs)
	}
	stage2 := execution.Conjunction.Stages[2]
	if stage2.Identity.ID != "project-race" || !slices.Contains(stage2.Argv, "-race") {
		t.Fatalf("stage 2 must still execute with -race: %+v", stage2)
	}
	stage3 := execution.Conjunction.Stages[3]
	if stage3.Identity.ID != "reviewed-cwi-behavior" || slices.Contains(stage3.Argv, "-race") {
		t.Fatalf("stage 3 for latency benchmark must run without -race: %+v", stage3)
	}
	if !slices.Contains(stage3.Argv, "-covermode=count") || slices.Contains(stage3.Argv, "-covermode=atomic") {
		t.Fatalf("stage 3 for latency benchmark must use -covermode=count: %+v", stage3.Argv)
	}
	if stage3.Tests != 1 || stage3.PassedTests != 1 {
		t.Fatalf("stage 3 test counts unexpected: %+v", stage3)
	}
}
