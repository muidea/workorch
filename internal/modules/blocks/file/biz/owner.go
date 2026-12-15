package file

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	cd "github.com/muidea/magicCommon/def"
	magicevent "github.com/muidea/magicCommon/event"
	"github.com/muidea/magicCommon/task"
	basebiz "github.com/muidea/workorch/internal/modules/base/biz"
	modulecommon "github.com/muidea/workorch/internal/modules/blocks/file/pkg/common"
	fileevents "github.com/muidea/workorch/internal/modules/blocks/file/pkg/events"
	orchestratorevents "github.com/muidea/workorch/internal/modules/kernel/orchestrator/pkg/events"
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/workorcheventpayload"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

const ModuleID = modulecommon.ModuleID
const StepKindList = modulecommon.StepKindList
const StepKindRead = modulecommon.StepKindRead
const StepKindEdit = modulecommon.StepKindEdit
const StepKindWrite = modulecommon.StepKindWrite
const StepKindPatchApply = modulecommon.StepKindPatchApply
const StepKindPatchPreview = modulecommon.StepKindPatchPreview
const StepKindPatchRevert = modulecommon.StepKindPatchRevert

type Biz struct {
	mutationResultLocks         [64]sync.Mutex
	preparationInitializationMu sync.Mutex
	basebiz.Base
	runtimeAdapter   *RuntimeAdapter
	started          bool
	subscriptions    []ownerSubscription
	lifecycle        basebiz.Lifecycle
	shutdownMu       sync.Mutex
	releasing        bool
	released         bool
	preparationEpoch string
}

type Dependencies struct {
	EventHub          magicevent.Hub
	BackgroundRoutine task.BackgroundRoutine
}

func New(eventHub magicevent.Hub, backgroundRoutine task.BackgroundRoutine) (*Biz, error) {
	if eventHub == nil {
		return nil, common.ErrInvalidArgument
	}
	return &Biz{
		Base:             basebiz.New(modulecommon.ModuleID, eventHub, backgroundRoutine),
		runtimeAdapter:   NewRuntimeAdapter(),
		preparationEpoch: "file-preparation-epoch:" + rand.Text(),
	}, nil
}

func NewWithDependencies(deps Dependencies) (*Biz, error) {
	return New(deps.EventHub, deps.BackgroundRoutine)
}

func (m *Biz) Start() error {
	if m == nil || m.runtimeAdapter == nil || m.EventHub() == nil {
		return common.ErrInvalidArgument
	}
	leave, err := m.enterOwner(false)
	if err != nil {
		return err
	}
	defer leave()
	if m.started {
		return nil
	}
	if len(m.subscriptions) != 0 {
		return common.ErrConflict
	}
	for _, entry := range []struct {
		topic   string
		handler magicevent.ObserverFunc
		matched bool
	}{
		{fileevents.TopicAcquireTargetSnapshot, m.handleAcquireTargetSnapshot, true},
		{fileevents.TopicAcquireRuntimeTargetSelection, m.handleAcquireRuntimeTargetSelection, true},
		{fileevents.TopicAcquireWorkspaceManifest, m.handleAcquireWorkspaceManifest, true},
		{fileevents.TopicConfirmRuntimeRepairSurface, m.handleConfirmRuntimeRepairSurface, true},
		{fileevents.TopicAcquireAuthoringResources, m.handleAcquireAuthoringResource, false},
		{fileevents.TopicVerifyAuthoringResource, m.handleVerifyAuthoringResource, false},
		{fileevents.TopicObservePreparationDirectories, m.handleObservePreparationDirectories, false},
		{fileevents.TopicObservePreparationResources, m.handleObservePreparationResources, false},
		{fileevents.TopicObservePreparationManagedConfigs, m.handleObservePreparationManagedConfigs, false},
		{fileevents.TopicReobservePreparationFiles, m.handleReobservePreparationFiles, false},
		{fileevents.TopicInitializePreparationResources, m.handleInitializePreparationResources, false},
		{fileevents.TopicQueryPreparationEpoch, m.handleQueryPreparationEpoch, false},
		{fileevents.TopicAcquireRuntimeCapabilities, m.handleRuntimeCapabilities, false},
		{fileevents.TopicAcquireRuntimeOperationAdmissibility, m.handleRuntimeOperationAdmissibility, false},
		{fileevents.TopicValidateRuntimeOperationCandidateConformance, m.handleRuntimeOperationCandidateConformance, false},
		{fileevents.TopicProbeRuntimeOperationFeasibility, m.handleRuntimeOperationFeasibility, false},
		{fileevents.TopicProbeRuntimeSemanticProofFeasibility, m.handleRuntimeSemanticProofFeasibility, false},
		{fileevents.TopicQueryRuntimeCWIReconciliation, m.handleRuntimeCWIReconciliationQuery, false},
		{fileevents.TopicQueryRuntimeFileReadDependencies, m.handleRuntimeFileReadDependenciesQuery, false},
		{fileevents.TopicExecuteFileListOperation, m.handleFileListOperation, false},
		{fileevents.TopicExecuteFileReadOperation, m.handleFileReadOperation, false},
		{fileevents.TopicExecuteFileEditOperation, m.handleFileEditOperation, false},
		{fileevents.TopicDeliverMutationResult, m.handleDeliverMutationResult, false},
		{fileevents.TopicExecuteFileWriteOperation, m.handleFileWriteOperation, false},
		{fileevents.TopicExecutePatchApplyOperation, m.handlePatchApplyOperation, false},
		{fileevents.TopicExecutePatchPreviewOperation, m.handlePatchPreviewOperation, false},
	} {
		if err := m.subscribeOwner(entry.topic, entry.handler, entry.matched); err != nil {
			return err
		}
	}
	m.started = true
	return nil
}

func (m *Biz) Teardown(ctx context.Context) error {
	if m == nil {
		return nil
	}
	m.BeginShutdown(ctx)
	if err := m.Quiesce(ctx); err != nil {
		return err
	}
	m.shutdownMu.Lock()
	if m.releasing {
		m.shutdownMu.Unlock()
		return common.ErrConflict
	}
	m.releasing = true
	m.shutdownMu.Unlock()
	defer func() { m.shutdownMu.Lock(); m.releasing = false; m.shutdownMu.Unlock() }()
	if err := m.Quiesce(ctx); err != nil {
		return err
	}
	for len(m.subscriptions) > 0 {
		if err := ctx.Err(); err != nil {
			return err
		}
		last := len(m.subscriptions) - 1
		entry := m.subscriptions[last]
		var err error
		if entry.matched {
			err = m.UnsubscribeMatchedFuncChecked(ModuleID+"/prerequisite", entry.topic)
		} else {
			err = m.UnsubscribeFuncChecked(entry.topic)
		}
		if err != nil {
			return err
		}
		m.subscriptions = m.subscriptions[:last]
	}
	m.runtimeAdapter = nil
	m.started = false
	m.shutdownMu.Lock()
	m.released = true
	m.shutdownMu.Unlock()
	return nil
}

func (m *Biz) handleFileListOperation(event magicevent.Event, result magicevent.Result) {
	if result == nil {
		return
	}
	if event == nil {
		setPrerequisiteError(result, common.ErrInvalidArgument)
		return
	}
	command, ok := event.Data().(fileevents.ExecuteFileListOperationCommand)
	if !ok || m.runtimeAdapter == nil {
		setPrerequisiteError(result, common.ErrInvalidArgument)
		return
	}
	operation, err := validateSealedRuntimeFileOperation(event, command.RuntimeOperationExecutionContext, command.SealedOperation, runtimecontract.StepKindFileList)
	if err != nil {
		setPrerequisiteError(result, err)
		return
	}
	data, err := fileevents.FileListOperationDataFromRuntimeOperation(operation)
	if err != nil {
		setPrerequisiteError(result, err)
		return
	}
	if receipt, found, err := m.queryRuntimeOperationReceipt(event.Context(), command.WorkspaceID, command.RunID, command.DispatchID, command.OperationID, command.Execution); err != nil {
		setPrerequisiteError(result, err)
		return
	} else if found {
		result.Set(fileevents.ExecuteOperationResult{Receipt: receipt}, nil)
		return
	}
	leaveFresh, admissionErr := m.enterOwner(false)
	if admissionErr != nil {
		setPrerequisiteError(result, admissionErr)
		return
	}
	defer leaveFresh()
	operationResult, executeErr := m.runtimeAdapter.ListFiles(FileListRequest{
		WorkspaceDirectory: command.WorkspaceDeliverableDirectory, Path: data.Path,
		Recursive: data.Recursive, MaxEntries: data.MaxEntries,
	})
	status := runtimeOperationStatus(executeErr)
	evidence := operationResult.Evidence
	var failure *runtimecontract.FailureFact
	if executeErr != nil {
		failure = orchestratorevents.RuntimeOperationFailure(command.Transaction, runtimecontract.StepKindFileList, operationResult.FailureCode, operationResult.FailureMessage, command.TargetRefs)
	}
	receipt := m.newRuntimeOperationReceipt(command.Execution, command.OperationID, status, command.TargetRefs, evidence, failure, nil, fileReadOnlyReceiptObservation())
	committed, err := m.commitRuntimeOperationReceipt(event.Context(), command.WorkspaceID, command.RunID, command.Transaction.AuthoritySnapshotID, command.DispatchID, command.Execution, receipt)
	if err != nil {
		setPrerequisiteError(result, err)
		return
	}
	result.Set(fileevents.ExecuteOperationResult{Receipt: committed}, nil)
}

