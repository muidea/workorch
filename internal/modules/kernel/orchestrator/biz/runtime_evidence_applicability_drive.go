package orchestrator

import (
	"context"
	"fmt"

	runtime "github.com/muidea/workorch/internal/modules/kernel/orchestrator/biz/runtime"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

// SM-4 only coordinates concrete owner reads. It cannot judge the response,
// change receipt provenance, grant credit, or choose a reopen transition.
func (m *Biz) driveRuntimeEvidenceApplicability(ctx context.Context, aggregate runtime.RuntimeAggregate) (runtime.RuntimeAggregate, bool, error) {
	region := startRuntimeTraceRegion(ctx, "workorch.runtime.applicability")
	defer region.End()
	reads, err := aggregate.EvidenceApplicabilityRead()
	if err != nil || len(reads) == 0 {
		return aggregate, false, err
	}
	observations := make([]runtimecontract.RuntimeEvidenceApplicabilityEventObservation, len(reads))
	var shellIndices []int
	var shellItems []runtime.RuntimeEvidenceApplicabilityReadItem
	for i, item := range reads {
		descriptor, found := runtimecontract.RuntimeOperationDescriptorForKind(item.Source.Operation.Kind)
		if !found {
			return runtime.RuntimeAggregate{}, false, fmt.Errorf("versioned evidence applicability has no concrete owner query for %q", item.Source.Operation.Kind)
		}
		switch descriptor.OwnerModuleID {
		case runtimecontract.RuntimeModuleFile:
			current, observed, queryErr := m.queryRuntimeFileMutationApplicabilityFromSource(ctx, item.Source, aggregate.StateRevision, item.Request.RequestID)
			if queryErr != nil {
				return runtime.RuntimeAggregate{}, false, queryErr // failed read is never a missing observation
			}
			observations[i] = runtimecontract.RuntimeEvidenceApplicabilityEventObservation{
				Request:                 item.Request,
				RecordedAtStateRevision: item.Request.IssuedAtStateRevision + 1,
				Missing:                 !observed,
				CurrentDependencies:     current,
			}
		case runtimecontract.RuntimeModuleShell:
			shellIndices = append(shellIndices, i)
			shellItems = append(shellItems, item)
		default:
			return runtime.RuntimeAggregate{}, false, fmt.Errorf("versioned evidence applicability has no concrete owner query for %q", item.Source.Operation.Kind)
		}
	}
	if len(shellItems) > 0 {
		results, queryErr := m.queryRuntimeShellApplicabilityBatch(ctx, aggregate.Facts.WorkspaceID, aggregate.Facts.RunID, aggregate.StateRevision, shellItems)
		if queryErr != nil {
			return runtime.RuntimeAggregate{}, false, queryErr // failed read is never a missing observation
		}
		for idx, res := range results {
			origIdx := shellIndices[idx]
			req := reads[origIdx].Request
			observations[origIdx] = runtimecontract.RuntimeEvidenceApplicabilityEventObservation{
				Request:                 req,
				RecordedAtStateRevision: req.IssuedAtStateRevision + 1,
				Missing:                 res.Missing,
				CurrentDependencies:     res.CurrentDependencies,
			}
		}
	}
	updated, err := m.submitRuntimeInternalEvent(ctx, runtime.RuntimeInternalEvent{
		Kind:  runtime.RuntimeInternalEventEvidenceApplicabilityObserved,
		Scope: runtime.RuntimeInternalEventScope{WorkspaceID: aggregate.Facts.WorkspaceID, RunID: aggregate.Facts.RunID},
		Authority: &runtime.RuntimeInternalAuthorityPayload{
			EvidenceApplicabilityBatch: observations,
		},
	})
	return updated.Aggregate, err == nil, err
}
