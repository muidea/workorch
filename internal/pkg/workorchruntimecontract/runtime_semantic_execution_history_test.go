package workorchruntimecontract

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/muidea/workorch/internal/pkg/common"
)

func TestSemanticExecutionHistoryScopeCapacityAndDetachedClone(t *testing.T) {
	c, m, facts := semanticProgressFixture()
	var err error
	c.CoverageProgress, err = BuildRuntimeSemanticCoverageProgress(c, m, facts, 9)
	if err != nil {
		t.Fatal(err)
	}
	var receipts []RuntimeSemanticReceiptObservation
	for i := 2; i <= 17; i++ {
		receipts = append(receipts, RuntimeSemanticReceiptObservation{
			ReceiptSequence: i, DispatchID: fmt.Sprint("dispatch-", i), OperationID: fmt.Sprint("op-", i), OperationKind: StepKindFileWrite, OwnerModuleID: RuntimeModuleFile,
			ReceiptRef: fmt.Sprint("runtime-receipt/execution-", i), ReceiptHash: fmt.Sprint("hash-", i), Fence: 1,
			BoundCoverageWorkItemIDs: []common.CoverageWorkItemID{"done"}, ObservedState: RuntimeOperationOutcomeAccepted, ObservedEffectScope: RuntimeEffectWorkspaceDurable,
			Changed: true, TargetRefs: []string{"source.txt"}, AfterHash: "after", ExpectedEffectScope: RuntimeEffectWorkspaceDurable, RequestedTargetRefs: []string{"source.txt"},
			ValidationSummary: ProjectRuntimeSemanticValidationReceiptSummary(&RuntimeValidationObservation{RecipeID: "recipe", PassedChecks: []string{"check"}, OutputPreview: "RAW_NOT_FOR_PROVIDER"}),
		})
	}
	h, err := BuildRuntimeSemanticExecutionHistory(c, m, 17, receipts)
	if err != nil {
		t.Fatal(err)
	}
	if h.OmittedReceipts != 1 || h.Receipts[0].BoundCoverageWorkItemIDs[0] != "done" {
		t.Fatal("history lost completed CWI outside current manifest")
	}
	encoded, err := json.Marshal(h)
	if err != nil || strings.Contains(string(encoded), "RAW_NOT_FOR_PROVIDER") {
		t.Fatal("history leaked raw validation")
	}
	var restored RuntimeSemanticExecutionHistory
	if err := json.Unmarshal(encoded, &restored); err != nil || restored.Validate(c, m) != nil || !reflect.DeepEqual(restored, h) {
		t.Fatal("same-version reload changed history")
	}
	cloned := h.Clone()
	cloned.Receipts[0].TargetRefs[0] = "other"
	cloned.Receipts[0].RequestedTargetRefs[0] = "other"
	cloned.Receipts[0].BoundCoverageWorkItemIDs[0] = "other"
	cloned.Receipts[0].ValidationSummary.PassedChecks[0] = "other"
	if h.Receipts[0].RequestedTargetRefs[0] != "source.txt" || h.Receipts[0].TargetRefs[0] != "source.txt" || h.Receipts[0].BoundCoverageWorkItemIDs[0] != "done" || h.Receipts[0].ValidationSummary.PassedChecks[0] != "check" {
		t.Fatal("clone aliases owner observations")
	}
	for name, mutate := range map[string]func(*RuntimeSemanticExecutionHistory){
		"scope":    func(v *RuntimeSemanticExecutionHistory) { v.RunID = "foreign" },
		"revision": func(v *RuntimeSemanticExecutionHistory) { v.SourceStateRevision++ },
		"count":    func(v *RuntimeSemanticExecutionHistory) { v.OmittedReceipts = 0 },
		"zero-seq": func(v *RuntimeSemanticExecutionHistory) { v.Receipts[0].ReceiptSequence = 0 },
		"high-seq": func(v *RuntimeSemanticExecutionHistory) {
			v.Receipts[len(v.Receipts)-1].ReceiptSequence = v.TotalReceipts + 1
		},
		"reorder":   func(v *RuntimeSemanticExecutionHistory) { v.Receipts[0], v.Receipts[1] = v.Receipts[1], v.Receipts[0] },
		"duplicate": func(v *RuntimeSemanticExecutionHistory) { v.Receipts[1].ReceiptRef = v.Receipts[0].ReceiptRef },
		"owner":     func(v *RuntimeSemanticExecutionHistory) { v.Receipts[0].OwnerModuleID = RuntimeModuleShell },
		"CWI": func(v *RuntimeSemanticExecutionHistory) {
			v.Receipts[0].BoundCoverageWorkItemIDs = []common.CoverageWorkItemID{"foreign"}
		},
		"outcome":                 func(v *RuntimeSemanticExecutionHistory) { v.Receipts[0].ObservedState = "complete" },
		"missing expected effect": func(v *RuntimeSemanticExecutionHistory) { v.Receipts[0].ExpectedEffectScope = "" },
		"capacity": func(v *RuntimeSemanticExecutionHistory) {
			v.Receipts[0].AfterHash = strings.Repeat("x", RuntimeSemanticExecutionHistoryMaxBytes)
		},
	} {
		t.Run(name, func(t *testing.T) {
			changed := h.Clone()
			mutate(&changed)
			changed.Hash = StableRuntimeSemanticExecutionHistoryHash(changed)
			if changed.Validate(c, m) == nil {
				t.Fatal("invalid self-consistent transport accepted")
			}
		})
	}
	if _, err := BuildRuntimeSemanticExecutionHistory(c, m, 0, nil); err != nil {
		t.Fatal(err)
	}
	if (RuntimeSemanticExecutionHistory{}).Validate(c, m) == nil {
		t.Fatal("missing observation defaulted to no execution")
	}
}

