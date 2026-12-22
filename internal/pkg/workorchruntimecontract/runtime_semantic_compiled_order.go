package workorchruntimecontract

import (
	"fmt"
	"reflect"
	"slices"
	"strings"

	"github.com/muidea/workorch/internal/pkg/common"
)

// RuntimeSemanticCompiledOrder records code origin, never provider provenance,
// review approval, proof feasibility or execution/validation credit.
type RuntimeSemanticCompiledOrder struct {
	Rule                string
	ManifestHash        string
	DocumentHash        string
	SourceOrderHash     string                      `json:",omitempty"`
	SourceOrderHashes   []string                    `json:",omitempty"`
	SourceCoverageOrder []common.CoverageWorkItemID `json:",omitempty"`
}

const (
	runtimeSingletonOrderRule        = "singleton_ordinary_order"
	runtimeRetainedOrderRule         = "retained_ordinary_order"
	runtimeRetainedComposedOrderRule = "retained_composed_ordinary_order"
)

func (o RuntimeSemanticCompiledOrder) Normalized() RuntimeSemanticCompiledOrder {
	o.Rule = strings.TrimSpace(o.Rule)
	o.ManifestHash = strings.TrimSpace(o.ManifestHash)
	o.DocumentHash = strings.TrimSpace(o.DocumentHash)
	o.SourceOrderHash = strings.TrimSpace(o.SourceOrderHash)
	if len(o.SourceOrderHashes) != 0 {
		hashes := make([]string, 0, len(o.SourceOrderHashes))
		seen := make(map[string]struct{}, len(o.SourceOrderHashes))
		for _, h := range o.SourceOrderHashes {
			h = strings.TrimSpace(h)
			if h == "" {
				continue
			}
			if _, dup := seen[h]; dup {
				continue
			}
			seen[h] = struct{}{}
			hashes = append(hashes, h)
		}
		o.SourceOrderHashes = hashes
	}
	o.SourceCoverageOrder = normalizeOrderedCoverageWorkItemIDs(o.SourceCoverageOrder)
	return o
}

func (o RuntimeSemanticCompiledOrder) Clone() RuntimeSemanticCompiledOrder {
	o.SourceOrderHashes = slices.Clone(o.SourceOrderHashes)
	o.SourceCoverageOrder = slices.Clone(o.SourceCoverageOrder)
	return o
}

func CompileRuntimeSingletonCoverageOrder(m RuntimeSemanticPlanManifest) (RuntimeSemanticPlanDocument, bool) {
	m = m.Normalized()
	if len(m.CoverageItems) != 1 || m.Hash == "" || m.DefinitionSeedHash == "" ||
		m.CoverageItems[0].ID == "" || RuntimeSemanticPurposeChoice(m, RuntimeSemanticPlanStepCoverageOrder) {
		return RuntimeSemanticPlanDocument{}, false
	}
	return RuntimeSemanticPlanDocument{
		SchemaVersion:      RuntimeSemanticPlanDocumentSchemaCurrent,
		ManifestHash:       m.Hash,
		DefinitionSeedHash: m.DefinitionSeedHash,
		PlanStep:           RuntimeSemanticPlanStepCoverageOrder,
		CoverageOrder:      []common.CoverageWorkItemID{m.CoverageItems[0].ID},
	}, true
}

func CompileRuntimeRetainedCoverageOrder(m RuntimeSemanticPlanManifest, history []RuntimeSemanticPlanningGeneration) (RuntimeSemanticPlanDocument, *RuntimeSemanticCompiledOrder, bool) {
	return CompileRuntimeRetainedCoverageOrderWithCarryover(m, history, nil)
}

func isRuntimeRetainedOrderSourcePurpose(purpose RuntimeImplementationWorkPurpose) bool {
	return purpose == "" || purpose == RuntimeImplementationWorkPurposeTerminal
}

