package memory

import (
	"context"
	"sort"

	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/repository"
)

func newDirectMemTable[ID ~string, T any](extractID func(*T) ID, clone func(*T) *T) *repository.MemTable[ID, *T] {
	return repository.NewMemTable(
		func(item *T) ID {
			if item == nil {
				var zero ID
				return zero
			}
			return extractID(item)
		},
		clone,
	)
}

func newScopedMemTable[T any](clone func(*T) *T) *repository.MemTable[string, *T] {
	return repository.NewMemTable(
		func(item *T) string {
			if item == nil {
				return ""
			}
			return "scoped"
		},
		clone,
	)
}

func directMemGet[ID ~string, T any](table *repository.MemTable[ID, *T], id ID) (*T, error) {
	item, ok, err := table.Get(id)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, common.ErrNotFound
	}
	return item, nil
}

func scopedMemCreate[T any](table *repository.MemTable[string, *T], key string, item *T, clone func(*T) *T) error {
	return table.Mutate(func(items map[string]*T) error {
		if _, ok := items[key]; ok {
			return common.ErrConflict
		}
		items[key] = clone(item)
		return nil
	})
}

func scopedMemGet[T any](ctx context.Context, table *repository.MemTable[string, *T], id string, itemID func(*T) string, clone func(*T) *T) (*T, error) {
	var ret *T
	err := table.Read(func(items map[string]*T) error {
		key, findErr := findScopedMemoryKey(ctx, items, id, itemID)
		if findErr != nil {
			return findErr
		}
		ret = clone(items[key])
		return nil
	})
	if err != nil {
		return nil, err
	}
	return ret, nil
}

func scopedMemDelete[T any](ctx context.Context, table *repository.MemTable[string, *T], id string, itemID func(*T) string) error {
	return table.Mutate(func(items map[string]*T) error {
		key, err := findScopedMemoryKey(ctx, items, id, itemID)
		if err != nil {
			return err
		}
		delete(items, key)
		return nil
	})
}

func scopedMemUpdate[T any](
	ctx context.Context,
	table *repository.MemTable[string, *T],
	id string,
	workspaceID common.WorkspaceID,
	setWorkspaceID func(*T, common.WorkspaceID),
	item *T,
	itemID func(*T) string,
	itemWorkspaceID func(*T) common.WorkspaceID,
	clone func(*T) *T,
) error {
	return table.Mutate(func(items map[string]*T) error {
		key := workspaceScopedKey(workspaceID, id)
		if workspaceID == "" {
			found, err := findScopedMemoryKey(ctx, items, id, itemID)
			if err != nil {
				return err
			}
			key = found
			if setWorkspaceID != nil {
				setWorkspaceID(item, itemWorkspaceID(items[key]))
			}
		}
		if _, ok := items[key]; !ok {
			return common.ErrNotFound
		}
		items[key] = clone(item)
		return nil
	})
}

func scopedMemListByWorkspace[T any](
	table *repository.MemTable[string, *T],
	workspaceID common.WorkspaceID,
	itemID func(*T) string,
	itemWorkspaceID func(*T) common.WorkspaceID,
	clone func(*T) *T,
) ([]*T, error) {
	var ret []*T
	if err := table.Read(func(items map[string]*T) error {
		for _, item := range items {
			if itemWorkspaceID(item) != workspaceID {
				continue
			}
			ret = append(ret, clone(item))
		}
		return nil
	}); err != nil {
		return nil, err
	}
	sort.Slice(ret, func(i, j int) bool {
		return itemID(ret[i]) < itemID(ret[j])
	})
	if len(ret) == 0 {
		return nil, nil
	}
	return ret, nil
}

func scopedMemListByMatch[T any](
	ctx context.Context,
	table *repository.MemTable[string, *T],
	match func(*T) bool,
	itemID func(*T) string,
	itemWorkspaceID func(key string, item *T) common.WorkspaceID,
	clone func(*T) *T,
) ([]*T, error) {
	workspaceID := common.RuntimeWorkspaceIDFromContext(ctx)
	var ret []*T
	err := table.Read(func(items map[string]*T) error {
		matchedWorkspaces := map[common.WorkspaceID]struct{}{}
		for key, item := range items {
			if !match(item) {
				continue
			}
			currentWorkspaceID := itemWorkspaceID(key, item)
			if workspaceID != "" && currentWorkspaceID != "" && currentWorkspaceID != workspaceID {
				continue
			}
			matchedWorkspaces[currentWorkspaceID] = struct{}{}
			ret = append(ret, clone(item))
		}
		if workspaceID == "" && len(matchedWorkspaces) > 1 {
			return common.ErrConflict
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Slice(ret, func(i, j int) bool {
		return itemID(ret[i]) < itemID(ret[j])
	})
	if len(ret) == 0 {
		return nil, nil
	}
	return ret, nil
}

func scopedMemListSortedByKey[T any](
	table *repository.MemTable[string, *T],
	include func(key string, item *T) (common.WorkspaceID, bool),
	checkConflict bool,
	expectedWorkspaceID common.WorkspaceID,
	clone func(*T) *T,
) ([]*T, error) {
	var ret []*T
	err := table.Read(func(items map[string]*T) error {
		ids := make([]string, 0, len(items))
		matchedWorkspaces := map[common.WorkspaceID]struct{}{}
		for key, item := range items {
			if include != nil {
				ws, ok := include(key, item)
				if !ok {
					continue
				}
				matchedWorkspaces[ws] = struct{}{}
			}
			ids = append(ids, key)
		}
		if checkConflict && expectedWorkspaceID == "" && len(matchedWorkspaces) > 1 {
			return common.ErrConflict
		}
		sort.Strings(ids)
		ret = make([]*T, 0, len(ids))
		for _, key := range ids {
			ret = append(ret, clone(items[key]))
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return ret, nil
}
