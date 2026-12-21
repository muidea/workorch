package appservice

import (
	"context"

	magicevent "github.com/muidea/magicCommon/event"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/governancecore"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/readmodelports"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/runtimecore"
	"github.com/muidea/workorch/internal/pkg/common"
)

type governanceSessionDependencies struct {
	hub            magicevent.Hub
	traces         governancecore.AutoGovernanceTraceReader
	workspaceScope common.WorkspaceID
}

func withReadModelSession[T any](ctx context.Context, session *runtimecore.Session, read func(context.Context, readModelDependencies) (T, error)) (ret T, err error) {
	deps, err := readModelDependenciesFromSession(session)
	if err != nil {
		return ret, err
	}
	defer session.CloseOnReturn(ctx, &err)
	return read(ctx, deps)
}

func withCommandHubSession[T any](ctx context.Context, session *runtimecore.Session, read func(context.Context, magicevent.Hub) (T, error)) (ret T, err error) {
	hub, err := session.RequiredCommandHub()
	if err != nil {
		return ret, err
	}
	defer session.CloseOnReturn(ctx, &err)
	return read(ctx, hub)
}

func withGovernanceSession[T any](ctx context.Context, session *runtimecore.Session, read func(context.Context, governanceSessionDependencies) (T, error)) (ret T, err error) {
	hub, err := session.RequiredCommandHub()
	if err != nil {
		return ret, err
	}
	deps := governanceSessionDependencies{
		hub:            hub,
		traces:         readmodelports.AutoGovernanceTraceReader{Hub: hub},
		workspaceScope: common.RuntimeWorkspaceIDFromContext(ctx),
	}
	defer session.CloseOnReturn(ctx, &err)
	return read(ctx, deps)
}