// CompileRuntimeRetainedCoverageOrderWithCarryover tries single-generation
// superset retention first, then composes across multiple prior accepted
// ordinary or terminal_proof CoverageOrderDocuments. Items absent from prior
// order history are accepted ONLY when backed by a verified
// PredecessorCarryover record in coverage; brand-new unseen CWIs still return
// false for fresh LLM ordering.
func CompileRuntimeRetainedCoverageOrderWithCarryover(m RuntimeSemanticPlanManifest, history []RuntimeSemanticPlanningGeneration, coverage []RuntimeCoverageItemFact) (RuntimeSemanticPlanDocument, *RuntimeSemanticCompiledOrder, bool) {
	if len(m.CoverageItems) <= 1 || RuntimeSemanticPurposeChoice(m, RuntimeSemanticPlanStepCoverageOrder) || m.FailureInputReview != nil {
		return RuntimeSemanticPlanDocument{}, nil, false
	}
	// First try exact single-generation superset retention (unchanged contract & hash).
	for idx := len(history) - 1; idx >= 0; idx-- {
		priorDoc := history[idx].Snapshot.CoverageOrderDocument
		if priorDoc == nil || !isRuntimeRetainedOrderSourcePurpose(priorDoc.ImplementationPurpose) || len(priorDoc.CoverageOrder) == 0 {
			continue
		}
		doc, ok := compileRuntimeRetainedCoverageOrderFromSource(m, priorDoc.CoverageOrder)
		if !ok {
			continue
		}
		return doc, &RuntimeSemanticCompiledOrder{
			Rule:                runtimeRetainedOrderRule,
			ManifestHash:        strings.TrimSpace(m.Hash),
			DocumentHash:        StableRuntimeSemanticPlanDocumentHash(doc),
			SourceOrderHash:     StableRuntimeSemanticPlanCoverageOrderHash(*priorDoc),
			SourceCoverageOrder: slices.Clone(priorDoc.CoverageOrder),
		}, true
	}
	// Fallback: deterministically compose across multiple prior ordinary order
	// documents (plus manifest declaration order for verified carried-over items
	// never previously ordered in this Run), respecting prerequisite topology.
	return compileRuntimeRetainedComposedCoverageOrder(m, history, coverage, false)
}

