package run

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	cd "github.com/muidea/magicCommon/def"
	magicevent "github.com/muidea/magicCommon/event"
	llmcommon "github.com/muidea/workorch/internal/modules/blocks/llm/pkg/common"
	runevents "github.com/muidea/workorch/internal/modules/blocks/run/pkg/events"
	runmodel "github.com/muidea/workorch/internal/modules/blocks/run/pkg/models"
	governanceevents "github.com/muidea/workorch/internal/modules/kernel/governance/pkg/events"
	orchestratorevents "github.com/muidea/workorch/internal/modules/kernel/orchestrator/pkg/events"
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/eventcontract"
	workorchevents "github.com/muidea/workorch/internal/pkg/events"
	"github.com/muidea/workorch/internal/pkg/repository"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

const workspaceExecutionIntentRunSource = "blocks/workspace"

func (m *Biz) handleWorkspaceExecutionIntent(ev magicevent.Event, result magicevent.Result) {
	response, err := m.executeWorkspaceExecutionIntent(ev)
	if result == nil {
		return
	}
	if err != nil {
		result.Set(nil, &cd.Error{Code: cd.Unexpected, Message: err.Error(), Cause: err})
		return
	}
	if err := response.Validate(); err != nil {
		result.Set(nil, &cd.Error{Code: cd.Unexpected, Message: err.Error(), Cause: err})
		return
	}
	result.Set(response, nil)
}

// executeWorkspaceExecutionIntent converts a Workspace-owner selection fact
// to a Run-private SM-1 action. No ingress source supplies a target state;
// all activation, replacement, and continuation choices are made by Run
// against its own persisted records.
func (m *Biz) executeWorkspaceExecutionIntent(ev magicevent.Event) (runevents.WorkspaceExecutionIntentResult, error) {
	if m == nil || ev == nil {
		return runevents.WorkspaceExecutionIntentResult{}, common.ErrInvalidArgument
	}
	leave, err := m.enterOwnerCommand(false)
	if err != nil {
		return runevents.WorkspaceExecutionIntentResult{}, err
	}
	defer leave()
	cmd, ok := ev.Data().(runevents.WorkspaceExecutionIntentCommand)
	if !ok || ev.Source() != workspaceExecutionIntentRunSource {
		return runevents.WorkspaceExecutionIntentResult{}, common.ErrInvalidArgument
	}
	if err := cmd.Validate(); err != nil {
		return runevents.WorkspaceExecutionIntentResult{}, err
	}
	cmd = cmd.Normalized()
	ctx, err := common.BindRuntimeWorkspaceContext(ev.Context(), cmd.WorkspaceID)
	if err != nil {
		return runevents.WorkspaceExecutionIntentResult{}, err
	}
	switch cmd.Kind {
	case runtimecontract.RuntimeExecutionIntentResume:
		return m.resumeWorkspaceExecutionIntent(ctx, cmd)
	case runtimecontract.RuntimeExecutionIntentRestart:
		return m.restartWorkspaceExecutionIntent(ctx, cmd)
	default:
		return runevents.WorkspaceExecutionIntentResult{}, common.ErrInvalidArgument
	}
}

func runExecutionIntentResult(cmd runevents.WorkspaceExecutionIntentCommand, runID common.RunID, outcome runtimecontract.RuntimeExecutionIntentOutcome, reason runtimecontract.RuntimeExecutionIntentReason) runevents.WorkspaceExecutionIntentResult {
	return runevents.WorkspaceExecutionIntentResult{
		RuntimeExecutionIntentAdmission: runtimecontract.RuntimeExecutionIntentAdmission{
			WorkspaceID: cmd.WorkspaceID,
			RunID:       runID,
			RequestID:   cmd.RequestID,
			Kind:        cmd.Kind,
			Outcome:     outcome,
			Reason:      reason,
		},
	}
}

func (m *Biz) resumeWorkspaceExecutionIntent(ctx context.Context, cmd runevents.WorkspaceExecutionIntentCommand) (runevents.WorkspaceExecutionIntentResult, error) {
	current, err := m.runs.GetByWorkspaceID(ctx, cmd.WorkspaceID, cmd.RunID)
	if err != nil {
		if err == common.ErrNotFound {
			return runExecutionIntentResult(cmd, cmd.RunID, runtimecontract.RuntimeExecutionIntentRestartRequired, runtimecontract.RuntimeExecutionIntentReasonSelectedRunAbsent), nil
		}
		return runevents.WorkspaceExecutionIntentResult{}, err
	}
	if runStateIsTerminal(current.State) {
		return runExecutionIntentResult(cmd, current.ID, runtimecontract.RuntimeExecutionIntentRestartRequired, runtimecontract.RuntimeExecutionIntentReasonSelectedRunTerminal), nil
	}
	// Resume is isolated from every later Workspace candidate or promotion. The
	// selected Run's immutable bootstrap is the only startup input authority.
	if current.RuntimeBootstrap == nil ||
		current.RuntimeBootstrap.Definition.Normalized().Revision != strings.TrimSpace(current.DefinitionRevision) ||
		current.RuntimeBootstrap.Definition.Normalized().StartupInputHash != strings.TrimSpace(current.StartupInputHash) {
		return runExecutionIntentResult(cmd, current.ID, runtimecontract.RuntimeExecutionIntentFreshActivationRequired, runtimecontract.RuntimeExecutionIntentReasonRuntimeBootstrapMissing), nil
	}
	switch current.State {
	case common.RunStateActive:
		m.publishContinuationRequested(ctx, current, "workspace-execution/resume/"+cmd.RequestID)
		return runExecutionIntentResult(cmd, current.ID, runtimecontract.RuntimeExecutionIntentReconciliationRequested, runtimecontract.RuntimeExecutionIntentReasonCurrentRunContinuationAccepted), nil
	case common.RunStatePending:
		transition, err := m.applyRunActivation(ctx, activateRunFact{
			WorkspaceID: cmd.WorkspaceID, RunID: current.ID,
			CausationID: "workspace-execution/resume/" + cmd.RequestID, ReconciliationRequestID: cmd.RequestID,
		})
		if err != nil {
			return runevents.WorkspaceExecutionIntentResult{}, err
		}
		return runExecutionIntentResult(cmd, transition.Run.ID, runtimecontract.RuntimeExecutionIntentReconciliationRequested, runtimecontract.RuntimeExecutionIntentReasonPendingRunActivated), nil
	case common.RunStateBlockedOnDecision, common.RunStateBlockedOnApproval:
		return runExecutionIntentResult(cmd, current.ID, runtimecontract.RuntimeExecutionIntentGovernanceRequired, runtimecontract.RuntimeExecutionIntentReasonGovernancePending), nil
	default:
		return runExecutionIntentResult(cmd, current.ID, runtimecontract.RuntimeExecutionIntentRestartRequired, runtimecontract.RuntimeExecutionIntentReasonRunNotResumable), nil
	}
}

type restartPostUnlockActions struct {
	recallRun          *runmodel.Run
	scheduleRecoveryWS common.WorkspaceID
	scheduleRecoveryID common.RunID
}

func (m *Biz) restartWorkspaceExecutionIntent(ctx context.Context, cmd runevents.WorkspaceExecutionIntentCommand) (runevents.WorkspaceExecutionIntentResult, error) {
	response, actions, err := m.restartWorkspaceExecutionIntentLocked(ctx, cmd)
	if actions.recallRun != nil {
		m.publishCreatedRunActivationMemoryRecall(ctx, actions.recallRun)
	}
	if actions.scheduleRecoveryID != "" {
		m.scheduleReplacementRecovery(actions.scheduleRecoveryWS, actions.scheduleRecoveryID)
	}
	return response, err
}

