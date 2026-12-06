package workorchruntimecontract

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"reflect"
	"testing"
	"time"
)

func validationExecutionConjunctionFixture() (RuntimeValidationObservation, RuntimeValidationCheckAttestationBinding) {
	digest := sha256.Sum256(nil)
	empty := RuntimeValidationOutputIdentity{SHA256: hex.EncodeToString(digest[:]), Complete: true}
	source := StableRuntimeValidationExecutionStagesHash([]RuntimeValidationExecutionStageIdentity{{ID: "source", Scope: "owner-scope"}})
	identities := []RuntimeValidationExecutionStageIdentity{{ID: "owner-first", Scope: "complete-project", RequireTests: true}, {ID: "owner-second", Scope: "exact-reviewed-input", RequireTests: true, RequireBehavior: true}}
	conjunction := RuntimeValidationExecutionConjunction{ProtocolRef: "owner/opaque-all-of/v1", RequiredStagesHash: StableRuntimeValidationExecutionStagesHash(identities), BehaviorTargetRefs: []string{"implementation"}, Complete: true}
	for index, identity := range identities {
		start := time.Date(2026, 10, 11, 0, 0, index*2, 0, time.UTC)
		conjunction.Stages = append(conjunction.Stages, RuntimeValidationExecutionStage{Identity: identity, Argv: []string{"owner-tool", "exact-arg"}, StartedAt: start.Format(time.RFC3339Nano), FinishedAt: start.Add(time.Second).Format(time.RFC3339Nano), Started: true, TerminalComplete: true, Stdout: empty, Stderr: empty, SourceBefore: source, SourceAfter: source, Tests: 1, PassedTests: 1})
	}
	observation := RuntimeValidationObservation{RecipeID: "recipe", ObservationProtocolRef: conjunction.ProtocolRef, ExecutedChecks: []string{"native"}, PassedChecks: []string{"native"}, ExecutionConjunction: &conjunction}
	binding := RuntimeValidationCheckAttestationBinding{RequiredCheckRef: "required", NativeCheckRef: "native", ObservationProtocolRef: conjunction.ProtocolRef, ExecutionStagesHash: conjunction.RequiredStagesHash}
	return observation, binding
}

