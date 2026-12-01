package runtime

import (
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"testing"

	"github.com/muidea/workorch/internal/pkg/common"
	rc "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

func changeReviewFixture() (RuntimeAggregate, []rc.RuntimeValidationInputReviewFile) {
	a := RuntimeAggregate{Definition: rc.RuntimeDefinitionContext{Revision: "definition"}, Facts: rc.RuntimeFacts{WorkspaceID: "ws", RunID: "run"}}
	var files []rc.RuntimeValidationInputReviewFile
	// More than the general recent-16 window. The first four are auxiliary
	// dispatches and deliberately do not appear in ImplementationWork.Rounds.
	for i := range 21 {
		target := fmt.Sprintf("resource-%02d", i)
		body := fmt.Sprintf("original %d", i)
		op := rc.RuntimeOperation{ID: fmt.Sprintf("op-%d", i), Kind: rc.StepKindFileWrite, TargetRefs: []string{target}, Parameters: []rc.OperationParameter{{Name: "content", String: &body}}}
		key := fmt.Sprintf("exec-%d", i)
		r := rc.RuntimeOperationReceipt{ExecutionKey: key, Fence: 1, OperationID: op.ID, Outcome: rc.RuntimeOperationOutcomeAccepted, ObservedEffectScope: rc.RuntimeEffectWorkspaceDurable, Changed: true, TargetRefs: op.TargetRefs, AfterHash: rc.RuntimeValidationInputContentHash(body)}
		a.OperationReceipts = append(a.OperationReceipts, r)
		a.CompletedDispatches = append(a.CompletedDispatches, rc.RuntimeDispatchRecord{ID: fmt.Sprintf("dispatch-%d", i), WorkspaceID: "ws", RunID: "run", Candidate: rc.RuntimeCandidate{StateChange: &rc.StateChangeCandidate{Operations: []rc.StateChangingOperation{{Operation: op}}}}, OperationExecutions: []rc.RuntimeOperationExecutionRecord{{OperationID: op.ID, OperationHash: rc.StableRuntimeOperationHash(op), ExecutionKey: key, Fence: 1, State: rc.OperationExecutionEvidenceCommitted, OwnerReceiptRef: "runtime-receipt/" + key, OwnerReceiptHash: rc.StableRuntimeOperationReceiptHash(r)}}})
		files = append(files, rc.RuntimeValidationInputReviewFile{TargetRef: target, Content: body, ContentHash: r.AfterHash})
	}
	return a, files
}
func TestChangeReviewIncludesAuxiliaryEffectsOutsideRecentHistoryAndConsumesOnce(t *testing.T) {
	a, files := changeReviewFixture()
	before, _ := json.Marshal(a)
	c, err := ChangeReviewContext(a, files)
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Changes) != 21 || c.Changes[0].ExecutionKey != "exec-0" {
		t.Fatal("lost initial auxiliary creation")
	}
	after, _ := json.Marshal(a)
	if string(before) != string(after) {
		t.Fatal("projection changed owner result")
	}
	raw, _ := json.Marshal(a)
	var restored RuntimeAggregate
	if json.Unmarshal(raw, &restored) != nil {
		t.Fatal("reload")
	}
	again, err := ChangeReviewContext(restored, files)
	if err != nil || !reflect.DeepEqual(c, again) {
		t.Fatal("duplicate/reload changed projection", err)
	}
	*c.Changes[0].Operation.Parameters[0].String = "changed clone only"
	if *a.CompletedDispatches[0].Candidate.StateChange.Operations[0].Operation.Parameters[0].String == "changed clone only" {
		t.Fatal("operation parameters alias committed owner source")
	}
	c.Current[0].Content = "mutated"
	if files[0].Content == "mutated" {
		t.Fatal("mutable source alias")
	}
	for _, mutation := range []string{"receipt", "source", "fence", "duplicate", "workspace", "drift", "missing-preimage", "operation"} {
		t.Run(mutation, func(t *testing.T) {
			a, files := changeReviewFixture()
			switch mutation {
			case "receipt":
				a.OperationReceipts[0].AfterHash = "bad"
			case "source":
				a.CompletedDispatches = a.CompletedDispatches[1:]
			case "fence":
				a.CompletedDispatches[0].OperationExecutions[0].Fence++
			case "duplicate":
				a.CompletedDispatches = append(a.CompletedDispatches, a.CompletedDispatches[0])
			case "workspace":
				a.CompletedDispatches[0].WorkspaceID = "other"
			case "operation":
				a.CompletedDispatches[0].Candidate.StateChange.Operations[0].Operation.Kind = rc.StepKindFileRead
			case "drift":
				files[0].Content += "new"
				// Keep the original hash: corrupt bytes, not a legitimate new owner fact.
			case "missing-preimage":
				a.OperationReceipts[0].BeforeHash = "unavailable"
				a.CompletedDispatches[0].OperationExecutions[0].OwnerReceiptHash = rc.StableRuntimeOperationReceiptHash(a.OperationReceipts[0])
			}
			if _, err := ChangeReviewContext(a, files); err == nil {
				t.Fatal("invalid source accepted")
			}
		})
	}
}
func TestChangeReviewFixedLiveOwnerArchive(t *testing.T) {
	path := os.Getenv("WORKORCH_WORK_COMPILER_ARCHIVE")
	if path == "" {
		t.Skip("explicit protected offline archive only")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var runs map[string]struct{ RuntimeState rc.RuntimeStateRecord }
	if err = json.Unmarshal(raw, &runs); err != nil {
		t.Fatal(err)
	}
	a, err := ReadCommittedRuntimeOwnerStateRecord(runs["run-001"].RuntimeState)
	if err != nil {
		t.Fatal("formal owner read", err)
	}
	last := a.SemanticPlanning.History[len(a.SemanticPlanning.History)-1].Snapshot
	scope := last.Manifest.ProofObligations[0].ImplementationWork.Scope.Content
	var files []rc.RuntimeValidationInputReviewFile
	for _, s := range scope.Snapshots {
		files = append(files, rc.RuntimeValidationInputReviewFile{TargetRef: s.TargetRef, Content: s.Content, ContentHash: s.ContentHash})
	}
	c, err := ChangeReviewContext(a, files)
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Changes) != 29 || len(c.Current) != 9 {
		t.Fatalf("fixed corpus incomplete: %d mutations/%d files", len(c.Changes), len(c.Current))
	}
	t.Log("all 29 original effects, including four auxiliary creates, are preserved without provider calls, effects or historical readjudgment")
}

