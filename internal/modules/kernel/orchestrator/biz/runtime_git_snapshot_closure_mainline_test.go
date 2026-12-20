package orchestrator

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	magicevent "github.com/muidea/magicCommon/event"
	magictask "github.com/muidea/magicCommon/task"
	filemodule "github.com/muidea/workorch/internal/modules/blocks/file"
	filebiz "github.com/muidea/workorch/internal/modules/blocks/file/biz"
	gitmodule "github.com/muidea/workorch/internal/modules/blocks/git"
	gitbiz "github.com/muidea/workorch/internal/modules/blocks/git/biz"
	llmevents "github.com/muidea/workorch/internal/modules/blocks/llm/pkg/events"
	resultmodule "github.com/muidea/workorch/internal/modules/blocks/result"
	resultbiz "github.com/muidea/workorch/internal/modules/blocks/result/biz"
	runmodule "github.com/muidea/workorch/internal/modules/blocks/run"
	runevents "github.com/muidea/workorch/internal/modules/blocks/run/pkg/events"
	runmodel "github.com/muidea/workorch/internal/modules/blocks/run/pkg/models"
	shellmodule "github.com/muidea/workorch/internal/modules/blocks/shell"
	shellbiz "github.com/muidea/workorch/internal/modules/blocks/shell/biz"
	shellcommon "github.com/muidea/workorch/internal/modules/blocks/shell/pkg/common"
	runtime "github.com/muidea/workorch/internal/modules/kernel/orchestrator/biz/runtime"
	orchestratorevents "github.com/muidea/workorch/internal/modules/kernel/orchestrator/pkg/events"
	workspacemodule "github.com/muidea/workorch/internal/modules/kernel/workspace"
	"github.com/muidea/workorch/internal/pkg/common"
	filerepository "github.com/muidea/workorch/internal/pkg/repository/file"
	"github.com/muidea/workorch/internal/pkg/repository/memory"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

