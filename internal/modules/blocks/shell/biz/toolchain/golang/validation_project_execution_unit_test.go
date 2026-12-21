package golang

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/muidea/workorch/internal/modules/blocks/shell/biz/toolchain"
	modulecommon "github.com/muidea/workorch/internal/modules/blocks/shell/pkg/common"
	"github.com/muidea/workorch/internal/pkg/common"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

func TestProjectConjunctionOwnerRunnerRejectsUnboundedContextBeforePreparation(t *testing.T) {
	a := NewAdapter(newTestGoHost())
	for _, duration := range []time.Duration{0, 2 * testDefaultCommandTimeout, -time.Second} {
		ctx, cancel := context.Background(), func() {}
		if duration != 0 {
			ctx, cancel = context.WithTimeout(ctx, duration)
		}
		result, fact, err := a.runShellProjectConjunction(ctx, t.TempDir(), nil, toolchain.CommandRequest{})
		cancel()
		if err == nil || fact.Complete || len(fact.Stages) != 0 || result.FailureCode != "validation_project_deadline_invalid" {
			t.Fatal("无效 operation deadline 仍进入准备或实际进程执行")
		}
	}
	for _, request := range []toolchain.CommandRequest{{TimeoutMillis: -1}, {TimeoutMillis: 999}, {TimeoutMillis: testMaxCommandTimeout.Milliseconds() + 1}, {TimeoutMillis: 1000}} {
		ctx, cancel := context.WithTimeout(context.Background(), testDefaultCommandTimeout)
		result, fact, err := a.runShellProjectConjunction(ctx, t.TempDir(), nil, request)
		cancel()
		if err == nil || len(fact.Stages) != 0 || result.FailureCode != "validation_project_deadline_invalid" {
			t.Fatal("声明期限提升或 context 超出精确 request 总期限仍被接受")
		}
	}
}

func TestProjectExecutionCompletionKeepsKnownFailureAndRejectsCleanupDeadlineOrRawGap(t *testing.T) {
	for _, scenario := range []string{"cleanup", "deadline", "raw-gap", "known-failure"} {
		t.Run(scenario, func(t *testing.T) {
			known := errors.New("原已知进程失败")
			cleanup := errors.New("真实清理失败")
			started := time.Now().UTC()
			source, err := shellProjectSourceSetHash(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			specs := shellProjectFixedStages([]string{"test", "-json", "-count=1", "./exact"}, "exact")
			var stages []ProjectStageFact
			var refs []toolchain.ProjectStageRawReferences
			for index, spec := range specs {
				at := started.Add(time.Duration(index) * time.Millisecond)
				stages = append(stages, ProjectStageFact{ID: spec.ID, Scope: spec.Scope, Argv: append([]string{"go"}, spec.Args...), Started: true, StartedAt: at.Format(time.RFC3339Nano), FinishedAt: at.Format(time.RFC3339Nano), Stdout: newShellProjectRawBuffer().fact(), Stderr: newShellProjectRawBuffer().fact(), SourceBefore: source, SourceAfter: source, TerminalComplete: true, Tests: 1, PassedTests: 1})
				refs = append(refs, toolchain.ProjectStageRawReferences{StageID: spec.ID, Stdout: source, Stderr: source})
			}
			conjunction, err := shellProjectConjunctionObservation(sealShellProjectConjunction(stages, specs, []string{"delivery.go"}), specs)
			if err != nil || !conjunction.Complete {
				t.Fatal("反例前像不是完整有效合取")
			}
			result := toolchain.ProjectExecutionResult{StartedAt: started, FinishedAt: time.Now(), Conjunction: &conjunction, Raw: refs,
				Result: toolchain.CommandResult{Status: "completed", ExitCode: 0, EvidenceQuality: string(common.EvidenceQualityValid), ValidationObservation: &runtimecontract.RuntimeValidationObservation{ProofClass: runtimecontract.RuntimeValidationProofExecuted}}}
			var executeErr, cleanupErr, contextErr error
			switch scenario {
			case "cleanup":
				cleanupErr = cleanup
			case "deadline":
				contextErr = context.DeadlineExceeded
			case "raw-gap":
				result.Raw[2].Stderr = ""
			case "known-failure":
				executeErr, cleanupErr, contextErr = known, cleanup, context.DeadlineExceeded
				result.Result.ExitCode, result.Result.FailureCode = 7, "original_known_failure"
			}
			err = finishShellProjectExecution(&result, executeErr, cleanupErr, contextErr)
			if err == nil || result.Conjunction.Complete || result.Result.Evidence.Quality == common.EvidenceQualityValid || result.Result.ValidationObservation.ProofClass != "" {
				t.Fatal("未完整 cleanup/deadline/raw 仍完成 proof")
			}
			if err := result.Conjunction.Validate(); err != nil {
				t.Fatalf("失败合取丢失可保全的原执行事实：%v", err)
			}
			if scenario == "raw-gap" {
				output := result.Conjunction.Stages[2].Stderr
				if !output.Complete || output.Storage == nil || output.Storage.Reference != "" || output.Storage.OmittedReason != "shell_stage_raw_storage_unavailable" {
					t.Fatal("持久引用缺失被隐藏或改写为接收容量不足")
				}
				if result.Conjunction.Stages[2].Stdout.Storage.Reference != source {
					t.Fatal("缺失 stderr 丢弃了已保存 stdout 的原引用")
				}
			}
			if scenario == "known-failure" && (!errors.Is(err, known) || result.Result.ExitCode != 7 || result.Result.FailureCode != "original_known_failure") {
				t.Fatal("已知失败被 cleanup/timeout 覆盖")
			}
			if scenario == "cleanup" && !errors.Is(err, cleanup) || scenario == "deadline" && !errors.Is(err, context.DeadlineExceeded) {
				t.Fatal("真实失败原因丢失")
			}
		})
	}
}

func TestProjectStageExpiredBeforeStartKeepsActualEmptyOutputIdentity(t *testing.T) {
	ctx, cancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer cancel()
	stage, err := runShellProjectStage(ctx, t.TempDir(), nil, shellProjectFixedStages(nil, "exact")[0])
	if err == nil || stage.Started || !stage.TimedOut || !reflect.DeepEqual(stage.Stdout, newShellProjectRawBuffer().fact()) || !reflect.DeepEqual(stage.Stderr, newShellProjectRawBuffer().fact()) {
		t.Fatal("启动前超时补造进程或丢失实际空 bytes 身份")
	}
}

func TestProjectStageRawPersistenceDecoupledFromSubprocessDeadline(t *testing.T) {
	store, err := newTestMemoryRawStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	dir := t.TempDir()
	specs := shellProjectFixedStages([]string{"test", "-json", "-count=1", "./exact"}, "exact")
	started := time.Now().UTC()
	sourceHash, err := shellProjectSourceSetHash(dir)
	if err != nil {
		t.Fatal(err)
	}
	rawOut := newShellProjectRawBuffer()
	_, _ = rawOut.Write([]byte("primary-stage-output"))
	rawErr := newShellProjectRawBuffer()
	stage := ProjectStageFact{
		ID: specs[0].ID, Scope: specs[0].Scope, Argv: append([]string{"go"}, specs[0].Args...),
		Started: true, StartedAt: started.Format(time.RFC3339Nano), FinishedAt: started.Format(time.RFC3339Nano),
		Stdout: rawOut.fact(), Stderr: rawErr.fact(), SourceBefore: sourceHash, SourceAfter: sourceHash,
		TerminalComplete: true,
	}
	fact := sealShellProjectConjunction([]ProjectStageFact{stage}, specs[:1], nil)
	scope := toolchain.RawScope{WorkspaceID: "ws", RunID: "run", ExecutionKey: "exec-key"}

	expiredCtx, expiredCancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer expiredCancel()
	persistCtx := expiredCtx
	if !errors.Is(expiredCtx.Err(), context.Canceled) {
		var persistCancel context.CancelFunc
		persistCtx, persistCancel = context.WithTimeout(context.WithoutCancel(expiredCtx), shellStageRawPersistTimeout)
		defer persistCancel()
	}
	var result toolchain.ProjectExecutionResult
	if err := persistShellProjectStageRaw(persistCtx, store, scope, fact, &result); err != nil {
		t.Fatalf("expected detached raw persistence to succeed after deadline expiration, got %v", err)
	}
	if len(result.Raw) != 1 || result.Raw[0].Stdout == "" || result.Raw[0].Stderr == "" || result.Raw[0].OmittedReason != "" {
		t.Fatalf("unexpected persisted stage raw refs: %+v", result.Raw)
	}

	canceledCtx, cancelFn := context.WithCancel(context.Background())
	cancelFn()
	var canceledResult toolchain.ProjectExecutionResult
	if err := persistShellProjectStageRaw(canceledCtx, store, scope, fact, &canceledResult); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled on explicit cancel, got %v", err)
	}
	if len(canceledResult.Raw) != 1 || canceledResult.Raw[0].OmittedReason != "shell_stage_raw_operation_context_expired" {
		t.Fatalf("expected expired reason on explicit cancel, got %+v", canceledResult.Raw)
	}
}

