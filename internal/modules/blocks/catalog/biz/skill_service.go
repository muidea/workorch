package catalog

import (
	"context"
	"sort"
	"strings"
	"unicode/utf8"

	modulecommon "github.com/muidea/workorch/internal/modules/blocks/catalog/pkg/common"
	catalogevents "github.com/muidea/workorch/internal/modules/blocks/catalog/pkg/events"
	catalogmodel "github.com/muidea/workorch/internal/modules/blocks/catalog/pkg/models"
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/repository"
	"github.com/muidea/workorch/internal/pkg/workorchgovernancecontract"
)

type skillService struct {
	skills repository.SkillRepository
}

func newSkillService(skills repository.SkillRepository) *skillService {
	return &skillService{skills: skills}
}

func (s *skillService) createSkill(ctx context.Context, cmd catalogevents.CreateSkillCommand) (*catalogmodel.Skill, error) {
	if err := validateSkillCommand(cmd); err != nil {
		return nil, err
	}
	item := skillFromCommand(cmd)
	if err := s.skills.Create(ctx, item); err != nil {
		return nil, err
	}
	return catalogmodel.CloneSkill(item), nil
}

func (s *skillService) getSkill(ctx context.Context, id common.SkillID) (*catalogmodel.Skill, error) {
	if err := validateSkillID(id); err != nil {
		return nil, common.ErrInvalidArgument
	}
	item, err := s.skills.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	return validatedRegistrySkill(item)
}

func (s *skillService) listSkills(ctx context.Context, cursorAfterID common.SkillID, limit int) ([]*catalogmodel.Skill, common.SkillID, error) {
	if cursorAfterID != "" && validateSkillID(cursorAfterID) != nil {
		return nil, "", common.ErrInvalidArgument
	}
	limit = normalizedSkillListLimit(limit)
	items, err := s.skills.List(ctx)
	if err != nil {
		return nil, "", err
	}
	validated := make([]*catalogmodel.Skill, 0, len(items))
	for _, item := range items {
		value, err := validatedRegistrySkill(item)
		if err != nil {
			return nil, "", err
		}
		validated = append(validated, value)
	}
	sort.Slice(validated, func(i, j int) bool { return validated[i].ID < validated[j].ID })
	page := make([]*catalogmodel.Skill, 0, min(limit+1, len(validated)))
	for _, item := range validated {
		if cursorAfterID != "" && item.ID <= cursorAfterID {
			continue
		}
		page = append(page, item)
		if len(page) > limit {
			break
		}
	}
	var nextCursor common.SkillID
	if len(page) > limit {
		nextCursor = page[limit-1].ID
		page = page[:limit]
	}
	return catalogmodel.CloneSkills(page), nextCursor, nil
}

func validateSkillCommand(cmd catalogevents.CreateSkillCommand) error {
	if validateSkillID(cmd.SkillID) != nil ||
		strings.TrimSpace(cmd.Name) == "" ||
		strings.TrimSpace(cmd.Version) == "" ||
		strings.TrimSpace(cmd.Instruction) == "" {
		return common.ErrInvalidArgument
	}
	if hasBlank(cmd.TriggerRules) ||
		hasBlank(cmd.ReferenceRefs) ||
		hasBlank(cmd.RequiredToolKinds) ||
		hasBlank(cmd.RequiredMCPServerRefs) ||
		hasBlank(cmd.RequiredCapabilityRefs) ||
		hasBlank(cmd.Constraints) {
		return common.ErrInvalidArgument
	}
	return validateSkillContent(skillContentFromCommand(cmd).Normalized())
}

func validateSkillID(id common.SkillID) error {
	value := string(id)
	if value == "" || strings.TrimSpace(value) != value || !utf8.ValidString(value) || len(value) > modulecommon.SkillIDMaxBytes {
		return common.ErrInvalidArgument
	}
	return nil
}

func skillFromCommand(cmd catalogevents.CreateSkillCommand) *catalogmodel.Skill {
	content := skillContentFromCommand(cmd).Normalized()
	return &catalogmodel.Skill{
		ID:                     common.SkillID(content.ID),
		Name:                   content.Name,
		Version:                content.Version,
		Description:            content.Description,
		TriggerRules:           cloneStrings(content.TriggerRules),
		Instruction:            content.Instruction,
		ReferenceRefs:          cloneStrings(content.ReferenceRefs),
		RequiredToolKinds:      cloneStrings(content.RequiredToolKinds),
		RequiredMCPServerRefs:  cloneStrings(content.RequiredMCPServerRefs),
		RequiredCapabilityRefs: cloneStrings(content.RequiredCapabilityRefs),
		Constraints:            cloneStrings(content.Constraints),
		Provenance: workorchgovernancecontract.Provenance{
			Source: workorchgovernancecontract.SourceWorkOrchRegistry, Scope: workorchgovernancecontract.ScopeGlobal,
			ContentHash: workorchgovernancecontract.StableContentHash(content),
		},
	}
}

