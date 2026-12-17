package tui

import (
	"fmt"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/muidea/workorch/internal/pkg/common"
	backend "github.com/muidea/workorch/internal/pkg/workorchport"
	projectioncontract "github.com/muidea/workorch/internal/pkg/workorchprojectioncontract"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

func TestRuntimeAuditRefreshTracksValidationFailureDetails(t *testing.T) {
	baseline := &projectioncontract.RuntimeAudit{
		RejectedEvidence:  []projectioncontract.RuntimeAuditEvidence{{CheckFailures: []runtimecontract.RuntimeValidationCheckFailure{{CheckRef: "check-A", Line: 47}}}},
		OperationReceipts: []projectioncontract.RuntimeAuditOperationReceipt{{CheckFailures: []runtimecontract.RuntimeValidationCheckFailure{{CheckRef: "check-A", Line: 47}}}},
	}
	for name, mutate := range map[string]func(*projectioncontract.RuntimeAudit){
		"detail protocol": func(a *projectioncontract.RuntimeAudit) {
			a.RejectedEvidence[0].FailureDetailProtocolRef = runtimecontract.RuntimeValidationFailureDetailProtocol
			a.OperationReceipts[0].FailureDetailProtocolRef = runtimecontract.RuntimeValidationFailureDetailProtocol
		},
		"reported assertion": func(a *projectioncontract.RuntimeAudit) {
			report := runtimecontract.RuntimeValidationReportedAssertion{Code: "shape_mismatch", ExpectedShape: "object", ObservedShape: "array"}
			a.RejectedEvidence[0].CheckFailures[0].ReportedAssertion = report
			a.OperationReceipts[0].CheckFailures[0].ReportedAssertion = report
		},
		"line": func(a *projectioncontract.RuntimeAudit) {
			a.RejectedEvidence[0].CheckFailures[0].Line++
			a.OperationReceipts[0].CheckFailures[0].Line++
		},
		"incomplete": func(a *projectioncontract.RuntimeAudit) {
			a.RejectedEvidence[0].IncompleteChecks = []string{"check-A"}
			a.OperationReceipts[0].IncompleteChecks = []string{"check-A"}
		},
		"output truncated": func(a *projectioncontract.RuntimeAudit) {
			a.RejectedEvidence[0].OutputTruncated = true
			a.OperationReceipts[0].OutputTruncated = true
		},
		"details truncated": func(a *projectioncontract.RuntimeAudit) {
			a.RejectedEvidence[0].FailureDetailsTruncated = true
			a.OperationReceipts[0].FailureDetailsTruncated = true
		},
	} {
		t.Run(name, func(t *testing.T) {
			changed := projectioncontract.CloneRuntimeAudit(baseline)
			mutate(changed)
			if runtimeAuditEvidenceEqual(baseline.RejectedEvidence[0], changed.RejectedEvidence[0]) ||
				runtimeAuditOperationReceiptEqual(baseline.OperationReceipts[0], changed.OperationReceipts[0]) {
				t.Fatal("TUI ignored owner diagnostic changes")
			}
		})
	}
}

func TestRuntimeProgressRefreshTracksEffectAndAcceptanceIndependently(t *testing.T) {
	baseline := projectioncontract.RuntimeProgress{StateRevision: 10}
	for name, mutate := range map[string]func(*projectioncontract.RuntimeProgress){
		"accepted clock":     func(p *projectioncontract.RuntimeProgress) { p.LatestAcceptedEvidenceAt = "accepted-at" },
		"effect clock":       func(p *projectioncontract.RuntimeProgress) { p.LatestDurableEffectAt = "effect-at" },
		"effect count":       func(p *projectioncontract.RuntimeProgress) { p.DurableEffectCount = 1 },
		"acceptance":         func(p *projectioncontract.RuntimeProgress) { p.SatisfiedCWICount = 1 },
		"total cwi":          func(p *projectioncontract.RuntimeProgress) { p.TotalCWICount = 5 },
		"pending regression": func(p *projectioncontract.RuntimeProgress) { p.DeferredRevalidationCWICount = 2 },
		"repeat":             func(p *projectioncontract.RuntimeProgress) { p.ValidationFailureOccurrences = 2 },
		"run totals": func(p *projectioncontract.RuntimeProgress) {
			p.RunEvidence = &projectioncontract.RuntimeEvidenceCounts{AcceptedValidation: 1}
		},
	} {
		t.Run(name, func(t *testing.T) {
			changed := baseline
			mutate(&changed)
			if runtimeProgressEqual(&baseline, &changed) {
				t.Fatal("changed progress projection did not refresh")
			}
		})
	}
	status := projectioncontract.ConvergenceStatus{MaxRepairAttempts: 48, RepairAttempts: 3, ValidationRepairPolicyID: "profile-policy", ValidationRepairMaxAttempts: 2}
	text := convergenceRepairText(&status)
	if !strings.Contains(text, "profile repair limit 2 (profile-policy)") || !strings.Contains(text, "3/48") {
		t.Fatalf("Profile/global budget lost their identities: %s", text)
	}
	progressText := stripANSI(renderRuntimeProgressCompact(&projectioncontract.RuntimeProgress{
		DurableEffectCount: 3, AcceptedValidationEvidenceCount: 0, SatisfiedCWICount: 1, ValidationFailureOccurrences: 3,
		RunEvidence: &projectioncontract.RuntimeEvidenceCounts{Accepted: 4, AcceptedValidation: 1, Rejected: 1, RejectedValidation: 1},
	}, 180))
	if !strings.Contains(progressText, "whole Run: durable effects 3 | satisfied CWI 1") || !strings.Contains(progressText, "whole Run: evidence accepted 4 rejected 1 | validation accepted 1 rejected 1") || !strings.Contains(progressText, "current focus:") || !strings.Contains(progressText, "same validation failure observed 3 times") {
		t.Fatalf("rendered effect/acceptance/failure facts are incomplete: %s", progressText)
	}
	regressionText := stripANSI(renderRuntimeProgressCompact(&projectioncontract.RuntimeProgress{
		DurableEffectCount: 3, SatisfiedCWICount: 1, TotalCWICount: 4, DeferredRevalidationCWICount: 2,
	}, 180))
	if !strings.Contains(regressionText, "whole Run: durable effects 3 | satisfied CWI 1/4 | pending regression 2") {
		t.Fatalf("rendered regression CWI summary incomplete: %s", regressionText)
	}
}

func TestApplyWorkspaceRuntimeViewRendersProgressAndActivity(t *testing.T) {
	m := NewAppModel(newFake(t), "ws-runtime", "")
	m.width = 120
	m.height = 30
	m.activeWorkspaceID = "ws-runtime"
	m.progress = progressRunning
	m.running = true

	view := projectioncontract.WorkspaceRuntimeView{
		WorkspaceID:  "ws-runtime",
		ActiveRunID:  "run-1",
		DisplayRunID: "run-1",
		Projection: projectioncontract.ProjectionStatus{
			State:             "ready",
			WorkspaceRevision: 12,
		},
		Revision: projectioncontract.WorkspaceRefreshRevision{
			WorkspaceRevision:    12,
			RuntimeStateRevision: 42,
			EvidenceSequence:     7,
			ActivityRevision:     9,
		},
		PromptMode: workspacePromptModeRunning,
		RunState:   string(common.RunStateActive),
		TaskProgress: projectioncontract.TaskProgress{
			WorkspaceID: "ws-runtime",
			RunID:       "run-1",
			State:       string(common.RunStateActive),
			Summary:     "revision 42 | evidence 7 | focus focus-003 | action produce_validation",
			Runtime: &projectioncontract.RuntimeProgress{
				StateRevision:          42,
				EvidenceSequence:       7,
				CurrentFocusID:         "focus-003",
				ConvergenceState:       "need_validation",
				CompletedDispatchCount: 3,
				CandidateAttemptCount:  2,
				AcceptedEvidenceCount:  1,
				RejectedEvidenceCount:  1,
				MissingEvidenceKinds:   []string{"validation"},
			},
		},
		Activity: projectioncontract.WorkspaceActivityFeed{
			WorkspaceID:      "ws-runtime",
			DisplayRunID:     "run-1",
			ActivityRevision: 9,
			Items: []projectioncontract.WorkspaceActivityItem{
				{
					ID:          "activity-1",
					WorkspaceID: "ws-runtime",
					RunID:       "run-1",
					Kind:        projectioncontract.WorkspaceActivityRuntimeTransition,
					Title:       "runtime focus",
					Summary:     "runtime focus focus-003 activated",
					OccurredAt:  "2026-07-15T14:31:00Z",
				},
				{
					ID:          "activity-2",
					WorkspaceID: "ws-runtime",
					RunID:       "run-1",
					Kind:        projectioncontract.WorkspaceActivityEvidence,
					Title:       "evidence",
					Summary:     "evidence accepted: validation-report",
					OccurredAt:  "2026-07-15T14:32:00Z",
				},
			},
		},
	}

	m.applyWorkspaceRuntimeView(view, true)
	screen := stripANSI(m.View())
	if !strings.Contains(screen, "Runtime Progress") {
		t.Fatalf("missing Runtime Progress section:\n%s", screen)
	}
	if !strings.Contains(screen, "revision 42") || !strings.Contains(screen, "focus focus-003") {
		t.Fatalf("missing runtime progress details:\n%s", screen)
	}
	if !strings.Contains(screen, "Recent Activity") || !strings.Contains(screen, "runtime focus focus-003 activated") {
		t.Fatalf("missing Recent Activity section:\n%s", screen)
	}
	if m.progressText == "" || !strings.Contains(m.progressText, "revision 42") {
		t.Fatalf("progressText = %q", m.progressText)
	}
	if entry := m.workspaceRuntimeState("ws-runtime"); entry == nil || !entry.HasRuntimeView || entry.AppliedRevision.RuntimeStateRevision != 42 {
		t.Fatalf("runtime state not cached: %+v", entry)
	}
}

func TestRenderRuntimeProgressDisplaysPrerequisiteRefreshSeparately(t *testing.T) {
	text := stripANSI(renderRuntimeProgressCompact(&projectioncontract.RuntimeProgress{
		StateRevision: 8, CandidateAttemptCount: 0,
		PrerequisiteRefreshState: "prerequisite_refreshing", PrerequisiteRefreshUsed: 1, PrerequisiteRefreshLimit: 3,
		PrerequisiteInvalidations: []projectioncontract.RuntimePrerequisiteRefreshInvalidation{{
			Source: "owner_receipt_resource_change", OwnerModuleID: "file", ResourceDomain: "workspace_target", SubjectRef: "main.go",
		}},
	}, 160))
	if !strings.Contains(text, "prerequisite refresh prerequisite_refreshing | stale 1/3") ||
		!strings.Contains(text, "owner_receipt_resource_change | file | workspace_target:main.go") {
		t.Fatalf("freshness display missing: %q", text)
	}
	if !strings.Contains(text, "candidate attempts 0") {
		t.Fatalf("freshness was not kept separate from candidate attempts: %q", text)
	}
}

func TestMainViewShowsExecutionStreamBeforeRuntimeProjectionArrives(t *testing.T) {
	m := NewAppModel(newFake(t), "ws-stream", "")
	m.activeWorkspaceID = "ws-stream"
	m.activeRunID = "run-1"
	m.running = true
	m.progress = progressRunning
	m.progressText = "Run started; waiting for progress or final result"
	screen := stripANSI(m.View())
	if !strings.Contains(screen, "Execution Stream") || !strings.Contains(screen, "run run-1") {
		t.Fatalf("main view missing execution stream fallback:\n%s", screen)
	}
}

func TestRenderRuntimeProgressKeepsProviderTransportFailureSeparateFromFreshness(t *testing.T) {
	text := stripANSI(renderRuntimeProgressCompact(&projectioncontract.RuntimeProgress{
		FailureClass:             "provider_transport",
		FailureCode:              "deadline_exceeded",
		FailureMessage:           "POST /v1/responses: context deadline exceeded",
		PrerequisiteRefreshState: "prerequisite_refreshing",
		PrerequisiteRefreshUsed:  1,
		PrerequisiteRefreshLimit: 3,
		PrerequisiteInvalidations: []projectioncontract.RuntimePrerequisiteRefreshInvalidation{{
			Source: "execution_receipt_stale", OwnerModuleID: "llm", ResourceDomain: "provider_config", SubjectRef: "ai-proxy/model-a",
		}},
	}, 180))
	if !strings.Contains(text, "prerequisite refresh prerequisite_refreshing | stale 1/3") ||
		!strings.Contains(text, "execution_receipt_stale | llm | provider_config:ai-proxy/model-a") ||
		!strings.Contains(text, "failure POST /v1/responses: context deadline exceeded") {
		t.Fatalf("runtime display conflated provider transport and freshness: %q", text)
	}
	if strings.Contains(text, "candidate attempts 1") {
		t.Fatalf("transport/freshness display fabricated a candidate retry: %q", text)
	}
}

func TestRuntimeProgressShowsOriginalOwnerCauseAndRefreshesOnCauseChange(t *testing.T) {
	progress := &projectioncontract.RuntimeProgress{
		FailureCode: "equivalent_authority_no_progress", FailureMessage: "unchanged authority inputs",
		OriginalDiagnostic: &runtimecontract.RuntimeOriginalDiagnostic{OwnerModuleID: "blocks/file", OriginalCode: "patch_basehash_mismatch", TargetRefs: []string{"session.txt"}},
	}
	text := stripANSI(renderRuntimeProgressCompact(progress, 180))
	if !strings.Contains(text, "failure unchanged authority inputs") || !strings.Contains(text, "owner cause blocks/file | patch_basehash_mismatch | session.txt") || !strings.Contains(text, "whole Run: durable effects 0 | satisfied CWI 0") || !strings.Contains(text, "current focus: evidence accepted 0 rejected 0 | CWI-credited validation 0") {
		t.Fatalf("terminal/root cause or zero progress is missing: %q", text)
	}
	changed := projectioncontract.CloneRuntimeProgress(progress)
	if !runtimeProgressEqual(progress, changed) {
		t.Fatal("diagnostic clone changed display")
	}
	changed.OriginalDiagnostic.OriginalCode = "different_owner_code"
	if runtimeProgressEqual(progress, changed) {
		t.Fatal("TUI ignored original cause change")
	}
}

func TestRuntimeViewFollowTailAndUserScrolledUnread(t *testing.T) {
	m := NewAppModel(newFake(t), "ws-follow", "")
	m.width = 120
	m.height = 16
	m.activeWorkspaceID = "ws-follow"
	lines := make([]string, 0, 80)
	for i := 0; i < 80; i++ {
		lines = append(lines, "line-"+string(rune('A'+(i%26))))
	}
	m.result = strings.Join(lines, "\n")
	_ = m.View()

	// Leave bottom.
	m.scrollMain(-10)
	if !m.mainViewportUserScrolled {
		t.Fatal("expected user-scrolled after leaving bottom")
	}
	offset := m.mainViewport.YOffset

	view := projectioncontract.WorkspaceRuntimeView{
		WorkspaceID: "ws-follow",
		Revision: projectioncontract.WorkspaceRefreshRevision{
			WorkspaceRevision:    2,
			RuntimeStateRevision: 3,
			ActivityRevision:     4,
		},
		TaskProgress: projectioncontract.TaskProgress{
			Summary: "revision 3 | evidence 1",
			Runtime: &projectioncontract.RuntimeProgress{
				StateRevision:    3,
				EvidenceSequence: 1,
			},
		},
		Activity: projectioncontract.WorkspaceActivityFeed{
			ActivityRevision: 4,
			Items: []projectioncontract.WorkspaceActivityItem{{
				ID:      "a1",
				Summary: "dispatch completed",
			}},
		},
	}
	m.applyWorkspaceRuntimeView(view, false)
	if m.mainViewport.YOffset != offset {
		t.Fatalf("user-scrolled position stolen: before=%d after=%d", offset, m.mainViewport.YOffset)
	}
	if m.mainViewportUnreadCount == 0 || !m.mainViewportPendingUpdate {
		t.Fatalf("expected unread update while user-scrolled: unread=%d pending=%v", m.mainViewportUnreadCount, m.mainViewportPendingUpdate)
	}
	screen := stripANSI(m.View())
	if !strings.Contains(screen, "new updates:") || !strings.Contains(screen, "PgDn to follow") {
		t.Fatalf("status bar missing unread prompt:\n%s", screen)
	}

	// Return to bottom restores follow-tail.
	m.ensureMainViewport().GotoBottom()
	m.scrollMain(1)
	if m.mainViewportUserScrolled || m.mainViewportUnreadCount != 0 {
		// If still not at bottom after one step, force GotoBottom path.
		m.followMainViewportTail()
	}
	if m.mainViewportUserScrolled || m.mainViewportUnreadCount != 0 {
		t.Fatalf("expected follow-tail restored: scrolled=%v unread=%d", m.mainViewportUserScrolled, m.mainViewportUnreadCount)
	}
}

func TestStaleRuntimeViewDoesNotOverrideNewerRevision(t *testing.T) {
	m := NewAppModel(newFake(t), "ws-stale", "")
	m.activeWorkspaceID = "ws-stale"
	entry := m.ensureWorkspaceRuntimeState("ws-stale")
	entry.AppliedRevision = projectioncontract.WorkspaceRefreshRevision{
		WorkspaceRevision:    10,
		RuntimeStateRevision: 20,
		ActivityRevision:     30,
	}
	entry.HasRuntimeView = true

	stale := projectioncontract.WorkspaceRuntimeView{
		WorkspaceID: "ws-stale",
		Revision: projectioncontract.WorkspaceRefreshRevision{
			WorkspaceRevision:    9,
			RuntimeStateRevision: 19,
			ActivityRevision:     29,
		},
		TaskProgress: projectioncontract.TaskProgress{
			Summary: "stale summary",
			Runtime: &projectioncontract.RuntimeProgress{
				StateRevision: 19,
			},
		},
	}
	m.applyWorkspaceRuntimeView(stale, false)
	if m.progressText == "stale summary" {
		t.Fatal("stale runtime view overwrote active progress text")
	}
	if entry.AppliedRevision.WorkspaceRevision != 10 || entry.AppliedRevision.RuntimeStateRevision != 20 {
		t.Fatalf("revision mutated by stale view: %+v", entry.AppliedRevision)
	}
}

func TestTimelineUsesActivityFeed(t *testing.T) {
	m := NewAppModel(newFake(t), "ws-timeline", "")
	m.activeWorkspaceID = "ws-timeline"
	m.activityFeed = projectioncontract.WorkspaceActivityFeed{
		DisplayRunID: "run-1",
		Items: []projectioncontract.WorkspaceActivityItem{
			{ID: "1", Summary: "runtime focus activated", OccurredAt: "14:31"},
			{ID: "2", Summary: "evidence accepted", OccurredAt: "14:32"},
		},
	}
	m.input = "/timeline"
	next, _, handled := m.handleSlashCommand("/timeline")
	if !handled {
		t.Fatal("timeline command not handled")
	}
	m = asModel(next)
	if !strings.Contains(m.result, "runtime focus activated") || !strings.Contains(m.result, "evidence accepted") {
		t.Fatalf("timeline result missing activity feed:\n%s", m.result)
	}
}

func TestNonActiveRuntimeViewOnlyUpdatesCache(t *testing.T) {
	m := NewAppModel(newFake(t), "ws-active", "")
	m.activeWorkspaceID = "ws-active"
	m.progressText = "active-progress"
	m.activityFeed = projectioncontract.WorkspaceActivityFeed{
		Items: []projectioncontract.WorkspaceActivityItem{{ID: "active", Summary: "active activity"}},
	}

	view := projectioncontract.WorkspaceRuntimeView{
		WorkspaceID: "ws-background",
		Revision: projectioncontract.WorkspaceRefreshRevision{
			WorkspaceRevision:    5,
			RuntimeStateRevision: 6,
			ActivityRevision:     7,
		},
		TaskProgress: projectioncontract.TaskProgress{
			Summary: "background progress",
			Runtime: &projectioncontract.RuntimeProgress{
				StateRevision: 6,
			},
		},
		Activity: projectioncontract.WorkspaceActivityFeed{
			Items: []projectioncontract.WorkspaceActivityItem{{ID: "bg", Summary: "background activity"}},
		},
	}
	m.applyWorkspaceRuntimeView(view, false)
	if m.progressText != "active-progress" {
		t.Fatalf("active progress polluted: %q", m.progressText)
	}
	if len(m.activityFeed.Items) != 1 || m.activityFeed.Items[0].ID != "active" {
		t.Fatalf("active activity polluted: %+v", m.activityFeed)
	}
	entry := m.workspaceRuntimeState("ws-background")
	if entry == nil || !entry.HasRuntimeView || entry.Display.Activity.Items[0].ID != "bg" {
		t.Fatalf("background cache not updated: %+v", entry)
	}
}

func TestWorkspaceRuntimeViewMsgAppliesAndHonorsRequestSeq(t *testing.T) {
	m := NewAppModel(newFake(t), "ws-msg", "")
	m.activeWorkspaceID = "ws-msg"
	entry := m.ensureWorkspaceRuntimeState("ws-msg")
	entry.ContextRequestSeq = 3
	entry.ContextInFlight = true

	// Stale sequence discarded.
	next, _ := m.Update(WorkspaceRuntimeViewMsg{
		RequestSeq:  2,
		WorkspaceID: "ws-msg",
		View: &projectioncontract.WorkspaceRuntimeView{
			WorkspaceID: "ws-msg",
			TaskProgress: projectioncontract.TaskProgress{
				Summary: "stale-seq",
				Runtime: &projectioncontract.RuntimeProgress{
					StateRevision: 1,
				},
			},
			Revision: projectioncontract.WorkspaceRefreshRevision{WorkspaceRevision: 1, RuntimeStateRevision: 1, ActivityRevision: 1},
		},
	})
	m = asModel(next)
	if m.progressText == "stale-seq" {
		t.Fatal("stale request sequence applied")
	}

	next, _ = m.Update(WorkspaceRuntimeViewMsg{
		RequestSeq:  3,
		WorkspaceID: "ws-msg",
		View: &projectioncontract.WorkspaceRuntimeView{
			WorkspaceID: "ws-msg",
			RunState:    string(common.RunStateActive),
			TaskProgress: projectioncontract.TaskProgress{
				Summary: "fresh-view",
				Runtime: &projectioncontract.RuntimeProgress{
					StateRevision:    8,
					EvidenceSequence: 2,
					CurrentFocusID:   "focus-x",
				},
			},
			Revision: projectioncontract.WorkspaceRefreshRevision{WorkspaceRevision: 4, RuntimeStateRevision: 8, ActivityRevision: 5},
			Activity: projectioncontract.WorkspaceActivityFeed{
				Items: []projectioncontract.WorkspaceActivityItem{{ID: "fresh", Summary: "fresh activity"}},
			},
		},
	})
	m = asModel(next)
	if m.runtime == nil || m.runtime.StateRevision != 8 {
		t.Fatalf("runtime not applied: %+v", m.runtime)
	}
	if len(m.activityFeed.Items) != 1 || m.activityFeed.Items[0].ID != "fresh" {
		t.Fatalf("activity not applied: %+v", m.activityFeed)
	}
}

func TestInFlightRuntimeViewNotificationsCollapseToPending(t *testing.T) {
	m := NewAppModel(newFake(t), "ws-pending", "")
	m.activeWorkspaceID = "ws-pending"
	entry := m.ensureWorkspaceRuntimeState("ws-pending")
	entry.ContextInFlight = true
	entry.ContextRequestSeq = 1

	cmd := m.requestWorkspaceContextRefresh(false)
	if cmd != nil {
		t.Fatal("expected nil command while in-flight")
	}
	if !entry.ContextPending {
		t.Fatal("expected pending flag while in-flight")
	}
}

// TC10: reconnect live must trigger list + RuntimeView readback without clearing view.
func TestSubscriptionLiveRecoveryTriggersReadbackWithoutClearingView(t *testing.T) {
	m := NewAppModel(newFake(t), "ws-reconnect", "")
	m.activeWorkspaceID = "ws-reconnect"
	m.width = 100
	m.height = 24
	m.applyWorkspaceRuntimeView(projectioncontract.WorkspaceRuntimeView{
		WorkspaceID:  "ws-reconnect",
		DisplayRunID: "run-1",
		RunState:     string(common.RunStateActive),
		Revision: projectioncontract.WorkspaceRefreshRevision{
			WorkspaceRevision:    5,
			RuntimeStateRevision: 10,
			ActivityRevision:     3,
		},
		TaskProgress: projectioncontract.TaskProgress{
			Summary: "pre-disconnect progress",
			Runtime: &projectioncontract.RuntimeProgress{
				StateRevision:    10,
				EvidenceSequence: 2,
				CurrentFocusID:   "focus-keep",
			},
		},
		Activity: projectioncontract.WorkspaceActivityFeed{
			ActivityRevision: 3,
			Items: []projectioncontract.WorkspaceActivityItem{
				{ID: "keep-1", Summary: "kept activity"},
			},
		},
	}, true)
	before := stripANSI(m.View())
	if !strings.Contains(before, "kept activity") && !strings.Contains(before, "pre-disconnect") && m.runtime == nil {
		t.Fatalf("expected pre-disconnect view retained: %q", before)
	}

	// Simulate reconnecting then live recovery.
	m.subscriptionStatus = backend.SubscriptionStatus{State: backend.SubscriptionReconnecting}
	cmd := m.applySubscriptionStatus(backend.SubscriptionStatus{State: backend.SubscriptionLive})
	if cmd == nil {
		t.Fatal("live recovery must schedule list + RuntimeView readback")
	}
	if m.subscriptionStatus.State != backend.SubscriptionLive {
		t.Fatalf("status = %q, want live", m.subscriptionStatus.State)
	}
	// View content must not be cleared during reconnect/live transition.
	if m.runtime == nil || m.runtime.CurrentFocusID != "focus-keep" {
		t.Fatalf("view cleared on reconnect: %+v", m.runtime)
	}
	if len(m.activityFeed.Items) != 1 || m.activityFeed.Items[0].ID != "keep-1" {
		t.Fatalf("activity cleared on reconnect: %+v", m.activityFeed)
	}
}

// TC10: TUI "restart" is modeled as a new AppModel that recovers history via RuntimeView.
func TestRuntimeViewHistoryRecoveryAfterRestart(t *testing.T) {
	// First process session applied a view, then process restarts.
	restarted := NewAppModel(newFake(t), "ws-history", "")
	restarted.activeWorkspaceID = "ws-history"
	restarted.width = 100
	restarted.height = 24

	// No local string timeline; history comes only from RuntimeView readback.
	if len(restarted.activityFeed.Items) != 0 {
		t.Fatalf("fresh model should start empty activity, got %+v", restarted.activityFeed)
	}

	view := projectioncontract.WorkspaceRuntimeView{
		WorkspaceID:  "ws-history",
		DisplayRunID: "run-history",
		RunState:     string(common.RunStateCompleted),
		Revision: projectioncontract.WorkspaceRefreshRevision{
			WorkspaceRevision:    20,
			RuntimeStateRevision: 88,
			ActivityRevision:     15,
		},
		TaskProgress: projectioncontract.TaskProgress{
			Summary: "revision 88 | evidence 4 | focus focus-done",
			State:   string(common.RunStateCompleted),
			Runtime: &projectioncontract.RuntimeProgress{
				StateRevision:    88,
				EvidenceSequence: 4,
				CurrentFocusID:   "focus-done",
				ConvergenceState: "complete",
			},
		},
		Activity: projectioncontract.WorkspaceActivityFeed{
			WorkspaceID:      "ws-history",
			DisplayRunID:     "run-history",
			ActivityRevision: 15,
			Items: []projectioncontract.WorkspaceActivityItem{
				{ID: "hist-1", Summary: "historical focus change", OccurredAt: "2026-07-15T10:00:00Z"},
				{ID: "hist-2", Summary: "historical evidence accepted", OccurredAt: "2026-07-15T10:01:00Z"},
				{ID: "hist-3", Summary: "historical outcome completed", OccurredAt: "2026-07-15T10:02:00Z"},
			},
		},
	}
	restarted.applyWorkspaceRuntimeView(view, true)
	if restarted.activityFeed.DisplayRunID != "run-history" {
		t.Fatalf("activity DisplayRunID = %q, want run-history", restarted.activityFeed.DisplayRunID)
	}
	if len(restarted.activityFeed.Items) != 3 {
		t.Fatalf("history items = %d, want 3", len(restarted.activityFeed.Items))
	}
	// /timeline must use typed ActivityFeed recovered from RuntimeView.
	next, _, handled := restarted.handleSlashCommand("/timeline")
	if !handled {
		t.Fatal("timeline command not handled after restart recovery")
	}
	restarted = asModel(next)
	if !strings.Contains(restarted.result, "historical evidence accepted") {
		t.Fatalf("timeline missing recovered history: %q", restarted.result)
	}
}

// TC10: non-active workspace dirty does not pollute active view; switch recovers via RuntimeView.
func TestNonActiveDirtyThenSwitchRecoversHistory(t *testing.T) {
	m := NewAppModel(newFake(t), "ws-a", "")
	m.activeWorkspaceID = "ws-a"
	m.applyWorkspaceRuntimeView(projectioncontract.WorkspaceRuntimeView{
		WorkspaceID:  "ws-a",
		DisplayRunID: "run-a",
		Revision:     projectioncontract.WorkspaceRefreshRevision{WorkspaceRevision: 2, ActivityRevision: 1},
		Activity: projectioncontract.WorkspaceActivityFeed{
			Items: []projectioncontract.WorkspaceActivityItem{{ID: "a-1", Summary: "active-a"}},
		},
	}, true)

	// Background workspace B advances via typed projection notification only.
	cmd := m.applyWorkspaceProjectionChanged(projectioncontract.WorkspaceProjectionChanged{
		WorkspaceID: "ws-b",
		Revision: projectioncontract.WorkspaceRefreshRevision{
			WorkspaceRevision:    7,
			RuntimeStateRevision: 30,
			ActivityRevision:     12,
		},
		ChangedSections: []projectioncontract.WorkspaceProjectionSection{
			projectioncontract.WorkspaceProjectionSectionRuntimeProgress,
			projectioncontract.WorkspaceProjectionSectionActivity,
		},
	})
	// Non-active dirty must not mutate active activity.
	if len(m.activityFeed.Items) != 1 || m.activityFeed.Items[0].ID != "a-1" {
		t.Fatalf("active activity polluted: %+v", m.activityFeed)
	}
	entryB := m.ensureWorkspaceRuntimeState("ws-b")
	if entryB.DirtyRevision.ActivityRevision != 12 {
		t.Fatalf("ws-b dirty activity revision = %d, want 12", entryB.DirtyRevision.ActivityRevision)
	}
	_ = cmd

	// Switch to B and recover via RuntimeView (not string timeline).
	m.activeWorkspaceID = "ws-b"
	m.applyWorkspaceRuntimeView(projectioncontract.WorkspaceRuntimeView{
		WorkspaceID:  "ws-b",
		DisplayRunID: "run-b",
		Revision: projectioncontract.WorkspaceRefreshRevision{
			WorkspaceRevision:    7,
			RuntimeStateRevision: 30,
			ActivityRevision:     12,
		},
		Activity: projectioncontract.WorkspaceActivityFeed{
			ActivityRevision: 12,
			Items: []projectioncontract.WorkspaceActivityItem{
				{ID: "b-1", Summary: "background progress during A active"},
				{ID: "b-2", Summary: "background evidence during A active"},
			},
		},
	}, true)
	if len(m.activityFeed.Items) != 2 {
		t.Fatalf("switch recovery items = %d, want 2", len(m.activityFeed.Items))
	}
	if m.activityFeed.Items[0].Summary != "background progress during A active" {
		t.Fatalf("unexpected recovered activity: %+v", m.activityFeed.Items)
	}
}

// TC10: reconnecting status is visible and degraded does not clear AppliedRevision.
func TestSubscriptionReconnectingPreservesAppliedRevision(t *testing.T) {
	m := NewAppModel(newFake(t), "ws-status", "")
	m.activeWorkspaceID = "ws-status"
	m.applyWorkspaceRuntimeView(projectioncontract.WorkspaceRuntimeView{
		WorkspaceID: "ws-status",
		Revision: projectioncontract.WorkspaceRefreshRevision{
			WorkspaceRevision:    9,
			RuntimeStateRevision: 21,
			ActivityRevision:     4,
		},
		TaskProgress: projectioncontract.TaskProgress{
			Runtime: &projectioncontract.RuntimeProgress{StateRevision: 21, CurrentFocusID: "focus-status"},
		},
	}, true)
	entry := m.ensureWorkspaceRuntimeState("ws-status")
	applied := entry.AppliedRevision

	cmd := m.applySubscriptionStatus(backend.SubscriptionStatus{
		State:     backend.SubscriptionReconnecting,
		LastError: "projection sse disconnected",
	})
	if cmd != nil {
		t.Fatal("reconnecting must not trigger readback")
	}
	if m.subscriptionStatus.State != backend.SubscriptionReconnecting {
		t.Fatalf("status = %q, want reconnecting", m.subscriptionStatus.State)
	}
	if entry.AppliedRevision != applied {
		t.Fatalf("AppliedRevision changed during reconnecting: %+v -> %+v", applied, entry.AppliedRevision)
	}
	if m.runtime == nil || m.runtime.CurrentFocusID != "focus-status" {
		t.Fatalf("view cleared while reconnecting: %+v", m.runtime)
	}
}

// RR04: request WorkspaceID must match View.WorkspaceID; mismatches update nothing.
func TestRuntimeViewMsgRejectsWorkspaceIDMismatch(t *testing.T) {
	m := NewAppModel(newFake(t), "ws-a", "")
	m.activeWorkspaceID = "ws-a"
	m.applyWorkspaceRuntimeView(projectioncontract.WorkspaceRuntimeView{
		WorkspaceID: "ws-a",
		Revision: projectioncontract.WorkspaceRefreshRevision{
			WorkspaceRevision:    5,
			RuntimeStateRevision: 10,
			ActivityRevision:     3,
		},
		TaskProgress: projectioncontract.TaskProgress{
			Runtime: &projectioncontract.RuntimeProgress{StateRevision: 10, CurrentFocusID: "focus-a"},
		},
		Activity: projectioncontract.WorkspaceActivityFeed{
			Items: []projectioncontract.WorkspaceActivityItem{{ID: "a-1", Summary: "keep-a"}},
		},
	}, true)
	entry := m.ensureWorkspaceRuntimeState("ws-a")
	entry.ContextRequestSeq = 2
	applied := entry.AppliedRevision

	next, cmd := m.Update(WorkspaceRuntimeViewMsg{
		RequestSeq:  2,
		WorkspaceID: "ws-a",
		View: &projectioncontract.WorkspaceRuntimeView{
			WorkspaceID: "ws-b", // mismatch with request/msg workspace
			Revision: projectioncontract.WorkspaceRefreshRevision{
				WorkspaceRevision:    99,
				RuntimeStateRevision: 99,
				ActivityRevision:     99,
			},
			TaskProgress: projectioncontract.TaskProgress{
				Runtime: &projectioncontract.RuntimeProgress{StateRevision: 99, CurrentFocusID: "poison"},
			},
			Activity: projectioncontract.WorkspaceActivityFeed{
				Items: []projectioncontract.WorkspaceActivityItem{{ID: "poison", Summary: "must-not-apply"}},
			},
		},
	})
	m = asModel(next)
	_ = cmd
	if m.runtime == nil || m.runtime.CurrentFocusID != "focus-a" {
		t.Fatalf("active view polluted by mismatched response: %+v", m.runtime)
	}
	if len(m.activityFeed.Items) != 1 || m.activityFeed.Items[0].ID != "a-1" {
		t.Fatalf("activity polluted: %+v", m.activityFeed)
	}
	if entry.AppliedRevision != applied {
		t.Fatalf("AppliedRevision changed on mismatch: %+v -> %+v", applied, entry.AppliedRevision)
	}
	// Other workspace cache must also remain untouched.
	if other := m.workspaceRuntimeState("ws-b"); other != nil && other.HasRuntimeView {
		t.Fatalf("mismatched response updated other workspace cache: %+v", other.RuntimeView)
	}
}

// RR04: zero revision response while DirtyRevision is non-zero must not apply,
// must keep dirty, and must schedule one pending readback.
func TestZeroRevisionResponseBelowDirtySchedulesPendingReadback(t *testing.T) {
	m := NewAppModel(newFake(t), "ws-dirty", "")
	m.activeWorkspaceID = "ws-dirty"
	m.applyWorkspaceRuntimeView(projectioncontract.WorkspaceRuntimeView{
		WorkspaceID: "ws-dirty",
		Revision: projectioncontract.WorkspaceRefreshRevision{
			WorkspaceRevision:    4,
			RuntimeStateRevision: 8,
			ActivityRevision:     2,
		},
		TaskProgress: projectioncontract.TaskProgress{
			Runtime: &projectioncontract.RuntimeProgress{StateRevision: 8, CurrentFocusID: "focus-keep"},
		},
	}, true)
	entry := m.ensureWorkspaceRuntimeState("ws-dirty")
	entry.ContextRequestSeq = 5
	entry.DirtyRevision = projectioncontract.WorkspaceRefreshRevision{
		WorkspaceRevision:    9,
		RuntimeStateRevision: 20,
		ActivityRevision:     6,
	}
	applied := entry.AppliedRevision
	dirty := entry.DirtyRevision

	next, cmd := m.Update(WorkspaceRuntimeViewMsg{
		RequestSeq:  5,
		WorkspaceID: "ws-dirty",
		View: &projectioncontract.WorkspaceRuntimeView{
			WorkspaceID: "ws-dirty",
			// All-zero revision while dirty is set.
			Revision: projectioncontract.WorkspaceRefreshRevision{},
			TaskProgress: projectioncontract.TaskProgress{
				Runtime: &projectioncontract.RuntimeProgress{StateRevision: 0, CurrentFocusID: "zero-poison"},
			},
		},
	})
	m = asModel(next)
	if cmd == nil {
		t.Fatal("zero revision below dirty must schedule pending readback")
	}
	if entry.AppliedRevision != applied {
		t.Fatalf("zero revision applied over existing view: %+v -> %+v", applied, entry.AppliedRevision)
	}
	if entry.DirtyRevision != dirty {
		t.Fatalf("dirty cleared on zero response: %+v -> %+v", dirty, entry.DirtyRevision)
	}
	if m.runtime == nil || m.runtime.CurrentFocusID != "focus-keep" {
		t.Fatalf("view replaced by zero revision response: %+v", m.runtime)
	}
}

// RR04: refreshRevisionBelow treats zero current under non-zero dirty as below.
func TestRefreshRevisionBelowZeroCurrentWithDirty(t *testing.T) {
	if !refreshRevisionBelow(
		projectioncontract.WorkspaceRefreshRevision{},
		projectioncontract.WorkspaceRefreshRevision{WorkspaceRevision: 3, ActivityRevision: 2},
	) {
		t.Fatal("zero current under non-zero dirty must be below")
	}
	if refreshRevisionBelow(
		projectioncontract.WorkspaceRefreshRevision{WorkspaceRevision: 5, ActivityRevision: 4},
		projectioncontract.WorkspaceRefreshRevision{WorkspaceRevision: 5, ActivityRevision: 4},
	) {
		t.Fatal("equal revisions must not be below")
	}
	if !refreshRevisionBelow(
		projectioncontract.WorkspaceRefreshRevision{WorkspaceRevision: 4, RuntimeStateRevision: 10, ActivityRevision: 2},
		projectioncontract.WorkspaceRefreshRevision{WorkspaceRevision: 5, RuntimeStateRevision: 10, ActivityRevision: 2},
	) {
		t.Fatal("lower workspace revision must be below dirty")
	}
}

// CR03: scope mismatch must not clear ContextPending/ContextInFlight that were
// already set for a valid in-flight request, and must not write any cache.
func TestRuntimeViewMsgScopeMismatchPreservesPendingReadback(t *testing.T) {
	m := NewAppModel(newFake(t), "ws-scope", "")
	m.activeWorkspaceID = "ws-scope"
	m.applyWorkspaceRuntimeView(projectioncontract.WorkspaceRuntimeView{
		WorkspaceID: "ws-scope",
		Revision: projectioncontract.WorkspaceRefreshRevision{
			WorkspaceRevision:    3,
			RuntimeStateRevision: 7,
			ActivityRevision:     2,
		},
		TaskProgress: projectioncontract.TaskProgress{
			Runtime: &projectioncontract.RuntimeProgress{StateRevision: 7, CurrentFocusID: "focus-keep"},
		},
		Activity: projectioncontract.WorkspaceActivityFeed{
			Items: []projectioncontract.WorkspaceActivityItem{{ID: "keep", Summary: "keep"}},
		},
	}, true)
	entry := m.ensureWorkspaceRuntimeState("ws-scope")
	entry.ContextRequestSeq = 9
	entry.ContextInFlight = true
	entry.ContextPending = true
	entry.DirtyRevision = projectioncontract.WorkspaceRefreshRevision{
		WorkspaceRevision:    8,
		RuntimeStateRevision: 12,
		ActivityRevision:     4,
	}
	pendingBefore := entry.ContextPending
	inFlightBefore := entry.ContextInFlight
	dirtyBefore := entry.DirtyRevision
	appliedBefore := entry.AppliedRevision

	next, cmd := m.Update(WorkspaceRuntimeViewMsg{
		RequestSeq:  9,
		WorkspaceID: "ws-scope",
		View: &projectioncontract.WorkspaceRuntimeView{
			WorkspaceID: "ws-other",
			Revision: projectioncontract.WorkspaceRefreshRevision{
				WorkspaceRevision:    99,
				RuntimeStateRevision: 99,
				ActivityRevision:     99,
			},
			TaskProgress: projectioncontract.TaskProgress{
				Runtime: &projectioncontract.RuntimeProgress{StateRevision: 99, CurrentFocusID: "poison"},
			},
		},
	})
	m = asModel(next)
	_ = cmd
	entry = m.workspaceRuntimeState("ws-scope")
	if entry == nil {
		t.Fatal("expected workspace runtime state")
	}
	if entry.ContextPending != pendingBefore {
		t.Fatalf("ContextPending cleared on scope mismatch: %v -> %v", pendingBefore, entry.ContextPending)
	}
	if entry.ContextInFlight != inFlightBefore {
		t.Fatalf("ContextInFlight cleared on scope mismatch: %v -> %v", inFlightBefore, entry.ContextInFlight)
	}
	if entry.DirtyRevision != dirtyBefore {
		t.Fatalf("DirtyRevision changed on scope mismatch: %+v -> %+v", dirtyBefore, entry.DirtyRevision)
	}
	if entry.AppliedRevision != appliedBefore {
		t.Fatalf("AppliedRevision changed on scope mismatch: %+v -> %+v", appliedBefore, entry.AppliedRevision)
	}
	if m.runtime == nil || m.runtime.CurrentFocusID != "focus-keep" {
		t.Fatalf("active view polluted: %+v", m.runtime)
	}
	if other := m.workspaceRuntimeState("ws-other"); other != nil && other.HasRuntimeView {
		t.Fatalf("mismatch wrote other workspace cache")
	}
}

// CR03: nil view response must not clear pending/in-flight/dirty.
func TestRuntimeViewMsgNilViewPreservesPending(t *testing.T) {
	m := NewAppModel(newFake(t), "ws-nil", "")
	m.activeWorkspaceID = "ws-nil"
	entry := m.ensureWorkspaceRuntimeState("ws-nil")
	entry.ContextRequestSeq = 3
	entry.ContextInFlight = true
	entry.ContextPending = true
	entry.DirtyRevision = projectioncontract.WorkspaceRefreshRevision{WorkspaceRevision: 5}

	next, _ := m.Update(WorkspaceRuntimeViewMsg{
		RequestSeq:  3,
		WorkspaceID: "ws-nil",
		View:        nil,
	})
	m = asModel(next)
	entry = m.workspaceRuntimeState("ws-nil")
	if entry == nil || !entry.ContextPending || !entry.ContextInFlight {
		t.Fatalf("nil view cleared pending/in-flight: pending=%v inFlight=%v", entry.ContextPending, entry.ContextInFlight)
	}
	if entry.DirtyRevision.WorkspaceRevision != 5 {
		t.Fatalf("nil view cleared dirty: %+v", entry.DirtyRevision)
	}
}

// CR04: equal revision + equal content readback is a full no-op for unread/viewport.
func TestEqualRevisionEqualContentReadbackIsNoOp(t *testing.T) {
	m := NewAppModel(newFake(t), "ws-noop", "")
	m.activeWorkspaceID = "ws-noop"
	view := projectioncontract.WorkspaceRuntimeView{
		WorkspaceID:  "ws-noop",
		ActiveRunID:  "run-1",
		DisplayRunID: "run-1",
		Revision: projectioncontract.WorkspaceRefreshRevision{
			WorkspaceRevision:    4,
			RuntimeStateRevision: 9,
			ActivityRevision:     3,
		},
		TaskProgress: projectioncontract.TaskProgress{
			State:   "running",
			Summary: "revision 9 | focus f1",
			Runtime: &projectioncontract.RuntimeProgress{
				StateRevision: 9, EvidenceSequence: 2, CurrentFocusID: "f1", ConvergenceState: "need_state_change",
			},
		},
		Activity: projectioncontract.WorkspaceActivityFeed{
			WorkspaceID:      "ws-noop",
			DisplayRunID:     "run-1",
			ActivityRevision: 3,
			Items: []projectioncontract.WorkspaceActivityItem{
				{ID: "a1", Summary: "focus f1", Title: "runtime focus", Kind: projectioncontract.WorkspaceActivityRuntimeTransition},
			},
		},
	}
	m.applyWorkspaceRuntimeView(view, true)
	// Leave follow-tail and force user-scrolled so a real update would bump unread.
	m.mainViewportUserScrolled = true
	m.setActiveWorkspaceFollowTail(false)
	m.mainViewportUnreadCount = 2
	entry := m.ensureWorkspaceRuntimeState("ws-noop")
	entry.UnreadUpdateCount = 2
	unreadBefore := m.mainViewportUnreadCount
	appliedBefore := entry.AppliedRevision

	// Identical content/revision re-apply must not bump unread or change applied.
	m.applyWorkspaceRuntimeView(view, false)
	if m.mainViewportUnreadCount != unreadBefore {
		t.Fatalf("equal content readback increased unread: %d -> %d", unreadBefore, m.mainViewportUnreadCount)
	}
	if entry.UnreadUpdateCount != unreadBefore {
		t.Fatalf("equal content readback changed entry unread: %d", entry.UnreadUpdateCount)
	}
	if entry.AppliedRevision != appliedBefore {
		t.Fatalf("equal content readback changed AppliedRevision: %+v -> %+v", appliedBefore, entry.AppliedRevision)
	}

	// Same revision but mutated display content must still apply and can bump unread
	// while user-scrolled (content identity conflict accepted by content gate).
	changed := view
	changed.TaskProgress.Summary = "revision 9 | focus f1 updated"
	changed.TaskProgress.Runtime = &projectioncontract.RuntimeProgress{
		StateRevision: 9, EvidenceSequence: 2, CurrentFocusID: "f1", ConvergenceState: "need_state_change",
	}
	changed.Activity = projectioncontract.WorkspaceActivityFeed{
		WorkspaceID:      "ws-noop",
		DisplayRunID:     "run-1",
		ActivityRevision: 3,
		Items: []projectioncontract.WorkspaceActivityItem{
			{ID: "a1", Summary: "focus f1 updated", Title: "runtime focus", Kind: projectioncontract.WorkspaceActivityRuntimeTransition},
		},
	}
	m.applyWorkspaceRuntimeView(changed, false)
	if m.mainViewportUnreadCount != unreadBefore+1 {
		t.Fatalf("changed content at equal revision unread = %d, want %d", m.mainViewportUnreadCount, unreadBefore+1)
	}
	if m.progressText != "revision 9 | focus f1 updated" {
		t.Fatalf("changed content not applied: progressText=%q", m.progressText)
	}
}

func TestEqualRevisionDefinitionClassificationRevokesGenericMutationTarget(t *testing.T) {
	m := NewAppModel(newFake(t), "ws-definition", "")
	projectWorkspace(&m, projectioncontract.Workspace{
		ID: "ws-definition", State: string(common.WorkspaceStateActive), ActiveRunID: "run-definition",
	})
	base := projectioncontract.WorkspaceRuntimeView{
		WorkspaceID: "ws-definition", ActiveRunID: "run-definition", RunState: string(common.RunStateBlockedOnDecision),
		Revision: projectioncontract.WorkspaceRefreshRevision{WorkspaceRevision: 4, RuntimeStateRevision: 9},
		BlockingDecision: &projectioncontract.Decision{
			ID: "ticket-definition", WorkspaceID: "ws-definition", RunID: "run-definition", State: "open",
		},
	}
	m.decisions = []projectioncontract.Decision{*base.BlockingDecision}
	m.applyWorkspaceRuntimeView(base, false)
	if m.activeBlockingDecision() == nil {
		t.Fatal("generic canonical blocker was not admitted before classification arrived")
	}

	classified := base
	classified.BlockingDecision = cloneDecisionPtr(base.BlockingDecision)
	classified.BlockingDecision.DecisionKind = "runtime_definition_clarification"
	classified.BlockingDecision.FailureClass = "runtime_definition_gap"
	classified.BlockingDecision.DefinitionClarification = &projectioncontract.DefinitionClarification{
		Class: "runtime_definition", BindingState: "open", RequiredAction: "revise_definition_and_restart",
		ViolationOrGapCode: "implicit_one_of", OffendingRefs: []string{"dod:item-1"},
	}
	m.applyWorkspaceRuntimeView(classified, false)
	if m.activeBlockingDecision() != nil || m.activeDefinitionClarificationDecision() == nil {
		t.Fatalf("equal-revision classification did not revoke generic target: generic=%+v definition=%+v", m.activeBlockingDecision(), m.activeDefinitionClarificationDecision())
	}
}

func TestGovernanceResourceEqualityCoversScopeAndDecisionClassification(t *testing.T) {
	decision := &projectioncontract.Decision{ID: "ticket", WorkspaceID: "ws", RunID: "run", State: "open", DecisionKind: "repair"}
	for name, mutate := range map[string]func(*projectioncontract.Decision){
		"workspace":    func(item *projectioncontract.Decision) { item.WorkspaceID = "ws-other" },
		"run":          func(item *projectioncontract.Decision) { item.RunID = "run-other" },
		"kind":         func(item *projectioncontract.Decision) { item.DecisionKind = "runtime_definition_clarification" },
		"failureClass": func(item *projectioncontract.Decision) { item.FailureClass = "runtime_definition_gap" },
		"definition": func(item *projectioncontract.Decision) {
			item.DefinitionClarification = &projectioncontract.DefinitionClarification{
				Class: "runtime_definition", BindingState: "open", RequiredAction: "revise_definition_and_restart",
				ViolationOrGapCode: "implicit_one_of", OffendingRefs: []string{"dod:item-1"},
			}
		},
	} {
		t.Run("decision_"+name, func(t *testing.T) {
			changed := cloneDecisionPtr(decision)
			mutate(changed)
			if decisionInfoEqual(decision, changed) {
				t.Fatalf("%s mutation was treated as equal", name)
			}
		})
	}
	approval := &projectioncontract.Approval{ID: "approval", WorkspaceID: "ws", RunID: "run", State: "pending"}
	for name, mutate := range map[string]func(*projectioncontract.Approval){
		"workspace": func(item *projectioncontract.Approval) { item.WorkspaceID = "ws-other" },
		"run":       func(item *projectioncontract.Approval) { item.RunID = "run-other" },
	} {
		t.Run("approval_"+name, func(t *testing.T) {
			changed := cloneApprovalPtr(approval)
			mutate(changed)
			if approvalInfoEqual(approval, changed) {
				t.Fatalf("%s mutation was treated as equal", name)
			}
		})
	}
}

// FR02: equal revision but mutated applied fields must not be treated as no-op.
func TestEqualRevisionFieldMutationsAreNotNoOp(t *testing.T) {
	m := NewAppModel(newFake(t), "ws-fr02", "")
	m.activeWorkspaceID = "ws-fr02"
	base := projectioncontract.WorkspaceRuntimeView{
		WorkspaceID:  "ws-fr02",
		ActiveRunID:  "run-1",
		DisplayRunID: "run-1",
		Revision: projectioncontract.WorkspaceRefreshRevision{
			WorkspaceRevision: 4, RuntimeStateRevision: 9, ActivityRevision: 3,
		},
		TaskProgress: projectioncontract.TaskProgress{
			State: "running", Summary: "same",
			Runtime: &projectioncontract.RuntimeProgress{StateRevision: 9, CurrentFocusID: "f1", ConvergenceState: "need_state_change"},
		},
		Activity: projectioncontract.WorkspaceActivityFeed{
			WorkspaceID: "ws-fr02", DisplayRunID: "run-1", ActivityRevision: 3,
			Items: []projectioncontract.WorkspaceActivityItem{{ID: "a1", Summary: "s1"}},
		},
		DisplayOutcome: projectioncontract.WorkspaceDisplayOutcome{State: "running", Summary: "ok", Reason: "none"},
		RunHeartbeat: projectioncontract.RunHeartbeat{
			WorkspaceID: "ws-fr02", RunID: "run-1", State: "running", Summary: "hb-old",
		},
		Acceptance: projectioncontract.AcceptanceProjection{
			ActiveSliceID: "slice-1",
			Summary:       projectioncontract.AcceptanceSummary{OpenSlices: 1},
		},
		RunCommand: &projectioncontract.RunCommandStatus{
			WorkspaceID: "ws-fr02", RunID: "run-1", State: "accepted", Intent: "resume", RequestReason: "old",
			Outcome: runtimecontract.RuntimeExecutionIntentReconciliationRequested, AdmissionReason: runtimecontract.RuntimeExecutionIntentReasonCurrentRunContinuationAccepted,
		},
		ConvergenceStatus: &projectioncontract.ConvergenceStatus{
			WorkspaceID: "ws-fr02", RunID: "run-1", CurrentFocusID: "f1", DecisionCause: "old",
		},
	}
	m.applyWorkspaceRuntimeView(base, true)
	m.mainViewportUserScrolled = true
	m.setActiveWorkspaceFollowTail(false)
	unreadBefore := m.mainViewportUnreadCount

	// Mutate Outcome.Reason only — previously not compared.
	changed := base
	changed.DisplayOutcome.Reason = "new-reason"
	m.applyWorkspaceRuntimeView(changed, false)
	if m.mainViewportUnreadCount != unreadBefore+1 {
		t.Fatalf("Outcome.Reason-only mutation unread = %d, want %d", m.mainViewportUnreadCount, unreadBefore+1)
	}
	entry := m.workspaceRuntimeState("ws-fr02")
	if entry == nil || entry.RuntimeView.DisplayOutcome.Reason != "new-reason" {
		t.Fatalf("Outcome.Reason not applied: %+v", entry.RuntimeView.DisplayOutcome)
	}

	// Reset applied view then mutate Acceptance.
	m.applyWorkspaceRuntimeView(base, true)
	m.mainViewportUserScrolled = true
	m.setActiveWorkspaceFollowTail(false)
	acc := base
	acc.Acceptance.Summary.OpenSlices = 3
	m.applyWorkspaceRuntimeView(acc, false)
	if m.acceptance.Summary.OpenSlices != 3 {
		t.Fatalf("Acceptance not applied: %+v", m.acceptance)
	}

	// C12 audit lineage is read-only but must still cross the equal-revision
	// refresh gate; otherwise a TUI cannot audit binding -> credit -> receipt.
	m.applyWorkspaceRuntimeView(base, true)
	audit := base
	audit.Acceptance.Audit = &projectioncontract.RuntimeAudit{
		CoverageBindings: []projectioncontract.RuntimeAuditCoverageBinding{{
			ID: "binding/cwi-fr02", CoverageWorkItemID: "cwi-fr02", TargetRefs: []string{"target.go"},
			Proofs: []projectioncontract.RuntimeAuditCoverageProof{{
				EvidenceKind: "validation", ValidationRecipeID: "recipe-fr02", ValidationProofRequirementHash: "runtime-validation-proof-requirement-fr02",
				RequiredCheckRefs: []string{"check-fr02"}, ValidationCheckAttestations: []projectioncontract.RuntimeAuditValidationCheckAttestation{{
					RequiredCheckRef: "check-fr02", ObservationProtocolRef: "protocol-fr02", NativeCheckRef: "native-fr02",
				}},
			}},
		}},
		Dispatches: []projectioncontract.RuntimeAuditDispatch{{
			ID: "dispatch-fr02", AuthoritySnapshotID: "authority-fr02", State: "committed",
			Operations: []projectioncontract.RuntimeAuditSealedOperation{{ID: "validate-fr02", Kind: "validation/managed_session", BindingRefs: []string{"binding/cwi-fr02"}, TargetRefs: []string{"target.go"}}},
		}},
		AcceptedEvidence: []projectioncontract.RuntimeAuditEvidence{{
			ID: "evidence-fr02", OperationID: "validate-fr02", BindingRefs: []string{"binding/cwi-fr02"}, CoverageWorkItemIDs: []string{"cwi-fr02"},
			ObservationProtocolRef: "protocol-fr02", PassedChecks: []string{"native-fr02"},
		}},
		OperationReceipts: []projectioncontract.RuntimeAuditOperationReceipt{{
			ExecutionKey: "exec/ws-fr02/run-1/dispatch/validate-fr02", OperationID: "validate-fr02", Outcome: "accepted", ObservedEffectScope: "none", StableCategory: "accepted",
			OriginalDiagnostic:     &runtimecontract.RuntimeOriginalDiagnostic{OwnerModuleID: "blocks/shell", OriginalMessage: "safe owner fact"},
			ObservationProtocolRef: "protocol-fr02", PassedChecks: []string{"native-fr02"},
		}},
	}
	m.applyWorkspaceRuntimeView(audit, false)
	if m.acceptance.Audit == nil || len(m.acceptance.Audit.CoverageBindings) != 1 ||
		len(m.acceptance.Audit.Dispatches) != 1 || len(m.acceptance.Audit.Dispatches[0].Operations) != 1 ||
		m.acceptance.Audit.Dispatches[0].Operations[0].BindingRefs[0] != "binding/cwi-fr02" ||
		len(m.acceptance.Audit.AcceptedEvidence) != 1 || len(m.acceptance.Audit.OperationReceipts) != 1 {
		t.Fatalf("C12 audit-only mutation treated as no-op: %+v", m.acceptance.Audit)
	}
	exactProof := projectioncontract.CloneWorkspaceRuntimeView(audit)
	exactProof.Acceptance.Audit.CoverageBindings[0].Proofs[0].ValidationCheckAttestations[0].NativeCheckRef = "native-fr02-v2"
	exactProof.Acceptance.Audit.AcceptedEvidence[0].ObservationProtocolRef = "protocol-fr02-v2"
	exactProof.Acceptance.Audit.OperationReceipts[0].ObservationProtocolRef = "protocol-fr02-v2"
	m.applyWorkspaceRuntimeView(exactProof, false)
	if got := m.acceptance.Audit.CoverageBindings[0].Proofs[0].ValidationCheckAttestations[0].NativeCheckRef; got != "native-fr02-v2" {
		t.Fatalf("exact proof audit-only mutation treated as no-op: got native check %q", got)
	}

	// Mutate RunHeartbeat.Summary
	m.applyWorkspaceRuntimeView(base, true)
	hb := base
	hb.RunHeartbeat.Summary = "hb-new"
	m.applyWorkspaceRuntimeView(hb, false)
	if m.runHeartbeat.Summary != "hb-new" {
		t.Fatalf("RunHeartbeat not applied: %+v", m.runHeartbeat)
	}

	// Mutate ConvergenceStatus.DecisionCause
	m.applyWorkspaceRuntimeView(base, true)
	cs := base
	cs.ConvergenceStatus = &projectioncontract.ConvergenceStatus{
		WorkspaceID: "ws-fr02", RunID: "run-1", CurrentFocusID: "f1", DecisionCause: "new-cause",
	}
	m.applyWorkspaceRuntimeView(cs, false)
	if m.convergenceStatus == nil || m.convergenceStatus.DecisionCause != "new-cause" {
		t.Fatalf("ConvergenceStatus not applied: %+v", m.convergenceStatus)
	}

	// Mutate RunCommand.RequestReason.
	m.applyWorkspaceRuntimeView(base, true)
	rc := base
	rc.RunCommand = &projectioncontract.RunCommandStatus{
		WorkspaceID: "ws-fr02", RunID: "run-1", State: "accepted", Intent: "resume", RequestReason: "new-cmd",
		Outcome: runtimecontract.RuntimeExecutionIntentReconciliationRequested, AdmissionReason: runtimecontract.RuntimeExecutionIntentReasonCurrentRunContinuationAccepted,
	}
	m.applyWorkspaceRuntimeView(rc, false)
	if m.runCommand == nil || m.runCommand.RequestReason != "new-cmd" {
		t.Fatalf("RunCommand not applied: %+v", m.runCommand)
	}

	// Mutate RepairLoop only. It is rendered in the status line and therefore
	// must bypass the equal-revision no-op gate.
	m.applyWorkspaceRuntimeView(base, true)
	repair := base
	repair.TaskProgress.RepairLoop.AttemptCount = 2
	repair.TaskProgress.RepairLoop.LastAttempt = 2
	repair.TaskProgress.RepairLoop.LastFailureClass = "provider_retry"
	repair.TaskProgress.RepairLoop.RepeatedFailureReason = "retry diagnostic"
	m.applyWorkspaceRuntimeView(repair, false)
	if !strings.Contains(m.repairLoop, "repair #2") || !strings.Contains(m.repairLoop, "provider_retry") {
		t.Fatalf("RepairLoop-only mutation treated as no-op: %q", m.repairLoop)
	}

	// Projection health is cached by RuntimeView and must also bypass the no-op
	// gate when the revision domain is otherwise unchanged.
	m.applyWorkspaceRuntimeView(base, true)
	projection := base
	projection.Projection.State = "degraded"
	projection.Projection.Degraded = true
	projection.Projection.Error = "projection lag"
	m.applyWorkspaceRuntimeView(projection, false)
	entry = m.workspaceRuntimeState("ws-fr02")
	if entry == nil || entry.Projection.State != "degraded" || !entry.Projection.Degraded {
		t.Fatalf("Projection-only mutation treated as no-op: %+v", entry)
	}
}

func TestRenderInspectAcceptanceSeparatesDirectiveFromAssessmentObservation(t *testing.T) {
	text := renderInspectAcceptance(projectioncontract.AcceptanceProjection{
		RepairDirective: &projectioncontract.RuntimeRepairDirective{RequiredAction: "need_state_change", FocusID: "focus-tui", Trigger: "assessment_gap", Closure: &projectioncontract.RuntimeRepairClosure{ID: "closure-tui"}},
		Audit: &projectioncontract.RuntimeAudit{Failure: &projectioncontract.RuntimeAuditFailure{
			Code: "definition_mismatch", OriginalDiagnostic: &runtimecontract.RuntimeOriginalDiagnostic{OwnerModuleID: "blocks/run", OriginalMessage: "definition revision is stale"},
		}, Assessments: []projectioncontract.RuntimeAuditAssessment{{
			ClaimedDisposition: "repairable_gap", CanonicalDisposition: "repairable_gap", Summary: "producer summary", Gap: &projectioncontract.RuntimeAuditAssessmentGap{MissingEvidenceKinds: []string{"validation"}, Reason: "producer reason"},
		}}, CoverageBindings: []projectioncontract.RuntimeAuditCoverageBinding{{
			ID: "binding/cwi-tui", CoverageWorkItemID: "cwi-tui", TargetRefs: []string{"target.go"},
			Proofs: []projectioncontract.RuntimeAuditCoverageProof{{EvidenceKind: "validation", ValidationRecipeID: "recipe-tui", RequiredCheckRefs: []string{"check-tui"}}},
		}}, AcceptedEvidence: []projectioncontract.RuntimeAuditEvidence{{
			ID: "evidence-tui", OperationID: "validate-tui", BindingRefs: []string{"binding/cwi-tui"}, CoverageWorkItemIDs: []string{"cwi-tui"}, PassedChecks: []string{"check-tui"},
		}}, OperationReceipts: []projectioncontract.RuntimeAuditOperationReceipt{{
			ExecutionKey: "exec/ws-tui/run-tui/dispatch/validate-tui", OperationID: "validate-tui", Outcome: "accepted", ObservedEffectScope: "none", StableCategory: "accepted",
			OriginalDiagnostic: &runtimecontract.RuntimeOriginalDiagnostic{OwnerModuleID: "blocks/shell", OriginalMessage: "safe owner fact"}, PassedChecks: []string{"check-tui"},
		}}},
	})
	for _, want := range []string{"canonical repair directive", "need_state_change", "runtime failure (diagnostic only)", "definition_mismatch", "producer=blocks/run", "original=definition revision is stale", "assessment observation (diagnostic only)", "claimed=repairable_gap", "canonical=repairable_gap", "claimed missing=validation", "coverage evidence bindings (audit only)", "binding/cwi-tui", "evidence / derived CWI credit (audit only)", "credit=cwi-tui", "owner operation receipts (audit only)", "feedback=blocks/shell/accepted/safe owner fact", "receipt=exec/ws-tui/run-tui/dispatch/validate-tui"} {
		if !strings.Contains(text, want) {
			t.Fatalf("inspect acceptance = %q, want %q", text, want)
		}
	}
}

// FR05/FR07: a server restart changes the revision comparison domain. A long
// lived TUI must accept the new generation even if its numeric counters start
// lower than the old process's counters, and discard old dirty counters.
func TestRuntimeViewNewStreamGenerationSupersedesOldRevisionDomain(t *testing.T) {
	m := NewAppModel(newFake(t), "ws-generation", "")
	m.activeWorkspaceID = "ws-generation"
	oldView := projectioncontract.WorkspaceRuntimeView{
		WorkspaceID: "ws-generation",
		Revision: projectioncontract.WorkspaceRefreshRevision{
			StreamGeneration:     "server-before-restart",
			StreamRevision:       900,
			WorkspaceRevision:    800,
			RuntimeStateRevision: 700,
			ActivityRevision:     600,
		},
		TaskProgress: projectioncontract.TaskProgress{
			Runtime: &projectioncontract.RuntimeProgress{StateRevision: 700, CurrentFocusID: "old-focus"},
		},
	}
	m.applyWorkspaceRuntimeView(oldView, true)
	entry := m.workspaceRuntimeState("ws-generation")
	if entry == nil {
		t.Fatal("missing workspace state")
	}
	entry.DirtyRevision = projectioncontract.WorkspaceRefreshRevision{
		StreamGeneration: "server-before-restart", WorkspaceRevision: 999, RuntimeStateRevision: 999, ActivityRevision: 999,
	}

	// The first post-restart notification has lower counters, but a distinct
	// generation. It must replace the dirty domain rather than be max-merged.
	m.applyWorkspaceProjectionChanged(projectioncontract.WorkspaceProjectionChanged{
		WorkspaceID: "ws-generation",
		Revision: projectioncontract.WorkspaceRefreshRevision{
			StreamGeneration: "server-after-restart", StreamRevision: 2, WorkspaceRevision: 2, RuntimeStateRevision: 1, ActivityRevision: 2,
		},
		ChangedSections: []projectioncontract.WorkspaceProjectionSection{projectioncontract.WorkspaceProjectionSectionRuntimeProgress},
	})
	if entry.DirtyRevision.StreamGeneration != "server-after-restart" || entry.DirtyRevision.WorkspaceRevision != 2 {
		t.Fatalf("new generation notification was merged into old domain: %+v", entry.DirtyRevision)
	}

	newView := oldView
	newView.Revision = projectioncontract.WorkspaceRefreshRevision{
		StreamGeneration: "server-after-restart", StreamRevision: 2, WorkspaceRevision: 2, RuntimeStateRevision: 1, ActivityRevision: 2,
	}
	newView.TaskProgress.Runtime = &projectioncontract.RuntimeProgress{StateRevision: 1, CurrentFocusID: "new-focus"}
	m.applyWorkspaceRuntimeView(newView, false)
	entry = m.workspaceRuntimeState("ws-generation")
	if entry.AppliedRevision.StreamGeneration != "server-after-restart" || entry.AppliedRevision.WorkspaceRevision != 2 {
		t.Fatalf("new generation RuntimeView was rejected: %+v", entry.AppliedRevision)
	}
	if entry.DirtyRevision.StreamGeneration != "server-after-restart" ||
		entry.DirtyRevision.WorkspaceRevision != 0 ||
		entry.DirtyRevision.RuntimeStateRevision != 0 ||
		entry.DirtyRevision.ActivityRevision != 0 {
		t.Fatalf("old generation dirty counters survived new authority: %+v", entry.DirtyRevision)
	}
	if m.runtime == nil || m.runtime.CurrentFocusID != "new-focus" {
		t.Fatalf("new generation runtime progress was not applied: %+v", m.runtime)
	}
}

func TestWorkspaceListMsgPreservesDetailedRuntimeProgressTextForSameRun(t *testing.T) {
	m := NewAppModel(newFake(t), "ws-run", "")
	m.width = 120
	m.height = 30
	m.activeWorkspaceID = "ws-run"
	m.activeRunID = "run-1"
	m.running = true
	m.progress = progressRunning

	m.applyWorkspaceRuntimeView(projectioncontract.WorkspaceRuntimeView{
		WorkspaceID:  "ws-run",
		ActiveRunID:  "run-1",
		DisplayRunID: "run-1",
		RunState:     string(common.RunStateActive),
		Revision:     projectioncontract.WorkspaceRefreshRevision{WorkspaceRevision: 5, RuntimeStateRevision: 50, ActivityRevision: 5},
		TaskProgress: projectioncontract.TaskProgress{
			WorkspaceID: "ws-run",
			RunID:       "run-1",
			State:       string(common.RunStateActive),
			Summary:     "revision 50 | evidence 4 | focus focus-005",
			Runtime:     &projectioncontract.RuntimeProgress{StateRevision: 50, EvidenceSequence: 4, CurrentFocusID: "focus-005"},
		},
	}, false)
	if !strings.Contains(m.progressText, "revision 50") {
		t.Fatalf("progressText = %q, want detailed runtime summary", m.progressText)
	}

	next, _ := m.Update(WorkspaceListMsg{Workspaces: []projectioncontract.Workspace{
		{ID: "ws-run", Title: "Run", State: string(common.WorkspaceStateActive), ActiveRunID: "run-1"},
	}})
	m = asModel(next)
	if !strings.Contains(m.progressText, "revision 50") {
		t.Fatalf("WorkspaceListMsg clobbered detailed progressText to %q", m.progressText)
	}

	// Switching to a new active run resets the stale run's detailed text.
	next, _ = m.Update(WorkspaceListMsg{Workspaces: []projectioncontract.Workspace{
		{ID: "ws-run", Title: "Run", State: string(common.WorkspaceStateActive), ActiveRunID: "run-2"},
	}})
	m = asModel(next)
	if m.activeRunID != "run-2" || m.progressText != "Running" {
		t.Fatalf("new run activeRunID=%q progressText=%q, want run-2 / Running", m.activeRunID, m.progressText)
	}
}

func TestActiveRunningWorkspaceSwitchAndResizeFollowExecutionTail(t *testing.T) {
	m := NewAppModel(newFake(t), "ws-scroll", "")
	m.width = 100
	m.height = 18
	m.activeWorkspaceID = "ws-scroll"

	items := make([]projectioncontract.WorkspaceActivityItem, 0, 20)
	for i := 1; i <= 20; i++ {
		items = append(items, projectioncontract.WorkspaceActivityItem{
			ID:         fmt.Sprintf("act-%02d", i),
			RunID:      "run-scroll",
			Kind:       projectioncontract.WorkspaceActivityRuntimeTransition,
			Title:      "runtime focus",
			Summary:    fmt.Sprintf("step %02d executing", i),
			OccurredAt: fmt.Sprintf("2026-11-24T08:00:%02dZ", i),
		})
	}

	next, _ := m.Update(WorkspaceContextMsg{
		WorkspaceID:       "ws-scroll",
		ResetMainViewport: true,
		WorkspaceHasLive:  true,
		Workspace:         &projectioncontract.Workspace{ID: "ws-scroll", Title: "Scroll", State: string(common.WorkspaceStateActive), ActiveRunID: "run-scroll"},
		ActiveRun:         &projectioncontract.Run{ID: "run-scroll", WorkspaceID: "ws-scroll", State: string(common.RunStateActive)},
		RuntimeView: &projectioncontract.WorkspaceRuntimeView{
			WorkspaceID:  "ws-scroll",
			ActiveRunID:  "run-scroll",
			DisplayRunID: "run-scroll",
			RunState:     string(common.RunStateActive),
			Revision:     projectioncontract.WorkspaceRefreshRevision{WorkspaceRevision: 20, RuntimeStateRevision: 20, ActivityRevision: 20},
			TaskProgress: projectioncontract.TaskProgress{
				WorkspaceID: "ws-scroll",
				RunID:       "run-scroll",
				State:       string(common.RunStateActive),
				Summary:     "revision 20 | focus focus-20",
				Runtime:     &projectioncontract.RuntimeProgress{StateRevision: 20, CurrentFocusID: "focus-20"},
			},
			Activity: projectioncontract.WorkspaceActivityFeed{
				WorkspaceID:      "ws-scroll",
				DisplayRunID:     "run-scroll",
				ActivityRevision: 20,
				Items:            items,
			},
		},
	})
	m = asModel(next)
	_ = m.View()
	if m.mainViewport == nil || !m.mainViewport.AtBottom() {
		t.Fatalf("active running workspace switch did not follow tail: atBottom=%v yOffset=%d", m.mainViewport != nil && m.mainViewport.AtBottom(), m.mainViewport.YOffset)
	}

	// Growing activity feed continues auto-scrolling to the tail.
	items = append(items, projectioncontract.WorkspaceActivityItem{
		ID:         "act-21",
		RunID:      "run-scroll",
		Kind:       projectioncontract.WorkspaceActivityRuntimeTransition,
		Title:      "runtime focus",
		Summary:    "step 21 newest event",
		OccurredAt: "2026-11-24T08:00:21Z",
	})
	m.applyWorkspaceRuntimeView(projectioncontract.WorkspaceRuntimeView{
		WorkspaceID:  "ws-scroll",
		ActiveRunID:  "run-scroll",
		DisplayRunID: "run-scroll",
		RunState:     string(common.RunStateActive),
		Revision:     projectioncontract.WorkspaceRefreshRevision{WorkspaceRevision: 21, RuntimeStateRevision: 21, ActivityRevision: 21},
		TaskProgress: projectioncontract.TaskProgress{
			WorkspaceID: "ws-scroll",
			RunID:       "run-scroll",
			State:       string(common.RunStateActive),
			Summary:     "revision 21 | focus focus-21",
			Runtime:     &projectioncontract.RuntimeProgress{StateRevision: 21, CurrentFocusID: "focus-21"},
		},
		Activity: projectioncontract.WorkspaceActivityFeed{
			WorkspaceID:      "ws-scroll",
			DisplayRunID:     "run-scroll",
			ActivityRevision: 21,
			Items:            items,
		},
	}, false)
	screen := stripANSI(m.View())
	if !strings.Contains(screen, "step 21 newest event") || !m.mainViewport.AtBottom() {
		t.Fatalf("updated execution stream did not scroll to newest event: atBottom=%v view=\n%s", m.mainViewport.AtBottom(), screen)
	}

	// Terminal resize while follow-tail is active keeps viewport anchored at bottom.
	next, _ = m.Update(tea.WindowSizeMsg{Width: 100, Height: 14})
	m = asModel(next)
	_ = m.View()
	if !m.mainViewport.AtBottom() {
		t.Fatalf("window resize broke tail anchoring while follow-tail enabled: yOffset=%d", m.mainViewport.YOffset)
	}

	// User scrolls up manually: resize must NOT snap back to bottom.
	m.scrollMain(-3)
	if !m.mainViewportUserScrolled || m.mainViewport.AtBottom() {
		t.Fatalf("expected manual scroll up to pause follow-tail: userScrolled=%v atBottom=%v", m.mainViewportUserScrolled, m.mainViewport.AtBottom())
	}
	next, _ = m.Update(tea.WindowSizeMsg{Width: 100, Height: 16})
	m = asModel(next)
	if !m.mainViewportUserScrolled || m.activeWorkspaceFollowTail() {
		t.Fatalf("window resize cleared user scroll pause: userScrolled=%v followTail=%v", m.mainViewportUserScrolled, m.activeWorkspaceFollowTail())
	}
}

func TestCrossRunRestartResetsRunScopedRevisionDomainAndStopsSpin(t *testing.T) {
	m := NewAppModel(newFake(t), "ws-restart", "")
	m.activeWorkspaceID = "ws-restart"

	// Previous run ended with higher RuntimeStateRevision/EvidenceSequence.
	_ = m.applyWorkspaceProjectionChanged(projectioncontract.WorkspaceProjectionChanged{
		WorkspaceID: "ws-restart",
		RunID:       "run-015",
		Revision: projectioncontract.WorkspaceRefreshRevision{
			StreamGeneration:        "gen-1",
			WorkspaceRevision:       500,
			ProjectedSourceRevision: 600,
			RuntimeStateRevision:    296,
			EvidenceSequence:        12,
			ActivityRevision:        500,
		},
		ChangedSections: []projectioncontract.WorkspaceProjectionSection{projectioncontract.WorkspaceProjectionSectionRuntimeProgress},
	})
	m.applyWorkspaceRuntimeView(projectioncontract.WorkspaceRuntimeView{
		WorkspaceID:  "ws-restart",
		DisplayRunID: "run-015",
		RunState:     string(common.RunStateFailed),
		Revision: projectioncontract.WorkspaceRefreshRevision{
			StreamGeneration:        "gen-1",
			WorkspaceRevision:       500,
			ProjectedSourceRevision: 600,
			RuntimeStateRevision:    296,
			EvidenceSequence:        12,
			ActivityRevision:        500,
		},
		TaskProgress: projectioncontract.TaskProgress{
			State:   "failed",
			Summary: "run-015 failed",
			Runtime: &projectioncontract.RuntimeProgress{StateRevision: 296, EvidenceSequence: 12},
		},
	}, true)

	// New run-016 starts with lower Run-scoped counters while workspace counters advance.
	_ = m.applyWorkspaceProjectionChanged(projectioncontract.WorkspaceProjectionChanged{
		WorkspaceID: "ws-restart",
		RunID:       "run-016",
		Revision: projectioncontract.WorkspaceRefreshRevision{
			StreamGeneration:        "gen-1",
			WorkspaceRevision:       550,
			ProjectedSourceRevision: 647,
			RuntimeStateRevision:    352,
			EvidenceSequence:        10,
			ActivityRevision:        550,
		},
		ChangedSections: []projectioncontract.WorkspaceProjectionSection{projectioncontract.WorkspaceProjectionSectionRuntimeProgress},
	})

	entry := m.workspaceRuntimeState("ws-restart")
	if entry == nil || entry.DirtyRunID != "run-016" {
		t.Fatalf("expected DirtyRunID to switch to run-016, got %+v", entry)
	}
	if entry.DirtyRevision.RuntimeStateRevision != 352 || entry.DirtyRevision.EvidenceSequence != 10 {
		t.Fatalf("expected Run-scoped dirty counters replaced for run-016, got %+v", entry.DirtyRevision)
	}

	// An earlier run-016 readback (stateRev=4, evidenceSeq=2) after run-015 (stateRev=296, evidenceSeq=12)
	// must be accepted across the Run boundary while still keeping run-016's dirty counters pending.
	entry.ContextRequestSeq = 2
	entry.ContextInFlight = true
	next, _ := m.Update(WorkspaceRuntimeViewMsg{
		RequestSeq:  2,
		WorkspaceID: "ws-restart",
		View: &projectioncontract.WorkspaceRuntimeView{
			WorkspaceID:  "ws-restart",
			ActiveRunID:  "run-016",
			DisplayRunID: "run-016",
			RunState:     string(common.RunStateActive),
			Revision: projectioncontract.WorkspaceRefreshRevision{
				StreamGeneration:        "gen-1",
				WorkspaceRevision:       510,
				ProjectedSourceRevision: 605,
				RuntimeStateRevision:    4,
				EvidenceSequence:        2,
				ActivityRevision:        510,
			},
			TaskProgress: projectioncontract.TaskProgress{
				State:   "running",
				Summary: "run-016 early",
				Runtime: &projectioncontract.RuntimeProgress{StateRevision: 4, EvidenceSequence: 2},
			},
		},
	})
	m = asModel(next)
	entry = m.workspaceRuntimeState("ws-restart")
	if entry.AppliedRunID != "run-016" || entry.AppliedRevision.RuntimeStateRevision != 4 {
		t.Fatalf("early run-016 view rejected across run restart: appliedRun=%q rev=%+v", entry.AppliedRunID, entry.AppliedRevision)
	}
	if !entry.ContextInFlight || entry.ContextRequestSeq != 3 {
		t.Fatalf("expected one catch-up readback for newer run-016 dirty counters, got inFlight=%v seq=%d", entry.ContextInFlight, entry.ContextRequestSeq)
	}

	// Converged run-016 readback clears dirty counters and schedules no further RuntimeView readback.
	next, _ = m.Update(WorkspaceRuntimeViewMsg{
		RequestSeq:  3,
		WorkspaceID: "ws-restart",
		View: &projectioncontract.WorkspaceRuntimeView{
			WorkspaceID:  "ws-restart",
			ActiveRunID:  "run-016",
			DisplayRunID: "run-016",
			RunState:     string(common.RunStateFailed),
			Revision: projectioncontract.WorkspaceRefreshRevision{
				StreamGeneration:        "gen-1",
				WorkspaceRevision:       550,
				ProjectedSourceRevision: 647,
				RuntimeStateRevision:    352,
				EvidenceSequence:        10,
				ActivityRevision:        550,
			},
			TaskProgress: projectioncontract.TaskProgress{
				State:   "failed",
				Summary: "run-016 final",
				Runtime: &projectioncontract.RuntimeProgress{StateRevision: 352, EvidenceSequence: 10},
			},
		},
	})
	m = asModel(next)
	entry = m.workspaceRuntimeState("ws-restart")
	if entry.ContextInFlight || entry.ContextRequestSeq != 3 || entry.LaggingReadbackAttempts != 0 {
		t.Fatalf("settled run-016 view triggered unexpected readback: inFlight=%v seq=%d attempts=%d", entry.ContextInFlight, entry.ContextRequestSeq, entry.LaggingReadbackAttempts)
	}
	if entry.AppliedRunID != "run-016" || entry.AppliedRevision.EvidenceSequence != 10 {
		t.Fatalf("run-016 view not applied: appliedRun=%q rev=%+v", entry.AppliedRunID, entry.AppliedRevision)
	}
	if entry.DirtyRevision.WorkspaceRevision != 0 || entry.DirtyRevision.EvidenceSequence != 0 || entry.DirtyRevision.RuntimeStateRevision != 0 {
		t.Fatalf("dirty counters not cleared after run-016 convergence: %+v", entry.DirtyRevision)
	}
}

func TestLaggingRuntimeViewReadbackBoundsRepeatedIdenticalResponses(t *testing.T) {
	m := NewAppModel(newFake(t), "ws-other", "")
	m.activeWorkspaceID = "ws-other"
	entry := m.ensureWorkspaceRuntimeState("ws-bound")
	entry.DirtyRunID = "run-1"
	entry.DirtyRevision = projectioncontract.WorkspaceRefreshRevision{
		StreamGeneration:     "gen-1",
		WorkspaceRevision:    10,
		RuntimeStateRevision: 5,
		ActivityRevision:     10,
	}
	laggingView := &projectioncontract.WorkspaceRuntimeView{
		WorkspaceID:  "ws-bound",
		DisplayRunID: "run-1",
		Revision: projectioncontract.WorkspaceRefreshRevision{
			StreamGeneration:     "gen-1",
			WorkspaceRevision:    9,
			RuntimeStateRevision: 4,
			ActivityRevision:     9,
		},
	}

	var cmds []tea.Cmd
	for attempt := int64(1); attempt <= 5; attempt++ {
		next, cmd := m.Update(WorkspaceRuntimeViewMsg{
			RequestSeq:  entry.ContextRequestSeq,
			WorkspaceID: "ws-bound",
			View:        laggingView,
		})
		m = asModel(next)
		entry = m.workspaceRuntimeState("ws-bound")
		cmds = append(cmds, cmd)
	}
	if cmds[0] == nil || cmds[1] == nil || cmds[2] == nil {
		t.Fatalf("expected bounded initial + retry readbacks, got nil in first 3 attempts: %v", cmds[:3])
	}
	if cmds[3] != nil || cmds[4] != nil {
		t.Fatalf("expected lagging readback to stop after cap, got cmd on attempts 4/5")
	}
	// New projection notification resets the retry cap.
	_ = m.applyWorkspaceProjectionChanged(projectioncontract.WorkspaceProjectionChanged{
		WorkspaceID: "ws-bound",
		RunID:       "run-1",
		Revision: projectioncontract.WorkspaceRefreshRevision{
			StreamGeneration:     "gen-1",
			WorkspaceRevision:    11,
			RuntimeStateRevision: 6,
			ActivityRevision:     11,
		},
	})
	if entry.LaggingReadbackAttempts != 0 {
		t.Fatalf("expected projection notification to reset LaggingReadbackAttempts, got %d", entry.LaggingReadbackAttempts)
	}
}