func TestProjectMultiFailureDiagnosticContextDisposition(t *testing.T) {
	a := NewAdapter(newTestGoHost())
	for _, timeout := range []bool{false, true} {
		var ctx context.Context
		if timeout {
			var cancel context.CancelFunc
			ctx, cancel = context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
			defer cancel()
		} else {
			var cancel context.CancelFunc
			ctx, cancel = context.WithCancel(context.Background())
			cancel()
		}
		baseline := toolchain.CommandResult{ValidationObservation: &runtimecontract.RuntimeValidationObservation{FailedChecks: []string{"native"}}}
		stages, _, got := a.runShellProjectMultiFailureDiagnostic(ctx, t.TempDir(), nil, toolchain.CommandRequest{}, &ProjectStageFact{ID: "project-test", ExitCode: 1}, 2, baseline)
		want := runtimecontract.ValidationDiagnosticExecutionUnavailable
		if timeout {
			want = runtimecontract.ValidationDiagnosticDeadlineExceeded
		}
		if got == nil || got.ValidationFailureDiagnostic == nil || got.ValidationFailureDiagnostic.Unavailability != want || got.ValidationFailureDiagnostic.ExitCode != 1 || len(stages) != 0 || !reflect.DeepEqual(got.ValidationObservation.FailedChecks, baseline.ValidationObservation.FailedChecks) {
			t.Fatalf("timeout=%t lost exact disposition: %+v", timeout, got)
		}
	}
}

