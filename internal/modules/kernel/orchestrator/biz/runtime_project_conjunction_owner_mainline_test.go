package orchestrator

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"reflect"
	"strings"
	"sync"
	"testing"

	magicevent "github.com/muidea/magicCommon/event"
	shellcommon "github.com/muidea/workorch/internal/modules/blocks/shell/pkg/common"
	shellevents "github.com/muidea/workorch/internal/modules/blocks/shell/pkg/events"
	runtime "github.com/muidea/workorch/internal/modules/kernel/orchestrator/biz/runtime"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

// provider 为脚本替身；准备、评审输入、dispatch、File/Shell 执行、文件型 Run CAS、
// 原回执查询与 Workspace 目录读取均使用现有真实 owner。不是公开 authoring 或 fresh-process 验收。
func TestDriveRuntimeProjectConjunctionOwnerMainline(t *testing.T) {
	t.Parallel()
	options := validationInputReviewMainlineOptions{Adapter: shellcommon.ValidationRecipeAdapterProjectConjunction, ValidationCount: 1, ProtocolRef: runtimecontract.RuntimeValidationInputReviewProtocol, SourceObligations: true}
	baseline := runValidationInputReviewMainline(t, "consistent", "", options)
	var failureBaseline int64
	var failureOnce sync.Once
	failureCalls := func(t *testing.T) int64 {
		t.Helper()
		failureOnce.Do(func() { failureBaseline = runValidationInputReviewMainline(t, "project_history_failure", "", options) })
		return failureBaseline
	}
	t.Run("original-project-failure", func(t *testing.T) { failureCalls(t) })
	t.Run("restart-after-review-binding", func(t *testing.T) {
		if calls := runValidationInputReviewMainline(t, "consistent", "after_review_binding", options); calls != baseline {
			t.Fatalf("restart repeated provider consumption: %d != %d", calls, baseline)
		}
	})
	t.Run("receipt-reply-loss", func(t *testing.T) {
		if calls := runValidationInputReviewMainline(t, "consistent", "after_project_receipt", options); calls != baseline {
			t.Fatalf("原 receipt 恢复重复 provider 消费: %d != %d", calls, baseline)
		}
	})
	t.Run("failed-receipt-reply-loss", func(t *testing.T) {
		expected := failureCalls(t)
		if calls := runValidationInputReviewMainline(t, "project_history_failure", "after_project_receipt", options); calls != expected {
			t.Fatalf("原 rejected receipt 恢复重复 provider 消费: %d != %d", calls, expected)
		}
	})
}

type projectConjunctionExpectation struct {
	RejectedPassedChecks int
	ProtocolRef          string
	RepairSources        int
	FailedStage          int
	RepairTargets        []string
	ValidationReceipts   int
	BuildFailure         bool
}

