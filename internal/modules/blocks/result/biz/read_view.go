package result

import (
	"context"
	"strings"

	resultevents "github.com/muidea/workorch/internal/modules/blocks/result/pkg/events"
	resultmodel "github.com/muidea/workorch/internal/modules/blocks/result/pkg/models"
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/workorchprojectioncontract"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

type readView struct {
	biz *Biz
}

func (m *Biz) ReadView() workorchprojectioncontract.ResultReadView {
	return readView{biz: m}
}

func (r readView) GetResult(ctx context.Context, workspaceID common.WorkspaceID, resultID common.ResultID) (workorchprojectioncontract.ResultRecord, error) {
	if r.biz == nil || ctx == nil || workspaceID == "" || resultID == "" {
		return workorchprojectioncontract.ResultRecord{}, common.ErrInvalidArgument
	}
	if err := ctx.Err(); err != nil {
		return workorchprojectioncontract.ResultRecord{}, err
	}
	leave, err := r.biz.enterOwner(true)
	if err != nil {
		return workorchprojectioncontract.ResultRecord{}, err
	}
	defer leave()
	if r.biz.service == nil {
		return workorchprojectioncontract.ResultRecord{}, common.ErrInvalidArgument
	}
	commandCtx, err := resultCommandContext(ctx, workspaceID)
	if err != nil {
		return workorchprojectioncontract.ResultRecord{}, err
	}
	unlock := r.biz.lockWorkspaceMutation(workspaceID)
	defer unlock()
	item, err := r.biz.service.GetResult(commandCtx, resultID)
	if err != nil {
		return workorchprojectioncontract.ResultRecord{}, err
	}
	if item.WorkspaceID != workspaceID {
		return workorchprojectioncontract.ResultRecord{}, common.ErrConflict
	}
	return resultRecordFromModel(item).Clone(), nil
}

func (r readView) ListResultsByWorkspace(ctx context.Context, workspaceID common.WorkspaceID) ([]workorchprojectioncontract.ResultRecord, error) {
	if r.biz == nil || ctx == nil || workspaceID == "" {
		return nil, common.ErrInvalidArgument
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	leave, err := r.biz.enterOwner(true)
	if err != nil {
		return nil, err
	}
	defer leave()
	if r.biz.service == nil {
		return nil, common.ErrInvalidArgument
	}
	commandCtx, err := resultCommandContext(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	unlock := r.biz.lockWorkspaceMutation(workspaceID)
	defer unlock()
	items, err := r.biz.service.ListResultsByWorkspace(commandCtx, workspaceID)
	if err != nil {
		return nil, err
	}
	return resultRecordsFromModels(items), nil
}

func (r readView) ListResultsByRun(ctx context.Context, workspaceID common.WorkspaceID, runID common.RunID) ([]workorchprojectioncontract.ResultRecord, error) {
	if r.biz == nil || ctx == nil || workspaceID == "" || runID == "" {
		return nil, common.ErrInvalidArgument
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	leave, err := r.biz.enterOwner(true)
	if err != nil {
		return nil, err
	}
	defer leave()
	if r.biz.service == nil {
		return nil, common.ErrInvalidArgument
	}
	commandCtx, err := resultCommandContext(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	unlock := r.biz.lockWorkspaceMutation(workspaceID)
	defer unlock()
	items, err := r.biz.service.ListResultsByRun(commandCtx, runID)
	if err != nil {
		return nil, err
	}
	return resultRecordsFromModels(items), nil
}

func (r readView) ListArtifactsByWorkspace(ctx context.Context, workspaceID common.WorkspaceID) ([]workorchprojectioncontract.ArtifactRecord, error) {
	if r.biz == nil || ctx == nil || workspaceID == "" {
		return nil, common.ErrInvalidArgument
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	leave, err := r.biz.enterOwner(true)
	if err != nil {
		return nil, err
	}
	defer leave()
	if r.biz.service == nil {
		return nil, common.ErrInvalidArgument
	}
	commandCtx, err := resultCommandContext(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	unlock := r.biz.lockWorkspaceMutation(workspaceID)
	defer unlock()
	items, err := r.biz.service.ListArtifactsByWorkspace(commandCtx, workspaceID)
	if err != nil {
		return nil, err
	}
	return artifactRecordsFromModels(items), nil
}

func (r readView) ListArtifactsByRun(ctx context.Context, workspaceID common.WorkspaceID, runID common.RunID) ([]workorchprojectioncontract.ArtifactRecord, error) {
	if r.biz == nil || ctx == nil || workspaceID == "" || runID == "" {
		return nil, common.ErrInvalidArgument
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	leave, err := r.biz.enterOwner(true)
	if err != nil {
		return nil, err
	}
	defer leave()
	if r.biz.service == nil {
		return nil, common.ErrInvalidArgument
	}
	commandCtx, err := resultCommandContext(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	unlock := r.biz.lockWorkspaceMutation(workspaceID)
	defer unlock()
	items, err := r.biz.service.ListArtifactsByRun(commandCtx, runID)
	if err != nil {
		return nil, err
	}
	return artifactRecordsFromModels(items), nil
}

func (r readView) ListArtifactsByResult(ctx context.Context, workspaceID common.WorkspaceID, resultID common.ResultID) ([]workorchprojectioncontract.ArtifactRecord, error) {
	if r.biz == nil || ctx == nil || workspaceID == "" || resultID == "" {
		return nil, common.ErrInvalidArgument
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	leave, err := r.biz.enterOwner(true)
	if err != nil {
		return nil, err
	}
	defer leave()
	if r.biz.service == nil {
		return nil, common.ErrInvalidArgument
	}
	commandCtx, err := resultCommandContext(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	unlock := r.biz.lockWorkspaceMutation(workspaceID)
	defer unlock()
	items, err := r.biz.service.ListArtifactsByResult(commandCtx, resultID)
	if err != nil {
		return nil, err
	}
	return artifactRecordsFromModels(items), nil
}

func (r readView) ReadArtifactContent(ctx context.Context, workspaceID common.WorkspaceID, runID common.RunID, uri string) (workorchprojectioncontract.ArtifactContentRead, error) {
	uri = strings.TrimSpace(uri)
	if r.biz == nil || ctx == nil || workspaceID == "" || runID == "" || uri == "" {
		return workorchprojectioncontract.ArtifactContentRead{}, common.ErrInvalidArgument
	}
	if err := ctx.Err(); err != nil {
		return workorchprojectioncontract.ArtifactContentRead{}, err
	}
	leave, err := r.biz.enterOwner(true)
	if err != nil {
		return workorchprojectioncontract.ArtifactContentRead{}, err
	}
	defer leave()
	if r.biz.service == nil {
		return workorchprojectioncontract.ArtifactContentRead{}, common.ErrInvalidArgument
	}
	commandCtx, err := resultCommandContext(ctx, workspaceID)
	if err != nil {
		return workorchprojectioncontract.ArtifactContentRead{}, err
	}
	unlock := r.biz.lockWorkspaceMutation(workspaceID)
	defer unlock()
	item, err := r.biz.service.ReadArtifactContent(commandCtx, workspaceID, runID, uri)
	if err != nil {
		return workorchprojectioncontract.ArtifactContentRead{}, err
	}
	if err := item.Validate(); err != nil {
		return workorchprojectioncontract.ArtifactContentRead{}, err
	}
	return workorchprojectioncontract.ArtifactContentRead{
		ArtifactID:    item.ArtifactID,
		WorkspaceID:   item.WorkspaceID,
		RunID:         item.RunID,
		URI:           item.URI,
		FileName:      item.FileName,
		ContentType:   item.ContentType,
		Content:       append([]byte(nil), item.Content...),
		ContentSHA256: item.ContentSHA256,
	}, nil
}

func resultRecordFromModel(item *resultmodel.Result) workorchprojectioncontract.ResultRecord {
	if item == nil {
		return workorchprojectioncontract.ResultRecord{}
	}
	cloned := resultevents.CloneResult(item)
	var delivery *runtimecontract.RuntimeTerminalDeliveryIdentity
	if cloned.TerminalDelivery != nil {
		v := *cloned.TerminalDelivery
		delivery = &v
	}
	return workorchprojectioncontract.ResultRecord{
		Revision:             cloned.Revision,
		ID:                   cloned.ID,
		WorkspaceID:          cloned.WorkspaceID,
		RunID:                cloned.RunID,
		GoalID:               cloned.GoalID,
		DoDID:                cloned.DoDID,
		State:                cloned.State,
		Title:                cloned.Title,
		Summary:              cloned.Summary,
		SourceType:           cloned.SourceType,
		SourceRef:            cloned.SourceRef,
		EvidenceRefs:         append([]string(nil), cloned.EvidenceRefs...),
		ArtifactRefs:         append([]common.ArtifactID(nil), cloned.ArtifactRefs...),
		DoDAssessment:        cloned.DoDAssessment,
		SummaryDetail:        cloned.SummaryDetail,
		AcceptedAt:           cloned.AcceptedAt,
		RejectedAt:           cloned.RejectedAt,
		AcceptedBy:           cloned.AcceptedBy,
		CreatedAt:            cloned.CreatedAt,
		UpdatedAt:            cloned.UpdatedAt,
		RuntimeCloseout:      cloned.RuntimeCloseout,
		TerminalMaterialHash: cloned.TerminalMaterialHash,
		TerminalDelivery:     delivery,
	}
}

func resultRecordsFromModels(items []*resultmodel.Result) []workorchprojectioncontract.ResultRecord {
	if items == nil {
		return nil
	}
	ret := make([]workorchprojectioncontract.ResultRecord, 0, len(items))
	for _, item := range items {
		ret = append(ret, resultRecordFromModel(item))
	}
	return ret
}

func artifactRecordFromModel(item *resultmodel.Artifact) workorchprojectioncontract.ArtifactRecord {
	if item == nil {
		return workorchprojectioncontract.ArtifactRecord{}
	}
	cloned := resultevents.CloneArtifact(item)
	return workorchprojectioncontract.ArtifactRecord{
		ID:                 cloned.ID,
		WorkspaceID:        cloned.WorkspaceID,
		RunID:              cloned.RunID,
		ResultID:           cloned.ResultID,
		StepID:             cloned.StepID,
		ToolCallID:         cloned.ToolCallID,
		PatchID:            cloned.PatchID,
		ValidationResultID: cloned.ValidationResultID,
		ArtifactType:       cloned.ArtifactType,
		Category:           cloned.Category,
		Name:               cloned.Name,
		Summary:            cloned.Summary,
		URI:                cloned.URI,
		ContentType:        cloned.ContentType,
		State:              cloned.State,
		EvidenceRefs:       append([]string(nil), cloned.EvidenceRefs...),
		Metadata:           cloned.Metadata,
		SourceRef:          cloned.SourceRef,
		TerminalDeliveryID: cloned.TerminalDeliveryID,
		MaterialHash:       cloned.MaterialHash,
		CreatedAt:          cloned.CreatedAt,
		UpdatedAt:          cloned.UpdatedAt,
	}
}

func artifactRecordsFromModels(items []*resultmodel.Artifact) []workorchprojectioncontract.ArtifactRecord {
	if items == nil {
		return nil
	}
	ret := make([]workorchprojectioncontract.ArtifactRecord, 0, len(items))
	for _, item := range items {
		ret = append(ret, artifactRecordFromModel(item))
	}
	return ret
}

var _ workorchprojectioncontract.ResultReadView = readView{}
