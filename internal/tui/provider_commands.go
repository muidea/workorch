package tui

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/charmbracelet/bubbles/textinput"

	"github.com/muidea/workorch/internal/config"
	"github.com/muidea/workorch/internal/llm"
)

func newSecretInput() textinput.Model {
	ti := textinput.New()
	ti.Placeholder = "Enter API key or ${ENV_VAR}"
	ti.EchoMode = textinput.EchoPassword
	ti.EchoCharacter = '•'
	ti.CharLimit = 512
	ti.Prompt = "Key › "
	return ti
}

func (m *Model) openSecretPrompt(providerName string) {
	m.secretPromptOpen = true
	m.secretTarget = providerName
	m.secretInput.Reset()
	m.secretInput.Focus()
	m.completion = completionState{}
	m.clearSelection()
	m.layoutViewport()
}

func (m *Model) renderSecretPromptBox(width int) string {
	boxW := max(14, width-2)
	innerW := max(10, boxW-2)
	lines := []string{
		hintStyle.Render(fitSingleLine(fmt.Sprintf("Set API key for provider %q (literal or ${ENV_VAR})", m.secretTarget), innerW)),
		m.secretInput.View(),
	}
	return popupBoxStyle.Width(boxW).Render(strings.Join(lines, "\n"))
}

// redactSensitiveCommand masks plaintext secrets before storing commands in input history.
func redactSensitiveCommand(raw string) string {
	fields := strings.Fields(raw)
	if len(fields) == 0 {
		return raw
	}
	cmd := strings.ToLower(fields[0])
	if cmd != "/provider" {
		return raw
	}
	if len(fields) >= 4 && strings.EqualFold(fields[1], "key") {
		if _, isEnv := config.IsEnvRef(fields[3]); !isEnv {
			fields[3] = "***"
		}
		return strings.Join(fields, " ")
	}
	if len(fields) >= 5 && strings.EqualFold(fields[1], "set") &&
		(strings.EqualFold(fields[3], "key") || strings.EqualFold(fields[3], "api_key") || strings.EqualFold(fields[3], "apikey")) {
		if _, isEnv := config.IsEnvRef(fields[4]); !isEnv {
			fields[4] = "***"
		}
		return strings.Join(fields, " ")
	}
	for i := range fields {
		lower := strings.ToLower(fields[i])
		if strings.HasPrefix(lower, "key=") {
			val := fields[i][4:]
			if _, isEnv := config.IsEnvRef(val); !isEnv {
				fields[i] = "key=***"
			}
		} else if strings.HasPrefix(lower, "apikey=") {
			val := fields[i][7:]
			if _, isEnv := config.IsEnvRef(val); !isEnv {
				fields[i] = "apiKey=***"
			}
		} else if strings.HasPrefix(lower, "api_key=") {
			val := fields[i][8:]
			if _, isEnv := config.IsEnvRef(val); !isEnv {
				fields[i] = "api_key=***"
			}
		}
	}
	return strings.Join(fields, " ")
}

func (m *Model) ensureConfig() *config.Config {
	if m.cfg == nil {
		c := config.Default()
		if m.configPath != "" {
			c.ConfigFile = m.configPath
		}
		m.cfg = &c
	}
	if m.cfg.Providers == nil {
		m.cfg.Providers = make(map[string]config.ProviderConfig)
	}
	return m.cfg
}

func (m *Model) effectiveConfigPath() string {
	if strings.TrimSpace(m.configPath) != "" {
		return m.configPath
	}
	if m.cfg != nil && strings.TrimSpace(m.cfg.ConfigFile) != "" {
		return m.cfg.ConfigFile
	}
	return config.DefaultConfigPath("")
}

