package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestLoadPriority(t *testing.T) {
	tmp := t.TempDir()
	home := filepath.Join(tmp, "home")
	cwd := filepath.Join(tmp, "repo")
	if err := os.MkdirAll(cwd, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(home, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("WORKORCH_HOME", home)
	t.Setenv("WORKORCH_API_KEY", "")
	t.Setenv("WORKORCH_BASE_URL", "")
	t.Setenv("WORKORCH_MODEL", "")
	t.Setenv("WORKORCH_PROVIDER", "")
	t.Setenv("OPENAI_API_KEY", "")
	t.Setenv("ANTHROPIC_API_KEY", "")
	t.Setenv("DEEPSEEK_API_KEY", "")
	t.Setenv("GEMINI_API_KEY", "")

	userTOML := `
defaultProvider = "anthropic"
defaultMode = "plan"
permissionMode = "read_only"
maxLoopCount = 25

[providers.anthropic]
type = "anthropic"
defaultModel = "claude-sonnet-4"
baseURL = "https://api.anthropic.com"
apiKey = "user-key"

[[mcpServers]]
name = "demo"
transport = "http"
url = "http://localhost:7777/mcp"
`
	if err := os.WriteFile(filepath.Join(home, "config.toml"), []byte(userTOML), 0o600); err != nil {
		t.Fatal(err)
	}

	cfg, err := Load(cwd, Overrides{})
	if err != nil {
		t.Fatalf("Load user config: %v", err)
	}
	if cfg.Provider.Name != "anthropic" || cfg.Provider.Model != "claude-sonnet-4" || cfg.Provider.APIKey != "user-key" {
		t.Fatalf("unexpected user provider: %+v", cfg.Provider)
	}
	if cfg.DefaultMode != "plan" || cfg.PermissionMode != "read_only" || cfg.MaxLoopCount != 25 {
		t.Fatalf("unexpected user settings: %+v", cfg)
	}
	if len(cfg.MCPServers) != 1 || cfg.MCPServers[0].Name != "demo" {
		t.Fatalf("expected mcp server demo, got %+v", cfg.MCPServers)
	}

	// Explicit --config overrides user config.
	explicitPath := filepath.Join(tmp, "custom.toml")
	explicitTOML := `
defaultProvider = "anthropic"

[providers.anthropic]
type = "anthropic"
defaultModel = "explicit-model"

[[mcpServers]]
name = "demo"
transport = "stdio"
command = "echo"
args = ["ok"]
`
	if err := os.WriteFile(explicitPath, []byte(explicitTOML), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err = Load(cwd, Overrides{ConfigPath: explicitPath})
	if err != nil {
		t.Fatalf("Load explicit config: %v", err)
	}
	if cfg.Provider.Model != "explicit-model" || cfg.MCPServers[0].Transport != "stdio" {
		t.Fatalf("expected explicit override, got model=%s mcp=%+v", cfg.Provider.Model, cfg.MCPServers)
	}

	// Env overrides config, CLI overrides env.
	t.Setenv("WORKORCH_MODEL", "env-model")
	cfg, err = Load(cwd, Overrides{ConfigPath: explicitPath})
	if err != nil {
		t.Fatalf("Load env config: %v", err)
	}
	if cfg.Provider.Model != "env-model" {
		t.Fatalf("expected env override, got %s", cfg.Provider.Model)
	}
	cfg, err = Load(cwd, Overrides{Model: "cli-model", PermissionMode: "full_auto"})
	if err != nil {
		t.Fatalf("Load CLI override: %v", err)
	}
	if cfg.Provider.Model != "cli-model" || cfg.PermissionMode != "full_auto" {
		t.Fatalf("expected CLI override, got model=%s perm=%s", cfg.Provider.Model, cfg.PermissionMode)
	}
}

func TestDiscoverRulesDeduplicatesSymlinkAndSkills(t *testing.T) {
	tmp := t.TempDir()
	home := filepath.Join(tmp, "home")
	t.Setenv("WORKORCH_HOME", home)
	t.Setenv("SKILL_HUB_HOME", filepath.Join(tmp, "skill-hub"))

	repo := filepath.Join(tmp, "repo")
	sub := filepath.Join(repo, "sub")
	if err := os.MkdirAll(filepath.Join(repo, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	agentsPath := filepath.Join(repo, "AGENTS.md")
	if err := os.WriteFile(agentsPath, []byte("Root rules"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(agentsPath, filepath.Join(repo, "CLAUDE.md")); err != nil {
		if runtime.GOOS == "windows" {
			t.Skipf("symlink creation requires elevated privilege on Windows: %v", err)
		}
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sub, "AGENTS.md"), []byte("Sub rules"), 0o644); err != nil {
		t.Fatal(err)
	}

	docs := DiscoverRules(sub)
	if len(docs) != 2 {
		t.Fatalf("expected 2 deduplicated rule docs, got %d: %+v", len(docs), docs)
	}
	if docs[0].Content != "Root rules" || docs[1].Content != "Sub rules" {
		t.Fatalf("unexpected rule order: %+v", docs)
	}

	skillDir := filepath.Join(sub, ".agents", "skills", "demo-skill")
	if err := os.MkdirAll(skillDir, 0o755); err != nil {
		t.Fatal(err)
	}
	skillContent := "---\nname: demo-skill\ndescription: A demo skill\n---\nBody\n"
	if err := os.WriteFile(filepath.Join(skillDir, "SKILL.md"), []byte(skillContent), 0o644); err != nil {
		t.Fatal(err)
	}
	skills := DiscoverSkills(sub)
	if len(skills) != 1 || skills[0].Name != "demo-skill" || skills[0].Description != "A demo skill" {
		t.Fatalf("unexpected skills: %+v", skills)
	}
}

func TestLoadV217EnvVarsAndPrecedence(t *testing.T) {
	tmp := t.TempDir()
	home := filepath.Join(tmp, "home")
	cwd := filepath.Join(tmp, "repo")
	dataDir := filepath.Join(tmp, "data")
	tmpDir := filepath.Join(tmp, "tmp")
	denied1 := filepath.Join(cwd, ".taskflow", "runtime")
	denied2 := filepath.Join(tmpDir, "runtime")
	for _, d := range []string{home, cwd, dataDir, tmpDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	t.Setenv("WORKORCH_HOME", home)
	// Set WORKORCH_API_KEY concurrently to verify later env vars are not skipped by early return.
	t.Setenv("WORKORCH_API_KEY", "secret-token")
	t.Setenv("WORKORCH_MODE", "plan")
	t.Setenv("WORKORCH_PERMISSION_MODE", "read_only")
	t.Setenv("WORKORCH_MAX_LOOPS", "120")
	t.Setenv("WORKORCH_ALLOWED_ROOTS", dataDir+string(os.PathListSeparator)+tmpDir+string(os.PathListSeparator)+dataDir)
	t.Setenv("WORKORCH_DENIED_PATHS", denied1+string(os.PathListSeparator)+denied2)
	t.Setenv("WORKORCH_DISABLE_GIT_CHECKPOINT", "1")
	t.Setenv("WORKORCH_MODELS", "gpt-4.1, o3, gpt-4.1, claude-sonnet-4")

	cfg, err := Load(cwd, Overrides{})
	if err != nil {
		t.Fatalf("Load failed: %v", err)
	}
	if cfg.DefaultMode != "plan" || cfg.PermissionMode != "read_only" || cfg.MaxLoopCount != 120 {
		t.Fatalf("unexpected mode/perm/loops: %+v", cfg)
	}
	if !cfg.DisableGitCheckpoint {
		t.Fatalf("expected DisableGitCheckpoint=true")
	}
	if len(cfg.AllowedRoots) != 2 || cfg.AllowedRoots[0] != dataDir || cfg.AllowedRoots[1] != tmpDir {
		t.Fatalf("unexpected AllowedRoots: %v", cfg.AllowedRoots)
	}
	if len(cfg.DeniedPaths) != 2 || cfg.DeniedPaths[0] != denied1 || cfg.DeniedPaths[1] != denied2 {
		t.Fatalf("unexpected DeniedPaths: %v", cfg.DeniedPaths)
	}
	wantModels := []string{"gpt-4.1", "o3", "claude-sonnet-4"}
	gotModels := cfg.Provider.ModelIDs()
	if len(gotModels) != len(wantModels) {
		t.Fatalf("expected Models=%v, got %v", wantModels, gotModels)
	}
	for i, w := range wantModels {
		if gotModels[i] != w {
			t.Fatalf("expected Models[%d]=%q, got %q", i, w, gotModels[i])
		}
	}
}

func TestLoadDeepSeekEnvVars(t *testing.T) {
	home := t.TempDir()
	cwd := t.TempDir()
	t.Setenv("WORKORCH_HOME", home)
	t.Setenv("WORKORCH_API_KEY", "ds-key")
	t.Setenv("WORKORCH_STRICT_TOOLS", "1")
	t.Setenv("WORKORCH_DEEPSEEK_WEB_SEARCH", "true")
	t.Setenv("WORKORCH_DEEPSEEK_READ_URL", "yes")
	t.Setenv("WORKORCH_DEEPSEEK_SAFETY_CHECK", "HIGH")
	t.Setenv("WORKORCH_DEEPSEEK_AUTO_TITLE", "1")
	t.Setenv("WORKORCH_USER_ID", "tenant_42")

	cfg, err := Load(cwd, Overrides{})
	if err != nil {
		t.Fatalf("Load failed: %v", err)
	}
	if !cfg.Provider.StrictTools || !cfg.Provider.WebSearch || !cfg.Provider.ReadURL || !cfg.Provider.AutoTitle {
		t.Fatalf("expected DeepSeek boolean flags enabled, got %+v", cfg.Provider)
	}
	if cfg.Provider.SafetyCheck != "high" || cfg.Provider.UserID != "tenant_42" {
		t.Fatalf("unexpected safetyCheck/userID: %+v", cfg.Provider)
	}
}

func TestMultiProviderConfigResolveEnvExpansionAndAtomicSave(t *testing.T) {
	home := t.TempDir()
	cwd := t.TempDir()
	t.Setenv("WORKORCH_HOME", home)
	t.Setenv("MY_DS_KEY", "sk-secret-ds-9999")
	t.Setenv("WORKORCH_API_KEY", "")
	t.Setenv("WORKORCH_PROVIDER", "")

	cfgPath := filepath.Join(home, "config.toml")
	raw := `
defaultProvider = "corp_ds"

[providers.corp_ds]
type = "deepseek"
baseURL = "https://ds.internal/v1"
apiKey = "${MY_DS_KEY}"
defaultModel = "deepseek-flash"
contextWindow = 128000
maxTokens = 32768
reasoningEffort = "medium"

[[providers.corp_ds.models]]
id = "deepseek-flash"

[[providers.corp_ds.models]]
id = "deepseek-v4-pro"
contextWindow = 256000
maxTokens = 65536
reasoningEffort = "max"

[providers.oai]
type = "openai-responses"
baseURL = "https://api.openai.com/v1"
apiKey = "sk-oai-1234567890"
defaultModel = "gpt-4.1"
`
	if err := os.WriteFile(cfgPath, []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}

	cfg, err := Load(cwd, Overrides{})
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Provider.Name != "corp_ds" || cfg.Provider.EffectiveType() != "deepseek" || cfg.Provider.APIKey != "sk-secret-ds-9999" {
		t.Fatalf("unexpected active provider: %+v", cfg.Provider)
	}
	// Stored provider keeps raw ${MY_DS_KEY} placeholder untouched.
	if cfg.Providers["corp_ds"].APIKey != "${MY_DS_KEY}" {
		t.Fatalf("expected raw env ref preserved in cfg.Providers, got %q", cfg.Providers["corp_ds"].APIKey)
	}
	if masked := cfg.Providers["corp_ds"].MaskedAPIKey(); !strings.Contains(masked, "${MY_DS_KEY} (set)") {
		t.Fatalf("unexpected masked key: %q", masked)
	}
	// Resolving model applies per-model contextWindow/maxTokens/reasoningEffort overrides.
	pro, matched := cfg.ResolveProvider("corp_ds", "deepseek-v4-pro")
	if !matched || pro.ContextWindow != 256000 || pro.MaxTokens != 65536 || pro.ReasoningEffort != "max" || pro.APIKey != "sk-secret-ds-9999" {
		t.Fatalf("unexpected resolved model overrides: matched=%v prov=%+v", matched, pro)
	}

	// WORKORCH_PROVIDERS_JSON injects extra providers in memory without modifying config.toml.
	t.Setenv("WORKORCH_PROVIDERS_JSON", `[{"name":"dyn_anth","type":"anthropic","baseURL":"https://anth.local","apiKey":"sk-dyn","defaultModel":"claude-4","models":["claude-4",{"id":"claude-opus","contextWindow":200000}]}]`)
	t.Setenv("WORKORCH_PROVIDER", "dyn_anth")
	cfgDyn, err := Load(cwd, Overrides{})
	if err != nil {
		t.Fatal(err)
	}
	if cfgDyn.Provider.Name != "dyn_anth" || cfgDyn.Provider.EffectiveType() != "anthropic" || cfgDyn.Provider.Model != "claude-4" {
		t.Fatalf("unexpected dynamic env provider: %+v", cfgDyn.Provider)
	}

	// LoadConfigFile + SaveConfigFile preserves ${MY_DS_KEY} and writes 0600 without [provider].
	editable, err := LoadConfigFile(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	editable.DefaultProvider = "oai"
	if err := SaveConfigFile(cfgPath, editable); err != nil {
		t.Fatal(err)
	}
	saved, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(saved), "${MY_DS_KEY}") || strings.Contains(string(saved), "sk-secret-ds-9999") {
		t.Fatalf("SaveConfigFile must keep ${MY_DS_KEY} and never leak expanded secret:\n%s", string(saved))
	}
	if strings.Contains(string(saved), "\n[provider]\n") {
		t.Fatalf("SaveConfigFile must not write runtime [provider] table:\n%s", string(saved))
	}
	if st, serr := os.Stat(cfgPath); serr != nil || (runtime.GOOS != "windows" && st.Mode().Perm() != 0o600) {
		t.Fatalf("expected 0600 config.toml, stat=%v err=%v", st, serr)
	}
}

func TestProviderCapabilities(t *testing.T) {
	t.Setenv("OPENAI_API_KEY", "")
	t.Setenv("ANTHROPIC_API_KEY", "")
	t.Setenv("GEMINI_API_KEY", "")
	t.Setenv("DEEPSEEK_API_KEY", "")

	// DeepSeek with extensions and direct API key.
	ds := ProviderConfig{
		Name:        "corp-ds",
		Type:        "deepseek",
		APIKey:      "sk-secret-value-1234",
		StrictTools: true,
		WebSearch:   true,
		ReadURL:     true,
		AutoTitle:   true,
		SafetyCheck: "high",
	}
	dsCaps := ds.Capabilities()
	if dsCaps.Protocol != "deepseek" || !dsCaps.Configured || !dsCaps.Streaming || !dsCaps.Tools || !dsCaps.ImageInput || !dsCaps.ThinkingStream || !dsCaps.PromptCache {
		t.Fatalf("unexpected deepseek base caps: %+v", dsCaps)
	}
	if !dsCaps.StrictTools || !dsCaps.WebSearch || !dsCaps.ReadURL || !dsCaps.AutoTitle || dsCaps.SafetyCheck != "high" {
		t.Fatalf("unexpected deepseek extension caps: %+v", dsCaps)
	}
	if len(dsCaps.ReasoningEffort) != 5 || dsCaps.ReasoningEffort[0] != "none" || dsCaps.ReasoningEffort[4] != "max" {
		t.Fatalf("unexpected deepseek effort levels: %+v", dsCaps.ReasoningEffort)
	}
	raw, err := json.Marshal(dsCaps)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "sk-secret-value-1234") || strings.Contains(string(raw), "apiKey") {
		t.Fatalf("capabilities JSON must never leak credentials: %s", string(raw))
	}

	// OpenAI & Responses.
	oai := ProviderConfig{Name: "openai", Type: "openai", StrictTools: true}
	oaiCaps := oai.Capabilities()
	if oaiCaps.Protocol != "openai" || oaiCaps.Configured || !oaiCaps.PromptCache || !oaiCaps.StrictTools || len(oaiCaps.ReasoningEffort) != 5 {
		t.Fatalf("unexpected openai caps: %+v", oaiCaps)
	}
	resp := ProviderConfig{Name: "resp", Type: "openai-responses"}
	respCaps := resp.Capabilities()
	if respCaps.Protocol != "openai-responses" || !respCaps.PromptCache || len(respCaps.ReasoningEffort) != 5 {
		t.Fatalf("unexpected openai-responses caps: %+v", respCaps)
	}

	// Vendor env var sets HasAPIKey / Configured.
	t.Setenv("ANTHROPIC_API_KEY", "sk-ant-env-test")
	anth := ProviderConfig{Name: "claude", Type: "anthropic"}
	anthCaps := anth.Capabilities()
	if anthCaps.Protocol != "anthropic" || !anthCaps.Configured || !anthCaps.PromptCache || len(anthCaps.ReasoningEffort) != 0 {
		t.Fatalf("unexpected anthropic caps: %+v", anthCaps)
	}

	// Gemini has no prompt cache flag and no adjustable reasoning effort.
	gem := ProviderConfig{Name: "gemini", Type: "gemini"}
	gemCaps := gem.Capabilities()
	if gemCaps.Protocol != "gemini" || gemCaps.Configured || gemCaps.PromptCache || len(gemCaps.ReasoningEffort) != 0 {
		t.Fatalf("unexpected gemini caps: %+v", gemCaps)
	}
}

func TestInvalidProvidersJSONAndModelSpecParsing(t *testing.T) {
	// Invalid WORKORCH_PROVIDERS_JSON must fail fast in Load instead of being silently ignored.
	t.Setenv("WORKORCH_PROVIDERS_JSON", "{not-valid-json")
	if _, err := Load(t.TempDir(), Overrides{}); err == nil || !strings.Contains(err.Error(), "WORKORCH_PROVIDERS_JSON") {
		t.Fatalf("expected Load to fail on invalid WORKORCH_PROVIDERS_JSON, got err=%v", err)
	}

	// ParseProviderSpecMap accepts int and snake_case fields inside models[] objects.
	pc, err := ParseProviderSpecMap(map[string]any{
		"name": "gw",
		"type": "openai",
		"models": []any{
			map[string]any{
				"id":               "deepseek-ai/DeepSeek-V3",
				"context_window":   128000,
				"max_tokens":       16384,
				"reasoning_effort": "high",
			},
		},
	}, "")
	if err != nil {
		t.Fatalf("ParseProviderSpecMap failed: %v", err)
	}
	mc, ok := pc.FindModel("deepseek-ai/DeepSeek-V3")
	if !ok || mc.ContextWindow != 128000 || mc.MaxTokens != 16384 || mc.ReasoningEffort != "high" {
		t.Fatalf("unexpected parsed model config: ok=%v mc=%+v", ok, mc)
	}
}

func TestCheckProviderReadinessAndCustomBaseURL(t *testing.T) {
	clearProviderEnvs := func(t *testing.T) {
		t.Helper()
		for _, k := range []string{
			"WORKORCH_HOME", "WORKORCH_API_KEY", "WORKORCH_PROVIDER", "WORKORCH_BASE_URL",
			"WORKORCH_MODEL", "WORKORCH_PROVIDERS_JSON",
			"OPENAI_API_KEY", "ANTHROPIC_API_KEY", "DEEPSEEK_API_KEY", "GEMINI_API_KEY",
			"TEST_CUSTOM_KEY",
		} {
			t.Setenv(k, "")
		}
		t.Setenv("WORKORCH_HOME", t.TempDir())
	}

	// 1. Fresh default (no config, no env) -> ReadinessNoConfig.
	clearProviderEnvs(t)
	cfg, err := Load(t.TempDir(), Overrides{})
	if err != nil {
		t.Fatal(err)
	}
	if rd := cfg.CheckProviderReadiness(); rd.Ready || rd.Reason != ReadinessNoConfig {
		t.Fatalf("expected no_config, got %+v", rd)
	}

	// 2. WORKORCH_API_KEY -> ready.
	clearProviderEnvs(t)
	t.Setenv("WORKORCH_API_KEY", "sk-env-ready")
	cfg, err = Load(t.TempDir(), Overrides{})
	if err != nil {
		t.Fatal(err)
	}
	if rd := cfg.CheckProviderReadiness(); !rd.Ready || rd.Reason != ReadinessReady {
		t.Fatalf("expected ready with WORKORCH_API_KEY, got %+v", rd)
	}

	// 3. Vendor env var -> ready.
	clearProviderEnvs(t)
	t.Setenv("DEEPSEEK_API_KEY", "sk-ds-ready")
	cfg, err = Load(t.TempDir(), Overrides{})
	if err != nil {
		t.Fatal(err)
	}
	if rd := cfg.CheckProviderReadiness(); !rd.Ready || rd.Reason != ReadinessReady {
		t.Fatalf("expected ready with DEEPSEEK_API_KEY, got %+v", rd)
	}

	// 4. Config file with literal API key -> ready.
	clearProviderEnvs(t)
	cfgPath := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(cfgPath, []byte(`
defaultProvider = "openai"
[providers.openai]
type = "openai"
baseURL = "https://api.openai.com/v1"
defaultModel = "gpt-4o"
apiKey = "sk-literal"
`), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err = Load(t.TempDir(), Overrides{ConfigPath: cfgPath})
	if err != nil {
		t.Fatal(err)
	}
	if rd := cfg.CheckProviderReadiness(); !rd.Ready {
		t.Fatalf("expected ready with literal apiKey, got %+v", rd)
	}

	// 5. ${ENV_VAR} unset -> ReadinessUnsetEnvVar, then set -> ready.
	clearProviderEnvs(t)
	if err := os.WriteFile(cfgPath, []byte(`
defaultProvider = "openai"
[providers.openai]
type = "openai"
baseURL = "https://api.openai.com/v1"
defaultModel = "gpt-4o"
apiKey = "${TEST_CUSTOM_KEY}"
`), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err = Load(t.TempDir(), Overrides{ConfigPath: cfgPath})
	if err != nil {
		t.Fatal(err)
	}
	if rd := cfg.CheckProviderReadiness(); rd.Ready || rd.Reason != ReadinessUnsetEnvVar || rd.EnvVar != "TEST_CUSTOM_KEY" {
		t.Fatalf("expected unset_env_var TEST_CUSTOM_KEY, got %+v", rd)
	}
	t.Setenv("TEST_CUSTOM_KEY", "sk-resolved")
	cfg, err = Load(t.TempDir(), Overrides{ConfigPath: cfgPath})
	if err != nil {
		t.Fatal(err)
	}
	if rd := cfg.CheckProviderReadiness(); !rd.Ready {
		t.Fatalf("expected ready once TEST_CUSTOM_KEY set, got %+v", rd)
	}

	// 6. Config file with default cloud URL and empty key -> ReadinessMissingAPIKey.
	clearProviderEnvs(t)
	if err := os.WriteFile(cfgPath, []byte(`
defaultProvider = "openai"
[providers.openai]
type = "openai"
baseURL = "https://api.openai.com/v1/"
defaultModel = "gpt-4o"
`), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err = Load(t.TempDir(), Overrides{ConfigPath: cfgPath})
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Provider.HasCustomBaseURL() {
		t.Fatalf("default URL with trailing slash must not count as custom")
	}
	if rd := cfg.CheckProviderReadiness(); rd.Ready || rd.Reason != ReadinessMissingAPIKey {
		t.Fatalf("expected missing_api_key, got %+v", rd)
	}

	// 7. Non-default baseURL in TOML without API key -> ready.
	clearProviderEnvs(t)
	if err := os.WriteFile(cfgPath, []byte(`
defaultProvider = "ollama"
[providers.ollama]
type = "openai"
baseURL = "http://localhost:11434/v1"
defaultModel = "qwen2.5-coder"
`), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err = Load(t.TempDir(), Overrides{ConfigPath: cfgPath})
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.Provider.HasCustomBaseURL() {
		t.Fatalf("expected HasCustomBaseURL=true for ollama endpoint")
	}
	if rd := cfg.CheckProviderReadiness(); !rd.Ready {
		t.Fatalf("expected ready for custom TOML baseURL without key, got %+v", rd)
	}

	// 8. WORKORCH_BASE_URL without API key -> ready.
	clearProviderEnvs(t)
	t.Setenv("WORKORCH_BASE_URL", "http://10.0.0.5:8000/v1")
	cfg, err = Load(t.TempDir(), Overrides{})
	if err != nil {
		t.Fatal(err)
	}
	if rd := cfg.CheckProviderReadiness(); !rd.Ready {
		t.Fatalf("expected ready for WORKORCH_BASE_URL without key, got %+v", rd)
	}

	// 9. --base-url override without API key -> ready.
	clearProviderEnvs(t)
	cfg, err = Load(t.TempDir(), Overrides{BaseURL: "https://gw.internal.example/v1"})
	if err != nil {
		t.Fatal(err)
	}
	if rd := cfg.CheckProviderReadiness(); !rd.Ready {
		t.Fatalf("expected ready for --base-url override without key, got %+v", rd)
	}
}

func TestZeroProviderConfigFilePreservesVendorAutoDetectAndReadiness(t *testing.T) {
	home := t.TempDir()
	clearEnvs := func(t *testing.T) {
		t.Helper()
		for _, k := range []string{
			"WORKORCH_API_KEY", "WORKORCH_PROVIDER", "WORKORCH_BASE_URL",
			"WORKORCH_MODEL", "WORKORCH_PROVIDERS_JSON", "WORKORCH_PERMISSION_MODE",
			"OPENAI_API_KEY", "ANTHROPIC_API_KEY", "DEEPSEEK_API_KEY", "GEMINI_API_KEY",
		} {
			t.Setenv(k, "")
		}
		t.Setenv("WORKORCH_HOME", home)
	}

	if err := os.WriteFile(filepath.Join(home, "config.toml"), []byte("permissionMode = \"full_auto\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	// 1. DEEPSEEK_API_KEY auto-detect still works when config.toml only sets global options.
	clearEnvs(t)
	t.Setenv("DEEPSEEK_API_KEY", "sk-ds-auto")
	cfg, err := Load(t.TempDir(), Overrides{})
	if err != nil {
		t.Fatal(err)
	}
	if cfg.PermissionMode != "full_auto" || cfg.Provider.Name != "deepseek" || cfg.Provider.Type != "deepseek" || cfg.Provider.APIKey != "sk-ds-auto" {
		t.Fatalf("unexpected auto-detected config: perm=%q prov=%+v", cfg.PermissionMode, cfg.Provider)
	}
	if rd := cfg.CheckProviderReadiness(); !rd.Ready || rd.Reason != ReadinessReady {
		t.Fatalf("expected ready with vendor env key, got %+v", rd)
	}

	// 2. Explicit WORKORCH_PROVIDER=openai must not be hijacked by DEEPSEEK_API_KEY.
	clearEnvs(t)
	t.Setenv("WORKORCH_PROVIDER", "openai")
	t.Setenv("DEEPSEEK_API_KEY", "sk-ds-auto")
	cfg, err = Load(t.TempDir(), Overrides{})
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Provider.Type != "openai" || cfg.Provider.APIKey != "" {
		t.Fatalf("expected WORKORCH_PROVIDER=openai preserved without hijack, got %+v", cfg.Provider)
	}

	// 3. With no API keys and no providers configured, readiness reports ReadinessNoConfig.
	clearEnvs(t)
	cfg, err = Load(t.TempDir(), Overrides{})
	if err != nil {
		t.Fatal(err)
	}
	if cfg.PermissionMode != "full_auto" {
		t.Fatalf("expected permissionMode=full_auto loaded, got %q", cfg.PermissionMode)
	}
	if rd := cfg.CheckProviderReadiness(); rd.Ready || rd.Reason != ReadinessNoConfig {
		t.Fatalf("expected no_config for providerless config.toml, got %+v", rd)
	}
}
