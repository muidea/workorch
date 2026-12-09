package runtime

import (
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	magicevent "github.com/muidea/magicCommon/event"
	activationcore "github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/activationcore"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/activationports"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/appmodelcore"
	filebiz "github.com/muidea/workorch/internal/modules/blocks/file/biz"
	fileevents "github.com/muidea/workorch/internal/modules/blocks/file/pkg/events"
	shellbiz "github.com/muidea/workorch/internal/modules/blocks/shell/biz"
	shellevents "github.com/muidea/workorch/internal/modules/blocks/shell/pkg/events"
	orchestratorevents "github.com/muidea/workorch/internal/modules/kernel/orchestrator/pkg/events"
	workspacemodel "github.com/muidea/workorch/internal/modules/kernel/workspace/pkg/models"
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/definitionconfiguration"
	"github.com/muidea/workorch/internal/pkg/workorchdefaults"
	"github.com/muidea/workorch/internal/pkg/workorcheventpayload"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

// TestBuiltinSoftwareDevAllManagedCWIsCloseThroughTypedNativeProofPipeline
// proves the default Profile's complete, actually compiled managed-validation
// set. Application seals an exact requirement per CWI; Shell publishes an
// owner-native preparation; File creates exactly that target; Shell reobserves
// and attests the native check; only then can the pure receipt matcher match it.
// This is owner-protocol calibration, not semantic binding admission. The
// independent input-review transaction is covered by the drive mainline tests.
// Neither Orchestrator nor the provider interprets Go, test names, or stdout.
func TestBuiltinSoftwareDevAllManagedCWIsCloseThroughTypedNativeProofPipeline(t *testing.T) {
	t.Run("ready_inputs", func(t *testing.T) {
		for i := 0; i < len(builtinSoftwareDevDoDItems(t))+1; i++ {
			t.Run(fmt.Sprintf("requirement-%02d", i+1), func(t *testing.T) { runDefaultNativeProofPipeline(t, false, i) })
		}
	})
	t.Run("create_only_conjunctive_input", func(t *testing.T) { runDefaultNativeProofPipeline(t, true, len(builtinSoftwareDevDoDItems(t))) })
}

func runDefaultNativeProofPipeline(t *testing.T, supplementFirst bool, selected int) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go is not available")
	}
	ctx := context.Background()
	hub := magicevent.NewHub(32)
	t.Cleanup(func() { hub.Terminate(ctx) })
	registerDefaultNativeProofReceiptOwner(t, hub)

	fileOwner, err := filebiz.New(hub, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := fileOwner.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { fileOwner.Teardown(ctx) })
	shellOwner, err := shellbiz.New(hub, nil, shellbiz.Dependencies{RuntimeAdapter: shellbiz.NewRuntimeAdapter()})
	if err != nil {
		t.Fatal(err)
	}
	if err := shellOwner.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { shellOwner.Teardown(ctx) })

	bootstrap := builtinSoftwareDevNativeProofBootstrap(t)
	workspaceID := common.WorkspaceID("workspace-default-native-proof")
	runID := common.RunID("run-default-native-proof")
	facts, err := bootstrap.InitialFacts(workspaceID, runID)
	if err != nil {
		t.Fatal(err)
	}
	aggregate := RuntimeAggregate{
		ResultFeedbackVersion: runtimecontract.RuntimeResultFeedbackVersionCurrent,
		Definition:            bootstrap.Definition,
		Facts:                 facts,
		Decision: runtimecontract.RuntimeDecision{AuthoritySnapshot: runtimecontract.AuthoritySnapshot{
			ID: "authority-default-native-proof",
		}},
	}
	requirements, err := runtimecontract.CompileRuntimeValidationProofRequirements(
		bootstrap.Definition.Revision,
		bootstrap.DefinitionSeed.CoverageItems,
		bootstrap.DefinitionFocuses,
	)
	if err != nil {
		t.Fatal(err)
	}
	if len(requirements) != len(builtinSoftwareDevDoDItems(t))+1 {
		t.Fatalf("default managed proof set = %d, want DoD+validation_report=%d", len(requirements), len(builtinSoftwareDevDoDItems(t))+1)
	}

	// Calibrate every compiled CWI in its own real project. This does not
	// claim a fullflow or large-corpus acceptance; the Shell output and input
	// bounds are unchanged, and each fixture still runs all four stages.
	requirements = requirements[selected : selected+1]

	workspaceDirectory := t.TempDir()
	workspaceInternalDirectory := t.TempDir()
	manifestPrerequisite := runtimecontract.RuntimePrerequisite{
		ID: "manifest:default-native-proof", Kind: runtimecontract.PrerequisiteKindManifest,
		OwnerModuleID: runtimecontract.RuntimeModuleFile,
	}
	shellPrerequisite := runtimecontract.RuntimePrerequisite{
		ID: "operation_admissibility:default-native-proof", Kind: runtimecontract.PrerequisiteKindOperationAdmissibility,
		OwnerModuleID:        runtimecontract.RuntimeModuleShell,
		RequiredCapabilities: []string{runtimecontract.RuntimeBlockKindManagedValidationSession},
	}
	initialManifest := sendObservedManifest(t, ctx, hub, aggregate, manifestPrerequisite, workspaceDirectory)
	initial := acquireObservedShellValidationCatalog(
		t, ctx, hub, aggregate, shellPrerequisite, workspaceDirectory, initialManifest, nil, requirements,
	)
	if err := runtimecontract.ValidateRuntimeValidationProofRequirementCatalogApplicability(
		requirements, []runtimecontract.RuntimeOperationAdmissibility{initial.Acquisition.Admissibility},
	); err != nil {
		t.Fatalf("initial default proof applicability: %v", err)
	}
	preparations := defaultNativeProofPreparations(t, initial.Acquisition.Admissibility, requirements)
	preparedTargets := make(map[string]string, len(requirements))
	for _, requirement := range requirements {
		preparation := preparations[requirement.Hash]
		prospectiveTargets := []string{"go.mod", preparation.TargetRef}
		if !runtimecontract.RuntimeProspectiveTargetsSatisfyConstraint(
			prospectiveTargets,
			preparation.ProspectiveTargetSatisfactionConstraint,
		) {
			t.Fatalf("File target set %v does not satisfy Shell preparation %q: %+v", prospectiveTargets, requirement.Hash, preparation)
		}
	}

	executeFileWrite := func(operation runtimecontract.RuntimeOperation, dispatchID string) runtimecontract.RuntimeOperationReceipt {
		sealed, err := fileevents.SealRuntimeOperation(operation)
		if err != nil {
			t.Fatal(err)
		}
		response := sendDefaultNativeProofFileWrite(t, ctx, hub, fileevents.ExecuteFileWriteOperationCommand{
			RuntimeOperationExecutionContext: runtimecontract.RuntimeOperationExecutionContext{
				Execution:   defaultNativeProofExecutionEnvelope(workspaceID, runID, dispatchID, operation, nil),
				WorkspaceID: workspaceID, RunID: runID, DispatchID: dispatchID,
				Transaction: runtimecontract.AuthorityTransaction{AuthoritySnapshotID: aggregate.Decision.AuthoritySnapshot.ID, DefinitionRevision: aggregate.Facts.DefinitionRevision, RequiredOutputHash: "required-output-default-native-proof"},
				OperationID: operation.ID, TargetRefs: append([]string(nil), operation.TargetRefs...),
				EvidenceKind: runtimecontract.EvidenceKindStateChange, WorkspaceDeliverableDirectory: workspaceDirectory,
			},
			SealedOperation: sealed,
		})
		if response.Receipt.Outcome != runtimecontract.RuntimeOperationOutcomeAccepted || !response.Receipt.Changed {
			t.Fatalf("File preparation %q receipt = %+v", operation.ID, response.Receipt)
		}
		return response.Receipt
	}

	// Start from an empty workspace. The module root is not a harness shortcut:
	// it is one of the exact targets in every Shell-authored all-of preparation,
	// and File is the only component that creates it.
	moduleOperation := defaultNativeProofModuleFileOperation()
	moduleReceipt := executeFileWrite(moduleOperation, "dispatch-default-proof-file-module")
	if len(moduleReceipt.TargetRefs) != 1 || moduleReceipt.TargetRefs[0] != "go.mod" {
		t.Fatalf("File module preparation did not attest Shell's exact module target: %+v", moduleReceipt)
	}
	// 夹具校准 owner 协议，不自证任意模板语义；实际交付入口独立于验证输入，
	// 必须在当前默认 project-conjunction adapter 的完整四阶段合同下真实执行。
	subject := "package fixture\nfunc DeliveredValue() int { return 4 }\n"
	executeFileWrite(runtimecontract.RuntimeOperation{ID: "fixture-subject", Kind: runtimecontract.StepKindFileWrite, TargetRefs: []string{"fixture.go"},
		Parameters: []runtimecontract.OperationParameter{{Name: "content", String: &subject}}}, "dispatch-fixture-subject")

	// Each File operation is one exact owner-authored prospective target. A
	// provider may return the set as several operations in one candidate, but it
	// cannot merge targets or invent native-check identities.
	for index, requirement := range requirements {
		preparation := preparations[requirement.Hash]
		operation := defaultNativeProofFileOperation(requirement, preparation, index)
		if supplementFirst && index == 0 {
			weak := "package workorch_validation\nimport (\"testing\"; \"strings\")\n"
			if len(preparation.CheckAttestations) > 1 {
				weak = "package workorch_validation\nimport (\"testing\"; \"strings\"; subject \"example.com/workorch-default-native-proof\")\n"
			}
			for checkIndex, check := range preparation.CheckAttestations {
				if checkIndex > 0 {
					weak += fmt.Sprintf("func %s(t *testing.T) { if subject.DeliveredValue() != 4 { t.Fatal(\"delivery\") } }\n", check.NativeCheckRef)
					continue
				}
				weak += fmt.Sprintf("func %s(t *testing.T) { if !strings.Contains(\"contract\", \"contract\") { t.Fatal(\"missing contract\") } }\n", check.NativeCheckRef)
			}
			operation.Parameters = []runtimecontract.OperationParameter{{Name: "content", String: &weak}}
		}
		dispatchID := fmt.Sprintf("dispatch-default-proof-file-%02d", index+1)
		receipt := executeFileWrite(operation, dispatchID)
		if len(receipt.TargetRefs) != 1 || receipt.TargetRefs[0] != preparation.TargetRef {
			t.Fatalf("File preparation %q did not attest the exact Shell target: receipt=%+v preparation=%+v", requirement.Hash, receipt, preparation)
		}
		preparedTargets[requirement.Hash] = receipt.TargetRefs[0]
	}

	observedManifest := sendObservedManifest(t, ctx, hub, aggregate, manifestPrerequisite, workspaceDirectory)
	reobserved := acquireObservedShellValidationCatalog(
		t, ctx, hub, aggregate, shellPrerequisite, workspaceDirectory, observedManifest, observedManifest.Manifest.TargetRefs, requirements,
	)
	catalog := reobserved.Acquisition.Admissibility.Normalized()
	if err := runtimecontract.ValidateRuntimeValidationProofRequirementCatalogApplicability(
		requirements, []runtimecontract.RuntimeOperationAdmissibility{catalog},
	); err != nil {
		t.Fatalf("reobserved default proof applicability: %v", err)
	}

	focusByCoverage := make(map[common.CoverageWorkItemID]runtimecontract.RuntimeDefinitionFocus, len(requirements))
	for _, focus := range bootstrap.DefinitionFocuses {
		if len(focus.CoverageWorkItemIDs) == 1 &&
			containsDefaultNativeProofString(focus.RequiredEvidenceKinds, runtimecontract.EvidenceKindValidation) &&
			containsDefaultNativeProofString(focus.AcceptedStepKinds, runtimecontract.RuntimeBlockKindManagedValidationSession) {
			coverageID := focus.CoverageWorkItemIDs[0]
			if _, duplicate := focusByCoverage[coverageID]; duplicate {
				t.Fatalf("default managed CWI %q has duplicate Definition focuses", coverageID)
			}
			focusByCoverage[coverageID] = focus
		}
	}
	var firstReceipt runtimecontract.RuntimeOperationReceipt
	var firstBinding runtimecontract.CoverageEvidenceBinding
	var firstOperation runtimecontract.RuntimeOperation
	additionalInputRef := ""
	for index, requirement := range requirements {
		surface, ownerBinding, found := runtimecontract.RuntimeValidationSurfaceForProofRequirement(catalog.ValidationSurfaces, requirement)
		if !found {
			t.Fatalf("reobserved catalog has no exact ready binding for %q: %+v", requirement.Hash, catalog.ValidationSurfaces)
		}
		if len(ownerBinding.CheckAttestations) != len(requirement.RequiredCheckRefs) || ownerBinding.CheckAttestations[0].ObservationProtocolRef != "shell/go-test-json/project-multi-failure-behavior" || ownerBinding.CheckAttestations[0].ExecutionStagesHash == "" || ownerBinding.CheckAttestations[0].SupplementalNativeCheckRef != "" || ownerBinding.InputReview == nil || ownerBinding.InputReview.ProtocolRef != runtimecontract.RuntimeValidationInputReviewProtocol || ownerBinding.InputReview.DiagnosticSourceContractRef != runtimecontract.RuntimeValidationDiagnosticSourceReviewV1 || ownerBinding.InputReview.ValidateAgainstBinding(ownerBinding) != nil {
			t.Fatalf("default adapter did not publish an exact conjunctive review subject: %+v", ownerBinding)
		}
		// The current adapter reviews the complete current test corpus, including neighboring
		// requirement packages, rather than only this one package plus go.mod.
		wantInputs := []string{"go.mod"}
		for _, target := range preparedTargets {
			wantInputs = append(wantInputs, target)
		}
		wantSourceCount := 0
		for _, preparation := range preparations {
			wantSourceCount += len(preparation.CheckAttestations)
		}
		if additionalInputRef != "" {
			wantInputs = append(wantInputs, additionalInputRef)
			wantSourceCount++
		}
		slices.Sort(wantInputs)
		var actualInputs []string
		for _, file := range ownerBinding.InputReview.Files {
			actualInputs = append(actualInputs, file.TargetRef)
		}
		if !slices.Equal(actualInputs, wantInputs) || len(ownerBinding.InputReview.DiagnosticSources) != wantSourceCount {
			t.Fatalf("default review lost original input/source inventory: inputs=%v sources=%+v", actualInputs, ownerBinding.InputReview.DiagnosticSources)
		}
		focus, found := focusByCoverage[requirement.CoverageWorkItemID]
		if !found {
			t.Fatalf("default proof requirement %q has no exact focus", requirement.Hash)
		}
		preparedTarget := preparedTargets[requirement.Hash]
		coverageBinding, semanticFocus := defaultNativeProofCoverageBinding(t, focus, requirement, ownerBinding, preparedTarget)
		recipeID := ownerBinding.ValidationRecipeID
		operation := runtimecontract.RuntimeOperation{
			ID:          fmt.Sprintf("validate-default-proof-%02d", index+1),
			Kind:        runtimecontract.RuntimeBlockKindManagedValidationSession,
			BindingRefs: []string{coverageBinding.ID},
			TargetRefs:  []string{preparedTarget},
			Parameters:  []runtimecontract.OperationParameter{{Name: "recipeId", String: &recipeID}},
		}
		executeBoundValidation := func(dispatchID string) shellevents.ExecuteOperationResult {
			sealed, err := shellevents.SealRuntimeOperation(operation, catalog, shellevents.RuntimeExecutionSealInput{
				CatalogObservation:        reobserved.Acquisition.Observation,
				TargetRole:                semanticFocus.TargetRole,
				ValidationScopeTargetRefs: append([]string(nil), catalog.TargetRefs...),
				EvidencePolicies:          bootstrap.Activation.EvidencePolicies,
				ValidationProofBinding:    ownerBinding,
			})
			if err != nil {
				t.Fatalf("seal default native proof %q on surface %q: %v", requirement.Hash, surface.ID, err)
			}
			return sendObservedShellExecution(t, ctx, hub, shellevents.ExecuteOperationCommand{
				RuntimeOperationExecutionContext: runtimecontract.RuntimeOperationExecutionContext{
					Execution:   defaultNativeProofExecutionEnvelope(workspaceID, runID, dispatchID, operation, &catalog),
					WorkspaceID: workspaceID, RunID: runID, DispatchID: dispatchID,
					Transaction: runtimecontract.AuthorityTransaction{AuthoritySnapshotID: aggregate.Decision.AuthoritySnapshot.ID, DefinitionRevision: aggregate.Facts.DefinitionRevision, RequiredOutputHash: "required-output-default-native-proof"},
					OperationID: operation.ID, TargetRefs: append([]string(nil), operation.TargetRefs...), EvidenceKind: runtimecontract.EvidenceKindValidation,
					WorkspaceDeliverableDirectory: workspaceDirectory,
					WorkspaceInternalDirectory:    workspaceInternalDirectory,
				},
				SealedOperation: sealed,
			})
		}
		response := executeBoundValidation(fmt.Sprintf("dispatch-default-proof-shell-%02d", index+1))
		if supplementFirst && index == 0 {
			if response.Receipt.Outcome != runtimecontract.RuntimeOperationOutcomeRejected || response.Receipt.Feedback == nil || response.Receipt.Feedback.OriginalDiagnostic == nil || response.Receipt.Feedback.OriginalDiagnostic.ValidationDiagnostic == nil {
				t.Fatalf("weak input was not rejected with typed diagnostic: %+v", response.Receipt)
			}
			diagnostic := response.Receipt.Feedback.OriginalDiagnostic.ValidationDiagnostic
			addition := diagnostic.InputAddition
			if addition.ContentContractRef != "shell/go-test-input/project-supplement/v1" {
				t.Fatalf("default adapter did not publish the current entrypoint input contract: %+v", addition)
			}
			// This Shell/File owner calibration checks the create-only input contract,
			// not a Runtime repair grant. The validation_report CWI has one exact check.
			if !addition.MatchesBinding(coverageBinding) {
				t.Fatalf("create-only addition changed the original binding: %+v", addition)
			}

			originalBinding := ownerBinding.Clone()
			content := fmt.Sprintf("package workorch_validation\nimport (\"testing\"; subject \"example.com/workorch-default-native-proof\")\nfunc %s(t *testing.T) { if subject.DeliveredValue() != 4 { t.Fatal(\"delivery entry returned wrong value\") } }\n", addition.NativeCheckRef)
			created := executeFileWrite(runtimecontract.RuntimeOperation{ID: "supplement-input", Kind: runtimecontract.StepKindFileWrite, TargetRefs: []string{addition.TargetRef}, Parameters: []runtimecontract.OperationParameter{{Name: "content", String: &content}}}, "dispatch-create-supplement")
			additionalInputRef = addition.TargetRef
			if _, credit, _ := coverageEvidenceCreditForReceipt([]runtimecontract.CoverageEvidenceBinding{coverageBinding}, operation, runtimecontract.EvidenceKindValidation, &created); len(credit) != 0 {
				t.Fatal("input creation credited validation")
			}
			observedManifest = sendObservedManifest(t, ctx, hub, aggregate, manifestPrerequisite, workspaceDirectory)
			reobserved = acquireObservedShellValidationCatalog(t, ctx, hub, aggregate, shellPrerequisite, workspaceDirectory, observedManifest, observedManifest.Manifest.TargetRefs, requirements)
			catalog = reobserved.Acquisition.Admissibility.Normalized()
			_, ownerBinding, found = runtimecontract.RuntimeValidationSurfaceForProofRequirement(catalog.ValidationSurfaces, requirement)
			if !found || len(ownerBinding.CheckAttestations) != len(originalBinding.CheckAttestations) || ownerBinding.CheckAttestations[0].NativeCheckRef != originalBinding.CheckAttestations[0].NativeCheckRef || ownerBinding.CheckAttestations[0].SupplementalNativeCheckRef != addition.NativeCheckRef || ownerBinding.CheckAttestations[0].ObservationProtocolRef != originalBinding.CheckAttestations[0].ObservationProtocolRef {
				t.Fatalf("fresh owner binding replaced original instead of adding all-of: %+v", ownerBinding)
			}
			if ownerBinding.InputReview == nil || ownerBinding.InputReview.Hash == originalBinding.InputReview.Hash || len(ownerBinding.InputReview.Files) != len(wantInputs)+1 || len(ownerBinding.InputReview.DiagnosticSources) != wantSourceCount+1 {
				t.Fatal("supplement did not require a fresh complete input review")
			}
			coverageBinding, semanticFocus = defaultNativeProofCoverageBinding(t, focus, requirement, ownerBinding, preparedTarget)
			response = executeBoundValidation("dispatch-default-proof-fresh-validation")
		}

		if response.Receipt.Outcome != runtimecontract.RuntimeOperationOutcomeAccepted || response.Receipt.Evidence.Validation == nil {
			t.Fatalf("Shell native proof %q receipt = %+v", requirement.Hash, response.Receipt)
		}
		if response.Receipt.Evidence.Validation.ProofClass != runtimecontract.RuntimeValidationProofBehavioral || response.Receipt.Evidence.Validation.ValidateFailureDetails() != nil {
			t.Fatalf("real owner behavioral observation lost typed modality: %+v", response.Receipt.Evidence.Validation)
		}
		conjunction := response.Receipt.Evidence.Validation.ExecutionConjunction
		if conjunction == nil || !conjunction.Complete || len(conjunction.Stages) != 4 || conjunction.RequiredStagesHash != ownerBinding.CheckAttestations[0].ExecutionStagesHash || len(conjunction.BehaviorTargetRefs) == 0 {
			t.Fatalf("default proof did not actually complete all original stages: %+v", conjunction)
		}
		bindingRefs, coverageIDs, diagnostic := coverageEvidenceCreditForReceipt(
			[]runtimecontract.CoverageEvidenceBinding{coverageBinding}, operation,
			runtimecontract.EvidenceKindValidation, &response.Receipt,
		)
		if diagnostic != "" || len(bindingRefs) != 1 || bindingRefs[0] != coverageBinding.ID ||
			len(coverageIDs) != 1 || coverageIDs[0] != requirement.CoverageWorkItemID {
			t.Fatalf("SM-2 exact native credit %q: bindings=%v coverage=%v diagnostic=%q", requirement.Hash, bindingRefs, coverageIDs, diagnostic)
		}
		if index == 0 {
			firstReceipt, firstBinding, firstOperation = response.Receipt, coverageBinding, operation
		}
	}

	// A generic test name or raw success cannot satisfy the immutable CWI
	// marker, even when recipe and protocol are copied from a real receipt.
	generic := firstReceipt.Normalized()
	observation := generic.Evidence.Validation.Clone()
	observation.ExecutedChecks = []string{"TestGenericWorkspacePass"}
	observation.PassedChecks = []string{"TestGenericWorkspacePass"}
	observation.FailedChecks = nil
	observation.SkippedChecks = nil
	generic.Evidence.Validation = &observation
	_, genericCredit, diagnostic := coverageEvidenceCreditForReceipt(
		[]runtimecontract.CoverageEvidenceBinding{firstBinding}, firstOperation,
		runtimecontract.EvidenceKindValidation, &generic,
	)
	if len(genericCredit) != 0 || !strings.Contains(diagnostic, "validation observation does not satisfy sealed proof") {
		t.Fatalf("generic Go test incorrectly closed exact CWI: credit=%v diagnostic=%q", genericCredit, diagnostic)
	}
}

