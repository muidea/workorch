package file

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	run "github.com/muidea/workorch/internal/modules/blocks/run/pkg/models"
	"github.com/muidea/workorch/internal/pkg/common"
	rc "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

func TestColdRunInventoryRetainsOriginalBytesAndMaterializesOnlyOnAggregateRead(t *testing.T) {
	for _, indent := range []bool{false, true} {
		t.Run(map[bool]string{false: "compact", true: "indented"}[indent], func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "run.json")
			original := run.Run{ID: "run", WorkspaceID: "ws", Revision: 8, WorkspaceRunGeneration: 3, State: common.RunStateFailed, RuntimeState: &rc.RuntimeStateRecord{StateRevision: 7, ProcessedEventIDs: []string{" <&\"quoted\\\n 中文 ", "second"}}}
			original.RuntimeStateHash = rc.StableRuntimeStateRecordHash(*original.RuntimeState)
			var raw []byte
			if indent {
				raw, _ = json.MarshalIndent(map[common.RunID]run.Run{original.ID: original}, "", "  ")
			} else {
				raw, _ = json.Marshal(map[common.RunID]run.Run{original.ID: original})
			}
			if err := os.WriteFile(path, raw, 0600); err != nil {
				t.Fatal(err)
			}
			repo := NewRunRepository(path)
			facts, err := repo.ListInventory(context.Background(), "ws")
			if err != nil || len(facts) != 1 || !facts[0].HasRuntimeState || facts[0].RuntimeStateRevision != 7 {
				t.Fatalf("cold inventory: %+v %v", facts, err)
			}
			cache := mapCacheEntry(path)
			cache.mu.RLock()
			_, lazy := cache.items.(runInventoryPhysicalMap)
			cache.mu.RUnlock()
			if !lazy {
				t.Fatal("inventory decoded historical Runtime graph")
			}
			// Concurrent narrow/full readers share the original file publication lock.
			var wg sync.WaitGroup
			for range 8 {
				wg.Go(func() {
					if _, err := repo.ListInventory(context.Background(), ""); err != nil {
						t.Error(err)
					}
					if _, err := repo.GetByWorkspaceID(context.Background(), "ws", "run"); err != nil {
						t.Error(err)
					}
				})
			}
			wg.Wait()
			item, err := repo.GetByWorkspaceID(context.Background(), "ws", "run")
			if err != nil || !reflect.DeepEqual(*item.RuntimeState, *original.RuntimeState) {
				t.Fatalf("aggregate materialization: %v", err)
			}
			item.RuntimeState.ProcessedEventIDs[0] = "consumer mutation"
			next, err := repo.GetByWorkspaceID(context.Background(), "ws", "run")
			if err != nil || next.RuntimeState.ProcessedEventIDs[0] != original.RuntimeState.ProcessedEventIDs[0] {
				t.Fatal("materialized source aliased caller")
			}
			after, err := os.ReadFile(path)
			if err != nil || !bytes.Equal(raw, after) {
				t.Fatal("read rewrote physical source")
			}
			if foreign, err := repo.ListInventory(context.Background(), "other"); err != nil || len(foreign) != 0 {
				t.Fatal("inventory crossed workspace")
			}
		})
	}
}

func TestColdRunInventoryRejectsOriginalStateCorruptionBeforeProjection(t *testing.T) {
	for _, scenario := range []string{"hash", "body", "unknown-run-field", "truncated", "missing-state"} {
		t.Run(scenario, func(t *testing.T) {
			original := run.Run{ID: "run", WorkspaceID: "ws", RuntimeState: &rc.RuntimeStateRecord{StateRevision: 1, ProcessedEventIDs: []string{"original"}}}
			original.RuntimeStateHash = rc.StableRuntimeStateRecordHash(*original.RuntimeState)
			switch scenario {
			case "hash":
				original.RuntimeStateHash = "wrong"
			case "body":
				original.RuntimeState.ProcessedEventIDs[0] = "changed"
			case "missing-state":
				original.RuntimeState = nil
			}
			raw, _ := json.Marshal(map[common.RunID]run.Run{original.ID: original})
			if scenario == "unknown-run-field" {
				raw = bytes.Replace(raw, []byte(`"Revision":`), []byte(`"UnknownAuthority":true,"Revision":`), 1)
			}
			if scenario == "truncated" {
				raw = raw[:len(raw)-2]
			}
			path := filepath.Join(t.TempDir(), "run.json")
			if err := os.WriteFile(path, raw, 0600); err != nil {
				t.Fatal(err)
			}
			if _, err := NewRunRepository(path).ListInventory(context.Background(), ""); err == nil {
				t.Fatal("invalid original entered lifecycle inventory")
			}
		})
	}
}

func TestExactRunReadKeepsUnselectedHistoryOpaque(t *testing.T) {
	path := filepath.Join(t.TempDir(), "run.json")
	originals := map[common.RunID]run.Run{}
	for _, spec := range []struct {
		id    common.RunID
		state common.RunState
	}{
		{id: "selected", state: common.RunStateActive},
		{id: "history", state: common.RunStateFailed},
	} {
		item := run.Run{ID: spec.id, WorkspaceID: "ws", State: spec.state, RuntimeState: &rc.RuntimeStateRecord{StateRevision: 3}}
		item.RuntimeStateHash = rc.StableRuntimeStateRecordHash(*item.RuntimeState)
		originals[spec.id] = item
	}
	raw, _ := json.Marshal(originals)
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	repo := NewRunRepository(path)
	if _, err := repo.GetByWorkspaceID(context.Background(), "foreign", "selected"); err != common.ErrNotFound {
		t.Fatalf("scope=%v", err)
	}
	base, err := repo.GetRuntimeStateWriteBase(context.Background(), "ws", "selected")
	if err != nil || base.RuntimeStateRevision != 3 || base.Run == nil || base.Run.RuntimeState != nil {
		t.Fatalf("selected write base=%+v %v", base, err)
	}
	if _, err := repo.GetByWorkspaceID(context.Background(), "ws", "selected"); err != nil {
		t.Fatal(err)
	}
	cache := mapCacheEntry(path)
	cache.mu.RLock()
	images, ok := cache.items.(runInventoryPhysicalMap)
	if !ok || images["selected"].aggregate == nil || images["history"].aggregate != nil || len(images["history"].raw) == 0 {
		t.Error("exact read materialized historical graph")
	}
	cache.mu.RUnlock()
	items, err := repo.List(context.Background())
	if err != nil || len(items) != 2 {
		t.Fatalf("explicit full read: %d %v", len(items), err)
	}
	after, _ := os.ReadFile(path)
	if !bytes.Equal(raw, after) {
		t.Fatal("materialization rewrote original")
	}
}