func TestChangeReviewNewCurrentFactDoesNotRewriteHistoricalReceipt(t *testing.T) {
	a, files := changeReviewFixture()
	original := a.OperationReceipts[0]
	files[0].Content = "new independent owner observation"
	files[0].ContentHash = rc.RuntimeValidationInputContentHash(files[0].Content)
	c, err := ChangeReviewContext(a, files)
	if err != nil || c.Changes[0].AfterHash == c.Current[0].ContentHash || !reflect.DeepEqual(original, a.OperationReceipts[0]) {
		t.Fatal("current applicability was confused with historical result", err)
	}
	// Unrelated dispatches are not re-admitted while selecting this scope.
	a.CompletedDispatches = append(a.CompletedDispatches, rc.RuntimeDispatchRecord{OperationExecutions: []rc.RuntimeOperationExecutionRecord{{ExecutionKey: "unrelated"}, {ExecutionKey: "unrelated"}}})
	if _, err = ChangeReviewContext(a, files); err != nil {
		t.Fatal("unrelated history was made a new admission gate", err)
	}
	for _, state := range []rc.ConvergenceState{rc.ConvergenceStateNeedPrerequisite, rc.ConvergenceStateComplete, rc.ConvergenceStateFailed} {
		if c, err := CandidateChangeReviewContext(a, rc.RuntimeCandidateContext{RequiredState: state}); err != nil || c != nil {
			t.Fatal("unrelated candidate stage received corpus")
		}
	}
	c, err = SemanticChangeReviewContext(a, rc.RuntimeSemanticPlanRequestContext{PlanStep: rc.RuntimeSemanticPlanStepCoverageOrder}, rc.RuntimeSemanticPlanManifest{})
	if err != nil || c != nil {
		t.Fatal("ordinary coverage ordering received source corpus")
	}
}

