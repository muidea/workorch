package orchestrator

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	cd "github.com/muidea/magicCommon/def"
	magicevent "github.com/muidea/magicCommon/event"
	decisionmodule "github.com/muidea/workorch/internal/modules/blocks/decision"
	decisionbiz "github.com/muidea/workorch/internal/modules/blocks/decision/biz"
	filemodule "github.com/muidea/workorch/internal/modules/blocks/file"
	filebiz "github.com/muidea/workorch/internal/modules/blocks/file/biz"
	llmevents "github.com/muidea/workorch/internal/modules/blocks/llm/pkg/events"
	resultmodule "github.com/muidea/workorch/internal/modules/blocks/result"
	resultbiz "github.com/muidea/workorch/internal/modules/blocks/result/biz"
	runmodule "github.com/muidea/workorch/internal/modules/blocks/run"
	runmodel "github.com/muidea/workorch/internal/modules/blocks/run/pkg/models"
	shellcommon "github.com/muidea/workorch/internal/modules/blocks/shell/pkg/common"
	orchestratorevents "github.com/muidea/workorch/internal/modules/kernel/orchestrator/pkg/events"
	workspacemodule "github.com/muidea/workorch/internal/modules/kernel/workspace"
	"github.com/muidea/workorch/internal/pkg/common"
	filerepository "github.com/muidea/workorch/internal/pkg/repository/file"
	"github.com/muidea/workorch/internal/pkg/repository/memory"
	"github.com/muidea/workorch/internal/pkg/runtimeprofiledecode"
	"github.com/muidea/workorch/internal/pkg/workorchdefaults"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

func loadDefaultSoftwareDevConvergenceForMainline(t *testing.T) (runtimecontract.RuntimeValidationFailureRepairConvergence, runtimecontract.RuntimeImplementationWorkPolicy) {
	t.Helper()
	templates, err := workorchdefaults.BuiltinWorkspaceTemplateDefaults()
	if err != nil {
		t.Fatalf("load builtin templates: %v", err)
	}
	for _, tpl := range templates {
		if tpl.ID != "software-dev" {
			continue
		}
		profiles := runtimeprofiledecode.Decode(tpl.ContextHints["profileContracts"])
		for _, profile := range profiles {
			if profile.ID != "software-dev" {
				continue
			}
			for _, req := range profile.EvidenceRequirements {
				if req.Scope == "dodItem" && req.ID == "*" && req.ValidationFailureRepairConvergence != nil && req.ImplementationWorkPolicy != nil {
					conv := req.ValidationFailureRepairConvergence.Clone()
					for i := range conv.Routes {
						conv.Routes[i].RepairDeclarationTargetSelectorOwnerRef = "mainline-profile"
					}
					policy := req.ImplementationWorkPolicy.Clone()
					policy.TargetSelectorOwnerRef = "mainline-profile"
					policy.InputRevisionProtocolRef = runtimecontract.RuntimeValidationInputRevisionProtocolV1
					policy.ProtectValidationInputs = true
					return conv, policy
				}
			}
		}
	}
	t.Fatal("default software-dev template dodItem repair convergence missing")
	return runtimecontract.RuntimeValidationFailureRepairConvergence{}, runtimecontract.RuntimeImplementationWorkPolicy{}
}

func convergenceLoopMainlineBootstrap(t *testing.T) runtimecontract.RuntimeBootstrap {
	t.Helper()
	conv, implPolicy := loadDefaultSoftwareDevConvergenceForMainline(t)
	bootstrap := validationInputAdditionMainlineBootstrap()
	bootstrap.Definition.CapabilityContract = []string{
		runtimecontract.StepKindFileWrite,
		runtimecontract.StepKindFileEdit,
		runtimecontract.RuntimeBlockKindPatchApply,
		runtimecontract.RuntimeBlockKindManagedValidationSession,
		runtimecontract.RuntimeBlockKindDecisionRequest,
	}
	bootstrap.Requirements = append(bootstrap.Requirements,
		runtimecontract.RuntimeRequirement{
			Kind:                 runtimecontract.PrerequisiteKindCapability,
			OwnerModuleID:        runtimecontract.RuntimeModuleDecision,
			CapabilityClass:      runtimecontract.RuntimeCapabilityClassGovernance,
			RequiredCapabilities: []string{runtimecontract.RuntimeBlockKindDecisionRequest},
		},
	)
	for i := range bootstrap.Requirements {
		if bootstrap.Requirements[i].OwnerModuleID == runtimecontract.RuntimeModuleFile {
			bootstrap.Requirements[i].RequiredCapabilities = append(bootstrap.Requirements[i].RequiredCapabilities, runtimecontract.RuntimeBlockKindPatchApply)
		}
	}
	bootstrap.Activation.EvidencePolicies[0].RecipeAdapterRef = shellcommon.ValidationRecipeAdapterProjectMultiFailureDiagnostic
	bootstrap.Activation.EvidencePolicies[0].RecipeInputReviewProtocolRef = runtimecontract.RuntimeValidationInputReviewProtocol
	bootstrap = runtimeTestBootstrapWithBindings(bootstrap)
	bootstrap = sequentialProjectPurposeBootstrap(t, bootstrap)
	bootstrap.DefinitionFocuses[1].ImplementationWorkPolicy = &implPolicy
	bootstrap.DefinitionFocuses[1].ValidationFailureRepairConvergence = &conv
	bootstrap.Activation.ExecutionContract.ProfileContracts[0].EvidenceRequirements[1].ImplementationWorkPolicy = &implPolicy
	bootstrap.Activation.ExecutionContract.ProfileContracts[0].EvidenceRequirements[1].ValidationFailureRepairConvergence = &conv
	return runtimeTestBootstrapWithBindings(bootstrap)
}

func TestDriveRuntimeMultiStageOutputValidateConvergeRegressLoop(t *testing.T) {
	t.Parallel()
	for _, scenario := range []string{
		"multi_stage_output_validate_converge_regress_loop",
		"protected_input_compile_failed_consistent_reopens_implementation_work",
		"sources_over_capacity_reopens_implementation_work",
		"input_addition_supplement_compile_and_unobserved_revision_loop",
		"behavior_unverifiable_goflags_override_revises_in_place_to_behavioral_pass",
	} {
		t.Run(scenario, func(t *testing.T) {
			runConvergenceLoopMainlineScenario(t, scenario)
		})
	}
}

