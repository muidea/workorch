package workorchruntimecontract

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"path"
	"slices"
	"sort"
	"strings"

	"github.com/muidea/workorch/internal/pkg/common"
)

type RuntimePredecessorCarryoverPhase string

const (
	RuntimePredecessorCarryoverPhaseCompleted RuntimePredecessorCarryoverPhase = "completed"
)

// RuntimeCarryoverFileDigest binds a workspace-relative deliverable file path
// to its exact SHA-256 content digest observed from an owner revision set.
type RuntimeCarryoverFileDigest struct {
	Path   string
	SHA256 string
}

func (d RuntimeCarryoverFileDigest) Normalized() RuntimeCarryoverFileDigest {
	d.Path = strings.TrimSpace(d.Path)
	d.SHA256 = strings.ToLower(strings.TrimSpace(d.SHA256))
	return d
}

func (d RuntimeCarryoverFileDigest) Validate() error {
	d = d.Normalized()
	if !isCanonicalWorkspaceRelativeFilePath(d.Path) {
		return fmt.Errorf("carryover file digest has invalid path %q", d.Path)
	}
	if !isCanonicalLowerHexSHA256(d.SHA256) {
		return fmt.Errorf("carryover file digest for %q requires canonical 64-char sha256", d.Path)
	}
	return nil
}

func NormalizeRuntimeCarryoverFileDigests(values []RuntimeCarryoverFileDigest) []RuntimeCarryoverFileDigest {
	if len(values) == 0 {
		return nil
	}
	ret := make([]RuntimeCarryoverFileDigest, 0, len(values))
	for _, value := range values {
		value = value.Normalized()
		if value.Path == "" && value.SHA256 == "" {
			continue
		}
		ret = append(ret, value)
	}
	if len(ret) == 0 {
		return nil
	}
	sort.Slice(ret, func(i, j int) bool {
		if ret[i].Path != ret[j].Path {
			return ret[i].Path < ret[j].Path
		}
		return ret[i].SHA256 < ret[j].SHA256
	})
	return ret
}

func CloneRuntimeCarryoverFileDigests(values []RuntimeCarryoverFileDigest) []RuntimeCarryoverFileDigest {
	return NormalizeRuntimeCarryoverFileDigests(values)
}

func ValidateRuntimeCarryoverFileDigests(values []RuntimeCarryoverFileDigest) error {
	seen := make(map[string]struct{}, len(values))
	for _, value := range values {
		value = value.Normalized()
		if err := value.Validate(); err != nil {
			return err
		}
		if _, duplicate := seen[value.Path]; duplicate {
			return fmt.Errorf("duplicate carryover file digest for path %q", value.Path)
		}
		seen[value.Path] = struct{}{}
	}
	return nil
}

// RuntimePredecessorCarryoverSkippedItem records a fail-closed diagnostic reason
// why one predecessor CWI was not carried over into the successor Run.
type RuntimePredecessorCarryoverSkippedItem struct {
	CoverageWorkItemID common.CoverageWorkItemID
	ReasonCode         string
	Reason             string
}

func (s RuntimePredecessorCarryoverSkippedItem) Normalized() RuntimePredecessorCarryoverSkippedItem {
	s.CoverageWorkItemID = common.CoverageWorkItemID(strings.TrimSpace(string(s.CoverageWorkItemID)))
	s.ReasonCode = strings.TrimSpace(s.ReasonCode)
	s.Reason = strings.TrimSpace(s.Reason)
	return s
}

func (s RuntimePredecessorCarryoverSkippedItem) Validate() error {
	s = s.Normalized()
	if s.CoverageWorkItemID == "" || s.ReasonCode == "" || s.Reason == "" {
		return fmt.Errorf("carryover skipped item requires coverage item, reason code, and reason")
	}
	return nil
}