func TestRuntimeValidationExecutionConjunctionRequiresExactCompleteOwnerFacts(t *testing.T) {
	observation, binding := validationExecutionConjunctionFixture()
	if observation.ValidateFailureDetails() != nil || binding.Validate() != nil || !RuntimeValidationAttestationPassed(observation, binding) {
		t.Fatal("完整中立 owner 合取事实未接受")
	}
	for _, scenario := range []string{"missing", "incomplete", "missing-stage", "reordered", "wrong-scope", "unstarted", "timeout", "cleanup", "known-failure", "nonzero", "unfinished", "source-change", "cross-source", "zero-tests", "partial-tests", "test-requirement-downgrade", "behavior-requirement-downgrade", "output-incomplete", "bad-output-hash", "missing-behavior", "wrong-protocol", "wrong-stages-hash", "raw-ref", "over-bound", "overlap"} {
		t.Run(scenario, func(t *testing.T) {
			changed := observation.Clone()
			c := changed.ExecutionConjunction
			switch scenario {
			case "missing":
				changed.ExecutionConjunction = nil
			case "incomplete":
				c.Complete = false
			case "missing-stage":
				c.Stages = c.Stages[:1]
			case "reordered":
				c.Stages[0], c.Stages[1] = c.Stages[1], c.Stages[0]
			case "wrong-scope":
				c.Stages[1].Identity.Scope = "subset"
			case "unstarted":
				c.Stages[1].Started = false
			case "timeout":
				c.Stages[1].TimedOut = true
			case "cleanup":
				c.Stages[1].CleanupFailed = true
			case "known-failure":
				c.Stages[1].KnownFailure = true
			case "nonzero":
				c.Stages[1].ExitCode = 1
			case "unfinished":
				c.Stages[1].TerminalComplete = false
			case "source-change":
				c.Stages[1].SourceAfter = StableRuntimeValidationExecutionStagesHash(nil)
			case "cross-source":
				c.Stages[1].SourceBefore, c.Stages[1].SourceAfter = StableRuntimeValidationExecutionStagesHash(nil), StableRuntimeValidationExecutionStagesHash(nil)
			case "zero-tests":
				c.Stages[1].Tests, c.Stages[1].PassedTests = 0, 0
			case "partial-tests":
				c.Stages[1].Tests++
			case "test-requirement-downgrade":
				c.Stages[1].Identity.RequireTests = false
			case "behavior-requirement-downgrade":
				c.Stages[1].Identity.RequireBehavior = false
			case "output-incomplete":
				c.Stages[1].Stdout.Complete, c.Stages[1].Stdout.OmittedReason = false, "capacity"
			case "bad-output-hash":
				c.Stages[1].Stdout.SHA256 = "self-declared"
			case "missing-behavior":
				c.BehaviorTargetRefs = nil
			case "wrong-protocol":
				c.ProtocolRef = "other"
			case "wrong-stages-hash":
				c.RequiredStagesHash = StableRuntimeValidationExecutionStagesHash(nil)
			case "raw-ref":
				c.Stages[1].Identity.ID = " raw "
			case "over-bound":
				for len(c.Stages) <= RuntimeValidationExecutionMaxStages {
					c.Stages = append(c.Stages, c.Stages[0])
				}
			case "overlap":
				c.Stages[1].StartedAt = c.Stages[0].StartedAt
			}
			if RuntimeValidationAttestationPassed(changed, binding) {
				t.Fatal("不完整或漂移合取仍通过准确 native mapping")
			}
			if changed.ExecutionConjunction != nil && !reflect.DeepEqual(changed.ExecutionConjunction, changed.Normalized().ExecutionConjunction) {
				t.Fatal("normalization 清洗非法原始 owner 合取事实")
			}
		})
	}
	legacy := binding
	legacy.ExecutionStagesHash = ""
	ordinary := observation.Clone()
	ordinary.ExecutionConjunction = nil
	if !RuntimeValidationAttestationPassed(ordinary, legacy) || RuntimeValidationAttestationPassed(ordinary, binding) {
		t.Fatal("旧 seal 被隐式提升或新 seal 缺合取被接受")
	}
	// Even when RequireTests is false, any executed tests must still have PassedTests == Tests.
	optionalZeroTests, optionalZeroBinding := validationExecutionConjunctionFixture()
	optionalZeroTests.ExecutionConjunction.Stages[0].Identity.RequireTests = false
	identitiesZero := []RuntimeValidationExecutionStageIdentity{
		optionalZeroTests.ExecutionConjunction.Stages[0].Identity,
		optionalZeroTests.ExecutionConjunction.Stages[1].Identity,
	}
	optionalZeroTests.ExecutionConjunction.RequiredStagesHash = StableRuntimeValidationExecutionStagesHash(identitiesZero)
	optionalZeroBinding.ExecutionStagesHash = optionalZeroTests.ExecutionConjunction.RequiredStagesHash
	optionalZeroTests.ExecutionConjunction.Stages[0].Tests, optionalZeroTests.ExecutionConjunction.Stages[0].PassedTests = 0, 0
	if !RuntimeValidationAttestationPassed(optionalZeroTests, optionalZeroBinding) {
		t.Fatal("RequireTests=false with 0 tests should pass when stage succeeds cleanly")
	}
	partialNonRequired := optionalZeroTests.Clone()
	partialNonRequired.ExecutionConjunction.Stages[0].Tests, partialNonRequired.ExecutionConjunction.Stages[0].PassedTests = 2, 1
	if RuntimeValidationAttestationPassed(partialNonRequired, optionalZeroBinding) {
		t.Fatal("RequireTests=false with PassedTests != Tests must fail closed")
	}
}

