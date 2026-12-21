package appservice

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	magicevent "github.com/muidea/magicCommon/event"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/appmodelcore"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/runtimecore"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/bootstrap"
	runmodel "github.com/muidea/workorch/internal/modules/blocks/run/pkg/models"
	governancemodule "github.com/muidea/workorch/internal/modules/kernel/governance"
	governancebiz "github.com/muidea/workorch/internal/modules/kernel/governance/biz"
	governancemodel "github.com/muidea/workorch/internal/modules/kernel/governance/pkg/models"
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/repository/memory"
	"github.com/muidea/workorch/internal/pkg/workorchprojectioncontract"
)

func TestReadApprovalWithSessionReturnsInvalidArgumentWhenSessionMissing(t *testing.T) {
	if _, err := ReadApprovalWithSession(context.Background(), nil, "approval-1"); !errors.Is(err, common.ErrInvalidArgument) {
		t.Fatalf("err = %v, want invalid argument", err)
	}
}

func TestListApprovalsWithBackendReturnsFilteredApprovals(t *testing.T) {
	dataRoot := t.TempDir()
	first := prepareApprovalRun(t, dataRoot, "ws-approval-list-a", "run-approval-list-a")
	second := prepareApprovalRun(t, dataRoot, "ws-approval-list-b", "run-approval-list-b")

	items, err := ListApprovalsWithSession(context.Background(), mustTestRuntimeSession(context.Background(), "file", dataRoot), "", "")
	if err != nil {
		t.Fatalf("ListApprovalsWithBackend: %v", err)
	}
	if len(items) != 2 {
		t.Fatalf("len(items) = %d, want 2", len(items))
	}
	if items[0].ID != first.BlockingApprovalID || items[1].ID != second.BlockingApprovalID {
		t.Fatalf("approval ids = %q/%q, want %q/%q", items[0].ID, items[1].ID, first.BlockingApprovalID, second.BlockingApprovalID)
	}

	filteredByRun, err := ListApprovalsWithSession(context.Background(), mustTestRuntimeSession(context.Background(), "file", dataRoot), "", "run-approval-list-b")
	if err != nil {
		t.Fatalf("ListApprovalsWithBackend filtered by run: %v", err)
	}
	if len(filteredByRun) != 1 || filteredByRun[0].ID != second.BlockingApprovalID {
		t.Fatalf("filteredByRun = %+v, want approval %s", filteredByRun, second.BlockingApprovalID)
	}

	filteredByWorkspace, err := ListApprovalsWithSession(context.Background(), mustTestRuntimeSession(context.Background(), "file", dataRoot), "ws-approval-list-a", "")
	if err != nil {
		t.Fatalf("ListApprovalsWithBackend filtered by workspace: %v", err)
	}
	if len(filteredByWorkspace) != 1 || filteredByWorkspace[0].ID != first.BlockingApprovalID {
		t.Fatalf("filteredByWorkspace = %+v, want approval %s", filteredByWorkspace, first.BlockingApprovalID)
	}
}

