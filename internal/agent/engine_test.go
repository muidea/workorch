package agent

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/muidea/workorch/internal/config"
	"github.com/muidea/workorch/internal/llm"
	"github.com/muidea/workorch/internal/permission"
	"github.com/muidea/workorch/internal/session"
	"github.com/muidea/workorch/internal/tools"
)

type scriptProvider struct {
	mu      sync.Mutex
	calls   int
	win     int
	replies []*llm.Message
	usages  []llm.Usage
	reqs    []llm.ChatRequest
}

func (s *scriptProvider) Name() string       { return "mock" }
func (s *scriptProvider) ContextWindow() int { return s.win }
func (s *scriptProvider) Stream(_ context.Context, req llm.ChatRequest, onChunk func(llm.StreamChunk) error) (*llm.Message, llm.Usage, error) {
	s.mu.Lock()
	s.reqs = append(s.reqs, req)
	idx := s.calls
	s.calls++
	var msg *llm.Message
	var usage llm.Usage
	if idx < len(s.replies) {
		msg = s.replies[idx]
	} else {
		msg = &llm.Message{Role: llm.RoleAssistant, Content: []llm.ContentBlock{{Type: "text", Text: "done"}}}
	}
	if idx < len(s.usages) {
		usage = s.usages[idx]
	}
	s.mu.Unlock()

	if onChunk != nil {
		for _, b := range msg.Content {
			switch b.Type {
			case "thinking":
				_ = onChunk(llm.StreamChunk{ThinkingDelta: b.Text})
			case "text":
				_ = onChunk(llm.StreamChunk{TextDelta: b.Text})
			}
		}
	}
	return msg, usage, nil
}

type sleepReadTool struct {
	name  string
	delay time.Duration
	out   string
}

func (t sleepReadTool) Name() string                    { return t.name }
func (t sleepReadTool) Description() string             { return t.name }
func (t sleepReadTool) JSONSchema() map[string]any      { return map[string]any{"type": "object"} }
func (t sleepReadTool) IsReadOnly(json.RawMessage) bool { return true }
func (t sleepReadTool) Preview(context.Context, json.RawMessage) (tools.PreviewInfo, error) {
	return tools.PreviewInfo{Summary: t.name, RiskLevel: "low"}, nil
}
func (t sleepReadTool) Execute(_ context.Context, _ json.RawMessage) (tools.ToolResult, error) {
	time.Sleep(t.delay)
	return tools.ToolResult{Output: t.out}, nil
}

type fakeCheckpointer struct {
	created  int
	restored []string
}

func (f *fakeCheckpointer) CreateCheckpoint(context.Context) (string, error) {
	f.created++
	return "tree-abc", nil
}
func (f *fakeCheckpointer) RestoreCheckpoint(_ context.Context, hash string) error {
	f.restored = append(f.restored, hash)
	return nil
}

