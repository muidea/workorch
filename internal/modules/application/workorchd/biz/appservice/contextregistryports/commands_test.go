package contextregistryports

import (
	"context"
	"errors"
	"testing"

	magicevent "github.com/muidea/magicCommon/event"
	catalogevents "github.com/muidea/workorch/internal/modules/blocks/catalog/pkg/events"
	catalogmodel "github.com/muidea/workorch/internal/modules/blocks/catalog/pkg/models"
	workspaceevents "github.com/muidea/workorch/internal/modules/kernel/workspace/pkg/events"

	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/contextregistrycore"
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/workorchdefinitioncontract"
	"github.com/muidea/workorch/internal/pkg/workorchdeps"
	"github.com/muidea/workorch/internal/pkg/workorchgovernancecontract"
	"github.com/muidea/workorch/internal/pkg/workorchprojectioncontract"
)

type stubCatalogCommandsReadView struct {
	workorchprojectioncontract.CatalogReadView
	getMemory        func(context.Context, common.WorkspaceID, common.MemoryID) (workorchprojectioncontract.MemoryItemRecord, error)
	listMemories     func(context.Context, common.WorkspaceID) ([]workorchprojectioncontract.MemoryItemRecord, error)
	searchMemories   func(context.Context, workorchprojectioncontract.MemorySearchQuery) ([]workorchprojectioncontract.MemoryItemRecord, error)
	listCapabilities func(context.Context) ([]workorchprojectioncontract.MCPCapabilityRecord, error)
	getSkill         func(context.Context, common.SkillID) (workorchprojectioncontract.SkillRecord, error)
	listSkills       func(context.Context) ([]workorchprojectioncontract.SkillRecord, error)
}

func (s stubCatalogCommandsReadView) GetMemory(ctx context.Context, workspaceID common.WorkspaceID, memoryID common.MemoryID) (workorchprojectioncontract.MemoryItemRecord, error) {
	return s.getMemory(ctx, workspaceID, memoryID)
}

func (s stubCatalogCommandsReadView) ListMemoriesByWorkspace(ctx context.Context, workspaceID common.WorkspaceID) ([]workorchprojectioncontract.MemoryItemRecord, error) {
	return s.listMemories(ctx, workspaceID)
}

func (s stubCatalogCommandsReadView) SearchMemories(ctx context.Context, query workorchprojectioncontract.MemorySearchQuery) ([]workorchprojectioncontract.MemoryItemRecord, error) {
	return s.searchMemories(ctx, query)
}

func (s stubCatalogCommandsReadView) ListMCPCapabilities(ctx context.Context) ([]workorchprojectioncontract.MCPCapabilityRecord, error) {
	return s.listCapabilities(ctx)
}

func (s stubCatalogCommandsReadView) GetSkill(ctx context.Context, skillID common.SkillID) (workorchprojectioncontract.SkillRecord, error) {
	return s.getSkill(ctx, skillID)
}

func (s stubCatalogCommandsReadView) ListSkills(ctx context.Context) ([]workorchprojectioncontract.SkillRecord, error) {
	return s.listSkills(ctx)
}

func TestUpdateByIDRejectsMissingPathID(t *testing.T) {
	ctx := context.Background()

	if _, err := UpdateSoulByID(ctx, nil, " ", workorchdefinitioncontract.SoulMutation{}); !errors.Is(err, common.ErrInvalidArgument) {
		t.Fatalf("UpdateSoulByID err = %v, want ErrInvalidArgument", err)
	}
	if _, err := UpdateMCPServerByID(ctx, nil, " ", workorchdefinitioncontract.MCPServerMutation{}); !errors.Is(err, common.ErrInvalidArgument) {
		t.Fatalf("UpdateMCPServerByID err = %v, want ErrInvalidArgument", err)
	}
	if _, err := UpdateMCPCapabilityByID(ctx, nil, " ", workorchdefinitioncontract.MCPCapabilityMutation{}); !errors.Is(err, common.ErrInvalidArgument) {
		t.Fatalf("UpdateMCPCapabilityByID err = %v, want ErrInvalidArgument", err)
	}
}

