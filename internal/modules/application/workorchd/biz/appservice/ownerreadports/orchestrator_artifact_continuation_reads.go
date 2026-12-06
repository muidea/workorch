package ownerreadports

import (
	"context"
	"maps"

	magicevent "github.com/muidea/magicCommon/event"
	"github.com/muidea/workorch/internal/pkg/common"
	orchestratormodel "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

func ListArtifactContinuationsByRunOwnerCommand(ctx context.Context, hub magicevent.Hub, runID common.RunID) ([]*orchestratormodel.ArtifactContinuation, error) {
	if hub == nil || runID == "" {
		return nil, common.ErrInvalidArgument
	}
	view, err := resolveOrchestratorReadView(hub)
	if err != nil {
		return nil, err
	}
	workspaceID := workspaceScopeFromContext(ctx)
	records, err := view.ListArtifactContinuationsByRun(ctx, workspaceID, runID)
	if err != nil {
		return nil, err
	}
	ret := make([]*orchestratormodel.ArtifactContinuation, 0, len(records))
	for i := range records {
		cloned := records[i]
		if cloned.CoverageTargets != nil {
			cloned.CoverageTargets = append([]string(nil), cloned.CoverageTargets...)
		}
		if cloned.ReceivedSequences != nil {
			cloned.ReceivedSequences = append([]int(nil), cloned.ReceivedSequences...)
		}
		if cloned.ReceivedChunkHashes != nil {
			cloned.ReceivedChunkHashes = maps.Clone(cloned.ReceivedChunkHashes)
		}
		if cloned.RetryCounters != nil {
			cloned.RetryCounters = maps.Clone(cloned.RetryCounters)
		}
		if cloned.EvidenceRefs != nil {
			cloned.EvidenceRefs = append([]string(nil), cloned.EvidenceRefs...)
		}
		cloned.Metadata = cloned.Metadata.Clone()
		ret = append(ret, &cloned)
	}
	return ret, nil
}
