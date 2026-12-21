package appservice

import (
	"context"
	"testing"

	"github.com/muidea/workorch/internal/pkg/workorchdefinitioncontract"
)

func TestUpdateMCPServerPreservesEnvWhenEnvOmitted(t *testing.T) {
	ctx := context.Background()
	dataRoot := t.TempDir()
	if _, err := CreateMCPServerWithSession(ctx, mustTestRuntimeSession(ctx, "file", dataRoot), workorchdefinitioncontract.MCPServerMutation{
		ID:              "mcp-env-preserve",
		Name:            "env preserve",
		Transport:       "stdio",
		Command:         "tool",
		EnvironmentRefs: map[string]string{"SECRET": "env://MCP_SECRET"},
		Enabled:         true,
		AllowedTools:    []string{"lookup"},
	}); err != nil {
		t.Fatalf("CreateMCPServerWithBackend: %v", err)
	}
	if _, err := UpdateMCPServerWithSession(ctx, mustTestRuntimeSession(ctx, "file", dataRoot), "mcp-env-preserve", workorchdefinitioncontract.MCPServerMutation{
		ID:           "mcp-env-preserve",
		Name:         "env preserve updated",
		Transport:    "stdio",
		Command:      "tool",
		Enabled:      true,
		AllowedTools: []string{"lookup"},
	}); err != nil {
		t.Fatalf("UpdateMCPServerWithBackend: %v", err)
	}
	session, err := newTestBackendSession(ctx, "file", dataRoot)
	if err != nil {
		t.Fatalf("newRuntimeSessionWithBackend: %v", err)
	}
	exports, err := testSessionExports(session)
	if err != nil {
		t.Fatalf("exports: %v", err)
	}
	snapshot, err := exports.Repositories.MCPRegistry.Load(ctx)
	if err != nil {
		t.Fatalf("load mcp registry: %v", err)
	}
	var foundEnv map[string]string
	for _, srv := range snapshot.Servers {
		if srv != nil && srv.ID == "mcp-env-preserve" {
			foundEnv = srv.Env
			break
		}
	}
	if foundEnv["SECRET"] != "env://MCP_SECRET" {
		t.Fatalf("environment refs = %+v, want preserved reference", foundEnv)
	}
	if err := session.Close(ctx); err != nil {
		t.Fatalf("close session: %v", err)
	}
}

func TestUpdateMCPServerAllowsExplicitEmptyEnvClear(t *testing.T) {
	ctx := context.Background()
	dataRoot := t.TempDir()
	if _, err := CreateMCPServerWithSession(ctx, mustTestRuntimeSession(ctx, "file", dataRoot), workorchdefinitioncontract.MCPServerMutation{
		ID:              "mcp-env-clear",
		Name:            "env clear",
		Transport:       "stdio",
		Command:         "tool",
		EnvironmentRefs: map[string]string{"SECRET": "env://MCP_SECRET"},
		Enabled:         true,
		AllowedTools:    []string{"lookup"},
	}); err != nil {
		t.Fatalf("CreateMCPServerWithBackend: %v", err)
	}
	if _, err := UpdateMCPServerWithSession(ctx, mustTestRuntimeSession(ctx, "file", dataRoot), "mcp-env-clear", workorchdefinitioncontract.MCPServerMutation{
		ID:              "mcp-env-clear",
		Name:            "env clear updated",
		Transport:       "stdio",
		Command:         "tool",
		EnvironmentRefs: map[string]string{},
		Enabled:         true,
		AllowedTools:    []string{"lookup"},
	}); err != nil {
		t.Fatalf("UpdateMCPServerWithBackend: %v", err)
	}
	session, err := newTestBackendSession(ctx, "file", dataRoot)
	if err != nil {
		t.Fatalf("newRuntimeSessionWithBackend: %v", err)
	}
	exports, err := testSessionExports(session)
	if err != nil {
		t.Fatalf("exports: %v", err)
	}
	snapshot, err := exports.Repositories.MCPRegistry.Load(ctx)
	if err != nil {
		t.Fatalf("load mcp registry: %v", err)
	}
	var foundEnv map[string]string
	for _, srv := range snapshot.Servers {
		if srv != nil && srv.ID == "mcp-env-clear" {
			foundEnv = srv.Env
			break
		}
	}
	if len(foundEnv) != 0 {
		t.Fatalf("env = %+v, want explicit clear", foundEnv)
	}
	if err := session.Close(ctx); err != nil {
		t.Fatalf("close session: %v", err)
	}
}
