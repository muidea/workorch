package server

import (
	"bytes"
	"context"
	"go/ast"
	"go/parser"
	"go/token"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/appmodelcore"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/content"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/readmodelcore"
	"github.com/muidea/workorch/internal/pkg/common"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

func TestBusinessJSONResponsesDisablePersistentCache(t *testing.T) {
	for name, write := range map[string]func(http.ResponseWriter){
		"artifact": func(w http.ResponseWriter) {
			writeArtifactContent(w, content.ArtifactContent{Content: []byte("原始产物")})
		},
		"runtime": func(w http.ResponseWriter) {
			writeRuntimeRawContent(w, content.RuntimeRawContent{Content: []byte("原始诊断")})
		},
	} {
		t.Run(name, func(t *testing.T) {
			response := httptest.NewRecorder()
			write(response)
			if response.Code != http.StatusOK || response.Header().Get("Cache-Control") != "no-store" {
				t.Fatalf("raw response permits persistent cache: status=%d headers=%v", response.Code, response.Header())
			}
		})
	}
	for _, status := range []int{http.StatusOK, http.StatusCreated, http.StatusAccepted, http.StatusBadRequest, http.StatusNotFound, http.StatusConflict} {
		response := httptest.NewRecorder()
		writeJSON(response, status, struct {
			Value string `json:"value"`
		}{Value: "原始业务内容"})
		if response.Code != status || response.Header().Get("Cache-Control") != "no-store" || response.Header().Get("Content-Type") != "application/json" {
			t.Fatalf("business response permits persistent cache: status=%d headers=%v", response.Code, response.Header())
		}
	}
}

func TestRuntimeRawOutputHTTPPreservesBinaryBytesAndReportsIncompleteStorage(t *testing.T) {
	raw := []byte{0, 255, '\r', '\n'}
	response := httptest.NewRecorder()
	writeRuntimeRawContent(response, content.RuntimeRawContent{
		Ref: "owner-read-ref", FileName: "stdout.bin", Content: raw, ContentSHA256: "saved-hash",
		OutputIdentity: &runtimecontract.RuntimeValidationOutputIdentity{Bytes: 8, SavedBytes: 4, SHA256: "original-hash", Complete: false, OmittedReason: "output_capacity_exceeded", Storage: &runtimecontract.RuntimeValidationOutputStorage{OmittedReason: "storage_unavailable"}},
	})
	if response.Code != http.StatusOK || !bytes.Equal(response.Body.Bytes(), raw) || response.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("raw output changed or cached: status=%d body=%v headers=%v", response.Code, response.Body.Bytes(), response.Header())
	}
	for key, want := range map[string]string{
		"X-Workorch-Content-SHA256": "saved-hash", "X-Workorch-Output-SHA256": "original-hash",
		"X-Workorch-Output-Bytes": "8", "X-Workorch-Output-Saved-Bytes": "4",
		"X-Workorch-Output-Complete": "false", "X-Workorch-Output-Omitted-Reason": "output_capacity_exceeded",
		"X-Workorch-Output-Storage-Omitted-Reason": "storage_unavailable",
	} {
		if got := response.Header().Get(key); got != want {
			t.Fatalf("%s=%q, want %q", key, got, want)
		}
	}
}

func exprCalleeName(expr ast.Expr) string {
	switch node := expr.(type) {
	case *ast.Ident:
		return node.Name
	case *ast.SelectorExpr:
		return node.Sel.Name
	default:
		return ""
	}
}

func isHTTPMethodGetExpr(expr ast.Expr) bool {
	sel, ok := expr.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	pkg, ok := sel.X.(*ast.Ident)
	return ok && pkg.Name == "http" && sel.Sel.Name == "MethodGet"
}

