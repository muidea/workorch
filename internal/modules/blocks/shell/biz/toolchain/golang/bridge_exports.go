package golang

import (
	"context"
	"github.com/muidea/workorch/internal/modules/blocks/shell/biz/toolchain"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
	"go/ast"
	"os"
)

const C_maxNativeCheckSourceBytes = maxNativeCheckSourceBytes
const C_maxShellBehaviorNativeChecks = maxShellBehaviorNativeChecks
const C_maxShellProcessCoverageFiles = maxShellProcessCoverageFiles
const C_shellAssertionFeedbackRequirements = shellAssertionFeedbackRequirements
const C_shellConjunctiveInputContentContractRef = shellConjunctiveInputContentContractRef
const C_shellConjunctiveInputContentRequirements = shellConjunctiveInputContentRequirements
const C_shellConjunctiveReviewScopeContractRef = shellConjunctiveReviewScopeContractRef
const C_shellConjunctiveReviewScopeRequirements = shellConjunctiveReviewScopeRequirements
const C_shellGoBehaviorObservationProtocolRef = shellGoBehaviorObservationProtocolRef
const C_shellGoConjunctiveEntrypointObservationProtocolRef = shellGoConjunctiveEntrypointObservationProtocolRef
const C_shellGoEntrypointObservationProtocolRef = shellGoEntrypointObservationProtocolRef
const C_shellGoSupplementObservationProtocolRef = shellGoSupplementObservationProtocolRef
const C_shellGoTestObservationProtocolRef = shellGoTestObservationProtocolRef
const C_shellInputSymbolRepairCode = shellInputSymbolRepairCode
const C_shellIsolatedInputContentContractRef = shellIsolatedInputContentContractRef
const C_shellIsolatedInputContentRequirements = shellIsolatedInputContentRequirements
const C_shellIsolatedReviewScopeContractRef = shellIsolatedReviewScopeContractRef
const C_shellIsolatedReviewScopeRequirements = shellIsolatedReviewScopeRequirements
const C_shellNativeFailureObservationRequirements = shellNativeFailureObservationRequirements
const C_shellNativeRunnerEnv = shellNativeRunnerEnv
const C_shellNativeSourceExecutionRequirements = shellNativeSourceExecutionRequirements
const C_shellProjectConjunctionProtocolRef = shellProjectConjunctionProtocolRef
const C_shellProjectDiagnosticMinRemainingBudget = shellProjectDiagnosticMinRemainingBudget
const C_shellProjectExecutionRawMaxBytes = shellProjectExecutionRawMaxBytes
const C_shellProjectFailureDiagnosticProtocolRef = shellProjectFailureDiagnosticProtocolRef
const C_shellProjectInputContentContractRef = shellProjectInputContentContractRef
const C_shellProjectInputContentRequirements = shellProjectInputContentRequirements
const C_shellProjectMultiFailureArtifactContentContractRef = shellProjectMultiFailureArtifactContentContractRef
const C_shellProjectMultiFailureArtifactInputContentRequirements = shellProjectMultiFailureArtifactInputContentRequirements
const C_shellProjectMultiFailureArtifactProtocolRef = shellProjectMultiFailureArtifactProtocolRef
const C_shellProjectMultiFailureArtifactReviewRequirements = shellProjectMultiFailureArtifactReviewRequirements
const C_shellProjectMultiFailureArtifactReviewScopeRef = shellProjectMultiFailureArtifactReviewScopeRef
const C_shellProjectMultiFailureDiagnosticProtocolRef = shellProjectMultiFailureDiagnosticProtocolRef
const C_shellProjectMultiFailureInputContentRequirements = shellProjectMultiFailureInputContentRequirements
const C_shellProjectMultiFailureRequirements = shellProjectMultiFailureRequirements
const C_shellProjectProofTopologyRequirements = shellProjectProofTopologyRequirements
const C_shellProjectReviewScopeContractRef = shellProjectReviewScopeContractRef
const C_shellProjectReviewScopeRequirements = shellProjectReviewScopeRequirements
const C_shellProjectSupplementContentContractRef = shellProjectSupplementContentContractRef
const C_shellProjectSupplementContentRequirements = shellProjectSupplementContentRequirements
const C_shellStageRawPersistTimeout = shellStageRawPersistTimeout
const C_shellSupplementContentContractRef = shellSupplementContentContractRef
const C_shellValidationApplicableInputRequiredReason = shellValidationApplicableInputRequiredReason
const C_shellValidationStaticUnavailableReason = shellValidationStaticUnavailableReason

