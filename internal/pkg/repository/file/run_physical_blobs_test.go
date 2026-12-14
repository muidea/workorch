package file

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"

	run "github.com/muidea/workorch/internal/modules/blocks/run/pkg/models"
	"github.com/muidea/workorch/internal/pkg/common"
	rc "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

func testBlobDigestForStringValue(t *testing.T, s string) (string, []byte) {
	t.Helper()
	raw, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]), raw
}

func TestRunPhysicalBlobsDedupSavingsAndColdReload(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	path := filepath.Join(dir, "run.json")
	t.Cleanup(func() { EvictMapFileCache(path) })

	repo := NewRunRepository(path)
	repeated := strings.Repeat("shared-payload-segment-", 800) // ~18.4 KiB
	events := make([]string, 20)
	for i := range events {
		events[i] = repeated
	}
	item := &run.Run{
		ID:          "run-dedup",
		WorkspaceID: "ws-dedup",
		State:       common.RunStateActive,
		RuntimeState: &rc.RuntimeStateRecord{
			StateRevision:     1,
			ProcessedEventIDs: events,
		},
	}
	if err := repo.Create(ctx, item); err != nil {
		t.Fatalf("Create: %v", err)
	}

	canonical, err := json.Marshal(map[common.RunID]run.Run{item.ID: *item})
	if err != nil {
		t.Fatal(err)
	}
	diskBytes, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if float64(len(diskBytes)) >= float64(len(canonical))*0.4 {
		t.Fatalf("expected >60%% size savings: disk=%d canonical=%d", len(diskBytes), len(canonical))
	}
	if !bytes.Contains(diskBytes, runPhysicalBlobMarker) {
		t.Fatalf("expected blob references in run.json")
	}

	blobsDir := filepath.Join(dir, runPhysicalBlobsDirName)
	dirInfo, err := os.Lstat(blobsDir)
	if err != nil || !dirInfo.IsDir() {
		t.Fatalf("blobs dir stat = %v err=%v", dirInfo, err)
	}
	entries, err := os.ReadDir(blobsDir)
	if err != nil || len(entries) != 1 {
		t.Fatalf("blobs entries = %+v err=%v, want 1", entries, err)
	}
	digestHex, _ := testBlobDigestForStringValue(t, repeated)
	if entries[0].Name() != digestHex+".blob" {
		t.Fatalf("blob filename = %q, want %s.blob", entries[0].Name(), digestHex)
	}
	blobInfo, err := os.Lstat(filepath.Join(blobsDir, entries[0].Name()))
	if err != nil {
		t.Fatal(err)
	}
	if perm := blobInfo.Mode().Perm(); perm != 0o600 {
		t.Fatalf("blob permissions = %o, want 0600", perm)
	}

	EvictMapFileCache(path)
	coldRepo := NewRunRepository(path)

	inv, err := coldRepo.ListInventory(ctx, "ws-dedup")
	if err != nil || len(inv) != 1 || inv[0].RuntimeStateRevision != 1 {
		t.Fatalf("cold ListInventory = %+v err=%v", inv, err)
	}
	envs, err := coldRepo.ReadPreparationEnvelopes(ctx)
	if err != nil || len(envs) != 1 || envs[0].ID != item.ID {
		t.Fatalf("cold ReadPreparationEnvelopes = %+v err=%v", envs, err)
	}
	got, err := coldRepo.GetByWorkspaceID(ctx, "ws-dedup", item.ID)
	if err != nil {
		t.Fatalf("cold GetByWorkspaceID: %v", err)
	}
	if got.RuntimeStateHash != item.RuntimeStateHash || !reflect.DeepEqual(*got.RuntimeState, *item.RuntimeState) {
		t.Fatalf("cold reloaded state mismatch: gotHash=%q wantHash=%q", got.RuntimeStateHash, item.RuntimeStateHash)
	}
	all, err := coldRepo.List(ctx)
	if err != nil || len(all) != 1 || all[0].RuntimeStateHash != item.RuntimeStateHash {
		t.Fatalf("cold List = %+v err=%v", all, err)
	}
}

func TestRunPhysicalBlobsSpecialCharsLiteralCollisionKeySafetyAndHistoricalPlainJSON(t *testing.T) {
	ctx := context.Background()

	t.Run("special_chars_and_literal_marker_strings", func(t *testing.T) {
		dir := t.TempDir()
		path := filepath.Join(dir, "run.json")
		t.Cleanup(func() { EvictMapFileCache(path) })

		repo := NewRunRepository(path)
		smallLiteralMarker := `{"$workorch_blob":"` + strings.Repeat("a", 64) + `","bytes":9999}`
		largeLiteralMarker := smallLiteralMarker + strings.Repeat(" <>&\u2028\n\"中文", 250)
		item := &run.Run{
			ID:          "run-special",
			WorkspaceID: "ws-special",
			State:       common.RunStateActive,
			RuntimeState: &rc.RuntimeStateRecord{
				StateRevision:     2,
				ProcessedEventIDs: []string{smallLiteralMarker, largeLiteralMarker},
			},
		}
		if err := repo.Create(ctx, item); err != nil {
			t.Fatalf("Create: %v", err)
		}
		EvictMapFileCache(path)
		reloaded, err := NewRunRepository(path).GetByWorkspaceID(ctx, "ws-special", item.ID)
		if err != nil {
			t.Fatalf("GetByWorkspaceID: %v", err)
		}
		if reloaded.RuntimeStateHash != item.RuntimeStateHash || !reflect.DeepEqual(*reloaded.RuntimeState, *item.RuntimeState) {
			t.Fatalf("special char roundtrip mismatch")
		}
	})

	t.Run("large_object_key_never_externalized_and_subthreshold_skips_blobs_dir", func(t *testing.T) {
		dir := t.TempDir()
		path := filepath.Join(dir, "run.json")
		largeKey := strings.Repeat("k", 2500)
		canonical := []byte(`{"` + largeKey + `":"ok"}`)
		out, err := externalizeRunPhysicalBlobs(path, canonical)
		if err != nil {
			t.Fatalf("externalizeRunPhysicalBlobs: %v", err)
		}
		if !bytes.Equal(out, canonical) {
			t.Fatalf("object key was unexpectedly modified")
		}
		if _, err := os.Lstat(filepath.Join(dir, runPhysicalBlobsDirName)); !os.IsNotExist(err) {
			t.Fatalf("blobs dir created when no values externalized: err=%v", err)
		}
	})

	t.Run("historical_plain_json_with_large_strings_loads_untouched", func(t *testing.T) {
		dir := t.TempDir()
		path := filepath.Join(dir, "run.json")
		t.Cleanup(func() { EvictMapFileCache(path) })

		item := run.Run{
			ID:                     "run-hist",
			WorkspaceID:            "ws-hist",
			Revision:               3,
			WorkspaceRunGeneration: 1,
			State:                  common.RunStateCompleted,
			RuntimeState: &rc.RuntimeStateRecord{
				StateRevision:     4,
				ProcessedEventIDs: []string{strings.Repeat("historical-plain-", 400)},
			},
		}
		item.RuntimeStateHash = rc.StableRuntimeStateRecordHash(*item.RuntimeState)
		plainBytes, err := json.Marshal(map[common.RunID]run.Run{item.ID: item})
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, plainBytes, 0o644); err != nil {
			t.Fatal(err)
		}
		got, err := NewRunRepository(path).GetByWorkspaceID(ctx, "ws-hist", item.ID)
		if err != nil || got.RuntimeStateHash != item.RuntimeStateHash {
			t.Fatalf("historical load = %v hash=%v", err, got)
		}
		after, err := os.ReadFile(path)
		if err != nil || !bytes.Equal(plainBytes, after) {
			t.Fatal("historical plain JSON file was modified on read")
		}
		if _, err := os.Lstat(filepath.Join(dir, runPhysicalBlobsDirName)); !os.IsNotExist(err) {
			t.Fatalf("blobs dir should not exist after reading historical plain JSON: err=%v", err)
		}
	})
}

