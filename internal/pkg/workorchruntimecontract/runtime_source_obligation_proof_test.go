package workorchruntimecontract

import (
	"testing"

	"github.com/muidea/workorch/internal/pkg/common"
)

func TestRuntimeSourceObligationRequirementRejectsOnlyAEvidenceForSharedCWI(t *testing.T) {
	inventory := sourceObligationInventoryFixture()
	item := RuntimeCoverageItem{ID: "cwi-shared", SliceID: "slice-shared", SourceScope: "dodItem", SourceID: "dod-001", TargetText: "共同判据"}
	checks, err := CompileRuntimeSourceObligationChecks(inventory, item)
	if err != nil {
		t.Fatal(err)
	}
	item.SourceObligationChecks = checks
	requirement := runtimeValidationProofRequirementForTest(t, inventory.DefinitionRevision, item, "", "shared-recipe", nil)
	if len(requirement.RequiredCheckRefs) != 2 || len(requirement.SourceObligationChecks) != 2 {
		t.Fatalf("missing per-obligation proof: %+v", requirement)
	}
	attestations := runtimeValidationCheckAttestationsForTest(requirement.RequiredCheckRefs)
	proof := CoverageEvidenceProof{
		EvidenceKind: EvidenceKindValidation, RequiredEffectScopes: []RuntimeEffectScope{RuntimeEffectEphemeralSession},
		AllowedOperationKinds: []string{RuntimeBlockKindManagedValidationSession}, ValidationRecipeID: "shared-recipe",
		ValidationProofRequirementHash: requirement.Hash, RequiredCheckRefs: requirement.RequiredCheckRefs, ValidationCheckAttestations: attestations,
	}
	if err := proof.Validate(); err != nil {
		t.Fatal(err)
	}
	observation := RuntimeValidationObservation{RecipeID: "shared-recipe", ObservationProtocolRef: attestations[0].ObservationProtocolRef}
	var bNative string
	for _, attestation := range attestations {
		if attestation.RequiredCheckRef == checks[1].CheckRef {
			bNative = attestation.NativeCheckRef
			continue
		}
		observation.PassedChecks = append(observation.PassedChecks, attestation.NativeCheckRef)
	}
	if bNative == "" {
		t.Fatal("fixture lacks B attestation")
	}
	if RuntimeValidationObservationSatisfiesCoverageProof(proof, observation) {
		t.Fatal("A and CWI marker closed unproven B")
	}
	observation.PassedChecks = append(observation.PassedChecks, bNative)
	if !RuntimeValidationObservationSatisfiesCoverageProof(proof, observation) {
		t.Fatal("complete independent all_of attestations rejected")
	}
	forged := requirement.Clone()
	forged.RequiredCheckRefs = nil
	for _, ref := range requirement.RequiredCheckRefs {
		if ref != checks[1].CheckRef {
			forged.RequiredCheckRefs = append(forged.RequiredCheckRefs, ref)
		}
	}
	forged.Hash = StableRuntimeValidationProofRequirementHash(forged)
	if forged.Validate() == nil {
		t.Fatal("self-consistent requirement omitting B check accepted")
	}
}

func TestRuntimeSourceObligationSeedRejectsSelfConsistentOmittedChecks(t *testing.T) {
	inventory := sourceObligationInventoryFixture()
	item := RuntimeCoverageItem{ID: "cwi-shared", SliceID: "slice-shared", SourceScope: "dodItem", SourceID: "dod-001", TargetText: "共同判据"}
	checks, err := CompileRuntimeSourceObligationChecks(inventory, item)
	if err != nil {
		t.Fatal(err)
	}
	item.SourceObligationChecks = checks
	seed := RuntimeDefinitionSeed{SchemaVersion: RuntimeDefinitionSeedSchemaCurrent, DefinitionRevision: inventory.DefinitionRevision, PolicyHash: "policy",
		CoverageItems: []RuntimeCoverageItem{item}, Slices: []RuntimeAcceptanceSlice{{ID: item.SliceID, CoverageWorkItemIDs: []common.CoverageWorkItemID{item.ID}}}, SourceObligations: &inventory}
	seed.Hash = StableRuntimeDefinitionSeedHash(seed)
	if err := seed.Validate(); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name   string
		mutate func(*RuntimeDefinitionSeed)
	}{
		{"missing B", func(s *RuntimeDefinitionSeed) {
			s.CoverageItems[0].SourceObligationChecks = s.CoverageItems[0].SourceObligationChecks[:1]
		}},
		{"missing inventory", func(s *RuntimeDefinitionSeed) { s.SourceObligations = nil }},
		{"changed source criterion", func(s *RuntimeDefinitionSeed) { s.CoverageItems[0].SourceObligationChecks[0].Criterion = "changed" }},
		{"different definition", func(s *RuntimeDefinitionSeed) {
			s.SourceObligations.DefinitionRevision = "wrong"
			value := s.SourceObligations.WithHash()
			s.SourceObligations = &value
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			changed := seed.Clone()
			tc.mutate(&changed)
			changed.Hash = StableRuntimeDefinitionSeedHash(changed)
			if changed.Validate() == nil {
				t.Fatal("self-consistent seed lost exact source mapping")
			}
			if err := seed.Validate(); err != nil {
				t.Fatalf("clone mutation changed original: %v", err)
			}
		})
	}
}

