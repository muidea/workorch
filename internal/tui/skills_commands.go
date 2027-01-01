package tui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/muidea/workorch/internal/config"
	"github.com/muidea/workorch/internal/permission"
)

const maxTUISkillDisplayBytes = 16 * 1024

func (m *Model) reloadActiveSkills() []config.Skill {
	if m.reloadSkills != nil {
		return m.reloadSkills()
	}
	var allowed, denied []string
	if m.cfg != nil {
		allowed = m.cfg.AllowedRoots
		denied = m.cfg.DeniedPaths
	}
	skills := config.DiscoverSkillsWithRoots(m.cwd, allowed, denied)
	m.engine.SetSkills(skills)
	return skills
}

func formatSkillNames(skills []config.Skill) string {
	names := make([]string, 0, len(skills))
	for _, sk := range skills {
		names = append(names, sk.Name)
	}
	return strings.Join(names, ", ")
}

func parseGlobalAndArgs(args []string) (global bool, rest []string) {
	for _, a := range args {
		if a == "--global" || a == "-g" {
			global = true
			continue
		}
		rest = append(rest, a)
	}
	return global, rest
}

func (m *Model) handleSkillsCommand(rawArgs string) slashOutcome {
	fields := strings.Fields(rawArgs)
	sub := ""
	var rest []string
	if len(fields) > 0 {
		sub = strings.ToLower(fields[0])
		rest = fields[1:]
	}

	switch sub {
	case "", "list":
		skills := m.engine.Skills()
		if len(skills) == 0 {
			return slashOutcome{
				handled: true,
				notice: strings.Join([]string{
					"No skills discovered.",
					"Use skill-hub to discover and install skills:",
					"  /skills avail [pattern]   List skills in skill-hub repositories",
					"  /skills use <id>          Enable and apply a skill to .agents/skills",
					"  /skills status [--global] Inspect skill-hub status",
				}, "\n"),
			}
		}
		lines := make([]string, 0, len(skills)+1)
		lines = append(lines, fmt.Sprintf("Skills (%d):", len(skills)))
		for _, sk := range skills {
			p := sk.Path
			if rel, err := filepath.Rel(m.cwd, p); err == nil && !strings.HasPrefix(rel, "..") {
				p = filepath.ToSlash(rel)
			}
			var tags []string
			if sk.Scope != "" {
				tags = append(tags, string(sk.Scope))
			}
			if sk.Version != "" {
				tags = append(tags, "v"+sk.Version)
			}
			meta := ""
			if len(tags) > 0 {
				meta = " [" + strings.Join(tags, ", ") + "]"
			}
			if sk.Description != "" {
				lines = append(lines, fmt.Sprintf("  %s%s (%s): %s", sk.Name, meta, p, sk.Description))
			} else {
				lines = append(lines, fmt.Sprintf("  %s%s (%s)", sk.Name, meta, p))
			}
		}
		return slashOutcome{handled: true, notice: strings.Join(lines, "\n")}

	case "show":
		if len(rest) == 0 {
			return slashOutcome{handled: true, notice: "Usage: /skills show <name>"}
		}
		target := rest[0]
		var found *config.Skill
		skills := m.engine.Skills()
		for i := range skills {
			if skills[i].Name == target {
				found = &skills[i]
				break
			}
		}
		if found == nil {
			return slashOutcome{handled: true, notice: fmt.Sprintf("Skill %q not found. Run /skills to list discovered skills.", target)}
		}
		data, err := os.ReadFile(found.Path)
		if err != nil {
			return slashOutcome{handled: true, notice: fmt.Sprintf("Failed to read %s: %v", found.Path, err)}
		}
		truncated := false
		if len(data) > maxTUISkillDisplayBytes {
			data = data[:maxTUISkillDisplayBytes]
			truncated = true
		}
		header := fmt.Sprintf("Skill: %s", found.Name)
		if found.Scope != "" {
			header += fmt.Sprintf(" [%s]", found.Scope)
		}
		if found.Version != "" {
			header += fmt.Sprintf(" v%s", found.Version)
		}
		body := strings.TrimSpace(string(data))
		if truncated {
			body += "\n... [truncated at 16KB]"
		}
		return slashOutcome{
			handled: true,
			notice:  fmt.Sprintf("%s\nPath: %s\n\n%s", header, found.Path, body),
		}

	case "reload":
		if m.running {
			return slashOutcome{handled: true, notice: "Busy — press Esc or Ctrl+C to cancel the active operation first."}
		}
		skills := m.reloadActiveSkills()
		if len(skills) == 0 {
			return slashOutcome{handled: true, notice: "Reloaded skills: 0 discovered."}
		}
		return slashOutcome{handled: true, notice: fmt.Sprintf("Reloaded skills: %d (%s)", len(skills), formatSkillNames(skills))}

	case "status":
		if m.running {
			return slashOutcome{handled: true, notice: "Busy — press Esc or Ctrl+C to cancel the active operation first."}
		}
		global, _ := parseGlobalAndArgs(rest)
		client := config.NewSkillHubClient(m.cwd)
		ctx, cancel := context.WithCancel(context.Background())
		m.startRunning(cancel, "Checking skill-hub status…")
		return slashOutcome{
			handled: true,
			cmd: tea.Batch(m.spinner.Tick, func() tea.Msg {
				out, err := client.Status(ctx, global)
				if err != nil && errors.Is(ctx.Err(), context.Canceled) {
					err = context.Canceled
				}
				return asyncOpDoneMsg{kind: "skills", output: out, err: err}
			}),
		}

	case "avail":
		if m.running {
			return slashOutcome{handled: true, notice: "Busy — press Esc or Ctrl+C to cancel the active operation first."}
		}
		pattern := ""
		if len(rest) > 0 {
			pattern = rest[0]
		}
		client := config.NewSkillHubClient(m.cwd)
		ctx, cancel := context.WithCancel(context.Background())
		m.startRunning(cancel, "Querying skill-hub repositories…")
		return slashOutcome{
			handled: true,
			cmd: tea.Batch(m.spinner.Tick, func() tea.Msg {
				out, err := client.ListAvailable(ctx, pattern)
				if err != nil && errors.Is(ctx.Err(), context.Canceled) {
					err = context.Canceled
				}
				return asyncOpDoneMsg{kind: "skills", output: out, err: err}
			}),
		}

	case "use", "remove", "sync":
		if m.running {
			return slashOutcome{handled: true, notice: "Busy — press Esc or Ctrl+C to cancel the active operation first."}
		}
		if m.engine.PermissionMode() == permission.ModeReadOnly {
			return slashOutcome{
				handled: true,
				notice:  "Cannot modify skills in read_only permission mode; switch via /perm ask or /perm full_auto first.",
			}
		}
		global, args := parseGlobalAndArgs(rest)
		if (sub == "use" || sub == "remove") && len(args) == 0 {
			return slashOutcome{handled: true, notice: fmt.Sprintf("Usage: /skills %s <id> [--global]", sub)}
		}
		client := config.NewSkillHubClient(m.cwd)
		reload := m.reloadSkills
		var allowed, denied []string
		if m.cfg != nil {
			allowed = append([]string(nil), m.cfg.AllowedRoots...)
			denied = append([]string(nil), m.cfg.DeniedPaths...)
		}
		cwd := m.cwd
		eng := m.engine

		statusText := "Updating skills via skill-hub…"
		if sub == "sync" {
			statusText = "Syncing skill-hub repositories…"
		}
		ctx, cancel := context.WithCancel(context.Background())
		m.startRunning(cancel, statusText)
		return slashOutcome{
			handled: true,
			cmd: tea.Batch(m.spinner.Tick, func() tea.Msg {
				var out string
				var err error
				switch sub {
				case "use":
					out, err = client.UseAndApply(ctx, args[0], global)
				case "remove":
					out, err = client.Remove(ctx, args[0], global)
				case "sync":
					out, err = client.Sync(ctx, global)
				}
				if err != nil {
					if errors.Is(ctx.Err(), context.Canceled) {
						err = context.Canceled
					}
					return asyncOpDoneMsg{kind: "skills", err: err}
				}
				if errors.Is(ctx.Err(), context.Canceled) {
					return asyncOpDoneMsg{kind: "skills", err: context.Canceled}
				}
				var skills []config.Skill
				if reload != nil {
					skills = reload()
				} else {
					skills = config.DiscoverSkillsWithRoots(cwd, allowed, denied)
					eng.SetSkills(skills)
				}
				return asyncOpDoneMsg{
					kind:   "skills",
					output: fmt.Sprintf("%s\nActive skills: %d", out, len(skills)),
				}
			}),
		}

	default:
		return slashOutcome{
			handled: true,
			notice:  fmt.Sprintf("Unknown /skills subcommand %q (usage: /skills [list|show|reload|status|avail|use|remove|sync])", sub),
		}
	}
}
