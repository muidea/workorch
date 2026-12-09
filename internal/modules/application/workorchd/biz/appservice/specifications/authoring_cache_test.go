package specifications

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	llmmodels "github.com/muidea/workorch/internal/modules/blocks/llm/pkg/models"
	workspace "github.com/muidea/workorch/internal/modules/kernel/workspace/pkg/models"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

func TestAuthoringReviewsShareFullSnapshotWithIndependentTail(t *testing.T) {
	for _, wireRef := range []string{workspace.DefinitionAuthoringOwnerBound} {
		t.Run(wireRef, func(t *testing.T) {
			input := workspace.DefinitionAuthoringInput{Version: 1, WorkspaceID: "ws-cache", Revision: 1, GoalText: "完整目标\n不能省略条件", TemplateID: "t", AcceptanceRequirements: []string{"用户验收"}}
			template := workspace.WorkspaceTemplate{ID: "t", DoDItems: []string{"模板验收"}}
			record := workspace.DefinitionAuthoringRecord{Input: input, InputHash: input.InputHash(), TemplateSnapshot: template, TemplateSnapshotHash: workspace.WorkspaceTemplateSnapshotHash(&template)}
			record, d, _, err := record.ReserveDerivation("derive", "provider", nil)
			if err != nil {
				t.Fatal(err)
			}
			derived := workspace.DefinitionDerivedAcceptance{AuthoringInputHash: input.InputHash(), TemplateSnapshotHash: record.TemplateSnapshotHash, AdditionalItems: []string{"派生验收"}}
			if wireRef == "" {
				record, err = completeTestDerivation(record, d.PermitID, &derived, "")
			} else {
				raw := []byte(`{"AdditionalItems":["派生验收"]}`)
				derived, err = workspace.DecodeOwnerBoundDerivation(d, raw)
				if err != nil {
					t.Fatal(err)
				}
				hash := sha256.Sum256(raw)
				observation := workspace.DefinitionProviderObservation{Observed: true, Complete: true, Saved: true, ObservedBytes: uint64(len(raw)), SHA256: hex.EncodeToString(hash[:]), Content: raw}
				audit := workspace.DefinitionAuthoringSuccessByteAudit{Document: observation, Wire: observation.Clone()}
				record, err = record.CompleteDerivationDocument(d.PermitID, &derived, "", &audit, nil)
			}
			if err != nil {
				t.Fatal(err)
			}
			d = record.DerivationRequests[0]

			spec := authoringCommandFixture(t, input, template, derived)
			target := runtimecontract.ProviderModelTarget{ProviderID: "ai-proxy", ModelID: "model"}
			var prefix []llmmodels.PromptSection
			tails := map[string]bool{}
			for _, kind := range ReviewKinds() {
				command, err := AuthoringReviewCommand(d, spec, kind, target)
				if err != nil {
					t.Fatal(err)
				}
				ctx := command.Request.PromptContext
				if ctx.MessageLayout != llmmodels.PromptMessageLayoutSectionsV1 || len(ctx.Sections) != 4 {
					t.Fatal("missing explicit partitions")
				}
				if prefix == nil {
					prefix = ctx.Sections[:3]
				} else if !reflect.DeepEqual(prefix, ctx.Sections[:3]) {
					t.Fatal("kind changed shared snapshot or contract")
				}
				if ctx.Sections[1].Role != "user" || ctx.Sections[2].Role != "user" || !ctx.Sections[1].Protected || !ctx.Sections[2].Protected {
					t.Fatal("review data promoted or unprotected")
				}
				var joined authoringReviewInput
				if err := json.Unmarshal(authoringTestPayload(t, command), &joined); err != nil {
					t.Fatal(err)
				}
				expectedIDs, _ := spec.RequiredReviewRequirementIDs(kind)
				if joined.Goal.Text != input.GoalText || !reflect.DeepEqual(joined.Specification, spec) || !reflect.DeepEqual(joined.RequiredRequirementIDs, expectedIDs) || joined.Kind != kind || joined.ProposalHash != spec.ContentHash() {
					t.Fatal("partition changed complete input")
				}
				if !strings.Contains(ctx.Sections[3].Content, `"kind":"`+kind+`"`) || strings.Contains(ctx.Sections[1].Content, `"kind":`) {
					t.Fatal("review kind leaked into snapshot")
				}
				tails[ctx.Sections[3].Content] = true
			}
			if len(tails) != 6 {
				t.Fatal("independent reviewers collapsed")
			}
		})
	}
}

