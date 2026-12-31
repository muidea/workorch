package acp

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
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
	id             string
	cwd            string
	fence          *permission.PathFence
	allowedRoots   []string
	engine         *agent.Engine
	sess           *session.Session
	mcpMgr         *mcpclient.Manager
	providers      map[string]config.ProviderConfig // runtime-only effective provider map
	cfgMu          sync.RWMutex
	activeProvider string
	turnMu         sync.Mutex
	cancelTurn     context.CancelFunc
	closed         bool
}

func (as *acpSession) getActiveProvider() string {
	as.cfgMu.RLock()
	defer as.cfgMu.RUnlock()
	return as.activeProvider
}

func (as *acpSession) setActiveProvider(name string) {
	as.cfgMu.Lock()
	as.activeProvider = name
	as.cfgMu.Unlock()
}

// Server serves the Agent Client Protocol v1 over newline-delimited JSON-RPC 2.0 stdio.
type Server struct {
	cfg       ServerConfig
	transport *Transport
	logWriter io.Writer

	mu                  sync.Mutex
	clientCaps          ClientCapabilities
	initProviders       map[string]config.ProviderConfig // runtime-only from initialize._meta
	initDefaultProvider string
	sessions            map[string]*acpSession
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
	case "_session/steering":
		return s.handleSessionSteering(params)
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
	initProvs, initDefault, _, perr := extractMetaProviders(p.Meta)
	if perr != nil {
		return nil, &RPCError{Code: ErrCodeInvalidParams, Message: perr.Error()}
	}
	s.mu.Lock()
	s.clientCaps = p.ClientCapabilities
	if len(initProvs) > 0 {
		s.initProviders = initProvs
	}
	if initDefault != "" {
		s.initDefaultProvider = initDefault
	}
	mergedInitProvs := s.baselineProvidersLocked()
	defaultProv := strings.TrimSpace(s.initDefaultProvider)
	s.mu.Unlock()
	if defaultProv == "" {
		defaultProv = strings.TrimSpace(s.cfg.Config.DefaultProvider)
	}
	if defaultProv == "" {
		defaultProv = strings.TrimSpace(s.cfg.Config.Provider.Name)
	}
	initMeta := map[string]any{
		"steering":          map[string]any{"supported": true},
		"providerInjection": map[string]any{"supported": true},
		"providers":         buildProviderDescriptors(mergedInitProvs, defaultProv),
	}
	if defaultProv != "" {
		initMeta["defaultProvider"] = defaultProv
	}

	return InitializeResult{
		ProtocolVersion: ProtocolVersion,
		AgentInfo: PeerInfo{
			Name:    "workorch",
			Title:   "WorkOrch",
			Version: s.cfg.Version,
		},
		AgentCapabilities: AgentCapabilities{
			LoadSession: true,
			PromptCapabilities: PromptCapabilities{
				Image:           true,
				Audio:           false,
				EmbeddedContext: true,
			},
			MCPCapabilities: MCPCapabilities{
				HTTP: true,
				SSE:  true,
			},
			SessionCapabilities: SessionCapabilities{
				List:   &struct{}{},
				Resume: &struct{}{},
				Close:  &struct{}{},
			},
			Meta: initMeta,
		},
		AuthMethods: []AuthMethod{},
	}, nil
}

func extractMetaProviders(meta map[string]any) (providers map[string]config.ProviderConfig, activeName string, injected bool, err error) {
	if len(meta) == 0 {
		return nil, "", false, nil
	}
	if rawList, ok := meta["providers"]; ok && rawList != nil {
		rawBytes, merr := json.Marshal(rawList)
		if merr != nil {
			return nil, "", false, fmt.Errorf("encode _meta.providers: %w", merr)
		}
		list, perr := config.ParseProviderSpecsJSON(rawBytes)
		if perr != nil {
			return nil, "", false, fmt.Errorf("_meta.providers: %w", perr)
		}
		if len(list) > 0 {
			providers = make(map[string]config.ProviderConfig, len(list))
			for _, pc := range list {
				providers[pc.Name] = pc
			}
			injected = true
		}
	}
	if rawDef, ok := meta["defaultProvider"].(string); ok {
		if d := strings.TrimSpace(rawDef); d != "" {
			activeName = d
		}
	}
	if rawSingle, ok := meta["provider"]; ok && rawSingle != nil {
		m, ok := rawSingle.(map[string]any)
		if !ok {
			return nil, "", false, fmt.Errorf("_meta.provider must be an object")
		}
		pc, perr := config.ParseProviderSpecMap(m, "")
		if perr != nil {
			return nil, "", false, fmt.Errorf("_meta.provider: %w", perr)
		}
		if providers == nil {
			providers = make(map[string]config.ProviderConfig, 1)
		}
		providers[pc.Name] = pc
		activeName = pc.Name
		injected = true
	}
	return providers, activeName, injected, nil
}

func extractAdditionalRoots(meta map[string]any) ([]string, error) {
	if len(meta) == 0 {
		return nil, nil
	}
	raw, ok := meta["additionalRoots"]
	if !ok || raw == nil {
		return nil, nil
	}
	items, ok := raw.([]any)
	if !ok {
		return nil, fmt.Errorf("_meta.additionalRoots must be an array of absolute path strings")
	}
	roots := make([]string, 0, len(items))
	for _, it := range items {
		str, ok := it.(string)
		if !ok {
			return nil, fmt.Errorf("_meta.additionalRoots entries must be strings")
		}
		str = strings.TrimSpace(str)
		if str == "" || !filepath.IsAbs(str) {
			return nil, fmt.Errorf("_meta.additionalRoots entry must be an absolute path: %q", str)
		}
		roots = append(roots, str)
	}
	return roots, nil
}

func mergeUniqueStrings(base, extra []string) []string {
	out := make([]string, 0, len(base)+len(extra))
	seen := make(map[string]struct{}, len(base)+len(extra))
	for _, list := range [][]string{base, extra} {
		for _, v := range list {
			v = strings.TrimSpace(v)
			if v == "" {
				continue
			}
			if _, ok := seen[v]; ok {
				continue
			}
			seen[v] = struct{}{}
			out = append(out, v)
		}
	}
	return out
}