func TestRunPhysicalBlobsFailClosedIntegrity(t *testing.T) {
	ctx := context.Background()
	payload := strings.Repeat("integrity-check-", 300) // ~4.8 KiB
	digestHex, rawLiteral := testBlobDigestForStringValue(t, payload)

	setupRepo := func(t *testing.T) (string, string, string) {
		t.Helper()
		dir := t.TempDir()
		path := filepath.Join(dir, "run.json")
		t.Cleanup(func() { EvictMapFileCache(path) })
		repo := NewRunRepository(path)
		item := &run.Run{
			ID:          "run-1",
			WorkspaceID: "ws-1",
			State:       common.RunStateActive,
			RuntimeState: &rc.RuntimeStateRecord{
				StateRevision:     1,
				ProcessedEventIDs: []string{payload},
			},
		}
		if err := repo.Create(ctx, item); err != nil {
			t.Fatalf("Create: %v", err)
		}
		EvictMapFileCache(path)
		blobsDir := filepath.Join(dir, runPhysicalBlobsDirName)
		return path, blobsDir, filepath.Join(blobsDir, digestHex+".blob")
	}

	assertReadFailsConflict := func(t *testing.T, path string) {
		t.Helper()
		EvictMapFileCache(path)
		repo := NewRunRepository(path)
		if _, err := repo.GetByWorkspaceID(ctx, "ws-1", "run-1"); !errors.Is(err, common.ErrConflict) {
			t.Fatalf("GetByWorkspaceID err = %v, want common.ErrConflict", err)
		}
		if _, err := repo.ListInventory(ctx, "ws-1"); !errors.Is(err, common.ErrConflict) {
			t.Fatalf("ListInventory err = %v, want common.ErrConflict", err)
		}
		if _, err := loadRunMap(path); !errors.Is(err, common.ErrConflict) {
			t.Fatalf("loadRunMap err = %v, want common.ErrConflict", err)
		}
	}

	t.Run("missing_blob", func(t *testing.T) {
		path, _, blobPath := setupRepo(t)
		if err := os.Remove(blobPath); err != nil {
			t.Fatal(err)
		}
		assertReadFailsConflict(t, path)
	})

	t.Run("tampered_same_length_blob", func(t *testing.T) {
		path, _, blobPath := setupRepo(t)
		tampered := append([]byte(nil), rawLiteral...)
		tampered[5] ^= 0x01
		if err := os.WriteFile(blobPath, tampered, 0o600); err != nil {
			t.Fatal(err)
		}
		assertReadFailsConflict(t, path)
	})

	t.Run("truncated_blob", func(t *testing.T) {
		path, _, blobPath := setupRepo(t)
		if err := os.WriteFile(blobPath, rawLiteral[:len(rawLiteral)-10], 0o600); err != nil {
			t.Fatal(err)
		}
		assertReadFailsConflict(t, path)
	})

	t.Run("invalid_json_value_in_blob", func(t *testing.T) {
		nestedBlob := []byte(fmt.Sprintf(`{"%s":"%s","bytes":%d}`, runPhysicalBlobKey, digestHex, len(rawLiteral)))
		for _, badBlob := range [][]byte{
			[]byte("123"),
			[]byte("true"),
			[]byte("null"),
			[]byte(`{"a":1}{"b":2}`),
			nestedBlob,
			[]byte(`{"a":`),
		} {
			path, blobsDir, _ := setupRepo(t)
			fakeDigest := sha256.Sum256(badBlob)
			fakeHex := hex.EncodeToString(fakeDigest[:])
			if err := os.WriteFile(filepath.Join(blobsDir, fakeHex+".blob"), badBlob, 0o600); err != nil {
				t.Fatal(err)
			}
			diskBytes, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			oldRef := fmt.Sprintf(`{"%s":"%s","bytes":%d}`, runPhysicalBlobKey, digestHex, len(rawLiteral))
			newRef := fmt.Sprintf(`{"%s":"%s","bytes":%d}`, runPhysicalBlobKey, fakeHex, len(badBlob))
			updated := bytes.ReplaceAll(diskBytes, []byte(oldRef), []byte(newRef))
			if err := os.WriteFile(path, updated, 0o644); err != nil {
				t.Fatal(err)
			}
			assertReadFailsConflict(t, path)
		}
	})

	t.Run("chunk_fail_closed", func(t *testing.T) {
		makeChunkRepo := func(t *testing.T) (string, string, string, string, []byte) {
			t.Helper()
			dir := t.TempDir()
			path := filepath.Join(dir, "run.json")
			t.Cleanup(func() { EvictMapFileCache(path) })
			repo := NewRunRepository(path)
			allocs := make([]rc.RuntimeBudgetAllocation, 70)
			for i := range allocs {
				allocs[i] = rc.RuntimeBudgetAllocation{
					AllocationID:         fmt.Sprintf("alloc-%03d-%s", i, strings.Repeat("x", 32)),
					Dimension:            "semantic_planning",
					Unit:                 "calls",
					LogicalConsumptionID: fmt.Sprintf("call-%03d", i),
					ScopeRef:             "test-scope",
					ReservedAmount:       100,
				}
			}
			item := &run.Run{
				ID:          "run-chunk",
				WorkspaceID: "ws-chunk",
				State:       common.RunStateActive,
				RuntimeState: &rc.RuntimeStateRecord{
					StateRevision:   1,
					ExecutionBudget: rc.RuntimeExecutionBudgetLedger{Allocations: allocs},
				},
			}
			if err := repo.Create(ctx, item); err != nil {
				t.Fatalf("Create: %v", err)
			}
			diskBytes, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			markerIdx := bytes.Index(diskBytes, runPhysicalBlobChunkMarker)
			if markerIdx < 0 {
				t.Fatalf("expected chunk marker in run.json")
			}
			braceStart := bytes.LastIndexByte(diskBytes[:markerIdx], '{')
			objEnd, ok := scanJSONObjectEnd(diskBytes, braceStart)
			if !ok {
				t.Fatalf("unterminated chunk ref in test fixture")
			}
			refBytes := diskBytes[braceStart:objEnd]
			ref, err := decodeStrictRunPhysicalBlobChunkRef(refBytes)
			if err != nil {
				t.Fatalf("decodeStrictRunPhysicalBlobChunkRef: %v", err)
			}
			blobsDir := filepath.Join(dir, runPhysicalBlobsDirName)
			chunkPath := filepath.Join(blobsDir, ref.Digest+".blob")
			chunkRaw, err := os.ReadFile(chunkPath)
			if err != nil {
				t.Fatal(err)
			}
			return path, blobsDir, chunkPath, string(refBytes), chunkRaw
		}
		assertChunkReadConflict := func(t *testing.T, path string) {
			t.Helper()
			EvictMapFileCache(path)
			repo := NewRunRepository(path)
			if _, err := repo.GetByWorkspaceID(ctx, "ws-chunk", "run-chunk"); !errors.Is(err, common.ErrConflict) {
				t.Fatalf("GetByWorkspaceID err = %v, want common.ErrConflict", err)
			}
			if _, err := loadRunMap(path); !errors.Is(err, common.ErrConflict) {
				t.Fatalf("loadRunMap err = %v, want common.ErrConflict", err)
			}
		}

		// Object-property position rejection
		if _, err := expandRunPhysicalBlobs(filepath.Join(t.TempDir(), "run.json"), []byte(fmt.Sprintf(`{"field":{"%s":"%s","bytes":10}}`, runPhysicalBlobChunkKey, strings.Repeat("a", 64)))); !errors.Is(err, common.ErrConflict) {
			t.Fatalf("chunk in object property err = %v, want common.ErrConflict", err)
		}

		// Empty / comma / invalid chunk interior
		for _, badChunk := range [][]byte{
			[]byte(" "),
			[]byte(","),
			[]byte(`{"a":1},`),
			[]byte(`,{"a":1}`),
			[]byte(`{"a":1}{"b":2}`),
			[]byte(`{"broken"`),
		} {
			path, blobsDir, _, refStr, _ := makeChunkRepo(t)
			sum := sha256.Sum256(badChunk)
			badHex := hex.EncodeToString(sum[:])
			if err := os.WriteFile(filepath.Join(blobsDir, badHex+".blob"), badChunk, 0o600); err != nil {
				t.Fatal(err)
			}
			diskBytes, _ := os.ReadFile(path)
			newRef := fmt.Sprintf(`{"%s":"%s","bytes":%d}`, runPhysicalBlobChunkKey, badHex, len(badChunk))
			if err := os.WriteFile(path, bytes.ReplaceAll(diskBytes, []byte(refStr), []byte(newRef)), 0o644); err != nil {
				t.Fatal(err)
			}
			assertChunkReadConflict(t, path)
		}

		// Missing, tampered, truncated, symlink chunk blob
		{
			path, _, chunkPath, _, _ := makeChunkRepo(t)
			_ = os.Remove(chunkPath)
			assertChunkReadConflict(t, path)
		}
		{
			path, _, chunkPath, _, raw := makeChunkRepo(t)
			tampered := append([]byte(nil), raw...)
			tampered[len(tampered)-2] ^= 0x01
			_ = os.WriteFile(chunkPath, tampered, 0o600)
			assertChunkReadConflict(t, path)
		}
		{
			path, _, chunkPath, _, raw := makeChunkRepo(t)
			_ = os.WriteFile(chunkPath, raw[:len(raw)-5], 0o600)
			assertChunkReadConflict(t, path)
		}
		{
			path, _, chunkPath, _, raw := makeChunkRepo(t)
			outside := filepath.Join(t.TempDir(), "sym.blob")
			_ = os.WriteFile(outside, raw, 0o600)
			_ = os.Remove(chunkPath)
			if err := os.Symlink(outside, chunkPath); err == nil {
				assertChunkReadConflict(t, path)
			}
		}

		// Malformed chunk ref
		path, _, _, refStr, chunkRaw := makeChunkRepo(t)
		ref, _ := decodeStrictRunPhysicalBlobChunkRef([]byte(refStr))
		badRef := fmt.Sprintf(`{"%s":"%s","bytes":%d,"extra":1}`, runPhysicalBlobChunkKey, ref.Digest, len(chunkRaw))
		diskBytes, _ := os.ReadFile(path)
		_ = os.WriteFile(path, bytes.ReplaceAll(diskBytes, []byte(refStr), []byte(badRef)), 0o644)
		assertChunkReadConflict(t, path)
	})

	t.Run("malformed_blob_ref_in_run_json", func(t *testing.T) {
		oldRef := fmt.Sprintf(`{"%s":"%s","bytes":%d}`, runPhysicalBlobKey, digestHex, len(rawLiteral))
		cases := []struct {
			name string
			ref  string
		}{
			{name: "extra_field", ref: fmt.Sprintf(`{"%s":"%s","bytes":%d,"extra":1}`, runPhysicalBlobKey, digestHex, len(rawLiteral))},
			{name: "bad_hex_upper", ref: fmt.Sprintf(`{"%s":"%s","bytes":%d}`, runPhysicalBlobKey, strings.ToUpper(digestHex), len(rawLiteral))},
			{name: "missing_bytes", ref: fmt.Sprintf(`{"%s":"%s"}`, runPhysicalBlobKey, digestHex)},
			{name: "case_bytes", ref: fmt.Sprintf(`{"%s":"%s","Bytes":%d}`, runPhysicalBlobKey, digestHex, len(rawLiteral))},
			{name: "duplicate_key", ref: fmt.Sprintf(`{"%s":"%s","%s":"%s","bytes":%d}`, runPhysicalBlobKey, digestHex, runPhysicalBlobKey, digestHex, len(rawLiteral))},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				path, _, _ := setupRepo(t)
				diskBytes, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, bytes.ReplaceAll(diskBytes, []byte(oldRef), []byte(tc.ref)), 0o644); err != nil {
					t.Fatal(err)
				}
				assertReadFailsConflict(t, path)
			})
		}
	})

	t.Run("symlink_blob_dir_and_file_fail_read_and_write", func(t *testing.T) {
		path, blobsDir, blobPath := setupRepo(t)
		outside := t.TempDir()
		symBlobTarget := filepath.Join(outside, "target.blob")
		if err := os.WriteFile(symBlobTarget, rawLiteral, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Remove(blobPath); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(symBlobTarget, blobPath); err != nil {
			t.Skipf("symlink unsupported: %v", err)
		}
		assertReadFailsConflict(t, path)
		if _, err := externalizeRunPhysicalBlobs(path, []byte(`{"v":`+string(rawLiteral)+`}`)); !errors.Is(err, common.ErrConflict) {
			t.Fatalf("write with symlink blob err = %v, want common.ErrConflict", err)
		}

		// Replace blobsDir itself with a symlink
		path2, blobsDir2, _ := setupRepo(t)
		movedDir := filepath.Join(outside, "real-blobs")
		if err := os.Rename(blobsDir2, movedDir); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(movedDir, blobsDir2); err != nil {
			t.Fatal(err)
		}
		_ = blobsDir
		assertReadFailsConflict(t, path2)
		if _, err := externalizeRunPhysicalBlobs(path2, []byte(`{"v":`+string(rawLiteral)+`}`)); !errors.Is(err, common.ErrConflict) {
			t.Fatalf("write with symlink blobs dir err = %v, want common.ErrConflict", err)
		}
	})
}

