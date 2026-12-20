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

	modulecommon "github.com/muidea/workorch/internal/modules/blocks/shell/pkg/common"
	shellevents "github.com/muidea/workorch/internal/modules/blocks/shell/pkg/events"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

func projectExecutionFixtureWithFiles(t *testing.T, adapter string, extraFiles map[string]string, overrideCWIInput ...string) (toolchain.CommandRequest, runtimecontract.RuntimeOperationExecutionContext, runtimecontract.RuntimeValidationProofRequirementBinding) {
	t.Helper()
	root, internal := t.TempDir(), t.TempDir()
	recipe := isolatedInputRecipe()
	recipe.AdapterRef = adapter
	recipe.InputReviewProtocolRef = runtimecontract.RuntimeValidationInputReviewProtocol
	requirement := shellValidationProofRequirementForTest(t, recipe.ID, "execution-cwi")
	checks, ok := shellValidationCheckAttestations(recipe, requirement)
	if !ok {
		t.Fatal("missing exact mapping")
	}
	target := shellValidationNativeCheckTargetRef(requirement, checks...)
	inputBody := fmt.Sprintf("package checks\nimport (\"testing\"; delivery \"fixture/delivery\")\nfunc %s(t *testing.T){if delivery.Value()!=4{t.Fatal(\"wrong\")}}\n", checks[0].NativeCheckRef)
	if len(overrideCWIInput) != 0 {
		inputBody = fmt.Sprintf(overrideCWIInput[0], checks[0].NativeCheckRef)
	}
	files := map[string]string{
		"go.mod":            "module fixture\ngo 1.26\n",
		"delivery/value.go": "package delivery\nfunc Value() int {return 4}\n",
		target:              inputBody,
	}
	for k, v := range extraFiles {
		files[k] = v
	}
	var refs []string
	for ref, body := range files {
		writeNativeStructureSource(t, root, ref, body)
		refs = append(refs, ref)
	}
	slices.Sort(refs)
	manifest := shellTestWorkspaceManifestBinding("fixture-tree", refs)
	surfaces := shellValidationSurfaces([]runtimecontract.RuntimeValidationRecipe{recipe}, []runtimecontract.RuntimeValidationRecipe{recipe}, []runtimecontract.RuntimeValidationRecipe{recipe}, []runtimecontract.RuntimeValidationProofRequirement{requirement}, manifest, "policy", root)
	if len(surfaces) != 1 || len(surfaces[0].ProofRequirementBindings) != 1 {
		t.Fatalf("expected ready project surface, got %+v", surfaces)
	}
	binding := surfaces[0].ProofRequirementBindings[0]
	request := toolchain.CommandRequest{
		WorkspaceID: "ws", RunID: "run", StepID: "dispatch/op",
		WorkspaceDeliverableDirectory: root, WorkspaceInternalDirectory: internal,
		ValidationRecipeID: recipe.ID, ValidationRecipes: []runtimecontract.RuntimeValidationRecipe{recipe},
		Command: recipe.Command, Args: recipe.Args, TimeoutMillis: 60000,
		TargetRefs: []string{target}, ValidationScopeTargetRefs: refs,
		ValidationCheckAttestations: checks, ValidationProofBinding: binding,
		ManagedValidation: runtimecontract.RuntimeManagedValidation{RuntimeManaged: true, Kind: runtimecontract.RuntimeBlockKindManagedValidationSession},
	}
	if err := instrumentManagedValidationNativeChecks(&request); err != nil {
		t.Fatal(err)
	}
	execution := runtimecontract.RuntimeOperationExecutionContext{
		WorkspaceID: request.WorkspaceID, RunID: request.RunID, DispatchID: "dispatch", OperationID: "op",
		WorkspaceDeliverableDirectory: root, WorkspaceInternalDirectory: internal,
		Execution: runtimecontract.RuntimeOperationExecutionEnvelope{
			ExecutionKey:        runtimecontract.StableRuntimeOperationExecutionKey(request.WorkspaceID, request.RunID, "dispatch", "op"),
			Fence:               1,
			OperationHash:       "private-fixture-hash",
			AuthorityHash:       "private-fixture-authority",
			ExpectedEffectScope: runtimecontract.RuntimeEffectEphemeralSession,
			IdempotencyClass:    runtimecontract.RuntimeOperationIdempotencyAtMostOnce,
		},
	}
	return request, execution, binding
}

