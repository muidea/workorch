package orchestrator

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	llmevents "github.com/muidea/workorch/internal/modules/blocks/llm/pkg/events"
	"github.com/muidea/workorch/internal/modules/kernel/orchestrator/biz/internal/requestcontent"
	"github.com/muidea/workorch/internal/modules/kernel/orchestrator/biz/internal/semanticplan"
	runtime "github.com/muidea/workorch/internal/modules/kernel/orchestrator/biz/runtime"
	"github.com/muidea/workorch/internal/pkg/common"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

// driveRuntimeSemanticPlanning is the SM-4 recovery dispatcher for the
// persisted SM-2/SM-3 semantic sub-ledger. It never mutates the aggregate
// directly: every phase change is submitted through the Orchestrator-private
// internal-event dispatcher.
func (m *Biz) driveRuntimeSemanticPlanning(ctx context.Context, aggregate runtime.RuntimeAggregate) (runtime.RuntimeAggregate, error) {
	ledger := aggregate.SemanticPlanning
	switch ledger.Phase {
	case runtimecontract.RuntimeSemanticPlanningRequired:
		return m.driveRuntimeSemanticRequired(ctx, aggregate)
	case runtimecontract.RuntimeSemanticPlanningOrderRequestOpen, runtimecontract.RuntimeSemanticPlanningRequestOpen, runtimecontract.RuntimeSemanticPlanningCorrectionRequired:
		return m.requestRuntimeSemanticPlanDocument(ctx, aggregate)
	case runtimecontract.RuntimeSemanticPlanningOrderAccepted:
		return m.driveRuntimeSemanticOrderAccepted(ctx, aggregate, ledger)
	case runtimecontract.RuntimeSemanticPlanningProofBatchRequestOpen:
		return m.requestRuntimeSemanticPlanDocument(ctx, aggregate)
	case runtimecontract.RuntimeSemanticPlanningProofBatchDocumentAccepted:
		updated, err := m.submitRuntimeInternalEvent(ctx, runtime.RuntimeInternalEvent{Kind: runtime.RuntimeInternalEventSemanticFeasibilityRequired, Scope: runtime.RuntimeInternalEventScope{WorkspaceID: aggregate.Facts.WorkspaceID, RunID: aggregate.Facts.RunID}, Authority: &runtime.RuntimeInternalAuthorityPayload{}})
		return updated.Aggregate, err
	case runtimecontract.RuntimeSemanticPlanningProofBatchFeasibilityComplete:
		return m.driveRuntimeSemanticFeasibilityComplete(ctx, aggregate, ledger)
	case runtimecontract.RuntimeSemanticPlanningFeasibilityRequired:
		return m.driveRuntimeSemanticFeasibilityRequired(ctx, aggregate, ledger)
	case runtimecontract.RuntimeSemanticPlanningSealed, runtimecontract.RuntimeSemanticPlanningFailed:
		return aggregate, nil
	default:
		return runtime.RuntimeAggregate{}, fmt.Errorf("unsupported runtime semantic planning phase %q", ledger.Phase)
	}
}

func (m *Biz) driveRuntimeSemanticRequired(ctx context.Context, aggregate runtime.RuntimeAggregate) (runtime.RuntimeAggregate, error) {
	if updated, handled, err := m.driveRuntimeImplementationWorkScope(ctx, aggregate); handled || err != nil {
		return updated, err
	}
	if retirement, found := runtime.NextRuntimeCWIBindingRetirementFact(aggregate); found {
		updated, err := m.submitRuntimeInternalEvent(ctx, runtime.RuntimeInternalEvent{
			Kind: runtime.RuntimeInternalEventCWIBindingRetired, Scope: runtime.RuntimeInternalEventScope{WorkspaceID: aggregate.Facts.WorkspaceID, RunID: aggregate.Facts.RunID}, Authority: &runtime.RuntimeInternalAuthorityPayload{CWIBindingRetirement: &retirement},
		})
		return updated.Aggregate, err
	}
	if gap, found := runtime.NextRuntimeSemanticCatalogScopeGap(aggregate); found {
		updated, err := m.submitRuntimeInternalEvent(ctx, runtime.RuntimeInternalEvent{
			Kind: runtime.RuntimeInternalEventSemanticCatalogScopeInvalidated, Scope: runtime.RuntimeInternalEventScope{WorkspaceID: aggregate.Facts.WorkspaceID, RunID: aggregate.Facts.RunID}, Authority: &runtime.RuntimeInternalAuthorityPayload{SemanticCatalogScopeGap: &gap},
		})
		return updated.Aggregate, err
	}
	if runtime.RuntimeSemanticPrerequisitesPendingForAggregate(aggregate) {
		return m.prepareRuntimeSemanticPrerequisites(ctx, aggregate)
	}
	if runtime.RuntimeImplementationWorkPurposePending(aggregate) && aggregate.ImplementationWork.ScopePreview == nil {
		if current, err := runtime.CurrentRuntimeImplementationWorkReservation(aggregate); err != nil {
			return runtime.RuntimeAggregate{}, err
		} else if current == nil {
			return m.failRuntimeSemanticContract(ctx, aggregate, "implementation_work_scope_missing", "implementation purpose requires complete current owner scope before a semantic generation", nil)
		}
	}
	if runtime.RuntimeImplementationWorkPurposePending(aggregate) {
		if err := runtimecontract.ValidateRuntimeImplementationWorkInputCatalogs(aggregate.Facts, aggregate.Definition.CapabilityContract); err != nil {
			return runtime.RuntimeAggregate{}, err
		}
	}
	if aggregate.Facts.Resources.ProviderCeiling == nil {
		return m.failRuntimeSemanticContract(ctx, aggregate, "semantic_provider_ceiling_missing", "semantic planning has no sealed provider ceiling prerequisite", nil)
	}
	manifest, err := runtime.CompileRuntimeSemanticManifest(aggregate)
	if err != nil {
		return m.failRuntimeSemanticContract(ctx, aggregate, "semantic_manifest_invalid", err.Error(), nil)
	}
	stablePrefixHash := runtimecontract.StableRuntimeCandidatePrefixHashWithExecutionContract(aggregate.Definition, aggregate.Facts.Activation.ExecutionContract)
	// This seals request intent, not a provider session. The shared semantic
	// request path must pass rendered preflight before creating that session.
	requestIdentityHash, identityErr := runtime.SemanticRequestIdentityHash(aggregate.SemanticPlanning)
	if identityErr != nil {
		return runtime.RuntimeAggregate{}, identityErr
	}
	logicalRequestID := runtimeSemanticLogicalRequestID(aggregate, stablePrefixHash, manifest.Hash, requestIdentityHash)
	started, err := m.submitRuntimeInternalEvent(ctx, runtime.RuntimeInternalEvent{
		Kind: runtime.RuntimeInternalEventSemanticPlanRequestStarted, Scope: runtime.RuntimeInternalEventScope{WorkspaceID: aggregate.Facts.WorkspaceID, RunID: aggregate.Facts.RunID}, Transaction: &runtime.RuntimeInternalTransactionPayload{SemanticManifest: &manifest, StablePrefixHash: stablePrefixHash, LogicalRequestID: logicalRequestID},
	})
	return started.Aggregate, err
}

func (m *Biz) driveRuntimeSemanticOrderAccepted(ctx context.Context, aggregate runtime.RuntimeAggregate, ledger runtimecontract.RuntimeSemanticPlanningLedger) (runtime.RuntimeAggregate, error) {
	if ledger.Phase != runtimecontract.RuntimeSemanticPlanningOrderAccepted || ledger.Manifest == nil || ledger.CoverageOrderDocument == nil {
		return runtime.RuntimeAggregate{}, fmt.Errorf("%w: semantic order-accepted drive requires complete generation identity", common.ErrConflict)
	}
	expectedGenerationID := runtimecontract.StableRuntimeSemanticGenerationID(ledger.Manifest.Hash, ledger.LogicalRequestID)
	expectedOrderHash := runtimecontract.StableRuntimeSemanticPlanDocumentHash(*ledger.CoverageOrderDocument)
	if expectedGenerationID == "" || expectedOrderHash == "" {
		return runtime.RuntimeAggregate{}, fmt.Errorf("%w: semantic order-accepted drive has incomplete immutable lineage", common.ErrConflict)
	}
	projected, err := m.submitRuntimeInternalEvent(ctx, runtime.RuntimeInternalEvent{
		Kind: runtime.RuntimeInternalEventEligibleFocusProjected, Scope: runtime.RuntimeInternalEventScope{WorkspaceID: aggregate.Facts.WorkspaceID, RunID: aggregate.Facts.RunID}, Authority: &runtime.RuntimeInternalAuthorityPayload{SemanticOrderManifestHash: ledger.Manifest.Hash, SemanticCoverageOrder: append([]common.CoverageWorkItemID(nil), ledger.CoverageOrderDocument.CoverageOrder...)},
	})
	if err != nil {
		return runtime.RuntimeAggregate{}, err
	}
	aggregate = projected.Aggregate
	ledger = aggregate.SemanticPlanning
	// EligibleFocusProjected is an owner-private SM-2 event and may retire the
	// generation when a normal Definition closure has changed, or transition an
	// inconclusive semantic_information_missing order into NeedGovernance while
	// intentionally retaining OrderAccepted as preimage. FailureInputReview and
	// target-grounding semantic re-drive can legitimately carry Failed while
	// still needing compileRuntimeSemanticPlanBatch, so only NeedGovernance
	// hands back to the outer SM-4 drive loop (runtime_drive.go:442).
	if ledger.Phase != runtimecontract.RuntimeSemanticPlanningOrderAccepted ||
		aggregate.Decision.State == runtimecontract.ConvergenceStateNeedGovernance {
		return aggregate, nil
	}
	if ledger.Manifest == nil || ledger.CoverageOrderDocument == nil ||
		runtimecontract.StableRuntimeSemanticGenerationID(ledger.Manifest.Hash, ledger.LogicalRequestID) != expectedGenerationID ||
		runtimecontract.StableRuntimeSemanticPlanDocumentHash(*ledger.CoverageOrderDocument) != expectedOrderHash {
		return runtime.RuntimeAggregate{}, fmt.Errorf("%w: semantic generation changed during eligible focus projection", common.ErrConflict)
	}
	// EligibleFocusProjected may advance the current CWI within an accepted
	// order and project a new focus-scoped TargetSelection prerequisite. That
	// owner fact is part of the authority transaction used to derive the next
	// proof batch's immutable RequestLogicalID, so it must settle before batch
	// compilation—not merely before the physical provider call.
	if runtime.RuntimeSemanticPrerequisitesPendingForAggregate(aggregate) {
		return m.prepareRuntimeSemanticPrerequisites(ctx, aggregate)
	}
	batchRequestKey := fmt.Sprintf("semantic-proof-batch-%d", ledger.NextBatchSequence)
	logicalRequestID := runtimeSemanticLogicalRequestID(aggregate, ledger.StablePrefixHash, ledger.Manifest.Hash, runtime.SemanticRequestIdentityHashForKey(ledger, batchRequestKey))
	return m.compileRuntimeSemanticPlanBatch(ctx, aggregate, logicalRequestID, runtime.RuntimeSemanticBatchMaxItemsForDrive(aggregate.Facts, *ledger.Manifest, *ledger.CoverageOrderDocument, ledger.PendingCoverageIDs))
}

