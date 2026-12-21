package shell

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/muidea/workorch/internal/modules/blocks/shell/biz/toolchain"
	modulecommon "github.com/muidea/workorch/internal/modules/blocks/shell/pkg/common"
	"github.com/muidea/workorch/internal/pkg/common"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

func TestProjectConjunctionSandboxIsolatesOrphanHarness(t *testing.T) {
	root, internal := t.TempDir(), t.TempDir()
	recipe := isolatedInputRecipe()
	recipe.AdapterRef = modulecommon.ValidationRecipeAdapterProjectConjunction
	recipe.InputReviewProtocolRef = runtimecontract.RuntimeValidationInputReviewProtocol
	requirement := shellValidationProofRequirementForTest(t, recipe.ID, "project-cwi")
	checks, ok := shellValidationCheckAttestations(recipe, requirement)
	if !ok {
		t.Fatal("缺少 exact native mapping")
	}
	target := shellValidationNativeCheckTargetRef(requirement, checks...)
	orphanHarness := "workorch_validation/project/2d63f640cf1d727b6bceef65dab88c74e2cb579c53f3ca7189917f62b3f8f572/input_test.go"
	files := map[string]string{
		"go.mod":                 "module fixture\ngo 1.26\n",
		"delivery/value.go":      "package delivery\nfunc Value() int{return 4}\n",
		"delivery/value_test.go": "package delivery\nimport \"testing\"\nfunc TestProduction(t *testing.T){if Value()!=4{t.Fatal(\"wrong\")}}\n",
		target:                   fmt.Sprintf("package checks\nimport (\"testing\"; delivery \"fixture/delivery\")\nfunc %s(t *testing.T){if delivery.Value()!=4{t.Fatal(\"wrong\")}}\n", checks[0].NativeCheckRef),
		orphanHarness:            "package broken_orphan\nfunc broken(\n",
	}
	var refs []string
	for ref, content := range files {
		writeNativeStructureSource(t, root, ref, content)
		refs = append(refs, ref)
	}
	request := toolchain.CommandRequest{
		WorkspaceID: "ws", RunID: "run",
		WorkspaceDeliverableDirectory: root, WorkspaceInternalDirectory: internal,
		ValidationRecipeID: recipe.ID, Command: recipe.Command, Args: recipe.Args, TimeoutMillis: 60000,
		TargetRefs: []string{target}, ValidationScopeTargetRefs: refs, ValidationCheckAttestations: checks,
		ManagedValidation: runtimecontract.RuntimeManagedValidation{RuntimeManaged: true, Kind: runtimecontract.RuntimeBlockKindManagedValidationSession},
	}
	if err := instrumentManagedValidationNativeChecks(&request); err != nil {
		t.Fatal(err)
	}
	copied, err := prepareManagedValidationSandbox(&request, root)
	if err != nil {
		t.Fatal(err)
	}
	if _, statErr := os.Stat(filepath.Join(copied, orphanHarness)); !os.IsNotExist(statErr) {
		t.Fatalf("unrelated/orphan workorch_validation harness leaked into sandbox: %v", statErr)
	}
	if _, statErr := os.Stat(filepath.Join(root, orphanHarness)); statErr != nil {
		t.Fatalf("root orphan harness was removed unexpectedly: %v", statErr)
	}
	if err := cleanupManagedValidationScratch(request); err != nil {
		t.Fatal(err)
	}

	// Execute end-to-end through the real Host envelope and confirm raw-store round-trip.
	request.ValidationScratchDirectory = ""
	execResult, execErr := NewRuntimeAdapter().executeShellProjectScope(context.Background(), request, toolchain.RawScope{
		WorkspaceID: "ws", RunID: "run", ExecutionKey: "private-runner/orphan-harness",
	})
	if execErr != nil || execResult.Conjunction == nil || !execResult.Conjunction.Complete || execResult.Result.Evidence.Quality != common.EvidenceQualityValid {
		t.Fatalf("project scope with orphan harness failed: err=%v result=%+v", execErr, execResult.Conjunction)
	}
	rawDir := t.TempDir()
	store, err := openShellProjectRawStore(rawDir)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	buf := newTestRawBuffer()
	_, _ = buf.Write([]byte("raw-round-trip"))
	raw := buf.fact()
	scope := toolchain.RawScope{WorkspaceID: "ws", RunID: "run", ExecutionKey: "private-runner/original", StageID: "project-build", Stream: "stdout"}
	ref, err := store.Store(context.Background(), scope, raw)
	if err != nil {
		t.Fatal(err)
	}
	reopened, err := openShellProjectRawStore(rawDir)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	got, err := reopened.Read(context.Background(), scope, ref)
	if err != nil || !reflect.DeepEqual(got, raw) {
		t.Fatalf("raw store round-trip mismatch: err=%v", err)
	}
}
