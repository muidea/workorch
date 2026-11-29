package biz

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"slices"
	"strings"

	magicevent "github.com/muidea/magicCommon/event"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/specifications"
	llmevents "github.com/muidea/workorch/internal/modules/blocks/llm/pkg/events"
	shellcommon "github.com/muidea/workorch/internal/modules/blocks/shell/pkg/common"
	shellevents "github.com/muidea/workorch/internal/modules/blocks/shell/pkg/events"
	workspaceevents "github.com/muidea/workorch/internal/modules/kernel/workspace/pkg/events"
	workspace "github.com/muidea/workorch/internal/modules/kernel/workspace/pkg/models"
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/eventcontract"
	workorchevents "github.com/muidea/workorch/internal/pkg/events"
	"github.com/muidea/workorch/internal/pkg/workorchmanagementcontract"
)

// CompileAuthoringSpecification returns a candidate for user confirmation, not
// an admitted Definition. Each proposal and critic has its own durable permit.
func (b *Biz) CompileAuthoringSpecification(ctx context.Context, id common.WorkspaceID) (workspace.GoalSpecification, error) {
	return b.compileAuthoringSpecification(ctx, id, "")
}

func (b *Biz) compileAuthoringSpecification(ctx context.Context, id common.WorkspaceID, inputHash string) (workspace.GoalSpecification, error) {
	return b.compileAuthoringSpecificationBound(ctx, id, inputHash, nil)
}

func (b *Biz) compileAuthoringSpecificationBound(ctx context.Context, id common.WorkspaceID, inputHash string, expected *workorchmanagementcontract.DefinitionAuthoringCompile) (workspace.GoalSpecification, error) {
	ctx, release, err := b.authoringTasks.accept(ctx)
	if err != nil {
		return workspace.GoalSpecification{}, err
	}
	defer release()
	// Continue the exact derivation transaction. Selecting a newer declaration
	// here would detach the mapping/reviews from their already accepted source.
	view, err := b.QueryDefinitionAuthoring(ctx, workspaceevents.QueryDefinitionAuthoringCommand{WorkspaceID: id, InputHash: inputHash})
	if err != nil {
		return workspace.GoalSpecification{}, err
	}
	if view.Record == nil {
		return workspace.GoalSpecification{}, common.ErrConflict
	}
	if expected != nil && (view.Record.InputHash != expected.ExpectedInputHash || !view.CurrentTemplateAvailable) {
		return workspace.GoalSpecification{}, common.ErrConflict
	}
	record, err := view.Record.Model()
	if err != nil {
		return workspace.GoalSpecification{}, err
	}
	var derivation *workspace.DefinitionDerivationRequest
	for n := range record.DerivationRequests {
		request := &record.DerivationRequests[n]
		if request.Input.InputHash() == record.InputHash && workspace.WorkspaceTemplateSnapshotHash(&request.Template) == record.TemplateSnapshotHash && request.Proposal != nil {
			derivation = request
		}
	}
	if derivation == nil {
		return workspace.GoalSpecification{}, fmt.Errorf("%w: derived acceptance must be persisted before specification", common.ErrConflict)
	}

	for {
		current, err := b.QueryDefinitionAuthoring(ctx, workspaceevents.QueryDefinitionAuthoringCommand{WorkspaceID: id, InputHash: record.InputHash})
		if err != nil || current.Record == nil {
			if err == nil {
				err = common.ErrConflict
			}
			return workspace.GoalSpecification{}, err
		}
		record, err = current.Record.Model()
		if err != nil {
			return workspace.GoalSpecification{}, err
		}
		reviewed, complete, err := compiledAuthoringSpecification(record, *derivation)
		if err != nil {
			return reviewed, err
		}
		latest := record.LatestSpecificationRequest(derivation.PermitID)
		request := workspace.DefinitionAuthoringSpecificationRequest{RequestID: workspace.SpecificationRequestID(derivation.PermitID, "", "", ""), DerivationPermitID: derivation.PermitID, Phase: workspace.DefinitionSpecificationProposal}
		if complete {
			if latest.PreviousProposalHash != "" {
				return reviewed, nil
			}
			feedback, feedbackErr := record.SpecificationFeedback(derivation.PermitID, reviewed.ContentHash())
			if feedbackErr != nil {
				return reviewed, nil
			}
			request.PreviousProposalHash, request.FeedbackHash = feedback.PreviousProposalHash, feedback.ContentHash()
			request.RequestID = workspace.SpecificationRequestID(derivation.PermitID, "", "", request.FeedbackHash)
		} else if latest != nil {
			request.PreviousProposalHash = latest.PreviousProposalHash
			request.FeedbackHash = latest.FeedbackHash
			request.RequestID = workspace.SpecificationRequestID(derivation.PermitID, "", "", latest.FeedbackHash)
		}
		outcome, err := b.prepareAuthoringSpecification(ctx, id, record, request, *derivation, nil)
		if err != nil {
			return workspace.GoalSpecification{}, err
		}
		proposal := outcome.Proposal.Clone()
		for _, kind := range specifications.ReviewKinds() {
			reviewID := workspace.SpecificationRequestID(derivation.PermitID, kind, proposal.ContentHash(), "")
			q := workspace.DefinitionAuthoringSpecificationRequest{RequestID: reviewID, DerivationPermitID: derivation.PermitID, Phase: workspace.DefinitionSpecificationCritic, ReviewKind: kind, ProposalHash: proposal.ContentHash()}
			settled, err := b.prepareAuthoringSpecification(ctx, id, record, q, *derivation, &proposal)
			if err != nil {
				return workspace.GoalSpecification{}, err
			}
			proposal.Reviews = append(proposal.Reviews, *settled.Review)
		}
		// Only persisted owner feedback can authorize a corrective successor.
	}
}