func TestRunPhysicalBlobsMultiCASReuseConcurrencyAndDelete(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	path := filepath.Join(dir, "run.json")
	t.Cleanup(func() { EvictMapFileCache(path) })

	repo := NewRunRepository(path)
	sharedLarge := strings.Repeat("multi-cas-shared-", 400)
	initial := &run.Run{
		ID:          "run-cas",
		WorkspaceID: "ws-cas",
		State:       common.RunStateActive,
		RuntimeState: &rc.RuntimeStateRecord{
			StateRevision:     1,
			ProcessedEventIDs: []string{sharedLarge},
		},
	}
	if err := repo.Create(ctx, initial); err != nil {
		t.Fatalf("Create: %v", err)
	}
	digestHex, _ := testBlobDigestForStringValue(t, sharedLarge)
	blobPath := filepath.Join(dir, runPhysicalBlobsDirName, digestHex+".blob")
	initialInfo, err := os.Lstat(blobPath)
	if err != nil {
		t.Fatal(err)
	}

	current := initial
	for step := uint64(1); step <= 10; step++ {
		next := cloneRun(current)
		next.RuntimeState.StateRevision = step + 1
		next.RuntimeState.ProcessedEventIDs = append(next.RuntimeState.ProcessedEventIDs, fmt.Sprintf("step-%d-%s", step, strings.Repeat("Z", 2500)))
		if err := repo.CompareAndSwapRuntimeState(ctx, next, current.Revision, step); err != nil {
			t.Fatalf("CAS step %d: %v", step, err)
		}
		current = next
	}

	afterInfo, err := os.Lstat(blobPath)
	if err != nil {
		t.Fatal(err)
	}
	if afterInfo.ModTime() != initialInfo.ModTime() || afterInfo.Size() != initialInfo.Size() {
		t.Fatalf("immutable blob was rewritten across CAS steps")
	}

	EvictMapFileCache(path)
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			cold := NewRunRepository(path)
			got, err := cold.GetByWorkspaceID(ctx, "ws-cas", "run-cas")
			if err != nil {
				t.Error(err)
				return
			}
			if got.RuntimeStateHash != current.RuntimeStateHash || len(got.RuntimeState.ProcessedEventIDs) != 11 {
				t.Errorf("concurrent cold read got hash=%q events=%d", got.RuntimeStateHash, len(got.RuntimeState.ProcessedEventIDs))
			}
		})
	}
	wg.Wait()

	if err := repo.Delete(ctx, "run-cas"); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	EvictMapFileCache(path)
	if _, err := NewRunRepository(path).GetByWorkspaceID(ctx, "ws-cas", "run-cas"); !errors.Is(err, common.ErrNotFound) {
		t.Fatalf("Get after Delete err = %v, want ErrNotFound", err)
	}
}

