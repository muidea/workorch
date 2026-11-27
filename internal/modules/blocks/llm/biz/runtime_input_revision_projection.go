package llm

import (
	"slices"

	rc "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

// Provider input contains the current maintenance task, never the complete
// authority catalog for other CWIs. The owner retains the original catalog for
// fresh-load reverse proof. Semantic findings and structural observations stay
// separate; neither is execution/acceptance evidence.
type runtimeInputRevisionFileRef struct {
	Slot   int    `json:"slot"`
	Source string `json:"source"`
}

type runtimeInputRevisionProjection struct {
	SourceManifestHash     string `json:",omitempty"`
	SourceLogicalRequestID string `json:",omitempty"`
	SourceDocumentHash     string `json:",omitempty"`
	OwnerModuleID          string
	InputTargetRefs        []string
	Capacity               rc.RuntimeValidationInputCapacity
	Binding                rc.RuntimeValidationProofRequirementBinding
	Recipe                 *rc.RuntimeValidationRecipe                `json:",omitempty"`
	Report                 *rc.RuntimeValidationInputReview           `json:"report,omitempty"`
	FailedSourceInputs     []rc.RuntimeValidationInputReviewFile      `json:"failedSourceInputs,omitempty"`
	Observation            *runtimeInputRevisionObservationProjection `json:"ownerObservation,omitempty"`
	FileRefs               []runtimeInputRevisionFileRef              `json:"fileRefs,omitempty"`
	FileReferenceRule      string                                     `json:"fileReferenceRule,omitempty"`
}
type runtimeInputRevisionObservationProjection struct {
	ObservationID      string
	CatalogSnapshotID  string
	OriginalDiagnostic *rc.RuntimeOriginalDiagnostic
	Files              []rc.RuntimeValidationInputReviewFile
}

func inputRevisionForProvider(v *rc.RuntimeValidationInputRevision) *runtimeInputRevisionProjection {
	if v == nil {
		return nil
	}
	v = v.Clone()
	p := &runtimeInputRevisionProjection{SourceManifestHash: v.SourceManifestHash, SourceLogicalRequestID: v.SourceLogicalRequestID, SourceDocumentHash: v.SourceDocumentHash, OwnerModuleID: v.OwnerModuleID, InputTargetRefs: slices.Clone(v.InputTargetRefs), Binding: v.Binding.Clone()}
	p.Capacity = v.Capacity()
	p.Recipe = v.Recipe
	if o := v.OwnerObservation; o != nil {
		p.Observation = &runtimeInputRevisionObservationProjection{ObservationID: o.Observation.ObservationID, CatalogSnapshotID: o.Catalog.SnapshotID, Files: slices.Clone(v.InputFiles())}
		for _, s := range o.Catalog.ValidationSurfaces {
			for _, u := range s.ProofRequirementUnavailabilities {
				if u.Requirement.Hash == v.Binding.RequirementHash {
					p.Observation.OriginalDiagnostic = u.OriginalDiagnostic.CloneOriginal()
				}
			}
		}
	} else {
		r := v.Report.Clone()
		p.Report = &r
		p.FailedSourceInputs = slices.Clone(v.FailedSourceInputs)
	}
	return p
}

// inputFileSlots returns pointers to the backing file slices in canonical
// order so local-reference compaction and expansion mutate the projection
// in place without writing to detached copies.
func (p *runtimeInputRevisionProjection) inputFileSlots() []*rc.RuntimeValidationInputReviewFile {
	if p == nil {
		return nil
	}
	if p.Observation != nil {
		slots := make([]*rc.RuntimeValidationInputReviewFile, 0, len(p.Observation.Files))
		for i := range p.Observation.Files {
			slots = append(slots, &p.Observation.Files[i])
		}
		return slots
	}
	var count int
	if p.Binding.InputReview != nil {
		count += len(p.Binding.InputReview.Files)
	}
	count += len(p.FailedSourceInputs)
	if count == 0 {
		return nil
	}
	slots := make([]*rc.RuntimeValidationInputReviewFile, 0, count)
	if p.Binding.InputReview != nil {
		for i := range p.Binding.InputReview.Files {
			slots = append(slots, &p.Binding.InputReview.Files[i])
		}
	}
	for i := range p.FailedSourceInputs {
		slots = append(slots, &p.FailedSourceInputs[i])
	}
	return slots
}