func (m *Biz) driveRuntimeSemanticFeasibilityComplete(ctx context.Context, aggregate runtime.RuntimeAggregate, ledger runtimecontract.RuntimeSemanticPlanningLedger) (runtime.RuntimeAggregate, error) {
	if activeRuntimeSemanticBatch(ledger) == nil {
		return m.failRuntimeSemanticContract(ctx, aggregate, "semantic_batch_identity_missing", "completed semantic proof batch has no active batch identity", nil)
	}
	sealed, err := m.submitRuntimeInternalEvent(ctx, runtime.RuntimeInternalEvent{
		Kind: runtime.RuntimeInternalEventSemanticContractSealed, Scope: runtime.RuntimeInternalEventScope{WorkspaceID: aggregate.Facts.WorkspaceID, RunID: aggregate.Facts.RunID}, Authority: &runtime.RuntimeInternalAuthorityPayload{},
	})
	return sealed.Aggregate, err
}

func activeRuntimeSemanticBatch(ledger runtimecontract.RuntimeSemanticPlanningLedger) *runtimecontract.RuntimeSemanticPlanBatch {
	for idx := range ledger.Batches {
		if ledger.Batches[idx].BatchID == ledger.ActiveBatchID {
			value := ledger.Batches[idx].Clone()
			return &value
		}
	}
	return nil
}

func (m *Biz) driveRuntimeSemanticFeasibilityRequired(ctx context.Context, aggregate runtime.RuntimeAggregate, ledger runtimecontract.RuntimeSemanticPlanningLedger) (runtime.RuntimeAggregate, error) {
	if ledger.ActiveBatchID == "" && ledger.MergedDocument != nil {
		sealed, err := m.submitRuntimeInternalEvent(ctx, runtime.RuntimeInternalEvent{
			Kind: runtime.RuntimeInternalEventSemanticContractSealed, Scope: runtime.RuntimeInternalEventScope{WorkspaceID: aggregate.Facts.WorkspaceID, RunID: aggregate.Facts.RunID}, Authority: &runtime.RuntimeInternalAuthorityPayload{},
		})
		return sealed.Aggregate, err
	}
	return m.driveRuntimeSemanticFeasibility(ctx, aggregate)
}

func runtimeSemanticBatchDocument(values []runtimecontract.RuntimeSemanticPlanDocument, batchID string) (runtimecontract.RuntimeSemanticPlanDocument, bool) {
	return semanticplan.DocumentByBatchID(values, batchID)
}

func runtimeSemanticPrerequisitesPending(values []runtimecontract.RuntimePrerequisite) bool {
	return runtime.SemanticPlanningPrerequisitesPending(values)
}

func runtimeSemanticLogicalRequestID(aggregate runtime.RuntimeAggregate, stablePrefixHash, manifestHash, correctionHash string) string {
	return runtimecontract.StableRuntimeCandidateRequestSessionID(
		runtimecontract.RuntimeProviderDocumentSemanticPlan,
		aggregate.Facts.WorkspaceID,
		aggregate.Facts.RunID,
		aggregate.Decision.AuthorityTransaction(),
		stablePrefixHash,
		manifestHash,
		correctionHash,
	)
}

