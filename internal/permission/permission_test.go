package permission

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"testing"
)

type recordingApprover struct {
	calls int
	resp  ApprovalResponse
}

func (r *recordingApprover) Approve(context.Context, ApprovalRequest) (ApprovalResponse, error) {
	r.calls++
	return r.resp, nil
}

func TestPathFencePreventsSymlinkEscape(t *testing.T) {
	tmp := t.TempDir()
	ws := filepath.Join(tmp, "ws")
	outside := filepath.Join(tmp, "outside")
	if err := os.MkdirAll(ws, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(outside, 0o755); err != nil {
		t.Fatal(err)
	}
	escapeLink := filepath.Join(ws, "escape")
	if err := os.Symlink(outside, escapeLink); err != nil {
		if runtime.GOOS == "windows" {
			t.Skipf("symlink creation requires elevated privilege on Windows: %v", err)
		}
		t.Fatal(err)
	}

	fence, err := NewPathFence(ws)
	if err != nil {
		t.Fatal(err)
	}

	// Normal relative path
	got, inWS, err := fence.Resolve("a/b/new.txt")
	if err != nil || !inWS {
		t.Fatalf("expected new relative path inside ws, got %s inWS=%v err=%v", got, inWS, err)
	}

	// Dot-dot escape
	_, inWS, err = fence.Resolve("../outside/secret.txt")
	if err != nil || inWS {
		t.Fatalf("expected ../ escape to be outside ws, inWS=%v err=%v", inWS, err)
	}

	// Symlink escape to existing directory
	_, inWS, err = fence.Resolve("escape")
	if err != nil || inWS {
		t.Fatalf("expected symlink escape to be outside ws, inWS=%v err=%v", inWS, err)
	}

	// Symlink escape with non-existent leaf file (write_file target)
	got, inWS, err = fence.Resolve("escape/sub/new.txt")
	if err != nil || inWS {
		t.Fatalf("expected symlink+missing leaf escape to be outside ws, got=%s inWS=%v err=%v", got, inWS, err)
	}
}

func TestGateModeMatrix(t *testing.T) {
	ctx := context.Background()
	req := ApprovalRequest{ToolName: "write_file", Summary: "write a.txt"}

	// read_only denies writes and out-of-workspace reads
	ro := NewGate(ModeReadOnly, &recordingApprover{resp: ApprovalResponse{Decision: DecisionAllowOnce}})
	if resp, _ := ro.CheckAndApprove(ctx, req, true, false, "/ws/a.txt"); resp.Decision != DecisionAllowOnce {
		t.Fatalf("read_only should allow in-ws read, got %+v", resp)
	}
	if resp, _ := ro.CheckAndApprove(ctx, req, false, false, "/ws/a.txt"); resp.Decision != DecisionDeny {
		t.Fatalf("read_only should deny write, got %+v", resp)
	}
	if resp, _ := ro.CheckAndApprove(ctx, req, true, true, "/etc/passwd"); resp.Decision != DecisionDeny {
		t.Fatalf("read_only should deny out-of-ws read, got %+v", resp)
	}

	// ask caches allow_session for in-ws tool, but not across external directories
	rec := &recordingApprover{resp: ApprovalResponse{Decision: DecisionAllowSession}}
	ask := NewGate(ModeAsk, rec)
	if resp, _ := ask.CheckAndApprove(ctx, req, false, false, "/ws/a.txt"); resp.Decision != DecisionAllowSession {
		t.Fatalf("ask first write failed: %+v", resp)
	}
	if resp, _ := ask.CheckAndApprove(ctx, req, false, false, "/ws/b.txt"); resp.Decision != DecisionAllowSession {
		t.Fatalf("ask second write failed: %+v", resp)
	}
	if rec.calls != 1 {
		t.Fatalf("expected 1 approver call due to allow_session, got %d", rec.calls)
	}

	// Out-of-workspace still triggers approver for new external dir
	if _, _ = ask.CheckAndApprove(ctx, req, false, true, "/ext1/a.txt"); rec.calls != 2 {
		t.Fatalf("expected approver call for ext1, got %d", rec.calls)
	}
	if _, _ = ask.CheckAndApprove(ctx, req, false, true, "/ext1/b.txt"); rec.calls != 2 {
		t.Fatalf("expected cached grant for ext1, got %d", rec.calls)
	}
	if _, _ = ask.CheckAndApprove(ctx, req, false, true, "/ext2/c.txt"); rec.calls != 3 {
		t.Fatalf("expected fresh approver call for ext2, got %d", rec.calls)
	}

	// full_auto allows in-ws writes without prompt, still asks for out-of-ws
	faRec := &recordingApprover{resp: ApprovalResponse{Decision: DecisionDeny, Reason: "no external"}}
	fa := NewGate(ModeFullAuto, faRec)
	if resp, _ := fa.CheckAndApprove(ctx, req, false, false, "/ws/a.txt"); resp.Decision != DecisionAllowOnce || faRec.calls != 0 {
		t.Fatalf("full_auto should auto-allow in-ws write, got %+v calls=%d", resp, faRec.calls)
	}
	if resp, _ := fa.CheckAndApprove(ctx, req, false, true, "/ext/a.txt"); resp.Decision != DecisionDeny || faRec.calls != 1 {
		t.Fatalf("full_auto should prompt out-of-ws, got %+v calls=%d", resp, faRec.calls)
	}

	// SessionGrants returns sorted tool/dir grants and ResetSessionGrants clears them.
	tools, dirs := ask.SessionGrants()
	if len(tools) != 1 || tools[0] != "write_file" {
		t.Fatalf("expected tool grant [write_file], got %v", tools)
	}
	wantExt1, wantExt2 := filepath.FromSlash("/ext1"), filepath.FromSlash("/ext2")
	if len(dirs) != 2 || dirs[0] != wantExt1 || dirs[1] != wantExt2 {
		t.Fatalf("expected sorted dir grants [%s %s], got %v", wantExt1, wantExt2, dirs)
	}
	ask.ResetSessionGrants()
	tools, dirs = ask.SessionGrants()
	if len(tools) != 0 || len(dirs) != 0 {
		t.Fatalf("expected empty grants after reset, got tools=%v dirs=%v", tools, dirs)
	}
}

func TestPathFenceMultiRootAndDeniedSymlinkEscape(t *testing.T) {
	tmp := t.TempDir()
	ws := filepath.Join(tmp, "ws")
	dataDir := filepath.Join(tmp, "data")
	tmpDir := filepath.Join(tmp, "tmp")
	outside := filepath.Join(tmp, "outside")
	runtimeSSH := filepath.Join(tmpDir, "runtime", "ssh")
	wsRuntime := filepath.Join(ws, ".taskflow", "runtime")
	wsState := filepath.Join(ws, ".taskflow", "runtime_state.json")

	for _, d := range []string{ws, dataDir, tmpDir, outside, runtimeSSH, wsRuntime} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	idKey := filepath.Join(runtimeSSH, "id_ed25519")
	if err := os.WriteFile(idKey, []byte("PRIVATE"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(wsState, []byte(`{"secret":true}`), 0o600); err != nil {
		t.Fatal(err)
	}

	fence, err := NewPathFenceWithPolicy(
		ws,
		[]string{dataDir, tmpDir, dataDir, "relative/ignored"},
		[]string{wsRuntime, wsState, filepath.Join(tmpDir, "runtime")},
	)
	if err != nil {
		t.Fatal(err)
	}
	if len(fence.Roots()) != 3 {
		t.Fatalf("expected 3 deduplicated absolute roots, got %v", fence.Roots())
	}

	// Primary root, DATA_DIR, and TMP_DIR attachments are in-workspace.
	for _, p := range []string{
		filepath.Join(ws, "README.md"),
		filepath.Join(dataDir, "pkg", "main.go"),
		filepath.Join(tmpDir, "chat-attachments", "a.png"),
		"../data/pkg/main.go",
	} {
		if _, inWS, rerr := fence.Resolve(p); rerr != nil || !inWS {
			t.Fatalf("expected %q allowed inside multi-root fence, inWS=%v err=%v", p, inWS, rerr)
		}
	}

	// Completely external path is out-of-workspace.
	if _, inWS, rerr := fence.Resolve(filepath.Join(outside, "x.txt")); rerr != nil || inWS {
		t.Fatalf("expected outside path out-of-workspace, inWS=%v err=%v", inWS, rerr)
	}

	// Direct denied paths fail with ErrPathDenied and never report inWorkspace=true.
	for _, p := range []string{wsRuntime, wsState, idKey, ".taskflow/runtime/token"} {
		if _, inWS, rerr := fence.Resolve(p); !errors.Is(rerr, ErrPathDenied) || inWS {
			t.Fatalf("expected ErrPathDenied for %q, got inWS=%v err=%v", p, inWS, rerr)
		}
		if !fence.IsDenied(p) {
			t.Fatalf("expected IsDenied(%q) == true", p)
		}
	}

	// Symlink escape and dangling symlink escape into denied runtime/ssh/id_ed25519.
	linkToKey := filepath.Join(ws, "key_link")
	if err := os.Symlink(idKey, linkToKey); err != nil {
		if runtime.GOOS == "windows" {
			t.Skipf("symlink creation requires elevated privilege on Windows: %v", err)
		}
		t.Fatal(err)
	}
	if _, inWS, rerr := fence.Resolve(linkToKey); !errors.Is(rerr, ErrPathDenied) || inWS {
		t.Fatalf("expected symlink to denied key blocked, got inWS=%v err=%v", inWS, rerr)
	}
	if !fence.IsDenied(linkToKey) {
		t.Fatalf("expected IsDenied on symlink to denied key == true")
	}

	danglingTarget := filepath.Join(runtimeSSH, "future_key")
	danglingLink := filepath.Join(ws, "dangling_key_link")
	if err := os.Symlink(danglingTarget, danglingLink); err != nil {
		t.Fatal(err)
	}
	if _, inWS, rerr := fence.Resolve(danglingLink); !errors.Is(rerr, ErrPathDenied) || inWS {
		t.Fatalf("expected dangling symlink to denied runtime path blocked, got inWS=%v err=%v", inWS, rerr)
	}
	if !fence.IsDenied(danglingLink) {
		t.Fatalf("expected IsDenied on dangling symlink to denied path == true")
	}
}

func TestPathFenceReadOnlyRootsPolicy(t *testing.T) {
	tmp := t.TempDir()
	ws := filepath.Join(tmp, "ws")
	roDir := filepath.Join(tmp, "global-skill")
	deniedDir := filepath.Join(roDir, "secret")
	for _, d := range []string{ws, roDir, deniedDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	skillFile := filepath.Join(roDir, "SKILL.md")
	secretFile := filepath.Join(deniedDir, "token.txt")
	if err := os.WriteFile(skillFile, []byte("skill"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(secretFile, []byte("secret"), 0o600); err != nil {
		t.Fatal(err)
	}

	fence, err := NewPathFenceWithPolicy(ws, nil, []string{deniedDir})
	if err != nil {
		t.Fatal(err)
	}
	fsRoot := filepath.VolumeName(tmp) + string(filepath.Separator)
	fence.SetReadOnlyRoots([]string{roDir, deniedDir, fsRoot, "relative/ignored"})

	// Resolve (writable) must still treat roDir as out-of-workspace.
	if _, inWS, rerr := fence.Resolve(skillFile); rerr != nil || inWS {
		t.Fatalf("Resolve must not mark readOnlyRoot writable, got inWS=%v err=%v", inWS, rerr)
	}
	// ResolveReadOnly marks roDir as inReadOnly=true.
	if _, inWS, inRO, rerr := fence.ResolveReadOnly(skillFile); rerr != nil || inWS || !inRO {
		t.Fatalf("expected inWS=false inRO=true for skillFile, got inWS=%v inRO=%v err=%v", inWS, inRO, rerr)
	}
	// Denied paths take precedence over readOnlyRoots.
	if _, _, _, rerr := fence.ResolveReadOnly(secretFile); !errors.Is(rerr, ErrPathDenied) {
		t.Fatalf("expected ErrPathDenied for denied path inside readOnlyRoot, got %v", rerr)
	}
	if runtime.GOOS != "windows" {
		link := filepath.Join(roDir, "leak")
		if err := os.Symlink(secretFile, link); err != nil {
			t.Fatal(err)
		}
		if _, _, _, rerr := fence.ResolveReadOnly(link); !errors.Is(rerr, ErrPathDenied) {
			t.Fatalf("expected symlink to denied file blocked via ResolveReadOnly, got %v", rerr)
		}
	}
	if got := fence.ReadOnlyRoots(); len(got) != 1 {
		t.Fatalf("expected denied and relative entries filtered from ReadOnlyRoots, got %v", got)
	}

	// Concurrent SetReadOnlyRoots / ResolveReadOnly must be race-free.
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(2)
		go func() {
			defer wg.Done()
			for j := 0; j < 20; j++ {
				fence.SetReadOnlyRoots([]string{roDir})
			}
		}()
		go func() {
			defer wg.Done()
			for j := 0; j < 20; j++ {
				_, _, _, _ = fence.ResolveReadOnly(skillFile)
			}
		}()
	}
	wg.Wait()
}
