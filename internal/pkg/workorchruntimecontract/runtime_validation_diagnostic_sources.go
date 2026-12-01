package workorchruntimecontract

import (
	"fmt"
	"reflect"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

// An opt-in input-review extension, not execution authority. Native identity is
// opaque to Core; only the declaring capability owner may resolve it.
const RuntimeValidationDiagnosticSourceReviewV1 = "validation/diagnostic-source-review/v1"
const RuntimeValidationDiagnosticSourceLimit = 64
const RuntimeValidationDiagnosticSourceMaxFiles = 64
const RuntimeValidationDiagnosticSourceMaxBytes = 256 * 1024
const RuntimeValidationDiagnosticSourceMaxReportBytes = 64 * 1024

// Diagnostic-source reviews and ordinary input reviews have separate finite
// envelopes determined by their declared semantic scope.
func RuntimeValidationInputReviewBounds(s RuntimeValidationInputReviewSubject) (files, bytes, report int) {
	if s.DiagnosticSourceContractRef == RuntimeValidationDiagnosticSourceReviewV1 {
		return RuntimeValidationDiagnosticSourceMaxFiles, RuntimeValidationDiagnosticSourceMaxBytes, RuntimeValidationDiagnosticSourceMaxReportBytes
	}
	return RuntimeValidationInputReviewMaxFiles, RuntimeValidationInputReviewMaxBytes, RuntimeValidationInputReviewMaxReportBytes
}

type RuntimeValidationDiagnosticSource struct {
	SourceRef      string `json:"sourceRef"`
	NativeCaseRef  string `json:"nativeCaseRef"`
	InputTargetRef string `json:"inputTargetRef"`
	// Present for capability-owner execution observations. Semantic review
	// subjects already retain the exact bytes in Files; provenance is not a
	// second semantic consistency judgment.
	InputContentHash string `json:"inputContentHash,omitempty"`
}

type RuntimeValidationDiagnosticSourceReview struct {
	SourceRef       string   `json:"sourceRef"`
	Conclusion      string   `json:"conclusion"`
	Reason          string   `json:"reason"`
	InputTargetRefs []string `json:"inputTargetRefs"`
	UncertaintyKind string   `json:"uncertaintyKind,omitempty"`
}

func validateRuntimeDiagnosticSourceSubject(s RuntimeValidationInputReviewSubject) error {
	if s.DiagnosticSourceContractRef == "" {
		if s.DiagnosticSources != nil {
			return fmt.Errorf("diagnostic sources require an explicit diagnostic-source review contract")
		}
		return nil
	}
	if s.ProtocolRef != RuntimeValidationInputReviewProtocol || s.DiagnosticSourceContractRef != RuntimeValidationDiagnosticSourceReviewV1 || len(s.DiagnosticSources) == 0 || len(s.DiagnosticSources) > RuntimeValidationDiagnosticSourceLimit {
		return fmt.Errorf("unsupported or incomplete diagnostic source review contract")
	}
	previous := ""
	natives := map[string]bool{}
	for _, source := range s.DiagnosticSources {
		if source.InputContentHash != "" {
			return fmt.Errorf("semantic sources use exact subject files, not execution-only input hashes")
		}
		if !boundedValidationExecutionRef(source.SourceRef, 512) || source.SourceRef <= previous || !boundedValidationExecutionRef(source.NativeCaseRef, 1024) || natives[source.NativeCaseRef] {
			return fmt.Errorf("diagnostic sources require canonical unique complete identities")
		}
		found := false
		for _, file := range s.Files {
			if file.TargetRef == source.InputTargetRef {
				found = true
			}
		}
		if !found {
			return fmt.Errorf("diagnostic source has no exact observed input bytes")
		}
		natives[source.NativeCaseRef], previous = true, source.SourceRef
	}
	return nil
}

func validateRuntimeDiagnosticSourceReview(r RuntimeValidationInputReview, s RuntimeValidationInputReviewSubject) error {
	if s.DiagnosticSourceContractRef == "" {
		if r.DiagnosticSources != nil {
			return runtimeInputViolation(".diagnosticSources", "undeclared_diagnostic_sources", "omit diagnosticSources without an owner declaration", "review without declared diagnostic sources cannot add source findings")
		}
		return nil
	}
	if len(r.DiagnosticSources) != len(s.DiagnosticSources) {
		return runtimeInputViolation(".diagnosticSources", "incomplete_diagnostic_source_set", "exactly one review per declared diagnostic source", "review must independently cover every declared diagnostic source")
	}
	seen := map[string]bool{}
	for index, review := range r.DiagnosticSources {
		path := fmt.Sprintf(".diagnosticSources[%d]", index)
		if seen[review.SourceRef] || review.Reason == "" || strings.TrimSpace(review.Reason) != review.Reason || !utf8.ValidString(review.Reason) || len(review.Reason) > RuntimeValidationInputReviewMaxReasonBytes {
			return runtimeInputViolation(path, "invalid_diagnostic_source_review", "unique declared sourceRef and bounded nonempty UTF-8 reason without surrounding whitespace", "invalid or duplicate diagnostic source review")
		}
		var source *RuntimeValidationDiagnosticSource
		for i := range s.DiagnosticSources {
			if s.DiagnosticSources[i].SourceRef == review.SourceRef {
				source = &s.DiagnosticSources[i]
			}
		}
		if source == nil || !slices.Contains(review.InputTargetRefs, source.InputTargetRef) || !reflect.DeepEqual(review.InputTargetRefs, normalizeStrings(review.InputTargetRefs)) {
			return runtimeInputViolation(path+".inputTargetRefs", "missing_diagnostic_input", "unique sorted observed refs including this declared source's exact inputTargetRef", "diagnostic source review omits its exact input")
		}
		for _, ref := range review.InputTargetRefs {
			found := false
			for _, file := range s.Files {
				if file.TargetRef == ref {
					found = true
				}
			}
			if !found {
				return runtimeInputViolation(path+".inputTargetRefs", "unobserved_diagnostic_input", "refs from selected owner input-review subject.files only", "diagnostic review references unobserved input")
			}
		}
		switch review.Conclusion {
		case RuntimeValidationInputConsistent, RuntimeValidationInputConflict, RuntimeValidationInputInconclusive:
		default:
			return runtimeInputViolation(path+".conclusion", "unsupported_diagnostic_conclusion", "consistent | conflict | inconclusive", "unsupported diagnostic review conclusion")
		}
		if err := validateRuntimeInputReviewUncertainty(path, review.Conclusion, review.UncertaintyKind, s); err != nil {
			return err
		}
		seen[review.SourceRef] = true
	}
	return nil
}

func writeRuntimeDiagnosticSourceSubjectHash(h interface{ Write([]byte) (int, error) }, s RuntimeValidationInputReviewSubject) {
	if s.DiagnosticSourceContractRef == "" && s.DiagnosticSources == nil {
		return
	}
	writeHashString(h, s.DiagnosticSourceContractRef)
	for _, source := range s.DiagnosticSources {
		writeHashString(h, source.SourceRef)
		writeHashString(h, source.NativeCaseRef)
		writeHashString(h, source.InputTargetRef)
	}
}

func writeRuntimeDiagnosticSourceReviewHash(h interface{ Write([]byte) (int, error) }, sources []RuntimeValidationDiagnosticSourceReview) {
	if len(sources) == 0 {
		return
	}
	writeHashString(h, RuntimeValidationDiagnosticSourceReviewV1)
	for _, source := range sources {
		writeHashString(h, source.SourceRef)
		writeHashString(h, source.Conclusion)
		writeHashString(h, source.Reason)
		writeHashStrings(h, source.InputTargetRefs)
		writeRuntimeInputReviewUncertaintyHash(h, source.UncertaintyKind)
	}
}

func runtimeValidationBindingRequiresBehavior(binding RuntimeValidationProofRequirementBinding) bool {
	if binding.InputReview == nil || binding.InputReview.ExecutionPlan == nil {
		return true
	}
	for _, stage := range binding.InputReview.ExecutionPlan.Stages {
		if stage.Identity.RequireBehavior {
			return true
		}
	}
	return false
}

// Reverse proof against the immutable owner binding, not a current inventory.
// Core compares opaque identities only; native parsing and actual attribution
// remain the capability owner's responsibility.
func ValidateRuntimeValidationDiagnosticExecution(observation RuntimeValidationObservation, binding RuntimeValidationProofRequirementBinding, scope []string) error {
	c := observation.ExecutionConjunction
	if c == nil {
		return nil
	}
	if err := validateRuntimeExecutionSourceBinding(c, binding, scope); err != nil {
		return err
	}
	hasSources := false
	for _, stage := range c.Stages {
		for _, ref := range stage.FailedSourceRefs {
			if !runtimeValidationSourceMatches(c, binding, ref, "") {
				return fmt.Errorf("failed source is absent from owner input or execution inventory")
			}
		}
		for _, child := range stage.NativeExecutions {
			if !runtimeValidationSourceMatches(c, binding, child.SourceRef, child.NativeCaseRef) {
				return fmt.Errorf("native execution changed owner source identity")
			}
		}
		hasSources = hasSources || stage.DiagnosticSourceRef != "" || stage.BehaviorTargetRefs != nil
	}
	if err := validateRuntimeFailedSourceBodies(c, binding); err != nil {
		return err
	}
	if c.Complete {
		return nil
	}
	extended := binding.InputReview != nil && binding.InputReview.DiagnosticSourceContractRef == RuntimeValidationDiagnosticSourceReviewV1
	// A noncomplete ordinary execution can retain behavior observed before a
	// later deadline/storage failure. It is historical output, not source
	// attribution or repair authority. The failure consumer below separately
	// requires attribution whenever a structured repair observation is present.
	if !hasSources {
		return nil
	}
	if !extended || binding.Validate() != nil || c.Validate() != nil || observation.RecipeID != binding.ValidationRecipeID || observation.ObservationProtocolRef != c.ProtocolRef {
		return fmt.Errorf("diagnostic execution has no exact sealed source binding")
	}
	for _, check := range binding.CheckAttestations {
		if check.ObservationProtocolRef != c.ProtocolRef || check.ExecutionStagesHash != c.RequiredStagesHash {
			return fmt.Errorf("diagnostic execution changed sealed protocol or stages")
		}
	}
	hasPlan := binding.InputReview != nil && binding.InputReview.ExecutionPlan != nil
	requireBehavior := runtimeValidationBindingRequiresBehavior(binding)
	var targets []string
	for _, stage := range c.Stages {
		if stage.DiagnosticSourceRef == "" {
			continue
		}
		if hasPlan && stage.Identity.RequireBehavior != requireBehavior {
			return fmt.Errorf("diagnostic stage behavior requirement differs from sealed execution plan")
		}
		if requireBehavior && len(stage.BehaviorTargetRefs) == 0 {
			return fmt.Errorf("diagnostic stage requires behavior target attribution")
		}
		if !runtimeValidationSourceMatches(c, binding, stage.DiagnosticSourceRef, "") {
			return fmt.Errorf("diagnostic execution source is absent from owner inventory")
		}
		if stage.DiagnosticReproduction.Validate() != nil {
			return fmt.Errorf("source behavior requires its actual reproduction relation")
		}
		originFound := false
		for _, origin := range c.Stages {
			originFound = originFound || origin.Identity.ID == stage.DiagnosticOriginStageID && slices.Contains(origin.FailedSourceRefs, stage.DiagnosticSourceRef)
		}
		if !originFound {
			return fmt.Errorf("source behavior is not bound to an original failed source")
		}
		for _, ref := range stage.BehaviorTargetRefs {
			if !slices.Contains(scope, ref) {
				return fmt.Errorf("diagnostic behavior target is outside original owner scope")
			}
			targets = append(targets, ref)
		}
	}
	if !reflect.DeepEqual(normalizeStrings(targets), c.BehaviorTargetRefs) {
		return fmt.Errorf("diagnostic behavior is not the exact independently attributed source union")
	}
	return nil
}

// The immutable binding, not optional receipt fields, selects the source
// contract. A repair-authorizing failure may not erase attribution or borrow
// targets outside the exact source-stage union. Unobserved failures remain
// persistable without granting repair authority; bindings without source declarations cannot gain them.
func ValidateRuntimeValidationDiagnosticFailureObservation(observation *RuntimeValidationObservation, binding RuntimeValidationProofRequirementBinding, scope []string, failure *RuntimeValidationFailureObservation, diagnostic *ValidationFailureDiagnostic) error {
	if diagnostic != nil && (diagnostic.TargetRejection != nil || diagnostic.Unavailability != "") {
		if err := validateRuntimeValidationInputDiagnostic(*diagnostic); err != nil {
			return err
		}
		if failure != nil {
			return fmt.Errorf("rejected diagnostic transaction cannot carry repair observation authority")
		}
	}
	if observation != nil {
		if err := ValidateRuntimeValidationDiagnosticExecution(*observation, binding, scope); err != nil {
			return err
		}
	}
	if binding.InputReview == nil || binding.InputReview.DiagnosticSourceContractRef != RuntimeValidationDiagnosticSourceReviewV1 {
		return nil
	}
	// Build/dependency rejection is a tool fact about a prerequisite stage,
	// not a failed assertion needing independent behavior attribution. Consume
	// the owner's typed classification; never parse native diagnostics here.
	if diagnostic != nil && (diagnostic.Class == ValidationDiagnosticBuildFailed || diagnostic.Class == ValidationDiagnosticDependencyMismatch) {
		return validateRuntimeValidationPrerequisiteFailure(observation, binding, scope, failure, *diagnostic)
	}
	if failure == nil {
		return nil
	}
	if observation == nil || observation.ExecutionConjunction == nil || observation.ExecutionConjunction.Complete {
		return fmt.Errorf("diagnostic failure requires original independently attributed source execution")
	}
	hasSources := false
	var requiredSources, observedSources []string
	for _, stage := range observation.ExecutionConjunction.Stages {
		requiredSources = append(requiredSources, stage.FailedSourceRefs...)
		if stage.DiagnosticSourceRef != "" {
			observedSources = append(observedSources, stage.DiagnosticSourceRef)
		}
		if stage.NativeSourceFailure != "" {
			return fmt.Errorf("native source failure cannot authorize repair")
		}
		for _, child := range stage.NativeExecutions {
			if !child.TerminalComplete || child.TimedOut || child.CleanupFailed || !child.Stdout.Complete || !child.Stderr.Complete || child.Stdout.Storage == nil || child.Stderr.Storage == nil || child.Stdout.Storage.Reference == "" || child.Stderr.Storage.Reference == "" {
				return fmt.Errorf("diagnostic native execution requires complete stored original output")
			}
		}
		hasSources = hasSources || stage.DiagnosticSourceRef != ""
		if stage.Stdout.Storage == nil || stage.Stderr.Storage == nil || stage.Stdout.Storage.Reference == "" || stage.Stderr.Storage.Reference == "" {
			return fmt.Errorf("diagnostic failure requires all original output storage, not historical attribution alone")
		}
	}
	if !hasSources {
		return fmt.Errorf("diagnostic failure requires original independently attributed source execution")
	}
	if len(requiredSources) == 0 || !reflect.DeepEqual(normalizeStrings(requiredSources), normalizeStrings(observedSources)) {
		return fmt.Errorf("repair requires the complete original failed source union, not partial behavior")
	}
	requireBehavior := runtimeValidationBindingRequiresBehavior(binding)
	if requireBehavior {
		if len(observation.ExecutionConjunction.BehaviorTargetRefs) == 0 || !reflect.DeepEqual(failure.CandidateTargetRefs, observation.ExecutionConjunction.BehaviorTargetRefs) {
			return fmt.Errorf("diagnostic failure candidates differ from original independently attributed source union")
		}
		return nil
	}
	if len(observation.ExecutionConjunction.BehaviorTargetRefs) != 0 {
		if !reflect.DeepEqual(failure.CandidateTargetRefs, observation.ExecutionConjunction.BehaviorTargetRefs) {
			return fmt.Errorf("diagnostic failure candidates differ from original independently attributed source union")
		}
		return nil
	}
	if diagnostic == nil || len(failure.CandidateTargetRefs) == 0 || failure.DiagnosticClass != diagnostic.Class ||
		!sameStrings(failure.CandidateTargetRefs, diagnostic.TargetRefs) ||
		failure.DiagnosticHash != StableRuntimeValidationFailureObservationDiagnosticHash(*diagnostic, scope) {
		return fmt.Errorf("diagnostic failure candidates differ from typed owner diagnostic or sealed scope")
	}
	for _, ref := range failure.CandidateTargetRefs {
		if !slices.Contains(scope, ref) {
			return fmt.Errorf("diagnostic failure target %q is outside sealed scope", ref)
		}
	}
	return nil
}

func validateRuntimeValidationPrerequisiteFailure(observation *RuntimeValidationObservation, binding RuntimeValidationProofRequirementBinding, scope []string, failure *RuntimeValidationFailureObservation, diagnostic ValidationFailureDiagnostic) error {
	if observation == nil || observation.ExecutionConjunction == nil || observation.ExecutionConjunction.Complete || observation.ProofClass != "" ||
		observation.RecipeID != binding.ValidationRecipeID || observation.ObservationProtocolRef != observation.ExecutionConjunction.ProtocolRef {
		return fmt.Errorf("prerequisite failure requires its original incomplete execution")
	}
	c := observation.ExecutionConjunction
	if err := c.Validate(); err != nil {
		return err
	}
	if len(c.Stages) == 0 || len(c.BehaviorTargetRefs) != 0 {
		return fmt.Errorf("prerequisite failure cannot borrow behavior attribution")
	}
	for _, check := range binding.CheckAttestations {
		if check.ObservationProtocolRef != c.ProtocolRef || check.ExecutionStagesHash != c.RequiredStagesHash {
			return fmt.Errorf("prerequisite failure changed sealed protocol or stages")
		}
	}
	var previousEnd time.Time
	for index, stage := range c.Stages {
		start, startErr := time.Parse(time.RFC3339Nano, stage.StartedAt)
		end, endErr := time.Parse(time.RFC3339Nano, stage.FinishedAt)
		if startErr != nil || endErr != nil || end.Before(start) || index > 0 && start.Before(previousEnd) {
			return fmt.Errorf("prerequisite failure has invalid stage execution order")
		}
		previousEnd = end
		if !stage.Started || stage.TimedOut || stage.CleanupFailed || stage.SourceBefore == "" || stage.SourceBefore != stage.SourceAfter ||
			index > 0 && c.Stages[index-1].SourceAfter != stage.SourceBefore || stage.DiagnosticSourceRef != "" || len(stage.BehaviorTargetRefs) != 0 {
			return fmt.Errorf("prerequisite failure lacks unchanged original stage source")
		}
		for _, output := range []RuntimeValidationOutputIdentity{stage.Stdout, stage.Stderr} {
			if !output.Complete || output.Storage == nil || output.Storage.Reference == "" || output.Storage.OmittedReason != "" {
				return fmt.Errorf("prerequisite failure requires complete original output storage")
			}
		}
		if index < len(c.Stages)-1 && (stage.ExitCode != 0 || stage.KnownFailure || !stage.TerminalComplete) {
			return fmt.Errorf("prerequisite failure followed an unsettled stage")
		}
	}
	stage := c.Stages[len(c.Stages)-1]
	isProtectedInputBuildFailure := diagnostic.Class == ValidationDiagnosticBuildFailed &&
		diagnostic.RecommendedEvidenceTargetType == ValidationEvidenceTargetValidationInput
	if isProtectedInputBuildFailure && failure != nil {
		return fmt.Errorf("protected input compile failure cannot carry structured implementation repair observation")
	}
	if (stage.Identity.RequireBehavior && (!isProtectedInputBuildFailure || failure != nil)) || !stage.KnownFailure || stage.ExitCode == 0 || stage.FailureCode == "" ||
		diagnostic.Stage != stage.Identity.ID || int64(diagnostic.ExitCode) != stage.ExitCode || diagnostic.TimedOut || diagnostic.CommandPolicyViolation {
		return fmt.Errorf("prerequisite diagnostic does not match original failed stage")
	}
	if failure != nil && (failure.DiagnosticClass != diagnostic.Class || !sameStrings(failure.CandidateTargetRefs, diagnostic.TargetRefs) ||
		failure.DiagnosticHash != StableRuntimeValidationFailureObservationDiagnosticHash(diagnostic, scope)) {
		return fmt.Errorf("prerequisite failure changed typed diagnostic candidates or scope")
	}
	return nil
}
