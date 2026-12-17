package shell

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"time"

	modulecommon "github.com/muidea/workorch/internal/modules/blocks/shell/pkg/common"
	"github.com/muidea/workorch/internal/pkg/common"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

// 仅由 owner 内部的执行封套调用。前三阶段不使用当前 CWI 的
// coverage；最后阶段单独解析原生检查和行为，不能借全项目测试的 coverage 授予 credit。
func runShellProjectConjunction(ctx context.Context, directory string, env []string, request RuntimeCommandRequest) (RuntimeCommandResult, shellProjectConjunctionFact, error) {
	return runShellProjectConjunctionShared(ctx, directory, env, request, nil)
}

// Only the fresh multi-consumer owner transaction creates this value. It never
// survives the query, crosses an owner boundary or imports an earlier PASS.
type shellProjectSharedStages struct {
	Stages []shellProjectStageFact
	Specs  []shellProjectStageSpec
}

func runShellProjectConjunctionShared(ctx context.Context, directory string, env []string, request RuntimeCommandRequest, shared *shellProjectSharedStages) (RuntimeCommandResult, shellProjectConjunctionFact, error) {
	if request.projectRawBudget == nil {
		request.projectRawBudget = &shellProjectRawBudget{remaining: shellProjectExecutionRawMaxBytes}
	}
	output := shellBaseOutput(request, request.Command, request.Args, directory, "", "go")
	output.Status = "completed"
	protocol := shellProjectConjunctionProtocolRef
	projectSelected := len(request.ValidationCheckAttestations) != 0 && shellProjectObservationProtocol(request.ValidationCheckAttestations[0].ObservationProtocolRef)
	if projectSelected {
		protocol = request.ValidationCheckAttestations[0].ObservationProtocolRef
	}
	if projectSelected {
		output.ValidationObservation = &runtimecontract.RuntimeValidationObservation{RecipeID: request.ValidationRecipeID, ObservationProtocolRef: protocol}
	}
	output.TimeoutMillis = request.TimeoutMillis
	startedAt := time.Now()
	if ctx == nil {
		output.Status, output.FailureCode = "failed", "validation_project_deadline_invalid"
		result, err := finalizeShellResult(output, fmt.Errorf("复合验证缺少 operation context"))
		return result, sealShellProjectConjunction(nil, nil, nil), err
	}
	timeout, timeoutErr := shellCommandTimeout(request.TimeoutMillis, DefaultCommandTimeout)
	deadline, bounded := ctx.Deadline()
	if timeoutErr != nil || timeout > MaxCommandTimeout || !bounded || time.Until(deadline) > timeout || ctx.Err() != nil {
		output.Status, output.FailureCode = "failed", "validation_project_deadline_invalid"
		result, err := finalizeShellResult(output, fmt.Errorf("复合验证要求有效且不超过本次声明期限的单一 deadline"))
		return result, sealShellProjectConjunction(nil, nil, nil), err
	}
	output.TimeoutMillis = timeout.Milliseconds()
	pkg, err := shellIsolatedValidationPackage(request.ValidationCheckAttestations)
	if err != nil || pkg == "" || request.StateChanging || request.Command != "go" || !shellInputHasManagedValidation(request) || !shellRequiresEntrypointBehavior(request) {
		if err == nil {
			err = fmt.Errorf("复合验证要求 exact reviewed package 与 managed entrypoint observation")
		}
		output.Status, output.FailureCode = "failed", "validation_project_binding_invalid"
		result, err := finalizeShellResult(output, err)
		return result, sealShellProjectConjunction(nil, nil, nil), err
	}
	// 原生 selector 和当前输入必须仍由原 owner 合同完整验证；caller 不能以
	// instrumented argv 或 package 名称替代检查映射与当前 source membership。
	requireBehavior := shellProjectRequiresBehavior(protocol)
	multiFailure := shellProjectMultiFailureProtocol(protocol)
	stage3Race := !shellIsolatedPackageMeasuresLatencyDistribution(directory, pkg)
	var (
		behaviorArgs []string
		coveragePath string
		processPath  string
	)
	if requireBehavior {
		coverMode := "atomic"
		if !stage3Race {
			coverMode = "count"
		}
		behaviorArgs, coveragePath, err = prepareShellBehaviorObservationWithMode(request, request.Args, coverMode, directory)
		if err == nil {
			processPath, err = prepareShellProcessBehavior(request, directory)
		}
		if err == nil {
			behaviorArgs = shellProcessBehaviorArgs(behaviorArgs, processPath)
		}
	} else {
		_, err = validateShellExactNativeCheckArgs(request, request.Args, directory)
		if err == nil {
			behaviorArgs = append([]string(nil), request.Args...)
		}
	}
	if err != nil {
		output.Status, output.FailureCode = "failed", "validation_project_binding_invalid"
		result, err := finalizeShellResult(output, err)
		return result, sealShellProjectConjunctionWithProtocol(protocol, nil, nil, nil), err
	}
	effectiveTargets := request.effectiveValidationTargetRefs()
	specs, err := shellProjectExecutionStagesWithStage3Race(behaviorArgs, pkg, effectiveTargets, requireBehavior, stage3Race)
	if err != nil {
		output.Status, output.FailureCode = "failed", "validation_project_binding_invalid"
		result, err := finalizeShellResult(output, err)
		return result, sealShellProjectConjunctionWithProtocol(protocol, nil, nil, nil), err
	}
	var executionSourceRevision string
	if multiFailure {
		var code string
		executionSourceRevision, err = shellProjectSourceSetHash(directory)
		if err != nil {
			code = "validation_execution_sources_unavailable"
		} else {
			request.validationNativeSources, request.validationNativeInputs, code = shellProjectExecutionSources(directory, effectiveTargets, pkg)
			current, sourceErr := shellProjectSourceSetHash(directory)
			if code == "" && (sourceErr != nil || current != executionSourceRevision) {
				code = "validation_execution_sources_changed"
			}
		}
		if code != "" {
			output.Status, output.FailureCode = "failed", code
			result, err := finalizeShellResult(output, fmt.Errorf("execution source observation: %s", code))
			return result, sealShellProjectConjunction(nil, nil, nil), err
		}
		specs[3].Args = shellProjectFinalStageArgsWithSourcesForRace(behaviorArgs, pkg, request.validationNativeSources, stage3Race)
		client, clientErr := prepareShellNativeRunner(ctx, request.ValidationScratchDirectory, env)
		if clientErr != nil {
			return output, sealShellProjectConjunction(nil, nil, nil), clientErr
		}
		env = append(env, shellNativeRunnerEnv+"="+client)
		for index := range specs {
			if specs[index].JSON {
				specs[index].NativeSources = request.validationNativeSources
			}
		}
	}
	output.projectStageSpecs = specs
	var stages []shellProjectStageFact
	var executeErr error
	for index, spec := range specs {
		stageEnv := shellBehaviorEnvironment(env)
		if index == len(specs)-1 && requireBehavior && processPath != "" {
			stageEnv = shellProcessBehaviorEnvironment(stageEnv, processPath, behaviorArgs)
		}
		var stage shellProjectStageFact
		var stageErr error
		if shared != nil && index < 3 && index < len(shared.Stages) {
			stage = shared.Stages[index]
			current, err := shellProjectSourceSetHash(directory)
			if err != nil || current != stage.SourceAfter || !reflect.DeepEqual(shared.Specs[index], spec) || ctx.Err() != nil {
				stageErr = fmt.Errorf("shared project execution is no longer applicable to the original snapshot")
			}
		} else {
			stage, stageErr = runShellProjectStageWithBudget(ctx, directory, stageEnv, spec, request.projectRawBudget)
			if shared != nil && index < 3 && stageErr == nil {
				shared.Stages = append(shared.Stages, stage)
				shared.Specs = append(shared.Specs, spec)
			}
		}
		stages = append(stages, stage)
		if multiFailure && stage.SourceBefore != executionSourceRevision {
			stageErr = fmt.Errorf("execution source inventory differs from the actual operation snapshot")
			stage.FailureCode = "validation_execution_sources_changed"
			stages[len(stages)-1].FailureCode = "validation_execution_sources_changed"
		}
		output.Stdout, output.Stderr = string(stage.Stdout.Raw), string(stage.Stderr.Raw)
		output.ExitCode = int64(stage.ExitCode)
		output.StdoutBytes, output.StderrBytes = stage.Stdout.Bytes, stage.Stderr.Bytes
		output.StdoutTruncated, output.StderrTruncated = !stage.Stdout.Complete, !stage.Stderr.Complete
		output.OutputTruncated = output.StdoutTruncated || output.StderrTruncated
		stageOutput := output
		if spec.JSON {
			// 每阶段独立解析，前一阶段的失败或 quality 不能作为后一阶段前像。
			output.EvidenceQuality, output.EvidenceReason = "", ""
			output.ZeroWork, output.goTestJSONFacts = false, nil
			attachShellValidationObservation(&output, "go", spec.Args, request.ValidationRecipeID, true)
			attachShellNativeExecutionFacts(&output, stage)
			attachShellValidationCheckFailures(&output, request)
			stageOutput = output
			if projectSelected && index < len(specs)-1 {
				// 前三阶段的 PASS 不投影为当前 CWI 的 exact native proof。
				output.ValidationObservation = &runtimecontract.RuntimeValidationObservation{RecipeID: request.ValidationRecipeID, ObservationProtocolRef: protocol}
			}
		}
		if index == len(specs)-1 {
			stage3Obs := output.ValidationObservation
			if stage3Obs != nil && stages[len(stages)-1].NativeSourceFailure != "" && !output.assertionDetailsTruncated {
				cloned := stage3Obs.Clone()
				cloned.FailureDetailsTruncated = false
				stage3Obs = &cloned
			}
			stage3Violation := shellStage3InputContractViolationDiagnostic(request, stages[len(stages)-1], directory, stage3Obs)
			if stage3Violation == nil {
				if requireBehavior {
					output.workspaceProcessBehaviorTargetRefs, output.workspaceProcessBehaviorError = shellProcessBehaviorTargets(ctx, "go", directory, processPath, stageEnv, effectiveTargets)
				} else if output.ValidationObservation != nil {
					output.ValidationObservation.ObservationProtocolRef = protocol
				}
				// coverage 转换仍属于同一次 operation；其后的 source 和总期限也须
				// 复核，不能只验证最后一个 go test 的进程退出时刻。
				after, sourceErr := shellProjectSourceSetHash(directory)
				output.validationSourcesUnchanged = sourceErr == nil && stage.SourceBefore != "" && stage.SourceBefore == stage.SourceAfter && after == stage.SourceAfter
				if requireBehavior {
					if !output.validationSourcesUnchanged {
						output.workspaceProcessBehaviorTargetRefs = nil
						if output.workspaceProcessBehaviorError == nil {
							if sourceErr != nil {
								output.workspaceProcessBehaviorError = sourceErr
							} else {
								output.workspaceProcessBehaviorError = fmt.Errorf("复合验证执行或行为观察期间 source 身份发生变化")
							}
						}
					}
					if behaviorErr := attachShellWorkspaceBehavior(&output, request, directory, coveragePath); stageErr == nil && behaviorErr != nil {
						stageErr = behaviorErr
					}
				}
				for _, check := range request.ValidationCheckAttestations {
					for _, native := range check.NativeCheckRefs() {
						if output.ValidationObservation == nil || !runtimecontract.RuntimeValidationCheckPassed(*output.ValidationObservation, native) {
							if stageErr == nil {
								stageErr = fmt.Errorf("复合验证缺少 exact native check 的完整通过：%s", native)
							}
						}
					}
				}
				if stageErr == nil && (sourceErr != nil || after != stage.SourceAfter) {
					stageErr = fmt.Errorf("复合验证行为观察后 source 身份发生变化")
				}
			} else {
				output.EvidenceQuality = string(common.EvidenceQualityInvalid)
				stageFailureCode := stages[len(stages)-1].FailureCode
				output.FailureCode = stageFailureCode
				if stages[len(stages)-1].KnownFailure {
					output.FailureReason = stage3Violation.OwnerCode
				} else {
					output.FailureReason = stageFailureCode
				}
				output.Stage = spec.ID
				if output.ValidationObservation != nil {
					output.ValidationObservation.ObservationProtocolRef = protocol
					if stages[len(stages)-1].NativeSourceFailure != "" && !output.assertionDetailsTruncated {
						output.ValidationObservation.FailureDetailsTruncated = false
					}
				}
				output.ValidationFailureDiagnostic = stage3Violation
				output.RuntimeDiagnostics.ValidationFailureDiagnostic = stage3Violation
			}
			if stageErr == nil && ctx.Err() != nil {
				stageErr = ctx.Err()
			}
		}
		if stageErr != nil {
			if stages[len(stages)-1].FailureCode == "" {
				stages[len(stages)-1].FailureCode = "validation_project_behavior_incomplete"
			}
			executeErr = stageErr
			output.Status, output.Stage = "failed", spec.ID
			if stage.TimedOut || ctx.Err() == context.DeadlineExceeded {
				output.Status = "timeout"
			}
			output.FailureCode = stages[len(stages)-1].FailureCode
			if index < len(specs)-1 && stage.KnownFailure && !stage.TimedOut && !stage.CleanupFailed &&
				stage.Stdout.Complete && stage.Stderr.Complete && stage.SourceBefore != "" && stage.SourceBefore == stage.SourceAfter {
				// Project prerequisites need the same typed build/dependency facts
				// as exact checks. Preserve the original stage failure and raw bytes;
				// test attribution still requires independent behavior below.
				diagnostic := output
				diagnostic.Args, diagnostic.FailureCode = spec.Args, ""
				attachShellValidationFailureDiagnostic(&diagnostic, request, "go", stage.ExitCode, false, false, stageErr)
				if diagnostic.ValidationFailureDiagnostic != nil &&
					(diagnostic.ValidationFailureDiagnostic.Class == runtimecontract.ValidationDiagnosticBuildFailed ||
						diagnostic.ValidationFailureDiagnostic.Class == runtimecontract.ValidationDiagnosticDependencyMismatch ||
						(diagnostic.ValidationFailureDiagnostic.Class == runtimecontract.ValidationDiagnosticOutputInconclusive &&
							diagnostic.ValidationFailureDiagnostic.Unavailability == runtimecontract.ValidationDiagnosticCapacityExceeded)) {
					output.ValidationFailureDiagnostic = diagnostic.ValidationFailureDiagnostic
					output.RuntimeDiagnostics.ValidationFailureDiagnostic = diagnostic.ValidationFailureDiagnostic
					output.validationFailureTargetCandidatesInvalid = diagnostic.validationFailureTargetCandidatesInvalid
					output.protectedBuildInputTargetRefs = diagnostic.protectedBuildInputTargetRefs
					if diagnostic.ValidationFailureDiagnostic.OwnerCode == modulecommon.ValidationDiagnosticCodeInputCompileFailed &&
						len(diagnostic.protectedBuildInputTargetRefs) > 0 {
						stages[len(stages)-1].FailedBuildInputRefs = slices.Clone(diagnostic.protectedBuildInputTargetRefs)
					}
				}
			} else if index < len(specs)-1 && output.ValidationFailureDiagnostic == nil {
				if hygiene := shellDeliverableStageHygieneViolationDiagnostic(request, stages[len(stages)-1]); hygiene != nil {
					output.ValidationFailureDiagnostic = hygiene
					output.RuntimeDiagnostics.ValidationFailureDiagnostic = hygiene
				}
			}
			if index == len(specs)-1 && output.ValidationFailureDiagnostic == nil {
				// This stage uses only the exact reviewed checks. Preserve its
				// native failure (including missing behavior) for the existing
				// typed diagnostic routes; project-stage history stays unchanged.
				diagnostic := output
				diagnostic.Args, diagnostic.FailureCode = spec.Args, ""
				attachShellValidationFailureDiagnostic(&diagnostic, request, "go", stage.ExitCode, stage.TimedOut || errors.Is(ctx.Err(), context.DeadlineExceeded) || errors.Is(output.workspaceProcessBehaviorError, context.DeadlineExceeded), false, stageErr)
				output.ValidationFailureDiagnostic = diagnostic.ValidationFailureDiagnostic
				output.RuntimeDiagnostics.ValidationFailureDiagnostic = diagnostic.ValidationFailureDiagnostic
				output.protectedBuildInputTargetRefs = diagnostic.protectedBuildInputTargetRefs
				if diagnostic.ValidationFailureDiagnostic != nil &&
					diagnostic.ValidationFailureDiagnostic.OwnerCode == modulecommon.ValidationDiagnosticCodeInputCompileFailed &&
					len(diagnostic.protectedBuildInputTargetRefs) > 0 {
					stages[len(stages)-1].FailedBuildInputRefs = slices.Clone(diagnostic.protectedBuildInputTargetRefs)
				}
			}
			if output.ValidationFailureDiagnostic == nil && protocol == shellProjectFailureDiagnosticProtocolRef && (spec.ID == "project-test" || spec.ID == "project-race") {
				diagnosticEnv := shellProcessBehaviorEnvironment(shellBehaviorEnvironment(env), processPath, behaviorArgs)
				diagnosticStage, diagnostic := runShellProjectFailureDiagnostic(ctx, directory, diagnosticEnv, request, stage, specs[3], coveragePath, processPath)
				if diagnosticStage.ID != "" {
					stages = append(stages, diagnosticStage)
				}
				if diagnostic != nil {
					// Original stage/raw/exit stay intact. Only a bounded independently
					// reproduced diagnostic may supply implementation candidates.
					output.ValidationObservation = diagnostic.ValidationObservation
					output.workspaceBehaviorTargetRefs = diagnostic.workspaceBehaviorTargetRefs
					diagnostic.FailureCode = ""
					attachShellValidationFailureDiagnostic(diagnostic, request, "go", diagnosticStage.ExitCode, false, false, stageErr)
					output.ValidationFailureDiagnostic = diagnostic.ValidationFailureDiagnostic
					output.RuntimeDiagnostics.ValidationFailureDiagnostic = diagnostic.ValidationFailureDiagnostic
				}
			}
			// The same source-bound failure transaction applies to the exact
			// behavior stage too. Its instrumentation can expose a new failure
			// after both whole-project stages passed; unscoped final-stage
			// coverage must not bypass the complete failed-source union.
			if multiFailure && spec.JSON && stage.KnownFailure && (output.ValidationFailureDiagnostic == nil || output.ValidationFailureDiagnostic.Class == runtimecontract.ValidationDiagnosticTestFailed) {
				if index == len(specs)-1 {
					stageOutput.workspaceBehaviorTargetRefs = output.workspaceBehaviorTargetRefs
					stageOutput.workspaceProcessBehaviorTargetRefs = output.workspaceProcessBehaviorTargetRefs
					stageOutput.workspaceProcessBehaviorError = output.workspaceProcessBehaviorError
					stageOutput.validationSourcesUnchanged = output.validationSourcesUnchanged
				}
				diagnosticStages, diagnosticSpecs, diagnostic := runShellProjectMultiFailureDiagnostic(ctx, directory, env, request, &stage, len(stages), stageOutput)
				stages[len(stages)-1].FailedSourceRefs = stage.FailedSourceRefs
				stages[len(stages)-1].DiagnosticSourceRef = stage.DiagnosticSourceRef
				stages[len(stages)-1].DiagnosticOriginStageID = stage.DiagnosticOriginStageID
				stages[len(stages)-1].DiagnosticIsolationRef = stage.DiagnosticIsolationRef
				stages[len(stages)-1].DiagnosticReproduction = stage.DiagnosticReproduction
				stages[len(stages)-1].BehaviorTargetRefs = stage.BehaviorTargetRefs
				stages = append(stages, diagnosticStages...)
				output.projectDiagnosticStageSpecs = diagnosticSpecs
				if diagnostic != nil {
					output.ValidationObservation = diagnostic.ValidationObservation
					output.workspaceBehaviorTargetRefs = diagnostic.workspaceBehaviorTargetRefs
					if diagnostic.ValidationFailureDiagnostic == nil {
						diagnostic.Args, diagnostic.FailureCode = spec.Args, ""
						diagnostic.Stage = spec.ID
						attachShellValidationFailureDiagnostic(diagnostic, request, "go", stage.ExitCode, false, false, stageErr)
					}
					output.ValidationFailureDiagnostic = diagnostic.ValidationFailureDiagnostic
					output.RuntimeDiagnostics.ValidationFailureDiagnostic = diagnostic.ValidationFailureDiagnostic
				}
			}
			break
		}
	}
	var behavior []string
	if requireBehavior {
		behavior = output.workspaceBehaviorTargetRefs
	}
	if multiFailure {
		// Partial attribution is still historical fact. A later unobserved source
		// cannot erase earlier independently observed behavior, and that union
		// never supplies repair authority unless every failed source completed.
		var attributed []string
		hasSources := false
		for _, stage := range stages {
			if stage.DiagnosticSourceRef != "" {
				hasSources = true
				attributed = append(attributed, stage.BehaviorTargetRefs...)
			}
		}
		if hasSources && len(attributed) != 0 {
			behavior = canonicalShellBehaviorTargets(attributed)
		}
	}
	fact := sealShellProjectConjunctionWithProtocol(protocol, stages, specs, behavior)
	if multiFailure {
		fact.NativeSources = request.validationNativeSources
		var reviewed []runtimecontract.RuntimeValidationInputReviewFile
		if request.validationProofBinding.InputReview != nil {
			reviewed = request.validationProofBinding.InputReview.Files
		}
		fact.FailedSourceInputs, fact.SourceInputFailure = shellProjectFailedSourceInputs(directory, fact.NativeSources, stages, reviewed)
		if len(stages) != 0 && stages[0].SourceBefore != executionSourceRevision {
			fact.FailedSourceInputs, fact.SourceInputFailure = nil, "validation_execution_sources_changed"
		}
	}
	fact.CommitmentHash = shellProjectConjunctionCommitmentHash(fact)
	if executeErr == nil && !fact.Complete {
		executeErr = fmt.Errorf("复合验证未完成：%s", fact.FailureCode)
		output.Status, output.FailureCode = "failed", fact.FailureCode
	}
	if executeErr != nil {
		// 即使前一阶段产生了 PASS，也不能把未完成合取投影成当前 CWI 的通过。
		output.EvidenceQuality = string(common.EvidenceQualityInvalid)
		if output.ValidationObservation != nil {
			output.ValidationObservation.ProofClass = ""
			for _, check := range request.ValidationCheckAttestations {
				output.ValidationObservation.IncompleteChecks = append(output.ValidationObservation.IncompleteChecks, check.NativeCheckRefs()...)
			}
		}
	} else {
		output.EvidenceQuality = string(common.EvidenceQualityValid)
	}
	output.DurationMillis = time.Since(startedAt).Milliseconds()
	result, err := finalizeShellResult(output, executeErr)
	return result, fact, err
}
