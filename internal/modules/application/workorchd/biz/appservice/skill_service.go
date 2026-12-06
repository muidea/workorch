package appservice

import (
	"context"

	magicevent "github.com/muidea/magicCommon/event"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/contextregistryports"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/runtimecore"
	"github.com/muidea/workorch/internal/pkg/workorchdefinitioncontract"
)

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
