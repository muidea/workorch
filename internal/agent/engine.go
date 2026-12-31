package agent

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/muidea/workorch/internal/config"
	"github.com/muidea/workorch/internal/llm"
	"github.com/muidea/workorch/internal/permission"
	"github.com/muidea/workorch/internal/session"
	"github.com/muidea/workorch/internal/tools"
)

const DefaultMaxLoopCount = 40

// Options configures a single-core synchronous ReAct Engine.
type Options struct {
	CWD          string
	Model        string
	Mode         string // "build" | "plan"
	MaxLoopCount int
	Rules        []config.RuleDoc
	Skills       []config.Skill
	SysOverride  string
	SysAppend    string
	Provider     llm.Provider
	Registry     *tools.ToolRegistry
	Gate         *permission.Gate
	Session      *session.Session
	InitialState *session.ReplayedState
	Checkpointer session.Checkpointer
	Sink         EventSink
	Reasoning    string
}

// Engine executes the synchronous ReAct loop shared by TUI, -p headless, and ACP v1.
type Engine struct {
	cwd         string
	model       string
	rules       []config.RuleDoc
	skills      []config.Skill
	sysOverride string
	sysAppend   string
	reasoning   string

	provider     llm.Provider
	registry     *tools.ToolRegistry
	gate         *permission.Gate
	sess         *session.Session
	checkpointer session.Checkpointer
	sink         EventSink

	mu                sync.Mutex
	mode              string
	effectiveMode     string
	pendingModeNotice string
	maxLoopCount      int
	systemPrompt      string
	messages          []llm.Message
	queuedInputs      []string
	todos             []session.TodoItem
	checkpoints       []session.CheckpointPayload
	trace             session.TraceSummary
	turnIndex         int
	metaEmitted       bool
	lastPromptTokens  int
	sessionID         string
}

func computePromptCacheKey(cwd, model, fallbackSID string) string {
	if cwd == "" && model == "" {
		return fallbackSID
	}
	sum := sha256.Sum256([]byte(cwd + "\x00" + model))
	return "workorch-" + hex.EncodeToString(sum[:8])
}

func (e *Engine) promptCacheKeyLocked() string {
	return computePromptCacheKey(e.cwd, e.model, e.sessionID)
}

// NewEngine constructs an Engine from Options.
func NewEngine(opts Options) *Engine {
	mode := opts.Mode
	if mode != "plan" {
		mode = "build"
	}
	maxLoop := opts.MaxLoopCount
	if maxLoop <= 0 {
		maxLoop = DefaultMaxLoopCount
	}
	sink := opts.Sink
	if sink == nil {
		sink = NoopEventSink{}
	}
	gate := opts.Gate
	if gate == nil {
		gate = permission.NewGate(permission.ModeAsk, permission.DenyApprover{})
	}
	sid := ""
	if opts.Session != nil {
		sid = opts.Session.ID
	}
	e := &Engine{
		cwd:          opts.CWD,
		model:        opts.Model,
		rules:        opts.Rules,
		skills:       opts.Skills,
		sysOverride:  opts.SysOverride,
		sysAppend:    opts.SysAppend,
		reasoning:    opts.Reasoning,
		provider:     opts.Provider,
		registry:     opts.Registry,
		gate:         gate,
		sess:         opts.Session,
		checkpointer: opts.Checkpointer,
		sink:         sink,
		mode:         mode,
		maxLoopCount: maxLoop,
		sessionID:    sid,
	}
	e.rebuildSystemPromptLocked()
	if opts.InitialState != nil {
		e.messages = append([]llm.Message(nil), opts.InitialState.ActiveMessages...)
		e.todos = append([]session.TodoItem(nil), opts.InitialState.Todos...)
		e.checkpoints = append([]session.CheckpointPayload(nil), opts.InitialState.Checkpoints...)
		e.trace = opts.InitialState.Trace
	}
	return e
}

func (e *Engine) rebuildSystemPromptLocked() {
	e.systemPrompt = BuildSystemPrompt(SystemPromptOptions{
		CWD:      e.cwd,
		Mode:     e.mode,
		Rules:    e.rules,
		Skills:   e.skills,
		Override: e.sysOverride,
		Append:   e.sysAppend,
	})
	e.effectiveMode = e.mode
}

func (e *Engine) systemPromptLocked() string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.systemPrompt
}

// SessionID returns the attached session ID (if any).
func (e *Engine) SessionID() string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.sessionID
}

// SessionPersisted reports whether the attached session has been persisted to disk.
func (e *Engine) SessionPersisted() bool {
	e.mu.Lock()
	sess := e.sess
	e.mu.Unlock()
	return sess != nil && sess.Persisted()
}

