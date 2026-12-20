package golang

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"github.com/muidea/workorch/internal/modules/blocks/shell/biz/toolchain"
	"os"
	"path"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

const shellProjectDiagnosticMinRemainingBudget = 10 * time.Second

func shellProjectDiagnosticInputCurrent(directory string, request toolchain.CommandRequest) bool {
	binding := request.ValidationProofBinding
	if binding.InputReview == nil || binding.InputReview.DiagnosticSourceContractRef != runtimecontract.RuntimeValidationDiagnosticSourceReviewV1 || binding.Validate() != nil || !slices.Equal(binding.CheckAttestations, request.ValidationCheckAttestations) {
		return false
	}
	current, code := shellInputReview(directory, request.EffectiveValidationTargetRefs(), binding)
	if code != "" {
		return false
	}
	current.LineageAssertions = slices.Clone(binding.InputReview.LineageAssertions)
	// The diagnostic is inside the already sealed transaction. Check current
	// source bytes/membership against its exact declared method, rather than
	// silently swapping a newer built-in review declaration mid-execution.
	current.ScopeContractRef, current.ScopeRequirements = binding.InputReview.ScopeContractRef, binding.InputReview.ScopeRequirements
	current.Hash = runtimecontract.StableRuntimeValidationInputReviewSubjectHash(*current, binding)
	return reflect.DeepEqual(current, binding.InputReview)
}

// Every failing case must resolve uniquely against the previously sealed owner
// inventory. Package failures must be exhausted by real test-case failures.
func shellProjectMultiFailedCases(stage ProjectStageFact, sources []runtimecontract.RuntimeValidationDiagnosticSource) (map[string][]string, bool) {
	if stage.NativeSourceFailure != "" || !stage.Started || stage.ExitCode == 0 || !stage.KnownFailure || stage.TimedOut || stage.CleanupFailed || !stage.TerminalComplete || !shellProjectRawFactValid(stage.Stdout) || !shellProjectRawFactValid(stage.Stderr) || stage.SourceBefore == "" || stage.SourceBefore != stage.SourceAfter {
		return nil, false
	}
	failed := map[string][]string{}
	failedPackages, casePackages := map[string]bool{}, map[string]bool{}
	seen := map[string]bool{}
	scanner := bufio.NewScanner(bytes.NewReader(stage.Stdout.Raw))
	scanner.Buffer(make([]byte, 4096), toolchain.ProjectRawOutputMaxBytes+1)
	for scanner.Scan() {
		if len(bytes.TrimSpace(scanner.Bytes())) == 0 {
			continue
		}
		var event GoTestJSONEvent
		if json.Unmarshal(scanner.Bytes(), &event) != nil || event.Action == "build-fail" || event.Action == "build-output" || event.Action == "skip" && event.Test != "" {
			return nil, false
		}
		if event.Action != "fail" {
			continue
		}
		if event.Test == "" {
			failedPackages[event.Package] = true
			continue
		}
		root, _, _ := strings.Cut(event.Test, "/")
		native := event.Package + "/" + root
		sourceRef := ""
		for _, source := range sources {
			if source.NativeCaseRef == native {
				if sourceRef != "" {
					return nil, false
				}
				sourceRef = source.SourceRef
			}
		}
		key := event.Package + "\x00" + event.Test
		if sourceRef == "" || seen[key] {
			return nil, false
		}
		failed[sourceRef] = append(failed[sourceRef], key)
		seen[key], casePackages[event.Package] = true, true
	}
	if scanner.Err() != nil || len(failed) == 0 || len(failedPackages) != len(casePackages) {
		return nil, false
	}
	for pkg := range failedPackages {
		if !casePackages[pkg] {
			return nil, false
		}
	}
	for ref := range failed {
		slices.Sort(failed[ref])
	}
	return failed, true
}

