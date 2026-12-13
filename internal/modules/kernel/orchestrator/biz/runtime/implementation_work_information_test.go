package runtime

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	magicevent "github.com/muidea/magicCommon/event"
	filebiz "github.com/muidea/workorch/internal/modules/blocks/file/biz"
	"github.com/muidea/workorch/internal/pkg/common"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

func setupImplementationWorkInfoTestController(t *testing.T, maxRepeated int) (*RuntimeController, *implementationWorkDetachedRepository, RuntimeAggregate) {
	t.Helper()
	targets := []string{"target.txt"}
	facts := controllerFacts()
	policy := runtimecontract.RuntimeImplementationWorkPolicy{
		ProtocolRef:                 runtimecontract.RuntimeImplementationWorkProtocolV1,
		OwnerModuleID:               runtimecontract.RuntimeModuleFile,
		AllowedOperations:           []runtimecontract.RuntimeOperationVariantRef{{Kind: runtimecontract.StepKindFileWrite}},
		AllowedTargetPolicies:       []runtimecontract.RuntimeOperationTargetPolicy{runtimecontract.RuntimeOperationTargetPolicyExistingOwnerScope},
		TargetSelectorRef:           "work-scope",
		TargetSelectorOwnerRef:      "profile/work-test",
		TargetSelectorSubjectRef:    "implementation",
		TargetSelectorCandidateRefs: targets,
		MaxRepeatedWorkStates:       maxRepeated,
		MaxTargetsPerRound:          len(targets),
		RequireFreshObservation:     true,
		RequireFreshValidation:      true,
		ProtectValidationInputs:     true,
	}
	facts.Activation.ExecutionContract.ProfileContracts = []runtimecontract.RuntimeProfileContract{{
		ID: "work-test",
		EvidenceRequirements: []runtimecontract.RuntimeProfileEvidenceRequirement{{
			ID:                       "*",
			Scope:                    "dodItem",
			RequiredEvidenceKinds:    []string{runtimecontract.EvidenceKindValidation},
			AcceptedStepKinds:        []string{runtimecontract.RuntimeBlockKindManagedValidationSession},
			ImplementationWorkPolicy: &policy,
		}},
	}}
	facts.DefinitionFocuses[0].RequiredEvidenceKinds = []string{runtimecontract.EvidenceKindValidation}
	facts.DefinitionFocuses[0].AcceptedStepKinds = []string{runtimecontract.RuntimeBlockKindManagedValidationSession}
	facts.DefinitionFocuses[0].ImplementationWorkPolicy = &policy
	facts.Focus.RequiredEvidenceKinds = []string{runtimecontract.EvidenceKindValidation}
	facts.Capabilities.ValidationKinds = []string{runtimecontract.RuntimeBlockKindManagedValidationSession}
	facts.Capabilities.GovernanceKinds = []string{runtimecontract.RuntimeBlockKindApprovalRequest, runtimecontract.RuntimeBlockKindDecisionRequest}

	catalog, prerequisite, observation := semanticPlanningCatalogFixture()
	catalog.SelectorRefs = []string{"work-scope"}
	catalog.TargetRefs = targets
	catalog.SnapshotID = runtimecontract.StableRuntimeOperationAdmissibilitySnapshotID(catalog)
	observation.ContentHash = catalog.SnapshotID
	observation.ObservationID = runtimecontract.StableRuntimePrerequisiteObservationID(observation)

	manifest := runtimecontract.WorkspaceManifest{Revision: catalog.ObservedRevision, TargetRefs: targets}
	manifestObservation := observation
	manifestObservation.Kind = runtimecontract.PrerequisiteKindManifest
	manifestObservation.PrerequisiteID = "work-manifest"
	manifestObservation.ContentHash = manifest.Revision
	manifestObservation.ObservationID = runtimecontract.StableRuntimePrerequisiteObservationID(manifestObservation)

	facts.Resources.Manifest = &manifest
	facts.Resources.OperationAdmissibilities = []runtimecontract.RuntimeOperationAdmissibility{catalog}
	facts.Resources.PrerequisiteObservations = []runtimecontract.RuntimePrerequisiteObservation{observation, manifestObservation}
	facts.Prerequisites.Satisfied = []runtimecontract.RuntimePrerequisite{
		prerequisite,
		{ID: manifestObservation.PrerequisiteID, Kind: manifestObservation.Kind, OwnerModuleID: manifestObservation.OwnerModuleID},
	}
	runtimeTestSealCurrentPolicies(&facts)

	definition := controllerDefinition()
	definition.CapabilityContract = append(definition.CapabilityContract, runtimecontract.RuntimeBlockKindDecisionRequest)

	repository := &implementationWorkDetachedRepository{}
	controller, err := NewRuntimeController(repository)
	if err != nil {
		t.Fatal(err)
	}
	aggregate, err := controller.initialize(context.Background(), facts, definition, nil)
	if err != nil {
		t.Fatal(err)
	}
	return controller, repository, aggregate
}

