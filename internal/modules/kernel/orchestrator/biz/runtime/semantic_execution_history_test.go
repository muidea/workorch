package runtime

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/muidea/workorch/internal/pkg/common"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

func TestSemanticExecutionHistoryUsesOwnerReceiptWithoutAwardingCredit(t *testing.T) {
	for _, outcome := range []runtimecontract.RuntimeOperationOutcome{runtimecontract.RuntimeOperationOutcomeAccepted, runtimecontract.RuntimeOperationOutcomeRejected} {
		t.Run(string(outcome), func(t *testing.T) { testSemanticExecutionHistoryReceipt(t, outcome) })
	}
}

func testSemanticExecutionHistoryReceipt(t *testing.T, outcome runtimecontract.RuntimeOperationOutcome) {
	t.Helper()
	ctx := context.Background()
	repository := &controllerRepository{}
	controller, err := NewRuntimeController(repository)
	if err != nil {
		t.Fatal(err)
	}
	a, err := controller.initialize(ctx, controllerFacts(), controllerDefinition(), nil)
	if err != nil {
		t.Fatal(err)
	}
	a, err = beginAndAcceptCandidate(t, controller, a, runtimecontract.RuntimeCandidate{StateChange: &runtimecontract.StateChangeCandidate{Operations: []runtimecontract.StateChangingOperation{{
		Operation: runtimecontract.RuntimeOperation{ID: "write-1", Kind: runtimecontract.StepKindFileWrite, CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-v2"}, TargetRefs: []string{"target.txt"}, Parameters: runtimeFileWriteParameters("RAW_PARAMETER_NOT_FOR_PROVIDER")},
	}}}})
	if err != nil {
		t.Fatal(err)
	}
	opID := runtimeTestActiveOperationID(t, a, 0)
	a, err = controller.claimOperationExecution(ctx, a.Facts.WorkspaceID, a.Facts.RunID, opID)
	if err != nil {
		t.Fatal(err)
	}
	execution, _ := operationExecutionRecord(a.ActiveDispatch.OperationExecutions, opID)
	receipt := runtimecontract.RuntimeOperationReceipt{
		ExecutionKey: execution.ExecutionKey, OperationID: opID, Outcome: runtimecontract.RuntimeOperationOutcomeAccepted,
		ObservedEffectScope: runtimecontract.RuntimeEffectWorkspaceDurable, Changed: true, TargetRefs: []string{"target.txt"}, BeforeHash: "before", AfterHash: "after",
		Evidence: runtimecontract.RuntimeOperationEvidence{Summary: "RAW_SUMMARY_NOT_FOR_PROVIDER"},
	}
	if outcome == runtimecontract.RuntimeOperationOutcomeRejected {
		receipt.Outcome, receipt.ObservedEffectScope, receipt.Changed = outcome, runtimecontract.RuntimeEffectNone, false
		receipt.BeforeHash, receipt.AfterHash = "", ""
		receipt.Feedback = runtimeOperationFeedbackForTest(t, a, opID, runtimecontract.FailureFact{
			Class: runtimecontract.FailureClassExecutionRejected, Code: "write_rejected", Signature: "write-rejected",
			Message: "RAW_DIAGNOSTIC_NOT_FOR_PROVIDER",
		})
	}
	a, _, err = controller.commitOperationReceipt(ctx, a.Facts.WorkspaceID, a.Facts.RunID, a.ActiveDispatch.ID, execution.Fence, runtimecontract.RuntimeModuleFile, receipt)
	if err != nil {
		t.Fatal(err)
	}
	if a.SemanticPlanning.Manifest == nil {
		t.Fatal("fixture missing sealed semantic manifest")
	}
	m := a.SemanticPlanning.Manifest.Clone()
	c := runtimecontract.RuntimeSemanticPlanRequestContext{WorkspaceID: a.Facts.WorkspaceID, RunID: a.Facts.RunID, Definition: a.Definition, DefinitionSeed: a.Facts.DefinitionSeed, PlanStep: runtimecontract.RuntimeSemanticPlanStepProofBatch}
	c.CoverageProgress, err = runtimecontract.BuildRuntimeSemanticCoverageProgress(c, m, a.Facts, a.StateRevision)
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(a)
	if err != nil {
		t.Fatal(err)
	}
	ordering := c
	ordering.PlanStep = runtimecontract.RuntimeSemanticPlanStepCoverageOrder
	ordering.CoverageProgress, err = runtimecontract.BuildRuntimeSemanticCoverageProgress(ordering, m, a.Facts, a.StateRevision)
	if err != nil {
		t.Fatal(err)
	}
	if !runtimecontract.RuntimeSemanticPurposeChoice(m, ordering.PlanStep) {
		h, e := SemanticExecutionHistory(a, ordering, m)
		if e != nil || !reflect.DeepEqual(h, runtimecontract.RuntimeSemanticExecutionHistory{}) {
			t.Fatal("ordinary ordering rebuilt receipt history", e)
		}
	}
	baseline, err := SemanticExecutionHistory(a, c, m)
	if err != nil {
		t.Fatal(err)
	}
	if baseline.TotalReceipts != 1 || len(baseline.Receipts) != 1 || baseline.Receipts[0].ObservedState != outcome || c.CoverageProgress.Satisfied != 0 {
		t.Fatal("receipt was lost or awarded credit before evidence")
	}
	if baseline.Receipts[0].ExpectedEffectScope != execution.ExpectedEffectScope || !reflect.DeepEqual(baseline.Receipts[0].RequestedTargetRefs, []string{"target.txt"}) {
		t.Fatal("history lost sealed expectation or invented a missing diagnostic")
	}
	if outcome == runtimecontract.RuntimeOperationOutcomeRejected {
		if baseline.Receipts[0].Diagnostic == nil || baseline.Receipts[0].Diagnostic.OriginalCode != "write_rejected" || baseline.Receipts[0].ObservedEffectScope != runtimecontract.RuntimeEffectNone || baseline.Receipts[0].ExpectedEffectScope == baseline.Receipts[0].ObservedEffectScope {
			t.Fatal("rejected work lost its diagnostic or expected effect replaced the actual observation")
		}
	} else if baseline.Receipts[0].Diagnostic != nil {
		t.Fatal("accepted work acquired an invented diagnostic")
	}
	wire, _ := json.Marshal(baseline)
	if strings.Contains(string(wire), "RAW_") {
		t.Fatal("raw receipt or operation parameters escaped")
	}
	after, _ := json.Marshal(a)
	if string(after) != string(encoded) {
		t.Fatal("projection changed aggregate")
	}
	var restored RuntimeAggregate
	if err := json.Unmarshal(encoded, &restored); err != nil {
		t.Fatal(err)
	}
	replayed, err := SemanticExecutionHistory(restored, c, m)
	if err != nil || !reflect.DeepEqual(replayed, baseline) {
		t.Fatalf("reload changed history: %v", err)
	}
	wrongSeed := c
	wrongSeed.DefinitionSeed.Hash = "other-seed"
	if _, err := SemanticExecutionHistory(a, wrongSeed, m); err == nil {
		t.Fatal("history accepted a foreign Definition seed")
	}
	staleManifest := m.Clone()
	staleManifest.Hash = "retired-manifest"
	if _, err := SemanticExecutionHistory(a, c, staleManifest); err == nil {
		t.Fatal("history accepted a stale manifest")
	}
	for name, mutate := range map[string]func(*RuntimeAggregate){
		"receipt missing":   func(v *RuntimeAggregate) { v.OperationReceipts = nil },
		"receipt duplicate": func(v *RuntimeAggregate) { v.OperationReceipts = append(v.OperationReceipts, v.OperationReceipts[0]) },
		"receipt hash":      func(v *RuntimeAggregate) { v.OperationReceipts[0].AfterHash = "other" },
		"commit missing": func(v *RuntimeAggregate) {
			v.ActiveDispatch.OperationExecutions[0].State = runtimecontract.OperationExecutionClaimed
		},
		"scope": func(v *RuntimeAggregate) { v.Facts.RunID = "foreign" },
	} {
		t.Run(name, func(t *testing.T) {
			var changed RuntimeAggregate
			if err := json.Unmarshal(encoded, &changed); err != nil {
				t.Fatal(err)
			}
			mutate(&changed)
			if _, err := SemanticExecutionHistory(changed, c, m); err == nil {
				t.Fatal("invalid source admitted")
			}
		})
	}
}

func TestSemanticExecutionHistoryVisibleLatestAndSummaryProjection(t *testing.T) {
	items := []runtimecontract.RuntimeCoverageItem{
		{ID: "cwi-visible", SliceID: "slice-1", SourceScope: "dodItem", SourceID: "dod-1", TargetText: "visible criterion"},
		{ID: "cwi-other", SliceID: "slice-1", SourceScope: "dodItem", SourceID: "dod-2", TargetText: "other criterion"},
	}
	facts := controllerFacts()
	facts.DefinitionSeed.CoverageItems = items
	facts.DefinitionSeed.Slices = []runtimecontract.RuntimeAcceptanceSlice{{
		ID:                  "slice-1",
		CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-visible", "cwi-other"},
	}}
	facts.DefinitionSeed.Hash = runtimecontract.StableRuntimeDefinitionSeedHash(facts.DefinitionSeed)
	facts.Coverage = runtimecontract.InitialRuntimeCoverageFacts(items)

	validationObs := func(tag, target string) *runtimecontract.RuntimeValidationObservation {
		assertion := "expected behavior for " + tag
		digest := sha256.Sum256([]byte(assertion))
		body := strings.Repeat("source-input-"+tag+"\n", 4)
		bodyHash := runtimecontract.RuntimeValidationInputContentHash(body)
		emptyDigest := sha256.Sum256(nil)
		emptyOut := runtimecontract.RuntimeValidationOutputIdentity{SHA256: hex.EncodeToString(emptyDigest[:]), Complete: true}
		sourceHash := runtimecontract.StableRuntimeValidationExecutionStagesHash([]runtimecontract.RuntimeValidationExecutionStageIdentity{{ID: "source", Scope: "owner-scope"}})
		identities := []runtimecontract.RuntimeValidationExecutionStageIdentity{
			{ID: "owner-first", Scope: "complete-project", RequireTests: true},
			{ID: "owner-second", Scope: "exact-reviewed-input", RequireTests: true, RequireBehavior: true},
		}
		var stages []runtimecontract.RuntimeValidationExecutionStage
		for idx, id := range identities {
			start := time.Date(2026, 10, 11, 0, 0, idx*2, 0, time.UTC)
			sOut := emptyOut
			sOut.Storage = &runtimecontract.RuntimeValidationOutputStorage{Reference: "owner-output"}
			sErr := emptyOut
			sErr.Storage = &runtimecontract.RuntimeValidationOutputStorage{Reference: "owner-error"}
			stages = append(stages, runtimecontract.RuntimeValidationExecutionStage{
				Identity:         id,
				Argv:             []string{"owner-tool", "exact-arg"},
				StartedAt:        start.Format(time.RFC3339Nano),
				FinishedAt:       start.Add(time.Second).Format(time.RFC3339Nano),
				ExitCode:         1,
				Started:          true,
				TerminalComplete: true,
				KnownFailure:     true,
				Stdout:           sOut,
				Stderr:           sErr,
				SourceBefore:     sourceHash,
				SourceAfter:      sourceHash,
				Tests:            1,
				PassedTests:      0,
			})
		}
		stages[0].FailedSourceRefs = []string{"source-1"}
		stages[1].DiagnosticSourceRef = "source-1"
		stages[1].DiagnosticOriginStageID = stages[0].Identity.ID
		stages[1].DiagnosticIsolationRef = "copy-one"
		stages[1].DiagnosticReproduction = runtimecontract.ValidationReproductionExact
		stages[1].BehaviorTargetRefs = []string{"artifact.txt"}
		return &runtimecontract.RuntimeValidationObservation{
			RecipeID:               "recipe-" + tag,
			ObservationProtocolRef: "owner/opaque-all-of/v1",
			ExecutedChecks:         []string{"check-" + tag},
			FailedChecks:           []string{"check-" + tag},
			CheckFailures: []runtimecontract.RuntimeValidationCheckFailure{{
				CheckRef:       "check-" + tag,
				TargetRef:      target,
				DiagnosticHash: hex.EncodeToString(digest[:]),
				AssertionText:  assertion,
			}},
			ExecutionConjunction: &runtimecontract.RuntimeValidationExecutionConjunction{
				ProtocolRef:        "owner/opaque-all-of/v1",
				RequiredStagesHash: runtimecontract.StableRuntimeValidationExecutionStagesHash(identities),
				Stages:             stages,
				BehaviorTargetRefs: []string{"artifact.txt"},
				NativeSources: []runtimecontract.RuntimeValidationDiagnosticSource{{
					SourceRef:        "source-1",
					NativeCaseRef:    "case-" + tag,
					InputTargetRef:   target,
					InputContentHash: bodyHash,
				}},
				FailedSourceInputs: []runtimecontract.RuntimeValidationInputReviewFile{{
					TargetRef:   target,
					Content:     body,
					ContentHash: bodyHash,
				}},
			},
		}
	}

	mkDispatch := func(seq int, cwi common.CoverageWorkItemID, obs *runtimecontract.RuntimeValidationObservation) (runtimecontract.RuntimeDispatchRecord, runtimecontract.RuntimeOperationReceipt) {
		op := runtimecontract.RuntimeOperation{
			ID:          "op-" + string(cwi) + "-" + string(rune('0'+seq)),
			Kind:        runtimecontract.StepKindFileWrite,
			BindingRefs: []string{"binding-" + string(rune('0'+seq))},
			TargetRefs:  []string{"artifact.txt"},
		}
		execKey := "exec-" + string(rune('0'+seq))
		receipt := runtimecontract.RuntimeOperationReceipt{
			ExecutionKey:        execKey,
			Fence:               1,
			OperationID:         op.ID,
			Outcome:             runtimecontract.RuntimeOperationOutcomeRejected,
			ObservedEffectScope: runtimecontract.RuntimeEffectNone,
			TargetRefs:          []string{"artifact.txt"},
			Evidence:            runtimecontract.RuntimeOperationEvidence{Validation: obs},
		}
		dispatch := runtimecontract.RuntimeDispatchRecord{
			ID:          "dispatch-" + string(rune('0'+seq)),
			WorkspaceID: facts.WorkspaceID,
			RunID:       facts.RunID,
			Transaction: runtimecontract.AuthorityTransaction{
				DefinitionRevision: facts.DefinitionRevision,
			},
			Candidate: runtimecontract.RuntimeCandidate{
				StateChange: &runtimecontract.StateChangeCandidate{
					Operations: []runtimecontract.StateChangingOperation{{Operation: op}},
				},
			},
			CoverageBindings: []runtimecontract.CoverageEvidenceBinding{{
				ID:                 op.BindingRefs[0],
				CoverageWorkItemID: cwi,
			}},
			OperationExecutions: []runtimecontract.RuntimeOperationExecutionRecord{{
				OperationID:         op.ID,
				OperationHash:       runtimecontract.StableRuntimeOperationHash(op),
				ExecutionKey:        execKey,
				Fence:               1,
				State:               runtimecontract.OperationExecutionEvidenceCommitted,
				ExpectedEffectScope: runtimecontract.RuntimeEffectWorkspaceDurable,
				OwnerReceiptRef:     "runtime-receipt/" + execKey,
				OwnerReceiptHash:    runtimecontract.StableRuntimeOperationReceiptHash(receipt),
			}},
		}
		return dispatch, receipt
	}

	d1, r1 := mkDispatch(1, "cwi-other", validationObs("other", "other.txt"))
	d2, r2 := mkDispatch(2, "cwi-visible", validationObs("superseded", "superseded.txt"))
	d3, r3 := mkDispatch(3, "cwi-visible", validationObs("latest", "latest.txt"))
	catalog := facts.Resources.OperationAdmissibilities[0].Normalized()
	catalog.SelectorRefs = []string{"workspace-relative-new-file-target"}
	catalog.ConstraintRefs = []string{"workspace-relative-path"}
	catalog.SnapshotID = runtimecontract.StableRuntimeOperationAdmissibilitySnapshotID(catalog)
	manifest := runtimecontract.RuntimeSemanticPlanManifest{
		SchemaVersion:             runtimecontract.RuntimeSemanticPlanManifestSchemaCurrent,
		WorkspaceID:               facts.WorkspaceID,
		RunID:                     facts.RunID,
		DefinitionRevision:        facts.DefinitionRevision,
		DefinitionSeedHash:        facts.DefinitionSeed.Hash,
		OperationContractRevision: runtimecontract.RuntimeOperationContractRevision(),
		CoverageItems:             items,
		AllowedOwnerModuleIDs:     []string{runtimecontract.RuntimeModuleFile},
		AllowedOperationKinds:     []string{runtimecontract.StepKindFileWrite},
		AllowedTargetPolicies:     []runtimecontract.RuntimeOperationTargetPolicy{runtimecontract.RuntimeOperationTargetPolicyProspectiveOwnerTarget},
		ProofObligations: []runtimecontract.RuntimeSemanticProofObligation{{
			CoverageWorkItemID:    "cwi-visible",
			DeclarationRef:        "definition/dodItem/dod-1",
			RequiredEvidenceKinds: []string{runtimecontract.EvidenceKindValidation},
		}, {
			CoverageWorkItemID:    "cwi-other",
			DeclarationRef:        "definition/dodItem/dod-2",
			RequiredEvidenceKinds: []string{runtimecontract.EvidenceKindValidation},
		}},
		OwnerCatalogs: []runtimecontract.RuntimeOperationAdmissibility{catalog},
	}
	manifest.Hash = runtimecontract.StableRuntimeSemanticPlanManifestHash(manifest)
	a := RuntimeAggregate{
		StateRevision:       1,
		Definition:          controllerDefinition(),
		Facts:               facts,
		CompletedDispatches: []runtimecontract.RuntimeDispatchRecord{d1, d2, d3},
		OperationReceipts:   []runtimecontract.RuntimeOperationReceipt{r1, r2, r3},
	}
	a.SemanticPlanning.Manifest = &manifest
	reqCtx := runtimecontract.RuntimeSemanticPlanRequestContext{
		WorkspaceID:              facts.WorkspaceID,
		RunID:                    facts.RunID,
		Definition:               a.Definition,
		DefinitionSeed:           facts.DefinitionSeed,
		PlanStep:                 runtimecontract.RuntimeSemanticPlanStepProofBatch,
		BatchID:                  "batch-1",
		BatchCoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-visible"},
	}
	var err error
	reqCtx.CoverageProgress, err = runtimecontract.BuildRuntimeSemanticCoverageProgress(reqCtx, manifest, facts, a.StateRevision)
	if err != nil {
		t.Fatal(err)
	}

	h, err := SemanticExecutionHistory(a, reqCtx, manifest)
	if err != nil {
		t.Fatalf("SemanticExecutionHistory failed: %v", err)
	}
	if err := h.Validate(reqCtx, manifest); err != nil {
		t.Fatalf("projected SemanticExecutionHistory failed Validate: %v", err)
	}
	if len(h.Receipts) != 2 || h.TotalReceipts != 3 || h.OmittedReceipts != 1 {
		t.Fatalf("expected 2 scoped receipts (total=3, omitted=1), got len=%d total=%d omitted=%d", len(h.Receipts), h.TotalReceipts, h.OmittedReceipts)
	}
	if h.Receipts[0].ReceiptSequence != 2 || h.Receipts[1].ReceiptSequence != 3 {
		t.Fatalf("expected original 1-based sequences [2, 3], got [%d, %d]", h.Receipts[0].ReceiptSequence, h.Receipts[1].ReceiptSequence)
	}
	if h.Receipts[0].Validation != nil || h.Receipts[0].ValidationSummary == nil {
		t.Fatalf("receipt 0 expected summary-only validation, got val=%v sum=%v", h.Receipts[0].Validation, h.Receipts[0].ValidationSummary)
	}
	if len(h.Receipts[0].ValidationSummary.FailedSourceInputRefs) != 1 || len(h.Receipts[0].ValidationSummary.DiagnosticComparisons) != 1 {
		t.Fatalf("receipt 0 summary dropped refs/comparisons: %+v", h.Receipts[0].ValidationSummary)
	}
	if h.Receipts[1].Validation == nil || h.Receipts[1].ValidationSummary != nil || len(h.Receipts[1].Validation.CheckFailures) != 1 || len(h.Receipts[1].Validation.FailedSourceInputs) != 1 {
		t.Fatalf("latest visible receipt did not retain full validation: %+v", h.Receipts[1])
	}

	// A receipt whose CoverageItemIDs belong to cwi-other is still retained when
	// its targets intersect the visible target scope (e.g., InputReview.Files).
	dSharedTarget, rSharedTarget := mkDispatch(4, "cwi-other", validationObs("shared-target", "review.txt"))
	dSharedTarget.Candidate.StateChange.Operations[0].Operation.TargetRefs = []string{"review.txt"}
	rSharedTarget.TargetRefs = []string{"review.txt"}
	dSharedTarget.OperationExecutions[0].OperationHash = runtimecontract.StableRuntimeOperationHash(dSharedTarget.Candidate.StateChange.Operations[0].Operation)
	dSharedTarget.OperationExecutions[0].OwnerReceiptHash = runtimecontract.StableRuntimeOperationReceiptHash(rSharedTarget)
	scopedManifest := manifest.Clone()
	srcSum := sha256.Sum256([]byte(strings.TrimSpace(items[0].TargetText)))
	proofReq := runtimecontract.RuntimeValidationProofRequirement{
		SchemaVersion:      runtimecontract.RuntimeValidationProofRequirementSchemaCurrent,
		DefinitionRevision: facts.DefinitionRevision,
		CoverageWorkItemID: "cwi-visible",
		SourceScope:        items[0].SourceScope,
		SourceID:           items[0].SourceID,
		SourceTextHash:     "runtime-validation-source-" + hex.EncodeToString(srcSum[:])[:20],
		DeclarationRef:     runtimecontract.CanonicalRuntimeDefinitionEvidenceDeclarationRef(items[0].SourceScope, items[0].SourceID),
		ValidationRecipeID: "recipe-review",
		RequiredCheckRefs:  []string{"check-review"},
	}
	proofReq.Hash = runtimecontract.StableRuntimeValidationProofRequirementHash(proofReq)
	reviewBinding := runtimecontract.RuntimeValidationProofRequirementBinding{
		RequirementHash:    proofReq.Hash,
		DefinitionRevision: facts.DefinitionRevision,
		CoverageWorkItemID: "cwi-visible",
		DeclarationRef:     proofReq.DeclarationRef,
		ValidationRecipeID: "recipe-review",
		RequiredCheckRefs:  []string{"check-review"},
		CheckAttestations: []runtimecontract.RuntimeValidationCheckAttestationBinding{{
			RequiredCheckRef:       "check-review",
			ObservationProtocolRef: "owner/opaque-all-of/v1",
			NativeCheckRef:         "native-check-review",
		}},
	}
	reviewSubject := runtimecontract.RuntimeValidationInputReviewSubject{
		ProtocolRef: runtimecontract.RuntimeValidationInputReviewProtocol,
		Files:       []runtimecontract.RuntimeValidationInputReviewFile{{TargetRef: "review.txt", Content: "body", ContentHash: runtimecontract.RuntimeValidationInputContentHash("body")}},
	}
	reviewSubject.Hash = runtimecontract.StableRuntimeValidationInputReviewSubjectHash(reviewSubject, reviewBinding)
	reviewBinding.InputReview = &reviewSubject
	shellCatalog := runtimecontract.RuntimeOperationAdmissibility{
		PrerequisiteID:       "shell-review",
		OwnerModuleID:        runtimecontract.RuntimeModuleShell,
		OperationKinds:       []string{runtimecontract.RuntimeBlockKindManagedValidationSession},
		ValidationRecipeRefs: []string{"recipe-review"},
		ObservedRevision:     "shell-rev-1",
		ValidationRecipes: []runtimecontract.RuntimeValidationRecipe{{
			ID:                     "recipe-review",
			AdapterRef:             "owner/review",
			Command:                "check",
			InputReviewProtocolRef: runtimecontract.RuntimeValidationInputReviewProtocol,
		}},
		ValidationSurfaces: []runtimecontract.RuntimeValidationSurface{{
			ID:                       "recipe-review",
			OwnerModuleID:            runtimecontract.RuntimeModuleShell,
			OperationKind:            runtimecontract.RuntimeBlockKindManagedValidationSession,
			Readiness:                runtimecontract.RuntimeValidationSurfaceReady,
			InputSchemaHash:          "schema-review",
			InputBindingRef:          "binding-review",
			CheckRefs:                []string{"check-review"},
			EffectScope:              runtimecontract.RuntimeEffectEphemeralSession,
			IdempotencyClass:         runtimecontract.RuntimeOperationIdempotencySafeToReplay,
			ProofApplicability:       runtimecontract.RuntimeValidationProofDirect,
			ProofRequirementBindings: []runtimecontract.RuntimeValidationProofRequirementBinding{reviewBinding},
		}},
	}
	shellCatalog.SnapshotID = runtimecontract.StableRuntimeOperationAdmissibilitySnapshotID(shellCatalog)
	scopedManifest.OwnerCatalogs = append(scopedManifest.OwnerCatalogs, shellCatalog)
	scopedManifest.AllowedOwnerModuleIDs = append(scopedManifest.AllowedOwnerModuleIDs, runtimecontract.RuntimeModuleShell)
	scopedManifest.AllowedOperationKinds = append(scopedManifest.AllowedOperationKinds, runtimecontract.RuntimeBlockKindManagedValidationSession)
	for i := range scopedManifest.ProofObligations {
		if scopedManifest.ProofObligations[i].CoverageWorkItemID == "cwi-visible" {
			scopedManifest.ProofObligations[i].DeclarationRef = proofReq.DeclarationRef
			scopedManifest.ProofObligations[i].ValidationProofRequirement = &proofReq
			break
		}
	}
	scopedManifest.Hash = runtimecontract.StableRuntimeSemanticPlanManifestHash(scopedManifest)
	scopedReqCtx := reqCtx
	scopedReqCtx.CoverageProgress, err = runtimecontract.BuildRuntimeSemanticCoverageProgress(scopedReqCtx, scopedManifest, facts, a.StateRevision)
	if err != nil {
		t.Fatal(err)
	}
	aScoped := a
	aScoped.CompletedDispatches = []runtimecontract.RuntimeDispatchRecord{d1, d2, d3, dSharedTarget}
	aScoped.OperationReceipts = []runtimecontract.RuntimeOperationReceipt{r1, r2, r3, rSharedTarget}
	aScoped.SemanticPlanning.Manifest = &scopedManifest
	hScoped, err := SemanticExecutionHistory(aScoped, scopedReqCtx, scopedManifest)
	if err != nil {
		t.Fatalf("SemanticExecutionHistory target-scope failed: %v", err)
	}
	if err := hScoped.Validate(scopedReqCtx, scopedManifest); err != nil {
		t.Fatalf("target-scoped SemanticExecutionHistory failed Validate: %v", err)
	}
	if hScoped.TotalReceipts != 4 || hScoped.OmittedReceipts != 1 || len(hScoped.Receipts) != 3 {
		t.Fatalf("expected target-overlapping receipt retained: total=%d omitted=%d len=%d", hScoped.TotalReceipts, hScoped.OmittedReceipts, len(hScoped.Receipts))
	}
	if hScoped.Receipts[0].ReceiptSequence != 2 || hScoped.Receipts[1].ReceiptSequence != 3 || hScoped.Receipts[2].ReceiptSequence != 4 {
		t.Fatalf("expected sequences [2,3,4], got [%d,%d,%d]", hScoped.Receipts[0].ReceiptSequence, hScoped.Receipts[1].ReceiptSequence, hScoped.Receipts[2].ReceiptSequence)
	}

	// FailureInputReview excludes ExecutionHistory cleanly.
	_, firCoord, firEv, _ := runtimeFailureInputReviewFixture(t, false, true)
	firRes, err := firCoord.commitEvidence(context.Background(), firEv)
	if err != nil {
		t.Fatal(err)
	}
	firManifest, err := CompileRuntimeSemanticManifest(firRes.Aggregate)
	if err != nil {
		t.Fatal(err)
	}
	firRes.Aggregate.SemanticPlanning.Manifest = &firManifest
	firReqCtx := runtimecontract.RuntimeSemanticPlanRequestContext{
		WorkspaceID:              firRes.Aggregate.Facts.WorkspaceID,
		RunID:                    firRes.Aggregate.Facts.RunID,
		Definition:               firRes.Aggregate.Definition,
		DefinitionSeed:           firRes.Aggregate.Facts.DefinitionSeed,
		Activation:               firRes.Aggregate.Facts.Activation,
		PlanStep:                 runtimecontract.RuntimeSemanticPlanStepProofBatch,
		BatchID:                  "batch-fir",
		BatchCoverageWorkItemIDs: []common.CoverageWorkItemID{firManifest.FailureInputReview.Feedback.CoverageWorkItemID},
	}
	firReqCtx.CoverageProgress, err = runtimecontract.BuildRuntimeSemanticCoverageProgress(firReqCtx, firManifest, firRes.Aggregate.Facts, firRes.Aggregate.StateRevision)
	if err != nil {
		t.Fatal(err)
	}
	firH, err := SemanticExecutionHistory(firRes.Aggregate, firReqCtx, firManifest)
	if err != nil || !reflect.DeepEqual(firH, runtimecontract.RuntimeSemanticExecutionHistory{}) {
		t.Fatalf("expected zero ExecutionHistory for FailureInputReview, got %+v err=%v", firH, err)
	}

	// 16 rejected validation receipts with multi-KiB FailureLocations stay well under 64 KiB
	// because superseded receipts omit FailureLocations while latest keeps full locations.
	dispatches16 := make([]runtimecontract.RuntimeDispatchRecord, 0, 16)
	receipts16 := make([]runtimecontract.RuntimeOperationReceipt, 0, 16)
	longMsg := strings.Repeat("metric=0 ", 50) // ~450B per location * 12 = ~5.4 KiB per receipt (>86 KiB across 16 if uncompacted)
	var locations12 []runtimecontract.RuntimeValidationFailureLocation
	for locLine := 1; locLine <= 12; locLine++ {
		locations12 = append(locations12, runtimecontract.RuntimeValidationFailureLocation{TargetRef: "target.go", Line: locLine, Message: longMsg})
	}
	for seq := 1; seq <= 16; seq++ {
		d, r := mkDispatch(seq, "cwi-visible", validationObs(fmt.Sprintf("s%02d", seq), "target.go"))
		d.ID = fmt.Sprintf("dispatch-%02d", seq)
		r.ExecutionKey = fmt.Sprintf("exec-%02d", seq)
		r.Feedback = &runtimecontract.RuntimeFeedback{
			Domain: runtimecontract.RuntimeFeedbackDomainOperation, StableCategory: runtimecontract.RuntimeFeedbackCategorySemanticRejection,
			WorkspaceID: facts.WorkspaceID, RunID: facts.RunID, DispatchID: d.ID,
			OriginalDiagnostic: &runtimecontract.RuntimeOriginalDiagnostic{
				SchemaVersion: runtimecontract.RuntimeOriginalDiagnosticSchemaCurrent, OwnerModuleID: runtimecontract.RuntimeModuleFile,
				OperationID: r.OperationID, OriginalClass: "execution_failure", OriginalCode: "validation_failed", OriginalMessage: "validation failed", Signature: "sig",
				ValidationDiagnostic: &runtimecontract.ValidationFailureDiagnostic{
					Class: runtimecontract.ValidationDiagnosticTestFailed, OwnerCode: "validation_failed",
					FailureLocations: locations12,
				},
			},
		}
		d.OperationExecutions[0].ExecutionKey = r.ExecutionKey
		d.OperationExecutions[0].OwnerReceiptRef = "runtime-receipt/" + r.ExecutionKey
		d.OperationExecutions[0].OwnerReceiptHash = runtimecontract.StableRuntimeOperationReceiptHash(r)
		dispatches16 = append(dispatches16, d)
		receipts16 = append(receipts16, r)
	}
	a16 := a
	a16.CompletedDispatches = dispatches16
	a16.OperationReceipts = receipts16
	h16, err := SemanticExecutionHistory(a16, reqCtx, manifest)
	if err != nil {
		t.Fatalf("16 rejected validation receipts exceeded 64 KiB cap or failed: %v", err)
	}
	for i := 0; i < 15; i++ {
		if h16.Receipts[i].Diagnostic == nil || h16.Receipts[i].Diagnostic.ValidationDiagnostic == nil ||
			len(h16.Receipts[i].Diagnostic.ValidationDiagnostic.FailureLocations) != 0 {
			t.Fatalf("superseded receipt %d retained FailureLocations: %+v", i, h16.Receipts[i].Diagnostic)
		}
	}
	if h16.Receipts[15].Diagnostic == nil || h16.Receipts[15].Diagnostic.ValidationDiagnostic == nil ||
		len(h16.Receipts[15].Diagnostic.ValidationDiagnostic.FailureLocations) != 12 {
		t.Fatalf("latest receipt lost full FailureLocations: %+v", h16.Receipts[15].Diagnostic)
	}
	encoded16, _ := json.Marshal(h16)
	if len(encoded16) >= runtimecontract.RuntimeSemanticExecutionHistoryMaxBytes {
		t.Fatalf("16-receipt history still exceeded limit: %d", len(encoded16))
	}
}