func compileRuntimeRetainedComposedCoverageOrder(m RuntimeSemanticPlanManifest, history []RuntimeSemanticPlanningGeneration, coverage []RuntimeCoverageItemFact, allowUnseenForRevalidation bool) (RuntimeSemanticPlanDocument, *RuntimeSemanticCompiledOrder, bool) {
	m = m.Normalized()
	if len(m.CoverageItems) <= 1 || m.Hash == "" || m.DefinitionSeedHash == "" ||
		RuntimeSemanticPurposeChoice(m, RuntimeSemanticPlanStepCoverageOrder) || m.FailureInputReview != nil || len(history) == 0 {
		return RuntimeSemanticPlanDocument{}, nil, false
	}
	wanted := make(map[common.CoverageWorkItemID]RuntimeCoverageItem, len(m.CoverageItems))
	for _, item := range m.CoverageItems {
		id := common.CoverageWorkItemID(strings.TrimSpace(string(item.ID)))
		if id == "" {
			return RuntimeSemanticPlanDocument{}, nil, false
		}
		if _, dup := wanted[id]; dup {
			return RuntimeSemanticPlanDocument{}, nil, false
		}
		wanted[id] = item
	}
	// Compose order newest-first from accepted ordinary and terminal_proof CoverageOrderDocuments.
	composed := make([]common.CoverageWorkItemID, 0, len(wanted))
	seen := make(map[common.CoverageWorkItemID]struct{}, len(wanted))
	sourceHashes := make([]string, 0)
	seenHashes := make(map[string]struct{})
	for idx := len(history) - 1; idx >= 0; idx-- {
		priorDoc := history[idx].Snapshot.CoverageOrderDocument
		if priorDoc == nil || !isRuntimeRetainedOrderSourcePurpose(priorDoc.ImplementationPurpose) || len(priorDoc.CoverageOrder) == 0 {
			continue
		}
		contributed := false
		priorRank := make(map[common.CoverageWorkItemID]int)
		for _, rawID := range priorDoc.CoverageOrder {
			id := common.CoverageWorkItemID(strings.TrimSpace(string(rawID)))
			if id == "" {
				continue
			}
			if _, isWanted := wanted[id]; !isWanted {
				continue
			}
			if _, dup := priorRank[id]; !dup {
				priorRank[id] = len(priorRank)
			}
			if _, already := seen[id]; already {
				continue
			}
			seen[id] = struct{}{}
			composed = append(composed, id)
			contributed = true
		}
		// Never silently repair an individual prior order that violated
		// prerequisite ordering among wanted items it declared.
		for id, r := range priorRank {
			for _, prereq := range wanted[id].PrerequisiteCoverageWorkItemIDs {
				prereq = common.CoverageWorkItemID(strings.TrimSpace(string(prereq)))
				if pr, ok := priorRank[prereq]; ok && pr > r {
					return RuntimeSemanticPlanDocument{}, nil, false
				}
			}
		}
		if contributed {
			h := StableRuntimeSemanticPlanCoverageOrderHash(*priorDoc)
			if _, dup := seenHashes[h]; !dup {
				seenHashes[h] = struct{}{}
				sourceHashes = append(sourceHashes, h)
			}
		}
	}
	// Require at least one prior ordinary order document so brand-new Runs
	// without planning history still consult the LLM for initial ordering.
	if len(sourceHashes) == 0 {
		return RuntimeSemanticPlanDocument{}, nil, false
	}
	// Append any remaining wanted items ONLY if every remaining item carries a
	// verified PredecessorCarryover record (never bypass initial LLM ordering
	// for brand-new unseen CWIs).
	remaining := make([]RuntimeCoverageItem, 0, len(wanted)-len(composed))
	carryoverByID := make(map[common.CoverageWorkItemID]bool, len(coverage))
	for _, row := range coverage {
		if row.PredecessorCarryover != nil && row.PredecessorCarryover.OriginRunID != "" {
			carryoverByID[row.ID] = true
		}
	}
	for _, item := range m.CoverageItems {
		if _, already := seen[item.ID]; !already {
			if !allowUnseenForRevalidation && !carryoverByID[item.ID] {
				return RuntimeSemanticPlanDocument{}, nil, false
			}
			remaining = append(remaining, item)
		}
	}
	slices.SortFunc(remaining, func(a, b RuntimeCoverageItem) int {
		if a.Order != b.Order {
			if a.Order < b.Order {
				return -1
			}
			return 1
		}
		return strings.Compare(string(a.ID), string(b.ID))
	})
	for _, item := range remaining {
		composed = append(composed, item.ID)
	}
	// Stable topological sort respecting PrerequisiteCoverageWorkItemIDs within wanted.
	rank := make(map[common.CoverageWorkItemID]int, len(composed))
	for i, id := range composed {
		rank[id] = i
	}
	inDegree := make(map[common.CoverageWorkItemID]int, len(wanted))
	dependents := make(map[common.CoverageWorkItemID][]common.CoverageWorkItemID, len(wanted))
	for id, item := range wanted {
		seenPrereq := make(map[common.CoverageWorkItemID]struct{}, len(item.PrerequisiteCoverageWorkItemIDs))
		for _, prereq := range item.PrerequisiteCoverageWorkItemIDs {
			prereq = common.CoverageWorkItemID(strings.TrimSpace(string(prereq)))
			if prereq == "" || prereq == id {
				continue
			}
			if _, inWanted := wanted[prereq]; !inWanted {
				continue
			}
			if _, dup := seenPrereq[prereq]; dup {
				continue
			}
			seenPrereq[prereq] = struct{}{}
			inDegree[id]++
			dependents[prereq] = append(dependents[prereq], id)
		}
	}
	ready := make([]common.CoverageWorkItemID, 0, len(wanted))
	for _, id := range composed {
		if inDegree[id] == 0 {
			ready = append(ready, id)
		}
	}
	ordered := make([]common.CoverageWorkItemID, 0, len(wanted))
	for len(ready) > 0 {
		// Pick lowest composed rank among currently ready items.
		bestIdx := 0
		for i := 1; i < len(ready); i++ {
			if rank[ready[i]] < rank[ready[bestIdx]] {
				bestIdx = i
			}
		}
		curr := ready[bestIdx]
		ready = append(ready[:bestIdx], ready[bestIdx+1:]...)
		ordered = append(ordered, curr)
		for _, dep := range dependents[curr] {
			inDegree[dep]--
			if inDegree[dep] == 0 {
				ready = append(ready, dep)
			}
		}
	}
	if len(ordered) != len(wanted) {
		return RuntimeSemanticPlanDocument{}, nil, false
	}
	doc := RuntimeSemanticPlanDocument{
		SchemaVersion:      RuntimeSemanticPlanDocumentSchemaCurrent,
		ManifestHash:       m.Hash,
		DefinitionSeedHash: m.DefinitionSeedHash,
		PlanStep:           RuntimeSemanticPlanStepCoverageOrder,
		CoverageOrder:      ordered,
	}
	if err := doc.ValidateAgainstManifest(m); err != nil {
		return RuntimeSemanticPlanDocument{}, nil, false
	}
	return doc, &RuntimeSemanticCompiledOrder{
		Rule:                runtimeRetainedComposedOrderRule,
		ManifestHash:        strings.TrimSpace(m.Hash),
		DocumentHash:        StableRuntimeSemanticPlanDocumentHash(doc),
		SourceOrderHashes:   sourceHashes,
		SourceCoverageOrder: slices.Clone(ordered),
	}, true
}