func TestChangeReviewExistingTargetUsesSealedPreimageAndRejectsMissingSource(t *testing.T) {
	body := "original existing resource\r\n"
	before := rc.RuntimeValidationInputContentHash(body)
	newFixture := func() (RuntimeAggregate, []rc.RuntimeValidationInputReviewFile) {
		a, files := changeReviewFixture()
		a.OperationReceipts[0].BeforeHash = before
		a.CompletedDispatches[0].OperationExecutions[0].OwnerReceiptHash = rc.StableRuntimeOperationReceiptHash(a.OperationReceipts[0])
		a.CompletedDispatches[0].OperationExecutions[0].Preimage = &rc.RuntimeValidationInputReviewFile{TargetRef: files[0].TargetRef, ContentHash: before, Content: body}
		return a, files
	}
	a, files := newFixture()
	c, err := ChangeReviewContext(a, files)
	if err != nil || c.Changes[0].Baseline == nil || c.Changes[0].Baseline.Content != body {
		t.Fatal("original sealed preimage missing", err)
	}
	clone := c.Clone()
	clone.Changes[0].Baseline.Content = "tampered"
	if c.Changes[0].Baseline.Content != body || clone.Validate("ws", "run", "definition") == nil {
		t.Fatal("baseline alias or corruption accepted")
	}
	for name, mutate := range map[string]func(*RuntimeAggregate, []rc.RuntimeValidationInputReviewFile){
		"missing": func(a *RuntimeAggregate, _ []rc.RuntimeValidationInputReviewFile) {
			a.CompletedDispatches[0].OperationExecutions[0].Preimage = nil
		},
		"altered_content": func(a *RuntimeAggregate, _ []rc.RuntimeValidationInputReviewFile) {
			a.CompletedDispatches[0].OperationExecutions[0].Preimage.Content += "tampered"
		},
		"wrong_target": func(a *RuntimeAggregate, _ []rc.RuntimeValidationInputReviewFile) {
			a.CompletedDispatches[0].OperationExecutions[0].Preimage.TargetRef = "other-target"
		},
		"invalid_utf8": func(a *RuntimeAggregate, _ []rc.RuntimeValidationInputReviewFile) {
			bad := "bad\xff\xfe"
			badHash := rc.RuntimeValidationInputContentHash(bad)
			a.OperationReceipts[0].BeforeHash = badHash
			a.CompletedDispatches[0].OperationExecutions[0].OwnerReceiptHash = rc.StableRuntimeOperationReceiptHash(a.OperationReceipts[0])
			a.CompletedDispatches[0].OperationExecutions[0].Preimage = &rc.RuntimeValidationInputReviewFile{TargetRef: files[0].TargetRef, ContentHash: badHash, Content: bad}
		},
	} {
		t.Run(name, func(t *testing.T) {
			badAgg, badFiles := newFixture()
			mutate(&badAgg, badFiles)
			if _, err := ChangeReviewContext(badAgg, badFiles); err == nil {
				t.Fatalf("expected %s preimage defect to fail closed", name)
			}
		})
	}
}

