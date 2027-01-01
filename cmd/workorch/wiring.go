package main

import (
	"context"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"sync"

	"github.com/muidea/workorch/internal/agent"
	"github.com/muidea/workorch/internal/config"
	"github.com/muidea/workorch/internal/llm"
	"github.com/muidea/workorch/internal/mcpclient"
	"github.com/muidea/workorch/internal/permission"
	"github.com/muidea/workorch/internal/session"
	"github.com/muidea/workorch/internal/tools"
)

type wiredRuntime struct {
	cwd        string
	configPath string
	cfg        config.Config
	fence      *permission.PathFence
	provider   llm.Provider
	store      *session.Store
	sess       *session.Session
	reg        *tools.ToolRegistry
	mcpMgr     *mcpclient.Manager
	reloadMu   sync.Mutex
	engine     *agent.Engine
}

func (w *wiredRuntime) ReloadSkills() []config.Skill {
	w.reloadMu.Lock()
	defer w.reloadMu.Unlock()
	skills := config.DiscoverSkillsWithRoots(w.cwd, w.cfg.AllowedRoots, w.cfg.DeniedPaths)
	if w.fence != nil {
		w.fence.SetReadOnlyRoots(config.SkillReadOnlyRoots(skills))
	}
	if w.engine != nil {
		w.engine.SetSkills(skills)
	}
	return skills
}

func (w *wiredRuntime) ReloadMCP(ctx context.Context) (string, error) {
	w.reloadMu.Lock()
	defer w.reloadMu.Unlock()
	if ctx != nil && ctx.Err() != nil {
		return "", ctx.Err()
	}
	if w.mcpMgr == nil || w.reg == nil {
		return "MCP manager not initialized.", nil
	}
	fresh, err := config.Load(w.cwd, config.Overrides{ConfigPath: w.configPath})
	if err != nil {
		return "", fmt.Errorf("reload config: %w", err)
	}
	if ctx != nil && ctx.Err() != nil {
		return "", ctx.Err()
	}
	w.cfg.MCPServers = fresh.MCPServers
	_ = w.mcpMgr.Close()
	tools.UnregisterMCPTools(w.reg)
	if len(w.cfg.MCPServers) == 0 {
		return "No MCP servers configured.", nil
	}
	errs := w.mcpMgr.ConnectAll(ctx, toMCPConfigs(w.cfg.MCPServers))
	if ctx != nil && ctx.Err() != nil {
		_ = w.mcpMgr.Close()
		tools.UnregisterMCPTools(w.reg)
		return "", ctx.Err()
	}
	count, lerr := tools.RegisterMCPTools(ctx, w.reg, w.mcpMgr)
	if ctx != nil && ctx.Err() != nil {
		_ = w.mcpMgr.Close()
		tools.UnregisterMCPTools(w.reg)
		return "", ctx.Err()
	}
	if lerr != nil {
		errs = append(errs, lerr)
	}
	servers := w.mcpMgr.ConnectedServers()
	var lines []string
	lines = append(lines, fmt.Sprintf("MCP reloaded: %d/%d servers connected (%s), %d tools registered.",
		len(servers), len(w.cfg.MCPServers), strings.Join(servers, ", "), count))
	for _, err := range errs {
		lines = append(lines, "  warning: "+err.Error())
	}
	return strings.Join(lines, "\n"), nil
}

func (w *wiredRuntime) Close() {
	if w.mcpMgr != nil {
		_ = w.mcpMgr.Close()
	}
	if w.engine != nil {
		_ = w.engine.CloseSession()
	}
	if w.sess != nil {
		_ = w.sess.Close()
	}
}