func (s *Server) isReadOnlyLocked() bool {
	return permission.Mode(s.cfg.Config.PermissionMode) == permission.ModeReadOnly
}

func (s *Server) isPlanModeLocked() bool {
	return s.isReadOnlyLocked() && s.cfg.Config.DefaultMode == "plan"
}

func (s *Server) buildSession(
	ctx context.Context,
	cwd string,
	mode string,
	sess *session.Session,
	initialState *session.ReplayedState,
	mcpServers []MCPServerParam,
	additionalRoots []string,
	sessProviders map[string]config.ProviderConfig,
	sessActiveProvider string,
	sessInjected bool,
) (*acpSession, error) {
	allowedRoots := mergeUniqueStrings(s.cfg.Config.AllowedRoots, additionalRoots)
	fence, err := permission.NewPathFenceWithPolicy(cwd, allowedRoots, s.cfg.Config.DeniedPaths)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	caps := s.clientCaps
	initProvs := s.initProviders
	initDef := s.initDefaultProvider
	s.mu.Unlock()

	// Build runtime-only provider snapshot: persisted config fallback <- initialize._meta <- session._meta.
	effProviders := make(map[string]config.ProviderConfig, len(s.cfg.Config.Providers)+len(initProvs)+len(sessProviders)+1)
	for k, v := range s.cfg.Config.Providers {
		effProviders[k] = v
	}
	if startupName := strings.TrimSpace(s.cfg.Config.Provider.Name); startupName != "" {
		if _, exists := effProviders[startupName]; !exists {
			effProviders[startupName] = s.cfg.Config.Provider
		}
	}
	for k, v := range initProvs {
		effProviders[k] = v
	}
	for k, v := range sessProviders {
		effProviders[k] = v
	}

	activeName := strings.TrimSpace(sessActiveProvider)
	metaActiveOverrode := sessInjected && activeName != ""
	if activeName == "" && initDef != "" {
		activeName = initDef
		metaActiveOverrode = true
	}
	if activeName == "" && initialState != nil && strings.TrimSpace(initialState.Meta.Provider) != "" {
		if _, ok := effProviders[initialState.Meta.Provider]; ok {
			activeName = initialState.Meta.Provider
		}
	}
	if activeName == "" {
		activeName = strings.TrimSpace(s.cfg.Config.DefaultProvider)
	}
	if activeName == "" {
		activeName = strings.TrimSpace(s.cfg.Config.Provider.Name)
	}

	modelHint := ""
	if !metaActiveOverrode && initialState != nil && strings.TrimSpace(initialState.Meta.Model) != "" {
		modelHint = initialState.Meta.Model
	}
	tempCfg := config.Config{Providers: effProviders, DefaultProvider: activeName}
	resolvedProv, _ := tempCfg.ResolveProvider(activeName, modelHint)
	if modelHint == "" && resolvedProv.Model == "" {
		resolvedProv.Model = s.cfg.Config.Provider.Model
	}

	var activeLLM llm.Provider
	useStartupMock := s.cfg.Provider != nil && !metaActiveOverrode &&
		!sessInjected && len(initProvs) == 0 &&
		(activeName == s.cfg.Config.Provider.Name || activeName == "")
	if useStartupMock {
		activeLLM = s.cfg.Provider
	} else {
		activeLLM = llm.NewProvider(resolvedProv)
	}
	model := resolvedProv.Model
	reasoning := resolvedProv.ReasoningEffort

	if mode == "" {
		mode = s.cfg.Config.DefaultMode
	}
	permMode := permission.Mode(s.cfg.Config.PermissionMode)
	if permMode == "" {
		permMode = permission.ModeAsk
	}

	as := &acpSession{
		id:             sess.ID,
		cwd:            fence.Root(),
		fence:          fence,
		allowedRoots:   append([]string(nil), allowedRoots...),
		sess:           sess,
		providers:      effProviders,
		activeProvider: activeName,
	}

	var approver permission.Approver
	if permMode == permission.ModeReadOnly {
		approver = permission.DenyApprover{Reason: "permission mode is read_only: write operations are disabled"}
	} else {
		approver = NewACPApprover(s.transport, sess.ID, as.cancelActiveTurn)
	}
	gate := permission.NewGate(permMode, approver)
	isReadOnly := func() bool {
		return gate.Mode() == permission.ModeReadOnly
	}
	sink := NewACPEventSink(s.transport, sess.ID)
	fsDel := NewClientFSDelegate(s.transport, sess.ID, caps, isReadOnly)
	termDel := NewClientTerminalDelegate(s.transport, sess.ID, caps, isReadOnly)

	rules := config.DiscoverRules(fence.Root())
	skills := config.DiscoverSkillsWithRoots(fence.Root(), allowedRoots, s.cfg.Config.DeniedPaths)
	fence.SetReadOnlyRoots(config.SkillReadOnlyRoots(skills))
	reg := tools.NewRegistry()

	var eng *agent.Engine
	subRunner := agent.NewDynamicReadOnlySubagentRunner(func() (llm.Provider, string) {
		if eng != nil {
			return eng.Provider(), eng.Model()
		}
		return s.cfg.Provider, s.cfg.Config.Provider.Model
	}, fence, fence.Root(), rules, func() []config.Skill {
		if eng != nil {
			return eng.Skills()
		}
		return skills
	})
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
	for _, ms := range mcpServers {
		allMCP = append(allMCP, toMCPServerConfig(ms))
	}
	if len(allMCP) > 0 {
		for _, cerr := range mcpMgr.ConnectAll(ctx, allMCP) {
			s.logf("mcp connect warning: %v", cerr)
		}
		if _, lerr := tools.RegisterMCPTools(ctx, reg, mcpMgr); lerr != nil {
			s.logf("mcp tool discovery warning: %v", lerr)
		}
	}

	var checkpointer session.Checkpointer
	if !s.cfg.Config.DisableGitCheckpoint {
		checkpointer = session.NewGitCheckpointManager(fence.Root())
	}

	eng = agent.NewEngine(agent.Options{
		CWD:          fence.Root(),
		Model:        model,
		Mode:         mode,
		MaxLoopCount: s.cfg.Config.MaxLoopCount,
		Rules:        rules,
		Skills:       skills,
		Provider:     activeLLM,
		Registry:     reg,
		Gate:         gate,
		Session:      sess,
		InitialState: initialState,
		Checkpointer: checkpointer,
		Sink:         sink,
		Reasoning:    reasoning,
	})

	as.engine = eng
	as.mcpMgr = mcpMgr
	return as, nil
}