func TestProjectTestGoVetFailureOnDeliverableTestRoutesToSourceCompileFailed(t *testing.T) {
	proxyTestBody := "package delivery\nimport (\"fmt\"; \"testing\")\nfunc TestProxy(t *testing.T){ if fmt.Sprint(string(10)) == \"\" { t.Fatal(\"empty\") } }\n"
	request, execution, binding := projectExecutionFixtureWithFiles(t, modulecommon.ValidationRecipeAdapterProjectMultiFailureDiagnostic, map[string]string{
		"delivery/proxy_test.go": proxyTestBody,
	})
	result, err := NewRuntimeAdapter().executeShellProjectConjunction(context.Background(), request, execution)
	if err == nil || result.Conjunction == nil || result.Conjunction.Complete {
		t.Fatalf("expected project-test vet failure, got err=%v conjunction=%+v", err, result.Conjunction)
	}
	diag := result.Result.ValidationFailureDiagnostic
	if diag == nil || diag.Class != runtimecontract.ValidationDiagnosticBuildFailed ||
		diag.OwnerCode != modulecommon.ValidationDiagnosticCodeSourceCompileFailed ||
		diag.RecommendedEvidenceTargetType != runtimecontract.ValidationEvidenceTargetFailureSurface ||
		diag.Stage != "project-test" || !reflect.DeepEqual(diag.TargetRefs, []string{"delivery/proxy_test.go"}) || diag.TargetRejection != nil {
		t.Fatalf("unexpected diagnostic for deliverable test vet failure: %+v", diag)
	}
	if len(diag.FailureLocations) == 0 || diag.FailureLocations[0].TargetRef != "delivery/proxy_test.go" || diag.FailureLocations[0].Line != 3 {
		t.Fatalf("expected FailureLocations for delivery/proxy_test.go:3, got %+v", diag.FailureLocations)
	}
	refs, valid, rejection := shellFailureTargetCandidateUnion(result.Result, "deliverable_implementation", request.ValidationScopeTargetRefs)
	if !valid || !reflect.DeepEqual(refs, []string{"delivery/proxy_test.go"}) || rejection != nil {
		t.Fatalf("deliverable test compile failure lost candidate targets: refs=%v valid=%t rejection=%+v", refs, valid, rejection)
	}
	ctx := runtimecontract.RuntimeOperationExecutionContext{
		WorkspaceID: "ws", RunID: "run", DispatchID: "dispatch", OperationID: "op",
		Transaction: runtimecontract.AuthorityTransaction{AuthoritySnapshotID: "authority"},
	}
	obs := shellValidationFailureObservation(ctx, shellevents.RuntimeExecutionAuthorization{TargetRole: "deliverable_implementation", ValidationScopeTargetRefs: request.ValidationScopeTargetRefs}, *diag)
	if obs == nil || !reflect.DeepEqual(obs.CandidateTargetRefs, []string{"delivery/proxy_test.go"}) {
		t.Fatalf("deliverable test compile failure missing repair observation: %+v", obs)
	}
	conj := result.Result.ValidationObservation.ExecutionConjunction
	if conj == nil || len(conj.Stages) != 2 || len(conj.Stages[1].FailedBuildInputRefs) != 0 {
		t.Fatalf("deliverable test unexpectedly populated FailedBuildInputRefs: %+v", conj)
	}
	if err := runtimecontract.ValidateRuntimeValidationDiagnosticFailureObservation(result.Result.Evidence.Validation, binding, request.ValidationScopeTargetRefs, obs, diag); err != nil {
		t.Fatalf("contract rejected deliverable test build diagnostic: %v", err)
	}
}