func TestBuiltinSoftwareDevCompiledTemplateMixedBehaviorAndArtifactProofPipeline(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go is not available")
	}
	ctx := context.Background()
	hub := magicevent.NewHub(32)
	t.Cleanup(func() { hub.Terminate(ctx) })
	registerDefaultNativeProofReceiptOwner(t, hub)

	fileOwner, err := filebiz.New(hub, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := fileOwner.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { fileOwner.Teardown(ctx) })
	shellOwner, err := shellbiz.New(hub, nil, shellbiz.Dependencies{RuntimeAdapter: shellbiz.NewRuntimeAdapter()})
	if err != nil {
		t.Fatal(err)
	}
	if err := shellOwner.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { shellOwner.Teardown(ctx) })

	bootstrap := builtinSoftwareDevCompiledNativeProofBootstrap(t, "workspace-mixed-native-proof")
	workspaceID := common.WorkspaceID("workspace-mixed-native-proof")
	runID := common.RunID("run-mixed-native-proof")
	facts, err := bootstrap.InitialFacts(workspaceID, runID)
	if err != nil {
		t.Fatal(err)
	}
	aggregate := RuntimeAggregate{
		ResultFeedbackVersion: runtimecontract.RuntimeResultFeedbackVersionCurrent,
		Definition:            bootstrap.Definition,
		Facts:                 facts,
		Decision: runtimecontract.RuntimeDecision{AuthoritySnapshot: runtimecontract.AuthoritySnapshot{
			ID: "authority-mixed-native-proof",
		}},
	}
	allRequirements, err := runtimecontract.CompileRuntimeValidationProofRequirements(
		bootstrap.Definition.Revision,
		bootstrap.DefinitionSeed.CoverageItems,
		bootstrap.DefinitionFocuses,
	)
	if err != nil {
		t.Fatal(err)
	}
	var reqBehavior, reqArtifact, reqBuildTest *runtimecontract.RuntimeValidationProofRequirement
	for i := range allRequirements {
		r := &allRequirements[i]
		switch {
		case r.SourceScope == "dodItem" && r.SourceID == "dod-001":
			reqBehavior = r
		case r.SourceScope == "dodItem" && r.SourceID == "dod-002":
			reqArtifact = r
		case r.SourceScope == "dodItem" && r.SourceID == "dod-005":
			reqBuildTest = r
		}
	}
	if reqBehavior == nil || reqArtifact == nil || reqBuildTest == nil {
		t.Fatalf("missing compiled dod-001, dod-002 or dod-005 requirements in %+v", allRequirements)
	}
	if reqBehavior.ValidationRecipeID != "" || reqArtifact.ValidationRecipeID != "software-dev-artifact-validation-evidence" || reqBuildTest.ValidationRecipeID != "software-dev-artifact-validation-evidence" {
		t.Fatalf("unexpected compiled recipe bindings: dod-001=%q dod-002=%q dod-005=%q", reqBehavior.ValidationRecipeID, reqArtifact.ValidationRecipeID, reqBuildTest.ValidationRecipeID)
	}
	requirements := []runtimecontract.RuntimeValidationProofRequirement{*reqBehavior, *reqArtifact}

	workspaceDirectory := t.TempDir()
	workspaceInternalDirectory := t.TempDir()
	manifestPrerequisite := runtimecontract.RuntimePrerequisite{
		ID: "manifest:mixed-native-proof", Kind: runtimecontract.PrerequisiteKindManifest,
		OwnerModuleID: runtimecontract.RuntimeModuleFile,
	}
	shellPrerequisite := runtimecontract.RuntimePrerequisite{
		ID: "operation_admissibility:mixed-native-proof", Kind: runtimecontract.PrerequisiteKindOperationAdmissibility,
		OwnerModuleID:        runtimecontract.RuntimeModuleShell,
		RequiredCapabilities: []string{runtimecontract.RuntimeBlockKindManagedValidationSession},
	}

	initialManifest := sendObservedManifest(t, ctx, hub, aggregate, manifestPrerequisite, workspaceDirectory)
	initial := acquireObservedShellValidationCatalog(
		t, ctx, hub, aggregate, shellPrerequisite, workspaceDirectory, initialManifest, nil, requirements,
	)
	if err := runtimecontract.ValidateRuntimeValidationProofRequirementCatalogApplicability(
		requirements, []runtimecontract.RuntimeOperationAdmissibility{initial.Acquisition.Admissibility},
	); err != nil {
		t.Fatalf("initial mixed proof applicability: %v", err)
	}
	behaviorSurface, found := runtimecontract.RuntimeValidationSurfaceForID(initial.Acquisition.Admissibility.ValidationSurfaces, "software-dev-validation-evidence")
	if !found || behaviorSurface.RequireExactRecipeSelection || len(behaviorSurface.ProofRequirementPreparations) != 1 || behaviorSurface.ProofRequirementPreparations[0].RequirementHash != reqBehavior.Hash {
		t.Fatalf("expected unpinned dod-001 preparation on general surface, got %+v", behaviorSurface)
	}
	artifactSurface, found := runtimecontract.RuntimeValidationSurfaceForID(initial.Acquisition.Admissibility.ValidationSurfaces, "software-dev-artifact-validation-evidence")
	if !found || !artifactSurface.RequireExactRecipeSelection || len(artifactSurface.ProofRequirementPreparations) != 1 || artifactSurface.ProofRequirementPreparations[0].RequirementHash != reqArtifact.Hash {
		t.Fatalf("expected pinned dod-002 preparation on RequireExactRecipeSelection artifact surface, got %+v", artifactSurface)
	}
	preparations := defaultNativeProofPreparations(t, initial.Acquisition.Admissibility, requirements)

	executeFileWrite := func(operation runtimecontract.RuntimeOperation, dispatchID string) runtimecontract.RuntimeOperationReceipt {
		sealed, err := fileevents.SealRuntimeOperation(operation)
		if err != nil {
			t.Fatal(err)
		}
		response := sendDefaultNativeProofFileWrite(t, ctx, hub, fileevents.ExecuteFileWriteOperationCommand{
			RuntimeOperationExecutionContext: runtimecontract.RuntimeOperationExecutionContext{
				Execution:   defaultNativeProofExecutionEnvelope(workspaceID, runID, dispatchID, operation, nil),
				WorkspaceID: workspaceID, RunID: runID, DispatchID: dispatchID,
				Transaction: runtimecontract.AuthorityTransaction{AuthoritySnapshotID: aggregate.Decision.AuthoritySnapshot.ID, DefinitionRevision: aggregate.Facts.DefinitionRevision, RequiredOutputHash: "required-output-mixed-native-proof"},
				OperationID: operation.ID, TargetRefs: append([]string(nil), operation.TargetRefs...),
				EvidenceKind: runtimecontract.EvidenceKindStateChange, WorkspaceDeliverableDirectory: workspaceDirectory,
			},
			SealedOperation: sealed,
		})
		if response.Receipt.Outcome != runtimecontract.RuntimeOperationOutcomeAccepted || !response.Receipt.Changed {
			t.Fatalf("File preparation %q receipt = %+v", operation.ID, response.Receipt)
		}
		return response.Receipt
	}

	executeFileWrite(defaultNativeProofModuleFileOperation(), "dispatch-mixed-file-module")
	subject := "package fixture\nfunc DeliveredValue() int { return 4 }\n"
	executeFileWrite(runtimecontract.RuntimeOperation{
		ID: "mixed-fixture-subject", Kind: runtimecontract.StepKindFileWrite, TargetRefs: []string{"fixture.go"},
		Parameters: []runtimecontract.OperationParameter{{Name: "content", String: &subject}},
	}, "dispatch-mixed-subject")
	specDoc := "# Spec\nRequirement traceability mapping verified.\n"
	executeFileWrite(runtimecontract.RuntimeOperation{
		ID: "mixed-spec-doc", Kind: runtimecontract.StepKindFileWrite, TargetRefs: []string{"docs/spec.md"},
		Parameters: []runtimecontract.OperationParameter{{Name: "content", String: &specDoc}},
	}, "dispatch-mixed-spec-doc")

	prepBehavior := preparations[reqBehavior.Hash]
	executeFileWrite(defaultNativeProofFileOperation(*reqBehavior, prepBehavior, 0), "dispatch-mixed-file-01")

	prepArtifact := preparations[reqArtifact.Hash]
	relSpec, err := filepath.Rel(path.Dir(prepArtifact.TargetRef), "docs/spec.md")
	if err != nil {
		t.Fatal(err)
	}
	var artifactSrc strings.Builder
	artifactSrc.WriteString("package workorch_validation\n\nimport (\"os\"; \"strings\"; \"testing\")\n\n")
	for _, attestation := range prepArtifact.CheckAttestations {
		fmt.Fprintf(&artifactSrc, "func %s(t *testing.T) {\n", attestation.NativeCheckRef)
		fmt.Fprintf(&artifactSrc, "\tb, err := os.ReadFile(%q)\n", filepath.ToSlash(relSpec))
		artifactSrc.WriteString("\tif err != nil || !strings.Contains(string(b), \"traceability\") { t.Fatal(\"missing spec traceability\") }\n")
		artifactSrc.WriteString("}\n\n")
	}
	artifactContent := artifactSrc.String()
	executeFileWrite(runtimecontract.RuntimeOperation{
		ID: "prepare-mixed-artifact-proof", Kind: runtimecontract.StepKindFileWrite,
		RequiredOperationRef: "prepare-validation-proof/" + reqArtifact.Hash,
		TargetRefs:           []string{prepArtifact.TargetRef},
		Parameters:           []runtimecontract.OperationParameter{{Name: "content", String: &artifactContent}},
	}, "dispatch-mixed-file-02")

	observedManifest := sendObservedManifest(t, ctx, hub, aggregate, manifestPrerequisite, workspaceDirectory)
	reobserved := acquireObservedShellValidationCatalog(
		t, ctx, hub, aggregate, shellPrerequisite, workspaceDirectory, observedManifest, observedManifest.Manifest.TargetRefs, requirements,
	)
	catalog := reobserved.Acquisition.Admissibility.Normalized()
	if err := runtimecontract.ValidateRuntimeValidationProofRequirementCatalogApplicability(
		requirements, []runtimecontract.RuntimeOperationAdmissibility{catalog},
	); err != nil {
		t.Fatalf("reobserved mixed proof applicability: %v", err)
	}

	focusByCoverage := make(map[common.CoverageWorkItemID]runtimecontract.RuntimeDefinitionFocus, len(requirements))
	for _, focus := range bootstrap.DefinitionFocuses {
		if len(focus.CoverageWorkItemIDs) == 1 &&
			containsDefaultNativeProofString(focus.RequiredEvidenceKinds, runtimecontract.EvidenceKindValidation) &&
			containsDefaultNativeProofString(focus.AcceptedStepKinds, runtimecontract.RuntimeBlockKindManagedValidationSession) {
			focusByCoverage[focus.CoverageWorkItemIDs[0]] = focus
		}
	}

	for index, tc := range []struct {
		requirement      runtimecontract.RuntimeValidationProofRequirement
		preparedTarget   string
		wantRecipeID     string
		wantProtocol     string
		wantProofClass   runtimecontract.RuntimeValidationProofClass
		wantBehavior     bool
		wantExactSurface bool
	}{
		{
			requirement:      *reqBehavior,
			preparedTarget:   prepBehavior.TargetRef,
			wantRecipeID:     "software-dev-validation-evidence",
			wantProtocol:     "shell/go-test-json/project-multi-failure-behavior",
			wantProofClass:   runtimecontract.RuntimeValidationProofBehavioral,
			wantBehavior:     true,
			wantExactSurface: false,
		},
		{
			requirement:      *reqArtifact,
			preparedTarget:   prepArtifact.TargetRef,
			wantRecipeID:     "software-dev-artifact-validation-evidence",
			wantProtocol:     "shell/go-test-json/project-multi-failure-artifact",
			wantProofClass:   runtimecontract.RuntimeValidationProofExecuted,
			wantBehavior:     false,
			wantExactSurface: true,
		},
	} {
		surface, ownerBinding, found := runtimecontract.RuntimeValidationSurfaceForProofRequirement(catalog.ValidationSurfaces, tc.requirement)
		if !found {
			t.Fatalf("reobserved mixed catalog has no exact ready binding for %q: %+v", tc.requirement.Hash, catalog.ValidationSurfaces)
		}
		if surface.ID != tc.wantRecipeID || surface.RequireExactRecipeSelection != tc.wantExactSurface {
			t.Fatalf("surface %q exact=%v, want (%q, %v)", surface.ID, surface.RequireExactRecipeSelection, tc.wantRecipeID, tc.wantExactSurface)
		}
		if ownerBinding.CheckAttestations[0].ObservationProtocolRef != tc.wantProtocol {
			t.Fatalf("binding %q protocol = %q, want %q", tc.requirement.SourceID, ownerBinding.CheckAttestations[0].ObservationProtocolRef, tc.wantProtocol)
		}
		focus, found := focusByCoverage[tc.requirement.CoverageWorkItemID]
		if !found {
			t.Fatalf("missing compiled focus for %q", tc.requirement.CoverageWorkItemID)
		}
		coverageBinding, semanticFocus := defaultNativeProofCoverageBinding(t, focus, tc.requirement, ownerBinding, tc.preparedTarget)
		recipeID := ownerBinding.ValidationRecipeID
		operation := runtimecontract.RuntimeOperation{
			ID:          fmt.Sprintf("validate-mixed-proof-%02d", index+1),
			Kind:        runtimecontract.RuntimeBlockKindManagedValidationSession,
			BindingRefs: []string{coverageBinding.ID},
			TargetRefs:  []string{tc.preparedTarget},
			Parameters:  []runtimecontract.OperationParameter{{Name: "recipeId", String: &recipeID}},
		}
		sealed, err := shellevents.SealRuntimeOperation(operation, catalog, shellevents.RuntimeExecutionSealInput{
			CatalogObservation:        reobserved.Acquisition.Observation,
			TargetRole:                semanticFocus.TargetRole,
			ValidationScopeTargetRefs: append([]string(nil), catalog.TargetRefs...),
			EvidencePolicies:          bootstrap.Activation.EvidencePolicies,
			ValidationProofBinding:    ownerBinding,
		})
		if err != nil {
			t.Fatalf("seal mixed proof %q: %v", tc.requirement.SourceID, err)
		}
		response := sendObservedShellExecution(t, ctx, hub, shellevents.ExecuteOperationCommand{
			RuntimeOperationExecutionContext: runtimecontract.RuntimeOperationExecutionContext{
				Execution:   defaultNativeProofExecutionEnvelope(workspaceID, runID, fmt.Sprintf("dispatch-mixed-exec-%02d", index+1), operation, &catalog),
				WorkspaceID: workspaceID, RunID: runID, DispatchID: fmt.Sprintf("dispatch-mixed-exec-%02d", index+1),
				Transaction: runtimecontract.AuthorityTransaction{AuthoritySnapshotID: aggregate.Decision.AuthoritySnapshot.ID, DefinitionRevision: aggregate.Facts.DefinitionRevision, RequiredOutputHash: "required-output-mixed-native-proof"},
				OperationID: operation.ID, TargetRefs: append([]string(nil), operation.TargetRefs...), EvidenceKind: runtimecontract.EvidenceKindValidation,
				WorkspaceDeliverableDirectory: workspaceDirectory,
				WorkspaceInternalDirectory:    workspaceInternalDirectory,
			},
			SealedOperation: sealed,
		})
		if response.Receipt.Outcome != runtimecontract.RuntimeOperationOutcomeAccepted || response.Receipt.Evidence.Validation == nil {
			t.Fatalf("mixed proof %q receipt = %+v", tc.requirement.SourceID, response.Receipt)
		}
		obs := response.Receipt.Evidence.Validation
		if obs.ProofClass != tc.wantProofClass || obs.ValidateFailureDetails() != nil {
			t.Fatalf("mixed proof %q ProofClass = %q, want %q (obs=%+v)", tc.requirement.SourceID, obs.ProofClass, tc.wantProofClass, obs)
		}
		conjunction := obs.ExecutionConjunction
		if conjunction == nil || !conjunction.Complete || len(conjunction.Stages) != 4 || conjunction.Stages[3].Identity.RequireBehavior != tc.wantBehavior {
			t.Fatalf("mixed proof %q conjunction = %+v, want complete 4 stages RequireBehavior=%v", tc.requirement.SourceID, conjunction, tc.wantBehavior)
		}
		if (len(conjunction.BehaviorTargetRefs) != 0) != tc.wantBehavior {
			t.Fatalf("mixed proof %q BehaviorTargetRefs = %v, want non-empty=%v", tc.requirement.SourceID, conjunction.BehaviorTargetRefs, tc.wantBehavior)
		}
		bindingRefs, coverageIDs, diagnostic := coverageEvidenceCreditForReceipt(
			[]runtimecontract.CoverageEvidenceBinding{coverageBinding}, operation,
			runtimecontract.EvidenceKindValidation, &response.Receipt,
		)
		if diagnostic != "" || len(bindingRefs) != 1 || bindingRefs[0] != coverageBinding.ID ||
			len(coverageIDs) != 1 || coverageIDs[0] != tc.requirement.CoverageWorkItemID {
			t.Fatalf("mixed proof %q credit failed: bindings=%v coverage=%v diagnostic=%q", tc.requirement.SourceID, bindingRefs, coverageIDs, diagnostic)
		}
	}
}

