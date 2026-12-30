package tui

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/term"

	"github.com/muidea/workorch/internal/config"
	"github.com/muidea/workorch/internal/llm"
)

type setupStep int

const (
	wizardStepProvider setupStep = iota
	wizardStepEndpoint
	wizardStepCredentials
	wizardStepConfirm
)

type setupPreset struct {
	Label   string
	Alias   string
	Type    string
	BaseURL string
	Model   string
	EnvHint string
	Desc    string
	Custom  bool
}

var setupPresets = []setupPreset{
	{
		Label:   "OpenAI",
		Alias:   "openai",
		Type:    "openai",
		BaseURL: "https://api.openai.com/v1",
		Model:   "gpt-4o",
		EnvHint: "OPENAI_API_KEY",
		Desc:    "Chat Completions API (api.openai.com)",
	},
	{
		Label:   "Anthropic (Claude)",
		Alias:   "anthropic",
		Type:    "anthropic",
		BaseURL: "https://api.anthropic.com",
		Model:   "claude-sonnet-4",
		EnvHint: "ANTHROPIC_API_KEY",
		Desc:    "Messages API (api.anthropic.com)",
	},
	{
		Label:   "DeepSeek",
		Alias:   "deepseek",
		Type:    "deepseek",
		BaseURL: "https://api.deepseek.com/v1",
		Model:   "deepseek-flash",
		EnvHint: "DEEPSEEK_API_KEY",
		Desc:    "DeepSeek API (api.deepseek.com)",
	},
	{
		Label:   "Gemini (Google)",
		Alias:   "gemini",
		Type:    "gemini",
		BaseURL: "https://generativelanguage.googleapis.com",
		Model:   "gemini-2.5-pro",
		EnvHint: "GEMINI_API_KEY",
		Desc:    "Gemini API (generativelanguage.googleapis.com)",
	},
	{
		Label:   "OpenAI Responses",
		Alias:   "openai-responses",
		Type:    "openai-responses",
		BaseURL: "https://api.openai.com/v1",
		Model:   "gpt-4o",
		EnvHint: "OPENAI_API_KEY",
		Desc:    "Responses API (/v1/responses)",
	},
	{
		Label:   "Custom / OpenAI-Compatible",
		Alias:   "custom",
		Type:    "openai",
		BaseURL: "http://localhost:11434/v1",
		Model:   "gpt-4o",
		Desc:    "Ollama, vLLM, ai-proxy, or self-hosted gateway",
		Custom:  true,
	},
}

// SetupWizardOptions configures the standalone interactive setup wizard.
type SetupWizardOptions struct {
	ConfigPath string
	Reason     string
	Probe      func(context.Context, config.ProviderConfig) (time.Duration, error)
}

// SetupWizardResult reports the outcome of RunSetupWizard.
type SetupWizardResult struct {
	Saved         bool
	Skipped       bool
	ConfigPath    string
	ProviderName  string
	Model         string
	MaskedKey     string
	ProbeDuration time.Duration
}

type setupProbeResultMsg struct {
	id       int
	duration time.Duration
	err      error
}

type setupWizardOutcome struct {
	done     bool
	saved    bool
	skipped  bool
	fileCfg  config.Config
	path     string
	alias    string
	model    string
	masked   string
	probeDur time.Duration
}

type setupWizard struct {
	step       setupStep
	reason     string
	configPath string
	onStartup  bool

	presetIdx int

	// Endpoint step inputs
	aliasInput    textinput.Model
	protocolIdx   int
	baseURLInput  textinput.Model
	modelInput    textinput.Model
	endpointFocus int // 0=alias, 1=protocol (custom only), 2=baseURL, 3=model

	// Credentials step input
	apiKeyInput textinput.Model

	// Confirm step
	confirmIdx  int // 0=test&save, 1=save without test / save anyway, 2=back
	probing     bool
	probeID     int
	probeCancel context.CancelFunc
	probeFailed bool
	probeErr    string
	spinner     spinner.Model
	probeFn     func(context.Context, config.ProviderConfig) (time.Duration, error)

	validationErr string
}