func TestProjectTestHelperOnlyTestFileCompileFailureRoutesToSourceCompileFailed(t *testing.T) {
	helperBody := "package delivery\nfunc helperValue() int { return missingHelperSymbol }\n"
	okTestBody := "package delivery\nimport \"testing\"\nfunc TestOK(t *testing.T){ if Value() != 4 { t.Fatal(\"bad\") } }\n"
	request, execution, binding := projectExecutionFixtureWithFiles(t, modulecommon.ValidationRecipeAdapterProjectMultiFailureDiagnostic, map[string]string{
		"delivery/helper_test.go": helperBody,
		"delivery/ok_test.go":     okTestBody,
	})
	result, err := NewRuntimeAdapter().executeShellProjectConjunction(context.Background(), request, execution)
	if err == nil || result.Conjunction == nil {
		t.Fatalf("expected helper_test compile failure, got err=%v", err)
	}
	diag := result.Result.ValidationFailureDiagnostic
	if diag == nil || diag.OwnerCode != modulecommon.ValidationDiagnosticCodeSourceCompileFailed ||
		diag.RecommendedEvidenceTargetType != runtimecontract.ValidationEvidenceTargetFailureSurface ||
		!reflect.DeepEqual(diag.TargetRefs, []string{"delivery/helper_test.go"}) || len(diag.FailureLocations) == 0 || diag.FailureLocations[0].TargetRef != "delivery/helper_test.go" {
		t.Fatalf("unexpected helper_test diagnostic: %+v", diag)
	}
	conj := result.Result.ValidationObservation.ExecutionConjunction
	if conj == nil || len(conj.Stages[1].FailedBuildInputRefs) != 0 {
		t.Fatalf("deliverable helper_test.go unexpectedly populated FailedBuildInputRefs: %+v", conj)
	}
	ctx := runtimecontract.RuntimeOperationExecutionContext{
		WorkspaceID: "ws", RunID: "run", DispatchID: "dispatch", OperationID: "op",
		Transaction: runtimecontract.AuthorityTransaction{AuthoritySnapshotID: "authority"},
	}
	obs := shellValidationFailureObservation(ctx, shellevents.RuntimeExecutionAuthorization{TargetRole: "deliverable_implementation", ValidationScopeTargetRefs: request.ValidationScopeTargetRefs}, *diag)
	if err := runtimecontract.ValidateRuntimeValidationDiagnosticFailureObservation(result.Result.Evidence.Validation, binding, request.ValidationScopeTargetRefs, obs, diag); err != nil {
		t.Fatalf("contract rejected helper_test source build diagnostic: %v", err)
	}
}

func TestStage3ReviewedInputBuildFailureRoutesToInputCompileFailedWithoutDuplicatingFailedSourceInputs(t *testing.T) {
	request, execution, binding := projectExecutionFixtureWithFiles(
		t,
		modulecommon.ValidationRecipeAdapterProjectMultiFailureDiagnostic,
		nil,
		"package checks\nimport (\"testing\"; delivery \"fixture/delivery\")\nfunc %s(t *testing.T){if delivery.MissingExportedFunc()!=4{t.Fatal(\"wrong\")}}\n",
	)
	result, err := NewRuntimeAdapter().executeShellProjectConjunction(context.Background(), request, execution)
	if err == nil || result.Conjunction == nil {
		t.Fatalf("expected Stage 3 compile failure, got err=%v", err)
	}
	diag := result.Result.ValidationFailureDiagnostic
	if diag == nil || diag.Stage != "reviewed-cwi-behavior" ||
		diag.Class != runtimecontract.ValidationDiagnosticBuildFailed ||
		diag.OwnerCode != modulecommon.ValidationDiagnosticCodeInputCompileFailed ||
		diag.RecommendedEvidenceTargetType != runtimecontract.ValidationEvidenceTargetValidationInput ||
		len(diag.TargetRefs) != 0 || len(diag.FailureLocations) == 0 ||
		!strings.HasPrefix(diag.FailureLocations[0].TargetRef, "workorch_validation/project/") {
		t.Fatalf("unexpected Stage 3 build input diagnostic: %+v", diag)
	}
	conj := result.Result.ValidationObservation.ExecutionConjunction
	if conj == nil || len(conj.FailedSourceInputs) != 0 {
		t.Fatalf("CWI reviewed input should stay in Binding.InputReview.Files without duplicating into FailedSourceInputs: %+v", conj)
	}
	if err := runtimecontract.ValidateRuntimeValidationDiagnosticFailureObservation(result.Result.Evidence.Validation, binding, request.ValidationScopeTargetRefs, nil, diag); err != nil {
		t.Fatalf("Stage 3 protected input compile failure rejected by contract: %v", err)
	}
}