func builtinSoftwareDevCompiledNativeProofBootstrap(t *testing.T, workspaceID common.WorkspaceID) runtimecontract.RuntimeBootstrap {
	t.Helper()
	templates, err := workorchdefaults.BuiltinWorkspaceTemplateDefaults()
	if err != nil {
		t.Fatal(err)
	}
	for _, template := range templates {
		if template.ID != "software-dev" {
			continue
		}
		raw, err := json.Marshal(template)
		if err != nil {
			t.Fatal(err)
		}
		var templateModel workspacemodel.WorkspaceTemplate
		if err := json.Unmarshal(raw, &templateModel); err != nil {
			t.Fatal(err)
		}
		input := workspacemodel.DefinitionAuthoringInput{
			Version: 1, WorkspaceID: workspaceID, Revision: 1,
			TemplateID: template.ID, GoalText: template.GoalText,
		}
		derived := workspacemodel.DefinitionDerivedAcceptance{
			AuthoringInputHash:   input.InputHash(),
			TemplateSnapshotHash: workspacemodel.WorkspaceTemplateSnapshotHash(&templateModel),
		}
		items, err := derived.CandidateItems(input, &templateModel)
		if err != nil {
			t.Fatal(err)
		}
		compiled, err := definitionconfiguration.CompileForItems(&workspacemodel.Workspace{ID: workspaceID, TemplateID: template.ID}, &templateModel, items)
		if err != nil {
			t.Fatal(err)
		}
		policies, err := workorcheventpayload.FromMapSlice(template.EvidencePolicies)
		if err != nil {
			t.Fatal(err)
		}
		activation, err := activationports.RuntimeActivationContext(
			runtimecontract.ProviderInferenceSelection{Target: runtimecontract.ProviderModelTarget{ProviderID: "test-provider", ModelID: "test-model"}},
			"zh-CN", nil, nil, appmodelcore.SoulRouting{}, nil, nil, nil, nil, nil,
			policies, template.ContextHints, runtimecontract.RuntimeContinuationContext{},
		)
		if err != nil {
			t.Fatal(err)
		}
		activation.ExecutionContract.ProfileContracts = compiled.ProfileContracts
		inventory := runtimecontract.RuntimeSourceObligationInventory{
			SchemaVersion: runtimecontract.RuntimeSourceObligationInventorySchemaCurrent,
			CandidateHash: "mixed-native-proof-candidate", SpecificationHash: "mixed-native-proof-specification",
			DefinitionRevision: "definition-mixed-native-proof", StartupInputHash: "startup-mixed-native-proof",
			Sources: []runtimecontract.RuntimeDefinitionSource{{CandidateItemRef: "original-goal", ItemRef: "formal-goal", SourceScope: "goal", SourceID: "goal", Text: template.GoalText}},
		}
		for n, text := range template.DoDItems {
			ref := fmt.Sprintf("original-dod-%03d", n+1)
			sourceID := fmt.Sprintf("dod-%03d", n+1)
			inventory.Sources = append(inventory.Sources, runtimecontract.RuntimeDefinitionSource{CandidateItemRef: ref, ItemRef: "formal-" + ref, SourceScope: "dodItem", SourceID: sourceID, Text: text})
			requirementID, obligationID := fmt.Sprintf("requirement-%03d", n+1), fmt.Sprintf("obligation-%03d", n+1)
			inventory.Requirements = append(inventory.Requirements, runtimecontract.RuntimeSourceRequirement{ID: requirementID, DimensionID: "native-proof", Required: true, SourceKind: "USER_EXPLICIT", SourceItemRefs: []string{ref}, Text: text})
			inventory.Obligations = append(inventory.Obligations, runtimecontract.RuntimeSourceObligation{ID: obligationID, RequirementID: requirementID, DoDItemRefs: []string{ref}, Text: text})
			for _, p := range activation.ExecutionContract.ProfileContracts {
				for _, r := range p.EvidenceRequirements {
					if runtimecontract.RuntimeEvidenceDeclarationMatchesSource(r, "dodItem", sourceID) {
						inventory.Verifications = append(inventory.Verifications, runtimecontract.RuntimeSourceVerification{ID: fmt.Sprintf("verification-%03d-%d", n+1, len(inventory.Verifications)+1), ObligationID: obligationID, Declaration: text, ProfileID: p.ID, EvidenceRequirementID: r.ID, Scope: r.Scope})
					}
				}
			}
		}
		purposes, err := runtimecontract.RequiredRuntimeEvidencePurposes(activation.ExecutionContract.ProfileContracts)
		if err != nil {
			t.Fatal(err)
		}
		for _, purpose := range purposes {
			purpose.AcceptanceItemRef = "original-dod-001"
			inventory.EvidencePurposeMappings = append(inventory.EvidencePurposeMappings, purpose)
		}
		for _, source := range inventory.Sources {
			for _, p := range activation.ExecutionContract.ProfileContracts {
				for _, r := range p.EvidenceRequirements {
					if !runtimecontract.RuntimeEvidenceDeclarationMatchesSource(r, source.SourceScope, source.SourceID) {
						continue
					}
					for _, rule := range r.LineageAssertions {
						if rule.ExecutionSourceContractRef == "" {
							continue
						}
						mapping := runtimecontract.RuntimeExecutionProofMapping{ContractRef: rule.ExecutionSourceContractRef, ConsumerItemRef: source.CandidateItemRef, RuleRef: rule.Ref, SourceItemRef: "original-dod-001"}
						if source.SourceScope == "goal" {
							mapping.ConsumerGoalText = source.Text
						}
						inventory.ExecutionProofMappings = append(inventory.ExecutionProofMappings, mapping)
					}
				}
			}
		}
		inventory = inventory.WithHash()
		bootstrap, err := activationcore.RuntimeBootstrapWithSourceObligations(
			&workspacemodel.Goal{ID: "goal-mixed-native-proof", WorkspaceID: workspaceID, Text: template.GoalText},
			&workspacemodel.DoD{ID: "dod-mixed-native-proof", WorkspaceID: workspaceID, Items: append([]string(nil), template.DoDItems...)},
			"definition-mixed-native-proof", "startup-mixed-native-proof", nil, activation, &inventory,
		)
		if err != nil {
			t.Fatal(err)
		}
		return *bootstrap
	}
	t.Fatal("software-dev built-in template is missing")
	return runtimecontract.RuntimeBootstrap{}
}