func newSetupWizard(configPath, reason string, onStartup bool, probeFn func(context.Context, config.ProviderConfig) (time.Duration, error)) *setupWizard {
	if strings.TrimSpace(configPath) == "" {
		configPath = config.DefaultConfigPath("")
	}
	if probeFn == nil {
		probeFn = llm.ProbeProvider
	}

	mkInput := func(prompt, placeholder string, limit int) textinput.Model {
		ti := textinput.New()
		ti.Prompt = prompt
		ti.Placeholder = placeholder
		ti.CharLimit = limit
		return ti
	}

	keyInput := mkInput("API Key › ", "sk-... or ${ENV_VAR}", 512)
	keyInput.EchoMode = textinput.EchoPassword
	keyInput.EchoCharacter = '•'

	sp := spinner.New()
	sp.Spinner = spinner.Dot
	sp.Style = lipgloss.NewStyle().Foreground(colorWarn)

	w := &setupWizard{
		step:         wizardStepProvider,
		reason:       strings.TrimSpace(reason),
		configPath:   configPath,
		onStartup:    onStartup,
		aliasInput:   mkInput("Alias    › ", "openai", 64),
		baseURLInput: mkInput("Base URL › ", "https://api.openai.com/v1", 256),
		modelInput:   mkInput("Model    › ", "gpt-4o", 128),
		apiKeyInput:  keyInput,
		spinner:      sp,
		probeFn:      probeFn,
	}
	w.applyPreset(setupPresets[0])
	return w
}

func (w *setupWizard) preset() setupPreset {
	if w.presetIdx < 0 || w.presetIdx >= len(setupPresets) {
		return setupPresets[0]
	}
	return setupPresets[w.presetIdx]
}

func (w *setupWizard) selectedProtocol() string {
	types := config.KnownProviderTypes()
	if w.protocolIdx < 0 || w.protocolIdx >= len(types) {
		return types[0]
	}
	return types[w.protocolIdx]
}

func (w *setupWizard) setProtocol(proto string) {
	types := config.KnownProviderTypes()
	for i, t := range types {
		if strings.EqualFold(t, proto) {
			w.protocolIdx = i
			return
		}
	}
	w.protocolIdx = 0
}

func (w *setupWizard) applyPreset(p setupPreset) {
	w.aliasInput.SetValue(p.Alias)
	w.setProtocol(p.Type)
	w.baseURLInput.SetValue(p.BaseURL)
	w.modelInput.SetValue(p.Model)
	w.apiKeyInput.Reset()
	w.validationErr = ""
	w.probeFailed = false
	w.probeErr = ""
	if p.EnvHint != "" {
		w.apiKeyInput.Placeholder = fmt.Sprintf("key or ${%s}", p.EnvHint)
	} else {
		w.apiKeyInput.Placeholder = "optional for custom endpoints (key or ${ENV_VAR})"
	}
}

func (w *setupWizard) endpointFieldOrder() []int {
	if w.preset().Custom {
		return []int{0, 1, 2, 3}
	}
	return []int{0, 2, 3}
}

func (w *setupWizard) syncEndpointFocus() {
	w.aliasInput.Blur()
	w.baseURLInput.Blur()
	w.modelInput.Blur()
	switch w.endpointFocus {
	case 0:
		w.aliasInput.Focus()
	case 2:
		w.baseURLInput.Focus()
	case 3:
		w.modelInput.Focus()
	}
}

func (w *setupWizard) enterEndpointStep() {
	w.step = wizardStepEndpoint
	w.validationErr = ""
	w.endpointFocus = 0
	w.apiKeyInput.Blur()
	w.syncEndpointFocus()
}

func (w *setupWizard) enterCredentialsStep() {
	w.step = wizardStepCredentials
	w.validationErr = ""
	w.aliasInput.Blur()
	w.baseURLInput.Blur()
	w.modelInput.Blur()
	w.apiKeyInput.Focus()
}

func (w *setupWizard) enterConfirmStep() {
	w.step = wizardStepConfirm
	w.validationErr = ""
	w.confirmIdx = 0
	w.probeFailed = false
	w.probeErr = ""
	w.apiKeyInput.Blur()
}

func (w *setupWizard) buildProviderConfig() config.ProviderConfig {
	alias := strings.TrimSpace(w.aliasInput.Value())
	if alias == "" {
		alias = w.preset().Alias
	}
	proto := w.selectedProtocol()
	baseURL := strings.TrimRight(strings.TrimSpace(w.baseURLInput.Value()), "/")
	if baseURL == "" {
		baseURL = config.DefaultBaseURLForType(proto)
	}
	model := strings.TrimSpace(w.modelInput.Value())
	if model == "" {
		model = config.DefaultModelForType(proto)
	}
	return config.ProviderConfig{
		Name:    alias,
		Type:    proto,
		BaseURL: baseURL,
		APIKey:  strings.TrimSpace(w.apiKeyInput.Value()),
		Model:   model,
	}
}