func (m *Biz) restartWorkspaceExecutionIntentLocked(ctx context.Context, cmd runevents.WorkspaceExecutionIntentCommand) (runevents.WorkspaceExecutionIntentResult, restartPostUnlockActions, error) {
	m.workspaceReplacementMu.Lock()
	defer m.workspaceReplacementMu.Unlock()
	m.workspaceExecutionMu.Lock()
	defer m.workspaceExecutionMu.Unlock()
	var actions restartPostUnlockActions
	cmdPayloadHash, err := runevents.WorkspaceExecutionIntentPayloadHash(cmd)
	if err != nil {
		return runevents.WorkspaceExecutionIntentResult{}, actions, err
	}
	if reader, ok := m.runs.(repository.RunExecutionIntentReceiptReader); ok {
		priorReceipt, readErr := reader.ReadWorkspaceExecutionIntentReceipt(ctx, cmd.WorkspaceID, cmd.RequestID)
		if readErr != nil {
			return runevents.WorkspaceExecutionIntentResult{}, actions, readErr
		}
		if priorReceipt != nil {
			if priorReceipt.PayloadHash != cmdPayloadHash {
				return runevents.WorkspaceExecutionIntentResult{}, actions, fmt.Errorf("%w: restart request identity was reused with different sealed input", common.ErrConflict)
			}
			if priorReceipt.IsRejectedOrAborted() {
				return runevents.WorkspaceExecutionIntentResult{RuntimeExecutionIntentAdmission: priorReceipt.Admission}, actions, nil
			}
		}
	}
	requestedIntent := replacementIntentFromCommand(cmd)
	facts, err := m.runs.ListInventory(ctx, cmd.WorkspaceID)
	if err != nil {
		return runevents.WorkspaceExecutionIntentResult{}, actions, err
	}
	for _, fact := range facts {
		if strings.TrimSpace(fact.ActivationRequestID) == cmd.RequestID {
			item, err := m.runs.GetByWorkspaceID(ctx, cmd.WorkspaceID, fact.ID)
			if err != nil {
				return runevents.WorkspaceExecutionIntentResult{}, actions, err
			}
			if !replacementRunMatchesIntent(item, requestedIntent) {
				return runevents.WorkspaceExecutionIntentResult{}, actions, fmt.Errorf("%w: restart request identity was reused with different sealed input", common.ErrConflict)
			}
			switch item.State {
			case common.RunStatePending:
				if err := validatePendingWorkspaceActivation(item); err != nil {
					return runevents.WorkspaceExecutionIntentResult{}, actions, err
				}
				var related []*runmodel.Run
				if item.Lineage.PredecessorRunID != "" {
					pred, predErr := m.runs.GetByWorkspaceID(ctx, cmd.WorkspaceID, item.Lineage.PredecessorRunID)
					if predErr != nil && !errors.Is(predErr, common.ErrNotFound) {
						return runevents.WorkspaceExecutionIntentResult{}, actions, predErr
					}
					if pred != nil {
						related = []*runmodel.Run{pred}
					}
				}
				predecessor, err := validatePendingReplacementSuccessor(item, runInventoryByWorkspaceAndID(append(related, item)))
				if err != nil {
					return runevents.WorkspaceExecutionIntentResult{}, actions, err
				}
				if predecessor != nil {
					// A linked successor is not an ordinary create-before-activate
					// cut. Its predecessor must first seal SuccessorRunID and the
					// superseded lineage through the replacement private reducer.
					// Exact ingress replay may wake that persisted transaction, but
					// must not activate the child directly.
					actions.scheduleRecoveryWS = predecessor.WorkspaceID
					actions.scheduleRecoveryID = predecessor.ID
					return runExecutionIntentResult(cmd, item.ID, runtimecontract.RuntimeExecutionIntentReplacementPending, runtimecontract.RuntimeExecutionIntentReasonDuplicateRestart), actions, nil
				}
				transition, err := m.applyRunActivation(ctx, activateRunFact{
					WorkspaceID: item.WorkspaceID, RunID: item.ID,
					CausationID: "workspace-execution/restart-replay/" + cmd.RequestID,
				})
				if err != nil {
					return runevents.WorkspaceExecutionIntentResult{}, actions, err
				}
				return runExecutionIntentResult(cmd, transition.Run.ID, runtimecontract.RuntimeExecutionIntentReconciliationRequested, runtimecontract.RuntimeExecutionIntentReasonPendingRunActivated), actions, nil
			case common.RunStateActive:
				// Run-state notifications are an at-least-once hint, not durable
				// authority. Replaying the exact restart must therefore provide a
				// fresh owner fact after the activation CAS/notification cut.
				m.publishContinuationRequested(ctx, item, "workspace-execution/restart-replay/"+cmd.RequestID)
				return runExecutionIntentResult(cmd, item.ID, runtimecontract.RuntimeExecutionIntentReconciliationRequested, runtimecontract.RuntimeExecutionIntentReasonCurrentRunContinuationAccepted), actions, nil
			case common.RunStateBlockedOnDecision, common.RunStateBlockedOnApproval:
				return runExecutionIntentResult(cmd, item.ID, runtimecontract.RuntimeExecutionIntentGovernanceRequired, runtimecontract.RuntimeExecutionIntentReasonGovernancePending), actions, nil
			default:
				return runevents.WorkspaceExecutionIntentResult{}, actions, fmt.Errorf("%w: restart request already belongs to a terminal or non-reconcilable Run", common.ErrConflict)
			}
		}
	}
	// A successor can be durably created before its predecessor seals the
	// SuccessorRunID CAS. Resolve the exact ActivationRequestID across the
	// complete inventory first; repository ordering must not let the older
	// predecessor shadow that already-materialized child.
	for _, fact := range facts {
		if fact.HasReplacementIntent && fact.ReplacementRequestID == cmd.RequestID {
			item, err := m.runs.GetByWorkspaceID(ctx, cmd.WorkspaceID, fact.ID)
			if err != nil {
				return runevents.WorkspaceExecutionIntentResult{}, actions, err
			}
			if item.ReplacementIntent == nil || !item.ReplacementIntent.ValidFor(item) {
				return runevents.WorkspaceExecutionIntentResult{}, actions, fmt.Errorf("%w: persisted replacement intent is invalid", common.ErrConflict)
			}
			expectedIntent := replacementIntentForPredecessor(requestedIntent, item)
			if !replacementIntentMatches(item.ReplacementIntent, expectedIntent) {
				return runevents.WorkspaceExecutionIntentResult{}, actions, fmt.Errorf("%w: restart request identity was reused with different sealed input", common.ErrConflict)
			}
			if item.ReplacementIntent.State == runmodel.ReplacementIntentClarificationResolutionRejected {
				return runevents.WorkspaceExecutionIntentResult{}, actions, common.ErrConflict
			}
			successorRunID := item.ReplacementIntent.SuccessorRunID
			if canPromoteTerminalPredecessorReplacement(item) {
				now := time.Now().UTC().Format(time.RFC3339Nano)
				if promoted, promoteErr := m.submitReplacementInternalEvent(ctx, m.runs, replacementInternalEvent{
					Kind: replacementInternalEventTerminalPredecessorObserved, WorkspaceID: item.WorkspaceID, RunID: item.ID,
					OccurredAt: now,
					TerminalPredecessor: &replacementTerminalPredecessorFact{
						RequestID: item.ReplacementIntent.RequestID, NextDueAt: now,
					},
				}); promoteErr == nil && promoted.Intent != nil && promoted.Intent.SuccessorRunID != "" {
					successorRunID = promoted.Intent.SuccessorRunID
				}
			}
			runID := item.ID
			if successorRunID != "" {
				runID = successorRunID
			}
			actions.scheduleRecoveryWS = item.WorkspaceID
			actions.scheduleRecoveryID = item.ID
			return runExecutionIntentResult(cmd, runID, runtimecontract.RuntimeExecutionIntentReplacementPending, runtimecontract.RuntimeExecutionIntentReasonDuplicateRestart), actions, nil
		}
	}
	for _, fact := range facts {
		if fact.State == common.RunStatePending && strings.TrimSpace(fact.ActivationRequestID) != "" {
			return runevents.WorkspaceExecutionIntentResult{}, actions, fmt.Errorf("%w: another restart activation is durably pending", common.ErrConflict)
		}
	}
	for _, fact := range facts {
		if !fact.HasReplacementIntent {
			continue
		}
		if fact.ReplacementState != runmodel.ReplacementIntentCompleted &&
			fact.ReplacementState != runmodel.ReplacementIntentClarificationResolutionRejected {
			item, err := m.runs.GetByWorkspaceID(ctx, cmd.WorkspaceID, fact.ID)
			if err != nil {
				return runevents.WorkspaceExecutionIntentResult{}, actions, err
			}
			if item.ReplacementIntent == nil || !item.ReplacementIntent.ValidFor(item) {
				return runevents.WorkspaceExecutionIntentResult{}, actions, fmt.Errorf("%w: persisted replacement intent is invalid", common.ErrConflict)
			}
			if !replacementIntentExhaustedRetirable(item) {
				return runevents.WorkspaceExecutionIntentResult{}, actions, fmt.Errorf("%w: another Workspace replacement transaction is still open", common.ErrConflict)
			}
		}
	}
	var predecessorFact *runmodel.RunInventoryItem
	var terminalFact *runmodel.RunInventoryItem
	for i := range facts {
		fact := &facts[i]
		if runStateIsTerminal(fact.State) {
			if fact.WorkspaceRunGeneration == 0 {
				return runevents.WorkspaceExecutionIntentResult{}, actions, fmt.Errorf("%w: terminal Run lacks owner generation", common.ErrConflict)
			}
			if terminalFact == nil || fact.WorkspaceRunGeneration > terminalFact.WorkspaceRunGeneration {
				terminalFact = fact
			}
			continue
		}
		if predecessorFact != nil && predecessorFact.ID != fact.ID {
			return runevents.WorkspaceExecutionIntentResult{}, actions, fmt.Errorf("%w: more than one non-terminal Run belongs to Workspace", common.ErrConflict)
		}
		predecessorFact = fact
	}
	if predecessorFact == nil {
		predecessorFact = terminalFact
	}
	var predecessor *runmodel.Run
	if predecessorFact != nil {
		predecessor, err = m.runs.GetByWorkspaceID(ctx, cmd.WorkspaceID, predecessorFact.ID)
		if err != nil {
			return runevents.WorkspaceExecutionIntentResult{}, actions, err
		}
		if predecessor.ReplacementIntent != nil && !predecessor.ReplacementIntent.ValidFor(predecessor) {
			return runevents.WorkspaceExecutionIntentResult{}, actions, fmt.Errorf("%w: persisted replacement intent is invalid", common.ErrConflict)
		}
	}
	if predecessor == nil {
		if err := m.requireFreshExecutionReceiptSink(ctx, cmd); err != nil {
			return runevents.WorkspaceExecutionIntentResult{}, actions, err
		}
		created, err := m.createWorkspaceExecutionReplacementLocked(ctx, requestedIntent, "")
		if err != nil {
			return runevents.WorkspaceExecutionIntentResult{}, actions, err
		}
		response := runExecutionIntentResult(cmd, created.ID, runtimecontract.RuntimeExecutionIntentReconciliationRequested, runtimecontract.RuntimeExecutionIntentReasonNewRunActivated)
		receipt, err := buildExecutionIntentReceipt(cmd, response)
		if err != nil {
			return runevents.WorkspaceExecutionIntentResult{}, actions, err
		}
		if err := m.activateWorkspaceExecutionReplacementWithReceipt(ctx, created, cmd.RequestID, &receipt); err != nil {
			return runevents.WorkspaceExecutionIntentResult{}, actions, err
		}
		actions.recallRun = created
		return response, actions, nil
	}
	requestedIntent = replacementIntentForPredecessor(requestedIntent, predecessor)
	if runtimeDefinitionClarificationInputNotRevised(predecessor, requestedIntent) {
		response := runExecutionIntentResult(cmd, predecessor.ID, runtimecontract.RuntimeExecutionIntentGovernanceRequired, runtimecontract.RuntimeExecutionIntentReasonDefinitionClarificationPending)
		if _, ok := m.runs.(repository.RunExecutionIntentFenceWriter); ok {
			rec, recErr := m.recordExecutionIntentRejection(ctx, cmd, response)
			if recErr != nil {
				return runevents.WorkspaceExecutionIntentResult{}, actions, recErr
			}
			return runevents.WorkspaceExecutionIntentResult{RuntimeExecutionIntentAdmission: rec.Admission}, actions, nil
		}
		return response, actions, nil
	}
	if err := m.requireFreshExecutionReceiptSink(ctx, cmd); err != nil {
		return runevents.WorkspaceExecutionIntentResult{}, actions, err
	}
	reason := runtimecontract.RuntimeExecutionIntentReasonPredecessorSupersedeRequested
	if runStateIsTerminal(predecessor.State) {
		reason = runtimecontract.RuntimeExecutionIntentReasonTerminalPredecessorSuccessorRequested
	}
	response := runExecutionIntentResult(cmd, predecessor.ID, runtimecontract.RuntimeExecutionIntentReplacementPending, reason)
	receipt, err := buildExecutionIntentReceipt(cmd, response)
	if err != nil {
		return runevents.WorkspaceExecutionIntentResult{}, actions, err
	}
	if err := m.persistReplacementIntentWithReceipt(ctx, predecessor, requestedIntent, &receipt); err != nil {
		return runevents.WorkspaceExecutionIntentResult{}, actions, err
	}
	// Persist replacement intent + durable original receipt atomically BEFORE
	// waking background replacement recovery after unlock, avoiding CAS races
	// and lock starvation against receipt reads.
	actions.scheduleRecoveryWS = predecessor.WorkspaceID
	actions.scheduleRecoveryID = predecessor.ID
	return response, actions, nil
}

