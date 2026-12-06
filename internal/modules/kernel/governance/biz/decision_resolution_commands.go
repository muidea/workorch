package governance

import (
	"context"

	governancecontracts "github.com/muidea/workorch/internal/modules/kernel/governance/biz/contracts"
	governanceevents "github.com/muidea/workorch/internal/modules/kernel/governance/pkg/events"
	governancemodel "github.com/muidea/workorch/internal/modules/kernel/governance/pkg/models"
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/workorcheventpayload"
)

const (
	decisionResolutionApplicationSource = "application/workorchd/appservice"
	decisionResolutionGovernanceSource  = "kernel/governance"
)

func decisionResolutionIngressSourceAllowed(source string) bool {
	switch source {
	case decisionResolutionApplicationSource, decisionResolutionGovernanceSource:
		return true
	default:
		return false
	}
}

func (m *Biz) executeEnsureResolvedCommand(ctx context.Context, data any) (governanceevents.EnsureResolvedResult, error) {
	cmd, ok := data.(governanceevents.EnsureResolvedCommand)
	if !ok || cmd.WorkspaceID == "" {
		return governanceevents.EnsureResolvedResult{}, common.ErrInvalidArgument
	}
	m.clearDecisionReconcileBackoff(decisionReconcileBackoffKey(cmd.WorkspaceID, cmd.RunID, cmd.TicketID))
	resolveCommand := resolveTicketContract(cmd)
	if cmd.DecisionKind == "runtime_governance" {
		return m.executeRuntimeGovernanceResolution(ctx, cmd, resolveCommand)
	}
	ticket, resolution, transitioned, err := m.decisionService.EnsureResolvedTicketAndReturnWithTransition(ctx, resolveCommand)
	if err != nil {
		return governanceevents.EnsureResolvedResult{}, err
	}
	if err := m.recordAndPublishResolvedTicket(ctx, ticket, resolution, transitioned); err != nil {
		return governanceevents.EnsureResolvedResult{}, err
	}
	return governanceevents.EnsureResolvedResult{Ticket: governancemodel.CloneTicket(ticket), Resolution: governancemodel.CloneResolution(resolution)}, nil
}

func (m *Biz) executeGetResolutionCommand(ctx context.Context, data any) (governanceevents.GetResolutionResult, error) {
	cmd, ok := data.(governanceevents.GetResolutionCommand)
	if !ok || cmd.TicketID == "" {
		return governanceevents.GetResolutionResult{}, common.ErrInvalidArgument
	}
	resolutionCtx, err := m.resolveResolutionTicketContextForCommand(ctx, cmd.TicketID, governanceCommandScope{WorkspaceID: cmd.WorkspaceID, RunID: cmd.RunID})
	if err != nil {
		return governanceevents.GetResolutionResult{}, err
	}
	item, err := m.resolutions.GetByTicketID(resolutionCtx, cmd.TicketID)
	if err != nil {
		return governanceevents.GetResolutionResult{}, err
	}
	return governanceevents.GetResolutionResult{Resolution: governancemodel.CloneResolution(item)}, nil
}

func resolveTicketContract(cmd governanceevents.EnsureResolvedCommand) governancecontracts.ResolveTicketCommand {
	return governancecontracts.ResolveTicketCommand{
		ResolutionID:       cmd.ResolutionID,
		TicketID:           cmd.TicketID,
		WorkspaceID:        cmd.WorkspaceID,
		RunID:              cmd.RunID,
		StepID:             cmd.StepID,
		Type:               cmd.Type,
		Payload:            workorcheventpayload.New(cmd.Payload...),
		ContinuationAction: cmd.ContinuationAction,
		ResumeRunID:        cmd.ResumeRunID,
		SuccessorRunID:     cmd.SuccessorRunID,
	}
}
