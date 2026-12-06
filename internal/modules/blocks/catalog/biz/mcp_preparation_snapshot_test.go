package catalog

import (
	"context"
	"fmt"
	"reflect"
	"strings"
	"testing"

	magicevent "github.com/muidea/magicCommon/event"
	catalogevents "github.com/muidea/workorch/internal/modules/blocks/catalog/pkg/events"
	catalogmodel "github.com/muidea/workorch/internal/modules/blocks/catalog/pkg/models"
	"github.com/muidea/workorch/internal/pkg/common"
	memoryrepo "github.com/muidea/workorch/internal/pkg/repository/memory"
)

func TestPreparationMCPRegistryReadIsCompleteBoundedAndReadOnly(t *testing.T) {
	ctx := context.Background()
	hub := magicevent.NewHub(16)
	defer hub.Terminate(ctx)
	repo := memoryrepo.NewMCPRegistryRepository()
	owner, err := newTestCatalogBiz(hub, func(d *Dependencies) {
		depsAssign := Dependencies{MCPRegistry: repo, EventHub: hub}
		_ = depsAssign
		if depsAssign.Souls != nil {
			d.Souls = depsAssign.Souls
		}
		if depsAssign.Skills != nil {
			d.Skills = depsAssign.Skills
		}
		if depsAssign.MCPRegistry != nil {
			d.MCPRegistry = depsAssign.MCPRegistry
		}
		if depsAssign.MemoryOwner.Items() != nil {
			d.MemoryOwner = depsAssign.MemoryOwner
		}
		if depsAssign.EventHub != nil {
			d.EventHub = depsAssign.EventHub
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	read := func() (catalogevents.RegistrySnapshotResult, error) {
		ev := magicevent.NewEventWithContext(catalogevents.TopicMCPCommandReadRegistrySnapshot, "application/workorchd", catalogevents.CommandDestination, magicevent.NewHeader(), ctx, catalogevents.ReadRegistrySnapshotCommand{})
		r := magicevent.NewResult(ev.ID(), ev.Source(), ev.Destination())
		owner.handleMCPCommand(ev, r)
		if err := r.Error(); err != nil {
			return catalogevents.RegistrySnapshotResult{}, err
		}
		v, err := r.Get()
		if err != nil {
			return catalogevents.RegistrySnapshotResult{}, err
		}
		return v.(catalogevents.RegistrySnapshotResult), nil
	}
	empty, err := read()
	if err != nil || empty.ValidatePreparation() != nil || len(empty.Servers) != 0 || len(empty.Capabilities) != 0 {
		t.Fatal("empty read", err)
	}
	before, _ := repo.Load(ctx)
	if before.Revision != 0 {
		t.Fatal("read seeded defaults")
	}
	if _, err := owner.mcpSvc.ensureBuiltinDefaults(ctx); err != nil {
		t.Fatal(err)
	}
	before, _ = repo.Load(ctx)
	value, err := read()
	if err != nil || value.ValidatePreparation() != nil || len(value.Servers) != len(before.Servers) || len(value.Capabilities) != len(before.Capabilities) {
		t.Fatal("incomplete registry", err)
	}
	clone := value.Clone()
	clone.Servers[0].Args = append(clone.Servers[0].Args, "caller")
	clone.Capabilities[0].Description = "caller"
	// Preserve exact DTO shape as well as bytes; even an explicit empty list
	// must not become nil while crossing the historical observation boundary.
	shape := value.Clone()
	shape.Capabilities[0].Tags, shape.Capabilities[0].StageHints = []string{}, []string{}
	if !reflect.DeepEqual(shape, shape.Clone()) {
		t.Fatal("clone normalized original empty lists")
	}
	for _, mutate := range []func(*catalogevents.RegistrySnapshotResult){
		func(v *catalogevents.RegistrySnapshotResult) { v.Capabilities = v.Capabilities[:len(v.Capabilities)-1] },
		func(v *catalogevents.RegistrySnapshotResult) { v.Servers[0].Name = "substituted" },
		func(v *catalogevents.RegistrySnapshotResult) { v.Servers = append(v.Servers, v.Servers[0]) },
		func(v *catalogevents.RegistrySnapshotResult) { v.Capabilities[0].ServerID = "unknown" },
		func(v *catalogevents.RegistrySnapshotResult) { v.Servers[0].Name = string([]byte{0xff}) },
		func(v *catalogevents.RegistrySnapshotResult) { v.Capabilities[0].Description = string([]byte{0xff}) },
		func(v *catalogevents.RegistrySnapshotResult) {
			v.Servers[0].EnvironmentRefs = append(v.Servers[0].EnvironmentRefs, catalogevents.EnvironmentReference{Name: " EXTRA", Reference: "env://EXTRA "})
		},
		func(v *catalogevents.RegistrySnapshotResult) {
			v.Capabilities[0].Description = strings.Repeat("x", catalogevents.PreparationSnapshotMaxBytes+1)
		},
	} {
		bad := value.Clone()
		mutate(&bad)
		if bad.ValidatePreparation() == nil {
			t.Fatal("partial/corrupt snapshot accepted")
		}
	}
	after, _ := repo.Load(ctx)
	if !reflect.DeepEqual(before, after) {
		t.Fatal("read mutated registry")
	}
	// A valid large owner image is explicitly rejected before the preparation
	// response boundary, not silently trimmed or returned as successful empty.
	large := catalogmodel.CloneRegistrySnapshot(before)
	large.Revision = before.Revision + 1
	for i := 0; i < 80; i++ {
		c := catalogmodel.CloneCapability(large.Capabilities[0])
		c.ID = common.MCPCapabilityID(fmt.Sprintf("large-%03d", i))
		c.Name = string(c.ID)
		c.Description = strings.Repeat("x", 16000)
		large.Capabilities = append(large.Capabilities, c)
	}
	if err := repo.Commit(ctx, before.Revision, large); err != nil {
		t.Fatal(err)
	}
	if _, err := read(); err == nil {
		t.Fatal("oversized response passed preparation boundary")
	}
}
