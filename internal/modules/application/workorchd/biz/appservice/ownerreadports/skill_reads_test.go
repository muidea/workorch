package ownerreadports

import (
	"context"
	"errors"
	"testing"

	magicevent "github.com/muidea/magicCommon/event"
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/workorchdeps"
	"github.com/muidea/workorch/internal/pkg/workorchprojectioncontract"
)

type stubCatalogSkillReadView struct {
	workorchprojectioncontract.CatalogReadView
	skills []workorchprojectioncontract.SkillRecord
	err    error
}

func (s stubCatalogSkillReadView) ListSkills(context.Context) ([]workorchprojectioncontract.SkillRecord, error) {
	if s.err != nil {
		return nil, s.err
	}
	return s.skills, nil
}

func TestListSkillsByOwnerCommandReturnsCatalogReadViewModels(t *testing.T) {
	hub := magicevent.NewHub(8)
	t.Cleanup(func() {
		workorchdeps.UnregisterCatalogReadView(hub)
		hub.Terminate(context.Background())
	})
	workorchdeps.RegisterCatalogReadView(hub, stubCatalogSkillReadView{
		skills: []workorchprojectioncontract.SkillRecord{
			{ID: "skill-a", Name: "A", TriggerRules: []string{"rule-a"}},
			{ID: "skill-b", Name: "B"},
			{ID: "skill-c", Name: "C"},
		},
	})

	items, err := ListSkillsByOwnerCommand(context.Background(), hub)
	if err != nil {
		t.Fatalf("list Skills: %v", err)
	}
	if len(items) != 3 || items[0].ID != "skill-a" || items[1].ID != "skill-b" || items[2].ID != "skill-c" {
		t.Fatalf("items = %+v", items)
	}
	items[0].TriggerRules[0] = "mutated"
	again, err := ListSkillsByOwnerCommand(context.Background(), hub)
	if err != nil || again[0].TriggerRules[0] != "rule-a" {
		t.Fatalf("detached clone broken: again=%+v err=%v", again, err)
	}
}

func TestListSkillsByOwnerCommandFailsClosedWithoutCatalogReadViewOrOnOwnerError(t *testing.T) {
	hub := magicevent.NewHub(4)
	t.Cleanup(func() { hub.Terminate(context.Background()) })
	if _, err := ListSkillsByOwnerCommand(context.Background(), hub); !errors.Is(err, common.ErrNotFound) {
		t.Fatalf("missing view error = %v, want ErrNotFound", err)
	}
	workorchdeps.RegisterCatalogReadView(hub, stubCatalogSkillReadView{err: common.ErrConflict})
	t.Cleanup(func() { workorchdeps.UnregisterCatalogReadView(hub) })
	if _, err := ListSkillsByOwnerCommand(context.Background(), hub); !errors.Is(err, common.ErrConflict) {
		t.Fatalf("owner error = %v, want conflict", err)
	}
}
