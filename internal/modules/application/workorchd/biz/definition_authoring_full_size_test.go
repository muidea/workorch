package biz

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	magicevent "github.com/muidea/magicCommon/event"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/activationports"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/workspaceports"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/testkit"
	workorchdevents "github.com/muidea/workorch/internal/modules/application/workorchd/pkg/events"
	"github.com/muidea/workorch/internal/modules/application/workorchd/service/server"
	basebiz "github.com/muidea/workorch/internal/modules/base/biz"
	llmevents "github.com/muidea/workorch/internal/modules/blocks/llm/pkg/events"
	runevents "github.com/muidea/workorch/internal/modules/blocks/run/pkg/events"
	shellcommon "github.com/muidea/workorch/internal/modules/blocks/shell/pkg/common"
	workspaceevents "github.com/muidea/workorch/internal/modules/kernel/workspace/pkg/events"
	workspace "github.com/muidea/workorch/internal/modules/kernel/workspace/pkg/models"
	workspacetestkit "github.com/muidea/workorch/internal/modules/kernel/workspace/pkg/testkit"
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/definitionconfiguration"
	"github.com/muidea/workorch/internal/pkg/runtimeprojection"
	"github.com/muidea/workorch/internal/pkg/workorchdefinitioncontract"
	"github.com/muidea/workorch/internal/pkg/workorcheventpayload"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

// 只模拟外部 provider；创作、模板、审查记账、确认与准入均使用真实 owners。
type fullSizeAuthoringProviderHub struct {
	magicevent.Hub
	complete func(llmevents.CompleteProviderDocumentCommand) llmevents.CompleteProviderDocumentResult
}

// 本测试停在 SM-1 materialization；抑制异步 drive 通知，不执行 Runtime/provider。
func (h *fullSizeAuthoringProviderHub) Post(ev magicevent.Event) {
	if ev.ID() == runevents.TopicRunStateChanged {
		return
	}
	h.Hub.Post(ev)
}

func (h *fullSizeAuthoringProviderHub) Send(ev magicevent.Event) magicevent.Result {
	result := magicevent.NewResult(ev.ID(), ev.Source(), ev.Destination())
	switch ev.ID() {
	case llmevents.TopicLLMCommandValidateInferenceSelection:
		command := ev.Data().(llmevents.ValidateProviderInferenceSelectionCommand)
		result.Set(llmevents.ValidateProviderInferenceSelectionResult{Selection: command.Selection, CapabilityRevision: "test-provider-readiness"}, nil)
	case llmevents.TopicLLMCommandCompleteProviderDocument:
		result.Set(h.complete(ev.Data().(llmevents.CompleteProviderDocumentCommand)), nil)
	default:
		return h.Hub.Send(ev)
	}
	return result
}

type authoringActivationObservationHub struct {
	magicevent.Hub
	query func(workspaceevents.QueryDefinitionAuthoringResult) workspaceevents.QueryDefinitionAuthoringResult
}

func (h authoringActivationObservationHub) Send(ev magicevent.Event) magicevent.Result {
	response := h.Hub.Send(ev)
	if ev.ID() != workspaceevents.TopicWorkspaceDefinitionAuthoringQuery {
		return response
	}
	data, err := response.Get()
	if err != nil {
		return response
	}
	result := magicevent.NewResult(ev.ID(), ev.Source(), ev.Destination())
	result.Set(h.query(data.(workspaceevents.QueryDefinitionAuthoringResult)), nil)
	return result
}

func TestSoftwareDevRestartCompilesReviewedDefaultForFullSizeDefinition(t *testing.T) {
	testSoftwareDevFullSizeRestart(t, false)
}

func TestSoftwareDevFullSizeRestartUsesCurrentMethodsWithOriginalRequiredSources(t *testing.T) {
	testSoftwareDevFullSizeRestart(t, true)
}