func builtinSoftwareDevNativeProofBootstrap(t *testing.T) runtimecontract.RuntimeBootstrap {
	t.Helper()
	templates, err := workorchdefaults.BuiltinWorkspaceTemplateDefaults()
	if err != nil {
		t.Fatal(err)
	}
	for _, template := range templates {
		if template.ID != "software-dev" {
			continue
		}
		policies, err := workorcheventpayload.FromMapSlice(template.EvidencePolicies)
		if err != nil {
			t.Fatal(err)
		}
		activation, err := activationports.RuntimeActivationContext(
			runtimecontract.ProviderInferenceSelection{Target: runtimecontract.ProviderModelTarget{ProviderID: "test-provider", ModelID: "test-model"}},
			"zh-CN", nil, nil, appmodelcore.SoulRouting{}, nil, nil, nil, nil, nil,
			policies, template.ContextHints, runtimecontract.RuntimeContinuationContext{},
		)
		if err != nil {
			t.Fatal(err)
		}
		// Fixed original-source inventory: this owner calibration does not ask
		// a model to invent or choose the Profile's required purpose mapping.
		inventory := runtimecontract.RuntimeSourceObligationInventory{
			SchemaVersion: runtimecontract.RuntimeSourceObligationInventorySchemaCurrent,
			CandidateHash: "native-proof-candidate", SpecificationHash: "native-proof-specification",
			DefinitionRevision: "definition-default-native-proof", StartupInputHash: "startup-default-native-proof",
			Sources: []runtimecontract.RuntimeDefinitionSource{{CandidateItemRef: "original-goal", ItemRef: "formal-goal", SourceScope: "goal", SourceID: "goal", Text: template.GoalText}},
		}
		for n, text := range template.DoDItems {
			ref := fmt.Sprintf("original-dod-%03d", n+1)
			sourceID := fmt.Sprintf("dod-%03d", n+1)
			inventory.Sources = append(inventory.Sources, runtimecontract.RuntimeDefinitionSource{CandidateItemRef: ref, ItemRef: "formal-" + ref, SourceScope: "dodItem", SourceID: sourceID, Text: text})
			requirementID, obligationID := fmt.Sprintf("requirement-%03d", n+1), fmt.Sprintf("obligation-%03d", n+1)
			inventory.Requirements = append(inventory.Requirements, runtimecontract.RuntimeSourceRequirement{ID: requirementID, DimensionID: "native-proof", Required: true, SourceKind: "USER_EXPLICIT", SourceItemRefs: []string{ref}, Text: text})
			inventory.Obligations = append(inventory.Obligations, runtimecontract.RuntimeSourceObligation{ID: obligationID, RequirementID: requirementID, DoDItemRefs: []string{ref}, Text: text})
			for _, p := range activation.ExecutionContract.ProfileContracts {
				for _, r := range p.EvidenceRequirements {
					if runtimecontract.RuntimeEvidenceDeclarationMatchesSource(r, "dodItem", sourceID) {
						inventory.Verifications = append(inventory.Verifications, runtimecontract.RuntimeSourceVerification{ID: fmt.Sprintf("verification-%03d-%d", n+1, len(inventory.Verifications)+1), ObligationID: obligationID, Declaration: text, ProfileID: p.ID, EvidenceRequirementID: r.ID, Scope: r.Scope})
					}
				}
			}
		}
		purposes, err := runtimecontract.RequiredRuntimeEvidencePurposes(activation.ExecutionContract.ProfileContracts)
		if err != nil {
			t.Fatal(err)
		}
		for _, purpose := range purposes {
			purpose.AcceptanceItemRef = "original-dod-001"
			inventory.EvidencePurposeMappings = append(inventory.EvidencePurposeMappings, purpose)
		}
		for _, source := range inventory.Sources {
			for _, p := range activation.ExecutionContract.ProfileContracts {
				for _, r := range p.EvidenceRequirements {
					if !runtimecontract.RuntimeEvidenceDeclarationMatchesSource(r, source.SourceScope, source.SourceID) {
						continue
					}
					for _, rule := range r.LineageAssertions {
						if rule.ExecutionSourceContractRef == "" {
							continue
						}
						mapping := runtimecontract.RuntimeExecutionProofMapping{ContractRef: rule.ExecutionSourceContractRef, ConsumerItemRef: source.CandidateItemRef, RuleRef: rule.Ref, SourceItemRef: "original-dod-001"}
						if source.SourceScope == "goal" {
							mapping.ConsumerGoalText = source.Text
						}
						inventory.ExecutionProofMappings = append(inventory.ExecutionProofMappings, mapping)
					}
				}
			}
		}
		inventory = inventory.WithHash()
		bootstrap, err := activationcore.RuntimeBootstrapWithSourceObligations(
			&workspacemodel.Goal{ID: "goal-default-native-proof", WorkspaceID: "workspace-default-native-proof", Text: template.GoalText},
			&workspacemodel.DoD{ID: "dod-default-native-proof", WorkspaceID: "workspace-default-native-proof", Items: append([]string(nil), template.DoDItems...)},
			"definition-default-native-proof", "startup-default-native-proof", nil, activation, &inventory,
		)
		if err != nil {
			t.Fatal(err)
		}
		return *bootstrap
	}
	t.Fatal("software-dev built-in template is missing")
	return runtimecontract.RuntimeBootstrap{}
}

func builtinSoftwareDevDoDItems(t *testing.T) []string {
	t.Helper()
	templates, err := workorchdefaults.BuiltinWorkspaceTemplateDefaults()
	if err != nil {
		t.Fatal(err)
	}
	for _, template := range templates {
		if template.ID == "software-dev" {
			return append([]string(nil), template.DoDItems...)
		}
	}
	t.Fatal("software-dev built-in template is missing")
	return nil
}

func defaultNativeProofPreparations(
	t *testing.T,
	catalog runtimecontract.RuntimeOperationAdmissibility,
	requirements []runtimecontract.RuntimeValidationProofRequirement,
) map[string]runtimecontract.RuntimeValidationProofPreparation {
	t.Helper()
	ret := make(map[string]runtimecontract.RuntimeValidationProofPreparation, len(requirements))
	for _, surface := range catalog.Normalized().ValidationSurfaces {
		for _, preparation := range surface.ProofRequirementPreparations {
			if _, duplicate := ret[preparation.RequirementHash]; duplicate {
				t.Fatalf("default proof requirement %q has duplicate preparations", preparation.RequirementHash)
			}
			ret[preparation.RequirementHash] = preparation.Clone()
		}
	}
	seenTargets := make(map[string]string, len(ret))
	for _, requirement := range requirements {
		preparation, found := ret[requirement.Hash]
		if !found || preparation.TargetRef == "" || len(preparation.CheckAttestations) == 0 {
			t.Fatalf("default proof requirement %q has no exact owner preparation: %+v", requirement.Hash, catalog.ValidationSurfaces)
		}
		if previous, duplicate := seenTargets[preparation.TargetRef]; duplicate {
			t.Fatalf("default CWI preparations %q and %q share target %q", previous, requirement.Hash, preparation.TargetRef)
		}
		seenTargets[preparation.TargetRef] = requirement.Hash
	}
	return ret
}

