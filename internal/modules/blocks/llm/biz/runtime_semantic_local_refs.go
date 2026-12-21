package llm

import (
	"encoding/json"
	"fmt"
	"reflect"

	llmmodels "github.com/muidea/workorch/internal/modules/blocks/llm/pkg/models"
	"github.com/muidea/workorch/internal/pkg/common"
	rc "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

// These aliases have a closed, typed address space across C3.runtime-shared-files
// and C3.semantic-authority inside one request. They never resolve a mutable file,
// another request, an external hash or an owner store.
type runtimeSemanticIntentRef struct {
	Work  int `json:"work"`
	Round int `json:"round"`
}

type runtimeSemanticSharedFilesWire struct {
	WorkspaceID             string                                  `json:"workspaceId"`
	RunID                   string                                  `json:"runId"`
	DefinitionRevision      string                                  `json:"definitionRevision"`
	SharedFiles             []runtimeSemanticSharedFile             `json:"sharedFiles,omitempty"`
	SharedFileReferenceRule string                                  `json:"sharedFileReferenceRule,omitempty"`
	DefinitionSeed          runtimeSemanticDefinitionSeedProjection `json:"definitionSeed"`
	ContextEncoding         string                                  `json:"contextEncoding,omitempty"`
	Soul                    *rc.RuntimeSoulContext                  `json:"soul,omitempty"`
}

type runtimeSemanticAuthoritySectionWire struct {
	WorkContext       *runtimeSemanticWorkProjection    `json:"workContext,omitempty"`
	Manifest          runtimeSemanticManifestProjection `json:"manifest"`
	ReferenceRule     string                            `json:"referenceRule,omitempty"`
	PlanStep          rc.RuntimeSemanticPlanStep        `json:"planStep"`
	OutputInstruction string                            `json:"outputInstruction"`
	SharedFileRefs    []runtimeSemanticSharedFileRef    `json:"sharedFileRefs,omitempty"`
	IntentRefs        []runtimeSemanticIntentRef        `json:"intentRefs,omitempty"`
	BatchID           string                            `json:"batchId,omitempty"`
	BatchSequence     *int                              `json:"batchSequence,omitempty"`
	BatchCoverageIDs  []common.CoverageWorkItemID       `json:"batchCoverageWorkItemIds,omitempty"`
}

type runtimeSemanticAuthorityInline runtimeSemanticAuthorityProjection

const semanticLocalReferenceRule = "C3.runtime-shared-files.sharedFiles is the canonical stability-tiered unique file body inventory ({targetRef, content, contentHash}) for files already included in this C3 request. sharedFileRefs replace empty content slots in scope=work_snapshot (workContext.content.Snapshots[slot]), work_review_snapshot (workContext.content.reviewSnapshots[slot]), input_revision (implementationWork.inputRevision input files[slot], work=-1 for implementationPurpose or proofObligations[work].implementationWork), generation (manifest.validationGenerationContexts[owner].context.Files[slot]), input_review (manifest.proofObligations[owner].validationProofRequirement.inputReviews[group].files[slot]), and previous_round_before (implementationWork.previousRound.Before[slot]) with exact C3.runtime-shared-files.sharedFiles[shared] (matching targetRef and contentHash, or when segments is present on previous_round_before, losslessly reconstructing contentHash from UTF-8 byte slices {start, end} of C3.runtime-shared-files.sharedFiles[shared].content interleaved with literal {text} segments). intentRefs replace only null previousRound.intentBinding.intent with exact workContext.priorRounds[round].intent (matching ordinal, dispatch and receipt set). Expand these same-C3 aliases before review; all original conflict reports, before-content, criteria and lineage remain mandatory."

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

func marshalRuntimeSemanticC3(p runtimeSemanticAuthorityProjection, soul *rc.RuntimeSoulContext, modifiedOrder []string) (sharedJSON, authorityJSON []byte, err error) {
	// Detach all nested values. No provider projection may alter its manifest,
	// original rejected review or the complete trusted prior-round ledger.
	raw, err := json.Marshal(runtimeSemanticAuthorityInline(p))
	if err != nil {
		return nil, nil, err
	}
	var clone runtimeSemanticAuthorityInline
	if err = json.Unmarshal(raw, &clone); err != nil {
		return nil, nil, err
	}
	p = runtimeSemanticAuthorityProjection(clone)
	var intentRefs []runtimeSemanticIntentRef
	for _, wi := range semanticLocalWorkIndexes(&p) {
		w := semanticLocalWork(&p, wi)
		if w == nil || p.WorkContext == nil {
			continue
		}
		if prev := w.PreviousRound; prev != nil && prev.IntentBinding != nil && prev.IntentBinding.Intent != nil {
			for ri, r := range p.WorkContext.PriorRounds {
				if prev.Ordinal == r.Ordinal && prev.DispatchID == r.DispatchID && prev.ReceiptSetHash == r.ReceiptSetHash && reflect.DeepEqual(prev.IntentBinding.Intent, r.Intent) {
					prev.IntentBinding.Intent = nil
					intentRefs = append(intentRefs, runtimeSemanticIntentRef{wi, ri})
					break
				}
			}
		}
	}
	sharedFiles, sharedRefs := compactSemanticSharedFiles(&p, modifiedOrder)
	compactSemanticRecipeDeclarations(&p.Manifest)
	rule := ""
	if len(sharedFiles)+len(sharedRefs)+len(intentRefs) > 0 {
		rule = semanticLocalReferenceRule
	}
	sharedRule := ""
	if len(sharedFiles) > 0 {
		sharedRule = runtimeSharedFileReferenceRule
	}
	sharedWire := runtimeSemanticSharedFilesWire{
		WorkspaceID:             p.WorkspaceID,
		RunID:                   p.RunID,
		DefinitionRevision:      p.DefinitionSeed.DefinitionRevision,
		SharedFiles:             sharedFiles,
		SharedFileReferenceRule: sharedRule,
		DefinitionSeed:          p.DefinitionSeed,
		ContextEncoding:         p.ContextEncoding,
		Soul:                    soul,
	}
	authWire := runtimeSemanticAuthoritySectionWire{
		WorkContext:       p.WorkContext,
		Manifest:          p.Manifest,
		ReferenceRule:     rule,
		PlanStep:          p.PlanStep,
		OutputInstruction: p.OutputInstruction,
		SharedFileRefs:    sharedRefs,
		IntentRefs:        intentRefs,
		BatchID:           p.BatchID,
		BatchSequence:     p.BatchSequence,
		BatchCoverageIDs:  p.BatchCoverageIDs,
	}
	sharedJSON, err = json.Marshal(sharedWire)
	if err != nil {
		return nil, nil, err
	}
	sharedJSON, err = cacheLayoutJSON(sharedJSON, "semantic-shared-files")
	if err != nil {
		return nil, nil, err
	}
	authorityJSON, err = json.Marshal(authWire)
	if err != nil {
		return nil, nil, err
	}
	authorityJSON, err = cacheLayoutJSON(authorityJSON, "semantic-authority")
	if err != nil {
		return nil, nil, err
	}
	return sharedJSON, authorityJSON, nil
}

func unmarshalRuntimeSemanticC3(sharedRaw, authorityRaw []byte, modifiedOrder []string) (runtimeSemanticSharedFilesWire, runtimeSemanticAuthorityProjection, error) {
	var sharedFields map[string]json.RawMessage
	if err := json.Unmarshal(sharedRaw, &sharedFields); err != nil {
		return runtimeSemanticSharedFilesWire{}, runtimeSemanticAuthorityProjection{}, err
	}
	for key := range sharedFields {
		switch key {
		case "workspaceId", "runId", "definitionRevision", "sharedFiles", "sharedFileReferenceRule", "definitionSeed", "contextEncoding", "soul":
		default:
			return runtimeSemanticSharedFilesWire{}, runtimeSemanticAuthorityProjection{}, fmt.Errorf("unexpected field %q in C3.runtime-shared-files", key)
		}
	}
	var authorityFields map[string]json.RawMessage
	if err := json.Unmarshal(authorityRaw, &authorityFields); err != nil {
		return runtimeSemanticSharedFilesWire{}, runtimeSemanticAuthorityProjection{}, err
	}
	for _, forbidden := range []string{"soul", "workspaceId", "runId", "definitionRevision", "definitionSeed", "contextEncoding", "sharedFiles", "sharedFileReferenceRule", "schema"} {
		if _, exists := authorityFields[forbidden]; exists {
			return runtimeSemanticSharedFilesWire{}, runtimeSemanticAuthorityProjection{}, fmt.Errorf("forbidden field %q in C3.semantic-authority", forbidden)
		}
	}
	var shared runtimeSemanticSharedFilesWire
	if err := json.Unmarshal(sharedRaw, &shared); err != nil {
		return runtimeSemanticSharedFilesWire{}, runtimeSemanticAuthorityProjection{}, err
	}
	if len(shared.SharedFiles) > 0 && shared.SharedFileReferenceRule != runtimeSharedFileReferenceRule {
		return runtimeSemanticSharedFilesWire{}, runtimeSemanticAuthorityProjection{}, fmt.Errorf("semantic shared files require exact reference rule")
	}
	if len(shared.SharedFiles) == 0 && shared.SharedFileReferenceRule != "" {
		return runtimeSemanticSharedFilesWire{}, runtimeSemanticAuthorityProjection{}, fmt.Errorf("semantic shared file reference rule present without sharedFiles")
	}
	var wire runtimeSemanticAuthoritySectionWire
	if err := json.Unmarshal(authorityRaw, &wire); err != nil {
		return runtimeSemanticSharedFilesWire{}, runtimeSemanticAuthorityProjection{}, err
	}
	hasRefs := len(shared.SharedFiles)+len(wire.SharedFileRefs)+len(wire.IntentRefs) > 0
	if hasRefs && wire.ReferenceRule != semanticLocalReferenceRule {
		return runtimeSemanticSharedFilesWire{}, runtimeSemanticAuthorityProjection{}, fmt.Errorf("semantic local references require exact reference rule")
	}
	if !hasRefs && wire.ReferenceRule != "" {
		return runtimeSemanticSharedFilesWire{}, runtimeSemanticAuthorityProjection{}, fmt.Errorf("semantic local reference rule present without references")
	}
	value := runtimeSemanticAuthorityProjection{
		WorkspaceID:       shared.WorkspaceID,
		RunID:             shared.RunID,
		DefinitionSeed:    shared.DefinitionSeed,
		ContextEncoding:   shared.ContextEncoding,
		WorkContext:       wire.WorkContext,
		Manifest:          wire.Manifest,
		OutputInstruction: wire.OutputInstruction,
		PlanStep:          wire.PlanStep,
		BatchID:           wire.BatchID,
		BatchSequence:     wire.BatchSequence,
		BatchCoverageIDs:  wire.BatchCoverageIDs,
	}
	if err := expandSemanticRecipeDeclarations(&value.Manifest); err != nil {
		return runtimeSemanticSharedFilesWire{}, runtimeSemanticAuthorityProjection{}, err
	}
	if err := expandSemanticSharedFiles(&value, shared.SharedFiles, wire.SharedFileRefs, modifiedOrder); err != nil {
		return runtimeSemanticSharedFilesWire{}, runtimeSemanticAuthorityProjection{}, err
	}
	if len(wire.IntentRefs) > 0 && value.WorkContext == nil {
		return runtimeSemanticSharedFilesWire{}, runtimeSemanticAuthorityProjection{}, fmt.Errorf("semantic intent references require current work context")
	}
	for _, ref := range wire.IntentRefs {
		w := semanticLocalWork(&value, ref.Work)
		if w == nil || w.PreviousRound == nil || w.PreviousRound.IntentBinding == nil || ref.Round < 0 || ref.Round >= len(value.WorkContext.PriorRounds) {
			return runtimeSemanticSharedFilesWire{}, runtimeSemanticAuthorityProjection{}, fmt.Errorf("semantic intent reference outside original round")
		}
		prev, r := w.PreviousRound, value.WorkContext.PriorRounds[ref.Round]
		if prev.IntentBinding.Intent != nil || r.Intent == nil || prev.Ordinal != r.Ordinal || prev.DispatchID != r.DispatchID || prev.ReceiptSetHash != r.ReceiptSetHash {
			return runtimeSemanticSharedFilesWire{}, runtimeSemanticAuthorityProjection{}, fmt.Errorf("semantic intent reference has different lineage or mixed value")
		}
		prev.IntentBinding.Intent = r.Intent.Clone()
	}
	return shared, value, nil
}

func parseRuntimeSemanticC3FromPrompt(prompt *llmmodels.PromptContext, modifiedOrder ...[]string) (runtimeSemanticSharedFilesWire, runtimeSemanticAuthorityProjection, []byte, []byte, error) {
	if prompt == nil {
		return runtimeSemanticSharedFilesWire{}, runtimeSemanticAuthorityProjection{}, nil, nil, fmt.Errorf("semantic C3 requires prompt")
	}
	var sharedRaw, authorityRaw []byte
	sharedCount, authorityCount := 0, 0
	for _, section := range prompt.Sections {
		switch section.ID {
		case runtimeSharedFilesSectionID:
			sharedRaw = []byte(section.Content)
			sharedCount++
		case "C3.semantic-authority":
			authorityRaw = []byte(section.Content)
			authorityCount++
		}
	}
	if sharedCount != 1 || authorityCount != 1 {
		return runtimeSemanticSharedFilesWire{}, runtimeSemanticAuthorityProjection{}, nil, nil, fmt.Errorf("semantic C3 requires unique shared-files and authority sections")
	}
	var order []string
	if len(modifiedOrder) > 0 {
		order = modifiedOrder[0]
	}
	shared, authority, err := unmarshalRuntimeSemanticC3(sharedRaw, authorityRaw, order)
	if err != nil {
		return runtimeSemanticSharedFilesWire{}, runtimeSemanticAuthorityProjection{}, nil, nil, err
	}
	return shared, authority, sharedRaw, authorityRaw, nil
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
