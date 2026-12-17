package workorchruntimecontract

import (
	"fmt"
	"strings"
)

// InternImmutableRuntimeStateHistory structurally deduplicates repeated
// immutable history subgraphs (catalogs, validation generation contexts, file
// snapshot contents, working bindings, scope observations, and retired semantic
// manifests) inside one RuntimeStateRecord while clipping every shared slice's
// capacity so copy-on-append isolation and RuntimeRawEqual/StableHash values
// remain identical. Mutable active fields (Decision, ActiveDispatch, active
// SemanticPlanning.Manifest, and open ImplementationWork rounds) are not
// shared across mutable aliases.
func InternImmutableRuntimeStateHistory(state *RuntimeStateRecord) {
	if state == nil {
		return
	}
	interner := newRuntimeStateHistoryInterner()
	state.Facts.Resources.OperationAdmissibilities = interner.internAdmissibilities(state.Facts.Resources.OperationAdmissibilities)
	state.Facts.Resources.TargetSnapshots = interner.internTargetSnapshots(state.Facts.Resources.TargetSnapshots)
	if len(state.SemanticPlanning.History) > 0 {
		history := make([]RuntimeSemanticPlanningGeneration, len(state.SemanticPlanning.History))
		copy(history, state.SemanticPlanning.History)
		for i := range history {
			interner.internSemanticGeneration(&history[i])
		}
		state.SemanticPlanning.History = clipRuntimeStateRawSliceCap(history)
	}
	if state.SemanticPlanning.HistoryArchive != nil {
		archiveCopy := *state.SemanticPlanning.HistoryArchive
		segments := make([][]RuntimeSemanticPlanningGeneration, len(archiveCopy.Segments))
		for sIdx := range archiveCopy.Segments {
			origSeg := archiveCopy.Segments[sIdx]
			if origSeg == nil {
				continue
			}
			segment := make([]RuntimeSemanticPlanningGeneration, len(origSeg))
			copy(segment, origSeg)
			for gIdx := range segment {
				interner.internSemanticGeneration(&segment[gIdx])
			}
			segments[sIdx] = clipRuntimeStateRawSliceCap(segment)
		}
		archiveCopy.Segments = clipRuntimeStateRawSliceCap(segments)
		state.SemanticPlanning.HistoryArchive = &archiveCopy
	}

	if len(state.ImplementationWork.Rounds) > 0 {
		rounds := make([]RuntimeImplementationWorkRound, len(state.ImplementationWork.Rounds))
		copy(rounds, state.ImplementationWork.Rounds)
		for i := range rounds {
			round := &rounds[i]
			if round.CompletedReceiptSetHash == "" && round.FailedReceiptHash == "" {
				continue
			}
			round.ScopeObservation = interner.internScopeObservation(round.ScopeObservation)
			round.WorkingBinding = interner.internWorkingBinding(round.WorkingBinding)
			round.GovernanceDispatchIDs = clipRuntimeStateRawSliceCap(round.GovernanceDispatchIDs)
		}
		state.ImplementationWork.Rounds = clipRuntimeStateRawSliceCap(rounds)
	}

	if len(state.CompletedDispatches) > 0 {
		dispatches := make([]RuntimeDispatchRecord, len(state.CompletedDispatches))
		copy(dispatches, state.CompletedDispatches)
		for i := range dispatches {
			d := &dispatches[i]
			d.OperationAdmissibilities = interner.internAdmissibilities(d.OperationAdmissibilities)
			if d.AssessmentAuthorityInput != nil && len(d.AssessmentAuthorityInput.OperationAdmissibilities) > 0 {
				copyInput := *d.AssessmentAuthorityInput
				copyInput.OperationAdmissibilities = interner.internAdmissibilities(copyInput.OperationAdmissibilities)
				copyInput.CatalogIdentities = clipRuntimeStateRawSliceCap(copyInput.CatalogIdentities)
				d.AssessmentAuthorityInput = &copyInput
			}
			if d.ImplementationWorkCommitment != nil {
				work := *d.ImplementationWorkCommitment
				work.ScopeObservation = interner.internScopeObservation(work.ScopeObservation)
				work.WorkingBinding = interner.internWorkingBinding(work.WorkingBinding)
				work.GovernanceDispatchIDs = clipRuntimeStateRawSliceCap(work.GovernanceDispatchIDs)
				d.ImplementationWorkCommitment = &work
			}
		}
		state.CompletedDispatches = clipRuntimeStateRawSliceCap(dispatches)
	}

	if len(state.CandidateAttempts) > 0 {
		attempts := make([]RuntimeCandidateAttemptRecord, len(state.CandidateAttempts))
		copy(attempts, state.CandidateAttempts)
		for i := range attempts {
			attempt := &attempts[i]
			if attempt.AdmissionImplementationWorkCommitment != nil {
				work := *attempt.AdmissionImplementationWorkCommitment
				work.ScopeObservation = interner.internScopeObservation(work.ScopeObservation)
				work.WorkingBinding = interner.internWorkingBinding(work.WorkingBinding)
				work.GovernanceDispatchIDs = clipRuntimeStateRawSliceCap(work.GovernanceDispatchIDs)
				attempt.AdmissionImplementationWorkCommitment = &work
			}
			if attempt.CompiledValidation != nil && attempt.CompiledValidation.CandidateManifest != nil {
				cvCopy := *attempt.CompiledValidation
				cvCopy.CandidateManifest = interner.internCandidateManifest(cvCopy.CandidateManifest)
				attempt.CompiledValidation = &cvCopy
			}
			if attempt.CompiledAssessment != nil && attempt.CompiledAssessment.CandidateManifest != nil {
				caCopy := *attempt.CompiledAssessment
				caCopy.CandidateManifest = interner.internCandidateManifest(caCopy.CandidateManifest)
				attempt.CompiledAssessment = &caCopy
			}
		}
		state.CandidateAttempts = clipRuntimeStateRawSliceCap(attempts)
	}

	if len(state.CandidateRequestSessions) > 0 {
		sessions := make([]RuntimeCandidateRequestSession, len(state.CandidateRequestSessions))
		copy(sessions, state.CandidateRequestSessions)
		for i := range sessions {
			session := &sessions[i]
			if session.CandidateManifest != nil {
				session.CandidateManifest = interner.internCandidateManifest(session.CandidateManifest)
			}
		}
		state.CandidateRequestSessions = clipRuntimeStateRawSliceCap(sessions)
	}
}

