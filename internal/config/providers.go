package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/pelletier/go-toml/v2"
)

var envPlaceholderRE = regexp.MustCompile(`\$\{([A-Za-z_][A-Za-z0-9_]*)\}`)

// ModelConfig describes an individual model entry and optional parameter overrides
// scoped to a provider. Unset fields inherit from the enclosing ProviderConfig.
type ModelConfig struct {
	ID              string `toml:"id" json:"id"`
	ContextWindow   int    `toml:"contextWindow,omitempty" json:"contextWindow,omitempty"`
	MaxTokens       int    `toml:"maxTokens,omitempty" json:"maxTokens,omitempty"`
	ReasoningEffort string `toml:"reasoningEffort,omitempty" json:"reasoningEffort,omitempty"`
}

// KnownProviderTypes returns the canonical list of supported wire protocols.
func KnownProviderTypes() []string {
	return []string{"openai", "openai-responses", "deepseek", "ai-proxy", "anthropic", "gemini"}
}

// IsKnownProviderType reports whether raw maps to a known built-in wire protocol.
func IsKnownProviderType(raw string) bool {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "openai", "openai-chat", "chat",
		"openai-responses", "responses",
		"deepseek",
		"ai-proxy", "aiproxy",
		"anthropic", "claude",
		"gemini", "google":
		return true
	default:
		return false
	}
}

// DefaultBaseURLForType returns the canonical default API base URL for proto.
func DefaultBaseURLForType(proto string) string {
	switch normalizeProviderName(proto) {
	case "anthropic":
		return "https://api.anthropic.com"
	case "gemini":
		return "https://generativelanguage.googleapis.com"
	case "deepseek":
		return "https://api.deepseek.com/v1"
	default:
		return "https://api.openai.com/v1"
	}
}

// DefaultModelForType returns a sensible default model ID for proto.
func DefaultModelForType(proto string) string {
	switch normalizeProviderName(proto) {
	case "anthropic":
		return "claude-sonnet-4"
	case "gemini":
		return "gemini-2.5-pro"
	case "deepseek":
		return "deepseek-flash"
	default:
		return "gpt-4o"
	}
}

// ExpandEnvValue expands ${VAR_NAME} placeholders using os.Getenv.
func ExpandEnvValue(raw string) string {
	if !strings.Contains(raw, "${") {
		return raw
	}
	return envPlaceholderRE.ReplaceAllStringFunc(raw, func(match string) string {
		name := match[2 : len(match)-1]
		return os.Getenv(name)
	})
}

// IsEnvRef reports whether raw is a pure ${VAR_NAME} environment variable reference.
func IsEnvRef(raw string) (string, bool) {
	t := strings.TrimSpace(raw)
	if len(t) > 3 && strings.HasPrefix(t, "${") && strings.HasSuffix(t, "}") {
		name := t[2 : len(t)-1]
		if envPlaceholderRE.MatchString(t) && "${"+name+"}" == t {
			return name, true
		}
	}
	return "", false
}

// MaskSecret formats a secret for display without ever exposing plaintext values.
func MaskSecret(raw string) string {
	t := strings.TrimSpace(raw)
	if t == "" {
		return "not set"
	}
	if envName, ok := IsEnvRef(t); ok {
		if strings.TrimSpace(os.Getenv(envName)) != "" {
			return fmt.Sprintf("${%s} (set)", envName)
		}
		return fmt.Sprintf("${%s} (unset)", envName)
	}
	if len(t) >= 12 {
		return t[:3] + "..." + t[len(t)-4:]
	}
	return "***"
}

// EffectiveType returns the normalized wire protocol for p.
func (p ProviderConfig) EffectiveType() string {
	if t := strings.TrimSpace(p.Type); t != "" {
		return normalizeProviderName(t)
	}
	return normalizeProviderName(p.Name)
}

// ExpandedAPIKey returns p.APIKey with ${ENV_VAR} references expanded.
func (p ProviderConfig) ExpandedAPIKey() string {
	return strings.TrimSpace(ExpandEnvValue(p.APIKey))
}