var V_errShellProcessBehaviorInstrumentationDefect = errShellProcessBehaviorInstrumentationDefect
var V_shellReadProcFile = shellReadProcFile
var V_shellStatProcPath = shellStatProcPath

func F_hostCachePath(explicit, hostHome, homeRelative string) string {
	return hostCachePath(explicit, hostHome, homeRelative)
}

func F_setShellReadProcFile(fn func(string) ([]byte, error)) func() {
	prev := shellReadProcFile
	shellReadProcFile = fn
	return func() { shellReadProcFile = prev }
}

func F_setShellStatProcPath(fn func(string) (os.FileInfo, error)) func() {
	prev := shellStatProcPath
	shellStatProcPath = fn
	return func() { shellStatProcPath = prev }
}

func F_shellProjectRawBufferFact(b *ProjectRawBuffer) toolchain.RawFact {
	return b.fact()
}

func F_shellProjectRawBufferSetBudget(b *ProjectRawBuffer, budget *toolchain.RawBudget) {
	b.budget = budget
}

func (a *Adapter) F_runShellProjectConjunction(ctx context.Context, directory string, env []string, request toolchain.CommandRequest) (toolchain.CommandResult, ProjectConjunctionFact, error) {
	return a.runShellProjectConjunction(ctx, directory, env, request)
}

func (a *Adapter) F_runShellProjectMultiFailureDiagnostic(ctx context.Context, directory string, env []string, request toolchain.CommandRequest, original *ProjectStageFact, prefixCount int, baseline toolchain.CommandResult) ([]ProjectStageFact, []toolchain.StageSpec, *toolchain.CommandResult) {
	return a.runShellProjectMultiFailureDiagnostic(ctx, directory, env, request, original, prefixCount, baseline)
}

