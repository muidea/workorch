package catalog

import (
	"context"
	"errors"
	"testing"

	magicevent "github.com/muidea/magicCommon/event"
	catalogevents "github.com/muidea/workorch/internal/modules/blocks/catalog/pkg/events"
	"github.com/muidea/workorch/internal/pkg/common"
	memoryrepo "github.com/muidea/workorch/internal/pkg/repository/memory"
)

func TestMCPRegistryEnsureDefaultsRequiresExactSystemSource(t *testing.T) {
	ctx := context.Background()
	hub := magicevent.NewHub(16)
	t.Cleanup(func() { hub.Terminate(ctx) })
	registry := memoryrepo.NewMCPRegistryRepository()
	owner, err := newTestCatalogBiz(hub, func(d *Dependencies) {
		depsAssign := Dependencies{MCPRegistry: registry, EventHub: hub}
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
	event := magicevent.NewEventWithContext(
		catalogevents.TopicMCPCommandEnsureDefaults, "application/workorchd", catalogevents.CommandDestination,
		magicevent.NewHeader(), ctx, catalogevents.EnsureMCPDefaultsCommand{},
	)
	result := magicevent.NewResult(catalogevents.TopicMCPCommandEnsureDefaults, "application/workorchd", catalogevents.CommandDestination)
	owner.handleMCPCommand(event, result)
	if _, err := result.Get(); !errors.Is(err, common.ErrInvalidArgument) {
		t.Fatalf("wrong-source ensure error = %v, want invalid argument", err)
	}
	snapshot, err := registry.Load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.Revision != 0 || len(snapshot.Servers) != 0 || len(snapshot.Capabilities) != 0 {
		t.Fatalf("wrong-source ensure mutated registry: %+v", snapshot)
	}
	exactEvent := magicevent.NewEventWithContext(
		catalogevents.TopicMCPCommandEnsureDefaults, systemCommandSource, catalogevents.CommandDestination,
		magicevent.NewHeader(), ctx, catalogevents.EnsureMCPDefaultsCommand{},
	)
	exactResult := magicevent.NewResult(catalogevents.TopicMCPCommandEnsureDefaults, systemCommandSource, catalogevents.CommandDestination)
	owner.handleMCPCommand(exactEvent, exactResult)
	data, resultErr := exactResult.Get()
	response, ok := data.(catalogevents.EnsureMCPDefaultsResult)
	if resultErr != nil || !ok || !response.Ensured {
		t.Fatalf("exact-source ensure result = %#v err=%v", data, resultErr)
	}
	snapshot, err = registry.Load(ctx)
	if err != nil || snapshot.Revision == 0 || len(snapshot.Servers) == 0 || len(snapshot.Capabilities) == 0 {
		t.Fatalf("exact-source ensure did not seed registry: %+v err=%v", snapshot, err)
	}
}

func TestMCPRegistryCommandSourceAuthorizationMatrix(t *testing.T) {
	tests := []struct {
		topic   string
		allowed []string
	}{
		{catalogevents.TopicMCPCommandCreateServer, []string{applicationContextRegistrySource}},
		{catalogevents.TopicMCPCommandGetServer, []string{applicationContextRegistrySource, applicationOwnerReadSource, mcpExecutionSource}},
		{catalogevents.TopicMCPCommandUpdateServer, []string{applicationContextRegistrySource}},
		{catalogevents.TopicMCPCommandCreateCapability, []string{applicationContextRegistrySource}},
		{catalogevents.TopicMCPCommandUpdateCapability, []string{applicationContextRegistrySource}},
		{catalogevents.TopicMCPCommandReadRegistrySnapshot, []string{mcpExecutionSource, "application/workorchd"}},
		{catalogevents.TopicMCPCommandEnsureDefaults, []string{systemCommandSource}},
	}
	allSources := []string{
		"application/workorchd", " application/workorchd ",
		applicationContextRegistrySource, applicationOwnerReadSource, applicationReadModelSource,
		mcpExecutionSource, systemCommandSource, "untrusted/module", " application/workorchd/context-registry ",
	}
	for _, testCase := range tests {
		t.Run(testCase.topic, func(t *testing.T) {
			allowed := make(map[string]bool, len(testCase.allowed))
			for _, source := range testCase.allowed {
				allowed[source] = true
			}
			for _, source := range allSources {
				if got := mcpRegistryCommandSourceAllowed(testCase.topic, source); got != allowed[source] {
					t.Errorf("source %q allowed=%t, want %t", source, got, allowed[source])
				}
			}
		})
	}
}