func (m *Biz) requestRuntimeSemanticPlanDocument(ctx context.Context, aggregate runtime.RuntimeAggregate) (runtime.RuntimeAggregate, error) {
	ledger := aggregate.SemanticPlanning
	if ledger.Manifest == nil || ledger.LogicalRequestID == "" || aggregate.Facts.Resources.ProviderCeiling == nil {
		return m.failRuntimeSemanticContract(ctx, aggregate, "semantic_request_context_invalid", "semantic request is missing manifest, request identity, or provider ceiling", nil)
	}
	manifest := ledger.Manifest.Clone()
	expected, expectedErr := runtime.SemanticExpectedDocument(aggregate)
	if expectedErr != nil {
		return m.failRuntimeSemanticContract(ctx, aggregate, "semantic_expected_document_invalid", expectedErr.Error(), nil)
	}
	if expected.PlanStep == runtimecontract.RuntimeSemanticPlanStepCoverageOrder && ledger.Attempt == 0 {
		_, singleton := runtimecontract.CompileRuntimeSingletonCoverageOrder(manifest)
		_, _, retained := runtimecontract.CompileRuntimeRetainedCoverageOrderWithCarryover(manifest, runtimecontract.CollectRuntimeSemanticPlanningHistory(ledger), aggregate.Facts.Coverage)
		if singleton || retained {
			if _, hasSession := runtimeCandidateRequestSession(aggregate, ledger.LogicalRequestID); !hasSession {
				result, err := m.submitRuntimeInternalEvent(ctx, runtime.RuntimeInternalEvent{Kind: runtime.RuntimeInternalEventSemanticSingletonOrderCompiled, Scope: runtime.RuntimeInternalEventScope{WorkspaceID: aggregate.Facts.WorkspaceID, RunID: aggregate.Facts.RunID}, Transaction: &runtime.RuntimeInternalTransactionPayload{LogicalRequestID: ledger.LogicalRequestID}})
				return result.Aggregate, err
			}
		}
	}
	if expected.PlanStep == runtimecontract.RuntimeSemanticPlanStepProofBatch && ledger.Attempt == 0 && ledger.FailureInputReview == nil {
		if activeBatch := activeRuntimeSemanticBatch(ledger); activeBatch != nil {
			if _, _, compiled := runtimecontract.CompileRuntimeSingletonProofBatchWithHistoryAndCarryover(manifest, *activeBatch, runtimecontract.CollectRuntimeSemanticPlanningHistory(ledger), aggregate.Facts.Coverage); compiled {
				if _, hasSession := runtimeCandidateRequestSession(aggregate, ledger.LogicalRequestID); !hasSession {
					result, err := m.submitRuntimeInternalEvent(ctx, runtime.RuntimeInternalEvent{Kind: runtime.RuntimeInternalEventSemanticSingletonProofBatchCompiled, Scope: runtime.RuntimeInternalEventScope{WorkspaceID: aggregate.Facts.WorkspaceID, RunID: aggregate.Facts.RunID}, Transaction: &runtime.RuntimeInternalTransactionPayload{LogicalRequestID: ledger.LogicalRequestID}})
					return result.Aggregate, err
				}
			}
		}
	}
	// Check immutable receipt provenance before opening a provider transaction.
	// Missing execution facts are a semantic contract failure, not a fabricated
	// physical call or a provider-budget settlement.
	semanticContext := runtimecontract.RuntimeSemanticPlanRequestContext{
		WorkspaceID: aggregate.Facts.WorkspaceID, RunID: aggregate.Facts.RunID,
		Definition: aggregate.Definition, DefinitionSeed: aggregate.Facts.DefinitionSeed,
		Activation: aggregate.Facts.Activation, ProviderCeiling: aggregate.Facts.Resources.ProviderCeiling,
		PlanStep: expected.PlanStep, BatchID: expected.BatchID, BatchSequence: expected.BatchSequence,
		BatchCoverageWorkItemIDs: append([]common.CoverageWorkItemID(nil), expected.BatchCoverageWorkItemIDs...),
		ModifiedTargetOrder:      runtimecontract.RuntimeModifiedTargetOrder(aggregate.OperationReceipts),
	}
	feedback, feedbackErr := runtime.SemanticExecutionFeedback(aggregate, semanticContext, manifest)
	if feedbackErr != nil {
		return m.failRuntimeSemanticContract(ctx, aggregate, "semantic_request_context_invalid", feedbackErr.Error(), nil)
	}
	semanticContext.ExecutionFeedback = feedback
	progress, progressErr := runtimecontract.BuildRuntimeSemanticCoverageProgress(semanticContext, manifest, aggregate.Facts, aggregate.StateRevision)
	if progressErr != nil {
		return m.failRuntimeSemanticContract(ctx, aggregate, "semantic_request_context_invalid", progressErr.Error(), nil)
	}
	semanticContext.CoverageProgress = progress
	history, historyErr := runtime.SemanticExecutionHistory(aggregate, semanticContext, manifest)
	if historyErr != nil {
		return m.failRuntimeSemanticContract(ctx, aggregate, "semantic_request_context_invalid", historyErr.Error(), nil)
	}
	semanticContext.ExecutionHistory = history
	budget, budgetErr := runtime.SemanticExecutionBudget(aggregate, semanticContext, manifest)
	if budgetErr != nil {
		return m.failRuntimeSemanticContract(ctx, aggregate, "semantic_request_context_invalid", budgetErr.Error(), nil)
	}
	semanticContext.ExecutionBudget = budget
	workContext, workErr := runtime.SemanticWorkContext(aggregate, manifest)
	if workErr != nil {
		return m.failRuntimeSemanticContract(ctx, aggregate, "semantic_work_context_invalid", workErr.Error(), nil)
	}
	semanticContext.WorkContext = workContext
	changeReview, changeErr := runtime.SemanticChangeReviewContext(aggregate, semanticContext, manifest)
	if changeErr != nil {
		return m.failRuntimeSemanticContract(ctx, aggregate, "semantic_change_review_source_invalid", changeErr.Error(), nil)
	}
	semanticContext.ChangeReview = changeReview
	requestIdentityHash, identityErr := runtime.SemanticRequestIdentityHash(ledger)
	if identityErr != nil {
		return m.failRuntimeSemanticContract(ctx, aggregate, "semantic_request_identity_invalid", identityErr.Error(), nil)
	}
	if runtimeSemanticLogicalRequestID(aggregate, ledger.StablePrefixHash, manifest.Hash, requestIdentityHash) != ledger.LogicalRequestID {
		return runtime.RuntimeAggregate{}, fmt.Errorf("%w: semantic request intent differs from current authority", common.ErrConflict)
	}
	previous, correction, correctionErr := runtimeSemanticCorrectionContext(ledger)
	if correctionErr != nil {
		return m.failRuntimeSemanticContract(ctx, aggregate, "semantic_correction_lineage_invalid", correctionErr.Error(), nil)
	}
	correctionObservation, observationErr := requestcontent.ProjectRuntimeSemanticCorrectionObservation(previous)
	if observationErr != nil {
		return m.failRuntimeSemanticContract(ctx, aggregate, "semantic_correction_observation_invalid", observationErr.Error(), previous)
	}
	if _, contentErr := requestcontent.BuildSemanticPlanRequestContent(requestcontent.SemanticPlanRequestInput{
		Manifest: manifest, StablePrefixHash: ledger.StablePrefixHash, Attempt: ledger.Attempt,
		PreviousRejection: previous, CorrectionDirective: correction,
		RemainingRecoveryAttempt: expected.MaxRecoveryAttempts,
	}); contentErr != nil {
		return m.failRuntimeSemanticContract(ctx, aggregate, "semantic_request_context_invalid", contentErr.Error(), nil)
	}
	if contractErr := runtimecontract.ValidateRuntimeSemanticRequestContract(manifest, expected.PlanStep, expected.BatchCoverageWorkItemIDs); contractErr != nil {
		return m.failRuntimeSemanticContract(ctx, aggregate, "semantic_request_contract_conflict", contractErr.Error(), nil)
	}
	if _, exists := runtimeCandidateRequestSession(aggregate, ledger.LogicalRequestID); exists {
		ensured, session, err := m.runtimeEnsureCandidateRequestWithExpected(ctx, aggregate, runtimecontract.RuntimeProviderDocumentSemanticPlan, ledger.StablePrefixHash, manifest.Hash, requestIdentityHash, expected)
		if err != nil {
			return runtime.RuntimeAggregate{}, err
		}
		aggregate = ensured
		if resumed, handled, err := m.resumeRuntimeSemanticRequestSession(ctx, aggregate, session); handled {
			return resumed, err
		}
	}
	frozenInput, inputRef, freezeErr := m.prepareRuntimeProviderInput(ctx, aggregate, ledger.LogicalRequestID, expected, llmevents.PreflightRuntimeCandidateCommand{
		WorkspaceID: aggregate.Facts.WorkspaceID, RunID: aggregate.Facts.RunID, DocumentKind: runtimecontract.RuntimeProviderDocumentSemanticPlan,
		CandidateAttempt: ledger.Attempt, StablePrefixHash: ledger.StablePrefixHash, SemanticManifest: manifest, SemanticContext: semanticContext,
		SemanticCorrectionObservation: correctionObservation, SemanticCorrectionDirective: correction,
	})
	if freezeErr != nil {
		var inputErr *runtimeProviderInputError
		if errors.As(freezeErr, &inputErr) {
			return m.failRuntimeSemanticContract(ctx, aggregate, "semantic_context_integrity", inputErr.diagnostic.OriginalMessage, inputErr.diagnostic)
		}
		return m.failRuntimeSemanticContract(ctx, aggregate, "semantic_request_input_unavailable", freezeErr.Error(), nil)
	}
	ensured, session, ensureErr := m.runtimeEnsureCandidateRequestWithExpected(ctx, aggregate, runtimecontract.RuntimeProviderDocumentSemanticPlan, ledger.StablePrefixHash, manifest.Hash, requestIdentityHash, expected, inputRef)
	if ensureErr != nil {
		return runtime.RuntimeAggregate{}, ensureErr
	}
	if session.LogicalRequestID != ledger.LogicalRequestID || session.ManifestHash != manifest.Hash || session.StablePrefixHash != ledger.StablePrefixHash || session.ExpectedDocument == nil {
		return runtime.RuntimeAggregate{}, fmt.Errorf("%w: semantic request session differs from its sealed intent", common.ErrConflict)
	}
	aggregate = ensured
	ledger = aggregate.SemanticPlanning
	if resumed, handled, err := m.resumeRuntimeSemanticRequestSession(ctx, aggregate, session); handled {
		return resumed, err
	}

	sequence := session.NextSequence
	physicalCallID := runtimecontract.StableRuntimeCandidatePhysicalCallID(session.LogicalRequestID, sequence)
	submitted, err := m.runtimeCandidateSession(ctx, aggregate, runtime.RuntimeInternalEventCandidateRequestSubmitted, session.LogicalRequestID, sequence, physicalCallID, nil)
	if err != nil {
		return runtime.RuntimeAggregate{}, err
	}
	aggregate = submitted
	response, err := RequestRuntimeCandidate(ctx, m.EventHub(), llmevents.RequestRuntimeCandidateCommand{
		WorkspaceID: aggregate.Facts.WorkspaceID, RunID: aggregate.Facts.RunID,
		FrozenInput: frozenInput, FrozenInputRef: inputRef,
		DocumentKind:     runtimecontract.RuntimeProviderDocumentSemanticPlan,
		RequestIdentity:  runtimecontract.RuntimeCandidateRequestIdentity{LogicalRequestID: session.LogicalRequestID, Sequence: sequence, PhysicalCallID: physicalCallID},
		ExpectedDocument: session.ExpectedDocument,
		CandidateAttempt: ledger.Attempt, StablePrefixHash: ledger.StablePrefixHash,
		SemanticManifest: manifest, SemanticContext: semanticContext,
		SemanticCorrectionObservation: correctionObservation,
		SemanticCorrectionDirective:   correction,
	})
	if err != nil {
		settlement, settlementErr := runtimeProviderBudgetSettlement(string(aggregate.Facts.WorkspaceID), string(aggregate.Facts.RunID), session.LogicalRequestID, physicalCallID, nil, nil)
		if settlementErr != nil {
			return runtime.RuntimeAggregate{}, settlementErr
		}
		return m.failRuntimeSemanticContract(ctx, aggregate, "semantic_provider_submission_unknown", "semantic provider submission has no trusted physical outcome", nil, settlement)
	}
	settlement, settlementErr := runtimeProviderBudgetSettlement(string(aggregate.Facts.WorkspaceID), string(aggregate.Facts.RunID), session.LogicalRequestID, physicalCallID, response.Audit, response.Usage)
	if settlementErr != nil || settlement.Status == runtime.RuntimeProviderBudgetSettlementUnknown {
		unknown, unknownErr := runtimeProviderBudgetSettlement(string(aggregate.Facts.WorkspaceID), string(aggregate.Facts.RunID), session.LogicalRequestID, physicalCallID, nil, nil)
		if unknownErr != nil {
			return runtime.RuntimeAggregate{}, unknownErr
		}
		return m.failRuntimeSemanticContract(ctx, aggregate, "semantic_provider_submission_unknown", "semantic provider submission has no trusted physical outcome", nil, unknown)
	}
	if response.Feedback != nil {
		if response.Feedback.StableCategory == runtimecontract.RuntimeFeedbackCategoryProviderTransient && settlement.Status != runtime.RuntimeProviderBudgetSettlementConfirmed {
			return m.failRuntimeSemanticContract(ctx, aggregate, "semantic_provider_submission_fact_invalid", "unsubmitted semantic provider result cannot request transport recovery", response.Feedback.OriginalDiagnostic, settlement)
		}
		return m.handleRuntimeSemanticProviderFeedback(ctx, aggregate, session, *response.Feedback, physicalCallID, settlement)
	}
	if response.DocumentOutcome == nil {
		return m.failRuntimeSemanticContract(ctx, aggregate, "semantic_provider_outcome_missing", "semantic provider returned no typed document outcome", nil, settlement)
	}
	if settlement.Status != runtime.RuntimeProviderBudgetSettlementConfirmed {
		return m.failRuntimeSemanticContract(ctx, aggregate, "semantic_provider_submission_fact_invalid", "unsubmitted semantic provider result cannot carry a provider document", nil, settlement)
	}
	return m.handleRuntimeSemanticDocumentOutcome(ctx, aggregate, session, response, sequence, physicalCallID, settlement)
}

