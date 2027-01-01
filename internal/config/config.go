package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/pelletier/go-toml/v2"
)

const (
	DefaultMaxLoopCount  = 40
	DefaultContextWindow = 128000
	DefaultMaxTokens     = 16384
	DefaultPermission    = "ask"
	DefaultMode          = "build"
	DefaultShellTimeout  = 120
	DefaultHTTPTimeout   = 180
)

// Config holds the single current runtime configuration for WorkOrch.
type Config struct {
	DefaultProvider      string                    `toml:"defaultProvider,omitempty" json:"defaultProvider,omitempty"`
	Providers            map[string]ProviderConfig `toml:"providers,omitempty" json:"providers,omitempty"`
	DefaultMode          string                    `toml:"defaultMode" json:"defaultMode"`       // "build" | "plan"
	PermissionMode       string                    `toml:"permissionMode" json:"permissionMode"` // "read_only" | "ask" | "full_auto"
	MaxLoopCount         int                       `toml:"maxLoopCount" json:"maxLoopCount"`
	SessionDir           string                    `toml:"sessionDir" json:"sessionDir"`
	AllowedRoots         []string                  `toml:"allowedRoots,omitempty" json:"allowedRoots,omitempty"`
	DeniedPaths          []string                  `toml:"deniedPaths,omitempty" json:"deniedPaths,omitempty"`
	DisableGitCheckpoint bool                      `toml:"disableGitCheckpoint,omitempty" json:"disableGitCheckpoint,omitempty"`
	MCPServers           []MCPServerConfig         `toml:"mcpServers" json:"mcpServers"`

	// Runtime-only resolved active provider snapshot (never persisted directly to TOML).
	Provider ProviderConfig `toml:"-" json:"provider"`
	// LoadedFrom records configuration files actually read (for diagnostics only).
	LoadedFrom []string `toml:"-" json:"loadedFrom,omitempty"`
	// ConfigFile records the default target file for interactive saves.
	ConfigFile string `toml:"-" json:"-"`
}

// ProviderConfig describes a named LLM provider endpoint and its models.
type ProviderConfig struct {
	Name            string        `toml:"-" json:"name"`
	Type            string        `toml:"type,omitempty" json:"type,omitempty"` // "openai" | "openai-responses" | "deepseek" | "ai-proxy" | "anthropic" | "gemini"
	BaseURL         string        `toml:"baseURL,omitempty" json:"baseURL,omitempty"`
	APIKey          string        `toml:"apiKey,omitempty" json:"-"` // literal or ${ENV_VAR}
	Model           string        `toml:"defaultModel,omitempty" json:"model,omitempty"`
	Models          []ModelConfig `toml:"models,omitempty" json:"models,omitempty"`
	ContextWindow   int           `toml:"contextWindow,omitempty" json:"contextWindow,omitempty"`
	MaxTokens       int           `toml:"maxTokens,omitempty" json:"maxTokens,omitempty"`
	TimeoutSeconds  int           `toml:"timeoutSeconds,omitempty" json:"timeoutSeconds,omitempty"`
	ReasoningEffort string        `toml:"reasoningEffort,omitempty" json:"reasoningEffort,omitempty"`
	Temperature     *float64      `toml:"temperature,omitempty" json:"temperature,omitempty"`
	TopP            *float64      `toml:"topP,omitempty" json:"topP,omitempty"`
	StrictTools     bool          `toml:"strictTools,omitempty" json:"strictTools,omitempty"`
	WebSearch       bool          `toml:"webSearch,omitempty" json:"webSearch,omitempty"`
	ReadURL         bool          `toml:"readURL,omitempty" json:"readURL,omitempty"`
	SafetyCheck     string        `toml:"safetyCheck,omitempty" json:"safetyCheck,omitempty"` // "" | "low" | "high"
	AutoTitle       bool          `toml:"autoTitle,omitempty" json:"autoTitle,omitempty"`
	UserID          string        `toml:"userID,omitempty" json:"userID,omitempty"`
}

