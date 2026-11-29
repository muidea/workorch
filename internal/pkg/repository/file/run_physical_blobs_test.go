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

	t.Run("non_string_json_in_blob", func(t *testing.T) {
		for _, nonString := range [][]byte{[]byte("123"), []byte(`{"a":1}`)} {
			path, blobsDir, _ := setupRepo(t)
			fakeDigest := sha256.Sum256(nonString)
			fakeHex := hex.EncodeToString(fakeDigest[:])
			if err := os.WriteFile(filepath.Join(blobsDir, fakeHex+".blob"), nonString, 0o600); err != nil {
				t.Fatal(err)
			}
			diskBytes, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			oldRef := fmt.Sprintf(`{"%s":"%s","bytes":%d}`, runPhysicalBlobKey, digestHex, len(rawLiteral))
			newRef := fmt.Sprintf(`{"%s":"%s","bytes":%d}`, runPhysicalBlobKey, fakeHex, len(nonString))
			updated := bytes.ReplaceAll(diskBytes, []byte(oldRef), []byte(newRef))
			if err := os.WriteFile(path, updated, 0o644); err != nil {
				t.Fatal(err)
			}
			assertReadFailsConflict(t, path)
		}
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
