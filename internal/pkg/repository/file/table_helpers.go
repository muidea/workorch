package file

import (
	"context"
	"sort"

	"github.com/muidea/workorch/internal/pkg/common"
)

func dirTableGetPtr[ID ~string, DomainT any, WireT any](table *FileDirTable[ID, DomainT, WireT], id ID) (*DomainT, error) {
	item, ok, err := table.Get(id)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, common.ErrNotFound
	}
	return &item, nil
}

func dirTableListPtrs[ID ~string, DomainT any, WireT any](
	table *FileDirTable[ID, DomainT, WireT],
	filter func(DomainT) bool,
	nilWhenEmpty bool,
) ([]*DomainT, error) {
	items, err := table.List(filter)
	if err != nil {
		return nil, err
	}
	if len(items) == 0 && nilWhenEmpty {
		return nil, nil
	}
	ret := make([]*DomainT, 0, len(items))
	for i := range items {
		item := items[i]
		ret = append(ret, &item)
	}
	return ret, nil
}

func scopedFileMapCreate[T any](
	ctx context.Context,
	table *FileMapTable[string, T, T],
	item *T,
	itemID func(T) string,
	itemWorkspaceID func(T) common.WorkspaceID,
	clone func(*T) *T,
) error {
	if item == nil || itemID(*item) == "" || itemWorkspaceID(*item) == "" {
		return common.ErrInvalidArgument
	}
	workspaceID := itemWorkspaceID(*item)
	if err := validateRuntimeWorkspaceScope(ctx, workspaceID); err != nil {
		return err
	}
	return table.Mutate(func(items map[string]T) error {
		lookupCtx := common.ContextWithRuntimeWorkspaceID(context.Background(), workspaceID)
		if _, err := findWorkspaceScopedMapKey(lookupCtx, items, itemID(*item), itemID, itemWorkspaceID); err == nil || err == common.ErrConflict {
			return common.ErrConflict
		} else if err != common.ErrNotFound {
			return err
		}
		key := workspaceScopedMapKey(workspaceID, itemID(*item))
		if _, ok := items[key]; ok {
			return common.ErrConflict
		}
		items[key] = *clone(item)
		return nil
	})
}

func scopedFileMapGet[T any](
	ctx context.Context,
	table *FileMapTable[string, T, T],
	id string,
	itemID func(T) string,
	itemWorkspaceID func(T) common.WorkspaceID,
	clone func(*T) *T,
) (*T, error) {
	if err := table.validate(); err != nil {
		return nil, err
	}
	table.mu.RLock()
	defer table.mu.RUnlock()
	items, err := loadMap[string, T](table.path)
	if err != nil {
		return nil, err
	}
	key, err := findWorkspaceScopedMapKey(ctx, items, id, itemID, itemWorkspaceID)
	if err != nil {
		return nil, err
	}
	item := items[key]
	return clone(&item), nil
}

func scopedFileMapListByWorkspace[T any](
	ctx context.Context,
	table *FileMapTable[string, T, T],
	workspaceID common.WorkspaceID,
	itemID func(T) string,
	itemWorkspaceID func(T) common.WorkspaceID,
	clone func(*T) *T,
) ([]*T, error) {
	if err := validateRuntimeWorkspaceScope(ctx, workspaceID); err != nil {
		return nil, err
	}
	if err := table.validate(); err != nil {
		return nil, err
	}
	table.mu.RLock()
	defer table.mu.RUnlock()
	items, err := loadMap[string, T](table.path)
	if err != nil {
		return nil, err
	}
	ret := make([]*T, 0, len(items))
	for _, item := range items {
		if itemWorkspaceID(item) != workspaceID {
			continue
		}
		v := item
		ret = append(ret, clone(&v))
	}
	sort.Slice(ret, func(i, j int) bool {
		return itemID(*ret[i]) < itemID(*ret[j])
	})
	if len(ret) == 0 {
		return nil, nil
	}
	return ret, nil
}

func scopedFileMapUpdate[T any](
	ctx context.Context,
	table *FileMapTable[string, T, T],
	item *T,
	itemID func(T) string,
	itemWorkspaceID func(T) common.WorkspaceID,
	setWorkspaceID func(*T, common.WorkspaceID),
	clone func(*T) *T,
) error {
	if item == nil || itemID(*item) == "" {
		return common.ErrInvalidArgument
	}
	if err := validateRuntimeWorkspaceScope(ctx, itemWorkspaceID(*item)); err != nil {
		return err
	}
	return table.Mutate(func(items map[string]T) error {
		lookupCtx := ctx
		if ws := itemWorkspaceID(*item); ws != "" {
			lookupCtx = common.ContextWithRuntimeWorkspaceID(context.Background(), ws)
		}
		key, err := findWorkspaceScopedMapKey(lookupCtx, items, itemID(*item), itemID, itemWorkspaceID)
		if err != nil {
			return err
		}
		current := items[key]
		next := clone(item)
		if itemWorkspaceID(*next) == "" && setWorkspaceID != nil {
			setWorkspaceID(next, itemWorkspaceID(current))
		}
		if ws := itemWorkspaceID(current); ws != "" && itemWorkspaceID(*next) != ws {
			return common.ErrConflict
		}
		items[key] = *next
		return nil
	})
}

func scopedFileMapDelete[T any](
	ctx context.Context,
	table *FileMapTable[string, T, T],
	id string,
	itemID func(T) string,
	itemWorkspaceID func(T) common.WorkspaceID,
) error {
	return table.Mutate(func(items map[string]T) error {
		key, err := findWorkspaceScopedMapKey(ctx, items, id, itemID, itemWorkspaceID)
		if err != nil {
			return err
		}
		delete(items, key)
		return nil
	})
}
