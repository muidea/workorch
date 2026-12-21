package llm

import (
	"encoding/json"
	"fmt"
	"unicode/utf8"

	rc "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

type runtimeSemanticSharedFile struct {
	TargetRef   string `json:"targetRef"`
	Content     string `json:"content"`
	ContentHash string `json:"contentHash"`
}

const (
	semanticSharedFileScopeWorkSnapshot        = "work_snapshot"
	semanticSharedFileScopeWorkReviewSnapshot  = "work_review_snapshot"
	semanticSharedFileScopeInputRevision       = "input_revision"
	semanticSharedFileScopeGeneration          = "generation"
	semanticSharedFileScopeInputReview         = "input_review"
	semanticSharedFileScopePreviousRoundBefore = "previous_round_before"
)

type runtimeSemanticSharedFileRef struct {
	Scope    string                    `json:"scope"`
	Owner    int                       `json:"owner,omitempty"`
	Group    int                       `json:"group,omitempty"`
	Slot     int                       `json:"slot"`
	Shared   int                       `json:"shared"`
	Segments []runtimeLocalTextSegment `json:"segments,omitempty"`
}

type semanticSharedFileSlot struct {
	scope       string
	owner       int
	group       int
	slot        int
	targetRef   string
	contentHash string
	content     *string
}

func collectSemanticSharedFileSlots(p *runtimeSemanticAuthorityProjection) []semanticSharedFileSlot {
	if p == nil {
		return nil
	}
	var slots []semanticSharedFileSlot
	if p.WorkContext != nil && p.WorkContext.Content != nil {
		for si := range p.WorkContext.Content.Snapshots {
			s := &p.WorkContext.Content.Snapshots[si]
			slots = append(slots, semanticSharedFileSlot{
				scope: semanticSharedFileScopeWorkSnapshot, slot: si,
				targetRef: s.TargetRef, contentHash: s.ContentHash, content: &s.Content,
			})
		}
		for si := range p.WorkContext.Content.ReviewSnapshots {
			s := &p.WorkContext.Content.ReviewSnapshots[si]
			slots = append(slots, semanticSharedFileSlot{
				scope: semanticSharedFileScopeWorkReviewSnapshot, slot: si,
				targetRef: s.TargetRef, contentHash: s.ContentHash, content: &s.Content,
			})
		}
	}
	for _, wi := range semanticLocalWorkIndexes(p) {
		w := semanticLocalWork(p, wi)
		if w == nil || w.InputRevision == nil {
			continue
		}
		for fi, f := range w.InputRevision.inputFileSlots() {
			slots = append(slots, semanticSharedFileSlot{
				scope: semanticSharedFileScopeInputRevision, owner: wi, slot: fi,
				targetRef: f.TargetRef, contentHash: f.ContentHash, content: &f.Content,
			})
		}
	}
	for gi := range p.Manifest.ValidationGenerationContexts {
		ctx := p.Manifest.ValidationGenerationContexts[gi].Context
		if ctx == nil {
			continue
		}
		for fi := range ctx.Files {
			f := &ctx.Files[fi]
			slots = append(slots, semanticSharedFileSlot{
				scope: semanticSharedFileScopeGeneration, owner: gi, slot: fi,
				targetRef: f.TargetRef, contentHash: f.ContentHash, content: &f.Content,
			})
		}
	}
	for pi := range p.Manifest.ProofObligations {
		req := p.Manifest.ProofObligations[pi].ValidationProofRequirement
		if req == nil {
			continue
		}
		for ri := range req.InputReviews {
			for fi := range req.InputReviews[ri].Files {
				f := &req.InputReviews[ri].Files[fi]
				slots = append(slots, semanticSharedFileSlot{
					scope: semanticSharedFileScopeInputReview, owner: pi, group: ri, slot: fi,
					targetRef: f.TargetRef, contentHash: f.ContentHash, content: &f.Content,
				})
			}
		}
	}
	return slots
}

func resolveSemanticSharedFileSlot(p *runtimeSemanticAuthorityProjection, ref runtimeSemanticSharedFileRef) (targetRef, contentHash string, content *string, err error) {
	if p == nil || ref.Slot < 0 {
		return "", "", nil, fmt.Errorf("shared file reference outside request")
	}
	switch ref.Scope {
	case semanticSharedFileScopeWorkSnapshot:
		if ref.Owner != 0 || ref.Group != 0 || p.WorkContext == nil || p.WorkContext.Content == nil || ref.Slot >= len(p.WorkContext.Content.Snapshots) {
			return "", "", nil, fmt.Errorf("shared work snapshot reference outside work scope")
		}
		s := &p.WorkContext.Content.Snapshots[ref.Slot]
		return s.TargetRef, s.ContentHash, &s.Content, nil
	case semanticSharedFileScopeWorkReviewSnapshot:
		if ref.Owner != 0 || ref.Group != 0 || p.WorkContext == nil || p.WorkContext.Content == nil || ref.Slot >= len(p.WorkContext.Content.ReviewSnapshots) {
			return "", "", nil, fmt.Errorf("shared work review snapshot reference outside work scope")
		}
		s := &p.WorkContext.Content.ReviewSnapshots[ref.Slot]
		return s.TargetRef, s.ContentHash, &s.Content, nil
	case semanticSharedFileScopeInputRevision:
		w := semanticLocalWork(p, ref.Owner)
		if ref.Group != 0 || w == nil || w.InputRevision == nil {
			return "", "", nil, fmt.Errorf("shared input revision reference has no original input")
		}
		slots := w.InputRevision.inputFileSlots()
		if ref.Slot >= len(slots) {
			return "", "", nil, fmt.Errorf("shared input revision file reference outside input scope")
		}
		f := slots[ref.Slot]
		return f.TargetRef, f.ContentHash, &f.Content, nil
	case semanticSharedFileScopeGeneration:
		contexts := p.Manifest.ValidationGenerationContexts
		if ref.Group != 0 || ref.Owner < 0 || ref.Owner >= len(contexts) || contexts[ref.Owner].Context == nil || ref.Slot >= len(contexts[ref.Owner].Context.Files) {
			return "", "", nil, fmt.Errorf("shared generation file reference outside manifest scope")
		}
		f := &contexts[ref.Owner].Context.Files[ref.Slot]
		return f.TargetRef, f.ContentHash, &f.Content, nil
	case semanticSharedFileScopeInputReview:
		if ref.Owner < 0 || ref.Owner >= len(p.Manifest.ProofObligations) {
			return "", "", nil, fmt.Errorf("shared input review reference outside proof scope")
		}
		req := p.Manifest.ProofObligations[ref.Owner].ValidationProofRequirement
		if req == nil || ref.Group < 0 || ref.Group >= len(req.InputReviews) || ref.Slot >= len(req.InputReviews[ref.Group].Files) {
			return "", "", nil, fmt.Errorf("shared input review file reference outside review scope")
		}
		f := &req.InputReviews[ref.Group].Files[ref.Slot]
		return f.TargetRef, f.ContentHash, &f.Content, nil
	case semanticSharedFileScopePreviousRoundBefore:
		w := semanticLocalWork(p, ref.Owner)
		if ref.Group != 0 || w == nil || w.PreviousRound == nil || ref.Slot >= len(w.PreviousRound.Before) {
			return "", "", nil, fmt.Errorf("shared previous round before reference outside work scope")
		}
		s := &w.PreviousRound.Before[ref.Slot]
		return s.TargetRef, s.ContentHash, &s.Content, nil
	default:
		return "", "", nil, fmt.Errorf("unknown shared file reference scope %q", ref.Scope)
	}
}

func compactSemanticSharedFiles(p *runtimeSemanticAuthorityProjection, modifiedOrder []string) ([]runtimeSemanticSharedFile, []runtimeSemanticSharedFileRef) {
	slots := collectSemanticSharedFileSlots(p)
	if len(slots) == 0 {
		return nil, nil
	}
	var generationSlots, workSlots, reviewSlots []semanticSharedFileSlot
	for _, slot := range slots {
		if slot.targetRef == "" || *slot.content == "" {
			continue
		}
		switch slot.scope {
		case semanticSharedFileScopeGeneration:
			generationSlots = append(generationSlots, slot)
		case semanticSharedFileScopeWorkSnapshot, semanticSharedFileScopeWorkReviewSnapshot:
			workSlots = append(workSlots, slot)
		case semanticSharedFileScopeInputReview, semanticSharedFileScopeInputRevision:
			reviewSlots = append(reviewSlots, slot)
		}
	}
	// When generation corpus is present (proof_batch), build C3.runtime-shared-files
	// strictly from that stable corpus so per-CWI work_snapshot additions never
	// churn the shared prefix. Fall back to workSlots only when no generation
	// corpus is projected (e.g. coverage_order purpose choice).
	buildSlots := generationSlots
	extraSlots := append(append([]semanticSharedFileSlot(nil), workSlots...), reviewSlots...)
	if len(buildSlots) == 0 {
		buildSlots = workSlots
		extraSlots = reviewSlots
	}
	if len(buildSlots) == 0 {
		return nil, nil
	}
	seen := make(map[runtimeSemanticSharedFile]int, len(buildSlots))
	shared := make([]runtimeSemanticSharedFile, 0, len(buildSlots))
	for _, slot := range buildSlots {
		key := runtimeSemanticSharedFile{
			TargetRef:   slot.targetRef,
			Content:     *slot.content,
			ContentHash: slot.contentHash,
		}
		if _, exists := seen[key]; !exists {
			seen[key] = 1
			shared = append(shared, key)
		}
	}
	sortRuntimeSharedFiles(shared, modifiedOrder)
	indexByFile := make(map[runtimeSemanticSharedFile]int, len(shared))
	for i, item := range shared {
		indexByFile[item] = i
	}
	refs := make([]runtimeSemanticSharedFileRef, 0, len(buildSlots)+len(extraSlots))
	for _, slot := range buildSlots {
		key := runtimeSemanticSharedFile{
			TargetRef:   slot.targetRef,
			Content:     *slot.content,
			ContentHash: slot.contentHash,
		}
		*slot.content = ""
		refs = append(refs, runtimeSemanticSharedFileRef{
			Scope:  slot.scope,
			Owner:  slot.owner,
			Group:  slot.group,
			Slot:   slot.slot,
			Shared: indexByFile[key],
		})
	}
	for _, slot := range extraSlots {
		key := runtimeSemanticSharedFile{
			TargetRef:   slot.targetRef,
			Content:     *slot.content,
			ContentHash: slot.contentHash,
		}
		if sharedIdx, ok := indexByFile[key]; ok {
			*slot.content = ""
			refs = append(refs, runtimeSemanticSharedFileRef{
				Scope:  slot.scope,
				Owner:  slot.owner,
				Group:  slot.group,
				Slot:   slot.slot,
				Shared: sharedIdx,
			})
		}
	}
	for _, wi := range semanticLocalWorkIndexes(p) {
		w := semanticLocalWork(p, wi)
		if w == nil || w.PreviousRound == nil {
			continue
		}
		for bi := range w.PreviousRound.Before {
			s := &w.PreviousRound.Before[bi]
			if s.TargetRef == "" || s.Content == "" {
				continue
			}
			key := runtimeSemanticSharedFile{
				TargetRef:   s.TargetRef,
				Content:     s.Content,
				ContentHash: s.ContentHash,
			}
			if sharedIdx, ok := indexByFile[key]; ok {
				s.Content = ""
				refs = append(refs, runtimeSemanticSharedFileRef{
					Scope:  semanticSharedFileScopePreviousRoundBefore,
					Owner:  wi,
					Slot:   bi,
					Shared: sharedIdx,
				})
				continue
			}
			if !utf8.ValidString(s.Content) {
				continue
			}
			origRaw, err := json.Marshal(s.Content)
			if err != nil {
				continue
			}
			bestSize := len(origRaw)
			var bestRef runtimeSemanticSharedFileRef
			bestSet := false
			for si, cand := range shared {
				if cand.TargetRef != s.TargetRef {
					continue
				}
				segs, ok := buildLocalTextSegments(cand.Content, s.Content)
				if !ok {
					continue
				}
				candRef := runtimeSemanticSharedFileRef{
					Scope:    semanticSharedFileScopePreviousRoundBefore,
					Owner:    wi,
					Slot:     bi,
					Shared:   si,
					Segments: segs,
				}
				candRaw, err := json.Marshal(candRef)
				if err == nil && len(candRaw) < bestSize {
					bestSize = len(candRaw)
					bestRef = candRef
					bestSet = true
				}
			}
			if bestSet {
				s.Content = ""
				refs = append(refs, bestRef)
			}
		}
	}
	return shared, refs
}

func expandSemanticSharedFiles(p *runtimeSemanticAuthorityProjection, sharedFiles []runtimeSemanticSharedFile, refs []runtimeSemanticSharedFileRef, modifiedOrder []string) error {
	if len(sharedFiles) == 0 && len(refs) == 0 {
		return nil
	}
	if len(sharedFiles) == 0 || len(refs) == 0 {
		return fmt.Errorf("shared files and references must both be present")
	}
	if err := validateRuntimeSharedFilesOrder(sharedFiles, modifiedOrder); err != nil {
		return err
	}
	type slotKey struct {
		scope string
		owner int
		group int
		slot  int
	}
	seenSlots := make(map[slotKey]bool, len(refs))
	usedShared := make([]bool, len(sharedFiles))
	for _, ref := range refs {
		if ref.Shared < 0 || ref.Shared >= len(sharedFiles) {
			return fmt.Errorf("shared file index %d out of range", ref.Shared)
		}
		key := slotKey{scope: ref.Scope, owner: ref.Owner, group: ref.Group, slot: ref.Slot}
		if seenSlots[key] {
			return fmt.Errorf("duplicate shared file slot reference %+v", key)
		}
		seenSlots[key] = true
		targetRef, contentHash, contentPtr, err := resolveSemanticSharedFileSlot(p, ref)
		if err != nil {
			return err
		}
		shared := sharedFiles[ref.Shared]
		if len(ref.Segments) > 0 {
			if ref.Scope != semanticSharedFileScopePreviousRoundBefore || *contentPtr != "" || targetRef != shared.TargetRef {
				return fmt.Errorf("shared file segment reference outside previous round scope or target mismatch")
			}
			restored, err := expandLocalTextSegments(shared.Content, ref.Segments)
			if err != nil {
				return err
			}
			if rc.RuntimeValidationInputContentHash(restored) != contentHash {
				return fmt.Errorf("shared file segment expansion differs from original hash")
			}
			*contentPtr = restored
		} else {
			if *contentPtr != "" || targetRef != shared.TargetRef || contentHash != shared.ContentHash {
				return fmt.Errorf("shared file reference differs from slot target/hash or mixes content")
			}
			*contentPtr = shared.Content
		}
		usedShared[ref.Shared] = true
	}
	for i, used := range usedShared {
		if !used {
			return fmt.Errorf("unused shared file entry %d outside request applicability", i)
		}
	}
	return nil
}

func semanticSharedFileBodySourcesFromJSON(c3Raw []byte) []runtimeChangeReviewBodySource {
	var wire struct {
		SharedFiles []runtimeSemanticSharedFile `json:"sharedFiles"`
	}
	if json.Unmarshal(c3Raw, &wire) != nil || len(wire.SharedFiles) == 0 {
		return nil
	}
	ret := make([]runtimeChangeReviewBodySource, 0, len(wire.SharedFiles))
	for i, s := range wire.SharedFiles {
		ret = append(ret, runtimeChangeReviewBodySource{
			ref:  fmt.Sprintf("C3.runtime-shared-files.sharedFiles[%d].content", i),
			file: rc.RuntimeValidationInputReviewFile{TargetRef: s.TargetRef, ContentHash: s.ContentHash, Content: s.Content},
		})
	}
	return ret
}
