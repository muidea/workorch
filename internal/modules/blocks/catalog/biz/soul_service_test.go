package catalog

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	modulecommon "github.com/muidea/workorch/internal/modules/blocks/catalog/pkg/common"
	soulservice "github.com/muidea/workorch/internal/modules/blocks/catalog/pkg/events"
	catalogmodel "github.com/muidea/workorch/internal/modules/blocks/catalog/pkg/models"
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/repository/memory"
)

func TestServiceCreateSoulAndValidateCapabilitySelection(t *testing.T) {
	ctx := context.Background()
	service := newSoulService(memory.NewSoulRepository())

	cmd := soulservice.CreateSoulCommand{
		SoulID:                      common.SoulID("soul-engineering"),
		Name:                        "engineering delivery",
		Description:                 "delivery-focused engineering soul",
		BusinessDomains:             []string{"engineering"},
		SoulMD:                      "# Engineering Delivery\n\nPlan, execute, and cite evidence before completion.\n\n## Output Contract\n\nReturn LLMExecutionDecision JSON.\n",
		AllowedSkillRefs:            []string{"skill-go"},
		AllowedMCPServerRefs:        []string{"mcp-repo"},
		AllowedCapabilityRefs:       []string{"mcp-repo:tool:repo.summary"},
		AllowedCapabilityCategories: []string{"代码仓库"},
		AllowedToolKinds:            []string{"shell/command", "patch/apply"},
	}
	if _, err := service.createSoulCommand(ctx, cmd); err != nil {
		t.Fatalf("create soul: %v", err)
	}

	got, err := service.getSoul(ctx, cmd.SoulID)
	if err != nil {
		t.Fatalf("get soul: %v", err)
	}
	if got.Name != cmd.Name || got.AllowedSkillRefs[0] != "skill-go" {
		t.Fatalf("soul = %+v, want created command values", got)
	}
	if got.Revision != 1 || got.ContentHash == "" || got.SourceProvenance != "user_managed" {
		t.Fatalf("Soul owner identity = %+v", got)
	}
	unchanged, err := service.updateSoul(ctx, cmd)
	if err != nil || unchanged.Revision != got.Revision || unchanged.ContentHash != got.ContentHash {
		t.Fatalf("idempotent Soul update = %+v err=%v", unchanged, err)
	}
	changedCommand := cmd
	changedCommand.Description = "updated owner content"
	changed, err := service.updateSoul(ctx, changedCommand)
	if err != nil || changed.Revision != 2 || changed.ContentHash == got.ContentHash || changed.SourceProvenance != got.SourceProvenance {
		t.Fatalf("changed Soul revision = %+v err=%v", changed, err)
	}

	if err := service.validateCapabilitySelection(ctx, soulservice.ValidateCapabilitySelectionCommand{
		SoulID:               cmd.SoulID,
		SkillRefs:            []string{"skill-go"},
		MCPServerRefs:        []string{"mcp-repo"},
		CapabilityRefs:       []string{"mcp-repo:tool:repo.summary"},
		CapabilityCategories: []string{"代码仓库"},
		ToolKinds:            []string{"shell/command"},
	}); err != nil {
		t.Fatalf("validate allowed capability selection: %v", err)
	}

	if err := service.validateCapabilitySelection(ctx, soulservice.ValidateCapabilitySelectionCommand{
		SoulID:    cmd.SoulID,
		SkillRefs: []string{"skill-python"},
	}); !errors.Is(err, common.ErrInvalidArgument) || !strings.Contains(err.Error(), "skill-python") {
		t.Fatalf("validate disallowed skill err = %v, want invalid argument", err)
	}

	if err := service.validateCapabilitySelection(ctx, soulservice.ValidateCapabilitySelectionCommand{
		SoulID:        cmd.SoulID,
		MCPServerRefs: []string{"mcp-unapproved"},
	}); !errors.Is(err, common.ErrInvalidArgument) || !strings.Contains(err.Error(), "mcp-unapproved") {
		t.Fatalf("validate disallowed MCP err = %v, want invalid argument with MCP ref", err)
	}

	if err := service.validateCapabilitySelection(ctx, soulservice.ValidateCapabilitySelectionCommand{
		SoulID:    cmd.SoulID,
		ToolKinds: []string{"shell/ssh"},
	}); !errors.Is(err, common.ErrInvalidArgument) || !strings.Contains(err.Error(), "shell/ssh") {
		t.Fatalf("validate disallowed tool kind err = %v, want invalid argument with tool kind", err)
	}

	if err := service.validateCapabilitySelection(ctx, soulservice.ValidateCapabilitySelectionCommand{
		SoulID:         cmd.SoulID,
		CapabilityRefs: []string{"mcp-repo:tool:write.file"},
	}); !errors.Is(err, common.ErrInvalidArgument) || !strings.Contains(err.Error(), "write.file") {
		t.Fatalf("validate disallowed capability err = %v, want invalid argument with capability ref", err)
	}

	if err := service.validateCapabilitySelection(ctx, soulservice.ValidateCapabilitySelectionCommand{
		SoulID:    cmd.SoulID,
		SkillRefs: []string{" "},
	}); !errors.Is(err, common.ErrInvalidArgument) || !strings.Contains(err.Error(), "selected skill is blank") {
		t.Fatalf("validate blank skill err = %v, want invalid argument with blank skill reason", err)
	}
}

