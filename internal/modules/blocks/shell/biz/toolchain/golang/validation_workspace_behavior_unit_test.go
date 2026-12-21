package golang

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/muidea/workorch/internal/modules/blocks/shell/biz/toolchain"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

func TestWorkspaceBehaviorObservationRejectsForeignHarnessAndIncompleteCoverage(t *testing.T) {
	workspace := newGoValidationWorkspace(t, "package fixture")
	writeNativeStructureSource(t, workspace, "fixture.go", "package fixture\nfunc compute() int { return 1 }")
	writeNativeStructureSource(t, workspace, "workorch_validation/helper.go", "package checks\nfunc fake() int { return 1 }")
	refs := []string{"fixture.go", "fixture_test.go", "workorch_validation/helper.go"}
	for name, content := range map[string]string{
		"foreign module":   "mode: count\nexternal.invalid/fixture.go:1.1,2.1 1 1\n",
		"test source":      "mode: count\nexample.com/workorch-validation-fixture/fixture_test.go:1.1,2.1 1 1\n",
		"harness source":   "mode: count\nexample.com/workorch-validation-fixture/workorch_validation/helper.go:1.1,2.1 1 1\n",
		"zero execution":   "mode: count\nexample.com/workorch-validation-fixture/fixture.go:1.1,2.1 1 0\n",
		"bad header":       "mode: set\n",
		"truncated record": "mode: count\npartial",
	} {
		t.Run(name, func(t *testing.T) {
			file := filepath.Join(t.TempDir(), "coverage")
			if err := os.WriteFile(file, []byte(content), 0600); err != nil {
				t.Fatal(err)
			}
			if targets, _ := shellWorkspaceBehaviorTargets(workspace, file, refs); len(targets) != 0 {
				t.Fatalf("non-delivery supplied targets %v", targets)
			}
		})
	}
}

func TestWorkspaceBehaviorInstrumentationPreservesLegacyAndRejectsOverrides(t *testing.T) {
	legacy := toolchain.CommandRequest{Command: "go", Args: []string{"test", "./..."}, ValidationCheckAttestations: []runtimecontract.RuntimeValidationCheckAttestationBinding{{RequiredCheckRef: "old", NativeCheckRef: "TestWorkOrchCWI_OLD", ObservationProtocolRef: shellGoTestObservationProtocolRef}}}
	if err := instrumentManagedValidationNativeChecks(&legacy); err != nil {
		t.Fatal(err)
	}
	args, path, err := prepareShellBehaviorObservation(legacy, legacy.Args)
	if err != nil || path != "" || !reflect.DeepEqual(args, legacy.Args) {
		t.Fatal("v1 execution was silently upgraded")
	}
	for _, flag := range []string{"-coverprofile=caller", "-coverpkg=other", "-covermode=set", "-exec=wrapper", "-overlay=input", "-args", "-count=0", "-json=false", "-list=.", "-test.run=Other", "-test.coverprofile=caller", "-test.count=0", "-fuzz=Other"} {
		if err := validateShellBehaviorRecipeArgs([]string{"test", flag, "./..."}); err == nil {
			t.Fatalf("accepted instrumentation override %s", flag)
		}
	}
	env := strings.Join(shellBehaviorEnvironment([]string{"GOFLAGS=-overlay=old", "GOWORK=/old", "PATH=/bin"}), "\n")
	if strings.Contains(env, "old") || !strings.Contains(env, "PATH=/bin") || !strings.Contains(env, "GOWORK=off") {
		t.Fatalf("behavior execution inherited caller instrumentation: %s", env)
	}
}

func TestWorkspaceBehaviorAtomicCountsKeepExactOwnerScope(t *testing.T) {
	workspace := newGoValidationWorkspace(t, "package fixture")
	writeNativeStructureSource(t, workspace, "fixture.go", "package fixture\nfunc compute() int { return 1 }")
	for _, mode := range []string{"count", "atomic"} {
		t.Run(mode, func(t *testing.T) {
			profile := filepath.Join(t.TempDir(), "observed.cover")
			body := "mode: " + mode + "\nexample.com/workorch-validation-fixture/fixture.go:1.1,2.1 1 2\nexternal.invalid/other.go:1.1,2.1 1 99\nexample.com/workorch-validation-fixture/fixture_test.go:1.1,2.1 1 99\nexample.com/workorch-validation-fixture/workorch_validation/helper.go:1.1,2.1 1 99\n"
			if err := os.WriteFile(profile, []byte(body), 0600); err != nil {
				t.Fatal(err)
			}
			targets, err := shellWorkspaceBehaviorTargets(workspace, profile, []string{"fixture.go", "fixture_test.go", "workorch_validation/helper.go"})
			if err != nil || !reflect.DeepEqual(targets, []string{"fixture.go"}) {
				t.Fatalf("count mode changed exact owner scope: %v / %v", targets, err)
			}
		})
	}
	env := strings.Join(shellProcessBehaviorEnvironment([]string{"GOFLAGS=-covermode=count", "GOCOVERDIR=old", "PATH=/bin"}, "/owner/scratch", []string{"test", "-coverpkg=fixture/delivery"}), "\n")
	if !strings.Contains(env, "GOFLAGS=-cover -covermode=atomic -coverpkg=fixture/delivery") || strings.Count(env, "GOFLAGS=") != 1 || strings.Contains(env, "GOCOVERDIR=old") {
		t.Fatal("owner child instrumentation does not preserve atomic mode and exact packages")
	}
}
