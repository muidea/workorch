package workorchruntimecontract

import (
	"fmt"
	"strings"
)

const RuntimeDeterministicValidationRuleSingleSealedRecipe = "single_sealed_validation_recipe"

// RuntimeCompiledValidationAttempt records code origin and sealed manifest
// lineage for a deterministic single-recipe validation operation compiled without
// calling an LLM provider.
type RuntimeCompiledValidationAttempt struct {
	Rule               string
	ManifestHash       string
	CandidateHash      string
	BindingID          string
	ValidationRecipeID string
	CandidateManifest  *RuntimeCandidateContractManifest
}

func (c RuntimeCompiledValidationAttempt) Normalized() RuntimeCompiledValidationAttempt {
	c.Rule = strings.TrimSpace(c.Rule)
	c.ManifestHash = strings.TrimSpace(c.ManifestHash)
	c.CandidateHash = strings.TrimSpace(c.CandidateHash)
	c.BindingID = strings.TrimSpace(c.BindingID)
	c.ValidationRecipeID = strings.TrimSpace(c.ValidationRecipeID)
	if c.CandidateManifest != nil {
		manifest := c.CandidateManifest.Normalized()
		c.CandidateManifest = &manifest
	}
	return c
}

func (c RuntimeCompiledValidationAttempt) Clone() RuntimeCompiledValidationAttempt {
	return c.Normalized()
}

func (c RuntimeCompiledValidationAttempt) Validate() error {
	c = c.Normalized()
	if c.Rule != RuntimeDeterministicValidationRuleSingleSealedRecipe {
		return fmt.Errorf("compiled validation uses unsupported rule %q", c.Rule)
	}
	if c.ManifestHash == "" || c.CandidateHash == "" || c.BindingID == "" || c.ValidationRecipeID == "" {
		return fmt.Errorf("compiled validation requires manifest, candidate, binding and validation recipe identity")
	}
	if c.CandidateManifest == nil {
		return fmt.Errorf("compiled validation requires sealed pre-seal candidate manifest")
	}
	if c.CandidateManifest.Revision != RuntimeCandidateContractManifestRevision ||
		c.CandidateManifest.Hash != c.ManifestHash ||
		StableRuntimeCandidateContractManifestHash(*c.CandidateManifest) != c.ManifestHash {
		return fmt.Errorf("compiled validation manifest hash does not match sealed candidate manifest")
	}
	return nil
}

