package shell

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	modulecommon "github.com/muidea/workorch/internal/modules/blocks/shell/pkg/common"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

func projectClosureFixture(t *testing.T, extraFiles map[string]string, cwiBodyFunc func(checkName string) string) (RuntimeCommandRequest, runtimecontract.RuntimeOperationExecutionContext, string, string) {
	t.Helper()
	root, internal := t.TempDir(), t.TempDir()
	recipe := isolatedInputRecipe()
	recipe.AdapterRef = modulecommon.ValidationRecipeAdapterProjectMultiFailureDiagnostic
	recipe.InputReviewProtocolRef = runtimecontract.RuntimeValidationInputReviewProtocol
	requirement := shellValidationProofRequirementForTest(t, recipe.ID, "closure-cwi")
	checks, ok := shellValidationCheckAttestations(recipe, requirement)
	if !ok {
		t.Fatal("missing exact check attestation mapping")
	}
	target := shellValidationNativeCheckTargetRef(requirement, checks...)
	files := map[string]string{
		"go.mod":                    "module fixture\ngo 1.26\n",
		"pkg/a/a.go":                "package a\nfunc Value() int { return 7 }\n",
		"pkg/a/a_test.go":           "package a\nimport (\"testing\"; \"fixture/pkg/atesthelper\")\nfunc TestA(t *testing.T){ if Value() != atesthelper.Expected() { t.Fatal(\"mismatch\") } }\n",
		"pkg/atesthelper/helper.go": "package atesthelper\nfunc Expected() int { return 7 }\n",
		"pkg/b/b.go":                "package b\nfunc Other() int { return 99 }\n",
		"pkg/b/b_test.go":           "package b\nimport \"testing\"\nfunc TestB(t *testing.T){ if Other() != 99 { t.Fatal(\"b\") } }\n",
		target:                      cwiBodyFunc(checks[0].NativeCheckRef),
	}
	for k, v := range extraFiles {
		files[k] = v
	}
	var refs []string
	for ref, body := range files {
		writeNativeStructureSource(t, root, ref, body)
		refs = append(refs, ref)
	}
	slices.Sort(refs)
	request := RuntimeCommandRequest{
		WorkspaceID:                   "ws",
		RunID:                         "run",
		StepID:                        "dispatch/op",
		WorkspaceDeliverableDirectory: root,
		WorkspaceInternalDirectory:    internal,
		ValidationRecipeID:            recipe.ID,
		Command:                       recipe.Command,
		Args:                          recipe.Args,
		TimeoutMillis:                 120000,
		TargetRefs:                    []string{target},
		ValidationScopeTargetRefs:     refs,
		ValidationRecipes:             []runtimecontract.RuntimeValidationRecipe{recipe},
		ValidationCheckAttestations:   checks,
		ManagedValidation: runtimecontract.RuntimeManagedValidation{
			RuntimeManaged: true,
			Kind:           runtimecontract.RuntimeBlockKindManagedValidationSession,
		},
	}
	if err := instrumentManagedValidationNativeChecks(&request); err != nil {
		t.Fatal(err)
	}
	execution := runtimecontract.RuntimeOperationExecutionContext{
		WorkspaceID:                   request.WorkspaceID,
		RunID:                         request.RunID,
		DispatchID:                    "dispatch",
		OperationID:                   "op",
		WorkspaceDeliverableDirectory: root,
		WorkspaceInternalDirectory:    internal,
		Execution: runtimecontract.RuntimeOperationExecutionEnvelope{
			ExecutionKey:        runtimecontract.StableRuntimeOperationExecutionKey(request.WorkspaceID, request.RunID, "dispatch", "op"),
			Fence:               1,
			OperationHash:       "closure-fixture-op-hash",
			AuthorityHash:       "closure-fixture-auth-hash",
			ExpectedEffectScope: runtimecontract.RuntimeEffectEphemeralSession,
			IdempotencyClass:    runtimecontract.RuntimeOperationIdempotencyAtMostOnce,
		},
	}
	return request, execution, root, target
}

func copiedTargetSet(result RuntimeCommandResult) map[string]bool {
	out := make(map[string]bool, len(result.validationCopiedInputs))
	for _, in := range result.validationCopiedInputs {
		out[in.TargetRef] = true
	}
	return out
}

