package governance

import (
	"context"

	"github.com/muidea/workorch/internal/pkg/common"
)

type governanceCommandScope struct {
	WorkspaceID common.WorkspaceID
	RunID       common.RunID
	StepID      common.StepID
}

func (s governanceCommandScope) hasScope() bool {
	return s.WorkspaceID != "" || s.RunID != "" || s.StepID != ""
}

func (s governanceCommandScope) matches(workspaceID common.WorkspaceID, runID common.RunID, stepID common.StepID) bool {
	if s.WorkspaceID != "" && workspaceID != s.WorkspaceID {
		return false
	}
	if s.RunID != "" && runID != s.RunID {
		return false
	}
	if s.StepID != "" && stepID != s.StepID {
		return false
	}
	return true
}

func filterByGovernanceScope[T any](items []*T, scope governanceCommandScope, match func(*T, governanceCommandScope) bool) []*T {
	if len(items) == 0 || !scope.hasScope() {
		return items
	}
	ret := make([]*T, 0, len(items))
	for _, item := range items {
		if match(item, scope) {
			ret = append(ret, item)
		}
	}
	return ret
}

func resolveUniqueByID[ID ~string, T any](ctx context.Context, id ID, list func(context.Context) ([]*T, error), getID func(*T) ID) (*T, error) {
	if id == "" || list == nil || getID == nil {
		return nil, common.ErrInvalidArgument
	}
	items, err := list(ctx)
	if err != nil {
		return nil, err
	}
	var matches []*T
	for _, item := range items {
		if item == nil || getID(item) != id {
			continue
		}
		matches = append(matches, item)
	}
	switch {
	case len(matches) == 1:
		return matches[0], nil
	case len(matches) > 1:
		return nil, common.ErrConflict
	default:
		return nil, common.ErrNotFound
	}
}