func TestCachedRunSnapshotRestrictedToReadOnlyHTTPRoutes(t *testing.T) {
	_, currentFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	dir := filepath.Dir(currentFile)
	entries, err := filepath.Glob(filepath.Join(dir, "*.go"))
	if err != nil {
		t.Fatalf("Glob: %v", err)
	}
	fset := token.NewFileSet()
	parsedFiles := make(map[string]*ast.File)
	for _, filePath := range entries {
		if strings.HasSuffix(filePath, "_test.go") {
			continue
		}
		unit, err := parser.ParseFile(fset, filePath, nil, 0)
		if err != nil {
			t.Fatalf("ParseFile %s: %v", filePath, err)
		}
		parsedFiles[filePath] = unit
	}
	if len(parsedFiles) == 0 {
		t.Fatalf("no production .go files parsed in %s", dir)
	}

	readOnlyCacheFns := map[string]bool{
		"readWorkspaceSnapshotCached":       true,
		"readWorkspaceDetailSnapshotCached": true,
		"readRunSnapshotCached":             true,
		"ContextWithCachedRunSnapshot":      true,
		"writeRunSnapshot":                  true,
	}

	// Track read-only snapshot cache call sites so non-GET routes and
	// unexpected helpers are caught statically.
	nonGETHandlerViolations := []string{}
	snapshotContextSites := []string{}
	cachedHelperSites := []string{}

	inGetHandler := map[*ast.CallExpr]bool{}
	for filePath, file := range parsedFiles {
		base := filepath.Base(filePath)
		for _, decl := range file.Decls {
			fnDecl, isFn := decl.(*ast.FuncDecl)
			if !isFn || fnDecl.Body == nil {
				continue
			}
			fnName := fnDecl.Name.Name
			// Mark calls occurring inside AddHandler(..., http.MethodGet, ...) callbacks.
			ast.Inspect(fnDecl.Body, func(n ast.Node) bool {
				call, isCall := n.(*ast.CallExpr)
				if !isCall || exprCalleeName(call.Fun) != "AddHandler" || len(call.Args) < 3 {
					return true
				}
				if isHTTPMethodGetExpr(call.Args[1]) {
					ast.Inspect(call.Args[2], func(inner ast.Node) bool {
						if innerCall, ok := inner.(*ast.CallExpr); ok {
							inGetHandler[innerCall] = true
						}
						return true
					})
				} else {
					ast.Inspect(call.Args[2], func(inner ast.Node) bool {
						innerCall, ok := inner.(*ast.CallExpr)
						if !ok {
							return true
						}
						target := exprCalleeName(innerCall.Fun)
						if readOnlyCacheFns[target] || target == "handleWorkspaceScopedRunGet" {
							nonGETHandlerViolations = append(nonGETHandlerViolations, base+":"+fnName+" calls "+target)
						}
						return true
					})
				}
				return true
			})
			ast.Inspect(fnDecl.Body, func(n ast.Node) bool {
				call, isCall := n.(*ast.CallExpr)
				if !isCall {
					return true
				}
				callee := exprCalleeName(call.Fun)
				if callee == "" {
					return true
				}
				if callee == "ContextWithCachedRunSnapshot" {
					snapshotContextSites = append(snapshotContextSites, base+":"+fnName)
					if base != "http_run_cache.go" || fnName != "readWorkspaceSnapshotSingleflight" {
						t.Errorf("ContextWithCachedRunSnapshot used outside readWorkspaceSnapshotSingleflight: %s:%s", base, fnName)
					}
				}
				if base != "http_run_cache.go" && (callee == "readWorkspaceSnapshotCached" || callee == "readWorkspaceDetailSnapshotCached" || callee == "readRunSnapshotCached") {
					cachedHelperSites = append(cachedHelperSites, base+":"+fnName+"->"+callee)
					allowed := inGetHandler[call] || (base == "http_run.go" && fnName == "writeRunSnapshot")
					if !allowed {
						t.Errorf("cached snapshot helper %s called outside GET AddHandler or writeRunSnapshot: %s:%s", callee, base, fnName)
					}
				}
				if callee == "writeRunSnapshot" && !(base == "http_run.go" && fnName == "handleWorkspaceScopedRunGet") {
					nonGETHandlerViolations = append(nonGETHandlerViolations, base+":"+fnName+" calls writeRunSnapshot outside handleWorkspaceScopedRunGet")
				}
				if callee == "handleWorkspaceScopedRunGet" && !inGetHandler[call] {
					nonGETHandlerViolations = append(nonGETHandlerViolations, base+":"+fnName+" calls handleWorkspaceScopedRunGet outside GET AddHandler")
				}
				return true
			})
		}
	}

	if len(snapshotContextSites) != 1 {
		t.Fatalf("ContextWithCachedRunSnapshot call sites = %v, want exactly 1", snapshotContextSites)
	}
	if len(cachedHelperSites) == 0 {
		t.Fatal("expected at least one GET route call site to cached snapshot helpers")
	}
	if len(nonGETHandlerViolations) > 0 {
		t.Fatalf("non-GET routes referenced cached snapshot helpers: %v", nonGETHandlerViolations)
	}
}

