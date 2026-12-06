package governance

import (
	"context"

	cd "github.com/muidea/magicCommon/def"
	magicevent "github.com/muidea/magicCommon/event"
	governanceevents "github.com/muidea/workorch/internal/modules/kernel/governance/pkg/events"
	"github.com/muidea/workorch/internal/pkg/common"
)

type decisionCommandFamily uint8

const (
	decisionCommandFamilyTicketQuery decisionCommandFamily = iota + 1
	decisionCommandFamilyResolution
)

func decisionCommandTopics() []string {
	return []string{
		governanceevents.TopicDecisionCommandEnsureResolved,
		governanceevents.TopicDecisionCommandGetTicket,
	}
}

func decisionCommandFamilyForTopic(topic string) (decisionCommandFamily, bool) {
	switch topic {
	case governanceevents.TopicDecisionCommandGetTicket:
		return decisionCommandFamilyTicketQuery, true
	case governanceevents.TopicDecisionCommandEnsureResolved:
		return decisionCommandFamilyResolution, true
	default:
		return 0, false
	}
}

func (m *Biz) handleDecisionCommand(ev magicevent.Event, result magicevent.Result) {
	if m == nil || m.tickets == nil || m.resolutions == nil || m.decisionService == nil || ev == nil {
		setDecisionMagicResult(result, struct{}{}, common.ErrInvalidArgument)
		return
	}
	if ev.ID() == governanceevents.TopicDecisionCommandEnsureResolved && !decisionResolutionIngressSourceAllowed(ev.Source()) {
		setDecisionMagicResult(result, governanceevents.EnsureResolvedResult{}, common.ErrInvalidArgument)
		return
	}
	data := ev.Data()
	ctx, err := m.bindDecisionCommandScope(ev.Context(), data)
	if err != nil {
		setDecisionMagicResult(result, struct{}{}, err)
		return
	}
	workspaceID := decisionCommandWorkspaceID(data)
	if workspaceID != "" {
		unlock := m.lockDecisionWorkspaceMutation(workspaceID)
		defer unlock()
	}
	switch ev.ID() {
	case governanceevents.TopicDecisionCommandGetTicket:
		response, err := m.executeGetTicketCommand(ctx, data)
		setDecisionMagicResult(result, response, err)
	case governanceevents.TopicDecisionCommandEnsureResolved:
		response, err := m.executeEnsureResolvedCommand(ctx, data)
		setDecisionMagicResult(result, response, err)
	default:
		setDecisionMagicResult(result, struct{}{}, common.ErrInvalidArgument)
	}
}

func (m *Biz) bindDecisionCommandScope(ctx context.Context, data any) (context.Context, error) {
	workspaceID := common.WorkspaceID("")
	switch cmd := data.(type) {
	case governanceevents.EnsureResolvedCommand:
		workspaceID = cmd.WorkspaceID
	case governanceevents.GetTicketCommand:
		workspaceID = cmd.WorkspaceID
	}
	if workspaceID == "" {
		return ctx, nil
	}
	return common.BindRuntimeWorkspaceContext(ctx, workspaceID)
}

func decisionCommandWorkspaceID(data any) common.WorkspaceID {
	switch cmd := data.(type) {
	case governanceevents.EnsureResolvedCommand:
		return cmd.WorkspaceID
	case governanceevents.GetTicketCommand:
		return cmd.WorkspaceID
	}
	return ""
}

func setDecisionMagicResult[Result any](result magicevent.Result, data Result, err error) {
	if result == nil {
		return
	}
	if err != nil {
		result.Set(nil, &cd.Error{Code: cd.Unexpected, Message: err.Error(), Cause: err})
		return
	}
	result.Set(data, nil)
}
