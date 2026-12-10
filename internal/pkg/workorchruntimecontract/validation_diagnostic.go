package workorchruntimecontract

import (
	"fmt"
	"reflect"
	"strings"
	"unicode/utf8"
)

const (
	ValidationFailureDiagnosticSchemaVersion = "workorch.validationFailureDiagnostic"

	ValidationDiagnosticCommandInvalid            = "validation_command_invalid"
	ValidationDiagnosticEnvironmentMissing        = "validation_environment_missing"
	ValidationDiagnosticDependencyMismatch        = "validation_dependency_mismatch"
	ValidationDiagnosticToolchainMismatch         = "validation_toolchain_mismatch"
	ValidationDiagnosticBuildFailed               = "validation_build_failed"
	ValidationDiagnosticTestFailed                = "validation_test_failed"
	ValidationDiagnosticTimeout                   = "validation_timeout"
	ValidationDiagnosticOutputInconclusive        = "validation_output_inconclusive"
	ValidationDiagnosticEvidenceBindingMissing    = "validation_evidence_binding_missing"
	ValidationDiagnosticContractViolation         = "validation_contract_violation"
	ValidationDiagnosticEvidenceMetadataMissing   = "validation_evidence_metadata_missing"
	ValidationDiagnosticScratchRequired           = "validation_scratch_required"
	ValidationDiagnosticScratchEscape             = "validation_scratch_escape"
	ValidationDiagnosticProcessControlForbidden   = "validation_process_control_forbidden"
	ValidationDiagnosticDetachedProcessForbidden  = "validation_detached_process_forbidden"
	ValidationDiagnosticShellSafetyUnproven       = "validation_shell_safety_unproven"
	ValidationDiagnosticManagedValidationRequired = "managed_validation_required"
	ValidationDiagnosticImplementationGap         = "implementation_gap_detected"
	ValidationDiagnosticExternalDependency        = "external_dependency_missing"
	ValidationDiagnosticProviderTransient         = "provider_transient_failure"
	ValidationDiagnosticRuntimeMisalignment       = "runtime_internal_contract_misalignment"

	ValidationEvidenceTargetCommandContract    = "command_contract"
	ValidationEvidenceTargetEnvironment        = "environment"
	ValidationEvidenceTargetDependencyContract = "dependency_contract"
	ValidationEvidenceTargetToolchainContract  = "toolchain_contract"
	ValidationEvidenceTargetValidationOutput   = "validation_output"
	ValidationEvidenceTargetBehaviorEvidence   = "behavior_evidence"
	ValidationEvidenceTargetCoverageBinding    = "coverage_binding"
	ValidationEvidenceTargetFailureSurface     = "failure_surface"
	ValidationEvidenceTargetValidationInput    = "validation_input"
)

type ValidationFailureDiagnostic struct {
	// Diagnostic transaction failure, never execution uncertainty or repair authority.
	Unavailability                RuntimeValidationDiagnosticUnavailability `json:"unavailability,omitempty"`
	TargetRejection               *RuntimeValidationFailureTargetRejection  `json:"targetRejection,omitempty"`
	InputRepair                   *RuntimeValidationInputRepair             `json:"inputRepair,omitempty"`
	InputLocations                []RuntimeValidationInputLocation          `json:"inputLocations,omitempty"`
	FailureLocations              []RuntimeValidationFailureLocation        `json:"failureLocations,omitempty"`
	InputAddition                 RuntimeValidationInputAddition            `json:"inputAddition,omitzero"`
	SchemaVersion                 string                                    `json:"schemaVersion,omitempty"`
	Class                         string                                    `json:"class,omitempty"`
	OwnerCode                     string                                    `json:"ownerCode,omitempty"`
	Reason                        string                                    `json:"reason,omitempty"`
	RecommendedEvidenceTargetType string                                    `json:"recommendedEvidenceTargetType,omitempty"`
	Stage                         string                                    `json:"stage,omitempty"`
	Operation                     string                                    `json:"operation,omitempty"`
	CommandKind                   string                                    `json:"commandKind,omitempty"`
	ExitCode                      int                                       `json:"exitCode,omitempty"`
	TimedOut                      bool                                      `json:"timedOut,omitempty"`
	CommandPolicyViolation        bool                                      `json:"commandPolicyViolation,omitempty"`
	UnavailableCommand            string                                    `json:"unavailableCommand,omitempty"`
	TargetRefs                    []string                                  `json:"targetRefs,omitempty"`
	ObservationType               string                                    `json:"observationType,omitempty"`
	EvidenceMode                  string                                    `json:"evidenceMode,omitempty"`
	StdoutPreview                 string                                    `json:"stdoutPreview,omitempty"`
	StderrPreview                 string                                    `json:"stderrPreview,omitempty"`
}

