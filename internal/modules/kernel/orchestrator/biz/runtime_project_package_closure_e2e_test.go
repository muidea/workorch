package orchestrator

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	magicevent "github.com/muidea/magicCommon/event"
	filemodule "github.com/muidea/workorch/internal/modules/blocks/file"
	filebiz "github.com/muidea/workorch/internal/modules/blocks/file/biz"
	fileevents "github.com/muidea/workorch/internal/modules/blocks/file/pkg/events"
	runmodule "github.com/muidea/workorch/internal/modules/blocks/run"
	runmodel "github.com/muidea/workorch/internal/modules/blocks/run/pkg/models"
	shellcommon "github.com/muidea/workorch/internal/modules/blocks/shell/pkg/common"
	shellevents "github.com/muidea/workorch/internal/modules/blocks/shell/pkg/events"
	orchestratorevents "github.com/muidea/workorch/internal/modules/kernel/orchestrator/pkg/events"
	workspacemodule "github.com/muidea/workorch/internal/modules/kernel/workspace"
	workspacemodel "github.com/muidea/workorch/internal/modules/kernel/workspace/pkg/models"
	"github.com/muidea/workorch/internal/pkg/common"
	filerepository "github.com/muidea/workorch/internal/pkg/repository/file"
	"github.com/muidea/workorch/internal/pkg/repository/memory"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

