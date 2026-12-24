package config

import (
	"os"
	"path/filepath"
	"runtime"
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
defaultMode = "plan"
permissionMode = "read_only"
maxLoopCount = 25

[provider]
name = "anthropic"
model = "claude-sonnet-4"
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
[provider]
model = "explicit-model"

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
	if len(cfg.Provider.Models) != len(wantModels) {
		t.Fatalf("expected Models=%v, got %v", wantModels, cfg.Provider.Models)
	}
	for i, w := range wantModels {
		if cfg.Provider.Models[i] != w {
			t.Fatalf("expected Models[%d]=%q, got %q", i, w, cfg.Provider.Models[i])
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