func compileRuntimeRetainedCoverageOrderFromSource(m RuntimeSemanticPlanManifest, sourceOrder []common.CoverageWorkItemID) (RuntimeSemanticPlanDocument, bool) {
	m = m.Normalized()
	if len(m.CoverageItems) <= 1 || m.Hash == "" || m.DefinitionSeedHash == "" ||
		RuntimeSemanticPurposeChoice(m, RuntimeSemanticPlanStepCoverageOrder) || m.FailureInputReview != nil || len(sourceOrder) == 0 {
		return RuntimeSemanticPlanDocument{}, false
	}
	wanted := make(map[common.CoverageWorkItemID]struct{}, len(m.CoverageItems))
	for _, item := range m.CoverageItems {
		id := common.CoverageWorkItemID(strings.TrimSpace(string(item.ID)))
		if id == "" {
			return RuntimeSemanticPlanDocument{}, false
		}
		if _, dup := wanted[id]; dup {
			return RuntimeSemanticPlanDocument{}, false
		}
		wanted[id] = struct{}{}
	}
	projected := make([]common.CoverageWorkItemID, 0, len(wanted))
	seenInSource := make(map[common.CoverageWorkItemID]struct{}, len(sourceOrder))
	for _, id := range sourceOrder {
		id = common.CoverageWorkItemID(strings.TrimSpace(string(id)))
		if id == "" {
			return RuntimeSemanticPlanDocument{}, false
		}
		if _, dup := seenInSource[id]; dup {
			return RuntimeSemanticPlanDocument{}, false
		}
		seenInSource[id] = struct{}{}
		if _, ok := wanted[id]; ok {
			projected = append(projected, id)
		}
	}
	if len(projected) != len(wanted) {
		return RuntimeSemanticPlanDocument{}, false
	}
	doc := RuntimeSemanticPlanDocument{
		SchemaVersion:      RuntimeSemanticPlanDocumentSchemaCurrent,
		ManifestHash:       m.Hash,
		DefinitionSeedHash: m.DefinitionSeedHash,
		PlanStep:           RuntimeSemanticPlanStepCoverageOrder,
		CoverageOrder:      projected,
	}
	if err := doc.ValidateAgainstManifest(m); err != nil {
		return RuntimeSemanticPlanDocument{}, false
	}
	return doc, true
}

