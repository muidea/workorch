package workorchruntimecontract

import (
	"fmt"
	"reflect"
	"slices"
	"strings"

	"github.com/muidea/workorch/internal/pkg/common"
)

// RuntimeSemanticImplementationWork is a sealed, bounded work purpose. The
// terminal obligation remains alongside it, unchanged. Scope is the complete
// resource-owner observation, not the terminal TargetSelection projection.
type RuntimeSemanticImplementationWork struct {
	// PurposeChoiceOnly 的 vocabulary 不授 effect，接受 order intent 后另行编译工作/终验。
	SelectedDependencyTargetRefs       []string `json:",omitempty"`
	PurposeChoiceOnly                  bool
	EffectAvailable                    bool
	RepeatedWorkStates                 int
	UnverifiedEffectRounds             int  `json:"unverifiedEffectRounds,omitempty"`
	UnverifiedEffectCheckpointRequired bool `json:"unverifiedEffectCheckpointRequired,omitempty"`
	RoundHash                          string
	Ordinal                            int
	PrecedingReceiptSetHash            string
	PolicyHash                         string
	Scope                              RuntimeImplementationWorkScopeObservation
	MutationInputCatalogs              []RuntimeOperationAdmissibility
	ExcludedTargetRefs                 []string
	PreviousRound                      *RuntimeImplementationRoundReviewSource
}

func (w RuntimeSemanticImplementationWork) Clone() RuntimeSemanticImplementationWork {
	w.Scope = w.Scope.Clone()
	w.MutationInputCatalogs = cloneRuntimeStateRawSlice(w.MutationInputCatalogs, genCloneRuntimeOperationAdmissibility)
	w.ExcludedTargetRefs = slices.Clone(w.ExcludedTargetRefs)
	w.SelectedDependencyTargetRefs = slices.Clone(w.SelectedDependencyTargetRefs)
	w.PreviousRound = w.PreviousRound.Clone()
	return w
}

func StableRuntimeSemanticImplementationWorkHash(w RuntimeSemanticImplementationWork) string {
	return implementationWorkRawHash("semantic-implementation-work:", w)
}

func (w RuntimeSemanticImplementationWork) RepeatedStateExhausted() bool {
	return w.RepeatedWorkStates >= w.Scope.Request.Policy.MaxRepeatedWorkStates
}

func (w RuntimeSemanticImplementationWork) Validate() error {
	return w.validateInSemanticSession(newRuntimeSemanticValidationSession())
}

