package runtime

import (
	"context"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/muidea/workorch/internal/pkg/common"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

func TestEvidenceApplicabilityResumeGenerationRequiresFreshObservationWithoutSemanticDrift(t *testing.T) {
	before, observation := applicabilityTransitionFixture(t)
	repository := &implementationWorkDetachedRepository{controllerRepository: controllerRepository{aggregate: &before}}
	controller, err := NewRuntimeController(repository)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	first, err := controller.ApplyInternalEvent(ctx, applicabilityInternalEvent(observation))
	if err != nil {
		t.Fatal(err)
	}
	if _, required, err := NextRuntimeEvidenceApplicabilityRequest(first.Aggregate); err != nil || required {
		t.Fatalf("same generation requery: %v", err)
	}
	contract := first.Aggregate.Facts.ReconciliationContract
	request := runtimecontract.RuntimeCWIReconciliationRequest{RequestID: "resume-generation-1", WorkspaceID: before.Facts.WorkspaceID, RunID: before.Facts.RunID, Scope: runtimecontract.RuntimeCWIReconciliationScopeCurrentRun, DefinitionRevision: contract.DefinitionRevision, BindingSetHash: contract.BindingSetHash, Bindings: contract.Bindings, WorkspaceBaselineRevision: "actual-tree-1", WorkspaceBaselineRef: "workspace-tree/actual-tree-1", Generation: 1}
	for generation := uint64(1); generation <= 2; generation++ {
		request.Generation = generation
		if generation == 2 {
			request.RequestID = "resume-generation-2"
			request.WorkspaceBaselineRevision = "actual-tree-2"
			request.WorkspaceBaselineRef = "workspace-tree/actual-tree-2"
		}
		advanced, changed, err := controller.ensureReconciliationRequest(ctx, request)
		if err != nil || !changed {
			t.Fatalf("new reconciliation generation: %v", err)
		}
		// New controller + raw JSON roundtrip: no process-local query cache.
		reloaded := runtimeTestEvidenceAggregateRoundTrip(t, advanced)
		repository.aggregate = &reloaded
		controller, err = NewRuntimeController(repository)
		if err != nil {
			t.Fatal(err)
		}
		fresh, required, err := NextRuntimeEvidenceApplicabilityRequest(reloaded)
		if err != nil || !required || fresh.ReconciliationRequestHash == "" || fresh.ReconciliationRequestHash != advanced.Reconciliation.RequestHash || fresh.RequestID == observation.Request.RequestID || fresh.EvidenceRevision != observation.Request.EvidenceRevision {
			t.Fatalf("fresh generation reused old observation: required=%v err=%v", required, err)
		}
		fact := reloaded.Facts.Evidence.Accepted[0]
		if runtimecontract.RuntimeEvidenceHasFreshApplicability(fact, reloaded.Facts.EvidenceApplicabilityDependencyPool, reloaded.Facts.EvidenceApplicabilityObservations, reloaded.Facts.ResourceMutationEvidenceRevision, reloaded.Facts.EvidenceRevision, reloaded.Reconciliation.RequestHash) {
			t.Fatal("pure consumer accepted old-generation observation")
		}
		_, decision, err := reduceRuntimeAggregateWithDirective(reloaded, reloaded.Facts, &reloaded.Decision.AuthoritySnapshot)
		if err != nil || decision.State != runtimecontract.ConvergenceStateNeedPrerequisite || len(decision.Prerequisites) != 1 || decision.Prerequisites[0].Kind != runtimecontract.RuntimeEvidenceApplicabilityPrerequisiteV1 || len(decision.RequiredOutput.AcceptedKinds) != 0 {
			t.Fatalf("new generation invented an executable proof gap or sealed success: state=%s err=%v", decision.State, err)
		}
		if err := validateCandidateAttemptBeginAuthority(reloaded); err == nil {
			t.Fatal("assessment candidate began before fresh current-generation query")
		}
		semanticHash := runtimecontract.StableRuntimeEvidenceApplicabilitySemanticHash(reloaded.Facts.EvidenceApplicabilityDependencyPool, reloaded.Facts.EvidenceApplicabilityObservations)
		duplicateResult := observation.CloneRaw()
		duplicateResult.Request = fresh
		duplicateResult.RecordedAtStateRevision = fresh.IssuedAtStateRevision + 1
		result, err := controller.ApplyInternalEvent(ctx, applicabilityInternalEvent(duplicateResult))
		if err != nil {
			t.Fatal(err)
		}
		if len(result.Aggregate.Facts.EvidenceApplicabilityDependencyPool) != 1 {
			t.Fatalf("identical fresh query duplicated dependency pool entry: len=%d", len(result.Aggregate.Facts.EvidenceApplicabilityDependencyPool))
		}
		if runtimecontract.StableRuntimeEvidenceApplicabilitySemanticHash(result.Aggregate.Facts.EvidenceApplicabilityDependencyPool, result.Aggregate.Facts.EvidenceApplicabilityObservations) != semanticHash || !reflect.DeepEqual(result.Aggregate.ExecutionBudget, before.ExecutionBudget) || !reflect.DeepEqual(result.Aggregate.OperationReceipts, before.OperationReceipts) {
			t.Fatal("identical fresh query changed semantics/effect/budget")
		}
		if _, required, err := NextRuntimeEvidenceApplicabilityRequest(result.Aggregate); err != nil || required {
			t.Fatalf("committed generation repeated query: %v", err)
		}
		if !runtimecontract.RuntimeEvidenceHasFreshApplicability(fact, result.Aggregate.Facts.EvidenceApplicabilityDependencyPool, result.Aggregate.Facts.EvidenceApplicabilityObservations, result.Aggregate.Facts.ResourceMutationEvidenceRevision, result.Aggregate.Facts.EvidenceRevision, result.Aggregate.Reconciliation.RequestHash) {
			t.Fatal("fresh matching owner result was not consumable")
		}
	}
}

func applicabilityTransitionFixture(t *testing.T) (RuntimeAggregate, runtimecontract.RuntimeEvidenceApplicabilityEventObservation) {
	t.Helper()
	reads := (runtimecontract.RuntimeOwnerRevisionSet{DefinitionRevision: "definition-v2", Entries: []runtimecontract.RuntimeOwnerRevisionRef{{OwnerKind: "capability", OwnerInstanceID: "typed-owner/ws-v2", ResourceKind: "workspace_target", ResourceID: "target", Revision: "historical-input", DependencyHash: "read-selector"}}}).WithHash()
	current := *runtimecontract.CloneRuntimeOwnerRevisionSet(&reads)
	current.Entries[0].ResourceKind = "workspace_target_content"
	current.Entries[0].Revision, current.Entries[0].DependencyHash = "postcondition", "postcondition-selector"
	current = current.WithHash()
	proof := &runtimecontract.RuntimeEvidenceApplicabilityDependencies{ProtocolRef: runtimecontract.RuntimeEvidenceApplicabilityDependenciesProtocol, OwnerRevisionSet: current}
	_, prepared, _ := prepareOwnerFactAssessmentDependencyBoundary(t, true, nil, &reads, proof, false)
	aggregate := prepared.aggregate.CloneRaw()
	if aggregate.ActiveDispatch != nil {
		t.Fatal("fixture must stop before assessment candidate")
	}
	request, err := CompileRuntimeEvidenceApplicabilityRequest(aggregate, aggregate.Facts.Evidence.Accepted[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	return aggregate, runtimecontract.RuntimeEvidenceApplicabilityEventObservation{Request: request, RecordedAtStateRevision: request.IssuedAtStateRevision + 1, CurrentDependencies: &current}
}

func applicabilityInternalEvent(observation runtimecontract.RuntimeEvidenceApplicabilityEventObservation) RuntimeInternalEvent {
	return RuntimeInternalEvent{Kind: RuntimeInternalEventEvidenceApplicabilityObserved, Scope: RuntimeInternalEventScope{WorkspaceID: "ws-v2", RunID: "run-v2"}, Authority: &RuntimeInternalAuthorityPayload{EvidenceApplicabilityBatch: []runtimecontract.RuntimeEvidenceApplicabilityEventObservation{observation}}}
}

func TestCommittedApplicabilitySourceConsumptionKeepsCurrentAndOriginalGuards(t *testing.T) {
	base, observation := applicabilityTransitionFixture(t)
	repository := &implementationWorkDetachedRepository{controllerRepository: controllerRepository{aggregate: &base}}
	controller, err := NewRuntimeController(repository)
	if err != nil {
		t.Fatal(err)
	}
	result, err := controller.ApplyInternalEvent(context.Background(), applicabilityInternalEvent(observation))
	if err != nil {
		t.Fatal(err)
	}
	for _, reload := range []bool{false, true} {
		previous := result.Aggregate.CloneRaw()
		if reload {
			previous = runtimeTestEvidenceAggregateRoundTrip(t, previous)
		}
		for _, arm := range []string{"unchanged", "duplicate", "future", "changed_fact", "changed_receipt", "changed_observation", "new_bad_source", "missing_reconciliation"} {
			t.Run(fmt.Sprintf("reload_%v/%s", reload, arm), func(t *testing.T) {
				next := previous.CloneRaw()
				next.StateRevision++
				switch arm {
				case "duplicate":
					next.Facts.EvidenceApplicabilityObservations = append(next.Facts.EvidenceApplicabilityObservations, previous.Facts.EvidenceApplicabilityObservations[0].CloneRaw())
				case "future":
					next.StateRevision = observation.RecordedAtStateRevision - 1
				case "changed_fact":
					next.Facts.Evidence.Accepted[0].SourceRef = "different original"
				case "changed_receipt":
					next.OperationReceipts[0].ExecutionKey = "different original"
				case "changed_observation":
					next.Facts.EvidenceApplicabilityObservations[0].Request.SourceReceiptHash = "different receipt"
					next.Facts.EvidenceApplicabilityObservations[0].Request = next.Facts.EvidenceApplicabilityObservations[0].Request.WithID()
				case "new_bad_source":
					added := previous.Facts.EvidenceApplicabilityObservations[0].CloneRaw()
					added.Request.IssuedAtStateRevision = previous.StateRevision
					added.RecordedAtStateRevision = next.StateRevision
					added.Request.SourceEvidenceHash = "invented source"
					added.Request = added.Request.WithID()
					next.Facts.EvidenceApplicabilityObservations = append(next.Facts.EvidenceApplicabilityObservations, added)
				case "missing_reconciliation":
					// A matching committed observation still needs its original
					// read-generation reference; no preimage may supply that anew.
					withFence := previous.Facts.EvidenceApplicabilityObservations[0].CloneRaw()
					withFence.Request.ReconciliationRequestHash = "absent generation"
					withFence.Request = withFence.Request.WithID()
					next.Facts.EvidenceApplicabilityObservations[0] = withFence
				}
				before := previous.CloneRaw()
				image := ownerStateSourceImage(nil, next)
				image.AggregateJoins = func(gate *runtimecontract.RuntimeOwnerInvariantSourceGate) error {
					return next.validateOwnerAggregateTransition(&previous, gate)
				}
				err := runtimecontract.CompileRuntimeOwnerStateTransition(ownerStateRecord(previous), image)
				if (err == nil) != (arm == "unchanged") {
					t.Fatalf("source consumption %s: %v", arm, err)
				}
				if !reflect.DeepEqual(before, previous) {
					t.Fatal("source consumption changed its formal preimage")
				}
			})
		}
	}
}

func TestApplicabilityRequestAndObservationKeepCompleteIndependentSourceGates(t *testing.T) {
	base, observation := applicabilityTransitionFixture(t)
	for _, arm := range []string{"exact", "reload", "unrelated_invalid_event", "receipt_drift"} {
		t.Run(arm, func(t *testing.T) {
			before := base.CloneRaw()
			switch arm {
			case "reload":
				before = runtimeTestEvidenceAggregateRoundTrip(t, before)
			case "unrelated_invalid_event":
				// This deliberately unaccepted snapshot needs cold admission;
				// current request joins cannot replace that original gate.
				before.ProcessedEventIDs = []string{"same", "same"}
			case "receipt_drift":
				before.OperationReceipts[0].ExecutionKey = "changed-original-receipt"
			}
			original := before.CloneRaw()
			request, compileErr := CompileRuntimeEvidenceApplicabilityRequest(before, observation.Request.SourceEvidenceID)
			gateErr := before.Validate()
			if gateErr != nil && fmt.Sprint(compileErr) != fmt.Sprint(gateErr) {
				t.Fatalf("public entry skipped the first full-source error: %v != %v", compileErr, gateErr)
			}
			// Do not feed a deliberately corrupted snapshot to the fixture for
			// already-committed owner reads. Keep the full raw admission boundary.
			repository := &controllerRepository{aggregate: &before}
			controller, err := NewRuntimeController(repository)
			if err != nil {
				t.Fatal(err)
			}
			result, applyErr := controller.ApplyInternalEvent(context.Background(), applicabilityInternalEvent(observation))
			if arm == "exact" || arm == "reload" {
				if compileErr != nil || !reflect.DeepEqual(request, observation.Request) || applyErr != nil || repository.saves != 1 {
					t.Fatalf("unchanged full source failed: compile=%v apply=%v", compileErr, applyErr)
				}
				if !reflect.DeepEqual(original.OperationReceipts, result.Aggregate.OperationReceipts) || !reflect.DeepEqual(original.ExecutionBudget, result.Aggregate.ExecutionBudget) || !reflect.DeepEqual(original.Facts.Coverage, result.Aggregate.Facts.Coverage) {
					t.Fatal("read observation created effect, budget consumption or credit")
				}
			} else if gateErr == nil || applyErr == nil || repository.saves != 0 || !reflect.DeepEqual(original, *repository.aggregate) {
				t.Fatalf("invalid source crossed the owner gate: full=%v apply=%v", gateErr, applyErr)
			}
		})
	}
}

func TestApplicabilityRevisionFenceIncludesCompletedFocusBeforeCurrentClosure(t *testing.T) {
	aggregate, observation := applicabilityTransitionFixture(t)
	facts := aggregate.CloneRaw().Facts
	// Typed reducer fixture only: a later focus cannot hide an earlier current
	// proof. The production mainline independently exercises actual owners/CAS.
	facts.CompletedFocuses = append(facts.CompletedFocuses, facts.Focus)
	facts.Focus = runtimecontract.CoverageFocus{ID: "later-focus", CoverageWorkItemIDs: []common.CoverageWorkItemID{"later-cwi"}, RequiredEvidenceKinds: []string{runtimecontract.EvidenceKindValidation}}
	if !runtimeApplicabilityRevisionPending(facts, aggregate.CoverageProofLineage) {
		t.Fatal("completed-focus current proof escaped new-revision sampling fence")
	}
	decision, pending, err := runtimeApplicabilityPrerequisiteDecision(runtimecontract.RuntimeDecision{Focus: facts.Focus}, facts, &aggregate, aggregate.CoverageProofLineage)
	if err != nil || !pending || decision.State != runtimecontract.ConvergenceStateNeedPrerequisite || decision.Terminal != nil || len(decision.RequiredOutput.AcceptedKinds) != 0 || decision.Prerequisites[0].SubjectRef != string(facts.Evidence.Accepted[0].ID) {
		t.Fatalf("earlier proof read became an unrelated executable target gap: state=%s pending=%v err=%v", decision.State, pending, err)
	}
	// A projection is not an authorable/bootstrap requirement or a generic
	// owner-fact acquisition. Only the original current-read transaction may
	// resolve it; it does not fabricate a new resource observation.
	if runtimecontract.RuntimePrerequisiteKindSupported(decision.Prerequisites[0].Kind) {
		t.Fatal("decision-only current-read debt entered generic acquisition inventory")
	}
	facts.Focus.RequireAssessment = false
	if _, pending, err := runtimeApplicabilityPrerequisiteDecision(runtimecontract.RuntimeDecision{Focus: facts.Focus}, facts, &aggregate, aggregate.CoverageProofLineage); err != nil || !pending {
		t.Fatal("read debt vanished without an assessment/verification-policy guard")
	}
	if _, err := runtimecontract.AppendRuntimeEvidenceApplicabilityObservation(&facts, observation); err != nil {
		t.Fatal(err)
	}
	if runtimeApplicabilityRevisionPending(facts, aggregate.CoverageProofLineage) {
		t.Fatal("exact observed completed-focus source remained pending")
	}
	facts.EvidenceRevision += "1"
	if runtimeApplicabilityRevisionPending(facts, aggregate.CoverageProofLineage) {
		t.Fatal("read-only evidence revision advance invalidated existing completed-focus observation")
	}
	facts.ResourceMutationEvidenceRevision = facts.EvidenceRevision
	if !runtimeApplicabilityRevisionPending(facts, aggregate.CoverageProofLineage) {
		t.Fatal("old completed-focus observation became fresh after durable resource mutation revision")
	}
	facts.CompletedFocuses = nil
	if runtimeApplicabilityRevisionPending(facts, aggregate.CoverageProofLineage) {
		t.Fatal("historical source without current binding blocked unrelated proof")
	}
}

func TestEvidenceApplicabilityObservationIsRevisionFencedDetachedAndIdempotent(t *testing.T) {
	before, observation := applicabilityTransitionFixture(t)
	repository := &implementationWorkDetachedRepository{controllerRepository: controllerRepository{aggregate: &before}}
	controller, err := NewRuntimeController(repository)
	if err != nil {
		t.Fatal(err)
	}
	result, err := controller.ApplyInternalEvent(context.Background(), applicabilityInternalEvent(observation))
	if err != nil {
		t.Fatal(err)
	}
	if result.Aggregate.StateRevision != before.StateRevision+1 || repository.saves != 1 || len(result.Aggregate.Facts.EvidenceApplicabilityObservations) != 1 {
		t.Fatal("owner observation was not committed exactly once")
	}
	if !reflect.DeepEqual(before.OperationReceipts, result.Aggregate.OperationReceipts) || !reflect.DeepEqual(before.Facts.Evidence, result.Aggregate.Facts.Evidence) || !reflect.DeepEqual(before.ExecutionBudget, result.Aggregate.ExecutionBudget) || !reflect.DeepEqual(before.Facts.Coverage, result.Aggregate.Facts.Coverage) {
		t.Fatal("matching observation changed original receipt, effect, budget or credit")
	}
	for _, copy := range []RuntimeAggregate{result.Aggregate.CloneRaw(), runtimeTestEvidenceAggregateRoundTrip(t, result.Aggregate)} {
		if err := copy.Validate(); err != nil {
			t.Fatal(err)
		}
		copy.Facts.EvidenceApplicabilityDependencyPool[0].RevisionSet.Entries[0].Revision = "caller-change"
		resolved, resolveErr := runtimecontract.ResolveRuntimeEvidenceApplicabilityDependencies(result.Aggregate.Facts.EvidenceApplicabilityDependencyPool, result.Aggregate.Facts.EvidenceApplicabilityObservations[0])
		if resolveErr != nil || resolved.Entries[0].Revision != "postcondition" {
			t.Fatal("observation clone/reload shared original current bytes")
		}
	}
	restarted, err := NewRuntimeController(repository)
	if err != nil {
		t.Fatal(err)
	}
	replay, err := restarted.ApplyInternalEvent(context.Background(), applicabilityInternalEvent(observation))
	if err != nil || repository.saves != 1 || !reflect.DeepEqual(replay.Aggregate, result.Aggregate) {
		t.Fatalf("exact duplicate changed persisted source: %v", err)
	}
	changed := observation.CloneRaw()
	changed.CurrentDependencies.Entries[0].Revision = "different-response"
	*changed.CurrentDependencies = changed.CurrentDependencies.WithHash()
	if _, err := restarted.ApplyInternalEvent(context.Background(), applicabilityInternalEvent(changed)); err == nil || repository.saves != 1 {
		t.Fatal("changed duplicate bypassed original observation")
	}
}

func TestApplicabilityReadDebtRejectsForgedProjectionAndGenericAcquisition(t *testing.T) {
	before, _ := applicabilityTransitionFixture(t)
	if before.Decision.State != runtimecontract.ConvergenceStateNeedPrerequisite || len(before.Decision.Prerequisites) != 1 || before.Validate() != nil {
		t.Fatal("fixture lacks valid original current-read debt")
	}
	for _, field := range []string{"identity", "source", "owner", "operation-authority", "generic-facts"} {
		t.Run(field, func(t *testing.T) {
			forged := before.CloneRaw()
			switch field {
			case "identity":
				forged.Decision.Prerequisites[0].ID = "caller-chosen-read-debt"
				forged.Decision.RequiredOutput.PrerequisiteIDs = []string{forged.Decision.Prerequisites[0].ID}
			case "source":
				forged.Decision.Prerequisites[0].SubjectRef = "unobserved-source"
			case "owner":
				forged.Decision.Prerequisites[0].OwnerModuleID = "caller-owner"
			case "operation-authority":
				forged.Decision.RequiredOutput.AcceptedKinds = []string{runtimecontract.StepKindFileWrite}
			case "generic-facts":
				forged.Facts.Prerequisites.Pending = append(forged.Facts.Prerequisites.Pending, forged.Decision.Prerequisites[0])
			}
			// Coordinated snapshot/hash copies cannot substitute for original
			// source admission or turn the projection into owner acquisition.
			sealed, err := runtimecontract.SealRuntimeDecision(forged.Facts, forged.Decision, 0)
			if err == nil {
				forged.Decision = sealed
				if forged.Validate() == nil {
					t.Fatal("forged read-debt projection crossed full aggregate gate")
				}
			}
		})
	}
	// Query/seal guards do not spend another attempt while a read is owed.
	repository := &implementationWorkDetachedRepository{controllerRepository: controllerRepository{aggregate: &before}}
	controller, err := NewRuntimeController(repository)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := controller.BeginCandidateAttemptForTest(context.Background(), "ws-v2", "run-v2", 0, "premature-read-debt"); err == nil || repository.saves != 0 || !reflect.DeepEqual(*repository.aggregate, before) {
		t.Fatal("read-only prerequisite debt admitted candidate/provider authority or spent budget")
	}
}

func TestEvidenceApplicabilityObservationRejectsStaleAndForgedSourcesWithoutCAS(t *testing.T) {
	for _, name := range []string{"late", "evidence", "receipt", "dispatch", "operation", "raw", "identity", "definition", "missing_pair", "envelope"} {
		t.Run(name, func(t *testing.T) {
			before, observation := applicabilityTransitionFixture(t)
			repository := &implementationWorkDetachedRepository{controllerRepository: controllerRepository{aggregate: &before}}
			controller, err := NewRuntimeController(repository)
			if err != nil {
				t.Fatal(err)
			}
			switch name {
			case "late":
				observation.Request.IssuedAtStateRevision--
				observation.RecordedAtStateRevision--
			case "evidence":
				observation.Request.SourceEvidenceHash = "forged"
			case "receipt":
				observation.Request.SourceReceiptHash = "forged"
			case "dispatch":
				observation.Request.DispatchID = "other"
			case "operation":
				observation.Request.OperationID = "other"
			case "raw":
				observation.CurrentDependencies.Entries[0].Revision += " "
			case "identity":
				observation.CurrentDependencies.Entries[0].ResourceID = "other"
				*observation.CurrentDependencies = observation.CurrentDependencies.WithHash()
			case "definition":
				observation.CurrentDependencies.DefinitionRevision = "other"
				*observation.CurrentDependencies = observation.CurrentDependencies.WithHash()
			case "missing_pair":
				observation.Missing = true
			}
			observation.Request = observation.Request.WithID()
			event := applicabilityInternalEvent(observation)
			if name == "envelope" {
				event.Authority.CloseActiveDispatch = true
			}
			if _, err := controller.ApplyInternalEvent(context.Background(), event); err == nil || repository.saves != 0 || !reflect.DeepEqual(*repository.aggregate, before) {
				t.Fatal("stale/forged owner observation changed aggregate")
			}
		})
	}
}

func TestEvidenceApplicabilityObservationCASFailureAndResponseLossPreserveOriginal(t *testing.T) {
	for _, afterCommit := range []bool{false, true} {
		t.Run(map[bool]string{false: "before_cas", true: "after_cas_response_loss"}[afterCommit], func(t *testing.T) {
			before, observation := applicabilityTransitionFixture(t)
			repository := &implementationWorkDetachedRepository{controllerRepository: controllerRepository{aggregate: &before}, failBefore: !afterCommit, failAfter: afterCommit}
			controller, err := NewRuntimeController(repository)
			if err != nil {
				t.Fatal(err)
			}
			event := applicabilityInternalEvent(observation)
			if _, err := controller.ApplyInternalEvent(context.Background(), event); err == nil {
				t.Fatal("CAS fault was lost")
			}
			persisted, err := repository.Load(context.Background(), "ws-v2", "run-v2")
			if err != nil || persisted.Validate() != nil || (!afterCommit && !reflect.DeepEqual(before, persisted)) {
				t.Fatalf("fault damaged original aggregate: %v", err)
			}
			restarted, err := NewRuntimeController(repository)
			if err != nil {
				t.Fatal(err)
			}
			result, err := restarted.ApplyInternalEvent(context.Background(), event)
			if err != nil || repository.saves != 1 || len(result.Aggregate.Facts.EvidenceApplicabilityObservations) != 1 || result.Aggregate.StateRevision != before.StateRevision+1 {
				t.Fatalf("restart did not retain exact single observation CAS: %v", err)
			}
		})
	}
}

func TestEvidenceApplicabilityStaleObservationReopensOnlyOriginalCredit(t *testing.T) {
	for _, missing := range []bool{false, true} {
		t.Run(map[bool]string{false: "changed_bytes", true: "missing_resource"}[missing], func(t *testing.T) {
			before, observation := applicabilityTransitionFixture(t)
			// Explicit already-credited CWI fixture, as in reconciliation tests.
			// This is not a producer of acceptance or an end-to-end completion oracle.
			before.Facts.Coverage[0].State = runtimecontract.RuntimeCoverageItemStateSatisfied
			before.Facts.Coverage[0].CWIConvergenceState = runtimecontract.RuntimeCWIConvergenceStateSettled
			if err := before.Validate(); err != nil {
				t.Fatalf("credited source fixture: %v", err)
			}
			if missing {
				observation.Missing, observation.CurrentDependencies = true, nil
			} else {
				observation.CurrentDependencies.Entries[0].Revision = "later-bytes"
				*observation.CurrentDependencies = observation.CurrentDependencies.WithHash()
			}
			repository := &implementationWorkDetachedRepository{controllerRepository: controllerRepository{aggregate: &before}}
			controller, err := NewRuntimeController(repository)
			if err != nil {
				t.Fatal(err)
			}
			result, err := controller.ApplyInternalEvent(context.Background(), applicabilityInternalEvent(observation))
			if err != nil {
				t.Fatal(err)
			}
			item := result.Aggregate.Facts.Coverage[0]
			if item.State == runtimecontract.RuntimeCoverageItemStateSatisfied || item.CWIConvergenceState != runtimecontract.RuntimeCWIConvergenceStateReopened || item.CurrentBindingRef != nil || len(item.ReopenLineage) != 1 || item.ReopenLineage[0].TriggerRef != observation.Request.RequestID {
				t.Fatal("stale observation retained credit or lost exact reopen provenance")
			}
			if !runtimecontract.RuntimeEvidenceHasStaleApplicability(before.Facts.Evidence.Accepted[0], result.Aggregate.Facts.EvidenceApplicabilityDependencyPool, result.Aggregate.Facts.EvidenceApplicabilityObservations, result.Aggregate.Facts.EvidenceRevision) {
				t.Fatal("original evidence remained current after its precise dependency changed")
			}
			if !reflect.DeepEqual(before.OperationReceipts, result.Aggregate.OperationReceipts) || !reflect.DeepEqual(before.Facts.Evidence, result.Aggregate.Facts.Evidence) || !reflect.DeepEqual(before.ExecutionBudget, result.Aggregate.ExecutionBudget) || repository.saves != 1 {
				t.Fatal("stale/reopen changed historical receipt/effect/budget or repeated CAS")
			}
			if err := runtimeTestEvidenceAggregateRoundTrip(t, result.Aggregate).Validate(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

// Complete read compilation must match the independent public gates, including
// first errors, while returning detached query data without any owner write.
func TestEvidenceApplicabilityReadMatchesIndependentCompleteGates(t *testing.T) {
	base, _ := applicabilityTransitionFixture(t)
	for _, arm := range []string{"unchanged", "header", "receipt", "budget", "evidence", "scope"} {
		t.Run(arm, func(t *testing.T) {
			a := base.CloneRaw()
			switch arm {
			case "header":
				a.ResultFeedbackVersion = 0
			case "receipt":
				a.OperationReceipts[0].AfterHash = "altered original receipt"
			case "budget":
				a.ExecutionBudget.Policy.PolicyRevision = "altered current policy"
			case "evidence":
				a.Facts.Evidence.Accepted[0].Summary += "altered original evidence"
			case "scope":
				a.Facts.WorkspaceID = "different-workspace"
			}
			before := a.CloneRaw()
			want, required, wantErr := NextRuntimeEvidenceApplicabilityRequest(a)
			got, source, gotRequired, gotErr := CompileRuntimeEvidenceApplicabilityRead(a)
			if fmt.Sprint(gotErr) != fmt.Sprint(wantErr) || required != gotRequired || !reflect.DeepEqual(got, want) {
				t.Fatalf("complete read changed request/first error: %v / %v", gotErr, wantErr)
			}
			if gotErr == nil && gotRequired {
				independent, err := CompileRuntimeOperationReadSource(a, want.DispatchID, want.OperationID, want.SourceReceiptHash)
				if err != nil || !reflect.DeepEqual(independent, source) {
					t.Fatalf("read source differs from independent exact compiler: %v", err)
				}
				source.OriginalDependencies.Entries[0].Revision = "caller mutation"
				source.Operation.TargetRefs[0] = "caller mutation"
				source.ApplicabilitySource.OwnerRevisionSet.Entries[0].Revision = "caller mutation"
			}
			if !reflect.DeepEqual(a, before) {
				t.Fatal("read compile/result mutation changed original authority")
			}
		})
	}
}

func TestEvidenceApplicabilityDeferredDuringImplementationWorkPurpose(t *testing.T) {
	base, _ := applicabilityTransitionFixture(t)
	if _, required, err := NextRuntimeEvidenceApplicabilityRequest(base); err != nil || !required {
		t.Fatalf("base applicability fixture did not require read: required=%t err=%v", required, err)
	}
	aggregate := base.CloneRaw()
	// Move the earlier settled/accepted evidence focus to CompletedFocuses and
	// focus on an eligible Unbound CWI that declares an ImplementationWorkPolicy.
	priorFocus := aggregate.Facts.Focus.Normalized()
	aggregate.Facts.CompletedFocuses = append(aggregate.Facts.CompletedFocuses, priorFocus)
	workPolicy := runtimecontract.RuntimeImplementationWorkPolicy{
		ProtocolRef:                 runtimecontract.RuntimeImplementationWorkProtocolV1,
		OwnerModuleID:               runtimecontract.RuntimeModuleFile,
		MaxTargetsPerRound:          1,
		MaxRepeatedWorkStates:       2,
		TargetSelectorRef:           "work-defer-scope",
		TargetSelectorOwnerRef:      "profile/work-defer",
		TargetSelectorSubjectRef:    "implementation",
		TargetSelectorCandidateRefs: []string{"main.go"},
		AllowedOperations:           []runtimecontract.RuntimeOperationVariantRef{{Kind: runtimecontract.StepKindFileWrite}},
		AllowedTargetPolicies:       []runtimecontract.RuntimeOperationTargetPolicy{runtimecontract.RuntimeOperationTargetPolicyExistingOwnerScope},
		RequireFreshObservation:     true,
		RequireFreshValidation:      true,
		ProtectValidationInputs:     true,
	}
	workCWI := common.CoverageWorkItemID("cwi-work-defer")
	workSlice := "slice-work-defer"
	workScope := "dodItem"
	workID := "work-defer"
	workText := "work defer criterion"
	aggregate.Facts.Activation.ExecutionContract.ProfileContracts = append(
		aggregate.Facts.Activation.ExecutionContract.ProfileContracts,
		runtimecontract.RuntimeProfileContract{
			ID: "profile-work-defer",
			EvidenceRequirements: []runtimecontract.RuntimeProfileEvidenceRequirement{{
				ID:                       workID,
				Scope:                    workScope,
				RequiredEvidenceKinds:    []string{runtimecontract.EvidenceKindValidation},
				AcceptedStepKinds:        []string{runtimecontract.RuntimeBlockKindManagedValidationSession},
				ImplementationWorkPolicy: &workPolicy,
			}},
		},
	)
	aggregate.Facts.DefinitionSeed.CoverageItems = append(aggregate.Facts.DefinitionSeed.CoverageItems, runtimecontract.RuntimeCoverageItem{
		ID: workCWI, SliceID: workSlice, SourceScope: workScope, SourceID: workID, TargetText: workText, Order: 2,
	})
	aggregate.Facts.DefinitionSeed.Slices = append(aggregate.Facts.DefinitionSeed.Slices, runtimecontract.RuntimeAcceptanceSlice{
		ID: workSlice, CoverageWorkItemIDs: []common.CoverageWorkItemID{workCWI},
	})
	aggregate.Facts.DefinitionSeed.Hash = runtimecontract.StableRuntimeDefinitionSeedHash(aggregate.Facts.DefinitionSeed)
	declarationRef := runtimecontract.CanonicalRuntimeDefinitionEvidenceDeclarationRef(workScope, workID)
	aggregate.Facts.DefinitionFocuses = append(aggregate.Facts.DefinitionFocuses, runtimecontract.RuntimeDefinitionFocus{
		ID:                       "focus-work-defer",
		SliceID:                  workSlice,
		CoverageWorkItemIDs:      []common.CoverageWorkItemID{workCWI},
		AssessmentScope:          workScope,
		AssessmentID:             workID,
		AssessmentText:           workText,
		EvidenceDeclarationRef:   declarationRef,
		RequiredEvidenceKinds:    []string{runtimecontract.EvidenceKindValidation},
		AcceptedStepKinds:        []string{runtimecontract.RuntimeBlockKindManagedValidationSession},
		ImplementationWorkPolicy: &workPolicy,
	})
	aggregate.Facts.Focus = runtimecontract.CoverageFocus{
		ID:                     "semantic-pending/" + string(workCWI),
		SliceID:                workSlice,
		CoverageWorkItemIDs:    []common.CoverageWorkItemID{workCWI},
		AssessmentScope:        workScope,
		AssessmentID:           workID,
		AssessmentText:         workText,
		EvidenceDeclarationRef: declarationRef,
		RequiredEvidenceKinds:  []string{runtimecontract.EvidenceKindValidation},
		AcceptedStepKinds:      []string{runtimecontract.RuntimeBlockKindManagedValidationSession},
	}
	aggregate.Facts.Coverage = append(aggregate.Facts.Coverage, runtimecontract.RuntimeCoverageItemFact{
		ID:                  workCWI,
		SliceID:             workSlice,
		SourceScope:         workScope,
		SourceID:            workID,
		TargetText:          workText,
		State:               runtimecontract.RuntimeCoverageItemStateOpen,
		CWIConvergenceState: runtimecontract.RuntimeCWIConvergenceStateUnbound,
		FocusID:             aggregate.Facts.Focus.ID,
	})
	aggregate.SemanticPlanning = runtimecontract.RuntimeSemanticPlanningLedger{
		SchemaVersion:      runtimecontract.RuntimeSemanticPlanningLedgerSchemaCurrent,
		Phase:              runtimecontract.RuntimeSemanticPlanningRequired,
		DefinitionSeedHash: aggregate.Facts.DefinitionSeed.Hash,
	}

	if !RuntimeImplementationWorkPurposePending(aggregate) {
		t.Fatal("expected RuntimeImplementationWorkPurposePending=true for active implementation work focus")
	}
	if _, required, err := nextRuntimeEvidenceApplicabilityRequest(aggregate); err != nil || required {
		t.Fatalf("cross-CWI applicability was not deferred during ImplementationWork: required=%t err=%v", required, err)
	}
	if _, pending, err := runtimeApplicabilityPrerequisiteDecision(runtimecontract.RuntimeDecision{Focus: aggregate.Facts.Focus}, aggregate.Facts, &aggregate, aggregate.CoverageProofLineage); err != nil || pending {
		t.Fatalf("reducer injected applicability prerequisite during ImplementationWork: pending=%t err=%v", pending, err)
	}

	withScope := aggregate.CloneRaw()
	withScope.ImplementationWork.ScopePreview = &runtimecontract.RuntimeImplementationWorkScopePreview{
		Request: runtimecontract.RuntimeImplementationWorkScopeRequest{CoverageWorkItemID: workCWI},
	}
	withScope.SemanticPlanning.Phase = runtimecontract.RuntimeSemanticPlanningOrderRequestOpen
	if !RuntimeImplementationWorkPurposePending(withScope) {
		t.Fatal("expected RuntimeImplementationWorkPurposePending=true while ScopePreview is active")
	}
	if _, required, err := nextRuntimeEvidenceApplicabilityRequest(withScope); err != nil || required {
		t.Fatalf("cross-CWI applicability was not deferred while ScopePreview is active: required=%t err=%v", required, err)
	}
	if err := candidateRequestSessionActionAllowed(withScope, runtimecontract.RuntimeProviderDocumentSemanticPlan); err != nil {
		t.Fatalf("candidateRequestSessionActionAllowed blocked ImplementationWork semantic request for cross-CWI applicability: %v", err)
	}

	// Selecting terminal_proof immediately restores cross-CWI applicability checks.
	withTerminal := withScope.CloneRaw()
	withTerminal.ImplementationWork.PurposeChoices = []runtimecontract.RuntimeImplementationWorkPurposeChoice{{
		CoverageWorkItemID: workCWI,
		ScopeRequestID:     "scope-req-work-defer",
		Purpose:            runtimecontract.RuntimeImplementationWorkPurposeTerminal,
	}}
	if RuntimeImplementationWorkPurposePending(withTerminal) {
		t.Fatal("terminal_proof left RuntimeImplementationWorkPurposePending=true")
	}
	if _, required, err := nextRuntimeEvidenceApplicabilityRequest(withTerminal); err != nil || !required {
		t.Fatalf("terminal_proof did not restore cross-CWI applicability check: required=%t err=%v", required, err)
	}
	if _, pending, err := runtimeApplicabilityPrerequisiteDecision(runtimecontract.RuntimeDecision{Focus: withTerminal.Facts.Focus}, withTerminal.Facts, &withTerminal, withTerminal.CoverageProofLineage); err != nil || !pending {
		t.Fatalf("reducer did not restore applicability prerequisite after terminal_proof: pending=%t err=%v", pending, err)
	}
	if err := candidateRequestSessionActionAllowed(withTerminal, runtimecontract.RuntimeProviderDocumentSemanticPlan); err == nil {
		t.Fatal("candidateRequestSessionActionAllowed allowed terminal semantic request while cross-CWI applicability remained pending")
	}

	// RepairDirective clears ImplementationWork exemption while Focus Repair Isolation keeps other-CWI applicability deferred until repair clears or terminates.
	withRepair := withTerminal.CloneRaw()
	withRepair.Facts.RepairDirective = &runtimecontract.RuntimeRepairDirective{
		ID:            "repair-restore",
		FocusID:       withRepair.Facts.Focus.ID,
		RequiredState: runtimecontract.ConvergenceStateNeedValidation,
	}
	if RuntimeImplementationWorkPurposePending(withRepair) {
		t.Fatal("RepairDirective left RuntimeImplementationWorkPurposePending=true")
	}
	if _, required, err := nextRuntimeEvidenceApplicabilityRequest(withRepair); err != nil || required {
		t.Fatalf("active RepairDirective should isolate other-CWI applicability: required=%t err=%v", required, err)
	}
	if _, pending, err := runtimeApplicabilityPrerequisiteDecision(runtimecontract.RuntimeDecision{Focus: withRepair.Facts.Focus}, withRepair.Facts, &withRepair, withRepair.CoverageProofLineage); err != nil || pending {
		t.Fatalf("active RepairDirective should defer other-CWI applicability prerequisite: pending=%t err=%v", pending, err)
	}
	if err := candidateRequestSessionActionAllowed(withRepair, runtimecontract.RuntimeProviderDocumentSemanticPlan); err != nil {
		t.Fatalf("candidateRequestSessionActionAllowed blocked active repair request for other-CWI applicability: %v", err)
	}
	// Clearing RepairDirective immediately restores cross-CWI applicability checks.
	withRepair.Facts.RepairDirective = nil
	if _, required, err := nextRuntimeEvidenceApplicabilityRequest(withRepair); err != nil || !required {
		t.Fatalf("clearing RepairDirective did not restore cross-CWI applicability check: required=%t err=%v", required, err)
	}
}

func TestFocusRepairIsolationDefersOnlyOtherCWIs(t *testing.T) {
	base, _ := applicabilityTransitionFixture(t)
	focusCWI := common.CoverageWorkItemID("cwi-focus-repair")
	focusSlice := "slice-focus-repair"
	focusScope := "dodItem"
	focusID := "focus-repair-item"
	focusText := "focus repair criterion"
	declarationRef := runtimecontract.CanonicalRuntimeDefinitionEvidenceDeclarationRef(focusScope, focusID)

	priorFocus := base.Facts.Focus.Normalized()
	base.Facts.CompletedFocuses = append(base.Facts.CompletedFocuses, priorFocus)
	base.Facts.Coverage[0].State = runtimecontract.RuntimeCoverageItemStateSatisfied
	base.Facts.Coverage[0].CWIConvergenceState = runtimecontract.RuntimeCWIConvergenceStateSettled
	base.Facts.DefinitionSeed.CoverageItems = append(base.Facts.DefinitionSeed.CoverageItems, runtimecontract.RuntimeCoverageItem{
		ID: focusCWI, SliceID: focusSlice, SourceScope: focusScope, SourceID: focusID, TargetText: focusText, Order: 2,
	})
	base.Facts.DefinitionSeed.Slices = append(base.Facts.DefinitionSeed.Slices, runtimecontract.RuntimeAcceptanceSlice{
		ID: focusSlice, CoverageWorkItemIDs: []common.CoverageWorkItemID{focusCWI},
	})
	base.Facts.DefinitionSeed.Hash = runtimecontract.StableRuntimeDefinitionSeedHash(base.Facts.DefinitionSeed)
	base.Facts.DefinitionFocuses = append(base.Facts.DefinitionFocuses, runtimecontract.RuntimeDefinitionFocus{
		ID:                     "focus-repair-def",
		SliceID:                focusSlice,
		CoverageWorkItemIDs:    []common.CoverageWorkItemID{focusCWI},
		AssessmentScope:        focusScope,
		AssessmentID:           focusID,
		AssessmentText:         focusText,
		EvidenceDeclarationRef: declarationRef,
		RequiredEvidenceKinds:  []string{runtimecontract.EvidenceKindValidation},
		AcceptedStepKinds:      []string{runtimecontract.RuntimeBlockKindManagedValidationSession},
	})
	base.Facts.Focus = runtimecontract.CoverageFocus{
		ID:                     "semantic-focus-repair",
		SliceID:                focusSlice,
		CoverageWorkItemIDs:    []common.CoverageWorkItemID{focusCWI},
		AssessmentScope:        focusScope,
		AssessmentID:           focusID,
		AssessmentText:         focusText,
		EvidenceDeclarationRef: declarationRef,
		RequiredEvidenceKinds:  []string{runtimecontract.EvidenceKindValidation},
		AcceptedStepKinds:      []string{runtimecontract.RuntimeBlockKindManagedValidationSession},
	}
	base.Facts.Coverage = append(base.Facts.Coverage, runtimecontract.RuntimeCoverageItemFact{
		ID:                  focusCWI,
		SliceID:             focusSlice,
		SourceScope:         focusScope,
		SourceID:            focusID,
		TargetText:          focusText,
		State:               runtimecontract.RuntimeCoverageItemStateOpen,
		CWIConvergenceState: runtimecontract.RuntimeCWIConvergenceStateBound,
		FocusID:             base.Facts.Focus.ID,
	})
	base.SemanticPlanning = runtimecontract.RuntimeSemanticPlanningLedger{
		SchemaVersion:      runtimecontract.RuntimeSemanticPlanningLedgerSchemaCurrent,
		Phase:              runtimecontract.RuntimeSemanticPlanningOrderRequestOpen,
		DefinitionSeedHash: base.Facts.DefinitionSeed.Hash,
	}

	// RepairDirective on current focus defers other-CWI ("cwi-1") applicability.
	withDirective := base.CloneRaw()
	withDirective.Facts.RepairDirective = &runtimecontract.RuntimeRepairDirective{
		ID:            "repair-dir-1",
		FocusID:       withDirective.Facts.Focus.ID,
		RequiredState: runtimecontract.ConvergenceStateNeedValidation,
	}
	if _, required, err := nextRuntimeEvidenceApplicabilityRequest(withDirective); err != nil || required {
		t.Fatalf("expected other-CWI applicability deferred during RepairDirective, required=%t err=%v", required, err)
	}
	if _, pending, err := runtimeApplicabilityPrerequisiteDecision(runtimecontract.RuntimeDecision{Focus: withDirective.Facts.Focus}, withDirective.Facts, &withDirective, withDirective.CoverageProofLineage); err != nil || pending {
		t.Fatalf("expected reducer applicability prerequisite deferred during RepairDirective, pending=%t err=%v", pending, err)
	}

	// Current-focus evidence MUST NOT be deferred even while RepairDirective is active on that focus.
	sameFocusWithRepair, _ := applicabilityTransitionFixture(t)
	sameFocusWithRepair.Facts.Coverage[0].State = runtimecontract.RuntimeCoverageItemStateOpen
	sameFocusWithRepair.Facts.RepairDirective = &runtimecontract.RuntimeRepairDirective{
		ID:            "repair-dir-self",
		FocusID:       sameFocusWithRepair.Facts.Focus.ID,
		RequiredState: runtimecontract.ConvergenceStateNeedValidation,
	}
	req, required, err := nextRuntimeEvidenceApplicabilityRequest(sameFocusWithRepair)
	if err != nil || !required || req.SourceEvidenceID != sameFocusWithRepair.Facts.Evidence.Accepted[0].ID {
		t.Fatalf("expected current-focus evidence NOT deferred during repair: required=%t req=%+v err=%v", required, req, err)
	}
	if err := candidateRequestSessionActionAllowed(sameFocusWithRepair, runtimecontract.RuntimeProviderDocumentOperations); err == nil {
		t.Fatal("expected current-focus applicability to still block candidateRequestSessionActionAllowed during repair")
	}

	// FailureInputReview and targetless validation failures also isolate other-CWI applicability.
	withInputReview := base.CloneRaw()
	withInputReview.SemanticPlanning.FailureInputReview = &runtimecontract.RuntimeValidationFailureInputReview{
		Feedback: runtimecontract.RuntimeSemanticExecutionFeedback{CoverageWorkItemID: focusCWI},
	}
	if _, required, err := nextRuntimeEvidenceApplicabilityRequest(withInputReview); err != nil || required {
		t.Fatalf("expected other-CWI applicability deferred during FailureInputReview, required=%t err=%v", required, err)
	}

	withTargetlessFailure := base.CloneRaw()
	withTargetlessFailure.Facts.Failure = &runtimecontract.FailureFact{
		Class:                        runtimecontract.FailureClassExecutionRejected,
		Code:                         "validation_failed",
		Message:                      "failed",
		ValidationFailureObservation: &runtimecontract.RuntimeValidationFailureObservation{FailureSignature: "sig-test"},
	}
	if _, required, err := nextRuntimeEvidenceApplicabilityRequest(withTargetlessFailure); err != nil || required {
		t.Fatalf("expected other-CWI applicability deferred during targetless validation failure, required=%t err=%v", required, err)
	}

	// Determined failure restores applicability immediately (never hides terminal contract defects).
	withDeterminedFailure := withDirective.CloneRaw()
	withDeterminedFailure.Facts.Failure = &runtimecontract.FailureFact{
		Class:   runtimecontract.FailureClassExecutionRejected,
		Code:    runtimeValidationDiagnosticOutputUnavailable,
		Message: "diagnostic output unavailable",
	}
	if _, required, err := nextRuntimeEvidenceApplicabilityRequest(withDeterminedFailure); err != nil || !required {
		t.Fatalf("expected determined failure to restore cross-CWI applicability, required=%t err=%v", required, err)
	}

	// runtimeApplicabilityRevisionPending (focus advancement / terminal fence) never defers other-CWI applicability.
	if !runtimeApplicabilityRevisionPending(withDirective.Facts, withDirective.CoverageProofLineage) {
		t.Fatal("expected runtimeApplicabilityRevisionPending to stay strict even while RepairDirective is active")
	}
}

func TestEvidenceApplicabilityBatchAndReadOnlyMutationFloor(t *testing.T) {
	before, obsTemplate := applicabilityTransitionFixture(t)
	origFact := before.Facts.Evidence.Accepted[0]
	var origReceipt runtimecontract.RuntimeOperationReceipt
	for _, r := range before.OperationReceipts {
		if origFact.SourceRef == "runtime-receipt/"+r.ExecutionKey && r.OperationID == origFact.OperationID {
			origReceipt = r
			break
		}
	}
	var origDispatch runtimecontract.RuntimeDispatchRecord
	origDispatchIdx := -1
	for idx, d := range before.CompletedDispatches {
		if d.ID == origFact.DispatchID {
			origDispatch = d
			origDispatchIdx = idx
			break
		}
	}
	if origDispatchIdx < 0 {
		t.Fatal("fixture missing original completed dispatch")
	}

	// Add a second distinct accepted fact + receipt + dispatch so two attributable facts require EAO reads.
	secondReceipt := origReceipt.Clone()
	secondReceiptHash := runtimecontract.StableRuntimeOperationReceiptHash(secondReceipt)

	baselineRev := nextEvidenceRevision(before.EvidenceSequence)
	before.EvidenceSequence++
	secondRev := nextEvidenceRevision(before.EvidenceSequence)
	before.Facts.EvidenceRevision = secondRev

	secondDispatch := origDispatch.Clone()
	secondDispatch.Transaction.EvidenceRevision = baselineRev
	secondDispatch.Transaction.AuthoritySnapshotID = runtimecontract.StableAuthoritySnapshotIDForTransaction(secondDispatch.WorkspaceID, secondDispatch.RunID, secondDispatch.Transaction)
	secondDispatch.ID = runtimecontract.StableRuntimeDispatchID(secondDispatch.Transaction, secondDispatch.CandidateHash)
	secondReceipt.ExecutionKey = runtimecontract.StableRuntimeOperationExecutionKey(secondDispatch.WorkspaceID, secondDispatch.RunID, secondDispatch.ID, secondReceipt.OperationID)
	secondReceiptHash = runtimecontract.StableRuntimeOperationReceiptHash(secondReceipt)

	secondFact := origFact
	secondFact.ID = common.EvidenceRecordID("runtime-receipt|" + secondReceiptHash)
	secondFact.SourceRef = "runtime-receipt/" + secondReceipt.ExecutionKey
	secondFact.DispatchID = secondDispatch.ID
	secondFact.Revision = secondRev
	secondFact.AuthoritySnapshotID = secondDispatch.Transaction.AuthoritySnapshotID
	secondFactHash := runtimecontract.StableRuntimeEvidenceFactHash(secondFact)
	if len(secondDispatch.OperationExecutions) > 0 {
		secondDispatch.OperationExecutions[0].ExecutionKey = secondReceipt.ExecutionKey
		secondDispatch.OperationExecutions[0].OwnerReceiptRef = secondFact.SourceRef
		secondDispatch.OperationExecutions[0].OwnerReceiptHash = secondReceiptHash
		secondDispatch.OperationExecutions[0].EvidenceFactID = secondFact.ID
		secondDispatch.OperationExecutions[0].EvidenceFactHash = secondFactHash
		secondDispatch.OperationExecutions[0].AuthorityHash = runtimecontract.StableRuntimeOperationExecutionAuthorityHash(secondDispatch.OperationExecutions[0])
	}
	secondDispatch.OperationAuthorityHash = runtimecontract.StableRuntimeOperationExecutionAuthoritiesHash(secondDispatch.OperationExecutions)
	secondDispatch.DispatchAuthorityHash = runtimecontract.StableRuntimeDispatchAuthorityHash(secondDispatch)
	for _, b := range before.OperationGovernanceBindings {
		if b.OperationDispatchID == origDispatch.ID && b.OperationID == origFact.OperationID {
			clonedBinding := b
			clonedBinding.OperationDispatchID = secondDispatch.ID
			clonedBinding.ExecutionKey = secondReceipt.ExecutionKey
			if len(secondDispatch.OperationExecutions) > 0 {
				clonedBinding.ExecutionAuthorityHash = secondDispatch.OperationExecutions[0].AuthorityHash
			}
			before.OperationGovernanceBindings = append(before.OperationGovernanceBindings, clonedBinding)
		}
	}
	for _, attempt := range before.CandidateAttempts {
		if attempt.DispatchID == origDispatch.ID {
			clonedAttempt := attempt
			clonedAttempt.Transaction = secondDispatch.Transaction
			clonedAttempt.AuthorityContractID = runtimecontract.StableAuthorityContractID(secondDispatch.WorkspaceID, secondDispatch.RunID, secondDispatch.Transaction)
			clonedAttempt.DispatchID = secondDispatch.ID
			clonedAttempt.DispatchAuthorityHash = secondDispatch.DispatchAuthorityHash
			if clonedAttempt.LogicalRequestID != "" {
				origReqID := clonedAttempt.LogicalRequestID
				clonedAttempt.LogicalRequestID += "-second"
				for _, session := range before.CandidateRequestSessions {
					if session.LogicalRequestID == origReqID {
						clonedSession := session
						clonedSession.LogicalRequestID = clonedAttempt.LogicalRequestID
						clonedSession.Transaction = secondDispatch.Transaction
						if clonedSession.ExpectedDocument != nil {
							expectedCopy := *clonedSession.ExpectedDocument
							expectedCopy.LogicalRequestID = clonedAttempt.LogicalRequestID
							expectedCopy.Hash = runtimecontract.StableRuntimeExpectedDocumentHash(expectedCopy)
							clonedSession.ExpectedDocument = &expectedCopy
							if clonedSession.LastDocumentFraming != nil {
								framingCopy := *clonedSession.LastDocumentFraming
								framingCopy.ExpectedDocumentHash = expectedCopy.Hash
								clonedSession.LastDocumentFraming = &framingCopy
							}
						}
						before.CandidateRequestSessions = append(before.CandidateRequestSessions, clonedSession)
						break
					}
				}
			}
			before.CandidateAttempts = append(before.CandidateAttempts, clonedAttempt)
			break
		}
	}

	before.OperationReceipts = append(before.OperationReceipts, secondReceipt)
	before.CompletedDispatches = append(before.CompletedDispatches, secondDispatch)
	before.ProcessedEventIDs = appendNormalizedString(before.ProcessedEventIDs, string(secondFact.ID))
	before.Facts.Evidence.Accepted = append(before.Facts.Evidence.Accepted, secondFact)
	slices.SortFunc(before.Facts.Evidence.Accepted, func(a, b runtimecontract.EvidenceFact) int {
		return strings.Compare(string(a.ID), string(b.ID))
	})
	if err := before.Validate(); err != nil {
		t.Fatalf("multi-fact fixture invalid: %v", err)
	}

	reads, err := before.EvidenceApplicabilityRead()
	if err != nil || len(reads) != 2 {
		t.Fatalf("expected 2 attributable EAO read items, got len=%d err=%v", len(reads), err)
	}
	obs1 := obsTemplate.CloneRaw()
	obs1.Request = reads[0].Request
	obs1.RecordedAtStateRevision = obs1.Request.IssuedAtStateRevision + 1
	obs2 := obsTemplate.CloneRaw()
	obs2.Request = reads[1].Request
	obs2.RecordedAtStateRevision = obs2.Request.IssuedAtStateRevision + 1

	repository := &implementationWorkDetachedRepository{controllerRepository: controllerRepository{aggregate: &before}}
	controller, err := NewRuntimeController(repository)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()

	// Fail-closed: empty batch, duplicate SourceEvidenceID in batch, partial duplicate batch.
	if _, err := controller.ApplyInternalEvent(ctx, RuntimeInternalEvent{
		Kind:      RuntimeInternalEventEvidenceApplicabilityObserved,
		Scope:     RuntimeInternalEventScope{WorkspaceID: before.Facts.WorkspaceID, RunID: before.Facts.RunID},
		Authority: &RuntimeInternalAuthorityPayload{EvidenceApplicabilityBatch: nil},
	}); err == nil || repository.saves != 0 {
		t.Fatalf("empty applicability batch was not rejected: %v", err)
	}
	if _, err := controller.ApplyInternalEvent(ctx, RuntimeInternalEvent{
		Kind:      RuntimeInternalEventEvidenceApplicabilityObserved,
		Scope:     RuntimeInternalEventScope{WorkspaceID: before.Facts.WorkspaceID, RunID: before.Facts.RunID},
		Authority: &RuntimeInternalAuthorityPayload{EvidenceApplicabilityBatch: []runtimecontract.RuntimeEvidenceApplicabilityEventObservation{obs1, obs1}},
	}); err == nil || repository.saves != 0 {
		t.Fatalf("duplicate SourceEvidenceID applicability batch was not rejected: %v", err)
	}

	// Valid single-CAS batch commit for both facts.
	batchEvent := RuntimeInternalEvent{
		Kind:      RuntimeInternalEventEvidenceApplicabilityObserved,
		Scope:     RuntimeInternalEventScope{WorkspaceID: before.Facts.WorkspaceID, RunID: before.Facts.RunID},
		Authority: &RuntimeInternalAuthorityPayload{EvidenceApplicabilityBatch: []runtimecontract.RuntimeEvidenceApplicabilityEventObservation{obs1, obs2}},
	}
	committed, err := controller.ApplyInternalEvent(ctx, batchEvent)
	if err != nil {
		t.Fatalf("single-CAS batch EAO failed: %v", err)
	}
	if repository.saves != 1 || committed.Aggregate.StateRevision != before.StateRevision+1 || len(committed.Aggregate.Facts.EvidenceApplicabilityObservations) != 2 {
		t.Fatalf("batch commit did not land in 1 CAS: saves=%d rev=%d->%d obs=%d", repository.saves, before.StateRevision, committed.Aggregate.StateRevision, len(committed.Aggregate.Facts.EvidenceApplicabilityObservations))
	}

	// Idempotent batch replay performs 0 additional CAS saves.
	replayed, err := controller.ApplyInternalEvent(ctx, batchEvent)
	if err != nil || repository.saves != 1 || !reflect.DeepEqual(ownerStateRecord(replayed.Aggregate), ownerStateRecord(committed.Aggregate)) {
		t.Fatalf("idempotent batch replay failed or saved: err=%v saves=%d", err, repository.saves)
	}

	// Partial duplicate batch (1 old RequestID + 1 new request) fails closed with 0 saves.
	obs2Changed := obs2.CloneRaw()
	obs2Changed.Request.IssuedAtStateRevision = committed.Aggregate.StateRevision
	obs2Changed.Request = obs2Changed.Request.WithID()
	obs2Changed.RecordedAtStateRevision = obs2Changed.Request.IssuedAtStateRevision + 1
	if _, err := controller.ApplyInternalEvent(ctx, RuntimeInternalEvent{
		Kind:      RuntimeInternalEventEvidenceApplicabilityObserved,
		Scope:     RuntimeInternalEventScope{WorkspaceID: before.Facts.WorkspaceID, RunID: before.Facts.RunID},
		Authority: &RuntimeInternalAuthorityPayload{EvidenceApplicabilityBatch: []runtimecontract.RuntimeEvidenceApplicabilityEventObservation{obs1, obs2Changed}},
	}); err == nil || repository.saves != 1 {
		t.Fatalf("partial duplicate batch was not rejected: %v", err)
	}

	// Read-only EvidenceRevision advance without advancing ResourceMutationEvidenceRevision
	// keeps both existing observations fresh and requires 0 EAO reads.
	readOnly := committed.Aggregate.CloneRaw()
	readOnly.EvidenceSequence += 3
	readOnly.Facts.EvidenceRevision = nextEvidenceRevision(readOnly.EvidenceSequence)
	if pending, err := readOnly.EvidenceApplicabilityRead(); err != nil || len(pending) != 0 {
		t.Fatalf("read-only EvidenceRevision advance re-triggered EAO reads: len=%d err=%v", len(pending), err)
	}
	for i, fact := range readOnly.Facts.Evidence.Accepted {
		if !runtimecontract.RuntimeEvidenceHasFreshApplicability(fact, readOnly.Facts.EvidenceApplicabilityDependencyPool, readOnly.Facts.EvidenceApplicabilityObservations, readOnly.Facts.ResourceMutationEvidenceRevision, readOnly.Facts.EvidenceRevision, readOnly.Reconciliation.RequestHash) {
			t.Fatalf("fact %d lost freshness on read-only EvidenceRevision advance", i)
		}
	}

	// Durable mutation advancing ResourceMutationEvidenceRevision invalidates prior observations
	// and requires re-observing both facts.
	mutated := readOnly.CloneRaw()
	mutated.Facts.ResourceMutationEvidenceRevision = mutated.Facts.EvidenceRevision
	if pending, err := mutated.EvidenceApplicabilityRead(); err != nil || len(pending) != 2 {
		t.Fatalf("durable ResourceMutationEvidenceRevision advance did not require 2 EAO reads: len=%d err=%v", len(pending), err)
	}
	for i, fact := range mutated.Facts.Evidence.Accepted {
		if runtimecontract.RuntimeEvidenceHasFreshApplicability(fact, mutated.Facts.EvidenceApplicabilityDependencyPool, mutated.Facts.EvidenceApplicabilityObservations, mutated.Facts.ResourceMutationEvidenceRevision, mutated.Facts.EvidenceRevision, mutated.Reconciliation.RequestHash) {
			t.Fatalf("fact %d remained fresh after durable ResourceMutationEvidenceRevision advance", i)
		}
	}
}
