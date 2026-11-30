package workorchruntimecontract

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/muidea/workorch/internal/pkg/common"
)

func runtimeValidationProofRequirementForTest(
	t testing.TB,
	definitionRevision string,
	item RuntimeCoverageItem,
	declarationRef string,
	recipeID string,
	declaredCheckRefs []string,
) RuntimeValidationProofRequirement {
	t.Helper()
	if item.ID == "" {
		item = RuntimeCoverageItem{
			ID: "cwi-validation-test", SliceID: "slice-validation-test",
			SourceScope: "dodItem", SourceID: "dod-validation-test", TargetText: "validation test requirement",
		}
	}
	if item.SourceScope == "" {
		item.SourceScope = "dodItem"
	}
	if item.SourceID == "" {
		item.SourceID = string(item.ID)
	}
	if item.TargetText == "" {
		item.TargetText = "prove " + string(item.ID)
	}
	if declarationRef == "" {
		declarationRef = CanonicalRuntimeDefinitionEvidenceDeclarationRef(item.SourceScope, item.SourceID)
	}
	requirements, err := CompileRuntimeValidationProofRequirements(
		definitionRevision,
		[]RuntimeCoverageItem{item},
		[]RuntimeDefinitionFocus{{
			ID: "definition-focus-" + string(item.ID), SliceID: item.SliceID,
			AssessmentScope: item.SourceScope, AssessmentID: item.SourceID, AssessmentText: item.TargetText,
			CoverageWorkItemIDs:    []common.CoverageWorkItemID{item.ID},
			RequiredEvidenceKinds:  []string{EvidenceKindValidation},
			AcceptedStepKinds:      []string{RuntimeBlockKindManagedValidationSession},
			RequireClaimEvidence:   true,
			EvidenceDeclarationRef: declarationRef, ValidationRecipeID: recipeID,
			RequiredCheckRefs: append([]string(nil), declaredCheckRefs...),
		}},
	)
	if err != nil || len(requirements) != 1 {
		t.Fatalf("compile validation proof requirement: requirements=%+v err=%v", requirements, err)
	}
	return requirements[0]
}

func runtimeValidationCheckAttestationsForTest(requiredCheckRefs []string) []RuntimeValidationCheckAttestationBinding {
	ret := make([]RuntimeValidationCheckAttestationBinding, 0, len(requiredCheckRefs))
	for index, checkRef := range normalizeRuntimeValidationProofCheckRefs(requiredCheckRefs) {
		ret = append(ret, RuntimeValidationCheckAttestationBinding{
			RequiredCheckRef:       checkRef,
			ObservationProtocolRef: "test/owner-native-validation/v1",
			NativeCheckRef:         fmt.Sprintf("native-check-%d", index+1),
		})
	}
	return NormalizeRuntimeValidationCheckAttestationBindings(ret)
}

func bindRuntimeValidationSurfaceForTest(surface RuntimeValidationSurface, requirement RuntimeValidationProofRequirement) RuntimeValidationSurface {
	binding, _ := RuntimeValidationProofRequirementBindingForRecipe(requirement, surface.ID, runtimeValidationCheckAttestationsForTest(requirement.RequiredCheckRefs)...)
	surface.CheckRefs = append([]string(nil), requirement.RequiredCheckRefs...)
	surface.ProofApplicability = RuntimeValidationProofDirect
	surface.ProofRequirementBindings = []RuntimeValidationProofRequirementBinding{
		binding,
	}
	return surface
}

func prepareRuntimeValidationSurfaceForTest(t testing.TB, surface RuntimeValidationSurface, constraint RuntimeProspectiveTargetSatisfactionConstraint) RuntimeValidationSurface {
	t.Helper()
	if len(surface.ProofRequirementBindings) != 1 {
		t.Fatalf("proof preparation fixture requires one exact source binding: %+v", surface)
	}
	binding := surface.ProofRequirementBindings[0].Clone()
	surface.ProofRequirementBindings = nil
	surface.CheckRefs = nil
	surface.ProofRequirementPreparations = []RuntimeValidationProofPreparation{{
		RequirementHash: binding.RequirementHash, DefinitionRevision: binding.DefinitionRevision,
		CoverageWorkItemID: binding.CoverageWorkItemID, DeclarationRef: binding.DeclarationRef,
		ValidationRecipeID:                      binding.ValidationRecipeID,
		CheckAttestations:                       CloneRuntimeValidationCheckAttestationBindings(binding.CheckAttestations),
		ProspectiveTargetSatisfactionConstraint: constraint,
	}}
	if err := surface.Validate(); err != nil {
		t.Fatalf("proof preparation fixture: %v", err)
	}
	return surface
}

func runtimeSemanticValidationRequirementForTest(t *testing.T, manifest RuntimeSemanticPlanManifest, coverageID common.CoverageWorkItemID) RuntimeValidationProofRequirement {
	t.Helper()
	for _, obligation := range manifest.Normalized().ProofObligations {
		if obligation.CoverageWorkItemID == coverageID && obligation.ValidationProofRequirement != nil {
			return obligation.ValidationProofRequirement.Clone()
		}
	}
	t.Fatalf("semantic manifest has no validation proof requirement for %q", coverageID)
	return RuntimeValidationProofRequirement{}
}

