package governance

import (
	"context"
	"errors"
	"testing"

	governanceevents "github.com/muidea/workorch/internal/modules/kernel/governance/pkg/events"
	governancemodel "github.com/muidea/workorch/internal/modules/kernel/governance/pkg/models"
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/repository"
	"github.com/muidea/workorch/internal/pkg/workorchprojectioncontract"
)

type countingGovernanceTraceQueryRepository struct {
	repository.AutoGovernanceTraceRepository
	lists int
	query workorchprojectioncontract.AutoGovernanceTraceQuery
}

func (r *countingGovernanceTraceQueryRepository) List(_ context.Context, query workorchprojectioncontract.AutoGovernanceTraceQuery) ([]*governancemodel.AutoGovernanceTrace, error) {
	r.lists++
	r.query = query
	return nil, nil
}

func TestGovernanceTraceQueryAdmissionFailsBeforeOwnerRepositoryIO(t *testing.T) {
	for name, query := range map[string]workorchprojectioncontract.AutoGovernanceTraceQuery{
		"empty workspace": {},
		"zero limit":      {WorkspaceID: "workspace-1"},
		"oversized limit": {WorkspaceID: "workspace-1", Limit: governanceevents.MaxAutoGovernanceTraceQueryLimit + 1},
		"whitespace id":   {WorkspaceID: " workspace-1 ", Limit: 10},
	} {
		t.Run(name, func(t *testing.T) {
			repository := &countingGovernanceTraceQueryRepository{}
			service := &Biz{traces: repository}
			if _, err := service.ReadView().ListAutoGovernanceTraces(context.Background(), query); !errors.Is(err, common.ErrInvalidArgument) {
				t.Fatalf("error = %v, want invalid argument", err)
			}
			if repository.lists != 0 {
				t.Fatalf("repository List calls = %d, want zero", repository.lists)
			}
		})
	}
}

func TestGovernanceTraceQueryBoundedReadViewReachesOwnerRead(t *testing.T) {
	repository := &countingGovernanceTraceQueryRepository{}
	service := &Biz{traces: repository}
	query := workorchprojectioncontract.AutoGovernanceTraceQuery{
		WorkspaceID: "workspace-1", RunID: "run-1", ItemType: "decision", Limit: 10,
	}
	if _, err := service.ReadView().ListAutoGovernanceTraces(context.Background(), query); err != nil {
		t.Fatal(err)
	}
	if repository.lists != 1 || repository.query != query {
		t.Fatalf("repository calls=%d query=%+v, want one exact bounded query", repository.lists, repository.query)
	}
}
