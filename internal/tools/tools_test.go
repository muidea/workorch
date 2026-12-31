package tools

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/muidea/workorch/internal/permission"
	"github.com/muidea/workorch/internal/session"
)

func TestRegistryUnknownToolSelfHeal(t *testing.T) {
	reg := NewRegistry()
	fence, _ := permission.NewPathFence(t.TempDir())
	RegisterBuiltins(reg, fence, nil, nil, 10, nil, nil)
	if len(reg.Names()) != 10 {
		t.Fatalf("expected 10 builtin tools, got %d: %v", len(reg.Names()), reg.Names())
	}
	res := reg.Execute(context.Background(), "nonexistent", json.RawMessage(`{}`))
	if !res.IsError || !strings.Contains(res.Output, "availableTools") || !strings.Contains(res.Output, "read_file") {
		t.Fatalf("expected self-heal error with availableTools, got %+v", res)
	}
}

func TestFileGlobGrepEditWriteAndDiff(t *testing.T) {
	dir := t.TempDir()
	fence, err := permission.NewPathFence(dir)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()

	wf := NewWriteFileTool(fence, nil)
	res, err := wf.Execute(ctx, json.RawMessage(`{"path":"sub/hello.txt","content":"line1\nhello world\nline3\n"}`))
	if err != nil || res.IsError {
		t.Fatalf("write_file failed: %+v err=%v", res, err)
	}

	rf := NewReadFileTool(fence, nil)
	res, err = rf.Execute(ctx, json.RawMessage(`{"path":"sub/hello.txt","start_line":2,"end_line":2}`))
	if err != nil || res.IsError || !strings.Contains(res.Output, "2: hello world") {
		t.Fatalf("read_file failed: %+v err=%v", res, err)
	}

	gl := NewGlobTool(fence)
	res, err = gl.Execute(ctx, json.RawMessage(`{"pattern":"**/*.txt"}`))
	if err != nil || res.IsError || strings.TrimSpace(res.Output) != "sub/hello.txt" {
		t.Fatalf("glob failed: %+v err=%v", res, err)
	}

	gr := NewGrepTool(fence)
	res, err = gr.Execute(ctx, json.RawMessage(`{"pattern":"hello world","literal":true}`))
	if err != nil || res.IsError || !strings.Contains(res.Output, "sub/hello.txt:2:hello world") {
		t.Fatalf("grep failed: %+v err=%v", res, err)
	}

	ef := NewEditFileTool(fence, nil)
	prev, err := ef.Preview(ctx, json.RawMessage(`{"path":"sub/hello.txt","old_string":"hello world","new_string":"hi workorch"}`))
	if err != nil || !strings.Contains(prev.Diff, "-hello world") || !strings.Contains(prev.Diff, "+hi workorch") {
		t.Fatalf("edit preview diff missing: %+v err=%v", prev, err)
	}
	res, err = ef.Execute(ctx, json.RawMessage(`{"path":"sub/hello.txt","old_string":"hello world","new_string":"hi workorch"}`))
	if err != nil || res.IsError {
		t.Fatalf("edit_file failed: %+v err=%v", res, err)
	}
	data, _ := os.ReadFile(filepath.Join(dir, "sub/hello.txt"))
	if !strings.Contains(string(data), "hi workorch") {
		t.Fatalf("unexpected file content: %q", string(data))
	}
}

func TestShellProcessGroupKillAndLogBuffer(t *testing.T) {
	// LogBuffer head/tail truncation
	lb := NewLogBuffer(100)
	_, _ = lb.Write([]byte(strings.Repeat("A", 80)))
	_, _ = lb.Write([]byte(strings.Repeat("B", 200)))
	got := lb.String()
	if !strings.Contains(got, "truncated") || !strings.HasPrefix(got, "AAAA") || !strings.HasSuffix(got, "BBBB") {
		t.Fatalf("unexpected LogBuffer output: %q", got)
	}

	// Process group kill on cancel
	dir := t.TempDir()
	fence, _ := permission.NewPathFence(dir)
	sh := NewShellTool(fence, nil, 30*time.Second)

	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	marker := filepath.Join(dir, "after_kill")
	cmdStr := "sleep 30 & sleep 30 && touch '" + marker + "'"
	if runtime.GOOS == "windows" {
		cmdStr = "Start-Sleep -Seconds 30; New-Item -ItemType File -Path '" + marker + "' | Out-Null"
	}
	rawArgs, _ := json.Marshal(map[string]any{"command": cmdStr})
	start := time.Now()
	res, _ := sh.Execute(ctx, rawArgs)
	elapsed := time.Since(start)
	if !res.IsError || elapsed > 5*time.Second {
		t.Fatalf("expected quick cancel error, got %+v in %v", res, elapsed)
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatalf("child process should have been killed")
	}
}