func TestRuntimeProjectPackageClosurePreservesUnrelatedCWIAcrossPackageBEdits(t *testing.T) {
	ctx := context.Background()
	hub := magicevent.NewHub(32)
	t.Cleanup(func() { hub.Terminate(ctx) })

	root := t.TempDir()
	deliverable, internalDir := filepath.Join(root, "workspace"), filepath.Join(root, "internal")
	for _, dir := range []string{deliverable, internalDir} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	writeRepoFile := func(rel, body string) {
		t.Helper()
		full := filepath.Join(deliverable, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	writeRepoFile("go.mod", "module example.com/closuree2e\ngo 1.26\n")
	writeRepoFile("pkg/a/a.go", "package a\nfunc Value() int { return 7 }\n")
	writeRepoFile("pkg/a/a_test.go", "package a\nimport (\"testing\"; \"example.com/closuree2e/pkg/atesthelper\")\nfunc TestA(t *testing.T){ if Value() != atesthelper.Expected() { t.Fatal(\"mismatch\") } }\n")
	writeRepoFile("pkg/atesthelper/helper.go", "package atesthelper\nfunc Expected() int { return 7 }\n")
	writeRepoFile("pkg/b/b.go", "package b\nfunc Other() int { return 99 }\n")
	writeRepoFile("pkg/b/b_test.go", "package b\nimport \"testing\"\nfunc TestB(t *testing.T){ if Other() != 99 { t.Fatal(\"mismatch\") } }\n")

	workspaceID := common.WorkspaceID("ws-closure-e2e")
	runID := common.RunID("run-closure-e2e")
	defRevision := "def-closure-e2e"
	bootstrap := validationInputAdditionMainlineBootstrap()
	bootstrap.Definition.Revision = defRevision
	bootstrap.Activation.EvidencePolicies = []runtimecontract.RuntimeEvidencePolicy{{
		ID:                           "behavior-validation",
		AppliesTo:                    runtimecontract.StepKindShellCommand,
		RecipeDeclared:               true,
		RecipeAdapterRef:             shellcommon.ValidationRecipeAdapterProjectMultiFailureDiagnostic,
		RecipeInputReviewProtocolRef: runtimecontract.RuntimeValidationInputReviewProtocol,
		RecipeTimeoutMillis:          120_000,
	}}
	bootstrap.CoverageItems = []runtimecontract.RuntimeCoverageItem{{
		ID:          "cwi-a",
		SliceID:     "slice-closure",
		SourceScope: "dodItem",
		SourceID:    "dod-a",
		TargetText:  "verify pkg/a delivery behavior",
		Order:       1,
	}}
	bootstrap.Slices = []runtimecontract.RuntimeAcceptanceSlice{{
		ID:                    "slice-closure",
		CoverageWorkItemIDs:   []common.CoverageWorkItemID{"cwi-a"},
		RequiredEvidenceKinds: []string{runtimecontract.EvidenceKindValidation},
		CompletionPolicy:      runtimecontract.RuntimeAcceptanceSliceCompletionAll,
		ResultPolicy:          runtimecontract.RuntimeAcceptanceSliceResultAllowed,
	}}
	bootstrap.DefinitionFocuses = runtimecontract.CompileRuntimeDefinitionFocuses([]runtimecontract.CoverageFocus{{
		ID:                                "focus-cwi-a",
		SliceID:                           "slice-closure",
		AssessmentScope:                   "dodItem",
		AssessmentID:                      "dod-a",
		AssessmentText:                    "verify pkg/a delivery behavior",
		CoverageWorkItemIDs:               []common.CoverageWorkItemID{"cwi-a"},
		RequiredEvidenceKinds:             []string{runtimecontract.EvidenceKindValidation},
		AcceptedStepKinds:                 []string{runtimecontract.RuntimeBlockKindManagedValidationSession},
		ValidationRecipeID:                "behavior-validation",
		TargetRole:                        "deliverable",
		RequireTargetGrounding:            true,
		RequireExecutableBehaviorEvidence: true,
		RequireAssessment:                 true,
		EvidenceDeclarationRef:            runtimecontract.CanonicalRuntimeDefinitionEvidenceDeclarationRef("dodItem", "dod-a"),
	}})
	bootstrap.DefinitionSeed, _ = runtimecontract.CompileRuntimeDefinitionSeed(bootstrap.Definition, bootstrap.Activation, bootstrap.CoverageItems, bootstrap.Slices)

	runs := filerepository.NewRunRepository(filepath.Join(root, "runs.json"))
	workspaces := filerepository.NewWorkspaceRepository(filepath.Join(root, "workspaces.json"))
	if err := runs.Create(ctx, &runmodel.Run{
		ID: runID, WorkspaceID: workspaceID, GoalID: "goal-closure", DoDID: "dod-closure",
		DefinitionRevision: defRevision, RuntimeBootstrap: &bootstrap,
		ReconciliationScope: runtimecontract.RuntimeCWIReconciliationScopeCurrentRun, State: common.RunStateActive,
	}); err != nil {
		t.Fatal(err)
	}
	if err := workspaces.Create(ctx, &workspacemodel.Workspace{
		ID: workspaceID, State: common.WorkspaceStateActive, ActiveRunID: runID,
		DeliverableDirectory: deliverable, InternalDirectory: internalDir,
	}); err != nil {
		t.Fatal(err)
	}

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
	startRuntimeManagedValidationTestOwner(t, hub)

	// Store committed Shell receipts in memory keyed by ExecutionKey+Fence so Shell's
	// QueryRuntimeCWIReconciliation reads the exact persisted receipt over the real EventHub.
	var storedReceipt *runtimecontract.RuntimeOperationReceipt
	receiptObserver := magicevent.NewSimpleObserver(orchestratorevents.CommandDestination, hub)
	receiptObserver.Subscribe(orchestratorevents.TopicOrchestratorCommitRuntimeOperationReceipt, func(event magicevent.Event, result magicevent.Result) {
		cmd := event.Data().(orchestratorevents.CommitRuntimeOperationReceiptCommand)
		copyReceipt := cmd.Receipt
		storedReceipt = &copyReceipt
		result.Set(orchestratorevents.CommitRuntimeOperationReceiptResult{Receipt: copyReceipt}, nil)
	})
	receiptObserver.Subscribe(orchestratorevents.TopicOrchestratorQueryRuntimeOperationReceipt, func(event magicevent.Event, result magicevent.Result) {
		query := event.Data().(orchestratorevents.QueryRuntimeOperationReceiptCommand)
		if storedReceipt != nil && storedReceipt.ExecutionKey == query.ExecutionKey && storedReceipt.Fence == query.Fence {
			copyReceipt := *storedReceipt
			result.Set(orchestratorevents.QueryRuntimeOperationReceiptResult{Found: true, Receipt: &copyReceipt}, nil)
			return
		}
		result.Set(orchestratorevents.QueryRuntimeOperationReceiptResult{Found: false}, nil)
	})
	t.Cleanup(func() {
		receiptObserver.Unsubscribe(orchestratorevents.TopicOrchestratorCommitRuntimeOperationReceipt)
		receiptObserver.Unsubscribe(orchestratorevents.TopicOrchestratorQueryRuntimeOperationReceipt)
	})

	requirements, err := runtimecontract.CompileRuntimeValidationProofRequirements(defRevision, bootstrap.CoverageItems, bootstrap.DefinitionFocuses)
	if err != nil || len(requirements) != 1 {
		t.Fatalf("CompileRuntimeValidationProofRequirements: reqs=%d err=%v", len(requirements), err)
	}
	acquireManifest := func() fileevents.AcquireWorkspaceManifestResult {
		res, sendErr := hub.Send(magicevent.NewEventWithContext(
			fileevents.TopicAcquireWorkspaceManifest, runtimecontract.RuntimeModuleOrchestrator, orchestratorevents.PrerequisiteCommandDestination,
			magicevent.NewHeader(), ctx, fileevents.AcquireWorkspaceManifestCommand{
				WorkspaceID: workspaceID, RunID: runID, AuthoritySnapshotID: "auth-closure",
				PrerequisiteID: "manifest:closure", WorkspaceDeliverableDirectory: deliverable,
			},
		)).Get()
		if sendErr != nil {
			t.Fatal(sendErr)
		}
		return res.(fileevents.AcquireWorkspaceManifestResult)
	}
	acquireShellCatalog := func(manifest fileevents.AcquireWorkspaceManifestResult) shellevents.AcquireRuntimeOperationAdmissibilityResult {
		res, sendErr := hub.Send(magicevent.NewEventWithContext(
			shellevents.TopicAcquireRuntimeOperationAdmissibility, runtimecontract.RuntimeModuleOrchestrator, runtimecontract.RuntimeModuleShell,
			magicevent.NewHeader(), ctx, shellevents.AcquireRuntimeOperationAdmissibilityCommand{
				WorkspaceID: workspaceID, RunID: runID, AuthoritySnapshotID: "auth-closure",
				PrerequisiteID: "admissibility:shell", OwnerModuleID: runtimecontract.RuntimeModuleShell,
				WorkspaceDeliverableDirectory: deliverable,
				RequiredKinds:                 []string{runtimecontract.RuntimeBlockKindManagedValidationSession},
				RequiredTargetRefs:            append([]string(nil), manifest.Manifest.TargetRefs...),
				ValidationRecipes:             runtimecontract.RuntimeValidationRecipeDeclarationsFromEvidencePolicies(bootstrap.Activation.EvidencePolicies),
				ValidationProofRequirements:   runtimecontract.NormalizeRuntimeValidationProofRequirements(requirements),
				WorkspaceManifestBinding:      runtimecontract.RuntimeWorkspaceManifestBinding{Manifest: manifest.Manifest, Observation: manifest.Observation},
				MaxItems:                      runtimecontract.DefaultRuntimeOwnerInventoryBudget().MaxItems,
			},
		)).Get()
		if sendErr != nil {
			t.Fatal(sendErr)
		}
		return res.(shellevents.AcquireRuntimeOperationAdmissibilityResult)
	}

	// First catalog acquisition provides Shell-derived preparation path & check name for CWI-A.
	initialAcq := acquireShellCatalog(acquireManifest())
	var prep *runtimecontract.RuntimeValidationProofPreparation
	for _, surface := range initialAcq.Acquisition.Admissibility.Normalized().ValidationSurfaces {
		for _, candidate := range surface.ProofRequirementPreparations {
			if candidate.RequirementHash == requirements[0].Hash {
				copyPrep := candidate.Clone()
				prep = &copyPrep
				break
			}
		}
	}
	if prep == nil || len(prep.CheckAttestations) == 0 {
		t.Fatalf("expected ValidationPreparation for CWI-A, surfaces=%+v", initialAcq.Acquisition.Admissibility.ValidationSurfaces)
	}
	cwiTarget := prep.TargetRef
	cwiCheck := prep.CheckAttestations[0].NativeCheckRef
	writeRepoFile(cwiTarget, fmt.Sprintf("package workorch_validation\nimport (\"testing\"; \"example.com/closuree2e/pkg/a\")\nfunc %s(t *testing.T){ if a.Value()!=7 { t.Fatal(\"bad\") } }\n", cwiCheck))

	// Re-acquire manifest & Shell catalog now that CWI-A harness is ready.
	readyManifest := acquireManifest()
	readyAcq := acquireShellCatalog(readyManifest)
	catalog := readyAcq.Acquisition.Admissibility.Normalized()
	_, ownerBinding, found := runtimecontract.RuntimeValidationSurfaceForProofRequirement(catalog.ValidationSurfaces, requirements[0])
	if !found || ownerBinding.InputReview == nil {
		t.Fatalf("expected ready ValidationSurface for CWI-A, surfaces=%+v", catalog.ValidationSurfaces)
	}

	operation := runtimecontract.RuntimeOperation{
		ID:                  "validate-cwi-a",
		Kind:                runtimecontract.RuntimeBlockKindManagedValidationSession,
		BindingRefs:         []string{"binding-cwi-a"},
		CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-a"},
		TargetRefs:          []string{cwiTarget},
		Parameters:          []runtimecontract.OperationParameter{{Name: "recipeId", String: &ownerBinding.ValidationRecipeID}},
	}
	sealedOp, err := shellevents.SealRuntimeOperation(operation, catalog, shellevents.RuntimeExecutionSealInput{
		CatalogObservation:        readyAcq.Acquisition.Observation,
		TargetRole:                "deliverable",
		ValidationScopeTargetRefs: append([]string(nil), catalog.TargetRefs...),
		EvidencePolicies:          bootstrap.Activation.EvidencePolicies,
		ValidationProofBinding:    ownerBinding,
	})
	if err != nil {
		t.Fatalf("SealRuntimeOperation: %v", err)
	}
	execKey := runtimecontract.StableRuntimeOperationExecutionKey(workspaceID, runID, "dispatch-closure", operation.ID)
	execRecord := runtimecontract.RuntimeOperationExecutionRecord{
		OperationID:             operation.ID,
		OperationHash:           runtimecontract.StableRuntimeOperationHash(operation),
		ExecutionKey:            execKey,
		Fence:                   1,
		AdmissibilitySnapshotID: catalog.SnapshotID,
		AcquisitionBinding:      catalog.AcquisitionBinding,
	}
	execRecord.ExpectedEffectScope = runtimecontract.ResolveExpectedEffectScope(operation, catalog.OperationPolicies)
	execRecord.IdempotencyClass = runtimecontract.ResolveOperationIdempotencyClass(operation, catalog.OperationPolicies)
	execRecord.AuthorityHash = runtimecontract.StableRuntimeOperationExecutionAuthorityHash(execRecord)
	execEnv := runtimecontract.RuntimeOperationExecutionEnvelope{
		ExecutionKey:            execRecord.ExecutionKey,
		Fence:                   execRecord.Fence,
		OperationHash:           execRecord.OperationHash,
		ExpectedEffectScope:     execRecord.ExpectedEffectScope,
		IdempotencyClass:        execRecord.IdempotencyClass,
		AuthorityHash:           execRecord.AuthorityHash,
		AdmissibilitySnapshotID: execRecord.AdmissibilitySnapshotID,
		AcquisitionBinding:      execRecord.AcquisitionBinding,
	}
	validationSource := runtimecontract.RuntimeOperationExecutionContext{
		Execution: execEnv, WorkspaceID: workspaceID, RunID: runID, DispatchID: "dispatch-closure",
		Transaction:                   runtimecontract.AuthorityTransaction{AuthoritySnapshotID: "auth-closure", DefinitionRevision: defRevision, RequiredOutputHash: "out-closure"},
		OperationID:                   operation.ID,
		TargetRefs:                    []string{cwiTarget},
		EvidenceKind:                  runtimecontract.EvidenceKindValidation,
		CoverageWorkItemIDs:           []common.CoverageWorkItemID{"cwi-a"},
		WorkspaceDeliverableDirectory: deliverable,
		WorkspaceInternalDirectory:    internalDir,
	}
	execResRaw, execErr := hub.Send(magicevent.NewEventWithContext(
		shellevents.TopicExecuteOperation, runtimecontract.RuntimeModuleOrchestrator, runtimecontract.RuntimeModuleShell,
		magicevent.NewHeader(), ctx, shellevents.ExecuteOperationCommand{
			RuntimeOperationExecutionContext: validationSource,
			SealedOperation:                  sealedOp,
		},
	)).Get()
	if execErr != nil {
		t.Fatalf("TopicExecuteOperation: %v", execErr)
	}
	execRes := execResRaw.(shellevents.ExecuteOperationResult)
	receipt := execRes.Receipt
	if receipt.Outcome != runtimecontract.RuntimeOperationOutcomeAccepted || receipt.Evidence.OwnerRevisionSet == nil {
		t.Fatalf("CWI-A validation did not accept cleanly: %+v", receipt)
	}

	// Verify 1:1 OwnerRevisionSet includes pkg/a & pkg/atesthelper & cwi_a, and excludes pkg/b.
	recorded := make(map[string]bool, len(receipt.Evidence.OwnerRevisionSet.Entries))
	for _, entry := range receipt.Evidence.OwnerRevisionSet.Entries {
		recorded[entry.ResourceID] = true
	}
	for _, wantRef := range []string{"go.mod", "pkg/a/a.go", "pkg/a/a_test.go", "pkg/atesthelper/helper.go", cwiTarget} {
		if !recorded[wantRef] {
			t.Fatalf("OwnerRevisionSet missing %q; entries=%+v", wantRef, recorded)
		}
	}
	for _, excludedRef := range []string{"pkg/b/b.go", "pkg/b/b_test.go"} {
		if recorded[excludedRef] {
			t.Fatalf("OwnerRevisionSet unexpectedly recorded unrelated file %q", excludedRef)
		}
	}

	// Query real Shell reconciliation through Orchestrator's owner-query path.
	receiptHash := runtimecontract.StableRuntimeOperationReceiptHash(receipt)
	bindingRef := runtimecontract.RuntimeCWIReconciliationBindingRef{
		CoverageWorkItemID:    "cwi-a",
		BindingID:             "binding-cwi-a",
		BindingHash:           "binding-hash-cwi-a",
		OwnerModuleIDs:        []string{runtimecontract.RuntimeModuleShell},
		RequiredEvidenceKinds: []string{runtimecontract.EvidenceKindValidation},
		TargetRefs:            []string{cwiTarget},
	}
	baselineDigest := sha256.Sum256([]byte("closure-e2e-baseline"))
	baselineRev := hex.EncodeToString(baselineDigest[:])
	recReq := runtimecontract.RuntimeCWIReconciliationRequest{
		RequestID:                 "reconcile-closure-e2e",
		WorkspaceID:               workspaceID,
		RunID:                     runID,
		Scope:                     runtimecontract.RuntimeCWIReconciliationScopeCurrentRun,
		DefinitionRevision:        defRevision,
		BindingSetHash:            "binding-set-closure-e2e",
		Bindings:                  []runtimecontract.RuntimeCWIReconciliationBindingRef{bindingRef},
		WorkspaceBaselineRevision: baselineRev,
		WorkspaceBaselineRef:      "baseline-closure-e2e",
		Generation:                1,
	}
	ownerReq := runtimecontract.RuntimeCWIOwnerReconciliationRequest{
		WorkspaceID:                   workspaceID,
		RunID:                         runID,
		RequestID:                     recReq.RequestID,
		Generation:                    recReq.Generation,
		DefinitionRevision:            defRevision,
		WorkspaceDeliverableDirectory: deliverable,
		WorkspaceInternalDirectory:    internalDir,
		BindingSetHash:                recReq.BindingSetHash,
		OwnerModuleID:                 runtimecontract.RuntimeModuleShell,
		Binding:                       bindingRef,
		WorkspaceBaselineRevision:     baselineRev,
		WorkspaceBaselineRef:          recReq.WorkspaceBaselineRef,
		ValidationSource:              &validationSource,
		ValidationSourceReceiptHash:   receiptHash,
	}

	obs, err := queryRuntimeCWIReconciliationOwner(ctx, hub, runtimecontract.RuntimeModuleShell, ownerReq, recReq)
	if err != nil || obs.Status != runtimecontract.RuntimeCWIReconciliationObservationSatisfied {
		t.Fatalf("baseline reconciliation = %+v err=%v", obs, err)
	}

	// Simulate CWI-B modifying unrelated pkg/b -> CWI-A remains satisfied without reopen or re-execution.
	writeRepoFile("pkg/b/b.go", "package b\nfunc Other() int { return 100 }\n")
	writeRepoFile("pkg/b/extra.go", "package b\nfunc Extra() int { return 101 }\n")
	obsAfterUnrelated, err := queryRuntimeCWIReconciliationOwner(ctx, hub, runtimecontract.RuntimeModuleShell, ownerReq, recReq)
	if err != nil || obsAfterUnrelated.Status != runtimecontract.RuntimeCWIReconciliationObservationSatisfied {
		t.Fatalf("unrelated pkg/b edit invalidated CWI-A: obs=%+v err=%v", obsAfterUnrelated, err)
	}

	// Modify in-closure pkg/a -> CWI-A must reopen honestly with validation_dependencies_changed.
	writeRepoFile("pkg/a/a.go", "package a\nfunc Value() int { return 8 }\n")
	obsAfterRelated, err := queryRuntimeCWIReconciliationOwner(ctx, hub, runtimecontract.RuntimeModuleShell, ownerReq, recReq)
	if err != nil || obsAfterRelated.Status != runtimecontract.RuntimeCWIReconciliationObservationUnverifiable ||
		obsAfterRelated.OriginalDiagnostic == nil || obsAfterRelated.OriginalDiagnostic.OriginalCode != "validation_dependencies_changed" {
		t.Fatalf("in-closure pkg/a edit failed to invalidate CWI-A: obs=%+v err=%v", obsAfterRelated, err)
	}
	if len(obsAfterRelated.TargetRefs) == 0 {
		t.Fatalf("expected CWI-A target refs reported on invalidation: %+v", obsAfterRelated)
	}
}
