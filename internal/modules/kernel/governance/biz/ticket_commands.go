package governance

import (
	"context"
	"sort"
	"strings"

	governanceevents "github.com/muidea/workorch/internal/modules/kernel/governance/pkg/events"
	governancemodel "github.com/muidea/workorch/internal/modules/kernel/governance/pkg/models"
	"github.com/muidea/workorch/internal/pkg/common"
)

func (m *Biz) executeGetTicketCommand(ctx context.Context, data any) (governanceevents.GetTicketResult, error) {
	cmd, ok := data.(governanceevents.GetTicketCommand)
	if !ok || cmd.TicketID == "" {
		return governanceevents.GetTicketResult{}, common.ErrInvalidArgument
	}
	item, err := m.tickets.Get(ctx, cmd.TicketID)
	if err != nil {
		return governanceevents.GetTicketResult{}, err
	}
	if !ticketMatchesDecisionScope(item, governanceCommandScope{WorkspaceID: cmd.WorkspaceID, RunID: cmd.RunID, StepID: cmd.StepID}) {
		return governanceevents.GetTicketResult{}, common.ErrNotFound
	}
	return governanceevents.GetTicketResult{Ticket: governancemodel.CloneTicket(item)}, nil
}

func (m *Biz) executeListTicketsCommand(ctx context.Context, data any) (governanceevents.ListTicketsResult, error) {
	cmd, ok := data.(governanceevents.ListTicketsCommand)
	if !ok || cmd.Scope != governanceevents.TicketListScopeAll {
		return governanceevents.ListTicketsResult{}, common.ErrInvalidArgument
	}
	items, err := m.tickets.List(ctx)
	if err != nil {
		return governanceevents.ListTicketsResult{}, err
	}
	page, next, err := paginateDecisionTickets(items, cmd.Cursor, cmd.Limit)
	return governanceevents.ListTicketsResult{Tickets: page, NextCursor: next}, err
}

func (m *Biz) executeListTicketsByRunCommand(ctx context.Context, data any) (governanceevents.ListTicketsByRunResult, error) {
	cmd, ok := data.(governanceevents.ListTicketsByRunCommand)
	if !ok || cmd.WorkspaceID == "" || cmd.RunID == "" {
		return governanceevents.ListTicketsByRunResult{}, common.ErrInvalidArgument
	}
	items, err := m.tickets.ListByRunID(ctx, cmd.RunID)
	if err != nil {
		return governanceevents.ListTicketsByRunResult{}, err
	}
	items = filterTicketsByDecisionScope(items, governanceCommandScope{WorkspaceID: cmd.WorkspaceID, RunID: cmd.RunID})
	page, next, err := paginateDecisionTickets(items, cmd.Cursor, cmd.Limit)
	return governanceevents.ListTicketsByRunResult{Tickets: page, NextCursor: next}, err
}

func (m *Biz) executeListTicketsByWorkspaceCommand(ctx context.Context, data any) (governanceevents.ListTicketsByWorkspaceResult, error) {
	cmd, ok := data.(governanceevents.ListTicketsByWorkspaceCommand)
	if !ok || cmd.WorkspaceID == "" {
		return governanceevents.ListTicketsByWorkspaceResult{}, common.ErrInvalidArgument
	}
	items, err := m.tickets.ListByWorkspaceID(ctx, cmd.WorkspaceID)
	if err != nil {
		return governanceevents.ListTicketsByWorkspaceResult{}, err
	}
	page, next, err := paginateDecisionTickets(items, cmd.Cursor, cmd.Limit)
	return governanceevents.ListTicketsByWorkspaceResult{Tickets: page, NextCursor: next}, err
}

func paginateDecisionTickets(items []*governancemodel.Ticket, cursor string, limit int) ([]*governancemodel.Ticket, string, error) {
	cursor, limit, err := governanceevents.NormalizeListWindow(cursor, limit)
	if err != nil {
		return nil, "", err
	}
	visible := make([]*governancemodel.Ticket, 0, len(items))
	for _, item := range items {
		if item == nil {
			continue
		}
		visible = append(visible, item)
	}
	sort.Slice(visible, func(i, j int) bool {
		return compareDecisionTicketOrder(visible[i], visible[j]) < 0
	})
	start := 0
	for start < len(visible) && compareDecisionTicketToCursor(visible[start], cursor) <= 0 {
		start++
	}
	end := start + limit
	if end > len(visible) {
		end = len(visible)
	}
	page := governancemodel.CloneTickets(visible[start:end])
	next := ""
	if end < len(visible) && len(page) > 0 {
		next = governanceevents.TicketCursor(page[len(page)-1])
	}
	return page, next, nil
}

func compareDecisionTicketOrder(left *governancemodel.Ticket, right *governancemodel.Ticket) int {
	if left == nil || right == nil {
		switch {
		case left == nil && right == nil:
			return 0
		case left == nil:
			return -1
		default:
			return 1
		}
	}
	if value := strings.Compare(string(left.WorkspaceID), string(right.WorkspaceID)); value != 0 {
		return value
	}
	if value := strings.Compare(string(left.RunID), string(right.RunID)); value != 0 {
		return value
	}
	return strings.Compare(string(left.ID), string(right.ID))
}

func compareDecisionTicketToCursor(item *governancemodel.Ticket, cursor string) int {
	if cursor == "" {
		return 1
	}
	workspaceID, remainder, ok := strings.Cut(cursor, "\x00")
	if !ok {
		return strings.Compare(governanceevents.TicketCursor(item), cursor)
	}
	runID, ticketID, ok := strings.Cut(remainder, "\x00")
	if !ok || strings.Contains(ticketID, "\x00") {
		return strings.Compare(governanceevents.TicketCursor(item), cursor)
	}
	if item == nil {
		return strings.Compare("", cursor)
	}
	if value := strings.Compare(string(item.WorkspaceID), workspaceID); value != 0 {
		return value
	}
	if value := strings.Compare(string(item.RunID), runID); value != 0 {
		return value
	}
	return strings.Compare(string(item.ID), ticketID)
}
