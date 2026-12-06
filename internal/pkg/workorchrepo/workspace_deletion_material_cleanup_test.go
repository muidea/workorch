package workorchrepo

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	eventstreammodel "github.com/muidea/workorch/internal/modules/blocks/eventstream/pkg/models"
	runmodel "github.com/muidea/workorch/internal/modules/blocks/run/pkg/models"
	workspacemodel "github.com/muidea/workorch/internal/modules/kernel/workspace/pkg/models"
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/repository"
	"github.com/muidea/workorch/internal/pkg/workorchprojectioncontract"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

func TestWorkspaceDeletionMaterialCleanerRejectsInvalidScopes(t *testing.T) {
	dataRoot := t.TempDir()
	first := NewWorkspaceScopedFileRepositorySet(dataRoot)
	target, scope := workspaceDeletionMaterialFixture(t, "ws-cleanup-target", "/tmp/workorch-cleanup-target", "/tmp/workorch-internal-target")
	other := &workspacemodel.Workspace{
		Revision: 4, ID: "ws-cleanup-other", Title: "other", State: common.WorkspaceStateActive,
		DeliverableDirectory: "/tmp/workorch-cleanup-other", InternalDirectory: "/tmp/workorch-internal-other",
		DefaultSoulID: "soul-other", SoulBindings: map[string]common.SoulID{"planning": "soul-other"},
	}
	if err := first.Workspaces.Create(context.Background(), target); err != nil {
		t.Fatal(err)
	}
	if err := first.Workspaces.Create(context.Background(), other); err != nil {
		t.Fatal(err)
	}
	beforeOtherIndex := workspaceIndexEntryForTest(t, first, other.ID)
	beforeTargetIndex := workspaceIndexEntryForTest(t, first, target.ID)

	rejected := []struct {
		name        string
		scope       repository.WorkspaceDeletionMaterialCleanupScope
		workspaceID common.WorkspaceID
		want        error
	}{
		{name: "Workspace revision", scope: mutateWorkspaceCleanupScope(scope, func(candidate *repository.WorkspaceDeletionMaterialCleanupScope) {
			candidate.ExpectedWorkspaceRevision++
		}), workspaceID: target.ID, want: common.ErrConflict},
		{name: "deletion ID", scope: mutateWorkspaceCleanupScope(scope, func(candidate *repository.WorkspaceDeletionMaterialCleanupScope) {
			candidate.DeletionID += "-forged"
		}), workspaceID: target.ID, want: common.ErrConflict},
		{name: "deletion generation", scope: mutateWorkspaceCleanupScope(scope, func(candidate *repository.WorkspaceDeletionMaterialCleanupScope) {
			candidate.DeletionGeneration++
		}), workspaceID: target.ID, want: common.ErrInvalidArgument},
		{name: "intent hash", scope: mutateWorkspaceCleanupScope(scope, func(candidate *repository.WorkspaceDeletionMaterialCleanupScope) {
			candidate.IntentHash += "-forged"
		}), workspaceID: target.ID, want: common.ErrConflict},
		{name: "deletion revision", scope: mutateWorkspaceCleanupScope(scope, func(candidate *repository.WorkspaceDeletionMaterialCleanupScope) {
			candidate.ExpectedDeletionRevision++
		}), workspaceID: target.ID, want: common.ErrConflict},
		{name: "cleanup ID", scope: mutateWorkspaceCleanupScope(scope, func(candidate *repository.WorkspaceDeletionMaterialCleanupScope) {
			candidate.CleanupID += "-forged"
		}), workspaceID: target.ID, want: common.ErrConflict},
		{name: "missing Workspace aggregate", scope: mutateWorkspaceCleanupScope(scope, func(candidate *repository.WorkspaceDeletionMaterialCleanupScope) {
			candidate.WorkspaceID = "ws-cleanup-missing"
		}), workspaceID: "ws-cleanup-missing", want: common.ErrConflict},
		{name: "wrong bound Workspace", scope: scope, workspaceID: other.ID, want: common.ErrConflict},
		{name: "invalid empty cleanup ID", scope: mutateWorkspaceCleanupScope(scope, func(candidate *repository.WorkspaceDeletionMaterialCleanupScope) {
			candidate.CleanupID = ""
		}), workspaceID: target.ID, want: common.ErrInvalidArgument},
	}
	for _, testCase := range rejected {
		t.Run("reject_"+testCase.name, func(t *testing.T) {
			callContext, bindErr := common.BindRuntimeWorkspaceContext(context.Background(), testCase.workspaceID)
			if bindErr != nil {
				t.Fatal(bindErr)
			}
			if cleanupErr := first.WorkspaceCleaner.CleanupDeletionMaterial(callContext, testCase.scope); !errors.Is(cleanupErr, testCase.want) {
				t.Fatalf("cleanup error = %v, want %v", cleanupErr, testCase.want)
			}
			unchanged, getErr := first.Workspaces.Get(context.Background(), target.ID)
			if getErr != nil || unchanged.DefaultSoulID != target.DefaultSoulID || !reflect.DeepEqual(unchanged.SoulBindings, target.SoulBindings) {
				t.Fatalf("rejected cleanup changed target sidecar: Workspace=%+v err=%v", unchanged, getErr)
			}
			if entry := workspaceIndexEntryForTest(t, first, target.ID); !reflect.DeepEqual(entry, beforeTargetIndex) {
				t.Fatalf("rejected cleanup changed target index: before=%+v after=%+v", beforeTargetIndex, entry)
			}
		})
	}
	assertOtherWorkspaceDeletionMaterialUnchanged(t, first, other, beforeOtherIndex)
}