func TestParallelReadOnlyPreservesOrder(t *testing.T) {
	reg := tools.NewRegistry()
	reg.Register(sleepReadTool{name: "slow_r", delay: 60 * time.Millisecond, out: "FIRST"})
	reg.Register(sleepReadTool{name: "fast_r", delay: 5 * time.Millisecond, out: "SECOND"})

	prov := &scriptProvider{
		win: 100000,
		replies: []*llm.Message{
			{
				Role: llm.RoleAssistant,
				Content: []llm.ContentBlock{
					{Type: "tool_use", ToolCallID: "1", ToolName: "slow_r", Arguments: "{}"},
					{Type: "tool_use", ToolCallID: "2", ToolName: "fast_r", Arguments: "{}"},
				},
			},
			{
				Role:    llm.RoleAssistant,
				Content: []llm.ContentBlock{{Type: "text", Text: "all read"}},
			},
		},
	}

	var sawMeta bool
	eng := NewEngine(Options{
		CWD:      t.TempDir(),
		Model:    "mock-model",
		Provider: prov,
		Registry: reg,
		Gate:     permission.NewGate(permission.ModeAsk, permission.DenyApprover{}),
		Sink: FuncEventSink(func(_ context.Context, ev Event) error {
			if ev.Type == EventSessionMeta && ev.Model == "mock-model" && ev.Mode == "build" {
				sawMeta = true
			}
			return nil
		}),
	})
	res, err := eng.RunTurn(context.Background(), "read both")
	if err != nil || res.StopReason != "end_turn" || res.Steps != 2 {
		t.Fatalf("unexpected RunTurn result: %+v err=%v", res, err)
	}
	if !sawMeta {
		t.Fatal("expected EventSessionMeta to be emitted on first turn")
	}
	// Verify second request's tool message preserved original call order 1 then 2.
	toolMsg := prov.reqs[1].Messages[len(prov.reqs[1].Messages)-1]
	if len(toolMsg.Content) != 2 || toolMsg.Content[0].Text != "FIRST" || toolMsg.Content[1].Text != "SECOND" {
		t.Fatalf("order not preserved: %+v", toolMsg.Content)
	}
}

func TestWriteApprovalCheckpointDenyAndUndo(t *testing.T) {
	dir := t.TempDir()
	fence, _ := permission.NewPathFence(dir)
	reg := tools.NewRegistry()
	reg.Register(tools.NewWriteFileTool(fence, nil))

	cp := &fakeCheckpointer{}
	prov := &scriptProvider{
		win: 100000,
		replies: []*llm.Message{
			{Role: llm.RoleAssistant, Content: []llm.ContentBlock{{Type: "tool_use", ToolCallID: "w1", ToolName: "write_file", Arguments: `{"path":"a.txt","content":"hi"}`}}},
			{Role: llm.RoleAssistant, Content: []llm.ContentBlock{{Type: "text", Text: "saved"}}},
		},
	}
	eng := NewEngine(Options{
		CWD:          dir,
		Provider:     prov,
		Registry:     reg,
		Gate:         permission.NewGate(permission.ModeAsk, permission.AutoApprover{}),
		Checkpointer: cp,
	})
	if _, err := eng.RunTurn(context.Background(), "write"); err != nil {
		t.Fatal(err)
	}
	if cp.created != 1 {
		t.Fatalf("expected 1 checkpoint before first write, got %d", cp.created)
	}
	if hash, err := eng.Undo(context.Background()); err != nil || hash != "tree-abc" {
		t.Fatalf("Undo failed: hash=%q err=%v", hash, err)
	}

	// Plan mode blocks writes cleanly and preserves system prompt prefix mid-session.
	buildSysPrompt := prov.reqs[0].SystemPrompt
	eng.SetMode("plan")
	prov.calls = 0
	prov.reqs = nil
	if _, err := eng.RunTurn(context.Background(), "write in plan"); err != nil {
		t.Fatal(err)
	}
	if prov.reqs[0].SystemPrompt != buildSysPrompt {
		t.Fatalf("expected mid-session SetMode to keep system prompt unchanged for KV cache")
	}
	if !strings.Contains(prov.reqs[0].Messages[len(prov.reqs[0].Messages)-1].PlainText(), "Mode switched to PLAN") {
		t.Fatalf("expected mode-switch reminder in user message, got %q", prov.reqs[0].Messages[len(prov.reqs[0].Messages)-1].PlainText())
	}
	lastTool := prov.reqs[1].Messages[len(prov.reqs[1].Messages)-1]
	if !lastTool.Content[0].IsError || !strings.Contains(lastTool.Content[0].Text, "plan") {
		t.Fatalf("expected plan block error, got %+v", lastTool.Content[0])
	}
}

