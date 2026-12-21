package appservice

import (
	"context"

	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/appmodelcore"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/governanceports"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/runtimecore"
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/workorchprojectioncontract"
)

// source: decision_resolution_service.go

func ResolveDecisionWithSession(ctx context.Context, session *runtimecore.Session, ticketID string, cmd appmodelcore.ResolveDecisionCommand) (ret workorchprojectioncontract.Decision, err error) {
	return withGovernanceSession(ctx, session, func(ctx context.Context, deps governanceSessionDependencies) (workorchprojectioncontract.Decision, error) {
		return governanceports.ResolveDecisionView(ctx, deps.hub, deps.traces, common.TicketID(ticketID), cmd, deps.workspaceScope)
	})
}

func BatchResolveDecisionsWithSession(ctx context.Context, session *runtimecore.Session, cmd appmodelcore.BatchResolveDecisionCommand) (ret []workorchprojectioncontract.Decision, err error) {
	return withGovernanceSession(ctx, session, func(ctx context.Context, deps governanceSessionDependencies) ([]workorchprojectioncontract.Decision, error) {
		return governanceports.BatchResolveDecisionViews(ctx, deps.hub, deps.traces, cmd, deps.workspaceScope)
	})
}

// source: decision_service.go

func ReadDecisionWithSession(ctx context.Context, session *runtimecore.Session, ticketID string) (ret workorchprojectioncontract.Decision, err error) {
	return withGovernanceSession(ctx, session, func(ctx context.Context, deps governanceSessionDependencies) (workorchprojectioncontract.Decision, error) {
		return governanceports.DecisionView(ctx, deps.hub, deps.traces, common.TicketID(ticketID), deps.workspaceScope)
	})
}

func ListDecisionsWithSession(ctx context.Context, session *runtimecore.Session, workspaceID string, runID string) (ret []workorchprojectioncontract.Decision, err error) {
	return withGovernanceSession(ctx, session, func(ctx context.Context, deps governanceSessionDependencies) ([]workorchprojectioncontract.Decision, error) {
		return governanceports.DecisionViewsForQuery(ctx, deps.hub, deps.traces, workspaceID, runID)
	})
}

func ListDecisionPageWithSession(ctx context.Context, session *runtimecore.Session, query workorchprojectioncontract.RunResourcePageQuery) (ret appmodelcore.DecisionPage, err error) {
	return withGovernanceSession(ctx, session, func(ctx context.Context, deps governanceSessionDependencies) (appmodelcore.DecisionPage, error) {
		return governanceports.DecisionPage(ctx, deps.hub, deps.traces, query)
	})
}
