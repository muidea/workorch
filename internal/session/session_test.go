package session

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/muidea/workorch/internal/llm"
)

func TestStoreAppendReplayCompactAndPerms(t *testing.T) {
	base := t.TempDir()
	store := NewStore(base)
	cwd := "/tmp/demo-repo"

	sess, err := store.Create(MetaPayload{CWD: cwd, Model: "m1", Mode: "build"})
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(sess.Path)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" {
		if perm := info.Mode().Perm(); perm != 0o600 {
			t.Fatalf("expected 0600 session file, got %o", perm)
		}
	}
	_ = sess.Append(RecordMessage, llm.TextMessage(llm.RoleUser, "first"))
	_ = sess.Append(RecordMessage, llm.TextMessage(llm.RoleAssistant, "second"))
	_ = sess.Append(RecordMessage, llm.TextMessage(llm.RoleUser, "third"))
	_ = sess.Append(RecordTodo, []TodoItem{{ID: "1", Content: "do it", Status: "in_progress"}})
	_ = sess.Append(RecordTrace, TracePayload{Step: 1, InputTokens: 1000, CachedInputTokens: 750, OutputTokens: 50, DurationMs: 120, ToolCalls: 2})
	_ = sess.Append(RecordCompact, CompactPayload{Summary: "condensed first+second", DroppedCount: 2, KeepTailCount: 1})
	_ = sess.Close()

	reopened, state, err := store.Open(cwd, sess.ID)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()

	if len(state.AllMessages) != 3 {
		t.Fatalf("expected 3 audit messages, got %d", len(state.AllMessages))
	}
	if len(state.ActiveMessages) != 2 || !strings.Contains(state.ActiveMessages[0].PlainText(), "condensed") || state.ActiveMessages[1].PlainText() != "third" {
		t.Fatalf("unexpected active messages after compact: %+v", state.ActiveMessages)
	}
	if len(state.Todos) != 1 || state.Todos[0].ID != "1" {
		t.Fatalf("unexpected todos: %+v", state.Todos)
	}
	if state.Trace.CacheHitRate() != 0.75 || state.Trace.ToolCalls != 2 {
		t.Fatalf("unexpected trace summary: %+v", state.Trace)
	}
	latest, err := store.Latest(cwd)
	if err != nil || latest.SessionID != sess.ID {
		t.Fatalf("Latest failed: %+v err=%v", latest, err)
	}
	if err := store.Delete("/tmp/other-repo", sess.ID); err == nil {
		t.Fatal("expected Delete scoped to a different cwd to fail")
	}
	_ = reopened.Close()
	if err := store.Delete(cwd, sess.ID); err != nil {
		t.Fatalf("Delete failed: %v", err)
	}
	if list, err := store.List(cwd); err != nil || len(list) != 0 {
		t.Fatalf("expected 0 sessions after Delete, got len=%d err=%v", len(list), err)
	}
	if err := store.Delete(cwd, sess.ID); err == nil {
		t.Fatal("expected error deleting missing session")
	}
}

