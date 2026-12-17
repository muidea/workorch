package workorchruntimecontract

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/muidea/workorch/internal/pkg/common"
)

func testCarryoverDigestHex(seed string) string {
	sum := sha256.Sum256([]byte(seed))
	return hex.EncodeToString(sum[:])
}

func testCarryoverStateRecord() RuntimeStateRecord {
	source := terminalResultCompilerSource()
	source.StateRevision = 2
	source.Facts.Coverage[0].State = RuntimeCoverageItemStateSatisfied
	source.Facts.Coverage[0].CWIConvergenceState = RuntimeCWIConvergenceStateSettled
	source.Facts.Coverage[0].LastAssessmentID = "carryover/run-prev/assess-1"
	source.Facts.Coverage[0].FocusID = "carryover-focus/run-test/cwi-1"
	binding := CoverageEvidenceBinding{
		ID:                 "carryover-binding/run-test/cwi-1/abc",
		FocusID:            source.Facts.Coverage[0].FocusID,
		CoverageWorkItemID: source.Facts.Coverage[0].ID,
		DefinitionRevision: source.Facts.DefinitionRevision,
		Proofs: []CoverageEvidenceProof{{
			EvidenceKind:          EvidenceKindValidation,
			RequiredEffectScopes:  []RuntimeEffectScope{RuntimeEffectNone},
			AllowedOperationKinds: []string{StepKindFileRead},
		}},
		TargetRefs:            []string{"subject.go"},
		ProspectiveTargetRefs: []string{"subject.go"},
	}
	binding.Hash = StableCoverageEvidenceBindingHash(binding)
	ref := RuntimeCWIBindingRefForCoverageBinding(binding, testCarryoverDigestHex("manifest"))
	source.Facts.Coverage[0].CurrentBindingRef = &ref
	source.Facts.Coverage[0].BindingLineage = []RuntimeCWIBindingRef{ref}
	source.Facts.Focus = CoverageFocus{
		ID:                       source.Facts.Coverage[0].FocusID,
		SliceID:                  source.Facts.Coverage[0].SliceID,
		CoverageWorkItemIDs:      []common.CoverageWorkItemID{source.Facts.Coverage[0].ID},
		RequiredEvidenceKinds:    []string{EvidenceKindValidation},
		TargetRefs:               []string{"subject.go"},
		ProspectiveTargetRefs:    []string{"subject.go"},
		CoverageEvidenceBindings: []CoverageEvidenceBinding{binding},
	}
	source.Facts.Coverage[0].PredecessorCarryover = &RuntimePredecessorCarryoverProof{
		PredecessorRunID:         "run-prev",
		OriginRunID:              "run-origin",
		PredecessorStateRevision: 9,
		PredecessorBindingID:     "binding-prev-1",
		PredecessorBindingHash:   "binding-hash-prev-1",
		PredecessorAssessmentID:  "assess-1",
		PredecessorEvidenceRefs:  []string{"ev-prev-1"},
		ValidationSource: &RuntimeOperationExecutionContext{
			WorkspaceID:  source.Facts.WorkspaceID,
			RunID:        "run-origin",
			DispatchID:   "dispatch-1",
			OperationID:  "op-1",
			TargetRefs:   []string{"subject.go"},
			EvidenceKind: EvidenceKindValidation,
			Execution: RuntimeOperationExecutionEnvelope{
				ExecutionKey:        fmt.Sprintf("exec/%s/run-origin/dispatch-1/op-1", source.Facts.WorkspaceID),
				Fence:               1,
				OperationHash:       "op-hash-1",
				ExpectedEffectScope: RuntimeEffectNone,
				IdempotencyClass:    RuntimeOperationIdempotencySafeToReplay,
				AuthorityHash:       "auth-hash-1",
			},
			Transaction: AuthorityTransaction{
				AuthoritySnapshotID:       "auth-1",
				FocusID:                   "focus-origin-1",
				State:                     ConvergenceStateNeedValidation,
				RequiredOutputHash:        "req-out-1",
				DefinitionRevision:        source.Facts.DefinitionRevision,
				EvidenceRevision:          "ev-rev-1",
				CapabilityStateHash:       "cap-hash-1",
				PrerequisiteFreshnessHash: "prereq-hash-1",
			},
		},
		ValidationSourceReceiptHash: testCarryoverDigestHex("receipt"),
		ExpectedFileDigests: []RuntimeCarryoverFileDigest{{
			Path:   "subject.go",
			SHA256: testCarryoverDigestHex("subject-content"),
		}},
		ReconciliationRequestID: "req-carryover-1",
		ReconciliationBatchHash: "batch-hash-1",
		FreshObservationRef:     "obs-ref-1",
		VerifiedAtStateRevision: 2,
		Active:                  true,
	}
	source.PredecessorCarryover = &RuntimePredecessorCarryoverLedger{
		Phase:                       RuntimePredecessorCarryoverPhaseCompleted,
		PredecessorRunID:            "run-prev",
		RequestID:                   "req-carryover-1",
		BatchHash:                   "batch-hash-1",
		AdmittedCoverageWorkItemIDs: []common.CoverageWorkItemID{source.Facts.Coverage[0].ID},
		VerifiedAtStateRevision:     2,
	}
	source.Decision.State = ConvergenceStateComplete
	source.Decision.Terminal = &RuntimeTerminalDecision{Code: "completed", Summary: "done"}
	return source
}

