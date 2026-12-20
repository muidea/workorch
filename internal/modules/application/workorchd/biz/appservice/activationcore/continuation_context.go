package activationcore

import (
	"strings"

	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/contextregistrycore"
	"github.com/muidea/workorch/internal/pkg/common"
)

// source: continuation_context_clone.go

func cloneContextMapDeep(input map[string]any) map[string]any {
	if input == nil {
		return nil
	}
	ret := make(map[string]any, len(input))
	for key, value := range input {
		ret[key] = cloneContextValue(value)
	}
	return ret
}

func CloneContextMapSlice(input []map[string]any) []map[string]any {
	if input == nil {
		return nil
	}
	ret := make([]map[string]any, 0, len(input))
	for _, item := range input {
		ret = append(ret, cloneContextMapDeep(item))
	}
	return ret
}

func CloneContextValue(value any) any {
	return cloneContextValue(value)
}

func cloneContextValue(value any) any {
	switch typed := value.(type) {
	case map[string]any:
		return cloneContextMapDeep(typed)
	case []map[string]any:
		return CloneContextMapSlice(typed)
	case []any:
		ret := make([]any, 0, len(typed))
		for _, item := range typed {
			ret = append(ret, cloneContextValue(item))
		}
		return ret
	case []string:
		return contextregistrycore.CloneStrings(typed)
	default:
		return value
	}
}

// source: continuation_context_compaction.go

func CompactContextValue(value any, depth int) any {
	switch typed := value.(type) {
	case nil:
		return nil
	case string:
		if len(typed) > 4096 {
			return typed[:4096] + "..."
		}
		return typed
	case map[string]any:
		if depth >= 3 {
			return map[string]any{"entries": len(typed)}
		}
		ret := map[string]any{}
		for key, item := range typed {
			if ContextKeySkipped(key) {
				continue
			}
			ret[key] = CompactContextValue(item, depth+1)
			if len(ret) >= 32 {
				break
			}
		}
		return ret
	case []map[string]any:
		if depth >= 3 {
			return map[string]any{"items": len(typed)}
		}
		limit := min(len(typed), 20)
		ret := make([]any, 0, limit)
		for idx := 0; idx < limit; idx++ {
			ret = append(ret, CompactContextValue(typed[idx], depth+1))
		}
		return ret
	case []any:
		if depth >= 3 {
			return map[string]any{"items": len(typed)}
		}
		limit := min(len(typed), 20)
		ret := make([]any, 0, limit)
		for idx := 0; idx < limit; idx++ {
			ret = append(ret, CompactContextValue(typed[idx], depth+1))
		}
		return ret
	case []string:
		limit := min(len(typed), 20)
		ret := make([]any, 0, limit)
		for idx := 0; idx < limit; idx++ {
			ret = append(ret, CompactContextValue(typed[idx], depth+1))
		}
		return ret
	default:
		return typed
	}
}

// source: continuation_context_keys.go

func ContextKeySkipped(key string) bool {
	switch strings.TrimSpace(key) {
	case "failedStepInput",
		"previousStepOutput",
		"workspaceFileManifest",
		"failureTargetRepairContext",
		"patchRepairContext",
		"content",
		"diff",
		"rawContentPreview",
		"repairRawContentPreview",
		"streamEvents",
		"llmProviderId",
		"providerId",
		"provider",
		"model":
		return true
	default:
		return false
	}
}

// source: continuation_failure_details.go

func CompactFailedOutput(input map[string]any) map[string]any {
	if len(input) == 0 {
		return nil
	}
	ret := map[string]any{}
	for _, key := range []string{
		"stage",
		"status",
		"error",
		"reason",
		"failureClass",
		"failureSignature",
		"failureCategory",
	} {
		if value, ok := input[key]; ok && value != nil {
			ret[key] = CompactContextValue(value, 1)
		}
	}
	if graph := mapValue(input["executionGraph"]); len(graph) > 0 {
		if nodes, ok := graph["nodes"].([]any); ok {
			ret["rejectedExecutionGraph"] = map[string]any{"nodeCount": len(nodes)}
		} else if nodes, ok := graph["nodes"].([]map[string]any); ok {
			ret["rejectedExecutionGraph"] = map[string]any{"nodeCount": len(nodes)}
		}
	}
	if _, ok := input["rawContentPreview"]; ok {
		ret["rawContentPreviewOmitted"] = true
	}
	if _, ok := input["repairRawContentPreview"]; ok {
		ret["repairRawContentPreviewOmitted"] = true
	}
	if _, ok := input["streamEvents"]; ok {
		ret["streamEventsOmitted"] = true
	}
	if ret["rawContentPreviewOmitted"] == true ||
		ret["repairRawContentPreviewOmitted"] == true ||
		ret["streamEventsOmitted"] == true {
		ret["omittedContentReason"] = "invalid or rejected LLM decision content is not reusable repair input; rebuild from current context, target snapshots, or fresh reads"
	}
	return ret
}

