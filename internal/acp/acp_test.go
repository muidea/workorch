package acp

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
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
	send(map[string]any{"jsonrpc": "2.0", "id": 14, "method": "session/set_config_option", "params": map[string]any{"sessionId": sr.SessionID, "configId": "effort", "value": "high"}})
	if r := waitResp(); r.Error != nil || !strings.Contains(string(r.Result), `"currentValue":"high"`) {
		t.Fatalf("session/set_config_option effort failed: %+v", r)
	}
	send(map[string]any{"jsonrpc": "2.0", "id": 11, "method": "session/set_config_option", "params": map[string]any{"sessionId": sr.SessionID, "configId": "provider", "value": "anthropic"}})
	anthResp := waitResp()
	if anthResp.Error != nil || !strings.Contains(string(anthResp.Result), `"currentValue":"anthropic"`) {
		t.Fatalf("session/set_config_option provider failed: %+v", anthResp)
	}
	var anthCfgRes SetConfigOptionResult
	if err := json.Unmarshal(anthResp.Result, &anthCfgRes); err != nil {
		t.Fatal(err)
	}
	for _, opt := range anthCfgRes.ConfigOptions {
		if opt.ID == "effort" {
			t.Fatalf("expected effort option to be omitted for anthropic, got %+v", anthCfgRes.ConfigOptions)
		}
	}
	if caps, _ := anthCfgRes.Meta["capabilities"].(map[string]any); caps["protocol"] != "anthropic" {
		t.Fatalf("expected _meta.capabilities.protocol=anthropic, got %+v", anthCfgRes.Meta)
	}
	send(map[string]any{"jsonrpc": "2.0", "id": 12, "method": "session/set_config_option", "params": map[string]any{"sessionId": sr.SessionID, "configId": "model", "value": "claude-test"}})
	if r := waitResp(); r.Error != nil || !strings.Contains(string(r.Result), `"currentValue":"claude-test"`) {
		t.Fatalf("session/set_config_option model failed: %+v", r)
	}
	send(map[string]any{"jsonrpc": "2.0", "id": 13, "method": "session/set_config_option", "params": map[string]any{"sessionId": sr.SessionID, "configId": "permission_mode", "value": "full_auto"}})
	if r := waitResp(); r.Error != nil || !strings.Contains(string(r.Result), `"currentValue":"full_auto"`) {
		t.Fatalf("session/set_config_option permission_mode failed: %+v", r)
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

func startTestACPServer(t *testing.T, cfg config.Config, prov llm.Provider) (send func(any), readResp func(id string) RPCMessage, readNotifs func() []RPCMessage, cleanup func()) {
	t.Helper()
	c2sR, c2sW := io.Pipe()
	s2cR, s2cW := io.Pipe()
	srv := NewServer(ServerConfig{
		Version:      "test-v2.17",
		Config:       cfg,
		Provider:     prov,
		SessionStore: session.NewStore(cfg.SessionDir),
		LogWriter:    io.Discard,
	}, c2sR, s2cW)

	ctx, cancel := context.WithCancel(context.Background())
	srvDone := make(chan error, 1)
	go func() { srvDone <- srv.Serve(ctx) }()

	var writeMu sync.Mutex
	send = func(msg any) {
		raw, err := json.Marshal(msg)
		if err != nil {
			t.Fatal(err)
		}
		writeMu.Lock()
		_, _ = c2sW.Write(append(raw, '\n'))
		writeMu.Unlock()
	}

	var mu sync.Mutex
	resps := make(map[string]RPCMessage)
	respCh := make(chan struct{}, 64)
	var notifs []RPCMessage
	go func() {
		sc := bufio.NewScanner(s2cR)
		sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
		for sc.Scan() {
			var msg RPCMessage
			if json.Unmarshal(sc.Bytes(), &msg) != nil {
				continue
			}
			if msg.Method != "" && len(msg.ID) > 0 {
				// Answer reverse fs/read_text_file requests in tests so Preview() never blocks.
				if msg.Method == "fs/read_text_file" {
					send(map[string]any{"jsonrpc": "2.0", "id": json.RawMessage(msg.ID), "result": map[string]any{"content": ""}})
				} else {
					send(map[string]any{"jsonrpc": "2.0", "id": json.RawMessage(msg.ID), "error": map[string]any{"code": ErrCodeMethodNotFound, "message": "unexpected reverse call: " + msg.Method}})
				}
				continue
			}
			mu.Lock()
			if msg.Method == "" && len(msg.ID) > 0 {
				resps[decodeIDKey(msg.ID)] = msg
				select {
				case respCh <- struct{}{}:
				default:
				}
			} else if msg.Method != "" && len(msg.ID) == 0 {
				notifs = append(notifs, msg)
			}
			mu.Unlock()
		}
	}()

	readResp = func(id string) RPCMessage {
		deadline := time.After(5 * time.Second)
		for {
			mu.Lock()
			m, ok := resps[id]
			if ok {
				delete(resps, id)
				mu.Unlock()
				return m
			}
			mu.Unlock()
			select {
			case <-respCh:
			case <-deadline:
				t.Fatalf("timed out waiting for RPC response id=%s", id)
			}
		}
	}
	readNotifs = func() []RPCMessage {
		mu.Lock()
		defer mu.Unlock()
		out := make([]RPCMessage, len(notifs))
		copy(out, notifs)
		return out
	}
	cleanup = func() {
		_ = c2sW.Close()
		cancel()
		select {
		case <-srvDone:
		case <-time.After(3 * time.Second):
		}
	}
	return send, readResp, readNotifs, cleanup
}

func TestACPReadOnlyBlocksLocalWriteAndShellFallback(t *testing.T) {
	ws := t.TempDir()
	sessDir := t.TempDir()
	target := filepath.Join(ws, "blocked.txt")
	shellMarker := filepath.Join(ws, "shell_ran.txt")

	prov := &acpScriptProvider{
		steps: []func(context.Context) (*llm.Message, llm.Usage, error){
			func(context.Context) (*llm.Message, llm.Usage, error) {
				return &llm.Message{
					Role: llm.RoleAssistant,
					Content: []llm.ContentBlock{
						{Type: "tool_use", ToolCallID: "w1", ToolName: "write_file", Arguments: `{"path":"blocked.txt","content":"nope"}`},
						{Type: "tool_use", ToolCallID: "s1", ToolName: "shell", Arguments: `{"command":"echo bad > shell_ran.txt"}`},
					},
				}, llm.Usage{InputTokens: 10, OutputTokens: 5}, nil
			},
			func(context.Context) (*llm.Message, llm.Usage, error) {
				msg := llm.TextMessage(llm.RoleAssistant, "done")
				return &msg, llm.Usage{InputTokens: 20, OutputTokens: 5}, nil
			},
		},
	}

	cfg := config.Default()
	cfg.DefaultMode = "build" // Verify permission_mode=read_only still blocks even if mode is build
	cfg.PermissionMode = "read_only"
	cfg.SessionDir = sessDir

	send, readResp, readNotifs, cleanup := startTestACPServer(t, cfg, prov)
	defer cleanup()

	send(map[string]any{
		"jsonrpc": "2.0", "id": 1, "method": "initialize",
		"params": map[string]any{
			"protocolVersion":    1,
			"clientCapabilities": map[string]any{"fs": map[string]any{"readTextFile": true, "writeTextFile": false}, "terminal": false},
		},
	})
	if r := readResp("1"); r.Error != nil {
		t.Fatalf("initialize error: %+v", r.Error)
	}

	send(map[string]any{"jsonrpc": "2.0", "id": 2, "method": "session/new", "params": map[string]any{"cwd": ws}})
	srResp := readResp("2")
	var sr SessionResult
	if err := json.Unmarshal(srResp.Result, &sr); err != nil {
		t.Fatal(err)
	}

	// Process-level read_only must reject escalation to full_auto or ask, while accepting read_only idempotently.
	send(map[string]any{"jsonrpc": "2.0", "id": 10, "method": "session/set_config_option", "params": map[string]any{"sessionId": sr.SessionID, "configId": "permission_mode", "value": "full_auto"}})
	if r := readResp("10"); r.Error == nil || r.Error.Code != ErrCodeInvalidParams {
		t.Fatalf("expected -32602 rejecting full_auto under read_only lock, got %+v", r)
	}
	send(map[string]any{"jsonrpc": "2.0", "id": 11, "method": "session/set_config_option", "params": map[string]any{"sessionId": sr.SessionID, "configId": "permission_mode", "value": "ask"}})
	if r := readResp("11"); r.Error == nil || r.Error.Code != ErrCodeInvalidParams {
		t.Fatalf("expected -32602 rejecting ask under read_only lock, got %+v", r)
	}
	send(map[string]any{"jsonrpc": "2.0", "id": 12, "method": "session/set_config_option", "params": map[string]any{"sessionId": sr.SessionID, "configId": "permission_mode", "value": "read_only"}})
	if r := readResp("12"); r.Error != nil {
		t.Fatalf("expected idempotent read_only config update to succeed, got %+v", r.Error)
	}

	// Verify delegate direct hard lock (never returns used=false / ErrDelegateUnavailable).
	fsDel := NewClientFSDelegate(nil, sr.SessionID, ClientCapabilities{FS: &ClientFSCaps{WriteTextFile: false}}, func() bool { return true })
	if used, err := fsDel.WriteTextFile(context.Background(), target, "x"); !used || err == nil {
		t.Fatalf("expected FS delegate hard lock in read_only, got used=%v err=%v", used, err)
	}
	termDel := NewClientTerminalDelegate(nil, sr.SessionID, ClientCapabilities{Terminal: false}, func() bool { return true })
	if _, _, used, err := termDel.RunCommand(context.Background(), "echo x", ws); !used || err == nil {
		t.Fatalf("expected Terminal delegate hard lock in read_only, got used=%v err=%v", used, err)
	}

	send(map[string]any{
		"jsonrpc": "2.0", "id": 3, "method": "session/prompt",
		"params": map[string]any{"sessionId": sr.SessionID, "prompt": []map[string]any{{"type": "text", "text": "try write and shell"}}},
	})
	if r := readResp("3"); r.Error != nil {
		t.Fatalf("prompt error: %+v", r.Error)
	}
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Fatalf("blocked.txt must not be created in read_only mode")
	}
	if _, err := os.Stat(shellMarker); !os.IsNotExist(err) {
		t.Fatalf("shell_ran.txt must not be created in read_only mode")
	}

	// /undo must also be rejected in read_only mode.
	send(map[string]any{
		"jsonrpc": "2.0", "id": 4, "method": "session/prompt",
		"params": map[string]any{"sessionId": sr.SessionID, "prompt": []map[string]any{{"type": "text", "text": "/undo"}}},
	})
	if r := readResp("4"); r.Error != nil {
		t.Fatalf("/undo RPC error: %+v", r.Error)
	}

	var w1Failed, s1Failed, undoDenied bool
	for _, n := range readNotifs() {
		raw := string(n.Params)
		if strings.Contains(raw, `"tool_call_update"`) && strings.Contains(raw, `"toolCallId":"w1"`) && strings.Contains(raw, `"status":"failed"`) {
			w1Failed = true
		}
		if strings.Contains(raw, `"tool_call_update"`) && strings.Contains(raw, `"toolCallId":"s1"`) && strings.Contains(raw, `"status":"failed"`) {
			s1Failed = true
		}
		if strings.Contains(raw, "undo is disabled in read-only") {
			undoDenied = true
		}
	}
	if !w1Failed || !s1Failed {
		t.Fatalf("expected w1 and s1 tool_call_update status=failed, got w1Failed=%v s1Failed=%v", w1Failed, s1Failed)
	}
	if !undoDenied {
		t.Fatalf("expected /undo notification reporting read-only rejection")
	}
}

