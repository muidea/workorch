package contextregistrycore

import (
	catalogmodel "github.com/muidea/workorch/internal/modules/blocks/catalog/pkg/models"
	"github.com/muidea/workorch/internal/pkg/workorchdefinitioncontract"
)

func MapSoul(item *catalogmodel.Soul) workorchdefinitioncontract.Soul {
	if item == nil {
		return workorchdefinitioncontract.Soul{}
	}
	return workorchdefinitioncontract.Soul{
		ID:                          string(item.ID),
		Revision:                    item.Revision,
		ContentHash:                 item.ContentHash,
		SourceProvenance:            item.SourceProvenance,
		Name:                        item.Name,
		Description:                 item.Description,
		BusinessDomains:             CloneStrings(item.BusinessDomains),
		SoulMD:                      item.SoulMD,
		AllowedSkillRefs:            CloneStrings(item.AllowedSkillRefs),
		AllowedMCPServerRefs:        CloneStrings(item.AllowedMCPServerRefs),
		AllowedCapabilityRefs:       CloneStrings(item.AllowedCapabilityRefs),
		AllowedCapabilityCategories: CloneStrings(item.AllowedCapabilityCategories),
		AllowedToolKinds:            CloneStrings(item.AllowedToolKinds),
	}
}

func MapRepositorySkill(item *catalogmodel.Skill) workorchdefinitioncontract.Skill {
	if item == nil {
		return workorchdefinitioncontract.Skill{}
	}
	return workorchdefinitioncontract.Skill{
		ID:                     string(item.ID),
		Name:                   item.Name,
		Version:                item.Version,
		Description:            item.Description,
		TriggerRules:           CloneStrings(item.TriggerRules),
		Instruction:            item.Instruction,
		ReferenceRefs:          CloneStrings(item.ReferenceRefs),
		RequiredToolKinds:      CloneStrings(item.RequiredToolKinds),
		RequiredMCPServerRefs:  CloneStrings(item.RequiredMCPServerRefs),
		RequiredCapabilityRefs: CloneStrings(item.RequiredCapabilityRefs),
		Constraints:            CloneStrings(item.Constraints),
		Source:                 item.Provenance.Source,
		Scope:                  item.Provenance.Scope,
		WorkspaceID:            string(item.Provenance.WorkspaceID),
		ContentHash:            item.Provenance.ContentHash,
		ManagedBy:              SkillManagedBy,
		SourceSkillID:          string(item.ID),
	}
}
