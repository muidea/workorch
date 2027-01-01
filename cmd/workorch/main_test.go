package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/muidea/workorch/internal/config"
	"github.com/muidea/workorch/internal/mcpclient"
	"github.com/muidea/workorch/internal/session"
	"github.com/muidea/workorch/internal/tools"
)

func TestHeadlessPromptAndResume(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"hello from mock\"},\"finish_reason\":\"stop\"}]}\n\n")
		fmt.Fprint(w, "data: {\"choices\":[],\"usage\":{\"prompt_tokens\":100,\"completion_tokens\":5,\"prompt_tokens_details\":{\"cached_tokens\":50}}}\n\n")
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer srv.Close()

	ws := t.TempDir()
	sessDir := t.TempDir()
	cfg := config.Default()
	cfg.Provider.Name = "openai"
	cfg.Provider.BaseURL = srv.URL
	cfg.Provider.APIKey = "test-key"
	cfg.Provider.Model = "mock"
	cfg.SessionDir = sessDir
	cfg.PermissionMode = "read_only"

	var stdout, stderr bytes.Buffer
	if err := runHeadless(context.Background(), ws, cfg, "say hi", "", &stdout, &stderr, nil); err != nil {
		t.Fatalf("runHeadless failed: %v (stderr=%s)", err, stderr.String())
	}
	if !strings.Contains(stdout.String(), "hello from mock") {
		t.Fatalf("unexpected stdout: %q", stdout.String())
	}

	// Resume latest session.
	stdout.Reset()
	stderr.Reset()
	if err := runHeadless(context.Background(), ws, cfg, "follow up", "latest", &stdout, &stderr, nil); err != nil {
		t.Fatalf("runHeadless resume failed: %v (stderr=%s)", err, stderr.String())
	}
	if !strings.Contains(stdout.String(), "hello from mock") {
		t.Fatalf("unexpected resume stdout: %q", stdout.String())
	}
}

func TestACPSmokeViaRunACP(t *testing.T) {
	cfg := config.Default()
	cfg.SessionDir = t.TempDir()
	in := strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":1}}` + "\n")
	var out bytes.Buffer
	if err := runACP(context.Background(), cfg, in, &out, io.Discard, nil); err != nil {
		t.Fatalf("runACP failed: %v", err)
	}
	var resp struct {
		Result struct {
			ProtocolVersion   int   `json:"protocolVersion"`
			AuthMethods       []any `json:"authMethods"`
			AgentCapabilities struct {
				LoadSession         bool `json:"loadSession"`
				SessionCapabilities struct {
					List   *struct{} `json:"list"`
					Resume *struct{} `json:"resume"`
					Close  *struct{} `json:"close"`
				} `json:"sessionCapabilities"`
			} `json:"agentCapabilities"`
		} `json:"result"`
	}
	if err := json.Unmarshal(bytes.TrimSpace(out.Bytes()), &resp); err != nil {
		t.Fatalf("invalid JSON-RPC stdout: %q (%v)", out.String(), err)
	}
	if resp.Result.ProtocolVersion != 1 || !resp.Result.AgentCapabilities.LoadSession {
		t.Fatalf("unexpected initialize result: %+v", resp.Result)
	}
	if resp.Result.AuthMethods == nil || resp.Result.AgentCapabilities.SessionCapabilities.List == nil ||
		resp.Result.AgentCapabilities.SessionCapabilities.Resume == nil ||
		resp.Result.AgentCapabilities.SessionCapabilities.Close == nil {
		t.Fatalf("expected authMethods=[] and sessionCapabilities objects, got %s", out.String())
	}
}

