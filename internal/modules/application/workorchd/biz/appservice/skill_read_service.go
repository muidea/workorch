package appservice

import (
	"context"

	magicevent "github.com/muidea/magicCommon/event"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/contextregistrycore"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/contextregistryports"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/runtimecore"
	"github.com/muidea/workorch/internal/pkg/workorchdefinitioncontract"
)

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