func testSoftwareDevFullSizeRestart(t *testing.T, updateMethods bool) {
	t.Helper()
	ctx := context.Background()
	root := filepath.Join(t.TempDir(), "data")
	hub := &fullSizeAuthoringProviderHub{Hub: magicevent.NewHub(1024)}
	runtime := testkit.NewRuntime("file", root, hub)
	defer runtime.Shutdown(ctx)
	repositories := testkit.RuntimeExports(runtime).Repositories
	templateID := "software-dev"
	if updateMethods {
		// A test-owned catalog copy lets the real Workspace owner observe two
		// deployments without mutating program-owned embedded defaults.
		template, err := workspaceports.ReadWorkspaceTemplateRecord(ctx, hub, templateID)
		if err != nil {
			t.Fatal(err)
		}
		templateID = "software-dev-current-method-fixture"
		template.ID = templateID
		template.EffectiveSources = nil
		if err := repositories.WorkspaceTemplates.Create(ctx, template); err != nil {
			t.Fatal(err)
		}
	}
	calls := 0
	hub.complete = func(command llmevents.CompleteProviderDocumentCommand) llmevents.CompleteProviderDocumentResult {
		all, err := repositories.Workspaces.List(ctx)
		if err != nil || len(all) != 1 || all[0].DefinitionAuthoring == nil {
			t.Fatalf("provider 未绑定持久草稿: %v", err)
		}
		record := all[0].DefinitionAuthoring
		var payload any
		switch command.Request.Kind {
		case "workspace/specification/derive":
			payload = workspace.DefinitionDerivedAcceptance{AuthoringInputHash: record.InputHash, TemplateSnapshotHash: record.TemplateSnapshotHash, AdditionalItems: []string{}}
		case "workspace/specification/proposal":
			items, err := record.DerivationRequests[0].Proposal.CandidateItems(record.Input, &record.TemplateSnapshot)
			if err != nil {
				t.Fatal(err)
			}
			if len(items) != 37 {
				t.Fatalf("完整候选数量=%d，want 37", len(items))
			}
			bindings, err := definitionconfiguration.Compile(all[0], &record.TemplateSnapshot)
			if err != nil {
				t.Fatal(err)
			}
			profileID, evidenceID := "", ""
			for _, profile := range bindings.ProfileContracts {
				for _, requirement := range profile.EvidenceRequirements {
					if requirement.Scope == "dodItem" && requirement.ID == "*" {
						profileID, evidenceID = profile.ID, requirement.ID
					}
				}
			}
			if profileID == "" || evidenceID == "" {
				t.Fatal("模板缺少 dodItem proof 合同")
			}
			mapping, _, _, err := workspacetestkit.Proposal(record.DerivationRequests[0], workspace.DefinitionAuthoringVerificationMapping{Declaration: "按已封存模板验证", Status: workspace.GoalVerificationDeclared, ProfileID: profileID, EvidenceRequirementID: evidenceID, Scope: "dodItem"}, "derived-dod:template:000001")
			if err != nil {
				t.Fatal(err)
			}
			payload = struct {
				Mapping workspace.DefinitionAuthoringMapping `json:"mapping"`
			}{mapping}
		default:
			kind := strings.TrimPrefix(command.Request.Kind, "workspace/specification/review/")
			proposal := record.SpecificationRequests[0].Proposal
			if proposal == nil || len(record.SpecificationRequests) != calls {
				t.Fatal("critic permit 未先持久化")
			}
			requirementIDs, requirementsErr := proposal.RequiredReviewRequirementIDs(kind)
			if requirementsErr != nil {
				t.Fatal(requirementsErr)
			}
			payload = struct {
				Review workspace.GoalSpecificationCompletenessReview `json:"review"`
			}{workspace.GoalSpecificationCompletenessReview{Kind: kind, Status: workspace.GoalReviewPass, SpecificationHash: proposal.ContentHash(), Reason: "独立审查", EvidenceRefs: []string{workspace.DefinitionAuthoringGoalItemRef}, RequirementIDs: requirementIDs}}
		}
		encoded, err := json.Marshal(payload)
		if err != nil {
			t.Fatal(err)
		}
		calls++
		return authoringTestDocumentResult(t, command, encoded)
	}
	component, err := newRuntimeComponentFromCommandHub(testkit.RuntimeExports(runtime).Infrastructure.CommandHub, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer component.close(ctx)
	component.session.SetRepositoryConfig("file", root)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := listener.Addr().String()
	if err := listener.Close(); err != nil {
		t.Fatal(err)
	}
	transport := server.NewHTTPServerWithApplicationPorts(server.Config{Addr: address, Backend: "file", DataRoot: root}, component.applicationPorts(), nil)
	finished := make(chan error, 1)
	go func() { finished <- transport.Start() }()
	defer func() {
		if err := transport.Shutdown(ctx); err != nil {
			t.Error(err)
		}
		if err := <-finished; err != nil {
			t.Error(err)
		}
	}()
	baseURL := "http://" + address
	client := &http.Client{Timeout: time.Second}
	deadline := time.Now().Add(5 * time.Second)
	for {
		response, err := client.Get(baseURL + "/healthz")
		if err == nil {
			response.Body.Close()
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("HTTP listener 未启动")
		}
		time.Sleep(10 * time.Millisecond)
	}
	goal := "Develop the requested multilingual bridge in Go and expose its delivered behavior through MCP."
	var criteria []string
	for i := range 24 {
		criteria = append(criteria, fmt.Sprintf("Required delivered behavior %02d is demonstrated by direct executable evidence.", i+1))
	}
	created := authoringHTTPRequest(t, baseURL, http.MethodPost, "/api/v1/workorch/workspace-authoring", workorchdefinitioncontract.DefinitionAuthoringCreate{RequestID: "full-size-authoring", Title: "完整规格创作", TemplateID: templateID, DeliverableDirectory: filepath.Join(t.TempDir(), "project"), Input: workorchdefinitioncontract.DefinitionAuthoringInput{GoalText: goal, AcceptanceRequirements: criteria}}, http.StatusCreated)
	path := "/api/v1/workorch/workspaces/" + created.WorkspaceID + "/authoring"
	ready := authoringHTTPRequest(t, baseURL, http.MethodPost, path+"/compile", workorchdefinitioncontract.DefinitionAuthoringCompile{ExpectedInputHash: created.InputHash, ExpectedTemplateSnapshotHash: created.TemplateSnapshotHash}, http.StatusOK)
	if ready.State != "ready_to_confirm" || ready.Proposal == nil || len(ready.Proposal.Reviews) != 6 || calls != 8 {
		t.Fatalf("完整规格未审查: %+v calls=%d", ready, calls)
	}
	application := &Biz{Base: basebiz.New(ModuleID, hub, nil), workspaceGate: &workspaceCommandGateway{hub: hub, runtime: component}}
	if _, err := application.SubmitWorkspaceRun(ctx, workorchdevents.WorkspaceRunRequestedCommand{WorkspaceID: common.WorkspaceID(created.WorkspaceID), Intent: "restart", RequestID: "unconfirmed-full-size-activation"}); err == nil {
		t.Fatal("未确认规格启动了 Run")
	}
	if runs, err := repositories.Runs.List(ctx); err != nil || len(runs) != 0 {
		t.Fatalf("确认前自动创建 Run: %v %v", runs, err)
	}
	confirmation := workorchdefinitioncontract.DefinitionAuthoringConfirm{InputHash: ready.InputHash, DerivationPermitID: ready.DerivationPermitID, ProposalHash: ready.Proposal.ProposalHash, SpecificationHash: ready.Proposal.SpecificationHash, ExpectedWorkspaceRevision: ready.WorkspaceRevision}
	admitted := authoringHTTPRequest(t, baseURL, http.MethodPost, path+"/confirm", confirmation, http.StatusOK)
	if admitted.State != "admitted" || admitted.ActivationState != "eligible" || admitted.StartupInputHash == "" {
		t.Fatalf("完整规格未准入: %+v", admitted)
	}
	if _, err := application.ReadDefinitionAuthoringView(ctx, common.WorkspaceID(created.WorkspaceID)); err != nil {
		t.Fatal(err)
	}
	activation := activationports.ActivateWorkspaceExecutionViewRequest{Hub: hub, WorkspaceID: created.WorkspaceID, DefaultDialogLanguage: "en"}
	first, err := activationports.CompileWorkspaceExecutionRestartBootstrap(ctx, activation)
	if err != nil {
		t.Fatal(err)
	}
	second, err := activationports.CompileWorkspaceExecutionRestartBootstrap(ctx, activation)
	if err != nil {
		t.Fatal(err)
	}
	if first.Validate() != nil || first.Definition.StartupInputHash != admitted.StartupInputHash || first.Definition.StartupInputHash != second.Definition.StartupInputHash || first.Definition.GoalDefinition != goal {
		t.Fatalf("Restart compiler 丢失封存身份或幂等性: validation=%v admitted=%s first=%s second=%s goal=%q", first.Validate(), admitted.StartupInputHash, first.Definition.StartupInputHash, second.Definition.StartupInputHash, first.Definition.GoalDefinition)
	}
	for _, criterion := range criteria {
		if !strings.Contains(first.Definition.DoDDefinition, criterion) {
			t.Fatal("创作改变用户验收要求")
		}
	}
	foundDefault, foundArtifact := false, false
	for _, recipe := range runtimecontract.RuntimeValidationRecipeDeclarationsFromEvidencePolicies(first.Activation.EvidencePolicies) {
		switch recipe.ID {
		case "software-dev-validation-evidence":
			if recipe.AdapterRef != shellcommon.ValidationRecipeAdapterProjectMultiFailureDiagnostic || recipe.InputReviewProtocolRef != runtimecontract.RuntimeValidationInputReviewProtocol {
				t.Fatalf("未使用已审查 adapter/protocol: %+v", recipe)
			}
			foundDefault = true
		case "software-dev-artifact-validation-evidence":
			if recipe.AdapterRef != shellcommon.ValidationRecipeAdapterProjectMultiFailureArtifact || recipe.InputReviewProtocolRef != runtimecontract.RuntimeValidationInputReviewProtocol {
				t.Fatalf("未使用已审查 artifact adapter/protocol: %+v", recipe)
			}
			foundArtifact = true
		default:
			t.Fatalf("未知已审查 recipe: %+v", recipe)
		}
	}
	if !foundDefault || !foundArtifact {
		t.Fatalf("缺少已审查 adapter: default=%v artifact=%v", foundDefault, foundArtifact)
	}
	requirements, err := runtimecontract.CompileRuntimeValidationProofRequirements(first.Definition.Revision, first.CoverageItems, first.DefinitionFocuses)
	if err != nil || len(requirements) != 38 || len(first.CoverageItems) != 40 {
		t.Fatalf("完整规格覆盖不完整: proof=%d CWI=%d err=%v", len(requirements), len(first.CoverageItems), err)
	}
	var exactDoD []string
	for _, item := range first.CoverageItems {
		if item.SourceScope == "dodItem" {
			exactDoD = append(exactDoD, item.TargetText)
		}
	}
	if first.DefinitionSeed.SourceObligations == nil || !reflect.DeepEqual(first.DefinitionSeed.SourceObligations, second.DefinitionSeed.SourceObligations) {
		t.Fatal("公开创作未保全完整封存来源清单")
	}
	expected := make(map[string]bool)
	for _, verification := range first.DefinitionSeed.SourceObligations.Verifications {
		expected[verification.ID] = true
	}
	for _, mapping := range first.DefinitionSeed.SourceObligations.EvidencePurposeMappings {
		if mapping.ContractRef == runtimecontract.RuntimeProfileDeliverableEvidencePurpose {
			digest := sha256.Sum256([]byte(mapping.HistoricalItemRef))
			expected["profile-verification-"+hex.EncodeToString(digest[:])] = true
		}
	}
	observed := make(map[string]bool)
	for _, requirement := range requirements {
		for _, check := range requirement.SourceObligationChecks {
			if !expected[check.VerificationID] {
				t.Fatal("runtime proof 引入未准入来源")
			}
			found := false
			for _, ref := range requirement.RequiredCheckRefs {
				found = found || ref == check.CheckRef
			}
			if !found {
				t.Fatal("来源 verification 未进入完整 proof")
			}
			observed[check.VerificationID] = true
		}
	}
	if len(expected) == 0 || !reflect.DeepEqual(expected, observed) {
		t.Fatal("公开创作到 Runtime proof 遗漏源 verification")
	}
	stored, err := repositories.Workspaces.Get(ctx, common.WorkspaceID(created.WorkspaceID))
	if err != nil || stored.TemplateBindingHash != stored.DefinitionAuthoring.TemplateSnapshotHash || len(stored.DefinitionAuthoring.TemplateSnapshot.DoDItems) != 13 || len(ready.Proposal.Items) != 37 {
		t.Fatalf("模板必需项或物化身份丢失: %+v %v", stored, err)
	}
	gotDoD := slices.Clone(exactDoD)
	wantDoD := slices.Clone(stored.DefinitionAuthoringConfirmation.DoD.Items)
	slices.Sort(gotDoD)
	slices.Sort(wantDoD)
	if !reflect.DeepEqual(gotDoD, wantDoD) {
		t.Fatal("sealed DoD 原文被 effective compiler 拆分、去重或改写")
	}
	beforeRevision := stored.Revision
	for _, mutation := range []string{"goal", "dod", "template", "directory", "policy", "profile"} {
		t.Run("reject_"+mutation, func(t *testing.T) {
			goal := stored.DefinitionAuthoringConfirmation.Goal
			dod := stored.DefinitionAuthoringConfirmation.DoD
			dod.Items = append([]string(nil), dod.Items...)
			template := stored.DefinitionAuthoring.TemplateSnapshot.Clone()
			current := *stored
			switch mutation {
			case "goal":
				goal.Text += " changed"
			case "dod":
				dod.Items[0] += " changed"
			case "template":
				template.Description += " changed"
			case "directory":
				current.DeliverableDirectory += "-changed"
			case "policy":
				current.EvidencePolicies = nil
			case "profile":
				current.ContextHints = current.ContextHints.Clone()
				changed := false
				for index := range current.ContextHints.Fields {
					field := &current.ContextHints.Fields[index]
					if field.Name != "profileContracts" {
						continue
					}
					for profileIndex := range field.Value.Object {
						profile := &field.Value.Object[profileIndex]
						for requirementIndex := range profile.Value.Object {
							requirements := &profile.Value.Object[requirementIndex]
							if requirements.Name != "evidenceRequirements" || len(requirements.Value.Array) == 0 {
								continue
							}
							for proofIndex := range requirements.Value.Array[0].Object {
								proof := &requirements.Value.Array[0].Object[proofIndex]
								if proof.Name == "acceptedStepKinds" {
									proof.Value.Array = append(proof.Value.Array, workorcheventpayload.Value{Kind: workorcheventpayload.ValueString, String: runtimecontract.StepKindFileRead})
									changed = true
								}
							}
						}
					}
				}
				if !changed {
					t.Fatal("Profile 漂移 fixture 未修改声明")
				}
			}
			if mutation == "policy" || mutation == "profile" {
				compiled, err := definitionconfiguration.Compile(&current, &template)
				if err != nil {
					t.Fatalf("漂移 fixture 必须结构合法: %v", err)
				}
				// Current-policy authentication belongs to the execution owner
				// gate, not equality with the old confirmation configuration.
				injected := first.Clone().Activation
				injected.ExecutionContract.ProfileContracts = compiled.ProfileContracts
				injected.EvidencePolicies, err = runtimeprojection.CompileRuntimeEvidencePolicies("Workspace", current.EvidencePolicies)
				if err != nil {
					t.Fatal(err)
				}
				if definitionconfiguration.ValidateExecutionActivation(stored, &template, injected) == nil {
					t.Fatal("执行门禁接受了非 owner 当前声明")
				}
				return
			}
			// A detached Workspace cannot substitute another template binding for the owner current template.
			if mutation == "template" {
				current.TemplateID = "unknown-template"
			}

			if _, err := activationports.EnsureWorkspaceDefinitionAdmission(ctx, hub, &current, &goal, &dod); err == nil {
				t.Fatal("变更输入复用了原确认准入")
			}
		})
	}
	for name, mutate := range map[string]func(workspaceevents.QueryDefinitionAuthoringResult) workspaceevents.QueryDefinitionAuthoringResult{
		"wrong_scope": func(view workspaceevents.QueryDefinitionAuthoringResult) workspaceevents.QueryDefinitionAuthoringResult {
			view.WorkspaceID = "other"
			return view
		},
		"stale_revision": func(view workspaceevents.QueryDefinitionAuthoringResult) workspaceevents.QueryDefinitionAuthoringResult {
			view.WorkspaceRevision--
			return view
		},
		"missing_record": func(view workspaceevents.QueryDefinitionAuthoringResult) workspaceevents.QueryDefinitionAuthoringResult {
			view.Record = nil
			return view
		},
		"duplicate_binding": func(view workspaceevents.QueryDefinitionAuthoringResult) workspaceevents.QueryDefinitionAuthoringResult {
			record := view.Record.Clone()
			if len(record.TemplateSnapshot.SoulBindings) == 0 {
				t.Fatal("完整模板 fixture 缺少 Soul binding")
			}
			record.TemplateSnapshot.SoulBindings = append(record.TemplateSnapshot.SoulBindings, record.TemplateSnapshot.SoulBindings[0])
			view.Record = &record
			return view
		},
		"missing_confirmation": func(view workspaceevents.QueryDefinitionAuthoringResult) workspaceevents.QueryDefinitionAuthoringResult {
			view.Confirmation = nil
			return view
		},
	} {
		t.Run("reject_query_"+name, func(t *testing.T) {
			observed := authoringActivationObservationHub{Hub: hub, query: mutate}
			goal := stored.DefinitionAuthoringConfirmation.Goal
			dod := stored.DefinitionAuthoringConfirmation.DoD
			if _, err := activationports.EnsureWorkspaceDefinitionAdmission(ctx, observed, stored, &goal, &dod); !errors.Is(err, common.ErrConflict) {
				t.Fatalf("无效 typed 查询复用了准入: %v", err)
			}
		})
	}
	current, err := repositories.Workspaces.Get(ctx, stored.ID)
	if err != nil || current.Revision != beforeRevision || current.StartupInput.StartupInputHash != admitted.StartupInputHash {
		t.Fatalf("重复编译或漂移拒绝写入 owner: %+v %v", current, err)
	}
	runs, err := repositories.Runs.List(ctx)
	if err != nil || len(runs) != 0 || calls != 8 {
		t.Fatalf("创作或只读编译产生 Run/provider 重发: runs=%v calls=%d err=%v", runs, calls, err)
	}
	application.workspaceGate = &workspaceCommandGateway{hub: hub, runtime: component}
	command := workorchdevents.WorkspaceRunRequestedCommand{WorkspaceID: common.WorkspaceID(created.WorkspaceID), Intent: "restart", RequestID: "explicit-full-size-activation"}
	// This fixture has confirmed input and full bootstrap compilation, but no
	// preparation checks/completion. Neither may bypass the first-execution
	// consumer added with the readiness contract. The process verifier covers
	// successful consumption plus exact replay after real preparation.
	for i := 0; i < 2; i++ {
		if _, err := application.SubmitWorkspaceRun(ctx, command); !errors.Is(err, common.ErrConflict) {
			t.Fatalf("未检查准备却允许完整规格启动: %v", err)
		}
	}
	current, err = repositories.Workspaces.Get(ctx, stored.ID)
	if err != nil || current.Revision != beforeRevision || current.PreparationFence.Pending != nil || current.DefaultLLMSelection != nil || calls != 8 {
		t.Fatalf("准备拒绝留下部分写入或重发 provider: calls=%d err=%v", calls, err)
	}
	runs, err = repositories.Runs.List(ctx)
	if err != nil || len(runs) != 0 {
		t.Fatalf("未消费准备就创建了 Run: %v %v", runs, err)
	}
	// Fixture for the metadata produced by the private first-activation event
	// (covered by Workspace owner tests). Recompile the complete production
	// bootstrap from owner reads, including separately stored Soul bindings.
	selection := runtimecontract.ProviderInferenceSelection{Target: first.Activation.ProviderSelection.Target}
	current.DefaultLLMSelection = &selection
	if err := repositories.Workspaces.CompareAndSwap(ctx, current, current.Revision); err != nil {
		t.Fatal(err)
	}
	changed, err := repositories.Workspaces.Get(ctx, stored.ID)
	if err != nil || workspace.WorkspaceConfigurationHash(changed) == changed.DefinitionAuthoringConfirmation.ConfigurationHash {
		t.Fatal("模型默认值未形成独立于确认的配置", err)
	}
	if updateMethods {
		current, err := repositories.WorkspaceTemplates.Get(ctx, templateID)
		if err != nil {
			t.Fatal(err)
		}
		hints := current.ContextHints.Map()
		profile := hints["profileContracts"].(map[string]any)["software-dev"].(map[string]any)
		for _, value := range profile["deliverableExpectations"].([]any) {
			declaration := value.(map[string]any)
			declaration["description"] = declaration["description"].(string) + " Current descriptive guidance."
		}
		profile["evidenceRequirements"] = append(profile["evidenceRequirements"].([]any), map[string]any{
			"id": "dod-002", "scope": "dodItem", "description": "Current additional proof contribution.",
			"requiredEvidenceKinds": []string{runtimecontract.EvidenceKindValidation},
			"acceptedStepKinds":     []string{runtimecontract.RuntimeBlockKindManagedValidationSession}, "requiredCheckRefs": []string{"current-method-check"},
		})
		current.ContextHints, err = workorcheventpayload.FromMap(hints)
		if err != nil {
			t.Fatal(err)
		}
		if err := repositories.WorkspaceTemplates.Update(ctx, current); err != nil {
			t.Fatal(err)
		}
	}
	for range 2 {
		recompiled, err := activationports.CompileWorkspaceExecutionRestartBootstrap(ctx, activation)
		if err != nil || recompiled.Definition.StartupInputHash != first.Definition.StartupInputHash || !reflect.DeepEqual(recompiled.DefinitionSeed.SourceObligations, first.DefinitionSeed.SourceObligations) {
			t.Fatalf("正常默认值更新阻塞后续编译或改写原规格: %v", err)
		}
		if updateMethods {
			current, err := workspaceports.ReadWorkspaceTemplateRecord(ctx, hub, templateID)
			if err != nil {
				t.Fatal(err)
			}
			if err := definitionconfiguration.ValidateExecutionBootstrap(changed, current, *recompiled); err != nil {
				t.Fatalf("owner rejected original source with current proof: %v", err)
			}
			if runtimecontract.StableRuntimeProfileContractsHash(first.Activation.ExecutionContract.ProfileContracts) == runtimecontract.StableRuntimeProfileContractsHash(recompiled.Activation.ExecutionContract.ProfileContracts) {
				t.Fatal("compiler retained obsolete execution method")
			}
			foundCurrentCheck := false
			for _, focus := range recompiled.DefinitionFocuses {
				for _, ref := range focus.RequiredCheckRefs {
					foundCurrentCheck = foundCurrentCheck || ref == "current-method-check"
				}
			}
			if !foundCurrentCheck {
				t.Fatal("current exact proof contribution was omitted")
			}
			for _, item := range recompiled.CoverageItems {
				if item.HistoricalAcceptance != nil {
					if _, err := runtimecontract.ResolveRuntimeEvidencePurposeEndpoints(recompiled.Definition, recompiled.Activation.ExecutionContract, recompiled.DefinitionSeed, item.ID); err != nil {
						t.Fatal(err)
					}
				}
			}
			raw, err := json.Marshal(recompiled)
			if err != nil {
				t.Fatal(err)
			}
			var reopened runtimecontract.RuntimeBootstrap
			if err := json.Unmarshal(raw, &reopened); err != nil {
				t.Fatal(err)
			}
			if err := reopened.Validate(); err != nil {
				t.Fatal(err)
			}
			facts, err := reopened.InitialFacts(changed.ID, "test-not-started")
			if err != nil {
				t.Fatal(err)
			}
			if err := facts.Validate(); err != nil {
				t.Fatal(err)
			}
		}
	}
	if calls != 8 {
		t.Fatal("配置重编发起额外模型调用")
	}
	currentOwner, err := repositories.Workspaces.Get(ctx, changed.ID)
	if err != nil || !reflect.DeepEqual(changed, currentOwner) {
		t.Fatal("current method compilation rewrote confirmed Workspace", err)
	}
}
