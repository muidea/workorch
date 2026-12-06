package ownerreadports

import (
	"context"

	magicevent "github.com/muidea/magicCommon/event"
	runtimeevidencemodel "github.com/muidea/workorch/internal/modules/kernel/orchestrator/pkg/models"
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/workorchdeps"
	"github.com/muidea/workorch/internal/pkg/workorchprojectioncontract"
)

func resolveOrchestratorReadView(hub magicevent.Hub) (workorchprojectioncontract.OrchestratorReadView, error) {
	views, err := workorchdeps.ResolveDisplayReadViews(hub, workorchdeps.ConsumerWorkorchD)
	if err != nil {
		return nil, err
	}
	if views.Orchestrator == nil {
		return nil, common.ErrNotFound
	}
	return views.Orchestrator, nil
}

func ListToolCallsByRunOwnerCommand(ctx context.Context, hub magicevent.Hub, runID common.RunID) ([]*runtimeevidencemodel.ToolCall, error) {
	if hub == nil || runID == "" {
		return nil, common.ErrInvalidArgument
	}
	view, err := resolveOrchestratorReadView(hub)
	if err != nil {
		return nil, err
	}
	workspaceID := workspaceScopeFromContext(ctx)
	records, err := view.ListToolCallsByRun(ctx, workspaceID, runID)
	if err != nil {
		return nil, err
	}
	out := make([]*runtimeevidencemodel.ToolCall, 0, len(records))
	for _, rec := range records {
		out = append(out, &runtimeevidencemodel.ToolCall{
			ID:          rec.ID,
			WorkspaceID: rec.WorkspaceID,
			RunID:       rec.RunID,
			StepID:      rec.StepID,
			ToolName:    rec.ToolName,
			Arguments:   rec.Arguments.Clone(),
			State:       rec.State,
			StartedAt:   rec.StartedAt,
			EndedAt:     rec.EndedAt,
			ExitSummary: rec.ExitSummary,
			Output:      rec.Output.Clone(),
			Error:       rec.Error,
		})
	}
	return out, nil
}

func ListPatchesByRunOwnerCommand(ctx context.Context, hub magicevent.Hub, runID common.RunID) ([]*runtimeevidencemodel.Patch, error) {
	if hub == nil || runID == "" {
		return nil, common.ErrInvalidArgument
	}
	view, err := resolveOrchestratorReadView(hub)
	if err != nil {
		return nil, err
	}
	workspaceID := workspaceScopeFromContext(ctx)
	records, err := view.ListPatchesByRun(ctx, workspaceID, runID)
	if err != nil {
		return nil, err
	}
	out := make([]*runtimeevidencemodel.Patch, 0, len(records))
	for _, rec := range records {
		var targets []runtimeevidencemodel.PatchCoverageTarget
		if rec.CoverageTargets != nil {
			targets = make([]runtimeevidencemodel.PatchCoverageTarget, len(rec.CoverageTargets))
			for idx, target := range rec.CoverageTargets {
				targets[idx] = runtimeevidencemodel.PatchCoverageTarget{
					GoalRequirementID: target.GoalRequirementID,
					TargetText:        target.TargetText,
				}
			}
		}
		cloned := runtimeevidencemodel.Patch{
			ID:               rec.ID,
			WorkspaceID:      rec.WorkspaceID,
			RunID:            rec.RunID,
			StepID:           rec.StepID,
			ToolCallID:       rec.ToolCallID,
			ApprovalID:       rec.ApprovalID,
			PatchType:        rec.PatchType,
			TargetRef:        rec.TargetRef,
			Content:          rec.Content,
			Diff:             rec.Diff,
			Summary:          rec.Summary,
			CoverageTargets:  targets,
			State:            rec.State,
			BeforeHash:       rec.BeforeHash,
			AfterHash:        rec.AfterHash,
			AffectedFiles:    rec.AffectedFiles,
			AddedLines:       rec.AddedLines,
			DeletedLines:     rec.DeletedLines,
			RiskLevel:        rec.RiskLevel,
			RiskReasons:      rec.RiskReasons,
			Diagnostics:      rec.Diagnostics,
			OriginalContent:  rec.OriginalContent,
			OriginalExists:   rec.OriginalExists,
			ReverseDiff:      rec.ReverseDiff,
			RevertApprovalID: rec.RevertApprovalID,
			RevertedAt:       rec.RevertedAt,
			CreatedAt:        rec.CreatedAt,
			AppliedAt:        rec.AppliedAt,
		}.Clone()
		out = append(out, &cloned)
	}
	return out, nil
}

func ListValidationResultsByRunOwnerCommand(ctx context.Context, hub magicevent.Hub, runID common.RunID) ([]*runtimeevidencemodel.ValidationResult, error) {
	if hub == nil || runID == "" {
		return nil, common.ErrInvalidArgument
	}
	view, err := resolveOrchestratorReadView(hub)
	if err != nil {
		return nil, err
	}
	workspaceID := workspaceScopeFromContext(ctx)
	records, err := view.ListValidationResultsByRun(ctx, workspaceID, runID)
	if err != nil {
		return nil, err
	}
	out := make([]*runtimeevidencemodel.ValidationResult, 0, len(records))
	for _, rec := range records {
		cloned := runtimeevidencemodel.ValidationResult{
			ID:              rec.ID,
			WorkspaceID:     rec.WorkspaceID,
			RunID:           rec.RunID,
			StepID:          rec.StepID,
			ValidationKind:  rec.ValidationKind,
			TargetRef:       rec.TargetRef,
			State:           rec.State,
			Summary:         rec.Summary,
			EvidenceRef:     rec.EvidenceRef,
			EvidenceQuality: rec.EvidenceQuality,
			EvidenceReason:  rec.EvidenceReason,
			ZeroWork:        rec.ZeroWork,
			EvidenceTags:    rec.EvidenceTags,
			StartedAt:       rec.StartedAt,
			EndedAt:         rec.EndedAt,
		}.Clone()
		out = append(out, &cloned)
	}
	return out, nil
}
