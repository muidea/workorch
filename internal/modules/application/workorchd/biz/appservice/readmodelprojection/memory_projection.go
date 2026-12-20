package readmodelprojection

import (
	"strings"

	memorymodel "github.com/muidea/workorch/internal/modules/blocks/catalog/pkg/models"
	"github.com/muidea/workorch/internal/pkg/workorchgovernancecontract"
	projectioncontract "github.com/muidea/workorch/internal/pkg/workorchprojectioncontract"
	orchestratormodel "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

// source: memory.go

func mapMemoryRecallTraces(items []*memorymodel.MemoryRecallTrace) []projectioncontract.MemoryRecallTrace {
	if len(items) == 0 {
		return nil
	}
	ret := make([]projectioncontract.MemoryRecallTrace, 0, len(items))
	for _, item := range items {
		if item == nil {
			continue
		}
		ret = append(ret, mapMemoryRecallTrace(item))
	}
	if len(ret) == 0 {
		return nil
	}
	return ret
}

// source: memory_recall_trace.go

func mapMemoryRecallTrace(item *memorymodel.MemoryRecallTrace) projectioncontract.MemoryRecallTrace {
	return projectioncontract.MemoryRecallTrace{
		ID:                     string(item.ID),
		WorkspaceID:            string(item.WorkspaceID),
		RunID:                  string(item.RunID),
		StepID:                 string(item.StepID),
		GraphNodeID:            item.GraphNodeID,
		Stage:                  item.Stage,
		Source:                 item.Source,
		Policy:                 item.Policy,
		Status:                 item.Status,
		ProviderID:             item.ProviderID,
		ModelID:                item.ModelID,
		Operation:              item.Operation,
		QueryTextPreview:       item.QueryTextPreview,
		QueryTextSha256:        item.QueryTextSha256,
		MinScore:               item.MinScore,
		Limit:                  item.Limit,
		EmbeddingModel:         item.EmbeddingModel,
		VectorDimension:        item.VectorDimension,
		RefreshSource:          item.RefreshSource,
		SelectionPolicyVersion: item.SelectionPolicyVersion,
		CandidateMemoryIDs:     memoryIDsToReadModelStrings(item.CandidateMemoryIDs),
		SelectedMemoryIDs:      memoryIDsToReadModelStrings(item.SelectedMemoryIDs),
		ExcludedMemoryIDs:      memoryIDsToReadModelStrings(item.ExcludedMemoryIDs),
		TypeQuota:              cloneReadModelIntMap(item.TypeQuota),
		SelectionScores:        append([]workorchgovernancecontract.RecallSelectionScore(nil), item.SelectionScores...),
		RetrievedMemoryIDs:     memoryIDsToReadModelStrings(item.RetrievedMemoryIDs),
		RetrievedMemoryHits:    append([]workorchgovernancecontract.RecallHit(nil), item.RetrievedMemoryHits...),
		ContextBudget:          item.ContextBudget,
		SemanticRecall:         workorchgovernancecontract.CloneRecallSelectionEvidence(item.SemanticRecall),
		FallbackFrom:           item.FallbackFrom,
		Reason:                 item.Reason,
		OccurredAt:             item.OccurredAt,
		EvidenceRef:            item.EvidenceRef,
	}
}

// source: artifact_continuation_values.go

func artifactContinuationProgress(item *orchestratormodel.ArtifactContinuation) map[string]any {
	progress := map[string]any{}
	if item.ExpectedSequence > 0 {
		progress["expectedSequence"] = item.ExpectedSequence
	}
	if len(item.ReceivedSequences) > 0 {
		progress["receivedCount"] = len(item.ReceivedSequences)
		progress["lastReceivedSequence"] = item.ReceivedSequences[len(item.ReceivedSequences)-1]
	}
	if item.BytesWritten > 0 {
		progress["bytesWritten"] = item.BytesWritten
	}
	if len(progress) == 0 {
		return nil
	}
	return progress
}

func artifactContinuationFailureReason(item *orchestratormodel.ArtifactContinuation) string {
	if item == nil || len(item.Metadata.Fields) == 0 {
		return ""
	}
	if failure, _ := item.Metadata.String("failureError"); strings.TrimSpace(failure) != "" {
		return strings.TrimSpace(failure)
	}
	if failure, _ := item.Metadata.String("applyFailure"); strings.TrimSpace(failure) != "" {
		return strings.TrimSpace(failure)
	}
	return ""
}