func (m *Model) loadEditableConfig() (config.Config, string, error) {
	path := m.effectiveConfigPath()
	if strings.TrimSpace(path) == "" {
		return config.Config{}, "", fmt.Errorf("cannot determine config.toml path")
	}
	fileCfg, err := config.LoadConfigFile(path)
	if err != nil {
		return config.Config{}, path, err
	}
	if fileCfg.Providers == nil {
		fileCfg.Providers = make(map[string]config.ProviderConfig)
	}
	return fileCfg, path, nil
}

func (m *Model) activeProviderName() string {
	if m.activeProvider != "" {
		return m.activeProvider
	}
	if m.cfg != nil && strings.TrimSpace(m.cfg.Provider.Name) != "" {
		return m.cfg.Provider.Name
	}
	if m.engine != nil {
		return m.engine.ProviderName()
	}
	return ""
}

func (m *Model) syncRuntimeFromSaved(fileCfg config.Config, path string) {
	cfg := m.ensureConfig()
	cfg.ConfigFile = path
	cfg.DefaultProvider = fileCfg.DefaultProvider
	if fileCfg.PermissionMode != "" {
		cfg.PermissionMode = fileCfg.PermissionMode
	}
	if cfg.Providers == nil {
		cfg.Providers = make(map[string]config.ProviderConfig, len(fileCfg.Providers))
	}
	// Replace persisted provider table snapshot cleanly.
	cfg.Providers = make(map[string]config.ProviderConfig, len(fileCfg.Providers))
	for k, v := range fileCfg.Providers {
		cfg.Providers[k] = v
	}
}

func (m *Model) applyResolvedProvider(alias, modelOverride string, applyDefaultEffort bool) (config.ProviderConfig, bool) {
	cfg := m.ensureConfig()
	resolved, matched := cfg.ResolveProvider(alias, modelOverride)
	m.engine.SetProvider(llm.NewProvider(resolved))
	if resolved.Model != "" {
		m.engine.SetModel(resolved.Model)
	}
	if applyDefaultEffort && resolved.ReasoningEffort != "" {
		m.engine.SetReasoningEffort(resolved.ReasoningEffort)
	}
	m.activeProvider = resolved.Name
	cfg.Provider = resolved
	return resolved, matched
}

func (m *Model) applySecretForProvider(name, secret string) (string, error) {
	name = strings.TrimSpace(name)
	secret = strings.TrimSpace(secret)
	if name == "" {
		return "", fmt.Errorf("provider name is required")
	}
	if secret == "" {
		return "", fmt.Errorf("API key must not be empty")
	}
	fileCfg, path, err := m.loadEditableConfig()
	if err != nil {
		return "", err
	}
	pc, ok := fileCfg.Providers[name]
	if !ok {
		return "", fmt.Errorf("provider %q not found in %s (use /provider add %s <type> first)", name, path, name)
	}
	pc.APIKey = secret
	fileCfg.Providers[name] = pc
	if err := config.SaveConfigFile(path, fileCfg); err != nil {
		return "", err
	}
	m.syncRuntimeFromSaved(fileCfg, path)
	if strings.EqualFold(m.activeProviderName(), name) {
		m.applyResolvedProvider(name, m.engine.Model(), false)
	}
	return fmt.Sprintf("Saved API key for provider %q (%s) to %s.", name, config.MaskSecret(secret), path), nil
}

