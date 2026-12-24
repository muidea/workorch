package acp

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/muidea/workorch/internal/config"
	"github.com/muidea/workorch/internal/llm"
	"github.com/muidea/workorch/internal/session"
)

type namedMockProvider struct {
	name string
	base llm.Provider
}

func (p *namedMockProvider) Name() string       { return p.name }
func (p *namedMockProvider) ContextWindow() int { return p.base.ContextWindow() }
func (p *namedMockProvider) Stream(ctx context.Context, req llm.ChatRequest, onChunk func(llm.StreamChunk) error) (*llm.Message, llm.Usage, error) {
	return p.base.Stream(ctx, req, onChunk)
}

type acpScriptProvider struct {
	mu    sync.Mutex
	step  int
	steps []func(ctx context.Context) (*llm.Message, llm.Usage, error)
}

func (p *acpScriptProvider) Name() string       { return "mock" }
func (p *acpScriptProvider) ContextWindow() int { return 128000 }
func (p *acpScriptProvider) Stream(ctx context.Context, _ llm.ChatRequest, onChunk func(llm.StreamChunk) error) (*llm.Message, llm.Usage, error) {
	p.mu.Lock()
	i := p.step
	p.step++
	var fn func(context.Context) (*llm.Message, llm.Usage, error)
	if i < len(p.steps) {
		fn = p.steps[i]
	}
	p.mu.Unlock()

	if fn == nil {
		msg := llm.TextMessage(llm.RoleAssistant, "finished")
		if onChunk != nil {
			_ = onChunk(llm.StreamChunk{TextDelta: "finished"})
		}
		return &msg, llm.Usage{InputTokens: 100, CachedInputTokens: 80, OutputTokens: 10}, nil
	}
	msg, usage, err := fn(ctx)
	if err == nil && onChunk != nil {
		for _, b := range msg.Content {
			if b.Type == "thinking" {
				_ = onChunk(llm.StreamChunk{ThinkingDelta: b.Text})
			} else if b.Type == "text" {
				_ = onChunk(llm.StreamChunk{TextDelta: b.Text})
			}
		}
	}
	return msg, usage, err
}