func TestValidateRuntimeDefinitionFocusesSingleObligationMCPDirectValidation(t *testing.T) {
	single := sourceObligationInventoryFixture()
	single.Obligations = single.Obligations[:1]
	single.Verifications = single.Verifications[:1]
	single = single.WithHash()

	singleItem := RuntimeCoverageItem{ID: "cwi-mcp", SliceID: "slice-mcp", SourceScope: "dodItem", SourceID: "dod-001", TargetText: "共同判据"}
	singleChecks, err := CompileRuntimeSourceObligationChecks(single, singleItem)
	if err != nil {
		t.Fatal(err)
	}
	singleItem.SourceObligationChecks = singleChecks
	singleSeed := RuntimeDefinitionSeed{
		SchemaVersion:      RuntimeDefinitionSeedSchemaCurrent,
		DefinitionRevision: single.DefinitionRevision,
		PolicyHash:         "policy",
		CoverageItems:      []RuntimeCoverageItem{singleItem},
		Slices:             []RuntimeAcceptanceSlice{{ID: singleItem.SliceID, CoverageWorkItemIDs: []common.CoverageWorkItemID{singleItem.ID}}},
		SourceObligations:  &single,
	}
	singleSeed.Hash = StableRuntimeDefinitionSeedHash(singleSeed)
	if err := singleSeed.Validate(); err != nil {
		t.Fatal(err)
	}

	mcpFocus := RuntimeDefinitionFocus{
		ID:                     "focus-mcp",
		SliceID:                singleItem.SliceID,
		AssessmentScope:        singleItem.SourceScope,
		AssessmentID:           singleItem.SourceID,
		AssessmentText:         singleItem.TargetText,
		CoverageWorkItemIDs:    []common.CoverageWorkItemID{singleItem.ID},
		RequiredEvidenceKinds:  []string{EvidenceKindValidation},
		AcceptedStepKinds:      []string{StepKindMCPToolCall},
		EvidenceDeclarationRef: CanonicalRuntimeDefinitionEvidenceDeclarationRef(singleItem.SourceScope, singleItem.SourceID),
	}
	if err := ValidateRuntimeDefinitionFocuses(singleSeed, []RuntimeDefinitionFocus{mcpFocus}); err != nil {
		t.Fatalf("single-obligation mcp/tool_call focus rejected: %v", err)
	}

	fileReadFocus := mcpFocus.Clone()
	fileReadFocus.AcceptedStepKinds = []string{StepKindFileRead}
	if err := ValidateRuntimeDefinitionFocuses(singleSeed, []RuntimeDefinitionFocus{fileReadFocus}); err == nil {
		t.Fatal("single-obligation non-proof file/read focus accepted")
	}

	multi := sourceObligationInventoryFixture()
	multiItem := RuntimeCoverageItem{ID: "cwi-multi", SliceID: "slice-multi", SourceScope: "dodItem", SourceID: "dod-001", TargetText: "共同判据"}
	multiChecks, err := CompileRuntimeSourceObligationChecks(multi, multiItem)
	if err != nil {
		t.Fatal(err)
	}
	multiItem.SourceObligationChecks = multiChecks
	multiSeed := RuntimeDefinitionSeed{
		SchemaVersion:      RuntimeDefinitionSeedSchemaCurrent,
		DefinitionRevision: multi.DefinitionRevision,
		PolicyHash:         "policy",
		CoverageItems:      []RuntimeCoverageItem{multiItem},
		Slices:             []RuntimeAcceptanceSlice{{ID: multiItem.SliceID, CoverageWorkItemIDs: []common.CoverageWorkItemID{multiItem.ID}}},
		SourceObligations:  &multi,
	}
	multiSeed.Hash = StableRuntimeDefinitionSeedHash(multiSeed)
	multiFocus := mcpFocus.Clone()
	multiFocus.SliceID = multiItem.SliceID
	multiFocus.CoverageWorkItemIDs = []common.CoverageWorkItemID{multiItem.ID}
	if err := ValidateRuntimeDefinitionFocuses(multiSeed, []RuntimeDefinitionFocus{multiFocus}); err == nil {
		t.Fatal("multi-obligation shared CWI without validation/managed_session accepted")
	}
}

