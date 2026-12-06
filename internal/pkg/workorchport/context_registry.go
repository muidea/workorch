package workorchport

import (
	"context"

	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/workorchdefinitioncontract"
	"github.com/muidea/workorch/internal/pkg/workorchprojectioncontract"
)

type SoulBackend interface {
	Create(ctx context.Context, s *workorchdefinitioncontract.SoulMutation) (*workorchdefinitioncontract.Soul, error)
	Get(ctx context.Context, id common.SoulID) (*workorchdefinitioncontract.Soul, error)
	List(ctx context.Context) ([]workorchdefinitioncontract.Soul, error)
	Update(ctx context.Context, id common.SoulID, s *workorchdefinitioncontract.SoulMutation) (*workorchdefinitioncontract.Soul, error)
	Delete(ctx context.Context, id common.SoulID) error
}

type SkillBackend interface {
	Create(ctx context.Context, s *workorchdefinitioncontract.SkillMutation) (*workorchdefinitioncontract.Skill, error)
	Get(ctx context.Context, id common.SkillID) (*workorchdefinitioncontract.Skill, error)
	List(ctx context.Context) ([]workorchdefinitioncontract.Skill, error)
}

type MCPBackend interface {
	CreateServer(ctx context.Context, s *workorchdefinitioncontract.MCPServerMutation) (*workorchdefinitioncontract.MCPServer, error)
	GetServer(ctx context.Context, id common.MCPServerID) (*workorchdefinitioncontract.MCPServer, error)
	ListServers(ctx context.Context) ([]workorchdefinitioncontract.MCPServer, error)
	UpdateServer(ctx context.Context, id common.MCPServerID, s *workorchdefinitioncontract.MCPServerMutation) (*workorchdefinitioncontract.MCPServer, error)
	ListCapabilities(ctx context.Context) ([]workorchdefinitioncontract.MCPCapability, error)
}

type MemoryBackend interface {
	Create(ctx context.Context, wsID common.WorkspaceID, m *workorchdefinitioncontract.MemoryMutation) (*workorchdefinitioncontract.MemoryItem, error)
	Get(ctx context.Context, wsID common.WorkspaceID, id common.MemoryID) (*workorchdefinitioncontract.MemoryItem, error)
	Update(ctx context.Context, wsID common.WorkspaceID, id common.MemoryID, m *workorchdefinitioncontract.MemoryMutation) (*workorchdefinitioncontract.MemoryItem, error)
	Delete(ctx context.Context, wsID common.WorkspaceID, id common.MemoryID) error
	List(ctx context.Context, wsID common.WorkspaceID) ([]workorchdefinitioncontract.MemoryItem, error)
	Search(ctx context.Context, query workorchprojectioncontract.MemorySearchQuery) ([]workorchdefinitioncontract.MemoryItem, error)
}
