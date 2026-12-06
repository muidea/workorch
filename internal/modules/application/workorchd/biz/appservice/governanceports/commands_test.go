package governanceports

import (
	"context"
	"testing"

	magicevent "github.com/muidea/magicCommon/event"
	runevents "github.com/muidea/workorch/internal/modules/blocks/run/pkg/events"
	runmodel "github.com/muidea/workorch/internal/modules/blocks/run/pkg/models"
	governanceevents "github.com/muidea/workorch/internal/modules/kernel/governance/pkg/events"
	governancemodel "github.com/muidea/workorch/internal/modules/kernel/governance/pkg/models"
	workspaceevents "github.com/muidea/workorch/internal/modules/kernel/workspace/pkg/events"
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/workorchdeps"
	"github.com/muidea/workorch/internal/pkg/workorcheventpayload"
	"github.com/muidea/workorch/internal/pkg/workorchprojectioncontract"
)

func mustGovernancePayload(t *testing.T, input map[string]any) workorcheventpayload.Payload {
	t.Helper()
	payload, err := workorcheventpayload.FromMap(input)
	if err != nil {
		t.Fatal(err)
	}
	return payload
}

func TestApprovalsForQueryFiltersOwnerCommandResults(t *testing.T) {
	testHub := newGovernanceMagicTestHub(t)
	hub := testHub.rawHub
	testHub.readView().listApprovalsByRun = func(_ context.Context, workspaceID common.WorkspaceID, runID common.RunID) ([]workorchprojectioncontract.ApprovalRecord, error) {
		if runID != "run-001" {
			t.Fatalf("run = %q, want run-001", runID)
		}
		if workspaceID != "ws-001" {
			t.Fatalf("workspace = %q, want ws-001", workspaceID)
		}
		return approvalRecordsForTest([]*governancemodel.Approval{
			{ID: "approval-001", WorkspaceID: "ws-001", RunID: "run-001"},
			{ID: "approval-other-workspace", WorkspaceID: "ws-other", RunID: "run-001"},
			{ID: "approval-other-run", WorkspaceID: "ws-001", RunID: "run-other"},
		}), nil
	}

	items, err := ApprovalsForQuery(context.Background(), hub, " ws-001 ", " run-001 ")
	if err != nil {
		t.Fatalf("ApprovalsForQuery err = %v", err)
	}
	if len(items) != 1 || items[0].ID != "approval-001" {
		t.Fatalf("ApprovalsForQuery items = %#v, want only approval-001", items)
	}
}

func TestDecisionTicketsForQueryFiltersOwnerCommandResults(t *testing.T) {
	testHub := newGovernanceMagicTestHub(t)
	hub := testHub.rawHub
	testHub.readView().listTicketsByRun = func(_ context.Context, workspaceID common.WorkspaceID, runID common.RunID) ([]workorchprojectioncontract.GovernanceTicketRecord, error) {
		if runID != "run-001" {
			t.Fatalf("run = %q, want run-001", runID)
		}
		if workspaceID != "ws-001" {
			t.Fatalf("workspace = %q, want ws-001", workspaceID)
		}
		return ticketRecordsForTest([]*governancemodel.Ticket{
			{ID: "ticket-001", WorkspaceID: "ws-001", RunID: "run-001"},
			{ID: "ticket-other-workspace", WorkspaceID: "ws-other", RunID: "run-001"},
			{ID: "ticket-other-run", WorkspaceID: "ws-001", RunID: "run-other"},
		}), nil
	}

	items, err := DecisionTicketsForQuery(context.Background(), hub, " ws-001 ", " run-001 ")
	if err != nil {
		t.Fatalf("DecisionTicketsForQuery err = %v", err)
	}
	if len(items) != 1 || items[0].ID != "ticket-001" {
		t.Fatalf("DecisionTicketsForQuery items = %#v, want only ticket-001", items)
	}
}