func (m *Biz) handleFileReadOperation(event magicevent.Event, result magicevent.Result) {
	if result == nil {
		return
	}
	if event == nil {
		setPrerequisiteError(result, common.ErrInvalidArgument)
		return
	}
	command, ok := event.Data().(fileevents.ExecuteFileReadOperationCommand)
	if !ok || m.runtimeAdapter == nil {
		setPrerequisiteError(result, common.ErrInvalidArgument)
		return
	}
	operation, err := validateSealedRuntimeFileOperation(event, command.RuntimeOperationExecutionContext, command.SealedOperation, runtimecontract.StepKindFileRead)
	if err != nil {
		setPrerequisiteError(result, err)
		return
	}
	data, err := fileevents.FileReadOperationDataFromRuntimeOperation(operation)
	if err != nil {
		setPrerequisiteError(result, err)
		return
	}
	if receipt, found, err := m.queryRuntimeOperationReceipt(event.Context(), command.WorkspaceID, command.RunID, command.DispatchID, command.OperationID, command.Execution); err != nil {
		setPrerequisiteError(result, err)
		return
	} else if found {
		result.Set(fileevents.ExecuteOperationResult{Receipt: receipt}, nil)
		return
	}
	leaveFresh, admissionErr := m.enterOwner(false)
	if admissionErr != nil {
		setPrerequisiteError(result, admissionErr)
		return
	}
	defer leaveFresh()
	if command.Transaction.DefinitionRevision == "" || command.Transaction.DefinitionRevision != strings.TrimSpace(command.Transaction.DefinitionRevision) {
		setPrerequisiteError(result, common.ErrInvalidArgument)
		return
	}
	operationResult, executeErr := m.runtimeAdapter.ReadFile(event.Context(), FileReadRequest{
		WorkspaceDirectory: command.WorkspaceDeliverableDirectory, Path: data.Path, Optional: data.Optional,
		MaxBytes: data.MaxBytes, StartLine: data.StartLine, EndLine: data.EndLine,
	})
	status := runtimeOperationStatus(executeErr)
	evidence := operationResult.Evidence
	if executeErr == nil && operationResult.Exists {
		dependencies, dependencyErr := fileReadOwnerDependencies(command, operationResult, data.StartLine, data.EndLine, data.MaxBytes)
		if dependencyErr != nil {
			setPrerequisiteError(result, dependencyErr)
			return
		}
		evidence.OwnerRevisionSet = &dependencies
	}
	var failure *runtimecontract.FailureFact
	if executeErr != nil {
		failure = orchestratorevents.RuntimeOperationFailure(command.Transaction, runtimecontract.StepKindFileRead, operationResult.FailureCode, operationResult.FailureMessage, command.TargetRefs)
	}
	receipt := m.newRuntimeOperationReceipt(command.Execution, command.OperationID, status, command.TargetRefs, evidence, failure, nil, fileReadOnlyReceiptObservation())
	committed, err := m.commitRuntimeOperationReceipt(event.Context(), command.WorkspaceID, command.RunID, command.Transaction.AuthoritySnapshotID, command.DispatchID, command.Execution, receipt)
	if err != nil {
		setPrerequisiteError(result, err)
		return
	}
	result.Set(fileevents.ExecuteOperationResult{Receipt: committed}, nil)
}

func (m *Biz) handleFileEditOperation(event magicevent.Event, result magicevent.Result) {
	if result == nil {
		return
	}
	if event == nil {
		setPrerequisiteError(result, common.ErrInvalidArgument)
		return
	}
	command, ok := event.Data().(fileevents.ExecuteFileEditOperationCommand)
	if !ok || m.runtimeAdapter == nil {
		setPrerequisiteError(result, common.ErrInvalidArgument)
		return
	}
	operation, err := validateSealedRuntimeFileOperation(event, command.RuntimeOperationExecutionContext, command.SealedOperation, runtimecontract.StepKindFileEdit)
	if err != nil {
		setPrerequisiteError(result, err)
		return
	}
	data, err := fileevents.FileEditOperationDataFromRuntimeOperation(operation)
	if err != nil {
		setPrerequisiteError(result, err)
		return
	}
	if receipt, found, err := m.queryRuntimeOperationReceipt(event.Context(), command.WorkspaceID, command.RunID, command.DispatchID, command.OperationID, command.Execution); err != nil {
		setPrerequisiteError(result, err)
		return
	} else if found {
		result.Set(fileevents.ExecuteOperationResult{Receipt: receipt}, nil)
		return
	}
	leaveFresh, admissionErr := m.enterOwner(false)
	if admissionErr != nil {
		setPrerequisiteError(result, admissionErr)
		return
	}
	defer leaveFresh()
	if command.Transaction.DefinitionRevision == "" || command.Transaction.DefinitionRevision != strings.TrimSpace(command.Transaction.DefinitionRevision) {
		setPrerequisiteError(result, common.ErrInvalidArgument)
		return
	}
	if err := validateFileReplayProof(command.Execution.ReplayProof, command.OperationID, data.Path); err != nil {
		setPrerequisiteError(result, err)
		return
	}
	unlockResult := m.lockMutationResult(command.RuntimeOperationExecutionContext)
	defer unlockResult()
	store, saved, completed, deliveryErr := m.prepareMutationResult(event.Context(), command.ResultDeliveryProtocolRef, command.RuntimeOperationExecutionContext, operation)
	if setPrerequisiteError(result, deliveryErr) {
		return
	}
	if store != nil {
		defer store.close()
	}
	if completed {
		result.Set(fileevents.ExecuteOperationResult{Receipt: saved}, nil)
		return
	}
	beforeWorkspaceRevision := m.workspaceTreeRevision(command.WorkspaceDeliverableDirectory)
	patchRequest := PatchApplyRequest{
		WorkspaceDirectory: command.WorkspaceDeliverableDirectory,
		TargetRef:          data.Path, PatchType: patchTypeTextReplace,
		OldText: data.OldText, NewText: data.NewText, NewTextPresent: true,
		BaseHash: data.BaseHash, Occurrence: data.Occurrence,
		ApprovalGranted: fileApprovalGranted(command.Execution, data.Path, runtimecontract.StepKindFileEdit),
		ReplayProof:     command.Execution.ReplayProof,
	}
	operationResult, executeErr := m.submitEffectInternalEvent(effectInternalEvent{Kind: effectInternalEventApplyPatch, Patch: &patchRequest})
	if store != nil {
		raw, _ := json.Marshal(struct {
			Result              RuntimeFileOperationResult
			Read, Postcondition *filePatchReadObservation
			Error               []byte
		}{operationResult, operationResult.patchRead, operationResult.patchPostcondition, errorBytes(executeErr)})
		if _, saveErr := store.write("effect.json", raw); saveErr != nil {
			setPrerequisiteError(result, mutationDeliveryFailure(store, command.RuntimeOperationExecutionContext, "effect_result_save", saveErr))
			return
		}
	}
	status := runtimeOperationStatus(executeErr)
	evidence := fileOperationEvidence(operationResult)
	dependencies, dependencyErr := filePatchOwnerDependencies(command.RuntimeOperationExecutionContext, operation, operationResult.patchRead)
	if dependencyErr != nil {
		setPrerequisiteError(result, mutationDeliveryFailure(store, command.RuntimeOperationExecutionContext, "dependencies", dependencyErr))
		return
	}
	evidence.OwnerRevisionSet = dependencies
	evidence.ApplicabilityDependencies, dependencyErr = filePatchApplicabilityDependencies(command.RuntimeOperationExecutionContext, operation, operationResult.patchPostcondition)
	if dependencyErr != nil {
		setPrerequisiteError(result, mutationDeliveryFailure(store, command.RuntimeOperationExecutionContext, "dependencies", dependencyErr))
		return
	}
	var failure *runtimecontract.FailureFact
	if executeErr != nil {
		failure = orchestratorevents.RuntimeOperationFailure(command.Transaction, runtimecontract.StepKindFileEdit, operationResult.FailureCode, operationResult.FailureMessage, operationResult.TargetRefs)
	}
	var governance *runtimecontract.RuntimeGovernanceRequirement
	if failure != nil && failure.Code == "approval_required" {
		governance = fileApprovalRequirement(data.Path, failure.Message, runtimecontract.StepKindFileEdit)
	}
	receipt := m.newRuntimeOperationReceipt(command.Execution, command.OperationID, status, operationResult.TargetRefs, evidence, failure, governance, fileMutationReceiptObservation(command.WorkspaceDeliverableDirectory, operationResult.TargetRefs, status, operationResult, beforeWorkspaceRevision))
	committed, err := m.commitMutationResult(event.Context(), store, command.RuntimeOperationExecutionContext, receipt)
	if err != nil {
		setPrerequisiteError(result, err)
		return
	}
	result.Set(fileevents.ExecuteOperationResult{Receipt: committed}, nil)
}

