package governance

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	governancecontracts "github.com/muidea/workorch/internal/modules/kernel/governance/biz/contracts"
	governancecommon "github.com/muidea/workorch/internal/modules/kernel/governance/pkg/common"
	governancemodel "github.com/muidea/workorch/internal/modules/kernel/governance/pkg/models"
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/repository"
	"github.com/muidea/workorch/internal/pkg/workorcheventpayload"
)

// decisionMutationService is the Decision owner-private mutation implementation. Its
// only production callers are the owner Biz EventHub handlers and recovery
// loops; sibling components cannot construct or retain it.
type decisionMutationService struct {
	tickets     repository.DecisionTicketRepository
	resolutions repository.DecisionResolutionRepository
}

func newDecisionMutationService(tickets repository.DecisionTicketRepository, resolutions repository.DecisionResolutionRepository) *decisionMutationService {
	return &decisionMutationService{tickets: tickets, resolutions: resolutions}
}

func (s *decisionMutationService) CreateTicket(ctx context.Context, cmd governancecontracts.CreateTicketCommand) error {
	_, err := s.CreateTicketAndReturn(ctx, cmd)
	return err
}

// CreateTicketAndReturn persists a new ticket. Event publication is owned by
// Biz so this repository service remains independent of framework resources.
func (s *decisionMutationService) CreateTicketAndReturn(ctx context.Context, cmd governancecontracts.CreateTicketCommand) (*governancemodel.Ticket, error) {
	if cmd.TicketID == "" || cmd.WorkspaceID == "" || cmd.RunID == "" || cmd.Reason == "" {
		return nil, common.ErrInvalidArgument
	}

	seed := &governancemodel.Ticket{
		ID:                     cmd.TicketID,
		WorkspaceID:            cmd.WorkspaceID,
		RunID:                  cmd.RunID,
		StepID:                 cmd.StepID,
		Reason:                 cmd.Reason,
		DecisionKind:           cmd.DecisionKind,
		Question:               cmd.Question,
		Context:                clonePayload(cmd.Context),
		AutoGovernance:         clonePayload(cmd.AutoGovernance),
		FailureClass:           nonEmptyString(cmd.FailureClass, stringPayloadValue(cmd.Context, "failureClass")),
		FailureSignature:       nonEmptyString(cmd.FailureSignature, stringPayloadValue(cmd.Context, "failureSignature")),
		AllowedRecoveryActions: nonEmptyStringSlice(cmd.AllowedRecoveryActions, stringSlicePayloadValue(cmd.Context, "allowedRecoveryActions")),
	}
	return s.applyDecisionLifecycleInternalEvent(ctx, nil, decisionLifecycleInternalEvent{
		Kind: decisionLifecycleInternalEventOpened, TicketID: seed.ID, Ticket: seed,
	})
}

func (s *decisionMutationService) EnsureTicket(ctx context.Context, cmd governancecontracts.CreateTicketCommand) error {
	_, _, err := s.EnsureTicketAndReturn(ctx, cmd)
	return err
}

// EnsureTicketAndReturn reports whether this invocation created the ticket.
func (s *decisionMutationService) EnsureTicketAndReturn(ctx context.Context, cmd governancecontracts.CreateTicketCommand) (*governancemodel.Ticket, bool, error) {
	if cmd.TicketID == "" || cmd.WorkspaceID == "" || cmd.RunID == "" || cmd.Reason == "" {
		return nil, false, common.ErrInvalidArgument
	}

	item, err := s.tickets.Get(ctx, cmd.TicketID)
	if err == nil {
		if item.WorkspaceID != cmd.WorkspaceID ||
			item.RunID != cmd.RunID ||
			item.StepID != cmd.StepID ||
			item.Reason != cmd.Reason ||
			item.DecisionKind != cmd.DecisionKind ||
			item.Question != cmd.Question ||
			!sameResolutionPayload(item.Context, cmd.Context) ||
			!sameResolutionPayload(item.AutoGovernance, cmd.AutoGovernance) ||
			item.FailureClass != nonEmptyString(cmd.FailureClass, stringPayloadValue(cmd.Context, "failureClass")) ||
			item.FailureSignature != nonEmptyString(cmd.FailureSignature, stringPayloadValue(cmd.Context, "failureSignature")) ||
			!slices.Equal(item.AllowedRecoveryActions, nonEmptyStringSlice(cmd.AllowedRecoveryActions, stringSlicePayloadValue(cmd.Context, "allowedRecoveryActions"))) {
			return nil, false, common.ErrConflict
		}
		return item, false, nil
	}
	if !errors.Is(err, common.ErrNotFound) {
		return nil, false, err
	}
	item, err = s.CreateTicketAndReturn(ctx, cmd)
	return item, err == nil, err
}