func TestHeadlessFullAutoStillBlocksOutOfWorkspace(t *testing.T) {
	ws := t.TempDir()
	outside := filepath.Join(t.TempDir(), "escape.txt")
	var step atomic.Int32
	var toolResult string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "text/event-stream")
		if step.Add(1) == 1 {
			argsJSON, _ := json.Marshal(fmt.Sprintf(`{"path":%q,"content":"nope"}`, outside))
			fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"tool_calls\":[{\"index\":0,\"id\":\"c1\",\"function\":{\"name\":\"write_file\",\"arguments\":%s}}]},\"finish_reason\":\"tool_calls\"}]}\n\n", string(argsJSON))
			fmt.Fprint(w, "data: [DONE]\n\n")
			return
		}
		toolResult = string(body)
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"blocked as expected\"},\"finish_reason\":\"stop\"}]}\n\n")
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer srv.Close()

	cfg := config.Default()
	cfg.Provider.Name = "openai"
	cfg.Provider.BaseURL = srv.URL
	cfg.Provider.APIKey = "test-key"
	cfg.Provider.Model = "mock"
	cfg.SessionDir = t.TempDir()
	cfg.PermissionMode = "full_auto"

	var stdout, stderr bytes.Buffer
	if err := runHeadless(context.Background(), ws, cfg, "write outside", "", &stdout, &stderr, nil); err != nil {
		t.Fatalf("runHeadless failed: %v", err)
	}
	if _, err := os.Stat(outside); !os.IsNotExist(err) {
		t.Fatalf("expected out-of-workspace file NOT created under headless full_auto")
	}
	if !strings.Contains(toolResult, "permission denied") {
		t.Fatalf("expected permission denied fed back to model, got %s", toolResult)
	}
}

func TestDoctorCommandRedactsAPIKeyAndChecksEnv(t *testing.T) {
	ws := t.TempDir()
	cfgFile := filepath.Join(t.TempDir(), "config.toml")
	secret := "sk-secret-doctor-test-999"
	body := fmt.Sprintf("sessionDir = %q\ndefaultProvider = \"openai\"\n\n[providers.openai]\ntype = \"openai\"\ndefaultModel = \"gpt-4o\"\nbaseURL = \"https://api.openai.com/v1\"\napiKey = %q\n", t.TempDir(), secret)
	if err := os.WriteFile(cfgFile, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}

	for _, k := range []string{"HTTP_PROXY", "http_proxy", "HTTPS_PROXY", "https_proxy", "ALL_PROXY", "all_proxy", "NO_PROXY", "no_proxy"} {
		t.Setenv(k, "")
	}
	t.Setenv("HTTPS_PROXY", "http://alice:proxysecret-999@proxy.corp:8080")

	root := newRootCmd()
	var out bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&out)
	root.SetArgs([]string{"doctor", "--cwd", ws, "--config", cfgFile})
	if err := root.Execute(); err != nil {
		t.Fatalf("doctor command failed: %v\noutput:\n%s", err, out.String())
	}
	txt := out.String()
	if strings.Contains(txt, secret) || strings.Contains(txt, "proxysecret-999") {
		t.Fatalf("doctor output MUST redact API key and proxy password, got:\n%s", txt)
	}
	for _, want := range []string{"config:", "provider:", "providers:", "apiKey=sk-...-999", "proxy:", "proxy.corp:8080", "workspace:", "rules:", "skills:", "sessions:", "mcp:", "clipboard:"} {
		if !strings.Contains(txt, want) {
			t.Fatalf("expected doctor output to contain %q, got:\n%s", want, txt)
		}
	}
}

