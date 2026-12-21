package shell

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"hash"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/muidea/workorch/internal/modules/blocks/shell/biz/toolchain"
	"github.com/muidea/workorch/internal/modules/blocks/shell/biz/toolchain/golang"
	modulecommon "github.com/muidea/workorch/internal/modules/blocks/shell/pkg/common"
	"github.com/muidea/workorch/internal/pkg/common"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

// Test-only protocol constants matching toolchain/golang internal constants.
// Production exports in toolchain/golang/exports.go are never extended for tests.
const (
	shellGoTestObservationProtocolRef                  = "shell/go-test-json/v1"
	shellGoBehaviorObservationProtocolRef              = "shell/go-test-json/workspace-behavior"
	shellGoEntrypointObservationProtocolRef            = "shell/go-test-json/entrypoint-behavior"
	shellGoIsolatedEntrypointObservationProtocolRef    = "shell/go-test-json/isolated-package-behavior"
	shellGoSupplementObservationProtocolRef            = "shell/go-test-json/supplemented-behavior"
	shellGoConjunctiveEntrypointObservationProtocolRef = "shell/go-test-json/conjunctive-package-behavior"
	shellProjectConjunctionProtocolRef                 = "shell/go-test-json/project-conjunction-behavior"
	shellProjectFailureDiagnosticProtocolRef           = "shell/go-test-json/project-failure-diagnostic-behavior"
	shellProjectMultiFailureDiagnosticProtocolRef      = "shell/go-test-json/project-multi-failure-behavior"
	shellProjectMultiFailureArtifactProtocolRef        = "shell/go-test-json/project-multi-failure-artifact"
	shellValidationApplicableInputRequiredReason       = "applicable_workspace_input_required"
	shellValidationStaticUnavailableReason             = "owner_static_execution_unavailable"
	shellProjectInputContentContractRef                = "shell/go-test-input/project-conjunction/v1"
	shellProjectReviewScopeContractRef                 = "shell/go-test-input/project-conjunction-review/v1"
	shellProjectSupplementContentContractRef           = "shell/go-test-input/project-supplement/v1"
	shellProjectMultiFailureArtifactReviewScopeRef     = "shell/go-test-input/project-multi-failure-artifact-review/v1"
	shellInputSymbolRepairCode                         = "validation_input_symbol_case_mismatch"
	shellIsolatedInputContentContractRef               = "shell/go-test-input/isolated-entrypoint/v1"
	shellIsolatedReviewScopeContractRef                = "shell/go-test-input/isolated-package-review/v1"
	shellConjunctiveInputContentContractRef            = "shell/go-test-input/conjunctive-entrypoint/v1"
	shellConjunctiveReviewScopeContractRef             = "shell/go-test-input/conjunctive-package-review/v1"
	shellSupplementContentContractRef                  = "shell/go-test-input/single-conjunctive-test/v2"
	maxNativeCheckSourceBytes                          = 8 << 20
	maxShellBehaviorNativeChecks                       = 32
	maxShellProcessCoverageFiles                       = 128
)

const managedNativeSourceTestHelper = `
func managedNativeSource(t *testing.T) bool {
 t.Helper()
 if os.Getenv("WORKORCH_NATIVE_SOURCE_CHILD")==t.Name(){return false}
 t.Parallel()
 runner:=os.Getenv("WORKORCH_NATIVE_SOURCE_RUNNER")
 if runner==""{t.Fatal("owner runner unavailable")}
 if err:=exec.Command(runner,t.Name()).Run();err!=nil{t.Fatal("owner native execution failed",err)}
 return true
}
`

type testRawBuffer struct {
	buf    bytes.Buffer
	hash   hash.Hash
	bytes  int64
	budget *toolchain.RawBudget
}

func newTestRawBuffer() *testRawBuffer {
	return &testRawBuffer{hash: sha256.New()}
}