func TestListApprovalPageWithBackendProjectsAuditPayloads(t *testing.T) {
	dataRoot := t.TempDir()
	first := prepareApprovalRun(t, dataRoot, "ws-approval-page-a", "run-approval-page-a")
	second := prepareApprovalRun(t, dataRoot, "ws-approval-page-b", "run-approval-page-b")
	session, ctx := newTestRuntimeSession(t, "file", dataRoot)
	exports, err := testSessionExports(session)
	if err != nil {
		t.Fatalf("runtime exports: %v", err)
	}
	for id, createdAt := range map[string]string{
		first.BlockingApprovalID:  "2026-05-20T00:00:00Z",
		second.BlockingApprovalID: "2026-05-20T00:01:00Z",
	} {
		item, err := exports.Repositories.Approvals.Get(ctx, common.ApprovalID(id))
		if err != nil {
			t.Fatalf("get approval %s: %v", id, err)
		}
		item.CreatedAt = createdAt
		item.UpdatedAt = createdAt
		if err := exports.Repositories.Approvals.Update(ctx, item); err != nil {
			t.Fatalf("update approval %s: %v", id, err)
		}
	}
	approval, err := exports.Repositories.Approvals.Get(ctx, common.ApprovalID(second.BlockingApprovalID))
	if err != nil {
		t.Fatalf("get approval: %v", err)
	}
	approval.Context = mustAppserviceGovernancePayload(t, map[string]any{"large": "approval context"})
	if err := exports.Repositories.Approvals.Update(ctx, approval); err != nil {
		t.Fatalf("update approval context: %v", err)
	}

	page, err := ListApprovalPageWithSession(context.Background(), mustTestRuntimeSession(context.Background(), "file", dataRoot), workorchprojectioncontract.RunResourcePageQuery{
		Limit: 1,
	})
	if err != nil {
		t.Fatalf("ListApprovalPageWithBackend: %v", err)
	}
	if len(page.Approvals) != 1 || page.Approvals[0].ID != second.BlockingApprovalID {
		t.Fatalf("page approvals = %+v, want newest second approval", page.Approvals)
	}
	wantCursor := second.WorkspaceID + "\x00" + second.BlockingApprovalID
	if !page.HasMore || page.NextCursorAfterID != wantCursor {
		t.Fatalf("page cursor = %+v, want hasMore with second cursor", page)
	}
	if len(page.Approvals[0].Context.Fields) != 0 {
		t.Fatalf("projected approval carries large context: %+v", page.Approvals[0])
	}

	next, err := ListApprovalPageWithSession(context.Background(), mustTestRuntimeSession(context.Background(), "file", dataRoot), workorchprojectioncontract.RunResourcePageQuery{
		CursorAfterID: page.NextCursorAfterID,
		Limit:         1,
	})
	if err != nil {
		t.Fatalf("ListApprovalPageWithBackend next: %v", err)
	}
	if len(next.Approvals) != 1 || next.Approvals[0].ID != first.BlockingApprovalID || next.HasMore {
		t.Fatalf("next page = %+v, want older first approval without more", next)
	}

	detail, err := ReadApprovalWithSession(context.Background(), mustTestRuntimeSession(context.Background(), "file", dataRoot), second.BlockingApprovalID)
	if err != nil {
		t.Fatalf("ReadApprovalWithBackend: %v", err)
	}
	if len(detail.Context.Fields) == 0 {
		t.Fatalf("detail approval lost full context: %+v", detail)
	}
}

func TestReadApprovalWithBackendReturnsRejectedApproval(t *testing.T) {
	dataRoot := t.TempDir()
	started := prepareApprovalRun(t, dataRoot, "ws-approval-read", "run-approval-read")
	if _, err := RejectApprovalWithSession(context.Background(), mustTestRuntimeSession(context.Background(), "file", dataRoot), started.BlockingApprovalID); err != nil {
		t.Fatalf("RejectApprovalWithBackend: %v", err)
	}

	item, err := ReadApprovalWithSession(context.Background(), mustTestRuntimeSession(context.Background(), "file", dataRoot), started.BlockingApprovalID)
	if err != nil {
		t.Fatalf("ReadApprovalWithBackend: %v", err)
	}
	if item.ID != started.BlockingApprovalID || item.State != "rejected" {
		t.Fatalf("approval = %+v, want rejected approval", item)
	}
}

func TestApprovalOperationsHonorRuntimeWorkspaceScope(t *testing.T) {
	dataRoot := t.TempDir()
	started := prepareApprovalRun(t, dataRoot, "ws-approval-scope-a", "run-approval-scope")

	readSession, err := newTestBackendSession(context.Background(), "file", dataRoot)
	if err != nil {
		t.Fatalf("new read session: %v", err)
	}
	t.Cleanup(func() {
		closeCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = readSession.Close(closeCtx)
	})
	wrongCtx := common.ContextWithRuntimeWorkspaceID(context.Background(), "ws-approval-scope-b")
	if _, err := ReadApprovalWithSession(wrongCtx, readSession, started.BlockingApprovalID); !errors.Is(err, common.ErrNotFound) {
		t.Fatalf("ReadApprovalWithSession err = %v, want not found", err)
	}

	approveSession, err := newTestBackendSession(context.Background(), "file", dataRoot)
	if err != nil {
		t.Fatalf("new approve session: %v", err)
	}
	t.Cleanup(func() {
		closeCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = approveSession.Close(closeCtx)
	})
	if _, err := ApproveApprovalWithSession(wrongCtx, approveSession, started.BlockingApprovalID); !errors.Is(err, common.ErrNotFound) {
		t.Fatalf("ApproveApprovalWithSession err = %v, want not found", err)
	}

	item, err := ReadApprovalWithSession(context.Background(), mustTestRuntimeSession(context.Background(), "file", dataRoot), started.BlockingApprovalID)
	if err != nil {
		t.Fatalf("ReadApprovalWithBackend: %v", err)
	}
	if item.State != string(common.ApprovalStatePending) {
		t.Fatalf("approval state = %q, want pending after wrong-scope approve", item.State)
	}
}

