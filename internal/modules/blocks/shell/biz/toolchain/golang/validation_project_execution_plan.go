package golang

import (
	"github.com/muidea/workorch/internal/modules/blocks/shell/biz/toolchain"
	"os"
	"runtime"
	"slices"
	"strings"

	rc "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

var (
	shellReadProcFile = os.ReadFile
	shellStatProcPath = os.Stat
)

func shellObserveValidationExecutionEnvironment(requireBehavior bool) *rc.RuntimeValidationExecutionEnvironment {
	coverageObservation := rc.RuntimeValidationCoverageObservationNotRequired
	if requireBehavior {
		coverageObservation = rc.RuntimeValidationCoverageObservationInProcessOrBuiltChild
	}
	env := &rc.RuntimeValidationExecutionEnvironment{
		ProcessPrivilege:            rc.RuntimeValidationProcessPrivilegeUnprivilegedHost,
		WorkspaceIsolation:          rc.RuntimeValidationWorkspaceIsolationEphemeralCopy,
		UnprivilegedUserNamespace:   rc.RuntimeValidationUserNamespaceUnavailable,
		NetworkScope:                rc.RuntimeValidationNetworkScopeHostLoopback,
		VCSMetadata:                 rc.RuntimeValidationVCSMetadataExcluded,
		NestedCommandScope:          rc.RuntimeValidationNestedCommandScopeExcludedHarness,
		BehaviorCoverageObservation: coverageObservation,
		ProcessEnvironment:          rc.RuntimeValidationProcessEnvironmentSanitizedEphemeralHome,
		ExternalExecutionScope:      rc.RuntimeValidationExternalExecutionLocalWorkspaceOnly,
		WorkspaceMutation:           rc.RuntimeValidationWorkspaceMutationReadOnlyEphemeralCopy,
	}
	if runtime.GOOS != "linux" {
		return env
	}
	observedSysctl := false
	if raw, err := shellReadProcFile("/proc/sys/kernel/apparmor_restrict_unprivileged_userns"); err == nil {
		observedSysctl = true
		if strings.TrimSpace(string(raw)) == "1" {
			env.UnprivilegedUserNamespace = rc.RuntimeValidationUserNamespaceRestricted
			return env
		}
	}
	if raw, err := shellReadProcFile("/proc/sys/kernel/unprivileged_userns_clone"); err == nil {
		observedSysctl = true
		if strings.TrimSpace(string(raw)) == "0" {
			env.UnprivilegedUserNamespace = rc.RuntimeValidationUserNamespaceRestricted
			return env
		}
	}
	if observedSysctl {
		env.UnprivilegedUserNamespace = rc.RuntimeValidationUserNamespaceAllowed
		return env
	}
	if _, err := shellStatProcPath("/proc/self/ns/user"); err == nil {
		env.UnprivilegedUserNamespace = rc.RuntimeValidationUserNamespaceAllowed
	}
	return env
}

// The same owner compiler used by dispatch supplies exact native selectors.
// It performs only read-only host sysctl file observation for environment facts,
// launches no subprocesses, and makes no semantic sufficiency judgment.
func shellProjectReviewExecutionPlan(subject *rc.RuntimeValidationInputReviewSubject, binding rc.RuntimeValidationProofRequirementBinding) (*rc.RuntimeValidationExecutionPlan, error) {
	if len(binding.CheckAttestations) == 0 || !shellProjectObservationProtocol(binding.CheckAttestations[0].ObservationProtocolRef) {
		return nil, nil
	}
	pkg, err := shellIsolatedValidationPackage(binding.CheckAttestations)
	if err != nil {
		return nil, err
	}
	protocol := binding.CheckAttestations[0].ObservationProtocolRef
	requireBehavior := shellProjectRequiresBehavior(protocol)
	request := toolchain.CommandRequest{Command: "go", Args: []string{"test", "-v", "./..."}, ValidationCheckAttestations: binding.CheckAttestations}
	plan := &rc.RuntimeValidationExecutionPlan{
		ExecutionEnvironment: shellObserveValidationExecutionEnvironment(requireBehavior),
	}
	if subject.Recipe != nil {
		if subject.Recipe.Command != "" {
			request.Command, request.Args = subject.Recipe.Command, slices.Clone(subject.Recipe.Args)
		}
		plan.TimeoutMillis = subject.Recipe.TimeoutMillis
	}
	if err := instrumentManagedValidationNativeChecks(&request); err != nil {
		return nil, err
	}
	identities := shellProjectExecutionStageIdentitiesForProtocol(pkg, protocol)
	stage3Race := !shellReviewSubjectMeasuresLatencyDistribution(subject, pkg)
	specs := shellProjectFixedStagesWithStage3Race(request.Args, pkg, requireBehavior, stage3Race)
	if shellProjectMultiFailureProtocol(protocol) && len(subject.DiagnosticSources) > 0 {
		specs[3].Args = shellProjectFinalStageArgsWithSourcesForRace(specs[3].Args, pkg, subject.DiagnosticSources, stage3Race)
	}
	for i, spec := range specs {
		instrumentation := []string{"gowork_off", "trimpath"}
		if i == 1 {
			instrumentation = append(instrumentation, "exclude_validation_harness")
		}
		if i == 2 {
			instrumentation = append(instrumentation, "exclude_validation_harness", "race")
		}
		if i == 3 {
			if stage3Race {
				instrumentation = append(instrumentation, "race")
			}
			if requireBehavior {
				instrumentation = append(instrumentation, "coverage_behavior", "process_behavior")
			}
		}
		if spec.JSON && (shellProjectMultiFailureProtocol(protocol) || shellNativeChannelMethodRequired(subject.Files)) {
			instrumentation = append(instrumentation, "native_source_channel")
		}
		slices.Sort(instrumentation)
		stage := rc.RuntimeValidationPlannedStage{Identity: identities[i], Command: "go", Args: slices.Clone(spec.Args), Instrumentation: instrumentation}
		if i == 3 {
			stage.RequiredCheckRefs = toolchain.NormalizeStrings(binding.RequiredCheckRefs)
		}
		plan.Stages = append(plan.Stages, stage)
	}
	return plan, nil
}