func TestBuildDiagnosticsPrioritizeDeliverableImplHandleOverCapacityAndIsolateCrossCWI(t *testing.T) {
	req, _, _ := projectExecutionFixtureWithFiles(t, modulecommon.ValidationRecipeAdapterProjectMultiFailureDiagnostic, nil)

	// 1. Mixed deliverable *.go + *.test.go + orphan workorch_validation harness -> selects ONLY deliverable.go.
	mixedOut := toolchain.CommandResult{
		Command: "go", Args: []string{"test", "-json", "./cmd/..."}, ExitCode: 1, Stage: "project-test", WorkingDirectory: req.WorkspaceDeliverableDirectory,
		GoTestJSONFacts: &toolchain.GoTestJSONFacts{
			HasBuildOutput: true,
			DiagnosticRecords: []toolchain.GoTestJSONDiagnosticRecord{
				{Action: "build-output", Package: "fixture/delivery", Output: "delivery/value.go:2:1: undefined: BadImpl\n"},
				{Action: "build-output", Package: "fixture/delivery", Output: "delivery/proxy_test.go:3:1: conversion from untyped int to string\n"},
				{Action: "build-output", Package: "fixture/orphan", Output: "workorch_validation/project/0000000000000000000000000000000000000000000000000000000000000000/input_test.go:1:1: syntax error\n"},
			},
		},
	}
	reqMixed := req
	reqMixed.ValidationScopeTargetRefs = append(append([]string(nil), req.ValidationScopeTargetRefs...),
		"delivery/proxy_test.go",
		"workorch_validation/project/0000000000000000000000000000000000000000000000000000000000000000/input_test.go",
	)
	attachShellValidationFailureDiagnostic(&mixedOut, reqMixed, "go", 1, false, false, errors.New("exit status 1"))
	d := mixedOut.ValidationFailureDiagnostic
	if d == nil || d.OwnerCode != modulecommon.ValidationDiagnosticCodeSourceCompileFailed ||
		d.RecommendedEvidenceTargetType != runtimecontract.ValidationEvidenceTargetFailureSurface ||
		!reflect.DeepEqual(d.TargetRefs, []string{"delivery/proxy_test.go", "delivery/value.go"}) || len(mixedOut.ProtectedBuildInputTargetRefs) != 0 {
		t.Fatalf("mixed build diagnostic did not isolate workorch_validation cleanly: %+v protected=%v", d, mixedOut.ProtectedBuildInputTargetRefs)
	}

	// 2. Over-capacity deliverable build errors (>16) under project protocol -> validation_output + FailureLocations (no TargetRejection).
	var stderrLines strings.Builder
	var refs []string
	for i := 0; i < 18; i++ {
		ref := fmt.Sprintf("delivery/part-%02d.go", i)
		refs = append(refs, ref)
		fmt.Fprintf(&stderrLines, "%s:1:1: undefined: sym%d\n", ref, i)
	}
	overBuildOut := toolchain.CommandResult{
		Command: "go", Args: []string{"build", "./..."}, ExitCode: 1, Stage: "project-build", WorkingDirectory: req.WorkspaceDeliverableDirectory,
		Stderr: stderrLines.String(),
	}
	reqOver := req
	reqOver.ValidationScopeTargetRefs = append(append([]string(nil), req.ValidationScopeTargetRefs...), refs...)
	attachShellValidationFailureDiagnostic(&overBuildOut, reqOver, "go", 1, false, false, errors.New("exit status 1"))
	d = overBuildOut.ValidationFailureDiagnostic
	if d == nil || d.OwnerCode != modulecommon.ValidationDiagnosticCodeSourceCompileFailed ||
		d.RecommendedEvidenceTargetType != runtimecontract.ValidationEvidenceTargetValidationOutput ||
		len(d.TargetRefs) != 0 || d.TargetRejection != nil || len(d.FailureLocations) != runtimecontract.RuntimeValidationFailureLocationMaxCount {
		t.Fatalf("over-capacity build did not degrade cleanly to validation_output with bounded locations: %+v", d)
	}

	// 3. Over-capacity project workspaceBehavior (>16) -> validation_test_failure_unattributed + validation_output + FailureLocations.
	behaviorRefs := make([]string, 18)
	for i := range behaviorRefs {
		behaviorRefs[i] = fmt.Sprintf("delivery/beh-%02d.go", i)
	}
	overBehOut := toolchain.CommandResult{
		Command: "go", Args: []string{"test", "./..."}, ExitCode: 1, Stage: "reviewed-cwi-behavior",
		WorkspaceBehaviorTargetRefs: behaviorRefs,
		ValidationObservation: &runtimecontract.RuntimeValidationObservation{
			CheckFailures: []runtimecontract.RuntimeValidationCheckFailure{
				{CheckRef: req.ValidationCheckAttestations[0].NativeCheckRef, TargetRef: req.TargetRefs[0], Line: 4, AssertionText: "expected 4, got 3"},
			},
		},
	}
	reqBeh := req
	reqBeh.ValidationEvidence = runtimecontract.RuntimeValidationEvidence{DiagnosticClass: runtimecontract.ValidationDiagnosticTestFailed}
	reqBeh.ValidationScopeTargetRefs = append(append([]string(nil), req.ValidationScopeTargetRefs...), behaviorRefs...)
	attachShellValidationFailureDiagnostic(&overBehOut, reqBeh, "go", 1, false, false, errors.New("exit status 1"))
	d = overBehOut.ValidationFailureDiagnostic
	if d == nil || d.OwnerCode != "validation_test_failure_unattributed" ||
		d.RecommendedEvidenceTargetType != runtimecontract.ValidationEvidenceTargetValidationOutput ||
		len(d.TargetRefs) != 0 || d.TargetRejection != nil || len(d.FailureLocations) != 1 {
		t.Fatalf("over-capacity project behavior did not degrade cleanly: %+v", d)
	}

	// 4. Cross-CWI orphan workorch_validation build error is never surfaced in protectedBuildInputTargetRefs.
	orphanOut := toolchain.CommandResult{
		Command: "go", Args: []string{"test", "-json", "./..."}, ExitCode: 1, Stage: "project-test", WorkingDirectory: req.WorkspaceDeliverableDirectory,
		GoTestJSONFacts: &toolchain.GoTestJSONFacts{
			HasBuildOutput: true,
			DiagnosticRecords: []toolchain.GoTestJSONDiagnosticRecord{
				{Action: "build-output", Package: "fixture/orphan", Output: "workorch_validation/project/0000000000000000000000000000000000000000000000000000000000000000/input_test.go:1:1: syntax error\n"},
			},
		},
	}
	orphanReq := req
	orphanReq.ValidationScopeTargetRefs = []string{"go.mod", "workorch_validation/project/0000000000000000000000000000000000000000000000000000000000000000/input_test.go"}
	attachShellValidationFailureDiagnostic(&orphanOut, orphanReq, "go", 1, false, false, errors.New("exit status 1"))
	if len(orphanOut.ProtectedBuildInputTargetRefs) != 0 || (orphanOut.ValidationFailureDiagnostic != nil && len(orphanOut.ValidationFailureDiagnostic.TargetRefs) != 0) {
		t.Fatalf("cross-CWI orphan leaked into protected targets: %+v %v", orphanOut.ValidationFailureDiagnostic, orphanOut.ProtectedBuildInputTargetRefs)
	}
	_ = os.ErrInvalid
	_ = filepath.Separator
}