// CompileRuntimeDeterministicValidationCandidate deterministically constructs a
// validation/managed_session candidate when the sealed authority fixes an exact
// unambiguous binding, single validation recipe, single variant (or none), no
// required extra parameters, exact targets, and zero parameter conformance
// constraints. Any ambiguity returns false so the ordinary LLM candidate lane handles it.
func CompileRuntimeDeterministicValidationCandidate(
	facts RuntimeFacts,
	decision RuntimeDecision,
	manifest RuntimeCandidateContractManifest,
) (RuntimeCandidate, *RuntimeCompiledValidationAttempt, bool) {
	manifest = manifest.Normalized()
	if decision.State != ConvergenceStateNeedValidation || manifest.State != ConvergenceStateNeedValidation {
		return RuntimeCandidate{}, nil, false
	}
	if manifest.ImplementationWorkingBinding != nil || len(manifest.RequiredOperationSequence) != 0 {
		return RuntimeCandidate{}, nil, false
	}
	if len(manifest.Operations) != 1 {
		return RuntimeCandidate{}, nil, false
	}
	auth := manifest.Operations[0].Normalized()
	if auth.Kind != RuntimeBlockKindManagedValidationSession ||
		len(auth.Variants) != 0 ||
		len(auth.AllowedVariantIDs) != 0 ||
		len(auth.RequireOneOfParameters) != 0 ||
		len(auth.RequiredOperationReferences) != 0 ||
		auth.InputRevision != nil ||
		auth.InputPreparation != nil ||
		auth.InputRepair != nil {
		return RuntimeCandidate{}, nil, false
	}
	if containsString(auth.ForbiddenParameters, "recipeId") {
		return RuntimeCandidate{}, nil, false
	}
	hasRecipeParam := len(auth.Parameters) == 0
	for _, param := range auth.Parameters {
		if param.Name == "recipeId" {
			if param.Type != "" && param.Type != RuntimeOperationParameterTypeString {
				return RuntimeCandidate{}, nil, false
			}
			hasRecipeParam = true
			continue
		}
		if param.Required {
			return RuntimeCandidate{}, nil, false
		}
	}
	if !hasRecipeParam {
		return RuntimeCandidate{}, nil, false
	}
	focus := decision.Focus.Normalized()
	if len(focus.CoverageEvidenceBindings) != 1 || len(manifest.Bindings) != 1 || manifest.Bindings[0].ID != focus.CoverageEvidenceBindings[0].ID {
		return RuntimeCandidate{}, nil, false
	}
	binding := focus.CoverageEvidenceBindings[0]
	var validationProof *CoverageEvidenceProof
	validationProofCount := 0
	for i := range binding.Proofs {
		if binding.Proofs[i].EvidenceKind == EvidenceKindValidation {
			validationProof = &binding.Proofs[i]
			validationProofCount++
		}
	}
	if validationProofCount != 1 || len(validationProof.AllowedOperationKinds) != 1 ||
		validationProof.AllowedOperationKinds[0] != RuntimeBlockKindManagedValidationSession ||
		len(validationProof.AllowedOperationVariants) != 0 {
		return RuntimeCandidate{}, nil, false
	}
	recipeID := strings.TrimSpace(validationProof.ValidationRecipeID)
	if recipeID == "" {
		return RuntimeCandidate{}, nil, false
	}
	if _, found := RuntimeValidationRecipeForID(auth.ValidationRecipes, recipeID); !found {
		return RuntimeCandidate{}, nil, false
	}
	if len(auth.BindingAuthorizations) != 1 || !containsString(auth.BindingAuthorizations[0].AllowedBindingRefs, binding.ID) {
		return RuntimeCandidate{}, nil, false
	}

	targetRefs := normalizeStrings(decision.RequiredOutput.TargetRefs)
	if len(targetRefs) == 0 {
		targetRefs = normalizeStrings(binding.TargetRefs)
	}
	if len(targetRefs) == 0 && validationProof.ValidationProofRequirementHash != "" {
		targetRefs = compileRuntimeDeterministicValidationInputReviewTargets(
			facts.Resources.OperationAdmissibilities,
			auth.OwnerModuleID,
			recipeID,
			validationProof.ValidationProofRequirementHash,
			auth.Target,
			auth.RequireTargetRefs,
		)
	}
	if len(targetRefs) == 0 {
		if allowed := auth.Target.AllowedTargetRefs(); len(allowed) == 1 {
			targetRefs = allowed
		}
	}
	if len(targetRefs) == 0 {
		return RuntimeCandidate{}, nil, false
	}
	switch auth.TargetCardinality {
	case "", RuntimeOperationTargetCardinalityMany:
	case RuntimeOperationTargetCardinalityOne:
		if len(targetRefs) != 1 {
			return RuntimeCandidate{}, nil, false
		}
	case RuntimeOperationTargetCardinalityZero:
		return RuntimeCandidate{}, nil, false
	default:
		return RuntimeCandidate{}, nil, false
	}
	if ValidateRuntimeOperationTargetsAgainstAuthorization(auth.Target, targetRefs, auth.RequireTargetRefs) != nil {
		return RuntimeCandidate{}, nil, false
	}
	if len(manifest.TargetRefs) > 0 {
		for _, target := range targetRefs {
			if !containsString(manifest.TargetRefs, target) {
				return RuntimeCandidate{}, nil, false
			}
		}
	}

	recipeValue := recipeID
	op := RuntimeOperation{
		Kind:        RuntimeBlockKindManagedValidationSession,
		BindingRefs: []string{binding.ID},
		TargetRefs:  targetRefs,
		Parameters:  []OperationParameter{{Name: "recipeId", String: &recipeValue}},
	}.Normalized()
	candidate, deriveErr := DeriveRuntimeCandidateOperationAuthority(manifest, RuntimeCandidate{
		Validation: &ValidationCandidate{
			Operations: []ValidationOperation{{Operation: op}},
		},
	})
	if deriveErr != nil || candidate.Validation == nil || len(candidate.Validation.Operations) != 1 {
		return RuntimeCandidate{}, nil, false
	}
	op = candidate.Validation.Operations[0].Operation
	if violation, err := RuntimeOperationValueRuleViolationForOperation(op, auth); err != nil || violation != nil {
		return RuntimeCandidate{}, nil, false
	}
	_, constraints, constraintErr := RuntimeOperationCandidateConformanceConstraintsForOperation(op, auth)
	if constraintErr != nil || len(constraints) != 0 {
		return RuntimeCandidate{}, nil, false
	}
	if validateRuntimeCandidateAgainstNormalizedManifest(manifest, candidate) != nil {
		return RuntimeCandidate{}, nil, false
	}
	if candidate.ValidateWithActivation(decision, RuntimeActivationForFacts(facts)) != nil {
		return RuntimeCandidate{}, nil, false
	}
	manifestCopy := manifest.Clone()
	compiled := &RuntimeCompiledValidationAttempt{
		Rule:               RuntimeDeterministicValidationRuleSingleSealedRecipe,
		ManifestHash:       manifest.Hash,
		CandidateHash:      StableRuntimeCandidateHash(candidate),
		BindingID:          binding.ID,
		ValidationRecipeID: recipeID,
		CandidateManifest:  &manifestCopy,
	}
	return candidate, compiled, true
}