// RuntimePredecessorCarryoverProof attests that a settled CWI on a restarted
// Run was verified conflict-free against its immediate predecessor and checked
// byte-for-byte against current owner state without inventing new evidence.
type RuntimePredecessorCarryoverProof struct {
	PredecessorRunID            common.RunID
	OriginRunID                 common.RunID
	PredecessorStateRevision    uint64
	PredecessorBindingID        string
	PredecessorBindingHash      string
	PredecessorAssessmentID     string
	PredecessorEvidenceRefs     []string
	ValidationSource            *RuntimeOperationExecutionContext  `json:",omitempty"`
	ValidationSourceReceiptHash string                             `json:",omitempty"`
	HistoricalAcceptance        *RuntimeHistoricalAcceptanceSource `json:",omitempty"`
	ExpectedFileDigests         []RuntimeCarryoverFileDigest       `json:",omitempty"`
	ReconciliationRequestID     string
	ReconciliationBatchHash     string
	FreshObservationRef         string
	VerifiedAtStateRevision     uint64
	Active                      bool
}

func (p RuntimePredecessorCarryoverProof) Normalized() RuntimePredecessorCarryoverProof {
	p.PredecessorRunID = common.RunID(strings.TrimSpace(string(p.PredecessorRunID)))
	p.OriginRunID = common.RunID(strings.TrimSpace(string(p.OriginRunID)))
	p.PredecessorBindingID = strings.TrimSpace(p.PredecessorBindingID)
	p.PredecessorBindingHash = strings.TrimSpace(p.PredecessorBindingHash)
	p.PredecessorAssessmentID = strings.TrimSpace(p.PredecessorAssessmentID)
	p.PredecessorEvidenceRefs = normalizeStrings(p.PredecessorEvidenceRefs)
	if p.ValidationSource != nil {
		source := p.ValidationSource.Clone()
		p.ValidationSource = &source
	}
	p.ValidationSourceReceiptHash = strings.TrimSpace(p.ValidationSourceReceiptHash)
	if p.HistoricalAcceptance != nil {
		p.HistoricalAcceptance = cloneRuntimeHistoricalAcceptanceSource(p.HistoricalAcceptance)
	}
	p.ExpectedFileDigests = NormalizeRuntimeCarryoverFileDigests(p.ExpectedFileDigests)
	p.ReconciliationRequestID = strings.TrimSpace(p.ReconciliationRequestID)
	p.ReconciliationBatchHash = strings.TrimSpace(p.ReconciliationBatchHash)
	p.FreshObservationRef = strings.TrimSpace(p.FreshObservationRef)
	return p
}

func (p RuntimePredecessorCarryoverProof) Clone() RuntimePredecessorCarryoverProof {
	p = p.Normalized()
	p.PredecessorEvidenceRefs = append([]string(nil), p.PredecessorEvidenceRefs...)
	if p.ValidationSource != nil {
		source := p.ValidationSource.Clone()
		p.ValidationSource = &source
	}
	if p.HistoricalAcceptance != nil {
		p.HistoricalAcceptance = cloneRuntimeHistoricalAcceptanceSource(p.HistoricalAcceptance)
	}
	p.ExpectedFileDigests = CloneRuntimeCarryoverFileDigests(p.ExpectedFileDigests)
	return p
}

func (p RuntimePredecessorCarryoverProof) Validate() error {
	p = p.Normalized()
	if p.PredecessorRunID == "" || p.OriginRunID == "" || p.PredecessorStateRevision == 0 ||
		p.PredecessorBindingID == "" || p.PredecessorBindingHash == "" ||
		p.ReconciliationRequestID == "" || p.ReconciliationBatchHash == "" ||
		p.FreshObservationRef == "" || p.VerifiedAtStateRevision == 0 {
		return fmt.Errorf("predecessor carryover proof requires complete predecessor, reconciliation, and observation identity")
	}
	if p.ValidationSource == nil {
		if p.ValidationSourceReceiptHash != "" {
			return fmt.Errorf("predecessor carryover validation receipt hash requires a validation source")
		}
	} else {
		if p.ValidationSource.RunID != p.OriginRunID {
			return fmt.Errorf("predecessor carryover validation source run %q differs from origin run %q", p.ValidationSource.RunID, p.OriginRunID)
		}
		if p.ValidationSource.EvidenceKind != EvidenceKindValidation || p.ValidationSourceReceiptHash == "" {
			return fmt.Errorf("predecessor carryover validation source requires validation evidence kind and receipt hash")
		}
		if err := ValidateRuntimeOperationExecutionContextScope(*p.ValidationSource); err != nil {
			return fmt.Errorf("predecessor carryover validation source: %w", err)
		}
	}
	if p.HistoricalAcceptance != nil {
		if p.ValidationSource != nil || p.ValidationSourceReceiptHash != "" {
			return fmt.Errorf("historical predecessor carryover cannot combine validation source with historical acceptance")
		}
		if len(p.ExpectedFileDigests) == 0 {
			return fmt.Errorf("historical predecessor carryover requires verified file digests")
		}
		if strings.TrimSpace(string(p.HistoricalAcceptance.AcceptanceCoverageWorkItemID)) == "" ||
			strings.TrimSpace(p.HistoricalAcceptance.AcceptanceItemRef) == "" ||
			strings.TrimSpace(p.HistoricalAcceptance.InventoryHash) == "" {
			return fmt.Errorf("historical predecessor carryover requires complete acceptance source identity")
		}
	}
	if len(p.ExpectedFileDigests) != 0 {
		if err := ValidateRuntimeCarryoverFileDigests(p.ExpectedFileDigests); err != nil {
			return err
		}
	}
	return nil
}

