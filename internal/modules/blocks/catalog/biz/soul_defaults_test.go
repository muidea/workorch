package catalog

import (
	"context"
	"errors"
	"path/filepath"
	"reflect"
	"testing"

	catalogevents "github.com/muidea/workorch/internal/modules/blocks/catalog/pkg/events"
	catalogmodel "github.com/muidea/workorch/internal/modules/blocks/catalog/pkg/models"
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/repository"
	filerepo "github.com/muidea/workorch/internal/pkg/repository/file"
	memoryrepo "github.com/muidea/workorch/internal/pkg/repository/memory"
	"github.com/muidea/workorch/internal/pkg/workorchdefaults"
	"github.com/muidea/workorch/internal/pkg/workorchdefinitioncontract"
)

func TestEnsureBuiltinSoulDefaultsSeedsMissingAndPreservesExisting(t *testing.T) {
	testCases := []struct {
		name string
		new  func(*testing.T) repository.SoulRepository
	}{
		{name: "memory", new: func(*testing.T) repository.SoulRepository { return memoryrepo.NewSoulRepository() }},
		{name: "file", new: func(t *testing.T) repository.SoulRepository {
			return filerepo.NewSoulRepository(filepath.Join(t.TempDir(), "souls"))
		}},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			ctx := context.Background()
			repo := testCase.new(t)
			defaults, err := workorchdefaults.BuiltinSoulDefaults()
			if err != nil || len(defaults) == 0 {
				t.Fatalf("load soul defaults len=%d err=%v", len(defaults), err)
			}

			existing := &catalogmodel.Soul{
				ID:               common.SoulID(defaults[0].ID),
				Name:             "user-owned soul name",
				Description:      "preserve this customized built-in ID",
				BusinessDomains:  []string{"custom-domain"},
				SoulMD:           "# User customization",
				AllowedSkillRefs: []string{"custom-skill"},
			}
			if _, err := newSoulService(repo).createSoulCommand(ctx, catalogevents.CreateSoulCommand{SoulID: existing.ID, Name: existing.Name, Description: existing.Description, BusinessDomains: existing.BusinessDomains, SoulMD: existing.SoulMD, AllowedSkillRefs: existing.AllowedSkillRefs}); err != nil {
				t.Fatalf("create customized soul: %v", err)
			}
			existing, err = repo.Get(ctx, existing.ID)
			if err != nil {
				t.Fatalf("read persisted customized soul: %v", err)
			}

			for attempt := 1; attempt <= 2; attempt++ {
				if err := newSoulService(repo).ensureCurrentBuiltinSoulDefaults(ctx); err != nil {
					t.Fatalf("ensure attempt %d: %v", attempt, err)
				}
				got, err := repo.Get(ctx, existing.ID)
				if err != nil {
					t.Fatalf("get customized soul after attempt %d: %v", attempt, err)
				}
				if !reflect.DeepEqual(got, existing) {
					t.Fatalf("customized soul after attempt %d = %+v, want %+v", attempt, got, existing)
				}
			}
			items, err := repo.List(ctx)
			if err != nil || len(items) != len(defaults) {
				t.Fatalf("seeded souls len=%d want=%d err=%v", len(items), len(defaults), err)
			}
		})
	}
}

func TestStartupSynchronizesProgramOwnedSoulAfterReopen(t *testing.T) {
	for _, backend := range []string{"memory", "file"} {
		t.Run(backend, func(t *testing.T) {
			ctx := context.Background()
			path := filepath.Join(t.TempDir(), "souls")
			var repo repository.SoulRepository = memoryrepo.NewSoulRepository()
			if backend == "file" {
				repo = filerepo.NewSoulRepository(path)
			}
			old, err := newSoulService(repo).createSoul(ctx, modifiedBuiltinSoul(t), catalogmodel.SoulSourceBuiltinSeed)
			if err != nil {
				t.Fatal(err)
			}
			for attempt := 0; attempt < 2; attempt++ {
				if backend == "file" {
					repo = filerepo.NewSoulRepository(path)
				}
				s := newSoulService(repo)
				if err := s.ensureCurrentBuiltinSoulDefaults(ctx); err != nil {
					t.Fatal(err)
				}
				current, err := s.getSoul(ctx, old.ID)
				if err != nil || current.Revision != old.Revision+1 || current.ContentHash == old.ContentHash || current.SourceProvenance != catalogmodel.SoulSourceBuiltinSeed {
					t.Fatalf("current synchronization/reopen: %+v %v", current, err)
				}
			}
			custom := modifiedBuiltinSoul(t)
			custom.SoulMD += "\nUser extension."
			s := newSoulService(repo)
			before, err := s.updateSoul(ctx, custom)
			if err != nil {
				t.Fatal(err)
			}
			if err := s.ensureCurrentBuiltinSoulDefaults(ctx); err != nil {
				t.Fatal(err)
			}
			after, err := s.getSoul(ctx, old.ID)
			if err != nil || !reflect.DeepEqual(before, after) {
				t.Fatalf("customized builtin overwritten: %+v %v", after, err)
			}
		})
	}
}

func TestEnsureSoulDefaultsRejectsInvalidSeedBeforePersistence(t *testing.T) {
	for _, testCase := range []struct {
		name string
		new  func(*testing.T) repository.SoulRepository
	}{
		{name: "memory", new: func(*testing.T) repository.SoulRepository { return memoryrepo.NewSoulRepository() }},
		{name: "file", new: func(t *testing.T) repository.SoulRepository {
			return filerepo.NewSoulRepository(filepath.Join(t.TempDir(), "souls"))
		}},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			ctx := context.Background()
			repo := testCase.new(t)
			err := ensureSoulDefaults(ctx, newSoulService(repo), []workorchdefinitioncontract.Soul{{ID: "invalid-default", Name: "missing instructions"}})
			if !errors.Is(err, common.ErrInvalidArgument) {
				t.Fatalf("ensure invalid defaults err = %v, want invalid argument", err)
			}
			items, listErr := repo.List(ctx)
			if listErr != nil || len(items) != 0 {
				t.Fatalf("invalid default persisted: items=%+v err=%v", items, listErr)
			}
		})
	}
}

func modifiedBuiltinSoul(t *testing.T) catalogevents.CreateSoulCommand {
	t.Helper()
	defaults, err := workorchdefaults.BuiltinSoulDefaults()
	if err != nil || len(defaults) == 0 {
		t.Fatalf("defaults: %v", err)
	}
	cmd := soulDefaultCreateCommand(defaults[0])
	cmd.SoulMD += "\nChanged program-owned instructions."
	return cmd
}