func TestMaxLoopSoftPauseAndCompaction(t *testing.T) {
	reg := tools.NewRegistry()
	reg.Register(sleepReadTool{name: "r", delay: 0, out: "ok"})

	var loops []*llm.Message
	for i := 0; i < 5; i++ {
		loops = append(loops, &llm.Message{
			Role:    llm.RoleAssistant,
			Content: []llm.ContentBlock{{Type: "tool_use", ToolCallID: "c", ToolName: "r", Arguments: "{}"}},
		})
	}
	prov := &scriptProvider{win: 1000, replies: loops}
	store := session.NewStore(t.TempDir())
	sess, _ := store.Create(session.MetaPayload{CWD: "/tmp/ws"})
	defer sess.Close()

	eng := NewEngine(Options{
		CWD:          "/tmp/ws",
		Model:        "deepseek-flash",
		MaxLoopCount: 2,
		Provider:     prov,
		Registry:     reg,
		Session:      sess,
	})
	res, err := eng.RunTurn(context.Background(), "loop")
	if err != nil || res.StopReason != "paused_max_loop" || res.Steps != 2 {
		t.Fatalf("expected paused_max_loop at step 2, got %+v err=%v", res, err)
	}

	// Test explicit compaction keeps recent tail and reuses hot KV prefix.
	priorReq := prov.reqs[len(prov.reqs)-1]
	prov.usages = []llm.Usage{{InputTokens: 100}, {InputTokens: 120}, {InputTokens: 150, CachedInputTokens: 128, OutputTokens: 30}}
	summary, err := eng.Compact(context.Background())
	if err != nil || summary == "" {
		t.Fatalf("Compact failed: summary=%q err=%v", summary, err)
	}
	compactReq := prov.reqs[len(prov.reqs)-1]
	if compactReq.SystemPrompt != priorReq.SystemPrompt {
		t.Fatalf("expected Compact to reuse SystemPrompt prefix")
	}
	if compactReq.PromptCacheKey != priorReq.PromptCacheKey || compactReq.PromptCacheKey == "" {
		t.Fatalf("expected Compact to reuse PromptCacheKey, got %q vs %q", compactReq.PromptCacheKey, priorReq.PromptCacheKey)
	}
	if len(compactReq.Tools) != len(priorReq.Tools) || len(compactReq.Tools) == 0 {
		t.Fatalf("expected Compact to reuse ToolSpecs, got %d vs %d", len(compactReq.Tools), len(priorReq.Tools))
	}
	if len(compactReq.Messages) < 2 || compactReq.Messages[0].Role != llm.RoleUser || compactReq.Messages[0].PlainText() != "loop" {
		t.Fatalf("expected Compact to send head prefix before instruction, got %+v", compactReq.Messages)
	}
	if !strings.Contains(compactReq.Messages[len(compactReq.Messages)-1].PlainText(), "Do NOT call any tools") {
		t.Fatalf("expected compaction instruction at tail, got %q", compactReq.Messages[len(compactReq.Messages)-1].PlainText())
	}
	if tr := eng.TraceSummary(); tr.CachedInputTokens != 128 || tr.OutputTokens != 30 {
		t.Fatalf("expected compaction usage recorded in trace, got %+v", tr)
	}
	if compactReq.MaxTokens != 4096 {
		t.Fatalf("expected compaction MaxTokens=4096, got %d", compactReq.MaxTokens)
	}
}