type runtimeStateHistoryInterner struct {
	contentStrings     map[string][]string
	genCtxs            map[string][]*RuntimeValidationGenerationContext
	surfaces           map[string][][]RuntimeValidationSurface
	admissibilities    map[string][]RuntimeOperationAdmissibility
	admissibilityLists map[string][][]RuntimeOperationAdmissibility
	workingBindings    map[string][]*RuntimeImplementationWorkingBinding
	scopeObservations  map[string][]*RuntimeImplementationWorkScopeObservation
	candidateManifests map[string][]*RuntimeCandidateContractManifest
	semanticManifests  map[string][]*RuntimeSemanticPlanManifest
}

func newRuntimeStateHistoryInterner() *runtimeStateHistoryInterner {
	return &runtimeStateHistoryInterner{
		contentStrings:     make(map[string][]string),
		genCtxs:            make(map[string][]*RuntimeValidationGenerationContext),
		surfaces:           make(map[string][][]RuntimeValidationSurface),
		admissibilities:    make(map[string][]RuntimeOperationAdmissibility),
		admissibilityLists: make(map[string][][]RuntimeOperationAdmissibility),
		workingBindings:    make(map[string][]*RuntimeImplementationWorkingBinding),
		scopeObservations:  make(map[string][]*RuntimeImplementationWorkScopeObservation),
		candidateManifests: make(map[string][]*RuntimeCandidateContractManifest),
		semanticManifests:  make(map[string][]*RuntimeSemanticPlanManifest),
	}
}

func (in *runtimeStateHistoryInterner) internContent(contentHash, content string) string {
	if contentHash == "" || content == "" {
		return content
	}
	for _, existing := range in.contentStrings[contentHash] {
		if existing == content {
			return existing
		}
	}
	in.contentStrings[contentHash] = append(in.contentStrings[contentHash], content)
	return content
}

func (in *runtimeStateHistoryInterner) internTargetSnapshots(items []TargetSnapshot) []TargetSnapshot {
	if len(items) == 0 {
		return items
	}
	out := make([]TargetSnapshot, len(items))
	copy(out, items)
	for i := range out {
		out[i].Content = in.internContent(out[i].ContentHash, out[i].Content)
	}
	return clipRuntimeStateRawSliceCap(out)
}

func (in *runtimeStateHistoryInterner) internReviewFiles(files []RuntimeValidationInputReviewFile) []RuntimeValidationInputReviewFile {
	if len(files) == 0 {
		return files
	}
	out := make([]RuntimeValidationInputReviewFile, len(files))
	copy(out, files)
	for i := range out {
		out[i].Content = in.internContent(out[i].ContentHash, out[i].Content)
	}
	return clipRuntimeStateRawSliceCap(out)
}

