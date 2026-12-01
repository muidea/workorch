package llm

import (
	"cmp"
	"encoding/json"
	"fmt"
	"reflect"
	"slices"

	models "github.com/muidea/workorch/internal/modules/blocks/llm/pkg/models"
	rc "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

type runtimeCandidateWorkFileRef struct {
	Snapshot int    `json:"snapshot"`
	Source   string `json:"source"`
}

const runtimeCandidateSharedFileReferenceRule = "C3.runtime-shared-context.sharedFiles is the canonical sorted unique file body inventory ({targetRef, content, contentHash}) for C3 validationGenerationContexts (including existingInputFiles) and outputContract.operationContracts[].inputRevision files already included in this request. Compacted file slots clear inline content and bind via fileRefs/existingInputFileRefs to C3.runtime-shared-context.sharedFiles[i].content. Target, contentHash and complete bytes must match."

const runtimeCandidateFileReferenceRule = "workFileRefs replace only empty C4.implementationWorkContent.snapshots[snapshot].Content with the exact source path in this request's C3.runtime-shared-context.sharedFiles. Target, hash and complete bytes must match. No external lookup or cycles are allowed. Restore all original inputs and operations before proposing changes; references grant no execution or validation credit."

const runtimeCandidateTargetSnapshotReferenceRule = "targetSnapshotRefs replace only empty C3.context.resources.targetSnapshots[snapshot].Content with the exact source path in this request's C3.runtime-shared-context.sharedFiles. Target, contentHash and complete bytes must match."

const runtimeCandidateInputRevisionFileReferenceRule = "fileRefs replace only empty inputRevision file slots (ownerObservation.Files when present, otherwise Binding.InputReview.Files followed by failedSourceInputs) with the exact source path in this request's C3.runtime-shared-context.sharedFiles. Target, contentHash and complete bytes must match."

func runtimeCandidateSharedFileBodySources(sharedFiles []runtimeSemanticSharedFile) []runtimeChangeReviewBodySource {
	if len(sharedFiles) == 0 {
		return nil
	}
	ret := make([]runtimeChangeReviewBodySource, 0, len(sharedFiles))
	for i, s := range sharedFiles {
		ret = append(ret, runtimeChangeReviewBodySource{
			ref:  fmt.Sprintf("C3.runtime-shared-context.sharedFiles[%d].content", i),
			file: rc.RuntimeValidationInputReviewFile{TargetRef: s.TargetRef, ContentHash: s.ContentHash, Content: s.Content},
		})
	}
	return ret
}

func compactRuntimeCandidateSharedFiles(shared *runtimeCandidateSharedContextProjection, output *runtimeCandidateOutputContractProjection) {
	if shared == nil {
		return
	}
	if len(shared.ValidationGenerationContexts) > 0 {
		cloned := make([]runtimeValidationGenerationContextProjection, len(shared.ValidationGenerationContexts))
		for i, g := range shared.ValidationGenerationContexts {
			g.Context = g.Context.Clone()
			g.ExistingInputFiles = slices.Clone(g.ExistingInputFiles)
			g.FileRefs = nil
			g.ExistingInputFileRefs = nil
			cloned[i] = g
		}
		shared.ValidationGenerationContexts = cloned
	}
	if output != nil {
		clonedOps := append([]runtimeCandidateOperationContractProjection(nil), output.OperationContracts...)
		for oi := range clonedOps {
			if rev := clonedOps[oi].InputRevision; rev != nil {
				revCopy := *rev
				revCopy.Binding = rev.Binding.Clone()
				revCopy.FailedSourceInputs = slices.Clone(rev.FailedSourceInputs)
				if rev.Observation != nil {
					obsCopy := *rev.Observation
					obsCopy.Files = slices.Clone(rev.Observation.Files)
					revCopy.Observation = &obsCopy
				}
				revCopy.FileRefs = nil
				revCopy.FileReferenceRule = ""
				clonedOps[oi].InputRevision = &revCopy
			}
		}
		output.OperationContracts = clonedOps
	}

	seen := make(map[runtimeSemanticSharedFile]int)
	var files []runtimeSemanticSharedFile
	collectFile := func(f rc.RuntimeValidationInputReviewFile) {
		if f.TargetRef == "" || f.Content == "" {
			return
		}
		key := runtimeSemanticSharedFile{
			TargetRef:   f.TargetRef,
			Content:     f.Content,
			ContentHash: f.ContentHash,
		}
		if _, exists := seen[key]; !exists {
			seen[key] = 1
			files = append(files, key)
		}
	}
	for _, g := range shared.ValidationGenerationContexts {
		if g.Context != nil {
			for _, f := range g.Context.Files {
				collectFile(f)
			}
		}
		for _, f := range g.ExistingInputFiles {
			collectFile(f)
		}
	}
	if output != nil {
		for oi := range output.OperationContracts {
			rev := output.OperationContracts[oi].InputRevision
			if rev == nil {
				continue
			}
			for _, slot := range rev.inputFileSlots() {
				collectFile(*slot)
			}
		}
	}
	if len(files) == 0 {
		shared.SharedFiles = nil
		shared.SharedFileReferenceRule = ""
		return
	}
	slices.SortFunc(files, func(a, b runtimeSemanticSharedFile) int {
		if c := cmp.Compare(a.TargetRef, b.TargetRef); c != 0 {
			return c
		}
		if c := cmp.Compare(a.ContentHash, b.ContentHash); c != 0 {
			return c
		}
		return cmp.Compare(a.Content, b.Content)
	})
	indexByFile := make(map[runtimeSemanticSharedFile]int, len(files))
	for i, item := range files {
		indexByFile[item] = i
	}
	shared.SharedFiles = files
	shared.SharedFileReferenceRule = runtimeCandidateSharedFileReferenceRule

	for gi := range shared.ValidationGenerationContexts {
		g := &shared.ValidationGenerationContexts[gi]
		compactFiles := func(target []rc.RuntimeValidationInputReviewFile) []runtimeInputRevisionFileRef {
			var refs []runtimeInputRevisionFileRef
			for fi := range target {
				f := &target[fi]
				if f.TargetRef == "" || f.Content == "" {
					continue
				}
				key := runtimeSemanticSharedFile{TargetRef: f.TargetRef, Content: f.Content, ContentHash: f.ContentHash}
				idx := indexByFile[key]
				refs = append(refs, runtimeInputRevisionFileRef{
					Slot:   fi,
					Source: fmt.Sprintf("C3.runtime-shared-context.sharedFiles[%d].content", idx),
				})
				f.Content = ""
			}
			return refs
		}
		if g.Context != nil {
			g.FileRefs = compactFiles(g.Context.Files)
		}
		g.ExistingInputFileRefs = compactFiles(g.ExistingInputFiles)
	}
	if output != nil {
		for oi := range output.OperationContracts {
			rev := output.OperationContracts[oi].InputRevision
			if rev == nil {
				continue
			}
			for si, slot := range rev.inputFileSlots() {
				if slot.TargetRef == "" || slot.Content == "" {
					continue
				}
				key := runtimeSemanticSharedFile{TargetRef: slot.TargetRef, Content: slot.Content, ContentHash: slot.ContentHash}
				idx := indexByFile[key]
				rev.FileRefs = append(rev.FileRefs, runtimeInputRevisionFileRef{
					Slot:   si,
					Source: fmt.Sprintf("C3.runtime-shared-context.sharedFiles[%d].content", idx),
				})
				slot.Content = ""
			}
			if len(rev.FileRefs) != 0 {
				rev.FileReferenceRule = runtimeCandidateInputRevisionFileReferenceRule
			}
		}
	}
}

func validateCandidateSharedFilesSortedUnique(files []runtimeSemanticSharedFile) error {
	for i, s := range files {
		if s.TargetRef == "" || s.Content == "" {
			return fmt.Errorf("candidate shared file %d requires targetRef and non-empty content", i)
		}
		if i > 0 {
			prev := files[i-1]
			ordered := prev.TargetRef < s.TargetRef ||
				(prev.TargetRef == s.TargetRef && (prev.ContentHash < s.ContentHash || (prev.ContentHash == s.ContentHash && prev.Content < s.Content)))
			if !ordered {
				return fmt.Errorf("candidate shared files must be strictly sorted and unique")
			}
		}
	}
	return nil
}

func expandRuntimeCandidateGenerationFileRefs(contexts []runtimeValidationGenerationContextProjection, sources []runtimeChangeReviewBodySource, markUsed func(string)) error {
	expandList := func(target []rc.RuntimeValidationInputReviewFile, refs []runtimeInputRevisionFileRef) error {
		if len(refs) == 0 {
			return nil
		}
		if len(sources) == 0 {
			return fmt.Errorf("generation file references missing shared files or context")
		}
		seen := map[int]bool{}
		for _, ref := range refs {
			if ref.Slot < 0 || ref.Slot >= len(target) || seen[ref.Slot] {
				return fmt.Errorf("generation file reference duplicate or outside request")
			}
			seen[ref.Slot] = true
			slot := &target[ref.Slot]
			f, err := runtimeFileReferenceSource(ref.Source, sources)
			if err != nil {
				return err
			}
			if slot.Content != "" || slot.TargetRef != f.TargetRef || slot.ContentHash != f.ContentHash {
				return fmt.Errorf("generation file reference differs from exact target/hash/content")
			}
			slot.Content = f.Content
			if markUsed != nil {
				markUsed(ref.Source)
			}
		}
		return nil
	}
	for gi := range contexts {
		g := &contexts[gi]
		if len(g.FileRefs) != 0 {
			if g.Context == nil {
				return fmt.Errorf("generation file references missing shared files or context")
			}
			if err := expandList(g.Context.Files, g.FileRefs); err != nil {
				return err
			}
			g.FileRefs = nil
		}
		if len(g.ExistingInputFileRefs) != 0 {
			if err := expandList(g.ExistingInputFiles, g.ExistingInputFileRefs); err != nil {
				return err
			}
			g.ExistingInputFileRefs = nil
		}
	}
	return nil
}

func expandRuntimeCandidateInputRevisionFileRefs(output *runtimeCandidateOutputContractProjection, sources []runtimeChangeReviewBodySource, markUsed func(string)) error {
	if output == nil {
		return nil
	}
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
		if len(sources) == 0 {
			return fmt.Errorf("inputRevision file references missing shared files")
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
			if markUsed != nil {
				markUsed(ref.Source)
			}
		}
		rev.FileRefs = nil
		rev.FileReferenceRule = ""
	}
	return nil
}