func (s *decisionMutationService) ResolveTicket(ctx context.Context, cmd governancecontracts.ResolveTicketCommand) error {
	_, _, err := s.ResolveTicketAndReturn(ctx, cmd)
	return err
}

func (s *decisionMutationService) ResolveTicketAndReturn(ctx context.Context, cmd governancecontracts.ResolveTicketCommand) (*governancemodel.Ticket, *governancemodel.Resolution, error) {
	if cmd.ResolutionID == "" || cmd.TicketID == "" || cmd.Type == "" {
		return nil, nil, common.ErrInvalidArgument
	}
	if !governancecommon.IsSupportedResolutionType(cmd.Type) {
		return nil, nil, common.ErrInvalidArgument
	}
	ctx, err := resolveCommandContext(ctx, cmd)
	if err != nil {
		return nil, nil, err
	}

	ticket, err := s.tickets.Get(ctx, cmd.TicketID)
	if err != nil {
		return nil, nil, err
	}
	if !ticketMatchesResolveScope(ticket, cmd) {
		return nil, nil, common.ErrNotFound
	}
	if ticket.DecisionKind == "runtime_governance" || ticket.DefinitionClarification != nil || ticket.IsContractChange() {
		return nil, nil, common.ErrConflict
	}
	if err := validateResolutionTypeForTicket(ticket, cmd.Type); err != nil {
		return nil, nil, err
	}
	if ticket.State != common.DecisionTicketStateOpen {
		return nil, nil, common.ErrConflict
	}

	resolution, err := s.resolveTicketItem(ctx, ticket, cmd)
	return ticket, resolution, err
}

func (s *decisionMutationService) resolveTicketItem(ctx context.Context, ticket *governancemodel.Ticket, cmd governancecontracts.ResolveTicketCommand) (*governancemodel.Resolution, error) {
	if ticket == nil || ticket.ID == "" {
		return nil, common.ErrInvalidArgument
	}
	if ticket.State != common.DecisionTicketStateOpen {
		return nil, common.ErrConflict
	}

	resolution := resolutionFromResolveCommand(cmd)
	if err := s.resolutions.Create(ctx, resolution); err != nil {
		return nil, err
	}

	next, err := s.applyDecisionLifecycleInternalEvent(ctx, ticket, decisionLifecycleInternalEvent{
		Kind: decisionLifecycleInternalEventResolutionObserved, TicketID: ticket.ID,
		ResolvedAt: resolution.ResolvedAt,
		ResolvedBy: nonEmptyString(stringPayloadValue(cmd.Payload, "resolvedBy"), stringPayloadValue(cmd.Payload, "actor")),
	})
	if err != nil {
		return nil, err
	}
	*ticket = *next
	return resolution, nil
}

func (s *decisionMutationService) EnsureResolvedTicket(ctx context.Context, cmd governancecontracts.ResolveTicketCommand) error {
	_, _, err := s.EnsureResolvedTicketAndReturn(ctx, cmd)
	return err
}

func (s *decisionMutationService) EnsureResolvedTicketAndReturn(ctx context.Context, cmd governancecontracts.ResolveTicketCommand) (*governancemodel.Ticket, *governancemodel.Resolution, error) {
	ticket, resolution, _, err := s.EnsureResolvedTicketAndReturnWithTransition(ctx, cmd)
	return ticket, resolution, err
}

