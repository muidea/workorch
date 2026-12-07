package runtime

import (
	"context"
	"reflect"
	"testing"

	"github.com/muidea/workorch/internal/pkg/common"
	rc "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

// This fixture isolates the private maintenance admission guard. The real-owner
// mainline separately proves aggregate CAS, effects, fresh review and delivery.
func ownerInputMaintenanceGuardFixture(t *testing.T) RuntimeAggregate {
	t.Helper()
	f := controllerFacts()
	r := runtimeTestOwnerFactValidationRequirement(t)
	b, err := rc.RuntimeValidationProofRequirementBindingForRecipe(r, r.ValidationRecipeID, runtimeTestValidationCheckAttestations(r, r.ValidationRecipeID)...)
	if err != nil {
		t.Fatal(err)
	}
	file := rc.RuntimeValidationInputReviewFile{TargetRef: "checks/input", Content: "original malformed input\n"}
	file.ContentHash = rc.RuntimeValidationInputContentHash(file.Content)
	m := &rc.RuntimeValidationInputMaintenance{Recipe: &rc.RuntimeValidationRecipe{ID: r.ValidationRecipeID, Command: "check", TimeoutMillis: 60000}, Binding: b, Files: []rc.RuntimeValidationInputReviewFile{file}, TargetRefs: []string{file.TargetRef}}
	u := rc.RuntimeValidationProofUnavailability{Requirement: r, ValidationRecipeID: r.ValidationRecipeID, Maintenance: m, OriginalDiagnostic: &rc.RuntimeOriginalDiagnostic{SchemaVersion: rc.RuntimeOriginalDiagnosticSchemaCurrent, OwnerModuleID: rc.RuntimeModuleShell, ObservedRevision: "original", OriginalClass: "validation_readiness", OriginalCode: "structural", OriginalMessage: "original owner failure", Signature: "input/structure"}}
	c := rc.RuntimeOperationAdmissibility{PrerequisiteID: "input-owner", OwnerModuleID: rc.RuntimeModuleShell, ObservedRevision: "original", OperationKinds: []string{rc.RuntimeBlockKindManagedValidationSession}, ValidationSurfaces: []rc.RuntimeValidationSurface{{ID: r.ValidationRecipeID, OwnerModuleID: rc.RuntimeModuleShell, OperationKind: rc.RuntimeBlockKindManagedValidationSession, Readiness: rc.RuntimeValidationSurfaceReady, InputSchemaHash: "schema", InputBindingRef: "input", ProofApplicability: rc.RuntimeValidationProofDirect, EffectScope: rc.RuntimeEffectEphemeralSession, IdempotencyClass: rc.RuntimeOperationIdempotencyAtMostOnce, InputTargetOwnerModuleID: rc.RuntimeModuleFile, InputTargetRefs: m.TargetRefs, ProofRequirementUnavailabilities: []rc.RuntimeValidationProofUnavailability{u}}}}
	c.SnapshotID = rc.StableRuntimeOperationAdmissibilitySnapshotID(c)
	if err := c.Validate(); err != nil {
		t.Fatal(err)
	}
	o := rc.RuntimePrerequisiteObservation{PrerequisiteID: c.PrerequisiteID, Kind: rc.PrerequisiteKindOperationAdmissibility, OwnerModuleID: c.OwnerModuleID, ContentHash: c.SnapshotID, Dependencies: []rc.RuntimeFreshnessDependency{{Domain: rc.RuntimeResourceWorkspaceTree, OwnerModuleID: rc.RuntimeModuleFile, SubjectRef: "workspace_deliverable", Revision: "original-tree"}}}
	o.ObservationID = rc.StableRuntimePrerequisiteObservationID(o)
	f.Resources.OperationAdmissibilities = []rc.RuntimeOperationAdmissibility{c}
	f.Resources.PrerequisiteObservations = []rc.RuntimePrerequisiteObservation{o}
	f.Prerequisites.Pending = nil
	f.Focus = rc.CoverageFocus{CoverageWorkItemIDs: []common.CoverageWorkItemID{r.CoverageWorkItemID}}
	f.Coverage = []rc.RuntimeCoverageItemFact{{ID: r.CoverageWorkItemID, CWIConvergenceState: rc.RuntimeCWIConvergenceStateUnbound}}
	f.DefinitionFocuses = []rc.RuntimeDefinitionFocus{{CoverageWorkItemIDs: f.Focus.CoverageWorkItemIDs, RequiredOwnerFacts: []rc.RuntimeOwnerFactRequirement{{OwnerModuleID: c.OwnerModuleID, FactKind: rc.RuntimeOwnerFactSelectableValidationSurface, OperationKind: rc.RuntimeBlockKindManagedValidationSession, ValidationProofRequirementHash: r.Hash}}, ImplementationWorkPolicy: &rc.RuntimeImplementationWorkPolicy{InputRevisionProtocolRef: rc.RuntimeValidationInputRevisionProtocolV1, OwnerModuleID: rc.RuntimeModuleFile}}}
	return RuntimeAggregate{StateRevision: 9, Facts: f, SemanticPlanning: rc.RuntimeSemanticPlanningLedger{SchemaVersion: rc.RuntimeSemanticPlanningLedgerSchemaCurrent, Phase: rc.RuntimeSemanticPlanningRequired, DefinitionSeedHash: f.DefinitionSeed.Hash}}
}

func TestOwnerInputMaintenanceRequiresPermissionAndQuiescentOriginalSource(t *testing.T) {
	base := ownerInputMaintenanceGuardFixture(t)
	accepted, changed, err := retainRuntimeOwnerInputRevision(base)
	if err != nil || !changed || accepted.SemanticPlanning.HistoryCount() != 1 {
		t.Fatalf("original source not retained: changed=%t err=%v", changed, err)
	}
	if !pendingRuntimeOwnerInputRevision(&accepted, accepted.Facts) {
		t.Fatal("retained exact source did not enable ordinary maintenance")
	}
	for name, mutate := range map[string]func(*RuntimeAggregate){
		"no original permission": func(a *RuntimeAggregate) { a.Facts.DefinitionFocuses[0].ImplementationWorkPolicy = nil },
		"different input owner": func(a *RuntimeAggregate) {
			a.Facts.DefinitionFocuses[0].ImplementationWorkPolicy.OwnerModuleID = rc.RuntimeModuleShell
		},
		"no applicable obligation": func(a *RuntimeAggregate) { a.Facts.DefinitionFocuses[0].RequiredOwnerFacts = nil },
		"source observation lost":  func(a *RuntimeAggregate) { a.Facts.Resources.PrerequisiteObservations = nil },
		"settled CWI": func(a *RuntimeAggregate) {
			a.Facts.Coverage[0].CWIConvergenceState = rc.RuntimeCWIConvergenceStateSettled
		},
		"active operation": func(a *RuntimeAggregate) { a.ActiveDispatch = &rc.RuntimeDispatchRecord{ID: "original"} },
		"unknown unfinished round": func(a *RuntimeAggregate) {
			a.ImplementationWork.Rounds = []rc.RuntimeImplementationWorkRound{{CoverageWorkItemID: a.Facts.Focus.CoverageWorkItemIDs[0]}}
		},
		"provider in flight": func(a *RuntimeAggregate) {
			a.CandidateRequestSessions = []rc.RuntimeCandidateRequestSession{{ProviderSubmitted: true, State: rc.RuntimeCandidateRequestSessionPrepared}}
		},
	} {
		t.Run(name, func(t *testing.T) {
			a := base.CloneRaw()
			mutate(&a)
			before := a.CloneRaw()
			got, changed, err := retainRuntimeOwnerInputRevision(a)
			if err != nil || changed || !reflect.DeepEqual(got, before) {
				t.Fatalf("guard changed original authority: changed=%t err=%v", changed, err)
			}
		})
	}
	// A refreshed catalog identity with identical physical inputs cannot reset
	// the progress guard, even after the original maintenance round completed.
	accepted.ImplementationWork.Rounds = []rc.RuntimeImplementationWorkRound{{CoverageWorkItemID: base.Facts.Focus.CoverageWorkItemIDs[0], ScopeRequest: rc.RuntimeImplementationWorkScopeRequest{InputRevision: accepted.SemanticPlanning.History[0].OwnerInputRevision}, CompletedReceiptSetHash: "original-receipt-set"}}
	c := &accepted.Facts.Resources.OperationAdmissibilities[0]
	c.ObservedRevision = "refreshed"
	c.ValidationSurfaces[0].ProofRequirementUnavailabilities[0].OriginalDiagnostic.ObservedRevision = c.ObservedRevision
	c.SnapshotID = rc.StableRuntimeOperationAdmissibilitySnapshotID(*c)
	o := &accepted.Facts.Resources.PrerequisiteObservations[0]
	o.ContentHash = c.SnapshotID
	o.ObservationID = rc.StableRuntimePrerequisiteObservationID(*o)
	if _, changed, err := retainRuntimeOwnerInputRevision(accepted); err != nil || changed {
		t.Fatal("identical physical state reset maintenance", err)
	}
}

func TestOwnerInputMaintenanceCannotHideAnotherUnavailableObligation(t *testing.T) {
	a := ownerInputMaintenanceGuardFixture(t)
	v, err := rc.CompileRuntimeOwnerInputRevision(a.Facts)
	if err != nil {
		t.Fatal(err)
	}
	u := a.Facts.Resources.OperationAdmissibilities[0].ValidationSurfaces[0].ProofRequirementUnavailabilities[0]
	u.Maintenance = nil
	u.Requirement.SourceTextHash = "another-original-criterion"
	u.Requirement.Hash = rc.StableRuntimeValidationProofRequirementHash(u.Requirement)
	a.Facts.Resources.OperationAdmissibilities[0].ValidationSurfaces[0].ProofRequirementUnavailabilities = append(a.Facts.Resources.OperationAdmissibilities[0].ValidationSurfaces[0].ProofRequirementUnavailabilities, u)
	r := a.Facts.DefinitionFocuses[0].RequiredOwnerFacts[0]
	r.ValidationProofRequirementHash = u.Requirement.Hash
	a.Facts.DefinitionFocuses[0].RequiredOwnerFacts = append(a.Facts.DefinitionFocuses[0].RequiredOwnerFacts, r)
	if runtimeOwnerInputRevisionCoversUnavailable(a.Facts, v) {
		t.Fatal("maintenance hid another original unavailable obligation")
	}
}

func TestBoundOwnerFactAcquisitionReopensIntoMaintenanceOnUnavailableInput(t *testing.T) {
	attachShellUnavailableWithMaintenance := func(t *testing.T, facts rc.RuntimeFacts, catalog *rc.RuntimeOperationAdmissibility, target, content string) {
		t.Helper()
		reqs, err := rc.CompileRuntimeValidationProofRequirements(facts.DefinitionRevision, facts.DefinitionSeed.CoverageItems, facts.DefinitionFocuses)
		if err != nil || len(reqs) != 1 {
			t.Fatalf("compile runtime validation proof requirements: reqs=%+v err=%v", reqs, err)
		}
		req := reqs[0]
		binding, err := rc.RuntimeValidationProofRequirementBindingForRecipe(req, req.ValidationRecipeID, runtimeTestValidationCheckAttestations(req, req.ValidationRecipeID)...)
		if err != nil {
			t.Fatal(err)
		}
		file := rc.RuntimeValidationInputReviewFile{TargetRef: target, Content: content, ContentHash: rc.RuntimeValidationInputContentHash(content)}
		maint := &rc.RuntimeValidationInputMaintenance{
			Recipe:     &rc.RuntimeValidationRecipe{ID: req.ValidationRecipeID, Command: "check", TimeoutMillis: 60000},
			Binding:    binding,
			Files:      []rc.RuntimeValidationInputReviewFile{file},
			TargetRefs: []string{target},
		}
		unavail := rc.RuntimeValidationProofUnavailability{
			Requirement:        req,
			ValidationRecipeID: req.ValidationRecipeID,
			Maintenance:        maint,
			OriginalDiagnostic: &rc.RuntimeOriginalDiagnostic{
				SchemaVersion:    rc.RuntimeOriginalDiagnosticSchemaCurrent,
				OwnerModuleID:    rc.RuntimeModuleShell,
				ObservedRevision: "workspace-tree-owner-fact-acquisition-v2",
				OriginalClass:    "validation_readiness",
				OriginalCode:     "native_check_assertion_unresolved",
				OriginalMessage:  "missing assertion in acquired input",
				Signature:        "input/structure",
				TargetRefs:       []string{target},
			},
		}
		catalog.ObservedRevision = "workspace-tree-owner-fact-acquisition-v2"
		updatedSurface := rc.RuntimeValidationSurface{
			ID: req.ValidationRecipeID, OwnerModuleID: rc.RuntimeModuleShell, OperationKind: rc.RuntimeBlockKindManagedValidationSession,
			Readiness: rc.RuntimeValidationSurfaceReady, InputSchemaHash: "schema", InputBindingRef: "input",
			ProofApplicability: rc.RuntimeValidationProofDirect, EffectScope: rc.RuntimeEffectEphemeralSession,
			IdempotencyClass: rc.RuntimeOperationIdempotencyAtMostOnce, InputTargetOwnerModuleID: rc.RuntimeModuleFile,
			InputTargetRefs: []string{target}, ProofRequirementUnavailabilities: []rc.RuntimeValidationProofUnavailability{unavail},
		}
		replaced := false
		for i := range catalog.ValidationSurfaces {
			if catalog.ValidationSurfaces[i].ID == req.ValidationRecipeID {
				catalog.ValidationSurfaces[i] = updatedSurface
				replaced = true
				break
			}
		}
		if !replaced {
			catalog.ValidationSurfaces = append(catalog.ValidationSurfaces, updatedSurface)
		}
	}

	setupBoundBeforeShellRefresh := func(t *testing.T) (*RuntimeController, *controllerRepository, rc.RuntimeFacts, string, rc.RuntimePrerequisite) {
		t.Helper()
		_, _, facts, _ := prepareTerminalValidationOwnerFactAcquisitionAssessment(t, true)
		repo := &controllerRepository{}
		ctrl, err := NewRuntimeController(repo)
		if err != nil {
			t.Fatal(err)
		}
		definition := controllerDefinition()
		definition.CapabilityContract = []string{rc.StepKindFileWrite, rc.RuntimeBlockKindManagedValidationSession}
		policy := rc.RuntimeImplementationWorkPolicy{
			ProtocolRef:                 rc.RuntimeImplementationWorkProtocolV1,
			OwnerModuleID:               rc.RuntimeModuleFile,
			AllowedOperations:           []rc.RuntimeOperationVariantRef{{Kind: rc.StepKindFileWrite}},
			AllowedTargetPolicies:       []rc.RuntimeOperationTargetPolicy{rc.RuntimeOperationTargetPolicyProspectiveOwnerTarget},
			TargetSelectorRef:           "file/workspace-relative-new-target",
			TargetSelectorOwnerRef:      "profile/work-test",
			TargetSelectorSubjectRef:    "implementation",
			TargetSelectorCandidateRefs: []string{facts.Focus.ProspectiveTargetRefs[0]},
			MaxRepeatedWorkStates:       2,
			MaxTargetsPerRound:          2,
			RequireFreshObservation:     true,
			RequireFreshValidation:      true,
			ProtectValidationInputs:     true,
			InputRevisionProtocolRef:    rc.RuntimeValidationInputRevisionProtocolV1,
		}
		facts.DefinitionFocuses[0].ImplementationWorkPolicy = &policy
		facts.Activation.ExecutionContract.ProfileContracts = []rc.RuntimeProfileContract{{
			ID: "work-test",
			EvidenceRequirements: []rc.RuntimeProfileEvidenceRequirement{{
				ID:                       "*",
				Scope:                    facts.DefinitionFocuses[0].AssessmentScope,
				RequiredEvidenceKinds:    []string{rc.EvidenceKindValidation},
				AcceptedStepKinds:        []string{rc.RuntimeBlockKindManagedValidationSession},
				ImplementationWorkPolicy: &policy,
			}},
		}}
		facts.Resources.PrerequisiteObservations = nil
		for _, catalog := range facts.Resources.OperationAdmissibilities {
			facts.Resources.PrerequisiteObservations = append(
				facts.Resources.PrerequisiteObservations,
				runtimeTestAssessmentSemanticCatalogObservation(catalog, "workspace-tree-owner-fact-acquisition-v1"),
			)
		}
		if _, err := ctrl.initialize(context.Background(), facts, definition, nil); err != nil {
			t.Fatal(err)
		}
		if _, err := ctrl.EnsureSemanticContractSealedForOperationTest(context.Background(), "ws-v2", "run-v2"); err != nil {
			t.Fatal(err)
		}
		opened, err := ctrl.BeginCandidateAttemptForTest(context.Background(), "ws-v2", "run-v2", 0, "owner-fact-acq-maint-prefix")
		if err != nil {
			t.Fatal(err)
		}
		target := opened.Facts.Focus.ProspectiveTargetRefs[0]
		reqOpRef := opened.Decision.RequiredOutput.RequiredOperationSequence[0].RequirementID
		candidate := runtimeTestBindCandidateToCurrentFocus(t, opened, rc.RuntimeCandidate{
			StateChange: &rc.StateChangeCandidate{Operations: []rc.StateChangingOperation{{
				Operation: rc.RuntimeOperation{
					ID: "write-acq-unready", Kind: rc.StepKindFileWrite,
					RequiredOperationRef: reqOpRef, CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-v2"}, TargetRefs: []string{target}, Parameters: runtimeFileWriteParameters("package broken\n"),
				},
			}}},
		})
		if err := RecordFixtureCandidateFeasibilities(context.Background(), ctrl, "ws-v2", "run-v2", 0, candidate); err != nil {
			t.Fatal(err)
		}
		sealed, err := ctrl.AcceptCandidateAttempt(context.Background(), "ws-v2", "run-v2", 0, candidate)
		if err != nil {
			t.Fatal(err)
		}
		evidence := ExecutionEvidence{
			EventID: "event-acq-maint", WorkspaceID: "ws-v2", RunID: "run-v2", DispatchID: sealed.ActiveDispatch.ID,
			AuthoritySnapshotID: sealed.ActiveDispatch.Transaction.AuthoritySnapshotID, OperationID: runtimeTestActiveOperationID(t, sealed, 0),
			Kind: rc.EvidenceKindStateChange, Status: ExecutionEvidenceStatusAccepted,
		}
		attachRuntimeTestOwnerReceipt(t, repo.aggregate, &evidence)
		runtimeTestAttachReceiptResourceChanges(t, repo.aggregate, &evidence, []rc.RuntimeResourceChange{{
			Domain: rc.RuntimeResourceWorkspaceTree, OwnerModuleID: rc.RuntimeModuleFile,
			SubjectRef: "workspace_deliverable", BeforeRevision: "workspace-tree-owner-fact-acquisition-v1", AfterRevision: "workspace-tree-owner-fact-acquisition-v2",
		}})
		if _, err := ctrl.commitEvidence(context.Background(), evidence); err != nil {
			t.Fatal(err)
		}
		initialPending := append([]rc.RuntimePrerequisite(nil), repo.aggregate.Facts.Prerequisites.Pending...)
		var shellPrereq rc.RuntimePrerequisite
		for len(repo.aggregate.Facts.Prerequisites.Pending) != 0 {
			prerequisite := repo.aggregate.Facts.Prerequisites.Pending[0]
			if prerequisite.OwnerModuleID == rc.RuntimeModuleShell && len(repo.aggregate.Facts.Prerequisites.Pending) == 1 {
				shellPrereq = prerequisite
				break
			}
			// If Shell came first before other pending prerequisites, satisfy non-Shell first by rotating.
			if prerequisite.OwnerModuleID == rc.RuntimeModuleShell {
				var rotated bool
				for _, p := range repo.aggregate.Facts.Prerequisites.Pending {
					if p.OwnerModuleID != rc.RuntimeModuleShell {
						prerequisite = p
						rotated = true
						break
					}
				}
				if !rotated {
					shellPrereq = prerequisite
					break
				}
			}
			switch prerequisite.Kind {
			case rc.PrerequisiteKindTargetSnapshot:
				snapshot := rc.TargetSnapshot{
					TargetRef: prerequisite.SubjectRef, Content: "package broken\n", ContentHash: rc.RuntimeValidationInputContentHash("package broken\n"),
					ContentState: rc.SnapshotContentStateComplete,
				}
				if _, err := ctrl.commitPrerequisite(context.Background(), "ws-v2", "run-v2", PrerequisiteResult{PrerequisiteID: prerequisite.ID, TargetSnapshot: &snapshot}); err != nil {
					t.Fatal(err)
				}
			case rc.PrerequisiteKindTargetSelection:
				sel := rc.RuntimeTargetSelection{
					PrerequisiteID: prerequisite.ID, OwnerModuleID: prerequisite.OwnerModuleID, TargetRole: prerequisite.SubjectRef,
					SelectorRef: prerequisite.TargetSelectorRef, SelectorOwnerRef: prerequisite.TargetSelectorOwnerRef, SelectorSubjectRef: prerequisite.TargetSelectorSubjectRef,
					SelectorCandidateRefs: append([]string(nil), prerequisite.TargetSelectorCandidateRefs...), ProspectiveTargetAllOfConstraintRefs: append([]string(nil), prerequisite.ProspectiveTargetAllOfConstraintRefs...),
					Disposition: rc.RuntimeTargetSelectionUnsupported, ProspectiveTargetRef: prerequisite.ProspectiveTargetRef, ObservedRevision: "workspace-tree-owner-fact-acquisition-v2",
				}
				sel.SnapshotID = rc.StableRuntimeTargetSelectionSnapshotID(sel)
				if _, err := ctrl.commitPrerequisite(context.Background(), "ws-v2", "run-v2", PrerequisiteResult{PrerequisiteID: prerequisite.ID, TargetSelection: &sel}); err != nil {
					t.Fatal(err)
				}
			default:
				catalog, found := runtimeTestAssessmentCatalogForPrerequisite(facts.Resources.OperationAdmissibilities, prerequisite.ID)
				if !found {
					t.Fatalf("missing catalog for %+v", prerequisite)
				}
				catalog.ObservedRevision = "workspace-tree-owner-fact-acquisition-v2"
				catalog.SnapshotID = rc.StableRuntimeOperationAdmissibilitySnapshotID(catalog)
				obs := runtimeTestAssessmentSemanticCatalogObservation(catalog, "workspace-tree-owner-fact-acquisition-v2")
				if _, err := ctrl.commitPrerequisite(context.Background(), "ws-v2", "run-v2", PrerequisiteResult{PrerequisiteID: prerequisite.ID, OperationAdmissibility: &catalog, Observation: &obs}); err != nil {
					t.Fatal(err)
				}
			}
		}
		if shellPrereq.ID == "" {
			t.Fatalf("expected Shell catalog in initialPending=%+v", initialPending)
		}
		return ctrl, repo, facts, target, shellPrereq
	}

	t.Run("positive bound acquisition reopens atomically into state_change maintenance", func(t *testing.T) {
		ctrl, _, facts, target, shellPrereq := setupBoundBeforeShellRefresh(t)
		catalog, found := runtimeTestAssessmentCatalogForPrerequisite(facts.Resources.OperationAdmissibilities, shellPrereq.ID)
		if !found {
			t.Fatalf("missing shell catalog for shellPrereq=%+v", shellPrereq)
		}
		attachShellUnavailableWithMaintenance(t, facts, &catalog, target, "package broken\n")
		catalog.SnapshotID = rc.StableRuntimeOperationAdmissibilitySnapshotID(catalog)
		obs := runtimeTestAssessmentSemanticCatalogObservation(catalog, "workspace-tree-owner-fact-acquisition-v2")
		after, err := ctrl.commitPrerequisite(context.Background(), "ws-v2", "run-v2", PrerequisiteResult{PrerequisiteID: shellPrereq.ID, OperationAdmissibility: &catalog, Observation: &obs})
		if err != nil {
			t.Fatal(err)
		}
		if after.Decision.State != rc.ConvergenceStateNeedValidation {
			t.Fatalf("expected NeedValidation after bound acquisition maintenance reopen, got state=%s", after.Decision.State)
		}
		item := after.Facts.Coverage[0]
		if item.CWIConvergenceState != rc.RuntimeCWIConvergenceStateReopened || item.CurrentBindingRef != nil || len(item.ReopenLineage) != 1 || item.ReopenLineage[0].Reason != runtimeCWIReopenReasonOwnerFactAcquisitionInputMaintenance {
			t.Fatalf("unexpected CWI reopen state: %+v", item)
		}
		if !pendingRuntimeOwnerInputRevision(&after, after.Facts) {
			t.Fatal("expected pendingRuntimeOwnerInputRevision to remain active for maintenance")
		}
		if len(after.Facts.Repair.NoProgressOperationShapes) != 1 || after.Facts.Repair.NoProgressOperationShapes[0].FailureCode != runtimeCWIReopenReasonOwnerFactAcquisitionInputMaintenance {
			t.Fatalf("expected 1 acquisition no-progress shape with code %q, got %+v", runtimeCWIReopenReasonOwnerFactAcquisitionInputMaintenance, after.Facts.Repair.NoProgressOperationShapes)
		}
		if err := after.Validate(); err != nil {
			t.Fatalf("reopened maintenance aggregate failed invariants: %v", err)
		}
		if _, changedAgain, err := retainRuntimeOwnerInputRevision(after); err != nil || changedAgain {
			t.Fatalf("identical physical state re-triggered maintenance: changed=%t err=%v", changedAgain, err)
		}
	})

	t.Run("negative bound guards fail closed without reopening", func(t *testing.T) {
		for _, scenario := range []string{"no_accepted_evidence", "already_consumed_acquisition", "definition_proof_not_acquisition"} {
			t.Run(scenario, func(t *testing.T) {
				_, repo, facts, target, shellPrereq := setupBoundBeforeShellRefresh(t)
				catalog, found := runtimeTestAssessmentCatalogForPrerequisite(facts.Resources.OperationAdmissibilities, shellPrereq.ID)
				if !found {
					t.Fatal("missing shell catalog")
				}
				attachShellUnavailableWithMaintenance(t, facts, &catalog, target, "package broken\n")
				catalog.SnapshotID = rc.StableRuntimeOperationAdmissibilitySnapshotID(catalog)
				obs := runtimeTestAssessmentSemanticCatalogObservation(catalog, "workspace-tree-owner-fact-acquisition-v2")

				cand := repo.aggregate.CloneRaw()
				cand.Facts.Prerequisites.Pending = nil
				cand.Facts.Prerequisites.Satisfied = append(cand.Facts.Prerequisites.Satisfied, shellPrereq)
				catalogReplaced := false
				for i := range cand.Facts.Resources.OperationAdmissibilities {
					if cand.Facts.Resources.OperationAdmissibilities[i].OwnerModuleID == rc.RuntimeModuleShell {
						cand.Facts.Resources.OperationAdmissibilities[i] = catalog
						catalogReplaced = true
					}
				}
				if !catalogReplaced {
					cand.Facts.Resources.OperationAdmissibilities = append(cand.Facts.Resources.OperationAdmissibilities, catalog)
				}
				cand.Facts.Resources.PrerequisiteObservations = append(cand.Facts.Resources.PrerequisiteObservations, obs)
				if !missingOwnerFactIsUnavailable(cand.Facts) {
					t.Fatal("expected unavailable Shell owner fact in negative fixture")
				}
				switch scenario {
				case "no_accepted_evidence":
					cand.Facts.Evidence.Accepted = nil
				case "already_consumed_acquisition":
					acq, has, acqErr := currentRuntimeSemanticOwnerFactAcquisition(cand)
					if acqErr != nil || !has {
						t.Fatalf("expected active acquisition: has=%t err=%v", has, acqErr)
					}
					cand.Facts.Repair, _ = recordAcceptedOwnerFactAcquisitionShapes(cand, cand.Facts.Repair, acq)
				case "definition_proof_not_acquisition":
					for i := range cand.SemanticPlanning.History {
						m := cand.SemanticPlanning.History[i].Snapshot.Manifest
						if m != nil && m.Hash == cand.Facts.Coverage[0].CurrentBindingRef.SemanticManifestHash {
							for j := range m.ProofObligations {
								m.ProofObligations[j].OwnerFactAcquisition = nil
							}
						}
					}
				}
				before := cand.CloneRaw()
				got, changed, err := retainRuntimeOwnerInputRevision(cand)
				if err != nil || changed || !reflect.DeepEqual(got, before) {
					t.Fatalf("bound guard %s mutated aggregate: changed=%t err=%v", scenario, changed, err)
				}
				if scenario == "no_accepted_evidence" {
					return
				}
				_, dec, redErr := reduceRuntimeAggregateWithDirective(got, got.Facts, &got.Decision.AuthoritySnapshot)
				if redErr != nil || dec.State != rc.ConvergenceStateFailed || dec.Terminal == nil || dec.Terminal.Code != "owner_fact_convergence_exhausted" {
					t.Fatalf("bound guard %s did not exhaust fail-closed: dec=%+v err=%v", scenario, dec, redErr)
				}
			})
		}
	})
}