func TestResolutionForTicketReadsOnlyResolvedTickets(t *testing.T) {
	testHub := newGovernanceMagicTestHub(t)
	hub := testHub.rawHub
	readCount := 0
	testHub.readView().getResolution = func(_ context.Context, _ common.WorkspaceID, ticketID common.TicketID) (workorchprojectioncontract.GovernanceResolutionRecord, error) {
		readCount++
		if ticketID != "ticket-resolved" {
			t.Fatalf("ticket = %v, want ticket-resolved", ticketID)
		}
		return workorchprojectioncontract.GovernanceResolutionRecord{
			ID:       "resolution-001",
			TicketID: "ticket-resolved",
			Type:     "provide_missing_info",
		}, nil
	}

	openResolution, err := ResolutionForTicket(context.Background(), hub, &governancemodel.Ticket{
		ID:    "ticket-open",
		State: common.DecisionTicketStateOpen,
	})
	if err != nil {
		t.Fatalf("open ResolutionForTicket err = %v", err)
	}
	if openResolution != nil || readCount != 0 {
		t.Fatalf("open resolution = %#v readCount = %d, want nil and no owner read", openResolution, readCount)
	}

	resolvedResolution, err := ResolutionForTicket(context.Background(), hub, &governancemodel.Ticket{
		ID:    "ticket-resolved",
		State: common.DecisionTicketStateResolved,
	})
	if err != nil {
		t.Fatalf("resolved ResolutionForTicket err = %v", err)
	}
	if resolvedResolution == nil || resolvedResolution.ID != "resolution-001" || readCount != 1 {
		t.Fatalf("resolved resolution = %#v readCount = %d, want resolution-001 and one owner read", resolvedResolution, readCount)
	}
}

func TestResolveDecisionPublishesContractCommand(t *testing.T) {
	ctx := context.Background()
	testHub := newGovernanceMagicTestHub(t)
	hub := testHub.rawHub
	testHub.subscribeDecision(governanceevents.TopicDecisionCommandEnsureResolved, func(data any) any {
		cmd, ok := data.(governanceevents.EnsureResolvedCommand)
		if !ok {
			t.Fatalf("command payload type = %T, want EnsureResolvedCommand", data)
		}
		if cmd.TicketID != "ticket-contract" || cmd.WorkspaceID != "ws-contract" || cmd.RunID != "run-contract" || cmd.Type != "provide_missing_info" {
			t.Fatalf("command = %+v", cmd)
		}
		if cmd.ResolutionID != "resolution-ws-contract-ticket-contract-provide_missing_info" {
			t.Fatalf("resolutionID = %q, want workspace-scoped id", cmd.ResolutionID)
		}
		if answer, _ := workorcheventpayload.New(cmd.Payload...).String("answer"); answer != "42" {
			t.Fatalf("command payload = %#v", cmd.Payload)
		}
		ticket := &governancemodel.Ticket{ID: cmd.TicketID, WorkspaceID: cmd.WorkspaceID, RunID: cmd.RunID, State: common.DecisionTicketStateResolved}
		resolution := &governancemodel.Resolution{ID: cmd.ResolutionID, TicketID: cmd.TicketID, Type: cmd.Type, Payload: workorcheventpayload.New(cmd.Payload...)}
		return governanceevents.EnsureResolvedResult{Ticket: ticket, Resolution: resolution}
	})

	ticket, resolution, err := ResolveDecision(ctx, hub, &governancemodel.Ticket{
		ID:          "ticket-contract",
		WorkspaceID: "ws-contract",
		RunID:       "run-contract",
		StepID:      "step-contract",
	}, "provide_missing_info", mustGovernancePayload(t, map[string]any{"answer": "42"}))
	if err != nil {
		t.Fatalf("ResolveDecision: %v", err)
	}
	if ticket.ID != "ticket-contract" || resolution.Type != "provide_missing_info" {
		t.Fatalf("ticket/resolution = %+v / %+v", ticket, resolution)
	}
}

