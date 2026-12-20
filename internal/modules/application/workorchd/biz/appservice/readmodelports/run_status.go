package readmodelports

import (
	"context"

	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/readmodelcore"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/readmodelprojection"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/runtimecore"
	runmodel "github.com/muidea/workorch/internal/modules/blocks/run/pkg/models"
	governancemodel "github.com/muidea/workorch/internal/modules/kernel/governance/pkg/models"
	"github.com/muidea/workorch/internal/pkg/common"
	projectioncontract "github.com/muidea/workorch/internal/pkg/workorchprojectioncontract"
)

// source: run_status.go

type RunStatusReaders struct {
	Runs      readmodelcore.RunReader
	Tickets   readmodelcore.DecisionTicketReader
	Approvals readmodelcore.ApprovalReader
}

func RunStatus(ctx context.Context, readers RunStatusReaders, runID common.RunID) (projectioncontract.RunStatus, error) {
	item, err := readmodelcore.GetRunFromReader(ctx, readers.Runs, runID)
	if err != nil {
		return projectioncontract.RunStatus{}, err
	}
	ctx = common.ContextWithRuntimeWorkspaceID(ctx, item.WorkspaceID)
	related, err := loadRunStatusRelatedModels(ctx, readers, item)
	if err != nil {
		return projectioncontract.RunStatus{}, err
	}
	return projectRunStatus(item, related), nil
}

// source: run_status_models.go

type runStatusRelatedModels struct {
	decisions []*governancemodel.Ticket
	approvals []*governancemodel.Approval
}

func loadRunStatusRelatedModels(ctx context.Context, readers RunStatusReaders, run *runmodel.Run) (runStatusRelatedModels, error) {
	var related runStatusRelatedModels
	ctx = common.ContextWithRuntimeWorkspaceID(ctx, run.WorkspaceID)
	err := readmodelcore.RunTasks(
		func() error {
			if readers.Tickets == nil {
				return nil
			}
			var err error
			related.decisions, err = readers.Tickets.ListByRunID(ctx, run.ID)
			return err
		},
		func() error {
			if readers.Approvals == nil {
				return nil
			}
			var err error
			related.approvals, err = readers.Approvals.ListByRunID(ctx, run.ID)
			return err
		},
	)
	if err != nil {
		return runStatusRelatedModels{}, err
	}
	return related, nil
}

// source: run_status_projection.go

func projectRunStatus(item *runmodel.Run, related runStatusRelatedModels) projectioncontract.RunStatus {
	// StepCount uses dispatch/operation units only. Candidate attempts are not steps.
	stepCount := 0
	if item.RuntimeState != nil {
		stepCount = len(item.RuntimeState.CompletedDispatches)
		if item.RuntimeState.ActiveDispatch != nil {
			stepCount++
		}
	}
	ret := projectioncontract.RunStatus{
		ID:                 string(item.ID),
		WorkspaceID:        string(item.WorkspaceID),
		State:              string(item.State),
		StepCount:          stepCount,
		DecisionCount:      len(related.decisions),
		ApprovalCount:      len(related.approvals),
		BlockingTicketID:   string(item.BlockingTicketID),
		BlockingApprovalID: string(item.BlockingApprovalID),
		FailureReason:      item.FailureReason,
	}
	runView := runtimecore.MapRun(item)
	ret.Acceptance = readmodelprojection.RunProjection().Acceptance(item)
	ret.ConvergenceStatus = readmodelprojection.RunProjection().Convergence(readmodelcore.RunSnapshotState{
		Run:        runView,
		Acceptance: ret.Acceptance,
	})
	if ret.ConvergenceStatus == nil {
		ret.ConvergenceStatus = &projectioncontract.ConvergenceStatus{
			WorkspaceID: string(item.WorkspaceID),
			RunID:       string(item.ID),
			RunState:    string(item.State),
		}
	}
	return ret
}
