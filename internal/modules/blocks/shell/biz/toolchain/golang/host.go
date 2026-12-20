package golang

import (
	"os/user"
	"path/filepath"
	"strings"

	"github.com/muidea/workorch/internal/modules/blocks/shell/biz/toolchain"
	modulecommon "github.com/muidea/workorch/internal/modules/blocks/shell/pkg/common"
	"github.com/muidea/workorch/internal/pkg/common"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

const GoTestObservationProtocolRef = shellGoTestObservationProtocolRef

type Adapter struct {
	Host toolchain.Host
}

func NewAdapter(host toolchain.Host) *Adapter {
	return &Adapter{Host: host}
}

func EnvAllowlistKeys() []string {
	return []string{"GOCACHE", "GOMODCACHE"}
}

func HostCacheOverrides(values map[string]string, hostHome, scratch string) map[string]string {
	overrides := map[string]string{}
	// Go's content-addressed build/module caches are owner technical caches, not
	// workspace authority. Reuse their explicit host locations so every managed
	// validation does not cold-compile the toolchain or download dependencies.
	if cache := hostCachePath(values["GOCACHE"], hostHome, filepath.Join(".cache", "go-build")); cache != "" {
		overrides["GOCACHE"] = cache
	} else {
		overrides["GOCACHE"] = filepath.Join(scratch, "cache", "go-build")
	}
	if cache := hostCachePath(values["GOMODCACHE"], hostHome, filepath.Join("go", "pkg", "mod")); cache != "" {
		overrides["GOMODCACHE"] = cache
	}
	return overrides
}

func hostCachePath(explicit, hostHome, homeRelative string) string {
	value := strings.TrimSpace(explicit)
	if value == "off" {
		return ""
	}
	if value == "" {
		resolvedHome := strings.TrimSpace(hostHome)
		if resolvedHome == "" {
			if current, err := user.Current(); err == nil {
				resolvedHome = strings.TrimSpace(current.HomeDir)
			}
		}
		if resolvedHome != "" {
			value = filepath.Join(resolvedHome, homeRelative)
		}
	}
	if value == "" || !filepath.IsAbs(value) {
		return ""
	}
	return filepath.Clean(value)
}

func ValidationDiagnosticMayIdentifyRepairSurface(diagnostic runtimecontract.ValidationFailureDiagnostic) bool {
	return toolchain.ValidationDiagnosticMayIdentifyImplementationEffect(diagnostic.Class) ||
		(diagnostic.Class == runtimecontract.ValidationDiagnosticDependencyMismatch &&
			diagnostic.RecommendedEvidenceTargetType == runtimecontract.ValidationEvidenceTargetDependencyContract &&
			diagnostic.OwnerCode == modulecommon.ValidationDiagnosticCodeModuleChecksumUpdate &&
			len(diagnostic.TargetRefs) == 1 && diagnostic.TargetRefs[0] == "go.sum")
}

func ClassifyExecutedProofClass(output *toolchain.CommandResult, request toolchain.CommandRequest, command string, args []string) {
	if output == nil || output.ValidationObservation == nil {
		return
	}
	if !toolchain.InputHasManagedValidation(request) || output.Status != "completed" || output.ExitCode != 0 ||
		output.ZeroWork || output.OutputTruncated || output.EvidenceQuality != string(common.EvidenceQualityValid) ||
		output.ValidationObservation.RecipeID != request.ValidationRecipeID || len(output.ValidationObservation.PassedChecks) == 0 ||
		len(output.ValidationObservation.ExecutedChecks) == 0 || len(output.ValidationObservation.FailedChecks) != 0 ||
		len(output.ValidationObservation.SkippedChecks) != 0 || len(output.ValidationObservation.IncompleteChecks) != 0 {
		return
	}
	observation := output.ValidationObservation
	switch {
	case shellRequiresWorkspaceBehavior(request) && toolchain.StringIncluded(output.EvidenceTags, "workspace_behavior_observed"):
		observation.ProofClass = runtimecontract.RuntimeValidationProofBehavioral
	case observation.ObservationProtocolRef == shellGoTestObservationProtocolRef &&
		filepath.Base(strings.TrimSpace(command)) == "go" && len(args) != 0 && args[0] == "test" && shellGoTestJSONEnabled(args[1:]):
		observation.ProofClass = runtimecontract.RuntimeValidationProofExecuted
	}
}
