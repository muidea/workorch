package appservice

import (
	"context"
	"encoding/base64"
	"errors"
	"strings"
	"testing"

	resultmodel "github.com/muidea/workorch/internal/modules/blocks/result/pkg/models"
	runmodel "github.com/muidea/workorch/internal/modules/blocks/run/pkg/models"
	workspacemodel "github.com/muidea/workorch/internal/modules/kernel/workspace/pkg/models"
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

func TestReadRuntimeRawContentRejectsUnownedLLMCallFiles(t *testing.T) {
	ref := runtimePayloadTestRef("ws-raw-content", "run-raw-content", "llm-calls", "run-raw-content/llm-1", "response.sse")
	for _, backend := range []string{"memory", "file"} {
		t.Run(backend, func(t *testing.T) {
			if _, err := ReadRuntimeRawContentWithSession(context.Background(), mustTestRuntimeSession(context.Background(), backend, t.TempDir()), ref); !errors.Is(err, common.ErrInvalidArgument) {
				t.Fatalf("unowned llm raw read err = %v, want invalid argument", err)
			}
		})
	}
}

func TestReadRuntimeRawContentUsesOwnerTypedReadsAcrossBackends(t *testing.T) {
	for _, backend := range []string{"memory", "file"} {
		t.Run(backend+"/result-dod-assessment", func(t *testing.T) {
			dataRoot := t.TempDir()
			session, ctx := newTestRuntimeSession(t, backend, dataRoot)
			exports := testRuntimeExports(session.Bootstrap)
			workspaceID := common.WorkspaceID("ws-raw-runtime")
			runID := common.RunID("run-raw-runtime")
			resultID := common.ResultID("run-raw-runtime/result-1")
			ctx = common.ContextWithRuntimeWorkspaceID(ctx, workspaceID)
			if err := exports.Repositories.Workspaces.Create(ctx, &workspacemodel.Workspace{ID: workspaceID, Title: "raw runtime", State: common.WorkspaceStateActive}); err != nil {
				t.Fatal(err)
			}
			if err := exports.Repositories.Runs.Create(ctx, &runmodel.Run{ID: runID, WorkspaceID: workspaceID, State: common.RunStateCompleted}); err != nil {
				t.Fatal(err)
			}
			if err := exports.Repositories.Results.Create(ctx, &resultmodel.Result{
				ID: resultID, WorkspaceID: workspaceID, RunID: runID, State: common.ResultStateAccepted,
				DoDAssessment: workorchruntimecontract.DoDAssessment{Satisfied: true, Summary: "accepted"},
			}); err != nil {
				t.Fatal(err)
			}

			ref := runtimePayloadTestRef(workspaceID, runID, "results", string(resultID), "dod-assessment.json")
			payload, err := ReadRuntimeRawContentWithSession(ctx, session, ref)
			if err != nil || payload.ContentType != "application/json; charset=utf-8" || !strings.Contains(string(payload.Content), `"summary":"accepted"`) || len(payload.ContentSHA256) != 64 {
				t.Fatalf("ref=%q payload=%+v/%q err=%v", ref, payload, payload.Content, err)
			}
		})
	}
}

func TestReadRuntimeRawContentReturnsTypedCheckpointAndResultDetailsAcrossBackends(t *testing.T) {
	for _, backend := range []string{"memory", "file"} {
		t.Run(backend+"/result", func(t *testing.T) {
			session, ctx := newTestRuntimeSession(t, backend, t.TempDir())
			exports := testRuntimeExports(session.Bootstrap)
			workspaceID := common.WorkspaceID("ws-raw-virtual")
			runID := common.RunID("run-raw-virtual")
			resultID := common.ResultID("run-raw-virtual/result-1")
			ctx = common.ContextWithRuntimeWorkspaceID(ctx, workspaceID)
			if err := exports.Repositories.Workspaces.Create(ctx, &workspacemodel.Workspace{ID: workspaceID, Title: "raw virtual", State: common.WorkspaceStateActive}); err != nil {
				t.Fatalf("create workspace: %v", err)
			}
			if err := exports.Repositories.Runs.Create(ctx, &runmodel.Run{ID: runID, WorkspaceID: workspaceID, State: common.RunStateCompleted}); err != nil {
				t.Fatalf("create run: %v", err)
			}
			if err := exports.Repositories.Results.Create(ctx, &resultmodel.Result{
				ID: resultID, WorkspaceID: workspaceID, RunID: runID, State: common.ResultStateAccepted,
				DoDAssessment: workorchruntimecontract.DoDAssessment{Satisfied: true, Summary: "accepted"},
				SummaryDetail: workorchruntimecontract.ResultSummary{GoalOutcome: "done"},
			}); err != nil {
				t.Fatalf("create result: %v", err)
			}
			ref := runtimePayloadTestRef(workspaceID, runID, "results", string(resultID), "summary-detail.json")
			want := `"goalOutcome":"done"`
			payload, err := ReadRuntimeRawContentWithSession(ctx, session, ref)
			if err != nil || payload.ContentType != "application/json; charset=utf-8" || !strings.Contains(string(payload.Content), want) || len(payload.ContentSHA256) != 64 {
				t.Fatalf("payload = %+v/%q err=%v, want %s", payload, string(payload.Content), err, want)
			}
		})
	}
}

func TestReadRuntimeRawContentWithBackendScopesVirtualReadsByURIWorkspace(t *testing.T) {
	dataRoot := t.TempDir()
	session, ctx := newTestRuntimeSession(t, "file", dataRoot)
	exports := testRuntimeExports(session.Bootstrap)
	workspaceA := common.WorkspaceID("ws-raw-scope-a")
	workspaceB := common.WorkspaceID("ws-raw-scope-b")
	runID := common.RunID("run-raw-scope")
	resultID := common.ResultID("run-raw-scope/result-1")
	ctxA := common.ContextWithRuntimeWorkspaceID(ctx, workspaceA)
	ctxB := common.ContextWithRuntimeWorkspaceID(ctx, workspaceB)
	for _, workspaceID := range []common.WorkspaceID{workspaceA, workspaceB} {
		scopedCtx := common.ContextWithRuntimeWorkspaceID(ctx, workspaceID)
		if err := exports.Repositories.Workspaces.Create(scopedCtx, &workspacemodel.Workspace{ID: workspaceID, Title: string(workspaceID), State: common.WorkspaceStateActive}); err != nil {
			t.Fatalf("create workspace %s: %v", workspaceID, err)
		}
		if err := exports.Repositories.Runs.Create(scopedCtx, &runmodel.Run{ID: runID, WorkspaceID: workspaceID, State: common.RunStateCompleted}); err != nil {
			t.Fatalf("create run %s: %v", workspaceID, err)
		}
	}
	if err := exports.Repositories.Results.Create(ctxA, &resultmodel.Result{
		ID:            resultID,
		WorkspaceID:   workspaceA,
		RunID:         runID,
		State:         common.ResultStateAccepted,
		SummaryDetail: workorchruntimecontract.ResultSummary{GoalOutcome: "workspace-a"},
	}); err != nil {
		t.Fatalf("create result A: %v", err)
	}
	if err := exports.Repositories.Results.Create(ctxB, &resultmodel.Result{
		ID:            resultID,
		WorkspaceID:   workspaceB,
		RunID:         runID,
		State:         common.ResultStateAccepted,
		SummaryDetail: workorchruntimecontract.ResultSummary{GoalOutcome: "workspace-b"},
	}); err != nil {
		t.Fatalf("create result B: %v", err)
	}

	resultRef := runtimePayloadTestRef(workspaceB, runID, "results", string(resultID), "summary-detail.json")
	resultPayload, err := ReadRuntimeRawContentWithSession(context.Background(), mustTestRuntimeSession(context.Background(), "file", dataRoot), resultRef)
	if err != nil {
		t.Fatalf("ReadRuntimeRawContentWithBackend result: %v", err)
	}
	if !strings.Contains(string(resultPayload.Content), `"goalOutcome":"workspace-b"`) {
		t.Fatalf("result payload = %q, want workspace B scoped content", string(resultPayload.Content))
	}
}

func runtimePayloadTestRef(workspaceID common.WorkspaceID, runID common.RunID, collection string, itemID string, fileName string) string {
	itemToken := base64.RawURLEncoding.EncodeToString([]byte(itemID))
	return "workorch://workspaces/" + string(workspaceID) + "/runs/" + string(runID) + "/" + collection + "/" + itemToken + "/" + fileName
}

func TestReadRuntimeRawContentWithBackendRejectsUnsafeRefs(t *testing.T) {
	ctx := context.Background()
	dataRoot := t.TempDir()
	if _, err := ReadRuntimeRawContentWithSession(ctx, mustTestRuntimeSession(ctx, "file", dataRoot), "file:///tmp/secret"); !errors.Is(err, common.ErrInvalidArgument) {
		t.Fatalf("external ref err = %v, want invalid argument", err)
	}
	if _, err := ReadRuntimeRawContentWithSession(ctx, mustTestRuntimeSession(ctx, "file", dataRoot), "workorch://workspaces/../runs/run-a/llm-calls/step/request.json"); !errors.Is(err, common.ErrInvalidArgument) {
		t.Fatalf("unsafe workspace ref err = %v, want invalid argument", err)
	}
	if _, err := ReadRuntimeRawContentWithSession(ctx, mustTestRuntimeSession(ctx, "file", dataRoot), "workorch://workspaces/ws-a/runs/run-a/llm-calls/step/secret.txt"); !errors.Is(err, common.ErrInvalidArgument) {
		t.Fatalf("unknown file ref err = %v, want invalid argument", err)
	}
	if _, err := ReadRuntimeRawContentWithSession(ctx, mustTestRuntimeSession(ctx, "memory", dataRoot), "workorch://workspaces/ws-a/runs/run-a/llm-calls/step/request.json"); !errors.Is(err, common.ErrInvalidArgument) {
		t.Fatalf("memory backend err = %v, want invalid argument", err)
	}
}