func TestResolveDecisionScopesResolutionIDByWorkspace(t *testing.T) {
	ctx := context.Background()
	testHub := newGovernanceMagicTestHub(t)
	hub := testHub.rawHub
	var resolutionIDs []common.ResolutionID
	testHub.subscribeDecision(governanceevents.TopicDecisionCommandEnsureResolved, func(data any) any {
		cmd, ok := data.(governanceevents.EnsureResolvedCommand)
		if !ok {
			t.Fatalf("command payload type = %T, want EnsureResolvedCommand", data)
		}
		resolutionIDs = append(resolutionIDs, cmd.ResolutionID)
		ticket := &governancemodel.Ticket{ID: cmd.TicketID, WorkspaceID: cmd.WorkspaceID, RunID: cmd.RunID, State: common.DecisionTicketStateResolved}
		resolution := &governancemodel.Resolution{ID: cmd.ResolutionID, TicketID: cmd.TicketID, Type: cmd.Type, Payload: workorcheventpayload.New(cmd.Payload...)}
		return governanceevents.EnsureResolvedResult{Ticket: ticket, Resolution: resolution}
	})

	for _, workspaceID := range []common.WorkspaceID{"ws-scope-a", "ws-scope-b"} {
		_, _, err := ResolveDecision(ctx, hub, &governancemodel.Ticket{
			ID:          "ticket-same",
			WorkspaceID: workspaceID,
			RunID:       "run-same",
			StepID:      "run-same/decision",
		}, "replan", mustGovernancePayload(t, map[string]any{"operator": "scope-test"}))
		if err != nil {
			t.Fatalf("ResolveDecision(%s): %v", workspaceID, err)
		}
	}
	if len(resolutionIDs) != 2 {
		t.Fatalf("resolutionIDs = %v, want two IDs", resolutionIDs)
	}
	if resolutionIDs[0] != "resolution-ws-scope-a-ticket-same-replan" || resolutionIDs[1] != "resolution-ws-scope-b-ticket-same-replan" {
		t.Fatalf("resolutionIDs = %v, want workspace-scoped IDs", resolutionIDs)
	}
	if resolutionIDs[0] == resolutionIDs[1] {
		t.Fatalf("resolutionIDs collided: %v", resolutionIDs)
	}
}

func TestResolveApprovalPublishesContractCommand(t *testing.T) {
	ctx := context.Background()
	testHub := newGovernanceMagicTestHub(t)
	hub := testHub.rawHub
	testHub.subscribeApproval(governanceevents.TopicApprovalCommandEnsureApproved, func(data any) approvalTestCommandResult {
		cmd, ok := data.(governanceevents.EnsureApprovedCommand)
		if !ok {
			t.Fatalf("command payload type = %T, want EnsureApprovedCommand", data)
		}
		if cmd.ApprovalID != "approval-contract" || cmd.WorkspaceID != "ws-contract" || cmd.RunID != "run-contract" {
			t.Fatalf("command = %+v", cmd)
		}
		return approvalTestCommandResult{Approval: &governancemodel.Approval{ID: cmd.ApprovalID, WorkspaceID: cmd.WorkspaceID, RunID: cmd.RunID, State: common.ApprovalStateApproved}}
	})

	item, err := ApproveApprovalItem(ctx, hub, &governancemodel.Approval{ID: "approval-contract", WorkspaceID: "ws-contract", RunID: "run-contract"})
	if err != nil {
		t.Fatalf("ApproveApproval: %v", err)
	}
	if item.ID != "approval-contract" || item.State != common.ApprovalStateApproved {
		t.Fatalf("approval = %+v", item)
	}
}

func TestResolveApprovalItemPublishesScopedContractCommand(t *testing.T) {
	ctx := context.Background()
	testHub := newGovernanceMagicTestHub(t)
	hub := testHub.rawHub
	testHub.subscribeApproval(governanceevents.TopicApprovalCommandEnsureApproved, func(data any) approvalTestCommandResult {
		cmd, ok := data.(governanceevents.EnsureApprovedCommand)
		if !ok {
			t.Fatalf("command payload type = %T, want EnsureApprovedCommand", data)
		}
		if cmd.ApprovalID != "approval-scoped-contract" || cmd.WorkspaceID != "ws-scoped-contract" || cmd.RunID != "run-scoped-contract" {
			t.Fatalf("command = %+v, want scoped approval command", cmd)
		}
		return approvalTestCommandResult{
			Approval: &governancemodel.Approval{
				ID:          cmd.ApprovalID,
				WorkspaceID: cmd.WorkspaceID,
				RunID:       cmd.RunID,
				State:       common.ApprovalStateApproved,
			},
		}
	})

	item, err := ApproveApprovalItem(ctx, hub, &governancemodel.Approval{
		ID:          "approval-scoped-contract",
		WorkspaceID: "ws-scoped-contract",
		RunID:       "run-scoped-contract",
		State:       common.ApprovalStatePending,
	})
	if err != nil {
		t.Fatalf("ApproveApprovalItem: %v", err)
	}
	if item.ID != "approval-scoped-contract" || item.WorkspaceID != "ws-scoped-contract" || item.RunID != "run-scoped-contract" || item.State != common.ApprovalStateApproved {
		t.Fatalf("approval = %+v, want scoped approved item", item)
	}
}