func TestChangeReviewStageSelectionUsesExactCWIAndOwnerDependencyCorpus(t *testing.T) {
	a, files := changeReviewFixture()
	surface := rc.RuntimeValidationSurface{GenerationContext: &rc.RuntimeValidationGenerationContext{Files: files[:1]}, ProofRequirementPreparations: []rc.RuntimeValidationProofPreparation{{CoverageWorkItemID: "selected"}}}
	catalog := rc.RuntimeOperationAdmissibility{ValidationSurfaces: []rc.RuntimeValidationSurface{surface}}
	c := rc.RuntimeCandidateContext{RequiredState: rc.ConvergenceStateNeedAssessment, Focus: rc.CoverageFocus{CoverageWorkItemIDs: []common.CoverageWorkItemID{"selected"}}, Resources: rc.RuntimeResourceFacts{OperationAdmissibilities: []rc.RuntimeOperationAdmissibility{catalog}}}
	projected, err := CandidateChangeReviewContext(a, c)
	if err != nil || projected == nil || len(projected.Current) != 1 || len(projected.Changes) != 1 {
		t.Fatal("assessment lost exact current scope", err)
	}
	c.Focus.CoverageWorkItemIDs = []common.CoverageWorkItemID{"other"}
	if projected, err = CandidateChangeReviewContext(a, c); err != nil || projected != nil {
		t.Fatal("foreign CWI corpus included", err)
	}
	for _, state := range []rc.ConvergenceState{
		rc.ConvergenceStateNeedStateChange,
		rc.ConvergenceStateNeedValidation,
		rc.ConvergenceStateNeedGovernance,
	} {
		excluded := c
		excluded.RequiredState = state
		excluded.Focus.CoverageWorkItemIDs = []common.CoverageWorkItemID{"selected"}
		if projected, err = CandidateChangeReviewContext(a, excluded); err != nil || projected != nil {
			t.Fatalf("non-assessment candidate state %q received changeReview: %+v err=%v", state, projected, err)
		}
	}
	manifest := rc.RuntimeSemanticPlanManifest{ProofObligations: []rc.RuntimeSemanticProofObligation{{CoverageWorkItemID: "selected"}}, OwnerFactDependencyCatalogs: []rc.RuntimeOperationAdmissibility{catalog}}
	context := rc.RuntimeSemanticPlanRequestContext{PlanStep: rc.RuntimeSemanticPlanStepProofBatch, BatchCoverageWorkItemIDs: []common.CoverageWorkItemID{"selected"}}
	if projected, err = SemanticChangeReviewContext(a, context, manifest); err != nil || projected != nil {
		t.Fatalf("proof_batch without WorkContext received changeReview: %+v err=%v", projected, err)
	}
	context.WorkContext = &rc.RuntimeSemanticWorkContext{
		Content: &rc.RuntimeImplementationWorkContent{
			ProtocolRef:      rc.RuntimeImplementationWorkContentV1,
			ManifestRevision: "tree-1",
			Snapshots: []rc.TargetSnapshot{{
				TargetRef: files[0].TargetRef, Content: files[0].Content, ContentHash: files[0].ContentHash,
				ContentState: rc.SnapshotContentStateComplete, Size: int64(len(files[0].Content)),
			}},
		},
	}
	if projected, err = SemanticChangeReviewContext(a, context, manifest); err != nil || projected != nil {
		t.Fatalf("proof_batch with WorkContext received changeReview: %+v err=%v", projected, err)
	}
	ordinary := context
	ordinary.PlanStep = rc.RuntimeSemanticPlanStepCoverageOrder
	if projected, err = SemanticChangeReviewContext(a, ordinary, manifest); err != nil || projected != nil {
		t.Fatalf("ordinary coverage_order with WorkContext received changeReview: %+v err=%v", projected, err)
	}
	purposeManifest := manifest
	purposeManifest.ProofObligations = []rc.RuntimeSemanticProofObligation{{
		CoverageWorkItemID: "selected",
		ImplementationWork: &rc.RuntimeSemanticImplementationWork{PurposeChoiceOnly: true},
	}}
	if projected, err = SemanticChangeReviewContext(a, ordinary, purposeManifest); err != nil || projected == nil || len(projected.Changes) != 1 {
		t.Fatalf("purpose choice coverage_order with WorkContext lost changeReview sources: %+v err=%v", projected, err)
	}
	context.BatchCoverageWorkItemIDs = []common.CoverageWorkItemID{"other"}
	context.WorkContext = nil
	if projected, err = SemanticChangeReviewContext(a, context, manifest); err != nil || projected != nil {
		t.Fatal("unselected batch source escaped scope", err)
	}
}

