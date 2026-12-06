package eventstream

import (
	"testing"

	governanceevents "github.com/muidea/workorch/internal/modules/kernel/governance/pkg/events"
	governancemodel "github.com/muidea/workorch/internal/modules/kernel/governance/pkg/models"
	"github.com/muidea/workorch/internal/pkg/common"
)

func TestContractChangeRegistrationRejectsOrdinaryNotifications(t *testing.T) {
	for _, runID := range []common.RunID{"", "run"} {
		data := governanceevents.TicketChangedData{NotificationID: "notification", TicketID: "ticket", WorkspaceID: "workspace", RunID: runID, DecisionKind: governancemodel.ContractChangeDecisionKind, State: common.DecisionTicketStateOpen}
		if validTicketCreatedData(data) {
			t.Fatal("登记被接受为普通created通知")
		}
		data.State = common.DecisionTicketStateResolved
		if validTicketResolvedData(governanceevents.TicketResolvedData{NotificationID: "resolved", Ticket: data, ResolutionID: "resolution", ResolutionType: "replan"}) {
			t.Fatal("登记被接受为普通resolved通知")
		}
	}
}