func (m *Model) handleProviderCommand(arg string) slashOutcome {
	fields := strings.Fields(arg)
	if len(fields) == 0 || strings.EqualFold(fields[0], "list") {
		return slashOutcome{handled: true, notice: m.formatProviderList()}
	}
	sub := strings.ToLower(fields[0])
	switch sub {
	case "use":
		if len(fields) < 2 {
			return slashOutcome{handled: true, notice: "Usage: /provider use <name>"}
		}
		name := fields[1]
		resolved, matched := m.applyResolvedProvider(name, "", true)
		if !matched {
			return slashOutcome{
				handled: true,
				notice:  fmt.Sprintf("Switched provider to built-in protocol %q (model=%s, key=%s). Tip: /provider add %s <type> <baseURL> [model] to persist.", resolved.Name, resolved.Model, resolved.MaskedAPIKey(), name),
			}
		}
		return slashOutcome{
			handled: true,
			notice:  fmt.Sprintf("Switched provider to %q (type=%s, model=%s, ctx=%d, key=%s).", resolved.Name, resolved.EffectiveType(), resolved.Model, resolved.ContextWindow, resolved.MaskedAPIKey()),
		}

	case "default":
		if len(fields) < 2 {
			return slashOutcome{handled: true, notice: "Usage: /provider default <name>"}
		}
		name := fields[1]
		fileCfg, path, err := m.loadEditableConfig()
		if err != nil {
			return slashOutcome{handled: true, notice: "Config error: " + err.Error()}
		}
		if _, ok := fileCfg.Providers[name]; !ok {
			return slashOutcome{handled: true, notice: fmt.Sprintf("Provider %q not found in %s.", name, path)}
		}
		fileCfg.DefaultProvider = name
		if err := config.SaveConfigFile(path, fileCfg); err != nil {
			return slashOutcome{handled: true, notice: "Save failed: " + err.Error()}
		}
		m.syncRuntimeFromSaved(fileCfg, path)
		resolved, _ := m.applyResolvedProvider(name, "", true)
		return slashOutcome{
			handled: true,
			notice:  fmt.Sprintf("Set default provider to %q (model=%s) and saved to %s.", name, resolved.Model, path),
		}

	case "add":
		if len(fields) < 3 {
			return slashOutcome{handled: true, notice: "Usage: /provider add <name> <type> [baseURL] [model] [key=<apiKey>]"}
		}
		name := fields[1]
		proto := fields[2]
		if !config.IsKnownProviderType(proto) {
			return slashOutcome{handled: true, notice: fmt.Sprintf("Unknown provider type %q (valid: %s)", proto, strings.Join(config.KnownProviderTypes(), ", "))}
		}
		pc := config.ProviderConfig{
			Name:    name,
			Type:    proto,
			BaseURL: config.DefaultBaseURLForType(proto),
			Model:   config.DefaultModelForType(proto),
		}
		var pos []string
		for _, tok := range fields[3:] {
			lower := strings.ToLower(tok)
			switch {
			case strings.HasPrefix(lower, "key="):
				pc.APIKey = strings.TrimSpace(tok[4:])
			case strings.HasPrefix(lower, "apikey="):
				pc.APIKey = strings.TrimSpace(tok[7:])
			case strings.HasPrefix(lower, "url="):
				pc.BaseURL = strings.TrimSpace(tok[4:])
			case strings.HasPrefix(lower, "model="):
				pc.Model = strings.TrimSpace(tok[6:])
			default:
				pos = append(pos, tok)
			}
		}
		if len(pos) >= 1 {
			pc.BaseURL = pos[0]
		}
		if len(pos) >= 2 {
			pc.Model = pos[1]
		}
		fileCfg, path, err := m.loadEditableConfig()
		if err != nil {
			return slashOutcome{handled: true, notice: "Config error: " + err.Error()}
		}
		if existing, ok := fileCfg.Providers[name]; ok && pc.APIKey == "" {
			pc.APIKey = existing.APIKey
		}
		fileCfg.Providers[name] = pc
		firstProvider := fileCfg.DefaultProvider == ""
		if firstProvider {
			fileCfg.DefaultProvider = name
		}
		if err := config.SaveConfigFile(path, fileCfg); err != nil {
			return slashOutcome{handled: true, notice: "Save failed: " + err.Error()}
		}
		m.syncRuntimeFromSaved(fileCfg, path)
		if firstProvider || strings.EqualFold(m.activeProviderName(), name) {
			m.applyResolvedProvider(name, "", false)
		}
		keyStatus := config.MaskSecret(pc.APIKey)
		hint := ""
		if strings.TrimSpace(pc.APIKey) == "" {
			hint = fmt.Sprintf(" (run `/provider key %s` to set API key securely)", name)
		}
		return slashOutcome{
			handled: true,
			notice:  fmt.Sprintf("Saved provider %q (type=%s, baseURL=%s, defaultModel=%s, key=%s) to %s.%s", name, pc.Type, pc.BaseURL, pc.Model, keyStatus, path, hint),
		}

	case "key":
		if len(fields) < 2 {
			return slashOutcome{handled: true, notice: "Usage: /provider key <name> [value|${ENV_VAR}]"}
		}
		name := fields[1]
		if len(fields) == 2 {
			fileCfg, path, err := m.loadEditableConfig()
			if err != nil {
				return slashOutcome{handled: true, notice: "Config error: " + err.Error()}
			}
			if _, ok := fileCfg.Providers[name]; !ok {
				return slashOutcome{handled: true, notice: fmt.Sprintf("Provider %q not found in %s.", name, path)}
			}
			m.openSecretPrompt(name)
			return slashOutcome{handled: true, cmd: textinput.Blink}
		}
		msg, err := m.applySecretForProvider(name, fields[2])
		if err != nil {
			return slashOutcome{handled: true, notice: "Failed to set key: " + err.Error()}
		}
		return slashOutcome{handled: true, notice: msg}

	case "set":
		if len(fields) < 3 {
			return slashOutcome{handled: true, notice: "Usage: /provider set <name> <field> [value]\nFields: type, url, key, model, context, max_tokens, effort, timeout, strict, web_search, read_url, safety, auto_title, user_id"}
		}
		name := fields[1]
		field := strings.ToLower(fields[2])
		if (field == "key" || field == "api_key" || field == "apikey") && len(fields) == 3 {
			fileCfg, path, err := m.loadEditableConfig()
			if err != nil {
				return slashOutcome{handled: true, notice: "Config error: " + err.Error()}
			}
			if _, ok := fileCfg.Providers[name]; !ok {
				return slashOutcome{handled: true, notice: fmt.Sprintf("Provider %q not found in %s.", name, path)}
			}
			m.openSecretPrompt(name)
			return slashOutcome{handled: true, cmd: textinput.Blink}
		}
		if len(fields) < 4 {
			return slashOutcome{handled: true, notice: fmt.Sprintf("Missing value for field %q.", field)}
		}
		val := strings.TrimSpace(fields[3])
		if field == "key" || field == "api_key" || field == "apikey" {
			msg, err := m.applySecretForProvider(name, val)
			if err != nil {
				return slashOutcome{handled: true, notice: "Failed to set key: " + err.Error()}
			}
			return slashOutcome{handled: true, notice: msg}
		}
		fileCfg, path, err := m.loadEditableConfig()
		if err != nil {
			return slashOutcome{handled: true, notice: "Config error: " + err.Error()}
		}
		pc, ok := fileCfg.Providers[name]
		if !ok {
			return slashOutcome{handled: true, notice: fmt.Sprintf("Provider %q not found in %s.", name, path)}
		}
		if err := applyProviderField(&pc, field, val); err != nil {
			return slashOutcome{handled: true, notice: err.Error()}
		}
		fileCfg.Providers[name] = pc
		if err := config.SaveConfigFile(path, fileCfg); err != nil {
			return slashOutcome{handled: true, notice: "Save failed: " + err.Error()}
		}
		m.syncRuntimeFromSaved(fileCfg, path)
		if strings.EqualFold(m.activeProviderName(), name) {
			m.applyResolvedProvider(name, "", field == "model" || field == "default_model")
		}
		return slashOutcome{
			handled: true,
			notice:  fmt.Sprintf("Updated %s.%s = %s (saved to %s).", name, field, val, path),
		}

	case "remove", "rm", "del":
		if len(fields) < 2 {
			return slashOutcome{handled: true, notice: "Usage: /provider remove <name>"}
		}
		name := fields[1]
		fileCfg, path, err := m.loadEditableConfig()
		if err != nil {
			return slashOutcome{handled: true, notice: "Config error: " + err.Error()}
		}
		if _, ok := fileCfg.Providers[name]; !ok {
			return slashOutcome{handled: true, notice: fmt.Sprintf("Provider %q not found in %s.", name, path)}
		}
		if len(fileCfg.Providers) <= 1 {
			return slashOutcome{handled: true, notice: "Cannot remove the last remaining provider."}
		}
		if strings.EqualFold(m.activeProviderName(), name) {
			return slashOutcome{handled: true, notice: fmt.Sprintf("Provider %q is currently active; switch first with `/provider use <other>`.", name)}
		}
		delete(fileCfg.Providers, name)
		if fileCfg.DefaultProvider == name {
			fileCfg.DefaultProvider = fileCfg.ProviderNames()[0]
		}
		if err := config.SaveConfigFile(path, fileCfg); err != nil {
			return slashOutcome{handled: true, notice: "Save failed: " + err.Error()}
		}
		m.syncRuntimeFromSaved(fileCfg, path)
		return slashOutcome{handled: true, notice: fmt.Sprintf("Removed provider %q from %s.", name, path)}

	default:
		// Shortcut: /provider <existing_name> switches to it directly.
		if m.cfg != nil {
			if _, ok := m.cfg.Providers[fields[0]]; ok {
				resolved, _ := m.applyResolvedProvider(fields[0], "", true)
				return slashOutcome{
					handled: true,
					notice:  fmt.Sprintf("Switched provider to %q (type=%s, model=%s, ctx=%d).", resolved.Name, resolved.EffectiveType(), resolved.Model, resolved.ContextWindow),
				}
			}
		}
		return slashOutcome{
			handled: true,
			notice:  "Usage: /provider [list | use <name> | default <name> | add <name> <type> [baseURL] [model] | set <name> <field> [value] | key <name> [value] | remove <name>]",
		}
	}
}

