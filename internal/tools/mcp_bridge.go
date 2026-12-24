package tools

import (
	"context"
	"encoding/json"
	"regexp"
	"strings"

	"github.com/muidea/workorch/internal/mcpclient"
)

var nonToolNameChar = regexp.MustCompile(`[^a-zA-Z0-9_-]`)

type mcpToolAdapter struct {
	mgr        *mcpclient.Manager
	info       mcpclient.ToolInfo
	publicName string
}

func (t *mcpToolAdapter) Name() string               { return t.publicName }
func (t *mcpToolAdapter) Description() string        { return t.info.Description }
func (t *mcpToolAdapter) JSONSchema() map[string]any { return t.info.InputSchema }
func (t *mcpToolAdapter) IsReadOnly(json.RawMessage) bool {
	return t.info.ReadOnly
}

func (t *mcpToolAdapter) Preview(_ context.Context, _ json.RawMessage) (PreviewInfo, error) {
	risk := "medium"
	if t.info.ReadOnly {
		risk = "low"
	}
	return PreviewInfo{
		Summary:   "mcp " + t.info.Server + "/" + t.info.Name,
		RiskLevel: risk,
	}, nil
}

func (t *mcpToolAdapter) Execute(ctx context.Context, args json.RawMessage) (ToolResult, error) {
	res, err := t.mgr.CallTool(ctx, t.info.Server, t.info.Name, args)
	if err != nil {
		return errorResult("mcp %s/%s failed: %v", t.info.Server, t.info.Name, err), nil
	}
	return ToolResult{Output: TruncateOutput(res.Text), IsError: res.IsError}, nil
}

// RegisterMCPTools discovers tools from mgr and registers each as mcp_<server>_<tool>.
func RegisterMCPTools(ctx context.Context, reg *ToolRegistry, mgr *mcpclient.Manager) (int, error) {
	if reg == nil || mgr == nil {
		return 0, nil
	}
	infos, err := mgr.ListTools(ctx)
	if err != nil {
		return 0, err
	}
	for _, info := range infos {
		pub := "mcp_" + nonToolNameChar.ReplaceAllString(info.Server, "_") + "_" + nonToolNameChar.ReplaceAllString(info.Name, "_")
		reg.Register(&mcpToolAdapter{
			mgr:        mgr,
			info:       info,
			publicName: pub,
		})
	}
	return len(infos), nil
}

// UnregisterMCPTools removes all dynamic mcp_* tools from reg.
func UnregisterMCPTools(reg *ToolRegistry) {
	if reg == nil {
		return
	}
	for _, name := range reg.Names() {
		if strings.HasPrefix(name, "mcp_") {
			reg.Unregister(name)
		}
	}
}
