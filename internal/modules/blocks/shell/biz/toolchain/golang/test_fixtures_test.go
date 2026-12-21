package golang

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/muidea/workorch/internal/modules/blocks/shell/biz/toolchain"
	modulecommon "github.com/muidea/workorch/internal/modules/blocks/shell/pkg/common"
	"github.com/muidea/workorch/internal/pkg/common"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

const (
	testDefaultCommandTimeout = toolchain.DefaultCommandTimeout
	testMaxCommandTimeout     = toolchain.MaxCommandTimeout
)

func testFilteredEnv() []string {
	allow := map[string]struct{}{
		"HOME":   {},
		"PATH":   {},
		"TMPDIR": {},
	}
	for _, key := range EnvAllowlistKeys() {
		allow[key] = struct{}{}
	}
	var out []string
	for _, entry := range os.Environ() {
		if key, _, ok := strings.Cut(entry, "="); ok {
			if _, keep := allow[key]; keep {
				out = append(out, entry)
			}
		}
	}
	return out
}

func newTestGoHost() toolchain.Host {
	return toolchain.Host{
		DefaultTimeout:            toolchain.DefaultCommandTimeout,
		EnvAllowlistKeys:          EnvAllowlistKeys(),
		FilteredEnv:               testFilteredEnv,
		CommandSpec:               toolchain.CommandSpec,
		CommandTimeout:            toolchain.CommandTimeout,
		NormalizeExecutionCommand: toolchain.NormalizeExecutionCommand,
		BaseOutput:                toolchain.BaseOutput,
		TerminateProcessGroup:     toolchain.TerminateProcessGroup,
		WorkspaceFileRevisions:    toolchain.WorkspaceFileRevisions,
		CopyManagedValidationWorkspace: func(src, dst string) ([]toolchain.CopiedInput, error) {
			return copyTestWorkspaceTree(src, dst)
		},
		ManagedValidationEnvironment: func(env []string, scratch string) []string {
			out := make([]string, 0, len(env)+3)
			for _, entry := range env {
				if strings.HasPrefix(entry, "HOME=") || strings.HasPrefix(entry, "TMPDIR=") || strings.HasPrefix(entry, "XDG_CACHE_HOME=") {
					continue
				}
				out = append(out, entry)
			}
			return append(out,
				"HOME="+filepath.Join(scratch, "home"),
				"TMPDIR="+filepath.Join(scratch, "tmp"),
				"XDG_CACHE_HOME="+filepath.Join(scratch, "cache"),
			)
		},
		OpenProjectRawStore: func(dir string) (toolchain.RawStore, error) {
			return &memoryTestRawStore{dir: dir, entries: map[string]toolchain.RawFact{}}, nil
		},
	}
}

type memoryTestRawStore struct {
	mu      sync.Mutex
	dir     string
	entries map[string]toolchain.RawFact
}

func copyTestWorkspaceTree(src, dst string) ([]toolchain.CopiedInput, error) {
	var copied []toolchain.CopiedInput
	err := filepath.WalkDir(src, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		if rel == "." {
			return os.MkdirAll(dst, 0o755)
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		perm := info.Mode().Perm()
		if err := os.WriteFile(target, data, perm); err != nil {
			return err
		}
		if err := os.Chmod(target, perm); err != nil {
			return err
		}
		copied = append(copied, toolchain.CopiedInput{
			TargetRef:   filepath.ToSlash(rel),
			ContentHash: runtimecontract.RuntimeValidationInputContentHash(string(data)),
		})
		return nil
	})
	return copied, err
}

func (s *memoryTestRawStore) Store(ctx context.Context, scope toolchain.RawScope, raw toolchain.RawFact) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if err := scope.Validate(); err != nil {
		return "", err
	}
	ref := filepath.ToSlash(filepath.Join(string(scope.WorkspaceID), string(scope.RunID), scope.ExecutionKey, scope.StageID, scope.Stream+".raw"))
	s.mu.Lock()
	defer s.mu.Unlock()
	copied := raw
	copied.Raw = append([]byte(nil), raw.Raw...)
	s.entries[ref] = copied
	return "workorch-test-raw://" + ref, nil
}

func (s *memoryTestRawStore) Close() error { return nil }

func newTestMemoryRawStore(dir string) (toolchain.RawStore, error) {
	return &memoryTestRawStore{dir: dir, entries: map[string]toolchain.RawFact{}}, nil
}

func shellTestWorkspaceManifestBinding(revision string, targetRefs []string) runtimecontract.RuntimeWorkspaceManifestBinding {
	observation := runtimecontract.RuntimePrerequisiteObservation{
		PrerequisiteID: "manifest-shell", Kind: runtimecontract.PrerequisiteKindManifest, OwnerModuleID: runtimecontract.RuntimeModuleFile,
		ContentHash: revision, Dependencies: []runtimecontract.RuntimeFreshnessDependency{{
			Domain: runtimecontract.RuntimeResourceWorkspaceTree, OwnerModuleID: runtimecontract.RuntimeModuleFile,
			SubjectRef: "workspace_deliverable", Revision: revision,
		}},
	}
	observation.ObservationID = runtimecontract.StableRuntimePrerequisiteObservationID(observation)
	return runtimecontract.RuntimeWorkspaceManifestBinding{
		Manifest: runtimecontract.WorkspaceManifest{Revision: revision, TargetRefs: append([]string(nil), targetRefs...)}, Observation: observation,
	}
}