func (s *Server) handleSessionNew(ctx context.Context, params json.RawMessage) (any, *RPCError) {
	var p SessionNewParams
	if err := json.Unmarshal(params, &p); err != nil {
		return nil, &RPCError{Code: ErrCodeInvalidParams, Message: err.Error()}
	}
	if !filepath.IsAbs(p.CWD) {
		return nil, &RPCError{Code: ErrCodeInvalidParams, Message: "cwd must be an absolute path"}
	}
	additionalRoots, rerr := extractAdditionalRoots(p.Meta)
	if rerr != nil {
		return nil, &RPCError{Code: ErrCodeInvalidParams, Message: rerr.Error()}
	}
	sessProvs, sessActive, sessInjected, perr := extractMetaProviders(p.Meta)
	if perr != nil {
		return nil, &RPCError{Code: ErrCodeInvalidParams, Message: perr.Error()}
	}
	mode := s.cfg.Config.DefaultMode
	if mode != "plan" {
		mode = "build"
	}
	sess := s.cfg.SessionStore.NewLazy(session.MetaPayload{
		CWD:      p.CWD,
		Model:    s.cfg.Config.Provider.Model,
		Provider: s.cfg.Config.Provider.Name,
		Mode:     mode,
	})
	as, err := s.buildSession(ctx, p.CWD, mode, sess, nil, p.MCPServers, additionalRoots, sessProvs, sessActive, sessInjected)
	if err != nil {
		_ = sess.Close()
		return nil, &RPCError{Code: ErrCodeInvalidParams, Message: err.Error()}
	}
	sess.UpdatePendingMeta(func(m *session.MetaPayload) {
		m.Model = as.engine.Model()
		m.Provider = as.getActiveProvider()
	})
	s.mu.Lock()
	s.sessions[as.id] = as
	s.mu.Unlock()
	return postReplyResult{
		result:     s.sessionResult(as),
		afterReply: func() { s.emitAvailableCommands(as.id) },
	}, nil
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
	additionalRoots, rerr := extractAdditionalRoots(p.Meta)
	if rerr != nil {
		return nil, &RPCError{Code: ErrCodeInvalidParams, Message: rerr.Error()}
	}
	sessProvs, sessActive, sessInjected, perr := extractMetaProviders(p.Meta)
	if perr != nil {
		return nil, &RPCError{Code: ErrCodeInvalidParams, Message: perr.Error()}
	}
	sess, state, err := s.cfg.SessionStore.Open(p.CWD, p.SessionID)
	if err != nil {
		return nil, &RPCError{Code: ErrCodeInvalidParams, Message: err.Error()}
	}
	mode := state.Meta.Mode
	if s.isPlanModeLocked() {
		mode = "plan"
	}
	as, err := s.buildSession(ctx, sess.CWD, mode, sess, state, p.MCPServers, additionalRoots, sessProvs, sessActive, sessInjected)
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
		s.replaySessionState(as.id, state)
	}
	return postReplyResult{
		result:     s.sessionResult(as),
		afterReply: func() { s.emitAvailableCommands(as.id) },
	}, nil
}

func (s *Server) replaySessionState(sessionID string, state *session.ReplayedState) {
	for _, m := range state.AllMessages {
		switch m.Role {
		case llm.RoleUser:
			if txt := m.PlainText(); txt != "" {
				_ = s.transport.Notify("session/update", SessionUpdateParams{
					SessionID: sessionID,
					Update: map[string]any{
						"sessionUpdate": "user_message_chunk",
						"content":       map[string]any{"type": "text", "text": txt},
					},
				})
			}
			for _, b := range m.Content {
				if b.Type != "image" {
					continue
				}
				content := map[string]any{"type": "image"}
				if b.MIMEType != "" {
					content["mimeType"] = b.MIMEType
				}
				if b.ImageData != "" {
					content["data"] = b.ImageData
				} else if b.ImageURL != "" {
					content["uri"] = b.ImageURL
				}
				_ = s.transport.Notify("session/update", SessionUpdateParams{
					SessionID: sessionID,
					Update: map[string]any{
						"sessionUpdate": "user_message_chunk",
						"content":       content,
					},
				})
			}
		case llm.RoleAssistant:
			for _, b := range m.Content {
				switch b.Type {
				case "thinking":
					if b.Text != "" {
						_ = s.transport.Notify("session/update", SessionUpdateParams{
							SessionID: sessionID,
							Update: map[string]any{
								"sessionUpdate": "agent_thought_chunk",
								"content":       map[string]any{"type": "text", "text": b.Text},
							},
						})
					}
				case "text":
					if b.Text != "" {
						_ = s.transport.Notify("session/update", SessionUpdateParams{
							SessionID: sessionID,
							Update: map[string]any{
								"sessionUpdate": "agent_message_chunk",
								"content":       map[string]any{"type": "text", "text": b.Text},
							},
						})
					}
				case "tool_use":
					u := map[string]any{
						"sessionUpdate": "tool_call",
						"toolCallId":    b.ToolCallID,
						"title":         b.ToolName,
						"kind":          toolKindForTool(b.ToolName),
						"status":        "completed",
					}
					if raw := parseRawJSON(b.Arguments); raw != nil {
						u["rawInput"] = raw
					}
					_ = s.transport.Notify("session/update", SessionUpdateParams{
						SessionID: sessionID,
						Update:    u,
					})
				}
			}
		case llm.RoleTool:
			for _, b := range m.Content {
				if b.Type != "tool_result" {
					continue
				}
				status := "completed"
				if b.IsError {
					status = "failed"
				}
				_ = s.transport.Notify("session/update", SessionUpdateParams{
					SessionID: sessionID,
					Update: map[string]any{
						"sessionUpdate": "tool_call_update",
						"toolCallId":    b.ToolCallID,
						"status":        status,
						"rawOutput":     b.Text,
						"content":       []map[string]any{{"type": "content", "content": map[string]any{"type": "text", "text": b.Text}}},
					},
				})
			}
		}
	}
	if len(state.Todos) > 0 {
		entries := make([]map[string]any, 0, len(state.Todos))
		for _, it := range state.Todos {
			entries = append(entries, map[string]any{
				"content":  it.Content,
				"priority": "medium",
				"status":   it.Status,
			})
		}
		_ = s.transport.Notify("session/update", SessionUpdateParams{
			SessionID: sessionID,
			Update: map[string]any{
				"sessionUpdate": "plan",
				"entries":       entries,
			},
		})
	}
}