func TestACPSessionSteeringInjectsWhileActiveAndRejectsWhenIdle(t *testing.T) {
	ws := t.TempDir()
	sessDir := t.TempDir()
	step1Started := make(chan struct{})
	releaseStep1 := make(chan struct{})
	var seenSteering bool
	var mu sync.Mutex

	prov := &acpScriptProvider{}
	prov.steps = []func(context.Context) (*llm.Message, llm.Usage, error){
		func(ctx context.Context) (*llm.Message, llm.Usage, error) {
			close(step1Started)
			select {
			case <-releaseStep1:
			case <-ctx.Done():
				return nil, llm.Usage{}, ctx.Err()
			}
			return &llm.Message{
				Role: llm.RoleAssistant,
				Content: []llm.ContentBlock{
					{Type: "tool_use", ToolCallID: "t1", ToolName: "update_todo_list", Arguments: `{"todos":[{"id":"1","content":"work","status":"in_progress"}]}`},
				},
			}, llm.Usage{InputTokens: 10, OutputTokens: 5}, nil
		},
		func(context.Context) (*llm.Message, llm.Usage, error) {
			prov.mu.Lock()
			req := prov.lastRequest
			prov.mu.Unlock()
			if req != nil {
				for _, m := range req.Messages {
					if m.Role == llm.RoleUser && strings.Contains(m.PlainText(), "STEER_NOTE_42") {
						mu.Lock()
						seenSteering = true
						mu.Unlock()
					}
				}
			}
			msg := llm.TextMessage(llm.RoleAssistant, "steered done")
			return &msg, llm.Usage{InputTokens: 20, OutputTokens: 5}, nil
		},
	}

	cfg := config.Default()
	cfg.PermissionMode = "full_auto"
	cfg.SessionDir = sessDir

	send, readResp, _, cleanup := startTestACPServer(t, cfg, prov)
	defer cleanup()

	// initialize advertises _meta.steering.supported=true.
	send(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "initialize", "params": map[string]any{"protocolVersion": 1}})
	var initRes InitializeResult
	if err := json.Unmarshal(readResp("1").Result, &initRes); err != nil {
		t.Fatal(err)
	}
	steeringMeta, _ := initRes.AgentCapabilities.Meta["steering"].(map[string]any)
	if steeringMeta == nil || steeringMeta["supported"] != true {
		t.Fatalf("expected _meta.steering.supported=true, got %+v", initRes.AgentCapabilities.Meta)
	}

	send(map[string]any{"jsonrpc": "2.0", "id": 2, "method": "session/new", "params": map[string]any{"cwd": ws}})
	var sr SessionResult
	if err := json.Unmarshal(readResp("2").Result, &sr); err != nil {
		t.Fatal(err)
	}

	// Unknown session -> -32602.
	send(map[string]any{"jsonrpc": "2.0", "id": 3, "method": "_session/steering", "params": map[string]any{"sessionId": "missing", "prompt": []map[string]any{{"type": "text", "text": "hi"}}}})
	if r := readResp("3"); r.Error == nil || r.Error.Code != ErrCodeInvalidParams {
		t.Fatalf("expected -32602 for unknown session, got %+v", r)
	}

	// Idle session -> -32600.
	send(map[string]any{"jsonrpc": "2.0", "id": 4, "method": "_session/steering", "params": map[string]any{"sessionId": sr.SessionID, "prompt": []map[string]any{{"type": "text", "text": "hi"}}}})
	if r := readResp("4"); r.Error == nil || r.Error.Code != ErrCodeInvalidRequest {
		t.Fatalf("expected -32600 when idle, got %+v", r)
	}

	// Start active turn.
	send(map[string]any{"jsonrpc": "2.0", "id": 5, "method": "session/prompt", "params": map[string]any{"sessionId": sr.SessionID, "prompt": []map[string]any{{"type": "text", "text": "start"}}}})
	<-step1Started

	// Empty prompt while active -> -32602.
	send(map[string]any{"jsonrpc": "2.0", "id": 6, "method": "_session/steering", "params": map[string]any{"sessionId": sr.SessionID, "prompt": []map[string]any{}}})
	if r := readResp("6"); r.Error == nil || r.Error.Code != ErrCodeInvalidParams {
		t.Fatalf("expected -32602 for empty steering prompt, got %+v", r)
	}

	// Valid steering while active -> {"accepted": true}.
	send(map[string]any{"jsonrpc": "2.0", "id": 7, "method": "_session/steering", "params": map[string]any{"sessionId": sr.SessionID, "prompt": []map[string]any{{"type": "text", "text": "STEER_NOTE_42"}}}})
	steerResp := readResp("7")
	if steerResp.Error != nil {
		t.Fatalf("expected steering accepted, got error %+v", steerResp.Error)
	}
	var steerOut map[string]any
	_ = json.Unmarshal(steerResp.Result, &steerOut)
	if steerOut["accepted"] != true {
		t.Fatalf("expected accepted=true, got %+v", steerOut)
	}

	close(releaseStep1)
	if r := readResp("5"); r.Error != nil {
		t.Fatalf("prompt failed: %+v", r.Error)
	}
	mu.Lock()
	got := seenSteering
	mu.Unlock()
	if !got {
		t.Fatalf("expected injected STEER_NOTE_42 in step 2 LLM request")
	}
}