func compiledAuthoringSpecification(record workspace.DefinitionAuthoringRecord, derivation workspace.DefinitionDerivationRequest) (workspace.GoalSpecification, bool, error) {
	if err := record.ValidateView(); err != nil {
		return workspace.GoalSpecification{}, false, err
	}
	// 任意已 reserve 未决槽位优先于已知失败和准备观察，
	// 不能因此授权另一次 provider 调用。
	for _, request := range record.SpecificationRequests {
		if request.DerivationPermitID == derivation.PermitID && request.FailureCode == "" && request.Proposal == nil && request.Review == nil {
			return workspace.GoalSpecification{}, true, fmt.Errorf("%w: authoring specification outcome unresolved", common.ErrConflict)
		}
	}
	proposal, propFailed, propUnresolved, propRetryable, propErr := record.SettledProposalState(derivation.PermitID)
	if propErr != nil {
		return workspace.GoalSpecification{}, true, fmt.Errorf("%w: %v", common.ErrConflict, propErr)
	}
	if propUnresolved {
		return workspace.GoalSpecification{}, true, fmt.Errorf("%w: authoring specification outcome unresolved", common.ErrConflict)
	}
	if propFailed != nil {
		if propRetryable {
			return workspace.GoalSpecification{}, false, nil
		}
		return workspace.GoalSpecification{}, true, fmt.Errorf("%w: authoring specification %s failed (%s)", common.ErrConflict, propFailed.Phase, propFailed.FailureCode)
	}
	if proposal == nil {
		return workspace.GoalSpecification{}, false, nil
	}
	// Incomplete generations resume only against the same proposal hash.
	proposalHash := proposal.ContentHash()
	for _, kind := range specifications.ReviewKinds() {
		matched, failed, unresolved, retryable, reviewErr := record.SettledCriticReview(derivation.PermitID, proposalHash, kind)
		if reviewErr != nil || unresolved {
			return workspace.GoalSpecification{}, true, fmt.Errorf("%w: authoring critic %s is unresolved or inconsistent", common.ErrConflict, kind)
		}
		if failed != nil {
			if retryable {
				return workspace.GoalSpecification{}, false, nil
			}
			return workspace.GoalSpecification{}, true, fmt.Errorf("%w: authoring specification %s failed (%s)", common.ErrConflict, failed.Phase, failed.FailureCode)
		}
		if matched == nil {
			return workspace.GoalSpecification{}, false, nil
		}
		proposal.Reviews = append(proposal.Reviews, *matched)
	}
	if err := workspace.ValidateAuthoringSpecification(derivation.Input, &derivation.Template, *derivation.Proposal, derivation.Resources, *proposal); err != nil {
		return workspace.GoalSpecification{}, true, err
	}
	return *proposal, true, nil
}

