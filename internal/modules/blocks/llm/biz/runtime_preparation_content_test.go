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
		WorkspaceMutation:           runtimecontract.RuntimeValidationWorkspaceMutationReadOnlyEphemeralCopy,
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
		if len(values[0].LineageAssertions) != 0 || len(values[0].ProofResponsibilities) != 0 {
			t.Fatalf("unexpected preparation lineage projection when assertions empty: %+v", values[0])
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

func TestPreparationLineageAssertionsAndResponsibilitiesProjectToC3(t *testing.T) {
	requirement := runtimeValidationProofRequirementForLLMTest(t, "definition", "cwi-001", "dod-001", "original criterion", runtimecontract.CanonicalRuntimeDefinitionEvidenceDeclarationRef("dodItem", "dod-001"), "recipe")
	rule := runtimecontract.RuntimeLineageAssertionRule{
		Ref: "template-final-result-summary", Kind: runtimecontract.RuntimeLineageTerminalResultIndex,
		ConsumptionPoint: runtimecontract.RuntimeProofPhasePostTerminalDelivery, TerminalContractRef: runtimecontract.RuntimeTerminalReceiptProofContract,
	}
	assertions, err := runtimecontract.CompileRuntimeLineageAssertions([]runtimecontract.RuntimeLineageAssertionRule{rule}, requirement.DeclarationRef, runtimecontract.RuntimeCoverageItem{
		ID: requirement.CoverageWorkItemID, SourceScope: requirement.SourceScope, SourceID: requirement.SourceID, TargetText: "original criterion",
	})
	if err != nil {
		t.Fatal(err)
	}
	constraint := runtimecontract.RuntimeProspectiveTargetSatisfactionConstraint{
		SchemaVersion: runtimecontract.RuntimeProspectiveTargetSatisfactionConstraintSchemaCurrent,
		OwnerModuleID: runtimecontract.RuntimeModuleShell, ProspectiveSatisfactionContractRef: "owner/input-manifest/v1",
		ValidationSurfaceID: "recipe", ValidationRecipeID: "recipe", InputSchemaHash: "schema", CatalogObservedRevision: "policy",
		AllOf: []runtimecontract.RuntimeProspectiveTargetClause{{ID: "input", AllOf: []runtimecontract.RuntimeProspectiveTargetPredicate{{Kind: runtimecontract.RuntimeProspectiveTargetPredicatePathExact, Value: "checks/input.spec"}}}},
	}
	p := runtimecontract.RuntimeValidationProofPreparation{
		RequirementHash: requirement.Hash, DefinitionRevision: requirement.DefinitionRevision, CoverageWorkItemID: requirement.CoverageWorkItemID, DeclarationRef: requirement.DeclarationRef,
		ValidationRecipeID: "recipe", TargetRef: "checks/input.spec", CheckAttestations: runtimeValidationCheckAttestationsForLLMTest(requirement.RequiredCheckRefs),
		LineageAssertions: assertions, ProspectiveTargetSatisfactionConstraint: constraint,
	}
	surface := runtimecontract.RuntimeValidationSurface{ID: "recipe", ProofRequirementPreparations: []runtimecontract.RuntimeValidationProofPreparation{p}}
	catalogs := []runtimecontract.RuntimeOperationAdmissibility{{PrerequisiteID: "catalog", OwnerModuleID: runtimecontract.RuntimeModuleShell, ValidationSurfaces: []runtimecontract.RuntimeValidationSurface{surface}}}
	semantic, err := runtimeSemanticProspectiveTargetConstraintForProvider(&constraint, &p, &surface)
	if err != nil {
		t.Fatal(err)
	}
	for _, values := range [][]runtimeSemanticNativeCheckAttestationProjection{
		semantic.ValidationProofPreparations,
		runtimeSemanticNativeCheckAttestationsForRequirement(catalogs, requirement),
		runtimeCandidateValidationProofPreparations(runtimecontract.CoverageFocus{CoverageWorkItemIDs: []common.CoverageWorkItemID{requirement.CoverageWorkItemID}, ProspectiveTargetRefs: []string{p.TargetRef}}, catalogs),
	} {
		if len(values) != 1 || len(values[0].LineageAssertions) != 1 || values[0].LineageAssertions[0].Rule.Ref != rule.Ref {
			t.Fatalf("preparation projection dropped LineageAssertions: %+v", values)
		}
		if len(values[0].ProofResponsibilities) != 3 {
			t.Fatalf("preparation ProofResponsibilities = %+v, want validation_input + rule + definition_assessment", values[0].ProofResponsibilities)
		}
	}
	if !strings.Contains(runtimeCandidateContractCatalog(), "never require future owner snapshots/citations") {
		t.Fatal("candidate catalog instruction missing post_terminal_delivery precondition rule")
	}
}

func TestSemanticRenderedIntegrityRejectsPreparationOrAttestationMutation(t *testing.T) {
	t.Run("owner_fact_acquisition_preparation_lineage_mutation", func(t *testing.T) {
		r := runtimeSemanticProviderTestRequest(t)
		prospectiveTarget := "checks/input.spec"
		catalog := runtimecontract.RuntimeOperationAdmissibility{
			PrerequisiteID: "semantic-file", OwnerModuleID: runtimecontract.RuntimeModuleFile,
			OperationKinds: []string{runtimecontract.StepKindFileWrite}, TargetRefs: []string{"main.go"},
			SelectorRefs: []string{"workspace-relative-new-file-target"}, ConstraintRefs: []string{"workspace-relative-path"},
			OperationVariants: []runtimecontract.RuntimeOperationAdmissibilityVariant{{
				Kind:                  runtimecontract.StepKindFileWrite,
				AllowedTargetPolicies: []runtimecontract.RuntimeOperationTargetPolicy{runtimecontract.RuntimeOperationTargetPolicyProspectiveOwnerTarget},
				SelectorRefs:          []string{"workspace-relative-new-file-target"}, ConstraintRefs: []string{"workspace-relative-path"},
			}},
			ObservedRevision: "file-revision-1",
		}
		catalog.SnapshotID = runtimecontract.StableRuntimeOperationAdmissibilitySnapshotID(catalog)
		proofRequirement := runtimeValidationProofRequirementForLLMTest(
			t, r.SemanticManifest.DefinitionRevision, "cwi-001", "dod-001", "the artifact works",
			runtimecontract.CanonicalRuntimeDefinitionEvidenceDeclarationRef("dodItem", "dod-001"), "recipe",
		)
		rule := runtimecontract.RuntimeLineageAssertionRule{
			Ref: "template-final-result-summary", Kind: runtimecontract.RuntimeLineageTerminalResultIndex,
			ConsumptionPoint: runtimecontract.RuntimeProofPhasePostTerminalDelivery, TerminalContractRef: runtimecontract.RuntimeTerminalReceiptProofContract,
		}
		assertions, err := runtimecontract.CompileRuntimeLineageAssertions([]runtimecontract.RuntimeLineageAssertionRule{rule}, proofRequirement.DeclarationRef, runtimecontract.RuntimeCoverageItem{
			ID: proofRequirement.CoverageWorkItemID, SourceScope: proofRequirement.SourceScope, SourceID: proofRequirement.SourceID, TargetText: "the artifact works",
		})
		if err != nil {
			t.Fatal(err)
		}
		proofRequirement.LineageAssertions = assertions
		proofRequirement.Hash = runtimecontract.StableRuntimeValidationProofRequirementHash(proofRequirement)
		attestations := runtimeValidationCheckAttestationsForLLMTest(proofRequirement.RequiredCheckRefs)
		ownerReq := runtimecontract.RuntimeOwnerFactRequirement{
			OwnerModuleID:                  runtimecontract.RuntimeModuleShell,
			FactKind:                       runtimecontract.RuntimeOwnerFactSelectableValidationSurface,
			OperationKind:                  runtimecontract.RuntimeBlockKindManagedValidationSession,
			ValidationProofRequirementHash: proofRequirement.Hash,
		}
		prospectiveConstraint := runtimecontract.RuntimeProspectiveTargetSatisfactionConstraint{
			SchemaVersion: runtimecontract.RuntimeProspectiveTargetSatisfactionConstraintSchemaCurrent,
			OwnerModuleID: runtimecontract.RuntimeModuleShell, ProspectiveSatisfactionContractRef: "shell/selectable-validation-surface/prospective-workspace-manifest/v1",
			ValidationSurfaceID: "recipe", ValidationRecipeID: "recipe",
			InputSchemaHash: "shell-schema-dependency", CatalogObservedRevision: "shell-policy-dependency-v1",
			AllOf: []runtimecontract.RuntimeProspectiveTargetClause{{ID: "input", AllOf: []runtimecontract.RuntimeProspectiveTargetPredicate{{
				Kind: runtimecontract.RuntimeProspectiveTargetPredicatePathExact, Value: prospectiveTarget,
			}}}},
		}
		convergence := runtimecontract.RuntimeOwnerFactConvergence{
			Requirement: ownerReq, MissingTrigger: runtimecontract.RuntimeOwnerFactMissingTrigger,
			AcquisitionOwnerModuleID: runtimecontract.RuntimeModuleFile, AcquisitionOperationKind: runtimecontract.StepKindFileWrite,
			AcquisitionTargetPolicy:            runtimecontract.RuntimeOperationTargetPolicyProspectiveOwnerTarget,
			AcquisitionTargetSelectorRef:       "workspace-relative-new-file-target",
			ProspectiveSatisfactionContractRef: "shell/selectable-validation-surface/prospective-workspace-manifest/v1",
			TargetSelectorRef:                  "file/workspace_deliverable", TargetSelectorOwnerRef: "software-dev", TargetSelectorSubjectRef: "validation_preparation",
			ReobserveOwnerModuleID: runtimecontract.RuntimeModuleShell, ReobserveFactKind: runtimecontract.RuntimeOwnerFactSelectableValidationSurface,
			MaxAcquisitionAttempts: 1,
		}
		dependencyCatalog := runtimecontract.RuntimeOperationAdmissibility{
			PrerequisiteID: "shell-prospective-dependency", OwnerModuleID: runtimecontract.RuntimeModuleShell,
			OperationKinds: []string{runtimecontract.RuntimeBlockKindManagedValidationSession},
			ValidationSurfaces: []runtimecontract.RuntimeValidationSurface{{
				ID: "recipe", OwnerModuleID: runtimecontract.RuntimeModuleShell,
				OperationKind: runtimecontract.RuntimeBlockKindManagedValidationSession,
				Readiness:     runtimecontract.RuntimeValidationSurfacePrerequisiteRequired, ReadinessReason: "workspace input required",
				InputSchemaHash: "shell-schema-dependency", PrerequisiteRef: "workspace/validation-input",
				ProspectiveSatisfactionContractRef:      "shell/selectable-validation-surface/prospective-workspace-manifest/v1",
				ProspectiveTargetSatisfactionConstraint: &prospectiveConstraint,
				ProofRequirementPreparations: []runtimecontract.RuntimeValidationProofPreparation{{
					RequirementHash: proofRequirement.Hash, DefinitionRevision: proofRequirement.DefinitionRevision,
					CoverageWorkItemID: proofRequirement.CoverageWorkItemID, DeclarationRef: proofRequirement.DeclarationRef,
					ValidationRecipeID: "recipe", TargetRef: prospectiveTarget,
					CheckAttestations:                       runtimecontract.CloneRuntimeValidationCheckAttestationBindings(attestations),
					LineageAssertions:                       assertions,
					ProspectiveTargetSatisfactionConstraint: prospectiveConstraint,
				}},
				ProofApplicability: runtimecontract.RuntimeValidationProofDirect,
				EffectScope:        runtimecontract.RuntimeEffectEphemeralSession,
				IdempotencyClass:   runtimecontract.RuntimeOperationIdempotencyAtMostOnce,
			}},
			ObservedRevision: "shell-policy-dependency-v1",
		}
		dependencyCatalog.SnapshotID = runtimecontract.StableRuntimeOperationAdmissibilitySnapshotID(dependencyCatalog)
		r.SemanticManifest.OwnerCatalogs[0] = catalog
		r.SemanticManifest.OwnerFactDependencyCatalogs = []runtimecontract.RuntimeOperationAdmissibility{dependencyCatalog}
		r.SemanticManifest.ProofObligations = []runtimecontract.RuntimeSemanticProofObligation{{
			CoverageWorkItemID: "cwi-001", DeclarationRef: proofRequirement.DeclarationRef, RequiredEvidenceKinds: []string{runtimecontract.EvidenceKindValidation},
			LineageAssertions:            []runtimecontract.RuntimeLineageAssertionRule{rule},
			ValidationProofRequirement:   &proofRequirement,
			DeclarationTargetSelectorRef: "file/workspace_deliverable", DeclarationTargetSelectorOwnerRef: "software-dev", DeclarationTargetSelectorSubjectRef: "validation_preparation",
			DeclarationTargetSelectorCandidateRefs:          []string{prospectiveTarget},
			DeclarationProspectiveTargetAllOfConstraintRefs: []string{"workspace-relative-path"},
			RequireTargetGrounding:                          true,
			RequiredOwnerFacts:                              []runtimecontract.RuntimeOwnerFactRequirement{ownerReq}, OwnerFactConvergences: []runtimecontract.RuntimeOwnerFactConvergence{convergence},
			OwnerFactAcquisition: &runtimecontract.RuntimeSemanticOwnerFactAcquisition{
				Requirement:                  ownerReq,
				DeclarationTargetSelectorRef: "file/workspace_deliverable", DeclarationTargetSelectorOwnerRef: "software-dev", DeclarationTargetSelectorSubjectRef: "validation_preparation",
				AcquisitionOwnerModuleID: runtimecontract.RuntimeModuleFile, AcquisitionOperationKind: runtimecontract.StepKindFileWrite,
				AcquisitionTargetPolicy:      runtimecontract.RuntimeOperationTargetPolicyProspectiveOwnerTarget,
				AcquisitionTargetSelectorRef: "workspace-relative-new-file-target", AcquisitionConstraintRefs: []string{"workspace-relative-path"},
				ProspectiveSatisfactionContractRef:      "shell/selectable-validation-surface/prospective-workspace-manifest/v1",
				ProspectiveTargetSatisfactionConstraint: &prospectiveConstraint,
				OwnerCatalogSnapshotID:                  catalog.SnapshotID, OwnerCatalogObservedRevision: catalog.ObservedRevision,
				ReobserveOwnerModuleID: runtimecontract.RuntimeModuleShell, ReobserveFactKind: runtimecontract.RuntimeOwnerFactSelectableValidationSurface,
				MaxAcquisitionAttempts: 1,
			},
		}}
		r.SemanticManifest.Hash = runtimecontract.StableRuntimeSemanticPlanManifestHash(r.SemanticManifest)
		refreshSemanticProgressForTest(t, &r)

		p, err := runtimeProviderRequest(r)
		if err != nil {
			t.Fatalf("runtimeProviderRequest: %v", err)
		}
		if err := validateRuntimeSemanticContextIntegrity(r.SemanticContext, r.SemanticManifest, r.CandidateAttempt, r.SemanticCorrectionObservation, r.SemanticCorrectionDirective, p.ContextBudget, p.PromptContext); err != nil {
			t.Fatalf("valid rendered OwnerFactAcquisition prompt failed integrity check: %v", err)
		}

		authority := mustParseSemanticC3(t, p.PromptContext)
		authority.Manifest.ProofObligations[0].OwnerFactAcquisition.ProspectiveTargetConstraint.ValidationProofPreparations[0].LineageAssertions = nil
		authority.Manifest.ProofObligations[0].OwnerFactAcquisition.ProspectiveTargetConstraint.ValidationProofPreparations[0].ProofResponsibilities = nil
		setSemanticC3(t, p.PromptContext, authority)
		err = validateRuntimeSemanticContextIntegrity(r.SemanticContext, r.SemanticManifest, r.CandidateAttempt, r.SemanticCorrectionObservation, r.SemanticCorrectionDirective, p.ContextBudget, p.PromptContext)
		if err == nil || !strings.Contains(err.Error(), "P0.owner_fact_acquisition_preimage") {
			t.Fatalf("expected P0.owner_fact_acquisition_preimage error, got: %v", err)
		}
	})

	t.Run("validation_proof_requirement_attestation_preparation_mutation", func(t *testing.T) {
		r := runtimeSemanticProviderTestRequest(t)
		proofRequirement := runtimeValidationProofRequirementForLLMTest(
			t, r.SemanticManifest.DefinitionRevision, "cwi-001", "dod-001", "the artifact works",
			runtimecontract.CanonicalRuntimeDefinitionEvidenceDeclarationRef("dodItem", "dod-001"), "recipe",
		)
		rule := runtimecontract.RuntimeLineageAssertionRule{
			Ref: "template-final-result-summary", Kind: runtimecontract.RuntimeLineageTerminalResultIndex,
			ConsumptionPoint: runtimecontract.RuntimeProofPhasePostTerminalDelivery, TerminalContractRef: runtimecontract.RuntimeTerminalReceiptProofContract,
		}
		assertions, err := runtimecontract.CompileRuntimeLineageAssertions([]runtimecontract.RuntimeLineageAssertionRule{rule}, proofRequirement.DeclarationRef, runtimecontract.RuntimeCoverageItem{
			ID: proofRequirement.CoverageWorkItemID, SourceScope: proofRequirement.SourceScope, SourceID: proofRequirement.SourceID, TargetText: "the artifact works",
		})
		if err != nil {
			t.Fatal(err)
		}
		proofRequirement.LineageAssertions = assertions
		proofRequirement.Hash = runtimecontract.StableRuntimeValidationProofRequirementHash(proofRequirement)
		attestations := runtimeValidationCheckAttestationsForLLMTest(proofRequirement.RequiredCheckRefs)
		prospectiveConstraint := runtimecontract.RuntimeProspectiveTargetSatisfactionConstraint{
			SchemaVersion: runtimecontract.RuntimeProspectiveTargetSatisfactionConstraintSchemaCurrent,
			OwnerModuleID: runtimecontract.RuntimeModuleShell, ProspectiveSatisfactionContractRef: "shell/selectable-validation-surface/prospective-workspace-manifest/v1",
			ValidationSurfaceID: "recipe", ValidationRecipeID: "recipe",
			InputSchemaHash: "schema", CatalogObservedRevision: "shell-rev-1",
			AllOf: []runtimecontract.RuntimeProspectiveTargetClause{{ID: "input", AllOf: []runtimecontract.RuntimeProspectiveTargetPredicate{{
				Kind: runtimecontract.RuntimeProspectiveTargetPredicatePathExact, Value: "checks/input.spec",
			}}}},
		}
		shellCatalog := runtimecontract.RuntimeOperationAdmissibility{
			PrerequisiteID: "shell-catalog", OwnerModuleID: runtimecontract.RuntimeModuleShell,
			OperationKinds: []string{runtimecontract.RuntimeBlockKindManagedValidationSession},
			ValidationSurfaces: []runtimecontract.RuntimeValidationSurface{{
				ID: "recipe", OwnerModuleID: runtimecontract.RuntimeModuleShell,
				OperationKind: runtimecontract.RuntimeBlockKindManagedValidationSession,
				Readiness:     runtimecontract.RuntimeValidationSurfacePrerequisiteRequired, ReadinessReason: "workspace input required",
				InputSchemaHash: "schema", PrerequisiteRef: "workspace/validation-input",
				ProspectiveSatisfactionContractRef:      "shell/selectable-validation-surface/prospective-workspace-manifest/v1",
				ProspectiveTargetSatisfactionConstraint: &prospectiveConstraint,
				ProofRequirementPreparations: []runtimecontract.RuntimeValidationProofPreparation{{
					RequirementHash: proofRequirement.Hash, DefinitionRevision: proofRequirement.DefinitionRevision,
					CoverageWorkItemID: proofRequirement.CoverageWorkItemID, DeclarationRef: proofRequirement.DeclarationRef,
					ValidationRecipeID: "recipe", TargetRef: "checks/input.spec",
					CheckAttestations:                       attestations,
					LineageAssertions:                       assertions,
					ProspectiveTargetSatisfactionConstraint: prospectiveConstraint,
				}},
				ProofApplicability: runtimecontract.RuntimeValidationProofDirect,
				EffectScope:        runtimecontract.RuntimeEffectEphemeralSession,
				IdempotencyClass:   runtimecontract.RuntimeOperationIdempotencyAtMostOnce,
			}},
			ObservedRevision: "shell-rev-1",
		}
		shellCatalog.SnapshotID = runtimecontract.StableRuntimeOperationAdmissibilitySnapshotID(shellCatalog)
		r.SemanticManifest.AllowedOwnerModuleIDs = []string{runtimecontract.RuntimeModuleShell}
		r.SemanticManifest.AllowedOperationKinds = []string{runtimecontract.RuntimeBlockKindManagedValidationSession}
		r.SemanticManifest.OwnerCatalogs = []runtimecontract.RuntimeOperationAdmissibility{shellCatalog}
		r.SemanticManifest.ProofObligations = []runtimecontract.RuntimeSemanticProofObligation{{
			CoverageWorkItemID: "cwi-001", DeclarationRef: proofRequirement.DeclarationRef,
			RequiredEvidenceKinds:      []string{runtimecontract.EvidenceKindValidation},
			LineageAssertions:          []runtimecontract.RuntimeLineageAssertionRule{rule},
			ValidationProofRequirement: &proofRequirement,
		}}
		r.SemanticManifest.Hash = runtimecontract.StableRuntimeSemanticPlanManifestHash(r.SemanticManifest)
		refreshSemanticProgressForTest(t, &r)

		p, err := runtimeProviderRequest(r)
		if err != nil {
			t.Fatalf("runtimeProviderRequest: %v", err)
		}
		if err := validateRuntimeSemanticContextIntegrity(r.SemanticContext, r.SemanticManifest, r.CandidateAttempt, r.SemanticCorrectionObservation, r.SemanticCorrectionDirective, p.ContextBudget, p.PromptContext); err != nil {
			t.Fatalf("valid rendered ValidationProofRequirement attestation prompt failed integrity check: %v", err)
		}

		authority := mustParseSemanticC3(t, p.PromptContext)
		authority.Manifest.ProofObligations[0].ValidationProofRequirement.OwnerNativeCheckAttestations[0].LineageAssertions = nil
		setSemanticC3(t, p.PromptContext, authority)
		err = validateRuntimeSemanticContextIntegrity(r.SemanticContext, r.SemanticManifest, r.CandidateAttempt, r.SemanticCorrectionObservation, r.SemanticCorrectionDirective, p.ContextBudget, p.PromptContext)
		if err == nil || !strings.Contains(err.Error(), "P0.validation_input_review_preimage") {
			t.Fatalf("expected P0.validation_input_review_preimage error, got: %v", err)
		}
	})
}
