package orchestrator

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"

	cd "github.com/muidea/magicCommon/def"
	magicevent "github.com/muidea/magicCommon/event"
	filemodule "github.com/muidea/workorch/internal/modules/blocks/file"
	filebiz "github.com/muidea/workorch/internal/modules/blocks/file/biz"
	llmevents "github.com/muidea/workorch/internal/modules/blocks/llm/pkg/events"
	resultmodule "github.com/muidea/workorch/internal/modules/blocks/result"
	resultbiz "github.com/muidea/workorch/internal/modules/blocks/result/biz"
	runmodule "github.com/muidea/workorch/internal/modules/blocks/run"
	runmodel "github.com/muidea/workorch/internal/modules/blocks/run/pkg/models"
	runtime "github.com/muidea/workorch/internal/modules/kernel/orchestrator/biz/runtime"
	orchestratorevents "github.com/muidea/workorch/internal/modules/kernel/orchestrator/pkg/events"
	workspacemodule "github.com/muidea/workorch/internal/modules/kernel/workspace"
	"github.com/muidea/workorch/internal/pkg/common"
	filerepository "github.com/muidea/workorch/internal/pkg/repository/file"
	memory "github.com/muidea/workorch/internal/pkg/repository/memory"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

func TestEvaluateRuntimePredecessorCarryoverRealFileAndShellOwnersZeroLLM(t *testing.T) {
	ctx := context.Background()
	hub := magicevent.NewHub(32)
	t.Cleanup(func() { hub.Terminate(ctx) })

	root := t.TempDir()
	deliverable := filepath.Join(root, "workspace")
	internalDir := filepath.Join(root, "internal")
	for _, dir := range []string{deliverable, internalDir} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	const (
		wsID        = common.WorkspaceID("ws-carryover-hub")
		predRunID   = common.RunID("run-origin-1")
		defRevision = "def-carryover-hub"
	)

	bootstrap := validationInputAdditionMainlineBootstrap()
	bootstrap.Definition.Revision = defRevision
	bootstrap = runtimeTestBootstrapWithBindings(bootstrap)

	runtimeTestPrepareNativeValidationThroughOwners(t, bootstrap, deliverable, func(preparation runtimecontract.RuntimeValidationProofPreparation) string {
		var source strings.Builder
		source.WriteString("package workorch_validation\nimport (\"testing\"; subject \"example.com/workorch-runtime-native-fixture\")\n")
		for _, check := range preparation.CheckAttestations {
			fmt.Fprintf(&source, "func %s(t *testing.T) { if subject.DeliveredValue() != 4 { t.Fatal(\"expected DeliveredValue() == 4\") } }\n", check.NativeCheckRef)
		}
		return source.String()
	})
	if err := os.WriteFile(filepath.Join(deliverable, "subject.go"), []byte("package fixture\nfunc DeliveredValue() int { return 2 }\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	runs := filerepository.NewRunRepository(filepath.Join(root, "runs.json"))
	workspaces := filerepository.NewWorkspaceRepository(filepath.Join(root, "workspaces.json"))
	results := filerepository.NewResultRepository(filepath.Join(root, "results.json"))

	if err := runs.Create(ctx, &runmodel.Run{
		ID: predRunID, WorkspaceID: wsID,
		GoalID: bootstrap.Definition.GoalID, DoDID: bootstrap.Definition.DoDID,
		DefinitionRevision: bootstrap.Definition.Revision, StartupInputHash: bootstrap.Definition.StartupInputHash,
		RuntimeBootstrap: &bootstrap, ReconciliationScope: runtimecontract.RuntimeCWIReconciliationScopeCurrentRun,
		State: common.RunStateActive,
	}); err != nil {
		t.Fatal(err)
	}
	if err := workspaces.Create(ctx, runtimeWorkspaceForPersistedRunTest(t, ctx, runs, wsID, predRunID, deliverable, internalDir)); err != nil {
		t.Fatal(err)
	}

	runOwner := runmodule.New()
	if err := runOwner.Configure(runOwnerTestDependencies(runs, hub)); err != nil {
		t.Fatal(err)
	}
	if err := runOwner.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = runOwner.Stop(ctx) })

	workspaceOwner := workspacemodule.New()
	if err := workspaceOwner.Configure(workspaceOwnerTestDependencies(hub, workspaces, workspaces, memory.NewGoalRepository(), memory.NewDoDRepository(), memory.NewWorkspaceTemplateRepository())); err != nil {
		t.Fatal(err)
	}
	if err := workspaceOwner.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = workspaceOwner.Stop(ctx) })

	fileOwner := filemodule.New()
	if err := fileOwner.Configure(filebiz.Dependencies{EventHub: hub}); err != nil {
		t.Fatal(err)
	}
	if err := fileOwner.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = fileOwner.Stop(ctx) })

	startRuntimeReceiptTestOwner(t, hub)
	startRuntimeManagedValidationTestOwner(t, hub)
	startRuntimeProviderCeilingTestOwner(t, hub)

	resultOwner := resultmodule.New()
	if err := resultOwner.Configure(resultbiz.Dependencies{OwnerRepositories: testResultOwnerRepositories(results, memory.NewArtifactRepository()), EventHub: hub}); err != nil {
		t.Fatal(err)
	}
	if err := resultOwner.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = resultOwner.Stop(ctx) })

	// Drive predRunID to completion with a scripted LLM, then remove that script so
	// subsequent restarted Runs prove zero LLM calls and zero subprocess execution.
	seedLLM := magicevent.NewSimpleObserver(runtimecontract.RuntimeModuleLLM, hub)
	if err := seedLLM.Subscribe(llmevents.TopicRequestRuntimeCandidate, func(event magicevent.Event, result magicevent.Result) {
		command := event.Data().(llmevents.RequestRuntimeCandidateCommand)
		if command.DocumentKind == runtimecontract.RuntimeProviderDocumentSemanticPlan {
			resp, err := validationInputAdditionMainlineSemanticResult(command)
			if err != nil {
				t.Error(err)
				return
			}
			result.Set(resp, nil)
			return
		}
		id := command.Decision.Focus.CoverageWorkItemIDs[0]
		var candidate runtimecontract.RuntimeCandidate
		switch command.Decision.State {
		case runtimecontract.ConvergenceStateNeedStateChange:
			oldText, newText := "return 2", "return 4"
			candidate = runtimecontract.RuntimeCandidate{
				StateChange: &runtimecontract.StateChangeCandidate{
					Operations: []runtimecontract.StateChangingOperation{{
						Operation: runtimecontract.RuntimeOperation{
							ID: "edit-subject", Kind: runtimecontract.StepKindFileEdit, TargetRefs: []string{"subject.go"},
							CoverageWorkItemIDs: []common.CoverageWorkItemID{id},
							Parameters: []runtimecontract.OperationParameter{
								{Name: "oldText", String: &oldText},
								{Name: "newText", String: &newText},
							},
						},
					}},
				},
			}
		case runtimecontract.ConvergenceStateNeedValidation:
			candidate = runtimeManagedShellValidationCandidate("validate-cwi-2", id, "subject.go", "behavior-validation")
		case runtimecontract.ConvergenceStateNeedAssessment:
			candidate = runtimeSatisfiedAssessmentCandidate(command, "verified predecessor outcome")
		default:
			t.Errorf("unexpected predecessor state %s", command.Decision.State)
			return
		}
		payload := runtimeCandidateDocumentForTest(t, command.CandidateManifest, candidate)
		result.Set(runtimeProviderResultWithAuditForTest(command, llmevents.RequestRuntimeCandidateResult{
			Transaction: command.Transaction, DocumentKind: command.DocumentKind, RequestIdentity: command.RequestIdentity,
			ExpectedDocumentHash: runtimeExpectedDocumentHash(command.ExpectedDocument),
			DocumentOutcome:      runtimeCompleteDocumentOutcome(command.ExpectedDocument, payload),
		}), nil)
	}); err != nil {
		t.Fatal(err)
	}

	biz := newRuntimeDriveTestModule(t, hub)
	driveRes, driveErr := biz.driveRuntime(ctx, orchestratorevents.DriveRuntimeCommand{WorkspaceID: wsID, RunID: predRunID})
	if driveErr != nil || driveRes.State != runtimecontract.ConvergenceStateComplete {
		t.Fatalf("predecessor driveRuntime = state=%s err=%v", driveRes.State, driveErr)
	}
	predLoaded, err := biz.loadRuntime(ctx, wsID, predRunID)
	if err != nil {
		t.Fatal(err)
	}
	if err := biz.deliverRuntimeTerminal(ctx, predLoaded); err != nil {
		t.Fatalf("predecessor deliverRuntimeTerminal: %v", err)
	}
	persistedPred, err := runs.GetByWorkspaceID(ctx, wsID, predRunID)
	if err != nil {
		t.Fatal(err)
	}
	seedLLM.Unsubscribe(llmevents.TopicRequestRuntimeCandidate)

	// Guard against any LLM invocation or shell subprocess execution during carryover.
	var llmCalls atomic.Int64
	zeroLLMObs := magicevent.NewSimpleObserver(runtimecontract.RuntimeModuleLLM, hub)
	zeroLLMObs.Subscribe(llmevents.TopicRequestRuntimeCandidate, func(_ magicevent.Event, _ magicevent.Result) {
		llmCalls.Add(1)
	})
	t.Cleanup(func() { zeroLLMObs.Unsubscribe(llmevents.TopicRequestRuntimeCandidate) })

	goMarker := filepath.Join(t.TempDir(), "carryover-ran-go")
	fakeGo := filepath.Join(filepath.Dir(goMarker), "go")
	if err := os.WriteFile(fakeGo, []byte("#!/bin/sh\nprintf ran > '"+goMarker+"'\nexit 99\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", filepath.Dir(fakeGo)+string(os.PathListSeparator)+os.Getenv("PATH"))

	subjectAfterPred, err := os.ReadFile(filepath.Join(deliverable, "subject.go"))
	if err != nil {
		t.Fatal(err)
	}

	// 1. Positive verification: both cwi-1 (File SHA-256) and cwi-2 (Shell receipt) carry over
	// cleanly with 0 LLM calls, 0 shell subprocess executions, and 0 file mutations.
	succRunID := common.RunID("run-restart-2")
	succBoot := bootstrap.Clone()
	if err := runs.Create(ctx, &runmodel.Run{
		ID: succRunID, WorkspaceID: wsID,
		GoalID: bootstrap.Definition.GoalID, DoDID: bootstrap.Definition.DoDID,
		DefinitionRevision: bootstrap.Definition.Revision, StartupInputHash: bootstrap.Definition.StartupInputHash,
		Lineage:             runmodel.RunLineage{PredecessorRunID: predRunID, PredecessorResultID: persistedPred.TerminalResultID},
		RuntimeBootstrap:    &succBoot,
		ReconciliationScope: runtimecontract.RuntimeCWIReconciliationScopeWorkspaceFull,
		State:               common.RunStateActive,
	}); err != nil {
		t.Fatal(err)
	}
	currWS, err := workspaces.Get(ctx, wsID)
	if err != nil {
		t.Fatal(err)
	}
	freshWS := runtimeWorkspaceForPersistedRunTest(t, ctx, runs, wsID, succRunID, deliverable, internalDir)
	freshWS.Revision = currWS.Revision
	if err := workspaces.CompareAndSwap(ctx, freshWS, currWS.Revision); err != nil {
		t.Fatal(err)
	}
	succRunModel, err := runs.GetByWorkspaceID(ctx, wsID, succRunID)
	if err != nil {
		t.Fatal(err)
	}
	succDriveRes, succDriveErr := biz.driveRuntime(ctx, orchestratorevents.DriveRuntimeCommand{WorkspaceID: wsID, RunID: succRunID})
	if succDriveErr != nil || succDriveRes.State != runtimecontract.ConvergenceStateComplete {
		t.Fatalf("successor driveRuntime = state=%s err=%v", succDriveRes.State, succDriveErr)
	}
	updated, err := biz.loadRuntime(ctx, wsID, succRunID)
	if err != nil {
		t.Fatal(err)
	}
	_ = succRunModel
	if updated.PredecessorCarryover == nil || updated.PredecessorCarryover.Phase != runtimecontract.RuntimePredecessorCarryoverPhaseCompleted {
		t.Fatalf("carryover ledger not completed: %+v", updated.PredecessorCarryover)
	}
	wantAdmitted := []common.CoverageWorkItemID{"cwi-1", "cwi-2"}
	if !reflect.DeepEqual(updated.PredecessorCarryover.AdmittedCoverageWorkItemIDs, wantAdmitted) {
		t.Fatalf("admitted = %v, want %v (skipped=%+v)", updated.PredecessorCarryover.AdmittedCoverageWorkItemIDs, wantAdmitted, updated.PredecessorCarryover.SkippedItems)
	}
	if err := biz.deliverRuntimeTerminal(ctx, updated); err != nil {
		t.Fatalf("carried-over successor deliverRuntimeTerminal: %v", err)
	}
	if llmCalls.Load() != 0 {
		t.Fatalf("carryover triggered %d LLM calls, want 0", llmCalls.Load())
	}
	if _, statErr := os.Stat(goMarker); !os.IsNotExist(statErr) {
		t.Fatalf("carryover unexpectedly executed go subprocess: %v", statErr)
	}
	diskAfter, _ := os.ReadFile(filepath.Join(deliverable, "subject.go"))
	if string(diskAfter) != string(subjectAfterPred) {
		t.Fatal("carryover modified workspace deliverable file")
	}

	// 2. 1-byte on-disk drift on subject.go blocks cwi-1 and dependent cwi-2 back to open.
	drifted := append([]byte(nil), subjectAfterPred...)
	drifted[len(drifted)-2] = '3'
	if err := os.WriteFile(filepath.Join(deliverable, "subject.go"), drifted, 0o644); err != nil {
		t.Fatal(err)
	}
	driftRunID := common.RunID("run-restart-drift-3")
	driftBoot := bootstrap.Clone()
	if err := runs.Create(ctx, &runmodel.Run{
		ID: driftRunID, WorkspaceID: wsID,
		GoalID: bootstrap.Definition.GoalID, DoDID: bootstrap.Definition.DoDID,
		DefinitionRevision: bootstrap.Definition.Revision, StartupInputHash: bootstrap.Definition.StartupInputHash,
		Lineage:             runmodel.RunLineage{PredecessorRunID: predRunID, PredecessorResultID: persistedPred.TerminalResultID},
		RuntimeBootstrap:    &driftBoot,
		ReconciliationScope: runtimecontract.RuntimeCWIReconciliationScopeWorkspaceFull,
		State:               common.RunStateActive,
	}); err != nil {
		t.Fatal(err)
	}
	driftRunModel, err := runs.GetByWorkspaceID(ctx, wsID, driftRunID)
	if err != nil {
		t.Fatal(err)
	}
	driftInit, err := biz.initializeRuntimeFromRun(ctx, driftRunModel)
	if err != nil {
		t.Fatal(err)
	}
	driftUpdated, driftChanged, driftErr := biz.evaluateRuntimePredecessorCarryover(ctx, driftRunModel, driftInit)
	if driftErr != nil || !driftChanged {
		t.Fatalf("drift carryover failed: changed=%v err=%v", driftChanged, driftErr)
	}
	if len(driftUpdated.PredecessorCarryover.AdmittedCoverageWorkItemIDs) != 0 {
		t.Fatalf("expected 1-byte drift to block cwi-1 and cwi-2 carryover, got %v", driftUpdated.PredecessorCarryover.AdmittedCoverageWorkItemIDs)
	}
	if len(driftUpdated.PredecessorCarryover.SkippedItems) == 0 {
		t.Fatal("expected SkippedItems diagnostic on disk drift")
	}

	// 3. Missing predecessor Run gracefully commits Phase=completed with 0 admitted CWIs.
	const missingWsID = common.WorkspaceID("ws-carryover-missing")
	missingRunID := common.RunID("run-restart-missing-4")
	missingBoot := bootstrap.Clone()
	if err := runs.Create(ctx, &runmodel.Run{
		ID: missingRunID, WorkspaceID: missingWsID,
		GoalID: bootstrap.Definition.GoalID, DoDID: bootstrap.Definition.DoDID,
		DefinitionRevision: missingBoot.Definition.Revision, StartupInputHash: missingBoot.Definition.StartupInputHash,
		Lineage:             runmodel.RunLineage{PredecessorRunID: "run-nonexistent"},
		RuntimeBootstrap:    &missingBoot,
		ReconciliationScope: runtimecontract.RuntimeCWIReconciliationScopeWorkspaceFull,
		State:               common.RunStateActive,
	}); err != nil {
		t.Fatal(err)
	}
	if err := workspaces.Create(ctx, runtimeWorkspaceForPersistedRunTest(t, ctx, runs, missingWsID, missingRunID, deliverable, internalDir)); err != nil {
		t.Fatal(err)
	}
	missingRunModel, err := runs.GetByWorkspaceID(ctx, missingWsID, missingRunID)
	if err != nil {
		t.Fatal(err)
	}
	missingInit, err := biz.initializeRuntimeFromRun(ctx, missingRunModel)
	if err != nil {
		t.Fatal(err)
	}
	missingUpdated, missingChanged, missingErr := biz.evaluateRuntimePredecessorCarryover(ctx, missingRunModel, missingInit)
	if missingErr != nil || !missingChanged {
		t.Fatalf("missing predecessor carryover failed: changed=%v err=%v", missingChanged, missingErr)
	}
	if missingUpdated.PredecessorCarryover == nil ||
		missingUpdated.PredecessorCarryover.Phase != runtimecontract.RuntimePredecessorCarryoverPhaseCompleted ||
		len(missingUpdated.PredecessorCarryover.AdmittedCoverageWorkItemIDs) != 0 {
		t.Fatalf("unexpected missing predecessor ledger: %+v", missingUpdated.PredecessorCarryover)
	}
}