func driveImplementationPurposeObservation(
	t *testing.T,
	controller *RuntimeController,
	repository *implementationWorkDetachedRepository,
	aggregate RuntimeAggregate,
	logicalReqID string,
	contentSuffix string,
	purpose runtimecontract.RuntimeImplementationWorkPurpose,
	uncertainty *runtimecontract.RuntimeImplementationUncertainty,
) (RuntimeAggregate, runtimecontract.RuntimeSemanticPlanManifest, []common.CoverageWorkItemID) {
	t.Helper()
	apply := func(event RuntimeInternalEvent) {
		t.Helper()
		event.Scope = RuntimeInternalEventScope{WorkspaceID: aggregate.Facts.WorkspaceID, RunID: aggregate.Facts.RunID}
		res, err := controller.ApplyInternalEvent(context.Background(), event)
		if err != nil {
			t.Fatalf("%s: %v", event.Kind, err)
		}
		aggregate = res.Aggregate
	}

	req, err := NextRuntimeImplementationWorkScopeRequest(aggregate)
	if err != nil || req == nil {
		t.Fatalf("NextRuntimeImplementationWorkScopeRequest: req=%+v err=%v", req, err)
	}
	apply(RuntimeInternalEvent{
		Kind:      RuntimeInternalEventImplementationWorkScopeRequired,
		Authority: &RuntimeInternalAuthorityPayload{ImplementationWorkScopeRequest: req},
	})
	selection := runtimecontract.RuntimeTargetSelection{
		PrerequisiteID:        req.RequestID,
		OwnerModuleID:         req.Policy.OwnerModuleID,
		TargetRole:            "implementation_work",
		SelectorRef:           req.Policy.TargetSelectorRef,
		SelectorOwnerRef:      req.Policy.TargetSelectorOwnerRef,
		SelectorSubjectRef:    req.Policy.TargetSelectorSubjectRef,
		SelectorCandidateRefs: req.Policy.TargetSelectorCandidateRefs,
		Disposition:           runtimecontract.RuntimeTargetSelectionSelected,
		CandidateCount:        1,
		CandidateTargetRefs:   []string{"target.txt"},
		TargetRefs:            []string{"target.txt"},
		ObservedRevision:      req.ManifestBinding.Manifest.Revision,
	}
	selection.SnapshotID = runtimecontract.StableRuntimeTargetSelectionSnapshotID(selection)
	obs := req.ManifestBinding.Observation
	obs.PrerequisiteID = req.RequestID
	obs.Kind = runtimecontract.PrerequisiteKindTargetSelection
	obs.ContentHash = selection.SnapshotID
	obs.ObservationID = runtimecontract.StableRuntimePrerequisiteObservationID(obs)
	content := "content " + contentSuffix
	sum := sha256.Sum256([]byte(content))
	scope := runtimecontract.RuntimeImplementationWorkScopeObservation{
		Request:     *req,
		Selection:   selection,
		Observation: obs,
		Content: &runtimecontract.RuntimeImplementationWorkContent{
			ProtocolRef:      runtimecontract.RuntimeImplementationWorkContentV1,
			ManifestRevision: selection.ObservedRevision,
			Snapshots: []runtimecontract.TargetSnapshot{{
				TargetRef:    "target.txt",
				Content:      content,
				ContentHash:  hex.EncodeToString(sum[:]),
				ContentState: runtimecontract.SnapshotContentStateComplete,
				Size:         int64(len(content)),
			}},
		},
	}
	apply(RuntimeInternalEvent{
		Kind:      RuntimeInternalEventImplementationWorkScopeObserved,
		Authority: &RuntimeInternalAuthorityPayload{ImplementationWorkScopeObservation: &scope},
	})

	manifest, err := CompileRuntimeSemanticManifest(aggregate)
	if err != nil {
		t.Fatalf("CompileRuntimeSemanticManifest: %v", err)
	}
	apply(RuntimeInternalEvent{
		Kind:        RuntimeInternalEventSemanticPlanRequestStarted,
		Transaction: &RuntimeInternalTransactionPayload{SemanticManifest: &manifest, StablePrefixHash: "info-prefix", LogicalRequestID: logicalReqID},
	})

	obligation := manifest.ProofObligations[0]
	work := obligation.ImplementationWork
	intent := &runtimecontract.RuntimeImplementationIntent{
		DeclarationRef: obligation.DeclarationRef,
		ContentHash:    work.Scope.Content.Hash(),
		RemainingWork:  "determine exact runtime assumption before effect",
		Reason:         "need bounded factual clarification from operator (" + logicalReqID + ")",
		Uncertainty:    uncertainty.Clone(),
	}
	for _, ref := range runtimecontract.RuntimeImplementationRequirementRefs(manifest, *work, obligation.DeclarationRef) {
		intent.RequirementReviews = append(intent.RequirementReviews, runtimecontract.RuntimeImplementationRequirementReview{
			RequirementRef: ref,
			WorkRequired:   purpose == runtimecontract.RuntimeImplementationWorkPurposeStalled,
		})
	}
	order := []common.CoverageWorkItemID{manifest.CoverageItems[0].ID}
	doc := runtimecontract.RuntimeSemanticPlanDocument{
		SchemaVersion:         runtimecontract.RuntimeSemanticPlanDocumentSchemaCurrent,
		ManifestHash:          manifest.Hash,
		DefinitionSeedHash:    manifest.DefinitionSeedHash,
		PlanStep:              runtimecontract.RuntimeSemanticPlanStepCoverageOrder,
		CoverageOrder:         order,
		ImplementationPurpose: purpose,
		ImplementationIntent:  intent,
	}
	apply(RuntimeInternalEvent{
		Kind:        RuntimeInternalEventSemanticPlanEvaluated,
		Transaction: &RuntimeInternalTransactionPayload{SemanticDocument: &doc, LogicalRequestID: logicalReqID},
	})
	apply(RuntimeInternalEvent{
		Kind:      RuntimeInternalEventEligibleFocusProjected,
		Authority: &RuntimeInternalAuthorityPayload{SemanticOrderManifestHash: manifest.Hash, SemanticCoverageOrder: order},
	})

	reloaded, err := controller.Load(context.Background(), aggregate.Facts.WorkspaceID, aggregate.Facts.RunID)
	if err != nil {
		t.Fatalf("reload after %s: %v", logicalReqID, err)
	}
	return reloaded, manifest, order
}

