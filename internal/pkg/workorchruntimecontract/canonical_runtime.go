package workorchruntimecontract

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"reflect"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/muidea/workorch/internal/pkg/common"
)

type ConvergenceState string

const (
	ConvergenceStateNeedPrerequisite ConvergenceState = "need_prerequisite"
	ConvergenceStateNeedStateChange  ConvergenceState = "need_state_change"
	ConvergenceStateNeedValidation   ConvergenceState = "need_validation"
	ConvergenceStateNeedAssessment   ConvergenceState = "need_assessment"
	ConvergenceStateNeedGovernance   ConvergenceState = "need_governance"
	ConvergenceStateComplete         ConvergenceState = "complete"
	ConvergenceStateFailed           ConvergenceState = "failed"
)

type CoverageFocus struct {
	ID                  string
	SliceID             string
	AssessmentScope     string
	AssessmentID        string
	AssessmentText      string
	CoverageWorkItemIDs []common.CoverageWorkItemID
	// CoverageEvidenceBindings are SM-2-sealed, generation-specific proof
	// bindings for this focus's exact CWI set. They are not a coverage ledger;
	// only SM-2 may convert a sealed-operation receipt match into CWI credit.
	CoverageEvidenceBindings []CoverageEvidenceBinding
	// EvidenceDeclarationRef records the profile/template declaration that
	// supplied semantic proof for this focus.  It is opaque to Runtime and
	// exists solely so activation can prove that validation/behavior proof was
	// declared for this exact CWI rather than copied from a wildcard quality
	// gate.
	EvidenceDeclarationRef string
	RequiredEvidenceKinds  []string
	TargetRefs             []string
	EvidenceRole           string
	TargetRole             string
	TargetDiscoverySources []string
	// TargetSelectorRef is an opaque, profile-declared selector identity. The
	// owning capability validates and applies it; Runtime only seals and
	// compares the binding.
	TargetSelectorRef           string
	TargetSelectorOwnerRef      string
	TargetSelectorSubjectRef    string
	TargetSelectorCandidateRefs []string
	// ProspectiveTargetAllOfConstraintRefs is the immutable Definition-side
	// constraint set. Every ref is mandatory; it never contains or selects an
	// exact prospective target.
	ProspectiveTargetAllOfConstraintRefs []string
	// ProspectiveTargetRefs is the complete bounded target set sealed from one
	// semantic prospective proposal. It is empty for existing-target focuses.
	ProspectiveTargetRefs             []string
	RequireTargetGrounding            bool
	AcceptedStepKinds                 []string
	AcceptedOperationVariants         []RuntimeOperationVariantRef
	RejectedStepKinds                 []string
	RequireDirectEvidence             bool
	RequireClaimEvidence              bool
	RequireExecutableBehaviorEvidence bool
	RequireCoverageTargets            bool
	RequireAssessment                 bool
	VerificationPolicy                *RuntimeVerificationPolicy `json:",omitempty"`
	// RequiredOwnerFacts are profile-declared postconditions evaluated only
	// from current capability-owner catalogs when SM-2 commits assessment.
	// They do not grant an operation or let another component mutate owner state.
	RequiredOwnerFacts    []RuntimeOwnerFactRequirement
	OwnerFactConvergences []RuntimeOwnerFactConvergence
	ValidationRecipeID    string
	RequiredCheckRefs     []string
	MetricConstraints     []string
	ArtifactRefs          []string
}

type EvidenceLedger struct {
	Accepted []EvidenceFact
	Rejected []EvidenceFact
}

type RuntimeAssessmentFact struct {
	ID string
	// Revision is the one global Runtime evidence-ledger position consumed by
	// this committed assessment dispatch.  Assessments remain their own typed
	// SM-2 ledger; this field only makes their ordering share the same
	// restart-verifiable sequence as operation and governance evidence.
	Revision string
	// AdjudicationHash is the fact side of the committed assessment dispatch's
	// post-seal canonical classification proof.
	AdjudicationHash    string
	FocusID             string
	SliceID             string
	Scope               string
	RequirementID       string
	RequirementText     string
	CoverageWorkItemIDs []common.CoverageWorkItemID
	// ClaimedDisposition is the producer's original assessment observation. It
	// never chooses an SM-2 action, retry, governance state or terminal.
	ClaimedDisposition AssessmentDisposition
	// Disposition is the canonical owner-derived classification after the
	// assessment evidence/coverage gate. RuntimeRepairDirective remains the
	// sole persisted next-action authority.
	Disposition  AssessmentDisposition
	Items        []RuntimeAssessmentItemFact
	Gap          *RuntimeAssessmentGap
	Summary      string
	EvidenceRefs []string
	ArtifactRefs []string
}

type EvidenceFact struct {
	ID   common.EvidenceRecordID
	Kind string
	// FocusID is the reducer-derived immutable SM-2 focus identity of an
	// ordinary operation receipt fact. It is copied from the owning sealed
	// dispatch and never inferred from the mutable current-focus projection.
	FocusID             string
	SubjectRef          string
	SourceRef           string
	AuthoritySnapshotID string
	DispatchID          string
	OperationID         string
	Revision            string
	FailureClass        FailureClass
	FailureCode         string
	FailureSignature    string
	FailureMessage      string
	Summary             string
	ContentHash         string
	ContentAddress      *RuntimeEvidenceContentAddress
	ExitCode            *int64
	EvidenceRefs        []string
	// TargetRefs are the sealed operation targets that produced this fact. They
	// preserve owner-validated target lineage for SM-2 comparisons; the contract
	// package does not use them to choose a transition.
	TargetRefs []string
	// BindingRefs are copied only from the sealed operation authorization. CWI
	// credit remains a reducer-derived field below, never candidate input.
	BindingRefs               []string
	CoverageWorkItemIDs       []common.CoverageWorkItemID
	Quality                   common.EvidenceQuality
	ZeroWork                  bool
	EvidenceReason            string
	EvidenceTags              []string
	Validation                *RuntimeValidationObservation
	OwnerRevisionSet          *RuntimeOwnerRevisionSet                  `json:",omitempty"`
	ApplicabilityDependencies *RuntimeEvidenceApplicabilityDependencies `json:",omitempty"`
}

type RuntimeOperationEvidence struct {
	Summary        string
	ContentHash    string
	ContentAddress *RuntimeEvidenceContentAddress
	ExitCode       *int64
	EvidenceRefs   []string
	Quality        common.EvidenceQuality
	ZeroWork       bool
	EvidenceReason string
	EvidenceTags   []string
	Validation     *RuntimeValidationObservation
	// 实际读取依赖由 capability owner 产生，不从 ResourceChanges 或 current catalog 补造。
	OwnerRevisionSet          *RuntimeOwnerRevisionSet                  `json:",omitempty"`
	ApplicabilityDependencies *RuntimeEvidenceApplicabilityDependencies `json:",omitempty"`
	// Immutable owner-produced identity; terminal observations must retain it.
	OwnerSnapshot *RuntimeOwnerSnapshotIdentity `json:",omitempty"`
}

type RuntimeEvidenceDigestAlgorithm string

const RuntimeEvidenceDigestSHA256 RuntimeEvidenceDigestAlgorithm = "sha256"

// RuntimeEvidenceContentAddress binds a normalized evidence digest to the
// capability owner's opaque retrieval reference. Runtime validates the typed
// digest/ref relation and never parses an owner-specific URI scheme.
type RuntimeEvidenceContentAddress struct {
	Algorithm RuntimeEvidenceDigestAlgorithm
	Digest    string
	Ref       string
}

func (a RuntimeEvidenceContentAddress) Normalized() RuntimeEvidenceContentAddress {
	a.Algorithm = RuntimeEvidenceDigestAlgorithm(strings.TrimSpace(string(a.Algorithm)))
	a.Digest = strings.ToLower(strings.TrimSpace(a.Digest))
	a.Ref = strings.TrimSpace(a.Ref)
	return a
}

func (a RuntimeEvidenceContentAddress) Validate() error {
	a = a.Normalized()
	if a.Algorithm != RuntimeEvidenceDigestSHA256 || len(a.Digest) != sha256.Size*2 || a.Ref == "" {
		return fmt.Errorf("runtime evidence content address requires sha256 digest and opaque ref")
	}
	if _, err := hex.DecodeString(a.Digest); err != nil {
		return fmt.Errorf("runtime evidence content address digest must be lowercase hex: %w", err)
	}
	return nil
}

func (a RuntimeEvidenceContentAddress) Clone() RuntimeEvidenceContentAddress { return a.Normalized() }

type RuntimeValidationProofClass string

const (
	RuntimeValidationProofStatic     RuntimeValidationProofClass = "static"
	RuntimeValidationProofExecuted   RuntimeValidationProofClass = "executed"
	RuntimeValidationProofBehavioral RuntimeValidationProofClass = "behavioral"
)

// RuntimeValidationObservation is an owner-reported, domain-neutral summary of
// validation work. Capability owners may derive it from tool-specific output,
// while Orchestrator only consumes the typed quality and check identities.
type RuntimeValidationObservation struct {
	// RecipeID records the owner-executed validation recipe identity. It is
	// audit/evidence data only; the Orchestrator continues to decide action and
	// terminal state from canonical receipt facts.
	RecipeID string
	// ProofClass is an optional capability-owner attestation of the native
	// observation's modality. It does not itself grant a grade: SM-2 verifies
	// the exact receipt, sealed recipe, passed checks and execution scope.
	// Empty preserves existing receipt/evidence identities.
	ProofClass RuntimeValidationProofClass `json:",omitempty"`
	// ObservationProtocolRef identifies the owner-native parser/protocol that
	// produced Executed/Passed/Failed/Skipped checks. Raw process output has no
	// protocol identity and cannot attest a Definition check.
	ObservationProtocolRef  string
	ExecutedChecks          []string
	PassedChecks            []string
	FailedChecks            []string
	SkippedChecks           []string
	OutputPreview           string
	CheckFailures           []RuntimeValidationCheckFailure `json:",omitempty"`
	FailureDetailsTruncated bool                            `json:",omitempty"`
	OutputTruncated         bool                            `json:",omitempty"`
	// Optional diagnostic protocol, not a native pass/fail protocol. Empty
	// retains the original receipt and request identity; never backfill it.
	FailureDetailProtocolRef string `json:",omitempty"`
	// IncompleteChecks identifies checks with skipped required subchecks. A
	// top-level pass does not prove that all of its behavior was exercised.
	IncompleteChecks []string `json:",omitempty"`
	// 可选 owner 执行合取，完整成员由 sealed native mapping 精确绑定。
	ExecutionConjunction *RuntimeValidationExecutionConjunction `json:",omitempty"`
}

func (o RuntimeValidationObservation) Normalized() RuntimeValidationObservation {
	o.RecipeID = strings.TrimSpace(o.RecipeID)
	o.ProofClass = RuntimeValidationProofClass(strings.TrimSpace(string(o.ProofClass)))
	o.ObservationProtocolRef = strings.TrimSpace(o.ObservationProtocolRef)
	o.ExecutedChecks = normalizeStrings(o.ExecutedChecks)
	o.PassedChecks = normalizeStrings(o.PassedChecks)
	o.FailedChecks = normalizeStrings(o.FailedChecks)
	o.SkippedChecks = normalizeStrings(o.SkippedChecks)
	o.OutputPreview = strings.TrimSpace(o.OutputPreview)
	o.CheckFailures = normalizeRuntimeValidationCheckFailures(o.CheckFailures)
	o.IncompleteChecks = normalizeStrings(o.IncompleteChecks)
	if o.ExecutionConjunction != nil {
		value := o.ExecutionConjunction.Clone()
		o.ExecutionConjunction = &value
	}
	return o
}

func (o RuntimeValidationObservation) Clone() RuntimeValidationObservation {
	o = o.Normalized()
	o.ExecutedChecks = append([]string(nil), o.ExecutedChecks...)
	o.PassedChecks = append([]string(nil), o.PassedChecks...)
	o.FailedChecks = append([]string(nil), o.FailedChecks...)
	o.SkippedChecks = append([]string(nil), o.SkippedChecks...)
	return o
}

// RuntimeValidationCheckPassed reports an unambiguous owner-observed pass.
// A check that is also failed or skipped is contradictory evidence and must
// never be promoted to coverage merely because it appears in PassedChecks.
func RuntimeValidationCheckPassed(observation RuntimeValidationObservation, checkRef string) bool {
	observation = observation.Normalized()
	checkRef = strings.TrimSpace(checkRef)
	if checkRef == "" || !containsString(observation.PassedChecks, checkRef) {
		return false
	}
	return !observation.OutputTruncated && !containsString(observation.FailedChecks, checkRef) && !containsString(observation.SkippedChecks, checkRef) && !containsString(observation.IncompleteChecks, checkRef)
}

// RuntimeValidationConflictingChecks returns checks reported in more than one
// terminal outcome set. The result is stable and owner-neutral so capability
// owners and Runtime gates use the same contradiction rule.
func RuntimeValidationConflictingChecks(observation RuntimeValidationObservation) []string {
	observation = observation.Normalized()
	states := make(map[string]uint8, len(observation.PassedChecks)+len(observation.FailedChecks)+len(observation.SkippedChecks))
	for _, check := range observation.PassedChecks {
		states[check] |= 1
	}
	for _, check := range observation.FailedChecks {
		states[check] |= 2
	}
	for _, check := range observation.SkippedChecks {
		states[check] |= 4
	}
	ret := make([]string, 0)
	for check, state := range states {
		if state != 1 && state != 2 && state != 4 {
			ret = append(ret, check)
		}
	}
	sort.Strings(ret)
	return nilIfEmpty(ret)
}

type FailureClass string

const (
	FailureClassBuildFailure                       FailureClass = "build_failure"
	FailureClassCoverageAssessmentIncomplete       FailureClass = "coverage_assessment_incomplete"
	FailureClassGovernanceDependency               FailureClass = "governance_dependency"
	FailureClassRuntimeContractMisalignment        FailureClass = "runtime_internal_contract_misalignment"
	FailureClassInputCapacityExceeded              FailureClass = "input_capacity_exceeded"
	FailureClassExecutionFailure                   FailureClass = "execution_failure"
	FailureClassNoProgressExhausted                FailureClass = "no_progress_exhausted"
	FailureClassCandidateExhausted                 FailureClass = "candidate_retry_exhausted"
	FailureClassCandidateAuthorityExhausted        FailureClass = "candidate_authority_exhausted"
	FailureClassCandidateDocumentRecoveryExhausted FailureClass = "candidate_document_recovery_exhausted"
	FailureClassProviderProtocol                   FailureClass = "provider_protocol_failure"
	FailureClassProviderSubmissionUnknown          FailureClass = "provider_submission_unknown"
	FailureClassPrerequisiteRefreshExhausted       FailureClass = "prerequisite_refresh_exhausted"
	FailureClassGovernanceRejected                 FailureClass = "governance_rejected"
)

type RuntimeOperationExecutionStatus string

const (
	RuntimeOperationExecutionStatusAccepted RuntimeOperationExecutionStatus = "accepted"
	RuntimeOperationExecutionStatusRejected RuntimeOperationExecutionStatus = "rejected"
)

type FailureFact struct {
	Class     FailureClass
	Code      string
	Signature string
	Message   string
	// OriginalDiagnostic preserves the producing owner's safe diagnostic when
	// the stable failure fields above are reduced by Runtime authority.  It is
	// diagnostic-only: it cannot select a retry, repair action, target, ticket,
	// or terminal.  In particular, Run-owner semantic persistence rejection
	// must retain its complete typed diagnostic instead of being collapsed into
	// an error string while returning through the Orchestrator internal-event
	// path.
	OriginalDiagnostic   *RuntimeOriginalDiagnostic
	TargetRefs           []string
	TargetObservation    *RuntimeFailureTargetObservation
	ValidationDiagnostic *ValidationFailureDiagnostic
	// ValidationFailureObservation is a capability fact only. It remains
	// separate from TargetRefs until the sealed resource owner confirms the repair surface.
	ValidationFailureObservation *RuntimeValidationFailureObservation
	// GovernanceDependency is present only when an owner, prerequisite, or
	// activation fact has already identified a concrete external dependency.
	// Its presence is not a request to open a ticket; the Orchestrator reducer
	// and controller separately decide and bind the governance route.
	GovernanceDependency *ExternalDependency
}

func (f FailureFact) Normalized() FailureFact {
	f.Class = FailureClass(strings.TrimSpace(string(f.Class)))
	f.Code = strings.TrimSpace(f.Code)
	f.Signature = strings.TrimSpace(f.Signature)
	f.Message = strings.TrimSpace(f.Message)
	// Original diagnostic is immutable producer data, never authority normalization.
	f.OriginalDiagnostic = f.OriginalDiagnostic.CloneOriginal()
	f.TargetRefs = normalizeStrings(f.TargetRefs)
	if f.TargetObservation != nil {
		observation := f.TargetObservation.Normalized()
		f.TargetObservation = &observation
	}
	if f.ValidationDiagnostic != nil {
		diagnostic := f.ValidationDiagnostic.Normalized()
		f.ValidationDiagnostic = &diagnostic
	}
	if f.ValidationFailureObservation != nil {
		observation := f.ValidationFailureObservation.Normalized()
		f.ValidationFailureObservation = &observation
	}
	if f.GovernanceDependency != nil {
		dependency := f.GovernanceDependency.Normalized()
		f.GovernanceDependency = &dependency
	}
	return f
}

func (f FailureFact) Clone() FailureFact {
	f = f.Normalized()
	f.OriginalDiagnostic = f.OriginalDiagnostic.CloneOriginal()
	f.TargetRefs = append([]string(nil), f.TargetRefs...)
	if f.TargetObservation != nil {
		observation := f.TargetObservation.Clone()
		f.TargetObservation = &observation
	}
	if f.ValidationDiagnostic != nil {
		diagnostic := f.ValidationDiagnostic.Clone()
		f.ValidationDiagnostic = &diagnostic
	}
	if f.ValidationFailureObservation != nil {
		observation := f.ValidationFailureObservation.Clone()
		f.ValidationFailureObservation = &observation
	}
	if f.GovernanceDependency != nil {
		dependency := f.GovernanceDependency.Clone()
		f.GovernanceDependency = &dependency
	}
	return f
}

// ValidateRuntimeFailureGovernanceDependency validates an explicitly supplied
// dependency without selecting a governance action. A missing dependency is
// intentionally valid at this DTO layer: the reducer must turn a governance
// request without a source into a typed terminal instead of inventing a
// default decision ticket.
func ValidateRuntimeFailureGovernanceDependency(failure FailureFact) error {
	if failure.GovernanceDependency == nil {
		return nil
	}
	if err := failure.GovernanceDependency.Validate(); err != nil {
		return fmt.Errorf("failure governance dependency: %w", err)
	}
	return nil
}

const (
	// RuntimeFailureTargetObservationMaxTargetRefs is the shared hard bound for
	// direct owner observations and validation candidate/confirmation surfaces.
	// Producers, candidate unions and resource-owner ingresses must
	// reject an overflow; truncation would turn an unvalidated subset into
	// repair authority.
	RuntimeFailureTargetObservationMaxTargetRefs = 16

	// RuntimeFailureTargetDiagnosticReceiptEvidence identifies the generic
	// descriptor-authorized direct target-observation protocol. The observation
	// remains a capability-owner fact and must bind the exact persisted evidence
	// carried by the same receipt.
	RuntimeFailureTargetDiagnosticReceiptEvidence = "receipt_evidence_failure_target"
)

// RuntimeFailureTargetObservation is a bounded, owner-authored observation of
// the repair target behind an execution failure. It is data only: the
// Orchestrator decides whether it is compatible with the current Focus and
// may become persisted repair authority.
type RuntimeFailureTargetObservation struct {
	OwnerModuleID    string   `json:"ownerModuleId"`
	SubjectRef       string   `json:"subjectRef"`
	TargetRole       string   `json:"targetRole"`
	ObservedRevision string   `json:"observedRevision"`
	TargetRefs       []string `json:"targetRefs"`
	// CatalogDependency is required by the descriptor-authorized
	// receipt-evidence protocol and binds the observation to one exact owner
	// catalog dependency. Owner-confirmed observations use their separate typed
	// confirmation lineage and leave this nil.
	CatalogDependency *RuntimeFreshnessDependency `json:"catalogDependency,omitempty"`
	// Structured observations bind a target claim to the tool output from
	// which its owner derived it. Capability-specific admission decides whether
	// these fields are mandatory for a particular owner protocol.
	DiagnosticClass string   `json:"diagnosticClass,omitempty"`
	EvidenceRefs    []string `json:"evidenceRefs,omitempty"`
	ContentHash     string   `json:"contentHash,omitempty"`
}

func (o RuntimeFailureTargetObservation) Normalized() RuntimeFailureTargetObservation {
	o.OwnerModuleID = strings.TrimSpace(o.OwnerModuleID)
	o.SubjectRef = strings.TrimSpace(o.SubjectRef)
	o.TargetRole = strings.TrimSpace(o.TargetRole)
	o.ObservedRevision = strings.TrimSpace(o.ObservedRevision)
	o.TargetRefs = normalizeStrings(o.TargetRefs)
	if o.CatalogDependency != nil {
		dependency := o.CatalogDependency.Normalized()
		o.CatalogDependency = &dependency
	}
	o.DiagnosticClass = strings.TrimSpace(o.DiagnosticClass)
	o.EvidenceRefs = normalizeStrings(o.EvidenceRefs)
	o.ContentHash = strings.TrimSpace(o.ContentHash)
	return o
}

func (o RuntimeFailureTargetObservation) Validate() error {
	o = o.Normalized()
	if o.OwnerModuleID == "" || o.SubjectRef == "" || o.TargetRole == "" || o.ObservedRevision == "" || len(o.TargetRefs) == 0 || len(o.TargetRefs) > RuntimeFailureTargetObservationMaxTargetRefs {
		return fmt.Errorf("runtime failure target observation requires owner, subject, role, revision and 1..%d bounded targets", RuntimeFailureTargetObservationMaxTargetRefs)
	}
	structured := o.DiagnosticClass != "" || len(o.EvidenceRefs) != 0 || o.ContentHash != ""
	if structured && (o.DiagnosticClass == "" || len(o.EvidenceRefs) == 0 || len(o.ContentHash) != sha256.Size*2) {
		return fmt.Errorf("structured runtime failure target observation requires diagnostic class, evidence refs and sha256 content hash")
	}
	if o.ContentHash != "" {
		if _, err := hex.DecodeString(o.ContentHash); err != nil {
			return fmt.Errorf("runtime failure target observation content hash must be hex: %w", err)
		}
	}
	if o.CatalogDependency != nil {
		if err := o.CatalogDependency.Validate(); err != nil {
			return fmt.Errorf("runtime failure target catalog dependency: %w", err)
		}
	}
	return nil
}