func TestRuntimeValidationExecutionConjunctionBindsReceiptFactAndClone(t *testing.T) {
	observation, _ := validationExecutionConjunctionFixture()
	receipt := runtimeOperationReceiptLineageFixture("exec/ws/run/dispatch/op-1", 1, "op-1")
	receipt.Evidence.Validation = &observation
	fact := EvidenceFact{ID: "evidence", Validation: &observation}
	originalReceipt, originalFact := StableRuntimeOperationReceiptHash(receipt), StableRuntimeEvidenceFactHash(fact)
	for _, scenario := range []string{"argv", "source", "output", "scope", "complete", "tests", "time", "behavior", "requirements"} {
		changed := observation.Clone()
		c := changed.ExecutionConjunction
		switch scenario {
		case "argv":
			c.Stages[1].Argv[1] = "other"
		case "source":
			c.Stages[1].SourceAfter = StableRuntimeValidationExecutionStagesHash(nil)
		case "output":
			c.Stages[1].Stdout.Bytes++
		case "scope":
			c.Stages[1].Identity.Scope = "other"
		case "complete":
			c.Complete = false
		case "tests":
			c.Stages[1].Tests++
		case "time":
			c.Stages[1].FinishedAt = c.Stages[1].StartedAt
		case "behavior":
			c.BehaviorTargetRefs[0] = "other"
		case "requirements":
			c.RequiredStagesHash = StableRuntimeValidationExecutionStagesHash(nil)
		}
		changedReceipt, changedFact := receipt.Clone(), fact
		changedReceipt.Evidence.Validation, changedFact.Validation = &changed, &changed
		if StableRuntimeOperationReceiptHash(changedReceipt) == originalReceipt || StableRuntimeEvidenceFactHash(changedFact) == originalFact {
			t.Fatalf("receipt/fact hash 未绑定完整合取正文：%s", scenario)
		}
	}
	body, err := json.Marshal(receipt)
	if err != nil {
		t.Fatal(err)
	}
	var reloaded RuntimeOperationReceipt
	if err := json.Unmarshal(body, &reloaded); err != nil || reloaded.Validate() != nil || StableRuntimeOperationReceiptHash(reloaded) != originalReceipt {
		t.Fatalf("receipt 重载丢失完整执行合取：%v", err)
	}
	for _, copy := range []RuntimeOperationReceipt{receipt.Clone(), receipt.Normalized(), genCloneRuntimeOperationReceipt(receipt), reloaded} {
		copy.Evidence.Validation.ExecutionConjunction.Stages[0].Argv[0] = "caller"
		copy.Evidence.Validation.ExecutionConjunction.BehaviorTargetRefs[0] = "caller"
		if observation.ExecutionConjunction.Stages[0].Argv[0] != "owner-tool" || observation.ExecutionConjunction.BehaviorTargetRefs[0] != "implementation" {
			t.Fatal("返回副本共享执行事实")
		}
	}
}

func diagnosticExecutionFixture() RuntimeValidationObservation {
	observation, _ := validationExecutionConjunctionFixture()
	c := observation.ExecutionConjunction
	c.Complete = false
	observation.PassedChecks = nil
	for index := range c.Stages {
		stage := &c.Stages[index]
		stage.ExitCode, stage.KnownFailure, stage.PassedTests = 1, true, 0
		stage.Stdout.Storage = &RuntimeValidationOutputStorage{Reference: "owner-output"}
		stage.Stderr.Storage = &RuntimeValidationOutputStorage{Reference: "owner-error"}
	}
	c.Stages[0].FailedSourceRefs = []string{"source-1"}
	c.Stages[1].DiagnosticSourceRef = "source-1"
	c.Stages[1].DiagnosticReproduction = ValidationReproductionExact
	c.Stages[1].DiagnosticOriginStageID = c.Stages[0].Identity.ID
	c.Stages[1].DiagnosticIsolationRef = "copy-one"
	c.Stages[1].BehaviorTargetRefs = []string{"implementation"}
	return observation
}