func TestModeSwitchSyncAcrossToggleResetAndCompact(t *testing.T) {
	reg := tools.NewRegistry()
	reg.Register(sleepReadTool{name: "r", delay: 0, out: "ok"})

	var loops []*llm.Message
	for i := 0; i < 4; i++ {
		loops = append(loops, &llm.Message{
			Role:    llm.RoleAssistant,
			Content: []llm.ContentBlock{{Type: "tool_use", ToolCallID: "c", ToolName: "r", Arguments: "{}"}},
		})
	}
	prov := &scriptProvider{win: 100000, replies: loops}
	eng := NewEngine(Options{
		CWD:          "/ws",
		Model:        "deepseek-flash",
		Mode:         "build",
		MaxLoopCount: 2,
		Provider:     prov,
		Registry:     reg,
	})
	if _, err := eng.RunTurn(context.Background(), "start"); err != nil {
		t.Fatal(err)
	}

	// (a) Toggling build -> plan -> build before sending emits no redundant notice.
	eng.SetMode("plan")
	eng.SetMode("build")
	prov.calls = 0
	prov.reqs = nil
	prov.replies = nil
	if _, err := eng.RunTurn(context.Background(), "stay build"); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(prov.reqs[0].Messages[len(prov.reqs[0].Messages)-1].PlainText(), "Mode switched") {
		t.Fatalf("expected no redundant mode notice after toggling back to build, got %q", prov.reqs[0].Messages[len(prov.reqs[0].Messages)-1].PlainText())
	}

	// (b) Mid-session SetMode("plan") followed by Compact() syncs systemPrompt to Mode: PLAN.
	eng.SetMode("plan")
	if _, err := eng.Compact(context.Background()); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(eng.systemPromptLocked(), "Mode: PLAN") {
		t.Fatalf("expected Compact to sync systemPrompt to Mode: PLAN, got %q", eng.systemPromptLocked())
	}
	prov.reqs = nil
	if _, err := eng.RunTurn(context.Background(), "after compact"); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(prov.reqs[0].Messages[len(prov.reqs[0].Messages)-1].PlainText(), "Mode switched") {
		t.Fatalf("expected pending mode notice cleared after Compact sync")
	}

	// (c) Mid-session SetMode("build") followed by ResetMessages() rebuilds systemPrompt to Mode: BUILD.
	eng.SetMode("build")
	eng.ResetMessages()
	if !strings.Contains(eng.systemPromptLocked(), "Mode: BUILD") {
		t.Fatalf("expected ResetMessages to rebuild systemPrompt to Mode: BUILD, got %q", eng.systemPromptLocked())
	}
	prov.reqs = nil
	if _, err := eng.RunTurn(context.Background(), "fresh"); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(prov.reqs[0].Messages[len(prov.reqs[0].Messages)-1].PlainText(), "Mode switched") {
		t.Fatalf("expected pending mode notice cleared after ResetMessages")
	}
}

func TestPromptCacheKeyAndSystemPromptPrefixStability(t *testing.T) {
	pBuild := BuildSystemPrompt(SystemPromptOptions{CWD: "/ws", Mode: "build"})
	pPlan := BuildSystemPrompt(SystemPromptOptions{CWD: "/ws", Mode: "plan"})
	sharedIdx := strings.Index(pBuild, "Mode: BUILD.")
	if sharedIdx <= 0 || !strings.HasPrefix(pPlan, pBuild[:sharedIdx]) {
		t.Fatalf("expected build and plan prompts to share identical prefix before mode line")
	}

	prov1 := &scriptProvider{win: 100000}
	prov2 := &scriptProvider{win: 100000}
	eng1 := NewEngine(Options{CWD: "/ws", Model: "deepseek-flash", Provider: prov1})
	eng2 := NewEngine(Options{CWD: "/ws", Model: "deepseek-flash", Provider: prov2})
	if _, err := eng1.RunTurn(context.Background(), "one"); err != nil {
		t.Fatal(err)
	}
	if _, err := eng2.RunTurn(context.Background(), "two"); err != nil {
		t.Fatal(err)
	}
	k1 := prov1.reqs[0].PromptCacheKey
	k2 := prov2.reqs[0].PromptCacheKey
	if k1 == "" || k1 != k2 {
		t.Fatalf("expected identical non-empty PromptCacheKey for same CWD+Model, got %q vs %q", k1, k2)
	}

	prov3 := &scriptProvider{win: 100000}
	eng3 := NewEngine(Options{CWD: "/ws", Model: "other-model", Provider: prov3})
	if _, err := eng3.RunTurn(context.Background(), "three"); err != nil {
		t.Fatal(err)
	}
	if prov3.reqs[0].PromptCacheKey == k1 {
		t.Fatalf("expected distinct PromptCacheKey for different model, both %q", k1)
	}
}