func (in *runtimeStateHistoryInterner) internGenCtx(c *RuntimeValidationGenerationContext) *RuntimeValidationGenerationContext {
	if c == nil {
		return nil
	}
	candidate := *c
	candidate.Files = in.internReviewFiles(candidate.Files)
	key := candidate.Version + "\x00" + candidate.ContractRef + "\x00" + candidate.ObservedRevision + "\x00" + string(candidate.Outcome)
	for _, existing := range in.genCtxs[key] {
		if runtimeRawEqual(existing, &candidate) {
			return existing
		}
	}
	stored := &candidate
	in.genCtxs[key] = append(in.genCtxs[key], stored)
	return stored
}

func (in *runtimeStateHistoryInterner) internValidationSurfaces(list []RuntimeValidationSurface) []RuntimeValidationSurface {
	if list == nil {
		return nil
	}
	if len(list) == 0 {
		return list[:0:0]
	}
	out := make([]RuntimeValidationSurface, len(list))
	copy(out, list)
	for i := range out {
		s := &out[i]
		s.GenerationContext = in.internGenCtx(s.GenerationContext)
		s.InputTargetRefs = clipRuntimeStateRawSliceCap(s.InputTargetRefs)
		s.CheckRefs = clipRuntimeStateRawSliceCap(s.CheckRefs)
		if len(s.ProofRequirementBindings) > 0 {
			bindings := make([]RuntimeValidationProofRequirementBinding, len(s.ProofRequirementBindings))
			copy(bindings, s.ProofRequirementBindings)
			for bIdx := range bindings {
				b := &bindings[bIdx]
				b.RequiredCheckRefs = clipRuntimeStateRawSliceCap(b.RequiredCheckRefs)
				b.CheckAttestations = clipRuntimeStateRawSliceCap(b.CheckAttestations)
				if b.InputReview != nil {
					rev := *b.InputReview
					rev.Files = in.internReviewFiles(rev.Files)
					b.InputReview = &rev
				}
			}
			s.ProofRequirementBindings = clipRuntimeStateRawSliceCap(bindings)
		}
		s.ProofRequirementPreparations = clipRuntimeStateRawSliceCap(s.ProofRequirementPreparations)
		s.PreparationContentContracts = clipRuntimeStateRawSliceCap(s.PreparationContentContracts)
	}
	clipped := clipRuntimeStateRawSliceCap(out)
	key := fmt.Sprintf("%d:%s:%s", len(clipped), clipped[0].ID, clipped[len(clipped)-1].ID)
	for _, existing := range in.surfaces[key] {
		if runtimeRawEqual(existing, clipped) {
			return existing
		}
	}
	in.surfaces[key] = append(in.surfaces[key], clipped)
	return clipped
}

func (in *runtimeStateHistoryInterner) internAdmissibility(c RuntimeOperationAdmissibility) RuntimeOperationAdmissibility {
	c.OperationKinds = clipRuntimeStateRawSliceCap(c.OperationKinds)
	c.OperationVariants = clipRuntimeStateRawSliceCap(c.OperationVariants)
	c.TargetParameterBindings = clipRuntimeStateRawSliceCap(c.TargetParameterBindings)
	c.TargetRefs = clipRuntimeStateRawSliceCap(c.TargetRefs)
	c.SelectorRefs = clipRuntimeStateRawSliceCap(c.SelectorRefs)
	c.ConstraintRefs = clipRuntimeStateRawSliceCap(c.ConstraintRefs)
	c.ValidationRecipeRefs = clipRuntimeStateRawSliceCap(c.ValidationRecipeRefs)
	c.ValidationSurfaces = in.internValidationSurfaces(c.ValidationSurfaces)
	c.OperationPolicies = clipRuntimeStateRawSliceCap(c.OperationPolicies)
	c.MCPCapabilities = clipRuntimeStateRawSliceCap(c.MCPCapabilities)
	c.ValidationRecipes = clipRuntimeStateRawSliceCap(c.ValidationRecipes)
	key := c.OwnerModuleID + "\x00" + c.SnapshotID + "\x00" + c.ObservedRevision + "\x00" + c.PrerequisiteID
	for _, existing := range in.admissibilities[key] {
		if runtimeRawEqual(existing, c) {
			return existing
		}
	}
	in.admissibilities[key] = append(in.admissibilities[key], c)
	return c
}