func (b *testRawBuffer) Write(p []byte) (int, error) {
	n := len(p)
	b.bytes += int64(n)
	_, _ = b.hash.Write(p)
	if remaining := toolchain.ProjectRawOutputMaxBytes - b.buf.Len(); remaining > 0 {
		if len(p) > remaining {
			p = p[:remaining]
		}
		if b.budget != nil {
			p = p[:b.budget.Take(len(p))]
		}
		_, _ = b.buf.Write(p)
	}
	return n, nil
}

func (b *testRawBuffer) fact() toolchain.RawFact {
	fact := toolchain.RawFact{
		Bytes:      b.bytes,
		SHA256:     hex.EncodeToString(b.hash.Sum(nil)),
		SavedBytes: int64(b.buf.Len()),
		Complete:   b.bytes == int64(b.buf.Len()),
		Raw:        append([]byte(nil), b.buf.Bytes()...),
	}
	if !fact.Complete {
		fact.OmittedReason = "shell_stage_raw_output_capacity_exceeded"
		if b.buf.Len() < toolchain.ProjectRawOutputMaxBytes {
			fact.OmittedReason = "shell_execution_raw_output_capacity_exceeded"
		}
	}
	return fact
}

func writeNativeStructureSource(t interface {
	Helper()
	Fatal(...any)
}, root, target, body string) {
	t.Helper()
	full := filepath.Join(root, filepath.FromSlash(target))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

// Wrappers strictly delegating to existing production exports in toolchain/golang/exports.go.
func attachShellValidationCheckFailures(output *toolchain.CommandResult, request toolchain.CommandRequest) {
	golang.AttachShellValidationCheckFailures(output, request)
}

func attachShellValidationFailureDiagnostic(output *toolchain.CommandResult, request toolchain.CommandRequest, execCommand string, exitCode int, timedOut bool, policyViolation bool, err error) {
	golang.AttachShellValidationFailureDiagnostic(output, request, execCommand, exitCode, timedOut, policyViolation, err)
}

func attachShellValidationObservation(output *toolchain.CommandResult, command string, args []string, recipeID string, managed bool) {
	golang.AttachShellValidationObservation(output, command, args, recipeID, managed)
}

func finalizeShellResult(output toolchain.CommandResult, executeErr error) (toolchain.CommandResult, error) {
	return golang.FinalizeShellResult(output, executeErr)
}

func instrumentManagedValidationNativeChecks(request *toolchain.CommandRequest) error {
	return golang.InstrumentManagedValidationNativeChecks(request)
}

func prepareShellBehaviorObservation(request toolchain.CommandRequest, args []string, executionDirectories ...string) ([]string, string, error) {
	return golang.PrepareShellBehaviorObservation(request, args, executionDirectories...)
}

func shellBehaviorEnvironment(env []string) []string {
	return golang.ShellBehaviorEnvironment(env)
}

func shellIsolatedValidationPackage(checks []runtimecontract.RuntimeValidationCheckAttestationBinding) (string, error) {
	return golang.IsolatedValidationPackage(checks)
}

func shellObserveValidationExecutionEnvironment(requireBehavior bool) *runtimecontract.RuntimeValidationExecutionEnvironment {
	return golang.ObserveValidationExecutionEnvironment(requireBehavior)
}

func shellProcessBehaviorEnvironment(env []string, directory string, testArgs []string) []string {
	return golang.ShellProcessBehaviorEnvironment(env, directory, testArgs)
}

func shellProcessBehaviorTargets(ctx context.Context, command, workspace, directory string, env, refs []string) ([]string, error) {
	return golang.ShellProcessBehaviorTargets(ctx, command, workspace, directory, env, refs)
}

func shellProjectRequestSelected(request toolchain.CommandRequest) (bool, error) {
	return golang.ProjectRequestSelected(request)
}

func shellValidationRecipeSchemaHash(recipe runtimecontract.RuntimeValidationRecipe) string {
	return golang.ValidationRecipeSchemaHash(recipe)
}

func shellValidationSurfaces(declared, staticallyReady, ready []runtimecontract.RuntimeValidationRecipe, requirements []runtimecontract.RuntimeValidationProofRequirement, binding runtimecontract.RuntimeWorkspaceManifestBinding, catalogObservedRevision string, workspaceDirectories ...string) []runtimecontract.RuntimeValidationSurface {
	return golang.ValidationSurfaces(declared, staticallyReady, ready, requirements, binding, catalogObservedRevision, workspaceDirectories...)
}

var (
	testProjectNativeIdentity     = regexp.MustCompile(`^TestWorkOrchCWI_([A-F0-9]{64})_Check_[A-Z0-9_]+_ProjectInput$`)
	testConjunctiveNativeIdentity = regexp.MustCompile(`^TestWorkOrchCWI_([A-F0-9]{64})_Check_[A-Z0-9_]+_ConjunctiveInput$`)
	testIsolatedNativeIdentity    = regexp.MustCompile(`^TestWorkOrchCWI_[A-Z0-9_]+_IsolatedInput$`)
)

func testProjectNativePackage(native string) string {
	match := testProjectNativeIdentity.FindStringSubmatch(strings.TrimSuffix(native, "_Behavior"))
	if len(match) != 2 {
		return ""
	}
	return "workorch_validation/project/" + strings.ToLower(match[1])
}

func testConjunctiveNativePackage(native string) string {
	match := testConjunctiveNativeIdentity.FindStringSubmatch(strings.TrimSuffix(native, "_Behavior"))
	if len(match) != 2 {
		return ""
	}
	return "workorch_validation/conjunctive/" + strings.ToLower(match[1])
}

func testRequirementIdentity(prefix string, requirement runtimecontract.RuntimeValidationProofRequirement) string {
	body, _ := json.Marshal(requirement.Normalized())
	digest := sha256.Sum256(append([]byte(prefix+"\x00"), body...))
	return hex.EncodeToString(digest[:])
}

func testValidationInputReviewRequired(adapter string) bool {
	return adapter == modulecommon.ValidationRecipeAdapterReviewedEntrypoint ||
		adapter == modulecommon.ValidationRecipeAdapterIsolatedEntrypoint ||
		adapter == modulecommon.ValidationRecipeAdapterConjunctiveEntrypoint ||
		golang.ProjectAdapter(adapter)
}

func shellValidationCheckAttestations(recipe runtimecontract.RuntimeValidationRecipe, requirement runtimecontract.RuntimeValidationProofRequirement) ([]runtimecontract.RuntimeValidationCheckAttestationBinding, bool) {
	project := golang.ProjectAdapter(recipe.AdapterRef)
	if project && (!shellProjectRecipeDeclared(recipe) || requirement.Validate() != nil) {
		return nil, false
	}
	if recipe.AdapterRef == modulecommon.ValidationRecipeAdapterProjectMultiFailureArtifact && requirement.ValidationRecipeID != recipe.ID {
		return nil, false
	}
	if recipe.AdapterRef == modulecommon.ValidationRecipeAdapterConjunctiveEntrypoint && (requirement.Validate() != nil || recipe.InputReviewProtocolRef != runtimecontract.RuntimeValidationInputReviewProtocol) {
		return nil, false
	}
	command, args, err := toolchain.CommandSpec(recipe.Command, recipe.Args)
	if err != nil {
		return nil, false
	}
	command, args, _ = toolchain.NormalizeExecutionCommand(command, args)
	if filepath.Base(strings.TrimSpace(command)) != "go" || len(args) == 0 || strings.TrimSpace(args[0]) != "test" {
		return nil, false
	}
	protocol := shellGoTestObservationProtocolRef
	if (recipe.AdapterRef == modulecommon.ValidationRecipeAdapterReviewedEntrypoint || recipe.AdapterRef == modulecommon.ValidationRecipeAdapterIsolatedEntrypoint) && len(requirement.RequiredCheckRefs) != 1 {
		return nil, false
	}
	if recipe.AdapterRef == modulecommon.ValidationRecipeAdapterProjectNative || recipe.AdapterRef == modulecommon.ValidationRecipeAdapterProjectEntrypoint || testValidationInputReviewRequired(recipe.AdapterRef) {
		protocol = shellGoBehaviorObservationProtocolRef
		if recipe.AdapterRef == modulecommon.ValidationRecipeAdapterProjectEntrypoint || recipe.AdapterRef == modulecommon.ValidationRecipeAdapterReviewedEntrypoint {
			protocol = shellGoEntrypointObservationProtocolRef
		}
		if recipe.AdapterRef == modulecommon.ValidationRecipeAdapterIsolatedEntrypoint {
			protocol = shellGoIsolatedEntrypointObservationProtocolRef
		}
		if recipe.AdapterRef == modulecommon.ValidationRecipeAdapterConjunctiveEntrypoint {
			protocol = shellGoConjunctiveEntrypointObservationProtocolRef
		}
		if project {
			protocol = golang.ProjectAdapterProtocol(recipe.AdapterRef)
		}
		if len(requirement.RequiredCheckRefs) == 0 || len(requirement.RequiredCheckRefs) > maxShellBehaviorNativeChecks {
			return nil, false
		}
	}
	for index := 1; index < len(args); index++ {
		arg := strings.TrimSpace(args[index])
		if arg == "-run" || arg == "--run" || strings.HasPrefix(arg, "-run=") || strings.HasPrefix(arg, "--run=") {
			return nil, false
		}
	}
	ret := make([]runtimecontract.RuntimeValidationCheckAttestationBinding, 0, len(requirement.RequiredCheckRefs))
	for _, required := range requirement.Normalized().RequiredCheckRefs {
		suffix := strings.TrimPrefix(required, "workorch-cwi-check-")
		if suffix == required {
			for _, source := range requirement.SourceObligationChecks {
				if source.CheckRef == required {
					suffix = "OBLIGATION_" + strings.TrimPrefix(required, "workorch-obligation-check-")
					break
				}
			}
		}
		if suffix == required || suffix == "" {
			return nil, false
		}
		native := "TestWorkOrchCWI_" + strings.ToUpper(suffix)
		if recipe.AdapterRef == modulecommon.ValidationRecipeAdapterReviewedEntrypoint {
			native += "_EntrypointInput"
		}
		if recipe.AdapterRef == modulecommon.ValidationRecipeAdapterIsolatedEntrypoint {
			native += "_IsolatedInput"
			if !testIsolatedNativeIdentity.MatchString(native) {
				return nil, false
			}
		}
		if recipe.AdapterRef == modulecommon.ValidationRecipeAdapterConjunctiveEntrypoint {
			native = "TestWorkOrchCWI_" + strings.ToUpper(testRequirementIdentity("shell-conjunctive-requirement/v1", requirement)) + "_Check_" + strings.ToUpper(suffix) + "_ConjunctiveInput"
			if testConjunctiveNativePackage(native) == "" {
				return nil, false
			}
		}
		stagesHash := ""
		if project {
			native = "TestWorkOrchCWI_" + strings.ToUpper(testRequirementIdentity("shell-project-conjunction-requirement/v1", requirement)) + "_Check_" + strings.ToUpper(suffix) + "_ProjectInput"
			pkg := testProjectNativePackage(native)
			if pkg == "" {
				return nil, false
			}
			stagesHash = runtimecontract.StableRuntimeValidationExecutionStagesHash(golang.ProjectExecutionStageIdentitiesForProtocol(pkg, protocol))
		}
		ret = append(ret, runtimecontract.RuntimeValidationCheckAttestationBinding{
			RequiredCheckRef:       required,
			NativeCheckRef:         native,
			ObservationProtocolRef: protocol,
			ExecutionStagesHash:    stagesHash,
		})
	}
	return ret, len(ret) > 0
}

func testReviewedNativeCheck(check runtimecontract.RuntimeValidationCheckAttestationBinding) bool {
	proto := check.ObservationProtocolRef
	return proto == shellGoEntrypointObservationProtocolRef ||
		proto == shellGoIsolatedEntrypointObservationProtocolRef ||
		proto == shellGoConjunctiveEntrypointObservationProtocolRef ||
		golang.ProjectObservationProtocol(proto)
}

func shellValidationNativeCheckTargetRef(requirement runtimecontract.RuntimeValidationProofRequirement, attestations ...runtimecontract.RuntimeValidationCheckAttestationBinding) string {
	requirement = requirement.Normalized()
	if len(attestations) != 0 && testReviewedNativeCheck(attestations[0]) {
		return shellReviewedNativeCheckTarget(attestations[0].NativeCheckRef)
	}
	digest := sha256.Sum256([]byte("workorch-shell-native-check-target/v1\x00" + requirement.Hash))
	return "workorch_validation/cwi_" + hex.EncodeToString(digest[:10]) + "_test.go"
}

func shellReviewedNativeCheckTarget(native string) string {
	if pkg := testProjectNativePackage(native); pkg != "" {
		return pkg + "/input_test.go"
	}
	if pkg := testConjunctiveNativePackage(native); pkg != "" {
		return pkg + "/input_test.go"
	}
	if testIsolatedNativeIdentity.MatchString(native) {
		return shellIsolatedNativePackage(native) + "/input_test.go"
	}
	return "workorch_validation/entrypoint/" + strings.ToLower(native) + "_test.go"
}

func shellSupplementCheckRef(native string) string { return native + "_Behavior" }

func shellSupplementTargetRef(native string) string {
	if pkg := testProjectNativePackage(native); pkg != "" {
		digest := strings.ToLower(strings.TrimPrefix(native, "TestWorkOrchCWI_"))
		return pkg + "/behavior_" + digest + "_test.go"
	}
	if pkg := testConjunctiveNativePackage(native); pkg != "" {
		digest := strings.ToLower(strings.TrimPrefix(native, "TestWorkOrchCWI_"))
		return pkg + "/behavior_" + digest + "_test.go"
	}
	if testIsolatedNativeIdentity.MatchString(native) {
		return shellIsolatedNativePackage(native) + "/behavior_test.go"
	}
	return "workorch_validation/behavior_" + strings.ToLower(strings.TrimPrefix(native, "TestWorkOrchCWI_")) + "_test.go"
}

func shellValidationSupplementAttestations(values []runtimecontract.RuntimeValidationCheckAttestationBinding, refs []string) []runtimecontract.RuntimeValidationCheckAttestationBinding {
	values = runtimecontract.CloneRuntimeValidationCheckAttestationBindings(values)
	supplemented := false
	for i := range values {
		proto := values[i].ObservationProtocolRef
		if proto != shellGoBehaviorObservationProtocolRef && proto != shellGoEntrypointObservationProtocolRef && proto != shellGoIsolatedEntrypointObservationProtocolRef && proto != shellGoConjunctiveEntrypointObservationProtocolRef && !golang.ProjectObservationProtocol(proto) {
			continue
		}
		if toolchain.StringIncluded(refs, shellSupplementTargetRef(values[i].NativeCheckRef)) {
			values[i].SupplementalNativeCheckRef = shellSupplementCheckRef(values[i].NativeCheckRef)
			supplemented = true
		}
	}
	if supplemented {
		for i := range values {
			if values[i].ObservationProtocolRef == shellGoBehaviorObservationProtocolRef {
				values[i].ObservationProtocolRef = shellGoSupplementObservationProtocolRef
			}
		}
	}
	return values
}

func shellProjectRecipeDeclared(recipe runtimecontract.RuntimeValidationRecipe) bool {
	return golang.ProjectAdapter(recipe.AdapterRef) &&
		recipe.InputReviewProtocolRef == runtimecontract.RuntimeValidationInputReviewProtocol &&
		(recipe.Command == "" && len(recipe.Args) == 0 || recipe.Command == "go" && strings.Join(recipe.Args, "\x00") == "test\x00-v\x00./...") &&
		(recipe.TimeoutMillis == 0 || recipe.TimeoutMillis >= 1000 && recipe.TimeoutMillis <= toolchain.MaxCommandTimeout.Milliseconds())
}

func shellProjectAdapterForObservation(protocol string) string {
	switch protocol {
	case shellProjectMultiFailureArtifactProtocolRef:
		return modulecommon.ValidationRecipeAdapterProjectMultiFailureArtifact
	case shellProjectMultiFailureDiagnosticProtocolRef:
		return modulecommon.ValidationRecipeAdapterProjectMultiFailureDiagnostic
	case shellProjectFailureDiagnosticProtocolRef:
		return modulecommon.ValidationRecipeAdapterProjectFailureDiagnostic
	default:
		return modulecommon.ValidationRecipeAdapterProjectConjunction
	}
}

func shellProjectRawFactValid(fact toolchain.RawFact) bool {
	if !fact.Complete || fact.Bytes != int64(len(fact.Raw)) || fact.SavedBytes != fact.Bytes || fact.OmittedReason != "" {
		return false
	}
	digest := sha256.Sum256(fact.Raw)
	return fact.SHA256 == hex.EncodeToString(digest[:])
}

func shellIsolatedNativePackage(native string) string {
	return "workorch_validation/isolated/" + strings.ToLower(strings.TrimSuffix(native, "_Behavior"))
}

func shellInputReviewForRequirement(directory string, targets []string, binding runtimecontract.RuntimeValidationProofRequirementBinding, requirement runtimecontract.RuntimeValidationProofRequirement) (*runtimecontract.RuntimeValidationInputReviewSubject, string) {
	if len(binding.CheckAttestations) == 0 {
		return nil, "validation_input_review_mapping_unsupported"
	}
	recipe := runtimecontract.RuntimeValidationRecipe{
		ID:                     binding.ValidationRecipeID,
		Command:                "go",
		Args:                   []string{"test", "-v", "./..."},
		AdapterRef:             shellProjectAdapterForObservation(binding.CheckAttestations[0].ObservationProtocolRef),
		InputReviewProtocolRef: runtimecontract.RuntimeValidationInputReviewProtocol,
	}
	switch binding.CheckAttestations[0].ObservationProtocolRef {
	case shellGoConjunctiveEntrypointObservationProtocolRef:
		recipe.AdapterRef = modulecommon.ValidationRecipeAdapterConjunctiveEntrypoint
	case shellGoEntrypointObservationProtocolRef, shellGoSupplementObservationProtocolRef:
		recipe.AdapterRef = modulecommon.ValidationRecipeAdapterReviewedEntrypoint
	case shellGoIsolatedEntrypointObservationProtocolRef:
		recipe.AdapterRef = modulecommon.ValidationRecipeAdapterIsolatedEntrypoint
	case shellGoTestObservationProtocolRef, shellGoBehaviorObservationProtocolRef:
		recipe.AdapterRef = modulecommon.ValidationRecipeAdapterProjectNative
	}
	manifest := shellTestWorkspaceManifestBinding("review-lookup", targets)
	surfaces := golang.ValidationSurfaces(
		[]runtimecontract.RuntimeValidationRecipe{recipe},
		[]runtimecontract.RuntimeValidationRecipe{recipe},
		[]runtimecontract.RuntimeValidationRecipe{recipe},
		[]runtimecontract.RuntimeValidationProofRequirement{requirement},
		manifest,
		"policy",
		directory,
	)
	if len(surfaces) != 1 {
		return nil, "validation_input_review_unavailable"
	}
	for _, b := range surfaces[0].ProofRequirementBindings {
		if b.RequirementHash == binding.RequirementHash && b.InputReview != nil {
			return b.InputReview, ""
		}
	}
	for _, u := range surfaces[0].ProofRequirementUnavailabilities {
		if u.Requirement.Hash == binding.RequirementHash && u.OriginalDiagnostic != nil {
			return nil, u.OriginalDiagnostic.OriginalCode
		}
	}
	return nil, "validation_input_review_unavailable"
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

func equalValidationChecks(got, want []string) bool {
	if len(got) != len(want) {
		return false
	}
	for idx := range got {
		if got[idx] != want[idx] {
			return false
		}
	}
	return true
}