func TestRuntimePredecessorCarryoverValidationStreamHashAndTransitionImmutability(t *testing.T) {
	source := testCarryoverStateRecord()

	var buf bytes.Buffer
	layout, err := WriteRuntimeStateRecordJSONWithPreimage(&buf, source, nil, nil, nil)
	if err != nil {
		t.Fatalf("WriteRuntimeStateRecordJSONWithPreimage: %v", err)
	}
	if !layout.Fields[27].Present || layout.Fields[27].End <= layout.Fields[27].Start || !bytes.Contains(buf.Bytes(), []byte(`"PredecessorCarryover"`)) {
		t.Fatalf("missing PredecessorCarryover streaming span: %+v", layout.Fields[27])
	}
	var buf2 bytes.Buffer
	if err := WriteRuntimeStateRecordJSON(&buf2, source); err != nil || !bytes.Equal(buf.Bytes(), buf2.Bytes()) {
		t.Fatalf("streaming JSON instability: eq=%v err=%v", bytes.Equal(buf.Bytes(), buf2.Bytes()), err)
	}

	// Reopening may retire Active true -> false without violating transition immutability.
	retired := source.Clone()
	retired.StateRevision = source.StateRevision + 1
	retired.Decision.State = ConvergenceStateNeedStateChange
	retired.Decision.Terminal = nil
	retired.Facts.Coverage[0].State = RuntimeCoverageItemStateOpen
	retired.Facts.Coverage[0].CWIConvergenceState = RuntimeCWIConvergenceStateReopened
	retired.Facts.Coverage[0].CurrentBindingRef = nil
	retired.Facts.Coverage[0].PredecessorCarryover.Active = false
	diff := ComputeRuntimeStateTransitionDiff(source, retired)
	if !diff.FactsCoverage {
		t.Fatalf("expected coverage diff on Active true -> false retirement: %+v", diff)
	}
	if err := ValidateRuntimeCommittedHistoryTransitionWithDiff(source, retired, diff); err != nil {
		t.Fatalf("expected active carryover retirement transition to succeed, got %v", err)
	}

	// Mutating PredecessorCarryover proof fields (e.g. ExpectedFileDigests) after commit must fail.
	tampered := source.Clone()
	tampered.StateRevision = source.StateRevision + 1
	tampered.Facts.Coverage[0].PredecessorCarryover.ExpectedFileDigests[0].SHA256 = testCarryoverDigestHex("tampered")
	tamperedDiff := ComputeRuntimeStateTransitionDiff(source, tampered)
	if err := ValidateRuntimeCommittedHistoryTransitionWithDiff(source, tampered, tamperedDiff); err == nil {
		t.Fatal("expected tampered carryover proof to fail committed transition guard")
	}

	// Changing PredecessorCarryover ledger after completion must fail.
	ledgerTampered := source.Clone()
	ledgerTampered.StateRevision = source.StateRevision + 1
	ledgerTampered.PredecessorCarryover.BatchHash = "tampered-batch"
	ledgerDiff := ComputeRuntimeStateTransitionDiff(source, ledgerTampered)
	if !ledgerDiff.PredecessorCarryover {
		t.Fatal("expected PredecessorCarryover diff flag to be true")
	}
	if err := ValidateRuntimeCommittedHistoryTransitionWithDiff(source, ledgerTampered, ledgerDiff); err == nil {
		t.Fatal("expected tampered carryover ledger to fail committed transition guard")
	}

	// Uncompleted carryover without Run ledger cannot survive on coverage row.
	invalid := source.Clone()
	invalid.PredecessorCarryover = nil
	if err := validateRuntimePredecessorCarryoverState(invalid.PredecessorCarryover, invalid.Facts); err == nil {
		t.Fatal("expected orphan CWI carryover proof without Run ledger to fail")
	}
}

