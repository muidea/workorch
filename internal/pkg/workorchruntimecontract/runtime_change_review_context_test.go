package workorchruntimecontract

import (
	"strings"
	"testing"

	"github.com/muidea/workorch/internal/pkg/common"
)

func TestChangeReviewStageApplicabilityContract(t *testing.T) {
	items := []RuntimeCoverageItem{{
		ID: "cwi-001", SliceID: "slice-1", SourceScope: "dodItem", SourceID: "dod-001", TargetText: "the artifact works", Order: 1,
	}}
	slicesList := []RuntimeAcceptanceSlice{{ID: "slice-1", CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-001"}}}
	definition := RuntimeDefinitionContext{
		StartupInputHash:   "startup-input-test",
		Revision:           "definition-1",
		GoalID:             "goal-1",
		GoalDefinition:     "deliver a bounded artifact",
		DoDID:              "dod-1",
		DoDDefinition:      "the artifact works",
		CapabilityContract: []string{StepKindFileWrite},
	}
	target := ProviderModelTarget{ProviderID: "ai-proxy", ModelID: "model-1"}
	activation := RuntimeActivationContext{
		ProviderSelection: ProviderInferenceSelection{Target: target},
		ExecutionContract: RuntimeExecutionContract{
			OperationContractRevision: RuntimeOperationContractRevision(),
			StateChangePolicy:         RuntimeStateChangeAllowedButNotRequired,
		},
	}
	seed, err := CompileRuntimeDefinitionSeed(definition, activation, items, slicesList)
	if err != nil {
		t.Fatal(err)
	}
	catalog := RuntimeOperationAdmissibility{
		PrerequisiteID:   "semantic-file",
		OwnerModuleID:    RuntimeModuleFile,
		OperationKinds:   []string{StepKindFileWrite},
		TargetRefs:       []string{"main.go"},
		SelectorRefs:     []string{"workspace-relative-new-file-target"},
		ConstraintRefs:   []string{"workspace-relative-path"},
		ObservedRevision: "file-revision-1",
	}
	catalog.SnapshotID = StableRuntimeOperationAdmissibilitySnapshotID(catalog)
	manifest := RuntimeSemanticPlanManifest{
		SchemaVersion:             RuntimeSemanticPlanManifestSchemaCurrent,
		WorkspaceID:               "ws-1",
		RunID:                     "run-1",
		DefinitionRevision:        definition.Revision,
		DefinitionSeedHash:        seed.Hash,
		OperationContractRevision: RuntimeOperationContractRevision(),
		CoverageItems:             items,
		AllowedOwnerModuleIDs:     []string{RuntimeModuleFile},
		AllowedOperationKinds:     []string{StepKindFileWrite},
		AllowedTargetPolicies:     []RuntimeOperationTargetPolicy{RuntimeOperationTargetPolicyProspectiveOwnerTarget},
		ProofObligations: []RuntimeSemanticProofObligation{{
			CoverageWorkItemID:    "cwi-001",
			DeclarationRef:        "profile/dodItem/dod-001",
			RequiredEvidenceKinds: []string{EvidenceKindStateChange},
		}},
		OwnerCatalogs: []RuntimeOperationAdmissibility{catalog},
	}
	manifest.Hash = StableRuntimeSemanticPlanManifestHash(manifest)
	ceiling := &ProviderCeiling{
		Selection:                ProviderInferenceSelection{Target: target},
		ContextWindowTokens:      8192,
		ProviderMaxOutputTokens:  4096,
		EffectiveMaxOutputTokens: 2048,
		MaxInputTokens:           4096,
		MaxBytes:                 128 * 1024,
		CapabilityRevision:       "cap-1",
		ConfigurationRevision:    "config-1",
	}
	ctx := RuntimeSemanticPlanRequestContext{
		WorkspaceID:              "ws-1",
		RunID:                    "run-1",
		Definition:               definition,
		DefinitionSeed:           seed,
		Activation:               activation,
		ProviderCeiling:          ceiling,
		PlanStep:                 RuntimeSemanticPlanStepProofBatch,
		BatchID:                  "batch-1",
		BatchSequence:            0,
		BatchCoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-001"},
	}
	facts := RuntimeFacts{
		WorkspaceID:        ctx.WorkspaceID,
		RunID:              ctx.RunID,
		DefinitionRevision: definition.Revision,
		DefinitionSeed:     seed,
		EvidenceRevision:   "evidence-1",
		Coverage:           InitialRuntimeCoverageFacts(seed.CoverageItems),
	}
	ctx.CoverageProgress, err = BuildRuntimeSemanticCoverageProgress(ctx, manifest, facts, 1)
	if err != nil {
		t.Fatal(err)
	}
	ctx.ExecutionHistory, err = BuildRuntimeSemanticExecutionHistory(ctx, manifest, 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	budgetView, err := BuildRuntimeExecutionBudgetView(ctx.WorkspaceID, ctx.RunID, ctx.CoverageProgress.SourceStateRevision, RuntimeExecutionBudgetLedger{Policy: DefaultRuntimeExecutionBudgetPolicy()}, "", "")
	if err != nil {
		t.Fatal(err)
	}
	ctx.ExecutionBudget, err = BuildRuntimeSemanticExecutionBudget(ctx, manifest, budgetView, nil, nil)
	if err != nil {
		t.Fatal(err)
	}

	review := &RuntimeChangeReviewContext{
		WorkspaceID:        ctx.WorkspaceID,
		RunID:              ctx.RunID,
		DefinitionRevision: ctx.Definition.Revision,
		Current: []RuntimeValidationInputReviewFile{{
			TargetRef:   "main.go",
			Content:     "original\n",
			ContentHash: RuntimeValidationInputContentHash("original\n"),
		}},
	}
	workCtx := &RuntimeSemanticWorkContext{
		Content: &RuntimeImplementationWorkContent{
			ProtocolRef:      RuntimeImplementationWorkContentV1,
			ManifestRevision: "tree-1",
			Snapshots: []TargetSnapshot{{
				TargetRef:    "main.go",
				Content:      "original\n",
				ContentHash:  RuntimeValidationInputContentHash("original\n"),
				ContentState: SnapshotContentStateComplete,
				Size:         9,
			}},
		},
	}

	if RuntimeSemanticChangeReviewApplicable(ctx, manifest) {
		t.Fatal("proof_batch without WorkContext must not require ChangeReview")
	}
	badProof := ctx.Clone()
	badProof.ChangeReview = review.Clone()
	if err := badProof.Validate(manifest); err == nil || !strings.Contains(err.Error(), "not applicable") {
		t.Fatalf("proof_batch without WorkContext accepted non-nil ChangeReview: %v", err)
	}

	workProof := ctx.Clone()
	workProof.WorkContext = workCtx.Clone()
	workProof.ChangeReview = review.Clone()
	if RuntimeSemanticChangeReviewApplicable(workProof, manifest) {
		t.Fatal("proof_batch with WorkContext must not admit ChangeReview")
	}
	if err := workProof.Validate(manifest); err == nil || !strings.Contains(err.Error(), "not applicable") {
		t.Fatalf("proof_batch with WorkContext accepted non-nil ChangeReview: %v", err)
	}
	workProofManifest := manifest.Clone()
	workProofManifest.ProofObligations[0].ImplementationWork = &RuntimeSemanticImplementationWork{PurposeChoiceOnly: false}
	if RuntimeSemanticChangeReviewApplicable(workProof, workProofManifest) {
		t.Fatal("implementation_work proof_batch with WorkContext must not admit ChangeReview")
	}

	orderCtx := ctx.Clone()
	orderCtx.PlanStep = RuntimeSemanticPlanStepCoverageOrder
	orderCtx.BatchID = ""
	orderCtx.BatchCoverageWorkItemIDs = nil
	orderCtx.CoverageProgress, err = BuildRuntimeSemanticCoverageProgress(orderCtx, manifest, facts, 1)
	if err != nil {
		t.Fatal(err)
	}
	orderCtx.ExecutionHistory, err = BuildRuntimeSemanticExecutionHistory(orderCtx, manifest, 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	orderCtx.ExecutionBudget, err = BuildRuntimeSemanticExecutionBudget(orderCtx, manifest, budgetView, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	orderCtx.WorkContext = workCtx.Clone()
	if RuntimeSemanticChangeReviewApplicable(orderCtx, manifest) {
		t.Fatal("ordinary coverage_order must not admit ChangeReview even when WorkContext is attached")
	}
	orderCtx.ChangeReview = review.Clone()
	if err := orderCtx.Validate(manifest); err == nil || !strings.Contains(err.Error(), "not applicable") {
		t.Fatalf("ordinary coverage_order accepted non-nil ChangeReview: %v", err)
	}

	purposeManifest := manifest.Clone()
	purposeManifest.ProofObligations[0].ImplementationWork = &RuntimeSemanticImplementationWork{PurposeChoiceOnly: true}
	if !RuntimeSemanticChangeReviewApplicable(orderCtx, purposeManifest) {
		t.Fatal("purpose choice coverage_order with WorkContext must admit ChangeReview")
	}

	for _, tc := range []struct {
		state      ConvergenceState
		applicable bool
	}{
		{ConvergenceStateNeedAssessment, true},
		{ConvergenceStateNeedStateChange, false},
		{ConvergenceStateNeedValidation, false},
		{ConvergenceStateNeedGovernance, false},
		{ConvergenceStateNeedPrerequisite, false},
		{ConvergenceStateComplete, false},
		{ConvergenceStateFailed, false},
	} {
		if got := RuntimeCandidateChangeReviewApplicable(tc.state); got != tc.applicable {
			t.Fatalf("RuntimeCandidateChangeReviewApplicable(%q) = %v, want %v", tc.state, got, tc.applicable)
		}
		cand := RuntimeCandidateContext{
			WorkspaceID:        ctx.WorkspaceID,
			RunID:              ctx.RunID,
			DefinitionRevision: ctx.Definition.Revision,
			RequiredState:      tc.state,
			ChangeReview:       review.Clone(),
		}
		err := cand.Validate(RuntimeDecision{})
		if !tc.applicable {
			if err == nil || !strings.Contains(err.Error(), "not applicable") {
				t.Fatalf("candidate state %q accepted ChangeReview: %v", tc.state, err)
			}
		} else if err != nil && strings.Contains(err.Error(), "not applicable") {
			t.Fatalf("candidate assessment rejected applicable ChangeReview: %v", err)
		}
	}
}
