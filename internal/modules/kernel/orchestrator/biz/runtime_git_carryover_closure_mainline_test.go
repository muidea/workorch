package orchestrator

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	cd "github.com/muidea/magicCommon/def"
	magicevent "github.com/muidea/magicCommon/event"
	filemodule "github.com/muidea/workorch/internal/modules/blocks/file"
	filebiz "github.com/muidea/workorch/internal/modules/blocks/file/biz"
	gitmodule "github.com/muidea/workorch/internal/modules/blocks/git"
	gitbiz "github.com/muidea/workorch/internal/modules/blocks/git/biz"
	llmevents "github.com/muidea/workorch/internal/modules/blocks/llm/pkg/events"
	resultmodule "github.com/muidea/workorch/internal/modules/blocks/result"
	resultbiz "github.com/muidea/workorch/internal/modules/blocks/result/biz"
	runmodule "github.com/muidea/workorch/internal/modules/blocks/run"
	runmodel "github.com/muidea/workorch/internal/modules/blocks/run/pkg/models"
	shellmodule "github.com/muidea/workorch/internal/modules/blocks/shell"
	shellbiz "github.com/muidea/workorch/internal/modules/blocks/shell/biz"
	orchestratorevents "github.com/muidea/workorch/internal/modules/kernel/orchestrator/pkg/events"
	workspacemodule "github.com/muidea/workorch/internal/modules/kernel/workspace"
	"github.com/muidea/workorch/internal/pkg/common"
	filerepository "github.com/muidea/workorch/internal/pkg/repository/file"
	"github.com/muidea/workorch/internal/pkg/repository/memory"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

func runtimeValidationPlusGitClosureBootstrap() runtimecontract.RuntimeBootstrap {
	bootstrap := validationInputAdditionMainlineBootstrap()
	bootstrap.Definition.Revision = "def-git-carryover-closure-v1"
	bootstrap.Definition.CapabilityContract = append(bootstrap.Definition.CapabilityContract, runtimecontract.StepKindGitWrite)
	bootstrap.Activation.ExecutionContract.ProfileContracts[0].EvidenceRequirements = append(
		bootstrap.Activation.ExecutionContract.ProfileContracts[0].EvidenceRequirements,
		runtimecontract.RuntimeProfileEvidenceRequirement{
			ID: "cwi-git", Scope: "deliverable", TargetRole: "deliverable",
			TargetSelectorRef:        "workspace-repository",
			TargetSelectorOwnerRef:   runtimecontract.RuntimeModuleGit,
			TargetSelectorSubjectRef: "workspace_deliverable",
			RequireTargetGrounding:   false,
			RequiredEvidenceKinds:    []string{runtimecontract.EvidenceKindStateChange},
			AcceptedStepKinds:        []string{runtimecontract.StepKindGitWrite},
			AcceptedOperationVariants: []runtimecontract.RuntimeOperationVariantRef{
				{Kind: runtimecontract.StepKindGitWrite, VariantID: "commit"},
			},
		},
	)
	bootstrap.DefinitionFocuses = append(bootstrap.DefinitionFocuses, runtimecontract.RuntimeDefinitionFocus{
		ID:                       "focus-git",
		SliceID:                  "slice-git",
		CoverageWorkItemIDs:      []common.CoverageWorkItemID{"cwi-git"},
		RequiredEvidenceKinds:    []string{runtimecontract.EvidenceKindStateChange},
		TargetRole:               "deliverable",
		TargetSelectorRef:        "workspace-repository",
		TargetSelectorOwnerRef:   runtimecontract.RuntimeModuleGit,
		TargetSelectorSubjectRef: "workspace_deliverable",
		RequireAssessment:        true,
	})
	bootstrap.Slices = append(bootstrap.Slices, runtimecontract.RuntimeAcceptanceSlice{
		ID:                    "slice-git",
		CoverageWorkItemIDs:   []common.CoverageWorkItemID{"cwi-git"},
		RequiredEvidenceKinds: []string{runtimecontract.EvidenceKindStateChange},
		CompletionPolicy:      runtimecontract.RuntimeAcceptanceSliceCompletionAll,
		ResultPolicy:          runtimecontract.RuntimeAcceptanceSliceResultAllowed,
	})
	bootstrap.CoverageItems = append(bootstrap.CoverageItems, runtimecontract.RuntimeCoverageItem{
		ID:                              "cwi-git",
		SliceID:                         "slice-git",
		SourceScope:                     "deliverable",
		Order:                           3,
		PrerequisiteCoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-2"},
	})
	bootstrap.Requirements = append(bootstrap.Requirements,
		runtimecontract.RuntimeRequirement{Kind: runtimecontract.PrerequisiteKindManifest, OwnerModuleID: runtimecontract.RuntimeModuleFile, Reason: "workspace manifest"},
		runtimecontract.RuntimeRequirement{Kind: runtimecontract.PrerequisiteKindCapability, OwnerModuleID: runtimecontract.RuntimeModuleGit, CapabilityClass: runtimecontract.RuntimeCapabilityClassStateChange, RequiredCapabilities: []string{runtimecontract.StepKindGitWrite}},
		runtimecontract.RuntimeRequirement{Kind: runtimecontract.PrerequisiteKindCapabilityState, OwnerModuleID: runtimecontract.RuntimeModuleGit, CapabilityStateKind: "repository_state", SubjectRef: "workspace_deliverable", Reason: "git sequence"},
		runtimecontract.RuntimeRequirement{Kind: runtimecontract.PrerequisiteKindOperationAdmissibility, OwnerModuleID: runtimecontract.RuntimeModuleGit, RequiredCapabilities: []string{runtimecontract.StepKindGitWrite}, Reason: "git owner inventory"},
	)
	return runtimeTestBootstrapWithBindings(bootstrap)
}

