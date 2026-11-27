package llm

import (
	"encoding/json"
	"fmt"
	"reflect"

	models "github.com/muidea/workorch/internal/modules/blocks/llm/pkg/models"
	rc "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

type runtimeCandidateWorkFileRef struct {
	Snapshot int    `json:"snapshot"`
	Source   string `json:"source"`
}

const runtimeCandidateFileReferenceRule = "workFileRefs replace only empty C4.implementationWorkContent.snapshots[snapshot].Content with the exact source path in this request's C3 generation corpus or operationContracts inputRevision input files. Target, hash and complete bytes must match. No external lookup or cycles are allowed. Restore all original inputs and operations before proposing changes; references grant no execution or validation credit."

const runtimeCandidateTargetSnapshotReferenceRule = "targetSnapshotRefs replace only empty C3.context.resources.targetSnapshots[snapshot].Content with the exact source path in this request's C3 generation corpus or operationContracts inputRevision input files. Target, contentHash and complete bytes must match."

const runtimeCandidateInputRevisionFileReferenceRule = "fileRefs replace only empty inputRevision file slots (ownerObservation.Files when present, otherwise Binding.InputReview.Files followed by failedSourceInputs) with the exact source path in this request's C3.runtime-shared-context.validationGenerationContexts. Target, contentHash and complete bytes must match."

func compactRuntimeCandidateInputRevisionFiles(output *runtimeCandidateOutputContractProjection, contexts []runtimeValidationGenerationContextProjection) {
	if output == nil || len(output.OperationContracts) == 0 {
		return
	}
	sources := changeReviewBodySources(nil, "", contexts, "C3.runtime-shared-context.validationGenerationContexts")
	if len(sources) == 0 {
		return
	}
	for oi := range output.OperationContracts {
		rev := output.OperationContracts[oi].InputRevision
		if rev == nil {
			continue
		}
		slots := rev.inputFileSlots()
		for si, slot := range slots {
			if slot.Content == "" {
				continue
			}
			for _, source := range sources {
				f := source.file
				if slot.TargetRef == f.TargetRef && slot.ContentHash == f.ContentHash && slot.Content == f.Content {
					rev.FileRefs = append(rev.FileRefs, runtimeInputRevisionFileRef{Slot: si, Source: source.ref})
					slot.Content = ""
					break
				}
			}
		}
		if len(rev.FileRefs) != 0 {
			rev.FileReferenceRule = runtimeCandidateInputRevisionFileReferenceRule
		}
	}
}

func expandRuntimeCandidateInputRevisionFiles(output *runtimeCandidateOutputContractProjection, contexts []runtimeValidationGenerationContextProjection) error {
	if output == nil {
		return nil
	}
	sources := changeReviewBodySources(nil, "", contexts, "C3.runtime-shared-context.validationGenerationContexts")
	for oi := range output.OperationContracts {
		rev := output.OperationContracts[oi].InputRevision
		if rev == nil {
			continue
		}
		if len(rev.FileRefs) == 0 {
			if rev.FileReferenceRule != "" {
				return fmt.Errorf("unexpected inputRevision file reference rule")
			}
			continue
		}
		if rev.FileReferenceRule != runtimeCandidateInputRevisionFileReferenceRule {
			return fmt.Errorf("inputRevision file references lack exact rule")
		}
		slots := rev.inputFileSlots()
		seen := map[int]bool{}
		for _, ref := range rev.FileRefs {
			if ref.Slot < 0 || ref.Slot >= len(slots) || seen[ref.Slot] {
				return fmt.Errorf("inputRevision file reference duplicate or outside request")
			}
			seen[ref.Slot] = true
			slot := slots[ref.Slot]
			f, err := runtimeFileReferenceSource(ref.Source, sources)
			if err != nil {
				return err
			}
			if slot.Content != "" || slot.TargetRef != f.TargetRef || slot.ContentHash != f.ContentHash {
				return fmt.Errorf("inputRevision file reference differs from exact target/hash/content")
			}
			slot.Content = f.Content
		}
		rev.FileRefs = nil
		rev.FileReferenceRule = ""
	}
	return nil
}

func compactRuntimeCandidateAuthorityTargetSnapshots(authorityContext *runtimeCandidateAuthorityProjection, output runtimeCandidateOutputContractProjection) {
	if authorityContext == nil || len(authorityContext.Resources.TargetSnapshots) == 0 {
		return
	}
	sources := runtimeCandidateAuthorityBodySources(output, authorityContext.ValidationGenerationContexts)
	if len(sources) == 0 {
		return
	}
	for si := range authorityContext.Resources.TargetSnapshots {
		s := &authorityContext.Resources.TargetSnapshots[si]
		if s.Content == "" {
			continue
		}
		for _, source := range sources {
			f := source.file
			if s.TargetRef == f.TargetRef && s.ContentHash == f.ContentHash && s.Content == f.Content {
				authorityContext.Resources.TargetSnapshotRefs = append(authorityContext.Resources.TargetSnapshotRefs, runtimeCandidateWorkFileRef{si, source.ref})
				s.Content = ""
				break
			}
		}
	}
	if len(authorityContext.Resources.TargetSnapshotRefs) != 0 {
		authorityContext.Resources.TargetSnapshotReferenceRule = runtimeCandidateTargetSnapshotReferenceRule
	}
}

func expandRuntimeCandidateAuthorityTargetSnapshots(authorityContext *runtimeCandidateAuthorityProjection, output runtimeCandidateOutputContractProjection) error {
	if authorityContext == nil {
		return nil
	}
	refs := authorityContext.Resources.TargetSnapshotRefs
	if len(refs) == 0 {
		if authorityContext.Resources.TargetSnapshotReferenceRule != "" {
			return fmt.Errorf("unexpected target snapshot reference rule")
		}
		return nil
	}
	if authorityContext.Resources.TargetSnapshotReferenceRule != runtimeCandidateTargetSnapshotReferenceRule {
		return fmt.Errorf("target snapshot references lack exact rule")
	}
	sources := runtimeCandidateAuthorityBodySources(output, authorityContext.ValidationGenerationContexts)
	seen := map[int]bool{}
	for _, ref := range refs {
		if ref.Snapshot < 0 || ref.Snapshot >= len(authorityContext.Resources.TargetSnapshots) || seen[ref.Snapshot] {
			return fmt.Errorf("target snapshot reference duplicate or outside request")
		}
		seen[ref.Snapshot] = true
		s := &authorityContext.Resources.TargetSnapshots[ref.Snapshot]
		f, err := runtimeFileReferenceSource(ref.Source, sources)
		if err != nil {
			return err
		}
		if s.Content != "" || s.TargetRef != f.TargetRef || s.ContentHash != f.ContentHash {
			return fmt.Errorf("target snapshot reference differs from exact target/hash/content")
		}
		s.Content = f.Content
	}
	return nil
}

// Sources are enumerated from the closed provider projection, never resolved
// through arbitrary JSON paths, external state or another request. C3 bodies
// remain inline; C4 work can reference C3, and review can reference C3 or work.
// This ordering is acyclic even when a current review body and a frozen work
// body happen to be identical to an original input-review preimage.
func runtimeCandidateAuthorityBodySources(output runtimeCandidateOutputContractProjection, contexts []runtimeValidationGenerationContextProjection) []runtimeChangeReviewBodySource {
	sources := changeReviewBodySources(nil, "", contexts, "C3.runtime-shared-context.validationGenerationContexts")
	for oi, operation := range output.OperationContracts {
		r := operation.InputRevision
		if r == nil {
			continue
		}
		base := fmt.Sprintf("C3.outputContract.operationContracts[%d].inputRevision", oi)
		if r.Observation != nil {
			for fi, f := range r.Observation.Files {
				if f.Content != "" {
					sources = append(sources, runtimeChangeReviewBodySource{fmt.Sprintf("%s.ownerObservation.Files[%d].content", base, fi), f})
				}
			}
			continue
		}
		if r.Binding.InputReview != nil {
			for fi, f := range r.Binding.InputReview.Files {
				if f.Content != "" {
					sources = append(sources, runtimeChangeReviewBodySource{fmt.Sprintf("%s.Binding.InputReview.Files[%d].content", base, fi), f})
				}
			}
		}
		for fi, f := range r.FailedSourceInputs {
			if f.Content != "" {
				sources = append(sources, runtimeChangeReviewBodySource{fmt.Sprintf("%s.failedSourceInputs[%d].content", base, fi), f})
			}
		}
	}
	return sources
}

// This is source/projection integrity, not another semantic review of the
// accepted input report. Bind the complete original recipe, report, files and
// source identities to the sealed manifest before any of them can be reused.
func runtimeCandidateInputRevisionSourcesMatch(manifest rc.RuntimeCandidateContractManifest, actual []runtimeCandidateOperationContractProjection) bool {
	// The sealed manifest already owns membership and canonical ordering. Do
	// not rebuild its unrelated owner catalogs to compare this narrow view.
	operations := manifest.Operations
	if len(operations) != len(actual) {
		return false
	}
	for i, operation := range operations {
		if actual[i].Kind != operation.Kind || actual[i].OwnerModuleID != operation.OwnerModuleID || !reflect.DeepEqual(actual[i].InputRevision, inputRevisionForProvider(operation.InputRevision)) {
			return false
		}
	}
	return true
}

func compactRuntimeCandidateFiles(tail *runtimeCandidateExecutionTailProjection, sources []runtimeChangeReviewBodySource) {
	compactRuntimeCandidateWorkFiles(tail, sources)
}

func compactRuntimeCandidateWorkFiles(tail *runtimeCandidateExecutionTailProjection, sources []runtimeChangeReviewBodySource) {
	if tail.ImplementationWorkContent == nil {
		return
	}
	for si := range tail.ImplementationWorkContent.Snapshots {
		s := &tail.ImplementationWorkContent.Snapshots[si]
		if s.Content == "" {
			continue
		}
		for _, source := range sources {
			f := source.file
			if s.TargetRef == f.TargetRef && s.ContentHash == f.ContentHash && s.Content == f.Content {
				tail.WorkFileRefs = append(tail.WorkFileRefs, runtimeCandidateWorkFileRef{si, source.ref})
				s.Content = ""
				break
			}
		}
	}
	if len(tail.WorkFileRefs) != 0 {
		tail.ReferenceRule = runtimeCandidateFileReferenceRule
	}
}

func expandRuntimeCandidateWorkFiles(tail *runtimeCandidateExecutionTailProjection, sources []runtimeChangeReviewBodySource) error {
	if len(tail.WorkFileRefs) == 0 {
		if tail.ReferenceRule != "" {
			return fmt.Errorf("unexpected work file reference rule")
		}
		return nil
	}
	if tail.ReferenceRule != runtimeCandidateFileReferenceRule || tail.ImplementationWorkContent == nil {
		return fmt.Errorf("work file references lack exact rule/source")
	}
	seen := map[int]bool{}
	for _, ref := range tail.WorkFileRefs {
		if ref.Snapshot < 0 || ref.Snapshot >= len(tail.ImplementationWorkContent.Snapshots) || seen[ref.Snapshot] {
			return fmt.Errorf("work file reference duplicate or outside request")
		}
		seen[ref.Snapshot] = true
		s := &tail.ImplementationWorkContent.Snapshots[ref.Snapshot]
		f, err := runtimeFileReferenceSource(ref.Source, sources)
		if err != nil {
			return err
		}
		if s.Content != "" || s.TargetRef != f.TargetRef || s.ContentHash != f.ContentHash {
			return fmt.Errorf("work file reference differs from exact target/hash/content")
		}
		s.Content = f.Content
	}
	return nil
}

func unmarshalRuntimeCandidateC3(sharedRaw, authorityRaw []byte) (*runtimeCandidateAuthorityProjection, *runtimeCandidateOutputContractProjection, error) {
	var sharedFields map[string]json.RawMessage
	if err := json.Unmarshal(sharedRaw, &sharedFields); err != nil {
		return nil, nil, err
	}
	for key := range sharedFields {
		switch key {
		case "workspaceId", "runId", "definitionRevision", "requiredState", "activation", "validationGenerationContexts", "changeReview":
		default:
			return nil, nil, fmt.Errorf("unexpected field %q in C3.runtime-shared-context", key)
		}
	}
	var rawAuth struct {
		Context json.RawMessage `json:"context"`
	}
	if err := json.Unmarshal(authorityRaw, &rawAuth); err != nil {
		return nil, nil, err
	}
	var authContextFields map[string]json.RawMessage
	if err := json.Unmarshal(rawAuth.Context, &authContextFields); err != nil {
		return nil, nil, err
	}
	for _, forbidden := range []string{"workspaceId", "runId", "definitionRevision", "requiredState", "activation", "validationGenerationContexts", "changeReview"} {
		if _, exists := authContextFields[forbidden]; exists {
			return nil, nil, fmt.Errorf("forbidden hoisted field %q in C3.runtime-authority.context", forbidden)
		}
	}
	var shared runtimeCandidateSharedContextProjection
	if err := json.Unmarshal(sharedRaw, &shared); err != nil {
		return nil, nil, err
	}
	var authority struct {
		Context        runtimeCandidateVolatileContextProjection `json:"context"`
		OutputContract runtimeCandidateOutputContractProjection  `json:"outputContract"`
	}
	if err := json.Unmarshal(authorityRaw, &authority); err != nil {
		return nil, nil, err
	}
	merged := mergeRuntimeCandidateAuthorityContext(shared, authority.Context)
	if err := expandRuntimeCandidateInputRevisionFiles(&authority.OutputContract, merged.ValidationGenerationContexts); err != nil {
		return nil, &authority.OutputContract, err
	}
	return &merged, &authority.OutputContract, nil
}

func runtimeCandidateAuthorityFromPrompt(prompt *models.PromptContext) (*runtimeCandidateAuthorityProjection, *runtimeCandidateOutputContractProjection, bool, error) {
	if prompt == nil {
		return nil, nil, false, fmt.Errorf("file references lack request")
	}
	var sharedRaw, authorityRaw []byte
	sharedCount, authorityCount := 0, 0
	for _, s := range prompt.Sections {
		switch s.ID {
		case "C3.runtime-shared-context":
			sharedRaw = []byte(s.Content)
			sharedCount++
		case "C3.runtime-authority":
			authorityRaw = []byte(s.Content)
			authorityCount++
		}
	}
	if sharedCount == 0 && authorityCount == 0 {
		return nil, nil, false, nil
	}
	if sharedCount != 1 || authorityCount != 1 {
		return nil, nil, false, fmt.Errorf("file references require unique C3 shared-context and authority sections")
	}
	merged, outputContract, err := unmarshalRuntimeCandidateC3(sharedRaw, authorityRaw)
	if err != nil {
		return nil, outputContract, true, err
	}
	return merged, outputContract, true, nil
}

// The renderer, integrity gate, metrics and correction composition all expand
// the same encoding, in the same order, without rebuilding owner authority.
func expandRuntimeCandidateFiles(tail *runtimeCandidateExecutionTailProjection, prompt *models.PromptContext) error {
	if tail.ChangeReview != nil {
		return fmt.Errorf("candidate changeReview must use C4.changeReviewRef pointing to C3.runtime-shared-context.changeReview")
	}
	hasWorkRefs := len(tail.WorkFileRefs) != 0 || tail.ReferenceRule != ""
	authCtx, outputContract, hasC3, err := runtimeCandidateAuthorityFromPrompt(prompt)
	if err != nil {
		return err
	}
	if hasWorkRefs {
		if !hasC3 {
			return fmt.Errorf("file references require unique C3")
		}
		sources := runtimeCandidateAuthorityBodySources(*outputContract, authCtx.ValidationGenerationContexts)
		if err := expandRuntimeCandidateWorkFiles(tail, sources); err != nil {
			return err
		}
	}
	if tail.ChangeReviewRef == "" {
		if hasC3 && authCtx.ChangeReview != nil {
			return fmt.Errorf("missing C4.changeReviewRef for C3.runtime-shared-context.changeReview")
		}
		return nil
	}
	if tail.ChangeReviewRef != candidateChangeReviewRef {
		return fmt.Errorf("unsupported candidate changeReview reference %q", tail.ChangeReviewRef)
	}
	if !hasC3 || authCtx.ChangeReview == nil {
		return fmt.Errorf("candidate changeReview reference %q missing C3.runtime-shared-context.changeReview", tail.ChangeReviewRef)
	}
	cr, err := expandCandidateAuthorityChangeReview(authCtx.ChangeReview)
	if err != nil {
		return err
	}
	tail.ChangeReview = cr
	return nil
}
