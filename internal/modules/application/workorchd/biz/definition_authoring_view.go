package biz

import (
	"context"
	"slices"

	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/governanceports"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/specifications"
	governancemodel "github.com/muidea/workorch/internal/modules/kernel/governance/pkg/models"
	"github.com/muidea/workorch/internal/modules/kernel/workspace/pkg/definitionadmission"
	workspaceevents "github.com/muidea/workorch/internal/modules/kernel/workspace/pkg/events"
	workspace "github.com/muidea/workorch/internal/modules/kernel/workspace/pkg/models"
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/definitionconfiguration"
	"github.com/muidea/workorch/internal/pkg/workorchdefinitioncontract"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

func (b *Biz) ReadDefinitionAuthoringView(ctx context.Context, id common.WorkspaceID) (workorchdefinitioncontract.DefinitionAuthoringView, error) {
	view, err := b.QueryDefinitionAuthoring(ctx, workspaceevents.QueryDefinitionAuthoringCommand{WorkspaceID: id})
	if err != nil {
		return workorchdefinitioncontract.DefinitionAuthoringView{}, err
	}
	result, err := definitionAuthoringView(view)
	if err != nil {
		return workorchdefinitioncontract.DefinitionAuthoringView{}, err
	}
	if view.AdmissionCandidate != nil && view.AdmissionResult != nil && view.AdmissionResult.Disposition == workspace.DefinitionAdmissionClarificationRequired {
		binding := workspaceevents.DefinitionAdmissionClarificationBinding{Candidate: *view.AdmissionCandidate, AdmissionResult: *view.AdmissionResult}
		identity, err := binding.DecisionRequestIdentity()
		if err != nil {
			return workorchdefinitioncontract.DefinitionAuthoringView{}, common.ErrConflict
		}
		ticket, err := governanceports.ReadDecisionTicket(common.ContextWithRuntimeWorkspaceID(ctx, id), b.EventHub(), identity.TicketID)
		if err != nil {
			return result, nil // Workspace candidate remains queryable while Decision is unavailable.
		}
		if authoringTicketDeliveryComplete(ticket) && ticket.ID == identity.TicketID && ticket.WorkspaceID == id && ticket.RunID == "" && ticket.DefinitionClarification.Class == governancemodel.DefinitionClarificationWorkspacePreSeal && ticket.DefinitionClarification.OpenBindingHash == identity.BindingHash() && ticket.DefinitionClarification.CandidateID == identity.CandidateID && ticket.DefinitionClarification.CandidateRevision == identity.CandidateRevision && ticket.DefinitionClarification.CandidateHash == identity.CandidateHash && ticket.DefinitionClarification.ViolationOrGapCode == string(identity.ViolationCode) && ticket.DefinitionClarification.CanonicalSignatureVersion == identity.CanonicalSignatureVersion && ticket.DefinitionClarification.CanonicalSignature == identity.CanonicalSignature && ticket.DefinitionClarification.CanonicalSignatureHash == identity.CanonicalSignatureHash && ticket.DefinitionClarification.RequiredActionKind == identity.RequiredActionKind && slices.Equal(ticket.DefinitionClarification.OffendingRefs, identity.OffendingRefs) {
			result.BlockingTicketID = string(identity.TicketID)
		}
	}
	return result, nil
}

// A persisted ticket without its owner delivery marker is still a recoverable
// cut, not completed delivery. GET never repairs that cut. Retired or partially
// resolved tickets cannot be advertised as the current open blocker either.
func authoringTicketDeliveryComplete(ticket *governancemodel.Ticket) bool {
	if ticket == nil || ticket.DefinitionClarification == nil || ticket.CreatedNotificationPublishedAt == "" || ticket.State != common.DecisionTicketStateOpen || ticket.StepID != "" || ticket.ResolvedAt != "" || ticket.ResolvedBy != "" || ticket.ResolutionNotificationPublishedAt != "" {
		return false
	}
	binding := ticket.DefinitionClarification
	return binding.ResolutionID == "" && binding.ResolutionBindingHash == "" && binding.ResolutionCandidateID == "" && binding.ResolutionCandidateRevision == 0 && binding.ResolutionCandidateHash == "" && binding.AdmissionResultHash == "" && binding.DefinitionRevision == "" && binding.StartupInputHash == "" && binding.ReplacementIntentID == "" && binding.ReplacementIntentHash == "" && binding.SuccessorDefinitionRevision == "" && binding.SuccessorStartupInputHash == ""
}

// 展示只复用纯声明检查，不生成确认身份、binding 或 credit；owner 仍独立校验。
func authoringViewVerificationApplicable(derivation workspace.DefinitionDerivationRequest, specification workspace.GoalSpecification, items []workspace.DefinitionCandidateItem) bool {
	bindings, err := definitionconfiguration.CompileAuthoring(derivation)
	return err == nil && definitionadmission.ValidateAuthoringVerificationApplicability(specification, items, bindings.ProfileContracts, workspace.DefinitionCandidateItem{CandidateItemRef: specification.GoalItemRef, Text: derivation.Input.GoalText}) == nil
}

func authoringDiagnosticMetadata(d *workspace.DefinitionAuthoringDiagnostic) *workorchdefinitioncontract.DefinitionAuthoringDiagnosticMetadata {
	if d == nil {
		return nil
	}
	return &workorchdefinitioncontract.DefinitionAuthoringDiagnosticMetadata{ParseError: d.ParseError, ParseErrorSHA256: d.ParseErrorSHA256, ParseErrorBytes: d.ParseErrorBytes, ParseErrorSaved: d.ParseErrorSaved, PayloadSHA256: d.PayloadSHA256, PayloadBytes: d.PayloadBytes, PayloadSaved: d.PayloadSaved, NotSavedReason: d.NotSavedReason, ProviderCode: d.ProviderCode, ProviderFailureClass: d.ProviderFailureClass, ProviderDocument: authoringProviderObservationMetadata(d.ProviderDocument), ProviderWire: authoringProviderObservationMetadata(d.ProviderWire), ProviderCause: authoringProviderObservationMetadata(d.ProviderCause)}
}

func definitionAuthoringView(view workspaceevents.QueryDefinitionAuthoringResult) (workorchdefinitioncontract.DefinitionAuthoringView, error) {
	if view.ValidateFor(workspaceevents.QueryDefinitionAuthoringCommand{WorkspaceID: view.WorkspaceID}) != nil {
		return workorchdefinitioncontract.DefinitionAuthoringView{}, common.ErrConflict
	}
	result := workorchdefinitioncontract.DefinitionAuthoringView{WorkspaceID: string(view.WorkspaceID), WorkspaceRevision: view.WorkspaceRevision, State: "workspace_created", TemplateCurrent: view.CurrentTemplateAvailable}
	result.Title, result.Description, result.DeliverableDirectory = view.Title, view.Description, view.DeliverableDirectory
	if c := view.Creation; c != nil {
		result.Creation = &workorchdefinitioncontract.DefinitionAuthoringCreationStatus{RequestID: c.RequestID, InputHash: c.InputHash, DirectoryPrepared: c.DirectoryPrepared}
		if r := c.Replay; r != nil {
			result.Creation.Replay = &workorchdefinitioncontract.DefinitionAuthoringCreate{RequestID: r.RequestID, Title: r.Title, Description: r.Description, TemplateID: r.Input.TemplateID, DeliverableDirectory: r.DeliverableDirectory, Input: workorchdefinitioncontract.DefinitionAuthoringInput{GoalText: r.Input.GoalText, AcceptanceRequirements: slices.Clone(r.Input.AcceptanceRequirements), ResourceRefs: slices.Clone(r.Input.ResourceRefs)}}
		}
	}
	if view.Record == nil {
		return result, nil
	}
	recordModel, err := view.Record.Model()
	if err != nil {
		return workorchdefinitioncontract.DefinitionAuthoringView{}, err
	}
	record := &recordModel
	input := record.Input.Normalized()
	result.Input = &workorchdefinitioncontract.DefinitionAuthoringInput{GoalText: input.GoalText, AcceptanceRequirements: input.AcceptanceRequirements, ResourceRefs: input.ResourceRefs}
	result.InputHash = record.InputHash
	result.InputRevision = input.Revision
	result.TemplateID = input.TemplateID
	result.TemplateSnapshotHash = record.TemplateSnapshotHash
	result.TemplateCurrent = view.CurrentTemplateAvailable
	result.State = "draft"
	var derivation *workspace.DefinitionDerivationRequest
	var matchingDerivations []*workspace.DefinitionDerivationRequest
	selectedPermit := ""
	if view.Confirmation != nil {
		selectedPermit = view.Confirmation.DerivationPermitID
	}
	for n := range record.DerivationRequests {
		request := &record.DerivationRequests[n]
		if request.Input.InputHash() != record.InputHash || workspace.WorkspaceTemplateSnapshotHash(&request.Template) != record.TemplateSnapshotHash {
			continue
		}
		matchingDerivations = append(matchingDerivations, request)
		if selectedPermit != "" {
			if request.PermitID == selectedPermit {
				derivation = request
			}
		} else {
			derivation = request
		}
	}
	if derivation != nil {
		result.DerivationPermitID = derivation.PermitID
		result.DerivationRequestID, result.ProviderBindingHash, result.ResourceSnapshotHash = derivation.RequestID, derivation.ProviderBindingHash, derivation.ResourceSnapshotHash
		result.State = "deriving"
		for _, resource := range derivation.Resources {
			result.Resources = append(result.Resources, workorchdefinitioncontract.DefinitionAuthoringResource{Ref: resource.Ref, SnapshotHash: resource.ContentHash})
		}
		appendDerivationRequests := func() {
			for _, dReq := range matchingDerivations {
				state := "outcome_unresolved"
				if dReq.FailureCode != "" {
					state = "failed"
				} else if dReq.Proposal != nil {
					state = "completed"
				}
				result.Requests = append(result.Requests, workorchdefinitioncontract.DefinitionAuthoringRequestState{
					PermitID: dReq.PermitID, Phase: "derivation", State: state,
					FailureCode: dReq.FailureCode, Diagnostic: authoringDiagnosticMetadata(dReq.Diagnostic),
				})
			}
		}
		switch {
		case derivation.FailureCode != "":
			appendDerivationRequests()
			if _, retryable := record.DerivationRetryOrdinalForCurrent(); retryable {
				result.State = "deriving"
			} else {
				result.State = "failed"
			}
		case derivation.Proposal == nil:
			appendDerivationRequests()
			result.State = "outcome_unresolved"
		default:
			for _, dReq := range matchingDerivations {
				if dReq.FailureCode != "" {
					result.Requests = append(result.Requests, workorchdefinitioncontract.DefinitionAuthoringRequestState{
						PermitID: dReq.PermitID, Phase: "derivation", State: "failed",
						FailureCode: dReq.FailureCode, Diagnostic: authoringDiagnosticMetadata(dReq.Diagnostic),
					})
				}
			}
			result.State = "derived"
			items, err := derivation.Proposal.CandidateItems(derivation.Input, &derivation.Template)
			if err != nil {
				return workorchdefinitioncontract.DefinitionAuthoringView{}, err
			}
			proposal := workorchdefinitioncontract.DefinitionAuthoringProposal{GoalText: input.GoalText, DerivationPermitID: derivation.PermitID}
			for _, item := range items {
				proposal.Items = append(proposal.Items, workorchdefinitioncontract.DefinitionAuthoringItem{Ref: item.CandidateItemRef, Text: item.Text, SourceKind: authoringItemSourceKind(item.CandidateItemRef)})
			}
			bindings, err := definitionconfiguration.CompileAuthoring(*derivation)
			if err != nil {
				return workorchdefinitioncontract.DefinitionAuthoringView{}, err
			}
			required, err := runtimecontract.RequiredRuntimeEvidencePurposes(bindings.ProfileContracts)
			if err != nil {
				return workorchdefinitioncontract.DefinitionAuthoringView{}, err
			}
			for _, r := range required {
				proposal.RequiredEvidencePurposes = append(proposal.RequiredEvidencePurposes, workorchdefinitioncontract.DefinitionAuthoringEvidencePurposeMapping{ContractRef: r.ContractRef, HistoricalItemRef: r.HistoricalItemRef, HistoricalProfileID: r.HistoricalProfileID, HistoricalDeliverableID: r.HistoricalDeliverableID, HistoricalProfileHash: r.HistoricalProfileHash, HistoricalText: r.HistoricalText})
			}
			var spec *workspace.GoalSpecification
			for _, request := range record.SpecificationRequests {
				if request.DerivationPermitID != derivation.PermitID {
					continue
				}
				state := "outcome_unresolved"
				if request.FailureCode != "" {
					state = "failed"
				} else if request.Proposal != nil || request.Review != nil {
					state = "completed"
				}
				requestState := workorchdefinitioncontract.DefinitionAuthoringRequestState{PermitID: request.PermitID, Phase: string(request.Phase), ReviewKind: request.ReviewKind, State: state, FailureCode: request.FailureCode}
				requestState.PreviousProposalHash, requestState.FeedbackHash = request.PreviousProposalHash, request.FeedbackHash
				requestState.Diagnostic = authoringDiagnosticMetadata(request.Diagnostic)
				requestState.RequestID, requestState.ProviderBindingHash, requestState.ProposalHash = request.RequestID, request.ProviderBindingHash, request.ProposalHash
				result.Requests = append(result.Requests, requestState)
				if request.Proposal != nil {
					copy := request.Proposal.Clone()
					spec = &copy
				}
			}
			_, propFailed, propUnresolved, propRetryable, propErr := record.SettledProposalState(derivation.PermitID)
			if propErr != nil {
				return workorchdefinitioncontract.DefinitionAuthoringView{}, common.ErrConflict
			}
			if spec == nil {
				if propUnresolved {
					result.State = "outcome_unresolved"
				} else if propFailed != nil {
					if propRetryable {
						result.State = "derived"
					} else {
						result.State = "failed"
					}
				}
			}
			if spec != nil {
				proposal.Version, proposal.GoalItemRef, proposal.GoalTextHash = spec.Version, spec.GoalItemRef, spec.GoalTextHash
				for _, dimension := range spec.Dimensions {
					proposal.Dimensions = append(proposal.Dimensions, workorchdefinitioncontract.DefinitionAuthoringDimension{ID: dimension.ID, Required: dimension.Required, Activated: dimension.Activated, ResourceIDs: slices.Clone(dimension.ResourceIDs)})
				}
				for _, requirement := range spec.Requirements {
					proposal.Requirements = append(proposal.Requirements, workorchdefinitioncontract.DefinitionAuthoringRequirement{ID: requirement.ID, DimensionID: requirement.DimensionID, Required: requirement.Required, SourceKind: requirement.SourceKind, SourceItemRefs: slices.Clone(requirement.SourceItemRefs), ResourceIDs: slices.Clone(requirement.ResourceIDs), Text: requirement.Text})
				}
				for _, obligation := range spec.Obligations {
					proposal.Obligations = append(proposal.Obligations, workorchdefinitioncontract.DefinitionAuthoringObligation{ID: obligation.ID, RequirementID: obligation.RequirementID, DoDItemRefs: slices.Clone(obligation.DoDItemRefs), Text: obligation.Text})
				}
				proposal.ProposalHash = spec.ContentHash()
				latest := record.LatestSpecificationRequest(derivation.PermitID)
				for _, source := range record.SpecificationRequests {
					if source.Proposal != nil && source.Proposal.ContentHash() == proposal.ProposalHash {
						proposal.PreviousProposalHash, proposal.FeedbackHash = source.PreviousProposalHash, source.FeedbackHash
					}
				}
				for _, decision := range spec.DesignDecisions {
					proposal.DesignDecisions = append(proposal.DesignDecisions, workorchdefinitioncontract.DefinitionAuthoringDesignDecision{CandidateItemRef: decision.CandidateItemRef, Decision: decision.Decision, VerificationBasis: decision.VerificationBasis})
				}
				for n := range proposal.RequiredEvidencePurposes {
					for _, m := range spec.EvidencePurposeMappings {
						if m.HistoricalItemRef == proposal.RequiredEvidencePurposes[n].HistoricalItemRef {
							proposal.RequiredEvidencePurposes[n].AcceptanceItemRef = m.AcceptanceItemRef
						}
					}
				}
				for _, mapping := range spec.EvidencePurposeMappings {
					proposal.EvidencePurposeMappings = append(proposal.EvidencePurposeMappings, workorchdefinitioncontract.DefinitionAuthoringEvidencePurposeMapping{ContractRef: mapping.ContractRef, HistoricalItemRef: mapping.HistoricalItemRef, AcceptanceItemRef: mapping.AcceptanceItemRef, HistoricalProfileID: mapping.HistoricalProfileID, HistoricalDeliverableID: mapping.HistoricalDeliverableID, HistoricalProfileHash: mapping.HistoricalProfileHash, HistoricalText: mapping.HistoricalText})
				}
				for _, mapping := range spec.ExecutionProofMappings {
					proposal.ExecutionProofMappings = append(proposal.ExecutionProofMappings, workorchdefinitioncontract.DefinitionAuthoringExecutionProofMapping{ContractRef: mapping.ContractRef, ConsumerItemRef: mapping.ConsumerItemRef, RuleRef: mapping.RuleRef, SourceItemRef: mapping.SourceItemRef, ConsumerGoalText: mapping.ConsumerGoalText})
				}
				for _, resource := range spec.Resources {
					proposal.Resources = append(proposal.Resources, workorchdefinitioncontract.DefinitionAuthoringResource{ID: resource.ID, Ref: resource.Ref, SnapshotHash: resource.SnapshotHash, Required: resource.Required, Available: resource.Available})
				}
				for _, verification := range spec.Verifications {
					proposal.Verifications = append(proposal.Verifications, workorchdefinitioncontract.DefinitionAuthoringVerification{ID: verification.ID, ObligationID: verification.ObligationID, Declaration: verification.Declaration, Status: verification.Status, ProfileID: verification.ProfileID, EvidenceRequirementID: verification.EvidenceRequirementID, Scope: verification.Scope})
				}
				result.State = "reviewing"
				reviewBlocked := false
				reviewFailed := false
				reviewUnresolved := false
				for _, request := range record.SpecificationRequests {
					if request.DerivationPermitID != derivation.PermitID || request.ProposalHash != proposal.ProposalHash || request.Review == nil {
						continue
					}
					review := request.Review
					reviewView := workorchdefinitioncontract.DefinitionAuthoringReview{Kind: review.Kind, Status: review.Status, Reason: review.Reason, EvidenceRefs: slices.Clone(review.EvidenceRefs), RequirementIDs: slices.Clone(review.RequirementIDs), SpecificationHash: review.SpecificationHash}
					for _, issue := range review.Issues {
						reviewView.Issues = append(reviewView.Issues, workorchdefinitioncontract.DefinitionAuthoringReviewIssue{Class: issue.Class, Detail: issue.Detail, RequirementIDs: slices.Clone(issue.RequirementIDs), EvidenceRefs: slices.Clone(issue.EvidenceRefs)})
					}
					proposal.Reviews = append(proposal.Reviews, reviewView)
				}
				completeReviews := 0
				for _, kind := range specifications.ReviewKinds() {
					review, cFailed, cUnresolved, cRetryable, cErr := record.SettledCriticReview(derivation.PermitID, proposal.ProposalHash, kind)
					if cErr != nil {
						return workorchdefinitioncontract.DefinitionAuthoringView{}, common.ErrConflict
					}
					if cUnresolved {
						reviewUnresolved = true
						continue
					}
					if cFailed != nil {
						if !cRetryable {
							reviewFailed = true
						}
						continue
					}
					if review != nil {
						completeReviews++
						if review.Status != workspace.GoalReviewPass {
							reviewBlocked = true
						}
					}
				}
				switch {
				case propUnresolved || reviewUnresolved:
					result.State = "outcome_unresolved"
				case propFailed != nil:
					if propRetryable {
						result.State = "reviewing"
					} else {
						result.State = "failed"
					}
				case reviewFailed:
					result.State = "failed"
				case completeReviews == len(specifications.ReviewKinds()):
					if reviewed, complete, reviewErr := compiledAuthoringSpecification(*record, *derivation); reviewErr == nil && complete {
						proposal.ReviewsSettled = true
						proposal.SpecificationHash = reviewed.AdmissionHash()
						if _, _, confirmErr := record.ConfirmableSpecificationView(derivation.PermitID, proposal.ProposalHash); confirmErr == nil && authoringViewVerificationApplicable(*derivation, reviewed, items) {
							result.State = "ready_to_confirm"
						} else {
							result.State = "review_blocked"
							proposal.RevisionDisposition = "blocked"
							if latest != nil && latest.PreviousProposalHash != "" {
								proposal.RevisionDisposition = "exhausted"
							} else if _, feedbackErr := record.SpecificationFeedback(derivation.PermitID, proposal.ProposalHash); feedbackErr == nil {
								result.State = "reviewing"
								proposal.RevisionDisposition = "correction_pending"
							}
						}
					} else if reviewErr != nil {
						result.State = "outcome_unresolved"
					}
				case reviewBlocked:
					result.State = "reviewing"
				}
			}
			result.Proposal = &proposal
		}
	}
	// 已 reserve 的未决请求优先于已知失败和准备诊断。
	// 历史准备诊断不能覆盖确认、准入或完整 ready ledger。
	for _, request := range record.DerivationRequests {
		if request.Input.InputHash() == record.InputHash && workspace.WorkspaceTemplateSnapshotHash(&request.Template) == record.TemplateSnapshotHash && request.FailureCode == "" && request.Proposal == nil {
			result.State = "outcome_unresolved"
			break
		}
	}
	if derivation != nil && derivation.Proposal != nil {
		for _, request := range record.SpecificationRequests {
			if request.DerivationPermitID == derivation.PermitID && request.FailureCode == "" && request.Proposal == nil && request.Review == nil {
				result.State = "outcome_unresolved"
				break
			}
		}
	}
	for _, diagnostic := range record.PreparationDiagnostics {
		current := view.Confirmation == nil && view.AdmissionCandidate == nil && view.ActivationAdmission == nil && authoringPreparationDiagnosticCurrent(*record, derivation, diagnostic)
		result.PreparationDiagnostics = append(result.PreparationDiagnostics, authoringPreparationDiagnosticMetadata(diagnostic, current))
		if current && (result.State == "draft" || result.State == "deriving" || result.State == "derived" || result.State == "reviewing" || result.State == "review_blocked") {
			result.State = "preparation_failed"
		}
	}
	if view.Confirmation != nil {
		result.ConfirmationPhase = string(view.Confirmation.Phase)
		// 只投影 owner 已校验的确认身份；revision 仅约束首次准备，重放由持久 journal 校验。
		result.ConfirmationRecovery = &workorchdefinitioncontract.DefinitionAuthoringConfirm{
			InputHash: view.Confirmation.InputHash, DerivationPermitID: view.Confirmation.DerivationPermitID,
			ProposalHash: view.Confirmation.ProposalHash, SpecificationHash: view.Confirmation.SpecificationHash,
			ExpectedWorkspaceRevision: view.WorkspaceRevision,
		}
		result.State = "confirming"
		if view.Confirmation.Phase == workspace.DefinitionAuthoringConfirmationMaterialized {
			result.State = "admitting"
		}
	}
	if view.AdmissionCandidate != nil && view.AdmissionResult != nil {
		result.CandidateHash = view.AdmissionCandidate.CandidateHash
		result.AdmissionDisposition = string(view.AdmissionResult.Disposition)
		result.AdmissionViolationCode = string(view.AdmissionResult.ViolationCode)
		result.AdmissionOffendingRefs = append([]string(nil), view.AdmissionResult.OffendingRefs...)
		result.State = "clarification_required"
		if view.AdmissionResult.Disposition == workspace.DefinitionAdmissionAdmittedAllOf {
			result.State = "admitting"
		}
	}
	if view.ActivationAdmission != nil {
		result.State = "admitting"
		result.ActivationState = string(view.ActivationAdmission.State)
		if view.ActivationAdmission.State == workspace.WorkspaceActivationEligible {
			result.State = "admitted"
			result.StartupInputHash = view.ActivationAdmission.StartupInputHash
		}
	}
	return result, nil
}

func authoringPreparationDiagnosticCurrent(record workspace.DefinitionAuthoringRecord, derivation *workspace.DefinitionDerivationRequest, diagnostic workspace.DefinitionAuthoringPreparationDiagnostic) bool {
	return record.PreparationDiagnosticCurrent(derivation, diagnostic)
}

func authoringPreparationDiagnosticMetadata(d workspace.DefinitionAuthoringPreparationDiagnostic, current bool) workorchdefinitioncontract.DefinitionAuthoringPreparationDiagnosticMetadata {
	return workorchdefinitioncontract.DefinitionAuthoringPreparationDiagnosticMetadata{
		DiagnosticID: d.DiagnosticID, WorkspaceID: string(d.WorkspaceID), InputHash: d.InputHash, TemplateSnapshotHash: d.TemplateSnapshotHash,
		ObservedWorkspaceRevision: d.ObservedWorkspaceRevision, Stage: string(d.Stage), TargetRequestID: d.TargetRequestID,
		DerivationPermitID: d.DerivationPermitID, ReviewKind: d.ReviewKind, ProposalHash: d.ProposalHash,
		PhaseCode: d.PhaseCode, ResourceRef: d.ResourceRef, ProviderBindingHash: d.ProviderBindingHash,
		CauseSHA256: d.CauseSHA256, CauseBytes: d.CauseBytes, CauseSaved: d.CauseSaved, NotSavedReason: d.NotSavedReason, Current: current,
	}
}

func authoringItemSourceKind(ref string) string {
	switch {
	case len(ref) >= len("derived-dod:user:") && ref[:len("derived-dod:user:")] == "derived-dod:user:":
		return workspace.GoalRequirementUserExplicit
	case len(ref) >= len("derived-dod:template:") && ref[:len("derived-dod:template:")] == "derived-dod:template:":
		return workspace.GoalRequirementTemplateRequired
	default:
		return workspace.GoalRequirementDerived
	}
}