func TestProjectMultiFailureOverCapacityPreservesFailureLocations(t *testing.T) {
	extra := map[string]string{}
	for i := 1; i <= 6; i++ {
		extra[fmt.Sprintf("delivery/f%d_test.go", i)] = fmt.Sprintf("package delivery\nimport \"testing\"\nfunc TestFail%d(t *testing.T){ t.Fatal(\"fail-%d\") }\n", i, i)
	}
	req, execCtx, _ := projectExecutionFixtureWithFiles(t, modulecommon.ValidationRecipeAdapterProjectMultiFailureDiagnostic, extra)
	result, err := NewRuntimeAdapter().executeShellProjectConjunction(context.Background(), req, execCtx)
	if err == nil {
		t.Fatal("expected over-capacity test failure")
	}
	d := result.Result.ValidationFailureDiagnostic
	if d == nil || d.Unavailability != runtimecontract.ValidationDiagnosticCapacityExceeded ||
		d.OwnerCode != "validation_failure_sources_over_capacity" || len(d.FailureLocations) == 0 {
		t.Fatalf("expected validation_failure_sources_over_capacity with FailureLocations, got %+v", d)
	}
	if len(result.Result.ValidationObservation.ExecutionConjunction.FailedSourceInputs) == 0 {
		t.Fatal("expected FailedSourceInputs preserved on over-capacity test failure")
	}
}