func (o RuntimeFailureTargetObservation) Clone() RuntimeFailureTargetObservation {
	o = o.Normalized()
	o.TargetRefs = append([]string(nil), o.TargetRefs...)
	o.EvidenceRefs = append([]string(nil), o.EvidenceRefs...)
	if o.CatalogDependency != nil {
		dependency := o.CatalogDependency.Normalized()
		o.CatalogDependency = &dependency
	}
	return o
}

// ValidateRuntimeFailureTargetObservationBinding checks only the data binding
// between a failure and its optional owner observation. It is intentionally a
// pure contract helper: it does not decide whether that observation is
// compatible with a Focus or may advance a Runtime aggregate.
func ValidateRuntimeFailureTargetObservationBinding(failure FailureFact) error {
	if failure.TargetObservation == nil {
		return nil
	}
	observation := failure.TargetObservation.Normalized()
	if err := observation.Validate(); err != nil {
		return err
	}
	if !sameStrings(failure.TargetRefs, observation.TargetRefs) {
		return fmt.Errorf("runtime failure target observation targets must match failure targets")
	}
	return nil
}

type PrerequisiteState struct {
	Pending   []RuntimePrerequisite
	Satisfied []RuntimePrerequisite
	// Retired keeps completed Focus-scoped prerequisite identities outside
	// reducer, freshness and authority inputs. When a bounded CWI reopen returns
	// to its canonical semantic-pending identity, Orchestrator may atomically
	// remove the same identity before reacquisition; immutable audit for that
	// generation remains in the CWI reopen and semantic-generation histories.
	Retired []RuntimePrerequisite
}

type PrerequisiteKind string

const (
	PrerequisiteKindManifest          PrerequisiteKind = "manifest"
	PrerequisiteKindTargetSnapshot    PrerequisiteKind = "target_snapshot"
	PrerequisiteKindTargetSelection   PrerequisiteKind = "target_selection"
	PrerequisiteKindCapability        PrerequisiteKind = "capability"
	PrerequisiteKindCapabilityState   PrerequisiteKind = "capability_state"
	PrerequisiteKindValidationScratch PrerequisiteKind = "validation_scratch"
	PrerequisiteKindProviderCeiling   PrerequisiteKind = "provider_ceiling"
	// PrerequisiteKindOperationAdmissibility acquires a bounded owner-authored
	// parameter inventory before candidate generation. It is an SM-2 fact, not
	// a candidate or an execution receipt.
	PrerequisiteKindOperationAdmissibility PrerequisiteKind = "operation_admissibility"
)

// RuntimePrerequisiteKindSupported is the closed production prerequisite
// inventory. Unknown and retired kinds are rejected instead of being decoded
// into a dormant resolver path.
func RuntimePrerequisiteKindSupported(kind PrerequisiteKind) bool {
	switch PrerequisiteKind(strings.TrimSpace(string(kind))) {
	case PrerequisiteKindManifest, PrerequisiteKindTargetSnapshot, PrerequisiteKindTargetSelection,
		PrerequisiteKindCapability, PrerequisiteKindCapabilityState, PrerequisiteKindValidationScratch,
		PrerequisiteKindProviderCeiling, PrerequisiteKindOperationAdmissibility:
		return true
	default:
		return false
	}
}

type RuntimePrerequisite struct {
	ID                                   string
	Kind                                 PrerequisiteKind
	Scope                                RuntimePrerequisiteScope
	FocusID                              string
	OwnerModuleID                        string
	SubjectRef                           string
	TargetSelectorRef                    string
	TargetSelectorOwnerRef               string
	TargetSelectorSubjectRef             string
	TargetSelectorCandidateRefs          []string
	ProspectiveTargetAllOfConstraintRefs []string
	ProspectiveTargetRef                 string
	CapabilityClass                      RuntimeCapabilityClass
	RequiredCapabilities                 []string
	CapabilityStateKind                  string
	MinimumBytes                         int
	Reason                               string
}

// RuntimePrerequisiteScope identifies whether a prerequisite may be reused
// across Focuses or is authority for one sealed Focus only.
type RuntimePrerequisiteScope string

const (
	RuntimePrerequisiteScopeGlobal RuntimePrerequisiteScope = "global"
	RuntimePrerequisiteScopeFocus  RuntimePrerequisiteScope = "focus"
)

// RuntimeOperationPrerequisiteRequest is an owner-authored, read-only
// feasibility outcome. It names the missing owner fact needed to make a
// corrected operation candidate possible; Orchestrator alone decides the
// RuntimeFacts transition and prerequisite acquisition.
//
// It intentionally has no prerequisite ID. IDs and persistence scope remain
// Orchestrator authority, while an owner may only name its concrete resource.
type RuntimeOperationPrerequisiteRequest struct {
	OperationID   string
	Kind          PrerequisiteKind
	OwnerModuleID string
	SubjectRef    string
	MinimumBytes  int
	Reason        string
}

func (r RuntimeOperationPrerequisiteRequest) Normalized() RuntimeOperationPrerequisiteRequest {
	r.OperationID = strings.TrimSpace(r.OperationID)
	r.Kind = PrerequisiteKind(strings.TrimSpace(string(r.Kind)))
	r.OwnerModuleID = strings.TrimSpace(r.OwnerModuleID)
	r.SubjectRef = strings.TrimSpace(r.SubjectRef)
	if r.MinimumBytes < 0 {
		r.MinimumBytes = 0
	}
	r.Reason = strings.TrimSpace(r.Reason)
	return r
}

func (r RuntimeOperationPrerequisiteRequest) Validate() error {
	r = r.Normalized()
	if r.OperationID == "" || r.OwnerModuleID == "" || r.SubjectRef == "" || r.Reason == "" {
		return fmt.Errorf("runtime operation prerequisite request requires operation, owner, subject and reason")
	}
	if r.Kind != PrerequisiteKindTargetSnapshot {
		return fmt.Errorf("runtime operation prerequisite request has unsupported kind %q", r.Kind)
	}
	return nil
}

func (r RuntimeOperationPrerequisiteRequest) Same(other RuntimeOperationPrerequisiteRequest) bool {
	r = r.Normalized()
	other = other.Normalized()
	return r.OperationID == other.OperationID && r.Kind == other.Kind && r.OwnerModuleID == other.OwnerModuleID &&
		r.SubjectRef == other.SubjectRef && r.MinimumBytes == other.MinimumBytes && r.Reason == other.Reason
}

type RuntimeRequirement struct {
	Kind                                 PrerequisiteKind
	Scope                                RuntimePrerequisiteScope
	FocusID                              string
	OwnerModuleID                        string
	SubjectRef                           string
	TargetSelectorRef                    string
	TargetSelectorOwnerRef               string
	TargetSelectorSubjectRef             string
	TargetSelectorCandidateRefs          []string
	ProspectiveTargetAllOfConstraintRefs []string
	ProspectiveTargetRef                 string
	CapabilityClass                      RuntimeCapabilityClass
	RequiredCapabilities                 []string
	CapabilityStateKind                  string
	MinimumBytes                         int
	Reason                               string
}

type RuntimeFacts struct {
	WorkspaceID        common.WorkspaceID
	RunID              common.RunID
	DefinitionRevision string
	// CWILedgerSchemaVersion gates the canonical CWI row fields in Coverage.
	// Fresh activation writes it; persisted records without it are rejected by
	// the current RuntimeStateRecord schema rather than being inferred.
	CWILedgerSchemaVersion string
	// DefinitionSeed is the persisted, non-authoritative semantic planning
	// input. Only the Orchestrator semantic planning ledger may turn it into
	// proof bindings.
	DefinitionSeed RuntimeDefinitionSeed
	// DefinitionFocuses are the immutable activation declarations for each CWI.
	// They remain separate from Focus/RemainingFocuses/CompletedFocuses because
	// those queues are replaced with generation-specific semantic bindings by
	// SM-2. Only fresh activation may populate this declaration queue.
	DefinitionFocuses []RuntimeDefinitionFocus
	Activation        RuntimeActivationContext
	ConvergencePolicy RuntimeConvergencePolicy
	RecoveryPolicy    RuntimeRecoveryPolicy
	// ExecutionBudgetPolicy is the fresh-activation-sealed policy. Consumption
	// remains in the Orchestrator aggregate sub-ledger, never in owner facts.
	ExecutionBudgetPolicy RuntimeExecutionBudgetPolicy
	Slices                []RuntimeAcceptanceSlice
	// CompletedFocuses retains the already-advanced SM-2 queue entries.  It is
	// required to deterministically requeue a profile-declared dependent focus
	// when later accepted source evidence invalidates its prior closure.
	CompletedFocuses []CoverageFocus
	Assessments      []RuntimeAssessmentFact
	Evidence         EvidenceLedger
	// SM-2 owner-current observations retain original receipt/fact identities
	// with deduplicated dependency snapshots stored in EvidenceApplicabilityDependencyPool;
	// neither slice ever rewrites immutable evidence/receipt collections.
	EvidenceApplicabilityDependencyPool []RuntimeOwnerRevisionSetPoolEntry        `json:",omitempty"`
	EvidenceApplicabilityObservations   []RuntimeEvidenceApplicabilityObservation `json:",omitempty"`
	Capabilities                        RuntimeCapabilities
	// ReconciliationContract is the SM-2-sealed generation-specific CWI proof contract.
	// It is persisted as part of the Orchestrator aggregate facts so a resume
	// never reconstructs reconciliation authority from mutable profile text.
	ReconciliationContract RuntimeCWIReconciliationContract
	RemainingFocuses       []CoverageFocus
	Coverage               []RuntimeCoverageItemFact
	CWISuspensions         []RuntimeCWISuspension `json:",omitempty"`
	Resources              RuntimeResourceFacts
	Prerequisites          PrerequisiteState
	EvidenceRevision       string
	// ResourceMutationEvidenceRevision records the floor of the applicability
	// freshness window; it advances only on mutating/durable/unknown receipts or
	// satisfied Definition-proof assessment settlement, so read-only validation and
	// non-satisfied assessment advances preserve prior observations.
	ResourceMutationEvidenceRevision string `json:",omitempty"`
	Focus                            CoverageFocus
	Feasibility                      *RuntimeFeasibilityFact
	Failure                          *FailureFact
	Repair                           RuntimeRepairLedger
	// RepairDirective is the single persisted next-action authority for the current
	// focus. When set it overrides raw MissingRequiredEvidenceKinds for candidate
	// action selection (INV-05).
	RepairDirective *RuntimeRepairDirective
	Recovery        RuntimeRecoveryLedger
	StateChange     RuntimeStateChangeLedger
}

// RuntimeFeasibilityFact is the persisted result of the pre-candidate
// capability gate. It is a reducer input, not a drive error or a candidate
// retry signal.
type RuntimeFeasibilityFact struct {
	FocusID string
	State   ConvergenceState
	// Category is an owner-confirmed, stable feasibility classification. It is
	// not an action or terminal instruction; the Orchestrator reducer remains
	// the only authority that maps it to a canonical decision.
	Category               RuntimeOwnerFeasibilityCategory
	RequiredOperationKinds []string
	FeasibleOperationKinds []string
	MissingCapabilityKinds []string
	Reason                 string
}

type RuntimeCapabilities struct {
	StateChangeKinds []string
	ValidationKinds  []string
	GovernanceKinds  []string
	// PrerequisiteFacts are resource dependencies published by the capability
	// owner for a concrete operation kind. Runtime only compiles the typed
	// requirements; it must not infer owner-specific prerequisites from kinds.
	PrerequisiteFacts []RuntimeCapabilityPrerequisiteFact
}

type RuntimeCapabilityClass string

const (
	RuntimeCapabilityClassStateChange RuntimeCapabilityClass = "state_change"
	RuntimeCapabilityClassValidation  RuntimeCapabilityClass = "validation"
	RuntimeCapabilityClassGovernance  RuntimeCapabilityClass = "governance"
)

type RuntimeResourceFacts struct {
	Manifest                 *WorkspaceManifest
	TargetSnapshots          []TargetSnapshot
	TargetSelection          *RuntimeTargetSelection
	FailureTarget            *FailureTarget
	ValidationScratch        *ValidationScratch
	ProviderCeiling          *ProviderCeiling
	CapabilityStates         []RuntimeCapabilityStateSnapshot
	OperationAdmissibilities []RuntimeOperationAdmissibility
	// PrerequisiteObservations bind mutable owner facts to the exact resource
	// revisions they observed. They are additional freshness metadata, not a
	// replacement for the typed facts above.
	PrerequisiteObservations []RuntimePrerequisiteObservation
	// RetiredPrerequisiteObservations are lineage only and must never be used to
	// build current authority. Orchestrator discards the old observation when a
	// bounded CWI reopen atomically reactivates its canonical pending
	// prerequisite identity; the observation itself is never reused.
	RetiredPrerequisiteObservations []RuntimePrerequisiteObservation
}

// RuntimeOperationAdmissibility is a bounded, owner-authored parameter
// inventory for candidate rendering and feasibility probes. It intentionally
// describes admissible references rather than an owner-specific work plan.
type RuntimeOperationAdmissibility struct {
	PrerequisiteID string
	SnapshotID     string
	// AcquisitionBinding is an opaque owner-authored link to a capability
	// snapshot acquired in the same owner observation.  It is optional for
	// owners that do not declare a capability-state prerequisite.
	AcquisitionBinding string
	OwnerModuleID      string
	OperationKinds     []string
	// OperationVariants is the owner-authored, variant-scoped target policy
	// surface.  OperationKinds remains the bounded kind inventory; this slice
	// is the only authority that can say which discriminated operation variant
	// may use a prospective target.  It is intentionally a typed slice rather
	// than a process-wide index or map so the fact is persisted with the owner
	// catalog and can be validated/replayed as one immutable snapshot.
	OperationVariants       []RuntimeOperationAdmissibilityVariant
	TargetParameterBindings []RuntimeTargetParameterBinding `json:",omitempty"`
	TargetRefs              []string
	SelectorRefs            []string
	ConstraintRefs          []string
	// ValidationRecipeRefs is the ready-only owner-neutral identity set of
	// validation surfaces the owner can execute with an already sealed input
	// binding. Shell may additionally retain the full command recipe below;
	// other owners such as MCP expose only opaque recipe identities and keep
	// transport parameters inside their own boundary.
	ValidationRecipeRefs []string
	// ValidationSurfaces preserves both ready and non-ready owner facts. Only
	// surfaces whose Readiness is ready and whose ProofApplicability is direct
	// may appear in ValidationRecipeRefs and therefore in a provider-visible
	// semantic manifest.
	ValidationSurfaces []RuntimeValidationSurface
	// OperationPolicies are effect/replay facts published by this capability
	// owner. Runtime matches their typed parameter selectors generically.
	OperationPolicies []RuntimeOperationPolicyFact
	// MCPCapabilities is the exact owner-sealed capability metadata used for
	// provider rendering and protocol-specific feasibility. Effect/replay
	// authority lives only in OperationPolicies above.
	MCPCapabilities []RuntimeMCPCapabilityContext
	// ValidationRecipes contains only the Shell-owner-confirmed executable
	// recipes for validation/managed_session. It is never provider supplied and
	// is included in this owner snapshot identity.
	ValidationRecipes    []RuntimeValidationRecipe
	ValidationProofScope *RuntimeValidationProofCatalogScope `json:",omitempty"`
	ObservedRevision     string
}

// RuntimeValidationProofCatalogScope records the exact Definition CWI IDs
// evaluated when a Shell validation operation admissibility catalog was built.
type RuntimeValidationProofCatalogScope struct {
	CoverageWorkItemIDs []common.CoverageWorkItemID
}

func (s RuntimeValidationProofCatalogScope) Normalized() RuntimeValidationProofCatalogScope {
	s.CoverageWorkItemIDs = normalizeCoverageWorkItemIDs(s.CoverageWorkItemIDs)
	return s
}

func (s *RuntimeValidationProofCatalogScope) Clone() *RuntimeValidationProofCatalogScope {
	if s == nil {
		return nil
	}
	return &RuntimeValidationProofCatalogScope{
		CoverageWorkItemIDs: append([]common.CoverageWorkItemID(nil), s.CoverageWorkItemIDs...),
	}
}

func (s RuntimeValidationProofCatalogScope) Validate() error {
	seen := make(map[common.CoverageWorkItemID]struct{}, len(s.CoverageWorkItemIDs))
	for _, raw := range s.CoverageWorkItemIDs {
		id := common.CoverageWorkItemID(strings.TrimSpace(string(raw)))
		if id == "" || string(id) != string(raw) {
			return fmt.Errorf("runtime validation proof catalog scope contains invalid coverage identity %q", raw)
		}
		if _, duplicate := seen[id]; duplicate {
			return fmt.Errorf("runtime validation proof catalog scope duplicates coverage identity %q", id)
		}
		seen[id] = struct{}{}
	}
	return nil
}

// RuntimeOperationAdmissibilityVariant is one owner-confirmed target-policy
// fact for an operation kind and (when the executable contract has variants)
// its concrete variant.  The owner publishes the allowed target policies and
// the selector/constraint vocabulary; Runtime core only compiles and checks
// those values and never infers them from owner identity or effect scope.
type RuntimeOperationAdmissibilityVariant struct {
	Kind                  string
	VariantID             string
	AllowedTargetPolicies []RuntimeOperationTargetPolicy
	SelectorRefs          []string
	ConstraintRefs        []string
}

func (v RuntimeOperationAdmissibilityVariant) Normalized() RuntimeOperationAdmissibilityVariant {
	v.Kind = CanonicalRuntimeBlockKind(v.Kind)
	v.VariantID = strings.TrimSpace(v.VariantID)
	v.AllowedTargetPolicies = normalizeRuntimeSemanticTargetPolicies(v.AllowedTargetPolicies)
	v.SelectorRefs = normalizeStrings(v.SelectorRefs)
	v.ConstraintRefs = normalizeStrings(v.ConstraintRefs)
	return v
}

func (v RuntimeOperationAdmissibilityVariant) Validate(owner string, operationKinds []string, selectors, constraints []string) error {
	rawPolicies := append([]RuntimeOperationTargetPolicy(nil), v.AllowedTargetPolicies...)
	v = v.Normalized()
	owner = strings.TrimSpace(owner)
	if v.Kind == "" || !runtimeOperationKindsContain(operationKinds, v.Kind) {
		return fmt.Errorf("runtime operation admissibility variant %q is absent from owner kind inventory", v.Kind)
	}
	descriptor, ok := RuntimeOperationDescriptorForKind(v.Kind)
	if !ok || descriptor.OwnerModuleID != owner {
		return fmt.Errorf("runtime operation admissibility variant %q does not belong to owner %q", v.Kind, owner)
	}
	known, hasVariants, containsVariant := runtimeOperationVariantIdentity(v.Kind, v.VariantID)
	if known && hasVariants && v.VariantID == "" {
		return fmt.Errorf("runtime operation admissibility kind %q requires a concrete variant fact", v.Kind)
	}
	if v.VariantID != "" && (!known || !containsVariant) {
		return fmt.Errorf("runtime operation admissibility variant %q/%q is outside owner operation contract", v.Kind, v.VariantID)
	}
	for _, raw := range rawPolicies {
		switch RuntimeOperationTargetPolicy(strings.TrimSpace(string(raw))) {
		case RuntimeOperationTargetPolicyExactTarget, RuntimeOperationTargetPolicyExistingOwnerScope, RuntimeOperationTargetPolicyProspectiveOwnerTarget:
		default:
			return fmt.Errorf("runtime operation admissibility variant %q/%q declares unknown target policy %q", v.Kind, v.VariantID, raw)
		}
	}
	if len(v.AllowedTargetPolicies) == 0 {
		return fmt.Errorf("runtime operation admissibility variant %q/%q requires target policies", v.Kind, v.VariantID)
	}
	if !allStringsContained(v.SelectorRefs, selectors) || !allStringsContained(v.ConstraintRefs, constraints) {
		return fmt.Errorf("runtime operation admissibility variant %q/%q references undeclared selector or constraint", v.Kind, v.VariantID)
	}
	if runtimeOperationAdmissibilityVariantAllowsTargetPolicy(v, RuntimeOperationTargetPolicyProspectiveOwnerTarget) &&
		(len(v.SelectorRefs) == 0 || len(v.ConstraintRefs) == 0) {
		return fmt.Errorf("runtime operation admissibility variant %q/%q prospective target policy requires owner selector and constraint", v.Kind, v.VariantID)
	}
	return nil
}

// RuntimeOperationAdmissibilityVariantForOperation returns the exact owner
// fact selected by a concrete operation.  For non-discriminated kinds the
// empty VariantID is used.  A missing variant fact is distinguishable from an
// invalid operation so callers can fail closed without guessing.
func RuntimeOperationAdmissibilityVariantForOperation(inventory RuntimeOperationAdmissibility, operation RuntimeOperation) (RuntimeOperationAdmissibilityVariant, bool, error) {
	inventory = inventory.Normalized()
	operation = operation.Normalized()
	if !runtimeOperationKindsContain(inventory.OperationKinds, operation.Kind) {
		return RuntimeOperationAdmissibilityVariant{}, false, nil
	}
	variantID := ""
	contract, found := RuntimeOperationContractForKind(operation.Kind)
	if found && len(contract.Variants) != 0 {
		variant, err := MatchRuntimeOperationVariant(operation, contract)
		if err != nil {
			return RuntimeOperationAdmissibilityVariant{}, false, err
		}
		variantID = strings.TrimSpace(variant.ID)
	}
	return runtimeOperationAdmissibilityVariantForRef(inventory, operation.Kind, variantID)
}

// RuntimeOperationAdmissibilityVariantForProposal is the semantic-plan
// equivalent of RuntimeOperationAdmissibilityVariantForOperation.
func RuntimeOperationAdmissibilityVariantForProposal(inventory RuntimeOperationAdmissibility, kind, variantID string) (RuntimeOperationAdmissibilityVariant, bool, error) {
	inventory = inventory.Normalized()
	kind = CanonicalRuntimeBlockKind(kind)
	variantID = strings.TrimSpace(variantID)
	if !runtimeOperationKindsContain(inventory.OperationKinds, kind) {
		return RuntimeOperationAdmissibilityVariant{}, false, nil
	}
	if variantID == "" {
		if contract, found := RuntimeOperationContractForKind(kind); found && len(contract.Variants) != 0 {
			return RuntimeOperationAdmissibilityVariant{}, false, fmt.Errorf("runtime operation admissibility kind %q requires a concrete variant", kind)
		}
	}
	return runtimeOperationAdmissibilityVariantForRef(inventory, kind, variantID)
}