func runtimeSemanticCorrectionContext(ledger runtimecontract.RuntimeSemanticPlanningLedger) (*runtimecontract.RuntimeOriginalDiagnostic, *runtimecontract.RuntimeSemanticCorrectionDirective, error) {
	if ledger.Attempt == 0 {
		return nil, nil, nil
	}
	if ledger.Attempt < 0 || ledger.Attempt > runtimecontract.RuntimeMaxSemanticCorrectionAttempts || len(ledger.Rejections) != ledger.Attempt || ledger.CorrectionDirective == nil {
		return nil, nil, fmt.Errorf("semantic correction has no exact attempt-%d diagnostic lineage", ledger.Attempt)
	}
	previous := ledger.Rejections[len(ledger.Rejections)-1].CloneOriginal()
	value := ledger.CorrectionDirective.Clone()
	return previous, &value, nil
}

func (m *Biz) handleRuntimeSemanticProviderFeedback(ctx context.Context, aggregate runtime.RuntimeAggregate, session runtimecontract.RuntimeCandidateRequestSession, feedback runtimecontract.RuntimeFeedback, physicalCallID string, settlement *runtime.RuntimeProviderBudgetSettlement) (runtime.RuntimeAggregate, error) {
	providerFailure := runtimeProviderRequestFailure(feedback)
	providerDiagnostic := feedback.OriginalDiagnostic.CloneOriginal()
	if feedback.StableCategory != runtimecontract.RuntimeFeedbackCategoryProviderTransient {
		outcomeClass, terminalCode, ok := runtimeSemanticProviderTerminal(feedback.StableCategory)
		if !ok {
			return runtime.RuntimeAggregate{}, fmt.Errorf("%w: unsupported semantic provider feedback category %q", common.ErrInvalidArgument, feedback.StableCategory)
		}
		return m.runtimeCoordinateProviderRequestTerminal(ctx, aggregate, session.LogicalRequestID, runtime.RuntimeProviderRequestTerminalInput{
			DocumentKind: runtimecontract.RuntimeProviderDocumentSemanticPlan,
			OutcomeClass: outcomeClass,
			TerminalCode: terminalCode, TerminalSignature: strings.ReplaceAll(terminalCode, "_", "-"),
			Message: providerFailure.Reason, OriginalDiagnostic: providerDiagnostic,
		}, settlement)
	}
	outcome := runtimecontract.RuntimeCandidateRequestOutcome{
		Class: runtimecontract.RuntimeCandidateRequestOutcomeProviderTransient,
		Code:  firstNonEmptyString(providerFailure.Code, "provider_transient"), Signature: firstNonEmptyString(providerFailure.Signature, "provider-transient"),
	}
	var retryAfterSeconds int64
	if providerDiagnostic != nil {
		retryAfterSeconds = providerDiagnostic.RetryAfterSeconds
	}
	return m.runtimeCoordinateProviderRequestRecovery(ctx, aggregate, session.LogicalRequestID, physicalCallID, runtime.RuntimeProviderRequestRecoveryInput{
		DocumentKind:     runtimecontract.RuntimeProviderDocumentSemanticPlan,
		TransportOutcome: &outcome, Message: providerFailure.Reason, OriginalDiagnostic: providerDiagnostic,
		ObservedAt: m.runtimeNowUTC().Format(time.RFC3339Nano), RetryAfterSeconds: retryAfterSeconds,
	}, settlement)
}

// runtimeSemanticProviderTerminal is the only semantic-provider terminal
// classifier. The LLM owner's private OriginalCode/OriginalClass remain exact
// nested diagnostics, but cannot select an SM-2 or SM-3 transition.
func runtimeSemanticProviderTerminal(category runtimecontract.RuntimeFeedbackCategory) (runtimecontract.RuntimeCandidateRequestOutcomeClass, string, bool) {
	switch category {
	case runtimecontract.RuntimeFeedbackCategoryProviderAuthentication:
		return runtimecontract.RuntimeCandidateRequestOutcomeProviderAuthentication, "semantic_provider_authentication", true
	case runtimecontract.RuntimeFeedbackCategoryProviderConfiguration:
		return runtimecontract.RuntimeCandidateRequestOutcomeProviderConfiguration, "semantic_provider_configuration", true
	case runtimecontract.RuntimeFeedbackCategoryProviderProtocol:
		return runtimecontract.RuntimeCandidateRequestOutcomeProviderProtocol, "semantic_provider_contract_error", true
	default:
		return runtimecontract.RuntimeCandidateRequestOutcomeNone, "", false
	}
}

func (m *Biz) handleRuntimeSemanticDocumentOutcome(ctx context.Context, aggregate runtime.RuntimeAggregate, session runtimecontract.RuntimeCandidateRequestSession, response llmevents.RequestRuntimeCandidateResult, sequence int, physicalCallID string, settlement *runtime.RuntimeProviderBudgetSettlement) (runtime.RuntimeAggregate, error) {
	framing := response.DocumentOutcome.Framing
	switch framing.Disposition {
	case runtimecontract.RuntimeProviderDocumentIncomplete, runtimecontract.RuntimeProviderDocumentInvalid, runtimecontract.RuntimeProviderDocumentEmpty:
		updated, recoveryErr := m.runtimeCoordinateProviderRequestRecovery(ctx, aggregate, session.LogicalRequestID, physicalCallID, runtime.RuntimeProviderRequestRecoveryInput{
			DocumentKind: runtimecontract.RuntimeProviderDocumentSemanticPlan, DocumentFraming: &framing,
		}, settlement)
		if recoveryErr != nil {
			return runtime.RuntimeAggregate{}, recoveryErr
		}
		_, ok := runtimeCandidateRequestSession(updated, session.LogicalRequestID)
		if !ok {
			return runtime.RuntimeAggregate{}, fmt.Errorf("semantic request session disappeared after recovery fact")
		}
		return updated, nil
	case runtimecontract.RuntimeProviderDocumentComplete:
		if len(response.DocumentOutcome.Content) == 0 {
			return m.failRuntimeSemanticContract(ctx, aggregate, "semantic_provider_document_missing", "complete semantic outcome did not carry its document", nil, settlement)
		}
	default:
		return m.failRuntimeSemanticContract(ctx, aggregate, "semantic_provider_outcome_invalid", "semantic provider returned an unknown document outcome", nil, settlement)
	}
	completed, _, _, err := m.persistAndCompleteRuntimeCandidateRequestDocument(ctx, aggregate, session.LogicalRequestID, sequence, physicalCallID, response.DocumentOutcome.Content, settlement)
	if err != nil {
		return runtime.RuntimeAggregate{}, err
	}
	return m.admitRuntimeCompletedSemanticPlanDocument(ctx, completed, session)
}

// compileRuntimeSemanticPlanBatch is the Biz-side adapter for the owner-local
// batch compiler. It reads only the persisted order document and submits the
// resulting fact through the private event path; it never mutates the ledger.
func (m *Biz) compileRuntimeSemanticPlanBatch(ctx context.Context, aggregate runtime.RuntimeAggregate, logicalRequestID string, maxItems int) (runtime.RuntimeAggregate, error) {
	ledger := aggregate.SemanticPlanning
	if ledger.Manifest == nil || ledger.CoverageOrderDocument == nil || ledger.Document == nil || ledger.Document.PlanStep != runtimecontract.RuntimeSemanticPlanStepCoverageOrder {
		return runtime.RuntimeAggregate{}, fmt.Errorf("%w: semantic batch requires persisted coverage order", common.ErrConflict)
	}
	sequence := ledger.NextBatchSequence
	if limit := aggregate.Facts.ConvergencePolicy.MaxCandidateContextItems; limit > 0 && limit < maxItems {
		maxItems = limit
	}
	batch, err := semanticplan.CompileFocusBatch(
		*ledger.Manifest,
		*ledger.CoverageOrderDocument,
		sequence,
		logicalRequestID,
		runtime.SemanticPlanBatchCoverageIDsForDrive(
			aggregate.Facts, *ledger.Manifest, *ledger.CoverageOrderDocument,
			ledger.PendingCoverageIDs, runtimecontract.CollectRuntimeSemanticPlanningHistory(ledger), maxItems,
		),
		ledger.PendingCoverageIDs,
		maxItems,
	)
	if err != nil {
		return runtime.RuntimeAggregate{}, err
	}
	result, err := m.submitRuntimeInternalEvent(ctx, runtime.RuntimeInternalEvent{
		Kind: runtime.RuntimeInternalEventSemanticPlanBatchCompiled, Scope: runtime.RuntimeInternalEventScope{WorkspaceID: aggregate.Facts.WorkspaceID, RunID: aggregate.Facts.RunID}, Transaction: &runtime.RuntimeInternalTransactionPayload{SemanticPlanBatch: &batch},
	})
	return result.Aggregate, err
}