func TestCompareAndSwapRuntimeStateKeepsHistoricalRunsUnmaterializedAndByteCanonical(t *testing.T) {
	ctx := context.Background()
	for _, indentCold := range []bool{false, true} {
		name := "compact"
		if indentCold {
			name = "indented"
		}
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "runs.json")
			defer EvictMapFileCache(path)

			seedRepo := NewRunRepository(path)
			hist := &run.Run{
				ID:           run.WorkspaceRunID(1),
				WorkspaceID:  "ws-history",
				State:        common.RunStateCompleted,
				RuntimeState: &rc.RuntimeStateRecord{StateRevision: 5, ProcessedEventIDs: []string{"hist <&>\n中文"}},
			}
			active := &run.Run{
				ID:           run.WorkspaceRunID(1),
				WorkspaceID:  "ws-active",
				State:        common.RunStateActive,
				RuntimeState: &rc.RuntimeStateRecord{StateRevision: 1, ProcessedEventIDs: []string{"init"}},
			}
			// Give each run a unique ID across workspaces via distinct generation indices.
			hist.ID = "run-history-1"
			active.ID = "run-active-1"
			if err := seedRepo.Create(ctx, hist); err != nil {
				t.Fatalf("create hist: %v", err)
			}
			if err := seedRepo.Create(ctx, active); err != nil {
				t.Fatalf("create active: %v", err)
			}
			histSnapshot := cloneRun(hist)

			if indentCold {
				all, err := loadRunMap(path)
				if err != nil {
					t.Fatal(err)
				}
				indented, err := json.MarshalIndent(all, "", "  ")
				if err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, indented, 0o644); err != nil {
					t.Fatal(err)
				}
			}
			EvictMapFileCache(path)

			repo := NewRunRepository(path)
			wsRuns, err := repo.ListByWorkspaceID(ctx, "ws-active")
			if err != nil {
				t.Fatalf("ListByWorkspaceID: %v", err)
			}
			if len(wsRuns) != 1 || wsRuns[0].ID != active.ID {
				t.Fatalf("wsRuns = %+v, want only %q", wsRuns, active.ID)
			}

			cache := mapCacheEntry(path)
			cache.mu.RLock()
			images, ok := cache.items.(runInventoryPhysicalMap)
			if !ok || images[hist.ID].aggregate != nil || len(images[hist.ID].raw) == 0 || images[active.ID].aggregate == nil {
				cache.mu.RUnlock()
				t.Fatalf("cold ListByWorkspaceID improperly materialized history or missed active: ok=%v histAgg=%v activeAgg=%v", ok, images[hist.ID].aggregate != nil, images[active.ID].aggregate != nil)
			}
			cache.mu.RUnlock()

			current := wsRuns[0]
			for step := uint64(1); step <= 3; step++ {
				next := cloneRun(current)
				next.RuntimeState.StateRevision = step + 1
				next.RuntimeState.ProcessedEventIDs = append(next.RuntimeState.ProcessedEventIDs, string([]rune{'s', rune('0' + step)})+" <&>\n中文")
				if err := repo.CompareAndSwapRuntimeState(ctx, next, current.Revision, step); err != nil {
					t.Fatalf("CAS step %d: %v", step, err)
				}
				current = next

				cache.mu.RLock()
				images, ok = cache.items.(runInventoryPhysicalMap)
				histAggNil := images[hist.ID].aggregate == nil
				histCanonical := images[hist.ID].rawCanonical
				cache.mu.RUnlock()
				if !ok || !histAggNil || !histCanonical {
					t.Fatalf("CAS step %d unexpected cache state: physical=%v histAggNil=%v histCanonical=%v", step, ok, histAggNil, histCanonical)
				}

				gotBytes, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				expectedRef := cloneRun(current)
				expectedItems := map[common.RunID]run.Run{
					hist.ID:   *cloneRun(histSnapshot),
					active.ID: *expectedRef,
				}
				wantBytes, err := marshalRunRuntimeWrite(expectedItems, expectedRef)
				if err != nil {
					t.Fatal(err)
				}
				if !bytes.Equal(gotBytes, wantBytes) {
					t.Fatalf("CAS step %d on-disk JSON differs from canonical marshalRunRuntimeWrite (got %d bytes, want %d)", step, len(gotBytes), len(wantBytes))
				}
			}

			EvictMapFileCache(path)
			reloaded, err := NewRunRepository(path).List(ctx)
			if err != nil || len(reloaded) != 2 {
				t.Fatalf("cold List after CAS: len=%d err=%v", len(reloaded), err)
			}
			for _, item := range reloaded {
				switch item.ID {
				case hist.ID:
					if !reflect.DeepEqual(item, histSnapshot) {
						t.Fatalf("historical Run mutated:\ngot  %+v\nwant %+v", item, histSnapshot)
					}
				case active.ID:
					if !reflect.DeepEqual(item, current) {
						t.Fatalf("active Run mismatch:\ngot  %+v\nwant %+v", item, current)
					}
				default:
					t.Fatalf("unexpected Run ID %q", item.ID)
				}
			}
		})
	}
}

func TestTerminalSingleRunEvictsRawAndAggregateWhileServingInventory(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "run.json")
	defer EvictMapFileCache(path)

	repo := NewRunRepository(path)
	active := &run.Run{
		ID:           run.WorkspaceRunID(1),
		WorkspaceID:  "ws-term",
		State:        common.RunStateActive,
		RuntimeState: &rc.RuntimeStateRecord{StateRevision: 1, ProcessedEventIDs: []string{"init"}},
	}
	if err := repo.Create(ctx, active); err != nil {
		t.Fatalf("create active: %v", err)
	}

	// Step 1: advance RuntimeState via CompareAndSwapRuntimeState while active.
	step2 := cloneRun(active)
	step2.RuntimeState.StateRevision = 2
	step2.RuntimeState.ProcessedEventIDs = append(step2.RuntimeState.ProcessedEventIDs, "failed")
	if err := repo.CompareAndSwapRuntimeState(ctx, step2, active.Revision, 1); err != nil {
		t.Fatalf("CAS runtime state: %v", err)
	}
	// Step 2: transition single-Run file to terminal via CompareAndSwap.
	failed := cloneRun(step2)
	failed.State = common.RunStateFailed
	if err := repo.CompareAndSwap(ctx, failed, step2.Revision); err != nil {
		t.Fatalf("CAS to failed: %v", err)
	}

	cache := mapCacheEntry(path)
	cache.mu.RLock()
	images, ok := cache.items.(runInventoryPhysicalMap)
	if !ok {
		cache.mu.RUnlock()
		t.Fatalf("expected physical cache map after terminal CAS")
	}
	img := images[failed.ID]
	cache.mu.RUnlock()
	if img.aggregate != nil || img.raw != nil || img.alloc != nil || img.prevAlloc != nil || img.stateRaw != nil || img.bootstrapRaw != nil {
		t.Fatalf("terminal single run retained heavy payloads in cache: agg=%v raw=%d alloc=%d prevAlloc=%d", img.aggregate != nil, len(img.raw), len(img.alloc), len(img.prevAlloc))
	}

	// Cold ListInventory on terminal single-Run validates integrity, serves inventory, and retains no raw/aggregate.
	EvictMapFileCache(path)
	facts, err := repo.ListInventory(ctx, "ws-term")
	if err != nil || len(facts) != 1 || facts[0].RuntimeStateRevision != 2 || facts[0].State != common.RunStateFailed {
		t.Fatalf("cold terminal inventory = %+v err=%v", facts, err)
	}
	cache = mapCacheEntry(path)
	cache.mu.RLock()
	images = cache.items.(runInventoryPhysicalMap)
	coldImg := images[failed.ID]
	cache.mu.RUnlock()
	if coldImg.aggregate != nil || coldImg.raw != nil {
		t.Fatalf("cold ListInventory pinned terminal single run bytes/aggregate: agg=%v raw=%d", coldImg.aggregate != nil, len(coldImg.raw))
	}

	// Full reads work from disk without pinning raw or aggregate in cache.
	got, err := repo.GetByWorkspaceID(ctx, "ws-term", failed.ID)
	if err != nil || !reflect.DeepEqual(got.RuntimeState, failed.RuntimeState) {
		t.Fatalf("GetByWorkspaceID terminal run mismatch: %v", err)
	}
	listed, err := repo.ListByWorkspaceID(ctx, "ws-term")
	if err != nil || len(listed) != 1 || !reflect.DeepEqual(listed[0].RuntimeState, failed.RuntimeState) {
		t.Fatalf("ListByWorkspaceID terminal run mismatch: %v", err)
	}
	base, err := repo.GetRuntimeStateWriteBase(ctx, "ws-term", failed.ID)
	if err != nil || base.RuntimeStateRevision != 2 || base.Run == nil || base.Run.State != common.RunStateFailed {
		t.Fatalf("GetRuntimeStateWriteBase terminal run mismatch: %+v err=%v", base, err)
	}
	casRev, casState, err := repo.GetRuntimeStateCASPrecondition(ctx, "ws-term", failed.ID)
	if err != nil || casRev != failed.Revision || casState != common.RunStateFailed {
		t.Fatalf("GetRuntimeStateCASPrecondition terminal run mismatch: rev=%d state=%q err=%v", casRev, casState, err)
	}
	cache.mu.RLock()
	images = cache.items.(runInventoryPhysicalMap)
	afterReadImg := images[failed.ID]
	cache.mu.RUnlock()
	if afterReadImg.aggregate != nil || afterReadImg.raw != nil {
		t.Fatalf("on-demand terminal read pinned aggregate/raw in cache: agg=%v raw=%d", afterReadImg.aggregate != nil, len(afterReadImg.raw))
	}
}