func TestRuntimeSemanticPlanManifestSingleObligationMCPDirectValidation(t *testing.T) {
	single := sourceObligationInventoryFixture()
	single.Obligations = single.Obligations[:1]
	single.Verifications = single.Verifications[:1]
	single = single.WithHash()

	singleItem := RuntimeCoverageItem{ID: "cwi-mcp", SliceID: "slice-mcp", SourceScope: "dodItem", SourceID: "dod-001", TargetText: "共同判据"}
	singleChecks, err := CompileRuntimeSourceObligationChecks(single, singleItem)
	if err != nil {
		t.Fatal(err)
	}
	singleItem.SourceObligationChecks = singleChecks

	catalog := RuntimeOperationAdmissibility{
		PrerequisiteID:       "semantic-mcp",
		OwnerModuleID:        RuntimeModuleMCP,
		OperationKinds:       []string{StepKindMCPToolCall},
		SelectorRefs:         []string{"mcp-server"},
		ValidationRecipeRefs: []string{"mcp/tool_call/mcp-server/repo.summary"},
		ValidationSurfaces: []RuntimeValidationSurface{{
			ID:                 "mcp/tool_call/mcp-server/repo.summary",
			OwnerModuleID:      RuntimeModuleMCP,
			OperationKind:      StepKindMCPToolCall,
			InputSchemaHash:    "schema-v1",
			CheckRefs:          []string{"mcp/tool_call/mcp-server/repo.summary"},
			Readiness:          RuntimeValidationSurfaceReady,
			ProofApplicability: RuntimeValidationProofDirect,
			EffectScope:        RuntimeEffectNone,
			IdempotencyClass:   RuntimeOperationIdempotencySafeToReplay,
			InputBindingRef:    "mcp-server:repo.summary:empty-object",
		}},
		ObservedRevision: "mcp-rev-1",
	}
	catalog.SnapshotID = StableRuntimeOperationAdmissibilitySnapshotID(catalog)

	makeManifest := func(item RuntimeCoverageItem, kinds []string) RuntimeSemanticPlanManifest {
		m := RuntimeSemanticPlanManifest{
			SchemaVersion:             RuntimeSemanticPlanManifestSchemaCurrent,
			WorkspaceID:               "ws-mcp",
			RunID:                     "run-mcp",
			DefinitionRevision:        single.DefinitionRevision,
			DefinitionSeedHash:        "seed-hash",
			OperationContractRevision: RuntimeOperationContractRevision(),
			CoverageItems:             []RuntimeCoverageItem{item},
			AllowedOwnerModuleIDs:     []string{RuntimeModuleMCP},
			AllowedOperationKinds:     []string{StepKindMCPToolCall},
			AllowedTargetPolicies:     []RuntimeOperationTargetPolicy{RuntimeOperationTargetPolicyExistingOwnerScope},
			ProofObligations: []RuntimeSemanticProofObligation{{
				CoverageWorkItemID:           item.ID,
				DeclarationRef:               CanonicalRuntimeDefinitionEvidenceDeclarationRef(item.SourceScope, item.SourceID),
				DeclarationAcceptedStepKinds: kinds,
				RequiredEvidenceKinds:        []string{EvidenceKindValidation},
			}},
			OwnerCatalogs: []RuntimeOperationAdmissibility{catalog},
		}
		m.Hash = StableRuntimeSemanticPlanManifestHash(m)
		return m
	}

	if err := makeManifest(singleItem, []string{StepKindMCPToolCall}).Validate(); err != nil {
		t.Fatalf("single-obligation mcp/tool_call manifest rejected: %v", err)
	}
	if err := makeManifest(singleItem, []string{RuntimeBlockKindManagedValidationSession}).Validate(); err == nil {
		t.Fatal("managed-validation manifest without ValidationProofRequirement accepted")
	}

	multi := sourceObligationInventoryFixture()
	multiItem := RuntimeCoverageItem{ID: "cwi-multi", SliceID: "slice-multi", SourceScope: "dodItem", SourceID: "dod-001", TargetText: "共同判据"}
	multiChecks, err := CompileRuntimeSourceObligationChecks(multi, multiItem)
	if err != nil {
		t.Fatal(err)
	}
	multiItem.SourceObligationChecks = multiChecks
	if err := makeManifest(multiItem, []string{StepKindMCPToolCall}).Validate(); err == nil {
		t.Fatal("multi-obligation mcp/tool_call manifest without ValidationProofRequirement accepted")
	}
}
