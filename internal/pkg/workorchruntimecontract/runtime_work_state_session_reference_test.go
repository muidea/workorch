package workorchruntimecontract

import (
	"fmt"
	"reflect"
)

// Original complete state validator before compiler session reuse.
func referenceWorkStateCompilerSession(definition RuntimeDefinitionContext, facts RuntimeFacts, ledger RuntimeImplementationWorkLedger, semantic RuntimeSemanticPlanningLedger, active *RuntimeDispatchRecord, completed []RuntimeDispatchRecord, receipts []RuntimeOperationReceipt, governance []RuntimeOperationGovernanceBinding, budget RuntimeExecutionBudgetLedger) error {
	if preview := ledger.ScopePreview; preview != nil {
		previewSources := RuntimeImplementationWorkScopeSources{WorkspaceID: facts.WorkspaceID, RunID: facts.RunID, AuthoritySnapshotID: preview.Request.AuthoritySnapshotID, Seed: facts.DefinitionSeed, Focuses: facts.DefinitionFocuses, Profiles: facts.Activation.ExecutionContract.ProfileContracts, CoverageWorkItemID: preview.Request.CoverageWorkItemID, ManifestBinding: preview.Request.ManifestBinding, InputRevision: preview.Request.InputRevision}
		if err := referenceWorkScopeAgainstSources(preview.Request, previewSources); err != nil {
			return err
		}
		if preview.Observation != nil {
			if err := preview.Observation.ValidateForRequest(preview.Request); err != nil {
				return err
			}
		}
		if facts.Resources.Manifest == nil || facts.Resources.Manifest.Revision != preview.Request.ManifestBinding.Manifest.Revision {
			return fmt.Errorf("implementation purpose preview requires current owner manifest")
		}
	}
	seenChoices := map[string]bool{}
	for choiceIndex, choice := range ledger.PurposeChoices {
		if choice.Purpose != RuntimeImplementationWorkPurposeEffect && choice.Purpose != RuntimeImplementationWorkPurposeTerminal && choice.Purpose != RuntimeImplementationWorkPurposeStalled && choice.Purpose != RuntimeImplementationWorkPurposeInconclusive || seenChoices[choice.SemanticManifestHash] {
			return fmt.Errorf("implementation purpose choice is invalid or duplicated")
		}
		seenChoices[choice.SemanticManifestHash] = true
		matches := 0
		for _, history := range semantic.AllHistory() {
			snapshot := history.Snapshot
			if history.Reason != RuntimeSemanticPlanningRetirementImplementationPurpose || snapshot.Manifest == nil || snapshot.CoverageOrderDocument == nil || snapshot.Manifest.Hash != choice.SemanticManifestHash || snapshot.LogicalRequestID != choice.LogicalRequestID || snapshot.DocumentHash != choice.DocumentHash || StableRuntimeSemanticPlanDocumentHash(*snapshot.CoverageOrderDocument) != choice.DocumentHash || snapshot.CoverageOrderDocument.ImplementationPurpose != choice.Purpose {
				continue
			}
			if len(snapshot.Manifest.ProofObligations) != 1 || snapshot.Manifest.ProofObligations[0].ImplementationWork == nil {
				return fmt.Errorf("implementation purpose choice has no original one-CWI manifest")
			}
			work := snapshot.Manifest.ProofObligations[0].ImplementationWork
			prefixRounds := []RuntimeImplementationWorkRound{}
			for _, prior := range ledger.Rounds {
				if prior.CoverageWorkItemID == choice.CoverageWorkItemID && prior.Ordinal < work.Ordinal {
					prefixRounds = append(prefixRounds, prior)
				}
			}
			prefixReopens := []RuntimeImplementationWorkReopen{}
			for _, reopen := range ledger.Reopens {
				if reopen.AfterPurposeChoiceCount <= choiceIndex {
					prefixReopens = append(prefixReopens, reopen)
				}
			}
			previewSource := RuntimeImplementationWorkScopePreview{Request: work.Scope.Request, Observation: &work.Scope}
			expectedManifest, compileErr := referenceWorkPurposeCompiler(facts.WorkspaceID, facts.RunID, definition, facts.DefinitionSeed, facts.DefinitionFocuses, facts.Activation.ExecutionContract, work.MutationInputCatalogs, previewSource, prefixRounds, ledger.PurposeChoices[:choiceIndex], prefixReopens)
			if compileErr != nil {
				return compileErr
			}
			expectedManifest.InputReviewInformation = snapshot.Manifest.InputReviewInformation
			expectedManifest.ImplementationWorkInformation = snapshot.Manifest.ImplementationWorkInformation
			expectedManifest.Hash = StableRuntimeSemanticPlanManifestHash(expectedManifest)
			if !reflect.DeepEqual(expectedManifest, *snapshot.Manifest) {
				return fmt.Errorf("implementation purpose vocabulary differs from independent prior collective receipts")
			}
			if !work.PurposeChoiceOnly || work.Scope.Request.RequestID != choice.ScopeRequestID || work.Scope.Request.CoverageWorkItemID != choice.CoverageWorkItemID || choice.Purpose == RuntimeImplementationWorkPurposeEffect && !work.EffectAvailable || choice.Purpose == RuntimeImplementationWorkPurposeStalled && (work.EffectAvailable || !work.RepeatedStateExhausted()) {
				return fmt.Errorf("implementation purpose choice differs from original vocabulary")
			}
			choiceScopeSources := RuntimeImplementationWorkScopeSources{WorkspaceID: facts.WorkspaceID, RunID: facts.RunID, AuthoritySnapshotID: work.Scope.Request.AuthoritySnapshotID, Seed: facts.DefinitionSeed, Focuses: facts.DefinitionFocuses, Profiles: facts.Activation.ExecutionContract.ProfileContracts, CoverageWorkItemID: work.Scope.Request.CoverageWorkItemID, ManifestBinding: work.Scope.Request.ManifestBinding, InputRevision: work.Scope.Request.InputRevision}
			if err := referenceWorkScopeAgainstSources(work.Scope.Request, choiceScopeSources); err != nil {
				return err
			}
			validated, err := validateRuntimeSemanticPlanManifestInSession(*snapshot.Manifest, newRuntimeSemanticValidationSession())
			if err != nil {
				return err
			}
			if err := validateRuntimeSemanticPlanDocumentAgainstValidatedManifest(*snapshot.CoverageOrderDocument, validated); err != nil {
				return err
			}
			if failure := RuntimeImplementationWorkObservationFailure(choice, snapshot.CoverageOrderDocument.ImplementationIntent); failure != nil {
				if facts.Failure == nil || facts.Failure.Class != failure.Class || facts.Failure.Code != failure.Code || facts.Failure.Signature != failure.Signature || facts.Failure.Message != failure.Message || !runtimeRawEqual(facts.Failure.OriginalDiagnostic, failure.OriginalDiagnostic) {
					return fmt.Errorf("implementation observation lacks its original failure authority")
				}
			}
			matches++
		}
		if matches != 1 {
			return fmt.Errorf("implementation purpose choice has no unique original accepted order")
		}
	}
	if err := validateRuntimeImplementationWorkReopens(facts, ledger, nil); err != nil {
		return err
	}
	if len(ledger.Rounds) == 0 {
		if active != nil && active.ImplementationWorkCommitment != nil {
			return fmt.Errorf("implementation dispatch has no private round ledger")
		}
		for _, dispatch := range completed {
			if dispatch.ImplementationWorkCommitment != nil {
				return fmt.Errorf("historical implementation dispatch has no private round ledger")
			}
		}
		return nil
	}
	sources := RuntimeImplementationWorkLedgerSources{WorkspaceID: facts.WorkspaceID, RunID: facts.RunID, StartupInputHash: definition.StartupInputHash,
		Seed: facts.DefinitionSeed, Focuses: facts.DefinitionFocuses, Profiles: facts.Activation.ExecutionContract.ProfileContracts}
	dispatches := append([]RuntimeDispatchRecord(nil), completed...)
	if active != nil {
		dispatches = append(dispatches, *active)
	}
	joined := map[string]bool{}
	outstanding := 0
	for _, round := range ledger.Rounds {
		choiceMatches := 0
		for _, choice := range ledger.PurposeChoices {
			if choice.Purpose == RuntimeImplementationWorkPurposeEffect && choice.CoverageWorkItemID == round.CoverageWorkItemID && choice.ScopeRequestID == round.ScopeRequest.RequestID {
				choiceMatches++
			}
		}
		if choiceMatches != 1 {
			return fmt.Errorf("implementation effect round requires unique accepted original purpose choice")
		}
		if round.CompletedReceiptSetHash == "" && round.FailedReceiptHash == "" {
			outstanding++
		}
		if round.WorkingBinding != nil {
			intent, err := ResolveRuntimeImplementationWorkIntent(round, semantic)
			if err != nil {
				return err
			}
			if !sameImplementationIntentBinding(intent, round.WorkingBinding.IntentBinding) {
				return fmt.Errorf("working intent differs from unique accepted purpose source")
			}
			if err := ValidateRuntimeImplementationWorkingBindingSemanticSource(round, semantic); err != nil {
				return err
			}
		}
		if round.DispatchID == "" {
			if facts.Resources.Manifest == nil || facts.Resources.Manifest.Revision != round.ScopeRequest.ManifestBinding.Manifest.Revision {
				return fmt.Errorf("implementation work scope reservation has no current workspace manifest")
			}
			matches := 0
			for _, observation := range facts.Resources.PrerequisiteObservations {
				if observation.PrerequisiteID == round.ScopeRequest.ManifestBinding.Observation.PrerequisiteID && observation.ObservationID == round.ScopeRequest.ManifestBinding.Observation.ObservationID && observation.OwnerModuleID == round.ScopeRequest.Policy.OwnerModuleID && observation.ContentHash == facts.Resources.Manifest.Revision {
					matches++
				}
			}
			if matches != 1 {
				return fmt.Errorf("implementation work scope reservation has no unique current owner observation")
			}
			continue
		}
		for i, sourceID := range round.GovernanceDispatchIDs {
			nextID := round.DispatchID
			if i+1 < len(round.GovernanceDispatchIDs) {
				nextID = round.GovernanceDispatchIDs[i+1]
			}
			var source, next RuntimeDispatchRecord
			sourceMatches, nextMatches := 0, 0
			for _, dispatch := range dispatches {
				if dispatch.ID == sourceID {
					source, sourceMatches = dispatch, sourceMatches+1
				}
				if dispatch.ID == nextID {
					next, nextMatches = dispatch, nextMatches+1
				}
			}
			if sourceMatches != 1 || nextMatches != 1 || source.State != RuntimeDispatchStateCommitted || !runtimeImplementationWorkCommitmentsEqual(source.ImplementationWorkCommitment, next.ImplementationWorkCommitment) {
				return fmt.Errorf("implementation governance history lost immutable work purpose")
			}
			grants := 0
			for _, binding := range governance {
				if binding.OperationDispatchID == sourceID && binding.State == RuntimeOperationGovernanceBindingGranted && binding.Grant != nil && binding.Grant.ResumeDispatchID == nextID && runtimeGovernanceResumeAdmissionInheritsAuthorityCommitments(binding, next, dispatches) {
					grants++
				}
			}
			if grants != 1 {
				return fmt.Errorf("implementation governance history requires one exact authorized continuation")
			}
			joined[sourceID] = true
		}
		matches := 0
		for _, dispatch := range dispatches {
			if dispatch.ID != round.DispatchID {
				continue
			}
			matches++
			if err := ValidateRuntimeImplementationWorkDispatchCommitment(dispatch); err != nil {
				return err
			}
			preDispatch := round.Clone()
			preDispatch.DispatchID, preDispatch.DispatchAuthorityHash, preDispatch.CompletedReceiptSetHash, preDispatch.FailedReceiptHash = "", "", "", ""
			preDispatch.ReceiptDisposition = ""
			preDispatch.GovernanceReceiptHash, preDispatch.GovernanceDispatchIDs = "", nil
			preDispatch.OutcomeUnknownExecutionKey, preDispatch.OutcomeUnknownFence = "", 0
			preDispatch.Hash = StableRuntimeImplementationWorkRoundHash(preDispatch)
			if !reflect.DeepEqual(dispatch.ImplementationWorkCommitment, &preDispatch) || round.DispatchAuthorityHash != dispatch.DispatchAuthorityHash || dispatch.DispatchAuthorityHash != StableRuntimeDispatchAuthorityHash(dispatch) {
				return fmt.Errorf("implementation round differs from original pre-dispatch commitment")
			}
			joined[dispatch.ID] = true
			{
				for _, execution := range dispatch.OperationExecutions {
					if execution.State != OperationExecutionEvidenceCommitted {
						continue
					}
					for _, fact := range facts.Evidence.Accepted {
						if fact.ID != execution.EvidenceFactID {
							continue
						}
						receipt, found := RuntimeOperationReceiptForExecutionKeyFence(receipts, execution.ExecutionKey, execution.Fence)
						if !found {
							return fmt.Errorf("implementation work committed evidence lost its resource chain receipt")
						}
						disposition, err := RuntimeImplementationWorkDispositionForDispatchReceipt(round, dispatch, receipts, facts, governance, receipt)
						if err != nil {
							return err
						}
						if disposition != "" {
							return fmt.Errorf("implementation work committed evidence has invalid resource chain")
						}
					}
				}
			}
			if round.CompletedReceiptSetHash != "" {
				if dispatch.State != RuntimeDispatchStateCommitted {
					return fmt.Errorf("implementation completion requires committed original dispatch")
				}
				members, err := RuntimeImplementationWorkReceiptMembers(dispatch, receipts, facts, governance)
				if err != nil {
					return err
				}
				sources.ReceiptSets = append(sources.ReceiptSets, RuntimeImplementationWorkReceiptSet{DispatchID: dispatch.ID, Members: members})
			} else if round.FailedReceiptHash != "" {
				governanceClosure := round.ReceiptDisposition == RuntimeImplementationWorkReceiptGovernance
				if governanceClosure && dispatch.State != RuntimeDispatchStateCommitted || !governanceClosure && (dispatch.State != RuntimeDispatchStateInvalidated || facts.Failure == nil || facts.Failure.Code != "implementation_work_"+string(round.ReceiptDisposition)) {
					return fmt.Errorf("closed implementation round needs original dispatch and exact typed disposition")
				}
				if governanceClosure {
					governanceSources := 0
					for _, execution := range dispatch.OperationExecutions {
						for _, receipt := range receipts {
							if execution.OwnerReceiptHash == round.FailedReceiptHash && receipt.ExecutionKey == execution.ExecutionKey && receipt.Fence == execution.Fence && receipt.OperationID == execution.OperationID && receipt.Outcome == RuntimeOperationOutcomeGovernanceRequired && receipt.Governance != nil && StableRuntimeOperationReceiptHash(receipt) == round.FailedReceiptHash {
								governanceSources++
							}
						}
					}
					if governanceSources != 1 {
						return fmt.Errorf("implementation governance closure requires exact original owner requirement")
					}
				}
				closedMatches := 0
				for _, execution := range dispatch.OperationExecutions {
					if execution.OwnerReceiptHash != round.FailedReceiptHash {
						continue
					}
					originalReceiptMatches := 0
					for _, receipt := range receipts {
						if receipt.ExecutionKey == execution.ExecutionKey && receipt.Fence == execution.Fence && receipt.OperationID == execution.OperationID && StableRuntimeOperationReceiptHash(receipt) == round.FailedReceiptHash && execution.OwnerReceiptRef == "runtime-receipt/"+receipt.ExecutionKey {
							disposition, err := RuntimeImplementationWorkDispositionForDispatchReceipt(round, dispatch, receipts, facts, governance, receipt)
							if err != nil {
								return err
							}
							if disposition == round.ReceiptDisposition {
								originalReceiptMatches++
							}
						}
					}
					if originalReceiptMatches != 1 {
						return fmt.Errorf("closed implementation round has no unique original receipt/key/fence/outcome")
					}
					if execution.State == OperationExecutionOwnerCommitted {
						if execution.EvidenceFactID != "" || execution.EvidenceFactHash != "" {
							return fmt.Errorf("dedicated implementation disposition cannot claim ordinary evidence")
						}
						closedMatches++
						continue
					}
					if round.ReceiptDisposition != RuntimeImplementationWorkReceiptRejected || execution.State != OperationExecutionEvidenceCommitted {
						return fmt.Errorf("ordinary rejected implementation effect requires original evidence-committed execution")
					}
					for _, fact := range facts.Evidence.Rejected {
						if fact.ID == execution.EvidenceFactID && StableRuntimeEvidenceFactHash(fact) == execution.EvidenceFactHash && fact.DispatchID == dispatch.ID && fact.OperationID == execution.OperationID && len(fact.BindingRefs) == 0 && len(fact.CoverageWorkItemIDs) == 0 && fact.Validation == nil {
							closedMatches++
						}
					}
				}
				if closedMatches != 1 {
					return fmt.Errorf("closed implementation round has no exact no-credit disposition source")
				}
			} else if round.OutcomeUnknownExecutionKey != "" {
				if dispatch.State != RuntimeDispatchStateInvalidated || facts.Failure == nil || facts.Failure.Class != FailureClassOperationOutcomeUnknown || facts.Failure.Code != "implementation_work_outcome_unknown" {
					return fmt.Errorf("implementation unknown physical claim requires bounded original failure disposition")
				}
				matches := 0
				for _, execution := range dispatch.OperationExecutions {
					if execution.ExecutionKey != round.OutcomeUnknownExecutionKey || execution.Fence != round.OutcomeUnknownFence {
						continue
					}
					if err := execution.Validate(); err != nil {
						return err
					}
					receiptMatches := 0
					for _, receipt := range receipts {
						if receipt.ExecutionKey != execution.ExecutionKey || receipt.Fence != execution.Fence {
							continue
						}
						receiptMatches++
						if err := receipt.Validate(); err != nil {
							return err
						}
						if execution.State != OperationExecutionOwnerCommitted || receipt.OperationID != execution.OperationID || execution.OwnerReceiptRef != "runtime-receipt/"+receipt.ExecutionKey || execution.OwnerReceiptHash != StableRuntimeOperationReceiptHash(receipt) {
							return fmt.Errorf("implementation late-known receipt lost original no-credit execution source")
						}
						operationMatches := 0
						for _, operation := range runtimeCandidateAdmissionOperations(dispatch.Candidate) {
							if operation.ID == execution.OperationID && sameRuntimeStringSet(receipt.TargetRefs, operation.TargetRefs) {
								operationMatches++
							}
						}
						if operationMatches != 1 {
							return fmt.Errorf("implementation late-known receipt lost original sealed targets")
						}
					}
					if receiptMatches > 1 || receiptMatches == 0 && execution.State != OperationExecutionOutcomeUnknown {
						return fmt.Errorf("implementation unknown claim requires absent receipt or unique archived late-known receipt")
					}
					if err := validateImplementationWorkUnknownConsumption(dispatch, execution, budget); err != nil {
						return err
					}
					matches++
				}
				if matches != 1 {
					return fmt.Errorf("implementation unknown physical claim has no original execution")
				}
			} else if round.GovernanceReceiptHash != "" {
				if dispatch.State != RuntimeDispatchStateCommitted {
					return fmt.Errorf("implementation suspension requires original governance-committed dispatch")
				}
				matches := 0
				for _, execution := range dispatch.OperationExecutions {
					for _, receipt := range receipts {
						if execution.State == OperationExecutionOwnerCommitted && execution.OwnerReceiptHash == round.GovernanceReceiptHash && receipt.ExecutionKey == execution.ExecutionKey && receipt.Fence == execution.Fence && receipt.OperationID == execution.OperationID && receipt.Outcome == RuntimeOperationOutcomeGovernanceRequired && receipt.Governance != nil && StableRuntimeOperationReceiptHash(receipt) == round.GovernanceReceiptHash {
							matches++
						}
					}
				}
				if matches != 1 {
					return fmt.Errorf("implementation suspension has no unique original governance receipt")
				}
				bindings := 0
				for _, binding := range governance {
					if binding.OperationDispatchID == dispatch.ID && binding.GovernanceReceiptHash == round.GovernanceReceiptHash {
						bindings++
					}
				}
				if bindings != 1 {
					return fmt.Errorf("implementation suspension has no exact governance binding")
				}
			} else if dispatch.State != RuntimeDispatchStateSealed {
				// Budget admission may stop a sealed operation before any physical
				// claim. Retain its original uncompleted round and invalidated
				// dispatch as audit facts; do not manufacture a receipt or credit.
				remaining, budgetErr := RuntimeBudgetRemaining(budget, RuntimeBudgetDimensionCapabilityOperation)
				if dispatch.State != RuntimeDispatchStateInvalidated || len(dispatch.OperationExecutions) == 0 || facts.Failure == nil || facts.Failure.Class != FailureClassExecutionBudgetExhausted || budgetErr != nil || remaining != 0 {
					return fmt.Errorf("unsettled implementation round cannot hide a closed dispatch")
				}
				for _, execution := range dispatch.OperationExecutions {
					if execution.State != OperationExecutionSealed || execution.Validate() != nil {
						return fmt.Errorf("budget-stopped implementation dispatch must have no physical claim")
					}
					for _, receipt := range receipts {
						if receipt.ExecutionKey == execution.ExecutionKey {
							return fmt.Errorf("budget-stopped implementation dispatch cannot hide an owner receipt")
						}
					}
				}
			}
		}
		if matches != 1 {
			return fmt.Errorf("implementation round has no unique original dispatch")
		}
	}
	if outstanding > 1 {
		return fmt.Errorf("implementation work ledger has multiple outstanding rounds")
	}
	for _, dispatch := range dispatches {
		if dispatch.ImplementationWorkCommitment != nil && !joined[dispatch.ID] {
			return fmt.Errorf("implementation dispatch is not joined to private round ledger")
		}
	}
	return referenceWorkLedgerBeforeScopeSession(ledger, sources)
}