func CarryoverHistoricalBehaviorDispatchID(p RuntimePredecessorCarryoverProof) string {
	p = p.Normalized()
	return "carryover/" + string(p.PredecessorRunID) + "/" + p.ReconciliationRequestID
}

func CarryoverHistoricalBehaviorEvidenceRefs(p RuntimePredecessorCarryoverProof) []string {
	p = p.Normalized()
	if p.FreshObservationRef == "" {
		return nil
	}
	return []string{p.FreshObservationRef}
}

func CloneRuntimePredecessorCarryoverProof(value *RuntimePredecessorCarryoverProof) *RuntimePredecessorCarryoverProof {
	if value == nil {
		return nil
	}
	cloned := value.Clone()
	return &cloned
}

// RuntimePredecessorCarryoverLedger is the single Run-level SM-2 record of
// one-shot verified predecessor carryover evaluation on activation.
type RuntimePredecessorCarryoverLedger struct {
	Phase                       RuntimePredecessorCarryoverPhase
	PredecessorRunID            common.RunID                             `json:",omitempty"`
	RequestID                   string                                   `json:",omitempty"`
	BatchHash                   string                                   `json:",omitempty"`
	AdmittedCoverageWorkItemIDs []common.CoverageWorkItemID              `json:",omitempty"`
	SkippedItems                []RuntimePredecessorCarryoverSkippedItem `json:",omitempty"`
	VerifiedAtStateRevision     uint64                                   `json:",omitempty"`
}

func (l RuntimePredecessorCarryoverLedger) Normalized() RuntimePredecessorCarryoverLedger {
	l.Phase = RuntimePredecessorCarryoverPhase(strings.TrimSpace(string(l.Phase)))
	l.PredecessorRunID = common.RunID(strings.TrimSpace(string(l.PredecessorRunID)))
	l.RequestID = strings.TrimSpace(l.RequestID)
	l.BatchHash = strings.TrimSpace(l.BatchHash)
	l.AdmittedCoverageWorkItemIDs = normalizeCoverageWorkItemIDs(l.AdmittedCoverageWorkItemIDs)
	if len(l.SkippedItems) > 0 {
		items := make([]RuntimePredecessorCarryoverSkippedItem, 0, len(l.SkippedItems))
		for _, item := range l.SkippedItems {
			item = item.Normalized()
			if item.CoverageWorkItemID == "" && item.ReasonCode == "" && item.Reason == "" {
				continue
			}
			items = append(items, item)
		}
		sort.Slice(items, func(i, j int) bool {
			return items[i].CoverageWorkItemID < items[j].CoverageWorkItemID
		})
		l.SkippedItems = nilIfEmpty(items)
	} else {
		l.SkippedItems = nil
	}
	return l
}

func (l RuntimePredecessorCarryoverLedger) Clone() RuntimePredecessorCarryoverLedger {
	l = l.Normalized()
	l.AdmittedCoverageWorkItemIDs = append([]common.CoverageWorkItemID(nil), l.AdmittedCoverageWorkItemIDs...)
	l.SkippedItems = append([]RuntimePredecessorCarryoverSkippedItem(nil), l.SkippedItems...)
	return l
}