func assertProjectReceiptReplyLossBoundary(t *testing.T, aggregate runtime.RuntimeAggregate, success bool, selected ...projectConjunctionExpectation) runtimecontract.RuntimeOperationReceipt {
	t.Helper()
	failedStage := 1
	if len(selected) != 0 && selected[0].FailedStage > 0 {
		failedStage = selected[0].FailedStage
	}
	failureStages := failedStage + 1
	rejectedPassed := 0
	if len(selected) != 0 {
		rejectedPassed = selected[0].RejectedPassedChecks
	}
	if len(selected) != 0 && selected[0].ProtocolRef == "shell/go-test-json/project-multi-failure-behavior" {
		repairSources := selected[0].RepairSources
		if repairSources == 0 {
			repairSources = 1
		}
		failureStages = failedStage + 1 + repairSources
	}
	if len(selected) != 0 && selected[0].BuildFailure {
		failureStages, failedStage = 1, 0
	}
	if aggregate.Validate() != nil || aggregate.ActiveDispatch == nil || len(aggregate.ActiveDispatch.OperationExecutions) != 1 {
		t.Fatal("receipt 响应丢失前像不完整")
	}
	execution := aggregate.ActiveDispatch.OperationExecutions[0]
	receipt, found := runtimecontract.RuntimeOperationReceiptForExecutionKeyFence(aggregate.OperationReceipts, execution.ExecutionKey, execution.Fence)
	if !found || execution.State != runtimecontract.OperationExecutionOwnerCommitted || execution.OwnerReceiptHash != runtimecontract.StableRuntimeOperationReceiptHash(receipt) || receipt.Evidence.Validation == nil || receipt.Evidence.Validation.ExecutionConjunction == nil {
		t.Fatal("actual v6 receipt 尚未持久化或缺少原 owner 合取")
	}
	conjunction := receipt.Evidence.Validation.ExecutionConjunction
	if success {
		if receipt.Outcome != runtimecontract.RuntimeOperationOutcomeAccepted || !conjunction.Complete || len(conjunction.Stages) != 4 {
			t.Fatal("成功 receipt 丢失完整四阶段事实")
		}
	} else if receipt.Outcome != runtimecontract.RuntimeOperationOutcomeRejected || conjunction.Complete || len(conjunction.Stages) != failureStages || !conjunction.Stages[failedStage].KnownFailure || conjunction.Stages[failedStage].ExitCode == 0 || len(receipt.Evidence.Validation.PassedChecks) != rejectedPassed || receipt.Evidence.Validation.ProofClass != "" {
		t.Fatal("失败 receipt 丢失原工程判据或产生当前 proof")
	}
	for _, facts := range [][]runtimecontract.EvidenceFact{aggregate.Facts.Evidence.Accepted, aggregate.Facts.Evidence.Rejected} {
		for _, fact := range facts {
			if fact.DispatchID == aggregate.ActiveDispatch.ID && fact.OperationID == execution.OperationID {
				t.Fatal("receipt 响应丢失切点已经授予 SM-2 evidence")
			}
		}
	}
	for _, coverage := range aggregate.Facts.Coverage {
		for _, binding := range aggregate.ActiveDispatch.CoverageBindings {
			if coverage.ID == binding.CoverageWorkItemID && (coverage.State == runtimecontract.RuntimeCoverageItemStateSatisfied || coverage.CWIConvergenceState == runtimecontract.RuntimeCWIConvergenceStateSettled || len(coverage.EvidenceRefs) != 0) {
				t.Fatal("receipt 尚未裁决却提前授予 CWI credit")
			}
		}
	}
	assertProjectReceiptBudgetConsumption(t, aggregate, receipt)
	if execution.EvidenceFactID != "" || aggregate.Facts.Recovery.OperationRecoveryAttempts != 0 {
		t.Fatal("receipt 持久化切点错误推进 evidence 或 recovery budget")
	}
	return receipt
}

func assertProjectReceiptBudgetConsumption(t *testing.T, aggregate runtime.RuntimeAggregate, receipt runtimecontract.RuntimeOperationReceipt) {
	t.Helper()
	allocations, consumptions := 0, 0
	for _, allocation := range aggregate.ExecutionBudget.Allocations {
		if allocation.Dimension == runtimecontract.RuntimeBudgetDimensionCapabilityOperation && allocation.LogicalConsumptionID == receipt.ExecutionKey {
			allocations++
		}
	}
	for _, consumption := range aggregate.ExecutionBudget.Consumptions {
		if consumption.LogicalConsumptionID != receipt.ExecutionKey {
			continue
		}
		consumptions++
		if consumption.Owner != runtimecontract.RuntimeModuleShell || consumption.OwnerResultHash != runtimecontract.StableRuntimeOperationReceiptHash(receipt) || consumption.ConfirmedAmount != 1 || consumption.UnknownAmount != 0 {
			t.Fatal("原 receipt 的实际 operation 消费绑定错误")
		}
	}
	if allocations != 1 || consumptions != 1 {
		t.Fatalf("原 receipt 重复分配或扣费: allocations=%d consumptions=%d", allocations, consumptions)
	}
}

func assertProjectReceiptPreservedAfterRecovery(t *testing.T, before, after runtime.RuntimeAggregate, original runtimecontract.RuntimeOperationReceipt, expectedAdditional ...int) {
	t.Helper()
	additional := 0
	if len(expectedAdditional) != 0 {
		additional = expectedAdditional[0]
	}
	replayed, found := runtimecontract.RuntimeOperationReceiptForExecutionKeyFence(after.OperationReceipts, original.ExecutionKey, original.Fence)
	if !found || !runtimecontract.SameRuntimeOperationReceipt(original, replayed) || len(before.OperationReceipts)+additional != len(after.OperationReceipts) {
		t.Fatal("恢复替换或重复生成原 owner receipt")
	}
	for _, prior := range before.OperationReceipts {
		matches := 0
		for _, current := range after.OperationReceipts {
			if prior.ExecutionKey == current.ExecutionKey && prior.Fence == current.Fence && runtimecontract.SameRuntimeOperationReceipt(prior, current) {
				matches++
			}
		}
		if matches != 1 {
			t.Fatal("recovery changed, lost or duplicated an existing owner receipt")
		}
	}
	assertProjectReceiptBudgetConsumption(t, after, replayed)
	if !reflect.DeepEqual(before.Facts.Recovery, after.Facts.Recovery) || !reflect.DeepEqual(before.OperationRecoveryAuthorizations, after.OperationRecoveryAuthorizations) {
		t.Fatal("原 committed receipt 恢复错误消费 recovery budget")
	}
	for _, consumption := range before.ExecutionBudget.Consumptions {
		found := false
		for _, current := range after.ExecutionBudget.Consumptions {
			if current.ConsumptionID == consumption.ConsumptionID {
				found = reflect.DeepEqual(consumption, current)
			}
		}
		if !found {
			t.Fatal("恢复改写或清除既有 confirmed／unknown 消费事实")
		}
	}
}