func runtimeOperationAdmissibilityVariantForRef(inventory RuntimeOperationAdmissibility, kind, variantID string) (RuntimeOperationAdmissibilityVariant, bool, error) {
	var matches []RuntimeOperationAdmissibilityVariant
	for _, raw := range inventory.OperationVariants {
		value := raw.Normalized()
		if value.Kind == CanonicalRuntimeBlockKind(kind) && value.VariantID == strings.TrimSpace(variantID) {
			matches = append(matches, value)
		}
	}
	if len(matches) > 1 {
		return RuntimeOperationAdmissibilityVariant{}, false, fmt.Errorf("runtime operation admissibility has duplicate variant fact %q/%q", kind, variantID)
	}
	if len(matches) == 1 {
		return matches[0], true, nil
	}
	return RuntimeOperationAdmissibilityVariant{}, false, nil
}

// RuntimeOperationAdmissibilityAllowsTargetPolicy is the single policy lookup
// shared by semantic planning, candidate compilation, reducer gates and owner
// preflight.  Variant-scoped facts always win.  Variant-less operations may
// use the owner catalog's explicit selector/constraint declaration, but no
// same-owner/durable-effect inference is permitted.
func RuntimeOperationAdmissibilityAllowsTargetPolicy(inventory RuntimeOperationAdmissibility, kind, variantID string, policy RuntimeOperationTargetPolicy) (allowed bool, selectorRefs, constraintRefs []string, factFound bool, err error) {
	inventory = inventory.Normalized()
	kind = CanonicalRuntimeBlockKind(kind)
	policy = RuntimeOperationTargetPolicy(strings.TrimSpace(string(policy)))
	fact, found, lookupErr := RuntimeOperationAdmissibilityVariantForProposal(inventory, kind, variantID)
	if lookupErr != nil {
		return false, nil, nil, false, lookupErr
	}
	if found {
		return runtimeOperationAdmissibilityVariantAllowsTargetPolicy(fact, policy), append([]string(nil), fact.SelectorRefs...), append([]string(nil), fact.ConstraintRefs...), true, nil
	}
	// A static-variant operation always requires its exact owner fact. Variant
	// facts for another operation kind in the same owner catalog are unrelated:
	// they must not suppress the explicit target/selector inventory of a
	// variant-less kind such as managed validation.
	if contract, contractFound := RuntimeOperationContractForKind(kind); contractFound && len(contract.Variants) != 0 {
		return false, nil, nil, false, nil
	}
	// Existing/exact scope may still use a non-discriminated owner catalog.
	// Prospective authority cannot: a broad selector/constraint union is only
	// vocabulary, not a create grant.  The owner must publish the exact
	// kind/variant fact above.
	if policy == RuntimeOperationTargetPolicyProspectiveOwnerTarget {
		return false, append([]string(nil), inventory.SelectorRefs...), append([]string(nil), inventory.ConstraintRefs...), false, nil
	}
	// A catalog without discriminated facts is still explicit for a
	// non-variant kind's existing/exact scope.
	if variantID != "" {
		return false, nil, nil, false, nil
	}
	if policy == RuntimeOperationTargetPolicyExactTarget && len(inventory.TargetRefs) == 0 {
		return false, nil, nil, false, nil
	}
	if policy == RuntimeOperationTargetPolicyExistingOwnerScope && len(inventory.TargetRefs) == 0 && len(inventory.SelectorRefs) == 0 {
		return false, nil, nil, false, nil
	}
	return policy == RuntimeOperationTargetPolicyExactTarget || policy == RuntimeOperationTargetPolicyExistingOwnerScope,
		append([]string(nil), inventory.SelectorRefs...), append([]string(nil), inventory.ConstraintRefs...), false, nil
}

// RuntimeOperationAdmissibilityAllowsTargetPolicyForVariants applies one
// owner-published target policy to every sealed variant of an operation kind.
// It is deliberately a pure value helper: callers retain their own state
// ownership, while a mixed or missing variant fact fails closed instead of
// being widened through a kind-level selector union.
func RuntimeOperationAdmissibilityAllowsTargetPolicyForVariants(inventory RuntimeOperationAdmissibility, kind string, variantIDs []string, policy RuntimeOperationTargetPolicy) (allowed bool, selectorRefs, constraintRefs []string, factFound bool, err error) {
	inventory = inventory.Normalized()
	kind = CanonicalRuntimeBlockKind(kind)
	variantIDs = normalizeStrings(variantIDs)
	if len(variantIDs) == 0 {
		if contract, found := RuntimeOperationContractForKind(kind); found && len(contract.Variants) != 0 {
			for _, variant := range contract.Variants {
				variantIDs = append(variantIDs, variant.ID)
			}
			variantIDs = normalizeStrings(variantIDs)
		} else {
			return RuntimeOperationAdmissibilityAllowsTargetPolicy(inventory, kind, "", policy)
		}
	}
	var expectedSelectors []string
	var expectedConstraints []string
	for index, variantID := range variantIDs {
		variantAllowed, selectors, constraints, found, lookupErr := RuntimeOperationAdmissibilityAllowsTargetPolicy(inventory, kind, variantID, policy)
		if lookupErr != nil {
			return false, nil, nil, false, lookupErr
		}
		// A selected static variant without an exact owner fact has no target
		// authority. Do not fall back to a broad catalog declaration.
		if !found || !variantAllowed {
			return false, nil, nil, found, nil
		}
		if index == 0 {
			expectedSelectors = append([]string(nil), selectors...)
			expectedConstraints = append([]string(nil), constraints...)
			continue
		}
		// One candidate authorization cannot safely express different selector
		// vocabularies for multiple variants. The semantic planner may instead
		// seal one concrete variant per CWI.
		if !sameStrings(expectedSelectors, selectors) || !sameStrings(expectedConstraints, constraints) {
			return false, nil, nil, true, fmt.Errorf("runtime operation admissibility variants for %q have incompatible target policy facts", kind)
		}
	}
	return true, expectedSelectors, expectedConstraints, true, nil
}

func runtimeOperationAdmissibilityVariantAllowsTargetPolicy(variant RuntimeOperationAdmissibilityVariant, policy RuntimeOperationTargetPolicy) bool {
	policy = RuntimeOperationTargetPolicy(strings.TrimSpace(string(policy)))
	for _, value := range variant.Normalized().AllowedTargetPolicies {
		if value == policy {
			return true
		}
	}
	return false
}

func (a RuntimeOperationAdmissibility) Clone() RuntimeOperationAdmissibility {
	return genCloneRuntimeOperationAdmissibility(a)
}

func (a RuntimeOperationAdmissibility) Normalized() RuntimeOperationAdmissibility {
	a.PrerequisiteID = strings.TrimSpace(a.PrerequisiteID)
	a.SnapshotID = strings.TrimSpace(a.SnapshotID)
	a.AcquisitionBinding = strings.TrimSpace(a.AcquisitionBinding)
	a.OwnerModuleID = strings.TrimSpace(a.OwnerModuleID)
	a.OperationKinds = canonicalizeOperationKinds(a.OperationKinds)
	if len(a.OperationVariants) > 0 {
		variants := make([]RuntimeOperationAdmissibilityVariant, 0, len(a.OperationVariants))
		for _, raw := range a.OperationVariants {
			value := raw.Normalized()
			if value.Kind == "" {
				continue
			}
			variants = append(variants, value)
		}
		sort.Slice(variants, func(i, j int) bool {
			if variants[i].Kind != variants[j].Kind {
				return variants[i].Kind < variants[j].Kind
			}
			return variants[i].VariantID < variants[j].VariantID
		})
		a.OperationVariants = nilIfEmpty(variants)
	}
	a.TargetRefs = normalizeStrings(a.TargetRefs)
	a.TargetParameterBindings = normalizeRuntimeTargetParameterBindings(a.TargetParameterBindings)
	a.SelectorRefs = normalizeStrings(a.SelectorRefs)
	a.ConstraintRefs = normalizeStrings(a.ConstraintRefs)
	a.ValidationRecipeRefs = normalizeStrings(a.ValidationRecipeRefs)
	a.ValidationSurfaces = NormalizeRuntimeValidationSurfaces(a.ValidationSurfaces)
	a.OperationPolicies = NormalizeRuntimeOperationPolicyFacts(a.OperationPolicies)
	if len(a.MCPCapabilities) > 0 {
		caps := make([]RuntimeMCPCapabilityContext, 0, len(a.MCPCapabilities))
		for _, capability := range a.MCPCapabilities {
			caps = append(caps, SealMCPCapabilityEffect(genCloneRuntimeMCPCapabilityContext(capability)))
		}
		sort.Slice(caps, func(i, j int) bool {
			if caps[i].ServerID != caps[j].ServerID {
				return caps[i].ServerID < caps[j].ServerID
			}
			return caps[i].Name < caps[j].Name
		})
		a.MCPCapabilities = caps
	}
	a.ValidationRecipes = NormalizeRuntimeValidationRecipes(a.ValidationRecipes)
	if a.ValidationProofScope != nil {
		scope := a.ValidationProofScope.Normalized()
		a.ValidationProofScope = &scope
	}
	a.ObservedRevision = strings.TrimSpace(a.ObservedRevision)
	return a
}

func (a RuntimeOperationAdmissibility) Validate() error {
	_, err := validateAndNormalizeRuntimeOperationAdmissibility(a)
	return err
}

func validateAndNormalizeRuntimeOperationAdmissibility(a RuntimeOperationAdmissibility) (RuntimeOperationAdmissibility, error) {
	if err := ValidateRuntimeValidationRecipeProjection(a.ValidationRecipes); err != nil {
		return RuntimeOperationAdmissibility{}, fmt.Errorf("runtime operation admissibility validation recipes: %w", err)
	}
	// Preserve duplicate variant facts until validation. Silently canonicalizing
	// them would make two conflicting owner declarations replay as one fact.
	seenVariants := make(map[string]struct{}, len(a.OperationVariants))
	for _, raw := range a.OperationVariants {
		value := raw.Normalized()
		if value.Kind == "" {
			return RuntimeOperationAdmissibility{}, fmt.Errorf("runtime operation admissibility has a variant fact without operation kind")
		}
		key := value.Kind + "|" + value.VariantID
		if _, duplicate := seenVariants[key]; duplicate {
			return RuntimeOperationAdmissibility{}, fmt.Errorf("runtime operation admissibility has duplicate variant fact %q/%q", value.Kind, value.VariantID)
		}
		seenVariants[key] = struct{}{}
	}
	seenSurfaces := make(map[string]struct{}, len(a.ValidationSurfaces))
	validatedSurfaces := make([]RuntimeValidationSurface, 0, len(a.ValidationSurfaces))
	reviewInputVersions := make(map[string]string)
	for _, raw := range a.ValidationSurfaces {
		if raw.GenerationContext != nil && raw.GenerationContext.ObservedRevision != a.ObservedRevision {
			return RuntimeOperationAdmissibility{}, fmt.Errorf("validation generation context drifted from owner catalog revision")
		}
		value, err := validateAndNormalizeRuntimeValidationSurface(raw)
		if err != nil {
			return RuntimeOperationAdmissibility{}, err
		}
		if value.ID == "" {
			return RuntimeOperationAdmissibility{}, fmt.Errorf("runtime operation admissibility has a validation surface without identity")
		}
		if _, duplicate := seenSurfaces[value.ID]; duplicate {
			return RuntimeOperationAdmissibility{}, fmt.Errorf("runtime operation admissibility duplicates validation surface %q", value.ID)
		}
		seenSurfaces[value.ID] = struct{}{}
		validatedSurfaces = append(validatedSurfaces, value)
		recipe, _ := RuntimeValidationRecipeForID(a.ValidationRecipes, value.ID)
		for _, binding := range raw.ProofRequirementBindings {
			if recipe.InputReviewProtocolRef != "" && (binding.InputReview == nil || binding.InputReview.ProtocolRef != recipe.InputReviewProtocolRef) {
				return RuntimeOperationAdmissibility{}, fmt.Errorf("runtime owner catalog downgraded the sealed input review protocol")
			}
			if binding.InputReview != nil && recipe.InputReviewProtocolRef != binding.InputReview.ProtocolRef {
				return RuntimeOperationAdmissibility{}, fmt.Errorf("runtime owner catalog introduced an undeclared versioned input review protocol")
			}
			if binding.InputReview == nil {
				continue
			}
			if binding.InputReview.Recipe != nil && !reflect.DeepEqual(*binding.InputReview.Recipe, recipe) {
				return RuntimeOperationAdmissibility{}, fmt.Errorf("runtime owner input review method differs from its exact catalog recipe")
			}
			for _, file := range binding.InputReview.Files {
				if prior, found := reviewInputVersions[file.TargetRef]; found && prior != file.ContentHash {
					return RuntimeOperationAdmissibility{}, fmt.Errorf("runtime owner catalog has conflicting review input versions for %q", file.TargetRef)
				}
				reviewInputVersions[file.TargetRef] = file.ContentHash
			}
		}
	}
	if err := ValidateRuntimeOperationPolicyFacts(a.OperationPolicies); err != nil {
		return RuntimeOperationAdmissibility{}, err
	}
	if a.ValidationProofScope != nil {
		if err := a.ValidationProofScope.Validate(); err != nil {
			return RuntimeOperationAdmissibility{}, err
		}
	}
	// 逐项完整校验与规范化已产生 detached surface；保留原排序，不再次深拷贝同次未变正文。
	sort.SliceStable(validatedSurfaces, func(i, j int) bool { return validatedSurfaces[i].ID < validatedSurfaces[j].ID })
	a.ValidationSurfaces = nil
	a = a.Normalized()
	a.ValidationSurfaces = nilIfEmpty(validatedSurfaces)
	if err := validateRuntimeTargetParameterBindings(a.TargetParameterBindings, a.OwnerModuleID, a.OperationKinds, a.TargetRefs); err != nil {
		return RuntimeOperationAdmissibility{}, err
	}
	if a.PrerequisiteID == "" || a.SnapshotID == "" || a.OwnerModuleID == "" || len(a.OperationKinds) == 0 || a.ObservedRevision == "" {
		return RuntimeOperationAdmissibility{}, fmt.Errorf("runtime operation admissibility requires identity, owner, kinds and revision")
	}
	for _, kind := range a.OperationKinds {
		descriptor, ok := RuntimeOperationDescriptorForKind(kind)
		if !ok || descriptor.OwnerModuleID != a.OwnerModuleID {
			return RuntimeOperationAdmissibility{}, fmt.Errorf("runtime operation admissibility kind %q does not belong to owner %q", kind, a.OwnerModuleID)
		}
	}
	for _, variant := range a.OperationVariants {
		if err := variant.Validate(a.OwnerModuleID, a.OperationKinds, a.SelectorRefs, a.ConstraintRefs); err != nil {
			return RuntimeOperationAdmissibility{}, err
		}
	}
	if len(a.ValidationRecipes) > 0 {
		if a.OwnerModuleID != RuntimeModuleShell || !runtimeOperationKindsContain(a.OperationKinds, RuntimeBlockKindManagedValidationSession) {
			return RuntimeOperationAdmissibility{}, fmt.Errorf("runtime operation admissibility validation recipes require Shell managed-validation inventory")
		}
	}
	if a.ValidationProofScope != nil {
		if a.OwnerModuleID != RuntimeModuleShell || !runtimeOperationKindsContain(a.OperationKinds, RuntimeBlockKindManagedValidationSession) {
			return RuntimeOperationAdmissibility{}, fmt.Errorf("runtime operation admissibility validation proof scope requires Shell managed-validation inventory")
		}
	}
	if len(a.ValidationSurfaces) > 0 {
		for _, surface := range a.ValidationSurfaces {
			if surface.OwnerModuleID != a.OwnerModuleID || !runtimeOperationKindsContain(a.OperationKinds, surface.OperationKind) {
				return RuntimeOperationAdmissibility{}, fmt.Errorf("runtime validation surface %q is outside owner operation inventory", surface.ID)
			}
			if surface.ProspectiveTargetSatisfactionConstraint != nil {
				constraint := surface.ProspectiveTargetSatisfactionConstraint.Normalized()
				if constraint.CatalogObservedRevision != a.ObservedRevision {
					return RuntimeOperationAdmissibility{}, fmt.Errorf("runtime validation surface %q prospective target constraint catalog revision mismatch", surface.ID)
				}
			}
			for _, preparation := range surface.ProofRequirementPreparations {
				constraint := preparation.ProspectiveTargetSatisfactionConstraint.Normalized()
				if constraint.CatalogObservedRevision != a.ObservedRevision {
					return RuntimeOperationAdmissibility{}, fmt.Errorf("runtime validation surface %q proof preparation catalog revision mismatch", surface.ID)
				}
			}
			for _, unavailable := range surface.ProofRequirementUnavailabilities {
				if unavailable.OriginalDiagnostic == nil || unavailable.OriginalDiagnostic.ObservedRevision != a.ObservedRevision {
					return RuntimeOperationAdmissibility{}, fmt.Errorf("runtime validation surface %q proof unavailability catalog revision mismatch", surface.ID)
				}
			}
		}
		if selectable := runtimeSelectableValidationRecipeRefsCanonical(a.ValidationSurfaces); !sameStrings(selectable, a.ValidationRecipeRefs) {
			return RuntimeOperationAdmissibility{}, fmt.Errorf("runtime operation admissibility validation recipe refs do not match selectable validation surfaces")
		}
	}
	for _, policy := range a.OperationPolicies {
		if policy.OwnerModuleID != a.OwnerModuleID || !runtimeOperationKindsContain(a.OperationKinds, policy.OperationKind) {
			return RuntimeOperationAdmissibility{}, fmt.Errorf("runtime operation policy fact %q is outside owner operation inventory", policy.ID)
		}
	}
	if expected := stableRuntimeOperationAdmissibilitySnapshotIDCanonical(a); a.SnapshotID != expected {
		return RuntimeOperationAdmissibility{}, fmt.Errorf("runtime operation admissibility snapshot identity mismatch")
	}
	return a, nil
}

func runtimeOperationKindsContain(values []string, wanted string) bool {
	wanted = CanonicalRuntimeBlockKind(wanted)
	for _, value := range values {
		if CanonicalRuntimeBlockKind(value) == wanted {
			return true
		}
	}
	return false
}

func StableRuntimeOperationAdmissibilitySnapshotID(value RuntimeOperationAdmissibility) string {
	value = value.Normalized()
	return stableRuntimeOperationAdmissibilitySnapshotIDCanonical(value)
}

// stableRuntimeOperationAdmissibilitySnapshotIDCanonical hashes a value that
// has already passed the catalog's canonicalization boundary. Keeping this
// helper private prevents callers from bypassing raw fail-closed validation.
func stableRuntimeOperationAdmissibilitySnapshotIDCanonical(value RuntimeOperationAdmissibility) string {
	h := newRuntimeHashWriter()
	writeHashString(h, value.PrerequisiteID)
	writeHashString(h, value.OwnerModuleID)
	writeHashString(h, value.AcquisitionBinding)
	writeHashStrings(h, value.OperationKinds)
	for _, variant := range value.OperationVariants {
		writeHashString(h, variant.Kind)
		writeHashString(h, variant.VariantID)
		for _, policy := range variant.AllowedTargetPolicies {
			writeHashString(h, string(policy))
		}
		writeHashStrings(h, variant.SelectorRefs)
		writeHashStrings(h, variant.ConstraintRefs)
	}
	writeHashStrings(h, value.TargetRefs)
	writeRuntimeTargetParameterBindingsHash(h, value.TargetParameterBindings)
	writeHashStrings(h, value.SelectorRefs)
	writeHashStrings(h, value.ConstraintRefs)
	writeHashStrings(h, value.ValidationRecipeRefs)
	if value.ValidationProofScope != nil {
		writeHashString(h, "validation-proof-scope/v1")
		scopeIDs := make([]string, 0, len(value.ValidationProofScope.CoverageWorkItemIDs))
		for _, coverageID := range value.ValidationProofScope.CoverageWorkItemIDs {
			scopeIDs = append(scopeIDs, string(coverageID))
		}
		writeHashStrings(h, scopeIDs)
	}
	for _, surface := range value.ValidationSurfaces {
		if c := surface.GenerationContext; c != nil {
			writeHashString(h, c.Version)
			writeHashString(h, c.ContractRef)
			writeHashString(h, c.ObservedRevision)
			writeHashString(h, string(c.Outcome))
			for _, file := range c.Files {
				writeHashString(h, file.TargetRef)
				writeHashString(h, file.Content)
				writeHashString(h, file.ContentHash)
			}
		}
		if env := surface.ExecutionEnvironment; env != nil {
			writeHashString(h, "surface-execution-environment/v1")
			writeHashStrings(h, []string{
				env.ProcessPrivilege,
				env.WorkspaceIsolation,
				env.UnprivilegedUserNamespace,
				env.NetworkScope,
				env.VCSMetadata,
				env.NestedCommandScope,
				env.BehaviorCoverageObservation,
				env.ProcessEnvironment,
				env.ExternalExecutionScope,
				env.WorkspaceMutation,
			})
		}
		writeRuntimeValidationInputTargetsHash(h, surface)
		writeHashString(h, surface.ID)
		writeHashString(h, surface.OwnerModuleID)
		writeHashString(h, surface.OperationKind)
		writeHashString(h, string(surface.Readiness))
		writeHashString(h, surface.ReadinessReason)
		writeHashString(h, surface.InputSchemaHash)
		writeHashString(h, surface.InputBindingRef)
		writeHashString(h, surface.PrerequisiteRef)
		writeHashString(h, surface.ProspectiveSatisfactionContractRef)
		if surface.ProspectiveTargetSatisfactionConstraint == nil {
			writeHashString(h, "no-prospective-target-satisfaction-constraint")
		} else {
			writeHashString(h, stableRuntimeProspectiveTargetSatisfactionConstraintHashCanonical(*surface.ProspectiveTargetSatisfactionConstraint))
		}
		writeHashStrings(h, surface.CheckRefs)
		writeHashString(h, string(surface.ProofApplicability))
		if surface.RequireExactRecipeSelection {
			writeHashString(h, "require-exact-recipe-selection/v1")
		}
		for _, binding := range surface.ProofRequirementBindings {
			if binding.InputReview != nil {
				writeHashString(h, RuntimeValidationInputReviewProtocol)
				writeHashString(h, binding.InputReview.Hash)
			}
			writeHashString(h, binding.RequirementHash)
			writeHashString(h, binding.DefinitionRevision)
			writeHashString(h, string(binding.CoverageWorkItemID))
			writeHashString(h, binding.DeclarationRef)
			writeHashString(h, binding.ValidationRecipeID)
			writeHashStrings(h, binding.RequiredCheckRefs)
			for _, attestation := range binding.CheckAttestations {
				writeHashString(h, attestation.RequiredCheckRef)
				writeHashString(h, attestation.ObservationProtocolRef)
				writeHashString(h, attestation.NativeCheckRef)
				writeRuntimeSupplementalNativeCheckHash(h, attestation)
				writeRuntimeValidationExecutionRequirementHash(h, attestation)
			}
		}
		for _, preparation := range surface.ProofRequirementPreparations {
			if len(preparation.SourceObligationChecks) != 0 {
				writeHashString(h, "proof-preparation-source-checks/v1")
				for _, source := range preparation.SourceObligationChecks {
					writeHashStrings(h, []string{source.InventoryHash, source.ObligationID, source.RequirementID, source.VerificationID, source.Criterion, source.Declaration, source.CheckRef})
				}
			}
			if len(preparation.LineageAssertions) != 0 {
				writeHashString(h, "proof-preparation-lineage-assertions/v1")
				for _, assertion := range preparation.LineageAssertions {
					writeHashStrings(h, []string{
						assertion.RuleHash,
						StableRuntimeLineageAssertionRuleHash(assertion.Rule),
						assertion.DeclarationRef,
						string(assertion.CoverageWorkItemID),
						assertion.SourceScope,
						assertion.SourceID,
						assertion.SourceTextHash,
					})
				}
			}
			writeHashString(h, preparation.RequirementHash)
			writeHashString(h, preparation.DefinitionRevision)
			writeHashString(h, string(preparation.CoverageWorkItemID))
			writeHashString(h, preparation.DeclarationRef)
			writeHashString(h, preparation.ValidationRecipeID)
			writeHashString(h, preparation.TargetRef)
			for _, attestation := range preparation.CheckAttestations {
				writeHashString(h, attestation.RequiredCheckRef)
				writeHashString(h, attestation.ObservationProtocolRef)
				writeHashString(h, attestation.NativeCheckRef)
				writeRuntimeSupplementalNativeCheckHash(h, attestation)
				writeRuntimeValidationExecutionRequirementHash(h, attestation)
			}
			writeHashString(h, stableRuntimeProspectiveTargetSatisfactionConstraintHashCanonical(preparation.ProspectiveTargetSatisfactionConstraint))
			if preparation.OriginalDiagnostic != nil {
				writeHashString(h, "proof-preparation-original-diagnostic/v1")
				writeHashString(h, StableRuntimeFeedbackHash(RuntimeFeedback{OriginalDiagnostic: preparation.OriginalDiagnostic}))
			}
			if preparation.ContentContractRef != "" {
				writeHashString(h, "proof-preparation-content-contract-ref/v1")
				writeHashString(h, preparation.ContentContractRef)
			}
		}
		for _, contract := range surface.PreparationContentContracts {
			writeHashString(h, "surface-preparation-content-contract/v1")
			writeHashStrings(h, []string{contract.Ref, contract.Requirements})
		}
		writeRuntimeValidationProofUnavailabilitiesHash(h, surface.ProofRequirementUnavailabilities)
		writeHashString(h, string(surface.EffectScope))
		writeHashString(h, string(surface.IdempotencyClass))
	}
	for _, policy := range value.OperationPolicies {
		writeHashString(h, policy.ID)
		writeHashString(h, policy.OwnerModuleID)
		writeHashString(h, policy.OperationKind)
		writeHashString(h, policy.SubjectRef)
		for _, match := range policy.ParameterMatches {
			writeHashString(h, match.Name)
			if match.String != nil {
				writeHashString(h, "string:"+*match.String)
			}
			if match.Boolean != nil {
				writeHashString(h, fmt.Sprintf("boolean:%t", *match.Boolean))
			}
		}
		writeHashString(h, string(policy.EffectScope))
		writeHashString(h, string(policy.IdempotencyClass))
	}
	for _, capability := range value.MCPCapabilities {
		writeHashString(h, string(capability.ID))
		writeHashString(h, string(capability.ServerID))
		writeHashString(h, capability.Kind)
		writeHashString(h, capability.OperationKind)
		writeHashString(h, capability.Name)
		writeHashString(h, capability.EffectScope)
		writeHashString(h, capability.IdempotencyClass)
		writeHashString(h, fmt.Sprintf("%t", capability.Enabled))
		writeHashString(h, capability.Status)
	}
	for _, recipe := range value.ValidationRecipes {
		writeHashString(h, recipe.ID)
		writeHashString(h, recipe.AdapterRef)
		writeRuntimeValidationRecipeInputReviewHash(h, recipe)
		writeHashString(h, recipe.Command)
		writeHashStrings(h, recipe.Args)
		writeHashString(h, fmt.Sprintf("%d", recipe.TimeoutMillis))
	}
	writeHashString(h, value.ObservedRevision)
	return "operation-admissibility-" + hex.EncodeToString(h.Sum(nil))[:20]
}