// SessionPath returns the JSONL file path of the attached session (if persisted).
func (e *Engine) SessionPath() string {
	e.mu.Lock()
	sess := e.sess
	e.mu.Unlock()
	if sess == nil || !sess.Persisted() {
		return ""
	}
	return sess.Path
}

// CloseSession closes the currently attached session handle (if any).
func (e *Engine) CloseSession() error {
	e.mu.Lock()
	sess := e.sess
	e.mu.Unlock()
	if sess == nil {
		return nil
	}
	return sess.Close()
}

// ReasoningEffort returns the configured reasoning effort level.
func (e *Engine) ReasoningEffort() string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.reasoning
}

// SetReasoningEffort updates the reasoning effort level ("none", "low", "medium", "high", "max", or ""/"off"/"default" to clear).
// Returns false if effort is not a recognized value.
func (e *Engine) SetReasoningEffort(effort string) bool {
	norm := strings.ToLower(strings.TrimSpace(effort))
	switch norm {
	case "", "off", "default":
		norm = ""
	case "none", "low", "medium", "high", "max":
	default:
		return false
	}
	e.mu.Lock()
	e.reasoning = norm
	e.mu.Unlock()
	return true
}

// Rules returns a snapshot copy of discovered workspace rule documents.
func (e *Engine) Rules() []config.RuleDoc {
	e.mu.Lock()
	defer e.mu.Unlock()
	if len(e.rules) == 0 {
		return nil
	}
	out := make([]config.RuleDoc, len(e.rules))
	copy(out, e.rules)
	return out
}

// Skills returns a snapshot copy of discovered workspace skills.
func (e *Engine) Skills() []config.Skill {
	e.mu.Lock()
	defer e.mu.Unlock()
	if len(e.skills) == 0 {
		return nil
	}
	out := make([]config.Skill, len(e.skills))
	copy(out, e.skills)
	return out
}

// SetSkills replaces the active skill index and rebuilds the system prompt deterministically.
func (e *Engine) SetSkills(skills []config.Skill) {
	var copied []config.Skill
	if len(skills) > 0 {
		copied = make([]config.Skill, len(skills))
		copy(copied, skills)
	}
	e.mu.Lock()
	e.skills = copied
	e.rebuildSystemPromptLocked()
	e.mu.Unlock()
}

// ToolNames returns all registered tool names in sorted order.
func (e *Engine) ToolNames() []string {
	if e.registry == nil {
		return nil
	}
	return e.registry.Names()
}

// Mode returns "build" or "plan".
func (e *Engine) Mode() string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.mode
}

// SetMode switches between "build" and "plan" modes.
// If conversation history already exists, the static system prompt prefix is preserved
// to avoid invalidating the active KV cache, and a compact reminder is prepended to the next user turn.
func (e *Engine) SetMode(mode string) {
	if mode != "plan" {
		mode = "build"
	}
	e.mu.Lock()
	if e.mode == mode {
		e.mu.Unlock()
		return
	}
	e.mode = mode
	if len(e.messages) == 0 {
		e.rebuildSystemPromptLocked()
		e.pendingModeNotice = ""
	} else if mode == e.effectiveMode {
		e.pendingModeNotice = ""
	} else {
		e.pendingModeNotice = mode
	}
	e.mu.Unlock()
}

// SetPermissionMode updates the permission gate mode.
func (e *Engine) SetPermissionMode(mode permission.Mode) {
	e.gate.SetMode(mode)
}

// PermissionMode returns the current permission gate mode.
func (e *Engine) PermissionMode() permission.Mode {
	return e.gate.Mode()
}

// SessionGrants returns sorted snapshots of session-scoped tool and external-directory grants.
func (e *Engine) SessionGrants() (tools []string, dirs []string) {
	return e.gate.SessionGrants()
}

// ResetPermissionGrants clears all cached allow_session grants.
func (e *Engine) ResetPermissionGrants() {
	e.gate.ResetSessionGrants()
}

// SetProvider replaces the active LLM provider safely.
func (e *Engine) SetProvider(p llm.Provider) {
	if p == nil {
		return
	}
	e.mu.Lock()
	e.provider = p
	e.mu.Unlock()
}

// ProviderName returns the active provider's name.
func (e *Engine) ProviderName() string {
	e.mu.Lock()
	p := e.provider
	e.mu.Unlock()
	if p == nil {
		return ""
	}
	return p.Name()
}

// Provider returns the active LLM provider safely.
func (e *Engine) Provider() llm.Provider {
	return e.getProvider()
}

func (e *Engine) getProvider() llm.Provider {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.provider
}

