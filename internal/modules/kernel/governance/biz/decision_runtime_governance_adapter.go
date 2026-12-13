package governance

import (
	"context"
	"strings"
	"unicode/utf8"

	cd "github.com/muidea/magicCommon/def"
	magicevent "github.com/muidea/magicCommon/event"
	governancecontracts "github.com/muidea/workorch/internal/modules/kernel/governance/biz/contracts"
	governancecommon "github.com/muidea/workorch/internal/modules/kernel/governance/pkg/common"
	governanceevents "github.com/muidea/workorch/internal/modules/kernel/governance/pkg/events"
	governancemodel "github.com/muidea/workorch/internal/modules/kernel/governance/pkg/models"
	orchestratorevents "github.com/muidea/workorch/internal/modules/kernel/orchestrator/pkg/events"
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/workorcheventpayload"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

func (m *Biz) handleRuntimeGovernanceRequest(event magicevent.Event, result magicevent.Result) {
	if event == nil || event.Source() != runtimecontract.RuntimeModuleOrchestrator {
		setRuntimeGovernanceRequestResult(result, governanceevents.OpenRuntimeGovernanceRequestResult{}, common.ErrInvalidArgument)
		return
	}
	command, ok := event.Data().(governanceevents.OpenRuntimeGovernanceRequestCommand)
	if !ok || m == nil || m.decisionService == nil || command.TicketID == "" || command.WorkspaceID == "" || command.RunID == "" ||
		command.DispatchID == "" || command.Transaction.AuthoritySnapshotID == "" || command.Dependency.Kind == "" || command.Dependency.Reason == "" ||
		!governancecommon.IsSupportedResolutionType(command.ContinueResolutionType) || !governancecommon.IsSupportedResolutionType(command.FailResolutionType) {
		setRuntimeGovernanceRequestResult(result, governanceevents.OpenRuntimeGovernanceRequestResult{}, common.ErrInvalidArgument)
		return
	}
	ctx, err := common.BindRuntimeWorkspaceContext(event.Context(), command.WorkspaceID)
	if err != nil {
		setRuntimeGovernanceRequestResult(result, governanceevents.OpenRuntimeGovernanceRequestResult{}, err)
		return
	}
	unlock := m.lockDecisionWorkspaceMutation(command.WorkspaceID)
	defer unlock()
	failureClass := "governance_dependency"
	if command.Dependency.RequestedAction == runtimecontract.RuntimeValidationInputReviewInformationAction {
		if command.Dependency.Kind != string(runtimecontract.GovernanceDecision) || command.Dependency.SubjectRef == "" {
			setRuntimeGovernanceRequestResult(result, governanceevents.OpenRuntimeGovernanceRequestResult{}, common.ErrInvalidArgument)
			return
		}
		failureClass = runtimecontract.RuntimeValidationInputReviewFailureClass
	}
	var contextFields []workorcheventpayload.Field
	if subjectRef := strings.TrimSpace(command.Dependency.SubjectRef); subjectRef != "" {
		contextFields = append(contextFields, workorcheventpayload.StringField("subjectRef", subjectRef))
	}
	if requestedAction := strings.TrimSpace(command.Dependency.RequestedAction); requestedAction != "" {
		contextFields = append(contextFields, workorcheventpayload.StringField("requestedAction", requestedAction))
	}
	ticket, _, err := m.decisionService.EnsureTicketAndReturn(ctx, governancecontracts.CreateTicketCommand{
		TicketID: command.TicketID, WorkspaceID: command.WorkspaceID, RunID: command.RunID,
		StepID: common.StepID("runtime/" + command.DispatchID), Reason: command.Dependency.Reason,
		DecisionKind: "runtime_governance", Question: command.Dependency.Reason,
		Context:      workorcheventpayload.New(contextFields...),
		FailureClass: failureClass, FailureSignature: command.Dependency.Kind + ":" + command.Dependency.SubjectRef,
		AllowedRecoveryActions: []string{command.ContinueResolutionType, command.FailResolutionType},
	})
	if err != nil {
		setRuntimeGovernanceRequestResult(result, governanceevents.OpenRuntimeGovernanceRequestResult{}, err)
		return
	}
	if err := m.ensureTicketCreatedNotification(ctx, ticket); err != nil {
		setRuntimeGovernanceRequestResult(result, governanceevents.OpenRuntimeGovernanceRequestResult{}, err)
		return
	}
	setRuntimeGovernanceRequestResult(result, governanceevents.OpenRuntimeGovernanceRequestResult{
		TicketID: command.TicketID, WorkspaceID: command.WorkspaceID, RunID: command.RunID,
		DispatchID: command.DispatchID, AuthoritySnapshotID: command.Transaction.AuthoritySnapshotID,
	}, nil)
}

func setRuntimeGovernanceRequestResult(result magicevent.Result, response governanceevents.OpenRuntimeGovernanceRequestResult, err error) {
	if result == nil {
		return
	}
	if err != nil {
		result.Set(nil, &cd.Error{Code: cd.Unexpected, Message: err.Error(), Cause: err})
		return
	}
	result.Set(response, nil)
}

func (m *Biz) executeRuntimeGovernanceResolution(ctx context.Context, cmd governanceevents.EnsureResolvedCommand, resolveCommand governancecontracts.ResolveTicketCommand) (governanceevents.EnsureResolvedResult, error) {
	currentTicket, err := m.tickets.Get(ctx, cmd.TicketID)
	if err != nil {
		return governanceevents.EnsureResolvedResult{}, err
	}
	if currentTicket.DecisionKind != cmd.DecisionKind {
		return governanceevents.EnsureResolvedResult{}, common.ErrConflict
	}
	if currentTicket.FailureClass == runtimecontract.RuntimeValidationInputReviewFailureClass && cmd.Type == governancecommon.ResolutionTypeProvideMissingInfo {
		if !validRuntimeInputReviewInformationSummary(resolveCommand.Payload.String("summary")) {
			return governanceevents.EnsureResolvedResult{}, common.ErrInvalidArgument
		}
	}
	ticket, proposal, err := m.decisionService.EnsureRuntimeGovernanceResolutionProposal(ctx, resolveCommand)
	if err != nil {
		return governanceevents.EnsureResolvedResult{}, err
	}
	commit, err := m.commitRuntimeGovernanceTicketProposal(ctx, ticket, proposal)
	if err != nil {
		return governanceevents.EnsureResolvedResult{}, err
	}
	switch commit.Disposition {
	case orchestratorevents.RuntimeGovernanceResolutionDispositionCommitted,
		orchestratorevents.RuntimeGovernanceResolutionDispositionDuplicate:
		ticket, resolution, transitioned, err := m.decisionService.FinalizeRuntimeGovernanceResolutionProposalWithTransition(ctx, resolveCommand)
		if err != nil {
			return governanceevents.EnsureResolvedResult{}, err
		}
		if err := m.recordAndPublishResolvedTicket(ctx, ticket, resolution, transitioned); err != nil {
			return governanceevents.EnsureResolvedResult{}, err
		}
		return governanceevents.EnsureResolvedResult{Ticket: governancemodel.CloneTicket(ticket), Resolution: governancemodel.CloneResolution(resolution)}, nil
	case orchestratorevents.RuntimeGovernanceResolutionDispositionStale:
		if err := m.decisionService.RejectRuntimeGovernanceResolutionProposal(ctx, resolveCommand, "aggregate_commit_stale", "runtime governance proposal belongs to a stale aggregate authority"); err != nil {
			return governanceevents.EnsureResolvedResult{}, err
		}
		return governanceevents.EnsureResolvedResult{}, common.ErrConflict
	default:
		return governanceevents.EnsureResolvedResult{}, common.ErrConflict
	}
}

func (m *Biz) commitRuntimeGovernanceTicketProposal(ctx context.Context, ticket *governancemodel.Ticket, proposal *governancemodel.RuntimeGovernanceResolutionProposal) (orchestratorevents.CommitRuntimeGovernanceResolutionResult, error) {
	if m == nil || m.EventHub() == nil || ticket == nil || proposal == nil || ticket.DecisionKind != "runtime_governance" {
		return orchestratorevents.CommitRuntimeGovernanceResolutionResult{}, common.ErrInvalidArgument
	}
	outcome := runtimecontract.RuntimeGovernanceResolutionOutcome("")
	switch proposal.ResolutionType {
	case governancecommon.ResolutionTypeProvideMissingInfo:
		// Reconciliation uses this same path after reopening a pending owner
		// proposal. Missing information cannot be backfilled from the question.
		if ticket.FailureClass == runtimecontract.RuntimeValidationInputReviewFailureClass && !validRuntimeInputReviewInformationSummary(proposal.Payload.String("summary")) {
			return orchestratorevents.CommitRuntimeGovernanceResolutionResult{}, common.ErrInvalidArgument
		}
		outcome = runtimecontract.RuntimeGovernanceResolutionOutcomeContinue
	case governancecommon.ResolutionTypeRejectCurrentPath:
		outcome = runtimecontract.RuntimeGovernanceResolutionOutcomeFail
	default:
		return orchestratorevents.CommitRuntimeGovernanceResolutionResult{}, common.ErrInvalidArgument
	}
	result := m.SendEvent(magicevent.NewEventWithContext(
		orchestratorevents.TopicOrchestratorCommitRuntimeGovernanceTicket,
		ModuleID,
		orchestratorevents.CommandDestination,
		magicevent.NewHeader(),
		ctx,
		orchestratorevents.CommitRuntimeGovernanceTicketResolutionCommand{
			ResolutionID: proposal.ResolutionID, TicketID: ticket.ID,
			WorkspaceID: ticket.WorkspaceID, RunID: ticket.RunID,
			Outcome: outcome, Summary: runtimeGovernanceProposalSummary(ticket, proposal),
		},
	))
	if result == nil {
		return orchestratorevents.CommitRuntimeGovernanceResolutionResult{}, common.ErrInvalidArgument
	}
	if resultErr := result.Error(); resultErr != nil {
		return orchestratorevents.CommitRuntimeGovernanceResolutionResult{}, resultErr
	}
	data, resultErr := result.Get()
	if resultErr != nil {
		return orchestratorevents.CommitRuntimeGovernanceResolutionResult{}, resultErr
	}
	value, ok := data.(orchestratorevents.CommitRuntimeGovernanceResolutionResult)
	if !ok || value.WorkspaceID != ticket.WorkspaceID || value.RunID != ticket.RunID || value.ResolutionID != proposal.ResolutionID {
		return orchestratorevents.CommitRuntimeGovernanceResolutionResult{}, common.ErrInvalidArgument
	}
	if err := value.Validate(); err != nil {
		return orchestratorevents.CommitRuntimeGovernanceResolutionResult{}, err
	}
	return value, nil
}

func validRuntimeInputReviewInformationSummary(value string, present bool) bool {
	return present && value != "" && strings.TrimSpace(value) == value && utf8.ValidString(value) && len(value) <= runtimecontract.RuntimeValidationInputReviewMaxReasonBytes
}

func runtimeGovernanceProposalSummary(ticket *governancemodel.Ticket, proposal *governancemodel.RuntimeGovernanceResolutionProposal) string {
	if proposal != nil {
		if value, ok := proposal.Payload.String("summary"); ok && strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	if ticket != nil && strings.TrimSpace(ticket.Reason) != "" {
		return strings.TrimSpace(ticket.Reason)
	}
	return "runtime governance resolution committed"
}