func shellProjectFailureDetailsComplete(cases []string, details []runtimecontract.RuntimeValidationCheckFailure) bool {
	for _, key := range cases {
		pkg, cas, _ := strings.Cut(key, "\x00")
		found := false
		for _, detail := range details {
			if detail.PackageRef == pkg && (detail.CaseRef == cas || strings.HasPrefix(detail.CaseRef, cas+"/")) {
				found = true
			}
		}
		if !found {
			return false
		}
	}
	return true
}

func shellProjectStage3SingleFailedSourceReusable(
	original *ProjectStageFact,
	sources []runtimecontract.RuntimeValidationDiagnosticSource,
	want map[string][]string,
	baseline toolchain.CommandResult,
	requireBehavior bool,
) bool {
	if original == nil || (original.ID != "reviewed-cwi-behavior" && original.ID != "reviewed-cwi-execution") || len(want) != 1 {
		return false
	}
	if !original.Started || !original.KnownFailure || original.ExitCode == 0 || original.TimedOut || original.CleanupFailed ||
		!original.TerminalComplete || !original.Stdout.Complete || !original.Stderr.Complete ||
		original.SourceBefore == "" || original.SourceBefore != original.SourceAfter {
		return false
	}
	if !baseline.ValidationSourcesUnchanged || baseline.WorkspaceProcessBehaviorError != nil {
		return false
	}
	if requireBehavior && len(baseline.WorkspaceBehaviorTargetRefs) == 0 {
		return false
	}
	var soleSourceRef string
	for ref := range want {
		soleSourceRef = ref
	}
	targetNativeCaseRef := ""
	for _, src := range sources {
		if src.SourceRef == soleSourceRef {
			if targetNativeCaseRef != "" {
				return false
			}
			targetNativeCaseRef = src.NativeCaseRef
		}
	}
	if targetNativeCaseRef == "" {
		return false
	}
	lastSlash := strings.LastIndex(targetNativeCaseRef, "/")
	if lastSlash <= 0 || lastSlash == len(targetNativeCaseRef)-1 {
		return false
	}
	targetPkg := targetNativeCaseRef[:lastSlash]
	seenTestEvent := false
	scanner := bufio.NewScanner(bytes.NewReader(original.Stdout.Raw))
	scanner.Buffer(make([]byte, 4096), toolchain.ProjectRawOutputMaxBytes+1)
	for scanner.Scan() {
		line := bytes.TrimSpace(scanner.Bytes())
		if len(line) == 0 {
			continue
		}
		var event GoTestJSONEvent
		if json.Unmarshal(line, &event) != nil {
			return false
		}
		if event.Package != "" && event.Package != targetPkg {
			return false
		}
		if event.Test == "" {
			continue
		}
		seenTestEvent = true
		root, _, _ := strings.Cut(event.Test, "/")
		if event.Package+"/"+root != targetNativeCaseRef {
			return false
		}
	}
	return scanner.Err() == nil && seenTestEvent
}