// MCPServerConfig describes a statically configured MCP server.
type MCPServerConfig struct {
	Name      string            `toml:"name" json:"name"`
	Transport string            `toml:"transport" json:"transport"` // "stdio" | "http" | "sse"
	Command   string            `toml:"command,omitempty" json:"command,omitempty"`
	Args      []string          `toml:"args,omitempty" json:"args,omitempty"`
	Env       map[string]string `toml:"env,omitempty" json:"env,omitempty"`
	URL       string            `toml:"url,omitempty" json:"url,omitempty"`
	Headers   map[string]string `toml:"headers,omitempty" json:"headers,omitempty"`
}

// Overrides carries explicit CLI flag overrides applied with highest priority.
type Overrides struct {
	ConfigPath           string
	Provider             string
	BaseURL              string
	APIKey               string
	Model                string
	PermissionMode       string
	Mode                 string
	MaxLoopCount         int
	DisableGitCheckpoint bool
}

// DefaultHomeDir returns ~/.workorch (or empty string if home cannot be determined).
func DefaultHomeDir() string {
	if v := strings.TrimSpace(os.Getenv("WORKORCH_HOME")); v != "" {
		return v
	}
	home, err := os.UserHomeDir()
	if err != nil || strings.TrimSpace(home) == "" {
		return ""
	}
	return filepath.Join(home, ".workorch")
}

// Default returns baseline defaults without reading files or environment.
func Default() Config {
	sessionDir := ""
	if home := DefaultHomeDir(); home != "" {
		sessionDir = filepath.Join(home, "sessions")
	}
	return Config{
		Provider: ProviderConfig{
			Name:           "openai",
			Type:           "openai",
			BaseURL:        "https://api.openai.com/v1",
			Model:          "gpt-4o",
			ContextWindow:  DefaultContextWindow,
			MaxTokens:      DefaultMaxTokens,
			TimeoutSeconds: DefaultHTTPTimeout,
		},
		DefaultMode:    DefaultMode,
		PermissionMode: DefaultPermission,
		MaxLoopCount:   DefaultMaxLoopCount,
		SessionDir:     sessionDir,
	}
}

// Load resolves configuration with precedence:
// CLI Overrides > Env vars > explicit --config > ~/.workorch/config.toml > defaults.
func Load(_ string, ov Overrides) (Config, error) {
	cfg := Default()
	cfg.ConfigFile = DefaultConfigPath(ov.ConfigPath)

	// 1. User config: ~/.workorch/config.toml.
	if home := DefaultHomeDir(); home != "" {
		userCfg := filepath.Join(home, "config.toml")
		ok, err := applyConfigTOML(userCfg, &cfg)
		if err != nil {
			return Config{}, fmt.Errorf("load config %s: %w", userCfg, err)
		}
		if ok {
			cfg.LoadedFrom = append(cfg.LoadedFrom, userCfg)
		}
	}

	// 2. Explicit --config path.
	if p := strings.TrimSpace(ov.ConfigPath); p != "" {
		ok, err := applyConfigTOML(p, &cfg)
		if err != nil {
			return Config{}, fmt.Errorf("load config %s: %w", p, err)
		}
		if !ok {
			return Config{}, fmt.Errorf("config file not found: %s", p)
		}
		cfg.LoadedFrom = append(cfg.LoadedFrom, p)
	}

	// 3. Environment variables (incl. WORKORCH_PROVIDERS_JSON).
	if err := applyEnv(&cfg); err != nil {
		return Config{}, err
	}

	// 4. CLI overrides.
	applyOverrides(&cfg, ov)

	cfg.normalize()
	return cfg, nil
}