func TestRuntimePredecessorCarryoverContractParityIgnoresGlobalOpRevision(t *testing.T) {
	pred := testRuntimeFacts()
	pred.DefinitionSeed.CoverageItems = []RuntimeCoverageItem{{
		ID:          "cwi-1",
		SliceID:     "slice-1",
		SourceScope: "dodItem",
		SourceID:    "requirement-1",
		TargetText:  "原验收要求",
	}}
	pred.DefinitionFocuses = []RuntimeDefinitionFocus{{
		ID:                    "def-focus-1",
		SliceID:               "slice-1",
		CoverageWorkItemIDs:   []common.CoverageWorkItemID{"cwi-1"},
		RequiredEvidenceKinds: []string{EvidenceKindValidation},
		AcceptedStepKinds:     []string{RuntimeBlockKindManagedValidationSession},
		ValidationRecipeID:    "recipe-1",
	}}
	pred.Slices = []RuntimeAcceptanceSlice{{
		ID:                    "slice-1",
		CoverageWorkItemIDs:   []common.CoverageWorkItemID{"cwi-1"},
		RequiredEvidenceKinds: []string{EvidenceKindValidation},
		CompletionPolicy:      RuntimeAcceptanceSliceCompletionAll,
		ResultPolicy:          RuntimeAcceptanceSliceResultAllowed,
	}}
	curr := pred.Clone()
	pred.Activation.ExecutionContract.OperationContractRevision = "op-contract-v1"
	curr.Activation.ExecutionContract.OperationContractRevision = "op-contract-v2"

	ok, code, reason := RuntimeCWIContractParityForCarryover(pred, curr, "cwi-1")
	if !ok {
		t.Fatalf("expected CWI parity despite global OperationContractRevision change, got %s: %s", code, reason)
	}

	currModified := curr.Clone()
	currModified.DefinitionFocuses[0].ValidationRecipeID = "recipe-modified"
	ok, code, _ = RuntimeCWIContractParityForCarryover(pred, currModified, "cwi-1")
	if ok || code != "definition_focus_contract_changed" {
		t.Fatalf("expected definition_focus_contract_changed, got ok=%v code=%q", ok, code)
	}

	currRepairExpanded := curr.Clone()
	currRepairExpanded.DefinitionFocuses[0].ValidationFailureRepairConvergence = &RuntimeValidationFailureRepairConvergence{
		MaxAttempts: 10,
		Routes: []RuntimeValidationFailureRepairRoute{{
			ID:                                        "diagnostic-deadline-exceeded-to-implementation-work",
			TriggerOwnerModuleID:                      RuntimeModuleShell,
			TriggerOperationKind:                      RuntimeBlockKindManagedValidationSession,
			TriggerDiagnosticClass:                    ValidationDiagnosticOutputInconclusive,
			TriggerEvidenceTargetType:                 ValidationEvidenceTargetValidationOutput,
			TriggerOwnerDiagnosticCode:                "validation_failure_deadline_exceeded",
			RepairEvidenceKind:                        EvidenceKindStateChange,
			RepairOwnerModuleID:                       RuntimeModuleFile,
			RepairOperationKinds:                      []string{StepKindFileEdit, StepKindFileWrite},
			RepairTargetPolicy:                        RuntimeOperationTargetPolicyExistingOwnerScope,
			RepairTargetRole:                          "deliverable_implementation",
			RepairDeclarationTargetSelectorRef:        "file/workspace_deliverable",
			RepairDeclarationTargetSelectorOwnerRef:   "software-dev",
			RepairDeclarationTargetSelectorSubjectRef: "dodItem_implementation",
			RepairOperationTargetSelectorRef:          "workspace-relative-existing-file-target",
			ReopenImplementationWork:                  true,
		}},
	}
	ok, code, reason = RuntimeCWIContractParityForCarryover(pred, currRepairExpanded, "cwi-1")
	if !ok {
		t.Fatalf("expected CWI parity when only ValidationFailureRepairConvergence changed, got %s: %s", code, reason)
	}
}