func TestReadApprovalWithBackendIncludesAutoGovernanceSummary(t *testing.T) {
	dataRoot := t.TempDir()
	workspaceID := "ws-approval-autogov"
	runID := "run-approval-autogov"
	started := prepareApprovalRun(t, dataRoot, workspaceID, runID)

	session, err := newTestBackendSession(context.Background(), "file", dataRoot)
	if err != nil {
		t.Fatalf("new runtime session: %v", err)
	}
	ctx := context.Background()
	t.Cleanup(func() {
		closeCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = session.Close(closeCtx)
	})
	exports, err := testSessionExports(session)
	if err != nil {
		t.Fatalf("session exports: %v", err)
	}
	if err := exports.Repositories.AutoGovernanceTraces.Upsert(ctx, &governancemodel.AutoGovernanceTrace{
		ID:                common.AutoGovernanceTraceID("trace-approval-autogov"),
		WorkspaceID:       common.WorkspaceID(workspaceID),
		RunID:             common.RunID(runID),
		ItemType:          "approval",
		ItemID:            started.BlockingApprovalID,
		Action:            "approve",
		RiskLevel:         "L1",
		Confidence:        0.95,
		PolicyMatched:     "read_only",
		Reason:            "action classified as read-only",
		EvidenceRefs:      []string{"step-1"},
		PromptFingerprint: "fingerprint-a",
		Status:            "resolved",
		OccurredAt:        "2026-05-06T10:10:00Z",
	}); err != nil {
		t.Fatalf("upsert auto governance trace: %v", err)
	}
	if err := session.Close(ctx); err != nil {
		t.Fatalf("close session: %v", err)
	}

	item, err := ReadApprovalWithSession(ctx, mustTestRuntimeSession(ctx, "file", dataRoot), started.BlockingApprovalID)
	if err != nil {
		t.Fatalf("ReadApprovalWithBackend: %v", err)
	}
	if item.AutoGovernance == nil ||
		item.AutoGovernance.Action != "approve" ||
		item.AutoGovernance.Status != "resolved" ||
		item.AutoGovernance.PolicyMatched != "read_only" {
		t.Fatalf("auto governance summary = %+v, want resolved approval summary", item.AutoGovernance)
	}
}

func TestApproveApprovalWithBackendReturnsApprovedApproval(t *testing.T) {
	dataRoot := t.TempDir()
	started := prepareApprovalRun(t, dataRoot, "ws-approval-approve", "run-approval-approve")

	item, err := ApproveApprovalWithSession(context.Background(), mustTestRuntimeSession(context.Background(), "file", dataRoot), started.BlockingApprovalID)
	if err != nil {
		t.Fatalf("ApproveApprovalWithBackend: %v", err)
	}
	if item.State != "approved" {
		t.Fatalf("approval = %+v, want approved", item)
	}
}

func TestApproveApprovalWithBackendReturnsExactOwnerReadbackAfterResponseLoss(t *testing.T) {
	dataRoot := t.TempDir()
	started := prepareApprovalRun(t, dataRoot, "ws-approval-response-loss", "run-approval-response-loss")
	first, err := ApproveApprovalWithSession(context.Background(), mustTestRuntimeSession(context.Background(), "file", dataRoot), started.BlockingApprovalID)
	if err != nil {
		t.Fatalf("first ApproveApprovalWithBackend: %v", err)
	}
	second, err := ApproveApprovalWithSession(context.Background(), mustTestRuntimeSession(context.Background(), "file", dataRoot), started.BlockingApprovalID)
	if err != nil {
		t.Fatalf("response-loss retry ApproveApprovalWithBackend: %v", err)
	}
	if second.State != string(common.ApprovalStateApproved) || second.ResolutionID == "" || second.ResolutionID != first.ResolutionID {
		t.Fatalf("response-loss readback = %+v, want exact approval resolution %q", second, first.ResolutionID)
	}
}