// EnsureResolvedTicketAndReturnWithTransition reports whether the ticket
// transitioned to resolved. Evidence is required for every successful call,
// while the resolved notification is emitted only for a transition.
func (s *decisionMutationService) EnsureResolvedTicketAndReturnWithTransition(ctx context.Context, cmd governancecontracts.ResolveTicketCommand) (*governancemodel.Ticket, *governancemodel.Resolution, bool, error) {
	if cmd.ResolutionID == "" || cmd.TicketID == "" || cmd.Type == "" {
		return nil, nil, false, common.ErrInvalidArgument
	}
	if !governancecommon.IsSupportedResolutionType(cmd.Type) {
		return nil, nil, false, common.ErrInvalidArgument
	}
	ctx, err := resolveCommandContext(ctx, cmd)
	if err != nil {
		return nil, nil, false, err
	}

	ticket, err := s.tickets.Get(ctx, cmd.TicketID)
	if err != nil {
		return nil, nil, false, err
	}
	if !ticketMatchesResolveScope(ticket, cmd) {
		return nil, nil, false, common.ErrNotFound
	}
	if ticket.DecisionKind == "runtime_governance" || ticket.DefinitionClarification != nil || ticket.IsContractChange() {
		return nil, nil, false, common.ErrConflict
	}
	if err := validateResolutionTypeForTicket(ticket, cmd.Type); err != nil {
		return nil, nil, false, err
	}

	// Orphan resolution recovery: a resolution file may already exist for this
	// ticket even when ticket.State is still "open" (e.g. an operator manually
	// reset the run back to blocked_on_decision without deleting the
	// resolution, or an external fixture wrote state=open while leaving the
	// resolution on disk). Production code never reverts a resolved ticket to
	// open, so this mismatch is recoverable. When a persisted resolution
	// matches the new request, accept it idempotently and sync the ticket
	// state to "resolved" so the run orchestrator's ResumeRun check at
	// runtime_lifecycle.go (ticket.State == Resolved) passes. Because the
	// current owner state is transitioning from open -> resolved again, we
	// must publish TopicTicketResolved so workorchd projections, SSE, and TUI
	// stay consistent with the repaired owner state.
	existingResolution, resErr := s.resolutions.GetByTicketID(ctx, cmd.TicketID)
	if resErr != nil && !errors.Is(resErr, common.ErrNotFound) {
		return nil, nil, false, resErr
	}
	if existingResolution != nil {
		if !resolutionMatchesCommand(existingResolution, cmd) {
			return nil, nil, false, common.ErrConflict
		}
		if ticket.State == common.DecisionTicketStateResolved && strings.TrimSpace(ticket.ResolvedAt) != strings.TrimSpace(existingResolution.ResolvedAt) {
			return nil, nil, false, common.ErrConflict
		}
		transitioned := ticket.State != common.DecisionTicketStateResolved
		if ticket.State != common.DecisionTicketStateResolved {
			next, err := s.applyDecisionLifecycleInternalEvent(ctx, ticket, decisionLifecycleInternalEvent{Kind: decisionLifecycleInternalEventResolutionRecovered, TicketID: ticket.ID, ResolvedAt: existingResolution.ResolvedAt})
			if err != nil {
				return nil, nil, false, err
			}
			ticket = next
		}
		return ticket, existingResolution, transitioned, nil
	}

	if ticket.State == common.DecisionTicketStateResolved {
		// Resolution file was deleted but ticket state is still "resolved";
		// preserve the existing strict behavior. Re-creating a resolution
		// here would be a fresh write — treat as ErrConflict to surface the
		// invariant violation rather than silently accept.
		return nil, nil, false, common.ErrConflict
	}
	if ticket.State != common.DecisionTicketStateOpen {
		return nil, nil, false, common.ErrConflict
	}
	resolution, err := s.resolveTicketItem(ctx, ticket, cmd)
	if err != nil {
		return nil, nil, false, err
	}
	return ticket, resolution, true, nil
}

