package contextregistryports

import (
	"context"
	"fmt"
	"strings"
	"testing"

	magicevent "github.com/muidea/magicCommon/event"
	soulmodel "github.com/muidea/workorch/internal/modules/blocks/catalog/pkg/models"
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/workorchdefinitioncontract"
	"github.com/muidea/workorch/internal/pkg/workorchdeps"
	"github.com/muidea/workorch/internal/pkg/workorchprojectioncontract"
)

var soulManagementBenchmarkSink []workorchdefinitioncontract.Soul

type stubSoulListReadView struct {
	workorchprojectioncontract.CatalogReadView
	items []workorchprojectioncontract.SoulRecord
	calls *int
}

func (s stubSoulListReadView) ListSouls(context.Context) ([]workorchprojectioncontract.SoulRecord, error) {
	if s.calls != nil {
		*s.calls++
	}
	ret := make([]workorchprojectioncontract.SoulRecord, len(s.items))
	for i := range s.items {
		ret[i] = s.items[i].Clone()
	}
	return ret, nil
}

func TestListSoulsCollectsAllRecordsFromCatalogReadView(t *testing.T) {
	hub, calls := pagedSoulBenchmarkHub(t, 250)
	items, err := ListSouls(context.Background(), hub)
	if err != nil || len(items) != 250 || *calls != 1 {
		t.Fatalf("items=%d calls=%d err=%v", len(items), *calls, err)
	}
	if items[0].ID != "soul-0000" || items[len(items)-1].ID != "soul-0249" {
		t.Fatalf("Soul ordering first=%q last=%q", items[0].ID, items[len(items)-1].ID)
	}
}

func BenchmarkListSoulsMultiPageManagementView(b *testing.B) {
	hub, _ := pagedSoulBenchmarkHub(b, 450)
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		var err error
		soulManagementBenchmarkSink, err = ListSouls(context.Background(), hub)
		if err != nil || len(soulManagementBenchmarkSink) != 450 {
			b.Fatalf("souls=%d err=%v", len(soulManagementBenchmarkSink), err)
		}
	}
}

type soulBenchmarkTB interface {
	Helper()
	Cleanup(func())
}

func pagedSoulBenchmarkHub(tb soulBenchmarkTB, count int) (magicevent.Hub, *int) {
	tb.Helper()
	ctx := context.Background()
	hub := magicevent.NewHub(16)
	tb.Cleanup(func() {
		workorchdeps.UnregisterCatalogReadView(hub)
		hub.Terminate(ctx)
	})
	items := make([]workorchprojectioncontract.SoulRecord, count)
	for idx := range items {
		item := &soulmodel.Soul{
			ID: common.SoulID(fmt.Sprintf("soul-%04d", idx)), Revision: 1, SourceProvenance: soulmodel.SoulSourceUserManaged,
			Name: fmt.Sprintf("Soul %04d", idx), SoulMD: "# Soul\n",
			AllowedSkillRefs: []string{fmt.Sprintf("skill-%04d", idx)},
		}
		if idx == 0 {
			item.SoulMD = strings.Repeat("s", 64*1024)
		}
		items[idx] = workorchprojectioncontract.SoulRecord{
			ID:               item.ID,
			Revision:         item.Revision,
			ContentHash:      soulmodel.StableSoulContentHash(item),
			SourceProvenance: item.SourceProvenance,
			Name:             item.Name,
			SoulMD:           item.SoulMD,
			AllowedSkillRefs: item.AllowedSkillRefs,
		}
	}
	calls := 0
	workorchdeps.RegisterCatalogReadView(hub, stubSoulListReadView{items: items, calls: &calls})
	return hub, &calls
}
