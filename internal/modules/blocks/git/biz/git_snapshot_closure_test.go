package git

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	magicevent "github.com/muidea/magicCommon/event"
	basebiz "github.com/muidea/workorch/internal/modules/base/biz"
	gitcommon "github.com/muidea/workorch/internal/modules/blocks/git/pkg/common"
	gitevents "github.com/muidea/workorch/internal/modules/blocks/git/pkg/events"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

func writeNestedTestFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", filepath.Dir(path), err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

func TestCapabilityStateCollectsPendingTargetRefsUninitializedAndInitialized(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}
	ctx := context.Background()
	adapter := NewRuntimeAdapter()
	dir := t.TempDir()
	writeNestedTestFile(t, filepath.Join(dir, "go.mod"), "module example.com/test\n\ngo 1.24\n")
	writeNestedTestFile(t, filepath.Join(dir, "cmd", "main.go"), "package main\nfunc main() {}\n")
	writeNestedTestFile(t, filepath.Join(dir, "workorch_validation", "pkg", "input_test.go"), "package pkg\n")

	uninitSnap, err := adapter.CapabilityState(ctx, "req-git", "workspace_deliverable", dir)
	if err != nil {
		t.Fatalf("CapabilityState(uninit): %v", err)
	}
	wantPending := []string{"cmd/main.go", "go.mod", "workorch_validation/pkg/input_test.go"}
	if uninitSnap.Disposition != runtimecontract.RuntimeCapabilityStateSequenceRequired ||
		!reflect.DeepEqual(uninitSnap.PendingTargetRefs, wantPending) {
		t.Fatalf("uninit PendingTargetRefs = %+v (disp=%s), want %+v", uninitSnap.PendingTargetRefs, uninitSnap.Disposition, wantPending)
	}

	writeNestedTestFile(t, filepath.Join(dir, "README.md"), "# added\n")
	uninitSnap2, err := adapter.CapabilityState(ctx, "req-git", "workspace_deliverable", dir)
	if err != nil {
		t.Fatalf("CapabilityState(uninit2): %v", err)
	}
	if uninitSnap2.ObservedRevision == uninitSnap.ObservedRevision {
		t.Fatalf("adding untracked file must change ObservedRevision in uninitialized workspace")
	}

	// Initialize and stage only go.mod + cmd/main.go; README.md & workorch_validation stay pending.
	for _, args := range [][]string{
		{"init", "-q"},
		{"config", "user.email", "test@example.local"},
		{"config", "user.name", "WorkOrch Test"},
		{"add", "--", "go.mod", "cmd/main.go"},
	} {
		if out, cmdErr := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); cmdErr != nil {
			t.Fatalf("git %v: %v\n%s", args, cmdErr, out)
		}
	}
	initSnap, err := adapter.CapabilityState(ctx, "req-git", "workspace_deliverable", dir)
	if err != nil {
		t.Fatalf("CapabilityState(init partial staged): %v", err)
	}
	wantAfterPartial := []string{"README.md", "workorch_validation/pkg/input_test.go"}
	if !reflect.DeepEqual(initSnap.PendingTargetRefs, wantAfterPartial) {
		t.Fatalf("init PendingTargetRefs after partial stage = %+v, want %+v", initSnap.PendingTargetRefs, wantAfterPartial)
	}

	// Bounded over-limit uninitialized directory fails closed (> gitSnapshotMaxObjects).
	overDir := t.TempDir()
	for i := 0; i <= gitSnapshotMaxObjects; i++ {
		writeNestedTestFile(t, filepath.Join(overDir, fmt.Sprintf("f-%04d.txt", i)), "x\n")
	}
	if _, err := adapter.CapabilityState(ctx, "req-git", "workspace_deliverable", overDir); err == nil {
		t.Fatalf("expected >%d files in uninitialized directory to fail closed", gitSnapshotMaxObjects)
	}
}