func (l RuntimePredecessorCarryoverLedger) Validate() error {
	l = l.Normalized()
	switch l.Phase {
	case "":
		if l.PredecessorRunID != "" || l.RequestID != "" || l.BatchHash != "" ||
			len(l.AdmittedCoverageWorkItemIDs) != 0 || len(l.SkippedItems) != 0 || l.VerifiedAtStateRevision != 0 {
			return fmt.Errorf("unset predecessor carryover ledger cannot carry evaluation fields")
		}
		return nil
	case RuntimePredecessorCarryoverPhaseCompleted:
		if l.PredecessorRunID == "" || l.VerifiedAtStateRevision == 0 {
			return fmt.Errorf("completed predecessor carryover ledger requires predecessor run and verified revision")
		}
		if len(l.AdmittedCoverageWorkItemIDs) != 0 && (l.RequestID == "" || l.BatchHash == "") {
			return fmt.Errorf("completed predecessor carryover with admitted coverage requires reconciliation request and batch hash")
		}
		seenAdmitted := make(map[common.CoverageWorkItemID]struct{}, len(l.AdmittedCoverageWorkItemIDs))
		for _, id := range l.AdmittedCoverageWorkItemIDs {
			if id == "" {
				return fmt.Errorf("predecessor carryover contains empty admitted coverage item")
			}
			if _, duplicate := seenAdmitted[id]; duplicate {
				return fmt.Errorf("predecessor carryover duplicates admitted coverage item %q", id)
			}
			seenAdmitted[id] = struct{}{}
		}
		seenSkipped := make(map[common.CoverageWorkItemID]struct{}, len(l.SkippedItems))
		for _, item := range l.SkippedItems {
			if err := item.Validate(); err != nil {
				return err
			}
			if _, admitted := seenAdmitted[item.CoverageWorkItemID]; admitted {
				return fmt.Errorf("predecessor carryover coverage item %q cannot be both admitted and skipped", item.CoverageWorkItemID)
			}
			if _, duplicate := seenSkipped[item.CoverageWorkItemID]; duplicate {
				return fmt.Errorf("predecessor carryover duplicates skipped coverage item %q", item.CoverageWorkItemID)
			}
			seenSkipped[item.CoverageWorkItemID] = struct{}{}
		}
		return nil
	default:
		return fmt.Errorf("unsupported predecessor carryover phase %q", l.Phase)
	}
}

func isCanonicalWorkspaceRelativeFilePath(value string) bool {
	if value == "" || strings.TrimSpace(value) != value || strings.Contains(value, "\\") || strings.HasPrefix(value, "/") {
		return false
	}
	cleaned := path.Clean(value)
	return cleaned != "." && cleaned != ".." && !strings.HasPrefix(cleaned, "../") && cleaned == value
}

func isCanonicalLowerHexSHA256(value string) bool {
	if len(value) != sha256.Size*2 {
		return false
	}
	decoded, err := hex.DecodeString(value)
	return err == nil && len(decoded) == sha256.Size && hex.EncodeToString(decoded) == value
}

// ExtractRuntimeCarryoverFileDigestsFromOwnerRevisionSet extracts workspace-target
// file SHA-256 digests from owner revision entries. Non-file or absent-existence
// entries are ignored so callers never treat absence proofs as existing bytes.
func ExtractRuntimeCarryoverFileDigestsFromOwnerRevisionSet(set *RuntimeOwnerRevisionSet) []RuntimeCarryoverFileDigest {
	if set == nil || len(set.Entries) == 0 {
		return nil
	}
	byPath := make(map[string]string, len(set.Entries))
	for _, entry := range set.Entries {
		ownerKind := strings.TrimSpace(entry.OwnerKind)
		ownerInst := strings.TrimSpace(entry.OwnerInstanceID)
		if ownerInst != "" && ownerInst != RuntimeModuleFile && !strings.HasPrefix(ownerInst, RuntimeModuleFile+"/") {
			continue
		}
		if ownerKind != "" && ownerKind != "capability" && ownerKind != RuntimeModuleFile {
			continue
		}
		switch strings.TrimSpace(entry.ResourceKind) {
		case string(RuntimeResourceWorkspaceTarget), "workspace_target_content":
		default:
			continue
		}
		filePath := strings.TrimSpace(entry.ResourceID)
		digest := strings.ToLower(strings.TrimSpace(entry.Revision))
		if !isCanonicalWorkspaceRelativeFilePath(filePath) || !isCanonicalLowerHexSHA256(digest) {
			continue
		}
		if prev, exists := byPath[filePath]; exists && prev != digest {
			// Conflicting hashes for the same path cannot supply an unambiguous fingerprint.
			return nil
		}
		byPath[filePath] = digest
	}
	if len(byPath) == 0 {
		return nil
	}
	ret := make([]RuntimeCarryoverFileDigest, 0, len(byPath))
	for filePath, digest := range byPath {
		ret = append(ret, RuntimeCarryoverFileDigest{Path: filePath, SHA256: digest})
	}
	return NormalizeRuntimeCarryoverFileDigests(ret)
}

