package golang

import (
	"context"

	"github.com/muidea/workorch/internal/modules/blocks/shell/biz/toolchain"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

func (a *Adapter) RuntimeAdmissibilityPolicyRevision() string {
	return a.runtimeAdmissibilityPolicyRevision()
}

func (a *Adapter) RuntimeAdmissibilityObservation(workspaceDirectory, prerequisiteID string, inventory runtimecontract.RuntimeOperationAdmissibility, targetRefs []string) runtimecontract.RuntimePrerequisiteObservation {
	return a.runtimeAdmissibilityObservation(workspaceDirectory, prerequisiteID, inventory, targetRefs)
}

func (a *Adapter) RuntimeAdmissibilityObservationWithManifest(workspaceDirectory, prerequisiteID string, inventory runtimecontract.RuntimeOperationAdmissibility, targetRefs []string, binding runtimecontract.RuntimeWorkspaceManifestBinding) runtimecontract.RuntimePrerequisiteObservation {
	return a.runtimeAdmissibilityObservationWithManifest(workspaceDirectory, prerequisiteID, inventory, targetRefs, binding)
}

func AttachShellCommandFailureDiagnostics(output *toolchain.CommandResult, execCommand string, err error) {
	attachShellCommandFailureDiagnostics(output, execCommand, err)
}

func AttachShellValidationFailureDiagnostic(output *toolchain.CommandResult, request toolchain.CommandRequest, execCommand string, exitCode int, timedOut bool, policyViolation bool, err error) {
	attachShellValidationFailureDiagnostic(output, request, execCommand, exitCode, timedOut, policyViolation, err)
}

func FinalizeShellResult(output toolchain.CommandResult, executeErr error) (toolchain.CommandResult, error) {
	return finalizeShellResult(output, executeErr)
}

func WorkspaceTargetRevision(workspaceDirectory, targetRef string) (string, bool) {
	return shellWorkspaceTargetRevision(workspaceDirectory, targetRef)
}

func ResolveRuntimeValidationRecipeDeclarations(recipes []runtimecontract.RuntimeValidationRecipe, manifest runtimecontract.WorkspaceManifest) []runtimecontract.RuntimeValidationRecipe {
	return resolveRuntimeValidationRecipeDeclarations(recipes, manifest)
}

func RuntimeValidationRecipesApplicableToManifest(recipes []runtimecontract.RuntimeValidationRecipe, targetRefs []string) []runtimecontract.RuntimeValidationRecipe {
	return runtimeValidationRecipesApplicableToManifest(recipes, targetRefs)
}

func ValidationSurfaces(declared, staticallyReady, ready []runtimecontract.RuntimeValidationRecipe, requirements []runtimecontract.RuntimeValidationProofRequirement, binding runtimecontract.RuntimeWorkspaceManifestBinding, catalogObservedRevision string, workspaceDirectories ...string) []runtimecontract.RuntimeValidationSurface {
	return shellValidationSurfaces(declared, staticallyReady, ready, requirements, binding, catalogObservedRevision, workspaceDirectories...)
}

func InstrumentManagedValidationNativeChecks(request *toolchain.CommandRequest) error {
	return instrumentManagedValidationNativeChecks(request)
}

func ValidationRecipeSchemaHash(recipe runtimecontract.RuntimeValidationRecipe) string {
	return shellValidationRecipeSchemaHash(recipe)
}

func ValidateShellValidationPreflight(deliverableDirectory string, command string, args []string, request toolchain.CommandRequest) error {
	return validateShellValidationPreflight(deliverableDirectory, command, args, request)
}

func ValidateDeclaredValidationTargets(deliverableDirectory string, targetRefs []string) error {
	return validateDeclaredValidationTargets(deliverableDirectory, targetRefs)
}

func ValidateDeclaredValidationTargetScope(deliverableDirectory string, targetRefs []string) error {
	return validateDeclaredValidationTargetScope(deliverableDirectory, targetRefs)
}

func AttachShellValidationCheckFailures(output *toolchain.CommandResult, request toolchain.CommandRequest) {
	attachShellValidationCheckFailures(output, request)
}

func IsolatedValidationPackage(checks []runtimecontract.RuntimeValidationCheckAttestationBinding) (string, error) {
	return shellIsolatedValidationPackage(checks)
}

func InspectValidationInputPostimage(request runtimecontract.RuntimeValidationInputStructureRequest) (runtimecontract.RuntimeValidationInputStructureObservation, error) {
	return inspectShellValidationInputPostimage(request)
}

func AttachShellValidationObservation(output *toolchain.CommandResult, command string, args []string, recipeID string, managed bool) {
	attachShellValidationObservation(output, command, args, recipeID, managed)
}

func PrepareShellProcessBehavior(request toolchain.CommandRequest, directory string) (string, error) {
	return prepareShellProcessBehavior(request, directory)
}

func ShellProcessBehaviorArgs(args []string, directory string) []string {
	return shellProcessBehaviorArgs(args, directory)
}

func ShellProcessBehaviorEnvironment(env []string, directory string, testArgs []string) []string {
	return shellProcessBehaviorEnvironment(env, directory, testArgs)
}

func ShellProcessBehaviorTargets(ctx context.Context, command, workspace, directory string, env, refs []string) ([]string, error) {
	return shellProcessBehaviorTargets(ctx, command, workspace, directory, env, refs)
}

func EntrypointSourceSnapshot(directory string) (map[string]string, error) {
	return shellEntrypointSourceSnapshot(directory)
}

func ProjectAdapter(adapter string) bool {
	return shellProjectAdapter(adapter)
}

func ProjectObservationProtocol(protocol string) bool {
	return shellProjectObservationProtocol(protocol)
}

func ProjectAdapterProtocol(adapter string) string {
	return shellProjectAdapterProtocol(adapter)
}

func ProjectExecutionStageIdentitiesForProtocol(pkg, protocol string) []runtimecontract.RuntimeValidationExecutionStageIdentity {
	return shellProjectExecutionStageIdentitiesForProtocol(pkg, protocol)
}

func ProjectRequestSelected(request toolchain.CommandRequest) (bool, error) {
	return shellProjectRequestSelected(request)
}

func ObserveValidationExecutionEnvironment(requireBehavior bool) *runtimecontract.RuntimeValidationExecutionEnvironment {
	return shellObserveValidationExecutionEnvironment(requireBehavior)
}

func RequiresWorkspaceBehavior(request toolchain.CommandRequest) bool {
	return shellRequiresWorkspaceBehavior(request)
}

func PrepareShellBehaviorObservation(request toolchain.CommandRequest, args []string, executionDirectories ...string) ([]string, string, error) {
	return prepareShellBehaviorObservation(request, args, executionDirectories...)
}

func ShellBehaviorEnvironment(env []string) []string {
	return shellBehaviorEnvironment(env)
}

func AttachShellWorkspaceBehavior(output *toolchain.CommandResult, request toolchain.CommandRequest, executionDirectory, coveragePath string) error {
	return attachShellWorkspaceBehavior(output, request, executionDirectory, coveragePath)
}