type RuntimeValidationDiagnosticUnavailability string

const (
	ValidationDiagnosticAssertionsUnavailable   RuntimeValidationDiagnosticUnavailability = "assertions_unavailable"
	ValidationDiagnosticSourcesUnavailable      RuntimeValidationDiagnosticUnavailability = "sources_unavailable"
	ValidationDiagnosticCapacityExceeded        RuntimeValidationDiagnosticUnavailability = "capacity_exceeded"
	ValidationDiagnosticReproductionUnavailable RuntimeValidationDiagnosticUnavailability = "reproduction_unavailable"
	ValidationDiagnosticBehaviorUnobserved      RuntimeValidationDiagnosticUnavailability = "behavior_unobserved"
	ValidationDiagnosticInputChanged            RuntimeValidationDiagnosticUnavailability = "input_changed"
	ValidationDiagnosticExecutionUnavailable    RuntimeValidationDiagnosticUnavailability = "execution_unavailable"
	ValidationDiagnosticDeadlineExceeded        RuntimeValidationDiagnosticUnavailability = "deadline_exceeded"
)

func (u RuntimeValidationDiagnosticUnavailability) Validate() error {
	switch u {
	case "", ValidationDiagnosticAssertionsUnavailable, ValidationDiagnosticSourcesUnavailable,
		ValidationDiagnosticCapacityExceeded, ValidationDiagnosticReproductionUnavailable,
		ValidationDiagnosticBehaviorUnobserved, ValidationDiagnosticInputChanged,
		ValidationDiagnosticExecutionUnavailable, ValidationDiagnosticDeadlineExceeded:
		return nil
	default:
		return fmt.Errorf("unknown validation diagnostic unavailability %q", u)
	}
}

// RuntimeValidationFailureTargetRejection explains why the complete candidate
// transaction cannot become a repair observation. It never grants a target or
// an action. Full source output remains in the original owner diagnostic store.
type RuntimeValidationFailureTargetRejection struct {
	Code string `json:"code"`
	// Count at the rejecting boundary (tool candidates, marker, or merged
	// union). An earlier rejection never asserts that later sources were
	// admitted or that this is the size of an unconstructed overall union.
	CandidateCount int `json:"candidateCount"`
	Limit          int `json:"limit"`
}

const (
	RuntimeFailureTargetsInvalid       = "invalid_candidates"
	RuntimeFailureTargetsOverCapacity  = "capacity_exceeded"
	RuntimeFailureTargetsOutsideScope  = "outside_sealed_scope"
	RuntimeFailureTargetsInvalidMarker = "invalid_marker"
)

func (r *RuntimeValidationFailureTargetRejection) Clone() *RuntimeValidationFailureTargetRejection {
	if r == nil {
		return nil
	}
	c := *r
	return &c
}

func (r RuntimeValidationFailureTargetRejection) Validate() error {
	if r.Limit != RuntimeFailureTargetObservationMaxTargetRefs || r.CandidateCount < 0 {
		return fmt.Errorf("failure target rejection requires the shared capacity and a nonnegative count")
	}
	switch r.Code {
	case RuntimeFailureTargetsOverCapacity:
		if r.CandidateCount <= r.Limit {
			return fmt.Errorf("failure target capacity rejection requires an overflowing union")
		}
	case RuntimeFailureTargetsOutsideScope:
		if r.CandidateCount == 0 {
			return fmt.Errorf("failure target scope rejection requires observed candidates")
		}
	case RuntimeFailureTargetsInvalid, RuntimeFailureTargetsInvalidMarker:
	default:
		return fmt.Errorf("unknown failure target rejection code")
	}
	return nil
}

