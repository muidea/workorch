package llm

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	llmmodels "github.com/muidea/workorch/internal/modules/blocks/llm/pkg/models"
	"github.com/muidea/workorch/internal/pkg/common"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

func TestRuntimeCandidateRequestProjectsManifestAndPendingCapabilityTargetsWithoutPrefixDrift(t *testing.T) {
	definition := runtimecontract.RuntimeDefinitionContext{
		Revision:           "def-git-proj-v1",
		StartupInputHash:   "startup-hash-git-proj",
		GoalID:             "goal-1",
		GoalDefinition:     "Deliver gateway",
		DoDID:              "dod-1",
		DoDDefinition:      "Commit clean git snapshot",
		CapabilityContract: []string{runtimecontract.StepKindGitWrite},
	}
	execution := runtimecontract.RuntimeExecutionContract{
		OperationContractRevision: runtimecontract.RuntimeOperationContractRevision(),
		StateChangePolicy:         runtimecontract.RuntimeStateChangeMustProduce,
	}
	prefix := runtimecontract.StableRuntimeCandidatePrefixHashWithExecutionContract(definition, execution)

	renderWithPending := func(pending []string) (llmmodels.ProviderRequest, runtimeCandidateAuthorityProjection, string) {
		snap := runtimecontract.RuntimeCapabilityStateSnapshot{
			RequirementID:       "cap-git",
			AcquisitionKey:      "cap-key",
			AcquisitionBinding:  "cap-key",
			OwnerModuleID:       runtimecontract.RuntimeModuleGit,
			CapabilityStateKind: "repository_state",
			SubjectRef:          "workspace_deliverable",
			ObservedRevision:    "git-state-v2/repository/rev-1",
			ContentHash:         "hash-git-state",
			Disposition:         runtimecontract.RuntimeCapabilityStateSequenceRequired,
			PendingTargetRefs:   pending,
			RequiredOperationSequence: []runtimecontract.RuntimeRequiredOperationVariant{
				{RequirementID: "stage-changes", Kind: runtimecontract.StepKindGitWrite, VariantID: "add"},
				{RequirementID: "create-commit", Kind: runtimecontract.StepKindGitWrite, VariantID: "commit", DependsOnRequirementIDs: []string{"stage-changes"}},
			},
			QueryReceiptRef: "receipt-cap-git",
		}
		snap.SnapshotID = runtimecontract.StableRuntimeCapabilityStateSnapshotID(snap)

		admissibility, err := runtimecontract.NewRuntimeOperationAdmissibility(
			"admissibility-git", runtimecontract.RuntimeModuleGit, []string{runtimecontract.StepKindGitWrite},
			nil, []string{"workspace-repository"}, []string{"repository-state-snapshot"}, snap.ObservedRevision,
		)
		if err != nil {
			t.Fatal(err)
		}
		admissibility.OperationVariants = []runtimecontract.RuntimeOperationAdmissibilityVariant{
			{Kind: runtimecontract.StepKindGitWrite, VariantID: "add", AllowedTargetPolicies: []runtimecontract.RuntimeOperationTargetPolicy{runtimecontract.RuntimeOperationTargetPolicyExistingOwnerScope}, SelectorRefs: []string{"workspace-repository"}},
			{Kind: runtimecontract.StepKindGitWrite, VariantID: "commit", AllowedTargetPolicies: []runtimecontract.RuntimeOperationTargetPolicy{runtimecontract.RuntimeOperationTargetPolicyExistingOwnerScope}, SelectorRefs: []string{"workspace-repository"}},
		}
		admissibility.SnapshotID = runtimecontract.StableRuntimeOperationAdmissibilitySnapshotID(admissibility)

		obs := runtimecontract.RuntimePrerequisiteObservation{
			PrerequisiteID: admissibility.PrerequisiteID, Kind: runtimecontract.PrerequisiteKindOperationAdmissibility,
			OwnerModuleID: runtimecontract.RuntimeModuleGit, ContentHash: admissibility.SnapshotID,
			Dependencies: []runtimecontract.RuntimeFreshnessDependency{{
				Domain: runtimecontract.RuntimeResourceRepositoryState, OwnerModuleID: runtimecontract.RuntimeModuleGit,
				SubjectRef: "workspace_deliverable", Revision: snap.ObservedRevision,
			}},
		}
		obs.ObservationID = runtimecontract.StableRuntimePrerequisiteObservationID(obs)

		facts := runtimecontract.RuntimeFacts{
			WorkspaceID: "ws-git-proj", RunID: "run-1", DefinitionRevision: definition.Revision, EvidenceRevision: "ev-1",
			Focus: runtimecontract.CoverageFocus{
				ID: "focus-git", SliceID: "slice-1",
				CoverageWorkItemIDs:   []common.CoverageWorkItemID{"cwi-git"},
				RequiredEvidenceKinds: []string{runtimecontract.EvidenceKindStateChange},
				AcceptedStepKinds:     []string{runtimecontract.StepKindGitWrite},
				TargetSelectorRef:     "workspace-repository", TargetSelectorOwnerRef: runtimecontract.RuntimeModuleGit, TargetSelectorSubjectRef: "workspace_deliverable",
			},
			Coverage:     []runtimecontract.RuntimeCoverageItemFact{{ID: "cwi-git", State: runtimecontract.RuntimeCoverageItemStateOpen}},
			Capabilities: runtimecontract.RuntimeCapabilities{StateChangeKinds: []string{runtimecontract.StepKindGitWrite}},
			Resources: runtimecontract.RuntimeResourceFacts{
				Manifest:                 &runtimecontract.WorkspaceManifest{Revision: "tree-1", TargetRefs: []string{"cmd/main.go", "go.mod", "workorch_validation/input_test.go"}},
				CapabilityStates:         []runtimecontract.RuntimeCapabilityStateSnapshot{snap},
				OperationAdmissibilities: []runtimecontract.RuntimeOperationAdmissibility{admissibility},
				PrerequisiteObservations: []runtimecontract.RuntimePrerequisiteObservation{obs},
				ProviderCeiling: &runtimecontract.ProviderCeiling{
					Selection:           runtimecontract.ProviderInferenceSelection{Target: runtimecontract.ProviderModelTarget{ProviderID: "ai-proxy", ModelID: "gpt-4o"}},
					ContextWindowTokens: 128000, ProviderMaxOutputTokens: 16384, EffectiveMaxOutputTokens: 4096, MaxInputTokens: 92928, MaxBytes: 256 * 1024,
					CapabilityRevision: "cap-1", ConfigurationRevision: "cfg-1",
				},
			},
			Prerequisites: runtimecontract.PrerequisiteState{
				Satisfied: []runtimecontract.RuntimePrerequisite{{
					ID: admissibility.PrerequisiteID, Kind: runtimecontract.PrerequisiteKindOperationAdmissibility, OwnerModuleID: admissibility.OwnerModuleID, Scope: runtimecontract.RuntimePrerequisiteScopeGlobal,
				}},
			},
			Activation: runtimecontract.RuntimeActivationContext{
				ProviderSelection: runtimecontract.ProviderInferenceSelection{Target: runtimecontract.ProviderModelTarget{ProviderID: "ai-proxy", ModelID: "gpt-4o"}},
				ExecutionContract: execution,
			},
		}
		sealRuntimeProviderTestPolicies(&facts)
		binding := (runtimecontract.CoverageEvidenceBinding{
			ID: "binding-git", CoverageWorkItemID: "cwi-git", FocusID: "focus-git", DefinitionRevision: definition.Revision,
			TargetSelectorRef: "workspace-repository", TargetSelectorOwnerRef: runtimecontract.RuntimeModuleGit, TargetSelectorSubjectRef: "workspace_deliverable",
			DeclarationRef: "definition/cwi-git",
			Proofs: []runtimecontract.CoverageEvidenceProof{{
				EvidenceKind: runtimecontract.EvidenceKindStateChange, RequiredEffectScopes: []runtimecontract.RuntimeEffectScope{runtimecontract.RuntimeEffectWorkspaceDurable},
				AllowedOperationKinds: []string{runtimecontract.StepKindGitWrite},
				AllowedOperationVariants: []runtimecontract.RuntimeOperationVariantRef{
					{Kind: runtimecontract.StepKindGitWrite, VariantID: "commit"},
				},
			}},
		}).Normalized()
		binding.Hash = runtimecontract.StableCoverageEvidenceBindingHash(binding)
		facts.Focus.CoverageEvidenceBindings = []runtimecontract.CoverageEvidenceBinding{binding}
		ref := runtimecontract.RuntimeCWIBindingRef{
			FocusID: "focus-git", BindingID: "binding-git", BindingHash: binding.Hash,
		}
		facts.Coverage[0].CurrentBindingRef = &ref
		facts.Coverage[0].BindingLineage = []runtimecontract.RuntimeCWIBindingRef{ref}
		facts.Coverage[0].FocusID = "focus-git"
		facts.Coverage[0].CWIConvergenceState = runtimecontract.RuntimeCWIConvergenceStateBound
		facts = facts.Normalized()

		decision, sealErr := runtimecontract.SealRuntimeDecision(facts, runtimecontract.RuntimeDecision{
			State: runtimecontract.ConvergenceStateNeedStateChange,
			Focus: facts.Focus,
			RequiredOutput: runtimecontract.RequiredOutputContract{
				AcceptedKinds:             []string{runtimecontract.StepKindGitWrite},
				AcceptedOperationVariants: []runtimecontract.RuntimeOperationVariantRef{{Kind: runtimecontract.StepKindGitWrite, VariantID: "commit"}},
				AcceptedEffectScopes:      []runtimecontract.RuntimeEffectScope{runtimecontract.RuntimeEffectWorkspaceDurable},
				RequiredEffectScopes:      []runtimecontract.RuntimeEffectScope{runtimecontract.RuntimeEffectWorkspaceDurable},
				RequiredEvidenceKinds:     []string{runtimecontract.EvidenceKindStateChange},
				CoverageWorkItemIDs:       facts.Focus.CoverageWorkItemIDs,
				RequiredOperationSequence: snap.RequiredOperationSequence,
			},
		}, 0)
		if sealErr != nil {
			t.Fatal(sealErr)
		}
		candCtx := runtimecontract.RuntimeCandidateContextForDecision(facts, decision, nil)
		ownerFacts := runtimecontract.RuntimeCandidateManifestOwnerFactsFromResources(candCtx.Resources)
		manifest, manErr := runtimecontract.BuildRuntimeCandidateContractManifest(decision, ownerFacts)
		if manErr != nil {
			t.Fatal(manErr)
		}
		wire, wireErr := runtimecontract.BuildRuntimeCandidateWireContract(manifest)
		if wireErr != nil {
			t.Fatal(wireErr)
		}
		expected := runtimecontract.RuntimeExpectedDocumentContract{
			SchemaVersion: runtimecontract.RuntimeExpectedDocumentSchemaCurrent, DocumentKind: runtimecontract.RuntimeProviderDocumentOperations,
			OperationsContextEncoding: runtimecontract.RuntimeOperationsContextEncoding, ManifestHash: manifest.Hash, WireContractHash: wire.Hash,
			LogicalRequestID: "req-git-proj", StablePrefixHash: prefix, MaxOutputTokens: 4096, MaxRecoveryAttempts: 1,
		}
		expected.Hash = runtimecontract.StableRuntimeExpectedDocumentHash(expected)
		p, reqErr := runtimeProviderRequest(llmmodels.RuntimeCandidateRequest{
			DocumentKind: runtimecontract.RuntimeProviderDocumentOperations, RequestIdentity: runtimecontract.RuntimeCandidateRequestIdentity{LogicalRequestID: expected.LogicalRequestID},
			Decision: decision, Transaction: decision.AuthorityTransaction(), StablePrefixHash: prefix,
			ExpectedDocument: &expected, CandidateManifest: manifest, DefinitionContext: definition, CandidateContext: candCtx,
		})
		if reqErr != nil {
			t.Fatalf("runtimeProviderRequest: %v", reqErr)
		}
		_, auth, _, _, hasC3, err := runtimeCandidateAuthorityTrackedFromPrompt(p.PromptContext)
		if err != nil || !hasC3 || auth == nil {
			t.Fatalf("runtimeCandidateAuthorityTrackedFromPrompt = (hasC3=%t, err=%v)", hasC3, err)
		}
		return p, *auth, p.PromptContext.Sections[4].Content
	}

	baseReq, baseAuth, _ := renderWithPending(nil)
	pending := []string{"cmd/main.go", "go.mod", "workorch_validation/input_test.go"}
	projReq, projAuth, rawAuthSection := renderWithPending(pending)

	if baseReq.ContextBudget.CachePlan.RenderedStablePrefixHash != projReq.ContextBudget.CachePlan.RenderedStablePrefixHash {
		t.Fatalf("C0-C2 RenderedStablePrefixHash drifted: %q != %q",
			baseReq.ContextBudget.CachePlan.RenderedStablePrefixHash, projReq.ContextBudget.CachePlan.RenderedStablePrefixHash)
	}
	if strings.Contains(rawAuthSection, `"capabilityStates"`) {
		t.Fatalf("raw capabilityStates ledger leaked into C3 authority section: %s", rawAuthSection)
	}
	if baseAuth.Resources.Manifest != nil || len(baseAuth.Resources.PendingCapabilityTargets) != 0 {
		t.Fatalf("expected empty manifest/pending when PendingTargetRefs is nil: %+v", baseAuth.Resources)
	}
	if projAuth.Resources.Manifest == nil || !reflect.DeepEqual(projAuth.Resources.Manifest.TargetRefs, pending) {
		t.Fatalf("projected Manifest = %+v, want TargetRefs %+v", projAuth.Resources.Manifest, pending)
	}
	if len(projAuth.Resources.PendingCapabilityTargets) != 1 || !reflect.DeepEqual(projAuth.Resources.PendingCapabilityTargets[0].PendingTargetRefs, pending) {
		t.Fatalf("projected PendingCapabilityTargets = %+v, want %+v", projAuth.Resources.PendingCapabilityTargets, pending)
	}
	var decoded struct {
		Context runtimeCandidateVolatileContextProjection `json:"context"`
	}
	if err := json.Unmarshal([]byte(rawAuthSection), &decoded); err != nil {
		t.Fatal(err)
	}
	if len(decoded.Context.Resources.PendingCapabilityTargets) != 1 {
		t.Fatalf("expected pendingCapabilityTargets in wire C3 JSON")
	}
}
