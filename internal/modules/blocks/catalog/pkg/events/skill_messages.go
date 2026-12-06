package events

import (
	catalogmodel "github.com/muidea/workorch/internal/modules/blocks/catalog/pkg/models"
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/eventcontract"
)

type CreateSkillCommand struct {
	SkillID                common.SkillID
	Name                   string
	Version                string
	Description            string
	TriggerRules           []string
	Instruction            string
	ReferenceRefs          []string
	RequiredToolKinds      []string
	RequiredMCPServerRefs  []string
	RequiredCapabilityRefs []string
	Constraints            []string
}

type GetSkillCommand struct {
	SkillID common.SkillID
}

type ListSkillsCommand struct {
	CursorAfterID common.SkillID
	Limit         int
}

type CreateSkillResult struct {
	Skill *catalogmodel.Skill
}

func (r CreateSkillResult) Clone() CreateSkillResult {
	return CreateSkillResult{Skill: catalogmodel.CloneSkill(r.Skill)}
}

type GetSkillResult struct {
	Skill *catalogmodel.Skill
}

func (r GetSkillResult) Clone() GetSkillResult {
	return GetSkillResult{Skill: catalogmodel.CloneSkill(r.Skill)}
}

type ListSkillsResult struct {
	Skills     []*catalogmodel.Skill
	NextCursor common.SkillID
}

func (r ListSkillsResult) Clone() ListSkillsResult {
	return ListSkillsResult{Skills: catalogmodel.CloneSkills(r.Skills), NextCursor: r.NextCursor}
}

func skillMessageContracts() []eventcontract.MessageContract {
	return []eventcontract.MessageContract{
		eventcontract.CommandTopic[ObserveRegistryCatalogCommand, ObserveRegistryCatalogResult](contractOwner, definitionPackage, eventcontract.CommandClassRead, eventcontract.LanePolicyQuery, TopicObserveRegistryCatalog).MessageContract(),
		eventcontract.CommandTopic[CreateSkillCommand, CreateSkillResult](contractOwner, definitionPackage, eventcontract.CommandClassWrite, eventcontract.LanePolicyState, TopicSkillCommandCreate).MessageContract(),
	}
}
