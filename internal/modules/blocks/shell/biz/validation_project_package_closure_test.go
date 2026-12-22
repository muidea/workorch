package shell

import (
	"context"
	"fmt"
	"github.com/muidea/workorch/internal/modules/blocks/shell/biz/toolchain"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	modulecommon "github.com/muidea/workorch/internal/modules/blocks/shell/pkg/common"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

func projectClosureFixture(t *testing.T, extraFiles map[string]string, cwiBodyFunc func(checkName string) string) (toolchain.CommandRequest, runtimecontract.RuntimeOperationExecutionContext, string, string) {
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
	request := toolchain.CommandRequest{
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

func copiedTargetSet(result toolchain.CommandResult) map[string]bool {
	out := make(map[string]bool, len(result.ValidationCopiedInputs))
	for _, in := range result.ValidationCopiedInputs {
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

	reqForDeps := toolchain.CommandRequest{
		WorkspaceID:       request.WorkspaceID,
		ManagedValidation: request.ManagedValidation,
	}
	ownerSet, err := shellValidationOwnerDependencies("definition", reqForDeps, completed.Result.ValidationCopiedInputs)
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
	reqForDeps := toolchain.CommandRequest{
		WorkspaceID:       request.WorkspaceID,
		ManagedValidation: request.ManagedValidation,
	}
	ownerSet, err := shellValidationOwnerDependencies("definition", reqForDeps, completed.Result.ValidationCopiedInputs)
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
	binding := surfaces[0].ProofRequirementBindings[0]
	var reviewedTargets []string
	for _, f := range binding.InputReview.Files {
		reviewedTargets = append(reviewedTargets, f.TargetRef)
	}
	if !slices.Contains(reviewedTargets, "go.mod") || !slices.Contains(reviewedTargets, target) ||
		slices.Contains(reviewedTargets, "README.md") || slices.Contains(reviewedTargets, "config.example.yaml") ||
		slices.Contains(reviewedTargets, "pkg/b/b.go") {
		t.Fatalf("pure Go package_closure InputReview.Files unexpected: %v", reviewedTargets)
	}
	request := toolchain.CommandRequest{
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
		ValidationProofBinding:        binding,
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

	reqForDeps := toolchain.CommandRequest{
		WorkspaceID:       request.WorkspaceID,
		ManagedValidation: request.ManagedValidation,
	}
	ownerSet, err := shellValidationOwnerDependencies("definition", reqForDeps, completed.Result.ValidationCopiedInputs)
	if err != nil {
		t.Fatal(err)
	}
	assertInputReviewSubsetOfOwnerSet(t, binding, ownerSet)

	// Reconstruct the closure sandbox and verify unrelated root doc/config edits in
	// deliverable root neither alter ownerSet nor invalidate shellProjectDiagnosticInputCurrent.
	writeNativeStructureSource(t, root, "README.md", "# Updated README\nmore docs\n")
	writeNativeStructureSource(t, root, "config.example.yaml", "port: 9090\n")
	observedAfterDocEdit, missing, err := observeShellValidationCopiedInputs(context.Background(), root, ownerSet)
	if err != nil || missing {
		t.Fatalf("observeShellValidationCopiedInputs after doc edit: missing=%v err=%v", missing, err)
	}
	afterDocEdit, err := shellValidationOwnerDependencies("definition", reqForDeps, observedAfterDocEdit)
	if err != nil || afterDocEdit.SetHash != ownerSet.SetHash {
		t.Fatalf("unrelated doc/config edit changed package_closure OwnerRevisionSet: err=%v before=%s after=%s", err, ownerSet.SetHash, afterDocEdit.SetHash)
	}

	// Verify closure manifest copied inputs retain go.mod and targetRef; unit-level
	// shellProjectDiagnosticInputCurrent checks live in toolchain/golang.
	if !copied["go.mod"] || !copied[target] {
		t.Fatalf("closure copied inputs missing go.mod or target: %+v", copied)
	}
}

func assertInputReviewSubsetOfOwnerSet(
	t *testing.T,
	binding runtimecontract.RuntimeValidationProofRequirementBinding,
	ownerSet runtimecontract.RuntimeOwnerRevisionSet,
) {
	t.Helper()
	revByRef := make(map[string]string, len(ownerSet.Entries))
	for _, entry := range ownerSet.Entries {
		revByRef[entry.ResourceID] = entry.Revision
	}
	for _, file := range binding.InputReview.Files {
		gotRev, ok := revByRef[file.TargetRef]
		if !ok || gotRev != file.ContentHash {
			t.Fatalf("InputReview.Files entry %q (%s) missing or mismatched in OwnerRevisionSet (got=%q, ok=%v)", file.TargetRef, file.ContentHash, gotRev, ok)
		}
	}
}

func TestProjectPackageClosureAndFullProjectParityForInputReviewAndOwnerRevisionSet(t *testing.T) {
	runScenario := func(t *testing.T, name string, adapter string, extra map[string]string, isolatedTestBody func([]runtimecontract.RuntimeValidationCheckAttestationBinding) string, wantDocInReview, wantPkgBInCopied bool) {
		t.Helper()
		t.Run(name, func(t *testing.T) {
			root, internal := t.TempDir(), t.TempDir()
			recipe := isolatedInputRecipe()
			recipe.AdapterRef = adapter
			recipe.InputReviewProtocolRef = runtimecontract.RuntimeValidationInputReviewProtocol
			requirement := shellValidationProofRequirementForTest(t, recipe.ID, "parity-cwi")
			if adapter == modulecommon.ValidationRecipeAdapterProjectMultiFailureArtifact {
				_, multiReq, _ := conjunctiveSourceRequirement(t)
				requirement = multiReq
				requirement.ValidationRecipeID = recipe.ID
			}
			requirement.Hash = runtimecontract.StableRuntimeValidationProofRequirementHash(requirement)
			checks, ok := shellValidationCheckAttestations(recipe, requirement)
			if !ok {
				t.Fatal("missing check attestations")
			}
			target := shellValidationNativeCheckTargetRef(requirement, checks...)
			files := map[string]string{
				"go.mod":              "module fixture\ngo 1.26\n",
				"README.md":           "# Project README\n",
				"config.example.yaml": "port: 8080\n",
				"pkg/a/a.go":          "package a\nfunc Value() int { return 7 }\n",
				"pkg/a/a_test.go":     "package a\nimport \"testing\"\nfunc TestA(t *testing.T){ if Value()!=7 { t.Fatal(\"a\") } }\n",
				"pkg/b/b.go":          "package b\nfunc Other() int { return 99 }\n",
				"pkg/b/b_test.go":     "package b\nimport \"testing\"\nfunc TestB(t *testing.T){ if Other()!=99 { t.Fatal(\"b\") } }\n",
				target:                isolatedTestBody(checks),
			}
			for k, v := range extra {
				files[k] = v
			}
			var refs []string
			for ref, body := range files {
				writeNativeStructureSource(t, root, ref, body)
				refs = append(refs, ref)
			}
			slices.Sort(refs)
			manifest := shellTestWorkspaceManifestBinding("parity-"+name, refs)
			surfaces := shellValidationSurfaces([]runtimecontract.RuntimeValidationRecipe{recipe}, []runtimecontract.RuntimeValidationRecipe{recipe}, []runtimecontract.RuntimeValidationRecipe{recipe}, []runtimecontract.RuntimeValidationProofRequirement{requirement}, manifest, "policy", root)
			if len(surfaces) != 1 || len(surfaces[0].ProofRequirementBindings) != 1 {
				t.Fatalf("expected 1 validation binding, got surfaces=%+v", surfaces)
			}
			binding := surfaces[0].ProofRequirementBindings[0]
			var reviewed []string
			for _, f := range binding.InputReview.Files {
				reviewed = append(reviewed, f.TargetRef)
			}
			if slices.Contains(reviewed, "README.md") != wantDocInReview {
				t.Fatalf("README.md in InputReview.Files = %v, want %v (reviewed=%v)", slices.Contains(reviewed, "README.md"), wantDocInReview, reviewed)
			}

			request := toolchain.CommandRequest{
				WorkspaceID: "ws", RunID: "run", StepID: "dispatch/op",
				WorkspaceDeliverableDirectory: root, WorkspaceInternalDirectory: internal,
				ValidationRecipeID: recipe.ID, ValidationRecipes: []runtimecontract.RuntimeValidationRecipe{recipe},
				Command: recipe.Command, Args: recipe.Args, TimeoutMillis: 120000,
				TargetRefs: []string{target}, ValidationScopeTargetRefs: refs,
				ValidationCheckAttestations: checks, ValidationProofBinding: binding,
				ManagedValidation: runtimecontract.RuntimeManagedValidation{RuntimeManaged: true, Kind: runtimecontract.RuntimeBlockKindManagedValidationSession},
			}
			if err := instrumentManagedValidationNativeChecks(&request); err != nil {
				t.Fatal(err)
			}
			execution := runtimecontract.RuntimeOperationExecutionContext{
				WorkspaceID: request.WorkspaceID, RunID: request.RunID, DispatchID: "dispatch", OperationID: "op",
				WorkspaceDeliverableDirectory: root, WorkspaceInternalDirectory: internal,
				Execution: runtimecontract.RuntimeOperationExecutionEnvelope{
					ExecutionKey:        runtimecontract.StableRuntimeOperationExecutionKey(request.WorkspaceID, request.RunID, "dispatch", "op"),
					Fence:               1,
					OperationHash:       "parity-op-hash",
					AuthorityHash:       "parity-auth-hash",
					ExpectedEffectScope: runtimecontract.RuntimeEffectEphemeralSession,
					IdempotencyClass:    runtimecontract.RuntimeOperationIdempotencyAtMostOnce,
				},
			}
			completed, execErr := NewRuntimeAdapter().executeShellProjectConjunction(context.Background(), request, execution)
			if execErr == nil {
				t.Fatal("expected controlled test failure")
			}
			copied := copiedTargetSet(completed.Result)
			if copied["pkg/b/b.go"] != wantPkgBInCopied {
				t.Fatalf("pkg/b/b.go copied = %v, want %v", copied["pkg/b/b.go"], wantPkgBInCopied)
			}
			ownerSet, err := shellValidationOwnerDependencies("definition", toolchain.CommandRequest{WorkspaceID: request.WorkspaceID, ManagedValidation: request.ManagedValidation}, completed.Result.ValidationCopiedInputs)
			if err != nil {
				t.Fatal(err)
			}
			assertInputReviewSubsetOfOwnerSet(t, binding, ownerSet)
			if completed.Result.ValidationFailureDiagnostic == nil || completed.Result.ValidationFailureDiagnostic.OwnerCode == "validation_failure_input_changed" {
				t.Fatalf("unexpected input_changed diagnostic: %+v", completed.Result.ValidationFailureDiagnostic)
			}
		})
	}

	failBody := func(checks []runtimecontract.RuntimeValidationCheckAttestationBinding) string {
		return fmt.Sprintf("package checks\nimport (\"testing\"; \"fixture/pkg/a\")\nfunc %s(t *testing.T){ if a.Value()==7 { t.Fatal(\"fail\") } }\n", checks[0].NativeCheckRef)
	}
	runScenario(t, "deliverable_os_exec_fallback", modulecommon.ValidationRecipeAdapterProjectMultiFailureDiagnostic,
		map[string]string{"pkg/a/a_test.go": "package a\nimport (\"os/exec\"; \"testing\")\nfunc TestA(t *testing.T){ _ = exec.Command; if Value()!=7 { t.Fatal(\"a\") } }\n"},
		failBody, false, true)
	runScenario(t, "isolated_os_exec_go_module_closure", modulecommon.ValidationRecipeAdapterProjectMultiFailureDiagnostic, nil,
		func(checks []runtimecontract.RuntimeValidationCheckAttestationBinding) string {
			return fmt.Sprintf("package checks\nimport (\"os/exec\"; \"testing\"; \"fixture/pkg/a\")\nfunc %s(t *testing.T){ _ = exec.Command; if a.Value()==7 { t.Fatal(\"fail\") } }\n", checks[0].NativeCheckRef)
		}, false, true)
	runScenario(t, "go_work_sum_full_project", modulecommon.ValidationRecipeAdapterProjectMultiFailureDiagnostic,
		map[string]string{"go.work.sum": ""},
		failBody, true, true)
	runScenario(t, "isolated_parent_traversal_full_project", modulecommon.ValidationRecipeAdapterProjectMultiFailureDiagnostic, nil,
		func(checks []runtimecontract.RuntimeValidationCheckAttestationBinding) string {
			return fmt.Sprintf("package checks\nimport (\"testing\"; \"fixture/pkg/a\")\nfunc %s(t *testing.T){ _ = \"../README.md\"; if a.Value()==7 { t.Fatal(\"fail\") } }\n", checks[0].NativeCheckRef)
		}, true, true)
	runScenario(t, "isolated_directory_walk_full_project", modulecommon.ValidationRecipeAdapterProjectMultiFailureDiagnostic, nil,
		func(checks []runtimecontract.RuntimeValidationCheckAttestationBinding) string {
			return fmt.Sprintf("package checks\nimport (\"os\"; \"testing\"; \"fixture/pkg/a\")\nfunc %s(t *testing.T){ _, _ = os.ReadDir(\".\"); if a.Value()==7 { t.Fatal(\"fail\") } }\n", checks[0].NativeCheckRef)
		}, true, true)
	runScenario(t, "artifact_protocol_go_module_closure", modulecommon.ValidationRecipeAdapterProjectMultiFailureArtifact, nil,
		func(checks []runtimecontract.RuntimeValidationCheckAttestationBinding) string {
			var b strings.Builder
			b.WriteString("package checks\nimport (\"testing\"; \"fixture/pkg/a\")\n")
			for _, c := range checks {
				fmt.Fprintf(&b, "func %s(t *testing.T){ if a.Value()==7 { t.Fatal(\"fail\") } }\n", c.NativeCheckRef)
			}
			return b.String()
		}, false, true)
}

func TestProjectPackageClosureAllowsEllipsisButRejectsParentTraversal(t *testing.T) {
	request, execution, _, target := projectClosureFixture(t, map[string]string{
		"README.md":         "# Unrelated root doc\n",
		"Makefile":          "all:\n\tgo test ./...\n",
		"pkg/a/ellipsis.go": "package a\nfunc Ellipsis() string { return \"waiting...\" }\n",
	}, func(checkName string) string {
		return fmt.Sprintf("package checks\nimport (\"testing\"; \"fixture/pkg/a\")\nfunc %s(t *testing.T){\n\tif a.Value()!=7 || a.Ellipsis() != \"waiting...\" { t.Fatal(\"bad...\") }\n}\n", checkName)
	})
	completed, err := NewRuntimeAdapter().executeShellProjectConjunction(context.Background(), request, execution)
	if err != nil || completed.Conjunction == nil || !completed.Conjunction.Complete {
		t.Fatalf("closure with ellipsis literal failed: err=%v conjunction=%+v", err, completed.Conjunction)
	}
	copied := copiedTargetSet(completed.Result)
	if copied["README.md"] || copied["Makefile"] || copied["pkg/b/b.go"] {
		t.Fatalf("closure with ellipsis fallback unexpectedly copied %v", copied)
	}
	if !copied["pkg/a/ellipsis.go"] || !copied[target] || !copied["go.mod"] {
		t.Fatalf("closure missing expected dependency files: %v", copied)
	}
}

func TestProjectGoModuleClosureExcludesUnreferencedRootNonGoFilesDespiteDeliverableExecTests(t *testing.T) {
	t.Run("deliverable_exec_and_syscall_narrows_to_go_module_closure", func(t *testing.T) {
		extra := map[string]string{
			"README.md":           "# Root README\n",
			"Makefile":            "all:\n\tgo test ./...\n",
			"config.example.yaml": "port: 8080\n",
			"plan":                "release plan\n",
			"docs/guide.md":       "documentation\n",
			"workorch_validation/project/0000000000000000000000000000000000000000000000000000000000000000/input_test.go": "package broken\nfunc Broken( {\n",
			"cmd/tool/main.go": "package main\nimport (\"fmt\"; \"os\"; \"os/signal\"; \"syscall\")\nfunc main(){ c := make(chan os.Signal, 1); signal.Notify(c, syscall.SIGTERM); _ = \"planning\"; fmt.Println(\"ok\") }\n",
			"pkg/a/a_test.go":  "package a\nimport (\"os\"; \"os/exec\"; \"syscall\"; \"testing\")\nfunc TestA(t *testing.T){ _, _ = os.Getwd(); _ = exec.Command; _ = syscall.SIGTERM; if Value() != 7 { t.Fatal(\"mismatch\") } }\n",
		}
		request, execution, root, target := projectClosureFixture(t, extra, func(checkName string) string {
			return fmt.Sprintf("package checks\nimport (\"testing\"; \"fixture/pkg/a\")\nfunc %s(t *testing.T){ if a.Value()!=7 { t.Fatal(\"bad\") } }\n", checkName)
		})
		completed, err := NewRuntimeAdapter().executeShellProjectConjunction(context.Background(), request, execution)
		if err != nil || completed.Conjunction == nil || !completed.Conjunction.Complete {
			t.Fatalf("go_module_closure execution failed: err=%v conjunction=%+v", err, completed.Conjunction)
		}
		copied := copiedTargetSet(completed.Result)
		for _, mustCopy := range []string{"go.mod", "cmd/tool/main.go", "pkg/a/a.go", "pkg/a/a_test.go", "pkg/b/b.go", target} {
			if !copied[mustCopy] {
				t.Fatalf("go_module_closure omitted module file %q; copied=%v", mustCopy, copied)
			}
		}
		for _, mustExclude := range []string{"README.md", "Makefile", "config.example.yaml", "plan", "docs/guide.md"} {
			if copied[mustExclude] {
				t.Fatalf("go_module_closure unexpectedly copied unreferenced non-Go entry %q", mustExclude)
			}
		}
		for ref := range copied {
			if strings.Contains(ref, "0000000000000000") {
				t.Fatalf("go_module_closure leaked unrelated validation harness %q", ref)
			}
		}
		ownerSet, err := shellValidationOwnerDependencies("definition", toolchain.CommandRequest{WorkspaceID: request.WorkspaceID, ManagedValidation: request.ManagedValidation}, completed.Result.ValidationCopiedInputs)
		if err != nil {
			t.Fatal(err)
		}
		writeNativeStructureSource(t, root, "README.md", "# Modified README\n")
		writeNativeStructureSource(t, root, "config.example.yaml", "port: 9090\n")
		observed, missing, err := observeShellValidationCopiedInputs(context.Background(), root, ownerSet)
		if err != nil || missing {
			t.Fatalf("observe after doc edit: missing=%v err=%v", missing, err)
		}
		afterEdit, err := shellValidationOwnerDependencies("definition", toolchain.CommandRequest{WorkspaceID: request.WorkspaceID, ManagedValidation: request.ManagedValidation}, observed)
		if err != nil || afterEdit.SetHash != ownerSet.SetHash {
			t.Fatalf("doc edit invalidated go_module_closure OwnerRevisionSet: err=%v before=%s after=%s", err, ownerSet.SetHash, afterEdit.SetHash)
		}
	})

	t.Run("non_io_deliverable_test_does_not_pull_referenced_non_go_files", func(t *testing.T) {
		extra := map[string]string{
			"README.md":           "# Root README\n",
			"Makefile":            "all:\n\tgo test ./...\n",
			"config.example.yaml": "port: 8080\n",
			"pkg/a/a_test.go":     "package a\nimport \"testing\"\nfunc TestA(t *testing.T){ _ = \"config.example.yaml\"; _ = \"README.md\"; if Value() != 7 { t.Fatal(\"bad\") } }\n",
		}
		request, execution, _, _ := projectClosureFixture(t, extra, func(checkName string) string {
			return fmt.Sprintf("package checks\nimport (\"testing\"; \"fixture/pkg/a\")\nfunc %s(t *testing.T){ if a.Value()!=7 { t.Fatal(\"bad\") } }\n", checkName)
		})
		completed, err := NewRuntimeAdapter().executeShellProjectConjunction(context.Background(), request, execution)
		if err != nil || completed.Conjunction == nil || !completed.Conjunction.Complete {
			t.Fatalf("go_module_closure with non-I/O test failed: err=%v conjunction=%+v", err, completed.Conjunction)
		}
		copied := copiedTargetSet(completed.Result)
		for _, mustExclude := range []string{"README.md", "Makefile", "config.example.yaml"} {
			if copied[mustExclude] {
				t.Fatalf("non-I/O deliverable test unexpectedly copied %q (copied=%v)", mustExclude, copied)
			}
		}
	})

	t.Run("selective_extra_files_copies_only_referenced_config", func(t *testing.T) {
		extra := map[string]string{
			"README.md":           "# Root README\n",
			"Makefile":            "all:\n\tgo test ./...\n",
			"config.example.yaml": "port: 8080\n",
			"cmd/tool/main.go":    "package main\nconst DefaultConfig = \"config.example.yaml\"\nfunc main(){ _ = DefaultConfig }\n",
			"pkg/a/a_test.go":     "package a\nimport (\"os/exec\"; \"testing\")\nfunc TestA(t *testing.T){ _ = exec.Command; if Value() != 7 { t.Fatal(\"bad\") } }\n",
		}
		request, execution, root, _ := projectClosureFixture(t, extra, func(checkName string) string {
			return fmt.Sprintf("package checks\nimport (\"testing\"; \"fixture/pkg/a\")\nfunc %s(t *testing.T){ if a.Value()!=7 { t.Fatal(\"bad\") } }\n", checkName)
		})
		completed, err := NewRuntimeAdapter().executeShellProjectConjunction(context.Background(), request, execution)
		if err != nil || completed.Conjunction == nil || !completed.Conjunction.Complete {
			t.Fatalf("go_module_closure selective ExtraFiles failed: err=%v conjunction=%+v", err, completed.Conjunction)
		}
		copied := copiedTargetSet(completed.Result)
		if !copied["config.example.yaml"] {
			t.Fatalf("selective ExtraFiles missing config.example.yaml: %v", copied)
		}
		if copied["README.md"] || copied["Makefile"] {
			t.Fatalf("selective ExtraFiles unexpectedly copied unreferenced files: %v", copied)
		}
		ownerSet, err := shellValidationOwnerDependencies("definition", toolchain.CommandRequest{WorkspaceID: request.WorkspaceID, ManagedValidation: request.ManagedValidation}, completed.Result.ValidationCopiedInputs)
		if err != nil {
			t.Fatal(err)
		}
		writeNativeStructureSource(t, root, "README.md", "# Updated README\n")
		observed, missing, err := observeShellValidationCopiedInputs(context.Background(), root, ownerSet)
		if err != nil || missing {
			t.Fatalf("observe after README edit: missing=%v err=%v", missing, err)
		}
		afterEdit, err := shellValidationOwnerDependencies("definition", toolchain.CommandRequest{WorkspaceID: request.WorkspaceID, ManagedValidation: request.ManagedValidation}, observed)
		if err != nil || afterEdit.SetHash != ownerSet.SetHash {
			t.Fatalf("README edit invalidated selective go_module_closure OwnerRevisionSet: err=%v before=%s after=%s", err, ownerSet.SetHash, afterEdit.SetHash)
		}
	})

	for name, aTestBody := range map[string]string{
		"references_readme": "package a\nimport \"testing\"\nfunc TestA(t *testing.T){ _ = \"../../README.md\"; if Value() != 7 { t.Fatal(\"bad\") } }\n",
		"invokes_make":      "package a\nimport (\"os/exec\"; \"testing\")\nfunc TestA(t *testing.T){ _ = exec.Command(\"make\", \"test\"); if Value() != 7 { t.Fatal(\"bad\") } }\n",
	} {
		t.Run("fail_closed_when_"+name, func(t *testing.T) {
			extra := map[string]string{
				"README.md":           "# Root README\n",
				"Makefile":            "all:\n\tgo test ./...\n",
				"config.example.yaml": "port: 8080\n",
				"pkg/a/a_test.go":     aTestBody,
			}
			request, execution, _, _ := projectClosureFixture(t, extra, func(checkName string) string {
				return fmt.Sprintf("package checks\nimport (\"testing\"; \"fixture/pkg/a\")\nfunc %s(t *testing.T){ if a.Value()!=7 { t.Fatal(\"bad\") } }\n", checkName)
			})
			completed, err := NewRuntimeAdapter().executeShellProjectConjunction(context.Background(), request, execution)
			if err != nil || completed.Conjunction == nil || !completed.Conjunction.Complete {
				t.Fatalf("full_project fallback (%s) failed: err=%v", name, err)
			}
			copied := copiedTargetSet(completed.Result)
			if !copied["README.md"] || !copied["Makefile"] || !copied["config.example.yaml"] {
				t.Fatalf("%s must fall back to full_project and copy root non-Go files, got %v", name, copied)
			}
		})
	}
}

func TestProjectArtifactTargetClosureExcludesDeliverableGoFiles(t *testing.T) {
	root, internal := t.TempDir(), t.TempDir()
	recipe := isolatedInputRecipe()
	recipe.AdapterRef = modulecommon.ValidationRecipeAdapterProjectMultiFailureArtifact
	recipe.InputReviewProtocolRef = runtimecontract.RuntimeValidationInputReviewProtocol
	_, requirement, _ := conjunctiveSourceRequirement(t)
	requirement.ValidationRecipeID = recipe.ID
	requirement.Hash = runtimecontract.StableRuntimeValidationProofRequirementHash(requirement)
	checks, ok := shellValidationCheckAttestations(recipe, requirement)
	if !ok {
		t.Fatal("missing check attestations")
	}
	target := shellValidationNativeCheckTargetRef(requirement, checks...)
	var body strings.Builder
	body.WriteString("package checks\nimport (\"os\"; \"path/filepath\"; \"strings\"; \"testing\")\n")
	body.WriteString("func artifactModuleRoot(t *testing.T) string {\n\tt.Helper()\n\tdir, err := os.Getwd()\n\tif err != nil { t.Fatal(err) }\n\tfor {\n\t\tif _, err := os.Stat(filepath.Join(dir, \"go.mod\")); err == nil { return dir }\n\t\tparent := filepath.Dir(dir)\n\t\tif parent == dir { t.Fatal(\"go.mod not found\") }\n\t\tdir = parent\n\t}\n}\n")
	for _, c := range checks {
		fmt.Fprintf(&body, "func %s(t *testing.T){\n\troot := artifactModuleRoot(t)\n\tr, err := os.ReadFile(filepath.Join(root, \"README.md\"))\n\tif err != nil || !strings.Contains(string(r), \"MCP\") { t.Fatalf(\"bad readme: %%v\", err) }\n\tc, err := os.ReadFile(filepath.Join(root, \"mcp-config.json\"))\n\tif err != nil || !strings.Contains(string(c), \"server\") { t.Fatalf(\"bad cfg: %%v\", err) }\n}\n", c.NativeCheckRef)
	}
	files := map[string]string{
		"go.mod":          "module fixture\ngo 1.26\n",
		"README.md":       "# MCP LSP-Bridge\n",
		"mcp-config.json": "{\"server\":\"ok\"}\n",
		"pkg/a/a.go":      "package a\nfunc Value() int { return 7 }\n",
		"pkg/b/b.go":      "package b\nfunc Other() int { return 99 }\n",
		target:            body.String(),
	}
	var refs []string
	for ref, content := range files {
		writeNativeStructureSource(t, root, ref, content)
		refs = append(refs, ref)
	}
	slices.Sort(refs)
	manifest := shellTestWorkspaceManifestBinding("artifact-target-closure", refs)
	surfaces := shellValidationSurfaces([]runtimecontract.RuntimeValidationRecipe{recipe}, []runtimecontract.RuntimeValidationRecipe{recipe}, []runtimecontract.RuntimeValidationRecipe{recipe}, []runtimecontract.RuntimeValidationProofRequirement{requirement}, manifest, "policy", root)
	if len(surfaces) != 1 || len(surfaces[0].ProofRequirementBindings) != 1 {
		t.Fatalf("expected 1 validation binding, got surfaces=%+v", surfaces)
	}
	binding := surfaces[0].ProofRequirementBindings[0]
	var reviewed []string
	for _, f := range binding.InputReview.Files {
		reviewed = append(reviewed, f.TargetRef)
	}
	for _, must := range []string{"go.mod", "README.md", "mcp-config.json", target} {
		if !slices.Contains(reviewed, must) {
			t.Fatalf("artifact_target_closure InputReview missing %q (reviewed=%v)", must, reviewed)
		}
	}
	for _, mustExclude := range []string{"pkg/a/a.go", "pkg/b/b.go"} {
		if slices.Contains(reviewed, mustExclude) {
			t.Fatalf("artifact_target_closure InputReview unexpectedly included %q (reviewed=%v)", mustExclude, reviewed)
		}
	}
	request := toolchain.CommandRequest{
		WorkspaceID: "ws", RunID: "run", StepID: "dispatch/op",
		WorkspaceDeliverableDirectory: root, WorkspaceInternalDirectory: internal,
		ValidationRecipeID: recipe.ID, ValidationRecipes: []runtimecontract.RuntimeValidationRecipe{recipe},
		Command: recipe.Command, Args: recipe.Args, TimeoutMillis: 120000,
		TargetRefs: []string{target}, ValidationScopeTargetRefs: refs,
		ValidationCheckAttestations: checks, ValidationProofBinding: binding,
		ManagedValidation: runtimecontract.RuntimeManagedValidation{RuntimeManaged: true, Kind: runtimecontract.RuntimeBlockKindManagedValidationSession},
	}
	if err := instrumentManagedValidationNativeChecks(&request); err != nil {
		t.Fatal(err)
	}
	execution := runtimecontract.RuntimeOperationExecutionContext{
		WorkspaceID: request.WorkspaceID, RunID: request.RunID, DispatchID: "dispatch", OperationID: "op",
		WorkspaceDeliverableDirectory: root, WorkspaceInternalDirectory: internal,
		Execution: runtimecontract.RuntimeOperationExecutionEnvelope{
			ExecutionKey:        runtimecontract.StableRuntimeOperationExecutionKey(request.WorkspaceID, request.RunID, "dispatch", "op"),
			Fence:               1,
			OperationHash:       "artifact-closure-op-hash",
			AuthorityHash:       "artifact-closure-auth-hash",
			ExpectedEffectScope: runtimecontract.RuntimeEffectEphemeralSession,
			IdempotencyClass:    runtimecontract.RuntimeOperationIdempotencyAtMostOnce,
		},
	}
	completed, execErr := NewRuntimeAdapter().executeShellProjectConjunction(context.Background(), request, execution)
	if execErr != nil || completed.Conjunction == nil || !completed.Conjunction.Complete {
		t.Fatalf("artifact_target_closure execution failed: err=%v conjunction=%+v", execErr, completed.Conjunction)
	}
	copied := copiedTargetSet(completed.Result)
	for _, must := range []string{"go.mod", "README.md", "mcp-config.json", target} {
		if !copied[must] {
			t.Fatalf("artifact_target_closure omitted %q (copied=%v)", must, copied)
		}
	}
	for _, mustExclude := range []string{"pkg/a/a.go", "pkg/b/b.go"} {
		if copied[mustExclude] {
			t.Fatalf("artifact_target_closure unexpectedly copied deliverable Go file %q (copied=%v)", mustExclude, copied)
		}
	}
	ownerSet, err := shellValidationOwnerDependencies("definition", toolchain.CommandRequest{WorkspaceID: request.WorkspaceID, ManagedValidation: request.ManagedValidation}, completed.Result.ValidationCopiedInputs)
	if err != nil {
		t.Fatal(err)
	}
	assertInputReviewSubsetOfOwnerSet(t, binding, ownerSet)
	writeNativeStructureSource(t, root, "pkg/a/a.go", "package a\nfunc Value() int { return 42 }\n")
	observed, missing, err := observeShellValidationCopiedInputs(context.Background(), root, ownerSet)
	if err != nil || missing {
		t.Fatalf("observe after Go edit: missing=%v err=%v", missing, err)
	}
	afterGoEdit, err := shellValidationOwnerDependencies("definition", toolchain.CommandRequest{WorkspaceID: request.WorkspaceID, ManagedValidation: request.ManagedValidation}, observed)
	if err != nil || afterGoEdit.SetHash != ownerSet.SetHash {
		t.Fatalf("Go file edit invalidated artifact_target_closure OwnerRevisionSet: before=%s after=%s err=%v", ownerSet.SetHash, afterGoEdit.SetHash, err)
	}
	writeNativeStructureSource(t, root, "README.md", "# MCP LSP-Bridge Updated\n")
	observedReadme, missing, err := observeShellValidationCopiedInputs(context.Background(), root, ownerSet)
	if err != nil || missing {
		t.Fatalf("observe after README edit: missing=%v err=%v", missing, err)
	}
	afterReadmeEdit, err := shellValidationOwnerDependencies("definition", toolchain.CommandRequest{WorkspaceID: request.WorkspaceID, ManagedValidation: request.ManagedValidation}, observedReadme)
	if err != nil || afterReadmeEdit.SetHash == ownerSet.SetHash {
		t.Fatalf("README edit failed to invalidate artifact_target_closure OwnerRevisionSet: before=%s after=%s err=%v", ownerSet.SetHash, afterReadmeEdit.SetHash, err)
	}
}
