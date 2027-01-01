package mcpclient

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"sync"
)

// Manager owns session-scoped MCP server connections.
type Manager struct {
	mu      sync.Mutex
	clients map[string]client
}

// NewManager creates an empty MCP connection manager.
func NewManager() *Manager {
	return &Manager{clients: make(map[string]client)}
}

// Connect connects a single MCP server and replaces any existing entry with the same name.
func (m *Manager) Connect(ctx context.Context, cfg ServerConfig) error {
	name := strings.TrimSpace(cfg.Name)
	if name == "" {
		return fmt.Errorf("mcp server name is required")
	}
	cfg.Name = name
	transport := strings.ToLower(strings.TrimSpace(cfg.Transport))
	if transport == "" {
		if cfg.Command != "" {
			transport = "stdio"
		} else {
			transport = "http"
		}
	}

	var c client
	var err error
	switch transport {
	case "stdio":
		c, err = dialStdio(ctx, cfg)
	case "http", "sse":
		c, err = dialHTTP(ctx, cfg)
	default:
		return fmt.Errorf("unsupported mcp transport %q for server %q", transport, name)
	}
	if err != nil {
		return err
	}

	m.mu.Lock()
	if old, ok := m.clients[name]; ok {
		_ = old.Close()
	}
	m.clients[name] = c
	m.mu.Unlock()
	return nil
}

// ConnectAll connects each server, returning joined errors for failures while keeping successful ones active.
func (m *Manager) ConnectAll(ctx context.Context, servers []ServerConfig) []error {
	var errs []error
	for _, s := range servers {
		if ctx != nil && ctx.Err() != nil {
			errs = append(errs, ctx.Err())
			break
		}
		if err := m.Connect(ctx, s); err != nil {
			if ctx != nil && ctx.Err() != nil {
				errs = append(errs, ctx.Err())
				break
			}
			errs = append(errs, err)
		}
	}
	return errs
}

// ListTools queries every connected server and returns tools in deterministic order.
func (m *Manager) ListTools(ctx context.Context) ([]ToolInfo, error) {
	m.mu.Lock()
	names := make([]string, 0, len(m.clients))
	clients := make(map[string]client, len(m.clients))
	for k, v := range m.clients {
		names = append(names, k)
		clients[k] = v
	}
	m.mu.Unlock()
	sort.Strings(names)

	var all []ToolInfo
	for _, name := range names {
		if ctx != nil && ctx.Err() != nil {
			return all, ctx.Err()
		}
		tools, err := clients[name].ListTools(ctx)
		if err != nil {
			if ctx != nil && ctx.Err() != nil {
				return all, ctx.Err()
			}
			return all, fmt.Errorf("list tools on mcp server %q: %w", name, err)
		}
		all = append(all, tools...)
	}
	return all, nil
}

// CallTool invokes a tool on the named connected server.
func (m *Manager) CallTool(ctx context.Context, server, tool string, args json.RawMessage) (CallResult, error) {
	m.mu.Lock()
	c, ok := m.clients[server]
	m.mu.Unlock()
	if !ok {
		return CallResult{}, fmt.Errorf("mcp server %q not connected", server)
	}
	return c.CallTool(ctx, tool, args)
}

// ConnectedServers returns the sorted names of currently connected MCP servers.
func (m *Manager) ConnectedServers() []string {
	m.mu.Lock()
	names := make([]string, 0, len(m.clients))
	for k := range m.clients {
		names = append(names, k)
	}
	m.mu.Unlock()
	sort.Strings(names)
	return names
}

// Close closes all active MCP connections idempotently.
func (m *Manager) Close() error {
	m.mu.Lock()
	clients := m.clients
	m.clients = make(map[string]client)
	m.mu.Unlock()
	var firstErr error
	for _, c := range clients {
		if err := c.Close(); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}