func TestResolveApprovalWithBackendPersistsGovernanceSemanticPayload(t *testing.T) {
	dataRoot := t.TempDir()
	started := prepareApprovalRun(t, dataRoot, "ws-approval-semantic", "run-approval-semantic")

	item, err := ResolveApprovalWithSession(context.Background(), mustTestRuntimeSession(context.Background(), "file", dataRoot), started.BlockingApprovalID, appmodelcore.ResolveApprovalCommand{
		Action: "approve",
		Payload: mustAppserviceGovernancePayload(t, map[string]any{
			"rawInput": "同意继续",
			"source":   "tui",
		}),
	})
	if err != nil {
		t.Fatalf("ResolveApprovalWithBackend: %v", err)
	}
	if item.State != "approved" {
		t.Fatalf("approval = %+v, want approved", item)
	}
	semantic, ok := item.ResolutionContext.Object("governanceSemantic")
	intent, _ := semantic.String("intent")
	source, _ := semantic.String("source")
	if !ok || intent != "approve_execution" || source != "tui" {
		t.Fatalf("governanceSemantic = %#v, want approve from tui", item.ResolutionContext)
	}
}

func TestRejectApprovalWithBackendReturnsRejectedApproval(t *testing.T) {
	dataRoot := t.TempDir()
	started := prepareApprovalRun(t, dataRoot, "ws-approval-reject", "run-approval-reject")

	item, err := RejectApprovalWithSession(context.Background(), mustTestRuntimeSession(context.Background(), "file", dataRoot), started.BlockingApprovalID)
	if err != nil {
		t.Fatalf("RejectApprovalWithBackend: %v", err)
	}
	if item.State != "rejected" {
		t.Fatalf("approval = %+v, want rejected", item)
	}
}

func TestRejectApprovalWithBackendReturnsConflictAfterApproved(t *testing.T) {
	dataRoot := t.TempDir()
	started := prepareApprovalRun(t, dataRoot, "ws-approval-conflict", "run-approval-conflict")
	if _, err := ApproveApprovalWithSession(context.Background(), mustTestRuntimeSession(context.Background(), "file", dataRoot), started.BlockingApprovalID); err != nil {
		t.Fatalf("ApproveApprovalWithBackend: %v", err)
	}

	if _, err := RejectApprovalWithSession(context.Background(), mustTestRuntimeSession(context.Background(), "file", dataRoot), started.BlockingApprovalID); !errors.Is(err, common.ErrConflict) {
		t.Fatalf("err = %v, want conflict", err)
	}
}

func TestApproveApprovalWithSessionReusesReturnedApproval(t *testing.T) {
	ctx := context.Background()
	repo := newAppserviceCountingApprovalRepository()
	approvalID := common.ApprovalID("approval-appservice-approve-loaded")
	if err := repo.Create(ctx, &governancemodel.Approval{
		ID:          approvalID,
		WorkspaceID: common.WorkspaceID("ws-appservice-approval"),
		RunID:       common.RunID("run-appservice-approval"),
		StepID:      common.StepID("run-appservice-approval/approval"),
		Reason:      "need human approval",
		State:       common.ApprovalStatePending,
	}); err != nil {
		t.Fatalf("seed approval: %v", err)
	}
	session := newApprovalOnlySession(t, repo)
	before := repo.getCount.Load()

	item, err := ApproveApprovalWithSession(ctx, session, string(approvalID))
	if err != nil {
		t.Fatalf("ApproveApprovalWithSession: %v", err)
	}
	if item.ID != string(approvalID) || item.State != string(common.ApprovalStateApproved) {
		t.Fatalf("approval = %+v, want approved", item)
	}
	if got := repo.getCount.Load() - before; got != 3 {
		t.Fatalf("approval Get count during approve = %d, want proposal, finalize, and delivery reads", got)
	}
}

