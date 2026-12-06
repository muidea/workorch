package ownerreadports

import (
	"context"

	magicevent "github.com/muidea/magicCommon/event"
	governancemodel "github.com/muidea/workorch/internal/modules/kernel/governance/pkg/models"
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/workorchdeps"
	"github.com/muidea/workorch/internal/pkg/workorchprojectioncontract"
)

func ListAutoGovernanceTracesByOwnerCommand(ctx context.Context, hub magicevent.Hub, query workorchprojectioncontract.AutoGovernanceTraceQuery) ([]*governancemodel.AutoGovernanceTrace, error) {
	if hub == nil {
		return nil, common.ErrInvalidArgument
	}
	views, err := workorchdeps.ResolveDisplayReadViews(hub, workorchdeps.ConsumerWorkorchD)
	if err != nil {
		return nil, err
	}
	if views.Governance == nil {
		return nil, common.ErrNotFound
	}
	records, err := views.Governance.ListAutoGovernanceTraces(ctx, query)
	if err != nil {
		return nil, err
	}
	ret := make([]*governancemodel.AutoGovernanceTrace, 0, len(records))
	for _, record := range records {
		ret = append(ret, autoGovernanceTraceModelFromRecord(record))
	}
	return ret, nil
}

func autoGovernanceTraceModelFromRecord(record workorchprojectioncontract.AutoGovernanceTraceRecord) *governancemodel.AutoGovernanceTrace {
	cloned := record.Clone()
	return &governancemodel.AutoGovernanceTrace{
		ID:                 cloned.ID,
		WorkspaceID:        cloned.WorkspaceID,
		RunID:              cloned.RunID,
		StepID:             cloned.StepID,
		ItemType:           cloned.ItemType,
		ItemID:             cloned.ItemID,
		Action:             cloned.Action,
		RiskLevel:          cloned.RiskLevel,
		Confidence:         cloned.Confidence,
		PolicyMatched:      cloned.PolicyMatched,
		PolicyBlocked:      cloned.PolicyBlocked,
		BudgetBefore:       cloned.BudgetBefore,
		BudgetAfter:        cloned.BudgetAfter,
		Reason:             cloned.Reason,
		EvidenceRefs:       cloned.EvidenceRefs,
		PromptFingerprint:  cloned.PromptFingerprint,
		LLMProviderID:      cloned.LLMProviderID,
		LLMModel:           cloned.LLMModel,
		LLMDecisionPreview: cloned.LLMDecisionPreview,
		Status:             governancemodel.AutoGovernanceTraceState(cloned.Status),
		OccurredAt:         cloned.OccurredAt,
	}
}