func runtimeValidationPlusGitSemanticResult(command llmevents.RequestRuntimeCandidateCommand) (llmevents.RequestRuntimeCandidateResult, error) {
	document := validationInputAdditionMainlineSemanticDocument(command)
	if document.PlanStep == runtimecontract.RuntimeSemanticPlanStepProofBatch {
		filtered := document.Proposals[:0]
		for _, p := range document.Proposals {
			if p.CoverageWorkItemID != "cwi-git" {
				filtered = append(filtered, p)
			}
		}
		document.Proposals = filtered
		for _, cid := range document.BatchCoverageWorkItemIDs {
			if cid != "cwi-git" {
				continue
			}
			for _, obligation := range command.SemanticManifest.ProofObligations {
				if obligation.CoverageWorkItemID != cid {
					continue
				}
				document.Proposals = append(document.Proposals, runtimecontract.RuntimeSemanticProofProposal{
					CoverageWorkItemID:    cid,
					OwnerModuleID:         runtimecontract.RuntimeModuleGit,
					OperationKind:         runtimecontract.StepKindGitWrite,
					OperationVariantID:    "commit",
					DeclarationRef:        runtimecontract.RuntimeSemanticCurrentDeclarationRef(obligation),
					RequiredEvidenceKinds: []string{runtimecontract.EvidenceKindStateChange},
					RequiredEffectScopes:  []runtimecontract.RuntimeEffectScope{runtimecontract.RuntimeEffectWorkspaceDurable},
					Target: runtimecontract.RuntimeOperationTargetAuthorization{
						Policy:            runtimecontract.RuntimeOperationTargetPolicyExistingOwnerScope,
						OwnerSelectorRefs: []string{"workspace-repository"},
					},
				})
			}
		}
	}
	payload, err := runtimecontract.EncodeRuntimeSemanticPlanPayloadWithManifest(command.SemanticManifest, document)
	if err != nil {
		return llmevents.RequestRuntimeCandidateResult{}, err
	}
	return runtimeProviderResultWithAuditForTest(command, llmevents.RequestRuntimeCandidateResult{
		DocumentKind:         command.DocumentKind,
		RequestIdentity:      command.RequestIdentity,
		ExpectedDocumentHash: runtimeExpectedDocumentHash(command.ExpectedDocument),
		DocumentOutcome:      runtimeCompleteDocumentOutcome(command.ExpectedDocument, payload),
	}), nil
}