func compileRuntimeDeterministicValidationInputReviewTargets(
	catalogs []RuntimeOperationAdmissibility,
	ownerModuleID string,
	recipeID string,
	requirementHash string,
	targetAuth RuntimeOperationTargetAuthorization,
	requireTargetRefs bool,
) []string {
	ownerModuleID = strings.TrimSpace(ownerModuleID)
	recipeID = strings.TrimSpace(recipeID)
	requirementHash = strings.TrimSpace(requirementHash)
	if ownerModuleID == "" || recipeID == "" || requirementHash == "" {
		return nil
	}
	var resolved []string
	for _, rawCatalog := range catalogs {
		catalog := rawCatalog.Normalized()
		if catalog.OwnerModuleID != ownerModuleID {
			continue
		}
		for _, surface := range catalog.ValidationSurfaces {
			if surface.OperationKind != RuntimeBlockKindManagedValidationSession {
				continue
			}
			for _, prb := range surface.ProofRequirementBindings {
				if prb.ValidationRecipeID != recipeID || prb.RequirementHash != requirementHash || prb.InputReview == nil {
					continue
				}
				refs := make([]string, 0, len(prb.InputReview.Files))
				for _, file := range prb.InputReview.Files {
					if ref := strings.TrimSpace(file.TargetRef); ref != "" {
						refs = append(refs, ref)
					}
				}
				refs = normalizeStrings(refs)
				if len(refs) == 0 || ValidateRuntimeOperationTargetsAgainstAuthorization(targetAuth, refs, requireTargetRefs) != nil {
					return nil
				}
				if len(resolved) != 0 && !sameRuntimeStringSet(resolved, refs) {
					return nil
				}
				resolved = refs
			}
		}
	}
	return resolved
}