// MaskedAPIKey returns a safe human-readable status for p.APIKey.
func (p ProviderConfig) MaskedAPIKey() string {
	if strings.TrimSpace(p.APIKey) != "" {
		return MaskSecret(p.APIKey)
	}
	if vendorEnv := vendorAPIKeyEnv(p.EffectiveType()); vendorEnv != "" {
		if strings.TrimSpace(os.Getenv(vendorEnv)) != "" {
			return fmt.Sprintf("env:%s (set)", vendorEnv)
		}
	}
	return "not set"
}

// EffectiveAPIKey returns p.APIKey with ${ENV_VAR} references expanded, falling
// back to the vendor's standard environment variable when empty.
func (p ProviderConfig) EffectiveAPIKey() string {
	if key := p.ExpandedAPIKey(); key != "" {
		return key
	}
	if vendorEnv := vendorAPIKeyEnv(p.EffectiveType()); vendorEnv != "" {
		return strings.TrimSpace(os.Getenv(vendorEnv))
	}
	return ""
}

// HasAPIKey reports whether a non-empty credential is available for p (either
// directly/via ${ENV_VAR} expansion or via the vendor's standard env variable).
// It never exposes the secret value itself.
func (p ProviderConfig) HasAPIKey() bool {
	return p.EffectiveAPIKey() != ""
}

// HasCustomBaseURL reports whether p.BaseURL explicitly points to a non-default
// endpoint for its effective wire protocol.
func (p ProviderConfig) HasCustomBaseURL() bool {
	trimmed := strings.TrimRight(strings.TrimSpace(p.BaseURL), "/")
	if trimmed == "" {
		return false
	}
	def := strings.TrimRight(DefaultBaseURLForType(p.EffectiveType()), "/")
	return !strings.EqualFold(trimmed, def)
}

// ReadinessReason classifies why a configured provider is or is not ready to use.
type ReadinessReason string

const (
	ReadinessReady         ReadinessReason = "ready"
	ReadinessNoConfig      ReadinessReason = "no_config"
	ReadinessMissingAPIKey ReadinessReason = "missing_api_key"
	ReadinessUnsetEnvVar   ReadinessReason = "unset_env_var"
)

// ProviderReadiness summarizes whether the active LLM provider is ready for requests.
type ProviderReadiness struct {
	Ready        bool
	Reason       ReadinessReason
	ProviderName string
	EnvVar       string
	Message      string
}

// CheckProviderReadiness checks whether c's active provider can be used without setup.
// A provider is ready if an API key is available or if a non-default baseURL is configured.
func (c Config) CheckProviderReadiness() ProviderReadiness {
	name := strings.TrimSpace(c.Provider.Name)
	if name == "" {
		name = c.Provider.EffectiveType()
	}
	if c.Provider.HasAPIKey() {
		return ProviderReadiness{
			Ready:        true,
			Reason:       ReadinessReady,
			ProviderName: name,
		}
	}
	if c.Provider.HasCustomBaseURL() {
		return ProviderReadiness{
			Ready:        true,
			Reason:       ReadinessReady,
			ProviderName: name,
		}
	}

	rawAPIKey := c.Provider.APIKey
	if len(c.Providers) > 0 && name != "" {
		if entry, ok := c.Providers[name]; ok {
			rawAPIKey = entry.APIKey
		} else {
			for alias, entry := range c.Providers {
				if strings.EqualFold(alias, name) {
					rawAPIKey = entry.APIKey
					name = alias
					break
				}
			}
		}
	}
	if envName, ok := IsEnvRef(rawAPIKey); ok {
		return ProviderReadiness{
			Ready:        false,
			Reason:       ReadinessUnsetEnvVar,
			ProviderName: name,
			EnvVar:       envName,
			Message:      fmt.Sprintf("Provider %q references ${%s}, which is not set in the environment.", name, envName),
		}
	}
	if len(c.Providers) > 0 || strings.TrimSpace(c.DefaultProvider) != "" {
		return ProviderReadiness{
			Ready:        false,
			Reason:       ReadinessMissingAPIKey,
			ProviderName: name,
			Message:      fmt.Sprintf("Provider %q has no API key configured.", name),
		}
	}
	return ProviderReadiness{
		Ready:        false,
		Reason:       ReadinessNoConfig,
		ProviderName: name,
		Message:      "No LLM provider is configured yet.",
	}
}