func resolveImplementationWorkGovernanceTicket(
	t *testing.T,
	controller *RuntimeController,
	aggregate RuntimeAggregate,
	ticketID common.TicketID,
	resolutionID common.ResolutionID,
	outcome runtimecontract.RuntimeGovernanceResolutionOutcome,
	summary string,
) RuntimeAggregate {
	t.Helper()
	dep, found := GovernanceDependencyForAggregate(aggregate)
	if !found {
		t.Fatalf("expected governance dependency on aggregate, got failure=%+v", aggregate.Facts.Failure)
	}
	candManifest, err := runtimecontract.BuildRuntimeCandidateContractManifest(
		aggregate.Decision,
		runtimecontract.RuntimeCandidateManifestOwnerFactsFromResources(aggregate.Facts.Resources),
	)
	if err != nil {
		t.Fatalf("BuildRuntimeCandidateContractManifest: %v", err)
	}
	sealed, err := controller.sealGovernanceDispatch(
		context.Background(),
		aggregate.Facts.WorkspaceID,
		aggregate.Facts.RunID,
		candManifest,
		runtimecontract.RuntimeCandidate{Governance: &runtimecontract.GovernanceCandidate{ExternalDependency: dep}},
	)
	if err != nil {
		t.Fatalf("sealGovernanceDispatch: %v", err)
	}
	bound, err := controller.bindGovernanceRequest(
		context.Background(),
		sealed.Facts.WorkspaceID,
		sealed.Facts.RunID,
		runtimecontract.RuntimeGovernanceRequestRecord{
			TicketID:            ticketID,
			AuthoritySnapshotID: sealed.ActiveDispatch.Transaction.AuthoritySnapshotID,
			DispatchID:          sealed.ActiveDispatch.ID,
			DependencyKind:      dep.Kind,
			SubjectRef:          dep.SubjectRef,
			RequestedAction:     dep.RequestedAction,
			RiskLevel:           dep.RiskLevel,
			AuthorizationHash:   runtimecontract.StableRuntimeAuthorizationContextHash(dep.AuthorizationContext),
		},
	)
	if err != nil {
		t.Fatalf("bindGovernanceRequest: %v", err)
	}
	_, err = controller.commitGovernanceResolution(context.Background(), runtimecontract.RuntimeGovernanceResolution{
		ResolutionID:        resolutionID,
		TicketID:            ticketID,
		WorkspaceID:         bound.Facts.WorkspaceID,
		RunID:               bound.Facts.RunID,
		AuthoritySnapshotID: bound.ActiveDispatch.Transaction.AuthoritySnapshotID,
		DispatchID:          bound.ActiveDispatch.ID,
		DependencyKind:      dep.Kind,
		SubjectRef:          dep.SubjectRef,
		Outcome:             outcome,
		Summary:             summary,
		EvidenceRefs:        []string{"decision://" + string(resolutionID)},
	})
	if err != nil {
		t.Fatalf("commitGovernanceResolution(%s): %v", outcome, err)
	}
	reloaded, err := controller.Load(context.Background(), bound.Facts.WorkspaceID, bound.Facts.RunID)
	if err != nil {
		t.Fatalf("reload after governance resolution: %v", err)
	}
	return reloaded
}