func (w RuntimeSemanticImplementationWork) validateInSemanticSession(session *runtimeSemanticValidationSession) error {
	if err := validateImplementationDependencyRefs(w.SelectedDependencyTargetRefs); err != nil {
		return err
	}
	if w.PurposeChoiceOnly && len(w.SelectedDependencyTargetRefs) != 0 {
		return fmt.Errorf("purpose choice cannot carry a previously selected dependency")
	}
	if w.Scope.Content == nil {
		return fmt.Errorf("implementation progress requires complete current content before a semantic request")
	}
	if w.PurposeChoiceOnly && w.Ordinal > 1 && w.PreviousRound == nil {
		return fmt.Errorf("implementation purpose requires preceding original round review source")
	}
	if w.PreviousRound != nil {
		if err := w.PreviousRound.validate(); err != nil {
			return err
		}
		p := w.PreviousRound
		if !w.PurposeChoiceOnly || p.Ordinal != w.Ordinal-1 || p.DispatchID == "" || p.ReceiptSetHash != w.PrecedingReceiptSetHash || p.IntentBinding == nil || p.IntentBinding.Intent == nil || p.IntentBinding.Source.CoverageWorkItemID != w.Scope.Request.CoverageWorkItemID {
			return fmt.Errorf("implementation review source differs from preceding original round")
		}
	}
	if w.RepeatedWorkStates < 0 || w.RepeatedWorkStates >= w.Ordinal {
		return fmt.Errorf("semantic work repetition count exceeds original preceding rounds")
	}
	if w.UnverifiedEffectRounds < 0 {
		return fmt.Errorf("semantic work unverified effect count must be nonnegative")
	}
	if w.PurposeChoiceOnly {
		if (w.Scope.Request.InputRevision != nil || w.Scope.Request.Policy.MaxUnverifiedEffectRounds == 0) && (w.UnverifiedEffectRounds != 0 || w.UnverifiedEffectCheckpointRequired) {
			return fmt.Errorf("purpose choice cannot carry an ordinary unverified-effect checkpoint when input revision is active or checkpoint is disabled")
		}
		expectedCheckpoint := w.Scope.Request.InputRevision == nil && w.Scope.Request.Policy.MaxUnverifiedEffectRounds > 0 && w.UnverifiedEffectRounds >= w.Scope.Request.Policy.MaxUnverifiedEffectRounds
		if w.UnverifiedEffectCheckpointRequired != expectedCheckpoint {
			return fmt.Errorf("semantic purpose vocabulary must reflect the original unverified-effect checkpoint")
		}
		if w.EffectAvailable != (w.RepeatedWorkStates < w.Scope.Request.Policy.MaxRepeatedWorkStates && !w.UnverifiedEffectCheckpointRequired) {
			return fmt.Errorf("semantic purpose vocabulary must reflect the original repeated-state and unverified-effect guards")
		}
	} else if w.EffectAvailable || w.RepeatedWorkStates != 0 || w.UnverifiedEffectRounds != 0 || w.UnverifiedEffectCheckpointRequired {
		return fmt.Errorf("working semantic purpose cannot carry a purpose-choice availability arm")
	}
	if !implementationWorkExactRef(w.RoundHash) || w.PolicyHash != StableRuntimeImplementationWorkPolicyHash(w.Scope.Request.Policy) || w.Ordinal < 1 || (w.Ordinal == 1) != (w.PrecedingReceiptSetHash == "") {
		return fmt.Errorf("semantic implementation work requires exact policy and continuous round/receipt lineage")
	}
	if err := w.Scope.ValidateForRequest(w.Scope.Request); err != nil {
		return err
	}
	if w.Scope.Selection.Disposition != RuntimeTargetSelectionSelected && w.Scope.Selection.Disposition != RuntimeTargetSelectionScope {
		return fmt.Errorf("semantic implementation work requires an owner-selected or prospective work scope")
	}
	normalized := make([]RuntimeOperationAdmissibility, 0, len(w.MutationInputCatalogs))
	seen := make(map[string]bool, len(w.MutationInputCatalogs))
	for _, raw := range w.MutationInputCatalogs {
		catalog, err := validateRuntimeAdmissibilityInSemanticSession(raw, session)
		if err != nil {
			return err
		}
		if seen[catalog.PrerequisiteID] {
			return fmt.Errorf("runtime operation admissibility duplicates prerequisite %q", catalog.PrerequisiteID)
		}
		seen[catalog.PrerequisiteID] = true
		normalized = append(normalized, catalog)
	}
	for i, catalog := range w.MutationInputCatalogs {
		if !reflect.DeepEqual(catalog, normalized[i]) {
			return fmt.Errorf("semantic work input protection catalogs must retain canonical owner preimages")
		}
	}
	excluded := runtimeWorkInputExclusions(w.Scope.Request.Policy.OwnerModuleID, w.MutationInputCatalogs, w.Scope.Request.InputRevision)
	if !reflect.DeepEqual(excluded, w.ExcludedTargetRefs) {
		return fmt.Errorf("semantic work exclusions do not match complete mutation input catalogs")
	}
	if w.Scope.Content != nil && !slices.Equal(excluded, w.Scope.Content.ExcludedTargetRefs) {
		return fmt.Errorf("semantic work content exclusions do not match complete mutation input catalogs")
	}
	if w.PurposeChoiceOnly && w.Scope.Content != nil {
		expectedReview := runtimePreviousRoundExcludedReviewTargets(w.Scope.Selection.TargetRefs, excluded, w.PreviousRound)
		if !slices.Equal(RuntimeImplementationWorkSnapshotTargets(w.Scope.Content.ReviewSnapshots), expectedReview) {
			return fmt.Errorf("semantic work review snapshots do not match preceding round excluded targets")
		}
	}
	if len(w.SelectedDependencyTargetRefs) > w.Scope.Request.Policy.MaxTargetsPerRound {
		return fmt.Errorf("selected work dependencies exceed the sealed round limit")
	}
	for _, ref := range w.SelectedDependencyTargetRefs {
		if len(implementationTargetPolicies(w.Scope, w.ExcludedTargetRefs, ref)) == 0 {
			return fmt.Errorf("selected dependency is outside sealed work policy")
		}
	}

	return nil
}

