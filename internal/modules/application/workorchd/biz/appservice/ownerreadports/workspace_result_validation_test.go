package ownerreadports

import (
	"context"
	"errors"
	"testing"

	magicevent "github.com/muidea/magicCommon/event"
	workspaceevents "github.com/muidea/workorch/internal/modules/kernel/workspace/pkg/events"
	workspacemodel "github.com/muidea/workorch/internal/modules/kernel/workspace/pkg/models"
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/workorchdeps"
	"github.com/muidea/workorch/internal/pkg/workorchprojectioncontract"
)

type stubValidationWorkspaceReadView struct {
	workorchprojectioncontract.WorkspaceReadView
	listWorkspaces func(context.Context, bool) ([]workorchprojectioncontract.WorkspaceRecord, error)
	listGoals      func(context.Context, common.WorkspaceID) ([]workorchprojectioncontract.GoalRecord, error)
	listDoDs       func(context.Context, common.WorkspaceID) ([]workorchprojectioncontract.DoDRecord, error)
	getTemplate    func(context.Context, string) (workorchprojectioncontract.WorkspaceTemplateRecord, error)
	listTemplates  func(context.Context) ([]workorchprojectioncontract.WorkspaceTemplateRecord, error)
}

func (s stubValidationWorkspaceReadView) ListWorkspaces(ctx context.Context, identityOnly bool) ([]workorchprojectioncontract.WorkspaceRecord, error) {
	return s.listWorkspaces(ctx, identityOnly)
}

func (s stubValidationWorkspaceReadView) ListGoalsByWorkspace(ctx context.Context, workspaceID common.WorkspaceID) ([]workorchprojectioncontract.GoalRecord, error) {
	return s.listGoals(ctx, workspaceID)
}

func (s stubValidationWorkspaceReadView) ListDoDsByWorkspace(ctx context.Context, workspaceID common.WorkspaceID) ([]workorchprojectioncontract.DoDRecord, error) {
	return s.listDoDs(ctx, workspaceID)
}

func (s stubValidationWorkspaceReadView) GetTemplate(ctx context.Context, templateID string) (workorchprojectioncontract.WorkspaceTemplateRecord, error) {
	return s.getTemplate(ctx, templateID)
}

func (s stubValidationWorkspaceReadView) ListTemplates(ctx context.Context) ([]workorchprojectioncontract.WorkspaceTemplateRecord, error) {
	return s.listTemplates(ctx)
}

