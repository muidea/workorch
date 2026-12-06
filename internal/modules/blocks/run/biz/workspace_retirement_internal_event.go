package run

import (
	"context"

	runevents "github.com/muidea/workorch/internal/modules/blocks/run/pkg/events"
	runmodel "github.com/muidea/workorch/internal/modules/blocks/run/pkg/models"
	"github.com/muidea/workorch/internal/pkg/common"
)

type workspaceRetirementInternalEventKind string

const (
	workspaceRetirementInternalEventPrepare  workspaceRetirementInternalEventKind = "prepare"
	workspaceRetirementInternalEventFinalize workspaceRetirementInternalEventKind = "finalize"
)

type workspaceRetirementInternalEvent struct {
	Kind     workspaceRetirementInternalEventKind
	Prepare  *runevents.PrepareWorkspaceRetirementCommand
	Finalize *runevents.FinalizeWorkspaceRetirementCommand
}

type workspaceRetirementInternalResult struct {
	Fence *runmodel.WorkspaceRetirementFence
}

// submitWorkspaceRetirementInternalEvent is the single Run-owner dispatcher
// for the durable draining -> retired resource state. Cross-owner commands are first
// validated and translated to this private event by workspace_retirement.go.
func (m *Biz) submitWorkspaceRetirementInternalEvent(ctx context.Context, event workspaceRetirementInternalEvent) (workspaceRetirementInternalResult, error) {
	if m == nil || m.runs == nil {
		return workspaceRetirementInternalResult{}, common.ErrInvalidArgument
	}
	switch event.Kind {
	case workspaceRetirementInternalEventPrepare:
		if event.Prepare == nil || event.Finalize != nil {
			return workspaceRetirementInternalResult{}, common.ErrInvalidArgument
		}
		command := event.Prepare.Normalized()
		if err := command.Validate(); err != nil {
			return workspaceRetirementInternalResult{}, err
		}
		fence, err := m.runs.PrepareWorkspaceRetirement(ctx, runmodel.WorkspaceRetirementIntent{
			WorkspaceID: command.WorkspaceID, DeletionID: command.DeletionID, DeletionGeneration: command.DeletionGeneration,
			DataDispositionIntent: command.DataDispositionIntent, WorkspaceIntentHash: command.WorkspaceIntentHash,
		})
		return workspaceRetirementInternalResult{Fence: fence}, err
	case workspaceRetirementInternalEventFinalize:
		if event.Finalize == nil || event.Prepare != nil {
			return workspaceRetirementInternalResult{}, common.ErrInvalidArgument
		}
		command := event.Finalize.Normalized()
		if err := command.Validate(); err != nil {
			return workspaceRetirementInternalResult{}, err
		}
		fence, err := m.runs.FinalizeWorkspaceRetirement(ctx, command.QuiescenceToken)
		return workspaceRetirementInternalResult{Fence: fence}, err
	default:
		return workspaceRetirementInternalResult{}, common.ErrInvalidArgument
	}
}