func TestUpdateByIDRejectsPayloadIDMismatch(t *testing.T) {
	ctx := context.Background()

	if _, err := UpdateSoulByID(ctx, nil, "soul-001", workorchdefinitioncontract.SoulMutation{ID: "soul-other"}); !errors.Is(err, common.ErrInvalidArgument) {
		t.Fatalf("UpdateSoulByID err = %v, want ErrInvalidArgument", err)
	}
	if _, err := UpdateMCPServerByID(ctx, nil, "mcp-001", workorchdefinitioncontract.MCPServerMutation{ID: "mcp-other"}); !errors.Is(err, common.ErrInvalidArgument) {
		t.Fatalf("UpdateMCPServerByID err = %v, want ErrInvalidArgument", err)
	}
	if _, err := UpdateMCPCapabilityByID(ctx, nil, "cap-001", workorchdefinitioncontract.MCPCapabilityMutation{ID: "cap-other"}); !errors.Is(err, common.ErrInvalidArgument) {
		t.Fatalf("UpdateMCPCapabilityByID err = %v, want ErrInvalidArgument", err)
	}
}

func TestDeleteSoulRejectsMissingIDBeforePublishing(t *testing.T) {
	hub := magicevent.NewHub(8)

	if err := DeleteSoul(context.Background(), hub, " "); !errors.Is(err, common.ErrInvalidArgument) {
		t.Fatalf("DeleteSoul err = %v, want ErrInvalidArgument", err)
	}
}

func TestDeleteSoulPublishesTypedCommand(t *testing.T) {
	ctx := context.Background()
	rawHub := magicevent.NewHub(16)
	var captured catalogevents.DeleteSoulCommand
	subscribeMagicCommand(t, rawHub, catalogevents.TopicSoulCommandDelete, catalogevents.CommandDestination, func(cmd catalogevents.DeleteSoulCommand, result magicevent.Result) {
		captured = cmd
		result.Set(catalogevents.DeleteSoulResult{SoulID: cmd.SoulID, Deleted: true}, nil)
	})

	if err := DeleteSoul(ctx, rawHub, " soul-delete-command "); err != nil {
		t.Fatalf("DeleteSoul: %v", err)
	}

	if captured.SoulID != "soul-delete-command" {
		t.Fatalf("command soulID = %s, want soul-delete-command", captured.SoulID)
	}
}

func TestDeleteMemoryItemPublishesCommandPayload(t *testing.T) {
	ctx := common.ContextWithRuntimeWorkspaceID(context.Background(), "ws-memory-delete")
	rawHub := magicevent.NewHub(16)
	var captured catalogevents.DeleteMemoryCommand
	subscribeMagicCommand(t, rawHub, catalogevents.TopicMemoryCommandDelete, catalogevents.CommandDestination, func(cmd catalogevents.DeleteMemoryCommand, result magicevent.Result) {
		captured = cmd
		result.Set(catalogevents.DeleteMemoryResult{WorkspaceID: cmd.WorkspaceID, MemoryID: cmd.MemoryID}, nil)
	})

	if err := DeleteMemoryItem(ctx, rawHub, "mem-context-delete"); err != nil {
		t.Fatalf("DeleteMemoryItem: %v", err)
	}
	if captured.MemoryID != "mem-context-delete" {
		t.Fatalf("command memoryID = %s, want mem-context-delete", captured.MemoryID)
	}
}

