package activationports

import (
	"context"
	"github.com/muidea/workorch/internal/pkg/runtimeprojection"

	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/activationcore"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/ownerreadports"
	memorymodel "github.com/muidea/workorch/internal/modules/blocks/catalog/pkg/models"
	llmcommon "github.com/muidea/workorch/internal/modules/blocks/llm/pkg/common"
	"github.com/muidea/workorch/internal/pkg/workorchprojectioncontract"
)

func semanticMemoryItems(ctx context.Context, opts MemorySelectionOptions) ([]*memorymodel.MemoryItem, *runtimeprojection.MemorySelectionEvidence, bool) {
	if opts.EmbeddingProviderConfig != nil {
		return nil, &runtimeprojection.MemorySelectionEvidence{
			Policy: "semantic_vector_search",
			Status: "degraded",
			Reason: opts.EmbeddingProviderConfig.Error(),
		}, true
	}
	target := opts.EmbeddingTarget.Normalized()
	if target.Validate() != nil {
		return nil, nil, false
	}
	queryText := activationcore.MemoryRetrievalQueryText(opts.Goal, opts.DoD)
	evidence := &runtimeprojection.MemorySelectionEvidence{
		Policy:              "semantic_vector_search",
		ProviderID:          target.ProviderID,
		ModelID:             target.ModelID,
		Operation:           llmcommon.ProviderOperationEmbeddings,
		QueryTextPreview:    activationcore.PreviewRetrievalQuery(queryText),
		QueryTextSHA256:     activationcore.SHA256Hex(queryText),
		MinScore:            0.1,
		Limit:               100,
		RefreshSource:       "semantic_vector_search",
		RetrievedMemoryIDs:  []string{},
		RetrievedMemoryHits: []runtimeprojection.MemorySelectionHit{},
	}
	embedding, err := GenerateEmbedding(ctx, opts.Hub, opts.WorkspaceID, target, queryText)
	if err != nil {
		evidence.Status = "degraded"
		evidence.Reason = err.Error()
		return nil, evidence, true
	}
	items, err := ownerreadports.SearchMemoryByOwnerCommand(ctx, opts.Hub, workorchprojectioncontract.MemorySearchQuery{
		WorkspaceID: opts.WorkspaceID,
		Vector:      embedding.Vector,
		MinScore:    0.1,
		Limit:       100,
	})
	if err != nil {
		evidence.Status = "degraded"
		evidence.Reason = err.Error()
		return nil, evidence, true
	}
	evidence.Status = "selected"
	evidence.EmbeddingModel = embedding.Model
	evidence.VectorDimension = len(embedding.Vector)
	return items, evidence, true
}
