package readmodelports

import (
	"context"

	magicevent "github.com/muidea/magicCommon/event"
	mcpmodel "github.com/muidea/workorch/internal/modules/blocks/catalog/pkg/models"
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/workorchdeps"
)

type MCPCapabilityReader struct {
	Hub magicevent.Hub
}

func (r MCPCapabilityReader) List(ctx context.Context) ([]*mcpmodel.Capability, error) {
	if r.Hub == nil {
		return nil, common.ErrInvalidArgument
	}
	views, err := workorchdeps.ResolveDisplayReadViews(r.Hub, workorchdeps.ConsumerWorkorchD)
	if err != nil {
		return nil, err
	}
	if views.Catalog == nil {
		return nil, common.ErrNotFound
	}
	records, err := views.Catalog.ListMCPCapabilities(ctx)
	if err != nil {
		return nil, err
	}
	ret := make([]*mcpmodel.Capability, 0, len(records))
	for _, record := range records {
		cloned := record.Clone()
		ret = append(ret, &mcpmodel.Capability{
			ID:                           cloned.ID,
			ServerID:                     cloned.ServerID,
			Kind:                         cloned.Kind,
			Name:                         cloned.Name,
			DisplayName:                  cloned.DisplayName,
			Description:                  cloned.Description,
			Category:                     cloned.Category,
			Tags:                         cloned.Tags,
			UsageHint:                    cloned.UsageHint,
			InputSummary:                 cloned.InputSummary,
			OutputSummary:                cloned.OutputSummary,
			StageHints:                   cloned.StageHints,
			RiskLevel:                    cloned.RiskLevel,
			EffectScope:                  cloned.EffectScope,
			IdempotencyClass:             cloned.IdempotencyClass,
			ValidationProofApplicability: cloned.ValidationProofApplicability,
			Schema:                       cloned.Schema,
			URI:                          cloned.URI,
			Enabled:                      cloned.Enabled,
			ApprovalPolicy:               cloned.ApprovalPolicy,
			Source:                       cloned.Source,
			SourceRef:                    cloned.SourceRef,
			Revision:                     cloned.Revision,
		})
	}
	return ret, nil
}
