package governanceports

import (
	"testing"

	governancemodel "github.com/muidea/workorch/internal/modules/kernel/governance/pkg/models"
)

func TestContractChangeCannotUseOrdinaryDecisionAdmission(t *testing.T) {
	for _, ticket := range []*governancemodel.Ticket{
		{DecisionKind: governancemodel.ContractChangeDecisionKind},
		{DecisionKind: "replan", ContractChangeRevisions: []governancemodel.ContractChangeRevision{}},
	} {
		if !definitionDecisionUsesDedicatedAdmission(ticket) {
			t.Fatal("合同变更材料降级为普通决议")
		}
	}
}