func (m *Biz) handleFileWriteOperation(event magicevent.Event, result magicevent.Result) {
	if result == nil {
		return
	}
	if event == nil {
		setPrerequisiteError(result, common.ErrInvalidArgument)
		return
	}
	command, ok := event.Data().(fileevents.ExecuteFileWriteOperationCommand)
	if !ok || m.runtimeAdapter == nil {
		setPrerequisiteError(result, common.ErrInvalidArgument)
		return
	}
	operation, err := validateSealedRuntimeFileOperation(event, command.RuntimeOperationExecutionContext, command.SealedOperation, runtimecontract.StepKindFileWrite)
	if err != nil {
		setPrerequisiteError(result, err)
		return
	}
	data, err := fileevents.FileWriteOperationDataFromRuntimeOperation(operation)
	if err != nil {
		setPrerequisiteError(result, err)
		return
	}
	if receipt, found, err := m.queryRuntimeOperationReceipt(event.Context(), command.WorkspaceID, command.RunID, command.DispatchID, command.OperationID, command.Execution); err != nil {
		setPrerequisiteError(result, err)
		return
	} else if found {
		result.Set(fileevents.ExecuteOperationResult{Receipt: receipt}, nil)
		return
	}
	leaveFresh, admissionErr := m.enterOwner(false)
	if admissionErr != nil {
		setPrerequisiteError(result, admissionErr)
		return
	}
	defer leaveFresh()
	if command.Transaction.DefinitionRevision == "" || command.Transaction.DefinitionRevision != strings.TrimSpace(command.Transaction.DefinitionRevision) {
		setPrerequisiteError(result, common.ErrInvalidArgument)
		return
	}
	if err := validateFileReplayProof(command.Execution.ReplayProof, command.OperationID, data.TargetRef); err != nil {
		setPrerequisiteError(result, err)
		return
	}
	unlockResult := m.lockMutationResult(command.RuntimeOperationExecutionContext)
	defer unlockResult()
	store, saved, completed, deliveryErr := m.prepareMutationResult(event.Context(), command.ResultDeliveryProtocolRef, command.RuntimeOperationExecutionContext, operation)
	if setPrerequisiteError(result, deliveryErr) {
		return
	}
	if store != nil {
		defer store.close()
	}
	if completed {
		result.Set(fileevents.ExecuteOperationResult{Receipt: saved}, nil)
		return
	}
	beforeWorkspaceRevision := m.workspaceTreeRevision(command.WorkspaceDeliverableDirectory)
	patchRequest := PatchApplyRequest{
		WorkspaceDirectory: command.WorkspaceDeliverableDirectory,
		TargetRef:          data.TargetRef, PatchType: patchTypeFileWrite,
		Content: data.Content, ContentPresent: data.ContentPresent,
		CreateOnly:      true,
		ApprovalGranted: fileApprovalGranted(command.Execution, data.TargetRef, runtimecontract.StepKindFileWrite),
		ReplayProof:     command.Execution.ReplayProof,
	}
	operationResult, executeErr := m.submitEffectInternalEvent(effectInternalEvent{Kind: effectInternalEventApplyPatch, Patch: &patchRequest})
	if store != nil {
		raw, _ := json.Marshal(struct {
			Result              RuntimeFileOperationResult
			Read, Postcondition *filePatchReadObservation
			Error               []byte
		}{operationResult, operationResult.patchRead, operationResult.patchPostcondition, errorBytes(executeErr)})
		if _, saveErr := store.write("effect.json", raw); saveErr != nil {
			setPrerequisiteError(result, mutationDeliveryFailure(store, command.RuntimeOperationExecutionContext, "effect_result_save", saveErr))
			return
		}
	}
	status := runtimeOperationStatus(executeErr)
	evidence := fileOperationEvidence(operationResult)
	dependencies, dependencyErr := filePatchOwnerDependencies(command.RuntimeOperationExecutionContext, operation, operationResult.patchRead)
	if dependencyErr != nil {
		setPrerequisiteError(result, mutationDeliveryFailure(store, command.RuntimeOperationExecutionContext, "dependencies", dependencyErr))
		return
	}
	evidence.OwnerRevisionSet = dependencies
	evidence.ApplicabilityDependencies, dependencyErr = filePatchApplicabilityDependencies(command.RuntimeOperationExecutionContext, operation, operationResult.patchPostcondition)
	if dependencyErr != nil {
		setPrerequisiteError(result, mutationDeliveryFailure(store, command.RuntimeOperationExecutionContext, "dependencies", dependencyErr))
		return
	}
	var failure *runtimecontract.FailureFact
	if executeErr != nil {
		failure = orchestratorevents.RuntimeOperationFailure(command.Transaction, runtimecontract.StepKindFileWrite, operationResult.FailureCode, operationResult.FailureMessage, operationResult.TargetRefs)
	}
	var governance *runtimecontract.RuntimeGovernanceRequirement
	if failure != nil && failure.Code == "approval_required" {
		governance = fileApprovalRequirement(data.TargetRef, failure.Message, runtimecontract.StepKindFileWrite)
	}
	receipt := m.newRuntimeOperationReceipt(command.Execution, command.OperationID, status, operationResult.TargetRefs, evidence, failure, governance, fileMutationReceiptObservation(command.WorkspaceDeliverableDirectory, operationResult.TargetRefs, status, operationResult, beforeWorkspaceRevision))
	committed, err := m.commitMutationResult(event.Context(), store, command.RuntimeOperationExecutionContext, receipt)
	if err != nil {
		setPrerequisiteError(result, err)
		return
	}
	result.Set(fileevents.ExecuteOperationResult{Receipt: committed}, nil)
}

func (m *Biz) handlePatchApplyOperation(event magicevent.Event, result magicevent.Result) {
	if result == nil {
		return
	}
	if event == nil {
		setPrerequisiteError(result, common.ErrInvalidArgument)
		return
	}
	command, ok := event.Data().(fileevents.ExecutePatchApplyOperationCommand)
	if !ok || m.runtimeAdapter == nil {
		setPrerequisiteError(result, common.ErrInvalidArgument)
		return
	}
	operation, err := validateSealedRuntimeFileOperation(event, command.RuntimeOperationExecutionContext, command.SealedOperation, runtimecontract.RuntimeBlockKindPatchApply)
	if err != nil {
		setPrerequisiteError(result, err)
		return
	}
	data, err := fileevents.PatchApplyOperationDataFromRuntimeOperation(operation)
	if err != nil {
		setPrerequisiteError(result, err)
		return
	}
	if receipt, found, err := m.queryRuntimeOperationReceipt(event.Context(), command.WorkspaceID, command.RunID, command.DispatchID, command.OperationID, command.Execution); err != nil {
		setPrerequisiteError(result, err)
		return
	} else if found {
		result.Set(fileevents.ExecuteOperationResult{Receipt: receipt}, nil)
		return
	}
	leaveFresh, admissionErr := m.enterOwner(false)
	if admissionErr != nil {
		setPrerequisiteError(result, admissionErr)
		return
	}
	defer leaveFresh()
	if command.Transaction.DefinitionRevision == "" || command.Transaction.DefinitionRevision != strings.TrimSpace(command.Transaction.DefinitionRevision) {
		setPrerequisiteError(result, common.ErrInvalidArgument)
		return
	}
	if err := validateFileReplayProof(command.Execution.ReplayProof, command.OperationID, data.TargetRef); err != nil {
		setPrerequisiteError(result, err)
		return
	}
	unlockResult := m.lockMutationResult(command.RuntimeOperationExecutionContext)
	defer unlockResult()
	store, saved, completed, deliveryErr := m.prepareMutationResult(event.Context(), command.ResultDeliveryProtocolRef, command.RuntimeOperationExecutionContext, operation)
	if setPrerequisiteError(result, deliveryErr) {
		return
	}
	if store != nil {
		defer store.close()
	}
	if completed {
		result.Set(fileevents.ExecuteOperationResult{Receipt: saved}, nil)
		return
	}
	beforeWorkspaceRevision := m.workspaceTreeRevision(command.WorkspaceDeliverableDirectory)
	patchRequest := PatchApplyRequest{
		WorkspaceDirectory: command.WorkspaceDeliverableDirectory,
		TargetRef:          data.TargetRef, PatchType: data.PatchType,
		Content: data.Content, ContentPresent: data.ContentPresent,
		Diff: data.Diff, OldText: data.OldText, NewText: data.NewText, NewTextPresent: data.NewTextPresent,
		BaseHash: data.BaseHash, Occurrence: data.Occurrence,
		CoverageTargets: data.CoverageTargets, Summary: data.Summary,
		ApprovalGranted: fileApprovalGranted(command.Execution, data.TargetRef, runtimecontract.RuntimeBlockKindPatchApply),
		ReplayProof:     command.Execution.ReplayProof,
	}
	operationResult, executeErr := m.submitEffectInternalEvent(effectInternalEvent{Kind: effectInternalEventApplyPatch, Patch: &patchRequest})
	if store != nil {
		raw, _ := json.Marshal(struct {
			Result              RuntimeFileOperationResult
			Read, Postcondition *filePatchReadObservation
			Error               []byte
		}{operationResult, operationResult.patchRead, operationResult.patchPostcondition, errorBytes(executeErr)})
		if _, saveErr := store.write("effect.json", raw); saveErr != nil {
			setPrerequisiteError(result, mutationDeliveryFailure(store, command.RuntimeOperationExecutionContext, "effect_result_save", saveErr))
			return
		}
	}
	status := runtimeOperationStatus(executeErr)
	evidence := fileOperationEvidence(operationResult)
	dependencies, dependencyErr := filePatchOwnerDependencies(command.RuntimeOperationExecutionContext, operation, operationResult.patchRead)
	if dependencyErr != nil {
		setPrerequisiteError(result, mutationDeliveryFailure(store, command.RuntimeOperationExecutionContext, "dependencies", dependencyErr))
		return
	}
	evidence.OwnerRevisionSet = dependencies
	evidence.ApplicabilityDependencies, dependencyErr = filePatchApplicabilityDependencies(command.RuntimeOperationExecutionContext, operation, operationResult.patchPostcondition)
	if dependencyErr != nil {
		setPrerequisiteError(result, mutationDeliveryFailure(store, command.RuntimeOperationExecutionContext, "dependencies", dependencyErr))
		return
	}
	var failure *runtimecontract.FailureFact
	if executeErr != nil {
		failure = orchestratorevents.RuntimeOperationFailure(command.Transaction, runtimecontract.RuntimeBlockKindPatchApply, operationResult.FailureCode, operationResult.FailureMessage, operationResult.TargetRefs)
	}
	var governance *runtimecontract.RuntimeGovernanceRequirement
	if failure != nil && failure.Code == "approval_required" {
		governance = fileApprovalRequirement(data.TargetRef, failure.Message, runtimecontract.RuntimeBlockKindPatchApply)
	}
	receipt := m.newRuntimeOperationReceipt(command.Execution, command.OperationID, status, operationResult.TargetRefs, evidence, failure, governance, fileMutationReceiptObservation(command.WorkspaceDeliverableDirectory, operationResult.TargetRefs, status, operationResult, beforeWorkspaceRevision))
	committed, err := m.commitMutationResult(event.Context(), store, command.RuntimeOperationExecutionContext, receipt)
	if err != nil {
		setPrerequisiteError(result, err)
		return
	}
	result.Set(fileevents.ExecuteOperationResult{Receipt: committed}, nil)
}