func TestScanJSONStringEndAndPooledPublishBytes(t *testing.T) {
	for _, tc := range []struct {
		input string
		want  int
		ok    bool
	}{
		{input: `""`, want: 2, ok: true},
		{input: `"\"a\""`, want: 7, ok: true},
		{input: `"\\"`, want: 4, ok: true},
		{input: `"\\\"a"`, want: 7, ok: true},
		{input: `"abc`, want: 0, ok: false},
		{input: `"abc\"`, want: 0, ok: false},
	} {
		end, ok := scanJSONStringEnd([]byte(tc.input), 0)
		if end != tc.want || ok != tc.ok {
			t.Fatalf("scanJSONStringEnd(%s) = (%d, %v), want (%d, %v)", tc.input, end, ok, tc.want, tc.ok)
		}
	}

	dir := t.TempDir()
	path1 := filepath.Join(dir, "run1.json")
	path2 := filepath.Join(dir, "run2.json")
	t.Cleanup(func() {
		EvictMapFileCache(path1)
		EvictMapFileCache(path2)
	})

	largeA := strings.Repeat("pooled-write-a-", 300)
	largeB := strings.Repeat("pooled-write-b-", 320)
	canonical1 := []byte(fmt.Sprintf(`{"run-1":{"payload":%q,"tail":"ok"}}`, largeA))
	canonical2 := []byte(fmt.Sprintf(`{"run-1":{"payload":%q,"other":%q}}`, largeA, largeB))

	want1, err := externalizeRunPhysicalBlobs(path1, canonical1)
	if err != nil {
		t.Fatalf("externalize canonical1: %v", err)
	}
	if err := publishRunPhysicalBytes(path1, map[common.RunID]run.Run{"run-1": {ID: "run-1"}}, canonical1, 0o644, commitFileAtomically); err != nil {
		t.Fatalf("publishRunPhysicalBytes canonical1: %v", err)
	}
	disk1, err := os.ReadFile(path1)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(disk1, want1) {
		t.Fatalf("disk1 bytes mismatch:\ngot:  %s\nwant: %s", disk1, want1)
	}
	gotCanonical1, err := readRunPhysicalFile(path1)
	if err != nil || !bytes.Equal(gotCanonical1, canonical1) {
		t.Fatalf("rehydrate canonical1 err=%v equal=%v", err, bytes.Equal(gotCanonical1, canonical1))
	}

	want2, err := externalizeRunPhysicalBlobs(path2, canonical2)
	if err != nil {
		t.Fatalf("externalize canonical2: %v", err)
	}
	if err := publishRunPhysicalBytes(path2, map[common.RunID]run.Run{"run-1": {ID: "run-1"}}, canonical2, 0o644, commitFileAtomically); err != nil {
		t.Fatalf("publishRunPhysicalBytes canonical2: %v", err)
	}
	disk2, err := os.ReadFile(path2)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(disk2, want2) {
		t.Fatalf("disk2 bytes mismatch:\ngot:  %s\nwant: %s", disk2, want2)
	}
	gotCanonical2, err := readRunPhysicalFile(path2)
	if err != nil || !bytes.Equal(gotCanonical2, canonical2) {
		t.Fatalf("rehydrate canonical2 err=%v equal=%v", err, bytes.Equal(gotCanonical2, canonical2))
	}
}