// CompileRuntimeSemanticPlanManifestForImplementationWork derives one CWI's
// current work vocabulary from immutable Definition plus a privately persisted
// scope reservation. It does not select a next round or grant a dispatch.
func CompileRuntimeSemanticPlanManifestForImplementationWork(workspace common.WorkspaceID, run common.RunID, definition RuntimeDefinitionContext, seed RuntimeDefinitionSeed, focuses []RuntimeDefinitionFocus, execution RuntimeExecutionContract, catalogs []RuntimeOperationAdmissibility, round RuntimeImplementationWorkRound) (RuntimeSemanticPlanManifest, error) {
	return compileRuntimeWorkManifestInSession(workspace, run, definition, seed, focuses, execution, catalogs, round, newRuntimeSemanticValidationSession())
}

// The session lives only within one complete compiler/state validation call.
// All source gates remain independent; only exact raw successful catalog and
// manifest preimages can reuse their detached validation products.
func compileRuntimeWorkManifestInSession(workspace common.WorkspaceID, run common.RunID, definition RuntimeDefinitionContext, seed RuntimeDefinitionSeed, focuses []RuntimeDefinitionFocus, execution RuntimeExecutionContract, catalogs []RuntimeOperationAdmissibility, round RuntimeImplementationWorkRound, session *runtimeSemanticValidationSession) (RuntimeSemanticPlanManifest, error) {
	if err := round.validateInSemanticSession(session); err != nil {
		return RuntimeSemanticPlanManifest{}, err
	}
	if round.WorkingBinding != nil || round.DispatchID != "" || round.ScopeObservation == nil || round.WorkspaceID != workspace || round.RunID != run || round.StartupInputHash != definition.StartupInputHash || round.DefinitionSeedHash != seed.Hash {
		return RuntimeSemanticPlanManifest{}, fmt.Errorf("semantic work compiler requires an unbound same-startup scope reservation")
	}
	sources := RuntimeImplementationWorkScopeSources{WorkspaceID: workspace, RunID: run, AuthoritySnapshotID: round.ScopeRequest.AuthoritySnapshotID, Seed: seed, Focuses: focuses, Profiles: execution.ProfileContracts, CoverageWorkItemID: round.CoverageWorkItemID, ManifestBinding: round.ScopeRequest.ManifestBinding, InputRevision: round.ScopeRequest.InputRevision}
	if err := validateRuntimeWorkScopeInSession(round.ScopeRequest, sources, session); err != nil {
		return RuntimeSemanticPlanManifest{}, err
	}
	if err := definition.Validate(); err != nil {
		return RuntimeSemanticPlanManifest{}, err
	}
	if err := execution.Validate(); err != nil {
		return RuntimeSemanticPlanManifest{}, err
	}
	item, found := runtimeCoverageItemForID(seed.CoverageItems, round.CoverageWorkItemID)
	if !found {
		return RuntimeSemanticPlanManifest{}, fmt.Errorf("semantic work CWI is outside sealed Definition")
	}
	var source RuntimeDefinitionFocus
	for _, focus := range focuses {
		if len(focus.CoverageWorkItemIDs) == 1 && focus.CoverageWorkItemIDs[0] == item.ID {
			source = focus
		}
	}
	obligation, err := compileRuntimeSemanticDefinitionProofObligation(definition.Revision, item, source)
	if err != nil {
		return RuntimeSemanticPlanManifest{}, err
	}
	if err := validateRuntimeWorkCompilerCatalogsInSession(catalogs, session); err != nil {
		return RuntimeSemanticPlanManifest{}, err
	}
	policy := round.ScopeRequest.Policy
	var ownerCatalog RuntimeOperationAdmissibility
	for _, catalog := range catalogs {
		if catalog.OwnerModuleID == policy.OwnerModuleID {
			ownerCatalog = catalog
		}
	}
	if ownerCatalog.OwnerModuleID == "" || ownerCatalog.ObservedRevision != round.ScopeObservation.Selection.ObservedRevision {
		return RuntimeSemanticPlanManifest{}, fmt.Errorf("semantic work has no fresh resource-owner catalog")
	}
	kinds := []string{}
	for _, operation := range policy.AllowedOperations {
		if !containsCanonicalOperationKind(definition.CapabilityContract, operation.Kind) || !runtimeOperationKindsContain(ownerCatalog.OperationKinds, operation.Kind) {
			return RuntimeSemanticPlanManifest{}, fmt.Errorf("semantic work operation is outside sealed capability/catalog")
		}
		kinds = append(kinds, operation.Kind)
	}
	inputCatalogs := cloneRuntimeStateRawSlice(catalogs, genCloneRuntimeOperationAdmissibility)
	work := RuntimeSemanticImplementationWork{RoundHash: round.Hash, Ordinal: round.Ordinal, PrecedingReceiptSetHash: round.PrecedingReceiptSetHash, PolicyHash: round.PolicyHash, Scope: round.ScopeObservation.Clone(), MutationInputCatalogs: inputCatalogs}
	work.ExcludedTargetRefs = runtimeWorkInputExclusions(policy.OwnerModuleID, inputCatalogs, round.ScopeRequest.InputRevision)
	obligation.ImplementationWork = &work
	// Settled external prerequisite CWIs do not become provider ordering input.
	item.PrerequisiteCoverageWorkItemIDs = nil
	manifest := RuntimeSemanticPlanManifest{SchemaVersion: RuntimeSemanticPlanManifestSchemaCurrent, WorkspaceID: workspace, RunID: run,
		DefinitionRevision: definition.Revision, DefinitionSeedHash: seed.Hash, OperationContractRevision: execution.OperationContractRevision,
		CoverageItems: []RuntimeCoverageItem{item}, AllowedOwnerModuleIDs: []string{policy.OwnerModuleID}, AllowedOperationKinds: canonicalizeOperationKinds(kinds),
		AllowedTargetPolicies: append([]RuntimeOperationTargetPolicy(nil), policy.AllowedTargetPolicies...), ProofObligations: []RuntimeSemanticProofObligation{obligation}, OwnerCatalogs: []RuntimeOperationAdmissibility{ownerCatalog.Clone()}}
	manifest = manifest.Normalized()
	manifest.Hash = StableRuntimeSemanticPlanManifestHash(manifest)
	if _, err := validateRuntimeSemanticPlanManifestInSession(manifest, session); err != nil {
		return RuntimeSemanticPlanManifest{}, err
	}
	return manifest, nil
}