func (a *Adapter) runShellProjectMultiFailureDiagnostic(ctx context.Context, directory string, env []string, request toolchain.CommandRequest, original *ProjectStageFact, prefixCount int, baseline toolchain.CommandResult) ([]ProjectStageFact, []toolchain.StageSpec, *toolchain.CommandResult) {
	var stages []ProjectStageFact
	var specs []toolchain.StageSpec
	// The runner decoded this exact stage once. Preserve the failed native
	// facts independently of whether every source can acquire repair behavior.
	protocol := shellProjectMultiFailureDiagnosticProtocolRef
	if len(request.ValidationCheckAttestations) != 0 && request.ValidationCheckAttestations[0].ObservationProtocolRef != "" {
		protocol = request.ValidationCheckAttestations[0].ObservationProtocolRef
	}
	requireBehavior := shellProjectRequiresBehavior(protocol)
	if baseline.ValidationObservation != nil {
		observation := baseline.ValidationObservation.Clone()
		observation.ProofClass = ""
		observation.ObservationProtocolRef = protocol
		baseline.ValidationObservation = &observation
	}
	reject := func(unavailability runtimecontract.RuntimeValidationDiagnosticUnavailability, code, reason string, extraLocations ...runtimecontract.RuntimeValidationFailureLocation) ([]ProjectStageFact, []toolchain.StageSpec, *toolchain.CommandResult) {
		if ctx.Err() == context.DeadlineExceeded {
			unavailability = runtimecontract.ValidationDiagnosticDeadlineExceeded
			code, reason = "validation_failure_deadline_exceeded", "independent diagnostic could not complete within the original operation context: "+ctx.Err().Error()
		} else if ctx.Err() != nil {
			unavailability = runtimecontract.ValidationDiagnosticExecutionUnavailable
			code, reason = "validation_failure_execution_unavailable", "independent diagnostic was cancelled: "+ctx.Err().Error()
		}
		baseline.WorkspaceBehaviorTargetRefs = nil
		var allLocations []runtimecontract.RuntimeValidationFailureLocation
		if baseline.ValidationObservation != nil && len(baseline.ValidationObservation.CheckFailures) > 0 {
			allLocations = append(allLocations, shellValidationTestFailureLocations(baseline.ValidationObservation.CheckFailures)...)
		}
		if len(extraLocations) > 0 {
			allLocations = append(allLocations, extraLocations...)
		}
		recommendedTargetType := runtimecontract.ValidationEvidenceTargetValidationOutput
		if shellIsProtectedInputAssertionCapacityOverflow(unavailability, code, baseline, request, allLocations, ctx) {
			recommendedTargetType = runtimecontract.ValidationEvidenceTargetValidationInput
		}
		locations := finalizeShellValidationFailureLocations(allLocations)
		baseline.ValidationFailureDiagnostic = &runtimecontract.ValidationFailureDiagnostic{
			SchemaVersion: runtimecontract.ValidationFailureDiagnosticSchemaVersion,
			Class:         runtimecontract.ValidationDiagnosticOutputInconclusive, Unavailability: unavailability,
			OwnerCode: code, Reason: reason, RecommendedEvidenceTargetType: recommendedTargetType,
			Stage: original.ID, Operation: shellDiagnosticOperationKind(request), CommandKind: "go", ExitCode: original.ExitCode,
			FailureLocations: locations,
		}
		baseline.RuntimeDiagnostics.ValidationFailureDiagnostic = baseline.ValidationFailureDiagnostic
		return stages, specs, &baseline
	}
	if !shellProjectDiagnosticInputCurrent(directory, request) || ctx.Err() != nil {
		return reject(runtimecontract.ValidationDiagnosticInputChanged, "validation_failure_input_changed", "independent diagnostic requires the exact current sealed input subject")
	}
	sources := request.ValidationNativeSources
	if original.NativeSourceFailure != "" {
		kind := runtimecontract.ValidationDiagnosticSourcesUnavailable
		if original.NativeSourceFailure == "validation_native_source_raw_capacity_exceeded" {
			kind = runtimecontract.ValidationDiagnosticCapacityExceeded
		}
		return reject(kind, original.NativeSourceFailure, "owner-controlled native source acquisition failed; original known failure and raw output are preserved")
	}
	want, eligible := shellProjectMultiFailedCases(*original, sources)
	if !eligible {
		return reject(runtimecontract.ValidationDiagnosticSourcesUnavailable, "validation_failure_sources_unresolved", "complete failed native cases do not resolve uniquely against the sealed source inventory")
	}
	for ref := range want {
		original.FailedSourceRefs = append(original.FailedSourceRefs, ref)
	}
	slices.Sort(original.FailedSourceRefs)
	if len(want) > 5 || prefixCount+len(want) > runtimecontract.RuntimeValidationExecutionMaxStages {
		return reject(runtimecontract.ValidationDiagnosticCapacityExceeded, "validation_failure_sources_over_capacity", "failed source union exceeds the bounded independent diagnostic execution capacity")
	}
	if issue := baseline.ValidationFailureDetailIssue; issue != nil {
		return reject(issue.Unavailability(), issue.Code, issue.Reason, issue.OverflowLocations...)
	}
	if baseline.ValidationObservation == nil || baseline.ValidationObservation.ValidateFailureDetails() != nil || baseline.ValidationObservation.FailureDetailsTruncated {
		return reject(runtimecontract.ValidationDiagnosticAssertionsUnavailable, "validation_failure_assertions_unavailable", "native source-bound assertion bodies are missing, invalid, ambiguous or over capacity")
	}
	var coveragePackages string
	if requireBehavior {
		var err error
		coveragePackages, err = shellIsolatedCoveragePackages(directory, request.EffectiveValidationTargetRefs(), "")
		if err != nil {
			return reject(runtimecontract.ValidationDiagnosticSourcesUnavailable, "validation_failure_scope_unavailable", "independent coverage scope could not be compiled")
		}
	}
	type job struct {
		source runtimecontract.RuntimeValidationDiagnosticSource
		cases  []string
		result shellSourceDiagnosticResult
	}
	var jobs []job
	for _, source := range sources {
		cases, failed := want[source.SourceRef]
		if !failed {
			continue
		}
		if !shellProjectFailureDetailsComplete(cases, baseline.ValidationObservation.CheckFailures) || ctx.Err() != nil {
			return reject(runtimecontract.ValidationDiagnosticAssertionsUnavailable, "validation_failure_assertions_unavailable", "failed native cases lack complete exact source-bound assertions")
		}
		jobs = append(jobs, job{source: source, cases: cases})
	}
	// If the exact Stage 3 execution ran only this sole failing source cleanly
	// and already captured valid isolated behavior, reuse it directly instead
	// of copying the workspace and re-running the identical check under a tight deadline.
	if len(jobs) == 1 && shellProjectStage3SingleFailedSourceReusable(original, sources, want, baseline, requireBehavior) {
		soleSourceRef := jobs[0].source.SourceRef
		var behaviorTargets []string
		if requireBehavior && len(baseline.WorkspaceBehaviorTargetRefs) != 0 {
			behaviorTargets = canonicalShellBehaviorTargets(baseline.WorkspaceBehaviorTargetRefs)
		}
		original.DiagnosticSourceRef = soleSourceRef
		original.DiagnosticOriginStageID = original.ID
		original.DiagnosticIsolationRef = ""
		original.DiagnosticReproduction = runtimecontract.ValidationReproductionDirectOrigin
		original.BehaviorTargetRefs = slices.Clone(behaviorTargets)

		result := baseline
		result.Status, result.ExitCode = "failed", int64(original.ExitCode)
		result.ValidationObservation = baseline.ValidationObservation
		result.WorkspaceBehaviorTargetRefs = behaviorTargets
		return nil, nil, &result
	}
	// At most five independent sources. Each owns a complete bounded workspace,
	// environment, coverage and process lifetime. Join every job before receipt
	// publication; catalog order, not completion order, determines the result.
	if deadline, ok := ctx.Deadline(); ok {
		minRemaining := shellProjectDiagnosticMinRemainingBudget
		if request.TimeoutMillis > 0 {
			if half := time.Duration(request.TimeoutMillis) * time.Millisecond / 2; half < minRemaining {
				minRemaining = half
			}
		}
		if time.Until(deadline) < minRemaining {
			return reject(runtimecontract.ValidationDiagnosticDeadlineExceeded, "validation_failure_deadline_exceeded", "independent diagnostic skipped because remaining operation budget is below required threshold")
		}
	}
	var joined sync.WaitGroup
	for index := range jobs {
		joined.Add(1)
		go func(index int) {
			defer joined.Done()
			j := &jobs[index]
			j.result = a.runShellProjectFailureSourceIsolated(ctx, directory, env, request, *original, baseline, j.source, j.cases, coveragePackages, requireBehavior)
		}(index)
	}
	joined.Wait()
	result := baseline
	var first *shellSourceDiagnosticResult
	for index := range jobs {
		job := &jobs[index].result
		if job.stage != nil && job.stage.TimedOut {
			// Never attach an incomplete timed-out secondary diagnostic stage to
			// Conjunction.Stages; primary stage raw outputs remain complete.
			if job.code != "" && first == nil {
				first = job
			}
			continue
		}
		if job.stage != nil {
			stages = append(stages, *job.stage)
			specs = append(specs, *job.spec)
		}
		if job.code != "" && first == nil {
			first = job
		}
		result.WorkspaceBehaviorTargetRefs = append(result.WorkspaceBehaviorTargetRefs, job.targets...)
	}
	if first != nil {
		return reject(first.unavailability, first.code, first.reason, first.overflowLocations...)
	}
	if len(stages) != len(want) || !shellProjectDiagnosticInputCurrent(directory, request) || ctx.Err() != nil {
		return reject(runtimecontract.ValidationDiagnosticInputChanged, "validation_failure_input_changed", "independent source union or original input is no longer complete and current")
	}
	result.Status, result.ExitCode = "failed", int64(original.ExitCode)
	result.ValidationObservation = baseline.ValidationObservation
	if len(result.WorkspaceBehaviorTargetRefs) != 0 {
		result.WorkspaceBehaviorTargetRefs = canonicalShellBehaviorTargets(result.WorkspaceBehaviorTargetRefs)
	} else {
		result.WorkspaceBehaviorTargetRefs = nil
	}
	// Preserve the complete independently observed union. The common diagnostic
	// candidate boundary reports overflow explicitly; dropping it here would
	// hide a known capacity failure as missing attribution.
	return stages, specs, &result
}