func TestPublishMemoryItemPublishesScopedCommandEnvelope(t *testing.T) {
	ctx := context.Background()
	rawHub := magicevent.NewHub(16)
	subscribeMagicCommand(t, rawHub, catalogevents.TopicMemoryCommandCreate, catalogevents.CommandDestination, func(cmd catalogevents.CreateMemoryCommand, result magicevent.Result) {
		if cmd.MemoryID != "mem-write-scope" || cmd.WorkspaceID != "ws-memory-write" || cmd.RunID != "run-memory-write" {
			t.Fatalf("command = %+v, want scoped memory command", cmd)
		}
		result.Set(catalogevents.CreateMemoryResult{WorkspaceID: cmd.WorkspaceID, MemoryID: cmd.MemoryID}, nil)
	})

	if err := PublishMemoryItem(ctx, rawHub, catalogevents.TopicMemoryCommandCreate, &catalogmodel.MemoryItem{
		ID:          "mem-write-scope",
		WorkspaceID: "ws-memory-write",
		RunID:       "run-memory-write",
		Summary:     "scoped write",
	}); err != nil {
		t.Fatalf("PublishMemoryItem: %v", err)
	}
}

func TestMemoryQueriesPublishScopedOwnerReadCommands(t *testing.T) {
	ctx := common.ContextWithRuntimeWorkspaceID(context.Background(), "ws-memory-query-scope")
	rawHub := magicevent.NewHub(16)
	workorchdeps.RegisterCatalogReadView(rawHub, stubCatalogCommandsReadView{
		getMemory: func(_ context.Context, workspaceID common.WorkspaceID, memoryID common.MemoryID) (workorchprojectioncontract.MemoryItemRecord, error) {
			if workspaceID != "ws-memory-query-scope" || memoryID != "mem-query-scope" {
				t.Fatalf("get args = (%s, %s), want scoped get", workspaceID, memoryID)
			}
			return workorchprojectioncontract.MemoryItemRecord{ID: "mem-query-scope", WorkspaceID: "ws-memory-query-scope"}, nil
		},
		listMemories: func(_ context.Context, workspaceID common.WorkspaceID) ([]workorchprojectioncontract.MemoryItemRecord, error) {
			if workspaceID != "ws-memory-query-scope" {
				t.Fatalf("list workspace = %s, want scoped list", workspaceID)
			}
			return nil, nil
		},
		searchMemories: func(_ context.Context, query workorchprojectioncontract.MemorySearchQuery) ([]workorchprojectioncontract.MemoryItemRecord, error) {
			if query.WorkspaceID != "ws-memory-query-scope" {
				t.Fatalf("search query = %+v, want scoped search", query)
			}
			return nil, nil
		},
	})
	t.Cleanup(func() { workorchdeps.UnregisterCatalogReadView(rawHub) })
	subscribeMagicCommand(t, rawHub, catalogevents.TopicMemoryCommandListByWorkspace, catalogevents.CommandDestination, func(cmd catalogevents.ListMemoryByWorkspaceCommand, result magicevent.Result) {
		if cmd.WorkspaceID != "ws-memory-query-scope" {
			t.Fatalf("list command = %+v, want scoped list", cmd)
		}
		result.Set(catalogevents.ListMemoryByWorkspaceResult{Items: []*catalogmodel.MemoryItem{}}, nil)
	})

	if _, err := ReadMemoryItem(ctx, rawHub, "mem-query-scope"); err != nil {
		t.Fatalf("ReadMemoryItem: %v", err)
	}
	if _, err := ListMemoryByWorkspace(context.Background(), rawHub, "ws-memory-query-scope"); err != nil {
		t.Fatalf("ListMemoryByWorkspace: %v", err)
	}
	if _, err := SearchMemory(context.Background(), rawHub, workorchprojectioncontract.MemorySearchQuery{WorkspaceID: "ws-memory-query-scope", Query: "scope"}); err != nil {
		t.Fatalf("SearchMemory: %v", err)
	}
}