func (c *Config) normalize() {
	if len(c.Providers) > 0 {
		norm := make(map[string]ProviderConfig, len(c.Providers))
		for k, p := range c.Providers {
			alias := strings.TrimSpace(k)
			if alias == "" {
				continue
			}
			// Keep raw ${ENV_VAR} in c.Providers untouched for safe display and saving.
			norm[alias] = normalizeProviderEntry(alias, p)
		}
		c.Providers = norm
	}
	if strings.TrimSpace(c.DefaultProvider) == "" && len(c.Providers) > 0 {
		c.DefaultProvider = c.ProviderNames()[0]
	}

	// Normalize the active runtime provider snapshot and expand ${ENV_VAR} secrets.
	activeAlias := strings.TrimSpace(c.Provider.Name)
	if activeAlias == "" {
		activeAlias = strings.TrimSpace(c.DefaultProvider)
	}
	c.Provider = normalizeProviderEntry(activeAlias, c.Provider)
	c.Provider = c.Provider.ApplyModel(c.Provider.Model)
	c.Provider.APIKey = c.Provider.ExpandedAPIKey()

	if c.MaxLoopCount <= 0 {
		c.MaxLoopCount = DefaultMaxLoopCount
	}
	switch strings.ToLower(strings.TrimSpace(c.DefaultMode)) {
	case "plan":
		c.DefaultMode = "plan"
	default:
		c.DefaultMode = "build"
	}
	switch strings.ToLower(strings.TrimSpace(c.PermissionMode)) {
	case "read_only", "read-only":
		c.PermissionMode = "read_only"
	case "full_auto", "full-auto", "auto":
		c.PermissionMode = "full_auto"
	default:
		c.PermissionMode = "ask"
	}
	c.AllowedRoots = dedupStrings(c.AllowedRoots)
	c.DeniedPaths = dedupStrings(c.DeniedPaths)
}

func normalizeProviderName(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "openai-responses", "responses":
		return "openai-responses"
	case "deepseek":
		return "deepseek"
	case "ai-proxy", "aiproxy":
		return "ai-proxy"
	case "anthropic", "claude":
		return "anthropic"
	case "gemini", "google":
		return "gemini"
	case "openai", "openai-chat", "chat", "":
		return "openai"
	default:
		return strings.ToLower(strings.TrimSpace(raw))
	}
}

func applyConfigTOML(path string, cfg *Config) (bool, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return false, nil
		}
		return false, err
	}
	var parsed Config
	if err := toml.Unmarshal(data, &parsed); err != nil {
		return false, err
	}
	if strings.TrimSpace(parsed.DefaultProvider) != "" {
		cfg.DefaultProvider = strings.TrimSpace(parsed.DefaultProvider)
	}
	if len(parsed.Providers) > 0 {
		if cfg.Providers == nil {
			cfg.Providers = make(map[string]ProviderConfig, len(parsed.Providers))
		}
		for k, p := range parsed.Providers {
			alias := strings.TrimSpace(k)
			if alias == "" {
				continue
			}
			cfg.Providers[alias] = normalizeProviderEntry(alias, p)
		}
	}
	if parsed.DefaultMode != "" {
		cfg.DefaultMode = parsed.DefaultMode
	}
	if parsed.PermissionMode != "" {
		cfg.PermissionMode = parsed.PermissionMode
	}
	if parsed.MaxLoopCount > 0 {
		cfg.MaxLoopCount = parsed.MaxLoopCount
	}
	if parsed.SessionDir != "" {
		cfg.SessionDir = parsed.SessionDir
	}
	if len(parsed.AllowedRoots) > 0 {
		cfg.AllowedRoots = mergeStrings(cfg.AllowedRoots, parsed.AllowedRoots)
	}
	if len(parsed.DeniedPaths) > 0 {
		cfg.DeniedPaths = mergeStrings(cfg.DeniedPaths, parsed.DeniedPaths)
	}
	if parsed.DisableGitCheckpoint {
		cfg.DisableGitCheckpoint = true
	}
	if len(parsed.MCPServers) > 0 {
		cfg.MCPServers = mergeMCPServers(cfg.MCPServers, parsed.MCPServers)
	}
	return true, nil
}

