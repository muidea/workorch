package shell

import (
	"os"
	"path/filepath"
	"testing"

	"context"
	"github.com/muidea/workorch/internal/modules/blocks/shell/biz/toolchain"
	"github.com/muidea/workorch/internal/modules/blocks/shell/biz/toolchain/golang"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
	"go/ast"
)

func runShellProjectConjunction(ctx context.Context, directory string, env []string, request toolchain.CommandRequest) (toolchain.CommandResult, golang.ProjectConjunctionFact, error) {
	return NewRuntimeAdapter().golangAdapter().F_runShellProjectConjunction(ctx, directory, env, request)
}

func runShellProjectMultiFailureDiagnostic(ctx context.Context, directory string, env []string, request toolchain.CommandRequest, original *golang.ProjectStageFact, prefixCount int, baseline toolchain.CommandResult) ([]golang.ProjectStageFact, []toolchain.StageSpec, *toolchain.CommandResult) {
	return NewRuntimeAdapter().golangAdapter().F_runShellProjectMultiFailureDiagnostic(ctx, directory, env, request, original, prefixCount, baseline)
}

var shellProjectOutputIdentity = toolchain.ProjectOutputIdentity

func managedValidationHostCachePath(explicit, hostHome, homeRelative string) string {
	return golang.F_hostCachePath(explicit, hostHome, homeRelative)
}
func writeNativeStructureSource(t *testing.T, root, target, body string) {
	t.Helper()
	full := filepath.Join(root, filepath.FromSlash(target))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

const maxNativeCheckSourceBytes = golang.C_maxNativeCheckSourceBytes
const maxShellBehaviorNativeChecks = golang.C_maxShellBehaviorNativeChecks
const maxShellProcessCoverageFiles = golang.C_maxShellProcessCoverageFiles
const shellAssertionFeedbackRequirements = golang.C_shellAssertionFeedbackRequirements
const shellConjunctiveInputContentContractRef = golang.C_shellConjunctiveInputContentContractRef
const shellConjunctiveInputContentRequirements = golang.C_shellConjunctiveInputContentRequirements
const shellConjunctiveReviewScopeContractRef = golang.C_shellConjunctiveReviewScopeContractRef
const shellConjunctiveReviewScopeRequirements = golang.C_shellConjunctiveReviewScopeRequirements
const shellGoBehaviorObservationProtocolRef = golang.C_shellGoBehaviorObservationProtocolRef
const shellGoConjunctiveEntrypointObservationProtocolRef = golang.C_shellGoConjunctiveEntrypointObservationProtocolRef
const shellGoEntrypointObservationProtocolRef = golang.C_shellGoEntrypointObservationProtocolRef
const shellGoSupplementObservationProtocolRef = golang.C_shellGoSupplementObservationProtocolRef
const shellGoTestObservationProtocolRef = golang.C_shellGoTestObservationProtocolRef
const shellInputSymbolRepairCode = golang.C_shellInputSymbolRepairCode
const shellIsolatedInputContentContractRef = golang.C_shellIsolatedInputContentContractRef
const shellIsolatedInputContentRequirements = golang.C_shellIsolatedInputContentRequirements
const shellIsolatedReviewScopeContractRef = golang.C_shellIsolatedReviewScopeContractRef
const shellIsolatedReviewScopeRequirements = golang.C_shellIsolatedReviewScopeRequirements
const shellNativeFailureObservationRequirements = golang.C_shellNativeFailureObservationRequirements
const shellNativeRunnerEnv = golang.C_shellNativeRunnerEnv
const shellNativeSourceExecutionRequirements = golang.C_shellNativeSourceExecutionRequirements
const shellProjectConjunctionProtocolRef = golang.C_shellProjectConjunctionProtocolRef
const shellProjectDiagnosticMinRemainingBudget = golang.C_shellProjectDiagnosticMinRemainingBudget
const shellProjectExecutionRawMaxBytes = golang.C_shellProjectExecutionRawMaxBytes
const shellProjectFailureDiagnosticProtocolRef = golang.C_shellProjectFailureDiagnosticProtocolRef
const shellProjectInputContentContractRef = golang.C_shellProjectInputContentContractRef
const shellProjectInputContentRequirements = golang.C_shellProjectInputContentRequirements
const shellProjectMultiFailureArtifactContentContractRef = golang.C_shellProjectMultiFailureArtifactContentContractRef
const shellProjectMultiFailureArtifactInputContentRequirements = golang.C_shellProjectMultiFailureArtifactInputContentRequirements
const shellProjectMultiFailureArtifactProtocolRef = golang.C_shellProjectMultiFailureArtifactProtocolRef
const shellProjectMultiFailureArtifactReviewRequirements = golang.C_shellProjectMultiFailureArtifactReviewRequirements
const shellProjectMultiFailureArtifactReviewScopeRef = golang.C_shellProjectMultiFailureArtifactReviewScopeRef
const shellProjectMultiFailureDiagnosticProtocolRef = golang.C_shellProjectMultiFailureDiagnosticProtocolRef
const shellProjectMultiFailureInputContentRequirements = golang.C_shellProjectMultiFailureInputContentRequirements
const shellProjectMultiFailureRequirements = golang.C_shellProjectMultiFailureRequirements
const shellProjectProofTopologyRequirements = golang.C_shellProjectProofTopologyRequirements
const shellProjectReviewScopeContractRef = golang.C_shellProjectReviewScopeContractRef
const shellProjectReviewScopeRequirements = golang.C_shellProjectReviewScopeRequirements
const shellProjectSupplementContentContractRef = golang.C_shellProjectSupplementContentContractRef
const shellProjectSupplementContentRequirements = golang.C_shellProjectSupplementContentRequirements
const shellStageRawPersistTimeout = golang.C_shellStageRawPersistTimeout
const shellSupplementContentContractRef = golang.C_shellSupplementContentContractRef
const shellValidationApplicableInputRequiredReason = golang.C_shellValidationApplicableInputRequiredReason
const shellValidationStaticUnavailableReason = golang.C_shellValidationStaticUnavailableReason

var errShellProcessBehaviorInstrumentationDefect = golang.V_errShellProcessBehaviorInstrumentationDefect
var shellReadProcFile = golang.V_shellReadProcFile
var shellStatProcPath = golang.V_shellStatProcPath

func attachShellNativeExecutionFacts(output *toolchain.CommandResult, stage golang.ProjectStageFact) {
	golang.F_attachShellNativeExecutionFacts(output, stage)
}
func attachShellValidationCheckFailures(output *toolchain.CommandResult, request toolchain.CommandRequest) {
	golang.F_attachShellValidationCheckFailures(output, request)
}
func attachShellValidationFailureDiagnostic(output *toolchain.CommandResult, request toolchain.CommandRequest, execCommand string, exitCode int, timedOut bool, policyViolation bool, err error) {
	golang.F_attachShellValidationFailureDiagnostic(output, request, execCommand, exitCode, timedOut, policyViolation, err)
}
func attachShellValidationObservation(output *toolchain.CommandResult, command string, args []string, recipeID string, managed bool) {
	golang.F_attachShellValidationObservation(output, command, args, recipeID, managed)
}
func enrichShellFailureMessage(base string, output toolchain.CommandResult) string {
	return golang.F_enrichShellFailureMessage(base, output)
}
func finalizeShellResult(output toolchain.CommandResult, executeErr error) (toolchain.CommandResult, error) {
	return golang.F_finalizeShellResult(output, executeErr)
}
func finalizeShellValidationFailureLocations(ret []runtimecontract.RuntimeValidationFailureLocation) []runtimecontract.RuntimeValidationFailureLocation {
	return golang.F_finalizeShellValidationFailureLocations(ret)
}
func finishShellProjectExecution(result *toolchain.ProjectExecutionResult, executeErr, cleanupErr, contextErr error) error {
	return golang.F_finishShellProjectExecution(result, executeErr, cleanupErr, contextErr)
}
func goTestJSONValidationObservation(stdout, stderr string) runtimecontract.RuntimeValidationObservation {
	return golang.F_goTestJSONValidationObservation(stdout, stderr)
}
func inspectShellNativeValidationChecks(directory string, targetRefs []string, attestations []runtimecontract.RuntimeValidationCheckAttestationBinding) toolchain.NativeCheckInspection {
	return golang.F_inspectShellNativeValidationChecks(directory, targetRefs, attestations)
}
func inspectShellNativeValidationSources(targetRefs []string, attestations []runtimecontract.RuntimeValidationCheckAttestationBinding, readSource func(string) ([]byte, error)) toolchain.NativeCheckInspection {
	return golang.F_inspectShellNativeValidationSources(targetRefs, attestations, readSource)
}
func inspectShellValidationInputPostimage(r runtimecontract.RuntimeValidationInputStructureRequest) (runtimecontract.RuntimeValidationInputStructureObservation, error) {
	return golang.F_inspectShellValidationInputPostimage(r)
}
func instrumentManagedValidationNativeChecks(request *toolchain.CommandRequest) error {
	return golang.F_instrumentManagedValidationNativeChecks(request)
}
func newShellProjectRawBuffer() *golang.ProjectRawBuffer {
	return golang.F_newShellProjectRawBuffer()
}
func persistShellProjectStageRaw(ctx context.Context, store toolchain.RawStore, scope toolchain.RawScope, fact golang.ProjectConjunctionFact, result *toolchain.ProjectExecutionResult) error {
	return golang.F_persistShellProjectStageRaw(ctx, store, scope, fact, result)
}
func prepareShellBehaviorObservation(request toolchain.CommandRequest, args []string, executionDirectories ...string) ([]string, string, error) {
	return golang.F_prepareShellBehaviorObservation(request, args, executionDirectories...)
}
func prepareShellNativeRunner(ctx context.Context, scratch string, env []string) (string, error) {
	return golang.F_prepareShellNativeRunner(ctx, scratch, env)
}
func runShellProjectStage(ctx context.Context, directory string, env []string, spec toolchain.StageSpec) (golang.ProjectStageFact, error) {
	return golang.F_runShellProjectStage(ctx, directory, env, spec)
}
func runShellProjectStageWithBudget(ctx context.Context, directory string, env []string, spec toolchain.StageSpec, budget *toolchain.RawBudget) (golang.ProjectStageFact, error) {
	return golang.F_runShellProjectStageWithBudget(ctx, directory, env, spec, budget)
}
func runtimeValidationRecipeApplicableToManifest(recipe runtimecontract.RuntimeValidationRecipe, targetRefs []string) bool {
	return golang.F_runtimeValidationRecipeApplicableToManifest(recipe, targetRefs)
}
func sealShellProjectConjunction(stages []golang.ProjectStageFact, expected []toolchain.StageSpec, behavior []string) golang.ProjectConjunctionFact {
	return golang.F_sealShellProjectConjunction(stages, expected, behavior)
}
func sealShellProjectConjunctionWithProtocol(protocol string, stages []golang.ProjectStageFact, expected []toolchain.StageSpec, behavior []string) golang.ProjectConjunctionFact {
	return golang.F_sealShellProjectConjunctionWithProtocol(protocol, stages, expected, behavior)
}
func shellAssertionComparisonHash(assertion, scratch string) string {
	return golang.F_shellAssertionComparisonHash(assertion, scratch)
}
func shellBehaviorEnvironment(env []string) []string {
	return golang.F_shellBehaviorEnvironment(env)
}
func shellConjunctiveInputDeclarations(file *ast.File, checks []runtimecontract.RuntimeValidationCheckAttestationBinding) bool {
	return golang.F_shellConjunctiveInputDeclarations(file, checks)
}
func shellGoSourcesMeasureLatencyDistribution(files map[string][]byte) bool {
	return golang.F_shellGoSourcesMeasureLatencyDistribution(files)
}
func shellInputReview(directory string, targets []string, binding runtimecontract.RuntimeValidationProofRequirementBinding) (*runtimecontract.RuntimeValidationInputReviewSubject, string) {
	return golang.F_shellInputReview(directory, targets, binding)
}
func shellIsProtectedInputAssertionCapacityOverflow(unavailability runtimecontract.RuntimeValidationDiagnosticUnavailability, code string, baseline toolchain.CommandResult, request toolchain.CommandRequest, locations []runtimecontract.RuntimeValidationFailureLocation, ctx context.Context) bool {
	return golang.F_shellIsProtectedInputAssertionCapacityOverflow(unavailability, code, baseline, request, locations, ctx)
}
func shellIsolatedNativePackage(native string) string {
	return golang.F_shellIsolatedNativePackage(native)
}
func shellIsolatedValidationPackage(checks []runtimecontract.RuntimeValidationCheckAttestationBinding) (string, error) {
	return golang.F_shellIsolatedValidationPackage(checks)
}
func shellLiteralMayTraverseParent(val string) bool {
	return golang.F_shellLiteralMayTraverseParent(val)
}
func shellNativeChannelSubtestInvalidFile(file *ast.File) bool {
	return golang.F_shellNativeChannelSubtestInvalidFile(file)
}
func shellNativeCheckInspectionPreparable(inspection toolchain.NativeCheckInspection, requirement runtimecontract.RuntimeValidationProofRequirement, refs []string, attestations []runtimecontract.RuntimeValidationCheckAttestationBinding) bool {
	return golang.F_shellNativeCheckInspectionPreparable(inspection, requirement, refs, attestations)
}
func shellNativeCheckReadinessDiagnostic(inspection toolchain.NativeCheckInspection, requirement runtimecontract.RuntimeValidationProofRequirement, manifest runtimecontract.WorkspaceManifest, catalogRevision, preparationTarget string) *runtimecontract.RuntimeOriginalDiagnostic {
	return golang.F_shellNativeCheckReadinessDiagnostic(inspection, requirement, manifest, catalogRevision, preparationTarget)
}
func shellNativeChildArgs(ctx context.Context, native string) ([]string, bool) {
	return golang.F_shellNativeChildArgs(ctx, native)
}
func shellNativeObservationLines(subject *runtimecontract.RuntimeValidationInputReviewSubject) map[string]map[int]bool {
	return golang.F_shellNativeObservationLines(subject)
}
func shellNativeTrimpathCallerPath(file *ast.File) bool {
	return golang.F_shellNativeTrimpathCallerPath(file)
}
func shellNativeUnmanagedSelfExecution(file *ast.File) bool {
	return golang.F_shellNativeUnmanagedSelfExecution(file)
}
func shellNativeValidationChecksDeclared(workspaceDirectory string, targetRefs []string, attestations []runtimecontract.RuntimeValidationCheckAttestationBinding) bool {
	return golang.F_shellNativeValidationChecksDeclared(workspaceDirectory, targetRefs, attestations)
}
func shellObserveValidationExecutionEnvironment(requireBehavior bool) *runtimecontract.RuntimeValidationExecutionEnvironment {
	return golang.F_shellObserveValidationExecutionEnvironment(requireBehavior)
}
func shellProcessBehaviorEnvironment(env []string, directory string, testArgs []string) []string {
	return golang.F_shellProcessBehaviorEnvironment(env, directory, testArgs)
}
func shellProcessBehaviorInstrumentationDefectLocations(directory string, checks []runtimecontract.RuntimeValidationCheckAttestationBinding, observationErr error) []runtimecontract.RuntimeValidationFailureLocation {
	return golang.F_shellProcessBehaviorInstrumentationDefectLocations(directory, checks, observationErr)
}
func shellProcessBehaviorTargets(ctx context.Context, command, workspace, directory string, env, refs []string) ([]string, error) {
	return golang.F_shellProcessBehaviorTargets(ctx, command, workspace, directory, env, refs)
}
func shellProjectAdapterForObservation(protocol string) string {
	return golang.F_shellProjectAdapterForObservation(protocol)
}
func shellProjectConjunctionObservation(fact golang.ProjectConjunctionFact, expected []toolchain.StageSpec, diagnosticSpecs ...toolchain.StageSpec) (runtimecontract.RuntimeValidationExecutionConjunction, error) {
	return golang.F_shellProjectConjunctionObservation(fact, expected, diagnosticSpecs...)
}
func shellProjectContentContractRef(adapter string) string {
	return golang.F_shellProjectContentContractRef(adapter)
}
func shellProjectContentRequirements(adapter string) string {
	return golang.F_shellProjectContentRequirements(adapter)
}
func shellProjectDiagnosticInputCurrent(directory string, request toolchain.CommandRequest) bool {
	return golang.F_shellProjectDiagnosticInputCurrent(directory, request)
}
func shellProjectDiagnosticSourceInventory(files []runtimecontract.RuntimeValidationInputReviewFile) ([]runtimecontract.RuntimeValidationDiagnosticSource, string) {
	return golang.F_shellProjectDiagnosticSourceInventory(files)
}
func shellProjectFixedStages(exactArgs []string, pkg string, requireBehavior ...bool) []toolchain.StageSpec {
	return golang.F_shellProjectFixedStages(exactArgs, pkg, requireBehavior...)
}
func shellProjectInputMethodCode(ref string, file *ast.File) string {
	return golang.F_shellProjectInputMethodCode(ref, file)
}
func shellProjectJSONCompletion(stdout []byte, complete bool) (int, int, int, bool, bool, string) {
	return golang.F_shellProjectJSONCompletion(stdout, complete)
}
func shellProjectMultiFailedCases(stage golang.ProjectStageFact, sources []runtimecontract.RuntimeValidationDiagnosticSource) (map[string][]string, bool) {
	return golang.F_shellProjectMultiFailedCases(stage, sources)
}
func shellProjectNativePackage(native string) string {
	return golang.F_shellProjectNativePackage(native)
}
func shellProjectRawFactValid(fact toolchain.RawFact) bool {
	return golang.F_shellProjectRawFactValid(fact)
}
func shellProjectRawIdentityConsistent(raw toolchain.RawFact) bool {
	return golang.F_shellProjectRawIdentityConsistent(raw)
}
func shellProjectRecipeDeclared(recipe runtimecontract.RuntimeValidationRecipe) bool {
	return golang.F_shellProjectRecipeDeclared(recipe)
}
func shellProjectRequestSelected(request toolchain.CommandRequest) (bool, error) {
	return golang.F_shellProjectRequestSelected(request)
}
func shellProjectSourceSetHash(directory string) (string, error) {
	return golang.F_shellProjectSourceSetHash(directory)
}
func shellProjectStage3SingleFailedSourceReusable(original *golang.ProjectStageFact, sources []runtimecontract.RuntimeValidationDiagnosticSource, want map[string][]string, baseline toolchain.CommandResult, requireBehavior bool) bool {
	return golang.F_shellProjectStage3SingleFailedSourceReusable(original, sources, want, baseline, requireBehavior)
}
func shellProspectiveTargetSatisfactionConstraint(recipe runtimecontract.RuntimeValidationRecipe, currentTargetRefs []string, catalogObservedRevision string, requiredNativeTargetRefs ...string) (runtimecontract.RuntimeProspectiveTargetSatisfactionConstraint, bool) {
	return golang.F_shellProspectiveTargetSatisfactionConstraint(recipe, currentTargetRefs, catalogObservedRevision, requiredNativeTargetRefs...)
}
func shellReadValidationInputSubject(directory string, targets []string, binding runtimecontract.RuntimeValidationProofRequirementBinding, review bool, maintenanceTargets ...string) (*runtimecontract.RuntimeValidationInputReviewSubject, string) {
	return golang.F_shellReadValidationInputSubject(directory, targets, binding, review, maintenanceTargets...)
}
func shellReportedAssertion(assertion string) runtimecontract.RuntimeValidationReportedAssertion {
	return golang.F_shellReportedAssertion(assertion)
}
func shellReviewedNativeCheckTarget(native string) string {
	return golang.F_shellReviewedNativeCheckTarget(native)
}
func shellSameFailureAssertions(expected, observed []runtimecontract.RuntimeValidationCheckFailure) bool {
	return golang.F_shellSameFailureAssertions(expected, observed)
}
func shellStage3InputContractViolationDiagnostic(request toolchain.CommandRequest, stage golang.ProjectStageFact, directory string, observations ...*runtimecontract.RuntimeValidationObservation) *runtimecontract.ValidationFailureDiagnostic {
	return golang.F_shellStage3InputContractViolationDiagnostic(request, stage, directory, observations...)
}
func shellSupplementCheckRef(native string) string {
	return golang.F_shellSupplementCheckRef(native)
}
func shellSupplementTargetRef(native string) string {
	return golang.F_shellSupplementTargetRef(native)
}
func shellValidationCheckAttestations(recipe runtimecontract.RuntimeValidationRecipe, requirement runtimecontract.RuntimeValidationProofRequirement) ([]runtimecontract.RuntimeValidationCheckAttestationBinding, bool) {
	return golang.F_shellValidationCheckAttestations(recipe, requirement)
}
func shellValidationDeclaredDeadlineRequirement(timeoutMillis int64) string {
	return golang.F_shellValidationDeclaredDeadlineRequirement(timeoutMillis)
}
func shellValidationDiagnosticClassAndTarget(output toolchain.CommandResult, validationEvidence runtimecontract.RuntimeValidationEvidence, execCommand string, timedOut bool, policyViolation bool, err error) (string, string, string) {
	return golang.F_shellValidationDiagnosticClassAndTarget(output, validationEvidence, execCommand, timedOut, policyViolation, err)
}
func shellValidationDiagnosticTargetRefs(output toolchain.CommandResult, request toolchain.CommandRequest, execCommand string) []string {
	return golang.F_shellValidationDiagnosticTargetRefs(output, request, execCommand)
}
func shellValidationGenerationContext(directory string, manifest runtimecontract.WorkspaceManifest, revision string) *runtimecontract.RuntimeValidationGenerationContext {
	return golang.F_shellValidationGenerationContext(directory, manifest, revision)
}
func shellValidationInputAddition(check runtimecontract.RuntimeValidationCheckAttestationBinding) runtimecontract.RuntimeValidationInputAddition {
	return golang.F_shellValidationInputAddition(check)
}
func shellValidationInputCompileFact(output toolchain.CommandResult, request toolchain.CommandRequest, command string) ([]runtimecontract.RuntimeValidationInputLocation, *runtimecontract.RuntimeValidationInputRepair) {
	return golang.F_shellValidationInputCompileFact(output, request, command)
}
func shellValidationInputMaintenance(directory string, refs []string, inspection toolchain.NativeCheckInspection, requirement runtimecontract.RuntimeValidationProofRequirement, recipe runtimecontract.RuntimeValidationRecipe, checks []runtimecontract.RuntimeValidationCheckAttestationBinding) *runtimecontract.RuntimeValidationInputMaintenance {
	return golang.F_shellValidationInputMaintenance(directory, refs, inspection, requirement, recipe, checks)
}
func shellValidationNativeCheckTargetRef(requirement runtimecontract.RuntimeValidationProofRequirement, attestations ...runtimecontract.RuntimeValidationCheckAttestationBinding) string {
	return golang.F_shellValidationNativeCheckTargetRef(requirement, attestations...)
}
func shellValidationOwnerDiagnosticCode(output toolchain.CommandResult, validationEvidence runtimecontract.RuntimeValidationEvidence, execCommand, class, fallback string) string {
	return golang.F_shellValidationOwnerDiagnosticCode(output, validationEvidence, execCommand, class, fallback)
}
func shellValidationProofPreparation(workspaceDirectory string, manifest runtimecontract.WorkspaceManifest, catalogObservedRevision string, recipeReady bool, recipe runtimecontract.RuntimeValidationRecipe, requirement runtimecontract.RuntimeValidationProofRequirement, attestations []runtimecontract.RuntimeValidationCheckAttestationBinding) (runtimecontract.RuntimeValidationProofPreparation, string, bool, bool) {
	return golang.F_shellValidationProofPreparation(workspaceDirectory, manifest, catalogObservedRevision, recipeReady, recipe, requirement, attestations)
}
func shellValidationRecipeSchemaHash(recipe runtimecontract.RuntimeValidationRecipe) string {
	return golang.F_shellValidationRecipeSchemaHash(recipe)
}
func shellValidationSupplementAttestations(values []runtimecontract.RuntimeValidationCheckAttestationBinding, refs []string) []runtimecontract.RuntimeValidationCheckAttestationBinding {
	return golang.F_shellValidationSupplementAttestations(values, refs)
}
func shellValidationSurfaces(declared, staticallyReady, ready []runtimecontract.RuntimeValidationRecipe, requirements []runtimecontract.RuntimeValidationProofRequirement, binding runtimecontract.RuntimeWorkspaceManifestBinding, catalogObservedRevision string, workspaceDirectories ...string) []runtimecontract.RuntimeValidationSurface {
	return golang.F_shellValidationSurfaces(declared, staticallyReady, ready, requirements, binding, catalogObservedRevision, workspaceDirectories...)
}
func shellWorkspaceBehaviorTargets(directory, coveragePath string, refs []string) ([]string, error) {
	return golang.F_shellWorkspaceBehaviorTargets(directory, coveragePath, refs)
}
func validateGoTestPackageTargets(deliverableDirectory string, args []string) error {
	return golang.F_validateGoTestPackageTargets(deliverableDirectory, args)
}
func validateGoTestValidationPreflight(deliverableDirectory string, args []string) error {
	return golang.F_validateGoTestValidationPreflight(deliverableDirectory, args)
}
func validateShellBehaviorRecipeArgs(args []string) error {
	return golang.F_validateShellBehaviorRecipeArgs(args)
}
func workspaceContainsGoTestFiles(root string) (bool, error) {
	return golang.F_workspaceContainsGoTestFiles(root)
}