func TestServiceValidateCapabilitySelectionAllowsWildcardRefs(t *testing.T) {
	ctx := context.Background()
	service := newSoulService(memory.NewSoulRepository())

	if _, err := service.createSoulCommand(ctx, soulservice.CreateSoulCommand{
		SoulID:                      common.SoulID("soul-wildcard"),
		Name:                        "wildcard execution",
		SoulMD:                      "# Wildcard Execution\n\nAllow dynamic refs while constraining capability categories and tool kinds.\n",
		AllowedSkillRefs:            []string{"*"},
		AllowedMCPServerRefs:        []string{"*"},
		AllowedCapabilityRefs:       []string{"*"},
		AllowedCapabilityCategories: []string{"tool"},
		AllowedToolKinds:            []string{"mcp/tool_call"},
	}); err != nil {
		t.Fatalf("create soul: %v", err)
	}

	if err := service.validateCapabilitySelection(ctx, soulservice.ValidateCapabilitySelectionCommand{
		SoulID:               common.SoulID("soul-wildcard"),
		SkillRefs:            []string{"skill-dynamic"},
		MCPServerRefs:        []string{"mcp-dynamic"},
		CapabilityRefs:       []string{"mcp-dynamic:tool:weather.current"},
		CapabilityCategories: []string{"tool"},
		ToolKinds:            []string{"mcp/tool_call"},
	}); err != nil {
		t.Fatalf("validate wildcard capability selection: %v", err)
	}

	if err := service.validateCapabilitySelection(ctx, soulservice.ValidateCapabilitySelectionCommand{
		SoulID:    common.SoulID("soul-wildcard"),
		SkillRefs: []string{" "},
	}); !errors.Is(err, common.ErrInvalidArgument) || !strings.Contains(err.Error(), "selected skill is blank") {
		t.Fatalf("validate wildcard blank skill err = %v, want invalid argument", err)
	}

	if err := service.validateCapabilitySelection(ctx, soulservice.ValidateCapabilitySelectionCommand{
		SoulID:               common.SoulID("soul-wildcard"),
		CapabilityCategories: []string{"resource"},
	}); !errors.Is(err, common.ErrInvalidArgument) || !strings.Contains(err.Error(), "resource") {
		t.Fatalf("validate wildcard disallowed category err = %v, want invalid argument", err)
	}
}

func TestServiceRejectsInvalidSoul(t *testing.T) {
	ctx := context.Background()
	repository := memory.NewSoulRepository()
	service := newSoulService(repository)

	if _, err := service.createSoulCommand(ctx, soulservice.CreateSoulCommand{
		SoulID: common.SoulID("soul-invalid"),
		Name:   "invalid",
	}); !errors.Is(err, common.ErrInvalidArgument) {
		t.Fatalf("create invalid soul err = %v, want invalid argument", err)
	}

	if _, err := service.createSoulCommand(ctx, soulservice.CreateSoulCommand{
		SoulID:           common.SoulID("soul-blank-skill"),
		Name:             "blank skill",
		SoulMD:           "# Blank Skill\n\ninstruction\n",
		AllowedSkillRefs: []string{""},
	}); !errors.Is(err, common.ErrInvalidArgument) {
		t.Fatalf("create blank skill ref err = %v, want invalid argument", err)
	}
	invalidProvenance := &catalogmodel.Soul{ID: "soul-invalid-provenance", Revision: 1, SourceProvenance: "untrusted", Name: "invalid provenance", SoulMD: "# invalid"}
	invalidProvenance.ContentHash = catalogmodel.StableSoulContentHash(invalidProvenance)
	if err := repository.Create(ctx, invalidProvenance); err != nil {
		t.Fatal(err)
	}
	if _, err := service.getSoul(ctx, invalidProvenance.ID); !errors.Is(err, common.ErrConflict) {
		t.Fatalf("stored invalid Soul provenance err = %v, want conflict", err)
	}
}

func TestServiceDeleteSoul(t *testing.T) {
	ctx := context.Background()
	service := newSoulService(memory.NewSoulRepository())

	cmd := soulservice.CreateSoulCommand{
		SoulID: common.SoulID("soul-delete"),
		Name:   "delete soul",
		SoulMD: "# Delete Soul\n",
	}
	if _, err := service.createSoulCommand(ctx, cmd); err != nil {
		t.Fatalf("create soul: %v", err)
	}
	if err := service.deleteSoul(ctx, cmd.SoulID); err != nil {
		t.Fatalf("delete soul: %v", err)
	}
	if _, err := service.getSoul(ctx, cmd.SoulID); !errors.Is(err, common.ErrNotFound) {
		t.Fatalf("get deleted soul err = %v, want not found", err)
	}
	if err := service.deleteSoul(ctx, ""); !errors.Is(err, common.ErrInvalidArgument) {
		t.Fatalf("delete blank soul err = %v, want invalid argument", err)
	}
	if err := service.deleteSoul(ctx, cmd.SoulID); !errors.Is(err, common.ErrNotFound) {
		t.Fatalf("delete missing soul err = %v, want not found", err)
	}
}

