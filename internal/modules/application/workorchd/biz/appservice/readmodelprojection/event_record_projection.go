package readmodelprojection

import (
	"strings"

	eventstreammodel "github.com/muidea/workorch/internal/modules/blocks/eventstream/pkg/models"
	"github.com/muidea/workorch/internal/modules/blocks/eventstream/pkg/recordpayload"
	llmcommon "github.com/muidea/workorch/internal/modules/blocks/llm/pkg/common"
	orchestratorevents "github.com/muidea/workorch/internal/modules/kernel/orchestrator/pkg/events"
	"github.com/muidea/workorch/internal/pkg/workorcheventpayload"
	projectioncontract "github.com/muidea/workorch/internal/pkg/workorchprojectioncontract"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

// source: timeline_event_items.go

func persistedEventTimelineItem(item projectioncontract.EventRecord) projectioncontract.RuntimeTimelineItem {
	runState, _ := item.Payload.String(recordpayload.PayloadKeyState)
	return projectioncontract.RuntimeTimelineItem{
		Source:     "persisted_event",
		Type:       item.SubjectType,
		ID:         item.ID,
		Topic:      item.Topic,
		RunState:   runState,
		StepID:     item.StepID,
		OccurredAt: item.OccurredAt,
		Data:       item.Payload.Map(),
	}
}

func observedEventTimelineItem(item projectioncontract.ObservedView) projectioncontract.RuntimeTimelineItem {
	return projectioncontract.RuntimeTimelineItem{
		Source:     "event",
		Type:       item.SubjectType,
		ID:         item.SubjectID,
		Topic:      item.Topic,
		StepID:     item.StepID,
		OccurredAt: item.OccurredAt,
		Data:       cloneReadModelMap(item.Payload),
	}
}

// source: event_projected_record_item.go

func mapProjectedEventRecord(item *eventstreammodel.EventRecord) (projectioncontract.EventRecord, bool) {
	if item == nil {
		return projectioncontract.EventRecord{}, false
	}
	return mapEventRecordWithPayload(item, projectEventPayload(item.Payload))
}

func mapEventRecordWithPayload(item *eventstreammodel.EventRecord, payload workorcheventpayload.Payload) (projectioncontract.EventRecord, bool) {
	if item == nil {
		return projectioncontract.EventRecord{}, false
	}
	return projectioncontract.EventRecord{
		ID:             string(item.ID),
		Version:        item.Version,
		Topic:          item.Topic,
		OccurredAt:     item.OccurredAt,
		SourceModule:   item.SourceModule,
		SubjectType:    item.SubjectType,
		SubjectID:      item.SubjectID,
		WorkspaceID:    string(item.WorkspaceID),
		RunID:          string(item.RunID),
		StepID:         string(item.StepID),
		StreamPosition: item.StreamPosition,
		Revision:       item.Revision,
		Payload:        payload.Clone(),
		PayloadSummary: item.PayloadSummary.Clone(),
		PayloadRef:     item.PayloadRef,
	}, true
}

// source: event_payload_projection.go

// WD5 mechanical consolidation: same import contract; source list follows.

// source: event_graph_canonicalization.go

func canonicalizeEventRecordGraphNodes(value any) []map[string]any {
	nodes := readModelMapSliceValue(value)
	if len(nodes) == 0 {
		return nil
	}
	for idx := range nodes {
		if kind, ok := nodes[idx]["kind"].(string); ok {
			nodes[idx]["kind"] = llmcommon.CanonicalRuntimeBlockKind(kind)
		}
	}
	return nodes
}

// source: event_projection_helpers.go

func canonicalStepKind(kind string) string {
	return llmcommon.CanonicalRuntimeBlockKind(kind)
}

func cloneMap(input map[string]any) map[string]any {
	return cloneReadModelMap(input)
}

func mapDynamicValue(value any) map[string]any {
	return readModelMapValue(value)
}

func mapDynamicSliceValue(value any) []map[string]any {
	return readModelMapSliceValue(value)
}

// source: event_record_projection.go

// WD5 mechanical consolidation: same import contract; source list follows.

// source: event.go

func mapEventRecords(items []*eventstreammodel.EventRecord) []projectioncontract.EventRecord {
	if len(items) == 0 {
		return nil
	}
	ret := make([]projectioncontract.EventRecord, 0, len(items))
	for _, item := range items {
		if item == nil {
			continue
		}
		projected, ok := mapEventRecordWithPayload(item, item.Payload)
		if !ok {
			continue
		}
		ret = append(ret, projected)
	}
	if len(ret) == 0 {
		return nil
	}
	return ret
}

// source: event_projected_records.go

func mapProjectedEventRecords(items []*eventstreammodel.EventRecord) []projectioncontract.EventRecord {
	if len(items) == 0 {
		return nil
	}
	ret := make([]projectioncontract.EventRecord, 0, len(items))
	for _, item := range items {
		projected, ok := mapProjectedEventRecord(item)
		if !ok {
			continue
		}
		ret = append(ret, projected)
	}
	if len(ret) == 0 {
		return nil
	}
	return ret
}

// source: runtime_operation_evidence.go

// committedRuntimeOperationEvidenceRefs projects the canonical identity of
// every operation whose evidence transition is already present in the bounded
// Acceptance read model. It deliberately excludes owner-committed,
// governance-pending and outcome-unknown executions: those are operation
// observations, but no SM-3 evidence commit exists yet.
func committedRuntimeOperationEvidenceRefs(operations []projectioncontract.RuntimeOperationStatus) []string {
	refs := make([]string, 0, len(operations))
	for _, operation := range operations {
		if strings.TrimSpace(operation.ExecutionState) != string(runtimecontract.OperationExecutionEvidenceCommitted) {
			continue
		}
		if ref := orchestratorRuntimeOperationEvidenceRef(operation.DispatchID, operation.OperationID); ref != "" {
			refs = append(refs, ref)
		}
	}
	return compactUniqueStrings(refs)
}

func orchestratorRuntimeOperationEvidenceRef(dispatchID string, operationID string) string {
	dispatchID = strings.TrimSpace(dispatchID)
	operationID = strings.TrimSpace(operationID)
	if dispatchID == "" || operationID == "" {
		return ""
	}
	return orchestratorevents.RuntimeOperationSourceRef(dispatchID, operationID)
}