func TestImplementationWorkInconclusiveSemanticMissingGovernanceLifecycleAndBudget(t *testing.T) {
	controller, repository, initial := setupImplementationWorkInfoTestController(t, 2)
	uncertainty := &runtimecontract.RuntimeImplementationUncertainty{
		Kind: runtimecontract.RuntimeImplementationSemanticInformationMissing,
	}

	// 1. First inconclusive (semantic_information_missing) pauses on blocked_on_decision, does NOT fail.
	paused1, manifest1, order1 := driveImplementationPurposeObservation(
		t, controller, repository, initial, "purpose-info-1", "v1",
		runtimecontract.RuntimeImplementationWorkPurposeInconclusive, uncertainty,
	)
	if paused1.Decision.State != runtimecontract.ConvergenceStateNeedGovernance ||
		paused1.Termination != nil ||
		paused1.Facts.Failure == nil ||
		paused1.Facts.Failure.Class != runtimecontract.FailureClassGovernanceDependency ||
		paused1.Facts.Failure.GovernanceDependency == nil ||
		paused1.Facts.Failure.GovernanceDependency.RequestedAction != runtimecontract.RuntimeImplementationWorkInformationAction ||
		paused1.ImplementationWork.ScopePreview == nil ||
		paused1.SemanticPlanning.Phase != runtimecontract.RuntimeSemanticPlanningOrderAccepted ||
		len(paused1.ImplementationWork.PurposeChoices) != 0 {
		t.Fatalf("first missing-info inconclusive did not pause in NeedGovernance cleanly: state=%s failure=%+v phase=%s choices=%d",
			paused1.Decision.State, paused1.Facts.Failure, paused1.SemanticPlanning.Phase, len(paused1.ImplementationWork.PurposeChoices))
	}

	// Idempotent replay of EligibleFocusProjected while paused must be a no-op.
	savesBeforeReplay := repository.saves
	replayedPaused, err := controller.ApplyInternalEvent(context.Background(), RuntimeInternalEvent{
		Kind:      RuntimeInternalEventEligibleFocusProjected,
		Scope:     RuntimeInternalEventScope{WorkspaceID: paused1.Facts.WorkspaceID, RunID: paused1.Facts.RunID},
		Authority: &RuntimeInternalAuthorityPayload{SemanticOrderManifestHash: manifest1.Hash, SemanticCoverageOrder: order1},
	})
	if err != nil || repository.saves != savesBeforeReplay || replayedPaused.Aggregate.StateRevision != paused1.StateRevision {
		t.Fatalf("paused replay mutated state: saves=%d/%d err=%v", repository.saves, savesBeforeReplay, err)
	}

	// 2. Wrong ticket / wrong SubjectRef resolution is rejected.
	wrongInfo := paused1.CloneRaw()
	if err := retireRuntimeImplementationWorkForInformation(&wrongInfo, runtimecontract.RuntimeGovernanceResolution{
		ResolutionID:   "bad-res",
		TicketID:       "bad-ticket",
		WorkspaceID:    paused1.Facts.WorkspaceID,
		RunID:          paused1.Facts.RunID,
		DependencyKind: string(runtimecontract.GovernanceDecision),
		SubjectRef:     "wrong-ref",
		Outcome:        runtimecontract.RuntimeGovernanceResolutionOutcomeContinue,
		Summary:        "unused",
	}); !errors.Is(err, common.ErrConflict) {
		t.Fatalf("wrong subject ref was accepted: %v", err)
	}

	// 3. Governance Outcome=Continue retires generation and restores planning with fact stored in Manifest.
	resumed1 := resolveImplementationWorkGovernanceTicket(
		t, controller, paused1, "ticket-work-1", "res-work-1",
		runtimecontract.RuntimeGovernanceResolutionOutcomeContinue,
		"Use loopback localhost mode instead of user namespaces.",
	)
	if resumed1.Facts.Failure != nil ||
		resumed1.Decision.State != runtimecontract.ConvergenceStateNeedValidation ||
		resumed1.ImplementationWork.ScopePreview != nil ||
		resumed1.SemanticPlanning.Phase != runtimecontract.RuntimeSemanticPlanningRequired ||
		resumed1.SemanticPlanning.HistoryCount() != 1 ||
		resumed1.SemanticPlanning.History[0].Reason != runtimecontract.RuntimeSemanticPlanningRetirementImplementationWorkInformation ||
		resumed1.SemanticPlanning.History[0].ImplementationWorkResolutionID != "res-work-1" {
		t.Fatalf("continue resolution did not cleanly retire and reset planning: decision=%s failure=%+v phase=%s history=%+v",
			resumed1.Decision.State, resumed1.Facts.Failure, resumed1.SemanticPlanning.Phase, resumed1.SemanticPlanning.History)
	}

	// Post-resolution duplicate EligibleFocusProjected replay for retired manifest1 is idempotent.
	replayedAfter, err := controller.ApplyInternalEvent(context.Background(), RuntimeInternalEvent{
		Kind:      RuntimeInternalEventEligibleFocusProjected,
		Scope:     RuntimeInternalEventScope{WorkspaceID: resumed1.Facts.WorkspaceID, RunID: resumed1.Facts.RunID},
		Authority: &RuntimeInternalAuthorityPayload{SemanticOrderManifestHash: manifest1.Hash, SemanticCoverageOrder: order1},
	})
	if err != nil || replayedAfter.Aggregate.StateRevision != resumed1.StateRevision {
		t.Fatalf("post-resolution replay failed or mutated state: rev=%d/%d err=%v", replayedAfter.Aggregate.StateRevision, resumed1.StateRevision, err)
	}

	// 4. Second inconclusive (within limit=2) pauses again, with first resolution already injected into manifest2.
	paused2, manifest2, _ := driveImplementationPurposeObservation(
		t, controller, repository, resumed1, "purpose-info-2", "v2",
		runtimecontract.RuntimeImplementationWorkPurposeInconclusive, uncertainty,
	)
	if len(manifest2.ImplementationWorkInformation) != 1 ||
		manifest2.ImplementationWorkInformation[0].ResolutionID != "res-work-1" ||
		manifest2.ImplementationWorkInformation[0].CoverageWorkItemID != "cwi-v2" {
		t.Fatalf("next manifest did not receive CWI-scoped ImplementationWorkInformation: %+v", manifest2.ImplementationWorkInformation)
	}
	resumed2 := resolveImplementationWorkGovernanceTicket(
		t, controller, paused2, "ticket-work-2", "res-work-2",
		runtimecontract.RuntimeGovernanceResolutionOutcomeContinue,
		"Mock backend expects port 18080.",
	)

	// Verify manifest tampering triggers validation error on reload/state validator.
	tampered := paused2.CloneRaw()
	tampered.SemanticPlanning.Manifest.ImplementationWorkInformation[0].Summary = "tampered summary"
	if err := validateRuntimeImplementationWorkInformationAggregate(tampered); err == nil {
		t.Fatal("tampered Manifest.ImplementationWorkInformation passed aggregate validation")
	}

	// Refresh workspace manifest revision between attempt 2 and 3: budget must NOT reset!
	resumed2.Facts.Resources.Manifest.Revision = "manifest-rev-changed"
	resumed2.Facts.Resources.OperationAdmissibilities[0].ObservedRevision = "manifest-rev-changed"
	resumed2.Facts.Resources.OperationAdmissibilities[0].SnapshotID = runtimecontract.StableRuntimeOperationAdmissibilitySnapshotID(resumed2.Facts.Resources.OperationAdmissibilities[0])
	resumed2.Facts.Resources.PrerequisiteObservations[0].ContentHash = resumed2.Facts.Resources.OperationAdmissibilities[0].SnapshotID
	resumed2.Facts.Resources.PrerequisiteObservations[0].Dependencies[0].Revision = "manifest-rev-changed"
	resumed2.Facts.Resources.PrerequisiteObservations[0].ObservationID = runtimecontract.StableRuntimePrerequisiteObservationID(resumed2.Facts.Resources.PrerequisiteObservations[0])
	resumed2.Facts.Resources.PrerequisiteObservations[1].ContentHash = "manifest-rev-changed"
	resumed2.Facts.Resources.PrerequisiteObservations[1].Dependencies[0].Revision = "manifest-rev-changed"
	resumed2.Facts.Resources.PrerequisiteObservations[1].ObservationID = runtimecontract.StableRuntimePrerequisiteObservationID(resumed2.Facts.Resources.PrerequisiteObservations[1])
	repository.aggregate = &resumed2

	// 5. Third inconclusive hits MaxImplementationWorkInformationResolutionsPerCWI=2 -> terminal failure!
	exhausted, manifest3, _ := driveImplementationPurposeObservation(
		t, controller, repository, resumed2, "purpose-info-3", "v3",
		runtimecontract.RuntimeImplementationWorkPurposeInconclusive, uncertainty,
	)
	if len(manifest3.ImplementationWorkInformation) != 2 {
		t.Fatalf("manifest3 missing 2 prior facts: %+v", manifest3.ImplementationWorkInformation)
	}
	if exhausted.Decision.State != runtimecontract.ConvergenceStateFailed ||
		exhausted.Facts.Failure == nil ||
		exhausted.Facts.Failure.Code != "implementation_work_review_inconclusive" ||
		exhausted.ImplementationWork.ScopePreview != nil ||
		len(exhausted.ImplementationWork.PurposeChoices) != 1 ||
		!strings.Contains(exhausted.Facts.Failure.Message, "conclusive") {
		t.Fatalf("exhausted third inconclusive did not fail terminally: state=%s failure=%+v choices=%+v",
			exhausted.Decision.State, exhausted.Facts.Failure, exhausted.ImplementationWork.PurposeChoices)
	}
}

