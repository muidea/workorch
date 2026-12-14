package workorchruntimecontract

import (
	"crypto/sha256"
	"encoding/hex"
	"reflect"
	"strings"
	"testing"

	"github.com/muidea/workorch/internal/pkg/common"
)

func TestInternImmutableRuntimeStateHistoryPreservesHashEqualityAndCopyIsolation(t *testing.T) {
	largeContent := strings.Repeat("package main\nfunc helper() {}\n", 1500)
	genCtx := &RuntimeValidationGenerationContext{
		Version:          RuntimeValidationGenerationContextVersion,
		ContractRef:      "contract/go-test",
		ObservedRevision: "rev-1",
		Outcome:          RuntimeValidationGenerationContextComplete,
		Files: []RuntimeValidationInputReviewFile{{
			TargetRef:   "main.go",
			ContentHash: "hash-main",
			Content:     largeContent,
		}},
	}
	surface := RuntimeValidationSurface{
		ID:                "recipe-go-test",
		OwnerModuleID:     RuntimeModuleShell,
		OperationKind:     RuntimeBlockKindManagedValidationSession,
		GenerationContext: genCtx,
		ProofRequirementBindings: []RuntimeValidationProofRequirementBinding{{
			RequirementHash:    "req-1",
			DefinitionRevision: "def-1",
			CoverageWorkItemID: "cwi-001",
			ValidationRecipeID: "recipe-go-test",
			InputReview: &RuntimeValidationInputReviewSubject{
				ProtocolRef: "validation/input-consistency",
				Hash:        "rev-hash-1",
				Files: []RuntimeValidationInputReviewFile{{
					TargetRef:   "main.go",
					ContentHash: "hash-main",
					Content:     strings.Clone(largeContent),
				}},
			},
		}},
	}
	catalog := RuntimeOperationAdmissibility{
		PrerequisiteID:     "prereq-shell",
		SnapshotID:         "snap-shell-1",
		OwnerModuleID:      RuntimeModuleShell,
		ObservedRevision:   "rev-1",
		OperationKinds:     []string{RuntimeBlockKindManagedValidationSession},
		ValidationSurfaces: []RuntimeValidationSurface{surface, surface.Clone()},
	}
	catalog.ValidationSurfaces[1].ID = "recipe-go-lint"
	catalog.ValidationSurfaces[1].GenerationContext = genCtx.Clone()
	catalog.ValidationSurfaces[1].GenerationContext.Files[0].Content = strings.Clone(largeContent)

	scopeObs := &RuntimeImplementationWorkScopeObservation{
		Request: RuntimeImplementationWorkScopeRequest{
			RequestID: "scope-req-1",
		},
		Selection: RuntimeTargetSelection{
			PrerequisiteID:   "scope-req-1",
			ObservedRevision: "rev-1",
		},
		Content: &RuntimeImplementationWorkContent{
			ProtocolRef: "work-content/v1",
			Snapshots: []TargetSnapshot{{
				TargetRef:   "main.go",
				ContentHash: "hash-main",
				Content:     strings.Clone(largeContent),
			}},
		},
	}
	cloneScope := func() *RuntimeImplementationWorkScopeObservation {
		c := scopeObs.Clone()
		return &c
	}
	workingBinding := RuntimeImplementationWorkingBinding{
		Hash:                  "wb-1",
		SemanticManifestHash:  "sem-1",
		OwnerCatalog:          catalog.Clone(),
		MutationInputCatalogs: []RuntimeOperationAdmissibility{catalog.Clone()},
	}
	cloneWB := func() *RuntimeImplementationWorkingBinding {
		c := workingBinding.Clone()
		return &c
	}
	round := RuntimeImplementationWorkRound{
		Hash:                    "round-1",
		CompletedReceiptSetHash: "receipts-1",
		ScopeObservation:        cloneScope(),
		WorkingBinding:          cloneWB(),
	}
	semManifest := RuntimeSemanticPlanManifest{
		Hash:          "sem-1",
		OwnerCatalogs: []RuntimeOperationAdmissibility{catalog.Clone()},
		ProofObligations: []RuntimeSemanticProofObligation{{
			CoverageWorkItemID: "cwi-001",
			ImplementationWork: &RuntimeSemanticImplementationWork{
				RoundHash:             "round-1",
				MutationInputCatalogs: []RuntimeOperationAdmissibility{catalog.Clone()},
				Scope:                 scopeObs.Clone(),
			},
		}},
	}
	cloneSem := func() *RuntimeSemanticPlanManifest {
		c := semManifest.Clone()
		return &c
	}

	state := RuntimeStateRecord{
		StateRevision: 12,
		Facts: RuntimeFacts{
			WorkspaceID: "ws-intern",
			RunID:       "run-001",
			Resources: RuntimeResourceFacts{
				OperationAdmissibilities: []RuntimeOperationAdmissibility{catalog.Clone()},
			},
		},
		SemanticPlanning: RuntimeSemanticPlanningLedger{
			History: []RuntimeSemanticPlanningGeneration{
				{RetiredAtStateRevision: 5, Snapshot: RuntimeSemanticPlanningLedger{Manifest: cloneSem()}},
				{RetiredAtStateRevision: 9, Snapshot: RuntimeSemanticPlanningLedger{Manifest: cloneSem()}},
			},
		},
		ImplementationWork: RuntimeImplementationWorkLedger{
			Rounds: []RuntimeImplementationWorkRound{round},
		},
		CompletedDispatches: []RuntimeDispatchRecord{
			{
				ID:                       "dispatch-1",
				OperationAdmissibilities: []RuntimeOperationAdmissibility{catalog.Clone()},
				AssessmentAuthorityInput: &RuntimeAssessmentAuthorityInput{
					OperationAdmissibilities: []RuntimeOperationAdmissibility{catalog.Clone()},
				},
				ImplementationWorkCommitment: &RuntimeImplementationWorkRound{
					Hash:                    "round-1",
					CompletedReceiptSetHash: "receipts-1",
					ScopeObservation:        cloneScope(),
					WorkingBinding:          cloneWB(),
				},
			},
			{
				ID:                       "dispatch-2",
				OperationAdmissibilities: []RuntimeOperationAdmissibility{catalog.Clone()},
				ImplementationWorkCommitment: &RuntimeImplementationWorkRound{
					Hash:                    "round-1",
					CompletedReceiptSetHash: "receipts-1",
					ScopeObservation:        cloneScope(),
					WorkingBinding:          cloneWB(),
				},
			},
		},
		CandidateAttempts: []RuntimeCandidateAttemptRecord{{
			DispatchID: "dispatch-1",
			AdmissionImplementationWorkCommitment: &RuntimeImplementationWorkRound{
				Hash:                    "round-1",
				CompletedReceiptSetHash: "receipts-1",
				ScopeObservation:        cloneScope(),
				WorkingBinding:          cloneWB(),
			},
		}},
		CandidateRequestSessions: []RuntimeCandidateRequestSession{{
			LogicalRequestID: "req-1",
			CandidateManifest: &RuntimeCandidateContractManifest{
				Hash:                         "cm-1",
				MutationInputCatalogs:        []RuntimeOperationAdmissibility{catalog.Clone()},
				ImplementationWorkingBinding: cloneWB(),
			},
		}},
	}

	before := state.CloneRaw()
	beforeHash := StableRuntimeStateRecordHash(before)

	InternImmutableRuntimeStateHistory(&state)

	afterHash := StableRuntimeStateRecordHash(state)
	if beforeHash != afterHash {
		t.Fatalf("hash drift after interning: got=%q want=%q", afterHash, beforeHash)
	}
	if !RuntimeRawEqual(before, state) {
		t.Fatal("RuntimeRawEqual failed after interning")
	}
	if !reflect.DeepEqual(before, state) {
		t.Fatal("reflect.DeepEqual failed after interning")
	}

	// Verify structural sharing occurred across repeated immutable subgraphs.
	if state.SemanticPlanning.History[0].Snapshot.Manifest != state.SemanticPlanning.History[1].Snapshot.Manifest {
		t.Fatal("expected retired SemanticPlanning manifests to share pointer")
	}
	if state.CompletedDispatches[0].ImplementationWorkCommitment.WorkingBinding != state.CompletedDispatches[1].ImplementationWorkCommitment.WorkingBinding {
		t.Fatal("expected CompletedDispatches WorkingBinding pointers to be interned")
	}
	if state.CompletedDispatches[0].ImplementationWorkCommitment.WorkingBinding != state.CandidateAttempts[0].AdmissionImplementationWorkCommitment.WorkingBinding {
		t.Fatal("expected Dispatch and Attempt WorkingBinding pointers to share")
	}
	if state.Facts.Resources.OperationAdmissibilities[0].ValidationSurfaces[0].GenerationContext !=
		state.Facts.Resources.OperationAdmissibilities[0].ValidationSurfaces[1].GenerationContext {
		t.Fatal("expected identical GenerationContext across ValidationSurfaces to share pointer")
	}

	// Verify copy-on-append isolation via SnapshotRuntimeStateRecordFromStored.
	snap := SnapshotRuntimeStateRecordFromStored(&state)
	snap.CompletedDispatches = append(snap.CompletedDispatches, RuntimeDispatchRecord{ID: "dispatch-new"})
	snap.Facts.Resources.OperationAdmissibilities = append(snap.Facts.Resources.OperationAdmissibilities, RuntimeOperationAdmissibility{OwnerModuleID: "other"})
	if len(state.CompletedDispatches) != 2 || len(state.Facts.Resources.OperationAdmissibilities) != 1 {
		t.Fatal("snapshot append mutated interned stored state")
	}

	// Verify terminal StableRuntimeStateRecordHash streams directly without retaining slot.raw/slot.prevAlloc.
	termState := state.CloneRaw()
	termState.Facts.WorkspaceID = "ws-intern-term"
	termState.Facts.RunID = "run-intern-term"
	termState.Decision.Terminal = &RuntimeTerminalDecision{Code: "completed", Summary: "done"}
	h := sha256.New()
	if err := WriteRuntimeStateRecordJSON(h, termState); err != nil {
		t.Fatalf("WriteRuntimeStateRecordJSON: %v", err)
	}
	wantTermHash := "runtime-state-" + hex.EncodeToString(h.Sum(nil))
	gotTermHash := StableRuntimeStateRecordHash(termState)
	if gotTermHash != wantTermHash {
		t.Fatalf("terminal hash mismatch: got=%q want=%q", gotTermHash, wantTermHash)
	}
	slot := &runtimeStateHashCache[runtimeStateHashSlotIndex(termState.Facts.WorkspaceID, termState.Facts.RunID)]
	slot.mu.Lock()
	rawLen := len(slot.raw)
	prevAllocCap := cap(slot.prevAlloc)
	cachedHash := slot.hash
	slot.mu.Unlock()
	if rawLen != 0 || prevAllocCap != 0 || cachedHash != wantTermHash {
		t.Fatalf("terminal hash cache retained raw/prevAlloc: rawLen=%d prevAllocCap=%d cachedHash=%q", rawLen, prevAllocCap, cachedHash)
	}
}

