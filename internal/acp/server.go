package acp

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/muidea/workorch/internal/agent"
	"github.com/muidea/workorch/internal/config"
	"github.com/muidea/workorch/internal/llm"
	"github.com/muidea/workorch/internal/mcpclient"
	"github.com/muidea/workorch/internal/permission"
	"github.com/muidea/workorch/internal/session"
	"github.com/muidea/workorch/internal/tools"
)

// ServerConfig supplies shared dependencies for ACP v1 sessions.
type ServerConfig struct {
	Version         string
	Config          config.Config
	Provider        llm.Provider
	SessionStore    *session.Store
	LogWriter       io.Writer // Always stderr in production; never stdout.
	ProviderFactory func(providerName, model string) (llm.Provider, error)
}

type acpSession struct {
	id         string
	cwd        string
	engine     *agent.Engine
	sess       *session.Session
	mcpMgr     *mcpclient.Manager
	turnMu     sync.Mutex
	cancelTurn context.CancelFunc
	closed     bool
}

// Server serves the Agent Client Protocol v1 over newline-delimited JSON-RPC 2.0 stdio.
type Server struct {
	cfg       ServerConfig
	transport *Transport
	logWriter io.Writer

	mu         sync.Mutex
	clientCaps ClientCapabilities
	sessions   map[string]*acpSession
}

func NewServer(cfg ServerConfig, r io.Reader, w io.Writer) *Server {
	logW := cfg.LogWriter
	if logW == nil {
		logW = os.Stderr
	}
	if cfg.Version == "" {
		cfg.Version = "dev"
	}
	if cfg.SessionStore == nil {
		cfg.SessionStore = session.NewStore(cfg.Config.SessionDir)
	}
	return &Server{
		cfg:       cfg,
		transport: NewTransport(r, w),
		logWriter: logW,
		sessions:  make(map[string]*acpSession),
	}
}

func (s *Server) logf(format string, args ...any) {
	fmt.Fprintf(s.logWriter, "[workorch-acp] "+format+"\n", args...)
}

// Serve blocks until the stdio stream closes or ctx is cancelled.
func (s *Server) Serve(ctx context.Context) error {
	defer s.closeAllSessions()
	return s.transport.Serve(ctx, s)
}

func (s *Server) closeAllSessions() {
	s.mu.Lock()
	list := make([]*acpSession, 0, len(s.sessions))
	for id, as := range s.sessions {
		list = append(list, as)
		delete(s.sessions, id)
	}
	s.mu.Unlock()
	for _, as := range list {
		as.close()
	}
}

func (s *Server) HandleRequest(ctx context.Context, method string, params json.RawMessage) (any, *RPCError) {
	switch method {
	case "initialize":
		return s.handleInitialize(params)
	case "session/new":
		return s.handleSessionNew(ctx, params)
	case "session/load":
		return s.handleSessionLoad(ctx, params, true)
	case "session/resume":
		return s.handleSessionLoad(ctx, params, false)
	case "session/list":
		return s.handleSessionList(params)
	case "session/close":
		return s.handleSessionClose(params)
	case "session/set_mode":
		return s.handleSessionSetMode(params)
	case "session/set_config_option":
		return s.handleSessionSetConfigOption(params)
	case "session/prompt":
		return s.handleSessionPrompt(ctx, params)
	default:
		return nil, &RPCError{Code: ErrCodeMethodNotFound, Message: "unknown method: " + method}
	}
}

func (s *Server) HandleNotification(_ context.Context, method string, params json.RawMessage) {
	if method != "session/cancel" {
		return
	}
	var p SessionCancelParams
	if err := json.Unmarshal(params, &p); err != nil {
		return
	}
	s.mu.Lock()
	as := s.sessions[p.SessionID]
	s.mu.Unlock()
	if as != nil {
		as.cancelActiveTurn()
	}
}

func (s *Server) handleInitialize(params json.RawMessage) (any, *RPCError) {
	var p InitializeParams
	if len(params) > 0 {
		if err := json.Unmarshal(params, &p); err != nil {
			return nil, &RPCError{Code: ErrCodeInvalidParams, Message: err.Error()}
		}
	}
	s.mu.Lock()
	s.clientCaps = p.ClientCapabilities
	s.mu.Unlock()

	return InitializeResult{
		ProtocolVersion: ProtocolVersion,
		AgentInfo: PeerInfo{
			Name:    "workorch",
			Version: s.cfg.Version,
		},
		AgentCapabilities: AgentCapabilities{
			LoadSession: true,
			SessionCapabilities: SessionCapabilities{
				List:   true,
				Resume: true,
				Close:  true,
			},
			Modes: []ModeInfo{
				{ID: "build", Name: "Build", Description: "Inspect, edit, and run commands"},
				{ID: "plan", Name: "Plan", Description: "Read-only planning mode"},
			},
			SystemPrompt: SystemPromptCaps{
				Append:   true,
				Override: true,
			},
		},
	}, nil
}