func TestRuntimePredecessorCarryoverTerminalResultCompilationAndApplicability(t *testing.T) {
	source := testCarryoverStateRecord()
	before := source.Clone()
	material, err := DeriveRuntimeTerminalResultMaterialFromState(source)
	if err != nil {
		t.Fatalf("DeriveRuntimeTerminalResultMaterialFromState failed for carryover state: %v", err)
	}
	if err := material.RuntimeCloseout.Validate(); err != nil {
		t.Fatalf("RuntimeCloseout.Validate failed for carryover state: %v", err)
	}
	if !material.DoDAssessment.Satisfied || material.RuntimeCloseout.TerminalOutcome.Kind != TerminalOutcomeKindCompleted {
		t.Fatalf("expected satisfied completed result material, got %+v", material)
	}
	if len(material.RuntimeCloseout.RequirementOutcomes) != 1 || material.RuntimeCloseout.RequirementOutcomes[0].AssessmentState != RuntimeRequirementSatisfied {
		t.Fatalf("unexpected requirement outcomes: %+v", material.RuntimeCloseout.RequirementOutcomes)
	}
	if !reflect.DeepEqual(before, source) {
		t.Fatal("terminal compilation mutated carryover source")
	}

	// Inactive (reopened) carryover proof without fresh Run assessment must not compile a satisfied outcome.
	reopened := source.Clone()
	reopened.Facts.Coverage[0].State = RuntimeCoverageItemStateOpen
	reopened.Facts.Coverage[0].CWIConvergenceState = RuntimeCWIConvergenceStateReopened
	reopened.Facts.Coverage[0].CurrentBindingRef = nil
	reopened.Facts.Coverage[0].PredecessorCarryover.Active = false
	reopenedMaterial, err := DeriveRuntimeTerminalResultMaterialFromState(reopened)
	if err != nil {
		t.Fatalf("unexpected error compiling reopened outcome: %v", err)
	}
	if len(reopenedMaterial.RuntimeCloseout.RequirementOutcomes) != 1 ||
		reopenedMaterial.RuntimeCloseout.RequirementOutcomes[0].AssessmentState != RuntimeRequirementUnassessed ||
		len(reopenedMaterial.DoDAssessment.Items) != 1 ||
		reopenedMaterial.DoDAssessment.Items[0].State != "unassessed" {
		t.Fatalf("expected reopened carryover outcome not to be satisfied: %+v", reopenedMaterial)
	}

	// Active carryover proof without completed Run PredecessorCarryover ledger must fail terminal applicability.
	tamperedActive := source.Clone()
	tamperedActive.PredecessorCarryover = nil
	if _, err := DeriveRuntimeTerminalResultMaterialFromState(tamperedActive); err == nil {
		t.Fatal("expected active carryover proof without Run ledger to fail terminal applicability")
	}
}