type carryoverIntegrationHarness struct {
	hub         magicevent.Hub
	biz         *Biz
	runs        *filerepository.RunRepository
	workspaces  *filerepository.WorkspaceRepository
	results     *filerepository.ResultRepository
	deliverable string
	internalDir string
}

func newCarryoverIntegrationHarness(t *testing.T, wsID common.WorkspaceID, predRunID common.RunID, bootstrap runtimecontract.RuntimeBootstrap) carryoverIntegrationHarness {
	t.Helper()
	ctx := context.Background()
	hub := magicevent.NewHub(32)
	t.Cleanup(func() { hub.Terminate(ctx) })

	root := t.TempDir()
	deliverable := filepath.Join(root, "workspace")
	internalDir := filepath.Join(root, "internal")
	for _, dir := range []string{deliverable, internalDir} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	runtimeTestPrepareNativeValidationThroughOwners(t, bootstrap, deliverable, func(preparation runtimecontract.RuntimeValidationProofPreparation) string {
		var source strings.Builder
		source.WriteString("package workorch_validation\nimport (\"testing\"; subject \"example.com/workorch-runtime-native-fixture\")\n")
		for _, check := range preparation.CheckAttestations {
			fmt.Fprintf(&source, "func %s(t *testing.T) { if subject.DeliveredValue() != 4 { t.Fatal(\"expected DeliveredValue() == 4\") } }\n", check.NativeCheckRef)
		}
		return source.String()
	})
	if err := os.WriteFile(filepath.Join(deliverable, "subject.go"), []byte("package fixture\nfunc DeliveredValue() int { return 2 }\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	runs := filerepository.NewRunRepository(filepath.Join(root, "runs.json"))
	workspaces := filerepository.NewWorkspaceRepository(filepath.Join(root, "workspaces.json"))
	results := filerepository.NewResultRepository(filepath.Join(root, "results.json"))

	bootCopy := bootstrap.Clone()
	if err := runs.Create(ctx, &runmodel.Run{
		ID: predRunID, WorkspaceID: wsID,
		GoalID: bootstrap.Definition.GoalID, DoDID: bootstrap.Definition.DoDID,
		DefinitionRevision: bootstrap.Definition.Revision, StartupInputHash: bootstrap.Definition.StartupInputHash,
		RuntimeBootstrap: &bootCopy, ReconciliationScope: runtimecontract.RuntimeCWIReconciliationScopeCurrentRun,
		State: common.RunStateActive,
	}); err != nil {
		t.Fatal(err)
	}
	if err := workspaces.Create(ctx, runtimeWorkspaceForPersistedRunTest(t, ctx, runs, wsID, predRunID, deliverable, internalDir)); err != nil {
		t.Fatal(err)
	}

	runOwner := runmodule.New()
	if err := runOwner.Configure(runOwnerTestDependencies(runs, hub)); err != nil {
		t.Fatal(err)
	}
	if err := runOwner.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = runOwner.Stop(ctx) })

	workspaceOwner := workspacemodule.New()
	if err := workspaceOwner.Configure(workspaceOwnerTestDependencies(hub, workspaces, workspaces, memory.NewGoalRepository(), memory.NewDoDRepository(), memory.NewWorkspaceTemplateRepository())); err != nil {
		t.Fatal(err)
	}
	if err := workspaceOwner.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = workspaceOwner.Stop(ctx) })

	fileOwner := filemodule.New()
	if err := fileOwner.Configure(filebiz.Dependencies{EventHub: hub}); err != nil {
		t.Fatal(err)
	}
	if err := fileOwner.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = fileOwner.Stop(ctx) })

	startRuntimeReceiptTestOwner(t, hub)
	startRuntimeManagedValidationTestOwner(t, hub)
	startRuntimeProviderCeilingTestOwner(t, hub)

	resultOwner := resultmodule.New()
	if err := resultOwner.Configure(resultbiz.Dependencies{OwnerRepositories: testResultOwnerRepositories(results, memory.NewArtifactRepository()), EventHub: hub}); err != nil {
		t.Fatal(err)
	}
	if err := resultOwner.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = resultOwner.Stop(ctx) })

	biz := newRuntimeDriveTestModule(t, hub)
	return carryoverIntegrationHarness{
		hub:         hub,
		biz:         biz,
		runs:        runs,
		workspaces:  workspaces,
		results:     results,
		deliverable: deliverable,
		internalDir: internalDir,
	}
}