func TestDisableGitCheckpointLeavesBuiltinGitUntouched(t *testing.T) {
	ws := t.TempDir()
	sessDir := t.TempDir()
	runGit := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", ws}, args...)...)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v failed: %v\n%s", args, err, string(out))
		}
		return strings.TrimSpace(string(out))
	}
	runGit("init")
	runGit("config", "core.autocrlf", "false")
	runGit("config", "user.email", "t@example.com")
	runGit("config", "user.name", "Tester")
	if err := os.WriteFile(filepath.Join(ws, "a.txt"), []byte("v1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit("add", "a.txt")
	runGit("commit", "-m", "init")

	countObjects := func() int {
		t.Helper()
		var n int
		_ = filepath.Walk(filepath.Join(ws, ".git", "objects"), func(path string, info os.FileInfo, err error) error {
			if err == nil && !info.IsDir() {
				n++
			}
			return nil
		})
		return n
	}
	before := countObjects()

	prov := &acpScriptProvider{
		steps: []func(context.Context) (*llm.Message, llm.Usage, error){
			func(context.Context) (*llm.Message, llm.Usage, error) {
				return &llm.Message{
					Role: llm.RoleAssistant,
					Content: []llm.ContentBlock{
						{Type: "tool_use", ToolCallID: "w1", ToolName: "write_file", Arguments: `{"path":"a.txt","content":"v2\n"}`},
					},
				}, llm.Usage{InputTokens: 10, OutputTokens: 5}, nil
			},
			func(context.Context) (*llm.Message, llm.Usage, error) {
				msg := llm.TextMessage(llm.RoleAssistant, "updated")
				return &msg, llm.Usage{InputTokens: 15, OutputTokens: 5}, nil
			},
		},
	}

	cfg := config.Default()
	cfg.PermissionMode = "full_auto"
	cfg.DisableGitCheckpoint = true
	cfg.SessionDir = sessDir

	send, readResp, readNotifs, cleanup := startTestACPServer(t, cfg, prov)
	defer cleanup()

	send(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "session/new", "params": map[string]any{"cwd": ws}})
	var sr SessionResult
	if err := json.Unmarshal(readResp("1").Result, &sr); err != nil {
		t.Fatal(err)
	}
	send(map[string]any{"jsonrpc": "2.0", "id": 2, "method": "session/prompt", "params": map[string]any{"sessionId": sr.SessionID, "prompt": []map[string]any{{"type": "text", "text": "update a.txt"}}}})
	if r := readResp("2"); r.Error != nil {
		t.Fatalf("prompt failed: %+v", r.Error)
	}
	if after := countObjects(); after != before {
		t.Fatalf("expected .git/objects count unchanged (%d -> %d) when DisableGitCheckpoint=true", before, after)
	}

	send(map[string]any{"jsonrpc": "2.0", "id": 3, "method": "session/prompt", "params": map[string]any{"sessionId": sr.SessionID, "prompt": []map[string]any{{"type": "text", "text": "/undo"}}}})
	_ = readResp("3")
	foundMsg := false
	for _, n := range readNotifs() {
		if strings.Contains(string(n.Params), "git checkpointing is disabled in this session") {
			foundMsg = true
		}
	}
	if !foundMsg {
		t.Fatalf("expected /undo to report git checkpointing is disabled")
	}
}