// ProviderCapabilities describes the runtime protocol capabilities and enabled
// feature flags for a ProviderConfig. It is safe to serialize over ACP and never
// contains credentials or private headers.
type ProviderCapabilities struct {
	Protocol        string   `json:"protocol"`
	Configured      bool     `json:"configured"`
	Streaming       bool     `json:"streaming"`
	Tools           bool     `json:"tools"`
	ImageInput      bool     `json:"imageInput"`
	ThinkingStream  bool     `json:"thinkingStream"`
	ReasoningEffort []string `json:"reasoningEffort,omitempty"`
	PromptCache     bool     `json:"promptCache"`
	StrictTools     bool     `json:"strictTools,omitempty"`
	WebSearch       bool     `json:"webSearch,omitempty"`
	ReadURL         bool     `json:"readURL,omitempty"`
	AutoTitle       bool     `json:"autoTitle,omitempty"`
	SafetyCheck     string   `json:"safetyCheck,omitempty"`
}

// Capabilities derives the structured capability matrix for p based on its
// normalized wire protocol and currently enabled options.
func (p ProviderConfig) Capabilities() ProviderCapabilities {
	proto := p.EffectiveType()
	caps := ProviderCapabilities{
		Protocol:       proto,
		Configured:     p.HasAPIKey(),
		Streaming:      true,
		Tools:          true,
		ImageInput:     true,
		ThinkingStream: true,
	}
	switch proto {
	case "deepseek":
		caps.ReasoningEffort = []string{"none", "low", "medium", "high", "max"}
		caps.PromptCache = true
		caps.StrictTools = p.StrictTools
		caps.WebSearch = p.WebSearch
		caps.ReadURL = p.ReadURL
		caps.AutoTitle = p.AutoTitle
		switch strings.ToLower(strings.TrimSpace(p.SafetyCheck)) {
		case "low", "high":
			caps.SafetyCheck = strings.ToLower(strings.TrimSpace(p.SafetyCheck))
		}
	case "openai-responses":
		caps.ReasoningEffort = []string{"none", "low", "medium", "high", "max"}
		caps.PromptCache = true
	case "anthropic":
		caps.PromptCache = true
	case "gemini":
		caps.PromptCache = false
	default:
		// openai, ai-proxy, and OpenAI-compatible gateways.
		caps.ReasoningEffort = []string{"none", "low", "medium", "high", "max"}
		caps.PromptCache = true
		caps.StrictTools = p.StrictTools
	}
	return caps
}

