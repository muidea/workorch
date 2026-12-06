package governancecore

import (
	governancecommon "github.com/muidea/workorch/internal/modules/kernel/governance/pkg/common"
	governancemodel "github.com/muidea/workorch/internal/modules/kernel/governance/pkg/models"
	"github.com/muidea/workorch/internal/pkg/workorcheventpayload"
)

func NormalizeDecisionResolutionPayloadForTicket(ticket *governancemodel.Ticket, payload workorcheventpayload.Payload, resolutionType string) (workorcheventpayload.Payload, string) {
	payload = NormalizeCandidateSelectionResolutionPayloadForTicket(ticket, payload)
	if IsWorkorchRuntimeLLMProviderRecoveryTicket(ticket) {
		// A provider-recovery ticket cannot create a successor Run: its only
		// safe continuation is to retry the already-sealed Runtime step after
		// the operator has repaired or confirmed the provider. Keep a user's
		// replan intent visible in durable payload, but normalize it before the
		// allowed-action gate so every client receives the actionable outcome
		// instead of an opaque 400 response.
		if resolutionType == governancecommon.ResolutionTypeReplan {
			ret := CloneDecisionPayload(payload).Merge(workorcheventpayload.New(
				workorcheventpayload.StringField("requestedResolutionType", governancecommon.ResolutionTypeReplan),
				workorcheventpayload.StringField("recoveryAction", "retry_same_step"),
				workorcheventpayload.StringField("resolutionNotice", "replan is not applicable to provider recovery; retrying the sealed step"),
			))
			return ret, governancecommon.ResolutionTypeProvideMissingInfo
		}
		action := InferRuntimeRepairRecoveryAction(payload)
		if action == "retry_same_step" {
			ret := CloneDecisionPayload(payload).Merge(workorcheventpayload.New(workorcheventpayload.StringField("recoveryAction", action)))
			return ret, governancecommon.ResolutionTypeProvideMissingInfo
		}
	}
	if ticket != nil && ticket.DecisionKind == "runtime_governance" && resolutionType == governancecommon.ResolutionTypeReplan && ticketAllowsRuntimeContinuation(ticket) {
		// Runtime has no replan transition. When this particular ticket
		// permits its continue resolution, retain the operator's replan intent
		// for audit and submit the concrete continuation that the persisted
		// governance binding accepts. The Decision owner will commit that
		// binding once; Orchestrator owns the resulting singleflight re-drive.
		ret := CloneDecisionPayload(payload).Merge(workorcheventpayload.New(
			workorcheventpayload.StringField("requestedResolutionType", governancecommon.ResolutionTypeReplan),
			workorcheventpayload.StringField("runtimeContinuationIntent", "resume"),
			workorcheventpayload.StringField("resolutionNotice", "replan intent normalized to the ticket's Runtime continuation"),
		))
		return ret, governancecommon.ResolutionTypeProvideMissingInfo
	}
	if !IsRuntimeRepairExhaustionTicket(ticket) {
		return payload, resolutionType
	}
	action := InferRuntimeRepairRecoveryAction(payload)
	if action != "" {
		action = NormalizeRuntimeRepairRecoveryActionByTicketPolicy(ticket, action)
	}
	if action == "" {
		return payload, resolutionType
	}
	ret := CloneDecisionPayload(payload).Merge(workorcheventpayload.New(workorcheventpayload.StringField("recoveryAction", action)))
	switch action {
	case "replan":
		return ret, governancecommon.ResolutionTypeReplan
	case "terminate":
		return ret, governancecommon.ResolutionTypeRejectCurrentPath
	default:
		return ret, governancecommon.ResolutionTypeProvideMissingInfo
	}
}

func ticketAllowsRuntimeContinuation(ticket *governancemodel.Ticket) bool {
	if ticket == nil {
		return false
	}
	for _, action := range ticket.AllowedRecoveryActions {
		if action == governancecommon.ResolutionTypeProvideMissingInfo {
			return true
		}
	}
	return false
}