func assertProjectConjunctionPersistedOwnerOutputs(t *testing.T, ctx context.Context, hub magicevent.Hub, module *Biz, record runtimecontract.RuntimeStateRecord, success bool, selected ...projectConjunctionExpectation) {
	t.Helper()
	protocol := "shell/go-test-json/project-conjunction-behavior"
	expectedReceipts := 1
	repairSources := 0
	repairTargets := []string{"cmd/delivery/main.go", "subject.go"}
	buildFailure := len(selected) != 0 && selected[0].BuildFailure
	failedStage := 1
	rejectedPassed := 0
	if len(selected) != 0 {
		rejectedPassed = selected[0].RejectedPassedChecks
		protocol, repairSources = selected[0].ProtocolRef, selected[0].RepairSources
		if selected[0].FailedStage > 0 {
			failedStage = selected[0].FailedStage
		}
		if len(selected[0].RepairTargets) > 0 {
			repairTargets = selected[0].RepairTargets
		}
		if selected[0].ValidationReceipts > 0 {
			expectedReceipts = selected[0].ValidationReceipts
		}
	}
	failureStages := failedStage + 1
	if protocol == "shell/go-test-json/project-multi-failure-behavior" {
		effectiveRepairSources := repairSources
		if effectiveRepairSources == 0 {
			effectiveRepairSources = 1
		}
		failureStages = failedStage + 1 + effectiveRepairSources
	}
	if buildFailure {
		failureStages, failedStage = 1, 0
	}
	before, err := module.loadRuntime(ctx, record.Facts.WorkspaceID, record.Facts.RunID)
	if err != nil || before.Validate() != nil {
		t.Fatalf("original persisted aggregate invalid: %v", err)
	}
	count, acceptedCount, rejectedCount := 0, 0, 0
	for _, receipt := range record.OperationReceipts {
		observation := receipt.Evidence.Validation
		if observation == nil || observation.ObservationProtocolRef != protocol {
			continue
		}
		count++
		accepted := success
		if repairSources != 0 || buildFailure {
			accepted = receipt.Outcome == runtimecontract.RuntimeOperationOutcomeAccepted
		}
		if accepted {
			acceptedCount++
		} else {
			rejectedCount++
		}
		if strings.Contains(receipt.Evidence.Summary, "stdout=") || strings.Contains(receipt.Evidence.Summary, "stderr=") || strings.Contains(receipt.Evidence.Summary, "原工程判据失败") {
			t.Fatal("original raw output leaked into general Runtime summary")
		}
		conjunction := observation.ExecutionConjunction
		if conjunction == nil || conjunction.Validate() != nil || conjunction.Complete != accepted {
			t.Fatal("persisted owner receipt lost actual all-of facts")
		}
		directOriginStage3 := !accepted && protocol == "shell/go-test-json/project-multi-failure-behavior" &&
			!buildFailure && failedStage == 3 && repairSources == 1 &&
			len(conjunction.Stages) == failedStage+1 &&
			conjunction.Stages[failedStage].DiagnosticReproduction == runtimecontract.ValidationReproductionDirectOrigin
		expectedFailureStages := failureStages
		if directOriginStage3 {
			expectedFailureStages = failedStage + 1
		}
		if accepted {
			if len(conjunction.Stages) != 4 || receipt.Outcome != runtimecontract.RuntimeOperationOutcomeAccepted {
				t.Fatal("accepted original receipt omitted a required stage")
			}
		} else if len(conjunction.Stages) != expectedFailureStages || !conjunction.Stages[failedStage].KnownFailure || conjunction.Stages[failedStage].ExitCode == 0 || receipt.Outcome != runtimecontract.RuntimeOperationOutcomeRejected || len(observation.PassedChecks) != rejectedPassed || observation.ProofClass != "" {
			t.Fatalf("original project failure disappeared or supplied current CWI proof: stages=%d expected=%d outcome=%s passed=%d known=%t exit=%d", len(conjunction.Stages), expectedFailureStages, receipt.Outcome, len(observation.PassedChecks), conjunction.Stages[failedStage].KnownFailure, conjunction.Stages[failedStage].ExitCode)
		}
		if !accepted && !buildFailure && repairSources == 0 && protocol == "shell/go-test-json/project-multi-failure-behavior" && (conjunction.Stages[2].DiagnosticSourceRef != "" || len(conjunction.Stages[2].BehaviorTargetRefs) != 0 || len(conjunction.BehaviorTargetRefs) != 0 || receipt.Feedback.OriginalDiagnostic != nil && receipt.Feedback.OriginalDiagnostic.ValidationFailureObservation != nil) {
			t.Fatal("unobserved adjacent failure obtained source-specific repair authority")
		}
		if !accepted && repairSources != 0 {
			if receipt.Feedback == nil || receipt.Feedback.OriginalDiagnostic == nil || receipt.Feedback.OriginalDiagnostic.ValidationFailureObservation == nil || !reflect.DeepEqual(conjunction.BehaviorTargetRefs, repairTargets) {
				t.Fatalf("real multi-source diagnostic or implementation attribution missing: got=%v want=%v", conjunction.BehaviorTargetRefs, repairTargets)
			}
			if directOriginStage3 {
				stage := conjunction.Stages[failedStage]
				if stage.DiagnosticSourceRef == "" || stage.DiagnosticOriginStageID != stage.Identity.ID || stage.DiagnosticIsolationRef != "" || len(stage.BehaviorTargetRefs) == 0 {
					t.Fatal("direct_origin Stage 3 diagnostic lost exact attribution or isolation provenance")
				}
			} else {
				for _, stage := range conjunction.Stages[failedStage+1:] {
					if stage.DiagnosticSourceRef == "" || len(stage.BehaviorTargetRefs) == 0 {
						t.Fatal("diagnostic source borrowed aggregate coverage")
					}
				}
			}
		}
		var dispatchID string
		var original *runtime.RuntimeOperationExecutionRequest
		for _, dispatch := range record.CompletedDispatches {
			for _, execution := range dispatch.OperationExecutions {
				if execution.ExecutionKey == receipt.ExecutionKey && execution.Fence == receipt.Fence && execution.OwnerReceiptHash == runtimecontract.StableRuntimeOperationReceiptHash(receipt) {
					dispatchID = dispatch.ID
					for _, catalog := range dispatch.OperationAdmissibilities {
						if catalog.SnapshotID != execution.AdmissibilitySnapshotID || catalog.AcquisitionBinding != execution.AcquisitionBinding || catalog.OwnerModuleID != runtimecontract.RuntimeModuleShell {
							continue
						}
						for _, observed := range dispatch.OperationAdmissibilityObservations {
							if observed.ContentHash != catalog.SnapshotID || observed.PrerequisiteID != catalog.PrerequisiteID || observed.OwnerModuleID != catalog.OwnerModuleID {
								continue
							}
							for _, entry := range dispatch.Candidate.Validation.Operations {
								if entry.Operation.ID != receipt.OperationID {
									continue
								}
								for _, surface := range catalog.ValidationSurfaces {
									for _, binding := range surface.ProofRequirementBindings {
										if binding.ValidationRecipeID != observation.RecipeID {
											continue
										}
										catalogCopy, observationCopy := catalog.Clone(), observed.Normalized()
										original = &runtime.RuntimeOperationExecutionRequest{WorkspaceID: record.Facts.WorkspaceID, RunID: record.Facts.RunID, DispatchID: dispatch.ID, Transaction: dispatch.Transaction, Operation: entry.Operation, Execution: execution, EvidenceKind: runtimecontract.EvidenceKindValidation, TargetRole: dispatch.FocusTargetRole, EvidencePolicies: record.Facts.Activation.EvidencePolicies, ValidationRecipes: dispatch.ValidationRecipes, ValidationScopeTargetRefs: catalog.TargetRefs, ValidationProofBinding: binding.Clone(), OwnerCatalog: &catalogCopy, OwnerCatalogObservation: &observationCopy}
									}
								}
							}
						}
					}
					for _, binding := range dispatch.CoverageBindings {
						proof, found := runtimecontract.CoverageEvidenceProofForKind(binding, runtimecontract.EvidenceKindValidation)
						if !found {
							continue
						}
						for _, check := range proof.ValidationCheckAttestations {
							if check.ExecutionStagesHash != conjunction.RequiredStagesHash || accepted && !runtimecontract.RuntimeValidationAttestationPassed(*observation, check) {
								t.Fatal("actual receipt did not satisfy exact sealed stage mapping")
							}
						}
					}
				}
			}
		}
		if dispatchID == "" || original == nil {
			t.Fatal("receipt has no original persisted execution authority")
		}
		duplicate, err := (eventRuntimeOperationExecutor{hub: hub}).ExecuteRuntimeOperation(ctx, *original)
		if err != nil || !runtimecontract.SameRuntimeOperationReceipt(duplicate.Receipt, receipt) {
			t.Fatalf("actual owner duplicate did not replay original receipt: %v", err)
		}
		facts := record.Facts.Evidence.Accepted
		if !accepted {
			facts = record.Facts.Evidence.Rejected
		}
		matched := false
		for _, fact := range facts {
			if fact.DispatchID == dispatchID && fact.OperationID == receipt.OperationID && reflect.DeepEqual(fact.Validation, observation) {
				matched = true
			}
		}
		if !matched {
			t.Fatal("judged EvidenceFact lost original conjunction/storage identity")
		}
		for _, stage := range conjunction.Stages {
			for _, stream := range []string{"stdout", "stderr"} {
				identity := stage.Stdout
				if stream == "stderr" {
					identity = stage.Stderr
				}
				command := shellevents.QueryRuntimeValidationRawOutputCommand{WorkspaceID: record.Facts.WorkspaceID, RunID: record.Facts.RunID, DispatchID: dispatchID, OperationID: receipt.OperationID, ExecutionKey: receipt.ExecutionKey, Fence: receipt.Fence, SourceReceiptHash: runtimecontract.StableRuntimeOperationReceiptHash(receipt), StageID: stage.Identity.ID, Stream: stream}
				response := hub.Send(magicevent.NewEventWithContext(shellevents.TopicQueryRuntimeValidationRawOutput, ModuleID, runtimecontract.RuntimeModuleShell, magicevent.NewHeader(), ctx, command))
				if response == nil {
					t.Fatal("missing actual owner raw response")
				}
				data, err := response.Get()
				value, ok := data.(shellevents.QueryRuntimeValidationRawOutputResult)
				if err != nil || !ok || value.ValidateFor(command) != nil || !reflect.DeepEqual(value.Identity, identity) {
					t.Fatalf("actual raw identity mismatch: %v", err)
				}
				raw := append([]byte(nil), value.Raw...)
				for int64(len(raw)) < identity.SavedBytes {
					command.Offset = int64(len(raw))
					response := hub.Send(magicevent.NewEventWithContext(shellevents.TopicQueryRuntimeValidationRawOutput, ModuleID, runtimecontract.RuntimeModuleShell, magicevent.NewHeader(), ctx, command))
					if response == nil {
						t.Fatal("missing raw chunk")
					}
					data, err := response.Get()
					next, ok := data.(shellevents.QueryRuntimeValidationRawOutputResult)
					if err != nil || !ok || next.ValidateFor(command) != nil || !reflect.DeepEqual(next.Identity, identity) || next.SavedSHA256 != value.SavedSHA256 {
						t.Fatal("chunk drift", err)
					}
					raw = append(raw, next.Raw...)
				}
				digest := sha256.Sum256(raw)
				if int64(len(raw)) != identity.Bytes || hex.EncodeToString(digest[:]) != identity.SHA256 {
					t.Fatal("actual stage output bytes/hash were not preserved")
				}
				command.Fence++
				if rejected := hub.Send(magicevent.NewEventWithContext(shellevents.TopicQueryRuntimeValidationRawOutput, ModuleID, runtimecontract.RuntimeModuleShell, magicevent.NewHeader(), ctx, command)); rejected == nil || rejected.Error() == nil {
					t.Fatal("wrong original fence read raw output")
				}
			}
		}
	}
	if repairSources != 0 || buildFailure {
		if count != 2 || acceptedCount != 1 || rejectedCount != 1 {
			t.Fatalf("repair must retain one rejected original and one fresh accepted all-of receipt: %d/%d/%d", count, acceptedCount, rejectedCount)
		}
	} else if count != expectedReceipts || success && (acceptedCount != expectedReceipts || rejectedCount != 0) || !success && (acceptedCount != 0 || rejectedCount != expectedReceipts) {
		t.Fatalf("expected %d exact conjunction receipts (success=%t), got total/accepted/rejected %d/%d/%d", expectedReceipts, success, count, acceptedCount, rejectedCount)
	}
	after, err := module.loadRuntime(ctx, record.Facts.WorkspaceID, record.Facts.RunID)
	if err != nil || !reflect.DeepEqual(before, after) {
		t.Fatal("raw queries changed persisted Runtime authority or budget")
	}
}
