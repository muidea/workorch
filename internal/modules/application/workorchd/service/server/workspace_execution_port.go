package server

import (
	"context"

	workorchdevents "github.com/muidea/workorch/internal/modules/application/workorchd/pkg/events"
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/workorchdefinitioncontract"
)

// WorkspaceExecutionAdmission is the one application ingress used by HTTP
// for workspace resume/restart. It returns only after the Workspace owner has
// synchronously admitted the normalized immutable command.
type WorkspaceExecutionAdmission interface {
	AdmitWorkspaceExecution(context.Context, string, workorchdevents.WorkspaceRunRequestedCommand) (workorchdevents.WorkspaceRunRequestedResult, error)
}

// WorkspaceExecutionAbortUnresolved explicitly fences and settles an unresolved
// fresh restart reservation via Workspace/Run owner recovery.
type WorkspaceExecutionAbortUnresolved interface {
	AbortUnresolvedWorkspaceExecution(context.Context, common.WorkspaceID, workorchdefinitioncontract.WorkspaceAbortUnresolvedExecutionRequest) (workorchdevents.WorkspaceRunRequestedResult, error)
}