func (w *setupWizard) vendorEnvHint() string {
	if h := strings.TrimSpace(w.preset().EnvHint); h != "" && !w.preset().Custom {
		return h
	}
	switch w.selectedProtocol() {
	case "anthropic":
		return "ANTHROPIC_API_KEY"
	case "gemini":
		return "GEMINI_API_KEY"
	case "deepseek":
		return "DEEPSEEK_API_KEY"
	case "openai", "openai-responses", "ai-proxy":
		return "OPENAI_API_KEY"
	default:
		return ""
	}
}

func (w *setupWizard) validateEndpoint() string {
	alias := strings.TrimSpace(w.aliasInput.Value())
	if alias == "" {
		return "Provider alias is required."
	}
	if strings.ContainsAny(alias, " \t/") {
		return "Provider alias cannot contain spaces or '/'."
	}
	proto := w.selectedProtocol()
	if !config.IsKnownProviderType(proto) {
		return fmt.Sprintf("Unknown protocol %q.", proto)
	}
	baseURL := strings.TrimSpace(w.baseURLInput.Value())
	if baseURL == "" {
		return "Base URL is required."
	}
	u, err := url.Parse(baseURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || strings.TrimSpace(u.Host) == "" {
		return "Base URL must be a valid http:// or https:// URL."
	}
	if strings.TrimSpace(w.modelInput.Value()) == "" {
		return "Default model ID is required."
	}
	return ""
}

func (w *setupWizard) cancelProbe() {
	w.probeID++
	if w.probeCancel != nil {
		w.probeCancel()
		w.probeCancel = nil
	}
	w.probing = false
}

func (w *setupWizard) startProbe() tea.Cmd {
	pc := w.buildProviderConfig()
	ctx, cancel := context.WithTimeout(context.Background(), llm.DefaultProbeTimeout)
	w.probeID++
	id := w.probeID
	w.probeCancel = cancel
	w.probing = true
	w.probeFailed = false
	w.probeErr = ""
	w.validationErr = ""
	probeFn := w.probeFn
	return tea.Batch(w.spinner.Tick, func() tea.Msg {
		dur, err := probeFn(ctx, pc)
		return setupProbeResultMsg{id: id, duration: dur, err: err}
	})
}

func (w *setupWizard) saveConfig() (setupWizardOutcome, error) {
	path := strings.TrimSpace(w.configPath)
	if path == "" {
		return setupWizardOutcome{}, fmt.Errorf("cannot determine config.toml path")
	}
	fileCfg, err := config.LoadConfigFile(path)
	if err != nil {
		return setupWizardOutcome{}, err
	}
	if fileCfg.Providers == nil {
		fileCfg.Providers = make(map[string]config.ProviderConfig)
	}
	draft := w.buildProviderConfig()
	pc := draft
	if existing, ok := fileCfg.Providers[draft.Name]; ok {
		// Preserve existing extra models and tuned provider fields while applying wizard values.
		pc = existing
		pc.Name = draft.Name
		pc.Type = draft.Type
		pc.BaseURL = draft.BaseURL
		pc.Model = draft.Model
		pc.APIKey = draft.APIKey
	}
	pc.UpsertModel(config.ModelConfig{ID: draft.Model})
	fileCfg.Providers[draft.Name] = pc
	fileCfg.DefaultProvider = draft.Name
	if err := config.SaveConfigFile(path, fileCfg); err != nil {
		return setupWizardOutcome{}, err
	}
	masked := "not set"
	if strings.TrimSpace(pc.APIKey) != "" {
		masked = config.MaskSecret(pc.APIKey)
	} else if pc.HasCustomBaseURL() {
		masked = "not set (custom endpoint)"
	}
	return setupWizardOutcome{
		done:    true,
		saved:   true,
		fileCfg: fileCfg,
		path:    path,
		alias:   draft.Name,
		model:   draft.Model,
		masked:  masked,
	}, nil
}

func (w *setupWizard) handlePaste(text string) (string, bool) {
	singleLine := strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\n", " ")
	singleLine = strings.TrimSpace(singleLine)
	if singleLine == "" {
		return "", false
	}
	switch w.step {
	case wizardStepEndpoint:
		switch w.endpointFocus {
		case 0:
			w.aliasInput.SetValue(w.aliasInput.Value() + singleLine)
			w.aliasInput.CursorEnd()
		case 2:
			w.baseURLInput.SetValue(w.baseURLInput.Value() + singleLine)
			w.baseURLInput.CursorEnd()
		case 3:
			w.modelInput.SetValue(w.modelInput.Value() + singleLine)
			w.modelInput.CursorEnd()
		default:
			return "", false
		}
		return fmt.Sprintf("Pasted %d chars.", utf8.RuneCountInString(singleLine)), true
	case wizardStepCredentials:
		w.apiKeyInput.SetValue(w.apiKeyInput.Value() + singleLine)
		w.apiKeyInput.CursorEnd()
		return "Pasted API key into masked input.", true
	default:
		return "", false
	}
}

func (w *setupWizard) handleProbeResult(msg setupProbeResultMsg) (setupWizardOutcome, tea.Cmd) {
	if !w.probing || msg.id != w.probeID {
		return setupWizardOutcome{}, nil
	}
	w.cancelProbe()
	if msg.err != nil {
		w.probeFailed = true
		w.probeErr = msg.err.Error()
		w.confirmIdx = 1 // Highlight "Save anyway" after failure.
		return setupWizardOutcome{}, nil
	}
	out, err := w.saveConfig()
	if err != nil {
		w.validationErr = "Save failed: " + err.Error()
		return setupWizardOutcome{}, nil
	}
	out.probeDur = msg.duration
	return out, nil
}

func (w *setupWizard) updateActiveInput(msg tea.Msg) tea.Cmd {
	var cmd tea.Cmd
	switch w.step {
	case wizardStepEndpoint:
		switch w.endpointFocus {
		case 0:
			w.aliasInput, cmd = w.aliasInput.Update(msg)
		case 2:
			w.baseURLInput, cmd = w.baseURLInput.Update(msg)
		case 3:
			w.modelInput, cmd = w.modelInput.Update(msg)
		}
	case wizardStepCredentials:
		w.apiKeyInput, cmd = w.apiKeyInput.Update(msg)
	}
	return cmd
}

func (w *setupWizard) handleKey(msg tea.KeyMsg) (setupWizardOutcome, tea.Cmd) {
	if w.probing {
		switch msg.Type {
		case tea.KeyEsc, tea.KeyCtrlC:
			w.cancelProbe()
			w.probeFailed = true
			w.probeErr = "Connection test cancelled."
			w.confirmIdx = 1
		}
		return setupWizardOutcome{}, nil
	}

	switch w.step {
	case wizardStepProvider:
		switch msg.Type {
		case tea.KeyEsc, tea.KeyCtrlC:
			return setupWizardOutcome{done: true, skipped: true}, nil
		case tea.KeyUp:
			if w.presetIdx > 0 {
				w.presetIdx--
			} else {
				w.presetIdx = len(setupPresets) - 1
			}
		case tea.KeyDown:
			w.presetIdx = (w.presetIdx + 1) % len(setupPresets)
		case tea.KeyEnter:
			w.applyPreset(w.preset())
			w.enterEndpointStep()
			return setupWizardOutcome{}, textinput.Blink
		case tea.KeyRunes:
			if len(msg.Runes) == 1 {
				switch r := msg.Runes[0]; {
				case r == 'k' || r == 'K':
					if w.presetIdx > 0 {
						w.presetIdx--
					} else {
						w.presetIdx = len(setupPresets) - 1
					}
				case r == 'j' || r == 'J':
					w.presetIdx = (w.presetIdx + 1) % len(setupPresets)
				case r >= '1' && r <= rune('0'+len(setupPresets)):
					w.presetIdx = int(r - '1')
					w.applyPreset(w.preset())
					w.enterEndpointStep()
					return setupWizardOutcome{}, textinput.Blink
				}
			}
		}
		return setupWizardOutcome{}, nil

	case wizardStepEndpoint:
		order := w.endpointFieldOrder()
		moveFocus := func(delta int) {
			pos := 0
			for i, f := range order {
				if f == w.endpointFocus {
					pos = i
					break
				}
			}
			pos = (pos + delta + len(order)) % len(order)
			w.endpointFocus = order[pos]
			w.syncEndpointFocus()
		}
		switch msg.Type {
		case tea.KeyEsc:
			w.step = wizardStepProvider
			w.validationErr = ""
			return setupWizardOutcome{}, nil
		case tea.KeyCtrlC:
			return setupWizardOutcome{done: true, skipped: true}, nil
		case tea.KeyCtrlV:
			return setupWizardOutcome{}, readClipboardCmd()
		case tea.KeyTab, tea.KeyDown:
			moveFocus(1)
			return setupWizardOutcome{}, textinput.Blink
		case tea.KeyShiftTab, tea.KeyUp:
			moveFocus(-1)
			return setupWizardOutcome{}, textinput.Blink
		case tea.KeyLeft:
			if w.endpointFocus == 1 {
				types := config.KnownProviderTypes()
				w.protocolIdx = (w.protocolIdx - 1 + len(types)) % len(types)
				return setupWizardOutcome{}, nil
			}
		case tea.KeyRight:
			if w.endpointFocus == 1 {
				types := config.KnownProviderTypes()
				w.protocolIdx = (w.protocolIdx + 1) % len(types)
				return setupWizardOutcome{}, nil
			}
		case tea.KeyCtrlS:
			if errMsg := w.validateEndpoint(); errMsg != "" {
				w.validationErr = errMsg
				return setupWizardOutcome{}, nil
			}
			w.enterCredentialsStep()
			return setupWizardOutcome{}, textinput.Blink
		case tea.KeyEnter:
			lastField := order[len(order)-1]
			if w.endpointFocus != lastField {
				moveFocus(1)
				return setupWizardOutcome{}, textinput.Blink
			}
			if errMsg := w.validateEndpoint(); errMsg != "" {
				w.validationErr = errMsg
				return setupWizardOutcome{}, nil
			}
			w.enterCredentialsStep()
			return setupWizardOutcome{}, textinput.Blink
		}
		var cmd tea.Cmd
		switch w.endpointFocus {
		case 0:
			w.aliasInput, cmd = w.aliasInput.Update(msg)
		case 2:
			w.baseURLInput, cmd = w.baseURLInput.Update(msg)
		case 3:
			w.modelInput, cmd = w.modelInput.Update(msg)
		}
		w.validationErr = ""
		return setupWizardOutcome{}, cmd

	case wizardStepCredentials:
		switch msg.Type {
		case tea.KeyEsc:
			w.enterEndpointStep()
			return setupWizardOutcome{}, textinput.Blink
		case tea.KeyCtrlC:
			return setupWizardOutcome{done: true, skipped: true}, nil
		case tea.KeyCtrlV:
			return setupWizardOutcome{}, readClipboardCmd()
		case tea.KeyEnter:
			val := strings.TrimSpace(w.apiKeyInput.Value())
			if val == "" && !w.buildProviderConfig().HasCustomBaseURL() {
				if envHint := w.vendorEnvHint(); envHint != "" && strings.TrimSpace(os.Getenv(envHint)) != "" {
					w.apiKeyInput.SetValue("${" + envHint + "}")
				} else {
					w.validationErr = "API key is required for default cloud endpoints (enter a key or ${ENV_VAR})."
					return setupWizardOutcome{}, nil
				}
			}
			w.enterConfirmStep()
			return setupWizardOutcome{}, nil
		}
		var cmd tea.Cmd
		w.apiKeyInput, cmd = w.apiKeyInput.Update(msg)
		w.validationErr = ""
		return setupWizardOutcome{}, cmd

	case wizardStepConfirm:
		switch msg.Type {
		case tea.KeyEsc:
			w.enterCredentialsStep()
			return setupWizardOutcome{}, textinput.Blink
		case tea.KeyCtrlC:
			return setupWizardOutcome{done: true, skipped: true}, nil
		case tea.KeyUp:
			w.confirmIdx = (w.confirmIdx - 1 + 3) % 3
			return setupWizardOutcome{}, nil
		case tea.KeyDown:
			w.confirmIdx = (w.confirmIdx + 1) % 3
			return setupWizardOutcome{}, nil
		case tea.KeyRunes:
			if len(msg.Runes) == 1 {
				switch msg.Runes[0] {
				case 'k', 'K':
					w.confirmIdx = (w.confirmIdx - 1 + 3) % 3
					return setupWizardOutcome{}, nil
				case 'j', 'J':
					w.confirmIdx = (w.confirmIdx + 1) % 3
					return setupWizardOutcome{}, nil
				case '1':
					w.confirmIdx = 0
					return setupWizardOutcome{}, w.startProbe()
				case '2':
					w.confirmIdx = 1
					out, err := w.saveConfig()
					if err != nil {
						w.validationErr = "Save failed: " + err.Error()
						return setupWizardOutcome{}, nil
					}
					return out, nil
				case '3':
					w.enterEndpointStep()
					return setupWizardOutcome{}, textinput.Blink
				}
			}
		case tea.KeyEnter:
			switch w.confirmIdx {
			case 0:
				return setupWizardOutcome{}, w.startProbe()
			case 1:
				out, err := w.saveConfig()
				if err != nil {
					w.validationErr = "Save failed: " + err.Error()
					return setupWizardOutcome{}, nil
				}
				return out, nil
			case 2:
				w.enterEndpointStep()
				return setupWizardOutcome{}, textinput.Blink
			}
		}
		return setupWizardOutcome{}, nil
	}
	return setupWizardOutcome{}, nil
}

func (w *setupWizard) footerHint() string {
	if w.probing {
		return "Esc cancel connection test"
	}
	switch w.step {
	case wizardStepProvider:
		if w.onStartup {
			return "↑/↓ or 1-6 select · Enter next · Esc skip setup"
		}
		return "↑/↓ or 1-6 select · Enter next · Esc cancel"
	case wizardStepEndpoint:
		if w.preset().Custom && w.endpointFocus == 1 {
			return "←/→ cycle protocol · Tab/↑/↓ next field · Ctrl+S next · Esc back"
		}
		return "Tab/↑/↓ switch field · Ctrl+V paste · Enter next · Esc back"
	case wizardStepCredentials:
		return "Ctrl+V or right-click paste · Enter next · Esc back"
	case wizardStepConfirm:
		return "↑/↓ or 1-3 select · Enter confirm · Esc back"
	default:
		return ""
	}
}

func (w *setupWizard) view(width, height int) string {
	boxW := min(max(28, width-4), 86)
	innerW := max(20, boxW-4)

	stepNum := int(w.step) + 1
	title := fmt.Sprintf("LLM Provider Setup  (Step %d/4)", stepNum)
	var lines []string
	lines = append(lines, brandStyle.Render(fitSingleLine(title, innerW)))
	if w.reason != "" && w.step == wizardStepProvider {
		lines = append(lines, lipgloss.NewStyle().Foreground(colorWarn).Width(innerW).Render(w.reason))
	}
	lines = append(lines, "")

	switch w.step {
	case wizardStepProvider:
		lines = append(lines, hintStyle.Render(fitSingleLine("Select a provider preset:", innerW)))
		lines = append(lines, "")
		for i, p := range setupPresets {
			prefix := "  "
			if i == w.presetIdx {
				prefix = "▸ "
			}
			line := fmt.Sprintf("%s%d. %s", prefix, i+1, p.Label)
			if innerW >= 54 {
				line = fmt.Sprintf("%s%d. %-28s %s", prefix, i+1, p.Label, p.Desc)
			}
			rendered := fitSingleLine(line, innerW)
			if i == w.presetIdx {
				lines = append(lines, popupSelectedStyle.Render(rendered))
			} else {
				lines = append(lines, rendered)
			}
		}

	case wizardStepEndpoint:
		lines = append(lines, hintStyle.Render(fitSingleLine(fmt.Sprintf("Preset: %s — confirm alias, endpoint, and default model", w.preset().Label), innerW)))
		lines = append(lines, "")
		inputW := max(12, innerW-12)
		w.aliasInput.Width = inputW
		w.baseURLInput.Width = inputW
		w.modelInput.Width = inputW

		lines = append(lines, w.aliasInput.View())
		if w.preset().Custom {
			proto := w.selectedProtocol()
			marker := "  "
			style := lipgloss.NewStyle()
			if w.endpointFocus == 1 {
				marker = "▸ "
				style = popupSelectedStyle
			}
			lines = append(lines, style.Render(fitSingleLine(fmt.Sprintf("%sProtocol › < %s >  (←/→ to change)", marker, proto), innerW)))
		} else {
			lines = append(lines, hintStyle.Render(fitSingleLine(fmt.Sprintf("  Protocol:  %s", w.selectedProtocol()), innerW)))
		}
		lines = append(lines, w.baseURLInput.View())
		lines = append(lines, w.modelInput.View())

	case wizardStepCredentials:
		pc := w.buildProviderConfig()
		lines = append(lines, hintStyle.Render(fitSingleLine(fmt.Sprintf("Provider: %s (%s)  ·  Model: %s", pc.Name, pc.EffectiveType(), pc.Model), innerW)))
		lines = append(lines, hintStyle.Render(fitSingleLine(fmt.Sprintf("Endpoint: %s", pc.BaseURL), innerW)))
		lines = append(lines, "")
		w.apiKeyInput.Width = max(12, innerW-11)
		lines = append(lines, w.apiKeyInput.View())
		lines = append(lines, "")
		lines = append(lines, w.credentialStatusLine(innerW))

	case wizardStepConfirm:
		pc := w.buildProviderConfig()
		masked := "not set"
		if strings.TrimSpace(pc.APIKey) != "" {
			masked = config.MaskSecret(pc.APIKey)
		} else if pc.HasCustomBaseURL() {
			masked = "not set (custom endpoint)"
		}
		lines = append(lines, hintStyle.Render(fitSingleLine("Review configuration before saving:", innerW)))
		lines = append(lines, "")
		lines = append(lines, fitSingleLine(fmt.Sprintf("  Config file : %s", w.configPath), innerW))
		lines = append(lines, fitSingleLine(fmt.Sprintf("  Provider    : %s (default)", pc.Name), innerW))
		lines = append(lines, fitSingleLine(fmt.Sprintf("  Protocol    : %s", pc.EffectiveType()), innerW))
		lines = append(lines, fitSingleLine(fmt.Sprintf("  Base URL    : %s", pc.BaseURL), innerW))
		lines = append(lines, fitSingleLine(fmt.Sprintf("  Model       : %s", pc.Model), innerW))
		lines = append(lines, fitSingleLine(fmt.Sprintf("  API Key     : %s", masked), innerW))
		lines = append(lines, "")

		if w.probing {
			lines = append(lines, statusLineStyle.Render(fitSingleLine(fmt.Sprintf("%s Testing connection to %s…", w.spinner.View(), pc.BaseURL), innerW)))
		} else {
			if w.probeFailed && w.probeErr != "" {
				errMsg := truncateProbeErr(w.probeErr, innerW, 3)
				lines = append(lines, errStyle.Width(innerW).Render(errMsg))
				lines = append(lines, "")
			}
			saveLabel := "Save without testing"
			if w.probeFailed {
				saveLabel = "Save anyway"
			}
			actions := []string{
				"Test connection & save",
				saveLabel,
				"Back to edit",
			}
			for i, a := range actions {
				prefix := "  "
				if i == w.confirmIdx {
					prefix = "▸ "
				}
				rendered := fitSingleLine(fmt.Sprintf("%s%d. %s", prefix, i+1, a), innerW)
				if i == w.confirmIdx {
					lines = append(lines, popupSelectedStyle.Render(rendered))
				} else {
					lines = append(lines, rendered)
				}
			}
		}
	}

	if w.validationErr != "" {
		lines = append(lines, "")
		lines = append(lines, errStyle.Width(innerW).Render(w.validationErr))
	}

	card := popupBoxStyle.Width(boxW).Render(strings.Join(lines, "\n"))
	if height <= 0 {
		return card
	}
	vPos := lipgloss.Center
	if lipgloss.Height(card) > height {
		vPos = lipgloss.Top
	}
	return lipgloss.Place(max(16, width), max(1, height), lipgloss.Center, vPos, card)
}

func truncateProbeErr(raw string, innerW, maxLines int) string {
	const maxRunes = 240
	msg := "Connection test failed: " + strings.ReplaceAll(strings.TrimSpace(raw), "\r\n", " ")
	msg = strings.ReplaceAll(msg, "\n", " ")
	if utf8.RuneCountInString(msg) > maxRunes {
		r := []rune(msg)
		msg = string(r[:maxRunes-1]) + "…"
	}
	wrapped := errStyle.Width(innerW).Render(msg)
	wl := strings.Split(wrapped, "\n")
	if maxLines > 0 && len(wl) > maxLines {
		wl = wl[:maxLines]
		wl[maxLines-1] = fitSingleLine(wl[maxLines-1]+"…", innerW)
		return strings.Join(wl, "\n")
	}
	return msg
}

func (w *setupWizard) credentialStatusLine(innerW int) string {
	val := strings.TrimSpace(w.apiKeyInput.Value())
	if envName, ok := config.IsEnvRef(val); ok {
		if strings.TrimSpace(os.Getenv(envName)) != "" {
			return okStyle.Render(fitSingleLine(fmt.Sprintf("Environment variable ${%s} is set.", envName), innerW))
		}
		return lipgloss.NewStyle().Foreground(colorWarn).Render(fitSingleLine(fmt.Sprintf("Environment variable ${%s} is currently unset.", envName), innerW))
	}
	if val != "" {
		return hintStyle.Render(fitSingleLine("Will be stored in config.toml with 0600 permissions. Prefer ${ENV_VAR} to avoid plaintext keys.", innerW))
	}
	if w.buildProviderConfig().HasCustomBaseURL() {
		return hintStyle.Render(fitSingleLine("Optional for custom endpoints — press Enter to skip.", innerW))
	}
	if envHint := w.vendorEnvHint(); envHint != "" && strings.TrimSpace(os.Getenv(envHint)) != "" {
		return okStyle.Render(fitSingleLine(fmt.Sprintf("Detected %s in environment — press Enter to use ${%s}.", envHint, envHint), innerW))
	}
	if envHint := w.vendorEnvHint(); envHint != "" {
		return hintStyle.Render(fitSingleLine(fmt.Sprintf("Enter an API key or ${%s}.", envHint), innerW))
	}
	return hintStyle.Render(fitSingleLine("Enter an API key or ${ENV_VAR}.", innerW))
}

type standaloneSetupModel struct {
	wizard *setupWizard
	result SetupWizardResult
	width  int
	height int
	toast  string
}

func (m *standaloneSetupModel) Init() tea.Cmd {
	return tea.Batch(textinput.Blink, tea.WindowSize())
}

func (m *standaloneSetupModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		return m, nil
	case spinner.TickMsg:
		if !m.wizard.probing {
			return m, nil
		}
		var cmd tea.Cmd
		m.wizard.spinner, cmd = m.wizard.spinner.Update(msg)
		return m, cmd
	case setupProbeResultMsg:
		out, cmd := m.wizard.handleProbeResult(msg)
		if out.done {
			m.result = SetupWizardResult{
				Saved:         out.saved,
				Skipped:       out.skipped,
				ConfigPath:    out.path,
				ProviderName:  out.alias,
				Model:         out.model,
				MaskedKey:     out.masked,
				ProbeDuration: out.probeDur,
			}
			return m, tea.Quit
		}
		return m, cmd
	case clipboardPastedMsg:
		if msg.err != nil {
			m.toast = "Paste failed: " + msg.err.Error()
		} else if info, ok := m.wizard.handlePaste(msg.text); ok {
			m.toast = info
		}
		return m, nil
	case tea.MouseMsg:
		if msg.Button == tea.MouseButtonRight && !msg.Shift && !msg.Alt && msg.Action == tea.MouseActionPress {
			return m, readClipboardCmd()
		}
		return m, nil
	case tea.KeyMsg:
		m.toast = ""
		out, cmd := m.wizard.handleKey(msg)
		if out.done {
			m.result = SetupWizardResult{
				Saved:         out.saved,
				Skipped:       out.skipped,
				ConfigPath:    out.path,
				ProviderName:  out.alias,
				Model:         out.model,
				MaskedKey:     out.masked,
				ProbeDuration: out.probeDur,
			}
			return m, tea.Quit
		}
		return m, cmd
	}
	return m, m.wizard.updateActiveInput(msg)
}

