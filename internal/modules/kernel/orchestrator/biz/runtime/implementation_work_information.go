package runtime

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"reflect"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/muidea/workorch/internal/pkg/common"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

func runtimeImplementationWorkInfoSubject(ledger runtimecontract.RuntimeSemanticPlanningLedger) (common.CoverageWorkItemID, *runtimecontract.RuntimeImplementationIntent, bool) {
	if ledger.Phase != runtimecontract.RuntimeSemanticPlanningOrderAccepted ||
		ledger.Manifest == nil ||
		len(ledger.Manifest.ProofObligations) != 1 ||
		ledger.Manifest.ProofObligations[0].ImplementationWork == nil ||
		!ledger.Manifest.ProofObligations[0].ImplementationWork.PurposeChoiceOnly ||
		ledger.CoverageOrderDocument == nil ||
		ledger.CoverageOrderDocument.ImplementationPurpose != runtimecontract.RuntimeImplementationWorkPurposeInconclusive ||
		ledger.CoverageOrderDocument.ImplementationIntent == nil ||
		ledger.CoverageOrderDocument.ImplementationIntent.Uncertainty == nil ||
		ledger.CoverageOrderDocument.ImplementationIntent.Uncertainty.Kind != runtimecontract.RuntimeImplementationSemanticInformationMissing {
		return "", nil, false
	}
	return ledger.Manifest.ProofObligations[0].CoverageWorkItemID, ledger.CoverageOrderDocument.ImplementationIntent, true
}

func runtimeImplementationWorkInfoRef(a RuntimeAggregate, ledger runtimecontract.RuntimeSemanticPlanningLedger) string {
	cwi, _, ok := runtimeImplementationWorkInfoSubject(ledger)
	if !ok {
		return ""
	}
	identity := fmt.Sprintf("%s\x00%s\x00%s\x00%s\x00%s\x00%s\x00%s\x00%s",
		a.Facts.WorkspaceID, a.Facts.RunID, a.Definition.Revision, a.Definition.StartupInputHash,
		cwi, ledger.Manifest.Hash, ledger.LogicalRequestID, ledger.DocumentHash)
	sum := sha256.Sum256([]byte(identity))
	return fmt.Sprintf("implementation-work-info/%s/%x", cwi, sum[:12])
}

func countImplementationWorkInformationResolutions(a RuntimeAggregate, cwi common.CoverageWorkItemID) int {
	count := 0
	for _, history := range a.SemanticPlanning.AllHistory() {
		if history.Reason != runtimecontract.RuntimeSemanticPlanningRetirementImplementationWorkInformation {
			continue
		}
		historyCWI, _, ok := runtimeImplementationWorkInfoSubject(history.Snapshot)
		if ok && historyCWI == cwi {
			count++
		}
	}
	return count
}

func runtimeImplementationWorkInfoBudgetAvailable(a RuntimeAggregate, cwi common.CoverageWorkItemID) bool {
	return countImplementationWorkInformationResolutions(a, cwi) < runtimecontract.MaxImplementationWorkInformationResolutionsPerCWI
}