const (
	RuntimeValidationFailureLocationMaxCount   = 16
	RuntimeValidationFailureLocationMessageMax = 512
)

// RuntimeValidationFailureLocation records a bounded, owner-observed failure
// coordinate within the sealed target scope. It supplies factual location context
// without exposing raw execution logs or overriding owner repair authority.
type RuntimeValidationFailureLocation struct {
	TargetRef string `json:"targetRef"`
	Line      int    `json:"line"`
	Column    int    `json:"column,omitempty"`
	Message   string `json:"message"`
}

func normalizeRuntimeValidationFailureLocations(values []RuntimeValidationFailureLocation) []RuntimeValidationFailureLocation {
	if len(values) == 0 {
		return nil
	}
	ret := make([]RuntimeValidationFailureLocation, len(values))
	for i, value := range values {
		value.TargetRef = strings.TrimSpace(value.TargetRef)
		value.Message = strings.TrimSpace(value.Message)
		ret[i] = value
	}
	return ret
}

func ValidateRuntimeValidationFailureLocations(values []RuntimeValidationFailureLocation) error {
	if len(values) > RuntimeValidationFailureLocationMaxCount {
		return fmt.Errorf("validation failure locations exceed bound %d", RuntimeValidationFailureLocationMaxCount)
	}
	for _, value := range values {
		target := strings.TrimSpace(value.TargetRef)
		msg := strings.TrimSpace(value.Message)
		if target == "" || value.Line < 1 || value.Column < 0 || msg == "" || len(msg) > RuntimeValidationFailureLocationMessageMax || !utf8.ValidString(msg) || strings.ContainsRune(msg, 0) {
			return fmt.Errorf("invalid validation failure location")
		}
	}
	return nil
}

func (d ValidationFailureDiagnostic) Normalized() ValidationFailureDiagnostic {
	d.TargetRejection = d.TargetRejection.Clone()
	d.InputRepair = d.InputRepair.Clone()
	d.InputLocations = append([]RuntimeValidationInputLocation(nil), d.InputLocations...)
	d.FailureLocations = normalizeRuntimeValidationFailureLocations(d.FailureLocations)
	d.InputAddition = d.InputAddition.Normalized()
	d.SchemaVersion = strings.TrimSpace(d.SchemaVersion)
	d.Class = strings.TrimSpace(d.Class)
	d.OwnerCode = strings.TrimSpace(d.OwnerCode)
	d.Reason = strings.TrimSpace(d.Reason)
	d.RecommendedEvidenceTargetType = strings.TrimSpace(d.RecommendedEvidenceTargetType)
	d.Stage = strings.TrimSpace(d.Stage)
	d.Operation = CanonicalRuntimeBlockKind(d.Operation)
	d.CommandKind = strings.TrimSpace(d.CommandKind)
	d.UnavailableCommand = strings.TrimSpace(d.UnavailableCommand)
	d.TargetRefs = normalizeStrings(d.TargetRefs)
	d.ObservationType = strings.TrimSpace(d.ObservationType)
	d.EvidenceMode = strings.TrimSpace(d.EvidenceMode)
	d.StdoutPreview = strings.TrimSpace(d.StdoutPreview)
	d.StderrPreview = strings.TrimSpace(d.StderrPreview)
	return d
}

func (d ValidationFailureDiagnostic) Clone() ValidationFailureDiagnostic {
	d = d.Normalized()
	d.TargetRefs = append([]string(nil), d.TargetRefs...)
	return d
}

