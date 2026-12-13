package readmodelprojection

import (
	"strings"

	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/governancecore"
	governancemodel "github.com/muidea/workorch/internal/modules/kernel/governance/pkg/models"
	projectioncontract "github.com/muidea/workorch/internal/pkg/workorchprojectioncontract"
)

func mapDecision(item *governancemodel.Ticket, resolution *governancemodel.Resolution, autoGovernance *projectioncontract.AutoGovernanceSummary) projectioncontract.Decision {
	if item == nil {
		return projectioncontract.Decision{}
	}
	ret := projectioncontract.Decision{
		ID:                      string(item.ID),
		WorkspaceID:             string(item.WorkspaceID),
		RunID:                   string(item.RunID),
		StepID:                  string(item.StepID),
		Reason:                  item.Reason,
		DecisionKind:            item.DecisionKind,
		Question:                item.Question,
		Context:                 governancecore.CloneDecisionPayload(item.Context),
		FailureClass:            firstNonEmptyReadModelString(item.FailureClass, governancecore.StringFromDecisionPayload(item.Context, "failureClass")),
		FailureSignature:        firstNonEmptyReadModelString(item.FailureSignature, governancecore.StringFromDecisionPayload(item.Context, "failureSignature")),
		AllowedRecoveryActions:  firstNonEmptyReadModelStringSlice(item.AllowedRecoveryActions, governancecore.RuntimeRepairAllowedRecoveryActions(item.Context)),
		DefinitionClarification: mapDefinitionClarification(item.DefinitionClarification),
		State:                   string(item.State),
		AutoGovernance:          autoGovernance,
		ResolvedAt:              item.ResolvedAt,
		ResolvedBy:              item.ResolvedBy,
		CreatedAt:               item.CreatedAt,
		UpdatedAt:               item.UpdatedAt,
	}
	ret.ActionableSummary = projectGovernanceActionableSummary(item, ret)
	if resolution != nil {
		ret.ResolutionID = string(resolution.ID)
		ret.ResolutionType = resolution.Type
		ret.ResolutionPayload = governancecore.CloneDecisionPayload(resolution.Payload)
		ret.ContinuationAction = resolution.ContinuationAction
		ret.ResumeRunID = string(resolution.ResumeRunID)
		ret.SuccessorRunID = string(resolution.SuccessorRunID)
	}
	return ret
}

func mapDefinitionClarification(item *governancemodel.DefinitionClarificationBinding) *projectioncontract.DefinitionClarification {
	if item == nil {
		return nil
	}
	bindingState := "open"
	if item.ResolutionID != "" {
		switch item.Class {
		case governancemodel.DefinitionClarificationWorkspacePreSeal:
			bindingState = "admission_bound"
		case governancemodel.DefinitionClarificationRuntime:
			bindingState = "replacement_intent_bound"
		default:
			bindingState = "resolved"
		}
	}
	return &projectioncontract.DefinitionClarification{
		Class:                       string(item.Class),
		BindingState:                bindingState,
		OpenBindingHash:             item.OpenBindingHash,
		RequiredAction:              item.RequiredActionKind,
		CandidateID:                 item.CandidateID,
		CandidateRevision:           item.CandidateRevision,
		CandidateHash:               item.CandidateHash,
		ViolationOrGapCode:          item.ViolationOrGapCode,
		CanonicalSignatureVersion:   item.CanonicalSignatureVersion,
		CanonicalSignature:          item.CanonicalSignature,
		CanonicalSignatureHash:      item.CanonicalSignatureHash,
		OffendingRefs:               append([]string(nil), item.OffendingRefs...),
		DefinitionRevision:          item.DefinitionRevision,
		StartupInputHash:            item.StartupInputHash,
		AuthoritySnapshotID:         item.AuthoritySnapshotID,
		ClarificationDispatchID:     item.ClarificationDispatchID,
		FocusRef:                    item.FocusRef,
		LogicalRequestID:            item.LogicalRequestID,
		SemanticDocumentHash:        item.SemanticDocumentHash,
		ResolutionID:                string(item.ResolutionID),
		ResolutionBindingHash:       item.ResolutionBindingHash,
		ReplacementIntentID:         item.ReplacementIntentID,
		ReplacementIntentHash:       item.ReplacementIntentHash,
		SuccessorDefinitionRevision: item.SuccessorDefinitionRevision,
		SuccessorStartupInputHash:   item.SuccessorStartupInputHash,
	}
}

func firstNonEmptyReadModelString(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

func projectGovernanceActionableSummary(item *governancemodel.Ticket, projected projectioncontract.Decision) *projectioncontract.GovernanceActionableSummary {
	if item == nil {
		return nil
	}
	subjectRef := governancecore.StringFromDecisionPayload(item.Context, "subjectRef")
	if subjectRef == "" && item.DecisionKind == "runtime_governance" {
		if idx := strings.IndexByte(projected.FailureSignature, ':'); idx >= 0 {
			subjectRef = strings.TrimSpace(projected.FailureSignature[idx+1:])
		}
	}
	requestedAction := governancecore.StringFromDecisionPayload(item.Context, "requestedAction")
	if requestedAction == "" && projected.DefinitionClarification != nil {
		requestedAction = strings.TrimSpace(projected.DefinitionClarification.RequiredAction)
	}
	cwiID := firstNonEmptyReadModelString(
		governancecore.StringFromDecisionPayload(item.Context, "coverageWorkItemId"),
		governancecore.StringFromDecisionPayload(item.Context, "cwiId"),
	)
	var actions []string
	if len(projected.AllowedRecoveryActions) > 0 {
		actions = append([]string(nil), projected.AllowedRecoveryActions...)
	}
	if subjectRef == "" &&
		requestedAction == "" &&
		cwiID == "" &&
		projected.FailureClass == "" &&
		projected.FailureSignature == "" &&
		len(actions) == 0 {
		return nil
	}
	return &projectioncontract.GovernanceActionableSummary{
		SubjectRef:             subjectRef,
		RequestedAction:        requestedAction,
		CoverageWorkItemID:     cwiID,
		FailureClass:           projected.FailureClass,
		FailureSignature:       projected.FailureSignature,
		AllowedRecoveryActions: actions,
	}
}

func firstNonEmptyReadModelStringSlice(values ...[]string) []string {
	for _, value := range values {
		if len(value) > 0 {
			return append([]string(nil), value...)
		}
	}
	return nil
}