func TestProjectMultiFailureDiagnosticSkipsWhenRemainingBudgetInsufficient(t *testing.T) {
	a := NewAdapter(newTestGoHost())
	recipe, requirement, _ := conjunctiveSourceRequirement(t)
	recipe.AdapterRef = modulecommon.ValidationRecipeAdapterProjectMultiFailureDiagnostic
	checks, ok := shellValidationCheckAttestations(recipe, requirement)
	if !ok || len(checks) < 2 {
		t.Fatalf("expected multi-check attestations, got %d", len(checks))
	}
	root := t.TempDir()
	target := shellValidationNativeCheckTargetRef(requirement, checks...)
	var src strings.Builder
	src.WriteString("package checks\nimport (\"testing\"; delivery \"fixture/delivery\")\n")
	for i, c := range checks {
		if i == 0 {
			fmt.Fprintf(&src, "func %s(t *testing.T) { if delivery.Compute(4) != 11 { t.Fatal(\"WORKORCH_ASSERTION_V1 code=value_mismatch expected=11 actual=10\") } }\n", c.NativeCheckRef)
		} else {
			fmt.Fprintf(&src, "func %s(t *testing.T) { if delivery.Compute(4) != 11 { t.Fatal(\"ok\") } }\n", c.NativeCheckRef)
		}
	}
	files := map[string]string{
		"go.mod":            "module fixture\ngo 1.26\n",
		"delivery/value.go": "package delivery\nfunc Compute(v int) int { return v + 6 }\n",
		target:              src.String(),
	}
	var refs []string
	for ref, body := range files {
		writeNativeStructureSource(t, root, ref, body)
		refs = append(refs, ref)
	}
	slices.Sort(refs)
	manifest := shellTestWorkspaceManifestBinding("budget-guard-manifest", refs)
	surfaces := ValidationSurfaces([]runtimecontract.RuntimeValidationRecipe{recipe}, []runtimecontract.RuntimeValidationRecipe{recipe}, []runtimecontract.RuntimeValidationRecipe{recipe}, []runtimecontract.RuntimeValidationProofRequirement{requirement}, manifest, "policy", root)
	if len(surfaces) != 1 || len(surfaces[0].ProofRequirementBindings) != 1 {
		t.Fatalf("unexpected surfaces: %+v", surfaces)
	}
	binding := surfaces[0].ProofRequirementBindings[0]
	request := toolchain.CommandRequest{
		WorkspaceDeliverableDirectory: root,
		ValidationRecipeID:            recipe.ID,
		ValidationRecipes:             []runtimecontract.RuntimeValidationRecipe{recipe},
		Command:                       recipe.Command, Args: recipe.Args, TimeoutMillis: 60000,
		TargetRefs: []string{target}, ValidationScopeTargetRefs: refs, ValidationCheckAttestations: checks,
		ValidationProofBinding:  binding,
		ValidationNativeSources: binding.InputReview.DiagnosticSources,
	}
	sourceHash, err := shellProjectSourceSetHash(root)
	if err != nil {
		t.Fatal(err)
	}
	stdout := newShellProjectRawBuffer()
	dirSlash := filepath.ToSlash(filepath.Dir(target))
	pkgPath := "fixture/" + dirSlash
	if dirSlash == "." {
		pkgPath = "fixture"
	}
	_, _ = fmt.Fprintf(stdout, "{\"Action\":\"run\",\"Package\":%q,\"Test\":%q}\n{\"Action\":\"output\",\"Package\":%q,\"Test\":%q,\"Output\":\"=== RUN   %s\\n\"}\n{\"Action\":\"output\",\"Package\":%q,\"Test\":%q,\"Output\":\"    %s:10: WORKORCH_ASSERTION_V1 code=value_mismatch expected=11 actual=10\\n\"}\n{\"Action\":\"fail\",\"Package\":%q,\"Test\":%q}\n{\"Action\":\"fail\",\"Package\":%q}\n",
		pkgPath, checks[0].NativeCheckRef,
		pkgPath, checks[0].NativeCheckRef, checks[0].NativeCheckRef,
		pkgPath, checks[0].NativeCheckRef, filepath.Base(target),
		pkgPath, checks[0].NativeCheckRef, pkgPath)
	original := ProjectStageFact{
		ID: "reviewed-cwi-behavior", ExitCode: 1, Started: true, KnownFailure: true, TerminalComplete: true,
		Stdout: stdout.fact(), Stderr: newShellProjectRawBuffer().fact(),
		SourceBefore: sourceHash, SourceAfter: sourceHash,
	}
	jsonArgs := []string{"test", "-json", "-count=1", "./..."}
	baseline := toolchain.BaseOutput(request, "go", jsonArgs, root, "", "go")
	baseline.Status, baseline.ExitCode = "failed", 1
	baseline.Stdout = string(original.Stdout.Raw)
	AttachShellValidationObservation(&baseline, "go", jsonArgs, recipe.ID, true)
	AttachShellValidationCheckFailures(&baseline, request)

	ctx, cancel := context.WithTimeout(context.Background(), shellProjectDiagnosticMinRemainingBudget-5*time.Second)
	defer cancel()
	stages, specs, diagRes := a.runShellProjectMultiFailureDiagnostic(ctx, root, nil, request, &original, 4, baseline)
	if len(stages) != 0 || len(specs) != 0 {
		t.Fatalf("expected secondary diagnostic stages to be skipped under tight budget, got stages=%d specs=%d", len(stages), len(specs))
	}
	if diagRes == nil || diagRes.ValidationFailureDiagnostic == nil ||
		diagRes.ValidationFailureDiagnostic.Unavailability != runtimecontract.ValidationDiagnosticDeadlineExceeded ||
		len(diagRes.ValidationFailureDiagnostic.FailureLocations) == 0 {
		var diag any
		if diagRes != nil {
			diag = diagRes.ValidationFailureDiagnostic
		}
		t.Fatalf("expected clean deadline_exceeded diagnostic with failureLocations preserved, got %+v", diag)
	}
	if ctx.Err() != nil {
		t.Fatalf("expected budget check to skip before context expired: ctx.Err()=%v", ctx.Err())
	}

	started := time.Now().UTC()
	primarySpecs := shellProjectFixedStages([]string{"test", "-json", "-count=1", "./exact"}, "exact")
	var primaryStages []ProjectStageFact
	var primaryRaw []toolchain.ProjectStageRawReferences
	for index, spec := range primarySpecs {
		at := started.Add(time.Duration(index) * time.Millisecond)
		primaryStages = append(primaryStages, ProjectStageFact{
			ID: spec.ID, Scope: spec.Scope, Argv: append([]string{"go"}, spec.Args...),
			Started: true, StartedAt: at.Format(time.RFC3339Nano), FinishedAt: at.Format(time.RFC3339Nano),
			Stdout: newShellProjectRawBuffer().fact(), Stderr: newShellProjectRawBuffer().fact(),
			SourceBefore: sourceHash, SourceAfter: sourceHash, TerminalComplete: true,
			KnownFailure: index == 3, ExitCode: map[bool]int{true: 1}[index == 3],
		})
		primaryRaw = append(primaryRaw, toolchain.ProjectStageRawReferences{StageID: spec.ID, Stdout: sourceHash, Stderr: sourceHash})
	}
	conjunction, err := shellProjectConjunctionObservation(sealShellProjectConjunctionWithProtocol(shellProjectMultiFailureDiagnosticProtocolRef, primaryStages, primarySpecs, nil), primarySpecs)
	if err != nil {
		t.Fatal(err)
	}
	execRes := toolchain.ProjectExecutionResult{
		StartedAt: started, FinishedAt: started.Add(time.Second), Conjunction: &conjunction, Raw: primaryRaw,
		Result: *diagRes,
	}
	execRes.Result.RuntimeDiagnostics.ValidationFailureDiagnostic = diagRes.ValidationFailureDiagnostic
	knownFailure := errors.New("primary stage failed")
	if err := finishShellProjectExecution(&execRes, knownFailure, nil, context.DeadlineExceeded); !errors.Is(err, knownFailure) {
		t.Fatalf("expected known primary failure preserved, got %v", err)
	}
	if execRes.Result.ValidationFailureDiagnostic == nil || execRes.Result.ValidationFailureDiagnostic.Unavailability != runtimecontract.ValidationDiagnosticDeadlineExceeded {
		t.Fatalf("expected deadline_exceeded ValidationFailureDiagnostic preserved, got %+v", execRes.Result.ValidationFailureDiagnostic)
	}
}

