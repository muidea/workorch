package agent

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"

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

	// Plan mode blocks writes cleanly.
	eng.SetMode("plan")
	prov.calls = 0
	prov.reqs = nil
	if _, err := eng.RunTurn(context.Background(), "write in plan"); err != nil {
		t.Fatal(err)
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
		MaxLoopCount: 2,
		Provider:     prov,
		Registry:     reg,
		Session:      sess,
	})
	res, err := eng.RunTurn(context.Background(), "loop")
	if err != nil || res.StopReason != "paused_max_loop" || res.Steps != 2 {
		t.Fatalf("expected paused_max_loop at step 2, got %+v err=%v", res, err)
	}

	// Test explicit compaction keeps recent tail.
	summary, err := eng.Compact(context.Background())
	if err != nil || summary == "" {
		t.Fatalf("Compact failed: summary=%q err=%v", summary, err)
	}
}