func TestEnsureWorkspaceExistsPublishesScopedOwnerReadCommand(t *testing.T) {
	ctx := context.Background()
	rawHub := magicevent.NewHub(8)
	defer rawHub.Terminate(ctx)
	observer := magicevent.NewSimpleObserver(workspaceevents.CommandDestination, rawHub)
	observer.Subscribe(workspaceevents.TopicWorkspaceCommandGet, func(event magicevent.Event, result magicevent.Result) {
		cmd, ok := event.Data().(workspaceevents.GetWorkspaceCommand)
		if !ok || cmd.WorkspaceID != "ws-memory-workspace-scope" || common.RuntimeWorkspaceIDFromContext(event.Context()) != "ws-memory-workspace-scope" {
			t.Fatalf("workspace get command = %+v context workspace=%q", cmd, common.RuntimeWorkspaceIDFromContext(event.Context()))
		}
		result.Set(workspaceevents.WorkspaceResult{Workspace: &workspaceevents.Workspace{ID: cmd.WorkspaceID}}, nil)
	})
	defer observer.Unsubscribe(workspaceevents.TopicWorkspaceCommandGet)

	if err := EnsureWorkspaceExists(ctx, rawHub, "ws-memory-workspace-scope"); err != nil {
		t.Fatalf("EnsureWorkspaceExists err = %v", err)
	}
}

