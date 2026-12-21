package activationcore

import (
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/contextregistrycore"
	soulmodel "github.com/muidea/workorch/internal/modules/blocks/catalog/pkg/models"
)

func SoulContext(item *soulmodel.Soul) map[string]any {
	if item == nil {
		return nil
	}
	return map[string]any{
		"id":                   string(item.ID),
		"revision":             item.Revision,
		"contentHash":          item.ContentHash,
		"sourceProvenance":     item.SourceProvenance,
		"name":                 item.Name,
		"description":          item.Description,
		"businessDomains":      contextregistrycore.CloneStrings(item.BusinessDomains),
		"soulMd":               item.SoulMD,
		"allowedSkillRefs":     contextregistrycore.CloneStrings(item.AllowedSkillRefs),
		"allowedMCPServerRefs": contextregistrycore.CloneStrings(item.AllowedMCPServerRefs),
		"allowedToolKinds":     contextregistrycore.CloneStrings(item.AllowedToolKinds),
	}
}
