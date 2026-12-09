package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	magicevent "github.com/muidea/magicCommon/event"
	filebiz "github.com/muidea/workorch/internal/modules/blocks/file/biz"
	fileevents "github.com/muidea/workorch/internal/modules/blocks/file/pkg/events"
	"github.com/muidea/workorch/internal/pkg/common"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

func sameFreshnessStrings(got, want []string) bool {
	if len(got) != len(want) {
		return false
	}
	for index := range got {
		if got[index] != want[index] {
			return false
		}
	}
	return true
}

func runtimeTestPrerequisitePresent(values []runtimecontract.RuntimePrerequisite, id string) bool {
	for _, value := range values {
		if value.ID == id {
			return true
		}
	}
	return false
}

func runtimeTestPrerequisiteObservationPresent(values []runtimecontract.RuntimePrerequisiteObservation, id string) bool {
	for _, value := range values {
		if value.ObservationID == id {
			return true
		}
	}
	return false
}

func runtimeTestOperationAdmissibilityPresent(values []runtimecontract.RuntimeOperationAdmissibility, prerequisiteID string) bool {
	for _, value := range values {
		if value.PrerequisiteID == prerequisiteID {
			return true
		}
	}
	return false
}

func TestRuntimeSemanticCatalogScopeGapRespectsTypedTargetPolicy(t *testing.T) {
	base := RuntimeAggregate{
		ResultFeedbackVersion: runtimecontract.RuntimeResultFeedbackVersionCurrent,
		SemanticPlanning:      runtimecontract.RuntimeSemanticPlanningLedger{Phase: runtimecontract.RuntimeSemanticPlanningRequired},
		Facts: runtimecontract.RuntimeFacts{Focus: runtimecontract.CoverageFocus{
			ID: "semantic-pending/cwi", CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi"},
			TargetRefs: []string{"main.go"}, AcceptedStepKinds: []string{runtimecontract.StepKindGitWrite},
			AcceptedOperationVariants: []runtimecontract.RuntimeOperationVariantRef{{Kind: runtimecontract.StepKindGitWrite, VariantID: "commit"}},
		}},
	}
	prerequisite := runtimecontract.RuntimePrerequisite{
		ID: "operation_admissibility:git", Kind: runtimecontract.PrerequisiteKindOperationAdmissibility,
		OwnerModuleID: runtimecontract.RuntimeModuleGit, RequiredCapabilities: []string{runtimecontract.StepKindGitWrite},
	}
	catalog := runtimecontract.RuntimeOperationAdmissibility{
		PrerequisiteID: prerequisite.ID, OwnerModuleID: prerequisite.OwnerModuleID,
		OperationKinds: []string{runtimecontract.StepKindGitWrite}, OperationVariants: []runtimecontract.RuntimeOperationAdmissibilityVariant{{
			Kind: runtimecontract.StepKindGitWrite, VariantID: "commit",
			AllowedTargetPolicies: []runtimecontract.RuntimeOperationTargetPolicy{runtimecontract.RuntimeOperationTargetPolicyExistingOwnerScope},
			SelectorRefs:          []string{"workspace-repository"},
		}}, ObservedRevision: "repository-v1",
	}
	catalog.SnapshotID = runtimecontract.StableRuntimeOperationAdmissibilitySnapshotID(catalog)
	observation := runtimecontract.RuntimePrerequisiteObservation{
		PrerequisiteID: prerequisite.ID, Kind: prerequisite.Kind, OwnerModuleID: prerequisite.OwnerModuleID,
		ContentHash: catalog.SnapshotID,
	}
	observation.ObservationID = runtimecontract.StableRuntimePrerequisiteObservationID(observation)
	base.Facts.Prerequisites.Satisfied = []runtimecontract.RuntimePrerequisite{prerequisite}
	base.Facts.Resources.OperationAdmissibilities = []runtimecontract.RuntimeOperationAdmissibility{catalog}
	base.Facts.Resources.PrerequisiteObservations = []runtimecontract.RuntimePrerequisiteObservation{observation}

	if gap, found := NextRuntimeSemanticCatalogScopeGap(base); found {
		t.Fatalf("closed Git owner scope was treated as an exact-target gap: %+v", gap)
	}

	exact := catalog
	exact.OperationVariants[0].AllowedTargetPolicies = []runtimecontract.RuntimeOperationTargetPolicy{runtimecontract.RuntimeOperationTargetPolicyExactTarget}
	exact.OperationVariants[0].SelectorRefs = nil
	exact.TargetRefs = []string{"other.go"}
	exact.SnapshotID = runtimecontract.StableRuntimeOperationAdmissibilitySnapshotID(exact)
	exactObservation := observation
	exactObservation.ContentHash = exact.SnapshotID
	exactObservation.ObservationID = runtimecontract.StableRuntimePrerequisiteObservationID(exactObservation)
	base.Facts.Resources.OperationAdmissibilities = []runtimecontract.RuntimeOperationAdmissibility{exact}
	base.Facts.Resources.PrerequisiteObservations = []runtimecontract.RuntimePrerequisiteObservation{exactObservation}
	gap, found := NextRuntimeSemanticCatalogScopeGap(base)
	if !found || gap.PrerequisiteID != prerequisite.ID || gap.CatalogSnapshotID != exact.SnapshotID ||
		!sameRuntimeTargetRefs(gap.RequiredTargetRefs, []string{"main.go"}) {
		t.Fatalf("missing exact target did not produce a bounded scope gap: gap=%+v found=%v", gap, found)
	}
}

func TestPrerequisiteStaleInvalidatesProposalAndReacquiresWithoutCandidateDebt(t *testing.T) {
	ctx := context.Background()
	repository := &controllerRepository{}
	controller, err := NewRuntimeController(repository)
	if err != nil {
		t.Fatal(err)
	}
	facts := controllerFacts()
	facts.ConvergencePolicy = runtimecontract.DefaultRuntimeConvergencePolicy()
	facts.RecoveryPolicy.MaxPrerequisiteRefreshes = 2
	inventory := runtimecontract.RuntimeOperationAdmissibility{
		PrerequisiteID: "test-semantic-file", OwnerModuleID: runtimecontract.RuntimeModuleFile,
		OperationKinds: []string{runtimecontract.StepKindFileWrite}, TargetRefs: []string{"target.txt"}, ObservedRevision: "tree-v1",
	}
	inventory.SnapshotID = runtimecontract.StableRuntimeOperationAdmissibilitySnapshotID(inventory)
	prerequisite := runtimecontract.RuntimePrerequisite{
		ID: inventory.PrerequisiteID, Kind: runtimecontract.PrerequisiteKindOperationAdmissibility,
		OwnerModuleID: runtimecontract.RuntimeModuleFile, RequiredCapabilities: []string{runtimecontract.StepKindFileWrite},
	}
	observation := runtimecontract.RuntimePrerequisiteObservation{
		PrerequisiteID: prerequisite.ID, Kind: prerequisite.Kind, OwnerModuleID: prerequisite.OwnerModuleID,
		ContentHash: inventory.SnapshotID,
		Dependencies: []runtimecontract.RuntimeFreshnessDependency{{
			Domain: runtimecontract.RuntimeResourceWorkspaceTree, OwnerModuleID: runtimecontract.RuntimeModuleFile,
			SubjectRef: "workspace_deliverable", Revision: inventory.ObservedRevision,
		}},
	}
	observation.ObservationID = runtimecontract.StableRuntimePrerequisiteObservationID(observation)
	facts.Resources.OperationAdmissibilities = []runtimecontract.RuntimeOperationAdmissibility{inventory}
	facts.Resources.PrerequisiteObservations = []runtimecontract.RuntimePrerequisiteObservation{observation}
	facts.Prerequisites.Satisfied = []runtimecontract.RuntimePrerequisite{prerequisite}
	initialized := runtimeTestInitializeAndSealSemanticContract(t, ctx, controller, facts, controllerDefinition(), nil)
	inventory, found := runtimeOperationAdmissibilityForKind(
		initialized.Facts.Resources.OperationAdmissibilities,
		runtimecontract.RuntimeModuleFile,
		runtimecontract.StepKindFileWrite,
	)
	if !found {
		t.Fatal("sealed semantic fixture has no File admissibility")
	}
	observation, found = CurrentSemanticCatalogObservation(initialized, inventory)
	if !found {
		t.Fatal("sealed semantic fixture has no File catalog observation")
	}
	prerequisite = runtimecontract.RuntimePrerequisite{
		ID: inventory.PrerequisiteID, Kind: runtimecontract.PrerequisiteKindOperationAdmissibility,
		Scope: runtimecontract.RuntimePrerequisiteScopeGlobal, OwnerModuleID: runtimecontract.RuntimeModuleFile,
		RequiredCapabilities: append([]string(nil), inventory.OperationKinds...),
	}
	initialFreshnessHash := initialized.Decision.AuthoritySnapshot.PrerequisiteFreshnessHash
	if initialFreshnessHash == "" {
		t.Fatal("fresh observation did not contribute to authority transaction")
	}
	candidate := runtimecontract.RuntimeCandidate{StateChange: &runtimecontract.StateChangeCandidate{Operations: []runtimecontract.StateChangingOperation{{Operation: runtimecontract.RuntimeOperation{
		ID: "write-1", Kind: runtimecontract.StepKindFileWrite, CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-v2"},
		TargetRefs: []string{"target.txt"}, Parameters: runtimeFileWriteParameters("state"),
	}}}}}
	if _, err := controller.BeginCandidateAttemptForTest(ctx, "ws-v2", "run-v2", 0, "stable-prefix"); err != nil {
		t.Fatal(err)
	}
	if _, err := controller.recordCandidateProposal(ctx, "ws-v2", "run-v2", 0, candidate); err != nil {
		t.Fatal(err)
	}
	stale := runtimecontract.RuntimePrerequisiteStale{
		PrerequisiteID: prerequisite.ID, ObservationID: observation.ObservationID,
		Domain: runtimecontract.RuntimeResourceWorkspaceTree, OwnerModuleID: runtimecontract.RuntimeModuleFile,
		SubjectRef: "workspace_deliverable", ExpectedRevision: "tree-v1", ObservedRevision: "tree-v2", Reason: "workspace changed",
	}
	invalidated, err := controller.invalidateCandidateAttemptForPrerequisiteStale(ctx, "ws-v2", "run-v2", 0, stale)
	if err != nil {
		t.Fatal(err)
	}
	if invalidated.Decision.State != runtimecontract.ConvergenceStateNeedPrerequisite || invalidated.ActiveDispatch != nil ||
		len(invalidated.Facts.Prerequisites.Pending) != 1 || len(invalidated.Facts.Prerequisites.Satisfied) != 0 ||
		len(invalidated.Facts.Resources.OperationAdmissibilities) != 0 || len(invalidated.Facts.Resources.PrerequisiteObservations) != 0 ||
		invalidated.Facts.Recovery.PrerequisiteRefreshes != 1 {
		t.Fatalf("stale did not atomically return to prerequisite acquisition: %+v", invalidated)
	}
	if len(invalidated.CandidateAttempts) != 1 || invalidated.CandidateAttempts[0].State != runtimecontract.RuntimeCandidateAttemptStateInvalidated ||
		invalidated.CandidateAttempts[0].Failure != nil || invalidated.CandidateAttempts[0].Proposal != nil ||
		len(invalidated.Facts.Evidence.Accepted) != 0 || len(invalidated.Facts.Evidence.Rejected) != 0 || invalidated.Facts.Repair.RepairAttempts != 0 {
		t.Fatalf("stale consumed candidate, evidence, or repair authority: %+v", invalidated)
	}
	saves := repository.saves
	duplicate, err := controller.invalidateCandidateAttemptForPrerequisiteStale(ctx, "ws-v2", "run-v2", 0, stale)
	if err != nil || duplicate.StateRevision != invalidated.StateRevision || repository.saves != saves || duplicate.Facts.Recovery.PrerequisiteRefreshes != 1 {
		t.Fatalf("duplicate stale was not idempotent: aggregate=%+v saves=%d err=%v", duplicate, repository.saves, err)
	}
	if _, err := controller.commitPrerequisite(ctx, "ws-v2", "run-v2", PrerequisiteResult{
		PrerequisiteID: prerequisite.ID, OperationAdmissibility: &inventory, Observation: &observation,
	}); !errors.Is(err, common.ErrConflict) {
		t.Fatalf("stale prerequisite result commit = %v, want conflict", err)
	}
	newInventory := inventory
	newInventory.ObservedRevision = "tree-v2"
	newInventory.SnapshotID = runtimecontract.StableRuntimeOperationAdmissibilitySnapshotID(newInventory)
	newObservation := observation
	newObservation.ContentHash = newInventory.SnapshotID
	newObservation.Dependencies[0].Revision = "tree-v2"
	newObservation.ObservationID = runtimecontract.StableRuntimePrerequisiteObservationID(newObservation)
	reacquired, err := controller.commitPrerequisite(ctx, "ws-v2", "run-v2", PrerequisiteResult{
		PrerequisiteID: prerequisite.ID, OperationAdmissibility: &newInventory, Observation: &newObservation,
	})
	if err != nil {
		t.Fatal(err)
	}
	if reacquired.Decision.State != runtimecontract.ConvergenceStateNeedStateChange ||
		reacquired.Decision.AuthoritySnapshot.PrerequisiteFreshnessHash == initialFreshnessHash {
		t.Fatalf("fresh acquisition did not seal a new authority transaction: %+v", reacquired.Decision)
	}
	if _, err := controller.BeginCandidateAttemptForTest(ctx, "ws-v2", "run-v2", 0, "fresh-prefix"); err != nil {
		t.Fatalf("new authority did not reopen candidate attempt 0: %v", err)
	}
}

func TestPrerequisiteOwnerFactFreshnessCombinationMatrix(t *testing.T) {
	const prerequisiteID = "operation_admissibility:file"
	observation := func(id, revision string) *runtimecontract.RuntimePrerequisiteObservation {
		value := runtimecontract.RuntimePrerequisiteObservation{
			PrerequisiteID: prerequisiteID, Kind: runtimecontract.PrerequisiteKindOperationAdmissibility,
			OwnerModuleID: runtimecontract.RuntimeModuleFile, ContentHash: "catalog-" + revision,
			Dependencies: []runtimecontract.RuntimeFreshnessDependency{{
				Domain: runtimecontract.RuntimeResourceWorkspaceTree, OwnerModuleID: runtimecontract.RuntimeModuleFile,
				SubjectRef: "workspace_deliverable", Revision: revision,
			}},
		}
		value.ObservationID = id
		return &value
	}
	staleV1 := runtimecontract.RuntimePrerequisiteStale{
		PrerequisiteID: prerequisiteID, ObservationID: "observation-v1",
		Domain: runtimecontract.RuntimeResourceWorkspaceTree, OwnerModuleID: runtimecontract.RuntimeModuleFile,
		SubjectRef: "workspace_deliverable", ExpectedRevision: "tree-v1", ObservedRevision: "tree-v2", Reason: "owner advanced",
	}
	staleV2Rollback := runtimecontract.RuntimePrerequisiteStale{
		PrerequisiteID: prerequisiteID, ObservationID: "observation-v2",
		Domain: runtimecontract.RuntimeResourceWorkspaceTree, OwnerModuleID: runtimecontract.RuntimeModuleFile,
		SubjectRef: "workspace_deliverable", ExpectedRevision: "tree-v2", ObservedRevision: "tree-v1", Reason: "owner rolled back",
	}
	firstInvalidation := runtimecontract.RuntimePrerequisiteInvalidationRecord{
		Signature:       runtimecontract.StableRuntimePrerequisiteStaleSignature(staleV1),
		PrerequisiteIDs: []string{prerequisiteID}, ObservationIDs: []string{staleV1.ObservationID}, Stale: &staleV1,
	}
	rollbackInvalidation := runtimecontract.RuntimePrerequisiteInvalidationRecord{
		Signature:       runtimecontract.StableRuntimePrerequisiteStaleSignature(staleV2Rollback),
		PrerequisiteIDs: []string{prerequisiteID}, ObservationIDs: []string{staleV2Rollback.ObservationID}, Stale: &staleV2Rollback,
	}
	tests := []struct {
		name          string
		result        PrerequisiteResult
		invalidations []runtimecontract.RuntimePrerequisiteInvalidationRecord
		wantConflict  bool
	}{
		{
			name: "missing observation after stale", result: PrerequisiteResult{PrerequisiteID: prerequisiteID},
			invalidations: []runtimecontract.RuntimePrerequisiteInvalidationRecord{firstInvalidation}, wantConflict: true,
		},
		{
			name: "delayed stale v1 after v2", result: PrerequisiteResult{PrerequisiteID: prerequisiteID, Observation: observation("observation-v1", "tree-v1")},
			invalidations: []runtimecontract.RuntimePrerequisiteInvalidationRecord{firstInvalidation}, wantConflict: true,
		},
		{
			name: "fresh v2 after v1 stale", result: PrerequisiteResult{PrerequisiteID: prerequisiteID, Observation: observation("observation-v2", "tree-v2")},
			invalidations: []runtimecontract.RuntimePrerequisiteInvalidationRecord{firstInvalidation},
		},
		{
			name: "duplicate fresh v2 gate", result: PrerequisiteResult{PrerequisiteID: prerequisiteID, Observation: observation("observation-v2", "tree-v2")},
			invalidations: []runtimecontract.RuntimePrerequisiteInvalidationRecord{firstInvalidation},
		},
		{
			name: "out of order v2 after rollback", result: PrerequisiteResult{PrerequisiteID: prerequisiteID, Observation: observation("observation-v2", "tree-v2")},
			invalidations: []runtimecontract.RuntimePrerequisiteInvalidationRecord{firstInvalidation, rollbackInvalidation}, wantConflict: true,
		},
		{
			// An ABA rollback cannot reuse a previously invalidated revision as
			// current prerequisite authority. The owner must publish a distinct
			// opaque generation/revision even when resource content reappears.
			name: "rollback reappearance v1 is ABA", result: PrerequisiteResult{PrerequisiteID: prerequisiteID, Observation: observation("observation-v1-reappeared", "tree-v1")},
			invalidations: []runtimecontract.RuntimePrerequisiteInvalidationRecord{firstInvalidation, rollbackInvalidation}, wantConflict: true,
		},
		{
			name: "new generation v3 after rollback", result: PrerequisiteResult{PrerequisiteID: prerequisiteID, Observation: observation("observation-v3", "tree-v3")},
			invalidations: []runtimecontract.RuntimePrerequisiteInvalidationRecord{firstInvalidation, rollbackInvalidation},
		},
		{
			name: "unrelated prerequisite remains independent", result: PrerequisiteResult{PrerequisiteID: "operation_admissibility:git"},
			invalidations: []runtimecontract.RuntimePrerequisiteInvalidationRecord{firstInvalidation, rollbackInvalidation},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			err := validatePrerequisiteResultFreshness(test.result, test.invalidations, nil)
			if test.wantConflict && !errors.Is(err, common.ErrConflict) {
				t.Fatalf("freshness error = %v, want conflict", err)
			}
			if !test.wantConflict && err != nil {
				t.Fatalf("freshness error = %v, want success", err)
			}
		})
	}
}

func TestPrerequisiteStaleInvalidatesPendingCandidateRequestWithoutCandidateDebt(t *testing.T) {
	ctx := context.Background()
	aggregate := stateChangeAggregate(t)
	prerequisite, observation := addFreshFileAdmissibilityObservation(t, &aggregate)
	repository := &durableRuntimeStateRepository{aggregate: aggregate}
	controller, err := NewRuntimeController(repository)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := controller.BeginCandidateAttemptForTest(ctx, "ws-1", "run-1", 0, "stable-prefix"); err != nil {
		t.Fatal(err)
	}
	if admitted, err := controller.AdmitCandidateProposalForTest(ctx, "ws-1", "run-1", 0, runtimeTestBindCandidateToCurrentFocus(t, repository.aggregate, stateChangeCandidate())); err != nil || !admitted.Admission.Accepted() {
		t.Fatalf("admit proposal = %+v err=%v", admitted.Admission, err)
	}
	stale := runtimecontract.RuntimePrerequisiteStale{
		PrerequisiteID: prerequisite.ID, ObservationID: observation.ObservationID,
		Domain: runtimecontract.RuntimeResourceWorkspaceTree, OwnerModuleID: runtimecontract.RuntimeModuleFile,
		SubjectRef: "workspace_deliverable", ExpectedRevision: "tree-v1", ObservedRevision: "tree-v2", Reason: "workspace changed",
	}
	invalidated, err := controller.invalidateCandidateAttemptForPrerequisiteStale(ctx, "ws-1", "run-1", 0, stale)
	if err != nil {
		t.Fatal(err)
	}
	if invalidated.Decision.State != runtimecontract.ConvergenceStateNeedPrerequisite ||
		len(invalidated.CandidateAttempts) != 1 || invalidated.CandidateAttempts[0].State != runtimecontract.RuntimeCandidateAttemptStateInvalidated ||
		invalidated.CandidateAttempts[0].Proposal != nil || invalidated.CandidateAttempts[0].Failure != nil ||
		invalidated.Facts.Recovery.PrerequisiteRefreshes != 1 || len(invalidated.Facts.Evidence.Accepted) != 0 ||
		len(invalidated.Facts.Evidence.Rejected) != 0 || invalidated.Facts.Repair.RepairAttempts != 0 {
		t.Fatalf("pending candidate stale consumed candidate/repair/evidence authority: %+v", invalidated)
	}
}

// A File target snapshot is a separate owner observation from manifest and
// admissibility. Its read-only freshness loss must retire only that snapshot,
// preserve the other recovery ledgers, and make the same prerequisite ID
// pending for a new owner observation. The candidate attempt is invalidated
// audit lineage, not candidate/repair debt.
func TestTargetSnapshotReadOnlyStaleReacquiresOnlyFileSnapshot(t *testing.T) {
	ctx := context.Background()
	repository := &controllerRepository{}
	controller, err := NewRuntimeController(repository)
	if err != nil {
		t.Fatal(err)
	}

	facts := controllerFacts()
	facts.Focus.RequireTargetGrounding = true
	requirement := normalizeRuntimeRequirements([]runtimecontract.RuntimeRequirement{{
		Kind: runtimecontract.PrerequisiteKindTargetSnapshot, OwnerModuleID: runtimecontract.RuntimeModuleFile,
		SubjectRef: "target.txt", Reason: "grounded target requires owner snapshot",
	}})[0]
	prerequisite := runtimecontract.RuntimePrerequisite{
		ID: runtimePrerequisiteID(requirement), Kind: requirement.Kind, OwnerModuleID: requirement.OwnerModuleID,
		SubjectRef: requirement.SubjectRef, Reason: requirement.Reason,
	}
	snapshot := runtimecontract.TargetSnapshot{
		TargetRef: "target.txt", Content: "before\n", ContentHash: "target-v1",
		ContentState: runtimecontract.SnapshotContentStateComplete,
	}
	observation := runtimecontract.RuntimePrerequisiteObservation{
		PrerequisiteID: prerequisite.ID, Kind: prerequisite.Kind, OwnerModuleID: prerequisite.OwnerModuleID,
		ContentHash: snapshot.ContentHash,
		Dependencies: []runtimecontract.RuntimeFreshnessDependency{{
			Domain: runtimecontract.RuntimeResourceWorkspaceTarget, OwnerModuleID: runtimecontract.RuntimeModuleFile,
			SubjectRef: snapshot.TargetRef, Revision: snapshot.ContentHash,
		}},
	}
	observation.ObservationID = runtimecontract.StableRuntimePrerequisiteObservationID(observation)
	facts.Resources.TargetSnapshots = []runtimecontract.TargetSnapshot{snapshot}
	facts.Resources.PrerequisiteObservations = []runtimecontract.RuntimePrerequisiteObservation{observation}
	facts.Prerequisites.Satisfied = []runtimecontract.RuntimePrerequisite{prerequisite}

	initialized := runtimeTestInitializeAndSealSemanticContract(t, ctx, controller, facts, controllerDefinition(), nil)
	if initialized.Decision.State != runtimecontract.ConvergenceStateNeedStateChange || len(initialized.Facts.Prerequisites.Pending) != 0 {
		t.Fatalf("fresh target snapshot did not satisfy grounding prerequisite: %+v", initialized)
	}
	if _, err := controller.BeginCandidateAttemptForTest(ctx, "ws-v2", "run-v2", 0, "target-snapshot-stale-prefix"); err != nil {
		t.Fatal(err)
	}
	if admitted, err := controller.AdmitCandidateProposalForTest(ctx, "ws-v2", "run-v2", 0, runtimeTestBindCandidateToCurrentFocus(t, *repository.aggregate, controllerFileWriteCandidate())); err != nil || !admitted.Admission.Accepted() {
		t.Fatalf("admit proposal = %+v err=%v", admitted.Admission, err)
	}
	stale := runtimecontract.RuntimePrerequisiteStale{
		PrerequisiteID: prerequisite.ID, ObservationID: observation.ObservationID,
		Domain: runtimecontract.RuntimeResourceWorkspaceTarget, OwnerModuleID: runtimecontract.RuntimeModuleFile,
		SubjectRef: "target.txt", ExpectedRevision: "target-v1", ObservedRevision: "target-v2",
		Reason: "File owner observed a newer target revision",
	}
	invalidated, err := controller.invalidateCandidateAttemptForPrerequisiteStale(ctx, "ws-v2", "run-v2", 0, stale)
	if err != nil {
		t.Fatal(err)
	}
	if invalidated.Decision.State != runtimecontract.ConvergenceStateNeedPrerequisite ||
		len(invalidated.Facts.Resources.TargetSnapshots) != 0 ||
		runtimeTestPrerequisiteObservationPresent(invalidated.Facts.Resources.PrerequisiteObservations, observation.ObservationID) ||
		runtimeTestPrerequisitePresent(invalidated.Facts.Prerequisites.Satisfied, prerequisite.ID) ||
		!runtimeTestPrerequisitePresent(invalidated.Facts.Prerequisites.Pending, prerequisite.ID) ||
		invalidated.Facts.Recovery.PrerequisiteRefreshes != 1 ||
		invalidated.Facts.Repair.RepairAttempts != 0 || invalidated.Facts.Recovery.ProviderTransportAttempts != 0 || invalidated.ActiveDispatch != nil {
		t.Fatalf("target snapshot stale did not isolate prerequisite freshness: %+v", invalidated)
	}
	if len(invalidated.CandidateAttempts) != 1 || invalidated.CandidateAttempts[0].State != runtimecontract.RuntimeCandidateAttemptStateInvalidated ||
		invalidated.CandidateAttempts[0].Proposal != nil || invalidated.CandidateAttempts[0].Failure != nil {
		t.Fatalf("target snapshot stale did not retain only invalidated candidate lineage: %+v", invalidated.CandidateAttempts)
	}

	saves := repository.saves
	duplicate, err := controller.invalidateCandidateAttemptForPrerequisiteStale(ctx, "ws-v2", "run-v2", 0, stale)
	if err != nil || duplicate.StateRevision != invalidated.StateRevision || repository.saves != saves ||
		duplicate.Facts.Recovery != invalidated.Facts.Recovery {
		t.Fatalf("duplicate target snapshot stale was not a no-op: aggregate=%+v saves=%d err=%v", duplicate, repository.saves, err)
	}
	if _, err := controller.commitPrerequisite(ctx, "ws-v2", "run-v2", PrerequisiteResult{
		PrerequisiteID: prerequisite.ID, TargetSnapshot: &snapshot, Observation: &observation,
	}); !errors.Is(err, common.ErrConflict) {
		t.Fatalf("stale target snapshot was accepted for re-acquisition: %v", err)
	}

	freshSnapshot := snapshot
	freshSnapshot.Content = "after\n"
	freshSnapshot.ContentHash = "target-v2"
	freshObservation := observation
	freshObservation.ContentHash = freshSnapshot.ContentHash
	freshObservation.Dependencies[0].Revision = freshSnapshot.ContentHash
	freshObservation.ObservationID = runtimecontract.StableRuntimePrerequisiteObservationID(freshObservation)
	reacquired, err := controller.commitPrerequisite(ctx, "ws-v2", "run-v2", PrerequisiteResult{
		PrerequisiteID: prerequisite.ID, TargetSnapshot: &freshSnapshot, Observation: &freshObservation,
	})
	if err != nil {
		t.Fatal(err)
	}
	if reacquired.Decision.State != runtimecontract.ConvergenceStateNeedStateChange || len(reacquired.Facts.Resources.TargetSnapshots) != 1 ||
		reacquired.Facts.Resources.TargetSnapshots[0].ContentHash != "target-v2" ||
		!runtimeTestPrerequisiteObservationPresent(reacquired.Facts.Resources.PrerequisiteObservations, freshObservation.ObservationID) ||
		reacquired.Facts.Recovery.PrerequisiteRefreshes != 1 {
		t.Fatalf("fresh target snapshot did not replace stale owner fact: %+v", reacquired)
	}
}