func ticketMatchesResolveScope(ticket *governancemodel.Ticket, cmd governancecontracts.ResolveTicketCommand) bool {
	if ticket == nil {
		return false
	}
	if cmd.WorkspaceID != "" && ticket.WorkspaceID != cmd.WorkspaceID {
		return false
	}
	if cmd.RunID != "" && ticket.RunID != cmd.RunID {
		return false
	}
	if cmd.StepID != "" && ticket.StepID != cmd.StepID {
		return false
	}
	return true
}

func resolveCommandContext(ctx context.Context, cmd governancecontracts.ResolveTicketCommand) (context.Context, error) {
	if cmd.WorkspaceID == "" {
		return ctx, nil
	}
	return common.BindRuntimeWorkspaceContext(ctx, cmd.WorkspaceID)
}

func sameResolutionPayload(left workorcheventpayload.Payload, right workorcheventpayload.Payload) bool {
	return left.Equal(right)
}

func clonePayload(input workorcheventpayload.Payload) workorcheventpayload.Payload {
	return input.Clone()
}

func nonEmptyString(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}

func nonEmptyRunID(values ...common.RunID) common.RunID {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}

func nonEmptyStringSlice(values ...[]string) []string {
	for _, value := range values {
		if len(value) > 0 {
			return append([]string(nil), value...)
		}
	}
	return nil
}

func stringPayloadValue(payload workorcheventpayload.Payload, key string) string {
	value, _ := payload.String(key)
	return value
}

func stringSlicePayloadValue(payload workorcheventpayload.Payload, key string) []string {
	values, ok := payload.StringSlice(key)
	if !ok {
		return nil
	}
	ret := make([]string, 0, len(values))
	for _, value := range values {
		if value = strings.TrimSpace(value); value != "" {
			ret = append(ret, value)
		}
	}
	return ret
}

func validateResolutionTypeForTicket(ticket *governancemodel.Ticket, resolutionType string) error {
	if ticket == nil || !governancecommon.IsSupportedResolutionType(resolutionType) {
		return common.ErrInvalidArgument
	}
	allowed := ticket.AllowedRecoveryActions
	if ticket.DecisionKind == "runtime_governance" && len(allowed) == 0 {
		return fmt.Errorf("%w: runtime_governance ticket has no allowed recovery actions", common.ErrInvalidArgument)
	}
	if len(allowed) == 0 {
		return nil
	}
	if slices.Contains(allowed, resolutionType) {
		return nil
	}
	return governancecommon.NewResolutionActionConflict(ticket.ID, resolutionType, allowed)
}