func (s *Server) buildSession(
	ctx context.Context,
	cwd string,
	mode string,
	sess *session.Session,
	initialState *session.ReplayedState,
	mcpServers []mcpclient.ServerConfig,
	sysPrompt *SystemPromptParam,
) (*acpSession, error) {
	fence, err := permission.NewPathFence(cwd)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	caps := s.clientCaps
	s.mu.Unlock()

	if mode == "" {
		mode = s.cfg.Config.DefaultMode
	}
	permMode := permission.Mode(s.cfg.Config.PermissionMode)
	if permMode == "" {
		permMode = permission.ModeAsk
	}
	gate := permission.NewGate(permMode, NewACPApprover(s.transport, sess.ID))
	sink := NewACPEventSink(s.transport, sess.ID)
	fsDel := NewClientFSDelegate(s.transport, sess.ID, caps)
	termDel := NewClientTerminalDelegate(s.transport, sess.ID, caps)

	rules := config.DiscoverRules(fence.Root())
	skills := config.DiscoverSkills(fence.Root())
	reg := tools.NewRegistry()

	var eng *agent.Engine
	subRunner := agent.NewReadOnlySubagentRunner(s.cfg.Provider, s.cfg.Config.Provider.Model, fence, fence.Root(), rules)
	tools.RegisterBuiltins(reg, fence, fsDel, termDel, config.DefaultShellTimeout, func(items []session.TodoItem) {
		if eng != nil {
			eng.NotifyTodoUpdate(items)
		}
	}, subRunner)

	mcpMgr := mcpclient.NewManager()
	allMCP := make([]mcpclient.ServerConfig, 0, len(s.cfg.Config.MCPServers)+len(mcpServers))
	for _, ms := range s.cfg.Config.MCPServers {
		allMCP = append(allMCP, mcpclient.ServerConfig{
			Name:      ms.Name,
			Transport: ms.Transport,
			Command:   ms.Command,
			Args:      ms.Args,
			Env:       ms.Env,
			URL:       ms.URL,
			Headers:   ms.Headers,
		})
	}
	allMCP = append(allMCP, mcpServers...)
	if len(allMCP) > 0 {
		for _, cerr := range mcpMgr.ConnectAll(ctx, allMCP) {
			s.logf("mcp connect warning: %v", cerr)
		}
		if _, lerr := tools.RegisterMCPTools(ctx, reg, mcpMgr); lerr != nil {
			s.logf("mcp tool discovery warning: %v", lerr)
		}
	}

	var sysOverride, sysAppend string
	if sysPrompt != nil {
		sysOverride = sysPrompt.Override
		sysAppend = sysPrompt.Append
	}

	eng = agent.NewEngine(agent.Options{
		CWD:          fence.Root(),
		Model:        s.cfg.Config.Provider.Model,
		Mode:         mode,
		MaxLoopCount: s.cfg.Config.MaxLoopCount,
		Rules:        rules,
		Skills:       skills,
		SysOverride:  sysOverride,
		SysAppend:    sysAppend,
		Provider:     s.cfg.Provider,
		Registry:     reg,
		Gate:         gate,
		Session:      sess,
		InitialState: initialState,
		Checkpointer: session.NewGitCheckpointManager(fence.Root()),
		Sink:         sink,
		Reasoning:    s.cfg.Config.Provider.ReasoningEffort,
	})

	return &acpSession{
		id:     sess.ID,
		cwd:    fence.Root(),
		engine: eng,
		sess:   sess,
		mcpMgr: mcpMgr,
	}, nil
}

func (s *Server) handleSessionNew(ctx context.Context, params json.RawMessage) (any, *RPCError) {
	var p SessionNewParams
	if err := json.Unmarshal(params, &p); err != nil {
		return nil, &RPCError{Code: ErrCodeInvalidParams, Message: err.Error()}
	}
	if !filepath.IsAbs(p.CWD) {
		return nil, &RPCError{Code: ErrCodeInvalidParams, Message: "cwd must be an absolute path"}
	}
	mode := p.Mode
	if mode != "plan" {
		mode = "build"
	}
	sess, err := s.cfg.SessionStore.Create(session.MetaPayload{
		CWD:      p.CWD,
		Model:    s.cfg.Config.Provider.Model,
		Provider: s.cfg.Config.Provider.Name,
		Mode:     mode,
	})
	if err != nil {
		return nil, &RPCError{Code: ErrCodeInternalError, Message: err.Error()}
	}
	as, err := s.buildSession(ctx, p.CWD, mode, sess, nil, p.MCPServers, p.SystemPrompt)
	if err != nil {
		_ = sess.Close()
		return nil, &RPCError{Code: ErrCodeInvalidParams, Message: err.Error()}
	}
	s.mu.Lock()
	s.sessions[as.id] = as
	s.mu.Unlock()
	return s.sessionResult(as), nil
}

