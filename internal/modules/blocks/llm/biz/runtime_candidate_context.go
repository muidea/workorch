package llm

import (
	"fmt"
	"sort"

	llmmodels "github.com/muidea/workorch/internal/modules/blocks/llm/pkg/models"
	"github.com/muidea/workorch/internal/pkg/common"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

type runtimeCandidateDefinitionProjection struct {
	Revision          string                                            `json:"revision"`
	GoalID            common.GoalID                                     `json:"goalId"`
	GoalDefinition    string                                            `json:"goalDefinition"`
	DoDID             common.DoDID                                      `json:"doDId"`
	DoDDefinition     string                                            `json:"doDDefinition"`
	ChangeImpact      *runtimecontract.RuntimeDefinitionChangeImpact    `json:"changeImpact,omitempty"`
	SourceObligations *runtimecontract.RuntimeSourceObligationInventory `json:"sourceObligations,omitempty"`
}

// runtimeCandidateAuthorityResourceProjection is the provider-facing C3 view
// of current owner facts. The sealed manifest already contains the complete
// operation catalog, target authorization and freshness snapshot identities,
// so C3 must not publish the raw owner catalogs or prerequisite-observation
// ledger a second time. This projection is derived without mutating the
// EventHub command or persisted Runtime aggregate.
type runtimeCandidateAuthorityResourceProjection struct {
	TargetSnapshotRefs          []runtimeCandidateWorkFileRef                        `json:"targetSnapshotRefs,omitempty"`
	TargetSnapshotReferenceRule string                                               `json:"targetSnapshotReferenceRule,omitempty"`
	Manifest                    *runtimecontract.WorkspaceManifest                   `json:"manifest,omitempty"`
	TargetSnapshots             []runtimecontract.TargetSnapshot                     `json:"targetSnapshots,omitempty"`
	TargetSelection             *runtimecontract.RuntimeTargetSelection              `json:"targetSelection,omitempty"`
	FailureTarget               *runtimeCandidateAuthorityFailureTargetProjection    `json:"failureTarget,omitempty"`
	PendingCapabilityTargets    []runtimeCandidateCapabilityPendingTargetsProjection `json:"pendingCapabilityTargets,omitempty"`
}

type runtimeCandidateCapabilityPendingTargetsProjection struct {
	OwnerModuleID       string   `json:"ownerModuleId"`
	CapabilityStateKind string   `json:"capabilityStateKind"`
	SubjectRef          string   `json:"subjectRef"`
	PendingTargetRefs   []string `json:"pendingTargetRefs"`
}

type runtimeCandidateAuthorityFailureTargetProjection struct {
	Signature  string   `json:"signature,omitempty"`
	TargetRefs []string `json:"targetRefs,omitempty"`
}

type runtimeCandidateActivationProjection struct {
	DialogLanguage     string                                        `json:"dialogLanguage,omitempty"`
	CurrentStage       string                                        `json:"currentStage,omitempty"`
	Soul               *runtimecontract.RuntimeSoulContext           `json:"soul,omitempty"`
	Skills             []runtimecontract.RuntimeSkillContext         `json:"skills,omitempty"`
	SkillContextBudget *runtimecontract.RuntimeSkillContextBudget    `json:"skillContextBudget,omitempty"`
	MCPServerIDs       []common.MCPServerID                          `json:"mcpServerIds,omitempty"`
	MCPCapabilities    []runtimecontract.RuntimeMCPCapabilityContext `json:"mcpCapabilities,omitempty"`
	Memories           []runtimecontract.RuntimeMemoryContext        `json:"memories,omitempty"`
	EvidencePolicyIDs  []string                                      `json:"evidencePolicyIds,omitempty"`
	Continuation       *runtimecontract.RuntimeContinuationContext   `json:"continuation,omitempty"`
}

const candidateChangeReviewRef = "C3.runtime-shared-files.changeReview"

type runtimeCandidateChangeReviewWire struct {
	*runtimecontract.RuntimeChangeReviewContext
	FileRefs     []runtimeChangeReviewFileRef     `json:"changeReviewFileRefs,omitempty"`
	BaselineRefs []runtimeChangeReviewBaselineRef `json:"changeReviewBaselineRefs,omitempty"`
	ValueRefs    []runtimeChangeReviewValueRef    `json:"changeReviewValueRefs,omitempty"`
}

func compactCandidateAuthorityChangeReview(c *runtimecontract.RuntimeChangeReviewContext) *runtimeCandidateChangeReviewWire {
	if c == nil {
		return nil
	}
	return &runtimeCandidateChangeReviewWire{
		RuntimeChangeReviewContext: c.Clone(),
	}
}

func finalizeCandidateAuthorityChangeReview(wire *runtimeCandidateChangeReviewWire, sharedSources []runtimeChangeReviewBodySource) {
	if wire == nil || wire.RuntimeChangeReviewContext == nil {
		return
	}
	wire.FileRefs = compactChangeReviewFiles(wire.RuntimeChangeReviewContext, sharedSources)
	wire.BaselineRefs, wire.ValueRefs = compactChangeReviewBaselinesAndValues(wire.RuntimeChangeReviewContext, sharedSources)
}

func expandCandidateAuthorityChangeReview(wire *runtimeCandidateChangeReviewWire, sharedSources []runtimeChangeReviewBodySource) (*runtimecontract.RuntimeChangeReviewContext, error) {
	if wire == nil {
		return nil, nil
	}
	if wire.RuntimeChangeReviewContext == nil {
		return nil, fmt.Errorf("candidate C3 changeReview is empty")
	}
	cr := wire.RuntimeChangeReviewContext.Clone()
	if err := expandChangeReviewFiles(cr, wire.FileRefs, sharedSources); err != nil {
		return nil, err
	}
	if err := expandChangeReviewBaselinesAndValues(cr, wire.BaselineRefs, wire.ValueRefs, sharedSources); err != nil {
		return nil, err
	}
	return cr, nil
}

type runtimeCandidateSharedContextProjection struct {
	WorkspaceID             common.WorkspaceID                   `json:"workspaceId"`
	RunID                   common.RunID                         `json:"runId"`
	DefinitionRevision      string                               `json:"definitionRevision"`
	SharedFiles             []runtimeSemanticSharedFile          `json:"sharedFiles,omitempty"`
	SharedFileReferenceRule string                               `json:"sharedFileReferenceRule,omitempty"`
	Activation              runtimeCandidateActivationProjection `json:"activation"`
	ChangeReview            *runtimeCandidateChangeReviewWire    `json:"changeReview,omitempty"`
}

type runtimeCandidateVolatileContextProjection struct {
	RequiredState                runtimecontract.ConvergenceState                        `json:"requiredState"`
	CurrentStage                 string                                                  `json:"currentStage"`
	ImplementationIntent         *runtimecontract.RuntimeImplementationWorkIntentBinding `json:"implementationIntent,omitempty"`
	ValidationGenerationContexts []runtimeValidationGenerationContextProjection          `json:"validationGenerationContexts,omitempty"`
	EvidenceRevision             string                                                  `json:"evidenceRevision"`
	Focus                        runtimecontract.CoverageFocus                           `json:"focus"`
	RequiredEffectScopes         []runtimecontract.RuntimeEffectScope                    `json:"requiredEffectScopes,omitempty"`
	RequiredEvidenceKinds        []string                                                `json:"requiredEvidenceKinds,omitempty"`
	RepairDirective              *runtimeCandidateRepairAuthorityProjection              `json:"repairDirective,omitempty"`
	AllowedEvidenceRefs          []string                                                `json:"allowedAcceptedEvidenceRefs,omitempty"`
	ValidationProofPreparations  []runtimeSemanticNativeCheckAttestationProjection       `json:"validationProofPreparations,omitempty"`
	Resources                    runtimeCandidateAuthorityResourceProjection             `json:"resources"`
	TargetSelectionInstruction   string                                                  `json:"targetSelectionInstruction,omitempty"`
}

func splitRuntimeCandidateAuthorityContext(p runtimeCandidateAuthorityProjection) (runtimeCandidateSharedContextProjection, runtimeCandidateVolatileContextProjection) {
	currentStage := p.Activation.CurrentStage
	activation := p.Activation
	activation.CurrentStage = ""
	shared := runtimeCandidateSharedContextProjection{
		WorkspaceID:        p.WorkspaceID,
		RunID:              p.RunID,
		DefinitionRevision: p.DefinitionRevision,
		Activation:         activation,
		ChangeReview:       p.ChangeReview,
	}
	volatile := runtimeCandidateVolatileContextProjection{
		RequiredState:                p.RequiredState,
		CurrentStage:                 currentStage,
		ImplementationIntent:         p.ImplementationIntent,
		ValidationGenerationContexts: p.ValidationGenerationContexts,
		EvidenceRevision:             p.EvidenceRevision,
		Focus:                        p.Focus,
		RequiredEffectScopes:         p.RequiredEffectScopes,
		RequiredEvidenceKinds:        p.RequiredEvidenceKinds,
		RepairDirective:              p.RepairDirective,
		AllowedEvidenceRefs:          p.AllowedEvidenceRefs,
		ValidationProofPreparations:  p.ValidationProofPreparations,
		Resources:                    p.Resources,
		TargetSelectionInstruction:   p.TargetSelectionInstruction,
	}
	return shared, volatile
}

func mergeRuntimeCandidateAuthorityContext(shared runtimeCandidateSharedContextProjection, volatile runtimeCandidateVolatileContextProjection) runtimeCandidateAuthorityProjection {
	activation := shared.Activation
	activation.CurrentStage = volatile.CurrentStage
	return runtimeCandidateAuthorityProjection{
		ImplementationIntent:         volatile.ImplementationIntent,
		ValidationGenerationContexts: volatile.ValidationGenerationContexts,
		ChangeReview:                 shared.ChangeReview,
		WorkspaceID:                  shared.WorkspaceID,
		RunID:                        shared.RunID,
		DefinitionRevision:           shared.DefinitionRevision,
		EvidenceRevision:             volatile.EvidenceRevision,
		Focus:                        volatile.Focus,
		RequiredState:                volatile.RequiredState,
		RequiredEffectScopes:         volatile.RequiredEffectScopes,
		RequiredEvidenceKinds:        volatile.RequiredEvidenceKinds,
		RepairDirective:              volatile.RepairDirective,
		AllowedEvidenceRefs:          volatile.AllowedEvidenceRefs,
		ValidationProofPreparations:  volatile.ValidationProofPreparations,
		Resources:                    volatile.Resources,
		TargetSelectionInstruction:   volatile.TargetSelectionInstruction,
		Activation:                   activation,
	}
}

// runtimeCandidateAuthorityProjection is C3: the current sealed authority
// needed to choose one legal candidate. Historical evidence and retry
// correction intentionally live in C4 so they cannot pollute the stable
// prefix or obscure the current focus.
type runtimeCandidateAuthorityProjection struct {
	ImplementationIntent         *runtimecontract.RuntimeImplementationWorkIntentBinding `json:"implementationIntent,omitempty"`
	ValidationGenerationContexts []runtimeValidationGenerationContextProjection          `json:"validationGenerationContexts,omitempty"`
	ChangeReview                 *runtimeCandidateChangeReviewWire                       `json:"changeReview,omitempty"`
	WorkspaceID                  common.WorkspaceID                                      `json:"workspaceId"`
	RunID                        common.RunID                                            `json:"runId"`
	DefinitionRevision           string                                                  `json:"definitionRevision"`
	EvidenceRevision             string                                                  `json:"evidenceRevision"`
	Focus                        runtimecontract.CoverageFocus                           `json:"focus"`
	RequiredState                runtimecontract.ConvergenceState                        `json:"requiredState"`
	RequiredEffectScopes         []runtimecontract.RuntimeEffectScope                    `json:"requiredEffectScopes,omitempty"`
	RequiredEvidenceKinds        []string                                                `json:"requiredEvidenceKinds,omitempty"`
	RepairDirective              *runtimeCandidateRepairAuthorityProjection              `json:"repairDirective,omitempty"`
	AllowedEvidenceRefs          []string                                                `json:"allowedAcceptedEvidenceRefs,omitempty"`
	ValidationProofPreparations  []runtimeSemanticNativeCheckAttestationProjection       `json:"validationProofPreparations,omitempty"`
	Resources                    runtimeCandidateAuthorityResourceProjection             `json:"resources"`
	TargetSelectionInstruction   string                                                  `json:"targetSelectionInstruction,omitempty"`
	Activation                   runtimeCandidateActivationProjection                    `json:"activation"`
}

// runtimeCandidateExecutionTailProjection is C4: bounded current failure,
// evidence and retry context. It never changes C0-C2 and never carries raw
// provider payloads.
type runtimeCandidateExecutionTailProjection struct {
	ChangeReviewRef            string                                                 `json:"changeReviewRef,omitempty"`
	ChangeReviewResponsibility string                                                 `json:"changeReviewResponsibility,omitempty"`
	ChangeReview               *runtimecontract.RuntimeChangeReviewContext            `json:"changeReview,omitempty"`
	WorkFileRefs               []runtimeCandidateWorkFileRef                          `json:"workFileRefs,omitempty"`
	ReferenceRule              string                                                 `json:"referenceRule,omitempty"`
	ValidationReferenceRule    string                                                 `json:"validationReferenceRule,omitempty"`
	ImplementationWorkContent  *runtimecontract.RuntimeCandidateWorkContent           `json:"implementationWorkContent,omitempty"`
	Attempt                    int                                                    `json:"candidateAttempt"`
	Retry                      *runtimeCandidateRetryProjection                       `json:"retry,omitempty"`
	Failure                    *runtimeCandidateProviderSafeFailureProjection         `json:"failure,omitempty"`
	CurrentValidationFailure   *runtimeCandidateValidationFailureProjection           `json:"currentValidationFailure,omitempty"`
	AcceptedEvidence           []runtimeCandidateProviderSafeEvidenceProjection       `json:"latestAcceptedEvidence,omitempty"`
	RejectedEvidence           []runtimeCandidateProviderSafeEvidenceProjection       `json:"latestRejectedEvidence,omitempty"`
	Assessments                []runtimeCandidateProviderSafeAssessmentProjection     `json:"recentAssessments,omitempty"`
	RejectedOperationShapes    []runtimeCandidateProviderSafeOperationShapeProjection `json:"rejectedOperationShapes,omitempty"`
	NoProgressOperationShapes  []runtimeCandidateProviderSafeOperationShapeProjection `json:"noProgressOperationShapes,omitempty"`
}

// Do not marshal the persisted directive: CurrentFailure and rejected operation
// bodies contain owner-private diagnostics and raw candidate parameters. The
// manifest remains the sole operation contract; failure facts belong in C4.
type runtimeCandidateRepairAuthorityProjection struct {
	ID                    string                                       `json:"id"`
	FocusID               string                                       `json:"focusId"`
	ClosureID             string                                       `json:"closureId,omitempty"`
	Purpose               runtimecontract.RuntimeDispatchRepairPurpose `json:"purpose,omitempty"`
	RequiredState         runtimecontract.ConvergenceState             `json:"requiredState"`
	RequiredEffectScopes  []runtimecontract.RuntimeEffectScope         `json:"requiredEffectScopes,omitempty"`
	RequiredEvidenceKinds []string                                     `json:"requiredEvidenceKinds,omitempty"`
	AllowedOperationKinds []string                                     `json:"allowedOperationKinds,omitempty"`
	CoverageWorkItemIDs   []common.CoverageWorkItemID                  `json:"coverageWorkItemIds,omitempty"`
	TargetRefs            []string                                     `json:"targetRefs,omitempty"`
}

type runtimeCandidateValidationFailureProjection struct {
	EvidenceID  common.EvidenceRecordID                             `json:"evidenceId"`
	Fingerprint string                                              `json:"fingerprint,omitempty"`
	Occurrences int                                                 `json:"occurrences"`
	Validation  *runtimecontract.RuntimeValidationExecutionFeedback `json:"validation,omitempty"`
}

// The following C4 values are deliberately narrower than the persisted
// Runtime facts. C4 is a provider-facing diagnostic tail, not an aggregate
// mirror: raw messages/summaries, governance/recovery continuation and any
// Runtime action or retry policy stay with their owning state machine.
type runtimeCandidateProviderSafeFailureProjection struct {
	Class                runtimecontract.FailureClass                    `json:"class,omitempty"`
	Code                 string                                          `json:"code,omitempty"`
	Signature            string                                          `json:"signature,omitempty"`
	TargetRefs           []string                                        `json:"targetRefs,omitempty"`
	ValidationDiagnostic *runtimeCandidateValidationDiagnosticProjection `json:"validationDiagnostic,omitempty"`
}

type runtimeCandidateValidationDiagnosticProjection struct {
	Unavailability     runtimecontract.RuntimeValidationDiagnosticUnavailability `json:"unavailability,omitempty"`
	InputLocations     []runtimecontract.RuntimeValidationInputLocation          `json:"inputLocations,omitempty"`
	FailureLocations   []runtimecontract.RuntimeValidationFailureLocation        `json:"failureLocations,omitempty"`
	InputAddition      runtimecontract.RuntimeValidationInputAddition            `json:"inputAddition,omitzero"`
	Class              string                                                    `json:"class,omitempty"`
	OwnerCode          string                                                    `json:"ownerCode,omitempty"`
	EvidenceTargetType string                                                    `json:"evidenceTargetType,omitempty"`
	Operation          string                                                    `json:"operation,omitempty"`
	CommandKind        string                                                    `json:"commandKind,omitempty"`
	ExitCode           int                                                       `json:"exitCode,omitempty"`
	TimedOut           bool                                                      `json:"timedOut,omitempty"`
	UnavailableCommand string                                                    `json:"unavailableCommand,omitempty"`
	TargetRefs         []string                                                  `json:"targetRefs,omitempty"`
}

type runtimeCandidateProviderSafeEvidenceProjection struct {
	ID                  common.EvidenceRecordID                                  `json:"id,omitempty"`
	Kind                string                                                   `json:"kind,omitempty"`
	SubjectRef          string                                                   `json:"subjectRef,omitempty"`
	AuthoritySnapshotID string                                                   `json:"authoritySnapshotId,omitempty"`
	DispatchID          string                                                   `json:"dispatchId,omitempty"`
	OperationID         string                                                   `json:"operationId,omitempty"`
	Revision            string                                                   `json:"revision,omitempty"`
	FailureClass        runtimecontract.FailureClass                             `json:"failureClass,omitempty"`
	FailureCode         string                                                   `json:"failureCode,omitempty"`
	FailureSignature    string                                                   `json:"failureSignature,omitempty"`
	ContentHash         string                                                   `json:"contentHash,omitempty"`
	ExitCode            *int64                                                   `json:"exitCode,omitempty"`
	EvidenceRefs        []string                                                 `json:"evidenceRefs,omitempty"`
	TargetRefs          []string                                                 `json:"targetRefs,omitempty"`
	CoverageWorkItemIDs []common.CoverageWorkItemID                              `json:"coverageWorkItemIds,omitempty"`
	Quality             common.EvidenceQuality                                   `json:"quality,omitempty"`
	ZeroWork            bool                                                     `json:"zeroWork,omitempty"`
	Validation          *runtimecontract.RuntimeValidationExecutionFeedback      `json:"validation,omitempty"`
	ValidationRef       string                                                   `json:"validationRef,omitempty"`
	ValidationSummary   *runtimecontract.RuntimeSemanticValidationReceiptSummary `json:"validationSummary,omitempty"`
}

type runtimeCandidateProviderSafeAssessmentProjection struct {
	ID                  string                                `json:"id,omitempty"`
	FocusID             string                                `json:"focusId,omitempty"`
	SliceID             string                                `json:"sliceId,omitempty"`
	RequirementID       string                                `json:"requirementId,omitempty"`
	CoverageWorkItemIDs []common.CoverageWorkItemID           `json:"coverageWorkItemIds,omitempty"`
	Disposition         runtimecontract.AssessmentDisposition `json:"disposition,omitempty"`
	EvidenceRefs        []string                              `json:"evidenceRefs,omitempty"`
	ArtifactRefs        []string                              `json:"artifactRefs,omitempty"`
}

type runtimeCandidateProviderSafeOperationShapeProjection struct {
	Hash             string                       `json:"hash,omitempty"`
	Kind             string                       `json:"kind,omitempty"`
	TargetRefs       []string                     `json:"targetRefs,omitempty"`
	FailureClass     runtimecontract.FailureClass `json:"failureClass,omitempty"`
	FailureCode      string                       `json:"failureCode,omitempty"`
	FailureSignature string                       `json:"failureSignature,omitempty"`
}

// runtimeCandidateLargeRefsProjection is C5. Large/history material remains
// reference-only: the LLM gets identities and counts, never raw snapshot or
// evidence content through this section.
type runtimeCandidateLargeRefsProjection struct {
	RemainingFocuses []runtimeCandidateFocusReference `json:"remainingFocuses,omitempty"`
}

type runtimeCandidateFocusReference struct {
	ID      string `json:"id"`
	SliceID string `json:"sliceId,omitempty"`
}

func runtimeCandidateActivationForStage(activation runtimecontract.RuntimeActivationContext, stage string, state runtimecontract.ConvergenceState) runtimeCandidateActivationProjection {
	soul := runtimeCandidateSoul(activation, stage)
	skills := runtimeCandidateSkillsForSoul(activation.Skills, soul)
	capabilities := runtimeCandidateMCPCapabilitiesForSoul(
		runtimecontract.RuntimeMCPCapabilitiesForState(activation.MCPCapabilities, activation.OperationPolicies, state),
		soul,
	)
	return runtimeCandidateActivationProjection{
		DialogLanguage: activation.DialogLanguage, CurrentStage: stage, Soul: soul,
		Skills: skills, SkillContextBudget: runtimeCandidateSkillBudget(skills, activation.SkillContextBudget),
		MCPServerIDs: runtimeCandidateMCPServerIDsForSoul(activation.MCPServerIDs, soul), MCPCapabilities: capabilities,
		Memories: activation.Memories, EvidencePolicyIDs: runtimeCandidateEvidencePolicyIDs(activation.EvidencePolicies),
		Continuation: runtimeCandidateContinuationProjection(activation.Continuation),
	}
}

// runtimeCandidateEvidencePolicyIDs intentionally projects only stable
// policy identities. Commands, arguments, timeouts and zero-work markers are
// Shell-owned execution facts and must not offer a second free-form command
// surface to the provider.
func runtimeCandidateEvidencePolicyIDs(policies []runtimecontract.RuntimeEvidencePolicy) []string {
	normalized := runtimecontract.NormalizeRuntimeEvidencePolicies(policies)
	ret := make([]string, 0, len(normalized))
	for _, policy := range normalized {
		if policy.ID != "" {
			ret = append(ret, policy.ID)
		}
	}
	return ret
}

func runtimeCandidateAuthorityContextProjection(context runtimecontract.RuntimeCandidateContext, manifest runtimecontract.RuntimeCandidateContractManifest) runtimeCandidateAuthorityProjection {
	context = context.Normalized()
	manifest = manifest.Normalized()
	activation := runtimeCandidateAuthorityActivationForManifest(context.Activation, context.Resources, manifest)
	resources := runtimeCandidateAuthorityResources(context.Resources, manifest)
	facts := runtimecontract.RuntimeFacts{
		WorkspaceID: context.WorkspaceID, RunID: context.RunID, DefinitionRevision: context.DefinitionRevision,
		EvidenceRevision: context.EvidenceRevision, Focus: context.Focus, RemainingFocuses: context.RemainingFocuses,
		Evidence: context.Evidence, Assessments: context.Assessments, Failure: context.Failure,
		Capabilities: context.Capabilities, Resources: context.Resources, Activation: context.Activation,
		RepairDirective: context.RepairDirective,
	}.Normalized()
	// Continuation is retry/history information and belongs exclusively to C4.
	activation.Continuation = nil
	var intent *runtimecontract.RuntimeImplementationWorkIntentBinding
	if manifest.ImplementationWorkingBinding != nil {
		intent = manifest.ImplementationWorkingBinding.IntentBinding.Clone()
	}
	var changeReview *runtimeCandidateChangeReviewWire
	if context.ChangeReview != nil && runtimecontract.RuntimeCandidateChangeReviewApplicable(context.RequiredState) {
		changeReview = compactCandidateAuthorityChangeReview(context.ChangeReview)
	}
	return runtimeCandidateAuthorityProjection{
		ImplementationIntent:         intent,
		ValidationGenerationContexts: runtimeCandidateApplicableGenerationContexts(context, manifest),
		ChangeReview:                 changeReview,
		WorkspaceID:                  context.WorkspaceID,
		RunID:                        context.RunID,
		DefinitionRevision:           context.DefinitionRevision,
		EvidenceRevision:             context.EvidenceRevision,
		Focus:                        context.Focus,
		RequiredState:                context.RequiredState,
		RequiredEffectScopes:         append([]runtimecontract.RuntimeEffectScope(nil), context.RequiredEffectScopes...),
		RequiredEvidenceKinds:        append([]string(nil), context.RequiredEvidenceKinds...),
		RepairDirective:              runtimeCandidateRepairAuthority(context.RepairDirective),
		AllowedEvidenceRefs:          runtimecontract.AcceptedEvidenceRefsForFocus(facts),
		ValidationProofPreparations:  runtimeCandidateApplicablePreparations(context),
		Resources:                    resources,
		TargetSelectionInstruction:   runtimeTargetSelectionInstruction(resources.TargetSelection, manifest.State),
		Activation:                   activation,
	}
}

func runtimeCandidateValidationProofPreparations(focus runtimecontract.CoverageFocus, catalogs []runtimecontract.RuntimeOperationAdmissibility) []runtimeSemanticNativeCheckAttestationProjection {
	focus = focus.Normalized()
	if len(focus.CoverageWorkItemIDs) == 0 || len(focus.ProspectiveTargetRefs) == 0 {
		return nil
	}
	coverage := make(map[common.CoverageWorkItemID]struct{}, len(focus.CoverageWorkItemIDs))
	for _, id := range focus.CoverageWorkItemIDs {
		coverage[id] = struct{}{}
	}
	ret := make([]runtimeSemanticNativeCheckAttestationProjection, 0)
	for _, catalog := range runtimecontract.NormalizeRuntimeOperationAdmissibilities(catalogs) {
		for _, surface := range catalog.ValidationSurfaces {
			for _, preparation := range surface.ProofRequirementPreparations {
				preparation = preparation.Clone()
				if _, found := coverage[preparation.CoverageWorkItemID]; !found ||
					!runtimecontract.RuntimeProspectiveTargetsSatisfyConstraint(focus.ProspectiveTargetRefs, preparation.ProspectiveTargetSatisfactionConstraint) {
					continue
				}
				contentRequirements := ""
				if preparation.ContentContractRef != "" {
					contentRequirements, _ = surface.PreparationContentRequirementsFor(preparation.ContentContractRef)
				}
				lineageAssertions, proofResponsibilities := runtimePreparationProofProjection(preparation.LineageAssertions, surface.ExecutionEnvironment)
				for _, attestation := range preparation.CheckAttestations {
					ret = append(ret, runtimeSemanticNativeCheckAttestationProjection{
						SourceObligation: runtimePreparationSourceObligation(preparation, attestation.RequiredCheckRef),
						OwnerModuleID:    catalog.OwnerModuleID, CoverageWorkItemID: preparation.CoverageWorkItemID, RequirementHash: preparation.RequirementHash,
						ValidationRecipeID: preparation.ValidationRecipeID, RequiredCheckRef: attestation.RequiredCheckRef,
						ObservationProtocolRef: attestation.ObservationProtocolRef, NativeCheckRef: attestation.NativeCheckRef, SupplementalNativeCheckRef: attestation.SupplementalNativeCheckRef,
						TargetRef: preparation.TargetRef, ContentContractRef: preparation.ContentContractRef, ContentRequirements: contentRequirements,
						ExecutionEnvironment: surface.ExecutionEnvironment.Clone(),
						LineageAssertions:    lineageAssertions, ProofResponsibilities: proofResponsibilities,
					})
				}
			}
		}
	}
	sort.SliceStable(ret, func(i, j int) bool {
		if ret[i].ValidationRecipeID != ret[j].ValidationRecipeID {
			return ret[i].ValidationRecipeID < ret[j].ValidationRecipeID
		}
		return ret[i].RequiredCheckRef < ret[j].RequiredCheckRef
	})
	if len(ret) == 0 {
		return nil
	}
	return ret
}

func runtimeCandidateAuthorityResources(resources runtimecontract.RuntimeResourceFacts, manifest runtimecontract.RuntimeCandidateContractManifest) runtimeCandidateAuthorityResourceProjection {
	targetRefs := runtimeCandidateAuthorityTargetRefSet(resources, manifest)
	snapshotRefs := runtimeCandidateManifestPrerequisiteSnapshotRefSet(manifest)
	ret := runtimeCandidateAuthorityResourceProjection{
		Manifest:                 runtimeCandidateAuthorityWorkspaceManifest(resources.Manifest, targetRefs),
		TargetSnapshots:          runtimeCandidateAuthorityTargetSnapshots(resources.TargetSnapshots, targetRefs),
		PendingCapabilityTargets: runtimeCandidateAuthorityPendingCapabilityTargets(resources, manifest, snapshotRefs),
	}
	if resources.TargetSelection != nil {
		selection := resources.TargetSelection.Normalized()
		if runtimeCandidateTargetSelectionMatchesManifest(selection, manifest, snapshotRefs) {
			ret.TargetSelection = &selection
		}
	}
	if resources.FailureTarget != nil {
		refs := runtimeCandidateManifestScopedTargetRefs(resources.FailureTarget.TargetRefs, targetRefs)
		if len(refs) != 0 {
			ret.FailureTarget = &runtimeCandidateAuthorityFailureTargetProjection{
				Signature:  resources.FailureTarget.Signature,
				TargetRefs: refs,
			}
		}
	}
	return ret
}

func runtimeCandidateTargetSelectionMatchesManifest(
	selection runtimecontract.RuntimeTargetSelection,
	manifest runtimecontract.RuntimeCandidateContractManifest,
	snapshotRefs map[string]struct{},
) bool {
	if _, ok := snapshotRefs[selection.SnapshotID]; ok {
		return true
	}
	for _, operation := range manifest.Operations {
		for _, selectorRef := range operation.Target.OwnerSelectorRefs {
			if selectorRef == selection.SelectorRef {
				return true
			}
		}
	}
	return false
}

func runtimeCandidateAuthorityTargetRefSet(resources runtimecontract.RuntimeResourceFacts, manifest runtimecontract.RuntimeCandidateContractManifest) map[string]struct{} {
	manifest = manifest.Normalized()
	ret := make(map[string]struct{}, len(manifest.TargetRefs))
	for _, targetRef := range manifest.TargetRefs {
		ret[targetRef] = struct{}{}
	}
	for _, operation := range manifest.Operations {
		for _, targetRef := range operation.Target.AllowedTargetRefs() {
			ret[targetRef] = struct{}{}
		}
	}
	for _, requirement := range manifest.RequiredOperationSequence {
		if requirement.TargetRef != "" {
			ret[requirement.TargetRef] = struct{}{}
		}
	}
	fileWorkspaceFallback := false
	fileSelectionMatched := false
	for _, operation := range manifest.Operations {
		target := operation.Target.Normalized()
		if target.Policy != runtimecontract.RuntimeOperationTargetPolicyExistingOwnerScope || len(target.OwnerScopeTargetRefs) != 0 || len(target.OwnerSelectorRefs) == 0 {
			continue
		}
		if operation.OwnerModuleID == runtimecontract.RuntimeModuleFile {
			fileWorkspaceFallback = true
		}
		if resources.TargetSelection == nil {
			continue
		}
		selection := resources.TargetSelection.Normalized()
		for _, selectorRef := range target.OwnerSelectorRefs {
			if selectorRef != selection.SelectorRef {
				continue
			}
			// A cross-owner operation may consume a File-owned target selector,
			// but an unrelated MCP/Shell selector must never inherit File
			// inventory merely because both use existing_owner_scope.
			if operation.OwnerModuleID != runtimecontract.RuntimeModuleFile && selection.OwnerModuleID != runtimecontract.RuntimeModuleFile {
				continue
			}
			if operation.OwnerModuleID == runtimecontract.RuntimeModuleFile {
				fileSelectionMatched = true
			}
			for _, targetRef := range append(append([]string(nil), selection.TargetRefs...), selection.CandidateTargetRefs...) {
				ret[targetRef] = struct{}{}
			}
		}
	}
	// A selector-only existing-owner scope deliberately delegates final
	// membership to owner feasibility. It still needs a bounded factual
	// workspace inventory from which the provider can name a concrete target.
	// Prefer a matching TargetSelection; when none exists, the File-owned
	// WorkspaceManifest is the bounded candidate inventory, not an authorization
	// expansion.
	if fileWorkspaceFallback && !fileSelectionMatched && resources.Manifest != nil {
		for _, targetRef := range resources.Manifest.TargetRefs {
			ret[targetRef] = struct{}{}
		}
	}
	snapshotRefs := runtimeCandidateManifestPrerequisiteSnapshotRefSet(manifest)
	for _, snapshot := range runtimeCandidateApplicableCapabilityStates(resources, manifest, snapshotRefs) {
		for _, targetRef := range snapshot.PendingTargetRefs {
			ret[targetRef] = struct{}{}
		}
	}
	return ret
}

func runtimeCandidateApplicableCapabilityStates(
	resources runtimecontract.RuntimeResourceFacts,
	manifest runtimecontract.RuntimeCandidateContractManifest,
	snapshotRefs map[string]struct{},
) []runtimecontract.RuntimeCapabilityStateSnapshot {
	if len(resources.CapabilityStates) == 0 {
		return nil
	}
	admittedOwners := make(map[string]struct{}, len(manifest.Operations))
	for _, op := range manifest.Operations {
		if op.OwnerModuleID != "" {
			admittedOwners[op.OwnerModuleID] = struct{}{}
		}
	}
	sequenceKinds := make(map[string]struct{}, len(manifest.RequiredOperationSequence))
	for _, req := range manifest.RequiredOperationSequence {
		if kind := runtimecontract.CanonicalRuntimeBlockKind(req.Kind); kind != "" {
			sequenceKinds[kind] = struct{}{}
		}
	}
	ret := make([]runtimecontract.RuntimeCapabilityStateSnapshot, 0)
	for _, snapshot := range runtimecontract.NormalizeRuntimeCapabilityStateSnapshots(resources.CapabilityStates) {
		if len(snapshot.PendingTargetRefs) == 0 {
			continue
		}
		_, matchedSnapshot := snapshotRefs[snapshot.SnapshotID]
		_, matchedOwner := admittedOwners[snapshot.OwnerModuleID]
		matchedSequence := false
		if matchedOwner && len(sequenceKinds) > 0 {
			for _, req := range snapshot.RequiredOperationSequence {
				if _, ok := sequenceKinds[runtimecontract.CanonicalRuntimeBlockKind(req.Kind)]; ok {
					matchedSequence = true
					break
				}
			}
		}
		if !matchedSnapshot && !matchedSequence {
			continue
		}
		ret = append(ret, snapshot)
	}
	if len(ret) == 0 {
		return nil
	}
	return ret
}

func runtimeCandidateAuthorityPendingCapabilityTargets(
	resources runtimecontract.RuntimeResourceFacts,
	manifest runtimecontract.RuntimeCandidateContractManifest,
	snapshotRefs map[string]struct{},
) []runtimeCandidateCapabilityPendingTargetsProjection {
	snapshots := runtimeCandidateApplicableCapabilityStates(resources, manifest, snapshotRefs)
	if len(snapshots) == 0 {
		return nil
	}
	ret := make([]runtimeCandidateCapabilityPendingTargetsProjection, 0, len(snapshots))
	for _, snapshot := range snapshots {
		ret = append(ret, runtimeCandidateCapabilityPendingTargetsProjection{
			OwnerModuleID:       snapshot.OwnerModuleID,
			CapabilityStateKind: snapshot.CapabilityStateKind,
			SubjectRef:          snapshot.SubjectRef,
			PendingTargetRefs:   append([]string(nil), snapshot.PendingTargetRefs...),
		})
	}
	return ret
}

func runtimeCandidateManifestPrerequisiteSnapshotRefSet(manifest runtimecontract.RuntimeCandidateContractManifest) map[string]struct{} {
	manifest = manifest.Normalized()
	ret := make(map[string]struct{})
	for _, operation := range manifest.Operations {
		for _, snapshotRef := range operation.PrerequisiteSnapshotRefs {
			ret[snapshotRef] = struct{}{}
		}
	}
	return ret
}

func runtimeCandidateAuthorityWorkspaceManifest(manifest *runtimecontract.WorkspaceManifest, targetRefs map[string]struct{}) *runtimecontract.WorkspaceManifest {
	if manifest == nil || len(targetRefs) == 0 {
		return nil
	}
	refs := runtimeCandidateManifestScopedTargetRefs(manifest.TargetRefs, targetRefs)
	if len(refs) == 0 {
		return nil
	}
	return &runtimecontract.WorkspaceManifest{Revision: manifest.Revision, TargetRefs: refs}
}

func runtimeCandidateAuthorityTargetSnapshots(values []runtimecontract.TargetSnapshot, targetRefs map[string]struct{}) []runtimecontract.TargetSnapshot {
	if len(values) == 0 || len(targetRefs) == 0 {
		return nil
	}
	ret := make([]runtimecontract.TargetSnapshot, 0, len(values))
	for _, value := range values {
		if _, ok := targetRefs[value.TargetRef]; ok {
			ret = append(ret, value)
		}
	}
	if len(ret) == 0 {
		return nil
	}
	return ret
}

func runtimeCandidateManifestScopedTargetRefs(values []string, targetRefs map[string]struct{}) []string {
	if len(values) == 0 || len(targetRefs) == 0 {
		return nil
	}
	ret := make([]string, 0, len(values))
	seen := make(map[string]struct{}, len(values))
	for _, value := range values {
		if _, ok := targetRefs[value]; !ok {
			continue
		}
		if _, duplicate := seen[value]; duplicate {
			continue
		}
		seen[value] = struct{}{}
		ret = append(ret, value)
	}
	if len(ret) == 0 {
		return nil
	}
	return ret
}

func runtimeCandidateAuthorityActivationForManifest(
	activation runtimecontract.RuntimeActivationContext,
	resources runtimecontract.RuntimeResourceFacts,
	manifest runtimecontract.RuntimeCandidateContractManifest,
) runtimeCandidateActivationProjection {
	manifest = manifest.Normalized()
	projected := runtimeCandidateActivationForStage(activation, runtimeCandidateStage(manifest.State), manifest.State)
	operationKinds := make(map[string]struct{}, len(manifest.Operations))
	mcpSnapshotRefs := make(map[string]struct{})
	for _, operation := range manifest.Operations {
		operationKinds[operation.Kind] = struct{}{}
		if operation.OwnerModuleID == runtimecontract.RuntimeModuleMCP {
			for _, snapshotRef := range operation.AdmissibilitySnapshotRefs {
				mcpSnapshotRefs[snapshotRef] = struct{}{}
			}
		}
	}
	manifestMCPCapabilityIDs := make(map[common.MCPCapabilityID]struct{})
	for _, catalog := range runtimecontract.NormalizeRuntimeOperationAdmissibilities(resources.OperationAdmissibilities) {
		if _, ok := mcpSnapshotRefs[catalog.SnapshotID]; !ok || catalog.OwnerModuleID != runtimecontract.RuntimeModuleMCP {
			continue
		}
		for _, capability := range catalog.MCPCapabilities {
			if _, ok := operationKinds[capability.OperationKind]; ok {
				manifestMCPCapabilityIDs[capability.ID] = struct{}{}
			}
		}
	}

	capabilities := make([]runtimecontract.RuntimeMCPCapabilityContext, 0, len(projected.MCPCapabilities))
	serverIDs := make(map[common.MCPServerID]struct{})
	for _, capability := range projected.MCPCapabilities {
		if _, ok := operationKinds[capability.OperationKind]; !ok {
			continue
		}
		if _, ok := manifestMCPCapabilityIDs[capability.ID]; !ok {
			continue
		}
		capabilities = append(capabilities, capability)
		serverIDs[capability.ServerID] = struct{}{}
	}
	projected.MCPCapabilities = capabilities
	projected.MCPServerIDs = nil
	for _, serverID := range runtimeCandidateMCPServerIDsForSoul(activation.MCPServerIDs, projected.Soul) {
		if _, ok := serverIDs[serverID]; ok {
			projected.MCPServerIDs = append(projected.MCPServerIDs, serverID)
		}
	}

	projected.EvidencePolicyIDs = nil
	for _, policy := range runtimecontract.NormalizeRuntimeEvidencePolicies(activation.EvidencePolicies) {
		if _, ok := operationKinds[policy.AppliesTo]; ok && policy.ID != "" {
			projected.EvidencePolicyIDs = append(projected.EvidencePolicyIDs, policy.ID)
		}
	}
	return projected
}

func buildRuntimeCandidateExecutionTailProjection(
	context runtimecontract.RuntimeCandidateContext,
	attempt int,
	previousFailure *runtimecontract.RuntimeCandidateCorrectionObservation,
	manifest runtimecontract.RuntimeCandidateContractManifest,
	correction *llmmodels.RuntimeCandidateCorrectionInput,
) runtimeCandidateExecutionTailProjection {
	context = context.Normalized()
	failure := context.Failure
	if context.RepairDirective != nil && context.RepairDirective.CurrentFailure != nil {
		failure = context.RepairDirective.CurrentFailure
	}
	content, _ := runtimecontract.ProjectRuntimeCandidateWorkContent(context, manifest)
	var changeReviewRef string
	if context.ChangeReview != nil {
		changeReviewRef = candidateChangeReviewRef
	}
	currentFailure := runtimeCurrentValidationFailure(context)
	rejectedEvidence, validationReferenceRule := runtimeCandidateTailRejectedEvidence(context, currentFailure)
	return runtimeCandidateExecutionTailProjection{
		ImplementationWorkContent:  content,
		ChangeReviewRef:            changeReviewRef,
		ChangeReviewResponsibility: runtimeCandidateChangeReviewInstruction(context.ChangeReview),
		ChangeReview:               nil,
		ValidationReferenceRule:    validationReferenceRule,
		Attempt:                    attempt,
		Retry:                      runtimeCandidateRetryForManifest(attempt, previousFailure, manifest, correction),
		Failure:                    runtimeProviderSafeFailure(failure),
		CurrentValidationFailure:   currentFailure,
		AcceptedEvidence:           runtimeProviderSafeEvidence(runtimeCandidateRelevantEvidence(context, context.Evidence.Accepted)),
		RejectedEvidence:           rejectedEvidence,
		Assessments:                runtimeProviderSafeAssessments(runtimeCandidateRelevantAssessments(context)),
		RejectedOperationShapes:    runtimeProviderSafeOperationShapes(context.RejectedOperationShapes),
		NoProgressOperationShapes:  runtimeProviderSafeOperationShapes(context.NoProgressOperationShapes),
	}
}

func runtimeProviderSafeFailure(value *runtimecontract.FailureFact) *runtimeCandidateProviderSafeFailureProjection {
	if value == nil {
		return nil
	}
	failure := value.Normalized()
	ret := &runtimeCandidateProviderSafeFailureProjection{
		Class: failure.Class, Code: failure.Code, Signature: failure.Signature,
		TargetRefs: append([]string(nil), failure.TargetRefs...),
	}
	if failure.ValidationDiagnostic != nil {
		d := failure.ValidationDiagnostic.Normalized()
		ret.ValidationDiagnostic = &runtimeCandidateValidationDiagnosticProjection{Unavailability: d.Unavailability, Class: d.Class, OwnerCode: d.OwnerCode, InputAddition: d.InputAddition,
			InputLocations:     append([]runtimecontract.RuntimeValidationInputLocation(nil), d.InputLocations...),
			FailureLocations:   append([]runtimecontract.RuntimeValidationFailureLocation(nil), d.FailureLocations...),
			EvidenceTargetType: d.RecommendedEvidenceTargetType, Operation: d.Operation, CommandKind: d.CommandKind,
			ExitCode: d.ExitCode, TimedOut: d.TimedOut, UnavailableCommand: d.UnavailableCommand, TargetRefs: append([]string(nil), d.TargetRefs...)}
	}
	return ret
}

func runtimeCandidateTailRejectedEvidence(context runtimecontract.RuntimeCandidateContext, currentFailure *runtimeCandidateValidationFailureProjection) ([]runtimeCandidateProviderSafeEvidenceProjection, string) {
	relevant := runtimeCandidateRelevantEvidence(context, context.Evidence.Rejected)
	items := runtimeProviderSafeEvidence(relevant)
	usedRef := false
	for i := range items {
		if items[i].Validation == nil {
			continue
		}
		if currentFailure != nil && currentFailure.EvidenceID == items[i].ID && currentFailure.Validation != nil {
			items[i].Validation = nil
			items[i].ValidationRef = runtimeCandidateTailValidationRef
			usedRef = true
			continue
		}
		items[i].Validation = nil
		items[i].ValidationSummary = runtimecontract.ProjectRuntimeSemanticValidationReceiptSummary(relevant[i].Validation)
	}
	if usedRef {
		return items, runtimeCandidateTailValidationReferenceRule
	}
	return items, ""
}

func runtimeCandidateExpectedExpandedRejectedEvidence(context runtimecontract.RuntimeCandidateContext, currentFailure *runtimeCandidateValidationFailureProjection) []runtimeCandidateProviderSafeEvidenceProjection {
	relevant := runtimeCandidateRelevantEvidence(context, context.Evidence.Rejected)
	items := runtimeProviderSafeEvidence(relevant)
	for i := range items {
		if items[i].Validation == nil {
			continue
		}
		if currentFailure != nil && currentFailure.EvidenceID == items[i].ID && currentFailure.Validation != nil {
			continue
		}
		items[i].Validation = nil
		items[i].ValidationSummary = runtimecontract.ProjectRuntimeSemanticValidationReceiptSummary(relevant[i].Validation)
	}
	return items
}

func runtimeProviderSafeEvidence(values []runtimecontract.EvidenceFact) []runtimeCandidateProviderSafeEvidenceProjection {
	if len(values) == 0 {
		return nil
	}
	ret := make([]runtimeCandidateProviderSafeEvidenceProjection, 0, len(values))
	for _, value := range values {
		ret = append(ret, runtimeCandidateProviderSafeEvidenceProjection{
			ID: value.ID, Kind: value.Kind, SubjectRef: value.SubjectRef, AuthoritySnapshotID: value.AuthoritySnapshotID,
			DispatchID: value.DispatchID, OperationID: value.OperationID, Revision: value.Revision,
			FailureClass: value.FailureClass, FailureCode: value.FailureCode, FailureSignature: value.FailureSignature,
			ContentHash: value.ContentHash, ExitCode: value.ExitCode, EvidenceRefs: append([]string(nil), value.EvidenceRefs...),
			TargetRefs: append([]string(nil), value.TargetRefs...), CoverageWorkItemIDs: append([]common.CoverageWorkItemID(nil), value.CoverageWorkItemIDs...),
			Quality: value.Quality, ZeroWork: value.ZeroWork,
			Validation: runtimecontract.ProjectRuntimeValidationExecutionFeedback(value.Validation),
		})
	}
	return ret
}

func runtimeCandidateRepairAuthority(value *runtimecontract.RuntimeRepairDirective) *runtimeCandidateRepairAuthorityProjection {
	if value == nil {
		return nil
	}
	d := value.Normalized()
	ret := &runtimeCandidateRepairAuthorityProjection{ID: d.ID, FocusID: d.FocusID, Purpose: d.Purpose,
		RequiredState: d.RequiredState, RequiredEffectScopes: d.RequiredEffectScopes, RequiredEvidenceKinds: d.RequiredEvidenceKinds,
		AllowedOperationKinds: d.AllowedOperationKinds, CoverageWorkItemIDs: d.CoverageWorkItemIDs, TargetRefs: d.TargetRefs}
	if d.Closure != nil {
		ret.ClosureID = d.Closure.ID
	}
	return ret
}

func runtimeCurrentValidationFailure(context runtimecontract.RuntimeCandidateContext) *runtimeCandidateValidationFailureProjection {
	failure := context.Failure
	if context.RepairDirective != nil && context.RepairDirective.CurrentFailure != nil {
		failure = context.RepairDirective.CurrentFailure
	}
	if failure == nil || failure.Signature == "" {
		return nil
	}
	// Do not lose the current causal receipt merely because unrelated recent
	// evidence filled the history tail. Nor substitute another check's failure.
	for i := len(context.Evidence.Rejected) - 1; i >= 0; i-- {
		fact := context.Evidence.Rejected[i]
		if fact.Kind != runtimecontract.EvidenceKindValidation || fact.FailureSignature != failure.Signature {
			continue
		}
		return &runtimeCandidateValidationFailureProjection{EvidenceID: fact.ID,
			Fingerprint: runtimecontract.RuntimeValidationFailureFingerprint(fact, context.Focus.CoverageEvidenceBindings...),
			Occurrences: runtimecontract.RuntimeValidationFailureOccurrences(context.Evidence, fact, context.Focus.CoverageEvidenceBindings...),
			Validation:  runtimecontract.ProjectRuntimeValidationExecutionFeedback(fact.Validation)}
	}
	return nil
}

func runtimeProviderSafeAssessments(values []runtimecontract.RuntimeAssessmentFact) []runtimeCandidateProviderSafeAssessmentProjection {
	if len(values) == 0 {
		return nil
	}
	ret := make([]runtimeCandidateProviderSafeAssessmentProjection, 0, len(values))
	for _, value := range values {
		ret = append(ret, runtimeCandidateProviderSafeAssessmentProjection{
			ID: value.ID, FocusID: value.FocusID, SliceID: value.SliceID, RequirementID: value.RequirementID,
			CoverageWorkItemIDs: append([]common.CoverageWorkItemID(nil), value.CoverageWorkItemIDs...), Disposition: value.Disposition,
			EvidenceRefs: append([]string(nil), value.EvidenceRefs...), ArtifactRefs: append([]string(nil), value.ArtifactRefs...),
		})
	}
	return ret
}

func runtimeProviderSafeOperationShapes(values []runtimecontract.RuntimeRejectedOperationShape) []runtimeCandidateProviderSafeOperationShapeProjection {
	if len(values) == 0 {
		return nil
	}
	ret := make([]runtimeCandidateProviderSafeOperationShapeProjection, 0, len(values))
	for _, value := range runtimecontract.NormalizeRuntimeRejectedOperationShapes(values) {
		ret = append(ret, runtimeCandidateProviderSafeOperationShapeProjection{
			Hash: value.Hash, Kind: value.Operation.Kind, TargetRefs: append([]string(nil), value.Operation.TargetRefs...),
			FailureClass: value.FailureClass, FailureCode: value.FailureCode, FailureSignature: value.FailureSignature,
		})
	}
	return ret
}

func runtimeCandidateManifestOperationKinds(manifest runtimecontract.RuntimeCandidateContractManifest) []string {
	manifest = manifest.Normalized()
	ret := make([]string, 0, len(manifest.Operations))
	for _, operation := range manifest.Operations {
		ret = append(ret, operation.Kind)
	}
	return ret
}

func runtimeCandidateContinuationProjection(value runtimecontract.RuntimeContinuationContext) *runtimecontract.RuntimeContinuationContext {
	value = value.Normalized()
	if !value.DefinitionChangeSupersedesPrior && len(value.GovernanceHistory) == 0 {
		return nil
	}
	return &value
}

func buildRuntimeCandidateLargeRefsProjection(context runtimecontract.RuntimeCandidateContext) runtimeCandidateLargeRefsProjection {
	context = context.Normalized()
	ret := runtimeCandidateLargeRefsProjection{RemainingFocuses: make([]runtimeCandidateFocusReference, 0, len(context.RemainingFocuses))}
	for _, focus := range context.RemainingFocuses {
		focus = focus.Normalized()
		if focus.ID == "" {
			continue
		}
		ret.RemainingFocuses = append(ret.RemainingFocuses, runtimeCandidateFocusReference{ID: focus.ID, SliceID: focus.SliceID})
	}
	if len(ret.RemainingFocuses) == 0 {
		ret.RemainingFocuses = nil
	}
	return ret
}

func runtimeCandidateStage(state runtimecontract.ConvergenceState) string {
	switch state {
	case runtimecontract.ConvergenceStateNeedStateChange:
		return "execution"
	case runtimecontract.ConvergenceStateNeedValidation, runtimecontract.ConvergenceStateNeedAssessment:
		return "validation"
	case runtimecontract.ConvergenceStateNeedGovernance:
		return "decision"
	default:
		return ""
	}
}

func runtimeCandidateSoul(activation runtimecontract.RuntimeActivationContext, stage string) *runtimecontract.RuntimeSoulContext {
	for _, binding := range activation.StageSoulBindings {
		if binding.Stage != stage {
			continue
		}
		value := binding.Soul
		return &value
	}
	if activation.DefaultSoul == nil {
		return nil
	}
	value := *activation.DefaultSoul
	return &value
}

const runtimeChangeReviewCoreResponsibility = changeReviewValueReferenceRule + runtimeDefinitionAssessmentResponsibility + " changeReview contains the complete original committed mutation chain for its exact current target set, including auxiliary effects outside priorRounds/recent receipt tails. Original sealed operations (including their complete parameters), current bytes and owner-observed existing preimages are supplied; absent initial beforeHash denotes creation. Current observations may differ from historical after-images; evaluate the new facts without rewriting old results. This covers only the exact selected current target set, not deleted or out-of-scope resources; preserve any wider original proof gap. These are owner facts, not necessity/minimality conclusions. In definition assessment independently evaluate original obligations against these facts; reference real accepted evidence and preserve unresolved gaps. Never turn corpus presence, a receipt or input-consistency review into acceptance credit."

func runtimeCandidateChangeReviewInstruction(c *runtimecontract.RuntimeChangeReviewContext) string {
	if c == nil {
		return ""
	}
	return "C4.changeReviewRef points to C3.runtime-shared-files.changeReview; apply C0 [RULE:change_review]."
}

func runtimeChangeReviewInstruction(c *runtimecontract.RuntimeChangeReviewContext) string {
	if c == nil {
		return ""
	}
	return " Apply C0 [RULE:change_review]."
}
