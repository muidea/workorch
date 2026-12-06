package eventstream

import (
	"context"

	basebiz "github.com/muidea/workorch/internal/modules/base/biz"
	eventstreamevents "github.com/muidea/workorch/internal/modules/blocks/eventstream/pkg/events"
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/workorchprojectioncontract"
)

type readView struct {
	biz *Biz
}

func (s *Biz) ReadView() workorchprojectioncontract.EventStreamReadView {
	return readView{biz: s}
}

func (r readView) ListEvents(ctx context.Context, query workorchprojectioncontract.EventRecordQuery) ([]workorchprojectioncontract.Record, error) {
	if r.biz == nil || ctx == nil {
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
	if r.biz.repo == nil {
		return nil, common.ErrInvalidArgument
	}
	normalized, err := (eventstreamevents.EventQuery{
		WorkspaceID:    query.WorkspaceID,
		RunID:          query.RunID,
		Topic:          query.Topic,
		ExcludeTopics:  append([]string(nil), query.ExcludeTopics...),
		SubjectType:    query.SubjectType,
		SubjectID:      query.SubjectID,
		CursorAfterID:  query.CursorAfterID,
		OccurredAfter:  query.OccurredAfter,
		OccurredBefore: query.OccurredBefore,
		Limit:          query.Limit,
		IncludePayload: query.IncludePayload,
	}).Normalized()
	if err != nil {
		return nil, err
	}
	boundCtx := ctx
	if normalized.WorkspaceID != "" {
		boundCtx, err = common.BindRuntimeWorkspaceContext(boundCtx, normalized.WorkspaceID)
		if err != nil {
			return nil, err
		}
	}
	items, err := r.biz.listEvents(boundCtx, workorchprojectioncontract.EventRecordQuery{
		WorkspaceID:    normalized.WorkspaceID,
		RunID:          normalized.RunID,
		Topic:          normalized.Topic,
		ExcludeTopics:  append([]string(nil), normalized.ExcludeTopics...),
		SubjectType:    normalized.SubjectType,
		SubjectID:      normalized.SubjectID,
		CursorAfterID:  normalized.CursorAfterID,
		OccurredAfter:  normalized.OccurredAfter,
		OccurredBefore: normalized.OccurredBefore,
		Limit:          normalized.Limit,
		IncludePayload: normalized.IncludePayload,
	})
	if err != nil {
		return nil, err
	}
	ret := make([]workorchprojectioncontract.Record, 0, len(items))
	for _, item := range items {
		data, convertErr := eventstreamevents.EventRecordDataFromModel(item)
		if convertErr != nil {
			return nil, convertErr
		}
		ret = append(ret, workorchprojectioncontract.Record(data).Clone())
	}
	return ret, nil
}

func (r readView) GetHighWatermarks(ctx context.Context, workspaceIDs []common.WorkspaceID) ([]workorchprojectioncontract.WorkspaceHighWatermark, error) {
	if r.biz == nil || ctx == nil {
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
	normalized, err := (eventstreamevents.HighWatermarksCommand{WorkspaceIDs: workspaceIDs}).Normalized()
	if err != nil {
		return nil, err
	}
	items, err := r.biz.highWatermarks(ctx, normalized.WorkspaceIDs)
	if err != nil {
		return nil, err
	}
	if err := (eventstreamevents.HighWatermarksResult{HighWatermarks: items}).ValidateFor(normalized); err != nil {
		return nil, err
	}
	ret := make([]workorchprojectioncontract.WorkspaceHighWatermark, 0, len(items))
	for _, item := range items {
		ret = append(ret, workorchprojectioncontract.WorkspaceHighWatermark{
			WorkspaceID: item.WorkspaceID,
			Revision:    item.Revision,
		})
	}
	return ret, nil
}

var _ workorchprojectioncontract.EventStreamReadView = readView{}
var _ = basebiz.ErrLifecycleClosing
