package workorchruntimecontract

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/muidea/workorch/internal/pkg/common"
)

func retainedOrderMultiItemManifest(t *testing.T, items []RuntimeCoverageItem) RuntimeSemanticPlanManifest {
	t.Helper()
	base := semanticContractTestManifest(t)
	base.CoverageItems = append([]RuntimeCoverageItem(nil), items...)
	base.ProofObligations = make([]RuntimeSemanticProofObligation, 0, len(items))
	for _, item := range items {
		ob := RuntimeSemanticProofObligation{
			CoverageWorkItemID:    item.ID,
			DeclarationRef:        semanticTestDeclarationRef(item.ID),
			RequiredEvidenceKinds: []string{EvidenceKindStateChange},
		}
		base.ProofObligations = append(base.ProofObligations, ob)
	}
	base.Hash = StableRuntimeSemanticPlanManifestHash(base)
	if err := base.Validate(); err != nil {
		t.Fatalf("manifest.Validate: %v", err)
	}
	return base
}

func TestCompileRuntimeRetainedCoverageOrderProjectsSubsetAndValidatesAfterRetirement(t *testing.T) {
	itemsAll := []RuntimeCoverageItem{
		{ID: "cwi-001", SliceID: "slice-1", SourceScope: "dodItem", SourceID: "dod-001", TargetText: "one", Order: 1},
		{ID: "cwi-002", SliceID: "slice-1", SourceScope: "dodItem", SourceID: "dod-002", TargetText: "two", Order: 2},
		{ID: "cwi-003", SliceID: "slice-1", SourceScope: "dodItem", SourceID: "dod-003", TargetText: "three", Order: 3},
	}
	m1 := retainedOrderMultiItemManifest(t, itemsAll)
	// Prior LLM-authored ordinary order intentionally reverses 003 before 001 before 002.
	priorOrder := RuntimeSemanticPlanDocument{
		SchemaVersion:      RuntimeSemanticPlanDocumentSchemaCurrent,
		ManifestHash:       m1.Hash,
		DefinitionSeedHash: m1.DefinitionSeedHash,
		PlanStep:           RuntimeSemanticPlanStepCoverageOrder,
		CoverageOrder:      []common.CoverageWorkItemID{"cwi-003", "cwi-001", "cwi-002"},
	}
	if err := priorOrder.ValidateAgainstManifest(m1); err != nil {
		t.Fatalf("priorOrder.ValidateAgainstManifest: %v", err)
	}
	gen0 := RuntimeSemanticPlanningGeneration{
		RetiredAtStateRevision: 10,
		Reason:                 RuntimeSemanticPlanningRetirementImplementationPurpose,
		Snapshot: RuntimeSemanticPlanningLedger{
			SchemaVersion:         RuntimeSemanticPlanningLedgerSchemaCurrent,
			Phase:                 RuntimeSemanticPlanningOrderAccepted,
			DefinitionSeedHash:    m1.DefinitionSeedHash,
			Manifest:              &m1,
			StablePrefixHash:      "prefix-0",
			LogicalRequestID:      "req-0",
			CoverageOrderDocument: &priorOrder,
			Document:              &priorOrder,
			DocumentHash:          StableRuntimeSemanticPlanDocumentHash(priorOrder),
			PendingCoverageIDs:    []common.CoverageWorkItemID{"cwi-003", "cwi-001", "cwi-002"},
		},
	}

	// Only a purpose-choice generation would have ImplementationPurpose set, so also verify
	// a catalog-refresh retirement holding the prior ordinary order is reused cleanly.
	gen1 := RuntimeSemanticPlanningGeneration{
		RetiredAtStateRevision: 10,
		Reason:                 RuntimeSemanticPlanningRetirementCatalogRefresh,
		InvalidationSignatures: []string{"catalog-refresh-sig-1"},
		PrerequisiteIDs:        []string{m1.OwnerCatalogs[0].PrerequisiteID},
		Snapshot:               gen0.Snapshot,
	}
	history := []RuntimeSemanticPlanningGeneration{gen1}

	// PurposeChoiceOnly manifest must NOT reuse retained order.
	purposeManifest := retainedOrderMultiItemManifest(t, itemsAll[:2])
	purposeManifest.ProofObligations[0].ImplementationWork = &RuntimeSemanticImplementationWork{PurposeChoiceOnly: true}
	purposeManifest.Hash = StableRuntimeSemanticPlanManifestHash(purposeManifest)
	if _, _, ok := CompileRuntimeRetainedCoverageOrder(purposeManifest, history); ok {
		t.Fatal("PurposeChoiceOnly manifest bypassed semantic purpose choice")
	}

	// Subset manifest (cwi-001, cwi-003) preserves prior relative order: cwi-003, cwi-001.
	m2 := retainedOrderMultiItemManifest(t, []RuntimeCoverageItem{itemsAll[0], itemsAll[2]})
	doc2, compiled2, ok := CompileRuntimeRetainedCoverageOrder(m2, history)
	if !ok {
		t.Fatal("expected deterministic retained coverage order for subset manifest")
	}
	if compiled2.Rule != runtimeRetainedOrderRule {
		t.Fatalf("Rule = %q, want %q", compiled2.Rule, runtimeRetainedOrderRule)
	}
	if !reflect.DeepEqual(doc2.CoverageOrder, []common.CoverageWorkItemID{"cwi-003", "cwi-001"}) {
		t.Fatalf("projected order = %v, want [cwi-003 cwi-001]", doc2.CoverageOrder)
	}
	if err := compiled2.Validate(&m2, &doc2); err != nil {
		t.Fatalf("compiled2.Validate: %v", err)
	}
	if err := ValidateCompiledOrderProvenance(compiled2, history); err != nil {
		t.Fatalf("ValidateCompiledOrderProvenance: %v", err)
	}

	// Active ledger with retained_ordinary_order passes Validate() and JSON round-trip.
	activeLedger := RuntimeSemanticPlanningLedger{
		SchemaVersion:         RuntimeSemanticPlanningLedgerSchemaCurrent,
		Phase:                 RuntimeSemanticPlanningOrderAccepted,
		DefinitionSeedHash:    m2.DefinitionSeedHash,
		History:               history,
		Manifest:              &m2,
		StablePrefixHash:      "prefix-2",
		LogicalRequestID:      "req-2",
		CompiledOrder:         compiled2,
		CoverageOrderDocument: &doc2,
		Document:              &doc2,
		DocumentHash:          StableRuntimeSemanticPlanDocumentHash(doc2),
		PendingCoverageIDs:    []common.CoverageWorkItemID{"cwi-003", "cwi-001"},
	}
	if err := activeLedger.Validate(); err != nil {
		t.Fatalf("activeLedger.Validate: %v", err)
	}

	// Retiring the retained-order generation into History must STILL validate after JSON round-trip
	// (even though Snapshot.History is nil inside History).
	m3 := retainedOrderMultiItemManifest(t, []RuntimeCoverageItem{itemsAll[0], itemsAll[2]})
	retiredSnapshot := activeLedger.WithoutHistory()
	gen2 := RuntimeSemanticPlanningGeneration{
		RetiredAtStateRevision: 20,
		Reason:                 RuntimeSemanticPlanningRetirementCatalogRefresh,
		InvalidationSignatures: []string{"catalog-refresh-sig-2"},
		PrerequisiteIDs:        []string{m2.OwnerCatalogs[0].PrerequisiteID},
		Snapshot:               retiredSnapshot,
	}
	history2 := []RuntimeSemanticPlanningGeneration{gen1, gen2}
	doc3, compiled3, ok := CompileRuntimeRetainedCoverageOrder(m3, history2)
	if !ok {
		t.Fatal("expected retained order after prior retained generation retired")
	}
	chainedLedger := RuntimeSemanticPlanningLedger{
		SchemaVersion:         RuntimeSemanticPlanningLedgerSchemaCurrent,
		Phase:                 RuntimeSemanticPlanningOrderAccepted,
		DefinitionSeedHash:    m3.DefinitionSeedHash,
		History:               history2,
		Manifest:              &m3,
		StablePrefixHash:      "prefix-3",
		LogicalRequestID:      "req-3",
		CompiledOrder:         compiled3,
		CoverageOrderDocument: &doc3,
		Document:              &doc3,
		DocumentHash:          StableRuntimeSemanticPlanDocumentHash(doc3),
		PendingCoverageIDs:    []common.CoverageWorkItemID{"cwi-003", "cwi-001"},
	}
	rawJSON, err := json.Marshal(chainedLedger)
	if err != nil {
		t.Fatalf("json.Marshal: %v", err)
	}
	var roundTripped RuntimeSemanticPlanningLedger
	if err := json.Unmarshal(rawJSON, &roundTripped); err != nil {
		t.Fatalf("json.Unmarshal: %v", err)
	}
	if err := roundTripped.Validate(); err != nil {
		t.Fatalf("roundTripped.Validate: %v", err)
	}

	// Introducing a brand-new/reopened CWI not in prior order forces compiled=false.
	withNewItem := retainedOrderMultiItemManifest(t, append(append([]RuntimeCoverageItem(nil), itemsAll...), RuntimeCoverageItem{
		ID: "cwi-004", SliceID: "slice-2", SourceScope: "dodItem", SourceID: "dod-004", TargetText: "four", Order: 4,
	}))
	if _, _, ok := CompileRuntimeRetainedCoverageOrder(withNewItem, history2); ok {
		t.Fatal("new CWI absent from prior order should force fresh semantic coverage_order")
	}

	// Forged retained order with empty history must be rejected by ledger.Validate().
	forgedNoHistory := activeLedger.Clone()
	forgedNoHistory.History = nil
	if forgedNoHistory.Validate() == nil {
		t.Fatal("expected ledger.Validate to reject retained_ordinary_order without history")
	}

	// Mismatched SourceOrderHash must fail Validate().
	tampered := *compiled2
	tampered.SourceOrderHash = "tampered-hash"
	if ValidateCompiledOrderProvenance(&tampered, history) == nil {
		t.Fatal("expected ValidateCompiledOrderProvenance to reject tampered SourceOrderHash")
	}
	if err := activeLedger.Clone().Validate(); err != nil {
		t.Fatalf("clone validation: %v", err)
	}

	// Altered CoverageOrder must fail Validate().
	swappedDoc := doc2.Clone()
	swappedDoc.CoverageOrder = []common.CoverageWorkItemID{"cwi-001", "cwi-003"}
	if compiled2.Validate(&m2, &swappedDoc) == nil {
		t.Fatal("expected compiled2.Validate to reject reordered CoverageOrder")
	}
}

