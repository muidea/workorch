package readmodelprojection

import (
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/definitioncore"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/readmodelcore"
	workspacemodel "github.com/muidea/workorch/internal/modules/kernel/workspace/pkg/models"
	"github.com/muidea/workorch/internal/pkg/workorchdefinitioncontract"
)

func addActivationDefinitions(snapshot *readmodelcore.WorkspaceSnapshotState, goal *workspacemodel.Goal, dod *workspacemodel.DoD) {
	if snapshot == nil {
		return
	}
	if goal != nil {
		snapshot.Goals = []workorchdefinitioncontract.Goal{definitioncore.MapGoal(goal)}
	}
	if dod != nil {
		snapshot.DoDs = []workorchdefinitioncontract.DoD{definitioncore.MapDoD(dod)}
	}
}