func TestContextRegistryWritesPublishContractCommands(t *testing.T) {
	ctx := context.Background()
	rawHub := magicevent.NewHub(16)

	subscribeMagicCommand(t, rawHub, catalogevents.TopicSoulCommandCreate, catalogevents.CommandDestination, func(cmd catalogevents.CreateSoulCommand, result magicevent.Result) {
		if cmd.SoulID != "soul-contract" || cmd.Name != "Soul Contract" {
			t.Fatalf("soul command = %+v", cmd)
		}
		result.Set(catalogevents.CreateSoulResult{Soul: &catalogmodel.Soul{ID: cmd.SoulID, Name: cmd.Name, SoulMD: cmd.SoulMD}}, nil)
	})
	subscribeMagicCommand(t, rawHub, catalogevents.TopicSkillCommandCreate, catalogevents.CommandDestination, func(cmd catalogevents.CreateSkillCommand, result magicevent.Result) {
		if cmd.SkillID != "skill-contract" || cmd.Name != "Skill Contract" {
			t.Fatalf("skill command = %+v", cmd)
		}
		result.Set(catalogevents.CreateSkillResult{Skill: registrySkillFixture(cmd.SkillID, cmd.Name, "v1", cmd.Instruction)}, nil)
	})
	subscribeMagicCommand(t, rawHub, catalogevents.TopicMCPCommandCreateServer, catalogevents.CommandDestination, func(cmd catalogevents.CreateServerCommand, result magicevent.Result) {
		env, err := catalogevents.EnvironmentReferenceMap(cmd.EnvironmentRefs)
		if err != nil || cmd.ServerID != "mcp-contract" || cmd.Command != "python3" || env["TOKEN"] != "env://MCP_TOKEN" {
			t.Fatalf("server command = %+v", cmd)
		}
		result.Set(catalogevents.CreateServerResult{Server: &catalogevents.MCPServer{ID: cmd.ServerID, Name: cmd.Name, Command: cmd.Command, EnvironmentRefs: append([]catalogevents.EnvironmentReference(nil), cmd.EnvironmentRefs...)}}, nil)
	})
	subscribeMagicCommand(t, rawHub, catalogevents.TopicMCPCommandCreateCapability, catalogevents.CommandDestination, func(cmd catalogevents.CreateCapabilityCommand, result magicevent.Result) {
		schema := cmd.Schema.Map()
		if cmd.CapabilityID != "cap-contract" || cmd.ServerID != "mcp-contract" || schema["type"] != "object" {
			t.Fatalf("capability command = %+v", cmd)
		}
		result.Set(catalogevents.CreateCapabilityResult{Capability: &catalogmodel.Capability{ID: cmd.CapabilityID, ServerID: cmd.ServerID, Name: cmd.Name, Schema: cmd.Schema.Clone()}}, nil)
	})
	workorchdeps.RegisterCatalogReadView(rawHub, stubCatalogCommandsReadView{
		listCapabilities: func(context.Context) ([]workorchprojectioncontract.MCPCapabilityRecord, error) {
			return []workorchprojectioncontract.MCPCapabilityRecord{
				{ID: "cap-contract", ServerID: "mcp-contract", Kind: "tool", Name: "repo.summary"},
				{ID: "cap-other", ServerID: "mcp-other", Kind: "resource", Name: "other"},
			}, nil
		},
	})
	t.Cleanup(func() { workorchdeps.UnregisterCatalogReadView(rawHub) })
	subscribeMagicCommand(t, rawHub, catalogevents.TopicSoulCommandValidateCapability, catalogevents.CommandDestination, func(cmd catalogevents.ValidateCapabilitySelectionCommand, result magicevent.Result) {
		if cmd.SoulID != "soul-contract" || len(cmd.CapabilityRefs) != 1 || cmd.CapabilityRefs[0] != "cap-contract" {
			t.Fatalf("validate command = %+v", cmd)
		}
		result.Set(catalogevents.ValidateCapabilitySelectionResult{SoulID: cmd.SoulID, Validated: true}, nil)
	})

	if _, err := CreateSoul(ctx, rawHub, workorchdefinitioncontract.SoulMutation{ID: "soul-contract", Name: "Soul Contract", SoulMD: "# soul"}); err != nil {
		t.Fatalf("CreateSoul: %v", err)
	}
	if _, err := CreateSkill(ctx, rawHub, workorchdefinitioncontract.SkillMutation{ID: "skill-contract", Name: "Skill Contract", Instruction: "Do it"}); err != nil {
		t.Fatalf("CreateSkill: %v", err)
	}
	if _, err := CreateMCPServer(ctx, rawHub, workorchdefinitioncontract.MCPServerMutation{ID: "mcp-contract", Name: "MCP Contract", Command: "python3", EnvironmentRefs: map[string]string{"TOKEN": "env://MCP_TOKEN"}}); err != nil {
		t.Fatalf("CreateMCPServer: %v", err)
	}
	if _, err := CreateMCPCapability(ctx, rawHub, workorchdefinitioncontract.MCPCapabilityMutation{ID: "cap-contract", ServerID: "mcp-contract", Kind: "tool", Name: "repo.summary", Schema: map[string]any{"type": "object"}}); err != nil {
		t.Fatalf("CreateMCPCapability: %v", err)
	}
	listedCaps, err := ListMCPCapabilities(ctx, rawHub, contextregistrycore.MCPCapabilityQuery{ServerID: "mcp-contract", Kind: "tool"})
	if err != nil {
		t.Fatalf("ListMCPCapabilities: %v", err)
	}
	if len(listedCaps) != 1 || listedCaps[0].ID != "cap-contract" {
		t.Fatalf("filtered capabilities = %+v", listedCaps)
	}
	if err := ValidateSoulCapabilitySelection(ctx, rawHub, "soul-contract", nil, nil, []string{"cap-contract"}, nil, nil); err != nil {
		t.Fatalf("ValidateSoulCapabilitySelection: %v", err)
	}
}

func TestListMCPCapabilitiesRejectsInvalidQueryFilter(t *testing.T) {
	hub := magicevent.NewHub(8)
	if _, err := ListMCPCapabilities(context.Background(), hub, contextregistrycore.MCPCapabilityQuery{Kind: "made_up"}); !errors.Is(err, common.ErrInvalidArgument) {
		t.Fatalf("invalid kind err = %v, want ErrInvalidArgument", err)
	}
}