// CompileRuntimeSemanticImplementationPurposeManifest 复用原 semantic 请求合同与预算。
// Preview 不是 effect round；累计 ordinal 不关闭合法后继工作，重复状态保护与阶段验证检查点均不授终验 credit。
func CompileRuntimeSemanticImplementationPurposeManifest(workspace common.WorkspaceID, run common.RunID, definition RuntimeDefinitionContext, seed RuntimeDefinitionSeed, focuses []RuntimeDefinitionFocus, execution RuntimeExecutionContract, catalogs []RuntimeOperationAdmissibility, preview RuntimeImplementationWorkScopePreview, rounds []RuntimeImplementationWorkRound, choices []RuntimeImplementationWorkPurposeChoice, reopens []RuntimeImplementationWorkReopen) (RuntimeSemanticPlanManifest, error) {
	return compileRuntimeWorkPurposeInSession(workspace, run, definition, seed, focuses, execution, catalogs, preview, rounds, choices, reopens, newRuntimeSemanticValidationSession())
}

func compileRuntimeWorkPurposeInSession(workspace common.WorkspaceID, run common.RunID, definition RuntimeDefinitionContext, seed RuntimeDefinitionSeed, focuses []RuntimeDefinitionFocus, execution RuntimeExecutionContract, catalogs []RuntimeOperationAdmissibility, preview RuntimeImplementationWorkScopePreview, rounds []RuntimeImplementationWorkRound, choices []RuntimeImplementationWorkPurposeChoice, reopens []RuntimeImplementationWorkReopen, session *runtimeSemanticValidationSession) (RuntimeSemanticPlanManifest, error) {
	if preview.Observation == nil {
		return RuntimeSemanticPlanManifest{}, fmt.Errorf("implementation purpose requires complete fresh scope preview")
	}
	ordinal, preceding := 1, ""
	var previous *RuntimeImplementationRoundReviewSource
	for _, prior := range rounds {
		if prior.CoverageWorkItemID != preview.Request.CoverageWorkItemID {
			continue
		}
		if prior.CompletedReceiptSetHash == "" || prior.FailedReceiptHash != "" {
			return RuntimeSemanticPlanManifest{}, fmt.Errorf("implementation purpose cannot bypass incomplete prior work")
		}
		ordinal, preceding = prior.Ordinal+1, prior.CompletedReceiptSetHash
		var err error
		previous, err = implementationRoundReviewSource(prior)
		if err != nil {
			return RuntimeSemanticPlanManifest{}, err
		}
	}
	// 复用词汇编译器的来源校验；这个局部 value 从不入账、从不授 dispatch。
	vocabularySource := RuntimeImplementationWorkRound{WorkspaceID: workspace, RunID: run, StartupInputHash: definition.StartupInputHash, DefinitionSeedHash: seed.Hash, CoverageWorkItemID: preview.Request.CoverageWorkItemID, PolicyHash: StableRuntimeImplementationWorkPolicyHash(preview.Request.Policy), Ordinal: 1, ScopeRequest: preview.Request.Clone(), ScopeObservation: preview.Observation}
	vocabularySource.Hash = StableRuntimeImplementationWorkRoundHash(vocabularySource)
	manifest, err := compileRuntimeWorkManifestInSession(workspace, run, definition, seed, focuses, execution, catalogs, vocabularySource, session)
	if err != nil {
		return RuntimeSemanticPlanManifest{}, err
	}
	work := manifest.ProofObligations[0].ImplementationWork
	work.RepeatedWorkStates = RuntimeImplementationRepeatedWorkStates(preview, rounds)
	work.UnverifiedEffectRounds = RuntimeImplementationUnverifiedEffectRounds(preview, rounds, choices, reopens)
	work.UnverifiedEffectCheckpointRequired = preview.Request.InputRevision == nil && preview.Request.Policy.MaxUnverifiedEffectRounds > 0 && work.UnverifiedEffectRounds >= preview.Request.Policy.MaxUnverifiedEffectRounds
	work.PurposeChoiceOnly, work.EffectAvailable = true, work.RepeatedWorkStates < preview.Request.Policy.MaxRepeatedWorkStates && !work.UnverifiedEffectCheckpointRequired
	work.Ordinal, work.PrecedingReceiptSetHash = ordinal, preceding
	work.PreviousRound = previous
	work.RoundHash = implementationWorkRawHash("implementation-purpose-preview:", preview)
	manifest.Hash = StableRuntimeSemanticPlanManifestHash(manifest)
	if _, err := validateRuntimeSemanticPlanManifestInSession(manifest, session); err != nil {
		return RuntimeSemanticPlanManifest{}, err
	}
	return manifest, nil
}