func sameValidationFailureDiagnostic(left, right *ValidationFailureDiagnostic) bool {
	if left == nil && right == nil {
		return true
	}
	if left == nil || right == nil {
		return false
	}
	l := left.Normalized()
	r := right.Normalized()
	return l.Unavailability == r.Unavailability && reflect.DeepEqual(l.TargetRejection, r.TargetRejection) && SameRuntimeValidationInputRepair(l.InputRepair, r.InputRepair) && reflect.DeepEqual(l.InputLocations, r.InputLocations) && reflect.DeepEqual(l.FailureLocations, r.FailureLocations) && l.InputAddition == r.InputAddition && l.SchemaVersion == r.SchemaVersion && l.Class == r.Class && l.OwnerCode == r.OwnerCode && l.Reason == r.Reason &&
		l.RecommendedEvidenceTargetType == r.RecommendedEvidenceTargetType && l.Stage == r.Stage &&
		l.Operation == r.Operation && l.CommandKind == r.CommandKind && l.ExitCode == r.ExitCode &&
		l.TimedOut == r.TimedOut && l.CommandPolicyViolation == r.CommandPolicyViolation &&
		l.UnavailableCommand == r.UnavailableCommand && sameStrings(l.TargetRefs, r.TargetRefs) &&
		l.ObservationType == r.ObservationType && l.EvidenceMode == r.EvidenceMode &&
		l.StdoutPreview == r.StdoutPreview && l.StderrPreview == r.StderrPreview
}

// SameValidationFailureDiagnostic reports canonical equality for the bounded
// typed diagnostic. Runtime aggregate invariants use it to prove that the
// reducer-facing copy and the immutable owner-diagnostic copy have not drifted
// across persistence or recovery.
func SameValidationFailureDiagnostic(left, right *ValidationFailureDiagnostic) bool {
	return sameValidationFailureDiagnostic(left, right)
}

// RuntimeValidationDiagnosticIsProtectedInputCompileFailure reports whether d
// is a complete, bounded build diagnostic attributed solely to protected
// validation input(s) without an attested deterministic input patch.
func RuntimeValidationDiagnosticIsProtectedInputCompileFailure(d *ValidationFailureDiagnostic) bool {
	if d == nil {
		return false
	}
	normalized := d.Normalized()
	return normalized.Class == ValidationDiagnosticBuildFailed &&
		normalized.RecommendedEvidenceTargetType == ValidationEvidenceTargetValidationInput &&
		normalized.InputRepair == nil &&
		len(normalized.FailureLocations) > 0 &&
		!normalized.TimedOut
}

// RuntimeValidationDiagnosticIsProtectedInputContractViolation reports whether
// an incomplete validation execution deterministically violated the owner's
// protected-input execution contract (e.g. mutating the read-only workspace
// snapshot, skipping required checks, or breaking native channel protocol)
// with bounded locations and untruncated observation output.
func RuntimeValidationDiagnosticIsProtectedInputContractViolation(diagnostic *ValidationFailureDiagnostic, observation *RuntimeValidationObservation) bool {
	if diagnostic == nil || observation == nil {
		return false
	}
	d := diagnostic.Normalized()
	o := observation.Normalized()
	return d.Class == ValidationDiagnosticContractViolation &&
		d.Unavailability == "" &&
		d.OwnerCode != "" &&
		d.RecommendedEvidenceTargetType == ValidationEvidenceTargetValidationInput &&
		d.InputRepair == nil &&
		d.InputAddition == (RuntimeValidationInputAddition{}) &&
		!d.TimedOut &&
		len(d.FailureLocations) > 0 &&
		len(o.FailedChecks) == 0 &&
		len(o.IncompleteChecks) > 0 &&
		!o.OutputTruncated &&
		!o.FailureDetailsTruncated
}

// RuntimeValidationDiagnosticIsProtectedInputAssertionCapacityExceeded reports
// whether an incomplete validation failure exceeded the bounded native assertion
// capacity solely at protected validation input location(s) while raw
// execution streams remained complete and untruncated.
func RuntimeValidationDiagnosticIsProtectedInputAssertionCapacityExceeded(diagnostic *ValidationFailureDiagnostic, observation *RuntimeValidationObservation) bool {
	if diagnostic == nil || observation == nil {
		return false
	}
	d := diagnostic.Normalized()
	o := observation.Normalized()
	return d.Class == ValidationDiagnosticOutputInconclusive &&
		d.Unavailability == ValidationDiagnosticCapacityExceeded &&
		d.OwnerCode != "" &&
		d.RecommendedEvidenceTargetType == ValidationEvidenceTargetValidationInput &&
		d.InputRepair == nil &&
		d.InputAddition == (RuntimeValidationInputAddition{}) &&
		!d.TimedOut &&
		len(d.FailureLocations) > 0 &&
		len(o.FailedChecks) > 0 &&
		!o.OutputTruncated &&
		o.FailureDetailsTruncated
}