func NewRuntimeSemanticCompiledOrder(m RuntimeSemanticPlanManifest, d RuntimeSemanticPlanDocument) *RuntimeSemanticCompiledOrder {
	return &RuntimeSemanticCompiledOrder{
		Rule:         runtimeSingletonOrderRule,
		ManifestHash: strings.TrimSpace(m.Hash),
		DocumentHash: StableRuntimeSemanticPlanDocumentHash(d),
	}
}

func (o *RuntimeSemanticCompiledOrder) Validate(m *RuntimeSemanticPlanManifest, d *RuntimeSemanticPlanDocument) error {
	if o == nil {
		return nil
	}
	if m == nil || d == nil {
		return fmt.Errorf("compiled semantic order requires original manifest/order")
	}
	manifest := m.Normalized()
	normalized := o.Normalized()
	switch normalized.Rule {
	case runtimeSingletonOrderRule:
		expected, ok := CompileRuntimeSingletonCoverageOrder(manifest)
		if !ok || normalized.ManifestHash != manifest.Hash || normalized.DocumentHash != StableRuntimeSemanticPlanDocumentHash(expected) ||
			normalized.SourceOrderHash != "" || len(normalized.SourceOrderHashes) != 0 || len(normalized.SourceCoverageOrder) != 0 || !reflect.DeepEqual(expected.Normalized(), d.Normalized()) {
			return fmt.Errorf("compiled semantic order differs from exact singleton rule")
		}
		return nil
	case runtimeRetainedOrderRule:
		if normalized.SourceOrderHash == "" || len(normalized.SourceOrderHashes) != 0 || len(normalized.SourceCoverageOrder) == 0 {
			return fmt.Errorf("retained compiled semantic order requires source order lineage")
		}
		expected, ok := compileRuntimeRetainedCoverageOrderFromSource(manifest, normalized.SourceCoverageOrder)
		if !ok || normalized.ManifestHash != manifest.Hash || normalized.DocumentHash != StableRuntimeSemanticPlanDocumentHash(expected) ||
			!reflect.DeepEqual(expected.Normalized(), d.Normalized()) {
			return fmt.Errorf("compiled semantic order differs from exact retained order rule")
		}
		return nil
	case runtimeRetainedComposedOrderRule:
		if normalized.SourceOrderHash != "" || len(normalized.SourceOrderHashes) == 0 ||
			len(normalized.SourceCoverageOrder) != len(manifest.CoverageItems) ||
			len(manifest.CoverageItems) <= 1 ||
			RuntimeSemanticPurposeChoice(manifest, RuntimeSemanticPlanStepCoverageOrder) ||
			manifest.FailureInputReview != nil {
			return fmt.Errorf("composed retained compiled semantic order requires source hashes and complete coverage order")
		}
		expected := RuntimeSemanticPlanDocument{
			SchemaVersion:      RuntimeSemanticPlanDocumentSchemaCurrent,
			ManifestHash:       manifest.Hash,
			DefinitionSeedHash: manifest.DefinitionSeedHash,
			PlanStep:           RuntimeSemanticPlanStepCoverageOrder,
			CoverageOrder:      slices.Clone(normalized.SourceCoverageOrder),
		}
		if err := expected.ValidateAgainstManifest(manifest); err != nil ||
			normalized.ManifestHash != manifest.Hash ||
			normalized.DocumentHash != StableRuntimeSemanticPlanDocumentHash(expected) ||
			!reflect.DeepEqual(expected.Normalized(), d.Normalized()) {
			return fmt.Errorf("composed retained compiled semantic order differs from validated document")
		}
		return nil
	default:
		return fmt.Errorf("compiled semantic order uses unsupported rule %q", o.Rule)
	}
}

func ValidateCompiledOrderProvenance(o *RuntimeSemanticCompiledOrder, history []RuntimeSemanticPlanningGeneration) error {
	return ValidateCompiledOrderProvenanceWithManifest(o, nil, history)
}

