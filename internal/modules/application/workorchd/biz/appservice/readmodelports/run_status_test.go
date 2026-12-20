package readmodelports

import (
	"context"
	"testing"

	runmodel "github.com/muidea/workorch/internal/modules/blocks/run/pkg/models"
	governancemodel "github.com/muidea/workorch/internal/modules/kernel/governance/pkg/models"
	"github.com/muidea/workorch/internal/pkg/common"
)

func TestRunStatusCountsGovernanceItems(t *testing.T) {
	t.Parallel()

	run := &runmodel.Run{
		ID:               "run-status",
		WorkspaceID:      "ws-status",
		State:            common.RunStateBlockedOnDecision,
		BlockingTicketID: "ticket-blocking",
	}
	tickets := []*governancemodel.Ticket{
		{ID: "ticket-blocking", WorkspaceID: run.WorkspaceID, RunID: run.ID, StepID: "step-blocking"},
	}

	got, err := RunStatus(context.Background(), RunStatusReaders{
		Runs:      fakeRunStatusRunReader{items: []*runmodel.Run{run}},
		Tickets:   fakeTicketReader{items: tickets},
		Approvals: fakeApprovalListReader{},
	}, run.ID)
	if err != nil {
		t.Fatalf("RunStatus: %v", err)
	}
	if got.ID != string(run.ID) || got.State != string(common.RunStateBlockedOnDecision) {
		t.Fatalf("status = %+v, want blocked run", got)
	}
	if got.DecisionCount != 1 || got.ApprovalCount != 0 {
		t.Fatalf("counts = decisions:%d approvals:%d, want 1/0", got.DecisionCount, got.ApprovalCount)
	}
}

type fakeRunStatusRunReader struct {
	items []*runmodel.Run
}

func (f fakeRunStatusRunReader) Get(_ context.Context, id common.RunID) (*runmodel.Run, error) {
	for _, item := range f.items {
		if item != nil && item.ID == id {
			return item, nil
		}
	}
	return nil, common.ErrNotFound
}

func (f fakeRunStatusRunReader) GetByWorkspaceID(_ context.Context, workspaceID common.WorkspaceID, id common.RunID) (*runmodel.Run, error) {
	for _, item := range f.items {
		if item != nil && item.WorkspaceID == workspaceID && item.ID == id {
			return item, nil
		}
	}
	return nil, common.ErrNotFound
}

func (f fakeRunStatusRunReader) List(context.Context) ([]*runmodel.Run, error) {
	return append([]*runmodel.Run(nil), f.items...), nil
}

func (f fakeRunStatusRunReader) ListByWorkspaceID(_ context.Context, workspaceID common.WorkspaceID) ([]*runmodel.Run, error) {
	ret := make([]*runmodel.Run, 0, len(f.items))
	for _, item := range f.items {
		if item != nil && item.WorkspaceID == workspaceID {
			ret = append(ret, item)
		}
	}
	return ret, nil
}

func (f fakeRunStatusRunReader) ListCompact(ctx context.Context) ([]runmodel.RunInventoryItem, error) {
	items, err := f.List(ctx)
	return testRunInventory(items), err
}

func (f fakeRunStatusRunReader) ListCompactByWorkspaceID(ctx context.Context, workspaceID common.WorkspaceID) ([]runmodel.RunInventoryItem, error) {
	items, err := f.ListByWorkspaceID(ctx, workspaceID)
	return testRunInventory(items), err
}

type snapshotInventoryOnlyRunReader struct {
	fakeRunStatusRunReader
	calls int
}

func (r *snapshotInventoryOnlyRunReader) ListByWorkspaceID(context.Context, common.WorkspaceID) ([]*runmodel.Run, error) {
	panic("snapshot base must not read historical Runtime aggregates")
}
func (r *snapshotInventoryOnlyRunReader) ListCompactByWorkspaceID(_ context.Context, id common.WorkspaceID) ([]runmodel.RunInventoryItem, error) {
	r.calls++
	return []runmodel.RunInventoryItem{{ID: "selected", WorkspaceID: id, WorkspaceRunGeneration: 3, TerminalResultID: "result", State: common.RunStateFailed}}, nil
}
func TestWorkspaceSnapshotBaseUsesScopedRunInventory(t *testing.T) {
	r := &snapshotInventoryOnlyRunReader{}
	var models workspaceSnapshotModels
	tasks := workspaceSnapshotBaseLoadTasks(context.Background(), WorkspaceSnapshotReaders{Runs: r}, "ws", nil, workspaceSnapshotLoadOptions{}, &models)
	if err := tasks[0](); err != nil {
		t.Fatal(err)
	}
	if r.calls != 1 || len(models.Runs) != 1 || models.Runs[0].WorkspaceID != "ws" || models.Runs[0].TerminalResultID != "result" || models.Runs[0].WorkspaceRunGeneration != 3 {
		t.Fatalf("snapshot inventory: %+v", models.Runs)
	}
}