func TestGitReadOnlyAndWebFetchSSRF(t *testing.T) {
	dir := t.TempDir()
	cmd := exec.Command("git", "init")
	cmd.Dir = dir
	if err := cmd.Run(); err != nil {
		t.Fatalf("git init failed: %v", err)
	}
	fence, _ := permission.NewPathFence(dir)
	gt := NewGitTool(fence)
	if !gt.IsReadOnly(json.RawMessage(`{"args":["status","-s"]}`)) {
		t.Fatal("git status must be read-only")
	}
	if gt.IsReadOnly(json.RawMessage(`{"args":["commit","-m","x"]}`)) {
		t.Fatal("git commit must not be read-only")
	}
	res, _ := gt.Execute(context.Background(), json.RawMessage(`{"args":["status"]}`))
	if res.IsError {
		t.Fatalf("git status failed: %+v", res)
	}

	wf := NewWebFetchTool()
	for _, blocked := range []string{
		"http://127.0.0.1:8080/secret",
		"http://localhost/admin",
		"http://169.254.169.254/latest/meta-data/",
		"http://10.0.0.1/",
		"file:///etc/passwd",
	} {
		r, _ := wf.Execute(context.Background(), json.RawMessage(`{"url":"`+blocked+`"}`))
		if !r.IsError {
			t.Fatalf("expected SSRF block for %s, got %+v", blocked, r)
		}
	}
}

func TestTodoAndSubagentTools(t *testing.T) {
	var saved []session.TodoItem
	td := NewTodoTool(func(items []session.TodoItem) { saved = items })
	res, _ := td.Execute(context.Background(), json.RawMessage(`{"todos":[{"id":"1","content":"a","status":"completed"}]}`))
	if res.IsError || len(saved) != 1 || saved[0].Status != "completed" {
		t.Fatalf("todo failed: res=%+v saved=%+v", res, saved)
	}

	sa := NewSubagentTool(func(_ context.Context, prompt string) (string, error) {
		return "summary for: " + prompt, nil
	})
	res, _ = sa.Execute(context.Background(), json.RawMessage(`{"prompt":"find main"}`))
	if res.IsError || res.Output != "summary for: find main" {
		t.Fatalf("subagent failed: %+v", res)
	}
}

type fakeFSDelegate struct {
	files map[string]string
	reads int
}

func (f *fakeFSDelegate) ReadTextFile(_ context.Context, absPath string, _, _ int) (string, bool, error) {
	f.reads++
	c, ok := f.files[absPath]
	return c, ok, nil
}

func (f *fakeFSDelegate) WriteTextFile(_ context.Context, absPath string, content string) (bool, error) {
	f.files[absPath] = content
	return true, nil
}