func applyProviderField(pc *config.ProviderConfig, field, val string) error {
	parseBool := func(raw string) (bool, error) {
		switch strings.ToLower(strings.TrimSpace(raw)) {
		case "1", "true", "yes", "on":
			return true, nil
		case "0", "false", "no", "off":
			return false, nil
		default:
			return false, fmt.Errorf("invalid boolean %q (use true/false)", raw)
		}
	}
	switch field {
	case "type":
		if !config.IsKnownProviderType(val) {
			return fmt.Errorf("unknown provider type %q (valid: %s)", val, strings.Join(config.KnownProviderTypes(), ", "))
		}
		pc.Type = val
	case "url", "base_url", "baseurl":
		pc.BaseURL = strings.TrimRight(val, "/")
	case "model", "default_model", "defaultmodel":
		pc.Model = val
	case "context", "context_window", "contextwindow":
		n, err := strconv.Atoi(val)
		if err != nil || n <= 0 {
			return fmt.Errorf("invalid contextWindow %q", val)
		}
		pc.ContextWindow = n
	case "max_tokens", "maxtokens":
		n, err := strconv.Atoi(val)
		if err != nil || n <= 0 {
			return fmt.Errorf("invalid maxTokens %q", val)
		}
		pc.MaxTokens = n
	case "timeout", "timeout_seconds":
		n, err := strconv.Atoi(val)
		if err != nil || n <= 0 {
			return fmt.Errorf("invalid timeoutSeconds %q", val)
		}
		pc.TimeoutSeconds = n
	case "effort", "reasoning_effort":
		switch strings.ToLower(val) {
		case "none", "low", "medium", "high", "max":
			pc.ReasoningEffort = strings.ToLower(val)
		case "off", "default", "":
			pc.ReasoningEffort = ""
		default:
			return fmt.Errorf("invalid reasoningEffort %q (use none|low|medium|high|max|off)", val)
		}
	case "strict", "strict_tools":
		b, err := parseBool(val)
		if err != nil {
			return err
		}
		pc.StrictTools = b
	case "web_search":
		b, err := parseBool(val)
		if err != nil {
			return err
		}
		pc.WebSearch = b
	case "read_url":
		b, err := parseBool(val)
		if err != nil {
			return err
		}
		pc.ReadURL = b
	case "auto_title":
		b, err := parseBool(val)
		if err != nil {
			return err
		}
		pc.AutoTitle = b
	case "safety", "safety_check":
		switch strings.ToLower(val) {
		case "low", "high":
			pc.SafetyCheck = strings.ToLower(val)
		case "off", "none", "":
			pc.SafetyCheck = ""
		default:
			return fmt.Errorf("invalid safetyCheck %q (use low|high|off)", val)
		}
	case "user_id", "userid":
		pc.UserID = val
	default:
		return fmt.Errorf("unknown provider field %q", field)
	}
	return nil
}

