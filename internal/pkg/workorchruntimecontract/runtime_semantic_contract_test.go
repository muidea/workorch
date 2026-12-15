package workorchruntimecontract

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/muidea/workorch/internal/pkg/common"
)

// advanceRuntimeSemanticPlanBatchFixtureState constructs persisted contract
// fixtures. Production transition authority remains private to Orchestrator.
func advanceRuntimeSemanticPlanBatchFixtureState(batch RuntimeSemanticPlanBatch, next RuntimeSemanticPlanBatchState) (RuntimeSemanticPlanBatch, error) {
	batch = batch.Normalized()
	batch.State = next
	batch.Hash = StableRuntimeSemanticPlanBatchHash(batch)
	return batch, nil
}

func semanticDefinitionFocuses(items []RuntimeCoverageItem) []RuntimeDefinitionFocus {
	ret := make([]CoverageFocus, 0, len(items))
	for _, item := range items {
		ret = append(ret, CoverageFocus{
			ID: "definition-focus-" + string(item.ID), SliceID: item.SliceID,
			AssessmentScope: item.SourceScope, AssessmentID: item.SourceID, AssessmentText: item.TargetText,
			CoverageWorkItemIDs:   []common.CoverageWorkItemID{item.ID},
			RequiredEvidenceKinds: []string{EvidenceKindStateChange}, RequireAssessment: true,
			EvidenceDeclarationRef: CanonicalRuntimeDefinitionEvidenceDeclarationRef(item.SourceScope, item.SourceID),
		})
	}
	return CompileRuntimeDefinitionFocuses(ret)
}