type RuntimeCapabilityStateDisposition string

const (
	RuntimeCapabilityStateReady            RuntimeCapabilityStateDisposition = "ready"
	RuntimeCapabilityStateSequenceRequired RuntimeCapabilityStateDisposition = "operation_sequence_required"
	RuntimeCapabilityStateGovernance       RuntimeCapabilityStateDisposition = "governance_required"
	RuntimeCapabilityStateUnavailable      RuntimeCapabilityStateDisposition = "unavailable"
	RuntimeCapabilityStateUnknown          RuntimeCapabilityStateDisposition = "unknown"
)

type RuntimeRequiredOperationVariant struct {
	RequirementID string
	Kind          string
	VariantID     string
	// TargetRef binds this required operation to one exact target. It remains
	// empty for targetless owner sequences. A bounded prospective all-of
	// acquisition uses one requirement per target so a partial candidate cannot
	// consume the single acquisition transaction.
	TargetRef               string
	DependsOnRequirementIDs []string
	Reason                  string
}

// CloneRequiredOperationVariants detaches the nested dependency slices while
// preserving the canonical Runtime value used by read projections.
func CloneRequiredOperationVariants(values []RuntimeRequiredOperationVariant) []RuntimeRequiredOperationVariant {
	if values == nil {
		return []RuntimeRequiredOperationVariant{}
	}
	return cloneRuntimeStateRawSlice(values, RuntimeRequiredOperationVariant.Clone)
}

type RuntimeCapabilityStateSnapshot struct {
	RequirementID  string
	SnapshotID     string
	AcquisitionKey string
	// AcquisitionBinding is the opaque binding emitted by the owner for this
	// persisted acquisition. It may equal AcquisitionKey, but consumers must
	// compare it only as an opaque value.
	AcquisitionBinding  string
	OwnerModuleID       string
	CapabilityStateKind string
	SubjectRef          string
	ObservedRevision    string
	// WorkspaceTreeRevision is the File-owner revision observed alongside a
	// capability state that reads workspace contents. It is distinct from the
	// capability owner's repository revision and keeps cross-owner freshness
	// dependencies exact after a durable File effect.
	WorkspaceTreeRevision     string
	ContentHash               string
	Disposition               RuntimeCapabilityStateDisposition
	RequiredOperationSequence []RuntimeRequiredOperationVariant
	PendingTargetRefs         []string `json:",omitempty"`
	QueryReceiptRef           string
	ObservedAt                string
	InvalidatedByReceiptRefs  []string
}

type WorkspaceManifest struct {
	Revision   string
	TargetRefs []string
}

type SnapshotContentState string

const (
	SnapshotContentStateComplete  SnapshotContentState = "complete"
	SnapshotContentStateMissing   SnapshotContentState = "missing"
	SnapshotContentStateTruncated SnapshotContentState = "truncated"
	SnapshotContentStateBinary    SnapshotContentState = "binary"
	SnapshotContentStateRedacted  SnapshotContentState = "redacted"
)

type TargetSnapshot struct {
	TargetRef    string
	Content      string
	ContentHash  string
	ContentState SnapshotContentState
	Size         int64
	LineCount    int
	ObservedAt   string
}

// RuntimeTargetSelection is a bounded, read-only owner observation for a
// direct-evidence focus without explicit target refs. It never encodes an
// operation, action, progress decision, or a guessed path: the owner reports
// a selected existing target, an empty-workspace creation scope, or an
// unresolved inventory fact, and SM-2 decides what to do with that fact.
type RuntimeTargetSelectionDisposition string

const (
	RuntimeTargetSelectionSelected RuntimeTargetSelectionDisposition = "selected"
	// RuntimeTargetSelectionCreate authorizes a creation candidate within an
	// owner-observed empty workspace. It carries an SM-2 binding-sealed
	// prospective path; File validates that path against its
	// workspace boundary and operation admissibility inventory.
	RuntimeTargetSelectionCreate RuntimeTargetSelectionDisposition = "create"
	// RuntimeTargetSelectionScope binds either a bounded complete File
	// feasibility inventory or a profile-declared empty-workspace creation
	// scope. It is not a concrete repair target or a filename heuristic: a
	// candidate still proposes concrete operations and their owner validates
	// every target against the sealed admissibility inventory.
	RuntimeTargetSelectionScope     RuntimeTargetSelectionDisposition = "scope"
	RuntimeTargetSelectionAbsent    RuntimeTargetSelectionDisposition = "absent"
	RuntimeTargetSelectionAmbiguous RuntimeTargetSelectionDisposition = "ambiguous"
	// RuntimeTargetSelectionUnsupported records that the queried owner does not
	// implement the declared selector. It is a typed owner observation, not a
	// transport or contract failure; SM-2 decides the resulting unresolved
	// target outcome without requesting a provider candidate.
	RuntimeTargetSelectionUnsupported RuntimeTargetSelectionDisposition = "unsupported"
)

type RuntimeTargetSelection struct {
	PrerequisiteID        string
	SnapshotID            string
	OwnerModuleID         string
	TargetRole            string
	SelectorRef           string
	SelectorOwnerRef      string
	SelectorSubjectRef    string
	SelectorCandidateRefs []string
	// ProspectiveTargetAllOfConstraintRefs echoes the exact mandatory pre-seal
	// declaration that File accepted for this selector observation.
	ProspectiveTargetAllOfConstraintRefs []string
	Disposition                          RuntimeTargetSelectionDisposition
	TargetRefs                           []string
	CandidateTargetRefs                  []string
	// ProspectiveTargetRef is the single concrete candidate used by the ordinary
	// File-owner target-selection prerequisite. Bounded semantic acquisition is
	// sealed separately as CoverageEvidenceBinding.ProspectiveTargetRefs and
	// does not pass through this single-target discovery record.
	ProspectiveTargetRef string
	// CandidateCount is observed before the bounded candidate projection. It
	// prevents a max-items=1 context from turning a multi-target workspace into
	// a false unique selection.
	CandidateCount   int
	ObservedRevision string
}

func (s RuntimeTargetSelection) Normalized() RuntimeTargetSelection {
	s.PrerequisiteID = strings.TrimSpace(s.PrerequisiteID)
	s.SnapshotID = strings.TrimSpace(s.SnapshotID)
	s.OwnerModuleID = strings.TrimSpace(s.OwnerModuleID)
	s.TargetRole = strings.TrimSpace(s.TargetRole)
	s.SelectorRef = strings.TrimSpace(s.SelectorRef)
	s.SelectorOwnerRef = strings.TrimSpace(s.SelectorOwnerRef)
	s.SelectorSubjectRef = strings.TrimSpace(s.SelectorSubjectRef)
	s.SelectorCandidateRefs = normalizeStrings(s.SelectorCandidateRefs)
	s.ProspectiveTargetAllOfConstraintRefs = NormalizeRuntimeProspectiveTargetAllOfConstraintRefs(s.ProspectiveTargetAllOfConstraintRefs)
	s.Disposition = RuntimeTargetSelectionDisposition(strings.TrimSpace(string(s.Disposition)))
	s.TargetRefs = normalizeStrings(s.TargetRefs)
	s.CandidateTargetRefs = normalizeStrings(s.CandidateTargetRefs)
	s.ProspectiveTargetRef = strings.TrimSpace(s.ProspectiveTargetRef)
	if s.CandidateCount < 0 {
		s.CandidateCount = 0
	}
	s.ObservedRevision = strings.TrimSpace(s.ObservedRevision)
	return s
}

func (s RuntimeTargetSelection) Validate() error {
	s = s.Normalized()
	if s.PrerequisiteID == "" || s.SnapshotID == "" || s.OwnerModuleID == "" || s.TargetRole == "" || s.SelectorRef == "" || s.ObservedRevision == "" {
		return fmt.Errorf("runtime target selection requires identity, owner, role, selector and revision")
	}
	if err := ValidateRuntimeProspectiveTargetAllOfConstraintRefs(s.ProspectiveTargetAllOfConstraintRefs); err != nil {
		return err
	}
	if len(s.ProspectiveTargetAllOfConstraintRefs) != 0 && (s.SelectorOwnerRef == "" || s.SelectorSubjectRef == "") {
		return fmt.Errorf("runtime target selection prospective all-of declaration requires selector owner and subject")
	}
	switch s.Disposition {
	case RuntimeTargetSelectionSelected:
		if s.CandidateCount != 1 || len(s.TargetRefs) != 1 || len(s.CandidateTargetRefs) != 1 || s.TargetRefs[0] != s.CandidateTargetRefs[0] {
			return fmt.Errorf("selected runtime target selection requires exactly one matching target")
		}
	case RuntimeTargetSelectionCreate:
		if s.CandidateCount != 0 || len(s.TargetRefs) != 0 || len(s.CandidateTargetRefs) != 0 {
			return fmt.Errorf("create runtime target selection requires an empty owner inventory")
		}
		if s.ProspectiveTargetRef == "" {
			return fmt.Errorf("create runtime target selection requires an SM-2 binding-sealed prospective target")
		}
	case RuntimeTargetSelectionScope:
		if s.CandidateCount == 0 {
			if len(s.TargetRefs) != 0 || len(s.CandidateTargetRefs) != 0 || s.ProspectiveTargetRef != "" || s.SelectorOwnerRef == "" || s.SelectorSubjectRef == "" {
				return fmt.Errorf("empty workspace scope requires a profile owner and subject without selected or prospective targets")
			}
		} else if s.CandidateCount < 2 || len(s.TargetRefs) != s.CandidateCount || len(s.CandidateTargetRefs) != s.CandidateCount || !sameStrings(s.TargetRefs, s.CandidateTargetRefs) {
			return fmt.Errorf("scope runtime target selection requires a complete bounded target set")
		}
	case RuntimeTargetSelectionAbsent:
		if s.CandidateCount != 0 || len(s.TargetRefs) != 0 || len(s.CandidateTargetRefs) != 0 {
			return fmt.Errorf("absent runtime target selection cannot contain targets")
		}
	case RuntimeTargetSelectionAmbiguous:
		if s.CandidateCount < 2 || len(s.TargetRefs) != 0 || len(s.CandidateTargetRefs) == 0 || len(s.CandidateTargetRefs) > s.CandidateCount {
			return fmt.Errorf("ambiguous runtime target selection requires bounded candidate targets and no selected target")
		}
	case RuntimeTargetSelectionUnsupported:
		if s.CandidateCount != 0 || len(s.TargetRefs) != 0 || len(s.CandidateTargetRefs) != 0 {
			return fmt.Errorf("unsupported runtime target selection cannot contain owner inventory targets")
		}
	default:
		return fmt.Errorf("runtime target selection has invalid disposition %q", s.Disposition)
	}
	if expected := StableRuntimeTargetSelectionSnapshotID(s); s.SnapshotID != expected {
		return fmt.Errorf("runtime target selection snapshot identity mismatch")
	}
	return nil
}

func StableRuntimeTargetSelectionSnapshotID(value RuntimeTargetSelection) string {
	value = value.Normalized()
	h := newRuntimeHashWriter()
	writeHashString(h, value.PrerequisiteID)
	writeHashString(h, value.OwnerModuleID)
	writeHashString(h, value.TargetRole)
	writeHashString(h, value.SelectorRef)
	writeHashString(h, value.SelectorOwnerRef)
	writeHashString(h, value.SelectorSubjectRef)
	writeHashStrings(h, value.SelectorCandidateRefs)
	writeHashStrings(h, value.ProspectiveTargetAllOfConstraintRefs)
	writeHashString(h, string(value.Disposition))
	writeHashStrings(h, value.TargetRefs)
	writeHashStrings(h, value.CandidateTargetRefs)
	writeHashString(h, value.ProspectiveTargetRef)
	writeHashString(h, fmt.Sprintf("%d", value.CandidateCount))
	writeHashString(h, value.ObservedRevision)
	return "target-selection-" + hex.EncodeToString(h.Sum(nil))[:20]
}

// SameRuntimeTargetSelectorCandidateRefs compares the canonical bounded
// candidate declaration carried across activation, prerequisite and owner
// observation contracts. It is deliberately a pure value helper: ownership
// and semantic interpretation remain outside the runtime contract package.
func SameRuntimeTargetSelectorCandidateRefs(left, right []string) bool {
	return sameStrings(normalizeStrings(left), normalizeStrings(right))
}

func (s TargetSnapshot) Complete() bool {
	return s.ContentState == SnapshotContentStateComplete && s.ContentHash != ""
}

type FailureTarget struct {
	Signature         string
	TargetRefs        []string
	TargetObservation *RuntimeFailureTargetObservation
}

type ValidationScratch struct {
	Reference string
	Revision  string
}

// ProviderCeiling seals the provider/model capability budget for one Runtime Run.
// Runtime core only checks identity, positive ceilings, and revision presence.
// Budget derivation remains owned by blocks/llm.
type ProviderCeiling struct {
	Selection                ProviderInferenceSelection
	ReasoningDefaultEffort   string   `json:"reasoningDefaultEffort,omitempty"`
	ReasoningEfforts         []string `json:"reasoningEfforts,omitempty"`
	ContextWindowTokens      int
	ProviderMaxOutputTokens  int
	EffectiveMaxOutputTokens int
	MaxInputTokens           int
	MaxBytes                 int
	CapabilityRevision       string
	ConfigurationRevision    string
}

func (c ProviderCeiling) Normalized() ProviderCeiling {
	c.Selection = c.Selection.Normalized()
	c.ReasoningDefaultEffort = strings.TrimSpace(c.ReasoningDefaultEffort)
	if len(c.ReasoningEfforts) > 0 {
		seen := make(map[string]struct{}, len(c.ReasoningEfforts))
		normalized := make([]string, 0, len(c.ReasoningEfforts))
		for _, effort := range c.ReasoningEfforts {
			effort = strings.TrimSpace(effort)
			if effort == "" {
				continue
			}
			if _, exists := seen[effort]; exists {
				continue
			}
			seen[effort] = struct{}{}
			normalized = append(normalized, effort)
		}
		if len(normalized) == 0 {
			c.ReasoningEfforts = nil
		} else {
			c.ReasoningEfforts = normalized
		}
	}
	c.CapabilityRevision = strings.TrimSpace(c.CapabilityRevision)
	c.ConfigurationRevision = strings.TrimSpace(c.ConfigurationRevision)
	return c
}

func (c ProviderCeiling) Validate() error {
	c = c.Normalized()
	if err := c.Selection.Validate(); err != nil {
		return fmt.Errorf("provider ceiling selection: %w", err)
	}
	if err := validateProviderReasoningEffortValue("provider ceiling default reasoning effort", c.ReasoningDefaultEffort); err != nil {
		return err
	}
	for _, effort := range c.ReasoningEfforts {
		if err := validateProviderReasoningEffortValue("provider ceiling reasoning effort", effort); err != nil {
			return err
		}
	}
	if c.ContextWindowTokens <= 0 || c.ProviderMaxOutputTokens <= 0 || c.EffectiveMaxOutputTokens <= 0 || c.MaxInputTokens <= 0 || c.MaxBytes <= 0 {
		return fmt.Errorf("provider ceiling requires positive token and byte ceilings")
	}
	if c.MaxInputTokens+c.EffectiveMaxOutputTokens > c.ContextWindowTokens {
		return fmt.Errorf("provider ceiling max input plus effective max output exceeds context window")
	}
	if c.CapabilityRevision == "" || c.ConfigurationRevision == "" {
		return fmt.Errorf("provider ceiling requires capability and configuration revision")
	}
	return nil
}

func SameProviderCeiling(left *ProviderCeiling, right *ProviderCeiling) bool {
	if left == nil || right == nil {
		return left == right
	}
	l := left.Normalized()
	r := right.Normalized()
	return l.Selection.Same(r.Selection) &&
		l.ReasoningDefaultEffort == r.ReasoningDefaultEffort &&
		reflect.DeepEqual(l.ReasoningEfforts, r.ReasoningEfforts) &&
		l.ContextWindowTokens == r.ContextWindowTokens &&
		l.ProviderMaxOutputTokens == r.ProviderMaxOutputTokens &&
		l.EffectiveMaxOutputTokens == r.EffectiveMaxOutputTokens &&
		l.MaxInputTokens == r.MaxInputTokens &&
		l.MaxBytes == r.MaxBytes &&
		l.CapabilityRevision == r.CapabilityRevision &&
		l.ConfigurationRevision == r.ConfigurationRevision
}

type RequiredOutputContract struct {
	AcceptedKinds []string
	// ImplementationWorkBindingHash is the private working commitment, never
	// a terminal coverage binding or validation-repair permission.
	ImplementationWorkBindingHash string
	AcceptedOperationVariants     []RuntimeOperationVariantRef
	// AcceptedEffectScopes are the effect scopes that may appear in a sealed candidate.
	// RequiredEffectScopes must be satisfied by at least one operation for state-change.
	AcceptedEffectScopes  []RuntimeEffectScope
	RequiredEffectScopes  []RuntimeEffectScope
	RequiredEvidenceKinds []string
	CoverageWorkItemIDs   []common.CoverageWorkItemID
	TargetRefs            []string
	// RepairClosureID binds this action-level output to the persisted SM-2
	// repair objective. It is empty for ordinary, non-repair decisions.
	RepairClosureID string
	// RepairPurpose is the typed SM-2 purpose copied into a need_state_change
	// pre-seal candidate manifest. It makes an admission-time repair commitment
	// mandatory without consulting a later mutable directive. The subsequent
	// fresh-validation phase retains RepairClosureID and clears RepairPurpose.
	RepairPurpose             RuntimeDispatchRepairPurpose
	PrerequisiteIDs           []string
	RequiredOperationSequence []RuntimeRequiredOperationVariant
}

type AuthoritySnapshot struct {
	ID                        string
	WorkspaceID               common.WorkspaceID
	RunID                     common.RunID
	State                     ConvergenceState
	FocusID                   string
	RequiredOutputHash        string
	DefinitionRevision        string
	EvidenceRevision          string
	CapabilityStateHash       string
	PrerequisiteFreshnessHash string
	OperationContractRevision string
	AuthorityInputID          string
	AuthorityInput            RuntimeEquivalentAuthorityInputIdentity
	Attempt                   int
}

// RuntimeTerminalDecision is the terminal detail sealed by SM-2.  It
// deliberately carries no outcome kind: the terminal kind is an SM-4 delivery
// fact derived from the canonical convergence state (or an SM-1
// administrative termination record), not a second persisted decision.
type RuntimeTerminalDecision struct {
	Code    string
	Summary string
	// Audit-only cause sealed by SM-2 from exact-current owner facts. It cannot
	// choose a transition or authorize another acquisition.
	OriginalDiagnostic *RuntimeOriginalDiagnostic `json:",omitempty"`
}