func startRealFileShellGitHarness(
	t *testing.T,
	ctx context.Context,
	hub magicevent.Hub,
	root string,
	runs *filerepository.RunRepository,
	workspaces *filerepository.WorkspaceRepository,
	results *filerepository.ResultRepository,
) *Biz {
	t.Helper()
	runOwner := runmodule.New()
	if err := runOwner.Configure(runOwnerTestDependencies(runs, nil, nil, hub)); err != nil {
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

	shellOwner := shellmodule.New()
	if err := shellOwner.Configure(shellbiz.Dependencies{EventHub: hub, RuntimeAdapter: shellbiz.NewRuntimeAdapter()}); err != nil {
		t.Fatal(err)
	}
	if err := shellOwner.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = shellOwner.Stop(ctx) })

	gitReceipts, err := gitbiz.NewCapabilityStateReceiptStore(filepath.Join(root, "git-owner-data"))
	if err != nil {
		t.Fatal(err)
	}
	gitOwner := gitmodule.New()
	if err := gitOwner.Configure(gitbiz.Dependencies{EventHub: hub, RuntimeAdapter: gitbiz.NewRuntimeAdapter(), CapabilityStateReceipts: gitReceipts}); err != nil {
		t.Fatal(err)
	}
	if err := gitOwner.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = gitOwner.Stop(ctx) })

	resultOwner := resultmodule.New()
	if err := resultOwner.Configure(resultbiz.Dependencies{OwnerRepositories: testResultOwnerRepositories(results, memory.NewArtifactRepository()), EventHub: hub}); err != nil {
		t.Fatal(err)
	}
	if err := resultOwner.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = resultOwner.Stop(ctx) })

	startRuntimeReceiptTestOwner(t, hub)
	startRuntimeProviderCeilingTestOwner(t, hub)
	return newRuntimeDriveTestModule(t, hub)
}