// EnsureRuntimeGovernanceResolutionProposal persists a Runtime proposal
// while leaving the ticket open. The caller must submit the resulting typed
// resolution to Orchestrator before it can finalize the Decision resolution.
//
// A replay of the exact already committed proposal returns that persisted
// proposal as well. This is required after process recreation: the Decision
// owner may have durably finalized its ticket while the caller still needs to
// join Orchestrator's persisted, idempotent continuation lane. It must not
// create a second Decision resolution or accept changed user input.
func (s *decisionMutationService) EnsureRuntimeGovernanceResolutionProposal(ctx context.Context, cmd governancecontracts.ResolveTicketCommand) (*governancemodel.Ticket, *governancemodel.RuntimeGovernanceResolutionProposal, error) {
	if s == nil || cmd.ResolutionID == "" || cmd.TicketID == "" || cmd.Type == "" {
		return nil, nil, common.ErrInvalidArgument
	}
	ctx, err := resolveCommandContext(ctx, cmd)
	if err != nil {
		return nil, nil, err
	}
	ticket, err := s.tickets.Get(ctx, cmd.TicketID)
	if err != nil {
		return nil, nil, err
	}
	if !ticketMatchesResolveScope(ticket, cmd) {
		return nil, nil, common.ErrNotFound
	}
	if ticket.DecisionKind != "runtime_governance" {
		return nil, nil, common.ErrInvalidArgument
	}
	if err := validateResolutionTypeForTicket(ticket, cmd.Type); err != nil {
		return nil, nil, err
	}
	proposal, err := runtimeGovernanceProposalFromCommand(cmd)
	if err != nil {
		return nil, nil, err
	}
	resolution, resolutionErr := s.resolutions.GetByTicketID(ctx, cmd.TicketID)
	if resolutionErr != nil && !errors.Is(resolutionErr, common.ErrNotFound) {
		return nil, nil, resolutionErr
	}
	if ticket.State == common.DecisionTicketStateResolved {
		if resolution == nil || ticket.RuntimeGovernanceProposal == nil ||
			ticket.RuntimeGovernanceProposal.State != governancemodel.RuntimeGovernanceResolutionProposalCommitted ||
			!sameRuntimeGovernanceProposal(*ticket.RuntimeGovernanceProposal, proposal) ||
			!resolutionMatchesCommand(resolution, cmd) {
			return nil, nil, common.ErrConflict
		}
		ret := ticket.RuntimeGovernanceProposal.Clone()
		return ticket, &ret, nil
	}
	if ticket.State != common.DecisionTicketStateOpen || resolution != nil {
		return nil, nil, common.ErrConflict
	}
	if existing := ticket.RuntimeGovernanceProposal; existing != nil {
		if !sameRuntimeGovernanceProposal(*existing, proposal) {
			return nil, nil, common.ErrConflict
		}
		switch existing.State {
		case governancemodel.RuntimeGovernanceResolutionProposalPending:
			ret := existing.Clone()
			return ticket, &ret, nil
		case governancemodel.RuntimeGovernanceResolutionProposalCommitted,
			governancemodel.RuntimeGovernanceResolutionProposalRejected:
			return nil, nil, common.ErrConflict
		default:
			return nil, nil, common.ErrConflict
		}
	}
	ticket, err = s.applyDecisionLifecycleInternalEvent(ctx, ticket, decisionLifecycleInternalEvent{Kind: decisionLifecycleInternalEventProposalPrepared, TicketID: ticket.ID, Proposal: &proposal})
	if err != nil {
		return nil, nil, err
	}
	ret := ticket.RuntimeGovernanceProposal.Clone()
	return ticket, &ret, nil
}

// FinalizeRuntimeGovernanceResolutionProposal creates the public resolution
// and marks its ticket resolved only after the matching Runtime aggregate
// has committed. It is safe to retry after any owner-local write failure.
func (s *decisionMutationService) FinalizeRuntimeGovernanceResolutionProposal(ctx context.Context, cmd governancecontracts.ResolveTicketCommand) (*governancemodel.Ticket, *governancemodel.Resolution, error) {
	ticket, resolution, _, err := s.FinalizeRuntimeGovernanceResolutionProposalWithTransition(ctx, cmd)
	return ticket, resolution, err
}