func TestCompileRuntimeValidationProofRequirementsKeepsDistinctExactCWIs(t *testing.T) {
	items := []RuntimeCoverageItem{
		{ID: "cwi-1", SliceID: "slice-1", SourceScope: "dodItem", SourceID: "dod-1", TargetText: "first behavior"},
		{ID: "cwi-2", SliceID: "slice-1", SourceScope: "dodItem", SourceID: "dod-2", TargetText: "second behavior"},
	}
	focuses := []RuntimeDefinitionFocus{
		{ID: "focus-1", AssessmentScope: "dodItem", AssessmentID: "dod-1", AssessmentText: "first behavior", CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-1"}, RequiredEvidenceKinds: []string{EvidenceKindValidation}, AcceptedStepKinds: []string{RuntimeBlockKindManagedValidationSession}, EvidenceDeclarationRef: "definition/dodItem/dod-1", ValidationRecipeID: "recipe/shared", RequiredCheckRefs: []string{"profile/check"}},
		{ID: "focus-2", AssessmentScope: "dodItem", AssessmentID: "dod-2", AssessmentText: "second behavior", CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-2"}, RequiredEvidenceKinds: []string{EvidenceKindValidation}, AcceptedStepKinds: []string{RuntimeBlockKindManagedValidationSession}, EvidenceDeclarationRef: "definition/dodItem/dod-2", ValidationRecipeID: "recipe/shared", RequiredCheckRefs: []string{"profile/check"}},
	}
	requirements, err := CompileRuntimeValidationProofRequirements("definition-1", items, focuses)
	if err != nil {
		t.Fatal(err)
	}
	if len(requirements) != 2 || requirements[0].DeclarationRef == requirements[1].DeclarationRef ||
		requirements[0].Hash == requirements[1].Hash ||
		StableRuntimeCWIValidationCheckRef("definition-1", items[0]) == StableRuntimeCWIValidationCheckRef("definition-1", items[1]) {
		t.Fatalf("per-CWI requirements were not distinct: %+v", requirements)
	}
	for _, requirement := range requirements {
		if strings.Contains(requirement.DeclarationRef, "*") || len(requirement.RequiredCheckRefs) != 2 {
			t.Fatalf("requirement retained wildcard or lost CWI check: %+v", requirement)
		}
	}

	firstSurface := bindRuntimeValidationSurfaceForTest(RuntimeValidationSurface{
		ID: "recipe/shared", OwnerModuleID: RuntimeModuleShell, OperationKind: RuntimeBlockKindManagedValidationSession,
		Readiness: RuntimeValidationSurfaceReady, InputSchemaHash: "schema/shared", InputBindingRef: "input/shared",
		EffectScope: RuntimeEffectEphemeralSession, IdempotencyClass: RuntimeOperationIdempotencyAtMostOnce,
	}, requirements[0])
	if _, _, found := RuntimeValidationSurfaceForProofRequirement([]RuntimeValidationSurface{firstSurface}, requirements[1]); found {
		t.Fatal("one CWI applicability binding satisfied a different CWI")
	}
	notReady := firstSurface.Clone()
	notReady.Readiness = RuntimeValidationSurfacePrerequisiteRequired
	notReady.ReadinessReason = "owner input missing"
	notReady.InputBindingRef = ""
	notReady.PrerequisiteRef = "owner/input"
	if err := notReady.Validate(); err == nil || !strings.Contains(err.Error(), "ready proof bindings while not ready") {
		t.Fatalf("non-ready surface retained a ready proof binding: %v", err)
	}
}

func TestRecipeNeutralCWIRequirementBindsEveryCompatibleReadyOwnerRecipe(t *testing.T) {
	item := RuntimeCoverageItem{
		ID: "cwi-neutral", SliceID: "slice-neutral", SourceScope: "dodItem", SourceID: "dod-neutral", TargetText: "neutral behavior",
	}
	requirement := runtimeValidationProofRequirementForTest(
		t, "definition-neutral", item, "definition/dodItem/dod-neutral", "", nil,
	)
	if requirement.ValidationRecipeID != "" || len(requirement.RequiredCheckRefs) != 1 ||
		requirement.RequiredCheckRefs[0] != StableRuntimeCWIValidationCheckRef("definition-neutral", item) {
		t.Fatalf("recipe-neutral requirement = %+v", requirement)
	}
	var surfaces []RuntimeValidationSurface
	for _, recipeID := range []string{"recipe/go", "recipe/python"} {
		binding, err := RuntimeValidationProofRequirementBindingForRecipe(requirement, recipeID, runtimeValidationCheckAttestationsForTest(requirement.RequiredCheckRefs)...)
		if err != nil {
			t.Fatalf("bind neutral requirement to %q: %v", recipeID, err)
		}
		surfaces = append(surfaces, RuntimeValidationSurface{
			ID: recipeID, OwnerModuleID: RuntimeModuleShell, OperationKind: RuntimeBlockKindManagedValidationSession,
			Readiness: RuntimeValidationSurfaceReady, InputSchemaHash: "schema/" + recipeID, InputBindingRef: "input/" + recipeID,
			CheckRefs: append([]string(nil), requirement.RequiredCheckRefs...), ProofApplicability: RuntimeValidationProofDirect,
			ProofRequirementBindings: []RuntimeValidationProofRequirementBinding{binding},
			EffectScope:              RuntimeEffectEphemeralSession, IdempotencyClass: RuntimeOperationIdempotencyAtMostOnce,
		})
	}
	if got := RuntimeSelectableValidationRecipeRefsForProofRequirement(surfaces, requirement); !sameStrings(got, []string{"recipe/go", "recipe/python"}) {
		t.Fatalf("recipe-neutral selectable surfaces = %v", got)
	}

	constrained := requirement.Clone()
	constrained.ValidationRecipeID = "recipe/go"
	constrained.Hash = StableRuntimeValidationProofRequirementHash(constrained)
	if _, err := RuntimeValidationProofRequirementBindingForRecipe(constrained, "recipe/python"); err == nil {
		t.Fatal("profile-constrained requirement widened to a different owner recipe")
	}
}

func TestRuntimeValidationProofAuthorityRejectsDuplicateNormalizationLaundering(t *testing.T) {
	item := RuntimeCoverageItem{ID: "cwi-duplicate", SourceScope: "dodItem", SourceID: "dod-duplicate", TargetText: "duplicate checks"}
	requirement := runtimeValidationProofRequirementForTest(t, "definition-duplicate", item, "definition/dodItem/dod-duplicate", "recipe/duplicate", nil)
	duplicateCheck := requirement.Clone()
	duplicateCheck.RequiredCheckRefs = append(duplicateCheck.RequiredCheckRefs, duplicateCheck.RequiredCheckRefs[0])
	duplicateCheck.Hash = StableRuntimeValidationProofRequirementHash(duplicateCheck)
	if err := duplicateCheck.Validate(); err == nil {
		t.Fatal("duplicate requirement check was normalized away")
	}
	if err := ValidateRuntimeValidationProofRequirements([]RuntimeValidationProofRequirement{requirement, requirement}); err == nil {
		t.Fatal("duplicate requirements were normalized away")
	}
	binding := RuntimeValidationProofRequirementBindingFor(requirement)
	if err := ValidateRuntimeValidationProofRequirementBindings([]RuntimeValidationProofRequirementBinding{binding, binding}); err == nil {
		t.Fatal("duplicate applicability bindings were normalized away")
	}
}

func TestRuntimeValidationSurfaceRejectsNativeCheckReuseAcrossReadyAndPreparationRecords(t *testing.T) {
	const recipeID = "recipe/native-collision"
	first := runtimeValidationProofRequirementForTest(t, "definition-native-collision", RuntimeCoverageItem{
		ID: "cwi-native-ready", SourceScope: "dodItem", SourceID: "dod-native-ready", TargetText: "ready behavior",
	}, "", recipeID, nil)
	second := runtimeValidationProofRequirementForTest(t, "definition-native-collision", RuntimeCoverageItem{
		ID: "cwi-native-missing", SourceScope: "dodItem", SourceID: "dod-native-missing", TargetText: "missing behavior",
	}, "", recipeID, nil)
	sharedAttestation := func(requirement RuntimeValidationProofRequirement) []RuntimeValidationCheckAttestationBinding {
		return []RuntimeValidationCheckAttestationBinding{{
			RequiredCheckRef: requirement.RequiredCheckRefs[0], ObservationProtocolRef: "test/native-collision/v1", NativeCheckRef: "NativeCheckShared",
		}}
	}
	ready, err := RuntimeValidationProofRequirementBindingForRecipe(first, recipeID, sharedAttestation(first)...)
	if err != nil {
		t.Fatal(err)
	}
	preparationFor := func(requirement RuntimeValidationProofRequirement, targetRef string) RuntimeValidationProofPreparation {
		return RuntimeValidationProofPreparation{
			RequirementHash: requirement.Hash, DefinitionRevision: requirement.DefinitionRevision,
			CoverageWorkItemID: requirement.CoverageWorkItemID, DeclarationRef: requirement.DeclarationRef,
			ValidationRecipeID: recipeID, TargetRef: targetRef, CheckAttestations: sharedAttestation(requirement),
			ProspectiveTargetSatisfactionConstraint: RuntimeProspectiveTargetSatisfactionConstraint{
				SchemaVersion: RuntimeProspectiveTargetSatisfactionConstraintSchemaCurrent,
				OwnerModuleID: RuntimeModuleShell, ProspectiveSatisfactionContractRef: "test/native-preparation/v1",
				ValidationSurfaceID: recipeID, ValidationRecipeID: recipeID, InputSchemaHash: "schema/native-collision",
				CatalogObservedRevision: "shell-native-collision-v1",
				AllOf: []RuntimeProspectiveTargetClause{{ID: "native-target/" + targetRef, AllOf: []RuntimeProspectiveTargetPredicate{{
					Kind: RuntimeProspectiveTargetPredicatePathExact, Value: targetRef,
				}}}},
			},
		}
	}
	base := RuntimeValidationSurface{
		ID: recipeID, OwnerModuleID: RuntimeModuleShell, OperationKind: RuntimeBlockKindManagedValidationSession,
		Readiness: RuntimeValidationSurfaceReady, InputSchemaHash: "schema/native-collision", InputBindingRef: "input/native-collision",
		ProofApplicability: RuntimeValidationProofDirect, EffectScope: RuntimeEffectEphemeralSession,
		IdempotencyClass: RuntimeOperationIdempotencyAtMostOnce,
	}
	readyAndPreparation := base
	readyAndPreparation.CheckRefs = append([]string(nil), first.RequiredCheckRefs...)
	readyAndPreparation.ProofRequirementBindings = []RuntimeValidationProofRequirementBinding{ready}
	readyAndPreparation.ProofRequirementPreparations = []RuntimeValidationProofPreparation{preparationFor(second, "checks/missing_test.go")}
	if err := readyAndPreparation.Validate(); err == nil || !strings.Contains(err.Error(), "shared by coverage") {
		t.Fatalf("binding/preparation native collision error = %v", err)
	}

	third := runtimeValidationProofRequirementForTest(t, "definition-native-collision", RuntimeCoverageItem{
		ID: "cwi-native-third", SourceScope: "dodItem", SourceID: "dod-native-third", TargetText: "third behavior",
	}, "", recipeID, nil)
	preparationCollision := base
	preparationCollision.ProofRequirementPreparations = []RuntimeValidationProofPreparation{
		preparationFor(second, "checks/missing_test.go"), preparationFor(third, "checks/third_test.go"),
	}
	if err := preparationCollision.Validate(); err == nil || !strings.Contains(err.Error(), "shared by coverage") {
		t.Fatalf("preparation/preparation native collision error = %v", err)
	}
	catalog := RuntimeOperationAdmissibility{
		PrerequisiteID: "catalog/native-collision", OwnerModuleID: RuntimeModuleShell,
		OperationKinds: []string{RuntimeBlockKindManagedValidationSession}, ValidationSurfaces: []RuntimeValidationSurface{preparationCollision},
		ObservedRevision: "shell-native-collision-v1",
	}
	catalog.SnapshotID = StableRuntimeOperationAdmissibilitySnapshotID(catalog)
	payload, err := json.Marshal(catalog)
	if err != nil {
		t.Fatal(err)
	}
	var reloaded RuntimeOperationAdmissibility
	if err := json.Unmarshal(payload, &reloaded); err != nil {
		t.Fatal(err)
	}
	if err := reloaded.Validate(); err == nil || !strings.Contains(err.Error(), "shared by coverage") {
		t.Fatalf("opaque catalog reload laundered native collision: %v", err)
	}
}

func TestStableRuntimeCWICheckRefIsDeterministicAndSourceSpecific(t *testing.T) {
	item := RuntimeCoverageItem{ID: "cwi-stable", SourceScope: "dodItem", SourceID: "dod-stable", TargetText: "observable behavior"}
	baseline := StableRuntimeCWIValidationCheckRef("definition-stable", item)
	if baseline == "" || !strings.HasPrefix(baseline, "workorch-cwi-check-") || baseline != StableRuntimeCWIValidationCheckRef(" definition-stable ", item) {
		t.Fatalf("stable CWI check identity = %q", baseline)
	}
	changes := []RuntimeCoverageItem{
		{ID: "cwi-other", SourceScope: item.SourceScope, SourceID: item.SourceID, TargetText: item.TargetText},
		{ID: item.ID, SourceScope: "goal", SourceID: item.SourceID, TargetText: item.TargetText},
		{ID: item.ID, SourceScope: item.SourceScope, SourceID: "dod-other", TargetText: item.TargetText},
		{ID: item.ID, SourceScope: item.SourceScope, SourceID: item.SourceID, TargetText: "different behavior"},
	}
	for _, changed := range changes {
		if StableRuntimeCWIValidationCheckRef("definition-stable", changed) == baseline {
			t.Fatalf("CWI check identity ignored source change: baseline=%+v changed=%+v", item, changed)
		}
	}
	if StableRuntimeCWIValidationCheckRef("definition-other", item) == baseline {
		t.Fatal("CWI check identity ignored definition revision")
	}
}

func TestCompileRuntimeValidationProofRequirementsRejectsRawAndSourceDrift(t *testing.T) {
	item := RuntimeCoverageItem{ID: "cwi-source", SliceID: "slice-source", SourceScope: "dodItem", SourceID: "dod-source", TargetText: "source behavior"}
	focus := RuntimeDefinitionFocus{
		ID: "focus-source", SliceID: item.SliceID,
		AssessmentScope: item.SourceScope, AssessmentID: item.SourceID, AssessmentText: item.TargetText,
		CoverageWorkItemIDs: []common.CoverageWorkItemID{item.ID}, RequiredEvidenceKinds: []string{EvidenceKindValidation},
		AcceptedStepKinds:      []string{RuntimeBlockKindManagedValidationSession},
		EvidenceDeclarationRef: "definition/dodItem/dod-source", ValidationRecipeID: "recipe/source", RequiredCheckRefs: []string{"profile/source-check"},
	}
	if requirements, err := CompileRuntimeValidationProofRequirements("definition-source", []RuntimeCoverageItem{item}, []RuntimeDefinitionFocus{focus}); err != nil || len(requirements) != 1 {
		t.Fatalf("valid exact source did not compile: requirements=%+v err=%v", requirements, err)
	}
	wildcard := focus
	wildcard.EvidenceDeclarationRef = "profile/dodItem/*"
	if _, err := CompileRuntimeValidationProofRequirements("definition-source", []RuntimeCoverageItem{item}, []RuntimeDefinitionFocus{wildcard}); err == nil || !strings.Contains(err.Error(), "canonical Definition declaration") {
		t.Fatalf("wildcard semantic authority error = %v", err)
	}

	duplicateCheck := focus
	duplicateCheck.RequiredCheckRefs = append(duplicateCheck.RequiredCheckRefs, duplicateCheck.RequiredCheckRefs[0])
	if _, err := CompileRuntimeValidationProofRequirements("definition-source", []RuntimeCoverageItem{item}, []RuntimeDefinitionFocus{duplicateCheck}); err == nil {
		t.Fatal("raw duplicate Profile checks were normalized away")
	}
	duplicateCoverage := focus
	duplicateCoverage.CoverageWorkItemIDs = append(duplicateCoverage.CoverageWorkItemIDs, item.ID)
	if _, err := CompileRuntimeValidationProofRequirements("definition-source", []RuntimeCoverageItem{item}, []RuntimeDefinitionFocus{duplicateCoverage}); err == nil {
		t.Fatal("raw duplicate focus coverage identity was normalized away")
	}
	for name, mutate := range map[string]func(*RuntimeDefinitionFocus){
		"scope": func(value *RuntimeDefinitionFocus) { value.AssessmentScope = "goal" },
		"id":    func(value *RuntimeDefinitionFocus) { value.AssessmentID = "dod-other" },
		"text":  func(value *RuntimeDefinitionFocus) { value.AssessmentText = "different behavior" },
	} {
		t.Run(name, func(t *testing.T) {
			drifted := focus
			mutate(&drifted)
			if _, err := CompileRuntimeValidationProofRequirements("definition-source", []RuntimeCoverageItem{item}, []RuntimeDefinitionFocus{drifted}); err == nil || !strings.Contains(err.Error(), "source does not exactly match") {
				t.Fatalf("source drift error = %v", err)
			}
		})
	}
	if _, err := CompileRuntimeValidationProofRequirements("definition-source", []RuntimeCoverageItem{item, item}, []RuntimeDefinitionFocus{focus}); err == nil || !strings.Contains(err.Error(), "duplicated") {
		t.Fatalf("duplicate coverage item error = %v", err)
	}
}

func TestShellAdmissibilityAcquisitionRejectsDuplicateProofAuthorityBeforeNormalization(t *testing.T) {
	item := RuntimeCoverageItem{ID: "cwi-acquisition", SourceScope: "dodItem", SourceID: "dod-acquisition", TargetText: "acquisition behavior"}
	requirement := runtimeValidationProofRequirementForTest(t, "definition-acquisition", item, "definition/dodItem/dod-acquisition", "recipe/acquisition", nil)
	recipe := RuntimeValidationRecipe{ID: requirement.ValidationRecipeID, Command: "go", Args: []string{"test", "-v", "./..."}}
	surface := bindRuntimeValidationSurfaceForTest(RuntimeValidationSurface{
		ID: recipe.ID, OwnerModuleID: RuntimeModuleShell, OperationKind: RuntimeBlockKindManagedValidationSession,
		Readiness: RuntimeValidationSurfaceReady, InputSchemaHash: "schema/acquisition", InputBindingRef: "input/acquisition",
		EffectScope: RuntimeEffectEphemeralSession, IdempotencyClass: RuntimeOperationIdempotencyAtMostOnce,
	}, requirement)
	request := RuntimeOperationAdmissibilityRequest{
		WorkspaceID: "ws-acquisition", RunID: "run-acquisition", AuthoritySnapshotID: "authority-acquisition",
		PrerequisiteID: "admissibility-acquisition", OwnerModuleID: RuntimeModuleShell,
		RequiredKinds: []string{RuntimeBlockKindManagedValidationSession}, ValidationRecipes: []RuntimeValidationRecipe{recipe},
		ValidationProofRequirements: []RuntimeValidationProofRequirement{requirement}, MaxItems: 4,
	}
	catalog := RuntimeOperationAdmissibility{
		PrerequisiteID: request.PrerequisiteID, OwnerModuleID: RuntimeModuleShell,
		OperationKinds: []string{RuntimeBlockKindManagedValidationSession}, ValidationRecipeRefs: []string{recipe.ID},
		ValidationRecipes: []RuntimeValidationRecipe{recipe}, ValidationSurfaces: []RuntimeValidationSurface{surface},
		ValidationProofScope: &RuntimeValidationProofCatalogScope{CoverageWorkItemIDs: RuntimeValidationProofRequirementCoverageIDs(request.ValidationProofRequirements)},
		ObservedRevision:     "shell-policy-acquisition-v1",
	}
	catalog.SnapshotID = StableRuntimeOperationAdmissibilitySnapshotID(catalog)
	observation := RuntimePrerequisiteObservation{
		PrerequisiteID: catalog.PrerequisiteID, Kind: PrerequisiteKindOperationAdmissibility,
		OwnerModuleID: RuntimeModuleShell, ContentHash: catalog.SnapshotID,
		Dependencies: []RuntimeFreshnessDependency{{
			Domain: RuntimeResourceOwnerCatalog, OwnerModuleID: RuntimeModuleShell,
			SubjectRef: "shell_runtime_policy", Revision: catalog.ObservedRevision,
		}},
	}
	observation.ObservationID = StableRuntimePrerequisiteObservationID(observation)
	valid := RuntimeOperationAdmissibilityAcquisition{
		WorkspaceID: request.WorkspaceID, RunID: request.RunID, AuthoritySnapshotID: request.AuthoritySnapshotID,
		Admissibility: catalog, Observation: observation,
	}
	if err := valid.ValidateForRequest(request); err != nil {
		t.Fatalf("valid exact acquisition: %v", err)
	}

	duplicateRequest := request
	duplicateRequest.ValidationProofRequirements = append(duplicateRequest.ValidationProofRequirements, requirement)
	if err := valid.ValidateForRequest(duplicateRequest); err == nil {
		t.Fatal("duplicate requested proof requirement was normalized away")
	}
	duplicateSurface := valid
	duplicateSurface.Admissibility = valid.Admissibility.Normalized()
	duplicateSurface.Admissibility.ValidationSurfaces = append(duplicateSurface.Admissibility.ValidationSurfaces, surface)
	duplicateSurface.Admissibility.SnapshotID = StableRuntimeOperationAdmissibilitySnapshotID(duplicateSurface.Admissibility)
	duplicateSurface.Observation.ContentHash = duplicateSurface.Admissibility.SnapshotID
	duplicateSurface.Observation.ObservationID = StableRuntimePrerequisiteObservationID(duplicateSurface.Observation)
	if err := duplicateSurface.ValidateForRequest(request); err == nil || !strings.Contains(err.Error(), "duplicates validation surface") {
		t.Fatalf("duplicate surface acquisition error = %v", err)
	}
	duplicateBinding := valid
	duplicateBinding.Admissibility = valid.Admissibility.Normalized()
	duplicateBinding.Admissibility.ValidationSurfaces[0].ProofRequirementBindings = append(
		duplicateBinding.Admissibility.ValidationSurfaces[0].ProofRequirementBindings,
		duplicateBinding.Admissibility.ValidationSurfaces[0].ProofRequirementBindings[0].Clone(),
	)
	duplicateBinding.Admissibility.SnapshotID = StableRuntimeOperationAdmissibilitySnapshotID(duplicateBinding.Admissibility)
	duplicateBinding.Observation.ContentHash = duplicateBinding.Admissibility.SnapshotID
	duplicateBinding.Observation.ObservationID = StableRuntimePrerequisiteObservationID(duplicateBinding.Observation)
	if err := duplicateBinding.ValidateForRequest(request); err == nil || !strings.Contains(err.Error(), "duplicated") {
		t.Fatalf("duplicate binding acquisition error = %v", err)
	}
	if err := ValidateRuntimeOperationAdmissibilities([]RuntimeOperationAdmissibility{catalog, catalog}); err == nil || !strings.Contains(err.Error(), "duplicates prerequisite") {
		t.Fatalf("duplicate RuntimeFacts catalog error = %v", err)
	}
}

func TestCompileRuntimeValidationProofRequirementsSkipsSyntheticCWICheckWhenSourceObligationChecksPresent(t *testing.T) {
	sourceCheck := RuntimeSourceObligationCheck{
		InventoryHash:  "sha256:inv-1",
		ObligationID:   "obl-1",
		RequirementID:  "req-1",
		VerificationID: "ver-1",
		Criterion:      "source obligation check avoids synthetic duplicate",
		Declaration:    "verified via source obligation check",
	}
	sourceCheck.CheckRef = StableRuntimeSourceObligationCheckRef("def-v1", "cwi-with-source", sourceCheck)
	itemWithSource := RuntimeCoverageItem{
		ID:                     "cwi-with-source",
		SliceID:                "slice-1",
		SourceScope:            "dodItem",
		SourceID:               "dod-001",
		TargetText:             "source obligation check avoids synthetic duplicate",
		SourceObligationChecks: []RuntimeSourceObligationCheck{sourceCheck},
	}
	itemWithoutSource := RuntimeCoverageItem{
		ID:          "cwi-no-source",
		SliceID:     "slice-2",
		SourceScope: "dodItem",
		SourceID:    "dod-002",
		TargetText:  "fallback synthetic cwi check when source obligation checks empty",
	}
	focusFor := func(item RuntimeCoverageItem) RuntimeDefinitionFocus {
		return RuntimeDefinitionFocus{
			ID: "focus-" + string(item.ID), SliceID: item.SliceID,
			AssessmentScope: item.SourceScope, AssessmentID: item.SourceID, AssessmentText: item.TargetText,
			CoverageWorkItemIDs:    []common.CoverageWorkItemID{item.ID},
			RequiredEvidenceKinds:  []string{EvidenceKindValidation},
			AcceptedStepKinds:      []string{RuntimeBlockKindManagedValidationSession},
			RequireClaimEvidence:   true,
			EvidenceDeclarationRef: CanonicalRuntimeDefinitionEvidenceDeclarationRef(item.SourceScope, item.SourceID),
			ValidationRecipeID:     "recipe/project-test",
		}
	}
	reqs, err := CompileRuntimeValidationProofRequirements(
		"def-v1",
		[]RuntimeCoverageItem{itemWithSource, itemWithoutSource},
		[]RuntimeDefinitionFocus{focusFor(itemWithSource), focusFor(itemWithoutSource)},
	)
	if err != nil {
		t.Fatalf("compile validation proof requirements: %v", err)
	}
	if len(reqs) != 2 {
		t.Fatalf("len(reqs) = %d, want 2", len(reqs))
	}
	syntheticWithSource := StableRuntimeCWIValidationCheckRef("def-v1", itemWithSource)
	syntheticWithoutSource := StableRuntimeCWIValidationCheckRef("def-v1", itemWithoutSource)
	for _, req := range reqs {
		switch req.CoverageWorkItemID {
		case itemWithSource.ID:
			if containsString(req.RequiredCheckRefs, syntheticWithSource) {
				t.Fatalf("unexpected synthetic CWI check %q when SourceObligationChecks populated: %+v", syntheticWithSource, req.RequiredCheckRefs)
			}
			if !containsString(req.RequiredCheckRefs, itemWithSource.SourceObligationChecks[0].CheckRef) {
				t.Fatalf("missing source obligation check ref in %+v", req.RequiredCheckRefs)
			}
		case itemWithoutSource.ID:
			if !containsString(req.RequiredCheckRefs, syntheticWithoutSource) {
				t.Fatalf("missing synthetic CWI check %q when SourceObligationChecks empty: %+v", syntheticWithoutSource, req.RequiredCheckRefs)
			}
		}
	}
}

func TestValidationProofCatalogScopeHashesCloneAndEnforcesScopedApplicability(t *testing.T) {
	item1 := RuntimeCoverageItem{ID: "cwi-scope-1", SliceID: "slice-1", SourceScope: "dodItem", SourceID: "dod-001", TargetText: "scope behavior 1"}
	item2 := RuntimeCoverageItem{ID: "cwi-scope-2", SliceID: "slice-1", SourceScope: "dodItem", SourceID: "dod-002", TargetText: "scope behavior 2"}
	req1 := runtimeValidationProofRequirementForTest(t, "def-scope", item1, "", "recipe/scope", nil)
	req2 := runtimeValidationProofRequirementForTest(t, "def-scope", item2, "", "recipe/scope", nil)
	allReqs := []RuntimeValidationProofRequirement{req1, req2}

	recipe := RuntimeValidationRecipe{ID: "recipe/scope", Command: "go", Args: []string{"test", "./..."}}
	manifestObs := RuntimePrerequisiteObservation{
		PrerequisiteID: "manifest-scope", Kind: PrerequisiteKindManifest, OwnerModuleID: RuntimeModuleFile,
		ContentHash: "tree-scope", Dependencies: []RuntimeFreshnessDependency{{
			Domain: RuntimeResourceWorkspaceTree, OwnerModuleID: RuntimeModuleFile, SubjectRef: "workspace_deliverable", Revision: "tree-scope",
		}},
	}
	manifestObs.ObservationID = StableRuntimePrerequisiteObservationID(manifestObs)
	manifestBinding := RuntimeWorkspaceManifestBinding{
		Manifest:    WorkspaceManifest{Revision: "tree-scope", TargetRefs: []string{"go.mod", "main_test.go"}},
		Observation: manifestObs,
	}

	makeCatalog := func(scope *RuntimeValidationProofCatalogScope, reqs []RuntimeValidationProofRequirement, surface RuntimeValidationSurface) RuntimeOperationAdmissibility {
		c := RuntimeOperationAdmissibility{
			PrerequisiteID: "admissibility-scope", OwnerModuleID: RuntimeModuleShell,
			OperationKinds:       []string{RuntimeBlockKindManagedValidationSession},
			ValidationRecipes:    []RuntimeValidationRecipe{recipe},
			ValidationSurfaces:   []RuntimeValidationSurface{surface},
			ValidationProofScope: scope,
			ObservedRevision:     "shell-policy-scope-v1",
		}
		if surface.ProofApplicability == RuntimeValidationProofDirect || surface.ProofApplicability == RuntimeValidationProofAuxiliary {
			c.ValidationRecipeRefs = []string{recipe.ID}
		}
		c.SnapshotID = StableRuntimeOperationAdmissibilitySnapshotID(c)
		return c
	}

	emptySurface := RuntimeValidationSurface{
		ID: recipe.ID, OwnerModuleID: RuntimeModuleShell, OperationKind: RuntimeBlockKindManagedValidationSession,
		Readiness: RuntimeValidationSurfaceReady, InputSchemaHash: "schema/scope", InputBindingRef: "input/scope",
		ProofApplicability: RuntimeValidationProofNotDeclared, EffectScope: RuntimeEffectEphemeralSession,
		IdempotencyClass: RuntimeOperationIdempotencyAtMostOnce,
	}
	surface1 := bindRuntimeValidationSurfaceForTest(emptySurface, req1)
	surface12 := bindRuntimeValidationSurfaceForTest(emptySurface, req1)
	binding2, _ := RuntimeValidationProofRequirementBindingForRecipe(req2, recipe.ID, RuntimeValidationCheckAttestationBinding{
		RequiredCheckRef: req2.RequiredCheckRefs[0], ObservationProtocolRef: "test/owner-native-validation/v1", NativeCheckRef: "native-check-2",
	})
	surface12.ProofRequirementBindings = append(surface12.ProofRequirementBindings, binding2)
	surface12.CheckRefs = append(surface12.CheckRefs, req2.RequiredCheckRefs...)

	catNil := makeCatalog(nil, nil, emptySurface)
	catEmpty := makeCatalog(&RuntimeValidationProofCatalogScope{}, nil, emptySurface)
	catOne := makeCatalog(&RuntimeValidationProofCatalogScope{CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-scope-1"}}, []RuntimeValidationProofRequirement{req1}, surface1)
	catBoth := makeCatalog(&RuntimeValidationProofCatalogScope{CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-scope-1", "cwi-scope-2"}}, allReqs, surface12)

	if catNil.SnapshotID == catEmpty.SnapshotID || catEmpty.SnapshotID == catOne.SnapshotID || catOne.SnapshotID == catBoth.SnapshotID {
		t.Fatalf("expected distinct SnapshotIDs across nil/empty/scoped catalogs: nil=%s empty=%s one=%s both=%s", catNil.SnapshotID, catEmpty.SnapshotID, catOne.SnapshotID, catBoth.SnapshotID)
	}
	if clonedEmpty := cloneRuntimeOperationAdmissibilityRaw(catEmpty); clonedEmpty.ValidationProofScope == nil || len(clonedEmpty.ValidationProofScope.CoverageWorkItemIDs) != 0 {
		t.Fatalf("raw clone lost non-nil empty ValidationProofScope: %+v", clonedEmpty.ValidationProofScope)
	}
	if clonedNil := cloneRuntimeOperationAdmissibilityRaw(catNil); clonedNil.ValidationProofScope != nil {
		t.Fatalf("raw clone invented non-nil ValidationProofScope: %+v", clonedNil.ValidationProofScope)
	}
	if storedEmpty := snapshotRuntimeOperationAdmissibilityFromStored(catEmpty); storedEmpty.ValidationProofScope == nil || len(storedEmpty.ValidationProofScope.CoverageWorkItemIDs) != 0 {
		t.Fatalf("stored snapshot lost non-nil empty ValidationProofScope: %+v", storedEmpty.ValidationProofScope)
	}

	// Raw duplicate / empty coverage ID must be rejected prior to normalization.
	rawDup := catOne.Clone()
	rawDup.ValidationProofScope = &RuntimeValidationProofCatalogScope{CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-scope-1", "cwi-scope-1"}}
	rawDup.SnapshotID = StableRuntimeOperationAdmissibilitySnapshotID(rawDup)
	if err := rawDup.Validate(); err == nil {
		t.Fatal("duplicate CWI ID in ValidationProofScope was accepted")
	}
	nonShell := RuntimeOperationAdmissibility{
		PrerequisiteID: "admissibility-file", OwnerModuleID: RuntimeModuleFile,
		OperationKinds:       []string{StepKindFileRead},
		ValidationProofScope: &RuntimeValidationProofCatalogScope{},
		ObservedRevision:     "file-policy-v1",
	}
	nonShell.SnapshotID = StableRuntimeOperationAdmissibilitySnapshotID(nonShell)
	if err := nonShell.Validate(); err == nil {
		t.Fatal("non-Shell catalog accepted ValidationProofScope")
	}

	// Scoped empty & subset catalogs pass full Definition applicability and history validation.
	if err := ValidateRuntimeValidationProofRequirementCatalogHistory(allReqs, []RuntimeOperationAdmissibility{catOne}, []RuntimeOperationAdmissibility{catEmpty, catBoth}); err != nil {
		t.Fatalf("scoped applicability/history rejected valid catalogs: %v", err)
	}
	// Out-of-scope binding leakage is rejected even though req2 exists in allReqs.
	leaked := makeCatalog(&RuntimeValidationProofCatalogScope{CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-scope-1"}}, []RuntimeValidationProofRequirement{req1}, surface12)
	if err := ValidateRuntimeValidationProofRequirementCatalogApplicability(allReqs, []RuntimeOperationAdmissibility{leaked}); err == nil {
		t.Fatal("out-of-scope binding leakage accepted")
	}
	// Omitting an in-scope requirement is rejected.
	omitted := makeCatalog(&RuntimeValidationProofCatalogScope{CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-scope-1", "cwi-scope-2"}}, allReqs, surface1)
	if err := ValidateRuntimeValidationProofRequirementCatalogApplicability(allReqs, []RuntimeOperationAdmissibility{omitted}); err == nil {
		t.Fatal("omitted in-scope requirement accepted")
	}
	// Undeclared coverage identity inside ValidationProofScope is rejected.
	undeclared := makeCatalog(&RuntimeValidationProofCatalogScope{CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-undeclared"}}, nil, emptySurface)
	if err := ValidateRuntimeValidationProofRequirementCatalogApplicability(allReqs, []RuntimeOperationAdmissibility{undeclared}); err == nil {
		t.Fatal("undeclared coverage in ValidationProofScope accepted")
	}

	// ValidateForRequest rejects missing or mismatched ValidationProofScope.
	reqScope := RuntimeOperationAdmissibilityRequest{
		WorkspaceID: "ws-scope", RunID: "run-scope", AuthoritySnapshotID: "auth-scope",
		PrerequisiteID: "admissibility-scope", OwnerModuleID: RuntimeModuleShell,
		WorkspaceDeliverableDirectory: t.TempDir(), RequiredKinds: []string{RuntimeBlockKindManagedValidationSession},
		ValidationRecipes: []RuntimeValidationRecipe{recipe}, ValidationProofRequirements: []RuntimeValidationProofRequirement{req1},
		WorkspaceManifestBinding: manifestBinding, MaxItems: 4,
	}
	makeObs := func(cat RuntimeOperationAdmissibility) RuntimePrerequisiteObservation {
		o := RuntimePrerequisiteObservation{
			PrerequisiteID: reqScope.PrerequisiteID, Kind: PrerequisiteKindOperationAdmissibility, OwnerModuleID: RuntimeModuleShell,
			ContentHash: cat.SnapshotID, Dependencies: []RuntimeFreshnessDependency{
				{Domain: RuntimeResourceOwnerCatalog, OwnerModuleID: RuntimeModuleShell, SubjectRef: "shell_runtime_policy", Revision: cat.ObservedRevision},
				{Domain: RuntimeResourceWorkspaceTree, OwnerModuleID: RuntimeModuleFile, SubjectRef: "workspace_deliverable", Revision: manifestBinding.Manifest.Revision},
			},
		}
		o.ObservationID = StableRuntimePrerequisiteObservationID(o)
		return o
	}
	validAcq := RuntimeOperationAdmissibilityAcquisition{
		WorkspaceID: reqScope.WorkspaceID, RunID: reqScope.RunID, AuthoritySnapshotID: reqScope.AuthoritySnapshotID,
		Admissibility: catOne, Observation: makeObs(catOne),
	}
	if err := validAcq.ValidateForRequest(reqScope); err != nil {
		t.Fatalf("valid scoped acquisition failed: %v", err)
	}
	wrongScopeAcq := validAcq
	wrongScopeAcq.Admissibility = catEmpty
	wrongScopeAcq.Observation = makeObs(catEmpty)
	if err := wrongScopeAcq.ValidateForRequest(reqScope); err == nil {
		t.Fatal("mismatched ValidationProofScope accepted by ValidateForRequest")
	}
}
