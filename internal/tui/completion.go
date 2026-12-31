package tui

import (
	"fmt"
	"io/fs"
	"path/filepath"
	"sort"
	"strings"
)

type slashCommandDef struct {
	Name string
	Args string
	Desc string
}

var slashCommands = []slashCommandDef{
	{Name: "/plan", Desc: "Switch to read-only PLAN mode"},
	{Name: "/build", Desc: "Switch to BUILD mode"},
	{Name: "/perm", Args: "[read_only|ask|full_auto|reset]", Desc: "Adjust permission policy or grants"},
	{Name: "/setup", Desc: "Launch interactive LLM provider setup wizard"},
	{Name: "/provider", Args: "[list|use|default|add|set|key|remove]", Desc: "Manage or switch configured providers"},
	{Name: "/model", Args: "[id|provider/id|list|add|remove|default]", Desc: "View, switch, or configure models"},
	{Name: "/effort", Args: "[none|low|medium|high|max|off]", Desc: "View or set reasoning effort"},
	{Name: "/compact", Desc: "Summarize earlier conversation"},
	{Name: "/undo", Desc: "Restore latest git checkpoint"},
	{Name: "/diff", Desc: "Show current git diff summary"},
	{Name: "/trace", Desc: "Show token, cache%, and timing stats"},
	{Name: "/status", Desc: "Show session, rules, skills, tools, and cache status"},
	{Name: "/skills", Args: "[list|show|reload|status|avail|use|remove|sync]", Desc: "Inspect or manage skills via skill-hub"},
	{Name: "/mcp", Args: "[reload]", Desc: "List MCP tools or reload connections"},
	{Name: "/export", Args: "[path]", Desc: "Export conversation as Markdown"},
	{Name: "/init", Desc: "Scan repository and update AGENTS.md"},
	{Name: "/new", Desc: "Start a fresh persisted session"},
	{Name: "/sessions", Args: "[id]", Desc: "Browse or resume saved sessions"},
	{Name: "/clear", Desc: "Clear active conversation context"},
	{Name: "/help", Desc: "Show commands and shortcuts"},
	{Name: "/exit", Desc: "Exit WorkOrch"},
}

type completionKind int

const (
	completionNone completionKind = iota
	completionSlash
	completionPermArg
	completionProviderArg
	completionModelArg
	completionReasoningArg
	completionSkillsArg
	completionMCPArg
	completionFile
)

type completionItem struct {
	Label  string
	Detail string
	Insert string
}

type completionState struct {
	kind     completionKind
	items    []completionItem
	selected int
	// tokenStart is the byte offset of the @ token in the input value when kind == completionFile.
	tokenStart int
}

const (
	maxCompletionItems = 8
	maxIndexedFiles    = 2000
)

var permArgOptions = []struct {
	name string
	desc string
}{
	{name: "read_only", desc: "Read-only: block edits, shell & external paths"},
	{name: "ask", desc: "Ask approval for edits, shell & external paths"},
	{name: "full_auto", desc: "Auto-allow workspace edits & shell"},
	{name: "reset", desc: "Clear cached allow_session grants"},
}

var reasoningArgOptions = []struct {
	name string
	desc string
}{
	{name: "none", desc: "Disable thinking mode explicitly"},
	{name: "low", desc: "Faster responses, lower thinking budget"},
	{name: "medium", desc: "Balanced reasoning effort"},
	{name: "high", desc: "Deep reasoning for complex tasks"},
	{name: "max", desc: "Maximum reasoning depth"},
	{name: "off", desc: "Clear explicit reasoning effort override"},
}

var providerArgOptions = []struct {
	name string
	desc string
}{
	{name: "list", desc: "List configured providers (keys redacted)"},
	{name: "use", desc: "Switch active provider for this session"},
	{name: "default", desc: "Set and persist default provider"},
	{name: "add", desc: "Add or update a provider in config.toml"},
	{name: "set", desc: "Update a provider field in config.toml"},
	{name: "key", desc: "Set API key (masked prompt if omitted)"},
	{name: "remove", desc: "Remove a provider from config.toml"},
}

