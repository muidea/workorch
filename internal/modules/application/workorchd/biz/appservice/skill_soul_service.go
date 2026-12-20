package appservice

import (
	"context"

	magicevent "github.com/muidea/magicCommon/event"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/contextregistrycore"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/contextregistryports"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/runtimecore"
	"github.com/muidea/workorch/internal/pkg/workorchdefinitioncontract"
)

// source: skill_hub_service.go

const (
	skillSourceWorkOrchRegistry = contextregistrycore.SkillSourceWorkOrchRegistry
	skillSourceSkillHub         = contextregistrycore.SkillSourceSkillHub

	skillScopeWorkOrchRegistry = contextregistrycore.SkillScopeWorkOrchRegistry
	skillScopeGlobal           = contextregistrycore.SkillScopeGlobal
	skillScopeWorkspace        = contextregistrycore.SkillScopeWorkspace

	skillManagedByWorkorch = contextregistrycore.SkillManagedBy
	skillManagedBySkillHub = contextregistrycore.SkillManagedBySkillHub
)

var skillHubRunner contextregistryports.SkillHubCommandRunner = contextregistryports.SkillHubExecCommandRunner{}

func skillHubCatalogForEventHub(hub magicevent.Hub) contextregistrycore.SkillHubSkillCatalog {
	return contextregistryports.NewSkillHubCatalog(hub, listSkillHubGlobalSkills, listSkillHubWorkspaceSkills)
}

func listSkillHubGlobalSkills(ctx context.Context) ([]workorchdefinitioncontract.Skill, error) {
	return contextregistryports.ListSkillHubGlobalSkills(ctx, skillHubRunner)
}

func listSkillHubWorkspaceSkills(ctx context.Context, workspaceID string, deliverableDirectory string) ([]workorchdefinitioncontract.Skill, error) {
	return contextregistryports.ListSkillHubWorkspaceSkills(ctx, skillHubRunner, workspaceID, deliverableDirectory)
}

// source: skill_read_service.go

func ReadSkillWithSession(ctx context.Context, session *runtimecore.Session, skillID string, query ...contextregistrycore.SkillQuery) (ret workorchdefinitioncontract.Skill, err error) {
	return withCommandHubSession(ctx, session, func(ctx context.Context, hub magicevent.Hub) (workorchdefinitioncontract.Skill, error) {
		return contextregistryports.ReadSkillView(ctx, hub, skillID, contextregistrycore.FirstSkillQuery(query), skillHubCatalogForEventHub(hub))
	})
}

func ReadSkillWithBackend(ctx context.Context, backend string, dataRoot string, skillID string, query ...contextregistrycore.SkillQuery) (workorchdefinitioncontract.Skill, error) {
	return withBackendSession(ctx, backend, dataRoot, func(ctx context.Context, session *runtimecore.Session) (workorchdefinitioncontract.Skill, error) {
		return ReadSkillWithSession(ctx, session, skillID, query...)
	})
}

func ListSkillsWithSession(ctx context.Context, session *runtimecore.Session, query ...contextregistrycore.SkillQuery) (ret []workorchdefinitioncontract.Skill, err error) {
	return withCommandHubSession(ctx, session, func(ctx context.Context, hub magicevent.Hub) ([]workorchdefinitioncontract.Skill, error) {
		return contextregistryports.ListSkillsView(ctx, hub, contextregistrycore.FirstSkillQuery(query), skillHubCatalogForEventHub(hub))
	})
}

func ListSkillsWithBackend(ctx context.Context, backend string, dataRoot string, query ...contextregistrycore.SkillQuery) ([]workorchdefinitioncontract.Skill, error) {
	return withBackendSession(ctx, backend, dataRoot, func(ctx context.Context, session *runtimecore.Session) ([]workorchdefinitioncontract.Skill, error) {
		return ListSkillsWithSession(ctx, session, query...)
	})
}

// source: skill_service.go

func CreateSkillWithSession(ctx context.Context, session *runtimecore.Session, cmd workorchdefinitioncontract.SkillMutation) (ret workorchdefinitioncontract.Skill, err error) {
	return withCommandHubSession(ctx, session, func(ctx context.Context, hub magicevent.Hub) (workorchdefinitioncontract.Skill, error) {
		return contextregistryports.CreateSkill(ctx, hub, cmd)
	})
}