func TestProjectPackageClosureNarrowsSandboxAndHonestOwnerRevisionSet(t *testing.T) {
	request, execution, root, target := projectClosureFixture(t, nil, func(checkName string) string {
		return fmt.Sprintf("package checks\nimport (\"testing\"; \"fixture/pkg/a\")\nfunc %s(t *testing.T){ if a.Value()!=7 { t.Fatal(\"bad\") } }\n", checkName)
	})
	completed, err := NewRuntimeAdapter().executeShellProjectConjunction(context.Background(), request, execution)
	if err != nil || completed.Conjunction == nil || !completed.Conjunction.Complete {
		t.Fatalf("closure execution failed: err=%v conjunction=%+v", err, completed.Conjunction)
	}
	copied := copiedTargetSet(completed.Result)
	for _, mustCopy := range []string{"go.mod", "pkg/a/a.go", "pkg/a/a_test.go", "pkg/atesthelper/helper.go", target} {
		if !copied[mustCopy] {
			t.Fatalf("package_closure omitted required dependency %q; copied=%v", mustCopy, copied)
		}
	}
	for _, mustExclude := range []string{"pkg/b/b.go", "pkg/b/b_test.go"} {
		if copied[mustExclude] {
			t.Fatalf("package_closure unexpectedly copied unrelated package file %q", mustExclude)
		}
	}
	if !slices.Equal(completed.Conjunction.Stages[1].Argv, []string{"go", "test", "-json", "-count=1", "./pkg/..."}) ||
		completed.Conjunction.Stages[1].Tests != 1 || completed.Conjunction.Stages[1].PassedTests != 1 {
		t.Fatalf("Stage 1 = %+v, want only 1 closure test executed under ./pkg/...", completed.Conjunction.Stages[1])
	}

	reqForDeps := RuntimeCommandRequest{
		WorkspaceID:       request.WorkspaceID,
		ManagedValidation: request.ManagedValidation,
	}
	ownerSet, err := shellValidationOwnerDependencies("definition", reqForDeps, completed.Result.validationCopiedInputs)
	if err != nil {
		t.Fatalf("shellValidationOwnerDependencies: %v", err)
	}

	// Modify unrelated pkg/b/b.go -> closure dependencies remain satisfied with identical hash.
	if err := os.WriteFile(filepath.Join(root, "pkg/b/b.go"), []byte("package b\nfunc Other() int { return 100 }\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	observedAfterUnrelated, missing, err := observeShellValidationCopiedInputs(context.Background(), root, ownerSet)
	if err != nil || missing {
		t.Fatalf("observeShellValidationCopiedInputs after unrelated edit: missing=%v err=%v", missing, err)
	}
	afterUnrelatedSet, err := shellValidationOwnerDependencies("definition", reqForDeps, observedAfterUnrelated)
	if err != nil {
		t.Fatal(err)
	}
	if afterUnrelatedSet.SetHash != ownerSet.SetHash {
		t.Fatalf("unrelated package edit altered package_closure OwnerRevisionSet: %q != %q", afterUnrelatedSet.SetHash, ownerSet.SetHash)
	}

	// Modify in-closure pkg/a/a.go -> triggers validation_dependencies_changed hash mismatch.
	if err := os.WriteFile(filepath.Join(root, "pkg/a/a.go"), []byte("package a\nfunc Value() int { return 8 }\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	observedAfterRelated, missing, err := observeShellValidationCopiedInputs(context.Background(), root, ownerSet)
	if err != nil || missing {
		t.Fatalf("observeShellValidationCopiedInputs after pkg/a edit: missing=%v err=%v", missing, err)
	}
	afterRelatedSet, err := shellValidationOwnerDependencies("definition", reqForDeps, observedAfterRelated)
	if err != nil {
		t.Fatal(err)
	}
	if afterRelatedSet.SetHash == ownerSet.SetHash {
		t.Fatal("in-closure package edit did not invalidate OwnerRevisionSet")
	}
}

func TestProjectPackageClosureFallsBackFailClosedOnIsolatedAndDeliverableEscapeGuards(t *testing.T) {
	t.Run("isolated_os_exec", func(t *testing.T) {
		request, execution, _, _ := projectClosureFixture(t, nil, func(checkName string) string {
			return fmt.Sprintf("package checks\nimport (\"os/exec\"; \"testing\"; \"fixture/pkg/a\")\nfunc %s(t *testing.T){ _ = exec.Command; if a.Value()!=7 { t.Fatal(\"bad\") } }\n", checkName)
		})
		completed, err := NewRuntimeAdapter().executeShellProjectConjunction(context.Background(), request, execution)
		if err != nil || !completed.Conjunction.Complete {
			t.Fatalf("full_project fallback failed: err=%v", err)
		}
		if !copiedTargetSet(completed.Result)["pkg/b/b.go"] {
			t.Fatal("os/exec in isolatedPackage must fall back to full_project")
		}
	})

	t.Run("isolated_os_getwd", func(t *testing.T) {
		request, execution, _, _ := projectClosureFixture(t, nil, func(checkName string) string {
			return fmt.Sprintf("package checks\nimport (o \"os\"; \"testing\"; \"fixture/pkg/a\")\nfunc %s(t *testing.T){ _, _ = o.Getwd(); if a.Value()!=7 { t.Fatal(\"bad\") } }\n", checkName)
		})
		completed, err := NewRuntimeAdapter().executeShellProjectConjunction(context.Background(), request, execution)
		if err != nil || !completed.Conjunction.Complete {
			t.Fatalf("full_project fallback failed: err=%v", err)
		}
		if !copiedTargetSet(completed.Result)["pkg/b/b.go"] {
			t.Fatal("aliased os.Getwd in isolatedPackage must fall back to full_project")
		}
	})

	t.Run("isolated_parent_path_literal", func(t *testing.T) {
		request, execution, _, _ := projectClosureFixture(t, nil, func(checkName string) string {
			return fmt.Sprintf("package checks\nimport (\"testing\"; \"fixture/pkg/a\")\nfunc %s(t *testing.T){ _ = \"../pkg/b\"; if a.Value()!=7 { t.Fatal(\"bad\") } }\n", checkName)
		})
		completed, err := NewRuntimeAdapter().executeShellProjectConjunction(context.Background(), request, execution)
		if err != nil || !completed.Conjunction.Complete {
			t.Fatalf("full_project fallback failed: err=%v", err)
		}
		if !copiedTargetSet(completed.Result)["pkg/b/b.go"] {
			t.Fatal("\"..\" literal in isolatedPackage must fall back to full_project")
		}
	})

	t.Run("deliverable_test_parent_path_and_exec", func(t *testing.T) {
		for name, aTestBody := range map[string]string{
			"parent_path": "package a\nimport \"testing\"\nfunc TestA(t *testing.T){ _ = \"../b\"; if Value() != 7 { t.Fatal(\"bad\") } }\n",
			"os_exec":     "package a\nimport (\"os/exec\"; \"testing\")\nfunc TestA(t *testing.T){ _ = exec.Command; if Value() != 7 { t.Fatal(\"bad\") } }\n",
		} {
			t.Run(name, func(t *testing.T) {
				request, execution, _, _ := projectClosureFixture(t, map[string]string{"pkg/a/a_test.go": aTestBody}, func(checkName string) string {
					return fmt.Sprintf("package checks\nimport (\"testing\"; \"fixture/pkg/a\")\nfunc %s(t *testing.T){ if a.Value()!=7 { t.Fatal(\"bad\") } }\n", checkName)
				})
				completed, err := NewRuntimeAdapter().executeShellProjectConjunction(context.Background(), request, execution)
				if err != nil || !completed.Conjunction.Complete {
					t.Fatalf("full_project fallback (%s) failed: err=%v", name, err)
				}
				if !copiedTargetSet(completed.Result)["pkg/b/b.go"] {
					t.Fatalf("deliverable test %s must fall back to full_project", name)
				}
			})
		}
	})
}

func TestShellProjectPackageClosureExcludesUnreferencedRootNonGoFiles(t *testing.T) {
	extra := map[string]string{
		"README.md":           "# Initial README\n",
		"Makefile":            "all:\n\tgo test ./...\n",
		"config.example.yaml": "port: 8080\n",
	}
	request, execution, root, _ := projectClosureFixture(t, extra, func(checkName string) string {
		return fmt.Sprintf("package checks\nimport (\"testing\"; \"fixture/pkg/a\")\nfunc %s(t *testing.T){ if a.Value()!=7 { t.Fatal(\"bad\") } }\n", checkName)
	})
	completed, err := NewRuntimeAdapter().executeShellProjectConjunction(context.Background(), request, execution)
	if err != nil || !completed.Conjunction.Complete {
		t.Fatalf("closure execution failed: err=%v result=%+v", err, completed.Result)
	}
	copied := copiedTargetSet(completed.Result)
	for _, excluded := range []string{"README.md", "Makefile", "config.example.yaml", "pkg/b/b.go", "pkg/b/b_test.go"} {
		if copied[excluded] {
			t.Fatalf("unreferenced file %q must not appear in package_closure OwnerRevisionSet, got %v", excluded, copied)
		}
	}
	reqForDeps := RuntimeCommandRequest{
		WorkspaceID:       request.WorkspaceID,
		ManagedValidation: request.ManagedValidation,
	}
	ownerSet, err := shellValidationOwnerDependencies("definition", reqForDeps, completed.Result.validationCopiedInputs)
	if err != nil {
		t.Fatal(err)
	}

	writeNativeStructureSource(t, root, "README.md", "# Updated README\nmore docs\n")
	writeNativeStructureSource(t, root, "config.example.yaml", "port: 9090\n")
	observedAfterDocEdit, missing, err := observeShellValidationCopiedInputs(context.Background(), root, ownerSet)
	if err != nil || missing {
		t.Fatalf("observeShellValidationCopiedInputs after doc/config edit: missing=%v err=%v", missing, err)
	}
	afterDocEdit, err := shellValidationOwnerDependencies("definition", reqForDeps, observedAfterDocEdit)
	if err != nil {
		t.Fatal(err)
	}
	if afterDocEdit.SetHash != ownerSet.SetHash {
		t.Fatalf("unrelated root doc/config edit changed OwnerRevisionSet hash: before=%s after=%s", ownerSet.SetHash, afterDocEdit.SetHash)
	}
}

func TestShellProjectPackageClosureFailureDiagnosticPreservesInputReview(t *testing.T) {
	recipe, requirement, _ := conjunctiveSourceRequirement(t)
	recipe.AdapterRef = modulecommon.ValidationRecipeAdapterProjectMultiFailureDiagnostic
	recipe.InputReviewProtocolRef = runtimecontract.RuntimeValidationInputReviewProtocol
	checks, ok := shellValidationCheckAttestations(recipe, requirement)
	if !ok {
		t.Fatal("missing multi-failure check attestations")
	}
	target := shellValidationNativeCheckTargetRef(requirement, checks...)
	var testBody strings.Builder
	testBody.WriteString("package checks\nimport (\"testing\"; \"fixture/pkg/a\")\n")
	for _, check := range checks {
		fmt.Fprintf(&testBody, "func %s(t *testing.T){ if a.Value()==7 { t.Fatal(\"expected failure\") } }\n", check.NativeCheckRef)
	}
	root, internal := t.TempDir(), t.TempDir()
	files := map[string]string{
		"go.mod":              "module fixture\ngo 1.26\n",
		"README.md":           "# Docs\n",
		"config.example.yaml": "port: 8080\n",
		"pkg/a/a.go":          "package a\nfunc Value() int { return 7 }\n",
		"pkg/a/a_test.go":     "package a\nimport \"testing\"\nfunc TestA(t *testing.T){ if Value() != 7 { t.Fatal(\"a\") } }\n",
		"pkg/b/b.go":          "package b\nfunc Other() int { return 99 }\n",
		"pkg/b/b_test.go":     "package b\nimport \"testing\"\nfunc TestB(t *testing.T){ if Other() != 99 { t.Fatal(\"b\") } }\n",
		target:                testBody.String(),
	}
	var refs []string
	for ref, body := range files {
		writeNativeStructureSource(t, root, ref, body)
		refs = append(refs, ref)
	}
	slices.Sort(refs)
	manifest := shellTestWorkspaceManifestBinding("closure-diag", refs)
	surfaces := shellValidationSurfaces(
		[]runtimecontract.RuntimeValidationRecipe{recipe},
		[]runtimecontract.RuntimeValidationRecipe{recipe},
		[]runtimecontract.RuntimeValidationRecipe{recipe},
		[]runtimecontract.RuntimeValidationProofRequirement{requirement},
		manifest,
		"policy",
		root,
	)
	if len(surfaces) != 1 || len(surfaces[0].ProofRequirementBindings) != 1 {
		var diag any
		if len(surfaces) == 1 && len(surfaces[0].ProofRequirementUnavailabilities) > 0 {
			diag = surfaces[0].ProofRequirementUnavailabilities[0].OriginalDiagnostic
		}
		t.Fatalf("expected 1 published validation surface, diag=%+v surfaces=%+v", diag, surfaces)
	}
	request := RuntimeCommandRequest{
		WorkspaceID:                   "ws",
		RunID:                         "run",
		StepID:                        "dispatch/op",
		WorkspaceDeliverableDirectory: root,
		WorkspaceInternalDirectory:    internal,
		ValidationRecipeID:            recipe.ID,
		ValidationRecipes:             []runtimecontract.RuntimeValidationRecipe{recipe},
		Command:                       recipe.Command,
		Args:                          recipe.Args,
		TimeoutMillis:                 120000,
		TargetRefs:                    []string{target},
		ValidationScopeTargetRefs:     refs,
		ValidationCheckAttestations:   checks,
		validationProofBinding:        surfaces[0].ProofRequirementBindings[0],
		ManagedValidation: runtimecontract.RuntimeManagedValidation{
			RuntimeManaged: true,
			Kind:           runtimecontract.RuntimeBlockKindManagedValidationSession,
		},
	}
	if err := instrumentManagedValidationNativeChecks(&request); err != nil {
		t.Fatal(err)
	}
	execution := runtimecontract.RuntimeOperationExecutionContext{
		WorkspaceID:                   request.WorkspaceID,
		RunID:                         request.RunID,
		DispatchID:                    "dispatch",
		OperationID:                   "op",
		WorkspaceDeliverableDirectory: root,
		WorkspaceInternalDirectory:    internal,
		Execution: runtimecontract.RuntimeOperationExecutionEnvelope{
			ExecutionKey:        runtimecontract.StableRuntimeOperationExecutionKey(request.WorkspaceID, request.RunID, "dispatch", "op"),
			Fence:               1,
			OperationHash:       "closure-diag-op-hash",
			AuthorityHash:       "closure-diag-auth-hash",
			ExpectedEffectScope: runtimecontract.RuntimeEffectEphemeralSession,
			IdempotencyClass:    runtimecontract.RuntimeOperationIdempotencyAtMostOnce,
		},
	}

	completed, err := NewRuntimeAdapter().executeShellProjectConjunction(context.Background(), request, execution)
	if err == nil {
		t.Fatal("expected test failure")
	}
	copied := copiedTargetSet(completed.Result)
	if copied["README.md"] || copied["config.example.yaml"] || copied["pkg/b/b.go"] {
		t.Fatalf("closure should exclude unrelated root docs and pkg/b even on failure, got %v", copied)
	}
	diag := completed.Result.ValidationFailureDiagnostic
	if diag == nil {
		t.Fatalf("expected ValidationFailureDiagnostic, got %+v", completed.Result)
	}
	if diag.Class != runtimecontract.ValidationDiagnosticTestFailed || diag.OwnerCode == "validation_failure_input_changed" {
		t.Fatalf("expected real validation_test_failed diagnostic (not input_changed), got %+v", diag)
	}
	if len(completed.Conjunction.Stages) < 5 {
		t.Fatalf("expected independent failure diagnostic stages in conjunction, got %d stages", len(completed.Conjunction.Stages))
	}
	if !slices.Contains(diag.TargetRefs, "pkg/a/a.go") {
		t.Fatalf("expected attributed failure target pkg/a/a.go in diagnostic TargetRefs, got %v", diag.TargetRefs)
	}

	// Negative checks for shellClosureDirectoryMatchesInputReview:
	// 1) Omitting mandatory root module file or isolated check file must fail closed.
	effective := make([]string, 0, len(copied))
	for ref := range copied {
		effective = append(effective, ref)
	}
	slices.Sort(effective)
	if !shellClosureDirectoryMatchesInputReview(root, effective, request.validationProofBinding) {
		t.Fatal("expected shellClosureDirectoryMatchesInputReview to match intact sealed inputs")
	}
	withoutGoMod := slices.DeleteFunc(slices.Clone(effective), func(ref string) bool { return ref == "go.mod" })
	if shellClosureDirectoryMatchesInputReview(root, withoutGoMod, request.validationProofBinding) {
		t.Fatal("expected shellClosureDirectoryMatchesInputReview to fail closed when go.mod is omitted")
	}
	withoutTarget := slices.DeleteFunc(slices.Clone(effective), func(ref string) bool { return ref == target })
	if shellClosureDirectoryMatchesInputReview(root, withoutTarget, request.validationProofBinding) {
		t.Fatal("expected shellClosureDirectoryMatchesInputReview to fail closed when isolated check file is omitted")
	}
	// 2) Mutating a copied input inside the closure sandbox must fail hash verification.
	tamperDir := t.TempDir()
	for _, ref := range effective {
		srcBytes, rErr := os.ReadFile(filepath.Join(root, filepath.FromSlash(ref)))
		if rErr != nil {
			t.Fatal(rErr)
		}
		writeNativeStructureSource(t, tamperDir, ref, string(srcBytes))
	}
	writeNativeStructureSource(t, tamperDir, target, testBody.String()+"\n// tampered\n")
	if shellClosureDirectoryMatchesInputReview(tamperDir, effective, request.validationProofBinding) {
		t.Fatal("expected shellClosureDirectoryMatchesInputReview to fail when closure sandbox input_test.go is tampered")
	}
}