func runtimeImplementationWorkInfoDependency(a RuntimeAggregate, ledger runtimecontract.RuntimeSemanticPlanningLedger) runtimecontract.ExternalDependency {
	cwi, intent, ok := runtimeImplementationWorkInfoSubject(ledger)
	if !ok {
		return runtimecontract.ExternalDependency{}
	}
	var question strings.Builder
	question.WriteString("Provide bounded factual clarification for this blocked work stage. Original Goal/DoD, permissions and budgets remain unchanged; this ticket cannot modify criteria or grant completion credit.")
	fmt.Fprintf(&question, "\nCWI %s", cwi)
	if len(intent.Uncertainty.TargetRefs) > 0 {
		fmt.Fprintf(&question, "; targets %s", strings.Join(intent.Uncertainty.TargetRefs, ", "))
	}
	stage := "implementation_work"
	repeatedStates := 0
	if ledger.Manifest != nil && len(ledger.Manifest.ProofObligations) == 1 && ledger.Manifest.ProofObligations[0].ImplementationWork != nil {
		work := ledger.Manifest.ProofObligations[0].ImplementationWork
		repeatedStates = work.RepeatedWorkStates
		if work.Scope.Request.InputRevision != nil {
			stage = "input_revision"
		}
	}
	completedRounds, distinctStates := summarizeImplementationWorkFacts(a, cwi)
	fmt.Fprintf(&question, "; stage=%s; completedRounds=%d; distinctStates=%d; repeatedStates=%d",
		stage, completedRounds, distinctStates, repeatedStates)
	if reason := strings.TrimSpace(intent.Reason); reason != "" {
		fmt.Fprintf(&question, "; question: %s", reason)
	}
	if rem := strings.TrimSpace(intent.RemainingWork); rem != "" {
		fmt.Fprintf(&question, "; remainingWork: %s", rem)
	}
	reason := strings.TrimSpace(question.String())
	if len(reason) > runtimecontract.RuntimeValidationInputReviewMaxReasonBytes {
		end := runtimecontract.RuntimeValidationInputReviewMaxReasonBytes
		for end > 0 && !utf8.RuneStart(reason[end]) {
			end--
		}
		reason = strings.TrimSpace(reason[:end])
	}
	return runtimecontract.ExternalDependency{
		Kind:            string(runtimecontract.GovernanceDecision),
		SubjectRef:      runtimeImplementationWorkInfoRef(a, ledger),
		RequestedAction: runtimecontract.RuntimeImplementationWorkInformationAction,
		Reason:          reason,
	}
}

func summarizeImplementationWorkFacts(a RuntimeAggregate, cwi common.CoverageWorkItemID) (completedRounds int, distinctStates int) {
	seenStates := make(map[string]struct{})
	for _, round := range a.ImplementationWork.Rounds {
		if round.WorkspaceID != a.Facts.WorkspaceID ||
			round.RunID != a.Facts.RunID ||
			round.CoverageWorkItemID != cwi ||
			round.PolicyHash != runtimecontract.StableRuntimeImplementationWorkPolicyHash(round.ScopeRequest.Policy) ||
			round.CompletedReceiptSetHash == "" ||
			round.FailedReceiptHash != "" ||
			round.ScopeObservation == nil ||
			round.ScopeObservation.Content == nil {
			continue
		}
		completedRounds++
		seenStates[implementationWorkContentStateDigest(*round.ScopeObservation.Content)] = struct{}{}
	}
	return completedRounds, len(seenStates)
}

func implementationWorkContentStateDigest(content runtimecontract.RuntimeImplementationWorkContent) string {
	h := sha256.New()
	writeSnapshots := func(tag string, items []runtimecontract.TargetSnapshot) {
		fmt.Fprintf(h, "%s:%d\x00", tag, len(items))
		for _, item := range items {
			fmt.Fprintf(h, "%d:%s:%d:%s:%d:", len(item.TargetRef), item.TargetRef, item.Size, item.ContentHash, len(item.Content))
			h.Write([]byte(item.Content))
			h.Write([]byte{0})
		}
	}
	writeSnapshots("snapshots", content.Snapshots)
	writeSnapshots("review", content.ReviewSnapshots)
	return hex.EncodeToString(h.Sum(nil))
}

func runtimeImplementationWorkInfoResolutionMatches(a RuntimeAggregate, ledger runtimecontract.RuntimeSemanticPlanningLedger, resolution runtimecontract.RuntimeGovernanceResolution) bool {
	_, _, ok := runtimeImplementationWorkInfoSubject(ledger)
	return ok &&
		resolution.TicketID != "" &&
		resolution.ApprovalID == "" &&
		resolution.DependencyKind == string(runtimecontract.GovernanceDecision) &&
		resolution.SubjectRef == runtimeImplementationWorkInfoRef(a, ledger)
}