func TestTerminalCASPreconditionUsesMetadataCacheAndValidatesColdLoad(t *testing.T) {
	ctx := common.ContextWithRuntimeWorkspaceID(context.Background(), "ws-cas-term")
	dir := t.TempDir()
	path := filepath.Join(dir, "runs.json")
	t.Cleanup(func() { EvictMapFileCache(path) })

	repo := NewRunRepository(path)
	active := &run.Run{
		ID:                  run.WorkspaceRunID(1),
		WorkspaceID:         "ws-cas-term",
		GoalID:              "goal-1",
		DoDID:               "dod-1",
		DefinitionRevision:  "def-1",
		StartupInputHash:    "startup-cas",
		ActivationRequestID: "req-cas-1",
		State:               common.RunStateActive,
		RuntimeState:        &rc.RuntimeStateRecord{StateRevision: 1},
	}
	if err := repo.Create(ctx, active); err != nil {
		t.Fatal(err)
	}
	step2 := cloneRun(active)
	step2.RuntimeState.StateRevision = 2
	if err := repo.CompareAndSwapRuntimeState(ctx, step2, active.Revision, 1); err != nil {
		t.Fatal(err)
	}
	failed := cloneRun(step2)
	failed.State = common.RunStateFailed
	if err := repo.CompareAndSwap(ctx, failed, step2.Revision); err != nil {
		t.Fatal(err)
	}

	// Compacted terminal single-Run has nil aggregate/raw, yet CAS precondition
	// resolves directly from validated metadata cache without re-reading disk.
	diskBytes, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	casRev, casState, err := repo.GetRuntimeStateCASPrecondition(ctx, "ws-cas-term", failed.ID)
	if err != nil || casRev != failed.Revision || casState != common.RunStateFailed {
		t.Fatalf("warm GetRuntimeStateCASPrecondition = (%d, %q, %v), want (%d, %q, nil)", casRev, casState, err, failed.Revision, common.RunStateFailed)
	}
	cache := mapCacheEntry(path)
	cache.mu.RLock()
	images := cache.items.(runInventoryPhysicalMap)
	img := images[failed.ID]
	cache.mu.RUnlock()
	if img.aggregate != nil || img.raw != nil {
		t.Fatalf("CAS precondition materialized heavy payloads: agg=%v raw=%d", img.aggregate != nil, len(img.raw))
	}

	// Cold load still validates physical integrity before serving CAS precondition.
	corrupted := strings.Replace(string(diskBytes), failed.RuntimeStateHash, "runtime-state-deadbeef", 1)
	if corrupted == string(diskBytes) {
		t.Fatal("failed to tamper RuntimeStateHash in test fixture")
	}
	if err := os.WriteFile(path, []byte(corrupted), 0o644); err != nil {
		t.Fatal(err)
	}
	EvictMapFileCache(path)
	if _, _, err := repo.GetRuntimeStateCASPrecondition(ctx, "ws-cas-term", failed.ID); !errors.Is(err, run.ErrRuntimeStateIntegrity) {
		t.Fatalf("cold tampered GetRuntimeStateCASPrecondition err = %v, want ErrRuntimeStateIntegrity", err)
	}
}

func TestPreparationHistoryAndReceiptReadAvoidRuntimeStateMaterialization(t *testing.T) {
	path := filepath.Join(t.TempDir(), "runs.json")
	ctx := common.ContextWithRuntimeWorkspaceID(context.Background(), "ws-prep")
	repo := NewRunRepository(path)

	bootstrap := rc.RuntimeBootstrap{
		Definition: rc.RuntimeDefinitionContext{
			GoalID:           "goal-1",
			DoDID:            "dod-1",
			Revision:         "def-1",
			StartupInputHash: "startup-prep",
		},
	}
	failed := &run.Run{
		WorkspaceID:         "ws-prep",
		GoalID:              "goal-1",
		DoDID:               "dod-1",
		DefinitionRevision:  "def-1",
		StartupInputHash:    "startup-prep",
		ActivationRequestID: "req-prep-1",
		State:               common.RunStateFailed,
		RuntimeBootstrap:    &bootstrap,
		RuntimeState: &rc.RuntimeStateRecord{
			StateRevision:     5,
			ProcessedEventIDs: []string{"ev-1", "ev-2"},
		},
	}
	if err := repo.CreateNextWorkspaceRun(ctx, failed); err != nil {
		t.Fatal(err)
	}
	hash, err := run.ExecutionIntentPayloadHash(failed.WorkspaceID, failed.ActivationRequestID, *failed.RuntimeBootstrap)
	if err != nil {
		t.Fatal(err)
	}
	receipt := run.WorkspaceExecutionIntentReceipt{
		Version:     run.WorkspaceExecutionIntentReceiptVersion,
		PayloadHash: hash,
		RecordedAt:  time.Now().UTC(),
		Admission: rc.RuntimeExecutionIntentAdmission{
			WorkspaceID: "ws-prep",
			RunID:       failed.ID,
			RequestID:   "req-prep-1",
			Kind:        rc.RuntimeExecutionIntentRestart,
			Outcome:     rc.RuntimeExecutionIntentReconciliationRequested,
			Reason:      rc.RuntimeExecutionIntentReasonNewRunActivated,
		},
	}
	failed.ExecutionIntentReceipts = []run.WorkspaceExecutionIntentReceipt{receipt}
	if err := repo.CompareAndSwap(ctx, failed, failed.Revision); err != nil {
		t.Fatal(err)
	}

	// Evict cache to simulate cold process / cold workspace restart.
	EvictMapFileCache(path)
	repo = NewRunRepository(path)

	history, err := repo.ObserveWorkspacePreparationHistory(ctx, "ws-prep")
	if err != nil || history.GenerationHead != 1 || history.RunCount != 1 {
		t.Fatalf("ObserveWorkspacePreparationHistory = %+v err=%v", history, err)
	}
	gotReceipt, err := repo.ReadWorkspaceExecutionIntentReceipt(ctx, "ws-prep", "req-prep-1")
	if err != nil || gotReceipt == nil || gotReceipt.PayloadHash != hash {
		t.Fatalf("ReadWorkspaceExecutionIntentReceipt = %+v err=%v", gotReceipt, err)
	}

	cache := mapCacheEntry(path)
	cache.mu.RLock()
	images := cache.items.(runInventoryPhysicalMap)
	img := images[failed.ID]
	cache.mu.RUnlock()
	if img.aggregate != nil || img.raw != nil {
		t.Fatalf("preparation/receipt read materialized aggregate or retained raw JSON: agg=%v raw=%d", img.aggregate != nil, len(img.raw))
	}
	if img.envelope == nil || len(img.envelope.ExecutionIntentReceipts) != 1 {
		t.Fatalf("warm envelope cache was not populated: %+v", img.envelope)
	}

	// Update via CompareAndSwap invalidates stale envelope and rebuilds fresh envelope cleanly.
	reloaded, err := repo.GetByWorkspaceID(ctx, "ws-prep", failed.ID)
	if err != nil {
		t.Fatal(err)
	}
	reloaded.FailureReason = "updated failure reason"
	if err := repo.CompareAndSwap(ctx, reloaded, reloaded.Revision); err != nil {
		t.Fatal(err)
	}
	cache.mu.RLock()
	afterWriteImages := cache.items.(runInventoryPhysicalMap)
	afterWriteImg := afterWriteImages[failed.ID]
	cache.mu.RUnlock()
	if afterWriteImg.raw != nil || afterWriteImg.aggregate != nil {
		t.Fatalf("terminal CompareAndSwap retained heavy payloads: raw=%d agg=%v", len(afterWriteImg.raw), afterWriteImg.aggregate != nil)
	}
	if afterWriteImg.envelope == nil || afterWriteImg.envelope.Revision != reloaded.Revision {
		t.Fatalf("CompareAndSwap did not rebuild fresh cached envelope: got=%+v wantRevision=%d", afterWriteImg.envelope, reloaded.Revision)
	}
	if updatedHistory, err := repo.ObserveWorkspacePreparationHistory(ctx, "ws-prep"); err != nil || updatedHistory.GenerationHead != 1 || updatedHistory.RunCount != 1 {
		t.Fatalf("post-update history = %+v err=%v", updatedHistory, err)
	}
	// Corrupt disk bytes to prove post-write ObserveWorkspacePreparationHistory /
	// ReadWorkspaceExecutionIntentReceipt read from the freshly rebuilt envelope.
	if err := os.WriteFile(path, []byte("not-json"), 0o644); err != nil {
		t.Fatal(err)
	}
	gotPostWriteReceipt, err := repo.ReadWorkspaceExecutionIntentReceipt(ctx, "ws-prep", "req-prep-1")
	if err != nil || gotPostWriteReceipt == nil || gotPostWriteReceipt.PayloadHash != hash {
		t.Fatalf("post-write cached ReadWorkspaceExecutionIntentReceipt = %+v err=%v", gotPostWriteReceipt, err)
	}
}

