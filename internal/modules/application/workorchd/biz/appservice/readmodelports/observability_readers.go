package readmodelports

import (
	"context"

	magicevent "github.com/muidea/magicCommon/event"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/ownerreadports"
	memorymodel "github.com/muidea/workorch/internal/modules/blocks/catalog/pkg/models"
	eventstreammodel "github.com/muidea/workorch/internal/modules/blocks/eventstream/pkg/models"
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/workorchdeps"
	"github.com/muidea/workorch/internal/pkg/workorchprojectioncontract"
)

type EventRecordReader struct {
	Hub magicevent.Hub
}

func (r EventRecordReader) List(ctx context.Context, query workorchprojectioncontract.EventRecordQuery) ([]*eventstreammodel.EventRecord, error) {
	return ownerreadports.ListEventRecordsByOwnerCommand(ctx, r.Hub, query)
}

type MemoryRecallTraceReader struct {
	Hub magicevent.Hub
}

func (r MemoryRecallTraceReader) List(ctx context.Context, query workorchprojectioncontract.MemoryRecallTraceQuery) ([]*memorymodel.MemoryRecallTrace, error) {
	if r.Hub == nil {
		return nil, common.ErrInvalidArgument
	}
	views, err := workorchdeps.ResolveDisplayReadViews(r.Hub, workorchdeps.ConsumerWorkorchD)
	if err != nil {
		return nil, err
	}
	if views.Catalog == nil {
		return nil, common.ErrNotFound
	}
	records, err := views.Catalog.ListMemoryRecallTraces(ctx, query)
	if err != nil {
		return nil, err
	}
	ret := make([]*memorymodel.MemoryRecallTrace, 0, len(records))
	for _, record := range records {
		cloned := record.Clone()
		ret = append(ret, &memorymodel.MemoryRecallTrace{
			ID:                     cloned.ID,
			WorkspaceID:            cloned.WorkspaceID,
			RunID:                  cloned.RunID,
			StepID:                 cloned.StepID,
			GraphNodeID:            cloned.GraphNodeID,
			Stage:                  cloned.Stage,
			Source:                 cloned.Source,
			Policy:                 cloned.Policy,
			Status:                 cloned.Status,
			ProviderID:             cloned.ProviderID,
			ModelID:                cloned.ModelID,
			Operation:              cloned.Operation,
			QueryTextPreview:       cloned.QueryTextPreview,
			QueryTextSha256:        cloned.QueryTextSha256,
			MinScore:               cloned.MinScore,
			Limit:                  cloned.Limit,
			EmbeddingModel:         cloned.EmbeddingModel,
			VectorDimension:        cloned.VectorDimension,
			RefreshSource:          cloned.RefreshSource,
			SelectionPolicyVersion: cloned.SelectionPolicyVersion,
			CandidateMemoryIDs:     cloned.CandidateMemoryIDs,
			SelectedMemoryIDs:      cloned.SelectedMemoryIDs,
			ExcludedMemoryIDs:      cloned.ExcludedMemoryIDs,
			TypeQuota:              cloned.TypeQuota,
			SelectionScores:        cloned.SelectionScores,
			RetrievedMemoryIDs:     cloned.RetrievedMemoryIDs,
			RetrievedMemoryHits:    cloned.RetrievedMemoryHits,
			ContextBudget:          cloned.ContextBudget,
			SemanticRecall:         cloned.SemanticRecall,
			FallbackFrom:           cloned.FallbackFrom,
			Reason:                 cloned.Reason,
			OccurredAt:             cloned.OccurredAt,
			EvidenceRef:            cloned.EvidenceRef,
		})
	}
	return ret, nil
}
