package catalog

import (
	magicevent "github.com/muidea/magicCommon/event"
	memoryrepo "github.com/muidea/workorch/internal/pkg/repository/memory"
)

func testCatalogDependencies(hub magicevent.Hub, overrides ...func(*Dependencies)) Dependencies {
	deps := Dependencies{
		Souls:       memoryrepo.NewSoulRepository(),
		Skills:      memoryrepo.NewSkillRepository(),
		MCPRegistry: memoryrepo.NewMCPRegistryRepository(),
		MemoryOwner: memoryrepo.NewMemoryOwnerRepositorySet().OwnerRepositories(),
		EventHub:    hub,
	}
	for _, override := range overrides {
		if override != nil {
			override(&deps)
		}
	}
	return deps
}

func newTestCatalogBiz(hub magicevent.Hub, overrides ...func(*Dependencies)) (*Biz, error) {
	return New(hub, nil, testCatalogDependencies(hub, overrides...))
}
