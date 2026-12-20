package activationcore

import (
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/runtimecore"
	"github.com/muidea/workorch/internal/pkg/common"
)

// source: run_state.go

func IsTerminalRunState(state common.RunState) bool {
	return runtimecore.IsTerminalRunState(state)
}

func IsObservableRunState(state common.RunState) bool {
	switch state {
	case common.RunStateActive,
		common.RunStateBlockedOnDecision,
		common.RunStateBlockedOnApproval,
		common.RunStateCompleted,
		common.RunStateFailed,
		common.RunStateCancelled,
		common.RunStateSuperseded:
		return true
	default:
		return false
	}
}

// source: runtime_llm_binding_strip.go

func StripRuntimeLLMBinding(input map[string]any) map[string]any {
	if len(input) == 0 {
		return input
	}
	for _, key := range []string{
		"llmProviderId",
		"providerId",
		"provider",
		"model",
	} {
		delete(input, key)
	}
	for key, value := range input {
		input[key] = StripRuntimeLLMBindingValue(value)
	}
	return input
}

func StripRuntimeLLMBindingValue(value any) any {
	switch typed := value.(type) {
	case map[string]any:
		return StripRuntimeLLMBinding(typed)
	case []map[string]any:
		ret := make([]map[string]any, 0, len(typed))
		for _, item := range typed {
			ret = append(ret, StripRuntimeLLMBinding(item))
		}
		return ret
	case []any:
		ret := make([]any, 0, len(typed))
		for _, item := range typed {
			ret = append(ret, StripRuntimeLLMBindingValue(item))
		}
		return ret
	default:
		return value
	}
}
