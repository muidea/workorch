package workorchruntimecontract

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/muidea/workorch/internal/pkg/common"
)

func TestRuntimeSemanticExistingTargetCorrectionSelectsOwnerReplacementKind(t *testing.T) {
	catalog := RuntimeOperationAdmissibility{
		PrerequisiteID: "semantic-file-catalog", OwnerModuleID: RuntimeModuleFile,
		OperationKinds: []string{StepKindFileWrite, RuntimeBlockKindPatchApply},
		OperationVariants: []RuntimeOperationAdmissibilityVariant{
			{
				Kind: StepKindFileWrite,
				AllowedTargetPolicies: []RuntimeOperationTargetPolicy{
					RuntimeOperationTargetPolicyProspectiveOwnerTarget,
				},
				SelectorRefs: []string{"workspace-relative-new-file-target"}, ConstraintRefs: []string{"workspace-relative-path"},
			},
			{
				Kind: RuntimeBlockKindPatchApply, VariantID: "text_replace",
				AllowedTargetPolicies: []RuntimeOperationTargetPolicy{
					RuntimeOperationTargetPolicyExactTarget,
					RuntimeOperationTargetPolicyExistingOwnerScope,
				},
			},
		},
		TargetRefs: []string{"existing.go"}, SelectorRefs: []string{"workspace-relative-new-file-target"},
		ConstraintRefs: []string{"workspace-relative-path"}, ObservedRevision: "tree-existing",
	}
	catalog.SnapshotID = StableRuntimeOperationAdmissibilitySnapshotID(catalog)
	manifest := RuntimeSemanticPlanManifest{
		SchemaVersion: RuntimeSemanticPlanManifestSchemaCurrent,
		WorkspaceID:   "ws-existing", RunID: "run-existing", DefinitionRevision: "definition-existing", DefinitionSeedHash: "seed-existing",
		OperationContractRevision: RuntimeOperationContractRevision(),
		CoverageItems: []RuntimeCoverageItem{{
			ID: "cwi-existing", SliceID: "slice-existing", SourceScope: "dodItem", SourceID: "dod-existing", TargetText: "revise existing deliverable", Order: 1,
		}},
		AllowedOwnerModuleIDs: []string{RuntimeModuleFile},
		AllowedOperationKinds: []string{StepKindFileWrite, RuntimeBlockKindPatchApply},
		AllowedTargetPolicies: []RuntimeOperationTargetPolicy{
			RuntimeOperationTargetPolicyExactTarget,
			RuntimeOperationTargetPolicyExistingOwnerScope,
			RuntimeOperationTargetPolicyProspectiveOwnerTarget,
		},
		ProofObligations: []RuntimeSemanticProofObligation{{
			CoverageWorkItemID: "cwi-existing", DeclarationRef: "semantic/cwi-existing",
			RequiredEvidenceKinds: []string{EvidenceKindStateChange},
		}},
		OwnerCatalogs: []RuntimeOperationAdmissibility{catalog},
	}
	manifest.Hash = StableRuntimeSemanticPlanManifestHash(manifest)
	proposal := RuntimeSemanticProofProposal{
		CoverageWorkItemID: "cwi-existing", OwnerModuleID: RuntimeModuleFile,
		OperationKind: StepKindFileWrite,
		Target: RuntimeOperationTargetAuthorization{
			Policy: RuntimeOperationTargetPolicyExactTarget, ExactTargetRefs: []string{"existing.go"},
		},
		RequiredEvidenceKinds: []string{EvidenceKindStateChange},
		RequiredEffectScopes:  []RuntimeEffectScope{RuntimeEffectWorkspaceDurable},
		DeclarationRef:        "semantic/cwi-existing",
	}
	request := RuntimeSemanticProofFeasibilityRequest{
		WorkspaceID: "ws-existing", RunID: "run-existing", FeasibilityBatchID: "batch-existing",
		WorkspaceDeliverableDirectory: t.TempDir(), Manifest: manifest, Proposal: proposal, OwnerCatalog: catalog,
	}
	var constraint *RuntimeSemanticProposalConstraintError
	err := ValidateRuntimeSemanticProofFeasibilityRequest(request, RuntimeModuleFile)
	if !errors.As(err, &constraint) || constraint.Field != "operationKind" ||
		len(constraint.Allowed) != 1 || constraint.Allowed[0] != RuntimeBlockKindPatchApply {
		t.Fatalf("create-only existing-target correction = %+v err=%v", constraint, err)
	}

	request.Proposal.OperationKind = RuntimeBlockKindPatchApply
	request.Proposal.OperationVariantID = "text_replace"
	if err := ValidateRuntimeSemanticProofFeasibilityRequest(request, RuntimeModuleFile); err != nil {
		t.Fatalf("revision-bound replacement proposal rejected: %v", err)
	}
}