// A source result is private to this operation; it is neither a scheduler nor
// another authority/receipt. Only a complete source union can authorize repair.
type shellSourceDiagnosticResult struct {
	stage             *ProjectStageFact
	spec              *toolchain.StageSpec
	targets           []string
	unavailability    runtimecontract.RuntimeValidationDiagnosticUnavailability
	code, reason      string
	overflowLocations []runtimecontract.RuntimeValidationFailureLocation
}

func (a *Adapter) runShellProjectFailureSourceIsolated(ctx context.Context, directory string, env []string, request toolchain.CommandRequest, original ProjectStageFact, baseline toolchain.CommandResult, source runtimecontract.RuntimeValidationDiagnosticSource, cases []string, coveragePackages string, requireBehavior bool) (result shellSourceDiagnosticResult) {
	fail := func(kind runtimecontract.RuntimeValidationDiagnosticUnavailability, code, reason string, extraLocations ...runtimecontract.RuntimeValidationFailureLocation) shellSourceDiagnosticResult {
		result.unavailability, result.code, result.reason = kind, code, reason
		result.overflowLocations = append([]runtimecontract.RuntimeValidationFailureLocation(nil), extraLocations...)
		result.targets = nil
		return result
	}
	scratch, err := os.MkdirTemp(request.ValidationScratchDirectory, "diagnostic-source-")
	if err != nil {
		return fail(runtimecontract.ValidationDiagnosticExecutionUnavailable, "validation_failure_execution_unavailable", "independent diagnostic copy could not be prepared")
	}
	defer func() {
		if err := os.RemoveAll(scratch); err != nil {
			result.unavailability = runtimecontract.ValidationDiagnosticExecutionUnavailable
			result.code = "validation_failure_cleanup_unavailable"
			result.reason = "independent diagnostic copy did not complete cleanup"
			result.targets = nil
			if result.stage != nil {
				result.stage.CleanupFailed = true
				result.stage.DiagnosticSourceRef = ""
				result.stage.BehaviorTargetRefs = nil
			}
		}
	}()
	for _, name := range []string{"workspace", "home", "tmp", "cache"} {
		if err := os.Mkdir(filepath.Join(scratch, name), 0700); err != nil {
			return fail(runtimecontract.ValidationDiagnosticExecutionUnavailable, "validation_failure_execution_unavailable", "independent diagnostic directories could not be prepared")
		}
	}
	copied := filepath.Join(scratch, "workspace")
	if _, err := a.Host.CopyManagedValidationWorkspace(directory, copied); err != nil {
		return fail(runtimecontract.ValidationDiagnosticExecutionUnavailable, "validation_failure_execution_unavailable", "complete independent workspace copy unavailable")
	}
	current, err := shellProjectSourceSetHash(copied)
	if err != nil || current != original.SourceAfter || !shellProjectDiagnosticInputCurrent(copied, request) || ctx.Err() != nil {
		return fail(runtimecontract.ValidationDiagnosticInputChanged, "validation_failure_input_changed", "independent diagnostic copy differs from the exact original source")
	}
	directory = copied
	request.ValidationScratchDirectory = scratch
	env = a.Host.ManagedValidationEnvironment(env, scratch)
	sources := request.ValidationNativeSources
	var (
		coveragePath string
		processPath  string
		args         []string
		stageEnv     []string
	)
	native := path.Base(source.NativeCaseRef)
	pkg := path.Dir(source.InputTargetRef)
	selector := "./" + pkg
	if pkg == "." {
		selector = "."
	}
	stage3Race := true
	if original.ID == "reviewed-cwi-behavior" || original.ID == "reviewed-cwi-execution" {
		stage3Race = !shellIsolatedPackageMeasuresLatencyDistribution(directory, pkg)
	}
	runWithRace := original.ID == "project-race" || ((original.ID == "reviewed-cwi-behavior" || original.ID == "reviewed-cwi-execution") && stage3Race)
	if requireBehavior {
		file, err := os.CreateTemp(request.ValidationScratchDirectory, "project-source-*.cover")
		if err != nil {
			return fail(runtimecontract.ValidationDiagnosticExecutionUnavailable, "validation_failure_execution_unavailable", "independent diagnostic scratch could not be created")
		}
		coveragePath = file.Name()
		if file.Close() != nil {
			return fail(runtimecontract.ValidationDiagnosticExecutionUnavailable, "validation_failure_execution_unavailable", "independent diagnostic scratch could not be closed")
		}
		processPath, err = prepareShellProcessBehavior(request, directory)
		if err != nil {
			return fail(runtimecontract.ValidationDiagnosticExecutionUnavailable, "validation_failure_execution_unavailable", "independent process observation could not be prepared")
		}
		coverMode := "atomic"
		if !runWithRace {
			coverMode = "count"
		}
		args = []string{"test", "-coverpkg=" + coveragePackages, "-covermode=" + coverMode, "-coverprofile=" + coveragePath, "-json", "-count=1", "-run", "^" + regexp.QuoteMeta(native) + "$", selector}
		if runWithRace {
			args = append(args[:1], append([]string{"-race"}, args[1:]...)...)
		}
		args = shellProcessBehaviorArgs(args, processPath)
		stageEnv = shellProcessBehaviorEnvironment(shellBehaviorEnvironment(env), processPath, args)
	} else {
		args = []string{"test", "-json", "-count=1", "-run", "^" + regexp.QuoteMeta(native) + "$", selector}
		if runWithRace {
			args = append(args[:1], append([]string{"-race"}, args[1:]...)...)
		}
		stageEnv = env
	}
	spec := toolchain.StageSpec{ID: "project-diagnostic-" + strings.TrimPrefix(source.SourceRef, "shell-project-source-"), Scope: "diagnostic-source:" + source.SourceRef, Args: args, JSON: true}
	spec.NativeSources = []runtimecontract.RuntimeValidationDiagnosticSource{source}
	result.spec = &spec
	stage, _ := runShellProjectStageWithBudget(ctx, directory, stageEnv, spec, request.ProjectRawBudget)
	if stage.Started {
		stage.DiagnosticOriginStageID = original.ID
		stage.DiagnosticIsolationRef = filepath.Base(request.ValidationScratchDirectory)
	}
	result.stage = &stage
	// A new complete run may pass or report different values. Preserve that
	// relation; neither outcome changes the original failure. Grounding still
	// requires all original cases to execute, exact sources and real behavior.
	if !shellDiagnosticSourceCasesComplete(stage, cases) || stage.SourceBefore != original.SourceAfter || ctx.Err() != nil {
		return fail(runtimecontract.ValidationDiagnosticReproductionUnavailable, "validation_failure_reproduction_unavailable", "independent observation did not complete every original case on unchanged sources")
	}
	output := toolchain.BaseOutput(request, "go", args, directory, "", "go")
	output.Status, output.ExitCode = "failed", int64(stage.ExitCode)
	output.Stdout, output.Stderr = string(stage.Stdout.Raw), string(stage.Stderr.Raw)
	output.StdoutTruncated, output.StderrTruncated = !stage.Stdout.Complete, !stage.Stderr.Complete
	output.OutputTruncated = output.StdoutTruncated || output.StderrTruncated
	attachShellValidationObservation(&output, "go", args, request.ValidationRecipeID, true)
	attachShellNativeExecutionFacts(&output, stage)
	attachShellValidationCheckFailures(&output, request)
	if issue := output.ValidationFailureDetailIssue; issue != nil {
		var extraLocations []runtimecontract.RuntimeValidationFailureLocation
		if output.ValidationObservation != nil && len(output.ValidationObservation.CheckFailures) > 0 {
			extraLocations = append(extraLocations, shellValidationTestFailureLocations(output.ValidationObservation.CheckFailures)...)
		}
		extraLocations = append(extraLocations, issue.OverflowLocations...)
		return fail(issue.Unavailability(), issue.Code, "independent source "+source.SourceRef+": "+issue.Reason, extraLocations...)
	}
	stage.DiagnosticReproduction = runtimecontract.ValidationReproductionAbsent
	if stage.ExitCode != 0 {
		got, complete := shellProjectMultiFailedCases(stage, sources)
		if !complete || len(got) != 1 || len(got[source.SourceRef]) == 0 {
			return fail(runtimecontract.ValidationDiagnosticReproductionUnavailable, "validation_failure_reproduction_unavailable", "independent failures do not resolve to the exact observed source")
		}
		var expected []runtimecontract.RuntimeValidationCheckFailure
		pkgRef := strings.TrimSuffix(source.NativeCaseRef, "/"+native)
		for _, detail := range baseline.ValidationObservation.CheckFailures {
			if detail.PackageRef == pkgRef && detail.CheckRef == native {
				expected = append(expected, detail)
			}
		}
		if output.ValidationObservation == nil || output.ValidationObservation.ValidateFailureDetails() != nil || output.ValidationObservation.FailureDetailsTruncated || !shellProjectFailureDetailsComplete(got[source.SourceRef], output.ValidationObservation.CheckFailures) {
			return fail(runtimecontract.ValidationDiagnosticAssertionsUnavailable, "validation_failure_assertions_unavailable", "independent source lacks complete actual assertion bodies")
		}
		stage.DiagnosticReproduction = runtimecontract.ValidationReproductionChanged
		if slices.Equal(got[source.SourceRef], cases) && shellSameFailureAssertions(expected, output.ValidationObservation.CheckFailures) {
			stage.DiagnosticReproduction = runtimecontract.ValidationReproductionExact
		}
	}
	result.stage = &stage
	if requireBehavior {
		output.WorkspaceProcessBehaviorTargetRefs, output.WorkspaceProcessBehaviorError = shellProcessBehaviorTargets(ctx, "go", directory, processPath, stageEnv, request.EffectiveValidationTargetRefs())
		_ = attachShellWorkspaceBehavior(&output, request, directory, coveragePath)
		after, sourceErr := shellProjectSourceSetHash(directory)
		if sourceErr != nil || after != original.SourceAfter || len(output.WorkspaceBehaviorTargetRefs) == 0 || output.WorkspaceProcessBehaviorError != nil || ctx.Err() != nil {
			return fail(runtimecontract.ValidationDiagnosticBehaviorUnobserved, "validation_failure_behavior_unobserved", "independent execution lacks complete unchanged-source implementation behavior")
		}
		stage.BehaviorTargetRefs = slices.Clone(output.WorkspaceBehaviorTargetRefs)
		result.targets = slices.Clone(output.WorkspaceBehaviorTargetRefs)
	} else {
		after, sourceErr := shellProjectSourceSetHash(directory)
		if sourceErr != nil || after != original.SourceAfter || ctx.Err() != nil {
			return fail(runtimecontract.ValidationDiagnosticExecutionUnavailable, "validation_failure_execution_unavailable", "independent execution lacks complete unchanged-source verification")
		}
		stage.BehaviorTargetRefs = nil
		result.targets = nil
	}
	stage.DiagnosticSourceRef = source.SourceRef
	return result
}