func TestRuntimePredecessorCarryoverTerminalSourceObligationsCloseout(t *testing.T) {
	source := terminalSourceObligationFixture(t)
	source.StateRevision = 2
	source.Facts.Evidence.Accepted = nil
	source.CompletedDispatches = nil
	itemID := source.Facts.Coverage[0].ID
	source.Facts.Coverage[0].LastAssessmentID = "carryover/run-prev/assess-1"
	source.Facts.Coverage[0].EvidenceRefs = nil
	source.Facts.Coverage[0].PredecessorCarryover = &RuntimePredecessorCarryoverProof{
		PredecessorRunID:         "run-prev",
		OriginRunID:              "run-origin",
		PredecessorStateRevision: 8,
		PredecessorBindingID:     "binding-prev",
		PredecessorBindingHash:   "binding-hash-prev",
		PredecessorEvidenceRefs:  []string{"evidence"},
		ExpectedFileDigests: []RuntimeCarryoverFileDigest{{
			Path:   "target",
			SHA256: testCarryoverDigestHex("target-content"),
		}},
		ReconciliationRequestID: "req-carryover-source-1",
		ReconciliationBatchHash: "batch-hash-source-1",
		FreshObservationRef:     "obs-carryover-source-1",
		VerifiedAtStateRevision: 2,
		Active:                  true,
	}
	source.PredecessorCarryover = &RuntimePredecessorCarryoverLedger{
		Phase:                       RuntimePredecessorCarryoverPhaseCompleted,
		PredecessorRunID:            "run-prev",
		RequestID:                   "req-carryover-source-1",
		BatchHash:                   "batch-hash-source-1",
		AdmittedCoverageWorkItemIDs: []common.CoverageWorkItemID{itemID},
		VerifiedAtStateRevision:     2,
	}
	source.Decision.Terminal = &RuntimeTerminalDecision{Code: "completed", Summary: "done"}

	material, err := DeriveRuntimeTerminalResultMaterialFromState(source)
	if err != nil {
		t.Fatalf("DeriveRuntimeTerminalResultMaterialFromState failed for carryover source obligations: %v", err)
	}
	if err := material.RuntimeCloseout.Validate(); err != nil {
		t.Fatalf("RuntimeCloseout.Validate failed for carryover source obligations: %v", err)
	}
	if len(material.RuntimeCloseout.RequirementOutcomes) != 1 {
		t.Fatalf("unexpected requirement outcomes: %+v", material.RuntimeCloseout.RequirementOutcomes)
	}
	outcome := material.RuntimeCloseout.RequirementOutcomes[0]
	if len(outcome.SourceObligations) != 2 {
		t.Fatalf("expected 2 source obligations, got %+v", outcome.SourceObligations)
	}
	for _, ob := range outcome.SourceObligations {
		if ob.CoverageState != RuntimeRequirementCovered || ob.AssessmentState != RuntimeRequirementSatisfied {
			t.Fatalf("expected satisfied source obligation for active carryover, got %+v", ob)
		}
		if !reflect.DeepEqual(ob.AcceptedEvidenceRefs, []string{"obs-carryover-source-1"}) {
			t.Fatalf("source obligation AcceptedEvidenceRefs = %v, want [obs-carryover-source-1]", ob.AcceptedEvidenceRefs)
		}
	}

	// Reopened (Active: false) carryover must not satisfy SourceObligations.
	reopened := source.Clone()
	reopened.Facts.Coverage[0].State = RuntimeCoverageItemStateOpen
	reopened.Facts.Coverage[0].CWIConvergenceState = RuntimeCWIConvergenceStateReopened
	reopened.Facts.Coverage[0].CurrentBindingRef = nil
	reopened.Facts.Coverage[0].PredecessorCarryover.Active = false
	reopenedMaterial, err := DeriveRuntimeTerminalResultMaterialFromState(reopened)
	if err != nil {
		t.Fatalf("DeriveRuntimeTerminalResultMaterialFromState failed for reopened source obligations: %v", err)
	}
	for _, ob := range reopenedMaterial.RuntimeCloseout.RequirementOutcomes[0].SourceObligations {
		if ob.AssessmentState == RuntimeRequirementSatisfied {
			t.Fatalf("reopened carryover must not satisfy source obligation: %+v", ob)
		}
	}
}

