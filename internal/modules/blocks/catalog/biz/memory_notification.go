package catalog

import (
	"context"

	magicevent "github.com/muidea/magicCommon/event"
	catalogevents "github.com/muidea/workorch/internal/modules/blocks/catalog/pkg/events"
	catalogmodel "github.com/muidea/workorch/internal/modules/blocks/catalog/pkg/models"
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/eventcontract"
	workorchevents "github.com/muidea/workorch/internal/pkg/events"
	"github.com/muidea/workorch/internal/pkg/workorchgovernancecontract"
)

func (m *Biz) publishMemoryChanged(ctx context.Context, topic string, item *catalogmodel.MemoryItem) {
	if m == nil || m.EventHub() == nil || item == nil {
		return
	}
	event := magicevent.NewEventWithContext(topic, ModuleID, catalogevents.NotificationDestination, magicevent.NewHeader(), ctx, catalogevents.MemoryChangedDataFromModel(item))
	event.BindLaneKey(workorchevents.EventHubLaneKeyFor(catalogevents.Contracts(), topic, eventcontract.LaneScope{
		SubjectType: "memory", SubjectID: string(item.ID), WorkspaceID: string(item.WorkspaceID), RunID: string(item.RunID),
	}))
	m.PostEvent(event)
}

func (m *Biz) publishMemoryRecallRecorded(ctx context.Context, trace *catalogmodel.MemoryRecallTrace) {
	if m == nil || m.EventHub() == nil || trace == nil {
		return
	}
	event := magicevent.NewEventWithContext(
		catalogevents.TopicMemoryRecallRecorded,
		ModuleID,
		catalogevents.NotificationDestination,
		magicevent.NewHeader(),
		ctx,
		catalogevents.MemoryRecallRecordedData{
			TraceID:            trace.ID,
			WorkspaceID:        trace.WorkspaceID,
			RunID:              trace.RunID,
			StepID:             trace.StepID,
			Stage:              trace.Stage,
			Source:             trace.Source,
			Policy:             trace.Policy,
			Status:             trace.Status,
			ProviderID:         trace.ProviderID,
			Operation:          trace.Operation,
			RetrievedMemoryIDs: append([]common.MemoryID(nil), trace.RetrievedMemoryIDs...),
			SelectionEvidence:  memoryRecallSelectionEvidence(trace),
			Reason:             trace.Reason,
			OccurredAt:         trace.OccurredAt,
		},
	)
	event.BindLaneKey(workorchevents.EventHubLaneKeyFor(catalogevents.Contracts(), event.ID(), eventcontract.LaneScope{
		SubjectType: "memory_recall",
		SubjectID:   string(trace.ID),
		WorkspaceID: string(trace.WorkspaceID),
		RunID:       string(trace.RunID),
		StepID:      string(trace.StepID),
	}))
	m.PostEvent(event)
}

func memoryRecallSelectionEvidence(trace *catalogmodel.MemoryRecallTrace) *workorchgovernancecontract.RecallSelectionEvidence {
	if trace == nil || trace.Source != "activation" {
		return nil
	}
	return workorchgovernancecontract.CloneRecallSelectionEvidence(&workorchgovernancecontract.RecallSelectionEvidence{
		Policy: trace.Policy, Status: trace.Status, Reason: trace.Reason, ProviderID: trace.ProviderID, ModelID: trace.ModelID,
		Operation: trace.Operation, QueryTextPreview: trace.QueryTextPreview, QueryTextSHA256: trace.QueryTextSha256,
		MinScore: trace.MinScore, Limit: trace.Limit, EmbeddingModel: trace.EmbeddingModel, VectorDimension: trace.VectorDimension,
		RefreshSource: trace.RefreshSource, SelectionPolicyVersion: trace.SelectionPolicyVersion,
		CandidateMemoryIDs: append([]common.MemoryID(nil), trace.CandidateMemoryIDs...),
		SelectedMemoryIDs:  append([]common.MemoryID(nil), trace.SelectedMemoryIDs...), ExcludedMemoryIDs: append([]common.MemoryID(nil), trace.ExcludedMemoryIDs...),
		TypeQuota: memoryRecallTypeQuotaEntries(trace.TypeQuota), SelectionScores: append([]workorchgovernancecontract.RecallSelectionScore(nil), trace.SelectionScores...),
		RetrievedMemoryIDs: append([]common.MemoryID(nil), trace.RetrievedMemoryIDs...), RetrievedMemoryHits: append([]workorchgovernancecontract.RecallHit(nil), trace.RetrievedMemoryHits...),
		ContextBudget: trace.ContextBudget, SemanticRecall: workorchgovernancecontract.CloneRecallSelectionEvidence(trace.SemanticRecall), FallbackFrom: trace.FallbackFrom,
	})
}

func memoryRecallTypeQuotaEntries(values map[string]int) []workorchgovernancecontract.TypeQuotaEntry {
	if values == nil {
		return nil
	}
	ret := make([]workorchgovernancecontract.TypeQuotaEntry, 0, len(values))
	for memoryType, quota := range values {
		ret = append(ret, workorchgovernancecontract.TypeQuotaEntry{Type: memoryType, Quota: quota})
	}
	return ret
}