func TestColdListInventoryPopulatesPreparationEnvelopeWithoutRawRetention(t *testing.T) {
	path := filepath.Join(t.TempDir(), "runs.json")
	ctx := common.ContextWithRuntimeWorkspaceID(context.Background(), "ws-cold-env")
	repo := NewRunRepository(path)

	bootstrap := rc.RuntimeBootstrap{
		Definition: rc.RuntimeDefinitionContext{
			GoalID:           "goal-1",
			DoDID:            "dod-1",
			Revision:         "def-1",
			StartupInputHash: "startup-cold-env",
		},
	}
	failed := &run.Run{
		WorkspaceID:         "ws-cold-env",
		GoalID:              "goal-1",
		DoDID:               "dod-1",
		DefinitionRevision:  "def-1",
		StartupInputHash:    "startup-cold-env",
		ActivationRequestID: "req-cold-1",
		State:               common.RunStateFailed,
		RuntimeBootstrap:    &bootstrap,
		RuntimeState: &rc.RuntimeStateRecord{
			StateRevision:     5,
			ProcessedEventIDs: []string{"ev-1"},
		},
	}
	if err := repo.CreateNextWorkspaceRun(ctx, failed); err != nil {
		t.Fatal(err)
	}
	hash, err := run.ExecutionIntentPayloadHash(failed.WorkspaceID, failed.ActivationRequestID, *failed.RuntimeBootstrap)
	if err != nil {
		t.Fatal(err)
	}
	failed.ExecutionIntentReceipts = []run.WorkspaceExecutionIntentReceipt{{
		Version:     run.WorkspaceExecutionIntentReceiptVersion,
		PayloadHash: hash,
		RecordedAt:  time.Now().UTC(),
		Admission: rc.RuntimeExecutionIntentAdmission{
			WorkspaceID: "ws-cold-env",
			RunID:       failed.ID,
			RequestID:   "req-cold-1",
			Kind:        rc.RuntimeExecutionIntentRestart,
			Outcome:     rc.RuntimeExecutionIntentReconciliationRequested,
			Reason:      rc.RuntimeExecutionIntentReasonNewRunActivated,
		},
	}}
	if err := repo.CompareAndSwap(ctx, failed, failed.Revision); err != nil {
		t.Fatal(err)
	}

	EvictMapFileCache(path)
	repo = NewRunRepository(path)
	items, err := repo.ListInventory(ctx, "ws-cold-env")
	if err != nil || len(items) != 1 || items[0].ID != failed.ID {
		t.Fatalf("cold ListInventory = %+v err=%v", items, err)
	}

	cache := mapCacheEntry(path)
	cache.mu.RLock()
	img := cache.items.(runInventoryPhysicalMap)[failed.ID]
	cache.mu.RUnlock()
	if img.raw != nil || img.aggregate != nil {
		t.Fatalf("cold terminal inventory did not compact raw/aggregate: raw=%d agg=%v", len(img.raw), img.aggregate != nil)
	}
	if img.envelope == nil || len(img.envelope.ExecutionIntentReceipts) != 1 || img.envelope.ExecutionIntentReceipts[0].Admission.RequestID != "req-cold-1" {
		t.Fatalf("cold ListInventory did not populate envelope: %+v", img.envelope)
	}

	// Ensure subsequent preparation/receipt reads use the cached envelope without re-reading disk.
	if err := os.WriteFile(path, []byte("not-json"), 0o644); err != nil {
		t.Fatal(err)
	}
	history, err := repo.ObserveWorkspacePreparationHistory(ctx, "ws-cold-env")
	if err != nil || history.GenerationHead != 1 || history.RunCount != 1 {
		t.Fatalf("ObserveWorkspacePreparationHistory = %+v err=%v", history, err)
	}
	gotReceipt, err := repo.ReadWorkspaceExecutionIntentReceipt(ctx, "ws-cold-env", "req-cold-1")
	if err != nil || gotReceipt == nil || gotReceipt.PayloadHash != hash {
		t.Fatalf("ReadWorkspaceExecutionIntentReceipt = %+v err=%v", gotReceipt, err)
	}

	// Map key vs ID mismatch must not bypass ReadPreparationEnvelopes conflict check.
	EvictMapFileCache(path)
	mismatched := map[common.RunID]run.Run{"wrong-key": *failed}
	raw, err := json.Marshal(mismatched)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, raw, 0o644); err != nil {
		t.Fatal(err)
	}
	repo = NewRunRepository(path)
	if _, err := repo.ObserveWorkspacePreparationHistory(ctx, "ws-cold-env"); err == nil {
		t.Fatal("expected ErrConflict on mismatched map key vs Run.ID")
	}
}