func TestExtractRuntimeCarryoverFileDigestsFromOwnerRevisionSet(t *testing.T) {
	shaA := testCarryoverDigestHex("a.go")
	shaB := testCarryoverDigestHex("b.go")
	set := &RuntimeOwnerRevisionSet{
		DefinitionRevision: "def-1",
		Entries: []RuntimeOwnerRevisionRef{
			{OwnerKind: "capability", OwnerInstanceID: RuntimeModuleFile + "/ws-1", ResourceKind: string(RuntimeResourceWorkspaceTarget), ResourceID: "b.go", Revision: shaB},
			{OwnerKind: "capability", OwnerInstanceID: RuntimeModuleFile + "/ws-1", ResourceKind: "workspace_target_content", ResourceID: "a.go", Revision: strings.ToUpper(shaA)},
			{OwnerKind: "capability", OwnerInstanceID: RuntimeModuleShell + "/ws-1", ResourceKind: string(RuntimeResourceWorkspaceTarget), ResourceID: "workorch_validation/test.go", Revision: testCarryoverDigestHex("shell-copy")},
			{OwnerKind: "capability", OwnerInstanceID: RuntimeModuleFile + "/ws-1", ResourceKind: "workspace_target_absent", ResourceID: "missing.go", Revision: "absent"},
			{ResourceKind: "non_file", ResourceID: "ignored", Revision: shaA},
		},
	}
	digests := ExtractRuntimeCarryoverFileDigestsFromOwnerRevisionSet(set)
	want := []RuntimeCarryoverFileDigest{
		{Path: "a.go", SHA256: shaA},
		{Path: "b.go", SHA256: shaB},
	}
	if !reflect.DeepEqual(digests, want) {
		t.Fatalf("extracted digests = %+v, want %+v", digests, want)
	}
}