func TestRuntimeSemanticProofFeasibilityCommandRequiresExactOwnerAndCatalog(t *testing.T) {
	command := semanticFeasibilityCommandFixture(t)
	if err := ValidateRuntimeSemanticProofFeasibilityRequest(command, RuntimeModuleFile); err != nil {
		t.Fatal(err)
	}
	if err := ValidateRuntimeSemanticProofFeasibilityRequest(command, RuntimeModuleShell); err == nil || !strings.Contains(err.Error(), "does not match receiver") {
		t.Fatalf("owner mismatch error = %v", err)
	}
	outside := command
	outside.Proposal.Target.ProspectiveConstraintRefs = []string{"outside-owner-contract"}
	if err := ValidateRuntimeSemanticProofFeasibilityRequest(outside, RuntimeModuleFile); err == nil || !strings.Contains(err.Error(), "prospectiveConstraintRefs") {
		t.Fatalf("catalog escape error = %v", err)
	}
}

func TestRuntimeSemanticProofFeasibilityResultPreservesOriginalDiagnostic(t *testing.T) {
	command := semanticFeasibilityCommandFixture(t)
	diagnostic := RuntimeSemanticFeasibilityDiagnostic(RuntimeModuleFile, "target_exists", "the exact owner message", "workspace-1", "workspace-2", []string{"new-file.go"})
	diagnostic.OriginalMessage = "  the exact owner message  "
	response, err := NewRuntimeSemanticProofFeasibilityObservation(command, RuntimeSemanticFeasibilityInfeasible, "workspace-2", []string{"new-file.go"}, diagnostic)
	if err != nil {
		t.Fatal(err)
	}
	if response.FeasibilityBatchID != command.FeasibilityBatchID || response.Observation.OriginalDiagnostic == diagnostic ||
		response.Observation.OriginalDiagnostic.OriginalMessage != "  the exact owner message  " || response.Observation.OriginalDiagnostic.ExpectedRevision != "workspace-1" {
		t.Fatalf("semantic feasibility response = %+v", response)
	}
	if _, err := NewRuntimeSemanticProofFeasibilityObservation(command, RuntimeSemanticFeasibilityFeasible, "workspace-2", nil, diagnostic); err == nil {
		t.Fatal("feasible result accepted failure diagnostic")
	}
}

