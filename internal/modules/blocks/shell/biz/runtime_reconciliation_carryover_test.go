package shell

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	magicevent "github.com/muidea/magicCommon/event"
	basebiz "github.com/muidea/workorch/internal/modules/base/biz"
	shellevents "github.com/muidea/workorch/internal/modules/blocks/shell/pkg/events"
	orchestratorevents "github.com/muidea/workorch/internal/modules/kernel/orchestrator/pkg/events"
	workspaceevents "github.com/muidea/workorch/internal/modules/kernel/workspace/pkg/events"
	"github.com/muidea/workorch/internal/pkg/common"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

func TestShellOwnerReconciliationCarryoverVerifiesOriginReceiptWithoutExecution(t *testing.T) {
	ctx := context.Background()
	hub := magicevent.NewHub(16)
	t.Cleanup(func() { hub.Terminate(ctx) })
	owner := &Biz{Base: basebiz.New(ModuleID, hub, nil), runtimeAdapter: NewRuntimeAdapter()}
	if err := owner.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := owner.Teardown(ctx); err != nil {
			t.Error(err)
		}
	})

	workspace := newGoValidationWorkspace(t, "package fixture\nimport \"testing\"\nfunc TestWorkOrchCWI_SHELLCARRYOVER(t *testing.T) { if 2+2 != 4 { t.Fatal(\"boom\") } }\n")
	if err := os.WriteFile(filepath.Join(workspace, "source.txt"), []byte("carryover-bytes\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	var persisted *runtimecontract.RuntimeOperationReceipt
	var persistedRunID common.RunID
	var persistedWorkspaceID common.WorkspaceID
	orchestratorObs := magicevent.NewSimpleObserver(orchestratorevents.CommandDestination, hub)
	orchestratorObs.Subscribe(orchestratorevents.TopicOrchestratorQueryRuntimeOperationReceipt, func(event magicevent.Event, result magicevent.Result) {
		query := event.Data().(orchestratorevents.QueryRuntimeOperationReceiptCommand)
		if persisted == nil || query.RunID != persistedRunID || query.WorkspaceID != persistedWorkspaceID || query.ExecutionKey != persisted.ExecutionKey {
			result.Set(orchestratorevents.QueryRuntimeOperationReceiptResult{Found: false}, nil)
			return
		}
		result.Set(orchestratorevents.QueryRuntimeOperationReceiptResult{Found: true, Receipt: persisted}, nil)
	})
	orchestratorObs.Subscribe(orchestratorevents.TopicOrchestratorCommitRuntimeOperationReceipt, func(event magicevent.Event, result magicevent.Result) {
		cmd := event.Data().(orchestratorevents.CommitRuntimeOperationReceiptCommand)
		raw, err := json.Marshal(cmd.Receipt)
		if err != nil {
			t.Fatal(err)
		}
		var loaded runtimecontract.RuntimeOperationReceipt
		if err := json.Unmarshal(raw, &loaded); err != nil {
			t.Fatal(err)
		}
		persisted = &loaded
		persistedRunID = cmd.RunID
		persistedWorkspaceID = cmd.WorkspaceID
		result.Set(orchestratorevents.CommitRuntimeOperationReceiptResult{Receipt: loaded}, nil)
	})
	t.Cleanup(func() {
		orchestratorObs.Unsubscribe(orchestratorevents.TopicOrchestratorQueryRuntimeOperationReceipt)
		orchestratorObs.Unsubscribe(orchestratorevents.TopicOrchestratorCommitRuntimeOperationReceipt)
	})

	workspaceObs := magicevent.NewSimpleObserver(workspaceevents.CommandDestination, hub)
	workspaceObs.Subscribe(workspaceevents.TopicWorkspaceCommandGet, func(event magicevent.Event, result magicevent.Result) {
		query := event.Data().(workspaceevents.GetWorkspaceCommand)
		result.Set(workspaceevents.WorkspaceResult{Workspace: &workspaceevents.Workspace{
			ID:                   query.WorkspaceID,
			DeliverableDirectory: workspace,
		}}, nil)
	})
	t.Cleanup(func() { workspaceObs.Unsubscribe(workspaceevents.TopicWorkspaceCommandGet) })

	recipe := runtimecontract.RuntimeValidationRecipe{
		ID:            "carryover-validation",
		Command:       "go",
		Args:          []string{"test", "-v", "./..."},
		TimeoutMillis: 60000,
	}
	originContext := runtimecontract.RuntimeOperationExecutionContext{
		WorkspaceID: "ws-carryover",
		RunID:       "run-origin-1",
		DispatchID:  "dispatch-1",
		OperationID: "validate-1",
		Transaction: runtimecontract.AuthorityTransaction{
			AuthoritySnapshotID: "auth-origin",
			DefinitionRevision:  "def-carryover",
		},
		Execution: runtimecontract.RuntimeOperationExecutionEnvelope{
			ExecutionKey:        "exec/ws-carryover/run-origin-1/dispatch-1/validate-1",
			Fence:               1,
			ExpectedEffectScope: runtimecontract.RuntimeEffectEphemeralSession,
		},
		TargetRefs:                    []string{"fixture_test.go"},
		EvidenceKind:                  runtimecontract.EvidenceKindValidation,
		WorkspaceDeliverableDirectory: workspace,
	}
	executeCmd := sealedShellTestCommand(
		t,
		owner.runtimeAdapter,
		originContext,
		runtimecontract.RuntimeBlockKindManagedValidationSession,
		shellevents.OperationData{ValidationRecipeID: recipe.ID},
		"implementation",
		[]runtimecontract.RuntimeValidationRecipe{recipe},
		[]string{"fixture.go", "fixture_test.go", "go.mod", "source.txt"},
	)
	execData, err := hub.Send(magicevent.NewEventWithContext(
		shellevents.TopicExecuteOperation,
		runtimecontract.RuntimeModuleOrchestrator, ModuleID, magicevent.NewHeader(), ctx, executeCmd,
	)).Get()
	if err != nil {
		t.Fatalf("execute origin validation: %v", err)
	}
	execRes := execData.(shellevents.ExecuteOperationResult)
	if execRes.Receipt.Outcome != runtimecontract.RuntimeOperationOutcomeAccepted {
		t.Fatalf("origin receipt outcome = %s, want accepted", execRes.Receipt.Outcome)
	}
	receiptHash := runtimecontract.StableRuntimeOperationReceiptHash(execRes.Receipt)

	// Block any subprocess invocation during carryover reconciliation by shadowing `go`.
	marker := filepath.Join(t.TempDir(), "unexpected-go-exec")
	fakeGo := filepath.Join(filepath.Dir(marker), "go")
	if err := os.WriteFile(fakeGo, []byte("#!/bin/sh\nprintf executed > '"+marker+"'\nexit 99\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", filepath.Dir(marker)+string(os.PathListSeparator)+os.Getenv("PATH"))

	binding := runtimecontract.RuntimeCWIReconciliationBindingRef{
		CoverageWorkItemID:    common.CoverageWorkItemID("cwi-shell-carryover"),
		BindingID:             "binding-shell-carryover",
		BindingHash:           "binding-hash-shell-carryover",
		OwnerModuleIDs:        []string{ModuleID},
		RequiredEvidenceKinds: []string{runtimecontract.EvidenceKindValidation},
		AllowedOperationKinds: []string{runtimecontract.RuntimeBlockKindManagedValidationSession},
		TargetRefs:            []string{"fixture_test.go"},
		ValidationRecipeIDs:   []string{recipe.ID},
		RequiredCheckRefs:     []string{"workorch-cwi-check-shellcarryover"},
		ValidationCheckAttestations: []runtimecontract.RuntimeValidationCheckAttestationBinding{{
			RequiredCheckRef:       "workorch-cwi-check-shellcarryover",
			ObservationProtocolRef: shellGoTestObservationProtocolRef,
			NativeCheckRef:         "TestWorkOrchCWI_SHELLCARRYOVER",
		}},
	}
	if err := binding.Validate(); err != nil {
		t.Fatal(err)
	}

	// Build ValidationSource using exact sealed operation hash & context from executeCmd.
	validationSource := executeCmd.RuntimeOperationExecutionContext.Clone()
	command := shellevents.QueryRuntimeCWIReconciliationCommand{
		WorkspaceID:                   "ws-carryover",
		RunID:                         "run-restarted-3",
		RequestID:                     "req-carryover-1",
		Generation:                    1,
		DefinitionRevision:            "def-carryover",
		BindingSetHash:                "binding-set-carryover",
		OwnerModuleID:                 ModuleID,
		Binding:                       binding,
		WorkspaceDeliverableDirectory: workspace,
		WorkspaceBaselineRevision:     "tree-carryover",
		WorkspaceBaselineRef:          "workspace-tree/tree-carryover",
		CarryoverSourceRunID:          "run-origin-1",
		ValidationSource:              &validationSource,
		ValidationSourceReceiptHash:   receiptHash,
	}

	queryFn := func(cmd shellevents.QueryRuntimeCWIReconciliationCommand) (shellevents.QueryRuntimeCWIReconciliationResult, error) {
		resp := hub.Send(magicevent.NewEventWithContext(
			shellevents.TopicQueryRuntimeCWIReconciliation,
			runtimecontract.RuntimeModuleOrchestrator, ModuleID, magicevent.NewHeader(), ctx, cmd,
		))
		data, getErr := resp.Get()
		if getErr != nil {
			return shellevents.QueryRuntimeCWIReconciliationResult{}, getErr
		}
		return data.(shellevents.QueryRuntimeCWIReconciliationResult), nil
	}

	// Unchanged workspace -> satisfied with zero subprocess invocation.
	res, qErr := queryFn(command)
	if qErr != nil {
		t.Fatalf("carryover shell query failed: %v", qErr)
	}
	if res.Observation.Status != runtimecontract.RuntimeCWIReconciliationObservationSatisfied {
		t.Fatalf("unchanged carryover status = %q (%+v), want satisfied", res.Observation.Status, res.Observation.OriginalDiagnostic)
	}
	if _, statErr := os.Stat(marker); !os.IsNotExist(statErr) {
		t.Fatalf("shell carryover unexpectedly executed subprocess: %v", statErr)
	}

	// 1-byte drift on copied input -> stale (validation_dependencies_changed).
	if err := os.WriteFile(filepath.Join(workspace, "source.txt"), []byte("carryover-bytes!"), 0o600); err != nil {
		t.Fatal(err)
	}
	driftRes, dErr := queryFn(command)
	if dErr != nil {
		t.Fatalf("drift carryover query returned error: %v", dErr)
	}
	if driftRes.Observation.Status != runtimecontract.RuntimeCWIReconciliationObservationUnverifiable ||
		driftRes.Observation.OriginalDiagnostic == nil ||
		driftRes.Observation.OriginalDiagnostic.OriginalCode != "validation_dependencies_changed" {
		t.Fatalf("drift carryover observation = %+v", driftRes.Observation)
	}

	// Wrong CarryoverSourceRunID -> rejected.
	wrongSource := command
	wrongSource.CarryoverSourceRunID = "run-other"
	if _, wErr := queryFn(wrongSource); wErr == nil {
		t.Fatal("expected mismatched CarryoverSourceRunID to be rejected")
	}

	// Batch isolation: one valid member + one missing-receipt member must not fail the healthy member.
	if err := os.WriteFile(filepath.Join(workspace, "source.txt"), []byte("carryover-bytes\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	secondReqBinding := binding
	secondReqBinding.CoverageWorkItemID = common.CoverageWorkItemID("cwi-shell-carryover-2")
	secondReqBinding.BindingID = "binding-shell-carryover-2"
	secondReqBinding.BindingHash = "binding-hash-shell-carryover-2"
	secondReqBinding.RequiredCheckRefs = []string{"workorch-cwi-check-shellcarryover-2"}
	secondReqBinding.ValidationCheckAttestations = []runtimecontract.RuntimeValidationCheckAttestationBinding{{
		RequiredCheckRef:       "workorch-cwi-check-shellcarryover-2",
		ObservationProtocolRef: shellGoTestObservationProtocolRef,
		NativeCheckRef:         "TestWorkOrchCWI_SHELLCARRYOVER2",
	}}
	if err := secondReqBinding.Validate(); err != nil {
		t.Fatal(err)
	}
	secondSource := validationSource.Clone()
	secondSource.OperationID = "op-missing-receipt"
	secondSource.Execution.ExecutionKey = "exec/ws-carryover/run-origin-1/dispatch-1/op-missing-receipt"
	secondSource.CoverageWorkItemIDs = []common.CoverageWorkItemID{secondReqBinding.CoverageWorkItemID}
	batchContract := runtimecontract.RuntimeCWIReconciliationContract{
		SchemaVersion:      runtimecontract.RuntimeCWIReconciliationContractSchemaCurrent,
		DefinitionRevision: command.DefinitionRevision,
		Bindings:           []runtimecontract.RuntimeCWIReconciliationBindingRef{binding, secondReqBinding},
	}.Normalized()
	batchContract.BindingSetHash = runtimecontract.StableRuntimeCWIReconciliationContractHash(batchContract)
	batchRequest := runtimecontract.RuntimeCWIReconciliationRequest{
		RequestID:                 "req-carryover-batch-1",
		WorkspaceID:               command.WorkspaceID,
		RunID:                     command.RunID,
		Scope:                     runtimecontract.RuntimeCWIReconciliationScopeWorkspaceFull,
		DefinitionRevision:        command.DefinitionRevision,
		BindingSetHash:            batchContract.BindingSetHash,
		Bindings:                  batchContract.Bindings,
		WorkspaceBaselineRevision: command.WorkspaceBaselineRevision,
		WorkspaceBaselineRef:      command.WorkspaceBaselineRef,
		Generation:                1,
	}
	batchCmd := shellevents.QueryRuntimeCWIReconciliationBatchCommand{
		Request: batchRequest,
		Members: []runtimecontract.RuntimeCWIOwnerReconciliationRequest{
			{
				WorkspaceID: command.WorkspaceID, RunID: command.RunID, RequestID: batchRequest.RequestID, Generation: 1,
				DefinitionRevision: command.DefinitionRevision, BindingSetHash: batchRequest.BindingSetHash, OwnerModuleID: ModuleID,
				Binding: batchRequest.Bindings[0], WorkspaceDeliverableDirectory: workspace,
				WorkspaceBaselineRevision: command.WorkspaceBaselineRevision, WorkspaceBaselineRef: command.WorkspaceBaselineRef,
				CarryoverSourceRunID: "run-origin-1", ValidationSource: &validationSource, ValidationSourceReceiptHash: receiptHash,
			},
			{
				WorkspaceID: command.WorkspaceID, RunID: command.RunID, RequestID: batchRequest.RequestID, Generation: 1,
				DefinitionRevision: command.DefinitionRevision, BindingSetHash: batchRequest.BindingSetHash, OwnerModuleID: ModuleID,
				Binding: batchRequest.Bindings[1], WorkspaceDeliverableDirectory: workspace,
				WorkspaceBaselineRevision: command.WorkspaceBaselineRevision, WorkspaceBaselineRef: command.WorkspaceBaselineRef,
				CarryoverSourceRunID: "run-origin-1", ValidationSource: &secondSource, ValidationSourceReceiptHash: strings.Repeat("a", 64),
			},
		},
	}
	if err := batchCmd.ValidateForOwner(ModuleID); err != nil {
		t.Fatalf("batchCmd.ValidateForOwner unexpected error: %v", err)
	}
	batchResp := hub.Send(magicevent.NewEventWithContext(
		shellevents.TopicQueryRuntimeCWIReconciliationBatch,
		runtimecontract.RuntimeModuleOrchestrator, ModuleID, magicevent.NewHeader(), ctx, batchCmd,
	))
	batchData, batchErr := batchResp.Get()
	if batchErr != nil {
		t.Fatalf("carryover batch query failed: %v", batchErr)
	}
	batchResult := batchData.(shellevents.QueryRuntimeCWIReconciliationBatchResult)
	if len(batchResult.Observations) != 2 {
		t.Fatalf("batch observations len = %d, want 2", len(batchResult.Observations))
	}
	if batchResult.Observations[0].Status != runtimecontract.RuntimeCWIReconciliationObservationSatisfied {
		t.Fatalf("healthy batch member 0 status = %q (%+v), want satisfied", batchResult.Observations[0].Status, batchResult.Observations[0].OriginalDiagnostic)
	}
	if batchResult.Observations[1].Status != runtimecontract.RuntimeCWIReconciliationObservationUnverifiable ||
		batchResult.Observations[1].OriginalDiagnostic == nil ||
		batchResult.Observations[1].OriginalDiagnostic.OriginalCode != "carryover_receipt_unavailable" {
		t.Fatalf("missing-receipt batch member 1 observation = %+v", batchResult.Observations[1])
	}
	if _, statErr := os.Stat(marker); !os.IsNotExist(statErr) {
		t.Fatalf("shell carryover batch unexpectedly executed subprocess: %v", statErr)
	}
}