func TestMCPServerViewAndDerivedEntriesUseOwnerEventHubCommand(t *testing.T) {
	ctx := context.Background()
	rawHub := magicevent.NewHub(16)
	callCount := 0
	subscribeMagicCommand(t, rawHub, catalogevents.TopicMCPCommandGetServer, catalogevents.CommandDestination, func(cmd catalogevents.GetServerCommand, result magicevent.Result) {
		callCount++
		if got := string(cmd.ServerID); got != "mcp-stdio" {
			t.Fatalf("server id = %v, want mcp-stdio", got)
		}
		result.Set(catalogevents.GetServerResult{
			Server: &catalogevents.MCPServer{
				ID:                    "mcp-stdio",
				Name:                  "stdio verification",
				Transport:             "stdio",
				Endpoint:              "/tmp/mcp_stdio_helper.py",
				Command:               "python3",
				Args:                  []string{"helper.py"},
				EnvironmentRefs:       []catalogevents.EnvironmentReference{{Name: "TOKEN", Reference: "env://MCP_TOKEN"}},
				Enabled:               true,
				AllowedTools:          []string{"repo.summary"},
				AllowedResources:      []string{"workspace://acceptance"},
				AllowedPrompts:        []string{"workorch.acceptance"},
				DefaultApprovalPolicy: "operator",
				SessionPolicy:         "per_run",
				TimeoutMillis:         5000,
			},
		}, nil)
	})

	server, err := ReadMCPServerView(ctx, rawHub, "mcp-stdio")
	if err != nil {
		t.Fatalf("ReadMCPServerView err = %v", err)
	}
	if server.ID != "mcp-stdio" || server.Name != "stdio verification" || server.Transport != "stdio" {
		t.Fatalf("server view = %#v", server)
	}
	if server.EnvironmentRefs["TOKEN"] != "env://MCP_TOKEN" {
		t.Fatalf("server environment reference = %#v", server.EnvironmentRefs)
	}

	tools, err := ListMCPServerTools(ctx, rawHub, "mcp-stdio")
	if err != nil {
		t.Fatalf("ListMCPServerTools err = %v", err)
	}
	if len(tools) != 1 || tools[0].ServerID != "mcp-stdio" || tools[0].Name != "repo.summary" {
		t.Fatalf("tools = %#v", tools)
	}
	resources, err := ListMCPServerResources(ctx, rawHub, "mcp-stdio")
	if err != nil {
		t.Fatalf("ListMCPServerResources err = %v", err)
	}
	if len(resources) != 1 || resources[0].ServerID != "mcp-stdio" || resources[0].URI != "workspace://acceptance" {
		t.Fatalf("resources = %#v", resources)
	}
	prompts, err := ListMCPServerPrompts(ctx, rawHub, "mcp-stdio")
	if err != nil {
		t.Fatalf("ListMCPServerPrompts err = %v", err)
	}
	if len(prompts) != 1 || prompts[0].ServerID != "mcp-stdio" || prompts[0].Name != "workorch.acceptance" {
		t.Fatalf("prompts = %#v", prompts)
	}
	if callCount != 4 {
		t.Fatalf("owner get command calls = %d, want 4", callCount)
	}
}

type fakeSkillHubCatalog struct {
	global     []workorchdefinitioncontract.Skill
	workspaces map[string][]workorchdefinitioncontract.Skill
}

func (f fakeSkillHubCatalog) ListGlobalSkills(context.Context) ([]workorchdefinitioncontract.Skill, error) {
	return append([]workorchdefinitioncontract.Skill(nil), f.global...), nil
}

func (f fakeSkillHubCatalog) ListWorkspaceSkills(_ context.Context, workspaceID string) ([]workorchdefinitioncontract.Skill, error) {
	return append([]workorchdefinitioncontract.Skill(nil), f.workspaces[workspaceID]...), nil
}

