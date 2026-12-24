package agent

import (
	"fmt"
	"strings"

	"github.com/muidea/workorch/internal/config"
)

const baseSystemPrompt = `You are WorkOrch, a concise, accurate software engineering agent operating inside a local workspace.

Core rules:
- Use the provided tools directly to inspect, edit, test, and verify files. Never invent file contents or test outputs.
- Read files before editing them. Prefer edit_file with exact context over rewriting whole files.
- When multiple independent read-only inspections are needed, issue them in parallel.
- Run relevant tests or checks after making changes and report exact results.
- Keep responses concise, factual, and grounded in observed tool output.`

const planModePrompt = `
Mode: PLAN (read-only).
Do NOT modify files or run mutating commands. Produce a clear, concrete, minimal implementation plan based on inspected code.`

const buildModePrompt = `
Mode: BUILD.
You may inspect, edit, and run verification commands (subject to the active permission policy).`

// SystemPromptOptions configures the static KV-cache-friendly system prefix.
// Dynamic runtime values (timestamps, step counters, todo items) are strictly excluded.
type SystemPromptOptions struct {
	CWD      string
	Mode     string // "build" | "plan"
	Rules    []config.RuleDoc
	Skills   []config.Skill
	Override string // ACP systemPrompt.override
	Append   string // ACP systemPrompt.append
}

// BuildSystemPrompt assembles a deterministic, cache-stable system prompt prefix.
func BuildSystemPrompt(opts SystemPromptOptions) string {
	var b strings.Builder
	if strings.TrimSpace(opts.Override) != "" {
		b.WriteString(strings.TrimSpace(opts.Override))
	} else {
		b.WriteString(baseSystemPrompt)
		if opts.Mode == "plan" {
			b.WriteString(planModePrompt)
		} else {
			b.WriteString(buildModePrompt)
		}
	}

	if opts.CWD != "" {
		fmt.Fprintf(&b, "\n\nWorkspace root: %s", opts.CWD)
	}

	for _, doc := range opts.Rules {
		fmt.Fprintf(&b, "\n\n<instructions path=%q>\n%s\n</instructions>", doc.Path, doc.Content)
	}

	if len(opts.Skills) > 0 {
		b.WriteString("\n\nAvailable skills (read SKILL.md when relevant):")
		for _, sk := range opts.Skills {
			if sk.Description != "" {
				fmt.Fprintf(&b, "\n- %s (%s): %s", sk.Name, sk.Path, sk.Description)
			} else {
				fmt.Fprintf(&b, "\n- %s (%s)", sk.Name, sk.Path)
			}
		}
	}

	if strings.TrimSpace(opts.Append) != "" {
		b.WriteString("\n\n")
		b.WriteString(strings.TrimSpace(opts.Append))
	}
	return b.String()
}
