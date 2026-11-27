package recordpayload

import (
	"fmt"
	"strings"
	"testing"

	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/llmaudit"
	"github.com/muidea/workorch/internal/pkg/workorcheventpayload"
)

func TestTypedEventPayloadDecodersRoundTrip(t *testing.T) {
	workspace := WorkspacePayloadData{
		Title:                "typed workspace",
		Description:          "typed description",
		DeliverableDirectory: "/tmp/typed",
		InternalDirectory:    "/tmp/typed/.workorch",
		State:                common.WorkspaceStateActive,
		ActiveRunID:          "run-typed",
	}
	decodedWorkspace, ok := DecodeWorkspaceEventPayload(workspace.EventPayload())
	if !ok || decodedWorkspace != workspace {
		t.Fatalf("workspace round trip = %+v/%v, want %+v", decodedWorkspace, ok, workspace)
	}

	run := RunPayloadData{
		GoalID:               "goal-typed",
		DoDID:                "dod-typed",
		State:                common.RunStateBlockedOnDecision,
		BlockingTicketID:     "ticket-typed",
		BlockingApprovalID:   "approval-typed",
		FailureReason:        "waiting",
		RuntimeStateRevision: 7,
		RuntimeStateRef:      "runtime-state/ws-typed/run-typed/7",
	}
	decodedRun, ok := DecodeRunEventPayload(run.EventPayload())
	if !ok || decodedRun != run {
		t.Fatalf("run round trip = %+v/%v, want %+v", decodedRun, ok, run)
	}

	resolution := DecisionResolutionPayloadData{
		DecisionTicketPayloadData: DecisionTicketPayloadData{Reason: "choose", State: common.DecisionTicketStateResolved},
		ResolutionID:              "resolution-typed",
		Type:                      "resume",
		Payload:                   workorcheventpayload.New(workorcheventpayload.StringField("actor", "operator")),
		ContinuationAction:        "resume",
		ResumeRunID:               "run-typed",
		SuccessorRunID:            "run-successor",
	}
	decodedResolution, ok := DecodeDecisionResolutionEventPayload(resolution.EventPayload())
	resolutionPayload := resolution.EventPayload()
	resolutionHash, _ := resolutionPayload.String(PayloadKeyPayloadSHA256)
	if !ok || decodedResolution.ResolutionID != resolution.ResolutionID || decodedResolution.Type != resolution.Type || len(decodedResolution.Payload.Fields) != 0 || resolutionHash == "" {
		t.Fatalf("resolution round trip = %+v/%v, want %+v", decodedResolution, ok, resolution)
	}

	approval := ApprovalPayloadData{
		Reason: "approve", Action: "apply", Context: workorcheventpayload.New(workorcheventpayload.StringField("risk", "medium")),
		State: common.ApprovalStateApproved, ResolutionID: "resolution-approval-typed",
		ResolutionContext: workorcheventpayload.New(workorcheventpayload.StringField("note", "reviewed")),
		ResolvedByKind:    "human_operator", ResolvedBy: "application/workorchd/appservice",
	}
	decodedApproval, ok := DecodeApprovalEventPayload(approval.EventPayload())
	approvalPayload := approval.EventPayload()
	contextHash, _ := approvalPayload.String(PayloadKeyContextSHA256)
	resolutionContextHash, _ := approvalPayload.String(PayloadKeyResolutionContextSHA256)
	if !ok || decodedApproval.Reason != approval.Reason || decodedApproval.Action != approval.Action || decodedApproval.State != approval.State ||
		decodedApproval.ResolutionID != approval.ResolutionID || decodedApproval.ResolvedByKind != approval.ResolvedByKind || decodedApproval.ResolvedBy != approval.ResolvedBy ||
		len(decodedApproval.Context.Fields) != 0 || len(decodedApproval.ResolutionContext.Fields) != 0 || contextHash == "" || resolutionContextHash == "" {
		t.Fatalf("approval round trip = %+v/%v, want %+v", decodedApproval, ok, approval)
	}
}

func TestTypedPatchAndGovernancePayloadDecodersRoundTrip(t *testing.T) {
	patch := PatchPayloadData{
		PatchID:      "patch-1",
		StepID:       "run-1/step-1",
		ToolCallID:   "run-1/step-1/tool-call",
		PatchType:    "unified_diff",
		TargetRef:    "main.go",
		State:        common.PatchStateApplied,
		AddedLines:   2,
		DeletedLines: 1,
		DiffHash:     "diff-sha",
		ApprovalID:   "approval-1",
		Risk:         "sensitive",
	}
	decodedPatch, ok := decodePatchEventPayload(patch.EventPayload())
	if !ok || decodedPatch != patch {
		t.Fatalf("patch round trip = %+v/%v, want %+v", decodedPatch, ok, patch)
	}

	governance := AutoGovernancePayloadData{
		TraceID: "gov-trace-1", ItemType: "approval", ItemID: "approval-1", Action: "approve",
		RiskLevel: "L1", Confidence: 0.91, PolicyMatched: "read_only", BudgetBefore: 2, BudgetAfter: 1,
		LLMProviderID: "local", LLMModel: "qwen", LLMDecisionPreview: "allow read-only action",
		PromptFingerprint: "prompt-fingerprint", Status: "resolved", Reason: "policy accepted",
	}
	decodedGovernance, ok := decodeGovernanceEventPayload(governance.EventPayload())
	if !ok || decodedGovernance != governance {
		t.Fatalf("governance round trip = %+v/%v, want %+v", decodedGovernance, ok, governance)
	}
}

