package workspace

import (
	"testing"

	magicevent "github.com/muidea/magicCommon/event"
	catalogbiz "github.com/muidea/workorch/internal/modules/blocks/catalog/biz"
	memoryrepo "github.com/muidea/workorch/internal/pkg/repository/memory"
)

func openTestCatalogOwner(t *testing.T, hub magicevent.Hub, configure ...func(*catalogbiz.Dependencies)) *catalogbiz.Biz {
	t.Helper()
	deps := catalogbiz.Dependencies{
		Souls:       memoryrepo.NewSoulRepository(),
		Skills:      memoryrepo.NewSkillRepository(),
		MCPRegistry: memoryrepo.NewMCPRegistryRepository(),
		MemoryOwner: memoryrepo.NewMemoryOwnerRepositorySet().OwnerRepositories(),
		EventHub:    hub,
	}
	for _, fn := range configure {
		if fn != nil {
			fn(&deps)
		}
	}
	owner, err := catalogbiz.New(hub, nil, deps)
	if err != nil {
		t.Fatal(err)
	}
	return owner
}
