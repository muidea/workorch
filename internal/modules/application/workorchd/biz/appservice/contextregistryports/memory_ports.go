package contextregistryports

import (
	"context"
	"strings"

	magicevent "github.com/muidea/magicCommon/event"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/contextregistrycore"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/ownerevent"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/ownerreadports"
	memoryevents "github.com/muidea/workorch/internal/modules/blocks/catalog/pkg/events"
	memorymodel "github.com/muidea/workorch/internal/modules/blocks/catalog/pkg/models"
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/workorchdefinitioncontract"
	"github.com/muidea/workorch/internal/pkg/workorchprojectioncontract"
)

// source: source.go

const sourceModule = "application/workorchd/context-registry"

// source: memory_workspace.go

func EnsureWorkspaceExists(ctx context.Context, hub magicevent.Hub, workspaceID string) error {
	id := common.WorkspaceID(workspaceID)
	ctx = common.ContextWithRuntimeWorkspaceID(ctx, id)
	_, err := ownerreadports.ReadWorkspaceByOwnerCommand(ctx, hub, id)
	return err
}

// source: memory_queries.go

func ReadMemoryItem(ctx context.Context, hub magicevent.Hub, memoryID string) (*memorymodel.MemoryItem, error) {
	return ownerreadports.ReadMemoryItemByOwnerCommand(ctx, hub, common.MemoryID(memoryID))
}

func ListMemoryByWorkspace(ctx context.Context, hub magicevent.Hub, workspaceID string) ([]*memorymodel.MemoryItem, error) {
	return ownerreadports.ListMemoryItemsByWorkspaceOwnerCommand(ctx, hub, common.WorkspaceID(workspaceID))
}

func SearchMemory(ctx context.Context, hub magicevent.Hub, query workorchprojectioncontract.MemorySearchQuery) ([]*memorymodel.MemoryItem, error) {
	return ownerreadports.SearchMemoryByOwnerCommand(ctx, hub, query)
}

// source: memory_usecases.go

func ReadMemoryItemView(ctx context.Context, hub magicevent.Hub, memoryID string) (workorchdefinitioncontract.MemoryItem, error) {
	if hub == nil {
		return workorchdefinitioncontract.MemoryItem{}, common.ErrInvalidArgument
	}
	memoryID = strings.TrimSpace(memoryID)
	if memoryID == "" {
		return workorchdefinitioncontract.MemoryItem{}, common.ErrInvalidArgument
	}
	item, err := ReadMemoryItem(ctx, hub, memoryID)
	if err != nil {
		return workorchdefinitioncontract.MemoryItem{}, err
	}
	return contextregistrycore.MapMemoryItem(item), nil
}

func ListMemoryByWorkspaceView(ctx context.Context, hub magicevent.Hub, workspaceID string, query string) ([]workorchdefinitioncontract.MemoryItem, error) {
	if hub == nil {
		return nil, common.ErrInvalidArgument
	}
	var err error
	var items []*memorymodel.MemoryItem
	if query != "" {
		ownerQuery := workorchprojectioncontract.MemorySearchQuery{
			WorkspaceID: common.WorkspaceID(workspaceID),
			Query:       query,
		}
		items, err = SearchMemory(ctx, hub, ownerQuery)
	} else {
		items, err = ListMemoryByWorkspace(ctx, hub, workspaceID)
	}
	if err != nil {
		return nil, err
	}
	return contextregistrycore.MapMemoryItems(items), nil
}

func SearchMemoryView(ctx context.Context, hub magicevent.Hub, query workorchprojectioncontract.MemorySearchQuery) ([]workorchdefinitioncontract.MemoryItem, error) {
	if hub == nil {
		return nil, common.ErrInvalidArgument
	}
	query = query.Normalized()
	if query.WorkspaceID == "" {
		return nil, common.ErrInvalidArgument
	}
	items, err := SearchMemory(ctx, hub, query)
	if err != nil {
		return nil, err
	}
	return contextregistrycore.MapMemoryItems(items), nil
}

// source: memory_write_views.go

func CreateMemoryItemForWorkspace(ctx context.Context, commandHub magicevent.Hub, workspaceID string, cmd workorchdefinitioncontract.MemoryMutation) (workorchdefinitioncontract.MemoryItem, error) {
	if commandHub == nil {
		return workorchdefinitioncontract.MemoryItem{}, common.ErrInvalidArgument
	}
	if err := EnsureWorkspaceExists(ctx, commandHub, workspaceID); err != nil {
		return workorchdefinitioncontract.MemoryItem{}, err
	}
	memoryID := cmd.MemoryID
	if memoryID == "" {
		memoryID = contextregistrycore.GenerateContextID("memory")
	}
	item, err := CreateMemoryItem(ctx, commandHub, contextregistrycore.MemoryItemFromCommand(memoryID, workspaceID, cmd))
	if err != nil {
		return workorchdefinitioncontract.MemoryItem{}, err
	}
	return contextregistrycore.MapMemoryItem(item), nil
}

