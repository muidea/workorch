package governancecore

import (
	"strings"

	governancemodel "github.com/muidea/workorch/internal/modules/kernel/governance/pkg/models"
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/governancesemantics"
	"github.com/muidea/workorch/internal/pkg/workorcheventpayload"
)

func NormalizeApprovalBatchAction(action string) (string, error) {
	semantic := governancesemantics.NormalizeApprovalAction(action, action, "")
	normalized := strings.TrimSpace(strings.ToLower(action))
	if normalized != "approve" && normalized != "reject" {
		normalized = semantic.Action
	}
	if normalized != "approve" && normalized != "reject" {
		return "", common.ErrInvalidArgument
	}
	return normalized, nil
}

func ValidateApprovalIDs(ids []string) error {
	if len(ids) == 0 {
		return common.ErrInvalidArgument
	}
	seen := make(map[string]struct{}, len(ids))
	for _, id := range ids {
		if strings.TrimSpace(id) == "" {
			return common.ErrInvalidArgument
		}
		if _, ok := seen[id]; ok {
			return common.ErrInvalidArgument
		}
		seen[id] = struct{}{}
	}
	return nil
}

func CloneApprovalPayload(input workorcheventpayload.Payload) workorcheventpayload.Payload {
	return input.Clone()
}

func EnsureApprovalWorkspaceScope(runtimeWorkspaceID common.WorkspaceID, item *governancemodel.Approval) error {
	if item == nil {
		return common.ErrNotFound
	}
	if runtimeWorkspaceID == "" || item.WorkspaceID == runtimeWorkspaceID {
		return nil
	}
	return common.ErrNotFound
}