func TestACPSessionConfigOptionsIncludesConfiguredModels(t *testing.T) {
	ws := t.TempDir()
	extraRoot := t.TempDir()
	sessDir := t.TempDir()

	cfg := config.Default()
	cfg.SessionDir = sessDir
	cfg.Provider.Model = "default-m"
	cfg.Provider.Models = []config.ModelConfig{
		{ID: "m-alpha"},
		{ID: "default-m"},
		{ID: "m-beta"},
		{ID: "m-alpha"},
	}

	send, readResp, _, cleanup := startTestACPServer(t, cfg, &acpScriptProvider{})
	defer cleanup()

	// Invalid relative _meta.additionalRoots -> -32602.
	send(map[string]any{
		"jsonrpc": "2.0", "id": 1, "method": "session/new",
		"params": map[string]any{"cwd": ws, "_meta": map[string]any{"additionalRoots": []string{"rel/path"}}},
	})
	if r := readResp("1"); r.Error == nil || r.Error.Code != ErrCodeInvalidParams {
		t.Fatalf("expected -32602 for relative _meta.additionalRoots, got %+v", r)
	}

	// Valid absolute _meta.additionalRoots succeeds and returns deduplicated model options.
	send(map[string]any{
		"jsonrpc": "2.0", "id": 2, "method": "session/new",
		"params": map[string]any{"cwd": ws, "_meta": map[string]any{"additionalRoots": []string{extraRoot}}},
	})
	var sr SessionResult
	if err := json.Unmarshal(readResp("2").Result, &sr); err != nil {
		t.Fatal(err)
	}
	var modelOpt *ConfigOption
	for i := range sr.ConfigOptions {
		if sr.ConfigOptions[i].ID == "model" {
			modelOpt = &sr.ConfigOptions[i]
			break
		}
	}
	if modelOpt == nil {
		t.Fatalf("model configOption missing: %+v", sr.ConfigOptions)
	}
	want := []string{"default-m", "m-alpha", "m-beta"}
	if len(modelOpt.Options) != len(want) {
		t.Fatalf("expected model options %v, got %+v", want, modelOpt.Options)
	}
	for i, w := range want {
		if modelOpt.Options[i].Value != w {
			t.Fatalf("expected modelOpt[%d]=%q, got %q", i, w, modelOpt.Options[i].Value)
		}
	}
}

func TestACPMultimodalImagePromptAndEffortOptions(t *testing.T) {
	ws := t.TempDir()
	sessDir := t.TempDir()
	prov := &acpScriptProvider{}
	cfg := config.Default()
	cfg.SessionDir = sessDir

	send, readResp, _, cleanup := startTestACPServer(t, cfg, prov)
	defer cleanup()

	// initialize advertises promptCapabilities.image=true.
	send(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "initialize", "params": map[string]any{"protocolVersion": 1}})
	var initRes InitializeResult
	if err := json.Unmarshal(readResp("1").Result, &initRes); err != nil {
		t.Fatal(err)
	}
	if !initRes.AgentCapabilities.PromptCapabilities.Image {
		t.Fatalf("expected promptCapabilities.image=true")
	}

	send(map[string]any{"jsonrpc": "2.0", "id": 2, "method": "session/new", "params": map[string]any{"cwd": ws}})
	var sr SessionResult
	if err := json.Unmarshal(readResp("2").Result, &sr); err != nil {
		t.Fatal(err)
	}
	var effortVals []string
	for _, opt := range sr.ConfigOptions {
		if opt.ID == "effort" {
			for _, v := range opt.Options {
				effortVals = append(effortVals, v.Value)
			}
		}
	}
	joined := strings.Join(effortVals, ",")
	if !strings.Contains(joined, "none") || !strings.Contains(joined, "max") {
		t.Fatalf("expected effort options to include none and max, got %v", effortVals)
	}

	send(map[string]any{
		"jsonrpc": "2.0", "id": 3, "method": "session/prompt",
		"params": map[string]any{
			"sessionId": sr.SessionID,
			"prompt": []map[string]any{
				{"type": "text", "text": "describe this"},
				{"type": "image", "mimeType": "image/png", "data": "iVBORw0KGgo=", "detail": "low"},
			},
		},
	})
	if r := readResp("3"); r.Error != nil {
		t.Fatalf("multimodal prompt failed: %+v", r.Error)
	}
	prov.mu.Lock()
	req := prov.lastRequest
	prov.mu.Unlock()
	if req == nil || len(req.Messages) == 0 {
		t.Fatalf("expected provider to receive prompt request")
	}
	var sawImg bool
	for _, b := range req.Messages[0].Content {
		if b.Type == "image" && b.MIMEType == "image/png" && b.ImageData == "iVBORw0KGgo=" && b.ImageDetail == "low" {
			sawImg = true
		}
	}
	if !sawImg {
		t.Fatalf("expected image ContentBlock forwarded to provider, got %+v", req.Messages[0].Content)
	}

	// Whitespace-only text prompt must be rejected with -32602.
	send(map[string]any{
		"jsonrpc": "2.0", "id": 4, "method": "session/prompt",
		"params": map[string]any{
			"sessionId": sr.SessionID,
			"prompt":    []map[string]any{{"type": "text", "text": "   \n\t  "}},
		},
	})
	if r := readResp("4"); r.Error == nil || r.Error.Code != ErrCodeInvalidParams {
		t.Fatalf("expected -32602 for whitespace-only prompt, got %+v", r)
	}

	// Adjacent text blocks must be joined with newline.
	send(map[string]any{
		"jsonrpc": "2.0", "id": 5, "method": "session/prompt",
		"params": map[string]any{
			"sessionId": sr.SessionID,
			"prompt": []map[string]any{
				{"type": "text", "text": "line1"},
				{"type": "text", "text": "line2"},
			},
		},
	})
	if r := readResp("5"); r.Error != nil {
		t.Fatalf("multi-text prompt failed: %+v", r.Error)
	}
	prov.mu.Lock()
	req2 := prov.lastRequest
	prov.mu.Unlock()
	lastMsg := req2.Messages[len(req2.Messages)-1]
	if lastMsg.PlainText() != "line1\nline2" {
		t.Fatalf("expected multi-text prompt joined with newline, got %q", lastMsg.PlainText())
	}
}