// RuntimeCWIContractParityForCarryover checks whether one CWI retains exact
// conflict-free contract parity between the predecessor Run and current Run
// without requiring global OperationContractRevision equality.
func RuntimeCWIContractParityForCarryover(
	predecessorFacts RuntimeFacts,
	currentFacts RuntimeFacts,
	coverageID common.CoverageWorkItemID,
) (bool, string, string) {
	predecessorFacts = predecessorFacts.Normalized()
	currentFacts = currentFacts.Normalized()
	coverageID = common.CoverageWorkItemID(strings.TrimSpace(string(coverageID)))
	if coverageID == "" {
		return false, "coverage_id_missing", "coverage work item ID is empty"
	}
	if predecessorFacts.WorkspaceID == "" || predecessorFacts.WorkspaceID != currentFacts.WorkspaceID {
		return false, "workspace_mismatch", "predecessor and current runs belong to different workspaces"
	}
	if predecessorFacts.DefinitionRevision == "" || predecessorFacts.DefinitionRevision != currentFacts.DefinitionRevision {
		return false, "definition_revision_changed", "definition revision changed across restart"
	}
	predCov, predCovFound := coverageItemForCarryover(predecessorFacts, coverageID)
	currCov, currCovFound := coverageItemForCarryover(currentFacts, coverageID)
	if !predCovFound || !currCovFound {
		return false, "coverage_item_changed", "coverage work item was added, removed, or renamed"
	}
	if !sameRuntimeCoverageItemContractForCarryover(predCov, currCov) {
		return false, "coverage_contract_changed", "coverage work item specification, obligations, or dependencies changed"
	}
	predFocus, predFocusFound := definitionFocusForCarryover(predecessorFacts.DefinitionFocuses, coverageID)
	currFocus, currFocusFound := definitionFocusForCarryover(currentFacts.DefinitionFocuses, coverageID)
	if !predFocusFound || !currFocusFound {
		return false, "definition_focus_changed", "definition focus declaration is missing across restart"
	}
	if !sameRuntimeDefinitionFocusForCarryover(predFocus, currFocus) {
		return false, "definition_focus_contract_changed", "CWI proof policy, checks, recipe, or target contract changed"
	}
	predSlice, predSliceFound := sliceForCarryover(predecessorFacts.Slices, predCov.SliceID)
	currSlice, currSliceFound := sliceForCarryover(currentFacts.Slices, currCov.SliceID)
	if !predSliceFound || !currSliceFound {
		return false, "acceptance_slice_changed", "acceptance slice declaration changed across restart"
	}
	if predSlice.ID != currSlice.ID ||
		predSlice.CompletionPolicy != currSlice.CompletionPolicy ||
		predSlice.ResultPolicy != currSlice.ResultPolicy ||
		!sameStrings(predSlice.RequiredEvidenceKinds, currSlice.RequiredEvidenceKinds) {
		return false, "acceptance_slice_policy_changed", "acceptance slice completion or result policy changed"
	}
	return true, "", ""
}

func coverageItemForCarryover(facts RuntimeFacts, coverageID common.CoverageWorkItemID) (RuntimeCoverageItem, bool) {
	items := facts.DefinitionSeed.CoverageItems
	for _, item := range items {
		if item.ID == coverageID {
			return item, true
		}
	}
	return RuntimeCoverageItem{}, false
}

