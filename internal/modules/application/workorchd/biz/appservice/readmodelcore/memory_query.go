package readmodelcore

import (
	"strings"

	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/workorchprojectioncontract"
)

func MemoryRecallTraceOwnerQuery(query workorchprojectioncontract.MemoryRecallTraceQuery) workorchprojectioncontract.MemoryRecallTraceQuery {
	return query.Normalized()
}

func RunMemoryRecallTraceOwnerQuery(workspaceID common.WorkspaceID, runID common.RunID) workorchprojectioncontract.MemoryRecallTraceQuery {
	return workorchprojectioncontract.MemoryRecallTraceQuery{
		WorkspaceID: common.WorkspaceID(strings.TrimSpace(string(workspaceID))),
		RunID:       common.RunID(strings.TrimSpace(string(runID))),
	}
}
