package governanceports

import (
	"context"
	"strings"

	magicevent "github.com/muidea/magicCommon/event"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/appmodelcore"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/governancecore"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/ownerevent"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/ownerreadports"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/readmodelprojection"
	governanceevents "github.com/muidea/workorch/internal/modules/kernel/governance/pkg/events"
	governancemodel "github.com/muidea/workorch/internal/modules/kernel/governance/pkg/models"
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/workorcheventpayload"
	"github.com/muidea/workorch/internal/pkg/workorchprojectioncontract"
)

// source: approval_page_views.go

func ApprovalPage(ctx context.Context, hub magicevent.Hub, traces governancecore.AutoGovernanceTraceReader, query workorchprojectioncontract.RunResourcePageQuery) (appmodelcore.ApprovalPage, error) {
	filtered, err := ApprovalsForQuery(ctx, hub, string(query.WorkspaceID), string(query.RunID))
	if err != nil {
		return appmodelcore.ApprovalPage{}, err
	}
	pageApprovals, limit, cursorAfterID, nextCursor, hasMore := readmodelprojection.GovernanceProjection().PageApprovals(filtered, query)
	approvals := make([]workorchprojectioncontract.Approval, 0, len(pageApprovals))
	for _, item := range pageApprovals {
		summary, err := governancecore.LatestAutoGovernanceSummary(ctx, traces, item.WorkspaceID, item.RunID, "approval", string(item.ID))
		if err != nil {
			return appmodelcore.ApprovalPage{}, err
		}
		approvals = append(approvals, readmodelprojection.GovernanceProjection().ProjectApprovalView(readmodelprojection.GovernanceProjection().MapApproval(item, summary)))
	}
	return appmodelcore.ApprovalPage{
		WorkspaceID: strings.TrimSpace(string(query.WorkspaceID)),
		RunID:       strings.TrimSpace(string(query.RunID)),
		Approvals:   approvals,
		CursorPage: workorchprojectioncontract.CursorPage{
			Limit:             limit,
			CursorAfterID:     cursorAfterID,
			NextCursorAfterID: nextCursor,
			HasMore:           hasMore,
		},
	}, nil
}

// source: approval_views.go

func ApprovalView(ctx context.Context, hub magicevent.Hub, traces governancecore.AutoGovernanceTraceReader, approvalID common.ApprovalID, scope common.WorkspaceID) (workorchprojectioncontract.Approval, error) {
	item, err := ReadApproval(contextWithGovernanceScope(ctx, scope), hub, approvalID)
	if err != nil {
		return workorchprojectioncontract.Approval{}, err
	}
	return ApprovalViewForItem(ctx, traces, item, scope)
}

func ApprovalViewForItem(ctx context.Context, traces governancecore.AutoGovernanceTraceReader, item *governancemodel.Approval, scope common.WorkspaceID) (workorchprojectioncontract.Approval, error) {
	if err := governancecore.EnsureApprovalWorkspaceScope(scope, item); err != nil {
		return workorchprojectioncontract.Approval{}, err
	}
	autoGovernance, err := governancecore.LatestAutoGovernanceSummary(ctx, traces, item.WorkspaceID, item.RunID, "approval", string(item.ID))
	if err != nil {
		return workorchprojectioncontract.Approval{}, err
	}
	return readmodelprojection.GovernanceProjection().MapApproval(item, autoGovernance), nil
}

func ApprovalViewsForQuery(ctx context.Context, hub magicevent.Hub, traces governancecore.AutoGovernanceTraceReader, workspaceID string, runID string) ([]workorchprojectioncontract.Approval, error) {
	items, err := ApprovalsForQuery(ctx, hub, workspaceID, runID)
	if err != nil {
		return nil, err
	}
	ret := make([]workorchprojectioncontract.Approval, 0, len(items))
	for _, item := range items {
		view, err := ApprovalViewForItem(ctx, traces, item, "")
		if err != nil {
			return nil, err
		}
		ret = append(ret, view)
	}
	return ret, nil
}

// source: approval_reads.go

func ReadApproval(ctx context.Context, hub magicevent.Hub, approvalID common.ApprovalID) (*governancemodel.Approval, error) {
	return ownerreadports.ReadApprovalByOwnerCommand(ctx, hub, approvalID)
}

func ListApprovals(ctx context.Context, hub magicevent.Hub) ([]*governancemodel.Approval, error) {
	return ownerreadports.ListApprovalsByOwnerCommand(ctx, hub)
}

func ListApprovalsByWorkspace(ctx context.Context, hub magicevent.Hub, workspaceID common.WorkspaceID) ([]*governancemodel.Approval, error) {
	return ownerreadports.ListApprovalsByWorkspaceOwnerCommand(ctx, hub, workspaceID)
}

func ListApprovalsByRun(ctx context.Context, hub magicevent.Hub, runID common.RunID) ([]*governancemodel.Approval, error) {
	return ownerreadports.ListApprovalsByRunOwnerCommand(ctx, hub, runID)
}