func TestWorkspaceDeletionMaterialCleanerAtomicallyRemovesWorkspaceAndIndex(t *testing.T) {
	ctx := context.Background()
	dataRoot := t.TempDir()
	first := NewWorkspaceScopedFileRepositorySet(dataRoot)
	target, scope := workspaceDeletionMaterialFixture(t, "ws-atomic-purge-target", "/tmp/workorch-atomic-target", "/tmp/workorch-atomic-internal")
	other := &workspacemodel.Workspace{
		Revision: 4, ID: "ws-atomic-purge-other", Title: "other", State: common.WorkspaceStateActive,
		DeliverableDirectory: "/tmp/workorch-atomic-other", InternalDirectory: "/tmp/workorch-atomic-other-internal",
		DefaultSoulID: "soul-other", SoulBindings: map[string]common.SoulID{"planning": "soul-other"},
	}
	if err := first.Workspaces.Create(ctx, target); err != nil {
		t.Fatal(err)
	}
	if err := first.Workspaces.Create(ctx, other); err != nil {
		t.Fatal(err)
	}
	beforeOtherIndex := workspaceIndexEntryForTest(t, first, other.ID)

	// Create a Run generation head inside internal/workspaces/<ws_id>/run_generation.json.
	bound, err := common.BindRuntimeWorkspaceContext(ctx, target.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := first.Runs.CreateNextWorkspaceRun(bound, &runmodel.Run{WorkspaceID: target.ID, State: common.RunStateCompleted}); err != nil {
		t.Fatalf("CreateNextWorkspaceRun: %v", err)
	}
	runGenPath := filepath.Join(dataRoot, "internal", "workspaces", string(target.ID), "run_generation.json")
	if _, err := os.Stat(runGenPath); err != nil {
		t.Fatalf("expected run_generation.json inside workspace root (%s): %v", runGenPath, err)
	}

	// Append both a workspace-level EventRecord (stored inside internal/workspaces/<ws_id>/)
	// and a system-level EventRecord (stored inside meta/eventstream/).
	pos1, err := first.EventRecords.ReserveEventRecordStreamPosition(ctx)
	if err != nil {
		t.Fatal(err)
	}
	pos2, err := first.EventRecords.ReserveEventRecordStreamPosition(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := first.EventRecords.Append(bound, &eventstreammodel.EventRecord{
		ID: "evt-ws-level", Topic: "/workspace/updated", OccurredAt: "2026-12-05T00:00:00Z",
		WorkspaceID: target.ID, StreamPosition: pos1, Revision: 1,
	}); err != nil {
		t.Fatalf("append workspace event: %v", err)
	}
	if err := first.EventRecords.Append(ctx, &eventstreammodel.EventRecord{
		ID: "evt-sys-level", Topic: "/system/boot", OccurredAt: "2026-12-05T00:00:01Z",
		StreamPosition: pos2, Revision: 1,
	}); err != nil {
		t.Fatalf("append system event: %v", err)
	}
	wsEvents, err := first.EventRecords.List(bound, workorchprojectioncontract.EventRecordQuery{WorkspaceID: target.ID})
	if err != nil || len(wsEvents) != 1 || wsEvents[0].ID != "evt-ws-level" {
		t.Fatalf("workspace events before cleanup = %+v err=%v", wsEvents, err)
	}

	if err := first.WorkspaceCleaner.CleanupDeletionMaterial(bound, scope); err != nil {
		t.Fatalf("atomic cleanup: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dataRoot, "internal", "workspaces", string(target.ID))); !os.IsNotExist(err) {
		t.Fatalf("target workspace root still exists after atomic cleanup: %v", err)
	}
	if _, err := first.Workspaces.Get(ctx, target.ID); !errors.Is(err, common.ErrNotFound) {
		t.Fatalf("Workspaces.Get after cleanup = %v, want not found", err)
	}
	items, err := first.Workspaces.List(ctx)
	if err != nil || workspaceListContainsForTest(items, target.ID) || !workspaceListContainsForTest(items, other.ID) {
		t.Fatalf("Workspaces.List after cleanup = %+v err=%v", items, err)
	}
	idx := workspaceIndexForTest(t, first)
	for _, entry := range idx.Workspaces {
		if entry.WorkspaceID == target.ID {
			t.Fatalf("target workspace still present in workspace_index.json: %+v", entry)
		}
	}
	if _, err := first.Runs.GetWorkspaceRetirement(bound, target.ID); !errors.Is(err, common.ErrNotFound) {
		t.Fatalf("GetWorkspaceRetirement after cleanup = %v, want not found", err)
	}
	if remainingEvents, err := first.EventRecords.List(bound, workorchprojectioncontract.EventRecordQuery{WorkspaceID: target.ID}); err != nil || len(remainingEvents) != 0 {
		t.Fatalf("workspace events after cleanup = %+v err=%v", remainingEvents, err)
	}
	if _, err := first.EventRecords.Get(ctx, "evt-sys-level"); err != nil {
		t.Fatalf("system event unexpectedly affected: %v", err)
	}
	if err := first.WorkspaceCleaner.CleanupDeletionMaterial(bound, scope); !errors.Is(err, common.ErrConflict) {
		t.Fatalf("second cleanup after workspace removal = %v, want conflict", err)
	}

	reopened := NewWorkspaceScopedFileRepositorySet(dataRoot)
	assertOtherWorkspaceDeletionMaterialUnchanged(t, reopened, other, beforeOtherIndex)
}

func TestWorkspaceScopedFileRepositorySetSweepsTrashOnStartup(t *testing.T) {
	dataRoot := t.TempDir()
	staleDir := filepath.Join(dataRoot, ".trash", "ws-stale_12345")
	if err := os.MkdirAll(staleDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(staleDir, "workspace.json"), []byte(`{}`), 0o644); err != nil {
		t.Fatal(err)
	}
	_ = NewWorkspaceScopedFileRepositorySet(dataRoot)
	if _, err := os.Stat(staleDir); !os.IsNotExist(err) {
		t.Fatalf("expected startup sweep to remove %s, got stat err=%v", staleDir, err)
	}
}

func workspaceDeletionMaterialFixture(t *testing.T, workspaceID common.WorkspaceID, deliverable, internal string) (*workspacemodel.Workspace, repository.WorkspaceDeletionMaterialCleanupScope) {
	t.Helper()
	now := time.Now().UTC()
	record := workspacemodel.WorkspaceDeletionRecord{
		DeletionID: "delete-" + string(workspaceID), DeletionGeneration: 1, RequestID: "request-" + string(workspaceID),
		Mode: runtimecontract.WorkspaceDeletionModePurge, Phase: workspacemodel.WorkspaceDeletionPhaseDirectoryCleanup,
		ExpectedRevision: 9, Revision: 12, RequestedAt: now, UpdatedAt: now,
		SealedDeliverableDirectory: deliverable, SealedInternalDirectory: internal,
	}
	record.IntentHash = workspacemodel.StableWorkspaceDeletionIntentHash(workspaceID, record)
	record.RunDrainingAck = &workspacemodel.WorkspaceDeletionRunDrainingAck{FenceRevision: 3, WorkspaceRunGeneration: 2}
	token := runtimecontract.WorkspaceRuntimeQuiescenceToken{
		WorkspaceID: workspaceID, DeletionID: record.DeletionID, DeletionGeneration: record.DeletionGeneration,
		DataDispositionIntent: record.Mode, WorkspaceIntentHash: record.IntentHash,
		RunDrainingRevision: 3, WorkspaceRunGeneration: 2, OrchestratorQuiescenceRevision: 2,
	}
	token.RuntimeInventoryHash = runtimecontract.StableWorkspaceRuntimeInventoryHash(token)
	token.QuiescenceID = runtimecontract.StableWorkspaceRuntimeQuiescenceID(token)
	record.RuntimeQuiescenceAck = &workspacemodel.WorkspaceDeletionRuntimeQuiescenceAck{Token: token}
	record.RunRetiredAck = &workspacemodel.WorkspaceDeletionRunRetiredAck{
		FenceRevision: 4, WorkspaceRunGeneration: 2, QuiescenceID: token.QuiescenceID, RuntimeInventoryHash: token.RuntimeInventoryHash,
	}
	for _, owner := range workspacemodel.WorkspaceDeletionRequiredSealOwners() {
		record.OwnerSealAcks = append(record.OwnerSealAcks, workspacemodel.WorkspaceDeletionOwnerSealAck{
			OwnerModuleID: owner, FenceID: owner + "-fence", Revision: 1, AckHash: owner + "-seal-ack", SealedAt: now,
		})
	}
	for _, owner := range workspacemodel.WorkspaceDeletionRequiredPurgeOwners() {
		record.OwnerPurgeAcks = append(record.OwnerPurgeAcks, workspacemodel.WorkspaceDeletionOwnerPurgeAck{
			OwnerModuleID: owner, PurgeID: owner + "-purge", Revision: 2, AckHash: owner + "-purge-ack", PurgeProofHash: owner + "-proof", PurgedAt: now,
		})
	}
	workspace := &workspacemodel.Workspace{
		Revision: 21, ID: workspaceID, Title: "target", State: common.WorkspaceStateActive,
		DeliverableDirectory: deliverable, InternalDirectory: internal,
		TemplateID: "template-1", ProfileID: "profile-1", DefaultSoulID: "soul-target",
		SoulBindings: map[string]common.SoulID{"planning": "soul-target"}, Deletion: &record,
	}
	if err := record.Validate(workspaceID); err != nil {
		t.Fatalf("cleanup fixture: %v", err)
	}
	cleanupID := workspacemodel.StableWorkspaceDeletionCleanupID(record)
	if cleanupID == "" {
		t.Fatal("cleanup fixture has empty cleanup ID")
	}
	return workspace, repository.WorkspaceDeletionMaterialCleanupScope{
		WorkspaceID: workspaceID, DeletionID: record.DeletionID, DeletionGeneration: record.DeletionGeneration,
		IntentHash: record.IntentHash, ExpectedWorkspaceRevision: workspace.Revision,
		ExpectedDeletionRevision: record.Revision, CleanupID: cleanupID,
	}
}

func workspaceIndexEntryForTest(t *testing.T, repositories WorkspaceScopedFileRepositorySet, workspaceID common.WorkspaceID) workspaceIndexEntry {
	t.Helper()
	concrete := repositories.Workspaces.(*workspaceScopedWorkspaceRepository)
	entries, err := concrete.store.listWorkspaceIndexEntries()
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if entry.WorkspaceID == workspaceID {
			return entry
		}
	}
	t.Fatalf("Workspace %s is absent from index", workspaceID)
	return workspaceIndexEntry{}
}

func workspaceListContainsForTest(items []*workspacemodel.Workspace, workspaceID common.WorkspaceID) bool {
	for _, item := range items {
		if item != nil && item.ID == workspaceID {
			return true
		}
	}
	return false
}

func mutateWorkspaceCleanupScope(scope repository.WorkspaceDeletionMaterialCleanupScope, mutate func(*repository.WorkspaceDeletionMaterialCleanupScope)) repository.WorkspaceDeletionMaterialCleanupScope {
	mutate(&scope)
	return scope
}

func workspaceIndexForTest(t *testing.T, repositories WorkspaceScopedFileRepositorySet) workspaceIndex {
	t.Helper()
	concrete := repositories.Workspaces.(*workspaceScopedWorkspaceRepository)
	shared := workspaceIndexLock(concrete.store.workspaceIndexPath())
	shared.Lock()
	defer shared.Unlock()
	concrete.store.indexMu.Lock()
	defer concrete.store.indexMu.Unlock()
	idx, err := concrete.store.loadWorkspaceIndexLocked()
	if err != nil {
		t.Fatal(err)
	}
	return cloneWorkspaceIndex(idx)
}

func assertOtherWorkspaceDeletionMaterialUnchanged(t *testing.T, repositories WorkspaceScopedFileRepositorySet, expected *workspacemodel.Workspace, expectedIndex workspaceIndexEntry) {
	t.Helper()
	current, err := repositories.Workspaces.Get(context.Background(), expected.ID)
	if err != nil || !reflect.DeepEqual(current, expected) {
		t.Fatalf("other Workspace material changed: Workspace=%+v want=%+v err=%v", current, expected, err)
	}
	currentIndex := workspaceIndexEntryForTest(t, repositories, expected.ID)
	if !reflect.DeepEqual(currentIndex, expectedIndex) {
		t.Fatalf("other Workspace index changed: before=%+v after=%+v", expectedIndex, currentIndex)
	}
}