var skillsArgOptions = []struct {
	name string
	desc string
}{
	{name: "list", desc: "List discovered project and global skills"},
	{name: "show", desc: "Display SKILL.md metadata and body"},
	{name: "reload", desc: "Rescan skill directories and update prompt"},
	{name: "status", desc: "Check skill-hub status [--global]"},
	{name: "avail", desc: "List available skills in skill-hub"},
	{name: "use", desc: "Enable and apply a skill [--global]"},
	{name: "remove", desc: "Remove a skill-hub-managed skill [--global]"},
	{name: "sync", desc: "Sync skill-hub repos & refresh [--global]"},
}

var mcpArgOptions = []struct {
	name string
	desc string
}{
	{name: "reload", desc: "Reconnect MCP servers and refresh tools"},
}

func (m *Model) updateCompletion() {
	val := m.input.Value()
	if val == "" || m.pending != nil || m.pickerOpen || m.permPickerOpen || m.setupWizard != nil {
		m.completion = completionState{}
		return
	}

	// 1a. Argument completion for /perm, /effort, and /mcp.
	if !strings.Contains(val, "\n") && strings.HasPrefix(val, "/") {
		lower := strings.ToLower(val)
		matchArg := func(pfx string, kind completionKind, opts []struct{ name, desc string }) bool {
			if !strings.HasPrefix(lower, pfx) {
				return false
			}
			rest := lower[len(pfx):]
			if strings.Contains(rest, " ") {
				return false
			}
			var items []completionItem
			for _, opt := range opts {
				if strings.HasPrefix(opt.name, rest) {
					items = append(items, completionItem{
						Label:  opt.name,
						Detail: opt.desc,
						Insert: val[:len(pfx)] + opt.name,
					})
				}
			}
			if len(items) == 0 {
				m.completion = completionState{}
				return true
			}
			sel := m.completion.selected
			if m.completion.kind != kind || sel >= len(items) {
				sel = 0
			}
			m.completion = completionState{kind: kind, items: items, selected: sel}
			return true
		}
		if matchArg("/perm ", completionPermArg, permArgOptions) ||
			matchArg("/effort ", completionReasoningArg, reasoningArgOptions) ||
			matchArg("/mcp ", completionMCPArg, mcpArgOptions) {
			return
		}
		if strings.HasPrefix(lower, "/skills show ") {
			var opts []struct{ name, desc string }
			for _, sk := range m.engine.Skills() {
				desc := sk.Description
				if desc == "" && sk.Scope != "" {
					desc = string(sk.Scope)
				}
				opts = append(opts, struct{ name, desc string }{name: sk.Name, desc: desc})
			}
			if matchArg("/skills show ", completionSkillsArg, opts) {
				return
			}
		}
		if matchArg("/skills ", completionSkillsArg, skillsArgOptions) {
			return
		}
		if strings.HasPrefix(lower, "/provider ") {
			opts := append([]struct{ name, desc string }(nil), providerArgOptions...)
			if m.cfg != nil {
				for _, pn := range m.cfg.ProviderNames() {
					opts = append(opts, struct{ name, desc string }{name: pn, desc: "Switch to provider " + pn})
				}
			}
			if matchArg("/provider ", completionProviderArg, opts) {
				return
			}
		}
		if strings.HasPrefix(lower, "/model ") {
			opts := []struct{ name, desc string }{
				{name: "list", desc: "List models for active provider"},
				{name: "add", desc: "Add or update a structured model"},
				{name: "remove", desc: "Remove a model entry"},
				{name: "default", desc: "Set default model for provider"},
			}
			if m.cfg != nil {
				if pc, ok := m.cfg.Providers[m.activeProviderName()]; ok {
					for _, mid := range pc.ModelIDs() {
						opts = append(opts, struct{ name, desc string }{name: mid, desc: "Model on " + m.activeProviderName()})
					}
				}
			}
			if matchArg("/model ", completionModelArg, opts) {
				return
			}
		}
	}

	// 1b. Slash command completion (single line starting with '/').
	if !strings.Contains(val, "\n") && strings.HasPrefix(val, "/") && !strings.Contains(val, " ") {
		prefix := strings.ToLower(val)
		var items []completionItem
		for _, c := range slashCommands {
			if strings.HasPrefix(c.Name, prefix) {
				label := c.Name
				if c.Args != "" {
					label += " " + c.Args
				}
				insert := c.Name
				if c.Args != "" {
					insert += " "
				}
				items = append(items, completionItem{Label: label, Detail: c.Desc, Insert: insert})
			}
		}
		if len(items) == 0 {
			m.completion = completionState{}
			return
		}
		sel := m.completion.selected
		if m.completion.kind != completionSlash || sel >= len(items) {
			sel = 0
		}
		m.completion = completionState{kind: completionSlash, items: items, selected: sel}
		return
	}

	// 2. @ file path completion on the trailing token.
	idx := lastAtTokenStart(val)
	if idx >= 0 {
		query := strings.ToLower(val[idx+1:])
		if !strings.ContainsAny(query, " \t\n") {
			m.ensureFileIndex()
			items := matchFiles(m.fileIndex, query, maxCompletionItems)
			if len(items) > 0 {
				sel := m.completion.selected
				if m.completion.kind != completionFile || sel >= len(items) {
					sel = 0
				}
				m.completion = completionState{
					kind:       completionFile,
					items:      items,
					selected:   sel,
					tokenStart: idx,
				}
				return
			}
		}
	}

	m.completion = completionState{}
}