func (b *Biz) activeDefinitionProviderConfiguration(ctx context.Context) (llmevents.GetActiveConfigurationResult, error) {
	if b == nil || b.EventHub() == nil || ctx == nil {
		return llmevents.GetActiveConfigurationResult{}, common.ErrInvalidArgument
	}
	if err := ctx.Err(); err != nil {
		return llmevents.GetActiveConfigurationResult{}, err
	}
	ev := magicevent.NewEventWithContext(llmevents.TopicLLMCommandGetActiveConfiguration, ModuleID, llmevents.CommandDestination, magicevent.NewHeader(), ctx, llmevents.GetActiveConfigurationCommand{})
	result := b.SendEvent(ev)
	if result == nil {
		return llmevents.GetActiveConfigurationResult{}, common.ErrConflict
	}
	if err := result.Error(); err != nil {
		return llmevents.GetActiveConfigurationResult{}, err
	}
	value, err := result.Get()
	if err != nil {
		return llmevents.GetActiveConfigurationResult{}, err
	}
	configuration, ok := value.(llmevents.GetActiveConfigurationResult)
	if !ok || configuration.ConfigurationRevision == "" || configuration.DefaultChat.Validate() != nil {
		return llmevents.GetActiveConfigurationResult{}, common.ErrConflict
	}
	return configuration, nil
}

func definitionProviderBindingHash(configuration llmevents.GetActiveConfigurationResult) string {
	h := sha256.New()
	for _, field := range []string{configuration.ConfigurationRevision, configuration.DefaultChat.ProviderID, configuration.DefaultChat.ModelID} {
		_, _ = fmt.Fprintf(h, "%08x%s", len(field), field)
	}
	return hex.EncodeToString(h.Sum(nil))
}

func authoringShellValidationAdapterRefs(template workspace.WorkspaceTemplate) []string {
	var refs []string
	for _, policy := range template.EvidencePolicies {
		ref, ok := policy.String("recipeAdapterRef")
		if !ok {
			continue
		}
		trimmed := strings.TrimSpace(ref)
		if strings.HasPrefix(trimmed, "shell/") {
			refs = append(refs, trimmed)
		}
	}
	slices.Sort(refs)
	return slices.Compact(refs)
}