func sameRuntimeCoverageItemContractForCarryover(left, right RuntimeCoverageItem) bool {
	if !slices.Equal(left.GoalExecutionAssertions, right.GoalExecutionAssertions) {
		return false
	}
	left = left.Normalized()
	right = right.Normalized()
	if left.ID != right.ID || left.SliceID != right.SliceID || left.SourceScope != right.SourceScope ||
		left.SourceID != right.SourceID || left.TargetText != right.TargetText ||
		!sameRuntimeSourceObligationChecks(left.SourceObligationChecks, right.SourceObligationChecks) ||
		!sameRuntimeHistoricalAcceptanceSource(left.HistoricalAcceptance, right.HistoricalAcceptance) ||
		!sameCoverageWorkItemIDs(left.PrerequisiteCoverageWorkItemIDs, right.PrerequisiteCoverageWorkItemIDs) ||
		len(left.ReopenDependencies) != len(right.ReopenDependencies) {
		return false
	}
	for idx := range left.ReopenDependencies {
		l, r := left.ReopenDependencies[idx], right.ReopenDependencies[idx]
		if l.CoverageWorkItemID != r.CoverageWorkItemID || !sameStrings(l.TriggerEvidenceKinds, r.TriggerEvidenceKinds) {
			return false
		}
	}
	return true
}

func definitionFocusForCarryover(values []RuntimeDefinitionFocus, coverageID common.CoverageWorkItemID) (RuntimeDefinitionFocus, bool) {
	for _, value := range values {
		value = value.Normalized()
		if len(value.CoverageWorkItemIDs) == 1 && value.CoverageWorkItemIDs[0] == coverageID {
			return value, true
		}
	}
	return RuntimeDefinitionFocus{}, false
}

func sameRuntimeDefinitionFocusForCarryover(left, right RuntimeDefinitionFocus) bool {
	return sameRuntimeDefinitionFocusProofContract(left, right)
}

func sliceForCarryover(values []RuntimeAcceptanceSlice, sliceID string) (RuntimeAcceptanceSlice, bool) {
	sliceID = strings.TrimSpace(sliceID)
	for _, value := range values {
		value = value.Normalized()
		if value.ID == sliceID {
			return value, true
		}
	}
	return RuntimeAcceptanceSlice{}, false
}

// ExpectedCarryoverBindingIdentity derives the canonical successor FocusID and
// BindingID for one carried-over CWI bound to its verified predecessor binding.
func ExpectedCarryoverBindingIdentity(runID common.RunID, cwiID common.CoverageWorkItemID, predBindingID, predBindingHash string) (string, string) {
	sum := sha256.Sum256([]byte(fmt.Sprintf("%s|%s|%s", runID, predBindingID, predBindingHash)))
	focusID := fmt.Sprintf("carryover-focus/%s/%s", runID, cwiID)
	bindingID := fmt.Sprintf("carryover-binding/%s/%s/%s", runID, cwiID, hex.EncodeToString(sum[:8]))
	return focusID, bindingID
}

func CloneRuntimePredecessorCarryoverLedger(value *RuntimePredecessorCarryoverLedger) *RuntimePredecessorCarryoverLedger {
	if value == nil {
		return nil
	}
	cloned := value.Clone()
	return &cloned
}

