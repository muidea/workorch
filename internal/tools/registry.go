package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/muidea/workorch/internal/llm"
	"github.com/muidea/workorch/internal/permission"
	"github.com/muidea/workorch/internal/session"
)

// ToolRegistry maintains the single-point catalog of builtin and dynamic MCP tools.
type ToolRegistry struct {
	mu    sync.RWMutex
	tools map[string]Tool
}

// NewRegistry constructs an empty ToolRegistry.
func NewRegistry() *ToolRegistry {
	return &ToolRegistry{tools: make(map[string]Tool)}
}

// Register adds or replaces a tool keyed by tool.Name().
func (r *ToolRegistry) Register(t Tool) {
	if t == nil || t.Name() == "" {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.tools[t.Name()] = t
}

// Unregister removes a tool by name.
func (r *ToolRegistry) Unregister(name string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.tools, name)
}

// Get returns the registered tool by name.
func (r *ToolRegistry) Get(name string) (Tool, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	t, ok := r.tools[name]
	return t, ok
}

// Names returns all registered tool names in deterministic sorted order
// (crucial for stable LLM KV cache prefixes).
func (r *ToolRegistry) Names() []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	names := make([]string, 0, len(r.tools))
	for k := range r.tools {
		names = append(names, k)
	}
	sort.Strings(names)
	return names
}

// List returns all registered tools in deterministic name order.
func (r *ToolRegistry) List() []Tool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	names := make([]string, 0, len(r.tools))
	for k := range r.tools {
		names = append(names, k)
	}
	sort.Strings(names)
	out := make([]Tool, 0, len(names))
	for _, n := range names {
		out = append(out, r.tools[n])
	}
	return out
}

// ToolSpecs converts registered tools into sorted llm.ToolSpec entries.
func (r *ToolRegistry) ToolSpecs() []llm.ToolSpec {
	list := r.List()
	specs := make([]llm.ToolSpec, 0, len(list))
	for _, t := range list {
		specs = append(specs, llm.ToolSpec{
			Name:        t.Name(),
			Description: t.Description(),
			Parameters:  t.JSONSchema(),
		})
	}
	return specs
}

// Execute dispatches to the named tool. If the tool is unknown, it returns
// IsError=true listing availableTools so the model can self-correct.
func (r *ToolRegistry) Execute(ctx context.Context, name string, args json.RawMessage) ToolResult {
	t, ok := r.Get(name)
	if !ok {
		return ToolResult{
			Output:  fmt.Sprintf("unknown tool %q; availableTools: [%s]", name, strings.Join(r.Names(), ", ")),
			IsError: true,
		}
	}
	res, err := t.Execute(ctx, args)
	if err != nil {
		return errorResult("tool %s failed: %v", name, err)
	}
	res.Output = TruncateOutput(res.Output)
	return res
}

// RegisterBuiltins registers the 10 standard atomic tools into reg.
func RegisterBuiltins(
	reg *ToolRegistry,
	fence *permission.PathFence,
	fsDel FSDelegate,
	termDel TerminalDelegate,
	shellTimeout int,
	onTodo func([]session.TodoItem),
	subRunner SubagentRunner,
) {
	reg.Register(NewReadFileTool(fence, fsDel))
	reg.Register(NewGlobTool(fence))
	reg.Register(NewGrepTool(fence))
	reg.Register(NewEditFileTool(fence, fsDel))
	reg.Register(NewWriteFileTool(fence, fsDel))
	reg.Register(NewShellTool(fence, termDel, time.Duration(shellTimeout)*time.Second))
	reg.Register(NewGitTool(fence))
	reg.Register(NewWebFetchTool())
	reg.Register(NewTodoTool(onTodo))
	reg.Register(NewSubagentTool(subRunner))
}