func defaultNativeProofFileOperation(
	requirement runtimecontract.RuntimeValidationProofRequirement,
	preparation runtimecontract.RuntimeValidationProofPreparation,
	index int,
) runtimecontract.RuntimeOperation {
	var source strings.Builder
	source.WriteString("package workorch_validation\n\nimport (\"testing\"; subject \"example.com/workorch-default-native-proof\")\n\n")
	for _, attestation := range preparation.CheckAttestations {
		fmt.Fprintf(&source, "func %s(t *testing.T) {\n", attestation.NativeCheckRef)
		source.WriteString("\tif subject.DeliveredValue() != 4 { t.Fatal(\"owner-native validation assertion failed\") }\n")
		source.WriteString("}\n\n")
	}
	content := source.String()
	return runtimecontract.RuntimeOperation{
		ID:                   fmt.Sprintf("prepare-default-proof-%02d", index+1),
		Kind:                 runtimecontract.StepKindFileWrite,
		RequiredOperationRef: "prepare-validation-proof/" + requirement.Hash,
		TargetRefs:           []string{preparation.TargetRef},
		Parameters:           []runtimecontract.OperationParameter{{Name: "content", String: &content}},
	}
}

func defaultNativeProofModuleFileOperation() runtimecontract.RuntimeOperation {
	content := "module example.com/workorch-default-native-proof\n\ngo 1.26\n"
	return runtimecontract.RuntimeOperation{
		ID:                   "prepare-default-proof-module",
		Kind:                 runtimecontract.StepKindFileWrite,
		RequiredOperationRef: "prepare-validation-proof/go-module-root",
		TargetRefs:           []string{"go.mod"},
		Parameters:           []runtimecontract.OperationParameter{{Name: "content", String: &content}},
	}
}

func defaultNativeProofCoverageBinding(
	t *testing.T,
	definitionFocus runtimecontract.RuntimeDefinitionFocus,
	requirement runtimecontract.RuntimeValidationProofRequirement,
	ownerBinding runtimecontract.RuntimeValidationProofRequirementBinding,
	preparedTarget string,
) (runtimecontract.CoverageEvidenceBinding, runtimecontract.CoverageFocus) {
	t.Helper()
	// The concrete target is not copied from the Definition declaration. It is
	// the exact Shell-authored preparation target that File just attested, which
	// is the generation-specific prospective target SM-2 is allowed to seal.
	focus := definitionFocus.CoverageFocusDeclaration()
	focus.ProspectiveTargetRefs = []string{preparedTarget}
	focus = focus.Normalized()
	binding := runtimecontract.CoverageEvidenceBinding{
		ID:                 "binding/default-native/" + requirement.Hash,
		CoverageWorkItemID: requirement.CoverageWorkItemID,
		FocusID:            focus.ID,
		DefinitionRevision: requirement.DefinitionRevision,
		Proofs: []runtimecontract.CoverageEvidenceProof{{
			EvidenceKind:                   runtimecontract.EvidenceKindValidation,
			RequiredEffectScopes:           []runtimecontract.RuntimeEffectScope{runtimecontract.RuntimeEffectEphemeralSession},
			AllowedOperationKinds:          []string{runtimecontract.RuntimeBlockKindManagedValidationSession},
			ValidationRecipeID:             ownerBinding.ValidationRecipeID,
			ValidationProofRequirementHash: requirement.Hash,
			RequiredCheckRefs:              append([]string(nil), requirement.RequiredCheckRefs...),
			ValidationCheckAttestations:    runtimecontract.CloneRuntimeValidationCheckAttestationBindings(ownerBinding.CheckAttestations),
		}},
		TargetRefs:                           append([]string(nil), focus.TargetRefs...),
		TargetSelectorRef:                    focus.TargetSelectorRef,
		TargetSelectorOwnerRef:               focus.TargetSelectorOwnerRef,
		TargetSelectorSubjectRef:             focus.TargetSelectorSubjectRef,
		TargetSelectorCandidateRefs:          append([]string(nil), focus.TargetSelectorCandidateRefs...),
		ProspectiveTargetAllOfConstraintRefs: append([]string(nil), focus.ProspectiveTargetAllOfConstraintRefs...),
		ProspectiveTargetRefs:                []string{preparedTarget},
		DeclarationRef:                       requirement.DeclarationRef,
	}
	binding.Hash = runtimecontract.StableCoverageEvidenceBindingHash(binding)
	if err := binding.Validate(); err != nil {
		t.Fatalf("default exact coverage binding %q: %v; focus=%+v", requirement.Hash, err, focus)
	}
	focus.CoverageEvidenceBindings = []runtimecontract.CoverageEvidenceBinding{binding}
	if err := runtimecontract.ValidateCoverageEvidenceBindingsForFocus(focus, requirement.DefinitionRevision); err != nil {
		t.Fatalf("default SM-2 focus binding %q: %v", requirement.Hash, err)
	}
	return binding, focus
}

func containsDefaultNativeProofString(values []string, wanted string) bool {
	for _, value := range values {
		if value == wanted {
			return true
		}
	}
	return false
}

func defaultNativeProofExecutionEnvelope(
	workspaceID common.WorkspaceID,
	runID common.RunID,
	dispatchID string,
	operation runtimecontract.RuntimeOperation,
	catalog *runtimecontract.RuntimeOperationAdmissibility,
) runtimecontract.RuntimeOperationExecutionEnvelope {
	policies := []runtimecontract.RuntimeOperationPolicyFact(nil)
	record := runtimecontract.RuntimeOperationExecutionRecord{
		OperationID:   operation.ID,
		OperationHash: runtimecontract.StableRuntimeOperationHash(operation),
		ExecutionKey:  runtimecontract.StableRuntimeOperationExecutionKey(workspaceID, runID, dispatchID, operation.ID),
		Fence:         1,
	}
	if catalog != nil {
		policies = catalog.OperationPolicies
		record.AdmissibilitySnapshotID = catalog.SnapshotID
		record.AcquisitionBinding = catalog.AcquisitionBinding
	}
	record.ExpectedEffectScope = runtimecontract.ResolveExpectedEffectScope(operation, policies)
	record.IdempotencyClass = runtimecontract.ResolveOperationIdempotencyClass(operation, policies)
	record.AuthorityHash = runtimecontract.StableRuntimeOperationExecutionAuthorityHash(record)
	return runtimeOperationExecutionEnvelopeForTest(record, nil)
}

func sendDefaultNativeProofFileWrite(
	t *testing.T,
	ctx context.Context,
	hub magicevent.Hub,
	command fileevents.ExecuteFileWriteOperationCommand,
) fileevents.ExecuteOperationResult {
	t.Helper()
	result := hub.Send(magicevent.NewEventWithContext(
		fileevents.TopicExecuteFileWriteOperation,
		runtimecontract.RuntimeModuleOrchestrator,
		runtimecontract.RuntimeModuleFile,
		magicevent.NewHeader(), ctx, command,
	))
	if result == nil {
		t.Fatal("File owner returned no preparation result")
	}
	data, err := result.Get()
	if err != nil {
		t.Fatal(err)
	}
	response, ok := data.(fileevents.ExecuteOperationResult)
	if !ok {
		t.Fatalf("File preparation result type = %T", data)
	}
	return response
}

func registerDefaultNativeProofReceiptOwner(t *testing.T, hub magicevent.Hub) {
	t.Helper()
	receipts := make(map[string]runtimecontract.RuntimeOperationReceipt)
	observer := magicevent.NewSimpleObserver(orchestratorevents.CommandDestination, hub)
	observer.Subscribe(orchestratorevents.TopicOrchestratorQueryRuntimeOperationReceipt, func(event magicevent.Event, result magicevent.Result) {
		command := event.Data().(orchestratorevents.QueryRuntimeOperationReceiptCommand)
		receipt, found := receipts[command.ExecutionKey]
		response := orchestratorevents.QueryRuntimeOperationReceiptResult{Found: found}
		if found {
			value := receipt.Normalized()
			response.Receipt = &value
		}
		result.Set(response, nil)
	})
	observer.Subscribe(orchestratorevents.TopicOrchestratorCommitRuntimeOperationReceipt, func(event magicevent.Event, result magicevent.Result) {
		command := event.Data().(orchestratorevents.CommitRuntimeOperationReceiptCommand)
		if existing, found := receipts[command.Receipt.ExecutionKey]; found {
			result.Set(orchestratorevents.CommitRuntimeOperationReceiptResult{Receipt: existing, StateRevision: uint64(len(receipts))}, nil)
			return
		}
		receipt := command.Receipt.Normalized()
		receipts[receipt.ExecutionKey] = receipt
		result.Set(orchestratorevents.CommitRuntimeOperationReceiptResult{Receipt: receipt, StateRevision: uint64(len(receipts))}, nil)
	})
	t.Cleanup(func() {
		observer.Unsubscribe(orchestratorevents.TopicOrchestratorCommitRuntimeOperationReceipt)
		observer.Unsubscribe(orchestratorevents.TopicOrchestratorQueryRuntimeOperationReceipt)
	})
}