func validateRuntimePredecessorCarryoverState(ledger *RuntimePredecessorCarryoverLedger, facts RuntimeFacts) error {
	if ledger == nil {
		for _, row := range facts.Coverage {
			if row.PredecessorCarryover != nil {
				return fmt.Errorf("coverage item %q retains predecessor carryover without Run ledger", row.ID)
			}
		}
		return nil
	}
	norm := ledger.Normalized()
	if err := norm.Validate(); err != nil {
		return err
	}
	admitted := make(map[common.CoverageWorkItemID]struct{}, len(norm.AdmittedCoverageWorkItemIDs))
	for _, id := range norm.AdmittedCoverageWorkItemIDs {
		admitted[id] = struct{}{}
	}
	for _, row := range facts.Coverage {
		if row.PredecessorCarryover == nil {
			continue
		}
		if norm.Phase != RuntimePredecessorCarryoverPhaseCompleted {
			return fmt.Errorf("coverage item %q retains predecessor carryover without completed ledger", row.ID)
		}
		if _, found := admitted[row.ID]; !found {
			return fmt.Errorf("coverage item %q carries predecessor carryover proof outside admitted ledger", row.ID)
		}
		proof := row.PredecessorCarryover.Normalized()
		if err := proof.Validate(); err != nil {
			return fmt.Errorf("coverage item %q: %w", row.ID, err)
		}
		if proof.PredecessorRunID != norm.PredecessorRunID ||
			proof.ReconciliationRequestID != norm.RequestID ||
			proof.ReconciliationBatchHash != norm.BatchHash ||
			proof.VerifiedAtStateRevision != norm.VerifiedAtStateRevision {
			return fmt.Errorf("coverage item %q predecessor carryover does not match Run ledger", row.ID)
		}
		if proof.Active && row.HistoricalBehavior != nil {
			return fmt.Errorf("coverage item %q cannot combine active predecessor carryover with historical behavior", row.ID)
		}
		if proof.HistoricalAcceptance != nil {
			if err := proof.HistoricalAcceptance.Validate(row.ID); err != nil {
				return fmt.Errorf("coverage item %q historical carryover: %w", row.ID, err)
			}
			if facts.DefinitionSeed.SourceObligations == nil || proof.HistoricalAcceptance.InventoryHash != facts.DefinitionSeed.SourceObligations.Hash {
				return fmt.Errorf("coverage item %q historical carryover inventory mismatch", row.ID)
			}
			matches := 0
			for _, item := range facts.DefinitionSeed.CoverageItems {
				if item.ID == row.ID && sameRuntimeHistoricalAcceptanceSource(item.HistoricalAcceptance, proof.HistoricalAcceptance) {
					matches++
				}
			}
			if matches != 1 {
				return fmt.Errorf("coverage item %q historical carryover source mismatch", row.ID)
			}
			if proof.Active {
				openBound := row.CWIConvergenceState == RuntimeCWIConvergenceStateBound && row.State == RuntimeCoverageItemStateOpen && row.CurrentBindingRef != nil
				settledAccepted := row.CWIConvergenceState == RuntimeCWIConvergenceStateSettled && row.State == RuntimeCoverageItemStateSatisfied && row.CurrentBindingRef != nil && len(row.HistoricalAcceptanceProofs) > 0
				if !openBound && !settledAccepted {
					return fmt.Errorf("coverage item %q historical carryover requires bound/open or settled/accepted state", row.ID)
				}
			}
			continue
		}
		if proof.Active && (row.CWIConvergenceState != RuntimeCWIConvergenceStateSettled || row.State != RuntimeCoverageItemStateSatisfied || row.CurrentBindingRef == nil) {
			return fmt.Errorf("coverage item %q has active predecessor carryover without settled satisfied coverage", row.ID)
		}
	}
	return nil
}

func validateRuntimeTerminalPredecessorCarryoverCoverage(source RuntimeStateRecord, coverage RuntimeCoverageItemFact, binding CoverageEvidenceBinding) error {
	if coverage.PredecessorCarryover == nil || !coverage.PredecessorCarryover.Active {
		return fmt.Errorf("terminal carryover coverage %q lacks active proof", coverage.ID)
	}
	if err := validateRuntimePredecessorCarryoverState(source.PredecessorCarryover, source.Facts); err != nil {
		return fmt.Errorf("terminal carryover coverage %q: %w", coverage.ID, err)
	}
	if source.PredecessorCarryover == nil {
		return fmt.Errorf("terminal carryover coverage %q has no Run ledger", coverage.ID)
	}
	ledger := source.PredecessorCarryover.Normalized()
	if ledger.Phase != RuntimePredecessorCarryoverPhaseCompleted || !coverageWorkItemIDContained(ledger.AdmittedCoverageWorkItemIDs, coverage.ID) {
		return fmt.Errorf("terminal carryover coverage %q is not admitted by Run ledger", coverage.ID)
	}
	if binding.CoverageWorkItemID != coverage.ID || binding.DefinitionRevision != source.Facts.DefinitionRevision {
		return fmt.Errorf("terminal carryover coverage %q binding mismatch", coverage.ID)
	}
	return nil
}
