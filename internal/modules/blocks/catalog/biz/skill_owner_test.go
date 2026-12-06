package catalog

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	magicevent "github.com/muidea/magicCommon/event"
	catalogevents "github.com/muidea/workorch/internal/modules/blocks/catalog/pkg/events"
	catalogmodel "github.com/muidea/workorch/internal/modules/blocks/catalog/pkg/models"
	"github.com/muidea/workorch/internal/pkg/common"
	filerepo "github.com/muidea/workorch/internal/pkg/repository/file"
	"github.com/muidea/workorch/internal/pkg/repository/memory"
)

func TestCreateCommandWithoutSynchronousResultDoesNotMutateRegistry(t *testing.T) {
	repository := memory.NewSkillRepository()
	hub := magicevent.NewHub(4)
	owner, err := newTestCatalogBiz(hub, func(d *Dependencies) {
		depsAssign := Dependencies{Skills: repository, EventHub: hub}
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
		t.Fatalf("new owner: %v", err)
	}
	event := magicevent.NewEventWithContext(catalogevents.TopicSkillCommandCreate, applicationContextRegistrySource, catalogevents.CommandDestination, magicevent.NewHeader(), context.Background(), catalogevents.CreateSkillCommand{
		SkillID: "skill-post", Name: "post", Version: "v1", Instruction: "must not persist",
	})
	owner.handleSkillCommand(event, nil)
	if _, err := repository.Get(context.Background(), "skill-post"); !errors.Is(err, common.ErrNotFound) {
		t.Fatalf("Post-style create mutated registry: %v", err)
	}
}

func TestSkillCommandSourceAuthorizationMatrix(t *testing.T) {
	if !skillCommandSourceAllowed(catalogevents.TopicSkillCommandCreate, applicationContextRegistrySource) {
		t.Fatal("context-registry create source rejected")
	}
	for _, source := range []string{applicationOwnerReadSource, "untrusted/module", " " + applicationContextRegistrySource + " "} {
		if skillCommandSourceAllowed(catalogevents.TopicSkillCommandCreate, source) {
			t.Errorf("create source %q accepted", source)
		}
	}
	if !skillCommandSourceAllowed(catalogevents.TopicObserveRegistryCatalog, applicationPreparationSource) {
		t.Fatal("preparation observe source rejected")
	}
}

func TestFileBackedOwnerRejectsLegacySkillWithoutProvenanceWithoutRewriting(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "skills.json")
	legacy := map[common.SkillID]catalogmodel.Skill{
		"skill-legacy": {ID: "skill-legacy", Name: "legacy", Version: "v1", Instruction: "legacy instruction"},
	}
	encoded, err := json.MarshalIndent(legacy, "", "  ")
	if err != nil {
		t.Fatalf("marshal legacy Skill fixture: %v", err)
	}
	if err := os.WriteFile(path, encoded, 0o600); err != nil {
		t.Fatalf("write legacy Skill fixture: %v", err)
	}

	hub := magicevent.NewHub(8)
	owner, err := newTestCatalogBiz(hub, func(d *Dependencies) {
		depsAssign := Dependencies{Skills: filerepo.NewSkillRepository(path), EventHub: hub}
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
		t.Fatalf("new file-backed Skill owner: %v", err)
	}
	if err := owner.Start(); err != nil {
		t.Fatalf("start file-backed Skill owner: %v", err)
	}
	t.Cleanup(func() {
		owner.Teardown(ctx)
		hub.Terminate(ctx)
	})

	view := owner.ReadView()
	if _, err := view.GetSkill(ctx, "skill-legacy"); !errors.Is(err, common.ErrConflict) {
		t.Fatalf("legacy get error = %v, want ErrConflict", err)
	}
	if _, err := view.ListSkills(ctx); !errors.Is(err, common.ErrConflict) {
		t.Fatalf("legacy list error = %v, want ErrConflict", err)
	}

	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read legacy Skill file: %v", err)
	}
	if !bytes.Equal(after, encoded) {
		t.Fatalf("legacy Skill was implicitly upgraded or rewritten:\n%s", after)
	}
}