// FinalizeRuntimeGovernanceResolutionProposalWithTransition reports whether
// the public ticket moved from open to resolved during this invocation.
func (s *decisionMutationService) FinalizeRuntimeGovernanceResolutionProposalWithTransition(ctx context.Context, cmd governancecontracts.ResolveTicketCommand) (*governancemodel.Ticket, *governancemodel.Resolution, bool, error) {
	if s == nil || cmd.ResolutionID == "" || cmd.TicketID == "" || cmd.Type == "" {
		return nil, nil, false, common.ErrInvalidArgument
	}
	ctx, err := resolveCommandContext(ctx, cmd)
	if err != nil {
		return nil, nil, false, err
	}
	ticket, err := s.tickets.Get(ctx, cmd.TicketID)
	if err != nil {
		return nil, nil, false, err
	}
	if !ticketMatchesResolveScope(ticket, cmd) || ticket.DecisionKind != "runtime_governance" {
		return nil, nil, false, common.ErrNotFound
	}
	proposal, err := runtimeGovernanceProposalFromCommand(cmd)
	if err != nil {
		return nil, nil, false, err
	}
	if ticket.RuntimeGovernanceProposal == nil || !sameRuntimeGovernanceProposal(*ticket.RuntimeGovernanceProposal, proposal) {
		return nil, nil, false, common.ErrConflict
	}
	if ticket.RuntimeGovernanceProposal.State == governancemodel.RuntimeGovernanceResolutionProposalRejected {
		return nil, nil, false, common.ErrConflict
	}
	resolution, err := s.resolutions.GetByTicketID(ctx, cmd.TicketID)
	if err != nil && !errors.Is(err, common.ErrNotFound) {
		return nil, nil, false, err
	}
	if resolution != nil {
		if !resolutionMatchesCommand(resolution, cmd) || strings.TrimSpace(resolution.ResolvedAt) == "" {
			return nil, nil, false, common.ErrConflict
		}
	} else {
		resolution = resolutionFromResolveCommand(cmd)
		if err := s.resolutions.Create(ctx, resolution); err != nil {
			return nil, nil, false, err
		}
	}
	if ticket.State != common.DecisionTicketStateOpen && ticket.State != common.DecisionTicketStateResolved {
		return nil, nil, false, common.ErrConflict
	}
	if ticket.State == common.DecisionTicketStateResolved &&
		ticket.RuntimeGovernanceProposal.State == governancemodel.RuntimeGovernanceResolutionProposalCommitted {
		return ticket, resolution, false, nil
	}
	transitioned := ticket.State == common.DecisionTicketStateOpen
	ticket, err = s.applyDecisionLifecycleInternalEvent(ctx, ticket, decisionLifecycleInternalEvent{
		Kind: decisionLifecycleInternalEventProposalCommitted, TicketID: ticket.ID,
		ResolvedAt: resolution.ResolvedAt,
		ResolvedBy: nonEmptyString(stringPayloadValue(cmd.Payload, "resolvedBy"), stringPayloadValue(cmd.Payload, "actor")),
	})
	if err != nil {
		return nil, nil, false, err
	}
	return ticket, resolution, transitioned, nil
}

func (s *decisionMutationService) RejectRuntimeGovernanceResolutionProposal(ctx context.Context, cmd governancecontracts.ResolveTicketCommand, failureClass string, failureReason string) error {
	if s == nil || cmd.ResolutionID == "" || cmd.TicketID == "" || cmd.Type == "" {
		return common.ErrInvalidArgument
	}
	ctx, err := resolveCommandContext(ctx, cmd)
	if err != nil {
		return err
	}
	ticket, err := s.tickets.Get(ctx, cmd.TicketID)
	if err != nil {
		return err
	}
	proposal, err := runtimeGovernanceProposalFromCommand(cmd)
	if err != nil {
		return err
	}
	if ticket.DecisionKind != "runtime_governance" || ticket.State != common.DecisionTicketStateOpen || ticket.RuntimeGovernanceProposal == nil || !sameRuntimeGovernanceProposal(*ticket.RuntimeGovernanceProposal, proposal) {
		return common.ErrConflict
	}
	_, err = s.applyDecisionLifecycleInternalEvent(ctx, ticket, decisionLifecycleInternalEvent{
		Kind: decisionLifecycleInternalEventProposalRejected, TicketID: ticket.ID,
		FailureClass: failureClass, FailureReason: failureReason,
	})
	return err
}

func runtimeGovernanceProposalFromCommand(cmd governancecontracts.ResolveTicketCommand) (governancemodel.RuntimeGovernanceResolutionProposal, error) {
	payload := cmd.Payload.Clone()
	hash, err := runtimeGovernanceProposalPayloadHash(cmd, payload)
	if err != nil {
		return governancemodel.RuntimeGovernanceResolutionProposal{}, err
	}
	return governancemodel.RuntimeGovernanceResolutionProposal{
		ResolutionID:       cmd.ResolutionID,
		ResolutionType:     cmd.Type,
		Payload:            payload,
		ContinuationAction: nonEmptyString(cmd.ContinuationAction, stringPayloadValue(payload, "continuationAction")),
		ResumeRunID:        nonEmptyRunID(cmd.ResumeRunID, common.RunID(stringPayloadValue(payload, "resumeRunId"))),
		SuccessorRunID:     nonEmptyRunID(cmd.SuccessorRunID, common.RunID(stringPayloadValue(payload, "successorRunId"))),
		PayloadHash:        hash,
	}, nil
}