func TestRuntimeValidationExecutionDiagnosticFactsRemainRejectedAndExact(t *testing.T) {
	original := diagnosticExecutionFixture()
	if err := original.ValidateFailureDetails(); err != nil {
		t.Fatal(err)
	}
	for _, scenario := range []string{"credit", "source-missing", "behavior-missing", "unstarted", "pass", "unknown", "timeout", "cleanup", "unfinished", "raw-incomplete", "source-drift", "time-invalid", "time-reversed", "time-overlap", "orphan", "duplicate-source", "noncanonical-behavior"} {
		t.Run(scenario, func(t *testing.T) {
			changed := original.Clone()
			c, stage := changed.ExecutionConjunction, &changed.ExecutionConjunction.Stages[1]
			switch scenario {
			case "credit":
				c.Complete = true
			case "source-missing":
				stage.DiagnosticSourceRef = ""
			case "behavior-missing":
				stage.BehaviorTargetRefs = nil
			case "unstarted":
				stage.Started = false
			case "pass":
				stage.ExitCode = 0
			case "unknown":
				stage.KnownFailure = false
			case "timeout":
				stage.TimedOut = true
			case "cleanup":
				stage.CleanupFailed = true
			case "unfinished":
				stage.TerminalComplete = false
			case "raw-incomplete":
				stage.Stdout.Complete, stage.Stdout.OmittedReason = false, "capacity"
			case "source-drift":
				stage.SourceBefore, stage.SourceAfter = StableRuntimeValidationExecutionStagesHash(nil), StableRuntimeValidationExecutionStagesHash(nil)
			case "time-invalid":
				stage.StartedAt = "unknown"
			case "time-reversed":
				stage.FinishedAt = c.Stages[0].StartedAt
			case "time-overlap":
				stage.StartedAt = c.Stages[0].StartedAt
			case "orphan":
				c.Stages = c.Stages[1:]
			case "duplicate-source":
				duplicate := *stage
				duplicate.Identity.ID = "another-stage"
				duplicate.StartedAt, duplicate.FinishedAt = stage.FinishedAt, stage.FinishedAt
				c.Stages = append(c.Stages, duplicate)
			case "noncanonical-behavior":
				stage.BehaviorTargetRefs = []string{"implementation", "implementation"}
			}
			if err := changed.ValidateFailureDetails(); err == nil {
				t.Fatal("incomplete or forged source-specific diagnostic admitted")
			}
			if !reflect.DeepEqual(changed, changed.Normalized()) {
				t.Fatal("invalid original diagnostic was normalized away")
			}
		})
	}
	history := original.Clone()
	history.ExecutionConjunction.Stages[1].Stdout.Storage = &RuntimeValidationOutputStorage{OmittedReason: "storage unavailable"}
	if err := history.ValidateFailureDetails(); err != nil {
		t.Fatal("publication failure erased actual rejected source history", err)
	}
	// Storage completeness is enforced independently by the original-binding
	// failure-authority consumer, never inferred from this historical shape.
	// The new gate is opt-in on source-specific facts; ordinary rejected stage
	// history remains preservable even when its timestamps are incomplete.
	legacy := original.Clone()
	legacy.ExecutionConjunction.Stages[1].DiagnosticSourceRef = ""
	legacy.ExecutionConjunction.Stages[1].BehaviorTargetRefs = nil
	legacy.ExecutionConjunction.Stages[1].StartedAt = ""
	legacy.ExecutionConjunction.Stages[1].DiagnosticReproduction = ""
	legacy.ExecutionConjunction.Stages[1].DiagnosticOriginStageID = ""
	legacy.ExecutionConjunction.Stages[1].DiagnosticIsolationRef = ""
	if err := legacy.ValidateFailureDetails(); err != nil {
		t.Fatal(err)
	}
}

func TestRuntimeValidationExecutionDiagnosticHashCloneAndReload(t *testing.T) {
	original := diagnosticExecutionFixture()
	receipt := runtimeOperationReceiptLineageFixture("exec/ws/run/dispatch/op-1", 1, "op-1")
	receipt.Evidence.Validation = &original
	fact := EvidenceFact{ID: "evidence", Validation: &original}
	for _, mutate := range []func(*RuntimeValidationExecutionStage){
		func(s *RuntimeValidationExecutionStage) { s.DiagnosticSourceRef = "other-source" },
		func(s *RuntimeValidationExecutionStage) { s.DiagnosticIsolationRef = "other-copy" },
		func(s *RuntimeValidationExecutionStage) { s.DiagnosticOriginStageID = "other-original" },
		func(s *RuntimeValidationExecutionStage) { s.BehaviorTargetRefs[0] = "other-target" },
	} {
		changed := original.Clone()
		mutate(&changed.ExecutionConjunction.Stages[1])
		otherReceipt, otherFact := receipt.Clone(), fact
		otherReceipt.Evidence.Validation, otherFact.Validation = &changed, &changed
		if StableRuntimeOperationReceiptHash(otherReceipt) == StableRuntimeOperationReceiptHash(receipt) || StableRuntimeEvidenceFactHash(otherFact) == StableRuntimeEvidenceFactHash(fact) {
			t.Fatal("source-specific fact missing from identity")
		}
	}
	body, err := json.Marshal(receipt)
	if err != nil {
		t.Fatal(err)
	}
	var reloaded RuntimeOperationReceipt
	if err := json.Unmarshal(body, &reloaded); err != nil || !SameRuntimeOperationReceipt(receipt, reloaded) {
		t.Fatalf("source diagnostic reload: %v", err)
	}
	for _, copy := range []RuntimeOperationReceipt{receipt.Clone(), receipt.Normalized(), genCloneRuntimeOperationReceipt(receipt), reloaded} {
		copy.Evidence.Validation.ExecutionConjunction.Stages[1].BehaviorTargetRefs[0] = "caller"
		if original.ExecutionConjunction.Stages[1].BehaviorTargetRefs[0] != "implementation" {
			t.Fatal("diagnostic clone aliases original target set")
		}
	}
}