// TerminalOutcomeKind is the one terminal identity that crosses the SM-4
// Result -> Workspace -> Run delivery saga.
type TerminalOutcomeKind string

const (
	TerminalOutcomeKindCompleted  TerminalOutcomeKind = "completed"
	TerminalOutcomeKindFailed     TerminalOutcomeKind = "failed"
	TerminalOutcomeKindCancelled  TerminalOutcomeKind = "cancelled"
	TerminalOutcomeKindSuperseded TerminalOutcomeKind = "superseded"
)

// TerminalOutcome is sealed only for terminal delivery. It must never be
// embedded in RuntimeDecision: SM-2 persists its canonical ConvergenceState
// and terminal detail, while SM-4 owns this delivery identity.
type TerminalOutcome struct {
	Kind    TerminalOutcomeKind
	Code    string
	Summary string
}

type RuntimeDecision struct {
	State             ConvergenceState
	Focus             CoverageFocus
	RequiredOutput    RequiredOutputContract
	Prerequisites     []RuntimePrerequisite
	AuthoritySnapshot AuthoritySnapshot
	Terminal          *RuntimeTerminalDecision
}

type AuthorityTransaction struct {
	AuthoritySnapshotID       string
	FocusID                   string
	State                     ConvergenceState
	RequiredOutputHash        string
	DefinitionRevision        string
	EvidenceRevision          string
	CapabilityStateHash       string
	PrerequisiteFreshnessHash string
	OperationContractRevision string
	AuthorityInputID          string
	Attempt                   int
}

func pickNormalizedSlice[T any](orig, norm []T, preserveEqual bool) []T {
	if preserveEqual && runtimeRawEqual(orig, norm) {
		return clipRuntimeStateRawSliceCap(orig)
	}
	return norm
}

func pickNormalizedValue[T any](orig, norm T, preserveEqual bool) T {
	if preserveEqual && runtimeRawEqual(orig, norm) {
		return orig
	}
	return norm
}

func (f RuntimeFacts) Normalized() RuntimeFacts {
	return f.normalize(false)
}

// NormalizedPreservingEqual canonicalizes RuntimeFacts like Normalized while
// preserving original capacity-clipped backing arrays for subfields that are
// already in canonical form. Used by the reducer so untouched multi-megabyte
// ledgers keep pointer identity across aggregate transitions.
func (f RuntimeFacts) NormalizedPreservingEqual() RuntimeFacts {
	return f.normalize(true)
}

func (f RuntimeFacts) normalize(preserveEqual bool) RuntimeFacts {
	f.DefinitionRevision = strings.TrimSpace(f.DefinitionRevision)
	f.CWILedgerSchemaVersion = strings.TrimSpace(f.CWILedgerSchemaVersion)
	f.DefinitionSeed = pickNormalizedValue(f.DefinitionSeed, f.DefinitionSeed.Clone(), preserveEqual)
	f.DefinitionFocuses = pickNormalizedSlice(f.DefinitionFocuses, NormalizeRuntimeDefinitionFocuses(f.DefinitionFocuses), preserveEqual)
	f.EvidenceRevision = strings.TrimSpace(f.EvidenceRevision)
	f.ResourceMutationEvidenceRevision = strings.TrimSpace(f.ResourceMutationEvidenceRevision)
	f.Focus = f.Focus.Normalized()
	f.RemainingFocuses = pickNormalizedSlice(f.RemainingFocuses, normalizeCoverageFocusQueue(f.RemainingFocuses), preserveEqual)
	f.CompletedFocuses = pickNormalizedSlice(f.CompletedFocuses, normalizeCoverageFocusQueue(f.CompletedFocuses), preserveEqual)
	f.CWISuspensions = pickNormalizedSlice(f.CWISuspensions, CloneRuntimeCWISuspensions(f.CWISuspensions), preserveEqual)
	if preserveEqual {
		f.Evidence.Accepted = NormalizeEvidenceFactsPreservingEqual(f.Evidence.Accepted)
		f.Evidence.Rejected = NormalizeEvidenceFactsPreservingEqual(f.Evidence.Rejected)
	} else {
		f.Evidence.Accepted = normalizeEvidenceFacts(f.Evidence.Accepted)
		f.Evidence.Rejected = normalizeEvidenceFacts(f.Evidence.Rejected)
	}
	if f.EvidenceApplicabilityDependencyPool != nil && len(f.EvidenceApplicabilityDependencyPool) == 0 {
		f.EvidenceApplicabilityDependencyPool = []RuntimeOwnerRevisionSetPoolEntry{}
	} else {
		f.EvidenceApplicabilityDependencyPool = clipRuntimeStateRawSliceCap(f.EvidenceApplicabilityDependencyPool)
	}
	if f.EvidenceApplicabilityObservations != nil && len(f.EvidenceApplicabilityObservations) == 0 {
		f.EvidenceApplicabilityObservations = []RuntimeEvidenceApplicabilityObservation{}
	} else {
		f.EvidenceApplicabilityObservations = clipRuntimeStateRawSliceCap(f.EvidenceApplicabilityObservations)
	}
	f.Assessments = pickNormalizedSlice(f.Assessments, normalizeRuntimeAssessmentFacts(f.Assessments), preserveEqual)
	f.Prerequisites.Pending = pickNormalizedSlice(f.Prerequisites.Pending, NormalizeRuntimePrerequisites(f.Prerequisites.Pending), preserveEqual)
	f.Prerequisites.Satisfied = pickNormalizedSlice(f.Prerequisites.Satisfied, NormalizeRuntimePrerequisites(f.Prerequisites.Satisfied), preserveEqual)
	f.Prerequisites.Retired = pickNormalizedSlice(f.Prerequisites.Retired, NormalizeRuntimePrerequisites(f.Prerequisites.Retired), preserveEqual)
	f.Capabilities.StateChangeKinds = normalizeStrings(f.Capabilities.StateChangeKinds)
	f.Capabilities.ValidationKinds = normalizeStrings(f.Capabilities.ValidationKinds)
	f.Capabilities.GovernanceKinds = normalizeStrings(f.Capabilities.GovernanceKinds)
	f.Capabilities.PrerequisiteFacts = pickNormalizedSlice(f.Capabilities.PrerequisiteFacts, NormalizeRuntimeCapabilityPrerequisiteFacts(f.Capabilities.PrerequisiteFacts), preserveEqual)
	f.Resources = f.Resources.normalize(preserveEqual)
	f.Activation = pickNormalizedValue(f.Activation, f.Activation.Normalized(), preserveEqual)
	f.ReconciliationContract = pickNormalizedValue(f.ReconciliationContract, f.ReconciliationContract.Normalized(), preserveEqual)
	f.StateChange = f.StateChange.Normalized()
	f.ConvergencePolicy = f.ConvergencePolicy.Normalized()
	f.RecoveryPolicy = f.RecoveryPolicy.Normalized()
	f.ExecutionBudgetPolicy = f.ExecutionBudgetPolicy.Normalized()
	f.Recovery = f.Recovery.Normalized()
	f.Repair = f.Repair.Normalized()
	f.Coverage = pickNormalizedSlice(f.Coverage, NormalizeRuntimeCoverageFacts(f.Coverage), preserveEqual)
	f.Slices = pickNormalizedSlice(f.Slices, NormalizeRuntimeAcceptanceSlices(f.Slices), preserveEqual)
	if f.Feasibility != nil {
		value := *f.Feasibility
		value.FocusID = strings.TrimSpace(value.FocusID)
		value.State = ConvergenceState(strings.TrimSpace(string(value.State)))
		value.Category = RuntimeOwnerFeasibilityCategory(strings.TrimSpace(string(value.Category)))
		value.RequiredOperationKinds = normalizeStrings(value.RequiredOperationKinds)
		value.FeasibleOperationKinds = normalizeStrings(value.FeasibleOperationKinds)
		value.MissingCapabilityKinds = normalizeStrings(value.MissingCapabilityKinds)
		value.Reason = strings.TrimSpace(value.Reason)
		f.Feasibility = &value
	}
	if f.Failure != nil {
		failure := f.Failure.Normalized()
		f.Failure = &failure
	}
	if f.RepairDirective != nil {
		directive := f.RepairDirective.Normalized()
		f.RepairDirective = &directive
	}
	return f
}

func (f RuntimeFacts) Validate() error {
	return f.validateInSemanticSession(newRuntimeSemanticValidationSession())
}

func (f RuntimeFacts) validateInSemanticSession(session *runtimeSemanticValidationSession) error {
	raw := f
	var previous *RuntimeStateRecord
	if session != nil {
		previous = session.committedPreimage
	}
	// Facts normalization must not repair a coordinated persisted rewrite of
	// activation evidence authority. Check this nested raw collection before
	// f.Normalized() can canonicalize nested authority fields.
	if previous == nil || !runtimeRawEqual(raw.Activation.EvidencePolicies, previous.Facts.Activation.EvidencePolicies) {
		if err := ValidateRuntimeFactsRaw(raw); err != nil {
			return err
		}
	}
	sameDefRev := previous != nil && raw.DefinitionRevision == previous.Facts.DefinitionRevision
	var prevFocusByID map[string]*CoverageFocus
	checkFocus := func(isPrimary bool, focus *CoverageFocus) error {
		if len(focus.CoverageEvidenceBindings) == 0 {
			return nil
		}
		if sameDefRev {
			if isPrimary && runtimeRawEqual(*focus, previous.Facts.Focus) {
				return nil
			}
			if prevFocusByID == nil {
				prevFocusByID = make(map[string]*CoverageFocus, 1+len(previous.Facts.RemainingFocuses)+len(previous.Facts.CompletedFocuses))
				prevFocusByID[previous.Facts.Focus.ID] = &previous.Facts.Focus
				for j := range previous.Facts.RemainingFocuses {
					pf := &previous.Facts.RemainingFocuses[j]
					prevFocusByID[pf.ID] = pf
				}
				for j := range previous.Facts.CompletedFocuses {
					pf := &previous.Facts.CompletedFocuses[j]
					prevFocusByID[pf.ID] = pf
				}
			}
			if pf, ok := prevFocusByID[focus.ID]; ok && runtimeRawEqual(*focus, *pf) {
				return nil
			}
		}
		if err := ValidateCoverageEvidenceBindingsForFocus(*focus, raw.DefinitionRevision); err != nil {
			return fmt.Errorf("runtime facts focus %s: %w", strings.TrimSpace(focus.ID), err)
		}
		return nil
	}
	if err := checkFocus(true, &raw.Focus); err != nil {
		return err
	}
	for i := range raw.RemainingFocuses {
		if err := checkFocus(false, &raw.RemainingFocuses[i]); err != nil {
			return err
		}
	}
	for i := range raw.CompletedFocuses {
		if err := checkFocus(false, &raw.CompletedFocuses[i]); err != nil {
			return err
		}
	}
	for _, snapshot := range raw.Resources.CapabilityStates {
		if err := validateRequiredOperationVariants(snapshot.RequiredOperationSequence); err != nil {
			return fmt.Errorf("runtime capability-state snapshot %q operation sequence: %w", strings.TrimSpace(snapshot.SnapshotID), err)
		}
		if err := validateCapabilityStatePendingTargetRefs(snapshot.PendingTargetRefs); err != nil {
			return fmt.Errorf("runtime capability-state snapshot %q pendingTargetRefs: %w", strings.TrimSpace(snapshot.SnapshotID), err)
		}
	}
	catalogs, err := compileRuntimeFactsCatalogsInSession(raw.Resources.OperationAdmissibilities, session)
	if err != nil {
		return fmt.Errorf("runtime operation admissibility: %w", err)
	}
	if previous == nil || !runtimeRawEqual(raw.Evidence, previous.Facts.Evidence) {
		for _, fact := range raw.Evidence.Accepted {
			if fact.Validation != nil {
				if err := fact.Validation.ValidateFailureDetails(); err != nil {
					return fmt.Errorf("runtime evidence validation observation %q: %w", fact.ID, err)
				}
			}
		}
		for _, fact := range raw.Evidence.Rejected {
			if fact.Validation != nil {
				if err := fact.Validation.ValidateFailureDetails(); err != nil {
					return fmt.Errorf("runtime evidence validation observation %q: %w", fact.ID, err)
				}
			}
		}
	}
	sameDefinitionAndActivation := previous != nil &&
		strings.TrimSpace(raw.DefinitionRevision) == previous.Facts.DefinitionRevision &&
		runtimeRawEqual(raw.DefinitionSeed, previous.Facts.DefinitionSeed) &&
		runtimeRawEqual(raw.DefinitionFocuses, previous.Facts.DefinitionFocuses) &&
		runtimeRawEqual(raw.Activation, previous.Facts.Activation)
	sameCWIComponents := previous != nil &&
		raw.CWILedgerSchemaVersion == previous.Facts.CWILedgerSchemaVersion &&
		raw.DefinitionRevision == previous.Facts.DefinitionRevision &&
		raw.WorkspaceID == previous.Facts.WorkspaceID &&
		raw.RunID == previous.Facts.RunID &&
		runtimeRawEqual(raw.Coverage, previous.Facts.Coverage) &&
		runtimeRawEqual(raw.Focus, previous.Facts.Focus) &&
		runtimeRawEqual(raw.RemainingFocuses, previous.Facts.RemainingFocuses) &&
		runtimeRawEqual(raw.CompletedFocuses, previous.Facts.CompletedFocuses) &&
		runtimeRawEqual(raw.ReconciliationContract, previous.Facts.ReconciliationContract)
	sameCapabilities := previous != nil && runtimeRawEqual(raw.Capabilities, previous.Facts.Capabilities)
	sameAssessments := previous != nil && runtimeRawEqual(raw.Assessments, previous.Facts.Assessments)
	sameRetiredPrerequisites := previous != nil &&
		runtimeRawEqual(raw.Prerequisites.Retired, previous.Facts.Prerequisites.Retired) &&
		runtimeRawEqual(raw.Resources.RetiredPrerequisiteObservations, previous.Facts.Resources.RetiredPrerequisiteObservations)
	// The complete raw catalog gate above already produced the exact normal
	// form. Borrow it read-only within this validator instead of normalizing
	// all input files and proof graphs again. Also omit heavy non-inspected
	// ledgers (and immutable definition/activation/CWI copies when unchanged vs the
	// formal preimage) before normalizing. No such borrow leaves this call.
	f.Resources.OperationAdmissibilities = nil
	f.Resources.Manifest = nil
	f.Resources.TargetSnapshots = nil
	f.Resources.ProviderCeiling = nil
	f.Resources.ValidationScratch = nil
	f.EvidenceApplicabilityDependencyPool = nil
	f.EvidenceApplicabilityObservations = nil
	f.Evidence = EvidenceLedger{}
	f.CWISuspensions = nil
	f.Slices = nil
	var executionLimits *RuntimeExecutionLimits
	if sameDefinitionAndActivation {
		if f.Activation.ExecutionContract.ExecutionLimits != nil {
			copied := *f.Activation.ExecutionContract.ExecutionLimits
			executionLimits = &copied
		}
		f.DefinitionSeed = RuntimeDefinitionSeed{}
		f.DefinitionFocuses = nil
		f.Activation = RuntimeActivationContext{}
	}
	if sameCWIComponents {
		focusID := strings.TrimSpace(raw.Focus.ID)
		f.Coverage = nil
		f.Focus = CoverageFocus{ID: focusID}
		f.RemainingFocuses = nil
		f.CompletedFocuses = nil
		f.ReconciliationContract = RuntimeCWIReconciliationContract{}
	}
	if sameCapabilities {
		f.Capabilities = RuntimeCapabilities{}
	}
	if sameAssessments {
		f.Assessments = nil
	}
	if sameRetiredPrerequisites {
		f.Prerequisites.Retired = nil
		f.Resources.RetiredPrerequisiteObservations = nil
	}
	f = f.Normalized()
	f.Resources.OperationAdmissibilities = catalogs
	if sameDefinitionAndActivation {
		f.Activation.ExecutionContract.ExecutionLimits = executionLimits
	}
	if f.WorkspaceID == "" || f.RunID == "" {
		return fmt.Errorf("runtime facts require workspace and run scope")
	}
	if f.DefinitionRevision == "" || f.EvidenceRevision == "" {
		return fmt.Errorf("runtime facts require definition and evidence revisions")
	}
	if EvidenceRevisionAfter(f.ResourceMutationEvidenceRevision, f.EvidenceRevision) {
		return fmt.Errorf("runtime facts resource mutation revision %q exceeds evidence revision %q", f.ResourceMutationEvidenceRevision, f.EvidenceRevision)
	}
	if raw.CWILedgerSchemaVersion != "" && !sameCWIComponents {
		if err := ValidateRuntimeCWILedger(raw); err != nil {
			return err
		}
		if err := ValidateRuntimeCWIFocusBindings(f); err != nil {
			return err
		}
	}
	if !sameDefinitionAndActivation {
		if f.DefinitionSeed.SchemaVersion != "" {
			if err := validateRuntimeSemanticSeedInSession(f.DefinitionSeed, session); err != nil {
				return fmt.Errorf("runtime facts definition seed: %w", err)
			}
			if err := ValidateRuntimeSourceObligationApplicability(f.DefinitionSeed.SourceObligations, f.Activation.ExecutionContract.ProfileContracts); err != nil {
				return fmt.Errorf("runtime facts source applicability: %w", err)
			}
			if err := ValidateRuntimeGoalExecutionAssertionSeed(f.DefinitionSeed, f.Activation.ExecutionContract.ProfileContracts); err != nil {
				return err
			}
			if f.DefinitionSeed.DefinitionRevision != f.DefinitionRevision {
				return fmt.Errorf("runtime facts definition seed revision mismatch")
			}
			if len(f.DefinitionFocuses) != 0 {
				if err := ValidateRuntimeDefinitionFocuses(f.DefinitionSeed, f.DefinitionFocuses); err != nil {
					return fmt.Errorf("runtime facts definition focuses: %w", err)
				}
				if err := ValidateRuntimeDefinitionImplementationWorkPolicies(f.DefinitionFocuses, f.Activation.ExecutionContract.ProfileContracts); err != nil {
					return fmt.Errorf("runtime facts definition work policies: %w", err)
				}
				if err := ValidateRuntimeDefinitionLineageAssertions(f.DefinitionFocuses, f.Activation.ExecutionContract.ProfileContracts); err != nil {
					return err
				}
				if err := ValidateRuntimeDefinitionVerificationPolicies(f.DefinitionFocuses, f.Activation.ExecutionContract.ProfileContracts); err != nil {
					return fmt.Errorf("runtime facts definition verification policies: %w", err)
				}
			}
		}
		if err := ValidateRuntimeTerminalProofDeclarationSources(f.DefinitionSeed.CoverageItems, f.Activation.ExecutionContract.ProfileContracts); err != nil {
			return err
		}
	}
	if f.Focus.ID == "" {
		return fmt.Errorf("runtime facts require a coverage focus")
	}
	if !sameCapabilities {
		if err := ValidateRuntimeCapabilityPrerequisiteFacts(raw.Capabilities.PrerequisiteFacts); err != nil {
			return fmt.Errorf("runtime capability prerequisite facts: %w", err)
		}
	}
	if !sameCWIComponents {
		for _, focus := range append(append([]CoverageFocus{f.Focus}, f.RemainingFocuses...), f.CompletedFocuses...) {
			if err := ValidateRuntimeProspectiveTargetAllOfConstraintRefs(focus.ProspectiveTargetAllOfConstraintRefs); err != nil {
				return fmt.Errorf("runtime focus %q prospective target all-of declaration: %w", focus.ID, err)
			}
			if len(focus.ProspectiveTargetAllOfConstraintRefs) != 0 &&
				(!focus.RequireTargetGrounding || focus.TargetSelectorRef == "" || focus.TargetSelectorOwnerRef == "" || focus.TargetSelectorSubjectRef == "") {
				return fmt.Errorf("runtime focus %q prospective target all-of declaration requires grounding and a complete selector", focus.ID)
			}
			if err := ValidateRuntimeOwnerFactRequirements(focus.RequiredOwnerFacts); err != nil {
				return fmt.Errorf("runtime focus %q owner facts: %w", focus.ID, err)
			}
			if err := ValidateRuntimeOwnerFactConvergences(focus.RequiredOwnerFacts, focus.OwnerFactConvergences); err != nil {
				return fmt.Errorf("runtime focus %q owner-fact convergence: %w", focus.ID, err)
			}
		}
	}
	if !sameDefinitionAndActivation {
		if err := f.Activation.Validate(); err != nil {
			return err
		}
	}
	samePolicies := previous != nil &&
		runtimeRawEqual(raw.ConvergencePolicy, previous.Facts.ConvergencePolicy) &&
		runtimeRawEqual(raw.RecoveryPolicy, previous.Facts.RecoveryPolicy) &&
		runtimeRawEqual(raw.ExecutionBudgetPolicy, previous.Facts.ExecutionBudgetPolicy) &&
		runtimeRawEqual(raw.Activation.ExecutionContract.ExecutionLimits, previous.Facts.Activation.ExecutionContract.ExecutionLimits)
	if !samePolicies {
		if err := f.ConvergencePolicy.Validate(); err != nil {
			return fmt.Errorf("runtime facts convergence policy: %w", err)
		}
		if err := f.RecoveryPolicy.Validate(); err != nil {
			return fmt.Errorf("runtime facts recovery policy: %w", err)
		}
		if err := f.ExecutionBudgetPolicy.Validate(); err != nil {
			return fmt.Errorf("runtime facts execution budget policy: %w", err)
		}
		if err := ValidateRuntimeExecutionBudgetPolicySources(f.ExecutionBudgetPolicy, f.ConvergencePolicy, f.RecoveryPolicy); err != nil {
			return fmt.Errorf("runtime facts execution budget policy: %w", err)
		}
		if err := ValidateRuntimeExecutionLimitsBinding(f.ExecutionBudgetPolicy, f.Activation.ExecutionContract.ExecutionLimits); err != nil {
			return fmt.Errorf("runtime facts execution budget limits: %w", err)
		}
	}
	if err := f.Recovery.Validate(f.RecoveryPolicy); err != nil {
		return fmt.Errorf("runtime facts recovery ledger: %w", err)
	}
	if f.Resources.TargetSelection != nil {
		if err := f.Resources.TargetSelection.Validate(); err != nil {
			return fmt.Errorf("runtime facts target selection: %w", err)
		}
		selection := f.Resources.TargetSelection.Normalized()
		bound := false
		for _, prerequisite := range f.Prerequisites.Satisfied {
			if prerequisite.ID == selection.PrerequisiteID &&
				prerequisite.Kind == PrerequisiteKindTargetSelection &&
				prerequisite.Scope == RuntimePrerequisiteScopeFocus &&
				prerequisite.FocusID == f.Focus.ID &&
				prerequisite.OwnerModuleID == selection.OwnerModuleID {
				bound = true
				break
			}
		}
		if !bound {
			return fmt.Errorf("runtime facts target selection %q is not bound to an active current-focus prerequisite", selection.PrerequisiteID)
		}
	}
	if f.Failure != nil {
		if f.Failure.OriginalDiagnostic != nil {
			if err := f.Failure.OriginalDiagnostic.Validate(); err != nil {
				return fmt.Errorf("runtime facts failure original diagnostic: %w", err)
			}
		}
		if err := ValidateRuntimeFailureTargetObservationBinding(*f.Failure); err != nil {
			return fmt.Errorf("runtime facts failure target observation: %w", err)
		}
		if err := ValidateRuntimeFailureGovernanceDependency(*f.Failure); err != nil {
			return fmt.Errorf("runtime facts governance dependency: %w", err)
		}
		if f.Failure.ValidationFailureObservation != nil {
			if err := f.Failure.ValidationFailureObservation.Validate(); err != nil {
				return fmt.Errorf("runtime facts validation failure observation: %w", err)
			}
		}
	}
	if f.Resources.FailureTarget != nil && f.Resources.FailureTarget.TargetObservation != nil {
		bound := FailureFact{TargetRefs: f.Resources.FailureTarget.TargetRefs, TargetObservation: f.Resources.FailureTarget.TargetObservation}
		if err := ValidateRuntimeFailureTargetObservationBinding(bound); err != nil {
			return fmt.Errorf("runtime facts failure target resource observation: %w", err)
		}
	}
	for _, snapshot := range f.Resources.CapabilityStates {
		if snapshot.RequirementID == "" || snapshot.SnapshotID == "" || snapshot.AcquisitionKey == "" || snapshot.QueryReceiptRef == "" || snapshot.OwnerModuleID == "" || snapshot.CapabilityStateKind == "" || snapshot.SubjectRef == "" || snapshot.ObservedRevision == "" || snapshot.ContentHash == "" {
			return fmt.Errorf("runtime capability-state snapshot requires identity, owner, subject and revision")
		}
		if err := validateCapabilityStatePendingTargetRefs(snapshot.PendingTargetRefs); err != nil {
			return fmt.Errorf("runtime capability-state snapshot %q pendingTargetRefs: %w", strings.TrimSpace(snapshot.SnapshotID), err)
		}
		switch snapshot.Disposition {
		case RuntimeCapabilityStateReady:
			if len(snapshot.RequiredOperationSequence) != 0 {
				return fmt.Errorf("ready capability-state snapshot cannot require operations")
			}
		case RuntimeCapabilityStateSequenceRequired:
			if len(snapshot.RequiredOperationSequence) == 0 {
				return fmt.Errorf("capability-state sequence disposition requires operations")
			}
		case RuntimeCapabilityStateGovernance, RuntimeCapabilityStateUnavailable, RuntimeCapabilityStateUnknown:
			if len(snapshot.RequiredOperationSequence) != 0 {
				return fmt.Errorf("non-ready capability-state snapshot cannot carry required operations")
			}
		default:
			return fmt.Errorf("unknown capability-state disposition %q", snapshot.Disposition)
		}
	}
	for _, observation := range f.Resources.PrerequisiteObservations {
		if err := observation.Validate(); err != nil {
			return fmt.Errorf("runtime prerequisite observation: %w", err)
		}
		matched := false
		for _, prerequisite := range f.Prerequisites.Satisfied {
			if prerequisite.ID == observation.PrerequisiteID && prerequisite.Kind == observation.Kind && prerequisite.OwnerModuleID == observation.OwnerModuleID {
				matched = true
				break
			}
		}
		if !matched {
			return fmt.Errorf("runtime prerequisite observation %q has no matching satisfied prerequisite", observation.PrerequisiteID)
		}
	}
	activePrerequisites := append(append([]RuntimePrerequisite(nil), f.Prerequisites.Pending...), f.Prerequisites.Satisfied...)
	activeIDs := make(map[string]struct{}, len(activePrerequisites))
	for _, prerequisite := range activePrerequisites {
		if !RuntimePrerequisiteKindSupported(prerequisite.Kind) {
			return fmt.Errorf("runtime prerequisite %q has unsupported kind %q", prerequisite.ID, prerequisite.Kind)
		}
		if err := validateRuntimePrerequisiteProspectiveTargetAllOfDeclaration(prerequisite); err != nil {
			return err
		}
		if prerequisite.Scope == RuntimePrerequisiteScopeFocus && prerequisite.FocusID != f.Focus.ID {
			return fmt.Errorf("runtime active focus-scoped prerequisite %q is bound to focus %q instead of current focus %q", prerequisite.ID, prerequisite.FocusID, f.Focus.ID)
		}
		activeIDs[prerequisite.ID] = struct{}{}
	}
	if sameRetiredPrerequisites {
		for _, prerequisite := range raw.Prerequisites.Retired {
			id := strings.TrimSpace(prerequisite.ID)
			if id == "" {
				continue
			}
			if _, active := activeIDs[id]; active {
				return fmt.Errorf("runtime prerequisite %q cannot be both active and retired", id)
			}
		}
	} else {
		retiredIDs := make(map[string]RuntimePrerequisite, len(f.Prerequisites.Retired))
		for _, prerequisite := range f.Prerequisites.Retired {
			if !RuntimePrerequisiteKindSupported(prerequisite.Kind) {
				return fmt.Errorf("runtime retired prerequisite %q has unsupported kind %q", prerequisite.ID, prerequisite.Kind)
			}
			if err := validateRuntimePrerequisiteProspectiveTargetAllOfDeclaration(prerequisite); err != nil {
				return err
			}
			if _, active := activeIDs[prerequisite.ID]; active {
				return fmt.Errorf("runtime prerequisite %q cannot be both active and retired", prerequisite.ID)
			}
			if prerequisite.Scope != RuntimePrerequisiteScopeFocus || prerequisite.FocusID == "" {
				return fmt.Errorf("runtime retired prerequisite %q must be focus-scoped", prerequisite.ID)
			}
			retiredIDs[prerequisite.ID] = prerequisite
		}
		for _, observation := range f.Resources.RetiredPrerequisiteObservations {
			if err := observation.Validate(); err != nil {
				return fmt.Errorf("runtime retired prerequisite observation: %w", err)
			}
			prerequisite, found := retiredIDs[observation.PrerequisiteID]
			if !found || prerequisite.Kind != observation.Kind || prerequisite.OwnerModuleID != observation.OwnerModuleID {
				return fmt.Errorf("runtime retired prerequisite observation %q has no matching retired prerequisite", observation.PrerequisiteID)
			}
		}
	}
	if !sameCWIComponents {
		seenFocus := map[string]struct{}{f.Focus.ID: {}}
		for _, focus := range append(append([]CoverageFocus(nil), f.RemainingFocuses...), f.CompletedFocuses...) {
			if focus.ID == "" {
				return fmt.Errorf("runtime facts queued focus requires identity")
			}
			if _, ok := seenFocus[focus.ID]; ok {
				return fmt.Errorf("runtime facts coverage focus %s is duplicated", focus.ID)
			}
			seenFocus[focus.ID] = struct{}{}
		}
		coverage := map[common.CoverageWorkItemID]struct{}{}
		for _, item := range f.Coverage {
			coverage[item.ID] = struct{}{}
		}
		for _, focus := range append(append([]CoverageFocus{f.Focus}, f.RemainingFocuses...), f.CompletedFocuses...) {
			for _, id := range focus.CoverageWorkItemIDs {
				if _, ok := coverage[id]; !ok {
					return fmt.Errorf("runtime facts focus coverage item %s has no coverage ledger entry", id)
				}
			}
			if len(focus.CoverageEvidenceBindings) != 0 && f.DefinitionRevision != strings.TrimSpace(raw.DefinitionRevision) {
				if err := ValidateCoverageEvidenceBindingsForFocus(focus, f.DefinitionRevision); err != nil {
					return fmt.Errorf("runtime facts focus %s: %w", focus.ID, err)
				}
			}
		}
		if f.ReconciliationContract.SchemaVersion != "" {
			if err := f.ReconciliationContract.Validate(); err != nil {
				return fmt.Errorf("runtime facts reconciliation contract: %w", err)
			}
		}
		if previous == nil || !runtimeRawEqual(raw.Coverage, previous.Facts.Coverage) {
			coverageItems := make([]RuntimeCoverageItem, 0, len(f.Coverage))
			for _, item := range f.Coverage {
				coverageItems = append(coverageItems, RuntimeCoverageItem{
					ID: item.ID, SliceID: item.SliceID, SourceScope: item.SourceScope, SourceID: item.SourceID,
					TargetText: item.TargetText, PrerequisiteCoverageWorkItemIDs: item.PrerequisiteCoverageWorkItemIDs,
					ReopenDependencies: item.ReopenDependencies,
				})
			}
			if err := ValidateRuntimeCoverageItemDependencies(coverageItems); err != nil {
				return fmt.Errorf("runtime facts coverage dependencies: %w", err)
			}
		}
	}
	if f.RepairDirective != nil {
		if err := f.RepairDirective.Validate(); err != nil {
			return fmt.Errorf("runtime facts repair directive: %w", err)
		}
		if f.RepairDirective.FocusID != f.Focus.ID {
			return fmt.Errorf("runtime facts repair directive focus %s does not match current focus %s", f.RepairDirective.FocusID, f.Focus.ID)
		}
	}
	if !sameAssessments {
		for _, assessment := range f.Assessments {
			if assessment.ID == "" || assessment.Revision == "" || assessment.FocusID == "" {
				return fmt.Errorf("runtime assessment fact requires identity, revision and focus")
			}
			if err := assessment.Disposition.Validate(); err != nil {
				return fmt.Errorf("runtime assessment fact %s canonical disposition: %w", assessment.ID, err)
			}
			if assessment.ClaimedDisposition != "" {
				if err := assessment.ClaimedDisposition.Validate(); err != nil {
					return fmt.Errorf("runtime assessment fact %s claimed disposition: %w", assessment.ID, err)
				}
			}
		}
	}
	return nil
}