func TestSessionsListAndDeleteSubcommands(t *testing.T) {
	ws := t.TempDir()
	sessDir := t.TempDir()
	cfgFile := filepath.Join(t.TempDir(), "config.toml")
	body := fmt.Sprintf("sessionDir = %q\ndefaultProvider = \"openai\"\n\n[providers.openai]\ntype = \"openai\"\ndefaultModel = \"gpt-4o\"\n", sessDir)
	if err := os.WriteFile(cfgFile, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	store := session.NewStore(sessDir)
	s1, err := store.Create(session.MetaPayload{CWD: ws, Model: "gpt-4o", Mode: "build"})
	if err != nil {
		t.Fatal(err)
	}
	_ = s1.Close()

	runCLI := func(args ...string) string {
		root := newRootCmd()
		var out bytes.Buffer
		root.SetOut(&out)
		root.SetErr(&out)
		root.SetArgs(args)
		if err := root.Execute(); err != nil {
			t.Fatalf("cli %v failed: %v\n%s", args, err, out.String())
		}
		return out.String()
	}

	if got := runCLI("sessions", "--cwd", ws, "--config", cfgFile); !strings.Contains(got, s1.ID) {
		t.Fatalf("expected session ID in `sessions` output, got:\n%s", got)
	}
	if got := runCLI("sessions", "list", "--cwd", ws, "--config", cfgFile); !strings.Contains(got, s1.ID) {
		t.Fatalf("expected session ID in `sessions list` output, got:\n%s", got)
	}
	if got := runCLI("sessions", "delete", s1.ID, "--cwd", ws, "--config", cfgFile); !strings.Contains(got, "Deleted session") {
		t.Fatalf("expected delete confirmation, got:\n%s", got)
	}
	if got := runCLI("sessions", "--cwd", ws, "--config", cfgFile); !strings.Contains(got, "No saved sessions") {
		t.Fatalf("expected empty list after delete, got:\n%s", got)
	}
}

func TestWireRuntimeStartupWithoutTurnCreatesNoSessionFile(t *testing.T) {
	ws := t.TempDir()
	sessDir := t.TempDir()
	cfg := config.Default()
	cfg.SessionDir = sessDir

	rt, err := wireRuntime(context.Background(), ws, cfg, "", nil, nil, nil, io.Discard)
	if err != nil {
		t.Fatalf("wireRuntime failed: %v", err)
	}
	if rt.engine.SessionPersisted() {
		t.Fatal("expected lazy unpersisted session on startup")
	}
	rt.Close()

	list, err := rt.store.List(ws)
	if err != nil || len(list) != 0 {
		t.Fatalf("expected 0 sessions on disk after idle startup+exit, got len=%d err=%v", len(list), err)
	}
	matches, _ := filepath.Glob(filepath.Join(sessDir, "*", "*.jsonl"))
	if len(matches) != 0 {
		t.Fatalf("expected zero .jsonl files after idle startup, found %v", matches)
	}
}

func TestHeadlessReadinessGateAndDoctorHints(t *testing.T) {
	for _, k := range []string{
		"WORKORCH_HOME", "WORKORCH_API_KEY", "WORKORCH_PROVIDER", "WORKORCH_BASE_URL",
		"WORKORCH_MODEL", "WORKORCH_PROVIDERS_JSON",
		"OPENAI_API_KEY", "ANTHROPIC_API_KEY", "DEEPSEEK_API_KEY", "GEMINI_API_KEY",
	} {
		t.Setenv(k, "")
	}
	t.Setenv("WORKORCH_HOME", t.TempDir())

	// 1. Unconfigured headless fails fast with setup hint.
	cfg := config.Default()
	cfg.SessionDir = t.TempDir()
	var stdout, stderr bytes.Buffer
	err := runHeadless(context.Background(), t.TempDir(), cfg, "hi", "", &stdout, &stderr, nil)
	if err == nil || !strings.Contains(err.Error(), "workorch setup") {
		t.Fatalf("expected fast-fail with setup hint, got err=%v", err)
	}

	// 2. Custom non-default baseURL without API key proceeds in headless mode.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"local ok\"},\"finish_reason\":\"stop\"}]}\n\n")
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer srv.Close()
	cfg.Provider.BaseURL = srv.URL
	cfg.Provider.APIKey = ""
	cfg.PermissionMode = "read_only"
	stdout.Reset()
	stderr.Reset()
	if err := runHeadless(context.Background(), t.TempDir(), cfg, "hi", "", &stdout, &stderr, nil); err != nil {
		t.Fatalf("expected custom keyless baseURL to succeed, got %v", err)
	}
	if !strings.Contains(stdout.String(), "local ok") {
		t.Fatalf("unexpected stdout: %q", stdout.String())
	}

	// 3. Doctor shows [WARN] + workorch setup when unconfigured, and [OK] for custom keyless baseURL.
	root := newRootCmd()
	var docOut bytes.Buffer
	root.SetOut(&docOut)
	root.SetErr(&docOut)
	root.SetArgs([]string{"doctor", "--cwd", t.TempDir()})
	if err := root.Execute(); err != nil {
		t.Fatalf("doctor unconfigured failed: %v", err)
	}
	if !strings.Contains(docOut.String(), "[WARN] provider:") || !strings.Contains(docOut.String(), "workorch setup") {
		t.Fatalf("expected WARN + setup hint in doctor output, got:\n%s", docOut.String())
	}

	cfgFile := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(cfgFile, []byte(fmt.Sprintf(`
sessionDir = %q
defaultProvider = "ollama"
[providers.ollama]
type = "openai"
baseURL = "http://localhost:11434/v1"
defaultModel = "qwen2.5-coder"
`, t.TempDir())), 0o600); err != nil {
		t.Fatal(err)
	}
	root = newRootCmd()
	docOut.Reset()
	root.SetOut(&docOut)
	root.SetErr(&docOut)
	root.SetArgs([]string{"doctor", "--cwd", t.TempDir(), "--config", cfgFile})
	if err := root.Execute(); err != nil {
		t.Fatalf("doctor custom endpoint failed: %v", err)
	}
	if !strings.Contains(docOut.String(), "[OK]   provider:") || !strings.Contains(docOut.String(), "(custom endpoint)") {
		t.Fatalf("expected OK + (custom endpoint) in doctor output, got:\n%s", docOut.String())
	}

	// 4. `workorch setup` rejects non-TTY stdin/stdout with actionable guidance.
	root = newRootCmd()
	var setupOut bytes.Buffer
	root.SetOut(&setupOut)
	root.SetErr(&setupOut)
	root.SetArgs([]string{"setup", "--config", cfgFile})
	if err := root.Execute(); err == nil || !strings.Contains(err.Error(), "requires a TTY") {
		t.Fatalf("expected non-TTY error from `workorch setup`, got err=%v out=%q", err, setupOut.String())
	}
}

func TestSkillsCLISubcommandsAndHeadlessGlobalSkillRead(t *testing.T) {
	tmp := t.TempDir()
	ws := filepath.Join(tmp, "ws")
	wHome := filepath.Join(tmp, "w-home")
	shHome := filepath.Join(tmp, "sh-home")
	if err := os.MkdirAll(ws, 0o755); err != nil {
		t.Fatal(err)
	}
	globalDir := filepath.Join(shHome, "global", "skills", "g-skill")
	if err := os.MkdirAll(globalDir, 0o755); err != nil {
		t.Fatal(err)
	}
	globalSkillPath := filepath.Join(globalDir, "SKILL.md")
	if err := os.WriteFile(globalSkillPath, []byte("---\nname: g-skill\ndescription: Global CLI test skill\nmetadata:\n  version: \"1.1.0\"\n---\nheadless-global-needle\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	t.Setenv("WORKORCH_HOME", wHome)
	t.Setenv("SKILL_HUB_HOME", shHome)
	t.Setenv("WORKORCH_SKILL_HUB_BIN", filepath.Join(tmp, "missing-skill-hub"))

	cfgFile := filepath.Join(tmp, "config.toml")
	if err := os.WriteFile(cfgFile, []byte(fmt.Sprintf("sessionDir = %q\n", filepath.Join(tmp, "sessions"))), 0o600); err != nil {
		t.Fatal(err)
	}

	runCLI := func(args ...string) (string, error) {
		root := newRootCmd()
		var out bytes.Buffer
		root.SetOut(&out)
		root.SetErr(&out)
		root.SetArgs(args)
		err := root.Execute()
		return out.String(), err
	}

	// Missing skill-hub: list/show still work, status returns actionable error, doctor warns.
	out, err := runCLI("skills", "--cwd", ws, "--config", cfgFile)
	if err != nil || !strings.Contains(out, "g-skill [global, v1.1.0]") || !strings.Contains(out, "not found") {
		t.Fatalf("unexpected `workorch skills`: err=%v out=%s", err, out)
	}
	out, err = runCLI("skills", "show", "g-skill", "--cwd", ws, "--config", cfgFile)
	if err != nil || !strings.Contains(out, "headless-global-needle") {
		t.Fatalf("unexpected `workorch skills show`: err=%v out=%s", err, out)
	}
	if _, err := runCLI("skills", "status", "--cwd", ws, "--config", cfgFile); err == nil || !strings.Contains(err.Error(), config.SkillHubRepoURL) {
		t.Fatalf("expected missing skill-hub error with URL, got err=%v", err)
	}
	out, err = runCLI("doctor", "--cwd", ws, "--config", cfgFile)
	if err != nil || !strings.Contains(out, "[WARN] skill-hub: not found") || !strings.Contains(out, "g-skill[global]") {
		t.Fatalf("unexpected doctor output with missing skill-hub: err=%v out=%s", err, out)
	}

	// Stub skill-hub executable on Unix to verify bridge commands & doctor [OK].
	if runtime.GOOS != "windows" {
		fakeBin := filepath.Join(tmp, "skill-hub")
		script := "#!/bin/sh\nif [ \"$1\" = \"--version\" ]; then echo \"skill-hub version 0.14.2-stub\"; exit 0; fi\nif [ \"$1\" = \"list\" ]; then echo '{\"items\":[{\"id\":\"stub-sk\",\"version\":\"1.0.0\",\"repository\":\"skills-repo\",\"description\":\"Stub\"}]}'; exit 0; fi\necho '{}'\n"
		if err := os.WriteFile(fakeBin, []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
		t.Setenv("WORKORCH_SKILL_HUB_BIN", fakeBin)
		out, err = runCLI("skills", "avail", "--cwd", ws, "--config", cfgFile)
		if err != nil || !strings.Contains(out, "stub-sk [v1.0.0, skills-repo]") {
			t.Fatalf("unexpected `workorch skills avail`: err=%v out=%s", err, out)
		}
		out, err = runCLI("doctor", "--cwd", ws, "--config", cfgFile)
		if err != nil || !strings.Contains(out, "[OK]   skill-hub: skill-hub version 0.14.2-stub") {
			t.Fatalf("unexpected doctor output with stub skill-hub: err=%v out=%s", err, out)
		}
	}

	// Headless -p in read_only mode reads global skill while blocking write_file.
	var step atomic.Int32
	var toolPayload string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "text/event-stream")
		if step.Add(1) == 1 {
			rArgs, _ := json.Marshal(fmt.Sprintf(`{"path":%q}`, globalSkillPath))
			wArgs, _ := json.Marshal(fmt.Sprintf(`{"path":%q,"content":"nope"}`, globalSkillPath))
			fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"tool_calls\":[{\"index\":0,\"id\":\"r1\",\"function\":{\"name\":\"read_file\",\"arguments\":%s}},{\"index\":1,\"id\":\"w1\",\"function\":{\"name\":\"write_file\",\"arguments\":%s}}]},\"finish_reason\":\"tool_calls\"}]}\n\n", string(rArgs), string(wArgs))
			fmt.Fprint(w, "data: [DONE]\n\n")
			return
		}
		toolPayload = string(body)
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"done\"},\"finish_reason\":\"stop\"}]}\n\n")
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer srv.Close()

	cfg := config.Default()
	cfg.Provider = config.ProviderConfig{Name: "openai", Type: "openai", BaseURL: srv.URL, APIKey: "test-key", Model: "mock"}
	cfg.SessionDir = filepath.Join(tmp, "sessions")
	cfg.PermissionMode = "read_only"

	var stdout, stderr bytes.Buffer
	if err := runHeadless(context.Background(), ws, cfg, "inspect skill", "", &stdout, &stderr, nil); err != nil {
		t.Fatalf("runHeadless failed: %v", err)
	}
	if !strings.Contains(toolPayload, "headless-global-needle") {
		t.Fatalf("expected global skill read in headless read_only, got payload=%s", toolPayload)
	}
	if !strings.Contains(toolPayload, "permission denied") {
		t.Fatalf("expected write_file blocked in headless read_only, got payload=%s", toolPayload)
	}
}

func TestReloadMCPReturnsContextCanceled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	rt := &wiredRuntime{
		cwd:    t.TempDir(),
		mcpMgr: mcpclient.NewManager(),
		reg:    tools.NewRegistry(),
	}
	if _, err := rt.ReloadMCP(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled from ReloadMCP, got %v", err)
	}
}
