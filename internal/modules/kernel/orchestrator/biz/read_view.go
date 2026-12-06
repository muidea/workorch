package orchestrator

import (
	"context"
	"maps"

	shellevents "github.com/muidea/workorch/internal/modules/blocks/shell/pkg/events"
	orchestratorevents "github.com/muidea/workorch/internal/modules/kernel/orchestrator/pkg/events"
	runtimeevidencemodel "github.com/muidea/workorch/internal/modules/kernel/orchestrator/pkg/models"
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/workorchprojectioncontract"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

type orchestratorReadView struct {
	biz *Biz
}

// ReadView returns an application-only detached-clone OrchestratorReadView.
func (m *Biz) ReadView() workorchprojectioncontract.OrchestratorReadView {
	return orchestratorReadView{biz: m}
}

func (r orchestratorReadView) enterEvidenceRead(ctx context.Context, workspaceID common.WorkspaceID, runID common.RunID) (context.Context, RuntimeEvidenceRepositories, func(), error) {
	if r.biz == nil || ctx == nil || workspaceID == "" || runID == "" {
		return nil, RuntimeEvidenceRepositories{}, nil, common.ErrInvalidArgument
	}
	if err := ctx.Err(); err != nil {
		return nil, RuntimeEvidenceRepositories{}, nil, err
	}
	leave, err := r.biz.enterOwner(true)
	if err != nil {
		return nil, RuntimeEvidenceRepositories{}, nil, err
	}
	r.biz.lifecycleMu.RLock()
	evidence := r.biz.evidence
	r.biz.lifecycleMu.RUnlock()
	boundCtx, err := common.BindRuntimeWorkspaceContext(ctx, workspaceID)
	if err != nil {
		leave()
		return nil, RuntimeEvidenceRepositories{}, nil, err
	}
	return boundCtx, evidence, leave, nil
}

func (r orchestratorReadView) ListToolCallsByRun(ctx context.Context, workspaceID common.WorkspaceID, runID common.RunID) ([]workorchprojectioncontract.ToolCallRecord, error) {
	boundCtx, evidence, leave, err := r.enterEvidenceRead(ctx, workspaceID, runID)
	if err != nil {
		return nil, err
	}
	defer leave()
	if evidence.ToolCalls == nil {
		return nil, common.ErrInvalidArgument
	}
	items, err := evidence.ToolCalls.ListByRun(boundCtx, runID)
	if err != nil {
		return nil, err
	}
	out := make([]workorchprojectioncontract.ToolCallRecord, 0, len(items))
	for _, item := range items {
		if item == nil {
			continue
		}
		cloned := item.Clone()
		out = append(out, workorchprojectioncontract.ToolCallRecord{
			ID:          cloned.ID,
			WorkspaceID: cloned.WorkspaceID,
			RunID:       cloned.RunID,
			StepID:      cloned.StepID,
			ToolName:    cloned.ToolName,
			Arguments:   cloned.Arguments,
			State:       cloned.State,
			StartedAt:   cloned.StartedAt,
			EndedAt:     cloned.EndedAt,
			ExitSummary: cloned.ExitSummary,
			Output:      cloned.Output,
			Error:       cloned.Error,
		})
	}
	return out, nil
}

func (r orchestratorReadView) ListPatchesByRun(ctx context.Context, workspaceID common.WorkspaceID, runID common.RunID) ([]workorchprojectioncontract.PatchRecord, error) {
	boundCtx, evidence, leave, err := r.enterEvidenceRead(ctx, workspaceID, runID)
	if err != nil {
		return nil, err
	}
	defer leave()
	if evidence.Patches == nil {
		return nil, common.ErrInvalidArgument
	}
	items, err := evidence.Patches.ListByRun(boundCtx, runID)
	if err != nil {
		return nil, err
	}
	out := make([]workorchprojectioncontract.PatchRecord, 0, len(items))
	for _, item := range items {
		if item == nil {
			continue
		}
		out = append(out, patchRecordFromModel(item))
	}
	return out, nil
}

func patchRecordFromModel(item *runtimeevidencemodel.Patch) workorchprojectioncontract.PatchRecord {
	cloned := item.Clone()
	var targets []workorchprojectioncontract.PatchCoverageTargetRecord
	if cloned.CoverageTargets != nil {
		targets = make([]workorchprojectioncontract.PatchCoverageTargetRecord, len(cloned.CoverageTargets))
		for idx, target := range cloned.CoverageTargets {
			targets[idx] = workorchprojectioncontract.PatchCoverageTargetRecord{
				GoalRequirementID: target.GoalRequirementID,
				TargetText:        target.TargetText,
			}
		}
	}
	return workorchprojectioncontract.PatchRecord{
		ID:               cloned.ID,
		WorkspaceID:      cloned.WorkspaceID,
		RunID:            cloned.RunID,
		StepID:           cloned.StepID,
		ToolCallID:       cloned.ToolCallID,
		ApprovalID:       cloned.ApprovalID,
		PatchType:        cloned.PatchType,
		TargetRef:        cloned.TargetRef,
		Content:          cloned.Content,
		Diff:             cloned.Diff,
		Summary:          cloned.Summary,
		CoverageTargets:  targets,
		State:            cloned.State,
		BeforeHash:       cloned.BeforeHash,
		AfterHash:        cloned.AfterHash,
		AffectedFiles:    cloned.AffectedFiles,
		AddedLines:       cloned.AddedLines,
		DeletedLines:     cloned.DeletedLines,
		RiskLevel:        cloned.RiskLevel,
		RiskReasons:      cloned.RiskReasons,
		Diagnostics:      cloned.Diagnostics,
		OriginalContent:  cloned.OriginalContent,
		OriginalExists:   cloned.OriginalExists,
		ReverseDiff:      cloned.ReverseDiff,
		RevertApprovalID: cloned.RevertApprovalID,
		RevertedAt:       cloned.RevertedAt,
		CreatedAt:        cloned.CreatedAt,
		AppliedAt:        cloned.AppliedAt,
	}
}

func (r orchestratorReadView) ListValidationResultsByRun(ctx context.Context, workspaceID common.WorkspaceID, runID common.RunID) ([]workorchprojectioncontract.ValidationResultRecord, error) {
	boundCtx, evidence, leave, err := r.enterEvidenceRead(ctx, workspaceID, runID)
	if err != nil {
		return nil, err
	}
	defer leave()
	if evidence.ValidationResults == nil {
		return nil, common.ErrInvalidArgument
	}
	items, err := evidence.ValidationResults.ListByRun(boundCtx, runID)
	if err != nil {
		return nil, err
	}
	out := make([]workorchprojectioncontract.ValidationResultRecord, 0, len(items))
	for _, item := range items {
		if item == nil {
			continue
		}
		cloned := item.Clone()
		out = append(out, workorchprojectioncontract.ValidationResultRecord{
			ID:              cloned.ID,
			WorkspaceID:     cloned.WorkspaceID,
			RunID:           cloned.RunID,
			StepID:          cloned.StepID,
			ValidationKind:  cloned.ValidationKind,
			TargetRef:       cloned.TargetRef,
			State:           cloned.State,
			Summary:         cloned.Summary,
			EvidenceRef:     cloned.EvidenceRef,
			EvidenceQuality: cloned.EvidenceQuality,
			EvidenceReason:  cloned.EvidenceReason,
			ZeroWork:        cloned.ZeroWork,
			EvidenceTags:    cloned.EvidenceTags,
			StartedAt:       cloned.StartedAt,
			EndedAt:         cloned.EndedAt,
		})
	}
	return out, nil
}

func (r orchestratorReadView) ListCoverageWorkItemsByRun(ctx context.Context, workspaceID common.WorkspaceID, runID common.RunID) ([]runtimecontract.CoverageWorkItem, error) {
	boundCtx, evidence, leave, err := r.enterEvidenceRead(ctx, workspaceID, runID)
	if err != nil {
		return nil, err
	}
	defer leave()
	if evidence.CoverageWorkItems == nil {
		return nil, common.ErrInvalidArgument
	}
	items, err := evidence.CoverageWorkItems.ListByRun(boundCtx, runID)
	if err != nil {
		return nil, err
	}
	out := make([]runtimecontract.CoverageWorkItem, 0, len(items))
	for _, item := range items {
		if cloned := runtimecontract.CloneCoverageWorkItem(item); cloned != nil {
			out = append(out, *cloned)
		}
	}
	return out, nil
}

func (r orchestratorReadView) ListArtifactContinuationsByRun(ctx context.Context, workspaceID common.WorkspaceID, runID common.RunID) ([]runtimecontract.ArtifactContinuation, error) {
	boundCtx, evidence, leave, err := r.enterEvidenceRead(ctx, workspaceID, runID)
	if err != nil {
		return nil, err
	}
	defer leave()
	if evidence.ArtifactContinuations == nil {
		return nil, common.ErrInvalidArgument
	}
	items, err := evidence.ArtifactContinuations.ListByRun(boundCtx, runID)
	if err != nil {
		return nil, err
	}
	out := make([]runtimecontract.ArtifactContinuation, 0, len(items))
	for _, item := range items {
		if item == nil {
			continue
		}
		out = append(out, cloneRuntimeArtifactContinuation(item))
	}
	return out, nil
}

func cloneRuntimeArtifactContinuation(item *runtimecontract.ArtifactContinuation) runtimecontract.ArtifactContinuation {
	cloned := *item
	if item.CoverageTargets != nil {
		cloned.CoverageTargets = append([]string(nil), item.CoverageTargets...)
	}
	if item.ReceivedSequences != nil {
		cloned.ReceivedSequences = append([]int(nil), item.ReceivedSequences...)
	}
	if item.ReceivedChunkHashes != nil {
		cloned.ReceivedChunkHashes = maps.Clone(item.ReceivedChunkHashes)
	}
	if item.RetryCounters != nil {
		cloned.RetryCounters = maps.Clone(item.RetryCounters)
	}
	if item.EvidenceRefs != nil {
		cloned.EvidenceRefs = append([]string(nil), item.EvidenceRefs...)
	}
	cloned.Metadata = item.Metadata.Clone()
	return cloned
}

func (r orchestratorReadView) ReadRuntimeValidationOutput(ctx context.Context, workspaceID common.WorkspaceID, runID common.RunID, dispatchID, operationID, executionKey string, fence uint64, sourceReceiptHash, stageID, stream string, offset int64, _ int) (workorchprojectioncontract.RuntimeValidationOutputRecord, error) {
	if r.biz == nil || ctx == nil {
		return workorchprojectioncontract.RuntimeValidationOutputRecord{}, common.ErrInvalidArgument
	}
	if err := ctx.Err(); err != nil {
		return workorchprojectioncontract.RuntimeValidationOutputRecord{}, err
	}
	command := orchestratorevents.QueryRuntimeValidationOutputCommand{
		Offset:            offset,
		WorkspaceID:       workspaceID,
		RunID:             runID,
		DispatchID:        dispatchID,
		OperationID:       operationID,
		ExecutionKey:      executionKey,
		Fence:             fence,
		SourceReceiptHash: sourceReceiptHash,
		StageID:           stageID,
		Stream:            stream,
	}
	if command.Validate() != nil {
		return workorchprojectioncontract.RuntimeValidationOutputRecord{}, common.ErrInvalidArgument
	}
	boundCtx, err := common.BindRuntimeWorkspaceContext(ctx, command.WorkspaceID)
	if err != nil {
		return workorchprojectioncontract.RuntimeValidationOutputRecord{}, err
	}
	leave, err := r.biz.enterOwner(true)
	if err != nil {
		return workorchprojectioncontract.RuntimeValidationOutputRecord{}, err
	}
	defer leave()
	r.biz.lifecycleMu.RLock()
	defer r.biz.lifecycleMu.RUnlock()
	value, err := r.biz.queryRuntimeValidationRawOutput(boundCtx, shellevents.QueryRuntimeValidationRawOutputCommand{
		WorkspaceID:       command.WorkspaceID,
		RunID:             command.RunID,
		DispatchID:        command.DispatchID,
		OperationID:       command.OperationID,
		ExecutionKey:      command.ExecutionKey,
		Fence:             command.Fence,
		SourceReceiptHash: command.SourceReceiptHash,
		StageID:           command.StageID,
		Stream:            command.Stream,
		Offset:            command.Offset,
	})
	if err != nil {
		return workorchprojectioncontract.RuntimeValidationOutputRecord{}, err
	}
	output := orchestratorevents.QueryRuntimeValidationOutputResult{
		SourceReceiptHash: value.SourceReceiptHash,
		StageID:           value.StageID,
		Stream:            value.Stream,
		Identity:          value.Identity.Clone(),
		SavedSHA256:       value.SavedSHA256,
		Offset:            value.Offset,
		ChunkSHA256:       value.ChunkSHA256,
		Raw:               append([]byte(nil), value.Raw...),
	}
	if err := output.ValidateFor(command); err != nil {
		return workorchprojectioncontract.RuntimeValidationOutputRecord{}, err
	}
	return workorchprojectioncontract.RuntimeValidationOutputRecord{
		Offset:            output.Offset,
		ChunkSHA256:       output.ChunkSHA256,
		SourceReceiptHash: output.SourceReceiptHash,
		StageID:           output.StageID,
		Stream:            output.Stream,
		Identity:          output.Identity.Clone(),
		SavedSHA256:       output.SavedSHA256,
		Raw:               append([]byte(nil), output.Raw...),
	}, nil
}