func TestProjectMultiFailureStage3SingleSourceReuseGuardrails(t *testing.T) {
	a := NewAdapter(newTestGoHost())
	recipe, requirement, _ := conjunctiveSourceRequirement(t)
	recipe.AdapterRef = modulecommon.ValidationRecipeAdapterProjectMultiFailureDiagnostic
	recipe.InputReviewProtocolRef = runtimecontract.RuntimeValidationInputReviewProtocol
	checks, ok := shellValidationCheckAttestations(recipe, requirement)
	if !ok || len(checks) == 0 {
		t.Fatal("expected check attestations")
	}
	pkgPath := filepath.Dir(shellValidationNativeCheckTargetRef(requirement, checks...))
	target := shellValidationNativeCheckTargetRef(requirement, checks...)

	setupEnv := func(t *testing.T, extraNativeTestInStdout bool, withBehaviorTargets bool, sourcesUnchanged bool) (string, toolchain.CommandRequest, ProjectStageFact, toolchain.CommandResult) {
		t.Helper()
		root := t.TempDir()
		var src strings.Builder
		src.WriteString("package checks\nimport (\"testing\"; delivery \"fixture/delivery\")\n")
		for i, c := range checks {
			if i == 0 {
				fmt.Fprintf(&src, "func %s(t *testing.T) { if delivery.V() != 2 { t.Fatal(\"WORKORCH_ASSERTION_V1 code=mismatch expected=2 actual=1\") } }\n", c.NativeCheckRef)
			} else {
				fmt.Fprintf(&src, "func %s(t *testing.T) { if delivery.V() != 1 { t.Fatal(\"ok\") } }\n", c.NativeCheckRef)
			}
		}
		files := map[string]string{
			"go.mod":          "module fixture\ngo 1.26\n",
			"delivery/val.go": "package delivery\nfunc V() int { return 1 }\n",
			target:            src.String(),
		}
		var refs []string
		for rel, body := range files {
			writeNativeStructureSource(t, root, rel, body)
			refs = append(refs, rel)
		}
		slices.Sort(refs)
		manifest := shellTestWorkspaceManifestBinding("stage3-reuse-manifest", refs)
		surfaces := ValidationSurfaces([]runtimecontract.RuntimeValidationRecipe{recipe}, []runtimecontract.RuntimeValidationRecipe{recipe}, []runtimecontract.RuntimeValidationRecipe{recipe}, []runtimecontract.RuntimeValidationProofRequirement{requirement}, manifest, "policy", root)
		if len(surfaces) != 1 || len(surfaces[0].ProofRequirementBindings) != 1 {
			t.Fatalf("unexpected surfaces: %+v", surfaces)
		}
		binding := surfaces[0].ProofRequirementBindings[0]
		request := toolchain.CommandRequest{
			WorkspaceDeliverableDirectory: root,
			ValidationRecipeID:            recipe.ID,
			ValidationRecipes:             []runtimecontract.RuntimeValidationRecipe{recipe},
			Command:                       "go", Args: []string{"test", "-json", "-count=1", "-run", "^(" + checks[0].NativeCheckRef + ")$", "./" + pkgPath}, TimeoutMillis: 60000,
			TargetRefs: []string{target}, ValidationScopeTargetRefs: refs, ValidationCheckAttestations: checks,
			ValidationProofBinding:  binding,
			ValidationNativeSources: binding.InputReview.DiagnosticSources,
		}
		sourceHash, err := shellProjectSourceSetHash(root)
		if err != nil {
			t.Fatal(err)
		}

		stdout := newShellProjectRawBuffer()
		_, _ = fmt.Fprintf(stdout, `{"Action":"run","Package":"fixture/%s","Test":"%s"}`+"\n", pkgPath, checks[0].NativeCheckRef)
		_, _ = fmt.Fprintf(stdout, `{"Action":"output","Package":"fixture/%s","Test":"%s","Output":"=== RUN   %s\n"}`+"\n", pkgPath, checks[0].NativeCheckRef, checks[0].NativeCheckRef)
		_, _ = fmt.Fprintf(stdout, `{"Action":"output","Package":"fixture/%s","Test":"%s","Output":"    %s:10: WORKORCH_ASSERTION_V1 code=mismatch expected=2 actual=1\n"}`+"\n", pkgPath, checks[0].NativeCheckRef, filepath.Base(target))
		_, _ = fmt.Fprintf(stdout, `{"Action":"fail","Package":"fixture/%s","Test":"%s","Elapsed":0.01}`+"\n", pkgPath, checks[0].NativeCheckRef)
		if extraNativeTestInStdout {
			_, _ = fmt.Fprintf(stdout, `{"Action":"run","Package":"fixture/%s","Test":"TestExtraSibling"}`+"\n", pkgPath)
			_, _ = fmt.Fprintf(stdout, `{"Action":"pass","Package":"fixture/%s","Test":"TestExtraSibling","Elapsed":0.01}`+"\n", pkgPath)
		}
		_, _ = fmt.Fprintf(stdout, `{"Action":"fail","Package":"fixture/%s","Elapsed":0.02}`+"\n", pkgPath)

		original := ProjectStageFact{
			ID: "reviewed-cwi-behavior", ExitCode: 1, Started: true, KnownFailure: true, TerminalComplete: true,
			Stdout: stdout.fact(), Stderr: newShellProjectRawBuffer().fact(),
			SourceBefore: sourceHash, SourceAfter: sourceHash,
		}
		baseline := toolchain.BaseOutput(request, "go", request.Args, root, "", "go")
		baseline.Status, baseline.ExitCode = "failed", 1
		baseline.Stdout = string(original.Stdout.Raw)
		AttachShellValidationObservation(&baseline, "go", request.Args, recipe.ID, true)
		AttachShellValidationCheckFailures(&baseline, request)
		baseline.ValidationSourcesUnchanged = sourcesUnchanged
		if withBehaviorTargets {
			baseline.WorkspaceBehaviorTargetRefs = []string{"delivery/val.go"}
		}
		return root, request, original, baseline
	}

	t.Run("single_source_stage3_reuses_directly_even_under_tight_budget", func(t *testing.T) {
		root, request, original, baseline := setupEnv(t, false, true, true)
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		stages, specs, diagRes := a.runShellProjectMultiFailureDiagnostic(ctx, root, nil, request, &original, 4, baseline)
		if len(stages) != 0 || len(specs) != 0 || diagRes == nil || diagRes.ValidationFailureDiagnostic != nil {
			t.Fatalf("expected direct Stage 3 reuse without diagnostic rerun/unavailability, got stages=%d diag=%+v", len(stages), diagRes)
		}
		if original.DiagnosticSourceRef == "" || original.DiagnosticOriginStageID != "reviewed-cwi-behavior" ||
			original.DiagnosticIsolationRef != "" ||
			original.DiagnosticReproduction != runtimecontract.ValidationReproductionDirectOrigin ||
			!reflect.DeepEqual(original.BehaviorTargetRefs, []string{"delivery/val.go"}) {
			t.Fatalf("missing direct_origin attribution on reused Stage 3: %+v", original)
		}
		if !reflect.DeepEqual(diagRes.WorkspaceBehaviorTargetRefs, []string{"delivery/val.go"}) {
			t.Fatalf("lost Stage 3 behavior targets: %+v", diagRes.WorkspaceBehaviorTargetRefs)
		}
	})

	t.Run("other_package_event_does_not_reuse_stage3", func(t *testing.T) {
		root, request, original, baseline := setupEnv(t, false, true, true)
		extra := append([]byte(nil), original.Stdout.Raw...)
		extra = append(extra, []byte(`{"Action":"pass","Package":"fixture/other","Elapsed":0.01}`+"\n")...)
		rawBuf := newShellProjectRawBuffer()
		_, _ = rawBuf.Write(extra)
		original.Stdout = rawBuf.fact()
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		stages, _, diagRes := a.runShellProjectMultiFailureDiagnostic(ctx, root, nil, request, &original, 4, baseline)
		if len(stages) != 0 || diagRes == nil || diagRes.ValidationFailureDiagnostic == nil ||
			diagRes.ValidationFailureDiagnostic.Unavailability != runtimecontract.ValidationDiagnosticDeadlineExceeded {
			t.Fatalf("expected tight-budget fallback to deadline_exceeded when other package event is present, got stages=%d diagRes=%+v", len(stages), diagRes)
		}
	})

	t.Run("incomplete_stage3_fact_does_not_reuse", func(t *testing.T) {
		_, request, baseOriginal, baseline := setupEnv(t, false, true, true)
		want, ok := shellProjectMultiFailedCases(baseOriginal, request.ValidationNativeSources)
		if !ok {
			t.Fatal("expected valid base Stage 3 failed cases")
		}
		for _, tc := range []struct {
			name   string
			mutate func(*ProjectStageFact)
		}{
			{name: "timed_out", mutate: func(s *ProjectStageFact) { s.TimedOut = true }},
			{name: "stdout_incomplete", mutate: func(s *ProjectStageFact) { s.Stdout.Complete = false }},
			{name: "source_changed", mutate: func(s *ProjectStageFact) { s.SourceAfter = "different-hash" }},
		} {
			t.Run(tc.name, func(t *testing.T) {
				mutated := baseOriginal
				tc.mutate(&mutated)
				if shellProjectStage3SingleFailedSourceReusable(&mutated, request.ValidationNativeSources, want, baseline, true) {
					t.Fatalf("expected incomplete Stage 3 (%s) not to be reusable", tc.name)
				}
			})
		}
	})

	for _, tc := range []struct {
		name             string
		extraSiblingTest bool
		withBehavior     bool
		sourcesUnchanged bool
	}{
		{name: "multi_source_stage3_does_not_bypass_isolated_diagnostic", extraSiblingTest: true, withBehavior: true, sourcesUnchanged: true},
		{name: "missing_stage3_behavior_does_not_reuse_without_observation", extraSiblingTest: false, withBehavior: false, sourcesUnchanged: true},
		{name: "changed_sources_does_not_reuse_stage3", extraSiblingTest: false, withBehavior: true, sourcesUnchanged: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root, request, original, baseline := setupEnv(t, tc.extraSiblingTest, tc.withBehavior, tc.sourcesUnchanged)
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			stages, _, diagRes := a.runShellProjectMultiFailureDiagnostic(ctx, root, nil, request, &original, 4, baseline)
			if len(stages) != 0 || diagRes == nil || diagRes.ValidationFailureDiagnostic == nil ||
				diagRes.ValidationFailureDiagnostic.Unavailability != runtimecontract.ValidationDiagnosticDeadlineExceeded {
				t.Fatalf("expected tight-budget fallback to deadline_exceeded rather than unsafe Stage 3 reuse, got stages=%d diagRes=%+v", len(stages), diagRes)
			}
		})
	}
}