func TestLLMUsagePayloadUsesTypedAuditDTOs(t *testing.T) {
	payload := (LLMUsagePayloadData{
		RequestID: "physical-call-audit", LogicalRequestID: "logical-request-audit", PhysicalCallID: "physical-call-audit",
		WorkspaceID: "ws-audit", RunID: "run-audit", Status: "completed",
		PhysicalResponseMode: llmaudit.PhysicalResponseModeStreaming, ProviderSubmitted: true, RequestBytes: 128,
		ContextBudget: llmaudit.ContextBudget{
			ProviderID: "ai-proxy", ModelID: "chat-a", ActualTokens: 321,
			StablePrefixHash: "stable-audit", ProviderSubmitted: true,
		},
		CacheUsage: llmaudit.CacheUsage{CacheReadTokens: 120, Estimated: false, Source: "provider_native"},
	}).EventPayload()
	budget, ok := payload.Object(PayloadKeyContextBudget)
	if !ok {
		t.Fatal("context budget object is missing")
	}
	if providerID, _ := budget.String("providerId"); providerID != "ai-proxy" {
		t.Fatalf("providerId = %q", providerID)
	}
	if submitted, _ := budget.Bool("providerSubmitted"); !submitted {
		t.Fatal("providerSubmitted was not preserved")
	}
	cache, ok := payload.Object(PayloadKeyCacheUsage)
	if !ok {
		t.Fatal("cache usage object is missing")
	}
	if read, _ := cache.Int64("cacheReadTokens"); read != 120 {
		t.Fatalf("cacheReadTokens = %d", read)
	}
	if mode, _ := payload.String(PayloadKeyPhysicalResponseMode); mode != string(llmaudit.PhysicalResponseModeStreaming) {
		t.Fatalf("physicalResponseMode = %q", mode)
	}
	if submitted, ok := payload.Bool(PayloadKeyProviderSubmitted); !ok || !submitted {
		t.Fatalf("providerSubmitted fact = %v/%v", submitted, ok)
	}
	if logicalRequestID, ok := payload.String(PayloadKeyLogicalRequestID); !ok || logicalRequestID != "logical-request-audit" {
		t.Fatalf("logicalRequestId = %q/%v", logicalRequestID, ok)
	}
	if physicalCallID, ok := payload.String(PayloadKeyPhysicalCallID); !ok || physicalCallID != "physical-call-audit" {
		t.Fatalf("physicalCallId = %q/%v", physicalCallID, ok)
	}
	for _, forbidden := range []string{"rawBody", "content", "prompt", "apiKey", "authorization", "endpoint"} {
		if _, found := payload.Field(forbidden); found {
			t.Fatalf("LLM usage payload leaked forbidden field %q", forbidden)
		}
	}
}