func retireRuntimeImplementationWorkForInformation(a *RuntimeAggregate, resolution runtimecontract.RuntimeGovernanceResolution) error {
	ledger := runtimecontract.SnapshotSemanticPlanningLedgerWithSharedHistory(a.SemanticPlanning)
	cwi, _, ok := runtimeImplementationWorkInfoSubject(ledger)
	if !ok ||
		!runtimeImplementationWorkInfoResolutionMatches(*a, ledger, resolution) ||
		resolution.Outcome != runtimecontract.RuntimeGovernanceResolutionOutcomeContinue ||
		a.ActiveDispatch != nil ||
		a.ImplementationWork.ScopePreview == nil ||
		!runtimeImplementationWorkInfoBudgetAvailable(*a, cwi) {
		return fmt.Errorf("%w: implementation work information cannot reopen this semantic transaction", common.ErrConflict)
	}
	info := runtimecontract.RuntimeImplementationWorkInformation{
		CoverageWorkItemID: cwi,
		PurposeRef:         resolution.SubjectRef,
		TicketID:           resolution.TicketID,
		ResolutionID:       resolution.ResolutionID,
		Summary:            resolution.Summary,
	}
	if err := info.Validate(); err != nil {
		return err
	}
	snapshot := ledger.WithoutHistory().CloneRaw()
	history := runtimecontract.RuntimeSemanticPlanningGeneration{
		RetiredAtStateRevision:         a.StateRevision + 1,
		Reason:                         runtimecontract.RuntimeSemanticPlanningRetirementImplementationWorkInformation,
		ImplementationWorkResolutionID: resolution.ResolutionID,
		Snapshot:                       snapshot,
	}
	if err := history.ValidateWithHistory(runtimecontract.CollectRuntimeSemanticPlanningHistory(ledger)); err != nil {
		return err
	}
	if err := retireSemanticPlanningRequestSessions(a, ledger, "implementation_work_information_supplied"); err != nil {
		return err
	}
	a.ImplementationWork = a.ImplementationWork.Clone()
	a.ImplementationWork.ScopePreview = nil
	a.SemanticPlanning = runtimecontract.RuntimeSemanticPlanningLedger{
		SchemaVersion:          ledger.SchemaVersion,
		Phase:                  runtimecontract.RuntimeSemanticPlanningRequired,
		DefinitionSeedHash:     ledger.DefinitionSeedHash,
		FailureInputReview:     ledger.FailureInputReview.Clone(),
		CatalogRefreshAttempts: ledger.CatalogRefreshAttempts,
		FeasibilityGaps:        ledger.FeasibilityGaps,
		History:                ledger.History,
		HistoryArchive:         ledger.HistoryArchive,
	}
	appended, err := a.SemanticPlanning.AppendHistory(history)
	if err != nil {
		return err
	}
	a.SemanticPlanning = appended
	return nil
}