type stubGovernanceTestReadView struct {
	workorchprojectioncontract.GovernanceReadView
	getTicket              func(context.Context, common.WorkspaceID, common.TicketID) (workorchprojectioncontract.GovernanceTicketRecord, error)
	listTickets            func(context.Context) ([]workorchprojectioncontract.GovernanceTicketRecord, error)
	listTicketsByRun       func(context.Context, common.WorkspaceID, common.RunID) ([]workorchprojectioncontract.GovernanceTicketRecord, error)
	listTicketsByWorkspace func(context.Context, common.WorkspaceID) ([]workorchprojectioncontract.GovernanceTicketRecord, error)
	getResolution          func(context.Context, common.WorkspaceID, common.TicketID) (workorchprojectioncontract.GovernanceResolutionRecord, error)
	getApproval            func(context.Context, common.WorkspaceID, common.ApprovalID) (workorchprojectioncontract.ApprovalRecord, error)
	listApprovals          func(context.Context) ([]workorchprojectioncontract.ApprovalRecord, error)
	listApprovalsByRun     func(context.Context, common.WorkspaceID, common.RunID) ([]workorchprojectioncontract.ApprovalRecord, error)
	listApprovalsByWS      func(context.Context, common.WorkspaceID) ([]workorchprojectioncontract.ApprovalRecord, error)
}

func (s *stubGovernanceTestReadView) GetTicket(ctx context.Context, workspaceID common.WorkspaceID, ticketID common.TicketID) (workorchprojectioncontract.GovernanceTicketRecord, error) {
	if s.getTicket != nil {
		return s.getTicket(ctx, workspaceID, ticketID)
	}
	return workorchprojectioncontract.GovernanceTicketRecord{}, common.ErrNotFound
}

func (s *stubGovernanceTestReadView) ListTickets(ctx context.Context) ([]workorchprojectioncontract.GovernanceTicketRecord, error) {
	if s.listTickets != nil {
		return s.listTickets(ctx)
	}
	return nil, nil
}

func (s *stubGovernanceTestReadView) ListTicketsByRun(ctx context.Context, workspaceID common.WorkspaceID, runID common.RunID) ([]workorchprojectioncontract.GovernanceTicketRecord, error) {
	if s.listTicketsByRun != nil {
		return s.listTicketsByRun(ctx, workspaceID, runID)
	}
	return nil, nil
}

func (s *stubGovernanceTestReadView) ListTicketsByWorkspace(ctx context.Context, workspaceID common.WorkspaceID) ([]workorchprojectioncontract.GovernanceTicketRecord, error) {
	if s.listTicketsByWorkspace != nil {
		return s.listTicketsByWorkspace(ctx, workspaceID)
	}
	return nil, nil
}

func (s *stubGovernanceTestReadView) GetResolution(ctx context.Context, workspaceID common.WorkspaceID, ticketID common.TicketID) (workorchprojectioncontract.GovernanceResolutionRecord, error) {
	if s.getResolution != nil {
		return s.getResolution(ctx, workspaceID, ticketID)
	}
	return workorchprojectioncontract.GovernanceResolutionRecord{}, common.ErrNotFound
}

func (s *stubGovernanceTestReadView) GetApproval(ctx context.Context, workspaceID common.WorkspaceID, approvalID common.ApprovalID) (workorchprojectioncontract.ApprovalRecord, error) {
	if s.getApproval != nil {
		return s.getApproval(ctx, workspaceID, approvalID)
	}
	var items []workorchprojectioncontract.ApprovalRecord
	var err error
	if workspaceID != "" && s.listApprovalsByWS != nil {
		items, err = s.listApprovalsByWS(ctx, workspaceID)
	} else if s.listApprovals != nil {
		items, err = s.listApprovals(ctx)
	}
	if err != nil {
		return workorchprojectioncontract.ApprovalRecord{}, err
	}
	var match *workorchprojectioncontract.ApprovalRecord
	for i := range items {
		if items[i].ID != approvalID {
			continue
		}
		if match != nil {
			return workorchprojectioncontract.ApprovalRecord{}, common.ErrConflict
		}
		rec := items[i].Clone()
		match = &rec
	}
	if match == nil {
		return workorchprojectioncontract.ApprovalRecord{}, common.ErrNotFound
	}
	return *match, nil
}