func TestRunPhysicalBlobsStructuredObjectsArrayChunksAndSpanCacheEquivalence(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	path := filepath.Join(dir, "run.json")
	t.Cleanup(func() { EvictMapFileCache(path) })

	repo := NewRunRepository(path)

	dispatches := make([]rc.RuntimeDispatchRecord, 4)
	for i := range dispatches {
		dispatches[i] = rc.RuntimeDispatchRecord{
			ID: fmt.Sprintf("dispatch-%d", i),
			Candidate: rc.RuntimeCandidate{
				Assessment: &rc.AssessmentCandidate{
					FocusID: fmt.Sprintf("focus-%d", i),
					Summary: strings.Repeat(fmt.Sprintf("dispatch-%d-summary-", i), 150),
				},
			},
		}
	}
	segments := make([][]rc.RuntimeSemanticPlanningGeneration, 2)
	for i := range segments {
		segments[i] = []rc.RuntimeSemanticPlanningGeneration{{
			RetiredAtStateRevision: uint64(i + 1),
			InvalidationSignatures: []string{fmt.Sprintf("manifest-%d-%s", i, strings.Repeat("s", 3000))},
		}}
	}
	allocs := make([]rc.RuntimeBudgetAllocation, 150)
	consumptions := make([]rc.RuntimeBudgetConsumptionFact, 150)
	for i := range allocs {
		allocs[i] = rc.RuntimeBudgetAllocation{
			AllocationID:         fmt.Sprintf("alloc-%03d-%s", i, strings.Repeat("a", 32)),
			Dimension:            "validation",
			Unit:                 "calls",
			LogicalConsumptionID: fmt.Sprintf("lcons-%03d", i),
			ScopeRef:             "scope",
			ReservedAmount:       10,
		}
		consumptions[i] = rc.RuntimeBudgetConsumptionFact{
			ConsumptionID:        fmt.Sprintf("cons-%03d-%s", i, strings.Repeat("c", 32)),
			AllocationID:         allocs[i].AllocationID,
			LogicalConsumptionID: allocs[i].LogicalConsumptionID,
			ConfirmedAmount:      10,
		}
	}
	obs := make([]rc.RuntimeEvidenceApplicabilityObservation, 130)
	for i := range obs {
		obs[i] = rc.RuntimeEvidenceApplicabilityObservation{
			Request: rc.RuntimeEvidenceApplicabilityRequest{
				ProtocolRef:      "evidence-applicability-observation/v1",
				RequestID:        fmt.Sprintf("req-%03d-%s", i, strings.Repeat("o", 40)),
				SourceEvidenceID: common.EvidenceRecordID(fmt.Sprintf("ev-%03d", i)),
				EvidenceRevision: "rev-1",
			},
		}
	}
	boot := &rc.RuntimeBootstrap{
		Definition: rc.RuntimeDefinitionContext{
			GoalDefinition: strings.Repeat("goal-text-", 300),
		},
	}

	item := &run.Run{
		ID:               "run-struct",
		WorkspaceID:      "ws-struct",
		State:            common.RunStateActive,
		RuntimeBootstrap: boot,
		RuntimeState: &rc.RuntimeStateRecord{
			StateRevision:       1,
			CompletedDispatches: dispatches,
			SemanticPlanning: rc.RuntimeSemanticPlanningLedger{
				HistoryArchive: &rc.RuntimeSemanticHistoryArchive{
					ProtocolRef:     "semantic-archive/v1",
					GenerationCount: 2,
					Segments:        segments,
				},
			},
			ExecutionBudget: rc.RuntimeExecutionBudgetLedger{
				Allocations:  allocs,
				Consumptions: consumptions,
			},
			Facts: rc.RuntimeFacts{
				WorkspaceID:                       "ws-struct",
				RunID:                             "run-struct",
				EvidenceApplicabilityObservations: obs,
			},
		},
	}
	if err := repo.Create(ctx, item); err != nil {
		t.Fatalf("Create: %v", err)
	}

	canonical1, err := marshalRunRuntimeWrite(map[common.RunID]run.Run{item.ID: *cloneRun(item)}, cloneRun(item))
	if err != nil {
		t.Fatal(err)
	}
	disk1, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if float64(len(disk1)) >= float64(len(canonical1))*0.20 {
		t.Fatalf("expected >80%% disk savings: disk=%d canonical=%d", len(disk1), len(canonical1))
	}
	if !bytes.Contains(disk1, runPhysicalBlobMarker) || !bytes.Contains(disk1, runPhysicalBlobChunkMarker) {
		t.Fatalf("expected both $workorch_blob and $workorch_blob_chunk in run.json")
	}

	blobsDir := filepath.Join(dir, runPhysicalBlobsDirName)
	entriesBefore, err := os.ReadDir(blobsDir)
	if err != nil || len(entriesBefore) == 0 {
		t.Fatalf("ReadDir blobs: %v", err)
	}
	blobStatsBefore := make(map[string]os.FileInfo, len(entriesBefore))
	for _, entry := range entriesBefore {
		info, statErr := os.Lstat(filepath.Join(blobsDir, entry.Name()))
		if statErr != nil {
			t.Fatal(statErr)
		}
		blobStatsBefore[entry.Name()] = info
	}

	// Cold reload exact equality
	EvictMapFileCache(path)
	coldGot, err := NewRunRepository(path).GetByWorkspaceID(ctx, "ws-struct", item.ID)
	if err != nil {
		t.Fatalf("cold GetByWorkspaceID: %v", err)
	}
	if coldGot.RuntimeStateHash != item.RuntimeStateHash || !reflect.DeepEqual(*coldGot.RuntimeState, *item.RuntimeState) || !reflect.DeepEqual(coldGot.RuntimeBootstrap, item.RuntimeBootstrap) {
		t.Fatalf("cold structured reload mismatch")
	}

	// Warm CAS appending 1 dispatch + 1 allocation
	next := cloneRun(coldGot)
	next.RuntimeState.StateRevision = 2
	next.RuntimeState.CompletedDispatches = append(next.RuntimeState.CompletedDispatches, rc.RuntimeDispatchRecord{
		ID: "dispatch-new",
		Candidate: rc.RuntimeCandidate{
			Assessment: &rc.AssessmentCandidate{
				FocusID: "focus-new",
				Summary: strings.Repeat("new-dispatch-summary-", 150),
			},
		},
	})
	next.RuntimeState.ExecutionBudget.Allocations = append(next.RuntimeState.ExecutionBudget.Allocations, rc.RuntimeBudgetAllocation{
		AllocationID:         "alloc-150-" + strings.Repeat("n", 32),
		Dimension:            "validation",
		Unit:                 "calls",
		LogicalConsumptionID: "lcons-150",
		ScopeRef:             "scope",
		ReservedAmount:       10,
	})
	if err := repo.CompareAndSwapRuntimeState(ctx, next, coldGot.Revision, coldGot.RuntimeState.StateRevision); err != nil {
		t.Fatalf("warm CAS: %v", err)
	}

	// Verify previously committed blobs were untouched (zero write amplification)
	for name, prevInfo := range blobStatsBefore {
		afterInfo, statErr := os.Lstat(filepath.Join(blobsDir, name))
		if statErr != nil {
			t.Fatalf("blob %s missing after CAS: %v", name, statErr)
		}
		if afterInfo.ModTime() != prevInfo.ModTime() || afterInfo.Size() != prevInfo.Size() {
			t.Fatalf("existing blob %s was rewritten on warm CAS", name)
		}
	}

	// Verify span-cached on-disk bytes are 100% byte-for-byte identical to full-scan externalizeRunPhysicalBlobs
	disk2, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	canonical2, err := readRunPhysicalFile(path)
	if err != nil {
		t.Fatal(err)
	}
	oracleDir := t.TempDir()
	oraclePath := filepath.Join(oracleDir, "run.json")
	oracleDisk, err := externalizeRunPhysicalBlobs(oraclePath, canonical2)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(disk2, oracleDisk) {
		t.Fatalf("span-cached disk bytes (%d B) differ from full-scan oracle (%d B)", len(disk2), len(oracleDisk))
	}

	// Deleting a cached blob between two warm CAS steps fails closed
	{
		victimName := entriesBefore[0].Name()
		victimPath := filepath.Join(blobsDir, victimName)
		victimBytes, _ := os.ReadFile(victimPath)
		_ = os.Remove(victimPath)
		third := cloneRun(next)
		third.RuntimeState.StateRevision = 3
		if casErr := repo.CompareAndSwapRuntimeState(ctx, third, next.Revision, next.RuntimeState.StateRevision); !errors.Is(casErr, common.ErrConflict) {
			t.Fatalf("warm CAS after deleting cached blob err = %v, want common.ErrConflict", casErr)
		}
		// Restore deleted blob, replace another cached blob with a symlink -> still fails closed
		_ = os.WriteFile(victimPath, victimBytes, 0o600)
		symTarget := filepath.Join(t.TempDir(), "sym.blob")
		_ = os.WriteFile(symTarget, victimBytes, 0o600)
		_ = os.Remove(victimPath)
		if symErr := os.Symlink(symTarget, victimPath); symErr == nil {
			if casErr := repo.CompareAndSwapRuntimeState(ctx, third, next.Revision, next.RuntimeState.StateRevision); !errors.Is(casErr, common.ErrConflict) {
				t.Fatalf("warm CAS with symlinked cached blob err = %v, want common.ErrConflict", casErr)
			}
		}
	}
}