// ValidateRuntimeFactsRaw checks authority-bearing raw shape without requiring
// a fully initialized Runtime ledger. Callers that must initialize missing
// owner state use it before their first normalization, then run Validate on the
// complete facts.
func ValidateRuntimeFactsRaw(f RuntimeFacts) error {
	if err := ValidateRuntimeEvidencePolicies(f.Activation.EvidencePolicies); err != nil {
		return fmt.Errorf("runtime facts activation evidence policies: %w", err)
	}
	return nil
}

// AcceptedEvidenceRefsForFocus returns the canonical reference set that an
// assessment may cite for the current focus. Rendering and commit validation
// must use this same helper to avoid two evidence namespaces.
func AcceptedEvidenceRefsForFocus(facts RuntimeFacts) []string {
	facts.Focus = facts.Focus.Normalized()
	facts.Evidence.Accepted = NormalizeEvidenceFactsPreservingEqual(facts.Evidence.Accepted)
	ret := []string{}
	for _, evidence := range facts.Evidence.Accepted {
		credited := false
		for _, coverageID := range facts.Focus.CoverageWorkItemIDs {
			if EvidenceAppliesToCoverageWorkItem(facts.Focus, evidence, coverageID) {
				credited = true
				break
			}
		}
		if len(facts.Focus.RequiredEvidenceKinds) > 0 && !credited {
			continue
		}
		ret = append(ret, string(evidence.ID), evidence.SourceRef)
		ret = append(ret, evidence.EvidenceRefs...)
	}
	return normalizeStrings(ret)
}

func (f CoverageFocus) Normalized() CoverageFocus {
	f.ID = strings.TrimSpace(f.ID)
	f.SliceID = strings.TrimSpace(f.SliceID)
	f.AssessmentScope = strings.TrimSpace(f.AssessmentScope)
	f.AssessmentID = strings.TrimSpace(f.AssessmentID)
	f.AssessmentText = strings.TrimSpace(f.AssessmentText)
	f.CoverageWorkItemIDs = normalizeCoverageWorkItemIDs(f.CoverageWorkItemIDs)
	f.CoverageEvidenceBindings = NormalizeCoverageEvidenceBindings(f.CoverageEvidenceBindings)
	if f.VerificationPolicy != nil {
		value := f.VerificationPolicy.Normalized()
		f.VerificationPolicy = &value
	}
	f.EvidenceDeclarationRef = strings.TrimSpace(f.EvidenceDeclarationRef)
	f.RequiredEvidenceKinds = normalizeStrings(f.RequiredEvidenceKinds)
	f.TargetRefs = normalizeStrings(f.TargetRefs)
	f.EvidenceRole = strings.TrimSpace(f.EvidenceRole)
	f.TargetRole = strings.TrimSpace(f.TargetRole)
	f.TargetDiscoverySources = normalizeStrings(f.TargetDiscoverySources)
	f.TargetSelectorRef = strings.TrimSpace(f.TargetSelectorRef)
	f.TargetSelectorOwnerRef = strings.TrimSpace(f.TargetSelectorOwnerRef)
	f.TargetSelectorSubjectRef = strings.TrimSpace(f.TargetSelectorSubjectRef)
	f.TargetSelectorCandidateRefs = normalizeStrings(f.TargetSelectorCandidateRefs)
	f.ProspectiveTargetAllOfConstraintRefs = NormalizeRuntimeProspectiveTargetAllOfConstraintRefs(f.ProspectiveTargetAllOfConstraintRefs)
	f.ProspectiveTargetRefs = normalizeStrings(f.ProspectiveTargetRefs)
	f.RequiredOwnerFacts = NormalizeRuntimeOwnerFactRequirements(f.RequiredOwnerFacts)
	f.OwnerFactConvergences = NormalizeRuntimeOwnerFactConvergences(f.OwnerFactConvergences)
	f.ValidationRecipeID = strings.TrimSpace(f.ValidationRecipeID)
	f.RequiredCheckRefs = normalizeRuntimeValidationProofCheckRefs(f.RequiredCheckRefs)
	f.MetricConstraints = normalizeStrings(f.MetricConstraints)
	f.ArtifactRefs = normalizeStrings(f.ArtifactRefs)
	f.AcceptedStepKinds = normalizeStrings(f.AcceptedStepKinds)
	f.AcceptedOperationVariants = NormalizeRuntimeOperationVariantRefs(f.AcceptedOperationVariants)
	f.RejectedStepKinds = normalizeStrings(f.RejectedStepKinds)
	return f
}

// ValidateRuntimeTargetGrounding validates a declarative target contract. It
// deliberately does not inspect a workspace or resolve a target: those are
// owner observations and SM-2 decisions, respectively.
func ValidateRuntimeTargetGrounding(required bool, role string, targetRefs, discoverySources []string, selectorRef string) error {
	if !required {
		return nil
	}
	if strings.TrimSpace(role) == "" {
		return fmt.Errorf("target grounding requires a target role")
	}
	targetRefs = normalizeStrings(targetRefs)
	discoverySources = normalizeStrings(discoverySources)
	selectorRef = strings.TrimSpace(selectorRef)
	if len(targetRefs) == 0 && len(discoverySources) == 0 {
		return fmt.Errorf("target grounding requires target refs or bounded discovery sources")
	}
	if len(targetRefs) == 0 && selectorRef == "" {
		return fmt.Errorf("target grounding without explicit target refs requires an owner target selector")
	}
	for _, source := range discoverySources {
		switch source {
		case RuntimeValidationDiscoverySourceWorkspaceManifest,
			RuntimeValidationDiscoverySourceProjectFiles,
			RuntimeValidationDiscoverySourceDeclaredCommands,
			RuntimeValidationDiscoverySourceAvailableCapabilities:
			// Canonical source vocabulary only. A caller cannot make an
			// unbounded or fictional discovery source look grounded.
		default:
			return fmt.Errorf("target grounding declares unknown discovery source %q", source)
		}
	}
	return nil
}

func (r RuntimeResourceFacts) Normalized() RuntimeResourceFacts {
	return r.normalize(false)
}

func (r RuntimeResourceFacts) normalize(preserveEqual bool) RuntimeResourceFacts {
	if r.Manifest != nil {
		manifest := *r.Manifest
		manifest.Revision = strings.TrimSpace(manifest.Revision)
		manifest.TargetRefs = normalizeStrings(manifest.TargetRefs)
		r.Manifest = &manifest
	}
	if preserveEqual && isCanonicalTargetSnapshots(r.TargetSnapshots) {
		r.TargetSnapshots = clipRuntimeStateRawSliceCap(r.TargetSnapshots)
	} else {
		r.TargetSnapshots = pickNormalizedSlice(r.TargetSnapshots, normalizeTargetSnapshots(r.TargetSnapshots), preserveEqual)
	}
	if r.TargetSelection != nil {
		selection := r.TargetSelection.Normalized()
		r.TargetSelection = &selection
	}
	if r.FailureTarget != nil {
		target := *r.FailureTarget
		target.Signature = strings.TrimSpace(target.Signature)
		target.TargetRefs = normalizeStrings(target.TargetRefs)
		if target.TargetObservation != nil {
			observation := target.TargetObservation.Clone()
			target.TargetObservation = &observation
		}
		r.FailureTarget = &target
	}
	if r.ValidationScratch != nil {
		scratch := *r.ValidationScratch
		scratch.Reference = strings.TrimSpace(scratch.Reference)
		scratch.Revision = strings.TrimSpace(scratch.Revision)
		r.ValidationScratch = &scratch
	}
	if r.ProviderCeiling != nil {
		ceiling := r.ProviderCeiling.Normalized()
		r.ProviderCeiling = &ceiling
	}
	r.CapabilityStates = pickNormalizedSlice(r.CapabilityStates, NormalizeRuntimeCapabilityStateSnapshots(r.CapabilityStates), preserveEqual)
	r.OperationAdmissibilities = pickNormalizedSlice(r.OperationAdmissibilities, NormalizeRuntimeOperationAdmissibilities(r.OperationAdmissibilities), preserveEqual)
	if preserveEqual && isCanonicalRuntimePrerequisiteObservations(r.PrerequisiteObservations) {
		r.PrerequisiteObservations = clipRuntimeStateRawSliceCap(r.PrerequisiteObservations)
	} else {
		r.PrerequisiteObservations = pickNormalizedSlice(r.PrerequisiteObservations, NormalizeRuntimePrerequisiteObservations(r.PrerequisiteObservations), preserveEqual)
	}
	if preserveEqual && isCanonicalRuntimePrerequisiteObservations(r.RetiredPrerequisiteObservations) {
		r.RetiredPrerequisiteObservations = clipRuntimeStateRawSliceCap(r.RetiredPrerequisiteObservations)
	} else {
		r.RetiredPrerequisiteObservations = pickNormalizedSlice(r.RetiredPrerequisiteObservations, NormalizeRuntimePrerequisiteObservations(r.RetiredPrerequisiteObservations), preserveEqual)
	}
	return r
}

func NormalizeRuntimeOperationAdmissibilities(values []RuntimeOperationAdmissibility) []RuntimeOperationAdmissibility {
	ret := make([]RuntimeOperationAdmissibility, 0, len(values))
	for _, value := range values {
		value = value.Normalized()
		if value.PrerequisiteID != "" {
			ret = append(ret, value)
		}
	}
	sort.SliceStable(ret, func(i, j int) bool {
		if ret[i].PrerequisiteID != ret[j].PrerequisiteID {
			return ret[i].PrerequisiteID < ret[j].PrerequisiteID
		}
		return ret[i].OwnerModuleID < ret[j].OwnerModuleID
	})
	return nilIfEmpty(ret)
}

// ValidateRuntimeOperationAdmissibilities rejects duplicate authority before
// canonical ordering. A normalizer must never choose which owner catalog wins.
func ValidateRuntimeOperationAdmissibilities(values []RuntimeOperationAdmissibility) error {
	_, err := compileRuntimeFactsCatalogsInSession(values, nil)
	return err
}

