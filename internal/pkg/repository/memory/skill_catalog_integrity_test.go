package memory

import (
	"context"
	"errors"
	"testing"

	skillmodel "github.com/muidea/workorch/internal/modules/blocks/catalog/pkg/models"
	"github.com/muidea/workorch/internal/pkg/common"
)

func TestSkillListRejectsNilAndKeyIdentityMismatchWithoutPartialRows(t *testing.T) {
	for _, item := range []*skillmodel.Skill{nil, {ID: "different-record-id"}} {
		repo := NewSkillRepository()
		if err := repo.table.Mutate(func(items map[common.SkillID]*skillmodel.Skill) error {
			items["a-valid"] = &skillmodel.Skill{ID: "a-valid"}
			items["z-storage-key"] = item
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		items, err := repo.List(context.Background())
		if !errors.Is(err, common.ErrConflict) || items != nil {
			t.Fatal("corrupt map became complete or partial catalog")
		}
		if err := repo.table.Mutate(func(state map[common.SkillID]*skillmodel.Skill) error {
			if state["z-storage-key"] != item || len(state) != 2 {
				t.Fatal("read rewrote owner state")
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
}