func skillContentFromCommand(cmd catalogevents.CreateSkillCommand) workorchgovernancecontract.Content {
	return workorchgovernancecontract.Content{
		ID: string(cmd.SkillID), Name: cmd.Name, Version: cmd.Version, Description: cmd.Description,
		TriggerRules: cloneStrings(cmd.TriggerRules), Instruction: cmd.Instruction, ReferenceRefs: cloneStrings(cmd.ReferenceRefs),
		RequiredToolKinds: cloneStrings(cmd.RequiredToolKinds), RequiredMCPServerRefs: cloneStrings(cmd.RequiredMCPServerRefs),
		RequiredCapabilityRefs: cloneStrings(cmd.RequiredCapabilityRefs), Constraints: cloneStrings(cmd.Constraints),
	}
}

func validateSkillContent(content workorchgovernancecontract.Content) error {
	return catalogmodel.ValidateContent(content)
}

func validatedRegistrySkill(item *catalogmodel.Skill) (*catalogmodel.Skill, error) {
	if item == nil {
		return nil, common.ErrInvalidArgument
	}
	content := item.Content().Normalized()
	if err := validateSkillContent(content); err != nil {
		return nil, common.ErrConflict
	}
	provenance := item.Provenance.Normalized()
	if err := provenance.Validate(); err != nil || provenance.Source != workorchgovernancecontract.SourceWorkOrchRegistry ||
		provenance.Scope != workorchgovernancecontract.ScopeGlobal || provenance.WorkspaceID != "" ||
		provenance.ContentHash != workorchgovernancecontract.StableContentHash(content) {
		return nil, common.ErrConflict
	}
	normalized := skillFromContent(content, provenance)
	if !sameStoredSkill(item, normalized) {
		return nil, common.ErrConflict
	}
	return normalized, nil
}

func skillFromContent(content workorchgovernancecontract.Content, provenance workorchgovernancecontract.Provenance) *catalogmodel.Skill {
	return &catalogmodel.Skill{
		ID: common.SkillID(content.ID), Name: content.Name, Version: content.Version, Description: content.Description,
		TriggerRules: cloneStrings(content.TriggerRules), Instruction: content.Instruction, ReferenceRefs: cloneStrings(content.ReferenceRefs),
		RequiredToolKinds: cloneStrings(content.RequiredToolKinds), RequiredMCPServerRefs: cloneStrings(content.RequiredMCPServerRefs),
		RequiredCapabilityRefs: cloneStrings(content.RequiredCapabilityRefs), Constraints: cloneStrings(content.Constraints), Provenance: provenance,
	}
}

func sameStoredSkill(left, right *catalogmodel.Skill) bool {
	if left == nil || right == nil || left.ID != right.ID || left.Name != right.Name || left.Version != right.Version ||
		left.Description != right.Description || left.Instruction != right.Instruction || !workorchgovernancecontract.SameProvenance(left.Provenance, right.Provenance) {
		return false
	}
	for idx, values := range [][]string{left.TriggerRules, left.ReferenceRefs, left.RequiredToolKinds, left.RequiredMCPServerRefs, left.RequiredCapabilityRefs, left.Constraints} {
		rightValues := [][]string{right.TriggerRules, right.ReferenceRefs, right.RequiredToolKinds, right.RequiredMCPServerRefs, right.RequiredCapabilityRefs, right.Constraints}[idx]
		if len(values) != len(rightValues) {
			return false
		}
		for valueIdx := range values {
			if values[valueIdx] != rightValues[valueIdx] {
				return false
			}
		}
	}
	return true
}

func normalizedSkillListLimit(value int) int {
	if value <= 0 {
		return modulecommon.SkillListDefaultLimit
	}
	if value > modulecommon.SkillListMaxLimit {
		return modulecommon.SkillListMaxLimit
	}
	return value
}

func hasBlank(values []string) bool {
	for _, value := range values {
		if strings.TrimSpace(value) == "" {
			return true
		}
	}
	return false
}

func cloneStrings(input []string) []string {
	if input == nil {
		return nil
	}
	return append([]string(nil), input...)
}