func wireRuntime(
	ctx context.Context,
	cwd string,
	cfg config.Config,
	resumeID string,
	approver permission.Approver,
	sink agent.EventSink,
	providerOverride llm.Provider,
	logW io.Writer,
) (*wiredRuntime, error) {
	if strings.TrimSpace(cwd) == "" {
		return nil, fmt.Errorf("workspace cwd must not be empty")
	}
	absCWD, err := filepath.Abs(cwd)
	if err != nil {
		return nil, err
	}
	fence, err := permission.NewPathFenceWithPolicy(absCWD, cfg.AllowedRoots, cfg.DeniedPaths)
	if err != nil {
		return nil, err
	}

	prov := providerOverride
	if prov == nil {
		prov = llm.NewProvider(cfg.Provider)
	}

	store := session.NewStore(cfg.SessionDir)
	var sess *session.Session
	var state *session.ReplayedState
	switch resumeID {
	case "":
		sess = store.NewLazy(session.MetaPayload{
			CWD:      fence.Root(),
			Model:    cfg.Provider.Model,
			Provider: cfg.Provider.Name,
			Mode:     cfg.DefaultMode,
		})
	case "latest":
		latest, lerr := store.Latest(fence.Root())
		if lerr != nil {
			return nil, lerr
		}
		sess, state, err = store.Open(fence.Root(), latest.SessionID)
	default:
		sess, state, err = store.Open(fence.Root(), resumeID)
	}
	if err != nil {
		return nil, err
	}

	rules := config.DiscoverRules(fence.Root())
	skills := config.DiscoverSkillsWithRoots(fence.Root(), cfg.AllowedRoots, cfg.DeniedPaths)
	fence.SetReadOnlyRoots(config.SkillReadOnlyRoots(skills))
	reg := tools.NewRegistry()

	var eng *agent.Engine
	subRunner := agent.NewDynamicReadOnlySubagentRunner(func() (llm.Provider, string) {
		if eng != nil {
			return eng.Provider(), eng.Model()
		}
		return prov, cfg.Provider.Model
	}, fence, fence.Root(), rules, func() []config.Skill {
		if eng != nil {
			return eng.Skills()
		}
		return skills
	})
	tools.RegisterBuiltins(reg, fence, nil, nil, config.DefaultShellTimeout, func(items []session.TodoItem) {
		if eng != nil {
			eng.NotifyTodoUpdate(items)
		}
	}, subRunner)

	mcpMgr := mcpclient.NewManager()
	if len(cfg.MCPServers) > 0 {
		for _, cerr := range mcpMgr.ConnectAll(ctx, toMCPConfigs(cfg.MCPServers)) {
			fmt.Fprintf(logW, "[workorch] mcp warning: %v\n", cerr)
		}
		if _, lerr := tools.RegisterMCPTools(ctx, reg, mcpMgr); lerr != nil {
			fmt.Fprintf(logW, "[workorch] mcp tools warning: %v\n", lerr)
		}
	}

	var checkpointer session.Checkpointer
	if !cfg.DisableGitCheckpoint {
		checkpointer = session.NewGitCheckpointManager(fence.Root())
	}
	gate := permission.NewGate(permission.Mode(cfg.PermissionMode), approver)
	eng = agent.NewEngine(agent.Options{
		CWD:          fence.Root(),
		Model:        cfg.Provider.Model,
		Mode:         cfg.DefaultMode,
		MaxLoopCount: cfg.MaxLoopCount,
		Rules:        rules,
		Skills:       skills,
		Provider:     prov,
		Registry:     reg,
		Gate:         gate,
		Session:      sess,
		InitialState: state,
		Checkpointer: checkpointer,
		Sink:         sink,
		Reasoning:    cfg.Provider.ReasoningEffort,
	})

	return &wiredRuntime{
		cwd:      fence.Root(),
		cfg:      cfg,
		fence:    fence,
		provider: prov,
		store:    store,
		sess:     sess,
		reg:      reg,
		mcpMgr:   mcpMgr,
		engine:   eng,
	}, nil
}

func toMCPConfigs(in []config.MCPServerConfig) []mcpclient.ServerConfig {
	out := make([]mcpclient.ServerConfig, len(in))
	for i, s := range in {
		out[i] = mcpclient.ServerConfig{
			Name:      s.Name,
			Transport: s.Transport,
			Command:   s.Command,
			Args:      s.Args,
			Env:       s.Env,
			URL:       s.URL,
			Headers:   s.Headers,
		}
	}
	return out
}