func fileApprovalRequirement(targetRef, reason, requestedAction string) *runtimecontract.RuntimeGovernanceRequirement {
	return &runtimecontract.RuntimeGovernanceRequirement{
		Kind: runtimecontract.GovernanceApproval, SubjectRef: targetRef, Reason: reason,
		RequestedAction: requestedAction, RiskLevel: "high",
		AuthorizationContext: workorcheventpayload.New(
			workorcheventpayload.StringField("targetRef", strings.TrimSpace(targetRef)),
			workorcheventpayload.StringField("operationKind", strings.TrimSpace(requestedAction)),
		),
	}
}

func fileApprovalGranted(execution runtimecontract.RuntimeOperationExecutionEnvelope, targetRef, requestedAction string) bool {
	if execution.GovernanceGrant == nil {
		return false
	}
	grant := execution.GovernanceGrant.Normalized()
	targetRef = strings.TrimSpace(targetRef)
	requestedAction = strings.TrimSpace(requestedAction)
	requirement := fileApprovalRequirement(targetRef, "validated by File owner", requestedAction)
	return grant.DependencyKind == string(runtimecontract.GovernanceApproval) &&
		grant.SubjectRef == targetRef && grant.RequestedAction == requestedAction && grant.RiskLevel == "high" &&
		grant.AuthorizationHash == runtimecontract.StableRuntimeAuthorizationContextHash(requirement.AuthorizationContext)
}

func validateFileReplayProof(proof *runtimecontract.RuntimeOperationReplayProof, operationID, targetRef string) error {
	if proof == nil {
		return nil
	}
	value := proof.Normalized()
	if err := value.Validate(); err != nil {
		return err
	}
	if value.OwnerModuleID != ModuleID || value.OperationID != strings.TrimSpace(operationID) {
		return fmt.Errorf("runtime patch replay proof operation or owner mismatch")
	}
	targetRef = strings.TrimSpace(targetRef)
	if len(value.TargetRefs) != 1 || value.TargetRefs[0] != targetRef {
		return fmt.Errorf("runtime patch replay proof target mismatch")
	}
	return nil
}

func (m *Biz) handlePatchPreviewOperation(event magicevent.Event, result magicevent.Result) {
	if result == nil {
		return
	}
	if event == nil {
		setPrerequisiteError(result, common.ErrInvalidArgument)
		return
	}
	command, ok := event.Data().(fileevents.ExecutePatchPreviewOperationCommand)
	if !ok || m.runtimeAdapter == nil {
		setPrerequisiteError(result, common.ErrInvalidArgument)
		return
	}
	operation, err := validateSealedRuntimeFileOperation(event, command.RuntimeOperationExecutionContext, command.SealedOperation, runtimecontract.RuntimeBlockKindPatchPreview)
	if err != nil {
		setPrerequisiteError(result, err)
		return
	}
	data, err := fileevents.PatchPreviewOperationDataFromRuntimeOperation(operation)
	if err != nil {
		setPrerequisiteError(result, err)
		return
	}
	if receipt, found, err := m.queryRuntimeOperationReceipt(event.Context(), command.WorkspaceID, command.RunID, command.DispatchID, command.OperationID, command.Execution); err != nil {
		setPrerequisiteError(result, err)
		return
	} else if found {
		result.Set(fileevents.ExecuteOperationResult{Receipt: receipt}, nil)
		return
	}
	leaveFresh, admissionErr := m.enterOwner(false)
	if admissionErr != nil {
		setPrerequisiteError(result, admissionErr)
		return
	}
	defer leaveFresh()
	operationResult, executeErr := m.runtimeAdapter.PreviewPatch(PatchApplyRequest{
		WorkspaceDirectory: command.WorkspaceDeliverableDirectory,
		TargetRef:          data.TargetRef, PatchType: data.PatchType,
		Content: data.Content, ContentPresent: data.ContentPresent,
		Diff: data.Diff, OldText: data.OldText, NewText: data.NewText, NewTextPresent: data.NewTextPresent,
		BaseHash: data.BaseHash, Occurrence: data.Occurrence,
		CoverageTargets: data.CoverageTargets, Summary: data.Summary,
	})
	status := runtimeOperationStatus(executeErr)
	evidence := operationResult.Evidence
	var failure *runtimecontract.FailureFact
	if executeErr != nil {
		failure = orchestratorevents.RuntimeOperationFailure(command.Transaction, runtimecontract.RuntimeBlockKindPatchPreview, operationResult.FailureCode, operationResult.FailureMessage, command.TargetRefs)
	}
	receipt := m.newRuntimeOperationReceipt(command.Execution, command.OperationID, status, command.TargetRefs, evidence, failure, nil, fileReadOnlyReceiptObservation())
	committed, err := m.commitRuntimeOperationReceipt(event.Context(), command.WorkspaceID, command.RunID, command.Transaction.AuthoritySnapshotID, command.DispatchID, command.Execution, receipt)
	if err != nil {
		setPrerequisiteError(result, err)
		return
	}
	result.Set(fileevents.ExecuteOperationResult{Receipt: committed}, nil)
}

func validateSealedRuntimeFileOperation(event magicevent.Event, context runtimecontract.RuntimeOperationExecutionContext, sealed fileevents.SealedRuntimeOperation, expectedKind string) (runtimecontract.RuntimeOperation, error) {
	if event == nil || event.Source() != runtimecontract.RuntimeModuleOrchestrator {
		return runtimecontract.RuntimeOperation{}, fmt.Errorf("runtime File operation requires Orchestrator source")
	}
	if err := orchestratorevents.ValidateRuntimeOperationScope(context.WorkspaceID, context.RunID, context.DispatchID, context.Transaction, context.OperationID, context.EvidenceKind, context.WorkspaceDeliverableDirectory); err != nil {
		return runtimecontract.RuntimeOperation{}, err
	}
	return sealed.ValidateForExecution(context, expectedKind)
}

func runtimeOperationStatus(err error) runtimecontract.RuntimeOperationExecutionStatus {
	if err != nil {
		return runtimecontract.RuntimeOperationExecutionStatusRejected
	}
	return runtimecontract.RuntimeOperationExecutionStatusAccepted
}

func fileOperationEvidence(value RuntimeFileOperationResult) runtimecontract.RuntimeOperationEvidence {
	return runtimecontract.RuntimeOperationEvidence{
		Summary: value.Summary, ContentHash: value.ContentHash, EvidenceRefs: append([]string(nil), value.EvidenceRefs...),
	}
}

func (m *Biz) handleRuntimeCapabilities(event magicevent.Event, result magicevent.Result) {
	if result == nil {
		return
	}
	if !requireOrchestratorRuntimeSource(event, result) {
		return
	}
	command, ok := event.Data().(fileevents.AcquireRuntimeCapabilitiesCommand)
	if !ok {
		setPrerequisiteError(result, common.ErrInvalidArgument)
		return
	}
	response, err := fileevents.ResolveRuntimeCapabilities(command, ModuleID, modulecommon.RuntimeCapabilityKinds()...)
	if setPrerequisiteError(result, err) {
		return
	}
	result.Set(response, nil)
}

func (m *Biz) handleRuntimeOperationAdmissibility(event magicevent.Event, result magicevent.Result) {
	if result == nil {
		return
	}
	if !requireOrchestratorRuntimeSource(event, result) {
		return
	}
	command, ok := event.Data().(fileevents.AcquireRuntimeOperationAdmissibilityCommand)
	if !ok || m.runtimeAdapter == nil || command.WorkspaceID == "" || command.RunID == "" || command.AuthoritySnapshotID == "" ||
		command.PrerequisiteID == "" || command.OwnerModuleID != ModuleID || command.WorkspaceDeliverableDirectory == "" || len(command.RequiredKinds) == 0 {
		setPrerequisiteError(result, common.ErrInvalidArgument)
		return
	}
	inventory, err := m.runtimeAdapter.AcquireRuntimeOperationAdmissibility(command.WorkspaceDeliverableDirectory, command.PrerequisiteID, command.RequiredKinds, command.RequiredTargetRefs, command.MaxItems)
	if setPrerequisiteError(result, err) {
		return
	}
	observation := fileAdmissibilityObservation(command.PrerequisiteID, inventory, command.RequiredTargetRefs, m.admissibilityTargetRevisions(event.Context(), command.WorkspaceDeliverableDirectory, command.RequiredTargetRefs))
	result.Set(fileevents.AcquireRuntimeOperationAdmissibilityResult{Acquisition: runtimecontract.RuntimeOperationAdmissibilityAcquisition{WorkspaceID: command.WorkspaceID, RunID: command.RunID, AuthoritySnapshotID: command.AuthoritySnapshotID, Admissibility: inventory, Observation: observation}}, nil)
}

