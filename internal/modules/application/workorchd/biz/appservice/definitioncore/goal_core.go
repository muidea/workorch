package definitioncore

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"strings"
	"time"

	workspacemodel "github.com/muidea/workorch/internal/modules/kernel/workspace/pkg/models"
)

// source: definition.go

// Package definitioncore contains pure Goal and DoD mapping, normalization, and
// consolidation helpers for the appservice definition facade.

// source: ids.go

func GenerateBusinessID(prefix string) string {
	var raw [8]byte
	if _, err := rand.Read(raw[:]); err == nil {
		return prefix + "-" + hex.EncodeToString(raw[:])
	}
	return fmt.Sprintf("%s-%d", prefix, time.Now().UTC().UnixNano())
}

// source: goal_markdown.go

func formatStructuredGoalMarkdown(lines []string) string {
	ret := make([]string, 0, len(lines))
	blank := false
	for _, line := range lines {
		trimmedRight := strings.TrimRight(line, " \t")
		trimmed := strings.TrimSpace(trimmedRight)
		if trimmed == "" {
			if len(ret) > 0 {
				blank = true
			}
			continue
		}
		if blank {
			ret = append(ret, "")
			blank = false
		}
		ret = append(ret, trimmedRight)
	}
	return strings.TrimSpace(strings.Join(ret, "\n"))
}

// source: goal.go

func LatestWorkspaceGoal(items []*workspacemodel.Goal) *workspacemodel.Goal {
	for i := len(items) - 1; i >= 0; i-- {
		if items[i] != nil && strings.TrimSpace(items[i].Text) != "" {
			return items[i]
		}
	}
	return nil
}

func MergedGoalText(existing []*workspacemodel.Goal, appended string) string {
	seen := map[string]struct{}{}
	parts := make([]string, 0, len(existing)+1)
	for _, item := range existing {
		if item == nil {
			continue
		}
		text := FormatGoalDefinitionText(item.Text)
		if text == "" {
			continue
		}
		if _, ok := seen[text]; ok {
			continue
		}
		seen[text] = struct{}{}
		parts = append(parts, text)
	}
	for _, entry := range NormalizeGoalTextAdditionEntries(appended) {
		if _, ok := seen[entry]; !ok {
			seen[entry] = struct{}{}
			parts = append(parts, entry)
		}
	}
	return strings.TrimSpace(strings.Join(parts, "\n"))
}

// source: goal_text.go

func FormatGoalDefinitionText(text string) string {
	entries := NormalizeGoalTextEntries(text)
	return strings.TrimSpace(strings.Join(entries, "\n"))
}

func NormalizeGoalTextAdditionEntries(text string) []string {
	return NormalizeGoalTextEntries(text)
}

func NormalizeGoalTextEntries(text string) []string {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil
	}
	text = NormalizeGoalNewlines(text)
	lines := strings.Split(text, "\n")
	hasStructure := false
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		if strings.HasPrefix(trimmed, "#") || strings.HasPrefix(trimmed, "- ") || strings.HasPrefix(trimmed, "* ") || strings.HasPrefix(trimmed, "+ ") || strings.HasPrefix(trimmed, "• ") {
			hasStructure = true
			break
		}
	}
	if hasStructure {
		if formatted := formatStructuredGoalMarkdown(lines); formatted != "" {
			return []string{formatted}
		}
		return nil
	}
	parts := make([]string, 0, len(lines))
	for _, line := range lines {
		for _, part := range strings.FieldsFunc(line, func(r rune) bool {
			return r == ';' || r == '；'
		}) {
			part = strings.TrimSpace(part)
			if part == "" {
				continue
			}
			parts = append(parts, part)
		}
	}
	if len(parts) == 0 {
		return nil
	}
	ret := make([]string, 0, len(parts))
	for _, part := range parts {
		ret = append(ret, "- "+part)
	}
	return ret
}

func NormalizeGoalNewlines(text string) string {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		lines[i] = strings.TrimRight(line, " \t")
	}
	return strings.TrimSpace(strings.Join(lines, "\n"))
}