func runtimeGovernanceProposalPayloadHash(cmd governancecontracts.ResolveTicketCommand, payload workorcheventpayload.Payload) (string, error) {
	encoded, err := json.Marshal(struct {
		ResolutionID       common.ResolutionID
		ResolutionType     string
		Payload            workorcheventpayload.Payload
		ContinuationAction string
		ResumeRunID        common.RunID
		SuccessorRunID     common.RunID
	}{
		ResolutionID: cmd.ResolutionID, ResolutionType: cmd.Type, Payload: payload,
		ContinuationAction: nonEmptyString(cmd.ContinuationAction, stringPayloadValue(payload, "continuationAction")),
		ResumeRunID:        nonEmptyRunID(cmd.ResumeRunID, common.RunID(stringPayloadValue(payload, "resumeRunId"))),
		SuccessorRunID:     nonEmptyRunID(cmd.SuccessorRunID, common.RunID(stringPayloadValue(payload, "successorRunId"))),
	})
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(encoded)
	return hex.EncodeToString(sum[:]), nil
}

func sameRuntimeGovernanceProposal(left governancemodel.RuntimeGovernanceResolutionProposal, right governancemodel.RuntimeGovernanceResolutionProposal) bool {
	return left.ResolutionID == right.ResolutionID &&
		left.ResolutionType == right.ResolutionType &&
		left.PayloadHash == right.PayloadHash &&
		left.ContinuationAction == right.ContinuationAction &&
		left.ResumeRunID == right.ResumeRunID &&
		left.SuccessorRunID == right.SuccessorRunID &&
		left.Payload.Equal(right.Payload)
}

func resolutionFromResolveCommand(cmd governancecontracts.ResolveTicketCommand) *governancemodel.Resolution {
	return &governancemodel.Resolution{
		ID:                 cmd.ResolutionID,
		TicketID:           cmd.TicketID,
		ResolvedAt:         newDecisionResolutionTimestamp(),
		Type:               cmd.Type,
		Payload:            cmd.Payload.Clone(),
		ContinuationAction: nonEmptyString(cmd.ContinuationAction, stringPayloadValue(cmd.Payload, "continuationAction")),
		ResumeRunID:        nonEmptyRunID(cmd.ResumeRunID, common.RunID(stringPayloadValue(cmd.Payload, "resumeRunId"))),
		SuccessorRunID:     nonEmptyRunID(cmd.SuccessorRunID, common.RunID(stringPayloadValue(cmd.Payload, "successorRunId"))),
	}
}

func newDecisionResolutionTimestamp() string {
	return time.Now().UTC().Format(time.RFC3339Nano)
}

func resolutionMatchesCommand(existing *governancemodel.Resolution, cmd governancecontracts.ResolveTicketCommand) bool {
	if existing == nil || strings.TrimSpace(existing.ResolvedAt) == "" {
		return false
	}
	expected := resolutionFromResolveCommand(cmd)
	return existing.ID == expected.ID &&
		existing.TicketID == expected.TicketID &&
		existing.Type == expected.Type &&
		existing.Payload.Equal(expected.Payload) &&
		existing.ContinuationAction == expected.ContinuationAction &&
		existing.ResumeRunID == expected.ResumeRunID &&
		existing.SuccessorRunID == expected.SuccessorRunID
}

func (s *decisionMutationService) MarkTicketCreatedNotificationPublished(ctx context.Context, ticket *governancemodel.Ticket) (*governancemodel.Ticket, error) {
	if s == nil || ticket == nil || ticket.ID == "" || ticket.WorkspaceID == "" {
		return nil, common.ErrInvalidArgument
	}
	ctx, err := common.BindRuntimeWorkspaceContext(ctx, ticket.WorkspaceID)
	if err != nil {
		return nil, err
	}
	current, err := s.tickets.Get(ctx, ticket.ID)
	if err != nil {
		return nil, err
	}
	if current.CreatedNotificationPublishedAt != "" {
		return current, nil
	}
	return s.applyDecisionLifecycleInternalEvent(ctx, current, decisionLifecycleInternalEvent{Kind: decisionLifecycleInternalEventCreatedNotificationPublished, TicketID: current.ID})
}