func (h carryoverIntegrationHarness) createSuccessorRun(t *testing.T, ctx context.Context, wsID common.WorkspaceID, predRunID, succRunID common.RunID, predResultID common.ResultID, boot runtimecontract.RuntimeBootstrap) {
	t.Helper()
	bootCopy := boot.Clone()
	if err := h.runs.Create(ctx, &runmodel.Run{
		ID: succRunID, WorkspaceID: wsID,
		GoalID: bootCopy.Definition.GoalID, DoDID: bootCopy.Definition.DoDID,
		DefinitionRevision: bootCopy.Definition.Revision, StartupInputHash: bootCopy.Definition.StartupInputHash,
		Lineage:             runmodel.RunLineage{PredecessorRunID: predRunID, PredecessorResultID: predResultID},
		RuntimeBootstrap:    &bootCopy,
		ReconciliationScope: runtimecontract.RuntimeCWIReconciliationScopeWorkspaceFull,
		State:               common.RunStateActive,
	}); err != nil {
		t.Fatal(err)
	}
	currWS, err := h.workspaces.Get(ctx, wsID)
	if err != nil {
		t.Fatal(err)
	}
	freshWS := runtimeWorkspaceForPersistedRunTest(t, ctx, h.runs, wsID, succRunID, h.deliverable, h.internalDir)
	freshWS.Revision = currWS.Revision
	if err := h.workspaces.CompareAndSwap(ctx, freshWS, currWS.Revision); err != nil {
		t.Fatal(err)
	}
}

func scriptedCarryoverCandidateResponse(t *testing.T, command llmevents.RequestRuntimeCandidateCommand) llmevents.RequestRuntimeCandidateResult {
	t.Helper()
	id := command.Decision.Focus.CoverageWorkItemIDs[0]
	var candidate runtimecontract.RuntimeCandidate
	switch command.Decision.State {
	case runtimecontract.ConvergenceStateNeedStateChange:
		oldText, newText := "return 2", "return 4"
		candidate = runtimecontract.RuntimeCandidate{
			StateChange: &runtimecontract.StateChangeCandidate{
				Operations: []runtimecontract.StateChangingOperation{{
					Operation: runtimecontract.RuntimeOperation{
						ID: "edit-subject", Kind: runtimecontract.StepKindFileEdit, TargetRefs: []string{"subject.go"},
						CoverageWorkItemIDs: []common.CoverageWorkItemID{id},
						Parameters: []runtimecontract.OperationParameter{
							{Name: "oldText", String: &oldText},
							{Name: "newText", String: &newText},
						},
					},
				}},
			},
		}
	case runtimecontract.ConvergenceStateNeedValidation:
		candidate = runtimeManagedShellValidationCandidate("validate-cwi-2", id, "subject.go", "behavior-validation")
	case runtimecontract.ConvergenceStateNeedAssessment:
		candidate = runtimeSatisfiedAssessmentCandidate(command, "verified outcome")
	default:
		t.Fatalf("unexpected candidate state %s", command.Decision.State)
	}
	payload := runtimeCandidateDocumentForTest(t, command.CandidateManifest, candidate)
	return runtimeProviderResultWithAuditForTest(command, llmevents.RequestRuntimeCandidateResult{
		Transaction: command.Transaction, DocumentKind: command.DocumentKind, RequestIdentity: command.RequestIdentity,
		ExpectedDocumentHash: runtimeExpectedDocumentHash(command.ExpectedDocument),
		DocumentOutcome:      runtimeCompleteDocumentOutcome(command.ExpectedDocument, payload),
	})
}