func TestServiceCanonicalizesAndBoundsSoulState(t *testing.T) {
	ctx := context.Background()
	service := newSoulService(memory.NewSoulRepository())
	created, err := service.createSoulCommand(ctx, soulservice.CreateSoulCommand{
		SoulID:          "soul-canonical",
		Name:            "  canonical soul  ",
		Description:     "  normalized  ",
		SoulMD:          "\n# Canonical Soul\n\nFollow the contract.\n\n",
		BusinessDomains: []string{" delivery ", "analysis", "delivery"},
		AllowedSkillRefs: []string{
			" skill-b ", "skill-a", "skill-b",
		},
	})
	if err != nil {
		t.Fatalf("CreateSoul: %v", err)
	}
	if created.Name != "canonical soul" || created.Description != "normalized" || created.SoulMD != "# Canonical Soul\n\nFollow the contract.\n" {
		t.Fatalf("canonical scalar fields = %+v", created)
	}
	if !slices.Equal(created.BusinessDomains, []string{"analysis", "delivery"}) || !slices.Equal(created.AllowedSkillRefs, []string{"skill-a", "skill-b"}) {
		t.Fatalf("canonical lists = domains:%#v skills:%#v", created.BusinessDomains, created.AllowedSkillRefs)
	}
	created.BusinessDomains[0] = "mutated"
	fresh, err := service.getSoul(ctx, "soul-canonical")
	if err != nil || fresh.BusinessDomains[0] != "analysis" {
		t.Fatalf("detached read = %+v err=%v", fresh, err)
	}

	for name, command := range map[string]soulservice.CreateSoulCommand{
		"noncanonical id": {SoulID: " soul-space ", Name: "bad", SoulMD: "# bad"},
		"path id":         {SoulID: "soul/path", Name: "bad", SoulMD: "# bad"},
		"mixed wildcard":  {SoulID: "soul-wildcard-mixed", Name: "bad", SoulMD: "# bad", AllowedSkillRefs: []string{"*", "skill-a"}},
		"oversized body":  {SoulID: "soul-large", Name: "bad", SoulMD: strings.Repeat("x", modulecommon.SoulInstructionMaxBytes+1)},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := service.createSoulCommand(ctx, command); !errors.Is(err, common.ErrInvalidArgument) {
				t.Fatalf("CreateSoul err = %v, want invalid argument", err)
			}
		})
	}
}

func TestServiceListSoulsUsesBoundedStableCursor(t *testing.T) {
	ctx := context.Background()
	service := newSoulService(memory.NewSoulRepository())
	for _, id := range []common.SoulID{"soul-c", "soul-a", "soul-b"} {
		if _, err := service.createSoulCommand(ctx, soulservice.CreateSoulCommand{SoulID: id, Name: string(id), SoulMD: "# " + string(id)}); err != nil {
			t.Fatal(err)
		}
	}
	first, cursor, err := service.listSouls(ctx, "", 2)
	if err != nil || len(first) != 2 || first[0].ID != "soul-a" || first[1].ID != "soul-b" || cursor != "soul-b" {
		t.Fatalf("first page = %+v cursor=%q err=%v", first, cursor, err)
	}
	second, cursor, err := service.listSouls(ctx, cursor, 2)
	if err != nil || len(second) != 1 || second[0].ID != "soul-c" || cursor != "" {
		t.Fatalf("second page = %+v cursor=%q err=%v", second, cursor, err)
	}
	if _, _, err := service.listSouls(ctx, " soul-b ", 2); !errors.Is(err, common.ErrInvalidArgument) {
		t.Fatalf("noncanonical cursor err = %v, want invalid argument", err)
	}
}

func TestServiceListSoulsAppliesDefaultAndMaximumLimits(t *testing.T) {
	ctx := context.Background()
	service := newSoulService(memory.NewSoulRepository())
	for index := 0; index < modulecommon.SoulListMaxLimit+5; index++ {
		id := common.SoulID(fmt.Sprintf("soul-page-%03d", index))
		if _, err := service.createSoulCommand(ctx, soulservice.CreateSoulCommand{SoulID: id, Name: string(id), SoulMD: "# " + string(id)}); err != nil {
			t.Fatalf("create %s: %v", id, err)
		}
	}
	defaultPage, defaultCursor, err := service.listSouls(ctx, "", 0)
	if err != nil || len(defaultPage) != modulecommon.SoulListDefaultLimit || defaultCursor != "soul-page-099" {
		t.Fatalf("default page len=%d cursor=%q err=%v", len(defaultPage), defaultCursor, err)
	}
	maximumPage, maximumCursor, err := service.listSouls(ctx, "", modulecommon.SoulListMaxLimit+1)
	if err != nil || len(maximumPage) != modulecommon.SoulListMaxLimit || maximumCursor != "soul-page-199" {
		t.Fatalf("maximum page len=%d cursor=%q err=%v", len(maximumPage), maximumCursor, err)
	}
}