func TestACPProviderRuntimeInjectionAndPersistedFallback(t *testing.T) {
	ws := t.TempDir()
	sessDir := t.TempDir()
	homeDir := t.TempDir()
	cfgPath := filepath.Join(homeDir, "config.toml")
	origTOML := `defaultProvider = "persisted"

[providers.persisted]
type = "openai"
baseURL = "http://127.0.0.1:1/v1"
apiKey = "sk-persisted-fallback"
defaultModel = "persisted-model"
`
	if err := os.WriteFile(cfgPath, []byte(origTOML), 0o600); err != nil {
		t.Fatal(err)
	}

	var fallbackHits, injectedHits int
	var mu sync.Mutex
	srvFallback := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		fallbackHits++
		mu.Unlock()
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"from fallback\"},\"finish_reason\":\"stop\"}]}\n\n")
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer srvFallback.Close()
	srvInjected := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		if r.Header.Get("Authorization") == "Bearer sk-runtime-only-secret" {
			injectedHits++
		}
		mu.Unlock()
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"from injected\"},\"finish_reason\":\"stop\"}]}\n\n")
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer srvInjected.Close()

	cfg := config.Default()
	cfg.SessionDir = sessDir
	cfg.DefaultProvider = "persisted"
	cfg.ConfigFile = cfgPath
	cfg.Providers = map[string]config.ProviderConfig{
		"persisted": {
			Name:    "persisted",
			Type:    "openai",
			BaseURL: srvFallback.URL + "/v1",
			APIKey:  "sk-persisted-fallback",
			Model:   "persisted-model",
			Models:  []config.ModelConfig{{ID: "persisted-model"}},
		},
	}
	cfg.Provider = cfg.Providers["persisted"]

	send, readResp, _, cleanup := startTestACPServer(t, cfg, nil)
	defer cleanup()

	// 1. initialize advertises _meta.providerInjection.supported = true.
	send(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "initialize", "params": map[string]any{"protocolVersion": 1}})
	var initRes InitializeResult
	if err := json.Unmarshal(readResp("1").Result, &initRes); err != nil {
		t.Fatal(err)
	}
	pi, _ := initRes.AgentCapabilities.Meta["providerInjection"].(map[string]any)
	if pi == nil || pi["supported"] != true {
		t.Fatalf("expected _meta.providerInjection.supported=true, got %+v", initRes.AgentCapabilities.Meta)
	}

	// 2. session/new WITHOUT _meta.provider falls back to persisted config.
	send(map[string]any{"jsonrpc": "2.0", "id": 2, "method": "session/new", "params": map[string]any{"cwd": ws}})
	var sr1 SessionResult
	if err := json.Unmarshal(readResp("2").Result, &sr1); err != nil {
		t.Fatal(err)
	}
	send(map[string]any{"jsonrpc": "2.0", "id": 3, "method": "session/prompt", "params": map[string]any{"sessionId": sr1.SessionID, "prompt": []map[string]any{{"type": "text", "text": "hi"}}}})
	if r := readResp("3"); r.Error != nil {
		t.Fatalf("fallback prompt failed: %+v", r.Error)
	}

	// 3. session/new WITH _meta.provider injects runtime-only provider with custom model metadata.
	send(map[string]any{
		"jsonrpc": "2.0", "id": 4, "method": "session/new",
		"params": map[string]any{
			"cwd": ws,
			"_meta": map[string]any{
				"provider": map[string]any{
					"name":    "host-ds",
					"type":    "deepseek",
					"baseURL": srvInjected.URL + "/v1",
					"apiKey":  "sk-runtime-only-secret",
					"model":   "ds-custom",
					"models": []any{
						"ds-custom",
						map[string]any{"id": "ds-pro", "contextWindow": 256000, "reasoningEffort": "max"},
					},
				},
			},
		},
	})
	var sr2 SessionResult
	if err := json.Unmarshal(readResp("4").Result, &sr2); err != nil {
		t.Fatal(err)
	}
	var provFound, modelFound bool
	for _, opt := range sr2.ConfigOptions {
		if opt.ID == "provider" && opt.CurrentValue == "host-ds" {
			provFound = true
		}
		if opt.ID == "model" && opt.CurrentValue == "ds-custom" && len(opt.Options) == 2 {
			modelFound = true
		}
	}
	if !provFound || !modelFound {
		t.Fatalf("expected injected provider/model in configOptions, got %+v", sr2.ConfigOptions)
	}
	send(map[string]any{"jsonrpc": "2.0", "id": 5, "method": "session/prompt", "params": map[string]any{"sessionId": sr2.SessionID, "prompt": []map[string]any{{"type": "text", "text": "hi"}}}})
	if r := readResp("5"); r.Error != nil {
		t.Fatalf("injected prompt failed: %+v", r.Error)
	}

	mu.Lock()
	fb, inj := fallbackHits, injectedHits
	mu.Unlock()
	if fb != 1 || inj != 1 {
		t.Fatalf("expected fallbackHits=1 and injectedHits=1, got fb=%d inj=%d", fb, inj)
	}

	// Verify config.toml was NOT modified and session JSONL does NOT contain apiKey.
	afterTOML, err := os.ReadFile(cfgPath)
	if err != nil || string(afterTOML) != origTOML {
		t.Fatalf("ACP injection must never modify config.toml; err=%v got:\n%s", err, string(afterTOML))
	}
	matches, _ := filepath.Glob(filepath.Join(sessDir, "*", "*.jsonl"))
	for _, p := range matches {
		data, _ := os.ReadFile(p)
		if strings.Contains(string(data), "sk-runtime-only-secret") || strings.Contains(string(data), "sk-persisted-fallback") {
			t.Fatalf("session file %s leaked plaintext API key", p)
		}
	}
}