func TestBatchResolveApprovalsWithSessionReusesReturnedApprovals(t *testing.T) {
	ctx := context.Background()
	repo := newAppserviceCountingApprovalRepository()
	firstID := common.ApprovalID("approval-appservice-batch-a")
	secondID := common.ApprovalID("approval-appservice-batch-b")
	for idx, id := range []common.ApprovalID{firstID, secondID} {
		workspaceID := common.WorkspaceID(fmt.Sprintf("ws-appservice-approval-%d", idx))
		runID := common.RunID(fmt.Sprintf("run-appservice-approval-%d", idx))
		if err := repo.Create(ctx, &governancemodel.Approval{
			ID:          id,
			WorkspaceID: workspaceID,
			RunID:       runID,
			StepID:      common.StepID(string(runID) + "/approval"),
			Reason:      "need human approval",
			State:       common.ApprovalStatePending,
		}); err != nil {
			t.Fatalf("seed approval %s: %v", id, err)
		}
	}
	session := newApprovalOnlySession(t, repo)
	before := repo.getCount.Load()

	items, err := BatchResolveApprovalsWithSession(ctx, session, appmodelcore.BatchResolveApprovalCommand{
		ApprovalIDs: []string{string(secondID), string(firstID)},
		Action:      "approve",
	})
	if err != nil {
		t.Fatalf("BatchResolveApprovalsWithSession: %v", err)
	}
	if len(items) != 2 || items[0].ID != string(secondID) || items[1].ID != string(firstID) {
		t.Fatalf("items = %+v, want request order", items)
	}
	if got := repo.getCount.Load() - before; got != 6 {
		t.Fatalf("approval Get count during batch approve = %d, want prevalidation, transition, and governance reads", got)
	}
}

func TestBatchResolveApprovalsWithBackendApprovesInRequestOrder(t *testing.T) {
	dataRoot := t.TempDir()
	first := prepareApprovalRun(t, dataRoot, "ws-approval-batch-a", "run-approval-batch-a")
	second := prepareApprovalRun(t, dataRoot, "ws-approval-batch-b", "run-approval-batch-b")

	items, err := BatchResolveApprovalsWithSession(context.Background(), mustTestRuntimeSession(context.Background(), "file", dataRoot), appmodelcore.BatchResolveApprovalCommand{
		ApprovalIDs: []string{second.BlockingApprovalID, first.BlockingApprovalID},
		Action:      "approve",
	})
	if err != nil {
		t.Fatalf("BatchResolveApprovalsWithBackend: %v", err)
	}
	if len(items) != 2 || items[0].ID != second.BlockingApprovalID || items[1].ID != first.BlockingApprovalID {
		t.Fatalf("items = %+v, want request order", items)
	}
	for _, item := range items {
		if item.State != "approved" {
			t.Fatalf("item = %+v, want approved", item)
		}
	}
}

func TestBatchResolveApprovalsWithBackendRejectsInRequestOrder(t *testing.T) {
	dataRoot := t.TempDir()
	first := prepareApprovalRun(t, dataRoot, "ws-approval-batch-reject-a", "run-approval-batch-reject-a")
	second := prepareApprovalRun(t, dataRoot, "ws-approval-batch-reject-b", "run-approval-batch-reject-b")

	items, err := BatchResolveApprovalsWithSession(context.Background(), mustTestRuntimeSession(context.Background(), "file", dataRoot), appmodelcore.BatchResolveApprovalCommand{
		ApprovalIDs: []string{first.BlockingApprovalID, second.BlockingApprovalID},
		Action:      "reject",
	})
	if err != nil {
		t.Fatalf("BatchResolveApprovalsWithBackend: %v", err)
	}
	if len(items) != 2 || items[0].ID != first.BlockingApprovalID || items[1].ID != second.BlockingApprovalID {
		t.Fatalf("items = %+v, want request order", items)
	}
	for _, item := range items {
		if item.State != "rejected" {
			t.Fatalf("item = %+v, want rejected", item)
		}
	}
}

func TestBatchResolveApprovalsWithBackendRejectsDuplicateApprovalIDs(t *testing.T) {
	dataRoot := t.TempDir()
	started := prepareApprovalRun(t, dataRoot, "ws-approval-batch-dup", "run-approval-batch-dup")

	if _, err := BatchResolveApprovalsWithSession(context.Background(), mustTestRuntimeSession(context.Background(), "file", dataRoot), appmodelcore.BatchResolveApprovalCommand{
		ApprovalIDs: []string{started.BlockingApprovalID, started.BlockingApprovalID},
		Action:      "approve",
	}); !errors.Is(err, common.ErrInvalidArgument) {
		t.Fatalf("err = %v, want invalid argument", err)
	}
}