func validateRuntimeSemanticImplementationWorkProofSet(set RuntimeSemanticCWIProofSet, work *RuntimeSemanticImplementationWork) error {
	if work == nil {
		return nil
	}
	if err := work.Validate(); err != nil {
		return err
	}
	return validateRuntimeSemanticImplementationWorkProofSetAgainstValidatedWork(set, work)
}

// Only called after the exact work body has passed the complete manifest/work
// validator in this same call. It still checks every proposal and target; it
// never grants authority and cannot be used by an unvalidated public ingress.
func validateRuntimeSemanticImplementationWorkProofSetAgainstValidatedWork(set RuntimeSemanticCWIProofSet, work *RuntimeSemanticImplementationWork) error {
	if work == nil {
		return nil
	}
	if set.CoverageWorkItemID != work.Scope.Request.CoverageWorkItemID {
		if len(set.Proposals) > 0 && set.Proposals[0].CoverageWorkItemID != "" {
			return runtimeSemanticProposalViolation(set.Proposals[0], 0, "coverageWorkItemId", RuntimeSemanticConstraintAllowedValue, string(set.Proposals[0].CoverageWorkItemID), nil, []string{string(work.Scope.Request.CoverageWorkItemID)}, fmt.Errorf("semantic work requires bounded proposals for its exact CWI"))
		}
		return fmt.Errorf("semantic work requires bounded proposals for its exact CWI")
	}
	if len(set.Proposals) == 0 {
		return fmt.Errorf("semantic work requires bounded proposals for its exact CWI")
	}
	if len(set.Proposals) > work.Scope.Request.Policy.MaxTargetsPerRound {
		return runtimeSemanticProposalViolation(set.Proposals[0], 0, "target", RuntimeSemanticConstraintRelational, fmt.Sprintf("proposal_count_%d", len(set.Proposals)), []string{fmt.Sprintf("at most %d proposals", work.Scope.Request.Policy.MaxTargetsPerRound)}, nil, fmt.Errorf("semantic work requires bounded proposals for its exact CWI"))
	}
	seen := map[string]bool{}
	for proposalIndex, proposal := range set.Proposals {
		targets, err := validateRuntimeSemanticWorkProposalTargetsAt(proposalIndex, proposal, work)
		if err != nil {
			return err
		}
		for _, target := range targets {
			if seen[target] {
				return runtimeSemanticProposalViolation(proposal, proposalIndex, "target", RuntimeSemanticConstraintRelational, target, []string{"unique target across work proposals"}, nil, fmt.Errorf("semantic work target is duplicate"))
			}
			seen[target] = true
		}
	}
	if err := validateSelectedDependencyProposals(&RuntimeImplementationIntent{DependencyTargetRefs: work.SelectedDependencyTargetRefs}, set.Proposals); err != nil {
		return err
	}
	if len(seen) > work.Scope.Request.Policy.MaxTargetsPerRound {
		return runtimeSemanticProposalViolation(set.Proposals[0], 0, "target", RuntimeSemanticConstraintRelational, fmt.Sprintf("count_%d", len(seen)), []string{fmt.Sprintf("at most %d unique collective targets", work.Scope.Request.Policy.MaxTargetsPerRound)}, nil, fmt.Errorf("semantic work collective targets exceed round limit"))
	}
	return nil
}