func vendorAPIKeyEnv(proto string) string {
	switch normalizeProviderName(proto) {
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

// ModelIDs returns deduplicated configured model IDs in order.
func (p ProviderConfig) ModelIDs() []string {
	var out []string
	seen := make(map[string]struct{}, len(p.Models))
	for _, m := range p.Models {
		id := strings.TrimSpace(m.ID)
		if id == "" {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	return out
}

// FindModel returns the structured ModelConfig matching id (exact trim match).
func (p ProviderConfig) FindModel(id string) (ModelConfig, bool) {
	target := strings.TrimSpace(id)
	if target == "" {
		return ModelConfig{}, false
	}
	for _, m := range p.Models {
		if strings.TrimSpace(m.ID) == target {
			return m, true
		}
	}
	return ModelConfig{}, false
}

// ApplyModel returns a copy of p with modelID applied and any model-level
// ContextWindow, MaxTokens, and ReasoningEffort overrides merged in.
func (p ProviderConfig) ApplyModel(modelID string) ProviderConfig {
	out := p
	id := strings.TrimSpace(modelID)
	if id == "" {
		id = strings.TrimSpace(p.Model)
	}
	if id != "" {
		out.Model = id
	}
	if mc, ok := p.FindModel(out.Model); ok {
		if mc.ContextWindow > 0 {
			out.ContextWindow = mc.ContextWindow
		}
		if mc.MaxTokens > 0 {
			out.MaxTokens = mc.MaxTokens
		}
		if strings.TrimSpace(mc.ReasoningEffort) != "" {
			out.ReasoningEffort = strings.TrimSpace(mc.ReasoningEffort)
		}
	}
	return out
}

// UpsertModel inserts or updates m in p.Models while preserving order.
func (p *ProviderConfig) UpsertModel(m ModelConfig) {
	m.ID = strings.TrimSpace(m.ID)
	if m.ID == "" {
		return
	}
	m.ReasoningEffort = strings.TrimSpace(m.ReasoningEffort)
	for i := range p.Models {
		if strings.TrimSpace(p.Models[i].ID) == m.ID {
			p.Models[i] = m
			return
		}
	}
	p.Models = append(p.Models, m)
}

// RemoveModel deletes the model matching id from p.Models.
func (p *ProviderConfig) RemoveModel(id string) bool {
	target := strings.TrimSpace(id)
	for i := range p.Models {
		if strings.TrimSpace(p.Models[i].ID) == target {
			p.Models = append(p.Models[:i], p.Models[i+1:]...)
			return true
		}
	}
	return false
}

func normalizeProviderEntry(alias string, p ProviderConfig) ProviderConfig {
	alias = strings.TrimSpace(alias)
	if alias != "" {
		p.Name = alias
	}
	p.Type = p.EffectiveType()
	p.BaseURL = strings.TrimRight(strings.TrimSpace(p.BaseURL), "/")
	if p.BaseURL == "" {
		p.BaseURL = DefaultBaseURLForType(p.Type)
	}
	if strings.TrimSpace(p.Model) == "" {
		if ids := p.ModelIDs(); len(ids) > 0 {
			p.Model = ids[0]
		} else {
			p.Model = DefaultModelForType(p.Type)
		}
	}
	if p.ContextWindow <= 0 {
		p.ContextWindow = DefaultContextWindow
	}
	if p.MaxTokens <= 0 {
		p.MaxTokens = DefaultMaxTokens
	}
	if p.TimeoutSeconds <= 0 {
		p.TimeoutSeconds = DefaultHTTPTimeout
	}
	switch strings.ToLower(strings.TrimSpace(p.SafetyCheck)) {
	case "low":
		p.SafetyCheck = "low"
	case "high":
		p.SafetyCheck = "high"
	default:
		p.SafetyCheck = ""
	}
	p.UserID = strings.TrimSpace(p.UserID)
	p.ReasoningEffort = strings.TrimSpace(p.ReasoningEffort)
	p.Models = dedupModels(p.Models)
	return p
}

func dedupModels(in []ModelConfig) []ModelConfig {
	if len(in) == 0 {
		return nil
	}
	out := make([]ModelConfig, 0, len(in))
	idx := make(map[string]int, len(in))
	for _, m := range in {
		id := strings.TrimSpace(m.ID)
		if id == "" {
			continue
		}
		m.ID = id
		m.ReasoningEffort = strings.TrimSpace(m.ReasoningEffort)
		if i, ok := idx[id]; ok {
			out[i] = mergeModelConfig(out[i], m)
			continue
		}
		idx[id] = len(out)
		out = append(out, m)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func mergeModelConfig(base, extra ModelConfig) ModelConfig {
	out := base
	if extra.ID != "" {
		out.ID = extra.ID
	}
	if extra.ContextWindow > 0 {
		out.ContextWindow = extra.ContextWindow
	}
	if extra.MaxTokens > 0 {
		out.MaxTokens = extra.MaxTokens
	}
	if strings.TrimSpace(extra.ReasoningEffort) != "" {
		out.ReasoningEffort = strings.TrimSpace(extra.ReasoningEffort)
	}
	return out
}

func mergeModelIDs(existing []ModelConfig, ids []string) []ModelConfig {
	out := dedupModels(existing)
	seen := make(map[string]struct{}, len(out))
	for _, m := range out {
		seen[m.ID] = struct{}{}
	}
	for _, raw := range ids {
		id := strings.TrimSpace(raw)
		if id == "" {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, ModelConfig{ID: id})
	}
	return out
}

// ProviderNames returns configured provider aliases with DefaultProvider first,
// followed by remaining names sorted alphabetically.
func (c Config) ProviderNames() []string {
	if len(c.Providers) == 0 {
		return nil
	}
	keys := make([]string, 0, len(c.Providers))
	for k := range c.Providers {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	def := strings.TrimSpace(c.DefaultProvider)
	if def != "" {
		if _, ok := c.Providers[def]; ok {
			out := make([]string, 0, len(keys))
			out = append(out, def)
			for _, k := range keys {
				if k != def {
					out = append(out, k)
				}
			}
			return out
		}
	}
	return keys
}

// ResolveProvider resolves aliasOrType from c.Providers (falling back to treating it
// as a built-in protocol name when not found). It applies model-level overrides and
// expands ${ENV_VAR} placeholders on the returned runtime ProviderConfig copy.
// The bool return reports whether aliasOrType matched a configured provider alias.
func (c Config) ResolveProvider(aliasOrType, modelOverride string) (ProviderConfig, bool) {
	key := strings.TrimSpace(aliasOrType)
	if key == "" {
		key = strings.TrimSpace(c.DefaultProvider)
	}
	if key != "" && len(c.Providers) > 0 {
		if p, ok := c.Providers[key]; ok {
			resolved := normalizeProviderEntry(key, p)
			resolved = resolved.ApplyModel(modelOverride)
			resolved.APIKey = resolved.ExpandedAPIKey()
			if resolved.APIKey == "" {
				if envName := vendorAPIKeyEnv(resolved.EffectiveType()); envName != "" {
					resolved.APIKey = strings.TrimSpace(os.Getenv(envName))
				}
			}
			return resolved, true
		}
		// Case-insensitive alias lookup.
		for alias, p := range c.Providers {
			if strings.EqualFold(alias, key) {
				resolved := normalizeProviderEntry(alias, p)
				resolved = resolved.ApplyModel(modelOverride)
				resolved.APIKey = resolved.ExpandedAPIKey()
				if resolved.APIKey == "" {
					if envName := vendorAPIKeyEnv(resolved.EffectiveType()); envName != "" {
						resolved.APIKey = strings.TrimSpace(os.Getenv(envName))
					}
				}
				return resolved, true
			}
		}
	}

	proto := normalizeProviderName(key)
	alias := key
	if alias == "" {
		alias = proto
	}
	resolved := normalizeProviderEntry(alias, ProviderConfig{
		Name:    alias,
		Type:    proto,
		BaseURL: DefaultBaseURLForType(proto),
		Model:   DefaultModelForType(proto),
	})
	resolved = resolved.ApplyModel(modelOverride)
	if envName := vendorAPIKeyEnv(resolved.EffectiveType()); envName != "" {
		resolved.APIKey = strings.TrimSpace(os.Getenv(envName))
	}
	return resolved, false
}

// DefaultConfigPath returns explicitPath if non-empty, otherwise ~/.workorch/config.toml.
func DefaultConfigPath(explicitPath string) string {
	if p := strings.TrimSpace(explicitPath); p != "" {
		return p
	}
	if home := DefaultHomeDir(); home != "" {
		return filepath.Join(home, "config.toml")
	}
	return ""
}

// LoadConfigFile reads a TOML config file without applying environment variable
// expansion so ${ENV_VAR} references are preserved across edits and saves.
func LoadConfigFile(path string) (Config, error) {
	cfg := Default()
	cfg.ConfigFile = path
	if strings.TrimSpace(path) == "" {
		return cfg, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return cfg, nil
		}
		return Config{}, err
	}
	var parsed Config
	if err := toml.Unmarshal(data, &parsed); err != nil {
		return Config{}, fmt.Errorf("parse %s: %w", path, err)
	}
	if strings.TrimSpace(parsed.DefaultMode) != "" {
		cfg.DefaultMode = parsed.DefaultMode
	}
	if strings.TrimSpace(parsed.PermissionMode) != "" {
		cfg.PermissionMode = parsed.PermissionMode
	}
	if parsed.MaxLoopCount > 0 {
		cfg.MaxLoopCount = parsed.MaxLoopCount
	}
	if strings.TrimSpace(parsed.SessionDir) != "" {
		cfg.SessionDir = parsed.SessionDir
	}
	cfg.AllowedRoots = dedupStrings(parsed.AllowedRoots)
	cfg.DeniedPaths = dedupStrings(parsed.DeniedPaths)
	cfg.DisableGitCheckpoint = parsed.DisableGitCheckpoint
	cfg.MCPServers = parsed.MCPServers
	cfg.DefaultProvider = strings.TrimSpace(parsed.DefaultProvider)
	if len(parsed.Providers) > 0 {
		cfg.Providers = make(map[string]ProviderConfig, len(parsed.Providers))
		for k, v := range parsed.Providers {
			alias := strings.TrimSpace(k)
			if alias == "" {
				continue
			}
			v.Name = alias
			if strings.TrimSpace(v.Type) == "" {
				v.Type = normalizeProviderName(alias)
			}
			v.Models = dedupModels(v.Models)
			cfg.Providers[alias] = v
		}
	}
	return cfg, nil
}

// SaveConfigFile atomically writes cfg to path with 0700 parent directory and 0600 file permissions.
func SaveConfigFile(path string, cfg Config) error {
	path = strings.TrimSpace(path)
	if path == "" {
		return fmt.Errorf("config file path must not be empty")
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create config dir %s: %w", dir, err)
	}
	// Strip runtime-only fields before encoding.
	persist := cfg
	persist.Provider = ProviderConfig{}
	persist.LoadedFrom = nil
	persist.ConfigFile = ""
	if len(persist.Providers) > 0 {
		cleaned := make(map[string]ProviderConfig, len(persist.Providers))
		for k, v := range persist.Providers {
			alias := strings.TrimSpace(k)
			if alias == "" {
				continue
			}
			v.Name = ""
			v.Type = normalizeProviderName(v.Type)
			v.BaseURL = strings.TrimRight(strings.TrimSpace(v.BaseURL), "/")
			v.Model = strings.TrimSpace(v.Model)
			v.Models = dedupModels(v.Models)
			cleaned[alias] = v
		}
		persist.Providers = cleaned
	}
	data, err := toml.Marshal(&persist)
	if err != nil {
		return fmt.Errorf("encode config TOML: %w", err)
	}

	tmp, err := os.CreateTemp(dir, ".config-*.toml.tmp")
	if err != nil {
		return fmt.Errorf("create temp config file: %w", err)
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("write temp config file: %w", err)
	}
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("chmod temp config file: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("sync temp config file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close temp config file: %w", err)
	}
	if err := os.Rename(tmpPath, path); err != nil {
		return fmt.Errorf("replace config file %s: %w", path, err)
	}
	cleanup = false
	return nil
}

// ParseProviderSpecsJSON parses a JSON array of provider objects or a map of name -> provider object.
func ParseProviderSpecsJSON(raw []byte) ([]ProviderConfig, error) {
	raw = []byte(strings.TrimSpace(string(raw)))
	if len(raw) == 0 {
		return nil, nil
	}
	switch raw[0] {
	case '[':
		var arr []map[string]any
		if err := json.Unmarshal(raw, &arr); err != nil {
			return nil, fmt.Errorf("parse providers array JSON: %w", err)
		}
		out := make([]ProviderConfig, 0, len(arr))
		for _, item := range arr {
			pc, err := ParseProviderSpecMap(item, "")
			if err != nil {
				return nil, err
			}
			out = append(out, pc)
		}
		return out, nil
	case '{':
		var obj map[string]json.RawMessage
		if err := json.Unmarshal(raw, &obj); err != nil {
			return nil, fmt.Errorf("parse providers object JSON: %w", err)
		}
		keys := make([]string, 0, len(obj))
		for k := range obj {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		out := make([]ProviderConfig, 0, len(keys))
		for _, k := range keys {
			var item map[string]any
			if err := json.Unmarshal(obj[k], &item); err != nil {
				return nil, fmt.Errorf("parse provider %q JSON: %w", k, err)
			}
			pc, err := ParseProviderSpecMap(item, k)
			if err != nil {
				return nil, err
			}
			out = append(out, pc)
		}
		return out, nil
	default:
		return nil, fmt.Errorf("providers JSON must be an array or object")
	}
}

// ParseProviderSpecMap converts a loosely typed JSON/ACP _meta provider object into ProviderConfig.
// It supports both "model" and "defaultModel", and accepts "models" elements as either strings
// or structured objects ({id, contextWindow, maxTokens, reasoningEffort}).
func ParseProviderSpecMap(m map[string]any, fallbackName string) (ProviderConfig, error) {
	if len(m) == 0 {
		return ProviderConfig{}, fmt.Errorf("provider object must not be empty")
	}
	mapStr := func(obj map[string]any, keys ...string) string {
		for _, k := range keys {
			if v, ok := obj[k].(string); ok {
				if t := strings.TrimSpace(v); t != "" {
					return t
				}
			}
		}
		return ""
	}
	mapNum := func(obj map[string]any, keys ...string) int {
		for _, k := range keys {
			switch v := obj[k].(type) {
			case float64:
				if int(v) > 0 {
					return int(v)
				}
			case int:
				if v > 0 {
					return v
				}
			}
		}
		return 0
	}
	str := func(keys ...string) string { return mapStr(m, keys...) }
	num := func(keys ...string) int { return mapNum(m, keys...) }
	optFloat := func(key string) *float64 {
		if v, ok := m[key].(float64); ok {
			cp := v
			return &cp
		}
		return nil
	}
	optBool := func(key string) bool {
		v, _ := m[key].(bool)
		return v
	}

	name := str("name")
	if name == "" {
		name = strings.TrimSpace(fallbackName)
	}
	typ := str("type")
	if typ == "" {
		typ = name
	}
	if name == "" && typ != "" {
		name = normalizeProviderName(typ)
	}
	if name == "" {
		return ProviderConfig{}, fmt.Errorf("provider requires 'name' or 'type'")
	}

	var models []ModelConfig
	if rawModels, ok := m["models"].([]any); ok {
		for _, item := range rawModels {
			switch mv := item.(type) {
			case string:
				if id := strings.TrimSpace(mv); id != "" {
					models = append(models, ModelConfig{ID: id})
				}
			case map[string]any:
				id := mapStr(mv, "id")
				if id == "" {
					return ProviderConfig{}, fmt.Errorf("provider %q model entry missing 'id'", name)
				}
				models = append(models, ModelConfig{
					ID:              id,
					ContextWindow:   mapNum(mv, "contextWindow", "context_window"),
					MaxTokens:       mapNum(mv, "maxTokens", "max_tokens"),
					ReasoningEffort: mapStr(mv, "reasoningEffort", "reasoning_effort"),
				})
			default:
				return ProviderConfig{}, fmt.Errorf("provider %q models entries must be string or object", name)
			}
		}
	}

	pc := ProviderConfig{
		Name:            name,
		Type:            normalizeProviderName(typ),
		BaseURL:         str("baseURL", "baseUrl", "base_url"),
		APIKey:          str("apiKey", "api_key"),
		Model:           str("defaultModel", "model"),
		Models:          dedupModels(models),
		ContextWindow:   num("contextWindow", "context_window"),
		MaxTokens:       num("maxTokens", "max_tokens"),
		TimeoutSeconds:  num("timeoutSeconds", "timeout_seconds"),
		ReasoningEffort: str("reasoningEffort", "reasoning_effort"),
		Temperature:     optFloat("temperature"),
		TopP:            optFloat("topP"),
		StrictTools:     optBool("strictTools"),
		WebSearch:       optBool("webSearch"),
		ReadURL:         optBool("readURL"),
		SafetyCheck:     str("safetyCheck", "safety_check"),
		AutoTitle:       optBool("autoTitle"),
		UserID:          str("userID", "userId", "user_id"),
	}
	return normalizeProviderEntry(name, pc), nil
}