func TestRuntimeDefinitionSeedIsStableAndContainsNoProofAuthority(t *testing.T) {
	definition := RuntimeDefinitionContext{StartupInputHash: "startup-input-test",
		Revision: "definition-1", GoalID: "goal-1", GoalDefinition: "deliver",
		DoDID: "dod-1", DoDDefinition: "1. works", CapabilityContract: []string{StepKindFileEdit},
	}
	activation := RuntimeActivationContext{ExecutionContract: RuntimeExecutionContract{
		OperationContractRevision: RuntimeOperationContractRevision(),
		StateChangePolicy:         RuntimeStateChangeAllowedButNotRequired,
	}}
	items := []RuntimeCoverageItem{{ID: "cwi-001", SliceID: "slice-1", SourceScope: "dodItem", SourceID: "dod-001", TargetText: "works", Order: 1}}
	slices := []RuntimeAcceptanceSlice{{ID: "slice-1", CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-001"}}}
	seed, err := CompileRuntimeDefinitionSeed(definition, activation, items, slices)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := CompileRuntimeSemanticPlanManifest("ws-1", "run-1", definition, seed, semanticDefinitionFocuses(items), activation.ExecutionContract, nil); err == nil || !strings.Contains(err.Error(), "no sealed admissibility catalog") {
		t.Fatalf("semantic manifest accepted missing owner catalogs: %v", err)
	}
	if seed.Hash == "" || seed.Hash != StableRuntimeDefinitionSeedHash(seed) || seed.DefinitionRevision != definition.Revision {
		t.Fatalf("seed = %+v", seed)
	}
	permuted, err := CompileRuntimeDefinitionSeed(definition, activation, append([]RuntimeCoverageItem(nil), items...), append([]RuntimeAcceptanceSlice(nil), slices...))
	if err != nil || permuted.Hash != seed.Hash {
		t.Fatalf("permuted seed = %+v err=%v", permuted, err)
	}
	changed := seed.Clone()
	changed.CoverageItems[0].TargetText = "different"
	changed.Hash = StableRuntimeDefinitionSeedHash(changed)
	if changed.Hash == seed.Hash {
		t.Fatal("definition seed hash ignored CWI semantics")
	}
}

func TestRuntimeDefinitionSeedHashKeepsReopenEncodingAndAddsPrerequisiteIdentity(t *testing.T) {
	item := RuntimeCoverageItem{
		ID: "cwi-001", SliceID: "slice-1", SourceScope: "dodItem", SourceID: "dod-001",
		ReopenDependencies: []RuntimeCoverageReopenDependency{{CoverageWorkItemID: "cwi-002", TriggerEvidenceKinds: []string{EvidenceKindStateChange}}},
	}
	base := RuntimeDefinitionSeed{
		SchemaVersion: RuntimeDefinitionSeedSchemaCurrent, DefinitionRevision: "definition-1", PolicyHash: "policy-1",
		CoverageItems: []RuntimeCoverageItem{item, {ID: "cwi-002", SliceID: "slice-1", SourceScope: "dodItem", SourceID: "dod-002"}},
		Slices:        []RuntimeAcceptanceSlice{{ID: "slice-1", CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-001", "cwi-002"}}},
	}
	base.Hash = StableRuntimeDefinitionSeedHash(base)
	withoutNewRelation := base.Clone()
	withoutNewRelation.CoverageItems[0].PrerequisiteCoverageWorkItemIDs = nil
	withoutNewRelation.Hash = StableRuntimeDefinitionSeedHash(withoutNewRelation)
	if withoutNewRelation.Hash != base.Hash {
		t.Fatalf("empty prerequisite relation changed legacy reopen hash: %q != %q", withoutNewRelation.Hash, base.Hash)
	}
	withPrerequisite := base.Clone()
	withPrerequisite.CoverageItems[0].PrerequisiteCoverageWorkItemIDs = []common.CoverageWorkItemID{"cwi-002"}
	withPrerequisite.Hash = StableRuntimeDefinitionSeedHash(withPrerequisite)
	if withPrerequisite.Hash == base.Hash {
		t.Fatal("prerequisite relation was omitted from definition seed hash")
	}
}

func TestCompileRuntimeSemanticPlanManifestUsesOnlySealedCapabilityVocabulary(t *testing.T) {
	definition := RuntimeDefinitionContext{StartupInputHash: "startup-input-test",
		Revision: "definition-1", GoalID: "goal-1", GoalDefinition: "deliver",
		DoDID: "dod-1", DoDDefinition: "works",
		CapabilityContract: []string{StepKindFileWrite, RuntimeBlockKindManagedValidationSession, RuntimeBlockKindDecisionRequest},
	}
	activation := RuntimeActivationContext{ExecutionContract: RuntimeExecutionContract{
		OperationContractRevision: RuntimeOperationContractRevision(),
		StateChangePolicy:         RuntimeStateChangeAllowedButNotRequired,
	}}
	items := []RuntimeCoverageItem{{ID: "cwi-001", SliceID: "slice-1", SourceScope: "dodItem", SourceID: "dod-1", TargetText: "works", Order: 1}}
	slices := []RuntimeAcceptanceSlice{{ID: "slice-1", CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-001"}}}
	seed, err := CompileRuntimeDefinitionSeed(definition, activation, items, slices)
	if err != nil {
		t.Fatal(err)
	}
	catalogs := []RuntimeOperationAdmissibility{
		semanticTestOwnerCatalog("file-catalog", RuntimeModuleFile, []string{StepKindFileWrite}),
		semanticTestOwnerCatalog("shell-catalog", RuntimeModuleShell, []string{RuntimeBlockKindManagedValidationSession}),
	}
	catalogs[1].ValidationRecipes = []RuntimeValidationRecipe{{ID: "recipe/current-validation", Command: "go", Args: []string{"test", "./..."}}}
	catalogs[1].SnapshotID = StableRuntimeOperationAdmissibilitySnapshotID(catalogs[1])
	catalogs[0].SelectorRefs = []string{"file/workspace-relative-create"}
	catalogs[0].ConstraintRefs = []string{"workspace-relative-path"}
	catalogs[0].OperationVariants = []RuntimeOperationAdmissibilityVariant{{
		Kind: StepKindFileWrite,
		AllowedTargetPolicies: []RuntimeOperationTargetPolicy{
			RuntimeOperationTargetPolicyExactTarget,
			RuntimeOperationTargetPolicyExistingOwnerScope,
			RuntimeOperationTargetPolicyProspectiveOwnerTarget,
		},
		SelectorRefs: []string{"file/workspace-relative-create"}, ConstraintRefs: []string{"workspace-relative-path"},
	}}
	catalogs[0].SnapshotID = StableRuntimeOperationAdmissibilitySnapshotID(catalogs[0])
	manifest, err := CompileRuntimeSemanticPlanManifest("ws-1", "run-1", definition, seed, semanticDefinitionFocuses(items), activation.ExecutionContract, catalogs)
	if err != nil {
		t.Fatal(err)
	}
	if manifest.Hash == "" || manifest.DefinitionSeedHash != seed.Hash || len(manifest.AllowedOperationKinds) != 2 ||
		manifest.AllowedOperationKinds[0] != StepKindFileWrite || manifest.AllowedOperationKinds[1] != RuntimeBlockKindManagedValidationSession {
		t.Fatalf("semantic manifest = %+v", manifest)
	}
	if len(manifest.AllowedOwnerModuleIDs) != 2 || manifest.AllowedOwnerModuleIDs[0] != RuntimeModuleFile || manifest.AllowedOwnerModuleIDs[1] != RuntimeModuleShell {
		t.Fatalf("semantic owners = %v", manifest.AllowedOwnerModuleIDs)
	}
	if !containsSemanticTargetPolicy(manifest.AllowedTargetPolicies, RuntimeOperationTargetPolicyProspectiveOwnerTarget) {
		t.Fatalf("file/write did not expose prospective owner target: %v", manifest.AllowedTargetPolicies)
	}
	duplicateOwnerCatalogs := append([]RuntimeOperationAdmissibility(nil), catalogs...)
	duplicateOwnerCatalogs = append(duplicateOwnerCatalogs, semanticTestOwnerCatalog("file-catalog-other-prerequisite", RuntimeModuleFile, []string{StepKindFileWrite}))
	if _, err := CompileRuntimeSemanticPlanManifest("ws-1", "run-1", definition, seed, semanticDefinitionFocuses(items), activation.ExecutionContract, duplicateOwnerCatalogs); err == nil || !strings.Contains(err.Error(), "duplicate owner") {
		t.Fatalf("same-owner semantic catalogs were resolved by order: %v", err)
	}
	withoutApplicableRecipe := append([]RuntimeOperationAdmissibility(nil), catalogs...)
	withoutApplicableRecipe[1].ValidationRecipeRefs = nil
	withoutApplicableRecipe[1].ValidationRecipes = nil
	withoutApplicableRecipe[1].SnapshotID = StableRuntimeOperationAdmissibilitySnapshotID(withoutApplicableRecipe[1])
	manifest, err = CompileRuntimeSemanticPlanManifest("ws-1", "run-1", definition, seed, semanticDefinitionFocuses(items), activation.ExecutionContract, withoutApplicableRecipe)
	if err != nil {
		t.Fatal(err)
	}
	if len(manifest.AllowedOperationKinds) != 1 || manifest.AllowedOperationKinds[0] != StepKindFileWrite ||
		len(manifest.AllowedOwnerModuleIDs) != 1 || manifest.AllowedOwnerModuleIDs[0] != RuntimeModuleFile ||
		len(manifest.OwnerCatalogs) != 1 || manifest.OwnerCatalogs[0].OwnerModuleID != RuntimeModuleFile {
		t.Fatalf("recipe-less managed validation remained provider-selectable: %+v", manifest)
	}

	withoutCreate := definition
	withoutCreate.CapabilityContract = []string{RuntimeBlockKindManagedValidationSession}
	seed, err = CompileRuntimeDefinitionSeed(withoutCreate, activation, items, slices)
	if err != nil {
		t.Fatal(err)
	}
	manifest, err = CompileRuntimeSemanticPlanManifest("ws-1", "run-1", withoutCreate, seed, semanticDefinitionFocuses(items), activation.ExecutionContract, catalogs[1:])
	if err != nil {
		t.Fatal(err)
	}
	if containsSemanticTargetPolicy(manifest.AllowedTargetPolicies, RuntimeOperationTargetPolicyProspectiveOwnerTarget) {
		t.Fatalf("non-create vocabulary exposed prospective target: %v", manifest.AllowedTargetPolicies)
	}
}

func TestCompileRuntimeSemanticPlanManifestOmitsSettledPrerequisiteFromProviderOrder(t *testing.T) {
	definition := RuntimeDefinitionContext{StartupInputHash: "startup-input-test",
		Revision: "definition-1", GoalID: "goal-1", GoalDefinition: "deliver", DoDID: "dod-1", DoDDefinition: "works",
		CapabilityContract: []string{StepKindFileWrite},
	}
	execution := RuntimeExecutionContract{
		OperationContractRevision: RuntimeOperationContractRevision(),
		StateChangePolicy:         RuntimeStateChangeAllowedButNotRequired,
	}
	activation := RuntimeActivationContext{ExecutionContract: execution}
	items := []RuntimeCoverageItem{
		{ID: "cwi-source", SliceID: "slice-1", SourceScope: "deliverable", SourceID: "source", Order: 1},
		{ID: "cwi-dependent", SliceID: "slice-2", SourceScope: "deliverable", SourceID: "dependent", Order: 2, PrerequisiteCoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-source"}},
	}
	slices := []RuntimeAcceptanceSlice{
		{ID: "slice-1", CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-source"}},
		{ID: "slice-2", CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-dependent"}},
	}
	seed, err := CompileRuntimeDefinitionSeed(definition, activation, items, slices)
	if err != nil {
		t.Fatal(err)
	}
	catalog := semanticTestOwnerCatalog("file-catalog", RuntimeModuleFile, []string{StepKindFileWrite})
	manifest, err := CompileRuntimeSemanticPlanManifestForCoverage("ws-1", "run-1", definition, seed, semanticDefinitionFocuses(items), execution, []RuntimeOperationAdmissibility{catalog}, []common.CoverageWorkItemID{"cwi-dependent"})
	if err != nil {
		t.Fatal(err)
	}
	if len(manifest.CoverageItems) != 1 || manifest.CoverageItems[0].ID != "cwi-dependent" || len(manifest.CoverageItems[0].PrerequisiteCoverageWorkItemIDs) != 0 {
		t.Fatalf("eligible manifest retained settled predecessor: %+v", manifest.CoverageItems)
	}
	order := RuntimeSemanticPlanDocument{
		SchemaVersion: RuntimeSemanticPlanDocumentSchemaCurrent, ManifestHash: manifest.Hash, DefinitionSeedHash: manifest.DefinitionSeedHash,
		PlanStep: RuntimeSemanticPlanStepCoverageOrder, CoverageOrder: []common.CoverageWorkItemID{"cwi-dependent"},
	}
	if err := order.ValidateAgainstManifest(manifest); err != nil {
		t.Fatalf("dependent-only coverage order: %v", err)
	}
	if len(seed.CoverageItems[1].PrerequisiteCoverageWorkItemIDs) != 1 {
		t.Fatal("manifest projection mutated complete Definition seed graph")
	}
}

func semanticTestOwnerCatalog(id, owner string, kinds []string) RuntimeOperationAdmissibility {
	catalog := RuntimeOperationAdmissibility{PrerequisiteID: id, OwnerModuleID: owner, OperationKinds: kinds, ObservedRevision: id + "-revision"}
	catalog.SnapshotID = StableRuntimeOperationAdmissibilitySnapshotID(catalog)
	return catalog
}

func containsSemanticTargetPolicy(values []RuntimeOperationTargetPolicy, wanted RuntimeOperationTargetPolicy) bool {
	for _, value := range values {
		if value == wanted {
			return true
		}
	}
	return false
}

func TestRuntimeSemanticDocumentRequiresOneBoundedProofPerEvidenceKind(t *testing.T) {
	manifest := semanticContractTestManifest(t)
	document := RuntimeSemanticPlanDocument{
		SchemaVersion: RuntimeSemanticPlanDocumentSchemaCurrent,
		ManifestHash:  manifest.Hash, DefinitionSeedHash: manifest.DefinitionSeedHash,
		PlanStep: RuntimeSemanticPlanStepProofBatch, BatchID: "batch-1", BatchSequence: 0,
		BatchCoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-001"},
		Proposals:                []RuntimeSemanticProofProposal{semanticContractTestProposal("cwi-001")},
	}
	if err := document.ValidateAgainstManifest(manifest); err != nil {
		t.Fatal(err)
	}
	duplicate := document.Clone()
	duplicate.Proposals = append(duplicate.Proposals, duplicate.Proposals[0])
	if err := duplicate.ValidateAgainstManifest(manifest); err == nil || !strings.Contains(err.Error(), "duplicates proof kind") {
		t.Fatalf("duplicate proposal error = %v", err)
	}
	missing := document.Clone()
	missing.Proposals = nil
	if err := missing.ValidateAgainstManifest(manifest); err == nil || !strings.Contains(err.Error(), "does not cover") {
		t.Fatalf("missing proposal error = %v", err)
	}
	escaped := document.Clone()
	escaped.Proposals[0].Target.OwnerSelectorRefs = []string{"file/unsealed-selector"}
	if err := escaped.ValidateAgainstManifest(manifest); err == nil || !strings.Contains(err.Error(), "target.ownerSelectorRefs") {
		t.Fatalf("proposal escaped the sealed owner vocabulary: %v", err)
	}
	emptyInventory := manifest.Clone()
	emptyInventory.OwnerCatalogs[0].TargetRefs = nil
	emptyInventory.OwnerCatalogs[0].SnapshotID = StableRuntimeOperationAdmissibilitySnapshotID(emptyInventory.OwnerCatalogs[0])
	emptyInventory.Hash = StableRuntimeSemanticPlanManifestHash(emptyInventory)
	emptyDocument := document.Clone()
	emptyDocument.ManifestHash = emptyInventory.Hash
	if err := emptyDocument.ValidateAgainstManifest(emptyInventory); err != nil {
		t.Fatalf("prospective target must be admitted by sealed selector/constraint before owner feasibility: %v", err)
	}
}

func TestRuntimeSemanticDocumentAllowsIndependentProofsForOneCWI(t *testing.T) {
	manifest, document, _, _ := semanticIndependentProofSetFixture(t)
	if err := document.ValidateAgainstManifest(manifest); err != nil {
		t.Fatalf("independent state-change and validation proofs for one CWI must be valid: %v", err)
	}
}

func TestRuntimeSemanticDocumentRejectsValidationOnOwnerWithoutRecipe(t *testing.T) {
	manifest := semanticContractTestManifest(t)
	gitCatalog := semanticTestOwnerCatalog("semantic-git-catalog", RuntimeModuleGit, []string{StepKindGitWrite})
	gitCatalog.SelectorRefs = []string{"workspace-repository"}
	gitCatalog.OperationVariants = []RuntimeOperationAdmissibilityVariant{{
		Kind: StepKindGitWrite, VariantID: "commit",
		AllowedTargetPolicies: []RuntimeOperationTargetPolicy{RuntimeOperationTargetPolicyExactTarget, RuntimeOperationTargetPolicyExistingOwnerScope},
		SelectorRefs:          []string{"workspace-repository"},
	}}
	gitCatalog.SnapshotID = StableRuntimeOperationAdmissibilitySnapshotID(gitCatalog)
	manifest.AllowedOwnerModuleIDs = append(manifest.AllowedOwnerModuleIDs, RuntimeModuleGit)
	manifest.AllowedOperationKinds = append(manifest.AllowedOperationKinds, StepKindGitWrite)
	manifest.AllowedTargetPolicies = append(manifest.AllowedTargetPolicies, RuntimeOperationTargetPolicyExistingOwnerScope)
	manifest.OwnerCatalogs = append(manifest.OwnerCatalogs, gitCatalog)
	manifest.CoverageItems = append(manifest.CoverageItems, RuntimeCoverageItem{ID: "cwi-002", SliceID: "slice-1", SourceScope: "dodItem", SourceID: "dod-002", TargetText: "commit", Order: 2})
	manifest = sealSemanticTestManifest(t, manifest)
	proposal := RuntimeSemanticProofProposal{
		CoverageWorkItemID: "cwi-002", OwnerModuleID: RuntimeModuleGit, OperationKind: StepKindGitWrite, OperationVariantID: "commit",
		Target:                RuntimeOperationTargetAuthorization{Policy: RuntimeOperationTargetPolicyExistingOwnerScope, OwnerSelectorRefs: []string{"workspace-repository"}},
		RequiredEvidenceKinds: []string{EvidenceKindValidation}, RequiredEffectScopes: []RuntimeEffectScope{RuntimeEffectEphemeralSession},
		ValidationRecipeID: "software-dev-validation-evidence", DeclarationRef: "dod-002",
	}
	document := RuntimeSemanticPlanDocument{SchemaVersion: RuntimeSemanticPlanDocumentSchemaCurrent, ManifestHash: manifest.Hash, DefinitionSeedHash: manifest.DefinitionSeedHash, PlanStep: RuntimeSemanticPlanStepProofBatch, BatchID: "batch-1", BatchCoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-002"}, Proposals: []RuntimeSemanticProofProposal{proposal}}
	if err := document.ValidateAgainstManifest(manifest); err == nil || !strings.Contains(err.Error(), "operationKind") {
		t.Fatalf("validation proposal for recipe-less owner error = %v", err)
	}
}

func TestRuntimeSemanticProposalRejectsDurableValidationEffect(t *testing.T) {
	proposal := semanticContractTestProposal("cwi-001")
	proposal.RequiredEvidenceKinds = []string{EvidenceKindValidation}
	proposal.RequiredEffectScopes = []RuntimeEffectScope{RuntimeEffectWorkspaceDurable}
	proposal.ValidationRecipeID = "recipe/validation"
	if err := proposal.Validate(); err == nil || !strings.Contains(err.Error(), "requiredEffectScopes") {
		t.Fatalf("durable validation effect error = %v", err)
	}
}

func TestRuntimeSemanticProposalRejectsShellCommandAsValidationProof(t *testing.T) {
	proposal := semanticContractTestProposal("cwi-001")
	proposal.OwnerModuleID = RuntimeModuleShell
	proposal.OperationKind = StepKindShellCommand
	proposal.RequiredEvidenceKinds = []string{EvidenceKindValidation}
	proposal.RequiredEffectScopes = []RuntimeEffectScope{RuntimeEffectEphemeralSession}
	proposal.ValidationRecipeID = "recipe/validation"
	if err := proposal.Validate(); err == nil || !strings.Contains(err.Error(), "operationKind") {
		t.Fatalf("shell command validation proof error = %v", err)
	}
}

func TestRuntimeSemanticPlanCoverageOrderMustRespectDependencies(t *testing.T) {
	manifest := semanticContractTestManifest(t)
	manifest.CoverageItems = []RuntimeCoverageItem{
		{ID: "cwi-001", SliceID: "slice-1", SourceScope: "test", SourceID: "one"},
		{ID: "cwi-002", SliceID: "slice-1", SourceScope: "test", SourceID: "two", PrerequisiteCoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-001"}},
	}
	manifest = sealSemanticTestManifest(t, manifest)
	document := RuntimeSemanticPlanDocument{
		SchemaVersion: RuntimeSemanticPlanDocumentSchemaCurrent, ManifestHash: manifest.Hash, DefinitionSeedHash: manifest.DefinitionSeedHash,
		CoverageOrder: []common.CoverageWorkItemID{"cwi-002", "cwi-001"},
		Proposals:     []RuntimeSemanticProofProposal{semanticContractTestProposal("cwi-001"), semanticContractTestProposal("cwi-002")},
	}
	if err := document.ValidateAgainstManifest(manifest); err == nil {
		t.Fatal("coverage order violating dependency was accepted")
	}
}

func TestRuntimeSemanticPlanDocumentRejectsImplicitProofBatchStep(t *testing.T) {
	manifest := semanticContractTestManifest(t)
	document := RuntimeSemanticPlanDocument{
		SchemaVersion: RuntimeSemanticPlanDocumentSchemaCurrent, ManifestHash: manifest.Hash,
		DefinitionSeedHash: manifest.DefinitionSeedHash,
		BatchID:            "batch-1", BatchSequence: 0, BatchCoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-001"},
		Proposals: []RuntimeSemanticProofProposal{semanticContractTestProposal("cwi-001")},
	}
	if err := document.ValidateAgainstManifest(manifest); err == nil || !strings.Contains(err.Error(), "invalid step") {
		t.Fatalf("implicit proof-batch plan step error = %v", err)
	}
}

func TestRuntimeSemanticPlanBatchDocumentMayCoverOnlyDeclaredBatch(t *testing.T) {
	manifest := semanticContractTestManifest(t)
	manifest.CoverageItems = append(manifest.CoverageItems, RuntimeCoverageItem{ID: "cwi-002", SliceID: "slice-1", SourceScope: "test", SourceID: "two"})
	manifest = sealSemanticTestManifest(t, manifest)
	document := RuntimeSemanticPlanDocument{
		SchemaVersion: RuntimeSemanticPlanDocumentSchemaCurrent, ManifestHash: manifest.Hash, DefinitionSeedHash: manifest.DefinitionSeedHash,
		PlanStep: RuntimeSemanticPlanStepProofBatch,
		BatchID:  "batch-1", BatchSequence: 0, BatchCoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-001"},
		Proposals: []RuntimeSemanticProofProposal{semanticContractTestProposal("cwi-001")},
	}
	if err := document.ValidateAgainstManifest(manifest); err != nil {
		t.Fatalf("partial batch document rejected: %v", err)
	}
}

func TestRuntimeSemanticCoverageOrderStepHasNoProofProposals(t *testing.T) {
	manifest := semanticContractTestManifest(t)
	document := RuntimeSemanticPlanDocument{
		SchemaVersion: RuntimeSemanticPlanDocumentSchemaCurrent, ManifestHash: manifest.Hash, DefinitionSeedHash: manifest.DefinitionSeedHash,
		PlanStep: RuntimeSemanticPlanStepCoverageOrder, CoverageOrder: []common.CoverageWorkItemID{"cwi-001"},
	}
	if err := document.ValidateAgainstManifest(manifest); err != nil {
		t.Fatalf("coverage-order step rejected: %v", err)
	}
}

func TestRuntimeSemanticFeasibilityRetainsOwnerDiagnosticWithoutSelectingAction(t *testing.T) {
	manifest := semanticContractTestManifest(t)
	proposal := semanticContractTestProposal("cwi-001")
	fact := RuntimeSemanticProofFeasibility{
		SchemaVersion: RuntimeSemanticFeasibilitySchemaCurrent,
		ManifestHash:  manifest.Hash, DefinitionSeedHash: manifest.DefinitionSeedHash,
		CoverageWorkItemID: proposal.CoverageWorkItemID, ProposalHash: StableRuntimeSemanticProofProposalHash(proposal),
		OwnerModuleID: proposal.OwnerModuleID, CatalogSnapshotID: manifest.OwnerCatalogs[0].SnapshotID, Status: RuntimeSemanticFeasibilityInfeasible, ObservedRevision: "workspace-1",
		OriginalDiagnostic: &RuntimeOriginalDiagnostic{
			SchemaVersion: RuntimeOriginalDiagnosticSchemaCurrent, OwnerModuleID: RuntimeModuleFile,
			OriginalClass: "feasibility", OriginalCode: "target_outside_scope", OriginalMessage: "outside workspace",
			Signature: "file/target-outside-scope", TargetRefs: []string{"main.go"},
		},
	}
	if err := fact.ValidateForProposal(manifest, proposal); err != nil {
		t.Fatal(err)
	}
	cloned := fact.Clone()
	if cloned.OriginalDiagnostic == nil || cloned.OriginalDiagnostic.OriginalMessage != "outside workspace" {
		t.Fatalf("cloned feasibility = %+v", cloned)
	}
	feasible := fact.Clone()
	feasible.Status = RuntimeSemanticFeasibilityFeasible
	if err := feasible.ValidateForProposal(manifest, proposal); err == nil {
		t.Fatal("feasible observation retained a failure diagnostic")
	}
}

func TestRuntimeSemanticPlanningLedgerRequiredShapeIsStrict(t *testing.T) {
	manifest := semanticContractTestManifest(t)
	seed := RuntimeDefinitionSeed{
		SchemaVersion: RuntimeDefinitionSeedSchemaCurrent, DefinitionRevision: manifest.DefinitionRevision,
		PolicyHash: "policy-1", CoverageItems: manifest.CoverageItems,
		Slices: []RuntimeAcceptanceSlice{{ID: "slice-1", CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-001"}}},
	}
	seed.Hash = StableRuntimeDefinitionSeedHash(seed)
	ledger, err := NewRuntimeSemanticPlanningLedger(seed)
	if err != nil {
		t.Fatal(err)
	}
	if err := ledger.Validate(); err != nil {
		t.Fatal(err)
	}
	invalid := ledger.Clone()
	invalid.Manifest = &manifest
	if err := invalid.Validate(); err == nil {
		t.Fatal("required ledger accepted downstream manifest")
	}
}

func TestRuntimeSemanticPlanningFailedValidatesActiveBatchFeasibilityLineage(t *testing.T) {
	manifest := semanticContractTestManifest(t)
	order := RuntimeSemanticPlanDocument{
		SchemaVersion: RuntimeSemanticPlanDocumentSchemaCurrent, ManifestHash: manifest.Hash,
		DefinitionSeedHash: manifest.DefinitionSeedHash, PlanStep: RuntimeSemanticPlanStepCoverageOrder,
		CoverageOrder: []common.CoverageWorkItemID{"cwi-001"},
	}
	proposal := semanticContractTestProposal("cwi-001")
	batch := semanticContractTestPendingBatch(t, manifest, order, 0, "request-1", []common.CoverageWorkItemID{"cwi-001"}, []common.CoverageWorkItemID{"cwi-001"})
	var err error
	batch, err = advanceRuntimeSemanticPlanBatchFixtureState(batch, RuntimeSemanticPlanBatchRequesting)
	if err != nil {
		t.Fatal(err)
	}
	document := RuntimeSemanticPlanDocument{
		SchemaVersion: RuntimeSemanticPlanDocumentSchemaCurrent, ManifestHash: manifest.Hash,
		DefinitionSeedHash: manifest.DefinitionSeedHash, PlanStep: RuntimeSemanticPlanStepProofBatch,
		BatchID: batch.BatchID, BatchSequence: batch.Sequence, BatchCoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-001"},
		Proposals: []RuntimeSemanticProofProposal{proposal},
	}
	if err := document.ValidateAgainstManifest(manifest); err != nil {
		t.Fatal(err)
	}
	batch, err = advanceRuntimeSemanticPlanBatchFixtureState(batch, RuntimeSemanticPlanBatchDocumentComplete)
	if err != nil {
		t.Fatal(err)
	}
	batch.DocumentHash = StableRuntimeSemanticPlanDocumentHash(document)
	batch.Hash = StableRuntimeSemanticPlanBatchHash(batch)
	feasibility := RuntimeSemanticProofFeasibility{
		SchemaVersion: RuntimeSemanticFeasibilitySchemaCurrent, ManifestHash: manifest.Hash,
		DefinitionSeedHash: manifest.DefinitionSeedHash, CoverageWorkItemID: proposal.CoverageWorkItemID,
		ProposalHash: StableRuntimeSemanticProofProposalHash(proposal), OwnerModuleID: proposal.OwnerModuleID,
		CatalogSnapshotID: manifest.OwnerCatalogs[0].SnapshotID, Status: RuntimeSemanticFeasibilityInfeasible, ObservedRevision: "workspace-1",
		OriginalDiagnostic: semanticContractTestDiagnostic(),
	}
	if err := feasibility.ValidateForProposal(manifest, proposal); err != nil {
		t.Fatal(err)
	}
	ledger := RuntimeSemanticPlanningLedger{
		SchemaVersion: RuntimeSemanticPlanningLedgerSchemaCurrent, Phase: RuntimeSemanticPlanningFailed,
		DefinitionSeedHash: manifest.DefinitionSeedHash, Manifest: &manifest, Attempt: 0, StablePrefixHash: "prefix-1", LogicalRequestID: "request-1",
		CoverageOrderDocument: &order, Document: &order, DocumentHash: StableRuntimeSemanticPlanDocumentHash(order), ActiveBatchID: batch.BatchID,
		NextBatchSequence: 1,
		BatchDocuments:    []RuntimeSemanticPlanDocument{document}, Batches: []RuntimeSemanticPlanBatch{batch},
		FeasibilityBatchID: StableRuntimeSemanticFeasibilityBatchID(manifest, document),
		Feasibilities:      []RuntimeSemanticProofFeasibility{feasibility},
		FeasibilitySetHash: StableRuntimeSemanticFeasibilitySetHash([]RuntimeSemanticProofFeasibility{feasibility}),
		Failure:            semanticContractTestDiagnostic(),
	}
	if err := ledger.Validate(); err != nil {
		t.Fatalf("failed active-batch ledger rejected: %v", err)
	}
}

func TestRuntimeSemanticManifestAndProposalHashesCoverAuthorityInputs(t *testing.T) {
	manifest := semanticContractTestManifest(t)
	changedManifest := manifest.Clone()
	changedManifest.AllowedOwnerModuleIDs = append(changedManifest.AllowedOwnerModuleIDs, RuntimeModuleShell)
	changedManifest.Hash = StableRuntimeSemanticPlanManifestHash(changedManifest)
	if changedManifest.Hash == manifest.Hash {
		t.Fatal("semantic manifest hash ignored owner catalog")
	}
	changedCatalog := manifest.Clone()
	changedCatalog.OwnerCatalogs[0].ObservedRevision = "file-revision-2"
	changedCatalog.OwnerCatalogs[0].SnapshotID = StableRuntimeOperationAdmissibilitySnapshotID(changedCatalog.OwnerCatalogs[0])
	changedCatalog.Hash = StableRuntimeSemanticPlanManifestHash(changedCatalog)
	if changedCatalog.Hash == manifest.Hash {
		t.Fatal("semantic manifest hash ignored owner catalog revision")
	}

	proposal := semanticContractTestProposal("cwi-001")
	changedProposal := proposal.Clone()
	changedProposal.Target.ProspectiveConstraintRefs = append(changedProposal.Target.ProspectiveConstraintRefs, "regular-file")
	if StableRuntimeSemanticProofProposalHash(changedProposal) == StableRuntimeSemanticProofProposalHash(proposal) {
		t.Fatal("semantic proposal hash ignored target constraints")
	}
}

func TestRuntimeSemanticProposalRejectsOwnerKindMismatch(t *testing.T) {
	proposal := semanticContractTestProposal("cwi-001")
	proposal.OwnerModuleID = RuntimeModuleShell
	if err := proposal.Validate(); err == nil || !strings.Contains(err.Error(), "does not belong") {
		t.Fatalf("owner-kind mismatch error = %v", err)
	}
}

func TestRuntimeSemanticProposalTargetRefsIncludesProspectiveIdentityForOwnerProbe(t *testing.T) {
	proposal := semanticContractTestProposal("cwi-001")
	proposal.Target = RuntimeOperationTargetAuthorization{
		Policy:                    RuntimeOperationTargetPolicyProspectiveOwnerTarget,
		OwnerSelectorRefs:         []string{"workspace-validation-target"},
		ProspectiveTargetRefs:     []string{"go-test-memory-usage"},
		ProspectiveConstraintRefs: []string{"bounded-timeout"},
	}
	if refs := RuntimeSemanticProposalTargetRefs(proposal); len(refs) != 1 || refs[0] != "go-test-memory-usage" {
		t.Fatalf("prospective target was not preserved for owner feasibility: %+v", refs)
	}
}

func TestRuntimeSemanticCorrectionHashExcludesAuditMessage(t *testing.T) {
	diagnostic := *semanticContractTestDiagnostic()
	violation := RuntimeSemanticContractViolation{Kind: RuntimeSemanticContractViolationCoverageOrderDocument, Path: "$.coverageOrder", RequiredCoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-001"}}
	diagnostic.SemanticViolations = []RuntimeSemanticContractViolation{violation}
	observation := semanticCorrectionObservationForTest(diagnostic)
	base := StableRuntimeSemanticCorrectionObservationHash(observation)
	if base == "" {
		t.Fatal("semantic correction hash is empty")
	}
	changed := diagnostic
	changed.OriginalMessage = "different original diagnostic"
	if StableRuntimeSemanticCorrectionObservationHash(semanticCorrectionObservationForTest(changed)) != base {
		t.Fatal("semantic correction hash depended on excluded audit message")
	}
}

func TestRuntimeSemanticPlanningSealedRequiresCompleteFeasibleOwnerBatch(t *testing.T) {
	manifest := semanticContractTestManifest(t)
	proposal := semanticContractTestProposal("cwi-001")
	order := RuntimeSemanticPlanDocument{
		SchemaVersion: RuntimeSemanticPlanDocumentSchemaCurrent, ManifestHash: manifest.Hash,
		DefinitionSeedHash: manifest.DefinitionSeedHash, PlanStep: RuntimeSemanticPlanStepCoverageOrder,
		CoverageOrder: []common.CoverageWorkItemID{"cwi-001"},
	}
	if err := order.ValidateAgainstManifest(manifest); err != nil {
		t.Fatal(err)
	}
	batch := semanticContractTestPendingBatch(t, manifest, order, 0, "request-1", []common.CoverageWorkItemID{"cwi-001"}, []common.CoverageWorkItemID{"cwi-001"})
	var err error
	for _, next := range []RuntimeSemanticPlanBatchState{
		RuntimeSemanticPlanBatchRequesting,
		RuntimeSemanticPlanBatchDocumentComplete,
	} {
		batch, err = advanceRuntimeSemanticPlanBatchFixtureState(batch, next)
		if err != nil {
			t.Fatal(err)
		}
	}
	document := RuntimeSemanticPlanDocument{
		SchemaVersion: RuntimeSemanticPlanDocumentSchemaCurrent, ManifestHash: manifest.Hash,
		DefinitionSeedHash: manifest.DefinitionSeedHash, PlanStep: RuntimeSemanticPlanStepProofBatch,
		BatchID: batch.BatchID, BatchSequence: batch.Sequence,
		BatchCoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-001"},
		Proposals:                []RuntimeSemanticProofProposal{proposal},
	}
	if err := document.ValidateAgainstManifest(manifest); err != nil {
		t.Fatal(err)
	}
	batch.DocumentHash = StableRuntimeSemanticPlanDocumentHash(document)
	batch.Hash = StableRuntimeSemanticPlanBatchHash(batch)
	for _, next := range []RuntimeSemanticPlanBatchState{
		RuntimeSemanticPlanBatchFeasibilityPending,
		RuntimeSemanticPlanBatchFeasibilityComplete,
		RuntimeSemanticPlanBatchAccepted,
	} {
		batch, err = advanceRuntimeSemanticPlanBatchFixtureState(batch, next)
		if err != nil {
			t.Fatal(err)
		}
	}
	feasibility := RuntimeSemanticProofFeasibility{
		SchemaVersion: RuntimeSemanticFeasibilitySchemaCurrent, ManifestHash: manifest.Hash,
		DefinitionSeedHash: manifest.DefinitionSeedHash, CoverageWorkItemID: proposal.CoverageWorkItemID,
		ProposalHash: StableRuntimeSemanticProofProposalHash(proposal), OwnerModuleID: proposal.OwnerModuleID, CatalogSnapshotID: manifest.OwnerCatalogs[0].SnapshotID,
		Status: RuntimeSemanticFeasibilityFeasible, ObservedRevision: "workspace-1", TargetRefs: RuntimeSemanticProposalTargetRefs(proposal),
	}
	documentHash := StableRuntimeSemanticPlanDocumentHash(document)
	batchID := StableRuntimeSemanticFeasibilityBatchID(manifest, document)
	feasibilityHash := StableRuntimeSemanticFeasibilitySetHash([]RuntimeSemanticProofFeasibility{feasibility})
	orderHash := StableRuntimeSemanticPlanCoverageOrderHash(order)
	merged := document.Clone()
	ledger := RuntimeSemanticPlanningLedger{
		SchemaVersion: RuntimeSemanticPlanningLedgerSchemaCurrent, Phase: RuntimeSemanticPlanningSealed,
		DefinitionSeedHash: manifest.DefinitionSeedHash, Manifest: &manifest, Attempt: 0, StablePrefixHash: "prefix-1", LogicalRequestID: "request-1",
		CoverageOrderDocument: &order, Document: &document, DocumentHash: documentHash, FeasibilityBatchID: batchID,
		Batches: []RuntimeSemanticPlanBatch{batch}, BatchDocuments: []RuntimeSemanticPlanDocument{document},
		CompletedBatchIDs: []string{batch.BatchID}, NextBatchSequence: 1, MergedDocument: &merged, MergedDocumentHash: documentHash,
		Feasibilities: []RuntimeSemanticProofFeasibility{feasibility}, FeasibilitySetHash: feasibilityHash,
		SealedBindingSetHash: "binding-set-1", SealedLineageRefs: []string{manifest.Hash, orderHash, documentHash, batchID, feasibilityHash, "binding-set-1"},
	}
	if err := ledger.Validate(); err != nil {
		t.Fatal(err)
	}
	nonFeasible := ledger.Clone()
	nonFeasible.Feasibilities[0].Status = RuntimeSemanticFeasibilityInfeasible
	nonFeasible.Feasibilities[0].OriginalDiagnostic = semanticContractTestDiagnostic()
	nonFeasible.FeasibilitySetHash = StableRuntimeSemanticFeasibilitySetHash(nonFeasible.Feasibilities)
	if err := nonFeasible.Validate(); err == nil {
		t.Fatalf("non-feasible sealed ledger error = %v", err)
	}
}

func semanticContractTestDiagnostic() *RuntimeOriginalDiagnostic {
	return &RuntimeOriginalDiagnostic{
		SchemaVersion: RuntimeOriginalDiagnosticSchemaCurrent, OwnerModuleID: RuntimeModuleFile,
		OriginalClass: "feasibility", OriginalCode: "target_outside_scope", OriginalMessage: "outside workspace",
		Signature: "file/target-outside-scope",
	}
}

func semanticContractTestManifest(t *testing.T) RuntimeSemanticPlanManifest {
	t.Helper()
	catalog := semanticTestOwnerCatalog("semantic-file-catalog", RuntimeModuleFile, []string{StepKindFileWrite})
	catalog.TargetRefs = []string{"main.go"}
	catalog.SelectorRefs = []string{"file/workspace-relative-create"}
	catalog.ConstraintRefs = []string{"workspace-relative-path"}
	catalog.OperationVariants = []RuntimeOperationAdmissibilityVariant{{
		Kind: StepKindFileWrite,
		AllowedTargetPolicies: []RuntimeOperationTargetPolicy{
			RuntimeOperationTargetPolicyExactTarget,
			RuntimeOperationTargetPolicyExistingOwnerScope,
			RuntimeOperationTargetPolicyProspectiveOwnerTarget,
		},
		SelectorRefs: []string{"file/workspace-relative-create"}, ConstraintRefs: []string{"workspace-relative-path"},
	}}
	catalog.SnapshotID = StableRuntimeOperationAdmissibilitySnapshotID(catalog)
	manifest := RuntimeSemanticPlanManifest{
		SchemaVersion: RuntimeSemanticPlanManifestSchemaCurrent,
		WorkspaceID:   "ws-1", RunID: "run-1", DefinitionRevision: "definition-1", DefinitionSeedHash: "seed-1",
		OperationContractRevision: RuntimeOperationContractRevision(),
		CoverageItems:             []RuntimeCoverageItem{{ID: "cwi-001", SliceID: "slice-1", SourceScope: "dodItem", SourceID: "dod-001", TargetText: "works", Order: 1}},
		AllowedOwnerModuleIDs:     []string{RuntimeModuleFile}, AllowedOperationKinds: []string{StepKindFileWrite},
		AllowedTargetPolicies: []RuntimeOperationTargetPolicy{RuntimeOperationTargetPolicyProspectiveOwnerTarget},
		ProofObligations: []RuntimeSemanticProofObligation{{
			CoverageWorkItemID: "cwi-001", DeclarationRef: semanticTestDeclarationRef("cwi-001"),
			RequiredEvidenceKinds: []string{EvidenceKindStateChange},
		}},
		OwnerCatalogs: []RuntimeOperationAdmissibility{catalog},
	}
	manifest.Hash = StableRuntimeSemanticPlanManifestHash(manifest)
	if err := manifest.Validate(); err != nil {
		t.Fatal(err)
	}
	return manifest
}

func sealSemanticTestManifestWithSource(t *testing.T, manifest RuntimeSemanticPlanManifest, source CoverageFocus) RuntimeSemanticPlanManifest {
	t.Helper()
	manifest = manifest.Normalized()
	if source.EvidenceDeclarationRef == "" && len(source.CoverageWorkItemIDs) == 1 {
		source.EvidenceDeclarationRef = semanticTestDeclarationRef(source.CoverageWorkItemIDs[0])
	}
	if len(source.CoverageWorkItemIDs) == 1 {
		if item, found := runtimeCoverageItemForID(manifest.CoverageItems, source.CoverageWorkItemIDs[0]); found {
			source.SliceID = item.SliceID
			source.AssessmentScope = item.SourceScope
			source.AssessmentID = item.SourceID
			source.AssessmentText = item.TargetText
		}
	}
	for index := range manifest.OwnerCatalogs {
		manifest.OwnerCatalogs[index].SnapshotID = StableRuntimeOperationAdmissibilitySnapshotID(manifest.OwnerCatalogs[index])
	}
	manifest = manifest.Normalized()
	obligations, err := compileRuntimeSemanticProofObligations(manifest.DefinitionRevision, CompileRuntimeDefinitionFocuses([]CoverageFocus{source}), manifest.CoverageItems, manifest.OwnerCatalogs)
	if err != nil {
		t.Fatalf("compile semantic test obligations: %v", err)
	}
	manifest.ProofObligations = obligations
	return sealSemanticTestManifest(t, manifest)
}

// sealSemanticTestManifest recreates the immutable catalog and manifest
// identities after a test intentionally changes its fixture facts.
func sealSemanticTestManifest(t *testing.T, manifest RuntimeSemanticPlanManifest) RuntimeSemanticPlanManifest {
	t.Helper()
	manifest = manifest.Normalized()
	for index := range manifest.OwnerCatalogs {
		manifest.OwnerCatalogs[index].SnapshotID = StableRuntimeOperationAdmissibilitySnapshotID(manifest.OwnerCatalogs[index])
	}
	manifest = manifest.Normalized()
	byCoverage := make(map[common.CoverageWorkItemID]RuntimeSemanticProofObligation, len(manifest.ProofObligations))
	for _, obligation := range manifest.ProofObligations {
		byCoverage[obligation.CoverageWorkItemID] = obligation
	}
	manifest.ProofObligations = nil
	for _, item := range manifest.CoverageItems {
		obligation, found := byCoverage[item.ID]
		if !found {
			obligation = RuntimeSemanticProofObligation{
				CoverageWorkItemID: item.ID, DeclarationRef: semanticTestDeclarationRef(item.ID),
				RequiredEvidenceKinds: []string{EvidenceKindStateChange},
			}
		} else if obligation.DeclarationRef == "" {
			obligation.DeclarationRef = semanticTestDeclarationRef(item.ID)
		}
		manifest.ProofObligations = append(manifest.ProofObligations, obligation)
	}
	manifest.OwnerFactDependencyCatalogs = nil
	sealedOwners := make(map[string]struct{}, len(manifest.OwnerCatalogs))
	for _, catalog := range manifest.OwnerCatalogs {
		sealedOwners[catalog.OwnerModuleID] = struct{}{}
	}
	dependencyOwners := make(map[string]struct{})
	for _, obligation := range manifest.ProofObligations {
		if obligation.OwnerFactAcquisition == nil || obligation.OwnerFactAcquisition.ProspectiveSatisfactionContractRef == "" {
			continue
		}
		owner := obligation.OwnerFactAcquisition.Requirement.OwnerModuleID
		if _, selectable := sealedOwners[owner]; selectable {
			continue
		}
		if _, duplicate := dependencyOwners[owner]; duplicate {
			continue
		}
		for _, catalog := range manifest.OwnerCatalogs {
			if catalog.OwnerModuleID == owner {
				manifest.OwnerFactDependencyCatalogs = append(manifest.OwnerFactDependencyCatalogs, catalog)
				dependencyOwners[owner] = struct{}{}
				break
			}
		}
	}
	manifest = manifest.Normalized()
	manifest.Hash = StableRuntimeSemanticPlanManifestHash(manifest)
	if err := manifest.Validate(); err != nil {
		t.Fatalf("seal semantic test manifest: %v", err)
	}
	return manifest
}

func semanticContractTestProposal(id common.CoverageWorkItemID) RuntimeSemanticProofProposal {
	return RuntimeSemanticProofProposal{
		CoverageWorkItemID: id, OwnerModuleID: RuntimeModuleFile, OperationKind: StepKindFileWrite,
		Target: RuntimeOperationTargetAuthorization{
			Policy:                    RuntimeOperationTargetPolicyProspectiveOwnerTarget,
			OwnerSelectorRefs:         []string{"file/workspace-relative-create"},
			ProspectiveConstraintRefs: []string{"workspace-relative-path"}, ProspectiveTargetRefs: []string{"new-file.go"},
		},
		RequiredEvidenceKinds: []string{EvidenceKindStateChange}, RequiredEffectScopes: []RuntimeEffectScope{RuntimeEffectWorkspaceDurable},
		DeclarationRef: semanticTestDeclarationRef(id),
	}
}

func TestRuntimeSemanticProofProposalRejectsProviderAuthoredCheckAuthority(t *testing.T) {
	proposal := semanticContractTestProposal("cwi-provider-check")
	if err := proposal.Validate(); err != nil {
		t.Fatalf("valid proposal: %v", err)
	}
	forged := proposal
	forged.RequiredCheckRefs = []string{"workorch-cwi-check-provider-forged"}
	err := forged.Validate()
	constraint, ok := err.(*RuntimeSemanticProposalConstraintError)
	if !ok || constraint.Field != "requiredCheckRefs" || constraint.Rule != RuntimeSemanticConstraintRelational {
		t.Fatalf("provider-authored check error = %#v", err)
	}
	if StableRuntimeSemanticProofProposalHash(forged) == StableRuntimeSemanticProofProposalHash(proposal) {
		t.Fatal("provider-authored checks were omitted from proposal identity")
	}
}

func TestRuntimeSemanticManifestReverseValidatesImmutableDefinitionAndRawCatalogs(t *testing.T) {
	manifest, _, _, source := semanticIndependentProofSetFixture(t)
	item := manifest.CoverageItems[0]
	seed := RuntimeDefinitionSeed{
		SchemaVersion: RuntimeDefinitionSeedSchemaCurrent, DefinitionRevision: manifest.DefinitionRevision,
		PolicyHash: "policy/reverse-validation", CoverageItems: append([]RuntimeCoverageItem(nil), manifest.CoverageItems...),
		Slices: []RuntimeAcceptanceSlice{{ID: item.SliceID, CoverageWorkItemIDs: []common.CoverageWorkItemID{item.ID}}},
	}.Normalized()
	seed.Hash = StableRuntimeDefinitionSeedHash(seed)
	manifest.DefinitionSeedHash = seed.Hash
	manifest.Hash = StableRuntimeSemanticPlanManifestHash(manifest)
	source.SliceID = item.SliceID
	source.AssessmentScope = item.SourceScope
	source.AssessmentID = item.SourceID
	source.AssessmentText = item.TargetText
	definitionFocuses := CompileRuntimeDefinitionFocuses([]CoverageFocus{source})
	if err := ValidateRuntimeSemanticPlanManifestAgainstDefinition(manifest, seed, definitionFocuses); err != nil {
		t.Fatalf("production-shaped manifest failed immutable Definition reverse validation: %v", err)
	}
	driftedManifestBody := manifest.Clone()
	driftedManifestBody.CoverageItems[0].Order++
	driftedManifestBody.Hash = StableRuntimeSemanticPlanManifestHash(driftedManifestBody)
	if err := ValidateRuntimeSemanticPlanManifestAgainstDefinition(driftedManifestBody, seed, definitionFocuses); err == nil || !strings.Contains(err.Error(), "Definition seed body") {
		t.Fatalf("Definition seed body drift error = %v", err)
	}
	driftedSeed := seed.Clone()
	driftedSeed.PolicyHash = "policy/reverse-validation-drifted"
	driftedSeed.Hash = StableRuntimeDefinitionSeedHash(driftedSeed)
	if err := ValidateRuntimeSemanticPlanManifestAgainstDefinition(manifest, driftedSeed, definitionFocuses); err == nil || !strings.Contains(err.Error(), "Definition seed identity") {
		t.Fatalf("Definition seed identity drift error = %v", err)
	}
	driftedSource := definitionFocuses[0].Clone()
	driftedSource.EvidenceDeclarationRef = "semantic-plan/dod-other"
	if err := ValidateRuntimeSemanticPlanManifestAgainstDefinition(manifest, seed, []RuntimeDefinitionFocus{driftedSource}); err == nil {
		t.Fatalf("Definition declaration drift error = %v", err)
	}

	duplicateSurface := manifest.Clone()
	for index := range duplicateSurface.OwnerCatalogs {
		if duplicateSurface.OwnerCatalogs[index].OwnerModuleID != RuntimeModuleShell {
			continue
		}
		catalog := duplicateSurface.OwnerCatalogs[index].Normalized()
		catalog.ValidationSurfaces = append(catalog.ValidationSurfaces, catalog.ValidationSurfaces[0].Clone())
		catalog.SnapshotID = StableRuntimeOperationAdmissibilitySnapshotID(catalog)
		duplicateSurface.OwnerCatalogs[index] = catalog
	}
	duplicateSurface.Hash = StableRuntimeSemanticPlanManifestHash(duplicateSurface)
	if err := duplicateSurface.Validate(); err == nil || !strings.Contains(err.Error(), "duplicates validation surface") {
		t.Fatalf("duplicate persisted semantic surface error = %v", err)
	}
}

func semanticTestDeclarationRef(id common.CoverageWorkItemID) string {
	return CanonicalRuntimeDefinitionEvidenceDeclarationRef("dodItem", strings.Replace(string(id), "cwi-", "dod-", 1))
}

func TestRuntimeSemanticManifestHashBindsOwnerFactValidationRequirement(t *testing.T) {
	manifest, _, _ := semanticMissingOwnerFactAcquisitionFixture(t)
	if len(manifest.ProofObligations) != 1 || len(manifest.ProofObligations[0].RequiredOwnerFacts) != 1 {
		t.Fatalf("owner-fact manifest fixture = %+v", manifest.ProofObligations)
	}
	changed := manifest.Clone()
	const drifted = "runtime-validation-proof-requirement-drifted"
	changed.ProofObligations[0].RequiredOwnerFacts[0].ValidationProofRequirementHash = drifted
	changed.ProofObligations[0].OwnerFactConvergences[0].Requirement.ValidationProofRequirementHash = drifted
	if changed.ProofObligations[0].OwnerFactAcquisition != nil {
		changed.ProofObligations[0].OwnerFactAcquisition.Requirement.ValidationProofRequirementHash = drifted
	}
	if StableRuntimeSemanticPlanManifestHash(changed) == manifest.Hash {
		t.Fatal("semantic manifest hash ignored owner-fact validation requirement")
	}
	changed.Hash = manifest.Hash
	if err := changed.Validate(); err == nil {
		t.Fatalf("stale semantic manifest hash accepted owner-fact requirement drift: %v", err)
	}
}

// semanticSealedLedgerFixture is intentionally assembled through the same
// pure batch transitions used by the Orchestrator.  History tests therefore
// exercise the real sealed-generation shape instead of a permissive partial
// DTO that could hide a missing lineage invariant.
func semanticSealedLedgerFixture(t *testing.T) RuntimeSemanticPlanningLedger {
	ledger, _ := semanticSealedLedgerAndSeedFixture(t)
	return ledger
}

func semanticSealedLedgerAndSeedFixture(t *testing.T) (RuntimeSemanticPlanningLedger, RuntimeDefinitionSeed) {
	t.Helper()
	definition := RuntimeDefinitionContext{StartupInputHash: "startup-input-test",
		Revision: "definition-history", GoalID: "goal-history", GoalDefinition: "deliver",
		DoDID: "dod-history", DoDDefinition: "works", CapabilityContract: []string{StepKindFileWrite},
	}
	activation := RuntimeActivationContext{ExecutionContract: RuntimeExecutionContract{
		OperationContractRevision: RuntimeOperationContractRevision(),
		StateChangePolicy:         RuntimeStateChangeAllowedButNotRequired,
	}}
	items := []RuntimeCoverageItem{{ID: "cwi-history", SliceID: "slice-history", SourceScope: "dodItem", SourceID: "dod-history", TargetText: "works", Order: 1}}
	slices := []RuntimeAcceptanceSlice{{ID: "slice-history", CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-history"}}}
	seed, err := CompileRuntimeDefinitionSeed(definition, activation, items, slices)
	if err != nil {
		t.Fatal(err)
	}
	catalog := semanticTestOwnerCatalog("semantic-history-catalog", RuntimeModuleFile, []string{StepKindFileWrite})
	catalog.TargetRefs = []string{"main.go"}
	catalog.SnapshotID = StableRuntimeOperationAdmissibilitySnapshotID(catalog)
	manifest, err := CompileRuntimeSemanticPlanManifest("ws-history", "run-history", definition, seed, semanticDefinitionFocuses(items), activation.ExecutionContract, []RuntimeOperationAdmissibility{catalog})
	if err != nil {
		t.Fatal(err)
	}
	proposal := RuntimeSemanticProofProposal{
		CoverageWorkItemID: "cwi-history", OwnerModuleID: RuntimeModuleFile, OperationKind: StepKindFileWrite,
		Target:                RuntimeOperationTargetAuthorization{Policy: RuntimeOperationTargetPolicyExactTarget, ExactTargetRefs: []string{"main.go"}},
		RequiredEvidenceKinds: []string{EvidenceKindStateChange}, RequiredEffectScopes: []RuntimeEffectScope{RuntimeEffectWorkspaceDurable},
		DeclarationRef: RuntimeSemanticCurrentDeclarationRef(manifest.ProofObligations[0]),
	}
	order := RuntimeSemanticPlanDocument{
		SchemaVersion: RuntimeSemanticPlanDocumentSchemaCurrent, ManifestHash: manifest.Hash, DefinitionSeedHash: manifest.DefinitionSeedHash,
		PlanStep: RuntimeSemanticPlanStepCoverageOrder, CoverageOrder: []common.CoverageWorkItemID{"cwi-history"},
	}
	if err := order.ValidateAgainstManifest(manifest); err != nil {
		t.Fatal(err)
	}
	batch := semanticContractTestPendingBatch(t, manifest, order, 0, "semantic-history-request", []common.CoverageWorkItemID{"cwi-history"}, []common.CoverageWorkItemID{"cwi-history"})
	if batch, err = advanceRuntimeSemanticPlanBatchFixtureState(batch, RuntimeSemanticPlanBatchRequesting); err != nil {
		t.Fatal(err)
	}
	document := RuntimeSemanticPlanDocument{
		SchemaVersion: RuntimeSemanticPlanDocumentSchemaCurrent, ManifestHash: manifest.Hash, DefinitionSeedHash: manifest.DefinitionSeedHash,
		PlanStep: RuntimeSemanticPlanStepProofBatch, BatchID: batch.BatchID, BatchSequence: batch.Sequence,
		BatchCoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-history"}, Proposals: []RuntimeSemanticProofProposal{proposal},
	}
	if err := document.ValidateAgainstManifest(manifest); err != nil {
		t.Fatal(err)
	}
	batch.DocumentHash = StableRuntimeSemanticPlanDocumentHash(document)
	batch.Hash = StableRuntimeSemanticPlanBatchHash(batch)
	for _, next := range []RuntimeSemanticPlanBatchState{
		RuntimeSemanticPlanBatchDocumentComplete,
		RuntimeSemanticPlanBatchFeasibilityPending,
		RuntimeSemanticPlanBatchFeasibilityComplete,
		RuntimeSemanticPlanBatchAccepted,
	} {
		batch, err = advanceRuntimeSemanticPlanBatchFixtureState(batch, next)
		if err != nil {
			t.Fatal(err)
		}
	}
	feasibility := RuntimeSemanticProofFeasibility{
		SchemaVersion: RuntimeSemanticFeasibilitySchemaCurrent, ManifestHash: manifest.Hash, DefinitionSeedHash: manifest.DefinitionSeedHash,
		CoverageWorkItemID: proposal.CoverageWorkItemID, ProposalHash: StableRuntimeSemanticProofProposalHash(proposal), OwnerModuleID: proposal.OwnerModuleID,
		CatalogSnapshotID: catalog.SnapshotID, Status: RuntimeSemanticFeasibilityFeasible, ObservedRevision: catalog.ObservedRevision, TargetRefs: []string{"main.go"},
	}
	feasibilityHash := StableRuntimeSemanticFeasibilitySetHash([]RuntimeSemanticProofFeasibility{feasibility})
	documentHash := StableRuntimeSemanticPlanDocumentHash(document)
	batchID := StableRuntimeSemanticFeasibilityBatchID(manifest, document)
	orderHash := StableRuntimeSemanticPlanCoverageOrderHash(order)
	merged := document.Clone()
	ledger := RuntimeSemanticPlanningLedger{
		SchemaVersion: RuntimeSemanticPlanningLedgerSchemaCurrent, Phase: RuntimeSemanticPlanningSealed, DefinitionSeedHash: seed.Hash,
		Manifest: &manifest, StablePrefixHash: "semantic-history-prefix", LogicalRequestID: "semantic-history-request",
		CoverageOrderDocument: &order, Document: &document, DocumentHash: documentHash,
		Batches: []RuntimeSemanticPlanBatch{batch}, ActiveBatchID: "", NextBatchSequence: 1,
		CompletedBatchIDs: []string{batch.BatchID}, BatchDocuments: []RuntimeSemanticPlanDocument{document},
		MergedDocument: &merged, MergedDocumentHash: documentHash, FeasibilityBatchID: batchID,
		Feasibilities: []RuntimeSemanticProofFeasibility{feasibility}, FeasibilitySetHash: feasibilityHash,
		SealedBindingSetHash: "binding-history", SealedLineageRefs: []string{manifest.Hash, orderHash, documentHash, batchID, feasibilityHash, "binding-history"},
	}
	if err := ledger.Validate(); err != nil {
		t.Fatalf("sealed semantic fixture invalid: %v", err)
	}
	return ledger, seed
}

// semanticContractTestPendingBatch builds persisted-shape fixture data only.
// Production initialization belongs to the Orchestrator-private semanticplan
// compiler and reducer; contract tests must not restore shared transition
// authority merely to assemble a ledger fixture.
func semanticContractTestPendingBatch(
	t testing.TB,
	manifest RuntimeSemanticPlanManifest,
	order RuntimeSemanticPlanDocument,
	sequence int,
	logicalRequestID string,
	selectedIDs []common.CoverageWorkItemID,
	pendingBefore []common.CoverageWorkItemID,
) RuntimeSemanticPlanBatch {
	t.Helper()
	selected := make(map[common.CoverageWorkItemID]struct{}, len(selectedIDs))
	for _, id := range selectedIDs {
		selected[id] = struct{}{}
	}
	pending := make([]common.CoverageWorkItemID, 0, len(pendingBefore))
	for _, id := range pendingBefore {
		if _, chosen := selected[id]; !chosen {
			pending = append(pending, id)
		}
	}
	items := make(map[common.CoverageWorkItemID]RuntimeCoverageItem, len(manifest.CoverageItems))
	for _, item := range manifest.CoverageItems {
		items[item.ID] = item
	}
	orderHash := StableRuntimeSemanticPlanCoverageOrderHash(order)
	batch := RuntimeSemanticPlanBatch{
		BatchID:                    fmt.Sprintf("semantic-batch-%d-%s", sequence, strings.TrimPrefix(orderHash, "runtime-semantic-plan-order-")),
		ManifestHash:               manifest.Hash,
		DefinitionSeedHash:         manifest.DefinitionSeedHash,
		CoverageOrderHash:          orderHash,
		Sequence:                   sequence,
		CoverageWorkItemIDs:        append([]common.CoverageWorkItemID(nil), selectedIDs...),
		PendingCoverageWorkItemIDs: pending,
		RequestLogicalID:           logicalRequestID,
		DependencyBarrierRefs:      runtimeSemanticPendingDependencyBarriers(items, pending, selected),
		State:                      RuntimeSemanticPlanBatchPending,
	}
	batch.Hash = StableRuntimeSemanticPlanBatchHash(batch)
	if err := batch.ValidateAgainstManifest(manifest); err != nil {
		t.Fatalf("pending semantic batch fixture: %v", err)
	}
	return batch
}

func TestRuntimeSemanticPlanningHistoryRetainsBoundedDetachedGenerations(t *testing.T) {
	ledger := semanticSealedLedgerFixture(t)
	history := RuntimeSemanticPlanningGeneration{
		RetiredAtStateRevision: 2, Reason: RuntimeSemanticPlanningRetirementResourceInvalidated,
		InvalidationSignatures: []string{"resource-change-history"}, PrerequisiteIDs: []string{"semantic-history-catalog"}, Snapshot: ledger,
	}
	ledger.History = []RuntimeSemanticPlanningGeneration{history}
	if err := ledger.Validate(); err != nil {
		t.Fatal(err)
	}
	cloned := ledger.Clone()
	cloned.History[0].Snapshot.Manifest.OwnerCatalogs[0].TargetRefs[0] = "mutated.go"
	cloned.History[0].Snapshot.Feasibilities[0].TargetRefs[0] = "mutated.go"
	if ledger.History[0].Snapshot.Manifest.OwnerCatalogs[0].TargetRefs[0] != "main.go" || ledger.History[0].Snapshot.Feasibilities[0].TargetRefs[0] != "main.go" {
		t.Fatal("semantic generation clone aliases nested owner facts")
	}

	nested := ledger.Clone()
	nested.History = []RuntimeSemanticPlanningGeneration{{
		RetiredAtStateRevision: 2, Reason: RuntimeSemanticPlanningRetirementResourceInvalidated,
		InvalidationSignatures: []string{"resource-change-history"}, PrerequisiteIDs: []string{"semantic-history-catalog"}, Snapshot: ledger,
	}}
	nested.History[0].Snapshot.History = []RuntimeSemanticPlanningGeneration{history}
	if err := nested.Validate(); err == nil {
		t.Fatal("nested semantic generation history was accepted")
	}

	duplicate := ledger.Clone()
	duplicate.History = []RuntimeSemanticPlanningGeneration{history, history}
	if err := duplicate.Validate(); err == nil {
		t.Fatal("duplicate semantic generation history was accepted")
	}
	duplicateManifest := ledger.Clone()
	secondGeneration := history
	secondGeneration.RetiredAtStateRevision = 3
	// Change a generation-local field while keeping the snapshot otherwise
	// valid.  The duplicate check must therefore reject the second history entry
	// because its sealed manifest + logical-request identity is unchanged,
	// rather than because a hand-edited document hash made the snapshot
	// malformed.
	secondGeneration.Snapshot.StablePrefixHash = "different-prefix-under-same-generation"
	duplicateManifest.History = []RuntimeSemanticPlanningGeneration{history, secondGeneration}
	if err := duplicateManifest.Validate(); err == nil {
		t.Fatal("same semantic generation identity was accepted twice")
	}

	// A resource rollback may recreate an older catalog snapshot.  It is a new
	// semantic request generation only when the request identity is also new;
	// preserving both entries keeps the old authority immutable while allowing
	// the fresh request to converge.
	rollback := ledger.Clone()
	rollbackSnapshot := ledger.Clone()
	rollbackSnapshot.LogicalRequestID = "rollback-request-under-same-catalog"
	rollbackSnapshot.History = nil
	rollbackGeneration := RuntimeSemanticPlanningGeneration{
		RetiredAtStateRevision: 3, Reason: RuntimeSemanticPlanningRetirementResourceInvalidated,
		InvalidationSignatures: []string{"resource-change-rollback"}, PrerequisiteIDs: []string{"semantic-history-catalog"},
		Snapshot: rollbackSnapshot,
	}
	rollback.History = []RuntimeSemanticPlanningGeneration{history, rollbackGeneration}
	if err := rollback.Validate(); err != nil {
		t.Fatalf("distinct logical generation under a recreated catalog was rejected: %v", err)
	}
	duplicateInvalidation := rollback.Clone()
	duplicateInvalidation.History[1].InvalidationSignatures = []string{"resource-change-history"}
	if err := duplicateInvalidation.Validate(); err == nil {
		t.Fatal("an invalidation signature was attached to more than one semantic generation")
	}
	duplicatePrerequisite := ledger.Clone()
	duplicatePrerequisite.History = []RuntimeSemanticPlanningGeneration{history}
	duplicatePrerequisite.History[0].PrerequisiteIDs = []string{"semantic-history-catalog", "semantic-history-catalog"}
	if err := duplicatePrerequisite.Validate(); err == nil {
		t.Fatal("duplicate semantic generation prerequisite lineage was accepted")
	}

	tooMany := ledger.Clone()
	tooMany.History = make([]RuntimeSemanticPlanningGeneration, RuntimeSemanticPlanningHistoryLimit+1)
	for idx := range tooMany.History {
		tooMany.History[idx] = history
		tooMany.History[idx].RetiredAtStateRevision = uint64(idx + 2)
	}
	if err := tooMany.Validate(); err == nil {
		t.Fatal("semantic generation history exceeded its bound without rejection")
	}
}

func TestRuntimeSemanticPlanningHistoryRejectsSeedAndReasonDrift(t *testing.T) {
	ledger, seed := semanticSealedLedgerAndSeedFixture(t)
	history := RuntimeSemanticPlanningGeneration{
		RetiredAtStateRevision: 2, Reason: RuntimeSemanticPlanningRetirementCatalogRefresh,
		InvalidationSignatures: []string{"catalog-refresh-history"}, PrerequisiteIDs: []string{"semantic-history-catalog"}, Snapshot: ledger,
	}
	withHistory := ledger.Clone()
	withHistory.History = []RuntimeSemanticPlanningGeneration{history}
	if err := withHistory.Validate(); err != nil {
		t.Fatal(err)
	}
	if err := ValidateRuntimeSemanticHistoryCoverage(withHistory, seed); err != nil {
		t.Fatal(err)
	}
	badReason := withHistory.Clone()
	badReason.History[0].Reason = RuntimeSemanticPlanningRetirementReason("not-a-retirement")
	if err := badReason.Validate(); err == nil {
		t.Fatal("unsupported semantic retirement reason was accepted")
	}
	badSeed := withHistory.Clone()
	badSeed.DefinitionSeedHash = "different-seed-hash"
	if err := badSeed.Validate(); err == nil {
		t.Fatal("semantic history with a mismatched definition seed hash was accepted")
	}
	if err := ValidateRuntimeSemanticHistoryCoverage(badSeed, seed); err == nil {
		t.Fatal("semantic history coverage check accepted mismatched definition seed hash")
	}
	reopened := ledger.Clone()
	reopened.History = []RuntimeSemanticPlanningGeneration{{
		RetiredAtStateRevision: 2, Reason: RuntimeSemanticPlanningRetirementCWIReopened,
		ReopenedCoverageIDs: []common.CoverageWorkItemID{"unknown-cwi"}, ReopenTriggerRefs: []string{"trigger-1"},
		Snapshot: ledger,
	}}
	if err := reopened.Validate(); err != nil {
		t.Fatal(err)
	}
	if err := ValidateRuntimeSemanticHistoryCoverage(reopened, seed); err == nil {
		t.Fatal("out-of-seed history CWI reopen was accepted")
	}
}

func TestRuntimeSemanticPlanningEligibleClosureHistoryIsTypedAndDetached(t *testing.T) {
	ledger, seed := semanticSealedLedgerAndSeedFixture(t)
	coverageID := seed.CoverageItems[0].ID
	history := RuntimeSemanticPlanningGeneration{
		RetiredAtStateRevision: 2,
		Reason:                 RuntimeSemanticPlanningRetirementEligibleClosureChanged,
		ChangedCoverageIDs:     []common.CoverageWorkItemID{coverageID}, ClosureChangeTriggerRefs: []string{"binding-prerequisite"},
		Snapshot: ledger,
	}
	if err := history.Validate(); err != nil {
		t.Fatal(err)
	}
	clone := history.Clone()
	clone.ChangedCoverageIDs[0] = "mutated"
	clone.ClosureChangeTriggerRefs[0] = "mutated"
	if history.ChangedCoverageIDs[0] != coverageID || history.ClosureChangeTriggerRefs[0] != "binding-prerequisite" {
		t.Fatal("eligible closure history clone aliases typed lineage")
	}
	invalid := history
	invalid.ChangedCoverageIDs = []common.CoverageWorkItemID{coverageID, coverageID}
	if err := invalid.Validate(); err == nil {
		t.Fatal("duplicate eligible closure lineage was accepted")
	}
	invalid = history
	invalid.ClosureChangeTriggerRefs = nil
	if err := invalid.Validate(); err == nil {
		t.Fatal("eligible closure history without prerequisite binding refs was accepted")
	}
}

func TestRuntimeSemanticManifestDeduplicatesSelectableDependencyCatalog(t *testing.T) {
	manifest, _, _ := semanticMissingOwnerFactAcquisitionFixture(t)
	if len(manifest.OwnerFactDependencyCatalogs) != 0 {
		t.Fatalf("selectable owner catalog was duplicated in OwnerFactDependencyCatalogs: %d", len(manifest.OwnerFactDependencyCatalogs))
	}
	depCatalog, found := manifest.OwnerFactDependencyCatalogForOwner(RuntimeModuleShell)
	if !found || depCatalog.OwnerModuleID != RuntimeModuleShell {
		t.Fatalf("OwnerFactDependencyCatalogForOwner failed to resolve selectable owner catalog: found=%v", found)
	}
	if _, found := runtimeSemanticOwnerCatalogFor(manifest, RuntimeModuleShell); !found {
		t.Fatal("expected shell catalog in OwnerCatalogs")
	}

	duplicated := manifest.Clone()
	duplicated.OwnerFactDependencyCatalogs = []RuntimeOperationAdmissibility{depCatalog}
	duplicated.Hash = StableRuntimeSemanticPlanManifestHash(duplicated)
	if err := duplicated.Validate(); err == nil || !strings.Contains(err.Error(), "duplicates selectable owner catalog") {
		t.Fatalf("manifest duplicating selectable owner catalog in OwnerFactDependencyCatalogs was accepted: %v", err)
	}
}

func TestRuntimeSemanticPlanningLedgerCompletedBatchIDsPreserveNumericPrefixOrderPastTen(t *testing.T) {
	base := semanticContractTestManifest(t)
	catalog := base.OwnerCatalogs[0]
	const total = 12
	coverageItems := make([]RuntimeCoverageItem, 0, total)
	obligations := make([]RuntimeSemanticProofObligation, 0, total)
	coverageOrder := make([]common.CoverageWorkItemID, 0, total)
	for i := 1; i <= total; i++ {
		id := common.CoverageWorkItemID(fmt.Sprintf("cwi-%03d", i))
		coverageItems = append(coverageItems, RuntimeCoverageItem{
			ID: id, SliceID: "slice-1", SourceScope: "dodItem", SourceID: fmt.Sprintf("dod-%03d", i), TargetText: fmt.Sprintf("criterion %d", i), Order: i,
		})
		obligations = append(obligations, RuntimeSemanticProofObligation{
			CoverageWorkItemID: id, DeclarationRef: semanticTestDeclarationRef(id),
			RequiredEvidenceKinds: []string{EvidenceKindStateChange},
		})
		coverageOrder = append(coverageOrder, id)
	}
	manifest := base
	manifest.CoverageItems = coverageItems
	manifest.ProofObligations = obligations
	manifest.Hash = StableRuntimeSemanticPlanManifestHash(manifest)
	if err := manifest.Validate(); err != nil {
		t.Fatal(err)
	}

	order := RuntimeSemanticPlanDocument{
		SchemaVersion: RuntimeSemanticPlanDocumentSchemaCurrent, ManifestHash: manifest.Hash,
		DefinitionSeedHash: manifest.DefinitionSeedHash, PlanStep: RuntimeSemanticPlanStepCoverageOrder,
		CoverageOrder: coverageOrder,
	}
	if err := order.ValidateAgainstManifest(manifest); err != nil {
		t.Fatal(err)
	}

	batches := make([]RuntimeSemanticPlanBatch, 0, total)
	batchDocs := make([]RuntimeSemanticPlanDocument, 0, total)
	completedIDs := make([]string, 0, total)
	feasibilities := make([]RuntimeSemanticProofFeasibility, 0, total)
	for seq := 0; seq < total; seq++ {
		id := coverageOrder[seq]
		batch := semanticContractTestPendingBatch(t, manifest, order, seq, fmt.Sprintf("request-%02d", seq), []common.CoverageWorkItemID{id}, coverageOrder[seq:])
		var err error
		for _, next := range []RuntimeSemanticPlanBatchState{
			RuntimeSemanticPlanBatchRequesting,
			RuntimeSemanticPlanBatchDocumentComplete,
		} {
			batch, err = advanceRuntimeSemanticPlanBatchFixtureState(batch, next)
			if err != nil {
				t.Fatal(err)
			}
		}
		proposal := semanticContractTestProposal(id)
		doc := RuntimeSemanticPlanDocument{
			SchemaVersion: RuntimeSemanticPlanDocumentSchemaCurrent, ManifestHash: manifest.Hash,
			DefinitionSeedHash: manifest.DefinitionSeedHash, PlanStep: RuntimeSemanticPlanStepProofBatch,
			BatchID: batch.BatchID, BatchSequence: batch.Sequence,
			BatchCoverageWorkItemIDs: []common.CoverageWorkItemID{id},
			Proposals:                []RuntimeSemanticProofProposal{proposal},
		}
		if err := doc.ValidateAgainstManifest(manifest); err != nil {
			t.Fatalf("seq %d doc validate: %v", seq, err)
		}
		batch.DocumentHash = StableRuntimeSemanticPlanDocumentHash(doc)
		batch.Hash = StableRuntimeSemanticPlanBatchHash(batch)
		for _, next := range []RuntimeSemanticPlanBatchState{
			RuntimeSemanticPlanBatchFeasibilityPending,
			RuntimeSemanticPlanBatchFeasibilityComplete,
			RuntimeSemanticPlanBatchAccepted,
		} {
			batch, err = advanceRuntimeSemanticPlanBatchFixtureState(batch, next)
			if err != nil {
				t.Fatal(err)
			}
		}
		batches = append(batches, batch)
		batchDocs = append(batchDocs, doc)
		completedIDs = append(completedIDs, batch.BatchID)
		feasibilities = append(feasibilities, RuntimeSemanticProofFeasibility{
			SchemaVersion: RuntimeSemanticFeasibilitySchemaCurrent, ManifestHash: manifest.Hash,
			DefinitionSeedHash: manifest.DefinitionSeedHash, CoverageWorkItemID: id,
			ProposalHash: StableRuntimeSemanticProofProposalHash(proposal), OwnerModuleID: proposal.OwnerModuleID, CatalogSnapshotID: catalog.SnapshotID,
			Status: RuntimeSemanticFeasibilityFeasible, ObservedRevision: "workspace-1", TargetRefs: RuntimeSemanticProposalTargetRefs(proposal),
		})
	}
	if !(completedIDs[10] < completedIDs[2]) {
		t.Fatalf("expected lexicographical hazard batch-10 < batch-2, got %q vs %q", completedIDs[10], completedIDs[2])
	}

	merged := batchDocs[total-1].Clone()
	lastFeasibilities := []RuntimeSemanticProofFeasibility{feasibilities[total-1]}
	documentHash := StableRuntimeSemanticPlanDocumentHash(merged)
	feasibilityBatchID := StableRuntimeSemanticFeasibilityBatchID(manifest, merged)
	feasibilityHash := StableRuntimeSemanticFeasibilitySetHash(lastFeasibilities)
	orderHash := StableRuntimeSemanticPlanCoverageOrderHash(order)

	ledger := RuntimeSemanticPlanningLedger{
		SchemaVersion: RuntimeSemanticPlanningLedgerSchemaCurrent, Phase: RuntimeSemanticPlanningSealed,
		DefinitionSeedHash: manifest.DefinitionSeedHash, Manifest: &manifest, Attempt: 0, StablePrefixHash: "prefix-1", LogicalRequestID: "request-1",
		CoverageOrderDocument: &order, Document: &merged, DocumentHash: documentHash, FeasibilityBatchID: feasibilityBatchID,
		Batches: batches, BatchDocuments: batchDocs,
		CompletedBatchIDs: slices.Clone(completedIDs), NextBatchSequence: total, MergedDocument: &merged, MergedDocumentHash: documentHash,
		Feasibilities: lastFeasibilities, FeasibilitySetHash: feasibilityHash,
		SealedBindingSetHash: "binding-set-12", SealedLineageRefs: []string{manifest.Hash, orderHash, documentHash, feasibilityBatchID, feasibilityHash, "binding-set-12"},
	}

	norm := ledger.Normalized()
	if !slices.Equal(norm.CompletedBatchIDs, completedIDs) {
		t.Fatalf("Normalized() reordered CompletedBatchIDs:\ngot:  %v\nwant: %v", norm.CompletedBatchIDs, completedIDs)
	}
	if err := ledger.Validate(); err != nil {
		t.Fatalf("12-batch ledger Validate() failed: %v", err)
	}

	lexSorted := ledger.Clone()
	lexSorted.CompletedBatchIDs[2], lexSorted.CompletedBatchIDs[10] = lexSorted.CompletedBatchIDs[10], lexSorted.CompletedBatchIDs[2]
	if err := lexSorted.Validate(); err == nil || !strings.Contains(err.Error(), "completed batches are not a contiguous prefix") {
		t.Fatalf("permuted CompletedBatchIDs was not rejected as non-contiguous prefix: %v", err)
	}

	dup := ledger.Clone()
	dup.CompletedBatchIDs = append(dup.CompletedBatchIDs, dup.CompletedBatchIDs[0])
	if err := dup.Validate(); err == nil || !strings.Contains(err.Error(), "duplicates completed batch") {
		t.Fatalf("duplicate CompletedBatchIDs was accepted: %v", err)
	}

	withEmpty := ledger.Clone()
	withEmpty.CompletedBatchIDs = append(withEmpty.CompletedBatchIDs, "")
	if err := withEmpty.Validate(); err == nil || !strings.Contains(err.Error(), "duplicate or empty") {
		t.Fatalf("empty CompletedBatchIDs entry was accepted: %v", err)
	}
}

func TestRuntimeSemanticBoundedCorrectionContractAndDuplicateViolationFence(t *testing.T) {
	manifest := semanticContractTestManifest(t)
	order := RuntimeSemanticPlanDocument{
		SchemaVersion: RuntimeSemanticPlanDocumentSchemaCurrent, ManifestHash: manifest.Hash,
		DefinitionSeedHash: manifest.DefinitionSeedHash, PlanStep: RuntimeSemanticPlanStepCoverageOrder,
		CoverageOrder: []common.CoverageWorkItemID{manifest.CoverageItems[0].ID},
	}
	batch := semanticContractTestPendingBatch(t, manifest, order, 0, "req-batch-0", []common.CoverageWorkItemID{manifest.CoverageItems[0].ID}, order.CoverageOrder)
	var err error
	batch, err = advanceRuntimeSemanticPlanBatchFixtureState(batch, RuntimeSemanticPlanBatchRequesting)
	if err != nil {
		t.Fatal(err)
	}

	makeExpected := func(kind RuntimeProviderDocumentKind, attempt int) RuntimeExpectedDocumentContract {
		c := RuntimeExpectedDocumentContract{
			SchemaVersion: RuntimeExpectedDocumentSchemaCurrent, DocumentKind: kind,
			ManifestHash: manifest.Hash, LogicalRequestID: fmt.Sprintf("req-%s-%d", kind, attempt),
			CorrectionAttempt: attempt, StablePrefixHash: "prefix-1",
			MaxOutputTokens: 2048, MaxRecoveryAttempts: 1,
		}
		if kind == RuntimeProviderDocumentSemanticPlan {
			c.PlanStep = RuntimeSemanticPlanStepProofBatch
			c.SemanticContextEncoding = RuntimeSemanticContextEncoding
			c.DefinitionSeedHash = manifest.DefinitionSeedHash
			c.BatchID = batch.BatchID
			c.BatchSequence = batch.Sequence
			c.BatchCoverageWorkItemIDs = append([]common.CoverageWorkItemID(nil), batch.CoverageWorkItemIDs...)
			c.CoverageOrderHash = StableRuntimeSemanticPlanCoverageOrderHash(order)
		} else {
			c.OperationsContextEncoding = RuntimeOperationsContextEncoding
			c.WireContractHash = "wire-hash-1"
		}
		c.Hash = StableRuntimeExpectedDocumentHash(c)
		return c
	}

	// Expected document contract accepts 0..3 for semantic_plan and 0..1 for operations.
	for attempt := 0; attempt <= RuntimeMaxSemanticCorrectionAttempts; attempt++ {
		if err := makeExpected(RuntimeProviderDocumentSemanticPlan, attempt).Validate(); err != nil {
			t.Fatalf("semantic_plan expected document attempt %d rejected: %v", attempt, err)
		}
	}
	if err := makeExpected(RuntimeProviderDocumentSemanticPlan, RuntimeMaxSemanticCorrectionAttempts+1).Validate(); err == nil {
		t.Fatal("semantic_plan expected document above ceiling unexpectedly accepted")
	}
	for attempt := 0; attempt <= RuntimeMaxOperationsCorrectionAttempts; attempt++ {
		if err := makeExpected(RuntimeProviderDocumentOperations, attempt).Validate(); err != nil {
			t.Fatalf("operations expected document attempt %d rejected: %v", attempt, err)
		}
	}
	if err := makeExpected(RuntimeProviderDocumentOperations, RuntimeMaxOperationsCorrectionAttempts+1).Validate(); err == nil {
		t.Fatal("operations expected document above ceiling unexpectedly accepted")
	}

	// Budget allocation follows the exact per-document correction ceiling.
	budgetLedger := RuntimeExecutionBudgetLedger{Policy: DefaultRuntimeExecutionBudgetPolicy()}
	ceiling := providerBudgetTestCeiling()
	specs2, err := RuntimeProviderBudgetAllocationSpecs(budgetLedger, ceiling, ceiling.EffectiveMaxOutputTokens, RuntimeProviderDocumentSemanticPlan, 2, 1, "req-sem-2", "call-sem-2")
	if err != nil {
		t.Fatalf("semantic_plan attempt 2 budget allocation failed: %v", err)
	}
	hasSemCorr := false
	for _, spec := range specs2 {
		if spec.Dimension == RuntimeBudgetDimensionSemanticCorrection && spec.ReservedAmount == 1 {
			hasSemCorr = true
		}
	}
	if !hasSemCorr {
		t.Fatalf("semantic_plan attempt 2 missing SemanticCorrection reservation: %+v", specs2)
	}
	if _, err := RuntimeProviderBudgetAllocationSpecs(budgetLedger, ceiling, ceiling.EffectiveMaxOutputTokens, RuntimeProviderDocumentSemanticPlan, RuntimeMaxSemanticCorrectionAttempts+1, 1, "req-sem-4", "call-sem-4"); err == nil {
		t.Fatal("semantic_plan attempt above ceiling unexpectedly allocated budget")
	}
	if _, err := RuntimeProviderBudgetAllocationSpecs(budgetLedger, ceiling, ceiling.EffectiveMaxOutputTokens, RuntimeProviderDocumentOperations, 2, 1, "req-ops-2", "call-ops-2"); err == nil {
		t.Fatal("operations attempt 2 unexpectedly allocated budget")
	}

	// RuntimeSemanticViolationSetEqual compares multisets regardless of slice order.
	v1 := RuntimeSemanticContractViolation{
		Kind: RuntimeSemanticContractViolationProofBatchDocument, Path: "$.proposals[0].validationInputReview.checks[0].inputTargetRefs",
		Actual: "unknown_field", RequiredCoverageWorkItemIDs: batch.CoverageWorkItemIDs,
	}
	v2 := RuntimeSemanticContractViolation{
		Kind: RuntimeSemanticContractViolationProofBatchDocument, Path: "$.implementPurpose",
		Actual: "unknown_field", RequiredCoverageWorkItemIDs: batch.CoverageWorkItemIDs,
	}
	if !RuntimeSemanticViolationSetEqual([]RuntimeSemanticContractViolation{v1, v2}, []RuntimeSemanticContractViolation{v2, v1}) {
		t.Fatal("RuntimeSemanticViolationSetEqual failed for reordered equal violation sets")
	}
	if RuntimeSemanticViolationSetEqual([]RuntimeSemanticContractViolation{v1}, []RuntimeSemanticContractViolation{v2}) {
		t.Fatal("RuntimeSemanticViolationSetEqual returned true for distinct violations")
	}

	makeRejection := func(v RuntimeSemanticContractViolation) RuntimeOriginalDiagnostic {
		return RuntimeOriginalDiagnostic{
			SchemaVersion: RuntimeOriginalDiagnosticSchemaCurrent, OwnerModuleID: RuntimeModuleOrchestrator,
			OriginalClass: "semantic_plan_rejection", OriginalCode: "semantic_plan_invalid",
			OriginalMessage: "invalid field " + v.Path, Signature: "semantic-plan/invalid-document",
			SemanticViolations: []RuntimeSemanticContractViolation{v},
		}
	}
	rej1 := makeRejection(v1)
	rej2 := makeRejection(v2)
	obs2 := RuntimeSemanticCorrectionObservation{
		SchemaVersion: RuntimeSemanticCorrectionObservationSchemaCurrent, OwnerModuleID: RuntimeModuleOrchestrator,
		Class: rej2.OriginalClass, Code: rej2.OriginalCode, Signature: rej2.Signature, SemanticViolations: rej2.SemanticViolations,
	}
	dir2, err := DeriveRuntimeSemanticCorrectionDirective(manifest, makeExpected(RuntimeProviderDocumentSemanticPlan, 2), "prefix-1", obs2)
	if err != nil {
		t.Fatalf("DeriveRuntimeSemanticCorrectionDirective attempt 2: %v", err)
	}
	ledger := RuntimeSemanticPlanningLedger{
		SchemaVersion: RuntimeSemanticPlanningLedgerSchemaCurrent, Phase: RuntimeSemanticPlanningCorrectionRequired,
		DefinitionSeedHash: manifest.DefinitionSeedHash, Manifest: &manifest, Attempt: 2,
		StablePrefixHash: "prefix-1", LogicalRequestID: "req-sem-2", CorrectionDirective: &dir2,
		CoverageOrderDocument: &order, Document: &order, DocumentHash: StableRuntimeSemanticPlanDocumentHash(order),
		Batches: []RuntimeSemanticPlanBatch{batch}, ActiveBatchID: batch.BatchID, NextBatchSequence: 1,
		Rejections: []RuntimeOriginalDiagnostic{rej1, rej2},
	}
	if err := ledger.Validate(); err != nil {
		t.Fatalf("valid attempt-2 semantic planning ledger failed Validate(): %v", err)
	}

	// Directive bound to stale Rejections[0] instead of latest Rejections[1] must fail.
	obs1 := RuntimeSemanticCorrectionObservation{
		SchemaVersion: RuntimeSemanticCorrectionObservationSchemaCurrent, OwnerModuleID: RuntimeModuleOrchestrator,
		Class: rej1.OriginalClass, Code: rej1.OriginalCode, Signature: rej1.Signature, SemanticViolations: rej1.SemanticViolations,
	}
	staleDir, err := DeriveRuntimeSemanticCorrectionDirective(manifest, makeExpected(RuntimeProviderDocumentSemanticPlan, 2), "prefix-1", obs1)
	if err != nil {
		t.Fatal(err)
	}
	staleLedger := ledger.Clone()
	staleLedger.CorrectionDirective = &staleDir
	if err := staleLedger.Validate(); err == nil {
		t.Fatal("ledger with directive matching stale Rejections[0] instead of Rejections[1] was accepted")
	}

	// Repeated violation set inside Rejections history must fail Validate().
	dupRejLedger := ledger.Clone()
	dupRejLedger.Attempt = 3
	dupRejLedger.Rejections = []RuntimeOriginalDiagnostic{rej1, rej2, rej1}
	dirDup, err := DeriveRuntimeSemanticCorrectionDirective(manifest, makeExpected(RuntimeProviderDocumentSemanticPlan, 3), "prefix-1", obs1)
	if err != nil {
		t.Fatal(err)
	}
	dupRejLedger.CorrectionDirective = &dirDup
	if err := dupRejLedger.Validate(); err == nil || !strings.Contains(err.Error(), "repeats prior violation set") {
		t.Fatalf("ledger with duplicate violation set in Rejections was accepted: %v", err)
	}

	// Historical rejection Rejections[0] without SemanticViolations must fail Validate().
	emptyHistRejLedger := ledger.Clone()
	emptyHistRejLedger.Rejections[0].SemanticViolations = nil
	if err := emptyHistRejLedger.Validate(); err == nil || !strings.Contains(err.Error(), "requires bounded semantic violations") {
		t.Fatalf("ledger with empty Rejections[0].SemanticViolations was accepted: %v", err)
	}

	// Historical rejection Rejections[0] referencing out-of-manifest CWI must fail Validate().
	outsideHistRejLedger := ledger.Clone()
	outsideHistRejLedger.Rejections[0].SemanticViolations = []RuntimeSemanticContractViolation{{
		Kind: RuntimeSemanticContractViolationProofBatchDocument, Path: "$.proposals",
		Actual: "unknown_field", RequiredCoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-outside"},
	}}
	if err := outsideHistRejLedger.Validate(); err == nil || !strings.Contains(err.Error(), "outside manifest") {
		t.Fatalf("ledger with out-of-manifest Rejections[0] violation was accepted: %v", err)
	}

	// Failed ledger cannot carry negative Attempt or Attempt=0 with orphaned Rejections.
	negAttemptLedger := ledger.Clone()
	negAttemptLedger.Phase = RuntimeSemanticPlanningFailed
	negAttemptLedger.Attempt = -1
	negAttemptLedger.CorrectionDirective = nil
	negAttemptLedger.Rejections = nil
	negAttemptLedger.Failure = &rej1
	if err := negAttemptLedger.Validate(); err == nil || !strings.Contains(err.Error(), "out of bounds") {
		t.Fatalf("failed ledger with Attempt=-1 was accepted: %v", err)
	}

	zeroAttemptWithRej := ledger.Clone()
	zeroAttemptWithRej.Phase = RuntimeSemanticPlanningFailed
	zeroAttemptWithRej.Attempt = 0
	zeroAttemptWithRej.CorrectionDirective = nil
	zeroAttemptWithRej.Rejections = []RuntimeOriginalDiagnostic{rej1}
	zeroAttemptWithRej.Failure = &rej2
	if err := zeroAttemptWithRej.Validate(); err == nil || !strings.Contains(err.Error(), "attempt 0 cannot carry rejections") {
		t.Fatalf("failed ledger with Attempt=0 and non-empty Rejections was accepted: %v", err)
	}
}