// source: continuation_refs.go

func CompactStringRefs(input []string, limit int) []any {
	if len(input) == 0 || limit <= 0 {
		return nil
	}
	ret := make([]any, 0, min(len(input), limit))
	seen := map[string]struct{}{}
	for _, item := range input {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		if _, ok := seen[item]; ok {
			continue
		}
		seen[item] = struct{}{}
		ret = append(ret, CompactContextValue(item, 1))
		if len(ret) >= limit {
			break
		}
	}
	if len(ret) == 0 {
		return nil
	}
	return ret
}

func CompactArtifactRefs(input []common.ArtifactID, limit int) []any {
	if len(input) == 0 || limit <= 0 {
		return nil
	}
	ret := make([]any, 0, min(len(input), limit))
	seen := map[common.ArtifactID]struct{}{}
	for _, item := range input {
		if item == "" {
			continue
		}
		if _, ok := seen[item]; ok {
			continue
		}
		seen[item] = struct{}{}
		ret = append(ret, CompactContextValue(string(item), 1))
		if len(ret) >= limit {
			break
		}
	}
	if len(ret) == 0 {
		return nil
	}
	return ret
}

// source: continuation_target_snapshots.go

func CompactTargetSnapshots(input map[string]any) []map[string]any {
	var ret []map[string]any
	seen := map[string]bool{}
	add := func(raw any, source string) {
		for _, item := range MapSlice(raw) {
			targetRef := strings.TrimSpace(stringFromPayload(item, "targetRef"))
			if targetRef == "" || seen[targetRef] {
				continue
			}
			seen[targetRef] = true
			snapshot := map[string]any{}
			for _, key := range []string{
				"targetRef",
				"exists",
				"contentHash",
				"contentComplete",
				"safeForFileWrite",
				"redacted",
				"truncated",
				"isBinary",
				"size",
				"source",
				"error",
			} {
				if value, ok := item[key]; ok && value != nil {
					snapshot[key] = CompactContextValue(value, 1)
				}
			}
			if source != "" {
				snapshot["contextSource"] = source
			}
			ret = append(ret, snapshot)
			if len(ret) >= 20 {
				return
			}
		}
	}
	add(input["targetSnapshots"], "lineage_target")
	if len(ret) < 20 {
		add(input["failureTargetRepairContext"], "failure_target")
	}
	if len(ret) < 20 {
		add(input["patchRepairContext"], "patch_target")
	}
	return ret
}

// source: continuation_values.go

func MapSlice(value any) []map[string]any {
	switch typed := value.(type) {
	case []map[string]any:
		return typed
	case []any:
		ret := make([]map[string]any, 0, len(typed))
		for _, item := range typed {
			if mapped, ok := item.(map[string]any); ok {
				ret = append(ret, mapped)
			}
		}
		return ret
	default:
		return nil
	}
}

func stringSliceFromAny(value any) []string {
	switch typed := value.(type) {
	case []string:
		return contextregistrycore.CloneStrings(typed)
	case []any:
		ret := make([]string, 0, len(typed))
		for _, item := range typed {
			if text, ok := item.(string); ok {
				ret = append(ret, text)
			}
		}
		return ret
	default:
		return nil
	}
}

func mapValue(value any) map[string]any {
	typed, _ := value.(map[string]any)
	return typed
}

func definitionIDsFromContexts(items []map[string]any, key string) []string {
	ret := make([]string, 0, len(items))
	for _, item := range items {
		if id := strings.TrimSpace(stringFromMap(item, key)); id != "" {
			ret = append(ret, id)
		}
	}
	return ret
}

func stringFromMap(values map[string]any, key string) string {
	if values == nil {
		return ""
	}
	value, _ := values[key].(string)
	return value
}

func stringFromPayload(payload map[string]any, key string) string {
	if payload == nil {
		return ""
	}
	value, _ := payload[key].(string)
	return strings.TrimSpace(value)
}