// replacementIntentForPredecessor derives the immutable clarification
// identity from Run-owned predecessor state. Exact replay therefore compares
// the same ticket/startup-input lineage that was sealed on the first write,
// while any changed successor bootstrap still fails the payload comparison.
// It deliberately leaves State empty: only the replacement owner-private
// reducer may select the initial lifecycle state.
func replacementIntentForPredecessor(intent runmodel.ReplacementIntent, predecessor *runmodel.Run) runmodel.ReplacementIntent {
	if predecessor == nil {
		return intent
	}
	ticketID := predecessor.BlockingTicketID
	if !isRuntimeDefinitionClarificationTicket(ticketID) && predecessor.ReplacementIntent != nil {
		ticketID = predecessor.ReplacementIntent.ClarificationTicketID
	}
	if !isRuntimeDefinitionClarificationTicket(ticketID) {
		return intent
	}
	intent.ClarificationTicketID = ticketID
	intent.PredecessorStartupInputHash = strings.TrimSpace(predecessor.StartupInputHash)
	intent.SuccessorStartupInputHash = strings.TrimSpace(intent.StartupInputHash)
	intent.ReplacementIntentID = "runtime-definition-replacement/" + intent.RequestID
	intent.ReplacementIntentHash = runmodel.StableReplacementIntentHash(intent)
	return intent
}

// runtimeDefinitionClarificationInputNotRevised is the Run-owner admission
// guard for a clarification replacement. Both lineage coordinates must move
// before the private replacement reducer is invoked; ReplacementIntent.ValidFor
// retains the same rule as a defensive persistence invariant.
func runtimeDefinitionClarificationInputNotRevised(predecessor *runmodel.Run, intent runmodel.ReplacementIntent) bool {
	if predecessor == nil ||
		predecessor.State != common.RunStateBlockedOnDecision ||
		!isRuntimeDefinitionClarificationTicket(predecessor.BlockingTicketID) ||
		intent.ClarificationTicketID != predecessor.BlockingTicketID {
		return false
	}
	return strings.TrimSpace(intent.DefinitionRevision) == strings.TrimSpace(predecessor.DefinitionRevision) ||
		strings.TrimSpace(intent.StartupInputHash) == strings.TrimSpace(predecessor.StartupInputHash)
}

func replacementIntentMatches(current *runmodel.ReplacementIntent, requested runmodel.ReplacementIntent) bool {
	if current == nil || current.Bootstrap == nil || requested.Bootstrap == nil {
		return false
	}
	return current.RequestID == requested.RequestID &&
		current.WorkspaceID == requested.WorkspaceID &&
		current.GoalID == requested.GoalID &&
		current.DoDID == requested.DoDID &&
		strings.TrimSpace(current.DefinitionRevision) == strings.TrimSpace(requested.DefinitionRevision) &&
		strings.TrimSpace(current.StartupInputHash) == strings.TrimSpace(requested.StartupInputHash) &&
		current.ReconciliationScope == requested.ReconciliationScope &&
		current.Kind == requested.Kind &&
		strings.TrimSpace(current.Reason) == strings.TrimSpace(requested.Reason) &&
		current.ClarificationTicketID == requested.ClarificationTicketID &&
		strings.TrimSpace(current.ReplacementIntentID) == strings.TrimSpace(requested.ReplacementIntentID) &&
		strings.TrimSpace(current.ReplacementIntentHash) == strings.TrimSpace(requested.ReplacementIntentHash) &&
		strings.TrimSpace(current.PredecessorStartupInputHash) == strings.TrimSpace(requested.PredecessorStartupInputHash) &&
		strings.TrimSpace(current.SuccessorStartupInputHash) == strings.TrimSpace(requested.SuccessorStartupInputHash) &&
		runtimecontract.StableRuntimeBootstrapHash(*current.Bootstrap) == runtimecontract.StableRuntimeBootstrapHash(*requested.Bootstrap)
}

func replacementRunMatchesIntent(current *runmodel.Run, requested runmodel.ReplacementIntent) bool {
	if current == nil || current.RuntimeBootstrap == nil || requested.Bootstrap == nil {
		return false
	}
	return strings.TrimSpace(current.ActivationRequestID) == requested.RequestID &&
		current.WorkspaceID == requested.WorkspaceID &&
		current.GoalID == requested.GoalID &&
		current.DoDID == requested.DoDID &&
		strings.TrimSpace(current.DefinitionRevision) == strings.TrimSpace(requested.DefinitionRevision) &&
		strings.TrimSpace(current.StartupInputHash) == strings.TrimSpace(requested.StartupInputHash) &&
		current.ReconciliationScope == requested.ReconciliationScope &&
		runtimecontract.StableRuntimeBootstrapHash(*current.RuntimeBootstrap) == runtimecontract.StableRuntimeBootstrapHash(*requested.Bootstrap)
}

func replacementIntentFromCommand(cmd runevents.WorkspaceExecutionIntentCommand) runmodel.ReplacementIntent {
	bootstrap := cmd.Bootstrap.Clone()
	return runmodel.ReplacementIntent{
		RequestID: cmd.RequestID, WorkspaceID: cmd.WorkspaceID, GoalID: cmd.GoalID, DoDID: cmd.DoDID,
		DefinitionRevision: cmd.DefinitionRevision, StartupInputHash: cmd.StartupInputHash, Bootstrap: &bootstrap,
		ReconciliationScope: runtimecontract.RuntimeCWIReconciliationScopeWorkspaceFull,
		Kind:                runtimecontract.RuntimeTerminationSuperseded, Reason: "workspace execution restart/" + cmd.RequestID,
	}
}