func UpdateMemoryItemView(ctx context.Context, commandHub magicevent.Hub, memoryID string, cmd workorchdefinitioncontract.MemoryMutation) (workorchdefinitioncontract.MemoryItem, error) {
	if commandHub == nil {
		return workorchdefinitioncontract.MemoryItem{}, common.ErrInvalidArgument
	}
	memoryID = strings.TrimSpace(memoryID)
	if memoryID == "" {
		return workorchdefinitioncontract.MemoryItem{}, common.ErrInvalidArgument
	}
	if strings.TrimSpace(cmd.MemoryID) != "" && strings.TrimSpace(cmd.MemoryID) != memoryID {
		return workorchdefinitioncontract.MemoryItem{}, common.ErrInvalidArgument
	}
	existing, err := ReadMemoryItem(ctx, commandHub, memoryID)
	if err != nil {
		return workorchdefinitioncontract.MemoryItem{}, err
	}
	merged := contextregistrycore.MergeMemoryUpdateCommand(existing, cmd)
	item, err := UpdateMemoryItem(ctx, commandHub, contextregistrycore.MemoryItemFromMergedCommand(memoryID, existing.WorkspaceID, merged))
	if err != nil {
		return workorchdefinitioncontract.MemoryItem{}, err
	}
	return contextregistrycore.MapMemoryItem(item), nil
}

func DeleteMemoryItemView(ctx context.Context, commandHub magicevent.Hub, memoryID string) error {
	if commandHub == nil {
		return common.ErrInvalidArgument
	}
	memoryID = strings.TrimSpace(memoryID)
	if memoryID == "" {
		return common.ErrInvalidArgument
	}
	existing, err := ReadMemoryItem(ctx, commandHub, memoryID)
	if err != nil {
		return err
	}
	return DeleteMemoryItem(common.ContextWithRuntimeWorkspaceID(ctx, existing.WorkspaceID), commandHub, memoryID)
}

// source: memory_commands.go

func PublishMemoryItem(ctx context.Context, hub magicevent.Hub, topic string, item *memorymodel.MemoryItem) error {
	if item == nil {
		return common.ErrInvalidArgument
	}
	ctx = common.ContextWithRuntimeWorkspaceID(ctx, item.WorkspaceID)
	if hub == nil {
		return common.ErrInvalidArgument
	}
	switch topic {
	case memoryevents.TopicMemoryCommandCreate:
		event := magicevent.NewEventWithContext(topic, sourceModule, memoryevents.CommandDestination, magicevent.NewHeader(), ctx, memoryevents.CreateMemoryCommandFromModel(item))
		ownerevent.BindLane(event, memoryevents.Contracts(), topic, "memory", string(item.ID), item.WorkspaceID, item.RunID, "")
		_, err := ownerevent.Memory[memoryevents.CreateMemoryResult](hub.Send(event), topic)
		return err
	case memoryevents.TopicMemoryCommandUpdate:
		event := magicevent.NewEventWithContext(topic, sourceModule, memoryevents.CommandDestination, magicevent.NewHeader(), ctx, memoryevents.UpdateMemoryCommand(memoryevents.CreateMemoryCommandFromModel(item)))
		ownerevent.BindLane(event, memoryevents.Contracts(), topic, "memory", string(item.ID), item.WorkspaceID, item.RunID, "")
		_, err := ownerevent.Memory[memoryevents.UpdateMemoryResult](hub.Send(event), topic)
		return err
	default:
		return common.ErrInvalidArgument
	}
}

func CreateMemoryItem(ctx context.Context, commandHub magicevent.Hub, item *memorymodel.MemoryItem) (*memorymodel.MemoryItem, error) {
	if err := PublishMemoryItem(ctx, commandHub, memoryevents.TopicMemoryCommandCreate, item); err != nil {
		return nil, err
	}
	readCtx := common.ContextWithRuntimeWorkspaceID(ctx, item.WorkspaceID)
	created, err := ReadMemoryItem(readCtx, commandHub, string(item.ID))
	if err != nil {
		return nil, err
	}
	return created, nil
}

func UpdateMemoryItem(ctx context.Context, commandHub magicevent.Hub, item *memorymodel.MemoryItem) (*memorymodel.MemoryItem, error) {
	if err := PublishMemoryItem(ctx, commandHub, memoryevents.TopicMemoryCommandUpdate, item); err != nil {
		return nil, err
	}
	readCtx := common.ContextWithRuntimeWorkspaceID(ctx, item.WorkspaceID)
	updated, err := ReadMemoryItem(readCtx, commandHub, string(item.ID))
	if err != nil {
		return nil, err
	}
	return updated, nil
}

func DeleteMemoryItem(ctx context.Context, hub magicevent.Hub, memoryID string) error {
	workspaceID := common.RuntimeWorkspaceIDFromContext(ctx)
	if hub == nil {
		return common.ErrInvalidArgument
	}
	commandCtx := common.ContextWithRuntimeWorkspaceID(ctx, workspaceID)
	event := magicevent.NewEventWithContext(memoryevents.TopicMemoryCommandDelete, sourceModule, memoryevents.CommandDestination, magicevent.NewHeader(), commandCtx, memoryevents.DeleteMemoryCommand{WorkspaceID: workspaceID, MemoryID: common.MemoryID(memoryID)})
	ownerevent.BindLane(event, memoryevents.Contracts(), memoryevents.TopicMemoryCommandDelete, "memory", memoryID, workspaceID, "", "")
	_, err := ownerevent.Memory[memoryevents.DeleteMemoryResult](hub.Send(event), memoryevents.TopicMemoryCommandDelete)
	return err
}
