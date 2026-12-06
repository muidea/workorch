package file

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/repository"
)

type codecTestID string

type codecTestRecord struct {
	ID       codecTestID `json:"id"`
	Revision uint64      `json:"revision"`
	Tags     []string    `json:"tags,omitempty"`
}

func cloneCodecTestRecord(v codecTestRecord) codecTestRecord {
	c := v
	if v.Tags != nil {
		c.Tags = append([]string(nil), v.Tags...)
	}
	return c
}

func codecTestSpec() repository.EntityCodec[codecTestID, codecTestRecord, codecTestRecord] {
	return repository.IdentityEntityCodec(
		func(v codecTestRecord) codecTestID { return v.ID },
		cloneCodecTestRecord,
		0o644,
	)
}

func TestCodecStoreSemanticParity(t *testing.T) {
	factories := []struct {
		name string
		new  func(t *testing.T) repository.CodecStore[codecTestID, codecTestRecord]
	}{
		{
			name: "MemTable",
			new: func(*testing.T) repository.CodecStore[codecTestID, codecTestRecord] {
				return repository.NewMemTable(
					func(v codecTestRecord) codecTestID { return v.ID },
					cloneCodecTestRecord,
				)
			},
		},
		{
			name: "FileMapTable",
			new: func(t *testing.T) repository.CodecStore[codecTestID, codecTestRecord] {
				return NewFileMapTable(filepath.Join(t.TempDir(), "records.json"), codecTestSpec())
			},
		},
		{
			name: "FileDirTable",
			new: func(t *testing.T) repository.CodecStore[codecTestID, codecTestRecord] {
				return NewFileDirTable(filepath.Join(t.TempDir(), "records"), codecTestSpec())
			},
		},
	}

	for _, backend := range factories {
		t.Run(backend.name, func(t *testing.T) {
			store := backend.new(t)

			// Create + duplicate rejection + empty ID rejection.
			if err := store.Create(codecTestRecord{}); !errors.Is(err, common.ErrInvalidArgument) {
				t.Fatalf("empty create error = %v, want invalid argument", err)
			}
			first := codecTestRecord{ID: "rec-b", Revision: 1, Tags: []string{"alpha"}}
			if err := store.Create(first); err != nil {
				t.Fatalf("Create first: %v", err)
			}
			first.Tags[0] = "caller-mutated"
			if err := store.Create(first); !errors.Is(err, common.ErrConflict) {
				t.Fatalf("duplicate create error = %v, want conflict", err)
			}

			// Detached clone isolation on Get.
			got, ok, err := store.Get("rec-b")
			if err != nil || !ok || !reflect.DeepEqual(got.Tags, []string{"alpha"}) {
				t.Fatalf("Get rec-b = (%+v, %v, %v)", got, ok, err)
			}
			got.Tags[0] = "read-mutated"
			gotAgain, ok, err := store.Get("rec-b")
			if err != nil || !ok || !reflect.DeepEqual(gotAgain.Tags, []string{"alpha"}) {
				t.Fatalf("Get isolation broken = (%+v, %v, %v)", gotAgain, ok, err)
			}

			// Second record for sorted List & filter.
			if err := store.Create(codecTestRecord{ID: "rec-a", Revision: 1, Tags: []string{"beta"}}); err != nil {
				t.Fatalf("Create rec-a: %v", err)
			}
			all, err := store.List(nil)
			if err != nil || len(all) != 2 || all[0].ID != "rec-a" || all[1].ID != "rec-b" {
				t.Fatalf("List sorted = (%+v, %v)", all, err)
			}
			filtered, err := store.List(func(v codecTestRecord) bool { return len(v.Tags) > 0 && v.Tags[0] == "alpha" })
			if err != nil || len(filtered) != 1 || filtered[0].ID != "rec-b" {
				t.Fatalf("List filtered = (%+v, %v)", filtered, err)
			}

			// Update missing vs present.
			if err := store.Update(codecTestRecord{ID: "missing", Revision: 1}); !errors.Is(err, common.ErrNotFound) {
				t.Fatalf("Update missing error = %v, want not found", err)
			}
			if err := store.Update(codecTestRecord{ID: "rec-a", Revision: 2, Tags: []string{"gamma"}}); err != nil {
				t.Fatalf("Update rec-a: %v", err)
			}

			// PutCAS: missing with rev > 0, create with rev == 0, mismatch conflict, match advance.
			revFn := func(v codecTestRecord) uint64 { return v.Revision }
			if err := store.PutCAS("rec-c", 1, codecTestRecord{ID: "rec-c", Revision: 2}, revFn); !errors.Is(err, common.ErrNotFound) {
				t.Fatalf("PutCAS missing rev=1 error = %v, want not found", err)
			}
			if err := store.PutCAS("rec-c", 0, codecTestRecord{ID: "rec-c", Revision: 1}, revFn); err != nil {
				t.Fatalf("PutCAS create rev=0: %v", err)
			}
			if err := store.PutCAS("rec-c", 0, codecTestRecord{ID: "rec-c", Revision: 2}, revFn); !errors.Is(err, common.ErrConflict) {
				t.Fatalf("PutCAS stale error = %v, want conflict", err)
			}
			if err := store.PutCAS("rec-c", 1, codecTestRecord{ID: "rec-c", Revision: 2}, revFn); err != nil {
				t.Fatalf("PutCAS match error = %v", err)
			}

			// Delete present and missing.
			if err := store.Delete("rec-c"); err != nil {
				t.Fatalf("Delete rec-c: %v", err)
			}
			if err := store.Delete("rec-c"); !errors.Is(err, common.ErrNotFound) {
				t.Fatalf("Delete missing error = %v, want not found", err)
			}
		})
	}
}

func TestFileCodecTablesEnforceStrictUnknownFieldsAndPrivatePermTightening(t *testing.T) {
	mapPath := filepath.Join(t.TempDir(), "strict.json")
	if err := os.WriteFile(mapPath, []byte(`{"rec-1":{"id":"rec-1","revision":1,"unknownField":"bad"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	mapTable := NewFileMapTable(mapPath, codecTestSpec())
	if _, err := mapTable.List(nil); err == nil {
		t.Fatal("FileMapTable accepted unknown JSON field")
	}

	dirRoot := filepath.Join(t.TempDir(), "strict-dir")
	if err := os.MkdirAll(dirRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dirRoot, "rec-1.json"), []byte(`{"id":"rec-1","revision":1,"unknownField":"bad"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	dirTable := NewFileDirTable(dirRoot, codecTestSpec())
	if _, _, err := dirTable.Get("rec-1"); err == nil {
		t.Fatal("FileDirTable accepted unknown JSON field")
	}

	permDir := filepath.Join(t.TempDir(), "perm-dir")
	privCodec := repository.IdentityEntityCodec(
		func(v codecTestRecord) codecTestID { return v.ID },
		cloneCodecTestRecord,
		0o600,
	)
	privTable := NewFileDirTable(permDir, privCodec)
	if err := privTable.Create(codecTestRecord{ID: "p1", Revision: 1}); err != nil {
		t.Fatal(err)
	}
	pubTable := NewFileDirTable(permDir, codecTestSpec())
	if err := pubTable.Update(codecTestRecord{ID: "p1", Revision: 2}); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(filepath.Join(permDir, "p1.json"))
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("0600 tightened file relaxed after update: perm=%v err=%v", info.Mode().Perm(), err)
	}
}
