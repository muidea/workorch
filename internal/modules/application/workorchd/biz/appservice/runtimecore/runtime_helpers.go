package runtimecore

import (
	"strings"

	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/appmodelcore"
	runmodel "github.com/muidea/workorch/internal/modules/blocks/run/pkg/models"
	"github.com/muidea/workorch/internal/pkg/common"
	projectioncontract "github.com/muidea/workorch/internal/pkg/workorchprojectioncontract"
)

// source: recovery_helpers.go

func IsTerminalRunState(state common.RunState) bool {
	switch state {
	case common.RunStateCompleted, common.RunStateFailed, common.RunStateCancelled, common.RunStateSuperseded:
		return true
	default:
		return false
	}
}

// source: recovery_memory_trace_compaction.go

func CompactStringRefs(input []string) []string {
	if len(input) == 0 {
		return nil
	}
	ret := make([]string, 0, len(input))
	seen := map[string]struct{}{}
	for _, item := range input {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		if _, ok := seen[item]; ok {
			continue
		}
		seen[item] = struct{}{}
		ret = append(ret, item)
	}
	return ret
}

// source: run_helpers.go

func MapRun(item *runmodel.Run) appmodelcore.Run {
	if item == nil {
		return appmodelcore.Run{}
	}
	ret := appmodelcore.Run{
		ID:          string(item.ID),
		WorkspaceID: string(item.WorkspaceID),
		GoalID:      string(item.GoalID),
		DoDID:       string(item.DoDID),
		Lineage: projectioncontract.RunLineage{
			PredecessorRunID:    string(item.Lineage.PredecessorRunID),
			PredecessorResultID: string(item.Lineage.PredecessorResultID),
			SuccessorRunID:      string(item.Lineage.SuccessorRunID),
			LineageState:        string(item.Lineage.LineageState),
		},
		DefinitionRevision:     item.DefinitionRevision,
		StartupInputHash:       item.StartupInputHash,
		TerminalResultID:       string(item.TerminalResultID),
		WorkspaceRunGeneration: item.WorkspaceRunGeneration,
		InitialStepKind:        item.InitialStepKind,
		State:                  string(common.CanonicalRunState(item.State)),
		BlockingTicketID:       string(item.BlockingTicketID),
		BlockingApprovalID:     string(item.BlockingApprovalID),
		FailureReason:          item.FailureReason,
		CreatedAt:              item.CreatedAt,
		StartedAt:              item.StartedAt,
		EndedAt:                item.EndedAt,
	}
	if item.RuntimeBootstrap != nil {
		selection := item.RuntimeBootstrap.Activation.ProviderSelection.Normalized()
		if selection.Validate() == nil {
			ret.SealedLLMSelection = &selection
		}
	}
	return ret
}

// MapRunInventory preserves all Run list fields, including the historical
// provider selection, without synthesizing an execution Bootstrap.
func MapRunInventory(item runmodel.RunInventoryItem) appmodelcore.Run {
	ret := MapRun(item.ListItem())
	if item.SealedLLMSelection != nil {
		selection := *item.SealedLLMSelection
		ret.SealedLLMSelection = &selection
	}
	return ret
}