func TestRuntimeSemanticRetainedOrderAppendHistory(t *testing.T) {
	items := []RuntimeCoverageItem{
		{ID: "cwi-001", SliceID: "slice-1", SourceScope: "dodItem", SourceID: "dod-001", TargetText: "one", Order: 1},
		{ID: "cwi-002", SliceID: "slice-1", SourceScope: "dodItem", SourceID: "dod-002", TargetText: "two", Order: 2},
		{ID: "cwi-003", SliceID: "slice-1", SourceScope: "dodItem", SourceID: "dod-003", TargetText: "three", Order: 3},
	}
	m1 := retainedOrderMultiItemManifest(t, items)
	priorOrder := RuntimeSemanticPlanDocument{
		SchemaVersion:      RuntimeSemanticPlanDocumentSchemaCurrent,
		ManifestHash:       m1.Hash,
		DefinitionSeedHash: m1.DefinitionSeedHash,
		PlanStep:           RuntimeSemanticPlanStepCoverageOrder,
		CoverageOrder:      []common.CoverageWorkItemID{"cwi-003", "cwi-001", "cwi-002"},
	}
	gen1 := RuntimeSemanticPlanningGeneration{
		RetiredAtStateRevision: 10,
		Reason:                 RuntimeSemanticPlanningRetirementCatalogRefresh,
		InvalidationSignatures: []string{"catalog-refresh-sig-1"},
		PrerequisiteIDs:        []string{m1.OwnerCatalogs[0].PrerequisiteID},
		Snapshot: RuntimeSemanticPlanningLedger{
			SchemaVersion:         RuntimeSemanticPlanningLedgerSchemaCurrent,
			Phase:                 RuntimeSemanticPlanningOrderAccepted,
			DefinitionSeedHash:    m1.DefinitionSeedHash,
			Manifest:              &m1,
			StablePrefixHash:      "prefix-1",
			LogicalRequestID:      "req-1",
			CoverageOrderDocument: &priorOrder,
			Document:              &priorOrder,
			DocumentHash:          StableRuntimeSemanticPlanDocumentHash(priorOrder),
			PendingCoverageIDs:    []common.CoverageWorkItemID{"cwi-003", "cwi-001", "cwi-002"},
		},
	}
	m2 := retainedOrderMultiItemManifest(t, []RuntimeCoverageItem{items[0], items[2]})
	doc2, compiled2, ok := CompileRuntimeRetainedCoverageOrder(m2, []RuntimeSemanticPlanningGeneration{gen1})
	if !ok {
		t.Fatal("expected retained coverage order for subset manifest")
	}
	retiredRetainedGen := RuntimeSemanticPlanningGeneration{
		RetiredAtStateRevision: 20,
		Reason:                 RuntimeSemanticPlanningRetirementCatalogRefresh,
		InvalidationSignatures: []string{"catalog-refresh-sig-2"},
		PrerequisiteIDs:        []string{m2.OwnerCatalogs[0].PrerequisiteID},
		Snapshot: RuntimeSemanticPlanningLedger{
			SchemaVersion:         RuntimeSemanticPlanningLedgerSchemaCurrent,
			Phase:                 RuntimeSemanticPlanningOrderAccepted,
			DefinitionSeedHash:    m2.DefinitionSeedHash,
			Manifest:              &m2,
			StablePrefixHash:      "prefix-2",
			LogicalRequestID:      "req-2",
			CompiledOrder:         compiled2,
			CoverageOrderDocument: &doc2,
			Document:              &doc2,
			DocumentHash:          StableRuntimeSemanticPlanDocumentHash(doc2),
			PendingCoverageIDs:    []common.CoverageWorkItemID{"cwi-003", "cwi-001"},
		},
	}

	ledgerWithPriorOrdinary := RuntimeSemanticPlanningLedger{
		SchemaVersion:      RuntimeSemanticPlanningLedgerSchemaCurrent,
		Phase:              RuntimeSemanticPlanningRequired,
		DefinitionSeedHash: m2.DefinitionSeedHash,
		History:            []RuntimeSemanticPlanningGeneration{gen1},
	}
	appended, err := ledgerWithPriorOrdinary.AppendHistory(retiredRetainedGen)
	if err != nil {
		t.Fatalf("ledgerWithPriorOrdinary.AppendHistory: %v", err)
	}
	if appended.HistoryCount() != 2 {
		t.Fatalf("HistoryCount = %d, want 2", appended.HistoryCount())
	}

	ledgerWithoutPriorOrdinary := RuntimeSemanticPlanningLedger{
		SchemaVersion:      RuntimeSemanticPlanningLedgerSchemaCurrent,
		Phase:              RuntimeSemanticPlanningRequired,
		DefinitionSeedHash: m2.DefinitionSeedHash,
	}
	if _, err := ledgerWithoutPriorOrdinary.AppendHistory(retiredRetainedGen); err == nil {
		t.Fatal("expected ledgerWithoutPriorOrdinary.AppendHistory to fail with provenance error")
	}
}