func TestLLMUsagePayloadPreservesCacheUsageBeforeContextBudgetEvenOnTruncation(t *testing.T) {
	sections := make([]llmaudit.ContextSection, 0, 12)
	for i := 0; i < 12; i++ {
		components := make([]llmaudit.ContextComponent, 0, 16)
		for j := 0; j < 16; j++ {
			components = append(components, llmaudit.ContextComponent{
				Path:          fmt.Sprintf("component_%02d_%02d", i, j),
				Bytes:         1024 + j,
				Applicability: "included",
				Reason:        "current_phase_input_oversized_fixture",
				Source:        fmt.Sprintf("C%d.oversized-section", i),
			})
		}
		sections = append(sections, llmaudit.ContextSection{
			ID:            fmt.Sprintf("C%d.oversized-section", i),
			Hash:          strings.Repeat("a", 64),
			SizeBytes:     2048,
			BodyBytes:     2048,
			ExpandedBytes: 4096,
			Applicability: "current_request_authority",
			Components:    components,
		})
	}
	payload := (LLMUsagePayloadData{
		RequestID:            "physical-trunc",
		LogicalRequestID:     "logical-trunc",
		PhysicalCallID:       "physical-trunc",
		WorkspaceID:          "ws-1234567890abcdef1234567890abcdef1234567890abcdef1234567890abcdef",
		RunID:                "run-020",
		Status:               "completed",
		PhysicalResponseMode: llmaudit.PhysicalResponseModeStreaming,
		ProviderSubmitted:    true,
		InputTokens:          150740,
		OutputTokens:         420,
		TotalTokens:          151160,
		RequestBytes:         557004,
		ContextBudget: llmaudit.ContextBudget{
			ProviderID:    "ai-proxy",
			ModelID:       "gpt-6.1-sol",
			SectionHashes: sections,
		},
		CacheUsage: llmaudit.CacheUsage{
			CacheReadTokensKnown:  true,
			CacheWriteTokensKnown: true,
			CacheReadTokens:       41216,
			CacheWriteTokens:      0,
			Source:                "provider_native",
		},
	}).EventPayload()

	cacheIdx, budgetIdx := -1, -1
	for idx, f := range payload.Fields {
		switch f.Name {
		case PayloadKeyCacheUsage:
			cacheIdx = idx
		case PayloadKeyContextBudget:
			budgetIdx = idx
		}
	}
	if cacheIdx < 0 || budgetIdx < 0 || cacheIdx > budgetIdx {
		t.Fatalf("cacheUsage must precede contextBudget: cacheIdx=%d budgetIdx=%d", cacheIdx, budgetIdx)
	}

	sanitized := SanitizeAuditPayload(payload)
	if truncated, _ := sanitized.Bool("auditPayloadTruncated"); !truncated {
		t.Fatal("expected oversized contextBudget fixture to trigger auditPayloadTruncated")
	}
	cache, ok := sanitized.Object(PayloadKeyCacheUsage)
	if !ok {
		t.Fatalf("cacheUsage was dropped during audit truncation: %+v", sanitized)
	}
	if read, ok := cache.Int64("cacheReadTokens"); !ok || read != 41216 {
		t.Fatalf("cacheReadTokens = %d/%v, want 41216/true", read, ok)
	}
	if known, ok := cache.Bool("cacheReadTokensKnown"); !ok || !known {
		t.Fatalf("cacheReadTokensKnown = %v/%v, want true", known, ok)
	}
}

func decodePatchEventPayload(payload workorcheventpayload.Payload) (PatchPayloadData, bool) {
	state, ok := payload.String(PayloadKeyState)
	if !ok {
		return PatchPayloadData{}, false
	}
	patchType, _ := payload.String(PayloadKeyPatchType)
	targetRef, _ := payload.String(PayloadKeyTargetRef)
	patchID, _ := payload.String(PayloadKeyPatchID)
	stepID, _ := payload.String(PayloadKeyStepID)
	toolCallID, _ := payload.String(PayloadKeyToolCallID)
	diffHash, _ := payload.String(PayloadKeyDiffHash)
	approvalID, _ := payload.String(PayloadKeyApprovalID)
	risk, _ := payload.String(PayloadKeyRisk)
	addedLines, _ := payload.Int64(PayloadKeyAddedLines)
	deletedLines, _ := payload.Int64(PayloadKeyDeletedLines)
	return PatchPayloadData{
		PatchID: common.PatchID(patchID), StepID: common.StepID(stepID), ToolCallID: common.ToolCallID(toolCallID),
		PatchType: patchType, TargetRef: targetRef, State: common.PatchState(state), AddedLines: int(addedLines),
		DeletedLines: int(deletedLines), DiffHash: diffHash, ApprovalID: common.ApprovalID(approvalID), Risk: risk,
	}, true
}

func decodeGovernanceEventPayload(payload workorcheventpayload.Payload) (AutoGovernancePayloadData, bool) {
	traceID, _ := payload.String(PayloadKeyTraceID)
	itemType, _ := payload.String(PayloadKeyItemType)
	itemID, _ := payload.String(PayloadKeyItemID)
	action, _ := payload.String(PayloadKeyAction)
	riskLevel, _ := payload.String(PayloadKeyRisk)
	confidence, _ := payload.Float64(PayloadKeyConfidenceScore)
	policyMatched, _ := payload.String(PayloadKeyPolicyMatched)
	policyBlocked, _ := payload.String(PayloadKeyPolicyBlocked)
	budgetBefore, _ := payload.Int64(PayloadKeyBudgetBefore)
	budgetAfter, _ := payload.Int64(PayloadKeyBudgetAfter)
	providerID, _ := payload.String(PayloadKeyLLMProviderID)
	model, _ := payload.String(PayloadKeyLLMModel)
	preview, _ := payload.String(PayloadKeyLLMDecisionPreview)
	fingerprint, _ := payload.String(PayloadKeyPromptFingerprint)
	status, _ := payload.String(PayloadKeyStatus)
	reason, _ := payload.String(PayloadKeyReason)
	return AutoGovernancePayloadData{
		TraceID: common.AutoGovernanceTraceID(traceID), ItemType: itemType, ItemID: itemID, Action: action,
		RiskLevel: riskLevel, Confidence: confidence, PolicyMatched: policyMatched, PolicyBlocked: policyBlocked,
		BudgetBefore: int(budgetBefore), BudgetAfter: int(budgetAfter), LLMProviderID: providerID, LLMModel: model,
		LLMDecisionPreview: preview, PromptFingerprint: fingerprint, Status: status, Reason: reason,
	}, true
}