func (m *Biz) handleRuntimeOperationFeasibility(event magicevent.Event, result magicevent.Result) {
	if result == nil {
		return
	}
	if !requireOrchestratorRuntimeSource(event, result) {
		return
	}
	command, ok := event.Data().(fileevents.ProbeRuntimeOperationFeasibilityCommand)
	if !ok || m.runtimeAdapter == nil {
		setPrerequisiteError(result, common.ErrInvalidArgument)
		return
	}
	if err := fileevents.ValidateRuntimeOperationFeasibilityCommand(command, ModuleID); err != nil {
		setPrerequisiteError(result, err)
		return
	}
	operation := command.Operation.Normalized()
	_, structureRequired, structureErr := runtimecontract.RuntimeInputStructureConstraintForOperation(operation, command.OperationAuthorization)
	if structureErr != nil {
		setPrerequisiteError(result, structureErr)
		return
	}
	revisesInput := command.OperationAuthorization.InputRevision.TargetsInput(operation.TargetRefs)
	preparesInput := command.OperationAuthorization.InputPreparation.TargetsInput(operation.TargetRefs)
	failure, stale, replayProof, preimage, preview := m.runtimeAdapter.probeRuntimeOperationFeasibility(command.WorkspaceDeliverableDirectory, command.Admissibility, operation, command.Observation, revisesInput || preparesInput || structureRequired)
	if repair := command.OperationAuthorization.InputRepair; repair != nil && failure == nil && stale == nil && !repair.MatchesReplayProof(replayProof) {
		failure = fileOperationInfeasible(operation, "validation_input_postimage_mismatch", "candidate does not preserve the sealed validation input delta", operation.TargetRefs)
		replayProof = nil
		preimage = nil
		preview = nil
	}
	if revision := command.OperationAuthorization.InputRevision; revisesInput && failure == nil && stale == nil && !revision.MatchesReplayProof(replayProof) {
		failure = fileOperationInfeasible(operation, "validation_input_revision_preimage_mismatch", "candidate does not change the exact reviewed input", operation.TargetRefs)
		replayProof = nil
		preimage = nil
		preview = nil
	}
	if revisesInput && failure == nil && stale == nil && command.OperationAuthorization.RevertsRejectedInputRevision(replayProof) {
		failure = fileOperationInfeasible(operation, "validation_input_revision_reverts_rejected_content", "candidate reverts validation input to a previously rejected content hash", operation.TargetRefs)
		replayProof = nil
		preimage = nil
		preview = nil
	}
	if preparation := command.OperationAuthorization.InputPreparation; preparesInput && failure == nil && stale == nil && !preparation.MatchesReplayProof(replayProof) {
		failure = fileOperationInfeasible(operation, "validation_input_preparation_postimage_mismatch", "candidate does not produce a valid preparation postimage", operation.TargetRefs)
		replayProof = nil
		preimage = nil
		preview = nil
	}
	var postimage *runtimecontract.RuntimeValidationInputReviewFile
	if structureRequired && failure == nil && stale == nil && replayProof != nil {
		if preview == nil || preview.BeforeHash != replayProof.BeforeHash || preview.AfterHash != replayProof.AfterHash {
			setPrerequisiteError(result, common.ErrConflict)
			return
		}
		postimage = &runtimecontract.RuntimeValidationInputReviewFile{TargetRef: preview.TargetRef, ContentHash: preview.AfterHash, Content: preview.postimage}
	}
	prerequisiteRequest := fileOperationSnapshotPrerequisiteRequest(operation, failure, command.CurrentTargetSnapshot)
	constraintImpact := ownerFeasibilityConstraintImpact(operationAuthorizationTargetPolicy(command.OperationAuthorization), failure)
	var violation *runtimecontract.RuntimeOperationCandidateConstraintViolation
	if prerequisiteRequest == nil {
		violation = fileOperationCandidateApplicabilityViolation(operation, command.OperationAuthorization, command.Admissibility, failure)
	}
	var observation fileevents.ProbeRuntimeOperationFeasibilityResult
	var err error
	if violation != nil {
		observation, err = fileevents.NewProbeRuntimeOperationCandidateConstraintViolationResult(command, *violation)
	} else {
		category := ownerFeasibilityCategory(failure)
		if constraintImpact != "" {
			category = runtimecontract.RuntimeOwnerFeasibilityCategoryPolicyDisallowed
		}
		observation, err = fileevents.NewProbeRuntimeOperationFeasibilityResult(command, category, failure, stale, prerequisiteRequest, replayProof)
	}
	if err != nil {
		setPrerequisiteError(result, err)
		return
	}
	value := runtimecontract.RuntimeOperationFeasibilityObservation(observation)
	value.Preimage = preimage
	value.Postimage = postimage
	value.OwnerPolicy = runtimecontract.RuntimeOwnerPolicyIdentity{OwnerModuleID: ModuleID, PolicyRevision: fileOwnerFeasibilityPolicyRevision, CatalogSnapshotID: command.Admissibility.SnapshotID}
	value.ConstraintImpact = constraintImpact
	if value.ConstraintImpact != "" && value.Feedback != nil && value.Feedback.OriginalDiagnostic != nil {
		value.Feedback.OriginalDiagnostic.ObservedRevision = command.Admissibility.ObservedRevision
	}
	value, err = runtimecontract.NormalizeRuntimeOperationFeasibilityObservation(value)
	if err != nil {
		setPrerequisiteError(result, err)
		return
	}
	result.Set(fileevents.ProbeRuntimeOperationFeasibilityResult(value), nil)
}

func operationAuthorizationTargetPolicy(authorization runtimecontract.RuntimeCandidateOperationManifest) runtimecontract.RuntimeOperationTargetPolicy {
	return authorization.Normalized().Target.Policy
}

func (m *Biz) handleRuntimeOperationCandidateConformance(event magicevent.Event, result magicevent.Result) {
	if result == nil {
		return
	}
	if !requireOrchestratorRuntimeSource(event, result) {
		return
	}
	command, ok := event.Data().(fileevents.ValidateRuntimeOperationCandidateConformanceCommand)
	if !ok || m.runtimeAdapter == nil {
		setPrerequisiteError(result, common.ErrInvalidArgument)
		return
	}
	if err := fileevents.ValidateRuntimeOperationCandidateConformanceCommandValue(command, ModuleID); err != nil {
		setPrerequisiteError(result, err)
		return
	}
	request := runtimecontract.RuntimeOperationCandidateConformanceRequest(command).Normalized()
	observed := m.runtimeAdapter.ProbeRuntimeOperationCandidateConformance(request.Operation, request.OperationAuthorization)
	response, err := fileevents.NewValidateRuntimeOperationCandidateConformanceResult(command, observed.Outcome, observed.Violation)
	if err != nil {
		setPrerequisiteError(result, err)
		return
	}
	result.Set(response, nil)
}