func (m *Biz) admitRuntimeCompletedSemanticPlanDocument(ctx context.Context, aggregate runtime.RuntimeAggregate, session runtimecontract.RuntimeCandidateRequestSession) (runtime.RuntimeAggregate, error) {
	ledger := aggregate.SemanticPlanning
	if ledger.Manifest == nil || ledger.LogicalRequestID != session.LogicalRequestID {
		return runtime.RuntimeAggregate{}, fmt.Errorf("%w: complete semantic document has no matching planning request", common.ErrConflict)
	}
	payload, err := loadCompletedRuntimeCandidateRequestDocument(ctx, m.evidence.ArtifactContinuations, aggregate, session.LogicalRequestID)
	if err != nil {
		return m.failRuntimeSemanticContract(ctx, aggregate, "semantic_document_content_invalid", "persisted semantic provider document is unavailable or fails integrity", nil)
	}
	semanticDocumentHash := runtimecontract.StableRuntimeProviderResponseHash(payload)
	payload, _ = runtimecontract.NormalizeRuntimeCandidatePayloadDocument(payload)
	if runtimecontract.RuntimeSemanticPayloadIsDefinitionGap(payload) {
		if session.ExpectedDocument == nil {
			return m.failRuntimeSemanticContract(ctx, aggregate, "semantic_expected_document_missing", "Definition gap document has no sealed expected document", nil)
		}
		gap, gapErr := runtimecontract.DecodeRuntimeDefinitionGapPayloadWithManifest(*ledger.Manifest, *session.ExpectedDocument, payload)
		if gapErr == nil {
			admission := runtimecontract.EvaluateRuntimeDefinitionGapAdmission(*ledger.Manifest, *session.ExpectedDocument, gap)
			if !admission.Admitted() {
				if admission.Code == "implementation_work_exhausted_review_missing" {
					diagnostic := runtimecontract.RuntimeOriginalDiagnosticFromDefinitionGap(gap)
					return m.failRuntimeSemanticContract(ctx, aggregate, admission.Code, admission.Message, &diagnostic)
				}
				if admission.Code == "semantic_request_contract_conflict" {
					diagnostic := runtimecontract.RuntimeOriginalDiagnosticFromDefinitionGap(gap)
					return m.failRuntimeSemanticContract(ctx, aggregate, admission.Code, admission.Message, &diagnostic)
				}
				if admission.Code == runtimecontract.RuntimeDefinitionGapAdmissionValidationRepairForbidden {
					diagnostic := runtimecontract.RuntimeOriginalDiagnosticFromDefinitionGap(gap)
					return m.failRuntimeSemanticContract(ctx, aggregate, "repair_surface_unavailable", admission.Message, &diagnostic)
				}
				gapErr = fmt.Errorf("runtime Definition gap admission %s (%s): %s", admission.Disposition, admission.Code, admission.Message)
				return m.handleRuntimeSemanticDocumentDecodeFailure(ctx, aggregate, session, ledger, gapErr)
			}
			diagnostic := runtimecontract.RuntimeOriginalDiagnosticFromDefinitionGap(gap)
			observation := runtimecontract.RuntimeDefinitionGapObservation{
				SchemaVersion: runtimecontract.RuntimeDefinitionClarificationSchemaCurrent,
				WorkspaceID:   aggregate.Facts.WorkspaceID, RunID: aggregate.Facts.RunID,
				DefinitionRevision: aggregate.Definition.Normalized().Revision, StartupInputHash: aggregate.Definition.Normalized().StartupInputHash,
				AuthoritySnapshotID: aggregate.Decision.AuthoritySnapshot.ID, FocusRef: aggregate.Facts.Focus.ID,
				LogicalRequestID: session.LogicalRequestID, SemanticDocumentHash: semanticDocumentHash,
				GapKind: gap.GapKind, OffendingItemRefs: append([]string(nil), gap.OffendingItemRefs...), OriginalDiagnostic: diagnostic,
			}
			observation.ObservationID = runtimecontract.StableRuntimeDefinitionGapObservationID(observation)
			updated, submitErr := m.submitRuntimeInternalEvent(ctx, runtime.RuntimeInternalEvent{
				Kind:      runtime.RuntimeInternalEventDefinitionGapObserved,
				Scope:     runtime.RuntimeInternalEventScope{WorkspaceID: aggregate.Facts.WorkspaceID, RunID: aggregate.Facts.RunID},
				Authority: &runtime.RuntimeInternalAuthorityPayload{DefinitionGap: &observation},
			})
			return updated.Aggregate, submitErr
		}
		// An explicitly selected but malformed gap branch never opens a ticket.
		// Feed it into the same bounded semantic rejection path as any other
		// malformed complete document.
		return m.handleRuntimeSemanticDocumentDecodeFailure(ctx, aggregate, session, ledger, gapErr)
	}
	document, decodeErr := runtimecontract.DecodeRuntimeSemanticPlanPayloadWithManifest(*ledger.Manifest, payload)
	if decodeErr == nil {
		updated, err := m.submitRuntimeInternalEvent(ctx, runtime.RuntimeInternalEvent{
			Kind: runtime.RuntimeInternalEventSemanticPlanEvaluated, Scope: runtime.RuntimeInternalEventScope{WorkspaceID: aggregate.Facts.WorkspaceID, RunID: aggregate.Facts.RunID}, Transaction: &runtime.RuntimeInternalTransactionPayload{LogicalRequestID: session.LogicalRequestID, SemanticDocument: &document},
		})
		return updated.Aggregate, err
	}
	return m.handleRuntimeSemanticDocumentDecodeFailure(ctx, aggregate, session, ledger, decodeErr)
}

func (m *Biz) handleRuntimeSemanticDocumentDecodeFailure(ctx context.Context, aggregate runtime.RuntimeAggregate, session runtimecontract.RuntimeCandidateRequestSession, ledger runtimecontract.RuntimeSemanticPlanningLedger, decodeErr error) (runtime.RuntimeAggregate, error) {
	diagnostic := runtimeSemanticPayloadDiagnostic(decodeErr)
	return m.handleRuntimeSemanticDocumentDiagnostic(ctx, aggregate, session, ledger, diagnostic)
}

func (m *Biz) handleRuntimeSemanticDocumentDiagnostic(ctx context.Context, aggregate runtime.RuntimeAggregate, session runtimecontract.RuntimeCandidateRequestSession, ledger runtimecontract.RuntimeSemanticPlanningLedger, diagnostic runtimecontract.RuntimeOriginalDiagnostic) (runtime.RuntimeAggregate, error) {
	if ledger.Attempt >= runtimecontract.RuntimeMaxSemanticCorrectionAttempts {
		return m.failRuntimeSemanticContract(ctx, aggregate, "semantic_plan_retry_exhausted", diagnostic.OriginalMessage, &diagnostic)
	}
	if session.ExpectedDocument == nil {
		return m.failRuntimeSemanticContract(ctx, aggregate, "semantic_expected_document_missing", "semantic correction has no sealed expected document", nil)
	}
	expected := session.ExpectedDocument.Clone()
	expected.CorrectionAttempt = ledger.Attempt + 1
	expected.LogicalRequestID = ""
	expected.Hash = ""
	if ledger.Manifest == nil {
		return m.failRuntimeSemanticContract(ctx, aggregate, "runtime_contract_defect", "semantic plan rejection has no sealed manifest", &diagnostic)
	}
	diagnostic = runtimeSemanticCorrectionDiagnostic(diagnostic, *ledger.Manifest, expected)
	if len(diagnostic.SemanticViolations) == 0 {
		return m.failRuntimeSemanticContract(ctx, aggregate, "runtime_contract_defect", "semantic plan rejection has no sealed typed correction delta", &diagnostic)
	}
	for _, prior := range ledger.Rejections {
		if runtimecontract.RuntimeSemanticViolationSetEqual(prior.SemanticViolations, diagnostic.SemanticViolations) {
			return m.failRuntimeSemanticContract(ctx, aggregate, "semantic_plan_correction_stalled", diagnostic.OriginalMessage, &diagnostic)
		}
	}
	observation, observationErr := requestcontent.ProjectRuntimeSemanticCorrectionObservation(&diagnostic)
	if observationErr != nil {
		return m.failRuntimeSemanticContract(ctx, aggregate, "runtime_contract_defect", observationErr.Error(), &diagnostic)
	}
	directive, deriveErr := runtimecontract.DeriveRuntimeSemanticCorrectionDirective(*ledger.Manifest, expected, ledger.StablePrefixHash, *observation)
	if deriveErr != nil {
		return m.failRuntimeSemanticContract(ctx, aggregate, "runtime_contract_defect", deriveErr.Error(), &diagnostic)
	}
	logicalRequestID := runtimeSemanticLogicalRequestID(aggregate, ledger.StablePrefixHash, ledger.Manifest.Hash, runtime.SemanticRequestIdentityHashForKey(ledger, directive.Hash))
	updated, err := m.submitRuntimeInternalEvent(ctx, runtime.RuntimeInternalEvent{
		Kind: runtime.RuntimeInternalEventSemanticPlanCorrectionRequired, Scope: runtime.RuntimeInternalEventScope{WorkspaceID: aggregate.Facts.WorkspaceID, RunID: aggregate.Facts.RunID}, Transaction: &runtime.RuntimeInternalTransactionPayload{StablePrefixHash: ledger.StablePrefixHash, LogicalRequestID: logicalRequestID,
			ExpectedDocument: &expected, SemanticDiagnostic: &diagnostic},
	})
	if err != nil {
		return runtime.RuntimeAggregate{}, err
	}
	if updated.Aggregate.StateRevision <= aggregate.StateRevision {
		return runtime.RuntimeAggregate{}, fmt.Errorf("semantic correction did not persist its private transition")
	}
	return updated.Aggregate, nil
}