func ApprovalsForQuery(ctx context.Context, hub magicevent.Hub, workspaceID string, runID string) ([]*governancemodel.Approval, error) {
	workspaceID = strings.TrimSpace(workspaceID)
	runID = strings.TrimSpace(runID)
	if workspaceID != "" {
		ctx = contextWithGovernanceScope(ctx, common.WorkspaceID(workspaceID))
	}
	var (
		items []*governancemodel.Approval
		err   error
	)
	switch {
	case runID != "" && workspaceID != "":
		items, err = ListApprovalsByRun(ctx, hub, common.RunID(runID))
	case workspaceID != "":
		items, err = ListApprovalsByWorkspace(ctx, hub, common.WorkspaceID(workspaceID))
	default:
		items, err = ListApprovals(ctx, hub)
	}
	if err != nil {
		return nil, err
	}
	filtered := make([]*governancemodel.Approval, 0, len(items))
	for _, item := range items {
		if item == nil {
			continue
		}
		if workspaceID != "" && string(item.WorkspaceID) != workspaceID {
			continue
		}
		if runID != "" && string(item.RunID) != runID {
			continue
		}
		filtered = append(filtered, item)
	}
	return filtered, nil
}

// source: approval_commands.go

func ApproveApprovalItem(ctx context.Context, hub magicevent.Hub, item *governancemodel.Approval) (*governancemodel.Approval, error) {
	return resolveApprovalItem(ctx, hub, governanceevents.TopicApprovalCommandEnsureApproved, item, workorcheventpayload.Payload{})
}

func RejectApprovalItem(ctx context.Context, hub magicevent.Hub, item *governancemodel.Approval) (*governancemodel.Approval, error) {
	return resolveApprovalItem(ctx, hub, governanceevents.TopicApprovalCommandEnsureRejected, item, workorcheventpayload.Payload{})
}

func ResolveApprovalItemWithContext(ctx context.Context, hub magicevent.Hub, item *governancemodel.Approval, action string, resolutionContext workorcheventpayload.Payload) (*governancemodel.Approval, error) {
	if action == "approve" {
		return resolveApprovalItem(ctx, hub, governanceevents.TopicApprovalCommandEnsureApproved, item, resolutionContext)
	}
	return resolveApprovalItem(ctx, hub, governanceevents.TopicApprovalCommandEnsureRejected, item, resolutionContext)
}

func resolveApprovalItem(ctx context.Context, hub magicevent.Hub, topic string, item *governancemodel.Approval, resolutionContext workorcheventpayload.Payload) (*governancemodel.Approval, error) {
	if item == nil || item.ID == "" {
		return nil, common.ErrInvalidArgument
	}
	if topic == governanceevents.TopicApprovalCommandEnsureApproved {
		return resolveApproved(ctx, hub, governanceevents.EnsureApprovedCommand{
			ApprovalID: item.ID, WorkspaceID: item.WorkspaceID, RunID: item.RunID,
			Principal:         governancemodel.ApprovalResolutionPrincipal{Kind: governancemodel.ApprovalResolutionPrincipalHumanOperator, SubjectID: "application/workorchd/appservice"},
			ResolutionContext: resolutionContext.Clone().Fields,
		})
	}
	return resolveRejected(ctx, hub, governanceevents.EnsureRejectedCommand{
		ApprovalID: item.ID, WorkspaceID: item.WorkspaceID, RunID: item.RunID,
		Principal:         governancemodel.ApprovalResolutionPrincipal{Kind: governancemodel.ApprovalResolutionPrincipalHumanOperator, SubjectID: "application/workorchd/appservice"},
		ResolutionContext: resolutionContext.Clone().Fields,
	})
}

func resolveApproved(ctx context.Context, hub magicevent.Hub, cmd governanceevents.EnsureApprovedCommand) (*governancemodel.Approval, error) {
	topic := governanceevents.TopicApprovalCommandEnsureApproved
	event := magicevent.NewEventWithContext(topic, "application/workorchd/appservice", governanceevents.CommandDestination, magicevent.NewHeader(), ctx, cmd)
	return resolveApprovalEvent[governanceevents.EnsureApprovedResult](hub, topic, event, cmd.ApprovalID, cmd.WorkspaceID, cmd.RunID)
}

func resolveRejected(ctx context.Context, hub magicevent.Hub, cmd governanceevents.EnsureRejectedCommand) (*governancemodel.Approval, error) {
	topic := governanceevents.TopicApprovalCommandEnsureRejected
	event := magicevent.NewEventWithContext(topic, "application/workorchd/appservice", governanceevents.CommandDestination, magicevent.NewHeader(), ctx, cmd)
	return resolveApprovalEvent[governanceevents.EnsureRejectedResult](hub, topic, event, cmd.ApprovalID, cmd.WorkspaceID, cmd.RunID)
}

type approvalResolutionResult interface {
	governanceevents.EnsureApprovedResult | governanceevents.EnsureRejectedResult
}

func resolveApprovalEvent[Response approvalResolutionResult](hub magicevent.Hub, topic string, event magicevent.Event, approvalID common.ApprovalID, workspaceID common.WorkspaceID, runID common.RunID) (*governancemodel.Approval, error) {
	if hub == nil {
		return nil, common.ErrInvalidArgument
	}
	ownerevent.BindLane(event, governanceevents.Contracts(), topic, "approval", string(approvalID), workspaceID, runID, "")
	response, err := ownerevent.Approval[Response](hub.Send(event), topic)
	if err != nil {
		return nil, err
	}
	var item *governancemodel.Approval
	switch value := any(response).(type) {
	case governanceevents.EnsureApprovedResult:
		item = value.Approval
	case governanceevents.EnsureRejectedResult:
		item = value.Approval
	}
	if item == nil {
		return nil, common.ErrInvalidArgument
	}
	return item, nil
}