func (s *decisionMutationService) MarkRuntimeGovernanceEvidenceRecorded(ctx context.Context, ticket *governancemodel.Ticket) (*governancemodel.Ticket, error) {
	return s.markRuntimeGovernanceDelivery(ctx, ticket, decisionLifecycleInternalEventProposalEvidenceRecorded)
}

func (s *decisionMutationService) MarkRuntimeGovernanceNotificationPublished(ctx context.Context, ticket *governancemodel.Ticket) (*governancemodel.Ticket, error) {
	return s.markRuntimeGovernanceDelivery(ctx, ticket, decisionLifecycleInternalEventProposalNotificationPublished)
}

func (s *decisionMutationService) MarkResolutionNotificationPublished(ctx context.Context, ticket *governancemodel.Ticket) (*governancemodel.Ticket, error) {
	if s == nil || ticket == nil || ticket.ID == "" || ticket.WorkspaceID == "" || ticket.DecisionKind == "runtime_governance" {
		return nil, common.ErrInvalidArgument
	}
	ctx, err := common.BindRuntimeWorkspaceContext(ctx, ticket.WorkspaceID)
	if err != nil {
		return nil, err
	}
	current, err := s.tickets.Get(ctx, ticket.ID)
	if err != nil {
		return nil, err
	}
	if current.ResolutionNotificationPublishedAt != "" {
		return current, nil
	}
	return s.applyDecisionLifecycleInternalEvent(ctx, current, decisionLifecycleInternalEvent{Kind: decisionLifecycleInternalEventResolutionNotificationPublished, TicketID: current.ID})
}

func (s *decisionMutationService) markRuntimeGovernanceDelivery(ctx context.Context, ticket *governancemodel.Ticket, kind decisionLifecycleInternalEventKind) (*governancemodel.Ticket, error) {
	if s == nil || ticket == nil || ticket.ID == "" || ticket.WorkspaceID == "" {
		return nil, common.ErrInvalidArgument
	}
	ctx, err := common.BindRuntimeWorkspaceContext(ctx, ticket.WorkspaceID)
	if err != nil {
		return nil, err
	}
	current, err := s.tickets.Get(ctx, ticket.ID)
	if err != nil {
		return nil, err
	}
	if current.RuntimeGovernanceProposal == nil {
		return nil, common.ErrConflict
	}
	switch kind {
	case decisionLifecycleInternalEventProposalEvidenceRecorded:
		if current.RuntimeGovernanceProposal.EvidenceRecordedAt != "" {
			return current, nil
		}
	case decisionLifecycleInternalEventProposalNotificationPublished:
		if current.RuntimeGovernanceProposal.ResolutionNotificationPublishedAt != "" {
			return current, nil
		}
	default:
		return nil, common.ErrInvalidArgument
	}
	return s.applyDecisionLifecycleInternalEvent(ctx, current, decisionLifecycleInternalEvent{Kind: kind, TicketID: current.ID})
}

// PurgeDecisionAggregate is the sole physical deletion path for Ticket and
// Resolution. A persisted deletion marker hides the aggregate from public
// reads before either repository item is removed, so a crash can only leave a
// recoverable owner-private tombstone, never a visible orphan.
func (s *decisionMutationService) PurgeDecisionAggregate(ctx context.Context, ticket *governancemodel.Ticket) error {
	if s == nil || ticket == nil || ticket.ID == "" || ticket.WorkspaceID == "" {
		return common.ErrInvalidArgument
	}
	ctx, err := common.BindRuntimeWorkspaceContext(ctx, ticket.WorkspaceID)
	if err != nil {
		return err
	}
	current, err := s.tickets.Get(ctx, ticket.ID)
	if err != nil {
		return err
	}
	if current.WorkspaceID != ticket.WorkspaceID {
		return common.ErrConflict
	}
	if err := s.resolutions.DeleteByTicketID(ctx, current.ID); err != nil && !errors.Is(err, common.ErrNotFound) {
		return err
	}
	if err := s.tickets.Delete(ctx, current.ID); err != nil && !errors.Is(err, common.ErrNotFound) {
		return err
	}
	return nil
}