func (in *runtimeStateHistoryInterner) internAdmissibilities(list []RuntimeOperationAdmissibility) []RuntimeOperationAdmissibility {
	if list == nil {
		return nil
	}
	if len(list) == 0 {
		return list[:0:0]
	}
	out := make([]RuntimeOperationAdmissibility, len(list))
	var b strings.Builder
	b.Grow(len(list) * 24)
	for i := range list {
		out[i] = in.internAdmissibility(list[i])
		if i != 0 {
			b.WriteByte('|')
		}
		b.WriteString(out[i].OwnerModuleID)
		b.WriteByte(':')
		b.WriteString(out[i].SnapshotID)
	}
	clipped := clipRuntimeStateRawSliceCap(out)
	key := b.String()
	for _, existing := range in.admissibilityLists[key] {
		if runtimeRawEqual(existing, clipped) {
			return existing
		}
	}
	in.admissibilityLists[key] = append(in.admissibilityLists[key], clipped)
	return clipped
}

func (in *runtimeStateHistoryInterner) internScopeObservation(obs *RuntimeImplementationWorkScopeObservation) *RuntimeImplementationWorkScopeObservation {
	if obs == nil {
		return nil
	}
	candidate := *obs
	if candidate.Content != nil {
		contentCopy := *candidate.Content
		contentCopy.ExcludedTargetRefs = clipRuntimeStateRawSliceCap(contentCopy.ExcludedTargetRefs)
		contentCopy.Snapshots = in.internTargetSnapshots(contentCopy.Snapshots)
		contentCopy.ReviewSnapshots = in.internTargetSnapshots(contentCopy.ReviewSnapshots)
		candidate.Content = &contentCopy
	}
	key := candidate.Request.RequestID + "\x00" + candidate.Selection.PrerequisiteID + "\x00" + candidate.Selection.ObservedRevision
	for _, existing := range in.scopeObservations[key] {
		if runtimeRawEqual(existing, &candidate) {
			return existing
		}
	}
	stored := &candidate
	in.scopeObservations[key] = append(in.scopeObservations[key], stored)
	return stored
}

func (in *runtimeStateHistoryInterner) internWorkingBinding(b *RuntimeImplementationWorkingBinding) *RuntimeImplementationWorkingBinding {
	if b == nil {
		return nil
	}
	candidate := *b
	candidate.Proposals = clipRuntimeStateRawSliceCap(candidate.Proposals)
	candidate.Feasibilities = clipRuntimeStateRawSliceCap(candidate.Feasibilities)
	candidate.OwnerCatalog = in.internAdmissibility(candidate.OwnerCatalog)
	candidate.CatalogObservation.Dependencies = clipRuntimeStateRawSliceCap(candidate.CatalogObservation.Dependencies)
	candidate.MutationInputCatalogs = in.internAdmissibilities(candidate.MutationInputCatalogs)
	candidate.ExcludedTargetRefs = clipRuntimeStateRawSliceCap(candidate.ExcludedTargetRefs)
	candidate.RejectedInputRevisionContents = clipRuntimeStateRawSliceCap(candidate.RejectedInputRevisionContents)
	key := candidate.Hash
	if key == "" {
		key = candidate.SemanticManifestHash
	}
	for _, existing := range in.workingBindings[key] {
		if runtimeRawEqual(existing, &candidate) {
			return existing
		}
	}
	stored := &candidate
	in.workingBindings[key] = append(in.workingBindings[key], stored)
	return stored
}

func (in *runtimeStateHistoryInterner) internCandidateManifest(m *RuntimeCandidateContractManifest) *RuntimeCandidateContractManifest {
	if m == nil {
		return nil
	}
	candidate := *m
	candidate.MutationInputCatalogs = in.internAdmissibilities(candidate.MutationInputCatalogs)
	candidate.ImplementationWorkingBinding = in.internWorkingBinding(candidate.ImplementationWorkingBinding)
	candidate.Bindings = clipRuntimeStateRawSliceCap(candidate.Bindings)
	candidate.Operations = clipRuntimeStateRawSliceCap(candidate.Operations)
	candidate.TargetRefs = clipRuntimeStateRawSliceCap(candidate.TargetRefs)
	key := candidate.Hash
	for _, existing := range in.candidateManifests[key] {
		if runtimeRawEqual(existing, &candidate) {
			return existing
		}
	}
	stored := &candidate
	in.candidateManifests[key] = append(in.candidateManifests[key], stored)
	return stored
}