func (s *Server) handleSessionLoad(ctx context.Context, params json.RawMessage, replay bool) (any, *RPCError) {
	var p SessionLoadParams
	if err := json.Unmarshal(params, &p); err != nil {
		return nil, &RPCError{Code: ErrCodeInvalidParams, Message: err.Error()}
	}
	if strings.TrimSpace(p.SessionID) == "" {
		return nil, &RPCError{Code: ErrCodeInvalidParams, Message: "sessionId is required"}
	}
	if p.CWD != "" && !filepath.IsAbs(p.CWD) {
		return nil, &RPCError{Code: ErrCodeInvalidParams, Message: "cwd must be an absolute path"}
	}
	sess, state, err := s.cfg.SessionStore.Open(p.CWD, p.SessionID)
	if err != nil {
		return nil, &RPCError{Code: ErrCodeInvalidParams, Message: err.Error()}
	}
	as, err := s.buildSession(ctx, sess.CWD, state.Meta.Mode, sess, state, nil, nil)
	if err != nil {
		_ = sess.Close()
		return nil, &RPCError{Code: ErrCodeInternalError, Message: err.Error()}
	}
	s.mu.Lock()
	if old, ok := s.sessions[as.id]; ok {
		old.close()
	}
	s.sessions[as.id] = as
	s.mu.Unlock()

	if replay {
		for _, m := range state.AllMessages {
			switch m.Role {
			case llm.RoleUser:
				_ = s.transport.Notify("session/update", SessionUpdateParams{
					SessionID: as.id,
					Update: map[string]any{
						"sessionUpdate": "user_message_chunk",
						"content":       map[string]any{"type": "text", "text": m.PlainText()},
					},
				})
			case llm.RoleAssistant:
				if txt := m.PlainText(); txt != "" {
					_ = s.transport.Notify("session/update", SessionUpdateParams{
						SessionID: as.id,
						Update: map[string]any{
							"sessionUpdate": "agent_message_chunk",
							"content":       map[string]any{"type": "text", "text": txt},
						},
					})
				}
			}
		}
	}
	return s.sessionResult(as), nil
}

func (s *Server) handleSessionList(params json.RawMessage) (any, *RPCError) {
	var p SessionListParams
	if len(params) > 0 {
		_ = json.Unmarshal(params, &p)
	}
	if p.CWD != "" && !filepath.IsAbs(p.CWD) {
		return nil, &RPCError{Code: ErrCodeInvalidParams, Message: "cwd must be an absolute path"}
	}
	list, err := s.cfg.SessionStore.List(p.CWD)
	if err != nil {
		return nil, &RPCError{Code: ErrCodeInternalError, Message: err.Error()}
	}
	items := make([]SessionListItem, 0, len(list))
	for _, it := range list {
		items = append(items, SessionListItem{
			SessionID: it.SessionID,
			CWD:       it.CWD,
			Title:     it.Title,
			UpdatedAt: it.UpdatedAt.UTC().Format(time.RFC3339),
		})
	}
	return SessionListResult{Sessions: items}, nil
}

func (s *Server) handleSessionClose(params json.RawMessage) (any, *RPCError) {
	var p SessionCloseParams
	if err := json.Unmarshal(params, &p); err != nil {
		return nil, &RPCError{Code: ErrCodeInvalidParams, Message: err.Error()}
	}
	s.mu.Lock()
	as := s.sessions[p.SessionID]
	delete(s.sessions, p.SessionID)
	s.mu.Unlock()
	if as != nil {
		as.close()
	}
	return map[string]any{}, nil
}

func (s *Server) handleSessionSetMode(params json.RawMessage) (any, *RPCError) {
	var p SessionSetModeParams
	if err := json.Unmarshal(params, &p); err != nil {
		return nil, &RPCError{Code: ErrCodeInvalidParams, Message: err.Error()}
	}
	s.mu.Lock()
	as := s.sessions[p.SessionID]
	s.mu.Unlock()
	if as == nil {
		return nil, &RPCError{Code: ErrCodeInvalidParams, Message: "unknown sessionId"}
	}
	if p.ModeID != "build" && p.ModeID != "plan" {
		return nil, &RPCError{Code: ErrCodeInvalidParams, Message: "modeId must be 'build' or 'plan'"}
	}
	as.engine.SetMode(p.ModeID)
	return map[string]any{"mode": p.ModeID}, nil
}