func (m *Biz) persistReplacementIntent(ctx context.Context, predecessor *runmodel.Run, intent runmodel.ReplacementIntent) error {
	return m.persistReplacementIntentWithReceipt(ctx, predecessor, intent, nil)
}

func (m *Biz) persistReplacementIntentWithReceipt(ctx context.Context, predecessor *runmodel.Run, intent runmodel.ReplacementIntent, receipt *runmodel.WorkspaceExecutionIntentReceipt) error {
	if predecessor == nil || predecessor.ID == "" || predecessor.WorkspaceID == "" || intent.State != "" {
		return common.ErrInvalidArgument
	}
	if intent.Bootstrap != nil {
		if err := runtimecontract.ValidateRuntimeBootstrapRaw(*intent.Bootstrap); err != nil {
			return err
		}
	}
	clone := runmodel.CloneReplacementIntent(intent)
	var receiptClone *runmodel.WorkspaceExecutionIntentReceipt
	if receipt != nil {
		value := *receipt
		receiptClone = &value
	}
	_, err := m.submitReplacementInternalEvent(ctx, m.runs, replacementInternalEvent{
		Kind: replacementInternalEventRequested, WorkspaceID: predecessor.WorkspaceID, RunID: predecessor.ID, Requested: &clone,
		RequestedExecutionReceipt: receiptClone,
		OccurredAt:                time.Now().UTC().Format(time.RFC3339Nano),
	})
	return err
}

func (m *Biz) createWorkspaceExecutionReplacement(ctx context.Context, intent runmodel.ReplacementIntent, predecessorID common.RunID) (*runmodel.Run, error) {
	item, err := m.createWorkspaceExecutionReplacementLocked(ctx, intent, predecessorID)
	if err != nil {
		return nil, err
	}
	// Workspace execution replacement persists the successor and its lineage
	// inside the Run owner. Hand off the sealed activation-memory fact only
	// after the Run record is durable.
	m.publishCreatedRunActivationMemoryRecall(ctx, item)
	return item, nil
}

func (m *Biz) publishCreatedRunActivationMemoryRecall(ctx context.Context, item *runmodel.Run) {
	if m == nil || item == nil {
		return
	}
	m.publishRuntimeActivationMemoryRecall(ctx, runtimeActivationMemoryRecall{
		RunID: item.ID, WorkspaceID: item.WorkspaceID, RuntimeBootstrap: item.RuntimeBootstrap,
	}, item.CreatedAt)
}

func (m *Biz) createWorkspaceExecutionReplacementLocked(ctx context.Context, intent runmodel.ReplacementIntent, predecessorID common.RunID) (*runmodel.Run, error) {
	if intent.Bootstrap == nil {
		return nil, common.ErrInvalidArgument
	}
	if err := runtimecontract.ValidateRuntimeBootstrapRaw(*intent.Bootstrap); err != nil {
		return nil, err
	}
	bootstrap := intent.Bootstrap.Clone()
	if err := bootstrap.Validate(); err != nil {
		return nil, err
	}
	facts, err := m.runs.ListInventory(ctx, intent.WorkspaceID)
	if err != nil {
		return nil, err
	}
	for _, fact := range facts {
		if strings.TrimSpace(fact.ActivationRequestID) == intent.RequestID {
			item, err := m.runs.GetByWorkspaceID(ctx, intent.WorkspaceID, fact.ID)
			if err != nil {
				return nil, err
			}
			if replacementRunMatchesIntent(item, intent) {
				return item, nil
			}
			return nil, common.ErrConflict
		}
	}
	var predecessorResultID common.ResultID
	if predecessorID != "" {
		predecessor, err := m.runs.GetByWorkspaceID(ctx, intent.WorkspaceID, predecessorID)
		if err != nil && !errors.Is(err, common.ErrNotFound) {
			return nil, err
		}
		if predecessor == nil || !runStateIsTerminal(predecessor.State) || predecessor.TerminalDelivery == nil || predecessor.TerminalResultID == "" {
			return nil, fmt.Errorf("%w: replacement predecessor lacks terminal Result lineage", common.ErrConflict)
		}
		predecessorResultID = predecessor.TerminalResultID
	}
	item, err := submitRunCreationInternalEvent(ctx, m.runs, runCreationInternalEvent{
		Kind: runCreationInternalEventRequested,
		Requested: &runCreationRequestedFact{
			WorkspaceID: intent.WorkspaceID, GoalID: intent.GoalID, DoDID: intent.DoDID,
			PredecessorRunID: predecessorID, PredecessorResultID: predecessorResultID,
			DefinitionRevision: intent.DefinitionRevision, StartupInputHash: intent.StartupInputHash,
			InitialStepKind: llmcommon.StepKindWorkspaceExecution, RuntimeBootstrap: &bootstrap,
			ActivationRequestID: intent.RequestID, ReconciliationScope: intent.ReconciliationScope,
		},
	})
	if err != nil {
		return nil, err
	}
	if err := m.publishRunEvent(ctx, runevents.TopicRunCreated, item); err != nil {
		return nil, err
	}
	return item, nil
}

func (m *Biz) activateWorkspaceExecutionReplacement(ctx context.Context, run *runmodel.Run, requestID string) error {
	return m.activateWorkspaceExecutionReplacementWithReceipt(ctx, run, requestID, nil)
}

func (m *Biz) activateWorkspaceExecutionReplacementWithReceipt(ctx context.Context, run *runmodel.Run, requestID string, receipt *runmodel.WorkspaceExecutionIntentReceipt) error {
	if run == nil {
		return common.ErrInvalidArgument
	}
	var receiptClone *runmodel.WorkspaceExecutionIntentReceipt
	if receipt != nil {
		value := *receipt
		receiptClone = &value
	}
	_, err := m.applyRunActivation(ctx, activateRunFact{
		WorkspaceID: run.WorkspaceID, RunID: run.ID, CausationID: "workspace-execution/restart/" + requestID,
		ExecutionIntentReceipt: receiptClone,
	})
	return err
}

// validatePendingWorkspaceActivation proves that a pending Run is exactly the
// durable first half of Workspace restart activation. Recovery never guesses
// from RunID or timestamps and never rebuilds sealed startup input.
func validatePendingWorkspaceActivation(item *runmodel.Run) error {
	if item == nil || item.State != common.RunStatePending || item.ID == "" || item.WorkspaceID == "" ||
		item.WorkspaceRunGeneration == 0 || strings.TrimSpace(item.ActivationRequestID) == "" ||
		item.RuntimeBootstrap == nil || item.ReconciliationScope != runtimecontract.RuntimeCWIReconciliationScopeWorkspaceFull ||
		strings.TrimSpace(item.InitialStepKind) != llmcommon.StepKindWorkspaceExecution ||
		item.Lineage.LineageState != runmodel.RunLineageStateActive || item.Lineage.SuccessorRunID != "" ||
		strings.TrimSpace(item.StartedAt) != "" || strings.TrimSpace(item.EndedAt) != "" || item.TerminalDelivery != nil ||
		item.BlockingTicketID != "" || item.BlockingApprovalID != "" || strings.TrimSpace(item.FailureReason) != "" {
		return fmt.Errorf("%w: pending restart activation record is incomplete or inconsistent", common.ErrConflict)
	}
	if item.ID != runmodel.WorkspaceRunID(item.WorkspaceRunGeneration) {
		return fmt.Errorf("%w: pending restart activation generation is not canonical", common.ErrConflict)
	}
	if err := item.RuntimeBootstrap.Validate(); err != nil {
		return fmt.Errorf("%w: pending restart bootstrap is invalid: %v", common.ErrConflict, err)
	}
	definition := item.RuntimeBootstrap.Definition.Normalized()
	if definition.GoalID != item.GoalID || definition.DoDID != item.DoDID ||
		definition.Revision != strings.TrimSpace(item.DefinitionRevision) ||
		definition.StartupInputHash != strings.TrimSpace(item.StartupInputHash) {
		return fmt.Errorf("%w: pending restart bootstrap does not match Run identity", common.ErrConflict)
	}
	return nil
}

// validatePendingReplacementSuccessor distinguishes the second half of a
// replacement transaction from a root restart activation. A successor can be
// durable before the predecessor's lineage CAS; neither startup nor an exact
// Workspace ingress replay may activate it across that cut.
type workspaceRunInventoryKey struct {
	workspaceID common.WorkspaceID
	runID       common.RunID
}