func (in *runtimeStateHistoryInterner) internSemanticManifest(m *RuntimeSemanticPlanManifest) *RuntimeSemanticPlanManifest {
	if m == nil {
		return nil
	}
	candidate := *m
	candidate.OwnerCatalogs = in.internAdmissibilities(candidate.OwnerCatalogs)
	candidate.OwnerFactDependencyCatalogs = in.internAdmissibilities(candidate.OwnerFactDependencyCatalogs)
	candidate.CoverageItems = clipRuntimeStateRawSliceCap(candidate.CoverageItems)
	candidate.AllowedOwnerModuleIDs = clipRuntimeStateRawSliceCap(candidate.AllowedOwnerModuleIDs)
	candidate.AllowedOperationKinds = clipRuntimeStateRawSliceCap(candidate.AllowedOperationKinds)
	candidate.AllowedTargetPolicies = clipRuntimeStateRawSliceCap(candidate.AllowedTargetPolicies)
	candidate.InputReviewInformation = clipRuntimeStateRawSliceCap(candidate.InputReviewInformation)
	candidate.ImplementationWorkInformation = clipRuntimeStateRawSliceCap(candidate.ImplementationWorkInformation)
	if len(candidate.ProofObligations) > 0 {
		obligations := make([]RuntimeSemanticProofObligation, len(candidate.ProofObligations))
		copy(obligations, candidate.ProofObligations)
		for i := range obligations {
			po := &obligations[i]
			if po.ImplementationWork != nil {
				iw := *po.ImplementationWork
				iw.MutationInputCatalogs = in.internAdmissibilities(iw.MutationInputCatalogs)
				iw.ExcludedTargetRefs = clipRuntimeStateRawSliceCap(iw.ExcludedTargetRefs)
				iw.Scope.Content = nil
				if po.ImplementationWork.Scope.Content != nil {
					scopeCopy := po.ImplementationWork.Scope
					contentCopy := *po.ImplementationWork.Scope.Content
					contentCopy.ExcludedTargetRefs = clipRuntimeStateRawSliceCap(contentCopy.ExcludedTargetRefs)
					contentCopy.Snapshots = in.internTargetSnapshots(contentCopy.Snapshots)
					contentCopy.ReviewSnapshots = in.internTargetSnapshots(contentCopy.ReviewSnapshots)
					scopeCopy.Content = &contentCopy
					iw.Scope = scopeCopy
				}
				po.ImplementationWork = &iw
			}
		}
		candidate.ProofObligations = clipRuntimeStateRawSliceCap(obligations)
	}
	key := candidate.Hash
	for _, existing := range in.semanticManifests[key] {
		if runtimeRawEqual(existing, &candidate) {
			return existing
		}
	}
	stored := &candidate
	in.semanticManifests[key] = append(in.semanticManifests[key], stored)
	return stored
}

func (in *runtimeStateHistoryInterner) internSemanticGeneration(g *RuntimeSemanticPlanningGeneration) {
	if g == nil {
		return
	}
	g.InvalidationSignatures = clipRuntimeStateRawSliceCap(g.InvalidationSignatures)
	g.PrerequisiteIDs = clipRuntimeStateRawSliceCap(g.PrerequisiteIDs)
	g.ReopenedCoverageIDs = clipRuntimeStateRawSliceCap(g.ReopenedCoverageIDs)
	g.ReopenTriggerRefs = clipRuntimeStateRawSliceCap(g.ReopenTriggerRefs)
	g.ChangedCoverageIDs = clipRuntimeStateRawSliceCap(g.ChangedCoverageIDs)
	g.ClosureChangeTriggerRefs = clipRuntimeStateRawSliceCap(g.ClosureChangeTriggerRefs)
	g.Snapshot.Manifest = in.internSemanticManifest(g.Snapshot.Manifest)
	g.Snapshot.Feasibilities = clipRuntimeStateRawSliceCap(g.Snapshot.Feasibilities)
	g.Snapshot.BatchFeasibilityResults = clipRuntimeStateRawSliceCap(g.Snapshot.BatchFeasibilityResults)
	g.Snapshot.BatchDocuments = clipRuntimeStateRawSliceCap(g.Snapshot.BatchDocuments)
	g.Snapshot.Rejections = clipRuntimeStateRawSliceCap(g.Snapshot.Rejections)
	g.Snapshot.FeasibilityGaps = clipRuntimeStateRawSliceCap(g.Snapshot.FeasibilityGaps)
}
