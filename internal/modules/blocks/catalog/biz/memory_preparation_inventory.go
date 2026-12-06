package catalog

import (
	"context"
	"slices"
	"sort"
	"time"

	catalogevents "github.com/muidea/workorch/internal/modules/blocks/catalog/pkg/events"
	catalogmodel "github.com/muidea/workorch/internal/modules/blocks/catalog/pkg/models"
	"github.com/muidea/workorch/internal/pkg/common"
)

// Called under the existing Workspace mutation lock and active-deletion fence.
// A single repository read, never paginated or filtered into a false empty set.
func (m *Biz) observePreparationInventory(ctx context.Context, c catalogevents.ObservePreparationInventoryCommand) (catalogevents.ObservePreparationInventoryResult, error) {
	if c.Validate() != nil {
		return catalogevents.ObservePreparationInventoryResult{}, common.ErrInvalidArgument
	}
	if err := ctx.Err(); err != nil {
		return catalogevents.ObservePreparationInventoryResult{}, err
	}
	if _, err := common.BindRuntimeWorkspaceContext(ctx, c.WorkspaceID); err != nil {
		return catalogevents.ObservePreparationInventoryResult{}, err
	}
	items, err := m.memorySvc.items.ListByWorkspaceID(ctx, c.WorkspaceID)
	if err != nil {
		return catalogevents.ObservePreparationInventoryResult{}, err
	}
	if len(items) > catalogmodel.PreparationInventoryMaxItems {
		return catalogevents.ObservePreparationInventoryResult{}, common.ErrConflict
	}
	// Reject invalid scope/nil before sorting. Never silently drop corrupt rows.
	for _, item := range items {
		if item == nil || item.WorkspaceID != c.WorkspaceID {
			return catalogevents.ObservePreparationInventoryResult{}, common.ErrConflict
		}
	}
	v := catalogmodel.PreparationInventory{Version: catalogmodel.PreparationInventoryVersion, WorkspaceID: c.WorkspaceID, OwnerEpoch: m.memoryPreparationEpoch, ObservedAt: time.Now().UTC(), Items: slices.Clone(items)}
	if v.Items == nil {
		v.Items = []*catalogmodel.MemoryItem{}
	}
	sort.Slice(v.Items, func(i, j int) bool { return v.Items[i].ID < v.Items[j].ID })
	if err := v.ValidateFor(c.WorkspaceID); err != nil {
		return catalogevents.ObservePreparationInventoryResult{}, err
	}
	if err := ctx.Err(); err != nil {
		return catalogevents.ObservePreparationInventoryResult{}, err
	}
	return catalogevents.ObservePreparationInventoryResult{Inventory: v.Clone()}, nil
}