func TestACPProviderCapabilitiesExposure(t *testing.T) {
	ws := t.TempDir()
	sessDir := t.TempDir()
	cfg := config.Default()
	cfg.SessionDir = sessDir
	cfg.DefaultProvider = "corp-ds"
	cfg.Providers = map[string]config.ProviderConfig{
		"corp-ds": {
			Name:          "corp-ds",
			Type:          "deepseek",
			BaseURL:       "http://127.0.0.1:1/v1",
			APIKey:        "sk-persisted-secret-xyz",
			Model:         "ds-fast",
			ContextWindow: 128000,
			MaxTokens:     16000,
			WebSearch:     true,
			ReadURL:       true,
			StrictTools:   true,
			Models: []config.ModelConfig{
				{ID: "ds-fast"},
				{ID: "ds-pro", ContextWindow: 256000, MaxTokens: 64000, ReasoningEffort: "max"},
			},
		},
	}
	cfg.Provider = cfg.Providers["corp-ds"]

	send, readResp, readNotifs, cleanup := startTestACPServer(t, cfg, nil)
	defer cleanup()

	// 1. initialize exposes _meta.defaultProvider & _meta.providers with redacted capabilities.
	send(map[string]any{
		"jsonrpc": "2.0", "id": 1, "method": "initialize",
		"params": map[string]any{
			"protocolVersion": 1,
			"_meta": map[string]any{
				"providers": []any{
					map[string]any{
						"name":    "inj-anth",
						"type":    "anthropic",
						"baseURL": "http://127.0.0.1:2",
						"apiKey":  "sk-injected-anth-secret",
						"model":   "claude-sonnet-4",
					},
				},
			},
		},
	})
	initRaw := readResp("1")
	if initRaw.Error != nil {
		t.Fatalf("initialize failed: %+v", initRaw.Error)
	}
	if strings.Contains(string(initRaw.Result), "sk-persisted-secret-xyz") || strings.Contains(string(initRaw.Result), "sk-injected-anth-secret") {
		t.Fatalf("initialize leaked API key: %s", string(initRaw.Result))
	}
	var initRes InitializeResult
	if err := json.Unmarshal(initRaw.Result, &initRes); err != nil {
		t.Fatal(err)
	}
	if initRes.AgentCapabilities.Meta["defaultProvider"] != "corp-ds" {
		t.Fatalf("expected defaultProvider=corp-ds, got %+v", initRes.AgentCapabilities.Meta["defaultProvider"])
	}
	initProvsRaw, err := json.Marshal(initRes.AgentCapabilities.Meta["providers"])
	if err != nil {
		t.Fatal(err)
	}
	var initProvs []ProviderDescriptor
	if err := json.Unmarshal(initProvsRaw, &initProvs); err != nil {
		t.Fatal(err)
	}
	if len(initProvs) != 2 || initProvs[0].Name != "corp-ds" || !initProvs[0].Capabilities.WebSearch || !initProvs[0].Capabilities.Configured {
		t.Fatalf("unexpected initialize provider descriptors: %+v", initProvs)
	}
	if initProvs[1].Name != "inj-anth" || initProvs[1].Capabilities.Protocol != "anthropic" || len(initProvs[1].Capabilities.ReasoningEffort) != 0 {
		t.Fatalf("unexpected injected anthropic descriptor: %+v", initProvs[1])
	}

	// 2. session/new exposes enriched ConfigOption descriptions + SessionResult._meta.
	send(map[string]any{"jsonrpc": "2.0", "id": 2, "method": "session/new", "params": map[string]any{"cwd": ws}})
	newRaw := readResp("2")
	if newRaw.Error != nil {
		t.Fatalf("session/new failed: %+v", newRaw.Error)
	}
	if strings.Contains(string(newRaw.Result), "sk-persisted-secret-xyz") || strings.Contains(string(newRaw.Result), "sk-injected-anth-secret") {
		t.Fatalf("session/new leaked API key: %s", string(newRaw.Result))
	}
	var sr SessionResult
	if err := json.Unmarshal(newRaw.Result, &sr); err != nil {
		t.Fatal(err)
	}
	if sr.Meta["activeProvider"] != "corp-ds" || sr.Meta["activeModel"] != "ds-fast" {
		t.Fatalf("unexpected SessionResult._meta: %+v", sr.Meta)
	}
	var sawEffort, sawDSProvDesc, sawFastModelDesc, sawProModelDesc bool
	for _, opt := range sr.ConfigOptions {
		switch opt.ID {
		case "effort":
			sawEffort = len(opt.Options) == 6
		case "provider":
			for _, v := range opt.Options {
				if v.Value == "corp-ds" && strings.Contains(v.Description, "deepseek") && strings.Contains(v.Description, "web_search") {
					sawDSProvDesc = true
				}
			}
		case "model":
			for _, v := range opt.Options {
				if v.Value == "ds-fast" && v.Description == "ctx 128k · max 16k" {
					sawFastModelDesc = true
				}
				if v.Value == "ds-pro" && v.Description == "ctx 256k · max 64k · effort=max" {
					sawProModelDesc = true
				}
			}
		}
	}
	if !sawEffort || !sawDSProvDesc || !sawFastModelDesc || !sawProModelDesc {
		t.Fatalf("missing expected descriptions/effort: effort=%v prov=%v fast=%v pro=%v opts=%+v", sawEffort, sawDSProvDesc, sawFastModelDesc, sawProModelDesc, sr.ConfigOptions)
	}

	// Switching to ds-pro sets effort=max; switching back to ds-fast must clear stale effort and not pollute descriptions.
	send(map[string]any{"jsonrpc": "2.0", "id": 3, "method": "session/set_config_option", "params": map[string]any{"sessionId": sr.SessionID, "configId": "model", "value": "ds-pro"}})
	var proRes SetConfigOptionResult
	if err := json.Unmarshal(readResp("3").Result, &proRes); err != nil {
		t.Fatal(err)
	}
	for _, opt := range proRes.ConfigOptions {
		if opt.ID == "model" {
			for _, v := range opt.Options {
				if v.Value == "ds-fast" && v.Description != "ctx 128k · max 16k" {
					t.Fatalf("ds-fast description polluted by active ds-pro model: %q", v.Description)
				}
			}
		}
		if opt.ID == "effort" && opt.CurrentValue != "max" {
			t.Fatalf("expected ds-pro to set effort=max, got %q", opt.CurrentValue)
		}
	}
	send(map[string]any{"jsonrpc": "2.0", "id": 31, "method": "session/set_config_option", "params": map[string]any{"sessionId": sr.SessionID, "configId": "model", "value": "ds-fast"}})
	var fastRes SetConfigOptionResult
	if err := json.Unmarshal(readResp("31").Result, &fastRes); err != nil {
		t.Fatal(err)
	}
	for _, opt := range fastRes.ConfigOptions {
		if opt.ID == "effort" && opt.CurrentValue != "default" {
			t.Fatalf("expected switching back to ds-fast to clear effort to default, got %q", opt.CurrentValue)
		}
	}

	// 3. Switch to anthropic -> omits effort, rejects non-default effort with -32602, allows default.
	send(map[string]any{"jsonrpc": "2.0", "id": 4, "method": "session/set_config_option", "params": map[string]any{"sessionId": sr.SessionID, "configId": "provider", "value": "inj-anth"}})
	anthRaw := readResp("4")
	var anthRes SetConfigOptionResult
	if err := json.Unmarshal(anthRaw.Result, &anthRes); err != nil {
		t.Fatal(err)
	}
	for _, opt := range anthRes.ConfigOptions {
		if opt.ID == "effort" {
			t.Fatalf("expected effort omitted for inj-anth, got %+v", anthRes.ConfigOptions)
		}
	}
	if caps, _ := anthRes.Meta["capabilities"].(map[string]any); caps["protocol"] != "anthropic" || caps["promptCache"] != true {
		t.Fatalf("unexpected inj-anth capabilities meta: %+v", anthRes.Meta)
	}

	send(map[string]any{"jsonrpc": "2.0", "id": 5, "method": "session/set_config_option", "params": map[string]any{"sessionId": sr.SessionID, "configId": "effort", "value": "high"}})
	if r := readResp("5"); r.Error == nil || r.Error.Code != ErrCodeInvalidParams {
		t.Fatalf("expected -32602 rejecting non-default effort on anthropic, got %+v", r)
	}
	send(map[string]any{"jsonrpc": "2.0", "id": 6, "method": "session/set_config_option", "params": map[string]any{"sessionId": sr.SessionID, "configId": "effort", "value": "default"}})
	if r := readResp("6"); r.Error != nil {
		t.Fatalf("expected effort=default allowed on anthropic, got %+v", r.Error)
	}

	// 4. Switch to gemini -> omits effort, reports promptCache=false, uses gemini default model, and does not leak corp-ds models.
	send(map[string]any{"jsonrpc": "2.0", "id": 7, "method": "session/set_config_option", "params": map[string]any{"sessionId": sr.SessionID, "configId": "provider", "value": "gemini"}})
	var gemRes SetConfigOptionResult
	if err := json.Unmarshal(readResp("7").Result, &gemRes); err != nil {
		t.Fatal(err)
	}
	if caps, _ := gemRes.Meta["capabilities"].(map[string]any); caps["protocol"] != "gemini" || caps["promptCache"] != false {
		t.Fatalf("unexpected gemini capabilities meta: %+v", gemRes.Meta)
	}
	for _, opt := range gemRes.ConfigOptions {
		if opt.ID == "model" {
			if opt.CurrentValue != config.DefaultModelForType("gemini") {
				t.Fatalf("expected gemini default model %q, got %q", config.DefaultModelForType("gemini"), opt.CurrentValue)
			}
			for _, v := range opt.Options {
				if v.Value == "ds-fast" || v.Value == "ds-pro" {
					t.Fatalf("gemini model options leaked corp-ds model %q: %+v", v.Value, opt.Options)
				}
			}
		}
	}

	// Concurrent config/mode updates must be race-free under -race.
	var rwg sync.WaitGroup
	for i := 0; i < 6; i++ {
		i := i
		rwg.Add(2)
		go func() {
			defer rwg.Done()
			send(map[string]any{"jsonrpc": "2.0", "id": fmt.Sprintf("race-m-%d", i), "method": "session/set_mode", "params": map[string]any{"sessionId": sr.SessionID, "modeId": "plan"}})
		}()
		go func() {
			defer rwg.Done()
			target := "gemini"
			if i%2 == 0 {
				target = "corp-ds"
			}
			send(map[string]any{"jsonrpc": "2.0", "id": fmt.Sprintf("race-p-%d", i), "method": "session/set_config_option", "params": map[string]any{"sessionId": sr.SessionID, "configId": "provider", "value": target}})
		}()
	}
	rwg.Wait()
	for i := 0; i < 6; i++ {
		_ = readResp(fmt.Sprintf("race-m-%d", i))
		_ = readResp(fmt.Sprintf("race-p-%d", i))
	}

	// 5. Switch back to corp-ds -> effort restored & config_option_update includes _meta.
	send(map[string]any{"jsonrpc": "2.0", "id": 8, "method": "session/set_config_option", "params": map[string]any{"sessionId": sr.SessionID, "configId": "provider", "value": "corp-ds"}})
	var backRes SetConfigOptionResult
	if err := json.Unmarshal(readResp("8").Result, &backRes); err != nil {
		t.Fatal(err)
	}
	var restoredEffort bool
	for _, opt := range backRes.ConfigOptions {
		if opt.ID == "effort" && len(opt.Options) == 6 {
			restoredEffort = true
		}
	}
	if !restoredEffort {
		t.Fatalf("expected effort restored after switching back to corp-ds: %+v", backRes.ConfigOptions)
	}
	notifs := readNotifs()
	var sawMetaUpdate bool
	for _, n := range notifs {
		p := string(n.Params)
		if strings.Contains(p, "sk-persisted-secret-xyz") || strings.Contains(p, "sk-injected-anth-secret") {
			t.Fatalf("session/update leaked API key: %s", p)
		}
		if strings.Contains(p, `"config_option_update"`) && strings.Contains(p, `"_meta"`) && strings.Contains(p, `"webSearch":true`) {
			sawMetaUpdate = true
		}
	}
	if !sawMetaUpdate {
		t.Fatalf("expected config_option_update to include _meta with capabilities")
	}
}