func TestIsolatedDiagnosticsOverlapOnlyAfterTheirExactOriginalFailure(t *testing.T) {
	original := diagnosticExecutionFixture()
	c := original.ExecutionConjunction
	c.Stages[1].DiagnosticOriginStageID = c.Stages[0].Identity.ID
	c.Stages[1].DiagnosticIsolationRef = "copy-one"
	second := c.Stages[1]
	second.Identity.ID = "source-two-stage"
	second.DiagnosticSourceRef = "source-2"
	second.DiagnosticIsolationRef = "copy-two"
	c.Stages = append(c.Stages, second)
	if err := original.ValidateFailureDetails(); err != nil {
		t.Fatal("independent copies cannot overlap", err)
	}
	for _, scenario := range []string{"shared-copy", "missing-copy", "foreign-origin", "diagnostic-origin", "early-start", "changed-source", "credit", "bad-origin", "missing-source-origin", "unstarted-copy", "unknown-copy-time", "reversed"} {
		t.Run(scenario, func(t *testing.T) {
			value := original.Clone()
			stages := value.ExecutionConjunction.Stages
			switch scenario {
			case "shared-copy":
				stages[2].DiagnosticIsolationRef = stages[1].DiagnosticIsolationRef
			case "missing-copy":
				stages[2].DiagnosticIsolationRef = ""
				stages[2].DiagnosticOriginStageID = ""
			case "foreign-origin":
				stages[2].DiagnosticOriginStageID = "other"
			case "diagnostic-origin":
				stages[2].DiagnosticOriginStageID = stages[1].Identity.ID
			case "early-start":
				stages[2].StartedAt = stages[0].StartedAt
			case "changed-source":
				stages[2].SourceBefore = StableRuntimeValidationExecutionStagesHash(nil)
			case "credit":
				value.ExecutionConjunction.Complete = true
			case "bad-origin":
				stages[0].TimedOut = true
			case "missing-source-origin":
				stages[0].SourceBefore = ""
				stages[0].SourceAfter = ""
				stages[2].SourceBefore = ""
			case "unstarted-copy":
				stages[2].Started = false
			case "unknown-copy-time":
				stages[2].FinishedAt = ""
			case "reversed":
				stages[2].FinishedAt = stages[0].StartedAt
			}
			if value.ValidateFailureDetails() == nil {
				t.Fatal("invalid isolation or original failure admitted")
			}
		})
	}
	bytes, err := json.Marshal(original)
	if err != nil {
		t.Fatal(err)
	}
	var loaded RuntimeValidationObservation
	if err = json.Unmarshal(bytes, &loaded); err != nil || !reflect.DeepEqual(original, loaded) {
		t.Fatal("copy/origin facts lost on reload", err)
	}
}

func TestRuntimeValidationNonBehaviorDiagnosticAllowsEmptyBehaviorRefs(t *testing.T) {
	original := diagnosticExecutionFixture()
	c := original.ExecutionConjunction
	identities := []RuntimeValidationExecutionStageIdentity{
		c.Stages[0].Identity,
		{ID: c.Stages[1].Identity.ID, Scope: c.Stages[1].Identity.Scope, RequireTests: true, RequireBehavior: false},
	}
	c.RequiredStagesHash = StableRuntimeValidationExecutionStagesHash(identities)
	c.Stages[1].Identity = identities[1]
	c.Stages[1].BehaviorTargetRefs = nil
	c.BehaviorTargetRefs = nil
	if err := original.ValidateFailureDetails(); err != nil {
		t.Fatalf("non-behavior diagnostic stage with empty behavior refs rejected: %v", err)
	}
	requireBehavior := original.Clone()
	requireBehavior.ExecutionConjunction.Stages[1].Identity.RequireBehavior = true
	if err := requireBehavior.ValidateFailureDetails(); err == nil {
		t.Fatal("behavior-required diagnostic stage without behavior refs was accepted")
	}
}
