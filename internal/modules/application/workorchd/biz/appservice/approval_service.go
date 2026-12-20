package appservice

import (
	"context"

	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/appmodelcore"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/governanceports"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/runtimecore"
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/workorchprojectioncontract"
)

// source: approval_resolution_service.go

func ApproveApprovalWithSession(ctx context.Context, session *runtimecore.Session, approvalID string) (ret workorchprojectioncontract.Approval, err error) {
	return ResolveApprovalWithSession(ctx, session, approvalID, appmodelcore.ResolveApprovalCommand{Action: "approve"})
}

func ResolveApprovalWithSession(ctx context.Context, session *runtimecore.Session, approvalID string, cmd appmodelcore.ResolveApprovalCommand) (ret workorchprojectioncontract.Approval, err error) {
	return withGovernanceSession(ctx, session, func(ctx context.Context, deps governanceSessionDependencies) (workorchprojectioncontract.Approval, error) {
		return governanceports.ResolveApprovalViewWithCommand(ctx, deps.hub, deps.traces, common.ApprovalID(approvalID), cmd, deps.workspaceScope)
	})
}

func ApproveApprovalWithBackend(ctx context.Context, backend string, dataRoot string, approvalID string) (workorchprojectioncontract.Approval, error) {
	return ResolveApprovalWithBackend(ctx, backend, dataRoot, approvalID, appmodelcore.ResolveApprovalCommand{Action: "approve"})
}

func ResolveApprovalWithBackend(ctx context.Context, backend string, dataRoot string, approvalID string, cmd appmodelcore.ResolveApprovalCommand) (workorchprojectioncontract.Approval, error) {
	return withBackendSession(ctx, backend, dataRoot, func(ctx context.Context, session *runtimecore.Session) (workorchprojectioncontract.Approval, error) {
		return ResolveApprovalWithSession(ctx, session, approvalID, cmd)
	})
}

func ApproveApprovalFromEnv(ctx context.Context, approvalID string) (workorchprojectioncontract.Approval, error) {
	return withEnvSession(ctx, func(ctx context.Context, session *runtimecore.Session) (workorchprojectioncontract.Approval, error) {
		return ApproveApprovalWithSession(ctx, session, approvalID)
	})
}

func RejectApprovalWithSession(ctx context.Context, session *runtimecore.Session, approvalID string) (ret workorchprojectioncontract.Approval, err error) {
	return ResolveApprovalWithSession(ctx, session, approvalID, appmodelcore.ResolveApprovalCommand{Action: "reject"})
}

func BatchResolveApprovalsWithSession(ctx context.Context, session *runtimecore.Session, cmd appmodelcore.BatchResolveApprovalCommand) (ret []workorchprojectioncontract.Approval, err error) {
	return withGovernanceSession(ctx, session, func(ctx context.Context, deps governanceSessionDependencies) ([]workorchprojectioncontract.Approval, error) {
		return governanceports.BatchResolveApprovalViews(ctx, deps.hub, deps.traces, cmd, deps.workspaceScope)
	})
}

func RejectApprovalWithBackend(ctx context.Context, backend string, dataRoot string, approvalID string) (workorchprojectioncontract.Approval, error) {
	return ResolveApprovalWithBackend(ctx, backend, dataRoot, approvalID, appmodelcore.ResolveApprovalCommand{Action: "reject"})
}

func BatchResolveApprovalsWithBackend(ctx context.Context, backend string, dataRoot string, cmd appmodelcore.BatchResolveApprovalCommand) ([]workorchprojectioncontract.Approval, error) {
	return withBackendSession(ctx, backend, dataRoot, func(ctx context.Context, session *runtimecore.Session) ([]workorchprojectioncontract.Approval, error) {
		return BatchResolveApprovalsWithSession(ctx, session, cmd)
	})
}