func (s *stubGovernanceTestReadView) ListApprovals(ctx context.Context) ([]workorchprojectioncontract.ApprovalRecord, error) {
	if s.listApprovals != nil {
		return s.listApprovals(ctx)
	}
	return nil, nil
}

func (s *stubGovernanceTestReadView) ListApprovalsByRun(ctx context.Context, workspaceID common.WorkspaceID, runID common.RunID) ([]workorchprojectioncontract.ApprovalRecord, error) {
	if s.listApprovalsByRun != nil {
		return s.listApprovalsByRun(ctx, workspaceID, runID)
	}
	return nil, nil
}

func (s *stubGovernanceTestReadView) ListApprovalsByWorkspace(ctx context.Context, workspaceID common.WorkspaceID) ([]workorchprojectioncontract.ApprovalRecord, error) {
	if s.listApprovalsByWS != nil {
		return s.listApprovalsByWS(ctx, workspaceID)
	}
	return nil, nil
}

type governanceMagicTestHub struct {
	t                 *testing.T
	rawHub            magicevent.Hub
	decisionObserver  magicevent.SimpleObserver
	approvalObserver  magicevent.SimpleObserver
	workspaceObserver magicevent.SimpleObserver
	runObserver       magicevent.SimpleObserver
	stubReadView      *stubGovernanceTestReadView
	readViewBound     bool
}

type governanceCanonicalFixture struct {
	WorkspaceID        common.WorkspaceID
	RunID              common.RunID
	RunState           common.RunState
	BlockingTicketID   common.TicketID
	BlockingApprovalID common.ApprovalID
}

// approvalTestCommandResult is intentionally test-local. Production Approval
// topics expose distinct result types; this helper only keeps fixture setup
// compact while converting each topic to its concrete contract below.
type approvalTestCommandResult struct {
	Approval  *governancemodel.Approval
	Approvals []*governancemodel.Approval
}

func newGovernanceMagicTestHub(t *testing.T) *governanceMagicTestHub {
	t.Helper()
	rawHub := magicevent.NewHub(16)
	ret := &governanceMagicTestHub{
		t:                 t,
		rawHub:            rawHub,
		decisionObserver:  magicevent.NewSimpleObserver(governanceevents.CommandDestination, rawHub),
		approvalObserver:  magicevent.NewSimpleObserver(governanceevents.CommandDestination, rawHub),
		workspaceObserver: magicevent.NewSimpleObserver(workspaceevents.CommandDestination, rawHub),
		runObserver:       magicevent.NewSimpleObserver(runevents.CommandDestination, rawHub),
		stubReadView:      &stubGovernanceTestReadView{},
	}
	t.Cleanup(func() {
		workorchdeps.UnregisterGovernanceReadView(rawHub)
		rawHub.Terminate(context.Background())
	})
	return ret
}

func (h *governanceMagicTestHub) readView() *stubGovernanceTestReadView {
	if !h.readViewBound {
		workorchdeps.RegisterGovernanceReadView(h.rawHub, h.stubReadView)
		h.readViewBound = true
	}
	return h.stubReadView
}

