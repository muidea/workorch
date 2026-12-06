package events

import (
	catalogmodel "github.com/muidea/workorch/internal/modules/blocks/catalog/pkg/models"
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/eventcontract"
)

type CreateSoulCommand struct {
	SoulID                      common.SoulID
	Name                        string
	Description                 string
	BusinessDomains             []string
	SoulMD                      string
	AllowedSkillRefs            []string
	AllowedMCPServerRefs        []string
	AllowedCapabilityRefs       []string
	AllowedCapabilityCategories []string
	AllowedToolKinds            []string
}

type UpdateSoulCommand CreateSoulCommand

type DeleteSoulCommand struct {
	SoulID common.SoulID
}

type ValidateCapabilitySelectionCommand struct {
	SoulID               common.SoulID
	SkillRefs            []string
	MCPServerRefs        []string
	CapabilityRefs       []string
	CapabilityCategories []string
	ToolKinds            []string
}

type GetSoulCommand struct {
	SoulID common.SoulID
}

type ListSoulsCommand struct {
	CursorAfterID common.SoulID
	Limit         int
}

type EnsureSoulDefaultsCommand struct{}

type EnsureSoulDefaultsResult struct {
	Ensured bool
}

type CreateSoulResult struct {
	Soul *catalogmodel.Soul
}

func (r CreateSoulResult) Clone() CreateSoulResult {
	return CreateSoulResult{Soul: catalogmodel.CloneSoul(r.Soul)}
}

type GetSoulResult struct {
	Soul *catalogmodel.Soul
}

func (r GetSoulResult) Clone() GetSoulResult {
	return GetSoulResult{Soul: catalogmodel.CloneSoul(r.Soul)}
}

type ListSoulsResult struct {
	Souls      []*catalogmodel.Soul
	NextCursor common.SoulID
}

func (r ListSoulsResult) Clone() ListSoulsResult {
	return ListSoulsResult{Souls: catalogmodel.CloneSouls(r.Souls), NextCursor: r.NextCursor}
}

type UpdateSoulResult struct {
	Soul *catalogmodel.Soul
}

func (r UpdateSoulResult) Clone() UpdateSoulResult {
	return UpdateSoulResult{Soul: catalogmodel.CloneSoul(r.Soul)}
}

type DeleteSoulResult struct {
	SoulID  common.SoulID
	Deleted bool
}

type ValidateCapabilitySelectionResult struct {
	SoulID    common.SoulID
	Validated bool
}

func soulMessageContracts() []eventcontract.MessageContract {
	var ret []eventcontract.MessageContract
	for _, topic := range []string{
		TopicSoulCommandCreate,
		TopicSoulCommandUpdate,
		TopicSoulCommandDelete,
		TopicSoulCommandValidateCapability,
		TopicSoulCommandEnsureDefaults,
	} {
		class := eventcontract.CommandClassWrite
		lane := eventcontract.LanePolicyState
		if topic == TopicSoulCommandValidateCapability {
			class = eventcontract.CommandClassRead
			lane = eventcontract.LanePolicyQuery
		}
		switch topic {
		case TopicSoulCommandCreate:
			ret = append(ret, eventcontract.CommandTopic[CreateSoulCommand, CreateSoulResult](contractOwner, definitionPackage, class, lane, topic).MessageContract())
		case TopicSoulCommandUpdate:
			ret = append(ret, eventcontract.CommandTopic[UpdateSoulCommand, UpdateSoulResult](contractOwner, definitionPackage, class, lane, topic).MessageContract())
		case TopicSoulCommandDelete:
			ret = append(ret, eventcontract.CommandTopic[DeleteSoulCommand, DeleteSoulResult](contractOwner, definitionPackage, class, lane, topic).MessageContract())
		case TopicSoulCommandValidateCapability:
			ret = append(ret, eventcontract.CommandTopic[ValidateCapabilitySelectionCommand, ValidateCapabilitySelectionResult](contractOwner, definitionPackage, class, lane, topic).MessageContract())
		case TopicSoulCommandEnsureDefaults:
			ret = append(ret, eventcontract.CommandTopic[EnsureSoulDefaultsCommand, EnsureSoulDefaultsResult](contractOwner, definitionPackage, class, lane, topic).MessageContract())
		}
	}
	return ret
}