// RuntimeImplementationWorkInformation reads only exact persisted Decision
// resolution lineage from semantic retirement history and governance records.
func RuntimeImplementationWorkInformation(a RuntimeAggregate) ([]runtimecontract.RuntimeImplementationWorkInformation, error) {
	var ret []runtimecontract.RuntimeImplementationWorkInformation
	perCWI := make(map[common.CoverageWorkItemID]int)
	seenResolutions := make(map[common.ResolutionID]struct{})
	for _, history := range a.SemanticPlanning.AllHistory() {
		if history.Reason != runtimecontract.RuntimeSemanticPlanningRetirementImplementationWorkInformation {
			continue
		}
		var resolution *runtimecontract.RuntimeGovernanceResolutionRecord
		for _, record := range a.GovernanceResolutions {
			if record.ResolutionID == history.ImplementationWorkResolutionID {
				value := record
				resolution = &value
				break
			}
		}
		if resolution == nil ||
			resolution.Outcome != runtimecontract.RuntimeGovernanceResolutionOutcomeContinue ||
			!runtimeImplementationWorkInfoResolutionMatches(a, history.Snapshot, resolution.Resolution()) {
			return nil, fmt.Errorf("implementation work retirement has no exact information resolution")
		}
		cwi, _, ok := runtimeImplementationWorkInfoSubject(history.Snapshot)
		if !ok {
			return nil, fmt.Errorf("implementation work retirement snapshot lost inconclusive subject")
		}
		if _, dup := seenResolutions[resolution.ResolutionID]; dup {
			return nil, fmt.Errorf("implementation work duplicates information resolution %q", resolution.ResolutionID)
		}
		seenResolutions[resolution.ResolutionID] = struct{}{}
		perCWI[cwi]++
		if perCWI[cwi] > runtimecontract.MaxImplementationWorkInformationResolutionsPerCWI {
			return nil, fmt.Errorf("implementation work exceeds information resolution budget for CWI %q", cwi)
		}
		info := runtimecontract.RuntimeImplementationWorkInformation{
			CoverageWorkItemID: cwi,
			PurposeRef:         resolution.SubjectRef,
			TicketID:           resolution.TicketID,
			ResolutionID:       resolution.ResolutionID,
			Summary:            resolution.Summary,
		}
		if err := info.Validate(); err != nil {
			return nil, err
		}
		ret = append(ret, info)
	}
	sort.Slice(ret, func(i, j int) bool {
		if ret[i].CoverageWorkItemID != ret[j].CoverageWorkItemID {
			return ret[i].CoverageWorkItemID < ret[j].CoverageWorkItemID
		}
		if ret[i].ResolutionID != ret[j].ResolutionID {
			return ret[i].ResolutionID < ret[j].ResolutionID
		}
		return ret[i].PurposeRef < ret[j].PurposeRef
	})
	return ret, nil
}

func validateRuntimeImplementationWorkInformationAggregate(a RuntimeAggregate) error {
	information, err := RuntimeImplementationWorkInformation(a)
	if err != nil {
		return err
	}
	var preceding []runtimecontract.RuntimeImplementationWorkInformation
	validateManifest := func(manifest *runtimecontract.RuntimeSemanticPlanManifest) error {
		if manifest == nil {
			return nil
		}
		expected := runtimecontract.RuntimeSemanticImplementationWorkInformationForObligations(preceding, manifest.ProofObligations)
		if !reflect.DeepEqual(manifest.ImplementationWorkInformation, expected) {
			return fmt.Errorf("semantic manifest implementation work information has no exact preceding resolution preimage")
		}
		return nil
	}
	usedCounts := make(map[common.CoverageWorkItemID]int)
	for _, history := range a.SemanticPlanning.AllHistory() {
		if err := validateManifest(history.Snapshot.Manifest); err != nil {
			return err
		}
		if history.Reason == runtimecontract.RuntimeSemanticPlanningRetirementImplementationWorkInformation {
			cwi, _, ok := runtimeImplementationWorkInfoSubject(history.Snapshot)
			if !ok {
				return fmt.Errorf("implementation work information retired a non-inconclusive transaction")
			}
			if usedCounts[cwi] >= runtimecontract.MaxImplementationWorkInformationResolutionsPerCWI {
				return fmt.Errorf("implementation work information retirement exceeds per-CWI budget")
			}
			usedCounts[cwi]++
			for _, source := range information {
				if source.ResolutionID == history.ImplementationWorkResolutionID {
					preceding = append(preceding, source)
				}
			}
		}
	}
	if err := validateManifest(a.SemanticPlanning.Manifest); err != nil {
		return err
	}
	if a.Facts.Failure != nil && a.Facts.Failure.GovernanceDependency != nil &&
		a.Facts.Failure.GovernanceDependency.RequestedAction == runtimecontract.RuntimeImplementationWorkInformationAction {
		cwi, _, ok := runtimeImplementationWorkInfoSubject(a.SemanticPlanning)
		if !ok || !runtimecontract.SameExternalDependency(*a.Facts.Failure.GovernanceDependency, runtimeImplementationWorkInfoDependency(a, a.SemanticPlanning)) {
			return fmt.Errorf("implementation work governance requires the exact complete inconclusive order")
		}
		if !runtimeImplementationWorkInfoBudgetAvailable(a, cwi) {
			return fmt.Errorf("implementation work governance exceeded per-CWI information budget")
		}
	}
	return nil
}