func TestGitCheckpointAndUndo(t *testing.T) {
	repo := t.TempDir()
	run := func(args ...string) string {
		cmd := exec.Command("git", args...)
		cmd.Dir = repo
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=test", "GIT_AUTHOR_EMAIL=t@t",
			"GIT_COMMITTER_NAME=test", "GIT_COMMITTER_EMAIL=t@t",
		)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v failed: %v\n%s", args, err, string(out))
		}
		return strings.TrimSpace(string(out))
	}
	run("init")
	run("config", "core.autocrlf", "false")
	fileA := filepath.Join(repo, "a.txt")
	if err := os.WriteFile(fileA, []byte("original\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run("add", "a.txt")
	run("commit", "-m", "init")
	headBefore := run("rev-parse", "HEAD")

	ctx := context.Background()
	cp := NewGitCheckpointManager(repo)
	treeHash, err := cp.CreateCheckpoint(ctx)
	if err != nil || treeHash == "" {
		t.Fatalf("CreateCheckpoint failed: hash=%q err=%v", treeHash, err)
	}

	// Mutate existing file and add a new untracked file.
	if err := os.WriteFile(fileA, []byte("modified\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	fileB := filepath.Join(repo, "new.txt")
	if err := os.WriteFile(fileB, []byte("temp\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := cp.RestoreCheckpoint(ctx, treeHash); err != nil {
		t.Fatalf("RestoreCheckpoint failed: %v", err)
	}
	got, err := os.ReadFile(fileA)
	if err != nil || string(got) != "original\n" {
		t.Fatalf("expected restored a.txt, got %q err=%v", string(got), err)
	}
	if _, err := os.Stat(fileB); !os.IsNotExist(err) {
		t.Fatalf("expected new.txt removed on undo, stat err=%v", err)
	}
	if headAfter := run("rev-parse", "HEAD"); headAfter != headBefore {
		t.Fatalf("expected HEAD unchanged: before=%s after=%s", headBefore, headAfter)
	}
}

func TestStoreNewLazyDefersDiskCreationUntilFirstAppend(t *testing.T) {
	base := t.TempDir()
	store := NewStore(base)
	cwd := "/tmp/lazy-repo"

	// 1. NewLazy + Close without any append must touch zero files or dirs on disk.
	idle := store.NewLazy(MetaPayload{CWD: cwd, Model: "m0", Mode: "build"})
	if idle.ID == "" || idle.Persisted() {
		t.Fatalf("expected unpersisted lazy session with ID, got %+v persisted=%v", idle, idle.Persisted())
	}
	if _, err := os.Stat(idle.Path); !os.IsNotExist(err) {
		t.Fatalf("expected no session file on NewLazy, stat err=%v", err)
	}
	if list, err := store.List(cwd); err != nil || len(list) != 0 {
		t.Fatalf("expected empty store list before append, got len=%d err=%v", len(list), err)
	}
	if err := idle.Close(); err != nil {
		t.Fatalf("close idle lazy session failed: %v", err)
	}
	if _, err := os.Stat(filepath.Dir(idle.Path)); !os.IsNotExist(err) {
		t.Fatalf("expected workspace session dir not created on idle close, stat err=%v", err)
	}
	if err := idle.Append(RecordMessage, llm.TextMessage(llm.RoleUser, "too late")); err == nil {
		t.Fatal("expected append after Close to fail")
	}

	// 2. UpdatePendingMeta + first Append creates 0600 file with updated meta and message.
	active := store.NewLazy(MetaPayload{CWD: cwd, Model: "m1", Provider: "openai", Mode: "build"})
	active.UpdatePendingMeta(func(m *MetaPayload) {
		m.SessionID = "ignored-override"
		m.CWD = "/tmp/other"
		m.Model = "m2"
		m.Mode = "plan"
	})
	if err := active.Append(RecordMessage, llm.TextMessage(llm.RoleUser, "hello lazy")); err != nil {
		t.Fatalf("first append failed: %v", err)
	}
	if !active.Persisted() {
		t.Fatal("expected Persisted() == true after first append")
	}
	info, err := os.Stat(active.Path)
	if err != nil || (runtime.GOOS != "windows" && info.Mode().Perm() != 0o600) {
		t.Fatalf("expected 0600 session file after first append, info=%v err=%v", info, err)
	}
	_ = active.Close()

	reopened, state, err := store.Open(cwd, active.ID)
	if err != nil {
		t.Fatalf("open persisted lazy session failed: %v", err)
	}
	defer reopened.Close()
	if !reopened.Persisted() {
		t.Fatal("expected reopened session Persisted() == true")
	}
	if state.Meta.SessionID != active.ID || state.Meta.CWD != cwd || state.Meta.Model != "m2" || state.Meta.Mode != "plan" {
		t.Fatalf("unexpected persisted lazy meta: %+v", state.Meta)
	}
	if len(state.AllMessages) != 1 || state.AllMessages[0].PlainText() != "hello lazy" {
		t.Fatalf("unexpected replayed messages: %+v", state.AllMessages)
	}
}

func TestCheckpointRestoreReturnsContextCanceled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	mgr := NewGitCheckpointManager(t.TempDir())
	if err := mgr.RestoreCheckpoint(ctx, "deadbeef"); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled from RestoreCheckpoint, got %v", err)
	}
}