func TestCompileRuntimeSingletonAndRetainedCoverageOrderValidation(t *testing.T) {
	items := []RuntimeCoverageItem{
		{ID: "cwi-001", SliceID: "slice-1", SourceScope: "dodItem", SourceID: "dod-001", TargetText: "one", Order: 1},
		{ID: "cwi-002", SliceID: "slice-1", SourceScope: "dodItem", SourceID: "dod-002", TargetText: "two", PrerequisiteCoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-001"}, Order: 2},
	}
	singletonManifest := retainedOrderMultiItemManifest(t, items[:1])
	// Un-trimmed manifest fields normalize cleanly and validate.
	untrimmed := singletonManifest.Clone()
	untrimmed.Hash = " " + untrimmed.Hash + " "
	untrimmed.DefinitionSeedHash = " " + untrimmed.DefinitionSeedHash + " "
	doc, ok := CompileRuntimeSingletonCoverageOrder(untrimmed)
	if !ok {
		t.Fatal("expected singleton order compile to normalize trimmed fields")
	}
	if err := NewRuntimeSemanticCompiledOrder(singletonManifest, doc).Validate(&singletonManifest, &doc); err != nil {
		t.Fatalf("singleton compiled order Validate: %v", err)
	}
	missingHash := singletonManifest.Clone()
	missingHash.Hash = ""
	if _, ok := CompileRuntimeSingletonCoverageOrder(missingHash); ok {
		t.Fatal("expected CompileRuntimeSingletonCoverageOrder to reject empty manifest hash")
	}
	missingSeedHash := singletonManifest.Clone()
	missingSeedHash.DefinitionSeedHash = ""
	if _, ok := CompileRuntimeSingletonCoverageOrder(missingSeedHash); ok {
		t.Fatal("expected CompileRuntimeSingletonCoverageOrder to reject empty definition seed hash")
	}

	// Prior order that puts dependent cwi-002 ahead of prerequisite cwi-001 must fail manifest validation.
	m2 := retainedOrderMultiItemManifest(t, items)
	badOrder := RuntimeSemanticPlanDocument{
		SchemaVersion:      RuntimeSemanticPlanDocumentSchemaCurrent,
		ManifestHash:       m2.Hash,
		DefinitionSeedHash: m2.DefinitionSeedHash,
		PlanStep:           RuntimeSemanticPlanStepCoverageOrder,
		CoverageOrder:      []common.CoverageWorkItemID{"cwi-002", "cwi-001"},
	}
	badHistory := []RuntimeSemanticPlanningGeneration{{
		RetiredAtStateRevision: 10,
		Reason:                 RuntimeSemanticPlanningRetirementCatalogRefresh,
		Snapshot: RuntimeSemanticPlanningLedger{
			SchemaVersion:         RuntimeSemanticPlanningLedgerSchemaCurrent,
			Phase:                 RuntimeSemanticPlanningOrderAccepted,
			DefinitionSeedHash:    m2.DefinitionSeedHash,
			Manifest:              &m2,
			CoverageOrderDocument: &badOrder,
			Document:              &badOrder,
			DocumentHash:          StableRuntimeSemanticPlanDocumentHash(badOrder),
		},
	}}
	if _, _, ok := CompileRuntimeRetainedCoverageOrder(m2, badHistory); ok {
		t.Fatal("expected CompileRuntimeRetainedCoverageOrder to reject prior order violating manifest prerequisite ordering")
	}
}

func TestCompileRuntimeRetainedComposedCoverageOrderAndProvenance(t *testing.T) {
	items := []RuntimeCoverageItem{
		{ID: "cwi-001", SliceID: "slice-1", SourceScope: "dodItem", SourceID: "dod-001", TargetText: "one", Order: 1},
		{ID: "cwi-002", SliceID: "slice-1", SourceScope: "dodItem", SourceID: "dod-002", TargetText: "two", Order: 2},
		{ID: "cwi-003", SliceID: "slice-2", SourceScope: "dodItem", SourceID: "dod-003", TargetText: "three", Order: 3},
		{ID: "cwi-004", SliceID: "slice-2", SourceScope: "dodItem", SourceID: "dod-004", TargetText: "four", PrerequisiteCoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-001"}, Order: 4},
	}
	mA := retainedOrderMultiItemManifest(t, items[:2])
	docA := RuntimeSemanticPlanDocument{
		SchemaVersion: RuntimeSemanticPlanDocumentSchemaCurrent, ManifestHash: mA.Hash, DefinitionSeedHash: mA.DefinitionSeedHash,
		PlanStep: RuntimeSemanticPlanStepCoverageOrder, CoverageOrder: []common.CoverageWorkItemID{"cwi-002", "cwi-001"},
	}
	mB := retainedOrderMultiItemManifest(t, items[2:3])
	docB := RuntimeSemanticPlanDocument{
		SchemaVersion: RuntimeSemanticPlanDocumentSchemaCurrent, ManifestHash: mB.Hash, DefinitionSeedHash: mB.DefinitionSeedHash,
		PlanStep: RuntimeSemanticPlanStepCoverageOrder, CoverageOrder: []common.CoverageWorkItemID{"cwi-003"},
	}
	history := []RuntimeSemanticPlanningGeneration{
		{
			RetiredAtStateRevision: 10,
			Reason:                 RuntimeSemanticPlanningRetirementCatalogRefresh,
			Snapshot: RuntimeSemanticPlanningLedger{
				SchemaVersion: RuntimeSemanticPlanningLedgerSchemaCurrent, Phase: RuntimeSemanticPlanningOrderAccepted,
				DefinitionSeedHash: mA.DefinitionSeedHash, Manifest: &mA, CoverageOrderDocument: &docA,
				Document: &docA, DocumentHash: StableRuntimeSemanticPlanDocumentHash(docA),
			},
		},
		{
			RetiredAtStateRevision: 20,
			Reason:                 RuntimeSemanticPlanningRetirementCatalogRefresh,
			Snapshot: RuntimeSemanticPlanningLedger{
				SchemaVersion: RuntimeSemanticPlanningLedgerSchemaCurrent, Phase: RuntimeSemanticPlanningOrderAccepted,
				DefinitionSeedHash: mB.DefinitionSeedHash, Manifest: &mB, CoverageOrderDocument: &docB,
				Document: &docB, DocumentHash: StableRuntimeSemanticPlanDocumentHash(docB),
			},
		},
	}

	// Cross-generation union of items present in history compiles with zero LLM.
	mUnion := retainedOrderMultiItemManifest(t, items[:3])
	unionDoc, unionCompiled, ok := CompileRuntimeRetainedCoverageOrder(mUnion, history)
	if !ok || unionCompiled == nil || unionCompiled.Rule != runtimeRetainedComposedOrderRule {
		t.Fatalf("expected retained_composed_ordinary_order, got ok=%t compiled=%+v", ok, unionCompiled)
	}
	if len(unionCompiled.SourceOrderHashes) != 2 {
		t.Fatalf("expected 2 SourceOrderHashes, got %+v", unionCompiled.SourceOrderHashes)
	}
	if err := unionCompiled.Validate(&mUnion, &unionDoc); err != nil {
		t.Fatalf("unionCompiled.Validate: %v", err)
	}
	if err := ValidateCompiledOrderProvenanceWithManifest(unionCompiled, &mUnion, history); err != nil {
		t.Fatalf("ValidateCompiledOrderProvenanceWithManifest: %v", err)
	}

	// With unseen item cwi-004 WITHOUT carryover: must return false.
	mWithNew := retainedOrderMultiItemManifest(t, items)
	if _, _, ok := CompileRuntimeRetainedCoverageOrder(mWithNew, history); ok {
		t.Fatal("expected unseen non-carryover item cwi-004 to reject composed order")
	}

	// With unseen item cwi-004 backed by verified PredecessorCarryover: compiles deterministically and respects prerequisite cwi-001 -> cwi-004.
	coverageWithCarryover := []RuntimeCoverageItemFact{{
		ID: "cwi-004",
		PredecessorCarryover: &RuntimePredecessorCarryoverProof{
			OriginRunID: "run-prev",
		},
	}}
	coDoc, coCompiled, ok := CompileRuntimeRetainedCoverageOrderWithCarryover(mWithNew, history, coverageWithCarryover)
	if !ok || coCompiled == nil || coCompiled.Rule != runtimeRetainedComposedOrderRule {
		t.Fatalf("expected composed order with carryover item, got ok=%t compiled=%+v", ok, coCompiled)
	}
	if err := ValidateCompiledOrderProvenanceWithManifest(coCompiled, &mWithNew, history); err != nil {
		t.Fatalf("ValidateCompiledOrderProvenanceWithManifest(carryover): %v", err)
	}
	coLedger := RuntimeSemanticPlanningLedger{
		SchemaVersion:         RuntimeSemanticPlanningLedgerSchemaCurrent,
		Phase:                 RuntimeSemanticPlanningOrderAccepted,
		DefinitionSeedHash:    mWithNew.DefinitionSeedHash,
		Manifest:              &mWithNew,
		CompiledOrder:         coCompiled,
		CoverageOrderDocument: &coDoc,
		Document:              &coDoc,
		DocumentHash:          StableRuntimeSemanticPlanDocumentHash(coDoc),
		History:               history,
	}
	if err := ValidateRuntimeSemanticCarryoverCompiledOrderProvenance(coLedger, coverageWithCarryover); err != nil {
		t.Fatalf("ValidateRuntimeSemanticCarryoverCompiledOrderProvenance(valid): %v", err)
	}
	// Negative: removing carryover backing fails ValidateRuntimeSemanticCarryoverCompiledOrderProvenance.
	if err := ValidateRuntimeSemanticCarryoverCompiledOrderProvenance(coLedger, nil); err == nil {
		t.Fatal("expected ValidateRuntimeSemanticCarryoverCompiledOrderProvenance to reject unseen item without carryover")
	}
	// Negative: empty history returns false.
	if _, _, ok := CompileRuntimeRetainedCoverageOrderWithCarryover(mWithNew, nil, coverageWithCarryover); ok {
		t.Fatal("expected empty history to reject composed order")
	}
	// Negative: tampered SourceOrderHashes fails provenance.
	badHash := *coCompiled
	badHash.SourceOrderHashes = []string{"forged-hash"}
	if ValidateCompiledOrderProvenanceWithManifest(&badHash, &mWithNew, history) == nil {
		t.Fatal("expected forged SourceOrderHashes to fail provenance")
	}
	// Negative: tampered SourceCoverageOrder fails provenance recomputation.
	badOrder := *unionCompiled
	badOrder.SourceCoverageOrder = []common.CoverageWorkItemID{"cwi-001", "cwi-002", "cwi-003"}
	if ValidateCompiledOrderProvenanceWithManifest(&badOrder, &mUnion, history) == nil {
		t.Fatal("expected tampered SourceCoverageOrder to fail provenance")
	}
	// Negative: duplicate or empty SourceOrderHashes fails persisted ledger validation.
	dupHashLedger := coLedger.Clone()
	dupHashOrder := dupHashLedger.CompiledOrder.Clone()
	dupHashOrder.SourceOrderHashes = append(dupHashOrder.SourceOrderHashes, dupHashOrder.SourceOrderHashes[0])
	dupHashLedger.CompiledOrder = &dupHashOrder
	if err := dupHashLedger.Validate(); err == nil {
		t.Fatal("expected duplicate SourceOrderHashes to fail ledger validation")
	}
	emptyHashLedger := coLedger.Clone()
	emptyHashOrder := emptyHashLedger.CompiledOrder.Clone()
	emptyHashOrder.SourceOrderHashes = append(emptyHashOrder.SourceOrderHashes, "   ")
	emptyHashLedger.CompiledOrder = &emptyHashOrder
	if err := emptyHashLedger.Validate(); err == nil {
		t.Fatal("expected empty/whitespace SourceOrderHashes to fail ledger validation")
	}
}

func TestRuntimeImplementationWorkAwaitingTerminalProofAfterEffect(t *testing.T) {
	cwi := common.CoverageWorkItemID("cwi-impl")
	// 1. Direct terminal_proof with zero implementation_effect rounds -> false.
	noEffect := RuntimeImplementationWorkLedger{
		PurposeChoices: []RuntimeImplementationWorkPurposeChoice{
			{CoverageWorkItemID: cwi, ScopeRequestID: "scope-1", Purpose: RuntimeImplementationWorkPurposeTerminal},
		},
	}
	if RuntimeImplementationWorkAwaitingTerminalProofAfterEffect(noEffect, RuntimeSemanticPlanningLedger{}, cwi) {
		t.Fatal("expected zero-round terminal_proof NOT to report awaiting effect validation")
	}

	// 2. Completed effect round followed by terminal_proof -> true.
	withEffect := RuntimeImplementationWorkLedger{
		PurposeChoices: []RuntimeImplementationWorkPurposeChoice{
			{CoverageWorkItemID: cwi, ScopeRequestID: "scope-1", Purpose: RuntimeImplementationWorkPurposeEffect},
			{CoverageWorkItemID: cwi, ScopeRequestID: "scope-2", Purpose: RuntimeImplementationWorkPurposeTerminal},
		},
		Rounds: []RuntimeImplementationWorkRound{
			{
				CoverageWorkItemID:      cwi,
				ScopeRequest:            RuntimeImplementationWorkScopeRequest{RequestID: "scope-1"},
				CompletedReceiptSetHash: "receipt-set-1",
			},
		},
	}
	if !RuntimeImplementationWorkAwaitingTerminalProofAfterEffect(withEffect, RuntimeSemanticPlanningLedger{}, cwi) {
		t.Fatal("expected completed effect + terminal_proof to report awaiting effect validation")
	}

	// 3. Reopened implementation work watermark resets until a fresh post-reopen effect + terminal_proof occurs.
	reopened := withEffect
	reopened.Reopens = []RuntimeImplementationWorkReopen{
		{CoverageWorkItemID: cwi, AfterPurposeChoiceCount: 2},
	}
	reopened.PurposeChoices = append(reopened.PurposeChoices, RuntimeImplementationWorkPurposeChoice{
		CoverageWorkItemID: cwi, ScopeRequestID: "scope-3", Purpose: RuntimeImplementationWorkPurposeTerminal,
	})
	if RuntimeImplementationWorkAwaitingTerminalProofAfterEffect(reopened, RuntimeSemanticPlanningLedger{}, cwi) {
		t.Fatal("expected post-reopen watermark to exclude pre-reopen effect round")
	}

	// 4. Empty ScopeRequest.RequestID / ScopeRequestID must never falsely match.
	emptyReqID := RuntimeImplementationWorkLedger{
		PurposeChoices: []RuntimeImplementationWorkPurposeChoice{
			{CoverageWorkItemID: cwi, ScopeRequestID: "", Purpose: RuntimeImplementationWorkPurposeEffect},
			{CoverageWorkItemID: cwi, ScopeRequestID: "scope-term", Purpose: RuntimeImplementationWorkPurposeTerminal},
		},
		Rounds: []RuntimeImplementationWorkRound{
			{
				CoverageWorkItemID:      cwi,
				ScopeRequest:            RuntimeImplementationWorkScopeRequest{RequestID: ""},
				CompletedReceiptSetHash: "receipt-set-empty",
			},
		},
	}
	if RuntimeImplementationWorkAwaitingTerminalProofAfterEffect(emptyReqID, RuntimeSemanticPlanningLedger{}, cwi) {
		t.Fatal("expected empty RequestID NOT to match completed effect scope")
	}

	// 5. Completed InputRevision effect round after direct terminal_proof -> true (until later reopen).
	inputRevEffect := RuntimeImplementationWorkLedger{
		PurposeChoices: []RuntimeImplementationWorkPurposeChoice{
			{CoverageWorkItemID: cwi, ScopeRequestID: "scope-term-1", Purpose: RuntimeImplementationWorkPurposeTerminal},
			{CoverageWorkItemID: cwi, ScopeRequestID: "scope-rev-effect", Purpose: RuntimeImplementationWorkPurposeEffect},
		},
		Rounds: []RuntimeImplementationWorkRound{
			{
				CoverageWorkItemID: cwi,
				ScopeRequest: RuntimeImplementationWorkScopeRequest{
					RequestID:     "scope-rev-effect",
					InputRevision: &RuntimeValidationInputRevision{SourceManifestHash: "rev-manifest-1", Binding: RuntimeValidationProofRequirementBinding{CoverageWorkItemID: cwi}},
				},
				CompletedReceiptSetHash: "receipt-set-rev",
			},
		},
	}
	if !RuntimeImplementationWorkAwaitingTerminalProofAfterEffect(inputRevEffect, RuntimeSemanticPlanningLedger{}, cwi) {
		t.Fatal("expected completed InputRevision effect round after terminal_proof to report awaiting effect validation")
	}
	inputRevEffect.Reopens = []RuntimeImplementationWorkReopen{
		{CoverageWorkItemID: cwi, AfterPurposeChoiceCount: 2},
	}
	inputRevEffect.PurposeChoices = append(inputRevEffect.PurposeChoices, RuntimeImplementationWorkPurposeChoice{
		CoverageWorkItemID: cwi, ScopeRequestID: "scope-term-2", Purpose: RuntimeImplementationWorkPurposeTerminal,
	})
	if RuntimeImplementationWorkAwaitingTerminalProofAfterEffect(inputRevEffect, RuntimeSemanticPlanningLedger{}, cwi) {
		t.Fatal("expected later reopen watermark to exclude earlier InputRevision effect round")
	}
}

func TestCompileRuntimeRetainedCoverageOrderAllowsTerminalProofAndRejectsEffect(t *testing.T) {
	items := []RuntimeCoverageItem{
		{ID: "cwi-001", SliceID: "slice-1", SourceScope: "dodItem", SourceID: "dod-001", TargetText: "one", Order: 1},
		{ID: "cwi-002", SliceID: "slice-1", SourceScope: "dodItem", SourceID: "dod-002", TargetText: "two", Order: 2},
		{ID: "cwi-003", SliceID: "slice-1", SourceScope: "dodItem", SourceID: "dod-003", TargetText: "three", Order: 3},
	}
	makeSingleGen := func(id common.CoverageWorkItemID, purpose RuntimeImplementationWorkPurpose, rev uint64) RuntimeSemanticPlanningGeneration {
		m := retainedOrderMultiItemManifest(t, []RuntimeCoverageItem{items[0]})
		for _, item := range items {
			if item.ID == id {
				m = retainedOrderMultiItemManifest(t, []RuntimeCoverageItem{item})
				break
			}
		}
		doc := RuntimeSemanticPlanDocument{
			SchemaVersion:         RuntimeSemanticPlanDocumentSchemaCurrent,
			ManifestHash:          m.Hash,
			DefinitionSeedHash:    m.DefinitionSeedHash,
			PlanStep:              RuntimeSemanticPlanStepCoverageOrder,
			CoverageOrder:         []common.CoverageWorkItemID{id},
			ImplementationPurpose: purpose,
		}
		return RuntimeSemanticPlanningGeneration{
			RetiredAtStateRevision: rev,
			Reason:                 RuntimeSemanticPlanningRetirementCWIReopened,
			Snapshot: RuntimeSemanticPlanningLedger{
				SchemaVersion:         RuntimeSemanticPlanningLedgerSchemaCurrent,
				Phase:                 RuntimeSemanticPlanningOrderAccepted,
				DefinitionSeedHash:    m.DefinitionSeedHash,
				Manifest:              &m,
				StablePrefixHash:      "prefix-" + string(id),
				LogicalRequestID:      "req-" + string(id),
				CoverageOrderDocument: &doc,
				Document:              &doc,
				DocumentHash:          StableRuntimeSemanticPlanDocumentHash(doc),
				PendingCoverageIDs:    []common.CoverageWorkItemID{id},
			},
		}
	}

	// terminal_proof generations compose cleanly for Wave 1 retained ordering.
	history := []RuntimeSemanticPlanningGeneration{
		makeSingleGen("cwi-001", RuntimeImplementationWorkPurposeTerminal, 10),
		makeSingleGen("cwi-002", RuntimeImplementationWorkPurposeTerminal, 20),
	}
	wave1 := retainedOrderMultiItemManifest(t, items[:2])
	doc, compiled, ok := CompileRuntimeRetainedCoverageOrderWithCarryover(wave1, history, nil)
	if !ok || compiled == nil {
		t.Fatal("expected terminal_proof generations to compose into Wave 1 retained order")
	}
	if compiled.Rule != runtimeRetainedComposedOrderRule {
		t.Fatalf("Rule = %q, want %q", compiled.Rule, runtimeRetainedComposedOrderRule)
	}
	if err := compiled.Validate(&wave1, &doc); err != nil {
		t.Fatalf("compiled.Validate: %v", err)
	}
	if err := ValidateCompiledOrderProvenanceWithManifest(compiled, &wave1, history); err != nil {
		t.Fatalf("ValidateCompiledOrderProvenanceWithManifest: %v", err)
	}
	ledger := RuntimeSemanticPlanningLedger{
		SchemaVersion:         RuntimeSemanticPlanningLedgerSchemaCurrent,
		Phase:                 RuntimeSemanticPlanningOrderAccepted,
		DefinitionSeedHash:    wave1.DefinitionSeedHash,
		History:               history,
		Manifest:              &wave1,
		CompiledOrder:         compiled,
		CoverageOrderDocument: &doc,
		Document:              &doc,
		DocumentHash:          StableRuntimeSemanticPlanDocumentHash(doc),
		PendingCoverageIDs:    slicesCloneIDs(doc.CoverageOrder),
	}
	if err := ValidateRuntimeSemanticCarryoverCompiledOrderProvenance(ledger, nil); err != nil {
		t.Fatalf("ValidateRuntimeSemanticCarryoverCompiledOrderProvenance: %v", err)
	}

	// implementation_work (effect) generations must remain excluded as order sources.
	effectOnly := []RuntimeSemanticPlanningGeneration{
		makeSingleGen("cwi-001", RuntimeImplementationWorkPurposeEffect, 10),
		makeSingleGen("cwi-002", RuntimeImplementationWorkPurposeEffect, 20),
	}
	if _, _, ok := CompileRuntimeRetainedCoverageOrderWithCarryover(wave1, effectOnly, nil); ok {
		t.Fatal("effect-purpose order documents must not serve as retained order sources")
	}

	// Brand-new unseen cwi-003 without PredecessorCarryover must still return false.
	withUnseen := retainedOrderMultiItemManifest(t, items)
	if _, _, ok := CompileRuntimeRetainedCoverageOrderWithCarryover(withUnseen, history, nil); ok {
		t.Fatal("unseen CWI without carryover must force fresh semantic coverage_order")
	}
}

func slicesCloneIDs(in []common.CoverageWorkItemID) []common.CoverageWorkItemID {
	out := make([]common.CoverageWorkItemID, len(in))
	copy(out, in)
	return out
}
