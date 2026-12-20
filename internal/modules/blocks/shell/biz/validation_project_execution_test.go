package shell

import (
	"context"
	"errors"
	"fmt"
	"github.com/muidea/workorch/internal/modules/blocks/shell/biz/toolchain"
	"github.com/muidea/workorch/internal/modules/blocks/shell/biz/toolchain/golang"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	modulecommon "github.com/muidea/workorch/internal/modules/blocks/shell/pkg/common"
	shellevents "github.com/muidea/workorch/internal/modules/blocks/shell/pkg/events"
	"github.com/muidea/workorch/internal/pkg/common"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

func projectExecutionFixture(t *testing.T, failed bool, adapters ...string) (toolchain.CommandRequest, runtimecontract.RuntimeOperationExecutionContext) {
	t.Helper()
	root, internal := t.TempDir(), t.TempDir()
	recipe := isolatedInputRecipe()
	recipe.AdapterRef = modulecommon.ValidationRecipeAdapterProjectConjunction
	recipe.InputReviewProtocolRef = runtimecontract.RuntimeValidationInputReviewProtocol
	if len(adapters) != 0 {
		recipe.AdapterRef = adapters[0]
		recipe.InputReviewProtocolRef = runtimecontract.RuntimeValidationInputReviewProtocol
		if recipe.AdapterRef == modulecommon.ValidationRecipeAdapterProjectMultiFailureDiagnostic {
			recipe.InputReviewProtocolRef = runtimecontract.RuntimeValidationInputReviewProtocol
		}
	}
	requirement := shellValidationProofRequirementForTest(t, recipe.ID, "execution-cwi")
	checks, ok := shellValidationCheckAttestations(recipe, requirement)
	if !ok {
		t.Fatal("缺少 exact mapping")
	}
	target := shellValidationNativeCheckTargetRef(requirement, checks...)
	files := map[string]string{
		"go.mod":            "module fixture\ngo 1.26\n",
		"delivery/value.go": "package delivery\nfunc Value() int {return 4}\n",
		target:              fmt.Sprintf("package checks\nimport (\"testing\"; delivery \"fixture/delivery\")\nfunc %s(t *testing.T){if delivery.Value()!=4{t.Fatal(\"wrong\")}}\n", checks[0].NativeCheckRef),
	}
	if failed {
		files["delivery/old_test.go"] = "package delivery\nimport \"testing\"\nfunc TestOld(t *testing.T){t.Fatal(\"原已知失败\")}\n"
	}
	var refs []string
	for ref, body := range files {
		writeNativeStructureSource(t, root, ref, body)
		refs = append(refs, ref)
	}
	request := toolchain.CommandRequest{WorkspaceID: "ws", RunID: "run", StepID: "dispatch/op", WorkspaceDeliverableDirectory: root, WorkspaceInternalDirectory: internal,
		ValidationRecipeID: recipe.ID, Command: recipe.Command, Args: recipe.Args, TimeoutMillis: 60000, TargetRefs: []string{target}, ValidationScopeTargetRefs: refs, ValidationCheckAttestations: checks,
		ManagedValidation: runtimecontract.RuntimeManagedValidation{RuntimeManaged: true, Kind: runtimecontract.RuntimeBlockKindManagedValidationSession}}
	if err := instrumentManagedValidationNativeChecks(&request); err != nil {
		t.Fatal(err)
	}
	execution := runtimecontract.RuntimeOperationExecutionContext{WorkspaceID: request.WorkspaceID, RunID: request.RunID, DispatchID: "dispatch", OperationID: "op", WorkspaceDeliverableDirectory: root, WorkspaceInternalDirectory: internal,
		Execution: runtimecontract.RuntimeOperationExecutionEnvelope{ExecutionKey: runtimecontract.StableRuntimeOperationExecutionKey(request.WorkspaceID, request.RunID, "dispatch", "op"), Fence: 1, OperationHash: "private-fixture-hash", AuthorityHash: "private-fixture-authority", ExpectedEffectScope: runtimecontract.RuntimeEffectEphemeralSession, IdempotencyClass: runtimecontract.RuntimeOperationIdempotencyAtMostOnce}}
	return request, execution
}

func TestProjectCompletionRequiresNativeObservationAfterRealExecution(t *testing.T) {
	request, execution := projectExecutionFixture(t, false)
	completed, err := NewRuntimeAdapter().executeShellProjectConjunction(context.Background(), request, execution)
	if err != nil || completed.Result.ValidationObservation == nil || !completed.Conjunction.Complete {
		t.Fatalf("real project execution did not complete: %v", err)
	}
	for _, scenario := range []string{"missing", "recipe", "protocol", "native", "failed-check", "tag", "truncated", "zero-work"} {
		t.Run(scenario, func(t *testing.T) {
			changed := completed
			conjunction := completed.Conjunction.Clone()
			observation := completed.Result.ValidationObservation.Clone()
			observation.ProofClass = ""
			changed.Conjunction, changed.Result.ValidationObservation = &conjunction, &observation
			switch scenario {
			case "missing":
				changed.Result.ValidationObservation = nil
			case "recipe":
				observation.RecipeID = ""
			case "protocol":
				observation.ObservationProtocolRef = shellGoTestObservationProtocolRef
			case "native":
				observation.PassedChecks = nil
			case "failed-check":
				observation.FailedChecks = append([]string(nil), observation.ExecutedChecks...)
			case "tag":
				changed.Result.EvidenceTags = nil
			case "truncated":
				changed.Result.OutputTruncated = true
			case "zero-work":
				changed.Result.ZeroWork = true
			}
			if err := finishShellProjectExecution(&changed, nil, nil, nil); err == nil || changed.Conjunction.Complete || changed.Result.Evidence.Quality == common.EvidenceQualityValid || changed.Result.ValidationObservation != nil && changed.Result.ValidationObservation.ProofClass != "" {
				t.Fatal("incomplete native observation acquired behavioral proof")
			}
		})
	}
	if !completed.Conjunction.Complete || completed.Result.ValidationObservation.ProofClass != runtimecontract.RuntimeValidationProofBehavioral {
		t.Fatal("rejection changed original accepted history")
	}
}

func TestProjectBehaviorDiagnosticRequiresOriginalStorageCleanupAndDeadline(t *testing.T) {
	request, execution := projectExecutionFixture(t, false)
	native := request.ValidationCheckAttestations[0].NativeCheckRef
	writeNativeStructureSource(t, request.WorkspaceDeliverableDirectory, request.TargetRefs[0], "package checks\nimport \"testing\"\nfunc "+native+"(t *testing.T){if 2+2!=4{t.Fatal(\"wrong\")}}\n")
	failed, originalErr := NewRuntimeAdapter().executeShellProjectConjunction(context.Background(), request, execution)
	diagnostic := failed.Result.ValidationFailureDiagnostic
	if originalErr == nil || diagnostic == nil || diagnostic.OwnerCode != "validation_workspace_behavior_unobserved" || diagnostic.InputAddition.TargetRef == "" || failed.Conjunction == nil || failed.Conjunction.Complete || len(failed.Conjunction.Stages) != 4 || failed.Result.Evidence.Validation.ProofClass != "" {
		t.Fatalf("real reviewed behavior omission lost its exact typed diagnostic: %v / %+v", originalErr, diagnostic)
	}
	for _, scenario := range []string{"cleanup", "deadline", "raw-gap"} {
		t.Run(scenario, func(t *testing.T) {
			changed := failed
			conjunction := failed.Conjunction.Clone()
			observation := failed.Result.ValidationObservation.Clone()
			changed.Conjunction, changed.Result.ValidationObservation = &conjunction, &observation
			changed.Raw = append([]toolchain.ProjectStageRawReferences(nil), failed.Raw...)
			var cleanupErr, contextErr error
			switch scenario {
			case "cleanup":
				cleanupErr = errors.New("cleanup failed after actual execution")
			case "deadline":
				contextErr = context.DeadlineExceeded
			case "raw-gap":
				changed.Raw[len(changed.Raw)-1].Stderr = ""
			}
			if err := finishShellProjectExecution(&changed, originalErr, cleanupErr, contextErr); !errors.Is(err, originalErr) || changed.Result.ValidationFailureDiagnostic != nil || changed.Result.RuntimeDiagnostics.ValidationFailureDiagnostic != nil || changed.Result.Evidence.Validation.ProofClass != "" || changed.Conjunction.Complete {
				t.Fatal("incomplete original storage/cleanup/deadline obtained input-addition authority or changed the known failure")
			}
		})
	}
	if failed.Result.ValidationFailureDiagnostic != diagnostic {
		t.Fatal("rejection changed original diagnostic history")
	}
}

func TestProjectDiagnosticPublicationFailureKeepsActualSourceHistory(t *testing.T) {
	for _, scenario := range []string{"storage", "deadline"} {
		t.Run(scenario, func(t *testing.T) {
			request, execution := projectExecutionFixture(t, false, modulecommon.ValidationRecipeAdapterProjectMultiFailureDiagnostic)
			recipe := isolatedInputRecipe()
			recipe.AdapterRef = modulecommon.ValidationRecipeAdapterProjectMultiFailureDiagnostic
			recipe.InputReviewProtocolRef = runtimecontract.RuntimeValidationInputReviewProtocol
			request.ValidationRecipes = []runtimecontract.RuntimeValidationRecipe{recipe}
			target := request.TargetRefs[0]
			body, err := os.ReadFile(filepath.Join(request.WorkspaceDeliverableDirectory, target))
			if err != nil {
				t.Fatal(err)
			}
			updatedTarget := strings.Replace(string(body), `t.Fatal("wrong")`, `t.Fatal("WORKORCH_ASSERTION_V1 code=value_mismatch expected=4 actual=3")`, 1) + "\nfunc TestSiblingDiagnosticScope(t *testing.T) {}\n"
			writeNativeStructureSource(t, request.WorkspaceDeliverableDirectory, target, updatedTarget)
			writeNativeStructureSource(t, request.WorkspaceDeliverableDirectory, "delivery/value.go", "package delivery\nfunc Value() int{return 3}\n")
			requirement := shellValidationProofRequirementForTest(t, recipe.ID, "execution-cwi")
			binding, err := runtimecontract.RuntimeValidationProofRequirementBindingForRecipe(requirement, recipe.ID, request.ValidationCheckAttestations...)
			if err != nil {
				t.Fatal(err)
			}
			binding.InputReview, _ = shellInputReview(request.WorkspaceDeliverableDirectory, request.ValidationScopeTargetRefs, binding)
			if binding.InputReview == nil {
				t.Fatal("exact source input was not published")
			}
			request.ValidationProofBinding = binding
			directory, err := prepareManagedValidationSandbox(&request, request.WorkspaceDeliverableDirectory)
			if err != nil {
				t.Fatal(err)
			}
			defer func() {
				output := shellBaseOutput(request, "go", request.Args, directory, "", "go")
				attachManagedValidationResources(&output, request, 0, time.Now(), time.Now(), "released")
			}()
			ctx, cancel := context.WithTimeout(context.Background(), DefaultCommandTimeout)
			defer cancel()
			output, fact, known := runShellProjectConjunction(ctx, directory, managedValidationEnvironment(NewRuntimeAdapter().filteredEnv(), request.ValidationScratchDirectory), request)
			if known == nil || output.ValidationFailureDiagnostic == nil || len(fact.Stages) != 5 || fact.Stages[4].DiagnosticSourceRef == "" {
				t.Fatal("fixture did not produce real original failure and independent attribution", known)
			}
			conjunction, err := shellProjectConjunctionObservation(fact, output.ProjectStageSpecs, output.ProjectDiagnosticStageSpecs...)
			if err != nil {
				t.Fatal(err)
			}
			store, err := openShellProjectRawStore(request.WorkspaceInternalDirectory)
			if err != nil {
				t.Fatal(err)
			}
			defer store.Close()
			links := 0
			link := store.linkFile
			publication := errors.New("actual diagnostic stream publication failed")
			store.linkFile = func(root *os.Root, old, new string) error {
				links++
				if links == 2*len(fact.Stages) { // diagnostic stderr, after its real stdout was published
					if scenario == "deadline" {
						cancel()
					}
					return publication
				}
				return link(root, old, new)
			}
			result := toolchain.ProjectExecutionResult{Result: output, Conjunction: &conjunction, StartedAt: time.Now(), FinishedAt: time.Now()}
			scope := toolchain.RawScope{WorkspaceID: request.WorkspaceID, RunID: request.RunID, ExecutionKey: execution.Execution.ExecutionKey}
			if err := persistShellProjectStageRaw(ctx, store, scope, fact, &result); !errors.Is(err, publication) {
				t.Fatal("real storage failure was hidden", err)
			}
			if err := finishShellProjectExecution(&result, known, nil, ctx.Err()); !errors.Is(err, known) {
				t.Fatal("known project failure was replaced", err)
			}
			if result.Conjunction.Validate() != nil || result.Result.ValidationFailureDiagnostic != nil || result.Result.RuntimeDiagnostics.ValidationFailureDiagnostic != nil || result.Result.Evidence.Quality == common.EvidenceQualityValid || result.Conjunction.Complete {
				t.Fatal("publication failure lost historical shape or granted authority")
			}
			stage := result.Conjunction.Stages[4]
			if stage.DiagnosticSourceRef != fact.Stages[4].DiagnosticSourceRef || !reflect.DeepEqual(stage.BehaviorTargetRefs, fact.Stages[4].BehaviorTargetRefs) || stage.Stderr.Storage.OmittedReason == "" || stage.Stdout.Storage.Reference == "" {
				t.Fatal("real source attribution or explicit publication omission was erased")
			}
			scope.StageID, scope.Stream = stage.Identity.ID, "stdout"
			raw, err := store.Read(context.Background(), scope, stage.Stdout.Storage.Reference)
			if err != nil || !reflect.DeepEqual(raw, fact.Stages[4].Stdout) {
				t.Fatal("published source output no longer contains its complete original bytes", err)
			}
			observation := result.Result.Evidence.Validation
			if err := runtimecontract.ValidateRuntimeValidationDiagnosticFailureObservation(observation, binding, request.ValidationScopeTargetRefs, nil, nil); err != nil {
				t.Fatal("rejected receipt cannot preserve actual diagnostic history", err)
			}
			failure := runtimecontract.RuntimeValidationFailureObservation{CandidateTargetRefs: result.Conjunction.BehaviorTargetRefs}
			if runtimecontract.ValidateRuntimeValidationDiagnosticFailureObservation(observation, binding, request.ValidationScopeTargetRefs, &failure, nil) == nil {
				t.Fatal("missing original stream acquired repair authority")
			}
		})
	}
}

// 真实执行封套与 fresh-store 读取，不代替公开 seal/receipt 或 fresh-process 验收。
func TestProjectExecutionEnvelopePreservesFactsRawScopeAndCleanup(t *testing.T) {
	for _, failed := range []bool{false, true} {
		t.Run(fmt.Sprintf("known_failure=%t", failed), func(t *testing.T) {
			request, execution := projectExecutionFixture(t, failed)
			result, err := NewRuntimeAdapter().executeShellProjectConjunction(context.Background(), request, execution)
			if failed {
				if err == nil || result.Conjunction == nil || result.Conjunction.Complete || len(result.Conjunction.Stages) != 2 || !result.Conjunction.Stages[1].KnownFailure || result.Conjunction.Stages[1].ExitCode == 0 || result.Result.ExitCode == 0 {
					t.Fatalf("原已知失败丢失：%+v err=%v", result, err)
				}
			} else if err != nil || result.Conjunction == nil || !result.Conjunction.Complete || len(result.Conjunction.Stages) != 4 || result.Result.Evidence.Quality != common.EvidenceQualityValid {
				t.Fatalf("真实完整封套失败：%+v err=%v", result, err)
			}
			if result.Result.ValidationObservation == nil || failed && result.Result.ValidationObservation.ProofClass != "" || !failed && result.Result.ValidationObservation.ProofClass != runtimecontract.RuntimeValidationProofBehavioral {
				t.Fatal("owner completion did not distinguish accepted behavioral proof from rejected history")
			}
			if result.Conjunction.Validate() != nil || !result.Result.ManagedValidation.ResourcesReleased || len(result.Raw) != len(result.Conjunction.Stages) || result.FinishedAt.After(result.Deadline) || result.Deadline.After(result.StartedAt.Add(DefaultCommandTimeout)) {
				t.Fatal("合取事实、清理或原 deadline 不成立")
			}
			for _, resource := range result.Result.ValidationResources {
				if resource.Status != "released" || resource.Kind != "scratch_dir" {
					t.Fatalf("scratch 资源未释放：%+v", resource)
				}
				if _, err := os.Stat(resource.Path); !errors.Is(err, os.ErrNotExist) {
					t.Fatal("scratch 仅报告清理而实际尚存")
				}
			}
			store, err := openShellProjectRawStore(request.WorkspaceInternalDirectory)
			if err != nil {
				t.Fatal(err)
			}
			defer store.Close()
			for index, refs := range result.Raw {
				for stream, ref := range map[string]string{"stdout": refs.Stdout, "stderr": refs.Stderr} {
					scope := toolchain.RawScope{WorkspaceID: request.WorkspaceID, RunID: request.RunID, ExecutionKey: execution.Execution.ExecutionKey, StageID: refs.StageID, Stream: stream}
					raw, err := store.Read(context.Background(), scope, ref)
					identity := result.Conjunction.Stages[index].Stdout
					if stream == "stderr" {
						identity = result.Conjunction.Stages[index].Stderr
					}
					if identity.Storage == nil || identity.Storage.Reference != ref || identity.Storage.OmittedReason != "" {
						t.Fatal("持久执行事实未绑定原 owner raw 引用")
					}
					identity.Storage = nil
					if err != nil || shellProjectOutputIdentity(raw) != identity {
						t.Fatalf("原执行输出身份丢失：%v", err)
					}
					scope.ExecutionKey = runtimecontract.StableRuntimeOperationExecutionKey(request.WorkspaceID, request.RunID, "other", "op")
					if _, err := store.Read(context.Background(), scope, ref); err == nil {
						t.Fatal("原文引用跨 execution 读取")
					}
				}
			}
			if len(result.Result.ValidationCopiedInputs) == 0 {
				t.Fatal("执行封套丢失实际 copied input dependencies")
			}
			if _, err := os.Stat(filepath.Join(request.WorkspaceDeliverableDirectory, "delivery/value.go")); err != nil {
				t.Fatal("清理删除了权威 workspace")
			}
		})
	}
}

func TestProjectExecutionEnvelopeKeepsEarlierParentDeadlineAndExplicitRawOmission(t *testing.T) {
	request, execution := projectExecutionFixture(t, false)
	deadline := time.Now().Add(100 * time.Millisecond)
	ctx, cancel := context.WithDeadline(context.Background(), deadline)
	defer cancel()
	result, err := NewRuntimeAdapter().executeShellProjectConjunction(ctx, request, execution)
	if err == nil || !result.Deadline.Equal(deadline) || result.Conjunction != nil && result.Conjunction.Complete || result.Result.Evidence.Quality == common.EvidenceQualityValid {
		t.Fatal("较早 parent deadline 被重置或超期完成 proof")
	}
	for _, refs := range result.Raw {
		if (refs.Stdout == "" || refs.Stderr == "") && refs.OmittedReason == "" {
			t.Fatal("期限内未保存原文却未显式报告 omission")
		}
	}
	for _, resource := range result.Result.ValidationResources {
		if resource.Status != "released" {
			t.Fatal("取消后未真实清理 scratch")
		}
		if _, err := os.Stat(resource.Path); !errors.Is(err, os.ErrNotExist) {
			t.Fatal("取消后 scratch 仍存在")
		}
	}
}

func TestProjectExecutionEnvelopeRejectsInvalidScopeAndBudgetBeforeScratch(t *testing.T) {
	request, execution := projectExecutionFixture(t, false)
	for _, scenario := range []string{"workspace", "run", "execution", "directory", "internal", "effect", "scratch", "timeout", "cancelled"} {
		t.Run(scenario, func(t *testing.T) {
			changed, scope := request, execution
			ctx := context.Background()
			switch scenario {
			case "workspace":
				changed.WorkspaceID = "other"
			case "run":
				changed.RunID = "other"
			case "execution":
				scope.Execution.ExecutionKey = "other"
			case "directory":
				changed.WorkspaceDeliverableDirectory = t.TempDir()
			case "internal":
				changed.WorkspaceInternalDirectory = t.TempDir()
			case "effect":
				scope.Execution.ExpectedEffectScope = runtimecontract.RuntimeEffectWorkspaceDurable
			case "scratch":
				changed.ValidationScratchDirectory = t.TempDir()
			case "timeout":
				changed.TimeoutMillis = MaxCommandTimeout.Milliseconds() + 1
			case "cancelled":
				cancelled, cancel := context.WithCancel(ctx)
				cancel()
				ctx = cancelled
			}
			result, err := NewRuntimeAdapter().executeShellProjectConjunction(ctx, changed, scope)
			if err == nil || result.Conjunction != nil || len(result.Raw) != 0 || len(result.Result.ValidationResources) != 0 {
				t.Fatal("非法 scope/budget 仍进入实际执行")
			}
		})
	}
}

func TestProjectExecutionCompletionKeepsKnownFailureAndRejectsCleanupDeadlineOrRawGap(t *testing.T) {
	for _, scenario := range []string{"cleanup", "deadline", "raw-gap", "known-failure"} {
		t.Run(scenario, func(t *testing.T) {
			known := errors.New("原已知进程失败")
			cleanup := errors.New("真实清理失败")
			started := time.Now().UTC()
			source, err := shellProjectSourceSetHash(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			specs := shellProjectFixedStages([]string{"test", "-json", "-count=1", "./exact"}, "exact")
			var stages []golang.ProjectStageFact
			var refs []toolchain.ProjectStageRawReferences
			for index, spec := range specs {
				at := started.Add(time.Duration(index) * time.Millisecond)
				stages = append(stages, golang.ProjectStageFact{ID: spec.ID, Scope: spec.Scope, Argv: append([]string{"go"}, spec.Args...), Started: true, StartedAt: at.Format(time.RFC3339Nano), FinishedAt: at.Format(time.RFC3339Nano), Stdout: golang.F_shellProjectRawBufferFact(newShellProjectRawBuffer()), Stderr: golang.F_shellProjectRawBufferFact(newShellProjectRawBuffer()), SourceBefore: source, SourceAfter: source, TerminalComplete: true, Tests: 1, PassedTests: 1})
				refs = append(refs, toolchain.ProjectStageRawReferences{StageID: spec.ID, Stdout: source, Stderr: source})
			}
			conjunction, err := shellProjectConjunctionObservation(sealShellProjectConjunction(stages, specs, []string{"delivery.go"}), specs)
			if err != nil || !conjunction.Complete {
				t.Fatal("反例前像不是完整有效合取")
			}
			result := toolchain.ProjectExecutionResult{StartedAt: started, FinishedAt: time.Now(), Conjunction: &conjunction, Raw: refs,
				Result: toolchain.CommandResult{Status: "completed", ExitCode: 0, EvidenceQuality: string(common.EvidenceQualityValid), ValidationObservation: &runtimecontract.RuntimeValidationObservation{ProofClass: runtimecontract.RuntimeValidationProofExecuted}}}
			var executeErr, cleanupErr, contextErr error
			switch scenario {
			case "cleanup":
				cleanupErr = cleanup
			case "deadline":
				contextErr = context.DeadlineExceeded
			case "raw-gap":
				result.Raw[2].Stderr = ""
			case "known-failure":
				executeErr, cleanupErr, contextErr = known, cleanup, context.DeadlineExceeded
				result.Result.ExitCode, result.Result.FailureCode = 7, "original_known_failure"
			}
			err = finishShellProjectExecution(&result, executeErr, cleanupErr, contextErr)
			if err == nil || result.Conjunction.Complete || result.Result.Evidence.Quality == common.EvidenceQualityValid || result.Result.ValidationObservation.ProofClass != "" {
				t.Fatal("未完整 cleanup/deadline/raw 仍完成 proof")
			}
			if err := result.Conjunction.Validate(); err != nil {
				t.Fatalf("失败合取丢失可保全的原执行事实：%v", err)
			}
			if scenario == "raw-gap" {
				output := result.Conjunction.Stages[2].Stderr
				if !output.Complete || output.Storage == nil || output.Storage.Reference != "" || output.Storage.OmittedReason != "shell_stage_raw_storage_unavailable" {
					t.Fatal("持久引用缺失被隐藏或改写为接收容量不足")
				}
				if result.Conjunction.Stages[2].Stdout.Storage.Reference != source {
					t.Fatal("缺失 stderr 丢弃了已保存 stdout 的原引用")
				}
			}
			if scenario == "known-failure" && (!errors.Is(err, known) || result.Result.ExitCode != 7 || result.Result.FailureCode != "original_known_failure") {
				t.Fatal("已知失败被 cleanup/timeout 覆盖")
			}
			if scenario == "cleanup" && !errors.Is(err, cleanup) || scenario == "deadline" && !errors.Is(err, context.DeadlineExceeded) {
				t.Fatal("真实失败原因丢失")
			}
		})
	}
}

func TestProjectStageExpiredBeforeStartKeepsActualEmptyOutputIdentity(t *testing.T) {
	ctx, cancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer cancel()
	stage, err := runShellProjectStage(ctx, t.TempDir(), nil, shellProjectFixedStages(nil, "exact")[0])
	if err == nil || stage.Started || !stage.TimedOut || !reflect.DeepEqual(stage.Stdout, golang.F_shellProjectRawBufferFact(newShellProjectRawBuffer())) || !reflect.DeepEqual(stage.Stderr, golang.F_shellProjectRawBufferFact(newShellProjectRawBuffer())) {
		t.Fatal("启动前超时补造进程或丢失实际空 bytes 身份")
	}
}

func TestProjectMultiFailureArtifactAdapterFailClosedPassAndFail(t *testing.T) {
	_, multiReqTemplate, _ := conjunctiveSourceRequirement(t)
	unboundReq := multiReqTemplate
	unboundReq.ValidationRecipeID = ""
	unboundReq.Hash = runtimecontract.StableRuntimeValidationProofRequirementHash(unboundReq)

	artifactRecipe := runtimecontract.RuntimeValidationRecipe{
		ID: "artifact-recipe", AdapterRef: modulecommon.ValidationRecipeAdapterProjectMultiFailureArtifact,
		InputReviewProtocolRef: runtimecontract.RuntimeValidationInputReviewProtocol, Command: "go", Args: []string{"test", "-v", "./..."}, TimeoutMillis: 60000,
	}
	boundReq := multiReqTemplate
	boundReq.ValidationRecipeID = artifactRecipe.ID
	boundReq.Hash = runtimecontract.StableRuntimeValidationProofRequirementHash(boundReq)

	// Fail-Closed: unbound or differently-bound requirements must NEVER bind to artifact recipe.
	if _, ok := shellValidationCheckAttestations(artifactRecipe, unboundReq); ok {
		t.Fatal("fail-closed violation: unbound requirement mapped to artifact recipe")
	}
	otherReq := boundReq
	otherReq.ValidationRecipeID = "software-dev-validation-evidence"
	otherReq.Hash = runtimecontract.StableRuntimeValidationProofRequirementHash(otherReq)
	if _, ok := shellValidationCheckAttestations(artifactRecipe, otherReq); ok {
		t.Fatal("fail-closed violation: requirement for another recipe mapped to artifact recipe")
	}

	checks, ok := shellValidationCheckAttestations(artifactRecipe, boundReq)
	if !ok || len(checks) != 3 {
		t.Fatalf("bound requirement did not map to artifact recipe: ok=%v len=%d", ok, len(checks))
	}
	for _, c := range checks {
		if c.ObservationProtocolRef != shellProjectMultiFailureArtifactProtocolRef {
			t.Fatalf("unexpected observation protocol: %q", c.ObservationProtocolRef)
		}
	}

	root, internal := t.TempDir(), t.TempDir()
	target := shellValidationNativeCheckTargetRef(boundReq, checks...)
	var testSrc strings.Builder
	testSrc.WriteString("package checks\nimport (\"os\"; \"strings\"; \"testing\")\n")
	for _, c := range checks {
		fmt.Fprintf(&testSrc, "func %s(t *testing.T){ b, err := os.ReadFile(\"../../../docs/plan.md\"); if err != nil || !strings.Contains(string(b), \"D01\") { t.Fatal(\"missing D01 traceability\") } }\n", c.NativeCheckRef)
	}
	files := map[string]string{
		"go.mod":            "module fixture\ngo 1.26\n",
		"docs/plan.md":      "D01: proxy entrypoints\n",
		"delivery/value.go": "package delivery\nfunc Value() int { return 4 }\n",
		target:              testSrc.String(),
	}
	var refs []string
	for ref, body := range files {
		writeNativeStructureSource(t, root, ref, body)
		refs = append(refs, ref)
	}

	manifest := shellTestWorkspaceManifestBinding("artifact-manifest", refs)
	surfaces := shellValidationSurfaces([]runtimecontract.RuntimeValidationRecipe{artifactRecipe}, []runtimecontract.RuntimeValidationRecipe{artifactRecipe}, []runtimecontract.RuntimeValidationRecipe{artifactRecipe}, []runtimecontract.RuntimeValidationProofRequirement{unboundReq, boundReq}, manifest, "policy", root)
	if len(surfaces) != 1 || len(surfaces[0].ProofRequirementBindings) != 1 || surfaces[0].ProofRequirementBindings[0].RequirementHash != boundReq.Hash || len(surfaces[0].ProofRequirementPreparations) != 0 || len(surfaces[0].ProofRequirementUnavailabilities) != 0 {
		t.Fatalf("surface failed fail-closed binding/isolation check: %+v", surfaces)
	}
	binding := surfaces[0].ProofRequirementBindings[0]
	if binding.InputReview == nil || binding.InputReview.ScopeContractRef != shellProjectMultiFailureArtifactReviewScopeRef {
		t.Fatalf("unexpected artifact InputReview scope: %+v", binding.InputReview)
	}
	if plan := binding.InputReview.ExecutionPlan; plan == nil || len(plan.Stages) != 4 || plan.Stages[3].Identity.ID != "reviewed-cwi-execution" || plan.Stages[3].Identity.RequireBehavior {
		t.Fatalf("unexpected artifact execution plan: %+v", plan)
	} else {
		for idx, stage := range plan.Stages {
			if !slices.Contains(stage.Instrumentation, "gowork_off") || !slices.Contains(stage.Instrumentation, "trimpath") {
				t.Fatalf("stage %d execution plan omitted gowork_off/trimpath: %+v", idx, stage.Instrumentation)
			}
		}
		for _, inst := range plan.Stages[3].Instrumentation {
			if inst == "coverage_behavior" || inst == "process_behavior" {
				t.Fatalf("artifact plan should not declare coverage/process instrumentation: %+v", plan.Stages[3].Instrumentation)
			}
		}
	}

	request := toolchain.CommandRequest{
		WorkspaceID: "ws", RunID: "run", StepID: "dispatch/op",
		WorkspaceDeliverableDirectory: root, WorkspaceInternalDirectory: internal,
		ValidationRecipeID: artifactRecipe.ID, ValidationRecipes: []runtimecontract.RuntimeValidationRecipe{artifactRecipe},
		Command: artifactRecipe.Command, Args: artifactRecipe.Args, TimeoutMillis: 60000,
		TargetRefs: []string{target}, ValidationScopeTargetRefs: refs, ValidationCheckAttestations: checks,
		ValidationProofBinding: binding,
		ManagedValidation:      runtimecontract.RuntimeManagedValidation{RuntimeManaged: true, Kind: runtimecontract.RuntimeBlockKindManagedValidationSession},
	}
	// Reject wrong protocol / supplement on artifact recipe.
	badSupplement := request
	badSupplement.ValidationCheckAttestations = runtimecontract.CloneRuntimeValidationCheckAttestationBindings(checks)
	badSupplement.ValidationCheckAttestations[0].SupplementalNativeCheckRef = shellSupplementCheckRef(checks[0].NativeCheckRef)
	if selected, err := shellProjectRequestSelected(badSupplement); selected || err == nil {
		t.Fatal("artifact adapter must reject supplemental native check")
	}

	if err := resolveManagedValidationRecipe(&request); err != nil {
		t.Fatal(err)
	}
	if selected, err := shellProjectRequestSelected(request); err != nil || !selected {
		t.Fatalf("expected artifact selection, got selected=%v err=%v", selected, err)
	}
	execution := runtimecontract.RuntimeOperationExecutionContext{
		WorkspaceID: "ws", RunID: "run", DispatchID: "dispatch", OperationID: "op",
		WorkspaceDeliverableDirectory: root, WorkspaceInternalDirectory: internal,
		Execution: runtimecontract.RuntimeOperationExecutionEnvelope{
			ExecutionKey: runtimecontract.StableRuntimeOperationExecutionKey("ws", "run", "dispatch", "op"),
			Fence:        1, OperationHash: "artifact-op-hash", AuthorityHash: "artifact-auth-hash",
			ExpectedEffectScope: runtimecontract.RuntimeEffectEphemeralSession, IdempotencyClass: runtimecontract.RuntimeOperationIdempotencyAtMostOnce,
		},
	}

	// PASS with zero Go production coverage -> ProofClass executed, no workspace_behavior_observed tag.
	passed, err := NewRuntimeAdapter().executeShellProjectConjunction(context.Background(), request, execution)
	if err != nil || passed.Conjunction == nil || !passed.Conjunction.Complete || len(passed.Conjunction.Stages) != 4 {
		t.Fatalf("artifact conjunction did not complete: err=%v res=%+v", err, passed)
	}
	if passed.Conjunction.Stages[3].Identity.ID != "reviewed-cwi-execution" || passed.Conjunction.Stages[3].Identity.RequireBehavior || len(passed.Conjunction.BehaviorTargetRefs) != 0 {
		t.Fatalf("unexpected artifact stage 4 identity/behavior: %+v", passed.Conjunction)
	}
	obs := passed.Result.Evidence.Validation
	if obs == nil || obs.ProofClass != runtimecontract.RuntimeValidationProofExecuted || obs.ObservationProtocolRef != shellProjectMultiFailureArtifactProtocolRef {
		t.Fatalf("expected executed proof class without behavioral tag: obs=%+v tags=%v", obs, passed.Result.EvidenceTags)
	}
	for _, tag := range passed.Result.EvidenceTags {
		if tag == "workspace_behavior_observed" {
			t.Fatalf("artifact proof must not claim workspace_behavior_observed: %v", passed.Result.EvidenceTags)
		}
	}
	if err := obs.ValidateFailureDetails(); err != nil {
		t.Fatalf("artifact observation validation failed: %v", err)
	}
	for _, check := range checks {
		if !runtimecontract.RuntimeValidationAttestationPassed(*obs, check) {
			t.Fatalf("artifact check failed attestation match: %+v", check)
		}
	}

	// FAIL when doc assertion fails -> preserves FailedChecks and matching ObservationProtocolRef, no ProofClass.
	writeNativeStructureSource(t, root, "docs/plan.md", "incomplete plan\n")
	failed, failErr := NewRuntimeAdapter().executeShellProjectConjunction(context.Background(), request, execution)
	if failErr == nil || failed.Conjunction == nil || failed.Conjunction.Complete || failed.Result.Evidence.Validation == nil {
		t.Fatalf("expected artifact assertion failure to fail closed: err=%v res=%+v", failErr, failed)
	}
	failObs := failed.Result.Evidence.Validation
	if failObs.ObservationProtocolRef != shellProjectMultiFailureArtifactProtocolRef || failObs.ProofClass != "" || len(failObs.FailedChecks) == 0 {
		t.Fatalf("failed artifact observation drifted: %+v", failObs)
	}
}

func TestProjectMultiFailureArtifactFailureDiagnostics(t *testing.T) {
	_, multiReqTemplate, _ := conjunctiveSourceRequirement(t)
	artifactRecipe := runtimecontract.RuntimeValidationRecipe{
		ID: "artifact-recipe", AdapterRef: modulecommon.ValidationRecipeAdapterProjectMultiFailureArtifact,
		InputReviewProtocolRef: runtimecontract.RuntimeValidationInputReviewProtocol, Command: "go", Args: []string{"test", "-v", "./..."}, TimeoutMillis: 60000,
	}
	boundReq := multiReqTemplate
	boundReq.ValidationRecipeID = artifactRecipe.ID
	boundReq.Hash = runtimecontract.StableRuntimeValidationProofRequirementHash(boundReq)
	checks, ok := shellValidationCheckAttestations(artifactRecipe, boundReq)
	if !ok {
		t.Fatal("failed to map checks to artifact recipe")
	}

	for _, scenario := range []string{"zero-deliverable-targets", "bounded-deliverable-targets", "over-capacity-deliverable-targets"} {
		t.Run(scenario, func(t *testing.T) {
			root, internal := t.TempDir(), t.TempDir()
			target := shellValidationNativeCheckTargetRef(boundReq, checks...)
			var assertionBody string
			files := map[string]string{
				"go.mod": "module fixture\ngo 1.26\n",
				"delivery/value_test.go": `package delivery
import "testing"
func TestHelper(t *testing.T) {}
`,
			}
			switch scenario {
			case "zero-deliverable-targets":
				files["delivery/value.go"] = "package delivery\nfunc Value() int { return 4 }\n"
				assertionBody = `t.Fatalf("formatting mismatch in delivery/value.go without line number and %s:1: ignored", "workorch_validation/ignored_test.go")`
			case "bounded-deliverable-targets":
				files["delivery/value.go"] = "package delivery\nfunc Value() int { return 4 }\n"
				files["delivery/value_test.go"] = "package delivery\nimport \"testing\"\nfunc TestValueDeliverable(t *testing.T){ if Value()!=4 { t.Fatal(\"bad\") } }\n"
				assertionBody = `t.Fatalf("lint issue at delivery/value.go:1:1: unformatted\nalso include delivery/value_test.go:1:1: helper\nalso ignore workorch_validation/ignored.go:1:1:")`
			case "over-capacity-deliverable-targets":
				var msg strings.Builder
				for i := 0; i < 18; i++ {
					ref := fmt.Sprintf("delivery/file_%02d.go", i)
					files[ref] = fmt.Sprintf("package delivery\nfunc Value%02d() int { return %d }\n", i, i)
					fmt.Fprintf(&msg, "t.Errorf(\"%s:1: unformatted\"); ", ref)
				}
				assertionBody = msg.String()
			}
			var testSrc strings.Builder
			testSrc.WriteString("package checks\nimport (\"os\"; \"testing\")\n")
			fmt.Fprintf(&testSrc, "func %s(t *testing.T){ %s }\n", checks[0].NativeCheckRef, assertionBody)
			for _, c := range checks[1:] {
				fmt.Fprintf(&testSrc, "func %s(t *testing.T){ if _, err := os.Stat(\"../../../go.mod\"); err != nil { t.Fatal(err) } }\n", c.NativeCheckRef)
			}
			files[target] = testSrc.String()
			var refs []string
			for ref, body := range files {
				writeNativeStructureSource(t, root, ref, body)
				refs = append(refs, ref)
			}
			slices.Sort(refs)
			manifest := shellTestWorkspaceManifestBinding("artifact-diag-manifest", refs)
			surfaces := shellValidationSurfaces([]runtimecontract.RuntimeValidationRecipe{artifactRecipe}, []runtimecontract.RuntimeValidationRecipe{artifactRecipe}, []runtimecontract.RuntimeValidationRecipe{artifactRecipe}, []runtimecontract.RuntimeValidationProofRequirement{boundReq}, manifest, "policy", root)
			if len(surfaces) != 1 || len(surfaces[0].ProofRequirementBindings) != 1 {
				t.Fatalf("unexpected surfaces: %+v", surfaces)
			}
			binding := surfaces[0].ProofRequirementBindings[0]
			request := toolchain.CommandRequest{
				WorkspaceID: "ws", RunID: "run", StepID: "dispatch/op",
				WorkspaceDeliverableDirectory: root, WorkspaceInternalDirectory: internal,
				ValidationRecipeID: artifactRecipe.ID, ValidationRecipes: []runtimecontract.RuntimeValidationRecipe{artifactRecipe},
				Command: artifactRecipe.Command, Args: artifactRecipe.Args, TimeoutMillis: 60000,
				TargetRefs: []string{target}, ValidationScopeTargetRefs: refs, ValidationCheckAttestations: checks,
				ValidationProofBinding: binding,
				ManagedValidation:      runtimecontract.RuntimeManagedValidation{RuntimeManaged: true, Kind: runtimecontract.RuntimeBlockKindManagedValidationSession},
			}
			if err := resolveManagedValidationRecipe(&request); err != nil {
				t.Fatal(err)
			}
			execution := runtimecontract.RuntimeOperationExecutionContext{
				WorkspaceID: "ws", RunID: "run", DispatchID: "dispatch", OperationID: "op",
				WorkspaceDeliverableDirectory: root, WorkspaceInternalDirectory: internal,
				Transaction: runtimecontract.AuthorityTransaction{AuthoritySnapshotID: "auth-1"},
				Execution: runtimecontract.RuntimeOperationExecutionEnvelope{
					ExecutionKey: runtimecontract.StableRuntimeOperationExecutionKey("ws", "run", "dispatch", "op"),
					Fence:        1, OperationHash: "op-hash", AuthorityHash: "auth-hash",
					ExpectedEffectScope: runtimecontract.RuntimeEffectEphemeralSession, IdempotencyClass: runtimecontract.RuntimeOperationIdempotencyAtMostOnce,
				},
			}
			failed, failErr := NewRuntimeAdapter().executeShellProjectConjunction(context.Background(), request, execution)
			if failErr == nil || failed.Conjunction == nil || failed.Conjunction.Complete || len(failed.Conjunction.BehaviorTargetRefs) != 0 {
				t.Fatalf("expected incomplete artifact conjunction without behavior refs: err=%v res=%+v", failErr, failed)
			}
			diagStageFound := false
			for _, st := range failed.Conjunction.Stages {
				if st.DiagnosticSourceRef != "" {
					diagStageFound = true
					if st.Identity.RequireBehavior || len(st.BehaviorTargetRefs) != 0 {
						t.Fatalf("artifact diagnostic stage unexpectedly required/carried behavior: %+v", st)
					}
				}
			}
			if !diagStageFound {
				t.Fatal("missing isolated diagnostic stage on artifact failure")
			}
			diag := failed.Result.ValidationFailureDiagnostic
			if diag == nil || diag.Class != runtimecontract.ValidationDiagnosticTestFailed || diag.Unavailability != "" ||
				diag.OwnerCode != modulecommon.ValidationDiagnosticCodeArtifactValidationFailed || diag.TargetRejection != nil {
				t.Fatalf("unexpected artifact validation failure diagnostic: %+v", diag)
			}
			obs := shellValidationFailureObservation(execution, shellevents.RuntimeExecutionAuthorization{
				TargetRole: "deliverable_implementation", ValidationScopeTargetRefs: refs,
			}, *diag)
			if scenario == "bounded-deliverable-targets" {
				if diag.RecommendedEvidenceTargetType != runtimecontract.ValidationEvidenceTargetFailureSurface ||
					!reflect.DeepEqual(diag.TargetRefs, []string{"delivery/value.go", "delivery/value_test.go"}) || obs == nil || !reflect.DeepEqual(obs.CandidateTargetRefs, []string{"delivery/value.go", "delivery/value_test.go"}) {
					t.Fatalf("bounded deliverable diagnostic = %+v obs=%+v", diag, obs)
				}
			} else {
				if diag.RecommendedEvidenceTargetType != runtimecontract.ValidationEvidenceTargetValidationOutput ||
					len(diag.TargetRefs) != 0 || obs != nil {
					t.Fatalf("expected validation_output with nil targets/obs for %s: diag=%+v obs=%+v", scenario, diag, obs)
				}
			}
			if err := runtimecontract.ValidateRuntimeValidationDiagnosticFailureObservation(failed.Result.Evidence.Validation, binding, refs, obs, diag); err != nil {
				t.Fatalf("contract validation failed for %s: %v", scenario, err)
			}
		})
	}
}

func TestProjectStageRawPersistenceDecoupledFromSubprocessDeadline(t *testing.T) {
	request, execution := projectExecutionFixture(t, false)
	store, err := openShellProjectRawStore(request.WorkspaceInternalDirectory)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	specs := shellProjectFixedStages([]string{"test", "-json", "-count=1", "./exact"}, "exact")
	started := time.Now().UTC()
	sourceHash, err := shellProjectSourceSetHash(request.WorkspaceDeliverableDirectory)
	if err != nil {
		t.Fatal(err)
	}
	rawOut := newShellProjectRawBuffer()
	_, _ = rawOut.Write([]byte("primary-stage-output"))
	rawErr := newShellProjectRawBuffer()
	stage := golang.ProjectStageFact{
		ID: specs[0].ID, Scope: specs[0].Scope, Argv: append([]string{"go"}, specs[0].Args...),
		Started: true, StartedAt: started.Format(time.RFC3339Nano), FinishedAt: started.Format(time.RFC3339Nano),
		Stdout: golang.F_shellProjectRawBufferFact(rawOut), Stderr: golang.F_shellProjectRawBufferFact(rawErr), SourceBefore: sourceHash, SourceAfter: sourceHash,
		TerminalComplete: true,
	}
	fact := sealShellProjectConjunction([]golang.ProjectStageFact{stage}, specs[:1], nil)
	scope := toolchain.RawScope{WorkspaceID: execution.WorkspaceID, RunID: execution.RunID, ExecutionKey: execution.Execution.ExecutionKey}

	// Simulate an already-expired deadline context while parent caller did not cancel.
	expiredCtx, expiredCancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer expiredCancel()
	persistCtx := expiredCtx
	if !errors.Is(expiredCtx.Err(), context.Canceled) {
		var persistCancel context.CancelFunc
		persistCtx, persistCancel = context.WithTimeout(context.WithoutCancel(expiredCtx), shellStageRawPersistTimeout)
		defer persistCancel()
	}
	var result toolchain.ProjectExecutionResult
	if err := persistShellProjectStageRaw(persistCtx, store, scope, fact, &result); err != nil {
		t.Fatalf("expected detached raw persistence to succeed after deadline expiration, got %v", err)
	}
	if len(result.Raw) != 1 || result.Raw[0].Stdout == "" || result.Raw[0].Stderr == "" || result.Raw[0].OmittedReason != "" {
		t.Fatalf("unexpected persisted stage raw refs: %+v", result.Raw)
	}

	// Explicit parent cancellation must still reject persistence.
	canceledCtx, cancelFn := context.WithCancel(context.Background())
	cancelFn()
	var canceledResult toolchain.ProjectExecutionResult
	if err := persistShellProjectStageRaw(canceledCtx, store, scope, fact, &canceledResult); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled on explicit cancel, got %v", err)
	}
	if len(canceledResult.Raw) != 1 || canceledResult.Raw[0].OmittedReason != "shell_stage_raw_operation_context_expired" {
		t.Fatalf("expected expired reason on explicit cancel, got %+v", canceledResult.Raw)
	}
}

func TestProjectMultiFailureDiagnosticSkipsWhenRemainingBudgetInsufficient(t *testing.T) {
	recipe, requirement, _ := conjunctiveSourceRequirement(t)
	recipe.AdapterRef = modulecommon.ValidationRecipeAdapterProjectMultiFailureDiagnostic
	checks, ok := shellValidationCheckAttestations(recipe, requirement)
	if !ok || len(checks) < 2 {
		t.Fatalf("expected multi-check attestations, got %d", len(checks))
	}
	root := t.TempDir()
	target := shellValidationNativeCheckTargetRef(requirement, checks...)
	var src strings.Builder
	src.WriteString("package checks\nimport (\"testing\"; delivery \"fixture/delivery\")\n")
	for i, c := range checks {
		if i == 0 {
			fmt.Fprintf(&src, "func %s(t *testing.T) { if delivery.Compute(4) != 11 { t.Fatal(\"WORKORCH_ASSERTION_V1 code=value_mismatch expected=11 actual=10\") } }\n", c.NativeCheckRef)
		} else {
			fmt.Fprintf(&src, "func %s(t *testing.T) { if delivery.Compute(4) != 11 { t.Fatal(\"ok\") } }\n", c.NativeCheckRef)
		}
	}
	files := map[string]string{
		"go.mod":            "module fixture\ngo 1.26\n",
		"delivery/value.go": "package delivery\nfunc Compute(v int) int { return v + 6 }\n",
		target:              src.String(),
	}
	var refs []string
	for ref, body := range files {
		writeNativeStructureSource(t, root, ref, body)
		refs = append(refs, ref)
	}
	slices.Sort(refs)
	manifest := shellTestWorkspaceManifestBinding("budget-guard-manifest", refs)
	surfaces := shellValidationSurfaces([]runtimecontract.RuntimeValidationRecipe{recipe}, []runtimecontract.RuntimeValidationRecipe{recipe}, []runtimecontract.RuntimeValidationRecipe{recipe}, []runtimecontract.RuntimeValidationProofRequirement{requirement}, manifest, "policy", root)
	if len(surfaces) != 1 || len(surfaces[0].ProofRequirementBindings) != 1 {
		t.Fatalf("unexpected surfaces: %+v", surfaces)
	}
	binding := surfaces[0].ProofRequirementBindings[0]
	request := toolchain.CommandRequest{
		WorkspaceDeliverableDirectory: root,
		ValidationRecipeID:            recipe.ID,
		ValidationRecipes:             []runtimecontract.RuntimeValidationRecipe{recipe},
		Command:                       recipe.Command, Args: recipe.Args, TimeoutMillis: 60000,
		TargetRefs: []string{target}, ValidationScopeTargetRefs: refs, ValidationCheckAttestations: checks,
		ValidationProofBinding:  binding,
		ValidationNativeSources: binding.InputReview.DiagnosticSources,
	}
	sourceHash, err := shellProjectSourceSetHash(root)
	if err != nil {
		t.Fatal(err)
	}
	stdout := newShellProjectRawBuffer()
	dirSlash := filepath.ToSlash(filepath.Dir(target))
	pkgPath := "fixture/" + dirSlash
	if dirSlash == "." {
		pkgPath = "fixture"
	}
	_, _ = fmt.Fprintf(stdout, "{\"Action\":\"run\",\"Package\":%q,\"Test\":%q}\n{\"Action\":\"output\",\"Package\":%q,\"Test\":%q,\"Output\":\"=== RUN   %s\\n\"}\n{\"Action\":\"output\",\"Package\":%q,\"Test\":%q,\"Output\":\"    %s:10: WORKORCH_ASSERTION_V1 code=value_mismatch expected=11 actual=10\\n\"}\n{\"Action\":\"fail\",\"Package\":%q,\"Test\":%q}\n{\"Action\":\"fail\",\"Package\":%q}\n",
		pkgPath, checks[0].NativeCheckRef,
		pkgPath, checks[0].NativeCheckRef, checks[0].NativeCheckRef,
		pkgPath, checks[0].NativeCheckRef, filepath.Base(target),
		pkgPath, checks[0].NativeCheckRef, pkgPath)
	original := golang.ProjectStageFact{
		ID: "reviewed-cwi-behavior", ExitCode: 1, Started: true, KnownFailure: true, TerminalComplete: true,
		Stdout: golang.F_shellProjectRawBufferFact(stdout), Stderr: golang.F_shellProjectRawBufferFact(newShellProjectRawBuffer()),
		SourceBefore: sourceHash, SourceAfter: sourceHash,
	}
	jsonArgs := []string{"test", "-json", "-count=1", "./..."}
	baseline := shellBaseOutput(request, "go", jsonArgs, root, "", "go")
	baseline.Status, baseline.ExitCode = "failed", 1
	baseline.Stdout = string(original.Stdout.Raw)
	attachShellValidationObservation(&baseline, "go", jsonArgs, recipe.ID, true)
	attachShellValidationCheckFailures(&baseline, request)

	ctx, cancel := context.WithTimeout(context.Background(), shellProjectDiagnosticMinRemainingBudget-5*time.Second)
	defer cancel()
	stages, specs, diagRes := runShellProjectMultiFailureDiagnostic(ctx, root, nil, request, &original, 4, baseline)
	if len(stages) != 0 || len(specs) != 0 {
		t.Fatalf("expected secondary diagnostic stages to be skipped under tight budget, got stages=%d specs=%d", len(stages), len(specs))
	}
	if diagRes == nil || diagRes.ValidationFailureDiagnostic == nil ||
		diagRes.ValidationFailureDiagnostic.Unavailability != runtimecontract.ValidationDiagnosticDeadlineExceeded ||
		len(diagRes.ValidationFailureDiagnostic.FailureLocations) == 0 {
		var diag any
		if diagRes != nil {
			diag = diagRes.ValidationFailureDiagnostic
		}
		t.Fatalf("expected clean deadline_exceeded diagnostic with failureLocations preserved, got %+v", diag)
	}
	if ctx.Err() != nil {
		t.Fatalf("expected budget check to skip before context expired: ctx.Err()=%v", ctx.Err())
	}

	// Also verify finishShellProjectExecution preserves deadline_exceeded diagnostic
	// when primary stages completed and persisted raw outputs cleanly.
	started := time.Now().UTC()
	primarySpecs := shellProjectFixedStages([]string{"test", "-json", "-count=1", "./exact"}, "exact")
	var primaryStages []golang.ProjectStageFact
	var primaryRaw []toolchain.ProjectStageRawReferences
	for index, spec := range primarySpecs {
		at := started.Add(time.Duration(index) * time.Millisecond)
		primaryStages = append(primaryStages, golang.ProjectStageFact{
			ID: spec.ID, Scope: spec.Scope, Argv: append([]string{"go"}, spec.Args...),
			Started: true, StartedAt: at.Format(time.RFC3339Nano), FinishedAt: at.Format(time.RFC3339Nano),
			Stdout: golang.F_shellProjectRawBufferFact(newShellProjectRawBuffer()), Stderr: golang.F_shellProjectRawBufferFact(newShellProjectRawBuffer()),
			SourceBefore: sourceHash, SourceAfter: sourceHash, TerminalComplete: true,
			KnownFailure: index == 3, ExitCode: map[bool]int{true: 1}[index == 3],
		})
		primaryRaw = append(primaryRaw, toolchain.ProjectStageRawReferences{StageID: spec.ID, Stdout: sourceHash, Stderr: sourceHash})
	}
	conjunction, err := shellProjectConjunctionObservation(sealShellProjectConjunctionWithProtocol(shellProjectMultiFailureDiagnosticProtocolRef, primaryStages, primarySpecs, nil), primarySpecs)
	if err != nil {
		t.Fatal(err)
	}
	execRes := toolchain.ProjectExecutionResult{
		StartedAt: started, FinishedAt: started.Add(time.Second), Conjunction: &conjunction, Raw: primaryRaw,
		Result: *diagRes,
	}
	execRes.Result.RuntimeDiagnostics.ValidationFailureDiagnostic = diagRes.ValidationFailureDiagnostic
	knownFailure := errors.New("primary stage failed")
	if err := finishShellProjectExecution(&execRes, knownFailure, nil, context.DeadlineExceeded); !errors.Is(err, knownFailure) {
		t.Fatalf("expected known primary failure preserved, got %v", err)
	}
	if execRes.Result.ValidationFailureDiagnostic == nil || execRes.Result.ValidationFailureDiagnostic.Unavailability != runtimecontract.ValidationDiagnosticDeadlineExceeded {
		t.Fatalf("expected deadline_exceeded ValidationFailureDiagnostic preserved, got %+v", execRes.Result.ValidationFailureDiagnostic)
	}
}