func (m *standaloneSetupModel) View() string {
	w := m.width
	h := m.height
	if w <= 0 {
		w = 80
	}
	if h <= 0 {
		h = 24
	}
	hdr := headerBarStyle.Width(w).Render(fitSingleLine(brandStyle.Render("◆ WorkOrch")+"  setup", max(10, w-2)))
	footText := m.wizard.footerHint()
	if m.toast != "" {
		footText = m.toast
	}
	ftr := footerStyle.Width(w).Render(fitSingleLine(footText, max(10, w-2)))
	bodyH := max(1, h-lipgloss.Height(hdr)-lipgloss.Height(ftr))
	return hdr + "\n" + m.wizard.view(w, bodyH) + "\n" + ftr
}

// RunSetupWizard runs the interactive LLM provider setup wizard as a standalone
// Bubbletea program (used by `workorch setup`).
func RunSetupWizard(opts SetupWizardOptions) (SetupWizardResult, error) {
	m := &standaloneSetupModel{
		wizard: newSetupWizard(opts.ConfigPath, opts.Reason, false, opts.Probe),
	}
	if w, h, err := term.GetSize(os.Stdout.Fd()); err == nil && w > 0 && h > 0 {
		m.width = w
		m.height = h
	}
	p := tea.NewProgram(m, tea.WithAltScreen(), tea.WithMouseCellMotion())
	finalModel, err := p.Run()
	if err != nil {
		return SetupWizardResult{}, err
	}
	if sm, ok := finalModel.(*standaloneSetupModel); ok {
		return sm.result, nil
	}
	return m.result, nil
}
