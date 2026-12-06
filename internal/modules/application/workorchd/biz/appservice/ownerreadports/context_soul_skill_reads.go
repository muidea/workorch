package ownerreadports

import (
	"context"

	magicevent "github.com/muidea/magicCommon/event"
	catalogmodel "github.com/muidea/workorch/internal/modules/blocks/catalog/pkg/models"
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/workorchdeps"
	"github.com/muidea/workorch/internal/pkg/workorchprojectioncontract"
)

func ReadSoulByOwnerCommand(ctx context.Context, hub magicevent.Hub, soulID common.SoulID) (*catalogmodel.Soul, error) {
	if hub == nil || soulID == "" {
		return nil, common.ErrInvalidArgument
	}
	views, err := workorchdeps.ResolveDisplayReadViews(hub, workorchdeps.ConsumerWorkorchD)
	if err != nil {
		return nil, err
	}
	if views.Catalog == nil {
		return nil, common.ErrNotFound
	}
	item, err := views.Catalog.GetSoul(ctx, soulID)
	if err != nil {
		return nil, err
	}
	return soulModelFromRecord(item), nil
}

func ReadSkillByOwnerCommand(ctx context.Context, hub magicevent.Hub, skillID common.SkillID) (*catalogmodel.Skill, error) {
	if hub == nil || skillID == "" {
		return nil, common.ErrInvalidArgument
	}
	views, err := workorchdeps.ResolveDisplayReadViews(hub, workorchdeps.ConsumerWorkorchD)
	if err != nil {
		return nil, err
	}
	if views.Catalog == nil {
		return nil, common.ErrNotFound
	}
	item, err := views.Catalog.GetSkill(ctx, skillID)
	if err != nil {
		return nil, err
	}
	return skillModelFromRecord(item), nil
}

func ListSkillsByOwnerCommand(ctx context.Context, hub magicevent.Hub) ([]*catalogmodel.Skill, error) {
	if hub == nil {
		return nil, common.ErrInvalidArgument
	}
	views, err := workorchdeps.ResolveDisplayReadViews(hub, workorchdeps.ConsumerWorkorchD)
	if err != nil {
		return nil, err
	}
	if views.Catalog == nil {
		return nil, common.ErrNotFound
	}
	items, err := views.Catalog.ListSkills(ctx)
	if err != nil {
		return nil, err
	}
	ret := make([]*catalogmodel.Skill, 0, len(items))
	for _, item := range items {
		ret = append(ret, skillModelFromRecord(item))
	}
	return ret, nil
}

func soulModelFromRecord(item workorchprojectioncontract.SoulRecord) *catalogmodel.Soul {
	cloned := item.Clone()
	return &catalogmodel.Soul{
		ID:                          cloned.ID,
		Revision:                    cloned.Revision,
		ContentHash:                 cloned.ContentHash,
		SourceProvenance:            cloned.SourceProvenance,
		Name:                        cloned.Name,
		Description:                 cloned.Description,
		BusinessDomains:             cloned.BusinessDomains,
		SoulMD:                      cloned.SoulMD,
		AllowedSkillRefs:            cloned.AllowedSkillRefs,
		AllowedMCPServerRefs:        cloned.AllowedMCPServerRefs,
		AllowedCapabilityRefs:       cloned.AllowedCapabilityRefs,
		AllowedCapabilityCategories: cloned.AllowedCapabilityCategories,
		AllowedToolKinds:            cloned.AllowedToolKinds,
	}
}

func skillModelFromRecord(item workorchprojectioncontract.SkillRecord) *catalogmodel.Skill {
	cloned := item.Clone()
	return &catalogmodel.Skill{
		ID:                     cloned.ID,
		Name:                   cloned.Name,
		Version:                cloned.Version,
		Description:            cloned.Description,
		TriggerRules:           cloned.TriggerRules,
		Instruction:            cloned.Instruction,
		ReferenceRefs:          cloned.ReferenceRefs,
		RequiredToolKinds:      cloned.RequiredToolKinds,
		RequiredMCPServerRefs:  cloned.RequiredMCPServerRefs,
		RequiredCapabilityRefs: cloned.RequiredCapabilityRefs,
		Constraints:            cloned.Constraints,
		Provenance:             cloned.Provenance,
	}
}
