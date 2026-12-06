package server

import (
	"context"

	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/contextregistrycore"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/runtimecore"
	"github.com/muidea/workorch/internal/pkg/workorchdefinitioncontract"
)

// Soul/template/skill/MCP registry adapters are grouped here so registry
// mutations do not get mixed with Runtime execution or read-model code.
func (s *serverState) configureRegistryOperations(session *runtimecore.Session) {
	s.createSoul = func(ctx context.Context, _, _ string, cmd workorchdefinitioncontract.SoulMutation) (workorchdefinitioncontract.Soul, error) {
		var ret workorchdefinitioncontract.Soul
		err := withBorrowedTestSession(ctx, session, func(session *runtimecore.Session) error {
			var err error
			ret, err = appservice.CreateSoulWithSession(ctx, session, cmd)
			return err
		})
		return ret, err
	}
	s.updateSoul = func(ctx context.Context, _, _ string, soulID string, cmd workorchdefinitioncontract.SoulMutation) (workorchdefinitioncontract.Soul, error) {
		var ret workorchdefinitioncontract.Soul
		err := withBorrowedTestSession(ctx, session, func(session *runtimecore.Session) error {
			var err error
			ret, err = appservice.UpdateSoulWithSession(ctx, session, soulID, cmd)
			return err
		})
		return ret, err
	}
	s.deleteSoul = func(ctx context.Context, _, _, soulID string) error {
		return withBorrowedTestSession(ctx, session, func(session *runtimecore.Session) error {
			return appservice.DeleteSoulWithSession(ctx, session, soulID)
		})
	}
	s.deleteWorkspaceTemplate = func(ctx context.Context, _, _, templateID string) error {
		return withBorrowedTestSession(ctx, session, func(session *runtimecore.Session) error {
			return appservice.DeleteWorkspaceTemplateWithSession(ctx, session, templateID)
		})
	}
	s.readSoul = func(ctx context.Context, _, _, soulID string) (workorchdefinitioncontract.Soul, error) {
		var ret workorchdefinitioncontract.Soul
		err := withBorrowedTestSession(ctx, session, func(session *runtimecore.Session) error {
			var err error
			ret, err = appservice.ReadSoulWithSession(ctx, session, soulID)
			return err
		})
		return ret, err
	}
	s.listSouls = func(ctx context.Context, _, _ string) ([]workorchdefinitioncontract.Soul, error) {
		var ret []workorchdefinitioncontract.Soul
		err := withBorrowedTestSession(ctx, session, func(session *runtimecore.Session) error {
			var err error
			ret, err = appservice.ListSoulsWithSession(ctx, session)
			return err
		})
		return ret, err
	}
	s.createWorkspaceTemplate = func(ctx context.Context, _, _ string, cmd workorchdefinitioncontract.WorkspaceTemplate) (workorchdefinitioncontract.WorkspaceTemplate, error) {
		var ret workorchdefinitioncontract.WorkspaceTemplate
		err := withBorrowedTestSession(ctx, session, func(session *runtimecore.Session) error {
			var err error
			ret, err = appservice.CreateWorkspaceTemplateWithSession(ctx, session, cmd)
			return err
		})
		return ret, err
	}
	s.updateWorkspaceTemplate = func(ctx context.Context, _, _ string, templateID string, cmd workorchdefinitioncontract.WorkspaceTemplate) (workorchdefinitioncontract.WorkspaceTemplate, error) {
		var ret workorchdefinitioncontract.WorkspaceTemplate
		err := withBorrowedTestSession(ctx, session, func(session *runtimecore.Session) error {
			var err error
			ret, err = appservice.UpdateWorkspaceTemplateWithSession(ctx, session, templateID, cmd)
			return err
		})
		return ret, err
	}
	s.listWorkspaceTemplates = func(ctx context.Context, _, _ string) ([]workorchdefinitioncontract.WorkspaceTemplate, error) {
		var ret []workorchdefinitioncontract.WorkspaceTemplate
		err := withBorrowedTestSession(ctx, session, func(session *runtimecore.Session) error {
			var err error
			ret, err = appservice.ListWorkspaceTemplatesWithSession(ctx, session)
			return err
		})
		return ret, err
	}
	s.createSkill = func(ctx context.Context, _, _ string, cmd workorchdefinitioncontract.SkillMutation) (workorchdefinitioncontract.Skill, error) {
		var ret workorchdefinitioncontract.Skill
		err := withBorrowedTestSession(ctx, session, func(session *runtimecore.Session) error {
			var err error
			ret, err = appservice.CreateSkillWithSession(ctx, session, cmd)
			return err
		})
		return ret, err
	}
	s.readSkill = func(ctx context.Context, _, _, skillID string, query contextregistrycore.SkillQuery) (workorchdefinitioncontract.Skill, error) {
		var ret workorchdefinitioncontract.Skill
		err := withBorrowedTestSession(ctx, session, func(session *runtimecore.Session) error {
			var err error
			ret, err = appservice.ReadSkillWithSession(ctx, session, skillID, query)
			return err
		})
		return ret, err
	}
	s.listSkills = func(ctx context.Context, _, _ string, query contextregistrycore.SkillQuery) ([]workorchdefinitioncontract.Skill, error) {
		var ret []workorchdefinitioncontract.Skill
		err := withBorrowedTestSession(ctx, session, func(session *runtimecore.Session) error {
			var err error
			ret, err = appservice.ListSkillsWithSession(ctx, session, query)
			return err
		})
		return ret, err
	}
	s.createMCPServer = func(ctx context.Context, _, _ string, cmd workorchdefinitioncontract.MCPServerMutation) (workorchdefinitioncontract.MCPServer, error) {
		var ret workorchdefinitioncontract.MCPServer
		err := withBorrowedTestSession(ctx, session, func(session *runtimecore.Session) error {
			var err error
			ret, err = appservice.CreateMCPServerWithSession(ctx, session, cmd)
			return err
		})
		return ret, err
	}
	s.updateMCPServer = func(ctx context.Context, _, _ string, serverID string, cmd workorchdefinitioncontract.MCPServerMutation) (workorchdefinitioncontract.MCPServer, error) {
		var ret workorchdefinitioncontract.MCPServer
		err := withBorrowedTestSession(ctx, session, func(session *runtimecore.Session) error {
			var err error
			ret, err = appservice.UpdateMCPServerWithSession(ctx, session, serverID, cmd)
			return err
		})
		return ret, err
	}
	s.readMCPServer = func(ctx context.Context, _, _, serverID string) (workorchdefinitioncontract.MCPServer, error) {
		var ret workorchdefinitioncontract.MCPServer
		err := withBorrowedTestSession(ctx, session, func(session *runtimecore.Session) error {
			var err error
			ret, err = appservice.ReadMCPServerWithSession(ctx, session, serverID)
			return err
		})
		return ret, err
	}
	s.listMCPServers = func(ctx context.Context, _, _ string) ([]workorchdefinitioncontract.MCPServer, error) {
		var ret []workorchdefinitioncontract.MCPServer
		err := withBorrowedTestSession(ctx, session, func(session *runtimecore.Session) error {
			var err error
			ret, err = appservice.ListMCPServersWithSession(ctx, session)
			return err
		})
		return ret, err
	}
	s.listMCPServerTools = func(ctx context.Context, _, _, serverID string) ([]workorchdefinitioncontract.MCPTool, error) {
		var ret []workorchdefinitioncontract.MCPTool
		err := withBorrowedTestSession(ctx, session, func(session *runtimecore.Session) error {
			var err error
			ret, err = appservice.ListMCPServerToolsWithSession(ctx, session, serverID)
			return err
		})
		return ret, err
	}
	s.listMCPServerResources = func(ctx context.Context, _, _, serverID string) ([]workorchdefinitioncontract.MCPResource, error) {
		var ret []workorchdefinitioncontract.MCPResource
		err := withBorrowedTestSession(ctx, session, func(session *runtimecore.Session) error {
			var err error
			ret, err = appservice.ListMCPServerResourcesWithSession(ctx, session, serverID)
			return err
		})
		return ret, err
	}
	s.listMCPServerPrompts = func(ctx context.Context, _, _, serverID string) ([]workorchdefinitioncontract.MCPPrompt, error) {
		var ret []workorchdefinitioncontract.MCPPrompt
		err := withBorrowedTestSession(ctx, session, func(session *runtimecore.Session) error {
			var err error
			ret, err = appservice.ListMCPServerPromptsWithSession(ctx, session, serverID)
			return err
		})
		return ret, err
	}
	s.createMCPCapability = func(ctx context.Context, _, _ string, cmd workorchdefinitioncontract.MCPCapabilityMutation) (workorchdefinitioncontract.MCPCapability, error) {
		var ret workorchdefinitioncontract.MCPCapability
		err := withBorrowedTestSession(ctx, session, func(session *runtimecore.Session) error {
			var err error
			ret, err = appservice.CreateMCPCapabilityWithSession(ctx, session, cmd)
			return err
		})
		return ret, err
	}
	s.updateMCPCapability = func(ctx context.Context, _, _, capabilityID string, cmd workorchdefinitioncontract.MCPCapabilityMutation) (workorchdefinitioncontract.MCPCapability, error) {
		var ret workorchdefinitioncontract.MCPCapability
		err := withBorrowedTestSession(ctx, session, func(session *runtimecore.Session) error {
			var err error
			ret, err = appservice.UpdateMCPCapabilityWithSession(ctx, session, capabilityID, cmd)
			return err
		})
		return ret, err
	}
	s.readMCPCapability = func(ctx context.Context, _, _, capabilityID string) (workorchdefinitioncontract.MCPCapability, error) {
		var ret workorchdefinitioncontract.MCPCapability
		err := withBorrowedTestSession(ctx, session, func(session *runtimecore.Session) error {
			var err error
			ret, err = appservice.ReadMCPCapabilityWithSession(ctx, session, capabilityID)
			return err
		})
		return ret, err
	}
	s.listMCPCapabilities = func(ctx context.Context, _, _ string, query contextregistrycore.MCPCapabilityQuery) ([]workorchdefinitioncontract.MCPCapability, error) {
		var ret []workorchdefinitioncontract.MCPCapability
		err := withBorrowedTestSession(ctx, session, func(session *runtimecore.Session) error {
			var err error
			ret, err = appservice.ListMCPCapabilitiesWithSession(ctx, session, query)
			return err
		})
		return ret, err
	}
}