// Messages returns a snapshot copy of the active conversation history.
func (e *Engine) Messages() []llm.Message {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := make([]llm.Message, len(e.messages))
	copy(out, e.messages)
	return out
}

// EmitSessionMeta emits the session_meta event with current session attributes.
func (e *Engine) EmitSessionMeta(ctx context.Context) {
	e.mu.Lock()
	ev := Event{
		Type:      EventSessionMeta,
		SessionID: e.sessionID,
		Mode:      e.mode,
		Model:     e.model,
		CWD:       e.cwd,
	}
	sink := e.sink
	e.metaEmitted = true
	e.mu.Unlock()
	_ = sink.Emit(ctx, ev)
}

// SetModel updates the active model identifier for subsequent requests.
func (e *Engine) SetModel(model string) {
	e.mu.Lock()
	e.model = model
	e.mu.Unlock()
}

// Model returns the active model identifier.
func (e *Engine) Model() string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.model
}

// SetSink replaces the EventSink (useful when wiring TUI program after construction).
func (e *Engine) SetSink(sink EventSink) {
	if sink == nil {
		sink = NoopEventSink{}
	}
	e.mu.Lock()
	e.sink = sink
	e.mu.Unlock()
}

// Todos returns a snapshot copy of the current todo items.
func (e *Engine) Todos() []session.TodoItem {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := make([]session.TodoItem, len(e.todos))
	copy(out, e.todos)
	return out
}

// TraceSummary returns accumulated session metrics.
func (e *Engine) TraceSummary() session.TraceSummary {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.trace
}

// NotifyTodoUpdate persists and emits updated todo items (wired into update_todo_list).
func (e *Engine) NotifyTodoUpdate(items []session.TodoItem) {
	cp := make([]session.TodoItem, len(items))
	copy(cp, items)
	e.mu.Lock()
	e.todos = cp
	sink := e.sink
	sid := e.sessionID
	turnIdx := e.turnIndex
	e.mu.Unlock()

	if e.sess != nil {
		_ = e.sess.Append(session.RecordTodo, cp)
	}
	_ = sink.Emit(context.Background(), Event{
		Type:      EventTodoUpdated,
		SessionID: sid,
		TurnIndex: turnIdx,
		Todos:     cp,
	})
}

// Undo restores the workspace to the latest recorded git checkpoint.
func (e *Engine) Undo(ctx context.Context) (string, error) {
	if e.gate.Mode() == permission.ModeReadOnly {
		return "", fmt.Errorf("undo is disabled in read_only permission mode")
	}
	if e.checkpointer == nil {
		return "", fmt.Errorf("git checkpointing is disabled in this session")
	}
	e.mu.Lock()
	if len(e.checkpoints) == 0 {
		e.mu.Unlock()
		return "", fmt.Errorf("no checkpoints available to undo")
	}
	cp := e.checkpoints[len(e.checkpoints)-1]
	e.checkpoints = e.checkpoints[:len(e.checkpoints)-1]
	e.mu.Unlock()

	if err := e.checkpointer.RestoreCheckpoint(ctx, cp.TreeHash); err != nil {
		return "", err
	}
	return cp.TreeHash, nil
}

// EnqueueInput appends a non-empty follow-up or steering message to the active queue.
// It returns the updated queue length.
func (e *Engine) EnqueueInput(text string) int {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		e.mu.Lock()
		n := len(e.queuedInputs)
		e.mu.Unlock()
		return n
	}
	e.mu.Lock()
	e.queuedInputs = append(e.queuedInputs, trimmed)
	n := len(e.queuedInputs)
	e.mu.Unlock()
	return n
}

// QueuedInputs returns a snapshot copy of pending follow-up inputs.
func (e *Engine) QueuedInputs() []string {
	e.mu.Lock()
	defer e.mu.Unlock()
	if len(e.queuedInputs) == 0 {
		return nil
	}
	out := make([]string, len(e.queuedInputs))
	copy(out, e.queuedInputs)
	return out
}

// DrainQueuedInputs atomically removes and returns all pending follow-up inputs.
func (e *Engine) DrainQueuedInputs() []string {
	e.mu.Lock()
	defer e.mu.Unlock()
	if len(e.queuedInputs) == 0 {
		return nil
	}
	out := e.queuedInputs
	e.queuedInputs = nil
	return out
}

// ClearQueuedInputs removes and returns all pending follow-up inputs.
func (e *Engine) ClearQueuedInputs() []string {
	return e.DrainQueuedInputs()
}