func (m *Biz) handleRuntimeSemanticProofFeasibility(event magicevent.Event, result magicevent.Result) {
	if result == nil {
		return
	}
	if !requireOrchestratorRuntimeSource(event, result) {
		return
	}
	if m == nil || m.runtimeAdapter == nil {
		setPrerequisiteError(result, common.ErrInvalidArgument)
		return
	}
	command, ok := event.Data().(fileevents.ProbeRuntimeSemanticProofFeasibilityCommand)
	if !ok {
		setPrerequisiteError(result, common.ErrInvalidArgument)
		return
	}
	if _, err := common.BindRuntimeWorkspaceContext(event.Context(), command.WorkspaceID); err != nil {
		setPrerequisiteError(result, err)
		return
	}
	if err := fileevents.ValidateRuntimeSemanticProofFeasibilityCommand(command, ModuleID); err != nil {
		setPrerequisiteError(result, err)
		return
	}
	manifestObservation, err := m.runtimeAdapter.acquireWorkspaceManifestObservation(command.WorkspaceDeliverableDirectory)
	if err != nil {
		m.setRuntimeSemanticProofFeasibility(result, command, runtimecontract.RuntimeSemanticFeasibilityInfeasible, command.OwnerCatalog.ObservedRevision, nil,
			runtimecontract.RuntimeSemanticFeasibilityDiagnostic(ModuleID, "workspace_manifest_unavailable", err.Error(), command.OwnerCatalog.ObservedRevision, "", nil))
		return
	}
	manifest := manifestObservation.manifest
	if manifest.Revision != command.OwnerCatalog.ObservedRevision {
		m.setRuntimeSemanticProofFeasibility(result, command, runtimecontract.RuntimeSemanticFeasibilityStale, manifest.Revision, nil,
			runtimecontract.RuntimeSemanticFeasibilityDiagnostic(ModuleID, "semantic_catalog_stale", "runtime File semantic catalog is stale", command.OwnerCatalog.ObservedRevision, manifest.Revision, nil))
		return
	}
	targetRefs := runtimecontract.RuntimeSemanticProposalTargetRefs(command.Proposal)
	for _, targetRef := range targetRefs {
		_, absolute, relative, pathErr := guardedWorkspacePath(command.WorkspaceDeliverableDirectory, targetRef, false)
		if pathErr != nil {
			m.setRuntimeSemanticProofFeasibility(result, command, runtimecontract.RuntimeSemanticFeasibilityInfeasible, manifest.Revision, targetRefs,
				runtimecontract.RuntimeSemanticFeasibilityDiagnostic(ModuleID, "semantic_target_invalid", pathErr.Error(), "", manifest.Revision, []string{targetRef}))
			return
		}
		policy := evaluateFileOwnerFeasibilityPolicy(fileOwnerFeasibilityPolicyInput{
			OperationKind: command.Proposal.OperationKind, VariantID: command.Proposal.OperationVariantID,
			TargetPolicy: command.Proposal.Target.Policy, TargetRef: relative, TargetPath: absolute,
		})
		if !policy.Feasible() {
			m.setRuntimeSemanticProofFeasibility(result, command, runtimecontract.RuntimeSemanticFeasibilityInfeasible, manifest.Revision, targetRefs,
				runtimecontract.RuntimeSemanticFeasibilityDiagnostic(ModuleID, policy.Code, policy.Message, "", manifest.Revision, policy.TargetRefs))
			return
		}
	}
	if command.Proposal.Normalized().Target.Policy == runtimecontract.RuntimeOperationTargetPolicyProspectiveOwnerTarget {
		admissionErr := fileProspectiveSemanticTargetAdmission(command, manifestObservation)
		if admissionErr != nil {
			message := "runtime prospective File target is outside the owner create admission"
			message = admissionErr.Error()
			m.setRuntimeSemanticProofFeasibility(result, command, runtimecontract.RuntimeSemanticFeasibilityInfeasible, manifest.Revision, targetRefs,
				runtimecontract.RuntimeSemanticFeasibilityDiagnostic(ModuleID, "semantic_target_not_admissible", message, "", manifest.Revision, targetRefs))
			return
		}
	}
	if strings.TrimSpace(command.Proposal.ValidationRecipeID) != "" || len(command.Proposal.RequiredCheckRefs) != 0 {
		m.setRuntimeSemanticProofFeasibility(result, command, runtimecontract.RuntimeSemanticFeasibilityInfeasible, manifest.Revision, nil,
			runtimecontract.RuntimeSemanticFeasibilityDiagnostic(ModuleID, "file_semantic_proof_unavailable", "File target observation is not an independent semantic validation proof", "", manifest.Revision, targetRefs))
		return
	}
	prospectiveDelta, err := fileProspectiveWorkspaceManifestDelta(command, manifest)
	if err != nil {
		setPrerequisiteError(result, err)
		return
	}
	m.setRuntimeSemanticProofFeasibilityOwnerResult(result, command, runtimecontract.RuntimeSemanticFeasibilityFeasible, manifest.Revision, targetRefs, prospectiveDelta, nil)
}

// fileProspectiveSemanticTargetAdmission reuses the File owner's canonical
// prospective selector against the exact manifest observation used by the
// semantic probe. The whole bounded target set is checked against one base
// observation and one aggregate capacity delta. It is a pure SM-2 query: no
// directory/file is created and no other capability owner is called.
func fileProspectiveSemanticTargetAdmission(command fileevents.ProbeRuntimeSemanticProofFeasibilityCommand, observation workspaceManifestObservation) error {
	proposal := command.Proposal.Normalized()
	if proposal.Target.Policy != runtimecontract.RuntimeOperationTargetPolicyProspectiveOwnerTarget ||
		len(proposal.Target.OwnerSelectorRefs) != 1 ||
		proposal.Target.OwnerSelectorRefs[0] != runtimeFileSelectorWorkspaceRelativeNewTarget {
		return common.ErrInvalidArgument
	}
	targetRefs := runtimecontract.RuntimeSemanticProposalTargetRefs(proposal)
	if len(targetRefs) == 0 || len(targetRefs) > runtimecontract.RuntimeProspectiveTargetRefsMaxCount {
		return common.ErrInvalidArgument
	}
	for idx, targetRef := range targetRefs {
		for _, otherTargetRef := range targetRefs[idx+1:] {
			if strings.HasPrefix(otherTargetRef, targetRef+"/") || strings.HasPrefix(targetRef, otherTargetRef+"/") {
				return common.ErrInvalidArgument
			}
		}
	}
	for _, targetRef := range targetRefs {
		if containsString(observation.manifest.TargetRefs, targetRef) || strings.Contains(targetRef, "\\") || !runtimeFileDeliverableTargetEligible(targetRef) {
			return common.ErrInvalidArgument
		}
		_, target, relative, err := guardedWorkspacePath(command.WorkspaceDeliverableDirectory, targetRef, false)
		if err != nil || filepath.ToSlash(relative) != targetRef {
			return common.ErrInvalidArgument
		}
		if _, statErr := os.Lstat(target); statErr == nil {
			return common.ErrInvalidArgument
		} else if !os.IsNotExist(statErr) {
			return statErr
		}
	}
	additional, err := runtimeFileProspectiveTargetRefsAdditionalEntries(command.WorkspaceDeliverableDirectory, targetRefs)
	if err != nil || additional < len(targetRefs) || observation.entryCount+additional > defaultMaxEntries {
		return common.ErrInvalidArgument
	}
	return nil
}

func (m *Biz) setRuntimeSemanticProofFeasibility(result magicevent.Result, command fileevents.ProbeRuntimeSemanticProofFeasibilityCommand, status runtimecontract.RuntimeSemanticFeasibilityStatus, revision string, targetRefs []string, diagnostic *runtimecontract.RuntimeOriginalDiagnostic) {
	m.setRuntimeSemanticProofFeasibilityOwnerResult(result, command, status, revision, targetRefs, nil, diagnostic)
}

func (m *Biz) setRuntimeSemanticProofFeasibilityOwnerResult(result magicevent.Result, command fileevents.ProbeRuntimeSemanticProofFeasibilityCommand, status runtimecontract.RuntimeSemanticFeasibilityStatus, revision string, targetRefs []string, prospectiveDelta *runtimecontract.RuntimeProspectiveWorkspaceManifestDelta, diagnostic *runtimecontract.RuntimeOriginalDiagnostic) {
	response, err := fileevents.NewRuntimeSemanticProofFeasibilityOwnerResult(command, status, revision, targetRefs, prospectiveDelta, diagnostic)
	if err != nil {
		setPrerequisiteError(result, err)
		return
	}
	value := runtimecontract.RuntimeSemanticProofFeasibilityObservation(response)
	value.Observation.OwnerPolicy = runtimecontract.RuntimeOwnerPolicyIdentity{OwnerModuleID: ModuleID, PolicyRevision: fileOwnerFeasibilityPolicyRevision, CatalogSnapshotID: command.OwnerCatalog.SnapshotID}
	if err := value.Observation.ValidateOwnerForProposal(command.Manifest, command.Proposal); err != nil {
		setPrerequisiteError(result, err)
		return
	}
	result.Set(fileevents.ProbeRuntimeSemanticProofFeasibilityResult(value), nil)
}

// fileProspectiveWorkspaceManifestDelta derives only the File-authored,
// hypothetical manifest for a sealed owner-fact acquisition through a
// prospective file/write. It performs no filesystem mutation and does not
// inspect or invoke the required-fact owner (for example Shell).
func fileProspectiveWorkspaceManifestDelta(command fileevents.ProbeRuntimeSemanticProofFeasibilityCommand, current runtimecontract.WorkspaceManifest) (*runtimecontract.RuntimeProspectiveWorkspaceManifestDelta, error) {
	manifest := command.Manifest.Normalized()
	proposal := command.Proposal.Normalized()
	if proposal.OwnerModuleID != ModuleID || proposal.OperationKind != runtimecontract.StepKindFileWrite ||
		proposal.Target.Policy != runtimecontract.RuntimeOperationTargetPolicyProspectiveOwnerTarget {
		return nil, nil
	}
	for _, obligation := range manifest.ProofObligations {
		if obligation.CoverageWorkItemID != proposal.CoverageWorkItemID || obligation.OwnerFactAcquisition == nil {
			continue
		}
		acquisition := obligation.OwnerFactAcquisition.Normalized()
		if acquisition.AcquisitionOwnerModuleID != ModuleID || acquisition.AcquisitionOperationKind != proposal.OperationKind ||
			acquisition.AcquisitionOperationVariantID != proposal.OperationVariantID ||
			acquisition.AcquisitionTargetPolicy != proposal.Target.Policy {
			return nil, nil
		}
		delta, err := runtimecontract.NewRuntimeProspectiveWorkspaceManifestDelta(manifest, proposal, acquisition.ProspectiveSatisfactionContractRef, command.OwnerCatalog, current)
		if err != nil {
			return nil, err
		}
		return &delta, nil
	}
	return nil, nil
}

func (m *Biz) handleAcquireWorkspaceManifest(event magicevent.Event, result magicevent.Result) {
	if result == nil {
		return
	}
	if !requireWorkspaceManifestSource(event, result) {
		return
	}
	command, ok := event.Data().(fileevents.AcquireWorkspaceManifestCommand)
	if !ok || command.WorkspaceID == "" || command.RunID == "" || command.AuthoritySnapshotID == "" || command.PrerequisiteID == "" || command.WorkspaceDeliverableDirectory == "" {
		setPrerequisiteError(result, common.ErrInvalidArgument)
		return
	}
	manifest, err := m.runtimeAdapter.AcquireWorkspaceManifest(command.WorkspaceDeliverableDirectory)
	if setPrerequisiteError(result, err) {
		return
	}
	observation := fileManifestObservation(command.PrerequisiteID, manifest)
	result.Set(fileevents.AcquireWorkspaceManifestResult{WorkspaceID: command.WorkspaceID, RunID: command.RunID, AuthoritySnapshotID: command.AuthoritySnapshotID, Manifest: manifest, Observation: observation}, nil)
}

