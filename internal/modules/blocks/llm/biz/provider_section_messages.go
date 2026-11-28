package llm

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"slices"
	"strings"

	llmmodels "github.com/muidea/workorch/internal/modules/blocks/llm/pkg/models"
)

type responsesInputMessage struct {
	Type    string                  `json:"type,omitempty"`
	Role    string                  `json:"role"`
	Content []responsesInputContent `json:"content"`
}

type responsesInputContent struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

func usesSectionMessages(request llmmodels.ProviderRequest) bool {
	return request.PromptContext != nil && request.PromptContext.MessageLayout == llmmodels.PromptMessageLayoutSectionsV1
}

func sectionLogicalC3PrefixEnds(sectionID, content string) []int {
	if sectionID != "C3.semantic-authority" && sectionID != "C3.runtime-authority" {
		return nil
	}
	// At most three logical C3 prefix boundaries plus C2: content, complete work, authority.
	// Used for local wire-prefix observation; wire items stay unsplit for implicit prefix caching.
	ends := []int{}
	if sectionID == "C3.semantic-authority" {
		if end := semanticContentPrefixEnd(content); end > 0 {
			ends = append(ends, end)
		}
		if end := semanticWorkPrefixEnd(content); end > 0 && (len(ends) == 0 || end > ends[len(ends)-1]) {
			ends = append(ends, end)
		}
		if len(ends) == 0 {
			if end := semanticManifestPrefixEnd(content); end > 0 {
				ends = append(ends, end)
			}
			if end := semanticManifestGenerationPrefixEnd(content); end > 0 && (len(ends) == 0 || end > ends[len(ends)-1]) {
				ends = append(ends, end)
			}
		}
	} else {
		if end := operationsAuthorityPrefixEnd(content); end > 0 {
			ends = append(ends, end)
		}
	}
	if len(ends) == 0 || ends[len(ends)-1] < len(content) {
		ends = append(ends, len(content))
	}
	return ends
}

// sectionMessages preserves real roles and exact section content. In particular,
// cacheable user data must not become developer instructions for cache reuse.
func sectionMessages(request llmmodels.ProviderRequest, prefixOnly bool) []responsesInputMessage {
	var messages []responsesInputMessage
	for _, section := range request.PromptContext.Sections {
		if prefixOnly && !isProviderCacheablePrefixGroup(promptSectionGroup(section.ID)) {
			break
		}
		role := section.Role
		if role == "system" {
			role = "developer"
		}
		messages = append(messages, responsesInputMessage{
			Type:    "message",
			Role:    role,
			Content: []responsesInputContent{{Type: "input_text", Text: "### " + section.ID + "\n" + section.Content}},
		})
	}
	return messages
}

// splitResponsesSectionMessages hoists contiguous leading developer messages
// (system-role C0-C2 contract sections) into top-level Responses instructions
// while preserving all user-role sections in input[]. At least one message is
// always retained in input[].
func splitResponsesSectionMessages(messages []responsesInputMessage) (string, []responsesInputMessage) {
	if len(messages) == 0 {
		return "", nil
	}
	lead := 0
	for lead < len(messages) && messages[lead].Role == "developer" {
		lead++
	}
	if lead == len(messages) {
		lead--
	}
	if lead == 0 {
		rest := make([]responsesInputMessage, len(messages))
		copy(rest, messages)
		return "", rest
	}
	parts := make([]string, 0, lead)
	for _, msg := range messages[:lead] {
		var b strings.Builder
		for _, block := range msg.Content {
			b.WriteString(block.Text)
		}
		parts = append(parts, b.String())
	}
	rest := make([]responsesInputMessage, len(messages[lead:]))
	copy(rest, messages[lead:])
	return strings.Join(parts, "\n\n"), rest
}

func sectionMessagePrefixHash(request llmmodels.ProviderRequest) string {
	prefix, _ := json.Marshal(sectionMessages(request, true)) // concrete strings only
	sum := sha256.Sum256(prefix)
	return "sha256:" + hex.EncodeToString(sum[:])
}

func responsesPromptCacheKey(request llmmodels.ProviderRequest) string {
	if request.FrozenCacheKey != "" {
		return request.FrozenCacheKey
	}
	if !usesSectionMessages(request) {
		return ""
	}
	// No physical-call identity, review kind, timestamp, endpoint or credential.
	// Scope and actual rendered content, including roles, isolate cache reuse.
	identity, _ := json.Marshal(struct {
		Version      string
		Workspace    string
		Provider     string
		Model        string
		SchemaScope  string
		SchemaFormat string
		JSONSchema   bool
		RawText      bool
		Reasoning    string
		PrefixHash   string
	}{"workorch.section-cache.instructions", request.WorkspaceID, request.Config.ID, request.Model, responsesCacheSchemaScope(request), request.SchemaFormat, request.Config.Capabilities.JSONSchemaResponse, request.RawTextOutput, request.ReasoningEffort, sectionMessagePrefixHash(request)})
	sum := sha256.Sum256(identity)
	var uuid [16]byte
	copy(uuid[:], sum[:16])
	uuid[6] = (uuid[6] & 0x0f) | 0x50
	uuid[8] = (uuid[8] & 0x3f) | 0x80
	encoded := hex.EncodeToString(uuid[:])
	return encoded[0:8] + "-" + encoded[8:12] + "-" + encoded[12:16] + "-" + encoded[16:20] + "-" + encoded[20:32]
}