func shellValidationProofRequirementForTest(t *testing.T, recipeID string, coverageID common.CoverageWorkItemID) runtimecontract.RuntimeValidationProofRequirement {
	t.Helper()
	item := runtimecontract.RuntimeCoverageItem{
		ID: coverageID, SourceScope: "dodItem", SourceID: string(coverageID), TargetText: "prove " + string(coverageID),
	}
	requirements, err := runtimecontract.CompileRuntimeValidationProofRequirements(
		"definition-shell-test",
		[]runtimecontract.RuntimeCoverageItem{item},
		[]runtimecontract.RuntimeDefinitionFocus{{
			ID: "definition-focus-" + string(coverageID), AssessmentScope: item.SourceScope, AssessmentID: item.SourceID, AssessmentText: item.TargetText,
			CoverageWorkItemIDs:    []common.CoverageWorkItemID{coverageID},
			RequiredEvidenceKinds:  []string{runtimecontract.EvidenceKindValidation},
			AcceptedStepKinds:      []string{runtimecontract.RuntimeBlockKindManagedValidationSession},
			EvidenceDeclarationRef: "definition/dodItem/" + item.SourceID, ValidationRecipeID: recipeID,
		}},
	)
	if err != nil || len(requirements) != 1 {
		t.Fatalf("compile validation proof requirement: requirements=%+v err=%v", requirements, err)
	}
	return requirements[0]
}

func newGoValidationWorkspace(t *testing.T, testSource string) string {
	t.Helper()
	workspace := t.TempDir()
	for name, content := range map[string]string{
		"go.mod":          "module example.com/workorch-validation-fixture\n\ngo 1.26\n",
		"fixture.go":      "package fixture\n",
		"fixture_test.go": testSource,
	} {
		if err := os.WriteFile(filepath.Join(workspace, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return workspace
}

func isolatedInputRecipe() runtimecontract.RuntimeValidationRecipe {
	return runtimecontract.RuntimeValidationRecipe{ID: "isolated", Command: "go", Args: []string{"test", "-v", "./..."}, AdapterRef: modulecommon.ValidationRecipeAdapterIsolatedEntrypoint}
}

func conjunctiveSourceRequirement(t *testing.T) (runtimecontract.RuntimeValidationRecipe, runtimecontract.RuntimeValidationProofRequirement, []runtimecontract.RuntimeValidationCheckAttestationBinding) {
	t.Helper()
	recipe := runtimecontract.RuntimeValidationRecipe{ID: "source-package", Command: "go", Args: []string{"test", "-v", "./..."}, AdapterRef: modulecommon.ValidationRecipeAdapterConjunctiveEntrypoint, InputReviewProtocolRef: runtimecontract.RuntimeValidationInputReviewProtocol}
	requirement := shellValidationProofRequirementForTest(t, recipe.ID, "shared-source")
	for _, id := range []string{"A", "B"} {
		check := runtimecontract.RuntimeSourceObligationCheck{InventoryHash: "inventory", ObligationID: id, RequirementID: "requirement", VerificationID: "verify-" + id, Criterion: "独立判据 " + id, Declaration: "验证 " + id}
		check.CheckRef = runtimecontract.StableRuntimeSourceObligationCheckRef(requirement.DefinitionRevision, requirement.CoverageWorkItemID, check)
		requirement.SourceObligationChecks = append(requirement.SourceObligationChecks, check)
		requirement.RequiredCheckRefs = append(requirement.RequiredCheckRefs, check.CheckRef)
	}
	requirement = requirement.Normalized()
	requirement.Hash = runtimecontract.StableRuntimeValidationProofRequirementHash(requirement)
	if err := requirement.Validate(); err != nil {
		t.Fatal(err)
	}
	checks, supported := shellValidationCheckAttestations(recipe, requirement)
	if !supported || len(checks) != 3 {
		t.Fatal("complete source package mapping unavailable")
	}
	return recipe, requirement, checks
}

func conjunctiveSourceInput(checks []runtimecontract.RuntimeValidationCheckAttestationBinding, bRef, bBody string) string {
	var source strings.Builder
	source.WriteString("package checks\nimport (\"testing\"; delivery \"fixture/delivery\")\n")
	for _, check := range checks {
		body := `if delivery.Compute(0)!=7 { t.Fatal("CWI/A") }`
		if check.RequiredCheckRef == bRef {
			body = bBody
		}
		fmt.Fprintf(&source, "func %s(t *testing.T){ %s }\n", check.NativeCheckRef, body)
	}
	return source.String()
}

var _ = time.Second
