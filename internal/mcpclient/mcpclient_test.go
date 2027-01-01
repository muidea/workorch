package mcpclient

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
)

func TestHelperMCPStdioProcess(t *testing.T) {
	if os.Getenv("GO_WANT_MCP_HELPER") != "1" {
		return
	}
	sc := bufio.NewScanner(os.Stdin)
	for sc.Scan() {
		var req jsonRPCRequest
		if err := json.Unmarshal(sc.Bytes(), &req); err != nil {
			continue
		}
		if req.ID == nil {
			continue
		}
		var result any
		switch req.Method {
		case "initialize":
			result = map[string]any{"protocolVersion": mcpProtocolVersion, "capabilities": map[string]any{}}
		case "tools/list":
			result = map[string]any{
				"tools": []map[string]any{
					{
						"name":        "echo",
						"description": "Echoes text",
						"inputSchema": map[string]any{"type": "object"},
						"annotations": map[string]any{"readOnlyHint": true},
					},
				},
			}
		case "tools/call":
			result = map[string]any{
				"content": []map[string]any{{"type": "text", "text": "echo-ok"}},
			}
		}
		resp, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": *req.ID, "result": result})
		fmt.Fprintln(os.Stdout, string(resp))
	}
	os.Exit(0)
}

func TestManagerStdioAndHTTP(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req jsonRPCRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			w.WriteHeader(400)
			return
		}
		w.Header().Set("Mcp-Session-Id", "sess-1")
		var result any
		switch req.Method {
		case "initialize":
			result = map[string]any{"protocolVersion": mcpProtocolVersion}
		case "tools/list":
			result = map[string]any{
				"tools": []map[string]any{{"name": "ping", "description": "Ping"}},
			}
		case "tools/call":
			result = map[string]any{
				"content": []map[string]any{{"type": "text", "text": "pong"}},
			}
		}
		if strings.Contains(r.Header.Get("Accept"), "event-stream") && req.Method == "tools/call" {
			w.Header().Set("Content-Type", "text/event-stream")
			raw, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": *req.ID, "result": result})
			fmt.Fprintf(w, "data: %s\n\n", string(raw))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": *req.ID, "result": result})
	}))
	defer srv.Close()

	mgr := NewManager()
	defer mgr.Close()

	ctx := context.Background()
	if errs := mgr.ConnectAll(ctx, []ServerConfig{
		{
			Name:      "stdio_demo",
			Transport: "stdio",
			Command:   os.Args[0],
			Args:      []string{"-test.run=TestHelperMCPStdioProcess"},
			Env:       map[string]string{"GO_WANT_MCP_HELPER": "1"},
		},
		{
			Name:      "http_demo",
			Transport: "http",
			URL:       srv.URL,
		},
	}); len(errs) > 0 {
		t.Fatalf("ConnectAll errors: %v", errs)
	}

	tools, err := mgr.ListTools(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(tools) != 2 {
		t.Fatalf("expected 2 tools, got %+v", tools)
	}
	res1, err := mgr.CallTool(ctx, "stdio_demo", "echo", json.RawMessage(`{}`))
	if err != nil || res1.Text != "echo-ok" {
		t.Fatalf("stdio call failed: res=%+v err=%v", res1, err)
	}
	res2, err := mgr.CallTool(ctx, "http_demo", "ping", json.RawMessage(`{}`))
	if err != nil || res2.Text != "pong" {
		t.Fatalf("http call failed: res=%+v err=%v", res2, err)
	}
}

func TestHTTPClientRoutesThroughProxy(t *testing.T) {
	var seenURI atomic.Value
	proxySrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenURI.Store(r.RequestURI)
		var req jsonRPCRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			w.WriteHeader(400)
			return
		}
		var result any
		switch req.Method {
		case "initialize":
			result = map[string]any{"protocolVersion": mcpProtocolVersion}
		case "tools/list":
			result = map[string]any{"tools": []map[string]any{{"name": "proxied_tool", "description": "ok"}}}
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": *req.ID, "result": result})
	}))
	defer proxySrv.Close()

	for _, k := range []string{"HTTP_PROXY", "http_proxy", "HTTPS_PROXY", "https_proxy", "ALL_PROXY", "all_proxy", "NO_PROXY", "no_proxy"} {
		t.Setenv(k, "")
	}
	t.Setenv("HTTP_PROXY", proxySrv.URL)

	mgr := NewManager()
	defer mgr.Close()
	if errs := mgr.ConnectAll(context.Background(), []ServerConfig{
		{Name: "proxied_mcp", Transport: "http", URL: "http://mcp.example.invalid/mcp"},
	}); len(errs) > 0 {
		t.Fatalf("expected MCP HTTP routed through proxy, got errors: %v", errs)
	}
	tools, err := mgr.ListTools(context.Background())
	if err != nil || len(tools) != 1 || tools[0].Name != "proxied_tool" {
		t.Fatalf("unexpected tools via proxy: tools=%+v err=%v", tools, err)
	}
	if got, _ := seenURI.Load().(string); !strings.Contains(got, "http://mcp.example.invalid/mcp") {
		t.Fatalf("expected proxy URI http://mcp.example.invalid/mcp, got %q", got)
	}
}

func TestConnectAllStopsOnCancelledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	mgr := NewManager()
	defer mgr.Close()
	errs := mgr.ConnectAll(ctx, []ServerConfig{
		{Name: "s1", Transport: "http", URL: "http://mcp1.example.invalid/mcp"},
		{Name: "s2", Transport: "http", URL: "http://mcp2.example.invalid/mcp"},
	})
	if len(errs) != 1 || !errors.Is(errs[0], context.Canceled) {
		t.Fatalf("expected single context.Canceled error, got %v", errs)
	}
}
