package workorchruntimecontract

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/muidea/workorch/internal/pkg/common"
)

const RuntimeValidationInputStructureConstraintRef = "validation/input-revision/postimage-structure"
const RuntimeOperationCandidateRequiredShapeInputStructure RuntimeOperationCandidateRequiredShape = "authorized_input_owner_structure"

// RuntimeValidationInputStructureTransportMaxBytes bounds the IPC payload so
// postimages exceeding RuntimeValidationDiagnosticSourceMaxBytes (256 KiB)
// still reach the validation owner intact without truncation and return a
// correctable validation_input_review_capacity_exceeded observation instead of
// failing transport validation.
const RuntimeValidationInputStructureTransportMaxBytes = 2 * RuntimeValidationDiagnosticSourceMaxBytes

// RuntimeValidationInputPreparation binds the exact owner-declared proof
// requirement being prepared by a prospective create operation. It carries no
// WorkspaceID/RunID so compiled manifest hashes remain workspace-agnostic.
type RuntimeValidationInputPreparation struct {
	RequirementHash         string
	DefinitionRevision      string
	CoverageWorkItemID      common.CoverageWorkItemID
	ValidationOwnerModuleID string
	TargetOwnerModuleID     string
	TargetRef               string
	CheckAttestations       []RuntimeValidationCheckAttestationBinding
	MaxBytes                int
}

func (p RuntimeValidationInputPreparation) Normalized() RuntimeValidationInputPreparation {
	p.RequirementHash = strings.TrimSpace(p.RequirementHash)
	p.DefinitionRevision = strings.TrimSpace(p.DefinitionRevision)
	p.CoverageWorkItemID = common.CoverageWorkItemID(strings.TrimSpace(string(p.CoverageWorkItemID)))
	p.ValidationOwnerModuleID = strings.TrimSpace(p.ValidationOwnerModuleID)
	p.TargetOwnerModuleID = strings.TrimSpace(p.TargetOwnerModuleID)
	p.TargetRef = strings.TrimSpace(p.TargetRef)
	p.CheckAttestations = NormalizeRuntimeValidationCheckAttestationBindings(p.CheckAttestations)
	return p
}

func (p *RuntimeValidationInputPreparation) Clone() *RuntimeValidationInputPreparation {
	if p == nil {
		return nil
	}
	c := p.Normalized()
	return &c
}

func (p RuntimeValidationInputPreparation) Validate() error {
	p = p.Normalized()
	if p.RequirementHash == "" || p.DefinitionRevision == "" || p.CoverageWorkItemID == "" ||
		p.ValidationOwnerModuleID == "" || p.TargetOwnerModuleID == "" ||
		p.TargetRef == "" || !runtimeProspectiveTargetRefValid(p.TargetRef) || len(p.CheckAttestations) == 0 {
		return fmt.Errorf("input preparation requires exact owner, target and check attestations")
	}
	required := make([]string, 0, len(p.CheckAttestations))
	for _, attestation := range p.CheckAttestations {
		required = append(required, attestation.RequiredCheckRef)
	}
	if err := ValidateRuntimeValidationCheckAttestationBindings(p.CheckAttestations, required); err != nil {
		return fmt.Errorf("input preparation check attestations: %w", err)
	}
	if p.MaxBytes <= 0 || p.MaxBytes > RuntimeValidationDiagnosticSourceMaxBytes {
		return fmt.Errorf("input preparation capacity bound %d out of range", p.MaxBytes)
	}
	return nil
}

func (p *RuntimeValidationInputPreparation) TargetsInput(targetRefs []string) bool {
	if p == nil || len(targetRefs) != 1 {
		return false
	}
	return strings.TrimSpace(targetRefs[0]) == strings.TrimSpace(p.TargetRef)
}

func (p *RuntimeValidationInputPreparation) MatchesReplayProof(proof *RuntimeOperationReplayProof) bool {
	if p == nil || proof == nil || proof.Validate() != nil {
		return false
	}
	n := p.Normalized()
	pr := proof.Normalized()
	return pr.OwnerModuleID == n.TargetOwnerModuleID &&
		len(pr.TargetRefs) == 1 && pr.TargetRefs[0] == n.TargetRef &&
		pr.BeforeHash == "" && pr.AfterHash != ""
}

// File supplies exact postimage bytes; the validation owner supplies only a
// structural observation. Neither fact is a review, receipt or acceptance.
type RuntimeValidationInputStructureRequest struct {
	WorkspaceID           string
	RunID                 string
	Transaction           AuthorityTransaction
	CandidateManifestHash string
	Operation             RuntimeOperation
	Revision              *RuntimeValidationInputRevision
	Preparation           *RuntimeValidationInputPreparation `json:",omitempty"`
	Proof                 RuntimeOperationReplayProof
	Postimage             RuntimeValidationInputReviewFile
}