func TestWorkspaceOwnerReadPortsRejectMismatchedResultIdentityAndScope(t *testing.T) {
	workspaceID := common.WorkspaceID("ws-owner-read-contract")
	ctx := common.ContextWithRuntimeWorkspaceID(context.Background(), workspaceID)
	topicTests := []struct {
		name     string
		topic    string
		response any
		call     func(context.Context, magicevent.Hub) error
	}{
		{
			name:     "workspace identity",
			topic:    workspaceevents.TopicWorkspaceCommandGet,
			response: workspaceevents.WorkspaceResult{Workspace: &workspaceevents.Workspace{ID: "ws-foreign"}},
			call: func(ctx context.Context, hub magicevent.Hub) error {
				_, err := ReadWorkspaceByOwnerCommand(ctx, hub, workspaceID)
				return err
			},
		},
		{
			name:     "goal scope",
			topic:    workspaceevents.TopicWorkspaceCommandGetGoal,
			response: workspaceevents.GoalResult{Goal: &workspacemodel.Goal{ID: "goal-contract", WorkspaceID: "ws-foreign"}},
			call: func(ctx context.Context, hub magicevent.Hub) error {
				_, err := ReadGoalByOwnerCommand(ctx, hub, "goal-contract")
				return err
			},
		},
		{
			name:     "dod identity",
			topic:    workspaceevents.TopicWorkspaceCommandGetDoD,
			response: workspaceevents.DoDResult{DoD: &workspacemodel.DoD{ID: "dod-foreign", WorkspaceID: workspaceID}},
			call: func(ctx context.Context, hub magicevent.Hub) error {
				_, err := ReadDoDByOwnerCommand(ctx, hub, "dod-contract")
				return err
			},
		},
	}

	for _, test := range topicTests {
		t.Run(test.name, func(t *testing.T) {
			hub := magicevent.NewHub(16)
			t.Cleanup(func() { hub.Terminate(context.Background()) })
			observer := magicevent.NewSimpleObserver(workspaceevents.CommandDestination, hub)
			if err := observer.Subscribe(test.topic, func(_ magicevent.Event, result magicevent.Result) {
				result.Set(test.response, nil)
			}); err != nil {
				t.Fatalf("subscribe %s: %v", test.topic, err)
			}
			t.Cleanup(func() { observer.Unsubscribe(test.topic) })
			if err := test.call(ctx, hub); !errors.Is(err, common.ErrConflict) {
				t.Fatalf("err = %v, want ErrConflict", err)
			}
		})
	}

	viewTests := []struct {
		name string
		view workorchprojectioncontract.WorkspaceReadView
		call func(context.Context, magicevent.Hub) error
	}{
		{
			name: "workspace list duplicate",
			view: stubValidationWorkspaceReadView{
				listWorkspaces: func(context.Context, bool) ([]workorchprojectioncontract.WorkspaceRecord, error) {
					return []workorchprojectioncontract.WorkspaceRecord{{ID: workspaceID}, {ID: workspaceID}}, nil
				},
			},
			call: func(ctx context.Context, hub magicevent.Hub) error {
				_, err := ListWorkspacesByOwnerCommand(ctx, hub)
				return err
			},
		},
		{
			name: "goal list scope",
			view: stubValidationWorkspaceReadView{
				listGoals: func(context.Context, common.WorkspaceID) ([]workorchprojectioncontract.GoalRecord, error) {
					return []workorchprojectioncontract.GoalRecord{{ID: "goal-contract", WorkspaceID: "ws-foreign"}}, nil
				},
			},
			call: func(ctx context.Context, hub magicevent.Hub) error {
				_, err := ListGoalsByWorkspaceOwnerCommand(ctx, hub, workspaceID)
				return err
			},
		},
		{
			name: "dod list duplicate",
			view: stubValidationWorkspaceReadView{
				listDoDs: func(context.Context, common.WorkspaceID) ([]workorchprojectioncontract.DoDRecord, error) {
					return []workorchprojectioncontract.DoDRecord{{ID: "dod-contract", WorkspaceID: workspaceID}, {ID: "dod-contract", WorkspaceID: workspaceID}}, nil
				},
			},
			call: func(ctx context.Context, hub magicevent.Hub) error {
				_, err := ListDoDsByWorkspaceOwnerCommand(ctx, hub, workspaceID)
				return err
			},
		},
		{
			name: "template identity",
			view: stubValidationWorkspaceReadView{
				getTemplate: func(context.Context, string) (workorchprojectioncontract.WorkspaceTemplateRecord, error) {
					return workorchprojectioncontract.WorkspaceTemplateRecord{ID: "template-foreign"}, nil
				},
			},
			call: func(ctx context.Context, hub magicevent.Hub) error {
				_, err := ReadWorkspaceTemplateByOwnerCommand(ctx, hub, "template-contract")
				return err
			},
		},
		{
			name: "template list duplicate",
			view: stubValidationWorkspaceReadView{
				listTemplates: func(context.Context) ([]workorchprojectioncontract.WorkspaceTemplateRecord, error) {
					return []workorchprojectioncontract.WorkspaceTemplateRecord{{ID: "template-contract"}, {ID: "template-contract"}}, nil
				},
			},
			call: func(ctx context.Context, hub magicevent.Hub) error {
				_, err := ListWorkspaceTemplatesByOwnerCommand(ctx, hub)
				return err
			},
		},
	}

	for _, test := range viewTests {
		t.Run(test.name, func(t *testing.T) {
			hub := magicevent.NewHub(16)
			t.Cleanup(func() { hub.Terminate(context.Background()) })
			workorchdeps.RegisterWorkspaceReadView(hub, test.view)
			t.Cleanup(func() { workorchdeps.UnregisterWorkspaceReadView(hub) })
			if err := test.call(ctx, hub); !errors.Is(err, common.ErrConflict) {
				t.Fatalf("err = %v, want ErrConflict", err)
			}
		})
	}
}
