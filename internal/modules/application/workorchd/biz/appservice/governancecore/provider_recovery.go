package governancecore

import (
	"strings"

	governancemodel "github.com/muidea/workorch/internal/modules/kernel/governance/pkg/models"
	"github.com/muidea/workorch/internal/pkg/workorcheventpayload"
)

// source: provider_config_detection.go

func ContainsInlineLLMProviderConfig(payload workorcheventpayload.Payload) bool {
	if len(payload.Fields) == 0 {
		return false
	}
	hits := map[string]bool{}
	VisitProviderConfigPayload(payload, hits)
	if hits["apiKey"] || hits["secret"] {
		return true
	}
	configHits := 0
	for _, key := range []string{"provider", "baseURL", "model"} {
		if hits[key] {
			configHits++
		}
	}
	return configHits >= 2
}

func VisitProviderConfigPayload(payload workorcheventpayload.Payload, hits map[string]bool) {
	for _, field := range payload.Fields {
		RecordProviderConfigKey(field.Name, hits)
		VisitProviderConfigValue(field.Value, hits)
	}
}

func VisitProviderConfigValue(value workorcheventpayload.Value, hits map[string]bool) {
	switch value.Kind {
	case workorcheventpayload.ValueObject:
		VisitProviderConfigPayload(workorcheventpayload.Payload{Fields: value.Object}, hits)
	case workorcheventpayload.ValueArray:
		for _, nested := range value.Array {
			VisitProviderConfigValue(nested, hits)
		}
	case workorcheventpayload.ValueString:
		RecordProviderConfigText(value.String, hits)
	}
}

// source: provider_config_text.go

func RecordProviderConfigKey(key string, hits map[string]bool) {
	normalized := NormalizeProviderConfigText(key)
	switch normalized {
	case "provider":
		hits["provider"] = true
	case "baseurl", "baseuri", "endpoint", "apiurl":
		hits["baseURL"] = true
	case "model", "modelid":
		hits["model"] = true
	case "apikey", "token", "secret":
		hits["apiKey"] = true
	}
}

func RecordProviderConfigText(value string, hits map[string]bool) {
	lower := strings.ToLower(value)
	if strings.Contains(lower, "sk-") || strings.Contains(lower, "api_key") || strings.Contains(lower, "apikey") || strings.Contains(lower, "api key") {
		hits["apiKey"] = true
	}
	for _, marker := range []string{"provider", "baseurl", "base_url", "base url", "endpoint", "model"} {
		if strings.Contains(lower, marker) {
			RecordProviderConfigKey(marker, hits)
		}
	}
}

func NormalizeProviderConfigText(value string) string {
	value = strings.ToLower(strings.TrimSpace(value))
	replacer := strings.NewReplacer("_", "", "-", "", " ", "", ".", "")
	return replacer.Replace(value)
}

// source: provider_recovery_ticket.go

func IsWorkorchRuntimeLLMProviderRecoveryTicket(ticket *governancemodel.Ticket) bool {
	if ticket == nil {
		return false
	}
	scope := strings.TrimSpace(StringFromDecisionPayload(ticket.Context, decisionContextKeyScope))
	if scope == decisionContextScopeTargetWorkspace || scope == decisionContextScopeExternalDependency {
		return false
	}
	if scope == decisionContextScopeWorkorchRuntime {
		return IsLLMProviderRecoveryTicket(ticket)
	}
	return false
}

func IsLLMProviderRecoveryTicket(ticket *governancemodel.Ticket) bool {
	if ticket == nil {
		return false
	}
	if dependency := strings.TrimSpace(StringFromDecisionPayload(ticket.Context, decisionContextKeyDependency)); dependency != "" {
		return dependency == decisionContextDependencyLLMProvider
	}
	if policy := strings.TrimSpace(StringFromDecisionPayload(ticket.Context, decisionContextKeyRecoveryPolicy)); policy != "" {
		return policy == decisionContextRecoveryPolicyConfigOnly
	}
	class := strings.TrimSpace(StringFromDecisionPayload(ticket.Context, "failureClass"))
	if strings.HasPrefix(class, "provider_") ||
		class == "context_too_large" ||
		class == "rate_limited" ||
		class == "auth_or_config_error" {
		return true
	}
	text := strings.ToLower(ticket.Question + "\n" + ticket.Reason)
	return strings.Contains(text, "llm provider") || strings.Contains(text, "provider retry")
}