func TestRuntimeSemanticProofFeasibilityRejectsForgedSealedOwnerFacts(t *testing.T) {
	command := semanticFeasibilityCommandFixture(t)
	valid, err := NewRuntimeSemanticProofFeasibilityObservation(
		command, RuntimeSemanticFeasibilityFeasible, "workspace-2", []string{"new-file.go"}, nil,
	)
	if err != nil {
		t.Fatal(err)
	}
	wrongCatalog := valid.Observation.Clone()
	wrongCatalog.CatalogSnapshotID = "other-catalog"
	if err := wrongCatalog.ValidateForProposal(command.Manifest, command.Proposal); err == nil || !strings.Contains(err.Error(), "catalog identity") {
		t.Fatalf("catalog substitution error = %v", err)
	}
	forgedTarget := valid.Observation.Clone()
	forgedTarget.TargetRefs = []string{"outside.go"}
	if err := forgedTarget.ValidateForProposal(command.Manifest, command.Proposal); err == nil || !strings.Contains(err.Error(), "target does not match") {
		t.Fatalf("prospective target substitution error = %v", err)
	}

	catalog := RuntimeOperationAdmissibility{
		PrerequisiteID: "shell-catalog", OwnerModuleID: RuntimeModuleShell,
		OperationKinds: []string{RuntimeBlockKindManagedValidationSession},
		TargetRefs:     []string{"main.go"}, SelectorRefs: []string{"workspace-validation-target"},
		ValidationRecipeRefs: []string{"recipe/test"},
		ValidationSurfaces: []RuntimeValidationSurface{{
			ID: "recipe/test", OwnerModuleID: RuntimeModuleShell, OperationKind: RuntimeBlockKindManagedValidationSession,
			Readiness: RuntimeValidationSurfaceReady, InputSchemaHash: "recipe-test-schema", InputBindingRef: "recipe-test-input",
			CheckRefs: []string{"check/test"}, ProofApplicability: RuntimeValidationProofDirect,
			EffectScope: RuntimeEffectEphemeralSession, IdempotencyClass: RuntimeOperationIdempotencyAtMostOnce,
		}},
		OperationPolicies: []RuntimeOperationPolicyFact{{
			ID: "recipe-test-policy", OwnerModuleID: RuntimeModuleShell,
			OperationKind: RuntimeBlockKindManagedValidationSession,
			EffectScope:   RuntimeEffectEphemeralSession, IdempotencyClass: RuntimeOperationIdempotencyAtMostOnce,
		}},
		ObservedRevision: "shell-revision",
	}
	catalog.SnapshotID = StableRuntimeOperationAdmissibilitySnapshotID(catalog)
	manifest := RuntimeSemanticPlanManifest{
		SchemaVersion: RuntimeSemanticPlanManifestSchemaCurrent,
		WorkspaceID:   "ws-1", RunID: "run-1", DefinitionRevision: "definition-1", DefinitionSeedHash: "seed-1",
		OperationContractRevision: RuntimeOperationContractRevision(),
		CoverageItems:             []RuntimeCoverageItem{{ID: "cwi-1", SliceID: "slice-1", SourceScope: "dodItem", SourceID: "dod-1", TargetText: "works", Order: 1}},
		AllowedOwnerModuleIDs:     []string{RuntimeModuleShell},
		AllowedOperationKinds:     []string{RuntimeBlockKindManagedValidationSession},
		AllowedTargetPolicies:     []RuntimeOperationTargetPolicy{RuntimeOperationTargetPolicyExistingOwnerScope},
		OwnerCatalogs:             []RuntimeOperationAdmissibility{catalog},
	}
	focus := RuntimeDefinitionFocus{
		ID: "validation-focus", AssessmentScope: "dodItem", AssessmentID: "dod-1", AssessmentText: "works",
		CoverageWorkItemIDs:    []common.CoverageWorkItemID{"cwi-1"},
		RequiredEvidenceKinds:  []string{EvidenceKindValidation},
		AcceptedStepKinds:      []string{RuntimeBlockKindManagedValidationSession},
		EvidenceDeclarationRef: CanonicalRuntimeDefinitionEvidenceDeclarationRef("dodItem", "dod-1"), ValidationRecipeID: "recipe/test", RequiredCheckRefs: []string{"check/test"},
	}
	requirements, err := CompileRuntimeValidationProofRequirements(manifest.DefinitionRevision, manifest.CoverageItems, []RuntimeDefinitionFocus{focus})
	if err != nil || len(requirements) != 1 {
		t.Fatalf("compile exact validation requirement: requirements=%+v err=%v", requirements, err)
	}
	requirement := requirements[0]
	attestations := make([]RuntimeValidationCheckAttestationBinding, 0, len(requirement.RequiredCheckRefs))
	for index, checkRef := range requirement.RequiredCheckRefs {
		attestations = append(attestations, RuntimeValidationCheckAttestationBinding{
			RequiredCheckRef: checkRef, ObservationProtocolRef: "test/owner-native-validation/v1",
			NativeCheckRef: fmt.Sprintf("native-check-%d", index+1),
		})
	}
	binding := RuntimeValidationProofRequirementBinding{
		RequirementHash: requirement.Hash, DefinitionRevision: requirement.DefinitionRevision,
		CoverageWorkItemID: requirement.CoverageWorkItemID, DeclarationRef: requirement.DeclarationRef,
		ValidationRecipeID: requirement.ValidationRecipeID, RequiredCheckRefs: requirement.RequiredCheckRefs,
		CheckAttestations: attestations,
	}
	manifest.OwnerCatalogs[0].ValidationSurfaces[0].CheckRefs = append([]string(nil), requirement.RequiredCheckRefs...)
	manifest.OwnerCatalogs[0].ValidationSurfaces[0].ProofRequirementBindings = []RuntimeValidationProofRequirementBinding{binding}
	manifest.OwnerCatalogs[0].SnapshotID = StableRuntimeOperationAdmissibilitySnapshotID(manifest.OwnerCatalogs[0])
	catalog = manifest.OwnerCatalogs[0]
	manifest.ProofObligations = []RuntimeSemanticProofObligation{{
		CoverageWorkItemID: "cwi-1", DeclarationRef: requirement.DeclarationRef,
		ValidationProofRequirement: &requirement, RequiredEvidenceKinds: []string{EvidenceKindValidation},
	}}
	manifest.Hash = StableRuntimeSemanticPlanManifestHash(manifest)
	proposal := RuntimeSemanticProofProposal{
		CoverageWorkItemID: "cwi-1", OwnerModuleID: RuntimeModuleShell,
		OperationKind: RuntimeBlockKindManagedValidationSession,
		Target: RuntimeOperationTargetAuthorization{
			Policy: RuntimeOperationTargetPolicyExistingOwnerScope, OwnerSelectorRefs: []string{"workspace-validation-target"},
		},
		RequiredEvidenceKinds: []string{EvidenceKindValidation},
		RequiredEffectScopes:  []RuntimeEffectScope{RuntimeEffectEphemeralSession},
		ValidationRecipeID:    "recipe/test", DeclarationRef: requirement.DeclarationRef,
	}
	base := RuntimeSemanticProofFeasibility{
		SchemaVersion: RuntimeSemanticFeasibilitySchemaCurrent,
		ManifestHash:  manifest.Hash, DefinitionSeedHash: manifest.DefinitionSeedHash,
		CoverageWorkItemID: proposal.CoverageWorkItemID, ProposalHash: StableRuntimeSemanticProofProposalHash(proposal),
		OwnerModuleID: proposal.OwnerModuleID, CatalogSnapshotID: catalog.SnapshotID,
		Status: RuntimeSemanticFeasibilityFeasible, ObservedRevision: catalog.ObservedRevision,
		ValidationRecipeID: proposal.ValidationRecipeID, RequiredCheckRefs: append([]string(nil), requirement.RequiredCheckRefs...),
	}
	if err := base.ValidateForProposal(manifest, proposal); err != nil {
		t.Fatal(err)
	}
	selectorEscape := base.Clone()
	selectorEscape.TargetRefs = []string{"outside.go"}
	if err := selectorEscape.ValidateForProposal(manifest, proposal); err == nil || !strings.Contains(err.Error(), "target is outside") {
		t.Fatalf("selector-only target escape error = %v", err)
	}
	forgedCheck := base.Clone()
	forgedCheck.RequiredCheckRefs = []string{"unsealed-check"}
	if err := forgedCheck.ValidateForProposal(manifest, proposal); err == nil || !strings.Contains(err.Error(), "check is outside") {
		t.Fatalf("check substitution error = %v", err)
	}
}