func TestShellTrimpathCallerPathNeighborMaintenanceUnblocksAbsentArtifactCWI(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go is not available")
	}
	ctx := context.Background()
	hub := magicevent.NewHub(32)
	t.Cleanup(func() { hub.Terminate(ctx) })
	registerDefaultNativeProofReceiptOwner(t, hub)

	fileOwner, err := filebiz.New(hub, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := fileOwner.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { fileOwner.Teardown(ctx) })
	shellOwner, err := shellbiz.New(hub, nil, shellbiz.Dependencies{RuntimeAdapter: shellbiz.NewRuntimeAdapter()})
	if err != nil {
		t.Fatal(err)
	}
	if err := shellOwner.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { shellOwner.Teardown(ctx) })

	bootstrap := builtinSoftwareDevCompiledNativeProofBootstrap(t, "workspace-trimpath-neighbor")
	workspaceID := common.WorkspaceID("workspace-trimpath-neighbor")
	runID := common.RunID("run-trimpath-neighbor")
	facts, err := bootstrap.InitialFacts(workspaceID, runID)
	if err != nil {
		t.Fatal(err)
	}
	allRequirements, err := runtimecontract.CompileRuntimeValidationProofRequirements(
		bootstrap.Definition.Revision,
		bootstrap.DefinitionSeed.CoverageItems,
		bootstrap.DefinitionFocuses,
	)
	if err != nil {
		t.Fatal(err)
	}
	var reqBuildTest *runtimecontract.RuntimeValidationProofRequirement
	for i := range allRequirements {
		r := &allRequirements[i]
		if r.SourceScope == "dodItem" && r.SourceID == "dod-005" {
			reqBuildTest = r
			break
		}
	}
	if reqBuildTest == nil || reqBuildTest.ValidationRecipeID != "software-dev-artifact-validation-evidence" {
		t.Fatalf("dod-005 missing artifact recipe binding: %+v", reqBuildTest)
	}

	aggregate := RuntimeAggregate{
		StateRevision:         1,
		ResultFeedbackVersion: runtimecontract.RuntimeResultFeedbackVersionCurrent,
		Definition:            bootstrap.Definition,
		Facts:                 facts,
		Decision: runtimecontract.RuntimeDecision{AuthoritySnapshot: runtimecontract.AuthoritySnapshot{
			ID: "authority-trimpath-neighbor",
		}},
		SemanticPlanning: runtimecontract.RuntimeSemanticPlanningLedger{
			SchemaVersion:      runtimecontract.RuntimeSemanticPlanningLedgerSchemaCurrent,
			Phase:              runtimecontract.RuntimeSemanticPlanningRequired,
			DefinitionSeedHash: facts.DefinitionSeed.Hash,
		},
	}
	aggregate.Facts.Prerequisites.Pending = nil
	aggregate.Facts.Focus = runtimecontract.CoverageFocus{CoverageWorkItemIDs: []common.CoverageWorkItemID{reqBuildTest.CoverageWorkItemID}}
	for i := range aggregate.Facts.Coverage {
		if aggregate.Facts.Coverage[i].ID == reqBuildTest.CoverageWorkItemID {
			aggregate.Facts.Coverage[i].CWIConvergenceState = runtimecontract.RuntimeCWIConvergenceStateUnbound
		}
	}

	workspaceDirectory := t.TempDir()
	manifestPrerequisite := runtimecontract.RuntimePrerequisite{ID: "manifest:trimpath", Kind: runtimecontract.PrerequisiteKindManifest, OwnerModuleID: runtimecontract.RuntimeModuleFile}
	shellPrerequisite := runtimecontract.RuntimePrerequisite{ID: "operation_admissibility:trimpath", Kind: runtimecontract.PrerequisiteKindOperationAdmissibility, OwnerModuleID: runtimecontract.RuntimeModuleShell, RequiredCapabilities: []string{runtimecontract.RuntimeBlockKindManagedValidationSession}}
	requirements := []runtimecontract.RuntimeValidationProofRequirement{*reqBuildTest}

	writeFile := func(id, target, content string) runtimecontract.RuntimeOperationReceipt {
		op := runtimecontract.RuntimeOperation{
			ID: id, Kind: runtimecontract.StepKindFileWrite, TargetRefs: []string{target},
			Parameters: []runtimecontract.OperationParameter{{Name: "content", String: &content}},
		}
		sealed, sealErr := fileevents.SealRuntimeOperation(op)
		if sealErr != nil {
			t.Fatal(sealErr)
		}
		resp := sendDefaultNativeProofFileWrite(t, ctx, hub, fileevents.ExecuteFileWriteOperationCommand{
			RuntimeOperationExecutionContext: runtimecontract.RuntimeOperationExecutionContext{
				Execution:   defaultNativeProofExecutionEnvelope(workspaceID, runID, "dispatch-"+id, op, nil),
				WorkspaceID: workspaceID, RunID: runID, DispatchID: "dispatch-" + id,
				Transaction:                   runtimecontract.AuthorityTransaction{AuthoritySnapshotID: aggregate.Decision.AuthoritySnapshot.ID, DefinitionRevision: aggregate.Facts.DefinitionRevision, RequiredOutputHash: "required-" + id},
				OperationID:                   op.ID,
				TargetRefs:                    []string{target},
				EvidenceKind:                  runtimecontract.EvidenceKindStateChange,
				WorkspaceDeliverableDirectory: workspaceDirectory,
			},
			SealedOperation: sealed,
		})
		if resp.Receipt.Outcome != runtimecontract.RuntimeOperationOutcomeAccepted {
			t.Fatalf("write %s failed: %+v", target, resp.Receipt)
		}
		return resp.Receipt
	}

	writeFile("go-mod", "go.mod", "module fixture\ngo 1.26\n")
	orphanTarget := "workorch_validation/project/2d63f640cf1d727b6bceef65dab88c74e2cb579c53f3ca7189917f62b3f8f572/input_test.go"
	orphanBody := "package project_test\nimport (\"runtime\";\"testing\")\nfunc TestOrphan(t *testing.T){_,_,_,ok:=runtime.Caller(0);if !ok{t.Fatal(\"no\")}}\n"
	writeFile("orphan-harness", orphanTarget, orphanBody)
	m0 := sendObservedManifest(t, ctx, hub, aggregate, manifestPrerequisite, workspaceDirectory)
	c0 := acquireObservedShellValidationCatalog(t, ctx, hub, aggregate, shellPrerequisite, workspaceDirectory, m0, nil, requirements)
	orphanSurface, foundOrphan := runtimecontract.RuntimeValidationSurfaceForID(c0.Acquisition.Admissibility.ValidationSurfaces, "software-dev-artifact-validation-evidence")
	if !foundOrphan || !slices.Contains(orphanSurface.InputTargetRefs, orphanTarget) || len(orphanSurface.ProofRequirementUnavailabilities) != 0 || len(orphanSurface.ProofRequirementPreparations) != 1 || orphanSurface.ProofRequirementPreparations[0].RequirementHash != reqBuildTest.Hash {
		t.Fatalf("orphan workorch_validation harness should stay write-protected without blocking unrelated dod-005: %+v", orphanSurface)
	}

	deliverableTarget := "historical_test.go"
	badDeliverable := "package project_test\nimport (\"os\";\"testing\")\nfunc TestOld(t *testing.T){if _,err:=os.Executable();err!=nil{t.Fatal(err)}}\n"
	writeFile("bad-deliverable-test", deliverableTarget, badDeliverable)

	// Deliverable *_test.go must stay writable and never trigger OwnerInputRevision blocking on absent CWI.
	m1 := sendObservedManifest(t, ctx, hub, aggregate, manifestPrerequisite, workspaceDirectory)
	c1 := acquireObservedShellValidationCatalog(t, ctx, hub, aggregate, shellPrerequisite, workspaceDirectory, m1, nil, requirements)
	surfaceDeliverable, foundDeliverable := runtimecontract.RuntimeValidationSurfaceForID(c1.Acquisition.Admissibility.ValidationSurfaces, "software-dev-artifact-validation-evidence")
	if !foundDeliverable || slices.Contains(surfaceDeliverable.InputTargetRefs, deliverableTarget) || len(surfaceDeliverable.ProofRequirementUnavailabilities) != 0 || len(surfaceDeliverable.ProofRequirementPreparations) != 1 {
		t.Fatalf("deliverable *_test.go leaked into InputTargetRefs or blocked absent CWI: %+v", surfaceDeliverable)
	}

	// Current CWI workorch_validation/ file with unmanaged os.Executable triggers OwnerInputRevision and clears cleanly once fixed.
	prep := orphanSurface.ProofRequirementPreparations[0]
	neighborTarget := prep.TargetRef
	var checkDecls strings.Builder
	checkDecls.WriteString("package project_test\nimport (\"os\";\"testing\")\n")
	for i, check := range prep.CheckAttestations {
		if i == 0 {
			fmt.Fprintf(&checkDecls, "func %s(t *testing.T){if _,err:=os.Executable();err!=nil{t.Fatal(err)}}\n", check.NativeCheckRef)
		} else {
			fmt.Fprintf(&checkDecls, "func %s(t *testing.T){if false{t.Fatal(\"ok\")}}\n", check.NativeCheckRef)
		}
	}
	badNeighbor := checkDecls.String()
	writeFile("bad-cwi-input", neighborTarget, badNeighbor)
	m1 = sendObservedManifest(t, ctx, hub, aggregate, manifestPrerequisite, workspaceDirectory)
	c1 = acquireObservedShellValidationCatalog(t, ctx, hub, aggregate, shellPrerequisite, workspaceDirectory, m1, nil, requirements)
	aggregate.Facts.Resources.Manifest = &m1.Manifest
	aggregate.Facts.Resources.OperationAdmissibilities = []runtimecontract.RuntimeOperationAdmissibility{c1.Acquisition.Admissibility}
	aggregate.Facts.Resources.PrerequisiteObservations = []runtimecontract.RuntimePrerequisiteObservation{m1.Observation, c1.Acquisition.Observation}

	surface, found := runtimecontract.RuntimeValidationSurfaceForID(c1.Acquisition.Admissibility.ValidationSurfaces, "software-dev-artifact-validation-evidence")
	if !found || len(surface.ProofRequirementUnavailabilities) != 1 || surface.ProofRequirementUnavailabilities[0].OriginalDiagnostic.OriginalCode != "native_check_unmanaged_self_execution" {
		t.Fatalf("expected native_check_unmanaged_self_execution unavailability on artifact surface, got %+v", surface)
	}
	retained, changed, err := retainRuntimeOwnerInputRevision(aggregate)
	if err != nil || !changed || !pendingRuntimeOwnerInputRevision(&retained, retained.Facts) {
		t.Fatalf("retainRuntimeOwnerInputRevision failed for current CWI input defect: changed=%v err=%v", changed, err)
	}
	rev := retained.SemanticPlanning.History[0].OwnerInputRevision
	if !slices.Equal(rev.InputTargetRefs, []string{neighborTarget}) {
		t.Fatalf("unexpected OwnerInputRevision targets: %v", rev.InputTargetRefs)
	}

	// Verify Shell pre-write structure check rejects bad postimage and accepts os.Getwd fix.
	var fixedDecls strings.Builder
	fixedDecls.WriteString("package project_test\nimport (\"os\";\"testing\")\n")
	for i, check := range prep.CheckAttestations {
		if i == 0 {
			fmt.Fprintf(&fixedDecls, "func %s(t *testing.T){if _,err:=os.Getwd();err!=nil{t.Fatal(err)}}\n", check.NativeCheckRef)
		} else {
			fmt.Fprintf(&fixedDecls, "func %s(t *testing.T){if false{t.Fatal(\"ok\")}}\n", check.NativeCheckRef)
		}
	}
	fixedNeighbor := fixedDecls.String()
	for _, tc := range []struct {
		content, wantCode string
	}{
		{badNeighbor + "// still broken\n", "native_check_unmanaged_self_execution"},
		{fixedNeighbor, ""},
	} {
		post := runtimecontract.RuntimeValidationInputReviewFile{TargetRef: neighborTarget, Content: tc.content, ContentHash: runtimecontract.RuntimeValidationInputContentHash(tc.content)}
		proof := runtimecontract.RuntimeOperationReplayProof{OwnerModuleID: runtimecontract.RuntimeModuleFile, OperationID: "fix-neighbor", TargetRefs: []string{neighborTarget}, BeforeHash: runtimecontract.RuntimeValidationInputContentHash(badNeighbor), AfterHash: post.ContentHash, AdmissibilitySnapshotID: "file-catalog", AcquisitionBinding: "acq"}
		cmd := shellevents.InspectRuntimeValidationInputStructureCommand(runtimecontract.RuntimeInputStructureRequest(string(workspaceID), string(runID), runtimecontract.AuthorityTransaction{AuthoritySnapshotID: aggregate.Decision.AuthoritySnapshot.ID, DefinitionRevision: aggregate.Facts.DefinitionRevision}, "manifest", runtimecontract.RuntimeOperation{ID: "fix-neighbor", Kind: runtimecontract.StepKindFileWrite, TargetRefs: []string{neighborTarget}}, rev, proof, post))
		res := hub.Send(magicevent.NewEventWithContext(shellevents.TopicInspectRuntimeValidationInputStructure, runtimecontract.RuntimeModuleOrchestrator, runtimecontract.RuntimeModuleShell, magicevent.NewHeader(), ctx, cmd))
		data, getErr := res.Get()
		if getErr != nil {
			t.Fatal(getErr)
		}
		obs := data.(shellevents.InspectRuntimeValidationInputStructureResult).Observation
		if obs.Code != tc.wantCode {
			t.Fatalf("Shell postimage structure check got %q, want %q", obs.Code, tc.wantCode)
		}
	}

	// Apply the valid fix through File patch/apply, refresh manifest & Shell catalog, and verify dod-005 now gets create-only Preparation and zero Extra InputReview block!
	patchType := "file_write"
	badHash := runtimecontract.RuntimeValidationInputContentHash(badNeighbor)
	fixOp := runtimecontract.RuntimeOperation{
		ID: "fix-neighbor", Kind: runtimecontract.RuntimeBlockKindPatchApply, TargetRefs: []string{neighborTarget},
		Parameters: []runtimecontract.OperationParameter{
			{Name: "patchType", String: &patchType},
			{Name: "content", String: &fixedNeighbor},
			{Name: "baseHash", String: &badHash},
		},
	}
	sealedFix, sealErr := fileevents.SealRuntimeOperation(fixOp)
	if sealErr != nil {
		t.Fatal(sealErr)
	}
	fixRes, fixErr := hub.Send(magicevent.NewEventWithContext(
		fileevents.TopicExecutePatchApplyOperation,
		runtimecontract.RuntimeModuleOrchestrator,
		runtimecontract.RuntimeModuleFile,
		magicevent.NewHeader(), ctx,
		fileevents.ExecutePatchApplyOperationCommand{
			RuntimeOperationExecutionContext: runtimecontract.RuntimeOperationExecutionContext{
				Execution:                     defaultNativeProofExecutionEnvelope(workspaceID, runID, "dispatch-fix-neighbor", fixOp, nil),
				WorkspaceID:                   workspaceID,
				RunID:                         runID,
				DispatchID:                    "dispatch-fix-neighbor",
				Transaction:                   runtimecontract.AuthorityTransaction{AuthoritySnapshotID: aggregate.Decision.AuthoritySnapshot.ID, DefinitionRevision: aggregate.Facts.DefinitionRevision, RequiredOutputHash: "required-fix-neighbor"},
				OperationID:                   fixOp.ID,
				TargetRefs:                    []string{neighborTarget},
				EvidenceKind:                  runtimecontract.EvidenceKindStateChange,
				WorkspaceDeliverableDirectory: workspaceDirectory,
			},
			SealedOperation: sealedFix,
		},
	)).Get()
	if fixErr != nil {
		t.Fatal(fixErr)
	}
	receipt := fixRes.(fileevents.ExecuteOperationResult).Receipt
	if receipt.Outcome != runtimecontract.RuntimeOperationOutcomeAccepted || !receipt.Changed {
		t.Fatalf("patch/apply %s failed: %+v", neighborTarget, receipt)
	}
	retained.ImplementationWork.Rounds = []runtimecontract.RuntimeImplementationWorkRound{{
		CoverageWorkItemID:      reqBuildTest.CoverageWorkItemID,
		ScopeRequest:            runtimecontract.RuntimeImplementationWorkScopeRequest{InputRevision: rev.Clone()},
		DispatchID:              "dispatch-fix-neighbor",
		CompletedReceiptSetHash: runtimecontract.StableRuntimeOperationReceiptHash(receipt),
	}}
	retained.PrerequisiteInvalidations = []runtimecontract.RuntimePrerequisiteInvalidationRecord{{
		DispatchID: "dispatch-fix-neighbor",
		ResourceChanges: []runtimecontract.RuntimeResourceChange{{
			OwnerModuleID:  runtimecontract.RuntimeModuleFile,
			SubjectRef:     neighborTarget,
			BeforeRevision: badHash,
			AfterRevision:  runtimecontract.RuntimeValidationInputContentHash(fixedNeighbor),
		}},
	}}

	m2 := sendObservedManifest(t, ctx, hub, retained, manifestPrerequisite, workspaceDirectory)
	c2 := acquireObservedShellValidationCatalog(t, ctx, hub, retained, shellPrerequisite, workspaceDirectory, m2, nil, requirements)
	retained.Facts.Resources.Manifest = &m2.Manifest
	retained.Facts.Resources.OperationAdmissibilities = []runtimecontract.RuntimeOperationAdmissibility{c2.Acquisition.Admissibility}
	retained.Facts.Resources.PrerequisiteObservations = []runtimecontract.RuntimePrerequisiteObservation{m2.Observation, c2.Acquisition.Observation}

	surface2, found2 := runtimecontract.RuntimeValidationSurfaceForID(c2.Acquisition.Admissibility.ValidationSurfaces, "software-dev-artifact-validation-evidence")
	if !found2 || len(surface2.ProofRequirementUnavailabilities) != 0 || len(surface2.ProofRequirementBindings) != 1 || surface2.ProofRequirementBindings[0].RequirementHash != reqBuildTest.Hash {
		t.Fatalf("after CWI input repair, expected clean InputReview binding for dod-005, got %+v", surface2)
	}
	if need, err := currentImplementationInputReview(retained); err != nil || need == nil {
		t.Fatalf("expected fresh InputReview required after editing subject %s: need=%v err=%v", neighborTarget, need, err)
	}
}