func TestBuildDiagnosticsOverCapacityDeliverableTestsDegradesCleanly(t *testing.T) {
	extra := map[string]string{}
	for i := 1; i <= runtimecontract.RuntimeFailureTargetObservationMaxTargetRefs+1; i++ {
		extra[fmt.Sprintf("delivery/vetfail_%02d_test.go", i)] = fmt.Sprintf(
			"package delivery\nimport \"testing\"\nfunc TestVetOverCapacity%02d(t *testing.T) { _ = string(%d) }\n",
			i, i,
		)
	}
	req, execCtx, _ := projectExecutionFixtureWithFiles(t, modulecommon.ValidationRecipeAdapterProjectMultiFailureDiagnostic, extra)
	result, err := NewRuntimeAdapter().executeShellProjectConjunction(context.Background(), req, execCtx)
	if err == nil {
		t.Fatal("expected over-capacity deliverable test build failure")
	}
	d := result.Result.ValidationFailureDiagnostic
	if d == nil ||
		d.Class != runtimecontract.ValidationDiagnosticBuildFailed ||
		d.OwnerCode != modulecommon.ValidationDiagnosticCodeSourceCompileFailed ||
		d.RecommendedEvidenceTargetType != runtimecontract.ValidationEvidenceTargetValidationOutput {
		t.Fatalf("expected validation_source_compile_failed with validation_output for >16 deliverable test files, got %+v", d)
	}
	if len(d.TargetRefs) != 0 || len(result.Result.ProtectedBuildInputTargetRefs) != 0 {
		t.Fatalf("over-capacity build diagnostic leaked targets: targetRefs=%v protected=%v", d.TargetRefs, result.Result.ProtectedBuildInputTargetRefs)
	}
	if len(d.FailureLocations) == 0 || len(d.FailureLocations) > runtimecontract.RuntimeValidationFailureLocationMaxCount {
		t.Fatalf("expected bounded non-empty FailureLocations on over-capacity deliverable test build failure, got %+v", d.FailureLocations)
	}
}