func applyEnv(cfg *Config) error {
	// 1. Optional runtime-only multi-provider injection via WORKORCH_PROVIDERS_JSON.
	if raw := strings.TrimSpace(os.Getenv("WORKORCH_PROVIDERS_JSON")); raw != "" {
		list, err := ParseProviderSpecsJSON([]byte(raw))
		if err != nil {
			return fmt.Errorf("parse WORKORCH_PROVIDERS_JSON: %w", err)
		}
		if len(list) > 0 {
			if cfg.Providers == nil {
				cfg.Providers = make(map[string]ProviderConfig, len(list))
			}
			for _, pc := range list {
				cfg.Providers[pc.Name] = pc
			}
		}
	}

	// 2. Select initial active provider from configured Providers (if any).
	if len(cfg.Providers) > 0 {
		activeName := strings.TrimSpace(cfg.DefaultProvider)
		if activeName == "" {
			activeName = cfg.ProviderNames()[0]
		}
		if resolved, ok := cfg.ResolveProvider(activeName, ""); ok {
			cfg.Provider = resolved
		}
	}

	// 3. Apply WORKORCH_PROVIDER (matches alias in cfg.Providers first, else wire protocol).
	if v := strings.TrimSpace(os.Getenv("WORKORCH_PROVIDER")); v != "" {
		if resolved, ok := cfg.ResolveProvider(v, ""); ok {
			cfg.Provider = resolved
		} else {
			proto := normalizeProviderName(v)
			cfg.Provider.Name = v
			cfg.Provider.Type = proto
			if os.Getenv("WORKORCH_BASE_URL") == "" {
				cfg.Provider.BaseURL = DefaultBaseURLForType(proto)
			}
		}
	}

	// 4. Apply runtime-level settings (all before WORKORCH_API_KEY early return).
	if v := strings.TrimSpace(os.Getenv("WORKORCH_BASE_URL")); v != "" {
		cfg.Provider.BaseURL = v
	}
	if v := strings.TrimSpace(os.Getenv("WORKORCH_MODEL")); v != "" {
		cfg.Provider.Model = v
	}
	if v := strings.TrimSpace(os.Getenv("WORKORCH_MODELS")); v != "" {
		cfg.Provider.Models = mergeModelIDs(cfg.Provider.Models, strings.Split(v, ","))
	}
	if v := strings.TrimSpace(os.Getenv("WORKORCH_CONTEXT_WINDOW")); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			cfg.Provider.ContextWindow = n
		}
	}
	if v := strings.TrimSpace(os.Getenv("WORKORCH_MAX_TOKENS")); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			cfg.Provider.MaxTokens = n
		}
	}
	if v := strings.TrimSpace(os.Getenv("WORKORCH_SESSION_DIR")); v != "" {
		cfg.SessionDir = v
	}
	if v := strings.TrimSpace(os.Getenv("WORKORCH_MODE")); v != "" {
		cfg.DefaultMode = v
	}
	if v := strings.TrimSpace(os.Getenv("WORKORCH_PERMISSION_MODE")); v != "" {
		cfg.PermissionMode = v
	}
	if v := strings.TrimSpace(os.Getenv("WORKORCH_MAX_LOOPS")); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			cfg.MaxLoopCount = n
		}
	}
	if v := strings.TrimSpace(os.Getenv("WORKORCH_ALLOWED_ROOTS")); v != "" {
		cfg.AllowedRoots = dedupStrings(filepath.SplitList(v))
	}
	if v := strings.TrimSpace(os.Getenv("WORKORCH_DENIED_PATHS")); v != "" {
		cfg.DeniedPaths = mergeStrings(cfg.DeniedPaths, filepath.SplitList(v))
	}
	if v, ok := parseEnvBool(os.Getenv("WORKORCH_DISABLE_GIT_CHECKPOINT")); ok {
		cfg.DisableGitCheckpoint = v
	}
	if v := strings.TrimSpace(os.Getenv("WORKORCH_REASONING_EFFORT")); v != "" {
		cfg.Provider.ReasoningEffort = v
	}
	if v, ok := parseEnvBool(os.Getenv("WORKORCH_STRICT_TOOLS")); ok {
		cfg.Provider.StrictTools = v
	}
	if v, ok := parseEnvBool(os.Getenv("WORKORCH_DEEPSEEK_WEB_SEARCH")); ok {
		cfg.Provider.WebSearch = v
	}
	if v, ok := parseEnvBool(os.Getenv("WORKORCH_DEEPSEEK_READ_URL")); ok {
		cfg.Provider.ReadURL = v
	}
	if v := strings.TrimSpace(os.Getenv("WORKORCH_DEEPSEEK_SAFETY_CHECK")); v != "" {
		cfg.Provider.SafetyCheck = v
	}
	if v, ok := parseEnvBool(os.Getenv("WORKORCH_DEEPSEEK_AUTO_TITLE")); ok {
		cfg.Provider.AutoTitle = v
	}
	if v := strings.TrimSpace(os.Getenv("WORKORCH_USER_ID")); v != "" {
		cfg.Provider.UserID = v
	}

	if v := strings.TrimSpace(os.Getenv("WORKORCH_API_KEY")); v != "" {
		cfg.Provider.APIKey = v
		return nil
	}
	if cfg.Provider.APIKey == "" {
		if envName := vendorAPIKeyEnv(cfg.Provider.EffectiveType()); envName != "" {
			if v := strings.TrimSpace(os.Getenv(envName)); v != "" {
				cfg.Provider.APIKey = v
			}
		}
	}
	if cfg.Provider.APIKey == "" && len(cfg.Providers) == 0 && strings.TrimSpace(cfg.DefaultProvider) == "" && strings.TrimSpace(os.Getenv("WORKORCH_PROVIDER")) == "" {
		for _, env := range []struct {
			key      string
			provider string
			baseURL  string
		}{
			{"OPENAI_API_KEY", "openai", "https://api.openai.com/v1"},
			{"ANTHROPIC_API_KEY", "anthropic", "https://api.anthropic.com"},
			{"DEEPSEEK_API_KEY", "deepseek", "https://api.deepseek.com/v1"},
			{"GEMINI_API_KEY", "gemini", "https://generativelanguage.googleapis.com"},
		} {
			if v := strings.TrimSpace(os.Getenv(env.key)); v != "" {
				cfg.Provider.APIKey = v
				if os.Getenv("WORKORCH_PROVIDER") == "" {
					cfg.Provider.Name = env.provider
					cfg.Provider.Type = env.provider
					if os.Getenv("WORKORCH_BASE_URL") == "" {
						cfg.Provider.BaseURL = env.baseURL
					}
				}
				break
			}
		}
	}
	return nil
}

