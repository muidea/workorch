package file

import (
	"context"
	"sort"
	"strings"

	governancemodel "github.com/muidea/workorch/internal/modules/kernel/governance/pkg/models"
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/repository"
	"github.com/muidea/workorch/internal/pkg/workorchprojectioncontract"
)

type AutoGovernanceTraceRepository struct {
	table *FileMapTable[common.AutoGovernanceTraceID, governancemodel.AutoGovernanceTrace, governancemodel.AutoGovernanceTrace]
}

func NewAutoGovernanceTraceRepository(path string) *AutoGovernanceTraceRepository {
	return &AutoGovernanceTraceRepository{
		table: NewFileMapTable(path, repository.IdentityEntityCodec(
			func(item governancemodel.AutoGovernanceTrace) common.AutoGovernanceTraceID { return item.ID },
			func(item governancemodel.AutoGovernanceTrace) governancemodel.AutoGovernanceTrace {
				return *repository.CloneAutoGovernanceTrace(&item)
			},
			0o644,
		)),
	}
}

func (r *AutoGovernanceTraceRepository) Create(_ context.Context, item *governancemodel.AutoGovernanceTrace) error {
	if item == nil || item.ID == "" || item.WorkspaceID == "" || item.RunID == "" || strings.TrimSpace(item.ItemType) == "" || strings.TrimSpace(item.ItemID) == "" {
		return common.ErrInvalidArgument
	}
	return r.table.Create(*item)
}

func (r *AutoGovernanceTraceRepository) Upsert(_ context.Context, item *governancemodel.AutoGovernanceTrace) error {
	if item == nil || item.ID == "" || item.WorkspaceID == "" || item.RunID == "" || strings.TrimSpace(item.ItemType) == "" || strings.TrimSpace(item.ItemID) == "" {
		return common.ErrInvalidArgument
	}
	return r.table.Mutate(func(items map[common.AutoGovernanceTraceID]governancemodel.AutoGovernanceTrace) error {
		if existing, ok := items[item.ID]; ok && !sameAutoGovernanceTraceIdentity(&existing, item) {
			return common.ErrConflict
		}
		items[item.ID] = *repository.CloneAutoGovernanceTrace(item)
		return nil
	})
}

func sameAutoGovernanceTraceIdentity(left *governancemodel.AutoGovernanceTrace, right *governancemodel.AutoGovernanceTrace) bool {
	return left != nil && right != nil &&
		left.ID == right.ID &&
		left.WorkspaceID == right.WorkspaceID &&
		left.RunID == right.RunID &&
		left.StepID == right.StepID &&
		strings.EqualFold(strings.TrimSpace(left.ItemType), strings.TrimSpace(right.ItemType)) &&
		strings.TrimSpace(left.ItemID) == strings.TrimSpace(right.ItemID)
}

func (r *AutoGovernanceTraceRepository) Get(_ context.Context, id common.AutoGovernanceTraceID) (*governancemodel.AutoGovernanceTrace, error) {
	item, ok, err := r.table.Get(id)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, common.ErrNotFound
	}
	return &item, nil
}

func (r *AutoGovernanceTraceRepository) List(_ context.Context, query workorchprojectioncontract.AutoGovernanceTraceQuery) ([]*governancemodel.AutoGovernanceTrace, error) {
	items, err := r.table.List(func(item governancemodel.AutoGovernanceTrace) bool {
		return autoGovernanceTraceMatches(&item, query)
	})
	if err != nil {
		return nil, err
	}
	ret := make([]*governancemodel.AutoGovernanceTrace, 0, len(items))
	for i := range items {
		item := items[i]
		ret = append(ret, &item)
	}
	sortAutoGovernanceTraces(ret)
	if query.Limit > 0 && len(ret) > query.Limit {
		ret = ret[:query.Limit]
	}
	return ret, nil
}

func (r *AutoGovernanceTraceRepository) Delete(_ context.Context, id common.AutoGovernanceTraceID) error {
	return r.table.Delete(id)
}

func autoGovernanceTraceMatches(item *governancemodel.AutoGovernanceTrace, query workorchprojectioncontract.AutoGovernanceTraceQuery) bool {
	if item == nil {
		return false
	}
	if query.WorkspaceID != "" && item.WorkspaceID != query.WorkspaceID {
		return false
	}
	if query.RunID != "" && item.RunID != query.RunID {
		return false
	}
	if query.StepID != "" && item.StepID != query.StepID {
		return false
	}
	if query.ItemType != "" && !strings.EqualFold(item.ItemType, query.ItemType) {
		return false
	}
	if query.ItemID != "" && item.ItemID != query.ItemID {
		return false
	}
	if query.Status != "" && !strings.EqualFold(string(item.Status), query.Status) {
		return false
	}
	return true
}

func sortAutoGovernanceTraces(items []*governancemodel.AutoGovernanceTrace) {
	sort.SliceStable(items, func(i, j int) bool {
		left := items[i]
		right := items[j]
		if left == nil || right == nil {
			return left != nil
		}
		if left.OccurredAt != right.OccurredAt {
			return left.OccurredAt < right.OccurredAt
		}
		return left.ID < right.ID
	})
}