type hookTool struct {
	name string
	on   func()
}

func (t hookTool) Name() string                    { return t.name }
func (t hookTool) Description() string             { return t.name }
func (t hookTool) JSONSchema() map[string]any      { return map[string]any{"type": "object"} }
func (t hookTool) IsReadOnly(json.RawMessage) bool { return true }
func (t hookTool) Preview(context.Context, json.RawMessage) (tools.PreviewInfo, error) {
	return tools.PreviewInfo{Summary: t.name, RiskLevel: "low"}, nil
}
func (t hookTool) Execute(_ context.Context, _ json.RawMessage) (tools.ToolResult, error) {
	if t.on != nil {
		t.on()
	}
	return tools.ToolResult{Output: "tool ok"}, nil
}

type hookProvider struct {
	mu      sync.Mutex
	calls   int
	reqs    []llm.ChatRequest
	replies []*llm.Message
	onCall  func(idx int)
}

func (h *hookProvider) Name() string       { return "hook" }
func (h *hookProvider) ContextWindow() int { return 100000 }
func (h *hookProvider) Stream(_ context.Context, req llm.ChatRequest, _ func(llm.StreamChunk) error) (*llm.Message, llm.Usage, error) {
	h.mu.Lock()
	idx := h.calls
	h.calls++
	h.reqs = append(h.reqs, req)
	msg := &llm.Message{Role: llm.RoleAssistant, Content: []llm.ContentBlock{{Type: "text", Text: "final"}}}
	if idx < len(h.replies) {
		msg = h.replies[idx]
	}
	onCall := h.onCall
	h.mu.Unlock()
	if onCall != nil {
		onCall(idx)
	}
	return msg, llm.Usage{}, nil
}

