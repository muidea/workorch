package runtime

import (
	"reflect"
	"testing"

	"github.com/muidea/workorch/internal/pkg/common"
	rc "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

func implementationInputPostimageFixture(t *testing.T) RuntimeAggregate {
	t.Helper()
	a, retained, err := retainRuntimeOwnerInputRevision(ownerInputMaintenanceGuardFixture(t))
	if err != nil || !retained {
		t.Fatal("original structural source not admitted", err)
	}
	v := a.SemanticPlanning.History[0].OwnerInputRevision
	a.ImplementationWork.Rounds = []rc.RuntimeImplementationWorkRound{{
		CoverageWorkItemID: v.Binding.CoverageWorkItemID,
		ScopeRequest:       rc.RuntimeImplementationWorkScopeRequest{InputRevision: v.Clone()},
		DispatchID:         "completed-input-work", CompletedReceiptSetHash: "original-complete-receipts",
	}}
	a.PrerequisiteInvalidations = []rc.RuntimePrerequisiteInvalidationRecord{{DispatchID: "completed-input-work", ResourceChanges: []rc.RuntimeResourceChange{{OwnerModuleID: v.OwnerModuleID, SubjectRef: v.InputFiles()[0].TargetRef, BeforeRevision: v.InputFiles()[0].ContentHash, AfterRevision: "actual-new-postimage"}}}}
	return a
}

// This test isolates current demand projection, not source admission. The
// real-owner incremental mainline supplies the full effect/report/CAS proof.
func TestImplementationInputPostimageReviewDoesNotReopenConsumedAuthority(t *testing.T) {
	a := implementationInputPostimageFixture(t)
	before := a.CloneRaw()
	for range 2 {
		pending, err := rc.PendingRuntimeValidationInputRevision(a.SemanticPlanning, a.ImplementationWork, a.Facts.Focus.CoverageWorkItemIDs[0])
		if err != nil || pending != nil {
			t.Fatal("completed source was made pending again", err)
		}
		need, err := currentImplementationInputReview(a)
		if err != nil || need == nil || need.coverageID != a.Facts.Focus.CoverageWorkItemIDs[0] {
			t.Fatal("new postimage lost its independent review responsibility", err)
		}
		if RuntimeImplementationWorkPurposePending(a) {
			t.Fatal("new purpose preempted current input review")
		}
		if request, err := NextRuntimeImplementationWorkScopeRequest(a); err != nil || request != nil {
			t.Fatal("ordinary scope excluded the input before its fresh review", err)
		}
	}
	if !reflect.DeepEqual(before, a) {
		t.Fatal("read projection changed receipts, source, budget or authority")
	}
}

func TestImplementationInputPostimageReviewUsesActualAffectedOwnerEdges(t *testing.T) {
	for name, mutate := range map[string]func(*RuntimeAggregate){
		"no change":       func(a *RuntimeAggregate) { a.PrerequisiteInvalidations = nil },
		"unrelated input": func(a *RuntimeAggregate) { a.PrerequisiteInvalidations[0].ResourceChanges[0].SubjectRef = "unrelated" },
		"other owner": func(a *RuntimeAggregate) {
			a.PrerequisiteInvalidations[0].ResourceChanges[0].OwnerModuleID = "other/owner"
		},
		"other dispatch": func(a *RuntimeAggregate) { a.PrerequisiteInvalidations[0].DispatchID = "unrelated-dispatch" },
		"unchanged edge": func(a *RuntimeAggregate) {
			c := &a.PrerequisiteInvalidations[0].ResourceChanges[0]
			c.AfterRevision = c.BeforeRevision
		},
		"other CWI": func(a *RuntimeAggregate) {
			a.Facts.Focus.CoverageWorkItemIDs = []common.CoverageWorkItemID{"other-cwi"}
		},
		"unfinished work": func(a *RuntimeAggregate) { a.ImplementationWork.Rounds[0].CompletedReceiptSetHash = "" },
		"failed work":     func(a *RuntimeAggregate) { a.ImplementationWork.Rounds[0].FailedReceiptHash = "original-failure" },
		"active dispatch": func(a *RuntimeAggregate) { a.ActiveDispatch = &rc.RuntimeDispatchRecord{} },
		"formal failure":  func(a *RuntimeAggregate) { a.Facts.Failure = &rc.FailureFact{} },
		"exact repair":    func(a *RuntimeAggregate) { a.Facts.RepairDirective = &rc.RuntimeRepairDirective{} },
		"failure review": func(a *RuntimeAggregate) {
			a.SemanticPlanning.FailureInputReview = &rc.RuntimeValidationFailureInputReview{}
		},
		"termination": func(a *RuntimeAggregate) { a.Termination = &rc.RuntimeTerminationRecord{} },
	} {
		t.Run(name, func(t *testing.T) {
			a := implementationInputPostimageFixture(t)
			mutate(&a)
			before := a.CloneRaw()
			need, err := currentImplementationInputReview(a)
			if err != nil || need != nil || !reflect.DeepEqual(before, a) {
				t.Fatalf("unaffected or already-owned transaction became new review: need=%v err=%v", need, err)
			}
		})
	}
}

func TestImplementationInputPostimageReusesFormalCoveredStateOnly(t *testing.T) {
	for _, kind := range []string{"covered", "new revision", "other CWI", "unsealed", "wrong subject", "other input owner"} {
		t.Run(kind, func(t *testing.T) {
			a := implementationInputPostimageFixture(t)
			v := a.ImplementationWork.Rounds[0].ScopeRequest.InputRevision
			binding := v.Binding.Clone()
			binding.InputReview = &rc.RuntimeValidationInputReviewSubject{Hash: "formal-current-subject", Files: append([]rc.RuntimeValidationInputReviewFile(nil), v.InputFiles()...)}
			binding.InputReview.Files[0].ContentHash = "actual-new-postimage"
			report := rc.RuntimeValidationInputReview{SubjectHash: binding.InputReview.Hash, Checks: []rc.RuntimeValidationInputCheckReview{{Conclusion: rc.RuntimeValidationInputConsistent}}}
			for i := range report.Checks {
				report.Checks[i].Conclusion = rc.RuntimeValidationInputConsistent
			}
			proposal := rc.RuntimeSemanticProofProposal{CoverageWorkItemID: binding.CoverageWorkItemID, DeclarationRef: binding.DeclarationRef, OwnerModuleID: rc.RuntimeModuleShell, OperationKind: rc.RuntimeBlockKindManagedValidationSession, ValidationRecipeID: binding.ValidationRecipeID, RequiredEvidenceKinds: []string{rc.EvidenceKindValidation}, ValidationInputReview: &report}
			catalog := rc.RuntimeOperationAdmissibility{OwnerModuleID: proposal.OwnerModuleID, ValidationSurfaces: []rc.RuntimeValidationSurface{{ID: proposal.ValidationRecipeID, OperationKind: proposal.OperationKind, InputTargetOwnerModuleID: v.OwnerModuleID, ProofRequirementBindings: []rc.RuntimeValidationProofRequirementBinding{binding}}}}
			snapshot := rc.RuntimeSemanticPlanningLedger{Phase: rc.RuntimeSemanticPlanningSealed, Manifest: &rc.RuntimeSemanticPlanManifest{OwnerCatalogs: []rc.RuntimeOperationAdmissibility{catalog}}, BatchDocuments: []rc.RuntimeSemanticPlanDocument{{Proposals: []rc.RuntimeSemanticProofProposal{proposal}}}}
			switch kind {
			case "new revision":
				a.PrerequisiteInvalidations[0].ResourceChanges[0].AfterRevision = "newer-postimage"
			case "other CWI":
				snapshot.BatchDocuments[0].Proposals[0].CoverageWorkItemID = "other"
			case "unsealed":
				snapshot.Phase = rc.RuntimeSemanticPlanningProofBatchDocumentAccepted
			case "wrong subject":
				snapshot.BatchDocuments[0].Proposals[0].ValidationInputReview.SubjectHash = "other-subject"
			case "other input owner":
				snapshot.Manifest.OwnerCatalogs[0].ValidationSurfaces[0].InputTargetOwnerModuleID = "other-owner"
			}
			a.SemanticPlanning.History = append(a.SemanticPlanning.History, rc.RuntimeSemanticPlanningGeneration{Snapshot: snapshot})
			before := a.CloneRaw()
			for range 2 {
				need, err := currentImplementationInputReview(a)
				if err != nil || (need == nil) != (kind == "covered") {
					t.Fatal("formal applicability changed", kind, need, err)
				}
			}
			if !reflect.DeepEqual(a, before) {
				t.Fatal("consuming a formal report rewrote history")
			}
		})
	}
}

func TestImplementationInputPostimageReviewSkipsOutOfSubjectNeighborMaintenanceOnceCleared(t *testing.T) {
	base := implementationInputPostimageFixture(t)
	neighbor := "workorch_validation/project/2d63f640cf1d727b6bceef65dab88c74e2cb579c53f3ca7189917f62b3f8f572/input_test.go"
	v := base.SemanticPlanning.History[0].OwnerInputRevision.Clone()
	v.InputTargetRefs = []string{neighbor}
	neighborFile := rc.RuntimeValidationInputReviewFile{TargetRef: neighbor, Content: "package other\n"}
	neighborFile.ContentHash = rc.RuntimeValidationInputContentHash(neighborFile.Content)
	v.OwnerObservation.Catalog.ValidationSurfaces[0].InputTargetRefs = []string{neighbor}
	u := &v.OwnerObservation.Catalog.ValidationSurfaces[0].ProofRequirementUnavailabilities[0]
	u.Maintenance.TargetRefs = []string{neighbor}
	u.Maintenance.Files = []rc.RuntimeValidationInputReviewFile{neighborFile}
	v.OwnerObservation.Catalog.SnapshotID = rc.StableRuntimeOperationAdmissibilitySnapshotID(v.OwnerObservation.Catalog)
	v.OwnerObservation.Observation.ContentHash = v.OwnerObservation.Catalog.SnapshotID
	v.OwnerObservation.Observation.ObservationID = rc.StableRuntimePrerequisiteObservationID(v.OwnerObservation.Observation)
	base.SemanticPlanning.History[0].OwnerInputRevision = v
	base.ImplementationWork.Rounds[0].ScopeRequest.InputRevision = v.Clone()
	base.PrerequisiteInvalidations[0].ResourceChanges[0] = rc.RuntimeResourceChange{
		OwnerModuleID:  v.OwnerModuleID,
		SubjectRef:     neighbor,
		BeforeRevision: neighborFile.ContentHash,
		AfterRevision:  "actual-fixed-neighbor",
	}

	reqHash := base.Facts.DefinitionFocuses[0].RequiredOwnerFacts[0].ValidationProofRequirementHash

	for _, scenario := range []struct {
		name     string
		setup    func(*RuntimeAggregate)
		wantNeed bool
	}{
		{
			name: "cleared with fresh preparation skips extra input review",
			setup: func(a *RuntimeAggregate) {
				s := &a.Facts.Resources.OperationAdmissibilities[0].ValidationSurfaces[0]
				s.ProofRequirementUnavailabilities = nil
				s.ProofRequirementPreparations = []rc.RuntimeValidationProofPreparation{{
					RequirementHash:    reqHash,
					CoverageWorkItemID: v.Binding.CoverageWorkItemID,
					DeclarationRef:     v.Binding.DeclarationRef,
					ValidationRecipeID: v.Binding.ValidationRecipeID,
					TargetRef:          "workorch_validation/project/own/input_test.go",
				}}
			},
			wantNeed: false,
		},
		{
			name: "cleared with ready binding omitting neighbor skips extra input review",
			setup: func(a *RuntimeAggregate) {
				s := &a.Facts.Resources.OperationAdmissibilities[0].ValidationSurfaces[0]
				s.ProofRequirementUnavailabilities = nil
				ownBinding := v.Binding.Clone()
				ownFile := rc.RuntimeValidationInputReviewFile{TargetRef: "workorch_validation/project/own/input_test.go", Content: "package own\n"}
				ownFile.ContentHash = rc.RuntimeValidationInputContentHash(ownFile.Content)
				ownBinding.InputReview = &rc.RuntimeValidationInputReviewSubject{
					ProtocolRef: rc.RuntimeValidationInputReviewProtocol,
					Files:       []rc.RuntimeValidationInputReviewFile{ownFile},
				}
				s.ProofRequirementBindings = []rc.RuntimeValidationProofRequirementBinding{ownBinding}
			},
			wantNeed: false,
		},
		{
			name: "fail closed when edited target is inside ready binding subject",
			setup: func(a *RuntimeAggregate) {
				s := &a.Facts.Resources.OperationAdmissibilities[0].ValidationSurfaces[0]
				s.ProofRequirementUnavailabilities = nil
				ownBinding := v.Binding.Clone()
				ownBinding.InputReview = &rc.RuntimeValidationInputReviewSubject{
					ProtocolRef: rc.RuntimeValidationInputReviewProtocol,
					Files:       []rc.RuntimeValidationInputReviewFile{neighborFile},
				}
				s.ProofRequirementBindings = []rc.RuntimeValidationProofRequirementBinding{ownBinding}
			},
			wantNeed: true,
		},
		{
			name: "fail closed when unavailability still exists",
			setup: func(a *RuntimeAggregate) {
				// Unchanged fixture keeps ProofRequirementUnavailabilities non-empty.
			},
			wantNeed: true,
		},
		{
			name: "fail closed when prerequisites are pending",
			setup: func(a *RuntimeAggregate) {
				s := &a.Facts.Resources.OperationAdmissibilities[0].ValidationSurfaces[0]
				s.ProofRequirementUnavailabilities = nil
				s.ProofRequirementPreparations = []rc.RuntimeValidationProofPreparation{{
					RequirementHash:    reqHash,
					CoverageWorkItemID: v.Binding.CoverageWorkItemID,
					DeclarationRef:     v.Binding.DeclarationRef,
					ValidationRecipeID: v.Binding.ValidationRecipeID,
					TargetRef:          "workorch_validation/project/own/input_test.go",
				}}
				a.Facts.Prerequisites.Pending = []rc.RuntimePrerequisite{{ID: "catalog-refresh", Kind: rc.PrerequisiteKindOperationAdmissibility, OwnerModuleID: rc.RuntimeModuleShell}}
			},
			wantNeed: true,
		},
		{
			name: "fail closed for semantic input conflict round",
			setup: func(a *RuntimeAggregate) {
				s := &a.Facts.Resources.OperationAdmissibilities[0].ValidationSurfaces[0]
				s.ProofRequirementUnavailabilities = nil
				s.ProofRequirementPreparations = []rc.RuntimeValidationProofPreparation{{
					RequirementHash:    reqHash,
					CoverageWorkItemID: v.Binding.CoverageWorkItemID,
					DeclarationRef:     v.Binding.DeclarationRef,
					ValidationRecipeID: v.Binding.ValidationRecipeID,
					TargetRef:          "workorch_validation/project/own/input_test.go",
				}}
				for _, rev := range []*rc.RuntimeValidationInputRevision{
					a.SemanticPlanning.History[0].OwnerInputRevision,
					a.ImplementationWork.Rounds[0].ScopeRequest.InputRevision,
				} {
					rev.OwnerObservation = nil
					rev.Binding.InputReview = &rc.RuntimeValidationInputReviewSubject{
						ProtocolRef: rc.RuntimeValidationInputReviewProtocol,
						Files:       []rc.RuntimeValidationInputReviewFile{neighborFile},
					}
				}
			},
			wantNeed: true,
		},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			a := base.CloneRaw()
			scenario.setup(&a)
			before := a.CloneRaw()
			need, err := currentImplementationInputReview(a)
			if err != nil || (need != nil) != scenario.wantNeed {
				t.Fatalf("need=%v err=%v, wantNeed=%v", need, err, scenario.wantNeed)
			}
			if !reflect.DeepEqual(a, before) {
				t.Fatal("read projection mutated aggregate")
			}
		})
	}
}