func TestEditFilePrefersFSDelegateRead(t *testing.T) {
	dir := t.TempDir()
	fence, err := permission.NewPathFence(dir)
	if err != nil {
		t.Fatal(err)
	}
	abs, _, err := fence.Resolve("buf.txt")
	if err != nil {
		t.Fatal(err)
	}
	// Disk has stale content; editor delegate has unsaved buffer content.
	if err := os.WriteFile(abs, []byte("disk stale\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	del := &fakeFSDelegate{files: map[string]string{abs: "editor unsaved\n"}}
	ef := NewEditFileTool(fence, del)
	prev, err := ef.Preview(context.Background(), json.RawMessage(`{"path":"buf.txt","old_string":"unsaved","new_string":"updated"}`))
	if err != nil || !strings.Contains(prev.Diff, "-editor unsaved") || !strings.Contains(prev.Diff, "+editor updated") {
		t.Fatalf("expected preview diff from FSDelegate buffer, got %+v err=%v", prev, err)
	}
	res, err := ef.Execute(context.Background(), json.RawMessage(`{"path":"buf.txt","old_string":"unsaved","new_string":"updated"}`))
	if err != nil || res.IsError || del.files[abs] != "editor updated\n" || del.reads < 2 {
		t.Fatalf("expected edit via FSDelegate read+write, got res=%+v files=%v reads=%d", res, del.files, del.reads)
	}
}

func TestLogBufferIOCopyContract(t *testing.T) {
	// Single write spanning headLimit must report full original length (no io.ErrShortWrite).
	lb := NewLogBuffer(16 * 1024)
	payload := bytes.Repeat([]byte("X"), 64*1024)
	n, err := io.Copy(lb, bytes.NewReader(payload))
	if err != nil || n != int64(len(payload)) {
		t.Fatalf("io.Copy failed: n=%d want=%d err=%v", n, len(payload), err)
	}
	// Also test direct Write spanning headLimit exactly.
	lb2 := NewLogBuffer(100)
	chunk := bytes.Repeat([]byte("Y"), 120)
	wn, werr := lb2.Write(chunk)
	if werr != nil || wn != len(chunk) {
		t.Fatalf("Write short count: n=%d want=%d err=%v", wn, len(chunk), werr)
	}
}

func TestWebFetchBlocksRedirectToLoopback(t *testing.T) {
	// Even if a redirect response points to 127.0.0.1, CheckRedirect must block it.
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
		_, _ = w.Write([]byte("secret"))
	}))
	defer target.Close()

	wf := NewWebFetchTool()
	req, err := http.NewRequest(http.MethodGet, target.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := wf.client.CheckRedirect(req, []*http.Request{req}); err == nil {
		t.Fatal("expected CheckRedirect to block redirect to loopback")
	}
}

func TestReadFileFSDelegateSlicedLines(t *testing.T) {
	dir := t.TempDir()
	fence, err := permission.NewPathFence(dir)
	if err != nil {
		t.Fatal(err)
	}
	abs, _, _ := fence.Resolve("big.go")
	del := &fakeFSDelegate{files: map[string]string{abs: "line fifty\nline fifty-one\nline fifty-two"}}
	rf := NewReadFileTool(fence, del)
	res, err := rf.Execute(context.Background(), json.RawMessage(`{"path":"big.go","start_line":50,"end_line":52}`))
	if err != nil || res.IsError {
		t.Fatalf("read_file failed: %+v err=%v", res, err)
	}
	if !strings.Contains(res.Output, "50: line fifty") || !strings.Contains(res.Output, "52: line fifty-two") {
		t.Fatalf("expected sliced lines numbered 50..52, got %q", res.Output)
	}
}

type stubTool struct{ name string }

func (s stubTool) Name() string                    { return s.name }
func (s stubTool) Description() string             { return s.name }
func (s stubTool) JSONSchema() map[string]any      { return map[string]any{"type": "object"} }
func (s stubTool) IsReadOnly(json.RawMessage) bool { return true }
func (s stubTool) Preview(context.Context, json.RawMessage) (PreviewInfo, error) {
	return PreviewInfo{Summary: s.name}, nil
}
func (s stubTool) Execute(context.Context, json.RawMessage) (ToolResult, error) {
	return ToolResult{Output: "ok"}, nil
}

func TestUnregisterMCPTools(t *testing.T) {
	reg := NewRegistry()
	reg.Register(stubTool{name: "read_file"})
	reg.Register(stubTool{name: "mcp_srv_a"})
	reg.Register(stubTool{name: "mcp_srv_b"})
	UnregisterMCPTools(reg)
	names := reg.Names()
	if len(names) != 1 || names[0] != "read_file" {
		t.Fatalf("expected only builtin read_file remaining, got %v", names)
	}
}

type errorFSDelegate struct {
	readErr  error
	writeErr error
	used     bool
}

func (e *errorFSDelegate) ReadTextFile(context.Context, string, int, int) (string, bool, error) {
	return "", e.used, e.readErr
}

func (e *errorFSDelegate) WriteTextFile(context.Context, string, string) (bool, error) {
	return e.used, e.writeErr
}