func (m *Model) formatProviderList() string {
	cfg := m.ensureConfig()
	active := m.activeProviderName()
	names := cfg.ProviderNames()
	if len(names) == 0 {
		p := cfg.Provider
		return fmt.Sprintf("Providers (runtime only; save via `/provider add <name> <type> <baseURL> [model]`):\n* %s  type=%s  model=%s  baseURL=%s  key=%s",
			active, p.EffectiveType(), m.engine.Model(), p.BaseURL, p.MaskedAPIKey())
	}
	lines := make([]string, 0, len(names)+1)
	lines = append(lines, fmt.Sprintf("Providers (%s):", m.effectiveConfigPath()))
	for _, n := range names {
		p := cfg.Providers[n]
		marker := " "
		if strings.EqualFold(n, active) {
			marker = "*"
		}
		defTag := ""
		if n == cfg.DefaultProvider {
			defTag = " (default)"
		}
		lines = append(lines, fmt.Sprintf("%s %s%s  type=%s  model=%s  models=%d  baseURL=%s  key=%s",
			marker, n, defTag, p.EffectiveType(), p.Model, len(p.Models), p.BaseURL, p.MaskedAPIKey()))
	}
	return strings.Join(lines, "\n")
}

func (m *Model) handleModelCommand(arg string) slashOutcome {
	fields := strings.Fields(arg)
	if len(fields) == 0 || strings.EqualFold(fields[0], "list") {
		return slashOutcome{handled: true, notice: m.formatModelList()}
	}
	sub := strings.ToLower(fields[0])
	switch sub {
	case "add":
		if len(fields) < 2 {
			return slashOutcome{handled: true, notice: "Usage: /model add <id|provider/id> [context=<n>] [max_tokens=<n>] [effort=<level>]"}
		}
		provName, modelID := m.splitProviderModel(fields[1])
		mc := config.ModelConfig{ID: modelID}
		for _, tok := range fields[2:] {
			kv := strings.SplitN(tok, "=", 2)
			if len(kv) != 2 {
				return slashOutcome{handled: true, notice: fmt.Sprintf("Invalid option %q (use key=value)", tok)}
			}
			k := strings.ToLower(kv[0])
			v := strings.TrimSpace(kv[1])
			switch k {
			case "context", "context_window", "contextwindow":
				n, err := strconv.Atoi(v)
				if err != nil || n <= 0 {
					return slashOutcome{handled: true, notice: fmt.Sprintf("Invalid contextWindow %q", v)}
				}
				mc.ContextWindow = n
			case "max_tokens", "maxtokens":
				n, err := strconv.Atoi(v)
				if err != nil || n <= 0 {
					return slashOutcome{handled: true, notice: fmt.Sprintf("Invalid maxTokens %q", v)}
				}
				mc.MaxTokens = n
			case "effort", "reasoning_effort":
				switch strings.ToLower(v) {
				case "none", "low", "medium", "high", "max":
					mc.ReasoningEffort = strings.ToLower(v)
				default:
					return slashOutcome{handled: true, notice: fmt.Sprintf("Invalid effort %q", v)}
				}
			default:
				return slashOutcome{handled: true, notice: fmt.Sprintf("Unknown model option %q", k)}
			}
		}
		fileCfg, path, err := m.loadEditableConfig()
		if err != nil {
			return slashOutcome{handled: true, notice: "Config error: " + err.Error()}
		}
		pc, ok := fileCfg.Providers[provName]
		if !ok {
			return slashOutcome{handled: true, notice: fmt.Sprintf("Provider %q not found in %s.", provName, path)}
		}
		pc.UpsertModel(mc)
		fileCfg.Providers[provName] = pc
		if err := config.SaveConfigFile(path, fileCfg); err != nil {
			return slashOutcome{handled: true, notice: "Save failed: " + err.Error()}
		}
		m.syncRuntimeFromSaved(fileCfg, path)
		if strings.EqualFold(m.activeProviderName(), provName) && m.engine.Model() == modelID {
			m.applyResolvedProvider(provName, modelID, mc.ReasoningEffort != "")
		}
		return slashOutcome{handled: true, notice: fmt.Sprintf("Saved model %s/%s to %s.", provName, modelID, path)}

	case "remove", "rm", "del":
		if len(fields) < 2 {
			return slashOutcome{handled: true, notice: "Usage: /model remove <id|provider/id>"}
		}
		provName, modelID := m.splitProviderModel(fields[1])
		fileCfg, path, err := m.loadEditableConfig()
		if err != nil {
			return slashOutcome{handled: true, notice: "Config error: " + err.Error()}
		}
		pc, ok := fileCfg.Providers[provName]
		if !ok {
			return slashOutcome{handled: true, notice: fmt.Sprintf("Provider %q not found in %s.", provName, path)}
		}
		if !pc.RemoveModel(modelID) {
			return slashOutcome{handled: true, notice: fmt.Sprintf("Model %q not found under provider %q.", modelID, provName)}
		}
		fileCfg.Providers[provName] = pc
		if err := config.SaveConfigFile(path, fileCfg); err != nil {
			return slashOutcome{handled: true, notice: "Save failed: " + err.Error()}
		}
		m.syncRuntimeFromSaved(fileCfg, path)
		return slashOutcome{handled: true, notice: fmt.Sprintf("Removed model %s/%s from %s.", provName, modelID, path)}

	case "default":
		if len(fields) < 2 {
			return slashOutcome{handled: true, notice: "Usage: /model default <id|provider/id>"}
		}
		provName, modelID := m.splitProviderModel(fields[1])
		fileCfg, path, err := m.loadEditableConfig()
		if err != nil {
			return slashOutcome{handled: true, notice: "Config error: " + err.Error()}
		}
		pc, ok := fileCfg.Providers[provName]
		if !ok {
			return slashOutcome{handled: true, notice: fmt.Sprintf("Provider %q not found in %s.", provName, path)}
		}
		pc.Model = modelID
		fileCfg.Providers[provName] = pc
		if err := config.SaveConfigFile(path, fileCfg); err != nil {
			return slashOutcome{handled: true, notice: "Save failed: " + err.Error()}
		}
		m.syncRuntimeFromSaved(fileCfg, path)
		if strings.EqualFold(m.activeProviderName(), provName) {
			m.applyResolvedProvider(provName, modelID, false)
		}
		return slashOutcome{handled: true, notice: fmt.Sprintf("Set default model for %q to %q (%s).", provName, modelID, path)}

	default:
		target := fields[0]
		activeProv := m.activeProviderName()
		provName, modelID := m.splitProviderModel(target)
		if provName != "" && !strings.EqualFold(provName, activeProv) {
			resolved, _ := m.applyResolvedProvider(provName, modelID, false)
			if mc, ok := m.findModelMeta(provName, modelID); ok && mc.ReasoningEffort != "" {
				m.engine.SetReasoningEffort(mc.ReasoningEffort)
			}
			return slashOutcome{
				handled: true,
				notice:  fmt.Sprintf("Switched to %s/%s (ctx=%d, maxTokens=%d).", resolved.Name, resolved.Model, resolved.ContextWindow, resolved.MaxTokens),
			}
		}
		if m.cfg != nil {
			if _, ok := m.cfg.Providers[activeProv]; ok {
				resolved, _ := m.applyResolvedProvider(activeProv, modelID, false)
				if mc, ok := m.findModelMeta(activeProv, modelID); ok && mc.ReasoningEffort != "" {
					m.engine.SetReasoningEffort(mc.ReasoningEffort)
				}
				return slashOutcome{
					handled: true,
					notice:  fmt.Sprintf("Switched model to %s (ctx=%d, maxTokens=%d).", resolved.Model, resolved.ContextWindow, resolved.MaxTokens),
				}
			}
		}
		m.engine.SetModel(modelID)
		return slashOutcome{handled: true, notice: fmt.Sprintf("Switched model to %s.", modelID)}
	}
}

