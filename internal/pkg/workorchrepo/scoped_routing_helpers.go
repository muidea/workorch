package workorchrepo

import (
	"context"
	"sync"

	"github.com/muidea/workorch/internal/pkg/common"
)

func cachedScopedRepo[R any](mu *sync.Mutex, cache map[string]R, path string, ctor func(string) R) R {
	mu.Lock()
	defer mu.Unlock()
	repo, ok := cache[path]
	if !ok {
		repo = ctor(path)
		cache[path] = repo
	}
	return repo
}

func collectFromRoots[T any](roots []string, listAtRoot func(string) ([]T, error), sortFn func([]T)) ([]T, error) {
	ret := []T{}
	for _, root := range roots {
		items, err := listAtRoot(root)
		if err != nil {
			return nil, err
		}
		ret = append(ret, items...)
	}
	if sortFn != nil {
		sortFn(ret)
	}
	return ret, nil
}

func runScopedListByRun[T any](
	ctx context.Context,
	store *workspaceScopedFileStore,
	runID common.RunID,
	listAtRoot func(string) ([]T, error),
	sortFn func([]T),
) ([]T, error) {
	roots, err := store.runRootsByRunID(ctx, runID)
	if err != nil {
		if err == common.ErrNotFound {
			return nil, nil
		}
		return nil, err
	}
	ret, err := collectFromRoots(roots, listAtRoot, sortFn)
	if err != nil {
		return nil, err
	}
	return nilIfEmpty(ret), nil
}

func runScopedListByStep[T any](
	ctx context.Context,
	store *workspaceScopedFileStore,
	stepID common.StepID,
	listAtRoot func(string) ([]T, error),
	sortFn func([]T),
) ([]T, error) {
	if runID := runIDFromStepID(stepID); runID != "" {
		if root, ok := store.runRootByID(ctx, runID); ok {
			items, err := listAtRoot(root)
			if err != nil {
				return nil, err
			}
			if sortFn != nil {
				sortFn(items)
			}
			return nilIfEmpty(items), nil
		}
	}
	ret, err := collectFromRoots(store.allRunRoots(), listAtRoot, sortFn)
	if err != nil {
		return nil, err
	}
	return nilIfEmpty(ret), nil
}

func scopedUpdate[ID ~string, T any](
	ctx context.Context,
	item *T,
	getID func(*T) ID,
	hasFastPath func(*T) bool,
	getFn func(context.Context, ID) (*T, error),
	copyScope func(dst, src *T),
	updateAt func(context.Context, *T) error,
) error {
	if item == nil || getID(item) == "" {
		return common.ErrInvalidArgument
	}
	if hasFastPath(item) {
		err := updateAt(ctx, item)
		if err == nil || err != common.ErrNotFound {
			return err
		}
	}
	current, err := getFn(ctx, getID(item))
	if err != nil {
		return err
	}
	copyScope(item, current)
	return updateAt(ctx, item)
}

func scopedDelete[ID ~string, T any](
	ctx context.Context,
	id ID,
	getFn func(context.Context, ID) (*T, error),
	deleteAt func(context.Context, *T, ID) error,
) error {
	if id == "" {
		return common.ErrInvalidArgument
	}
	current, err := getFn(ctx, id)
	if err != nil {
		return err
	}
	return deleteAt(ctx, current, id)
}