func NormalizeRuntimeCapabilityStateSnapshots(values []RuntimeCapabilityStateSnapshot) []RuntimeCapabilityStateSnapshot {
	byRequirement := make(map[string]RuntimeCapabilityStateSnapshot, len(values))
	for _, value := range values {
		value.RequirementID = strings.TrimSpace(value.RequirementID)
		value.SnapshotID = strings.TrimSpace(value.SnapshotID)
		value.AcquisitionKey = strings.TrimSpace(value.AcquisitionKey)
		value.AcquisitionBinding = strings.TrimSpace(value.AcquisitionBinding)
		value.OwnerModuleID = strings.TrimSpace(value.OwnerModuleID)
		value.CapabilityStateKind = strings.TrimSpace(value.CapabilityStateKind)
		value.SubjectRef = strings.TrimSpace(value.SubjectRef)
		value.ObservedRevision = strings.TrimSpace(value.ObservedRevision)
		value.WorkspaceTreeRevision = strings.TrimSpace(value.WorkspaceTreeRevision)
		value.ContentHash = strings.TrimSpace(value.ContentHash)
		value.ObservedAt = strings.TrimSpace(value.ObservedAt)
		value.QueryReceiptRef = strings.TrimSpace(value.QueryReceiptRef)
		value.InvalidatedByReceiptRefs = normalizeStrings(value.InvalidatedByReceiptRefs)
		value.Disposition = RuntimeCapabilityStateDisposition(strings.TrimSpace(string(value.Disposition)))
		value.RequiredOperationSequence = normalizeRequiredOperationVariants(value.RequiredOperationSequence)
		if len(value.PendingTargetRefs) > 0 {
			value.PendingTargetRefs = normalizeStrings(value.PendingTargetRefs)
		} else {
			value.PendingTargetRefs = nil
		}
		if value.RequirementID != "" {
			byRequirement[value.RequirementID] = value
		}
	}
	keys := make([]string, 0, len(byRequirement))
	for key := range byRequirement {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	ret := make([]RuntimeCapabilityStateSnapshot, 0, len(keys))
	for _, key := range keys {
		ret = append(ret, byRequirement[key])
	}
	return nilIfEmpty(ret)
}

func validateCapabilityStatePendingTargetRefs(refs []string) error {
	if len(refs) > 1024 {
		return fmt.Errorf("pending target ref inventory exceeds 1024 entries")
	}
	for _, ref := range refs {
		trimmed := strings.TrimSpace(ref)
		if trimmed == "" || trimmed != ref || len(ref) > 2048 || !utf8.ValidString(ref) || strings.IndexFunc(ref, unicode.IsControl) >= 0 {
			return fmt.Errorf("invalid bounded pending target ref")
		}
	}
	return nil
}

func StableRuntimeCapabilityStateHash(values []RuntimeCapabilityStateSnapshot) string {
	values = NormalizeRuntimeCapabilityStateSnapshots(values)
	h := newRuntimeHashWriter()
	for _, value := range values {
		writeHashString(h, value.RequirementID)
		writeHashString(h, value.SnapshotID)
		writeHashString(h, value.AcquisitionKey)
		writeHashString(h, value.AcquisitionBinding)
		writeHashString(h, value.OwnerModuleID)
		writeHashString(h, value.CapabilityStateKind)
		writeHashString(h, value.SubjectRef)
		writeHashString(h, value.ObservedRevision)
		writeHashString(h, value.WorkspaceTreeRevision)
		writeHashString(h, value.ContentHash)
		writeHashString(h, string(value.Disposition))
		writeHashString(h, value.QueryReceiptRef)
		for _, required := range value.RequiredOperationSequence {
			writeHashString(h, required.RequirementID)
			writeHashString(h, required.Kind)
			writeHashString(h, required.VariantID)
			writeHashString(h, required.TargetRef)
			writeHashStrings(h, required.DependsOnRequirementIDs)
		}
		if len(value.PendingTargetRefs) > 0 {
			writeHashStrings(h, value.PendingTargetRefs)
		}
	}
	return hex.EncodeToString(h.Sum(nil))
}

func StableRuntimeCapabilityStateSnapshotID(value RuntimeCapabilityStateSnapshot) string {
	value = NormalizeRuntimeCapabilityStateSnapshots([]RuntimeCapabilityStateSnapshot{value})[0]
	h := newRuntimeHashWriter()
	writeHashString(h, value.AcquisitionKey)
	writeHashString(h, value.AcquisitionBinding)
	writeHashString(h, value.OwnerModuleID)
	writeHashString(h, value.CapabilityStateKind)
	writeHashString(h, value.SubjectRef)
	writeHashString(h, value.ObservedRevision)
	writeHashString(h, value.WorkspaceTreeRevision)
	writeHashString(h, value.ContentHash)
	if len(value.PendingTargetRefs) > 0 {
		writeHashStrings(h, value.PendingTargetRefs)
	}
	return "capability-state-" + hex.EncodeToString(h.Sum(nil))[:20]
}

func normalizeRequiredOperationVariants(values []RuntimeRequiredOperationVariant) []RuntimeRequiredOperationVariant {
	ret := make([]RuntimeRequiredOperationVariant, 0, len(values))
	for _, value := range values {
		value.RequirementID = strings.TrimSpace(value.RequirementID)
		value.Kind = CanonicalRuntimeBlockKind(value.Kind)
		value.VariantID = strings.TrimSpace(value.VariantID)
		value.TargetRef = strings.TrimSpace(value.TargetRef)
		dependencies := append([]string(nil), value.DependsOnRequirementIDs...)
		for index := range dependencies {
			dependencies[index] = strings.TrimSpace(dependencies[index])
		}
		sort.Strings(dependencies)
		value.DependsOnRequirementIDs = nilIfEmpty(dependencies)
		value.Reason = strings.TrimSpace(value.Reason)
		ret = append(ret, value)
	}
	sort.SliceStable(ret, func(i, j int) bool { return ret[i].RequirementID < ret[j].RequirementID })
	return nilIfEmpty(ret)
}

func (c RequiredOutputContract) Normalized() RequiredOutputContract {
	c.AcceptedKinds = normalizeStrings(c.AcceptedKinds)
	c.ImplementationWorkBindingHash = strings.TrimSpace(c.ImplementationWorkBindingHash)
	c.AcceptedOperationVariants = NormalizeRuntimeOperationVariantRefs(c.AcceptedOperationVariants)
	c.AcceptedEffectScopes = NormalizeRuntimeEffectScopes(c.AcceptedEffectScopes)
	c.RequiredEffectScopes = NormalizeRuntimeEffectScopes(c.RequiredEffectScopes)
	c.RequiredEvidenceKinds = normalizeStrings(c.RequiredEvidenceKinds)
	c.CoverageWorkItemIDs = normalizeCoverageWorkItemIDs(c.CoverageWorkItemIDs)
	c.TargetRefs = normalizeStrings(c.TargetRefs)
	c.RepairClosureID = strings.TrimSpace(c.RepairClosureID)
	c.RepairPurpose = RuntimeDispatchRepairPurpose(strings.TrimSpace(string(c.RepairPurpose)))
	c.PrerequisiteIDs = normalizeStrings(c.PrerequisiteIDs)
	c.RequiredOperationSequence = normalizeRequiredOperationVariants(c.RequiredOperationSequence)
	return c
}
func (c RequiredOutputContract) Validate() error {
	if c.ImplementationWorkBindingHash != "" {
		if !implementationWorkExactRef(c.ImplementationWorkBindingHash) || c.RepairPurpose != "" || c.RepairClosureID != "" || len(c.CoverageWorkItemIDs) != 0 || !sameStrings(c.RequiredEvidenceKinds, []string{EvidenceKindStateChange}) || !sameStrings(RuntimeEffectScopesAsStrings(c.RequiredEffectScopes), []string{string(RuntimeEffectWorkspaceDurable)}) {
			return fmt.Errorf("required output work commitment cannot confer coverage or bypass exact repair")
		}
	}
	if c.RepairPurpose != "" {
		if c.RepairPurpose != RuntimeDispatchRepairPurposeConfirmedValidation || strings.TrimSpace(c.RepairClosureID) == "" {
			return fmt.Errorf("required output has invalid repair purpose %q", c.RepairPurpose)
		}
	}
	return validateRequiredOperationVariants(c.RequiredOperationSequence)
}

// validateRequiredOperationVariants rejects malformed or ambiguous SM-3
// sequence authority before normalization can hide it. Dependencies, rather
// than slice order, define the transaction order.
func validateRequiredOperationVariants(values []RuntimeRequiredOperationVariant) error {
	if len(values) == 0 {
		return nil
	}
	byID := make(map[string]RuntimeRequiredOperationVariant, len(values))
	targetOwners := make(map[string]string, len(values))
	for index, raw := range values {
		value := raw
		value.RequirementID = strings.TrimSpace(value.RequirementID)
		value.Kind = CanonicalRuntimeBlockKind(value.Kind)
		value.VariantID = strings.TrimSpace(value.VariantID)
		value.TargetRef = strings.TrimSpace(value.TargetRef)
		if value.RequirementID == "" || value.Kind == "" {
			return fmt.Errorf("required operation sequence entry %d requires an id and kind", index)
		}
		if _, duplicate := byID[value.RequirementID]; duplicate {
			return fmt.Errorf("required operation sequence duplicates requirement id %q", value.RequirementID)
		}
		if value.TargetRef != "" {
			if strings.TrimSpace(raw.TargetRef) != raw.TargetRef {
				return fmt.Errorf("required operation %q target ref is not canonical", value.RequirementID)
			}
			if owner, duplicate := targetOwners[value.TargetRef]; duplicate {
				return fmt.Errorf("required operation %q duplicates exact target %q owned by %q", value.RequirementID, value.TargetRef, owner)
			}
			targetOwners[value.TargetRef] = value.RequirementID
		}
		byID[value.RequirementID] = value
	}
	for _, raw := range values {
		id := strings.TrimSpace(raw.RequirementID)
		seenDependencies := make(map[string]struct{}, len(raw.DependsOnRequirementIDs))
		for _, dependency := range raw.DependsOnRequirementIDs {
			dependency = strings.TrimSpace(dependency)
			if dependency == "" {
				return fmt.Errorf("required operation %q has an empty dependency", id)
			}
			if dependency == id {
				return fmt.Errorf("required operation %q cannot depend on itself", id)
			}
			if _, duplicate := seenDependencies[dependency]; duplicate {
				return fmt.Errorf("required operation %q duplicates dependency %q", id, dependency)
			}
			seenDependencies[dependency] = struct{}{}
			if _, found := byID[dependency]; !found {
				return fmt.Errorf("required operation %q depends on unknown requirement %q", id, dependency)
			}
		}
	}
	visiting := make(map[string]bool, len(byID))
	visited := make(map[string]bool, len(byID))
	var visit func(string) error
	visit = func(id string) error {
		if visiting[id] {
			return fmt.Errorf("required operation sequence contains a dependency cycle at %q", id)
		}
		if visited[id] {
			return nil
		}
		visiting[id] = true
		for _, dependency := range byID[id].DependsOnRequirementIDs {
			if err := visit(strings.TrimSpace(dependency)); err != nil {
				return err
			}
		}
		visiting[id] = false
		visited[id] = true
		return nil
	}
	for id := range byID {
		if err := visit(id); err != nil {
			return err
		}
	}
	return nil
}

// ValidateRequiredOutputForState checks the output constraints against the
// single canonical SM-2 decision. RequiredOutputContract intentionally carries
// constraints only: it does not duplicate a state or action discriminator.
func ValidateRequiredOutputForState(state ConvergenceState, contract RequiredOutputContract) error {
	if err := contract.Validate(); err != nil {
		return err
	}
	contract = contract.Normalized()
	if contract.ImplementationWorkBindingHash != "" && state != ConvergenceStateNeedStateChange {
		return fmt.Errorf("implementation working output requires need_state_change")
	}
	if contract.RepairPurpose != "" && state != ConvergenceStateNeedStateChange {
		return fmt.Errorf("required output repair purpose %q requires need_state_change", contract.RepairPurpose)
	}
	empty := len(contract.AcceptedKinds)+len(contract.AcceptedOperationVariants)+len(contract.RequiredEvidenceKinds)+len(contract.CoverageWorkItemIDs)+len(contract.TargetRefs)+len(contract.PrerequisiteIDs)+len(contract.RequiredOperationSequence)+len(contract.AcceptedEffectScopes)+len(contract.RequiredEffectScopes) == 0 && contract.RepairClosureID == "" && contract.RepairPurpose == ""
	switch state {
	case ConvergenceStateComplete, ConvergenceStateFailed:
		if !empty {
			return fmt.Errorf("terminal convergence state %q cannot carry required-output constraints", state)
		}
	case ConvergenceStateNeedPrerequisite:
		if len(contract.PrerequisiteIDs) == 0 {
			return fmt.Errorf("prerequisite convergence state requires prerequisite ids")
		}
	case ConvergenceStateNeedStateChange, ConvergenceStateNeedValidation:
		if len(contract.AcceptedKinds) == 0 {
			return fmt.Errorf("%s convergence state requires accepted operation kinds", state)
		}
		if len(contract.CoverageWorkItemIDs) == 0 && contract.ImplementationWorkBindingHash == "" {
			return fmt.Errorf("%s convergence state requires coverage work items", state)
		}
		if len(contract.RequiredEffectScopes) == 0 || len(contract.AcceptedEffectScopes) == 0 {
			return fmt.Errorf("%s convergence state requires explicit required and accepted effect scopes", state)
		}
		if err := ValidateEffectScopesCompatibleWithState(state, contract.RequiredEffectScopes); err != nil {
			return fmt.Errorf("%s required effect scopes: %w", state, err)
		}
		if err := ValidateEffectScopesCompatibleWithState(state, contract.AcceptedEffectScopes); err != nil {
			return fmt.Errorf("%s accepted effect scopes: %w", state, err)
		}
	case ConvergenceStateNeedGovernance:
		if len(contract.AcceptedKinds) == 0 {
			return fmt.Errorf("governance convergence state requires accepted operation kinds")
		}
	case ConvergenceStateNeedAssessment:
		if len(contract.CoverageWorkItemIDs) == 0 {
			return fmt.Errorf("assessment convergence state requires coverage work items")
		}
	default:
		return fmt.Errorf("unknown convergence state %q", state)
	}
	return nil
}

func StableRequiredOutputHash(contract RequiredOutputContract) string {
	contract = contract.Normalized()
	h := newRuntimeHashWriter()
	writeHashStrings(h, contract.AcceptedKinds)
	if contract.ImplementationWorkBindingHash != "" {
		writeHashString(h, contract.ImplementationWorkBindingHash)
	}
	for _, variant := range contract.AcceptedOperationVariants {
		writeHashString(h, variant.Kind)
		writeHashString(h, variant.VariantID)
	}
	writeHashStrings(h, RuntimeEffectScopesAsStrings(contract.AcceptedEffectScopes))
	writeHashStrings(h, RuntimeEffectScopesAsStrings(contract.RequiredEffectScopes))
	writeHashStrings(h, contract.RequiredEvidenceKinds)
	coverageIDs := make([]string, 0, len(contract.CoverageWorkItemIDs))
	for _, id := range contract.CoverageWorkItemIDs {
		coverageIDs = append(coverageIDs, string(id))
	}
	writeHashStrings(h, coverageIDs)
	writeHashStrings(h, contract.TargetRefs)
	writeHashString(h, contract.RepairClosureID)
	writeHashString(h, string(contract.RepairPurpose))
	writeHashStrings(h, contract.PrerequisiteIDs)
	for _, requirement := range contract.RequiredOperationSequence {
		writeHashString(h, requirement.RequirementID)
		writeHashString(h, requirement.Kind)
		writeHashString(h, requirement.VariantID)
		writeHashString(h, requirement.TargetRef)
		writeHashStrings(h, requirement.DependsOnRequirementIDs)
	}
	return hex.EncodeToString(h.Sum(nil))
}

func SealRuntimeDecision(facts RuntimeFacts, decision RuntimeDecision, attempt int) (RuntimeDecision, error) {
	facts = facts.Normalized()
	if err := facts.Validate(); err != nil {
		return RuntimeDecision{}, err
	}
	return CompileRuntimeDecisionSeal(facts, decision, attempt)
}

// CompileRuntimeDecisionSeal derives the decision's exact identity from its
// supplied owner facts. It does not admit those facts, persist authority, grant
// evidence credit or authorize an operation. The owner transaction validates
// the complete resulting postimage at CAS; independent raw-input callers use
// SealRuntimeDecision. There is no validation credential or retained result.
func CompileRuntimeDecisionSeal(facts RuntimeFacts, decision RuntimeDecision, attempt int) (RuntimeDecision, error) {
	if err := decision.RequiredOutput.Validate(); err != nil {
		return RuntimeDecision{}, err
	}
	decision.Focus = decision.Focus.Normalized()
	decision.RequiredOutput = decision.RequiredOutput.Normalized()
	decision.Prerequisites = NormalizeRuntimePrerequisites(decision.Prerequisites)
	if decision.Terminal != nil {
		terminal := *decision.Terminal
		terminal.Code = strings.TrimSpace(terminal.Code)
		terminal.Summary = strings.TrimSpace(terminal.Summary)
		terminal.OriginalDiagnostic = terminal.OriginalDiagnostic.CloneOriginal()
		decision.Terminal = &terminal
	}
	requiredOutputHash := StableRequiredOutputHash(decision.RequiredOutput)
	decision.AuthoritySnapshot = AuthoritySnapshot{
		WorkspaceID:               facts.WorkspaceID,
		RunID:                     facts.RunID,
		State:                     decision.State,
		FocusID:                   decision.Focus.ID,
		RequiredOutputHash:        requiredOutputHash,
		DefinitionRevision:        facts.DefinitionRevision,
		EvidenceRevision:          facts.EvidenceRevision,
		CapabilityStateHash:       StableRuntimeCapabilityStateHash(facts.Resources.CapabilityStates),
		PrerequisiteFreshnessHash: StableRuntimePrerequisiteFreshnessHash(facts.Resources.PrerequisiteObservations),
		OperationContractRevision: facts.Activation.ExecutionContract.OperationContractRevision,
		Attempt:                   attempt,
	}
	decision.AuthoritySnapshot.AuthorityInput = runtimeEquivalentAuthorityInput(facts)
	decision.AuthoritySnapshot.AuthorityInputID = StableRuntimeEquivalentAuthorityInputID(decision.AuthoritySnapshot.AuthorityInput)
	decision.AuthoritySnapshot.ID = stableAuthoritySnapshotID(decision.AuthoritySnapshot)
	if err := decision.Validate(); err != nil {
		return RuntimeDecision{}, err
	}
	return decision, nil
}

func (d RuntimeDecision) Validate() error {
	if err := d.RequiredOutput.Validate(); err != nil {
		return err
	}
	d.Focus = d.Focus.Normalized()
	d.RequiredOutput = d.RequiredOutput.Normalized()
	if d.Focus.ID == "" {
		return fmt.Errorf("runtime decision requires a coverage focus")
	}
	terminal, known := convergenceStateContract(d.State)
	if !known {
		return fmt.Errorf("unknown convergence state %q", d.State)
	}
	if err := ValidateRequiredOutputForState(d.State, d.RequiredOutput); err != nil {
		return err
	}
	if terminal != (d.Terminal != nil) {
		return fmt.Errorf("convergence state %s terminal outcome mismatch", d.State)
	}
	if d.Terminal != nil && d.Terminal.Code == "" {
		return fmt.Errorf("terminal outcome requires a code")
	}
	if d.Terminal != nil && d.Terminal.OriginalDiagnostic != nil {
		if err := d.Terminal.OriginalDiagnostic.Validate(); err != nil {
			return fmt.Errorf("terminal owner diagnostic: %w", err)
		}
	}
	if d.State == ConvergenceStateNeedPrerequisite && len(d.Prerequisites) == 0 {
		return fmt.Errorf("prerequisite decision requires pending prerequisites")
	}
	if d.State != ConvergenceStateNeedPrerequisite && len(d.Prerequisites) != 0 {
		return fmt.Errorf("only prerequisite decisions may dispatch prerequisites")
	}
	return validateAuthoritySnapshot(d)
}

func (d RuntimeDecision) AuthorityTransaction() AuthorityTransaction {
	snapshot := d.AuthoritySnapshot
	return AuthorityTransaction{
		AuthoritySnapshotID:       snapshot.ID,
		FocusID:                   snapshot.FocusID,
		State:                     snapshot.State,
		RequiredOutputHash:        snapshot.RequiredOutputHash,
		DefinitionRevision:        snapshot.DefinitionRevision,
		EvidenceRevision:          snapshot.EvidenceRevision,
		CapabilityStateHash:       snapshot.CapabilityStateHash,
		PrerequisiteFreshnessHash: snapshot.PrerequisiteFreshnessHash,
		OperationContractRevision: snapshot.OperationContractRevision,
		AuthorityInputID:          snapshot.AuthorityInputID,
		Attempt:                   snapshot.Attempt,
	}
}

func convergenceStateContract(state ConvergenceState) (terminal bool, known bool) {
	switch state {
	case ConvergenceStateNeedPrerequisite, ConvergenceStateNeedStateChange, ConvergenceStateNeedValidation,
		ConvergenceStateNeedAssessment, ConvergenceStateNeedGovernance:
		return false, true
	case ConvergenceStateComplete:
		return true, true
	case ConvergenceStateFailed:
		return true, true
	default:
		return false, false
	}
}

func validateAuthoritySnapshot(d RuntimeDecision) error {
	s := d.AuthoritySnapshot
	if s.ID == "" || s.WorkspaceID == "" || s.RunID == "" || s.DefinitionRevision == "" || s.EvidenceRevision == "" || s.AuthorityInputID == "" {
		return fmt.Errorf("runtime decision requires a sealed authority snapshot")
	}
	if s.Attempt < 0 {
		return fmt.Errorf("authority snapshot attempt cannot be negative")
	}
	if s.State != d.State || s.FocusID != d.Focus.ID {
		return fmt.Errorf("authority snapshot does not match decision authority")
	}
	if s.RequiredOutputHash != StableRequiredOutputHash(d.RequiredOutput) {
		return fmt.Errorf("authority snapshot required output hash mismatch")
	}
	if err := s.AuthorityInput.Validate(); err != nil || s.AuthorityInputID != StableRuntimeEquivalentAuthorityInputID(s.AuthorityInput) {
		return fmt.Errorf("authority snapshot input identity mismatch")
	}
	if s.ID != stableAuthoritySnapshotID(s) {
		return fmt.Errorf("authority snapshot id mismatch")
	}
	return nil
}

func stableAuthoritySnapshotID(snapshot AuthoritySnapshot) string {
	return StableAuthoritySnapshotIDForTransaction(snapshot.WorkspaceID, snapshot.RunID, AuthorityTransaction{
		FocusID: snapshot.FocusID, State: snapshot.State, RequiredOutputHash: snapshot.RequiredOutputHash,
		DefinitionRevision: snapshot.DefinitionRevision, EvidenceRevision: snapshot.EvidenceRevision,
		CapabilityStateHash: snapshot.CapabilityStateHash, PrerequisiteFreshnessHash: snapshot.PrerequisiteFreshnessHash,
		OperationContractRevision: snapshot.OperationContractRevision, AuthorityInputID: snapshot.AuthorityInputID, Attempt: snapshot.Attempt,
	})
}

func StableAuthoritySnapshotIDForTransaction(workspaceID common.WorkspaceID, runID common.RunID, transaction AuthorityTransaction) string {
	h := newRuntimeHashWriter()
	writeHashString(h, string(workspaceID))
	writeHashString(h, string(runID))
	writeHashString(h, string(transaction.State))
	writeHashString(h, transaction.FocusID)
	writeHashString(h, transaction.RequiredOutputHash)
	writeHashString(h, transaction.DefinitionRevision)
	writeHashString(h, transaction.EvidenceRevision)
	writeHashString(h, transaction.CapabilityStateHash)
	if transaction.PrerequisiteFreshnessHash != "" {
		writeHashString(h, transaction.PrerequisiteFreshnessHash)
	}
	writeHashString(h, transaction.OperationContractRevision)
	writeHashString(h, transaction.AuthorityInputID)
	writeHashString(h, fmt.Sprintf("%d", transaction.Attempt))
	return "authority-" + hex.EncodeToString(h.Sum(nil))[:20]
}

func runtimeEquivalentAuthorityInput(facts RuntimeFacts) RuntimeEquivalentAuthorityInputIdentity {
	observations := NormalizeRuntimePrerequisiteObservations(facts.Resources.PrerequisiteObservations)
	observationHash := newRuntimeHashWriter()
	for _, observation := range observations {
		writeHashString(observationHash, observation.ObservationID)
		writeHashString(observationHash, observation.ContentHash)
	}
	return RuntimeEquivalentAuthorityInputIdentity{
		DefinitionRevision:           strings.TrimSpace(facts.DefinitionRevision),
		FocusHash:                    StableRuntimeAuthorityFocusHash(facts.Focus),
		BindingSetHash:               strings.TrimSpace(facts.ReconciliationContract.BindingSetHash),
		EvidenceRevision:             strings.TrimSpace(facts.EvidenceRevision),
		CapabilityStateHash:          StableRuntimeCapabilityStateHash(facts.Resources.CapabilityStates),
		CatalogRevisionHash:          StableRuntimeOperationAdmissibilityCatalogRevisionHash(facts.Resources.OperationAdmissibilities),
		PrerequisiteFreshnessHash:    StableRuntimePrerequisiteFreshnessHash(observations),
		OwnerObservationHash:         "owner-observation-" + hex.EncodeToString(observationHash.Sum(nil))[:20],
		ApplicabilityObservationHash: StableRuntimeEvidenceApplicabilitySemanticHash(facts.EvidenceApplicabilityDependencyPool, facts.EvidenceApplicabilityObservations),
	}.Normalized()
}

// StableRuntimeAuthorityFocusHash is the exact focus identity used by a
// sealed authority input. It intentionally covers only the historical fields
// that have always participated in RuntimeEquivalentAuthorityInputIdentity.
func StableRuntimeAuthorityFocusHash(focus CoverageFocus) string {
	focus = focus.Normalized()
	h := newRuntimeHashWriter()
	writeHashString(h, focus.ID)
	writeHashString(h, focus.SliceID)
	for _, id := range focus.CoverageWorkItemIDs {
		writeHashString(h, string(id))
	}
	for _, binding := range focus.CoverageEvidenceBindings {
		writeHashString(h, binding.ID)
		writeHashString(h, binding.Hash)
	}
	if focus.VerificationPolicy != nil {
		writeHashString(h, "verification-policy")
		writeHashString(h, StableRuntimeVerificationPolicyHash(*focus.VerificationPolicy))
	}
	return "focus-" + hex.EncodeToString(h.Sum(nil))[:20]
}

// RuntimeOperationAdmissibilityCatalogIdentity captures the four canonical
// identity fields of an owner catalog needed for assessment catalog-revision
// verification without duplicating full catalog surfaces on assessment authority.
type RuntimeOperationAdmissibilityCatalogIdentity struct {
	PrerequisiteID   string
	OwnerModuleID    string
	SnapshotID       string
	ObservedRevision string
}

func (i RuntimeOperationAdmissibilityCatalogIdentity) Normalized() RuntimeOperationAdmissibilityCatalogIdentity {
	i.PrerequisiteID = strings.TrimSpace(i.PrerequisiteID)
	i.OwnerModuleID = strings.TrimSpace(i.OwnerModuleID)
	i.SnapshotID = strings.TrimSpace(i.SnapshotID)
	i.ObservedRevision = strings.TrimSpace(i.ObservedRevision)
	return i
}

func (i RuntimeOperationAdmissibilityCatalogIdentity) Validate() error {
	i = i.Normalized()
	if i.PrerequisiteID == "" || i.OwnerModuleID == "" || i.SnapshotID == "" || i.ObservedRevision == "" {
		return fmt.Errorf("runtime operation admissibility catalog identity requires prerequisite, owner, snapshot and revision")
	}
	return nil
}

func RuntimeOperationAdmissibilityCatalogIdentityFrom(admissibility RuntimeOperationAdmissibility) RuntimeOperationAdmissibilityCatalogIdentity {
	return RuntimeOperationAdmissibilityCatalogIdentity{
		PrerequisiteID:   strings.TrimSpace(admissibility.PrerequisiteID),
		OwnerModuleID:    strings.TrimSpace(admissibility.OwnerModuleID),
		SnapshotID:       strings.TrimSpace(admissibility.SnapshotID),
		ObservedRevision: strings.TrimSpace(admissibility.ObservedRevision),
	}
}

func NormalizeRuntimeOperationAdmissibilityCatalogIdentities(values []RuntimeOperationAdmissibilityCatalogIdentity) []RuntimeOperationAdmissibilityCatalogIdentity {
	if len(values) == 0 {
		return nil
	}
	ret := make([]RuntimeOperationAdmissibilityCatalogIdentity, 0, len(values))
	for _, value := range values {
		ret = append(ret, value.Normalized())
	}
	sort.SliceStable(ret, func(i, j int) bool {
		if ret[i].PrerequisiteID != ret[j].PrerequisiteID {
			return ret[i].PrerequisiteID < ret[j].PrerequisiteID
		}
		return ret[i].OwnerModuleID < ret[j].OwnerModuleID
	})
	return nilIfEmpty(ret)
}

func RuntimeOperationAdmissibilityCatalogIdentities(values []RuntimeOperationAdmissibility) []RuntimeOperationAdmissibilityCatalogIdentity {
	identities := make([]RuntimeOperationAdmissibilityCatalogIdentity, 0, len(values))
	for _, value := range values {
		if strings.TrimSpace(value.PrerequisiteID) != "" {
			identities = append(identities, RuntimeOperationAdmissibilityCatalogIdentityFrom(value))
		}
	}
	return NormalizeRuntimeOperationAdmissibilityCatalogIdentities(identities)
}

// StableRuntimeOperationAdmissibilityCatalogIdentityHash preserves the exact
// canonical catalog revision hash over lightweight catalog identities.
func StableRuntimeOperationAdmissibilityCatalogIdentityHash(values []RuntimeOperationAdmissibilityCatalogIdentity) string {
	identities := make([]RuntimeOperationAdmissibilityCatalogIdentity, 0, len(values))
	for _, value := range values {
		value = value.Normalized()
		if value.PrerequisiteID != "" {
			identities = append(identities, value)
		}
	}
	// Preserve the original stable ordering, including duplicate sort keys.
	// The public hash does not admit or silently deduplicate those inputs.
	sort.SliceStable(identities, func(i, j int) bool {
		if identities[i].PrerequisiteID != identities[j].PrerequisiteID {
			return identities[i].PrerequisiteID < identities[j].PrerequisiteID
		}
		return identities[i].OwnerModuleID < identities[j].OwnerModuleID
	})
	h := newRuntimeHashWriter()
	for _, value := range identities {
		writeHashString(h, value.OwnerModuleID)
		writeHashString(h, value.SnapshotID)
		writeHashString(h, value.ObservedRevision)
	}
	return "catalog-" + hex.EncodeToString(h.Sum(nil))[:20]
}

// StableRuntimeOperationAdmissibilityCatalogRevisionHash is the catalog
// identity embedded in the authority input. Keeping the preimage algorithm
// public lets historical assessment adjudication prove owner-fact state
// without consulting mutable current resources.
func StableRuntimeOperationAdmissibilityCatalogRevisionHash(values []RuntimeOperationAdmissibility) string {
	return StableRuntimeOperationAdmissibilityCatalogIdentityHash(RuntimeOperationAdmissibilityCatalogIdentities(values))
}

type hashStringWriter interface {
	Write([]byte) (int, error)
}

func writeHashStrings(w hashStringWriter, values []string) {
	if buffered, ok := w.(*runtimeHashWriter); ok {
		buffered.writeCount(uint64(len(values)))
		for _, value := range values {
			buffered.writeString(value)
		}
		return
	}
	var size [8]byte
	binary.BigEndian.PutUint64(size[:], uint64(len(values)))
	_, _ = w.Write(size[:])
	for _, value := range values {
		writeHashString(w, value)
	}
}

func writeHashString(w hashStringWriter, value string) {
	if buffered, ok := w.(*runtimeHashWriter); ok {
		buffered.writeString(value)
		return
	}
	// 保持原长度前缀和正文 bytes，仅合并同一次编码的缓冲与 Write。
	encoded := make([]byte, 8+len(value))
	binary.BigEndian.PutUint64(encoded[:8], uint64(len(value)))
	copy(encoded[8:], value)
	_, _ = w.Write(encoded)
}

func normalizeStrings(values []string) []string {
	canonical := true
	for index, value := range values {
		if value == "" || strings.TrimSpace(value) != value || (index > 0 && values[index-1] >= value) {
			canonical = false
			break
		}
	}
	if canonical {
		return append([]string(nil), values...)
	}
	seen := make(map[string]struct{}, len(values))
	ret := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		ret = append(ret, value)
	}
	sort.Strings(ret)
	if len(ret) == 0 {
		return nil
	}
	return ret
}