func TestEvaluateRuntimePredecessorCarryoverSourceObligationsCloseout(t *testing.T) {
	ctx := context.Background()
	const (
		wsID      = common.WorkspaceID("ws-carryover-src-ob")
		predRunID = common.RunID("run-origin-src-ob-1")
		succRunID = common.RunID("run-restart-src-ob-2")
	)
	bootstrap := validationInputAdditionMainlineBootstrap()
	bootstrap.Definition.Revision = "def-carryover-src-ob"
	bootstrap = withSharedSourceObligationBootstrap(t, bootstrap)
	h := newCarryoverIntegrationHarness(t, wsID, predRunID, bootstrap)

	seedLLM := magicevent.NewSimpleObserver(runtimecontract.RuntimeModuleLLM, h.hub)
	if err := seedLLM.Subscribe(llmevents.TopicRequestRuntimeCandidate, func(event magicevent.Event, result magicevent.Result) {
		command := event.Data().(llmevents.RequestRuntimeCandidateCommand)
		if command.DocumentKind == runtimecontract.RuntimeProviderDocumentSemanticPlan {
			resp, err := validationInputAdditionMainlineSemanticResult(command)
			if err != nil {
				t.Error(err)
				return
			}
			result.Set(resp, nil)
			return
		}
		result.Set(scriptedCarryoverCandidateResponse(t, command), nil)
	}); err != nil {
		t.Fatal(err)
	}

	predRes, err := h.biz.driveRuntime(ctx, orchestratorevents.DriveRuntimeCommand{WorkspaceID: wsID, RunID: predRunID})
	if err != nil || predRes.State != runtimecontract.ConvergenceStateComplete {
		t.Fatalf("predecessor driveRuntime = state=%s err=%v", predRes.State, err)
	}
	predLoaded, err := h.biz.loadRuntime(ctx, wsID, predRunID)
	if err != nil {
		t.Fatal(err)
	}
	if err := h.biz.deliverRuntimeTerminal(ctx, predLoaded); err != nil {
		t.Fatalf("predecessor deliverRuntimeTerminal: %v", err)
	}
	persistedPred, err := h.runs.GetByWorkspaceID(ctx, wsID, predRunID)
	if err != nil {
		t.Fatal(err)
	}
	seedLLM.Unsubscribe(llmevents.TopicRequestRuntimeCandidate)

	var llmCalls atomic.Int64
	zeroLLM := magicevent.NewSimpleObserver(runtimecontract.RuntimeModuleLLM, h.hub)
	zeroLLM.Subscribe(llmevents.TopicRequestRuntimeCandidate, func(_ magicevent.Event, _ magicevent.Result) {
		llmCalls.Add(1)
	})
	t.Cleanup(func() { zeroLLM.Unsubscribe(llmevents.TopicRequestRuntimeCandidate) })

	goMarker := filepath.Join(t.TempDir(), "carryover-src-ob-go")
	fakeGo := filepath.Join(filepath.Dir(goMarker), "go")
	if err := os.WriteFile(fakeGo, []byte("#!/bin/sh\nprintf ran > '"+goMarker+"'\nexit 99\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", filepath.Dir(fakeGo)+string(os.PathListSeparator)+os.Getenv("PATH"))

	h.createSuccessorRun(t, ctx, wsID, predRunID, succRunID, persistedPred.TerminalResultID, bootstrap)
	succRes, err := h.biz.driveRuntime(ctx, orchestratorevents.DriveRuntimeCommand{WorkspaceID: wsID, RunID: succRunID})
	if err != nil || succRes.State != runtimecontract.ConvergenceStateComplete {
		t.Fatalf("successor driveRuntime = state=%s err=%v", succRes.State, err)
	}
	updated, err := h.biz.loadRuntime(ctx, wsID, succRunID)
	if err != nil {
		t.Fatal(err)
	}
	wantAdmitted := []common.CoverageWorkItemID{"cwi-1", "cwi-2"}
	if updated.PredecessorCarryover == nil || !reflect.DeepEqual(updated.PredecessorCarryover.AdmittedCoverageWorkItemIDs, wantAdmitted) {
		t.Fatalf("admitted = %+v, want %v", updated.PredecessorCarryover, wantAdmitted)
	}
	if err := h.biz.deliverRuntimeTerminal(ctx, updated); err != nil {
		t.Fatalf("deliverRuntimeTerminal with SourceObligationChecks failed: %v", err)
	}
	if llmCalls.Load() != 0 {
		t.Fatalf("carryover triggered %d LLM calls, want 0", llmCalls.Load())
	}
	if _, statErr := os.Stat(goMarker); !os.IsNotExist(statErr) {
		t.Fatalf("carryover unexpectedly executed go subprocess: %v", statErr)
	}
	results, err := h.results.ListByRun(ctx, succRunID)
	if err != nil || len(results) != 1 || results[0].RuntimeCloseout == nil {
		t.Fatalf("unexpected persisted result: %+v err=%v", results, err)
	}
	closeout := results[0].RuntimeCloseout
	if err := closeout.Validate(); err != nil {
		t.Fatalf("RuntimeCloseout.Validate failed: %v", err)
	}
	var checkedSourceObligations int
	for _, outcome := range closeout.RequirementOutcomes {
		for _, ob := range outcome.SourceObligations {
			checkedSourceObligations++
			if ob.CoverageState != runtimecontract.RuntimeRequirementCovered ||
				ob.AssessmentState != runtimecontract.RuntimeRequirementSatisfied ||
				len(ob.AcceptedEvidenceRefs) == 0 {
				t.Fatalf("carryover source obligation incomplete: %+v", ob)
			}
		}
	}
	if checkedSourceObligations != 2 {
		t.Fatalf("expected 2 verified SourceObligations on closeout, got %d", checkedSourceObligations)
	}
}

type cancelOnMatchRuntimeRepo struct {
	delegate runtime.RuntimeStateRepository
	match    func(runtime.RuntimeAggregate) bool
	cancel   context.CancelFunc
	fired    bool
}

func (r *cancelOnMatchRuntimeRepo) Load(ctx context.Context, workspaceID common.WorkspaceID, runID common.RunID) (runtime.RuntimeAggregate, error) {
	return r.delegate.Load(ctx, workspaceID, runID)
}

func (r *cancelOnMatchRuntimeRepo) Save(ctx context.Context, aggregate runtime.RuntimeAggregate, expectedRevision uint64) error {
	if err := r.delegate.Save(ctx, aggregate, expectedRevision); err != nil {
		return err
	}
	if !r.fired && r.match(aggregate) {
		r.fired = true
		r.cancel()
	}
	return nil
}

func (r *cancelOnMatchRuntimeRepo) SaveValidated(ctx context.Context, aggregate runtime.RuntimeAggregate, expectedRevision uint64) error {
	if delegate, ok := r.delegate.(interface {
		SaveValidated(context.Context, runtime.RuntimeAggregate, uint64) error
	}); ok {
		if err := delegate.SaveValidated(ctx, aggregate, expectedRevision); err != nil {
			return err
		}
	} else if err := r.delegate.Save(ctx, aggregate, expectedRevision); err != nil {
		return err
	}
	if !r.fired && r.match(aggregate) {
		r.fired = true
		r.cancel()
	}
	return nil
}

func TestEvaluateRuntimePredecessorCarryoverPartialThenSemanticPlanAndComplete(t *testing.T) {
	ctx := context.Background()
	const (
		wsID      = common.WorkspaceID("ws-carryover-partial")
		predRunID = common.RunID("run-origin-partial-1")
		succRunID = common.RunID("run-restart-partial-2")
	)
	bootstrap := validationInputAdditionMainlineBootstrap()
	bootstrap.Definition.Revision = "def-carryover-partial"
	bootstrap = runtimeTestBootstrapWithBindings(bootstrap)
	h := newCarryoverIntegrationHarness(t, wsID, predRunID, bootstrap)

	// Cancel predecessor run right after cwi-1 settles and while cwi-2 is still open.
	// Note: cwi-2's validation & assessment can compile zero-LLM, so interrupt at the
	// durable state boundary rather than waiting for an LLM call on cwi-2.
	predCtx, cancelPred := context.WithCancel(ctx)
	defer cancelPred()
	stopRepo := &cancelOnMatchRuntimeRepo{
		delegate: runtimeStateRepository{hub: h.hub},
		cancel:   cancelPred,
		match: func(a runtime.RuntimeAggregate) bool {
			return len(a.Facts.Coverage) >= 2 &&
				a.Facts.Coverage[0].State == runtimecontract.RuntimeCoverageItemStateSatisfied &&
				a.Facts.Coverage[1].State == runtimecontract.RuntimeCoverageItemStateOpen &&
				a.ActiveDispatch == nil
		},
	}
	if err := h.biz.ConfigureRuntimeRepository(stopRepo); err != nil {
		t.Fatal(err)
	}
	seedLLM := magicevent.NewSimpleObserver(runtimecontract.RuntimeModuleLLM, h.hub)
	if err := seedLLM.Subscribe(llmevents.TopicRequestRuntimeCandidate, func(event magicevent.Event, result magicevent.Result) {
		command := event.Data().(llmevents.RequestRuntimeCandidateCommand)
		if command.DocumentKind == runtimecontract.RuntimeProviderDocumentSemanticPlan {
			resp, err := validationInputAdditionMainlineSemanticResult(command)
			if err != nil {
				t.Error(err)
				return
			}
			result.Set(resp, nil)
			return
		}
		if len(command.Decision.Focus.CoverageWorkItemIDs) == 1 &&
			command.Decision.Focus.CoverageWorkItemIDs[0] == "cwi-2" {
			cancelPred()
			result.Set(nil, cd.NewError(cd.Unexpected, "predecessor interrupted before cwi-2 completion"))
			return
		}
		result.Set(scriptedCarryoverCandidateResponse(t, command), nil)
	}); err != nil {
		t.Fatal(err)
	}

	_, _ = h.biz.driveRuntime(predCtx, orchestratorevents.DriveRuntimeCommand{WorkspaceID: wsID, RunID: predRunID})
	seedLLM.Unsubscribe(llmevents.TopicRequestRuntimeCandidate)
	if err := h.biz.ConfigureRuntimeRepository(runtimeStateRepository{hub: h.hub}); err != nil {
		t.Fatal(err)
	}
	terminatedPred, err := runtimeTestControllerRequestTermination(
		h.biz.runtimeController, ctx, wsID, predRunID,
		runtimecontract.RuntimeTerminationCancelled, "blocks/run", "operator cancelled partial run",
	)
	if err != nil {
		t.Fatalf("terminate partial predecessor run: %v", err)
	}
	if err := h.biz.deliverRuntimeTerminal(ctx, terminatedPred); err != nil {
		t.Fatalf("deliver partial predecessor terminal: %v", err)
	}
	persistedPred, err := h.runs.GetByWorkspaceID(ctx, wsID, predRunID)
	if err != nil {
		t.Fatal(err)
	}
	predAgg, err := h.biz.loadRuntime(ctx, wsID, predRunID)
	if err != nil {
		t.Fatal(err)
	}
	if predAgg.Facts.Coverage[0].State != runtimecontract.RuntimeCoverageItemStateSatisfied ||
		predAgg.Facts.Coverage[1].State != runtimecontract.RuntimeCoverageItemStateOpen {
		t.Fatalf("unexpected predecessor partial state: cwi-1=%s cwi-2=%s", predAgg.Facts.Coverage[0].State, predAgg.Facts.Coverage[1].State)
	}

	var plannedCoverage [][]common.CoverageWorkItemID
	restartLLM := magicevent.NewSimpleObserver(runtimecontract.RuntimeModuleLLM, h.hub)
	if err := restartLLM.Subscribe(llmevents.TopicRequestRuntimeCandidate, func(event magicevent.Event, result magicevent.Result) {
		command := event.Data().(llmevents.RequestRuntimeCandidateCommand)
		if command.DocumentKind == runtimecontract.RuntimeProviderDocumentSemanticPlan {
			var ids []common.CoverageWorkItemID
			for _, item := range command.SemanticManifest.CoverageItems {
				ids = append(ids, item.ID)
			}
			plannedCoverage = append(plannedCoverage, ids)
			resp, err := validationInputAdditionMainlineSemanticResult(command)
			if err != nil {
				t.Error(err)
				return
			}
			result.Set(resp, nil)
			return
		}
		if len(command.Decision.Focus.CoverageWorkItemIDs) != 1 || command.Decision.Focus.CoverageWorkItemIDs[0] != "cwi-2" {
			t.Errorf("unexpected LLM execution call for non-cwi-2 focus: %+v", command.Decision.Focus.CoverageWorkItemIDs)
			result.Set(nil, cd.NewError(cd.Unexpected, "unexpected focus"))
			return
		}
		result.Set(scriptedCarryoverCandidateResponse(t, command), nil)
	}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { restartLLM.Unsubscribe(llmevents.TopicRequestRuntimeCandidate) })

	h.createSuccessorRun(t, ctx, wsID, predRunID, succRunID, persistedPred.TerminalResultID, bootstrap)
	succRes, err := h.biz.driveRuntime(ctx, orchestratorevents.DriveRuntimeCommand{WorkspaceID: wsID, RunID: succRunID})
	if err != nil || succRes.State != runtimecontract.ConvergenceStateComplete {
		t.Fatalf("partial carryover successor driveRuntime = state=%s err=%v", succRes.State, err)
	}
	updated, err := h.biz.loadRuntime(ctx, wsID, succRunID)
	if err != nil {
		t.Fatal(err)
	}
	if updated.PredecessorCarryover == nil ||
		!reflect.DeepEqual(updated.PredecessorCarryover.AdmittedCoverageWorkItemIDs, []common.CoverageWorkItemID{"cwi-1"}) {
		t.Fatalf("admitted = %+v, want [cwi-1]", updated.PredecessorCarryover)
	}
	if len(updated.PredecessorCarryover.SkippedItems) != 1 ||
		updated.PredecessorCarryover.SkippedItems[0].CoverageWorkItemID != "cwi-2" ||
		updated.PredecessorCarryover.SkippedItems[0].ReasonCode != "predecessor_not_settled" {
		t.Fatalf("unexpected skipped items: %+v", updated.PredecessorCarryover.SkippedItems)
	}
	if len(plannedCoverage) == 0 {
		t.Fatal("expected SM-3 semantic planning for cwi-2 after partial carryover")
	}
	for _, ids := range plannedCoverage {
		if !reflect.DeepEqual(ids, []common.CoverageWorkItemID{"cwi-2"}) {
			t.Fatalf("semantic planning included unexpected CWIs: %v (want only [cwi-2])", ids)
		}
	}
	if row := updated.Facts.Coverage[0]; row.ID != "cwi-1" || row.PredecessorCarryover == nil || !row.PredecessorCarryover.Active {
		t.Fatalf("expected cwi-1 to retain active carryover after cwi-2 seal/completion: %+v", row)
	}
	if len(updated.Facts.CompletedFocuses) == 0 || len(updated.Facts.ReconciliationContract.Bindings) != 2 {
		t.Fatalf("expected CompletedFocuses & ReconciliationContract to retain cwi-1 alongside cwi-2: completed=%d bindings=%d",
			len(updated.Facts.CompletedFocuses), len(updated.Facts.ReconciliationContract.Bindings))
	}
	if err := h.biz.deliverRuntimeTerminal(ctx, updated); err != nil {
		t.Fatalf("partial carryover successor deliverRuntimeTerminal: %v", err)
	}
}

func TestEvaluateRuntimePredecessorCarryoverBuiltinProfileUpdateRestart(t *testing.T) {
	ctx := context.Background()
	const (
		wsID      = common.WorkspaceID("ws-carryover-profile-update")
		predRunID = common.RunID("run-origin-profile-1")
		succRunID = common.RunID("run-restart-profile-2")
	)
	bootstrap := validationInputAdditionMainlineBootstrap()
	bootstrap.Definition.Revision = "def-carryover-profile"
	bootstrap = runtimeTestBootstrapWithBindings(bootstrap)
	h := newCarryoverIntegrationHarness(t, wsID, predRunID, bootstrap)

	seedLLM := magicevent.NewSimpleObserver(runtimecontract.RuntimeModuleLLM, h.hub)
	if err := seedLLM.Subscribe(llmevents.TopicRequestRuntimeCandidate, func(event magicevent.Event, result magicevent.Result) {
		command := event.Data().(llmevents.RequestRuntimeCandidateCommand)
		if command.DocumentKind == runtimecontract.RuntimeProviderDocumentSemanticPlan {
			resp, err := validationInputAdditionMainlineSemanticResult(command)
			if err != nil {
				t.Error(err)
				return
			}
			result.Set(resp, nil)
			return
		}
		result.Set(scriptedCarryoverCandidateResponse(t, command), nil)
	}); err != nil {
		t.Fatal(err)
	}

	predRes, err := h.biz.driveRuntime(ctx, orchestratorevents.DriveRuntimeCommand{WorkspaceID: wsID, RunID: predRunID})
	if err != nil || predRes.State != runtimecontract.ConvergenceStateComplete {
		t.Fatalf("predecessor driveRuntime = state=%s err=%v", predRes.State, err)
	}
	predLoaded, err := h.biz.loadRuntime(ctx, wsID, predRunID)
	if err != nil {
		t.Fatal(err)
	}
	if err := h.biz.deliverRuntimeTerminal(ctx, predLoaded); err != nil {
		t.Fatalf("predecessor deliverRuntimeTerminal: %v", err)
	}
	persistedPred, err := h.runs.GetByWorkspaceID(ctx, wsID, predRunID)
	if err != nil {
		t.Fatal(err)
	}
	seedLLM.Unsubscribe(llmevents.TopicRequestRuntimeCandidate)

	// Redeployed built-in profile updates cwi-2's recipe while keeping StartupInputHash /
	// DefinitionRevision sealed and cwi-1's contract identical.
	updatedBoot := bootstrap.Clone()
	updatedBoot.Activation.EvidencePolicies = append(updatedBoot.Activation.EvidencePolicies, runtimecontract.RuntimeEvidencePolicy{
		ID: "behavior-validation-v2", AppliesTo: runtimecontract.StepKindShellCommand, RecipeDeclared: true, RecipeAdapterRef: "shell/project-native-validation", RecipeTimeoutMillis: 60_000,
	})
	updatedBoot.DefinitionFocuses[1].ValidationRecipeID = "behavior-validation-v2"
	updatedBoot.Activation.ExecutionContract.ProfileContracts[0].EvidenceRequirements[1].ValidationRecipeID = "behavior-validation-v2"
	updatedBoot = runtimeTestBootstrapWithBindings(updatedBoot)

	h.createSuccessorRun(t, ctx, wsID, predRunID, succRunID, persistedPred.TerminalResultID, updatedBoot)
	succRunModel, err := h.runs.GetByWorkspaceID(ctx, wsID, succRunID)
	if err != nil {
		t.Fatal(err)
	}
	succInit, err := h.biz.initializeRuntimeFromRun(ctx, succRunModel)
	if err != nil {
		t.Fatal(err)
	}
	evaluated, changed, err := h.biz.evaluateRuntimePredecessorCarryover(ctx, succRunModel, succInit)
	if err != nil || !changed {
		t.Fatalf("profile-update carryover failed: changed=%v err=%v", changed, err)
	}
	if evaluated.PredecessorCarryover == nil ||
		!reflect.DeepEqual(evaluated.PredecessorCarryover.AdmittedCoverageWorkItemIDs, []common.CoverageWorkItemID{"cwi-1"}) {
		t.Fatalf("admitted = %+v, want [cwi-1]", evaluated.PredecessorCarryover)
	}
	if len(evaluated.PredecessorCarryover.SkippedItems) != 1 ||
		evaluated.PredecessorCarryover.SkippedItems[0].CoverageWorkItemID != "cwi-2" ||
		evaluated.PredecessorCarryover.SkippedItems[0].ReasonCode != "definition_focus_contract_changed" {
		t.Fatalf("skipped items = %+v, want cwi-2 definition_focus_contract_changed", evaluated.PredecessorCarryover.SkippedItems)
	}
}

func TestEvaluateRuntimePredecessorCarryoverWalksPastZeroProgressFailureAndReconciles(t *testing.T) {
	ctx := context.Background()
	const (
		wsID         = common.WorkspaceID("ws-carryover-zero-walk")
		originRunID  = common.RunID("run-origin-walk-1")
		failedZeroID = common.RunID("run-zero-failed-2")
		succRunID    = common.RunID("run-restart-walk-3")
	)
	bootstrap := validationInputAdditionMainlineBootstrap()
	bootstrap.Definition.Revision = "def-carryover-zero-walk"
	bootstrap = runtimeTestBootstrapWithBindings(bootstrap)
	h := newCarryoverIntegrationHarness(t, wsID, originRunID, bootstrap)

	seedLLM := magicevent.NewSimpleObserver(runtimecontract.RuntimeModuleLLM, h.hub)
	if err := seedLLM.Subscribe(llmevents.TopicRequestRuntimeCandidate, func(event magicevent.Event, result magicevent.Result) {
		command := event.Data().(llmevents.RequestRuntimeCandidateCommand)
		if command.DocumentKind == runtimecontract.RuntimeProviderDocumentSemanticPlan {
			resp, err := validationInputAdditionMainlineSemanticResult(command)
			if err != nil {
				t.Error(err)
				return
			}
			result.Set(resp, nil)
			return
		}
		result.Set(scriptedCarryoverCandidateResponse(t, command), nil)
	}); err != nil {
		t.Fatal(err)
	}
	predRes, err := h.biz.driveRuntime(ctx, orchestratorevents.DriveRuntimeCommand{WorkspaceID: wsID, RunID: originRunID})
	if err != nil || predRes.State != runtimecontract.ConvergenceStateComplete {
		t.Fatalf("origin driveRuntime = state=%s err=%v", predRes.State, err)
	}
	originLoaded, err := h.biz.loadRuntime(ctx, wsID, originRunID)
	if err != nil {
		t.Fatal(err)
	}
	if err := h.biz.deliverRuntimeTerminal(ctx, originLoaded); err != nil {
		t.Fatalf("origin deliverRuntimeTerminal: %v", err)
	}
	persistedOrigin, err := h.runs.GetByWorkspaceID(ctx, wsID, originRunID)
	if err != nil {
		t.Fatal(err)
	}
	seedLLM.Unsubscribe(llmevents.TopicRequestRuntimeCandidate)

	// Simulate an intermediate restart run that failed at startup before admitting carryover
	// or completing any focus/dispatch (like run-017 in production).
	h.createSuccessorRun(t, ctx, wsID, originRunID, failedZeroID, persistedOrigin.TerminalResultID, bootstrap)
	failedZeroRun, err := h.runs.GetByWorkspaceID(ctx, wsID, failedZeroID)
	if err != nil {
		t.Fatal(err)
	}
	failedZeroInit, err := h.biz.initializeRuntimeFromRun(ctx, failedZeroRun)
	if err != nil {
		t.Fatal(err)
	}
	terminatedZero, err := runtimeTestControllerRequestTermination(
		h.biz.runtimeController, ctx, wsID, failedZeroID,
		runtimecontract.RuntimeTerminationCancelled, "orchestrator", "startup failure before progress",
	)
	if err != nil {
		t.Fatalf("terminate zero-progress run: %v", err)
	}
	if err := h.biz.deliverRuntimeTerminal(ctx, terminatedZero); err != nil {
		t.Fatalf("deliver zero-progress terminal: %v", err)
	}
	failedZeroLoaded, err := h.biz.loadRuntime(ctx, wsID, failedZeroID)
	if err != nil {
		t.Fatal(err)
	}
	if len(failedZeroLoaded.Facts.CompletedFocuses) != 0 || len(failedZeroLoaded.CompletedDispatches) != 0 || failedZeroLoaded.PredecessorCarryover != nil {
		t.Fatalf("expected strictly zero-progress intermediate run, got completed=%d dispatches=%d carryover=%+v (init=%d)",
			len(failedZeroLoaded.Facts.CompletedFocuses), len(failedZeroLoaded.CompletedDispatches), failedZeroLoaded.PredecessorCarryover, failedZeroInit.StateRevision)
	}

	var llmCalls atomic.Int64
	zeroLLM := magicevent.NewSimpleObserver(runtimecontract.RuntimeModuleLLM, h.hub)
	zeroLLM.Subscribe(llmevents.TopicRequestRuntimeCandidate, func(_ magicevent.Event, _ magicevent.Result) {
		llmCalls.Add(1)
	})
	t.Cleanup(func() { zeroLLM.Unsubscribe(llmevents.TopicRequestRuntimeCandidate) })

	// run-3 restarts from failedZeroID; it must walk past failedZeroID -> originRunID,
	// verify live owners cleanly, and admit cwi-1 + cwi-2 with 0 LLM calls.
	h.createSuccessorRun(t, ctx, wsID, failedZeroID, succRunID, "", bootstrap)
	succRes, err := h.biz.driveRuntime(ctx, orchestratorevents.DriveRuntimeCommand{WorkspaceID: wsID, RunID: succRunID})
	if err != nil || succRes.State != runtimecontract.ConvergenceStateComplete {
		t.Fatalf("walked successor driveRuntime = state=%s err=%v", succRes.State, err)
	}
	updated, err := h.biz.loadRuntime(ctx, wsID, succRunID)
	if err != nil {
		t.Fatal(err)
	}
	wantAdmitted := []common.CoverageWorkItemID{"cwi-1", "cwi-2"}
	if updated.PredecessorCarryover == nil ||
		updated.PredecessorCarryover.PredecessorRunID != originRunID ||
		!reflect.DeepEqual(updated.PredecessorCarryover.AdmittedCoverageWorkItemIDs, wantAdmitted) {
		t.Fatalf("walked carryover = %+v, want PredecessorRunID=%s Admitted=%v", updated.PredecessorCarryover, originRunID, wantAdmitted)
	}
	if llmCalls.Load() != 0 {
		t.Fatalf("walked carryover triggered %d LLM calls, want 0", llmCalls.Load())
	}

	// Same-Run File owner reconciliation on carried-over aggregate must supply OriginRunID + ExpectedFileDigests:
	// intact on unchanged disk, and stale after 1-byte drift.
	currWS, err := h.workspaces.Get(ctx, wsID)
	if err != nil {
		t.Fatal(err)
	}
	recReq := runtimecontract.RuntimeCWIReconciliationRequest{
		RequestID:                 "reconcile-walk-1",
		WorkspaceID:               wsID,
		RunID:                     succRunID,
		Scope:                     runtimecontract.RuntimeCWIReconciliationScopeWorkspaceFull,
		DefinitionRevision:        updated.Facts.DefinitionRevision,
		BindingSetHash:            updated.Facts.ReconciliationContract.BindingSetHash,
		Bindings:                  updated.Facts.ReconciliationContract.Bindings,
		WorkspaceBaselineRevision: "rev-walk-1",
		WorkspaceBaselineRef:      "ref-walk-1",
		Generation:                2,
	}
	batchUnchanged := h.biz.queryRuntimeReconciliationBatch(ctx, recReq, updated, currWS.DeliverableDirectory, currWS.InternalDirectory, nil)
	for _, obs := range batchUnchanged.Observations {
		if obs.OwnerModuleID == runtimecontract.RuntimeModuleFile && obs.Status != runtimecontract.RuntimeCWIReconciliationObservationSatisfied {
			t.Fatalf("expected intact file reconciliation observation, got %+v", obs)
		}
	}
	subjectPath := filepath.Join(currWS.DeliverableDirectory, "subject.go")
	origBytes, err := os.ReadFile(subjectPath)
	if err != nil {
		t.Fatal(err)
	}
	driftedBytes := append([]byte(nil), origBytes...)
	driftedBytes = append(driftedBytes, ' ')
	if err := os.WriteFile(subjectPath, driftedBytes, 0o644); err != nil {
		t.Fatal(err)
	}
	batchDrifted := h.biz.queryRuntimeReconciliationBatch(ctx, recReq, updated, currWS.DeliverableDirectory, currWS.InternalDirectory, nil)
	sawFileStale := false
	for _, obs := range batchDrifted.Observations {
		if obs.OwnerModuleID == runtimecontract.RuntimeModuleFile && obs.Status == runtimecontract.RuntimeCWIReconciliationObservationStale {
			sawFileStale = true
		}
	}
	if !sawFileStale {
		t.Fatalf("expected 1-byte disk modification to produce stale file observation in same-run reconciliation, got %+v", batchDrifted.Observations)
	}

	// Negative check: an intermediate failed run with a different StartupInputHash stops predecessor walk.
	const (
		mismatchWSID   = common.WorkspaceID("ws-carryover-zero-mismatch")
		mismatchOrigID = common.RunID("run-origin-mismatch-1")
		mismatchZeroID = common.RunID("run-zero-mismatch-2")
		blockedSuccID  = common.RunID("run-blocked-walk-3")
	)
	hMismatch := newCarryoverIntegrationHarness(t, mismatchWSID, mismatchOrigID, bootstrap)
	mismatchOrigRun, err := hMismatch.runs.GetByWorkspaceID(ctx, mismatchWSID, mismatchOrigID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := hMismatch.biz.initializeRuntimeFromRun(ctx, mismatchOrigRun); err != nil {
		t.Fatal(err)
	}
	termOrig, err := runtimeTestControllerRequestTermination(
		hMismatch.biz.runtimeController, ctx, mismatchWSID, mismatchOrigID,
		runtimecontract.RuntimeTerminationCancelled, "orchestrator", "terminate origin",
	)
	if err != nil {
		t.Fatalf("terminate mismatch origin: %v", err)
	}
	if err := hMismatch.biz.deliverRuntimeTerminal(ctx, termOrig); err != nil {
		t.Fatalf("deliver mismatch origin terminal: %v", err)
	}
	persistedMismatchOrig, err := hMismatch.runs.GetByWorkspaceID(ctx, mismatchWSID, mismatchOrigID)
	if err != nil {
		t.Fatal(err)
	}
	mismatchBoot := bootstrap.Clone()
	mismatchBoot.Definition.StartupInputHash = "startup-hash-mismatch"
	hMismatch.createSuccessorRun(t, ctx, mismatchWSID, mismatchOrigID, mismatchZeroID, persistedMismatchOrig.TerminalResultID, mismatchBoot)
	mismatchZeroRun, err := hMismatch.runs.GetByWorkspaceID(ctx, mismatchWSID, mismatchZeroID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := hMismatch.biz.initializeRuntimeFromRun(ctx, mismatchZeroRun); err != nil {
		t.Fatal(err)
	}
	termMismatchZero, err := runtimeTestControllerRequestTermination(
		hMismatch.biz.runtimeController, ctx, mismatchWSID, mismatchZeroID,
		runtimecontract.RuntimeTerminationCancelled, "orchestrator", "terminate mismatch zero",
	)
	if err != nil {
		t.Fatalf("terminate mismatch zero: %v", err)
	}
	if err := hMismatch.biz.deliverRuntimeTerminal(ctx, termMismatchZero); err != nil {
		t.Fatalf("deliver mismatch zero terminal: %v", err)
	}
	hMismatch.createSuccessorRun(t, ctx, mismatchWSID, mismatchZeroID, blockedSuccID, "", bootstrap)
	blockedModel, err := hMismatch.runs.GetByWorkspaceID(ctx, mismatchWSID, blockedSuccID)
	if err != nil {
		t.Fatal(err)
	}
	blockedInit, err := hMismatch.biz.initializeRuntimeFromRun(ctx, blockedModel)
	if err != nil {
		t.Fatal(err)
	}
	blockedEval, _, err := hMismatch.biz.evaluateRuntimePredecessorCarryover(ctx, blockedModel, blockedInit)
	if err != nil {
		t.Fatal(err)
	}
	if blockedEval.PredecessorCarryover == nil ||
		len(blockedEval.PredecessorCarryover.AdmittedCoverageWorkItemIDs) != 0 ||
		len(blockedEval.PredecessorCarryover.SkippedItems) == 0 ||
		blockedEval.PredecessorCarryover.SkippedItems[0].ReasonCode != "definition_or_startup_changed" {
		t.Fatalf("expected spec-mismatch zero-progress predecessor to block walk, got %+v", blockedEval.PredecessorCarryover)
	}
}

func TestEvaluateRuntimePredecessorCarryoverHistoricalHandoffSM3AndTerminalCloseout(t *testing.T) {
	ctx := context.Background()
	const (
		wsID      = common.WorkspaceID("ws-carryover-hist-sm3")
		predRunID = common.RunID("run-origin-hist-sm3-1")
		succRunID = common.RunID("run-restart-hist-sm3-2")
	)
	bootstrap := validationInputAdditionMainlineBootstrap()
	bootstrap.Definition.Revision = "def-carryover-hist-sm3"
	bootstrap = runtimeTestWithHistoricalPurposeMapping(t, bootstrap, "cwi-1", "cwi-2")
	h := newCarryoverIntegrationHarness(t, wsID, predRunID, bootstrap)

	// Interrupt predecessor run right after cwi-1 completes its Open/Bound historical behavior
	// and before cwi-2's zero-LLM validation/assessment completes.
	predCtx, cancelPred := context.WithCancel(ctx)
	defer cancelPred()
	stopRepo := &cancelOnMatchRuntimeRepo{
		delegate: runtimeStateRepository{hub: h.hub},
		cancel:   cancelPred,
		match: func(a runtime.RuntimeAggregate) bool {
			return len(a.Facts.Coverage) >= 2 &&
				a.Facts.Coverage[0].ID == "cwi-1" &&
				a.Facts.Coverage[0].State == runtimecontract.RuntimeCoverageItemStateOpen &&
				a.Facts.Coverage[0].CWIConvergenceState == runtimecontract.RuntimeCWIConvergenceStateBound &&
				a.Facts.Coverage[0].HistoricalBehavior != nil &&
				a.Facts.StateChange.Satisfied &&
				a.ActiveDispatch == nil
		},
	}
	if err := h.biz.ConfigureRuntimeRepository(stopRepo); err != nil {
		t.Fatal(err)
	}
	seedLLM := magicevent.NewSimpleObserver(runtimecontract.RuntimeModuleLLM, h.hub)
	if err := seedLLM.Subscribe(llmevents.TopicRequestRuntimeCandidate, func(event magicevent.Event, result magicevent.Result) {
		command := event.Data().(llmevents.RequestRuntimeCandidateCommand)
		if command.DocumentKind == runtimecontract.RuntimeProviderDocumentSemanticPlan {
			resp, err := validationInputAdditionMainlineSemanticResult(command)
			if err != nil {
				t.Error(err)
				return
			}
			result.Set(resp, nil)
			return
		}
		if len(command.Decision.Focus.CoverageWorkItemIDs) == 1 &&
			command.Decision.Focus.CoverageWorkItemIDs[0] == "cwi-2" {
			cancelPred()
			result.Set(nil, cd.NewError(cd.Unexpected, "predecessor interrupted before cwi-2 completion"))
			return
		}
		result.Set(scriptedCarryoverCandidateResponse(t, command), nil)
	}); err != nil {
		t.Fatal(err)
	}

	_, _ = h.biz.driveRuntime(predCtx, orchestratorevents.DriveRuntimeCommand{WorkspaceID: wsID, RunID: predRunID})
	seedLLM.Unsubscribe(llmevents.TopicRequestRuntimeCandidate)
	if err := h.biz.ConfigureRuntimeRepository(runtimeStateRepository{hub: h.hub}); err != nil {
		t.Fatal(err)
	}
	terminatedPred, err := runtimeTestControllerRequestTermination(
		h.biz.runtimeController, ctx, wsID, predRunID,
		runtimecontract.RuntimeTerminationCancelled, "blocks/run", "operator cancelled after cwi-1 behavior",
	)
	if err != nil {
		t.Fatalf("terminate partial historical predecessor run: %v", err)
	}
	if err := h.biz.deliverRuntimeTerminal(ctx, terminatedPred); err != nil {
		t.Fatalf("deliver partial historical predecessor terminal: %v", err)
	}
	persistedPred, err := h.runs.GetByWorkspaceID(ctx, wsID, predRunID)
	if err != nil {
		t.Fatal(err)
	}
	predAgg, err := h.biz.loadRuntime(ctx, wsID, predRunID)
	if err != nil {
		t.Fatal(err)
	}
	if row := predAgg.Facts.Coverage[0]; row.ID != "cwi-1" ||
		row.State != runtimecontract.RuntimeCoverageItemStateOpen ||
		row.CWIConvergenceState != runtimecontract.RuntimeCWIConvergenceStateBound ||
		row.HistoricalBehavior == nil {
		t.Fatalf("expected predecessor cwi-1 in Open/Bound HistoricalBehavior state, got %+v", row)
	}
	if !predAgg.Facts.StateChange.Satisfied {
		t.Fatalf("expected predecessor StateChange.Satisfied=true, got %+v", predAgg.Facts.StateChange)
	}

	var plannedCoverage [][]common.CoverageWorkItemID
	restartLLM := magicevent.NewSimpleObserver(runtimecontract.RuntimeModuleLLM, h.hub)
	if err := restartLLM.Subscribe(llmevents.TopicRequestRuntimeCandidate, func(event magicevent.Event, result magicevent.Result) {
		command := event.Data().(llmevents.RequestRuntimeCandidateCommand)
		if command.DocumentKind == runtimecontract.RuntimeProviderDocumentSemanticPlan {
			var ids []common.CoverageWorkItemID
			for _, item := range command.SemanticManifest.CoverageItems {
				ids = append(ids, item.ID)
			}
			plannedCoverage = append(plannedCoverage, ids)
			resp, err := validationInputAdditionMainlineSemanticResult(command)
			if err != nil {
				t.Error(err)
				return
			}
			result.Set(resp, nil)
			return
		}
		if len(command.Decision.Focus.CoverageWorkItemIDs) != 1 || command.Decision.Focus.CoverageWorkItemIDs[0] != "cwi-2" {
			t.Errorf("unexpected LLM execution call for non-cwi-2 focus: %+v", command.Decision.Focus.CoverageWorkItemIDs)
			result.Set(nil, cd.NewError(cd.Unexpected, "unexpected focus"))
			return
		}
		result.Set(scriptedCarryoverCandidateResponse(t, command), nil)
	}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { restartLLM.Unsubscribe(llmevents.TopicRequestRuntimeCandidate) })

	h.createSuccessorRun(t, ctx, wsID, predRunID, succRunID, persistedPred.TerminalResultID, bootstrap)
	succRes, err := h.biz.driveRuntime(ctx, orchestratorevents.DriveRuntimeCommand{WorkspaceID: wsID, RunID: succRunID})
	if err != nil || succRes.State != runtimecontract.ConvergenceStateComplete {
		t.Fatalf("historical handoff carryover successor driveRuntime = state=%s err=%v", succRes.State, err)
	}
	updated, err := h.biz.loadRuntime(ctx, wsID, succRunID)
	if err != nil {
		t.Fatal(err)
	}
	if updated.PredecessorCarryover == nil ||
		!reflect.DeepEqual(updated.PredecessorCarryover.AdmittedCoverageWorkItemIDs, []common.CoverageWorkItemID{"cwi-1"}) {
		t.Fatalf("admitted = %+v, want [cwi-1]", updated.PredecessorCarryover)
	}
	if len(plannedCoverage) == 0 {
		t.Fatal("expected SM-3 semantic planning for cwi-2 after Open/Bound historical carryover")
	}
	for _, ids := range plannedCoverage {
		if !reflect.DeepEqual(ids, []common.CoverageWorkItemID{"cwi-2"}) {
			t.Fatalf("semantic planning included unexpected CWIs: %v (want only [cwi-2])", ids)
		}
	}
	if !updated.Facts.StateChange.Satisfied {
		t.Fatalf("expected carryover StateChange.Satisfied=true through completion, got %+v", updated.Facts.StateChange)
	}
	row1 := updated.Facts.Coverage[0]
	if row1.ID != "cwi-1" || row1.State != runtimecontract.RuntimeCoverageItemStateSatisfied ||
		row1.CWIConvergenceState != runtimecontract.RuntimeCWIConvergenceStateSettled ||
		row1.PredecessorCarryover == nil || !row1.PredecessorCarryover.Active ||
		len(row1.HistoricalAcceptanceProofs) != 1 {
		t.Fatalf("expected cwi-1 settled via consumer cwi-2 acceptance with active carryover, got %+v", row1)
	}
	if err := h.biz.deliverRuntimeTerminal(ctx, updated); err != nil {
		t.Fatalf("historical handoff carryover successor deliverRuntimeTerminal: %v", err)
	}
	results, err := h.results.ListByRun(ctx, succRunID)
	if err != nil || len(results) != 1 || results[0].RuntimeCloseout == nil {
		t.Fatalf("unexpected persisted result: %+v err=%v", results, err)
	}
	if err := results[0].RuntimeCloseout.Validate(); err != nil {
		t.Fatalf("RuntimeCloseout.Validate failed: %v", err)
	}
	if len(results[0].RuntimeCloseout.SatisfiedCoverageWorkItemIDs) != 2 {
		t.Fatalf("expected 2 satisfied CWIs on closeout, got %v", results[0].RuntimeCloseout.SatisfiedCoverageWorkItemIDs)
	}
}
