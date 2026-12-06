package governancecore

import (
	"context"

	governancemodel "github.com/muidea/workorch/internal/modules/kernel/governance/pkg/models"
	"github.com/muidea/workorch/internal/pkg/workorchprojectioncontract"
)

type AutoGovernanceTraceReader interface {
	List(context.Context, workorchprojectioncontract.AutoGovernanceTraceQuery) ([]*governancemodel.AutoGovernanceTrace, error)
}