func TestACPSkillsMultiRootMetaStatusReloadAndGlobalRead(t *testing.T) {
	tmp := t.TempDir()
	ws := filepath.Join(tmp, "ws")
	extraRoot := filepath.Join(tmp, "data-repo")
	workorchHome := filepath.Join(tmp, "workorch-home")
	shHome := filepath.Join(tmp, "skill-hub-home")
	t.Setenv("WORKORCH_HOME", workorchHome)
	t.Setenv("SKILL_HUB_HOME", shHome)

	for _, d := range []string{ws, filepath.Join(extraRoot, ".git"), filepath.Join(shHome, "global", "skills", "hub-skill"), filepath.Join(extraRoot, ".agents", "skills", "data-skill")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	globalSkillPath := filepath.Join(shHome, "global", "skills", "hub-skill", "SKILL.md")
	if err := os.WriteFile(globalSkillPath, []byte("---\nname: hub-skill\ndescription: Global skill\nmetadata:\n  version: \"1.5.0\"\n---\nhub-skill-secret-body\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	dataSkillPath := filepath.Join(extraRoot, ".agents", "skills", "data-skill", "SKILL.md")
	if err := os.WriteFile(dataSkillPath, []byte("---\nname: data-skill\ndescription: Data root skill\n---\ndata-skill-body\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	var llmStep int
	mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		llmStep++
		w.Header().Set("Content-Type", "text/event-stream")
		if llmStep == 1 {
			rawArgs, _ := json.Marshal(fmt.Sprintf(`{"path":%q}`, globalSkillPath))
			fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"tool_calls\":[{\"index\":0,\"id\":\"call1\",\"function\":{\"name\":\"read_file\",\"arguments\":%s}}]},\"finish_reason\":\"tool_calls\"}]}\n\n", string(rawArgs))
			fmt.Fprint(w, "data: [DONE]\n\n")
			return
		}
		body, _ := io.ReadAll(r.Body)
		if !strings.Contains(string(body), "hub-skill-secret-body") {
			fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"MISSING_SKILL_BODY\"},\"finish_reason\":\"stop\"}]}\n\n")
		} else {
			fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"READ_GLOBAL_OK\"},\"finish_reason\":\"stop\"}]}\n\n")
		}
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer mock.Close()

	cfg := config.Default()
	cfg.DefaultMode = "plan"
	cfg.PermissionMode = "read_only"
	cfg.SessionDir = t.TempDir()
	cfg.Provider = config.ProviderConfig{Name: "openai", Type: "openai", BaseURL: mock.URL, APIKey: "k", Model: "mock"}

	clientR, agentW := io.Pipe()
	agentR, clientW := io.Pipe()
	srv := NewServer(ServerConfig{
		Version:      "0.4.0",
		Config:       cfg,
		SessionStore: session.NewStore(cfg.SessionDir),
		LogWriter:    io.Discard,
	}, agentR, agentW)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		done <- srv.Serve(ctx)
		_ = agentW.Close()
	}()

	var mu sync.Mutex
	resps := make(map[string]RPCMessage)
	var notifs []RPCMessage
	readDone := make(chan struct{})
	go func() {
		defer close(readDone)
		sc := bufio.NewScanner(clientR)
		sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
		for sc.Scan() {
			var msg RPCMessage
			if err := json.Unmarshal(sc.Bytes(), &msg); err != nil {
				continue
			}
			// Reject any client fs/read_text_file request to prove global skills bypass host sandbox delegation.
			if msg.Method == "fs/read_text_file" {
				errResp := map[string]any{"jsonrpc": "2.0", "id": json.RawMessage(msg.ID), "error": map[string]any{"code": -32000, "message": "host sandbox denied global skill"}}
				b, _ := json.Marshal(errResp)
				_, _ = clientW.Write(append(b, '\n'))
				continue
			}
			mu.Lock()
			if len(msg.ID) > 0 && msg.Method == "" {
				resps[strings.TrimSpace(string(msg.ID))] = msg
			} else if msg.Method != "" {
				notifs = append(notifs, msg)
			}
			mu.Unlock()
		}
	}()

	sendReq := func(id string, method string, params any) RPCMessage {
		b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": json.RawMessage(id), "method": method, "params": params})
		if _, err := clientW.Write(append(b, '\n')); err != nil {
			t.Fatal(err)
		}
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			mu.Lock()
			msg, ok := resps[id]
			mu.Unlock()
			if ok {
				return msg
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatalf("timeout waiting for response %s (%s)", id, method)
		return RPCMessage{}
	}

	sendReq("1", "initialize", map[string]any{
		"protocolVersion":    1,
		"clientCapabilities": map[string]any{"fs": map[string]any{"readTextFile": true, "writeTextFile": false}, "terminal": false},
	})
	newResp := sendReq("2", "session/new", map[string]any{
		"cwd":   ws,
		"_meta": map[string]any{"additionalRoots": []string{extraRoot}},
	})
	if newResp.Error != nil {
		t.Fatalf("session/new failed: %+v", newResp.Error)
	}
	var sr SessionResult
	if err := json.Unmarshal(newResp.Result, &sr); err != nil {
		t.Fatal(err)
	}
	rawSkills, _ := json.Marshal(sr.Meta["skills"])
	if !strings.Contains(string(rawSkills), "hub-skill") || !strings.Contains(string(rawSkills), "data-skill") || !strings.Contains(string(rawSkills), `"version":"1.5.0"`) {
		t.Fatalf("expected hub-skill and data-skill in _meta.skills, got %s", rawSkills)
	}

	// Verify read_only mode reads global skill locally even though client fs/read_text_file denies it.
	pResp := sendReq("3", "session/prompt", map[string]any{
		"sessionId": sr.SessionID,
		"prompt":    []map[string]any{{"type": "text", "text": "read hub-skill"}},
	})
	if pResp.Error != nil {
		t.Fatalf("prompt failed: %+v", pResp.Error)
	}
	// Verify /status and /skills include skills.
	sendReq("4", "session/prompt", map[string]any{
		"sessionId": sr.SessionID,
		"prompt":    []map[string]any{{"type": "text", "text": "/status"}},
	})
	sendReq("5", "session/prompt", map[string]any{
		"sessionId": sr.SessionID,
		"prompt":    []map[string]any{{"type": "text", "text": "/skills"}},
	})

	// Add a new project skill and verify /skills reload picks it up.
	lateDir := filepath.Join(ws, ".agents", "skills", "late-skill")
	if err := os.MkdirAll(lateDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(lateDir, "SKILL.md"), []byte("---\nname: late-skill\ndescription: Added later\n---\nbody\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	sendReq("6", "session/prompt", map[string]any{
		"sessionId": sr.SessionID,
		"prompt":    []map[string]any{{"type": "text", "text": "/skills reload"}},
	})

	_ = clientW.Close()
	<-readDone
	<-done

	mu.Lock()
	var joined strings.Builder
	for _, n := range notifs {
		joined.Write(n.Params)
		joined.WriteByte('\n')
	}
	mu.Unlock()
	all := joined.String()
	for _, want := range []string{"READ_GLOBAL_OK", "skills: 2 (data-skill, hub-skill)", "hub-skill [global, v1.5.0]", "Reloaded skills: 3", "late-skill"} {
		if !strings.Contains(all, want) {
			t.Fatalf("expected %q in ACP notifications, got:\n%s", want, all)
		}
	}
}
