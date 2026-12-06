package catalog

import (
	"context"
	"sort"
	"time"

	catalogevents "github.com/muidea/workorch/internal/modules/blocks/catalog/pkg/events"
	catalogmodel "github.com/muidea/workorch/internal/modules/blocks/catalog/pkg/models"
	"github.com/muidea/workorch/internal/pkg/common"
)

func (m *Biz) observeRegistryCatalog(ctx context.Context, command catalogevents.ObserveRegistryCatalogCommand) (catalogevents.ObserveRegistryCatalogResult, error) {
	if ctx == nil || command.Validate() != nil {
		return catalogevents.ObserveRegistryCatalogResult{}, common.ErrInvalidArgument
	}
	if err := ctx.Err(); err != nil {
		return catalogevents.ObserveRegistryCatalogResult{}, err
	}
	if _, err := common.BindRuntimeWorkspaceContext(ctx, command.WorkspaceID); err != nil {
		return catalogevents.ObserveRegistryCatalogResult{}, err
	}
	// Existing memory/file List implementations take one repository read lock
	// and detach the full map. Never stitch pages from separate observations.
	items, err := m.skillSvc.skills.List(ctx)
	if err != nil {
		return catalogevents.ObserveRegistryCatalogResult{}, err
	}
	if len(items) > catalogevents.RegistryCatalogMaxItems {
		return catalogevents.ObserveRegistryCatalogResult{}, common.ErrConflict
	}
	// Validate before normalization/clone and reject all malformed/duplicate
	// rows, including those that the eventual selection would not use.
	materialBytes := 0
	for _, item := range items {
		if err := ctx.Err(); err != nil {
			return catalogevents.ObserveRegistryCatalogResult{}, err
		}
		if catalogmodel.ValidateRegistrySnapshotSkill(item) != nil {
			return catalogevents.ObserveRegistryCatalogResult{}, common.ErrConflict
		}
		materialBytes += item.Content().ByteSize()
		if materialBytes > catalogevents.RegistryCatalogMaxBytes {
			return catalogevents.ObserveRegistryCatalogResult{}, common.ErrConflict
		}
	}
	items = catalogmodel.CloneSkills(items)
	if items == nil {
		items = []*catalogmodel.Skill{}
	}
	sort.Slice(items, func(i, j int) bool { return items[i].ID < items[j].ID })
	hash, err := catalogevents.RegistryCatalogHash(items)
	if err != nil {
		return catalogevents.ObserveRegistryCatalogResult{}, err
	}
	value := catalogevents.ObserveRegistryCatalogResult{Version: catalogevents.RegistryCatalogVersion, WorkspaceID: command.WorkspaceID, OwnerEpoch: m.skillPreparationEpoch, ObservedAt: time.Now().UTC(), Skills: items, CatalogHash: hash}
	if err := value.ValidateFor(command); err != nil {
		return catalogevents.ObserveRegistryCatalogResult{}, err
	}
	if err := ctx.Err(); err != nil {
		return catalogevents.ObserveRegistryCatalogResult{}, err
	}
	return value, nil
}