// handleRuntimeCWIReconciliationQuery is a read-only, post-effect File-owner
// observation. It verifies only the sealed target surface and current tree
// revision. It never reuses prospective-target admission, writes Runtime
// coverage, or interprets Goal/DoD text.
func (m *Biz) handleRuntimeCWIReconciliationQuery(event magicevent.Event, result magicevent.Result) {
	if result == nil {
		return
	}
	if !requireOrchestratorRuntimeSource(event, result) {
		return
	}
	command, ok := event.Data().(fileevents.QueryRuntimeCWIReconciliationCommand)
	if !ok || m == nil || m.runtimeAdapter == nil || command.ValidateForOwner(ModuleID) != nil {
		setPrerequisiteError(result, common.ErrInvalidArgument)
		return
	}
	if command.CarryoverSourceRunID != "" && len(command.ExpectedFileDigests) == 0 {
		observation := fileReconciliationObservation(command, runtimecontract.RuntimeCWIReconciliationObservationUnverifiable, command.WorkspaceBaselineRevision, nil,
			"predecessor file evidence lacks exact sha256 digest fingerprint", "missing_file_digest_fingerprint")
		result.Set(fileevents.QueryRuntimeCWIReconciliationResult{Observation: observation}, nil)
		return
	}
	fact, err := m.runtimeAdapter.observeRuntimeReconciliationTargets(command.WorkspaceDeliverableDirectory, command.Binding, command.ExpectedFileDigests)
	if err != nil {
		observation := fileReconciliationObservation(command, runtimecontract.RuntimeCWIReconciliationObservationUnverifiable, command.WorkspaceBaselineRevision, nil,
			"workspace manifest unavailable", "workspace_manifest_unavailable")
		result.Set(fileevents.QueryRuntimeCWIReconciliationResult{Observation: observation}, nil)
		return
	}
	observation := fileReconciliationObservation(command, fact.status, fact.observedRevision, fact.targetRefs, fact.diagnosticMessage, fact.diagnosticCode)
	if err := observation.Validate(); err != nil {
		setPrerequisiteError(result, err)
		return
	}
	result.Set(fileevents.QueryRuntimeCWIReconciliationResult{Observation: observation}, nil)
}

func fileReconciliationObservation(command fileevents.QueryRuntimeCWIReconciliationCommand, status runtimecontract.RuntimeCWIReconciliationObservationStatus, revision string, targetRefs []string, message, code string) runtimecontract.RuntimeCWIReconciliationObservation {
	if strings.TrimSpace(revision) == "" {
		revision = command.WorkspaceBaselineRevision
	}
	value := runtimecontract.RuntimeCWIReconciliationObservation{
		RequestID: command.RequestID, WorkspaceID: command.WorkspaceID, RunID: command.RunID,
		Generation: command.Generation, CoverageWorkItemID: command.Binding.CoverageWorkItemID,
		BindingID: command.Binding.BindingID, BindingHash: command.Binding.BindingHash,
		OwnerModuleID: ModuleID, ObservedRevision: revision, Status: status,
		TargetRefs: targetRefs, ArtifactRefs: append([]string(nil), command.Binding.ArtifactRefs...),
	}
	if status != runtimecontract.RuntimeCWIReconciliationObservationSatisfied {
		value.OriginalDiagnostic = &runtimecontract.RuntimeOriginalDiagnostic{
			SchemaVersion: runtimecontract.RuntimeOriginalDiagnosticSchemaCurrent, OwnerModuleID: ModuleID,
			OriginalClass: "reconciliation", OriginalCode: code, OriginalMessage: message,
			Signature: "file-reconciliation/" + code, TargetRefs: append([]string(nil), targetRefs...), ObservedRevision: revision,
		}
	}
	return value.Normalized()
}

// handleConfirmRuntimeRepairSurface is a File-owner read observation.  File
// verifies only the current regular workspace surface; it never derives a
// Runtime action from the diagnostic or mutates the Runtime aggregate.
func (m *Biz) handleConfirmRuntimeRepairSurface(event magicevent.Event, result magicevent.Result) {
	if result == nil {
		return
	}
	if !requireOrchestratorRuntimeSource(event, result) {
		return
	}
	command, ok := event.Data().(fileevents.ConfirmRuntimeRepairSurfaceCommand)
	if !ok || m.runtimeAdapter == nil || strings.TrimSpace(command.RequestID) == "" || strings.TrimSpace(command.RequestID) != command.RequestID || command.IssuedAtStateRevision == 0 || strings.TrimSpace(command.ExpectedSubjectRevision) == "" || strings.TrimSpace(command.ExpectedSubjectRevision) != command.ExpectedSubjectRevision || command.WorkspaceID == "" || command.RunID == "" || strings.TrimSpace(command.WorkspaceDeliverableDirectory) == "" {
		setPrerequisiteError(result, common.ErrInvalidArgument)
		return
	}
	observation := command.Observation.Normalized()
	if observation.WorkspaceID != command.WorkspaceID || observation.RunID != command.RunID || observation.Validate() != nil {
		setPrerequisiteError(result, common.ErrInvalidArgument)
		return
	}
	manifest, err := m.runtimeAdapter.AcquireWorkspaceManifest(command.WorkspaceDeliverableDirectory)
	if setPrerequisiteError(result, err) {
		return
	}
	known := make(map[string]struct{}, len(manifest.TargetRefs))
	for _, target := range manifest.TargetRefs {
		known[target] = struct{}{}
	}
	confirmed := true
	for _, target := range observation.CandidateTargetRefs {
		if _, exists := known[target]; !exists {
			confirmed = false
			break
		}
	}
	confirmation := runtimecontract.RuntimeRepairSurfaceConfirmation{
		RequestID: command.RequestID, IssuedAtStateRevision: command.IssuedAtStateRevision, ExpectedSubjectRevision: command.ExpectedSubjectRevision,
		Observation: observation, OwnerModuleID: ModuleID, SubjectRef: runtimecontract.RuntimeRepairSurfaceFileWorkspaceSubjectRef, ObservedRevision: manifest.Revision,
		Disposition: runtimecontract.RuntimeRepairSurfaceRejected, Reason: "candidate target is not a current regular workspace file",
	}
	if manifest.Revision != command.ExpectedSubjectRevision {
		confirmation.Disposition = runtimecontract.RuntimeRepairSurfaceStale
		confirmation.Reason = "workspace tree revision changed before repair-surface confirmation"
	} else if confirmed {
		confirmation.Disposition = runtimecontract.RuntimeRepairSurfaceConfirmed
		confirmation.ConfirmedTargetRefs = append([]string(nil), observation.CandidateTargetRefs...)
		confirmation.Reason = ""
	}
	if err := confirmation.Validate(); err != nil {
		setPrerequisiteError(result, err)
		return
	}
	result.Set(fileevents.ConfirmRuntimeRepairSurfaceResult{Confirmation: confirmation}, nil)
}

func (m *Biz) handleAcquireTargetSnapshot(event magicevent.Event, result magicevent.Result) {
	if result == nil {
		return
	}
	if !requireOrchestratorRuntimeSource(event, result) {
		return
	}
	command, ok := event.Data().(fileevents.AcquireTargetSnapshotCommand)
	if !ok || command.WorkspaceID == "" || command.RunID == "" || command.AuthoritySnapshotID == "" || command.PrerequisiteID == "" || command.WorkspaceDeliverableDirectory == "" || command.TargetRef == "" {
		setPrerequisiteError(result, common.ErrInvalidArgument)
		return
	}
	snapshot, err := m.runtimeAdapter.AcquireTargetSnapshot(event.Context(), command.WorkspaceDeliverableDirectory, command.TargetRef, command.MaxBytes)
	if setPrerequisiteError(result, err) {
		return
	}
	observation := fileTargetSnapshotObservation(command.PrerequisiteID, snapshot)
	result.Set(fileevents.AcquireTargetSnapshotResult{WorkspaceID: command.WorkspaceID, RunID: command.RunID, AuthoritySnapshotID: command.AuthoritySnapshotID, Snapshot: snapshot, Observation: observation}, nil)
}

func (m *Biz) handleAcquireRuntimeTargetSelection(event magicevent.Event, result magicevent.Result) {
	if result == nil {
		return
	}
	if !requireOrchestratorRuntimeSource(event, result) {
		return
	}
	command, ok := event.Data().(fileevents.AcquireRuntimeTargetSelectionCommand)
	if !ok || m.runtimeAdapter == nil || command.WorkspaceID == "" || command.RunID == "" || command.AuthoritySnapshotID == "" || command.PrerequisiteID == "" || command.WorkspaceDeliverableDirectory == "" || command.TargetRole == "" || command.TargetSelectorRef == "" || command.MaxItems < 1 || command.MaxItems > runtimecontract.RuntimeOwnerInventoryItemsMaxCount {
		setPrerequisiteError(result, common.ErrInvalidArgument)
		return
	}
	selection, err := m.runtimeAdapter.AcquireRuntimeTargetSelection(command.WorkspaceDeliverableDirectory, command.PrerequisiteID, command.TargetRole, command.TargetSelectorRef, command.ProspectiveTargetRef, command.MaxItems, runtimeTargetSelectionBinding{ownerRef: command.TargetSelectorOwnerRef, subjectRef: command.TargetSelectorSubjectRef, candidateRefs: command.TargetSelectorCandidateRefs, prospectiveTargetAllOfConstraintRefs: command.ProspectiveTargetAllOfConstraintRefs})
	if setPrerequisiteError(result, err) {
		return
	}
	observation := fileTargetSelectionObservation(command.PrerequisiteID, selection)
	result.Set(fileevents.AcquireRuntimeTargetSelectionResult{WorkspaceID: command.WorkspaceID, RunID: command.RunID, AuthoritySnapshotID: command.AuthoritySnapshotID, Selection: selection, Observation: observation}, nil)
}