func assertAndBuildGitWriteWireResponse(t *testing.T, command llmevents.RequestRuntimeCandidateCommand) llmevents.RequestRuntimeCandidateResult {
	t.Helper()
	wire, wireErr := runtimecontract.BuildRuntimeCandidateWireContract(command.CandidateManifest)
	if wireErr != nil {
		t.Errorf("BuildRuntimeCandidateWireContract: %v", wireErr)
		return llmevents.RequestRuntimeCandidateResult{}
	}
	initRule, _ := runtimecontract.RuntimeCandidateWireRuleForRequiredOperation(wire, "repo-init")
	stageRule, _ := runtimecontract.RuntimeCandidateWireRuleForRequiredOperation(wire, "stage-changes")
	commitRule, _ := runtimecontract.RuntimeCandidateWireRuleForRequiredOperation(wire, "create-commit")
	if len(initRule.DerivedTargetRefs) != 0 || slices.Contains(initRule.RequiredProviderFields, "targetRefs") ||
		len(stageRule.DerivedTargetRefs) != 0 || !slices.Contains(stageRule.ProviderFields, "targetRefs") || !slices.Contains(stageRule.RequiredProviderFields, "targetRefs") ||
		len(commitRule.DerivedTargetRefs) != 0 || slices.Contains(commitRule.RequiredProviderFields, "targetRefs") {
		t.Errorf("unexpected git/write wire target contract: init=%+v add=%+v commit=%+v",
			initRule, stageRule, commitRule)
		return llmevents.RequestRuntimeCandidateResult{}
	}
	missingAddTargets := `{"operations":[
		{"requiredOperationRef":"repo-init"},
		{"requiredOperationRef":"stage-changes","parameters":[{"name":"pathspecs","stringList":["subject.go","go.mod"]}]},
		{"requiredOperationRef":"create-commit","parameters":[{"name":"message","string":"snapshot delivered workspace artifacts"}]}
	]}`
	if _, decErr := runtimecontract.DecodeRuntimeCandidatePayloadWithManifest(command.CandidateManifest, []byte(missingAddTargets)); decErr == nil {
		t.Errorf("expected DecodeRuntimeCandidatePayloadWithManifest to reject git/write add without targetRefs")
		return llmevents.RequestRuntimeCandidateResult{}
	}
	var pendingPaths []string
	for _, cs := range command.CandidateContext.Resources.CapabilityStates {
		if cs.OwnerModuleID == runtimecontract.RuntimeModuleGit {
			pendingPaths = append(pendingPaths, cs.PendingTargetRefs...)
		}
	}
	if len(pendingPaths) == 0 {
		t.Errorf("expected PendingTargetRefs on Git CapabilityState in candidate context")
		return llmevents.RequestRuntimeCandidateResult{}
	}
	rawPayload, err := json.Marshal(map[string]any{
		"operations": []any{
			map[string]any{"requiredOperationRef": "repo-init"},
			map[string]any{
				"requiredOperationRef": "stage-changes",
				"targetRefs":           []string{"workspace-repository"},
				"parameters":           []any{map[string]any{"name": "pathspecs", "stringList": pendingPaths}},
			},
			map[string]any{
				"requiredOperationRef": "create-commit",
				"parameters":           []any{map[string]any{"name": "message", "string": "snapshot delivered workspace artifacts"}},
			},
		},
	})
	if err != nil {
		t.Errorf("Marshal git candidate payload: %v", err)
		return llmevents.RequestRuntimeCandidateResult{}
	}
	if _, decErr := runtimecontract.DecodeRuntimeCandidatePayloadWithManifest(command.CandidateManifest, rawPayload); decErr != nil {
		t.Errorf("DecodeRuntimeCandidatePayloadWithManifest: %v", decErr)
		return llmevents.RequestRuntimeCandidateResult{}
	}
	return runtimeProviderResultWithAuditForTest(command, llmevents.RequestRuntimeCandidateResult{
		Transaction: command.Transaction, DocumentKind: command.DocumentKind, RequestIdentity: command.RequestIdentity,
		ExpectedDocumentHash: runtimeExpectedDocumentHash(command.ExpectedDocument),
		DocumentOutcome:      runtimeCompleteDocumentOutcome(command.ExpectedDocument, rawPayload),
	})
}

