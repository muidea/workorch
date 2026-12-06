package catalog

import (
	"context"
	"errors"
	"testing"

	magicevent "github.com/muidea/magicCommon/event"
	catalogevents "github.com/muidea/workorch/internal/modules/blocks/catalog/pkg/events"
	catalogmodel "github.com/muidea/workorch/internal/modules/blocks/catalog/pkg/models"
	"github.com/muidea/workorch/internal/pkg/common"
	memoryrepo "github.com/muidea/workorch/internal/pkg/repository/memory"
)

func TestStrongSoulCommandsIgnoreFireAndForgetPost(t *testing.T) {
	ctx := context.Background()
	hub := magicevent.NewHub(16)
	repo := memoryrepo.NewSoulRepository()
	owner, err := newTestCatalogBiz(hub, func(d *Dependencies) {
		depsAssign := Dependencies{Souls: repo}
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
	eventFor := func(topic string, data any) magicevent.Event {
		source := applicationContextRegistrySource
		if topic == catalogevents.TopicSoulCommandEnsureDefaults {
			source = systemCommandSource
		} else if !soulCommandSourceAllowed(topic, source) {
			t.Fatalf("Post fixture source %q is not authorized for %s", source, topic)
		}
		return magicevent.NewEventWithContext(topic, source, catalogevents.CommandDestination, magicevent.NewHeader(), ctx, data)
	}

	owner.handleSoulCommand(eventFor(catalogevents.TopicSoulCommandCreate, catalogevents.CreateSoulCommand{SoulID: "post-create", Name: "post", SoulMD: "# post"}), nil)
	if _, err := repo.Get(ctx, "post-create"); !errors.Is(err, common.ErrNotFound) {
		t.Fatalf("Post create mutated state: %v", err)
	}
	if err := repo.Create(ctx, &catalogmodel.Soul{ID: "post-existing", Name: "existing", SoulMD: "# existing\n"}); err != nil {
		t.Fatal(err)
	}
	owner.handleSoulCommand(eventFor(catalogevents.TopicSoulCommandUpdate, catalogevents.UpdateSoulCommand{SoulID: "post-existing", Name: "updated", SoulMD: "# updated"}), nil)
	owner.handleSoulCommand(eventFor(catalogevents.TopicSoulCommandDelete, catalogevents.DeleteSoulCommand{SoulID: "post-existing"}), nil)
	owner.handleSystemDefaultsCommand(eventFor(catalogevents.TopicSoulCommandEnsureDefaults, catalogevents.EnsureSoulDefaultsCommand{}), nil)
	item, err := repo.Get(ctx, "post-existing")
	if err != nil || item.Name != "existing" {
		t.Fatalf("Post update/delete mutated state: item=%+v err=%v", item, err)
	}
	items, err := repo.List(ctx)
	if err != nil || len(items) != 1 {
		t.Fatalf("Post ensure seeded defaults: len=%d err=%v", len(items), err)
	}
	wrongSourceEvent := magicevent.NewEventWithContext(
		catalogevents.TopicSoulCommandEnsureDefaults, applicationContextRegistrySource, catalogevents.CommandDestination,
		magicevent.NewHeader(), ctx, catalogevents.EnsureSoulDefaultsCommand{},
	)
	wrongSourceResult := magicevent.NewResult(catalogevents.TopicSoulCommandEnsureDefaults, applicationContextRegistrySource, catalogevents.CommandDestination)
	owner.handleSystemDefaultsCommand(wrongSourceEvent, wrongSourceResult)
	if _, err := wrongSourceResult.Get(); !errors.Is(err, common.ErrInvalidArgument) {
		t.Fatalf("wrong-source ensure error = %v, want invalid argument", err)
	}
	items, err = repo.List(ctx)
	if err != nil || len(items) != 1 {
		t.Fatalf("wrong-source ensure seeded defaults: len=%d err=%v", len(items), err)
	}
	exactSourceEvent := magicevent.NewEventWithContext(catalogevents.TopicSoulCommandEnsureDefaults, systemCommandSource, catalogevents.CommandDestination, magicevent.NewHeader(), ctx, catalogevents.EnsureSoulDefaultsCommand{})
	exactSourceResult := magicevent.NewResult(catalogevents.TopicSoulCommandEnsureDefaults, systemCommandSource, catalogevents.CommandDestination)
	owner.handleSystemDefaultsCommand(exactSourceEvent, exactSourceResult)
	data, resultErr := exactSourceResult.Get()
	response, ok := data.(catalogevents.EnsureSoulDefaultsResult)
	if resultErr != nil || !ok || !response.Ensured {
		t.Fatalf("exact-source ensure result = %#v err=%v", data, resultErr)
	}
	items, err = repo.List(ctx)
	if err != nil || len(items) <= 1 {
		t.Fatalf("exact-source ensure did not seed defaults: len=%d err=%v", len(items), err)
	}
}

func TestSoulCommandSourceAuthorizationMatrix(t *testing.T) {
	for _, topic := range []string{
		catalogevents.TopicSoulCommandCreate,
		catalogevents.TopicSoulCommandUpdate,
		catalogevents.TopicSoulCommandDelete,
		catalogevents.TopicSoulCommandValidateCapability,
	} {
		if !soulCommandSourceAllowed(topic, applicationContextRegistrySource) {
			t.Errorf("context-registry source rejected for %s", topic)
		}
		for _, source := range []string{applicationOwnerReadSource, "untrusted/module", " " + applicationContextRegistrySource + " "} {
			if soulCommandSourceAllowed(topic, source) {
				t.Errorf("source %q accepted for %s", source, topic)
			}
		}
	}
}