type RuntimeValidationInputStructureObservation struct {
	RequestHash   string
	OwnerModuleID string
	Code          string
	CheckRef      string
	TargetRefs    []string
	Proof         RuntimeOperationReplayProof
	Postimage     RuntimeValidationInputReviewFile
}

func (r RuntimeValidationInputStructureRequest) Validate() error {
	hasRevision := r.Revision != nil
	hasPreparation := r.Preparation != nil
	if hasRevision == hasPreparation {
		return fmt.Errorf("input structure request requires exactly one of revision or preparation")
	}
	if r.WorkspaceID == "" || r.RunID == "" || r.Transaction.AuthoritySnapshotID == "" || r.CandidateManifestHash == "" ||
		r.Operation.ID == "" || r.Operation.ID != r.Proof.OperationID ||
		len(r.Operation.TargetRefs) != 1 || !reflect.DeepEqual(r.Operation.TargetRefs, r.Proof.TargetRefs) ||
		r.Postimage.TargetRef != r.Proof.TargetRefs[0] || r.Postimage.ContentHash != r.Proof.AfterHash {
		return fmt.Errorf("input structure request lost exact candidate/revision/File postimage")
	}
	if hasRevision {
		if r.Revision.Validate() != nil || r.WorkspaceID != string(r.Revision.WorkspaceID) || r.RunID != string(r.Revision.RunID) || !r.Revision.MatchesReplayProof(&r.Proof) {
			return fmt.Errorf("input structure request lost exact candidate/revision/File postimage")
		}
	} else {
		if err := r.Preparation.Validate(); err != nil || !r.Preparation.MatchesReplayProof(&r.Proof) {
			return fmt.Errorf("input structure request lost exact preparation/File postimage")
		}
	}
	h := sha256.Sum256([]byte(r.Postimage.Content))
	if !utf8.ValidString(r.Postimage.Content) || hex.EncodeToString(h[:]) != r.Postimage.ContentHash || len(r.Postimage.Content) > RuntimeValidationInputStructureTransportMaxBytes {
		return fmt.Errorf("input structure postimage bytes/hash/transport capacity invalid")
	}
	return nil
}

// RuntimeValidationInputCapacity is a deterministic projection of the exact
// owner-selected corpus. It grants neither readiness nor a larger write scope.
// MaxPostimageBytes describes replacement, not an allowance for additive edits.
type RuntimeValidationInputCapacity struct {
	MaxFiles       int
	MaxBytes       int
	FileCount      int
	Bytes          int
	RemainingBytes int
	Targets        []RuntimeValidationInputTargetCapacity
}

type RuntimeValidationInputTargetCapacity struct {
	TargetRef         string
	Bytes             int
	MaxPostimageBytes int
}

func (v RuntimeValidationInputRevision) Capacity() RuntimeValidationInputCapacity {
	maxFiles, maxBytes := RuntimeValidationDiagnosticSourceMaxFiles, RuntimeValidationDiagnosticSourceMaxBytes
	if v.Binding.InputReview != nil {
		maxFiles, maxBytes, _ = RuntimeValidationInputReviewBounds(*v.Binding.InputReview)
	}
	var primaryFiles []RuntimeValidationInputReviewFile
	if m := v.ownerMaintenance(); m != nil {
		primaryFiles = m.Files
	} else if v.Binding.InputReview != nil {
		primaryFiles = v.Binding.InputReview.Files
	}
	c := RuntimeValidationInputCapacity{MaxFiles: maxFiles, MaxBytes: maxBytes, FileCount: len(primaryFiles)}
	for _, f := range primaryFiles {
		c.Bytes += len(f.Content)
	}
	c.RemainingBytes = c.MaxBytes - c.Bytes
	for _, f := range primaryFiles {
		if v.TargetsInput([]string{f.TargetRef}) {
			c.Targets = append(c.Targets, RuntimeValidationInputTargetCapacity{TargetRef: f.TargetRef, Bytes: len(f.Content), MaxPostimageBytes: c.RemainingBytes + len(f.Content)})
		}
	}
	if len(v.FailedSourceInputs) != 0 {
		failedBytes := 0
		for _, f := range v.FailedSourceInputs {
			failedBytes += len(f.Content)
		}
		failedRemaining := RuntimeValidationDiagnosticSourceMaxBytes - failedBytes
		for _, f := range v.FailedSourceInputs {
			if v.TargetsInput([]string{f.TargetRef}) {
				c.Targets = append(c.Targets, RuntimeValidationInputTargetCapacity{TargetRef: f.TargetRef, Bytes: len(f.Content), MaxPostimageBytes: failedRemaining + len(f.Content)})
			}
		}
	}
	if len(c.Targets) > 1 {
		slices.SortFunc(c.Targets, func(a, b RuntimeValidationInputTargetCapacity) int {
			return cmp.Compare(a.TargetRef, b.TargetRef)
		})
	}
	return c
}