func TestReadSkillViewFallsBackToSkillHubWhenRepositorySkillMissing(t *testing.T) {
	ctx := context.Background()
	rawHub := magicevent.NewHub(16)
	workorchdeps.RegisterCatalogReadView(rawHub, stubCatalogCommandsReadView{
		getSkill: func(_ context.Context, skillID common.SkillID) (workorchprojectioncontract.SkillRecord, error) {
			if got := string(skillID); got != "skillhub:workspace:ws-001:workspace-skill" {
				t.Fatalf("skill id = %v", got)
			}
			return workorchprojectioncontract.SkillRecord{}, common.ErrNotFound
		},
	})
	t.Cleanup(func() { workorchdeps.UnregisterCatalogReadView(rawHub) })
	ref := "skillhub:workspace:ws-001:workspace-skill"
	catalog := fakeSkillHubCatalog{
		workspaces: map[string][]workorchdefinitioncontract.Skill{
			"ws-001": {{ID: ref, SourceSkillID: "workspace-skill", Source: contextregistrycore.SkillSourceSkillHub}},
		},
	}

	item, err := ReadSkillView(ctx, rawHub, ref, contextregistrycore.SkillQuery{WorkspaceID: "ws-001"}, catalog)
	if err != nil {
		t.Fatalf("ReadSkillView err = %v", err)
	}
	if item.ID != ref || item.Source != contextregistrycore.SkillSourceSkillHub {
		t.Fatalf("skill = %#v", item)
	}
}

func TestListSkillsViewMergesRepositoryAndSkillHubSkills(t *testing.T) {
	ctx := context.Background()
	rawHub := magicevent.NewHub(16)
	repoSkill := registrySkillFixture("repo-skill", "Repository Skill", "v1", "repository instruction")
	workorchdeps.RegisterCatalogReadView(rawHub, stubCatalogCommandsReadView{
		listSkills: func(context.Context) ([]workorchprojectioncontract.SkillRecord, error) {
			return []workorchprojectioncontract.SkillRecord{{
				ID:          repoSkill.ID,
				Name:        repoSkill.Name,
				Version:     repoSkill.Version,
				Instruction: repoSkill.Instruction,
				Provenance:  repoSkill.Provenance,
			}}, nil
		},
	})
	t.Cleanup(func() { workorchdeps.UnregisterCatalogReadView(rawHub) })
	catalog := fakeSkillHubCatalog{
		global: []workorchdefinitioncontract.Skill{{ID: "skillhub:global:global-skill", Source: contextregistrycore.SkillSourceSkillHub}},
		workspaces: map[string][]workorchdefinitioncontract.Skill{
			"ws-001": {{ID: "skillhub:workspace:ws-001:workspace-skill", Source: contextregistrycore.SkillSourceSkillHub}},
		},
	}

	items, err := ListSkillsView(ctx, rawHub, contextregistrycore.SkillQuery{WorkspaceID: "ws-001"}, catalog)
	if err != nil {
		t.Fatalf("ListSkillsView err = %v", err)
	}
	got := make([]string, 0, len(items))
	for _, item := range items {
		got = append(got, item.ID)
	}
	want := []string{"repo-skill", "skillhub:global:global-skill", "skillhub:workspace:ws-001:workspace-skill"}
	if len(got) != len(want) {
		t.Fatalf("ids = %#v, want %#v", got, want)
	}
	for idx := range want {
		if got[idx] != want[idx] {
			t.Fatalf("ids = %#v, want %#v", got, want)
		}
	}
}

func subscribeMagicCommand[Command any](t *testing.T, hub magicevent.Hub, topic string, destination string, handle func(Command, magicevent.Result)) {
	t.Helper()
	observer := magicevent.NewSimpleObserver(destination, hub)
	observer.Subscribe(topic, func(ev magicevent.Event, result magicevent.Result) {
		cmd, ok := ev.Data().(Command)
		if !ok {
			t.Fatalf("event %s command type = %T", topic, ev.Data())
		}
		handle(cmd, result)
	})
}

func registrySkillFixture(id common.SkillID, name, version, instruction string) *catalogmodel.Skill {
	item := &catalogmodel.Skill{ID: id, Name: name, Version: version, Instruction: instruction}
	item.Provenance = workorchgovernancecontract.Provenance{
		Source: workorchgovernancecontract.SourceWorkOrchRegistry, Scope: workorchgovernancecontract.ScopeGlobal,
		ContentHash: workorchgovernancecontract.StableContentHash(item.Content()),
	}
	return item
}