func (s *Server) emitAvailableCommands(sessionID string) {
	_ = s.transport.Notify("session/update", SessionUpdateParams{
		SessionID: sessionID,
		Update: map[string]any{
			"sessionUpdate": "available_commands_update",
			"availableCommands": []map[string]any{
				{"name": "compact", "description": "Summarize earlier conversation history to free context"},
				{"name": "undo", "description": "Restore the workspace to the latest git checkpoint"},
				{"name": "diff", "description": "Show current git diff summary"},
				{"name": "status", "description": "Show session, model, context usage, skills, and cache metrics"},
				{"name": "skills", "description": "List or reload discovered skills (/skills [reload])"},
			},
		},
	})
}

func (s *Server) emitCurrentModeUpdate(sessionID, modeID string) {
	_ = s.transport.Notify("session/update", SessionUpdateParams{
		SessionID: sessionID,
		Update: map[string]any{
			"sessionUpdate": "current_mode_update",
			"currentModeId": modeID,
		},
	})
}

func (s *Server) emitConfigOptionUpdate(as *acpSession) {
	_ = s.transport.Notify("session/update", SessionUpdateParams{
		SessionID: as.id,
		Update: map[string]any{
			"sessionUpdate": "config_option_update",
			"configOptions": s.sessionConfigOptions(as),
			"_meta":         s.sessionMeta(as),
		},
	})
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
	if s.isPlanModeLocked() && p.ModeID != "plan" {
		return nil, &RPCError{Code: ErrCodeInvalidParams, Message: "mode is locked to plan by read_only server policy"}
	}
	as.engine.SetMode(p.ModeID)
	s.emitCurrentModeUpdate(as.id, p.ModeID)
	s.emitConfigOptionUpdate(as)
	return map[string]any{}, nil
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
	case "mode":
		if p.Value != "build" && p.Value != "plan" {
			return nil, &RPCError{Code: ErrCodeInvalidParams, Message: "mode must be 'build' or 'plan'"}
		}
		if s.isPlanModeLocked() && p.Value != "plan" {
			return nil, &RPCError{Code: ErrCodeInvalidParams, Message: "mode is locked to plan by read_only server policy"}
		}
		as.engine.SetMode(p.Value)
		s.emitCurrentModeUpdate(as.id, p.Value)
	case "permission_mode":
		switch permission.Mode(p.Value) {
		case permission.ModeReadOnly, permission.ModeAsk, permission.ModeFullAuto:
			if s.isReadOnlyLocked() && permission.Mode(p.Value) != permission.ModeReadOnly {
				return nil, &RPCError{Code: ErrCodeInvalidParams, Message: "permission_mode is locked to read_only by server policy"}
			}
			as.engine.SetPermissionMode(permission.Mode(p.Value))
		default:
			return nil, &RPCError{Code: ErrCodeInvalidParams, Message: "invalid permission_mode"}
		}
	case "effort":
		activePC := s.activeProviderConfig(as)
		normEffort := strings.ToLower(strings.TrimSpace(p.Value))
		if len(activePC.Capabilities().ReasoningEffort) == 0 && normEffort != "" && normEffort != "default" && normEffort != "off" {
			return nil, &RPCError{
				Code:    ErrCodeInvalidParams,
				Message: fmt.Sprintf("reasoning effort is not adjustable for provider %q (%s)", activePC.Name, activePC.EffectiveType()),
			}
		}
		if !as.engine.SetReasoningEffort(p.Value) {
			return nil, &RPCError{Code: ErrCodeInvalidParams, Message: "invalid effort value"}
		}
	case "model":
		val := strings.TrimSpace(p.Value)
		if val == "" {
			return nil, &RPCError{Code: ErrCodeInvalidParams, Message: "model value must not be empty"}
		}
		as.engine.SetModel(val)
		activeProv := as.getActiveProvider()
		if s.cfg.ProviderFactory == nil && activeProv != "" {
			if _, ok := as.providers[activeProv]; ok {
				tempCfg := config.Config{Providers: as.providers, DefaultProvider: activeProv}
				resolved, _ := tempCfg.ResolveProvider(activeProv, val)
				as.engine.SetProvider(llm.NewProvider(resolved))
				as.engine.SetReasoningEffort(resolved.ReasoningEffort)
			}
		}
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
			as.setActiveProvider(name)
		} else {
			tempCfg := config.Config{Providers: as.providers, DefaultProvider: name}
			if pcfg, matched := tempCfg.ResolveProvider(name, ""); matched {
				newProv = llm.NewProvider(pcfg)
				as.setActiveProvider(pcfg.Name)
				if pcfg.Model != "" {
					as.engine.SetModel(pcfg.Model)
				}
				as.engine.SetReasoningEffort(pcfg.ReasoningEffort)
			} else {
				defModel := config.DefaultModelForType(name)
				if defModel == "" {
					defModel = as.engine.Model()
				}
				newProv = buildProviderForName(s.cfg.Config.Provider, name, defModel)
				as.setActiveProvider(name)
				if defModel != "" {
					as.engine.SetModel(defModel)
				}
				as.engine.SetReasoningEffort("")
			}
		}
		as.engine.SetProvider(newProv)
	default:
		return nil, &RPCError{Code: ErrCodeInvalidParams, Message: "unsupported configId: " + p.ConfigID}
	}
	opts := s.sessionConfigOptions(as)
	s.emitConfigOptionUpdate(as)
	return SetConfigOptionResult{ConfigOptions: opts, Meta: s.sessionMeta(as)}, nil
}