func runConvergenceLoopMainlineScenario(t *testing.T, scenario string) {
	t.Helper()
	ctx := context.Background()
	hub := magicevent.NewHub(32)
	t.Cleanup(func() { hub.Terminate(ctx) })
	root := t.TempDir()
	directory, internalDir := filepath.Join(root, "workspace"), filepath.Join(root, "internal")
	for _, p := range []string{directory, internalDir} {
		if err := os.MkdirAll(p, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	bootstrap := convergenceLoopMainlineBootstrap(t)
	preparations := runtimeTestPrepareNativeValidationThroughOwners(t, bootstrap, directory)
	requirements, err := runtimecontract.CompileRuntimeValidationProofRequirements(bootstrap.Definition.Revision, bootstrap.CoverageItems, bootstrap.DefinitionFocuses)
	if err != nil || len(requirements) != 1 {
		t.Fatalf("compile validation requirements: count=%d err=%v", len(requirements), err)
	}
	preparation := preparations[requirements[0].Hash]
	ownInputTarget := preparation.TargetRef

	// Scenario-specific workspace setup before Run activation.
	initialFiles := map[string]string{
		"cmd/delivery/main.go": "package main\nimport (\"fmt\"; subject \"example.com/workorch-runtime-native-fixture\")\nfunc main(){fmt.Print(subject.DeliveredValue())}\n",
	}
	ownCheckBody := fmt.Sprintf(`package workorch_validation
import ("testing"; "os/exec"; "path/filepath"; "strings"; subject "example.com/workorch-runtime-native-fixture")
func assertDelivery(t *testing.T) {
	t.Helper()
	if subject.DeliveredValue() != 4 {
		t.Fatalf("WORKORCH_ASSERTION_V1 code=value_mismatch expected=4 actual=%%d", subject.DeliveredValue())
	}
	bin := filepath.Join(t.TempDir(), "delivery")
	build := exec.Command("go", "build", "-buildvcs=false", "-o", bin, "./cmd/delivery")
	build.Dir = "../../.."
	if out, bErr := build.CombinedOutput(); bErr != nil {
		t.Fatalf("build: %%v %%s", bErr, out)
	}
	if out, rErr := exec.Command(bin).Output(); rErr != nil || strings.TrimSpace(string(out)) != "4" {
		t.Fatalf("unexpected binary output: err=%%v out=%%s", rErr, out)
	}
}
`)
	var checkBuilder strings.Builder
	checkBuilder.WriteString(ownCheckBody)
	for _, check := range preparation.CheckAttestations {
		fmt.Fprintf(&checkBuilder, "func %s(t *testing.T) { assertDelivery(t) }\n", check.NativeCheckRef)
	}
	initialFiles[ownInputTarget] = checkBuilder.String()

	switch scenario {
	case "multi_stage_output_validate_converge_regress_loop":
		initialFiles["subject.go"] = "// pending\npackage fixture\nfunc DeliveredValue() int {\n\t_ = string(10)\n\treturn 3\n}\n"
		initialFiles["proxy_test.go"] = "package fixture\nimport \"testing\"\nfunc TestProxyVetAndBehavior(t *testing.T) {\n\t_ = string(10)\n\tif DeliveredValue() != 4 {\n\t\tt.Fatal(\"WORKORCH_ASSERTION_V1 code=value_mismatch expected=4 actual=3\")\n\t}\n}\n"
	case "protected_input_compile_failed_consistent_reopens_implementation_work":
		initialFiles["subject.go"] = "// pending\npackage fixture\nfunc DeliveredValue() int { return 4 }\n"
		initialFiles["proxy_test.go"] = "package fixture\nimport \"testing\"\nfunc TestDeliveredLabel(t *testing.T) {\n\tif DeliveredLabel() != \"delivered\" {\n\t\tt.Fatal(\"wrong label\")\n\t}\n}\n"
	case "sources_over_capacity_reopens_implementation_work":
		initialFiles["subject.go"] = "// pending\npackage fixture\nfunc DeliveredValue() int { return 3 }\n"
		for i := 1; i <= 6; i++ {
			name := fmt.Sprintf("extra%d_test.go", i)
			initialFiles[name] = fmt.Sprintf("package fixture\nimport \"testing\"\nfunc TestOverCapacity%d(t *testing.T) {\n\tif DeliveredValue() != 4 {\n\t\tt.Fatalf(\"mismatch=%%d\", DeliveredValue())\n\t}\n}\n", i)
		}
	case "input_addition_supplement_compile_and_unobserved_revision_loop":
		initialFiles["docs/spec.md"] = "# Delivery spec\nReturns 4.\n"
		initialFiles["subject.go"] = "// pending\npackage fixture\nfunc DeliveredValue() int { return 4 }\n"
		var helperBuilder strings.Builder
		helperBuilder.WriteString("package workorch_validation\nimport (\"os\"; \"testing\")\nfunc helperSpecPath() string { return \"../../../docs/spec.md\" }\nfunc helperForCheck(t *testing.T) {\n\tt.Helper()\n\tif _, err := os.Stat(helperSpecPath()); err != nil {\n\t\tt.Fatal(err)\n\t}\n}\n")
		for _, check := range preparation.CheckAttestations {
			fmt.Fprintf(&helperBuilder, "func %s(t *testing.T) { helperForCheck(t) }\n", check.NativeCheckRef)
		}
		initialFiles[ownInputTarget] = helperBuilder.String()
	case "behavior_unverifiable_goflags_override_revises_in_place_to_behavioral_pass":
		initialFiles["subject.go"] = "// pending\npackage fixture\nfunc DeliveredValue() int { return 4 }\n"
		var overrideBuilder strings.Builder
		overrideBuilder.WriteString(`package workorch_validation
import ("os"; "os/exec"; "path/filepath"; "strings"; "testing")
func assertDeliveryWithGOFLAGSOverride(t *testing.T) {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "delivery")
	build := exec.Command("go", "build", "-buildvcs=false", "-cover", "-o", bin, "./cmd/delivery")
	build.Dir = "../../.."
	build.Env = append(os.Environ(), "GOFLAGS=-trimpath")
	if out, bErr := build.CombinedOutput(); bErr != nil {
		t.Fatalf("build: %v %s", bErr, out)
	}
	if out, rErr := exec.Command(bin).Output(); rErr != nil || strings.TrimSpace(string(out)) != "4" {
		t.Fatalf("unexpected binary output: err=%v out=%s", rErr, out)
	}
}
`)
		for _, check := range preparation.CheckAttestations {
			fmt.Fprintf(&overrideBuilder, "func %s(t *testing.T) { assertDeliveryWithGOFLAGSOverride(t) }\n", check.NativeCheckRef)
		}
		initialFiles[ownInputTarget] = overrideBuilder.String()
	}
	for ref, body := range initialFiles {
		full := filepath.Join(directory, filepath.FromSlash(ref))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	runs := filerepository.NewRunRepository(filepath.Join(root, "runs.json"))
	workspaces := filerepository.NewWorkspaceRepository(filepath.Join(root, "workspaces.json"))
	results := filerepository.NewResultRepository(filepath.Join(root, "results.json"))
	if err := runs.Create(ctx, &runmodel.Run{
		ID: "run-v2", WorkspaceID: "ws-v2", GoalID: "goal-v2", DoDID: "dod-v2",
		DefinitionRevision: bootstrap.Definition.Revision, RuntimeBootstrap: &bootstrap,
		ReconciliationScope: runtimecontract.RuntimeCWIReconciliationScopeCurrentRun, State: common.RunStateActive,
	}); err != nil {
		t.Fatal(err)
	}
	if err := workspaces.Create(ctx, runtimeWorkspaceForPersistedRunTest(t, ctx, runs, "ws-v2", "run-v2", directory, internalDir)); err != nil {
		t.Fatal(err)
	}

	runOwner := runmodule.New()
	if err := runOwner.Configure(runOwnerTestDependencies(runs, nil, nil, hub)); err != nil {
		t.Fatal(err)
	}
	if err := runOwner.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = runOwner.Stop(ctx) })

	workspaceOwner := workspacemodule.New()
	if err := workspaceOwner.Configure(workspaceOwnerTestDependencies(hub, workspaces, workspaces, memory.NewGoalRepository(), memory.NewDoDRepository(), memory.NewWorkspaceTemplateRepository())); err != nil {
		t.Fatal(err)
	}
	if err := workspaceOwner.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = workspaceOwner.Stop(ctx) })

	startRuntimeReceiptTestOwner(t, hub)

	fileOwner := filemodule.New()
	if err := fileOwner.Configure(filebiz.Dependencies{EventHub: hub}); err != nil {
		t.Fatal(err)
	}
	if err := fileOwner.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = fileOwner.Stop(ctx) })

	startRuntimeManagedValidationTestOwner(t, hub)
	startRuntimeProviderCeilingTestOwner(t, hub)

	resultOwner := resultmodule.New()
	resultRepos := testResultOwnerRepositories(results, filerepository.NewArtifactRepository(filepath.Join(root, "artifacts.json")), memory.NewResultWorkspaceDeletionRepository())
	if err := resultOwner.Configure(resultbiz.Dependencies{OwnerRepositories: resultRepos, EventHub: hub}); err != nil {
		t.Fatal(err)
	}
	if err := resultOwner.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = resultOwner.Stop(ctx) })

	tickets := memory.NewDecisionTicketRepository()
	decisionOwner := decisionmodule.New()
	if err := decisionOwner.Configure(decisionbiz.Dependencies{OwnerRepositories: testDecisionOwnerRepositories(tickets, memory.NewDecisionResolutionRepository(), memory.NewDecisionWorkspaceDeletionRepository()), EventHub: hub}); err != nil {
		t.Fatal(err)
	}
	if err := decisionOwner.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = decisionOwner.Stop(ctx) })

	var (
		providerCalls                 atomic.Int64
		sawProtectedInputReview       bool
		sawInputConflictRevision      bool
		sawReopenEffect               bool
		sawPostReopenExclusions       bool
		sawInputAddition              bool
		sawUnobservedSupplementReview bool
		inputRevisionCount            int
		supplementTargetRef           string
		additionNativeCheckRef        string
	)

	provider := magicevent.NewSimpleObserver(runtimecontract.RuntimeModuleLLM, hub)
	provider.Subscribe(llmevents.TopicRequestRuntimeCandidate, func(event magicevent.Event, result magicevent.Result) {
		providerCalls.Add(1)
		command := event.Data().(llmevents.RequestRuntimeCandidateCommand)
		if command.DocumentKind == runtimecontract.RuntimeProviderDocumentSemanticPlan {
			document := validationInputAdditionMainlineSemanticDocument(command)
			// 1. Handle ImplementationWork PurposeChoiceOnly & effect proposal rounds.
			for _, o := range command.SemanticManifest.ProofObligations {
				w := o.ImplementationWork
				if w == nil {
					continue
				}
				if w.PurposeChoiceOnly {
					document.ImplementationIntent = implementationWorkIntentForTest(command.SemanticManifest)
					switch {
					case w.Scope.Request.InputRevision != nil:
						rev := w.Scope.Request.InputRevision
						if scenario == "input_addition_supplement_compile_and_unobserved_revision_loop" {
							if supplementTargetRef == "" || !slices.Contains(rev.InputTargetRefs, supplementTargetRef) {
								result.Set(nil, cd.NewError(cd.Unexpected, fmt.Sprintf("InputRevision missing supplement %q in InputTargetRefs: %+v", supplementTargetRef, rev)))
								return
							}
							sawInputConflictRevision = true
							document.ImplementationPurpose = runtimecontract.RuntimeImplementationWorkPurposeEffect
							document.ImplementationIntent.DependencyTargetRefs = nil
						} else if scenario == "behavior_unverifiable_goflags_override_revises_in_place_to_behavioral_pass" {
							if !slices.Contains(rev.InputTargetRefs, ownInputTarget) {
								result.Set(nil, cd.NewError(cd.Unexpected, fmt.Sprintf("InputRevision missing %q in InputTargetRefs: %+v", ownInputTarget, rev)))
								return
							}
							sawInputConflictRevision = true
							document.ImplementationPurpose = runtimecontract.RuntimeImplementationWorkPurposeEffect
							document.ImplementationIntent.DependencyTargetRefs = nil
						} else {
							if len(rev.FailedSourceInputs) != 1 || rev.FailedSourceInputs[0].TargetRef != "proxy_test.go" || !slices.Contains(rev.InputTargetRefs, "proxy_test.go") {
								result.Set(nil, cd.NewError(cd.Unexpected, fmt.Sprintf("InputRevision missing proxy_test.go FailedSourceInputs: %+v", rev)))
								return
							}
							sawInputConflictRevision = true
							document.ImplementationPurpose = runtimecontract.RuntimeImplementationWorkPurposeEffect
							document.ImplementationIntent.DependencyTargetRefs = []string{"proxy_test.go"}
						}
					case w.PreviousRound != nil && w.Scope.Request.InputRevision == nil:
						// Already ran a work round; if reopen triggered a follow-up work round, check whether subject.go still needs fixing.
						subjectBytes, _ := os.ReadFile(filepath.Join(directory, "subject.go"))
						if scenario == "protected_input_compile_failed_consistent_reopens_implementation_work" && !strings.Contains(string(subjectBytes), "DeliveredLabel") {
							document.ImplementationPurpose = runtimecontract.RuntimeImplementationWorkPurposeEffect
						} else if scenario == "sources_over_capacity_reopens_implementation_work" && strings.Contains(string(subjectBytes), "return 3") {
							document.ImplementationPurpose = runtimecontract.RuntimeImplementationWorkPurposeEffect
						} else {
							document.ImplementationPurpose = runtimecontract.RuntimeImplementationWorkPurposeTerminal
							document.ImplementationIntent.SelectedRequirementRefs = nil
							for idx := range document.ImplementationIntent.RequirementReviews {
								document.ImplementationIntent.RequirementReviews[idx].WorkRequired = false
							}
						}
					case w.PreviousRound == nil && (scenario == "protected_input_compile_failed_consistent_reopens_implementation_work" || scenario == "sources_over_capacity_reopens_implementation_work"):
						// On initial entry before first validation, proceed straight to validation;
						// once Failure/ReopenImplementationWork resets CWI, reopen will activate below.
						hasRejectedValidation := false
						for _, receipt := range command.SemanticContext.ExecutionHistory.Receipts {
							if receipt.OperationKind == runtimecontract.RuntimeBlockKindManagedValidationSession && receipt.ObservedState == runtimecontract.RuntimeOperationOutcomeRejected {
								hasRejectedValidation = true
								break
							}
						}
						if hasRejectedValidation {
							if scenario == "protected_input_compile_failed_consistent_reopens_implementation_work" && !slices.Contains(w.ExcludedTargetRefs, "proxy_test.go") {
								result.Set(nil, cd.NewError(cd.Unexpected, fmt.Sprintf("reopened consistent work did not keep proxy_test.go write-protected: excluded=%v", w.ExcludedTargetRefs)))
								return
							}
							if scenario == "sources_over_capacity_reopens_implementation_work" && !slices.Contains(w.ExcludedTargetRefs, "extra1_test.go") {
								result.Set(nil, cd.NewError(cd.Unexpected, fmt.Sprintf("reopened over-capacity work did not keep test inputs write-protected: excluded=%v", w.ExcludedTargetRefs)))
								return
							}
							sawPostReopenExclusions = true
							sawReopenEffect = true
							document.ImplementationPurpose = runtimecontract.RuntimeImplementationWorkPurposeEffect
						} else {
							document.ImplementationPurpose = runtimecontract.RuntimeImplementationWorkPurposeTerminal
							document.ImplementationIntent.SelectedRequirementRefs = nil
							for idx := range document.ImplementationIntent.RequirementReviews {
								document.ImplementationIntent.RequirementReviews[idx].WorkRequired = false
							}
						}
					default:
						document.ImplementationPurpose = runtimecontract.RuntimeImplementationWorkPurposeTerminal
						document.ImplementationIntent.SelectedRequirementRefs = nil
						for idx := range document.ImplementationIntent.RequirementReviews {
							document.ImplementationIntent.RequirementReviews[idx].WorkRequired = false
						}
					}
					payload, err := runtimecontract.EncodeRuntimeSemanticPlanPayloadWithManifest(command.SemanticManifest, document)
					if err != nil {
						result.Set(nil, cd.NewError(cd.Unexpected, err.Error()))
						return
					}
					result.Set(runtimeProviderResultWithAuditForTest(command, llmevents.RequestRuntimeCandidateResult{
						DocumentKind: command.DocumentKind, RequestIdentity: command.RequestIdentity,
						ExpectedDocumentHash: runtimeExpectedDocumentHash(command.ExpectedDocument),
						DocumentOutcome:      runtimeCompleteDocumentOutcome(command.ExpectedDocument, payload),
					}), nil)
					return
				}
				if document.PlanStep == runtimecontract.RuntimeSemanticPlanStepProofBatch && !w.PurposeChoiceOnly {
					target := "subject.go"
					if w.Scope.Request.InputRevision != nil {
						switch scenario {
						case "input_addition_supplement_compile_and_unobserved_revision_loop":
							target = supplementTargetRef
						case "behavior_unverifiable_goflags_override_revises_in_place_to_behavioral_pass":
							target = ownInputTarget
						default:
							target = "proxy_test.go"
						}
					}
					document.Proposals = []runtimecontract.RuntimeSemanticProofProposal{{
						CoverageWorkItemID:    o.CoverageWorkItemID,
						OwnerModuleID:         runtimecontract.RuntimeModuleFile,
						OperationKind:         runtimecontract.StepKindFileEdit,
						DeclarationRef:        runtimecontract.RuntimeSemanticCurrentDeclarationRef(o),
						RequiredEvidenceKinds: []string{runtimecontract.EvidenceKindStateChange},
						RequiredEffectScopes:  []runtimecontract.RuntimeEffectScope{runtimecontract.RuntimeEffectWorkspaceDurable},
						Target: runtimecontract.RuntimeOperationTargetAuthorization{
							Policy:               runtimecontract.RuntimeOperationTargetPolicyExistingOwnerScope,
							OwnerScopeTargetRefs: []string{target},
						},
					}}
				}
			}
			// 2. Handle Confirmed Repair proposals on ValidationFailureRepair obligations.
			if document.PlanStep == runtimecontract.RuntimeSemanticPlanStepProofBatch {
				for i := range document.Proposals {
					for _, obligation := range command.SemanticManifest.ProofObligations {
						if repair := obligation.ValidationFailureRepair; repair != nil && obligation.CoverageWorkItemID == document.Proposals[i].CoverageWorkItemID {
							p := &document.Proposals[i]
							p.OperationKind = repair.RepairOperationKinds[0]
							prospectiveTargets := append([]string(nil), repair.RepairDeclarationTargetSelectorCandidateRefs...)
							if repair.InputAddition.TargetRef != "" {
								prospectiveTargets = []string{repair.InputAddition.TargetRef}
							}
							p.Target = runtimecontract.RuntimeOperationTargetAuthorization{
								Policy:                    repair.RepairTargetPolicy,
								OwnerSelectorRefs:         []string{repair.RepairOperationTargetSelectorRef},
								ProspectiveConstraintRefs: repair.RepairConstraintRefs,
								ProspectiveTargetRefs:     prospectiveTargets,
							}
						}
					}
				}
			}
			// 3. Handle ValidationInputReview / FailureInputReview on proposals.
			failureReview := command.SemanticManifest.FailureInputReview
			for i := range document.Proposals {
				proposal := &document.Proposals[i]
				binding, found := runtimecontract.RuntimeSemanticValidationInputReviewBinding(*proposal, command.SemanticManifest.OwnerCatalogs)
				if !found {
					continue
				}
				conclusion := runtimecontract.RuntimeValidationInputConsistent
				reviewTargets := []string{ownInputTarget}
				depTargets := []string(nil)
				reason := "The input accurately asserts the declared delivery criterion."
				finding := runtimecontract.RuntimeValidationInputCovered
				if failureReview != nil && failureReview.Feedback.Diagnostic != nil &&
					failureReview.Feedback.Diagnostic.ValidationDiagnostic != nil {
					diag := failureReview.Feedback.Diagnostic.ValidationDiagnostic
					if scenario == "input_addition_supplement_compile_and_unobserved_revision_loop" {
						if supplementTargetRef == "" {
							result.Set(nil, cd.NewError(cd.Unexpected, "FailureInputReview arrived before supplementTargetRef was created"))
							return
						}
						switch diag.OwnerCode {
						case shellcommon.ValidationDiagnosticCodeInputCompileFailed:
							if len(diag.FailureLocations) == 0 {
								result.Set(nil, cd.NewError(cd.Unexpected, fmt.Sprintf("supplement compile FailureInputReview missing FailureLocations: %+v", failureReview.Feedback)))
								return
							}
							sawProtectedInputReview = true
							conclusion = runtimecontract.RuntimeValidationInputConflict
							finding = runtimecontract.RuntimeValidationInputConflicting
							reviewTargets = []string{supplementTargetRef}
							reason = "supplement test input redeclares helperForCheck from sibling input; revise supplement in place"
						case "validation_workspace_behavior_supplement_unobserved":
							if diag.Unavailability != runtimecontract.ValidationDiagnosticBehaviorUnobserved ||
								failureReview.Feedback.Validation == nil ||
								len(failureReview.Feedback.Validation.IncompleteChecks) == 0 ||
								len(failureReview.Feedback.Validation.FailedChecks) != 0 {
								result.Set(nil, cd.NewError(cd.Unexpected, fmt.Sprintf("unexpected unobserved-supplement FailureInputReview feedback: diag=%+v val=%+v", diag, failureReview.Feedback.Validation)))
								return
							}
							sawUnobservedSupplementReview = true
							conclusion = runtimecontract.RuntimeValidationInputConflict
							finding = runtimecontract.RuntimeValidationInputConflicting
							reviewTargets = []string{supplementTargetRef}
							reason = "supplement test input only inspects docs without exercising workspace delivery behavior; revise supplement in place"
						}
					} else if scenario == "behavior_unverifiable_goflags_override_revises_in_place_to_behavioral_pass" && diag.OwnerCode == "validation_workspace_behavior_unverifiable" {
						if diag.Class != runtimecontract.ValidationDiagnosticOutputInconclusive ||
							diag.Unavailability != runtimecontract.ValidationDiagnosticBehaviorUnobserved ||
							diag.TimedOut ||
							failureReview.Feedback.Validation == nil ||
							len(failureReview.Feedback.Validation.IncompleteChecks) == 0 ||
							len(failureReview.Feedback.Validation.FailedChecks) != 0 {
							result.Set(nil, cd.NewError(cd.Unexpected, fmt.Sprintf("unexpected unverifiable-behavior FailureInputReview feedback: diag=%+v val=%+v", diag, failureReview.Feedback.Validation)))
							return
						}
						sawProtectedInputReview = true
						conclusion = runtimecontract.RuntimeValidationInputConflict
						finding = runtimecontract.RuntimeValidationInputConflicting
						reviewTargets = []string{ownInputTarget}
						reason = "validation test overrides GOFLAGS and passes bare -cover producing mode: set; revise in place to inherit owner GOFLAGS and GOCOVERDIR cleanly"
					} else if diag.OwnerCode == shellcommon.ValidationDiagnosticCodeInputCompileFailed {
						sawProtectedInputReview = true
						if len(diag.FailureLocations) == 0 || failureReview.Feedback.Validation == nil || len(failureReview.Feedback.Validation.FailedSourceInputs) == 0 {
							result.Set(nil, cd.NewError(cd.Unexpected, fmt.Sprintf("build input review missing FailureLocations or FailedSourceInputs: %+v", failureReview.Feedback)))
							return
						}
						for _, src := range failureReview.Feedback.Validation.FailedSourceInputs {
							if src.TargetRef == "proxy_test.go" && strings.Contains(src.Content, "string(10)") {
								conclusion = runtimecontract.RuntimeValidationInputConflict
								depTargets = []string{"proxy_test.go"}
								finding = runtimecontract.RuntimeValidationInputConflicting
								reason = "proxy_test.go fails go vet on string(10); revise the test input cleanly while preserving assertions."
							}
						}
					}
				}
				review := &runtimecontract.RuntimeValidationInputReview{SubjectHash: binding.InputReview.Hash}
				for _, check := range binding.RequiredCheckRefs {
					item := runtimecontract.RuntimeValidationInputCheckReview{
						RequiredCheckRef:     check,
						Conclusion:           conclusion,
						Reason:               reason,
						InputTargetRefs:      reviewTargets,
						DependencyTargetRefs: depTargets,
					}
					for _, coverage := range command.SemanticManifest.CoverageItems {
						if coverage.ID == proposal.CoverageWorkItemID {
							criterion := coverage.TargetText
							for _, source := range coverage.SourceObligationChecks {
								if source.CheckRef == check {
									criterion = source.Criterion
								}
							}
							item.Obligations = []runtimecontract.RuntimeValidationInputObligationReview{{
								CriterionText:   criterion,
								Finding:         finding,
								Reason:          reason,
								InputTargetRefs: reviewTargets,
							}}
						}
					}
					review.Checks = append(review.Checks, item)
				}
				for _, source := range binding.InputReview.DiagnosticSources {
					sourceConclusion := runtimecontract.RuntimeValidationInputConsistent
					if scenario == "input_addition_supplement_compile_and_unobserved_revision_loop" {
						if source.InputTargetRef == supplementTargetRef && conclusion == runtimecontract.RuntimeValidationInputConflict {
							sourceConclusion = runtimecontract.RuntimeValidationInputConflict
						}
					} else if source.InputTargetRef == "proxy_test.go" {
						proxyBody, _ := os.ReadFile(filepath.Join(directory, "proxy_test.go"))
						if strings.Contains(string(proxyBody), "string(10)") {
							sourceConclusion = runtimecontract.RuntimeValidationInputConflict
						}
					}
					review.DiagnosticSources = append(review.DiagnosticSources, runtimecontract.RuntimeValidationDiagnosticSourceReview{
						SourceRef:       source.SourceRef,
						Conclusion:      sourceConclusion,
						Reason:          "Diagnostic source checked against exact workspace bytes.",
						InputTargetRefs: []string{source.InputTargetRef},
					})
				}
				proposal.ValidationInputReview = review
			}
			payload, err := runtimecontract.EncodeRuntimeSemanticPlanPayloadWithManifest(command.SemanticManifest, document)
			if err != nil {
				result.Set(nil, cd.NewError(cd.Unexpected, fmt.Sprintf("encode semantic plan: %v", err)))
				return
			}
			result.Set(runtimeProviderResultWithAuditForTest(command, llmevents.RequestRuntimeCandidateResult{
				DocumentKind: command.DocumentKind, RequestIdentity: command.RequestIdentity,
				ExpectedDocumentHash: runtimeExpectedDocumentHash(command.ExpectedDocument),
				DocumentOutcome:      runtimeCompleteDocumentOutcome(command.ExpectedDocument, payload),
			}), nil)
			return
		}

		var candidate runtimecontract.RuntimeCandidate
		switch command.Decision.State {
		case runtimecontract.ConvergenceStateNeedStateChange:
			if scenario == "input_addition_supplement_compile_and_unobserved_revision_loop" &&
				len(command.CandidateManifest.Operations) == 1 &&
				command.CandidateManifest.Operations[0].Kind == runtimecontract.StepKindFileWrite {
				if command.CandidateContext.Failure == nil || command.CandidateContext.Failure.ValidationDiagnostic == nil ||
					command.CandidateContext.Failure.ValidationDiagnostic.InputAddition.TargetRef == "" {
					result.Set(nil, cd.NewError(cd.Unexpected, fmt.Sprintf("inputAddition NeedStateChange missing diagnostic InputAddition: %+v", command.CandidateContext.Failure)))
					return
				}
				foundSiblingHelper := false
				for _, cat := range command.CandidateContext.Resources.OperationAdmissibilities {
					for _, surf := range cat.ValidationSurfaces {
						for _, b := range surf.ProofRequirementBindings {
							if b.InputReview == nil {
								continue
							}
							for _, f := range b.InputReview.Files {
								if f.TargetRef == ownInputTarget && strings.Contains(f.Content, "func helperSpecPath") {
									foundSiblingHelper = true
								}
							}
						}
					}
				}
				if !foundSiblingHelper {
					result.Set(nil, cd.NewError(cd.Unexpected, fmt.Sprintf("inputAddition context missing sibling InputReview file %q with helperSpecPath", ownInputTarget)))
					return
				}
				addition := command.CandidateContext.Failure.ValidationDiagnostic.InputAddition
				sawInputAddition = true
				supplementTargetRef = addition.TargetRef
				additionNativeCheckRef = addition.NativeCheckRef
				content := fmt.Sprintf("package workorch_validation\nimport (\"os\"; \"testing\")\nfunc helperSpecPath() string { return \"../../../docs/spec.md\" }\nfunc %s(t *testing.T) {\n\tif _, err := os.Stat(helperSpecPath()); err != nil {\n\t\tt.Fatal(err)\n\t}\n}\n", additionNativeCheckRef)
				candidate.StateChange = &runtimecontract.StateChangeCandidate{
					Operations: []runtimecontract.StateChangingOperation{{
						Operation: runtimecontract.RuntimeOperation{
							ID:                  "create-input-addition",
							Kind:                runtimecontract.StepKindFileWrite,
							TargetRefs:          []string{addition.TargetRef},
							CoverageWorkItemIDs: command.Decision.Focus.CoverageWorkItemIDs,
							Parameters: []runtimecontract.OperationParameter{
								{Name: "content", String: &content},
							},
						},
					}},
				}
				break
			}
			var target, oldText, newText string
			switch {
			case command.CandidateManifest.ImplementationWorkingBinding != nil && command.CandidateManifest.ImplementationWorkingBinding.InputRevision != nil:
				if scenario == "input_addition_supplement_compile_and_unobserved_revision_loop" {
					inputRevisionCount++
					target = supplementTargetRef
					curBytes, readErr := os.ReadFile(filepath.Join(directory, filepath.FromSlash(target)))
					if readErr != nil {
						result.Set(nil, cd.NewError(cd.Unexpected, fmt.Sprintf("read supplement before revision: %v", readErr)))
						return
					}
					oldText = string(curBytes)
					if inputRevisionCount == 1 {
						newText = fmt.Sprintf("package workorch_validation\nimport (\"os\"; \"testing\")\nfunc %s(t *testing.T) {\n\tif _, err := os.Stat(\"../../../docs/spec.md\"); err != nil {\n\t\tt.Fatal(err)\n\t}\n}\n", additionNativeCheckRef)
					} else {
						newText = fmt.Sprintf("package workorch_validation\nimport (\"testing\"; subject \"example.com/workorch-runtime-native-fixture\")\nfunc %s(t *testing.T) {\n\tif subject.DeliveredValue() != 4 {\n\t\tt.Fatalf(\"expected=4 actual=%%d\", subject.DeliveredValue())\n\t}\n}\n", additionNativeCheckRef)
					}
				} else if scenario == "behavior_unverifiable_goflags_override_revises_in_place_to_behavioral_pass" {
					inputRevisionCount++
					target = ownInputTarget
					oldText = "import (\"os\"; \"os/exec\"; \"path/filepath\"; \"strings\"; \"testing\")\nfunc assertDeliveryWithGOFLAGSOverride(t *testing.T) {\n\tt.Helper()\n\tbin := filepath.Join(t.TempDir(), \"delivery\")\n\tbuild := exec.Command(\"go\", \"build\", \"-buildvcs=false\", \"-cover\", \"-o\", bin, \"./cmd/delivery\")\n\tbuild.Dir = \"../../..\"\n\tbuild.Env = append(os.Environ(), \"GOFLAGS=-trimpath\")"
					newText = "import (\"os/exec\"; \"path/filepath\"; \"strings\"; \"testing\")\nfunc assertDeliveryWithGOFLAGSOverride(t *testing.T) {\n\tt.Helper()\n\tbin := filepath.Join(t.TempDir(), \"delivery\")\n\tbuild := exec.Command(\"go\", \"build\", \"-buildvcs=false\", \"-o\", bin, \"./cmd/delivery\")\n\tbuild.Dir = \"../../..\""
				} else {
					target = "proxy_test.go"
					oldText = "\t_ = string(10)\n"
					newText = ""
				}
			case command.CandidateManifest.ImplementationWorkingBinding != nil:
				target = "subject.go"
				if scenario == "protected_input_compile_failed_consistent_reopens_implementation_work" {
					oldText = "func DeliveredValue() int { return 4 }\n"
					newText = "func DeliveredValue() int { return 4 }\nfunc DeliveredLabel() string { return \"delivered\" }\n"
				} else {
					oldText = "return 3"
					newText = "return 4"
				}
			default:
				target = "subject.go"
				body, _ := os.ReadFile(filepath.Join(directory, "subject.go"))
				if strings.Contains(string(body), "// pending") {
					oldText = "// pending"
					newText = "// delivered"
				} else if strings.Contains(string(body), "\t_ = string(10)\n") {
					oldText = "\t_ = string(10)\n"
					newText = ""
				} else if strings.Contains(string(body), "return 3") {
					oldText = "return 3"
					newText = "return 4"
				}
			}
			candidate.StateChange = &runtimecontract.StateChangeCandidate{
				Operations: []runtimecontract.StateChangingOperation{{
					Operation: runtimecontract.RuntimeOperation{
						ID:                  "edit-deliverable",
						Kind:                runtimecontract.StepKindFileEdit,
						TargetRefs:          []string{target},
						CoverageWorkItemIDs: command.Decision.Focus.CoverageWorkItemIDs,
						Parameters: []runtimecontract.OperationParameter{
							{Name: "oldText", String: &oldText},
							{Name: "newText", String: &newText},
						},
					},
				}},
			}
		case runtimecontract.ConvergenceStateNeedValidation:
			candidate = runtimeManagedShellValidationCandidate("validate", command.Decision.Focus.CoverageWorkItemIDs[0], "subject.go", "behavior-validation")
		case runtimecontract.ConvergenceStateNeedAssessment:
			candidate = runtimeSatisfiedAssessmentCandidate(command, "exact owner evidence satisfies coverage")
		default:
			result.Set(nil, cd.NewError(cd.Unexpected, "unexpected provider action "+string(command.Decision.State)))
			return
		}
		result.Set(runtimeCandidateResultForTest(t, command, candidate), nil)
	})
	t.Cleanup(func() { provider.Unsubscribe(llmevents.TopicRequestRuntimeCandidate) })

	owner := newRuntimeTestOwner()
	if err := owner.ConfigureRuntimeRepository(runtimeStateRepository{hub: hub}); err != nil {
		t.Fatal(err)
	}
	module := newTestBiz(owner, hub, &recordingBackgroundRoutine{})
	module.evidenceRecords = memory.NewEvidenceRecordRepository()

	if _, err := module.driveRuntimeLocked(ctx, orchestratorevents.DriveRuntimeCommand{WorkspaceID: "ws-v2", RunID: "run-v2"}); err != nil {
		t.Fatalf("driveRuntimeLocked: %v", err)
	}

	state, err := module.loadRuntime(ctx, "ws-v2", "run-v2")
	if err != nil {
		t.Fatal(err)
	}
	if err := state.Validate(); err != nil {
		t.Fatalf("final aggregate invalid: %v", err)
	}
	if state.Decision.State != runtimecontract.ConvergenceStateComplete || state.Decision.Terminal == nil || state.Decision.Terminal.Code != "coverage_satisfied" {
		t.Fatalf("expected completed run, got state=%s failure=%+v terminal=%+v repair=%+v",
			state.Decision.State, state.Facts.Failure, state.Decision.Terminal, state.Facts.Repair)
	}
	for _, item := range state.Facts.Coverage {
		if item.State != runtimecontract.RuntimeCoverageItemStateSatisfied {
			t.Fatalf("expected all CWIs satisfied, got %+v", state.Facts.Coverage)
		}
	}

	switch scenario {
	case "multi_stage_output_validate_converge_regress_loop":
		if !sawProtectedInputReview || !sawInputConflictRevision {
			t.Fatalf("expected protected-input FailureInputReview and InputRevision conflict path: review=%t revision=%t", sawProtectedInputReview, sawInputConflictRevision)
		}
		if len(state.ImplementationWork.Rounds) != 1 || state.ImplementationWork.Rounds[0].ScopeRequest.InputRevision == nil {
			t.Fatalf("expected 1 InputRevision round fixing proxy_test.go, got %+v", state.ImplementationWork.Rounds)
		}
		if len(state.ImplementationWork.Reopens) != 0 {
			t.Fatalf("did not expect ReopenImplementationWork on conflict path, got %+v", state.ImplementationWork.Reopens)
		}
		var valRejected, valAccepted, confirmedRepairs int
		for _, r := range state.OperationReceipts {
			if r.Evidence.Validation != nil && r.Evidence.Validation.ExecutionConjunction != nil {
				if r.Outcome == runtimecontract.RuntimeOperationOutcomeRejected {
					valRejected++
				} else if r.Outcome == runtimecontract.RuntimeOperationOutcomeAccepted {
					valAccepted++
				}
			}
		}
		for _, d := range state.CompletedDispatches {
			if d.RepairCommitment != nil && d.RepairCommitment.Purpose == runtimecontract.RuntimeDispatchRepairPurposeConfirmedValidation {
				confirmedRepairs++
			}
		}
		if valRejected != 3 || valAccepted != 1 || confirmedRepairs != 2 {
			t.Fatalf("expected 3 rejected validations + 2 confirmed repairs + 1 InputRevision + 1 accepted regression, got rejected=%d accepted=%d confirmedRepairs=%d",
				valRejected, valAccepted, confirmedRepairs)
		}
	case "protected_input_compile_failed_consistent_reopens_implementation_work":
		if state.Facts.Failure != nil {
			t.Fatalf("expected cleared failure after reopen completion, got %+v", state.Facts.Failure)
		}
		if !sawProtectedInputReview || !sawReopenEffect || !sawPostReopenExclusions {
			t.Fatalf("expected protected-input consistent -> reopen path preserving exclusions: review=%t reopen=%t excluded=%t", sawProtectedInputReview, sawReopenEffect, sawPostReopenExclusions)
		}
		if len(state.ImplementationWork.Reopens) != 1 || state.ImplementationWork.Reopens[0].RouteID != "validation-input-compile-failure-to-implementation-work" {
			t.Fatalf("expected reopen route validation-input-compile-failure-to-implementation-work, got %+v", state.ImplementationWork.Reopens)
		}
	case "sources_over_capacity_reopens_implementation_work":
		if state.Facts.Failure != nil {
			t.Fatalf("expected cleared failure after reopen completion, got %+v", state.Facts.Failure)
		}
		if !sawReopenEffect || !sawPostReopenExclusions {
			t.Fatalf("expected sources_over_capacity reopen preserving test exclusions: reopen=%t excluded=%t", sawReopenEffect, sawPostReopenExclusions)
		}
		if len(state.ImplementationWork.Reopens) != 1 || state.ImplementationWork.Reopens[0].RouteID != "sources-over-capacity-to-implementation-work" {
			t.Fatalf("expected reopen route sources-over-capacity-to-implementation-work, got %+v", state.ImplementationWork.Reopens)
		}
	case "input_addition_supplement_compile_and_unobserved_revision_loop":
		if !sawInputAddition || !sawProtectedInputReview || !sawUnobservedSupplementReview || !sawInputConflictRevision || inputRevisionCount != 2 {
			t.Fatalf("expected full inputAddition -> compile review -> revision(1) -> unobserved supplement review -> revision(2) loop: addition=%t compileReview=%t suppReview=%t conflictRevision=%t revisions=%d",
				sawInputAddition, sawProtectedInputReview, sawUnobservedSupplementReview, sawInputConflictRevision, inputRevisionCount)
		}
		if len(state.ImplementationWork.Reopens) != 0 {
			t.Fatalf("expected conflict-driven in-place revisions without ReopenImplementationWork, got %+v", state.ImplementationWork.Reopens)
		}
	case "behavior_unverifiable_goflags_override_revises_in_place_to_behavioral_pass":
		if !sawProtectedInputReview || !sawInputConflictRevision || inputRevisionCount != 1 {
			t.Fatalf("expected unverifiable behavior review -> single in-place revision loop: review=%t conflictRevision=%t revisions=%d",
				sawProtectedInputReview, sawInputConflictRevision, inputRevisionCount)
		}
		if len(state.ImplementationWork.Reopens) != 0 {
			t.Fatalf("expected conflict-driven in-place revision without ReopenImplementationWork, got %+v", state.ImplementationWork.Reopens)
		}
	}

	callsBeforeReplay := providerCalls.Load()
	if _, err := module.driveRuntimeLocked(ctx, orchestratorevents.DriveRuntimeCommand{WorkspaceID: "ws-v2", RunID: "run-v2"}); err != nil {
		t.Fatalf("idempotent replay driveRuntimeLocked failed: %v", err)
	}
	if !reflect.DeepEqual(providerCalls.Load(), callsBeforeReplay) {
		t.Fatalf("replay consumed extra provider calls: %d -> %d", callsBeforeReplay, providerCalls.Load())
	}
}