func TestBatchResolveApprovalsWithBackendRejectsAlreadyResolvedBeforeMutation(t *testing.T) {
	dataRoot := t.TempDir()
	first := prepareApprovalRun(t, dataRoot, "ws-approval-batch-conflict-a", "run-approval-batch-conflict-a")
	second := prepareApprovalRun(t, dataRoot, "ws-approval-batch-conflict-b", "run-approval-batch-conflict-b")
	if _, err := ApproveApprovalWithSession(context.Background(), mustTestRuntimeSession(context.Background(), "file", dataRoot), second.BlockingApprovalID); err != nil {
		t.Fatalf("ApproveApprovalWithBackend: %v", err)
	}

	if _, err := BatchResolveApprovalsWithSession(context.Background(), mustTestRuntimeSession(context.Background(), "file", dataRoot), appmodelcore.BatchResolveApprovalCommand{
		ApprovalIDs: []string{first.BlockingApprovalID, second.BlockingApprovalID},
		Action:      "reject",
	}); !errors.Is(err, common.ErrConflict) {
		t.Fatalf("err = %v, want conflict", err)
	}
	firstApproval, err := ReadApprovalWithSession(context.Background(), mustTestRuntimeSession(context.Background(), "file", dataRoot), first.BlockingApprovalID)
	if err != nil {
		t.Fatalf("ReadApprovalWithBackend: %v", err)
	}
	if firstApproval.State != "pending" {
		t.Fatalf("first approval = %+v, want still pending after prevalidation conflict", firstApproval)
	}
}

func TestBatchResolveApprovalsWithBackendAcceptsExactResponseLossDuplicate(t *testing.T) {
	dataRoot := t.TempDir()
	first := prepareApprovalRun(t, dataRoot, "ws-approval-batch-idempotent-a", "run-approval-batch-idempotent-a")
	second := prepareApprovalRun(t, dataRoot, "ws-approval-batch-idempotent-b", "run-approval-batch-idempotent-b")
	seeded, err := ApproveApprovalWithSession(context.Background(), mustTestRuntimeSession(context.Background(), "file", dataRoot), second.BlockingApprovalID)
	if err != nil {
		t.Fatalf("seed approved response-loss candidate: %v", err)
	}

	items, err := BatchResolveApprovalsWithSession(context.Background(), mustTestRuntimeSession(context.Background(), "file", dataRoot), appmodelcore.BatchResolveApprovalCommand{
		ApprovalIDs: []string{first.BlockingApprovalID, second.BlockingApprovalID},
		Action:      "approve",
	})
	if err != nil {
		t.Fatalf("BatchResolveApprovalsWithBackend: %v", err)
	}
	if len(items) != 2 || items[0].ID != first.BlockingApprovalID || items[1].ID != second.BlockingApprovalID ||
		items[1].ResolutionID != seeded.ResolutionID {
		t.Fatalf("items = %+v, want pending transition then exact owner readback %q", items, seeded.ResolutionID)
	}
}

func TestBatchResolveApprovalsWithBackendNormalizesSemanticAction(t *testing.T) {
	dataRoot := t.TempDir()
	first := prepareApprovalRun(t, dataRoot, "ws-approval-batch-semantic", "run-approval-batch-semantic")

	items, err := BatchResolveApprovalsWithSession(context.Background(), mustTestRuntimeSession(context.Background(), "file", dataRoot), appmodelcore.BatchResolveApprovalCommand{
		ApprovalIDs: []string{first.BlockingApprovalID},
		Action:      "同意继续执行",
	})
	if err != nil {
		t.Fatalf("BatchResolveApprovalsWithBackend: %v", err)
	}
	if len(items) != 1 || items[0].ID != first.BlockingApprovalID || items[0].State != "approved" {
		t.Fatalf("items = %+v, want semantic approve resolution", items)
	}
}

type appserviceCountingApprovalRepository struct {
	inner    *memory.ApprovalRepository
	getCount atomic.Int64
}

func newAppserviceCountingApprovalRepository() *appserviceCountingApprovalRepository {
	return &appserviceCountingApprovalRepository{inner: memory.NewApprovalRepository()}
}