func TestFeasibilityPrerequisiteInvalidatesAttemptWithoutRetryOrRepairDebt(t *testing.T) {
	ctx := context.Background()
	repository := &controllerRepository{}
	controller, err := NewRuntimeController(repository)
	if err != nil {
		t.Fatal(err)
	}
	facts := controllerFacts()
	facts.Capabilities.StateChangeKinds = []string{runtimecontract.StepKindFileEdit}
	inventory := runtimecontract.RuntimeOperationAdmissibility{
		PrerequisiteID: "test-semantic-file", OwnerModuleID: runtimecontract.RuntimeModuleFile,
		OperationKinds: []string{runtimecontract.StepKindFileEdit},
		TargetRefs:     []string{"target.txt"}, ObservedRevision: "tree-v1",
	}
	inventory.SnapshotID = runtimecontract.StableRuntimeOperationAdmissibilitySnapshotID(inventory)
	admissibility := runtimecontract.RuntimePrerequisite{
		ID: inventory.PrerequisiteID, Kind: runtimecontract.PrerequisiteKindOperationAdmissibility,
		OwnerModuleID: runtimecontract.RuntimeModuleFile, RequiredCapabilities: []string{runtimecontract.StepKindFileEdit},
	}
	observation := runtimecontract.RuntimePrerequisiteObservation{
		PrerequisiteID: admissibility.ID, Kind: admissibility.Kind, OwnerModuleID: admissibility.OwnerModuleID, ContentHash: inventory.SnapshotID,
		Dependencies: []runtimecontract.RuntimeFreshnessDependency{{Domain: runtimecontract.RuntimeResourceWorkspaceTree, OwnerModuleID: runtimecontract.RuntimeModuleFile, SubjectRef: "workspace_deliverable", Revision: "tree-v1"}},
	}
	observation.ObservationID = runtimecontract.StableRuntimePrerequisiteObservationID(observation)
	facts.Prerequisites.Satisfied = []runtimecontract.RuntimePrerequisite{admissibility}
	facts.Resources.OperationAdmissibilities = []runtimecontract.RuntimeOperationAdmissibility{inventory}
	facts.Resources.PrerequisiteObservations = []runtimecontract.RuntimePrerequisiteObservation{observation}
	initialized := runtimeTestInitializeAndSealSemanticContract(t, ctx, controller, facts, controllerDefinition(), nil)
	beforeRepairAttempts := initialized.Facts.Repair.RepairAttempts
	inventory, found := runtimeOperationAdmissibilityForKind(
		initialized.Facts.Resources.OperationAdmissibilities,
		runtimecontract.RuntimeModuleFile,
		runtimecontract.StepKindFileEdit,
	)
	if !found {
		t.Fatal("sealed semantic fixture has no file/edit admissibility")
	}
	if initialized.Decision.State != runtimecontract.ConvergenceStateNeedStateChange {
		t.Fatalf("initial decision = %+v", initialized.Decision)
	}
	targetRef, oldText, newText := "target.txt", "old", "new"
	candidate := runtimecontract.RuntimeCandidate{StateChange: &runtimecontract.StateChangeCandidate{Operations: []runtimecontract.StateChangingOperation{{Operation: runtimecontract.RuntimeOperation{
		ID: "replace-target", Kind: runtimecontract.StepKindFileEdit, CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-v2"}, TargetRefs: []string{targetRef},
		Parameters: []runtimecontract.OperationParameter{{Name: "oldText", String: &oldText}, {Name: "newText", String: &newText}},
	}}}}}
	if _, err := controller.BeginCandidateAttemptForTest(ctx, "ws-v2", "run-v2", 0, "stable-prefix"); err != nil {
		t.Fatal(err)
	}
	proposed, err := controller.recordCandidateProposal(ctx, "ws-v2", "run-v2", 0, candidate)
	if err != nil {
		t.Fatal(err)
	}
	operationID := runtimeTestCandidateOperationID(t, *proposed.CandidateAttempts[len(proposed.CandidateAttempts)-1].Proposal, 0)
	request := runtimecontract.RuntimeOperationPrerequisiteRequest{OperationID: operationID, Kind: runtimecontract.PrerequisiteKindTargetSnapshot, OwnerModuleID: runtimecontract.RuntimeModuleFile, SubjectRef: "target.txt", Reason: "content-bound file operation requires a current owner target snapshot"}
	failure := runtimecontract.FailureFact{Class: runtimecontract.FailureClassCandidateContractFailure, Code: "operation_replay_proof_unavailable", Signature: "file-preview-content-conflict", Message: "current target content cannot prove the proposed patch", TargetRefs: []string{"target.txt"}}
	feedback, err := runtimecontract.RuntimeFeedbackFromFailureFact(runtimecontract.RuntimeFeedbackScope{WorkspaceID: "ws-v2", RunID: "run-v2"}, runtimecontract.RuntimeFeedbackDomainFeasibility, runtimecontract.RuntimeFeedbackCategory(runtimecontract.RuntimeOwnerFeasibilityCategoryResourceAbsent), runtimecontract.RuntimeModuleFile, failure)
	if err != nil {
		t.Fatal(err)
	}
	ownerObservation, err := runtimecontract.RuntimeOwnerFeasibilityObservationFromOutcome(runtimecontract.RuntimeOwnerFeasibilityPrerequisiteRequired, &feedback, nil, &request)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := controller.recordCandidateFeasibilities(ctx, "ws-v2", "run-v2", 0, []runtimecontract.RuntimeCandidateFeasibilityRecord{{
		OperationID: operationID, AdmissibilitySnapshotID: inventory.SnapshotID,
		CandidateManifestHash: runtimeTestPendingCandidateManifestHash(t, controller, "ws-v2", "run-v2", 0), Observation: &ownerObservation,
	}}); err != nil {
		t.Fatal(err)
	}
	invalidated, err := controller.invalidateCandidateAttemptForFeasibilityPrerequisite(ctx, "ws-v2", "run-v2", 0, request)
	if err != nil {
		t.Fatal(err)
	}
	if invalidated.Decision.State != runtimecontract.ConvergenceStateNeedPrerequisite || len(invalidated.Facts.Prerequisites.Pending) != 1 || invalidated.Facts.Prerequisites.Pending[0].Kind != runtimecontract.PrerequisiteKindTargetSnapshot {
		t.Fatalf("feasibility prerequisite did not enter acquire state: %+v", invalidated)
	}
	if invalidated.CandidateAttempts[0].State != runtimecontract.RuntimeCandidateAttemptStateInvalidated || invalidated.CandidateAttempts[0].PrerequisiteRequest == nil || invalidated.Facts.Repair.RepairAttempts != beforeRepairAttempts || invalidated.Facts.Recovery.PrerequisiteRefreshes != 0 {
		t.Fatalf("feasibility prerequisite consumed retry, repair, or stale budget: %+v", invalidated)
	}
	beforeAuthority := initialized.Decision.AuthoritySnapshot.ID
	prerequisite := invalidated.Facts.Prerequisites.Pending[0]
	snapshot := runtimecontract.TargetSnapshot{TargetRef: "target.txt", Content: "package current", ContentHash: "target-v2", ContentState: runtimecontract.SnapshotContentStateComplete}
	snapshotObservation := runtimecontract.RuntimePrerequisiteObservation{
		PrerequisiteID: prerequisite.ID, Kind: prerequisite.Kind, OwnerModuleID: prerequisite.OwnerModuleID, ContentHash: snapshot.ContentHash,
		Dependencies: []runtimecontract.RuntimeFreshnessDependency{{Domain: runtimecontract.RuntimeResourceWorkspaceTarget, OwnerModuleID: runtimecontract.RuntimeModuleFile, SubjectRef: snapshot.TargetRef, Revision: snapshot.ContentHash}},
	}
	snapshotObservation.ObservationID = runtimecontract.StableRuntimePrerequisiteObservationID(snapshotObservation)
	resumed, err := controller.commitPrerequisite(ctx, "ws-v2", "run-v2", PrerequisiteResult{PrerequisiteID: prerequisite.ID, TargetSnapshot: &snapshot, Observation: &snapshotObservation})
	if err != nil {
		t.Fatal(err)
	}
	if resumed.Decision.State != runtimecontract.ConvergenceStateNeedStateChange || resumed.Decision.AuthoritySnapshot.ID == beforeAuthority || len(resumed.Facts.Resources.TargetSnapshots) != 1 || resumed.Facts.Repair.RepairAttempts != beforeRepairAttempts {
		t.Fatalf("snapshot commit did not seal new state-change authority while retaining repair cycle: %+v", resumed)
	}
	saves := repository.saves
	if duplicate, err := controller.invalidateCandidateAttemptForFeasibilityPrerequisite(ctx, "ws-v2", "run-v2", 0, request); err != nil || duplicate.StateRevision != resumed.StateRevision || repository.saves != saves {
		t.Fatalf("duplicate feasibility prerequisite was not idempotent: %v", err)
	}
}