func (e *Engine) consumeModeNotice(userContent string) string {
	e.mu.Lock()
	notice := e.pendingModeNotice
	e.pendingModeNotice = ""
	if notice != "" {
		e.effectiveMode = notice
	}
	e.mu.Unlock()
	if notice == "plan" {
		return "[Mode switched to PLAN (read-only): do not modify files or run mutating commands.]\n\n" + userContent
	}
	if notice == "build" {
		return "[Mode switched to BUILD: edits and verification commands are permitted.]\n\n" + userContent
	}
	return userContent
}

// ResetMessages clears active conversation messages (preserving session handle unless caller rotates it).
func (e *Engine) ResetMessages() {
	e.mu.Lock()
	e.messages = nil
	e.queuedInputs = nil
	e.todos = nil
	e.checkpoints = nil
	e.lastPromptTokens = 0
	e.pendingModeNotice = ""
	e.rebuildSystemPromptLocked()
	e.mu.Unlock()
	e.gate.ResetSessionGrants()
}

// ContextUsage returns the latest/estimated prompt token count and provider context window size.
func (e *Engine) ContextUsage() (used int, window int) {
	e.mu.Lock()
	used = e.lastPromptTokens
	if used <= 0 {
		used = estimateMessageTokens(e.systemPrompt, e.messages)
	}
	prov := e.provider
	e.mu.Unlock()
	if prov != nil {
		window = prov.ContextWindow()
	}
	return used, window
}

// MaxLoopCount returns the configured soft loop cap per turn.
func (e *Engine) MaxLoopCount() int {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.maxLoopCount
}

// SwitchSession closes the previous session handle (if different) and swaps in sess and state.
func (e *Engine) SwitchSession(sess *session.Session, state *session.ReplayedState) {
	e.mu.Lock()
	old := e.sess
	e.sess = sess
	if sess != nil {
		e.sessionID = sess.ID
	} else {
		e.sessionID = ""
	}
	e.messages = nil
	e.queuedInputs = nil
	e.todos = nil
	e.checkpoints = nil
	e.trace = session.TraceSummary{}
	e.lastPromptTokens = 0
	e.turnIndex = 0
	e.metaEmitted = false
	e.pendingModeNotice = ""
	if state != nil {
		e.messages = append([]llm.Message(nil), state.ActiveMessages...)
		e.todos = append([]session.TodoItem(nil), state.Todos...)
		e.checkpoints = append([]session.CheckpointPayload(nil), state.Checkpoints...)
		e.trace = state.Trace
		if state.Meta.Mode == "plan" || state.Meta.Mode == "build" {
			e.mode = state.Meta.Mode
		}
		if state.Meta.Model != "" {
			e.model = state.Meta.Model
		}
	}
	e.rebuildSystemPromptLocked()
	e.mu.Unlock()
	e.gate.ResetSessionGrants()
	if old != nil && old != sess {
		_ = old.Close()
	}
}

// RunTurn executes one full text user turn through the synchronous ReAct loop.
func (e *Engine) RunTurn(ctx context.Context, userContent string) (RunTurnResult, error) {
	return e.RunTurnBlocks(ctx, []llm.ContentBlock{{Type: "text", Text: userContent}})
}