func ValidateCompiledOrderProvenanceWithManifest(o *RuntimeSemanticCompiledOrder, m *RuntimeSemanticPlanManifest, history []RuntimeSemanticPlanningGeneration) error {
	if o == nil {
		return nil
	}
	normalized := o.Normalized()
	switch normalized.Rule {
	case runtimeRetainedOrderRule:
		for idx := len(history) - 1; idx >= 0; idx-- {
			priorDoc := history[idx].Snapshot.CoverageOrderDocument
			if priorDoc == nil || !isRuntimeRetainedOrderSourcePurpose(priorDoc.ImplementationPurpose) {
				continue
			}
			if StableRuntimeSemanticPlanCoverageOrderHash(*priorDoc) == normalized.SourceOrderHash &&
				slices.Equal(priorDoc.CoverageOrder, normalized.SourceCoverageOrder) {
				return nil
			}
		}
		return fmt.Errorf("retained compiled semantic order source lineage does not match prior accepted ordinary order")
	case runtimeRetainedComposedOrderRule:
		if len(normalized.SourceOrderHashes) == 0 {
			return fmt.Errorf("composed retained compiled semantic order requires source order hashes")
		}
		available := make(map[string]struct{}, len(history))
		for _, gen := range history {
			priorDoc := gen.Snapshot.CoverageOrderDocument
			if priorDoc == nil || !isRuntimeRetainedOrderSourcePurpose(priorDoc.ImplementationPurpose) {
				continue
			}
			available[StableRuntimeSemanticPlanCoverageOrderHash(*priorDoc)] = struct{}{}
		}
		for _, h := range normalized.SourceOrderHashes {
			if _, ok := available[h]; !ok {
				return fmt.Errorf("composed retained compiled semantic order references unknown source order hash %q", h)
			}
		}
		if m != nil {
			expectedDoc, expectedCompiled, ok := compileRuntimeRetainedComposedCoverageOrder(*m, history, nil, true)
			if !ok || expectedCompiled == nil ||
				!slices.Equal(expectedCompiled.SourceOrderHashes, normalized.SourceOrderHashes) ||
				!slices.Equal(expectedCompiled.SourceCoverageOrder, normalized.SourceCoverageOrder) ||
				expectedCompiled.DocumentHash != normalized.DocumentHash ||
				StableRuntimeSemanticPlanDocumentHash(expectedDoc) != normalized.DocumentHash {
				return fmt.Errorf("composed retained compiled semantic order does not match recomputed historical projection")
			}
		}
		return nil
	default:
		return nil
	}
}

// ValidateRuntimeSemanticCarryoverCompiledOrderProvenance ensures any item
// absent from prior order history in a retained_composed_ordinary_order is
// backed by a verified PredecessorCarryover record in coverage.
func ValidateRuntimeSemanticCarryoverCompiledOrderProvenance(
	ledger RuntimeSemanticPlanningLedger,
	coverage []RuntimeCoverageItemFact,
) error {
	check := func(snap RuntimeSemanticPlanningLedger, preceding []RuntimeSemanticPlanningGeneration) error {
		if snap.CompiledOrder == nil || snap.CompiledOrder.Normalized().Rule != runtimeRetainedComposedOrderRule {
			return nil
		}
		if snap.Manifest == nil {
			return fmt.Errorf("composed retained compiled semantic order lacks manifest")
		}
		_, expectedCompiled, ok := compileRuntimeRetainedComposedCoverageOrder(*snap.Manifest, preceding, coverage, false)
		norm := snap.CompiledOrder.Normalized()
		if !ok || expectedCompiled == nil ||
			!slices.Equal(expectedCompiled.SourceOrderHashes, norm.SourceOrderHashes) ||
			!slices.Equal(expectedCompiled.SourceCoverageOrder, norm.SourceCoverageOrder) ||
			expectedCompiled.DocumentHash != norm.DocumentHash {
			return fmt.Errorf("composed retained compiled semantic order includes item without order history or verified carryover")
		}
		return nil
	}
	history := CollectRuntimeSemanticPlanningHistory(ledger)
	for idx, gen := range history {
		if err := check(gen.Snapshot, history[:idx]); err != nil {
			return err
		}
	}
	return check(ledger, history)
}