func TestRecordVerifiedWriteBlobBoundedCapacity(t *testing.T) {
	verifiedWriteBlobsMu.Lock()
	saved := verifiedWriteBlobs
	verifiedWriteBlobs = make(map[string]runPhysicalBlobStat)
	verifiedWriteBlobsMu.Unlock()
	t.Cleanup(func() {
		verifiedWriteBlobsMu.Lock()
		verifiedWriteBlobs = saved
		verifiedWriteBlobsMu.Unlock()
	})

	for i := 0; i <= maxVerifiedWriteBlobsEntries+50; i++ {
		path := fmt.Sprintf("/tmp/test-blob-cap/%06d.blob", i)
		recordVerifiedWriteBlob(path, runPhysicalBlobStat{size: int64(i), modTimeUnixNano: int64(i)})
	}
	latestPath := fmt.Sprintf("/tmp/test-blob-cap/%06d.blob", maxVerifiedWriteBlobsEntries+50)
	verifiedWriteBlobsMu.RLock()
	count := len(verifiedWriteBlobs)
	stat, ok := verifiedWriteBlobs[latestPath]
	verifiedWriteBlobsMu.RUnlock()
	if count > maxVerifiedWriteBlobsEntries {
		t.Fatalf("verifiedWriteBlobs grew beyond cap: count=%d max=%d", count, maxVerifiedWriteBlobsEntries)
	}
	if !ok || stat.size != int64(maxVerifiedWriteBlobsEntries+50) {
		t.Fatalf("latest recorded blob entry missing or mismatched: ok=%t stat=%+v", ok, stat)
	}
}

