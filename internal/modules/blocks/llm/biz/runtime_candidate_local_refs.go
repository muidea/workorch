package llm

import (
	"cmp"
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strings"

	models "github.com/muidea/workorch/internal/modules/blocks/llm/pkg/models"
	rc "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

type runtimeCandidateWorkFileRef struct {
	Snapshot int    `json:"snapshot"`
	Source   string `json:"source"`
}

const runtimeCandidateSharedFileReferenceRule = "C3.runtime-shared-context.sharedFiles is the canonical sorted unique file body inventory ({targetRef, content, contentHash}) for C3 validationGenerationContexts (including existingInputFiles), C3 resources.targetSnapshots, C4 implementationWorkContent.snapshots, and outputContract.operationContracts[].inputRevision files already included in this request. Compacted file slots clear inline content and bind via fileRefs/existingInputFileRefs/targetSnapshotRefs/workFileRefs to C3.runtime-shared-context.sharedFiles[i].content. Target, contentHash and complete bytes must match."

const runtimeCandidateFileReferenceRule = "workFileRefs replace only empty C4.implementationWorkContent.snapshots[snapshot].Content with the exact source path in this request's C3.runtime-shared-context.sharedFiles. Target, hash and complete bytes must match. No external lookup or cycles are allowed. Restore all original inputs and operations before proposing changes; references grant no execution or validation credit."

const runtimeCandidateTargetSnapshotReferenceRule = "targetSnapshotRefs replace only empty C3.context.resources.targetSnapshots[snapshot].Content with the exact source path in this request's C3.runtime-shared-context.sharedFiles. Target, contentHash and complete bytes must match."

const runtimeCandidateInputRevisionFileReferenceRule = "fileRefs replace only empty inputRevision file slots (ownerObservation.Files when present, otherwise Binding.InputReview.Files) with the exact source path in this request's C3.runtime-shared-context.sharedFiles. Target, contentHash and complete bytes must match."

const runtimeCandidateTailValidationRef = "currentValidationFailure.validation"

const runtimeCandidateTailValidationReferenceRule = "validationRef replaces C4.latestRejectedEvidence[i].validation with \"currentValidationFailure.validation\" when evidence ID equals C4.currentValidationFailure.evidenceId; older rejected validation receipts carry validationSummary only."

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

func runtimeCandidateVolatileEditTargetSet(c rc.RuntimeCandidateContext, m rc.RuntimeCandidateContractManifest) map[string]struct{} {
	targets := make(map[string]struct{})
	addOne := func(val string) {
		if target := strings.TrimSpace(val); target != "" {
			targets[target] = struct{}{}
		}
	}
	addAll := func(vals []string) {
		for _, val := range vals {
			addOne(val)
		}
	}
	addAll(m.TargetRefs)
	for _, req := range m.RequiredOperationSequence {
		addOne(req.TargetRef)
	}
	for _, op := range m.Operations {
		addAll(op.Target.ExactTargetRefs)
		addAll(op.Target.ProspectiveTargetRefs)
		if op.InputRevision != nil {
			addAll(op.InputRevision.InputTargetRefs)
		}
	}
	addAll(c.Focus.TargetRefs)
	addAll(c.Focus.ProspectiveTargetRefs)
	if c.RepairDirective != nil {
		addAll(c.RepairDirective.TargetRefs)
		if c.RepairDirective.CurrentFailure != nil {
			addAll(c.RepairDirective.CurrentFailure.TargetRefs)
		}
	}
	if c.Failure != nil {
		addAll(c.Failure.TargetRefs)
	}
	return targets
}

func compactRuntimeCandidateSharedFiles(shared *runtimeCandidateSharedContextProjection, volatile *runtimeCandidateVolatileContextProjection, output *runtimeCandidateOutputContractProjection, volatileTargets map[string]struct{}, tails ...*runtimeCandidateExecutionTailProjection) {
	if shared == nil {
		return
	}
	if volatile != nil {
		if len(volatile.ValidationGenerationContexts) > 0 {
			cloned := make([]runtimeValidationGenerationContextProjection, len(volatile.ValidationGenerationContexts))
			for i, g := range volatile.ValidationGenerationContexts {
				if g.Context != nil {
					g.Context = g.Context.Clone()
				}
				g.ExistingInputFiles = slices.Clone(g.ExistingInputFiles)
				g.FileRefs = nil
				g.ExistingInputFileRefs = nil
				cloned[i] = g
			}
			volatile.ValidationGenerationContexts = cloned
		}
		volatile.Resources.TargetSnapshots = slices.Clone(volatile.Resources.TargetSnapshots)
		volatile.Resources.TargetSnapshotRefs = nil
		volatile.Resources.TargetSnapshotReferenceRule = ""
	}
	if output != nil {
		clonedOps := append([]runtimeCandidateOperationContractProjection(nil), output.OperationContracts...)
		for oi := range clonedOps {
			if rev := clonedOps[oi].InputRevision; rev != nil {
				revCopy := *rev
				revCopy.Binding = rev.Binding.Clone()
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
	collectCorpusFile := func(f rc.RuntimeValidationInputReviewFile) {
		if f.TargetRef == "" || f.Content == "" {
			return
		}
		if _, isVolatile := volatileTargets[strings.TrimSpace(f.TargetRef)]; isVolatile {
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
	collectTargetSnapshot := func(s rc.TargetSnapshot) {
		if s.TargetRef == "" || s.Content == "" || (s.ContentState != "" && s.ContentState != rc.SnapshotContentStateComplete) {
			return
		}
		collectCorpusFile(rc.RuntimeValidationInputReviewFile{
			TargetRef:   s.TargetRef,
			Content:     s.Content,
			ContentHash: s.ContentHash,
		})
	}
	if volatile != nil {
		for _, g := range volatile.ValidationGenerationContexts {
			if g.Context != nil {
				for _, f := range g.Context.Files {
					collectCorpusFile(f)
				}
			}
		}
		for _, s := range volatile.Resources.TargetSnapshots {
			collectTargetSnapshot(s)
		}
	}
	for _, tail := range tails {
		if tail == nil || tail.ImplementationWorkContent == nil {
			continue
		}
		for _, s := range tail.ImplementationWorkContent.Snapshots {
			collectTargetSnapshot(s)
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

	if volatile != nil {
		for gi := range volatile.ValidationGenerationContexts {
			g := &volatile.ValidationGenerationContexts[gi]
			compactFiles := func(target []rc.RuntimeValidationInputReviewFile) []runtimeInputRevisionFileRef {
				var refs []runtimeInputRevisionFileRef
				for fi := range target {
					f := &target[fi]
					if f.TargetRef == "" || f.Content == "" {
						continue
					}
					key := runtimeSemanticSharedFile{TargetRef: f.TargetRef, Content: f.Content, ContentHash: f.ContentHash}
					idx, ok := indexByFile[key]
					if !ok {
						continue
					}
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
				idx, ok := indexByFile[key]
				if !ok {
					continue
				}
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

func expandRuntimeCandidateSharedFiles(shared *runtimeCandidateSharedContextProjection, volatile *runtimeCandidateVolatileContextProjection, output *runtimeCandidateOutputContractProjection) error {
	_, err := expandRuntimeCandidateSharedFilesWithUsed(shared, volatile, output, false)
	return err
}

func expandRuntimeCandidateSharedFilesWithUsed(shared *runtimeCandidateSharedContextProjection, volatile *runtimeCandidateVolatileContextProjection, output *runtimeCandidateOutputContractProjection, trackExternal bool) (map[string]bool, error) {
	if shared == nil {
		return nil, nil
	}
	var genContexts []runtimeValidationGenerationContextProjection
	if volatile != nil {
		genContexts = volatile.ValidationGenerationContexts
	}
	if len(shared.SharedFiles) == 0 {
		if shared.SharedFileReferenceRule != "" {
			return nil, fmt.Errorf("candidate shared file reference rule present without sharedFiles")
		}
		if err := expandRuntimeCandidateGenerationFileRefs(genContexts, nil, nil); err != nil {
			return nil, err
		}
		return nil, expandRuntimeCandidateInputRevisionFileRefs(output, nil, nil)
	}
	if err := validateCandidateSharedFilesSortedUnique(shared.SharedFiles); err != nil {
		return nil, err
	}
	if shared.SharedFileReferenceRule != runtimeCandidateSharedFileReferenceRule {
		return nil, fmt.Errorf("candidate shared files require exact reference rule")
	}
	sources := runtimeCandidateSharedFileBodySources(shared.SharedFiles)
	used := make(map[string]bool, len(sources))
	markUsed := func(source string) {
		used[source] = true
	}
	if err := expandRuntimeCandidateGenerationFileRefs(genContexts, sources, markUsed); err != nil {
		return nil, err
	}
	if err := expandRuntimeCandidateInputRevisionFileRefs(output, sources, markUsed); err != nil {
		return nil, err
	}
	if !trackExternal {
		for _, s := range sources {
			if !used[s.ref] {
				return nil, fmt.Errorf("unused candidate shared file %q outside request applicability", s.ref)
			}
		}
	}
	return used, nil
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
	sharedFiles, merged, outputContract, _, err := unmarshalRuntimeCandidateC3WithUsed(sharedRaw, authorityRaw, true)
	return sharedFiles, merged, outputContract, err
}

func unmarshalRuntimeCandidateC3WithUsed(sharedRaw, authorityRaw []byte, trackExternal bool) ([]runtimeSemanticSharedFile, *runtimeCandidateAuthorityProjection, *runtimeCandidateOutputContractProjection, map[string]bool, error) {
	var sharedFields map[string]json.RawMessage
	if err := json.Unmarshal(sharedRaw, &sharedFields); err != nil {
		return nil, nil, nil, nil, err
	}
	for key := range sharedFields {
		switch key {
		case "workspaceId", "runId", "definitionRevision", "requiredState", "activation", "sharedFiles", "sharedFileReferenceRule", "changeReview":
		default:
			return nil, nil, nil, nil, fmt.Errorf("unexpected field %q in C3.runtime-shared-context", key)
		}
	}
	var authorityFields map[string]json.RawMessage
	if err := json.Unmarshal(authorityRaw, &authorityFields); err != nil {
		return nil, nil, nil, nil, err
	}
	for _, forbidden := range []string{"workspaceId", "runId", "definitionRevision", "requiredState", "activation", "sharedFiles", "sharedFileReferenceRule", "changeReview"} {
		if _, exists := authorityFields[forbidden]; exists {
			return nil, nil, nil, nil, fmt.Errorf("forbidden hoisted field %q in C3.runtime-authority", forbidden)
		}
	}
	var rawAuth struct {
		Context json.RawMessage `json:"context"`
	}
	if err := json.Unmarshal(authorityRaw, &rawAuth); err != nil {
		return nil, nil, nil, nil, err
	}
	var authContextFields map[string]json.RawMessage
	if err := json.Unmarshal(rawAuth.Context, &authContextFields); err != nil {
		return nil, nil, nil, nil, err
	}
	for _, forbidden := range []string{"workspaceId", "runId", "definitionRevision", "requiredState", "activation", "sharedFiles", "sharedFileReferenceRule", "changeReview"} {
		if _, exists := authContextFields[forbidden]; exists {
			return nil, nil, nil, nil, fmt.Errorf("forbidden hoisted field %q in C3.runtime-authority.context", forbidden)
		}
	}
	var shared runtimeCandidateSharedContextProjection
	if err := json.Unmarshal(sharedRaw, &shared); err != nil {
		return nil, nil, nil, nil, err
	}
	var authority struct {
		Context        runtimeCandidateVolatileContextProjection `json:"context"`
		OutputContract runtimeCandidateOutputContractProjection  `json:"outputContract"`
	}
	if err := json.Unmarshal(authorityRaw, &authority); err != nil {
		return nil, nil, nil, nil, err
	}
	used, err := expandRuntimeCandidateSharedFilesWithUsed(&shared, &authority.Context, &authority.OutputContract, trackExternal)
	if err != nil {
		return nil, nil, &authority.OutputContract, nil, err
	}
	merged := mergeRuntimeCandidateAuthorityContext(shared, authority.Context)
	return shared.SharedFiles, &merged, &authority.OutputContract, used, nil
}

func runtimeCandidateAuthorityFromPrompt(prompt *models.PromptContext) ([]runtimeSemanticSharedFile, *runtimeCandidateAuthorityProjection, *runtimeCandidateOutputContractProjection, bool, error) {
	sharedFiles, merged, outputContract, _, hasC3, err := runtimeCandidateAuthorityTrackedFromPrompt(prompt)
	return sharedFiles, merged, outputContract, hasC3, err
}

func runtimeCandidateAuthorityTrackedFromPrompt(prompt *models.PromptContext) ([]runtimeSemanticSharedFile, *runtimeCandidateAuthorityProjection, *runtimeCandidateOutputContractProjection, map[string]bool, bool, error) {
	if prompt == nil {
		return nil, nil, nil, nil, false, fmt.Errorf("file references lack request")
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
		return nil, nil, nil, nil, false, nil
	}
	if sharedCount != 1 || authorityCount != 1 {
		return nil, nil, nil, nil, false, fmt.Errorf("file references require unique C3 shared-context and authority sections")
	}
	sharedFiles, merged, outputContract, used, err := unmarshalRuntimeCandidateC3WithUsed(sharedRaw, authorityRaw, true)
	if err != nil {
		return nil, nil, outputContract, nil, true, err
	}
	return sharedFiles, merged, outputContract, used, true, nil
}

func expandRuntimeCandidateTailValidationRefs(tail *runtimeCandidateExecutionTailProjection) error {
	if tail == nil {
		return nil
	}
	usedRef := false
	for i := range tail.RejectedEvidence {
		item := &tail.RejectedEvidence[i]
		modes := 0
		if item.Validation != nil {
			modes++
		}
		if item.ValidationRef != "" {
			modes++
		}
		if item.ValidationSummary != nil {
			modes++
		}
		if modes > 1 {
			return fmt.Errorf("candidate rejected evidence %q mixes validation, validationRef and validationSummary", item.ID)
		}
		if item.Validation != nil {
			return fmt.Errorf("candidate rejected evidence %q must use validationRef or validationSummary instead of inline validation", item.ID)
		}
		if item.ValidationSummary != nil {
			if err := item.ValidationSummary.Validate(); err != nil {
				return fmt.Errorf("candidate rejected evidence %q validationSummary invalid: %w", item.ID, err)
			}
			continue
		}
		if item.ValidationRef == "" {
			continue
		}
		if item.ValidationRef != runtimeCandidateTailValidationRef {
			return fmt.Errorf("unsupported candidate rejected evidence validationRef %q", item.ValidationRef)
		}
		if tail.ValidationReferenceRule != runtimeCandidateTailValidationReferenceRule {
			return fmt.Errorf("candidate rejected evidence validationRef lacks exact reference rule")
		}
		if tail.CurrentValidationFailure == nil || tail.CurrentValidationFailure.Validation == nil || tail.CurrentValidationFailure.EvidenceID != item.ID {
			return fmt.Errorf("candidate rejected evidence validationRef %q missing matching currentValidationFailure", item.ValidationRef)
		}
		expanded := tail.CurrentValidationFailure.Validation.Clone()
		item.Validation = &expanded
		item.ValidationRef = ""
		usedRef = true
	}
	if tail.ValidationReferenceRule != "" {
		if tail.ValidationReferenceRule != runtimeCandidateTailValidationReferenceRule {
			return fmt.Errorf("unexpected candidate tail validation reference rule")
		}
		if !usedRef {
			return fmt.Errorf("candidate tail validation reference rule present without validationRef")
		}
		tail.ValidationReferenceRule = ""
	}
	return nil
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