func (h *governanceMagicTestHub) subscribeCanonicalGovernance(fixtures ...governanceCanonicalFixture) {
	byWorkspace := make(map[common.WorkspaceID]governanceCanonicalFixture, len(fixtures))
	byRun := make(map[common.RunID]governanceCanonicalFixture, len(fixtures))
	for _, fixture := range fixtures {
		byWorkspace[fixture.WorkspaceID] = fixture
		byRun[fixture.RunID] = fixture
	}
	h.workspaceObserver.Subscribe(workspaceevents.TopicWorkspaceCommandGet, func(ev magicevent.Event, result magicevent.Result) {
		cmd, ok := ev.Data().(workspaceevents.GetWorkspaceCommand)
		if !ok {
			h.t.Fatalf("workspace command payload type = %T, want GetWorkspaceCommand", ev.Data())
		}
		fixture, ok := byWorkspace[cmd.WorkspaceID]
		if !ok {
			h.t.Fatalf("unexpected workspace governance admission read: %q", cmd.WorkspaceID)
		}
		result.Set(workspaceevents.WorkspaceResult{Workspace: &workspaceevents.Workspace{
			ID:          fixture.WorkspaceID,
			ActiveRunID: fixture.RunID,
		}}, nil)
	})
	h.runObserver.Subscribe(runevents.TopicRunCommandGet, func(ev magicevent.Event, result magicevent.Result) {
		cmd, ok := ev.Data().(runevents.GetRunCommand)
		if !ok {
			h.t.Fatalf("run command payload type = %T, want GetRunCommand", ev.Data())
		}
		fixture, ok := byRun[cmd.RunID]
		if !ok || cmd.WorkspaceID != fixture.WorkspaceID {
			h.t.Fatalf("unexpected run governance admission read: workspace=%q run=%q", cmd.WorkspaceID, cmd.RunID)
		}
		result.Set(runevents.GetRunResult{Run: &runmodel.Run{
			ID:                 fixture.RunID,
			WorkspaceID:        fixture.WorkspaceID,
			State:              fixture.RunState,
			BlockingTicketID:   fixture.BlockingTicketID,
			BlockingApprovalID: fixture.BlockingApprovalID,
		}}, nil)
	})
}

func (h *governanceMagicTestHub) subscribeDecision(topic string, handler func(any) any) {
	h.decisionObserver.Subscribe(topic, func(ev magicevent.Event, result magicevent.Result) {
		result.Set(handler(ev.Data()), nil)
	})
	if topic == governanceevents.TopicDecisionCommandGetTicket {
		h.readView().getTicket = func(_ context.Context, workspaceID common.WorkspaceID, ticketID common.TicketID) (workorchprojectioncontract.GovernanceTicketRecord, error) {
			resp := handler(governanceevents.GetTicketCommand{WorkspaceID: workspaceID, TicketID: ticketID})
			got, ok := resp.(governanceevents.GetTicketResult)
			if !ok || got.Ticket == nil {
				return workorchprojectioncontract.GovernanceTicketRecord{}, common.ErrNotFound
			}
			return ticketRecordForTest(got.Ticket), nil
		}
	}
}

func (h *governanceMagicTestHub) subscribeApproval(topic string, handler func(any) approvalTestCommandResult) {
	h.approvalObserver.Subscribe(topic, func(ev magicevent.Event, result magicevent.Result) {
		response := handler(ev.Data())
		switch topic {
		case governanceevents.TopicApprovalCommandEnsureApproved:
			result.Set(governanceevents.EnsureApprovedResult{Approval: response.Approval}, nil)
		case governanceevents.TopicApprovalCommandEnsureRejected:
			result.Set(governanceevents.EnsureRejectedResult{Approval: response.Approval}, nil)
		default:
			panic("unsupported approval test topic: " + topic)
		}
	})
}

