package catalog

import (
	"context"

	magicevent "github.com/muidea/magicCommon/event"
	catalogevents "github.com/muidea/workorch/internal/modules/blocks/catalog/pkg/events"
	"github.com/muidea/workorch/internal/pkg/common"
)

func (m *Biz) executeMemoryItemCommand(ctx context.Context, ev magicevent.Event, result magicevent.Result) error {
	switch ev.ID() {
	case catalogevents.TopicObservePreparationInventory:
		c, ok := ev.Data().(catalogevents.ObservePreparationInventoryCommand)
		if !ok || ev.Source() != "application/workorchd" || c.Validate() != nil {
			setMagicResult(result, catalogevents.ObservePreparationInventoryResult{}, common.ErrInvalidArgument)
			return common.ErrInvalidArgument
		}
		value, err := m.observePreparationInventory(ctx, c)
		setMagicResult(result, value, err)
		return err
	case catalogevents.TopicMemoryCommandCreate:
		cmd, ok := ev.Data().(catalogevents.CreateMemoryCommand)
		if !ok {
			setMagicResult(result, catalogevents.CreateMemoryResult{}, common.ErrInvalidArgument)
			return common.ErrInvalidArgument
		}
		if err := m.memorySvc.createMemoryItem(ctx, cmd); err != nil {
			setMagicResult(result, catalogevents.CreateMemoryResult{}, err)
			return err
		}
		item, err := m.memorySvc.getMemoryItemScoped(ctx, cmd.WorkspaceID, cmd.MemoryID)
		if err != nil {
			setMagicResult(result, catalogevents.CreateMemoryResult{}, err)
			return err
		}
		m.publishMemoryChanged(ctx, catalogevents.TopicMemoryCreated, item)
		setMagicResult(result, catalogevents.CreateMemoryResult{WorkspaceID: cmd.WorkspaceID, MemoryID: cmd.MemoryID}, nil)
		return nil
	case catalogevents.TopicMemoryCommandListByWorkspace:
		cmd, ok := ev.Data().(catalogevents.ListMemoryByWorkspaceCommand)
		if !ok || cmd.WorkspaceID == "" {
			setMagicResult(result, catalogevents.ListMemoryByWorkspaceResult{}, common.ErrInvalidArgument)
			return common.ErrInvalidArgument
		}
		items, nextCursor, err := m.memorySvc.listMemoryByWorkspace(ctx, cmd.WorkspaceID, cmd.CursorAfterID, cmd.Limit)
		if err != nil {
			setMagicResult(result, catalogevents.ListMemoryByWorkspaceResult{}, err)
			return err
		}
		setMagicResult(result, (catalogevents.ListMemoryByWorkspaceResult{Items: items, NextCursor: nextCursor}).Clone(), nil)
		return nil
	case catalogevents.TopicMemoryCommandUpdate:
		cmd, ok := ev.Data().(catalogevents.UpdateMemoryCommand)
		if !ok {
			setMagicResult(result, catalogevents.UpdateMemoryResult{}, common.ErrInvalidArgument)
			return common.ErrInvalidArgument
		}
		if _, err := m.memorySvc.getMemoryItemScoped(ctx, cmd.WorkspaceID, cmd.MemoryID); err != nil {
			setMagicResult(result, catalogevents.UpdateMemoryResult{}, err)
			return err
		}
		if err := m.memorySvc.updateMemoryItem(ctx, catalogevents.CreateMemoryCommand(cmd)); err != nil {
			setMagicResult(result, catalogevents.UpdateMemoryResult{}, err)
			return err
		}
		item, err := m.memorySvc.getMemoryItemScoped(ctx, cmd.WorkspaceID, cmd.MemoryID)
		if err != nil {
			setMagicResult(result, catalogevents.UpdateMemoryResult{}, err)
			return err
		}
		m.publishMemoryChanged(ctx, catalogevents.TopicMemoryUpdated, item)
		setMagicResult(result, catalogevents.UpdateMemoryResult{WorkspaceID: cmd.WorkspaceID, MemoryID: cmd.MemoryID}, nil)
		return nil
	case catalogevents.TopicMemoryCommandDelete:
		cmd, ok := ev.Data().(catalogevents.DeleteMemoryCommand)
		if !ok || cmd.WorkspaceID == "" || cmd.MemoryID == "" {
			setMagicResult(result, catalogevents.DeleteMemoryResult{}, common.ErrInvalidArgument)
			return common.ErrInvalidArgument
		}
		item, err := m.memorySvc.getMemoryItemScoped(ctx, cmd.WorkspaceID, cmd.MemoryID)
		if err != nil {
			setMagicResult(result, catalogevents.DeleteMemoryResult{}, err)
			return err
		}
		if err := m.memorySvc.deleteMemoryItem(ctx, cmd.MemoryID); err != nil {
			setMagicResult(result, catalogevents.DeleteMemoryResult{}, err)
			return err
		}
		m.publishMemoryChanged(ctx, catalogevents.TopicMemoryDeleted, item)
		setMagicResult(result, catalogevents.DeleteMemoryResult{WorkspaceID: cmd.WorkspaceID, MemoryID: cmd.MemoryID}, nil)
		return nil
	default:
		setMagicResult(result, struct{}{}, common.ErrInvalidArgument)
		return common.ErrInvalidArgument
	}
}