func TestAuthoringCapabilityEnvironmentsPartitionInC2AndSharedAcrossCritics(t *testing.T) {
	input := workspace.DefinitionAuthoringInput{Version: 1, WorkspaceID: "ws-cap", Revision: 1, GoalText: "完整目标", TemplateID: "t", AcceptanceRequirements: []string{"用户验收"}}
	template := workspace.WorkspaceTemplate{ID: "t", DoDItems: []string{"模板验收"}}
	record := workspace.DefinitionAuthoringRecord{Input: input, InputHash: input.InputHash(), TemplateSnapshot: template, TemplateSnapshotHash: workspace.WorkspaceTemplateSnapshotHash(&template)}
	record, d, _, err := record.ReserveDerivation("derive", "provider", nil)
	if err != nil {
		t.Fatal(err)
	}
	derived := workspace.DefinitionDerivedAcceptance{AuthoringInputHash: input.InputHash(), TemplateSnapshotHash: record.TemplateSnapshotHash, AdditionalItems: []string{"派生验收"}}
	raw := []byte(`{"AdditionalItems":["派生验收"]}`)
	derived, err = workspace.DecodeOwnerBoundDerivation(d, raw)
	if err != nil {
		t.Fatal(err)
	}
	hash := sha256.Sum256(raw)
	observation := workspace.DefinitionProviderObservation{Observed: true, Complete: true, Saved: true, ObservedBytes: uint64(len(raw)), SHA256: hex.EncodeToString(hash[:]), Content: raw}
	audit := workspace.DefinitionAuthoringSuccessByteAudit{Document: observation, Wire: observation.Clone()}
	record, err = record.CompleteDerivationDocument(d.PermitID, &derived, "", &audit, nil)
	if err != nil {
		t.Fatal(err)
	}
	d = record.DerivationRequests[0]
	spec := authoringCommandFixture(t, input, template, derived)
	target := runtimecontract.ProviderModelTarget{ProviderID: "ai-proxy", ModelID: "model"}

	env := runtimecontract.RuntimeValidationExecutionEnvironment{
		ProcessPrivilege:            runtimecontract.RuntimeValidationProcessPrivilegeUnprivilegedHost,
		WorkspaceIsolation:          runtimecontract.RuntimeValidationWorkspaceIsolationEphemeralCopy,
		UnprivilegedUserNamespace:   runtimecontract.RuntimeValidationUserNamespaceRestricted,
		NetworkScope:                runtimecontract.RuntimeValidationNetworkScopeHostLoopback,
		VCSMetadata:                 runtimecontract.RuntimeValidationVCSMetadataExcluded,
		NestedCommandScope:          runtimecontract.RuntimeValidationNestedCommandScopeExcludedHarness,
		BehaviorCoverageObservation: runtimecontract.RuntimeValidationCoverageObservationInProcessOrBuiltChild,
		ProcessEnvironment:          runtimecontract.RuntimeValidationProcessEnvironmentSanitizedEphemeralHome,
		ExternalExecutionScope:      runtimecontract.RuntimeValidationExternalExecutionLocalWorkspaceOnly,
		WorkspaceMutation:           runtimecontract.RuntimeValidationWorkspaceMutationReadOnlyEphemeralCopy,
	}
	capEnv := AuthoringCapabilityEnvironment{
		OwnerModuleID:      runtimecontract.RuntimeModuleShell,
		DefaultEnvironment: env.Clone(),
		AdapterBoundaries: []AuthoringValidationAdapterBoundary{{
			AdapterRef:               "shell/project-multi-failure-validation",
			ExecutionEnvironment:     env.Clone(),
			StageIDs:                 []string{"project-build", "project-test", "project-race", "reviewed-cwi-behavior"},
			RequiresBehaviorCoverage: true,
			DefaultTimeoutMillis:     60000,
			MaxTimeoutMillis:         600000,
		}},
	}

	// Empty omits capabilityEnvironments cleanly.
	emptyProp, err := AuthoringProposalCommand(d, target)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(emptyProp.Request.PromptContext.Sections[2].Content, "capabilityEnvironments") {
		t.Fatal("empty capabilityEnvironments should be omitted from C2")
	}

	// Proposal places capabilityEnvironments in C2.specification-profiles, not C0/C1/C3.
	propCmd, err := AuthoringProposalCommand(d, target, capEnv)
	if err != nil {
		t.Fatal(err)
	}
	if propCmd.Request.PromptContext.Sections[2].ID != "C2.specification-profiles" ||
		!strings.Contains(propCmd.Request.PromptContext.Sections[2].Content, `"capabilityEnvironments"`) ||
		strings.Contains(propCmd.Request.PromptContext.Sections[1].Content, `"capabilityEnvironments"`) ||
		strings.Contains(propCmd.Request.PromptContext.Sections[3].Content, `"capabilityEnvironments"`) {
		t.Fatal("proposal did not isolate capabilityEnvironments inside C2.specification-profiles")
	}
	if !strings.Contains(propCmd.Request.PromptContext.Sections[0].Content, "capabilityEnvironments") ||
		!strings.Contains(propCmd.Request.PromptContext.Sections[0].Content, "processEnvironment=sanitized_allowlist_ephemeral_home") ||
		!strings.Contains(propCmd.Request.PromptContext.Sections[0].Content, "externalExecutionScope=local_workspace_only") ||
		!strings.Contains(propCmd.Request.PromptContext.Sections[0].Content, "模板声明的聚合交付入口核验") {
		t.Fatal("proposal C0 omitted capabilityEnvironments/processEnvironment/externalExecutionScope or aggregate-vs-derived guidance")
	}

	// Revision preserves C2 identically and puts feedback in C4.
	feedback := workspace.DefinitionAuthoringFeedback{
		PreviousProposalHash: spec.ContentHash(),
		Reviews: []workspace.GoalSpecificationCompletenessReview{
			{Kind: workspace.GoalReviewDimensionCoverage, Status: workspace.GoalReviewFail, SpecificationHash: spec.ContentHash(), Reason: "gap", Issues: []workspace.GoalSpecificationReviewIssue{{Class: workspace.AuthoringIssueClarification, Detail: "detail", RequirementIDs: []string{"requirement-a"}, EvidenceRefs: []string{workspace.DefinitionAuthoringGoalItemRef}}}},
			{Kind: workspace.GoalReviewVerifierFeasibility, Status: workspace.GoalReviewPass, SpecificationHash: spec.ContentHash(), Reason: "ok", EvidenceRefs: []string{workspace.DefinitionAuthoringGoalItemRef}},
			{Kind: workspace.GoalReviewTraceability, Status: workspace.GoalReviewPass, SpecificationHash: spec.ContentHash(), Reason: "ok", EvidenceRefs: []string{workspace.DefinitionAuthoringGoalItemRef}},
			{Kind: workspace.GoalReviewRegression, Status: workspace.GoalReviewPass, SpecificationHash: spec.ContentHash(), Reason: "ok", EvidenceRefs: []string{workspace.DefinitionAuthoringGoalItemRef}},
			{Kind: workspace.GoalReviewResourceEnvironment, Status: workspace.GoalReviewPass, SpecificationHash: spec.ContentHash(), Reason: "ok", EvidenceRefs: []string{workspace.DefinitionAuthoringGoalItemRef}},
			{Kind: workspace.GoalReviewNegativePath, Status: workspace.GoalReviewPass, SpecificationHash: spec.ContentHash(), Reason: "ok", EvidenceRefs: []string{workspace.DefinitionAuthoringGoalItemRef}},
		},
	}
	revCmd, err := AuthoringRevisionCommand(d, spec, feedback, target, capEnv)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(revCmd.Request.PromptContext.Sections[:3], propCmd.Request.PromptContext.Sections[:3]) {
		t.Fatal("revision did not preserve C0..C2 with capabilityEnvironments")
	}

	// All 6 Review critics share identical C0..C2 with capabilityEnvironments in C2.
	var prefix []llmmodels.PromptSection
	for _, kind := range ReviewKinds() {
		revReview, err := AuthoringReviewCommand(d, spec, kind, target, capEnv)
		if err != nil {
			t.Fatal(err)
		}
		ctx := revReview.Request.PromptContext
		if prefix == nil {
			prefix = ctx.Sections[:3]
		} else if !reflect.DeepEqual(prefix, ctx.Sections[:3]) {
			t.Fatal("critics did not share identical C0..C2 prefix with capabilityEnvironments")
		}
		if ctx.Sections[2].ID != "C2.specification-profiles" ||
			!strings.Contains(ctx.Sections[2].Content, `"capabilityEnvironments"`) ||
			strings.Contains(ctx.Sections[1].Content, `"capabilityEnvironments"`) ||
			strings.Contains(ctx.Sections[3].Content, `"capabilityEnvironments"`) {
			t.Fatalf("review %s placed capabilityEnvironments outside C2", kind)
		}
		if !strings.Contains(ctx.Sections[0].Content, "processEnvironment=sanitized_allowlist_ephemeral_home") ||
			!strings.Contains(ctx.Sections[0].Content, "externalExecutionScope=local_workspace_only") ||
			!strings.Contains(ctx.Sections[0].Content, "模板声明的聚合交付入口核验") {
			t.Fatalf("review %s C0 omitted processEnvironment/externalExecutionScope or aggregate-vs-derived guidance", kind)
		}
	}

	// Invalid and duplicate rejections.
	badEnum := capEnv.Clone()
	badEnum.DefaultEnvironment.VCSMetadata = "invalid"
	if _, err := AuthoringProposalCommand(d, target, badEnum); err == nil {
		t.Fatal("invalid ExecutionEnvironment accepted")
	}
	badProcessEnv := capEnv.Clone()
	badProcessEnv.DefaultEnvironment.ProcessEnvironment = "invalid"
	if _, err := AuthoringProposalCommand(d, target, badProcessEnv); err == nil {
		t.Fatal("invalid ProcessEnvironment accepted")
	}
	badExtScope := capEnv.Clone()
	badExtScope.DefaultEnvironment.ExternalExecutionScope = ""
	if _, err := AuthoringReviewCommand(d, spec, workspace.GoalReviewResourceEnvironment, target, badExtScope); err == nil {
		t.Fatal("empty ExternalExecutionScope accepted")
	}
	if _, err := AuthoringProposalCommand(d, target, capEnv, capEnv); err == nil {
		t.Fatal("duplicate ownerModuleId accepted")
	}
	dupAdapter := capEnv.Clone()
	dupAdapter.AdapterBoundaries = append(dupAdapter.AdapterBoundaries, dupAdapter.AdapterBoundaries[0].Clone())
	if _, err := AuthoringReviewCommand(d, spec, workspace.GoalReviewResourceEnvironment, target, dupAdapter); err == nil {
		t.Fatal("duplicate adapterRef accepted")
	}
}
