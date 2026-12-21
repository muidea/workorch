package golang

import (
	"reflect"
	"strings"
	"testing"

	"github.com/muidea/workorch/internal/modules/blocks/shell/biz/toolchain"
	modulecommon "github.com/muidea/workorch/internal/modules/blocks/shell/pkg/common"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

func TestShellManagedGoJSONDiagnosticReportsActualManifestScopedFailureTarget(t *testing.T) {
	request := toolchain.CommandRequest{
		ManagedValidation:         runtimecontract.RuntimeManagedValidation{RuntimeManaged: true, Kind: runtimecontract.RuntimeBlockKindManagedValidationSession},
		Args:                      []string{"test", "-json", "-count=1", "-run", "^(TestWorkOrchCWI_EXACT)$", "./..."},
		ValidationScopeTargetRefs: []string{"cmd/lsp-bridge/main.go", "internal/lspbridge/native_test.go"},
	}
	output := toolchain.CommandResult{
		WorkingDirectory: "/tmp/workorch-shell-validation/workspace",
		Command:          "go",
		Args:             append([]string(nil), request.Args...),
		ExitCode:         1,
		FailureCode:      "shell_exit_nonzero",
		Stdout: strings.Join([]string{
			`{"Time":"2026-09-04T12:00:00Z","Action":"start","Package":"example.test"}`,
			`{"ImportPath":"example.test","Action":"build-output","Output":"cmd/lsp-bridge/main.go:178:23: undefined: context\\n"}`,
			`{"Time":"2026-09-04T12:00:00Z","Action":"output","Package":"example.test","Output":"outside.go:2:1: undefined: forged\\n"}`,
			`{"Time":"2026-09-04T12:00:00Z","Action":"fail","Package":"example.test","Elapsed":0}`,
		}, "\n"),
	}
	if targets := shellValidationDiagnosticTargetRefs(output, request, "go"); !reflect.DeepEqual(targets, []string{"cmd/lsp-bridge/main.go"}) {
		t.Fatalf("managed Go JSON failure targets = %v", targets)
	}
	if code := shellValidationOwnerDiagnosticCode(output, runtimecontract.RuntimeValidationEvidence{}, "go", runtimecontract.ValidationDiagnosticBuildFailed, runtimecontract.ValidationDiagnosticBuildFailed); code != modulecommon.ValidationDiagnosticCodeSourceCompileFailed {
		t.Fatalf("managed Go JSON owner diagnostic code = %q, want %q", code, modulecommon.ValidationDiagnosticCodeSourceCompileFailed)
	}
}

func TestShellManagedGoPackageConflictReportsBothManifestScopedTargets(t *testing.T) {
	workingDirectory := "/tmp/workorch-shell-validation/workspace"
	request := toolchain.CommandRequest{
		ManagedValidation: runtimecontract.RuntimeManagedValidation{RuntimeManaged: true, Kind: runtimecontract.RuntimeBlockKindManagedValidationSession},
		ValidationScopeTargetRefs: []string{
			"main.go",
			"semantic_test.go",
			"unrelated.go",
		},
	}
	output := toolchain.CommandResult{
		WorkingDirectory: workingDirectory,
		Stderr:           "found packages main (main.go) and semantic (semantic_test.go) in " + workingDirectory + "\n",
	}
	if targets := shellValidationDiagnosticTargetRefs(output, request, "go"); !reflect.DeepEqual(targets, []string{"main.go", "semantic_test.go"}) {
		t.Fatalf("managed Go package-conflict targets = %v", targets)
	}

	output.Stderr = "found packages main (main.go) and semantic (outside_test.go) in " + workingDirectory + "\n"
	if targets := shellValidationDiagnosticTargetRefs(output, request, "go"); !reflect.DeepEqual(targets, []string{"main.go"}) {
		t.Fatalf("package-conflict target escaped manifest scope: %v", targets)
	}

	output.WorkingDirectory = ""
	if targets := shellValidationDiagnosticTargetRefs(output, request, "go"); len(targets) != 0 {
		t.Fatalf("absolute package-conflict targets were accepted without a working-directory boundary: %v", targets)
	}
}

func TestShellManagedGoModuleDiagnosticReportsOnlyManifestScopedModuleTarget(t *testing.T) {
	request := toolchain.CommandRequest{
		ManagedValidation:         runtimecontract.RuntimeManagedValidation{RuntimeManaged: true, Kind: runtimecontract.RuntimeBlockKindManagedValidationSession},
		ValidationScopeTargetRefs: []string{"go.mod", "main.go"},
	}
	output := toolchain.CommandResult{
		WorkingDirectory: "/tmp/workorch-shell-validation/workspace",
		Stderr:           "go: errors parsing go.mod:\ngo.mod:3: unknown directive: package\noutside/go.mod:1: unknown directive: invalid",
	}
	if targets := shellValidationDiagnosticTargetRefs(output, request, "go"); !reflect.DeepEqual(targets, []string{"go.mod"}) {
		t.Fatalf("managed Go module targets = %v", targets)
	}
}
