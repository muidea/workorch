package llm

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/muidea/workorch/internal/pkg/common"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

func TestOwnerPreparationContentReachesSemanticAndOperationC3Unchanged(t *testing.T) {
	requirement := runtimeValidationProofRequirementForLLMTest(t, "definition", "cwi-001", "dod-001", "original criterion", runtimecontract.CanonicalRuntimeDefinitionEvidenceDeclarationRef("dodItem", "dod-001"), "recipe")
	constraint := runtimecontract.RuntimeProspectiveTargetSatisfactionConstraint{
		SchemaVersion: runtimecontract.RuntimeProspectiveTargetSatisfactionConstraintSchemaCurrent,
		OwnerModuleID: runtimecontract.RuntimeModuleShell, ProspectiveSatisfactionContractRef: "owner/input-manifest/v1",
		ValidationSurfaceID: "recipe", ValidationRecipeID: "recipe", InputSchemaHash: "schema", CatalogObservedRevision: "policy",
		AllOf: []runtimecontract.RuntimeProspectiveTargetClause{{ID: "input", AllOf: []runtimecontract.RuntimeProspectiveTargetPredicate{{Kind: runtimecontract.RuntimeProspectiveTargetPredicatePathExact, Value: "checks/input.spec"}}}},
	}
	p := runtimecontract.RuntimeValidationProofPreparation{
		RequirementHash: requirement.Hash, DefinitionRevision: requirement.DefinitionRevision, CoverageWorkItemID: requirement.CoverageWorkItemID, DeclarationRef: requirement.DeclarationRef,
		ValidationRecipeID: "recipe", TargetRef: "checks/input.spec", CheckAttestations: runtimeValidationCheckAttestationsForLLMTest(requirement.RequiredCheckRefs), ProspectiveTargetSatisfactionConstraint: constraint,
		ContentContractRef: "owner/exact-input/v1",
	}
	if err := p.Validate(); err != nil {
		t.Fatal(err)
	}
	contentContract := runtimecontract.RuntimeValidationContentContract{
		Ref:          "owner/exact-input/v1",
		Requirements: "Keep the exact original criterion and use only the declared complete input scope.",
	}
	env := &runtimecontract.RuntimeValidationExecutionEnvironment{
		ProcessPrivilege:            runtimecontract.RuntimeValidationProcessPrivilegeUnprivilegedHost,
		WorkspaceIsolation:          runtimecontract.RuntimeValidationWorkspaceIsolationEphemeralCopy,
		UnprivilegedUserNamespace:   runtimecontract.RuntimeValidationUserNamespaceRestricted,
		NetworkScope:                runtimecontract.RuntimeValidationNetworkScopeHostLoopback,
		VCSMetadata:                 runtimecontract.RuntimeValidationVCSMetadataExcluded,
		NestedCommandScope:          runtimecontract.RuntimeValidationNestedCommandScopeExcludedHarness,
		BehaviorCoverageObservation: runtimecontract.RuntimeValidationCoverageObservationInProcessOrBuiltChild,
		ProcessEnvironment:          runtimecontract.RuntimeValidationProcessEnvironmentSanitizedEphemeralHome,
		ExternalExecutionScope:      runtimecontract.RuntimeValidationExternalExecutionLocalWorkspaceOnly,
	}
	surface := runtimecontract.RuntimeValidationSurface{
		ID:                           "recipe",
		ProofRequirementPreparations: []runtimecontract.RuntimeValidationProofPreparation{p},
		PreparationContentContracts:  []runtimecontract.RuntimeValidationContentContract{contentContract},
		ExecutionEnvironment:         env,
	}
	catalogs := []runtimecontract.RuntimeOperationAdmissibility{{PrerequisiteID: "catalog", OwnerModuleID: runtimecontract.RuntimeModuleShell, ValidationSurfaces: []runtimecontract.RuntimeValidationSurface{surface}}}
	semantic, err := runtimeSemanticProspectiveTargetConstraintForProvider(&constraint, &p, &surface)
	if err != nil {
		t.Fatal(err)
	}
	projections := [][]runtimeSemanticNativeCheckAttestationProjection{
		semantic.ValidationProofPreparations,
		runtimeSemanticNativeCheckAttestationsForRequirement(catalogs, requirement),
		runtimeCandidateValidationProofPreparations(runtimecontract.CoverageFocus{CoverageWorkItemIDs: []common.CoverageWorkItemID{requirement.CoverageWorkItemID}, ProspectiveTargetRefs: []string{p.TargetRef}}, catalogs),
	}
	for _, values := range projections {
		if len(values) != 1 || values[0].ContentContractRef != p.ContentContractRef || values[0].ContentRequirements != contentContract.Requirements || values[0].TargetRef != p.TargetRef {
			t.Fatalf("owner contract lost in C3: %+v", values)
		}
		if values[0].ExecutionEnvironment == nil || *values[0].ExecutionEnvironment != *env {
			t.Fatalf("surface ExecutionEnvironment lost in C3: %+v", values[0].ExecutionEnvironment)
		}
		values[0].ExecutionEnvironment.VCSMetadata = runtimecontract.RuntimeValidationVCSMetadataIncluded
		if env.VCSMetadata != runtimecontract.RuntimeValidationVCSMetadataExcluded {
			t.Fatal("projection aliased surface ExecutionEnvironment")
		}
		encoded, _ := json.Marshal(values)
		if !strings.Contains(string(encoded), `"contentContractRef"`) || !strings.Contains(string(encoded), `"contentRequirements"`) || !strings.Contains(string(encoded), `"executionEnvironment"`) {
			t.Fatal("provider-facing content contract or executionEnvironment omitted")
		}
	}
	legacy := p.Clone()
	legacy.ContentContractRef = ""
	old, err := runtimeSemanticProspectiveTargetConstraintForProvider(&constraint, &legacy, nil)
	if err != nil {
		t.Fatal(err)
	}
	encoded, _ := json.Marshal(old)
	if strings.Contains(string(encoded), "contentRequirements") || strings.Contains(string(encoded), "contentContractRef") || strings.Contains(string(encoded), "executionEnvironment") {
		t.Fatal("legacy/nil-surface request gained content authority or executionEnvironment")
	}
	missingSurface := surface
	missingSurface.PreparationContentContracts = nil
	if _, err := runtimeSemanticProspectiveTargetConstraintForProvider(&constraint, &p, &missingSurface); err == nil {
		t.Fatal("preparation referencing missing surface content contract was accepted")
	}
}