// The native runner already checked the whole JSON protocol. This additional
// source-specific join ensures a passing diagnostic actually executed every
// originally failed subcase, rather than skipping a branch or running no tests.
func shellDiagnosticSourceCasesComplete(stage ProjectStageFact, cases []string) bool {
	if !stage.Started || stage.TimedOut || stage.CleanupFailed || !stage.TerminalComplete || stage.NativeSourceFailure != "" || !shellProjectRawFactValid(stage.Stdout) || !shellProjectRawFactValid(stage.Stderr) || stage.Tests == 0 || stage.SourceBefore == "" || stage.SourceBefore != stage.SourceAfter {
		return false
	}
	_, _, _, terminal, failed, code := shellProjectJSONCompletion(stage.Stdout.Raw, true)
	if !terminal || (stage.ExitCode == 0 && (failed || code != "")) || (stage.ExitCode != 0 && (!failed || code != "validation_project_test_failed")) {
		return false
	}
	completed := map[string]bool{}
	scanner := bufio.NewScanner(bytes.NewReader(stage.Stdout.Raw))
	scanner.Buffer(make([]byte, 4096), toolchain.ProjectRawOutputMaxBytes+1)
	for scanner.Scan() {
		var event GoTestJSONEvent
		if json.Unmarshal(scanner.Bytes(), &event) != nil {
			return false
		}
		if event.Test != "" {
			if event.Action == "skip" {
				return false
			}
			if event.Action == "pass" || event.Action == "fail" {
				completed[event.Package+"\x00"+event.Test] = true
			}
		}
	}
	if scanner.Err() != nil {
		return false
	}
	for _, key := range cases {
		if !completed[key] {
			return false
		}
	}
	return len(cases) > 0
}