func TestRuntimeGitCarryoverClosureMainlineFromFailedPredecessor(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}
	ctx := context.Background()
	hub := magicevent.NewHub(64)
	t.Cleanup(func() { hub.Terminate(ctx) })

	const (
		wsID      = common.WorkspaceID("ws-git-carryover-closure")
		predRunID = common.RunID("run-pred-failed-001")
		succRunID = common.RunID("run-succ-restart-002")
	)
	root := t.TempDir()
	deliverable, internalDir := filepath.Join(root, "workspace"), filepath.Join(root, "internal")
	for _, dir := range []string{deliverable, internalDir} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	bootstrap := runtimeValidationPlusGitClosureBootstrap()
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

	bootPred := bootstrap.Clone()
	if err := runs.Create(ctx, &runmodel.Run{
		ID: predRunID, WorkspaceID: wsID,
		GoalID: bootPred.Definition.GoalID, DoDID: bootPred.Definition.DoDID,
		DefinitionRevision: bootPred.Definition.Revision, StartupInputHash: bootPred.Definition.StartupInputHash,
		RuntimeBootstrap: &bootPred, ReconciliationScope: runtimecontract.RuntimeCWIReconciliationScopeCurrentRun,
		State: common.RunStateActive,
	}); err != nil {
		t.Fatal(err)
	}
	if err := workspaces.Create(ctx, runtimeWorkspaceForPersistedRunTest(t, ctx, runs, wsID, predRunID, deliverable, internalDir)); err != nil {
		t.Fatal(err)
	}

	biz := startRealFileShellGitHarness(t, ctx, hub, root, runs, workspaces, results)

	// Step 1: Drive predecessor run until cwi-1 & cwi-2 settle, then fail on cwi-git.
	predLLM := magicevent.NewSimpleObserver(runtimecontract.RuntimeModuleLLM, hub)
	if err := predLLM.Subscribe(llmevents.TopicRequestRuntimeCandidate, func(event magicevent.Event, result magicevent.Result) {
		command := event.Data().(llmevents.RequestRuntimeCandidateCommand)
		if command.DocumentKind == runtimecontract.RuntimeProviderDocumentSemanticPlan {
			resp, err := runtimeValidationPlusGitSemanticResult(command)
			if err != nil {
				t.Error(err)
				return
			}
			result.Set(resp, nil)
			return
		}
		if len(command.Decision.Focus.CoverageWorkItemIDs) == 1 && command.Decision.Focus.CoverageWorkItemIDs[0] == "cwi-git" {
			result.Set(nil, &cd.Error{Code: cd.Unexpected, Message: "injected non-retryable git provider defect", Cause: common.ErrConflict})
			return
		}
		result.Set(scriptedCarryoverCandidateResponse(t, command), nil)
	}); err != nil {
		t.Fatal(err)
	}

	_, predErr := biz.driveRuntime(ctx, orchestratorevents.DriveRuntimeCommand{WorkspaceID: wsID, RunID: predRunID})
	predLLM.Unsubscribe(llmevents.TopicRequestRuntimeCandidate)
	if predErr == nil {
		loadedPred, _ := biz.loadRuntime(ctx, wsID, predRunID)
		if loadedPred.Decision.State != runtimecontract.ConvergenceStateFailed {
			t.Fatalf("expected predecessor failure on cwi-git, got state=%s", loadedPred.Decision.State)
		}
	} else if retry, handled := biz.handleScheduledRuntimeDriveFailure(
		ctx,
		scheduledRuntimeDriveRequest{workspaceID: wsID, runID: predRunID, source: "test-pred-failure"},
		predErr,
	); !handled || retry != nil {
		t.Fatalf("handleScheduledRuntimeDriveFailure = (retry=%+v, handled=%t) for err=%v", retry, handled, predErr)
	}
	failedPred, err := biz.loadRuntime(ctx, wsID, predRunID)
	if err != nil || failedPred.Decision.State != runtimecontract.ConvergenceStateFailed {
		t.Fatalf("failed predecessor = (state=%s, err=%v)", failedPred.Decision.State, err)
	}
	if err := biz.deliverRuntimeTerminal(ctx, failedPred); err != nil {
		t.Fatalf("deliver failed predecessor terminal: %v", err)
	}
	persistedPred, err := runs.GetByWorkspaceID(ctx, wsID, predRunID)
	if err != nil || persistedPred.State != common.RunStateFailed {
		t.Fatalf("persisted predecessor = (%+v, err=%v), want failed", persistedPred, err)
	}
	if predRaw, err := json.Marshal(persistedPred.RuntimeState); err != nil {
		t.Fatal(err)
	} else if strings.Contains(string(predRaw), `"RequireTargetRefs":false`) {
		t.Fatalf("persisted predecessor JSON leaked zero-value RequireTargetRefs:false: %s", predRaw)
	}

	// Step 2: Create successor Run restarting from failed predecessor.
	bootSucc := bootstrap.Clone()
	if err := runs.Create(ctx, &runmodel.Run{
		ID: succRunID, WorkspaceID: wsID,
		GoalID: bootSucc.Definition.GoalID, DoDID: bootSucc.Definition.DoDID,
		DefinitionRevision: bootSucc.Definition.Revision, StartupInputHash: bootSucc.Definition.StartupInputHash,
		Lineage:             runmodel.RunLineage{PredecessorRunID: predRunID, PredecessorResultID: persistedPred.TerminalResultID},
		RuntimeBootstrap:    &bootSucc,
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

	var plannedCWIs [][]common.CoverageWorkItemID
	verifiedWireStageTargetDerivation := false
	succLLM := magicevent.NewSimpleObserver(runtimecontract.RuntimeModuleLLM, hub)
	if err := succLLM.Subscribe(llmevents.TopicRequestRuntimeCandidate, func(event magicevent.Event, result magicevent.Result) {
		command := event.Data().(llmevents.RequestRuntimeCandidateCommand)
		if command.DocumentKind == runtimecontract.RuntimeProviderDocumentSemanticPlan {
			var ids []common.CoverageWorkItemID
			for _, item := range command.SemanticManifest.CoverageItems {
				ids = append(ids, item.ID)
			}
			plannedCWIs = append(plannedCWIs, ids)
			resp, err := runtimeValidationPlusGitSemanticResult(command)
			if err != nil {
				t.Error(err)
				return
			}
			result.Set(resp, nil)
			return
		}
		if len(command.Decision.Focus.CoverageWorkItemIDs) != 1 || command.Decision.Focus.CoverageWorkItemIDs[0] != "cwi-git" {
			t.Errorf("unexpected successor LLM call for non-cwi-git focus: %+v", command.Decision.Focus.CoverageWorkItemIDs)
			result.Set(nil, cd.NewError(cd.Unexpected, "unexpected focus"))
			return
		}
		if command.Decision.State == runtimecontract.ConvergenceStateNeedStateChange {
			verifiedWireStageTargetDerivation = true
			result.Set(assertAndBuildGitWriteWireResponse(t, command), nil)
			return
		}
		result.Set(scriptedCarryoverCandidateResponse(t, command), nil)
	}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { succLLM.Unsubscribe(llmevents.TopicRequestRuntimeCandidate) })

	succRes, err := biz.driveRuntime(ctx, orchestratorevents.DriveRuntimeCommand{WorkspaceID: wsID, RunID: succRunID})
	if err != nil || succRes.State != runtimecontract.ConvergenceStateComplete {
		loaded, _ := biz.loadRuntime(ctx, wsID, succRunID)
		t.Fatalf("successor driveRuntime = (state=%s, err=%v) terminal=%+v failure=%+v carryover=%+v",
			succRes.State, err, loaded.Decision.Terminal, loaded.Facts.Failure, loaded.PredecessorCarryover)
	}
	if !verifiedWireStageTargetDerivation {
		t.Fatal("did not verify git/write add wire target derivation during cwi-git execution")
	}
	updated, err := biz.loadRuntime(ctx, wsID, succRunID)
	if err != nil {
		t.Fatal(err)
	}
	if updated.PredecessorCarryover == nil ||
		!reflect.DeepEqual(updated.PredecessorCarryover.AdmittedCoverageWorkItemIDs, []common.CoverageWorkItemID{"cwi-1", "cwi-2"}) {
		t.Fatalf("admitted carryover from failed predecessor = %+v, want [cwi-1 cwi-2]", updated.PredecessorCarryover)
	}
	if len(plannedCWIs) == 0 {
		t.Fatal("expected semantic plan for remaining cwi-git")
	}
	for _, ids := range plannedCWIs {
		if !reflect.DeepEqual(ids, []common.CoverageWorkItemID{"cwi-git"}) {
			t.Fatalf("semantic plan included unexpected CWIs: %v (want [cwi-git])", ids)
		}
	}
	if got := strings.TrimSpace(runtimeGitOutput(t, deliverable, "rev-list", "--count", "HEAD")); got != "1" {
		t.Fatalf("git commit count = %q, want 1", got)
	}
	if err := biz.deliverRuntimeTerminal(ctx, updated); err != nil {
		t.Fatalf("deliver successor terminal: %v", err)
	}
	terminalRun, err := runs.GetByWorkspaceID(ctx, wsID, succRunID)
	if err != nil || terminalRun.State != common.RunStateCompleted || terminalRun.TerminalResultID == "" {
		t.Fatalf("terminal run = %+v err=%v", terminalRun, err)
	}
	terminalResult, err := results.Get(ctx, terminalRun.TerminalResultID)
	if err != nil || terminalResult.State != common.ResultStateAccepted || terminalResult.RuntimeCloseout == nil {
		t.Fatalf("terminal result = %+v err=%v", terminalResult, err)
	}
	wsAfter, err := workspaces.Get(ctx, wsID)
	if err != nil || wsAfter.ActiveRunID != "" {
		t.Fatalf("workspace after 3-ACK = %+v err=%v", wsAfter, err)
	}
}

func TestRuntimeGitWriteCompletionIgnoresUnrelatedRejectedValidation(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}
	ctx := context.Background()
	hub := magicevent.NewHub(64)
	t.Cleanup(func() { hub.Terminate(ctx) })

	const (
		wsID  = common.WorkspaceID("ws-git-with-prior-rejection")
		runID = common.RunID("run-git-prior-rejection")
	)
	root := t.TempDir()
	deliverable, internalDir := filepath.Join(root, "workspace"), filepath.Join(root, "internal")
	for _, dir := range []string{deliverable, internalDir} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	bootstrap := runtimeValidationPlusGitClosureBootstrap()
	// Default native preparation writes an inconclusive stub so cwi-2 first fails
	// with validation_workspace_behavior_unobserved (persisting a real Rejected
	// validation fact), then supplements an assertion input and passes.
	runtimeTestPrepareNativeValidationThroughOwners(t, bootstrap, deliverable)
	if err := os.WriteFile(filepath.Join(deliverable, "subject.go"), []byte("package fixture\nfunc DeliveredValue() int { return 2 }\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	runs := filerepository.NewRunRepository(filepath.Join(root, "runs.json"))
	workspaces := filerepository.NewWorkspaceRepository(filepath.Join(root, "workspaces.json"))
	results := filerepository.NewResultRepository(filepath.Join(root, "results.json"))

	bootCopy := bootstrap.Clone()
	if err := runs.Create(ctx, &runmodel.Run{
		ID: runID, WorkspaceID: wsID,
		GoalID: bootCopy.Definition.GoalID, DoDID: bootCopy.Definition.DoDID,
		DefinitionRevision: bootCopy.Definition.Revision, StartupInputHash: bootCopy.Definition.StartupInputHash,
		RuntimeBootstrap: &bootCopy, ReconciliationScope: runtimecontract.RuntimeCWIReconciliationScopeCurrentRun,
		State: common.RunStateActive,
	}); err != nil {
		t.Fatal(err)
	}
	if err := workspaces.Create(ctx, runtimeWorkspaceForPersistedRunTest(t, ctx, runs, wsID, runID, deliverable, internalDir)); err != nil {
		t.Fatal(err)
	}

	biz := startRealFileShellGitHarness(t, ctx, hub, root, runs, workspaces, results)

	var addition runtimecontract.RuntimeValidationInputAddition
	llm := magicevent.NewSimpleObserver(runtimecontract.RuntimeModuleLLM, hub)
	if err := llm.Subscribe(llmevents.TopicRequestRuntimeCandidate, func(event magicevent.Event, result magicevent.Result) {
		command := event.Data().(llmevents.RequestRuntimeCandidateCommand)
		if command.DocumentKind == runtimecontract.RuntimeProviderDocumentSemanticPlan {
			for _, obligation := range command.SemanticManifest.ProofObligations {
				if obligation.ValidationFailureRepair != nil {
					addition = obligation.ValidationFailureRepair.InputAddition
				}
			}
			resp, err := runtimeValidationPlusGitSemanticResult(command)
			if err != nil {
				t.Error(err)
				return
			}
			result.Set(resp, nil)
			return
		}
		cid := command.Decision.Focus.CoverageWorkItemIDs[0]
		if cid == "cwi-2" && command.Decision.State == runtimecontract.ConvergenceStateNeedStateChange {
			content := fmt.Sprintf("package workorch_validation\nimport (\"testing\"; subject \"example.com/workorch-runtime-native-fixture\")\nfunc %s(t *testing.T) { const expected = 4; type response struct { value int }; read := func() response { return response{subject.DeliveredValue()} }; if read().value != expected { t.Fatal(\"wrong delivered behavior\") } }\n", addition.NativeCheckRef)
			candidate := runtimecontract.RuntimeCandidate{StateChange: &runtimecontract.StateChangeCandidate{Operations: []runtimecontract.StateChangingOperation{{
				Operation: runtimecontract.RuntimeOperation{
					ID: "create-input-addition", Kind: runtimecontract.StepKindFileWrite,
					CoverageWorkItemIDs: []common.CoverageWorkItemID{cid}, TargetRefs: []string{addition.TargetRef},
					Parameters: []runtimecontract.OperationParameter{{Name: "content", String: &content}},
				},
			}}}}
			result.Set(runtimeCandidateResultForTest(t, command, candidate), nil)
			return
		}
		if cid == "cwi-git" && command.Decision.State == runtimecontract.ConvergenceStateNeedStateChange {
			result.Set(assertAndBuildGitWriteWireResponse(t, command), nil)
			return
		}
		result.Set(scriptedCarryoverCandidateResponse(t, command), nil)
	}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { llm.Unsubscribe(llmevents.TopicRequestRuntimeCandidate) })

	completed, err := biz.driveRuntime(ctx, orchestratorevents.DriveRuntimeCommand{WorkspaceID: wsID, RunID: runID})
	if err != nil || completed.State != runtimecontract.ConvergenceStateComplete {
		loaded, _ := biz.loadRuntime(ctx, wsID, runID)
		t.Fatalf("driveRuntime with unrelated prior rejection = (state=%s, err=%v) terminal=%+v failure=%+v",
			completed.State, err, loaded.Decision.Terminal, loaded.Facts.Failure)
	}
	loaded, err := biz.loadRuntime(ctx, wsID, runID)
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded.Facts.Evidence.Rejected) == 0 {
		t.Fatal("expected genuine rejected validation fact on prior focus")
	}
	if err := loaded.Validate(); err != nil {
		t.Fatalf("persisted aggregate with prior rejected validation and targetless git/write dispatches failed Validate: %v", err)
	}
	if err := biz.deliverRuntimeTerminal(ctx, loaded); err != nil {
		t.Fatalf("deliver terminal: %v", err)
	}
	terminalRun, err := runs.GetByWorkspaceID(ctx, wsID, runID)
	if err != nil || terminalRun.State != common.RunStateCompleted || terminalRun.TerminalResultID == "" {
		t.Fatalf("terminal run = %+v err=%v", terminalRun, err)
	}
	terminalResult, err := results.Get(ctx, terminalRun.TerminalResultID)
	if err != nil || terminalResult.State != common.ResultStateAccepted {
		t.Fatalf("terminal result = %+v err=%v", terminalResult, err)
	}
	wsAfter, err := workspaces.Get(ctx, wsID)
	if err != nil || wsAfter.ActiveRunID != "" {
		t.Fatalf("workspace after 3-ACK = %+v err=%v", wsAfter, err)
	}
}
