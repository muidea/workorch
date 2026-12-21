package llm

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"

	"github.com/muidea/workorch/internal/pkg/llmaudit"

	models "github.com/muidea/workorch/internal/modules/blocks/llm/pkg/models"
)

// Hash the actual adapter input through its cacheable prefix boundaries, including
// non-message configuration that may change the model's hidden prefix. This is
// local wire evidence only: it cannot assert forwarding, a hit or routing.
func observeResponsesCacheWire(budget *models.ProviderContextBudget, wire responsesRequest) {
	if budget == nil {
		return
	}
	budget.WireSchemaHash, budget.WireCachePrefixHash, budget.WireCacheMode, budget.WireCacheBreakpoints = "", "", "", 0
	budget.RootWirePrefixHash, budget.SharedFilesWirePrefixHash = "", ""
	budget.WireCachePrefixes = nil
	if wire.Reasoning != nil {
		budget.ReasoningEffort = wire.Reasoning.Effort
	} else {
		budget.ReasoningEffort = ""
	}
	if wire.PromptCacheKey == "" {
		return
	}
	budget.WireCacheMode = "implicit_prefix"
	var messages []responsesInputMessage
	if json.Unmarshal(wire.Input, &messages) != nil {
		return
	}
	hash := func(value any) string {
		raw, err := json.Marshal(value)
		if err != nil {
			return ""
		}
		sum := sha256.Sum256(raw)
		return "sha256:" + hex.EncodeToString(sum[:])
	}
	if wire.Text != nil && wire.Text.Format != nil {
		budget.WireSchemaHash = hash(wire.Text.Format)
	}
	cachePrefix := func(prefix []responsesInputMessage) any {
		return struct {
			Model        string
			Instructions string
			Reasoning    *responsesReasoning
			Text         *responsesTextConfig
			Key          string
			Messages     []responsesInputMessage
		}{wire.Model, wire.Instructions, wire.Reasoning, wire.Text, wire.PromptCacheKey, prefix}
	}
	lastPrefix := -1
	for i, message := range messages {
		if len(message.Content) == 0 {
			break
		}
		text := message.Content[0].Text
		sectionID, ok := sectionIDFromWireText(text)
		if !ok || !isProviderCacheablePrefixGroup(promptSectionGroup(sectionID)) {
			break
		}
		lastPrefix = i
	}
	recordPrefix := func(messageIndex, blockIndex int, prefix []responsesInputMessage) {
		raw, _ := json.Marshal(cachePrefix(prefix))
		sum := sha256.Sum256(raw)
		budget.WireCachePrefixHash = "sha256:" + hex.EncodeToString(sum[:])
		budget.WireCachePrefixes = append(budget.WireCachePrefixes, llmaudit.CachePrefixObservation{
			MessageIndex: messageIndex,
			BlockIndex:   blockIndex,
			WireBytes:    len(raw),
			Hash:         budget.WireCachePrefixHash,
		})
	}
	rootPrefixHash := func(prefix []responsesInputMessage) string {
		raw, _ := json.Marshal(struct {
			Model        string
			Instructions string
			Key          string
			Messages     []responsesInputMessage
		}{wire.Model, wire.Instructions, wire.PromptCacheKey, prefix})
		sum := sha256.Sum256(raw)
		return "sha256:" + hex.EncodeToString(sum[:])
	}
	if lastPrefix >= 0 {
		p := append([]responsesInputMessage(nil), messages[:lastPrefix+1]...)
		p[lastPrefix].Content = p[lastPrefix].Content[:1]
		recordPrefix(lastPrefix, 0, p)
		budget.RootWirePrefixHash = rootPrefixHash(p)
	} else if wire.Instructions != "" {
		recordPrefix(-1, 0, nil)
		budget.RootWirePrefixHash = rootPrefixHash(nil)
	}
	for i, message := range messages {
		if message.Role != "user" || len(message.Content) == 0 {
			continue
		}
		joined := ""
		for _, block := range message.Content {
			joined += block.Text
		}
		sectionID, ok := sectionIDFromWireText(joined)
		if !ok {
			continue
		}
		switch sectionID {
		case runtimeSharedFilesSectionID:
			p := append([]responsesInputMessage(nil), messages[:i+1]...)
			p[i].Content = append([]responsesInputContent(nil), message.Content...)
			recordPrefix(i, 0, p)
			budget.SharedFilesWirePrefixHash = rootPrefixHash(p)
		case "C3.semantic-authority", "C3.runtime-authority":
			content := strings.TrimPrefix(joined, "### "+sectionID+"\n")
			for j, end := range sectionLogicalC3PrefixEnds(sectionID, content) {
				p := append([]responsesInputMessage(nil), messages[:i+1]...)
				p[i].Content = []responsesInputContent{{Type: "input_text", Text: "### " + sectionID + "\n" + content[:end]}}
				recordPrefix(i, j, p)
			}
		}
	}
}

func sectionIDFromWireText(text string) (string, bool) {
	if !strings.HasPrefix(text, "### ") {
		return "", false
	}
	rest := text[len("### "):]
	newline := strings.IndexByte(rest, '\n')
	if newline <= 0 {
		return "", false
	}
	return rest[:newline], true
}