func TestColdListInventoryPopulatesEnvelopeForSupersededTerminalRun(t *testing.T) {
	path := filepath.Join(t.TempDir(), "runs.json")
	defer EvictMapFileCache(path)
	ctx := common.ContextWithRuntimeWorkspaceID(context.Background(), "ws-cold-sup")
	repo := NewRunRepository(path)

	bootstrap := rc.RuntimeBootstrap{
		Definition: rc.RuntimeDefinitionContext{
			GoalID:           "goal-1",
			DoDID:            "dod-1",
			Revision:         "def-1",
			StartupInputHash: "startup-cold-sup",
		},
	}
	superseded := &run.Run{
		WorkspaceID:        "ws-cold-sup",
		GoalID:             "goal-1",
		DoDID:              "dod-1",
		DefinitionRevision: "def-1",
		StartupInputHash:   "startup-cold-sup",
		State:              common.RunStateFailed,
		Lineage: run.RunLineage{
			SuccessorRunID: "run-002",
			LineageState:   run.RunLineageStateSuperseded,
		},
		TerminalResultID: "ws-cold-sup/run-001/result/dod-assessment",
		TerminalDelivery: &rc.RuntimeTerminalDeliveryIdentity{
			TerminalDeliveryID:  "td-1",
			WorkspaceID:         "ws-cold-sup",
			RunID:               "run-001",
			AuthoritySnapshotID: "authority-1",
			DefinitionRevision:  "def-1",
			EvidenceRevision:    "runtime-evidence-00000000000000000001",
			DispatchID:          "authority-1",
			Outcome:             rc.TerminalOutcome{Kind: rc.TerminalOutcomeKindFailed, Code: "provider_transport_exhausted"},
		},
		RuntimeBootstrap: &bootstrap,
		RuntimeState: &rc.RuntimeStateRecord{
			StateRevision:     5,
			ProcessedEventIDs: []string{"ev-1"},
		},
	}
	if err := repo.CreateNextWorkspaceRun(ctx, superseded); err != nil {
		t.Fatal(err)
	}
	intent := run.ReplacementIntent{
		RequestID:            "req-sup-1",
		WorkspaceID:          "ws-cold-sup",
		GoalID:               "goal-1",
		DoDID:                "dod-1",
		DefinitionRevision:   "def-1",
		StartupInputHash:     "startup-cold-sup",
		Bootstrap:            &bootstrap,
		ReconciliationScope:  rc.RuntimeCWIReconciliationScopeWorkspaceFull,
		Kind:                 rc.RuntimeTerminationSuperseded,
		Reason:               "workspace execution restart/req-sup-1",
		State:                run.ReplacementIntentCompleted,
		TerminalDeliveryID:   "td-1",
		RuntimeStateRevision: 5,
		SuccessorRunID:       "run-002",
		AcknowledgedAt:       time.Now().UTC().Format(time.RFC3339Nano),
	}
	intent.Recovery = run.ReplacementRecoveryLease{
		RequestID:   intent.RequestID,
		IntentHash:  run.StableReplacementIntentHash(intent),
		Stage:       run.ReplacementRecoverySuccessorMaterialization,
		State:       run.ReplacementRecoveryCompleted,
		Generation:  1,
		MaxAttempts: 8,
	}
	hash, err := run.ExecutionIntentPayloadHash(superseded.WorkspaceID, intent.RequestID, bootstrap)
	if err != nil {
		t.Fatal(err)
	}
	superseded.ReplacementIntent = &intent
	superseded.ExecutionIntentReceipts = []run.WorkspaceExecutionIntentReceipt{{
		Version:     run.WorkspaceExecutionIntentReceiptVersion,
		PayloadHash: hash,
		RecordedAt:  time.Now().UTC(),
		Admission: rc.RuntimeExecutionIntentAdmission{
			WorkspaceID: "ws-cold-sup",
			RunID:       superseded.ID,
			RequestID:   intent.RequestID,
			Kind:        rc.RuntimeExecutionIntentRestart,
			Outcome:     rc.RuntimeExecutionIntentReplacementPending,
			Reason:      rc.RuntimeExecutionIntentReasonTerminalPredecessorSuccessorRequested,
		},
	}}
	if err := repo.CompareAndSwap(ctx, superseded, superseded.Revision); err != nil {
		t.Fatal(err)
	}

	EvictMapFileCache(path)
	repo = NewRunRepository(path)
	items, err := repo.ListInventory(ctx, "ws-cold-sup")
	if err != nil || len(items) != 1 || !items[0].HasTerminalDelivery || !items[0].HasReplacementIntent {
		t.Fatalf("cold ListInventory = %+v err=%v", items, err)
	}

	cache := mapCacheEntry(path)
	cache.mu.RLock()
	img := cache.items.(runInventoryPhysicalMap)[superseded.ID]
	cache.mu.RUnlock()
	if img.raw != nil || img.aggregate != nil {
		t.Fatalf("cold terminal superseded run did not compact raw/aggregate: raw=%d agg=%v", len(img.raw), img.aggregate != nil)
	}
	if img.envelope == nil || !img.envelope.HasReplacementIntent || len(img.envelope.ExecutionIntentReceipts) != 1 {
		t.Fatalf("cold ListInventory failed to populate superseded terminal envelope (missing TerminalDelivery decode?): %+v", img.envelope)
	}

	// Prove ObserveWorkspacePreparationHistory & ReadWorkspaceExecutionIntentReceipt hit warm envelope without disk.
	if err := os.WriteFile(path, []byte("not-json"), 0o644); err != nil {
		t.Fatal(err)
	}
	history, err := repo.ObserveWorkspacePreparationHistory(ctx, "ws-cold-sup")
	if err != nil || history.GenerationHead != 1 || history.RunCount != 1 || history.ReplacementCount != 1 {
		t.Fatalf("ObserveWorkspacePreparationHistory = %+v err=%v", history, err)
	}
	gotReceipt, err := repo.ReadWorkspaceExecutionIntentReceipt(ctx, "ws-cold-sup", "req-sup-1")
	if err != nil || gotReceipt == nil || gotReceipt.PayloadHash != hash {
		t.Fatalf("ReadWorkspaceExecutionIntentReceipt = %+v err=%v", gotReceipt, err)
	}
}

