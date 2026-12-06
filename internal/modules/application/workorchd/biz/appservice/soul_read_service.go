package appservice

import (
	"context"

	magicevent "github.com/muidea/magicCommon/event"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/contextregistryports"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/runtimecore"
	"github.com/muidea/workorch/internal/pkg/workorchdefinitioncontract"
)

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
