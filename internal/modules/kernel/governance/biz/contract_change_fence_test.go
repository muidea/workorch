package governance

import (
	"context"
	"errors"
	"reflect"
	"testing"

	magicevent "github.com/muidea/magicCommon/event"
	governanceevents "github.com/muidea/workorch/internal/modules/kernel/governance/pkg/events"
	governancemodel "github.com/muidea/workorch/internal/modules/kernel/governance/pkg/models"
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/repository/memory"
)

func TestContractChangeOrphanResolutionRejectsWithoutMutation(t *testing.T) {
	cmd := contractChangeCommandForTest()
	ctx := common.ContextWithRuntimeWorkspaceID(context.Background(), cmd.Proposal.WorkspaceID)
	repos := memory.NewDecisionOwnerRepositorySet()
	hub := magicevent.NewHub(32)
	t.Cleanup(func() { hub.Terminate(context.Background()) })
	owner, err := newDecisionTestBiz(hub, nil, repos.OwnerRepositories(), hub)
	if err != nil {
		t.Fatal(err)
	}
	if err := owner.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := owner.Teardown(context.Background()); err != nil {
			t.Error(err)
		}
	})
	if _, err := sendDecisionOwnerContractCommand(ctx, hub, governanceevents.TopicRegisterContractChangeProposal, workspaceDefinitionClarificationSource, cmd); err != nil {
		t.Fatal(err)
	}
	before, err := repos.Tickets.Get(ctx, cmd.TicketID)
	if err != nil {
		t.Fatal(err)
	}
	if err := repos.Resolutions.Create(ctx, &governancemodel.Resolution{ID: "orphan", TicketID: cmd.TicketID, Type: "replan"}); err != nil {
		t.Fatal(err)
	}
	if _, err := sendDecisionOwnerContractCommand(ctx, hub, governanceevents.TopicRegisterContractChangeProposal, workspaceDefinitionClarificationSource, cmd); !errors.Is(err, common.ErrConflict) {
		t.Fatalf("orphan-resolution=%v", err)
	}
	after, err := repos.Tickets.Get(ctx, cmd.TicketID)
	if err != nil || !reflect.DeepEqual(before, after) {
		t.Fatalf("拒绝仍改票据=%v", err)
	}
}