func TestTerminalReplacementPendingRetentionSingleflightAndCompareAndSwapSpanReuse(t *testing.T) {
	ctx := common.ContextWithRuntimeWorkspaceID(context.Background(), "ws-term-pending")
	path := filepath.Join(t.TempDir(), "runs.json")
	t.Cleanup(func() { EvictMapFileCache(path) })

	repo := NewRunRepository(path)
	largeEvent := strings.Repeat("terminal-pending-event-", 200)
	bootstrap := rc.RuntimeBootstrap{
		Definition: rc.RuntimeDefinitionContext{
			GoalID:           "goal-1",
			DoDID:            "dod-1",
			Revision:         "def-1",
			StartupInputHash: "startup-term-pending",
		},
	}
	item := &run.Run{
		WorkspaceID:        "ws-term-pending",
		GoalID:             "goal-1",
		DoDID:              "dod-1",
		DefinitionRevision: "def-1",
		StartupInputHash:   "startup-term-pending",
		State:              common.RunStateFailed,
		TerminalResultID:   "ws-term-pending/run-001/result/dod-assessment",
		TerminalDelivery: &rc.RuntimeTerminalDeliveryIdentity{
			TerminalDeliveryID:  "td-pending-1",
			WorkspaceID:         "ws-term-pending",
			RunID:               "run-001",
			AuthoritySnapshotID: "auth-1",
			DefinitionRevision:  "def-1",
			EvidenceRevision:    "runtime-evidence-00000000000000000001",
			DispatchID:          "auth-1",
			Outcome:             rc.TerminalOutcome{Kind: rc.TerminalOutcomeKindFailed, Code: "provider_transport_exhausted"},
		},
		RuntimeBootstrap: &bootstrap,
		RuntimeState: &rc.RuntimeStateRecord{
			StateRevision:     4,
			ProcessedEventIDs: []string{largeEvent, largeEvent + "-2"},
			TerminalMaterialSeal: &rc.RuntimeTerminalMaterialSeal{
				GenerationStateRevision: 4,
				Identity: rc.RuntimeTerminalDeliveryIdentity{
					TerminalDeliveryID:  "td-pending-1",
					WorkspaceID:         "ws-term-pending",
					RunID:               "run-001",
					AuthoritySnapshotID: "auth-1",
					DefinitionRevision:  "def-1",
					EvidenceRevision:    "runtime-evidence-00000000000000000001",
					DispatchID:          "auth-1",
					Outcome:             rc.TerminalOutcome{Kind: rc.TerminalOutcomeKindFailed, Code: "provider_transport_exhausted"},
				},
			},
			DeliveryAcknowledgements: []rc.RuntimeDeliveryAcknowledgement{
				{TerminalDeliveryID: "td-pending-1", Owner: rc.RuntimeDeliveryOwnerResult, ResultID: "ws-term-pending/run-001/result/dod-assessment"},
				{TerminalDeliveryID: "td-pending-1", Owner: rc.RuntimeDeliveryOwnerWorkspace},
				{TerminalDeliveryID: "td-pending-1", Owner: rc.RuntimeDeliveryOwnerRun},
			},
		},
	}
	if err := repo.CreateNextWorkspaceRun(ctx, item); err != nil {
		t.Fatalf("CreateNextWorkspaceRun: %v", err)
	}

	// Mark ReplacementIntentTerminationAcknowledged -> terminal single-Run must retain warm cache across CompareAndSwap.
	pending := cloneRun(item)
	intent := run.ReplacementIntent{
		RequestID:            "req-pending-1",
		WorkspaceID:          "ws-term-pending",
		GoalID:               "goal-1",
		DoDID:                "dod-1",
		DefinitionRevision:   "def-1",
		StartupInputHash:     "startup-term-pending",
		Bootstrap:            &bootstrap,
		ReconciliationScope:  rc.RuntimeCWIReconciliationScopeWorkspaceFull,
		Kind:                 rc.RuntimeTerminationSuperseded,
		Reason:               "restart pending",
		State:                run.ReplacementIntentTerminationAcknowledged,
		TerminalDeliveryID:   "td-pending-1",
		RuntimeStateRevision: 4,
	}
	intent.Recovery = run.ReplacementRecoveryLease{
		RequestID:   intent.RequestID,
		IntentHash:  run.StableReplacementIntentHash(intent),
		Stage:       run.ReplacementRecoverySuccessorMaterialization,
		State:       run.ReplacementRecoveryRunning,
		Generation:  1,
		MaxAttempts: 8,
		LastError:   "attempt-1",
	}
	pending.ReplacementIntent = &intent
	if err := repo.CompareAndSwap(ctx, pending, item.Revision); err != nil {
		t.Fatalf("CompareAndSwap pending: %v", err)
	}

	cache := mapCacheEntry(path)
	cache.mu.RLock()
	images, ok := cache.items.(runInventoryPhysicalMap)
	imgPending := images[pending.ID]
	cache.mu.RUnlock()
	if !ok || imgPending.aggregate == nil || len(imgPending.stateRaw) == 0 || !shouldKeepTerminalRunCached(imgPending) {
		t.Fatalf("expected warm terminal pending cache retention: ok=%v agg=%v stateRaw=%d", ok, imgPending.aggregate != nil, len(imgPending.stateRaw))
	}

	// Tampered RuntimeState must still fail ValidateRuntimeStatePreserved even on fast CAS path.
	tampered := cloneRun(pending)
	tampered.RuntimeState.ProcessedEventIDs = append([]string(nil), pending.RuntimeState.ProcessedEventIDs...)
	tampered.RuntimeState.ProcessedEventIDs[0] = "tampered-event"
	if err := repo.CompareAndSwap(ctx, tampered, pending.Revision); err == nil {
		t.Fatal("CompareAndSwap accepted tampered RuntimeState")
	}

	// Valid lease update reuses frozen state spans and preserves exact RuntimeStateHash.
	updatedPending := cloneRun(pending)
	updatedPending.ReplacementIntent.Recovery.LastError = "attempt-2"
	if err := repo.CompareAndSwap(ctx, updatedPending, pending.Revision); err != nil {
		t.Fatalf("CompareAndSwap lease update: %v", err)
	}

	// Transition ReplacementIntent to Completed (with all 3 delivery ACKs present) -> cache must compact.
	completed := cloneRun(updatedPending)
	completed.ReplacementIntent.State = run.ReplacementIntentCompleted
	completed.ReplacementIntent.Recovery.State = run.ReplacementRecoveryCompleted
	completed.ReplacementIntent.SuccessorRunID = "run-002"
	completed.ReplacementIntent.AcknowledgedAt = time.Now().UTC().Format(time.RFC3339Nano)
	completed.Lineage = run.RunLineage{SuccessorRunID: "run-002", LineageState: run.RunLineageStateSuperseded}
	if err := repo.CompareAndSwap(ctx, completed, updatedPending.Revision); err != nil {
		t.Fatalf("CompareAndSwap completed: %v", err)
	}
	cache.mu.RLock()
	images = cache.items.(runInventoryPhysicalMap)
	imgCompleted := images[completed.ID]
	cache.mu.RUnlock()
	if imgCompleted.raw != nil || imgCompleted.aggregate != nil {
		t.Fatalf("expected compacted cache after ReplacementIntentCompleted: raw=%d agg=%v", len(imgCompleted.raw), imgCompleted.aggregate != nil)
	}

	// Evict cache and verify concurrent cold GetByWorkspaceID coalesces safely via singleflight + detached clones.
	EvictMapFileCache(path)
	coldRepo := NewRunRepository(path)
	var wg sync.WaitGroup
	results := make([]*run.Run, 8)
	errs := make([]error, 8)
	for i := range 8 {
		wg.Go(func() {
			results[i], errs[i] = coldRepo.GetByWorkspaceID(ctx, "ws-term-pending", completed.ID)
		})
	}
	wg.Wait()
	for i := range 8 {
		if errs[i] != nil {
			t.Fatalf("concurrent GetByWorkspaceID[%d]: %v", i, errs[i])
		}
		if results[i].RuntimeStateHash != item.RuntimeStateHash || !reflect.DeepEqual(*results[i].RuntimeState, *item.RuntimeState) {
			t.Fatalf("concurrent GetByWorkspaceID[%d] state mismatch", i)
		}
	}
	// Mutating one returned clone must not affect another or subsequent LRU hits.
	results[0].RuntimeState.ProcessedEventIDs[0] = "caller-mutated"
	again, err := coldRepo.GetByWorkspaceID(ctx, "ws-term-pending", completed.ID)
	if err != nil || again.RuntimeState.ProcessedEventIDs[0] != largeEvent {
		t.Fatalf("LRU cached clone aliased caller mutation: err=%v first=%q", err, again.RuntimeState.ProcessedEventIDs[0])
	}

	// Verify terminalDecodeLRU never exceeds maxTerminalDecodeCacheEntries even across distinct Run files.
	for i := 0; i < maxTerminalDecodeCacheEntries+2; i++ {
		otherDir := t.TempDir()
		otherPath := filepath.Join(otherDir, "runs.json")
		t.Cleanup(func() { EvictMapFileCache(otherPath) })
		otherRepo := NewRunRepository(otherPath)
		otherItem := cloneRun(completed)
		otherItem.ID = ""
		otherItem.Revision = 0
		otherItem.WorkspaceRunGeneration = 0
		otherItem.WorkspaceID = common.WorkspaceID("ws-lru-" + string(rune('a'+i)))
		otherItem.RuntimeState.ProcessedEventIDs = []string{largeEvent, "distinct-" + string(rune('a'+i))}
		if err := otherRepo.CreateNextWorkspaceRun(common.ContextWithRuntimeWorkspaceID(ctx, otherItem.WorkspaceID), otherItem); err != nil {
			t.Fatalf("other CreateNextWorkspaceRun[%d]: %v", i, err)
		}
		EvictMapFileCache(otherPath)
		if _, err := NewRunRepository(otherPath).GetByWorkspaceID(ctx, otherItem.WorkspaceID, otherItem.ID); err != nil {
			t.Fatalf("other cold GetByWorkspaceID[%d]: %v", i, err)
		}
	}
	terminalDecodeMu.Lock()
	lruLen := len(terminalDecodeLRU)
	terminalDecodeMu.Unlock()
	if lruLen > maxTerminalDecodeCacheEntries {
		t.Fatalf("terminalDecodeLRU exceeded cap: len=%d max=%d", lruLen, maxTerminalDecodeCacheEntries)
	}

	// Verify cold terminal decode runs outside cache.mu so ListInventory / GetRuntimeStateCASPrecondition
	// do not block behind an inflight GetByWorkspaceID on the same file.
	EvictMapFileCache(path)
	inflightRepo := NewRunRepository(path)
	if _, err := inflightRepo.ListInventory(ctx, "ws-term-pending"); err != nil {
		t.Fatalf("warm metadata ListInventory: %v", err)
	}
	predecoded, err := decodeRunPhysicalFromDiskStreaming(path, completed.ID)
	if err != nil {
		t.Fatalf("decodeRunPhysicalFromDiskStreaming: %v", err)
	}
	inflightKey := terminalDecodeKey{
		path:             filepath.Clean(path),
		id:               completed.ID,
		revision:         completed.Revision,
		runtimeStateHash: completed.RuntimeStateHash,
	}
	inflightCall := &terminalDecodeInflightCall{done: make(chan struct{})}
	terminalDecodeMu.Lock()
	terminalDecodeInflight[inflightKey] = inflightCall
	terminalDecodeMu.Unlock()
	t.Cleanup(func() {
		terminalDecodeMu.Lock()
		if cur := terminalDecodeInflight[inflightKey]; cur == inflightCall {
			delete(terminalDecodeInflight, inflightKey)
		}
		terminalDecodeMu.Unlock()
	})

	getDone := make(chan error, 1)
	go func() {
		gotInflight, getErr := inflightRepo.GetByWorkspaceID(ctx, "ws-term-pending", completed.ID)
		if getErr == nil && gotInflight.RuntimeStateHash != completed.RuntimeStateHash {
			getErr = errors.New("inflight decoded hash mismatch")
		}
		getDone <- getErr
	}()

	// ListInventory & GetRuntimeStateCASPrecondition must succeed promptly while GetByWorkspaceID waits on decode.
	metaDone := make(chan error, 1)
	go func() {
		if _, invErr := inflightRepo.ListInventory(ctx, "ws-term-pending"); invErr != nil {
			metaDone <- invErr
			return
		}
		_, _, casErr := inflightRepo.GetRuntimeStateCASPrecondition(ctx, "ws-term-pending", completed.ID)
		metaDone <- casErr
	}()
	select {
	case metaErr := <-metaDone:
		if metaErr != nil {
			t.Fatalf("metadata read while terminal decode inflight: %v", metaErr)
		}
	case <-time.After(time.Second):
		t.Fatal("ListInventory/GetRuntimeStateCASPrecondition blocked on cache.mu during inflight terminal decode")
	}

	terminalDecodeMu.Lock()
	delete(terminalDecodeInflight, inflightKey)
	inflightCall.run = predecoded
	close(inflightCall.done)
	terminalDecodeMu.Unlock()

	select {
	case getErr := <-getDone:
		if getErr != nil {
			t.Fatalf("inflight GetByWorkspaceID: %v", getErr)
		}
	case <-time.After(time.Second):
		t.Fatal("inflight GetByWorkspaceID did not complete after call.done closed")
	}
}

