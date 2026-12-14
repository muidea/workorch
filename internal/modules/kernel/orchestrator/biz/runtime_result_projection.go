package orchestrator

// Runtime 终态交付由 Biz 编排，材料仅由共享纯 compiler 生成。

import (
	"context"
	"errors"
	"fmt"

	magicevent "github.com/muidea/magicCommon/event"
	resultevents "github.com/muidea/workorch/internal/modules/blocks/result/pkg/events"
	runevents "github.com/muidea/workorch/internal/modules/blocks/run/pkg/events"
	runtime "github.com/muidea/workorch/internal/modules/kernel/orchestrator/biz/runtime"
	orchestratorevents "github.com/muidea/workorch/internal/modules/kernel/orchestrator/pkg/events"
	workspaceevents "github.com/muidea/workorch/internal/modules/kernel/workspace/pkg/events"
	"github.com/muidea/workorch/internal/pkg/common"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

// deliverRuntimeTerminal 是唯一 SM-4 终态交付入口，先持久化不可变材料，再按 Result→Workspace→Run 投递。
func (m *Biz) deliverRuntimeTerminal(ctx context.Context, aggregate runtime.RuntimeAggregate) error {
	_, err := m.deliverRuntimeTerminalWithAggregate(ctx, aggregate)
	return err
}

func (m *Biz) deliverRuntimeTerminalWithAggregate(ctx context.Context, aggregate runtime.RuntimeAggregate) (latest runtime.RuntimeAggregate, deliveryErr error) {
	boundary := "terminal_input"
	latest = aggregate
	defer func() {
		if deliveryErr == nil {
			return
		}
		deliveryErr = runtimeDeliveryBoundaryError(deliveryErr, string(ModuleID), boundary, latest)
		m.archiveRuntimeTerminalDeliveryFailure(ctx, latest, deliveryErr)
	}()
	if m == nil || m.runtimeController == nil || (aggregate.Decision.Terminal == nil && aggregate.Termination == nil) {
		return latest, common.ErrInvalidArgument
	}
	// Input is the formal owner read/transition result. New terminal material
	// still enters the private seal event and its original source/CAS gates;
	// delivery must not adjudicate the complete historical aggregate again.
	boundary = "terminal_snapshot_observation"
	proofs, err := m.observeRuntimeTerminalSnapshotProofs(ctx, aggregate)
	if err != nil {
		return latest, err
	}
	boundary = "terminal_material_seal"
	sealed, err := m.submitRuntimeInternalEvent(ctx, runtime.RuntimeInternalEvent{
		Kind:     runtime.RuntimeInternalEventTerminalMaterialSealRequired,
		Scope:    runtime.RuntimeInternalEventScope{WorkspaceID: aggregate.Facts.WorkspaceID, RunID: aggregate.Facts.RunID},
		Delivery: &runtime.RuntimeInternalDeliveryPayload{TerminalSnapshotProofs: proofs},
	})
	if err != nil {
		return latest, err
	}
	aggregate = sealed.Aggregate
	latest = aggregate
	if aggregate.TerminalMaterialSeal == nil {
		return latest, fmt.Errorf("%w: terminal delivery has no original material seal", common.ErrConflict)
	}
	boundary = "terminal_request_validation"
	request, err := terminalDeliveryRequest(aggregate)
	if err != nil {
		return latest, err
	}
	if err := request.Validate(); err != nil {
		return latest, err
	}
	if !deliveryAcknowledged(aggregate, request.TerminalDeliveryID, runtimecontract.RuntimeDeliveryOwnerResult) {
		material := resultMaterialFromTerminalSeal(*aggregate.TerminalMaterialSeal)
		updated, err := m.deliverRuntimeResultWithAggregate(ctx, request, material)
		if err != nil {
			return latest, err
		}
		aggregate = updated
		latest = aggregate
	}
	if !deliveryAcknowledged(aggregate, request.TerminalDeliveryID, runtimecontract.RuntimeDeliveryOwnerWorkspace) {
		updated, err := m.deliverRuntimeWorkspaceWithAggregate(ctx, request)
		if err != nil {
			return latest, err
		}
		aggregate = updated
		latest = aggregate
	}
	if !deliveryAcknowledged(aggregate, request.TerminalDeliveryID, runtimecontract.RuntimeDeliveryOwnerRun) {
		boundary = "result_ack_identity_read"
		resultID, found := terminalDeliveryResultIDFromAggregate(aggregate, request.TerminalDeliveryID)
		if !found {
			resultID, found = m.persistedTerminalDeliveryResultID(ctx, aggregate, request.TerminalDeliveryID)
		}
		if !found {
			return latest, fmt.Errorf("%w: terminal Run delivery has no persisted Result-owner identity", common.ErrConflict)
		}
		updated, err := m.deliverRuntimeRunWithAggregate(ctx, request, resultID)
		if err != nil {
			return latest, err
		}
		aggregate = updated
		latest = aggregate
	}
	return aggregate, nil
}

func terminalDeliveryResultIDFromAggregate(aggregate runtime.RuntimeAggregate, deliveryID string) (common.ResultID, bool) {
	for _, acknowledgement := range aggregate.DeliveryAcknowledgements {
		if acknowledgement.TerminalDeliveryID == deliveryID && acknowledgement.Owner == runtimecontract.RuntimeDeliveryOwnerResult && acknowledgement.ResultID != "" {
			return acknowledgement.ResultID, true
		}
	}
	return "", false
}

func deliveryAcknowledged(aggregate runtime.RuntimeAggregate, deliveryID string, owner runtimecontract.RuntimeDeliveryOwner) bool {
	for _, acknowledgement := range aggregate.DeliveryAcknowledgements {
		if acknowledgement.TerminalDeliveryID == deliveryID && acknowledgement.Owner == owner {
			return true
		}
	}
	return false
}

func runtimeTerminalDeliveryFullyAcknowledged(aggregate runtime.RuntimeAggregate) bool {
	return runtime.TerminalDeliveryFullyAcknowledged(aggregate)
}

func (m *Biz) persistedTerminalDeliveryResultID(ctx context.Context, aggregate runtime.RuntimeAggregate, deliveryID string) (common.ResultID, bool) {
	if m == nil || m.runtimeController == nil {
		return "", false
	}
	loaded, err := m.runtimeController.Load(ctx, aggregate.Facts.WorkspaceID, aggregate.Facts.RunID)
	if err != nil {
		return "", false
	}
	return terminalDeliveryResultIDFromAggregate(loaded, deliveryID)
}

func resultMaterialFromTerminalSeal(seal runtimecontract.RuntimeTerminalMaterialSeal) resultevents.ResultMaterial {
	return resultevents.ResultMaterialFromRuntimeTerminalMaterial(seal.Material)
}

func terminalDeliveryRequest(aggregate runtime.RuntimeAggregate) (orchestratorevents.RuntimeTerminalDeliveryRequestData, error) {
	if aggregate.TerminalMaterialSeal != nil {
		return orchestratorevents.RuntimeTerminalDeliveryRequestData{
			RuntimeTerminalDeliveryIdentity: aggregate.TerminalMaterialSeal.Identity,
			SourceOwner:                     ModuleID, CausationID: "terminal-delivery/" + aggregate.TerminalMaterialSeal.Identity.TerminalDeliveryID,
			StateRevision: aggregate.TerminalMaterialSeal.GenerationStateRevision,
		}, nil
	}
	outcome, terminal, err := runtime.DeriveTerminalOutcome(aggregate.Decision, aggregate.Termination)
	if err != nil {
		return orchestratorevents.RuntimeTerminalDeliveryRequestData{}, err
	}
	if !terminal {
		return orchestratorevents.RuntimeTerminalDeliveryRequestData{}, fmt.Errorf("%w: runtime terminal delivery requires a sealed terminal", common.ErrConflict)
	}
	deliveryID := runtimecontract.StableTerminalDeliveryID(aggregate.Facts.WorkspaceID, aggregate.Facts.RunID, aggregate.Decision.AuthoritySnapshot.ID, outcome)
	return orchestratorevents.RuntimeTerminalDeliveryRequestData{
		RuntimeTerminalDeliveryIdentity: runtimecontract.RuntimeTerminalDeliveryIdentity{
			WorkspaceID: aggregate.Facts.WorkspaceID, RunID: aggregate.Facts.RunID,
			AuthoritySnapshotID: aggregate.Decision.AuthoritySnapshot.ID, DefinitionRevision: aggregate.Facts.DefinitionRevision,
			EvidenceRevision: aggregate.Facts.EvidenceRevision, DispatchID: aggregate.Decision.AuthoritySnapshot.ID,
			Outcome: outcome, TerminalDeliveryID: deliveryID,
		}, SourceOwner: ModuleID,
		CausationID: "terminal-delivery/" + deliveryID, StateRevision: aggregate.StateRevision,
	}, nil
}

func (m *Biz) deliverRuntimeResult(ctx context.Context, request orchestratorevents.RuntimeTerminalDeliveryRequestData, material resultevents.ResultMaterial) error {
	_, err := m.deliverRuntimeResultWithAggregate(ctx, request, material)
	return err
}

func (m *Biz) deliverRuntimeResultWithAggregate(ctx context.Context, request orchestratorevents.RuntimeTerminalDeliveryRequestData, material resultevents.ResultMaterial) (updated runtime.RuntimeAggregate, deliveryErr error) {
	boundary := "owner_command"
	defer func() {
		deliveryErr = runtimeDeliveryRequestBoundaryError(deliveryErr, runtimecontract.RuntimeDeliveryOwnerResult, boundary, request)
	}()
	if m == nil || m.EventHub() == nil {
		return runtime.RuntimeAggregate{}, common.ErrInvalidArgument
	}
	command := resultevents.RuntimeTerminalDeliveryFact{
		RuntimeTerminalDeliveryFact: runtimecontract.RuntimeTerminalDeliveryFact{RuntimeTerminalDeliveryIdentity: request.Identity(), SourceOwner: ModuleID, CausationID: request.CausationID},
		Material:                    material,
	}
	event := magicevent.NewEventWithContext(resultevents.TopicResultFactTerminalDelivery, ModuleID, resultevents.CommandDestination, magicevent.NewHeader(), ctx, command)
	bindOwnerCommandLane(event, resultevents.Contracts(), resultevents.TopicResultFactTerminalDelivery, "terminal-delivery", request.TerminalDeliveryID, request.WorkspaceID, request.RunID)
	response := m.EventHub().Send(event)
	if response == nil || response.Error() != nil {
		if response != nil {
			return runtime.RuntimeAggregate{}, response.Error()
		}
		return runtime.RuntimeAggregate{}, common.ErrInvalidArgument
	}
	boundary = "owner_response_decode"
	data, resultErr := response.Get()
	if resultErr != nil {
		return runtime.RuntimeAggregate{}, resultErr
	}
	ownerResult, ok := data.(resultevents.ResultLifecycleCommandResult)
	if !ok {
		return runtime.RuntimeAggregate{}, common.ErrInvalidArgument
	}
	boundary = "acknowledgement_persist"
	return m.recordRuntimeDeliveryAcknowledgementWithAggregate(ctx, ownerResult.DeliveryAck)
}

func (m *Biz) deliverRuntimeWorkspaceWithAggregate(ctx context.Context, request orchestratorevents.RuntimeTerminalDeliveryRequestData) (updated runtime.RuntimeAggregate, deliveryErr error) {
	boundary := "owner_command"
	defer func() {
		deliveryErr = runtimeDeliveryRequestBoundaryError(deliveryErr, runtimecontract.RuntimeDeliveryOwnerWorkspace, boundary, request)
	}()
	command := workspaceevents.RuntimeTerminalDeliveryFact{RuntimeTerminalDeliveryFact: runtimecontract.RuntimeTerminalDeliveryFact{RuntimeTerminalDeliveryIdentity: request.Identity(), SourceOwner: ModuleID, CausationID: request.CausationID}}
	event := magicevent.NewEventWithContext(workspaceevents.TopicWorkspaceFactTerminalDelivery, ModuleID, workspaceevents.CommandDestination, magicevent.NewHeader(), ctx, command)
	bindOwnerCommandLane(event, workspaceevents.Contracts(), workspaceevents.TopicWorkspaceFactTerminalDelivery, "workspace", string(request.WorkspaceID), request.WorkspaceID, request.RunID)
	response := m.EventHub().Send(event)
	if response == nil || response.Error() != nil {
		if response != nil {
			return runtime.RuntimeAggregate{}, response.Error()
		}
		return runtime.RuntimeAggregate{}, common.ErrInvalidArgument
	}
	boundary = "owner_response_decode"
	data, resultErr := response.Get()
	if resultErr != nil {
		return runtime.RuntimeAggregate{}, resultErr
	}
	ownerResult, ok := data.(workspaceevents.WorkspaceLifecycleCommandResult)
	if !ok {
		return runtime.RuntimeAggregate{}, common.ErrInvalidArgument
	}
	boundary = "acknowledgement_persist"
	return m.recordRuntimeDeliveryAcknowledgementWithAggregate(ctx, ownerResult.DeliveryAck)
}

func (m *Biz) deliverRuntimeRunWithAggregate(ctx context.Context, request orchestratorevents.RuntimeTerminalDeliveryRequestData, resultID common.ResultID) (updated runtime.RuntimeAggregate, deliveryErr error) {
	boundary := "owner_command"
	var ownerResponseError error
	defer func() {
		deliveryErr = runtimeDeliveryRequestBoundaryError(deliveryErr, runtimecontract.RuntimeDeliveryOwnerRun, boundary, request)
		var detail *runtimeDeliveryBoundaryFailure
		if errors.As(deliveryErr, &detail) && ownerResponseError != nil {
			detail.responseError = ownerResponseError
		}
	}()
	command := runevents.RuntimeTerminalDeliveryFact{
		RuntimeTerminalDeliveryFact: runtimecontract.RuntimeTerminalDeliveryFact{RuntimeTerminalDeliveryIdentity: request.Identity(), SourceOwner: ModuleID, CausationID: request.CausationID},
		ResultID:                    resultID,
	}
	event := magicevent.NewEventWithContext(runevents.TopicRunFactTerminalDelivery, ModuleID, runevents.CommandDestination, magicevent.NewHeader(), ctx, command)
	bindOwnerCommandLane(event, runevents.Contracts(), runevents.TopicRunFactTerminalDelivery, "run", string(request.RunID), request.WorkspaceID, request.RunID)
	response := m.EventHub().Send(event)
	if response != nil && response.Error() == nil {
		boundary = "owner_response_decode"
	} else if response != nil {
		ownerResponseError = response.Error()
	}
	ownerResult, err := runLifecycleCommandResponse(response, runevents.TopicRunFactTerminalDelivery)
	if err != nil {
		return runtime.RuntimeAggregate{}, err
	}
	boundary = "acknowledgement_persist"
	return m.recordRuntimeDeliveryAcknowledgementWithAggregate(ctx, ownerResult.DeliveryAck)
}

// recordRuntimeDeliveryAcknowledgement 只消费三个 owner 的同步真实回执，不开放公共伪造入口。
func (m *Biz) recordRuntimeDeliveryAcknowledgement(ctx context.Context, acknowledgement *runtimecontract.RuntimeDeliveryAcknowledgement) error {
	_, err := m.recordRuntimeDeliveryAcknowledgementWithAggregate(ctx, acknowledgement)
	return err
}

func (m *Biz) recordRuntimeDeliveryAcknowledgementWithAggregate(ctx context.Context, acknowledgement *runtimecontract.RuntimeDeliveryAcknowledgement) (runtime.RuntimeAggregate, error) {
	if acknowledgement == nil || m == nil || m.runtimeController == nil {
		return runtime.RuntimeAggregate{}, common.ErrInvalidArgument
	}
	transition, err := m.submitRuntimeInternalEvent(ctx, runtime.RuntimeInternalEvent{
		Kind:     runtime.RuntimeInternalEventTerminalDeliveryAcknowledged,
		Scope:    runtime.RuntimeInternalEventScope{WorkspaceID: acknowledgement.WorkspaceID, RunID: acknowledgement.RunID},
		Delivery: &runtime.RuntimeInternalDeliveryPayload{DeliveryAcknowledgement: acknowledgement},
	})
	return transition.Aggregate, err
}

// runtimeResultMaterialFromAggregate 保留既有调用者的 outcome 反证，再委托唯一 compiler。
func runtimeResultMaterialFromAggregate(aggregate runtime.RuntimeAggregate, outcome runtimecontract.TerminalOutcome) (resultevents.ResultMaterial, error) {
	derived, terminal, err := runtime.DeriveTerminalOutcome(aggregate.Decision, aggregate.Termination)
	if err != nil {
		return resultevents.ResultMaterial{}, err
	}
	if !terminal || derived != outcome.Normalized() {
		return resultevents.ResultMaterial{}, fmt.Errorf("%w: result material terminal outcome does not match aggregate", common.ErrConflict)
	}
	material, err := runtime.DeriveRuntimeTerminalResultMaterial(aggregate)
	if err != nil {
		return resultevents.ResultMaterial{}, err
	}
	return resultevents.ResultMaterialFromRuntimeTerminalMaterial(material), nil
}

func runtimeRequirementOutcomes(aggregate runtime.RuntimeAggregate, ownerSet runtimecontract.RuntimeOwnerRevisionSet) []runtimecontract.RuntimeRequirementOutcome {
	return runtime.DeriveRuntimeTerminalRequirementOutcomes(aggregate, ownerSet)
}
