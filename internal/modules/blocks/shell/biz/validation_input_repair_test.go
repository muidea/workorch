package shell

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"github.com/muidea/workorch/internal/modules/blocks/shell/biz/toolchain"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

func TestValidationInputCompileDiagnosticAttestsOnlyExactCaseDelta(t *testing.T) {
	const native = "TestWorkOrchCWI_INPUT"
	const declarations = "const workorchInit = 1\nconst workorchList = 2\nconst workorchDone = 3\n"
	input := "package checks\nimport \"testing\"\n" + declarations + "func " + shellSupplementCheckRef(native) + "(t *testing.T) {\n values := []int{workOrchInit, workOrchList, workOrchDone}\n if len(values)!=3 { t.Fatal(\"original criterion\") }\n}\n"
	workspace := newGoValidationWorkspace(t, fmt.Sprintf("package fixture\nimport \"testing\"\nfunc %s(t *testing.T){ if false { t.Fatal(\"original\") } }", native))
	target := shellSupplementTargetRef(native)
	writeNativeStructureSource(t, workspace, target, input)
	checks := []runtimecontract.RuntimeValidationCheckAttestationBinding{{RequiredCheckRef: "required", NativeCheckRef: native, SupplementalNativeCheckRef: shellSupplementCheckRef(native), ObservationProtocolRef: shellGoEntrypointObservationProtocolRef}}
	refs := []string{"go.mod", "fixture_test.go", target}
	request := toolchain.CommandRequest{WorkspaceDeliverableDirectory: workspace, ValidationRecipeID: "input", Command: "go", Args: []string{"test", "./..."}, TimeoutMillis: 60000,
		TargetRefs: []string{"fixture_test.go"}, ValidationScopeTargetRefs: refs, ValidationCheckAttestations: checks,
		ManagedValidation: runtimecontract.RuntimeManagedValidation{RuntimeManaged: true, Kind: runtimecontract.RuntimeBlockKindManagedValidationSession}}
	if err := instrumentManagedValidationNativeChecks(&request); err != nil {
		t.Fatal(err)
	}
	result, err := NewRuntimeAdapter().ExecuteOperation(context.Background(), request)
	diagnostic := result.ValidationFailureDiagnostic
	if err == nil || diagnostic == nil || diagnostic.InputRepair == nil {
		t.Fatalf("compiler input failure not independently repairable: diagnostic=%+v err=%v output=%s %s", diagnostic, err, result.Stdout, result.Stderr)
	}
	if diagnostic.OwnerCode != shellInputSymbolRepairCode || diagnostic.RecommendedEvidenceTargetType != runtimecontract.ValidationEvidenceTargetValidationInput || len(diagnostic.InputLocations) != 3 || len(diagnostic.InputRepair.Corrections) != 3 || !reflect.DeepEqual(diagnostic.TargetRefs, []string{target}) {
		t.Fatalf("exact input failure facts incomplete: %+v", diagnostic)
	}
	wantAfter := strings.ReplaceAll(input, "workOrch", "workorch")
	beforeHash, afterHash := sha256.Sum256([]byte(input)), sha256.Sum256([]byte(wantAfter))
	if diagnostic.InputRepair.BeforeHash != hex.EncodeToString(beforeHash[:]) || diagnostic.InputRepair.AfterHash != hex.EncodeToString(afterHash[:]) || diagnostic.InputRepair.Validate() != nil {
		t.Fatalf("input delta changed more than compiler-located symbols: %+v", diagnostic.InputRepair)
	}
	after, err := os.ReadFile(filepath.Join(workspace, target))
	if err != nil || string(after) != input {
		t.Fatal("Shell changed durable verification input")
	}
}