func TestProjectMultiFailureProtectedInputOverflowUnitGuards(t *testing.T) {
	recipe, requirement, _ := conjunctiveSourceRequirement(t)
	checks, ok := shellValidationCheckAttestations(recipe, requirement)
	if !ok || len(checks) == 0 {
		t.Fatalf("expected check attestations")
	}
	target := shellValidationNativeCheckTargetRef(requirement, checks...)
	req := toolchain.CommandRequest{ValidationCheckAttestations: checks}

	var locs []runtimecontract.RuntimeValidationFailureLocation
	for i := 0; i < 18; i++ {
		locs = append(locs, runtimecontract.RuntimeValidationFailureLocation{TargetRef: target, Line: i + 1, Message: fmt.Sprintf("err-%02d", i)})
	}
	pureBaseline := toolchain.CommandResult{
		ValidationObservation:        &runtimecontract.RuntimeValidationObservation{FailureDetailsTruncated: true},
		ValidationFailureDetailIssue: &toolchain.FailureDetailIssue{Code: "validation_failure_assertion_count_exceeded", Capacity: true},
	}
	if !shellIsProtectedInputAssertionCapacityOverflow(runtimecontract.ValidationDiagnosticCapacityExceeded, "validation_failure_assertion_count_exceeded", pureBaseline, req, locs, context.Background()) {
		t.Fatal("pure >16 protected locations should attribute to validation_input")
	}
	mixedLocs := append(slices.Clone(locs), runtimecontract.RuntimeValidationFailureLocation{TargetRef: "z_deliverable/value_test.go", Line: 9, Message: "deliverable"})
	if len(finalizeShellValidationFailureLocations(mixedLocs)) != runtimecontract.RuntimeValidationFailureLocationMaxCount {
		t.Fatal("expected display locations to cap at 16")
	}
	if shellIsProtectedInputAssertionCapacityOverflow(runtimecontract.ValidationDiagnosticCapacityExceeded, "validation_failure_assertion_count_exceeded", pureBaseline, req, mixedLocs, context.Background()) {
		t.Fatal("mixed >16 protected + deliverable in untruncated locations must stay validation_output")
	}
	overflowMapBaseline := toolchain.CommandResult{
		ValidationObservation: &runtimecontract.RuntimeValidationObservation{FailureDetailsTruncated: true},
		ValidationFailureDetailIssue: &toolchain.FailureDetailIssue{
			Code:               "validation_failure_assertion_count_exceeded",
			Capacity:           true,
			OverflowTargetRefs: map[string]struct{}{target: {}, "z_deliverable/value_test.go": {}},
		},
	}
	if shellIsProtectedInputAssertionCapacityOverflow(runtimecontract.ValidationDiagnosticCapacityExceeded, "validation_failure_assertion_count_exceeded", overflowMapBaseline, req, locs, context.Background()) {
		t.Fatal("deliverable target in overflowTargetRefs must force validation_output")
	}

	untrunc := toolchain.CommandResult{
		ValidationObservation:        &runtimecontract.RuntimeValidationObservation{FailureDetailsTruncated: false},
		ValidationFailureDetailIssue: &toolchain.FailureDetailIssue{Code: "validation_failure_assertion_body_exceeded", Capacity: true},
	}
	if shellIsProtectedInputAssertionCapacityOverflow(runtimecontract.ValidationDiagnosticCapacityExceeded, "validation_failure_assertion_body_exceeded", untrunc, req, locs[:1], context.Background()) {
		t.Fatal("baseline with FailureDetailsTruncated=false must never recommend validation_input")
	}
	untrunc.ValidationObservation.FailureDetailsTruncated = true
	if !shellIsProtectedInputAssertionCapacityOverflow(runtimecontract.ValidationDiagnosticCapacityExceeded, "validation_failure_assertion_body_exceeded", untrunc, req, locs[:1], context.Background()) {
		t.Fatal("baseline with FailureDetailsTruncated=true and protected location should recommend validation_input")
	}
}

func TestVersionedInputReviewStructuralObservation(t *testing.T) {
	recipe := runtimecontract.RuntimeValidationRecipe{ID: "native", Command: "go", Args: []string{"test", "./..."}, AdapterRef: modulecommon.ValidationRecipeAdapterReviewedEntrypoint}
	requirement := shellValidationProofRequirementForTest(t, recipe.ID, "cwi-review")
	checks, _ := shellValidationCheckAttestations(recipe, requirement)
	binding, err := runtimecontract.RuntimeValidationProofRequirementBindingForRecipe(requirement, recipe.ID, checks...)
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	target := shellValidationNativeCheckTargetRef(requirement, checks...)
	input := fmt.Sprintf("package checks\nimport \"testing\"\nfunc %s(t *testing.T){ if false { t.Fatal(\"assertion\") } }", checks[0].NativeCheckRef)
	writeNativeStructureSource(t, root, target, input)
	writeNativeStructureSource(t, root, "workorch_validation/entrypoint/helper.go", "package checks\n")
	writeNativeStructureSource(t, root, "go.mod", "module fixture\ngo 1.26\n")
	writeNativeStructureSource(t, root, "go.sum", "")
	refs := []string{target, "workorch_validation/entrypoint/helper.go", "go.mod", "go.sum"}
	subject, code := shellInputReview(root, refs, binding)
	if code != "" || len(subject.Files) != 4 {
		t.Fatalf("complete source: code=%s subject=%+v", code, subject)
	}
	structural, code := shellReadValidationInputSubject(root, refs, binding, false)
	if code != "" || structural.EvaluationScope != "" || structural.Hash != "" || !reflect.DeepEqual(structural.Files, subject.Files) {
		t.Fatal("structural source observation claimed a semantic review or changed source bytes")
	}
}