func TestImplementationWorkInconclusiveGovernanceFailAndImmediateTerminals(t *testing.T) {
	t.Run("governance_fail_terminates_cleanly", func(t *testing.T) {
		controller, repository, initial := setupImplementationWorkInfoTestController(t, 2)
		paused, _, _ := driveImplementationPurposeObservation(
			t, controller, repository, initial, "purpose-fail-ticket", "v1",
			runtimecontract.RuntimeImplementationWorkPurposeInconclusive,
			&runtimecontract.RuntimeImplementationUncertainty{Kind: runtimecontract.RuntimeImplementationSemanticInformationMissing},
		)
		rejected := resolveImplementationWorkGovernanceTicket(
			t, controller, paused, "ticket-reject", "res-reject",
			runtimecontract.RuntimeGovernanceResolutionOutcomeFail,
			"operator rejected providing facts",
		)
		if rejected.Decision.State != runtimecontract.ConvergenceStateFailed ||
			rejected.Facts.Failure == nil ||
			rejected.Facts.Failure.Class != runtimecontract.FailureClassGovernanceRejected {
			t.Fatalf("governance fail outcome did not terminate cleanly: state=%s failure=%+v", rejected.Decision.State, rejected.Facts.Failure)
		}
		if len(rejected.GovernanceResolutions) != 1 || !reflect.DeepEqual(rejected.Facts.Failure.Signature, "res-reject") {
			t.Fatalf("unexpected governance rejection lineage: resolutions=%+v failure=%+v", rejected.GovernanceResolutions, rejected.Facts.Failure)
		}
	})

	t.Run("target_scope_unavailable_stays_terminal", func(t *testing.T) {
		controller, repository, initial := setupImplementationWorkInfoTestController(t, 2)
		failed, _, _ := driveImplementationPurposeObservation(
			t, controller, repository, initial, "purpose-scope-unavail", "v1",
			runtimecontract.RuntimeImplementationWorkPurposeInconclusive,
			&runtimecontract.RuntimeImplementationUncertainty{
				Kind:       runtimecontract.RuntimeImplementationTargetScopeUnavailable,
				TargetRefs: []string{"unavailable.txt"},
			},
		)
		if failed.Decision.State != runtimecontract.ConvergenceStateFailed ||
			failed.Facts.Failure == nil ||
			failed.Facts.Failure.Code != "implementation_work_review_inconclusive" ||
			len(failed.ImplementationWork.PurposeChoices) != 1 {
			t.Fatalf("target_scope_unavailable opened ticket or did not terminate: state=%s failure=%+v", failed.Decision.State, failed.Facts.Failure)
		}
	})

	t.Run("implementation_stalled_stays_terminal", func(t *testing.T) {
		ctx := context.Background()
		hub := magicevent.NewHub(16)
		t.Cleanup(func() { hub.Terminate(ctx) })
		file, err := filebiz.New(hub, nil)
		if err != nil {
			t.Fatal(err)
		}
		if err = file.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { file.Teardown(ctx) })
		directory := t.TempDir()
		if err = os.WriteFile(filepath.Join(directory, "target.txt"), []byte("state A"), 0o600); err != nil {
			t.Fatal(err)
		}
		owner := &implementationWorkRealFileFixture{
			hub:               hub,
			directory:         directory,
			maxRepeatedStates: 1,
			contentForRound: func(n int) string {
				if n%2 == 0 {
					return "state A"
				}
				return "state B"
			},
		}
		a := implementationWorkPrivatePipeline(t, runtimecontract.RuntimeImplementationWorkPurposeEffect, []string{"target.txt"}, owner)
		a = refreshImplementationHistoryTestOwners(t, owner, a)
		a = implementationWorkPrivatePipeline(t, runtimecontract.RuntimeImplementationWorkPurposeEffect, []string{"target.txt"}, owner)
		_ = refreshImplementationHistoryTestOwners(t, owner, a)
		stalled := implementationWorkPrivatePipeline(t, runtimecontract.RuntimeImplementationWorkPurposeStalled, []string{"target.txt"}, owner)
		if stalled.Decision.State != runtimecontract.ConvergenceStateFailed ||
			stalled.Facts.Failure == nil ||
			stalled.Facts.Failure.Code != "implementation_work_repeated_state_exhausted" ||
			len(stalled.ImplementationWork.PurposeChoices) != 3 ||
			stalled.ImplementationWork.PurposeChoices[2].Purpose != runtimecontract.RuntimeImplementationWorkPurposeStalled {
			t.Fatalf("implementation_stalled did not fail terminally: state=%s failure=%+v choices=%+v", stalled.Decision.State, stalled.Facts.Failure, stalled.ImplementationWork.PurposeChoices)
		}
	})
}

