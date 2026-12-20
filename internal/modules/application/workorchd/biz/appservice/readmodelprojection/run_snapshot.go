package readmodelprojection

import (
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/readmodelcore"
	"github.com/muidea/workorch/internal/modules/application/workorchd/pkg/observed"
)

func runSnapshotFromModels(input RunSnapshotModelInput) readmodelcore.RunSnapshotState {
	observedItems := observed.BuildWorkorchSnapshot(
		input.Workspace,
		input.Run,
		input.SelectedTicket,
		input.SelectedResolution,
		input.SelectedApproval,
		input.PublishedEvents,
	)
	ret := baseRunSnapshotFromModels(input, nil, nil)
	applyRunSnapshotDerivedReadModels(&ret, input, nil, observedItems)
	applyRunSnapshotGovernanceProjection(&ret)
	return ret
}