func (m *Model) splitProviderModel(raw string) (provName, modelID string) {
	trimmed := strings.TrimSpace(raw)
	active := m.activeProviderName()
	if i := strings.Index(trimmed, "/"); i > 0 && i < len(trimmed)-1 {
		prefix := strings.TrimSpace(trimmed[:i])
		rest := strings.TrimSpace(trimmed[i+1:])
		if m.cfg != nil {
			if pc, ok := m.cfg.Providers[active]; ok {
				if _, exists := pc.FindModel(trimmed); exists {
					return active, trimmed
				}
			}
			if _, ok := m.cfg.Providers[prefix]; ok {
				return prefix, rest
			}
			for alias := range m.cfg.Providers {
				if strings.EqualFold(alias, prefix) {
					return alias, rest
				}
			}
		}
	}
	return active, trimmed
}

func (m *Model) findModelMeta(provName, modelID string) (config.ModelConfig, bool) {
	if m.cfg == nil {
		return config.ModelConfig{}, false
	}
	if pc, ok := m.cfg.Providers[provName]; ok {
		return pc.FindModel(modelID)
	}
	return config.ModelConfig{}, false
}

func (m *Model) formatModelList() string {
	provName := m.activeProviderName()
	curModel := m.engine.Model()
	if m.cfg == nil {
		return fmt.Sprintf("Current model: %s (usage: /model <id|provider/id>)", curModel)
	}
	pc, ok := m.cfg.Providers[provName]
	if !ok {
		return fmt.Sprintf("Current model: %s (provider=%s)\nUsage: /model <id> | /model <provider>/<id> | /model add <id> [context=<n>] [max_tokens=<n>] [effort=<level>]", curModel, provName)
	}
	lines := []string{fmt.Sprintf("Models for %s (default=%s, ctx=%d, maxTokens=%d):", provName, pc.Model, pc.ContextWindow, pc.MaxTokens)}
	if len(pc.Models) == 0 {
		lines = append(lines, fmt.Sprintf("* %s (active)", curModel))
	} else {
		for _, mc := range pc.Models {
			marker := " "
			if mc.ID == curModel {
				marker = "*"
			}
			cw := pc.ContextWindow
			if mc.ContextWindow > 0 {
				cw = mc.ContextWindow
			}
			mt := pc.MaxTokens
			if mc.MaxTokens > 0 {
				mt = mc.MaxTokens
			}
			eff := mc.ReasoningEffort
			if eff == "" {
				eff = pc.ReasoningEffort
			}
			if eff == "" {
				eff = "default"
			}
			defTag := ""
			if mc.ID == pc.Model {
				defTag = " (default)"
			}
			lines = append(lines, fmt.Sprintf("%s %s%s  ctx=%d  maxTokens=%d  effort=%s", marker, mc.ID, defTag, cw, mt, eff))
		}
	}
	return strings.Join(lines, "\n")
}