func isOpenAIVendor(name string) bool {
	switch name {
	case "openai", "openai-responses", "responses":
		return true
	default:
		return false
	}
}

func resolveProviderConfig(baseCfg config.ProviderConfig, name, model string) config.ProviderConfig {
	norm := strings.ToLower(strings.TrimSpace(name))
	pcfg := baseCfg
	pcfg.Name = norm
	pcfg.Model = model

	baseNorm := strings.ToLower(strings.TrimSpace(baseCfg.Name))
	if norm != baseNorm {
		sameOpenAIVendor := isOpenAIVendor(norm) && isOpenAIVendor(baseNorm)
		if !sameOpenAIVendor {
			pcfg.APIKey = ""
		}
		switch norm {
		case "anthropic", "claude":
			pcfg.BaseURL = "https://api.anthropic.com"
			if v := strings.TrimSpace(os.Getenv("ANTHROPIC_API_KEY")); v != "" {
				pcfg.APIKey = v
			} else if v := strings.TrimSpace(os.Getenv("WORKORCH_API_KEY")); v != "" {
				pcfg.APIKey = v
			}
		case "gemini", "google":
			pcfg.BaseURL = "https://generativelanguage.googleapis.com"
			if v := strings.TrimSpace(os.Getenv("GEMINI_API_KEY")); v != "" {
				pcfg.APIKey = v
			} else if v := strings.TrimSpace(os.Getenv("WORKORCH_API_KEY")); v != "" {
				pcfg.APIKey = v
			}
		case "deepseek":
			pcfg.BaseURL = "https://api.deepseek.com/v1"
			if v := strings.TrimSpace(os.Getenv("DEEPSEEK_API_KEY")); v != "" {
				pcfg.APIKey = v
			} else if v := strings.TrimSpace(os.Getenv("WORKORCH_API_KEY")); v != "" {
				pcfg.APIKey = v
			}
		case "openai", "openai-responses", "responses":
			if !sameOpenAIVendor || strings.TrimSpace(pcfg.BaseURL) == "" {
				pcfg.BaseURL = "https://api.openai.com/v1"
			}
			if !sameOpenAIVendor {
				if v := strings.TrimSpace(os.Getenv("OPENAI_API_KEY")); v != "" {
					pcfg.APIKey = v
				} else if v := strings.TrimSpace(os.Getenv("WORKORCH_API_KEY")); v != "" {
					pcfg.APIKey = v
				}
			}
		}
	}
	return pcfg
}

func buildProviderForName(baseCfg config.ProviderConfig, name, model string) llm.Provider {
	return llm.NewProvider(resolveProviderConfig(baseCfg, name, model))
}

func extractPromptBlocks(blocks []PromptContentBlock) ([]llm.ContentBlock, string) {
	var out []llm.ContentBlock
	var textParts strings.Builder
	appendText := func(s string) {
		if s == "" {
			return
		}
		if textParts.Len() > 0 {
			textParts.WriteByte('\n')
		}
		textParts.WriteString(s)
		if len(out) > 0 && out[len(out)-1].Type == "text" {
			out[len(out)-1].Text += "\n" + s
		} else {
			out = append(out, llm.ContentBlock{Type: "text", Text: s})
		}
	}
	for _, b := range blocks {
		switch b.Type {
		case "", "text":
			appendText(b.Text)
		case "image":
			if d := strings.TrimSpace(b.Data); d != "" {
				mime := strings.TrimSpace(b.MIMEType)
				if mime == "" {
					mime = "image/png"
				}
				out = append(out, llm.ContentBlock{
					Type:        "image",
					MIMEType:    mime,
					ImageData:   d,
					ImageDetail: strings.TrimSpace(b.Detail),
				})
			} else if u := strings.TrimSpace(b.URI); u != "" {
				out = append(out, llm.ContentBlock{
					Type:        "image",
					MIMEType:    strings.TrimSpace(b.MIMEType),
					ImageURL:    u,
					ImageDetail: strings.TrimSpace(b.Detail),
				})
			}
		case "resource":
			if b.Resource != nil && b.Resource.Text != "" {
				appendText(fmt.Sprintf("[Resource: %s]\n%s", b.Resource.URI, b.Resource.Text))
			}
		case "resource_link":
			if b.URI == "" {
				continue
			}
			label := b.Name
			if label == "" {
				label = b.Title
			}
			if label == "" {
				label = b.URI
			}
			line := fmt.Sprintf("[Resource Link: %s (%s)]", label, b.URI)
			if b.Description != "" {
				line += " - " + b.Description
			}
			appendText(line)
		}
	}
	return out, textParts.String()
}

func extractPromptText(blocks []PromptContentBlock) string {
	_, txt := extractPromptBlocks(blocks)
	return txt
}