func TestImplementationInputPostimageReviewSettlesOutOfSubjectFailedSourceInputs(t *testing.T) {
	base := implementationInputPostimageFixture(t)
	failedTarget := "delivery/lint_test.go"
	ownTarget := "workorch_validation/project/own/input_test.go"
	failedFile := rc.RuntimeValidationInputReviewFile{TargetRef: failedTarget, Content: "package delivery\n"}
	failedFile.ContentHash = rc.RuntimeValidationInputContentHash(failedFile.Content)
	ownFile := rc.RuntimeValidationInputReviewFile{TargetRef: ownTarget, Content: "package checks\n"}
	ownFile.ContentHash = rc.RuntimeValidationInputContentHash(ownFile.Content)

	v := base.SemanticPlanning.History[0].OwnerInputRevision.Clone()
	v.OwnerObservation = nil
	v.SourceManifestHash = "m-rev-1"
	v.SourceLogicalRequestID = "req-rev-1"
	v.SourceDocumentHash = "doc-rev-1"
	v.Binding.InputReview = &rc.RuntimeValidationInputReviewSubject{
		ProtocolRef: rc.RuntimeValidationInputReviewProtocol,
		Hash:        "subj-orig",
		Files:       []rc.RuntimeValidationInputReviewFile{ownFile},
	}
	checkRef := "check-1"
	if len(v.Binding.RequiredCheckRefs) != 0 {
		checkRef = v.Binding.RequiredCheckRefs[0]
	}
	v.Report = rc.RuntimeValidationInputReview{
		SubjectHash: "subj-orig",
		Checks: []rc.RuntimeValidationInputCheckReview{{
			RequiredCheckRef:     checkRef,
			Conclusion:           rc.RuntimeValidationInputConflict,
			Reason:               "lint test conflict",
			InputTargetRefs:      []string{ownTarget},
			DependencyTargetRefs: []string{failedTarget},
		}},
	}
	v.FailedSourceInputs = []rc.RuntimeValidationInputReviewFile{failedFile}
	v.InputTargetRefs = []string{failedTarget, ownTarget}

	base.SemanticPlanning.History = []rc.RuntimeSemanticPlanningGeneration{
		{
			Reason:                 rc.RuntimeSemanticPlanningRetirementInputRevision,
			RetiredAtStateRevision: 8,
			OwnerInputRevision:     v.Clone(),
			Snapshot: rc.RuntimeSemanticPlanningLedger{
				Phase:            rc.RuntimeSemanticPlanningProofBatchDocumentAccepted,
				Manifest:         &rc.RuntimeSemanticPlanManifest{Hash: "m-rev-1"},
				LogicalRequestID: "req-rev-1",
			},
		},
		{
			RetiredAtStateRevision: 10,
			Snapshot: rc.RuntimeSemanticPlanningLedger{
				Phase:            rc.RuntimeSemanticPlanningSealed,
				Manifest:         &rc.RuntimeSemanticPlanManifest{Hash: "m-work-1", OwnerCatalogs: base.Facts.Resources.OperationAdmissibilities},
				LogicalRequestID: "req-work-1",
			},
		},
	}
	base.ImplementationWork.Rounds[0].ScopeRequest.InputRevision = v.Clone()
	base.ImplementationWork.Rounds[0].WorkingBinding = &rc.RuntimeImplementationWorkingBinding{
		SemanticManifestHash: "m-work-1",
		LogicalRequestID:     "req-work-1",
	}
	base.PrerequisiteInvalidations[0].ResourceChanges = []rc.RuntimeResourceChange{{
		OwnerModuleID:  v.OwnerModuleID,
		SubjectRef:     failedTarget,
		BeforeRevision: failedFile.ContentHash,
		AfterRevision:  "edited-lint-hash-1",
	}}

	reqHash := base.Facts.DefinitionFocuses[0].RequiredOwnerFacts[0].ValidationProofRequirementHash
	s := &base.Facts.Resources.OperationAdmissibilities[0].ValidationSurfaces[0]
	s.ProofRequirementUnavailabilities = nil
	s.ProofRequirementPreparations = []rc.RuntimeValidationProofPreparation{{
		RequirementHash:    reqHash,
		CoverageWorkItemID: v.Binding.CoverageWorkItemID,
		DeclarationRef:     v.Binding.DeclarationRef,
		ValidationRecipeID: v.Binding.ValidationRecipeID,
		TargetRef:          ownTarget,
	}}

	makeGen := func(retiredAt uint64, manifestHash, logicalReq string, ledgerFailure, manifestFailure *rc.RuntimeValidationFailureInputReview, ownHash string) rc.RuntimeSemanticPlanningGeneration {
		binding := v.Binding.Clone()
		binding.InputReview = &rc.RuntimeValidationInputReviewSubject{
			Hash:  "formal-current-subject",
			Files: []rc.RuntimeValidationInputReviewFile{{TargetRef: ownTarget, ContentHash: ownHash}},
		}
		report := rc.RuntimeValidationInputReview{
			SubjectHash: binding.InputReview.Hash,
			Checks:      []rc.RuntimeValidationInputCheckReview{{Conclusion: rc.RuntimeValidationInputConsistent}},
		}
		proposal := rc.RuntimeSemanticProofProposal{
			CoverageWorkItemID:    binding.CoverageWorkItemID,
			DeclarationRef:        binding.DeclarationRef,
			OwnerModuleID:         rc.RuntimeModuleShell,
			OperationKind:         rc.RuntimeBlockKindManagedValidationSession,
			ValidationRecipeID:    binding.ValidationRecipeID,
			RequiredEvidenceKinds: []string{rc.EvidenceKindValidation},
			ValidationInputReview: &report,
		}
		catalog := rc.RuntimeOperationAdmissibility{
			OwnerModuleID: proposal.OwnerModuleID,
			ValidationSurfaces: []rc.RuntimeValidationSurface{{
				ID:                       proposal.ValidationRecipeID,
				OperationKind:            proposal.OperationKind,
				InputTargetOwnerModuleID: v.OwnerModuleID,
				ProofRequirementBindings: []rc.RuntimeValidationProofRequirementBinding{binding},
			}},
		}
		return rc.RuntimeSemanticPlanningGeneration{
			RetiredAtStateRevision: retiredAt,
			Snapshot: rc.RuntimeSemanticPlanningLedger{
				Phase:              rc.RuntimeSemanticPlanningSealed,
				FailureInputReview: ledgerFailure,
				Manifest:           &rc.RuntimeSemanticPlanManifest{Hash: manifestHash, FailureInputReview: manifestFailure, OwnerCatalogs: []rc.RuntimeOperationAdmissibility{catalog}},
				LogicalRequestID:   logicalReq,
				BatchDocuments:     []rc.RuntimeSemanticPlanDocument{{Proposals: []rc.RuntimeSemanticProofProposal{proposal}}},
			},
		}
	}

	for _, tc := range []struct {
		name     string
		setup    func(*RuntimeAggregate)
		wantNeed bool
	}{
		{
			name:     "requires ordinary input review right after edit round",
			setup:    func(a *RuntimeAggregate) {},
			wantNeed: true,
		},
		{
			name: "settles after subsequent retired ordinary consistent generation",
			setup: func(a *RuntimeAggregate) {
				a.SemanticPlanning.History = append(a.SemanticPlanning.History, makeGen(12, "m-ord-1", "req-ord-1", nil, nil, ownFile.ContentHash))
			},
			wantNeed: false,
		},
		{
			name: "fail closed when retired generation carries FailureInputReview on ledger",
			setup: func(a *RuntimeAggregate) {
				f := &rc.RuntimeValidationFailureInputReview{SubjectHash: "fail-subj"}
				a.SemanticPlanning.History = append(a.SemanticPlanning.History, makeGen(12, "m-fail-1", "req-fail-1", f, nil, ownFile.ContentHash))
			},
			wantNeed: true,
		},
		{
			name: "fail closed when retired generation carries FailureInputReview on manifest",
			setup: func(a *RuntimeAggregate) {
				f := &rc.RuntimeValidationFailureInputReview{SubjectHash: "fail-subj"}
				a.SemanticPlanning.History = append(a.SemanticPlanning.History, makeGen(12, "m-fail-2", "req-fail-2", nil, f, ownFile.ContentHash))
			},
			wantNeed: true,
		},
		{
			name: "fail closed when prerequisites are pending",
			setup: func(a *RuntimeAggregate) {
				a.SemanticPlanning.History = append(a.SemanticPlanning.History, makeGen(12, "m-ord-1", "req-ord-1", nil, nil, ownFile.ContentHash))
				a.Facts.Prerequisites.Pending = []rc.RuntimePrerequisite{{ID: "catalog-refresh", Kind: rc.PrerequisiteKindOperationAdmissibility, OwnerModuleID: rc.RuntimeModuleShell}}
			},
			wantNeed: true,
		},
		{
			name: "fail closed when proof requirement has unavailability",
			setup: func(a *RuntimeAggregate) {
				a.SemanticPlanning.History = append(a.SemanticPlanning.History, makeGen(12, "m-ord-1", "req-ord-1", nil, nil, ownFile.ContentHash))
				surf := &a.Facts.Resources.OperationAdmissibilities[0].ValidationSurfaces[0]
				surf.ProofRequirementPreparations = nil
				surf.ProofRequirementUnavailabilities = []rc.RuntimeValidationProofUnavailability{{Requirement: rc.RuntimeValidationProofRequirement{Hash: reqHash, CoverageWorkItemID: v.Binding.CoverageWorkItemID}}}
			},
			wantNeed: true,
		},
		{
			name: "fail closed on subsequent edit round reusing ManifestHash with newer LogicalRequestID",
			setup: func(a *RuntimeAggregate) {
				v2 := v.Clone()
				v2.SourceLogicalRequestID = "req-rev-2"
				a.SemanticPlanning.History = append(a.SemanticPlanning.History,
					makeGen(12, "m-ord-1", "req-ord-1", nil, nil, ownFile.ContentHash),
					rc.RuntimeSemanticPlanningGeneration{
						Reason:                 rc.RuntimeSemanticPlanningRetirementInputRevision,
						RetiredAtStateRevision: 13,
						OwnerInputRevision:     v2.Clone(),
						Snapshot: rc.RuntimeSemanticPlanningLedger{
							Phase:            rc.RuntimeSemanticPlanningProofBatchDocumentAccepted,
							Manifest:         &rc.RuntimeSemanticPlanManifest{Hash: "m-rev-2"},
							LogicalRequestID: "req-rev-2",
						},
					},
					rc.RuntimeSemanticPlanningGeneration{
						RetiredAtStateRevision: 15,
						Snapshot: rc.RuntimeSemanticPlanningLedger{
							Phase:            rc.RuntimeSemanticPlanningSealed,
							Manifest:         &rc.RuntimeSemanticPlanManifest{Hash: "m-work-1", OwnerCatalogs: base.Facts.Resources.OperationAdmissibilities},
							LogicalRequestID: "req-work-2",
						},
					},
				)
				r2 := a.ImplementationWork.Rounds[0].Clone()
				r2.DispatchID = "dispatch-2"
				r2.ScopeRequest.InputRevision = v2
				r2.WorkingBinding = &rc.RuntimeImplementationWorkingBinding{
					SemanticManifestHash: "m-work-1",
					LogicalRequestID:     "req-work-2",
				}
				a.ImplementationWork.Rounds = append(a.ImplementationWork.Rounds, r2)
				a.PrerequisiteInvalidations = append(a.PrerequisiteInvalidations, rc.RuntimePrerequisiteInvalidationRecord{
					DispatchID: "dispatch-2",
					ResourceChanges: []rc.RuntimeResourceChange{{
						OwnerModuleID:  v.OwnerModuleID,
						SubjectRef:     failedTarget,
						BeforeRevision: "edited-lint-hash-1",
						AfterRevision:  "edited-lint-hash-2",
					}},
				})
			},
			wantNeed: true,
		},
		{
			name: "in-subject file mismatch fails closed even with settled out-of-subject edit",
			setup: func(a *RuntimeAggregate) {
				a.PrerequisiteInvalidations[0].ResourceChanges = append(a.PrerequisiteInvalidations[0].ResourceChanges, rc.RuntimeResourceChange{
					OwnerModuleID:  v.OwnerModuleID,
					SubjectRef:     ownTarget,
					BeforeRevision: ownFile.ContentHash,
					AfterRevision:  "new-own-hash",
				})
				a.SemanticPlanning.History = append(a.SemanticPlanning.History, makeGen(12, "m-ord-1", "req-ord-1", nil, nil, "stale-own-hash"))
			},
			wantNeed: true,
		},
		{
			name: "in-subject file exact match plus settled out-of-subject edit succeeds",
			setup: func(a *RuntimeAggregate) {
				a.PrerequisiteInvalidations[0].ResourceChanges = append(a.PrerequisiteInvalidations[0].ResourceChanges, rc.RuntimeResourceChange{
					OwnerModuleID:  v.OwnerModuleID,
					SubjectRef:     ownTarget,
					BeforeRevision: ownFile.ContentHash,
					AfterRevision:  "new-own-hash",
				})
				a.SemanticPlanning.History = append(a.SemanticPlanning.History, makeGen(12, "m-ord-1", "req-ord-1", nil, nil, "new-own-hash"))
			},
			wantNeed: false,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := base.CloneRaw()
			tc.setup(&a)
			before := a.CloneRaw()
			need, err := currentImplementationInputReview(a)
			if err != nil || (need != nil) != tc.wantNeed {
				t.Fatalf("need=%v err=%v, wantNeed=%v", need, err, tc.wantNeed)
			}
			if !reflect.DeepEqual(a, before) {
				t.Fatal("read projection mutated aggregate")
			}
		})
	}
}