func TestACPEndToEndStdioRegression(t *testing.T) {
	ws := t.TempDir()
	sessDir := t.TempDir()

	prov := &acpScriptProvider{}
	prov.steps = []func(context.Context) (*llm.Message, llm.Usage, error){
		// Turn 1 Step 1: thinking + todo + write_file (triggers request_permission)
		func(context.Context) (*llm.Message, llm.Usage, error) {
			return &llm.Message{
				Role: llm.RoleAssistant,
				Content: []llm.ContentBlock{
					{Type: "thinking", Text: "creating file"},
					{Type: "tool_use", ToolCallID: "t1", ToolName: "update_todo_list", Arguments: `{"todos":[{"id":"1","content":"create note","status":"in_progress"}]}`},
					{Type: "tool_use", ToolCallID: "t2", ToolName: "write_file", Arguments: `{"path":"note.txt","content":"hello acp\n"}`},
				},
			}, llm.Usage{InputTokens: 100, OutputTokens: 20}, nil
		},
		// Turn 1 Step 2: done
		func(context.Context) (*llm.Message, llm.Usage, error) {
			msg := llm.TextMessage(llm.RoleAssistant, "created note.txt")
			return &msg, llm.Usage{InputTokens: 120, CachedInputTokens: 80, OutputTokens: 10}, nil
		},
		// Turn 2 Step 1: slow shell command (cancelled by session/cancel)
		func(context.Context) (*llm.Message, llm.Usage, error) {
			return &llm.Message{
				Role: llm.RoleAssistant,
				Content: []llm.ContentBlock{
					{Type: "tool_use", ToolCallID: "t3", ToolName: "shell", Arguments: `{"command":"sleep 30"}`},
				},
			}, llm.Usage{InputTokens: 50, OutputTokens: 5}, nil
		},
	}

	c2sR, c2sW := io.Pipe()
	s2cR, s2cW := io.Pipe()

	cfg := config.Default()
	cfg.PermissionMode = "ask"
	cfg.SessionDir = sessDir
	cfg.Provider.Model = "mock-model"

	srv := NewServer(ServerConfig{
		Version:      "test-1.0",
		Config:       cfg,
		Provider:     prov,
		SessionStore: session.NewStore(sessDir),
		LogWriter:    io.Discard,
		ProviderFactory: func(name, model string) (llm.Provider, error) {
			return &namedMockProvider{name: name, base: prov}, nil
		},
	}, c2sR, s2cW)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	srvDone := make(chan error, 1)
	go func() {
		srvDone <- srv.Serve(ctx)
	}()

	var writeMu sync.Mutex
	send := func(msg any) {
		raw, err := json.Marshal(msg)
		if err != nil {
			t.Fatal(err)
		}
		writeMu.Lock()
		_, _ = c2sW.Write(append(raw, '\n'))
		writeMu.Unlock()
	}

	sc := bufio.NewScanner(s2cR)
	sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	respCh := make(chan RPCMessage, 64)
	var updatesMu sync.Mutex
	var updates []string
	var sawPermission bool
	var allowPerm = true

	go func() {
		for sc.Scan() {
			line := strings.TrimSpace(sc.Text())
			if line == "" {
				continue
			}
			var msg RPCMessage
			if err := json.Unmarshal([]byte(line), &msg); err != nil {
				t.Errorf("stdout emitted invalid JSON-RPC: %q (%v)", line, err)
				continue
			}
			switch msg.Method {
			case "session/update":
				updatesMu.Lock()
				updates = append(updates, string(msg.Params))
				updatesMu.Unlock()
			case "session/request_permission":
				updatesMu.Lock()
				sawPermission = true
				opt := "allow_once"
				if !allowPerm {
					opt = "deny"
				}
				updatesMu.Unlock()
				send(map[string]any{
					"jsonrpc": "2.0",
					"id":      msg.ID,
					"result": map[string]any{
						"outcome": map[string]any{"outcome": "selected", "optionId": opt},
					},
				})
			case "fs/write_text_file":
				var fp struct {
					Path    string `json:"path"`
					Content string `json:"content"`
				}
				_ = json.Unmarshal(msg.Params, &fp)
				_ = os.WriteFile(fp.Path, []byte(fp.Content), 0o644)
				send(map[string]any{"jsonrpc": "2.0", "id": msg.ID, "result": map[string]any{}})
			default:
				respCh <- msg
			}
		}
	}()

	waitResp := func() RPCMessage {
		select {
		case m := <-respCh:
			return m
		case <-time.After(5 * time.Second):
			t.Fatal("timed out waiting for ACP response")
			return RPCMessage{}
		}
	}

	// 1. initialize (declare fs writeTextFile capability to test delegation)
	send(map[string]any{
		"jsonrpc": "2.0", "id": 1, "method": "initialize",
		"params": map[string]any{
			"protocolVersion":    1,
			"clientCapabilities": map[string]any{"fs": map[string]any{"writeTextFile": true}},
		},
	})
	initResp := waitResp()
	if initResp.Error != nil || !strings.Contains(string(initResp.Result), `"loadSession":true`) {
		t.Fatalf("initialize failed: %+v", initResp)
	}

	// 2. session/new rejects relative cwd
	send(map[string]any{"jsonrpc": "2.0", "id": 2, "method": "session/new", "params": map[string]any{"cwd": "relative/path"}})
	relResp := waitResp()
	if relResp.Error == nil {
		t.Fatalf("expected error for relative cwd, got %+v", relResp)
	}

	// 3. session/new succeeds for absolute cwd
	send(map[string]any{"jsonrpc": "2.0", "id": 3, "method": "session/new", "params": map[string]any{"cwd": ws}})
	newResp := waitResp()
	if newResp.Error != nil {
		t.Fatalf("session/new failed: %+v", newResp)
	}
	var sr SessionResult
	_ = json.Unmarshal(newResp.Result, &sr)
	if sr.SessionID == "" {
		t.Fatal("empty sessionId")
	}

	// 4. session/prompt -> update + request_permission + delegated fs write
	send(map[string]any{
		"jsonrpc": "2.0", "id": 4, "method": "session/prompt",
		"params": map[string]any{
			"sessionId": sr.SessionID,
			"prompt":    []map[string]any{{"type": "text", "text": "write note"}},
		},
	})
	promptResp := waitResp()
	if promptResp.Error != nil || !strings.Contains(string(promptResp.Result), `"stopReason":"end_turn"`) {
		t.Fatalf("session/prompt failed: %+v", promptResp)
	}
	data, err := os.ReadFile(filepath.Join(ws, "note.txt"))
	if err != nil || string(data) != "hello acp\n" {
		t.Fatalf("delegated write_file failed: %q err=%v", string(data), err)
	}
	updatesMu.Lock()
	joined := strings.Join(updates, "\n")
	permSeen := sawPermission
	updatesMu.Unlock()
	if !permSeen {
		t.Fatal("expected session/request_permission callback")
	}
	for _, want := range []string{"agent_thought_chunk", "plan", "tool_call", "tool_call_update", "agent_message_chunk"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("missing session/update kind %q in %s", want, joined)
		}
	}

	// 5. session/cancel interrupts long-running shell command
	send(map[string]any{
		"jsonrpc": "2.0", "id": 5, "method": "session/prompt",
		"params": map[string]any{
			"sessionId": sr.SessionID,
			"prompt":    []map[string]any{{"type": "text", "text": "sleep"}},
		},
	})
	time.Sleep(150 * time.Millisecond)
	send(map[string]any{"jsonrpc": "2.0", "method": "session/cancel", "params": map[string]any{"sessionId": sr.SessionID}})
	cancelResp := waitResp()
	if cancelResp.Error != nil || !strings.Contains(string(cancelResp.Result), `"stopReason":"cancelled"`) {
		t.Fatalf("expected cancelled stopReason, got %+v", cancelResp)
	}

	// 6. session/list & session/load & session/set_mode & session/close
	send(map[string]any{"jsonrpc": "2.0", "id": 6, "method": "session/list", "params": map[string]any{"cwd": ws}})
	listResp := waitResp()
	if listResp.Error != nil || !strings.Contains(string(listResp.Result), sr.SessionID) {
		t.Fatalf("session/list failed: %+v", listResp)
	}
	send(map[string]any{"jsonrpc": "2.0", "id": 7, "method": "session/set_mode", "params": map[string]any{"sessionId": sr.SessionID, "modeId": "plan"}})
	if r := waitResp(); r.Error != nil || !strings.Contains(string(r.Result), `"plan"`) {
		t.Fatalf("session/set_mode failed: %+v", r)
	}
	send(map[string]any{"jsonrpc": "2.0", "id": 11, "method": "session/set_config_option", "params": map[string]any{"sessionId": sr.SessionID, "configId": "provider", "value": "anthropic"}})
	if r := waitResp(); r.Error != nil || !strings.Contains(string(r.Result), `"currentValue":"anthropic"`) {
		t.Fatalf("session/set_config_option provider failed: %+v", r)
	}
	send(map[string]any{"jsonrpc": "2.0", "id": 12, "method": "session/set_config_option", "params": map[string]any{"sessionId": sr.SessionID, "configId": "model", "value": "claude-test"}})
	if r := waitResp(); r.Error != nil || !strings.Contains(string(r.Result), `"currentValue":"claude-test"`) {
		t.Fatalf("session/set_config_option model failed: %+v", r)
	}
	send(map[string]any{"jsonrpc": "2.0", "id": 13, "method": "session/set_config_option", "params": map[string]any{"sessionId": sr.SessionID, "configId": "permission_mode", "value": "full_auto"}})
	if r := waitResp(); r.Error != nil || !strings.Contains(string(r.Result), `"currentValue":"full_auto"`) {
		t.Fatalf("session/set_config_option permission_mode failed: %+v", r)
	}
	send(map[string]any{"jsonrpc": "2.0", "id": 8, "method": "session/load", "params": map[string]any{"sessionId": sr.SessionID, "cwd": ws}})
	if r := waitResp(); r.Error != nil || !strings.Contains(string(r.Result), sr.SessionID) {
		t.Fatalf("session/load failed: %+v", r)
	}
	send(map[string]any{"jsonrpc": "2.0", "id": 9, "method": "session/close", "params": map[string]any{"sessionId": sr.SessionID}})
	if r := waitResp(); r.Error != nil {
		t.Fatalf("session/close failed: %+v", r)
	}
	// Idempotent close
	send(map[string]any{"jsonrpc": "2.0", "id": 10, "method": "session/close", "params": map[string]any{"sessionId": sr.SessionID}})
	if r := waitResp(); r.Error != nil {
		t.Fatalf("idempotent session/close failed: %+v", r)
	}

	_ = c2sW.Close()
	select {
	case err := <-srvDone:
		if err != nil {
			t.Fatalf("server returned error: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("server did not shut down cleanly")
	}
}

func TestACPDisconnectDuringPendingPermissionDoesNotDeadlock(t *testing.T) {
	ws := t.TempDir()
	sessDir := t.TempDir()
	prov := &acpScriptProvider{
		steps: []func(context.Context) (*llm.Message, llm.Usage, error){
			func(context.Context) (*llm.Message, llm.Usage, error) {
				return &llm.Message{
					Role: llm.RoleAssistant,
					Content: []llm.ContentBlock{
						{Type: "tool_use", ToolCallID: "w1", ToolName: "write_file", Arguments: `{"path":"a.txt","content":"x"}`},
					},
				}, llm.Usage{}, nil
			},
		},
	}

	c2sR, c2sW := io.Pipe()
	s2cR, s2cW := io.Pipe()
	cfg := config.Default()
	cfg.PermissionMode = "ask"
	cfg.SessionDir = sessDir

	srv := NewServer(ServerConfig{
		Version:      "test-1.0",
		Config:       cfg,
		Provider:     prov,
		SessionStore: session.NewStore(sessDir),
		LogWriter:    io.Discard,
	}, c2sR, s2cW)

	done := make(chan error, 1)
	go func() {
		done <- srv.Serve(context.Background())
	}()

	permSeen := make(chan struct{}, 1)
	sessionIDCh := make(chan string, 1)
	go func() {
		sc := bufio.NewScanner(s2cR)
		for sc.Scan() {
			var msg RPCMessage
			if json.Unmarshal(sc.Bytes(), &msg) != nil {
				continue
			}
			if msg.Method == "session/request_permission" {
				select {
				case permSeen <- struct{}{}:
				default:
				}
			} else if msg.Method == "" && len(msg.Result) > 0 {
				var sr SessionResult
				if json.Unmarshal(msg.Result, &sr) == nil && sr.SessionID != "" {
					select {
					case sessionIDCh <- sr.SessionID:
					default:
					}
				}
			}
		}
	}()

	write := func(s string) { _, _ = c2sW.Write([]byte(s + "\n")) }
	write(`{"jsonrpc":"2.0","id":1,"method":"session/new","params":{"cwd":` + mustJSONString(ws) + `}}`)
	sid := <-sessionIDCh
	write(`{"jsonrpc":"2.0","id":2,"method":"session/prompt","params":{"sessionId":` + mustJSONString(sid) + `,"prompt":[{"type":"text","text":"write"}]}}`)

	select {
	case <-permSeen:
	case <-time.After(3 * time.Second):
		t.Fatal("did not receive session/request_permission")
	}

	// Simulate abrupt client disconnect (EOF) without answering request_permission.
	_ = c2sW.Close()

	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("expected clean exit on EOF, got %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("deadlock: server did not exit after EOF during pending request_permission")
	}
}

func mustJSONString(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}
