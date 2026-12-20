package governancecore

import (
	"strings"

	governancemodel "github.com/muidea/workorch/internal/modules/kernel/governance/pkg/models"
	"github.com/muidea/workorch/internal/pkg/governancesemantics"
	"github.com/muidea/workorch/internal/pkg/workorcheventpayload"
)

// source: runtime_repair_action_normalization.go

func NormalizeRuntimeRepairRecoveryAction(value string) string {
	text := NormalizeRepairResolutionText(value)
	switch {
	case text == "":
		return ""
	case ContainsAnyRepairResolutionCue(text, []string{
		"replan", "replanning", "重新规划", "重新计划", "重做计划", "换方案", "重构计划",
	}):
		return "replan"
	case ContainsAnyRepairResolutionCue(text, []string{
		"terminate", "stop", "abort", "cancel", "reject", "decline", "refuse", "deny",
		"终止", "停止", "取消", "拒绝", "驳回", "否决", "不继续", "不执行",
	}):
		return "terminate"
	case ContainsAnyRepairResolutionCue(text, []string{
		"retry_same_step", "retrysamestep", "retry", "rerun", "resume", "proceed", "goahead", "again",
		"重试", "重新尝试", "再次尝试", "继续", "继续执行", "重新执行", "恢复执行", "再试", "同意", "确认", "可以", "好的",
	}):
		return "retry_same_step"
	case ContainsAnyRepairResolutionCue(text, []string{
		"provide_information", "provideinfo", "information", "guidance", "instruction", "context",
		"补充信息", "提供信息", "实现指导", "修复指导", "上下文", "说明",
	}):
		return "provide_information"
	default:
		return ""
	}
}

// source: runtime_repair_action_policy.go

func NormalizeRuntimeRepairRecoveryActionByTicketPolicy(ticket *governancemodel.Ticket, action string) string {
	action = NormalizeRuntimeRepairRecoveryAction(action)
	if action == "terminate" {
		return action
	}
	if ticket == nil || len(ticket.Context.Fields) == 0 {
		return action
	}
	allowed := RuntimeRepairAllowedRecoveryActions(ticket.Context)
	if len(allowed) == 0 || ContainsRuntimeRepairRecoveryAction(allowed, action) {
		return action
	}
	for _, candidate := range []string{"replan", "provide_information", "retry_same_step", "terminate"} {
		if ContainsRuntimeRepairRecoveryAction(allowed, candidate) {
			return candidate
		}
	}
	return ""
}

// source: runtime_repair_allowed_actions.go

func RuntimeRepairAllowedRecoveryActions(input workorcheventpayload.Payload) []string {
	values, ok := input.StringSlice("allowedRecoveryActions")
	if !ok {
		return nil
	}
	ret := make([]string, 0, len(values))
	for _, item := range values {
		action := NormalizeRuntimeRepairRecoveryAction(item)
		if action != "" {
			ret = append(ret, action)
		}
	}
	return ret
}

func ContainsRuntimeRepairRecoveryAction(values []string, want string) bool {
	want = NormalizeRuntimeRepairRecoveryAction(want)
	if want == "" {
		return false
	}
	for _, value := range values {
		if NormalizeRuntimeRepairRecoveryAction(value) == want {
			return true
		}
	}
	return false
}

// source: runtime_repair_resolution.go

func IsRuntimeRepairExhaustionTicket(ticket *governancemodel.Ticket) bool {
	if ticket == nil {
		return false
	}
	return strings.TrimSpace(StringFromDecisionPayload(ticket.Context, decisionContextKeyRecoveryPolicy)) == decisionContextRecoveryPolicyRepairPlan
}

func IsAmbiguousRuntimeRepairExhaustionResolution(payload workorcheventpayload.Payload) bool {
	if len(payload.Fields) == 0 {
		return true
	}
	if action := InferRuntimeRepairRecoveryAction(payload); action != "" {
		switch action {
		case "retry_same_step", "replan", "provide_information", "terminate":
			return false
		default:
			return true
		}
	}
	return true
}

func InferRuntimeRepairRecoveryAction(payload workorcheventpayload.Payload) string {
	if len(payload.Fields) == 0 {
		return ""
	}
	if rawAction := strings.TrimSpace(StringFromDecisionPayload(payload, "recoveryAction")); rawAction != "" {
		return NormalizeRuntimeRepairRecoveryAction(rawAction)
	}
	semantic := DecisionPayloadObject(payload, "governanceSemantic")
	intent := strings.TrimSpace(StringFromDecisionPayload(semantic, "intent"))
	switch intent {
	case governancesemantics.IntentRequestReplan:
		return "replan"
	case governancesemantics.IntentRejectExecution, governancesemantics.IntentRequestTerminate:
		return "terminate"
	case governancesemantics.IntentApproveExecution:
		return "retry_same_step"
	}
	text := SemanticTextForRepairResolution(payload)
	if action := NormalizeRuntimeRepairRecoveryAction(text); action != "" {
		return action
	}
	if intent == governancesemantics.IntentProvideMissingInfo && strings.TrimSpace(text) != "" {
		return "provide_information"
	}
	if strings.TrimSpace(text) != "" {
		return "provide_information"
	}
	return ""
}

// source: runtime_repair_resolution_text.go

func NormalizeRepairResolutionText(value string) string {
	value = strings.ToLower(strings.TrimSpace(value))
	replacer := strings.NewReplacer(" ", "", "\t", "", "\n", "", "\r", "", "-", "", "_", "", "/", "", "\\", "", ".", "")
	return replacer.Replace(value)
}

func ContainsAnyRepairResolutionCue(value string, cues []string) bool {
	for _, cue := range cues {
		if normalized := NormalizeRepairResolutionText(cue); normalized != "" && strings.Contains(value, normalized) {
			return true
		}
	}
	return false
}

func SemanticTextForRepairResolution(payload workorcheventpayload.Payload) string {
	semantic := DecisionPayloadObject(payload, "governanceSemantic")
	if raw := strings.TrimSpace(StringFromDecisionPayload(semantic, "rawInput")); raw != "" {
		return strings.ToLower(strings.ReplaceAll(raw, " ", ""))
	}
	for _, key := range []string{"answer", "value", "input", "resumeInstruction"} {
		if raw := strings.TrimSpace(StringFromDecisionPayload(payload, key)); raw != "" {
			return strings.ToLower(strings.ReplaceAll(raw, " ", ""))
		}
	}
	return ""
}
