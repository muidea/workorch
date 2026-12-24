package session

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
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
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Fatalf("expected 0600 session file, got %o", perm)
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