func expandRuntimeCandidateSharedFiles(shared *runtimeCandidateSharedContextProjection, output *runtimeCandidateOutputContractProjection) error {
	if shared == nil {
		return nil
	}
	if len(shared.SharedFiles) == 0 {
		if shared.SharedFileReferenceRule != "" {
			return fmt.Errorf("candidate shared file reference rule present without sharedFiles")
		}
		if err := expandRuntimeCandidateGenerationFileRefs(shared.ValidationGenerationContexts, nil, nil); err != nil {
			return err
		}
		return expandRuntimeCandidateInputRevisionFileRefs(output, nil, nil)
	}
	if err := validateCandidateSharedFilesSortedUnique(shared.SharedFiles); err != nil {
		return err
	}
	if shared.SharedFileReferenceRule != runtimeCandidateSharedFileReferenceRule {
		return fmt.Errorf("candidate shared files require exact reference rule")
	}
	sources := runtimeCandidateSharedFileBodySources(shared.SharedFiles)
	used := make(map[string]bool, len(sources))
	markUsed := func(source string) {
		used[source] = true
	}
	if err := expandRuntimeCandidateGenerationFileRefs(shared.ValidationGenerationContexts, sources, markUsed); err != nil {
		return err
	}
	if err := expandRuntimeCandidateInputRevisionFileRefs(output, sources, markUsed); err != nil {
		return err
	}
	for _, s := range sources {
		if !used[s.ref] {
			return fmt.Errorf("unused candidate shared file %q outside request applicability", s.ref)
		}
	}
	return nil
}