// RunTurnBlocks executes one full multimodal user turn through the synchronous ReAct loop.
func (e *Engine) RunTurnBlocks(ctx context.Context, userBlocks []llm.ContentBlock) (RunTurnResult, error) {
	e.mu.Lock()
	e.turnIndex++
	turnIdx := e.turnIndex
	sid := e.sessionID
	sink := e.sink
	maxLoop := e.maxLoopCount
	lastTokens := e.lastPromptTokens
	needMeta := !e.metaEmitted
	if needMeta {
		e.metaEmitted = true
	}
	metaEv := Event{
		Type:      EventSessionMeta,
		SessionID: sid,
		TurnIndex: turnIdx,
		Mode:      e.mode,
		Model:     e.model,
		CWD:       e.cwd,
	}
	e.mu.Unlock()

	emit := func(ev Event) {
		ev.SessionID = sid
		ev.TurnIndex = turnIdx
		_ = sink.Emit(ctx, ev)
	}

	if needMeta {
		_ = sink.Emit(ctx, metaEv)
	}
	emit(Event{Type: EventTurnStart})

	// Compact before appending the new user message so Compact() reuses the hot prior prefix.
	if e.shouldAutoCompact(lastTokens) {
		_, _ = e.Compact(ctx)
	}

	blocks := make([]llm.ContentBlock, len(userBlocks))
	copy(blocks, userBlocks)
	appliedNotice := false
	for i := range blocks {
		if blocks[i].Type == "text" {
			blocks[i].Text = e.consumeModeNotice(blocks[i].Text)
			appliedNotice = true
			break
		}
	}
	if !appliedNotice {
		if noticed := e.consumeModeNotice(""); noticed != "" {
			blocks = append([]llm.ContentBlock{{Type: "text", Text: noticed}}, blocks...)
		}
	}

	userMsg := llm.Message{Role: llm.RoleUser, Content: blocks}
	e.appendMessage(userMsg)

	injectQueued := func(step int) bool {
		if ctx.Err() != nil {
			return false
		}
		queued := e.DrainQueuedInputs()
		if len(queued) == 0 {
			return false
		}
		raw := strings.Join(queued, "\n\n")
		content := e.consumeModeNotice(raw)
		e.appendMessage(llm.TextMessage(llm.RoleUser, content))
		emit(Event{Type: EventTurnStart, Step: step, Text: raw})
		return true
	}

	var totalUsage llm.Usage
	checkpointedThisTurn := false

	for step := 1; step <= maxLoop; step++ {
		if ctx.Err() != nil {
			emit(Event{Type: EventTurnEnd, StopReason: "cancelled", Usage: totalUsage, Step: step - 1})
			return RunTurnResult{StopReason: "cancelled", Usage: totalUsage, Steps: step - 1}, ctx.Err()
		}

		e.mu.Lock()
		sysPrompt := e.systemPrompt
		model := e.model
		reasoning := e.reasoning
		cacheKey := e.promptCacheKeyLocked()
		msgs := append([]llm.Message(nil), e.messages...)
		e.mu.Unlock()

		var specs []llm.ToolSpec
		if e.registry != nil {
			specs = e.registry.ToolSpecs()
		}

		req := llm.ChatRequest{
			Model:           model,
			SystemPrompt:    sysPrompt,
			Messages:        msgs,
			Tools:           specs,
			ReasoningEffort: reasoning,
			PromptCacheKey:  cacheKey,
		}

		stepStart := time.Now()
		stopReason := "end_turn"
		prov := e.getProvider()
		assistantMsg, usage, err := prov.Stream(ctx, req, func(chunk llm.StreamChunk) error {
			if chunk.ResetThinking {
				emit(Event{Type: EventThinkingDelta, Step: step, Reset: true})
			}
			if chunk.ThinkingDelta != "" {
				emit(Event{Type: EventThinkingDelta, Step: step, Text: chunk.ThinkingDelta})
			}
			if chunk.TextDelta != "" {
				emit(Event{Type: EventTextDelta, Step: step, Text: chunk.TextDelta})
			}
			if chunk.RefusalDelta != "" {
				emit(Event{Type: EventTextDelta, Step: step, Text: chunk.RefusalDelta})
			}
			if chunk.StopReason != "" {
				stopReason = chunk.StopReason
			}
			return nil
		})
		stepDur := time.Since(stepStart).Milliseconds()
		if err != nil {
			if errors.Is(err, context.Canceled) || ctx.Err() != nil {
				emit(Event{Type: EventTurnEnd, StopReason: "cancelled", Usage: totalUsage, Step: step})
				return RunTurnResult{StopReason: "cancelled", Usage: totalUsage, Steps: step}, ctx.Err()
			}
			emit(Event{Type: EventTurnEnd, StopReason: "error", Usage: totalUsage, Step: step, IsError: true, Text: err.Error()})
			return RunTurnResult{StopReason: "error", Usage: totalUsage, Steps: step}, err
		}

		totalUsage.Add(usage)
		toolUses := assistantMsg.ToolUses()

		e.mu.Lock()
		e.lastPromptTokens = usage.InputTokens
		e.trace.Steps++
		e.trace.InputTokens += usage.InputTokens
		e.trace.CachedInputTokens += usage.CachedInputTokens
		e.trace.OutputTokens += usage.OutputTokens
		e.trace.ReasoningTokens += usage.ReasoningTokens
		e.trace.TotalDurationMs += stepDur
		e.trace.ToolCalls += len(toolUses)
		e.mu.Unlock()

		if e.sess != nil {
			_ = e.sess.Append(session.RecordTrace, session.TracePayload{
				Step:              step,
				InputTokens:       usage.InputTokens,
				CachedInputTokens: usage.CachedInputTokens,
				OutputTokens:      usage.OutputTokens,
				ReasoningTokens:   usage.ReasoningTokens,
				DurationMs:        stepDur,
				ToolCalls:         len(toolUses),
			})
			if assistantMsg.Title != "" {
				_ = e.sess.SetTitle(assistantMsg.Title)
			}
		}

		e.appendMessage(*assistantMsg)

		if len(toolUses) == 0 {
			if step < maxLoop && injectQueued(step) {
				continue
			}
			finalStop := "end_turn"
			if stopReason == "max_tokens" {
				finalStop = "max_tokens"
			} else if stopReason == "refusal" {
				finalStop = "refusal"
			}
			emit(Event{Type: EventTurnEnd, StopReason: finalStop, Usage: totalUsage, Step: step})
			return RunTurnResult{StopReason: finalStop, Usage: totalUsage, Steps: step}, nil
		}

		resultBlocks := e.executeToolBatch(ctx, step, turnIdx, toolUses, &checkpointedThisTurn, emit)
		toolMsg := llm.Message{Role: llm.RoleTool, Content: resultBlocks}
		e.appendMessage(toolMsg)
		if ctx.Err() != nil {
			emit(Event{Type: EventTurnEnd, StopReason: "cancelled", Usage: totalUsage, Step: step})
			return RunTurnResult{StopReason: "cancelled", Usage: totalUsage, Steps: step}, ctx.Err()
		}

		if step < maxLoop {
			injectQueued(step)
		}

		if step == maxLoop {
			emit(Event{Type: EventTurnEnd, StopReason: "paused_max_loop", Usage: totalUsage, Step: step})
			return RunTurnResult{StopReason: "paused_max_loop", Usage: totalUsage, Steps: step}, nil
		}
	}

	emit(Event{Type: EventTurnEnd, StopReason: "paused_max_loop", Usage: totalUsage, Step: maxLoop})
	return RunTurnResult{StopReason: "paused_max_loop", Usage: totalUsage, Steps: maxLoop}, nil
}

