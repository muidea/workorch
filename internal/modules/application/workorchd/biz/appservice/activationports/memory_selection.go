package activationports

import (
	"context"
	"fmt"
	"strings"
	"sync"

	magicevent "github.com/muidea/magicCommon/event"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/activationcore"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/ownerreadports"
	modulecommon "github.com/muidea/workorch/internal/modules/application/workorchd/pkg/common"
	memorymodel "github.com/muidea/workorch/internal/modules/blocks/catalog/pkg/models"
	llmcommon "github.com/muidea/workorch/internal/modules/blocks/llm/pkg/common"
	llmevents "github.com/muidea/workorch/internal/modules/blocks/llm/pkg/events"
	llmmodels "github.com/muidea/workorch/internal/modules/blocks/llm/pkg/models"
	workspacemodel "github.com/muidea/workorch/internal/modules/kernel/workspace/pkg/models"
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/eventcontract"
	"github.com/muidea/workorch/internal/pkg/events"
	"github.com/muidea/workorch/internal/pkg/runtimeprojection"
	"github.com/muidea/workorch/internal/pkg/workorchgovernancecontract"
	"github.com/muidea/workorch/internal/pkg/workorchprojectioncontract"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

// source: embedding.go

func GenerateEmbedding(ctx context.Context, hub magicevent.Hub, workspaceID common.WorkspaceID, target runtimecontract.ProviderModelTarget, input string) (llmmodels.ProviderEmbeddingResult, error) {
	target = target.Normalized()
	if hub == nil || workspaceID == "" || target.Validate() != nil || strings.TrimSpace(input) == "" {
		return llmmodels.ProviderEmbeddingResult{}, common.ErrInvalidArgument
	}
	command := llmevents.GenerateEmbeddingCommand{
		WorkspaceID: workspaceID,
		Target:      target,
		Input:       input,
	}
	ev := magicevent.NewEventWithContext(llmevents.TopicLLMCommandGenerateEmbedding, modulecommon.ModuleID, llmevents.CommandDestination, magicevent.NewHeader(), ctx, command)
	ev.BindLaneKey(events.EventHubLaneKeyFor(llmevents.Contracts(), llmevents.TopicLLMCommandGenerateEmbedding, eventcontract.LaneScope{SubjectType: "llm_embedding", SubjectID: target.ProviderID + "/" + target.ModelID, WorkspaceID: string(workspaceID)}))
	result := hub.Send(ev)
	if result == nil {
		return llmmodels.ProviderEmbeddingResult{}, common.ErrInvalidArgument
	}
	if resultErr := result.Error(); resultErr != nil {
		if resultErr.Cause != nil {
			return llmmodels.ProviderEmbeddingResult{}, resultErr.Cause
		}
		return llmmodels.ProviderEmbeddingResult{}, resultErr
	}
	data, resultErr := result.Get()
	if resultErr != nil {
		return llmmodels.ProviderEmbeddingResult{}, resultErr
	}
	response, ok := data.(llmevents.GenerateEmbeddingResult)
	if !ok {
		return llmmodels.ProviderEmbeddingResult{}, fmt.Errorf("%w: llm embedding result type %T", common.ErrInvalidArgument, data)
	}
	if err := response.ValidateFor(command); err != nil {
		return llmmodels.ProviderEmbeddingResult{}, err
	}
	embedding := response.Embedding
	embedding.Vector = append([]float64(nil), response.Embedding.Vector...)
	if response.Embedding.Usage != nil {
		usage := *response.Embedding.Usage
		embedding.Usage = &usage
	}
	return embedding, nil
}

// source: memory_selection.go

type MemorySelectionOptions struct {
	WorkspaceID             common.WorkspaceID
	Hub                     magicevent.Hub
	IDs                     []string
	Goal                    *workspacemodel.Goal
	DoD                     *workspacemodel.DoD
	EmbeddingTarget         runtimecontract.ProviderModelTarget
	EmbeddingProviderConfig error
}

type DefaultEmbeddingProviderLoader func(context.Context) (runtimecontract.ProviderModelTarget, error)

type WorkspaceMemorySelectionRequest struct {
	WorkspaceID                    common.WorkspaceID
	Hub                            magicevent.Hub
	IDs                            []string
	Goal                           *workspacemodel.Goal
	DoD                            *workspacemodel.DoD
	DefaultEmbeddingProviderLoader DefaultEmbeddingProviderLoader
}

func SelectedWorkspaceMemoryItems(ctx context.Context, request WorkspaceMemorySelectionRequest) ([]*memorymodel.MemoryItem, *runtimeprojection.MemorySelectionEvidence, error) {
	selection := MemorySelectionOptions{
		WorkspaceID: request.WorkspaceID,
		Hub:         request.Hub,
		IDs:         request.IDs,
		Goal:        request.Goal,
		DoD:         request.DoD,
	}
	if len(selection.IDs) == 0 && request.DefaultEmbeddingProviderLoader != nil {
		target, err := request.DefaultEmbeddingProviderLoader(ctx)
		if err != nil {
			// Keep degraded evidence path, but still allow workspace list fallback.
			selection.EmbeddingProviderConfig = err
		} else {
			target = target.Normalized()
			// Empty target means embedding is intentionally not configured.
			if target.Validate() == nil {
				selection.EmbeddingTarget = target
			}
		}
	}
	return SelectedMemoryItems(ctx, selection)
}

func SelectedMemoryItems(ctx context.Context, opts MemorySelectionOptions) ([]*memorymodel.MemoryItem, *runtimeprojection.MemorySelectionEvidence, error) {
	if opts.Hub == nil {
		if len(opts.IDs) > 0 {
			return nil, nil, common.ErrInvalidArgument
		}
		return nil, nil, nil
	}
	if len(opts.IDs) > 0 {
		return selectedExplicitMemoryItems(ctx, opts)
	}
	// Read the owner baseline before attempting semantic recall. An empty owner
	// inventory has nothing to rank, so issuing an embedding request only adds
	// provider latency and can incorrectly mark a clean empty selection as
	// degraded. The same baseline is reused if semantic recall later degrades,
	// avoiding a second cross-owner list command.
	listItems, listEvidence, err := selectedWorkspaceListMemoryItems(ctx, opts)
	if err != nil {
		return nil, nil, err
	}
	if listEvidence == nil || len(listEvidence.CandidateMemoryIDs) == 0 {
		return listItems, listEvidence, nil
	}
	semanticItems, semanticEvidence, semanticHandled := semanticMemoryItems(ctx, opts)
	if semanticHandled {
		selected, semanticEvidence, err := applyRuntimeMemorySelectionBudget(semanticItems, semanticEvidence)
		if err != nil {
			return nil, nil, err
		}
		// Successful semantic path (including empty selected set) returns as-is.
		if semanticEvidence.Status != "degraded" {
			return selected, semanticEvidence, nil
		}
		// Degraded semantic recall must fall back to workspace list baseline while
		// preserving degraded evidence for audit.
		if listEvidence == nil {
			listEvidence = &runtimeprojection.MemorySelectionEvidence{Status: "selected"}
		}
		listEvidence.SemanticRecall = semanticEvidence
		if listEvidence.Status == "" {
			listEvidence.Status = "selected"
		}
		listEvidence.FallbackFrom = "semantic_vector_search"
		return listItems, listEvidence, nil
	}
	return listItems, listEvidence, nil
}

// source: memory_selection_budget.go

func applyRuntimeMemorySelectionBudget(candidates []*memorymodel.MemoryItem, evidence *runtimeprojection.MemorySelectionEvidence) ([]*memorymodel.MemoryItem, *runtimeprojection.MemorySelectionEvidence, error) {
	selection, err := activationcore.SelectRuntimeMemoryContext(candidates)
	if err != nil {
		return nil, nil, err
	}
	if evidence == nil {
		evidence = &runtimeprojection.MemorySelectionEvidence{}
	}
	evidence.CandidateMemoryIDs = activationcore.MemoryItemIDs(selection.Candidates)
	evidence.SelectedMemoryIDs = activationcore.MemoryItemIDs(selection.Selected)
	evidence.ExcludedMemoryIDs = activationcore.MemoryItemIDs(selection.Excluded)
	evidence.RetrievedMemoryIDs = append([]string(nil), evidence.SelectedMemoryIDs...)
	evidence.TypeQuota = append([]workorchgovernancecontract.TypeQuotaEntry(nil), selection.TypeQuota...)
	evidence.SelectionScores = append([]workorchgovernancecontract.RecallSelectionScore(nil), selection.SelectionScores...)
	evidence.ContextBudget = selection.ContextBudget
	evidence.SelectionPolicyVersion = activationcore.RuntimeMemorySelectionPolicyVersion
	evidence.RetrievedMemoryHits = make([]runtimeprojection.MemorySelectionHit, 0, len(selection.RetrievedHits))
	for _, hit := range selection.RetrievedHits {
		evidence.RetrievedMemoryHits = append(evidence.RetrievedMemoryHits, runtimeprojection.MemorySelectionHit{
			ID: string(hit.ID), Summary: hit.Summary, Score: hit.VectorScore, VectorDimension: hit.VectorDimension,
		})
	}
	if evidence.Status != "degraded" {
		if len(selection.Selected) == 0 {
			evidence.Status = "none_selected"
		} else {
			evidence.Status = "selected"
		}
	}
	return selection.Selected, evidence, nil
}

// source: memory_selection_readers.go

func selectedExplicitMemoryItems(ctx context.Context, opts MemorySelectionOptions) ([]*memorymodel.MemoryItem, *runtimeprojection.MemorySelectionEvidence, error) {
	if opts.WorkspaceID == "" || opts.Hub == nil || len(opts.IDs) > activationcore.RuntimeMemorySelectionCandidateLimit {
		return nil, nil, common.ErrInvalidArgument
	}
	ctx = common.ContextWithRuntimeWorkspaceID(ctx, opts.WorkspaceID)
	type memResult struct {
		item *memorymodel.MemoryItem
		err  error
	}
	results := make([]memResult, len(opts.IDs))
	var wg sync.WaitGroup
	for i, id := range opts.IDs {
		wg.Add(1)
		go func(idx int, mid string) {
			defer wg.Done()
			results[idx].item, results[idx].err = ownerreadports.ReadMemoryItemByOwnerCommand(ctx, opts.Hub, common.MemoryID(mid))
		}(i, id)
	}
	wg.Wait()
	ret := make([]*memorymodel.MemoryItem, 0, len(opts.IDs))
	for _, r := range results {
		if r.err != nil {
			return nil, nil, r.err
		}
		if r.item.WorkspaceID != opts.WorkspaceID {
			return nil, nil, common.ErrConflict
		}
		ret = append(ret, r.item)
	}
	return applyRuntimeMemorySelectionBudget(ret, &runtimeprojection.MemorySelectionEvidence{
		Policy: "explicit_memory_selection", RefreshSource: "explicit_ids",
	})
}

func selectedWorkspaceListMemoryItems(ctx context.Context, opts MemorySelectionOptions) ([]*memorymodel.MemoryItem, *runtimeprojection.MemorySelectionEvidence, error) {
	items, err := ownerreadports.ListMemoryItemsByWorkspaceOwnerCommand(ctx, opts.Hub, opts.WorkspaceID)
	if err != nil {
		return nil, nil, err
	}
	return applyRuntimeMemorySelectionBudget(items, &runtimeprojection.MemorySelectionEvidence{
		Policy: "deterministic_workspace_list", RefreshSource: "workspace_inventory",
	})
}

// source: memory_semantic_selection.go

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