func ticketRecordForTest(item *governancemodel.Ticket) workorchprojectioncontract.GovernanceTicketRecord {
	if item == nil {
		return workorchprojectioncontract.GovernanceTicketRecord{}
	}
	var clar *workorchprojectioncontract.DefinitionClarificationRecord
	if item.DefinitionClarification != nil {
		clar = &workorchprojectioncontract.DefinitionClarificationRecord{
			Class:                       string(item.DefinitionClarification.Class),
			SchemaVersion:               item.DefinitionClarification.SchemaVersion,
			OpenBindingHash:             item.DefinitionClarification.OpenBindingHash,
			RequiredActionKind:          item.DefinitionClarification.RequiredActionKind,
			CandidateID:                 item.DefinitionClarification.CandidateID,
			CandidateRevision:           item.DefinitionClarification.CandidateRevision,
			CandidateHash:               item.DefinitionClarification.CandidateHash,
			ViolationOrGapCode:          item.DefinitionClarification.ViolationOrGapCode,
			CanonicalSignatureVersion:   item.DefinitionClarification.CanonicalSignatureVersion,
			CanonicalSignature:          item.DefinitionClarification.CanonicalSignature,
			CanonicalSignatureHash:      item.DefinitionClarification.CanonicalSignatureHash,
			OffendingRefs:               append([]string(nil), item.DefinitionClarification.OffendingRefs...),
			DefinitionRevision:          item.DefinitionClarification.DefinitionRevision,
			StartupInputHash:            item.DefinitionClarification.StartupInputHash,
			AuthoritySnapshotID:         item.DefinitionClarification.AuthoritySnapshotID,
			ClarificationDispatchID:     item.DefinitionClarification.ClarificationDispatchID,
			FocusRef:                    item.DefinitionClarification.FocusRef,
			LogicalRequestID:            item.DefinitionClarification.LogicalRequestID,
			SemanticDocumentHash:        item.DefinitionClarification.SemanticDocumentHash,
			ResolutionID:                item.DefinitionClarification.ResolutionID,
			ResolutionBindingHash:       item.DefinitionClarification.ResolutionBindingHash,
			ResolutionCandidateID:       item.DefinitionClarification.ResolutionCandidateID,
			ResolutionCandidateRevision: item.DefinitionClarification.ResolutionCandidateRevision,
			ResolutionCandidateHash:     item.DefinitionClarification.ResolutionCandidateHash,
			AdmissionResultHash:         item.DefinitionClarification.AdmissionResultHash,
			ReplacementIntentID:         item.DefinitionClarification.ReplacementIntentID,
			ReplacementIntentHash:       item.DefinitionClarification.ReplacementIntentHash,
			SuccessorDefinitionRevision: item.DefinitionClarification.SuccessorDefinitionRevision,
			SuccessorStartupInputHash:   item.DefinitionClarification.SuccessorStartupInputHash,
		}
	}
	return workorchprojectioncontract.GovernanceTicketRecord{
		ID:                      item.ID,
		WorkspaceID:             item.WorkspaceID,
		RunID:                   item.RunID,
		StepID:                  item.StepID,
		Reason:                  item.Reason,
		DecisionKind:            item.DecisionKind,
		Question:                item.Question,
		Context:                 item.Context.Clone(),
		State:                   item.State,
		AutoGovernance:          item.AutoGovernance.Clone(),
		FailureClass:            item.FailureClass,
		FailureSignature:        item.FailureSignature,
		AllowedRecoveryActions:  append([]string(nil), item.AllowedRecoveryActions...),
		DefinitionClarification: clar,
		ResolvedAt:              item.ResolvedAt,
		ResolvedBy:              item.ResolvedBy,
		CreatedAt:               item.CreatedAt,
		UpdatedAt:               item.UpdatedAt,
	}
}

func ticketRecordsForTest(items []*governancemodel.Ticket) []workorchprojectioncontract.GovernanceTicketRecord {
	ret := make([]workorchprojectioncontract.GovernanceTicketRecord, 0, len(items))
	for _, item := range items {
		if item != nil {
			ret = append(ret, ticketRecordForTest(item))
		}
	}
	return ret
}

func approvalRecordForTest(item *governancemodel.Approval) workorchprojectioncontract.ApprovalRecord {
	if item == nil {
		return workorchprojectioncontract.ApprovalRecord{}
	}
	return workorchprojectioncontract.ApprovalRecord{
		ID:                item.ID,
		WorkspaceID:       item.WorkspaceID,
		RunID:             item.RunID,
		StepID:            item.StepID,
		Reason:            item.Reason,
		Action:            item.Action,
		Context:           item.Context.Clone(),
		ResolutionContext: item.ResolutionContext.Clone(),
		State:             item.State,
		AutoGovernance:    item.AutoGovernance.Clone(),
		ResolutionID:      item.ResolutionID,
		ResolvedAt:        item.ResolvedAt,
		ResolvedBy:        item.ResolvedBy,
		CreatedAt:         item.CreatedAt,
		UpdatedAt:         item.UpdatedAt,
	}
}

func approvalRecordsForTest(items []*governancemodel.Approval) []workorchprojectioncontract.ApprovalRecord {
	ret := make([]workorchprojectioncontract.ApprovalRecord, 0, len(items))
	for _, item := range items {
		if item != nil {
			ret = append(ret, approvalRecordForTest(item))
		}
	}
	return ret
}
