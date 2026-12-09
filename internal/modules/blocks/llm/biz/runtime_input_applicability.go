package llm

import (
	"cmp"
	"path"
	"slices"
	"strings"

	"github.com/muidea/workorch/internal/pkg/common"
	rc "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

const runtimeCorpusObservationInstruction = "Use this complete owner corpus only to understand the current bound implementation, dependencies and proof requirements against the entire original C1 Goal/DoD. This is source observation, not an instruction to generate validation inputs, execute validation or claim coverage. Only the current sealed task authorizes proposals; source presence and work effects grant no acceptance credit."

func runtimeCandidateInputAdditionSiblingInputs(c rc.RuntimeCandidateContext) (map[string][]rc.RuntimeValidationInputReviewFile, map[string]bool) {
	if c.RequiredState != rc.ConvergenceStateNeedStateChange || c.Failure == nil || c.Failure.ValidationDiagnostic == nil {
		return nil, nil
	}
	addition := c.Failure.ValidationDiagnostic.InputAddition.Normalized()
	if addition == (rc.RuntimeValidationInputAddition{}) || !slices.Contains(c.Focus.ProspectiveTargetRefs, addition.TargetRef) {
		return nil, nil
	}
	targetDir := path.Dir(addition.TargetRef)
	var (
		siblingFiles  = make(map[string][]rc.RuntimeValidationInputReviewFile)
		activeRecipes = make(map[string]bool)
		seenFiles     = make(map[string]map[rc.RuntimeValidationInputReviewFile]struct{})
	)
	for _, catalog := range rc.NormalizeRuntimeOperationAdmissibilities(c.Resources.OperationAdmissibilities) {
		for _, surface := range catalog.ValidationSurfaces {
			key := catalog.OwnerModuleID + "\x00" + surface.ID
			for _, binding := range surface.ProofRequirementBindings {
				if !slices.Contains(c.Focus.CoverageWorkItemIDs, binding.CoverageWorkItemID) {
					continue
				}
				matchesAddition := false
				for _, check := range binding.CheckAttestations {
					if check.RequiredCheckRef == addition.RequiredCheckRef && check.NativeCheckRef == addition.OriginalNativeCheckRef {
						matchesAddition = true
						break
					}
				}
				if !matchesAddition {
					continue
				}
				activeRecipes[key] = true
				if binding.InputReview == nil || targetDir == "" || targetDir == "." {
					continue
				}
				for _, raw := range binding.InputReview.Files {
					f := raw
					f.TargetRef = strings.TrimSpace(f.TargetRef)
					f.ContentHash = strings.TrimSpace(f.ContentHash)
					if f.TargetRef == "" || f.Content == "" || f.TargetRef == addition.TargetRef || path.Dir(f.TargetRef) != targetDir {
						continue
					}
					if seenFiles[key] == nil {
						seenFiles[key] = make(map[rc.RuntimeValidationInputReviewFile]struct{})
					}
					if _, dup := seenFiles[key][f]; !dup {
						seenFiles[key][f] = struct{}{}
						siblingFiles[key] = append(siblingFiles[key], f)
					}
				}
			}
		}
	}
	for key, files := range siblingFiles {
		slices.SortFunc(files, func(a, b rc.RuntimeValidationInputReviewFile) int {
			if d := cmp.Compare(a.TargetRef, b.TargetRef); d != 0 {
				return d
			}
			if d := cmp.Compare(a.ContentHash, b.ContentHash); d != 0 {
				return d
			}
			return cmp.Compare(a.Content, b.Content)
		})
		siblingFiles[key] = files
	}
	return siblingFiles, activeRecipes
}

// The full typed candidate context is still validated before these pure provider
// projections. A matching CWI alone does not make a generation corpus applicable:
// only a state-changing task can prepare/revise inputs or need implementation
// dependencies. Validation/assessment/governance candidates consume their own
// sealed bindings and observations, not an unrelated generation task.
func runtimeCandidateFailureReviewInputs(c rc.RuntimeCandidateContext) map[string][]rc.RuntimeValidationInputReviewFile {
	currentFailure := runtimeCurrentValidationFailure(c)
	if c.RequiredState != rc.ConvergenceStateNeedStateChange || currentFailure == nil || currentFailure.Validation == nil {
		return nil
	}
	editableTargets := make(map[string]struct{})
	if c.ImplementationWorkContent != nil {
		for _, snap := range c.ImplementationWorkContent.Snapshots {
			if target := strings.TrimSpace(snap.TargetRef); target != "" {
				editableTargets[target] = struct{}{}
			}
		}
	}
	for _, group := range [][]string{c.Focus.TargetRefs, c.Focus.ProspectiveTargetRefs} {
		for _, target := range group {
			if target = strings.TrimSpace(target); target != "" {
				editableTargets[target] = struct{}{}
			}
		}
	}
	failureTargets := make(map[string]struct{})
	for _, cf := range currentFailure.Validation.CheckFailures {
		if target := strings.TrimSpace(cf.TargetRef); target != "" {
			failureTargets[target] = struct{}{}
		}
	}
	for _, src := range currentFailure.Validation.FailedSourceInputs {
		if target := strings.TrimSpace(src.TargetRef); target != "" {
			failureTargets[target] = struct{}{}
		}
	}
	addDiagnosticFailureLocations := func(f *rc.FailureFact) {
		if f == nil || f.ValidationDiagnostic == nil {
			return
		}
		for _, loc := range f.ValidationDiagnostic.FailureLocations {
			if target := strings.TrimSpace(loc.TargetRef); target != "" {
				failureTargets[target] = struct{}{}
			}
		}
	}
	addDiagnosticFailureLocations(c.Failure)
	if c.RepairDirective != nil {
		addDiagnosticFailureLocations(c.RepairDirective.CurrentFailure)
	}
	failedChecks := make(map[string]struct{}, len(currentFailure.Validation.FailedChecks))
	for _, check := range currentFailure.Validation.FailedChecks {
		if check = strings.TrimSpace(check); check != "" {
			failedChecks[check] = struct{}{}
		}
	}
	focusCWIs := make(map[common.CoverageWorkItemID]struct{}, len(c.Focus.CoverageWorkItemIDs))
	for _, id := range c.Focus.CoverageWorkItemIDs {
		focusCWIs[id] = struct{}{}
	}
	reviewFiles := make(map[string][]rc.RuntimeValidationInputReviewFile)
	seenFiles := make(map[string]map[rc.RuntimeValidationInputReviewFile]struct{})
	for _, catalog := range rc.NormalizeRuntimeOperationAdmissibilities(c.Resources.OperationAdmissibilities) {
		for _, surface := range catalog.ValidationSurfaces {
			for _, binding := range surface.ProofRequirementBindings {
				if _, inFocus := focusCWIs[binding.CoverageWorkItemID]; !inFocus || binding.InputReview == nil || len(binding.InputReview.Files) == 0 {
					continue
				}
				recipeID := strings.TrimSpace(binding.ValidationRecipeID)
				if recipeID == "" {
					recipeID = strings.TrimSpace(surface.ID)
				}
				if recipeID == "" || recipeID != currentFailure.Validation.RecipeID {
					continue
				}
				key := catalog.OwnerModuleID + "\x00" + recipeID
				var matched []rc.RuntimeValidationInputReviewFile
				for _, f := range binding.InputReview.Files {
					target := strings.TrimSpace(f.TargetRef)
					if target == "" {
						continue
					}
					if _, editable := editableTargets[target]; editable {
						continue
					}
					if _, byTarget := failureTargets[target]; byTarget {
						matched = append(matched, rc.RuntimeValidationInputReviewFile{TargetRef: target, ContentHash: f.ContentHash, Content: f.Content})
					}
				}
				if len(matched) == 0 && len(failedChecks) > 0 {
					attestationMatched := false
					for _, att := range binding.CheckAttestations {
						for _, candidate := range []string{att.RequiredCheckRef, att.NativeCheckRef, att.SupplementalNativeCheckRef} {
							if _, ok := failedChecks[strings.TrimSpace(candidate)]; ok {
								attestationMatched = true
								break
							}
						}
						if attestationMatched {
							break
						}
					}
					if attestationMatched {
						for _, f := range binding.InputReview.Files {
							target := strings.TrimSpace(f.TargetRef)
							if target == "" {
								continue
							}
							if _, editable := editableTargets[target]; editable {
								continue
							}
							matched = append(matched, rc.RuntimeValidationInputReviewFile{TargetRef: target, ContentHash: f.ContentHash, Content: f.Content})
						}
					}
				}
				if len(matched) == 0 {
					continue
				}
				seen := seenFiles[key]
				if seen == nil {
					seen = make(map[rc.RuntimeValidationInputReviewFile]struct{})
					seenFiles[key] = seen
				}
				for _, f := range matched {
					if _, exists := seen[f]; exists {
						continue
					}
					seen[f] = struct{}{}
					reviewFiles[key] = append(reviewFiles[key], f)
				}
			}
		}
	}
	for key, files := range reviewFiles {
		slices.SortFunc(files, func(a, b rc.RuntimeValidationInputReviewFile) int {
			return cmp.Or(cmp.Compare(a.TargetRef, b.TargetRef), cmp.Compare(a.ContentHash, b.ContentHash))
		})
		reviewFiles[key] = files
	}
	return reviewFiles
}

func runtimeCandidateApplicableGenerationContexts(c rc.RuntimeCandidateContext, m rc.RuntimeCandidateContractManifest) []runtimeValidationGenerationContextProjection {
	if c.RequiredState != rc.ConvergenceStateNeedStateChange {
		return nil
	}
	values := runtimeValidationGenerationContexts(c.Focus.CoverageWorkItemIDs, c.Focus.ProspectiveTargetRefs, c.Resources.OperationAdmissibilities)
	preparations := runtimeCandidateApplicablePreparations(c)
	siblingInputs, additionRecipes := runtimeCandidateInputAdditionSiblingInputs(c)
	failureReviewInputs := runtimeCandidateFailureReviewInputs(c)
	if len(failureReviewInputs) > 0 || len(siblingInputs) > 0 {
		present := make(map[string]bool, len(values))
		for _, v := range values {
			present[v.OwnerModuleID+"\x00"+v.ValidationRecipeID] = true
		}
		selected := make(map[common.CoverageWorkItemID]bool, len(c.Focus.CoverageWorkItemIDs))
		for _, id := range c.Focus.CoverageWorkItemIDs {
			selected[id] = true
		}
		for _, catalog := range rc.NormalizeRuntimeOperationAdmissibilities(c.Resources.OperationAdmissibilities) {
			for _, surface := range catalog.ValidationSurfaces {
				if surface.GenerationContext != nil {
					continue
				}
				key := catalog.OwnerModuleID + "\x00" + surface.ID
				if present[key] || (len(failureReviewInputs[key]) == 0 && len(siblingInputs[key]) == 0) {
					continue
				}
				var hashes []string
				var coverage []runtimeValidationGenerationCoverage
				for _, binding := range surface.ProofRequirementBindings {
					if !selected[binding.CoverageWorkItemID] {
						continue
					}
					hashes = append(hashes, binding.RequirementHash)
					coverage = append(coverage, runtimeValidationGenerationCoverage{
						CoverageWorkItemID: binding.CoverageWorkItemID,
						RequirementHash:    binding.RequirementHash,
						RequiredCheckRefs:  slices.Clone(binding.RequiredCheckRefs),
					})
				}
				if len(hashes) == 0 {
					continue
				}
				slices.Sort(hashes)
				hashes = slices.Compact(hashes)
				values = append(values, runtimeValidationGenerationContextProjection{
					OwnerModuleID:       catalog.OwnerModuleID,
					CatalogSnapshotID:   catalog.SnapshotID,
					ValidationRecipeID:  surface.ID,
					RequirementHashes:   hashes,
					RequiredCoverage:    coverage,
					CoverageInstruction: runtimeValidationGenerationCoverageInstruction,
					Context:             nil,
				})
				present[key] = true
			}
		}
	}
	for i := range values {
		key := values[i].OwnerModuleID + "\x00" + values[i].ValidationRecipeID
		generate := additionRecipes[key]
		for _, p := range preparations {
			if p.ValidationRecipeID == values[i].ValidationRecipeID {
				generate = true
			}
		}
		if b := m.ImplementationWorkingBinding; b != nil && b.InputRevision != nil && b.InputRevision.Binding.ValidationRecipeID == values[i].ValidationRecipeID {
			generate = true
		}
		seen := make(map[rc.RuntimeValidationInputReviewFile]struct{})
		var merged []rc.RuntimeValidationInputReviewFile
		for _, group := range [][]rc.RuntimeValidationInputReviewFile{siblingInputs[key], failureReviewInputs[key]} {
			for _, f := range group {
				if _, ok := seen[f]; ok {
					continue
				}
				seen[f] = struct{}{}
				merged = append(merged, f)
			}
		}
		if len(merged) > 0 {
			slices.SortFunc(merged, func(a, b rc.RuntimeValidationInputReviewFile) int {
				return cmp.Or(cmp.Compare(a.TargetRef, b.TargetRef), cmp.Compare(a.ContentHash, b.ContentHash))
			})
			values[i].ExistingInputFiles = merged
		}
		if !generate {
			if len(values[i].ExistingInputFiles) > 0 {
				values[i].CoverageInstruction = runtimeCorpusObservationInstruction + " Any existingInputFiles are read-only failing validation inputs from the active check; inspect them to understand what the check asserts, and do not modify them unless authorized by outputContract."
			} else {
				values[i].CoverageInstruction = runtimeCorpusObservationInstruction
			}
		}
	}
	return values
}

func runtimeCandidateApplicablePreparations(c rc.RuntimeCandidateContext) []runtimeSemanticNativeCheckAttestationProjection {
	if c.RequiredState != rc.ConvergenceStateNeedStateChange {
		return nil
	}
	return runtimeCandidateValidationProofPreparations(c.Focus, c.Resources.OperationAdmissibilities)
}

func runtimeCoverageIntersects(a, b []common.CoverageWorkItemID) bool {
	for _, id := range a {
		if slices.Contains(b, id) {
			return true
		}
	}
	return false
}

// No recent-N window substitutes for causal scope. Keep every related fact,
// including explicit allowed evidence and the current failure outside any tail.
// Facts without matching scope are retained only through explicit references.
func runtimeCandidateRelevantEvidence(c rc.RuntimeCandidateContext, values []rc.EvidenceFact) []rc.EvidenceFact {
	facts := rc.RuntimeFacts{Focus: c.Focus, Evidence: c.Evidence}.Normalized()
	allowed := rc.AcceptedEvidenceRefsForFocus(facts)
	failure := c.Failure
	if c.RepairDirective != nil && c.RepairDirective.CurrentFailure != nil {
		failure = c.RepairDirective.CurrentFailure
	}
	var result []rc.EvidenceFact
	for _, v := range values {
		if (v.FocusID != "" && v.FocusID == c.Focus.ID) || runtimeCoverageIntersects(v.CoverageWorkItemIDs, c.Focus.CoverageWorkItemIDs) || slices.Contains(allowed, string(v.ID)) || (failure != nil && failure.Signature != "" && v.FailureSignature == failure.Signature) {
			result = append(result, v)
		}
	}
	return result
}

func runtimeCandidateRelevantAssessments(c rc.RuntimeCandidateContext) []rc.RuntimeAssessmentFact {
	var result []rc.RuntimeAssessmentFact
	for _, v := range c.Assessments {
		if (v.FocusID != "" && v.FocusID == c.Focus.ID) || runtimeCoverageIntersects(v.CoverageWorkItemIDs, c.Focus.CoverageWorkItemIDs) {
			result = append(result, v)
		}
	}
	return result
}