func TestRunPhysicalBlobsRecursiveSubObjectDedupAndStreamingExpand(t *testing.T) {
	ctx := common.ContextWithRuntimeWorkspaceID(context.Background(), "ws-nested-dedup")
	dir := t.TempDir()
	path := filepath.Join(dir, "run.json")
	t.Cleanup(func() { EvictMapFileCache(path) })

	repo := NewRunRepository(path)
	largeContent := strings.Repeat("nested-blob-payload-line\n", 900) // ~22.5 KiB (> 16 KiB nested threshold)
	genCtx := &rc.RuntimeValidationGenerationContext{
		Version:          rc.RuntimeValidationGenerationContextVersion,
		ContractRef:      "contract/go-test",
		ObservedRevision: "rev-nested-1",
		Outcome:          rc.RuntimeValidationGenerationContextComplete,
		Files: []rc.RuntimeValidationInputReviewFile{{
			TargetRef:   "pkg/service.go",
			ContentHash: "hash-service",
			Content:     largeContent,
		}},
	}
	surface := rc.RuntimeValidationSurface{
		ID:                "recipe-nested-test",
		OwnerModuleID:     rc.RuntimeModuleShell,
		OperationKind:     rc.RuntimeBlockKindManagedValidationSession,
		GenerationContext: genCtx,
		ProofRequirementBindings: []rc.RuntimeValidationProofRequirementBinding{{
			RequirementHash:    "req-nested-1",
			DefinitionRevision: "def-1",
			CoverageWorkItemID: "cwi-001",
			ValidationRecipeID: "recipe-nested-test",
			InputReview: &rc.RuntimeValidationInputReviewSubject{
				ProtocolRef: "validation/input-consistency",
				Hash:        "rev-hash-nested",
				Files: []rc.RuntimeValidationInputReviewFile{{
					TargetRef:   "pkg/service.go",
					ContentHash: "hash-service",
					Content:     strings.Clone(largeContent),
				}},
			},
		}},
	}
	catalog := rc.RuntimeOperationAdmissibility{
		PrerequisiteID:     "prereq-shell",
		SnapshotID:         "snap-shell-1",
		OwnerModuleID:      rc.RuntimeModuleShell,
		ObservedRevision:   "rev-nested-1",
		OperationKinds:     []string{rc.RuntimeBlockKindManagedValidationSession},
		ValidationSurfaces: []rc.RuntimeValidationSurface{surface, surface.Clone()},
	}
	scopeObs := &rc.RuntimeImplementationWorkScopeObservation{
		Request:   rc.RuntimeImplementationWorkScopeRequest{RequestID: "scope-req-nested"},
		Selection: rc.RuntimeTargetSelection{PrerequisiteID: "scope-req-nested", ObservedRevision: "rev-nested-1"},
		Content: &rc.RuntimeImplementationWorkContent{
			ProtocolRef: "work-content/v1",
			Snapshots: []rc.TargetSnapshot{{
				TargetRef:   "pkg/service.go",
				ContentHash: "hash-service",
				Content:     strings.Clone(largeContent),
			}},
		},
	}
	workingBinding := rc.RuntimeImplementationWorkingBinding{
		Hash:                  "wb-nested-1",
		SemanticManifestHash:  "sem-nested-1",
		OwnerCatalog:          catalog.Clone(),
		MutationInputCatalogs: []rc.RuntimeOperationAdmissibility{catalog.Clone()},
	}
	scopeClone1 := scopeObs.Clone()
	wbClone1 := workingBinding.Clone()
	round := &rc.RuntimeImplementationWorkRound{
		Hash:                    "round-nested-1",
		CompletedReceiptSetHash: "receipts-nested-1",
		ScopeObservation:        &scopeClone1,
		WorkingBinding:          &wbClone1,
	}
	semManifest := rc.RuntimeSemanticPlanManifest{
		Hash:          "sem-nested-1",
		OwnerCatalogs: []rc.RuntimeOperationAdmissibility{catalog.Clone()},
		ProofObligations: []rc.RuntimeSemanticProofObligation{{
			CoverageWorkItemID: "cwi-001",
			ImplementationWork: &rc.RuntimeSemanticImplementationWork{
				RoundHash:             "round-nested-1",
				MutationInputCatalogs: []rc.RuntimeOperationAdmissibility{catalog.Clone()},
				Scope:                 scopeObs.Clone(),
			},
		}},
	}
	archiveSegment := make([]rc.RuntimeSemanticPlanningGeneration, 4)
	for i := range archiveSegment {
		semCopy := semManifest.Clone()
		archiveSegment[i] = rc.RuntimeSemanticPlanningGeneration{
			RetiredAtStateRevision: uint64(i + 1),
			Snapshot:               rc.RuntimeSemanticPlanningLedger{Manifest: &semCopy},
		}
	}

	item := &run.Run{
		WorkspaceID:        "ws-nested-dedup",
		GoalID:             "goal-1",
		DoDID:              "dod-1",
		DefinitionRevision: "def-1",
		StartupInputHash:   "startup-nested-1",
		State:              common.RunStateActive,
		RuntimeBootstrap: &rc.RuntimeBootstrap{
			Definition: rc.RuntimeDefinitionContext{
				GoalID:           "goal-1",
				DoDID:            "dod-1",
				Revision:         "def-1",
				StartupInputHash: "startup-nested-1",
			},
		},
		RuntimeState: &rc.RuntimeStateRecord{
			StateRevision: 1,
			Facts: rc.RuntimeFacts{
				WorkspaceID: "ws-nested-dedup",
				Resources: rc.RuntimeResourceFacts{
					OperationAdmissibilities: []rc.RuntimeOperationAdmissibility{catalog.Clone()},
				},
			},
			SemanticPlanning: rc.RuntimeSemanticPlanningLedger{
				HistoryArchive: &rc.RuntimeSemanticHistoryArchive{
					ProtocolRef:     "semantic-archive/v1",
					GenerationCount: len(archiveSegment),
					Segments:        [][]rc.RuntimeSemanticPlanningGeneration{archiveSegment},
				},
			},
			CompletedDispatches: []rc.RuntimeDispatchRecord{
				{
					ID:                           "dispatch-1",
					OperationAdmissibilities:     []rc.RuntimeOperationAdmissibility{catalog.Clone()},
					ImplementationWorkCommitment: round,
				},
				{
					ID:                           "dispatch-2",
					OperationAdmissibilities:     []rc.RuntimeOperationAdmissibility{catalog.Clone()},
					ImplementationWorkCommitment: round,
				},
			},
			CandidateAttempts: []rc.RuntimeCandidateAttemptRecord{
				{
					DispatchID:                            "dispatch-1",
					AdmissionImplementationWorkCommitment: round,
				},
				{
					DispatchID:                            "dispatch-2",
					AdmissionImplementationWorkCommitment: round,
				},
			},
			CandidateRequestSessions: []rc.RuntimeCandidateRequestSession{{
				LogicalRequestID: "req-1",
				CandidateManifest: func() *rc.RuntimeCandidateContractManifest {
					wbCopy := workingBinding.Clone()
					return &rc.RuntimeCandidateContractManifest{
						Hash:                         "cm-nested-1",
						MutationInputCatalogs:        []rc.RuntimeOperationAdmissibility{catalog.Clone()},
						ImplementationWorkingBinding: &wbCopy,
					}
				}(),
			}},
		},
	}
	if err := repo.CreateNextWorkspaceRun(ctx, item); err != nil {
		t.Fatalf("CreateNextWorkspaceRun: %v", err)
	}

	canonical, err := marshalRunRuntimeWrite(map[common.RunID]run.Run{item.ID: *cloneRun(item)}, cloneRun(item))
	if err != nil {
		t.Fatal(err)
	}
	diskBytes, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	blobsDir := filepath.Join(dir, runPhysicalBlobsDirName)
	entries, err := os.ReadDir(blobsDir)
	if err != nil || len(entries) == 0 {
		t.Fatalf("ReadDir blobs = %v len=%d", err, len(entries))
	}
	var totalBlobBytes int64
	var nestedBlobCount int
	var nestedBlobName string
	for _, entry := range entries {
		blobPath := filepath.Join(blobsDir, entry.Name())
		info, statErr := os.Lstat(blobPath)
		if statErr != nil {
			t.Fatal(statErr)
		}
		totalBlobBytes += info.Size()
		rawBlob, readErr := os.ReadFile(blobPath)
		if readErr != nil {
			t.Fatal(readErr)
		}
		if bytes.Contains(rawBlob, runPhysicalBlobMarker) {
			nestedBlobCount++
			if nestedBlobName == "" {
				nestedBlobName = entry.Name()
			}
		}
	}
	if nestedBlobCount == 0 {
		t.Fatalf("expected recursive nested $workorch_blob references inside blobs (total blobs=%d)", len(entries))
	}
	if totalDisk := int64(len(diskBytes)) + totalBlobBytes; totalDisk >= int64(len(canonical))/2 {
		t.Fatalf("expected >50%% combined disk dedup savings: disk+blobs=%d canonical=%d", totalDisk, len(canonical))
	}

	// Cold reload via ListInventory, ReadPreparationEnvelopes, and GetByWorkspaceID.
	EvictMapFileCache(path)
	coldRepo := NewRunRepository(path)
	inv, err := coldRepo.ListInventory(ctx, "ws-nested-dedup")
	if err != nil || len(inv) != 1 || inv[0].RuntimeStateRevision != 1 {
		t.Fatalf("cold ListInventory = %+v err=%v", inv, err)
	}
	envs, err := coldRepo.ReadPreparationEnvelopes(ctx)
	if err != nil || len(envs) != 1 || envs[0].ID != item.ID {
		t.Fatalf("cold ReadPreparationEnvelopes = %+v err=%v", envs, err)
	}
	got, err := coldRepo.GetByWorkspaceID(ctx, "ws-nested-dedup", item.ID)
	if err != nil {
		t.Fatalf("cold GetByWorkspaceID: %v", err)
	}
	if got.RuntimeStateHash != item.RuntimeStateHash || !reflect.DeepEqual(*got.RuntimeState, *item.RuntimeState) {
		t.Fatalf("cold GetByWorkspaceID state mismatch: gotHash=%q wantHash=%q", got.RuntimeStateHash, item.RuntimeStateHash)
	}

	// CompareAndSwap metadata round-trip keeps RuntimeState intact and byte-faithful.
	next := cloneRun(got)
	next.State = common.RunStateFailed
	if err := coldRepo.CompareAndSwap(ctx, next, got.Revision); err != nil {
		t.Fatalf("CompareAndSwap: %v", err)
	}
	EvictMapFileCache(path)
	reloadedAfterCAS, err := NewRunRepository(path).GetByWorkspaceID(ctx, "ws-nested-dedup", item.ID)
	if err != nil {
		t.Fatalf("cold GetByWorkspaceID after CAS: %v", err)
	}
	if reloadedAfterCAS.State != common.RunStateFailed || reloadedAfterCAS.RuntimeStateHash != item.RuntimeStateHash || !reflect.DeepEqual(*reloadedAfterCAS.RuntimeState, *item.RuntimeState) {
		t.Fatalf("after CAS roundtrip mismatch")
	}

	// Fail closed when a nested blob is tampered or replaced by a symlink.
	nestedPath := filepath.Join(blobsDir, nestedBlobName)
	origNested, err := os.ReadFile(nestedPath)
	if err != nil {
		t.Fatal(err)
	}
	tampered := append([]byte(nil), origNested...)
	tampered[len(tampered)/2] ^= 0x01
	if err := os.WriteFile(nestedPath, tampered, 0o600); err != nil {
		t.Fatal(err)
	}
	EvictMapFileCache(path)
	if _, err := NewRunRepository(path).GetByWorkspaceID(ctx, "ws-nested-dedup", item.ID); !errors.Is(err, common.ErrConflict) {
		t.Fatalf("tampered nested blob err = %v, want common.ErrConflict", err)
	}

	symTarget := filepath.Join(t.TempDir(), "sym-nested.blob")
	if err := os.WriteFile(symTarget, origNested, 0o600); err != nil {
		t.Fatal(err)
	}
	_ = os.Remove(nestedPath)
	if symErr := os.Symlink(symTarget, nestedPath); symErr == nil {
		EvictMapFileCache(path)
		if _, err := NewRunRepository(path).GetByWorkspaceID(ctx, "ws-nested-dedup", item.ID); !errors.Is(err, common.ErrConflict) {
			t.Fatalf("symlinked nested blob err = %v, want common.ErrConflict", err)
		}
	}
}