// Runtime schemas bind the current manifest, plan step and batch. Those are
// independently checked on every response, but are volatile cache scope. Only
// the LLM owner's exact known C0 contract selects its stable schema family;
// neither a caller's hash nor a claimed prompt version is sufficient. Unknown
// contracts retain full schema isolation. This is a routing hint, never proof
// that a schema, response, manifest or operation has passed admission.
func responsesCacheSchemaScope(request llmmodels.ProviderRequest) string {
	if request.ValidatePromptLayout() == nil && usesSectionMessages(request) {
		first := request.PromptContext.Sections[0]
		if first.Role == "system" {
			switch request.PromptContext.SchemaVersion {
			case "workorch.runtime_candidate_prompt":
				if first.ID == "C0.runtime-candidate-contract" && first.Content == runtimeCandidateContractCatalogCurrent() {
					var parsed map[string]any
					if json.Unmarshal([]byte(strings.TrimSpace(request.Schema)), &parsed) == nil && parsed != nil {
						switch detectResponsesStrictSchemaStage(request, parsed) {
						case "runtime_candidate_assessment":
							return "runtime/assessment-schema"
						case "runtime_candidate_governance":
							return "runtime/governance-schema"
						}
					}
					return "runtime/operations-schema"
				}
			case "workorch.runtime_semantic_plan_prompt":
				if first.ID == "C0.runtime-semantic-contract" && first.Content == runtimeSemanticPlanContractCatalog() {
					return "runtime/semantic-plan-schema"
				}
			}
		}
	}
	return "exact-schema:" + request.Schema
}

func responsesWirePayloadForRequest(request *llmmodels.ProviderRequest) (string, json.RawMessage) {
	if !usesSectionMessages(*request) {
		wire, _ := json.Marshal(responsesInputForRequest(request))
		return "", wire
	}
	// Recompute from actual content; caller-supplied hashes/plans never select
	// the wire cache identity. The shared budget is owner-local audit metadata.
	attachProviderCachePlan(request)
	request.ContextBudget.PromptCaptured = true
	request.ContextBudget.IncludedSections = nil
	for _, s := range request.PromptContext.Sections {
		request.ContextBudget.IncludedSections = append(request.ContextBudget.IncludedSections, s.ID)
	}
	var messages []responsesInputMessage
	if len(request.FrozenSectionMessages) > 0 {
		if json.Unmarshal(request.FrozenSectionMessages, &messages) != nil {
			return "", append(json.RawMessage(nil), request.FrozenSectionMessages...)
		}
	} else {
		messages = sectionMessages(*request, false)
	}
	instructions, inputMessages := splitResponsesSectionMessages(messages)
	wire, _ := json.Marshal(inputMessages)
	return instructions, wire
}

// Return the exact complete work prefix; content has its own earlier boundary.
func semanticWorkPrefixEnd(content string) int {
	_, end := jsonFieldRange(content, "workContext")
	return end
}

// jsonFieldRange returns offsets into the original JSON, not re-marshaled text.
func jsonFieldRange(content, field string) (start, end int) {
	d := json.NewDecoder(bytes.NewBufferString(content))
	if token, err := d.Token(); err != nil || token != json.Delim('{') {
		return 0, 0
	}
	for d.More() {
		key, err := d.Token()
		if err != nil {
			return 0, 0
		}
		var raw json.RawMessage
		if d.Decode(&raw) != nil {
			return 0, 0
		}
		if key == field && string(raw) != "null" {
			start, end = int(d.InputOffset())-len(raw), int(d.InputOffset())
		}
	}
	if _, err := d.Token(); err != nil {
		return 0, 0
	}
	if _, err := d.Token(); err != io.EOF {
		return 0, 0
	}
	return
}

func semanticContentPrefixEnd(content string) int {
	start, end := jsonFieldRange(content, "workContext")
	if end == 0 {
		return 0
	}
	innerStart, innerEnd := jsonFieldRange(content[start:end], "content")
	if innerEnd == 0 {
		return 0
	}
	_, bodiesEnd := jsonFieldRange(content[start+innerStart:start+innerEnd], "Snapshots")
	if bodiesEnd == 0 {
		return 0
	}
	return start + innerStart + bodiesEnd
}

func semanticManifestPrefixEnd(content string) int {
	return jsonPrefixEndBeforeKeys(content, "manifest", "batchId", "batchSequence", "batchCoverageWorkItemIds")
}

func semanticManifestGenerationPrefixEnd(content string) int {
	mStart, mEnd := jsonFieldRange(content, "manifest")
	if mEnd == 0 {
		return 0
	}
	end := jsonPrefixEndBeforeKeys(content[mStart:mEnd], "coverageItems", "failureInputReviewSubjectHash", "hash", "proofObligations", "implementationPurpose")
	if end <= 0 {
		return 0
	}
	return mStart + end
}

func operationsAuthorityPrefixEnd(content string) int {
	return jsonPrefixEndBeforeKeys(content, "decision", "transaction")
}

func jsonPrefixEndBeforeKeys(content string, stopKeys ...string) int {
	d := json.NewDecoder(bytes.NewBufferString(content))
	if token, err := d.Token(); err != nil || token != json.Delim('{') {
		return 0
	}
	lastEnd := 0
	hit := false
	for d.More() {
		keyToken, err := d.Token()
		if err != nil {
			return 0
		}
		key, ok := keyToken.(string)
		if !ok {
			return 0
		}
		var raw json.RawMessage
		if d.Decode(&raw) != nil {
			return 0
		}
		if !hit && slices.Contains(stopKeys, key) {
			hit = true
		}
		if !hit {
			lastEnd = int(d.InputOffset())
		}
	}
	if _, err := d.Token(); err != nil {
		return 0
	}
	if _, err := d.Token(); err != io.EOF {
		return 0
	}
	if !hit {
		return 0
	}
	return lastEnd
}