func mapACPStopReason(reason string) string {
	switch reason {
	case "end_turn":
		return "end_turn"
	case "max_tokens":
		return "max_tokens"
	case "paused_max_loop":
		return "max_turn_requests"
	case "cancelled":
		return "cancelled"
	case "refusal":
		return "refusal"
	default:
		return "end_turn"
	}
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

	contentBlocks, promptText := extractPromptBlocks(p.Prompt)
	trimmed := strings.TrimSpace(promptText)
	hasImage := false
	for _, b := range contentBlocks {
		if b.Type == "image" {
			hasImage = true
			break
		}
	}
	if len(contentBlocks) == 0 || (!hasImage && trimmed == "") {
		return nil, &RPCError{Code: ErrCodeInvalidParams, Message: "prompt must contain at least one supported content block"}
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

	if !hasImage && trimmed != "" {
		if out, handled, err := s.tryHandleSlashCommand(turnCtx, as, trimmed); handled {
			if err != nil {
				if turnCtx.Err() != nil {
					return SessionPromptResult{StopReason: "cancelled"}, nil
				}
				_ = s.emitAgentText(as.id, "Error: "+err.Error())
			} else if out != "" {
				_ = s.emitAgentText(as.id, out)
			}
			return SessionPromptResult{StopReason: "end_turn"}, nil
		}
	}

	res, err := as.engine.RunTurnBlocks(turnCtx, contentBlocks)
	if err != nil {
		if res.StopReason == "cancelled" || turnCtx.Err() != nil {
			return SessionPromptResult{StopReason: "cancelled"}, nil
		}
		return nil, &RPCError{Code: ErrCodeInternalError, Message: err.Error()}
	}
	return SessionPromptResult{StopReason: mapACPStopReason(res.StopReason)}, nil
}

func (s *Server) handleSessionSteering(params json.RawMessage) (any, *RPCError) {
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
	as.turnMu.Lock()
	active := as.cancelTurn != nil
	as.turnMu.Unlock()
	if !active {
		return nil, &RPCError{Code: ErrCodeInvalidRequest, Message: "no active prompt turn"}
	}
	promptText := strings.TrimSpace(extractPromptText(p.Prompt))
	if promptText == "" {
		return nil, &RPCError{Code: ErrCodeInvalidParams, Message: "prompt must contain at least one supported content block"}
	}
	as.turnMu.Lock()
	active = as.cancelTurn != nil
	if active {
		as.engine.EnqueueInput(promptText)
	}
	as.turnMu.Unlock()
	if !active {
		return nil, &RPCError{Code: ErrCodeInvalidRequest, Message: "no active prompt turn"}
	}
	return map[string]any{"accepted": true}, nil
}

func (s *Server) emitAgentText(sessionID, text string) error {
	return s.transport.Notify("session/update", SessionUpdateParams{
		SessionID: sessionID,
		Update: map[string]any{
			"sessionUpdate": "agent_message_chunk",
			"content":       map[string]any{"type": "text", "text": text},
		},
	})
}

func (s *Server) tryHandleSlashCommand(ctx context.Context, as *acpSession, trimmed string) (string, bool, error) {
	if !strings.HasPrefix(trimmed, "/") {
		return "", false, nil
	}
	cmd := strings.Fields(trimmed)[0]
	switch cmd {
	case "/compact":
		summary, err := as.engine.Compact(ctx)
		if err != nil {
			return "", true, err
		}
		return "Compacted context:\n" + summary, true, nil
	case "/undo":
		if as.engine.PermissionMode() == permission.ModeReadOnly || as.engine.Mode() == "plan" {
			return "", true, fmt.Errorf("undo is disabled in read-only / plan mode")
		}
		hash, err := as.engine.Undo(ctx)
		if err != nil {
			return "", true, err
		}
		return "Restored checkpoint " + hash, true, nil
	case "/diff":
		statOut, err := exec.CommandContext(ctx, "git", "-C", as.cwd, "diff", "--stat").CombinedOutput()
		if err != nil {
			return "", true, fmt.Errorf("git diff failed: %v", err)
		}
		diffOut, _ := exec.CommandContext(ctx, "git", "-C", as.cwd, "diff").Output()
		summary := strings.TrimSpace(string(statOut))
		if summary == "" {
			return "Working tree clean (no unstaged changes).", true, nil
		}
		diffStr := string(diffOut)
		if len(diffStr) > 16*1024 {
			diffStr = diffStr[:16*1024] + "\n... [diff truncated]\n"
		}
		if diffStr != "" {
			return summary + "\n\n```diff\n" + diffStr + "\n```", true, nil
		}
		return summary, true, nil
	case "/status":
		tr := as.engine.TraceSummary()
		used, win := as.engine.ContextUsage()
		ctxInfo := fmt.Sprintf("%d", used)
		if win > 0 {
			ctxInfo = fmt.Sprintf("%d/%d (%.0f%%)", used, win, float64(used)*100/float64(win))
		}
		effort := as.engine.ReasoningEffort()
		if effort == "" {
			effort = "default"
		}
		sessLine := as.id
		if !as.engine.SessionPersisted() {
			sessLine += " (unsaved)"
		}
		skills := as.engine.Skills()
		skillsLine := "0"
		if len(skills) > 0 {
			names := make([]string, 0, len(skills))
			for _, sk := range skills {
				names = append(names, sk.Name)
			}
			skillsLine = fmt.Sprintf("%d (%s)", len(skills), strings.Join(names, ", "))
		}
		return fmt.Sprintf(
			"session: %s\ncwd: %s\nmode: %s\npermission: %s\nprovider: %s\nmodel: %s\neffort: %s\ncontext: %s\nsteps: %d · tool_calls: %d · cache_hit: %.1f%%\nskills: %s",
			sessLine,
			as.cwd,
			as.engine.Mode(),
			as.engine.PermissionMode(),
			as.engine.ProviderName(),
			as.engine.Model(),
			effort,
			ctxInfo,
			tr.Steps,
			tr.ToolCalls,
			tr.CacheHitRate()*100,
			skillsLine,
		), true, nil
	case "/skills":
		fields := strings.Fields(trimmed)
		sub := ""
		if len(fields) > 1 {
			sub = strings.ToLower(fields[1])
		}
		switch sub {
		case "", "list":
			skills := as.engine.Skills()
			if len(skills) == 0 {
				return "No skills discovered.", true, nil
			}
			lines := make([]string, 0, len(skills)+1)
			lines = append(lines, fmt.Sprintf("Skills (%d):", len(skills)))
			for _, sk := range skills {
				var tags []string
				if sk.Scope != "" {
					tags = append(tags, string(sk.Scope))
				}
				if sk.Version != "" {
					tags = append(tags, "v"+sk.Version)
				}
				meta := ""
				if len(tags) > 0 {
					meta = " [" + strings.Join(tags, ", ") + "]"
				}
				if sk.Description != "" {
					lines = append(lines, fmt.Sprintf("  - %s%s (%s): %s", sk.Name, meta, sk.Path, sk.Description))
				} else {
					lines = append(lines, fmt.Sprintf("  - %s%s (%s)", sk.Name, meta, sk.Path))
				}
			}
			return strings.Join(lines, "\n"), true, nil
		case "reload":
			skills := config.DiscoverSkillsWithRoots(as.cwd, as.allowedRoots, s.cfg.Config.DeniedPaths)
			if as.fence != nil {
				as.fence.SetReadOnlyRoots(config.SkillReadOnlyRoots(skills))
			}
			as.engine.SetSkills(skills)
			s.emitConfigOptionUpdate(as)
			if len(skills) == 0 {
				return "Reloaded skills: 0 discovered.", true, nil
			}
			names := make([]string, 0, len(skills))
			for _, sk := range skills {
				names = append(names, sk.Name)
			}
			return fmt.Sprintf("Reloaded skills: %d (%s)", len(skills), strings.Join(names, ", ")), true, nil
		default:
			return "", true, fmt.Errorf("unknown /skills subcommand %q (usage: /skills [list|reload])", sub)
		}
	default:
		return "", false, nil
	}
}

func availableModes() []ModeInfo {
	return []ModeInfo{
		{ID: "build", Name: "Build", Description: "Inspect, edit, and run commands"},
		{ID: "plan", Name: "Plan", Description: "Read-only planning mode"},
	}
}

func (s *Server) baselineProvidersLocked() map[string]config.ProviderConfig {
	out := make(map[string]config.ProviderConfig, len(s.cfg.Config.Providers)+len(s.initProviders)+1)
	for k, v := range s.cfg.Config.Providers {
		out[k] = v
	}
	if startupName := strings.TrimSpace(s.cfg.Config.Provider.Name); startupName != "" {
		if _, exists := out[startupName]; !exists {
			out[startupName] = s.cfg.Config.Provider
		}
	}
	for k, v := range s.initProviders {
		out[k] = v
	}
	return out
}

func buildProviderDescriptor(pc config.ProviderConfig) ProviderDescriptor {
	ids := mergeUniqueStrings([]string{pc.Model}, pc.ModelIDs())
	models := make([]ModelDescriptor, 0, len(ids))
	for _, id := range ids {
		eff := pc.ApplyModel(id)
		models = append(models, ModelDescriptor{
			ID:              id,
			ContextWindow:   eff.ContextWindow,
			MaxTokens:       eff.MaxTokens,
			ReasoningEffort: eff.ReasoningEffort,
		})
	}
	return ProviderDescriptor{
		Name:         pc.Name,
		DefaultModel: pc.Model,
		Models:       models,
		Capabilities: pc.Capabilities(),
	}
}

func buildProviderDescriptors(provs map[string]config.ProviderConfig, preferred string) []ProviderDescriptor {
	if len(provs) == 0 {
		return nil
	}
	keys := make([]string, 0, len(provs))
	preferred = strings.TrimSpace(preferred)
	if preferred != "" {
		if _, ok := provs[preferred]; ok {
			keys = append(keys, preferred)
		}
	}
	rest := make([]string, 0, len(provs))
	for k := range provs {
		if k == preferred {
			continue
		}
		rest = append(rest, k)
	}
	sort.Strings(rest)
	keys = append(keys, rest...)
	out := make([]ProviderDescriptor, 0, len(keys))
	for _, k := range keys {
		pc := provs[k]
		if strings.TrimSpace(pc.Name) == "" {
			pc.Name = k
		}
		out = append(out, buildProviderDescriptor(pc))
	}
	return out
}

func (s *Server) activeProviderBaseConfig(as *acpSession) config.ProviderConfig {
	curProv := strings.TrimSpace(as.engine.ProviderName())
	activeProv := as.getActiveProvider()
	var pc config.ProviderConfig
	var found bool
	if activeProv != "" {
		pc, found = as.providers[activeProv]
	}
	if !found && curProv != "" {
		pc, found = as.providers[curProv]
	}
	if !found {
		name := activeProv
		if name == "" {
			name = curProv
		}
		cw := config.DefaultContextWindow
		if p := as.engine.Provider(); p != nil && p.ContextWindow() > 0 {
			cw = p.ContextWindow()
		}
		pc = config.ProviderConfig{
			Name:          name,
			Type:          name,
			Model:         strings.TrimSpace(as.engine.Model()),
			ContextWindow: cw,
			MaxTokens:     config.DefaultMaxTokens,
		}
	}
	if strings.TrimSpace(pc.Name) == "" {
		if activeProv != "" {
			pc.Name = activeProv
		} else {
			pc.Name = curProv
		}
	}
	return pc
}

func (s *Server) activeProviderConfig(as *acpSession) config.ProviderConfig {
	return s.activeProviderBaseConfig(as).ApplyModel(strings.TrimSpace(as.engine.Model()))
}

func formatTokenCount(n int) string {
	if n <= 0 {
		return ""
	}
	if n >= 1000 && n%1000 == 0 {
		return fmt.Sprintf("%dk", n/1000)
	}
	return fmt.Sprintf("%d", n)
}

func formatProviderDescription(pc config.ProviderConfig) string {
	caps := pc.Capabilities()
	parts := []string{caps.Protocol}
	if m := strings.TrimSpace(pc.Model); m != "" {
		parts = append(parts, m)
	}
	var tags []string
	if len(caps.ReasoningEffort) > 0 {
		tags = append(tags, "effort")
	}
	if caps.ImageInput {
		tags = append(tags, "image")
	}
	if caps.PromptCache {
		tags = append(tags, "cache")
	}
	if caps.WebSearch {
		tags = append(tags, "web_search")
	}
	if caps.ReadURL {
		tags = append(tags, "read_url")
	}
	if caps.StrictTools {
		tags = append(tags, "strict_tools")
	}
	if caps.AutoTitle {
		tags = append(tags, "auto_title")
	}
	if caps.SafetyCheck != "" {
		tags = append(tags, "safety="+caps.SafetyCheck)
	}
	if len(tags) > 0 {
		parts = append(parts, strings.Join(tags, ", "))
	}
	return strings.Join(parts, " · ")
}

func formatModelDescription(pc config.ProviderConfig, modelID string) string {
	eff := pc.ApplyModel(modelID)
	var parts []string
	if cw := formatTokenCount(eff.ContextWindow); cw != "" {
		parts = append(parts, "ctx "+cw)
	}
	if mt := formatTokenCount(eff.MaxTokens); mt != "" {
		parts = append(parts, "max "+mt)
	}
	if re := strings.TrimSpace(eff.ReasoningEffort); re != "" {
		parts = append(parts, "effort="+re)
	}
	return strings.Join(parts, " · ")
}

func effortOptionValues(levels []string) []ConfigOptionValue {
	if len(levels) == 0 {
		return nil
	}
	labels := map[string]string{
		"none":   "None (Disable thinking)",
		"low":    "Low",
		"medium": "Medium",
		"high":   "High",
		"max":    "Max",
	}
	opts := make([]ConfigOptionValue, 0, len(levels)+1)
	opts = append(opts, ConfigOptionValue{Value: "default", Name: "Default"})
	for _, lv := range levels {
		label := labels[lv]
		if label == "" {
			label = lv
		}
		opts = append(opts, ConfigOptionValue{Value: lv, Name: label})
	}
	return opts
}

func buildSkillDescriptors(skills []config.Skill) []SkillDescriptor {
	out := make([]SkillDescriptor, 0, len(skills))
	for _, sk := range skills {
		out = append(out, SkillDescriptor{
			Name:        sk.Name,
			Description: sk.Description,
			Version:     sk.Version,
			Scope:       string(sk.Scope),
			Path:        sk.Path,
		})
	}
	return out
}

func (s *Server) sessionMeta(as *acpSession) map[string]any {
	activePC := s.activeProviderConfig(as)
	provs := make(map[string]config.ProviderConfig, len(as.providers)+1)
	for k, v := range as.providers {
		provs[k] = v
	}
	if activePC.Name != "" {
		if _, ok := provs[activePC.Name]; !ok {
			provs[activePC.Name] = activePC
		}
	}
	return map[string]any{
		"activeProvider": activePC.Name,
		"activeModel":    as.engine.Model(),
		"capabilities":   activePC.Capabilities(),
		"providers":      buildProviderDescriptors(provs, activePC.Name),
		"skills":         buildSkillDescriptors(as.engine.Skills()),
	}
}

func (s *Server) sessionConfigOptions(as *acpSession) []ConfigOption {
	effort := as.engine.ReasoningEffort()
	if effort == "" {
		effort = "default"
	}

	activeProv := as.getActiveProvider()
	curProvider := as.engine.ProviderName()
	if curProvider == "" {
		curProvider = activeProv
	}
	baseActivePC := s.activeProviderBaseConfig(as)
	activePC := baseActivePC.ApplyModel(strings.TrimSpace(as.engine.Model()))
	provChoices := make([]string, 0, len(as.providers)+len(config.KnownProviderTypes())+1)
	seenProv := make(map[string]bool)
	addProv := func(name string) {
		name = strings.TrimSpace(name)
		if name == "" || seenProv[name] {
			return
		}
		seenProv[name] = true
		provChoices = append(provChoices, name)
	}
	addProv(curProvider)
	addProv(activeProv)
	if len(as.providers) > 0 {
		keys := make([]string, 0, len(as.providers))
		for k := range as.providers {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			addProv(k)
		}
	}
	for _, p := range config.KnownProviderTypes() {
		addProv(p)
	}
	provOpts := make([]ConfigOptionValue, 0, len(provChoices))
	for _, p := range provChoices {
		pc, ok := as.providers[p]
		if !ok {
			pc = config.ProviderConfig{Name: p, Type: p}
		} else if strings.TrimSpace(pc.Name) == "" {
			pc.Name = p
		}
		provOpts = append(provOpts, ConfigOptionValue{
			Value:       p,
			Name:        p,
			Description: formatProviderDescription(pc),
		})
	}

	curModel := as.engine.Model()
	var defaultModel string
	var configuredModels []string
	if pc, ok := as.providers[activeProv]; ok {
		defaultModel = pc.Model
		configuredModels = pc.ModelIDs()
	} else if strings.EqualFold(activeProv, s.cfg.Config.Provider.Name) {
		defaultModel = s.cfg.Config.Provider.Model
		configuredModels = s.cfg.Config.Provider.ModelIDs()
	} else {
		defaultModel = config.DefaultModelForType(activeProv)
	}
	modelList := mergeUniqueStrings(
		[]string{curModel, defaultModel},
		configuredModels,
	)
	modelOpts := make([]ConfigOptionValue, 0, len(modelList))
	for _, m := range modelList {
		modelOpts = append(modelOpts, ConfigOptionValue{
			Value:       m,
			Name:        m,
			Description: formatModelDescription(baseActivePC, m),
		})
	}

	opts := []ConfigOption{
		{
			ID:           "mode",
			Name:         "Session Mode",
			Category:     "mode",
			Type:         "select",
			CurrentValue: as.engine.Mode(),
			Options: []ConfigOptionValue{
				{Value: "build", Name: "Build", Description: "Inspect, edit, and run commands"},
				{Value: "plan", Name: "Plan", Description: "Read-only planning mode"},
			},
		},
		{
			ID:           "permission_mode",
			Name:         "Permission Mode",
			Type:         "select",
			CurrentValue: string(as.engine.PermissionMode()),
			Options: []ConfigOptionValue{
				{Value: "read_only", Name: "Read Only", Description: "Allow read-only in-workspace tools only"},
				{Value: "ask", Name: "Ask", Description: "Prompt before writes, shell commands, or external paths"},
				{Value: "full_auto", Name: "Full Auto", Description: "Auto-approve in-workspace mutations"},
			},
		},
	}
	if effortVals := effortOptionValues(activePC.Capabilities().ReasoningEffort); len(effortVals) > 0 {
		opts = append(opts, ConfigOption{
			ID:           "effort",
			Name:         "Reasoning Effort",
			Category:     "thought_level",
			Type:         "select",
			CurrentValue: effort,
			Options:      effortVals,
		})
	}
	opts = append(opts,
		ConfigOption{
			ID:           "provider",
			Name:         "Provider",
			Type:         "select",
			CurrentValue: curProvider,
			Options:      provOpts,
		},
		ConfigOption{
			ID:           "model",
			Name:         "Model",
			Category:     "model",
			Type:         "select",
			CurrentValue: curModel,
			Options:      modelOpts,
		},
	)
	return opts
}

func (s *Server) sessionResult(as *acpSession) SessionResult {
	return SessionResult{
		SessionID: as.id,
		Modes: &SessionModeState{
			CurrentModeID:  as.engine.Mode(),
			AvailableModes: availableModes(),
		},
		ConfigOptions: s.sessionConfigOptions(as),
		Meta:          s.sessionMeta(as),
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
