package shell

import (
	"context"
	"errors"
	"fmt"
	"github.com/muidea/workorch/internal/modules/blocks/shell/biz/toolchain"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	modulecommon "github.com/muidea/workorch/internal/modules/blocks/shell/pkg/common"
	shellevents "github.com/muidea/workorch/internal/modules/blocks/shell/pkg/events"
	"github.com/muidea/workorch/internal/pkg/common"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

func projectExecutionFixture(t *testing.T, failed bool, adapters ...string) (toolchain.CommandRequest, runtimecontract.RuntimeOperationExecutionContext) {
	t.Helper()
	root, internal := t.TempDir(), t.TempDir()
	recipe := isolatedInputRecipe()
	recipe.AdapterRef = modulecommon.ValidationRecipeAdapterProjectConjunction
	recipe.InputReviewProtocolRef = runtimecontract.RuntimeValidationInputReviewProtocol
	if len(adapters) != 0 {
		recipe.AdapterRef = adapters[0]
		recipe.InputReviewProtocolRef = runtimecontract.RuntimeValidationInputReviewProtocol
		if recipe.AdapterRef == modulecommon.ValidationRecipeAdapterProjectMultiFailureDiagnostic {
			recipe.InputReviewProtocolRef = runtimecontract.RuntimeValidationInputReviewProtocol
		}
	}
	requirement := shellValidationProofRequirementForTest(t, recipe.ID, "execution-cwi")
	checks, ok := shellValidationCheckAttestations(recipe, requirement)
	if !ok {
		t.Fatal("缺少 exact mapping")
	}
	target := shellValidationNativeCheckTargetRef(requirement, checks...)
	files := map[string]string{
		"go.mod":            "module fixture\ngo 1.26\n",
		"delivery/value.go": "package delivery\nfunc Value() int {return 4}\n",
		target:              fmt.Sprintf("package checks\nimport (\"testing\"; delivery \"fixture/delivery\")\nfunc %s(t *testing.T){if delivery.Value()!=4{t.Fatal(\"wrong\")}}\n", checks[0].NativeCheckRef),
	}
	if failed {
		files["delivery/old_test.go"] = "package delivery\nimport \"testing\"\nfunc TestOld(t *testing.T){t.Fatal(\"原已知失败\")}\n"
	}
	var refs []string
	for ref, body := range files {
		writeNativeStructureSource(t, root, ref, body)
		refs = append(refs, ref)
	}
	request := toolchain.CommandRequest{WorkspaceID: "ws", RunID: "run", StepID: "dispatch/op", WorkspaceDeliverableDirectory: root, WorkspaceInternalDirectory: internal,
		ValidationRecipeID: recipe.ID, Command: recipe.Command, Args: recipe.Args, TimeoutMillis: 60000, TargetRefs: []string{target}, ValidationScopeTargetRefs: refs, ValidationCheckAttestations: checks,
		ManagedValidation: runtimecontract.RuntimeManagedValidation{RuntimeManaged: true, Kind: runtimecontract.RuntimeBlockKindManagedValidationSession}}
	if err := instrumentManagedValidationNativeChecks(&request); err != nil {
		t.Fatal(err)
	}
	execution := runtimecontract.RuntimeOperationExecutionContext{WorkspaceID: request.WorkspaceID, RunID: request.RunID, DispatchID: "dispatch", OperationID: "op", WorkspaceDeliverableDirectory: root, WorkspaceInternalDirectory: internal,
		Execution: runtimecontract.RuntimeOperationExecutionEnvelope{ExecutionKey: runtimecontract.StableRuntimeOperationExecutionKey(request.WorkspaceID, request.RunID, "dispatch", "op"), Fence: 1, OperationHash: "private-fixture-hash", AuthorityHash: "private-fixture-authority", ExpectedEffectScope: runtimecontract.RuntimeEffectEphemeralSession, IdempotencyClass: runtimecontract.RuntimeOperationIdempotencyAtMostOnce}}
	return request, execution
}

// 真实执行封套与 fresh-store 读取，不代替公开 seal/receipt 或 fresh-process 验收。
func TestProjectExecutionEnvelopePreservesFactsRawScopeAndCleanup(t *testing.T) {
	for _, failed := range []bool{false, true} {
		t.Run(fmt.Sprintf("known_failure=%t", failed), func(t *testing.T) {
			request, execution := projectExecutionFixture(t, failed)
			result, err := NewRuntimeAdapter().executeShellProjectConjunction(context.Background(), request, execution)
			if failed {
				if err == nil || result.Conjunction == nil || result.Conjunction.Complete || len(result.Conjunction.Stages) != 2 || !result.Conjunction.Stages[1].KnownFailure || result.Conjunction.Stages[1].ExitCode == 0 || result.Result.ExitCode == 0 {
					t.Fatalf("原已知失败丢失：%+v err=%v", result, err)
				}
			} else if err != nil || result.Conjunction == nil || !result.Conjunction.Complete || len(result.Conjunction.Stages) != 4 || result.Result.Evidence.Quality != common.EvidenceQualityValid {
				t.Fatalf("真实完整封套失败：%+v err=%v", result, err)
			}
			if result.Result.ValidationObservation == nil || failed && result.Result.ValidationObservation.ProofClass != "" || !failed && result.Result.ValidationObservation.ProofClass != runtimecontract.RuntimeValidationProofBehavioral {
				t.Fatal("owner completion did not distinguish accepted behavioral proof from rejected history")
			}
			if result.Conjunction.Validate() != nil || !result.Result.ManagedValidation.ResourcesReleased || len(result.Raw) != len(result.Conjunction.Stages) || result.FinishedAt.After(result.Deadline) || result.Deadline.After(result.StartedAt.Add(DefaultCommandTimeout)) {
				t.Fatal("合取事实、清理或原 deadline 不成立")
			}
			for _, resource := range result.Result.ValidationResources {
				if resource.Status != "released" || resource.Kind != "scratch_dir" {
					t.Fatalf("scratch 资源未释放：%+v", resource)
				}
				if _, err := os.Stat(resource.Path); !errors.Is(err, os.ErrNotExist) {
					t.Fatal("scratch 仅报告清理而实际尚存")
				}
			}
			store, err := openShellProjectRawStore(request.WorkspaceInternalDirectory)
			if err != nil {
				t.Fatal(err)
			}
			defer store.Close()
			for index, refs := range result.Raw {
				for stream, ref := range map[string]string{"stdout": refs.Stdout, "stderr": refs.Stderr} {
					scope := toolchain.RawScope{WorkspaceID: request.WorkspaceID, RunID: request.RunID, ExecutionKey: execution.Execution.ExecutionKey, StageID: refs.StageID, Stream: stream}
					raw, err := store.Read(context.Background(), scope, ref)
					identity := result.Conjunction.Stages[index].Stdout
					if stream == "stderr" {
						identity = result.Conjunction.Stages[index].Stderr
					}
					if identity.Storage == nil || identity.Storage.Reference != ref || identity.Storage.OmittedReason != "" {
						t.Fatal("持久执行事实未绑定原 owner raw 引用")
					}
					identity.Storage = nil
					if err != nil || toolchain.ProjectOutputIdentity(raw) != identity {
						t.Fatalf("原执行输出身份丢失：%v", err)
					}
					scope.ExecutionKey = runtimecontract.StableRuntimeOperationExecutionKey(request.WorkspaceID, request.RunID, "other", "op")
					if _, err := store.Read(context.Background(), scope, ref); err == nil {
						t.Fatal("原文引用跨 execution 读取")
					}
				}
			}
			if len(result.Result.ValidationCopiedInputs) == 0 {
				t.Fatal("执行封套丢失实际 copied input dependencies")
			}
			if _, err := os.Stat(filepath.Join(request.WorkspaceDeliverableDirectory, "delivery/value.go")); err != nil {
				t.Fatal("清理删除了权威 workspace")
			}
		})
	}
}

func TestProjectExecutionEnvelopeKeepsEarlierParentDeadlineAndExplicitRawOmission(t *testing.T) {
	request, execution := projectExecutionFixture(t, false)
	deadline := time.Now().Add(100 * time.Millisecond)
	ctx, cancel := context.WithDeadline(context.Background(), deadline)
	defer cancel()
	result, err := NewRuntimeAdapter().executeShellProjectConjunction(ctx, request, execution)
	if err == nil || !result.Deadline.Equal(deadline) || result.Conjunction != nil && result.Conjunction.Complete || result.Result.Evidence.Quality == common.EvidenceQualityValid {
		t.Fatal("较早 parent deadline 被重置或超期完成 proof")
	}
	for _, refs := range result.Raw {
		if (refs.Stdout == "" || refs.Stderr == "") && refs.OmittedReason == "" {
			t.Fatal("期限内未保存原文却未显式报告 omission")
		}
	}
	for _, resource := range result.Result.ValidationResources {
		if resource.Status != "released" {
			t.Fatal("取消后未真实清理 scratch")
		}
		if _, err := os.Stat(resource.Path); !errors.Is(err, os.ErrNotExist) {
			t.Fatal("取消后 scratch 仍存在")
		}
	}
}

func TestProjectExecutionEnvelopeRejectsInvalidScopeAndBudgetBeforeScratch(t *testing.T) {
	request, execution := projectExecutionFixture(t, false)
	for _, scenario := range []string{"workspace", "run", "execution", "directory", "internal", "effect", "scratch", "timeout", "cancelled"} {
		t.Run(scenario, func(t *testing.T) {
			changed, scope := request, execution
			ctx := context.Background()
			switch scenario {
			case "workspace":
				changed.WorkspaceID = "other"
			case "run":
				changed.RunID = "other"
			case "execution":
				scope.Execution.ExecutionKey = "other"
			case "directory":
				changed.WorkspaceDeliverableDirectory = t.TempDir()
			case "internal":
				changed.WorkspaceInternalDirectory = t.TempDir()
			case "effect":
				scope.Execution.ExpectedEffectScope = runtimecontract.RuntimeEffectWorkspaceDurable
			case "scratch":
				changed.ValidationScratchDirectory = t.TempDir()
			case "timeout":
				changed.TimeoutMillis = MaxCommandTimeout.Milliseconds() + 1
			case "cancelled":
				cancelled, cancel := context.WithCancel(ctx)
				cancel()
				ctx = cancelled
			}
			result, err := NewRuntimeAdapter().executeShellProjectConjunction(ctx, changed, scope)
			if err == nil || result.Conjunction != nil || len(result.Raw) != 0 || len(result.Result.ValidationResources) != 0 {
				t.Fatal("非法 scope/budget 仍进入实际执行")
			}
		})
	}
}

func TestProjectMultiFailureArtifactAdapterFailClosedPassAndFail(t *testing.T) {
	_, multiReqTemplate, _ := conjunctiveSourceRequirement(t)
	unboundReq := multiReqTemplate
	unboundReq.ValidationRecipeID = ""
	unboundReq.Hash = runtimecontract.StableRuntimeValidationProofRequirementHash(unboundReq)

	artifactRecipe := runtimecontract.RuntimeValidationRecipe{
		ID: "artifact-recipe", AdapterRef: modulecommon.ValidationRecipeAdapterProjectMultiFailureArtifact,
		InputReviewProtocolRef: runtimecontract.RuntimeValidationInputReviewProtocol, Command: "go", Args: []string{"test", "-v", "./..."}, TimeoutMillis: 60000,
	}
	boundReq := multiReqTemplate
	boundReq.ValidationRecipeID = artifactRecipe.ID
	boundReq.Hash = runtimecontract.StableRuntimeValidationProofRequirementHash(boundReq)

	// Fail-Closed: unbound or differently-bound requirements must NEVER bind to artifact recipe.
	if _, ok := shellValidationCheckAttestations(artifactRecipe, unboundReq); ok {
		t.Fatal("fail-closed violation: unbound requirement mapped to artifact recipe")
	}
	otherReq := boundReq
	otherReq.ValidationRecipeID = "software-dev-validation-evidence"
	otherReq.Hash = runtimecontract.StableRuntimeValidationProofRequirementHash(otherReq)
	if _, ok := shellValidationCheckAttestations(artifactRecipe, otherReq); ok {
		t.Fatal("fail-closed violation: requirement for another recipe mapped to artifact recipe")
	}

	checks, ok := shellValidationCheckAttestations(artifactRecipe, boundReq)
	if !ok || len(checks) != 3 {
		t.Fatalf("bound requirement did not map to artifact recipe: ok=%v len=%d", ok, len(checks))
	}
	for _, c := range checks {
		if c.ObservationProtocolRef != shellProjectMultiFailureArtifactProtocolRef {
			t.Fatalf("unexpected observation protocol: %q", c.ObservationProtocolRef)
		}
	}

	root, internal := t.TempDir(), t.TempDir()
	target := shellValidationNativeCheckTargetRef(boundReq, checks...)
	var testSrc strings.Builder
	testSrc.WriteString("package checks\nimport (\"os\"; \"strings\"; \"testing\")\n")
	for _, c := range checks {
		fmt.Fprintf(&testSrc, "func %s(t *testing.T){ b, err := os.ReadFile(\"../../../docs/plan.md\"); if err != nil || !strings.Contains(string(b), \"D01\") { t.Fatal(\"missing D01 traceability\") } }\n", c.NativeCheckRef)
	}
	files := map[string]string{
		"go.mod":            "module fixture\ngo 1.26\n",
		"docs/plan.md":      "D01: proxy entrypoints\n",
		"delivery/value.go": "package delivery\nfunc Value() int { return 4 }\n",
		target:              testSrc.String(),
	}
	var refs []string
	for ref, body := range files {
		writeNativeStructureSource(t, root, ref, body)
		refs = append(refs, ref)
	}

	manifest := shellTestWorkspaceManifestBinding("artifact-manifest", refs)
	surfaces := shellValidationSurfaces([]runtimecontract.RuntimeValidationRecipe{artifactRecipe}, []runtimecontract.RuntimeValidationRecipe{artifactRecipe}, []runtimecontract.RuntimeValidationRecipe{artifactRecipe}, []runtimecontract.RuntimeValidationProofRequirement{unboundReq, boundReq}, manifest, "policy", root)
	if len(surfaces) != 1 || len(surfaces[0].ProofRequirementBindings) != 1 || surfaces[0].ProofRequirementBindings[0].RequirementHash != boundReq.Hash || len(surfaces[0].ProofRequirementPreparations) != 0 || len(surfaces[0].ProofRequirementUnavailabilities) != 0 {
		t.Fatalf("surface failed fail-closed binding/isolation check: %+v", surfaces)
	}
	binding := surfaces[0].ProofRequirementBindings[0]
	if binding.InputReview == nil || binding.InputReview.ScopeContractRef != shellProjectMultiFailureArtifactReviewScopeRef {
		t.Fatalf("unexpected artifact InputReview scope: %+v", binding.InputReview)
	}
	if plan := binding.InputReview.ExecutionPlan; plan == nil || len(plan.Stages) != 4 || plan.Stages[3].Identity.ID != "reviewed-cwi-execution" || plan.Stages[3].Identity.RequireBehavior {
		t.Fatalf("unexpected artifact execution plan: %+v", plan)
	} else {
		for idx, stage := range plan.Stages {
			if !slices.Contains(stage.Instrumentation, "gowork_off") || !slices.Contains(stage.Instrumentation, "trimpath") {
				t.Fatalf("stage %d execution plan omitted gowork_off/trimpath: %+v", idx, stage.Instrumentation)
			}
		}
		for _, inst := range plan.Stages[3].Instrumentation {
			if inst == "coverage_behavior" || inst == "process_behavior" {
				t.Fatalf("artifact plan should not declare coverage/process instrumentation: %+v", plan.Stages[3].Instrumentation)
			}
		}
	}

	request := toolchain.CommandRequest{
		WorkspaceID: "ws", RunID: "run", StepID: "dispatch/op",
		WorkspaceDeliverableDirectory: root, WorkspaceInternalDirectory: internal,
		ValidationRecipeID: artifactRecipe.ID, ValidationRecipes: []runtimecontract.RuntimeValidationRecipe{artifactRecipe},
		Command: artifactRecipe.Command, Args: artifactRecipe.Args, TimeoutMillis: 60000,
		TargetRefs: []string{target}, ValidationScopeTargetRefs: refs, ValidationCheckAttestations: checks,
		ValidationProofBinding: binding,
		ManagedValidation:      runtimecontract.RuntimeManagedValidation{RuntimeManaged: true, Kind: runtimecontract.RuntimeBlockKindManagedValidationSession},
	}
	// Reject wrong protocol / supplement on artifact recipe.
	badSupplement := request
	badSupplement.ValidationCheckAttestations = runtimecontract.CloneRuntimeValidationCheckAttestationBindings(checks)
	badSupplement.ValidationCheckAttestations[0].SupplementalNativeCheckRef = shellSupplementCheckRef(checks[0].NativeCheckRef)
	if selected, err := shellProjectRequestSelected(badSupplement); selected || err == nil {
		t.Fatal("artifact adapter must reject supplemental native check")
	}

	if err := resolveManagedValidationRecipe(&request); err != nil {
		t.Fatal(err)
	}
	if selected, err := shellProjectRequestSelected(request); err != nil || !selected {
		t.Fatalf("expected artifact selection, got selected=%v err=%v", selected, err)
	}
	execution := runtimecontract.RuntimeOperationExecutionContext{
		WorkspaceID: "ws", RunID: "run", DispatchID: "dispatch", OperationID: "op",
		WorkspaceDeliverableDirectory: root, WorkspaceInternalDirectory: internal,
		Execution: runtimecontract.RuntimeOperationExecutionEnvelope{
			ExecutionKey: runtimecontract.StableRuntimeOperationExecutionKey("ws", "run", "dispatch", "op"),
			Fence:        1, OperationHash: "artifact-op-hash", AuthorityHash: "artifact-auth-hash",
			ExpectedEffectScope: runtimecontract.RuntimeEffectEphemeralSession, IdempotencyClass: runtimecontract.RuntimeOperationIdempotencyAtMostOnce,
		},
	}

	// PASS with zero Go production coverage -> ProofClass executed, no workspace_behavior_observed tag.
	passed, err := NewRuntimeAdapter().executeShellProjectConjunction(context.Background(), request, execution)
	if err != nil || passed.Conjunction == nil || !passed.Conjunction.Complete || len(passed.Conjunction.Stages) != 4 {
		t.Fatalf("artifact conjunction did not complete: err=%v res=%+v", err, passed)
	}
	if passed.Conjunction.Stages[3].Identity.ID != "reviewed-cwi-execution" || passed.Conjunction.Stages[3].Identity.RequireBehavior || len(passed.Conjunction.BehaviorTargetRefs) != 0 {
		t.Fatalf("unexpected artifact stage 4 identity/behavior: %+v", passed.Conjunction)
	}
	obs := passed.Result.Evidence.Validation
	if obs == nil || obs.ProofClass != runtimecontract.RuntimeValidationProofExecuted || obs.ObservationProtocolRef != shellProjectMultiFailureArtifactProtocolRef {
		t.Fatalf("expected executed proof class without behavioral tag: obs=%+v tags=%v", obs, passed.Result.EvidenceTags)
	}
	for _, tag := range passed.Result.EvidenceTags {
		if tag == "workspace_behavior_observed" {
			t.Fatalf("artifact proof must not claim workspace_behavior_observed: %v", passed.Result.EvidenceTags)
		}
	}
	if err := obs.ValidateFailureDetails(); err != nil {
		t.Fatalf("artifact observation validation failed: %v", err)
	}
	for _, check := range checks {
		if !runtimecontract.RuntimeValidationAttestationPassed(*obs, check) {
			t.Fatalf("artifact check failed attestation match: %+v", check)
		}
	}

	// FAIL when doc assertion fails -> preserves FailedChecks and matching ObservationProtocolRef, no ProofClass.
	writeNativeStructureSource(t, root, "docs/plan.md", "incomplete plan\n")
	failed, failErr := NewRuntimeAdapter().executeShellProjectConjunction(context.Background(), request, execution)
	if failErr == nil || failed.Conjunction == nil || failed.Conjunction.Complete || failed.Result.Evidence.Validation == nil {
		t.Fatalf("expected artifact assertion failure to fail closed: err=%v res=%+v", failErr, failed)
	}
	failObs := failed.Result.Evidence.Validation
	if failObs.ObservationProtocolRef != shellProjectMultiFailureArtifactProtocolRef || failObs.ProofClass != "" || len(failObs.FailedChecks) == 0 {
		t.Fatalf("failed artifact observation drifted: %+v", failObs)
	}
}

func TestProjectMultiFailureArtifactFailureDiagnostics(t *testing.T) {
	_, multiReqTemplate, _ := conjunctiveSourceRequirement(t)
	artifactRecipe := runtimecontract.RuntimeValidationRecipe{
		ID: "artifact-recipe", AdapterRef: modulecommon.ValidationRecipeAdapterProjectMultiFailureArtifact,
		InputReviewProtocolRef: runtimecontract.RuntimeValidationInputReviewProtocol, Command: "go", Args: []string{"test", "-v", "./..."}, TimeoutMillis: 60000,
	}
	boundReq := multiReqTemplate
	boundReq.ValidationRecipeID = artifactRecipe.ID
	boundReq.Hash = runtimecontract.StableRuntimeValidationProofRequirementHash(boundReq)
	checks, ok := shellValidationCheckAttestations(artifactRecipe, boundReq)
	if !ok {
		t.Fatal("failed to map checks to artifact recipe")
	}

	for _, scenario := range []string{"zero-deliverable-targets", "bounded-deliverable-targets", "over-capacity-deliverable-targets"} {
		t.Run(scenario, func(t *testing.T) {
			root, internal := t.TempDir(), t.TempDir()
			target := shellValidationNativeCheckTargetRef(boundReq, checks...)
			var assertionBody string
			files := map[string]string{
				"go.mod": "module fixture\ngo 1.26\n",
				"delivery/value_test.go": `package delivery
import "testing"
func TestHelper(t *testing.T) {}
`,
			}
			switch scenario {
			case "zero-deliverable-targets":
				files["delivery/value.go"] = "package delivery\nfunc Value() int { return 4 }\n"
				assertionBody = `t.Fatalf("formatting mismatch in delivery/value.go without line number and %s:1: ignored", "workorch_validation/ignored_test.go")`
			case "bounded-deliverable-targets":
				files["delivery/value.go"] = "package delivery\nfunc Value() int { return 4 }\n"
				files["delivery/value_test.go"] = "package delivery\nimport \"testing\"\nfunc TestValueDeliverable(t *testing.T){ if Value()!=4 { t.Fatal(\"bad\") } }\n"
				assertionBody = `t.Fatalf("lint issue at delivery/value.go:1:1: unformatted\nalso include delivery/value_test.go:1:1: helper\nalso ignore workorch_validation/ignored.go:1:1:")`
			case "over-capacity-deliverable-targets":
				var msg strings.Builder
				for i := 0; i < 18; i++ {
					ref := fmt.Sprintf("delivery/file_%02d.go", i)
					files[ref] = fmt.Sprintf("package delivery\nfunc Value%02d() int { return %d }\n", i, i)
					fmt.Fprintf(&msg, "t.Errorf(\"%s:1: unformatted\"); ", ref)
				}
				assertionBody = msg.String()
			}
			var testSrc strings.Builder
			testSrc.WriteString("package checks\nimport (\"os\"; \"testing\")\n")
			fmt.Fprintf(&testSrc, "func %s(t *testing.T){ %s }\n", checks[0].NativeCheckRef, assertionBody)
			for _, c := range checks[1:] {
				fmt.Fprintf(&testSrc, "func %s(t *testing.T){ if _, err := os.Stat(\"../../../go.mod\"); err != nil { t.Fatal(err) } }\n", c.NativeCheckRef)
			}
			files[target] = testSrc.String()
			var refs []string
			for ref, body := range files {
				writeNativeStructureSource(t, root, ref, body)
				refs = append(refs, ref)
			}
			slices.Sort(refs)
			manifest := shellTestWorkspaceManifestBinding("artifact-diag-manifest", refs)
			surfaces := shellValidationSurfaces([]runtimecontract.RuntimeValidationRecipe{artifactRecipe}, []runtimecontract.RuntimeValidationRecipe{artifactRecipe}, []runtimecontract.RuntimeValidationRecipe{artifactRecipe}, []runtimecontract.RuntimeValidationProofRequirement{boundReq}, manifest, "policy", root)
			if len(surfaces) != 1 || len(surfaces[0].ProofRequirementBindings) != 1 {
				t.Fatalf("unexpected surfaces: %+v", surfaces)
			}
			binding := surfaces[0].ProofRequirementBindings[0]
			request := toolchain.CommandRequest{
				WorkspaceID: "ws", RunID: "run", StepID: "dispatch/op",
				WorkspaceDeliverableDirectory: root, WorkspaceInternalDirectory: internal,
				ValidationRecipeID: artifactRecipe.ID, ValidationRecipes: []runtimecontract.RuntimeValidationRecipe{artifactRecipe},
				Command: artifactRecipe.Command, Args: artifactRecipe.Args, TimeoutMillis: 60000,
				TargetRefs: []string{target}, ValidationScopeTargetRefs: refs, ValidationCheckAttestations: checks,
				ValidationProofBinding: binding,
				ManagedValidation:      runtimecontract.RuntimeManagedValidation{RuntimeManaged: true, Kind: runtimecontract.RuntimeBlockKindManagedValidationSession},
			}
			if err := resolveManagedValidationRecipe(&request); err != nil {
				t.Fatal(err)
			}
			execution := runtimecontract.RuntimeOperationExecutionContext{
				WorkspaceID: "ws", RunID: "run", DispatchID: "dispatch", OperationID: "op",
				WorkspaceDeliverableDirectory: root, WorkspaceInternalDirectory: internal,
				Transaction: runtimecontract.AuthorityTransaction{AuthoritySnapshotID: "auth-1"},
				Execution: runtimecontract.RuntimeOperationExecutionEnvelope{
					ExecutionKey: runtimecontract.StableRuntimeOperationExecutionKey("ws", "run", "dispatch", "op"),
					Fence:        1, OperationHash: "op-hash", AuthorityHash: "auth-hash",
					ExpectedEffectScope: runtimecontract.RuntimeEffectEphemeralSession, IdempotencyClass: runtimecontract.RuntimeOperationIdempotencyAtMostOnce,
				},
			}
			failed, failErr := NewRuntimeAdapter().executeShellProjectConjunction(context.Background(), request, execution)
			if failErr == nil || failed.Conjunction == nil || failed.Conjunction.Complete || len(failed.Conjunction.BehaviorTargetRefs) != 0 {
				t.Fatalf("expected incomplete artifact conjunction without behavior refs: err=%v res=%+v", failErr, failed)
			}
			diagStageFound := false
			for _, st := range failed.Conjunction.Stages {
				if st.DiagnosticSourceRef != "" {
					diagStageFound = true
					if st.Identity.RequireBehavior || len(st.BehaviorTargetRefs) != 0 {
						t.Fatalf("artifact diagnostic stage unexpectedly required/carried behavior: %+v", st)
					}
				}
			}
			if !diagStageFound {
				t.Fatal("missing isolated diagnostic stage on artifact failure")
			}
			diag := failed.Result.ValidationFailureDiagnostic
			if diag == nil || diag.Class != runtimecontract.ValidationDiagnosticTestFailed || diag.Unavailability != "" ||
				diag.OwnerCode != modulecommon.ValidationDiagnosticCodeArtifactValidationFailed || diag.TargetRejection != nil {
				t.Fatalf("unexpected artifact validation failure diagnostic: %+v", diag)
			}
			obs := shellValidationFailureObservation(execution, shellevents.RuntimeExecutionAuthorization{
				TargetRole: "deliverable_implementation", ValidationScopeTargetRefs: refs,
			}, *diag)
			if scenario == "bounded-deliverable-targets" {
				if diag.RecommendedEvidenceTargetType != runtimecontract.ValidationEvidenceTargetFailureSurface ||
					!reflect.DeepEqual(diag.TargetRefs, []string{"delivery/value.go", "delivery/value_test.go"}) || obs == nil || !reflect.DeepEqual(obs.CandidateTargetRefs, []string{"delivery/value.go", "delivery/value_test.go"}) {
					t.Fatalf("bounded deliverable diagnostic = %+v obs=%+v", diag, obs)
				}
			} else {
				if diag.RecommendedEvidenceTargetType != runtimecontract.ValidationEvidenceTargetValidationOutput ||
					len(diag.TargetRefs) != 0 || obs != nil {
					t.Fatalf("expected validation_output with nil targets/obs for %s: diag=%+v obs=%+v", scenario, diag, obs)
				}
			}
			if err := runtimecontract.ValidateRuntimeValidationDiagnosticFailureObservation(failed.Result.Evidence.Validation, binding, refs, obs, diag); err != nil {
				t.Fatalf("contract validation failed for %s: %v", scenario, err)
			}
		})
	}
}
