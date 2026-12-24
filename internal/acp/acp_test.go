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
	mu          sync.Mutex
	step        int
	lastRequest *llm.ChatRequest
	steps       []func(ctx context.Context) (*llm.Message, llm.Usage, error)
}

func (p *acpScriptProvider) Name() string       { return "mock" }
func (p *acpScriptProvider) ContextWindow() int { return 128000 }
func (p *acpScriptProvider) Stream(ctx context.Context, req llm.ChatRequest, onChunk func(llm.StreamChunk) error) (*llm.Message, llm.Usage, error) {
	p.mu.Lock()
	cp := req
	p.lastRequest = &cp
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
	var wireOrder []string
	var sawPermission bool
	var permPayload RequestPermissionParams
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
				rawParams := string(msg.Params)
				updates = append(updates, rawParams)
				if strings.Contains(rawParams, "available_commands_update") {
					wireOrder = append(wireOrder, "available_commands_update")
				}
				updatesMu.Unlock()
			case "session/request_permission":
				updatesMu.Lock()
				sawPermission = true
				_ = json.Unmarshal(msg.Params, &permPayload)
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
				if strings.Contains(string(msg.Result), `"sessionId"`) && strings.Contains(string(msg.Result), `"modes"`) {
					updatesMu.Lock()
					wireOrder = append(wireOrder, "session_response")
					updatesMu.Unlock()
				}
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
	if initResp.Error != nil {
		t.Fatalf("initialize failed: %+v", initResp)
	}
	initJSON := string(initResp.Result)
	for _, want := range []string{
		`"loadSession":true`,
		`"authMethods":[]`,
		`"embeddedContext":true`,
		`"mcpCapabilities":{"http":true,"sse":true}`,
		`"sessionCapabilities":{"list":{},"resume":{},"close":{}}`,
	} {
		if !strings.Contains(initJSON, want) {
			t.Fatalf("initialize missing %s in %s", want, initJSON)
		}
	}

	// 2. session/new rejects relative cwd
	send(map[string]any{"jsonrpc": "2.0", "id": 2, "method": "session/new", "params": map[string]any{"cwd": "relative/path"}})
	relResp := waitResp()
	if relResp.Error == nil {
		t.Fatalf("expected error for relative cwd, got %+v", relResp)
	}

	// 3. session/new succeeds for absolute cwd and returns modes + configOptions
	send(map[string]any{"jsonrpc": "2.0", "id": 3, "method": "session/new", "params": map[string]any{"cwd": ws}})
	newResp := waitResp()
	if newResp.Error != nil {
		t.Fatalf("session/new failed: %+v", newResp)
	}
	var sr SessionResult
	if err := json.Unmarshal(newResp.Result, &sr); err != nil {
		t.Fatalf("unmarshal SessionResult failed: %v", err)
	}
	if sr.SessionID == "" || sr.Modes == nil || sr.Modes.CurrentModeID != "build" || len(sr.Modes.AvailableModes) != 2 {
		t.Fatalf("unexpected SessionResult: %+v", sr)
	}
	if len(sr.ConfigOptions) < 5 {
		t.Fatalf("expected mode/permission_mode/effort/provider/model configOptions, got %+v", sr.ConfigOptions)
	}
	for _, opt := range sr.ConfigOptions {
		if opt.Type != "select" || len(opt.Options) == 0 {
			t.Fatalf("configOption %q must be type=select with non-empty options: %+v", opt.ID, opt)
		}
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
	pp := permPayload
	order := append([]string(nil), wireOrder...)
	updatesMu.Unlock()
	if len(order) < 2 || order[0] != "session_response" || order[1] != "available_commands_update" {
		t.Fatalf("expected session/new response before available_commands_update, got order=%v", order)
	}
	if !permSeen || pp.ToolCall.Kind != "edit" || pp.ToolCall.Status != "pending" || len(pp.ToolCall.Locations) == 0 {
		t.Fatalf("unexpected session/request_permission payload: seen=%v payload=%+v", permSeen, pp)
	}
	for _, want := range []string{
		"available_commands_update",
		"agent_thought_chunk",
		"plan",
		`"priority":"medium"`,
		"tool_call",
		`"kind":"edit"`,
		`"type":"diff"`,
		`"oldText":null`,
		`"newText":"hello acp\n"`,
		`"locations"`,
		`"rawInput"`,
		"tool_call_update",
		`"rawOutput"`,
		"agent_message_chunk",
	} {
		if !strings.Contains(joined, want) {
			t.Fatalf("missing %q in session/update stream:\n%s", want, joined)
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

	// 6. session/list, set_mode, set_config_option (incl. effort), load (replay), resume (no replay), close
	send(map[string]any{"jsonrpc": "2.0", "id": 6, "method": "session/list", "params": map[string]any{"cwd": ws}})
	listResp := waitResp()
	if listResp.Error != nil || !strings.Contains(string(listResp.Result), sr.SessionID) {
		t.Fatalf("session/list failed: %+v", listResp)
	}
	send(map[string]any{"jsonrpc": "2.0", "id": 7, "method": "session/set_mode", "params": map[string]any{"sessionId": sr.SessionID, "modeId": "plan"}})
	if r := waitResp(); r.Error != nil || strings.TrimSpace(string(r.Result)) != `{}` {
		t.Fatalf("session/set_mode expected empty object result, got %+v", r)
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
	send(map[string]any{"jsonrpc": "2.0", "id": 14, "method": "session/set_config_option", "params": map[string]any{"sessionId": sr.SessionID, "configId": "effort", "value": "high"}})
	if r := waitResp(); r.Error != nil || !strings.Contains(string(r.Result), `"currentValue":"high"`) {
		t.Fatalf("session/set_config_option effort failed: %+v", r)
	}
	send(map[string]any{"jsonrpc": "2.0", "id": 15, "method": "session/set_config_option", "params": map[string]any{"sessionId": sr.SessionID, "configId": "mode", "value": "build"}})
	if r := waitResp(); r.Error != nil || !strings.Contains(string(r.Result), `"id":"mode"`) {
		t.Fatalf("session/set_config_option mode failed: %+v", r)
	}

	updatesMu.Lock()
	updates = nil
	updatesMu.Unlock()
	send(map[string]any{"jsonrpc": "2.0", "id": 8, "method": "session/load", "params": map[string]any{"sessionId": sr.SessionID, "cwd": ws}})
	if r := waitResp(); r.Error != nil || !strings.Contains(string(r.Result), sr.SessionID) {
		t.Fatalf("session/load failed: %+v", r)
	}
	time.Sleep(50 * time.Millisecond)
	updatesMu.Lock()
	replayJoined := strings.Join(updates, "\n")
	updates = nil
	updatesMu.Unlock()
	for _, want := range []string{"user_message_chunk", "agent_thought_chunk", "agent_message_chunk", "tool_call", "tool_call_update", "plan"} {
		if !strings.Contains(replayJoined, want) {
			t.Fatalf("session/load replay missing %q in:\n%s", want, replayJoined)
		}
	}

	// session/resume must NOT replay history chunks
	send(map[string]any{"jsonrpc": "2.0", "id": 16, "method": "session/resume", "params": map[string]any{"sessionId": sr.SessionID, "cwd": ws}})
	if r := waitResp(); r.Error != nil || !strings.Contains(string(r.Result), sr.SessionID) {
		t.Fatalf("session/resume failed: %+v", r)
	}
	time.Sleep(50 * time.Millisecond)
	updatesMu.Lock()
	resumeJoined := strings.Join(updates, "\n")
	updatesMu.Unlock()
	if strings.Contains(resumeJoined, "user_message_chunk") {
		t.Fatalf("session/resume must not replay history, got:\n%s", resumeJoined)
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

func TestACPDelegatesTerminalFSResourceAndMCPParam(t *testing.T) {
	ws := t.TempDir()
	sessDir := t.TempDir()

	prov := &acpScriptProvider{
		steps: []func(context.Context) (*llm.Message, llm.Usage, error){
			func(context.Context) (*llm.Message, llm.Usage, error) {
				return &llm.Message{
					Role: llm.RoleAssistant,
					Content: []llm.ContentBlock{
						{Type: "tool_use", ToolCallID: "r1", ToolName: "read_file", Arguments: `{"path":"unsaved.txt"}`},
						{Type: "tool_use", ToolCallID: "s1", ToolName: "shell", Arguments: `{"command":"echo hi | cat"}`},
					},
				}, llm.Usage{}, nil
			},
			func(context.Context) (*llm.Message, llm.Usage, error) {
				msg := llm.TextMessage(llm.RoleAssistant, "done")
				return &msg, llm.Usage{}, nil
			},
		},
	}

	c2sR, c2sW := io.Pipe()
	s2cR, s2cW := io.Pipe()
	cfg := config.Default()
	cfg.PermissionMode = "full_auto"
	cfg.SessionDir = sessDir

	srv := NewServer(ServerConfig{
		Version:      "test-1.0",
		Config:       cfg,
		Provider:     prov,
		SessionStore: session.NewStore(sessDir),
		LogWriter:    io.Discard,
	}, c2sR, s2cW)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	srvDone := make(chan error, 1)
	go func() { srvDone <- srv.Serve(ctx) }()

	var writeMu sync.Mutex
	send := func(msg any) {
		raw, _ := json.Marshal(msg)
		writeMu.Lock()
		_, _ = c2sW.Write(append(raw, '\n'))
		writeMu.Unlock()
	}

	var mu sync.Mutex
	var sawTermCreate map[string]any
	var sawTermRelease bool
	var sawFSRead bool
	var updates []string
	respCh := make(chan RPCMessage, 32)
	go func() {
		sc := bufio.NewScanner(s2cR)
		sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
		for sc.Scan() {
			var msg RPCMessage
			if json.Unmarshal(sc.Bytes(), &msg) != nil {
				continue
			}
			switch msg.Method {
			case "session/update":
				mu.Lock()
				updates = append(updates, string(msg.Params))
				mu.Unlock()
			case "fs/read_text_file":
				mu.Lock()
				sawFSRead = true
				mu.Unlock()
				send(map[string]any{"jsonrpc": "2.0", "id": msg.ID, "result": map[string]any{"content": "editor buffer"}})
			case "terminal/create":
				var p map[string]any
				_ = json.Unmarshal(msg.Params, &p)
				mu.Lock()
				sawTermCreate = p
				mu.Unlock()
				send(map[string]any{"jsonrpc": "2.0", "id": msg.ID, "result": map[string]any{"terminalId": "term-1"}})
			case "terminal/wait_for_exit":
				send(map[string]any{"jsonrpc": "2.0", "id": msg.ID, "result": map[string]any{"exitCode": 0}})
			case "terminal/output":
				send(map[string]any{"jsonrpc": "2.0", "id": msg.ID, "result": map[string]any{"output": "hi\n"}})
			case "terminal/release":
				mu.Lock()
				sawTermRelease = true
				mu.Unlock()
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
			t.Fatal("timed out waiting for response")
			return RPCMessage{}
		}
	}

	send(map[string]any{
		"jsonrpc": "2.0", "id": 1, "method": "initialize",
		"params": map[string]any{
			"protocolVersion": 1,
			"clientCapabilities": map[string]any{
				"fs":       map[string]any{"readTextFile": true},
				"terminal": true,
			},
		},
	})
	_ = waitResp()

	// Verify ACP v1 mcpServers array format (type, env[], headers[]) parses cleanly.
	send(map[string]any{
		"jsonrpc": "2.0", "id": 2, "method": "session/new",
		"params": map[string]any{
			"cwd": ws,
			"mcpServers": []map[string]any{
				{
					"type":    "http",
					"name":    "unreachable-demo",
					"url":     "http://127.0.0.1:1/mcp",
					"headers": []map[string]any{{"name": "Authorization", "value": "Bearer x"}},
				},
			},
		},
	})
	newResp := waitResp()
	if newResp.Error != nil {
		t.Fatalf("session/new with ACP v1 mcpServers failed: %+v", newResp)
	}
	var sr SessionResult
	_ = json.Unmarshal(newResp.Result, &sr)

	// Verify resource and resource_link prompt content blocks are preserved.
	send(map[string]any{
		"jsonrpc": "2.0", "id": 3, "method": "session/prompt",
		"params": map[string]any{
			"sessionId": sr.SessionID,
			"prompt": []map[string]any{
				{"type": "text", "text": "check these"},
				{"type": "resource", "resource": map[string]any{"uri": "file:///a.go", "text": "package a"}},
				{"type": "resource_link", "uri": "file:///b.go", "name": "b.go", "description": "helper"},
			},
		},
	})
	if r := waitResp(); r.Error != nil {
		t.Fatalf("session/prompt failed: %+v", r)
	}

	prov.mu.Lock()
	var userText string
	if prov.lastRequest != nil && len(prov.lastRequest.Messages) > 0 {
		userText = prov.lastRequest.Messages[0].PlainText()
	}
	prov.mu.Unlock()
	for _, want := range []string{"check these", "file:///a.go", "package a", "b.go", "helper"} {
		if !strings.Contains(userText, want) {
			t.Fatalf("expected prompt text to contain %q, got %q", want, userText)
		}
	}

	mu.Lock()
	tc := sawTermCreate
	tr := sawTermRelease
	fr := sawFSRead
	upd := strings.Join(updates, "\n")
	updates = nil
	mu.Unlock()
	if !fr {
		t.Fatal("expected fs/read_text_file delegation")
	}
	wantCmd, wantArgs := acpTerminalShell("echo hi | cat")
	if tc == nil || tc["command"] != wantCmd || !tr {
		t.Fatalf("expected terminal/create command=%q and release, got create=%v release=%v", wantCmd, tc, tr)
	}
	args, _ := tc["args"].([]any)
	if len(args) != len(wantArgs) {
		t.Fatalf("unexpected terminal/create args: got %#v want %#v", tc["args"], wantArgs)
	}
	for i := range wantArgs {
		if args[i] != wantArgs[i] {
			t.Fatalf("unexpected terminal/create args[%d]: got %#v want %#v", i, args[i], wantArgs[i])
		}
	}
	if _, ok := tc["outputByteLimit"]; !ok {
		t.Fatalf("expected outputByteLimit in terminal/create: %v", tc)
	}
	if !strings.Contains(upd, `"kind":"read"`) || !strings.Contains(upd, `"kind":"execute"`) {
		t.Fatalf("expected standard tool kinds in updates: %s", upd)
	}

	// Verify /status slash command in ACP prompt.
	send(map[string]any{
		"jsonrpc": "2.0", "id": 4, "method": "session/prompt",
		"params": map[string]any{
			"sessionId": sr.SessionID,
			"prompt":    []map[string]any{{"type": "text", "text": "/status"}},
		},
	})
	if r := waitResp(); r.Error != nil || !strings.Contains(string(r.Result), `"stopReason":"end_turn"`) {
		t.Fatalf("/status failed: %+v", r)
	}
	time.Sleep(30 * time.Millisecond)
	mu.Lock()
	statusUpd := strings.Join(updates, "\n")
	mu.Unlock()
	if !strings.Contains(statusUpd, "effort:") || !strings.Contains(statusUpd, sr.SessionID) {
		t.Fatalf("expected /status output in agent_message_chunk, got %s", statusUpd)
	}

	_ = c2sW.Close()
	<-srvDone
}

func TestACPPermissionCancelledStopsTurn(t *testing.T) {
	ws := t.TempDir()
	sessDir := t.TempDir()
	prov := &acpScriptProvider{
		steps: []func(context.Context) (*llm.Message, llm.Usage, error){
			func(context.Context) (*llm.Message, llm.Usage, error) {
				return &llm.Message{
					Role: llm.RoleAssistant,
					Content: []llm.ContentBlock{
						{Type: "tool_use", ToolCallID: "w1", ToolName: "write_file", Arguments: `{"path":"a.txt","content":"x"}`},
						{Type: "tool_use", ToolCallID: "w2", ToolName: "write_file", Arguments: `{"path":"b.txt","content":"y"}`},
					},
				}, llm.Usage{}, nil
			},
			func(context.Context) (*llm.Message, llm.Usage, error) {
				msg := llm.TextMessage(llm.RoleAssistant, "recovered after cancel")
				return &msg, llm.Usage{}, nil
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
	go func() { done <- srv.Serve(context.Background()) }()

	var writeMu sync.Mutex
	send := func(msg any) {
		raw, _ := json.Marshal(msg)
		writeMu.Lock()
		_, _ = c2sW.Write(append(raw, '\n'))
		writeMu.Unlock()
	}

	respCh := make(chan RPCMessage, 16)
	go func() {
		sc := bufio.NewScanner(s2cR)
		for sc.Scan() {
			var msg RPCMessage
			if json.Unmarshal(sc.Bytes(), &msg) != nil {
				continue
			}
			if msg.Method == "session/request_permission" {
				send(map[string]any{
					"jsonrpc": "2.0",
					"id":      msg.ID,
					"result":  map[string]any{"outcome": map[string]any{"outcome": "cancelled"}},
				})
			} else if msg.Method == "" {
				respCh <- msg
			}
		}
	}()

	send(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "session/new", "params": map[string]any{"cwd": ws}})
	var sr SessionResult
	_ = json.Unmarshal((<-respCh).Result, &sr)

	send(map[string]any{
		"jsonrpc": "2.0", "id": 2, "method": "session/prompt",
		"params": map[string]any{
			"sessionId": sr.SessionID,
			"prompt":    []map[string]any{{"type": "text", "text": "write"}},
		},
	})
	resp := <-respCh
	if resp.Error != nil || !strings.Contains(string(resp.Result), `"stopReason":"cancelled"`) {
		t.Fatalf("expected cancelled stopReason on permission cancel, got %+v", resp)
	}
	if _, err := os.Stat(filepath.Join(ws, "a.txt")); !os.IsNotExist(err) {
		t.Fatal("a.txt must not be created after permission cancel")
	}
	if _, err := os.Stat(filepath.Join(ws, "b.txt")); !os.IsNotExist(err) {
		t.Fatal("b.txt must not be created after permission cancel")
	}

	// Follow-up prompt on the same session must contain paired tool_result blocks for both w1 and w2.
	send(map[string]any{
		"jsonrpc": "2.0", "id": 3, "method": "session/prompt",
		"params": map[string]any{
			"sessionId": sr.SessionID,
			"prompt":    []map[string]any{{"type": "text", "text": "continue"}},
		},
	})
	resp2 := <-respCh
	if resp2.Error != nil || !strings.Contains(string(resp2.Result), `"stopReason":"end_turn"`) {
		t.Fatalf("expected end_turn after cancel recovery, got %+v", resp2)
	}
	prov.mu.Lock()
	var msgs []llm.Message
	if prov.lastRequest != nil {
		msgs = prov.lastRequest.Messages
	}
	prov.mu.Unlock()
	foundResults := map[string]bool{}
	for _, m := range msgs {
		if m.Role == llm.RoleTool {
			for _, b := range m.Content {
				if b.Type == "tool_result" {
					foundResults[b.ToolCallID] = true
				}
			}
		}
	}
	if !foundResults["w1"] || !foundResults["w2"] {
		t.Fatalf("expected synthetic tool_result blocks for w1 and w2 after cancel, got %v (msgs=%+v)", foundResults, msgs)
	}

	_ = c2sW.Close()
	<-done
}

func TestBuildProviderForNameDoesNotLeakCrossVendorKey(t *testing.T) {
	t.Setenv("ANTHROPIC_API_KEY", "")
	t.Setenv("WORKORCH_API_KEY", "")

	base := config.ProviderConfig{
		Name:    "openai",
		BaseURL: "https://custom-openai.example/v1",
		APIKey:  "sk-openai-only",
		Model:   "gpt-4o",
	}
	anth := resolveProviderConfig(base, "anthropic", "claude-3-7-sonnet")
	if anth.APIKey != "" {
		t.Fatalf("cross-vendor switch openai->anthropic must not leak APIKey, got %q", anth.APIKey)
	}
	if anth.BaseURL != "https://api.anthropic.com" {
		t.Fatalf("expected anthropic default BaseURL, got %q", anth.BaseURL)
	}

	respCfg := resolveProviderConfig(base, "openai-responses", "gpt-4.1")
	if respCfg.APIKey != "sk-openai-only" || respCfg.BaseURL != "https://custom-openai.example/v1" {
		t.Fatalf("same-vendor switch openai->openai-responses should keep creds & baseURL, got %+v", respCfg)
	}
}

func TestSessionLoadRestoresPersistedModel(t *testing.T) {
	ws := t.TempDir()
	sessDir := t.TempDir()
	store := session.NewStore(sessDir)
	sess, err := store.Create(session.MetaPayload{
		CWD:      ws,
		Model:    "saved-custom-model",
		Provider: "openai",
		Mode:     "plan",
	})
	if err != nil {
		t.Fatal(err)
	}
	sid := sess.ID
	_ = sess.Close()

	cfg := config.Default()
	cfg.SessionDir = sessDir
	cfg.Provider.Model = "default-server-model"

	c2sR, c2sW := io.Pipe()
	s2cR, s2cW := io.Pipe()
	srv := NewServer(ServerConfig{
		Version:      "test-1.0",
		Config:       cfg,
		Provider:     &acpScriptProvider{},
		SessionStore: store,
		LogWriter:    io.Discard,
	}, c2sR, s2cW)

	done := make(chan error, 1)
	go func() { done <- srv.Serve(context.Background()) }()

	respCh := make(chan RPCMessage, 4)
	go func() {
		sc := bufio.NewScanner(s2cR)
		for sc.Scan() {
			var msg RPCMessage
			if json.Unmarshal(sc.Bytes(), &msg) == nil && msg.Method == "" {
				respCh <- msg
			}
		}
	}()

	_, _ = c2sW.Write([]byte(`{"jsonrpc":"2.0","id":1,"method":"session/load","params":{"sessionId":` + mustJSONString(sid) + `,"cwd":` + mustJSONString(ws) + `}}` + "\n"))
	resp := <-respCh
	if resp.Error != nil {
		t.Fatalf("session/load failed: %+v", resp)
	}
	var sr SessionResult
	if err := json.Unmarshal(resp.Result, &sr); err != nil {
		t.Fatal(err)
	}
	var gotModel string
	for _, opt := range sr.ConfigOptions {
		if opt.ID == "model" {
			gotModel = opt.CurrentValue
		}
	}
	if gotModel != "saved-custom-model" {
		t.Fatalf("expected session/load to restore Meta.Model=saved-custom-model, got %q", gotModel)
	}

	_ = c2sW.Close()
	<-done
}

func TestACPSessionNewWithoutPromptDoesNotPersistEmptySession(t *testing.T) {
	ws := t.TempDir()
	sessDir := t.TempDir()
	store := session.NewStore(sessDir)

	cfg := config.Default()
	cfg.SessionDir = sessDir

	c2sR, c2sW := io.Pipe()
	s2cR, s2cW := io.Pipe()
	srv := NewServer(ServerConfig{
		Version:      "test-1.0",
		Config:       cfg,
		Provider:     &acpScriptProvider{},
		SessionStore: store,
		LogWriter:    io.Discard,
	}, c2sR, s2cW)

	done := make(chan error, 1)
	go func() { done <- srv.Serve(context.Background()) }()

	respCh := make(chan RPCMessage, 8)
	go func() {
		sc := bufio.NewScanner(s2cR)
		for sc.Scan() {
			var msg RPCMessage
			if json.Unmarshal(sc.Bytes(), &msg) == nil && msg.Method == "" {
				respCh <- msg
			}
		}
	}()

	write := func(s string) { _, _ = c2sW.Write([]byte(s + "\n")) }
	write(`{"jsonrpc":"2.0","id":1,"method":"session/new","params":{"cwd":` + mustJSONString(ws) + `}}`)
	var sr SessionResult
	if err := json.Unmarshal((<-respCh).Result, &sr); err != nil || sr.SessionID == "" {
		t.Fatalf("session/new failed: err=%v sr=%+v", err, sr)
	}
	write(`{"jsonrpc":"2.0","id":2,"method":"session/set_mode","params":{"sessionId":` + mustJSONString(sr.SessionID) + `,"modeId":"plan"}}`)
	<-respCh
	write(`{"jsonrpc":"2.0","id":3,"method":"session/list","params":{"cwd":` + mustJSONString(ws) + `}}`)
	listResp := <-respCh
	if !strings.Contains(string(listResp.Result), `"sessions":[]`) {
		t.Fatalf("expected empty session/list before any prompt, got %s", string(listResp.Result))
	}
	write(`{"jsonrpc":"2.0","id":4,"method":"session/close","params":{"sessionId":` + mustJSONString(sr.SessionID) + `}}`)
	<-respCh

	_ = c2sW.Close()
	<-done

	matches, _ := filepath.Glob(filepath.Join(sessDir, "*", "*.jsonl"))
	if len(matches) != 0 {
		t.Fatalf("expected zero .jsonl files after idle ACP session, found %v", matches)
	}
}

func TestACPMaxTurnRequestsStopReasonAndMCPConversion(t *testing.T) {
	if got := mapACPStopReason("paused_max_loop"); got != "max_turn_requests" {
		t.Fatalf("expected max_turn_requests, got %q", got)
	}
	cfg := toMCPServerConfig(MCPServerParam{
		Name:    "srv",
		Command: "/usr/bin/env",
		Args:    []string{"mcp"},
		Env:     []EnvVariable{{Name: "FOO", Value: "bar"}},
		Headers: []HTTPHeader{{Name: "X-Key", Value: "secret"}},
	})
	if cfg.Transport != "stdio" || cfg.Env["FOO"] != "bar" || cfg.Headers["X-Key"] != "secret" {
		t.Fatalf("unexpected converted MCP server config: %+v", cfg)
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
