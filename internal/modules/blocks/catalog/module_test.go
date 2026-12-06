package catalog

import (
	"context"
	"errors"
	"testing"

	magicevent "github.com/muidea/magicCommon/event"
	catalogbiz "github.com/muidea/workorch/internal/modules/blocks/catalog/biz"
	"github.com/muidea/workorch/internal/pkg/common"
	memoryrepo "github.com/muidea/workorch/internal/pkg/repository/memory"
)

func catalogModuleContractDependencies(overrides ...func(*catalogbiz.Dependencies)) catalogbiz.Dependencies {
	deps := catalogbiz.Dependencies{
		Souls:       memoryrepo.NewSoulRepository(),
		Skills:      memoryrepo.NewSkillRepository(),
		MCPRegistry: memoryrepo.NewMCPRegistryRepository(),
		MemoryOwner: memoryrepo.NewMemoryOwnerRepositorySet().OwnerRepositories(),
		EventHub:    magicevent.NewHub(64),
	}
	for _, override := range overrides {
		if override != nil {
			override(&deps)
		}
	}
	return deps
}

func TestModuleIdentityConfigureStartStopContract(t *testing.T) {
	module := New()
	if ModuleID != "blocks/catalog" {
		t.Fatalf("ModuleID = %q, want relocated stateful block ID", ModuleID)
	}
	if module.ID() != ModuleID {
		t.Fatalf("ID = %q, want %q", module.ID(), ModuleID)
	}
	if err := module.Start(); !errors.Is(err, common.ErrInvalidArgument) {
		t.Fatalf("Start before Configure err = %v, want invalid argument", err)
	}
	if err := module.Configure(catalogModuleContractDependencies()); err != nil {
		t.Fatalf("Configure: %v", err)
	}
	if module.bizPtr == nil || module.bizPtr.EventHub() == nil {
		t.Fatalf("module not fully configured: %+v", module)
	}
	if err := module.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	if err := module.Start(); err != nil {
		t.Fatalf("second Start: %v", err)
	}
	if err := module.Stop(context.Background()); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	if module.bizPtr != nil {
		t.Fatalf("module was not cleared after Stop: %+v", module)
	}
	if err := module.Stop(context.Background()); err != nil {
		t.Fatalf("second Stop: %v", err)
	}
}