func runtimeSemanticCorrectionDiagnostic(diagnostic runtimecontract.RuntimeOriginalDiagnostic, manifest runtimecontract.RuntimeSemanticPlanManifest, expected runtimecontract.RuntimeExpectedDocumentContract) runtimecontract.RuntimeOriginalDiagnostic {
	if len(diagnostic.SemanticViolations) != 0 {
		return diagnostic
	}
	fieldViolations := diagnostic.FieldViolations
	if len(fieldViolations) == 0 {
		fieldViolations = []runtimecontract.RuntimeFieldViolation{{Path: "$", Actual: "invalid_document"}}
	}
	var makeViolation func(path, actual string) (runtimecontract.RuntimeSemanticContractViolation, bool)
	switch expected.PlanStep {
	case runtimecontract.RuntimeSemanticPlanStepCoverageOrder:
		requiredIDs := make([]common.CoverageWorkItemID, 0, len(manifest.CoverageItems))
		for _, item := range manifest.Normalized().CoverageItems {
			requiredIDs = append(requiredIDs, item.ID)
		}
		if len(requiredIDs) == 0 {
			return diagnostic
		}
		makeViolation = func(path, actual string) (runtimecontract.RuntimeSemanticContractViolation, bool) {
			return runtimecontract.RuntimeSemanticContractViolation{
				Kind: runtimecontract.RuntimeSemanticContractViolationCoverageOrderDocument, Path: path, Actual: actual,
				RequiredCoverageWorkItemIDs: append([]common.CoverageWorkItemID(nil), requiredIDs...),
			}, true
		}
	case runtimecontract.RuntimeSemanticPlanStepProofBatch:
		if len(expected.BatchCoverageWorkItemIDs) == 0 {
			return diagnostic
		}
		batchIDs := append([]common.CoverageWorkItemID(nil), expected.BatchCoverageWorkItemIDs...)
		makeViolation = func(path, actual string) (runtimecontract.RuntimeSemanticContractViolation, bool) {
			return runtimecontract.RuntimeSemanticContractViolation{
				Kind: runtimecontract.RuntimeSemanticContractViolationProofBatchDocument, Path: path, Actual: actual,
				RequiredCoverageWorkItemIDs: append([]common.CoverageWorkItemID(nil), batchIDs...),
			}, true
		}
	default:
		return diagnostic
	}
	violations := make([]runtimecontract.RuntimeSemanticContractViolation, 0, len(fieldViolations))
	for _, field := range fieldViolations {
		path := strings.TrimSpace(field.Path)
		if path == "" {
			path = "$"
		}
		actual := strings.TrimSpace(field.Actual)
		if actual == "" {
			actual = "invalid_document"
		}
		if violation, ok := makeViolation(path, actual); ok {
			violations = append(violations, violation)
			if len(violations) == 32 {
				break
			}
		}
	}
	if len(violations) == 0 {
		return diagnostic
	}
	diagnostic.SemanticViolations = violations
	return diagnostic
}

func (m *Biz) driveRuntimeSemanticFeasibility(ctx context.Context, aggregate runtime.RuntimeAggregate) (runtime.RuntimeAggregate, error) {
	ledger := aggregate.SemanticPlanning
	feasibilityDocument, found := runtimeSemanticActiveFeasibilityDocument(ledger)
	if ledger.Manifest == nil || !found {
		return m.failRuntimeSemanticContract(ctx, aggregate, "semantic_feasibility_context_invalid", "semantic feasibility has no persisted manifest or document", nil)
	}
	for _, fact := range ledger.Feasibilities {
		if prospective := fact.OwnerFactProspectiveSatisfactionObservation; prospective != nil {
			if prospective.Stale != nil {
				policy := aggregate.Facts.RecoveryPolicy.Normalized()
				if aggregate.Facts.Recovery.PrerequisiteRefreshes >= policy.MaxPrerequisiteRefreshes {
					return m.failRuntimeSemanticContract(ctx, aggregate, "semantic_catalog_refresh_exhausted", prospective.Stale.Reason, nil)
				}
				updated, err := m.submitRuntimeInternalEvent(ctx, runtime.RuntimeInternalEvent{
					Kind:      runtime.RuntimeInternalEventSemanticContractRequired,
					Scope:     runtime.RuntimeInternalEventScope{WorkspaceID: aggregate.Facts.WorkspaceID, RunID: aggregate.Facts.RunID},
					Authority: &runtime.RuntimeInternalAuthorityPayload{SemanticBatchID: ledger.FeasibilityBatchID, SemanticRefreshGeneration: ledger.CatalogRefreshAttempts},
				})
				return updated.Aggregate, err
			}
			if prospective.Satisfaction != nil && prospective.Satisfaction.Outcome == runtimecontract.RuntimeOwnerFactProspectiveWouldNotSatisfy {
				diagnostic, err := runtime.RuntimeProspectiveSatisfactionContractViolationDiagnostic(fact)
				if err != nil {
					return m.failRuntimeSemanticContract(ctx, aggregate, "runtime_contract_defect", err.Error(), nil)
				}
				return m.failRuntimeSemanticContract(ctx, aggregate, diagnostic.OriginalCode, diagnostic.OriginalMessage, &diagnostic)
			}
		}
		switch fact.Status {
		case runtimecontract.RuntimeSemanticFeasibilityStale:
			if fact.OriginalDiagnostic == nil {
				return m.failRuntimeSemanticContract(ctx, aggregate, "semantic_owner_feasibility_failed", "semantic owner feasibility omitted its original diagnostic", nil)
			}
			policy := aggregate.Facts.RecoveryPolicy.Normalized()
			if aggregate.Facts.Recovery.PrerequisiteRefreshes >= policy.MaxPrerequisiteRefreshes {
				return m.failRuntimeSemanticContract(ctx, aggregate, "semantic_catalog_refresh_exhausted", fact.OriginalDiagnostic.OriginalMessage, fact.OriginalDiagnostic)
			}
			updated, err := m.submitRuntimeInternalEvent(ctx, runtime.RuntimeInternalEvent{
				Kind: runtime.RuntimeInternalEventSemanticContractRequired, Scope: runtime.RuntimeInternalEventScope{WorkspaceID: aggregate.Facts.WorkspaceID, RunID: aggregate.Facts.RunID}, Authority: &runtime.RuntimeInternalAuthorityPayload{SemanticBatchID: ledger.FeasibilityBatchID, SemanticRefreshGeneration: ledger.CatalogRefreshAttempts},
			})
			return updated.Aggregate, err
		case runtimecontract.RuntimeSemanticFeasibilityPrerequisiteRequired:
			// A semantic proof owner currently has no typed prerequisite request
			// contract.  Treat this status as a factual terminal instead of
			// retiring the already observed catalog.  Generic catalog refresh is
			// reserved for a real stale revision; a future prerequisite path must
			// introduce an explicit owner-grounded typed request.
			if fact.OriginalDiagnostic == nil {
				return m.failRuntimeSemanticContract(ctx, aggregate, "semantic_owner_feasibility_unknown", "semantic owner prerequisite fact omitted its original diagnostic", nil)
			}
			return m.failRuntimeSemanticContract(ctx, aggregate, semanticOwnerFeasibilityTerminalCode(fact.Status), fact.OriginalDiagnostic.OriginalMessage, fact.OriginalDiagnostic)
		case runtimecontract.RuntimeSemanticFeasibilityInfeasible:
			if fact.OriginalDiagnostic == nil {
				return m.failRuntimeSemanticContract(ctx, aggregate, "semantic_owner_feasibility_failed", "semantic owner feasibility was not accepted", nil)
			}
			return m.failRuntimeSemanticContract(ctx, aggregate, semanticOwnerFeasibilityTerminalCode(fact.Status), fact.OriginalDiagnostic.OriginalMessage, fact.OriginalDiagnostic)
		}
	}
	observed := make(map[string]struct{}, len(ledger.Feasibilities))
	for _, fact := range ledger.Feasibilities {
		observed[fact.ProposalHash] = struct{}{}
	}
	wave := make([]runtimecontract.RuntimeSemanticProofFeasibility, 0, len(feasibilityDocument.Proposals))
	var workspaceLoaded bool
	var workspaceDirectory string
	for _, proposal := range feasibilityDocument.Proposals {
		if _, done := observed[runtimecontract.StableRuntimeSemanticProofProposalHash(proposal)]; done {
			continue
		}
		obs, earlyAggregate, earlyHandled, probeErr := m.probeRuntimeSemanticProposalObservation(ctx, aggregate, proposal, &workspaceLoaded, &workspaceDirectory)
		if earlyHandled || probeErr != nil {
			return earlyAggregate, probeErr
		}
		wave = append(wave, obs)
		if obs.Status != runtimecontract.RuntimeSemanticFeasibilityFeasible {
			break
		}
		if obs.OwnerFactProspectiveSatisfactionObservation != nil {
			if obs.OwnerFactProspectiveSatisfactionObservation.Stale != nil ||
				(obs.OwnerFactProspectiveSatisfactionObservation.Satisfaction != nil &&
					obs.OwnerFactProspectiveSatisfactionObservation.Satisfaction.Outcome == runtimecontract.RuntimeOwnerFactProspectiveWouldNotSatisfy) {
				break
			}
		}
	}
	if len(wave) != 0 {
		updated, err := m.submitRuntimeInternalEvent(ctx, runtime.RuntimeInternalEvent{
			Kind:      runtime.RuntimeInternalEventSemanticFeasibilityObserved,
			Scope:     runtime.RuntimeInternalEventScope{WorkspaceID: aggregate.Facts.WorkspaceID, RunID: aggregate.Facts.RunID},
			Authority: &runtime.RuntimeInternalAuthorityPayload{SemanticBatchID: ledger.FeasibilityBatchID, SemanticFeasibilities: wave},
		})
		return updated.Aggregate, err
	}
	sealed, err := m.submitRuntimeInternalEvent(ctx, runtime.RuntimeInternalEvent{
		Kind: runtime.RuntimeInternalEventSemanticContractSealed, Scope: runtime.RuntimeInternalEventScope{WorkspaceID: aggregate.Facts.WorkspaceID, RunID: aggregate.Facts.RunID}, Authority: &runtime.RuntimeInternalAuthorityPayload{},
	})
	return sealed.Aggregate, err
}

// semanticOwnerFeasibilityTerminalCode maps only the owner-neutral, typed
// semantic status to an Orchestrator-local terminal code. Capability-private
// diagnostic codes remain nested audit facts and never select a Runtime
// failure class or transition.
func semanticOwnerFeasibilityTerminalCode(status runtimecontract.RuntimeSemanticFeasibilityStatus) string {
	switch status {
	case runtimecontract.RuntimeSemanticFeasibilityPrerequisiteRequired:
		return "semantic_owner_prerequisite_required"
	case runtimecontract.RuntimeSemanticFeasibilityInfeasible:
		return "semantic_owner_feasibility_infeasible"
	default:
		return "semantic_owner_feasibility_unknown"
	}
}