func (b *Biz) observeAuthoringCapabilityEnvironments(ctx context.Context, workspaceID common.WorkspaceID, template workspace.WorkspaceTemplate) ([]specifications.AuthoringCapabilityEnvironment, error) {
	adapterRefs := authoringShellValidationAdapterRefs(template)
	if len(adapterRefs) == 0 {
		return nil, nil
	}
	if b == nil || b.EventHub() == nil || ctx == nil {
		return nil, common.ErrInvalidArgument
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	cmd := shellevents.QueryValidationExecutionEnvironmentCommand{
		WorkspaceID: workspaceID,
		AdapterRefs: adapterRefs,
	}
	ev := magicevent.NewEventWithContext(shellevents.TopicQueryValidationExecutionEnvironment, ModuleID, shellcommon.ModuleID, magicevent.NewHeader(), ctx, cmd)
	ev.BindLaneKey(workorchevents.EventHubLaneKeyFor(shellevents.Contracts(), shellevents.TopicQueryValidationExecutionEnvironment, eventcontract.LaneScope{WorkspaceID: string(workspaceID)}))
	result := b.SendEvent(ev)
	if result == nil {
		return nil, common.ErrConflict
	}
	if err := result.Error(); err != nil {
		return nil, err
	}
	value, err := result.Get()
	if err != nil {
		return nil, err
	}
	res, ok := value.(shellevents.QueryValidationExecutionEnvironmentResult)
	if !ok {
		return nil, common.ErrConflict
	}
	if err := res.ValidateFor(cmd); err != nil {
		return nil, err
	}
	defaultEnv := res.ExecutionEnvironment
	boundaries := make([]specifications.AuthoringValidationAdapterBoundary, 0, len(res.AdapterBoundaries))
	for _, boundary := range res.AdapterBoundaries {
		envCopy := boundary.ExecutionEnvironment
		boundaries = append(boundaries, specifications.AuthoringValidationAdapterBoundary{
			AdapterRef:               boundary.AdapterRef,
			ExecutionEnvironment:     &envCopy,
			StageIDs:                 slices.Clone(boundary.StageIDs),
			RequiresBehaviorCoverage: boundary.RequiresBehaviorCoverage,
			DefaultTimeoutMillis:     boundary.DefaultTimeoutMillis,
			MaxTimeoutMillis:         boundary.MaxTimeoutMillis,
		})
	}
	return []specifications.AuthoringCapabilityEnvironment{{
		OwnerModuleID:      res.OwnerModuleID,
		DefaultEnvironment: &defaultEnv,
		AdapterBoundaries:  boundaries,
	}}, nil
}

// prepareAuthoringSpecification 先重放 current ledger，再读取可变配置或渲染。
// 每个新 review 都重新观察 owner revision，包括前序 permit/completion 推进。
func (b *Biz) prepareAuthoringSpecification(ctx context.Context, id common.WorkspaceID, expected workspace.DefinitionAuthoringRecord, request workspace.DefinitionAuthoringSpecificationRequest, derivation workspace.DefinitionDerivationRequest, proposal *workspace.GoalSpecification) (workspace.DefinitionAuthoringSpecificationRequest, error) {
	baseRequestID := request.RequestID
	for {
		view, err := b.QueryDefinitionAuthoring(ctx, workspaceevents.QueryDefinitionAuthoringCommand{WorkspaceID: id, InputHash: expected.InputHash})
		if err != nil {
			return request, err
		}
		if view.Record == nil || view.Record.InputHash != expected.InputHash || view.Record.TemplateSnapshotHash != expected.TemplateSnapshotHash {
			return request, common.ErrConflict
		}
		record, err := view.Record.Model()
		if err != nil {
			return request, err
		}
		if _, _, replayErr := compiledAuthoringSpecification(record, derivation); replayErr != nil {
			return request, replayErr
		}
		slot := record.SpecificationSlotRequests(request.DerivationPermitID, request.Phase, request.ReviewKind, request.ProposalHash, request.PreviousProposalHash, request.FeedbackHash)
		retryOrdinal := 0
		if len(slot) > 0 {
			last := slot[len(slot)-1]
			if last.Proposal != nil || last.Review != nil || (last.FailureCode == "" && last.Proposal == nil && last.Review == nil) {
				return authoringSpecificationOutcome(last)
			}
			var retryable bool
			retryOrdinal, retryable = record.CanRetrySpecificationSlot(slot)
			if !retryable {
				return authoringSpecificationOutcome(last)
			}
		}
		attemptReq := request.Clone()
		attemptReq.RequestID = workspace.AuthoringRetryRequestID(baseRequestID, retryOrdinal)
		for _, entry := range slot {
			if entry.RequestID == attemptReq.RequestID {
				return authoringSpecificationOutcome(entry)
			}
		}
		if !view.CurrentTemplateAvailable {
			return attemptReq, common.ErrConflict
		}
		stage := workspace.DefinitionAuthoringPreparationProposal
		if attemptReq.Phase == workspace.DefinitionSpecificationCritic {
			stage = workspace.DefinitionAuthoringPreparationReview
		}
		identity := authoringPreparationIdentity(view, stage, attemptReq.RequestID)
		identity.DerivationPermitID, identity.ReviewKind, identity.ProposalHash = attemptReq.DerivationPermitID, attemptReq.ReviewKind, attemptReq.ProposalHash
		configuration, err := b.activeDefinitionProviderConfiguration(ctx)
		if err != nil {
			return attemptReq, b.captureAuthoringPreparationFailure(ctx, identity, "config", err)
		}
		bindingHash := definitionProviderBindingHash(configuration)
		identity.ProviderBindingHash = bindingHash
		if derivation.ProviderBindingHash != bindingHash {
			err := fmt.Errorf("%w: specification provider configuration changed after derivation", common.ErrConflict)
			return attemptReq, b.captureAuthoringPreparationFailure(ctx, identity, "config", err)
		}
		for _, previous := range record.SpecificationRequests {
			if previous.DerivationPermitID == derivation.PermitID && previous.ProviderBindingHash != bindingHash {
				err := fmt.Errorf("%w: specification provider configuration changed between persisted stages", common.ErrConflict)
				return attemptReq, b.captureAuthoringPreparationFailure(ctx, identity, "config", err)
			}
		}
		attemptReq.ProviderBindingHash = bindingHash
		attemptReq.WireContractRef = derivation.WireContractRef
		phase := "proposal"
		if attemptReq.ReviewKind != "" {
			phase = attemptReq.ReviewKind
		}
		attemptReq.WireContractHash = workspace.AuthoringWireHash(attemptReq.WireContractRef, phase)
		capabilityEnvs, err := b.observeAuthoringCapabilityEnvironments(ctx, id, derivation.Template)
		if err != nil {
			return attemptReq, b.captureAuthoringPreparationFailure(ctx, identity, "render", err)
		}
		var command llmevents.CompleteProviderCommand
		if proposal == nil {
			if attemptReq.PreviousProposalHash == "" {
				command, err = specifications.AuthoringProposalCommand(derivation, configuration.DefaultChat, capabilityEnvs...)
			} else {
				feedback, feedbackErr := record.SpecificationFeedback(derivation.PermitID, attemptReq.PreviousProposalHash)
				prevProposal := record.CompletedSpecificationProposal(derivation.PermitID, attemptReq.PreviousProposalHash)
				if feedbackErr != nil || feedback.ContentHash() != attemptReq.FeedbackHash || prevProposal == nil {
					return attemptReq, common.ErrConflict
				}
				command, err = specifications.AuthoringRevisionCommand(derivation, *prevProposal, feedback, configuration.DefaultChat, capabilityEnvs...)
			}
		} else {
			unreviewed := proposal.Clone()
			unreviewed.Reviews = nil
			command, err = specifications.AuthoringReviewCommand(derivation, unreviewed, attemptReq.ReviewKind, configuration.DefaultChat, capabilityEnvs...)
		}
		if err != nil {
			return attemptReq, b.captureAuthoringPreparationFailure(ctx, identity, "render", err)
		}
		command.ExpectedConfigurationRevision = configuration.ConfigurationRevision
		settled, callErr := b.completeAuthoringSpecification(ctx, id, expected.InputHash, attemptReq, command, derivation, proposal, identity)
		if callErr == nil {
			return settled, nil
		}
		if settled.IsRetryableProviderTransientFailure() && retryOrdinal < workspace.AuthoringProviderTransientRetryLimit && ctx.Err() == nil {
			if waitErr := b.waitAuthoringTransientRetry(ctx, retryOrdinal+1); waitErr != nil {
				return settled, waitErr
			}
			continue
		}
		return settled, callErr
	}
}

func (b *Biz) completeAuthoringSpecification(ctx context.Context, id common.WorkspaceID, inputHash string, request workspace.DefinitionAuthoringSpecificationRequest, command llmevents.CompleteProviderCommand, derivation workspace.DefinitionDerivationRequest, proposal *workspace.GoalSpecification, identity workspace.DefinitionAuthoringPreparationDiagnostic) (workspace.DefinitionAuthoringSpecificationRequest, error) {
	if err := ctx.Err(); err != nil {
		return request, err
	}
	reserve := workspaceevents.ReserveAuthoringSpecificationCommand{PreviousProposalHash: request.PreviousProposalHash, FeedbackHash: request.FeedbackHash, WireContractRef: request.WireContractRef, WireContractHash: request.WireContractHash, WorkspaceID: id, InputHash: inputHash, RequestID: request.RequestID, DerivationPermitID: request.DerivationPermitID, ReviewKind: request.ReviewKind, ProposalHash: request.ProposalHash, ProviderBindingHash: request.ProviderBindingHash}
	ev := magicevent.NewEventWithContext(workspaceevents.TopicWorkspaceAuthoringSpecificationReserve, ModuleID, workspaceevents.CommandDestination, magicevent.NewHeader(), ctx, reserve)
	ev.BindLaneKey(workorchevents.EventHubLaneKeyFor(workspaceevents.Contracts(), workspaceevents.TopicWorkspaceAuthoringSpecificationReserve, eventcontract.LaneScope{WorkspaceID: string(id)}))
	result := b.SendEvent(ev)
	if result == nil {
		return request, common.ErrConflict
	}
	if err := result.Error(); err != nil {
		return request, b.captureAuthoringBudgetRefusal(ctx, identity, err)
	}
	value, err := result.Get()
	if err != nil {
		return request, err
	}
	reserved, ok := value.(workspaceevents.AuthoringSpecificationRequestResult)
	if !ok || reserved.ValidateReserve(reserve) != nil {
		return request, common.ErrConflict
	}
	if reserved.FreshPermitID == "" {
		return authoringSpecificationOutcome(reserved.Request)
	}
	response, deliveryErr := b.completeAuthoringDocument(ctx, reserved.FreshPermitID, command)
	if deliveryErr != nil {
		return request, deliveryErr
	}
	settlement, cancelSettlement := authoringSettlementContext(ctx)
	defer cancelSettlement()
	ctx = context.WithValue(settlement, authoringSettlementKey{}, settlement)
	completion := workspaceevents.CompleteAuthoringSpecificationCommand{WorkspaceID: id, PermitID: reserved.FreshPermitID}
	completion.Diagnostic = authoringProviderDiagnostic(response)
	var payload []byte
	if completion.Diagnostic == nil {
		var payloadErr error
		payload, payloadErr = authoringCompletePayload(response)
		if payloadErr != nil {
			cancelSettlement()
			return request, payloadErr
		}
	}
	if completion.Diagnostic != nil {
		completion.FailureCode = "provider_failed"
	} else if request.Phase == workspace.DefinitionSpecificationProposal {
		parsed, parseErr := workspace.DecodeAuthoringMappingFor(derivation, payload)
		if parseErr != nil {
			completion.FailureCode = "invalid_proposal"
			diagnostic := authoringParserDiagnostic(parseErr, payload, response)
			completion.Diagnostic = &diagnostic
		} else {
			completion.Mapping = &parsed
			completion.SuccessAudit = &workspace.DefinitionAuthoringSuccessByteAudit{Document: authoringProviderObservation(response.ObservedDocument), Wire: authoringProviderObservation(response.Wire)}
		}
	} else {
		parsed, parseErr := specifications.ParseAuthoringReview(payload, request.ReviewKind, *proposal, derivation)
		if parseErr != nil {
			completion.FailureCode = "invalid_review"
			diagnostic := authoringParserDiagnostic(parseErr, payload, response)
			completion.Diagnostic = &diagnostic
		} else {
			completion.Review = &parsed

			completion.SuccessAudit = &workspace.DefinitionAuthoringSuccessByteAudit{Document: authoringProviderObservation(response.ObservedDocument), Wire: authoringProviderObservation(response.Wire)}

		}
	}
	completed, settlementErr := b.settleAuthoringSpecification(ctx, completion)
	if settlementErr != nil {
		return request, settlementErr
	}
	return authoringSpecificationOutcome(completed.Request)
}

func authoringSpecificationOutcome(request workspace.DefinitionAuthoringSpecificationRequest) (workspace.DefinitionAuthoringSpecificationRequest, error) {
	if err := request.ValidateView(); err != nil {
		return request, err
	}
	if request.FailureCode != "" {
		return request, fmt.Errorf("%w: authoring specification failed (%s)", common.ErrConflict, request.FailureCode)
	}
	if request.Proposal != nil || request.Review != nil {
		return request.Clone(), nil
	}
	return request, fmt.Errorf("%w: authoring specification outcome unresolved; refusing repeated provider call", common.ErrConflict)
}
