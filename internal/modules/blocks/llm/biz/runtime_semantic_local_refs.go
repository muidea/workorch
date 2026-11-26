package llm

import (
	"encoding/json"
	"fmt"
	"reflect"

	rc "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

// These aliases have a closed, typed address space inside one C3. They never
// resolve a mutable file, another request, an external hash or an owner store.
type runtimeSemanticIntentRef struct {
	Work  int `json:"work"`
	Round int `json:"round"`
}
type runtimeSemanticAuthorityInline runtimeSemanticAuthorityProjection
type runtimeSemanticAuthorityWire struct {
	runtimeSemanticAuthorityInline
	SharedFiles    []runtimeSemanticSharedFile    `json:"sharedFiles,omitempty"`
	SharedFileRefs []runtimeSemanticSharedFileRef `json:"sharedFileRefs,omitempty"`
	IntentRefs     []runtimeSemanticIntentRef     `json:"intentRefs,omitempty"`
	ReferenceRule  string                         `json:"referenceRule,omitempty"`
}

const semanticLocalReferenceRule = "sharedFiles is the canonical sorted unique file body inventory ({targetRef, content, contentHash}) for files already included in this C3 request. sharedFileRefs replace empty content slots in scope=work_snapshot (workContext.content.Snapshots[slot]), work_review_snapshot (workContext.content.reviewSnapshots[slot]), input_revision (implementationWork.inputRevision input files[slot], work=-1 for implementationPurpose or proofObligations[work].implementationWork), generation (manifest.validationGenerationContexts[owner].context.Files[slot]), input_review (manifest.proofObligations[owner].validationProofRequirement.inputReviews[group].files[slot]), and previous_round_before (implementationWork.previousRound.Before[slot]) with exact sharedFiles[shared] (matching targetRef and contentHash, or when segments is present on previous_round_before, losslessly reconstructing contentHash from UTF-8 byte slices {start, end} of sharedFiles[shared].content interleaved with literal {text} segments). intentRefs replace only null previousRound.intentBinding.intent with exact workContext.priorRounds[round].intent (matching ordinal, dispatch and receipt set). Expand these same-C3 aliases before review; all original conflict reports, before-content, criteria and lineage remain mandatory."

func semanticLocalWork(p *runtimeSemanticAuthorityProjection, index int) *runtimeSemanticImplementationWorkProjection {
	if index == -1 {
		return p.Manifest.ImplementationPurpose
	}
	if index < 0 || index >= len(p.Manifest.ProofObligations) {
		return nil
	}
	return p.Manifest.ProofObligations[index].ImplementationWork
}
func semanticLocalWorkIndexes(p *runtimeSemanticAuthorityProjection) []int {
	ret := []int{-1}
	for i := range p.Manifest.ProofObligations {
		ret = append(ret, i)
	}
	return ret
}
func (p runtimeSemanticAuthorityProjection) MarshalJSON() ([]byte, error) {
	// Detach all nested values. No provider projection may alter its manifest,
	// original rejected review or the complete trusted prior-round ledger.
	raw, err := json.Marshal(runtimeSemanticAuthorityInline(p))
	if err != nil {
		return nil, err
	}
	var clone runtimeSemanticAuthorityInline
	if err = json.Unmarshal(raw, &clone); err != nil {
		return nil, err
	}
	p = runtimeSemanticAuthorityProjection(clone)
	wire := runtimeSemanticAuthorityWire{}
	for _, wi := range semanticLocalWorkIndexes(&p) {
		w := semanticLocalWork(&p, wi)
		if w == nil || p.WorkContext == nil {
			continue
		}
		if prev := w.PreviousRound; prev != nil && prev.IntentBinding != nil && prev.IntentBinding.Intent != nil {
			for ri, r := range p.WorkContext.PriorRounds {
				if prev.Ordinal == r.Ordinal && prev.DispatchID == r.DispatchID && prev.ReceiptSetHash == r.ReceiptSetHash && reflect.DeepEqual(prev.IntentBinding.Intent, r.Intent) {
					prev.IntentBinding.Intent = nil
					wire.IntentRefs = append(wire.IntentRefs, runtimeSemanticIntentRef{wi, ri})
					break
				}
			}
		}
	}
	wire.SharedFiles, wire.SharedFileRefs = compactSemanticSharedFiles(&p)
	wire.runtimeSemanticAuthorityInline = runtimeSemanticAuthorityInline(p)
	if len(wire.SharedFiles)+len(wire.SharedFileRefs)+len(wire.IntentRefs) > 0 {
		wire.ReferenceRule = semanticLocalReferenceRule
	}
	return json.Marshal(wire)
}
func (p *runtimeSemanticAuthorityProjection) UnmarshalJSON(raw []byte) error {
	var wire runtimeSemanticAuthorityWire
	if err := json.Unmarshal(raw, &wire); err != nil {
		return err
	}
	value := runtimeSemanticAuthorityProjection(wire.runtimeSemanticAuthorityInline)
	hasRefs := len(wire.SharedFiles)+len(wire.SharedFileRefs)+len(wire.IntentRefs) > 0
	if hasRefs && wire.ReferenceRule != semanticLocalReferenceRule {
		return fmt.Errorf("semantic local references require exact reference rule")
	}
	if !hasRefs && wire.ReferenceRule != "" {
		return fmt.Errorf("semantic local reference rule present without references")
	}
	if err := expandSemanticSharedFiles(&value, wire.SharedFiles, wire.SharedFileRefs); err != nil {
		return err
	}
	if len(wire.IntentRefs) > 0 && value.WorkContext == nil {
		return fmt.Errorf("semantic intent references require current work context")
	}
	for _, ref := range wire.IntentRefs {
		w := semanticLocalWork(&value, ref.Work)
		if w == nil || w.PreviousRound == nil || w.PreviousRound.IntentBinding == nil || ref.Round < 0 || ref.Round >= len(value.WorkContext.PriorRounds) {
			return fmt.Errorf("semantic intent reference outside original round")
		}
		prev, r := w.PreviousRound, value.WorkContext.PriorRounds[ref.Round]
		if prev.IntentBinding.Intent != nil || r.Intent == nil || prev.Ordinal != r.Ordinal || prev.DispatchID != r.DispatchID || prev.ReceiptSetHash != r.ReceiptSetHash {
			return fmt.Errorf("semantic intent reference has different lineage or mixed value")
		}
		prev.IntentBinding.Intent = r.Intent.Clone()
	}
	*p = value
	return nil
}

// Ordinary ordering has no authority to inspect or propose implementation.
// Its selected coverage/relations remain in the manifest; keep the full owner
// context intact and narrow only the provider-visible projection.
func runtimeSemanticVisibleWorkContext(c rc.RuntimeSemanticPlanRequestContext, m rc.RuntimeSemanticPlanManifest) *rc.RuntimeSemanticWorkContext {
	if c.PlanStep == rc.RuntimeSemanticPlanStepCoverageOrder && !rc.RuntimeSemanticPurposeChoice(m, c.PlanStep) {
		return nil
	}
	return c.WorkContext.Clone()
}