func runtimeSemanticActiveFeasibilityDocument(ledger runtimecontract.RuntimeSemanticPlanningLedger) (runtimecontract.RuntimeSemanticPlanDocument, bool) {
	if ledger.ActiveBatchID != "" {
		return runtimeSemanticBatchDocument(ledger.BatchDocuments, ledger.ActiveBatchID)
	}
	if ledger.Document == nil {
		return runtimecontract.RuntimeSemanticPlanDocument{}, false
	}
	return ledger.Document.Clone(), true
}

func (m *Biz) probeRuntimeSemanticProposal(ctx context.Context, aggregate runtime.RuntimeAggregate, proposal runtimecontract.RuntimeSemanticProofProposal) (runtime.RuntimeAggregate, error) {
	var workspaceLoaded bool
	var workspaceDirectory string
	obs, earlyAggregate, earlyHandled, err := m.probeRuntimeSemanticProposalObservation(ctx, aggregate, proposal, &workspaceLoaded, &workspaceDirectory)
	if earlyHandled || err != nil {
		return earlyAggregate, err
	}
	updated, err := m.submitRuntimeInternalEvent(ctx, runtime.RuntimeInternalEvent{
		Kind: runtime.RuntimeInternalEventSemanticFeasibilityObserved, Scope: runtime.RuntimeInternalEventScope{WorkspaceID: aggregate.Facts.WorkspaceID, RunID: aggregate.Facts.RunID}, Authority: &runtime.RuntimeInternalAuthorityPayload{SemanticBatchID: aggregate.SemanticPlanning.FeasibilityBatchID, SemanticFeasibilities: []runtimecontract.RuntimeSemanticProofFeasibility{obs}},
	})
	return updated.Aggregate, err
}

func (m *Biz) probeRuntimeSemanticProposalObservation(
	ctx context.Context,
	aggregate runtime.RuntimeAggregate,
	proposal runtimecontract.RuntimeSemanticProofProposal,
	workspaceLoaded *bool,
	workspaceDirectory *string,
) (runtimecontract.RuntimeSemanticProofFeasibility, runtime.RuntimeAggregate, bool, error) {
	ledger := aggregate.SemanticPlanning
	if ledger.Manifest == nil {
		failed, err := m.failRuntimeSemanticContract(ctx, aggregate, "semantic_probe_proposal_invalid", "semantic proposal has no sealed manifest", nil)
		return runtimecontract.RuntimeSemanticProofFeasibility{}, failed, true, err
	}
	catalog, found := runtimeSemanticManifestOwnerCatalog(*ledger.Manifest, proposal.OwnerModuleID)
	if !found {
		failed, err := m.failRuntimeSemanticContract(ctx, aggregate, "semantic_owner_catalog_missing", "semantic proposal has no sealed owner catalog", nil)
		return runtimecontract.RuntimeSemanticProofFeasibility{}, failed, true, err
	}
	observation := runtimeSemanticCatalogObservation(aggregate, catalog)
	if observation == nil {
		// The owner cannot prove a proposal against a retired/missing catalog
		// observation. Reopen one fresh semantic generation through the private
		// SM-2 event; do not send a nil observation to a capability owner and do
		// not terminalize this as a generic runtime contract defect.
		refreshed, refreshErr := m.submitRuntimeInternalEvent(ctx, runtime.RuntimeInternalEvent{
			Kind: runtime.RuntimeInternalEventSemanticCatalogInvalidated, Scope: runtime.RuntimeInternalEventScope{WorkspaceID: aggregate.Facts.WorkspaceID,
				RunID: aggregate.Facts.RunID}, Authority: &runtime.RuntimeInternalAuthorityPayload{ManifestHash: ledger.Manifest.Hash,
				LogicalRequestID: ledger.LogicalRequestID},
		})
		return runtimecontract.RuntimeSemanticProofFeasibility{}, refreshed.Aggregate, true, refreshErr
	}
	// Fresh sealed authority is a prerequisite for interpreting the proposal.
	// Once it is known to be current, reject a proposal outside the owner-authored
	// typed target constraint before any workspace or capability-owner I/O.
	if err := runtime.ValidateRuntimeSemanticProposalBeforeOwnerProbe(ledger, proposal); err != nil {
		failed, failErr := m.failRuntimeSemanticContract(ctx, aggregate, "semantic_probe_proposal_invalid", err.Error(), nil)
		return runtimecontract.RuntimeSemanticProofFeasibility{}, failed, true, failErr
	}
	if !*workspaceLoaded {
		workspace, err := (workspaceSnapshotReader{hub: m.EventHub()}).Read(ctx, aggregate.Facts.WorkspaceID)
		if err != nil {
			return runtimecontract.RuntimeSemanticProofFeasibility{}, runtime.RuntimeAggregate{}, true, err
		}
		*workspaceDirectory = workspace.DeliverableDirectory
		*workspaceLoaded = true
	}
	response, err := ProbeRuntimeSemanticProofFeasibility(ctx, m.EventHub(), runtimecontract.RuntimeSemanticProofFeasibilityRequest{
		WorkspaceID: aggregate.Facts.WorkspaceID, RunID: aggregate.Facts.RunID,
		FeasibilityBatchID: ledger.FeasibilityBatchID, WorkspaceDeliverableDirectory: *workspaceDirectory,
		Manifest: *ledger.Manifest, Proposal: proposal, OwnerCatalog: catalog, CatalogObservation: observation,
	})
	if err != nil {
		failed, failErr := m.failRuntimeSemanticContract(ctx, aggregate, "semantic_owner_probe_invalid", err.Error(), nil)
		return runtimecontract.RuntimeSemanticProofFeasibility{}, failed, true, failErr
	}
	ownerFactAcquisition, requiresProspectiveSatisfaction := runtimeSemanticProspectiveOwnerFactAcquisition(*ledger.Manifest, proposal)
	if response.Observation.Status == runtimecontract.RuntimeSemanticFeasibilityFeasible && requiresProspectiveSatisfaction {
		if response.Observation.ProspectiveWorkspaceManifestDelta == nil {
			failed, failErr := m.failRuntimeSemanticContract(ctx, aggregate, "semantic_owner_probe_invalid", "prospective owner-fact feasibility omitted the File-authored workspace manifest delta", nil)
			return runtimecontract.RuntimeSemanticProofFeasibility{}, failed, true, failErr
		}
		requiredOwnerCatalog, found := runtimeSemanticManifestDependencyCatalog(*ledger.Manifest, ownerFactAcquisition.Requirement.OwnerModuleID)
		if !found {
			failed, failErr := m.failRuntimeSemanticContract(ctx, aggregate, "runtime_contract_defect", "prospective owner-fact satisfaction has no sealed required-owner dependency catalog", nil)
			return runtimecontract.RuntimeSemanticProofFeasibility{}, failed, true, failErr
		}
		requiredOwnerObservation := runtimeSemanticCatalogObservation(aggregate, requiredOwnerCatalog)
		if requiredOwnerObservation == nil {
			refreshed, refreshErr := m.submitRuntimeInternalEvent(ctx, runtime.RuntimeInternalEvent{
				Kind:  runtime.RuntimeInternalEventSemanticCatalogInvalidated,
				Scope: runtime.RuntimeInternalEventScope{WorkspaceID: aggregate.Facts.WorkspaceID, RunID: aggregate.Facts.RunID},
				Authority: &runtime.RuntimeInternalAuthorityPayload{
					ManifestHash: ledger.Manifest.Hash, LogicalRequestID: ledger.LogicalRequestID,
				},
			})
			return runtimecontract.RuntimeSemanticProofFeasibility{}, refreshed.Aggregate, true, refreshErr
		}
		satisfactionResponse, satisfactionErr := ProbeRuntimeOwnerFactProspectiveSatisfaction(ctx, m.EventHub(), runtimecontract.RuntimeOwnerFactProspectiveSatisfactionRequest{
			WorkspaceID: aggregate.Facts.WorkspaceID, RunID: aggregate.Facts.RunID,
			FeasibilityBatchID: ledger.FeasibilityBatchID,
			Manifest:           *ledger.Manifest, Proposal: proposal, Requirement: ownerFactAcquisition.Requirement,
			ProspectiveSatisfactionContractRef: ownerFactAcquisition.ProspectiveSatisfactionContractRef,
			OwnerCatalog:                       requiredOwnerCatalog, CatalogObservation: requiredOwnerObservation,
			ValidationRecipes:                 runtimecontract.RuntimeValidationRecipeDeclarationsFromEvidencePolicies(aggregate.Facts.Activation.EvidencePolicies),
			ProspectiveWorkspaceManifestDelta: response.Observation.ProspectiveWorkspaceManifestDelta.Clone(),
		})
		if satisfactionErr != nil {
			failed, failErr := m.failRuntimeSemanticContract(ctx, aggregate, "semantic_owner_probe_invalid", satisfactionErr.Error(), nil)
			return runtimecontract.RuntimeSemanticProofFeasibility{}, failed, true, failErr
		}
		prospectiveObservation := satisfactionResponse.Clone()
		response.Observation.OwnerFactProspectiveSatisfactionObservation = &prospectiveObservation
	}
	if err := response.Observation.ValidateCompositeForProposal(*ledger.Manifest, proposal); err != nil {
		failed, failErr := m.failRuntimeSemanticContract(ctx, aggregate, "semantic_owner_probe_invalid", err.Error(), nil)
		return runtimecontract.RuntimeSemanticProofFeasibility{}, failed, true, failErr
	}
	return response.Observation, runtime.RuntimeAggregate{}, false, nil
}