func TestDecodeRunPhysicalImageSingleflightRespectsContextCancel(t *testing.T) {
	wsID := common.WorkspaceID("ws-cancel")
	liveCtx := common.ContextWithRuntimeWorkspaceID(context.Background(), wsID)
	path := filepath.Join(t.TempDir(), "runs.json")
	t.Cleanup(func() { EvictMapFileCache(path) })

	repo := NewRunRepository(path)
	item := &run.Run{
		WorkspaceID:        wsID,
		GoalID:             "goal-cancel",
		DoDID:              "dod-cancel",
		DefinitionRevision: "def-cancel",
		StartupInputHash:   "startup-cancel",
		State:              common.RunStateFailed,
		TerminalResultID:   "ws-cancel/run-001/result/dod-assessment",
		RuntimeBootstrap: &rc.RuntimeBootstrap{
			Definition: rc.RuntimeDefinitionContext{
				GoalID:           "goal-cancel",
				DoDID:            "dod-cancel",
				Revision:         "def-cancel",
				StartupInputHash: "startup-cancel",
			},
		},
		RuntimeState: &rc.RuntimeStateRecord{
			StateRevision:     2,
			ProcessedEventIDs: []string{"ev-cancel-1"},
		},
	}
	if err := repo.CreateNextWorkspaceRun(liveCtx, item); err != nil {
		t.Fatalf("CreateNextWorkspaceRun: %v", err)
	}
	t.Cleanup(func() { evictTerminalDecodeCache(path, item.ID) })

	inflightKey := terminalDecodeKey{
		path:             filepath.Clean(path),
		id:               item.ID,
		revision:         item.Revision,
		runtimeStateHash: item.RuntimeStateHash,
	}

	// Case A: pre-cancelled context must fail fast without leaking an inflight entry.
	evictTerminalDecodeCache(path, item.ID)
	EvictMapFileCache(path)
	preCancelledCtx, cancelPre := context.WithCancel(liveCtx)
	cancelPre()
	if _, err := NewRunRepository(path).GetByWorkspaceID(preCancelledCtx, wsID, item.ID); !errors.Is(err, context.Canceled) {
		t.Fatalf("pre-cancelled GetByWorkspaceID err = %v, want context.Canceled", err)
	}
	terminalDecodeMu.Lock()
	_, leaked := terminalDecodeInflight[inflightKey]
	terminalDecodeMu.Unlock()
	if leaked {
		t.Fatal("pre-cancelled decode left stale entry in terminalDecodeInflight")
	}
	if got, err := NewRunRepository(path).GetByWorkspaceID(liveCtx, wsID, item.ID); err != nil || got.RuntimeStateHash != item.RuntimeStateHash {
		t.Fatalf("live GetByWorkspaceID after pre-cancel failed: err=%v hash=%q", err, got.RuntimeStateHash)
	}

	// Case B: waiter blocked on existing inflight decode must unblock on ctx.Done().
	evictTerminalDecodeCache(path, item.ID)
	EvictMapFileCache(path)
	waitRepo := NewRunRepository(path)
	if _, err := waitRepo.ListInventory(liveCtx, wsID); err != nil {
		t.Fatalf("ListInventory: %v", err)
	}
	inflightCall := &terminalDecodeInflightCall{done: make(chan struct{})}
	closedCall := false
	terminalDecodeMu.Lock()
	terminalDecodeInflight[inflightKey] = inflightCall
	terminalDecodeMu.Unlock()
	t.Cleanup(func() {
		terminalDecodeMu.Lock()
		if cur := terminalDecodeInflight[inflightKey]; cur == inflightCall {
			delete(terminalDecodeInflight, inflightKey)
		}
		if !closedCall {
			close(inflightCall.done)
			closedCall = true
		}
		terminalDecodeMu.Unlock()
	})

	waiterCtx, cancelWaiter := context.WithCancel(liveCtx)
	waiterErrCh := make(chan error, 1)
	go func() {
		_, err := waitRepo.GetByWorkspaceID(waiterCtx, wsID, item.ID)
		waiterErrCh <- err
	}()
	time.Sleep(20 * time.Millisecond)
	cancelWaiter()

	select {
	case err := <-waiterErrCh:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("cancelled waiter err = %v, want context.Canceled", err)
		}
	case <-time.After(time.Second):
		t.Fatal("blocked singleflight waiter did not honor ctx.Done()")
	}

	terminalDecodeMu.Lock()
	delete(terminalDecodeInflight, inflightKey)
	close(inflightCall.done)
	closedCall = true
	terminalDecodeMu.Unlock()

	if got, err := waitRepo.GetByWorkspaceID(liveCtx, wsID, item.ID); err != nil || got.RuntimeStateHash != item.RuntimeStateHash {
		t.Fatalf("live GetByWorkspaceID after waiter cancel failed: err=%v hash=%q", err, got.RuntimeStateHash)
	}
}

func TestLoadRunPhysicalImagesForCASDetachesReturnedCurrentFromCache(t *testing.T) {
	wsID := common.WorkspaceID("ws-cas-detach")
	ctx := common.ContextWithRuntimeWorkspaceID(context.Background(), wsID)
	path := filepath.Join(t.TempDir(), "runs.json")
	t.Cleanup(func() { EvictMapFileCache(path) })

	repo := NewRunRepository(path)
	item := &run.Run{
		WorkspaceID:        wsID,
		GoalID:             "goal-cas",
		DoDID:              "dod-cas",
		DefinitionRevision: "def-cas",
		StartupInputHash:   "startup-cas",
		State:              common.RunStateFailed,
		TerminalResultID:   "ws-cas-detach/run-001/result/dod-assessment",
		RuntimeBootstrap: &rc.RuntimeBootstrap{
			Definition: rc.RuntimeDefinitionContext{
				GoalID:           "goal-cas",
				DoDID:            "dod-cas",
				Revision:         "def-cas",
				StartupInputHash: "startup-cas",
			},
		},
		RuntimeState: &rc.RuntimeStateRecord{
			StateRevision:     3,
			ProcessedEventIDs: []string{"ev-orig-1"},
		},
	}
	if err := repo.CreateNextWorkspaceRun(ctx, item); err != nil {
		t.Fatalf("CreateNextWorkspaceRun: %v", err)
	}
	t.Cleanup(func() { evictTerminalDecodeCache(path, item.ID) })

	evictTerminalDecodeCache(path, item.ID)
	EvictMapFileCache(path)

	warmed, err := repo.GetByWorkspaceID(ctx, wsID, item.ID)
	if err != nil {
		t.Fatalf("warm GetByWorkspaceID: %v", err)
	}

	key := terminalDecodeKey{
		path:             filepath.Clean(path),
		id:               item.ID,
		revision:         item.Revision,
		runtimeStateHash: item.RuntimeStateHash,
	}
	cachedBefore := lookupTerminalDecodeCache(key)
	if cachedBefore == nil {
		t.Fatal("expected terminalDecodeCache to retain cold decoded terminal Run")
	}

	_, current, err := loadRunPhysicalImagesForCAS(ctx, path, wsID, item.ID, warmed.Revision)
	if err != nil {
		t.Fatalf("loadRunPhysicalImagesForCAS: %v", err)
	}
	if current.RuntimeBootstrap != cachedBefore.RuntimeBootstrap {
		t.Fatalf("expected CAS read to reuse immutable RuntimeBootstrap pointer without deep clone")
	}

	// Mutate CAS-returned aggregate metadata & RuntimeState fields in place.
	current.State = common.RunStateActive
	current.TerminalResultID = "mutated-result"
	current.RuntimeState.StateRevision = 999
	current.RuntimeState.ProcessedEventIDs[0] = "mutated-ev"

	cached := lookupTerminalDecodeCache(key)
	if cached == nil {
		t.Fatal("terminalDecodeCache unexpectedly evicted")
	}
	if cached.State != common.RunStateFailed || cached.TerminalResultID != item.TerminalResultID ||
		cached.RuntimeState.StateRevision != 3 || cached.RuntimeState.ProcessedEventIDs[0] != "ev-orig-1" {
		t.Fatalf("CAS current mutation polluted terminalDecodeCache: state=%s result=%q rev=%d ev=%v",
			cached.State, cached.TerminalResultID, cached.RuntimeState.StateRevision, cached.RuntimeState.ProcessedEventIDs)
	}

	got, err := repo.GetByWorkspaceID(ctx, wsID, item.ID)
	if err != nil {
		t.Fatalf("post-mutation GetByWorkspaceID: %v", err)
	}
	if got.State != common.RunStateFailed || got.TerminalResultID != item.TerminalResultID ||
		got.RuntimeState.StateRevision != 3 || got.RuntimeState.ProcessedEventIDs[0] != "ev-orig-1" ||
		got.RuntimeStateHash != item.RuntimeStateHash {
		t.Fatalf("CAS current mutation polluted persisted/cached Run read: %+v", got)
	}
}

