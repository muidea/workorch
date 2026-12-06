package ownerreadports

import (
	"context"

	magicevent "github.com/muidea/magicCommon/event"
	resultmodel "github.com/muidea/workorch/internal/modules/blocks/result/pkg/models"
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/workorchdeps"
	"github.com/muidea/workorch/internal/pkg/workorchprojectioncontract"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

func ReadResultByOwnerCommand(ctx context.Context, hub magicevent.Hub, resultID common.ResultID) (*resultmodel.Result, error) {
	if hub == nil || resultID == "" {
		return nil, common.ErrInvalidArgument
	}
	workspaceID := workspaceScopeFromContext(ctx)
	commandCtx, err := common.BindRuntimeWorkspaceContext(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	views, err := workorchdeps.ResolveDisplayReadViews(hub, workorchdeps.ConsumerWorkorchD)
	if err != nil {
		return nil, err
	}
	if views.Result == nil {
		return nil, common.ErrNotFound
	}
	item, err := views.Result.GetResult(commandCtx, workspaceID, resultID)
	if err != nil {
		return nil, err
	}
	return resultModelFromRecord(item), nil
}

func resultModelFromRecord(item workorchprojectioncontract.ResultRecord) *resultmodel.Result {
	var closeout *runtimecontract.RuntimeResultCloseout
	if item.RuntimeCloseout != nil {
		c := item.RuntimeCloseout.CloneRaw()
		closeout = &c
	}
	var delivery *runtimecontract.RuntimeTerminalDeliveryIdentity
	if item.TerminalDelivery != nil {
		d := *item.TerminalDelivery
		delivery = &d
	}
	return &resultmodel.Result{
		Revision:             item.Revision,
		ID:                   item.ID,
		WorkspaceID:          item.WorkspaceID,
		RunID:                item.RunID,
		GoalID:               item.GoalID,
		DoDID:                item.DoDID,
		State:                item.State,
		Title:                item.Title,
		Summary:              item.Summary,
		SourceType:           item.SourceType,
		SourceRef:            item.SourceRef,
		EvidenceRefs:         append([]string(nil), item.EvidenceRefs...),
		ArtifactRefs:         append([]common.ArtifactID(nil), item.ArtifactRefs...),
		DoDAssessment:        item.DoDAssessment.Clone(),
		SummaryDetail:        item.SummaryDetail.Clone(),
		AcceptedAt:           item.AcceptedAt,
		RejectedAt:           item.RejectedAt,
		AcceptedBy:           item.AcceptedBy,
		CreatedAt:            item.CreatedAt,
		UpdatedAt:            item.UpdatedAt,
		RuntimeCloseout:      closeout,
		TerminalMaterialHash: item.TerminalMaterialHash,
		TerminalDelivery:     delivery,
	}
}

func resultModelsFromRecords(items []workorchprojectioncontract.ResultRecord) []*resultmodel.Result {
	if items == nil {
		return nil
	}
	ret := make([]*resultmodel.Result, 0, len(items))
	for _, item := range items {
		ret = append(ret, resultModelFromRecord(item))
	}
	return ret
}

func artifactModelFromRecord(item workorchprojectioncontract.ArtifactRecord) *resultmodel.Artifact {
	return &resultmodel.Artifact{
		ID:                 item.ID,
		WorkspaceID:        item.WorkspaceID,
		RunID:              item.RunID,
		ResultID:           item.ResultID,
		StepID:             item.StepID,
		ToolCallID:         item.ToolCallID,
		PatchID:            item.PatchID,
		ValidationResultID: item.ValidationResultID,
		ArtifactType:       item.ArtifactType,
		Category:           item.Category,
		Name:               item.Name,
		Summary:            item.Summary,
		URI:                item.URI,
		ContentType:        item.ContentType,
		State:              item.State,
		EvidenceRefs:       append([]string(nil), item.EvidenceRefs...),
		Metadata:           item.Metadata.Clone(),
		SourceRef:          item.SourceRef,
		TerminalDeliveryID: item.TerminalDeliveryID,
		MaterialHash:       item.MaterialHash,
		CreatedAt:          item.CreatedAt,
		UpdatedAt:          item.UpdatedAt,
	}
}

func artifactModelsFromRecords(items []workorchprojectioncontract.ArtifactRecord) []*resultmodel.Artifact {
	if items == nil {
		return nil
	}
	ret := make([]*resultmodel.Artifact, 0, len(items))
	for _, item := range items {
		ret = append(ret, artifactModelFromRecord(item))
	}
	return ret
}