func shellIsProtectedInputAssertionCapacityOverflow(
	unavailability runtimecontract.RuntimeValidationDiagnosticUnavailability,
	code string,
	baseline toolchain.CommandResult,
	request toolchain.CommandRequest,
	locations []runtimecontract.RuntimeValidationFailureLocation,
	ctx context.Context,
) bool {
	if unavailability != runtimecontract.ValidationDiagnosticCapacityExceeded ||
		baseline.OutputTruncated || baseline.StdoutTruncated || baseline.StderrTruncated ||
		baseline.ValidationObservation == nil || !baseline.ValidationObservation.FailureDetailsTruncated ||
		baseline.ValidationFailureDetailIssue == nil || !baseline.ValidationFailureDetailIssue.Capacity ||
		baseline.ValidationFailureDetailIssue.OverflowUnattributed ||
		ctx.Err() != nil || len(locations) == 0 {
		return false
	}
	switch code {
	case "validation_failure_assertion_body_exceeded",
		"validation_failure_assertions_bytes_exceeded",
		"validation_failure_assertion_count_exceeded":
	default:
		return false
	}
	isolatedPkg, pkgErr := shellIsolatedValidationPackage(request.ValidationCheckAttestations)
	if pkgErr != nil || isolatedPkg == "" {
		return false
	}
	prefix := isolatedPkg + "/"
	for _, loc := range locations {
		ref := strings.TrimSpace(loc.TargetRef)
		if ref == "" || !strings.HasPrefix(ref, prefix) {
			return false
		}
	}
	for ref := range baseline.ValidationFailureDetailIssue.OverflowTargetRefs {
		trimmed := strings.TrimSpace(ref)
		if trimmed == "" || !strings.HasPrefix(trimmed, prefix) {
			return false
		}
	}
	return true
}