func (m *Model) applySelectedCompletion() bool {
	if m.completion.kind == completionNone || len(m.completion.items) == 0 {
		return false
	}
	item := m.completion.items[m.completion.selected]
	switch m.completion.kind {
	case completionSlash, completionPermArg, completionReasoningArg, completionSkillsArg, completionMCPArg:
		m.input.SetValue(item.Insert)
		m.input.CursorEnd()
	case completionFile:
		val := m.input.Value()
		start := min(m.completion.tokenStart, len(val))
		next := val[:start] + item.Insert + " "
		m.input.SetValue(next)
		m.input.CursorEnd()
	}
	m.completion = completionState{}
	return true
}

func lastAtTokenStart(s string) int {
	for i := len(s) - 1; i >= 0; i-- {
		ch := s[i]
		if ch == '@' {
			if i == 0 || s[i-1] == ' ' || s[i-1] == '\t' || s[i-1] == '\n' {
				return i
			}
			return -1
		}
		if ch == ' ' || ch == '\t' || ch == '\n' {
			return -1
		}
	}
	return -1
}

func (m *Model) ensureFileIndex() {
	if m.fileIndexLoaded || m.cwd == "" {
		return
	}
	m.fileIndexLoaded = true
	var files []string
	_ = filepath.WalkDir(m.cwd, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			switch d.Name() {
			case ".git", "node_modules", ".workorch-data", ".workorch-workspaces":
				if path != m.cwd {
					return filepath.SkipDir
				}
			}
			return nil
		}
		rel, rerr := filepath.Rel(m.cwd, path)
		if rerr != nil {
			return nil
		}
		files = append(files, filepath.ToSlash(rel))
		if len(files) >= maxIndexedFiles {
			return fs.SkipAll
		}
		return nil
	})
	sort.Strings(files)
	m.fileIndex = files
}

