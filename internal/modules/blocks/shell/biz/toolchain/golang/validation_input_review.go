package golang

import (
	"github.com/muidea/workorch/internal/modules/blocks/shell/biz/toolchain"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

// The adapter supplies bytes, never a consistency verdict. Include the entire
// v3 input namespace, or the v4 check's exact package, and module definitions;
// exceeding the bounded review envelope is explicit unavailability, not a
// truncated or inferred review. Delivery code is still proved by execution.
func shellInputReview(directory string, targets []string, binding runtimecontract.RuntimeValidationProofRequirementBinding) (*runtimecontract.RuntimeValidationInputReviewSubject, string) {
	return shellReadValidationInputSubject(directory, targets, binding, true)
}

// Shared source selection and byte reader for review and structural maintenance.
// The latter is explicitly not a semantic subject and cannot publish readiness.
func shellReadValidationInputSubject(directory string, targets []string, binding runtimecontract.RuntimeValidationProofRequirementBinding, review bool, maintenanceTargets ...string) (*runtimecontract.RuntimeValidationInputReviewSubject, string) {
	root, err := os.OpenRoot(directory)
	if err != nil {
		return nil, "validation_input_review_source_unavailable"
	}
	defer root.Close()
	prefix := "workorch_validation/entrypoint/"
	pkg, scopeErr := shellIsolatedValidationPackage(binding.CheckAttestations)
	if scopeErr != nil {
		return nil, "validation_input_review_mapping_unsupported"
	}
	if pkg != "" {
		prefix = pkg + "/"
		if code := shellIsolatedInputScopeCode(targets, pkg); code != "" {
			return nil, code
		}
		if code := shellIsolatedInputSourceSetCode(root, targets, pkg); code != "" {
			return nil, code
		}
	}
	protocol := ""
	if len(binding.CheckAttestations) != 0 {
		protocol = binding.CheckAttestations[0].ObservationProtocolRef
	}
	closureInputScope, closureExtraFiles := false, []string(nil)
	if pkg != "" && shellProjectMultiFailureProtocol(protocol) {
		closureInputScope, closureExtraFiles = resolveShellProjectInputReviewScope(directory, protocol, pkg)
	}
	var refs []string
	for _, target := range toolchain.NormalizeStrings(targets) {
		if toolchain.SandboxPathExcluded(target) {
			continue
		}
		// Other packages' tests remain mandatory execution inputs, but are not
		// semantic inputs to this requirement's independent review. Helpers and
		// fixtures belonging to another isolated harness cannot be borrowed.
		projectInput := false
		if shellProjectMultiFailureProtocol(protocol) && !strings.HasPrefix(target, "workorch_validation/") {
			if closureInputScope {
				projectInput = slices.Contains(closureExtraFiles, target)
			} else {
				projectInput = !strings.HasSuffix(target, ".go")
			}
		}
		if (!review && slices.Contains(maintenanceTargets, target)) || projectInput || strings.HasPrefix(target, prefix) || target == "go.mod" || target == "go.sum" || target == "go.work" || target == "go.work.sum" {
			refs = append(refs, target)
		}
	}
	maxFiles, maxBytes := runtimecontract.RuntimeValidationInputReviewMaxFiles, runtimecontract.RuntimeValidationInputReviewMaxBytes
	if shellProjectMultiFailureProtocol(protocol) {
		maxFiles, maxBytes = runtimecontract.RuntimeValidationDiagnosticSourceMaxFiles, runtimecontract.RuntimeValidationDiagnosticSourceMaxBytes
	}
	if len(refs) == 0 || len(refs) > maxFiles {
		return nil, "validation_input_review_capacity_exceeded"
	}
	slices.Sort(refs)
	subject := &runtimecontract.RuntimeValidationInputReviewSubject{ProtocolRef: runtimecontract.RuntimeValidationInputReviewProtocol}
	if binding.InputReview != nil && binding.InputReview.Recipe != nil {
		method := *binding.InputReview.Recipe
		method.Args = slices.Clone(method.Args)
		subject.Recipe = &method
	}
	if pkg != "" {
		subject.ScopeContractRef, subject.ScopeRequirements = shellIsolatedReviewScopeContractRef, shellIsolatedReviewScopeRequirements
		if shellProjectObservationProtocol(binding.CheckAttestations[0].ObservationProtocolRef) {
			subject.ScopeContractRef, subject.ScopeRequirements = shellProjectReviewScopeContractRef, shellProjectReviewScopeRequirements
		}
		if binding.CheckAttestations[0].ObservationProtocolRef == shellGoConjunctiveEntrypointObservationProtocolRef {
			subject.ScopeContractRef, subject.ScopeRequirements = shellConjunctiveReviewScopeContractRef, shellConjunctiveReviewScopeRequirements
		}
	}
	remaining := int64(maxBytes)
	for _, ref := range refs {
		info, err := root.Lstat(filepath.FromSlash(ref))
		if err != nil || !info.Mode().IsRegular() {
			return nil, "validation_input_review_source_unavailable"
		}
		if info.Size() > remaining {
			return nil, "validation_input_review_capacity_exceeded"
		}
		file, err := root.Open(filepath.FromSlash(ref))
		if err != nil {
			return nil, "validation_input_review_source_unavailable"
		}
		content, readErr := io.ReadAll(io.LimitReader(file, remaining+1))
		file.Close()
		if readErr != nil || !utf8.Valid(content) {
			return nil, "validation_input_review_source_unavailable"
		}
		if int64(len(content)) > remaining {
			return nil, "validation_input_review_capacity_exceeded"
		}
		remaining -= int64(len(content))
		subject.Files = append(subject.Files, runtimecontract.RuntimeValidationInputReviewFile{TargetRef: ref, Content: string(content), ContentHash: runtimecontract.RuntimeValidationInputContentHash(string(content))})
	}
	neighborMaintenance := !review && pkg != "" && len(maintenanceTargets) > 0
	for _, target := range maintenanceTargets {
		if strings.HasPrefix(target, pkg+"/") {
			neighborMaintenance = false
			break
		}
	}
	if neighborMaintenance {
		for _, target := range maintenanceTargets {
			if !slices.Contains(refs, target) {
				return nil, "validation_input_review_source_unavailable"
			}
		}
	} else {
		for _, check := range binding.CheckAttestations {
			if !slices.Contains(refs, shellReviewedNativeCheckTarget(check.NativeCheckRef)) {
				return nil, "validation_input_review_source_unavailable"
			}
			if pkg != "" && check.SupplementalNativeCheckRef != "" && !slices.Contains(refs, shellSupplementTargetRef(check.NativeCheckRef)) {
				return nil, "validation_input_review_source_unavailable"
			}
		}
	}
	if !review {
		return subject, ""
	}
	subject.EvaluationScope = runtimecontract.RuntimeValidationInputSemantics
	if shellProjectMultiFailureProtocol(binding.CheckAttestations[0].ObservationProtocolRef) {
		subject.ProtocolRef = runtimecontract.RuntimeValidationInputReviewProtocol
		if binding.CheckAttestations[0].ObservationProtocolRef == shellProjectMultiFailureArtifactProtocolRef {
			subject.ScopeContractRef, subject.ScopeRequirements = shellProjectMultiFailureArtifactReviewScopeRef, shellProjectMultiFailureArtifactReviewRequirements
		} else {
			subject.ScopeContractRef, subject.ScopeRequirements = shellProjectMultiFailureReviewScopeRef, shellProjectMultiFailureRequirements
		}
		subject.DiagnosticSourceContractRef = runtimecontract.RuntimeValidationDiagnosticSourceReviewV1
		var code string
		subject.DiagnosticSources, code = shellProjectDiagnosticSourceInventory(subject.Files)
		if code != "" {
			return nil, code
		}
	}
	var planErr error
	subject.ExecutionPlan, planErr = shellProjectReviewExecutionPlan(subject, binding)
	if planErr != nil {
		return nil, "validation_input_review_mapping_unsupported"
	}
	subject.Hash = runtimecontract.StableRuntimeValidationInputReviewSubjectHash(*subject, binding)
	if subject.ValidateAgainstBinding(binding) != nil {
		return nil, "validation_input_review_source_unavailable"
	}
	return subject, ""
}