func TestClearRunSnapshotCachePreventsStaleSnapshotInjectionInSingleflight(t *testing.T) {
	state := newTestServerState(t, normalizeConfig(Config{Backend: "memory"}))
	state.cacheRunSnapshot(readmodelcore.RunSnapshotState{
		Workspace: appmodelcore.Workspace{ID: "ws-guard", State: string(common.WorkspaceStateActive)},
		Run:       appmodelcore.Run{ID: "run-001", WorkspaceID: "ws-guard", State: string(common.RunStateCompleted)},
	})

	state.clearRunSnapshotCache()

	var sawCached bool
	state.readWorkspaceDetailSnapshot = func(ctx context.Context, _, _, workspaceID string) (readmodelcore.WorkspaceSnapshotState, error) {
		_, sawCached = readmodelcore.CachedRunSnapshotFromContext(ctx)
		return readmodelcore.WorkspaceSnapshotState{
			Workspace: appmodelcore.Workspace{ID: workspaceID, State: string(common.WorkspaceStateActive)},
		}, nil
	}

	if _, err := state.readWorkspaceDetailSnapshotCached(context.Background(), "ws-guard"); err != nil {
		t.Fatalf("readWorkspaceDetailSnapshotCached: %v", err)
	}
	if sawCached {
		t.Fatal("cleared runSnapshotCache still injected stale CachedRunSnapshot into singleflight loader context")
	}
}

func TestRunSnapshotInflightWarmDoesNotRepopulateAfterClear(t *testing.T) {
	state := newTestServerState(t, normalizeConfig(Config{Backend: "memory"}))
	ctx := common.ContextWithRuntimeWorkspaceID(context.Background(), "ws-epoch")
	started := make(chan struct{})
	release := make(chan struct{})
	var callCount atomic.Int32
	state.readRunSnapshot = func(context.Context, string, string, string) (readmodelcore.RunSnapshotState, error) {
		if callCount.Add(1) == 1 {
			close(started)
			<-release
		}
		return readmodelcore.RunSnapshotState{
			Workspace: appmodelcore.Workspace{ID: "ws-epoch", State: string(common.WorkspaceStateActive)},
			Run:       appmodelcore.Run{ID: "run-epoch", WorkspaceID: "ws-epoch", State: string(common.RunStateCompleted)},
		}, nil
	}

	state.warmRunSnapshotCache(ctx, "run-epoch", string(common.RunStateCompleted))
	<-started

	waitDone := make(chan struct{})
	var waiterSnap readmodelcore.RunSnapshotState
	var waiterErr error
	var waiterAttached bool
	go func() {
		defer close(waitDone)
		waiterSnap, waiterErr, waiterAttached = state.waitRunSnapshotInflight(ctx, "run-epoch")
	}()
	// Wait briefly for the waiter goroutine to register on inflight.done before clearing.
	time.Sleep(20 * time.Millisecond)

	state.clearRunSnapshotCache()
	close(release)
	<-waitDone

	if !waiterAttached || waiterErr != nil || waiterSnap.Run.ID != "run-epoch" {
		t.Fatalf("waiter result attached=%v err=%v runID=%q, want attached=true err=nil runID=run-epoch", waiterAttached, waiterErr, waiterSnap.Run.ID)
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		state.runSnapshotCacheMu.Lock()
		entry := state.runSnapshotEntries[runSnapshotCacheKey(ctx, "run-epoch")]
		busy := entry != nil && entry.inflight != nil
		state.runSnapshotCacheMu.Unlock()
		if !busy {
			break
		}
		time.Sleep(2 * time.Millisecond)
	}
	if _, ok := state.cachedRunSnapshot(ctx, "run-epoch"); ok {
		t.Fatal("stale in-flight warm repopulated runSnapshotCache after clearRunSnapshotCache")
	}

	state.warmRunSnapshotCache(ctx, "run-epoch", string(common.RunStateCompleted))
	var cachedOK bool
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if _, cachedOK = state.cachedRunSnapshot(ctx, "run-epoch"); cachedOK {
			break
		}
		time.Sleep(2 * time.Millisecond)
	}
	if !cachedOK {
		t.Fatal("subsequent warm without invalidation did not populate runSnapshotCache")
	}
}