func TestSemanticExecutionHistoryVisibleLatestValidationAndSummaryBoundaries(t *testing.T) {
	c, m, facts := semanticProgressFixture()
	var err error
	c.CoverageProgress, err = BuildRuntimeSemanticCoverageProgress(c, m, facts, 9)
	if err != nil {
		t.Fatal(err)
	}
	failedObs := func(tag string) *RuntimeValidationObservation {
		obs := diagnosticExecutionFixture()
		obs.RecipeID = "recipe"
		obs.ExecutedChecks = []string{"check-fail"}
		obs.FailedChecks = []string{"check-fail"}
		obs.FailureDetailProtocolRef = ""
		bodyA := strings.Repeat("source-a-"+tag+"\n", 4)
		bodyB := strings.Repeat("source-b-"+tag+"\n", 4)
		hashA := RuntimeValidationInputContentHash(bodyA)
		hashB := RuntimeValidationInputContentHash(bodyB)
		assertion := "expected equality for " + tag
		digest := sha256.Sum256([]byte(assertion))
		obs.CheckFailures = []RuntimeValidationCheckFailure{{
			CheckRef:       obs.FailedChecks[0],
			DiagnosticHash: hex.EncodeToString(digest[:]),
			AssertionText:  assertion,
		}}
		obs.ExecutionConjunction.Stages[0].FailedSourceRefs = []string{"source-1", "source-2"}
		obs.ExecutionConjunction.Stages[1].DiagnosticSourceRef = "source-1"
		obs.ExecutionConjunction.NativeSources = []RuntimeValidationDiagnosticSource{
			{SourceRef: "source-1", NativeCaseRef: "case-a-" + tag, InputTargetRef: "a.txt", InputContentHash: hashA},
			{SourceRef: "source-2", NativeCaseRef: "case-b-" + tag, InputTargetRef: "b.txt", InputContentHash: hashB},
		}
		obs.ExecutionConjunction.FailedSourceInputs = []RuntimeValidationInputReviewFile{
			{TargetRef: "a.txt", Content: bodyA, ContentHash: hashA},
			{TargetRef: "b.txt", Content: bodyB, ContentHash: hashB},
		}
		obs.OutputPreview = "RAW_NOT_FOR_PROVIDER"
		return &obs
	}
	mkReceipt := func(seq int, cwi common.CoverageWorkItemID, obs *RuntimeValidationObservation, full bool) RuntimeSemanticReceiptObservation {
		r := RuntimeSemanticReceiptObservation{
			ReceiptSequence: seq, DispatchID: fmt.Sprint("dispatch-", seq), OperationID: fmt.Sprint("op-", seq), OperationKind: StepKindFileWrite, OwnerModuleID: RuntimeModuleFile,
			ReceiptRef: fmt.Sprint("runtime-receipt/execution-", seq), ReceiptHash: fmt.Sprint("hash-", seq), Fence: 1,
			BoundCoverageWorkItemIDs: []common.CoverageWorkItemID{cwi}, ObservedState: RuntimeOperationOutcomeRejected, ObservedEffectScope: RuntimeEffectNone,
			ExpectedEffectScope: RuntimeEffectWorkspaceDurable, RequestedTargetRefs: []string{"a.txt"},
		}
		if full {
			r.Validation = ProjectRuntimeValidationExecutionFeedback(obs)
		} else {
			r.ValidationSummary = ProjectRuntimeSemanticValidationReceiptSummary(obs)
		}
		return r
	}
	receipts := []RuntimeSemanticReceiptObservation{
		mkReceipt(1, "done", failedObs("done"), false),
		mkReceipt(2, "current", failedObs("superseded"), false),
		mkReceipt(3, "current", failedObs("latest"), true),
	}
	h, err := BuildRuntimeSemanticExecutionHistory(c, m, 3, receipts)
	if err != nil {
		t.Fatal(err)
	}
	if h.Receipts[0].Validation != nil || h.Receipts[0].ValidationSummary == nil ||
		h.Receipts[1].Validation != nil || h.Receipts[1].ValidationSummary == nil ||
		h.Receipts[2].Validation == nil || h.Receipts[2].ValidationSummary != nil {
		t.Fatalf("unexpected validation/summary assignment: %+v", h.Receipts)
	}
	if !reflect.DeepEqual(h.Receipts[1].ValidationSummary.FailedSourceInputRefs, []string{"a.txt", "b.txt"}) ||
		len(h.Receipts[1].ValidationSummary.DiagnosticComparisons) != 1 {
		t.Fatalf("summary lost refs or comparisons: %+v", h.Receipts[1].ValidationSummary)
	}
	encoded, err := json.Marshal(h)
	if err != nil {
		t.Fatal(err)
	}
	text := string(encoded)
	if strings.Contains(text, "expected equality for superseded") || strings.Contains(text, "source-a-superseded") || !strings.Contains(text, "expected equality for latest") {
		t.Fatalf("history retained superseded failure body or dropped latest failure body: %s", text)
	}
	cloned := h.Clone()
	cloned.Receipts[1].ValidationSummary.FailedSourceInputRefs[0] = "tampered.txt"
	if h.Receipts[1].ValidationSummary.FailedSourceInputRefs[0] != "a.txt" {
		t.Fatal("Clone aliased ValidationSummary.FailedSourceInputRefs")
	}

	for name, mutate := range map[string]func(*RuntimeSemanticExecutionHistory){
		"both validation and summary": func(v *RuntimeSemanticExecutionHistory) {
			v.Receipts[2].ValidationSummary = ProjectRuntimeSemanticValidationReceiptSummary(failedObs("latest"))
		},
		"out-of-scope full validation": func(v *RuntimeSemanticExecutionHistory) {
			v.Receipts[0].ValidationSummary = nil
			v.Receipts[0].Validation = ProjectRuntimeValidationExecutionFeedback(failedObs("done"))
		},
		"superseded full validation": func(v *RuntimeSemanticExecutionHistory) {
			v.Receipts[1].ValidationSummary = nil
			v.Receipts[1].Validation = ProjectRuntimeValidationExecutionFeedback(failedObs("superseded"))
		},
		"latest summary only": func(v *RuntimeSemanticExecutionHistory) {
			v.Receipts[2].Validation = nil
			v.Receipts[2].ValidationSummary = ProjectRuntimeSemanticValidationReceiptSummary(failedObs("latest"))
		},
		"non-canonical unsorted refs": func(v *RuntimeSemanticExecutionHistory) {
			v.Receipts[1].ValidationSummary.FailedSourceInputRefs = []string{"b.txt", "a.txt"}
		},
		"non-canonical passed check alongside failed": func(v *RuntimeSemanticExecutionHistory) {
			v.Receipts[1].ValidationSummary.PassedChecks = []string{"not-in-failed"}
		},
		"omitted source input not marked incomplete": func(v *RuntimeSemanticExecutionHistory) {
			v.Receipts[1].ValidationSummary.SourceInputFailure = "too_many_files"
			v.Receipts[1].ValidationSummary.FailedSourceInputRefs = nil
			v.Receipts[1].ValidationSummary.FailureDetailsIncomplete = false
		},
	} {
		t.Run(name, func(t *testing.T) {
			bad := h.Clone()
			mutate(&bad)
			bad.Hash = StableRuntimeSemanticExecutionHistoryHash(bad)
			if bad.Validate(c, m) == nil {
				t.Fatalf("accepted invalid history case %q", name)
			}
		})
	}

	purposeCtx := c
	purposeCtx.PlanStep = RuntimeSemanticPlanStepCoverageOrder
	purposeCtx.BatchID = ""
	purposeCtx.BatchCoverageWorkItemIDs = nil
	purposeManifest := m.Clone()
	purposeManifest.ProofObligations = []RuntimeSemanticProofObligation{{
		CoverageWorkItemID: "current",
		ImplementationWork: &RuntimeSemanticImplementationWork{PurposeChoiceOnly: true},
	}}
	purposeCtx.CoverageProgress, err = BuildRuntimeSemanticCoverageProgress(purposeCtx, purposeManifest, facts, 9)
	if err != nil {
		t.Fatal(err)
	}
	purposeReceipts := []RuntimeSemanticReceiptObservation{
		mkReceipt(1, "remaining", failedObs("unselected"), false),
		mkReceipt(2, "current", failedObs("chosen"), true),
	}
	ph, err := BuildRuntimeSemanticExecutionHistory(purposeCtx, purposeManifest, 2, purposeReceipts)
	if err != nil || ph.Validate(purposeCtx, purposeManifest) != nil {
		t.Fatalf("purpose choice visible CWI validation failed: %v", err)
	}

	// FailureInputReview excludes ExecutionHistory (returns zero and rejects injected history).
	firManifest := m.Clone()
	firManifest.FailureInputReview = &RuntimeValidationFailureInputReview{SubjectHash: "subj-1"}
	if RuntimeSemanticExecutionHistoryApplicable(c, firManifest) {
		t.Fatal("FailureInputReview must not be applicable to ExecutionHistory")
	}
	firH, err := BuildRuntimeSemanticExecutionHistory(c, firManifest, 0, nil)
	if err != nil || !reflect.DeepEqual(firH, RuntimeSemanticExecutionHistory{}) {
		t.Fatalf("expected zero history for FailureInputReview, got %+v err=%v", firH, err)
	}
	if h.Validate(c, firManifest) == nil {
		t.Fatal("FailureInputReview accepted non-empty ExecutionHistory")
	}

	// Superseded validation receipt retaining FailureLocations must be rejected.
	withLocs := h.Clone()
	withLocs.Receipts[1].Diagnostic = &RuntimeSemanticExecutionDiagnostic{
		FeedbackHash: "fb-1", OwnerModuleID: RuntimeModuleFile,
		OriginalClass: "execution_failure", OriginalCode: "test_failed", Signature: "sig-1", SummaryOnly: true,
		ValidationDiagnostic: &RuntimeValidationDiagnosticFeedback{
			Class: ValidationDiagnosticTestFailed, OwnerCode: "test_failed", CommandKind: "go", ReportedExitCode: 1,
			FailureLocations: []RuntimeValidationFailureLocation{{TargetRef: "a.go", Line: 10, Message: "multi-kb output"}},
		},
	}
	withLocs.Hash = StableRuntimeSemanticExecutionHistoryHash(withLocs)
	if withLocs.Validate(c, m) == nil {
		t.Fatal("superseded validation receipt with raw FailureLocations was accepted")
	}
}
