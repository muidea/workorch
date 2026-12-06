package contextregistrycore

import (
	catalogmodel "github.com/muidea/workorch/internal/modules/blocks/catalog/pkg/models"
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/workorchdefinitioncontract"
)

func SoulFromPayload(payload map[string]any, key string) (workorchdefinitioncontract.Soul, error) {
	item, ok := payload[key].(*catalogmodel.Soul)
	if !ok {
		return workorchdefinitioncontract.Soul{}, common.ErrInvalidArgument
	}
	return MapSoul(item), nil
}

func SoulsFromPayload(payload map[string]any, key string) ([]workorchdefinitioncontract.Soul, error) {
	items, ok := payload[key].([]*catalogmodel.Soul)
	if !ok {
		return nil, common.ErrInvalidArgument
	}
	ret := make([]workorchdefinitioncontract.Soul, 0, len(items))
	for _, item := range items {
		ret = append(ret, MapSoul(item))
	}
	return ret, nil
}

func SkillFromPayload(payload map[string]any, key string) (workorchdefinitioncontract.Skill, error) {
	item, ok := payload[key].(*catalogmodel.Skill)
	if !ok {
		return workorchdefinitioncontract.Skill{}, common.ErrInvalidArgument
	}
	return MapRepositorySkill(item), nil
}

func SkillsFromPayload(payload map[string]any, key string) ([]workorchdefinitioncontract.Skill, error) {
	items, ok := payload[key].([]*catalogmodel.Skill)
	if !ok {
		return nil, common.ErrInvalidArgument
	}
	ret := make([]workorchdefinitioncontract.Skill, 0, len(items))
	for _, item := range items {
		ret = append(ret, MapRepositorySkill(item))
	}
	return ret, nil
}
