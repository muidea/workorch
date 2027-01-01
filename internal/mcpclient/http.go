package mcpclient

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/muidea/workorch/internal/netproxy"
)

type httpClient struct {
	name      string
	url       string
	headers   map[string]string
	client    *http.Client
	mu        sync.Mutex
	sessionID string
	nextID    atomic.Int64
}

func dialHTTP(ctx context.Context, cfg ServerConfig) (*httpClient, error) {
	if strings.TrimSpace(cfg.URL) == "" {
		return nil, fmt.Errorf("mcp http server %q missing url", cfg.Name)
	}
	c := &httpClient{
		name:    cfg.Name,
		url:     strings.TrimSpace(cfg.URL),
		headers: cfg.Headers,
		client:  netproxy.NewHTTPClient(60 * time.Second),
	}
	initParams := map[string]any{
		"protocolVersion": mcpProtocolVersion,
		"capabilities":    map[string]any{},
		"clientInfo":      map[string]any{"name": "workorch", "version": "1.0.0"},
	}
	if _, err := c.call(ctx, "initialize", initParams); err != nil {
		return nil, fmt.Errorf("mcp http %q initialize: %w", cfg.Name, err)
	}
	return c, nil
}

func (c *httpClient) call(ctx context.Context, method string, params any) (json.RawMessage, error) {
	id := int(c.nextID.Add(1))
	payload, err := json.Marshal(jsonRPCRequest{JSONRPC: "2.0", ID: &id, Method: method, Params: params})
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.url, bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	for k, v := range c.headers {
		req.Header.Set(k, v)
	}
	c.mu.Lock()
	sid := c.sessionID
	c.mu.Unlock()
	if sid != "" {
		req.Header.Set("Mcp-Session-Id", sid)
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if newSID := strings.TrimSpace(resp.Header.Get("Mcp-Session-Id")); newSID != "" {
		c.mu.Lock()
		c.sessionID = newSID
		c.mu.Unlock()
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return nil, fmt.Errorf("mcp http %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}

	ct := strings.ToLower(resp.Header.Get("Content-Type"))
	var rpc jsonRPCResponse
	if strings.Contains(ct, "text/event-stream") {
		found, err := readMCPResponseFromSSE(resp.Body, id, &rpc)
		if err != nil {
			return nil, err
		}
		if !found {
			return nil, fmt.Errorf("mcp http SSE response missing matching id %d", id)
		}
	} else {
		body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
		if err != nil {
			return nil, err
		}
		if err := json.Unmarshal(body, &rpc); err != nil {
			return nil, fmt.Errorf("decode mcp http json-rpc: %w", err)
		}
	}
	if rpc.Error != nil {
		return nil, fmt.Errorf("mcp error %d: %s", rpc.Error.Code, rpc.Error.Message)
	}
	return rpc.Result, nil
}

func readMCPResponseFromSSE(r io.Reader, expectedID int, out *jsonRPCResponse) (bool, error) {
	br := bufio.NewReaderSize(r, 64*1024)
	var dataLines []string
	flush := func() (bool, error) {
		if len(dataLines) == 0 {
			return false, nil
		}
		data := strings.Join(dataLines, "\n")
		dataLines = dataLines[:0]
		var msg jsonRPCResponse
		if err := json.Unmarshal([]byte(data), &msg); err != nil {
			return false, err
		}
		if idMatches(msg.ID, expectedID) {
			*out = msg
			return true, nil
		}
		return false, nil
	}
	for {
		line, err := readBoundedLine(br, maxResponseBytes)
		trimmed := strings.TrimRight(string(line), "\r\n")
		if trimmed == "" {
			if found, ferr := flush(); ferr != nil || found {
				return found, ferr
			}
		} else if strings.HasPrefix(trimmed, "data:") {
			dataLines = append(dataLines, strings.TrimSpace(strings.TrimPrefix(trimmed, "data:")))
		}
		if err != nil {
			if err == io.EOF {
				return flush()
			}
			return false, err
		}
	}
}

func (c *httpClient) ListTools(ctx context.Context) ([]ToolInfo, error) {
	raw, err := c.call(ctx, "tools/list", map[string]any{})
	if err != nil {
		return nil, err
	}
	return decodeToolsList(c.name, raw)
}

func (c *httpClient) CallTool(ctx context.Context, name string, args json.RawMessage) (CallResult, error) {
	var parsed any = map[string]any{}
	if len(bytes.TrimSpace(args)) > 0 {
		_ = json.Unmarshal(args, &parsed)
	}
	raw, err := c.call(ctx, "tools/call", map[string]any{
		"name":      name,
		"arguments": parsed,
	})
	if err != nil {
		return CallResult{}, err
	}
	return decodeCallResult(raw)
}

func (c *httpClient) Close() error { return nil }