// ValidateRuntimeCompiledValidationAttempt verifies that an accepted or pending
// compiled-validation attempt matches its raw-canonical manifest, deterministic
// recipe/binding identity, and sealed dispatch candidate.
func ValidateRuntimeCompiledValidationAttempt(attempt RuntimeCandidateAttemptRecord, dispatch RuntimeDispatchRecord) error {
	attempt = attempt.Normalized()
	if attempt.CompiledValidation == nil {
		return fmt.Errorf("compiled validation attempt is missing metadata")
	}
	if attempt.Attempt != 0 || attempt.LogicalRequestID != "" || attempt.Transaction.State != ConvergenceStateNeedValidation {
		return fmt.Errorf("compiled validation attempt requires attempt 0, empty request id, and need_validation state")
	}
	compiled := attempt.CompiledValidation.Normalized()
	if err := compiled.Validate(); err != nil {
		return err
	}
	if compiled.ManifestHash != attempt.ManifestHash || attempt.ManifestHash != dispatch.CandidateManifestHash {
		return fmt.Errorf("compiled validation manifest hash mismatch")
	}
	validated, err := validateRuntimeCandidateManifestRawCanonical(*compiled.CandidateManifest)
	if err != nil {
		return fmt.Errorf("compiled validation manifest is not raw-canonical: %w", err)
	}
	if validated.manifest.State != ConvergenceStateNeedValidation {
		return fmt.Errorf("compiled validation manifest state %q is not need_validation", validated.manifest.State)
	}
	if err := validateRuntimeCandidateAgainstValidatedManifest(validated, dispatch.Candidate); err != nil {
		return fmt.Errorf("compiled validation candidate/manifest mismatch: %w", err)
	}
	if dispatch.Candidate.Validation == nil || len(dispatch.Candidate.Validation.Operations) != 1 {
		return fmt.Errorf("compiled validation requires exactly one validation operation")
	}
	if compiled.CandidateHash != StableRuntimeCandidateHash(dispatch.Candidate) {
		return fmt.Errorf("compiled validation candidate hash mismatch")
	}
	op := dispatch.Candidate.Validation.Operations[0].Operation
	if op.Kind != RuntimeBlockKindManagedValidationSession || len(op.BindingRefs) != 1 || op.BindingRefs[0] != compiled.BindingID {
		return fmt.Errorf("compiled validation operation kind or binding differs from sealed source")
	}
	if len(op.Parameters) != 1 || op.Parameters[0].Name != "recipeId" || op.Parameters[0].String == nil || *op.Parameters[0].String != compiled.ValidationRecipeID {
		return fmt.Errorf("compiled validation recipe parameter differs from sealed source")
	}
	return nil
}

func countRuntimeOrdinaryRepairValidationManifests(
	sessions []RuntimeCandidateRequestSession,
	attempts []RuntimeCandidateAttemptRecord,
	dispatch RuntimeDispatchRecord,
	closureID string,
	binding CoverageEvidenceBinding,
) int {
	manifests := 0
	for _, session := range sessions {
		manifest := session.CandidateManifest
		if manifest != nil &&
			session.Transaction == dispatch.Transaction &&
			manifest.Hash == dispatch.CandidateManifestHash &&
			manifest.RepairClosureID == closureID &&
			manifest.RepairPurpose == "" &&
			RuntimeCoverageEvidenceBindingProjectionsEqual(manifest.Bindings, []CoverageEvidenceBinding{binding}) {
			manifests++
		}
	}
	for _, attempt := range attempts {
		if attempt.CompiledValidation == nil || attempt.CompiledValidation.CandidateManifest == nil {
			continue
		}
		manifest := attempt.CompiledValidation.CandidateManifest
		if attempt.DispatchID == dispatch.ID &&
			attempt.Transaction == dispatch.Transaction &&
			manifest.Hash == dispatch.CandidateManifestHash &&
			manifest.RepairClosureID == closureID &&
			manifest.RepairPurpose == "" &&
			RuntimeCoverageEvidenceBindingProjectionsEqual(manifest.Bindings, []CoverageEvidenceBinding{binding}) {
			manifests++
		}
	}
	return manifests
}
