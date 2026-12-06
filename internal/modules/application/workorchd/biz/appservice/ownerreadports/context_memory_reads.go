package ownerreadports

import (
	"context"

	magicevent "github.com/muidea/magicCommon/event"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/ownerevent"
	memoryevents "github.com/muidea/workorch/internal/modules/blocks/catalog/pkg/events"
	memorymodel "github.com/muidea/workorch/internal/modules/blocks/catalog/pkg/models"
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/workorchdeps"
	"github.com/muidea/workorch/internal/pkg/workorchprojectioncontract"
)

func ReadMemoryItemByOwnerCommand(ctx context.Context, hub magicevent.Hub, id common.MemoryID) (*memorymodel.MemoryItem, error) {
	if hub == nil || id == "" {
		return nil, common.ErrInvalidArgument
	}
	workspaceID := workspaceScopeFromContext(ctx)
	commandCtx := common.ContextWithRuntimeWorkspaceID(ctx, workspaceID)
	views, err := workorchdeps.ResolveDisplayReadViews(hub, workorchdeps.ConsumerWorkorchD)
	if err != nil {
		return nil, err
	}
	if views.Catalog == nil {
		return nil, common.ErrNotFound
	}
	item, err := views.Catalog.GetMemory(commandCtx, workspaceID, id)
	if err != nil {
		return nil, err
	}
	return memoryItemModelFromRecord(item), nil
}

func ListMemoryItemsByWorkspaceOwnerCommand(ctx context.Context, hub magicevent.Hub, workspaceID common.WorkspaceID) ([]*memorymodel.MemoryItem, error) {
	if hub == nil || workspaceID == "" {
		return nil, common.ErrInvalidArgument
	}
	if views, err := workorchdeps.ResolveDisplayReadViews(hub, workorchdeps.ConsumerWorkorchD); err == nil && views.Catalog != nil {
		items, readErr := views.Catalog.ListMemoriesByWorkspace(ctx, workspaceID)
		if readErr != nil {
			return nil, readErr
		}
		return memoryItemModelsFromRecords(items), nil
	}
	response, err := ListMemoryItemsPageByWorkspaceOwnerCommand(ctx, hub, workspaceID, "")
	if err != nil {
		return nil, err
	}
	return response.Items, nil
}

func ListMemoryItemsPageByWorkspaceOwnerCommand(ctx context.Context, hub magicevent.Hub, workspaceID common.WorkspaceID, cursorAfterID common.MemoryID) (memoryevents.ListMemoryByWorkspaceResult, error) {
	if hub == nil || workspaceID == "" {
		return memoryevents.ListMemoryByWorkspaceResult{}, common.ErrInvalidArgument
	}
	if views, err := workorchdeps.ResolveDisplayReadViews(hub, workorchdeps.ConsumerWorkorchD); err == nil && views.Catalog != nil {
		page, readErr := views.Catalog.ListMemoriesPageByWorkspace(ctx, workspaceID, cursorAfterID, 200)
		if readErr != nil {
			return memoryevents.ListMemoryByWorkspaceResult{}, readErr
		}
		return memoryevents.ListMemoryByWorkspaceResult{
			Items:      memoryItemModelsFromRecords(page.Items),
			NextCursor: page.NextCursor,
		}, nil
	}
	event := magicevent.NewEventWithContext(memoryevents.TopicMemoryCommandListByWorkspace, sourceModule, memoryevents.CommandDestination, magicevent.NewHeader(), ctx, memoryevents.ListMemoryByWorkspaceCommand{WorkspaceID: workspaceID, CursorAfterID: cursorAfterID, Limit: 200})
	ownerevent.BindLane(event, memoryevents.Contracts(), memoryevents.TopicMemoryCommandListByWorkspace, "workspace", string(workspaceID), workspaceID, "", "")
	response, err := ownerevent.Memory[memoryevents.ListMemoryByWorkspaceResult](hub.Send(event), memoryevents.TopicMemoryCommandListByWorkspace)
	if err != nil {
		return memoryevents.ListMemoryByWorkspaceResult{}, err
	}
	return response.Clone(), nil
}

func SearchMemoryByOwnerCommand(ctx context.Context, hub magicevent.Hub, query workorchprojectioncontract.MemorySearchQuery) ([]*memorymodel.MemoryItem, error) {
	if hub == nil {
		return nil, common.ErrInvalidArgument
	}
	views, err := workorchdeps.ResolveDisplayReadViews(hub, workorchdeps.ConsumerWorkorchD)
	if err != nil {
		return nil, err
	}
	if views.Catalog == nil {
		return nil, common.ErrNotFound
	}
	items, err := views.Catalog.SearchMemories(ctx, query)
	if err != nil {
		return nil, err
	}
	return memoryItemModelsFromRecords(items), nil
}

func memoryItemModelFromRecord(item workorchprojectioncontract.MemoryItemRecord) *memorymodel.MemoryItem {
	cloned := item.Clone()
	return &memorymodel.MemoryItem{
		ID:                  cloned.ID,
		WorkspaceID:         cloned.WorkspaceID,
		RunID:               cloned.RunID,
		SourceType:          cloned.SourceType,
		SourceRef:           cloned.SourceRef,
		MemoryType:          cloned.MemoryType,
		Content:             cloned.Content,
		Summary:             cloned.Summary,
		Tags:                cloned.Tags,
		Importance:          cloned.Importance,
		Confidence:          cloned.Confidence,
		Visibility:          cloned.Visibility,
		EmbeddingProviderID: cloned.EmbeddingProviderID,
		EmbeddingModel:      cloned.EmbeddingModel,
		EmbeddingText:       cloned.EmbeddingText,
		Vector:              cloned.Vector,
		VectorScore:         cloned.VectorScore,
	}
}

func memoryItemModelsFromRecords(items []workorchprojectioncontract.MemoryItemRecord) []*memorymodel.MemoryItem {
	ret := make([]*memorymodel.MemoryItem, 0, len(items))
	for _, item := range items {
		ret = append(ret, memoryItemModelFromRecord(item))
	}
	return ret
}
