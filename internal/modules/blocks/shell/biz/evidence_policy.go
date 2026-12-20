package shell

import (
	"github.com/muidea/workorch/internal/modules/blocks/shell/biz/toolchain"
	"path/filepath"
	"strings"

	"github.com/muidea/workorch/internal/pkg/common"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

func applyShellEvidencePolicies(policies []runtimecontract.RuntimeEvidencePolicy, command string, args []string, recipeID string, output *toolchain.CommandResult) {
	if output == nil {
		return
	}
	for _, policy := range runtimecontract.NormalizeRuntimeEvidencePolicies(policies) {
		if !shellEvidencePolicyApplies(policy, command, args, recipeID) {
			continue
		}
		if shellEvidencePolicyZeroWork(policy, output) {
			output.EvidenceQuality = firstNonEmptyEvidencePolicyValue(policy.QualityOnZeroWork, string(common.EvidenceQualityInconclusive))
			output.EvidenceReason = firstNonEmptyEvidencePolicyValue(policy.EvidenceReason, "command completed without producing required evidence")
			output.ZeroWork = true
			if tags := policy.EvidenceTags; len(tags) > 0 {
				output.EvidenceTags = append([]string(nil), tags...)
			}
			return
		}
	}
}

func shellEvidencePolicyApplies(policy runtimecontract.RuntimeEvidencePolicy, command string, args []string, recipeID string) bool {
	appliesTo := strings.TrimSpace(policy.AppliesTo)
	if appliesTo != "" && appliesTo != "shell/command" {
		return false
	}
	if policy.RecipeAdapterRef != "" && strings.TrimSpace(recipeID) != policy.ID {
		return false
	}
	if expected := strings.TrimSpace(policy.CommandName); expected != "" {
		base := strings.ToLower(filepath.Base(strings.TrimSpace(command)))
		if base != strings.ToLower(expected) && base != strings.ToLower(expected)+".exe" {
			return false
		}
	}
	for _, required := range policy.ArgsContain {
		found := false
		for _, arg := range args {
			if strings.TrimSpace(arg) == required {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

func shellEvidencePolicyZeroWork(policy runtimecontract.RuntimeEvidencePolicy, output *toolchain.CommandResult) bool {
	// Zero-work markers describe a successful validation that executed no
	// matching checks. A failed aggregate command can contain the same marker
	// for an unrelated package; its non-zero exit remains the authoritative
	// owner fact.
	if output == nil || output.ExitCode != 0 {
		return false
	}
	if output.ValidationObservation != nil {
		observation := output.ValidationObservation.Normalized()
		if len(observation.ExecutedChecks) != 0 || len(observation.PassedChecks) != 0 || len(observation.FailedChecks) != 0 || len(observation.SkippedChecks) != 0 {
			return false
		}
	}
	text := strings.ToLower(strings.Join([]string{
		strings.TrimSpace(output.Stdout),
		strings.TrimSpace(output.Stderr),
	}, "\n"))
	if strings.TrimSpace(text) == "" {
		return false
	}
	for _, marker := range policy.WorkEvidenceMarkers {
		if marker != "" && strings.Contains(text, strings.ToLower(marker)) {
			return false
		}
	}
	for _, marker := range policy.ZeroWorkMarkers {
		if marker != "" && strings.Contains(text, strings.ToLower(marker)) {
			return true
		}
	}
	return false
}

func firstNonEmptyEvidencePolicyValue(value string, fallback string) string {
	if value = strings.TrimSpace(value); value != "" {
		return value
	}
	return fallback
}