func TestLoadRunPhysicalImagesForCASColdDecodeReleasesCacheLockHonorsCancelAndDetectsConflict(t *testing.T) {
	wsID := common.WorkspaceID("ws-cas-cold")
	liveCtx := common.ContextWithRuntimeWorkspaceID(context.Background(), wsID)
	path := filepath.Join(t.TempDir(), "runs.json")
	t.Cleanup(func() { EvictMapFileCache(path) })

	repo := NewRunRepository(path)
	item := &run.Run{
		WorkspaceID:        wsID,
		GoalID:             "goal-cas-cold",
		DoDID:              "dod-cas-cold",
		DefinitionRevision: "def-cas-cold",
		StartupInputHash:   "startup-cas-cold",
		State:              common.RunStateFailed,
		TerminalResultID:   "ws-cas-cold/run-001/result/dod-assessment",
		RuntimeBootstrap: &rc.RuntimeBootstrap{
			Definition: rc.RuntimeDefinitionContext{
				GoalID:           "goal-cas-cold",
				DoDID:            "dod-cas-cold",
				Revision:         "def-cas-cold",
				StartupInputHash: "startup-cas-cold",
			},
		},
		RuntimeState: &rc.RuntimeStateRecord{
			StateRevision:     5,
			ProcessedEventIDs: []string{"ev-cas-cold-1"},
		},
	}
	if err := repo.CreateNextWorkspaceRun(liveCtx, item); err != nil {
		t.Fatalf("CreateNextWorkspaceRun: %v", err)
	}
	t.Cleanup(func() { evictTerminalDecodeCache(path, item.ID) })

	key := terminalDecodeKey{
		path:             filepath.Clean(path),
		id:               item.ID,
		revision:         item.Revision,
		runtimeStateHash: item.RuntimeStateHash,
	}

	predecoded, err := decodeRunPhysicalFromDiskStreaming(path, item.ID)
	if err != nil {
		t.Fatalf("decodeRunPhysicalFromDiskStreaming: %v", err)
	}

	// Subtest 1: while loadRunPhysicalImagesForCAS blocks on cold decode inflight,
	// cache.mu must be released (ListInventory / CASPrecondition do not block)
	// and ctx.Done() must cancel cleanly.
	evictTerminalDecodeCache(path, item.ID)
	EvictMapFileCache(path)
	if _, err := repo.ListInventory(liveCtx, wsID); err != nil {
		t.Fatalf("ListInventory: %v", err)
	}
	call1 := &terminalDecodeInflightCall{done: make(chan struct{})}
	call1Closed := false
	terminalDecodeMu.Lock()
	terminalDecodeInflight[key] = call1
	terminalDecodeMu.Unlock()
	t.Cleanup(func() {
		terminalDecodeMu.Lock()
		if cur := terminalDecodeInflight[key]; cur == call1 {
			delete(terminalDecodeInflight, key)
		}
		if !call1Closed {
			close(call1.done)
			call1Closed = true
		}
		terminalDecodeMu.Unlock()
	})

	casCtx, cancelCAS := context.WithCancel(liveCtx)
	casErrCh := make(chan error, 1)
	go func() {
		_, _, casErr := loadRunPhysicalImagesForCAS(casCtx, path, wsID, item.ID, item.Revision)
		casErrCh <- casErr
	}()

	metaErrCh := make(chan error, 1)
	go func() {
		if _, invErr := repo.ListInventory(liveCtx, wsID); invErr != nil {
			metaErrCh <- invErr
			return
		}
		_, _, preErr := repo.GetRuntimeStateCASPrecondition(liveCtx, wsID, item.ID)
		metaErrCh <- preErr
	}()
	select {
	case metaErr := <-metaErrCh:
		if metaErr != nil {
			t.Fatalf("metadata read blocked/failed during CAS cold decode: %v", metaErr)
		}
	case <-time.After(time.Second):
		t.Fatal("ListInventory/GetRuntimeStateCASPrecondition blocked on cache.mu during CAS cold decode")
	}

	cancelCAS()
	select {
	case casErr := <-casErrCh:
		if !errors.Is(casErr, context.Canceled) {
			t.Fatalf("cancelled CAS cold decode err = %v, want context.Canceled", casErr)
		}
	case <-time.After(time.Second):
		t.Fatal("loadRunPhysicalImagesForCAS did not honor ctx.Done() while blocked on inflight decode")
	}

	terminalDecodeMu.Lock()
	delete(terminalDecodeInflight, key)
	close(call1.done)
	call1Closed = true
	terminalDecodeMu.Unlock()

	// Subtest 2: if cache.items[id] advances revision while cache.mu was released
	// for cold decode, post-decode re-validation must return common.ErrConflict.
	evictTerminalDecodeCache(path, item.ID)
	EvictMapFileCache(path)
	if _, err := repo.ListInventory(liveCtx, wsID); err != nil {
		t.Fatalf("ListInventory (conflict setup): %v", err)
	}
	call2 := &terminalDecodeInflightCall{done: make(chan struct{})}
	call2Closed := false
	terminalDecodeMu.Lock()
	terminalDecodeInflight[key] = call2
	terminalDecodeMu.Unlock()
	t.Cleanup(func() {
		terminalDecodeMu.Lock()
		if cur := terminalDecodeInflight[key]; cur == call2 {
			delete(terminalDecodeInflight, key)
		}
		if !call2Closed {
			close(call2.done)
			call2Closed = true
		}
		terminalDecodeMu.Unlock()
	})

	conflictErrCh := make(chan error, 1)
	go func() {
		_, _, casErr := loadRunPhysicalImagesForCAS(liveCtx, path, wsID, item.ID, item.Revision)
		conflictErrCh <- casErr
	}()
	time.Sleep(20 * time.Millisecond)

	cache := mapCacheEntry(path)
	cache.mu.Lock()
	if curItems, ok := cache.items.(runInventoryPhysicalMap); ok {
		if curImg, found := curItems[item.ID]; found {
			curImg.metadata.Revision++
			curItems[item.ID] = curImg
		}
	}
	cache.mu.Unlock()

	terminalDecodeMu.Lock()
	delete(terminalDecodeInflight, key)
	call2.run = predecoded
	close(call2.done)
	call2Closed = true
	terminalDecodeMu.Unlock()

	select {
	case conflictErr := <-conflictErrCh:
		if !errors.Is(conflictErr, common.ErrConflict) {
			t.Fatalf("post-decode stale CAS re-check err = %v, want common.ErrConflict", conflictErr)
		}
	case <-time.After(time.Second):
		t.Fatal("loadRunPhysicalImagesForCAS did not finish after inflight completion")
	}
}

func loadRunMap(path string) (map[common.RunID]run.Run, error) {
	return loadRunMapContext(context.Background(), path)
}
