package readmodelprojection

import (
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/readmodelcore"
	"github.com/muidea/workorch/internal/pkg/workorchprojectioncontract"
)

func mapClosureTraces(_ readmodelcore.RunSnapshotState) []workorchprojectioncontract.ClosureTrace {
	return make([]workorchprojectioncontract.ClosureTrace, 0)
}
