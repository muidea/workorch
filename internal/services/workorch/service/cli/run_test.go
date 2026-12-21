package cli

import (
	"context"
	"testing"

	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/workorcheventpayload"
	backend "github.com/muidea/workorch/internal/pkg/workorchport"
	projectioncontract "github.com/muidea/workorch/internal/pkg/workorchprojectioncontract"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

func TestPatchArtifactsForRunFiltersWorkspaceSnapshotArtifacts(t *testing.T) {
	runID := common.RunID("run-1")
	got := patchArtifactsForRun(&projectioncontract.WorkspaceSnapshot{
		Artifacts: []projectioncontract.Artifact{
			{ID: "artifact-patch-1", RunID: string(runID), ArtifactType: "patch", PatchID: "patch-1", Name: "main.go"},
			{ID: "artifact-text-1", RunID: string(runID), ArtifactType: "text", Name: "summary.txt"},
			{ID: "artifact-patch-2", RunID: "run-2", ArtifactType: "patch", PatchID: "patch-2", Name: "other.go"},
		},
	}, runID)
	if len(got) != 1 || got[0].ID != "artifact-patch-1" {
		t.Fatalf("patch artifacts = %+v, want only run-1 patch artifact", got)
	}
}

func TestNonEmptyApprovalIDPrefersApplyThenRevertApproval(t *testing.T) {
	if got := nonEmptyApprovalID("apply-approval", "revert-approval"); got != "apply-approval" {
		t.Fatalf("approval id = %q, want apply approval", got)
	}
	if got := nonEmptyApprovalID("", "revert-approval"); got != "revert-approval" {
		t.Fatalf("approval id = %q, want revert approval", got)
	}
}

func TestEventRecordsForRunFiltersWorkspaceSnapshotEvents(t *testing.T) {
	runID := common.RunID("run-1")
	got := eventRecordsForRun(&projectioncontract.WorkspaceSnapshot{
		EventRecords: []projectioncontract.EventRecord{
			{ID: "event-1", RunID: string(runID), Topic: "topic-a"},
			{ID: "event-2", RunID: "run-2", Topic: "topic-b"},
		},
	}, runID)
	if len(got) != 1 || got[0].ID != "event-1" {
		t.Fatalf("events = %+v, want only run-1 event", got)
	}
}

func TestEventRecordCompactSummaryPrefersPayloadDetail(t *testing.T) {
	got := eventRecordCompactSummary(projectioncontract.EventRecord{
		Payload: workorcheventpayload.New(workorcheventpayload.StringField("state", string(common.RunStateActive))),
	})
	if got != "active" {
		t.Fatalf("summary = %q, want concrete payload state", got)
	}
}

func TestMemoryCommandIsReadOnly(t *testing.T) {
	got := map[string]bool{}
	for _, cmd := range memoryCmd.Commands() {
		got[cmd.Name()] = true
	}
	for _, name := range []string{"list", "search", "get"} {
		if !got[name] {
			t.Fatalf("memory command missing read subcommand %q; got %v", name, got)
		}
	}
	for _, name := range []string{"create", "update", "delete"} {
		if got[name] {
			t.Fatalf("memory command exposes write subcommand %q; got %v", name, got)
		}
	}
}

func TestRunResumeUsesUnifiedWorkspaceRunCommand(t *testing.T) {
	previousBackend := cliBackend
	t.Cleanup(func() {
		cliBackend = previousBackend
	})

	runBackend := &recordingRunResumeBackend{}
	cliBackend = cliRunResumeBackend{run: runBackend}
	if err := runResumeCmd.RunE(runResumeCmd, []string{"ws-cli-resume"}); err != nil {
		t.Fatalf("run resume: %v", err)
	}
	got := runBackend.command
	if got.WorkspaceID != "ws-cli-resume" ||
		got.Intent != backend.RunCommandIntentResume ||
		got.Reason != "user_requested" ||
		got.Source != "cli" {
		t.Fatalf("command = %+v, want scoped resume command from cli", got)
	}
}

func TestRunActivateUsesUnifiedWorkspaceRunCommand(t *testing.T) {
	previousBackend := cliBackend
	t.Cleanup(func() {
		cliBackend = previousBackend
	})
	runBackend := &recordingRunResumeBackend{}
	cliBackend = cliRunResumeBackend{run: runBackend}

	if err := runActivateCmd.RunE(runActivateCmd, []string{"ws-cli-activate"}); err != nil {
		t.Fatalf("run activate: %v", err)
	}
	got := runBackend.command
	if got.WorkspaceID != "ws-cli-activate" ||
		got.Intent != backend.RunCommandIntentRestart ||
		got.Reason != "user_requested" ||
		got.Source != "cli" {
		t.Fatalf("command = %+v, want workspace-scoped restart from cli", got)
	}
}

func TestRunActivateRejectsInvalidSoulBindingFlag(t *testing.T) {
	t.Skip("activation patch flags were removed; Workspace owner compiles current configuration")
}

func TestRunResumeRequiresWorkspaceScope(t *testing.T) {
	t.Skip("resume now requires workspace-id as its positional argument")
}

type cliRunResumeBackend struct {
	agentCommandFailureBackend
	run backend.RunBackend
}

func (b cliRunResumeBackend) Run() backend.RunBackend { return b.run }

type recordingRunResumeBackend struct {
	command backend.WorkspaceRunCommand
}

func (b *recordingRunResumeBackend) Command(_ context.Context, req backend.WorkspaceRunCommand) (*backend.RunCommandResult, error) {
	b.command = req
	return &backend.RunCommandResult{WorkspaceID: req.WorkspaceID, RunID: "run-command", RequestID: "request-command", Kind: runtimecontract.RuntimeExecutionIntentKind(req.Intent), Outcome: runtimecontract.RuntimeExecutionIntentReconciliationRequested, Reason: runtimecontract.RuntimeExecutionIntentReasonCurrentRunContinuationAccepted}, nil
}

func (b *recordingRunResumeBackend) Get(context.Context, common.WorkspaceID, common.RunID) (*projectioncontract.Run, error) {
	return nil, common.ErrNotFound
}

func (b *recordingRunResumeBackend) List(context.Context, common.WorkspaceID) ([]projectioncontract.Run, error) {
	return nil, nil
}

func (b *recordingRunResumeBackend) Status(context.Context, common.WorkspaceID, common.RunID) (*projectioncontract.RunStatus, error) {
	return nil, common.ErrNotFound
}