// normalizeOrderedStrings trims and drops empty entries while preserving order
// and duplicates. Use for positional argument lists (e.g. shell args, git pathspecs)
// where sorting would change execution semantics.
func normalizeOrderedStrings(values []string) []string {
	if len(values) == 0 {
		return nil
	}
	ret := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		ret = append(ret, value)
	}
	if len(ret) == 0 {
		return nil
	}
	return ret
}

func normalizeCoverageWorkItemIDs(values []common.CoverageWorkItemID) []common.CoverageWorkItemID {
	canonical := true
	for index, value := range values {
		if value == "" || strings.TrimSpace(string(value)) != string(value) || (index > 0 && values[index-1] >= value) {
			canonical = false
			break
		}
	}
	if canonical {
		return append([]common.CoverageWorkItemID(nil), values...)
	}
	stringsValue := make([]string, 0, len(values))
	for _, value := range values {
		stringsValue = append(stringsValue, string(value))
	}
	stringsValue = normalizeStrings(stringsValue)
	ret := make([]common.CoverageWorkItemID, 0, len(stringsValue))
	for _, value := range stringsValue {
		ret = append(ret, common.CoverageWorkItemID(value))
	}
	if len(ret) == 0 {
		return nil
	}
	return ret
}

func normalizeCoverageFocusQueue(values []CoverageFocus) []CoverageFocus {
	ret := make([]CoverageFocus, 0, len(values))
	for _, value := range values {
		value = value.Normalized()
		if value.ID != "" {
			ret = append(ret, value)
		}
	}
	if len(ret) == 0 {
		return nil
	}
	return ret
}

func NormalizeRuntimePrerequisites(values []RuntimePrerequisite) []RuntimePrerequisite {
	ret := make([]RuntimePrerequisite, 0, len(values))
	seen := map[string]struct{}{}
	for _, value := range values {
		value.ID = strings.TrimSpace(value.ID)
		value.Kind = PrerequisiteKind(strings.TrimSpace(string(value.Kind)))
		value.Scope = RuntimePrerequisiteScope(strings.TrimSpace(string(value.Scope)))
		if value.Scope == "" {
			value.Scope = RuntimePrerequisiteScopeGlobal
		}
		value.FocusID = strings.TrimSpace(value.FocusID)
		if value.Scope != RuntimePrerequisiteScopeFocus {
			value.Scope = RuntimePrerequisiteScopeGlobal
			value.FocusID = ""
		}
		value.OwnerModuleID = strings.TrimSpace(value.OwnerModuleID)
		value.SubjectRef = strings.TrimSpace(value.SubjectRef)
		value.TargetSelectorRef = strings.TrimSpace(value.TargetSelectorRef)
		value.TargetSelectorOwnerRef = strings.TrimSpace(value.TargetSelectorOwnerRef)
		value.TargetSelectorSubjectRef = strings.TrimSpace(value.TargetSelectorSubjectRef)
		value.TargetSelectorCandidateRefs = normalizeStrings(value.TargetSelectorCandidateRefs)
		value.ProspectiveTargetAllOfConstraintRefs = NormalizeRuntimeProspectiveTargetAllOfConstraintRefs(value.ProspectiveTargetAllOfConstraintRefs)
		value.ProspectiveTargetRef = strings.TrimSpace(value.ProspectiveTargetRef)
		value.CapabilityClass = RuntimeCapabilityClass(strings.TrimSpace(string(value.CapabilityClass)))
		value.RequiredCapabilities = normalizeStrings(value.RequiredCapabilities)
		value.Reason = strings.TrimSpace(value.Reason)
		if value.ID == "" {
			continue
		}
		if _, ok := seen[value.ID]; ok {
			continue
		}
		seen[value.ID] = struct{}{}
		ret = append(ret, value)
	}
	sort.Slice(ret, func(i, j int) bool { return ret[i].ID < ret[j].ID })
	if len(ret) == 0 {
		return nil
	}
	return ret
}

func validateRuntimePrerequisiteProspectiveTargetAllOfDeclaration(prerequisite RuntimePrerequisite) error {
	prerequisite = NormalizeRuntimePrerequisites([]RuntimePrerequisite{prerequisite})[0]
	if err := ValidateRuntimeProspectiveTargetAllOfConstraintRefs(prerequisite.ProspectiveTargetAllOfConstraintRefs); err != nil {
		return fmt.Errorf("runtime prerequisite %q prospective target all-of declaration: %w", prerequisite.ID, err)
	}
	if len(prerequisite.ProspectiveTargetAllOfConstraintRefs) != 0 &&
		(prerequisite.Kind != PrerequisiteKindTargetSelection || prerequisite.OwnerModuleID != RuntimeModuleFile ||
			prerequisite.TargetSelectorRef == "" || prerequisite.TargetSelectorOwnerRef == "" || prerequisite.TargetSelectorSubjectRef == "") {
		return fmt.Errorf("runtime prerequisite %q prospective target all-of declaration requires one File target-selection prerequisite with a complete selector", prerequisite.ID)
	}
	return nil
}

func normalizeTargetSnapshots(values []TargetSnapshot) []TargetSnapshot {
	byTarget := make(map[string]TargetSnapshot, len(values))
	for _, value := range values {
		value.TargetRef = strings.TrimSpace(value.TargetRef)
		value.ContentHash = strings.TrimSpace(value.ContentHash)
		value.ObservedAt = strings.TrimSpace(value.ObservedAt)
		if value.TargetRef == "" {
			continue
		}
		byTarget[value.TargetRef] = value
	}
	refs := make([]string, 0, len(byTarget))
	for ref := range byTarget {
		refs = append(refs, ref)
	}
	sort.Strings(refs)
	ret := make([]TargetSnapshot, 0, len(refs))
	for _, ref := range refs {
		ret = append(ret, byTarget[ref])
	}
	if len(ret) == 0 {
		return nil
	}
	return ret
}

func isCanonicalStrings(values []string) bool {
	if len(values) == 0 {
		return values == nil
	}
	for i, s := range values {
		if s == "" || s != strings.TrimSpace(s) || (i > 0 && values[i-1] >= s) {
			return false
		}
	}
	return true
}

func isCanonicalCoverageWorkItemIDs(values []common.CoverageWorkItemID) bool {
	if len(values) == 0 {
		return values == nil
	}
	for i, s := range values {
		if s == "" || string(s) != strings.TrimSpace(string(s)) || (i > 0 && values[i-1] >= s) {
			return false
		}
	}
	return true
}

func isCanonicalTargetSnapshots(values []TargetSnapshot) bool {
	if len(values) == 0 {
		return values == nil
	}
	for i := range values {
		v := &values[i]
		if v.TargetRef == "" ||
			v.TargetRef != strings.TrimSpace(v.TargetRef) ||
			v.ContentHash != strings.TrimSpace(v.ContentHash) ||
			v.ObservedAt != strings.TrimSpace(v.ObservedAt) {
			return false
		}
		if i > 0 && values[i-1].TargetRef >= v.TargetRef {
			return false
		}
	}
	return true
}

func isCanonicalRuntimeValidationObservation(v RuntimeValidationObservation) bool {
	if v.RecipeID != strings.TrimSpace(v.RecipeID) ||
		v.ProofClass != RuntimeValidationProofClass(strings.TrimSpace(string(v.ProofClass))) ||
		v.ObservationProtocolRef != strings.TrimSpace(v.ObservationProtocolRef) ||
		v.OutputPreview != strings.TrimSpace(v.OutputPreview) {
		return false
	}
	if !isCanonicalStrings(v.ExecutedChecks) ||
		!isCanonicalStrings(v.PassedChecks) ||
		!isCanonicalStrings(v.FailedChecks) ||
		!isCanonicalStrings(v.SkippedChecks) ||
		!isCanonicalStrings(v.IncompleteChecks) {
		return false
	}
	if len(v.CheckFailures) == 0 {
		return v.CheckFailures == nil
	}
	return runtimeRawEqual(v.CheckFailures, normalizeRuntimeValidationCheckFailures(v.CheckFailures))
}

func isCanonicalEvidenceFacts(values []EvidenceFact) bool {
	if len(values) == 0 {
		return values == nil
	}
	for i := range values {
		v := &values[i]
		if v.ID == "" ||
			v.Kind != strings.TrimSpace(v.Kind) ||
			v.FocusID != strings.TrimSpace(v.FocusID) ||
			v.SubjectRef != strings.TrimSpace(v.SubjectRef) ||
			v.SourceRef != strings.TrimSpace(v.SourceRef) ||
			v.AuthoritySnapshotID != strings.TrimSpace(v.AuthoritySnapshotID) ||
			v.DispatchID != strings.TrimSpace(v.DispatchID) ||
			v.OperationID != strings.TrimSpace(v.OperationID) ||
			v.Revision != strings.TrimSpace(v.Revision) ||
			v.FailureClass != FailureClass(strings.TrimSpace(string(v.FailureClass))) ||
			v.FailureCode != strings.TrimSpace(v.FailureCode) ||
			v.FailureSignature != strings.TrimSpace(v.FailureSignature) ||
			v.FailureMessage != strings.TrimSpace(v.FailureMessage) ||
			v.Summary != strings.TrimSpace(v.Summary) ||
			v.ContentHash != strings.TrimSpace(v.ContentHash) ||
			v.Quality != common.EvidenceQuality(strings.TrimSpace(string(v.Quality))) ||
			v.EvidenceReason != strings.TrimSpace(v.EvidenceReason) {
			return false
		}
		if !isCanonicalStrings(v.EvidenceRefs) ||
			!isCanonicalStrings(v.TargetRefs) ||
			!isCanonicalStrings(v.BindingRefs) ||
			!isCanonicalCoverageWorkItemIDs(v.CoverageWorkItemIDs) ||
			!isCanonicalStrings(v.EvidenceTags) {
			return false
		}
		if v.ContentAddress != nil && *v.ContentAddress != v.ContentAddress.Normalized() {
			return false
		}
		if v.Validation != nil && !isCanonicalRuntimeValidationObservation(*v.Validation) {
			return false
		}
		if i > 0 && values[i-1].ID >= v.ID {
			return false
		}
	}
	return true
}

func NormalizeEvidenceFactsPreservingEqual(values []EvidenceFact) []EvidenceFact {
	if isCanonicalEvidenceFacts(values) {
		return clipRuntimeStateRawSliceCap(values)
	}
	return pickNormalizedSlice(values, normalizeEvidenceFacts(values), true)
}

// NormalizeEvidenceFacts canonicalizes, deduplicates, and sorts a slice of
// evidence facts by record ID.
func NormalizeEvidenceFacts(values []EvidenceFact) []EvidenceFact {
	return normalizeEvidenceFacts(values)
}

func normalizeEvidenceFacts(values []EvidenceFact) []EvidenceFact {
	ret := make([]EvidenceFact, 0, len(values))
	seen := map[common.EvidenceRecordID]struct{}{}
	for _, value := range values {
		value.Kind = strings.TrimSpace(value.Kind)
		value.FocusID = strings.TrimSpace(value.FocusID)
		value.SubjectRef = strings.TrimSpace(value.SubjectRef)
		value.SourceRef = strings.TrimSpace(value.SourceRef)
		value.AuthoritySnapshotID = strings.TrimSpace(value.AuthoritySnapshotID)
		value.DispatchID = strings.TrimSpace(value.DispatchID)
		value.OperationID = strings.TrimSpace(value.OperationID)
		value.Revision = strings.TrimSpace(value.Revision)
		value.FailureClass = FailureClass(strings.TrimSpace(string(value.FailureClass)))
		value.FailureCode = strings.TrimSpace(value.FailureCode)
		value.FailureSignature = strings.TrimSpace(value.FailureSignature)
		value.FailureMessage = strings.TrimSpace(value.FailureMessage)
		value.Summary = strings.TrimSpace(value.Summary)
		value.ContentHash = strings.TrimSpace(value.ContentHash)
		value.OwnerRevisionSet = CloneRuntimeOwnerRevisionSet(value.OwnerRevisionSet)
		value.ApplicabilityDependencies = CloneRuntimeEvidenceApplicabilityDependencies(value.ApplicabilityDependencies)
		if value.ContentAddress != nil {
			address := value.ContentAddress.Clone()
			value.ContentAddress = &address
		}
		value.EvidenceRefs = normalizeStrings(value.EvidenceRefs)
		value.TargetRefs = normalizeStrings(value.TargetRefs)
		value.BindingRefs = normalizeStrings(value.BindingRefs)
		value.CoverageWorkItemIDs = normalizeCoverageWorkItemIDs(value.CoverageWorkItemIDs)
		value.Quality = common.EvidenceQuality(strings.TrimSpace(string(value.Quality)))
		value.EvidenceReason = strings.TrimSpace(value.EvidenceReason)
		value.EvidenceTags = normalizeStrings(value.EvidenceTags)
		if value.Validation != nil {
			observation := value.Validation.Clone()
			value.Validation = &observation
		}
		if value.ExitCode != nil {
			exitCode := *value.ExitCode
			value.ExitCode = &exitCode
		}
		if value.ID == "" {
			continue
		}
		if _, ok := seen[value.ID]; ok {
			continue
		}
		seen[value.ID] = struct{}{}
		ret = append(ret, value)
	}
	sort.Slice(ret, func(i, j int) bool { return ret[i].ID < ret[j].ID })
	if len(ret) == 0 {
		return nil
	}
	return ret
}

func normalizeRuntimeAssessmentFacts(values []RuntimeAssessmentFact) []RuntimeAssessmentFact {
	ret := make([]RuntimeAssessmentFact, 0, len(values))
	seen := map[string]struct{}{}
	for _, value := range values {
		value.ID = strings.TrimSpace(value.ID)
		value.Revision = strings.TrimSpace(value.Revision)
		value.AdjudicationHash = strings.TrimSpace(value.AdjudicationHash)
		value.FocusID = strings.TrimSpace(value.FocusID)
		value.SliceID = strings.TrimSpace(value.SliceID)
		value.Scope = strings.TrimSpace(value.Scope)
		value.RequirementID = strings.TrimSpace(value.RequirementID)
		value.RequirementText = strings.TrimSpace(value.RequirementText)
		value.CoverageWorkItemIDs = normalizeCoverageWorkItemIDs(value.CoverageWorkItemIDs)
		value.ClaimedDisposition = value.ClaimedDisposition.Normalized()
		value.Disposition = value.Disposition.Normalized()
		if len(value.Items) > 0 {
			items := make([]RuntimeAssessmentItemFact, 0, len(value.Items))
			for _, item := range value.Items {
				item = item.Normalized()
				if item.CoverageWorkItemID != "" {
					items = append(items, item)
				}
			}
			value.Items = items
		}
		if value.Gap != nil {
			gap := value.Gap.Normalized()
			value.Gap = &gap
		}
		value.Summary = strings.TrimSpace(value.Summary)
		value.EvidenceRefs = normalizeStrings(value.EvidenceRefs)
		value.ArtifactRefs = normalizeStrings(value.ArtifactRefs)
		if value.FocusID == "" {
			continue
		}
		key := value.FocusID
		if value.ID != "" {
			key = value.ID
		}
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		ret = append(ret, value)
	}
	sort.Slice(ret, func(i, j int) bool {
		if ret[i].Revision != ret[j].Revision {
			return ret[i].Revision < ret[j].Revision
		}
		return ret[i].ID < ret[j].ID
	})
	return nilIfEmpty(ret)
}
