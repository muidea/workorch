package events

import (
	"testing"

	governancemodel "github.com/muidea/workorch/internal/modules/kernel/governance/pkg/models"
	"github.com/muidea/workorch/internal/pkg/workorcheventpayload"
)

func TestListApprovalsResultCloneBoundaryUsesDetachedOwnerState(t *testing.T) {
	item := &governancemodel.Approval{Context: workorcheventpayload.New(workorcheventpayload.StringField("key", "owner"))}
	cloned := ListApprovalsResult{Approvals: []*governancemodel.Approval{governancemodel.CloneApproval(item)}}
	item.Context = workorcheventpayload.New(workorcheventpayload.StringField("key", "mutated"))
	value, _ := cloned.Approvals[0].Context.String("key")
	if value != "owner" {
		t.Fatalf("cloned approval context = %q", value)
	}
}
