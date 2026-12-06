package ownerevent

import (
	magicevent "github.com/muidea/magicCommon/event"
	runevents "github.com/muidea/workorch/internal/modules/blocks/run/pkg/events"
	governanceevents "github.com/muidea/workorch/internal/modules/kernel/governance/pkg/events"
	workspaceevents "github.com/muidea/workorch/internal/modules/kernel/workspace/pkg/events"
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/eventcontract"
	"github.com/muidea/workorch/internal/pkg/events"
)

// BindLane binds one event using only the concrete receiving owner's contract
// inventory. Callers must name that owner explicitly; this package must not
// rebuild a cross-owner topic index.
func BindLane(event magicevent.Event, ownerContracts []eventcontract.Contract, topic string, subjectType string, subjectID string, workspaceID common.WorkspaceID, runID common.RunID, stepID common.StepID) {
	if event == nil {
		return
	}
	event.BindLaneKey(events.EventHubLaneKeyFor(ownerContracts, topic, eventcontract.LaneScope{
		SubjectType: subjectType,
		SubjectID:   subjectID,
		WorkspaceID: string(workspaceID),
		RunID:       string(runID),
		StepID:      string(stepID),
	}))
}

// WorkspaceOwner decodes one concrete Workspace owner command result.
func WorkspaceOwner[Response any](response magicevent.Result, topic string) (Response, error) {
	return eventcontract.DecodeResult[Response](response, topic)
}

// WorkspaceLifecycle decodes a Workspace-owned lifecycle/projection receipt.
// Application may coordinate typed facts, but it never interprets the owner
// transition or writes the Workspace record directly.
func WorkspaceLifecycle(response magicevent.Result, topic string) (workspaceevents.WorkspaceLifecycleCommandResult, error) {
	return eventcontract.DecodeResult[workspaceevents.WorkspaceLifecycleCommandResult](response, topic)
}

func Run[Result any](response magicevent.Result, topic string) (Result, error) {
	return eventcontract.DecodeResult[Result](response, topic)
}

// RunLifecycle decodes the Run owner's RUNTIME-SMO lifecycle receipt. The
// application only submits an intent and never infers or assigns the resulting
// lifecycle state.
func RunLifecycle(response magicevent.Result, topic string) (runevents.RunLifecycleCommandResult, error) {
	return eventcontract.DecodeResult[runevents.RunLifecycleCommandResult](response, topic)
}

func Orchestrator[Response any](response magicevent.Result, topic string) (Response, error) {
	return eventcontract.DecodeResult[Response](response, topic)
}

func Decision[Result any](response magicevent.Result, topic string) (Result, error) {
	return eventcontract.DecodeResult[Result](response, topic)
}

func Approval[Response any](response magicevent.Result, topic string) (Response, error) {
	return eventcontract.DecodeResult[Response](response, topic)
}

func Memory[Response any](response magicevent.Result, topic string) (Response, error) {
	return eventcontract.DecodeResult[Response](response, topic)
}

func Result[Response any](response magicevent.Result, topic string) (Response, error) {
	return eventcontract.DecodeResult[Response](response, topic)
}

func Skill[Response any](response magicevent.Result, topic string) (Response, error) {
	return eventcontract.DecodeResult[Response](response, topic)
}

func MCP[Response any](response magicevent.Result, topic string) (Response, error) {
	return eventcontract.DecodeResult[Response](response, topic)
}

func EventStream[Response any](response magicevent.Result, topic string) (Response, error) {
	return eventcontract.DecodeResult[Response](response, topic)
}

func Governance(response magicevent.Result, topic string) (governanceevents.GovernanceCommandResult, error) {
	return eventcontract.DecodeResult[governanceevents.GovernanceCommandResult](response, topic)
}
