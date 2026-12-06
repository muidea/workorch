package readmodelprojection

import (
	"testing"

	governancemodel "github.com/muidea/workorch/internal/modules/kernel/governance/pkg/models"
	"github.com/muidea/workorch/internal/pkg/common"
)

func TestGovernanceStepIDs(t *testing.T) {
	t.Parallel()

	if got := decisionStepID(nil); got != "" {
		t.Fatalf("nil decision step ID = %q, want empty", got)
	}
	if got := approvalStepID(nil); got != "" {
		t.Fatalf("nil approval step ID = %q, want empty", got)
	}

	if got := decisionStepID(&governancemodel.Ticket{StepID: common.StepID("step-decision")}); got != "step-decision" {
		t.Fatalf("decision step ID = %q, want step-decision", got)
	}
	if got := approvalStepID(&governancemodel.Approval{StepID: common.StepID("step-approval")}); got != "step-approval" {
		t.Fatalf("approval step ID = %q, want step-approval", got)
	}
}