// PostimageFits is used by the input owner before structural inspection. The
// caller first admits the exact File postimage; consumers do not rejudge this
// owner outcome when reading its formal observation.
func (c RuntimeValidationInputCapacity) PostimageFits(post RuntimeValidationInputReviewFile) bool {
	for _, target := range c.Targets {
		if target.TargetRef == post.TargetRef {
			return c.FileCount <= c.MaxFiles && len(post.Content) <= target.MaxPostimageBytes
		}
	}
	return false
}

func (r RuntimeValidationInputStructureRequest) Hash() string {
	b, _ := json.Marshal(r)
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

func (o *RuntimeValidationInputStructureObservation) Clone() *RuntimeValidationInputStructureObservation {
	if o == nil {
		return nil
	}
	c := *o
	c.TargetRefs = append([]string(nil), o.TargetRefs...)
	c.Proof = o.Proof
	c.Proof.TargetRefs = append([]string(nil), o.Proof.TargetRefs...)
	return &c
}

func (o RuntimeValidationInputStructureObservation) ValidateForRequest(r RuntimeValidationInputStructureRequest) error {
	if err := r.Validate(); err != nil {
		return err
	}
	expectedOwner := RuntimeModuleShell
	if r.Preparation != nil {
		expectedOwner = r.Preparation.Normalized().ValidationOwnerModuleID
	}
	if o.OwnerModuleID != expectedOwner || o.RequestHash != r.Hash() || !reflect.DeepEqual(o.Proof, r.Proof) || o.Postimage != r.Postimage || (o.Code == "" && (o.CheckRef != "" || len(o.TargetRefs) != 0)) {
		return fmt.Errorf("input structure observation is not bound to original request")
	}
	return nil
}

func RuntimeInputStructureRequest(workspaceID, runID string, transaction AuthorityTransaction, manifestHash string, operation RuntimeOperation, revision *RuntimeValidationInputRevision, proof RuntimeOperationReplayProof, postimage RuntimeValidationInputReviewFile) RuntimeValidationInputStructureRequest {
	return RuntimeValidationInputStructureRequest{WorkspaceID: workspaceID, RunID: runID, Transaction: transaction, CandidateManifestHash: manifestHash, Operation: operation.Normalized(), Revision: revision.Clone(), Proof: proof.Clone(), Postimage: postimage}
}

func RuntimeInputStructureRequestForPreparation(workspaceID, runID string, transaction AuthorityTransaction, manifestHash string, operation RuntimeOperation, preparation *RuntimeValidationInputPreparation, proof RuntimeOperationReplayProof, postimage RuntimeValidationInputReviewFile) RuntimeValidationInputStructureRequest {
	return RuntimeValidationInputStructureRequest{WorkspaceID: workspaceID, RunID: runID, Transaction: transaction, CandidateManifestHash: manifestHash, Operation: operation.Normalized(), Preparation: preparation.Clone(), Proof: proof.Clone(), Postimage: postimage}
}

func RuntimeInputStructureConstraint(parameter string) RuntimeOperationCandidateConstraint {
	return RuntimeOperationCandidateConstraint{Ref: RuntimeValidationInputStructureConstraintRef + "/" + parameter, Kind: RuntimeOperationCandidateConstraintTargetApplicability, ParameterName: parameter, RequiredShape: RuntimeOperationCandidateRequiredShapeInputStructure}
}

// Applicability comes from the frozen candidate declaration, never from the
// current binary adding a requirement to an already issued transaction.
func RuntimeInputStructureConstraintForOperation(operation RuntimeOperation, authorization RuntimeCandidateOperationManifest) (RuntimeOperationCandidateConstraint, bool, error) {
	declared := false
	for _, c := range authorization.CandidateConstraints {
		declared = declared || c.RequiredShape == RuntimeOperationCandidateRequiredShapeInputStructure
	}
	for _, v := range authorization.Variants {
		for _, c := range v.CandidateConstraints {
			declared = declared || c.RequiredShape == RuntimeOperationCandidateRequiredShapeInputStructure
		}
	}
	if !declared {
		return RuntimeOperationCandidateConstraint{}, false, nil
	}
	_, constraints, err := RuntimeOperationCandidateConstraintsForOperation(operation, authorization)
	if err != nil {
		return RuntimeOperationCandidateConstraint{}, false, err
	}
	var result RuntimeOperationCandidateConstraint
	for _, c := range constraints {
		if c.RequiredShape == RuntimeOperationCandidateRequiredShapeInputStructure {
			if result.Ref != "" {
				return result, false, fmt.Errorf("ambiguous input structure constraint")
			}
			result = c
		}
	}
	if result.Ref == "" {
		return RuntimeOperationCandidateConstraint{}, false, nil
	}
	if authorization.InputRevision != nil && authorization.InputPreparation != nil {
		return result, false, fmt.Errorf("ambiguous input structure authority")
	}
	if authorization.InputRevision != nil {
		if !authorization.InputRevision.TargetsInput(operation.TargetRefs) {
			return RuntimeOperationCandidateConstraint{}, false, nil
		}
		return result, true, nil
	}
	if authorization.InputPreparation != nil {
		if !authorization.InputPreparation.TargetsInput(operation.TargetRefs) {
			return RuntimeOperationCandidateConstraint{}, false, nil
		}
		return result, true, nil
	}
	return result, false, fmt.Errorf("input structure constraint lacks original revision or preparation")
}

// Fresh-load and admission share the same reverse join. Absence is not a PASS;
// failed structural candidates retain the File/Shell fact but no replay grant.
func ValidateRuntimeInputStructureRecord(workspaceID, runID string, m RuntimeCandidateContractManifest, operation RuntimeOperation, record RuntimeCandidateFeasibilityRecord, transaction AuthorityTransaction) error {
	var revision *RuntimeValidationInputRevision
	var preparation *RuntimeValidationInputPreparation
	var required bool
	for _, a := range m.Operations {
		if a.Kind == operation.Kind {
			revision = a.InputRevision
			preparation = a.InputPreparation
			var err error
			_, required, err = RuntimeInputStructureConstraintForOperation(operation, a)
			if err != nil {
				return err
			}
		}
	}
	if !required {
		if record.InputStructure != nil {
			return fmt.Errorf("unrelated candidate carries input structure fact")
		}
		if record.Observation != nil && record.Observation.CandidateConstraintViolation != nil && record.Observation.CandidateConstraintViolation.RequiredShape == RuntimeOperationCandidateRequiredShapeInputStructure {
			return fmt.Errorf("unrelated candidate carries input structure rejection")
		}
		return nil
	}
	if record.Observation == nil {
		return fmt.Errorf("input structure requires owner outcome")
	}
	outcome := record.Observation.Outcome
	if outcome != RuntimeOwnerFeasibilityFeasible && (outcome != RuntimeOwnerFeasibilityCandidateConstraintViolated || record.Observation.CandidateConstraintViolation == nil || record.Observation.CandidateConstraintViolation.RequiredShape != RuntimeOperationCandidateRequiredShapeInputStructure) {
		if record.InputStructure != nil {
			return fmt.Errorf("input structure fact on unrelated failure")
		}
		return nil
	}
	fact := record.InputStructure
	if fact == nil {
		return fmt.Errorf("input structure lost frozen File/Shell structure observation")
	}
	var request RuntimeValidationInputStructureRequest
	if revision != nil {
		request = RuntimeInputStructureRequest(workspaceID, runID, transaction, m.Hash, operation, revision, fact.Proof, fact.Postimage)
	} else {
		request = RuntimeInputStructureRequestForPreparation(workspaceID, runID, transaction, m.Hash, operation, preparation, fact.Proof, fact.Postimage)
	}
	if err := fact.ValidateForRequest(request); err != nil {
		return err
	}
	if fact.Proof.OperationID != record.OperationID || fact.Proof.AdmissibilitySnapshotID != record.AdmissibilitySnapshotID || fact.Proof.AcquisitionBinding != record.AcquisitionBinding {
		return fmt.Errorf("input structure File source mismatch")
	}
	if outcome == RuntimeOwnerFeasibilityFeasible {
		if fact.Code != "" || record.ReplayProof == nil || !reflect.DeepEqual(*record.ReplayProof, fact.Proof) {
			return fmt.Errorf("input structure failure cannot become feasible")
		}
	} else if fact.Code == "" || record.ReplayProof != nil ||
		record.Observation.CandidateConstraintViolation.ActualShape != RuntimeInputStructureViolationActualShape(fact.Code) {
		return fmt.Errorf("input structure failure missing original rejection")
	}
	return nil
}

// RuntimeInputStructureViolationActualShape maps an owner input-structure rejection code
// to the canonical operation-candidate actual shape preserved through correction witnesses.
func RuntimeInputStructureViolationActualShape(code string) RuntimeOperationCandidateActualShape {
	if strings.Contains(strings.TrimSpace(code), "capacity_exceeded") {
		return RuntimeOperationCandidateActualShapeInputCapacityExceeded
	}
	return RuntimeOperationCandidateActualShapeInputStructureInvalid
}