func TestRunTurnMidTurnSteeringAndQueuedFollowUp(t *testing.T) {
	var eng *Engine
	var injectedEvents []Event

	reg := tools.NewRegistry()
	reg.Register(hookTool{name: "probe", on: func() {
		eng.EnqueueInput("also check edge case")
	}})

	prov := &hookProvider{
		replies: []*llm.Message{
			{Role: llm.RoleAssistant, Content: []llm.ContentBlock{{Type: "tool_use", ToolCallID: "t1", ToolName: "probe", Arguments: "{}"}}},
			{Role: llm.RoleAssistant, Content: []llm.ContentBlock{{Type: "text", Text: "step2 done"}}},
			{Role: llm.RoleAssistant, Content: []llm.ContentBlock{{Type: "text", Text: "step3 done"}}},
		},
		onCall: func(idx int) {
			if idx == 1 {
				// Queue another follow-up right as the non-tool step runs.
				eng.EnqueueInput("one more thing")
			}
		},
	}

	eng = NewEngine(Options{
		CWD:          "/ws",
		Model:        "deepseek-flash",
		MaxLoopCount: 10,
		Provider:     prov,
		Registry:     reg,
		Sink: FuncEventSink(func(_ context.Context, ev Event) error {
			if ev.Type == EventTurnStart && ev.Text != "" {
				injectedEvents = append(injectedEvents, ev)
			}
			return nil
		}),
	})

	res, err := eng.RunTurn(context.Background(), "start")
	if err != nil {
		t.Fatalf("RunTurn failed: %v", err)
	}
	if res.Steps != 3 || res.StopReason != "end_turn" {
		t.Fatalf("expected 3 steps end_turn after steering+follow-up, got %+v", res)
	}
	if len(eng.QueuedInputs()) != 0 {
		t.Fatalf("expected queue empty after RunTurn, got %v", eng.QueuedInputs())
	}
	// Step 2 must see [user("start"), assistant(tool_use), tool(result), user("also check edge case")].
	step2Msgs := prov.reqs[1].Messages
	if len(step2Msgs) != 4 || step2Msgs[3].Role != llm.RoleUser || step2Msgs[3].PlainText() != "also check edge case" {
		t.Fatalf("unexpected step 2 messages: %+v", step2Msgs)
	}
	// Step 3 must see the follow-up injected before exiting on len(toolUses)==0.
	step3Msgs := prov.reqs[2].Messages
	if step3Msgs[len(step3Msgs)-1].Role != llm.RoleUser || step3Msgs[len(step3Msgs)-1].PlainText() != "one more thing" {
		t.Fatalf("expected follow-up message on step 3, got %+v", step3Msgs)
	}
	if len(injectedEvents) != 2 || injectedEvents[0].Text != "also check edge case" || injectedEvents[1].Text != "one more thing" {
		t.Fatalf("unexpected EventTurnStart steering events: %+v", injectedEvents)
	}

	// Cancelling ctx during tool execution must NOT drain or append queued inputs.
	ctx, cancel := context.WithCancel(context.Background())
	cancelReg := tools.NewRegistry()
	var cancelEng *Engine
	cancelReg.Register(hookTool{name: "cancel_probe", on: func() {
		cancelEng.EnqueueInput("do not inject after cancel")
		cancel()
	}})
	cancelProv := &hookProvider{
		replies: []*llm.Message{
			{Role: llm.RoleAssistant, Content: []llm.ContentBlock{{Type: "tool_use", ToolCallID: "c1", ToolName: "cancel_probe", Arguments: "{}"}}},
		},
	}
	cancelEng = NewEngine(Options{
		CWD:          "/ws",
		Model:        "deepseek-flash",
		MaxLoopCount: 5,
		Provider:     cancelProv,
		Registry:     cancelReg,
	})
	res, err = cancelEng.RunTurn(ctx, "start cancel")
	if err == nil || res.StopReason != "cancelled" {
		t.Fatalf("expected cancelled turn, got res=%+v err=%v", res, err)
	}
	if q := cancelEng.QueuedInputs(); len(q) != 1 || q[0] != "do not inject after cancel" {
		t.Fatalf("expected queued input preserved (not injected) on cancel, got %v", q)
	}
	for _, msg := range cancelEng.Messages() {
		if strings.Contains(msg.PlainText(), "do not inject after cancel") {
			t.Fatalf("cancelled turn must not append queued input to messages: %+v", cancelEng.Messages())
		}
	}
}

type refusalProvider struct{}

func (refusalProvider) Name() string       { return "refusal-mock" }
func (refusalProvider) ContextWindow() int { return 100000 }
func (refusalProvider) Stream(_ context.Context, _ llm.ChatRequest, onChunk func(llm.StreamChunk) error) (*llm.Message, llm.Usage, error) {
	if onChunk != nil {
		_ = onChunk(llm.StreamChunk{RefusalDelta: "blocked"})
		_ = onChunk(llm.StreamChunk{StopReason: "refusal"})
	}
	msg := llm.Message{Role: llm.RoleAssistant, Refusal: "blocked", Content: []llm.ContentBlock{{Type: "text", Text: "blocked"}}}
	return &msg, llm.Usage{}, nil
}

func TestRunTurnForwardsRefusalDelta(t *testing.T) {
	var textDeltas strings.Builder
	eng := NewEngine(Options{
		CWD:      "/ws",
		Model:    "deepseek-flash",
		Provider: refusalProvider{},
		Sink: FuncEventSink(func(_ context.Context, ev Event) error {
			if ev.Type == EventTextDelta {
				textDeltas.WriteString(ev.Text)
			}
			return nil
		}),
	})
	res, err := eng.RunTurn(context.Background(), "trigger refusal")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res.StopReason != "refusal" {
		t.Fatalf("expected StopReason=refusal, got %+v", res)
	}
	if textDeltas.String() != "blocked" {
		t.Fatalf("expected RefusalDelta forwarded as EventTextDelta, got %q", textDeltas.String())
	}
}