func TestProjectDiagnosticInputCurrentUnitGuards(t *testing.T) {
	recipe, requirement, _ := conjunctiveSourceRequirement(t)
	recipe.AdapterRef = modulecommon.ValidationRecipeAdapterProjectMultiFailureDiagnostic
	recipe.InputReviewProtocolRef = runtimecontract.RuntimeValidationInputReviewProtocol
	checks, ok := shellValidationCheckAttestations(recipe, requirement)
	if !ok || len(checks) == 0 {
		t.Fatal("expected check attestations")
	}
	target := shellValidationNativeCheckTargetRef(requirement, checks...)
	root := t.TempDir()
	var src strings.Builder
	src.WriteString("package checks\nimport (\"testing\"; delivery \"fixture/delivery\")\n")
	for _, c := range checks {
		fmt.Fprintf(&src, "func %s(t *testing.T) { if delivery.V() != 2 { t.Fatal(\"mismatch\") } }\n", c.NativeCheckRef)
	}
	files := map[string]string{
		"go.mod":          "module fixture\ngo 1.26\n",
		"delivery/val.go": "package delivery\nfunc V() int { return 1 }\n",
		target:            src.String(),
	}
	var refs []string
	for ref, body := range files {
		writeNativeStructureSource(t, root, ref, body)
		refs = append(refs, ref)
	}
	slices.Sort(refs)
	manifest := shellTestWorkspaceManifestBinding("diag-input-current", refs)
	surfaces := ValidationSurfaces([]runtimecontract.RuntimeValidationRecipe{recipe}, []runtimecontract.RuntimeValidationRecipe{recipe}, []runtimecontract.RuntimeValidationRecipe{recipe}, []runtimecontract.RuntimeValidationProofRequirement{requirement}, manifest, "policy", root)
	if len(surfaces) != 1 || len(surfaces[0].ProofRequirementBindings) != 1 {
		t.Fatalf("unexpected surfaces: %+v", surfaces)
	}
	binding := surfaces[0].ProofRequirementBindings[0]
	reqCheck := toolchain.CommandRequest{
		ValidationScopeTargetRefs:   refs,
		ValidationCheckAttestations: checks,
		ValidationProofBinding:      binding,
	}
	if !shellProjectDiagnosticInputCurrent(root, reqCheck) {
		t.Fatal("expected shellProjectDiagnosticInputCurrent to match intact directory")
	}
	noGoMod := t.TempDir()
	for ref, body := range files {
		if ref != "go.mod" {
			writeNativeStructureSource(t, noGoMod, ref, body)
		}
	}
	if shellProjectDiagnosticInputCurrent(noGoMod, reqCheck) {
		t.Fatal("expected shellProjectDiagnosticInputCurrent to fail closed when go.mod is omitted")
	}
	tamperDir := t.TempDir()
	for ref, body := range files {
		writeNativeStructureSource(t, tamperDir, ref, body)
	}
	writeNativeStructureSource(t, tamperDir, target, src.String()+"\n// tampered\n")
	if shellProjectDiagnosticInputCurrent(tamperDir, reqCheck) {
		t.Fatal("expected shellProjectDiagnosticInputCurrent to fail when input_test.go is tampered")
	}
}