func RejectApprovalFromEnv(ctx context.Context, approvalID string) (workorchprojectioncontract.Approval, error) {
	return withEnvSession(ctx, func(ctx context.Context, session *runtimecore.Session) (workorchprojectioncontract.Approval, error) {
		return RejectApprovalWithSession(ctx, session, approvalID)
	})
}

func BatchResolveApprovalsFromEnv(ctx context.Context, cmd appmodelcore.BatchResolveApprovalCommand) ([]workorchprojectioncontract.Approval, error) {
	return withEnvSession(ctx, func(ctx context.Context, session *runtimecore.Session) ([]workorchprojectioncontract.Approval, error) {
		return BatchResolveApprovalsWithSession(ctx, session, cmd)
	})
}

// source: approval_service.go

func ReadApprovalWithSession(ctx context.Context, session *runtimecore.Session, approvalID string) (ret workorchprojectioncontract.Approval, err error) {
	return withGovernanceSession(ctx, session, func(ctx context.Context, deps governanceSessionDependencies) (workorchprojectioncontract.Approval, error) {
		return governanceports.ApprovalView(ctx, deps.hub, deps.traces, common.ApprovalID(approvalID), deps.workspaceScope)
	})
}

func ReadApprovalWithBackend(ctx context.Context, backend string, dataRoot string, approvalID string) (workorchprojectioncontract.Approval, error) {
	return withBackendSession(ctx, backend, dataRoot, func(ctx context.Context, session *runtimecore.Session) (workorchprojectioncontract.Approval, error) {
		return ReadApprovalWithSession(ctx, session, approvalID)
	})
}

func ReadApprovalFromEnv(ctx context.Context, approvalID string) (workorchprojectioncontract.Approval, error) {
	return withEnvSession(ctx, func(ctx context.Context, session *runtimecore.Session) (workorchprojectioncontract.Approval, error) {
		return ReadApprovalWithSession(ctx, session, approvalID)
	})
}

func ListApprovalsWithSession(ctx context.Context, session *runtimecore.Session, workspaceID string, runID string) (ret []workorchprojectioncontract.Approval, err error) {
	return withGovernanceSession(ctx, session, func(ctx context.Context, deps governanceSessionDependencies) ([]workorchprojectioncontract.Approval, error) {
		return governanceports.ApprovalViewsForQuery(ctx, deps.hub, deps.traces, workspaceID, runID)
	})
}

func ListApprovalsWithBackend(ctx context.Context, backend string, dataRoot string, workspaceID string, runID string) ([]workorchprojectioncontract.Approval, error) {
	return withBackendSession(ctx, backend, dataRoot, func(ctx context.Context, session *runtimecore.Session) ([]workorchprojectioncontract.Approval, error) {
		return ListApprovalsWithSession(ctx, session, workspaceID, runID)
	})
}

func ListApprovalPageWithSession(ctx context.Context, session *runtimecore.Session, query workorchprojectioncontract.RunResourcePageQuery) (ret appmodelcore.ApprovalPage, err error) {
	return withGovernanceSession(ctx, session, func(ctx context.Context, deps governanceSessionDependencies) (appmodelcore.ApprovalPage, error) {
		return governanceports.ApprovalPage(ctx, deps.hub, deps.traces, query)
	})
}

func ListApprovalPageWithBackend(ctx context.Context, backend string, dataRoot string, query workorchprojectioncontract.RunResourcePageQuery) (appmodelcore.ApprovalPage, error) {
	return withBackendSession(ctx, backend, dataRoot, func(ctx context.Context, session *runtimecore.Session) (appmodelcore.ApprovalPage, error) {
		return ListApprovalPageWithSession(ctx, session, query)
	})
}

func ListApprovalsFromEnv(ctx context.Context, workspaceID string, runID string) ([]workorchprojectioncontract.Approval, error) {
	return withEnvSession(ctx, func(ctx context.Context, session *runtimecore.Session) ([]workorchprojectioncontract.Approval, error) {
		return ListApprovalsWithSession(ctx, session, workspaceID, runID)
	})
}