func semanticFeasibilityCommandFixture(t *testing.T) RuntimeSemanticProofFeasibilityRequest {
	t.Helper()
	manifest := RuntimeSemanticPlanManifest{
		SchemaVersion: RuntimeSemanticPlanManifestSchemaCurrent,
		WorkspaceID:   "ws-1", RunID: "run-1", DefinitionRevision: "definition-1", DefinitionSeedHash: "seed-1",
		OperationContractRevision: RuntimeOperationContractRevision(),
		CoverageItems:             []RuntimeCoverageItem{{ID: "cwi-1", SliceID: "slice-1", SourceScope: "dodItem", SourceID: "dod-1", TargetText: "works", Order: 1}},
		AllowedOwnerModuleIDs:     []string{RuntimeModuleFile}, AllowedOperationKinds: []string{StepKindFileWrite},
		AllowedTargetPolicies: []RuntimeOperationTargetPolicy{RuntimeOperationTargetPolicyProspectiveOwnerTarget},
		ProofObligations: []RuntimeSemanticProofObligation{{
			CoverageWorkItemID: "cwi-1", DeclarationRef: "semantic/dod-1",
			RequiredEvidenceKinds: []string{EvidenceKindStateChange},
		}},
	}
	proposal := RuntimeSemanticProofProposal{
		CoverageWorkItemID: "cwi-1", OwnerModuleID: RuntimeModuleFile, OperationKind: StepKindFileWrite,
		Target: RuntimeOperationTargetAuthorization{
			Policy: RuntimeOperationTargetPolicyProspectiveOwnerTarget, OwnerSelectorRefs: []string{"workspace-relative-new-file-target"},
			ProspectiveConstraintRefs: []string{"workspace-relative-path"}, ProspectiveTargetRefs: []string{"new-file.go"},
		},
		RequiredEvidenceKinds: []string{EvidenceKindStateChange}, RequiredEffectScopes: []RuntimeEffectScope{RuntimeEffectWorkspaceDurable}, DeclarationRef: "semantic/dod-1",
	}
	catalog, err := NewRuntimeOperationAdmissibility("semantic-catalog-file", RuntimeModuleFile, []string{StepKindFileWrite}, []string{"main.go"},
		[]string{"workspace-relative-new-file-target"}, []string{"workspace-relative-path"}, "workspace-1")
	if err != nil {
		t.Fatal(err)
	}
	catalog.OperationVariants = []RuntimeOperationAdmissibilityVariant{{
		Kind: StepKindFileWrite,
		AllowedTargetPolicies: []RuntimeOperationTargetPolicy{
			RuntimeOperationTargetPolicyExactTarget,
			RuntimeOperationTargetPolicyExistingOwnerScope,
			RuntimeOperationTargetPolicyProspectiveOwnerTarget,
		},
		SelectorRefs: []string{"workspace-relative-new-file-target"}, ConstraintRefs: []string{"workspace-relative-path"},
	}}
	catalog.SnapshotID = StableRuntimeOperationAdmissibilitySnapshotID(catalog)
	manifest.OwnerCatalogs = []RuntimeOperationAdmissibility{catalog}
	manifest.Hash = StableRuntimeSemanticPlanManifestHash(manifest)
	return RuntimeSemanticProofFeasibilityRequest{
		WorkspaceID: "ws-1", RunID: "run-1", FeasibilityBatchID: "batch-1", WorkspaceDeliverableDirectory: t.TempDir(),
		Manifest: manifest, Proposal: proposal, OwnerCatalog: catalog,
	}
}