func validatePendingReplacementSuccessor(item *runmodel.Run, inventory map[workspaceRunInventoryKey]*runmodel.Run) (*runmodel.Run, error) {
	if item == nil {
		return nil, common.ErrInvalidArgument
	}
	predecessorID := item.Lineage.PredecessorRunID
	predecessorResultID := item.Lineage.PredecessorResultID
	if predecessorID == "" && predecessorResultID == "" {
		return nil, nil
	}
	if predecessorID == "" || predecessorResultID == "" || item.Lineage.LineageState != runmodel.RunLineageStateActive || item.Lineage.SuccessorRunID != "" {
		return nil, fmt.Errorf("%w: pending replacement successor lineage is incomplete", common.ErrConflict)
	}
	predecessor := inventory[workspaceRunInventoryKey{workspaceID: item.WorkspaceID, runID: predecessorID}]
	if predecessor == nil || !runStateIsTerminal(predecessor.State) ||
		predecessor.TerminalResultID != predecessorResultID || predecessor.ReplacementIntent == nil ||
		!predecessor.ReplacementIntent.ValidFor(predecessor) ||
		!replacementRunMatchesIntent(item, *predecessor.ReplacementIntent) {
		return nil, fmt.Errorf("%w: pending replacement successor is not bound to its predecessor transaction", common.ErrConflict)
	}
	if predecessor.WorkspaceRunGeneration == ^uint64(0) ||
		item.WorkspaceRunGeneration != predecessor.WorkspaceRunGeneration+1 ||
		item.ID != runmodel.WorkspaceRunID(item.WorkspaceRunGeneration) {
		return nil, fmt.Errorf("%w: pending replacement successor generation is not canonical", common.ErrConflict)
	}
	intent := predecessor.ReplacementIntent
	if intent.Recovery.Stage != runmodel.ReplacementRecoverySuccessorMaterialization || !replacementRecoveryAdmissibleAtStartup(intent.Recovery.State) {
		return nil, fmt.Errorf("%w: pending replacement successor has no recoverable owner lease", common.ErrConflict)
	}
	switch intent.State {
	case runmodel.ReplacementIntentTerminationAcknowledged:
		if intent.SuccessorRunID != "" || predecessor.Lineage.SuccessorRunID != "" {
			return nil, fmt.Errorf("%w: unbound replacement successor has conflicting predecessor lineage", common.ErrConflict)
		}
	case runmodel.ReplacementIntentSuccessorCreated:
		if intent.SuccessorRunID != item.ID || predecessor.Lineage.SuccessorRunID != item.ID || predecessor.Lineage.LineageState != runmodel.RunLineageStateSuperseded {
			return nil, fmt.Errorf("%w: replacement successor lineage binding drifted", common.ErrConflict)
		}
	default:
		return nil, fmt.Errorf("%w: pending replacement successor is inconsistent with predecessor stage", common.ErrConflict)
	}
	return predecessor, nil
}

// replacementRecoveryAdmissibleAtStartup separates structural durability from
// process-local scheduling. Exhausted is a valid terminal owner lease: startup
// must retain its linked pending child for diagnosis/exact replay, but
// scheduleReplacementRecovery deliberately mounts no new attempt for it.
func replacementRecoveryAdmissibleAtStartup(state runmodel.ReplacementRecoveryState) bool {
	return state == runmodel.ReplacementRecoveryScheduled ||
		state == runmodel.ReplacementRecoveryRunning ||
		state == runmodel.ReplacementRecoveryExhausted
}

func runInventoryByWorkspaceAndID(items []*runmodel.Run) map[workspaceRunInventoryKey]*runmodel.Run {
	ret := make(map[workspaceRunInventoryKey]*runmodel.Run, len(items))
	for _, item := range items {
		if item != nil && item.WorkspaceID != "" && item.ID != "" {
			ret[workspaceRunInventoryKey{workspaceID: item.WorkspaceID, runID: item.ID}] = item
		}
	}
	return ret
}

// recoverPendingWorkspaceActivations closes the Run-create -> activation CAS
// crash cut before downstream startup inventory is visible. A failed owner
// reducer or repository write aborts startup; it is never swallowed.
func (m *Biz) recoverPendingWorkspaceActivations() error {
	if m == nil || m.runs == nil {
		return common.ErrInvalidArgument
	}
	m.workspaceReplacementMu.Lock()
	defer m.workspaceReplacementMu.Unlock()
	m.workspaceExecutionMu.Lock()
	defer m.workspaceExecutionMu.Unlock()

	facts, err := m.runs.ListInventory(context.Background(), "")
	if err != nil {
		return err
	}
	// Check uniqueness across all current lifecycle facts before loading or
	// mutating the selected incomplete activation transactions.
	currentFacts := map[common.WorkspaceID]common.RunID{}
	for _, v := range facts {
		if !runStateIsTerminal(v.State) {
			if old := currentFacts[v.WorkspaceID]; old != "" && old != v.ID {
				return fmt.Errorf("%w: multiple current Runs", common.ErrConflict)
			}
			currentFacts[v.WorkspaceID] = v.ID
		}
	}
	items := make([]*runmodel.Run, 0)
	loaded := map[workspaceRunInventoryKey]bool{}
	for _, v := range facts {
		if v.State != common.RunStatePending {
			continue
		}
		ids := []common.RunID{v.ID}
		if v.Lineage.PredecessorRunID != "" {
			ids = append(ids, v.Lineage.PredecessorRunID)
		}
		for _, id := range ids {
			key := workspaceRunInventoryKey{workspaceID: v.WorkspaceID, runID: id}
			if loaded[key] {
				continue
			}
			item, err := m.runs.GetByWorkspaceID(context.Background(), v.WorkspaceID, id)
			if err != nil {
				return err
			}
			items = append(items, item)
			loaded[key] = true
		}
	}

	inventory := runInventoryByWorkspaceAndID(items)
	// Validate the complete owner inventory before the first CAS. Startup must
	// not partially activate one Workspace and only then discover corrupt
	// activation lineage in another.
	currentByWorkspace := make(map[common.WorkspaceID]common.RunID)
	plan := make([]*runmodel.Run, 0)
	for _, item := range items {
		if item == nil {
			continue
		}
		if !runStateIsTerminal(item.State) {
			if currentRunID := currentByWorkspace[item.WorkspaceID]; currentRunID != "" && currentRunID != item.ID {
				return fmt.Errorf("%w: Workspace %s has more than one non-terminal Run", common.ErrConflict, item.WorkspaceID)
			}
			currentByWorkspace[item.WorkspaceID] = item.ID
		}
		if item.State != common.RunStatePending {
			continue
		}
		if strings.TrimSpace(item.ActivationRequestID) == "" {
			return fmt.Errorf("%w: pending Workspace activation lacks request identity", common.ErrConflict)
		}
		if err := validatePendingWorkspaceActivation(item); err != nil {
			return err
		}
		predecessor, err := validatePendingReplacementSuccessor(item, inventory)
		if err != nil {
			return err
		}
		if predecessor != nil {
			// Start remounts the predecessor's persisted replacement lease.
			// Leave the child pending until that private reducer seals lineage.
			continue
		}
		plan = append(plan, item)
	}
	for _, item := range plan {
		ctx, err := common.BindRuntimeWorkspaceContext(context.Background(), item.WorkspaceID)
		if err != nil {
			return err
		}
		if _, err := m.applyRunActivation(ctx, activateRunFact{
			WorkspaceID: item.WorkspaceID, RunID: item.ID,
			CausationID: "workspace-execution/startup-recovery/" + strings.TrimSpace(item.ActivationRequestID),
		}); err != nil {
			return fmt.Errorf("recover pending Workspace activation %s/%s: %w", item.WorkspaceID, item.ID, err)
		}
	}
	return nil
}

const (
	replacementRecoveryInitialBackoff       = 100 * time.Millisecond
	replacementRecoveryMaxBackoff           = 5 * time.Second
	replacementRecoveryActiveDrivePollDelay = 5 * time.Second
)

func replacementRecoveryTaskKey(workspaceID common.WorkspaceID, runID common.RunID) string {
	return string(workspaceID) + "\x00" + string(runID)
}

func replacementRecoveryRetryDueAt(failedAttempts uint64) string {
	backoff := replacementRecoveryInitialBackoff
	for step := uint64(1); step < failedAttempts && backoff < replacementRecoveryMaxBackoff; step++ {
		backoff *= 2
		if backoff > replacementRecoveryMaxBackoff {
			backoff = replacementRecoveryMaxBackoff
		}
	}
	return time.Now().UTC().Add(backoff).Format(time.RFC3339Nano)
}