// A capability feasibility probe receives one proposal, not the full proof set.
// It checks that proposal's applicable work constraints with the same rule;
// collective dependency coverage remains on complete-document admission.
func validateRuntimeSemanticWorkProposalTargets(proposal RuntimeSemanticProofProposal, work *RuntimeSemanticImplementationWork) ([]string, error) {
	return validateRuntimeSemanticWorkProposalTargetsAt(0, proposal, work)
}

func validateRuntimeSemanticWorkProposalTargetsAt(proposalIndex int, proposal RuntimeSemanticProofProposal, work *RuntimeSemanticImplementationWork) ([]string, error) {
	policy := work.Scope.Request.Policy
	if proposal.CoverageWorkItemID != work.Scope.Request.CoverageWorkItemID {
		return nil, runtimeSemanticProposalViolation(proposal, proposalIndex, "coverageWorkItemId", RuntimeSemanticConstraintAllowedValue, string(proposal.CoverageWorkItemID), nil, []string{string(work.Scope.Request.CoverageWorkItemID)}, fmt.Errorf("semantic work proposal exceeds immutable work policy or borrows terminal/input-review proof"))
	}
	if proposal.OwnerModuleID != policy.OwnerModuleID {
		return nil, runtimeSemanticProposalViolation(proposal, proposalIndex, "ownerModuleId", RuntimeSemanticConstraintAllowedValue, proposal.OwnerModuleID, nil, []string{policy.OwnerModuleID}, fmt.Errorf("semantic work proposal exceeds immutable work policy or borrows terminal/input-review proof"))
	}
	if !slices.Contains(policy.AllowedOperations, RuntimeOperationVariantRef{Kind: proposal.OperationKind, VariantID: proposal.OperationVariantID}) {
		allowedKinds := make([]string, 0, len(policy.AllowedOperations))
		for _, op := range policy.AllowedOperations {
			if op.VariantID != "" {
				allowedKinds = append(allowedKinds, op.Kind+"/"+op.VariantID)
			} else {
				allowedKinds = append(allowedKinds, op.Kind)
			}
		}
		return nil, runtimeSemanticProposalViolation(proposal, proposalIndex, "operationKind", RuntimeSemanticConstraintAllowedValue, proposal.OperationKind, nil, allowedKinds, fmt.Errorf("semantic work proposal exceeds immutable work policy or borrows terminal/input-review proof"))
	}
	if !slices.Contains(policy.AllowedTargetPolicies, proposal.Target.Policy) {
		return nil, runtimeSemanticProposalViolation(proposal, proposalIndex, "target.policy", RuntimeSemanticConstraintAllowedValue, string(proposal.Target.Policy), nil, runtimeSemanticTargetPoliciesAsStrings(policy.AllowedTargetPolicies), fmt.Errorf("semantic work proposal exceeds immutable work policy or borrows terminal/input-review proof"))
	}
	if !slices.Equal(proposal.RequiredEvidenceKinds, []string{EvidenceKindStateChange}) {
		return nil, runtimeSemanticProposalViolation(proposal, proposalIndex, "requiredEvidenceKinds", RuntimeSemanticConstraintAllowedValue, strings.Join(proposal.RequiredEvidenceKinds, ","), nil, []string{EvidenceKindStateChange}, fmt.Errorf("semantic work proposal exceeds immutable work policy or borrows terminal/input-review proof"))
	}
	if !slices.Equal(proposal.RequiredEffectScopes, []RuntimeEffectScope{RuntimeEffectWorkspaceDurable}) {
		scopes := make([]string, 0, len(proposal.RequiredEffectScopes))
		for _, scope := range proposal.RequiredEffectScopes {
			scopes = append(scopes, string(scope))
		}
		actualScope := strings.Join(scopes, ",")
		if actualScope == "" {
			actualScope = "empty"
		}
		return nil, runtimeSemanticProposalViolation(proposal, proposalIndex, "requiredEffectScopes", RuntimeSemanticConstraintAllowedValue, actualScope, nil, []string{string(RuntimeEffectWorkspaceDurable)}, fmt.Errorf("semantic work proposal exceeds immutable work policy or borrows terminal/input-review proof"))
	}
	if proposal.ValidationRecipeID != "" {
		return nil, runtimeSemanticProposalViolation(proposal, proposalIndex, "validationRecipeId", RuntimeSemanticConstraintAllowedValue, proposal.ValidationRecipeID, nil, nil, fmt.Errorf("semantic work proposal exceeds immutable work policy or borrows terminal/input-review proof"))
	}
	if len(proposal.RequiredCheckRefs) != 0 {
		return nil, runtimeSemanticProposalViolation(proposal, proposalIndex, "requiredCheckRefs", RuntimeSemanticConstraintAllowedValue, strings.Join(proposal.RequiredCheckRefs, ","), nil, nil, fmt.Errorf("semantic work proposal exceeds immutable work policy or borrows terminal/input-review proof"))
	}
	if proposal.ValidationInputReview != nil {
		return nil, runtimeSemanticProposalViolation(proposal, proposalIndex, "validationInputReview", RuntimeSemanticConstraintAllowedValue, "unexpected", nil, nil, fmt.Errorf("semantic work proposal exceeds immutable work policy or borrows terminal/input-review proof"))
	}
	targets := RuntimeSemanticProposalTargetRefs(proposal)
	if err := validateRuntimeInputRevisionTargets(work.Scope.Request.InputRevision, proposal); err != nil {
		return nil, runtimeSemanticProposalViolation(proposal, proposalIndex, "target", RuntimeSemanticConstraintRelational, strings.Join(targets, ","), []string{"existing reviewed input target or valid dependency"}, nil, err)
	}
	if len(targets) == 0 || len(targets) > policy.MaxTargetsPerRound {
		return nil, runtimeSemanticProposalViolation(proposal, proposalIndex, "target", RuntimeSemanticConstraintRelational, fmt.Sprintf("count_%d", len(targets)), []string{fmt.Sprintf("1..%d eligible targets", policy.MaxTargetsPerRound)}, nil, fmt.Errorf("semantic work requires bounded exact targets; selector alone cannot authorize effects"))
	}
	seen := map[string]bool{}
	for _, target := range targets {
		if seen[target] || !implementationTargetEligible(work.Scope, work.ExcludedTargetRefs, target, proposal.Target.Policy) {
			return nil, runtimeSemanticProposalViolation(proposal, proposalIndex, "target", RuntimeSemanticConstraintRelational, target, []string{"unique unexcluded target within current work policy"}, nil, fmt.Errorf("semantic work target is duplicate, protected or outside original scope"))
		}
		seen[target] = true
	}
	if proposal.Target.Policy == RuntimeOperationTargetPolicyProspectiveOwnerTarget && !SameRuntimeProspectiveTargetAllOfConstraintRefs(proposal.Target.ProspectiveConstraintRefs, policy.ProspectiveTargetAllOfConstraintRefs) {
		return nil, runtimeSemanticProposalViolation(proposal, proposalIndex, "target.prospectiveConstraintRefs", RuntimeSemanticConstraintRequired, strings.Join(proposal.Target.ProspectiveConstraintRefs, ","), policy.ProspectiveTargetAllOfConstraintRefs, nil, fmt.Errorf("semantic work prospective constraints differ from sealed policy"))
	}
	return targets, nil
}
