package main

import (
	"context"
	"fmt"
	"io"
	"path/filepath"
	"strings"

	"github.com/muidea/workorch/internal/agent"
	"github.com/muidea/workorch/internal/config"
	"github.com/muidea/workorch/internal/llm"
	"github.com/muidea/workorch/internal/mcpclient"
	"github.com/muidea/workorch/internal/permission"
	"github.com/muidea/workorch/internal/session"
	"github.com/muidea/workorch/internal/tools"
)

type wiredRuntime struct {
	cwd      string
	cfg      config.Config
	provider llm.Provider
	store    *session.Store
	sess     *session.Session
	mcpMgr   *mcpclient.Manager
	engine   *agent.Engine
}

func (w *wiredRuntime) Close() {
	if w.mcpMgr != nil {
		_ = w.mcpMgr.Close()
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
	fence, err := permission.NewPathFence(absCWD)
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
		sess, err = store.Create(session.MetaPayload{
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
	skills := config.DiscoverSkills(fence.Root())
	reg := tools.NewRegistry()

	var eng *agent.Engine
	subRunner := agent.NewReadOnlySubagentRunner(prov, cfg.Provider.Model, fence, fence.Root(), rules)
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
		Checkpointer: session.NewGitCheckpointManager(fence.Root()),
		Sink:         sink,
		Reasoning:    cfg.Provider.ReasoningEffort,
	})

	return &wiredRuntime{
		cwd:      fence.Root(),
		cfg:      cfg,
		provider: prov,
		store:    store,
		sess:     sess,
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
