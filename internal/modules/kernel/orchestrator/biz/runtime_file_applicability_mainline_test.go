package orchestrator

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	magicevent "github.com/muidea/magicCommon/event"
	filebiz "github.com/muidea/workorch/internal/modules/blocks/file/biz"
	runmodel "github.com/muidea/workorch/internal/modules/blocks/run/pkg/models"
	runtime "github.com/muidea/workorch/internal/modules/kernel/orchestrator/biz/runtime"
	orchestratorevents "github.com/muidea/workorch/internal/modules/kernel/orchestrator/pkg/events"
	workspaceevents "github.com/muidea/workorch/internal/modules/kernel/workspace/pkg/events"
	"github.com/muidea/workorch/internal/pkg/common"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

// Real File execution/query, receipt adapter and SM-2 controller. The bounded
// catalog/semantic pre-seal input, Workspace directory and CAS store are explicit
// fixtures. No provider or acceptance oracle is substituted for the actual bytes.
func TestRuntimeFileMutationApplicabilityPairsActualReceiptAndSM2(t *testing.T) {
	ctx := context.Background()
	hub := magicevent.NewHub(16)
	t.Cleanup(func() { hub.Terminate(ctx) })
	directory := t.TempDir()
	beforeBytes, afterBytes := "old\r\n原文\n", "new\r\n原文\n"
	path := filepath.Join(directory, "target.txt")
	if err := os.WriteFile(path, []byte(beforeBytes), 0600); err != nil {
		t.Fatal(err)
	}
	workspace := magicevent.NewSimpleObserver(workspaceevents.CommandDestination, hub)
	if err := workspace.Subscribe(workspaceevents.TopicWorkspaceCommandGet, func(event magicevent.Event, result magicevent.Result) {
		command := event.Data().(workspaceevents.GetWorkspaceCommand)
		result.Set(workspaceevents.WorkspaceResult{Workspace: &workspaceevents.Workspace{ID: command.WorkspaceID, DeliverableDirectory: directory}}, nil)
	}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := workspace.Unsubscribe(workspaceevents.TopicWorkspaceCommandGet); err != nil {
			t.Error(err)
		}
	})
	file, err := filebiz.New(hub, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := file.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := file.Teardown(ctx); err != nil {
			t.Error(err)
		}
	})
	aggregate := runtimeAggregate(t, 1)
	aggregate.Facts = runtimeCandidateSealExactFileEditFacts(t, "target.txt")
	digest := sha256.Sum256([]byte(beforeBytes))
	aggregate.Facts.Resources.TargetSnapshots = []runtimecontract.TargetSnapshot{{TargetRef: "target.txt", Content: beforeBytes, ContentHash: hex.EncodeToString(digest[:]), ContentState: runtimecontract.SnapshotContentStateComplete}}
	repository := &runtimeReceiptSourceGuardRepository{aggregate: aggregate}
	controller, err := runtime.NewRuntimeController(repository)
	if err != nil {
		t.Fatal(err)
	}
	owner := newTestBiz(newRuntimeTestOwner(), hub, nil)
	owner.runtimeController = controller
	receipts := magicevent.NewSimpleObserver(orchestratorevents.CommandDestination, hub)
	for _, topic := range []string{orchestratorevents.TopicOrchestratorQueryRuntimeOperationReceipt, orchestratorevents.TopicOrchestratorCommitRuntimeOperationReceipt} {
		if err := receipts.Subscribe(topic, owner.handleRuntimeOperationReceipt); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := receipts.Unsubscribe(topic); err != nil {
				t.Error(err)
			}
		})
	}
	aggregate = runtimeTestPersistSealedSemanticAuthority(t, ctx, repository, aggregate)
	if _, err := beginRuntimeCandidateAttemptForTest(ctx, controller, "ws-v2", "run-v2", 0, "applicability-prefix"); err != nil {
		t.Fatal(err)
	}
	candidate := runtimecontract.RuntimeCandidate{StateChange: &runtimecontract.StateChangeCandidate{Operations: []runtimecontract.StateChangingOperation{{Operation: runtimecontract.RuntimeOperation{ID: "edit", Kind: runtimecontract.StepKindFileEdit, CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-v2"}, TargetRefs: []string{"target.txt"}, Parameters: []runtimecontract.OperationParameter{{Name: "oldText", String: &beforeBytes}, {Name: "newText", String: &afterBytes}}}}}}}
	proposal, err := admitRuntimeCandidateProposalForTest(ctx, controller, "ws-v2", "run-v2", 0, candidate)
	if err != nil || !proposal.Admission.Accepted() {
		t.Fatalf("proposal: %v %+v", err, proposal.Admission)
	}
	operation := proposal.Aggregate.CandidateAttempts[len(proposal.Aggregate.CandidateAttempts)-1].Proposal.StateChange.Operations[0].Operation
	catalog := aggregate.Facts.Resources.OperationAdmissibilities[0]
	if _, err := runtimeTestControllerRecordCandidateFeasibility(controller, ctx, "ws-v2", "run-v2", 0, runtimecontract.RuntimeCandidateFeasibilityRecord{OperationID: operation.ID, AdmissibilitySnapshotID: catalog.SnapshotID, AcquisitionBinding: catalog.AcquisitionBinding, CandidateManifestHash: runtimePendingCandidateManifestHashForBizTest(t, ctx, controller, "ws-v2", "run-v2", 0), Observation: &runtimecontract.RuntimeOwnerFeasibilityObservation{Outcome: runtimecontract.RuntimeOwnerFeasibilityFeasible}}); err != nil {
		t.Fatal(err)
	}
	sealed, err := admitAndSealRuntimeCandidateAttemptForTest(ctx, controller, "ws-v2", "run-v2", 0, candidate)
	if err != nil || !sealed.Admission.Accepted() {
		t.Fatalf("seal: %v %+v", err, sealed.Admission)
	}
	aggregate, err = runtimeTestControllerExecuteDispatch(controller, ctx, "ws-v2", "run-v2", eventRuntimeOperationExecutor{hub: hub})
	if err != nil {
		t.Fatal(err)
	}
	if len(aggregate.OperationReceipts) != 1 || len(aggregate.Facts.Evidence.Accepted) != 1 || aggregate.ActiveDispatch != nil {
		t.Fatal("original real receipt transaction incomplete")
	}
	fact := aggregate.Facts.Evidence.Accepted[0]
	if fact.ApplicabilityDependencies == nil || aggregate.Decision.State == runtimecontract.ConvergenceStateNeedAssessment {
		t.Fatal("unobserved postcondition was used as current proof")
	}
	readDigest, postDigest := sha256.Sum256([]byte(beforeBytes)), sha256.Sum256([]byte(afterBytes))
	if fact.OwnerRevisionSet.Entries[0].Revision != hex.EncodeToString(readDigest[:]) || fact.ApplicabilityDependencies.OwnerRevisionSet.Entries[0].Revision != hex.EncodeToString(postDigest[:]) {
		t.Fatal("File lost original input or actual postcondition bytes")
	}
	original := aggregate.CloneRaw()
	request, required, err := runtimeNextEvidenceApplicabilityRequestForTest(aggregate)
	if err != nil || !required || request.SourceEvidenceID != fact.ID {
		t.Fatalf("exact current query obligation: required=%v err=%v", required, err)
	}
	updated, changed, err := owner.driveRuntimeEvidenceApplicability(ctx, aggregate)
	if err != nil || !changed {
		t.Fatalf("real owner query/SM-2 handoff: %v", err)
	}
	if len(updated.Facts.EvidenceApplicabilityObservations) != 1 || len(updated.Facts.EvidenceApplicabilityDependencyPool) != 1 || !reflect.DeepEqual(updated.OperationReceipts, original.OperationReceipts) || !reflect.DeepEqual(updated.Facts.Evidence, original.Facts.Evidence) || !reflect.DeepEqual(updated.ExecutionBudget, original.ExecutionBudget) {
		t.Fatal("observation changed original receipt/effect/budget or invented postcondition")
	}
	if resolvedDeps, err := runtimecontract.ResolveRuntimeEvidenceApplicabilityDependencies(updated.Facts.EvidenceApplicabilityDependencyPool, updated.Facts.EvidenceApplicabilityObservations[0]); err != nil || !reflect.DeepEqual(resolvedDeps, &fact.ApplicabilityDependencies.OwnerRevisionSet) {
		t.Fatalf("unexpected resolved applicability dependencies: err=%v deps=%#v", err, resolvedDeps)
	}
	if _, required, err := runtimeNextEvidenceApplicabilityRequestForTest(updated); err != nil || required {
		t.Fatalf("same revision repeated owner query: %v", err)
	}
	for _, scenario := range []string{"matching", "changed", "missing"} {
		for _, afterCAS := range []bool{false, true} {
			t.Run(fmt.Sprintf("real_query_restart/%s/after_cas_%v", scenario, afterCAS), func(t *testing.T) {
				if err := os.WriteFile(path, []byte(afterBytes), 0600); err != nil {
					t.Fatal(err)
				}
				if scenario == "changed" {
					if err := os.WriteFile(path, []byte("later\x00\xffbytes"), 0600); err != nil {
						t.Fatal(err)
					}
				} else if scenario == "missing" {
					if err := os.Remove(path); err != nil {
						t.Fatal(err)
					}
				}
				repository.aggregate = original.CloneRaw()
				saves := repository.saves
				fault := &runtimeApplicabilityFaultRepository{delegate: repository, afterCAS: afterCAS}
				controller, err := runtime.NewRuntimeController(fault)
				if err != nil {
					t.Fatal(err)
				}
				owner.runtimeController = controller
				if _, _, err := owner.driveRuntimeEvidenceApplicability(ctx, original); err == nil || !fault.fired {
					t.Fatal("actual query CAS fault was not reached")
				}
				// Rebuild actual File owner and Runtime controller; restore the stored
				// opaque aggregate through raw JSON, never from a process-local cache.
				if err := file.Teardown(ctx); err != nil {
					t.Fatal(err)
				}
				file, err = filebiz.New(hub, nil)
				if err != nil {
					t.Fatal(err)
				}
				if err := file.Start(); err != nil {
					t.Fatal(err)
				}
				body, err := json.Marshal(repository.aggregate)
				if err != nil {
					t.Fatal(err)
				}
				var reload runtime.RuntimeAggregate
				if err := json.Unmarshal(body, &reload); err != nil || reload.Validate() != nil {
					t.Fatalf("reload lost original transaction: %v", err)
				}
				repository.aggregate = reload
				controller, err = runtime.NewRuntimeController(repository)
				if err != nil {
					t.Fatal(err)
				}
				owner.runtimeController = controller
				// A raw JSON reload is persistence data; recovery enters the owner
				// Load boundary to obtain this revision's ordinary query product.
				reload, err = owner.runtimeController.Load(ctx, reload.Facts.WorkspaceID, reload.Facts.RunID)
				if err != nil {
					t.Fatal(err)
				}
				result, changed, err := owner.driveRuntimeEvidenceApplicability(ctx, reload)
				if err != nil || changed == afterCAS || repository.saves != saves+1 || len(result.Facts.EvidenceApplicabilityObservations) != 1 {
					t.Fatalf("recovery repeated or lost query observation CAS: changed=%v err=%v", changed, err)
				}
				if result.Facts.EvidenceApplicabilityObservations[0].Missing != (scenario == "missing") || runtimecontract.RuntimeEvidenceHasStaleApplicability(fact, result.Facts.EvidenceApplicabilityDependencyPool, result.Facts.EvidenceApplicabilityObservations, result.Facts.EvidenceRevision) != (scenario != "matching") ||
					!reflect.DeepEqual(result.OperationReceipts, original.OperationReceipts) || !reflect.DeepEqual(result.Facts.Evidence, original.Facts.Evidence) || !reflect.DeepEqual(result.ExecutionBudget, original.ExecutionBudget) {
					t.Fatal("recovery changed original receipt/effect/budget or currentness result")
				}
			})
		}
	}
	if err := os.WriteFile(path, []byte(afterBytes), 0600); err != nil {
		t.Fatal(err)
	}
	// Changed bytes and missing are fresh actual owner results. Neither may
	// revive the original source; an I/O failure cannot create a missing fact.
	for _, scenario := range []string{"changed", "missing", "read_error"} {
		t.Run(scenario, func(t *testing.T) {
			body, _ := json.Marshal(original)
			var reload runtime.RuntimeAggregate
			if err := json.Unmarshal(body, &reload); err != nil {
				t.Fatal(err)
			}
			repository.aggregate = reload
			saves := repository.saves
			if scenario == "changed" {
				if err := os.WriteFile(path, []byte{0, 0xff, '\n'}, 0600); err != nil {
					t.Fatal(err)
				}
			} else {
				if scenario == "missing" {
					if err := os.Remove(path); err != nil {
						t.Fatal(err)
					}
				}
				if scenario == "read_error" {
					if err := os.Mkdir(path, 0700); err != nil {
						t.Fatal(err)
					}
				}
			}
			// A raw JSON reload is persistence data; recovery enters the owner
			// Load boundary to obtain this revision's ordinary query product.
			reload, err = owner.runtimeController.Load(ctx, reload.Facts.WorkspaceID, reload.Facts.RunID)
			if err != nil {
				t.Fatal(err)
			}
			result, changed, err := owner.driveRuntimeEvidenceApplicability(ctx, reload)
			if scenario == "read_error" {
				if err == nil || changed || repository.saves != saves || !reflect.DeepEqual(runtimeStateRecordFromAggregate(repository.aggregate), runtimeStateRecordFromAggregate(reload)) {
					t.Fatal("read error became missing fact or CAS")
				}
				return
			}
			if err != nil || !changed || !runtimecontract.RuntimeEvidenceHasStaleApplicability(fact, result.Facts.EvidenceApplicabilityDependencyPool, result.Facts.EvidenceApplicabilityObservations, result.Facts.EvidenceRevision) || repository.saves != saves+1 {
				t.Fatalf("actual stale observation: %v", err)
			}
			// This source has never earned CWI credit. Reopening an already-open
			// row is not a second acceptance/reopen event; stale credit is tested
			// separately against an explicit settled preimage.
			if result.Facts.Coverage[0].State == runtimecontract.RuntimeCoverageItemStateSatisfied || runtimecontract.RuntimeEvidenceHasObservedCurrentApplicability(fact, result.Facts.EvidenceApplicabilityDependencyPool, result.Facts.EvidenceApplicabilityObservations, result.Facts.EvidenceRevision) || !reflect.DeepEqual(result.OperationReceipts, original.OperationReceipts) || !reflect.DeepEqual(result.ExecutionBudget, original.ExecutionBudget) {
				t.Fatal("stale observation retained credit or discarded original effect responsibility")
			}
		})
	}
}

type runtimeApplicabilityFaultRepository struct {
	delegate runtime.RuntimeStateRepository
	afterCAS bool
	fired    bool
}

func (r *runtimeApplicabilityFaultRepository) Load(ctx context.Context, workspaceID common.WorkspaceID, runID common.RunID) (runtime.RuntimeAggregate, error) {
	return r.delegate.Load(ctx, workspaceID, runID)
}

func (r *runtimeApplicabilityFaultRepository) Save(ctx context.Context, aggregate runtime.RuntimeAggregate, expectedRevision uint64) error {
	cut := !r.fired && len(aggregate.Facts.EvidenceApplicabilityObservations) != 0
	if cut && !r.afterCAS {
		r.fired = true
		return fmt.Errorf("test interrupted before actual File applicability CAS")
	}
	if err := r.delegate.Save(ctx, aggregate, expectedRevision); err != nil {
		return err
	}
	if cut {
		r.fired = true
		return fmt.Errorf("test lost response after actual File applicability CAS")
	}
	return nil
}

// Regression test: when ReconciliationContract is present and Reconciliation.Request
// is cleared (e.g. after semantic seal or reopen supersede), SM-4 must seal the new
// reconciliation generation BEFORE observing evidence applicability so it does not
// emit a wasted wave of ReconciliationRequestHash == "" observations first.
func TestDriveOneRuntimeTransitionReconcilesBeforeApplicabilityObservation(t *testing.T) {
	ctx := context.Background()
	hub := magicevent.NewHub(16)
	t.Cleanup(func() { hub.Terminate(ctx) })
	directory := t.TempDir()
	beforeBytes, afterBytes := "old\n", "new\n"
	path := filepath.Join(directory, "target.txt")
	if err := os.WriteFile(path, []byte(beforeBytes), 0600); err != nil {
		t.Fatal(err)
	}
	workspace := magicevent.NewSimpleObserver(workspaceevents.CommandDestination, hub)
	if err := workspace.Subscribe(workspaceevents.TopicWorkspaceCommandGet, func(event magicevent.Event, result magicevent.Result) {
		command := event.Data().(workspaceevents.GetWorkspaceCommand)
		result.Set(workspaceevents.WorkspaceResult{Workspace: &workspaceevents.Workspace{ID: command.WorkspaceID, DeliverableDirectory: directory}}, nil)
	}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = workspace.Unsubscribe(workspaceevents.TopicWorkspaceCommandGet) })
	file, err := filebiz.New(hub, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := file.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = file.Teardown(ctx) })

	aggregate := runtimeAggregate(t, 1)
	aggregate.Facts = runtimeCandidateSealExactFileEditFacts(t, "target.txt")
	digest := sha256.Sum256([]byte(beforeBytes))
	aggregate.Facts.Resources.TargetSnapshots = []runtimecontract.TargetSnapshot{{TargetRef: "target.txt", Content: beforeBytes, ContentHash: hex.EncodeToString(digest[:]), ContentState: runtimecontract.SnapshotContentStateComplete}}
	repository := &runtimeReceiptSourceGuardRepository{aggregate: aggregate}
	controller, err := runtime.NewRuntimeController(repository)
	if err != nil {
		t.Fatal(err)
	}
	owner := newTestBiz(newRuntimeTestOwner(), hub, nil)
	owner.runtimeController = controller
	receipts := magicevent.NewSimpleObserver(orchestratorevents.CommandDestination, hub)
	for _, topic := range []string{orchestratorevents.TopicOrchestratorQueryRuntimeOperationReceipt, orchestratorevents.TopicOrchestratorCommitRuntimeOperationReceipt} {
		if err := receipts.Subscribe(topic, owner.handleRuntimeOperationReceipt); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = receipts.Unsubscribe(topic) })
	}

	aggregate = runtimeTestPersistSealedSemanticAuthority(t, ctx, repository, aggregate)
	if _, err := beginRuntimeCandidateAttemptForTest(ctx, controller, "ws-v2", "run-v2", 0, "applicability-prefix"); err != nil {
		t.Fatal(err)
	}
	candidate := runtimecontract.RuntimeCandidate{StateChange: &runtimecontract.StateChangeCandidate{Operations: []runtimecontract.StateChangingOperation{{Operation: runtimecontract.RuntimeOperation{ID: "edit", Kind: runtimecontract.StepKindFileEdit, CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-v2"}, TargetRefs: []string{"target.txt"}, Parameters: []runtimecontract.OperationParameter{{Name: "oldText", String: &beforeBytes}, {Name: "newText", String: &afterBytes}}}}}}}
	proposal, err := admitRuntimeCandidateProposalForTest(ctx, controller, "ws-v2", "run-v2", 0, candidate)
	if err != nil || !proposal.Admission.Accepted() {
		t.Fatalf("proposal: %v %+v", err, proposal.Admission)
	}
	operation := proposal.Aggregate.CandidateAttempts[len(proposal.Aggregate.CandidateAttempts)-1].Proposal.StateChange.Operations[0].Operation
	catalog := aggregate.Facts.Resources.OperationAdmissibilities[0]
	if _, err := runtimeTestControllerRecordCandidateFeasibility(controller, ctx, "ws-v2", "run-v2", 0, runtimecontract.RuntimeCandidateFeasibilityRecord{OperationID: operation.ID, AdmissibilitySnapshotID: catalog.SnapshotID, AcquisitionBinding: catalog.AcquisitionBinding, CandidateManifestHash: runtimePendingCandidateManifestHashForBizTest(t, ctx, controller, "ws-v2", "run-v2", 0), Observation: &runtimecontract.RuntimeOwnerFeasibilityObservation{Outcome: runtimecontract.RuntimeOwnerFeasibilityFeasible}}); err != nil {
		t.Fatal(err)
	}
	if _, err := admitAndSealRuntimeCandidateAttemptForTest(ctx, controller, "ws-v2", "run-v2", 0, candidate); err != nil {
		t.Fatal(err)
	}
	aggregate, err = runtimeTestControllerExecuteDispatch(controller, ctx, "ws-v2", "run-v2", eventRuntimeOperationExecutor{hub: hub})
	if err != nil {
		t.Fatal(err)
	}
	if aggregate.Facts.ReconciliationContract.SchemaVersion == "" {
		t.Fatal("expected sealed reconciliation contract")
	}
	if aggregate.Reconciliation.Request != nil {
		t.Fatalf("expected active reconciliation request nil before drive, got %+v", aggregate.Reconciliation.Request)
	}
	run := &runmodel.Run{
		ID:                      aggregate.Facts.RunID,
		WorkspaceID:             aggregate.Facts.WorkspaceID,
		ReconciliationRequestID: "drive-order-regression",
		ReconciliationScope:     runtimecontract.RuntimeCWIReconciliationScopeWorkspaceFull,
	}
	cmd := orchestratorevents.DriveRuntimeCommand{WorkspaceID: aggregate.Facts.WorkspaceID, RunID: aggregate.Facts.RunID}
	// Step 1: SM-4 must seal Reconciliation.Request first, without adding an empty-generation applicability observation.
	step1, err := owner.driveOneRuntimeTransition(ctx, run, aggregate, cmd, "")
	if err != nil {
		t.Fatalf("step 1 driveOneRuntimeTransition failed: %v", err)
	}
	if step1.aggregate.Reconciliation.Request == nil || step1.aggregate.Reconciliation.RequestHash == "" {
		t.Fatalf("expected step 1 to seal Reconciliation.Request before applicability observation, got=%+v", step1.aggregate.Reconciliation)
	}
	if len(step1.aggregate.Facts.EvidenceApplicabilityObservations) != 0 {
		t.Fatalf("step 1 emitted %d empty-generation applicability observations before sealing reconciliation", len(step1.aggregate.Facts.EvidenceApplicabilityObservations))
	}
	// Step 2: SM-4 observes applicability once, tagged with the active ReconciliationRequestHash.
	step2, err := owner.driveOneRuntimeTransition(ctx, run, step1.aggregate, cmd, "")
	if err != nil {
		t.Fatalf("step 2 driveOneRuntimeTransition failed: %v", err)
	}
	if len(step2.aggregate.Facts.EvidenceApplicabilityObservations) != 1 {
		t.Fatalf("expected exactly 1 applicability observation after request seal, got %d", len(step2.aggregate.Facts.EvidenceApplicabilityObservations))
	}
	if got := step2.aggregate.Facts.EvidenceApplicabilityObservations[0].Request.ReconciliationRequestHash; got != step2.aggregate.Reconciliation.RequestHash || got == "" {
		t.Fatalf("observation ReconciliationRequestHash=%q want %q", got, step2.aggregate.Reconciliation.RequestHash)
	}
	// Step 3: SM-4 observes reconciliation batch without triggering a second applicability wave.
	step3, err := owner.driveOneRuntimeTransition(ctx, run, step2.aggregate, cmd, "")
	if err != nil {
		t.Fatalf("step 3 driveOneRuntimeTransition failed: %v", err)
	}
	if step3.aggregate.Reconciliation.Batch == nil {
		t.Fatalf("expected step 3 to observe reconciliation batch")
	}
	if len(step3.aggregate.Facts.EvidenceApplicabilityObservations) != 1 {
		t.Fatalf("expected applicability observation count to stay 1 after reconciliation batch, got %d", len(step3.aggregate.Facts.EvidenceApplicabilityObservations))
	}
}

func TestDriveRuntimeFileApplicabilityReusesUnchangedPoolAndAppendsMutation(t *testing.T) {
	ctx := context.Background()
	hub := magicevent.NewHub(16)
	t.Cleanup(func() { hub.Terminate(ctx) })
	directory := t.TempDir()
	beforeBytes, afterBytes := "old\r\n原文\n", "new\r\n原文\n"
	path := filepath.Join(directory, "target.txt")
	if err := os.WriteFile(path, []byte(beforeBytes), 0600); err != nil {
		t.Fatal(err)
	}
	workspace := magicevent.NewSimpleObserver(workspaceevents.CommandDestination, hub)
	if err := workspace.Subscribe(workspaceevents.TopicWorkspaceCommandGet, func(event magicevent.Event, result magicevent.Result) {
		command := event.Data().(workspaceevents.GetWorkspaceCommand)
		result.Set(workspaceevents.WorkspaceResult{Workspace: &workspaceevents.Workspace{ID: command.WorkspaceID, DeliverableDirectory: directory}}, nil)
	}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = workspace.Unsubscribe(workspaceevents.TopicWorkspaceCommandGet) })
	file, err := filebiz.New(hub, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := file.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = file.Teardown(ctx) })

	aggregate := runtimeAggregate(t, 1)
	aggregate.Facts = runtimeCandidateSealExactFileEditFacts(t, "target.txt")
	digest := sha256.Sum256([]byte(beforeBytes))
	aggregate.Facts.Resources.TargetSnapshots = []runtimecontract.TargetSnapshot{{TargetRef: "target.txt", Content: beforeBytes, ContentHash: hex.EncodeToString(digest[:]), ContentState: runtimecontract.SnapshotContentStateComplete}}
	repository := &runtimeReceiptSourceGuardRepository{aggregate: aggregate}
	controller, err := runtime.NewRuntimeController(repository)
	if err != nil {
		t.Fatal(err)
	}
	owner := newTestBiz(newRuntimeTestOwner(), hub, nil)
	owner.runtimeController = controller
	receipts := magicevent.NewSimpleObserver(orchestratorevents.CommandDestination, hub)
	for _, topic := range []string{orchestratorevents.TopicOrchestratorQueryRuntimeOperationReceipt, orchestratorevents.TopicOrchestratorCommitRuntimeOperationReceipt} {
		if err := receipts.Subscribe(topic, owner.handleRuntimeOperationReceipt); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = receipts.Unsubscribe(topic) })
	}
	aggregate = runtimeTestPersistSealedSemanticAuthority(t, ctx, repository, aggregate)
	if _, err := beginRuntimeCandidateAttemptForTest(ctx, controller, "ws-v2", "run-v2", 0, "applicability-pool-reuse"); err != nil {
		t.Fatal(err)
	}
	candidate := runtimecontract.RuntimeCandidate{StateChange: &runtimecontract.StateChangeCandidate{Operations: []runtimecontract.StateChangingOperation{{Operation: runtimecontract.RuntimeOperation{ID: "edit", Kind: runtimecontract.StepKindFileEdit, CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-v2"}, TargetRefs: []string{"target.txt"}, Parameters: []runtimecontract.OperationParameter{{Name: "oldText", String: &beforeBytes}, {Name: "newText", String: &afterBytes}}}}}}}
	proposal, err := admitRuntimeCandidateProposalForTest(ctx, controller, "ws-v2", "run-v2", 0, candidate)
	if err != nil || !proposal.Admission.Accepted() {
		t.Fatalf("proposal: %v %+v", err, proposal.Admission)
	}
	operation := proposal.Aggregate.CandidateAttempts[len(proposal.Aggregate.CandidateAttempts)-1].Proposal.StateChange.Operations[0].Operation
	catalog := aggregate.Facts.Resources.OperationAdmissibilities[0]
	if _, err := runtimeTestControllerRecordCandidateFeasibility(controller, ctx, "ws-v2", "run-v2", 0, runtimecontract.RuntimeCandidateFeasibilityRecord{OperationID: operation.ID, AdmissibilitySnapshotID: catalog.SnapshotID, AcquisitionBinding: catalog.AcquisitionBinding, CandidateManifestHash: runtimePendingCandidateManifestHashForBizTest(t, ctx, controller, "ws-v2", "run-v2", 0), Observation: &runtimecontract.RuntimeOwnerFeasibilityObservation{Outcome: runtimecontract.RuntimeOwnerFeasibilityFeasible}}); err != nil {
		t.Fatal(err)
	}
	if _, err := admitAndSealRuntimeCandidateAttemptForTest(ctx, controller, "ws-v2", "run-v2", 0, candidate); err != nil {
		t.Fatal(err)
	}
	aggregate, err = runtimeTestControllerExecuteDispatch(controller, ctx, "ws-v2", "run-v2", eventRuntimeOperationExecutor{hub: hub})
	if err != nil {
		t.Fatal(err)
	}
	fact := aggregate.Facts.Evidence.Accepted[0]

	first, changed, err := owner.driveRuntimeEvidenceApplicability(ctx, aggregate)
	if err != nil || !changed || len(first.Facts.EvidenceApplicabilityDependencyPool) != 1 || len(first.Facts.EvidenceApplicabilityObservations) != 1 {
		t.Fatalf("first observation failed: err=%v changed=%v pool=%d obs=%d", err, changed, len(first.Facts.EvidenceApplicabilityDependencyPool), len(first.Facts.EvidenceApplicabilityObservations))
	}

	// Simulate next reconciliation generation on unchanged file via real SM-4 transition:
	// observation appends cleanly and reuses pool index 0.
	runGen2 := &runmodel.Run{
		ID:                      first.Facts.RunID,
		WorkspaceID:             first.Facts.WorkspaceID,
		ReconciliationRequestID: "pool-reuse-gen-2",
		ReconciliationScope:     runtimecontract.RuntimeCWIReconciliationScopeWorkspaceFull,
	}
	cmd := orchestratorevents.DriveRuntimeCommand{WorkspaceID: first.Facts.WorkspaceID, RunID: first.Facts.RunID}
	gen2Sealed, err := owner.driveOneRuntimeTransition(ctx, runGen2, first, cmd, "")
	if err != nil || gen2Sealed.aggregate.Reconciliation.RequestHash == "" {
		t.Fatalf("gen2 transition failed: err=%v hash=%q", err, gen2Sealed.aggregate.Reconciliation.RequestHash)
	}
	second, changed, err := owner.driveRuntimeEvidenceApplicability(ctx, gen2Sealed.aggregate)
	if err != nil || !changed {
		t.Fatalf("second matching observation failed: err=%v changed=%v", err, changed)
	}
	if len(second.Facts.EvidenceApplicabilityDependencyPool) != 1 || len(second.Facts.EvidenceApplicabilityObservations) != 2 {
		t.Fatalf("expected pool reuse across generations (pool=1 obs=2), got pool=%d obs=%d", len(second.Facts.EvidenceApplicabilityDependencyPool), len(second.Facts.EvidenceApplicabilityObservations))
	}
	if idx := second.Facts.EvidenceApplicabilityObservations[1].DependenciesPoolIndex; idx == nil || *idx != 0 {
		t.Fatalf("expected second observation to reuse pool index 0, got %v", idx)
	}
	if runtimecontract.RuntimeEvidenceHasStaleApplicability(fact, second.Facts.EvidenceApplicabilityDependencyPool, second.Facts.EvidenceApplicabilityObservations, second.Facts.EvidenceRevision) {
		t.Fatal("unchanged dependency set unexpectedly flagged stale")
	}

	// Complete gen2 batch, mutate target.txt on disk, start gen3: pool appends entry 1 and marks source stale.
	gen2Batched, err := owner.driveOneRuntimeTransition(ctx, runGen2, second, cmd, "")
	if err != nil || gen2Batched.aggregate.Reconciliation.Batch == nil {
		t.Fatalf("gen2 batch failed: err=%v batch=%v", err, gen2Batched.aggregate.Reconciliation.Batch)
	}
	if err := os.WriteFile(path, []byte("mutated-after-proof"), 0600); err != nil {
		t.Fatal(err)
	}
	runGen3 := &runmodel.Run{
		ID:                      first.Facts.RunID,
		WorkspaceID:             first.Facts.WorkspaceID,
		ReconciliationRequestID: "pool-reuse-gen-3",
		ReconciliationScope:     runtimecontract.RuntimeCWIReconciliationScopeWorkspaceFull,
	}
	cmdGen3 := orchestratorevents.DriveRuntimeCommand{
		WorkspaceID:              first.Facts.WorkspaceID,
		RunID:                    first.Facts.RunID,
		ReconciliationRequestID:  "pool-reuse-gen-3",
		ReconciliationGeneration: 3,
	}
	gen3Sealed, err := owner.driveOneRuntimeTransition(ctx, runGen3, gen2Batched.aggregate, cmdGen3, "")
	if err != nil || gen3Sealed.aggregate.Reconciliation.RequestHash == "" || gen3Sealed.aggregate.Reconciliation.RequestHash == gen2Sealed.aggregate.Reconciliation.RequestHash {
		t.Fatalf("gen3 transition failed: err=%v hash=%q", err, gen3Sealed.aggregate.Reconciliation.RequestHash)
	}
	third, changed, err := owner.driveRuntimeEvidenceApplicability(ctx, gen3Sealed.aggregate)
	if err != nil || !changed {
		t.Fatalf("third mutated observation failed: err=%v changed=%v", err, changed)
	}
	if len(third.Facts.EvidenceApplicabilityDependencyPool) != 2 || len(third.Facts.EvidenceApplicabilityObservations) != 3 {
		t.Fatalf("expected new pool entry on mutation (pool=2 obs=3), got pool=%d obs=%d", len(third.Facts.EvidenceApplicabilityDependencyPool), len(third.Facts.EvidenceApplicabilityObservations))
	}
	if idx := third.Facts.EvidenceApplicabilityObservations[2].DependenciesPoolIndex; idx == nil || *idx != 1 {
		t.Fatalf("expected third observation to reference pool index 1, got %v", idx)
	}
	if !runtimecontract.RuntimeEvidenceHasStaleApplicability(fact, third.Facts.EvidenceApplicabilityDependencyPool, third.Facts.EvidenceApplicabilityObservations, third.Facts.EvidenceRevision) {
		t.Fatal("expected mutated dependency pool entry to trigger stale applicability")
	}
}
