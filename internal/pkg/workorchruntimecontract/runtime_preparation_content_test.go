package workorchruntimecontract

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestPreparationContentContractIsOptionalBoundedAndHashBound(t *testing.T) {
	catalog := RuntimeOperationAdmissibility{PrerequisiteID: "catalog", OwnerModuleID: RuntimeModuleShell, ValidationSurfaces: []RuntimeValidationSurface{runtimeExactProofClonePreparingSurfaceFixture("recipe").Normalized()}}
	legacy, _ := json.Marshal(catalog)
	legacyHash := StableRuntimeOperationAdmissibilitySnapshotID(catalog)
	if strings.Contains(string(legacy), "ContentContractRef") || strings.Contains(string(legacy), "PreparationContentContracts") {
		t.Fatal("absent content contract changed legacy JSON")
	}
	surface := &catalog.ValidationSurfaces[0]
	p := &surface.ProofRequirementPreparations[0]
	p.ContentContractRef = "owner/input/v1"
	surface.PreparationContentContracts = []RuntimeValidationContentContract{{
		Ref:          "owner/input/v1",
		Requirements: "exact owner-authored syntax",
	}}
	if err := surface.Validate(); err != nil {
		t.Fatal(err)
	}
	if got, ok := surface.PreparationContentRequirementsFor("owner/input/v1"); !ok || got != "exact owner-authored syntax" {
		t.Fatalf("surface failed to resolve deduplicated content contract: ok=%v got=%q", ok, got)
	}
	hash := StableRuntimeOperationAdmissibilitySnapshotID(catalog)
	if hash == legacyHash {
		t.Fatal("content contract not sealed in catalog identity")
	}
	copy := catalog.Normalized()
	copy.ValidationSurfaces[0].PreparationContentContracts[0].Requirements += " changed"
	if StableRuntimeOperationAdmissibilitySnapshotID(copy) == hash || surface.PreparationContentContracts[0].Requirements != "exact owner-authored syntax" {
		t.Fatal("copy aliased or omitted content requirements")
	}
	missingContractSurface := surface.Clone()
	missingContractSurface.PreparationContentContracts = nil
	if missingContractSurface.Validate() == nil {
		t.Fatal("surface with missing content contract ref was accepted")
	}
	orphanContractSurface := surface.Clone()
	orphanContractSurface.PreparationContentContracts = append(orphanContractSurface.PreparationContentContracts, RuntimeValidationContentContract{
		Ref:          "owner/input/unused",
		Requirements: "unused requirements",
	})
	if orphanContractSurface.Validate() == nil {
		t.Fatal("surface with unreferenced content contract was accepted")
	}
	for _, contents := range [][2]string{{"", "unbound"}, {"ref", ""}, {"ref", strings.Repeat("x", 4097)}, {"ref", "multiline\ncontract"}, {"ref", string([]byte{0xff})}} {
		bad := RuntimeValidationContentContract{Ref: contents[0], Requirements: contents[1]}
		if bad.Validate() == nil {
			t.Fatal("partial or unbounded content contract accepted")
		}
	}
	var restored RuntimeOperationAdmissibility
	if err := json.Unmarshal(legacy, &restored); err != nil || StableRuntimeOperationAdmissibilitySnapshotID(restored) != legacyHash {
		t.Fatal("legacy catalog changed across reload")
	}
}

func TestPreparationLineageAssertionsNormalizedCloneHashAndDriftRejected(t *testing.T) {
	rule := RuntimeLineageAssertionRule{
		Ref: "template-final-result-summary", Kind: RuntimeLineageTerminalResultIndex,
		ConsumptionPoint: RuntimeProofPhasePostTerminalDelivery, TerminalContractRef: RuntimeTerminalReceiptProofContract,
	}
	catalog := RuntimeOperationAdmissibility{PrerequisiteID: "catalog", OwnerModuleID: RuntimeModuleShell, ValidationSurfaces: []RuntimeValidationSurface{runtimeExactProofClonePreparingSurfaceFixture("recipe").Normalized()}}
	legacyHash := StableRuntimeOperationAdmissibilitySnapshotID(catalog)
	p := &catalog.ValidationSurfaces[0].ProofRequirementPreparations[0]
	assertions, err := CompileRuntimeLineageAssertions([]RuntimeLineageAssertionRule{rule}, p.DeclarationRef, RuntimeCoverageItem{
		ID: p.CoverageWorkItemID, SourceScope: "dodItem", SourceID: "dod-001", TargetText: "final result summary",
	})
	if err != nil {
		t.Fatal(err)
	}
	p.LineageAssertions = assertions
	if err := catalog.ValidationSurfaces[0].Validate(); err != nil {
		t.Fatalf("Validate with LineageAssertions: %v", err)
	}
	withAssertionsHash := StableRuntimeOperationAdmissibilitySnapshotID(catalog)
	if withAssertionsHash == legacyHash {
		t.Fatal("preparation LineageAssertions did not enter catalog SnapshotID")
	}
	rawCloned := cloneRuntimeValidationProofPreparationRaw(*p)
	rawCloned.LineageAssertions[0].Rule.Ref = "tampered"
	if p.LineageAssertions[0].Rule.Ref != rule.Ref {
		t.Fatal("cloneRuntimeValidationProofPreparationRaw aliased LineageAssertions")
	}
	wrongCWI := p.Clone()
	wrongCWI.LineageAssertions[0].CoverageWorkItemID = "cwi-999"
	if wrongCWI.Validate() == nil {
		t.Fatal("accepted preparation LineageAssertions for mismatched CWI")
	}
	req := RuntimeValidationProofRequirement{
		SchemaVersion: RuntimeValidationProofRequirementSchemaCurrent, DefinitionRevision: p.DefinitionRevision,
		CoverageWorkItemID: p.CoverageWorkItemID, SourceScope: "dodItem", SourceID: "dod-001",
		SourceTextHash: RuntimeLineageSourceTextHash("final result summary"), DeclarationRef: p.DeclarationRef,
		ValidationRecipeID: p.ValidationRecipeID, RequiredCheckRefs: []string{p.CheckAttestations[0].RequiredCheckRef},
		LineageAssertions: nil,
	}.Normalized()
	req.Hash = StableRuntimeValidationProofRequirementHash(req)
	catalog.OperationKinds = []string{RuntimeBlockKindManagedValidationSession}
	catalog.ValidationSurfaces[0].OperationKind = RuntimeBlockKindManagedValidationSession
	catalog.ValidationSurfaces[0].ProofApplicability = RuntimeValidationProofDirect
	catalog.ValidationSurfaces[0].Readiness = RuntimeValidationSurfacePrerequisiteRequired
	catalog.ValidationSurfaces[0].ProspectiveTargetSatisfactionConstraint = &catalog.ValidationSurfaces[0].ProofRequirementPreparations[0].ProspectiveTargetSatisfactionConstraint
	catalog.ValidationSurfaces[0].ProofRequirementPreparations[0].RequirementHash = req.Hash
	catalog.SnapshotID = StableRuntimeOperationAdmissibilitySnapshotID(catalog)
	// Empty requirement assertions vs non-empty preparation assertions must fail drift gate.
	if ValidateRuntimeValidationProofRequirementCatalogApplicability([]RuntimeValidationProofRequirement{req}, []RuntimeOperationAdmissibility{catalog}) == nil {
		t.Fatal("accepted drifted preparation LineageAssertions against empty requirement assertions")
	}
}