func matchFiles(files []string, query string, limit int) []completionItem {
	type scored struct {
		path  string
		score int
	}
	var matches []scored
	for _, f := range files {
		lf := strings.ToLower(f)
		base := strings.ToLower(filepath.Base(f))
		switch {
		case query == "":
			matches = append(matches, scored{f, 0})
		case strings.HasPrefix(base, query):
			matches = append(matches, scored{f, 0})
		case strings.HasPrefix(lf, query):
			matches = append(matches, scored{f, 1})
		case strings.Contains(base, query):
			matches = append(matches, scored{f, 2})
		case strings.Contains(lf, query):
			matches = append(matches, scored{f, 3})
		}
	}
	sort.SliceStable(matches, func(i, j int) bool {
		if matches[i].score != matches[j].score {
			return matches[i].score < matches[j].score
		}
		if len(matches[i].path) != len(matches[j].path) {
			return len(matches[i].path) < len(matches[j].path)
		}
		return matches[i].path < matches[j].path
	})
	if len(matches) > limit {
		matches = matches[:limit]
	}
	items := make([]completionItem, 0, len(matches))
	for _, sc := range matches {
		items = append(items, completionItem{
			Label:  sc.path,
			Insert: "@" + sc.path,
		})
	}
	return items
}

func (m *Model) renderCompletionPopup(width int) string {
	if m.completion.kind == completionNone || len(m.completion.items) == 0 {
		return ""
	}
	boxW := max(14, width-2) // +2 border = width
	innerW := max(10, boxW-2)
	maxShow := min(maxCompletionItems, responsiveOverlayRows(m.height))
	start := 0
	if m.completion.selected >= maxShow {
		start = m.completion.selected - maxShow + 1
	}
	end := min(len(m.completion.items), start+maxShow)

	var lines []string
	title := "Commands (Tab/Enter, Esc)"
	switch m.completion.kind {
	case completionPermArg:
		title = "Permission options (Tab/Enter, Esc)"
	case completionProviderArg:
		title = "Provider commands / names (Tab/Enter, Esc)"
	case completionModelArg:
		title = "Models / subcommands (Tab/Enter, Esc)"
	case completionReasoningArg:
		title = "Reasoning effort (Tab/Enter, Esc)"
	case completionSkillsArg:
		title = "Skills / subcommands (Tab/Enter, Esc)"
	case completionMCPArg:
		title = "MCP subcommands (Tab/Enter, Esc)"
	case completionFile:
		title = "Files (Tab/Enter, Esc)"
	}
	lines = append(lines, hintStyle.Render(fitSingleLine(title, innerW)))
	for i := start; i < end; i++ {
		it := m.completion.items[i]
		line := it.Label
		if it.Detail != "" {
			if innerW >= 54 {
				line = fmt.Sprintf("%-26s %s", it.Label, it.Detail)
			} else {
				line = it.Label + " · " + it.Detail
			}
		}
		prefix := "  "
		if i == m.completion.selected {
			prefix = "▸ "
		}
		rendered := fitSingleLine(prefix+line, innerW)
		if i == m.completion.selected {
			lines = append(lines, popupSelectedStyle.Render(rendered))
		} else {
			lines = append(lines, rendered)
		}
	}
	return popupBoxStyle.Width(boxW).Render(strings.Join(lines, "\n"))
}

func (m *Model) pushHistory(val string) {
	if val == "" {
		return
	}
	if len(m.history) > 0 && m.history[len(m.history)-1] == val {
		m.historyIdx = -1
		m.historyDraft = ""
		return
	}
	m.history = append(m.history, val)
	if len(m.history) > 100 {
		m.history = m.history[len(m.history)-100:]
	}
	m.historyIdx = -1
	m.historyDraft = ""
}

func (m *Model) historyPrev() bool {
	if len(m.history) == 0 {
		return false
	}
	if m.historyIdx == -1 {
		m.historyDraft = m.input.Value()
		m.historyIdx = len(m.history) - 1
	} else if m.historyIdx > 0 {
		m.historyIdx--
	}
	m.input.SetValue(m.history[m.historyIdx])
	m.input.CursorEnd()
	return true
}

func (m *Model) historyNext() bool {
	if m.historyIdx == -1 {
		return false
	}
	if m.historyIdx < len(m.history)-1 {
		m.historyIdx++
		m.input.SetValue(m.history[m.historyIdx])
		m.input.CursorEnd()
		return true
	}
	m.historyIdx = -1
	m.input.SetValue(m.historyDraft)
	m.historyDraft = ""
	m.input.CursorEnd()
	return true
}