// scheduleReplacementRecovery mounts one process-local wakeup for the exact
// persisted Run-owned generation. The map is not authority: duplicate tasks
// still have to claim the same lease through the private reducer.
func (m *Biz) scheduleReplacementRecovery(workspaceID common.WorkspaceID, predecessorRunID common.RunID) {
	if m == nil || workspaceID == "" || predecessorRunID == "" {
		return
	}
	lifecycleCtx, lifecycleEpoch, runs, leave, ok := m.beginReplacementRecoveryLifecycle()
	if !ok {
		return
	}
	defer leave()
	background := m.BackgroundRoutine()
	if background == nil {
		return
	}
	ctx := common.ContextWithRuntimeWorkspaceID(context.Background(), workspaceID)
	item, err := runs.GetByWorkspaceID(ctx, workspaceID, predecessorRunID)
	if err != nil || item == nil || item.ReplacementIntent == nil || !item.ReplacementIntent.ValidFor(item) {
		return
	}
	lease := item.ReplacementIntent.Recovery
	if lease.State != runmodel.ReplacementRecoveryScheduled {
		return
	}
	key := replacementRecoveryTaskKey(workspaceID, predecessorRunID)
	m.replacementRecoveryMu.Lock()
	if m.replacementRecoveryEpoch != lifecycleEpoch || m.replacementRecoveryTasks == nil || lifecycleCtx.Err() != nil {
		m.replacementRecoveryMu.Unlock()
		return
	}
	if generation, mounted := m.replacementRecoveryTasks[key]; mounted && generation >= lease.Generation {
		m.replacementRecoveryMu.Unlock()
		return
	}
	m.replacementRecoveryTasks[key] = lease.Generation
	m.replacementRecoveryMu.Unlock()

	// 提交前登记，而不是 callback 开始时登记。排队或等待 timer 的任务
	// 即使 context 已取消，仍是实际已接受的工作。
	taskLeave, admissionErr := m.enterOwnerCommand(false)
	if admissionErr != nil {
		m.clearReplacementRecoveryWakeup(lifecycleEpoch, key, lease.Generation)
		return
	}
	err = background.AsyncTaskContext(lifecycleCtx, &replacementRecoveryTask{run: func() {
		defer taskLeave()
		clearOnReturn := true
		defer func() {
			if clearOnReturn {
				m.clearReplacementRecoveryWakeup(lifecycleEpoch, key, lease.Generation)
			}
		}()
		if due, parseErr := time.Parse(time.RFC3339Nano, lease.DueAt); parseErr == nil {
			if wait := time.Until(due); wait > 0 {
				timer := time.NewTimer(wait)
				defer timer.Stop()
				select {
				case <-lifecycleCtx.Done():
					return
				case <-timer.C:
				}
			}
		}
		if !m.beginReplacementRecoveryGeneration(lifecycleCtx, lifecycleEpoch, key, lease.Generation) {
			return
		}
		_ = m.driveReplacementRecoveryGeneration(workspaceID, predecessorRunID, lease.Generation)
		m.clearReplacementRecoveryWakeup(lifecycleEpoch, key, lease.Generation)
		clearOnReturn = false
		m.scheduleReplacementRecovery(workspaceID, predecessorRunID)
	}})
	if err != nil {
		// 检查式 task API 拒绝准入后不会执行 callback。
		taskLeave()
		m.clearReplacementRecoveryWakeup(lifecycleEpoch, key, lease.Generation)
	}
}

type replacementRecoveryTask struct{ run func() }

func (t *replacementRecoveryTask) Run() { t.run() }

// beginReplacementRecoveryLifecycle 在读取依赖前登记调度主体。
// Lifecycle Enter/BeginShutdown 共用线性化点；不存在 WaitGroup Add/Wait
// 竞争，也不能把 cancel 当成完成。
func (m *Biz) beginReplacementRecoveryLifecycle() (context.Context, uint64, repository.RunRepository, func(), bool) {
	leave, err := m.enterOwnerCommand(false)
	if err != nil {
		return nil, 0, nil, nil, false
	}
	m.replacementRecoveryMu.Lock()
	defer m.replacementRecoveryMu.Unlock()
	if m.replacementRecoveryCtx == nil || m.replacementRecoveryTasks == nil || m.replacementRecoveryCtx.Err() != nil {
		leave()
		return nil, 0, nil, nil, false
	}
	return m.replacementRecoveryCtx, m.replacementRecoveryEpoch, m.runs, leave, true
}

func (m *Biz) beginReplacementRecoveryGeneration(lifecycleCtx context.Context, lifecycleEpoch uint64, key string, generation uint64) bool {
	if m == nil || lifecycleCtx == nil || generation == 0 {
		return false
	}
	m.replacementRecoveryMu.Lock()
	defer m.replacementRecoveryMu.Unlock()
	if lifecycleCtx.Err() != nil || m.replacementRecoveryCtx == nil || m.replacementRecoveryEpoch != lifecycleEpoch || m.replacementRecoveryTasks == nil || m.replacementRecoveryTasks[key] != generation {
		return false
	}
	return true
}

func (m *Biz) clearReplacementRecoveryWakeup(lifecycleEpoch uint64, key string, generation uint64) {
	if m == nil {
		return
	}
	m.replacementRecoveryMu.Lock()
	defer m.replacementRecoveryMu.Unlock()
	if m.replacementRecoveryEpoch != lifecycleEpoch || m.replacementRecoveryTasks == nil {
		return
	}
	if current, ok := m.replacementRecoveryTasks[key]; ok && current == generation {
		delete(m.replacementRecoveryTasks, key)
	}
}

func (m *Biz) driveReplacementRecoveryGeneration(workspaceID common.WorkspaceID, predecessorRunID common.RunID, generation uint64) error {
	intent, drive, err := m.claimReplacementRecovery(workspaceID, predecessorRunID, generation)
	if err != nil || !drive {
		return err
	}
	ctx := common.ContextWithRuntimeWorkspaceID(context.Background(), workspaceID)
	switch intent.Recovery.Stage {
	case runmodel.ReplacementRecoveryClarificationResolution:
		predecessor, loadErr := m.runs.GetByWorkspaceID(ctx, workspaceID, predecessorRunID)
		if loadErr == nil {
			loadErr = m.bindRuntimeClarificationReplacement(ctx, predecessor, generation)
		}
		err = loadErr
	case runmodel.ReplacementRecoveryAdministrativeTermination:
		err = m.deliverClaimedReplacementTermination(ctx, predecessorRunID, intent, generation)
	case runmodel.ReplacementRecoverySuccessorMaterialization:
		predecessor, loadErr := m.runs.GetByWorkspaceID(ctx, workspaceID, predecessorRunID)
		if loadErr == nil {
			_, loadErr = m.materializeReplacementAfterTerminalDelivery(ctx, predecessor, intent.TerminalDeliveryID, generation)
		}
		err = loadErr
	default:
		err = common.ErrConflict
	}
	if err != nil {
		_ = m.recordReplacementRecoveryFailure(workspaceID, predecessorRunID, intent, generation, err)
	}
	return err
}

// deliverReplacementTermination is retained as an owner-local focused-test
// entry. Production scheduling always uses the persisted recovery generation.
func (m *Biz) deliverReplacementTermination(workspaceID common.WorkspaceID, predecessorRunID common.RunID) error {
	runs, err := m.activeRunRepository()
	if err != nil {
		return err
	}
	ctx := common.ContextWithRuntimeWorkspaceID(context.Background(), workspaceID)
	item, err := runs.GetByWorkspaceID(ctx, workspaceID, predecessorRunID)
	if err != nil || item.ReplacementIntent == nil {
		return err
	}
	return m.driveReplacementRecoveryGeneration(workspaceID, predecessorRunID, item.ReplacementIntent.Recovery.Generation)
}

func (m *Biz) deliverClaimedReplacementTermination(ctx context.Context, predecessorRunID common.RunID, intent runmodel.ReplacementIntent, generation uint64) error {
	workspaceID := intent.WorkspaceID
	ctx = common.ContextWithRuntimeWorkspaceID(ctx, workspaceID)
	event := magicevent.NewEventWithContext(orchestratorevents.TopicOrchestratorRequestRuntimeTermination, ModuleID, orchestratorevents.CommandDestination, magicevent.NewHeader(), ctx, orchestratorevents.RequestRuntimeTerminationCommand{
		WorkspaceID: workspaceID, RunID: predecessorRunID, Kind: intent.Kind,
		RequestedBy: ModuleID, Reason: intent.Reason,
		ReplacementRequestID: intent.RequestID, ReplacementIntentHash: runmodel.StableReplacementIntentHash(intent), RecoveryGeneration: generation,
	})
	event.BindLaneKey(workorchevents.EventHubLaneKeyFor(orchestratorevents.Contracts(), event.ID(), eventcontract.LaneScope{SubjectType: "run", SubjectID: string(predecessorRunID), WorkspaceID: string(workspaceID), RunID: string(predecessorRunID)}))
	response := m.SendEvent(event)
	if response == nil {
		return fmt.Errorf("%w: Runtime termination returned no result", common.ErrConflict)
	}
	if responseErr := response.Error(); responseErr != nil {
		return responseErr
	}
	data, resultErr := response.Get()
	if resultErr != nil {
		return resultErr
	}
	ack, ok := data.(orchestratorevents.RequestRuntimeTerminationResult)
	if ok && ack.DeliveryDeferredToActiveDrive && !ack.WorkspaceReleased &&
		strings.TrimSpace(ack.TerminalDeliveryID) != "" && ack.StateRevision > 0 {
		return m.deferReplacementTermination(workspaceID, predecessorRunID, intent.RequestID, generation)
	}
	if !ok || !ack.WorkspaceReleased || strings.TrimSpace(ack.TerminalDeliveryID) == "" || ack.StateRevision == 0 {
		return fmt.Errorf("%w: invalid Runtime termination acknowledgement", common.ErrConflict)
	}
	return m.acknowledgeReplacementTermination(workspaceID, predecessorRunID, intent.RequestID, generation, ack)
}