func TestProbeRuntimeOperationFeasibilityStageChangesCoverageSegmentBoundary(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}
	workspace := t.TempDir()
	writeNestedTestFile(t, filepath.Join(workspace, "go.mod"), "module example.com/test\n")
	writeNestedTestFile(t, filepath.Join(workspace, "cmd", "main.go"), "package main\n")
	writeNestedTestFile(t, filepath.Join(workspace, "cmd_extra", "extra.go"), "package extra\n")
	writeNestedTestFile(t, filepath.Join(workspace, "workorch_validation", "pkg", "input_test.go"), "package pkg\n")
	for _, args := range [][]string{
		{"init", "-q"},
		{"config", "user.email", "test@example.local"},
		{"config", "user.name", "WorkOrch Test"},
	} {
		if out, err := exec.Command("git", append([]string{"-C", workspace}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	module := &Biz{runtimeAdapter: NewRuntimeAdapter()}
	snapshot, err := module.runtimeAdapter.CapabilityState(context.Background(), "admissibility-git", "workspace_deliverable", workspace)
	if err != nil {
		t.Fatal(err)
	}
	inventory, err := runtimecontract.NewRuntimeOperationAdmissibility(
		"admissibility-git", ModuleID, []string{StepKindWrite}, nil, []string{gitWorkspaceRepositorySelector},
		[]string{"repository-state-snapshot:" + snapshot.SnapshotID}, snapshot.ObservedRevision,
	)
	if err != nil {
		t.Fatal(err)
	}
	auth := mustRuntimeOperationAuthorizationIdentity(t, StepKindWrite)
	auth.Target = runtimecontract.RuntimeOperationTargetAuthorization{
		Policy:            runtimecontract.RuntimeOperationTargetPolicyExistingOwnerScope,
		OwnerSelectorRefs: []string{gitWorkspaceRepositorySelector},
	}
	probe := func(pathspecs []string) *runtimecontract.FailureFact {
		addOp := gitcommon.OperationAdd
		op := runtimecontract.RuntimeOperation{
			ID: "stage-op", Kind: StepKindWrite, RequiredOperationRef: "stage-changes",
			TargetRefs: []string{gitWorkspaceRepositorySelector},
			Parameters: []runtimecontract.OperationParameter{
				{Name: "operation", String: &addOp},
				{Name: "pathspecs", StringList: pathspecs},
			},
		}
		return module.runtimeOperationFeasibility(context.Background(), gitevents.ProbeRuntimeOperationFeasibilityCommand{
			WorkspaceID: "ws-git", RunID: "run-git", WorkspaceDeliverableDirectory: workspace,
			Transaction:           runtimecontract.AuthorityTransaction{AuthoritySnapshotID: "snap-1"},
			Admissibility:         inventory,
			CandidateManifestHash: "manifest-1", OperationAuthorization: auth,
			Operation: op,
		})
	}

	// Prefix "cmd" must cover cmd/main.go but NOT cmd_extra/extra.go.
	failure := probe([]string{"go.mod", "cmd", "workorch_validation"})
	if failure == nil || failure.Code != "git_stage_changes_incomplete" || !strings.Contains(failure.Message, "cmd_extra/extra.go") {
		t.Fatalf("segment-boundary check failure = %+v, want git_stage_changes_incomplete naming cmd_extra/extra.go", failure)
	}
	if ownerFeasibilityCategory(failure) != runtimecontract.RuntimeOwnerFeasibilityCategoryPolicyDisallowed {
		t.Fatalf("category = %q, want policy_disallowed", ownerFeasibilityCategory(failure))
	}

	// Directory prefixes covering all pending roots succeed.
	if okFailure := probe([]string{"go.mod", "cmd", "cmd_extra", "workorch_validation"}); okFailure != nil {
		t.Fatalf("complete directory pathspecs rejected unexpectedly: %+v", okFailure)
	}
}

func TestExecuteCommitRejectsDirtyWorkingTreeAndReconciliationRequiresClean(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}
	ctx := context.Background()
	repo := newTestRepo(t)
	writeNestedTestFile(t, filepath.Join(repo, "staged.go"), "package main\n")
	runGitForTest(t, repo, "add", "--", "staged.go")
	writeNestedTestFile(t, filepath.Join(repo, "leftover.txt"), "untracked\n")

	adapter := NewRuntimeAdapter()
	res, err := adapter.ExecuteOperation(ctx, RuntimeOperationRequest{
		Kind: gitcommon.StepKindWrite, WorkspaceDeliverableDirectory: repo,
		Operation: gitcommon.OperationCommit, Message: "partial snapshot",
	})
	if err == nil || res.Status != "rejected" || res.ErrorCode != gitcommon.ErrorWorkspaceNotClean {
		t.Fatalf("dirty executeCommit = (res=%+v, err=%v), want rejected %s", res, err, gitcommon.ErrorWorkspaceNotClean)
	}
	out, outErr := exec.Command("git", "-C", repo, "rev-list", "--count", "HEAD").CombinedOutput()
	if outErr != nil || strings.TrimSpace(string(out)) != "1" {
		t.Fatalf("dirty executeCommit created a commit or failed rev-list: out=%q, err=%v, want 1", strings.TrimSpace(string(out)), outErr)
	}

	hub := magicevent.NewHub(16)
	t.Cleanup(func() { hub.Terminate(ctx) })
	owner := &Biz{Base: basebiz.New(ModuleID, hub, nil), runtimeAdapter: adapter}
	if err := owner.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { owner.Teardown(ctx) })
	binding := runtimecontract.RuntimeCWIReconciliationBindingRef{
		BindingID:              "binding-git",
		BindingHash:            "hash-git",
		CoverageWorkItemID:     "cwi-git",
		OwnerModuleIDs:         []string{ModuleID},
		RequiredEvidenceKinds:  []string{runtimecontract.EvidenceKindStateChange},
		AllowedOperationKinds:  []string{StepKindWrite},
		TargetSelectorRef:      gitWorkspaceRepositorySelector,
		TargetSelectorOwnerRef: ModuleID,
	}
	reconcile := func(reqID string) runtimecontract.RuntimeCWIReconciliationObservation {
		cmd := gitevents.QueryRuntimeCWIReconciliationCommand{
			RequestID: reqID, WorkspaceID: "ws-1", RunID: "run-1", Generation: 1,
			DefinitionRevision: "def-1", BindingSetHash: "bset-1", OwnerModuleID: ModuleID,
			WorkspaceDeliverableDirectory: repo, WorkspaceBaselineRevision: "tree-1",
			WorkspaceBaselineRef: "workspace-tree/tree-1", Binding: binding,
		}
		resp := hub.Send(magicevent.NewEventWithContext(
			gitevents.TopicQueryRuntimeCWIReconciliation,
			runtimecontract.RuntimeModuleOrchestrator, ModuleID, magicevent.NewHeader(), ctx, cmd,
		))
		if resp.Error() != nil {
			t.Fatalf("reconcile query error: %v", resp.Error())
		}
		data, _ := resp.Get()
		res, ok := data.(gitevents.QueryRuntimeCWIReconciliationResult)
		if !ok {
			t.Fatalf("reconcile query response type = %T", data)
		}
		return res.Observation
	}
	dirtyObs := reconcile("req-rec-dirty")
	if dirtyObs.Status != runtimecontract.RuntimeCWIReconciliationObservationUnsatisfied || dirtyObs.OriginalDiagnostic == nil || dirtyObs.OriginalDiagnostic.OriginalCode != "repository_not_clean" {
		t.Fatalf("dirty reconciliation observation = %+v", dirtyObs)
	}
	runGitForTest(t, repo, "add", "--", "leftover.txt")
	if _, err := adapter.ExecuteOperation(ctx, RuntimeOperationRequest{
		Kind: gitcommon.StepKindWrite, WorkspaceDeliverableDirectory: repo,
		Operation: gitcommon.OperationCommit, Message: "clean snapshot",
	}); err != nil {
		t.Fatalf("clean executeCommit failed: %v", err)
	}
	if cleanObs := reconcile("req-rec-clean"); cleanObs.Status != runtimecontract.RuntimeCWIReconciliationObservationSatisfied {
		t.Fatalf("clean reconciliation observation = %+v, want satisfied", cleanObs)
	}
}