func (s *Server) handleSessionSetConfigOption(params json.RawMessage) (any, *RPCError) {
	var p SessionSetConfigOptionParams
	if err := json.Unmarshal(params, &p); err != nil {
		return nil, &RPCError{Code: ErrCodeInvalidParams, Message: err.Error()}
	}
	s.mu.Lock()
	as := s.sessions[p.SessionID]
	s.mu.Unlock()
	if as == nil {
		return nil, &RPCError{Code: ErrCodeInvalidParams, Message: "unknown sessionId"}
	}
	switch p.ConfigID {
	case "permission_mode":
		switch permission.Mode(p.Value) {
		case permission.ModeReadOnly, permission.ModeAsk, permission.ModeFullAuto:
			as.engine.SetPermissionMode(permission.Mode(p.Value))
		default:
			return nil, &RPCError{Code: ErrCodeInvalidParams, Message: "invalid permission_mode"}
		}
	case "model":
		as.engine.SetModel(p.Value)
	case "provider":
		name := strings.TrimSpace(p.Value)
		if name == "" {
			return nil, &RPCError{Code: ErrCodeInvalidParams, Message: "provider value must not be empty"}
		}
		var newProv llm.Provider
		if s.cfg.ProviderFactory != nil {
			var err error
			newProv, err = s.cfg.ProviderFactory(name, as.engine.Model())
			if err != nil {
				return nil, &RPCError{Code: ErrCodeInvalidParams, Message: err.Error()}
			}
		} else {
			pcfg := s.cfg.Config.Provider
			pcfg.Name = name
			pcfg.Model = as.engine.Model()
			newProv = llm.NewProvider(pcfg)
		}
		as.engine.SetProvider(newProv)
	default:
		return nil, &RPCError{Code: ErrCodeInvalidParams, Message: "unsupported configId: " + p.ConfigID}
	}
	return s.sessionResult(as), nil
}

func (s *Server) handleSessionPrompt(ctx context.Context, params json.RawMessage) (any, *RPCError) {
	var p SessionPromptParams
	if err := json.Unmarshal(params, &p); err != nil {
		return nil, &RPCError{Code: ErrCodeInvalidParams, Message: err.Error()}
	}
	s.mu.Lock()
	as := s.sessions[p.SessionID]
	s.mu.Unlock()
	if as == nil {
		return nil, &RPCError{Code: ErrCodeInvalidParams, Message: "unknown sessionId"}
	}

	var prompt strings.Builder
	for _, b := range p.Prompt {
		if b.Text != "" {
			if prompt.Len() > 0 {
				prompt.WriteByte('\n')
			}
			prompt.WriteString(b.Text)
		}
	}

	turnCtx, cancel := context.WithCancel(ctx)
	as.turnMu.Lock()
	if as.cancelTurn != nil {
		as.turnMu.Unlock()
		cancel()
		return nil, &RPCError{Code: ErrCodeInvalidRequest, Message: "a prompt turn is already active"}
	}
	as.cancelTurn = cancel
	as.turnMu.Unlock()

	defer func() {
		as.turnMu.Lock()
		as.cancelTurn = nil
		as.turnMu.Unlock()
		cancel()
	}()

	res, err := as.engine.RunTurn(turnCtx, prompt.String())
	if err != nil {
		if res.StopReason == "cancelled" || turnCtx.Err() != nil {
			return SessionPromptResult{StopReason: "cancelled"}, nil
		}
		return nil, &RPCError{Code: ErrCodeInternalError, Message: err.Error()}
	}
	return SessionPromptResult{StopReason: res.StopReason}, nil
}

func (s *Server) sessionResult(as *acpSession) SessionResult {
	return SessionResult{
		SessionID: as.id,
		CWD:       as.cwd,
		Mode:      as.engine.Mode(),
		ConfigOptions: []ConfigOption{
			{ID: "provider", Name: "Provider", CurrentValue: as.engine.ProviderName()},
			{ID: "model", Name: "Model", CurrentValue: as.engine.Model()},
			{ID: "permission_mode", Name: "Permission Mode", CurrentValue: string(as.engine.PermissionMode())},
		},
	}
}

func (as *acpSession) cancelActiveTurn() {
	as.turnMu.Lock()
	cancel := as.cancelTurn
	as.turnMu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (as *acpSession) close() {
	as.turnMu.Lock()
	if as.closed {
		as.turnMu.Unlock()
		return
	}
	as.closed = true
	cancel := as.cancelTurn
	as.cancelTurn = nil
	as.turnMu.Unlock()
	if cancel != nil {
		cancel()
	}
	if as.mcpMgr != nil {
		_ = as.mcpMgr.Close()
	}
	if as.sess != nil {
		_ = as.sess.Close()
	}
}
