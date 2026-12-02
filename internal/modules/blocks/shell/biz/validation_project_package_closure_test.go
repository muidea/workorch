package shell

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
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
