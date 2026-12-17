package workorchruntimecontract

import (
	"encoding/json"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/muidea/workorch/internal/pkg/common"
)

func TestCommittedHistoricalReadsPreserveResultsAndSeparateCurrentCredit(t *testing.T) {
	s := historicalSessionFixture(t)
	proof := s.Facts.Coverage[0].HistoricalAcceptanceProofs[0]
	for i := range s.Facts.Coverage {
		row := &s.Facts.Coverage[i]
		row.State, row.CWIConvergenceState, row.LastAssessmentID = RuntimeCoverageItemStateSatisfied, RuntimeCWIConvergenceStateSettled, proof.AssessmentDispatchID
		row.EvidenceRefs = slices.Clone(proof.AcceptanceEvidenceRefs)
		if row.HistoricalBehavior != nil {
			row.EvidenceRefs = normalizeStrings(append(slices.Clone(proof.BehaviorEvidenceRefs), proof.AcceptanceEvidenceRefs...))
		}
	}
	if err := auditCommittedHistoricalResults(s, &runtimeHistoricalPreimageSession{}); err != nil {
		t.Fatal(err)
	}
	body, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	if path := os.Getenv("WORKORCH_HISTORICAL_RESULT_ARCHIVE"); path != "" {
		if err := os.WriteFile(path, body, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for range 2 {
		var reload RuntimeLineageAssertionSources
		if err := json.Unmarshal(body, &reload); err != nil {
			t.Fatal(err)
		}
		// These graphs are deliberately absent from the read API. They are not
		// credentials and may not force re-adjudication of committed products.
		reload.Semantic = RuntimeSemanticPlanningLedger{}
		reload.Facts.Resources.OperationAdmissibilities = nil
		reload.Facts.Focus = CoverageFocus{}
		if err := ValidateRuntimeHistoricalBehaviorCompletions(reload.Facts, reload.Completed); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(s.Facts.Coverage, reload.Facts.Coverage) {
			t.Fatal("read changed historical results")
		}
	}
	// Loss of ordinary current credit requires revocation, not re-adjudication
	// or re-execution of the predecessor's historical effect.
	changed := cloneRuntimeLineageSourcesRaw(s)
	var history *RuntimeCoverageItemFact
	for i := range changed.Facts.Coverage {
		row := &changed.Facts.Coverage[i]
		if row.HistoricalBehavior != nil {
			history = row
			continue
		}
		row.State, row.CWIConvergenceState, row.CurrentBindingRef = RuntimeCoverageItemStateOpen, RuntimeCWIConvergenceStateReopened, nil
	}
	if history == nil {
		t.Fatal("fixture has no committed historical result")
	}
	if ValidateRuntimeHistoricalBehaviorCompletions(changed.Facts, changed.Completed) == nil {
		t.Fatal("stale consumer retained terminal credit")
	}
	history.State, history.CWIConvergenceState, history.LastAssessmentID, history.EvidenceRefs = RuntimeCoverageItemStateOpen, RuntimeCWIConvergenceStateBound, "", nil
	if err := ValidateRuntimeHistoricalBehaviorCompletions(changed.Facts, changed.Completed); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(history.HistoricalBehavior, s.Facts.Coverage[0].HistoricalBehavior) || !reflect.DeepEqual(history.HistoricalAcceptanceProofs, s.Facts.Coverage[0].HistoricalAcceptanceProofs) {
		t.Fatal("revocation changed original results")
	}
}

func TestCommittedHistoricalReadsRejectMissingCorruptAndCrossScopeSources(t *testing.T) {
	s := historicalSessionFixture(t)
	for name, mutate := range map[string]func(*RuntimeLineageAssertionSources){
		"wrong workspace":        func(s *RuntimeLineageAssertionSources) { s.Facts.WorkspaceID = "another" },
		"wrong run":              func(s *RuntimeLineageAssertionSources) { s.Facts.RunID = "another" },
		"missing dispatch":       func(s *RuntimeLineageAssertionSources) { s.Completed = nil },
		"missing evidence":       func(s *RuntimeLineageAssertionSources) { s.Facts.Evidence.Accepted = nil },
		"changed evidence bytes": func(s *RuntimeLineageAssertionSources) { s.Facts.Evidence.Accepted[0].Summary += "changed" },
		"wrong source": func(s *RuntimeLineageAssertionSources) {
			s.Facts.Coverage[0].HistoricalBehavior.Source.AcceptanceItemRef = "another"
		},
		"duplicate behavior member": func(s *RuntimeLineageAssertionSources) {
			b := s.Facts.Coverage[0].HistoricalBehavior
			b.EvidenceRefs = append(b.EvidenceRefs, b.EvidenceRefs[0])
		},
		"borrowed acceptance member": func(s *RuntimeLineageAssertionSources) {
			p := &s.Facts.Coverage[0].HistoricalAcceptanceProofs[0]
			p.AcceptanceEvidenceRefs = p.BehaviorEvidenceRefs
		},
		"replaced acceptance manifest": func(s *RuntimeLineageAssertionSources) {
			s.Facts.Coverage[0].HistoricalAcceptanceProofs[0].AcceptanceBindingRef.SemanticManifestHash = "another"
		},
		"noncanonical binding": func(s *RuntimeLineageAssertionSources) {
			s.Facts.Coverage[0].HistoricalAcceptanceProofs[0].AcceptanceBindingRef.BindingID += " "
		},
		"duplicate assessment": func(s *RuntimeLineageAssertionSources) {
			s.Facts.Assessments = append(s.Facts.Assessments, s.Facts.Assessments[0])
		},
	} {
		t.Run(name, func(t *testing.T) {
			changed := cloneRuntimeLineageSourcesRaw(s)
			mutate(&changed)
			if ValidateRuntimeHistoricalBehaviorCompletions(changed.Facts, changed.Completed) == nil {
				t.Fatal("invalid original source accepted")
			}
		})
	}
}

func BenchmarkCommittedHistoricalResultRead(b *testing.B) {
	// The fixture is fixed, complete and nonempty. This is not a fullflow claim.
	path := os.Getenv("WORKORCH_HISTORICAL_RESULT_ARCHIVE")
	if path == "" {
		b.Skip("explicit fixed historical result archive not supplied")
	}
	body, err := os.ReadFile(path)
	if err != nil {
		b.Fatal(err)
	}
	var s RuntimeLineageAssertionSources
	if err := json.Unmarshal(body, &s); err != nil {
		b.Fatal(err)
	}
	for _, mode := range []string{"offline_full_replay", "committed_result_read"} {
		b.Run(mode, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				var err error
				if mode == "offline_full_replay" {
					err = auditCommittedHistoricalResults(s, &runtimeHistoricalPreimageSession{})
				} else {
					err = ValidateRuntimeHistoricalBehaviorCompletions(s.Facts, s.Completed)
				}
				if err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func TestRetiredCarryoverHistoricalBehaviorAppendOnlyProofsContract(t *testing.T) {
	base := historicalSessionFixture(t)
	origProof := base.Facts.Coverage[0].HistoricalAcceptanceProofs[0]
	histSrc := *base.Facts.DefinitionSeed.CoverageItems[0].HistoricalAcceptance

	predProof := RuntimePredecessorCarryoverProof{
		PredecessorRunID:         "run-prev",
		OriginRunID:              "run-orig",
		PredecessorStateRevision: 10,
		PredecessorBindingID:     "binding-pred",
		PredecessorBindingHash:   strings.Repeat("1", 64),
		HistoricalAcceptance:     &histSrc,
		ExpectedFileDigests:      []RuntimeCarryoverFileDigest{{Path: "main.go", SHA256: strings.Repeat("a", 64)}},
		ReconciliationRequestID:  "req-carry",
		ReconciliationBatchHash:  "batch-carry",
		FreshObservationRef:      "obs-carry",
		VerifiedAtStateRevision:  2,
		Active:                   false,
	}
	focusID, bindingID := ExpectedCarryoverBindingIdentity(base.Facts.RunID, "history", predProof.PredecessorBindingID, predProof.PredecessorBindingHash)
	retiredRef := RuntimeCWIBindingRef{
		BindingID:            bindingID,
		BindingHash:          strings.Repeat("b", 64),
		FocusID:              focusID,
		SemanticManifestHash: "manifest-pred",
	}
	carryoverProof := origProof.Clone()
	carryoverProof.HistoricalBindingRef = retiredRef
	carryoverProof.BehaviorDispatchID = CarryoverHistoricalBehaviorDispatchID(predProof)
	carryoverProof.BehaviorEvidenceRefs = CarryoverHistoricalBehaviorEvidenceRefs(predProof)

	retired := cloneRuntimeLineageSourcesRaw(base)
	for i := range retired.Facts.Coverage {
		row := &retired.Facts.Coverage[i]
		if row.ID != "history" {
			continue
		}
		p := predProof.Clone()
		row.HistoricalBehavior = nil
		row.PredecessorCarryover = &p
		row.CurrentBindingRef = nil
		row.FocusID = "semantic-pending/history"
		row.BindingLineage = []RuntimeCWIBindingRef{retiredRef}
		row.ReopenLineage = []RuntimeCWIReopenLineage{{
			PreviousBindingRef: retiredRef,
			TriggerRef:         "recon/obs-1",
			Reason:             "file_changed",
		}}
		row.HistoricalAcceptanceProofs = []RuntimeHistoricalAcceptanceProof{carryoverProof}
		row.State = RuntimeCoverageItemStateOpen
		row.CWIConvergenceState = RuntimeCWIConvergenceStateReopened
		row.LastAssessmentID = ""
		row.EvidenceRefs = nil
	}

	if err := ValidateRuntimeHistoricalBehaviorCompletions(retired.Facts, retired.Completed); err != nil {
		t.Fatalf("retired carryover with append-only proof rejected: %v", err)
	}

	for name, mutate := range map[string]func(*RuntimeLineageAssertionSources){
		"settled_with_retired_carryover": func(s *RuntimeLineageAssertionSources) {
			s.Facts.Coverage[0].State = RuntimeCoverageItemStateSatisfied
			s.Facts.Coverage[0].CWIConvergenceState = RuntimeCWIConvergenceStateSettled
		},
		"missing_reopen_lineage": func(s *RuntimeLineageAssertionSources) {
			s.Facts.Coverage[0].ReopenLineage = nil
		},
		"missing_binding_lineage": func(s *RuntimeLineageAssertionSources) {
			s.Facts.Coverage[0].BindingLineage = nil
		},
		"missing_predecessor_carryover": func(s *RuntimeLineageAssertionSources) {
			s.Facts.Coverage[0].PredecessorCarryover = nil
		},
		"reexecuted_behavior_with_retired_tail_proof": func(s *RuntimeLineageAssertionSources) {
			// Re-executed active HistoricalBehavior cannot receive Satisfied credit
			// when the latest proof still references the retired carryover dispatch.
			fresh := historicalSessionFixture(t)
			s.Facts.Coverage[0].HistoricalBehavior = fresh.Facts.Coverage[0].HistoricalBehavior
			s.Facts.Coverage[0].CurrentBindingRef = fresh.Facts.Coverage[0].CurrentBindingRef
			s.Facts.Coverage[0].FocusID = fresh.Facts.Coverage[0].FocusID
			s.Facts.Coverage[0].State = RuntimeCoverageItemStateSatisfied
			s.Facts.Coverage[0].CWIConvergenceState = RuntimeCWIConvergenceStateSettled
			s.Facts.Coverage[0].LastAssessmentID = carryoverProof.AssessmentDispatchID
			s.Facts.Coverage[0].EvidenceRefs = normalizeStrings(append(slices.Clone(carryoverProof.BehaviorEvidenceRefs), carryoverProof.AcceptanceEvidenceRefs...))
		},
	} {
		t.Run(name, func(t *testing.T) {
			bad := cloneRuntimeLineageSourcesRaw(retired)
			mutate(&bad)
			if ValidateRuntimeHistoricalBehaviorCompletions(bad.Facts, bad.Completed) == nil {
				t.Fatalf("expected %s to fail closed", name)
			}
		})
	}

	// Re-executed active HistoricalBehavior with archived carryover Proofs[0]
	// (assessed before re-executed behavior dispatch) followed by fresh run settlement
	// Proofs[1] succeeds and keeps terminal credit.
	reexecuted := historicalSessionFixture(t)
	carryoverAssessment := reexecuted.Completed[len(reexecuted.Completed)-1].Clone()
	carryoverAssessment.ID = "carryover-assessment"
	adj := *carryoverAssessment.AssessmentAdjudication
	adj.DispatchID = "carryover-assessment"
	carryoverAssessment.AssessmentAdjudication = &adj
	carryoverAssessment.AssessmentAdjudicationHash = StableRuntimeAssessmentAdjudicationHash(adj)
	carryoverFact := reexecuted.Facts.Assessments[0]
	carryoverFact.ID = "carryover-assessment"
	carryoverFact.AdjudicationHash = carryoverAssessment.AssessmentAdjudicationHash
	reexecuted.Completed = append([]RuntimeDispatchRecord{carryoverAssessment}, reexecuted.Completed...)
	reexecuted.Facts.Assessments = append(reexecuted.Facts.Assessments, carryoverFact)

	carryoverProofBefore := carryoverProof.Clone()
	carryoverProofBefore.AssessmentDispatchID = "carryover-assessment"
	freshProof := origProof.Clone()
	histRow := &reexecuted.Facts.Coverage[0]
	p := predProof.Clone()
	histRow.PredecessorCarryover = &p
	histRow.BindingLineage = append(histRow.BindingLineage, retiredRef)
	histRow.ReopenLineage = []RuntimeCWIReopenLineage{{
		PreviousBindingRef: retiredRef,
		TriggerRef:         "recon/obs-1",
		Reason:             "file_changed",
	}}
	histRow.HistoricalAcceptanceProofs = []RuntimeHistoricalAcceptanceProof{carryoverProofBefore, freshProof}
	histRow.State = RuntimeCoverageItemStateSatisfied
	histRow.CWIConvergenceState = RuntimeCWIConvergenceStateSettled
	histRow.LastAssessmentID = freshProof.AssessmentDispatchID
	histRow.EvidenceRefs = normalizeStrings(append(slices.Clone(freshProof.BehaviorEvidenceRefs), freshProof.AcceptanceEvidenceRefs...))
	for i := range reexecuted.Facts.Coverage {
		if reexecuted.Facts.Coverage[i].ID == "current" {
			reexecuted.Facts.Coverage[i].State = RuntimeCoverageItemStateSatisfied
			reexecuted.Facts.Coverage[i].CWIConvergenceState = RuntimeCWIConvergenceStateSettled
			reexecuted.Facts.Coverage[i].LastAssessmentID = freshProof.AssessmentDispatchID
			reexecuted.Facts.Coverage[i].EvidenceRefs = slices.Clone(freshProof.AcceptanceEvidenceRefs)
		}
	}
	if err := ValidateRuntimeHistoricalBehaviorCompletions(reexecuted.Facts, reexecuted.Completed); err != nil {
		t.Fatalf("expected archived retired carryover proof + fresh active proof to validate: %v", err)
	}
	reexecuted.Facts.EvidenceRevision = reexecuted.Facts.Evidence.Accepted[len(reexecuted.Facts.Evidence.Accepted)-1].Revision
	stateRec := RuntimeStateRecord{
		Definition:           reexecuted.Definition,
		Facts:                reexecuted.Facts,
		CompletedDispatches:  reexecuted.Completed,
		OperationReceipts:    reexecuted.Receipts,
		SemanticPlanning:     reexecuted.Semantic,
		PredecessorCarryover: &RuntimePredecessorCarryoverLedger{Phase: RuntimePredecessorCarryoverPhaseCompleted, PredecessorRunID: predProof.PredecessorRunID, RequestID: predProof.ReconciliationRequestID, BatchHash: predProof.ReconciliationBatchHash, AdmittedCoverageWorkItemIDs: []common.CoverageWorkItemID{"history"}, VerifiedAtStateRevision: 2},
	}
	compiledProof, ordinaryBinding, valid := runtimeTerminalHistoricalAcceptance(stateRec, *histRow)
	if !valid || compiledProof.BehaviorDispatchID != freshProof.BehaviorDispatchID || ordinaryBinding.CoverageWorkItemID != "current" {
		t.Fatalf("unexpected terminal historical acceptance outcome: valid=%v proof=%+v", valid, compiledProof)
	}

	// P2 negative checks: even in Open/Bound state after re-executing HistoricalBehavior,
	// a retired carryover proof cannot reference an assessment positioned at/after the new
	// behavior dispatch or appear after an active fresh settlement proof.
	laterAssessment := carryoverAssessment.Clone()
	laterAssessment.ID = "later-assessment"
	laterAdj := *laterAssessment.AssessmentAdjudication
	laterAdj.DispatchID = "later-assessment"
	laterAssessment.AssessmentAdjudication = &laterAdj
	laterAssessment.AssessmentAdjudicationHash = StableRuntimeAssessmentAdjudicationHash(laterAdj)
	laterFact := carryoverFact
	laterFact.ID = "later-assessment"
	laterFact.AdjudicationHash = laterAssessment.AssessmentAdjudicationHash
	carryoverProofAfter := carryoverProof.Clone()
	carryoverProofAfter.AssessmentDispatchID = "later-assessment"

	for name, proofs := range map[string][]RuntimeHistoricalAcceptanceProof{
		"retired_carryover_proof_after_reexecuted_behavior_dispatch": {carryoverProofAfter},
		"retired_carryover_proof_after_fresh_proof":                  {freshProof, carryoverProofAfter},
	} {
		t.Run(name, func(t *testing.T) {
			bad := cloneRuntimeLineageSourcesRaw(reexecuted)
			bad.Completed = append(bad.Completed, laterAssessment)
			bad.Facts.Assessments = append(bad.Facts.Assessments, laterFact)
			bad.Facts.Coverage[0].State = RuntimeCoverageItemStateOpen
			bad.Facts.Coverage[0].CWIConvergenceState = RuntimeCWIConvergenceStateBound
			bad.Facts.Coverage[0].LastAssessmentID = ""
			bad.Facts.Coverage[0].EvidenceRefs = nil
			bad.Facts.Coverage[0].HistoricalAcceptanceProofs = proofs
			if ValidateRuntimeHistoricalBehaviorCompletions(bad.Facts, bad.Completed) == nil {
				t.Fatalf("expected %s to fail closed", name)
			}
		})
	}
}