func TestExecuteCommitDirtyTreeUnbornAndExistingCleanSnapshotClosure(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}
	ctx := context.Background()
	adapter := NewRuntimeAdapter()

	// 1. Dirty working tree with ZERO staged files must reject with ErrorWorkspaceNotClean (NOT no_op).
	dirtyRepo := newTestRepo(t)
	writeNestedTestFile(t, filepath.Join(dirtyRepo, "dirty.txt"), "unstaged\n")
	dirtyRes, dirtyErr := adapter.ExecuteOperation(ctx, RuntimeOperationRequest{
		Kind: gitcommon.StepKindWrite, WorkspaceDeliverableDirectory: dirtyRepo,
		Operation: gitcommon.OperationCommit, Message: "must reject dirty tree",
	})
	if dirtyErr == nil || dirtyRes.Status != "rejected" || dirtyRes.ErrorCode != gitcommon.ErrorWorkspaceNotClean {
		t.Fatalf("dirty unstaged commit = (%+v, %v), want rejected/%s", dirtyRes, dirtyErr, gitcommon.ErrorWorkspaceNotClean)
	}

	// 2. Unborn HEAD with clean working tree and zero staged files remains fail-closed no_op.
	unbornRepo := t.TempDir()
	runGitForTest(t, unbornRepo, "init", "-q")
	runGitForTest(t, unbornRepo, "config", "user.email", "workorch@example.test")
	runGitForTest(t, unbornRepo, "config", "user.name", "WorkOrch Test")
	unbornRes, unbornErr := adapter.ExecuteOperation(ctx, RuntimeOperationRequest{
		Kind: gitcommon.StepKindWrite, WorkspaceDeliverableDirectory: unbornRepo,
		Operation: gitcommon.OperationCommit, Message: "empty unborn",
	})
	if unbornErr != nil || unbornRes.Status != "completed" || !unbornRes.ZeroWork || unbornRes.ExistingSnapshot || unbornRes.ErrorCode != gitcommon.ErrorNoStagedChanges {
		t.Fatalf("unborn clean commit = (%+v, %v), want completed ZeroWork/no_staged_changes", unbornRes, unbornErr)
	}

	// 3. Clean initialized repo with valid HEAD (including a >64KiB tracked blob) returns ExistingSnapshot=true with zero new commit.
	cleanRepo := newTestRepo(t)
	largeFile := strings.Repeat("// generated fixture line above 64KiB\n", 2600) // ~98.8 KiB > 64 KiB
	writeFile(t, filepath.Join(cleanRepo, "input_large_test.go"), largeFile)
	runGitForTest(t, cleanRepo, "add", "input_large_test.go")
	runGitForTest(t, cleanRepo, "commit", "-m", "seed tracked file above 64KiB")
	headBefore := gitOutputForTest(t, cleanRepo, "rev-parse", "HEAD")
	countBefore := gitOutputForTest(t, cleanRepo, "rev-list", "--count", "HEAD")
	existingRes, existingErr := adapter.ExecuteOperation(ctx, RuntimeOperationRequest{
		Kind: gitcommon.StepKindWrite, WorkspaceDeliverableDirectory: cleanRepo,
		Operation: gitcommon.OperationCommit, Message: "verify clean head snapshot",
	})
	if existingErr != nil || existingRes.Status != "completed" || existingRes.ZeroWork || !existingRes.ExistingSnapshot ||
		existingRes.BeforeHash != headBefore || existingRes.AfterHash != headBefore || existingRes.CommitHash != headBefore {
		t.Fatalf("existing clean snapshot = (%+v, %v), want ExistingSnapshot=true head=%s", existingRes, existingErr, headBefore)
	}
	if headAfter := gitOutputForTest(t, cleanRepo, "rev-parse", "HEAD"); headAfter != headBefore {
		t.Fatalf("HEAD moved from %s to %s on clean snapshot attestation", headBefore, headAfter)
	}
	if countAfter := gitOutputForTest(t, cleanRepo, "rev-list", "--count", "HEAD"); countAfter != countBefore {
		t.Fatalf("commit count moved from %s to %s on clean snapshot attestation", countBefore, countAfter)
	}

	// 4. Adapter/owner call WITH WorkspaceInternalDirectory archives git/commit-object-snapshot/v1,
	//    sets git-snapshot:existing-clean-head tag, and satisfies RuntimeReceiptIsVerifiedExistingOwnerSnapshot.
	//    QueryRuntimeCommitSnapshot accepts the existing snapshot receipt and verifies WorkspaceClean=true.
	internalDir := t.TempDir()
	wsID := "ws-existing-snap"
	runID := "run-existing-snap"
	dispatchID := "dispatch-existing-snap"
	opName, msg := gitcommon.OperationCommit, "verify clean head snapshot"
	op := runtimecontract.RuntimeOperation{
		ID: "op-existing-snap", Kind: runtimecontract.StepKindGitWrite,
		TargetRefs: []string{gitWorkspaceRepositorySelector},
		Parameters: []runtimecontract.OperationParameter{
			{Name: "operation", String: &opName},
			{Name: "message", String: &msg},
		},
	}.Normalized()
	sealedOp, err := gitevents.SealRuntimeOperation(op)
	if err != nil {
		t.Fatal(err)
	}
	execCtx := runtimecontract.RuntimeOperationExecutionContext{
		WorkspaceID: "ws-existing-snap", RunID: "run-existing-snap", DispatchID: dispatchID,
		OperationID: op.ID, TargetRefs: op.TargetRefs, EvidenceKind: runtimecontract.EvidenceKindStateChange,
		Transaction: runtimecontract.AuthorityTransaction{
			DefinitionRevision: "def-1", AuthoritySnapshotID: "auth-1", RequiredOutputHash: "req-out-1",
		},
		Execution: gitTestExecutionEnvelope(op, runtimecontract.RuntimeOperationExecutionEnvelope{
			ExecutionKey:        runtimecontract.StableRuntimeOperationExecutionKey("ws-existing-snap", "run-existing-snap", dispatchID, op.ID),
			Fence:               1,
			ExpectedEffectScope: runtimecontract.RuntimeEffectWorkspaceDurable,
		}),
		WorkspaceDeliverableDirectory: cleanRepo,
		WorkspaceInternalDirectory:    internalDir,
	}
	ownerEvidence, evErr := adapter.commitOwnerEvidence(ctx, execCtx, existingRes)
	if evErr != nil {
		t.Fatalf("commitOwnerEvidence(existing snapshot): %v", evErr)
	}
	if ownerEvidence.OwnerSnapshot == nil || ownerEvidence.OwnerSnapshot.SnapshotID != headBefore ||
		ownerEvidence.ContentAddress == nil || ownerEvidence.OwnerRevisionSet == nil {
		t.Fatalf("missing archive/identity on existing snapshot evidence: %+v", ownerEvidence)
	}
	hasTag := false
	for _, tag := range ownerEvidence.EvidenceTags {
		if tag == "git-snapshot:existing-clean-head" {
			hasTag = true
		}
	}
	if !hasTag {
		t.Fatalf("expected git-snapshot:existing-clean-head tag, got %+v", ownerEvidence.EvidenceTags)
	}
	_ = wsID
	_ = runID
	// Fail-closed: WITHOUT WorkspaceInternalDirectory, commitOwnerEvidence omits OwnerSnapshot/ContentAddress,
	// so handleGitOperation must downgrade to no_op (none).
	noInternalCtx := execCtx
	noInternalCtx.WorkspaceInternalDirectory = ""
	noInternalEvidence, noInternalErr := adapter.commitOwnerEvidence(ctx, noInternalCtx, existingRes)
	if noInternalErr != nil {
		t.Fatalf("commitOwnerEvidence(no internal dir): %v", noInternalErr)
	}
	if noInternalEvidence.OwnerSnapshot != nil || noInternalEvidence.ContentAddress != nil {
		t.Fatalf("expected no archive claim without WorkspaceInternalDirectory, got %+v", noInternalEvidence)
	}
	_ = sealedOp
	// Verify observeOriginalCommitSnapshot accepts the archived clean snapshot record with WorkspaceClean=true.
	receipt := runtimecontract.RuntimeOperationReceipt{
		ExecutionKey: execCtx.Execution.ExecutionKey, Fence: execCtx.Execution.Fence, OperationID: op.ID,
		Outcome: runtimecontract.RuntimeOperationOutcomeAccepted, ObservedEffectScope: runtimecontract.RuntimeEffectWorkspaceDurable,
		Changed: false, BeforeHash: headBefore, AfterHash: headBefore, TargetRefs: op.TargetRefs, Evidence: ownerEvidence,
	}.Normalized()
	if err := receipt.Validate(); err != nil {
		t.Fatalf("existing snapshot receipt.Validate: %v", err)
	}
	if !runtimecontract.RuntimeReceiptIsVerifiedExistingOwnerSnapshot(receipt) {
		t.Fatal("expected RuntimeReceiptIsVerifiedExistingOwnerSnapshot == true")
	}
	queryCtx := execCtx
	queryCtx.WorkspaceDeliverableDirectory = ""
	queryCtx.WorkspaceInternalDirectory = ""
	queryCmd := gitevents.QueryRuntimeCommitSnapshotCommand{
		RuntimeOperationExecutionContext: queryCtx,
		SealedOperation:                  sealedOp,
		ProtocolRef:                      gitevents.RuntimeCommitSnapshotQueryProtocol,
		RequestID:                        "req-existing-snap-query",
		IssuedAtStateRevision:            1,
		SourceReceiptHash:                runtimecontract.StableRuntimeOperationReceiptHash(receipt),
		SnapshotAddress:                  *ownerEvidence.ContentAddress,
		OriginalDependencies:             *ownerEvidence.OwnerRevisionSet,
	}
	obs, obsErr := adapter.observeOriginalCommitSnapshot(ctx, queryCmd, internalDir, cleanRepo)
	if obsErr != nil || obs.CurrentDependencies == nil || obs.ObservedHead != headBefore || obs.SnapshotHead != headBefore {
		t.Fatalf("observeOriginalCommitSnapshot(existing clean snapshot) = (%+v, %v)", obs, obsErr)
	}
}