func compactRuntimeCandidateVolatileTargetSnapshots(volatile *runtimeCandidateVolatileContextProjection, sources []runtimeChangeReviewBodySource) {
	if volatile == nil || len(volatile.Resources.TargetSnapshots) == 0 || len(sources) == 0 {
		return
	}
	for si := range volatile.Resources.TargetSnapshots {
		s := &volatile.Resources.TargetSnapshots[si]
		if s.Content == "" {
			continue
		}
		for _, source := range sources {
			f := source.file
			if s.TargetRef == f.TargetRef && s.ContentHash == f.ContentHash && s.Content == f.Content {
				volatile.Resources.TargetSnapshotRefs = append(volatile.Resources.TargetSnapshotRefs, runtimeCandidateWorkFileRef{si, source.ref})
				s.Content = ""
				break
			}
		}
	}
	if len(volatile.Resources.TargetSnapshotRefs) != 0 {
		volatile.Resources.TargetSnapshotReferenceRule = runtimeCandidateTargetSnapshotReferenceRule
	}
}

func expandRuntimeCandidateAuthorityTargetSnapshots(authorityContext *runtimeCandidateAuthorityProjection, sources []runtimeChangeReviewBodySource) error {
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

func unmarshalRuntimeCandidateC3(sharedRaw, authorityRaw []byte) ([]runtimeSemanticSharedFile, *runtimeCandidateAuthorityProjection, *runtimeCandidateOutputContractProjection, error) {
	var sharedFields map[string]json.RawMessage
	if err := json.Unmarshal(sharedRaw, &sharedFields); err != nil {
		return nil, nil, nil, err
	}
	for key := range sharedFields {
		switch key {
		case "workspaceId", "runId", "definitionRevision", "requiredState", "activation", "sharedFiles", "sharedFileReferenceRule", "validationGenerationContexts", "changeReview":
		default:
			return nil, nil, nil, fmt.Errorf("unexpected field %q in C3.runtime-shared-context", key)
		}
	}
	var authorityFields map[string]json.RawMessage
	if err := json.Unmarshal(authorityRaw, &authorityFields); err != nil {
		return nil, nil, nil, err
	}
	for _, forbidden := range []string{"workspaceId", "runId", "definitionRevision", "requiredState", "activation", "sharedFiles", "sharedFileReferenceRule", "validationGenerationContexts", "changeReview"} {
		if _, exists := authorityFields[forbidden]; exists {
			return nil, nil, nil, fmt.Errorf("forbidden hoisted field %q in C3.runtime-authority", forbidden)
		}
	}
	var rawAuth struct {
		Context json.RawMessage `json:"context"`
	}
	if err := json.Unmarshal(authorityRaw, &rawAuth); err != nil {
		return nil, nil, nil, err
	}
	var authContextFields map[string]json.RawMessage
	if err := json.Unmarshal(rawAuth.Context, &authContextFields); err != nil {
		return nil, nil, nil, err
	}
	for _, forbidden := range []string{"workspaceId", "runId", "definitionRevision", "requiredState", "activation", "sharedFiles", "sharedFileReferenceRule", "validationGenerationContexts", "changeReview"} {
		if _, exists := authContextFields[forbidden]; exists {
			return nil, nil, nil, fmt.Errorf("forbidden hoisted field %q in C3.runtime-authority.context", forbidden)
		}
	}
	var shared runtimeCandidateSharedContextProjection
	if err := json.Unmarshal(sharedRaw, &shared); err != nil {
		return nil, nil, nil, err
	}
	var authority struct {
		Context        runtimeCandidateVolatileContextProjection `json:"context"`
		OutputContract runtimeCandidateOutputContractProjection  `json:"outputContract"`
	}
	if err := json.Unmarshal(authorityRaw, &authority); err != nil {
		return nil, nil, nil, err
	}
	if err := expandRuntimeCandidateSharedFiles(&shared, &authority.OutputContract); err != nil {
		return nil, nil, &authority.OutputContract, err
	}
	merged := mergeRuntimeCandidateAuthorityContext(shared, authority.Context)
	return shared.SharedFiles, &merged, &authority.OutputContract, nil
}

func runtimeCandidateAuthorityFromPrompt(prompt *models.PromptContext) ([]runtimeSemanticSharedFile, *runtimeCandidateAuthorityProjection, *runtimeCandidateOutputContractProjection, bool, error) {
	if prompt == nil {
		return nil, nil, nil, false, fmt.Errorf("file references lack request")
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
		return nil, nil, nil, false, nil
	}
	if sharedCount != 1 || authorityCount != 1 {
		return nil, nil, nil, false, fmt.Errorf("file references require unique C3 shared-context and authority sections")
	}
	sharedFiles, merged, outputContract, err := unmarshalRuntimeCandidateC3(sharedRaw, authorityRaw)
	if err != nil {
		return nil, nil, outputContract, true, err
	}
	return sharedFiles, merged, outputContract, true, nil
}

// The renderer, integrity gate, metrics and correction composition all expand
// the same encoding, in the same order, without rebuilding owner authority.
func expandRuntimeCandidateFiles(tail *runtimeCandidateExecutionTailProjection, prompt *models.PromptContext) error {
	if tail.ChangeReview != nil {
		return fmt.Errorf("candidate changeReview must use C4.changeReviewRef pointing to C3.runtime-shared-context.changeReview")
	}
	hasWorkRefs := len(tail.WorkFileRefs) != 0 || tail.ReferenceRule != ""
	sharedFiles, authCtx, _, hasC3, err := runtimeCandidateAuthorityFromPrompt(prompt)
	if err != nil {
		return err
	}
	if hasWorkRefs {
		if !hasC3 {
			return fmt.Errorf("file references require unique C3")
		}
		sources := runtimeCandidateSharedFileBodySources(sharedFiles)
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