func runtimeSemanticProspectiveOwnerFactAcquisition(manifest runtimecontract.RuntimeSemanticPlanManifest, proposal runtimecontract.RuntimeSemanticProofProposal) (runtimecontract.RuntimeSemanticOwnerFactAcquisition, bool) {
	proposal = proposal.Normalized()
	for _, obligation := range manifest.Normalized().ProofObligations {
		if obligation.CoverageWorkItemID != proposal.CoverageWorkItemID || obligation.OwnerFactAcquisition == nil {
			continue
		}
		acquisition := obligation.OwnerFactAcquisition.Clone()
		if acquisition.AcquisitionOwnerModuleID == proposal.OwnerModuleID &&
			acquisition.AcquisitionTargetPolicy == runtimecontract.RuntimeOperationTargetPolicyProspectiveOwnerTarget &&
			acquisition.ProspectiveSatisfactionContractRef != "" {
			return acquisition, true
		}
		return runtimecontract.RuntimeSemanticOwnerFactAcquisition{}, false
	}
	return runtimecontract.RuntimeSemanticOwnerFactAcquisition{}, false
}

func runtimeSemanticManifestDependencyCatalog(manifest runtimecontract.RuntimeSemanticPlanManifest, ownerModuleID string) (runtimecontract.RuntimeOperationAdmissibility, bool) {
	return manifest.OwnerFactDependencyCatalogForOwner(ownerModuleID)
}

func runtimeSemanticManifestOwnerCatalog(manifest runtimecontract.RuntimeSemanticPlanManifest, ownerModuleID string) (runtimecontract.RuntimeOperationAdmissibility, bool) {
	ownerModuleID = strings.TrimSpace(ownerModuleID)
	for _, catalog := range manifest.Normalized().OwnerCatalogs {
		if catalog.OwnerModuleID == ownerModuleID {
			return catalog, true
		}
	}
	return runtimecontract.RuntimeOperationAdmissibility{}, false
}

func runtimeSemanticCatalogObservation(aggregate runtime.RuntimeAggregate, catalog runtimecontract.RuntimeOperationAdmissibility) *runtimecontract.RuntimePrerequisiteObservation {
	if observation, found := runtime.CurrentSemanticCatalogObservation(aggregate, catalog); found {
		value := observation.Normalized()
		return &value
	}
	return nil
}

func (m *Biz) failRuntimeSemanticContract(ctx context.Context, aggregate runtime.RuntimeAggregate, code, message string, original *runtimecontract.RuntimeOriginalDiagnostic, budgetSettlement ...*runtime.RuntimeProviderBudgetSettlement) (runtime.RuntimeAggregate, error) {
	diagnostic := runtimecontract.RuntimeOriginalDiagnostic{
		SchemaVersion: runtimecontract.RuntimeOriginalDiagnosticSchemaCurrent,
		OwnerModuleID: runtimecontract.RuntimeModuleOrchestrator,
		OriginalClass: "semantic_contract", OriginalCode: strings.TrimSpace(code),
		OriginalMessage: strings.TrimSpace(message), Signature: "semantic-contract/" + strings.ReplaceAll(strings.TrimSpace(code), "_", "-"),
	}
	if original != nil {
		diagnostic = *original.CloneOriginal()
		if diagnostic.OriginalCode == "" {
			diagnostic.OriginalCode = strings.TrimSpace(code)
		}
		if diagnostic.OriginalMessage == "" {
			diagnostic.OriginalMessage = strings.TrimSpace(message)
		}
	}
	if diagnostic.OriginalCode == "" || diagnostic.OriginalMessage == "" {
		return runtime.RuntimeAggregate{}, common.ErrInvalidArgument
	}
	// An open semantic provider request and its semantic-contract successor are
	// one owner-local SM-3/SM-2 transaction. A fresh reload therefore observes
	// either the submitted request (and classifies submission-unknown without a
	// second provider call) or the exact terminal request plus semantic failure.
	if logicalRequestID := strings.TrimSpace(aggregate.SemanticPlanning.LogicalRequestID); logicalRequestID != "" {
		if session, found := runtimeCandidateRequestSession(aggregate, logicalRequestID); found {
			switch session.State {
			case runtimecontract.RuntimeCandidateRequestSessionDocumentComplete:
				// The provider transaction is complete; semantic decode/admission may
				// still seal a semantic-contract failure through the ordinary SM-2 event.
			case runtimecontract.RuntimeCandidateRequestSessionTerminal:
				if aggregate.SemanticPlanning.Phase == runtimecontract.RuntimeSemanticPlanningFailed && aggregate.Facts.Failure != nil {
					return aggregate, nil
				}
				return runtime.RuntimeAggregate{}, fmt.Errorf("%w: semantic provider request is terminal without its coordinated SM-2 failure", common.ErrConflict)
			default:
				return m.runtimeCoordinateProviderRequestTerminal(ctx, aggregate, logicalRequestID, runtime.RuntimeProviderRequestTerminalInput{
					DocumentKind: runtimecontract.RuntimeProviderDocumentSemanticPlan,
					TerminalCode: strings.TrimSpace(code), TerminalSignature: "semantic-contract/" + strings.ReplaceAll(strings.TrimSpace(code), "_", "-"),
					Message: strings.TrimSpace(message), OriginalDiagnostic: &diagnostic,
				}, firstRuntimeProviderBudgetSettlement(budgetSettlement))
			}
		}
	}
	updated, err := m.submitRuntimeInternalEvent(ctx, runtime.RuntimeInternalEvent{
		Kind: runtime.RuntimeInternalEventSemanticContractFailed, Scope: runtime.RuntimeInternalEventScope{WorkspaceID: aggregate.Facts.WorkspaceID, RunID: aggregate.Facts.RunID}, Authority: &runtime.RuntimeInternalAuthorityPayload{SemanticFailureCode: strings.TrimSpace(code), SemanticDiagnostic: &diagnostic},
	})
	return updated.Aggregate, err
}

func collectRuntimeCandidatePayloadDiagnostics(err error, out *[]*runtimecontract.RuntimeCandidatePayloadDiagnostic) {
	if err == nil {
		return
	}
	if joined, ok := err.(interface{ Unwrap() []error }); ok {
		for _, item := range joined.Unwrap() {
			collectRuntimeCandidatePayloadDiagnostics(item, out)
		}
		return
	}
	var payloadDiagnostic *runtimecontract.RuntimeCandidatePayloadDiagnostic
	if errors.As(err, &payloadDiagnostic) && payloadDiagnostic != nil {
		*out = append(*out, payloadDiagnostic)
	}
}

func runtimeSemanticPayloadDiagnostic(err error) runtimecontract.RuntimeOriginalDiagnostic {
	diagnostic := runtimecontract.RuntimeOriginalDiagnostic{
		SchemaVersion: runtimecontract.RuntimeOriginalDiagnosticSchemaCurrent,
		OwnerModuleID: runtimecontract.RuntimeModuleOrchestrator, OriginalClass: "semantic_plan_rejection",
		OriginalCode: "semantic_plan_invalid", OriginalMessage: err.Error(), Signature: "semantic-plan/invalid-document",
	}
	var collected []*runtimecontract.RuntimeCandidatePayloadDiagnostic
	collectRuntimeCandidatePayloadDiagnostics(err, &collected)
	if len(collected) != 0 {
		diagnostic.FieldViolations = make([]runtimecontract.RuntimeFieldViolation, 0, len(collected))
		for _, payloadDiagnostic := range collected {
			diagnostic.FieldViolations = append(diagnostic.FieldViolations, runtimecontract.RuntimeFieldViolation{
				Path: payloadDiagnostic.Path, Actual: payloadDiagnostic.Actual,
				Allowed: append([]string(nil), payloadDiagnostic.Allowed...), Required: append([]string(nil), payloadDiagnostic.Required...), Forbidden: append([]string(nil), payloadDiagnostic.Forbidden...),
			})
			diagnostic.SemanticViolations = append(diagnostic.SemanticViolations, payloadDiagnostic.SemanticViolations...)
		}
	}
	return diagnostic
}

// Completed and unknown transactions are resolved from their persisted outcome,
// independently of whether an input snapshot remains available for resubmission.
func (m *Biz) resumeRuntimeSemanticRequestSession(ctx context.Context, aggregate runtime.RuntimeAggregate, session runtimecontract.RuntimeCandidateRequestSession) (runtime.RuntimeAggregate, bool, error) {
	if session.State == runtimecontract.RuntimeCandidateRequestSessionDocumentComplete {
		updated, err := m.admitRuntimeCompletedSemanticPlanDocument(ctx, aggregate, session)
		return updated, true, err
	}
	if session.State == runtimecontract.RuntimeCandidateRequestSessionTerminal {
		if !runtime.ProviderRequestTerminalSessionApplied(aggregate, session) {
			return runtime.RuntimeAggregate{}, true, fmt.Errorf("%w: semantic provider request is terminal without its coordinated SM-2 failure", common.ErrConflict)
		}
		updated, err := m.failRuntimeSemanticContract(ctx, aggregate, "semantic_request_terminal", "semantic provider request terminated without a complete document", nil)
		return updated, true, err
	}
	if session.ProviderSubmitted {
		settlement, settlementErr := runtimeProviderBudgetSettlement(string(aggregate.Facts.WorkspaceID), string(aggregate.Facts.RunID), session.LogicalRequestID, session.LastPhysicalCallID, nil, nil)
		if settlementErr != nil {
			return runtime.RuntimeAggregate{}, true, settlementErr
		}
		updated, err := m.failRuntimeSemanticContract(ctx, aggregate, "semantic_provider_submission_unknown", "semantic provider submission has no durable outcome", nil, settlement)
		return updated, true, err
	}
	if pending, notDue := m.runtimeProviderTransportRetryNotDue(aggregate, session); notDue {
		return runtime.RuntimeAggregate{}, true, &pending
	}

	return aggregate, false, nil
}