func TestSemanticChangeReviewContextIncludesPreviousRoundReviewSnapshots(t *testing.T) {
	a := RuntimeAggregate{
		Definition: rc.RuntimeDefinitionContext{Revision: "definition"},
		Facts:      rc.RuntimeFacts{WorkspaceID: "ws", RunID: "run"},
	}
	target := "checks/input_test.go"
	beforeBody := "package checks\n// before trimpath fix\n"
	afterBody := "package checks\n// after trimpath fix\n"
	beforeHash := rc.RuntimeValidationInputContentHash(beforeBody)
	afterHash := rc.RuntimeValidationInputContentHash(afterBody)
	op := rc.RuntimeOperation{
		ID:         "op-1",
		Kind:       rc.StepKindFileEdit,
		TargetRefs: []string{target},
		Parameters: []rc.OperationParameter{
			{Name: "oldText", String: &beforeBody},
			{Name: "newText", String: &afterBody},
		},
	}
	receipt := rc.RuntimeOperationReceipt{
		ExecutionKey:        "exec-round-1",
		Fence:               1,
		OperationID:         op.ID,
		Outcome:             rc.RuntimeOperationOutcomeAccepted,
		ObservedEffectScope: rc.RuntimeEffectWorkspaceDurable,
		Changed:             true,
		TargetRefs:          []string{target},
		BeforeHash:          beforeHash,
		AfterHash:           afterHash,
	}
	a.OperationReceipts = []rc.RuntimeOperationReceipt{receipt}
	a.CompletedDispatches = []rc.RuntimeDispatchRecord{{
		ID:          "dispatch-1",
		WorkspaceID: "ws",
		RunID:       "run",
		Candidate:   rc.RuntimeCandidate{StateChange: &rc.StateChangeCandidate{Operations: []rc.StateChangingOperation{{Operation: op}}}},
		OperationExecutions: []rc.RuntimeOperationExecutionRecord{{
			OperationID:      op.ID,
			OperationHash:    rc.StableRuntimeOperationHash(op),
			ExecutionKey:     receipt.ExecutionKey,
			Fence:            receipt.Fence,
			State:            rc.OperationExecutionEvidenceCommitted,
			OwnerReceiptRef:  "runtime-receipt/" + receipt.ExecutionKey,
			OwnerReceiptHash: rc.StableRuntimeOperationReceiptHash(receipt),
			Preimage:         &rc.RuntimeValidationInputReviewFile{TargetRef: target, ContentHash: beforeHash, Content: beforeBody},
		}},
	}}

	ordinaryBody := "package main\n"
	ordinaryHash := rc.RuntimeValidationInputContentHash(ordinaryBody)
	manifest := rc.RuntimeSemanticPlanManifest{
		WorkspaceID: "ws",
		RunID:       "run",
		ProofObligations: []rc.RuntimeSemanticProofObligation{{
			CoverageWorkItemID: "cwi-003",
			ImplementationWork: &rc.RuntimeSemanticImplementationWork{
				PurposeChoiceOnly: true,
			},
		}},
	}
	workContext := &rc.RuntimeSemanticWorkContext{
		Content: &rc.RuntimeImplementationWorkContent{
			ProtocolRef:        rc.RuntimeImplementationWorkContentV1,
			ManifestRevision:   "tree-v2",
			ExcludedTargetRefs: []string{target},
			Snapshots:          []rc.TargetSnapshot{{TargetRef: "main.go", Content: ordinaryBody, ContentHash: ordinaryHash, ContentState: rc.SnapshotContentStateComplete, Size: int64(len(ordinaryBody))}},
			ReviewSnapshots:    []rc.TargetSnapshot{{TargetRef: target, Content: afterBody, ContentHash: afterHash, ContentState: rc.SnapshotContentStateComplete, Size: int64(len(afterBody))}},
		},
	}

	got, err := SemanticChangeReviewContext(a, rc.RuntimeSemanticPlanRequestContext{
		PlanStep:    rc.RuntimeSemanticPlanStepCoverageOrder,
		WorkContext: workContext,
	}, manifest)
	if err != nil {
		t.Fatalf("SemanticChangeReviewContext: %v", err)
	}
	if got == nil || len(got.Current) != 2 || len(got.Changes) != 1 {
		t.Fatalf("ChangeReview = %+v, want 2 current files and 1 change edge", got)
	}
	if got.Current[0].TargetRef != target || got.Current[0].Content != afterBody || got.Current[0].ContentHash != afterHash {
		t.Fatalf("ChangeReview.Current[0] = %+v, want %s afterBody", got.Current[0], target)
	}
	if got.Changes[0].TargetRef != target || got.Changes[0].Baseline == nil || got.Changes[0].Baseline.Content != beforeBody {
		t.Fatalf("ChangeReview.Changes[0] = %+v, want exact baseline beforeBody", got.Changes[0])
	}
}