func TestInternImmutableRuntimeStateHistorySurvivesSM234ActiveFieldMutations(t *testing.T) {
	largeContent := strings.Repeat("package main\nfunc helper() {}\n", 600)
	genCtx := &RuntimeValidationGenerationContext{
		Version:          RuntimeValidationGenerationContextVersion,
		ContractRef:      "contract/go-test",
		ObservedRevision: "rev-1",
		Outcome:          RuntimeValidationGenerationContextComplete,
		Files: []RuntimeValidationInputReviewFile{{
			TargetRef:   "main.go",
			ContentHash: "hash-main",
			Content:     largeContent,
		}},
	}
	surface := RuntimeValidationSurface{
		ID:                "recipe-go-test",
		OwnerModuleID:     RuntimeModuleShell,
		OperationKind:     RuntimeBlockKindManagedValidationSession,
		GenerationContext: genCtx,
	}
	catalog := RuntimeOperationAdmissibility{
		PrerequisiteID:     "prereq-shell",
		SnapshotID:         "snap-shell-1",
		OwnerModuleID:      RuntimeModuleShell,
		ObservedRevision:   "rev-1",
		OperationKinds:     []string{RuntimeBlockKindManagedValidationSession},
		ValidationSurfaces: []RuntimeValidationSurface{surface, surface.Clone()},
	}
	scopeObs := &RuntimeImplementationWorkScopeObservation{
		Request:   RuntimeImplementationWorkScopeRequest{RequestID: "scope-req-1"},
		Selection: RuntimeTargetSelection{PrerequisiteID: "scope-req-1", ObservedRevision: "rev-1"},
		Content: &RuntimeImplementationWorkContent{
			ProtocolRef: "work-content/v1",
			Snapshots: []TargetSnapshot{{
				TargetRef:   "main.go",
				ContentHash: "hash-main",
				Content:     strings.Clone(largeContent),
			}},
		},
	}
	cloneScope := func() *RuntimeImplementationWorkScopeObservation {
		c := scopeObs.Clone()
		return &c
	}
	workingBinding := RuntimeImplementationWorkingBinding{
		Hash:                  "wb-1",
		SemanticManifestHash:  "sem-1",
		OwnerCatalog:          catalog.Clone(),
		MutationInputCatalogs: []RuntimeOperationAdmissibility{catalog.Clone()},
	}
	cloneWB := func() *RuntimeImplementationWorkingBinding {
		c := workingBinding.Clone()
		return &c
	}
	semManifest := RuntimeSemanticPlanManifest{
		Hash:          "sem-1",
		OwnerCatalogs: []RuntimeOperationAdmissibility{catalog.Clone()},
	}
	cloneSem := func() *RuntimeSemanticPlanManifest {
		c := semManifest.Clone()
		return &c
	}

	stored := RuntimeStateRecord{
		StateRevision: 10,
		ProcessedEventIDs: []string{
			"evt-1",
		},
		Facts: RuntimeFacts{
			WorkspaceID: "ws-sm234-isolation",
			RunID:       "run-001",
			Resources: RuntimeResourceFacts{
				OperationAdmissibilities: []RuntimeOperationAdmissibility{catalog.Clone()},
			},
		},
		Decision: RuntimeDecision{
			State: ConvergenceStateNeedStateChange,
			Focus: CoverageFocus{ID: "focus-1", CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-001"}},
		},
		SemanticPlanning: RuntimeSemanticPlanningLedger{
			History: []RuntimeSemanticPlanningGeneration{
				{RetiredAtStateRevision: 5, Snapshot: RuntimeSemanticPlanningLedger{Manifest: cloneSem()}},
				{RetiredAtStateRevision: 9, Snapshot: RuntimeSemanticPlanningLedger{Manifest: cloneSem()}},
			},
		},
		ImplementationWork: RuntimeImplementationWorkLedger{
			Rounds: []RuntimeImplementationWorkRound{{
				Hash:                    "round-1",
				CompletedReceiptSetHash: "receipts-1",
				ScopeObservation:        cloneScope(),
				WorkingBinding:          cloneWB(),
			}},
		},
		CompletedDispatches: []RuntimeDispatchRecord{{
			ID:                       "dispatch-1",
			OperationAdmissibilities: []RuntimeOperationAdmissibility{catalog.Clone()},
			ImplementationWorkCommitment: &RuntimeImplementationWorkRound{
				Hash:                    "round-1",
				CompletedReceiptSetHash: "receipts-1",
				ScopeObservation:        cloneScope(),
				WorkingBinding:          cloneWB(),
			},
		}},
		CandidateAttempts: []RuntimeCandidateAttemptRecord{{
			DispatchID: "dispatch-1",
			AdmissionImplementationWorkCommitment: &RuntimeImplementationWorkRound{
				Hash:                    "round-1",
				CompletedReceiptSetHash: "receipts-1",
				ScopeObservation:        cloneScope(),
				WorkingBinding:          cloneWB(),
			},
		}},
		CandidateRequestSessions: []RuntimeCandidateRequestSession{{
			LogicalRequestID: "req-1",
			CandidateManifest: &RuntimeCandidateContractManifest{
				Hash:                         "cm-1",
				MutationInputCatalogs:        []RuntimeOperationAdmissibility{catalog.Clone()},
				ImplementationWorkingBinding: cloneWB(),
			},
		}},
	}

	InternImmutableRuntimeStateHistory(&stored)
	storedHash := StableRuntimeStateRecordHash(stored)
	expectedStored := stored.CloneRaw()

	// Simulate SM-2/3/4 active field progression and append-only ledger growth on a snapshot.
	working := SnapshotRuntimeStateRecordFromStored(&stored)
	working.StateRevision++
	working.Decision.State = ConvergenceStateNeedValidation
	working.Decision.Focus = CoverageFocus{ID: "focus-2", CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-002"}}
	working.ProcessedEventIDs = append(working.ProcessedEventIDs, "evt-2")
	working.CompletedDispatches = append(working.CompletedDispatches, RuntimeDispatchRecord{
		ID:                       "dispatch-2",
		OperationAdmissibilities: []RuntimeOperationAdmissibility{catalog.Clone()},
	})
	working.CandidateAttempts = append(working.CandidateAttempts, RuntimeCandidateAttemptRecord{DispatchID: "dispatch-2"})
	working.CandidateRequestSessions = append(working.CandidateRequestSessions, RuntimeCandidateRequestSession{LogicalRequestID: "req-2"})
	working.ImplementationWork.Rounds = append(working.ImplementationWork.Rounds, RuntimeImplementationWorkRound{
		Hash:                    "round-2",
		CompletedReceiptSetHash: "receipts-2",
	})
	working.SemanticPlanning.History = append(working.SemanticPlanning.History, RuntimeSemanticPlanningGeneration{
		RetiredAtStateRevision: 11,
		Snapshot:               RuntimeSemanticPlanningLedger{Manifest: cloneSem()},
	})
	working.Facts.Resources.OperationAdmissibilities = append(working.Facts.Resources.OperationAdmissibilities, RuntimeOperationAdmissibility{
		OwnerModuleID: RuntimeModuleFile,
	})

	// Deep-cloning working and mutating nested pointers must leave stored untouched too.
	rawCopy := working.CloneRaw()
	rawCopy.Facts.Resources.OperationAdmissibilities[0].ValidationSurfaces[0].GenerationContext.Files[0].Content = "mutated-raw-copy"
	rawCopy.SemanticPlanning.History[0].Snapshot.Manifest.Hash = "mutated-sem-hash"
	InternImmutableRuntimeStateHistory(&working)

	if gotHash := StableRuntimeStateRecordHash(stored); gotHash != storedHash {
		t.Fatalf("stored hash drifted after SM-2/3/4 active mutations: got=%q want=%q", gotHash, storedHash)
	}
	if !RuntimeRawEqual(stored, expectedStored) {
		t.Fatal("stored RuntimeStateRecord mutated after SM-2/3/4 progression")
	}
	if !reflect.DeepEqual(stored, expectedStored) {
		t.Fatal("reflect.DeepEqual(stored, expectedStored) failed after SM-2/3/4 progression")
	}
}