func applyOverrides(cfg *Config, ov Overrides) {
	if v := strings.TrimSpace(ov.Provider); v != "" {
		if resolved, ok := cfg.ResolveProvider(v, ""); ok {
			cfg.Provider = resolved
		} else {
			proto := normalizeProviderName(v)
			cfg.Provider.Name = v
			cfg.Provider.Type = proto
			if strings.TrimSpace(ov.BaseURL) == "" {
				cfg.Provider.BaseURL = DefaultBaseURLForType(proto)
			}
		}
	}
	if v := strings.TrimSpace(ov.BaseURL); v != "" {
		cfg.Provider.BaseURL = v
	}
	if v := strings.TrimSpace(ov.APIKey); v != "" {
		cfg.Provider.APIKey = v
	}
	if v := strings.TrimSpace(ov.Model); v != "" {
		cfg.Provider.Model = v
	}
	if v := strings.TrimSpace(ov.PermissionMode); v != "" {
		cfg.PermissionMode = v
	}
	if v := strings.TrimSpace(ov.Mode); v != "" {
		cfg.DefaultMode = v
	}
	if ov.MaxLoopCount > 0 {
		cfg.MaxLoopCount = ov.MaxLoopCount
	}
	if ov.DisableGitCheckpoint {
		cfg.DisableGitCheckpoint = true
	}
}

func parseEnvBool(raw string) (bool, bool) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "1", "true", "yes":
		return true, true
	case "0", "false", "no":
		return false, true
	default:
		return false, false
	}
}

func dedupStrings(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	out := make([]string, 0, len(in))
	seen := make(map[string]struct{}, len(in))
	for _, s := range in {
		s = strings.TrimSpace(s)
		if s == "" {
			continue
		}
		if _, ok := seen[s]; ok {
			continue
		}
		seen[s] = struct{}{}
		out = append(out, s)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func mergeStrings(base, extra []string) []string {
	if len(base) == 0 {
		return dedupStrings(extra)
	}
	if len(extra) == 0 {
		return dedupStrings(base)
	}
	combined := make([]string, 0, len(base)+len(extra))
	combined = append(combined, base...)
	combined = append(combined, extra...)
	return dedupStrings(combined)
}

func mergeMCPServers(base, extra []MCPServerConfig) []MCPServerConfig {
	out := make([]MCPServerConfig, 0, len(base)+len(extra))
	idx := make(map[string]int, len(base)+len(extra))
	for _, s := range base {
		if s.Name == "" {
			continue
		}
		idx[s.Name] = len(out)
		out = append(out, s)
	}
	for _, s := range extra {
		if s.Name == "" {
			continue
		}
		if i, exists := idx[s.Name]; exists {
			out[i] = s
		} else {
			idx[s.Name] = len(out)
			out = append(out, s)
		}
	}
	return out
}