func F_attachShellNativeExecutionFacts(output *toolchain.CommandResult, stage ProjectStageFact) {
	attachShellNativeExecutionFacts(output, stage)
}
func F_attachShellValidationCheckFailures(output *toolchain.CommandResult, request toolchain.CommandRequest) {
	attachShellValidationCheckFailures(output, request)
}
func F_attachShellValidationFailureDiagnostic(output *toolchain.CommandResult, request toolchain.CommandRequest, execCommand string, exitCode int, timedOut bool, policyViolation bool, err error) {
	attachShellValidationFailureDiagnostic(output, request, execCommand, exitCode, timedOut, policyViolation, err)
}
func F_attachShellValidationObservation(output *toolchain.CommandResult, command string, args []string, recipeID string, managed bool) {
	attachShellValidationObservation(output, command, args, recipeID, managed)
}
func F_enrichShellFailureMessage(base string, output toolchain.CommandResult) string {
	return enrichShellFailureMessage(base, output)
}
func F_finalizeShellResult(output toolchain.CommandResult, executeErr error) (toolchain.CommandResult, error) {
	return finalizeShellResult(output, executeErr)
}
func F_finalizeShellValidationFailureLocations(ret []runtimecontract.RuntimeValidationFailureLocation) []runtimecontract.RuntimeValidationFailureLocation {
	return finalizeShellValidationFailureLocations(ret)
}
func F_finishShellProjectExecution(result *toolchain.ProjectExecutionResult, executeErr, cleanupErr, contextErr error) error {
	return finishShellProjectExecution(result, executeErr, cleanupErr, contextErr)
}
func F_goTestJSONValidationObservation(stdout, stderr string) runtimecontract.RuntimeValidationObservation {
	return goTestJSONValidationObservation(stdout, stderr)
}
func F_inspectShellNativeValidationChecks(directory string, targetRefs []string, attestations []runtimecontract.RuntimeValidationCheckAttestationBinding) toolchain.NativeCheckInspection {
	return inspectShellNativeValidationChecks(directory, targetRefs, attestations)
}
func F_inspectShellNativeValidationSources(targetRefs []string, attestations []runtimecontract.RuntimeValidationCheckAttestationBinding, readSource func(string) ([]byte, error)) toolchain.NativeCheckInspection {
	return inspectShellNativeValidationSources(targetRefs, attestations, readSource)
}
func F_inspectShellValidationInputPostimage(r runtimecontract.RuntimeValidationInputStructureRequest) (runtimecontract.RuntimeValidationInputStructureObservation, error) {
	return inspectShellValidationInputPostimage(r)
}
func F_instrumentManagedValidationNativeChecks(request *toolchain.CommandRequest) error {
	return instrumentManagedValidationNativeChecks(request)
}
func F_newShellProjectRawBuffer() *ProjectRawBuffer {
	return newShellProjectRawBuffer()
}
func F_persistShellProjectStageRaw(ctx context.Context, store toolchain.RawStore, scope toolchain.RawScope, fact ProjectConjunctionFact, result *toolchain.ProjectExecutionResult) error {
	return persistShellProjectStageRaw(ctx, store, scope, fact, result)
}
func F_prepareShellBehaviorObservation(request toolchain.CommandRequest, args []string, executionDirectories ...string) ([]string, string, error) {
	return prepareShellBehaviorObservation(request, args, executionDirectories...)
}
func F_prepareShellNativeRunner(ctx context.Context, scratch string, env []string) (string, error) {
	return prepareShellNativeRunner(ctx, scratch, env)
}
func F_runShellProjectStage(ctx context.Context, directory string, env []string, spec toolchain.StageSpec) (ProjectStageFact, error) {
	return runShellProjectStage(ctx, directory, env, spec)
}
func F_runShellProjectStageWithBudget(ctx context.Context, directory string, env []string, spec toolchain.StageSpec, budget *toolchain.RawBudget) (ProjectStageFact, error) {
	return runShellProjectStageWithBudget(ctx, directory, env, spec, budget)
}
func F_runtimeValidationRecipeApplicableToManifest(recipe runtimecontract.RuntimeValidationRecipe, targetRefs []string) bool {
	return runtimeValidationRecipeApplicableToManifest(recipe, targetRefs)
}
func F_sealShellProjectConjunction(stages []ProjectStageFact, expected []toolchain.StageSpec, behavior []string) ProjectConjunctionFact {
	return sealShellProjectConjunction(stages, expected, behavior)
}
func F_sealShellProjectConjunctionWithProtocol(protocol string, stages []ProjectStageFact, expected []toolchain.StageSpec, behavior []string) ProjectConjunctionFact {
	return sealShellProjectConjunctionWithProtocol(protocol, stages, expected, behavior)
}
func F_shellAssertionComparisonHash(assertion, scratch string) string {
	return shellAssertionComparisonHash(assertion, scratch)
}
func F_shellBehaviorEnvironment(env []string) []string {
	return shellBehaviorEnvironment(env)
}
func F_shellConjunctiveInputDeclarations(file *ast.File, checks []runtimecontract.RuntimeValidationCheckAttestationBinding) bool {
	return shellConjunctiveInputDeclarations(file, checks)
}
func F_shellGoSourcesMeasureLatencyDistribution(files map[string][]byte) bool {
	return shellGoSourcesMeasureLatencyDistribution(files)
}
func F_shellInputReview(directory string, targets []string, binding runtimecontract.RuntimeValidationProofRequirementBinding) (*runtimecontract.RuntimeValidationInputReviewSubject, string) {
	return shellInputReview(directory, targets, binding)
}
func F_shellIsProtectedInputAssertionCapacityOverflow(unavailability runtimecontract.RuntimeValidationDiagnosticUnavailability, code string, baseline toolchain.CommandResult, request toolchain.CommandRequest, locations []runtimecontract.RuntimeValidationFailureLocation, ctx context.Context) bool {
	return shellIsProtectedInputAssertionCapacityOverflow(unavailability, code, baseline, request, locations, ctx)
}
func F_shellIsolatedNativePackage(native string) string {
	return shellIsolatedNativePackage(native)
}
func F_shellIsolatedValidationPackage(checks []runtimecontract.RuntimeValidationCheckAttestationBinding) (string, error) {
	return shellIsolatedValidationPackage(checks)
}
func F_shellLiteralMayTraverseParent(val string) bool {
	return shellLiteralMayTraverseParent(val)
}
func F_shellNativeChannelSubtestInvalidFile(file *ast.File) bool {
	return shellNativeChannelSubtestInvalidFile(file)
}
func F_shellNativeCheckInspectionPreparable(inspection toolchain.NativeCheckInspection, requirement runtimecontract.RuntimeValidationProofRequirement, refs []string, attestations []runtimecontract.RuntimeValidationCheckAttestationBinding) bool {
	return shellNativeCheckInspectionPreparable(inspection, requirement, refs, attestations)
}
func F_shellNativeCheckReadinessDiagnostic(inspection toolchain.NativeCheckInspection, requirement runtimecontract.RuntimeValidationProofRequirement, manifest runtimecontract.WorkspaceManifest, catalogRevision, preparationTarget string) *runtimecontract.RuntimeOriginalDiagnostic {
	return shellNativeCheckReadinessDiagnostic(inspection, requirement, manifest, catalogRevision, preparationTarget)
}
func F_shellNativeChildArgs(ctx context.Context, native string) ([]string, bool) {
	return shellNativeChildArgs(ctx, native)
}
func F_shellNativeObservationLines(subject *runtimecontract.RuntimeValidationInputReviewSubject) map[string]map[int]bool {
	return shellNativeObservationLines(subject)
}
func F_shellNativeTrimpathCallerPath(file *ast.File) bool {
	return shellNativeTrimpathCallerPath(file)
}
func F_shellNativeUnmanagedSelfExecution(file *ast.File) bool {
	return shellNativeUnmanagedSelfExecution(file)
}
func F_shellNativeValidationChecksDeclared(workspaceDirectory string, targetRefs []string, attestations []runtimecontract.RuntimeValidationCheckAttestationBinding) bool {
	return shellNativeValidationChecksDeclared(workspaceDirectory, targetRefs, attestations)
}
func F_shellObserveValidationExecutionEnvironment(requireBehavior bool) *runtimecontract.RuntimeValidationExecutionEnvironment {
	return shellObserveValidationExecutionEnvironment(requireBehavior)
}
func F_shellProcessBehaviorEnvironment(env []string, directory string, testArgs []string) []string {
	return shellProcessBehaviorEnvironment(env, directory, testArgs)
}
func F_shellProcessBehaviorInstrumentationDefectLocations(directory string, checks []runtimecontract.RuntimeValidationCheckAttestationBinding, observationErr error) []runtimecontract.RuntimeValidationFailureLocation {
	return shellProcessBehaviorInstrumentationDefectLocations(directory, checks, observationErr)
}
func F_shellProcessBehaviorTargets(ctx context.Context, command, workspace, directory string, env, refs []string) ([]string, error) {
	return shellProcessBehaviorTargets(ctx, command, workspace, directory, env, refs)
}
func F_shellProjectAdapterForObservation(protocol string) string {
	return shellProjectAdapterForObservation(protocol)
}
func F_shellProjectConjunctionObservation(fact ProjectConjunctionFact, expected []toolchain.StageSpec, diagnosticSpecs ...toolchain.StageSpec) (runtimecontract.RuntimeValidationExecutionConjunction, error) {
	return shellProjectConjunctionObservation(fact, expected, diagnosticSpecs...)
}
func F_shellProjectContentContractRef(adapter string) string {
	return shellProjectContentContractRef(adapter)
}
func F_shellProjectContentRequirements(adapter string) string {
	return shellProjectContentRequirements(adapter)
}
func F_shellProjectDiagnosticInputCurrent(directory string, request toolchain.CommandRequest) bool {
	return shellProjectDiagnosticInputCurrent(directory, request)
}
func F_shellProjectDiagnosticSourceInventory(files []runtimecontract.RuntimeValidationInputReviewFile) ([]runtimecontract.RuntimeValidationDiagnosticSource, string) {
	return shellProjectDiagnosticSourceInventory(files)
}
func F_shellProjectFixedStages(exactArgs []string, pkg string, requireBehavior ...bool) []toolchain.StageSpec {
	return shellProjectFixedStages(exactArgs, pkg, requireBehavior...)
}
func F_shellProjectInputMethodCode(ref string, file *ast.File) string {
	return shellProjectInputMethodCode(ref, file)
}
func F_shellProjectJSONCompletion(stdout []byte, complete bool) (int, int, int, bool, bool, string) {
	return shellProjectJSONCompletion(stdout, complete)
}
func F_shellProjectMultiFailedCases(stage ProjectStageFact, sources []runtimecontract.RuntimeValidationDiagnosticSource) (map[string][]string, bool) {
	return shellProjectMultiFailedCases(stage, sources)
}
func F_shellProjectNativePackage(native string) string {
	return shellProjectNativePackage(native)
}
func F_shellProjectRawFactValid(fact toolchain.RawFact) bool {
	return shellProjectRawFactValid(fact)
}
func F_shellProjectRawIdentityConsistent(raw toolchain.RawFact) bool {
	return shellProjectRawIdentityConsistent(raw)
}
func F_shellProjectRecipeDeclared(recipe runtimecontract.RuntimeValidationRecipe) bool {
	return shellProjectRecipeDeclared(recipe)
}
func F_shellProjectRequestSelected(request toolchain.CommandRequest) (bool, error) {
	return shellProjectRequestSelected(request)
}
func F_shellProjectSourceSetHash(directory string) (string, error) {
	return shellProjectSourceSetHash(directory)
}
func F_shellProjectStage3SingleFailedSourceReusable(original *ProjectStageFact, sources []runtimecontract.RuntimeValidationDiagnosticSource, want map[string][]string, baseline toolchain.CommandResult, requireBehavior bool) bool {
	return shellProjectStage3SingleFailedSourceReusable(original, sources, want, baseline, requireBehavior)
}
func F_shellProspectiveTargetSatisfactionConstraint(recipe runtimecontract.RuntimeValidationRecipe, currentTargetRefs []string, catalogObservedRevision string, requiredNativeTargetRefs ...string) (runtimecontract.RuntimeProspectiveTargetSatisfactionConstraint, bool) {
	return shellProspectiveTargetSatisfactionConstraint(recipe, currentTargetRefs, catalogObservedRevision, requiredNativeTargetRefs...)
}
func F_shellReadValidationInputSubject(directory string, targets []string, binding runtimecontract.RuntimeValidationProofRequirementBinding, review bool, maintenanceTargets ...string) (*runtimecontract.RuntimeValidationInputReviewSubject, string) {
	return shellReadValidationInputSubject(directory, targets, binding, review, maintenanceTargets...)
}
func F_shellReportedAssertion(assertion string) runtimecontract.RuntimeValidationReportedAssertion {
	return shellReportedAssertion(assertion)
}
func F_shellReviewedNativeCheckTarget(native string) string {
	return shellReviewedNativeCheckTarget(native)
}
func F_shellSameFailureAssertions(expected, observed []runtimecontract.RuntimeValidationCheckFailure) bool {
	return shellSameFailureAssertions(expected, observed)
}
func F_shellStage3InputContractViolationDiagnostic(request toolchain.CommandRequest, stage ProjectStageFact, directory string, observations ...*runtimecontract.RuntimeValidationObservation) *runtimecontract.ValidationFailureDiagnostic {
	return shellStage3InputContractViolationDiagnostic(request, stage, directory, observations...)
}
func F_shellSupplementCheckRef(native string) string {
	return shellSupplementCheckRef(native)
}
func F_shellSupplementTargetRef(native string) string {
	return shellSupplementTargetRef(native)
}
func F_shellValidationCheckAttestations(recipe runtimecontract.RuntimeValidationRecipe, requirement runtimecontract.RuntimeValidationProofRequirement) ([]runtimecontract.RuntimeValidationCheckAttestationBinding, bool) {
	return shellValidationCheckAttestations(recipe, requirement)
}
func F_shellValidationDeclaredDeadlineRequirement(timeoutMillis int64) string {
	return shellValidationDeclaredDeadlineRequirement(timeoutMillis)
}
func F_shellValidationDiagnosticClassAndTarget(output toolchain.CommandResult, validationEvidence runtimecontract.RuntimeValidationEvidence, execCommand string, timedOut bool, policyViolation bool, err error) (string, string, string) {
	return shellValidationDiagnosticClassAndTarget(output, validationEvidence, execCommand, timedOut, policyViolation, err)
}
func F_shellValidationDiagnosticTargetRefs(output toolchain.CommandResult, request toolchain.CommandRequest, execCommand string) []string {
	return shellValidationDiagnosticTargetRefs(output, request, execCommand)
}
func F_shellValidationGenerationContext(directory string, manifest runtimecontract.WorkspaceManifest, revision string) *runtimecontract.RuntimeValidationGenerationContext {
	return shellValidationGenerationContext(directory, manifest, revision)
}
func F_shellValidationInputAddition(check runtimecontract.RuntimeValidationCheckAttestationBinding) runtimecontract.RuntimeValidationInputAddition {
	return shellValidationInputAddition(check)
}
func F_shellValidationInputCompileFact(output toolchain.CommandResult, request toolchain.CommandRequest, command string) ([]runtimecontract.RuntimeValidationInputLocation, *runtimecontract.RuntimeValidationInputRepair) {
	return shellValidationInputCompileFact(output, request, command)
}
func F_shellValidationInputMaintenance(directory string, refs []string, inspection toolchain.NativeCheckInspection, requirement runtimecontract.RuntimeValidationProofRequirement, recipe runtimecontract.RuntimeValidationRecipe, checks []runtimecontract.RuntimeValidationCheckAttestationBinding) *runtimecontract.RuntimeValidationInputMaintenance {
	return shellValidationInputMaintenance(directory, refs, inspection, requirement, recipe, checks)
}
func F_shellValidationNativeCheckTargetRef(requirement runtimecontract.RuntimeValidationProofRequirement, attestations ...runtimecontract.RuntimeValidationCheckAttestationBinding) string {
	return shellValidationNativeCheckTargetRef(requirement, attestations...)
}
func F_shellValidationOwnerDiagnosticCode(output toolchain.CommandResult, validationEvidence runtimecontract.RuntimeValidationEvidence, execCommand, class, fallback string) string {
	return shellValidationOwnerDiagnosticCode(output, validationEvidence, execCommand, class, fallback)
}
func F_shellValidationProofPreparation(workspaceDirectory string, manifest runtimecontract.WorkspaceManifest, catalogObservedRevision string, recipeReady bool, recipe runtimecontract.RuntimeValidationRecipe, requirement runtimecontract.RuntimeValidationProofRequirement, attestations []runtimecontract.RuntimeValidationCheckAttestationBinding) (runtimecontract.RuntimeValidationProofPreparation, string, bool, bool) {
	return shellValidationProofPreparation(workspaceDirectory, manifest, catalogObservedRevision, recipeReady, recipe, requirement, attestations)
}
func F_shellValidationRecipeSchemaHash(recipe runtimecontract.RuntimeValidationRecipe) string {
	return shellValidationRecipeSchemaHash(recipe)
}
func F_shellValidationSupplementAttestations(values []runtimecontract.RuntimeValidationCheckAttestationBinding, refs []string) []runtimecontract.RuntimeValidationCheckAttestationBinding {
	return shellValidationSupplementAttestations(values, refs)
}
func F_shellValidationSurfaces(declared, staticallyReady, ready []runtimecontract.RuntimeValidationRecipe, requirements []runtimecontract.RuntimeValidationProofRequirement, binding runtimecontract.RuntimeWorkspaceManifestBinding, catalogObservedRevision string, workspaceDirectories ...string) []runtimecontract.RuntimeValidationSurface {
	return shellValidationSurfaces(declared, staticallyReady, ready, requirements, binding, catalogObservedRevision, workspaceDirectories...)
}
func F_shellWorkspaceBehaviorTargets(directory, coveragePath string, refs []string) ([]string, error) {
	return shellWorkspaceBehaviorTargets(directory, coveragePath, refs)
}
func F_validateGoTestPackageTargets(deliverableDirectory string, args []string) error {
	return validateGoTestPackageTargets(deliverableDirectory, args)
}
func F_validateGoTestValidationPreflight(deliverableDirectory string, args []string) error {
	return validateGoTestValidationPreflight(deliverableDirectory, args)
}
func F_validateShellBehaviorRecipeArgs(args []string) error {
	return validateShellBehaviorRecipeArgs(args)
}
func F_workspaceContainsGoTestFiles(root string) (bool, error) {
	return workspaceContainsGoTestFiles(root)
}
