package orchestrator

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	magicevent "github.com/muidea/magicCommon/event"
	filebiz "github.com/muidea/workorch/internal/modules/blocks/file/biz"
	runtime "github.com/muidea/workorch/internal/modules/kernel/orchestrator/biz/runtime"
	orchestratorevents "github.com/muidea/workorch/internal/modules/kernel/orchestrator/pkg/events"
	workspaceevents "github.com/muidea/workorch/internal/modules/kernel/workspace/pkg/events"
	"github.com/muidea/workorch/internal/pkg/common"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

func TestRuntimeFileFeasibilityToChangeReviewEndToEndSealsExecutionPreimage(t *testing.T) {
	beforeContent := "  package main\r\nfunc existing() string { return \"old\" }\r\n"
	beforeHash := runtimecontract.RuntimeValidationInputContentHash(beforeContent)

	cases := []struct {
		name      string
		kind      string
		wantAfter string
		wantProof bool
		buildOp   func(target, baseHash string) runtimecontract.RuntimeOperation
	}{
		{
			name:      "file_edit_without_replay_proof",
			kind:      runtimecontract.StepKindFileEdit,
			wantAfter: "  package main\r\nfunc existing() string { return \"edited\" }\r\n",
			wantProof: false,
			buildOp: func(target, baseHash string) runtimecontract.RuntimeOperation {
				oldText, newText := `"old"`, `"edited"`
				return runtimecontract.RuntimeOperation{
					ID: "edit-1", Kind: runtimecontract.StepKindFileEdit, TargetRefs: []string{target},
					CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-v2"},
					Parameters: []runtimecontract.OperationParameter{
						{Name: "oldText", String: &oldText},
						{Name: "newText", String: &newText},
						{Name: "baseHash", String: &baseHash},
					},
				}
			},
		},
		{
			name:      "patch_apply_text_replace",
			kind:      runtimecontract.RuntimeBlockKindPatchApply,
			wantAfter: "  package main\r\nfunc existing() string { return \"replaced\" }\r\n",
			wantProof: true,
			buildOp: func(target, baseHash string) runtimecontract.RuntimeOperation {
				patchType, oldText, newText := "text_replace", `"old"`, `"replaced"`
				return runtimecontract.RuntimeOperation{
					ID: "patch-text-1", Kind: runtimecontract.RuntimeBlockKindPatchApply, TargetRefs: []string{target},
					CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-v2"},
					Parameters: []runtimecontract.OperationParameter{
						{Name: "patchType", String: &patchType},
						{Name: "oldText", String: &oldText},
						{Name: "newText", String: &newText},
						{Name: "baseHash", String: &baseHash},
					},
				}
			},
		},
		{
			name:      "patch_apply_file_write",
			kind:      runtimecontract.RuntimeBlockKindPatchApply,
			wantAfter: "package main\nfunc rewritten() {}\n",
			wantProof: true,
			buildOp: func(target, baseHash string) runtimecontract.RuntimeOperation {
				patchType, content := "file_write", "package main\nfunc rewritten() {}\n"
				return runtimecontract.RuntimeOperation{
					ID: "patch-write-1", Kind: runtimecontract.RuntimeBlockKindPatchApply, TargetRefs: []string{target},
					CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-v2"},
					Parameters: []runtimecontract.OperationParameter{
						{Name: "patchType", String: &patchType},
						{Name: "content", String: &content},
						{Name: "baseHash", String: &baseHash},
					},
				}
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			hub := magicevent.NewHub(16)
			t.Cleanup(func() { hub.Terminate(ctx) })

			directory := t.TempDir()
			target := "cmd/main.go"
			fullPath := filepath.Join(directory, target)
			if err := os.MkdirAll(filepath.Dir(fullPath), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(fullPath, []byte(beforeContent), 0o600); err != nil {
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
			aggregate.Facts = runtimeCandidateSealExactFileEditFacts(t, target)
			aggregate.Definition.CapabilityContract = []string{runtimecontract.StepKindFileEdit, runtimecontract.RuntimeBlockKindPatchApply}

			acq, err := AcquireRuntimeOperationAdmissibilityPrerequisite(ctx, hub, runtimecontract.RuntimeOperationAdmissibilityRequest{
				WorkspaceID: "ws-v2", RunID: "run-v2", AuthoritySnapshotID: aggregate.Decision.AuthoritySnapshot.ID,
				PrerequisiteID:                "test-semantic-" + runtimecontract.RuntimeModuleFile,
				OwnerModuleID:                 runtimecontract.RuntimeModuleFile,
				WorkspaceDeliverableDirectory: directory,
				RequiredKinds:                 []string{runtimecontract.StepKindFileEdit, runtimecontract.RuntimeBlockKindPatchApply},
				RequiredTargetRefs:            []string{target},
				MaxItems:                      4,
			})
			if err != nil {
				t.Fatalf("AcquireRuntimeOperationAdmissibilityPrerequisite: %v", err)
			}
			catalog := acq.Admissibility
			aggregate.Facts.Resources.OperationAdmissibilities = []runtimecontract.RuntimeOperationAdmissibility{catalog}
			aggregate.Facts.Prerequisites.Satisfied = []runtimecontract.RuntimePrerequisite{runtimeOperationAdmissibilityPrerequisite(catalog)}
			aggregate.Facts.Resources.PrerequisiteObservations = []runtimecontract.RuntimePrerequisiteObservation{runtimeFileAdmissibilityObservation(catalog)}
			// Leave TargetSnapshots empty deliberately (matching run-002's non-snapshotted target path).
			aggregate.Facts.Resources.TargetSnapshots = nil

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
				topicName := topic
				t.Cleanup(func() { _ = receipts.Unsubscribe(topicName) })
			}
			aggregate = runtimeTestPersistSealedSemanticAuthority(t, ctx, repository, aggregate)
			aggregate.Decision, err = runtimecontract.SealRuntimeDecision(aggregate.Facts, runtimecontract.RuntimeDecision{
				State: runtimecontract.ConvergenceStateNeedStateChange,
				Focus: aggregate.Facts.Focus,
				RequiredOutput: runtimecontract.RequiredOutputContract{
					AcceptedKinds:        []string{runtimecontract.StepKindFileEdit, runtimecontract.RuntimeBlockKindPatchApply},
					AcceptedEffectScopes: []runtimecontract.RuntimeEffectScope{runtimecontract.RuntimeEffectWorkspaceDurable},
					RequiredEffectScopes: []runtimecontract.RuntimeEffectScope{runtimecontract.RuntimeEffectWorkspaceDurable},
					CoverageWorkItemIDs:  append([]common.CoverageWorkItemID(nil), aggregate.Facts.Focus.CoverageWorkItemIDs...),
					TargetRefs:           []string{target},
				},
			}, aggregate.Decision.AuthoritySnapshot.Attempt)
			if err != nil {
				t.Fatalf("SealRuntimeDecision: %v", err)
			}
			expectedRev := aggregate.StateRevision
			aggregate.StateRevision = expectedRev + 1
			if err := repository.Save(ctx, aggregate, expectedRev); err != nil {
				t.Fatalf("save NeedStateChange aggregate: %v", err)
			}

			if _, err := beginRuntimeCandidateAttemptForTest(ctx, controller, "ws-v2", "run-v2", 0, "preimage-e2e"); err != nil {
				t.Fatal(err)
			}
			op := tc.buildOp(target, beforeHash)
			candidate := runtimecontract.RuntimeCandidate{
				StateChange: &runtimecontract.StateChangeCandidate{
					Operations: []runtimecontract.StateChangingOperation{{Operation: op}},
				},
			}
			proposal, err := admitRuntimeCandidateProposalForTest(ctx, controller, "ws-v2", "run-v2", 0, candidate)
			if err != nil || !proposal.Admission.Accepted() {
				t.Fatalf("proposal: %v %+v", err, proposal.Admission)
			}
			persistedOp := proposal.Aggregate.CandidateAttempts[len(proposal.Aggregate.CandidateAttempts)-1].Proposal.StateChange.Operations[0].Operation
			manifestHash := runtimePendingCandidateManifestHashForBizTest(t, ctx, controller, "ws-v2", "run-v2", 0)
			var manifest *runtimecontract.RuntimeCandidateContractManifest
			for _, session := range proposal.Aggregate.CandidateRequestSessions {
				if session.ManifestHash == manifestHash && session.CandidateManifest != nil {
					manifest = session.CandidateManifest
					break
				}
			}
			if manifest == nil {
				t.Fatalf("missing pending candidate manifest %q in sessions: %+v", manifestHash, proposal.Aggregate.CandidateRequestSessions)
			}
			var opAuth runtimecontract.RuntimeCandidateOperationManifest
			for _, authOp := range manifest.Operations {
				if authOp.Kind == tc.kind {
					opAuth = authOp
					break
				}
			}
			if opAuth.Kind == "" {
				t.Fatalf("manifest missing %s authorization: %+v", tc.kind, manifest.Operations)
			}
			probeReq := runtimecontract.RuntimeOperationFeasibilityRequest{
				WorkspaceID: "ws-v2", RunID: "run-v2", Transaction: aggregate.Decision.AuthorityTransaction(),
				WorkspaceDeliverableDirectory: directory, Operation: persistedOp, Admissibility: catalog,
				CapabilityStateBinding: catalog.AcquisitionBinding, CandidateManifestHash: manifest.Hash,
				OperationAuthorization: opAuth,
			}
			obs, err := ProbeRuntimeOperationFeasibility(ctx, hub, probeReq)
			if err != nil {
				t.Fatalf("ProbeRuntimeOperationFeasibility: %v", err)
			}
			if obs.Outcome != runtimecontract.RuntimeOwnerFeasibilityFeasible {
				t.Fatalf("expected feasible outcome, got %+v", obs)
			}
			if tc.wantProof != (obs.ReplayProof != nil) {
				t.Fatalf("ReplayProof presence=%v, want %v", obs.ReplayProof != nil, tc.wantProof)
			}
			if obs.Preimage == nil || obs.Preimage.TargetRef != target || obs.Preimage.ContentHash != beforeHash || obs.Preimage.Content != beforeContent {
				t.Fatalf("unexpected probed Preimage: %+v", obs.Preimage)
			}
			replayObs, err := ProbeRuntimeOperationFeasibility(ctx, hub, probeReq)
			if err != nil || !reflect.DeepEqual(obs, replayObs) {
				t.Fatalf("duplicate feasibility probe drifted: err=%v got=%+v want=%+v", err, replayObs, obs)
			}

			ownerObservation, err := runtimecontract.RuntimeOwnerFeasibilityObservationFromOperation(obs)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := runtimeTestControllerRecordCandidateFeasibility(controller, ctx, "ws-v2", "run-v2", 0, runtimecontract.RuntimeCandidateFeasibilityRecord{
				OperationID:             persistedOp.ID,
				AdmissibilitySnapshotID: catalog.SnapshotID,
				AcquisitionBinding:      catalog.AcquisitionBinding,
				CandidateManifestHash:   obs.CandidateManifestHash,
				Observation:             &ownerObservation,
				ReplayProof:             obs.ReplayProof,
				Preimage:                obs.Preimage,
			}); err != nil {
				t.Fatalf("recordCandidateFeasibilities: %v", err)
			}
			sealed, err := admitAndSealRuntimeCandidateAttemptForTest(ctx, controller, "ws-v2", "run-v2", 0, candidate)
			if err != nil || !sealed.Admission.Accepted() || sealed.Aggregate.ActiveDispatch == nil {
				t.Fatalf("seal: %v %+v", err, sealed.Admission)
			}
			sealedExec := sealed.Aggregate.ActiveDispatch.OperationExecutions[0]
			if sealedExec.Preimage == nil || sealedExec.Preimage.Content != beforeContent {
				t.Fatalf("sealed dispatch lost Preimage: %+v", sealedExec)
			}
			if sealed.Aggregate.ActiveDispatch.ImplementationWorkCommitment != nil {
				t.Fatal("expected nil ImplementationWorkCommitment")
			}

			executed, err := runtimeTestControllerExecuteDispatch(controller, ctx, "ws-v2", "run-v2", eventRuntimeOperationExecutor{hub: hub})
			if err != nil {
				t.Fatalf("ExecuteDispatch: %v", err)
			}
			if len(executed.OperationReceipts) != 1 || executed.OperationReceipts[0].BeforeHash != beforeHash {
				t.Fatalf("unexpected operation receipts: %+v", executed.OperationReceipts)
			}

			currentFiles := []runtimecontract.RuntimeValidationInputReviewFile{{
				TargetRef:   target,
				ContentHash: runtimecontract.RuntimeValidationInputContentHash(tc.wantAfter),
				Content:     tc.wantAfter,
			}}
			review, err := runtime.ChangeReviewContext(executed, currentFiles)
			if err != nil || len(review.Changes) != 1 || review.Changes[0].Baseline == nil || review.Changes[0].Baseline.Content != beforeContent {
				t.Fatalf("ChangeReviewContext failed: %+v err=%v", review, err)
			}

			surface := runtimecontract.RuntimeValidationSurface{
				GenerationContext:            &runtimecontract.RuntimeValidationGenerationContext{Files: currentFiles},
				ProofRequirementPreparations: []runtimecontract.RuntimeValidationProofPreparation{{CoverageWorkItemID: "cwi-v2"}},
			}
			reviewCatalog := runtimecontract.RuntimeOperationAdmissibility{ValidationSurfaces: []runtimecontract.RuntimeValidationSurface{surface}}

			candidateReview, err := runtime.CandidateChangeReviewContext(executed, runtimecontract.RuntimeCandidateContext{
				RequiredState: runtimecontract.ConvergenceStateNeedAssessment,
				Focus:         runtimecontract.CoverageFocus{CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-v2"}},
				Resources:     runtimecontract.RuntimeResourceFacts{OperationAdmissibilities: []runtimecontract.RuntimeOperationAdmissibility{reviewCatalog}},
			})
			if err != nil || candidateReview == nil || !reflect.DeepEqual(review.Changes, candidateReview.Changes) {
				t.Fatalf("CandidateChangeReviewContext failed: got=%+v err=%v", candidateReview, err)
			}

			semanticReview, err := runtime.SemanticChangeReviewContext(executed, runtimecontract.RuntimeSemanticPlanRequestContext{
				PlanStep: runtimecontract.RuntimeSemanticPlanStepCoverageOrder,
				WorkContext: &runtimecontract.RuntimeSemanticWorkContext{
					Content: &runtimecontract.RuntimeImplementationWorkContent{
						ProtocolRef:      runtimecontract.RuntimeImplementationWorkContentV1,
						ManifestRevision: "tree-after",
						Snapshots: []runtimecontract.TargetSnapshot{{
							TargetRef: target, Content: tc.wantAfter,
							ContentHash: currentFiles[0].ContentHash, ContentState: runtimecontract.SnapshotContentStateComplete,
							Size: int64(len(tc.wantAfter)),
						}},
					},
				},
			}, runtimecontract.RuntimeSemanticPlanManifest{
				OwnerFactDependencyCatalogs: []runtimecontract.RuntimeOperationAdmissibility{reviewCatalog},
				ProofObligations: []runtimecontract.RuntimeSemanticProofObligation{{
					CoverageWorkItemID: "cwi-v2",
					ImplementationWork: &runtimecontract.RuntimeSemanticImplementationWork{PurposeChoiceOnly: true},
				}},
			})
			if err != nil || semanticReview == nil || !reflect.DeepEqual(review.Changes, semanticReview.Changes) {
				t.Fatalf("SemanticChangeReviewContext failed: got=%+v err=%v", semanticReview, err)
			}
		})
	}
}