func (r *appserviceCountingApprovalRepository) Create(ctx context.Context, item *governancemodel.Approval) error {
	return r.inner.Create(ctx, item)
}

func (r *appserviceCountingApprovalRepository) Get(ctx context.Context, id common.ApprovalID) (*governancemodel.Approval, error) {
	r.getCount.Add(1)
	return r.inner.Get(ctx, id)
}

func (r *appserviceCountingApprovalRepository) GetScoped(ctx context.Context, workspaceID common.WorkspaceID, runID common.RunID, id common.ApprovalID) (*governancemodel.Approval, error) {
	r.getCount.Add(1)
	return r.inner.GetScoped(ctx, workspaceID, runID, id)
}

func (r *appserviceCountingApprovalRepository) List(ctx context.Context) ([]*governancemodel.Approval, error) {
	return r.inner.List(ctx)
}

func (r *appserviceCountingApprovalRepository) ListByRunID(ctx context.Context, runID common.RunID) ([]*governancemodel.Approval, error) {
	return r.inner.ListByRunID(ctx, runID)
}

func (r *appserviceCountingApprovalRepository) ListByRunScope(ctx context.Context, workspaceID common.WorkspaceID, runID common.RunID) ([]*governancemodel.Approval, error) {
	return r.inner.ListByRunScope(ctx, workspaceID, runID)
}

func (r *appserviceCountingApprovalRepository) ListByWorkspaceID(ctx context.Context, workspaceID common.WorkspaceID) ([]*governancemodel.Approval, error) {
	return r.inner.ListByWorkspaceID(ctx, workspaceID)
}

func (r *appserviceCountingApprovalRepository) Update(ctx context.Context, item *governancemodel.Approval) error {
	return r.inner.Update(ctx, item)
}

func (r *appserviceCountingApprovalRepository) Delete(ctx context.Context, id common.ApprovalID) error {
	return r.inner.Delete(ctx, id)
}

func (r *appserviceCountingApprovalRepository) DeleteScoped(ctx context.Context, workspaceID common.WorkspaceID, runID common.RunID, id common.ApprovalID) error {
	return r.inner.DeleteScoped(ctx, workspaceID, runID, id)
}

func newApprovalOnlySession(t *testing.T, repo *appserviceCountingApprovalRepository) *runtimecore.Session {
	t.Helper()

	rawHub := magicevent.NewHub(16)
	subscribeGovernanceEvidenceAcks(t, rawHub)
	subscribeTestCanonicalGovernanceOwnerReads(t, rawHub, func(ctx context.Context, workspaceID common.WorkspaceID) (*runmodel.Run, error) {
		items, err := repo.ListByWorkspaceID(ctx, workspaceID)
		if err != nil {
			return nil, err
		}
		for _, item := range items {
			if item != nil && item.State == common.ApprovalStatePending {
				return &runmodel.Run{
					ID: item.RunID, WorkspaceID: workspaceID, State: common.RunStateBlockedOnApproval, BlockingApprovalID: item.ID,
				}, nil
			}
		}
		return nil, common.ErrNotFound
	})
	decSet := memory.NewDecisionOwnerRepositorySet()
	governanceModule := governancemodule.New()
	if err := governanceModule.Configure(governancebiz.Dependencies{
		DecisionOwner:        decSet.OwnerRepositories(),
		ApprovalOwner:        appserviceTestApprovalOwnerRepositories(repo),
		AutoGovernanceTraces: memory.NewAutoGovernanceTraceRepository(),
		EventHub:             rawHub,
		LoadConfig:           disabledGovernanceTestConfig,
	}); err != nil {
		t.Fatalf("setup governance module: %v", err)
	}
	if err := governanceModule.Start(); err != nil {
		t.Fatalf("run governance module: %v", err)
	}
	t.Cleanup(func() {
		if err := governanceModule.Stop(context.Background()); err != nil {
			t.Errorf("teardown governance module: %v", err)
		}
	})
	exports := bootstrap.Exports{
		Infrastructure: bootstrap.InfrastructureExports{
			CommandHub: rawHub,
		},
	}
	exports = completeAppserviceTestExports(exports)
	session, err := NewRuntimeSessionFromExports(exports)
	if err != nil {
		t.Fatalf("NewRuntimeSessionFromExports: %v", err)
	}
	return session
}