func projectExecutionFixtureForTest(t *testing.T, failed bool, adapters ...string) (toolchain.CommandRequest, runtimecontract.RuntimeOperationExecutionContext) {
	t.Helper()
	root, internal := t.TempDir(), t.TempDir()
	recipe := isolatedInputRecipe()
	recipe.AdapterRef = modulecommon.ValidationRecipeAdapterProjectConjunction
	recipe.InputReviewProtocolRef = runtimecontract.RuntimeValidationInputReviewProtocol
	if len(adapters) != 0 {
		recipe.AdapterRef = adapters[0]
		recipe.InputReviewProtocolRef = runtimecontract.RuntimeValidationInputReviewProtocol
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

func runProjectFixtureInGolang(t *testing.T, request toolchain.CommandRequest, execution runtimecontract.RuntimeOperationExecutionContext) (toolchain.ProjectExecutionResult, error) {
	t.Helper()
	a := NewAdapter(newTestGoHost())
	ctx, cancel := context.WithTimeout(context.Background(), testDefaultCommandTimeout)
	defer cancel()
	output, fact, execErr := a.runShellProjectConjunction(ctx, request.WorkspaceDeliverableDirectory, testFilteredEnv(), request)
	result := toolchain.ProjectExecutionResult{StartedAt: time.Now().UTC(), FinishedAt: time.Now().UTC(), Result: output}
	if len(fact.Stages) > 0 {
		conjunction, err := shellProjectConjunctionObservation(fact, output.ProjectStageSpecs, output.ProjectDiagnosticStageSpecs...)
		if err != nil {
			t.Fatal(err)
		}
		result.Conjunction = &conjunction
		store, err := newTestMemoryRawStore(request.WorkspaceInternalDirectory)
		if err != nil {
			t.Fatal(err)
		}
		scope := toolchain.RawScope{WorkspaceID: execution.WorkspaceID, RunID: execution.RunID, ExecutionKey: execution.Execution.ExecutionKey}
		if err := persistShellProjectStageRaw(ctx, store, scope, fact, &result); err != nil && execErr == nil {
			execErr = err
		}
	}
	execErr = finishShellProjectExecution(&result, execErr, nil, nil)
	return result, execErr
}

type failingTestRawStore struct {
	inner     *memoryTestRawStore
	failOn    int
	calls     int
	err       error
	onFailure func()
}

func (s *failingTestRawStore) Store(ctx context.Context, scope toolchain.RawScope, raw toolchain.RawFact) (string, error) {
	s.calls++
	if s.calls == s.failOn {
		if s.onFailure != nil {
			s.onFailure()
		}
		return "", s.err
	}
	return s.inner.Store(ctx, scope, raw)
}

func (s *failingTestRawStore) Close() error { return nil }

func TestProjectCompletionRequiresNativeObservationAfterRealExecution(t *testing.T) {
	request, execution := projectExecutionFixtureForTest(t, false)
	completed, err := runProjectFixtureInGolang(t, request, execution)
	if err != nil || completed.Result.ValidationObservation == nil || !completed.Conjunction.Complete {
		t.Fatalf("real project execution did not complete: %v", err)
	}
	for _, scenario := range []string{"missing", "recipe", "protocol", "native", "failed-check", "tag", "truncated", "zero-work"} {
		t.Run(scenario, func(t *testing.T) {
			changed := completed
			conjunction := completed.Conjunction.Clone()
			observation := completed.Result.ValidationObservation.Clone()
			observation.ProofClass = ""
			changed.Conjunction, changed.Result.ValidationObservation = &conjunction, &observation
			switch scenario {
			case "missing":
				changed.Result.ValidationObservation = nil
			case "recipe":
				observation.RecipeID = ""
			case "protocol":
				observation.ObservationProtocolRef = shellGoTestObservationProtocolRef
			case "native":
				observation.PassedChecks = nil
			case "failed-check":
				observation.FailedChecks = append([]string(nil), observation.ExecutedChecks...)
			case "tag":
				changed.Result.EvidenceTags = nil
			case "truncated":
				changed.Result.OutputTruncated = true
			case "zero-work":
				changed.Result.ZeroWork = true
			}
			if err := finishShellProjectExecution(&changed, nil, nil, nil); err == nil || changed.Conjunction.Complete || changed.Result.Evidence.Quality == common.EvidenceQualityValid || changed.Result.ValidationObservation != nil && changed.Result.ValidationObservation.ProofClass != "" {
				t.Fatal("incomplete native observation acquired behavioral proof")
			}
		})
	}
	if !completed.Conjunction.Complete || completed.Result.ValidationObservation.ProofClass != runtimecontract.RuntimeValidationProofBehavioral {
		t.Fatal("rejection changed original accepted history")
	}
}

func TestProjectBehaviorDiagnosticRequiresOriginalStorageCleanupAndDeadline(t *testing.T) {
	request, execution := projectExecutionFixtureForTest(t, false)
	native := request.ValidationCheckAttestations[0].NativeCheckRef
	writeNativeStructureSource(t, request.WorkspaceDeliverableDirectory, request.TargetRefs[0], "package checks\nimport \"testing\"\nfunc "+native+"(t *testing.T){if 2+2!=4{t.Fatal(\"wrong\")}}\n")
	failed, originalErr := runProjectFixtureInGolang(t, request, execution)
	diagnostic := failed.Result.ValidationFailureDiagnostic
	if originalErr == nil || diagnostic == nil || diagnostic.OwnerCode != "validation_workspace_behavior_unobserved" || diagnostic.InputAddition.TargetRef == "" || failed.Conjunction == nil || failed.Conjunction.Complete || len(failed.Conjunction.Stages) != 4 || failed.Result.Evidence.Validation.ProofClass != "" {
		t.Fatalf("real reviewed behavior omission lost its exact typed diagnostic: %v / %+v", originalErr, diagnostic)
	}
	for _, scenario := range []string{"cleanup", "deadline", "raw-gap"} {
		t.Run(scenario, func(t *testing.T) {
			changed := failed
			conjunction := failed.Conjunction.Clone()
			observation := failed.Result.ValidationObservation.Clone()
			changed.Conjunction, changed.Result.ValidationObservation = &conjunction, &observation
			changed.Raw = append([]toolchain.ProjectStageRawReferences(nil), failed.Raw...)
			var cleanupErr, contextErr error
			switch scenario {
			case "cleanup":
				cleanupErr = errors.New("cleanup failed after actual execution")
			case "deadline":
				contextErr = context.DeadlineExceeded
			case "raw-gap":
				changed.Raw[len(changed.Raw)-1].Stderr = ""
			}
			if err := finishShellProjectExecution(&changed, originalErr, cleanupErr, contextErr); !errors.Is(err, originalErr) || changed.Result.ValidationFailureDiagnostic != nil || changed.Result.RuntimeDiagnostics.ValidationFailureDiagnostic != nil || changed.Result.Evidence.Validation.ProofClass != "" || changed.Conjunction.Complete {
				t.Fatal("incomplete original storage/cleanup/deadline obtained input-addition authority or changed the known failure")
			}
		})
	}
	if failed.Result.ValidationFailureDiagnostic != diagnostic {
		t.Fatal("rejection changed original diagnostic history")
	}
}

func TestProjectDiagnosticPublicationFailureKeepsActualSourceHistory(t *testing.T) {
	for _, scenario := range []string{"storage", "deadline"} {
		t.Run(scenario, func(t *testing.T) {
			request, execution := projectExecutionFixtureForTest(t, false, modulecommon.ValidationRecipeAdapterProjectMultiFailureDiagnostic)
			recipe := isolatedInputRecipe()
			recipe.AdapterRef = modulecommon.ValidationRecipeAdapterProjectMultiFailureDiagnostic
			recipe.InputReviewProtocolRef = runtimecontract.RuntimeValidationInputReviewProtocol
			request.ValidationRecipes = []runtimecontract.RuntimeValidationRecipe{recipe}
			target := request.TargetRefs[0]
			body, err := os.ReadFile(filepath.Join(request.WorkspaceDeliverableDirectory, target))
			if err != nil {
				t.Fatal(err)
			}
			updatedTarget := strings.Replace(string(body), `t.Fatal("wrong")`, `t.Fatal("WORKORCH_ASSERTION_V1 code=value_mismatch expected=4 actual=3")`, 1) + "\nfunc TestSiblingDiagnosticScope(t *testing.T) {}\n"
			writeNativeStructureSource(t, request.WorkspaceDeliverableDirectory, target, updatedTarget)
			writeNativeStructureSource(t, request.WorkspaceDeliverableDirectory, "delivery/value.go", "package delivery\nfunc Value() int{return 3}\n")
			requirement := shellValidationProofRequirementForTest(t, recipe.ID, "execution-cwi")
			binding, err := runtimecontract.RuntimeValidationProofRequirementBindingForRecipe(requirement, recipe.ID, request.ValidationCheckAttestations...)
			if err != nil {
				t.Fatal(err)
			}
			binding.InputReview, _ = shellInputReview(request.WorkspaceDeliverableDirectory, request.ValidationScopeTargetRefs, binding)
			if binding.InputReview == nil {
				t.Fatal("exact source input was not published")
			}
			request.ValidationProofBinding = binding
			ctx, cancel := context.WithTimeout(context.Background(), testDefaultCommandTimeout)
			defer cancel()
			request.ValidationScratchDirectory = t.TempDir()
			output, fact, known := NewAdapter(newTestGoHost()).runShellProjectConjunction(ctx, request.WorkspaceDeliverableDirectory, testFilteredEnv(), request)
			if known == nil || output.ValidationFailureDiagnostic == nil || len(fact.Stages) != 5 || fact.Stages[4].DiagnosticSourceRef == "" {
				t.Fatalf("fixture did not produce real original failure and independent attribution: known=%v stages=%d diag=%+v code=%s msg=%s stderr=%s", known, len(fact.Stages), output.ValidationFailureDiagnostic, output.FailureCode, output.FailureMessage, output.Stderr)
			}
			conjunction, err := shellProjectConjunctionObservation(fact, output.ProjectStageSpecs, output.ProjectDiagnosticStageSpecs...)
			if err != nil {
				t.Fatal(err)
			}
			publication := errors.New("actual diagnostic stream publication failed")
			inner := &memoryTestRawStore{dir: request.WorkspaceInternalDirectory, entries: map[string]toolchain.RawFact{}}
			store := &failingTestRawStore{
				inner:  inner,
				failOn: 2 * len(fact.Stages),
				err:    publication,
				onFailure: func() {
					if scenario == "deadline" {
						cancel()
					}
				},
			}
			result := toolchain.ProjectExecutionResult{Result: output, Conjunction: &conjunction, StartedAt: time.Now(), FinishedAt: time.Now()}
			scope := toolchain.RawScope{WorkspaceID: request.WorkspaceID, RunID: request.RunID, ExecutionKey: execution.Execution.ExecutionKey}
			if err := persistShellProjectStageRaw(ctx, store, scope, fact, &result); !errors.Is(err, publication) {
				t.Fatal("real storage failure was hidden", err)
			}
			if err := finishShellProjectExecution(&result, known, nil, ctx.Err()); !errors.Is(err, known) {
				t.Fatal("known project failure was replaced", err)
			}
			if result.Conjunction.Validate() != nil || result.Result.ValidationFailureDiagnostic != nil || result.Result.RuntimeDiagnostics.ValidationFailureDiagnostic != nil || result.Result.Evidence.Quality == common.EvidenceQualityValid || result.Conjunction.Complete {
				t.Fatal("publication failure lost historical shape or granted authority")
			}
			stage := result.Conjunction.Stages[4]
			if stage.DiagnosticSourceRef != fact.Stages[4].DiagnosticSourceRef || !reflect.DeepEqual(stage.BehaviorTargetRefs, fact.Stages[4].BehaviorTargetRefs) || stage.Stderr.Storage.OmittedReason == "" || stage.Stdout.Storage.Reference == "" {
				t.Fatal("real source attribution or explicit publication omission was erased")
			}
			observation := result.Result.Evidence.Validation
			if err := runtimecontract.ValidateRuntimeValidationDiagnosticFailureObservation(observation, binding, request.ValidationScopeTargetRefs, nil, nil); err != nil {
				t.Fatal("rejected receipt cannot preserve actual diagnostic history", err)
			}
			failure := runtimecontract.RuntimeValidationFailureObservation{CandidateTargetRefs: result.Conjunction.BehaviorTargetRefs}
			if runtimecontract.ValidateRuntimeValidationDiagnosticFailureObservation(observation, binding, request.ValidationScopeTargetRefs, &failure, nil) == nil {
				t.Fatal("missing original stream acquired repair authority")
			}
		})
	}
}

func TestProjectConjunctionOwnerRunnerKeepsProjectAndCWIAllOf(t *testing.T) {
	for _, scenario := range []string{"pass", "old-failure", "neighbor-compile", "skip", "final-behavior-fails", "behavior-unobserved", "missing-mapping", "source-change", "race"} {
		t.Run(scenario, func(t *testing.T) {
			root := t.TempDir()
			recipe := isolatedInputRecipe()
			requirement := shellValidationProofRequirementForTest(t, recipe.ID, "project-cwi")
			checks, ok := shellValidationCheckAttestations(recipe, requirement)
			if !ok {
				t.Fatal("缺少 exact native mapping")
			}
			target := shellValidationNativeCheckTargetRef(requirement, checks...)
			body := `if delivery.Value()!=4 {t.Fatal("wrong delivery")}`
			switch scenario {
			case "skip":
				body = `t.Skip("not executed"); if delivery.Value()!=4 {t.Fatal("wrong delivery")}`
			case "behavior-unobserved":
				body = `if false {t.Fatal(delivery.Value())}`
			case "source-change":
				body = `if delivery.Value()!=4 {t.Fatal("wrong delivery")}; if err:=os.WriteFile("../../../delivery/value.go",[]byte("package delivery\nfunc Value() int{return 9}\n"),0600);err!=nil{t.Fatal(err)}`
			case "final-behavior-fails":
				body = `if delivery.Value()!=4 {t.Fatal("wrong delivery")}; if strings.Contains(os.Getenv("GOFLAGS"),"-cover") {t.Fatal("exact behavior failure")}`
			}
			imports := `"testing"; delivery "fixture/delivery"`
			if scenario == "source-change" || scenario == "final-behavior-fails" {
				imports += `; "os"`
			}
			if scenario == "final-behavior-fails" {
				imports += `; "strings"`
			}
			files := map[string]string{
				"go.mod":                 "module fixture\ngo 1.26\n",
				"delivery/value.go":      "package delivery\nfunc Value() int{return 4}\n",
				"delivery/value_test.go": "package delivery\nimport \"testing\"\nfunc TestProduction(t *testing.T){if Value()!=4{t.Fatal(\"wrong\")}}\n",
				target:                   fmt.Sprintf("package checks\nimport (%s)\nfunc %s(t *testing.T){%s}\n", imports, checks[0].NativeCheckRef, body),
			}
			if scenario == "old-failure" {
				files["delivery/old_test.go"] = "package delivery\nimport \"testing\"\nfunc TestOld(t *testing.T){t.Fatal(\"original failure\")}\n"
			}
			if scenario == "neighbor-compile" {
				files["neighbor/broken_test.go"] = "package neighbor\nfunc broken(\n"
			}
			if scenario == "race" {
				files["delivery/value_test.go"] = "package delivery\nimport (\"testing\";\"sync\")\nfunc TestRace(t *testing.T){var n int;var wg sync.WaitGroup;wg.Add(2);for range 2 {go func(){defer wg.Done();for range 10000 {n++}}()};wg.Wait();_=n}\n"
			}
			var refs []string
			for ref, content := range files {
				writeNativeStructureSource(t, root, ref, content)
				refs = append(refs, ref)
			}
			request := toolchain.CommandRequest{WorkspaceDeliverableDirectory: root, ValidationRecipeID: recipe.ID, Command: recipe.Command, Args: recipe.Args, TimeoutMillis: 60000, TargetRefs: []string{target}, ValidationScopeTargetRefs: refs, ValidationCheckAttestations: checks, ManagedValidation: runtimecontract.RuntimeManagedValidation{RuntimeManaged: true, Kind: runtimecontract.RuntimeBlockKindManagedValidationSession}}
			if err := instrumentManagedValidationNativeChecks(&request); err != nil {
				t.Fatal(err)
			}
			if scenario == "missing-mapping" {
				request.ValidationCheckAttestations = nil
			}
			ctx, cancel := context.WithTimeout(context.Background(), testDefaultCommandTimeout)
			defer cancel()
			result, fact, err := NewAdapter(newTestGoHost()).runShellProjectConjunction(ctx, root, testFilteredEnv(), request)
			if scenario == "pass" {
				if err != nil || !fact.Complete || len(fact.Stages) != 4 || result.Evidence.Quality != common.EvidenceQualityValid || result.ValidationObservation == nil || !runtimecontract.RuntimeValidationCheckPassed(*result.ValidationObservation, checks[0].NativeCheckRef) {
					t.Fatalf("真实合取未完成 (%s)：%+v err=%v", scenario, fact, err)
				}
				if !reflect.DeepEqual(fact.BehaviorTargetRefs, []string{"delivery/value.go"}) || result.ValidationObservation.ProofClass != "" {
					t.Fatal("private producer 补造 Runtime proof 或丢失实际行为")
				}
			} else if err == nil || fact.Complete || result.Evidence.Quality == common.EvidenceQualityValid {
				t.Fatalf("合取反例被接受：%s %+v", scenario, fact)
			}
			if scenario == "old-failure" || scenario == "neighbor-compile" || scenario == "race" || scenario == "final-behavior-fails" {
				last := fact.Stages[len(fact.Stages)-1]
				if !last.KnownFailure || last.ExitCode == 0 || result.ExitCode == 0 {
					t.Fatal("已知工程失败被改成未决的 CWI 结果")
				}
			}
			if scenario == "final-behavior-fails" {
				if len(fact.Stages) != 4 || fact.Stages[0].FailureCode != "" || fact.Stages[1].FailureCode != "" || fact.Stages[2].FailureCode != "" || result.ValidationObservation == nil || !reflect.DeepEqual(result.ValidationObservation.FailedChecks, []string{checks[0].NativeCheckRef}) {
					t.Fatal("前三阶段成功替代了最后 exact CWI 行为失败")
				}
			}
			for _, stage := range fact.Stages {
				if !shellProjectRawIdentityConsistent(stage.Stdout) || !shellProjectRawIdentityConsistent(stage.Stderr) {
					t.Fatal("stage 原文输出丢失 bytes/hash")
				}
			}
			if scenario != "source-change" {
				for ref, want := range files {
					got, err := os.ReadFile(filepath.Join(root, ref))
					if err != nil || string(got) != want {
						t.Fatalf("owner 改写权威 workspace：%s", ref)
					}
				}
			}
		})
	}
}