func TestRuntimePredecessorCarryoverHistoricalHandoffAcceptanceAndCloseout(t *testing.T) {
	sources := historicalAcceptanceProofFixture(t)
	origBehavior := sources.Facts.Coverage[0].HistoricalBehavior
	if origBehavior == nil {
		t.Fatal("expected HistoricalBehavior on fixture")
	}
	origDispatchID := origBehavior.DispatchID
	var filteredCompleted []RuntimeDispatchRecord
	for _, d := range sources.Completed {
		if d.ID != origDispatchID {
			filteredCompleted = append(filteredCompleted, d)
		}
	}
	sources.Completed = filteredCompleted
	var filteredAccepted []EvidenceFact
	for _, ev := range sources.Facts.Evidence.Accepted {
		if ev.DispatchID != origDispatchID {
			filteredAccepted = append(filteredAccepted, ev)
		}
	}
	sources.Facts.Evidence.Accepted = filteredAccepted

	histSrc := origBehavior.Source
	carryProof := &RuntimePredecessorCarryoverProof{
		PredecessorRunID:         "run-prev",
		OriginRunID:              "run-origin",
		PredecessorStateRevision: 12,
		PredecessorBindingID:     "pred-binding-hist",
		PredecessorBindingHash:   "pred-binding-hash-hist",
		HistoricalAcceptance:     &histSrc,
		ExpectedFileDigests: []RuntimeCarryoverFileDigest{{
			Path:   "main.go",
			SHA256: testCarryoverDigestHex("main.go"),
		}},
		ReconciliationRequestID: "req-carryover-hist",
		ReconciliationBatchHash: "batch-hash-hist",
		FreshObservationRef:     "obs-hist-1",
		VerifiedAtStateRevision: 2,
		Active:                  true,
	}
	if err := carryProof.Validate(); err != nil {
		t.Fatalf("carryProof.Validate failed: %v", err)
	}

	// Missing ExpectedFileDigests on historical handoff must fail closed.
	missingDigests := carryProof.Clone()
	missingDigests.ExpectedFileDigests = nil
	if missingDigests.Validate() == nil {
		t.Fatal("expected historical carryover without ExpectedFileDigests to fail")
	}

	sources.Facts.Coverage[0].HistoricalBehavior = nil
	sources.Facts.Coverage[0].State = RuntimeCoverageItemStateOpen
	sources.Facts.Coverage[0].CWIConvergenceState = RuntimeCWIConvergenceStateBound
	sources.Facts.Coverage[0].PredecessorCarryover = carryProof

	record := RuntimeStateRecord{
		StateRevision: 2,
		Facts:         sources.Facts,
		PredecessorCarryover: &RuntimePredecessorCarryoverLedger{
			Phase:                       RuntimePredecessorCarryoverPhaseCompleted,
			PredecessorRunID:            "run-prev",
			RequestID:                   "req-carryover-hist",
			BatchHash:                   "batch-hash-hist",
			AdmittedCoverageWorkItemIDs: []common.CoverageWorkItemID{"history"},
			VerifiedAtStateRevision:     2,
		},
		CompletedDispatches: sources.Completed,
	}
	if err := validateRuntimePredecessorCarryoverState(record.PredecessorCarryover, record.Facts); err != nil {
		t.Fatalf("validateRuntimePredecessorCarryoverState failed for historical handoff: %v", err)
	}
	if !RuntimeCWIPrerequisiteReadyForConsumer(record.Facts, record.Facts.Coverage[0], histSrc.AcceptanceCoverageWorkItemID) {
		t.Fatal("expected carried-over historical handoff to unlock its consumer")
	}
	if err := ValidateRuntimeHistoricalBehaviorCompletions(record.Facts, record.CompletedDispatches); err != nil {
		t.Fatalf("ValidateRuntimeHistoricalBehaviorCompletions failed for open carried-over handoff: %v", err)
	}

	proof, err := CompileRuntimeHistoricalAcceptanceProof(sources, "history", "original-assessment")
	if err != nil {
		t.Fatalf("CompileRuntimeHistoricalAcceptanceProof failed for carried-over handoff: %v", err)
	}
	if proof.BehaviorDispatchID != CarryoverHistoricalBehaviorDispatchID(*carryProof) {
		t.Fatalf("BehaviorDispatchID = %q, want %q", proof.BehaviorDispatchID, CarryoverHistoricalBehaviorDispatchID(*carryProof))
	}

	// Active carryover cannot also carry in-run HistoricalBehavior.
	withActiveBehavior := record.Clone()
	origBehaviorCopy := *origBehavior
	withActiveBehavior.Facts.Coverage[0].HistoricalBehavior = &origBehaviorCopy
	if err := validateRuntimePredecessorCarryoverState(withActiveBehavior.PredecessorCarryover, withActiveBehavior.Facts); err == nil {
		t.Fatal("expected active carryover combined with HistoricalBehavior to fail validation")
	}

	// Retired carryover (Active=false after drift reopen) may re-execute fresh and record HistoricalBehavior.
	reexecuted := record.Clone()
	reexecuted.Facts.Coverage[0].PredecessorCarryover.Active = false
	reexecuted.Facts.Coverage[0].HistoricalBehavior = &origBehaviorCopy
	reexecuted.CompletedDispatches = sources.Completed
	if err := validateRuntimePredecessorCarryoverState(reexecuted.PredecessorCarryover, reexecuted.Facts); err != nil {
		t.Fatalf("expected retired carryover (Active=false) with fresh HistoricalBehavior to pass validation: %v", err)
	}
}