func (e *Engine) appendMessage(msg llm.Message) {
	e.mu.Lock()
	e.messages = append(e.messages, msg)
	sess := e.sess
	model := e.model
	mode := e.mode
	provName := ""
	if e.provider != nil {
		provName = e.provider.Name()
	}
	e.mu.Unlock()
	if sess != nil {
		sess.UpdatePendingMeta(func(m *session.MetaPayload) {
			m.Model = model
			m.Mode = mode
			if provName != "" {
				m.Provider = provName
			}
		})
		_ = sess.Append(session.RecordMessage, msg)
	}
}

func (e *Engine) executeToolBatch(
	ctx context.Context,
	step, turnIdx int,
	toolUses []llm.ContentBlock,
	checkpointed *bool,
	emit func(Event),
) []llm.ContentBlock {
	results := make([]llm.ContentBlock, len(toolUses))

	// Partition calls into contiguous runs of (in-workspace read-only) vs (serial write/shell/out-of-ws).
	type preparedCall struct {
		idx        int
		block      llm.ContentBlock
		args       json.RawMessage
		tool       tools.Tool
		exists     bool
		preview    tools.PreviewInfo
		previewErr error
		roFast     bool
	}
	prepared := make([]preparedCall, len(toolUses))
	for i, tu := range toolUses {
		rawArgs := json.RawMessage(tu.Arguments)
		if len(rawArgs) == 0 {
			rawArgs = json.RawMessage(`{}`)
		}
		pc := preparedCall{idx: i, block: tu, args: rawArgs}
		if e.registry != nil {
			if t, ok := e.registry.Get(tu.ToolName); ok {
				pc.tool = t
				pc.exists = true
				pc.preview, pc.previewErr = t.Preview(ctx, rawArgs)
				pc.roFast = t.IsReadOnly(rawArgs) && pc.previewErr == nil && !pc.preview.OutOfWorkspace
			}
		}
		prepared[i] = pc
	}

	for i := 0; i < len(prepared); {
		if prepared[i].roFast {
			j := i
			for j < len(prepared) && prepared[j].roFast {
				j++
			}
			// Run contiguous read-only calls concurrently via errgroup, preserving original order.
			g, gctx := errgroup.WithContext(ctx)
			for k := i; k < j; k++ {
				pc := prepared[k]
				emit(Event{
					Type:        EventToolCall,
					Step:        step,
					ToolCallID:  pc.block.ToolCallID,
					ToolName:    pc.block.ToolName,
					Arguments:   pc.block.Arguments,
					Summary:     pc.preview.Summary,
					Diff:        pc.preview.Diff,
					TargetPath:  pc.preview.TargetPath,
					OldText:     pc.preview.OldText,
					NewText:     pc.preview.NewText,
					HasFileDiff: pc.preview.HasFileDiff,
				})
				g.Go(func() error {
					res := e.registry.Execute(gctx, pc.block.ToolName, pc.args)
					results[pc.idx] = llm.ContentBlock{
						Type:       "tool_result",
						ToolCallID: pc.block.ToolCallID,
						ToolName:   pc.block.ToolName,
						Text:       res.Output,
						IsError:    res.IsError,
					}
					return nil
				})
			}
			_ = g.Wait()
			for k := i; k < j; k++ {
				rb := results[prepared[k].idx]
				emit(Event{
					Type:       EventToolResult,
					Step:       step,
					ToolCallID: rb.ToolCallID,
					ToolName:   rb.ToolName,
					Output:     rb.Text,
					IsError:    rb.IsError,
				})
			}
			i = j
			continue
		}

		// Serial path: unknown tool, write tool, shell, or out-of-workspace access.
		pc := prepared[i]
		i++
		emit(Event{
			Type:        EventToolCall,
			Step:        step,
			ToolCallID:  pc.block.ToolCallID,
			ToolName:    pc.block.ToolName,
			Arguments:   pc.block.Arguments,
			Summary:     pc.preview.Summary,
			Diff:        pc.preview.Diff,
			TargetPath:  pc.preview.TargetPath,
			OldText:     pc.preview.OldText,
			NewText:     pc.preview.NewText,
			HasFileDiff: pc.preview.HasFileDiff,
		})

		if !pc.exists {
			var res tools.ToolResult
			if e.registry != nil {
				res = e.registry.Execute(ctx, pc.block.ToolName, pc.args)
			} else {
				res = tools.ToolResult{Output: "no tool registry configured", IsError: true}
			}
			results[pc.idx] = llm.ContentBlock{
				Type:       "tool_result",
				ToolCallID: pc.block.ToolCallID,
				ToolName:   pc.block.ToolName,
				Text:       res.Output,
				IsError:    true,
			}
			emit(Event{
				Type:       EventToolResult,
				Step:       step,
				ToolCallID: pc.block.ToolCallID,
				ToolName:   pc.block.ToolName,
				Output:     res.Output,
				IsError:    true,
			})
			continue
		}

		if pc.previewErr != nil && errors.Is(pc.previewErr, permission.ErrPathDenied) {
			msg := pc.previewErr.Error()
			results[pc.idx] = llm.ContentBlock{
				Type:       "tool_result",
				ToolCallID: pc.block.ToolCallID,
				ToolName:   pc.block.ToolName,
				Text:       msg,
				IsError:    true,
			}
			emit(Event{
				Type:       EventToolResult,
				Step:       step,
				ToolCallID: pc.block.ToolCallID,
				ToolName:   pc.block.ToolName,
				Output:     msg,
				IsError:    true,
			})
			continue
		}

		isRO := pc.tool.IsReadOnly(pc.args)
		if !isRO && e.Mode() == "plan" {
			msg := "blocked: cannot execute write or mutating tool in plan (read-only) mode"
			results[pc.idx] = llm.ContentBlock{
				Type:       "tool_result",
				ToolCallID: pc.block.ToolCallID,
				ToolName:   pc.block.ToolName,
				Text:       msg,
				IsError:    true,
			}
			emit(Event{
				Type:       EventToolResult,
				Step:       step,
				ToolCallID: pc.block.ToolCallID,
				ToolName:   pc.block.ToolName,
				Output:     msg,
				IsError:    true,
			})
			continue
		}

		req := permission.ApprovalRequest{
			SessionID:   e.SessionID(),
			ToolCallID:  pc.block.ToolCallID,
			ToolName:    pc.block.ToolName,
			Summary:     pc.preview.Summary,
			DiffPreview: pc.preview.Diff,
			RiskLevel:   pc.preview.RiskLevel,
			TargetPath:  pc.preview.TargetPath,
			OldText:     pc.preview.OldText,
			NewText:     pc.preview.NewText,
			HasFileDiff: pc.preview.HasFileDiff,
		}
		if e.gate.Mode() == permission.ModeAsk || (pc.preview.OutOfWorkspace && e.gate.Mode() != permission.ModeReadOnly) {
			emit(Event{
				Type:        EventApprovalRequired,
				Step:        step,
				ToolCallID:  pc.block.ToolCallID,
				ToolName:    pc.block.ToolName,
				Summary:     pc.preview.Summary,
				Diff:        pc.preview.Diff,
				TargetPath:  pc.preview.TargetPath,
				OldText:     pc.preview.OldText,
				NewText:     pc.preview.NewText,
				HasFileDiff: pc.preview.HasFileDiff,
				Approval:    &req,
			})
		}
		resp, err := e.gate.CheckAndApprove(ctx, req, isRO, pc.preview.OutOfWorkspace, pc.preview.TargetPath)
		if err != nil || resp.Decision == permission.DecisionDeny {
			reason := strings.TrimSpace(resp.Reason)
			if reason == "" && err != nil {
				reason = err.Error()
			}
			if reason == "" {
				reason = "operation denied"
			}
			msg := "permission denied: " + reason
			results[pc.idx] = llm.ContentBlock{
				Type:       "tool_result",
				ToolCallID: pc.block.ToolCallID,
				ToolName:   pc.block.ToolName,
				Text:       msg,
				IsError:    true,
			}
			emit(Event{
				Type:       EventToolResult,
				Step:       step,
				ToolCallID: pc.block.ToolCallID,
				ToolName:   pc.block.ToolName,
				Output:     msg,
				IsError:    true,
			})
			if errors.Is(err, context.Canceled) || ctx.Err() != nil {
				break
			}
			continue
		}

		// Take one non-invasive git checkpoint before the first approved write operation of the turn.
		if !isRO && !*checkpointed && e.checkpointer != nil {
			*checkpointed = true
			if hash, cerr := e.checkpointer.CreateCheckpoint(ctx); cerr == nil && hash != "" {
				cp := session.CheckpointPayload{
					TreeHash:  hash,
					TurnIndex: turnIdx,
					Summary:   pc.preview.Summary,
				}
				e.mu.Lock()
				e.checkpoints = append(e.checkpoints, cp)
				e.mu.Unlock()
				if e.sess != nil {
					_ = e.sess.Append(session.RecordCheckpoint, cp)
				}
			}
		}

		res := e.registry.Execute(ctx, pc.block.ToolName, pc.args)
		results[pc.idx] = llm.ContentBlock{
			Type:       "tool_result",
			ToolCallID: pc.block.ToolCallID,
			ToolName:   pc.block.ToolName,
			Text:       res.Output,
			IsError:    res.IsError,
		}
		emit(Event{
			Type:       EventToolResult,
			Step:       step,
			ToolCallID: pc.block.ToolCallID,
			ToolName:   pc.block.ToolName,
			Output:     res.Output,
			IsError:    res.IsError,
		})
	}
	for _, pc := range prepared {
		if results[pc.idx].ToolCallID == "" {
			results[pc.idx] = llm.ContentBlock{
				Type:       "tool_result",
				ToolCallID: pc.block.ToolCallID,
				ToolName:   pc.block.ToolName,
				Text:       "cancelled",
				IsError:    true,
			}
		}
	}
	return results
}