func TestFSDelegateErrorDoesNotSilentlyFallback(t *testing.T) {
	dir := t.TempDir()
	fence, err := permission.NewPathFence(dir)
	if err != nil {
		t.Fatal(err)
	}
	abs, _, _ := fence.Resolve("secret.txt")
	if err := os.WriteFile(abs, []byte("disk content"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Non-ErrDelegateUnavailable error must surface instead of bypassing the editor.
	errDel := &errorFSDelegate{readErr: os.ErrPermission, writeErr: os.ErrPermission, used: true}
	rf := NewReadFileTool(fence, errDel)
	if res, _ := rf.Execute(context.Background(), json.RawMessage(`{"path":"secret.txt"}`)); !res.IsError || !strings.Contains(res.Output, "via client") {
		t.Fatalf("expected client read error surfaced, got %+v", res)
	}
	wf := NewWriteFileTool(fence, errDel)
	if res, _ := wf.Execute(context.Background(), json.RawMessage(`{"path":"secret.txt","content":"new"}`)); !res.IsError || !strings.Contains(res.Output, "via client") {
		t.Fatalf("expected client write error surfaced, got %+v", res)
	}
	ef := NewEditFileTool(fence, errDel)
	if res, _ := ef.Execute(context.Background(), json.RawMessage(`{"path":"secret.txt","old_string":"disk","new_string":"x"}`)); !res.IsError {
		t.Fatalf("expected edit_file client read error surfaced, got %+v", res)
	}
	if data, _ := os.ReadFile(abs); string(data) != "disk content" {
		t.Fatalf("disk file must remain untouched on client error, got %q", string(data))
	}

	// ErrDelegateUnavailable must seamlessly fall back to local disk.
	unavailDel := &errorFSDelegate{readErr: ErrDelegateUnavailable, writeErr: ErrDelegateUnavailable, used: false}
	rf2 := NewReadFileTool(fence, unavailDel)
	if res, _ := rf2.Execute(context.Background(), json.RawMessage(`{"path":"secret.txt"}`)); res.IsError || !strings.Contains(res.Output, "disk content") {
		t.Fatalf("expected fallback read on ErrDelegateUnavailable, got %+v", res)
	}
}

func TestGlobGrepSkipDeniedRuntimeDirs(t *testing.T) {
	ws := t.TempDir()
	tmpDir := t.TempDir()
	rtDir := filepath.Join(ws, ".taskflow", "runtime")
	otherRT := filepath.Join(tmpDir, "runtime")
	for _, d := range []string{rtDir, otherRT} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(ws, "ok.txt"), []byte("NEEDLE_SAFE\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	secretPath := filepath.Join(rtDir, "secret.txt")
	if err := os.WriteFile(secretPath, []byte("NEEDLE_SECRET\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	otherSecret := filepath.Join(otherRT, "id_ed25519")
	if err := os.WriteFile(otherSecret, []byte("NEEDLE_SSH\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	linkPath := filepath.Join(ws, "leak_link.txt")
	if err := os.Symlink(otherSecret, linkPath); err != nil {
		if runtime.GOOS == "windows" {
			t.Skipf("symlink creation requires elevated privilege on Windows: %v", err)
		}
		t.Fatal(err)
	}
	outsideDir := t.TempDir()
	outsideFile := filepath.Join(outsideDir, "outside.txt")
	if err := os.WriteFile(outsideFile, []byte("NEEDLE_OUTSIDE\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	outsideLink := filepath.Join(ws, "outside_link.txt")
	if err := os.Symlink(outsideFile, outsideLink); err != nil {
		t.Fatal(err)
	}

	fence, err := permission.NewPathFenceWithPolicy(ws, []string{tmpDir}, []string{rtDir, otherRT})
	if err != nil {
		t.Fatal(err)
	}

	globRes, _ := NewGlobTool(fence).Execute(context.Background(), json.RawMessage(`{"pattern":"**/*"}`))
	if globRes.IsError || !strings.Contains(globRes.Output, "ok.txt") {
		t.Fatalf("expected ok.txt in glob, got %+v", globRes)
	}
	if strings.Contains(globRes.Output, "secret.txt") || strings.Contains(globRes.Output, "leak_link.txt") || strings.Contains(globRes.Output, "outside_link.txt") {
		t.Fatalf("glob leaked denied or external symlink path: %s", globRes.Output)
	}

	grepRes, _ := NewGrepTool(fence).Execute(context.Background(), json.RawMessage(`{"pattern":"NEEDLE_"}`))
	if grepRes.IsError || !strings.Contains(grepRes.Output, "NEEDLE_SAFE") {
		t.Fatalf("expected NEEDLE_SAFE in grep, got %+v", grepRes)
	}
	if strings.Contains(grepRes.Output, "NEEDLE_SECRET") || strings.Contains(grepRes.Output, "NEEDLE_SSH") || strings.Contains(grepRes.Output, "NEEDLE_OUTSIDE") {
		t.Fatalf("grep leaked denied or external symlink content: %s", grepRes.Output)
	}

	// Direct read/write/edit targeting denied paths must fail.
	rf := NewReadFileTool(fence, nil)
	if res, _ := rf.Execute(context.Background(), json.RawMessage(`{"path":".taskflow/runtime/secret.txt"}`)); !res.IsError {
		t.Fatalf("expected read_file denied for runtime secret, got %+v", res)
	}
	if res, _ := rf.Execute(context.Background(), json.RawMessage(`{"path":"leak_link.txt"}`)); !res.IsError {
		t.Fatalf("expected read_file denied for symlink to denied path, got %+v", res)
	}
	wf := NewWriteFileTool(fence, nil)
	if res, _ := wf.Execute(context.Background(), json.RawMessage(`{"path":".taskflow/runtime/pwn.txt","content":"x"}`)); !res.IsError {
		t.Fatalf("expected write_file denied for runtime dir, got %+v", res)
	}
	ef := NewEditFileTool(fence, nil)
	if res, _ := ef.Execute(context.Background(), json.RawMessage(`{"path":".taskflow/runtime/secret.txt","old_string":"NEEDLE","new_string":"X"}`)); !res.IsError {
		t.Fatalf("expected edit_file denied for runtime secret, got %+v", res)
	}
}

func TestGitToolOptionalDirInsideAllowedRootsOnly(t *testing.T) {
	ws := t.TempDir()
	dataRepo := t.TempDir()
	outsideRepo := t.TempDir()

	runGit := func(dir string, args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v failed: %v\n%s", args, err, string(out))
		}
	}
	runGit(dataRepo, "init")
	if err := os.WriteFile(filepath.Join(dataRepo, "hello.txt"), []byte("hello data\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit(outsideRepo, "init")

	fence, err := permission.NewPathFenceWithPolicy(ws, []string{dataRepo}, nil)
	if err != nil {
		t.Fatal(err)
	}
	gt := NewGitTool(fence)

	// Allowed root dir executes git status cleanly.
	rawAllowed, _ := json.Marshal(map[string]any{"args": []string{"status", "-s"}, "dir": dataRepo})
	prev, err := gt.Preview(context.Background(), rawAllowed)
	if err != nil || prev.OutOfWorkspace {
		t.Fatalf("expected dataRepo in-workspace preview, got %+v err=%v", prev, err)
	}
	res, _ := gt.Execute(context.Background(), rawAllowed)
	if res.IsError || !strings.Contains(res.Output, "hello.txt") {
		t.Fatalf("expected hello.txt in git status of dataRepo, got %+v", res)
	}

	// Outside root dir must be rejected.
	rawOutside, _ := json.Marshal(map[string]any{"args": []string{"status", "-s"}, "dir": outsideRepo})
	prevOut, err := gt.Preview(context.Background(), rawOutside)
	if err != nil || !prevOut.OutOfWorkspace {
		t.Fatalf("expected outsideRepo OutOfWorkspace=true, got %+v err=%v", prevOut, err)
	}
	resOut, _ := gt.Execute(context.Background(), rawOutside)
	if !resOut.IsError || !strings.Contains(resOut.Output, "outside allowed workspace roots") {
		t.Fatalf("expected outsideRepo rejected, got %+v", resOut)
	}
}

type stubFSDelegate struct {
	reads int
}

func (d *stubFSDelegate) ReadTextFile(_ context.Context, _ string, _, _ int) (string, bool, error) {
	d.reads++
	return "from-delegate", true, nil
}
func (d *stubFSDelegate) WriteTextFile(_ context.Context, _, _ string) (bool, error) {
	return false, ErrDelegateUnavailable
}

func TestReadFileAllowsSkillReadOnlyRootAndSkipsACPDelegate(t *testing.T) {
	tmp := t.TempDir()
	ws := filepath.Join(tmp, "ws")
	skillDir := filepath.Join(tmp, "global-skill")
	refDir := filepath.Join(skillDir, "references")
	for _, d := range []string{ws, refDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	wsFile := filepath.Join(ws, "main.go")
	skillFile := filepath.Join(skillDir, "SKILL.md")
	refFile := filepath.Join(refDir, "guide.md")
	if err := os.WriteFile(wsFile, []byte("package main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(skillFile, []byte("global skill body"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(refFile, []byte("ref guide needle"), 0o644); err != nil {
		t.Fatal(err)
	}

	fence, err := permission.NewPathFence(ws)
	if err != nil {
		t.Fatal(err)
	}
	fence.SetReadOnlyRoots([]string{skillDir})

	del := &stubFSDelegate{}
	rf := NewReadFileTool(fence, del)

	// Workspace file still uses delegate.
	wsArgs, _ := json.Marshal(map[string]any{"path": wsFile})
	wsRes, _ := rf.Execute(context.Background(), wsArgs)
	if wsRes.IsError || !strings.Contains(wsRes.Output, "from-delegate") || del.reads != 1 {
		t.Fatalf("expected workspace read via delegate, got res=%+v reads=%d", wsRes, del.reads)
	}

	// Global skill & references/ are treated as in-workspace for read-only Preview and bypass delegate.
	roArgs, _ := json.Marshal(map[string]any{"path": refFile})
	prev, err := rf.Preview(context.Background(), roArgs)
	if err != nil || prev.OutOfWorkspace {
		t.Fatalf("expected refFile Preview OutOfWorkspace=false, got %+v err=%v", prev, err)
	}
	roRes, _ := rf.Execute(context.Background(), roArgs)
	if roRes.IsError || !strings.Contains(roRes.Output, "ref guide needle") || del.reads != 1 {
		t.Fatalf("expected global skill ref read locally without delegate, got res=%+v reads=%d", roRes, del.reads)
	}

	// Mutating tools still mark readOnlyRoots as OutOfWorkspace=true.
	ef := NewEditFileTool(fence, nil)
	editPrev, err := ef.Preview(context.Background(), json.RawMessage(`{"path":`+mustJSON(t, skillFile)+`,"old_string":"global","new_string":"x"}`))
	if err != nil || !editPrev.OutOfWorkspace {
		t.Fatalf("expected edit_file on readOnlyRoot OutOfWorkspace=true, got %+v err=%v", editPrev, err)
	}
	wf := NewWriteFileTool(fence, nil)
	writePrev, err := wf.Preview(context.Background(), json.RawMessage(`{"path":`+mustJSON(t, skillFile)+`,"content":"overwrite"}`))
	if err != nil || !writePrev.OutOfWorkspace {
		t.Fatalf("expected write_file on readOnlyRoot OutOfWorkspace=true, got %+v err=%v", writePrev, err)
	}

	// glob and grep accept readOnlyRoots as in-workspace.
	gl := NewGlobTool(fence)
	glArgs, _ := json.Marshal(map[string]any{"pattern": "**/*.md", "path": skillDir})
	glPrev, err := gl.Preview(context.Background(), glArgs)
	if err != nil || glPrev.OutOfWorkspace {
		t.Fatalf("expected glob on readOnlyRoot OutOfWorkspace=false, got %+v err=%v", glPrev, err)
	}
	gr := NewGrepTool(fence)
	grArgs, _ := json.Marshal(map[string]any{"pattern": "needle", "path": skillDir})
	grPrev, err := gr.Preview(context.Background(), grArgs)
	if err != nil || grPrev.OutOfWorkspace {
		t.Fatalf("expected grep on readOnlyRoot OutOfWorkspace=false, got %+v err=%v", grPrev, err)
	}
}

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
