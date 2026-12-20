package shell

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/muidea/workorch/internal/modules/blocks/shell/biz/toolchain"
	"github.com/muidea/workorch/internal/modules/blocks/shell/biz/toolchain/golang"
	"github.com/muidea/workorch/internal/pkg/common"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

type RuntimeAdapter struct {
	timeout      time.Duration
	envAllowlist map[string]struct{}
}

func NewRuntimeAdapter() *RuntimeAdapter {
	allowlist := map[string]struct{}{
		"HOME":   {},
		"PATH":   {},
		"TMPDIR": {},
	}
	for _, key := range golang.EnvAllowlistKeys() {
		allowlist[key] = struct{}{}
	}
	return &RuntimeAdapter{
		timeout:      DefaultCommandTimeout,
		envAllowlist: allowlist,
	}
}

func NewRuntimeAdapterWithTimeout(timeout time.Duration) *RuntimeAdapter {
	adapter := NewRuntimeAdapter()
	adapter.timeout = timeout
	return adapter
}

func NewRuntimeAdapterFromTimeoutString(timeoutValue string) (*RuntimeAdapter, error) {
	adapter := NewRuntimeAdapter()
	timeoutValue = strings.TrimSpace(timeoutValue)
	if timeoutValue == "" {
		return adapter, nil
	}
	timeout, err := time.ParseDuration(timeoutValue)
	if err != nil {
		return nil, fmt.Errorf("%w: runtime.shellCommandTimeout must be a valid duration", common.ErrInvalidArgument)
	}
	if timeout < time.Second {
		return nil, fmt.Errorf("%w: runtime.shellCommandTimeout must be at least 1s", common.ErrInvalidArgument)
	}
	if timeout > MaxCommandTimeout {
		return nil, fmt.Errorf("%w: runtime.shellCommandTimeout must not exceed %s", common.ErrInvalidArgument, MaxCommandTimeout)
	}
	adapter.timeout = timeout
	return adapter, nil
}

func (a *RuntimeAdapter) toolchainHost() toolchain.Host {
	var timeout time.Duration
	var envKeys []string
	if a != nil {
		timeout = a.timeout
		envKeys = make([]string, 0, len(a.envAllowlist))
		for key := range a.envAllowlist {
			envKeys = append(envKeys, key)
		}
	}
	return toolchain.Host{
		DefaultTimeout:                   timeout,
		EnvAllowlistKeys:                 envKeys,
		FilteredEnv:                      a.filteredEnv,
		CommandSpec:                      toolchain.CommandSpec,
		CommandTimeout:                   toolchain.CommandTimeout,
		NormalizeExecutionCommand:        toolchain.NormalizeExecutionCommand,
		ValidateCommandPolicy:            validateShellCommandPolicy,
		BaseOutput:                       toolchain.BaseOutput,
		TerminateProcessGroup:            toolchain.TerminateProcessGroup,
		EnsureManagedValidationScratch:   ensureManagedValidationScratch,
		PrepareManagedValidationSandbox:  prepareManagedValidationSandbox,
		CopyManagedValidationWorkspace:   copyManagedValidationWorkspace,
		ManagedValidationEnvironment:     managedValidationEnvironment,
		OpenProjectRawStore:              func(dir string) (toolchain.RawStore, error) { return openShellProjectRawStore(dir) },
		AttachManagedValidationResources: attachManagedValidationResources,
		WorkspaceFileRevisions:           toolchain.WorkspaceFileRevisions,
	}
}

func (a *RuntimeAdapter) golangAdapter() *golang.Adapter {
	return golang.NewAdapter(a.toolchainHost())
}

func (a *RuntimeAdapter) AcquireRuntimeOperationAdmissibility(workspaceDirectory, prerequisiteID string, operationKinds []string) (runtimecontract.RuntimeOperationAdmissibility, error) {
	return a.golangAdapter().AcquireRuntimeOperationAdmissibility(workspaceDirectory, prerequisiteID, operationKinds)
}

func (a *RuntimeAdapter) runtimeAdmissibilityPolicyRevision() string {
	return a.golangAdapter().RuntimeAdmissibilityPolicyRevision()
}

func (a *RuntimeAdapter) runtimeAdmissibilityObservation(workspaceDirectory, prerequisiteID string, inventory runtimecontract.RuntimeOperationAdmissibility, targetRefs []string) runtimecontract.RuntimePrerequisiteObservation {
	return a.golangAdapter().RuntimeAdmissibilityObservation(workspaceDirectory, prerequisiteID, inventory, targetRefs)
}

func (a *RuntimeAdapter) runtimeAdmissibilityObservationWithManifest(workspaceDirectory, prerequisiteID string, inventory runtimecontract.RuntimeOperationAdmissibility, targetRefs []string, binding runtimecontract.RuntimeWorkspaceManifestBinding) runtimecontract.RuntimePrerequisiteObservation {
	return a.golangAdapter().RuntimeAdmissibilityObservationWithManifest(workspaceDirectory, prerequisiteID, inventory, targetRefs, binding)
}

func (a *RuntimeAdapter) PreflightRuntimeValidationRecipes(workspaceDirectory string, recipes []runtimecontract.RuntimeValidationRecipe) ([]runtimecontract.RuntimeValidationRecipe, error) {
	return a.golangAdapter().PreflightRuntimeValidationRecipes(workspaceDirectory, recipes)
}

func (a *RuntimeAdapter) PreflightRuntimeValidationRecipesForManifest(workspaceDirectory string, recipes []runtimecontract.RuntimeValidationRecipe, manifest runtimecontract.WorkspaceManifest) ([]runtimecontract.RuntimeValidationRecipe, error) {
	return a.golangAdapter().PreflightRuntimeValidationRecipesForManifest(workspaceDirectory, recipes, manifest)
}

func (a *RuntimeAdapter) PreflightRuntimeSemanticValidationRecipe(workspaceDirectory string, recipe runtimecontract.RuntimeValidationRecipe, targetRefs []string) error {
	return a.golangAdapter().PreflightRuntimeSemanticValidationRecipe(workspaceDirectory, recipe, targetRefs)
}

func (a *RuntimeAdapter) executeShellProjectConjunction(ctx context.Context, request toolchain.CommandRequest, execution runtimecontract.RuntimeOperationExecutionContext) (toolchain.ProjectExecutionResult, error) {
	return a.golangAdapter().ExecuteShellProjectConjunction(ctx, request, execution)
}

func (a *RuntimeAdapter) executeShellProjectScope(ctx context.Context, request toolchain.CommandRequest, scope toolchain.RawScope) (toolchain.ProjectExecutionResult, error) {
	return a.golangAdapter().ExecuteShellProjectScope(ctx, request, scope)
}