func TestImplementationWorkInfoDependencyIncludesOwnerFactualMetrics(t *testing.T) {
	controller, repository, initial := setupImplementationWorkInfoTestController(t, 2)
	uncertainty := &runtimecontract.RuntimeImplementationUncertainty{
		Kind:       runtimecontract.RuntimeImplementationSemanticInformationMissing,
		TargetRefs: []string{"target.txt"},
	}

	paused, _, _ := driveImplementationPurposeObservation(
		t, controller, repository, initial, "purpose-info-metrics", "v1",
		runtimecontract.RuntimeImplementationWorkPurposeInconclusive, uncertainty,
	)
	dep := paused.Facts.Failure.GovernanceDependency
	if dep == nil {
		t.Fatal("expected GovernanceDependency on paused aggregate")
	}
	cwi := paused.SemanticPlanning.CoverageOrderDocument.CoverageOrder[0]
	for _, want := range []string{
		"CWI " + string(cwi),
		"targets target.txt",
		"stage=implementation_work",
		"completedRounds=0",
		"distinctStates=0",
		"repeatedStates=0",
	} {
		if !strings.Contains(dep.Reason, want) {
			t.Fatalf("dep.Reason missing %q: %q", want, dep.Reason)
		}
	}
	if len(dep.Reason) > runtimecontract.RuntimeValidationInputReviewMaxReasonBytes {
		t.Fatalf("dep.Reason exceeded max bytes: %d", len(dep.Reason))
	}

	// Verify multi-round factual counting & distinct-state deduplication.
	policy := *initial.Facts.DefinitionFocuses[0].ImplementationWorkPolicy
	policyHash := runtimecontract.StableRuntimeImplementationWorkPolicyHash(policy)
	withRounds := paused.CloneRaw()
	withRounds.ImplementationWork.Rounds = []runtimecontract.RuntimeImplementationWorkRound{
		{
			WorkspaceID:             withRounds.Facts.WorkspaceID,
			RunID:                   withRounds.Facts.RunID,
			CoverageWorkItemID:      cwi,
			PolicyHash:              policyHash,
			Ordinal:                 1,
			CompletedReceiptSetHash: "rcpt-1",
			ScopeRequest:            runtimecontract.RuntimeImplementationWorkScopeRequest{Policy: policy},
			ScopeObservation: &runtimecontract.RuntimeImplementationWorkScopeObservation{
				Content: &runtimecontract.RuntimeImplementationWorkContent{
					Snapshots: []runtimecontract.TargetSnapshot{
						{TargetRef: "target.txt", Content: "alpha", Size: 5, ContentHash: runtimecontract.RuntimeValidationInputContentHash("alpha")},
					},
				},
			},
		},
		{
			WorkspaceID:             withRounds.Facts.WorkspaceID,
			RunID:                   withRounds.Facts.RunID,
			CoverageWorkItemID:      cwi,
			PolicyHash:              policyHash,
			Ordinal:                 2,
			CompletedReceiptSetHash: "rcpt-2",
			ScopeRequest:            runtimecontract.RuntimeImplementationWorkScopeRequest{Policy: policy},
			ScopeObservation: &runtimecontract.RuntimeImplementationWorkScopeObservation{
				Content: &runtimecontract.RuntimeImplementationWorkContent{
					Snapshots: []runtimecontract.TargetSnapshot{
						{TargetRef: "target.txt", Content: "beta", Size: 4, ContentHash: runtimecontract.RuntimeValidationInputContentHash("beta")},
					},
				},
			},
		},
		{
			WorkspaceID:             withRounds.Facts.WorkspaceID,
			RunID:                   withRounds.Facts.RunID,
			CoverageWorkItemID:      cwi,
			PolicyHash:              policyHash,
			Ordinal:                 3,
			CompletedReceiptSetHash: "rcpt-3",
			ScopeRequest:            runtimecontract.RuntimeImplementationWorkScopeRequest{Policy: policy},
			ScopeObservation: &runtimecontract.RuntimeImplementationWorkScopeObservation{
				Content: &runtimecontract.RuntimeImplementationWorkContent{
					Snapshots: []runtimecontract.TargetSnapshot{
						{TargetRef: "target.txt", Content: "alpha", Size: 5, ContentHash: runtimecontract.RuntimeValidationInputContentHash("alpha")},
					},
				},
			},
		},
		{
			WorkspaceID:        withRounds.Facts.WorkspaceID,
			RunID:              withRounds.Facts.RunID,
			CoverageWorkItemID: cwi,
			PolicyHash:         policyHash,
			Ordinal:            4,
			FailedReceiptHash:  "failed-rcpt",
			ScopeRequest:       runtimecontract.RuntimeImplementationWorkScopeRequest{Policy: policy},
			ScopeObservation: &runtimecontract.RuntimeImplementationWorkScopeObservation{
				Content: &runtimecontract.RuntimeImplementationWorkContent{
					Snapshots: []runtimecontract.TargetSnapshot{
						{TargetRef: "target.txt", Content: "gamma", Size: 5, ContentHash: runtimecontract.RuntimeValidationInputContentHash("gamma")},
					},
				},
			},
		},
	}
	multiDep := runtimeImplementationWorkInfoDependency(withRounds, withRounds.SemanticPlanning)
	for _, want := range []string{
		"completedRounds=3",
		"distinctStates=2",
	} {
		if !strings.Contains(multiDep.Reason, want) {
			t.Fatalf("multiDep.Reason missing %q: %q", want, multiDep.Reason)
		}
	}

	// Oversized model text must truncate after owner factual metrics, never before them.
	longLedger := withRounds.SemanticPlanning.Clone()
	longOrder := longLedger.CoverageOrderDocument.Clone()
	longOrder.ImplementationIntent.Reason = strings.Repeat("x", runtimecontract.RuntimeValidationInputReviewMaxReasonBytes+512)
	longLedger.CoverageOrderDocument = &longOrder
	longDep := runtimeImplementationWorkInfoDependency(withRounds, longLedger)
	if len(longDep.Reason) > runtimecontract.RuntimeValidationInputReviewMaxReasonBytes {
		t.Fatalf("longDep.Reason exceeded max bytes: %d", len(longDep.Reason))
	}
	for _, want := range []string{"stage=implementation_work", "completedRounds=3", "distinctStates=2", "repeatedStates=0"} {
		if !strings.Contains(longDep.Reason, want) {
			t.Fatalf("truncation dropped owner metric %q: %q", want, longDep.Reason)
		}
	}
}