// NewReadOnlySubagentRunner returns a SubagentRunner bound to a short-lived read-only Engine.
func NewReadOnlySubagentRunner(provider llm.Provider, model string, fence *permission.PathFence, cwd string, rules []config.RuleDoc, skills ...config.Skill) tools.SubagentRunner {
	copied := append([]config.Skill(nil), skills...)
	return NewDynamicReadOnlySubagentRunner(func() (llm.Provider, string) {
		return provider, model
	}, fence, cwd, rules, func() []config.Skill { return copied })
}

// NewDynamicReadOnlySubagentRunner resolves the active provider, model, and skills on each subagent invocation.
func NewDynamicReadOnlySubagentRunner(getProvider func() (llm.Provider, string), fence *permission.PathFence, cwd string, rules []config.RuleDoc, getSkills func() []config.Skill) tools.SubagentRunner {
	return func(ctx context.Context, prompt string) (string, error) {
		if getProvider == nil {
			return "", fmt.Errorf("subagent provider getter is not configured")
		}
		provider, model := getProvider()
		if provider == nil {
			return "", fmt.Errorf("subagent provider is not configured")
		}
		var childSkills []config.Skill
		if getSkills != nil {
			childSkills = getSkills()
		}
		roReg := tools.NewRegistry()
		roReg.Register(tools.NewReadFileTool(fence, nil))
		roReg.Register(tools.NewGlobTool(fence))
		roReg.Register(tools.NewGrepTool(fence))
		roReg.Register(tools.NewGitTool(fence))
		roReg.Register(tools.NewWebFetchTool())

		var out strings.Builder
		child := NewEngine(Options{
			CWD:          cwd,
			Model:        model,
			Mode:         "plan",
			MaxLoopCount: 15,
			Rules:        rules,
			Skills:       childSkills,
			Provider:     provider,
			Registry:     roReg,
			Gate:         permission.NewGate(permission.ModeReadOnly, permission.DenyApprover{}),
			Sink: FuncEventSink(func(_ context.Context, ev Event) error {
				if ev.Type == EventTextDelta {
					out.WriteString(ev.Text)
				}
				return nil
			}),
		})
		res, err := child.RunTurn(ctx, prompt)
		if err != nil {
			return "", err
		}
		if out.Len() == 0 {
			return fmt.Sprintf("subagent finished (%s)", res.StopReason), nil
		}
		return out.String(), nil
	}
}