// An ordinary owner infeasibility is neither a candidate correction nor a
// prerequisite refresh. It must leave an immutable invalidated-attempt
// lineage, re-reduce SM-2 with the factual failure, and make a fresh attempt
// 0 possible only under the resulting authority.
func TestOwnerInfeasibilityInvalidatesAttemptAndFormsNewAuthorityWithoutCorrection(t *testing.T) {
	ctx := context.Background()
	repository := &controllerRepository{}
	controller, err := NewRuntimeController(repository)
	if err != nil {
		t.Fatal(err)
	}
	facts := controllerFacts()
	facts.Capabilities.StateChangeKinds = []string{runtimecontract.StepKindFileWrite}
	inventory := runtimecontract.RuntimeOperationAdmissibility{
		PrerequisiteID: "operation_admissibility:file", OwnerModuleID: runtimecontract.RuntimeModuleFile,
		OperationKinds: []string{runtimecontract.StepKindFileWrite}, TargetRefs: []string{"target.txt"}, ObservedRevision: "tree-v1",
	}
	inventory.SnapshotID = runtimecontract.StableRuntimeOperationAdmissibilitySnapshotID(inventory)
	prerequisite := runtimecontract.RuntimePrerequisite{ID: inventory.PrerequisiteID, Kind: runtimecontract.PrerequisiteKindOperationAdmissibility, OwnerModuleID: runtimecontract.RuntimeModuleFile, RequiredCapabilities: []string{runtimecontract.StepKindFileWrite}}
	observation := runtimecontract.RuntimePrerequisiteObservation{
		PrerequisiteID: prerequisite.ID, Kind: prerequisite.Kind, OwnerModuleID: prerequisite.OwnerModuleID, ContentHash: inventory.SnapshotID,
		Dependencies: []runtimecontract.RuntimeFreshnessDependency{{Domain: runtimecontract.RuntimeResourceWorkspaceTree, OwnerModuleID: runtimecontract.RuntimeModuleFile, SubjectRef: "workspace_deliverable", Revision: "tree-v1"}},
	}
	observation.ObservationID = runtimecontract.StableRuntimePrerequisiteObservationID(observation)
	facts.Prerequisites.Satisfied = []runtimecontract.RuntimePrerequisite{prerequisite}
	facts.Resources.OperationAdmissibilities = []runtimecontract.RuntimeOperationAdmissibility{inventory}
	facts.Resources.PrerequisiteObservations = []runtimecontract.RuntimePrerequisiteObservation{observation}
	initialized, err := controller.initialize(ctx, facts, controllerDefinition(), nil)
	if err != nil {
		t.Fatal(err)
	}
	beforeAuthority := initialized.Decision.AuthoritySnapshot.ID
	candidate := runtimecontract.RuntimeCandidate{StateChange: &runtimecontract.StateChangeCandidate{Operations: []runtimecontract.StateChangingOperation{{Operation: runtimecontract.RuntimeOperation{
		ID: "write-target", Kind: runtimecontract.StepKindFileWrite, CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-v2"}, TargetRefs: []string{"target.txt"}, Parameters: runtimeFileWriteParameters("state"),
	}}}}}
	if _, err := controller.BeginCandidateAttemptForTest(ctx, facts.WorkspaceID, facts.RunID, 0, "owner-infeasible-prefix"); err != nil {
		t.Fatal(err)
	}
	proposed, err := controller.recordCandidateProposal(ctx, facts.WorkspaceID, facts.RunID, 0, candidate)
	if err != nil {
		t.Fatal(err)
	}
	operationID := runtimeTestCandidateOperationID(t, *proposed.CandidateAttempts[len(proposed.CandidateAttempts)-1].Proposal, 0)
	failure := runtimecontract.FailureFact{Class: runtimecontract.FailureClassCandidateContractFailure, Code: "operation_replay_proof_unavailable", Signature: "file/replay-proof-unavailable", Message: "patch preview did not prove a durable change", TargetRefs: []string{"target.txt"}}
	feedback, err := runtimecontract.RuntimeFeedbackFromFailureFact(runtimecontract.RuntimeFeedbackScope{
		WorkspaceID: facts.WorkspaceID, RunID: facts.RunID, AuthoritySnapshotID: beforeAuthority,
	}, runtimecontract.RuntimeFeedbackDomainFeasibility, runtimecontract.RuntimeFeedbackCategory(runtimecontract.RuntimeOwnerFeasibilityCategoryObservationUnknown), runtimecontract.RuntimeModuleFile, failure)
	if err != nil {
		t.Fatal(err)
	}
	feedback.OriginalDiagnostic.OperationID = operationID
	feedback.OriginalDiagnostic.TargetRefs = []string{"target.txt", "target.txt", "secondary.txt"}
	feedback.OriginalDiagnostic.ExpectedRevision = "workspace-v1"
	feedback.OriginalDiagnostic.ObservedRevision = "workspace-v2"
	feedback.OriginalDiagnostic.FieldViolations = []runtimecontract.RuntimeFieldViolation{
		{Path: "operations[0].targetRefs", Actual: "target.txt", Allowed: []string{"secondary.txt", "target.txt", "target.txt"}},
		{Path: "operations[0].parameters.mode", Actual: "replace", Required: []string{"create", "replace"}, Forbidden: []string{"delete", "delete"}},
	}
	feedback.OriginalDiagnostic.DetailsRef = "workorch://owner/file/feasibility-1"
	feedback.OriginalDiagnostic.DetailsHash = "sha256:diagnostic"
	feedback.OriginalDiagnostic.DetailsBytes = 257
	feedback.OriginalDiagnostic.ContentType = "application/json"
	feedback.OriginalDiagnostic.Truncated = true
	feedback.OriginalDiagnostic.Redacted = true
	expectedDiagnostic := feedback.OriginalDiagnostic.CloneOriginal()
	ownerObservation := runtimecontract.RuntimeOwnerFeasibilityObservation{
		Outcome: runtimecontract.RuntimeOwnerFeasibilityInfeasible, Feedback: &feedback,
		OwnerPolicy: runtimecontract.RuntimeOwnerPolicyIdentity{OwnerModuleID: runtimecontract.RuntimeModuleFile, PolicyRevision: "file-owner-feasibility", CatalogSnapshotID: inventory.SnapshotID},
	}
	if _, err := controller.recordCandidateFeasibilities(ctx, facts.WorkspaceID, facts.RunID, 0, []runtimecontract.RuntimeCandidateFeasibilityRecord{{
		OperationID: operationID, AdmissibilitySnapshotID: inventory.SnapshotID,
		CandidateManifestHash: runtimeTestPendingCandidateManifestHash(t, controller, facts.WorkspaceID, facts.RunID, 0), Observation: &ownerObservation,
	}}); err != nil {
		t.Fatal(err)
	}
	savesBeforeWrongEvent := repository.saves
	if _, err := controller.ApplyInternalEvent(ctx, RuntimeInternalEvent{
		Kind: RuntimeInternalEventSemanticBindingContradictionObserved, Scope: RuntimeInternalEventScope{WorkspaceID: facts.WorkspaceID, RunID: facts.RunID}, Authority: &RuntimeInternalAuthorityPayload{Attempt: 0, OwnerFeasibility: &ownerObservation},
	}); !errors.Is(err, common.ErrInvalidArgument) || repository.saves != savesBeforeWrongEvent {
		t.Fatalf("candidate-local owner fact crossed the SM-2 contradiction event: err=%v saves=%d", err, repository.saves)
	}
	ownerEvent, err := controller.ApplyInternalEvent(ctx, RuntimeInternalEvent{
		Kind: RuntimeInternalEventOwnerFeasibilityObserved, Scope: RuntimeInternalEventScope{WorkspaceID: facts.WorkspaceID, RunID: facts.RunID}, Authority: &RuntimeInternalAuthorityPayload{Attempt: 0, OwnerFeasibility: &ownerObservation},
	})
	if err != nil {
		t.Fatal(err)
	}
	invalidated := ownerEvent.Aggregate
	if invalidated.Facts.Failure == nil || !reflect.DeepEqual(invalidated.Facts.Failure.OriginalDiagnostic, expectedDiagnostic) {
		t.Fatal("owner invalidation lost its original diagnostic")
	}
	if invalidated.Decision.State != runtimecontract.ConvergenceStateNeedStateChange || invalidated.Decision.AuthoritySnapshot.ID == beforeAuthority ||
		len(invalidated.CandidateAttempts) != 1 || invalidated.CandidateAttempts[0].State != runtimecontract.RuntimeCandidateAttemptStateInvalidated ||
		invalidated.CandidateAttempts[0].OwnerFeasibility == nil || invalidated.CandidateAttempts[0].Failure != nil ||
		invalidated.Facts.Failure == nil || invalidated.Facts.Failure.Class != runtimecontract.FailureClassCandidateInfeasible || invalidated.Facts.Repair.RepairAttempts != 0 {
		t.Fatalf("owner infeasibility did not form a clean new authority: %+v", invalidated)
	}
	if _, err := controller.RejectCompletedCandidateDocumentForTest(ctx, facts.WorkspaceID, facts.RunID, 1, "owner-infeasible-prefix", runtimeCorrectableMissingOperationsFailure(runtimecontract.RuntimeCandidateFailureClassSchema)); err == nil {
		t.Fatal("owner infeasibility incorrectly opened correction attempt 1")
	}
	// Recreate the controller over the same persisted aggregate. No process-local
	// attempt map may be needed to distinguish the old invalidated contract from
	// this newly sealed authority.
	restarted, err := NewRuntimeController(repository)
	if err != nil {
		t.Fatal(err)
	}
	reloaded, err := restarted.Load(ctx, facts.WorkspaceID, facts.RunID)
	if err != nil {
		t.Fatal(err)
	}
	reloadedDiagnostic := reloaded.CandidateAttempts[0].OwnerFeasibility.Feedback.OriginalDiagnostic
	if !reflect.DeepEqual(reloadedDiagnostic, expectedDiagnostic) {
		t.Fatalf("owner diagnostic changed across persisted reload:\n got=%+v\nwant=%+v", reloadedDiagnostic, expectedDiagnostic)
	}
	requestSessionsBeforeFence := len(reloaded.CandidateRequestSessions)
	manifest, err := runtimecontract.BuildRuntimeCandidateContractManifest(
		reloaded.Decision,
		runtimecontract.RuntimeCandidateManifestOwnerFactsFromContext(
			runtimecontract.RuntimeCandidateContextForDecision(reloaded.Facts, reloaded.Decision, nil),
		),
	)
	if err != nil {
		t.Fatal(err)
	}
	expected := runtimeTestOperationsExpectedDocument(reloaded, manifest.Hash, 0)
	savesBeforeFence := repository.saves
	revisionBeforeFence := reloaded.StateRevision
	finding, err := restarted.ApplyInternalEvent(ctx, RuntimeInternalEvent{
		Kind:  RuntimeInternalEventCandidateRequestEnsured,
		Scope: RuntimeInternalEventScope{WorkspaceID: facts.WorkspaceID, RunID: facts.RunID},
		Transaction: &RuntimeInternalTransactionPayload{
			DocumentKind:     runtimecontract.RuntimeProviderDocumentOperations,
			StablePrefixHash: "owner-infeasible-new-authority",
			ManifestHash:     manifest.Hash,
			ExpectedDocument: &expected,
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if finding.PendingAuthorityFailure == nil || finding.PendingAuthorityFailure.Code != "equivalent_authority_no_progress" ||
		finding.Aggregate.Facts.WorkspaceID != "" || finding.CandidateSession.LogicalRequestID != "" ||
		repository.saves != savesBeforeFence || repository.aggregate.StateRevision != revisionBeforeFence ||
		len(repository.aggregate.CandidateRequestSessions) != requestSessionsBeforeFence {
		t.Fatalf("candidate request finding crossed the SM-3 mutation boundary: result=%+v saves=%d aggregate=%+v", finding, repository.saves, repository.aggregate)
	}
	terminalEvent, err := restarted.ApplyInternalEvent(ctx, RuntimeInternalEvent{
		Kind:      RuntimeInternalEventFailureObserved,
		Scope:     RuntimeInternalEventScope{WorkspaceID: facts.WorkspaceID, RunID: facts.RunID},
		Authority: &RuntimeInternalAuthorityPayload{FailureFact: finding.PendingAuthorityFailure},
	})
	if err != nil {
		t.Fatal(err)
	}
	fenced := terminalEvent.Aggregate
	if fenced.Facts.Failure == nil || !reflect.DeepEqual(fenced.Facts.Failure.OriginalDiagnostic, expectedDiagnostic) {
		t.Fatal("unchanged-authority guard replaced the root cause with generic no-progress")
	}
	if repository.saves != savesBeforeFence+1 || fenced.StateRevision != revisionBeforeFence+1 {
		t.Fatalf("authority failure transition did not use exactly one independent CAS: revision=%d saves=%d", fenced.StateRevision, repository.saves)
	}
	if fenced.Decision.State != runtimecontract.ConvergenceStateFailed || fenced.Decision.Terminal == nil || fenced.Decision.Terminal.Code != "equivalent_authority_no_progress" ||
		fenced.Facts.Failure == nil || fenced.Facts.Failure.Code != "equivalent_authority_no_progress" || len(fenced.CandidateAttempts) != 1 ||
		len(fenced.CandidateRequestSessions) != requestSessionsBeforeFence || fenced.ActiveDispatch != nil || len(fenced.OperationReceipts) != 0 ||
		len(fenced.Facts.Evidence.Accepted) != 0 || len(fenced.Facts.Evidence.Rejected) != 0 {
		t.Fatalf("equivalent authority fence did not stop before provider work: %+v", fenced)
	}
	restartSaves := repository.saves
	restartedAfterFence, err := NewRuntimeController(repository)
	if err != nil {
		t.Fatal(err)
	}
	reloadedAfterFence, err := restartedAfterFence.Load(ctx, facts.WorkspaceID, facts.RunID)
	if err != nil {
		t.Fatal(err)
	}
	if reloadedAfterFence.StateRevision != fenced.StateRevision || reloadedAfterFence.Decision.Terminal == nil ||
		reloadedAfterFence.Decision.Terminal.Code != "equivalent_authority_no_progress" || repository.saves != restartSaves ||
		len(reloadedAfterFence.CandidateRequestSessions) != requestSessionsBeforeFence {
		t.Fatalf("equivalent authority fence changed across restart: %+v saves=%d", reloadedAfterFence, repository.saves)
	}
	if !reflect.DeepEqual(reloadedAfterFence.Facts.Failure.OriginalDiagnostic, expectedDiagnostic) {
		t.Fatal("terminal root cause drifted across restart")
	}
	saves := repository.saves
	duplicateEvent, err := restarted.ApplyInternalEvent(ctx, RuntimeInternalEvent{
		Kind: RuntimeInternalEventOwnerFeasibilityObserved, Scope: RuntimeInternalEventScope{WorkspaceID: facts.WorkspaceID, RunID: facts.RunID}, Authority: &RuntimeInternalAuthorityPayload{Attempt: 0, OwnerFeasibility: &ownerObservation},
	})
	if err != nil || duplicateEvent.Aggregate.StateRevision != repository.aggregate.StateRevision || repository.saves != saves {
		t.Fatalf("duplicate owner observation rewrote aggregate: duplicate=%+v saves=%d err=%v", duplicateEvent.Aggregate, repository.saves, err)
	}
}

func TestOwnerBindingContradictionRetiresExactBindingWithoutEffectAndIsRestartIdempotent(t *testing.T) {
	ctx := context.Background()
	repository := &controllerRepository{}
	controller, err := NewRuntimeController(repository)
	if err != nil {
		t.Fatal(err)
	}
	facts := controllerFacts()
	facts.Capabilities.StateChangeKinds = []string{runtimecontract.StepKindFileWrite, runtimecontract.RuntimeBlockKindPatchApply}
	inventory := runtimecontract.RuntimeOperationAdmissibility{
		PrerequisiteID: "operation_admissibility:file", OwnerModuleID: runtimecontract.RuntimeModuleFile,
		OperationKinds: []string{runtimecontract.StepKindFileWrite, runtimecontract.RuntimeBlockKindPatchApply}, TargetRefs: []string{"target.txt"}, ObservedRevision: "tree-v1",
	}
	inventory.SnapshotID = runtimecontract.StableRuntimeOperationAdmissibilitySnapshotID(inventory)
	prerequisite := runtimecontract.RuntimePrerequisite{ID: inventory.PrerequisiteID, Kind: runtimecontract.PrerequisiteKindOperationAdmissibility, OwnerModuleID: runtimecontract.RuntimeModuleFile, RequiredCapabilities: inventory.OperationKinds}
	catalogObservation := runtimecontract.RuntimePrerequisiteObservation{
		PrerequisiteID: prerequisite.ID, Kind: prerequisite.Kind, OwnerModuleID: prerequisite.OwnerModuleID, ContentHash: inventory.SnapshotID,
		Dependencies: []runtimecontract.RuntimeFreshnessDependency{{Domain: runtimecontract.RuntimeResourceWorkspaceTree, OwnerModuleID: runtimecontract.RuntimeModuleFile, SubjectRef: "workspace_deliverable", Revision: "tree-v1"}},
	}
	catalogObservation.ObservationID = runtimecontract.StableRuntimePrerequisiteObservationID(catalogObservation)
	facts.Prerequisites.Satisfied = []runtimecontract.RuntimePrerequisite{prerequisite}
	facts.Resources.OperationAdmissibilities = []runtimecontract.RuntimeOperationAdmissibility{inventory}
	facts.Resources.PrerequisiteObservations = []runtimecontract.RuntimePrerequisiteObservation{catalogObservation}
	definition := controllerDefinition()
	definition.CapabilityContract = []string{runtimecontract.StepKindFileWrite, runtimecontract.RuntimeBlockKindPatchApply}
	_, err = controller.initialize(ctx, facts, definition, nil)
	if err != nil {
		t.Fatal(err)
	}
	begun, err := controller.BeginCandidateAttemptForTest(ctx, facts.WorkspaceID, facts.RunID, 0, "binding-contradiction-prefix")
	if err != nil {
		t.Fatal(err)
	}
	if len(begun.Facts.Coverage) != 1 || begun.Facts.Coverage[0].CurrentBindingRef == nil {
		t.Fatalf("semantic binding fixture was not sealed: %+v", begun.Facts.Coverage)
	}
	binding := begun.Facts.Coverage[0].CurrentBindingRef.Clone()
	candidate := runtimecontract.RuntimeCandidate{StateChange: &runtimecontract.StateChangeCandidate{Operations: []runtimecontract.StateChangingOperation{{Operation: runtimecontract.RuntimeOperation{
		ID: "write-target", Kind: runtimecontract.StepKindFileWrite, BindingRefs: []string{binding.BindingID}, TargetRefs: []string{"target.txt"}, Parameters: runtimeFileWriteParameters("state"),
	}}}}}
	proposed, err := controller.recordCandidateProposal(ctx, facts.WorkspaceID, facts.RunID, 0, candidate)
	if err != nil {
		t.Fatal(err)
	}
	operationID := runtimeTestCandidateOperationID(t, *proposed.CandidateAttempts[len(proposed.CandidateAttempts)-1].Proposal, 0)
	failure := runtimecontract.FailureFact{Class: runtimecontract.FailureClassCandidateContractFailure, Code: "operation_target_exists", Signature: "file/target-exists", Message: "file/write is create-only", TargetRefs: []string{"target.txt"}}
	feedback, err := runtimecontract.RuntimeFeedbackFromFailureFact(runtimecontract.RuntimeFeedbackScope{
		WorkspaceID: facts.WorkspaceID, RunID: facts.RunID, AuthoritySnapshotID: begun.Decision.AuthoritySnapshot.ID,
	}, runtimecontract.RuntimeFeedbackDomainFeasibility, runtimecontract.RuntimeFeedbackCategory(runtimecontract.RuntimeOwnerFeasibilityCategoryPolicyDisallowed), runtimecontract.RuntimeModuleFile, failure)
	if err != nil {
		t.Fatal(err)
	}
	feedback.OriginalDiagnostic.OperationID = operationID
	feedback.OriginalDiagnostic.ObservedRevision = "tree-v1"
	ownerObservation := runtimecontract.RuntimeOwnerFeasibilityObservation{
		Outcome: runtimecontract.RuntimeOwnerFeasibilityInfeasible, Feedback: &feedback,
		OwnerPolicy:      runtimecontract.RuntimeOwnerPolicyIdentity{OwnerModuleID: runtimecontract.RuntimeModuleFile, PolicyRevision: "file-owner-feasibility", CatalogSnapshotID: inventory.SnapshotID},
		ConstraintImpact: runtimecontract.RuntimeOwnerFeasibilityConstraintImpactSealedTargetAuthorizationContradicted,
	}
	feasibilityRecord := runtimecontract.RuntimeCandidateFeasibilityRecord{
		OperationID: operationID, AdmissibilitySnapshotID: inventory.SnapshotID,
		CandidateManifestHash: runtimeTestPendingCandidateManifestHash(t, controller, facts.WorkspaceID, facts.RunID, 0), Observation: &ownerObservation,
	}
	preContradiction := proposed
	contractID := runtimecontract.StableAuthorityContractID(facts.WorkspaceID, facts.RunID, preContradiction.Decision.AuthorityTransaction())
	_, pendingRecord, found := pendingCandidateAttempt(preContradiction.CandidateAttempts, facts.WorkspaceID, facts.RunID, contractID, 0)
	if !found || len(pendingRecord.Feasibilities) != 0 {
		t.Fatalf("binding contradiction fixture has no exact persisted feasibility: %+v", pendingRecord)
	}
	pendingRecord.Feasibilities = []runtimecontract.RuntimeCandidateFeasibilityRecord{feasibilityRecord}
	// run-003 kept the cwi-027 binding's semantic manifest in immutable history
	// while the active ledger had advanced to a different CWI generation. Exact
	// correlation must use the binding's persisted generation, not the unrelated
	// latest global manifest.
	historicalAggregate := preContradiction
	oldLedger := preContradiction.SemanticPlanning.Clone()
	oldLedger.History = nil
	historicalAggregate.SemanticPlanning.History = []runtimecontract.RuntimeSemanticPlanningGeneration{{Snapshot: oldLedger}}
	currentManifest := *historicalAggregate.SemanticPlanning.Manifest
	currentManifest.Hash = "runtime-semantic-manifest-unrelated-current"
	historicalAggregate.SemanticPlanning.Manifest = &currentManifest
	identity, historicalCoverageID, historicalBinding, identityErr := runtimeBindingContradictionIdentity(
		historicalAggregate, pendingRecord, feasibilityRecord, ownerObservation,
	)
	if identityErr != nil || historicalCoverageID != facts.Coverage[0].ID || !runtimecontract.SameRuntimeCWIBindingRef(historicalBinding, binding) ||
		identity.AuthorityInputID != pendingRecord.Transaction.AuthorityInputID {
		t.Fatalf("historical semantic generation did not correlate exact contradiction: identity=%+v coverage=%q binding=%+v err=%v transaction=%+v currentBinding=%+v reconciliation=%+v currentManifest=%+v historyManifest=%+v feasibility=%+v",
			identity, historicalCoverageID, historicalBinding, identityErr, pendingRecord.Transaction, binding, historicalAggregate.Facts.ReconciliationContract,
			historicalAggregate.SemanticPlanning.Manifest, historicalAggregate.SemanticPlanning.History[0].Snapshot.Manifest, feasibilityRecord)
	}
	unknownGeneration := historicalAggregate
	unknownGeneration.Facts.Coverage = append([]runtimecontract.RuntimeCoverageItemFact(nil), historicalAggregate.Facts.Coverage...)
	for index := range unknownGeneration.Facts.Coverage {
		if unknownGeneration.Facts.Coverage[index].CurrentBindingRef == nil {
			continue
		}
		unknownRef := unknownGeneration.Facts.Coverage[index].CurrentBindingRef.Clone()
		unknownRef.SemanticManifestHash = "runtime-semantic-manifest-unknown"
		unknownGeneration.Facts.Coverage[index].CurrentBindingRef = &unknownRef
	}
	if _, _, _, err := runtimeBindingContradictionIdentity(unknownGeneration, pendingRecord, feasibilityRecord, ownerObservation); err == nil {
		t.Fatal("binding contradiction accepted an unknown semantic generation")
	}
	committed, err := controller.ApplyInternalEvent(ctx, RuntimeInternalEvent{
		Kind: RuntimeInternalEventCandidateFeasibilityObserved, Scope: RuntimeInternalEventScope{WorkspaceID: facts.WorkspaceID, RunID: facts.RunID}, Transaction: &RuntimeInternalTransactionPayload{Attempt: 0, CandidateFeasibilities: []runtimecontract.RuntimeCandidateFeasibilityRecord{feasibilityRecord}},
	})
	if err != nil {
		t.Fatal(err)
	}
	retired := committed.Aggregate
	item := retired.Facts.Coverage[0]
	if len(retired.CandidateAttempts) != 1 || retired.CandidateAttempts[0].State != runtimecontract.RuntimeCandidateAttemptStateInvalidated ||
		retired.CandidateAttempts[0].BindingContradiction == nil || item.State != runtimecontract.RuntimeCoverageItemStateOpen ||
		item.CWIConvergenceState != runtimecontract.RuntimeCWIConvergenceStatePlanning || item.CurrentBindingRef != nil || len(item.BindingRetirementLineage) != 1 ||
		!runtimecontract.SameRuntimeCWIBindingRef(item.BindingRetirementLineage[0].RetiredBindingRef, binding) ||
		retired.SemanticPlanning.Phase != runtimecontract.RuntimeSemanticPlanningRequired || len(retired.SemanticPlanning.History) != 1 ||
		retired.SemanticPlanning.History[0].Reason != runtimecontract.RuntimeSemanticPlanningRetirementBindingContradiction ||
		retired.ActiveDispatch != nil || len(retired.OperationReceipts) != 0 || len(retired.Facts.Evidence.Accepted) != 0 || len(retired.Facts.Evidence.Rejected) != 0 ||
		len(retired.GovernanceRequests) != 0 || retired.Facts.RepairDirective != nil {
		t.Fatalf("binding contradiction did not perform one no-effect retirement: %+v", retired)
	}

	// The retired generation remains immutable audit history. A subsequently
	// acquired File-owner catalog is compiled into a fresh manifest, and that
	// manifest must reject the exact existing target for create-only file/write
	// while retaining the revision-bound patch/apply replacement surface.
	replacementInventory := inventory
	replacementInventory.SelectorRefs = []string{"file/workspace-relative-create"}
	replacementInventory.ConstraintRefs = []string{"workspace-relative-path"}
	replacementInventory.OperationVariants = []runtimecontract.RuntimeOperationAdmissibilityVariant{
		{
			Kind: runtimecontract.StepKindFileWrite,
			AllowedTargetPolicies: []runtimecontract.RuntimeOperationTargetPolicy{
				runtimecontract.RuntimeOperationTargetPolicyProspectiveOwnerTarget,
			},
			SelectorRefs: []string{"file/workspace-relative-create"}, ConstraintRefs: []string{"workspace-relative-path"},
		},
		{
			Kind: runtimecontract.RuntimeBlockKindPatchApply, VariantID: "text_replace",
			AllowedTargetPolicies: []runtimecontract.RuntimeOperationTargetPolicy{
				runtimecontract.RuntimeOperationTargetPolicyExactTarget,
				runtimecontract.RuntimeOperationTargetPolicyExistingOwnerScope,
			},
		},
	}
	replacementInventory.SnapshotID = runtimecontract.StableRuntimeOperationAdmissibilitySnapshotID(replacementInventory)
	eligible := runtimecontract.RuntimeCWIsEligibleForPlanning(retired.Facts)
	freshManifest, err := runtimecontract.CompileRuntimeSemanticPlanManifestForCoverage(
		retired.Facts.WorkspaceID,
		retired.Facts.RunID,
		retired.Definition,
		retired.Facts.DefinitionSeed,
		retired.Facts.DefinitionFocuses,
		retired.Facts.Activation.ExecutionContract,
		[]runtimecontract.RuntimeOperationAdmissibility{replacementInventory},
		eligible,
	)
	if err != nil {
		t.Fatal(err)
	}
	oldManifest := retired.SemanticPlanning.History[0].Snapshot.Manifest
	if oldManifest == nil || freshManifest.Hash == oldManifest.Hash || len(eligible) != 1 || eligible[0] != item.ID {
		t.Fatalf("binding retirement did not produce a distinct eligible semantic generation: old=%+v fresh=%+v eligible=%v", oldManifest, freshManifest, eligible)
	}
	proposal := runtimecontract.RuntimeSemanticProofProposal{
		CoverageWorkItemID: item.ID, OwnerModuleID: runtimecontract.RuntimeModuleFile, OperationKind: runtimecontract.StepKindFileWrite,
		Target: runtimecontract.RuntimeOperationTargetAuthorization{
			Policy: runtimecontract.RuntimeOperationTargetPolicyExactTarget, ExactTargetRefs: []string{"target.txt"},
		},
		RequiredEvidenceKinds: []string{runtimecontract.EvidenceKindStateChange}, RequiredEffectScopes: []runtimecontract.RuntimeEffectScope{runtimecontract.RuntimeEffectWorkspaceDurable},
		DeclarationRef: runtimeTestSemanticDeclarationRef(freshManifest, item.ID),
	}
	document := runtimecontract.RuntimeSemanticPlanDocument{
		SchemaVersion: runtimecontract.RuntimeSemanticPlanDocumentSchemaCurrent, ManifestHash: freshManifest.Hash, DefinitionSeedHash: freshManifest.DefinitionSeedHash,
		PlanStep: runtimecontract.RuntimeSemanticPlanStepProofBatch, BatchID: "batch-reopened-existing-target", BatchCoverageWorkItemIDs: []common.CoverageWorkItemID{item.ID},
		Proposals: []runtimecontract.RuntimeSemanticProofProposal{proposal},
	}
	var violation *runtimecontract.RuntimeSemanticProposalViolationError
	if err := document.ValidateAgainstManifest(freshManifest); !errors.As(err, &violation) || violation.Violation().Path != "$.proposals[0].operationKind" ||
		len(violation.Violation().Allowed) != 1 || violation.Violation().Allowed[0] != runtimecontract.RuntimeBlockKindPatchApply {
		t.Fatalf("fresh manifest retained create-only existing-target authority: violation=%+v err=%v", violation, err)
	}
	document.Proposals[0].OperationKind = runtimecontract.RuntimeBlockKindPatchApply
	document.Proposals[0].OperationVariantID = "text_replace"
	if err := document.ValidateAgainstManifest(freshManifest); err != nil {
		t.Fatalf("fresh manifest rejected revision-bound replacement: %v", err)
	}
	saves := repository.saves
	duplicate, err := controller.ApplyInternalEvent(ctx, RuntimeInternalEvent{
		Kind: RuntimeInternalEventCandidateFeasibilityObserved, Scope: RuntimeInternalEventScope{WorkspaceID: facts.WorkspaceID, RunID: facts.RunID}, Transaction: &RuntimeInternalTransactionPayload{Attempt: 0, CandidateFeasibilities: []runtimecontract.RuntimeCandidateFeasibilityRecord{feasibilityRecord}},
	})
	if err != nil || duplicate.Aggregate.StateRevision != retired.StateRevision || repository.saves != saves {
		t.Fatalf("duplicate binding contradiction was not a no-op: %+v err=%v saves=%d", duplicate.Aggregate, err, repository.saves)
	}
	staleObservation := ownerObservation.Clone()
	staleObservation.Feedback.OriginalDiagnostic.Signature = "file/stale-target-exists"
	stale, err := controller.ApplyInternalEvent(ctx, RuntimeInternalEvent{
		Kind: RuntimeInternalEventSemanticBindingContradictionObserved, Scope: RuntimeInternalEventScope{WorkspaceID: facts.WorkspaceID, RunID: facts.RunID}, Authority: &RuntimeInternalAuthorityPayload{Attempt: 0, OwnerFeasibility: &staleObservation},
	})
	if err != nil || stale.Aggregate.StateRevision != retired.StateRevision || repository.saves != saves {
		t.Fatalf("stale binding contradiction was not a no-op: %+v err=%v saves=%d", stale.Aggregate, err, repository.saves)
	}
	restarted, err := NewRuntimeController(repository)
	if err != nil {
		t.Fatal(err)
	}
	reloaded, err := restarted.Load(ctx, facts.WorkspaceID, facts.RunID)
	if err != nil || reloaded.StateRevision != retired.StateRevision || len(reloaded.Facts.Coverage[0].BindingRetirementLineage) != 1 || repository.saves != saves {
		t.Fatalf("binding retirement changed across restart: %+v err=%v saves=%d", reloaded, err, repository.saves)
	}
}

// An undeclared owner code is a capability contract defect, not a factual
// infeasibility that may trigger a fresh authority or another provider call.
// The original code/message remains in the persisted owner feedback while the
// SM-2/SM-3 owner-local handoff terminates it with zero dispatch/effect work.
func TestOwnerContractDefectFailsFastWithoutCorrectionOrEffect(t *testing.T) {
	ctx := context.Background()
	repository := &controllerRepository{}
	controller, err := NewRuntimeController(repository)
	if err != nil {
		t.Fatal(err)
	}
	facts := controllerFacts()
	inventory := facts.Resources.OperationAdmissibilities[0].Normalized()
	admissibility := runtimecontract.RuntimePrerequisite{
		ID: inventory.PrerequisiteID, Kind: runtimecontract.PrerequisiteKindOperationAdmissibility,
		OwnerModuleID: inventory.OwnerModuleID, RequiredCapabilities: []string{runtimecontract.StepKindFileWrite},
	}
	observation := runtimecontract.RuntimePrerequisiteObservation{
		PrerequisiteID: admissibility.ID, Kind: admissibility.Kind, OwnerModuleID: admissibility.OwnerModuleID,
		ContentHash: inventory.SnapshotID,
		Dependencies: []runtimecontract.RuntimeFreshnessDependency{{
			Domain: runtimecontract.RuntimeResourceWorkspaceTree, OwnerModuleID: runtimecontract.RuntimeModuleFile,
			SubjectRef: "workspace_deliverable", Revision: inventory.ObservedRevision,
		}},
	}
	observation.ObservationID = runtimecontract.StableRuntimePrerequisiteObservationID(observation)
	facts.Prerequisites.Satisfied = []runtimecontract.RuntimePrerequisite{admissibility}
	facts.Resources.PrerequisiteObservations = []runtimecontract.RuntimePrerequisiteObservation{observation}
	initialized, err := controller.initialize(ctx, facts, controllerDefinition(), nil)
	if err != nil {
		t.Fatal(err)
	}
	candidate := runtimecontract.RuntimeCandidate{StateChange: &runtimecontract.StateChangeCandidate{Operations: []runtimecontract.StateChangingOperation{{Operation: runtimecontract.RuntimeOperation{
		ID: "write-target", Kind: runtimecontract.StepKindFileWrite, CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-v2"}, TargetRefs: []string{"target.txt"}, Parameters: runtimeFileWriteParameters("state"),
	}}}}}
	if _, err := controller.BeginCandidateAttemptForTest(ctx, initialized.Facts.WorkspaceID, initialized.Facts.RunID, 0, "owner-contract-defect-prefix"); err != nil {
		t.Fatal(err)
	}
	proposed, err := controller.recordCandidateProposal(ctx, initialized.Facts.WorkspaceID, initialized.Facts.RunID, 0, candidate)
	if err != nil {
		t.Fatal(err)
	}
	currentInventory, found := runtimeOperationAdmissibilityForKind(
		proposed.Facts.Resources.OperationAdmissibilities,
		runtimecontract.RuntimeModuleFile,
		runtimecontract.StepKindFileWrite,
	)
	if !found {
		t.Fatal("owner contract-defect fixture has no current File admissibility")
	}
	operationID := runtimeTestCandidateOperationID(t, *proposed.CandidateAttempts[len(proposed.CandidateAttempts)-1].Proposal, 0)
	original := runtimecontract.FailureFact{
		Class: runtimecontract.FailureClassCandidateContractFailure, Code: "file_new_unmapped_code",
		Signature: "file/owner-contract-defect", Message: "file owner emitted an unregistered feasibility code", TargetRefs: []string{"target.txt"},
	}
	feedback, err := runtimecontract.RuntimeFeedbackFromFailureFact(runtimecontract.RuntimeFeedbackScope{
		WorkspaceID: initialized.Facts.WorkspaceID, RunID: initialized.Facts.RunID, AuthoritySnapshotID: initialized.Decision.AuthoritySnapshot.ID,
	}, runtimecontract.RuntimeFeedbackDomainFeasibility, runtimecontract.RuntimeFeedbackCategory(runtimecontract.RuntimeOwnerFeasibilityCategoryOwnerContractDefect), runtimecontract.RuntimeModuleFile, original)
	if err != nil {
		t.Fatal(err)
	}
	feedback.OriginalDiagnostic.OperationID = operationID
	ownerObservation, err := runtimecontract.RuntimeOwnerFeasibilityObservationFromOutcome(runtimecontract.RuntimeOwnerFeasibilityContractDefect, &feedback, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := controller.recordCandidateFeasibilities(ctx, initialized.Facts.WorkspaceID, initialized.Facts.RunID, 0, []runtimecontract.RuntimeCandidateFeasibilityRecord{{
		OperationID: operationID, AdmissibilitySnapshotID: currentInventory.SnapshotID, AcquisitionBinding: currentInventory.AcquisitionBinding,
		CandidateManifestHash: runtimeTestPendingCandidateManifestHash(t, controller, initialized.Facts.WorkspaceID, initialized.Facts.RunID, 0), Observation: &ownerObservation,
	}}); err != nil {
		t.Fatal(err)
	}
	committed, err := controller.ApplyInternalEvent(ctx, RuntimeInternalEvent{
		Kind: RuntimeInternalEventOwnerFeasibilityObserved, Scope: RuntimeInternalEventScope{WorkspaceID: initialized.Facts.WorkspaceID, RunID: initialized.Facts.RunID}, Authority: &RuntimeInternalAuthorityPayload{Attempt: 0, OwnerFeasibility: &ownerObservation},
	})
	if err != nil {
		t.Fatal(err)
	}
	aggregate := committed.Aggregate
	if aggregate.Decision.State != runtimecontract.ConvergenceStateFailed || aggregate.ActiveDispatch != nil ||
		len(aggregate.CandidateAttempts) != 1 || aggregate.CandidateAttempts[0].State != runtimecontract.RuntimeCandidateAttemptStateInvalidated ||
		aggregate.CandidateAttempts[0].OwnerFeasibility == nil || aggregate.CandidateAttempts[0].OwnerFeasibility.Outcome != runtimecontract.RuntimeOwnerFeasibilityContractDefect ||
		aggregate.CandidateAttempts[0].OwnerFeasibility.Feedback == nil || aggregate.CandidateAttempts[0].OwnerFeasibility.Feedback.OriginalDiagnostic == nil ||
		aggregate.CandidateAttempts[0].OwnerFeasibility.Feedback.OriginalDiagnostic.OriginalCode != original.Code ||
		aggregate.CandidateAttempts[0].OwnerFeasibility.Feedback.OriginalDiagnostic.OriginalMessage != original.Message ||
		aggregate.Facts.Failure == nil || aggregate.Facts.Failure.Class != runtimecontract.FailureClassRuntimeContractMisalignment || aggregate.Facts.Failure.Code != "runtime_owner_contract_defect" ||
		len(aggregate.OperationReceipts) != 0 || len(aggregate.Facts.Evidence.Accepted) != 0 || len(aggregate.Facts.Evidence.Rejected) != 0 {
		t.Fatalf("owner contract defect did not fail fast with retained original diagnostic: %+v", aggregate)
	}
	if _, err := controller.BeginCandidateAttemptForTest(ctx, initialized.Facts.WorkspaceID, initialized.Facts.RunID, 1, "owner-contract-defect-prefix"); err == nil {
		t.Fatal("owner contract defect opened a correction attempt")
	}
	saves := repository.saves
	duplicate, err := controller.ApplyInternalEvent(ctx, RuntimeInternalEvent{
		Kind: RuntimeInternalEventOwnerFeasibilityObserved, Scope: RuntimeInternalEventScope{WorkspaceID: initialized.Facts.WorkspaceID, RunID: initialized.Facts.RunID}, Authority: &RuntimeInternalAuthorityPayload{Attempt: 0, OwnerFeasibility: &ownerObservation},
	})
	if err != nil || duplicate.Aggregate.StateRevision != aggregate.StateRevision || repository.saves != saves {
		t.Fatalf("duplicate owner contract defect rewrote aggregate: aggregate=%+v saves=%d err=%v", duplicate.Aggregate, repository.saves, err)
	}
}

func TestMCPOwnerCatalogStaleRestartDoesNotReuseFailureTarget(t *testing.T) {
	ctx := context.Background()
	repository := &controllerRepository{}
	controller, err := NewRuntimeController(repository)
	if err != nil {
		t.Fatal(err)
	}
	facts := controllerFacts()
	facts.RecoveryPolicy.MaxPrerequisiteRefreshes = 2
	inventory := runtimecontract.RuntimeOperationAdmissibility{
		PrerequisiteID: "operation_admissibility:mcp", OwnerModuleID: runtimecontract.RuntimeModuleMCP,
		OperationKinds: []string{runtimecontract.StepKindMCPToolCall}, SelectorRefs: []string{"server-a"}, ObservedRevision: "mcp-catalog-v1",
	}
	inventory.SnapshotID = runtimecontract.StableRuntimeOperationAdmissibilitySnapshotID(inventory)
	prerequisite := runtimecontract.RuntimePrerequisite{ID: inventory.PrerequisiteID, Kind: runtimecontract.PrerequisiteKindOperationAdmissibility, OwnerModuleID: runtimecontract.RuntimeModuleMCP, RequiredCapabilities: []string{runtimecontract.StepKindMCPToolCall}}
	observation := runtimecontract.RuntimePrerequisiteObservation{
		PrerequisiteID: prerequisite.ID, Kind: prerequisite.Kind, OwnerModuleID: prerequisite.OwnerModuleID, ContentHash: inventory.SnapshotID,
		Dependencies: []runtimecontract.RuntimeFreshnessDependency{{Domain: runtimecontract.RuntimeResourceOwnerCatalog, OwnerModuleID: runtimecontract.RuntimeModuleMCP, SubjectRef: "mcp_server_catalog", Revision: "mcp-catalog-v1"}},
	}
	observation.ObservationID = runtimecontract.StableRuntimePrerequisiteObservationID(observation)
	targetObservation := &runtimecontract.RuntimeFailureTargetObservation{OwnerModuleID: runtimecontract.RuntimeModuleMCP, SubjectRef: "server-a", TargetRole: "implementation", ObservedRevision: "mcp-catalog-v1", TargetRefs: []string{"implementation.go"}}
	facts.Failure = &runtimecontract.FailureFact{Class: runtimecontract.FailureClassBuildFailure, Signature: "mcp-failure", Message: "observed failure", TargetRefs: []string{"implementation.go"}, TargetObservation: targetObservation}
	facts.Resources.FailureTarget = &runtimecontract.FailureTarget{Signature: "mcp-failure", TargetRefs: []string{"implementation.go"}, TargetObservation: targetObservation}
	facts.Resources.OperationAdmissibilities = []runtimecontract.RuntimeOperationAdmissibility{inventory}
	facts.Resources.PrerequisiteObservations = []runtimecontract.RuntimePrerequisiteObservation{observation}
	facts.Prerequisites.Satisfied = []runtimecontract.RuntimePrerequisite{prerequisite}
	// This is deliberately the forbidden direct-injection fixture. Without an
	// exact rejected receipt/evidence transaction, top-only MCP authority fails
	// at the initial aggregate boundary and is never persisted for later cleanup.
	if _, err := controller.initialize(ctx, facts, controllerDefinition(), nil); err == nil ||
		!strings.Contains(err.Error(), "receipt-evidence target observation copies must both be present and identical") {
		t.Fatalf("direct-injected MCP failure target initialization error = %v", err)
	}
}

func TestActiveDispatchPrerequisiteStaleInvalidatesWithoutRejectedEvidence(t *testing.T) {
	ctx := context.Background()
	aggregate := stateChangeAggregate(t)
	prerequisite, observation := addFreshFileAdmissibilityObservation(t, &aggregate)
	repository := &durableRuntimeStateRepository{aggregate: aggregate}
	sealed := sealCandidateForTest(t, repository, stateChangeCandidate())
	execution := &repository.aggregate.ActiveDispatch.OperationExecutions[0]
	execution.Fence = 1
	execution.State = runtimecontract.OperationExecutionOwnerCommitted
	execution.ClaimedAt = runtimecontract.RuntimeOperationClaimMarkerInitial
	stale := runtimecontract.RuntimePrerequisiteStale{
		PrerequisiteID: prerequisite.ID, ObservationID: observation.ObservationID,
		Domain: runtimecontract.RuntimeResourceWorkspaceTree, OwnerModuleID: runtimecontract.RuntimeModuleFile,
		SubjectRef: "workspace_deliverable", ExpectedRevision: "tree-v1", ObservedRevision: "tree-v2", Reason: "workspace changed",
	}
	receipt := runtimecontract.RuntimeOperationReceipt{
		ExecutionKey: execution.ExecutionKey, Fence: execution.Fence, OperationID: execution.OperationID,
		Outcome: runtimecontract.RuntimeOperationOutcomeRejected, ObservedEffectScope: runtimecontract.RuntimeEffectNone,
		PrerequisiteStale: &stale,
	}
	receipt.Feedback = runtimeOperationFeedbackForTest(t, repository.aggregate, execution.OperationID, runtimecontract.FailureFact{
		Class: runtimecontract.FailureClassExecutionFailure, Code: "prerequisite_stale", Signature: "stale-file-tree", Message: "workspace changed",
	})
	receipt = receipt.Normalized()
	execution.OwnerReceiptRef = "runtime-receipt/" + execution.ExecutionKey
	execution.OwnerReceiptHash = runtimecontract.StableRuntimeOperationReceiptHash(receipt)
	repository.aggregate.OperationReceipts = append(repository.aggregate.OperationReceipts, receipt)
	controller, err := NewRuntimeController(repository)
	if err != nil {
		t.Fatal(err)
	}
	invalidated, err := controller.invalidateActiveDispatchForPrerequisiteStale(ctx, "ws-1", "run-1", sealed.ActiveDispatch.ID, receipt)
	if err != nil {
		t.Fatal(err)
	}
	if invalidated.ActiveDispatch != nil || len(invalidated.CompletedDispatches) != 1 ||
		invalidated.CompletedDispatches[0].State != DispatchStateInvalidated ||
		invalidated.Decision.State != runtimecontract.ConvergenceStateNeedPrerequisite ||
		len(invalidated.Facts.Evidence.Accepted) != 0 || len(invalidated.Facts.Evidence.Rejected) != 0 ||
		invalidated.Facts.Repair.RepairAttempts != 0 || invalidated.Facts.Recovery.PrerequisiteRefreshes != 1 {
		t.Fatalf("generic stale did not return to acquisition cleanly: %+v", invalidated)
	}
	if len(invalidated.Facts.Prerequisites.Pending) != 1 || len(invalidated.Facts.Resources.OperationAdmissibilities) != 0 {
		t.Fatalf("stale did not clear fresh prerequisite facts: %+v", invalidated.Facts)
	}
	stateRevision := invalidated.StateRevision
	duplicate, err := controller.invalidateActiveDispatchForPrerequisiteStale(ctx, "ws-1", "run-1", sealed.ActiveDispatch.ID, receipt)
	if err != nil || duplicate.StateRevision != stateRevision || duplicate.Facts.Recovery.PrerequisiteRefreshes != 1 {
		t.Fatalf("duplicate active stale changed authority: aggregate=%+v err=%v", duplicate, err)
	}
}

func TestAcceptedReceiptResourceChangeRetiresPrerequisitesButKeepsRemainingDispatch(t *testing.T) {
	ctx := context.Background()
	aggregate := stateChangeAggregateWithPreparation(t, func(aggregate *RuntimeAggregate) {
		aggregate.Facts.Focus.TargetRefs = []string{"main.go", "other.go"}
		catalog := runtimecontract.RuntimeOperationAdmissibility{
			PrerequisiteID: "test-semantic-file", OwnerModuleID: runtimecontract.RuntimeModuleFile,
			OperationKinds: []string{runtimecontract.RuntimeBlockKindPatchApply},
			OperationVariants: []runtimecontract.RuntimeOperationAdmissibilityVariant{{
				Kind: runtimecontract.RuntimeBlockKindPatchApply, VariantID: "file_write",
				AllowedTargetPolicies: []runtimecontract.RuntimeOperationTargetPolicy{runtimecontract.RuntimeOperationTargetPolicyExactTarget},
			}},
			TargetRefs: []string{"main.go", "other.go"}, ObservedRevision: "tree-v1",
		}
		catalog.SnapshotID = runtimecontract.StableRuntimeOperationAdmissibilitySnapshotID(catalog)
		aggregate.Facts.Resources.OperationAdmissibilities = []runtimecontract.RuntimeOperationAdmissibility{catalog}
	})
	_, _ = addFreshFileAdmissibilityObservation(t, &aggregate)
	repository := &durableRuntimeStateRepository{aggregate: aggregate}
	coordinator, err := NewDispatchCoordinator(repository)
	if err != nil {
		t.Fatal(err)
	}
	candidate := runtimecontract.RuntimeCandidate{StateChange: &runtimecontract.StateChangeCandidate{Operations: []runtimecontract.StateChangingOperation{
		{Operation: patchApplyTestOperation("write-1", "main.go")},
		{Operation: func() runtimecontract.RuntimeOperation {
			operation := patchApplyTestOperation("write-2", "other.go")
			// Both proof-bearing operations select the same sealed binding, but use
			// distinct manifest-authorized targets/shapes. The second write exists to
			// exercise continuation after invalidation; CWI credit remains idempotent.
			return operation
		}()},
	}}}
	candidate = runtimeTestBindCandidateToCurrentFocus(t, aggregate, candidate)
	manifest, err := runtimecontract.BuildRuntimeCandidateContractManifest(
		aggregate.Decision,
		runtimecontract.RuntimeCandidateManifestOwnerFactsFromContext(
			runtimecontract.RuntimeCandidateContextForDecision(aggregate.Facts, aggregate.Decision, nil),
		),
	)
	if err != nil {
		t.Fatal(err)
	}
	candidate, err = runtimecontract.DeriveRuntimeCandidateOperationAuthority(manifest, candidate)
	if err != nil {
		t.Fatal(err)
	}
	firstOperationID := candidate.StateChange.Operations[0].Operation.ID
	secondOperationID := candidate.StateChange.Operations[1].Operation.ID
	sealed := sealCandidateForTest(t, repository, candidate)
	evidence := ExecutionEvidence{
		EventID: "event-freshness-resource-change", WorkspaceID: "ws-1", RunID: "run-1", DispatchID: sealed.ActiveDispatch.ID,
		AuthoritySnapshotID: sealed.ActiveDispatch.Transaction.AuthoritySnapshotID, OperationID: firstOperationID,
		Kind: runtimecontract.EvidenceKindStateChange, Status: ExecutionEvidenceStatusAccepted,
	}
	attachRuntimeTestOwnerReceipt(t, &repository.aggregate, &evidence)
	receipt := evidence.Receipt.Clone()
	receipt.ResourceChanges = []runtimecontract.RuntimeResourceChange{{
		Domain: runtimecontract.RuntimeResourceWorkspaceTree, OwnerModuleID: runtimecontract.RuntimeModuleFile,
		SubjectRef: "workspace_deliverable", BeforeRevision: "tree-v1", AfterRevision: "tree-v2",
	}}
	receipt = receipt.Normalized()
	hash := runtimecontract.StableRuntimeOperationReceiptHash(receipt)
	for idx := range repository.aggregate.OperationReceipts {
		if repository.aggregate.OperationReceipts[idx].ExecutionKey == receipt.ExecutionKey && repository.aggregate.OperationReceipts[idx].Fence == receipt.Fence {
			repository.aggregate.OperationReceipts[idx] = receipt
		}
	}
	for idx := range repository.aggregate.ActiveDispatch.OperationExecutions {
		if repository.aggregate.ActiveDispatch.OperationExecutions[idx].OperationID == receipt.OperationID {
			repository.aggregate.ActiveDispatch.OperationExecutions[idx].OwnerReceiptHash = hash
		}
	}
	evidence.Receipt = &receipt
	evidence.OwnerReceiptHash = hash
	committed, err := coordinator.commitEvidence(ctx, evidence)
	if err != nil {
		t.Fatal(err)
	}
	if committed.DispatchCompleted || committed.Aggregate.ActiveDispatch == nil || len(committed.Aggregate.CompletedDispatches) != 0 ||
		committed.Aggregate.ActiveDispatch.ID != sealed.ActiveDispatch.ID ||
		len(committed.Aggregate.ActiveDispatch.CompletedOperationIDs) != 1 || committed.Aggregate.ActiveDispatch.CompletedOperationIDs[0] != firstOperationID ||
		len(committed.Aggregate.Facts.Evidence.Accepted) != 1 || len(committed.Aggregate.Facts.Evidence.Rejected) != 0 ||
		committed.Aggregate.Facts.Repair.RepairAttempts != 0 || committed.Aggregate.Facts.Recovery.PrerequisiteRefreshes != 0 ||
		committed.Aggregate.Decision.State != runtimecontract.ConvergenceStateNeedStateChange {
		t.Fatalf("accepted resource change did not preserve sealed dispatch: %+v", committed.Aggregate)
	}
	if len(committed.Aggregate.Facts.Prerequisites.Pending) != 1 || len(committed.Aggregate.Facts.Resources.OperationAdmissibilities) != 0 ||
		len(committed.Aggregate.PrerequisiteInvalidations) != 1 {
		t.Fatalf("resource change did not invalidate intersecting observation: %+v", committed.Aggregate)
	}
	if changes := committed.Aggregate.PrerequisiteInvalidations[0].ResourceChanges; len(changes) != 1 ||
		changes[0].Domain != runtimecontract.RuntimeResourceWorkspaceTree || changes[0].AfterRevision != "tree-v2" {
		t.Fatalf("invalidation did not retain owner resource-change source: %#v", changes)
	}
	secondEvidence := ExecutionEvidence{
		EventID: "event-freshness-resource-change-second", WorkspaceID: "ws-1", RunID: "run-1", DispatchID: sealed.ActiveDispatch.ID,
		AuthoritySnapshotID: sealed.ActiveDispatch.Transaction.AuthoritySnapshotID, OperationID: secondOperationID,
		Kind: runtimecontract.EvidenceKindStateChange, Status: ExecutionEvidenceStatusAccepted,
	}
	attachRuntimeTestOwnerReceipt(t, &repository.aggregate, &secondEvidence)
	completed, err := coordinator.commitEvidence(ctx, secondEvidence)
	if err != nil {
		t.Fatal(err)
	}
	if !completed.DispatchCompleted || completed.Aggregate.ActiveDispatch != nil || len(completed.Aggregate.CompletedDispatches) != 1 ||
		completed.Aggregate.CompletedDispatches[0].State != DispatchStateCommitted ||
		completed.Aggregate.Decision.State != runtimecontract.ConvergenceStateNeedPrerequisite ||
		len(completed.Aggregate.Facts.Prerequisites.Pending) != 1 {
		t.Fatalf("completed resource-changing dispatch did not defer SM-2 until refresh: %+v", completed.Aggregate)
	}
	duplicate, err := coordinator.commitEvidence(ctx, evidence)
	if err != nil || duplicate.Disposition != CommitDispositionDuplicate || duplicate.Aggregate.Facts.Recovery.PrerequisiteRefreshes != 0 {
		t.Fatalf("duplicate resource-change evidence changed refresh budget: aggregate=%+v err=%v", duplicate.Aggregate, err)
	}
}

func TestAcceptedReceiptResourceChangesAdvanceInvalidationWithoutRecoveryBudget(t *testing.T) {
	aggregate := stateChangeAggregate(t)
	prerequisite, _ := addFreshFileAdmissibilityObservation(t, &aggregate)
	for revision := 2; revision <= 10; revision++ {
		changed, err := applyReceiptResourceChangeInvalidation(&aggregate, "dispatch-"+strconv.Itoa(revision), "write-"+strconv.Itoa(revision), runtimecontract.RuntimeOperationReceipt{
			ResourceChanges: []runtimecontract.RuntimeResourceChange{{
				Domain: runtimecontract.RuntimeResourceWorkspaceTree, OwnerModuleID: runtimecontract.RuntimeModuleFile,
				SubjectRef: "workspace_deliverable", BeforeRevision: "tree-v" + strconv.Itoa(revision-1), AfterRevision: "tree-v" + strconv.Itoa(revision),
			}},
		})
		if err != nil || !changed {
			t.Fatalf("resource-change invalidation #%d = changed:%v err:%v", revision, changed, err)
		}
		if revision < 10 {
			// Re-acquisition restores the owner fact before the next durable
			// operation changes that same resource again.
			addFreshFileAdmissibilityObservation(t, &aggregate)
		}
	}
	if aggregate.Facts.Recovery.PrerequisiteRefreshes != 0 || aggregate.Facts.Failure != nil ||
		runtimecontract.RuntimePrerequisiteInvalidationGeneration(aggregate.PrerequisiteInvalidations, prerequisite.ID) != 9 {
		t.Fatalf("resource changes must be progress, not recovery exhaustion: facts=%+v invalidations=%+v", aggregate.Facts, aggregate.PrerequisiteInvalidations)
	}
}

// Receipt-driven invalidation is normal progress, while loss of a local
// prerequisite remains bounded stale/no-progress recovery.
func TestMixedOwnerPrerequisiteRefreshLedgersRemainIndependent(t *testing.T) {
	ctx := context.Background()
	aggregate := stateChangeAggregate(t)
	filePrerequisite, _ := addFreshFileAdmissibilityObservation(t, &aggregate)
	scratchPrerequisite, scratchObservation := addFreshValidationScratchObservation(t, &aggregate, "scratch-v1")
	aggregate.Facts = aggregate.Facts.Normalized()
	facts, decision, err := ReduceRuntimeStateWithDirective(aggregate.Facts, nil)
	if err != nil {
		t.Fatal(err)
	}
	aggregate.Facts = facts
	aggregate.Decision = decision

	changed, err := applyReceiptResourceChangeInvalidation(&aggregate, "dispatch-file", "write-main", runtimecontract.RuntimeOperationReceipt{
		ExecutionKey: "exec/ws-1/run-1/dispatch-file/write-main", Fence: 1, OperationID: "write-main",
		ResourceChanges: []runtimecontract.RuntimeResourceChange{{
			Domain: runtimecontract.RuntimeResourceWorkspaceTree, OwnerModuleID: runtimecontract.RuntimeModuleFile,
			SubjectRef: "workspace_deliverable", BeforeRevision: "tree-v1", AfterRevision: "tree-v2",
		}},
	})
	if err != nil || !changed {
		t.Fatalf("external resource-change invalidation = changed:%t err:%v", changed, err)
	}
	if aggregate.Facts.Recovery.PrerequisiteRefreshes != 0 ||
		len(aggregate.Facts.Prerequisites.Pending) != 1 || aggregate.Facts.Prerequisites.Pending[0].ID != filePrerequisite.ID ||
		len(aggregate.Facts.Prerequisites.Satisfied) != 1 || aggregate.Facts.Prerequisites.Satisfied[0].ID != scratchPrerequisite.ID ||
		aggregate.Facts.Resources.ValidationScratch == nil || len(aggregate.Facts.Resources.PrerequisiteObservations) != 1 ||
		aggregate.Facts.Resources.PrerequisiteObservations[0].PrerequisiteID != scratchPrerequisite.ID {
		t.Fatalf("external receipt did not retire only File owner facts: %+v", aggregate.Facts)
	}
	commitFreshnessInvalidationForTest(t, &aggregate)

	repository := &durableRuntimeStateRepository{aggregate: aggregate}
	controller, err := NewRuntimeController(repository)
	if err != nil {
		t.Fatal(err)
	}
	stale := runtimecontract.RuntimePrerequisiteStale{
		PrerequisiteID: scratchPrerequisite.ID, ObservationID: scratchObservation.ObservationID,
		Domain: runtimecontract.RuntimeResourceLocalResource, OwnerModuleID: runtimecontract.RuntimeModuleOrchestrator,
		SubjectRef: "validation-scratch/ws-1/run-1/cwi-1", ExpectedRevision: "scratch-v1", ObservedRevision: "scratch-v2", Reason: "local scratch disappeared",
	}
	invalidated, err := controller.invalidatePrerequisitesForReadOnlyStale(ctx, "ws-1", "run-1", stale)
	if err != nil {
		t.Fatal(err)
	}
	if invalidated.Facts.Recovery.PrerequisiteRefreshes != 1 ||
		len(invalidated.Facts.Prerequisites.Pending) != 2 || len(invalidated.Facts.Prerequisites.Satisfied) != 0 ||
		invalidated.Facts.Resources.ValidationScratch != nil || len(invalidated.Facts.Resources.OperationAdmissibilities) != 0 ||
		len(invalidated.CandidateRequestSessions) != 0 || len(invalidated.CandidateAttempts) != 0 || invalidated.ActiveDispatch != nil ||
		len(invalidated.GovernanceRequests) != 0 || len(invalidated.OperationReceipts) != 0 {
		t.Fatalf("local stale contaminated the external receipt path: %+v", invalidated)
	}
	if !sameFreshnessStrings([]string{invalidated.Facts.Prerequisites.Pending[0].ID, invalidated.Facts.Prerequisites.Pending[1].ID}, []string{filePrerequisite.ID, scratchPrerequisite.ID}) {
		t.Fatalf("mixed owner pending prerequisites = %+v", invalidated.Facts.Prerequisites.Pending)
	}
	revision := invalidated.StateRevision
	duplicate, err := controller.invalidatePrerequisitesForReadOnlyStale(ctx, "ws-1", "run-1", stale)
	if err != nil || duplicate.StateRevision != revision || duplicate.Facts.Recovery.PrerequisiteRefreshes != 1 {
		t.Fatalf("duplicate local stale retried mixed-owner refresh: aggregate=%+v err=%v", duplicate, err)
	}

	// An unrelated external change is not an excuse to consume either ledger or
	// to ask either owner again.
	unchanged, err := applyReceiptResourceChangeInvalidation(&duplicate, "dispatch-file", "write-other", runtimecontract.RuntimeOperationReceipt{
		ExecutionKey: "exec/ws-1/run-1/dispatch-file/write-other", Fence: 1, OperationID: "write-other",
		ResourceChanges: []runtimecontract.RuntimeResourceChange{{
			Domain: runtimecontract.RuntimeResourceWorkspaceTarget, OwnerModuleID: runtimecontract.RuntimeModuleFile,
			SubjectRef: "unrelated.go", BeforeRevision: "v1", AfterRevision: "v2",
		}},
	})
	if err != nil || unchanged || duplicate.Facts.Recovery.PrerequisiteRefreshes != 1 {
		t.Fatalf("unrelated external change mutated mixed-owner ledger: changed=%t aggregate=%+v err=%v", unchanged, duplicate, err)
	}
}

func TestRuntimeAggregateCurrentCandidateWorkIgnoresRetiredAuthorityLineage(t *testing.T) {
	aggregate := stateChangeAggregate(t)
	current := aggregate.Decision.AuthorityTransaction()
	historical := current
	historical.AuthoritySnapshotID = "authority-historical"
	aggregate.CandidateRequestSessions = []runtimecontract.RuntimeCandidateRequestSession{{
		LogicalRequestID: "historical-request", Transaction: historical,
		State: runtimecontract.RuntimeCandidateRequestSessionDocumentComplete,
	}}
	aggregate.CandidateAttempts = []runtimecontract.RuntimeCandidateAttemptRecord{{
		AuthorityContractID: "historical-contract", Transaction: historical, Attempt: 0,
		State: runtimecontract.RuntimeCandidateAttemptStateAccepted,
	}}
	if runtimeAggregateHasCurrentCandidateWork(aggregate) {
		t.Fatalf("historical candidate lineage was treated as current work: %+v", aggregate)
	}
	aggregate.CandidateRequestSessions = append(aggregate.CandidateRequestSessions, runtimecontract.RuntimeCandidateRequestSession{
		LogicalRequestID: "current-request", Transaction: current,
		State: runtimecontract.RuntimeCandidateRequestSessionPrepared,
	})
	if !runtimeAggregateHasCurrentCandidateWork(aggregate) {
		t.Fatalf("current candidate session was not fenced: %+v", aggregate)
	}
	aggregate.CandidateRequestSessions[1].State = runtimecontract.RuntimeCandidateRequestSessionTerminal
	aggregate.CandidateAttempts = append(aggregate.CandidateAttempts, runtimecontract.RuntimeCandidateAttemptRecord{
		AuthorityContractID: "current-contract", Transaction: current, Attempt: 0,
		State: runtimecontract.RuntimeCandidateAttemptStatePending,
	})
	if !runtimeAggregateHasCurrentCandidateWork(aggregate) {
		t.Fatalf("current pending candidate attempt was not fenced: %+v", aggregate)
	}
}

func addFreshValidationScratchObservation(t *testing.T, aggregate *RuntimeAggregate, revision string) (runtimecontract.RuntimePrerequisite, runtimecontract.RuntimePrerequisiteObservation) {
	t.Helper()
	prerequisite := runtimecontract.RuntimePrerequisite{
		ID: "validation-scratch:orchestrator", Kind: runtimecontract.PrerequisiteKindValidationScratch,
		OwnerModuleID: runtimecontract.RuntimeModuleOrchestrator,
	}
	scratch := &runtimecontract.ValidationScratch{Reference: ".workorch-internal/validation-scratch/ws-1/run-1/cwi-1", Revision: revision}
	observation := runtimecontract.RuntimePrerequisiteObservation{
		PrerequisiteID: prerequisite.ID, Kind: prerequisite.Kind, OwnerModuleID: prerequisite.OwnerModuleID, ContentHash: revision,
		Dependencies: []runtimecontract.RuntimeFreshnessDependency{{
			Domain: runtimecontract.RuntimeResourceLocalResource, OwnerModuleID: runtimecontract.RuntimeModuleOrchestrator,
			SubjectRef: "validation-scratch/ws-1/run-1/cwi-1", Revision: revision,
		}},
	}
	observation.ObservationID = runtimecontract.StableRuntimePrerequisiteObservationID(observation)
	aggregate.Facts.Resources.ValidationScratch = scratch
	aggregate.Facts.Prerequisites.Satisfied = append(aggregate.Facts.Prerequisites.Satisfied, prerequisite)
	aggregate.Facts.Resources.PrerequisiteObservations = append(aggregate.Facts.Resources.PrerequisiteObservations, observation)
	return prerequisite, observation
}

func commitFreshnessInvalidationForTest(t *testing.T, aggregate *RuntimeAggregate) {
	t.Helper()
	facts, decision, err := ReduceRuntimeStateWithDirective(aggregate.Facts, nil)
	if err != nil {
		t.Fatal(err)
	}
	aggregate.Facts = facts
	aggregate.Decision = decision
	aggregate.StateRevision++
	if err := aggregate.Validate(); err != nil {
		t.Fatalf("mixed-owner freshness fixture invalid: %v", err)
	}
}

func TestFileTargetChangeInvalidatesShellValidationObservation(t *testing.T) {
	fileInventory := runtimecontract.RuntimeOperationAdmissibility{
		PrerequisiteID: "test-semantic-file", OwnerModuleID: runtimecontract.RuntimeModuleFile,
		OperationKinds: []string{runtimecontract.StepKindFileWrite}, TargetRefs: []string{"main.go"}, ObservedRevision: "tree-v1",
	}
	fileInventory.SnapshotID = runtimecontract.StableRuntimeOperationAdmissibilitySnapshotID(fileInventory)
	shellInventory := runtimecontract.RuntimeOperationAdmissibility{
		PrerequisiteID: "operation_admissibility:shell", OwnerModuleID: runtimecontract.RuntimeModuleShell,
		OperationKinds: []string{runtimecontract.StepKindShellCommand}, ObservedRevision: "shell-policy-v1",
	}
	shellInventory.SnapshotID = runtimecontract.StableRuntimeOperationAdmissibilitySnapshotID(shellInventory)
	filePrerequisite := runtimecontract.RuntimePrerequisite{ID: fileInventory.PrerequisiteID, Kind: runtimecontract.PrerequisiteKindOperationAdmissibility, OwnerModuleID: runtimecontract.RuntimeModuleFile, RequiredCapabilities: []string{runtimecontract.StepKindFileWrite}}
	shellPrerequisite := runtimecontract.RuntimePrerequisite{ID: shellInventory.PrerequisiteID, Kind: runtimecontract.PrerequisiteKindOperationAdmissibility, OwnerModuleID: runtimecontract.RuntimeModuleShell, RequiredCapabilities: []string{runtimecontract.StepKindShellCommand}}
	fileObservation := runtimecontract.RuntimePrerequisiteObservation{
		PrerequisiteID: filePrerequisite.ID, Kind: filePrerequisite.Kind, OwnerModuleID: filePrerequisite.OwnerModuleID, ContentHash: fileInventory.SnapshotID,
		Dependencies: []runtimecontract.RuntimeFreshnessDependency{{Domain: runtimecontract.RuntimeResourceWorkspaceTree, OwnerModuleID: runtimecontract.RuntimeModuleFile, SubjectRef: "workspace_deliverable", Revision: "tree-v1"}},
	}
	fileObservation.ObservationID = runtimecontract.StableRuntimePrerequisiteObservationID(fileObservation)
	shellObservation := runtimecontract.RuntimePrerequisiteObservation{
		PrerequisiteID: shellPrerequisite.ID, Kind: shellPrerequisite.Kind, OwnerModuleID: shellPrerequisite.OwnerModuleID, ContentHash: shellInventory.SnapshotID,
		Dependencies: []runtimecontract.RuntimeFreshnessDependency{
			{Domain: runtimecontract.RuntimeResourceOwnerCatalog, OwnerModuleID: runtimecontract.RuntimeModuleShell, SubjectRef: "shell_runtime_policy", Revision: "shell-policy-v1"},
			{Domain: runtimecontract.RuntimeResourceWorkspaceTarget, OwnerModuleID: runtimecontract.RuntimeModuleFile, SubjectRef: "main.go", Revision: "missing"},
		},
	}
	shellObservation.ObservationID = runtimecontract.StableRuntimePrerequisiteObservationID(shellObservation)
	facts := runtimecontract.RuntimeFacts{
		Prerequisites: runtimecontract.PrerequisiteState{Satisfied: []runtimecontract.RuntimePrerequisite{filePrerequisite, shellPrerequisite}},
		Resources: runtimecontract.RuntimeResourceFacts{
			OperationAdmissibilities: []runtimecontract.RuntimeOperationAdmissibility{fileInventory, shellInventory},
			PrerequisiteObservations: []runtimecontract.RuntimePrerequisiteObservation{fileObservation, shellObservation},
		},
	}
	// Shell observes only its policy and the selected File-owned validation
	// target. A workspace-tree change elsewhere, or a Git repository-state
	// change, must not retire Shell's inventory merely because both facts belong
	// to the same workspace.
	for _, test := range []struct {
		change             runtimecontract.RuntimeResourceChange
		wantFileRetirement bool
	}{
		{change: runtimecontract.RuntimeResourceChange{Domain: runtimecontract.RuntimeResourceWorkspaceTree, OwnerModuleID: runtimecontract.RuntimeModuleFile, SubjectRef: "workspace_deliverable", BeforeRevision: "tree-v1", AfterRevision: "tree-v2"}, wantFileRetirement: true},
		{change: runtimecontract.RuntimeResourceChange{Domain: runtimecontract.RuntimeResourceRepositoryState, OwnerModuleID: runtimecontract.RuntimeModuleGit, SubjectRef: "workspace_deliverable", BeforeRevision: "repository-v1", AfterRevision: "repository-v2"}},
	} {
		updated, prerequisiteIDs, observationIDs, _, err := invalidatePrerequisiteObservationsForChanges(facts, []runtimecontract.RuntimeResourceChange{test.change})
		if test.wantFileRetirement {
			if err != nil || len(updated.Resources.OperationAdmissibilities) != 1 || updated.Resources.OperationAdmissibilities[0].PrerequisiteID != shellPrerequisite.ID ||
				len(updated.Resources.PrerequisiteObservations) != 1 || updated.Resources.PrerequisiteObservations[0].PrerequisiteID != shellPrerequisite.ID ||
				len(updated.Prerequisites.Satisfied) != 1 || updated.Prerequisites.Satisfied[0].ID != shellPrerequisite.ID ||
				len(prerequisiteIDs) != 1 || prerequisiteIDs[0] != filePrerequisite.ID || len(observationIDs) != 1 || observationIDs[0] != fileObservation.ObservationID ||
				len(updated.Prerequisites.Pending) != 1 || updated.Prerequisites.Pending[0].ID != filePrerequisite.ID {
				t.Fatalf("workspace tree change did not retire only File inventory: facts=%+v prerequisites=%v observations=%v err=%v", updated, prerequisiteIDs, observationIDs, err)
			}
		} else if err != nil || len(prerequisiteIDs) != 0 || len(observationIDs) != 0 || len(updated.Prerequisites.Pending) != 0 ||
			len(updated.Prerequisites.Satisfied) != 2 || len(updated.Resources.OperationAdmissibilities) != 2 || len(updated.Resources.PrerequisiteObservations) != 2 {
			t.Fatalf("Git change unexpectedly retired an admissibility inventory: facts=%+v prerequisites=%v observations=%v err=%v", updated, prerequisiteIDs, observationIDs, err)
		}
	}
	updated, prerequisites, observations, _, err := invalidatePrerequisiteObservationsForChanges(facts, []runtimecontract.RuntimeResourceChange{{
		Domain: runtimecontract.RuntimeResourceWorkspaceTarget, OwnerModuleID: runtimecontract.RuntimeModuleFile, SubjectRef: "main.go", AfterRevision: "main-v1",
	}})
	if err != nil {
		t.Fatal(err)
	}
	if len(prerequisites) != 1 || prerequisites[0] != shellPrerequisite.ID || len(observations) != 1 || observations[0] != shellObservation.ObservationID {
		t.Fatalf("File target change affected wrong prerequisites/observations: %v / %v", prerequisites, observations)
	}
	if len(updated.Prerequisites.Pending) != 1 || updated.Prerequisites.Pending[0].ID != shellPrerequisite.ID ||
		len(updated.Prerequisites.Satisfied) != 1 || updated.Prerequisites.Satisfied[0].ID != filePrerequisite.ID ||
		len(updated.Resources.OperationAdmissibilities) != 1 || updated.Resources.OperationAdmissibilities[0].PrerequisiteID != filePrerequisite.ID {
		t.Fatalf("File target change did not precisely invalidate Shell observation: %+v", updated)
	}

	// The same exact intersection must preserve the separate resource-change
	// ledger when the File owner's accepted receipt changes the validation
	// target. This is forward progress, not a read-only stale refresh.
	aggregate := RuntimeAggregate{Facts: facts}
	changed, err := applyReceiptResourceChangeInvalidation(&aggregate, "dispatch-file", "write-target", runtimecontract.RuntimeOperationReceipt{
		ExecutionKey: "exec/ws/run/dispatch-file/write-target", Fence: 1, OperationID: "write-target",
		ResourceChanges: []runtimecontract.RuntimeResourceChange{{
			Domain: runtimecontract.RuntimeResourceWorkspaceTarget, OwnerModuleID: runtimecontract.RuntimeModuleFile,
			SubjectRef: "main.go", BeforeRevision: "missing", AfterRevision: "main-v1",
		}},
	})
	if err != nil || !changed || aggregate.Facts.Recovery.PrerequisiteRefreshes != 0 ||
		len(aggregate.Facts.Prerequisites.Pending) != 1 || aggregate.Facts.Prerequisites.Pending[0].ID != shellPrerequisite.ID ||
		len(aggregate.Facts.Prerequisites.Satisfied) != 1 || aggregate.Facts.Prerequisites.Satisfied[0].ID != filePrerequisite.ID ||
		len(aggregate.Facts.Resources.OperationAdmissibilities) != 1 || aggregate.Facts.Resources.OperationAdmissibilities[0].PrerequisiteID != filePrerequisite.ID ||
		len(aggregate.PrerequisiteInvalidations) != 1 || aggregate.PrerequisiteInvalidations[0].DispatchID != "dispatch-file" || aggregate.PrerequisiteInvalidations[0].OperationID != "write-target" {
		t.Fatalf("accepted repair-owner receipt did not retire only Shell validation inventory: aggregate=%+v changed=%t err=%v", aggregate, changed, err)
	}
	duplicate, err := applyReceiptResourceChangeInvalidation(&aggregate, "dispatch-file", "write-target", runtimecontract.RuntimeOperationReceipt{
		ExecutionKey: "exec/ws/run/dispatch-file/write-target", Fence: 1, OperationID: "write-target",
		ResourceChanges: []runtimecontract.RuntimeResourceChange{{
			Domain: runtimecontract.RuntimeResourceWorkspaceTarget, OwnerModuleID: runtimecontract.RuntimeModuleFile,
			SubjectRef: "main.go", BeforeRevision: "missing", AfterRevision: "main-v1",
		}},
	})
	if err != nil || duplicate || aggregate.Facts.Recovery.PrerequisiteRefreshes != 0 || len(aggregate.PrerequisiteInvalidations) != 1 {
		t.Fatalf("duplicate File resource change consumed Shell refresh again: aggregate=%+v changed=%t err=%v", aggregate, duplicate, err)
	}
}

func TestGitAdmissibilityReadOnlyStaleRetiresOnlyGitInventory(t *testing.T) {
	ctx := context.Background()
	repository := &controllerRepository{}
	controller, err := NewRuntimeController(repository)
	if err != nil {
		t.Fatal(err)
	}
	facts := controllerFacts()
	facts.RecoveryPolicy.MaxPrerequisiteRefreshes = 2
	gitInventory := runtimecontract.RuntimeOperationAdmissibility{
		PrerequisiteID: "operation_admissibility:git", OwnerModuleID: runtimecontract.RuntimeModuleGit,
		OperationKinds: []string{runtimecontract.StepKindGitWrite}, ObservedRevision: "repository-v1",
		AcquisitionBinding: "capability-state/ws-v2/run-v2/git/0",
	}
	gitInventory.SnapshotID = runtimecontract.StableRuntimeOperationAdmissibilitySnapshotID(gitInventory)
	fileInventory := runtimecontract.RuntimeOperationAdmissibility{
		PrerequisiteID: "operation_admissibility:file", OwnerModuleID: runtimecontract.RuntimeModuleFile,
		OperationKinds: []string{runtimecontract.StepKindFileWrite}, TargetRefs: []string{"target.txt"}, ObservedRevision: "target-v1",
	}
	fileInventory.SnapshotID = runtimecontract.StableRuntimeOperationAdmissibilitySnapshotID(fileInventory)
	gitPrerequisite := runtimecontract.RuntimePrerequisite{
		ID: gitInventory.PrerequisiteID, Kind: runtimecontract.PrerequisiteKindOperationAdmissibility,
		OwnerModuleID: runtimecontract.RuntimeModuleGit, RequiredCapabilities: []string{runtimecontract.StepKindGitWrite},
	}
	filePrerequisite := runtimecontract.RuntimePrerequisite{
		ID: fileInventory.PrerequisiteID, Kind: runtimecontract.PrerequisiteKindOperationAdmissibility,
		OwnerModuleID: runtimecontract.RuntimeModuleFile, RequiredCapabilities: []string{runtimecontract.StepKindFileWrite},
	}
	gitObservation := runtimecontract.RuntimePrerequisiteObservation{
		PrerequisiteID: gitPrerequisite.ID, Kind: gitPrerequisite.Kind, OwnerModuleID: gitPrerequisite.OwnerModuleID,
		ContentHash: gitInventory.SnapshotID,
		Dependencies: []runtimecontract.RuntimeFreshnessDependency{{
			Domain: runtimecontract.RuntimeResourceRepositoryState, OwnerModuleID: runtimecontract.RuntimeModuleGit,
			SubjectRef: "workspace_deliverable", Revision: gitInventory.ObservedRevision,
		}},
	}
	gitObservation.ObservationID = runtimecontract.StableRuntimePrerequisiteObservationID(gitObservation)
	fileObservation := runtimecontract.RuntimePrerequisiteObservation{
		PrerequisiteID: filePrerequisite.ID, Kind: filePrerequisite.Kind, OwnerModuleID: filePrerequisite.OwnerModuleID,
		ContentHash: fileInventory.SnapshotID,
		Dependencies: []runtimecontract.RuntimeFreshnessDependency{{
			Domain: runtimecontract.RuntimeResourceWorkspaceTarget, OwnerModuleID: runtimecontract.RuntimeModuleFile,
			SubjectRef: "target.txt", Revision: fileInventory.ObservedRevision,
		}},
	}
	fileObservation.ObservationID = runtimecontract.StableRuntimePrerequisiteObservationID(fileObservation)
	facts.Prerequisites.Satisfied = []runtimecontract.RuntimePrerequisite{filePrerequisite, gitPrerequisite}
	facts.Resources.OperationAdmissibilities = []runtimecontract.RuntimeOperationAdmissibility{fileInventory, gitInventory}
	facts.Resources.PrerequisiteObservations = []runtimecontract.RuntimePrerequisiteObservation{fileObservation, gitObservation}
	initialized := runtimeTestInitializeAndSealSemanticContract(t, ctx, controller, facts, controllerDefinition(), nil)
	gitInventory, found := runtimeOperationAdmissibilityForKind(
		initialized.Facts.Resources.OperationAdmissibilities,
		runtimecontract.RuntimeModuleGit,
		runtimecontract.StepKindGitWrite,
	)
	if !found {
		t.Fatal("sealed semantic fixture has no Git admissibility")
	}
	gitObservation, found = CurrentSemanticCatalogObservation(initialized, gitInventory)
	if !found {
		t.Fatal("sealed semantic fixture has no Git catalog observation")
	}
	gitPrerequisite = runtimecontract.RuntimePrerequisite{
		ID: gitInventory.PrerequisiteID, Kind: runtimecontract.PrerequisiteKindOperationAdmissibility,
		Scope: runtimecontract.RuntimePrerequisiteScopeGlobal, OwnerModuleID: runtimecontract.RuntimeModuleGit,
		RequiredCapabilities: append([]string(nil), gitInventory.OperationKinds...),
	}
	fileInventory, found = runtimeOperationAdmissibilityForKind(
		initialized.Facts.Resources.OperationAdmissibilities,
		runtimecontract.RuntimeModuleFile,
		runtimecontract.StepKindFileWrite,
	)
	if !found {
		t.Fatal("sealed semantic fixture has no File admissibility")
	}
	fileObservation, found = CurrentSemanticCatalogObservation(initialized, fileInventory)
	if !found {
		t.Fatal("sealed semantic fixture has no File catalog observation")
	}
	filePrerequisite = runtimecontract.RuntimePrerequisite{
		ID: fileInventory.PrerequisiteID, Kind: runtimecontract.PrerequisiteKindOperationAdmissibility,
		Scope: runtimecontract.RuntimePrerequisiteScopeGlobal, OwnerModuleID: runtimecontract.RuntimeModuleFile,
		RequiredCapabilities: append([]string(nil), fileInventory.OperationKinds...),
	}
	if _, err := controller.BeginCandidateAttemptForTest(ctx, "ws-v2", "run-v2", 0, "git-admissibility-stale-prefix"); err != nil {
		t.Fatal(err)
	}
	if admitted, err := controller.AdmitCandidateProposalForTest(ctx, "ws-v2", "run-v2", 0, runtimeTestBindCandidateToCurrentFocus(t, *repository.aggregate, controllerFileWriteCandidate())); err != nil || !admitted.Admission.Accepted() {
		t.Fatalf("admit proposal = %+v err=%v", admitted.Admission, err)
	}
	stale := runtimecontract.RuntimePrerequisiteStale{
		PrerequisiteID: gitPrerequisite.ID, ObservationID: gitObservation.ObservationID,
		Domain: runtimecontract.RuntimeResourceRepositoryState, OwnerModuleID: runtimecontract.RuntimeModuleGit,
		SubjectRef: "workspace_deliverable", ExpectedRevision: "repository-v1", ObservedRevision: "repository-v2",
		Reason: "Git owner observed a newer repository state",
	}
	invalidated, err := controller.invalidateCandidateAttemptForPrerequisiteStale(ctx, "ws-v2", "run-v2", 0, stale)
	if err != nil {
		t.Fatal(err)
	}
	if invalidated.Decision.State != runtimecontract.ConvergenceStateNeedPrerequisite ||
		!runtimeTestOperationAdmissibilityPresent(invalidated.Facts.Resources.OperationAdmissibilities, filePrerequisite.ID) ||
		runtimeTestOperationAdmissibilityPresent(invalidated.Facts.Resources.OperationAdmissibilities, gitPrerequisite.ID) ||
		!runtimeTestPrerequisiteObservationPresent(invalidated.Facts.Resources.PrerequisiteObservations, fileObservation.ObservationID) ||
		runtimeTestPrerequisiteObservationPresent(invalidated.Facts.Resources.PrerequisiteObservations, gitObservation.ObservationID) ||
		!runtimeTestPrerequisitePresent(invalidated.Facts.Prerequisites.Pending, gitPrerequisite.ID) ||
		runtimeTestPrerequisitePresent(invalidated.Facts.Prerequisites.Satisfied, gitPrerequisite.ID) ||
		!runtimeTestPrerequisitePresent(invalidated.Facts.Prerequisites.Satisfied, filePrerequisite.ID) ||
		invalidated.Facts.Recovery.PrerequisiteRefreshes != 1 ||
		len(invalidated.CandidateAttempts) != 1 || invalidated.CandidateAttempts[0].State != runtimecontract.RuntimeCandidateAttemptStateInvalidated ||
		invalidated.ActiveDispatch != nil || len(invalidated.GovernanceRequests) != 0 {
		t.Fatalf("Git read-only stale did not isolate Git inventory: %+v", invalidated)
	}
	saves := repository.saves
	duplicate, err := controller.invalidateCandidateAttemptForPrerequisiteStale(ctx, "ws-v2", "run-v2", 0, stale)
	if err != nil || duplicate.StateRevision != invalidated.StateRevision || repository.saves != saves || duplicate.Facts.Recovery != invalidated.Facts.Recovery {
		t.Fatalf("duplicate Git stale was not a no-op: aggregate=%+v saves=%d err=%v", duplicate, repository.saves, err)
	}
	if _, err := controller.commitPrerequisite(ctx, "ws-v2", "run-v2", PrerequisiteResult{
		PrerequisiteID: gitPrerequisite.ID, OperationAdmissibility: &gitInventory, Observation: &gitObservation,
	}); !errors.Is(err, common.ErrConflict) {
		t.Fatalf("stale Git inventory was accepted for re-acquisition: %v", err)
	}
}

func TestWorkspaceTreeChangeInvalidatesManifestBoundShellValidationCatalog(t *testing.T) {
	shellPrerequisite := runtimecontract.RuntimePrerequisite{
		ID: "operation_admissibility:shell-managed", Kind: runtimecontract.PrerequisiteKindOperationAdmissibility,
		OwnerModuleID: runtimecontract.RuntimeModuleShell, RequiredCapabilities: []string{runtimecontract.RuntimeBlockKindManagedValidationSession},
	}
	shellInventory := runtimecontract.RuntimeOperationAdmissibility{
		PrerequisiteID: shellPrerequisite.ID, OwnerModuleID: runtimecontract.RuntimeModuleShell,
		OperationKinds:    []string{runtimecontract.RuntimeBlockKindManagedValidationSession},
		ValidationRecipes: []runtimecontract.RuntimeValidationRecipe{{ID: "go-test", Command: "go", Args: []string{"test", "./..."}}},
		ObservedRevision:  "shell-policy-v1",
	}
	shellInventory.SnapshotID = runtimecontract.StableRuntimeOperationAdmissibilitySnapshotID(shellInventory)
	shellObservation := runtimecontract.RuntimePrerequisiteObservation{
		PrerequisiteID: shellPrerequisite.ID, Kind: shellPrerequisite.Kind, OwnerModuleID: shellPrerequisite.OwnerModuleID, ContentHash: shellInventory.SnapshotID,
		Dependencies: []runtimecontract.RuntimeFreshnessDependency{
			{Domain: runtimecontract.RuntimeResourceOwnerCatalog, OwnerModuleID: runtimecontract.RuntimeModuleShell, SubjectRef: "shell_runtime_policy", Revision: "shell-policy-v1"},
			{Domain: runtimecontract.RuntimeResourceWorkspaceTree, OwnerModuleID: runtimecontract.RuntimeModuleFile, SubjectRef: "workspace_deliverable", Revision: "tree-v1"},
		},
	}
	shellObservation.ObservationID = runtimecontract.StableRuntimePrerequisiteObservationID(shellObservation)
	facts := runtimecontract.RuntimeFacts{
		Prerequisites: runtimecontract.PrerequisiteState{Satisfied: []runtimecontract.RuntimePrerequisite{shellPrerequisite}},
		Resources: runtimecontract.RuntimeResourceFacts{
			OperationAdmissibilities: []runtimecontract.RuntimeOperationAdmissibility{shellInventory},
			PrerequisiteObservations: []runtimecontract.RuntimePrerequisiteObservation{shellObservation},
		},
	}
	updated, prerequisiteIDs, observationIDs, _, err := invalidatePrerequisiteObservationsForChanges(facts, []runtimecontract.RuntimeResourceChange{{
		Domain: runtimecontract.RuntimeResourceWorkspaceTree, OwnerModuleID: runtimecontract.RuntimeModuleFile,
		SubjectRef: "workspace_deliverable", BeforeRevision: "tree-v1", AfterRevision: "tree-v2",
	}})
	if err != nil || len(prerequisiteIDs) != 1 || prerequisiteIDs[0] != shellPrerequisite.ID || len(observationIDs) != 1 || observationIDs[0] != shellObservation.ObservationID ||
		len(updated.Prerequisites.Satisfied) != 0 || len(updated.Prerequisites.Pending) != 1 || updated.Prerequisites.Pending[0].ID != shellPrerequisite.ID ||
		len(updated.Resources.OperationAdmissibilities) != 0 || len(updated.Resources.PrerequisiteObservations) != 0 {
		t.Fatalf("manifest-bound Shell catalog survived File tree revision change: facts=%+v prerequisites=%v observations=%v err=%v", updated, prerequisiteIDs, observationIDs, err)
	}
}

func TestFileTargetChangeDoesNotInvalidateGitAdmissibilityObservation(t *testing.T) {
	fileInventory := runtimecontract.RuntimeOperationAdmissibility{
		PrerequisiteID: "operation_admissibility:file", OwnerModuleID: runtimecontract.RuntimeModuleFile,
		OperationKinds: []string{runtimecontract.StepKindFileWrite}, TargetRefs: []string{"main.go"}, ObservedRevision: "target-v1",
	}
	fileInventory.SnapshotID = runtimecontract.StableRuntimeOperationAdmissibilitySnapshotID(fileInventory)
	gitInventory := runtimecontract.RuntimeOperationAdmissibility{
		PrerequisiteID: "operation_admissibility:git", OwnerModuleID: runtimecontract.RuntimeModuleGit,
		OperationKinds: []string{runtimecontract.StepKindGitWrite}, ObservedRevision: "repository-v1", AcquisitionBinding: "capability-state/ws/run/git/0",
	}
	gitInventory.SnapshotID = runtimecontract.StableRuntimeOperationAdmissibilitySnapshotID(gitInventory)
	filePrerequisite := runtimecontract.RuntimePrerequisite{ID: fileInventory.PrerequisiteID, Kind: runtimecontract.PrerequisiteKindOperationAdmissibility, OwnerModuleID: runtimecontract.RuntimeModuleFile, RequiredCapabilities: []string{runtimecontract.StepKindFileWrite}}
	gitPrerequisite := runtimecontract.RuntimePrerequisite{ID: gitInventory.PrerequisiteID, Kind: runtimecontract.PrerequisiteKindOperationAdmissibility, OwnerModuleID: runtimecontract.RuntimeModuleGit, RequiredCapabilities: []string{runtimecontract.StepKindGitWrite}}
	fileObservation := runtimecontract.RuntimePrerequisiteObservation{
		PrerequisiteID: filePrerequisite.ID, Kind: filePrerequisite.Kind, OwnerModuleID: filePrerequisite.OwnerModuleID, ContentHash: fileInventory.SnapshotID,
		Dependencies: []runtimecontract.RuntimeFreshnessDependency{{Domain: runtimecontract.RuntimeResourceWorkspaceTarget, OwnerModuleID: runtimecontract.RuntimeModuleFile, SubjectRef: "main.go", Revision: "target-v1"}},
	}
	fileObservation.ObservationID = runtimecontract.StableRuntimePrerequisiteObservationID(fileObservation)
	gitObservation := runtimecontract.RuntimePrerequisiteObservation{
		PrerequisiteID: gitPrerequisite.ID, Kind: gitPrerequisite.Kind, OwnerModuleID: gitPrerequisite.OwnerModuleID, ContentHash: gitInventory.SnapshotID,
		Dependencies: []runtimecontract.RuntimeFreshnessDependency{
			{Domain: runtimecontract.RuntimeResourceRepositoryState, OwnerModuleID: runtimecontract.RuntimeModuleGit, SubjectRef: "workspace_deliverable", Revision: "repository-v1"},
			{Domain: runtimecontract.RuntimeResourceWorkspaceTree, OwnerModuleID: runtimecontract.RuntimeModuleFile, SubjectRef: "workspace_deliverable", Revision: "tree-v1"},
		},
	}
	gitObservation.ObservationID = runtimecontract.StableRuntimePrerequisiteObservationID(gitObservation)
	facts := runtimecontract.RuntimeFacts{
		Prerequisites: runtimecontract.PrerequisiteState{Satisfied: []runtimecontract.RuntimePrerequisite{filePrerequisite, gitPrerequisite}},
		Resources: runtimecontract.RuntimeResourceFacts{
			OperationAdmissibilities: []runtimecontract.RuntimeOperationAdmissibility{fileInventory, gitInventory},
			PrerequisiteObservations: []runtimecontract.RuntimePrerequisiteObservation{fileObservation, gitObservation},
		},
	}
	updated, prerequisiteIDs, observationIDs, _, err := invalidatePrerequisiteObservationsForChanges(facts, []runtimecontract.RuntimeResourceChange{{
		Domain: runtimecontract.RuntimeResourceWorkspaceTarget, OwnerModuleID: runtimecontract.RuntimeModuleFile,
		SubjectRef: "main.go", BeforeRevision: "target-v1", AfterRevision: "target-v2",
	}})
	if err != nil {
		t.Fatal(err)
	}
	if len(prerequisiteIDs) != 1 || prerequisiteIDs[0] != filePrerequisite.ID || len(observationIDs) != 1 || observationIDs[0] != fileObservation.ObservationID ||
		len(updated.Resources.OperationAdmissibilities) != 1 || updated.Resources.OperationAdmissibilities[0].PrerequisiteID != gitPrerequisite.ID ||
		len(updated.Resources.PrerequisiteObservations) != 1 || updated.Resources.PrerequisiteObservations[0].PrerequisiteID != gitPrerequisite.ID ||
		len(updated.Prerequisites.Satisfied) != 1 || updated.Prerequisites.Satisfied[0].ID != gitPrerequisite.ID ||
		len(updated.Prerequisites.Pending) != 1 || updated.Prerequisites.Pending[0].ID != filePrerequisite.ID {
		t.Fatalf("File target change overwrote Git admissibility observation: %+v", updated)
	}
}

// TestThreeOwnerAdmissibilityStaleIntersection keeps the A-3M merge rule
// explicit: SM-2 retires observations by exact dependency identity, never by
// owner name, inventory order, or a workspace-wide string match. Git's bound
// capability-state observation is deliberately included because it shares the
// same repository-state dependency as the Git inventory.
func TestThreeOwnerAdmissibilityStaleIntersection(t *testing.T) {
	filePrerequisite := runtimecontract.RuntimePrerequisite{ID: "operation_admissibility:file", Kind: runtimecontract.PrerequisiteKindOperationAdmissibility, OwnerModuleID: runtimecontract.RuntimeModuleFile, RequiredCapabilities: []string{runtimecontract.StepKindFileWrite}}
	gitStatePrerequisite := runtimecontract.RuntimePrerequisite{ID: "capability_state:git", Kind: runtimecontract.PrerequisiteKindCapabilityState, OwnerModuleID: runtimecontract.RuntimeModuleGit, CapabilityStateKind: "repository_state", SubjectRef: "workspace_deliverable"}
	gitPrerequisite := runtimecontract.RuntimePrerequisite{ID: "operation_admissibility:git", Kind: runtimecontract.PrerequisiteKindOperationAdmissibility, OwnerModuleID: runtimecontract.RuntimeModuleGit, RequiredCapabilities: []string{runtimecontract.StepKindGitWrite}}
	shellPrerequisite := runtimecontract.RuntimePrerequisite{ID: "operation_admissibility:shell", Kind: runtimecontract.PrerequisiteKindOperationAdmissibility, OwnerModuleID: runtimecontract.RuntimeModuleShell, RequiredCapabilities: []string{runtimecontract.StepKindShellCommand}}
	fileInventory := runtimecontract.RuntimeOperationAdmissibility{PrerequisiteID: filePrerequisite.ID, OwnerModuleID: runtimecontract.RuntimeModuleFile, OperationKinds: []string{runtimecontract.StepKindFileWrite}, TargetRefs: []string{"source.go"}, ObservedRevision: "source-v1"}
	fileInventory.SnapshotID = runtimecontract.StableRuntimeOperationAdmissibilitySnapshotID(fileInventory)
	gitState := runtimecontract.RuntimeCapabilityStateSnapshot{RequirementID: gitStatePrerequisite.ID, OwnerModuleID: runtimecontract.RuntimeModuleGit, CapabilityStateKind: "repository_state", SubjectRef: "workspace_deliverable", SnapshotID: "git-state-v1", AcquisitionKey: "capability-state/ws/run/git/0", AcquisitionBinding: "capability-state/ws/run/git/0", ObservedRevision: "repository-v1"}
	gitInventory := runtimecontract.RuntimeOperationAdmissibility{PrerequisiteID: gitPrerequisite.ID, OwnerModuleID: runtimecontract.RuntimeModuleGit, OperationKinds: []string{runtimecontract.StepKindGitWrite}, ObservedRevision: "repository-v1", AcquisitionBinding: gitState.AcquisitionBinding}
	gitInventory.SnapshotID = runtimecontract.StableRuntimeOperationAdmissibilitySnapshotID(gitInventory)
	shellInventory := runtimecontract.RuntimeOperationAdmissibility{PrerequisiteID: shellPrerequisite.ID, OwnerModuleID: runtimecontract.RuntimeModuleShell, OperationKinds: []string{runtimecontract.StepKindShellCommand}, ObservedRevision: "shell-policy-v1"}
	shellInventory.SnapshotID = runtimecontract.StableRuntimeOperationAdmissibilitySnapshotID(shellInventory)
	fileObservation := runtimecontract.RuntimePrerequisiteObservation{PrerequisiteID: filePrerequisite.ID, Kind: filePrerequisite.Kind, OwnerModuleID: filePrerequisite.OwnerModuleID, ContentHash: fileInventory.SnapshotID, Dependencies: []runtimecontract.RuntimeFreshnessDependency{{Domain: runtimecontract.RuntimeResourceWorkspaceTarget, OwnerModuleID: runtimecontract.RuntimeModuleFile, SubjectRef: "source.go", Revision: "source-v1"}}}
	fileObservation.ObservationID = runtimecontract.StableRuntimePrerequisiteObservationID(fileObservation)
	gitStateObservation := runtimecontract.RuntimePrerequisiteObservation{PrerequisiteID: gitStatePrerequisite.ID, Kind: gitStatePrerequisite.Kind, OwnerModuleID: gitStatePrerequisite.OwnerModuleID, ContentHash: "git-state-v1", Dependencies: []runtimecontract.RuntimeFreshnessDependency{{Domain: runtimecontract.RuntimeResourceRepositoryState, OwnerModuleID: runtimecontract.RuntimeModuleGit, SubjectRef: "workspace_deliverable", Revision: "repository-v1"}}}
	gitStateObservation.ObservationID = runtimecontract.StableRuntimePrerequisiteObservationID(gitStateObservation)
	gitObservation := runtimecontract.RuntimePrerequisiteObservation{PrerequisiteID: gitPrerequisite.ID, Kind: gitPrerequisite.Kind, OwnerModuleID: gitPrerequisite.OwnerModuleID, ContentHash: gitInventory.SnapshotID, Dependencies: []runtimecontract.RuntimeFreshnessDependency{{Domain: runtimecontract.RuntimeResourceRepositoryState, OwnerModuleID: runtimecontract.RuntimeModuleGit, SubjectRef: "workspace_deliverable", Revision: "repository-v1"}}}
	gitObservation.ObservationID = runtimecontract.StableRuntimePrerequisiteObservationID(gitObservation)
	shellObservation := runtimecontract.RuntimePrerequisiteObservation{PrerequisiteID: shellPrerequisite.ID, Kind: shellPrerequisite.Kind, OwnerModuleID: shellPrerequisite.OwnerModuleID, ContentHash: shellInventory.SnapshotID, Dependencies: []runtimecontract.RuntimeFreshnessDependency{
		{Domain: runtimecontract.RuntimeResourceOwnerCatalog, OwnerModuleID: runtimecontract.RuntimeModuleShell, SubjectRef: "shell_runtime_policy", Revision: "shell-policy-v1"},
		{Domain: runtimecontract.RuntimeResourceWorkspaceTarget, OwnerModuleID: runtimecontract.RuntimeModuleFile, SubjectRef: "validation.go", Revision: "validation-v1"},
	}}
	shellObservation.ObservationID = runtimecontract.StableRuntimePrerequisiteObservationID(shellObservation)
	base := runtimecontract.RuntimeFacts{Prerequisites: runtimecontract.PrerequisiteState{Satisfied: []runtimecontract.RuntimePrerequisite{filePrerequisite, gitStatePrerequisite, gitPrerequisite, shellPrerequisite}}, Resources: runtimecontract.RuntimeResourceFacts{
		CapabilityStates:         []runtimecontract.RuntimeCapabilityStateSnapshot{gitState},
		OperationAdmissibilities: []runtimecontract.RuntimeOperationAdmissibility{fileInventory, gitInventory, shellInventory},
		PrerequisiteObservations: []runtimecontract.RuntimePrerequisiteObservation{fileObservation, gitStateObservation, gitObservation, shellObservation},
	}}

	unchanged, prerequisiteIDs, observationIDs, _, err := invalidatePrerequisiteObservationsForChanges(base, []runtimecontract.RuntimeResourceChange{{
		Domain: runtimecontract.RuntimeResourceWorkspaceTarget, OwnerModuleID: runtimecontract.RuntimeModuleFile, SubjectRef: "unrelated.go", BeforeRevision: "other-v1", AfterRevision: "other-v2",
	}})
	if err != nil || len(prerequisiteIDs) != 0 || len(observationIDs) != 0 || len(unchanged.Prerequisites.Satisfied) != 4 ||
		len(unchanged.Resources.OperationAdmissibilities) != 3 || len(unchanged.Resources.CapabilityStates) != 1 {
		t.Fatalf("unrelated three-owner change was not a no-op: facts=%+v prerequisites=%v observations=%v err=%v", unchanged, prerequisiteIDs, observationIDs, err)
	}

	for _, test := range []struct {
		name              string
		stale             runtimecontract.RuntimePrerequisiteStale
		wantPending       []string
		wantInventories   []string
		wantCapabilityGit bool
	}{
		{name: "file_target", stale: runtimecontract.RuntimePrerequisiteStale{PrerequisiteID: filePrerequisite.ID, ObservationID: fileObservation.ObservationID, Domain: runtimecontract.RuntimeResourceWorkspaceTarget, OwnerModuleID: runtimecontract.RuntimeModuleFile, SubjectRef: "source.go", ExpectedRevision: "source-v1", ObservedRevision: "source-v2", Reason: "File target changed"}, wantPending: []string{filePrerequisite.ID}, wantInventories: []string{gitPrerequisite.ID, shellPrerequisite.ID}, wantCapabilityGit: true},
		{name: "git_repository", stale: runtimecontract.RuntimePrerequisiteStale{PrerequisiteID: gitPrerequisite.ID, ObservationID: gitObservation.ObservationID, Domain: runtimecontract.RuntimeResourceRepositoryState, OwnerModuleID: runtimecontract.RuntimeModuleGit, SubjectRef: "workspace_deliverable", ExpectedRevision: "repository-v1", ObservedRevision: "repository-v2", Reason: "Git repository changed"}, wantPending: []string{gitStatePrerequisite.ID, gitPrerequisite.ID}, wantInventories: []string{filePrerequisite.ID, shellPrerequisite.ID}, wantCapabilityGit: false},
		{name: "shell_policy", stale: runtimecontract.RuntimePrerequisiteStale{PrerequisiteID: shellPrerequisite.ID, ObservationID: shellObservation.ObservationID, Domain: runtimecontract.RuntimeResourceOwnerCatalog, OwnerModuleID: runtimecontract.RuntimeModuleShell, SubjectRef: "shell_runtime_policy", ExpectedRevision: "shell-policy-v1", ObservedRevision: "shell-policy-v2", Reason: "Shell policy changed"}, wantPending: []string{shellPrerequisite.ID}, wantInventories: []string{filePrerequisite.ID, gitPrerequisite.ID}, wantCapabilityGit: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			updated, pending, _, _, err := invalidatePrerequisiteObservationsForStale(base, test.stale)
			if err != nil || !sameFreshnessStrings(pending, test.wantPending) || len(updated.Resources.OperationAdmissibilities) != len(test.wantInventories) ||
				(len(updated.Resources.CapabilityStates) == 1) != test.wantCapabilityGit {
				t.Fatalf("three-owner stale intersection mismatch: updated=%+v pending=%v err=%v", updated, pending, err)
			}
			for _, want := range test.wantInventories {
				found := false
				for _, inventory := range updated.Resources.OperationAdmissibilities {
					found = found || inventory.PrerequisiteID == want
				}
				if !found {
					t.Fatalf("three-owner stale removed unrelated inventory %q: %+v", want, updated.Resources.OperationAdmissibilities)
				}
			}
		})
	}
}

func TestOwnerCatalogChangeInvalidatesBoundFailureTargetObservation(t *testing.T) {
	catalogDependency := runtimecontract.RuntimeFreshnessDependency{
		Domain: runtimecontract.RuntimeResourceOwnerCatalog, OwnerModuleID: runtimecontract.RuntimeModuleMCP,
		SubjectRef: "mcp_server_catalog", Revision: "mcp-server-v1",
	}
	inventory := runtimecontract.RuntimeOperationAdmissibility{
		PrerequisiteID: "operation_admissibility:mcp", OwnerModuleID: runtimecontract.RuntimeModuleMCP,
		OperationKinds: []string{runtimecontract.StepKindMCPToolCall}, SelectorRefs: []string{"server-a"}, ObservedRevision: "mcp-server-v1",
	}
	inventory.SnapshotID = runtimecontract.StableRuntimeOperationAdmissibilitySnapshotID(inventory)
	prerequisite := runtimecontract.RuntimePrerequisite{
		ID: inventory.PrerequisiteID, Kind: runtimecontract.PrerequisiteKindOperationAdmissibility,
		OwnerModuleID: runtimecontract.RuntimeModuleMCP, RequiredCapabilities: []string{runtimecontract.StepKindMCPToolCall},
	}
	prerequisiteObservation := runtimecontract.RuntimePrerequisiteObservation{
		PrerequisiteID: prerequisite.ID, Kind: prerequisite.Kind, OwnerModuleID: prerequisite.OwnerModuleID, ContentHash: inventory.SnapshotID,
		Dependencies: []runtimecontract.RuntimeFreshnessDependency{catalogDependency},
	}
	prerequisiteObservation.ObservationID = runtimecontract.StableRuntimePrerequisiteObservationID(prerequisiteObservation)
	targetObservation := &runtimecontract.RuntimeFailureTargetObservation{
		OwnerModuleID: runtimecontract.RuntimeModuleMCP, SubjectRef: "server-a", TargetRole: "implementation", ObservedRevision: "mcp-server-v1", TargetRefs: []string{"implementation.go"},
		CatalogDependency: &catalogDependency,
	}
	failure := &runtimecontract.FailureFact{
		Class: runtimecontract.FailureClassBuildFailure, Signature: "mcp-failure", Message: "observed failure", TargetRefs: []string{"implementation.go"}, TargetObservation: targetObservation,
	}
	facts := runtimecontract.RuntimeFacts{
		Failure: failure,
		RepairDirective: &runtimecontract.RuntimeRepairDirective{
			ID: "repair", FocusID: "focus", Trigger: runtimecontract.RuntimeRepairTriggerRejectedValidation,
			RequiredState: runtimecontract.ConvergenceStateNeedStateChange, CurrentFailure: failure, TargetRefs: []string{"implementation.go"},
		},
		Prerequisites: runtimecontract.PrerequisiteState{Satisfied: []runtimecontract.RuntimePrerequisite{prerequisite}},
		Resources: runtimecontract.RuntimeResourceFacts{
			FailureTarget:            &runtimecontract.FailureTarget{Signature: "mcp-failure", TargetRefs: []string{"implementation.go"}, TargetObservation: targetObservation},
			OperationAdmissibilities: []runtimecontract.RuntimeOperationAdmissibility{inventory},
			PrerequisiteObservations: []runtimecontract.RuntimePrerequisiteObservation{prerequisiteObservation},
		},
	}
	updated, prerequisiteIDs, observationIDs, _, err := invalidatePrerequisiteObservationsForChanges(facts, []runtimecontract.RuntimeResourceChange{{
		Domain: runtimecontract.RuntimeResourceOwnerCatalog, OwnerModuleID: runtimecontract.RuntimeModuleMCP, SubjectRef: "mcp_server_catalog", BeforeRevision: "mcp-server-v1", AfterRevision: "mcp-server-v2",
	}})
	if err != nil {
		t.Fatal(err)
	}
	if len(prerequisiteIDs) != 1 || prerequisiteIDs[0] != prerequisite.ID || len(observationIDs) != 1 || observationIDs[0] != prerequisiteObservation.ObservationID ||
		updated.Resources.FailureTarget != nil || updated.Failure == nil || len(updated.Failure.TargetRefs) != 0 || updated.Failure.TargetObservation != nil || updated.RepairDirective != nil {
		t.Fatalf("stale owner observation was retained: facts=%+v prerequisites=%v observations=%v", updated, prerequisiteIDs, observationIDs)
	}
	if len(updated.Prerequisites.Pending) != 1 || updated.Prerequisites.Pending[0].ID != prerequisite.ID || len(updated.Resources.OperationAdmissibilities) != 0 {
		t.Fatalf("owner catalog prerequisite was not reacquired: %+v", updated)
	}
	duplicate, duplicatePrerequisites, duplicateObservations, _, err := invalidatePrerequisiteObservationsForChanges(updated, []runtimecontract.RuntimeResourceChange{{
		Domain: runtimecontract.RuntimeResourceOwnerCatalog, OwnerModuleID: runtimecontract.RuntimeModuleMCP, SubjectRef: "mcp_server_catalog", BeforeRevision: "mcp-server-v1", AfterRevision: "mcp-server-v2",
	}})
	if err != nil || len(duplicatePrerequisites) != 0 || len(duplicateObservations) != 0 || len(duplicate.Prerequisites.Pending) != 1 ||
		duplicate.Resources.FailureTarget != nil || duplicate.RepairDirective != nil {
		t.Fatalf("duplicate owner catalog invalidation was not idempotent: facts=%+v prerequisites=%v observations=%v err=%v", duplicate, duplicatePrerequisites, duplicateObservations, err)
	}
}

func TestFailureTargetObservationFreshnessRequiresExactCatalogDependency(t *testing.T) {
	exact := runtimecontract.RuntimeFreshnessDependency{
		Domain: runtimecontract.RuntimeResourceOwnerCatalog, OwnerModuleID: runtimecontract.RuntimeModuleMCP,
		SubjectRef: "owner-catalog-a", Revision: "catalog-v1",
	}
	target := runtimecontract.RuntimeFailureTargetObservation{
		OwnerModuleID: runtimecontract.RuntimeModuleMCP, SubjectRef: "operation-subject", TargetRole: "implementation",
		ObservedRevision: exact.Revision, TargetRefs: []string{"implementation.go"}, CatalogDependency: &exact,
	}
	for _, test := range []struct {
		name       string
		dependency runtimecontract.RuntimeFreshnessDependency
		want       bool
	}{
		{name: "exact identity", dependency: exact, want: true},
		{name: "different domain", dependency: runtimecontract.RuntimeFreshnessDependency{Domain: runtimecontract.RuntimeResourceRemoteResource, OwnerModuleID: exact.OwnerModuleID, SubjectRef: exact.SubjectRef, Revision: exact.Revision}},
		{name: "different owner", dependency: runtimecontract.RuntimeFreshnessDependency{Domain: exact.Domain, OwnerModuleID: runtimecontract.RuntimeModuleShell, SubjectRef: exact.SubjectRef, Revision: exact.Revision}},
		{name: "different subject", dependency: runtimecontract.RuntimeFreshnessDependency{Domain: exact.Domain, OwnerModuleID: exact.OwnerModuleID, SubjectRef: "owner-catalog-b", Revision: exact.Revision}},
		{name: "different revision", dependency: runtimecontract.RuntimeFreshnessDependency{Domain: exact.Domain, OwnerModuleID: exact.OwnerModuleID, SubjectRef: exact.SubjectRef, Revision: "catalog-v2"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			invalidated := map[string]runtimecontract.RuntimePrerequisiteObservation{
				"prerequisite": {Dependencies: []runtimecontract.RuntimeFreshnessDependency{test.dependency}},
			}
			if got := failureTargetObservationDependsOnInvalidatedOwnerRevision(target, invalidated); got != test.want {
				t.Fatalf("exact catalog dependency match = %t, want %t: target=%+v invalidated=%+v", got, test.want, target.CatalogDependency, test.dependency)
			}
		})
	}
	target.CatalogDependency = nil
	if failureTargetObservationDependsOnInvalidatedOwnerRevision(target, map[string]runtimecontract.RuntimePrerequisiteObservation{
		"prerequisite": {Dependencies: []runtimecontract.RuntimeFreshnessDependency{exact}},
	}) {
		t.Fatal("failure target without a catalog dependency was retired by owner/revision coincidence")
	}
}

func TestWorkspaceTreeChangeInvalidatesOwnerTargetSelectionOnce(t *testing.T) {
	prerequisite := runtimecontract.RuntimePrerequisite{
		ID: "target_selection:blocks/file:deliverable:file/unique_workspace_entry:::0", Kind: runtimecontract.PrerequisiteKindTargetSelection,
		OwnerModuleID: runtimecontract.RuntimeModuleFile, SubjectRef: "deliverable", TargetSelectorRef: "file/unique_workspace_entry",
	}
	selection := runtimecontract.RuntimeTargetSelection{
		PrerequisiteID: prerequisite.ID, OwnerModuleID: runtimecontract.RuntimeModuleFile, TargetRole: "deliverable", SelectorRef: "file/unique_workspace_entry",
		Disposition: runtimecontract.RuntimeTargetSelectionSelected, TargetRefs: []string{"implementation.go"}, CandidateTargetRefs: []string{"implementation.go"}, CandidateCount: 1, ObservedRevision: "tree-v1",
	}
	selection.SnapshotID = runtimecontract.StableRuntimeTargetSelectionSnapshotID(selection)
	observation := runtimecontract.RuntimePrerequisiteObservation{
		PrerequisiteID: prerequisite.ID, Kind: prerequisite.Kind, OwnerModuleID: prerequisite.OwnerModuleID, ContentHash: selection.SnapshotID,
		Dependencies: []runtimecontract.RuntimeFreshnessDependency{{Domain: runtimecontract.RuntimeResourceWorkspaceTree, OwnerModuleID: runtimecontract.RuntimeModuleFile, SubjectRef: "workspace_deliverable", Revision: "tree-v1"}},
	}
	observation.ObservationID = runtimecontract.StableRuntimePrerequisiteObservationID(observation)
	facts := runtimecontract.RuntimeFacts{
		Prerequisites: runtimecontract.PrerequisiteState{Satisfied: []runtimecontract.RuntimePrerequisite{prerequisite}},
		Resources:     runtimecontract.RuntimeResourceFacts{TargetSelection: &selection, PrerequisiteObservations: []runtimecontract.RuntimePrerequisiteObservation{observation}},
	}
	changes := []runtimecontract.RuntimeResourceChange{{Domain: runtimecontract.RuntimeResourceWorkspaceTree, OwnerModuleID: runtimecontract.RuntimeModuleFile, SubjectRef: "workspace_deliverable", BeforeRevision: "tree-v1", AfterRevision: "tree-v2"}}
	updated, prerequisiteIDs, observationIDs, _, err := invalidatePrerequisiteObservationsForChanges(facts, changes)
	if err != nil {
		t.Fatal(err)
	}
	if updated.Resources.TargetSelection != nil || len(updated.Prerequisites.Satisfied) != 0 || len(updated.Prerequisites.Pending) != 1 || updated.Prerequisites.Pending[0].ID != prerequisite.ID || len(prerequisiteIDs) != 1 || prerequisiteIDs[0] != prerequisite.ID || len(observationIDs) != 1 || observationIDs[0] != observation.ObservationID {
		t.Fatalf("target selection was not precisely invalidated: updated=%+v prerequisites=%v observations=%v", updated, prerequisiteIDs, observationIDs)
	}
	duplicate, duplicatePrerequisites, duplicateObservations, _, err := invalidatePrerequisiteObservationsForChanges(updated, changes)
	if err != nil || duplicate.Resources.TargetSelection != nil || len(duplicatePrerequisites) != 0 || len(duplicateObservations) != 0 || len(duplicate.Prerequisites.Pending) != 1 {
		t.Fatalf("duplicate target selection invalidation was not idempotent: facts=%+v prerequisites=%v observations=%v err=%v", duplicate, duplicatePrerequisites, duplicateObservations, err)
	}
}

func TestCandidateRequestRecoveryStaleTerminalClearsFramingAcrossRestartAndIsIdempotent(t *testing.T) {
	ctx := context.Background()
	aggregate := stateChangeAggregate(t)
	prerequisite, observation := addFreshFileAdmissibilityObservation(t, &aggregate)
	repository := &controllerRepository{aggregate: &aggregate}
	controller, err := NewRuntimeController(repository)
	if err != nil {
		t.Fatal(err)
	}
	_, session, err := controller.ensureCandidateRequestSession(ctx, "ws-1", "run-1", runtimecontract.RuntimeProviderDocumentOperations, "stale-framing-prefix", "manifest-v1", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := controller.markCandidateRequestSubmitted(ctx, "ws-1", "run-1", session.LogicalRequestID, 1, "physical-incomplete"); err != nil {
		t.Fatal(err)
	}
	partial := []byte(`{"operations":[`)
	framing := runtimecontract.RuntimeProviderDocumentFraming{
		Disposition: runtimecontract.RuntimeProviderDocumentIncomplete, ExpectedDocumentHash: session.ExpectedDocument.Hash,
		ResponseHash: runtimecontract.StableRuntimeProviderResponseHash(partial), ResponseBytes: int64(len(partial)),
		Code: runtimecontract.RuntimeProviderDocumentCodeIncompleteJSON, Signature: runtimecontract.RuntimeProviderDocumentSignatureIncompleteJSON,
	}
	recovery := runtimeProviderDocumentRecoveryFactForTest(t, runtimecontract.RuntimeProviderDocumentOperations, framing)
	if _, err := controller.coordinateProviderRequestRecovery(ctx, "ws-1", "run-1", session.LogicalRequestID, "physical-incomplete", recovery, runtimeProviderConfirmedBudgetSettlementForTest(t, session.LogicalRequestID, "physical-incomplete", nil)); err != nil {
		t.Fatal(err)
	}
	restarted, err := NewRuntimeController(repository)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := restarted.markCandidateRequestSubmitted(ctx, "ws-1", "run-1", session.LogicalRequestID, 2, "physical-stale"); err != nil {
		t.Fatal(err)
	}
	stale := runtimecontract.RuntimePrerequisiteStale{
		PrerequisiteID: prerequisite.ID, ObservationID: observation.ObservationID,
		Domain: runtimecontract.RuntimeResourceWorkspaceTree, OwnerModuleID: runtimecontract.RuntimeModuleFile,
		SubjectRef: "workspace_deliverable", ExpectedRevision: "tree-v1", ObservedRevision: "tree-v2", Reason: "workspace tree changed",
	}
	terminal, err := restarted.planning.invalidateCandidateRequestSessionForPrerequisiteStale(ctx, "ws-1", "run-1", session.LogicalRequestID, stale, runtimeProviderConfirmedBudgetSettlementForTest(t, session.LogicalRequestID, "physical-stale", nil))
	if err != nil {
		t.Fatal(err)
	}
	stored := terminal.CandidateRequestSessions[0]
	if stored.State != runtimecontract.RuntimeCandidateRequestSessionTerminal || stored.LastOutcome.Class != runtimecontract.RuntimeCandidateRequestOutcomePrerequisiteStale || stored.LastDocumentFraming != nil || stored.ProviderSubmitted {
		t.Fatalf("stale terminal retained incompatible document state: %+v", stored)
	}
	revision := terminal.StateRevision
	duplicate, err := restarted.planning.invalidateCandidateRequestSessionForPrerequisiteStale(ctx, "ws-1", "run-1", session.LogicalRequestID, stale)
	if err != nil || duplicate.StateRevision != revision {
		t.Fatalf("duplicate stale invalidation mutated state: revision=%d err=%v", duplicate.StateRevision, err)
	}
}

func TestCandidateRequestClosedDocumentStateRejectsStaleWithoutCAS(t *testing.T) {
	ctx := context.Background()
	aggregate := stateChangeAggregate(t)
	prerequisite, observation := addFreshFileAdmissibilityObservation(t, &aggregate)
	repository := &controllerRepository{aggregate: &aggregate}
	controller, err := NewRuntimeController(repository)
	if err != nil {
		t.Fatal(err)
	}
	_, session, err := controller.ensureCandidateRequestSession(ctx, "ws-1", "run-1", runtimecontract.RuntimeProviderDocumentOperations, "closed-stale-prefix", "manifest-v1", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := controller.markCandidateRequestSubmitted(ctx, "ws-1", "run-1", session.LogicalRequestID, 1, "physical-empty"); err != nil {
		t.Fatal(err)
	}
	framing := runtimecontract.RuntimeProviderDocumentFraming{
		Disposition: runtimecontract.RuntimeProviderDocumentEmpty, ExpectedDocumentHash: session.ExpectedDocument.Hash,
		Code: runtimecontract.RuntimeProviderDocumentCodeFinalOutputMissing, Signature: runtimecontract.RuntimeProviderDocumentSignatureOutputMissing,
	}
	recovery := runtimeProviderDocumentRecoveryFactForTest(t, runtimecontract.RuntimeProviderDocumentOperations, framing)
	if _, err := controller.planning.coordinateProviderRequestRecovery(ctx, "ws-1", "run-1", session.LogicalRequestID, "physical-empty", recovery, runtimeProviderConfirmedBudgetSettlementForTest(t, session.LogicalRequestID, "physical-empty", nil)); err != nil {
		t.Fatal(err)
	}
	saves := repository.saves
	revision := repository.aggregate.StateRevision
	stale := runtimecontract.RuntimePrerequisiteStale{
		PrerequisiteID: prerequisite.ID, ObservationID: observation.ObservationID,
		Domain: runtimecontract.RuntimeResourceWorkspaceTree, OwnerModuleID: runtimecontract.RuntimeModuleFile,
		SubjectRef: "workspace_deliverable", ExpectedRevision: "tree-v1", ObservedRevision: "tree-v2", Reason: "workspace tree changed",
	}
	if _, err := controller.planning.invalidateCandidateRequestSessionForPrerequisiteStale(ctx, "ws-1", "run-1", session.LogicalRequestID, stale); !errors.Is(err, common.ErrConflict) {
		t.Fatalf("closed conformance session stale err=%v, want conflict", err)
	}
	if repository.saves != saves || repository.aggregate.StateRevision != revision {
		t.Fatalf("closed stale result performed CAS: saves=%d revision=%d", repository.saves, repository.aggregate.StateRevision)
	}
}

func addFreshFileAdmissibilityObservation(t *testing.T, aggregate *RuntimeAggregate) (runtimecontract.RuntimePrerequisite, runtimecontract.RuntimePrerequisiteObservation) {
	t.Helper()
	aggregate.Facts.RecoveryPolicy.MaxPrerequisiteRefreshes = 2
	inventory := runtimecontract.RuntimeOperationAdmissibility{
		PrerequisiteID: "operation_admissibility:file", OwnerModuleID: runtimecontract.RuntimeModuleFile,
		OperationKinds: []string{runtimecontract.StepKindFileWrite}, TargetRefs: []string{"main.go", "other.go"}, ObservedRevision: "tree-v1",
	}
	inventory.SnapshotID = runtimecontract.StableRuntimeOperationAdmissibilitySnapshotID(inventory)
	prerequisite := runtimecontract.RuntimePrerequisite{
		ID: inventory.PrerequisiteID, Kind: runtimecontract.PrerequisiteKindOperationAdmissibility,
		OwnerModuleID: runtimecontract.RuntimeModuleFile, RequiredCapabilities: []string{runtimecontract.StepKindFileWrite},
	}
	observation := runtimecontract.RuntimePrerequisiteObservation{
		PrerequisiteID: prerequisite.ID, Kind: prerequisite.Kind, OwnerModuleID: prerequisite.OwnerModuleID, ContentHash: inventory.SnapshotID,
		Dependencies: []runtimecontract.RuntimeFreshnessDependency{{
			Domain: runtimecontract.RuntimeResourceWorkspaceTree, OwnerModuleID: runtimecontract.RuntimeModuleFile,
			SubjectRef: "workspace_deliverable", Revision: inventory.ObservedRevision,
		}},
	}
	observation.ObservationID = runtimecontract.StableRuntimePrerequisiteObservationID(observation)
	aggregate.Facts.Resources.OperationAdmissibilities = []runtimecontract.RuntimeOperationAdmissibility{inventory}
	aggregate.Facts.Resources.PrerequisiteObservations = []runtimecontract.RuntimePrerequisiteObservation{observation}
	aggregate.Facts.Prerequisites.Satisfied = []runtimecontract.RuntimePrerequisite{prerequisite}
	decision, err := ReduceRuntimeState(aggregate.Facts, nil)
	if err != nil {
		t.Fatal(err)
	}
	aggregate.Decision = decision
	return prerequisite, observation
}

func TestPrerequisiteFreshnessReceiptProvenRollbackDoesNotReviveRetiredObservation(t *testing.T) {
	const id = "target_snapshot:focus:focus-1:blocks/file:target.txt::::::::::0"
	makeObs := func(rev string, extra ...runtimecontract.RuntimeFreshnessDependency) *runtimecontract.RuntimePrerequisiteObservation {
		deps := append([]runtimecontract.RuntimeFreshnessDependency{{
			Domain: runtimecontract.RuntimeResourceWorkspaceTarget, OwnerModuleID: runtimecontract.RuntimeModuleFile,
			SubjectRef: "target.txt", Revision: rev,
		}}, extra...)
		obs := runtimecontract.RuntimePrerequisiteObservation{
			PrerequisiteID: id, Kind: runtimecontract.PrerequisiteKindTargetSnapshot,
			OwnerModuleID: runtimecontract.RuntimeModuleFile, ContentHash: "snap-" + rev,
			Dependencies: deps,
		}
		obs.ObservationID = runtimecontract.StableRuntimePrerequisiteObservationID(obs)
		return &obs
	}
	dependency := runtimecontract.RuntimeFreshnessDependency{Domain: runtimecontract.RuntimeResourceWorkspaceTarget, OwnerModuleID: runtimecontract.RuntimeModuleFile, SubjectRef: "target.txt", Revision: "A"}
	change := func(before, after string) runtimecontract.RuntimeResourceChange {
		return runtimecontract.RuntimeResourceChange{Domain: dependency.Domain, OwnerModuleID: dependency.OwnerModuleID, SubjectRef: dependency.SubjectRef, BeforeRevision: before, AfterRevision: after}
	}
	obsA := makeObs("A")
	obsB := makeObs("B")
	invalidations := []runtimecontract.RuntimePrerequisiteInvalidationRecord{
		{Signature: "z-first", PrerequisiteIDs: []string{id}, ObservationIDs: []string{obsA.ObservationID}, ResourceChanges: []runtimecontract.RuntimeResourceChange{change("A", "B")}},
		{Signature: "a-second", PrerequisiteIDs: []string{id}, ObservationIDs: []string{obsB.ObservationID}, ResourceChanges: []runtimecontract.RuntimeResourceChange{change("B", "A")}},
	}
	var receipts []runtimecontract.RuntimeOperationReceipt
	for index := range invalidations {
		r := &invalidations[index]
		r.OperationID = "op-" + strconv.Itoa(index)
		receipt := runtimecontract.RuntimeOperationReceipt{OperationID: r.OperationID, ResourceChanges: r.ResourceChanges}
		r.ReceiptHash = runtimecontract.StableRuntimeOperationReceiptHash(receipt)
		receipts = append(receipts, receipt)
	}
	invalidations = runtimecontract.NormalizeRuntimePrerequisiteInvalidations(invalidations)
	if invalidations[0].Signature != "z-first" {
		t.Fatal("persistence sorted receipt chronology by random signature")
	}

	// Receipt A -> B -> A proves target.txt is back at content hash A, so the
	// content-addressed canonical observation for A must be accepted on re-acquisition.
	if err := validatePrerequisiteResultFreshness(PrerequisiteResult{PrerequisiteID: id, Observation: obsA}, invalidations, receipts); err != nil {
		t.Fatal("canonical observation for receipt-restored after-image was rejected:", err)
	}

	// A Shell catalog may remain pending throughout a multi-operation batch.
	// The second receipt then retires only the File observations acquired in
	// between; its resource after-image is still authoritative for Shell.
	invalidations[1].PrerequisiteIDs = []string{"other-file-observation"}
	if err := validatePrerequisiteResultFreshness(PrerequisiteResult{PrerequisiteID: id, Observation: obsA}, invalidations, receipts); err != nil {
		t.Fatal("pending cross-owner prerequisite lost the latest receipt after-image:", err)
	}
	invalidations[1].PrerequisiteIDs = []string{id}

	// Unproven invalidations (missing receipts) must remain closed.
	if err := validatePrerequisiteResultFreshness(PrerequisiteResult{PrerequisiteID: id, Observation: obsA}, invalidations, nil); !errors.Is(err, common.ErrConflict) {
		t.Fatal("unproven invalidation after-image authorized freshness")
	}
	// Un-restored B must stay rejected.
	if err := validatePrerequisiteResultFreshness(PrerequisiteResult{PrerequisiteID: id, Observation: obsB}, invalidations, receipts); !errors.Is(err, common.ErrConflict) {
		t.Fatal("un-restored retired obsB was allowed")
	}
	// Non-canonical arbitrary observation IDs cannot bypass retired observation guards.
	nonCanonicalA := *obsA
	nonCanonicalA.ObservationID = "retired-A"
	invsNonCanonical := append([]runtimecontract.RuntimePrerequisiteInvalidationRecord(nil), invalidations...)
	invsNonCanonical[0].ObservationIDs = []string{"retired-A"}
	if err := validatePrerequisiteResultFreshness(PrerequisiteResult{PrerequisiteID: id, Observation: &nonCanonicalA}, invsNonCanonical, receipts); !errors.Is(err, common.ErrConflict) {
		t.Fatal("non-canonical retired observation ID was revived")
	}

	// Partial restoration across multiple dependencies (file@A restored, tree@T1 -> T2 -> T3 not restored) must stay rejected.
	treeDep := func(rev string) runtimecontract.RuntimeFreshnessDependency {
		return runtimecontract.RuntimeFreshnessDependency{Domain: runtimecontract.RuntimeResourceWorkspaceTree, OwnerModuleID: runtimecontract.RuntimeModuleFile, SubjectRef: "workspace_deliverable", Revision: rev}
	}
	multiObsA := makeObs("A", treeDep("T1"))
	multiChange := func(tBefore, tAfter string) runtimecontract.RuntimeResourceChange {
		return runtimecontract.RuntimeResourceChange{Domain: runtimecontract.RuntimeResourceWorkspaceTree, OwnerModuleID: runtimecontract.RuntimeModuleFile, SubjectRef: "workspace_deliverable", BeforeRevision: tBefore, AfterRevision: tAfter}
	}
	multiInvs := []runtimecontract.RuntimePrerequisiteInvalidationRecord{
		{Signature: "m-1", PrerequisiteIDs: []string{id}, ObservationIDs: []string{multiObsA.ObservationID}, OperationID: "op-m1", InvalidatedDependencies: []runtimecontract.RuntimeFreshnessDependency{dependency, treeDep("T1")}, ResourceChanges: []runtimecontract.RuntimeResourceChange{change("A", "B"), multiChange("T1", "T2")}},
		{Signature: "m-2", PrerequisiteIDs: []string{id}, ObservationIDs: []string{"obs-m2"}, OperationID: "op-m2", ResourceChanges: []runtimecontract.RuntimeResourceChange{change("B", "A"), multiChange("T2", "T3")}},
	}
	var multiReceipts []runtimecontract.RuntimeOperationReceipt
	for idx := range multiInvs {
		rec := runtimecontract.RuntimeOperationReceipt{OperationID: multiInvs[idx].OperationID, ResourceChanges: multiInvs[idx].ResourceChanges}
		multiInvs[idx].ReceiptHash = runtimecontract.StableRuntimeOperationReceiptHash(rec)
		multiReceipts = append(multiReceipts, rec)
	}
	if err := validatePrerequisiteResultFreshness(PrerequisiteResult{PrerequisiteID: id, Observation: multiObsA}, multiInvs, multiReceipts); !errors.Is(err, common.ErrConflict) {
		t.Fatal("partial multi-dependency restoration revived multiObsA")
	}

	// A subsequent receipt moving A -> C invalidates obsA again.
	invsAfterMove := append(append([]runtimecontract.RuntimePrerequisiteInvalidationRecord(nil), invalidations...), runtimecontract.RuntimePrerequisiteInvalidationRecord{
		Signature: "z-third", PrerequisiteIDs: []string{id}, ObservationIDs: []string{obsA.ObservationID}, OperationID: "op-2",
		ResourceChanges: []runtimecontract.RuntimeResourceChange{change("A", "C")},
	})
	receiptMove := runtimecontract.RuntimeOperationReceipt{OperationID: "op-2", ResourceChanges: invsAfterMove[2].ResourceChanges}
	invsAfterMove[2].ReceiptHash = runtimecontract.StableRuntimeOperationReceiptHash(receiptMove)
	if err := validatePrerequisiteResultFreshness(PrerequisiteResult{PrerequisiteID: id, Observation: obsA}, invsAfterMove, append(slices.Clone(receipts), receiptMove)); !errors.Is(err, common.ErrConflict) {
		t.Fatal("later receipt A -> C did not retire obsA")
	}

	// A later read-only Stale finding must still reject obsA before and after JSON restart.
	stale := runtimecontract.RuntimePrerequisiteStale{Domain: dependency.Domain, OwnerModuleID: dependency.OwnerModuleID, SubjectRef: dependency.SubjectRef, ExpectedRevision: "A", ObservedRevision: "C"}
	invsStale := append(append([]runtimecontract.RuntimePrerequisiteInvalidationRecord(nil), invalidations...), runtimecontract.RuntimePrerequisiteInvalidationRecord{Signature: "stale-later", PrerequisiteIDs: []string{id}, Stale: &stale})
	if err := validatePrerequisiteResultFreshness(PrerequisiteResult{PrerequisiteID: id, Observation: obsA}, invsStale, receipts); !errors.Is(err, common.ErrConflict) {
		t.Fatal("later stale finding ignored")
	}
	raw, err := json.Marshal(invsStale)
	if err != nil {
		t.Fatal(err)
	}
	var reopened []runtimecontract.RuntimePrerequisiteInvalidationRecord
	if err = json.Unmarshal(raw, &reopened); err != nil {
		t.Fatal(err)
	}
	if err = validatePrerequisiteResultFreshness(PrerequisiteResult{PrerequisiteID: id, Observation: obsA}, reopened, receipts); !errors.Is(err, common.ErrConflict) {
		t.Fatal("restart lost stale barrier")
	}

	// A subsequent scope_mismatch retiring obsA must still reject obsA, even if paired with InvalidatedDependencies.
	invsScope := append(append([]runtimecontract.RuntimePrerequisiteInvalidationRecord(nil), invalidations...), runtimecontract.RuntimePrerequisiteInvalidationRecord{
		Signature: "scope-later", PrerequisiteIDs: []string{id}, ObservationIDs: []string{obsA.ObservationID},
		InvalidatedDependencies: obsA.Dependencies,
		RefreshDiagnostic: &runtimecontract.RuntimeOriginalDiagnostic{
			SchemaVersion: runtimecontract.RuntimeOriginalDiagnosticSchemaCurrent,
			OwnerModuleID: runtimecontract.RuntimeModuleOrchestrator,
			OriginalClass: "semantic_catalog_focus_scope",
			OriginalCode:  "semantic_catalog_focus_scope_mismatch",
		},
	})
	if err := validatePrerequisiteResultFreshness(PrerequisiteResult{PrerequisiteID: id, Observation: obsA}, invsScope, receipts); !errors.Is(err, common.ErrConflict) {
		t.Fatal("later scope_mismatch retirement of obsA was bypassed")
	}
}

func TestTargetSnapshotReceiptProvenRollbackReacquiresCanonicalObservation(t *testing.T) {
	ctx := context.Background()
	hub := magicevent.NewHub(16)
	t.Cleanup(func() { hub.Terminate(ctx) })
	file, err := filebiz.New(hub, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := file.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { file.Teardown(ctx) })
	directory := t.TempDir()
	if err := os.WriteFile(filepath.Join(directory, "target.txt"), []byte("v1\n"), 0600); err != nil {
		t.Fatal(err)
	}
	owner := &implementationWorkRealFileFixture{
		hub:               hub,
		directory:         directory,
		maxRepeatedStates: 5,
		contentForRound: func(round int) string {
			switch round {
			case 1:
				return "v2\n"
			case 2:
				return "v3\n"
			default:
				return "v2\n"
			}
		},
	}

	// Seed real File owner + target_snapshot prerequisite on initial controller aggregate.
	_, _, initial := implementationWorkPurposeControllerWithLineage(t, []string{"target.txt"}, nil, 5)
	_, repo, a0 := owner.current(t, initial)
	snapPrereq := runtimecontract.RuntimePrerequisite{
		ID: runtimePrerequisiteID(runtimecontract.RuntimeRequirement{
			Kind:          runtimecontract.PrerequisiteKindTargetSnapshot,
			OwnerModuleID: runtimecontract.RuntimeModuleFile,
			SubjectRef:    "target.txt",
			Reason:        "target snapshot freshness across rollback",
		}),
		Kind:          runtimecontract.PrerequisiteKindTargetSnapshot,
		OwnerModuleID: runtimecontract.RuntimeModuleFile,
		SubjectRef:    "target.txt",
		Reason:        "target snapshot freshness across rollback",
	}
	respV1 := sendObservedTargetSnapshot(t, ctx, hub, a0, snapPrereq, directory)
	a0.Facts.Resources.TargetSnapshots = []runtimecontract.TargetSnapshot{respV1.Snapshot}
	a0.Facts.Resources.PrerequisiteObservations = append(a0.Facts.Resources.PrerequisiteObservations, respV1.Observation)
	a0.Facts.Prerequisites.Satisfied = append(a0.Facts.Prerequisites.Satisfied, snapPrereq)
	a0.Facts, a0.Decision, err = reduceRuntimeAggregateWithDirective(a0, a0.Facts, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := a0.Validate(); err != nil {
		t.Fatal(err)
	}
	repo.aggregate = &a0
	owner.aggregate = &a0

	findPendingTargetSnapshot := func(a RuntimeAggregate) (runtimecontract.RuntimePrerequisite, bool) {
		for _, p := range a.Facts.Prerequisites.Pending {
			if p.Kind == runtimecontract.PrerequisiteKindTargetSnapshot && p.SubjectRef == "target.txt" {
				return p, true
			}
		}
		return runtimecontract.RuntimePrerequisite{}, false
	}

	commitTargetSnapshot := func(a RuntimeAggregate, prereq runtimecontract.RuntimePrerequisite, resp fileevents.AcquireTargetSnapshotResult) (RuntimeAggregate, error) {
		res, cErr := owner.controller.ApplyInternalEvent(ctx, RuntimeInternalEvent{
			Kind:  RuntimeInternalEventPrerequisiteObserved,
			Scope: RuntimeInternalEventScope{WorkspaceID: a.Facts.WorkspaceID, RunID: a.Facts.RunID},
			Authority: &RuntimeInternalAuthorityPayload{
				PrerequisiteResults: []PrerequisiteResult{{
					PrerequisiteID: prereq.ID,
					TargetSnapshot: &resp.Snapshot,
					Observation:    &resp.Observation,
				}},
			},
		})
		if cErr != nil {
			return a, cErr
		}
		return res.Aggregate, nil
	}

	refreshRemaining := func(a RuntimeAggregate) RuntimeAggregate {
		owner.aggregate = &a
		return refreshImplementationHistoryTestOwners(t, owner, a)
	}

	// Round 1: v1 -> v2, capture and commit obsV2 for target_snapshot.
	a := implementationWorkPrivatePipeline(t, runtimecontract.RuntimeImplementationWorkPurposeEffect, []string{"target.txt"}, owner)
	snapPending1, ok := findPendingTargetSnapshot(a)
	if !ok {
		t.Fatalf("expected pending target_snapshot prerequisite after round 1, got %+v", a.Facts.Prerequisites.Pending)
	}
	respV2 := sendObservedTargetSnapshot(t, ctx, hub, a, snapPending1, directory)
	if respV2.Observation.ObservationID == respV1.Observation.ObservationID {
		t.Fatalf("expected distinct canonical observation IDs for v1 vs v2, both were %s", respV1.Observation.ObservationID)
	}
	a, err = commitTargetSnapshot(a, snapPending1, respV2)
	if err != nil {
		t.Fatalf("commit target_snapshot v2 failed: %v", err)
	}
	a = refreshRemaining(a)

	// Round 2: v2 -> v3, retires respV2.Observation.ObservationID, capture and commit obsV3.
	a = implementationWorkPrivatePipeline(t, runtimecontract.RuntimeImplementationWorkPurposeEffect, []string{"target.txt"}, owner)
	snapPending2, ok := findPendingTargetSnapshot(a)
	if !ok {
		t.Fatalf("expected pending target_snapshot prerequisite after round 2, got %+v", a.Facts.Prerequisites.Pending)
	}
	respV3 := sendObservedTargetSnapshot(t, ctx, hub, a, snapPending2, directory)
	if respV3.Observation.ObservationID == respV2.Observation.ObservationID {
		t.Fatalf("expected distinct canonical observation IDs for v2 vs v3, both were %s", respV2.Observation.ObservationID)
	}
	a, err = commitTargetSnapshot(a, snapPending2, respV3)
	if err != nil {
		t.Fatalf("commit target_snapshot v3 failed: %v", err)
	}
	a = refreshRemaining(a)

	// Round 3: v3 -> v2 (durable receipt rollback to v2), retiring obsV3 while restoring v2.
	a = implementationWorkPrivatePipeline(t, runtimecontract.RuntimeImplementationWorkPurposeEffect, []string{"target.txt"}, owner)
	snapPending3, ok := findPendingTargetSnapshot(a)
	if !ok {
		t.Fatalf("expected pending target_snapshot prerequisite after round 3, got %+v", a.Facts.Prerequisites.Pending)
	}

	hasRetiredObservation := func(obsID string) bool {
		for _, inv := range a.PrerequisiteInvalidations {
			if slices.Contains(inv.ObservationIDs, obsID) {
				return true
			}
		}
		return false
	}
	if !hasRetiredObservation(respV1.Observation.ObservationID) {
		t.Fatalf("expected %s to be retired in PrerequisiteInvalidations", respV1.Observation.ObservationID)
	}
	if !hasRetiredObservation(respV2.Observation.ObservationID) {
		t.Fatalf("expected %s to be retired in PrerequisiteInvalidations", respV2.Observation.ObservationID)
	}
	if !hasRetiredObservation(respV3.Observation.ObservationID) {
		t.Fatalf("expected %s to be retired in PrerequisiteInvalidations", respV3.Observation.ObservationID)
	}

	// Retired obsV3 and obsV1 (neither restored by Round 3 receipt) must still fail with ErrConflict.
	if _, err := commitTargetSnapshot(a, snapPending3, respV3); !errors.Is(err, common.ErrConflict) {
		t.Fatalf("retired obsV3 unexpectedly succeeded after rollback v3 -> v2: %v", err)
	}
	if _, err := commitTargetSnapshot(a, snapPending3, respV1); !errors.Is(err, common.ErrConflict) {
		t.Fatalf("retired obsV1 unexpectedly succeeded after rollback v3 -> v2: %v", err)
	}

	// Re-observing current workspace ("v2\n") via real blocks/file must emit the exact
	// canonical ObservationID retired in Round 2 and succeed via RuntimeInternalEventPrerequisiteObserved.
	reobservedV2 := sendObservedTargetSnapshot(t, ctx, hub, a, snapPending3, directory)
	if reobservedV2.Observation.ObservationID != respV2.Observation.ObservationID {
		t.Fatalf("re-observed rollback target_snapshot observation ID = %s, want %s", reobservedV2.Observation.ObservationID, respV2.Observation.ObservationID)
	}
	a, err = commitTargetSnapshot(a, snapPending3, reobservedV2)
	if err != nil {
		t.Fatalf("canonical obsV2 failed after receipt-proven rollback v3 -> v2: %v", err)
	}
	if err := a.Validate(); err != nil {
		t.Fatalf("restored aggregate failed Validate(): %v", err)
	}
	a = refreshRemaining(a)
	if len(a.Facts.Prerequisites.Pending) != 0 {
		t.Fatalf("expected all pending prerequisites satisfied after rollback refresh, got %+v", a.Facts.Prerequisites.Pending)
	}
	if len(a.Facts.Resources.TargetSnapshots) != 1 || a.Facts.Resources.TargetSnapshots[0].ContentHash != respV2.Snapshot.ContentHash {
		t.Fatalf("unexpected target snapshot after rollback refresh: %+v", a.Facts.Resources.TargetSnapshots)
	}
	if err := a.Validate(); err != nil {
		t.Fatalf("final aggregate failed Validate(): %v", err)
	}
}

func TestPrerequisiteFreshnessRecordsReceiptWhileDependentAlreadyPending(t *testing.T) {
	change := runtimecontract.RuntimeResourceChange{Domain: runtimecontract.RuntimeResourceWorkspaceTarget, OwnerModuleID: runtimecontract.RuntimeModuleFile, SubjectRef: "target.txt", BeforeRevision: "B", AfterRevision: "A"}
	receipt := runtimecontract.RuntimeOperationReceipt{OperationID: "restore", ResourceChanges: []runtimecontract.RuntimeResourceChange{change}}
	a := RuntimeAggregate{}
	changed, err := applyReceiptResourceChangeInvalidation(&a, "dispatch", receipt.OperationID, receipt)
	if err != nil || changed || len(a.PrerequisiteInvalidations) != 1 {
		t.Fatal("pending observation lost original receipt change", changed, err)
	}
	if err := a.PrerequisiteInvalidations[0].Validate(); err != nil {
		t.Fatal(err)
	}
	if changed, err = applyReceiptResourceChangeInvalidation(&a, "dispatch", receipt.OperationID, receipt); err != nil || changed || len(a.PrerequisiteInvalidations) != 1 {
		t.Fatal("duplicate receipt added chronology", changed, err)
	}
	invalidations := append([]runtimecontract.RuntimePrerequisiteInvalidationRecord{{PrerequisiteIDs: []string{"pending"}, ObservationIDs: []string{"retired"}, InvalidatedDependencies: []runtimecontract.RuntimeFreshnessDependency{{Domain: change.Domain, OwnerModuleID: change.OwnerModuleID, SubjectRef: change.SubjectRef, Revision: "A"}}}}, a.PrerequisiteInvalidations...)
	result := PrerequisiteResult{PrerequisiteID: "pending", Observation: &runtimecontract.RuntimePrerequisiteObservation{ObservationID: "fresh", Dependencies: []runtimecontract.RuntimeFreshnessDependency{{Domain: change.Domain, OwnerModuleID: change.OwnerModuleID, SubjectRef: change.SubjectRef, Revision: "A"}}}}
	if err = validatePrerequisiteResultFreshness(result, invalidations, []runtimecontract.RuntimeOperationReceipt{receipt}); err != nil {
		t.Fatal("pending prerequisite rejected trusted restored resource", err)
	}
}

func TestPrerequisiteInvalidationChronologyCannotBeRewritten(t *testing.T) {
	before := RuntimeAggregate{PrerequisiteInvalidations: []runtimecontract.RuntimePrerequisiteInvalidationRecord{{Signature: "z-first"}, {Signature: "a-second"}}}
	for _, records := range [][]runtimecontract.RuntimePrerequisiteInvalidationRecord{
		{{Signature: "a-second"}, {Signature: "z-first"}},
		{{Signature: "z-first"}},
		{{Signature: "z-first"}, {Signature: "a-second"}, {Signature: "z-first"}},
	} {
		if err := validatePrerequisiteInvalidationChronologyTransition(before, RuntimeAggregate{PrerequisiteInvalidations: records}); !errors.Is(err, common.ErrConflict) {
			t.Fatal("chronology rewrite survived transition gate", err)
		}
	}
	after := before.CloneRaw()
	after.PrerequisiteInvalidations = append(after.PrerequisiteInvalidations, runtimecontract.RuntimePrerequisiteInvalidationRecord{Signature: "b-third"})
	if err := validatePrerequisiteInvalidationChronologyTransition(before, after); err != nil {
		t.Fatal("legitimate append rejected", err)
	}
}

func TestRuntimeSemanticCatalogScopeGapDetectsMissingFocusTargetInBoundedExistingCatalog(t *testing.T) {
	prerequisite := runtimecontract.RuntimePrerequisite{
		ID: "operation_admissibility:file", Kind: runtimecontract.PrerequisiteKindOperationAdmissibility,
		OwnerModuleID: runtimecontract.RuntimeModuleFile, RequiredCapabilities: []string{runtimecontract.StepKindFileRead},
	}
	catalog := runtimecontract.RuntimeOperationAdmissibility{
		PrerequisiteID: prerequisite.ID, OwnerModuleID: prerequisite.OwnerModuleID,
		OperationKinds: []string{runtimecontract.StepKindFileRead},
		OperationVariants: []runtimecontract.RuntimeOperationAdmissibilityVariant{{
			Kind: runtimecontract.StepKindFileRead, VariantID: "read",
			AllowedTargetPolicies: []runtimecontract.RuntimeOperationTargetPolicy{
				runtimecontract.RuntimeOperationTargetPolicyExistingOwnerScope,
				runtimecontract.RuntimeOperationTargetPolicyProspectiveOwnerTarget,
			},
			SelectorRefs: []string{"file/workspace_relative_path"},
		}},
		TargetRefs:       []string{"file_01.txt", "file_02.txt"},
		SelectorRefs:     []string{"file/workspace_relative_path"},
		ObservedRevision: "tree-1",
	}
	catalog.SnapshotID = runtimecontract.StableRuntimeOperationAdmissibilitySnapshotID(catalog)
	observation := runtimecontract.RuntimePrerequisiteObservation{
		PrerequisiteID: prerequisite.ID, Kind: prerequisite.Kind, OwnerModuleID: prerequisite.OwnerModuleID,
		ContentHash: catalog.SnapshotID,
	}
	observation.ObservationID = runtimecontract.StableRuntimePrerequisiteObservationID(observation)

	aggregate := RuntimeAggregate{
		ResultFeedbackVersion: runtimecontract.RuntimeResultFeedbackVersionCurrent,
		SemanticPlanning:      runtimecontract.RuntimeSemanticPlanningLedger{Phase: runtimecontract.RuntimeSemanticPlanningRequired},
		Facts: runtimecontract.RuntimeFacts{
			Focus: runtimecontract.CoverageFocus{
				ID: "focus-tail", CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-tail"},
				TargetRefs:        []string{"file_33.txt"},
				AcceptedStepKinds: []string{runtimecontract.StepKindFileRead},
				AcceptedOperationVariants: []runtimecontract.RuntimeOperationVariantRef{{
					Kind: runtimecontract.StepKindFileRead, VariantID: "read",
				}},
			},
			Resources: runtimecontract.RuntimeResourceFacts{
				OperationAdmissibilities: []runtimecontract.RuntimeOperationAdmissibility{catalog},
				PrerequisiteObservations: []runtimecontract.RuntimePrerequisiteObservation{observation},
			},
		},
	}
	aggregate.Facts.Prerequisites.Satisfied = []runtimecontract.RuntimePrerequisite{prerequisite}

	gap, found := NextRuntimeSemanticCatalogScopeGap(aggregate)
	if !found {
		t.Fatal("expected scope gap when bounded target-enumerated catalog omits focus existing target file_33.txt")
	}
	if gap.OwnerModuleID != runtimecontract.RuntimeModuleFile || gap.PrerequisiteID != prerequisite.ID || len(gap.RequiredTargetRefs) != 1 || gap.RequiredTargetRefs[0] != "file_33.txt" {
		t.Fatalf("unexpected scope gap = %+v", gap)
	}

	covered := aggregate.CloneRaw()
	coveredCatalog := catalog
	coveredCatalog.TargetRefs = []string{"file_01.txt", "file_33.txt"}
	coveredCatalog.SnapshotID = runtimecontract.StableRuntimeOperationAdmissibilitySnapshotID(coveredCatalog)
	coveredObs := observation
	coveredObs.ContentHash = coveredCatalog.SnapshotID
	coveredObs.ObservationID = runtimecontract.StableRuntimePrerequisiteObservationID(coveredObs)
	covered.Facts.Resources.OperationAdmissibilities = []runtimecontract.RuntimeOperationAdmissibility{coveredCatalog}
	covered.Facts.Resources.PrerequisiteObservations = []runtimecontract.RuntimePrerequisiteObservation{coveredObs}
	if _, found := NextRuntimeSemanticCatalogScopeGap(covered); found {
		t.Fatal("scope gap remained after bounded catalog covered focus target")
	}

	prospective := aggregate.CloneRaw()
	prospective.Facts.Focus.TargetRefs = nil
	prospective.Facts.Focus.ProspectiveTargetRefs = []string{"new_file.txt"}
	if gap, found := NextRuntimeSemanticCatalogScopeGap(prospective); found {
		t.Fatalf("prospective focus with ProspectiveOwnerTarget selector unexpectedly reported scope gap: %+v", gap)
	}
}

func TestCommitPrerequisitesBatchWaveAndAtomicStaleRejection(t *testing.T) {
	ctx := context.Background()
	requirements := normalizeRuntimeRequirements([]runtimecontract.RuntimeRequirement{
		{
			Kind: runtimecontract.PrerequisiteKindCapability, OwnerModuleID: runtimecontract.RuntimeModuleFile,
			CapabilityClass: runtimecontract.RuntimeCapabilityClassStateChange, RequiredCapabilities: []string{runtimecontract.StepKindFileWrite},
			Reason: "need file capability",
		},
		{
			Kind: runtimecontract.PrerequisiteKindCapability, OwnerModuleID: runtimecontract.RuntimeModuleShell,
			CapabilityClass: runtimecontract.RuntimeCapabilityClassValidation, RequiredCapabilities: []string{runtimecontract.RuntimeBlockKindManagedValidationSession},
			Reason: "need shell capability",
		},
		{
			Kind: runtimecontract.PrerequisiteKindCapability, OwnerModuleID: runtimecontract.RuntimeModuleGit,
			CapabilityClass: runtimecontract.RuntimeCapabilityClassStateChange, RequiredCapabilities: []string{runtimecontract.StepKindGitWrite},
			Reason: "need git capability",
		},
		{
			Kind: runtimecontract.PrerequisiteKindManifest, OwnerModuleID: runtimecontract.RuntimeModuleFile,
			SubjectRef: "workspace_deliverable", Reason: "need manifest",
		},
	})
	idFor := func(kind runtimecontract.PrerequisiteKind, owner string) string {
		for _, r := range requirements {
			if r.Kind == kind && r.OwnerModuleID == owner {
				return runtimePrerequisiteID(r)
			}
		}
		t.Fatalf("missing requirement %s/%s", kind, owner)
		return ""
	}
	fileCapID := idFor(runtimecontract.PrerequisiteKindCapability, runtimecontract.RuntimeModuleFile)
	shellCapID := idFor(runtimecontract.PrerequisiteKindCapability, runtimecontract.RuntimeModuleShell)
	gitCapID := idFor(runtimecontract.PrerequisiteKindCapability, runtimecontract.RuntimeModuleGit)
	manifestID := idFor(runtimecontract.PrerequisiteKindManifest, runtimecontract.RuntimeModuleFile)

	facts := controllerFacts()
	facts.Capabilities = runtimecontract.RuntimeCapabilities{}
	facts.Resources.Manifest = nil

	repo := &controllerRepository{}
	controller, err := NewRuntimeController(repo)
	if err != nil {
		t.Fatal(err)
	}
	initialized, err := controller.initialize(ctx, facts, controllerDefinition(), requirements)
	if err != nil {
		t.Fatal(err)
	}
	savesBefore := repo.saves
	revBefore := initialized.StateRevision

	fileObs := runtimecontract.RuntimePrerequisiteObservation{
		PrerequisiteID: fileCapID, Kind: runtimecontract.PrerequisiteKindCapability, OwnerModuleID: runtimecontract.RuntimeModuleFile, ContentHash: "cap-file-v1",
		Dependencies: []runtimecontract.RuntimeFreshnessDependency{{Domain: runtimecontract.RuntimeResourceOwnerCatalog, OwnerModuleID: runtimecontract.RuntimeModuleFile, SubjectRef: "capability_catalog", Revision: "cap-file-v1"}},
	}
	fileObs.ObservationID = runtimecontract.StableRuntimePrerequisiteObservationID(fileObs)
	shellObs := runtimecontract.RuntimePrerequisiteObservation{
		PrerequisiteID: shellCapID, Kind: runtimecontract.PrerequisiteKindCapability, OwnerModuleID: runtimecontract.RuntimeModuleShell, ContentHash: "cap-shell-v1",
		Dependencies: []runtimecontract.RuntimeFreshnessDependency{{Domain: runtimecontract.RuntimeResourceOwnerCatalog, OwnerModuleID: runtimecontract.RuntimeModuleShell, SubjectRef: "capability_catalog", Revision: "cap-shell-v1"}},
	}
	shellObs.ObservationID = runtimecontract.StableRuntimePrerequisiteObservationID(shellObs)
	gitObs := runtimecontract.RuntimePrerequisiteObservation{
		PrerequisiteID: gitCapID, Kind: runtimecontract.PrerequisiteKindCapability, OwnerModuleID: runtimecontract.RuntimeModuleGit, ContentHash: "cap-git-v1",
		Dependencies: []runtimecontract.RuntimeFreshnessDependency{{Domain: runtimecontract.RuntimeResourceOwnerCatalog, OwnerModuleID: runtimecontract.RuntimeModuleGit, SubjectRef: "capability_catalog", Revision: "cap-git-v1"}},
	}
	gitObs.ObservationID = runtimecontract.StableRuntimePrerequisiteObservationID(gitObs)
	manifest := runtimecontract.WorkspaceManifest{Revision: "tree-wave-1", TargetRefs: []string{"target.txt"}}
	manifestObs := runtimecontract.RuntimePrerequisiteObservation{
		PrerequisiteID: manifestID, Kind: runtimecontract.PrerequisiteKindManifest, OwnerModuleID: runtimecontract.RuntimeModuleFile, ContentHash: "tree-wave-1",
		Dependencies: []runtimecontract.RuntimeFreshnessDependency{{Domain: runtimecontract.RuntimeResourceWorkspaceTree, OwnerModuleID: runtimecontract.RuntimeModuleFile, SubjectRef: "workspace_deliverable", Revision: "tree-wave-1"}},
	}
	manifestObs.ObservationID = runtimecontract.StableRuntimePrerequisiteObservationID(manifestObs)

	wave := []PrerequisiteResult{
		{PrerequisiteID: fileCapID, Capabilities: &runtimecontract.RuntimeCapabilities{StateChangeKinds: []string{runtimecontract.StepKindFileWrite}}, Observation: &fileObs},
		{PrerequisiteID: shellCapID, Capabilities: &runtimecontract.RuntimeCapabilities{ValidationKinds: []string{runtimecontract.RuntimeBlockKindManagedValidationSession}}, Observation: &shellObs},
		{PrerequisiteID: gitCapID, Capabilities: &runtimecontract.RuntimeCapabilities{StateChangeKinds: []string{runtimecontract.StepKindGitWrite}}, Observation: &gitObs},
		{PrerequisiteID: manifestID, Manifest: &manifest, Observation: &manifestObs},
	}
	committed, err := controller.ApplyInternalEvent(ctx, RuntimeInternalEvent{
		Kind:      RuntimeInternalEventPrerequisiteObserved,
		Scope:     RuntimeInternalEventScope{WorkspaceID: facts.WorkspaceID, RunID: facts.RunID},
		Authority: &RuntimeInternalAuthorityPayload{PrerequisiteResults: wave},
	})
	if err != nil {
		t.Fatalf("wave commit failed: %v", err)
	}
	if repo.saves != savesBefore+1 || committed.Aggregate.StateRevision != revBefore+1 {
		t.Fatalf("wave commit saves=%d rev=%d, want saves=%d rev=%d", repo.saves, committed.Aggregate.StateRevision, savesBefore+1, revBefore+1)
	}
	caps := committed.Aggregate.Facts.Capabilities
	if !sameFreshnessStrings(caps.StateChangeKinds, []string{runtimecontract.StepKindFileWrite, runtimecontract.StepKindGitWrite}) ||
		!sameFreshnessStrings(caps.ValidationKinds, []string{runtimecontract.RuntimeBlockKindManagedValidationSession}) {
		t.Fatalf("multi-owner capability merge lost kinds: %+v", caps)
	}
	if committed.Aggregate.Facts.Resources.Manifest == nil || committed.Aggregate.Facts.Resources.Manifest.Revision != "tree-wave-1" {
		t.Fatalf("wave manifest not committed: %+v", committed.Aggregate.Facts.Resources.Manifest)
	}
	// Duplicate replay of an already-committed wave returns error and performs 0 saves.
	savesAfterCommit := repo.saves
	if _, err := controller.ApplyInternalEvent(ctx, RuntimeInternalEvent{
		Kind:      RuntimeInternalEventPrerequisiteObserved,
		Scope:     RuntimeInternalEventScope{WorkspaceID: facts.WorkspaceID, RunID: facts.RunID},
		Authority: &RuntimeInternalAuthorityPayload{PrerequisiteResults: wave},
	}); err == nil || repo.saves != savesAfterCommit {
		t.Fatalf("duplicate wave replay err=%v saves=%d (want error and 0 extra saves)", err, repo.saves-savesAfterCommit)
	}

	// Atomic rollback: if any item in a wave is stale, the entire batch fails with 0 saves and no partial commit.
	atomicReqs := normalizeRuntimeRequirements([]runtimecontract.RuntimeRequirement{
		{Kind: runtimecontract.PrerequisiteKindManifest, OwnerModuleID: runtimecontract.RuntimeModuleFile, SubjectRef: "workspace_deliverable", Reason: "need manifest"},
		{Kind: runtimecontract.PrerequisiteKindTargetSnapshot, OwnerModuleID: runtimecontract.RuntimeModuleFile, SubjectRef: "target.txt", Reason: "need snapshot"},
	})
	atomicManifestID := runtimePrerequisiteID(atomicReqs[0])
	atomicSnapshotID := runtimePrerequisiteID(atomicReqs[1])
	if atomicReqs[0].Kind != runtimecontract.PrerequisiteKindManifest {
		atomicManifestID, atomicSnapshotID = atomicSnapshotID, atomicManifestID
	}
	atomicFacts := controllerFacts()
	atomicFacts.Resources.Manifest = nil
	atomicFacts.Resources.TargetSnapshots = nil
	staleSnap := runtimecontract.TargetSnapshot{TargetRef: "target.txt", Content: "old", ContentHash: "target-v1", ContentState: runtimecontract.SnapshotContentStateComplete}
	staleSnapObs := runtimecontract.RuntimePrerequisiteObservation{
		PrerequisiteID: atomicSnapshotID, Kind: runtimecontract.PrerequisiteKindTargetSnapshot, OwnerModuleID: runtimecontract.RuntimeModuleFile, ContentHash: "target-v1",
		Dependencies: []runtimecontract.RuntimeFreshnessDependency{{Domain: runtimecontract.RuntimeResourceWorkspaceTarget, OwnerModuleID: runtimecontract.RuntimeModuleFile, SubjectRef: "target.txt", Revision: "target-v1"}},
	}
	staleSnapObs.ObservationID = runtimecontract.StableRuntimePrerequisiteObservationID(staleSnapObs)
	atomicRepo := &controllerRepository{}
	atomicController, err := NewRuntimeController(atomicRepo)
	if err != nil {
		t.Fatal(err)
	}
	atomicInit, err := atomicController.initialize(ctx, atomicFacts, controllerDefinition(), atomicReqs)
	if err != nil {
		t.Fatal(err)
	}
	invalidation := runtimecontract.RuntimePrerequisiteInvalidationRecord{
		Signature:               "stale-target-wave-test",
		PrerequisiteIDs:         []string{atomicSnapshotID},
		ObservationIDs:          []string{staleSnapObs.ObservationID},
		InvalidatedDependencies: staleSnapObs.Dependencies,
		Stale: &runtimecontract.RuntimePrerequisiteStale{
			PrerequisiteID: atomicSnapshotID, ObservationID: staleSnapObs.ObservationID,
			Domain: runtimecontract.RuntimeResourceWorkspaceTarget, OwnerModuleID: runtimecontract.RuntimeModuleFile,
			SubjectRef: "target.txt", ExpectedRevision: "target-v1", ObservedRevision: "target-v2", Reason: "stale target snapshot",
		},
	}
	atomicInit.PrerequisiteInvalidations = []runtimecontract.RuntimePrerequisiteInvalidationRecord{invalidation}
	atomicRepo.aggregate = &atomicInit
	atomicSaves := atomicRepo.saves

	atomicManifestObs := runtimecontract.RuntimePrerequisiteObservation{
		PrerequisiteID: atomicManifestID, Kind: runtimecontract.PrerequisiteKindManifest, OwnerModuleID: runtimecontract.RuntimeModuleFile, ContentHash: "tree-atomic-1",
		Dependencies: []runtimecontract.RuntimeFreshnessDependency{{Domain: runtimecontract.RuntimeResourceWorkspaceTree, OwnerModuleID: runtimecontract.RuntimeModuleFile, SubjectRef: "workspace_deliverable", Revision: "tree-atomic-1"}},
	}
	atomicManifestObs.ObservationID = runtimecontract.StableRuntimePrerequisiteObservationID(atomicManifestObs)
	if _, err := atomicController.ApplyInternalEvent(ctx, RuntimeInternalEvent{
		Kind:  RuntimeInternalEventPrerequisiteObserved,
		Scope: RuntimeInternalEventScope{WorkspaceID: atomicFacts.WorkspaceID, RunID: atomicFacts.RunID},
		Authority: &RuntimeInternalAuthorityPayload{PrerequisiteResults: []PrerequisiteResult{
			{PrerequisiteID: atomicManifestID, Manifest: &runtimecontract.WorkspaceManifest{Revision: "tree-atomic-1", TargetRefs: []string{"target.txt"}}, Observation: &atomicManifestObs},
			{PrerequisiteID: atomicSnapshotID, TargetSnapshot: &staleSnap, Observation: &staleSnapObs},
		}},
	}); !errors.Is(err, common.ErrConflict) || atomicRepo.saves != atomicSaves || atomicRepo.aggregate.Facts.Resources.Manifest != nil {
		t.Fatalf("stale item in wave leaked partial state or skipped conflict: err=%v saves=%d manifest=%+v", err, atomicRepo.saves, atomicRepo.aggregate.Facts.Resources.Manifest)
	}
}

func TestRuntimeSemanticCatalogValidationProofScopeGapAndSuppression(t *testing.T) {
	ctx := context.Background()
	itemState := runtimecontract.RuntimeCoverageItem{
		ID: "cwi-state", SliceID: "slice-state", SourceScope: "dodItem", SourceID: "dod-state", TargetText: "state change item",
	}
	itemVal1 := runtimecontract.RuntimeCoverageItem{
		ID: "cwi-val-1", SliceID: "slice-val", SourceScope: "dodItem", SourceID: "dod-val-1", TargetText: "val item 1",
	}
	itemVal2 := runtimecontract.RuntimeCoverageItem{
		ID: "cwi-val-2", SliceID: "slice-val", SourceScope: "dodItem", SourceID: "dod-val-2", TargetText: "val item 2",
	}
	policy := runtimecontract.RuntimeImplementationWorkPolicy{
		ProtocolRef:                 runtimecontract.RuntimeImplementationWorkProtocolV1,
		OwnerModuleID:               runtimecontract.RuntimeModuleFile,
		TargetSelectorRef:           "work-scope",
		TargetSelectorOwnerRef:      "profile/work-test",
		TargetSelectorSubjectRef:    "implementation",
		TargetSelectorCandidateRefs: []string{"main.go"},
		AllowedOperations:           []runtimecontract.RuntimeOperationVariantRef{{Kind: runtimecontract.StepKindFileWrite}},
		AllowedTargetPolicies:       []runtimecontract.RuntimeOperationTargetPolicy{runtimecontract.RuntimeOperationTargetPolicyExistingOwnerScope},
		MaxRepeatedWorkStates:       2,
		MaxTargetsPerRound:          1,
		RequireFreshObservation:     true,
		RequireFreshValidation:      true,
		ProtectValidationInputs:     true,
	}
	focuses := []runtimecontract.RuntimeDefinitionFocus{
		{
			ID: "focus-state", SliceID: "slice-state", AssessmentScope: "dodItem", AssessmentID: "dod-state", AssessmentText: "state change item",
			CoverageWorkItemIDs:    []common.CoverageWorkItemID{"cwi-state"},
			RequiredEvidenceKinds:  []string{runtimecontract.EvidenceKindStateChange},
			AcceptedStepKinds:      []string{runtimecontract.StepKindFileWrite},
			EvidenceDeclarationRef: "definition/dodItem/dod-state",
		},
		{
			ID: "focus-val-1", SliceID: "slice-val", AssessmentScope: "dodItem", AssessmentID: "dod-val-1", AssessmentText: "val item 1",
			CoverageWorkItemIDs:      []common.CoverageWorkItemID{"cwi-val-1"},
			RequiredEvidenceKinds:    []string{runtimecontract.EvidenceKindValidation},
			AcceptedStepKinds:        []string{runtimecontract.RuntimeBlockKindManagedValidationSession},
			RequireClaimEvidence:     true,
			EvidenceDeclarationRef:   "definition/dodItem/dod-val-1",
			ImplementationWorkPolicy: &policy,
		},
		{
			ID: "focus-val-2", SliceID: "slice-val", AssessmentScope: "dodItem", AssessmentID: "dod-val-2", AssessmentText: "val item 2",
			CoverageWorkItemIDs:    []common.CoverageWorkItemID{"cwi-val-2"},
			RequiredEvidenceKinds:  []string{runtimecontract.EvidenceKindValidation},
			AcceptedStepKinds:      []string{runtimecontract.RuntimeBlockKindManagedValidationSession},
			RequireClaimEvidence:   true,
			EvidenceDeclarationRef: "definition/dodItem/dod-val-2",
		},
	}

	shellPrereq := runtimecontract.RuntimePrerequisite{
		ID: "operation_admissibility:shell", Kind: runtimecontract.PrerequisiteKindOperationAdmissibility,
		OwnerModuleID: runtimecontract.RuntimeModuleShell, RequiredCapabilities: []string{runtimecontract.RuntimeBlockKindManagedValidationSession},
	}
	shellCatalogForScope := func(scopeIDs ...common.CoverageWorkItemID) (runtimecontract.RuntimeOperationAdmissibility, runtimecontract.RuntimePrerequisiteObservation) {
		cat := runtimecontract.RuntimeOperationAdmissibility{
			PrerequisiteID: shellPrereq.ID, OwnerModuleID: shellPrereq.OwnerModuleID,
			OperationKinds:       []string{runtimecontract.RuntimeBlockKindManagedValidationSession},
			ValidationProofScope: &runtimecontract.RuntimeValidationProofCatalogScope{CoverageWorkItemIDs: append([]common.CoverageWorkItemID(nil), scopeIDs...)},
			ObservedRevision:     "shell-v1",
		}
		cat.SnapshotID = runtimecontract.StableRuntimeOperationAdmissibilitySnapshotID(cat)
		obs := runtimecontract.RuntimePrerequisiteObservation{
			PrerequisiteID: shellPrereq.ID, Kind: shellPrereq.Kind, OwnerModuleID: shellPrereq.OwnerModuleID, ContentHash: cat.SnapshotID,
			Dependencies: []runtimecontract.RuntimeFreshnessDependency{{
				Domain: runtimecontract.RuntimeResourceOwnerCatalog, OwnerModuleID: shellPrereq.OwnerModuleID,
				SubjectRef: "shell_runtime_policy", Revision: cat.ObservedRevision,
			}},
		}
		obs.ObservationID = runtimecontract.StableRuntimePrerequisiteObservationID(obs)
		return cat, obs
	}

	emptyCat, emptyObs := shellCatalogForScope()
	initScopedController := func(
		focus runtimecontract.CoverageFocus,
		items []runtimecontract.RuntimeCoverageItem,
		slices []runtimecontract.RuntimeAcceptanceSlice,
		defFocuses []runtimecontract.RuntimeDefinitionFocus,
		shellCat runtimecontract.RuntimeOperationAdmissibility,
		shellObs runtimecontract.RuntimePrerequisiteObservation,
	) (*RuntimeController, *controllerRepository, RuntimeAggregate) {
		t.Helper()
		facts := controllerFacts()
		facts.Capabilities.ValidationKinds = []string{runtimecontract.RuntimeBlockKindManagedValidationSession}
		facts.DefinitionSeed = runtimecontract.RuntimeDefinitionSeed{
			SchemaVersion:      runtimecontract.RuntimeDefinitionSeedSchemaCurrent,
			DefinitionRevision: facts.DefinitionRevision,
			PolicyHash:         "policy-test",
			CoverageItems:      items,
			Slices:             slices,
		}
		facts.DefinitionSeed.Hash = runtimecontract.StableRuntimeDefinitionSeedHash(facts.DefinitionSeed)
		facts.DefinitionFocuses = defFocuses
		facts.Slices = slices
		facts.Coverage = runtimecontract.InitialRuntimeCoverageFacts(items)
		facts.Focus = focus
		var remaining []runtimecontract.CoverageFocus
		for _, df := range defFocuses {
			if len(df.CoverageWorkItemIDs) == 1 && df.CoverageWorkItemIDs[0] == focus.CoverageWorkItemIDs[0] {
				continue
			}
			remaining = append(remaining, runtimecontract.CoverageFocus{
				ID:                     df.ID,
				SliceID:                df.SliceID,
				AssessmentScope:        df.AssessmentScope,
				AssessmentID:           df.AssessmentID,
				AssessmentText:         df.AssessmentText,
				CoverageWorkItemIDs:    append([]common.CoverageWorkItemID(nil), df.CoverageWorkItemIDs...),
				RequiredEvidenceKinds:  append([]string(nil), df.RequiredEvidenceKinds...),
				AcceptedStepKinds:      append([]string(nil), df.AcceptedStepKinds...),
				EvidenceDeclarationRef: df.EvidenceDeclarationRef,
			})
		}
		facts.RemainingFocuses = remaining
		facts.Activation.ExecutionContract.ProfileContracts = []runtimecontract.RuntimeProfileContract{{
			ID: "work-test",
			EvidenceRequirements: []runtimecontract.RuntimeProfileEvidenceRequirement{{
				ID:                       "dod-val-1",
				Scope:                    "dodItem",
				RequiredEvidenceKinds:    []string{runtimecontract.EvidenceKindValidation},
				AcceptedStepKinds:        []string{runtimecontract.RuntimeBlockKindManagedValidationSession},
				ImplementationWorkPolicy: &policy,
			}},
		}}

		fileCat, filePrereq, fileObs := semanticPlanningCatalogFixture()
		fileCat.SelectorRefs = []string{"work-scope"}
		fileCat.TargetRefs = []string{"main.go"}
		fileCat.SnapshotID = runtimecontract.StableRuntimeOperationAdmissibilitySnapshotID(fileCat)
		fileObs.ContentHash = fileCat.SnapshotID
		fileObs.ObservationID = runtimecontract.StableRuntimePrerequisiteObservationID(fileObs)
		manifest := runtimecontract.WorkspaceManifest{Revision: fileCat.ObservedRevision, TargetRefs: []string{"main.go"}}
		manifestObs := runtimecontract.RuntimePrerequisiteObservation{
			PrerequisiteID: "work-manifest", Kind: runtimecontract.PrerequisiteKindManifest, OwnerModuleID: runtimecontract.RuntimeModuleFile,
			ContentHash: manifest.Revision, Dependencies: []runtimecontract.RuntimeFreshnessDependency{{
				Domain: runtimecontract.RuntimeResourceWorkspaceTree, OwnerModuleID: runtimecontract.RuntimeModuleFile,
				SubjectRef: "workspace_deliverable", Revision: manifest.Revision,
			}},
		}
		manifestObs.ObservationID = runtimecontract.StableRuntimePrerequisiteObservationID(manifestObs)
		facts.Resources.Manifest = &manifest
		facts.Resources.OperationAdmissibilities = []runtimecontract.RuntimeOperationAdmissibility{fileCat, shellCat}
		facts.Resources.PrerequisiteObservations = []runtimecontract.RuntimePrerequisiteObservation{fileObs, shellObs, manifestObs}
		facts.Prerequisites.Satisfied = []runtimecontract.RuntimePrerequisite{
			filePrereq,
			shellPrereq,
			{ID: manifestObs.PrerequisiteID, Kind: manifestObs.Kind, OwnerModuleID: manifestObs.OwnerModuleID},
		}
		runtimeTestSealCurrentPolicies(&facts)

		definition := controllerDefinition()
		definition.CapabilityContract = append(definition.CapabilityContract, runtimecontract.RuntimeBlockKindManagedValidationSession)
		repo := &controllerRepository{}
		controller, err := NewRuntimeController(repo)
		if err != nil {
			t.Fatal(err)
		}
		aggregate, err := controller.initialize(ctx, facts, definition, nil)
		if err != nil {
			t.Fatal(err)
		}
		return controller, repo, aggregate
	}

	// 1. State-change-only focus produces 0 validation requirements and no scope gap loop.
	_, _, stateAgg := initScopedController(
		runtimecontract.CoverageFocus{
			ID: "focus-state", SliceID: "slice-state", AssessmentScope: "dodItem", AssessmentID: "dod-state", AssessmentText: "state change item",
			CoverageWorkItemIDs:   []common.CoverageWorkItemID{"cwi-state"},
			RequiredEvidenceKinds: []string{runtimecontract.EvidenceKindStateChange},
		},
		[]runtimecontract.RuntimeCoverageItem{itemState, itemVal1, itemVal2},
		[]runtimecontract.RuntimeAcceptanceSlice{
			{ID: "slice-state", CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-state"}},
			{ID: "slice-val", CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-val-1", "cwi-val-2"}},
		},
		focuses,
		emptyCat,
		emptyObs,
	)
	if items := RuntimeValidationCatalogScopeCoverageItems(stateAgg); len(items) != 1 || items[0].ID != "cwi-state" {
		t.Fatalf("state-change focus scoped items = %+v", items)
	}
	if gap, found := NextRuntimeSemanticCatalogScopeGap(stateAgg); found {
		t.Fatalf("state-change focus triggered unexpected validation scope gap: %+v", gap)
	}

	// 2. Focusing on cwi-val-1 with empty Shell scope detects validation scope gap, blocks ScopePreview reservation, and invalidates zero-budget.
	valCtrl, valRepo, valAgg := initScopedController(
		runtimecontract.CoverageFocus{
			ID: "focus-val-1", SliceID: "slice-val", AssessmentScope: "dodItem", AssessmentID: "dod-val-1", AssessmentText: "val item 1",
			CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-val-1"}, RequiredEvidenceKinds: []string{runtimecontract.EvidenceKindValidation},
			AcceptedStepKinds: []string{runtimecontract.RuntimeBlockKindManagedValidationSession},
		},
		[]runtimecontract.RuntimeCoverageItem{itemVal1, itemVal2},
		[]runtimecontract.RuntimeAcceptanceSlice{{ID: "slice-val", CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-val-1", "cwi-val-2"}}},
		focuses[1:],
		emptyCat,
		emptyObs,
	)
	if req, err := NextRuntimeImplementationWorkScopeRequest(valAgg); err != nil || req != nil {
		t.Fatalf("expected NextRuntimeImplementationWorkScopeRequest to defer while validation scope gap pending: req=%+v err=%v", req, err)
	}
	gap, found := NextRuntimeSemanticCatalogScopeGap(valAgg)
	if !found || !sameCoverageIDs(gap.RequiredValidationCoverageIDs, []common.CoverageWorkItemID{"cwi-val-1"}) {
		t.Fatalf("expected validation scope gap for cwi-val-1 purpose scope, got found=%t gap=%+v", found, gap)
	}
	savesBeforeInvalidation := valRepo.saves
	invalidated, err := valCtrl.ApplyInternalEvent(ctx, RuntimeInternalEvent{
		Kind:      RuntimeInternalEventSemanticCatalogScopeInvalidated,
		Scope:     RuntimeInternalEventScope{WorkspaceID: valAgg.Facts.WorkspaceID, RunID: valAgg.Facts.RunID},
		Authority: &RuntimeInternalAuthorityPayload{SemanticCatalogScopeGap: &gap},
	})
	if err != nil {
		t.Fatalf("invalidate validation scope gap failed: %v", err)
	}
	if valRepo.saves != savesBeforeInvalidation+1 || invalidated.Aggregate.Facts.Recovery.PrerequisiteRefreshes != 0 {
		t.Fatalf("validation scope gap invalidation unexpected saves=%d refreshes=%d", valRepo.saves, invalidated.Aggregate.Facts.Recovery.PrerequisiteRefreshes)
	}
	if runtimeTestOperationAdmissibilityPresent(invalidated.Aggregate.Facts.Resources.OperationAdmissibilities, shellPrereq.ID) ||
		!runtimeTestPrerequisitePresent(invalidated.Aggregate.Facts.Prerequisites.Pending, shellPrereq.ID) {
		t.Fatalf("validation scope gap did not move shell catalog back to pending: satisf=%+v pending=%+v", invalidated.Aggregate.Facts.Resources.OperationAdmissibilities, invalidated.Aggregate.Facts.Prerequisites.Pending)
	}

	// 3. Superset [cwi-val-1, cwi-val-2] clears gap; later narrowing to ScopePreview [cwi-val-1] triggers NO redundant refresh.
	bothCat, bothObs := shellCatalogForScope("cwi-val-1", "cwi-val-2")
	_, _, narrowed := initScopedController(
		valAgg.Facts.Focus,
		[]runtimecontract.RuntimeCoverageItem{itemVal1, itemVal2},
		[]runtimecontract.RuntimeAcceptanceSlice{{ID: "slice-val", CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-val-1", "cwi-val-2"}}},
		focuses[1:],
		bothCat,
		bothObs,
	)
	narrowed.ImplementationWork.ScopePreview = &runtimecontract.RuntimeImplementationWorkScopePreview{
		Request: runtimecontract.RuntimeImplementationWorkScopeRequest{CoverageWorkItemID: "cwi-val-1"},
	}
	if ids := RuntimeValidationCatalogScopeCoverageIDs(narrowed); len(ids) != 1 || ids[0] != "cwi-val-1" {
		t.Fatalf("ScopePreview failed to narrow validation catalog scope: %+v", ids)
	}
	if gap2, found2 := NextRuntimeSemanticCatalogScopeGap(narrowed); found2 {
		t.Fatalf("superset catalog covering narrowed CWI triggered redundant refresh: %+v", gap2)
	}

	// 4. Advancing to focus-val-2 with only [cwi-val-1] acquired detects validation scope gap for frontier including cwi-val-2.
	onlyOneCat, onlyOneObs := shellCatalogForScope("cwi-val-1")
	_, _, needTwo := initScopedController(
		runtimecontract.CoverageFocus{
			ID: "focus-val-2", SliceID: "slice-val", AssessmentScope: "dodItem", AssessmentID: "dod-val-2", AssessmentText: "val item 2",
			CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-val-2"}, RequiredEvidenceKinds: []string{runtimecontract.EvidenceKindValidation},
			AcceptedStepKinds: []string{runtimecontract.RuntimeBlockKindManagedValidationSession},
		},
		[]runtimecontract.RuntimeCoverageItem{itemVal1, itemVal2},
		[]runtimecontract.RuntimeAcceptanceSlice{{ID: "slice-val", CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-val-1", "cwi-val-2"}}},
		focuses[1:],
		onlyOneCat,
		onlyOneObs,
	)
	if gap3, found3 := NextRuntimeSemanticCatalogScopeGap(needTwo); !found3 || !coverageIDsSubset([]common.CoverageWorkItemID{"cwi-val-2"}, gap3.RequiredValidationCoverageIDs) {
		t.Fatalf("focus advance to cwi-val-2 missed validation scope gap: found=%t gap=%+v", found3, gap3)
	}

	// 5. Resumed bound focus (RuntimeSemanticPlanningSealed) detects a validation scope gap when Shell catalog omitted its CWI, commits zero-budget with EvidenceRevision idempotency, and clears once covered.
	itemVal2WithPrereq := itemVal2
	itemVal2WithPrereq.PrerequisiteCoverageWorkItemIDs = []common.CoverageWorkItemID{"cwi-val-1"}
	resumedFacts := controllerFacts()
	resumedFacts.Capabilities.ValidationKinds = []string{runtimecontract.RuntimeBlockKindManagedValidationSession}
	resumedFacts.Slices = []runtimecontract.RuntimeAcceptanceSlice{{ID: "slice-val", CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-val-1", "cwi-val-2"}}}
	resumedFacts.DefinitionSeed = runtimecontract.RuntimeDefinitionSeed{
		SchemaVersion:      runtimecontract.RuntimeDefinitionSeedSchemaCurrent,
		DefinitionRevision: resumedFacts.DefinitionRevision,
		PolicyHash:         "policy-test",
		CoverageItems:      []runtimecontract.RuntimeCoverageItem{itemVal1, itemVal2WithPrereq},
		Slices:             resumedFacts.Slices,
	}
	resumedFacts.DefinitionSeed.Hash = runtimecontract.StableRuntimeDefinitionSeedHash(resumedFacts.DefinitionSeed)
	resumedFacts.Coverage = runtimecontract.InitialRuntimeCoverageFacts([]runtimecontract.RuntimeCoverageItem{itemVal1, itemVal2WithPrereq})
	resumedFacts.Focus = runtimecontract.CoverageFocus{
		ID: "focus-val-1", SliceID: "slice-val", AssessmentScope: "dodItem", AssessmentID: "dod-val-1", AssessmentText: "val item 1",
		CoverageWorkItemIDs:   []common.CoverageWorkItemID{"cwi-val-1"},
		RequiredEvidenceKinds: []string{runtimecontract.EvidenceKindValidation},
		AcceptedStepKinds:     []string{runtimecontract.RuntimeBlockKindManagedValidationSession},
		TargetRefs:            []string{"target.txt"},
		RequireClaimEvidence:  true,
	}
	resumedFacts.RemainingFocuses = []runtimecontract.CoverageFocus{{
		ID: "focus-val-2", SliceID: "slice-val", AssessmentScope: "dodItem", AssessmentID: "dod-val-2", AssessmentText: "val item 2",
		CoverageWorkItemIDs:   []common.CoverageWorkItemID{"cwi-val-2"},
		RequiredEvidenceKinds: []string{runtimecontract.EvidenceKindValidation},
		AcceptedStepKinds:     []string{runtimecontract.RuntimeBlockKindManagedValidationSession},
		TargetRefs:            []string{"target.txt"},
		RequireClaimEvidence:  true,
	}}
	resumedFacts = runtimeFactsWithManagedValidationRecipe(resumedFacts)
	resumedDef := controllerDefinition()
	resumedDef.CapabilityContract = append(resumedDef.CapabilityContract, runtimecontract.RuntimeBlockKindManagedValidationSession)
	resumedRepo := &controllerRepository{}
	resumedCtrl, err := NewRuntimeController(resumedRepo)
	if err != nil {
		t.Fatal(err)
	}
	sealedAgg := runtimeTestInitializeAndSealSemanticContract(t, ctx, resumedCtrl, resumedFacts, resumedDef, nil)
	rewriteShellScope := func(agg *RuntimeAggregate, scope *runtimecontract.RuntimeValidationProofCatalogScope, clearProof bool) {
		for i := range agg.Facts.Resources.OperationAdmissibilities {
			cat := &agg.Facts.Resources.OperationAdmissibilities[i]
			if cat.OwnerModuleID != runtimecontract.RuntimeModuleShell ||
				!runtimeStringsContain(cat.OperationKinds, runtimecontract.RuntimeBlockKindManagedValidationSession) {
				continue
			}
			if clearProof {
				for j := range cat.ValidationSurfaces {
					s := &cat.ValidationSurfaces[j]
					s.ProofRequirementBindings = nil
					s.ProofRequirementPreparations = nil
					s.PreparationContentContracts = nil
					s.ProofRequirementUnavailabilities = nil
					s.CheckRefs = nil
					s.GenerationContext = nil
					s.ProofApplicability = runtimecontract.RuntimeValidationProofNotDeclared
				}
				cat.ValidationRecipeRefs = nil
				cat.ValidationRecipes = nil
			}
			cat.ValidationProofScope = scope.Clone()
			cat.SnapshotID = runtimecontract.StableRuntimeOperationAdmissibilitySnapshotID(*cat)
			for j := range agg.Facts.Resources.PrerequisiteObservations {
				obs := &agg.Facts.Resources.PrerequisiteObservations[j]
				if obs.Kind == runtimecontract.PrerequisiteKindOperationAdmissibility && obs.PrerequisiteID == cat.PrerequisiteID {
					obs.ContentHash = cat.SnapshotID
					obs.ObservationID = runtimecontract.StableRuntimePrerequisiteObservationID(*obs)
				}
			}
		}
	}
	resumedAgg := sealedAgg.CloneRaw()
	rewriteShellScope(&resumedAgg, &runtimecontract.RuntimeValidationProofCatalogScope{}, true)
	if err := resumedAgg.Validate(); err != nil {
		t.Fatalf("sealed resumed validation scope fixture invalid: %v", err)
	}
	expectedEvidenceRev := resumedAgg.Facts.EvidenceRevision
	resumedAggCopy := resumedAgg.CloneRaw()
	resumedRepo.aggregate = &resumedAggCopy
	sealedGap, sealedFound := NextRuntimeSemanticCatalogScopeGap(resumedAgg)
	if !sealedFound || sealedGap.EvidenceRevision != expectedEvidenceRev || !sameCoverageIDs(sealedGap.RequiredValidationCoverageIDs, []common.CoverageWorkItemID{"cwi-val-1"}) {
		t.Fatalf("resumed bound focus missed validation scope gap: found=%t gap=%+v", sealedFound, sealedGap)
	}
	resumedNextEvidenceAgg := resumedAgg.CloneRaw()
	resumedNextEvidenceAgg.Facts.EvidenceRevision = "runtime-evidence-00000000000000000001"
	resumedNextGap, resumedNextFound := NextRuntimeSemanticCatalogScopeGap(resumedNextEvidenceAgg)
	if !resumedNextFound || runtimeSemanticCatalogScopeGapSignature(resumedNextGap) == runtimeSemanticCatalogScopeGapSignature(sealedGap) {
		t.Fatalf("expected distinct validation scope gap signature across EvidenceRevision advance: prev=%+v next=%+v", sealedGap, resumedNextGap)
	}
	resumedBeforeSaves := resumedRepo.saves
	resumedInv, err := resumedCtrl.ApplyInternalEvent(ctx, RuntimeInternalEvent{
		Kind:      RuntimeInternalEventSemanticCatalogScopeInvalidated,
		Scope:     RuntimeInternalEventScope{WorkspaceID: resumedAgg.Facts.WorkspaceID, RunID: resumedAgg.Facts.RunID},
		Authority: &RuntimeInternalAuthorityPayload{SemanticCatalogScopeGap: &sealedGap},
	})
	if err != nil {
		t.Fatalf("invalidate resumed validation scope gap failed: %v", err)
	}
	if resumedRepo.saves != resumedBeforeSaves+1 || resumedInv.Aggregate.Facts.Recovery.PrerequisiteRefreshes != 0 {
		t.Fatalf("resumed validation scope gap unexpected saves=%d refreshes=%d", resumedRepo.saves, resumedInv.Aggregate.Facts.Recovery.PrerequisiteRefreshes)
	}
	dupInv, err := resumedCtrl.ApplyInternalEvent(ctx, RuntimeInternalEvent{
		Kind:      RuntimeInternalEventSemanticCatalogScopeInvalidated,
		Scope:     RuntimeInternalEventScope{WorkspaceID: resumedAgg.Facts.WorkspaceID, RunID: resumedAgg.Facts.RunID},
		Authority: &RuntimeInternalAuthorityPayload{SemanticCatalogScopeGap: &sealedGap},
	})
	if err != nil || resumedRepo.saves != resumedBeforeSaves+1 || !reflect.DeepEqual(dupInv.Aggregate, resumedInv.Aggregate) {
		t.Fatalf("duplicate resumed validation scope gap invalidation not idempotent: err=%v saves=%d", err, resumedRepo.saves)
	}
	resumedCovered := sealedAgg.CloneRaw()
	rewriteShellScope(&resumedCovered, &runtimecontract.RuntimeValidationProofCatalogScope{CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-val-1"}}, false)
	if gapCovered, foundCovered := NextRuntimeSemanticCatalogScopeGap(resumedCovered); foundCovered {
		t.Fatalf("covered resumed bound focus reported unexpected scope gap: %+v", gapCovered)
	}

	// 6. SM-2 target_grounding_unresolved while waiting for semantic re-drive STILL triggers validation proof scope refresh,
	// whereas a genuine terminal suppresses the gap.
	redriveAgg := valAgg.CloneRaw()
	redriveAgg.SemanticPlanning.Phase = runtimecontract.RuntimeSemanticPlanningRequired
	redriveAgg.Decision.State = runtimecontract.ConvergenceStateFailed
	redriveAgg.Decision.Terminal = &runtimecontract.RuntimeTerminalDecision{
		Code:    "target_grounding_unresolved",
		Summary: "unbound focus waits for semantic planning",
	}
	if !TargetGroundingTerminalSemanticReDrivePending(redriveAgg) {
		t.Fatal("expected target_grounding_unresolved aggregate to report semantic re-drive pending")
	}
	if redriveGap, redriveFound := NextRuntimeSemanticCatalogScopeGap(redriveAgg); !redriveFound || !sameCoverageIDs(redriveGap.RequiredValidationCoverageIDs, []common.CoverageWorkItemID{"cwi-val-1"}) {
		t.Fatalf("terminal semantic re-drive focus missed validation scope gap: found=%t gap=%+v", redriveFound, redriveGap)
	}
	realFailed := redriveAgg.CloneRaw()
	realFailed.Decision.Terminal = &runtimecontract.RuntimeTerminalDecision{
		Code:    "semantic_contract_failed",
		Summary: "genuine terminal failure",
	}
	if unexpectedGap, foundRealFailed := NextRuntimeSemanticCatalogScopeGap(realFailed); foundRealFailed {
		t.Fatalf("genuine failed terminal reported unexpected scope gap: %+v", unexpectedGap)
	}
	realComplete := redriveAgg.CloneRaw()
	realComplete.Decision.State = runtimecontract.ConvergenceStateComplete
	realComplete.Decision.Terminal = &runtimecontract.RuntimeTerminalDecision{
		Code:    "complete",
		Summary: "completed",
	}
	if unexpectedGap, foundComplete := NextRuntimeSemanticCatalogScopeGap(realComplete); foundComplete {
		t.Fatalf("complete terminal reported unexpected scope gap: %+v", unexpectedGap)
	}
}

func TestPrerequisiteFreshnessAllowsSupersededScopeSwitchReuseWhileKeepingRealRetirements(t *testing.T) {
	prereqID := "operation_admissibility:global::blocks/shell:::::::::validation/managed_session::0"
	scopeDiag := func(focusID, sig string) *runtimecontract.RuntimeOriginalDiagnostic {
		return &runtimecontract.RuntimeOriginalDiagnostic{
			SchemaVersion:    runtimecontract.RuntimeOriginalDiagnosticSchemaCurrent,
			OwnerModuleID:    runtimecontract.RuntimeModuleOrchestrator,
			OriginalClass:    "semantic_catalog_focus_scope",
			OriginalCode:     "semantic_catalog_focus_scope_mismatch",
			OriginalMessage:  "owner catalog validation proof scope does not cover the current semantic focus",
			Signature:        sig,
			ExpectedRevision: "snap-" + focusID,
			ObservedRevision: focusID,
		}
	}
	dep := runtimecontract.RuntimeFreshnessDependency{
		Domain: runtimecontract.RuntimeResourceWorkspaceTree, OwnerModuleID: runtimecontract.RuntimeModuleFile,
		SubjectRef: "tree", Revision: "tree-1",
	}
	invalidations := []runtimecontract.RuntimePrerequisiteInvalidationRecord{
		{
			Signature: "scope-1", PrerequisiteIDs: []string{prereqID}, ObservationIDs: []string{"obs_A"},
			RefreshDiagnostic: scopeDiag("focus-2", "scope-1"),
		},
		{
			Signature: "scope-2", PrerequisiteIDs: []string{prereqID}, ObservationIDs: []string{"obs_B"},
			RefreshDiagnostic: scopeDiag("focus-1", "scope-2"),
		},
	}
	reuseA := PrerequisiteResult{
		PrerequisiteID: prereqID,
		Observation:    &runtimecontract.RuntimePrerequisiteObservation{ObservationID: "obs_A", Dependencies: []runtimecontract.RuntimeFreshnessDependency{dep}},
	}
	if err := validatePrerequisiteResultFreshness(reuseA, invalidations, nil); err != nil {
		t.Fatalf("returning to obs_A after later scope switch on unchanged tree failed: %v", err)
	}
	reuseB := PrerequisiteResult{
		PrerequisiteID: prereqID,
		Observation:    &runtimecontract.RuntimePrerequisiteObservation{ObservationID: "obs_B", Dependencies: []runtimecontract.RuntimeFreshnessDependency{dep}},
	}
	if err := validatePrerequisiteResultFreshness(reuseB, invalidations, nil); !errors.Is(err, common.ErrConflict) {
		t.Fatalf("immediate reuse of retired latest scope-switch obs_B was allowed: %v", err)
	}
	staleRetired := append(append([]runtimecontract.RuntimePrerequisiteInvalidationRecord(nil), invalidations...), runtimecontract.RuntimePrerequisiteInvalidationRecord{
		Signature: "stale-A", PrerequisiteIDs: []string{prereqID}, ObservationIDs: []string{"obs_A"},
		Stale: &runtimecontract.RuntimePrerequisiteStale{Domain: dep.Domain, OwnerModuleID: dep.OwnerModuleID, SubjectRef: dep.SubjectRef, ExpectedRevision: "tree-old", ObservedRevision: "tree-1"},
	})
	if err := validatePrerequisiteResultFreshness(reuseA, staleRetired, nil); !errors.Is(err, common.ErrConflict) {
		t.Fatalf("non-scope stale retirement of obs_A was bypassed: %v", err)
	}
	receiptRetired := []runtimecontract.RuntimePrerequisiteInvalidationRecord{
		{
			Signature: "receipt-A", PrerequisiteIDs: []string{prereqID}, ObservationIDs: []string{"obs_A"},
			OperationID: "op-1", ReceiptHash: "receipt-hash-1",
			InvalidatedDependencies: []runtimecontract.RuntimeFreshnessDependency{dep},
		},
		invalidations[1],
	}
	if err := validatePrerequisiteResultFreshness(reuseA, receiptRetired, nil); !errors.Is(err, common.ErrConflict) {
		t.Fatalf("receipt retirement of obs_A was bypassed by later scope switch: %v", err)
	}
}
