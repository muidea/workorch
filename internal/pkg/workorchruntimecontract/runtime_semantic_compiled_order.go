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
	SourceCoverageOrder []common.CoverageWorkItemID `json:",omitempty"`
}

const (
	runtimeSingletonOrderRule = "singleton_ordinary_order"
	runtimeRetainedOrderRule  = "retained_ordinary_order"
)

func (o RuntimeSemanticCompiledOrder) Normalized() RuntimeSemanticCompiledOrder {
	o.Rule = strings.TrimSpace(o.Rule)
	o.ManifestHash = strings.TrimSpace(o.ManifestHash)
	o.DocumentHash = strings.TrimSpace(o.DocumentHash)
	o.SourceOrderHash = strings.TrimSpace(o.SourceOrderHash)
	o.SourceCoverageOrder = normalizeOrderedCoverageWorkItemIDs(o.SourceCoverageOrder)
	return o
}

func (o RuntimeSemanticCompiledOrder) Clone() RuntimeSemanticCompiledOrder {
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
	if len(m.CoverageItems) <= 1 || RuntimeSemanticPurposeChoice(m, RuntimeSemanticPlanStepCoverageOrder) || m.FailureInputReview != nil {
		return RuntimeSemanticPlanDocument{}, nil, false
	}
	for idx := len(history) - 1; idx >= 0; idx-- {
		priorDoc := history[idx].Snapshot.CoverageOrderDocument
		if priorDoc == nil || priorDoc.ImplementationPurpose != "" || len(priorDoc.CoverageOrder) == 0 {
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
	return RuntimeSemanticPlanDocument{}, nil, false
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
			normalized.SourceOrderHash != "" || len(normalized.SourceCoverageOrder) != 0 || !reflect.DeepEqual(expected.Normalized(), d.Normalized()) {
			return fmt.Errorf("compiled semantic order differs from exact singleton rule")
		}
		return nil
	case runtimeRetainedOrderRule:
		if normalized.SourceOrderHash == "" || len(normalized.SourceCoverageOrder) == 0 {
			return fmt.Errorf("retained compiled semantic order requires source order lineage")
		}
		expected, ok := compileRuntimeRetainedCoverageOrderFromSource(manifest, normalized.SourceCoverageOrder)
		if !ok || normalized.ManifestHash != manifest.Hash || normalized.DocumentHash != StableRuntimeSemanticPlanDocumentHash(expected) ||
			!reflect.DeepEqual(expected.Normalized(), d.Normalized()) {
			return fmt.Errorf("compiled semantic order differs from exact retained order rule")
		}
		return nil
	default:
		return fmt.Errorf("compiled semantic order uses unsupported rule %q", o.Rule)
	}
}

func ValidateCompiledOrderProvenance(o *RuntimeSemanticCompiledOrder, history []RuntimeSemanticPlanningGeneration) error {
	if o == nil {
		return nil
	}
	normalized := o.Normalized()
	if normalized.Rule != runtimeRetainedOrderRule {
		return nil
	}
	for idx := len(history) - 1; idx >= 0; idx-- {
		priorDoc := history[idx].Snapshot.CoverageOrderDocument
		if priorDoc == nil || priorDoc.ImplementationPurpose != "" {
			continue
		}
		if StableRuntimeSemanticPlanCoverageOrderHash(*priorDoc) == normalized.SourceOrderHash &&
			slices.Equal(priorDoc.CoverageOrder, normalized.SourceCoverageOrder) {
			return nil
		}
	}
	return fmt.Errorf("retained compiled semantic order source lineage does not match prior accepted ordinary order")
}