func TestEngineSkillReadOnlyAccessSetSkillsAndSubagent(t *testing.T) {
	tmp := t.TempDir()
	ws := filepath.Join(tmp, "ws")
	skillDir := filepath.Join(tmp, "global-skill")
	if err := os.MkdirAll(ws, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(skillDir, 0o755); err != nil {
		t.Fatal(err)
	}
	skillPath := filepath.Join(skillDir, "SKILL.md")
	if err := os.WriteFile(skillPath, []byte("global-skill-content"), 0o644); err != nil {
		t.Fatal(err)
	}

	fence, err := permission.NewPathFence(ws)
	if err != nil {
		t.Fatal(err)
	}
	sk := config.Skill{Name: "my-skill", Description: "Use me", Version: "1.2.3", Scope: config.SkillScopeGlobal, Dir: skillDir, Path: skillPath}
	fence.SetReadOnlyRoots(config.SkillReadOnlyRoots([]config.Skill{sk}))

	reg := tools.NewRegistry()
	reg.Register(tools.NewReadFileTool(fence, nil))
	reg.Register(tools.NewWriteFileTool(fence, nil))

	readArgs, _ := json.Marshal(map[string]any{"path": skillPath})
	writeArgs, _ := json.Marshal(map[string]any{"path": skillPath, "content": "nope"})
	doneMsg := llm.TextMessage(llm.RoleAssistant, "done")
	prov := &scriptProvider{
		win: 100000,
		replies: []*llm.Message{
			{Role: llm.RoleAssistant, Content: []llm.ContentBlock{
				{Type: "tool_use", ToolCallID: "r1", ToolName: "read_file", Arguments: string(readArgs)},
				{Type: "tool_use", ToolCallID: "w1", ToolName: "write_file", Arguments: string(writeArgs)},
			}},
			&doneMsg,
		},
	}

	eng := NewEngine(Options{
		CWD:      ws,
		Model:    "mock",
		Mode:     "plan",
		Provider: prov,
		Registry: reg,
		Gate:     permission.NewGate(permission.ModeReadOnly, permission.DenyApprover{}),
	})
	eng.SetSkills([]config.Skill{sk})

	if _, err := eng.RunTurn(context.Background(), "check skill"); err != nil {
		t.Fatalf("RunTurn failed: %v", err)
	}
	if !strings.Contains(prov.reqs[0].SystemPrompt, "my-skill [global, v1.2.3]") {
		t.Fatalf("expected updated skill metadata in system prompt, got:\n%s", prov.reqs[0].SystemPrompt)
	}
	toolMsg := prov.reqs[1].Messages[len(prov.reqs[1].Messages)-1]
	if !strings.Contains(toolMsg.Content[0].Text, "global-skill-content") || toolMsg.Content[0].IsError {
		t.Fatalf("expected global skill read allowed in read_only, got %+v", toolMsg.Content[0])
	}
	if !toolMsg.Content[1].IsError || !strings.Contains(toolMsg.Content[1].Text, "blocked") {
		t.Fatalf("expected write_file on global skill blocked in read_only, got %+v", toolMsg.Content[1])
	}

	subReply := llm.TextMessage(llm.RoleAssistant, "sub ok")
	subProv := &scriptProvider{win: 100000, replies: []*llm.Message{&subReply}}
	runner := NewDynamicReadOnlySubagentRunner(func() (llm.Provider, string) { return subProv, "mock" }, fence, ws, nil, eng.Skills)
	out, err := runner(context.Background(), "inspect")
	if err != nil || out != "sub ok" {
		t.Fatalf("subagent failed: out=%q err=%v", out, err)
	}
	if !strings.Contains(subProv.reqs[0].SystemPrompt, "my-skill [global, v1.2.3]") {
		t.Fatalf("expected subagent system prompt to include skills, got:\n%s", subProv.reqs[0].SystemPrompt)
	}
}