func (m *Biz) claimReplacementRecovery(workspaceID common.WorkspaceID, predecessorRunID common.RunID, generation uint64) (runmodel.ReplacementIntent, bool, error) {
	runs, err := m.activeRunRepository()
	if err != nil {
		return runmodel.ReplacementIntent{}, false, err
	}
	ctx := common.ContextWithRuntimeWorkspaceID(context.Background(), workspaceID)
	current, err := runs.GetByWorkspaceID(ctx, workspaceID, predecessorRunID)
	if err != nil {
		return runmodel.ReplacementIntent{}, false, err
	}
	if current == nil || current.ReplacementIntent == nil || !current.ReplacementIntent.ValidFor(current) {
		return runmodel.ReplacementIntent{}, false, common.ErrConflict
	}
	requestID := current.ReplacementIntent.RequestID
	observedAt := time.Now().UTC().Format(time.RFC3339Nano)
	transition, err := m.submitReplacementInternalEvent(ctx, runs, replacementInternalEvent{
		Kind: replacementInternalEventRecoveryClaimed, WorkspaceID: workspaceID, RunID: predecessorRunID,
		OccurredAt:      observedAt,
		RecoveryClaimed: &replacementRecoveryClaimedFact{RequestID: requestID, Generation: generation, ClaimedAt: observedAt},
	})
	if err != nil {
		return runmodel.ReplacementIntent{}, false, err
	}
	if transition.Intent == nil {
		return runmodel.ReplacementIntent{}, false, nil
	}
	return runmodel.CloneReplacementIntent(*transition.Intent), transition.Drive, nil
}

func (m *Biz) deferReplacementTermination(workspaceID common.WorkspaceID, predecessorRunID common.RunID, requestID string, generation uint64) error {
	runs, err := m.activeRunRepository()
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	nextDueAt := now.Add(replacementRecoveryActiveDrivePollDelay).Format(time.RFC3339Nano)
	_, err = m.submitReplacementInternalEvent(context.Background(), runs, replacementInternalEvent{
		Kind: replacementInternalEventTerminationDeferred, WorkspaceID: workspaceID, RunID: predecessorRunID,
		OccurredAt: now.Format(time.RFC3339Nano),
		TerminationDeferred: &replacementTerminationDeferredFact{
			RequestID: requestID, Generation: generation, NextDueAt: nextDueAt,
		},
	})
	return err
}

func (m *Biz) acknowledgeReplacementTermination(workspaceID common.WorkspaceID, predecessorRunID common.RunID, requestID string, generation uint64, ack orchestratorevents.RequestRuntimeTerminationResult) error {
	runs, err := m.activeRunRepository()
	if err != nil {
		return err
	}
	acknowledgedAt := time.Now().UTC().Format(time.RFC3339Nano)
	_, err = m.submitReplacementInternalEvent(context.Background(), runs, replacementInternalEvent{
		Kind: replacementInternalEventTerminationAcknowledged, WorkspaceID: workspaceID, RunID: predecessorRunID,
		OccurredAt: acknowledgedAt,
		TerminationAcknowledged: &replacementTerminationAcknowledgedFact{
			RequestID: requestID, Generation: generation, Acknowledgement: ack, NextDueAt: acknowledgedAt,
		},
	})
	return err
}

func (m *Biz) recordReplacementRecoveryFailure(workspaceID common.WorkspaceID, predecessorRunID common.RunID, intent runmodel.ReplacementIntent, generation uint64, cause error) error {
	if cause == nil {
		return nil
	}
	runs, err := m.activeRunRepository()
	if err != nil {
		return err
	}
	failedAt := time.Now().UTC().Format(time.RFC3339Nano)
	_, err = m.submitReplacementInternalEvent(context.Background(), runs, replacementInternalEvent{
		Kind: replacementInternalEventRecoveryFailed, WorkspaceID: workspaceID, RunID: predecessorRunID,
		OccurredAt: failedAt,
		RecoveryFailed: &replacementRecoveryFailedFact{
			RequestID: intent.RequestID, Generation: generation, Stage: intent.Recovery.Stage,
			FailedAt: failedAt, RetryDueAt: replacementRecoveryRetryDueAt(intent.Recovery.Attempt + 1), Error: cause.Error(),
		},
	})
	return err
}

func (m *Biz) activeRunRepository() (repository.RunRepository, error) {
	m.commandMu.RLock()
	defer m.commandMu.RUnlock()
	if m.stopping || m.runs == nil || m.EventHub() == nil {
		return nil, common.ErrConflict
	}
	return m.runs, nil
}

func (m *Biz) materializeReplacementAfterTerminalDelivery(ctx context.Context, predecessor *runmodel.Run, terminalDeliveryID string, generations ...uint64) (*runmodel.Run, error) {
	created, recallRun, err := m.materializeReplacementAfterTerminalDeliveryLocked(ctx, predecessor, terminalDeliveryID, generations...)
	if recallRun != nil {
		m.publishCreatedRunActivationMemoryRecall(ctx, recallRun)
	}
	return created, err
}

func (m *Biz) materializeReplacementAfterTerminalDeliveryLocked(ctx context.Context, predecessor *runmodel.Run, terminalDeliveryID string, generations ...uint64) (*runmodel.Run, *runmodel.Run, error) {
	m.workspaceReplacementMu.Lock()
	defer m.workspaceReplacementMu.Unlock()
	created, authoritative, intent, generation, done, err := m.prepareAndCreateReplacementSuccessorLocked(ctx, predecessor, terminalDeliveryID, generations...)
	if err != nil || done {
		return created, nil, err
	}
	if _, err := m.submitReplacementInternalEvent(ctx, m.runs, replacementInternalEvent{
		Kind: replacementInternalEventSuccessorMaterialized, WorkspaceID: authoritative.WorkspaceID, RunID: authoritative.ID,
		OccurredAt: time.Now().UTC().Format(time.RFC3339Nano),
		SuccessorMaterialized: &replacementSuccessorMaterializedFact{
			RequestID: intent.RequestID, Generation: generation, SuccessorRunID: created.ID, TerminalDeliveryID: terminalDeliveryID,
		},
	}); err != nil {
		return nil, created, fmt.Errorf("record replacement successor materialization: %w", err)
	}
	if err := m.activateReplacementSuccessorLocked(ctx, created, intent.RequestID); err != nil {
		return nil, created, fmt.Errorf("activate replacement successor: %w", err)
	}
	if _, err := m.submitReplacementInternalEvent(ctx, m.runs, replacementInternalEvent{
		Kind: replacementInternalEventSuccessorActivated, WorkspaceID: authoritative.WorkspaceID, RunID: authoritative.ID,
		OccurredAt: time.Now().UTC().Format(time.RFC3339Nano),
		SuccessorActivated: &replacementSuccessorActivatedFact{
			RequestID: intent.RequestID, Generation: generation, SuccessorRunID: created.ID,
			TerminalDeliveryID: terminalDeliveryID, AcknowledgedAt: time.Now().UTC().Format(time.RFC3339Nano),
		},
	}); err != nil {
		return nil, created, fmt.Errorf("record replacement successor activation: %w", err)
	}
	return created, created, nil
}

func (m *Biz) prepareAndCreateReplacementSuccessorLocked(ctx context.Context, predecessor *runmodel.Run, terminalDeliveryID string, generations ...uint64) (*runmodel.Run, *runmodel.Run, runmodel.ReplacementIntent, uint64, bool, error) {
	m.workspaceExecutionMu.Lock()
	defer m.workspaceExecutionMu.Unlock()
	if predecessor == nil || strings.TrimSpace(terminalDeliveryID) == "" {
		return nil, nil, runmodel.ReplacementIntent{}, 0, false, common.ErrInvalidArgument
	}
	authoritative, err := m.runs.GetByWorkspaceID(ctx, predecessor.WorkspaceID, predecessor.ID)
	if err != nil {
		return nil, nil, runmodel.ReplacementIntent{}, 0, false, err
	}
	if authoritative.ReplacementIntent == nil || !runStateIsTerminal(authoritative.State) {
		return nil, nil, runmodel.ReplacementIntent{}, 0, false, common.ErrInvalidArgument
	}
	intent := *authoritative.ReplacementIntent
	if !intent.ValidFor(authoritative) {
		return nil, nil, runmodel.ReplacementIntent{}, 0, false, common.ErrConflict
	}
	if intent.State == runmodel.ReplacementIntentCompleted && intent.TerminalDeliveryID == terminalDeliveryID {
		existing, err := m.runs.GetByWorkspaceID(ctx, authoritative.WorkspaceID, intent.SuccessorRunID)
		return existing, authoritative, intent, 0, true, err
	}
	generation := intent.Recovery.Generation
	if len(generations) > 0 {
		generation = generations[0]
	}
	if generation == 0 || intent.Recovery.Stage != runmodel.ReplacementRecoverySuccessorMaterialization || intent.Recovery.State != runmodel.ReplacementRecoveryRunning || intent.Recovery.Generation != generation {
		return nil, nil, runmodel.ReplacementIntent{}, 0, false, common.ErrConflict
	}
	created, err := m.createWorkspaceExecutionReplacementLocked(ctx, intent, authoritative.ID)
	if err != nil {
		return nil, nil, runmodel.ReplacementIntent{}, 0, false, fmt.Errorf("create replacement successor: %w", err)
	}
	return created, authoritative, intent, generation, false, nil
}

