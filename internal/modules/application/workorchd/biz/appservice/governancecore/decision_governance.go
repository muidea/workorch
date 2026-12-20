package governancecore

import (
	"fmt"
	"strings"

	governancecommon "github.com/muidea/workorch/internal/modules/kernel/governance/pkg/common"
	governancemodel "github.com/muidea/workorch/internal/modules/kernel/governance/pkg/models"
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/governancesemantics"
	"github.com/muidea/workorch/internal/pkg/workorcheventpayload"
)

// source: candidate_selection.go

func NormalizeCandidateSelectionResolutionPayloadForTicket(ticket *governancemodel.Ticket, payload workorcheventpayload.Payload) workorcheventpayload.Payload {
	if ticket == nil || len(ticket.Context.Fields) == 0 || len(payload.Fields) == 0 {
		return payload
	}
	semantic := DecisionPayloadObject(payload, "governanceSemantic")
	if strings.TrimSpace(StringFromDecisionPayload(semantic, "intent")) != governancesemantics.IntentApproveExecution {
		return payload
	}
	candidates := DecisionPayloadObject(ticket.Context, "candidateValues")
	if len(candidates.Fields) == 0 {
		return payload
	}
	ret := CloneDecisionPayload(payload)
	selected := make([]string, 0, len(candidates.Fields))
	selectedFields := make([]workorcheventpayload.Field, 0, len(candidates.Fields))
	for _, candidateField := range candidates.Fields {
		field := strings.TrimSpace(candidateField.Name)
		if field == "" || strings.TrimSpace(StringFromDecisionPayload(ret, field)) != "" {
			continue
		}
		if candidate := PreferredContinuationCandidate(candidateField.Value); candidate != "" {
			selectedFields = append(selectedFields, workorcheventpayload.StringField(field, candidate))
			selected = append(selected, field)
		}
	}
	if len(selected) == 0 {
		return payload
	}
	return ret.Merge(workorcheventpayload.New(
		append(selectedFields,
			workorcheventpayload.StringArrayField("selectedCandidateFields", selected),
			workorcheventpayload.StringField("candidateSelectionMode", "semantic_resume"),
		)...,
	))
}

// source: continuation_candidate_values.go

func PreferredContinuationCandidate(value workorcheventpayload.Value) string {
	switch value.Kind {
	case workorcheventpayload.ValueArray:
		for _, item := range value.Array {
			if candidate := PreferredContinuationCandidate(item); candidate != "" {
				return candidate
			}
		}
	case workorcheventpayload.ValueObject:
		object := workorcheventpayload.Payload{Fields: value.Object}
		for _, key := range []string{"value", "id", "mode", "target", "name"} {
			if nested, ok := object.Field(key); ok {
				if candidate := PreferredContinuationCandidate(nested); candidate != "" {
					return candidate
				}
			}
		}
		for _, field := range value.Object {
			if candidate := PreferredContinuationCandidate(field.Value); candidate != "" {
				return candidate
			}
		}
	case workorcheventpayload.ValueString:
		if IsContinuationCandidate(value.String) {
			return strings.TrimSpace(value.String)
		}
	}
	return ""
}

func IsContinuationCandidate(value string) bool {
	normalized := NormalizeRepairResolutionText(value)
	if normalized == "" {
		return false
	}
	for _, marker := range []string{
		"init", "initialize", "bootstrap", "fromscratch", "newscratch", "newproject",
		"currentworkspace", "currentdirectory",
		"初始化", "从零", "新项目", "当前工作区", "当前目录",
	} {
		if strings.Contains(normalized, NormalizeRepairResolutionText(marker)) {
			return true
		}
	}
	return false
}

// source: decision_context.go

const (
	decisionContextKeyScope                 = "scope"
	decisionContextScopeWorkorchRuntime     = "workorch_runtime"
	decisionContextScopeTargetWorkspace     = "target_workspace"
	decisionContextScopeExternalDependency  = "external_dependency"
	decisionContextKeyDependency            = "dependency"
	decisionContextDependencyLLMProvider    = "llm_provider"
	decisionContextKeyRecoveryPolicy        = "recoveryPolicy"
	decisionContextRecoveryPolicyConfigOnly = "system_config_required"
	decisionContextRecoveryPolicyRepairPlan = "runtime_repair_exhausted_requires_strategy"
)