func setPrerequisiteError(result magicevent.Result, err error) bool {
	if result == nil {
		return true
	}
	if err != nil {
		result.Set(nil, &cd.Error{Code: cd.Unexpected, Message: err.Error(), Cause: err})
		return true
	}
	return false
}

func requireOrchestratorRuntimeSource(event magicevent.Event, result magicevent.Result) bool {
	if event != nil && event.Source() == runtimecontract.RuntimeModuleOrchestrator {
		return true
	}
	setPrerequisiteError(result, fmt.Errorf("%w: runtime File command requires the exact Orchestrator source", common.ErrInvalidArgument))
	return false
}

func requireWorkspaceManifestSource(event magicevent.Event, result magicevent.Result) bool {
	if event != nil && (event.Source() == runtimecontract.RuntimeModuleOrchestrator || event.Source() == runtimecontract.RuntimeModuleGit) {
		return true
	}
	setPrerequisiteError(result, fmt.Errorf("%w: workspace manifest command requires the exact Orchestrator or Git owner source", common.ErrInvalidArgument))
	return false
}

func fileReadOnlyReceiptObservation() orchestratorevents.RuntimeOperationReceiptObservation {
	return orchestratorevents.RuntimeOperationReceiptObservation{ObservedEffectScope: runtimecontract.RuntimeEffectNone}
}

func (m *Biz) workspaceTreeRevision(workspaceDirectory string) string {
	if m == nil || m.runtimeAdapter == nil {
		return ""
	}
	manifest, err := m.runtimeAdapter.AcquireWorkspaceManifest(workspaceDirectory)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(manifest.Revision)
}

// admissibilityTargetRevisions keeps File owner freshness exact for the
// bounded targets that an inventory actually authorizes. A workspace-tree
// revision alone is insufficient: a delayed inventory result must be rejected
// when an admitted target changes even if an owner-specific tree revision is
// unchanged or unavailable.
func (m *Biz) admissibilityTargetRevisions(ctx context.Context, workspaceDirectory string, targetRefs []string) map[string]string {
	if m == nil || m.runtimeAdapter == nil {
		return nil
	}
	values := make(map[string]string, len(targetRefs))
	for _, targetRef := range targetRefs {
		targetRef = strings.TrimSpace(targetRef)
		if targetRef == "" {
			continue
		}
		result, err := m.runtimeAdapter.ReadFile(ctx, FileReadRequest{
			WorkspaceDirectory: workspaceDirectory, Path: targetRef, MaxBytes: 1,
		})
		if err == nil && result.Exists && strings.TrimSpace(result.ContentHash) != "" {
			values[targetRef] = strings.TrimSpace(result.ContentHash)
		}
	}
	return values
}

func fileMutationReceiptObservation(workspaceDirectory string, targetRefs []string, status runtimecontract.RuntimeOperationExecutionStatus, result RuntimeFileOperationResult, beforeWorkspaceRevisions ...string) orchestratorevents.RuntimeOperationReceiptObservation {
	observation := orchestratorevents.RuntimeOperationReceiptObservation{
		ObservedEffectScope: runtimecontract.RuntimeEffectUnknown,
		BeforeHash:          result.BeforeHash,
		AfterHash:           result.AfterHash,
	}
	if status != runtimecontract.RuntimeOperationExecutionStatusAccepted {
		return observation
	}
	observation.ObservedEffectScope = runtimecontract.RuntimeEffectWorkspaceDurable
	observation.Changed = result.BeforeHash != result.AfterHash
	observation.NoOp = !observation.Changed
	if observation.NoOp {
		observation.ObservedEffectScope = runtimecontract.RuntimeEffectNone
		return observation
	}
	for _, targetRef := range targetRefs {
		targetRef = strings.TrimSpace(targetRef)
		if targetRef == "" {
			continue
		}
		observation.ResourceChanges = append(observation.ResourceChanges, runtimecontract.RuntimeResourceChange{
			Domain: runtimecontract.RuntimeResourceWorkspaceTarget, OwnerModuleID: ModuleID, SubjectRef: targetRef,
			BeforeRevision: result.BeforeHash, AfterRevision: result.AfterHash,
		})
	}
	beforeWorkspaceRevision := ""
	if len(beforeWorkspaceRevisions) > 0 {
		beforeWorkspaceRevision = strings.TrimSpace(beforeWorkspaceRevisions[0])
	}
	if manifest, err := NewRuntimeAdapter().AcquireWorkspaceManifest(workspaceDirectory); err == nil && manifest.Revision != "" &&
		(beforeWorkspaceRevision == "" || beforeWorkspaceRevision != manifest.Revision) {
		observation.ResourceChanges = append(observation.ResourceChanges, runtimecontract.RuntimeResourceChange{
			Domain: runtimecontract.RuntimeResourceWorkspaceTree, OwnerModuleID: ModuleID, SubjectRef: "workspace_deliverable",
			BeforeRevision: beforeWorkspaceRevision, AfterRevision: manifest.Revision,
		})
	}
	return observation
}

func fileManifestObservation(prerequisiteID string, manifest runtimecontract.WorkspaceManifest) runtimecontract.RuntimePrerequisiteObservation {
	observation := runtimecontract.RuntimePrerequisiteObservation{
		PrerequisiteID: prerequisiteID, Kind: runtimecontract.PrerequisiteKindManifest, OwnerModuleID: ModuleID, ContentHash: manifest.Revision,
		Dependencies: []runtimecontract.RuntimeFreshnessDependency{{Domain: runtimecontract.RuntimeResourceWorkspaceTree, OwnerModuleID: ModuleID, SubjectRef: "workspace_deliverable", Revision: manifest.Revision}},
	}
	observation.ObservationID = runtimecontract.StableRuntimePrerequisiteObservationID(observation)
	return observation
}

func fileTargetSnapshotObservation(prerequisiteID string, snapshot runtimecontract.TargetSnapshot) runtimecontract.RuntimePrerequisiteObservation {
	observation := runtimecontract.RuntimePrerequisiteObservation{
		PrerequisiteID: prerequisiteID, Kind: runtimecontract.PrerequisiteKindTargetSnapshot, OwnerModuleID: ModuleID, ContentHash: snapshot.ContentHash,
		Dependencies: []runtimecontract.RuntimeFreshnessDependency{{Domain: runtimecontract.RuntimeResourceWorkspaceTarget, OwnerModuleID: ModuleID, SubjectRef: snapshot.TargetRef, Revision: snapshot.ContentHash}},
	}
	observation.ObservationID = runtimecontract.StableRuntimePrerequisiteObservationID(observation)
	return observation
}

func fileTargetSelectionObservation(prerequisiteID string, selection runtimecontract.RuntimeTargetSelection) runtimecontract.RuntimePrerequisiteObservation {
	selection = selection.Normalized()
	observation := runtimecontract.RuntimePrerequisiteObservation{
		PrerequisiteID: prerequisiteID, Kind: runtimecontract.PrerequisiteKindTargetSelection, OwnerModuleID: ModuleID, ContentHash: selection.SnapshotID,
		Dependencies: []runtimecontract.RuntimeFreshnessDependency{{Domain: runtimecontract.RuntimeResourceWorkspaceTree, OwnerModuleID: ModuleID, SubjectRef: "workspace_deliverable", Revision: selection.ObservedRevision}},
	}
	observation.ObservationID = runtimecontract.StableRuntimePrerequisiteObservationID(observation)
	return observation
}

func fileAdmissibilityObservation(prerequisiteID string, inventory runtimecontract.RuntimeOperationAdmissibility, requiredTargetRefs []string, targetRevisions map[string]string) runtimecontract.RuntimePrerequisiteObservation {
	dependencies := []runtimecontract.RuntimeFreshnessDependency{{Domain: runtimecontract.RuntimeResourceWorkspaceTree, OwnerModuleID: ModuleID, SubjectRef: "workspace_deliverable", Revision: inventory.ObservedRevision}}
	for _, targetRef := range requiredTargetRefs {
		targetRef = strings.TrimSpace(targetRef)
		if targetRef == "" {
			continue
		}
		if revision := strings.TrimSpace(targetRevisions[targetRef]); revision != "" {
			dependencies = append(dependencies, runtimecontract.RuntimeFreshnessDependency{Domain: runtimecontract.RuntimeResourceWorkspaceTarget, OwnerModuleID: ModuleID, SubjectRef: targetRef, Revision: revision})
		}
	}
	observation := runtimecontract.RuntimePrerequisiteObservation{
		PrerequisiteID: prerequisiteID, Kind: runtimecontract.PrerequisiteKindOperationAdmissibility, OwnerModuleID: ModuleID, ContentHash: inventory.SnapshotID, Dependencies: dependencies,
	}
	observation.ObservationID = runtimecontract.StableRuntimePrerequisiteObservationID(observation)
	return observation
}