// TestPackageClosureFailureOpensInputReviewAndConvergesWithRootNonGoFiles verifies
// end-to-end across real File and Shell owners and Orchestrator SM-2 that:
//  1. A pure Go behavioral validation package under project-multi-failure-behavior
//     excludes unreferenced root docs/configs from InputReview.Files, matching package_closure.
//  2. When that validation rejects (test_failed), the rejected receipt's OwnerRevisionSet
//     satisfies validateRuntimeReviewedInputReads and opens FailureInputReview instead of
//     terminating with validation_failure_input_snapshot_unavailable, and settles non-terminally
//     into the test-failure repair route.
//  3. Re-validating after fixing the deliverable passes validateRuntimeReviewedInputReads, and
//     unrelated root README edits leave InputReview.Hash and CheckEvidenceApplicability intact.
func TestPackageClosureFailureOpensInputReviewAndConvergesWithRootNonGoFiles(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go is not available")
	}
	ctx := context.Background()
	hub := magicevent.NewHub(32)
	t.Cleanup(func() { hub.Terminate(ctx) })
	registerDefaultNativeProofReceiptOwner(t, hub)

	fileOwner, err := filebiz.New(hub, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := fileOwner.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { fileOwner.Teardown(ctx) })
	shellOwner, err := shellbiz.New(hub, nil, shellbiz.Dependencies{RuntimeAdapter: shellbiz.NewRuntimeAdapter()})
	if err != nil {
		t.Fatal(err)
	}
	if err := shellOwner.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { shellOwner.Teardown(ctx) })

	bootstrap := builtinSoftwareDevNativeProofBootstrap(t)
	workspaceID := common.WorkspaceID("workspace-closure-review-parity")
	runID := common.RunID("run-closure-review-parity")
	facts, err := bootstrap.InitialFacts(workspaceID, runID)
	if err != nil {
		t.Fatal(err)
	}
	requirements, err := runtimecontract.CompileRuntimeValidationProofRequirements(
		bootstrap.Definition.Revision,
		bootstrap.DefinitionSeed.CoverageItems,
		bootstrap.DefinitionFocuses,
	)
	if err != nil {
		t.Fatal(err)
	}
	var requirement runtimecontract.RuntimeValidationProofRequirement
	for _, r := range requirements {
		if r.ValidationRecipeID == "" {
			requirement = r
			break
		}
	}
	if requirement.Hash == "" {
		t.Fatal("missing unpinned behavioral proof requirement")
	}
	singleReq := []runtimecontract.RuntimeValidationProofRequirement{requirement}

	aggregate := RuntimeAggregate{
		ResultFeedbackVersion: runtimecontract.RuntimeResultFeedbackVersionCurrent,
		Definition:            bootstrap.Definition,
		Facts:                 facts,
		Decision: runtimecontract.RuntimeDecision{AuthoritySnapshot: runtimecontract.AuthoritySnapshot{
			ID: "authority-closure-review-parity",
		}},
	}
	workspaceDirectory := t.TempDir()
	workspaceInternalDirectory := t.TempDir()
	manifestPrerequisite := runtimecontract.RuntimePrerequisite{
		ID: "manifest:closure-parity", Kind: runtimecontract.PrerequisiteKindManifest,
		OwnerModuleID: runtimecontract.RuntimeModuleFile,
	}
	shellPrerequisite := runtimecontract.RuntimePrerequisite{
		ID: "operation_admissibility:closure-parity", Kind: runtimecontract.PrerequisiteKindOperationAdmissibility,
		OwnerModuleID:        runtimecontract.RuntimeModuleShell,
		RequiredCapabilities: []string{runtimecontract.RuntimeBlockKindManagedValidationSession},
	}

	executeFileWrite := func(opID, targetRef, content, dispatchID string) runtimecontract.RuntimeOperationReceipt {
		op := runtimecontract.RuntimeOperation{
			ID: opID, Kind: runtimecontract.StepKindFileWrite, TargetRefs: []string{targetRef},
			Parameters: []runtimecontract.OperationParameter{{Name: "content", String: &content}},
		}
		sealed, err := fileevents.SealRuntimeOperation(op)
		if err != nil {
			t.Fatal(err)
		}
		res := sendDefaultNativeProofFileWrite(t, ctx, hub, fileevents.ExecuteFileWriteOperationCommand{
			RuntimeOperationExecutionContext: runtimecontract.RuntimeOperationExecutionContext{
				Execution:   defaultNativeProofExecutionEnvelope(workspaceID, runID, dispatchID, op, nil),
				WorkspaceID: workspaceID, RunID: runID, DispatchID: dispatchID,
				Transaction: runtimecontract.AuthorityTransaction{AuthoritySnapshotID: aggregate.Decision.AuthoritySnapshot.ID, DefinitionRevision: aggregate.Facts.DefinitionRevision, RequiredOutputHash: "required-output-closure-parity"},
				OperationID: op.ID, TargetRefs: []string{targetRef},
				EvidenceKind:                  runtimecontract.EvidenceKindStateChange,
				WorkspaceDeliverableDirectory: workspaceDirectory,
			},
			SealedOperation: sealed,
		})
		if res.Receipt.Outcome != runtimecontract.RuntimeOperationOutcomeAccepted {
			t.Fatalf("File write %s failed: %+v", targetRef, res.Receipt)
		}
		return res.Receipt
	}
	executeFileUpdate := func(opID, targetRef, oldContent, newContent, dispatchID string) runtimecontract.RuntimeOperationReceipt {
		patchType := "file_write"
		baseHash := runtimecontract.RuntimeValidationInputContentHash(oldContent)
		op := runtimecontract.RuntimeOperation{
			ID: opID, Kind: runtimecontract.RuntimeBlockKindPatchApply, TargetRefs: []string{targetRef},
			Parameters: []runtimecontract.OperationParameter{
				{Name: "patchType", String: &patchType},
				{Name: "content", String: &newContent},
				{Name: "baseHash", String: &baseHash},
			},
		}
		sealed, err := fileevents.SealRuntimeOperation(op)
		if err != nil {
			t.Fatal(err)
		}
		resAny, sendErr := hub.Send(magicevent.NewEventWithContext(
			fileevents.TopicExecutePatchApplyOperation,
			runtimecontract.RuntimeModuleOrchestrator,
			runtimecontract.RuntimeModuleFile,
			magicevent.NewHeader(), ctx,
			fileevents.ExecutePatchApplyOperationCommand{
				RuntimeOperationExecutionContext: runtimecontract.RuntimeOperationExecutionContext{
					Execution:                     defaultNativeProofExecutionEnvelope(workspaceID, runID, dispatchID, op, nil),
					WorkspaceID:                   workspaceID,
					RunID:                         runID,
					DispatchID:                    dispatchID,
					Transaction:                   runtimecontract.AuthorityTransaction{AuthoritySnapshotID: aggregate.Decision.AuthoritySnapshot.ID, DefinitionRevision: aggregate.Facts.DefinitionRevision, RequiredOutputHash: "required-output-closure-parity"},
					OperationID:                   op.ID,
					TargetRefs:                    []string{targetRef},
					EvidenceKind:                  runtimecontract.EvidenceKindStateChange,
					WorkspaceDeliverableDirectory: workspaceDirectory,
				},
				SealedOperation: sealed,
			},
		)).Get()
		if sendErr != nil {
			t.Fatal(sendErr)
		}
		receipt := resAny.(fileevents.ExecuteOperationResult).Receipt
		if receipt.Outcome != runtimecontract.RuntimeOperationOutcomeAccepted {
			t.Fatalf("File patch/apply %s failed: %+v", targetRef, receipt)
		}
		return receipt
	}

	initialManifest := sendObservedManifest(t, ctx, hub, aggregate, manifestPrerequisite, workspaceDirectory)
	initialShell := acquireObservedShellValidationCatalog(t, ctx, hub, aggregate, shellPrerequisite, workspaceDirectory, initialManifest, nil, singleReq)
	prep := defaultNativeProofPreparations(t, initialShell.Acquisition.Admissibility, singleReq)[requirement.Hash]

	executeFileWrite("write-gomod", "go.mod", "module example.com/workorch-default-native-proof\ngo 1.26\n", "dispatch-closure-gomod")
	executeFileWrite("write-fixture-fail", "internal/subject/fixture.go", "package subject\nfunc DeliveredValue() int { return 3 }\n", "dispatch-closure-fix-1")
	rootDocs := map[string]string{
		"Makefile":                  "all:\n\tgo test ./...\n",
		"PRD.md":                    "# Product Requirements\n",
		"README.md":                 "# Service README\n",
		"config.example.yaml":       "port: 8080\n",
		"docs/acceptance-report.md": "# Acceptance Report\n",
	}
	for rel, body := range rootDocs {
		safeID := strings.NewReplacer("/", "-", ".", "-").Replace(rel)
		executeFileWrite("write-"+safeID, rel, body, "dispatch-closure-doc-"+safeID)
	}
	var tb strings.Builder
	tb.WriteString("package workorch_validation\nimport (\"testing\"; subject \"example.com/workorch-default-native-proof/internal/subject\")\n")
	for _, check := range prep.CheckAttestations {
		fmt.Fprintf(&tb, "func %s(t *testing.T) { if subject.DeliveredValue() != 4 { t.Fatalf(\"WORKORCH_ASSERTION_V1 code=value_mismatch expected=4 actual=%%d\", subject.DeliveredValue()) } }\n", check.NativeCheckRef)
	}
	executeFileWrite("write-input", prep.TargetRef, tb.String(), "dispatch-closure-input")

	observedManifest := sendObservedManifest(t, ctx, hub, aggregate, manifestPrerequisite, workspaceDirectory)
	reobserved := acquireObservedShellValidationCatalog(t, ctx, hub, aggregate, shellPrerequisite, workspaceDirectory, observedManifest, observedManifest.Manifest.TargetRefs, singleReq)
	catalog := reobserved.Acquisition.Admissibility.Normalized()
	_, ownerBinding, found := runtimecontract.RuntimeValidationSurfaceForProofRequirement(catalog.ValidationSurfaces, requirement)
	if !found || ownerBinding.InputReview == nil {
		t.Fatalf("missing ready binding for closure parity test: found=%v surfaces=%+v", found, catalog.ValidationSurfaces)
	}
	if ownerBinding.CheckAttestations[0].ObservationProtocolRef != "shell/go-test-json/project-multi-failure-behavior" {
		t.Fatalf("unexpected protocol %q", ownerBinding.CheckAttestations[0].ObservationProtocolRef)
	}
	for _, f := range ownerBinding.InputReview.Files {
		if _, isRootDoc := rootDocs[f.TargetRef]; isRootDoc {
			t.Fatalf("pure Go package_closure InputReview.Files leaked unrelated root non-.go file %q", f.TargetRef)
		}
	}

	var focus runtimecontract.RuntimeDefinitionFocus
	for _, df := range bootstrap.DefinitionFocuses {
		if len(df.CoverageWorkItemIDs) == 1 && df.CoverageWorkItemIDs[0] == requirement.CoverageWorkItemID &&
			containsDefaultNativeProofString(df.AcceptedStepKinds, runtimecontract.RuntimeBlockKindManagedValidationSession) {
			focus = df
			break
		}
	}
	if focus.ID == "" {
		t.Fatalf("missing managed validation definition focus for %s", requirement.CoverageWorkItemID)
	}
	coverageBinding, semanticFocus := defaultNativeProofCoverageBinding(t, focus, requirement, ownerBinding, prep.TargetRef)
	recipeID := ownerBinding.ValidationRecipeID
	operation := runtimecontract.RuntimeOperation{
		ID:                  "validate-closure-parity",
		Kind:                runtimecontract.RuntimeBlockKindManagedValidationSession,
		CoverageWorkItemIDs: []common.CoverageWorkItemID{requirement.CoverageWorkItemID},
		BindingRefs:         []string{coverageBinding.ID},
		TargetRefs:          []string{prep.TargetRef},
		Parameters:          []runtimecontract.OperationParameter{{Name: "recipeId", String: &recipeID}},
	}
	sealedFail, err := shellevents.SealRuntimeOperation(operation, catalog, shellevents.RuntimeExecutionSealInput{
		CatalogObservation: reobserved.Acquisition.Observation, TargetRole: semanticFocus.TargetRole,
		ValidationScopeTargetRefs: append([]string(nil), catalog.TargetRefs...), EvidencePolicies: bootstrap.Activation.EvidencePolicies,
		ValidationProofBinding: ownerBinding,
	})
	if err != nil {
		t.Fatal(err)
	}

	// 1. Direct real Shell execution + exact validateRuntimeReviewedInputReads check.
	failDispatchID := "dispatch-closure-fail"
	failEnvelope := defaultNativeProofExecutionEnvelope(workspaceID, runID, failDispatchID, operation, &catalog)
	failRes := sendObservedShellExecution(t, ctx, hub, shellevents.ExecuteOperationCommand{
		RuntimeOperationExecutionContext: runtimecontract.RuntimeOperationExecutionContext{
			Execution: failEnvelope, WorkspaceID: workspaceID, RunID: runID, DispatchID: failDispatchID,
			Transaction:                   runtimecontract.AuthorityTransaction{AuthoritySnapshotID: aggregate.Decision.AuthoritySnapshot.ID, DefinitionRevision: aggregate.Facts.DefinitionRevision, RequiredOutputHash: "required-output-closure-fail"},
			OperationID:                   operation.ID,
			CoverageWorkItemIDs:           append([]common.CoverageWorkItemID(nil), operation.CoverageWorkItemIDs...),
			TargetRefs:                    append([]string(nil), operation.TargetRefs...),
			EvidenceKind:                  runtimecontract.EvidenceKindValidation,
			WorkspaceDeliverableDirectory: workspaceDirectory, WorkspaceInternalDirectory: workspaceInternalDirectory,
		},
		SealedOperation: sealedFail,
	})
	if failRes.Receipt.Outcome != runtimecontract.RuntimeOperationOutcomeRejected || failRes.Receipt.Evidence.OwnerRevisionSet == nil {
		t.Fatalf("expected rejected receipt with OwnerRevisionSet, got %+v", failRes.Receipt)
	}
	if failRes.Receipt.Evidence.Validation == nil || len(failRes.Receipt.Evidence.Validation.CheckFailures) == 0 {
		t.Fatalf("expected rejected validation CheckFailures, got %+v", failRes.Receipt.Evidence.Validation)
	}
	if failRes.Receipt.Feedback == nil || failRes.Receipt.Feedback.OriginalDiagnostic == nil || failRes.Receipt.Feedback.OriginalDiagnostic.ValidationDiagnostic == nil ||
		failRes.Receipt.Feedback.OriginalDiagnostic.ValidationDiagnostic.Class != runtimecontract.ValidationDiagnosticTestFailed {
		t.Fatalf("expected ValidationDiagnosticTestFailed, got %+v", failRes.Receipt.Feedback)
	}
	for _, entry := range failRes.Receipt.Evidence.OwnerRevisionSet.Entries {
		if _, isRootDoc := rootDocs[entry.ResourceID]; isRootDoc {
			t.Fatalf("package_closure OwnerRevisionSet leaked unrelated root non-.go file %q", entry.ResourceID)
		}
	}
	if err := validateRuntimeReviewedInputReads(ownerBinding, *failRes.Receipt.Evidence.OwnerRevisionSet, runtimecontract.RuntimeModuleShell+"/"+string(workspaceID)); err != nil {
		t.Fatalf("validateRuntimeReviewedInputReads failed on closure rejected receipt: %v", err)
	}

	// 2. Full Orchestrator SM-2 commitEvidence -> openRuntimeFailureInputReview -> settleRuntimeFailureInputReview
	// using the real ownerBinding.InputReview.Files and real Shell failRes.Receipt.Evidence.OwnerRevisionSet.Entries.
	convergence := runtimeValidationFailureRepairConvergenceForTest(2)
	a := runtimeValidationFailureRepairAggregateForTest(t, convergence, func(a *RuntimeAggregate) {
		a.Facts.Resources.ProviderCeiling = semanticRequestTestCeiling(a.Facts)
		a.Facts.Capabilities.GovernanceKinds = []string{runtimecontract.RuntimeBlockKindDecisionRequest}
	})
	a.SemanticPlanning = runtimecontract.RuntimeSemanticPlanningLedger{}
	runtimeTestEnsureSemanticPlanningLedger(t, &a, func(a *RuntimeAggregate) {
		for i := range a.Facts.Resources.OperationAdmissibilities {
			c := &a.Facts.Resources.OperationAdmissibilities[i]
			if c.OwnerModuleID != runtimecontract.RuntimeModuleShell {
				continue
			}
			for j := range c.ValidationSurfaces {
				c.ValidationSurfaces[j].InputTargetRefs = []string{prep.TargetRef}
				c.ValidationSurfaces[j].InputTargetOwnerModuleID = runtimecontract.RuntimeModuleFile
				for k := range c.ValidationSurfaces[j].ProofRequirementBindings {
					b := &c.ValidationSurfaces[j].ProofRequirementBindings[k]
					b.InputReview = &runtimecontract.RuntimeValidationInputReviewSubject{
						ProtocolRef:     ownerBinding.InputReview.ProtocolRef,
						EvaluationScope: ownerBinding.InputReview.EvaluationScope,
						Files:           append([]runtimecontract.RuntimeValidationInputReviewFile(nil), ownerBinding.InputReview.Files...),
					}
					b.InputReview.Hash = runtimecontract.StableRuntimeValidationInputReviewSubjectHash(*b.InputReview, *b)
				}
			}
			c.ValidationRecipes[0].InputReviewProtocolRef = runtimecontract.RuntimeValidationInputReviewProtocol
			c.ValidationRecipes[0].AdapterRef = "owner/review"
			c.SnapshotID = runtimecontract.StableRuntimeOperationAdmissibilitySnapshotID(*c)
		}
	})
	runtimeTestProjectSemanticBindingPreimages(t, &a)
	runtimeTestSealCanonicalCWILedger(t, &a)
	a.Decision = mustReduceRuntimeState(t, a.Facts)
	if err := a.Validate(); err != nil {
		t.Fatal("closure SM-2 review baseline", err)
	}
	repo := &durableRuntimeStateRepository{aggregate: a}
	coordinator, err := NewDispatchCoordinator(repo)
	if err != nil {
		t.Fatal(err)
	}
	sealed := sealCandidateForTest(t, repo, validationCandidate())
	evidence := runtimeRejectedValidationEvidenceForTest(t, sealed, "closure-parity-rejection", runtimecontract.ValidationDiagnosticTestFailed)
	attachRuntimeTestOwnerReceipt(t, &repo.aggregate, &evidence)
	o := evidence.Receipt.Evidence.Validation
	check := o.ExecutedChecks[0]
	o.PassedChecks = nil
	o.FailedChecks = []string{check}
	o.FailureDetailProtocolRef = runtimecontract.RuntimeValidationFailureDetailProtocol
	realFail := failRes.Receipt.Evidence.Validation.CheckFailures[0]
	o.CheckFailures = []runtimecontract.RuntimeValidationCheckFailure{{
		CheckRef: check, CaseRef: check, TargetRef: realFail.TargetRef, Line: realFail.Line,
		DiagnosticHash: realFail.DiagnosticHash, ComparisonHash: realFail.ComparisonHash, AssertionText: realFail.AssertionText,
	}}
	realDeps := runtimecontract.CloneRuntimeOwnerRevisionSet(failRes.Receipt.Evidence.OwnerRevisionSet)
	realDeps.DefinitionRevision = a.Definition.Revision
	for i := range realDeps.Entries {
		if realDeps.Entries[i].OwnerInstanceID == runtimecontract.RuntimeModuleShell+"/"+string(workspaceID) {
			realDeps.Entries[i].OwnerInstanceID = runtimecontract.RuntimeModuleShell + "/" + string(a.Facts.WorkspaceID)
		}
	}
	*realDeps = realDeps.WithHash()
	evidence.Receipt.Evidence.OwnerRevisionSet = realDeps
	for i := range repo.aggregate.OperationReceipts {
		if repo.aggregate.OperationReceipts[i].ExecutionKey == evidence.Receipt.ExecutionKey {
			repo.aggregate.OperationReceipts[i] = evidence.Receipt.Clone()
		}
	}
	for i := range repo.aggregate.ActiveDispatch.OperationExecutions {
		repo.aggregate.ActiveDispatch.OperationExecutions[i].OwnerReceiptHash = runtimecontract.StableRuntimeOperationReceiptHash(*evidence.Receipt)
	}
	committed, err := coordinator.commitEvidence(ctx, evidence)
	if err != nil {
		t.Fatalf("commitEvidence failed on closure rejected receipt: %v", err)
	}
	if committed.Aggregate.Facts.Failure != nil && committed.Aggregate.Facts.Failure.Code == "validation_failure_input_snapshot_unavailable" {
		t.Fatalf("closure mismatch triggered validation_failure_input_snapshot_unavailable: %+v", committed.Aggregate.Facts.Failure)
	}
	if committed.Aggregate.SemanticPlanning.Phase != runtimecontract.RuntimeSemanticPlanningRequired || committed.Aggregate.SemanticPlanning.FailureInputReview == nil {
		t.Fatalf("expected FailureInputReview to open, got phase=%s review=%v terminal=%+v", committed.Aggregate.SemanticPlanning.Phase, committed.Aggregate.SemanticPlanning.FailureInputReview != nil, committed.Aggregate.Decision.Terminal)
	}
	_, settled := runtimeSubmitFailureInputReportForTest(t, repo, runtimecontract.RuntimeValidationInputConsistent)
	if settled.Decision.Terminal != nil {
		t.Fatalf("consistent test_failed review unexpectedly terminated: terminal=%+v failure=%+v", settled.Decision.Terminal, settled.Facts.Failure)
	}

	// Fixing internal/subject/fixture.go should produce an accepted behavioral receipt passing validateRuntimeReviewedInputReads.
	executeFileUpdate("write-fixture-pass", "internal/subject/fixture.go", "package subject\nfunc DeliveredValue() int { return 3 }\n", "package subject\nfunc DeliveredValue() int { return 4 }\n", "dispatch-closure-fix-2")
	sealedPass, err := shellevents.SealRuntimeOperation(operation, catalog, shellevents.RuntimeExecutionSealInput{
		CatalogObservation: reobserved.Acquisition.Observation, TargetRole: semanticFocus.TargetRole,
		ValidationScopeTargetRefs: append([]string(nil), catalog.TargetRefs...), EvidencePolicies: bootstrap.Activation.EvidencePolicies,
		ValidationProofBinding: ownerBinding,
	})
	if err != nil {
		t.Fatal(err)
	}
	passRes := sendObservedShellExecution(t, ctx, hub, shellevents.ExecuteOperationCommand{
		RuntimeOperationExecutionContext: runtimecontract.RuntimeOperationExecutionContext{
			Execution:   defaultNativeProofExecutionEnvelope(workspaceID, runID, "dispatch-closure-pass", operation, &catalog),
			WorkspaceID: workspaceID, RunID: runID, DispatchID: "dispatch-closure-pass",
			Transaction: runtimecontract.AuthorityTransaction{AuthoritySnapshotID: aggregate.Decision.AuthoritySnapshot.ID, DefinitionRevision: aggregate.Facts.DefinitionRevision, RequiredOutputHash: "required-output-closure-pass"},
			OperationID: operation.ID, CoverageWorkItemIDs: append([]common.CoverageWorkItemID(nil), operation.CoverageWorkItemIDs...), TargetRefs: append([]string(nil), operation.TargetRefs...), EvidenceKind: runtimecontract.EvidenceKindValidation,
			WorkspaceDeliverableDirectory: workspaceDirectory, WorkspaceInternalDirectory: workspaceInternalDirectory,
		},
		SealedOperation: sealedPass,
	})
	if passRes.Receipt.Outcome != runtimecontract.RuntimeOperationOutcomeAccepted || passRes.Receipt.Evidence.OwnerRevisionSet == nil {
		t.Fatalf("expected accepted closure receipt, got %+v", passRes.Receipt)
	}
	if err := validateRuntimeReviewedInputReads(ownerBinding, *passRes.Receipt.Evidence.OwnerRevisionSet, runtimecontract.RuntimeModuleShell+"/"+string(workspaceID)); err != nil {
		t.Fatalf("validateRuntimeReviewedInputReads failed on closure accepted receipt: %v", err)
	}

	// Unrelated root README.md edit must not change pure Go package_closure InputReview.Hash.
	executeFileUpdate("edit-readme", "README.md", "# Service README\n", "# Service README\nupdated docs only\n", "dispatch-closure-readme-edit")
	afterDocManifest := sendObservedManifest(t, ctx, hub, aggregate, manifestPrerequisite, workspaceDirectory)
	afterDocShell := acquireObservedShellValidationCatalog(t, ctx, hub, aggregate, shellPrerequisite, workspaceDirectory, afterDocManifest, afterDocManifest.Manifest.TargetRefs, singleReq)
	afterDocCatalog := afterDocShell.Acquisition.Admissibility.Normalized()
	_, afterDocBinding, found := runtimecontract.RuntimeValidationSurfaceForProofRequirement(afterDocCatalog.ValidationSurfaces, requirement)
	if !found || afterDocBinding.InputReview == nil {
		t.Fatalf("missing binding after README edit")
	}
	if afterDocBinding.InputReview.Hash != ownerBinding.InputReview.Hash {
		t.Fatalf("unrelated README.md edit drifted pure Go closure InputReview.Hash: before=%s after=%s", ownerBinding.InputReview.Hash, afterDocBinding.InputReview.Hash)
	}
}