func startRealFileShellGitHarnessWithRunBackground(
	t *testing.T,
	ctx context.Context,
	hub magicevent.Hub,
	root string,
	runs *filerepository.RunRepository,
	workspaces *filerepository.WorkspaceRepository,
	results *filerepository.ResultRepository,
) *Biz {
	t.Helper()
	bg := magictask.NewBackgroundRoutine(8)
	t.Cleanup(func() { _ = bg.Shutdown(context.Background()) })

	runDeps := runOwnerTestDependencies(runs, nil, nil, hub)
	runDeps.BackgroundRoutine = bg
	runOwner := runmodule.New()
	if err := runOwner.Configure(runDeps); err != nil {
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

func runtimeGitSnapshotClosureBootstrap() runtimecontract.RuntimeBootstrap {
	bootstrap := runtimeValidationPlusGitClosureBootstrap()
	bootstrap.Definition.Revision = "def-git-snapshot-closure-v1"
	if len(bootstrap.Activation.EvidencePolicies) > 0 {
		bootstrap.Activation.EvidencePolicies[0].RecipeAdapterRef = shellcommon.ValidationRecipeAdapterProjectConjunction
		bootstrap.Activation.EvidencePolicies[0].RecipeInputReviewProtocolRef = runtimecontract.RuntimeValidationInputReviewProtocol
	}
	for i := range bootstrap.CoverageItems {
		if bootstrap.CoverageItems[i].ID == "cwi-2" {
			bootstrap.CoverageItems[i].SourceScope = "dodItem"
			bootstrap.CoverageItems[i].SourceID = "cwi-2"
		}
		if bootstrap.CoverageItems[i].ID == "cwi-git" {
			bootstrap.CoverageItems[i].SourceScope = "deliverable"
			bootstrap.CoverageItems[i].SourceID = "cwi-git"
		}
	}
	rule := runtimecontract.RuntimeLineageAssertionRule{
		Ref:                   "original-final-owner-snapshot",
		Kind:                  runtimecontract.RuntimeLineageTerminalOwnerSnapshot,
		ConsumptionPoint:      runtimecontract.RuntimeProofPhasePostTerminalDelivery,
		TerminalContractRef:   runtimecontract.RuntimeTerminalSnapshotProofContract,
		OwnerModuleID:         runtimecontract.RuntimeModuleGit,
		OperationKind:         runtimecontract.StepKindGitWrite,
		OperationVariantID:    "commit",
		RequiredEffectScope:   runtimecontract.RuntimeEffectWorkspaceDurable,
		ReceiptSourceScope:    "deliverable",
		ReceiptSourceID:       "cwi-git",
		ValidationSourceScope: "dodItem",
		ValidationSourceID:    "cwi-2",
	}
	for i := range bootstrap.Activation.ExecutionContract.ProfileContracts[0].EvidenceRequirements {
		if bootstrap.Activation.ExecutionContract.ProfileContracts[0].EvidenceRequirements[i].ID == "cwi-2" {
			bootstrap.Activation.ExecutionContract.ProfileContracts[0].EvidenceRequirements[i].LineageAssertions = []runtimecontract.RuntimeLineageAssertionRule{rule}
		}
	}
	for i := range bootstrap.DefinitionFocuses {
		for _, id := range bootstrap.DefinitionFocuses[i].CoverageWorkItemIDs {
			if id == "cwi-2" {
				bootstrap.DefinitionFocuses[i].LineageAssertions = []runtimecontract.RuntimeLineageAssertionRule{rule}
			}
		}
	}
	return runtimeTestBootstrapWithBindings(bootstrap)
}

func runtimeGitSnapshotClosureSemanticResult(command llmevents.RequestRuntimeCandidateCommand) (llmevents.RequestRuntimeCandidateResult, error) {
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
		for i := range document.Proposals {
			proposal := &document.Proposals[i]
			binding, found := runtimecontract.RuntimeSemanticValidationInputReviewBinding(*proposal, command.SemanticManifest.OwnerCatalogs)
			if !found {
				continue
			}
			var targets []string
			for _, f := range binding.InputReview.Files {
				targets = append(targets, f.TargetRef)
			}
			review := &runtimecontract.RuntimeValidationInputReview{SubjectHash: binding.InputReview.Hash}
			for _, check := range binding.RequiredCheckRefs {
				criterion := "Confirm the delivered binary behavior matches the sealed acceptance criteria."
				for _, coverage := range command.SemanticManifest.CoverageItems {
					if coverage.ID == proposal.CoverageWorkItemID {
						if coverage.TargetText != "" {
							criterion = coverage.TargetText
						}
						for _, source := range coverage.SourceObligationChecks {
							if source.CheckRef == check && source.Criterion != "" {
								criterion = source.Criterion
							}
						}
					}
				}
				review.Checks = append(review.Checks, runtimecontract.RuntimeValidationInputCheckReview{
					RequiredCheckRef: check,
					Conclusion:       runtimecontract.RuntimeValidationInputConsistent,
					Reason:           "Confirm the delivered binary behavior matches the sealed acceptance criteria.",
					InputTargetRefs:  targets,
					Obligations: []runtimecontract.RuntimeValidationInputObligationReview{{
						CriterionText:     criterion,
						Finding:           runtimecontract.RuntimeValidationInputCovered,
						Reason:            "Reviewed input test verifies the requirement against workspace source.",
						InputTargetRefs:   targets,
						ProofConsumerRefs: runtimecontract.RuntimeValidationProofConsumerRefs(*binding.InputReview),
					}},
				})
			}
			proposal.ValidationInputReview = review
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

// buildGitWriteCandidateFromContext builds git/write operations exclusively from
// PendingTargetRefs projected into command.CandidateContext.Resources.CapabilityStates.
// It never walks or inspects the host workspace directory directly.
func buildGitWriteCandidateFromContext(
	t *testing.T,
	command llmevents.RequestRuntimeCandidateCommand,
	omitLastPending bool,
) llmevents.RequestRuntimeCandidateResult {
	t.Helper()
	var pendingPaths []string
	for _, cs := range command.CandidateContext.Resources.CapabilityStates {
		if cs.OwnerModuleID == runtimecontract.RuntimeModuleGit {
			pendingPaths = append(pendingPaths, cs.PendingTargetRefs...)
		}
	}
	if len(pendingPaths) == 0 {
		t.Fatalf("expected non-empty Git PendingTargetRefs in CandidateContext.Resources.CapabilityStates")
	}
	pathspecs := append([]string(nil), pendingPaths...)
	if omitLastPending && len(pathspecs) > 1 {
		pathspecs = pathspecs[:len(pathspecs)-1]
	}
	operations := make([]any, 0, len(command.Decision.RequiredOutput.RequiredOperationSequence))
	for _, req := range command.Decision.RequiredOutput.RequiredOperationSequence {
		switch req.RequirementID {
		case "repo-init":
			operations = append(operations, map[string]any{"requiredOperationRef": "repo-init"})
		case "stage-changes":
			operations = append(operations, map[string]any{
				"requiredOperationRef": "stage-changes",
				"targetRefs":           []string{"workspace-repository"},
				"parameters":           []any{map[string]any{"name": "pathspecs", "stringList": pathspecs}},
			})
		case "create-commit":
			operations = append(operations, map[string]any{
				"requiredOperationRef": "create-commit",
				"parameters":           []any{map[string]any{"name": "message", "string": "snapshot delivered workspace artifacts"}},
			})
		default:
			t.Fatalf("unexpected requiredOperationRef %q in git sequence", req.RequirementID)
		}
	}
	if len(operations) == 0 {
		t.Fatalf("expected non-empty RequiredOperationSequence for git candidate")
	}
	rawPayload, err := json.Marshal(map[string]any{"operations": operations})
	if err != nil {
		t.Fatalf("Marshal git candidate payload: %v", err)
	}
	if _, decErr := runtimecontract.DecodeRuntimeCandidatePayloadWithManifest(command.CandidateManifest, rawPayload); decErr != nil {
		t.Fatalf("DecodeRuntimeCandidatePayloadWithManifest: %v", decErr)
	}
	return runtimeProviderResultWithAuditForTest(command, llmevents.RequestRuntimeCandidateResult{
		Transaction:          command.Transaction,
		DocumentKind:         command.DocumentKind,
		RequestIdentity:      command.RequestIdentity,
		ExpectedDocumentHash: runtimeExpectedDocumentHash(command.ExpectedDocument),
		DocumentOutcome:      runtimeCompleteDocumentOutcome(command.ExpectedDocument, rawPayload),
	})
}

func TestRuntimeGitSnapshotClosureMainline(t *testing.T) {
	t.Run("IncompleteStageRejectedZeroCommitsAndCleanPendingTargetClosure", func(t *testing.T) {
		ctx := context.Background()
		hub := magicevent.NewHub(64)
		t.Cleanup(func() { hub.Terminate(ctx) })

		const (
			wsID     = common.WorkspaceID("ws-git-snapshot-closure-a")
			failRun  = common.RunID("run-git-snapshot-closure-a-incomplete")
			cleanRun = common.RunID("run-git-snapshot-closure-a-clean")
		)
		root := t.TempDir()
		deliverable, internalDir := filepath.Join(root, "workspace"), filepath.Join(root, "internal")
		for _, dir := range []string{deliverable, internalDir} {
			if err := os.MkdirAll(dir, 0o755); err != nil {
				t.Fatal(err)
			}
		}

		bootstrap := runtimeGitSnapshotClosureBootstrap()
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
		if err := os.MkdirAll(filepath.Join(deliverable, "cmd"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(deliverable, "cmd", "main.go"), []byte("package main\nfunc main() {}\n"), 0o644); err != nil {
			t.Fatal(err)
		}

		runs := filerepository.NewRunRepository(filepath.Join(root, "runs.json"))
		workspaces := filerepository.NewWorkspaceRepository(filepath.Join(root, "workspaces.json"))
		results := filerepository.NewResultRepository(filepath.Join(root, "results.json"))

		bootFail := bootstrap.Clone()
		if err := runs.Create(ctx, &runmodel.Run{
			ID: failRun, WorkspaceID: wsID,
			GoalID: bootFail.Definition.GoalID, DoDID: bootFail.Definition.DoDID,
			DefinitionRevision: bootFail.Definition.Revision, StartupInputHash: bootFail.Definition.StartupInputHash,
			Lineage:          runmodel.RunLineage{LineageState: runmodel.RunLineageStateActive},
			RuntimeBootstrap: &bootFail, ReconciliationScope: runtimecontract.RuntimeCWIReconciliationScopeCurrentRun,
			State: common.RunStateActive,
		}); err != nil {
			t.Fatal(err)
		}
		if err := workspaces.Create(ctx, runtimeWorkspaceForPersistedRunTest(t, ctx, runs, wsID, failRun, deliverable, internalDir)); err != nil {
			t.Fatal(err)
		}

		biz := startRealFileShellGitHarnessWithRunBackground(t, ctx, hub, root, runs, workspaces, results)

		var omitLastPending bool
		llmObs := magicevent.NewSimpleObserver(runtimecontract.RuntimeModuleLLM, hub)
		if err := llmObs.Subscribe(llmevents.TopicRequestRuntimeCandidate, func(event magicevent.Event, result magicevent.Result) {
			command := event.Data().(llmevents.RequestRuntimeCandidateCommand)
			if command.DocumentKind == runtimecontract.RuntimeProviderDocumentSemanticPlan {
				resp, err := runtimeGitSnapshotClosureSemanticResult(command)
				if err != nil {
					t.Error(err)
					return
				}
				result.Set(resp, nil)
				return
			}
			if command.Decision.State == runtimecontract.ConvergenceStateNeedStateChange &&
				len(command.Decision.Focus.CoverageWorkItemIDs) == 1 &&
				command.Decision.Focus.CoverageWorkItemIDs[0] == "cwi-git" {
				result.Set(buildGitWriteCandidateFromContext(t, command, omitLastPending), nil)
				return
			}
			result.Set(scriptedCarryoverCandidateResponse(t, command), nil)
		}); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { llmObs.Unsubscribe(llmevents.TopicRequestRuntimeCandidate) })

		// Part 1: Incomplete stage-changes is rejected at blocks/git feasibility (zero commits, fails closed).
		omitLastPending = true
		driveFailRes, err := biz.driveRuntime(ctx, orchestratorevents.DriveRuntimeCommand{WorkspaceID: wsID, RunID: failRun})
		if err != nil {
			t.Fatalf("driveRuntime(incomplete): %v", err)
		}
		loadedFail, err := biz.loadRuntime(ctx, wsID, failRun)
		if err != nil {
			t.Fatal(err)
		}
		if driveFailRes.State != runtimecontract.ConvergenceStateFailed ||
			loadedFail.Decision.Terminal == nil ||
			loadedFail.Decision.Terminal.Code != "equivalent_authority_no_progress" ||
			loadedFail.Facts.Failure == nil ||
			loadedFail.Facts.Failure.OriginalDiagnostic == nil ||
			loadedFail.Facts.Failure.OriginalDiagnostic.OriginalCode != "git_stage_changes_incomplete" {
			t.Fatalf("expected fail-closed git_stage_changes_incomplete, got state=%s terminal=%+v failure=%+v",
				driveFailRes.State, loadedFail.Decision.Terminal, loadedFail.Facts.Failure)
		}
		if _, statErr := os.Stat(filepath.Join(deliverable, ".git")); !os.IsNotExist(statErr) {
			t.Fatalf("expected zero git commits / uninitialized repo after feasibility rejection, stat(.git)=%v", statErr)
		}
		if err := biz.deliverRuntimeTerminal(ctx, loadedFail); err != nil {
			t.Fatalf("deliver failed Run terminal: %v", err)
		}
		persistedFail, err := runs.GetByWorkspaceID(ctx, wsID, failRun)
		if err != nil || persistedFail.State != common.RunStateFailed || persistedFail.TerminalResultID == "" {
			t.Fatalf("persistedFail = %+v err=%v", persistedFail, err)
		}

		// Part 2: Successor carryover Run consumes complete PendingTargetRefs from C3 and finishes sealed complete.
		if err := os.WriteFile(filepath.Join(deliverable, "subject.go"), []byte("package fixture\nfunc DeliveredValue() int { return 2 }\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		bootClean := bootstrap.Clone()
		if err := runs.Create(ctx, &runmodel.Run{
			ID: cleanRun, WorkspaceID: wsID,
			GoalID: bootClean.Definition.GoalID, DoDID: bootClean.Definition.DoDID,
			DefinitionRevision: bootClean.Definition.Revision, StartupInputHash: bootClean.Definition.StartupInputHash,
			Lineage:             runmodel.RunLineage{PredecessorRunID: failRun, PredecessorResultID: persistedFail.TerminalResultID, LineageState: runmodel.RunLineageStateActive},
			RuntimeBootstrap:    &bootClean,
			ReconciliationScope: runtimecontract.RuntimeCWIReconciliationScopeWorkspaceFull,
			State:               common.RunStateActive,
		}); err != nil {
			t.Fatal(err)
		}
		currWS, err := workspaces.Get(ctx, wsID)
		if err != nil {
			t.Fatal(err)
		}
		nextWS := runtimeWorkspaceForPersistedRunTest(t, ctx, runs, wsID, cleanRun, deliverable, internalDir)
		nextWS.Revision = currWS.Revision
		if err := workspaces.CompareAndSwap(ctx, nextWS, currWS.Revision); err != nil {
			t.Fatal(err)
		}

		omitLastPending = false
		driveRes, err := biz.driveRuntime(ctx, orchestratorevents.DriveRuntimeCommand{WorkspaceID: wsID, RunID: cleanRun})
		if err != nil || driveRes.State != runtimecontract.ConvergenceStateComplete {
			loaded, _ := biz.loadRuntime(ctx, wsID, cleanRun)
			t.Fatalf("cleanRun driveRuntime = (state=%s, err=%v) terminal=%+v failure=%+v carryover=%+v",
				driveRes.State, err, loaded.Decision.Terminal, loaded.Facts.Failure, loaded.PredecessorCarryover)
		}
		loaded, err := biz.loadRuntime(ctx, wsID, cleanRun)
		if err != nil {
			t.Fatal(err)
		}
		if err := biz.deliverRuntimeTerminal(ctx, loaded); err != nil {
			t.Fatalf("deliverRuntimeTerminal(cleanRun): %v", err)
		}
		sealedAgg, err := biz.loadRuntime(ctx, wsID, cleanRun)
		if err != nil {
			t.Fatal(err)
		}
		if sealedAgg.TerminalMaterialSeal == nil || len(sealedAgg.DeliveryAcknowledgements) != 3 {
			t.Fatalf("expected sealed material + 3 ACKs, got seal=%v acks=%d", sealedAgg.TerminalMaterialSeal != nil, len(sealedAgg.DeliveryAcknowledgements))
		}
		assertRuntimeTerminalSnapshotProof(t, runtimeStateRecordFromAggregate(sealedAgg), deliverable)

		persistedRun, err := runs.GetByWorkspaceID(ctx, wsID, cleanRun)
		if err != nil || persistedRun.State != common.RunStateCompleted || persistedRun.TerminalResultID == "" {
			t.Fatalf("persistedRun = %+v err=%v", persistedRun, err)
		}
		persistedRes, err := results.Get(ctx, persistedRun.TerminalResultID)
		if err != nil || persistedRes.State != common.ResultStateAccepted || persistedRes.RuntimeCloseout == nil || len(persistedRes.RuntimeCloseout.TerminalSnapshotProofs) == 0 {
			t.Fatalf("persistedRes = %+v err=%v", persistedRes, err)
		}
		wsAfter, err := workspaces.Get(ctx, wsID)
		if err != nil || wsAfter.ActiveRunID != "" {
			t.Fatalf("wsAfter = %+v err=%v", wsAfter, err)
		}
		if status := strings.TrimSpace(runtimeGitOutput(t, deliverable, "status", "--porcelain")); status != "" {
			t.Fatalf("expected clean git status after commit, got:\n%s", status)
		}
	})

	t.Run("ExternalDirtyBlocksDeliveryAndExplicitRestartSupersedesToCleanSuccessor", func(t *testing.T) {
		ctx := context.Background()
		hub := magicevent.NewHub(64)
		t.Cleanup(func() { hub.Terminate(ctx) })

		const (
			wsID       = common.WorkspaceID("ws-git-snapshot-closure-b")
			run1ID     = common.RunID("run-git-snapshot-closure-b-1")
			reqRestart = "restart-after-blocked-terminal"
		)
		root := t.TempDir()
		deliverable, internalDir := filepath.Join(root, "workspace"), filepath.Join(root, "internal")
		for _, dir := range []string{deliverable, internalDir} {
			if err := os.MkdirAll(dir, 0o755); err != nil {
				t.Fatal(err)
			}
		}

		bootstrap := runtimeGitSnapshotClosureBootstrap()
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

		boot := bootstrap.Clone()
		if err := runs.Create(ctx, &runmodel.Run{
			ID: run1ID, WorkspaceID: wsID,
			GoalID: boot.Definition.GoalID, DoDID: boot.Definition.DoDID,
			DefinitionRevision: boot.Definition.Revision, StartupInputHash: boot.Definition.StartupInputHash,
			Lineage:          runmodel.RunLineage{LineageState: runmodel.RunLineageStateActive},
			RuntimeBootstrap: &boot, ReconciliationScope: runtimecontract.RuntimeCWIReconciliationScopeCurrentRun,
			State: common.RunStateActive,
		}); err != nil {
			t.Fatal(err)
		}
		if err := workspaces.Create(ctx, runtimeWorkspaceForPersistedRunTest(t, ctx, runs, wsID, run1ID, deliverable, internalDir)); err != nil {
			t.Fatal(err)
		}

		biz := startRealFileShellGitHarnessWithRunBackground(t, ctx, hub, root, runs, workspaces, results)

		// Subscribe orchestrator termination request handler so real blocks/run restart reaches orchestrator.
		termObs := magicevent.NewSimpleObserver(ModuleID, hub)
		if err := termObs.Subscribe(orchestratorevents.TopicOrchestratorRequestRuntimeTermination, biz.handleRuntimeTerminationRequest); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { termObs.Unsubscribe(orchestratorevents.TopicOrchestratorRequestRuntimeTermination) })

		var (
			obsMu        sync.Mutex
			observations []orchestratorevents.RuntimeDriveObservedData
		)
		obsSignal := make(chan struct{}, 1)
		driveObs := magicevent.NewSimpleObserverWithMatchID("test-drive-observer", orchestratorevents.NotificationDestination, hub)
		if err := driveObs.Subscribe(orchestratorevents.TopicOrchestratorRuntimeDriveObserved, func(event magicevent.Event, result magicevent.Result) {
			if data, ok := event.Data().(orchestratorevents.RuntimeDriveObservedData); ok {
				obsMu.Lock()
				observations = append(observations, data)
				obsMu.Unlock()
				select {
				case obsSignal <- struct{}{}:
				default:
				}
			}
			if result != nil {
				result.Set(nil, nil)
			}
		}); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { driveObs.Unsubscribe(orchestratorevents.TopicOrchestratorRuntimeDriveObserved) })

		llmObs := magicevent.NewSimpleObserver(runtimecontract.RuntimeModuleLLM, hub)
		if err := llmObs.Subscribe(llmevents.TopicRequestRuntimeCandidate, func(event magicevent.Event, result magicevent.Result) {
			command := event.Data().(llmevents.RequestRuntimeCandidateCommand)
			if command.DocumentKind == runtimecontract.RuntimeProviderDocumentSemanticPlan {
				resp, err := runtimeGitSnapshotClosureSemanticResult(command)
				if err != nil {
					t.Error(err)
					return
				}
				result.Set(resp, nil)
				return
			}
			if command.Decision.State == runtimecontract.ConvergenceStateNeedStateChange &&
				len(command.Decision.Focus.CoverageWorkItemIDs) == 1 &&
				command.Decision.Focus.CoverageWorkItemIDs[0] == "cwi-git" {
				result.Set(buildGitWriteCandidateFromContext(t, command, false), nil)
				return
			}
			result.Set(scriptedCarryoverCandidateResponse(t, command), nil)
		}); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { llmObs.Unsubscribe(llmevents.TopicRequestRuntimeCandidate) })

		// 1. Drive Run 1 to unsealed ConvergenceStateComplete.
		driveRes1, err := biz.driveRuntime(ctx, orchestratorevents.DriveRuntimeCommand{WorkspaceID: wsID, RunID: run1ID})
		if err != nil || driveRes1.State != runtimecontract.ConvergenceStateComplete {
			loaded, _ := biz.loadRuntime(ctx, wsID, run1ID)
			t.Fatalf("Run 1 driveRuntime = (state=%s, err=%v) terminal=%+v", driveRes1.State, err, loaded.Decision.Terminal)
		}

		// 2. Introduce an untracked file after SM-2 complete and before SM-4 delivery.
		if err := os.WriteFile(filepath.Join(deliverable, "external_dirty.txt"), []byte("uncommitted mutation after complete\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		loaded1, err := biz.loadRuntime(ctx, wsID, run1ID)
		if err != nil {
			t.Fatal(err)
		}
		deliveryErr := biz.deliverRuntimeTerminal(ctx, loaded1)
		if deliveryErr == nil {
			t.Fatal("expected SM-4 terminal delivery to fail on externally dirty git worktree")
		}
		retry, handled := biz.handleScheduledRuntimeDriveFailure(
			ctx,
			scheduledRuntimeDriveRequest{workspaceID: wsID, runID: run1ID, source: "test-dirty-after-complete"},
			deliveryErr,
		)
		if !handled || retry != nil {
			t.Fatalf("handleScheduledRuntimeDriveFailure = (retry=%+v, handled=%t), want handled=true retry=nil", retry, handled)
		}

		var snapshotObs []orchestratorevents.RuntimeDriveObservedData
		var blockedCount, pendingCount int
		deadline := time.After(2 * time.Second)
		for {
			obsMu.Lock()
			snapshotObs = append([]orchestratorevents.RuntimeDriveObservedData(nil), observations...)
			obsMu.Unlock()
			blockedCount, pendingCount = 0, 0
			for _, item := range snapshotObs {
				if item.RunID != run1ID {
					continue
				}
				switch item.Kind {
				case orchestratorevents.RuntimeDriveObservationTerminalDeliveryBlocked:
					blockedCount++
				case orchestratorevents.RuntimeDriveObservationDeliveryPending:
					pendingCount++
				}
			}
			if blockedCount > 0 {
				break
			}
			select {
			case <-obsSignal:
			case <-deadline:
				t.Fatalf("timed out waiting for TerminalDeliveryBlocked observation: all=%+v", snapshotObs)
			}
		}
		if blockedCount != 1 || pendingCount != 0 {
			t.Fatalf("Run 1 observations: blocked=%d pending=%d (want 1 blocked, 0 pending); all=%+v", blockedCount, pendingCount, snapshotObs)
		}

		blockedAgg, err := biz.loadRuntime(ctx, wsID, run1ID)
		if err != nil {
			t.Fatal(err)
		}
		if blockedAgg.Facts.Recovery.TerminalDeliveryAttempts != 0 ||
			blockedAgg.DriveLease != nil ||
			blockedAgg.Decision.State != runtimecontract.ConvergenceStateComplete ||
			blockedAgg.TerminalMaterialSeal != nil ||
			len(blockedAgg.DeliveryAcknowledgements) != 0 {
			t.Fatalf("blocked Run 1 state drifted unexpectedly: attempts=%d lease=%+v state=%s seal=%v acks=%d",
				blockedAgg.Facts.Recovery.TerminalDeliveryAttempts, blockedAgg.DriveLease, blockedAgg.Decision.State,
				blockedAgg.TerminalMaterialSeal != nil, len(blockedAgg.DeliveryAcknowledgements))
		}

		// 3. Explicit operator restart falls back to administrative supersession on unsealed complete Run 1.
		restartBoot := bootstrap.Clone()
		restartCmd := runevents.WorkspaceExecutionIntentCommand{
			WorkspaceID:        wsID,
			RequestID:          reqRestart,
			Kind:               runtimecontract.RuntimeExecutionIntentRestart,
			GoalID:             restartBoot.Definition.GoalID,
			DoDID:              restartBoot.Definition.DoDID,
			DefinitionRevision: restartBoot.Definition.Revision,
			StartupInputHash:   restartBoot.Definition.StartupInputHash,
			Bootstrap:          &restartBoot,
		}
		restartResp := hub.Send(magicevent.NewEventWithContext(
			runevents.TopicRunCommandWorkspaceExecutionIntent,
			workspacemodule.ModuleID,
			runevents.CommandDestination,
			magicevent.NewHeader(),
			ctx,
			restartCmd,
		))
		if restartResp == nil || restartResp.Error() != nil {
			t.Fatalf("WorkspaceExecutionIntent(restart) err = %v", restartResp)
		}
		restartData, dataErr := restartResp.Get()
		if dataErr != nil {
			t.Fatalf("WorkspaceExecutionIntent(restart) Get err = %v", dataErr)
		}
		intentRes, ok := restartData.(runevents.WorkspaceExecutionIntentResult)
		if !ok ||
			intentRes.RunID != run1ID ||
			intentRes.Outcome != runtimecontract.RuntimeExecutionIntentReplacementPending ||
			intentRes.Reason != runtimecontract.RuntimeExecutionIntentReasonPredecessorSupersedeRequested {
			t.Fatalf("unexpected restart result = %+v", intentRes)
		}

		// Wait for Run-owner replacement recovery to terminate Run 1 via
		// SupersedesUnsealedConvergence=true, finish 3 ACKs, and materialize Run 2.
		var persistedRun1 *runmodel.Run
		recoveryDeadline := time.Now().Add(5 * time.Second)
		for {
			stored, loadErr := runs.GetByWorkspaceID(ctx, wsID, run1ID)
			if loadErr == nil && stored.State == common.RunStateSuperseded &&
				stored.ReplacementIntent != nil && stored.ReplacementIntent.State == runmodel.ReplacementIntentCompleted &&
				stored.Lineage.SuccessorRunID != "" {
				persistedRun1 = stored
				break
			}
			if time.Now().After(recoveryDeadline) {
				t.Fatalf("timed out waiting for Run 1 replacement settlement: run1=%+v err=%v", stored, loadErr)
			}
			time.Sleep(5 * time.Millisecond)
		}
		run2ID := persistedRun1.Lineage.SuccessorRunID

		supersededAgg, err := biz.loadRuntime(ctx, wsID, run1ID)
		if err != nil {
			t.Fatal(err)
		}
		if supersededAgg.Termination == nil ||
			!supersededAgg.Termination.SupersedesUnsealedConvergence ||
			supersededAgg.Termination.Kind != runtimecontract.RuntimeTerminationSuperseded ||
			supersededAgg.TerminalMaterialSeal == nil ||
			supersededAgg.TerminalMaterialSeal.Identity.Outcome.Kind != runtimecontract.TerminalOutcomeKindSuperseded ||
			len(supersededAgg.DeliveryAcknowledgements) != 3 {
			t.Fatalf("superseded Run 1 state = term=%+v seal=%+v acks=%d",
				supersededAgg.Termination, supersededAgg.TerminalMaterialSeal, len(supersededAgg.DeliveryAcknowledgements))
		}
		if supersededAgg.TerminalMaterialSeal.Material.RuntimeCloseout == nil ||
			supersededAgg.TerminalMaterialSeal.Material.RuntimeCloseout.FailureCode == "coverage_satisfied" ||
			supersededAgg.TerminalMaterialSeal.Material.RuntimeCloseout.FailureCode != string(runtimecontract.RuntimeTerminationSuperseded) {
			t.Fatalf("superseded closeout FailureCode = %+v", supersededAgg.TerminalMaterialSeal.Material.RuntimeCloseout)
		}
		if persistedRun1.TerminalResultID == "" {
			t.Fatalf("persisted Run 1 missing TerminalResultID: %+v", persistedRun1)
		}

		// 4. Activate successor Run 2 if still pending (replay same restart intent), then drive to clean completion.
		persistedRun2, err := runs.GetByWorkspaceID(ctx, wsID, run2ID)
		if err != nil {
			t.Fatal(err)
		}
		if persistedRun2.State == common.RunStatePending {
			replayResp := hub.Send(magicevent.NewEventWithContext(
				runevents.TopicRunCommandWorkspaceExecutionIntent,
				workspacemodule.ModuleID,
				runevents.CommandDestination,
				magicevent.NewHeader(),
				ctx,
				restartCmd,
			))
			if replayResp == nil || replayResp.Error() != nil {
				t.Fatalf("activate pending successor Run 2 err = %v", replayResp)
			}
		}

		driveRes2, err := biz.driveRuntime(ctx, orchestratorevents.DriveRuntimeCommand{WorkspaceID: wsID, RunID: run2ID})
		if err != nil || driveRes2.State != runtimecontract.ConvergenceStateComplete {
			loaded2, _ := biz.loadRuntime(ctx, wsID, run2ID)
			t.Fatalf("Run 2 driveRuntime = (state=%s, err=%v) terminal=%+v failure=%+v carryover=%+v",
				driveRes2.State, err, loaded2.Decision.Terminal, loaded2.Facts.Failure, loaded2.PredecessorCarryover)
		}
		loaded2, err := biz.loadRuntime(ctx, wsID, run2ID)
		if err != nil {
			t.Fatal(err)
		}
		if err := biz.deliverRuntimeTerminal(ctx, loaded2); err != nil {
			t.Fatalf("deliver Run 2 terminal: %v", err)
		}
		sealed2, err := biz.loadRuntime(ctx, wsID, run2ID)
		if err != nil {
			t.Fatal(err)
		}
		if sealed2.PredecessorCarryover == nil ||
			!slices.Contains(sealed2.PredecessorCarryover.AdmittedCoverageWorkItemIDs, common.CoverageWorkItemID("cwi-1")) ||
			slices.Contains(sealed2.PredecessorCarryover.AdmittedCoverageWorkItemIDs, common.CoverageWorkItemID("cwi-2")) {
			t.Fatalf("expected Run 2 carryover to admit cwi-1 and re-execute cwi-2, got %+v", sealed2.PredecessorCarryover)
		}
		sawProofSourceSkip := false
		for _, skipped := range sealed2.PredecessorCarryover.SkippedItems {
			if skipped.CoverageWorkItemID == "cwi-2" && skipped.ReasonCode == "terminal_proof_source_requires_current_execution" {
				sawProofSourceSkip = true
			}
		}
		if !sawProofSourceSkip {
			t.Fatalf("expected cwi-2 skip reason terminal_proof_source_requires_current_execution, got %+v", sealed2.PredecessorCarryover.SkippedItems)
		}
		if sealed2.TerminalMaterialSeal == nil || len(sealed2.DeliveryAcknowledgements) != 3 {
			t.Fatalf("expected Run 2 sealed + 3 ACKs, got seal=%v acks=%d", sealed2.TerminalMaterialSeal != nil, len(sealed2.DeliveryAcknowledgements))
		}
		rec2 := runtimeStateRecordFromAggregate(sealed2)
		if err := runtimecontract.ValidateRuntimeTerminalMaterialSeal(sealed2.TerminalMaterialSeal, rec2); err != nil {
			t.Fatalf("ValidateRuntimeTerminalMaterialSeal(Run 2): %v", err)
		}
		proofs2 := sealed2.TerminalMaterialSeal.Material.RuntimeCloseout.TerminalSnapshotProofs
		head2 := strings.TrimSpace(runtimeGitOutput(t, deliverable, "rev-parse", "HEAD"))
		root2 := strings.TrimSpace(runtimeGitOutput(t, deliverable, "rev-parse", "HEAD^{tree}"))
		if len(proofs2) != 1 || proofs2[0].Source.Assertion.CoverageWorkItemID != "cwi-2" ||
			proofs2[0].SnapshotID != head2 || proofs2[0].RootSnapshotID != root2 || !proofs2[0].WorkspaceClean ||
			len(proofs2[0].InputMemberships) == 0 {
			t.Fatalf("unexpected Run 2 TerminalSnapshotProofs = %+v (head=%s root=%s)", proofs2, head2, root2)
		}
		for _, member := range proofs2[0].InputMemberships {
			if wantObj := strings.TrimSpace(runtimeGitOutput(t, deliverable, "rev-parse", "HEAD:"+member.TargetRef)); member.ObjectID != wantObj {
				t.Fatalf("Run 2 InputMembership %q ObjectID=%s, want %s", member.TargetRef, member.ObjectID, wantObj)
			}
		}

		persistedRun2, err = runs.GetByWorkspaceID(ctx, wsID, run2ID)
		if err != nil || persistedRun2.State != common.RunStateCompleted || persistedRun2.TerminalResultID == "" {
			t.Fatalf("persisted Run 2 = %+v err=%v", persistedRun2, err)
		}
		persistedRes2, err := results.Get(ctx, persistedRun2.TerminalResultID)
		if err != nil || persistedRes2.State != common.ResultStateAccepted || persistedRes2.RuntimeCloseout == nil || len(persistedRes2.RuntimeCloseout.TerminalSnapshotProofs) == 0 {
			t.Fatalf("persisted Result 2 = %+v err=%v", persistedRes2, err)
		}
		wsAfter2, err := workspaces.Get(ctx, wsID)
		if err != nil || wsAfter2.ActiveRunID != "" {
			t.Fatalf("wsAfter2 = %+v err=%v", wsAfter2, err)
		}
		if status := strings.TrimSpace(runtimeGitOutput(t, deliverable, "status", "--porcelain")); status != "" {
			t.Fatalf("expected clean git status after Run 2 commit (including external_dirty.txt), got:\n%s", status)
		}
	})

	runClosureWithStaleCompletedLedger := func(t *testing.T, wsID common.WorkspaceID, seedPersistedExhaustedSupersede bool) {
		t.Helper()
		ctx := common.ContextWithRuntimeWorkspaceID(context.Background(), wsID)
		hub := magicevent.NewHub(64)
		t.Cleanup(func() { hub.Terminate(ctx) })

		root := t.TempDir()
		deliverable := filepath.Join(root, "deliverable")
		internalDir := filepath.Join(root, "internal")
		if err := os.MkdirAll(deliverable, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(internalDir, 0o755); err != nil {
			t.Fatal(err)
		}
		bootstrap := runtimeGitSnapshotClosureBootstrap()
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

		const run1ID = common.RunID("run-001")
		boot := bootstrap.Clone()
		if err := runs.Create(ctx, &runmodel.Run{
			ID: run1ID, WorkspaceID: wsID,
			GoalID: boot.Definition.GoalID, DoDID: boot.Definition.DoDID,
			DefinitionRevision: boot.Definition.Revision, StartupInputHash: boot.Definition.StartupInputHash,
			Lineage:          runmodel.RunLineage{LineageState: runmodel.RunLineageStateActive},
			RuntimeBootstrap: &boot, ReconciliationScope: runtimecontract.RuntimeCWIReconciliationScopeCurrentRun,
			State: common.RunStateActive,
		}); err != nil {
			t.Fatal(err)
		}
		if err := workspaces.Create(ctx, runtimeWorkspaceForPersistedRunTest(t, ctx, runs, wsID, run1ID, deliverable, internalDir)); err != nil {
			t.Fatal(err)
		}

		biz := startRealFileShellGitHarnessWithRunBackground(t, ctx, hub, root, runs, workspaces, results)
		termObs := magicevent.NewSimpleObserver(ModuleID, hub)
		if err := termObs.Subscribe(orchestratorevents.TopicOrchestratorRequestRuntimeTermination, biz.handleRuntimeTerminationRequest); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { termObs.Unsubscribe(orchestratorevents.TopicOrchestratorRequestRuntimeTermination) })

		llmObs := magicevent.NewSimpleObserver(runtimecontract.RuntimeModuleLLM, hub)
		if err := llmObs.Subscribe(llmevents.TopicRequestRuntimeCandidate, func(event magicevent.Event, result magicevent.Result) {
			command := event.Data().(llmevents.RequestRuntimeCandidateCommand)
			if command.DocumentKind == runtimecontract.RuntimeProviderDocumentSemanticPlan {
				resp, err := runtimeGitSnapshotClosureSemanticResult(command)
				if err != nil {
					t.Error(err)
					return
				}
				result.Set(resp, nil)
				return
			}
			if command.Decision.State == runtimecontract.ConvergenceStateNeedStateChange &&
				len(command.Decision.Focus.CoverageWorkItemIDs) == 1 &&
				command.Decision.Focus.CoverageWorkItemIDs[0] == "cwi-git" {
				result.Set(buildGitWriteCandidateFromContext(t, command, false), nil)
				return
			}
			result.Set(scriptedCarryoverCandidateResponse(t, command), nil)
		}); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { llmObs.Unsubscribe(llmevents.TopicRequestRuntimeCandidate) })

		driveRes1, err := biz.driveRuntime(ctx, orchestratorevents.DriveRuntimeCommand{WorkspaceID: wsID, RunID: run1ID})
		if err != nil || driveRes1.State != runtimecontract.ConvergenceStateComplete {
			loaded, _ := biz.loadRuntime(ctx, wsID, run1ID)
			t.Fatalf("Run 1 driveRuntime = (state=%s, err=%v) terminal=%+v", driveRes1.State, err, loaded.Decision.Terminal)
		}
		if err := os.WriteFile(filepath.Join(deliverable, "external_dirty.txt"), []byte("uncommitted mutation after complete\n"), 0o644); err != nil {
			t.Fatal(err)
		}

		persistedBefore, err := runs.GetByWorkspaceID(ctx, wsID, run1ID)
		if err != nil || persistedBefore.RuntimeState == nil {
			t.Fatalf("load persisted Run 1: err=%v run=%+v", err, persistedBefore)
		}
		completedOutcome, ok, err := runtimecontract.DeriveRuntimeTerminalOutcome(persistedBefore.RuntimeState.Decision, nil)
		if err != nil || !ok {
			t.Fatalf("DeriveRuntimeTerminalOutcome(completed) = (%+v, %t, %v)", completedOutcome, ok, err)
		}
		completedDeliveryID := runtimecontract.StableTerminalDeliveryID(
			wsID, run1ID, persistedBefore.RuntimeState.Decision.AuthoritySnapshot.ID, completedOutcome,
		)
		oldRuntimeRev := persistedBefore.RuntimeState.StateRevision
		persistedBefore.RuntimeState.StateRevision++
		persistedBefore.RuntimeState.Facts.Recovery.TerminalDeliveryAttempts = 5
		persistedBefore.RuntimeState.Facts.Recovery.TerminalDeliveryRequest = runtimecontract.RuntimeTerminalDeliveryRecoveryRequest{
			RequestID:             runtimecontract.StableRuntimeTerminalDeliveryRecoveryRequestID(completedDeliveryID, 4),
			TerminalDeliveryID:    completedDeliveryID,
			FailedLeaseGeneration: 4,
		}
		persistedBefore.RuntimeState.Facts.Recovery.TerminalDeliveryIntervention = runtimecontract.RuntimeTerminalDeliveryRecoveryRequest{
			RequestID:             runtimecontract.StableRuntimeTerminalDeliveryRecoveryRequestID(completedDeliveryID, 5),
			TerminalDeliveryID:    completedDeliveryID,
			FailedLeaseGeneration: 5,
		}

		oldReqID := "restart-exhausted-old"
		if seedPersistedExhaustedSupersede {
			persistedBefore.RuntimeState.Termination = &runtimecontract.RuntimeTerminationRecord{
				Kind:                          runtimecontract.RuntimeTerminationSuperseded,
				RequestedBy:                   "blocks/run",
				Reason:                        "workspace execution restart/" + oldReqID,
				Revision:                      persistedBefore.RuntimeState.StateRevision,
				RequestedAt:                   "2026-12-18T13:37:36Z",
				SupersedesUnsealedConvergence: true,
			}
		}
		if persistedBefore.RuntimeLifecycleFence != nil {
			persistedBefore.RuntimeLifecycleFence.RuntimeStateRevision = persistedBefore.RuntimeState.StateRevision
			persistedBefore.RuntimeLifecycleFence.RuntimeStateHash = runtimecontract.StableRuntimeStateRecordHash(*persistedBefore.RuntimeState)
		}
		if err := runs.CompareAndSwapRuntimeState(ctx, persistedBefore, persistedBefore.Revision, oldRuntimeRev); err != nil {
			t.Fatalf("seed stale completed recovery runtime state: %v", err)
		}
		if seedPersistedExhaustedSupersede {
			oldBoot := bootstrap.Clone()
			oldIntent := runmodel.ReplacementIntent{
				RequestID:           oldReqID,
				WorkspaceID:         wsID,
				GoalID:              oldBoot.Definition.GoalID,
				DoDID:               oldBoot.Definition.DoDID,
				DefinitionRevision:  oldBoot.Definition.Revision,
				StartupInputHash:    oldBoot.Definition.StartupInputHash,
				Bootstrap:           &oldBoot,
				ReconciliationScope: runtimecontract.RuntimeCWIReconciliationScopeWorkspaceFull,
				Kind:                runtimecontract.RuntimeTerminationSuperseded,
				Reason:              "workspace execution restart/" + oldReqID,
				State:               runmodel.ReplacementIntentPending,
			}
			oldIntent.Recovery = runmodel.ReplacementRecoveryLease{
				RequestID:   oldIntent.RequestID,
				IntentHash:  runmodel.StableReplacementIntentHash(oldIntent),
				Stage:       runmodel.ReplacementRecoveryAdministrativeTermination,
				State:       runmodel.ReplacementRecoveryExhausted,
				Generation:  9,
				Attempt:     8,
				MaxAttempts: 8,
				LastError:   "runtime state terminal delivery recovery request does not match sealed terminal",
			}
			persistedBefore.ReplacementIntent = &oldIntent
			if err := runs.CompareAndSwap(ctx, persistedBefore, persistedBefore.Revision); err != nil {
				t.Fatalf("seed exhausted replacement intent: %v", err)
			}
		}
		seededRunRev := persistedBefore.Revision

		makeRestartCmd := func(reqID string) runevents.WorkspaceExecutionIntentCommand {
			restartBoot := bootstrap.Clone()
			return runevents.WorkspaceExecutionIntentCommand{
				WorkspaceID:        wsID,
				RequestID:          reqID,
				Kind:               runtimecontract.RuntimeExecutionIntentRestart,
				GoalID:             restartBoot.Definition.GoalID,
				DoDID:              restartBoot.Definition.DoDID,
				DefinitionRevision: restartBoot.Definition.Revision,
				StartupInputHash:   restartBoot.Definition.StartupInputHash,
				Bootstrap:          &restartBoot,
			}
		}

		if seedPersistedExhaustedSupersede {
			// Exact replay of the exhausted RequestID remains non-mutating.
			replayResp := hub.Send(magicevent.NewEventWithContext(
				runevents.TopicRunCommandWorkspaceExecutionIntent,
				workspacemodule.ModuleID,
				runevents.CommandDestination,
				magicevent.NewHeader(),
				ctx,
				makeRestartCmd(oldReqID),
			))
			if replayResp == nil || replayResp.Error() != nil {
				t.Fatalf("exact exhausted replay err = %v", replayResp)
			}
			replayData, replayGetErr := replayResp.Get()
			if replayGetErr != nil {
				t.Fatalf("exact exhausted replay Get err = %v", replayGetErr)
			}
			replayRes, ok := replayData.(runevents.WorkspaceExecutionIntentResult)
			if !ok || replayRes.Outcome != runtimecontract.RuntimeExecutionIntentReplacementPending ||
				replayRes.Reason != runtimecontract.RuntimeExecutionIntentReasonDuplicateRestart {
				t.Fatalf("unexpected exact exhausted replay result = %+v", replayRes)
			}
			afterReplay, err := runs.GetByWorkspaceID(ctx, wsID, run1ID)
			if err != nil || afterReplay.Revision != seededRunRev ||
				afterReplay.ReplacementIntent == nil ||
				afterReplay.ReplacementIntent.Recovery.State != runmodel.ReplacementRecoveryExhausted {
				t.Fatalf("exact exhausted replay mutated run state: %+v err=%v", afterReplay, err)
			}
		}

		newReqID := "restart-fresh-after-intervention"
		if seedPersistedExhaustedSupersede {
			newReqID = "restart-retire-exhausted-supersede"
		}
		restartCmd := makeRestartCmd(newReqID)
		restartResp := hub.Send(magicevent.NewEventWithContext(
			runevents.TopicRunCommandWorkspaceExecutionIntent,
			workspacemodule.ModuleID,
			runevents.CommandDestination,
			magicevent.NewHeader(),
			ctx,
			restartCmd,
		))
		if restartResp == nil || restartResp.Error() != nil {
			t.Fatalf("WorkspaceExecutionIntent(restart) err = %v", restartResp)
		}
		restartData, dataErr := restartResp.Get()
		if dataErr != nil {
			t.Fatalf("WorkspaceExecutionIntent(restart) Get err = %v", dataErr)
		}
		intentRes, ok := restartData.(runevents.WorkspaceExecutionIntentResult)
		if !ok ||
			intentRes.RunID != run1ID ||
			intentRes.Outcome != runtimecontract.RuntimeExecutionIntentReplacementPending ||
			intentRes.Reason != runtimecontract.RuntimeExecutionIntentReasonPredecessorSupersedeRequested {
			t.Fatalf("unexpected restart result = %+v", intentRes)
		}

		var persistedRun1 *runmodel.Run
		recoveryDeadline := time.Now().Add(5 * time.Second)
		for {
			stored, loadErr := runs.GetByWorkspaceID(ctx, wsID, run1ID)
			if loadErr == nil && stored.State == common.RunStateSuperseded &&
				stored.ReplacementIntent != nil && stored.ReplacementIntent.State == runmodel.ReplacementIntentCompleted &&
				stored.Lineage.SuccessorRunID != "" {
				persistedRun1 = stored
				break
			}
			if time.Now().After(recoveryDeadline) {
				t.Fatalf("timed out waiting for Run 1 settlement: run1=%+v err=%v", stored, loadErr)
			}
			time.Sleep(5 * time.Millisecond)
		}
		if seedPersistedExhaustedSupersede &&
			(len(persistedRun1.RetiredReplacementIntents) != 1 || persistedRun1.RetiredReplacementIntents[0].RequestID != oldReqID) {
			t.Fatalf("expected retired exhausted intent %q, got %+v", oldReqID, persistedRun1.RetiredReplacementIntents)
		}
		supersededAgg, err := biz.loadRuntime(ctx, wsID, run1ID)
		if err != nil {
			t.Fatal(err)
		}
		recovery := supersededAgg.Facts.Recovery.Normalized()
		if supersededAgg.Termination == nil ||
			!supersededAgg.Termination.SupersedesUnsealedConvergence ||
			supersededAgg.TerminalMaterialSeal == nil ||
			supersededAgg.TerminalMaterialSeal.Identity.Outcome.Kind != runtimecontract.TerminalOutcomeKindSuperseded ||
			len(supersededAgg.DeliveryAcknowledgements) != 3 ||
			recovery.TerminalDeliveryRequest != (runtimecontract.RuntimeTerminalDeliveryRecoveryRequest{}) ||
			recovery.TerminalDeliveryIntervention != (runtimecontract.RuntimeTerminalDeliveryRecoveryRequest{}) {
			t.Fatalf("unexpected superseded Run 1 state: term=%+v seal=%v acks=%d recovery=%+v",
				supersededAgg.Termination, supersededAgg.TerminalMaterialSeal != nil, len(supersededAgg.DeliveryAcknowledgements), recovery)
		}

		run2ID := persistedRun1.Lineage.SuccessorRunID
		persistedRun2, err := runs.GetByWorkspaceID(ctx, wsID, run2ID)
		if err != nil {
			t.Fatal(err)
		}
		if persistedRun2.State == common.RunStatePending {
			replayResp := hub.Send(magicevent.NewEventWithContext(
				runevents.TopicRunCommandWorkspaceExecutionIntent,
				workspacemodule.ModuleID,
				runevents.CommandDestination,
				magicevent.NewHeader(),
				ctx,
				restartCmd,
			))
			if replayResp == nil || replayResp.Error() != nil {
				t.Fatalf("activate pending successor Run 2 err = %v", replayResp)
			}
		}

		driveRes2, err := biz.driveRuntime(ctx, orchestratorevents.DriveRuntimeCommand{WorkspaceID: wsID, RunID: run2ID})
		if err != nil || driveRes2.State != runtimecontract.ConvergenceStateComplete {
			loaded2, _ := biz.loadRuntime(ctx, wsID, run2ID)
			t.Fatalf("Run 2 driveRuntime = (state=%s, err=%v) terminal=%+v failure=%+v carryover=%+v",
				driveRes2.State, err, loaded2.Decision.Terminal, loaded2.Facts.Failure, loaded2.PredecessorCarryover)
		}
		loaded2, err := biz.loadRuntime(ctx, wsID, run2ID)
		if err != nil {
			t.Fatal(err)
		}
		if err := biz.deliverRuntimeTerminal(ctx, loaded2); err != nil {
			t.Fatalf("deliver Run 2 terminal: %v", err)
		}
		sealed2, err := biz.loadRuntime(ctx, wsID, run2ID)
		if err != nil {
			t.Fatal(err)
		}
		if sealed2.PredecessorCarryover == nil ||
			!slices.Contains(sealed2.PredecessorCarryover.AdmittedCoverageWorkItemIDs, common.CoverageWorkItemID("cwi-1")) ||
			slices.Contains(sealed2.PredecessorCarryover.AdmittedCoverageWorkItemIDs, common.CoverageWorkItemID("cwi-2")) {
			t.Fatalf("unexpected Run 2 carryover admission = %+v", sealed2.PredecessorCarryover)
		}
		if status := strings.TrimSpace(runtimeGitOutput(t, deliverable, "status", "--porcelain")); status != "" {
			t.Fatalf("expected clean git status after Run 2 commit, got:\n%s", status)
		}
	}

	t.Run("C1_unsealed_complete_with_completed_intervention_closes_cleanly_on_restart", func(t *testing.T) {
		runClosureWithStaleCompletedLedger(t, "ws-git-snapshot-c1", false)
	})

	t.Run("C2_persisted_supersede_and_exhausted_replacement_retires_adopts_heals_and_converges", func(t *testing.T) {
		runClosureWithStaleCompletedLedger(t, "ws-git-snapshot-c2", true)
	})

	t.Run("D_carryover_owner_receipt_proof_multi_hop_zero_reopen", func(t *testing.T) {
		const wsID = common.WorkspaceID("ws-git-snapshot-d")
		ctx := common.ContextWithRuntimeWorkspaceID(context.Background(), wsID)
		hub := magicevent.NewHub(64)
		t.Cleanup(func() { hub.Terminate(ctx) })

		root := t.TempDir()
		deliverable := filepath.Join(root, "deliverable")
		internalDir := filepath.Join(root, "internal")
		if err := os.MkdirAll(deliverable, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(internalDir, 0o755); err != nil {
			t.Fatal(err)
		}

		bootstrap := runtimeGitSnapshotClosureBootstrap()
		// Add ReopenDependencies from root cwi-1 -> cwi-2 on state_change, plus
		// RuntimeLineageTerminalOwnerReceipt (referencing cwi-1) and
		// RuntimeLineageTerminalResultIndex on cwi-2, mirroring software-dev.
		var cwi1Scope, cwi1SourceID string
		for i := range bootstrap.CoverageItems {
			if bootstrap.CoverageItems[i].ID == "cwi-1" {
				bootstrap.CoverageItems[i].SourceScope = "deliverable"
				bootstrap.CoverageItems[i].SourceID = "cwi-1"
				cwi1Scope = bootstrap.CoverageItems[i].SourceScope
				cwi1SourceID = bootstrap.CoverageItems[i].SourceID
				bootstrap.CoverageItems[i].ReopenDependencies = []runtimecontract.RuntimeCoverageReopenDependency{{
					CoverageWorkItemID:   "cwi-2",
					TriggerEvidenceKinds: []string{runtimecontract.EvidenceKindStateChange},
				}}
			}
		}
		receiptRule := runtimecontract.RuntimeLineageAssertionRule{
			Ref:                 "root-source-owner-receipt",
			Kind:                runtimecontract.RuntimeLineageTerminalOwnerReceipt,
			ConsumptionPoint:    runtimecontract.RuntimeProofPhasePostTerminalDelivery,
			TerminalContractRef: runtimecontract.RuntimeTerminalReceiptProofContract,
			ReceiptSourceScope:  cwi1Scope,
			ReceiptSourceID:     cwi1SourceID,
			OwnerModuleID:       runtimecontract.RuntimeModuleFile,
			OperationKind:       runtimecontract.StepKindFileEdit,
			RequiredEffectScope: runtimecontract.RuntimeEffectWorkspaceDurable,
		}
		indexRule := runtimecontract.RuntimeLineageAssertionRule{
			Ref:                 "formal-result-index",
			Kind:                runtimecontract.RuntimeLineageTerminalResultIndex,
			ConsumptionPoint:    runtimecontract.RuntimeProofPhasePostTerminalDelivery,
			TerminalContractRef: runtimecontract.RuntimeTerminalReceiptProofContract,
		}
		for i := range bootstrap.Activation.ExecutionContract.ProfileContracts[0].EvidenceRequirements {
			req := &bootstrap.Activation.ExecutionContract.ProfileContracts[0].EvidenceRequirements[i]
			if req.ID == "cwi-2" {
				req.LineageAssertions = append(req.LineageAssertions, indexRule, receiptRule)
			}
		}
		for i := range bootstrap.DefinitionFocuses {
			if slices.Contains(bootstrap.DefinitionFocuses[i].CoverageWorkItemIDs, common.CoverageWorkItemID("cwi-2")) {
				bootstrap.DefinitionFocuses[i].LineageAssertions = append(bootstrap.DefinitionFocuses[i].LineageAssertions, indexRule, receiptRule)
			}
		}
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

		const run1ID = common.RunID("run-001")
		boot := bootstrap.Clone()
		if err := runs.Create(ctx, &runmodel.Run{
			ID: run1ID, WorkspaceID: wsID,
			GoalID: boot.Definition.GoalID, DoDID: boot.Definition.DoDID,
			DefinitionRevision: boot.Definition.Revision, StartupInputHash: boot.Definition.StartupInputHash,
			Lineage:          runmodel.RunLineage{LineageState: runmodel.RunLineageStateActive},
			RuntimeBootstrap: &boot, ReconciliationScope: runtimecontract.RuntimeCWIReconciliationScopeCurrentRun,
			State: common.RunStateActive,
		}); err != nil {
			t.Fatal(err)
		}
		if err := workspaces.Create(ctx, runtimeWorkspaceForPersistedRunTest(t, ctx, runs, wsID, run1ID, deliverable, internalDir)); err != nil {
			t.Fatal(err)
		}

		biz := startRealFileShellGitHarnessWithRunBackground(t, ctx, hub, root, runs, workspaces, results)
		termObs := magicevent.NewSimpleObserver(ModuleID, hub)
		if err := termObs.Subscribe(orchestratorevents.TopicOrchestratorRequestRuntimeTermination, biz.handleRuntimeTerminationRequest); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { termObs.Unsubscribe(orchestratorevents.TopicOrchestratorRequestRuntimeTermination) })

		llmObs := magicevent.NewSimpleObserver(runtimecontract.RuntimeModuleLLM, hub)
		if err := llmObs.Subscribe(llmevents.TopicRequestRuntimeCandidate, func(event magicevent.Event, result magicevent.Result) {
			command := event.Data().(llmevents.RequestRuntimeCandidateCommand)
			if command.DocumentKind == runtimecontract.RuntimeProviderDocumentSemanticPlan {
				resp, err := runtimeGitSnapshotClosureSemanticResult(command)
				if err != nil {
					t.Error(err)
					return
				}
				result.Set(resp, nil)
				return
			}
			if command.Decision.State == runtimecontract.ConvergenceStateNeedStateChange &&
				len(command.Decision.Focus.CoverageWorkItemIDs) == 1 &&
				command.Decision.Focus.CoverageWorkItemIDs[0] == "cwi-git" {
				result.Set(buildGitWriteCandidateFromContext(t, command, false), nil)
				return
			}
			result.Set(scriptedCarryoverCandidateResponse(t, command), nil)
		}); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { llmObs.Unsubscribe(llmevents.TopicRequestRuntimeCandidate) })

		driveAndSettle := func(runID common.RunID) {
			t.Helper()
			driveRes, err := biz.driveRuntime(ctx, orchestratorevents.DriveRuntimeCommand{WorkspaceID: wsID, RunID: runID})
			if err != nil || driveRes.State != runtimecontract.ConvergenceStateComplete {
				loaded, _ := biz.loadRuntime(ctx, wsID, runID)
				t.Fatalf("%s driveRuntime = (state=%s, err=%v) terminal=%+v failure=%+v carryover=%+v",
					runID, driveRes.State, err, loaded.Decision.Terminal, loaded.Facts.Failure, loaded.PredecessorCarryover)
			}
			loaded, err := biz.loadRuntime(ctx, wsID, runID)
			if err != nil {
				t.Fatal(err)
			}
			if err := biz.deliverRuntimeTerminal(ctx, loaded); err != nil {
				t.Fatalf("deliver %s terminal: %v", runID, err)
			}
			sealed, err := biz.loadRuntime(ctx, wsID, runID)
			if err != nil {
				t.Fatal(err)
			}
			if sealed.TerminalMaterialSeal == nil || len(sealed.DeliveryAcknowledgements) != 3 {
				t.Fatalf("%s expected seal + 3 ACKs, got seal=%v acks=%d", runID, sealed.TerminalMaterialSeal != nil, len(sealed.DeliveryAcknowledgements))
			}
		}

		restartToSuccessor := func(predRunID common.RunID, reqID string) common.RunID {
			t.Helper()
			restartBoot := bootstrap.Clone()
			restartCmd := runevents.WorkspaceExecutionIntentCommand{
				WorkspaceID:        wsID,
				RequestID:          reqID,
				Kind:               runtimecontract.RuntimeExecutionIntentRestart,
				GoalID:             restartBoot.Definition.GoalID,
				DoDID:              restartBoot.Definition.DoDID,
				DefinitionRevision: restartBoot.Definition.Revision,
				StartupInputHash:   restartBoot.Definition.StartupInputHash,
				Bootstrap:          &restartBoot,
			}
			resp := hub.Send(magicevent.NewEventWithContext(
				runevents.TopicRunCommandWorkspaceExecutionIntent,
				workspacemodule.ModuleID,
				runevents.CommandDestination,
				magicevent.NewHeader(),
				ctx,
				restartCmd,
			))
			if resp == nil || resp.Error() != nil {
				t.Fatalf("restart %s err = %v", reqID, resp)
			}
			deadline := time.Now().Add(5 * time.Second)
			var succID common.RunID
			for {
				stored, err := runs.GetByWorkspaceID(ctx, wsID, predRunID)
				if err == nil && stored.ReplacementIntent != nil &&
					stored.ReplacementIntent.State == runmodel.ReplacementIntentCompleted &&
					stored.Lineage.SuccessorRunID != "" {
					succID = stored.Lineage.SuccessorRunID
					break
				}
				if time.Now().After(deadline) {
					t.Fatalf("timed out waiting for %s replacement: %+v err=%v", predRunID, stored, err)
				}
				time.Sleep(5 * time.Millisecond)
			}
			succ, err := runs.GetByWorkspaceID(ctx, wsID, succID)
			if err != nil {
				t.Fatal(err)
			}
			if succ.State == common.RunStatePending {
				replayResp := hub.Send(magicevent.NewEventWithContext(
					runevents.TopicRunCommandWorkspaceExecutionIntent,
					workspacemodule.ModuleID,
					runevents.CommandDestination,
					magicevent.NewHeader(),
					ctx,
					restartCmd,
				))
				if replayResp == nil || replayResp.Error() != nil {
					t.Fatalf("activate successor %s err = %v", succID, replayResp)
				}
			}
			return succID
		}

		// Run 1 establishes original cwi-1 owner receipt, cwi-2 validation, and git snapshot.
		driveAndSettle(run1ID)

		// Run 2 carries over cwi-1 with OwnerReceiptProof (0 reopens, 0 edits on cwi-1).
		// Write an unrelated file so cwi-git has a pending target while subject.go stays intact.
		if err := os.WriteFile(filepath.Join(deliverable, "release_note_run2.txt"), []byte("run 2 release note\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		run2ID := restartToSuccessor(run1ID, "restart-d-run-2")
		driveAndSettle(run2ID)
		agg2, err := biz.loadRuntime(ctx, wsID, run2ID)
		if err != nil {
			t.Fatal(err)
		}
		if agg2.PredecessorCarryover == nil || !slices.Contains(agg2.PredecessorCarryover.AdmittedCoverageWorkItemIDs, common.CoverageWorkItemID("cwi-1")) {
			t.Fatalf("Run 2 must carry over cwi-1, got %+v", agg2.PredecessorCarryover)
		}
		var cwi1Run2 *runtimecontract.RuntimeCoverageItemFact
		for i := range agg2.Facts.Coverage {
			if agg2.Facts.Coverage[i].ID == "cwi-1" {
				cwi1Run2 = &agg2.Facts.Coverage[i]
			}
			if len(agg2.Facts.Coverage[i].ReopenLineage) != 0 {
				t.Fatalf("Run 2 must have zero reopens when cwi-1 is carried over, got %s: %+v", agg2.Facts.Coverage[i].ID, agg2.Facts.Coverage[i].ReopenLineage)
			}
		}
		if cwi1Run2 == nil || cwi1Run2.PredecessorCarryover == nil || !cwi1Run2.PredecessorCarryover.Active ||
			cwi1Run2.PredecessorCarryover.OwnerReceiptProof == nil ||
			cwi1Run2.PredecessorCarryover.OwnerReceiptProof.OriginRunID != run1ID {
			t.Fatalf("Run 2 cwi-1 missing active OwnerReceiptProof from %s: %+v", run1ID, cwi1Run2)
		}

		// Run 3 verifies multi-hop OwnerReceiptProof forwarding through Run 2 with zero reopens.
		if err := os.WriteFile(filepath.Join(deliverable, "release_note_run3.txt"), []byte("run 3 release note\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		run3ID := restartToSuccessor(run2ID, "restart-d-run-3")
		driveAndSettle(run3ID)
		agg3, err := biz.loadRuntime(ctx, wsID, run3ID)
		if err != nil {
			t.Fatal(err)
		}
		var cwi1Run3 *runtimecontract.RuntimeCoverageItemFact
		for i := range agg3.Facts.Coverage {
			if agg3.Facts.Coverage[i].ID == "cwi-1" {
				cwi1Run3 = &agg3.Facts.Coverage[i]
			}
			if len(agg3.Facts.Coverage[i].ReopenLineage) != 0 {
				t.Fatalf("Run 3 must have zero reopens on multi-hop carryover, got %s: %+v", agg3.Facts.Coverage[i].ID, agg3.Facts.Coverage[i].ReopenLineage)
			}
		}
		if cwi1Run3 == nil || cwi1Run3.PredecessorCarryover == nil || !cwi1Run3.PredecessorCarryover.Active ||
			cwi1Run3.PredecessorCarryover.OwnerReceiptProof == nil ||
			cwi1Run3.PredecessorCarryover.OwnerReceiptProof.OriginRunID != run1ID {
			t.Fatalf("Run 3 cwi-1 missing transitively forwarded OwnerReceiptProof from %s: %+v", run1ID, cwi1Run3)
		}
	})

	t.Run("E_zero_edit_restart_verifies_existing_clean_head_snapshot_across_multi_hop", func(t *testing.T) {
		const wsID = common.WorkspaceID("ws-git-snapshot-e")
		ctx := common.ContextWithRuntimeWorkspaceID(context.Background(), wsID)
		hub := magicevent.NewHub(64)
		t.Cleanup(func() { hub.Terminate(ctx) })

		root := t.TempDir()
		deliverable := filepath.Join(root, "deliverable")
		internalDir := filepath.Join(root, "internal")
		if err := os.MkdirAll(deliverable, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(internalDir, 0o755); err != nil {
			t.Fatal(err)
		}

		bootstrap := runtimeGitSnapshotClosureBootstrap()
		var cwi1Scope, cwi1SourceID string
		for i := range bootstrap.CoverageItems {
			if bootstrap.CoverageItems[i].ID == "cwi-1" {
				bootstrap.CoverageItems[i].SourceScope = "deliverable"
				bootstrap.CoverageItems[i].SourceID = "cwi-1"
				cwi1Scope = bootstrap.CoverageItems[i].SourceScope
				cwi1SourceID = bootstrap.CoverageItems[i].SourceID
				bootstrap.CoverageItems[i].ReopenDependencies = []runtimecontract.RuntimeCoverageReopenDependency{{
					CoverageWorkItemID:   "cwi-2",
					TriggerEvidenceKinds: []string{runtimecontract.EvidenceKindStateChange},
				}}
			}
		}
		receiptRule := runtimecontract.RuntimeLineageAssertionRule{
			Ref:                 "root-source-owner-receipt",
			Kind:                runtimecontract.RuntimeLineageTerminalOwnerReceipt,
			ConsumptionPoint:    runtimecontract.RuntimeProofPhasePostTerminalDelivery,
			TerminalContractRef: runtimecontract.RuntimeTerminalReceiptProofContract,
			ReceiptSourceScope:  cwi1Scope,
			ReceiptSourceID:     cwi1SourceID,
			OwnerModuleID:       runtimecontract.RuntimeModuleFile,
			OperationKind:       runtimecontract.StepKindFileEdit,
			RequiredEffectScope: runtimecontract.RuntimeEffectWorkspaceDurable,
		}
		indexRule := runtimecontract.RuntimeLineageAssertionRule{
			Ref:                 "formal-result-index",
			Kind:                runtimecontract.RuntimeLineageTerminalResultIndex,
			ConsumptionPoint:    runtimecontract.RuntimeProofPhasePostTerminalDelivery,
			TerminalContractRef: runtimecontract.RuntimeTerminalReceiptProofContract,
		}
		for i := range bootstrap.Activation.ExecutionContract.ProfileContracts[0].EvidenceRequirements {
			if bootstrap.Activation.ExecutionContract.ProfileContracts[0].EvidenceRequirements[i].ID == "cwi-2" {
				bootstrap.Activation.ExecutionContract.ProfileContracts[0].EvidenceRequirements[i].LineageAssertions = append(
					bootstrap.Activation.ExecutionContract.ProfileContracts[0].EvidenceRequirements[i].LineageAssertions, indexRule, receiptRule)
			}
		}
		for i := range bootstrap.DefinitionFocuses {
			if slices.Contains(bootstrap.DefinitionFocuses[i].CoverageWorkItemIDs, common.CoverageWorkItemID("cwi-2")) {
				bootstrap.DefinitionFocuses[i].LineageAssertions = append(bootstrap.DefinitionFocuses[i].LineageAssertions, indexRule, receiptRule)
			}
		}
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
		// Include a >64KiB tracked file to prove full object-graph retention, archive, and V3 terminal proof closure.
		largeFixture := "package fixture\n// " + strings.Repeat("x", 96*1024) + "\n"
		if err := os.WriteFile(filepath.Join(deliverable, "large_fixture_data.go"), []byte(largeFixture), 0o644); err != nil {
			t.Fatal(err)
		}

		runs := filerepository.NewRunRepository(filepath.Join(root, "runs.json"))
		workspaces := filerepository.NewWorkspaceRepository(filepath.Join(root, "workspaces.json"))
		results := filerepository.NewResultRepository(filepath.Join(root, "results.json"))

		const run1ID = common.RunID("run-001")
		boot := bootstrap.Clone()
		if err := runs.Create(ctx, &runmodel.Run{
			ID: run1ID, WorkspaceID: wsID,
			GoalID: boot.Definition.GoalID, DoDID: boot.Definition.DoDID,
			DefinitionRevision: boot.Definition.Revision, StartupInputHash: boot.Definition.StartupInputHash,
			Lineage:          runmodel.RunLineage{LineageState: runmodel.RunLineageStateActive},
			RuntimeBootstrap: &boot, ReconciliationScope: runtimecontract.RuntimeCWIReconciliationScopeCurrentRun,
			State: common.RunStateActive,
		}); err != nil {
			t.Fatal(err)
		}
		if err := workspaces.Create(ctx, runtimeWorkspaceForPersistedRunTest(t, ctx, runs, wsID, run1ID, deliverable, internalDir)); err != nil {
			t.Fatal(err)
		}

		biz := startRealFileShellGitHarnessWithRunBackground(t, ctx, hub, root, runs, workspaces, results)
		termObs := magicevent.NewSimpleObserver(ModuleID, hub)
		if err := termObs.Subscribe(orchestratorevents.TopicOrchestratorRequestRuntimeTermination, biz.handleRuntimeTerminationRequest); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { termObs.Unsubscribe(orchestratorevents.TopicOrchestratorRequestRuntimeTermination) })

		llmObs := magicevent.NewSimpleObserver(runtimecontract.RuntimeModuleLLM, hub)
		if err := llmObs.Subscribe(llmevents.TopicRequestRuntimeCandidate, func(event magicevent.Event, result magicevent.Result) {
			command := event.Data().(llmevents.RequestRuntimeCandidateCommand)
			if command.DocumentKind == runtimecontract.RuntimeProviderDocumentSemanticPlan {
				resp, err := runtimeGitSnapshotClosureSemanticResult(command)
				if err != nil {
					t.Error(err)
					return
				}
				result.Set(resp, nil)
				return
			}
			if command.Decision.State == runtimecontract.ConvergenceStateNeedStateChange &&
				len(command.Decision.Focus.CoverageWorkItemIDs) == 1 &&
				command.Decision.Focus.CoverageWorkItemIDs[0] == "cwi-git" {
				if len(command.Decision.RequiredOutput.RequiredOperationSequence) == 0 {
					rawPayload, err := json.Marshal(map[string]any{
						"operations": []any{map[string]any{
							"kind": runtimecontract.StepKindGitWrite,
							"parameters": []any{
								map[string]any{"name": "message", "string": "verify existing clean HEAD snapshot"},
							},
						}},
					})
					if err != nil {
						t.Error(err)
						return
					}
					result.Set(runtimeProviderResultWithAuditForTest(command, llmevents.RequestRuntimeCandidateResult{
						DocumentKind:         command.DocumentKind,
						RequestIdentity:      command.RequestIdentity,
						ExpectedDocumentHash: runtimeExpectedDocumentHash(command.ExpectedDocument),
						DocumentOutcome:      runtimeCompleteDocumentOutcome(command.ExpectedDocument, rawPayload),
					}), nil)
					return
				}
				result.Set(buildGitWriteCandidateFromContext(t, command, false), nil)
				return
			}
			result.Set(scriptedCarryoverCandidateResponse(t, command), nil)
		}); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { llmObs.Unsubscribe(llmevents.TopicRequestRuntimeCandidate) })

		driveAndSettle := func(runID common.RunID) runtime.RuntimeAggregate {
			t.Helper()
			driveRes, err := biz.driveRuntime(ctx, orchestratorevents.DriveRuntimeCommand{WorkspaceID: wsID, RunID: runID})
			if err != nil || driveRes.State != runtimecontract.ConvergenceStateComplete {
				loaded, _ := biz.loadRuntime(ctx, wsID, runID)
				t.Fatalf("%s driveRuntime = (state=%s, err=%v) terminal=%+v failure=%+v carryover=%+v",
					runID, driveRes.State, err, loaded.Decision.Terminal, loaded.Facts.Failure, loaded.PredecessorCarryover)
			}
			loaded, err := biz.loadRuntime(ctx, wsID, runID)
			if err != nil {
				t.Fatal(err)
			}
			if err := biz.deliverRuntimeTerminal(ctx, loaded); err != nil {
				t.Fatalf("deliver %s terminal: %v", runID, err)
			}
			sealed, err := biz.loadRuntime(ctx, wsID, runID)
			if err != nil {
				t.Fatal(err)
			}
			if sealed.TerminalMaterialSeal == nil || len(sealed.DeliveryAcknowledgements) != 3 {
				t.Fatalf("%s expected seal + 3 ACKs, got seal=%v acks=%d", runID, sealed.TerminalMaterialSeal != nil, len(sealed.DeliveryAcknowledgements))
			}
			return sealed
		}

		restartToSuccessor := func(predRunID common.RunID, reqID string) common.RunID {
			t.Helper()
			restartBoot := bootstrap.Clone()
			restartCmd := runevents.WorkspaceExecutionIntentCommand{
				WorkspaceID:        wsID,
				RequestID:          reqID,
				Kind:               runtimecontract.RuntimeExecutionIntentRestart,
				GoalID:             restartBoot.Definition.GoalID,
				DoDID:              restartBoot.Definition.DoDID,
				DefinitionRevision: restartBoot.Definition.Revision,
				StartupInputHash:   restartBoot.Definition.StartupInputHash,
				Bootstrap:          &restartBoot,
			}
			resp := hub.Send(magicevent.NewEventWithContext(
				runevents.TopicRunCommandWorkspaceExecutionIntent,
				workspacemodule.ModuleID,
				runevents.CommandDestination,
				magicevent.NewHeader(),
				ctx,
				restartCmd,
			))
			if resp == nil || resp.Error() != nil {
				t.Fatalf("restart %s err = %v", reqID, resp)
			}
			deadline := time.Now().Add(5 * time.Second)
			var succID common.RunID
			for {
				stored, err := runs.GetByWorkspaceID(ctx, wsID, predRunID)
				if err == nil && stored.ReplacementIntent != nil &&
					stored.ReplacementIntent.State == runmodel.ReplacementIntentCompleted &&
					stored.Lineage.SuccessorRunID != "" {
					succID = stored.Lineage.SuccessorRunID
					break
				}
				if time.Now().After(deadline) {
					t.Fatalf("timed out waiting for %s replacement: %+v err=%v", predRunID, stored, err)
				}
				time.Sleep(5 * time.Millisecond)
			}
			succ, err := runs.GetByWorkspaceID(ctx, wsID, succID)
			if err != nil {
				t.Fatal(err)
			}
			if succ.State == common.RunStatePending {
				replayResp := hub.Send(magicevent.NewEventWithContext(
					runevents.TopicRunCommandWorkspaceExecutionIntent,
					workspacemodule.ModuleID,
					runevents.CommandDestination,
					magicevent.NewHeader(),
					ctx,
					restartCmd,
				))
				if replayResp == nil || replayResp.Error() != nil {
					t.Fatalf("activate successor %s err = %v", succID, replayResp)
				}
			}
			return succID
		}

		// Run 1 creates initial clean git snapshot.
		driveAndSettle(run1ID)
		head1 := strings.TrimSpace(runtimeGitOutput(t, deliverable, "rev-parse", "HEAD"))
		count1 := strings.TrimSpace(runtimeGitOutput(t, deliverable, "rev-list", "--count", "HEAD"))

		assertZeroEditRestart := func(runID common.RunID) {
			t.Helper()
			sealed := driveAndSettle(runID)
			if head := strings.TrimSpace(runtimeGitOutput(t, deliverable, "rev-parse", "HEAD")); head != head1 {
				t.Fatalf("%s HEAD moved from %s to %s on zero-edit restart", runID, head1, head)
			}
			if count := strings.TrimSpace(runtimeGitOutput(t, deliverable, "rev-list", "--count", "HEAD")); count != count1 {
				t.Fatalf("%s commit count moved from %s to %s (unexpected empty commit)", runID, count1, count)
			}
			if len(sealed.TerminalMaterialSeal.Material.RuntimeCloseout.TerminalSnapshotProofs) == 0 {
				t.Fatalf("%s missing TerminalSnapshotProofs", runID)
			}
			for _, cov := range sealed.Facts.Coverage {
				if len(cov.ReopenLineage) != 0 {
					t.Fatalf("%s unexpected reopen on %s: %+v", runID, cov.ID, cov.ReopenLineage)
				}
			}
			foundExistingSnap := false
			for _, rec := range sealed.OperationReceipts {
				if runtimecontract.RuntimeReceiptIsVerifiedExistingOwnerSnapshot(rec) &&
					rec.BeforeHash == head1 && rec.AfterHash == head1 &&
					rec.Evidence.OwnerSnapshot != nil && rec.Evidence.OwnerSnapshot.SnapshotID == head1 {
					foundExistingSnap = true
					break
				}
			}
			if !foundExistingSnap {
				t.Fatalf("%s expected verified existing owner snapshot receipt for HEAD %s", runID, head1)
			}
		}

		// Run 2 & Run 3: ZERO new files written; both complete cleanly via existing clean HEAD snapshot!
		run2ID := restartToSuccessor(run1ID, "restart-e-run-2")
		assertZeroEditRestart(run2ID)
		run3ID := restartToSuccessor(run2ID, "restart-e-run-3")
		assertZeroEditRestart(run3ID)
	})
}