const (
	DecisionContextKeyScope                 = decisionContextKeyScope
	DecisionContextScopeWorkorchRuntime     = decisionContextScopeWorkorchRuntime
	DecisionContextScopeTargetWorkspace     = decisionContextScopeTargetWorkspace
	DecisionContextScopeExternalDependency  = decisionContextScopeExternalDependency
	DecisionContextKeyDependency            = decisionContextKeyDependency
	DecisionContextDependencyLLMProvider    = decisionContextDependencyLLMProvider
	DecisionContextKeyRecoveryPolicy        = decisionContextKeyRecoveryPolicy
	DecisionContextRecoveryPolicyConfigOnly = decisionContextRecoveryPolicyConfigOnly
	DecisionContextRecoveryPolicyRepairPlan = decisionContextRecoveryPolicyRepairPlan
)

// source: decision_payload.go

func DecisionPayloadObject(payload workorcheventpayload.Payload, key string) workorcheventpayload.Payload {
	value, _ := payload.Object(key)
	return value
}

func StringFromDecisionPayload(payload workorcheventpayload.Payload, key string) string {
	value, _ := payload.String(key)
	return strings.TrimSpace(value)
}

func CloneDecisionPayload(input workorcheventpayload.Payload) workorcheventpayload.Payload {
	return input.Clone()
}

// source: decision_resolution.go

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

// source: decision_resolution_validation.go

func ValidateDecisionResolutionPayloadForTicket(ticket *governancemodel.Ticket, payload workorcheventpayload.Payload) error {
	if ticket == nil {
		return nil
	}
	if IsWorkorchRuntimeLLMProviderRecoveryTicket(ticket) && ContainsInlineLLMProviderConfig(payload) {
		return fmt.Errorf("%w: WorkOrch runtime LLM provider configuration must be changed in WorkOrch system configuration, not pasted into a decision answer", common.ErrInvalidArgument)
	}
	if IsRuntimeRepairExhaustionTicket(ticket) && IsAmbiguousRuntimeRepairExhaustionResolution(payload) {
		return fmt.Errorf("%w: runtime repair exhaustion requires an explicit recovery action: retry_same_step, replan, provide_information, or terminate", common.ErrInvalidArgument)
	}
	return nil
}

// ValidateDecisionResolutionTypeForTicket is the application-side preflight
// for single and batch APIs. Decision owner repeats this check immediately
// before durable writes; keeping this early gate makes a mixed batch reject
// before any selected ticket can be resolved.
func ValidateDecisionResolutionTypeForTicket(ticket *governancemodel.Ticket, resolutionType string) error {
	if ticket == nil || !governancecommon.IsSupportedResolutionType(resolutionType) {
		return common.ErrInvalidArgument
	}
	if ticket.DecisionKind == "runtime_governance" && len(ticket.AllowedRecoveryActions) == 0 {
		return fmt.Errorf("%w: runtime_governance ticket has no allowed recovery actions", common.ErrInvalidArgument)
	}
	if len(ticket.AllowedRecoveryActions) == 0 {
		return nil
	}
	for _, action := range ticket.AllowedRecoveryActions {
		if action == resolutionType {
			return nil
		}
	}
	return governancecommon.NewResolutionActionConflict(ticket.ID, resolutionType, ticket.AllowedRecoveryActions)
}

func EnsureDecisionTicketWorkspaceScope(runtimeWorkspaceID common.WorkspaceID, item *governancemodel.Ticket) error {
	if item == nil {
		return common.ErrNotFound
	}
	if runtimeWorkspaceID == "" || item.WorkspaceID == runtimeWorkspaceID {
		return nil
	}
	return common.ErrNotFound
}

// source: decision_semantic_payload.go

func WithDecisionSemanticPayload(payload workorcheventpayload.Payload, semantic governancesemantics.DecisionNormalization) workorcheventpayload.Payload {
	return CloneDecisionPayload(payload).Merge(workorcheventpayload.New(workorcheventpayload.ObjectField("governanceSemantic", workorcheventpayload.New(
		workorcheventpayload.StringField("resolutionType", semantic.ResolutionType),
		workorcheventpayload.StringField("intent", semantic.Intent),
		workorcheventpayload.FloatField("confidence", semantic.Confidence),
		workorcheventpayload.StringField("rawInput", semantic.RawInput),
		workorcheventpayload.StringField("source", semantic.Source),
		workorcheventpayload.BoolField("inferred", semantic.Inferred),
		workorcheventpayload.StringField("version", "v1"),
	))))
}