func (m *Biz) activateReplacementSuccessorLocked(ctx context.Context, created *runmodel.Run, requestID string) error {
	m.workspaceExecutionMu.Lock()
	defer m.workspaceExecutionMu.Unlock()
	return m.activateWorkspaceExecutionReplacement(ctx, created, requestID)
}

func (m *Biz) recoverPendingWorkspaceExecutionSuccessors() {
	if m == nil {
		return
	}
	leave, admissionErr := m.enterOwnerCommand(false)
	if admissionErr != nil {
		return
	}
	defer leave()
	runs := m.runs

	facts, err := runs.ListInventory(context.Background(), "")
	if err != nil {
		return
	}
	for _, fact := range facts {
		// Retain the create-once audit handoff using its exact bounded source,
		// without loading a historical Bootstrap or opaque Runtime graph.
		m.publishRuntimeActivationMemoryRecall(context.Background(), runtimeActivationMemoryRecall{RunID: fact.ID, WorkspaceID: fact.WorkspaceID, Selection: fact.ActivationMemorySelection}, fact.CreatedAt)
		if fact.ReplacementState == "" || fact.ReplacementState == runmodel.ReplacementIntentCompleted || fact.ReplacementState == runmodel.ReplacementIntentClarificationResolutionRejected {
			continue
		}
		item, err := runs.GetByWorkspaceID(context.Background(), fact.WorkspaceID, fact.ID)
		if err != nil {
			continue
		}

		if item.ReplacementIntent == nil || !item.ReplacementIntent.ValidFor(item) {
			continue
		}
		if canPromoteTerminalPredecessorReplacement(item) {
			now := time.Now().UTC().Format(time.RFC3339Nano)
			_, _ = m.submitReplacementInternalEvent(context.Background(), runs, replacementInternalEvent{
				Kind: replacementInternalEventTerminalPredecessorObserved, WorkspaceID: item.WorkspaceID, RunID: item.ID,
				OccurredAt: now,
				TerminalPredecessor: &replacementTerminalPredecessorFact{
					RequestID: item.ReplacementIntent.RequestID, NextDueAt: now,
				},
			})
			if refreshed, refreshErr := runs.GetByWorkspaceID(context.Background(), item.WorkspaceID, item.ID); refreshErr == nil && refreshed != nil && refreshed.ReplacementIntent != nil {
				item = refreshed
			}
		}
		lease := item.ReplacementIntent.Recovery
		if lease.State == runmodel.ReplacementRecoveryRunning {
			now := time.Now().UTC().Format(time.RFC3339Nano)
			_, _ = m.submitReplacementInternalEvent(context.Background(), runs, replacementInternalEvent{
				Kind: replacementInternalEventRecoveryRecovered, WorkspaceID: item.WorkspaceID, RunID: item.ID,
				OccurredAt: now,
				RecoveryRecovered: &replacementRecoveryRecoveredFact{
					RequestID: item.ReplacementIntent.RequestID, Generation: lease.Generation,
					RecoveredAt: now, RetryDueAt: now,
				},
			})
		}
		m.scheduleReplacementRecovery(item.WorkspaceID, item.ID)
	}
}

func canPromoteTerminalPredecessorReplacement(item *runmodel.Run) bool {
	if item == nil || item.ReplacementIntent == nil || !runStateIsTerminal(item.State) ||
		item.TerminalDelivery == nil || item.TerminalResultID == "" ||
		item.RuntimeState == nil || item.RuntimeState.StateRevision == 0 {
		return false
	}
	intent := item.ReplacementIntent
	return (intent.State == runmodel.ReplacementIntentPending ||
		intent.State == runmodel.ReplacementIntentClarificationResolutionBound) &&
		intent.Recovery.Stage == runmodel.ReplacementRecoveryAdministrativeTermination
}

func isRuntimeDefinitionClarificationTicket(ticketID common.TicketID) bool {
	return strings.HasPrefix(strings.TrimSpace(string(ticketID)), "runtime-definition-clarification:")
}

func (m *Biz) bindRuntimeClarificationReplacement(ctx context.Context, predecessor *runmodel.Run, generations ...uint64) error {
	if predecessor == nil || predecessor.ReplacementIntent == nil {
		return common.ErrInvalidArgument
	}
	intent := *predecessor.ReplacementIntent
	if len(generations) == 0 {
		return m.driveReplacementRecoveryGeneration(predecessor.WorkspaceID, predecessor.ID, intent.Recovery.Generation)
	}
	generation := generations[0]
	if intent.State != runmodel.ReplacementIntentPendingClarificationResolution {
		if intent.State == runmodel.ReplacementIntentClarificationResolutionBound || intent.State == runmodel.ReplacementIntentCompleted {
			return nil
		}
		return common.ErrConflict
	}
	if intent.Recovery.State != runmodel.ReplacementRecoveryRunning || intent.Recovery.Stage != runmodel.ReplacementRecoveryClarificationResolution || intent.Recovery.Generation != generation {
		return common.ErrConflict
	}
	cmd := governanceevents.ResolveRuntimeDefinitionClarificationByReplacementCommand{
		TicketID: intent.ClarificationTicketID, WorkspaceID: intent.WorkspaceID, PredecessorRunID: predecessor.ID,
		ReplacementIntentID: intent.ReplacementIntentID, PredecessorDefinitionRevision: predecessor.DefinitionRevision,
		PredecessorStartupInputHash: intent.PredecessorStartupInputHash, SuccessorDefinitionRevision: intent.DefinitionRevision,
		SuccessorStartupInputHash: intent.SuccessorStartupInputHash, ReplacementIntentHash: intent.ReplacementIntentHash,
	}
	if err := cmd.Validate(); err != nil {
		return err
	}
	event := magicevent.NewEventWithContext(governanceevents.TopicResolveRuntimeDefinitionClarificationByReplacement, ModuleID, governanceevents.CommandDestination, magicevent.NewHeader(), ctx, cmd)
	event.BindLaneKey(workorchevents.EventHubLaneKeyFor(governanceevents.Contracts(), event.ID(), eventcontract.LaneScope{SubjectType: "ticket", SubjectID: string(cmd.TicketID), WorkspaceID: string(cmd.WorkspaceID), RunID: string(cmd.PredecessorRunID)}))
	response := m.SendEvent(event)
	if response == nil {
		return common.ErrConflict
	}
	if responseErr := response.Error(); responseErr != nil {
		if responseErr.Cause != nil {
			return responseErr.Cause
		}
		return responseErr
	}
	data, err := response.Get()
	if err != nil {
		return err
	}
	result, ok := data.(governanceevents.ResolveRuntimeDefinitionClarificationByReplacementResult)
	if !ok || result.ValidateFor(cmd) != nil {
		return common.ErrConflict
	}
	if result.ConflictKind == governanceevents.RuntimeDefinitionClarificationNoConflict {
		observedAt := time.Now().UTC().Format(time.RFC3339Nano)
		_, err := m.submitReplacementInternalEvent(ctx, m.runs, replacementInternalEvent{
			Kind: replacementInternalEventClarificationResolutionObserved, WorkspaceID: predecessor.WorkspaceID, RunID: predecessor.ID,
			OccurredAt: observedAt,
			ClarificationResolution: &replacementClarificationResolutionFact{
				RequestID: intent.RequestID, Generation: generation, ResolutionID: result.ResolutionID, ResolutionBindingHash: result.ResolutionBindingHash,
				ConflictKind: result.ConflictKind, NextDueAt: observedAt,
			},
		})
		return err
	}
	observedAt := time.Now().UTC().Format(time.RFC3339Nano)
	if _, err := m.submitReplacementInternalEvent(ctx, m.runs, replacementInternalEvent{
		Kind: replacementInternalEventClarificationResolutionObserved, WorkspaceID: predecessor.WorkspaceID, RunID: predecessor.ID,
		OccurredAt: observedAt,
		ClarificationResolution: &replacementClarificationResolutionFact{
			RequestID: intent.RequestID, Generation: generation, ResolutionBindingHash: result.ResolutionBindingHash, ConflictKind: result.ConflictKind,
			CurrentReplacementIntentID: result.CurrentReplacementIntentID, CurrentReplacementIntentHash: result.CurrentReplacementIntentHash,
			NextDueAt: observedAt,
		},
	}); err != nil {
		return err
	}
	return nil
}