func CreateSkillWithBackend(ctx context.Context, backend string, dataRoot string, cmd workorchdefinitioncontract.SkillMutation) (workorchdefinitioncontract.Skill, error) {
	return withBackendSession(ctx, backend, dataRoot, func(ctx context.Context, session *runtimecore.Session) (workorchdefinitioncontract.Skill, error) {
		return CreateSkillWithSession(ctx, session, cmd)
	})
}

// source: soul_read_service.go

func ReadSoulWithSession(ctx context.Context, session *runtimecore.Session, soulID string) (ret workorchdefinitioncontract.Soul, err error) {
	return withCommandHubSession(ctx, session, func(ctx context.Context, hub magicevent.Hub) (workorchdefinitioncontract.Soul, error) {
		return contextregistryports.ReadSoul(ctx, hub, soulID)
	})
}

func ReadSoulWithBackend(ctx context.Context, backend string, dataRoot string, soulID string) (workorchdefinitioncontract.Soul, error) {
	return withBackendSession(ctx, backend, dataRoot, func(ctx context.Context, session *runtimecore.Session) (workorchdefinitioncontract.Soul, error) {
		return ReadSoulWithSession(ctx, session, soulID)
	})
}

func ListSoulsWithSession(ctx context.Context, session *runtimecore.Session) (ret []workorchdefinitioncontract.Soul, err error) {
	return withCommandHubSession(ctx, session, func(ctx context.Context, hub magicevent.Hub) ([]workorchdefinitioncontract.Soul, error) {
		return contextregistryports.ListSouls(ctx, hub)
	})
}

func ListSoulsWithBackend(ctx context.Context, backend string, dataRoot string) ([]workorchdefinitioncontract.Soul, error) {
	return withBackendSession(ctx, backend, dataRoot, func(ctx context.Context, session *runtimecore.Session) ([]workorchdefinitioncontract.Soul, error) {
		return ListSoulsWithSession(ctx, session)
	})
}

// source: soul_service.go

func CreateSoulWithSession(ctx context.Context, session *runtimecore.Session, cmd workorchdefinitioncontract.SoulMutation) (ret workorchdefinitioncontract.Soul, err error) {
	return withCommandHubSession(ctx, session, func(ctx context.Context, hub magicevent.Hub) (workorchdefinitioncontract.Soul, error) {
		return contextregistryports.CreateSoul(ctx, hub, cmd)
	})
}

func CreateSoulWithBackend(ctx context.Context, backend string, dataRoot string, cmd workorchdefinitioncontract.SoulMutation) (workorchdefinitioncontract.Soul, error) {
	return withBackendSession(ctx, backend, dataRoot, func(ctx context.Context, session *runtimecore.Session) (workorchdefinitioncontract.Soul, error) {
		return CreateSoulWithSession(ctx, session, cmd)
	})
}

func UpdateSoulWithSession(ctx context.Context, session *runtimecore.Session, soulID string, cmd workorchdefinitioncontract.SoulMutation) (ret workorchdefinitioncontract.Soul, err error) {
	return withCommandHubSession(ctx, session, func(ctx context.Context, hub magicevent.Hub) (workorchdefinitioncontract.Soul, error) {
		return contextregistryports.UpdateSoulByID(ctx, hub, soulID, cmd)
	})
}

func UpdateSoulWithBackend(ctx context.Context, backend string, dataRoot string, soulID string, cmd workorchdefinitioncontract.SoulMutation) (workorchdefinitioncontract.Soul, error) {
	return withBackendSession(ctx, backend, dataRoot, func(ctx context.Context, session *runtimecore.Session) (workorchdefinitioncontract.Soul, error) {
		return UpdateSoulWithSession(ctx, session, soulID, cmd)
	})
}

func DeleteSoulWithSession(ctx context.Context, session *runtimecore.Session, soulID string) (err error) {
	_, err = withCommandHubSession(ctx, session, func(ctx context.Context, hub magicevent.Hub) (struct{}, error) {
		return struct{}{}, contextregistryports.DeleteSoul(ctx, hub, soulID)
	})
	return err
}

func DeleteSoulWithBackend(ctx context.Context, backend string, dataRoot string, soulID string) error {
	_, err := withBackendSession(ctx, backend, dataRoot, func(ctx context.Context, session *runtimecore.Session) (struct{}, error) {
		return struct{}{}, DeleteSoulWithSession(ctx, session, soulID)
	})
	return err
}
