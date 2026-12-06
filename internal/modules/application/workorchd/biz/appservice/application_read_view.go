package appservice

import (
	"context"
	"strings"

	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/appmodelcore"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/contextregistrycore"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/readmodelports"
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/workorchdefinitioncontract"
	projectioncontract "github.com/muidea/workorch/internal/pkg/workorchprojectioncontract"
)

type applicationReadView struct {
	dispatcher *CLICommandDispatcher
}

// ReadView returns an in-process detached-clone ApplicationReadView for services/workorch.
func (d *CLICommandDispatcher) ReadView() projectioncontract.ApplicationReadView {
	return applicationReadView{dispatcher: d}
}

func (r applicationReadView) enter(ctx context.Context, workspaceID common.WorkspaceID) (context.Context, func(), error) {
	if r.dispatcher == nil || r.dispatcher.EventHub() == nil || ctx == nil {
		return nil, nil, common.ErrInvalidArgument
	}
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	leave, err := r.dispatcher.lifecycle.Enter()
	if err != nil {
		return nil, nil, err
	}
	scoped := ContextWithCommandHub(ctx, r.dispatcher.EventHub())
	if workspaceID != "" {
		scoped = common.ContextWithRuntimeWorkspaceID(scoped, workspaceID)
	}
	return scoped, leave, nil
}

func (r applicationReadView) GetWorkspace(ctx context.Context, workspaceID common.WorkspaceID) (projectioncontract.Workspace, error) {
	if workspaceID == "" {
		return projectioncontract.Workspace{}, common.ErrInvalidArgument
	}
	ctx, leave, err := r.enter(ctx, workspaceID)
	if err != nil {
		return projectioncontract.Workspace{}, err
	}
	defer leave()
	item, err := ReadWorkspaceWithSession(ctx, r.dispatcher.borrow(), string(workspaceID))
	if err != nil {
		return projectioncontract.Workspace{}, err
	}
	return projectioncontract.CloneWorkspace(appmodelcore.ProjectWorkspace(item)), nil
}

func (r applicationReadView) ListWorkspaces(ctx context.Context) ([]projectioncontract.Workspace, error) {
	ctx, leave, err := r.enter(ctx, "")
	if err != nil {
		return nil, err
	}
	defer leave()
	if r.dispatcher.viewReader == nil {
		return nil, common.ErrInvalidArgument
	}
	items, err := r.dispatcher.viewReader.ListWorkspaceView(ctx)
	if err != nil {
		return nil, err
	}
	return projectioncontract.CloneWorkspaces(appmodelcore.ProjectWorkspaces(items)), nil
}

func (r applicationReadView) GetWorkspaceSnapshot(ctx context.Context, workspaceID common.WorkspaceID) (projectioncontract.WorkspaceSnapshot, error) {
	if workspaceID == "" {
		return projectioncontract.WorkspaceSnapshot{}, common.ErrInvalidArgument
	}
	ctx, leave, err := r.enter(ctx, workspaceID)
	if err != nil {
		return projectioncontract.WorkspaceSnapshot{}, err
	}
	defer leave()
	if r.dispatcher.viewReader == nil {
		return projectioncontract.WorkspaceSnapshot{}, common.ErrInvalidArgument
	}
	item, err := r.dispatcher.viewReader.ReadWorkspaceViewSnapshot(ctx, string(workspaceID))
	if err != nil {
		return projectioncontract.WorkspaceSnapshot{}, err
	}
	item = readmodelports.ProjectWorkspaceSnapshotDetail(item)
	return projectioncontract.CloneWorkspaceSnapshot(readmodelports.WorkspaceSnapshotProjection(item)), nil
}

func (r applicationReadView) ListGoals(ctx context.Context, workspaceID common.WorkspaceID) ([]workorchdefinitioncontract.Goal, error) {
	ctx, leave, err := r.enter(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	defer leave()
	items, err := ListGoalsWithSession(ctx, r.dispatcher.borrow(), string(workspaceID))
	if err != nil {
		return nil, err
	}
	return workorchdefinitioncontract.CloneGoals(items), nil
}

func (r applicationReadView) GetGoal(ctx context.Context, workspaceID common.WorkspaceID, goalID common.GoalID) (workorchdefinitioncontract.Goal, error) {
	ctx, leave, err := r.enter(ctx, workspaceID)
	if err != nil {
		return workorchdefinitioncontract.Goal{}, err
	}
	defer leave()
	item, err := ReadGoalWithSession(ctx, r.dispatcher.borrow(), string(workspaceID), string(goalID))
	if err != nil {
		return workorchdefinitioncontract.Goal{}, err
	}
	return item.Clone(), nil
}

func (r applicationReadView) ListDoDs(ctx context.Context, workspaceID common.WorkspaceID) ([]workorchdefinitioncontract.DoD, error) {
	ctx, leave, err := r.enter(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	defer leave()
	items, err := ListDoDsWithSession(ctx, r.dispatcher.borrow(), string(workspaceID))
	if err != nil {
		return nil, err
	}
	return workorchdefinitioncontract.CloneDoDs(items), nil
}

func (r applicationReadView) GetDoD(ctx context.Context, workspaceID common.WorkspaceID, dodID common.DoDID) (workorchdefinitioncontract.DoD, error) {
	ctx, leave, err := r.enter(ctx, workspaceID)
	if err != nil {
		return workorchdefinitioncontract.DoD{}, err
	}
	defer leave()
	item, err := ReadDoDWithSession(ctx, r.dispatcher.borrow(), string(workspaceID), string(dodID))
	if err != nil {
		return workorchdefinitioncontract.DoD{}, err
	}
	return workorchdefinitioncontract.CloneDoD(item), nil
}

func (r applicationReadView) GetRun(ctx context.Context, workspaceID common.WorkspaceID, runID common.RunID) (projectioncontract.Run, error) {
	ctx, leave, err := r.enter(ctx, workspaceID)
	if err != nil {
		return projectioncontract.Run{}, err
	}
	defer leave()
	item, err := ReadRunWithSession(ctx, r.dispatcher.borrow(), string(runID))
	if err != nil {
		return projectioncontract.Run{}, err
	}
	return projectioncontract.CloneRun(appmodelcore.ProjectRun(item)), nil
}

func (r applicationReadView) ListRuns(ctx context.Context, workspaceID common.WorkspaceID) ([]projectioncontract.Run, error) {
	ctx, leave, err := r.enter(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	defer leave()
	items, err := ListRunsWithSession(ctx, r.dispatcher.borrow(), string(workspaceID))
	if err != nil {
		return nil, err
	}
	return projectioncontract.CloneRuns(appmodelcore.ProjectRuns(items)), nil
}

func (r applicationReadView) GetRunStatus(ctx context.Context, workspaceID common.WorkspaceID, runID common.RunID) (projectioncontract.RunStatus, error) {
	ctx, leave, err := r.enter(ctx, workspaceID)
	if err != nil {
		return projectioncontract.RunStatus{}, err
	}
	defer leave()
	item, err := ReadRunStatusWithSession(ctx, r.dispatcher.borrow(), string(runID))
	if err != nil {
		return projectioncontract.RunStatus{}, err
	}
	return projectioncontract.CloneRunStatus(item), nil
}

func (r applicationReadView) ListDecisions(ctx context.Context, workspaceID common.WorkspaceID) ([]projectioncontract.Decision, error) {
	ctx, leave, err := r.enter(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	defer leave()
	items, err := ListDecisionsWithSession(ctx, r.dispatcher.borrow(), string(workspaceID), "")
	if err != nil {
		return nil, err
	}
	return projectioncontract.CloneDecisions(items), nil
}

func (r applicationReadView) GetDecision(ctx context.Context, workspaceID common.WorkspaceID, ticketID common.TicketID) (projectioncontract.Decision, error) {
	if strings.TrimSpace(string(workspaceID)) == "" {
		return projectioncontract.Decision{}, common.ErrInvalidArgument
	}
	ctx, leave, err := r.enter(ctx, workspaceID)
	if err != nil {
		return projectioncontract.Decision{}, err
	}
	defer leave()
	item, err := ReadDecisionWithSession(ctx, r.dispatcher.borrow(), string(ticketID))
	if err != nil {
		return projectioncontract.Decision{}, err
	}
	return projectioncontract.CloneDecision(item), nil
}

func (r applicationReadView) ListApprovals(ctx context.Context, workspaceID common.WorkspaceID) ([]projectioncontract.Approval, error) {
	ctx, leave, err := r.enter(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	defer leave()
	items, err := ListApprovalsWithSession(ctx, r.dispatcher.borrow(), string(workspaceID), "")
	if err != nil {
		return nil, err
	}
	return projectioncontract.CloneApprovals(items), nil
}

func (r applicationReadView) GetApproval(ctx context.Context, workspaceID common.WorkspaceID, approvalID common.ApprovalID) (projectioncontract.Approval, error) {
	if strings.TrimSpace(string(workspaceID)) == "" {
		return projectioncontract.Approval{}, common.ErrInvalidArgument
	}
	ctx, leave, err := r.enter(ctx, workspaceID)
	if err != nil {
		return projectioncontract.Approval{}, err
	}
	defer leave()
	item, err := ReadApprovalWithSession(ctx, r.dispatcher.borrow(), string(approvalID))
	if err != nil {
		return projectioncontract.Approval{}, err
	}
	return projectioncontract.CloneApproval(item), nil
}

func (r applicationReadView) GetSoul(ctx context.Context, soulID common.SoulID) (workorchdefinitioncontract.Soul, error) {
	ctx, leave, err := r.enter(ctx, "")
	if err != nil {
		return workorchdefinitioncontract.Soul{}, err
	}
	defer leave()
	item, err := ReadSoulWithSession(ctx, r.dispatcher.borrow(), string(soulID))
	if err != nil {
		return workorchdefinitioncontract.Soul{}, err
	}
	return item.Clone(), nil
}

func (r applicationReadView) ListSouls(ctx context.Context) ([]workorchdefinitioncontract.Soul, error) {
	ctx, leave, err := r.enter(ctx, "")
	if err != nil {
		return nil, err
	}
	defer leave()
	items, err := ListSoulsWithSession(ctx, r.dispatcher.borrow())
	if err != nil {
		return nil, err
	}
	return cloneDefinitionSlice(items, func(item workorchdefinitioncontract.Soul) workorchdefinitioncontract.Soul { return item.Clone() }), nil
}

func (r applicationReadView) GetSkill(ctx context.Context, skillID common.SkillID) (workorchdefinitioncontract.Skill, error) {
	ctx, leave, err := r.enter(ctx, "")
	if err != nil {
		return workorchdefinitioncontract.Skill{}, err
	}
	defer leave()
	item, err := ReadSkillWithSession(ctx, r.dispatcher.borrow(), string(skillID))
	if err != nil {
		return workorchdefinitioncontract.Skill{}, err
	}
	return item.Clone(), nil
}

func (r applicationReadView) ListSkills(ctx context.Context) ([]workorchdefinitioncontract.Skill, error) {
	ctx, leave, err := r.enter(ctx, "")
	if err != nil {
		return nil, err
	}
	defer leave()
	items, err := ListSkillsWithSession(ctx, r.dispatcher.borrow())
	if err != nil {
		return nil, err
	}
	return cloneDefinitionSlice(items, func(item workorchdefinitioncontract.Skill) workorchdefinitioncontract.Skill { return item.Clone() }), nil
}

func (r applicationReadView) GetMCPServer(ctx context.Context, serverID common.MCPServerID) (workorchdefinitioncontract.MCPServer, error) {
	ctx, leave, err := r.enter(ctx, "")
	if err != nil {
		return workorchdefinitioncontract.MCPServer{}, err
	}
	defer leave()
	item, err := ReadMCPServerWithSession(ctx, r.dispatcher.borrow(), string(serverID))
	if err != nil {
		return workorchdefinitioncontract.MCPServer{}, err
	}
	return item.Clone(), nil
}

func (r applicationReadView) ListMCPServers(ctx context.Context) ([]workorchdefinitioncontract.MCPServer, error) {
	ctx, leave, err := r.enter(ctx, "")
	if err != nil {
		return nil, err
	}
	defer leave()
	items, err := ListMCPServersWithSession(ctx, r.dispatcher.borrow())
	if err != nil {
		return nil, err
	}
	return cloneDefinitionSlice(items, func(item workorchdefinitioncontract.MCPServer) workorchdefinitioncontract.MCPServer {
		return item.Clone()
	}), nil
}

func (r applicationReadView) ListMCPCapabilities(ctx context.Context) ([]workorchdefinitioncontract.MCPCapability, error) {
	ctx, leave, err := r.enter(ctx, "")
	if err != nil {
		return nil, err
	}
	defer leave()
	items, err := ListMCPCapabilitiesWithSession(ctx, r.dispatcher.borrow(), contextregistrycore.MCPCapabilityQuery{})
	if err != nil {
		return nil, err
	}
	return cloneDefinitionSlice(items, func(item workorchdefinitioncontract.MCPCapability) workorchdefinitioncontract.MCPCapability {
		return item.Clone()
	}), nil
}

func (r applicationReadView) GetMemory(ctx context.Context, workspaceID common.WorkspaceID, memoryID common.MemoryID) (workorchdefinitioncontract.MemoryItem, error) {
	ctx, leave, err := r.enter(ctx, workspaceID)
	if err != nil {
		return workorchdefinitioncontract.MemoryItem{}, err
	}
	defer leave()
	item, err := ReadMemoryItemWithSession(ctx, r.dispatcher.borrow(), string(memoryID))
	if err != nil {
		return workorchdefinitioncontract.MemoryItem{}, err
	}
	return item.Clone(), nil
}

func (r applicationReadView) ListMemories(ctx context.Context, workspaceID common.WorkspaceID) ([]workorchdefinitioncontract.MemoryItem, error) {
	ctx, leave, err := r.enter(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	defer leave()
	items, err := SearchMemoryWithSession(ctx, r.dispatcher.borrow(), projectioncontract.MemorySearchQuery{WorkspaceID: workspaceID})
	if err != nil {
		return nil, err
	}
	return cloneDefinitionSlice(items, func(item workorchdefinitioncontract.MemoryItem) workorchdefinitioncontract.MemoryItem {
		return item.Clone()
	}), nil
}

func (r applicationReadView) SearchMemories(ctx context.Context, query projectioncontract.MemorySearchQuery) ([]workorchdefinitioncontract.MemoryItem, error) {
	normalized := query.Normalized()
	if normalized.WorkspaceID == "" {
		return nil, common.ErrInvalidArgument
	}
	ctx, leave, err := r.enter(ctx, normalized.WorkspaceID)
	if err != nil {
		return nil, err
	}
	defer leave()
	items, err := SearchMemoryWithSession(ctx, r.dispatcher.borrow(), normalized)
	if err != nil {
		return nil, err
	}
	return cloneDefinitionSlice(items, func(item workorchdefinitioncontract.MemoryItem) workorchdefinitioncontract.MemoryItem {
		return item.Clone()
	}), nil
}

func (r applicationReadView) GetTemplate(ctx context.Context, templateID string) (workorchdefinitioncontract.WorkspaceTemplate, error) {
	ctx, leave, err := r.enter(ctx, "")
	if err != nil {
		return workorchdefinitioncontract.WorkspaceTemplate{}, err
	}
	defer leave()
	item, err := ReadWorkspaceTemplateWithSession(ctx, r.dispatcher.borrow(), templateID)
	if err != nil {
		return workorchdefinitioncontract.WorkspaceTemplate{}, err
	}
	return item.Clone(), nil
}

func (r applicationReadView) ListTemplates(ctx context.Context) ([]workorchdefinitioncontract.WorkspaceTemplate, error) {
	ctx, leave, err := r.enter(ctx, "")
	if err != nil {
		return nil, err
	}
	defer leave()
	items, err := ListWorkspaceTemplatesWithSession(ctx, r.dispatcher.borrow())
	if err != nil {
		return nil, err
	}
	return cloneDefinitionSlice(items, func(item workorchdefinitioncontract.WorkspaceTemplate) workorchdefinitioncontract.WorkspaceTemplate {
		return item.Clone()
	}), nil
}

func (r applicationReadView) GetConfiguration(ctx context.Context) (projectioncontract.ServiceConfiguration, error) {
	ctx, leave, err := r.enter(ctx, "")
	if err != nil {
		return projectioncontract.ServiceConfiguration{}, err
	}
	defer leave()
	item, err := ReadServiceConfigurationWithCatalog(ctx, r.dispatcher.EventHub())
	if err != nil {
		return projectioncontract.ServiceConfiguration{}, err
	}
	return item.Clone(), nil
}

func cloneDefinitionSlice[T any](items []T, cloneFn func(T) T) []T {
	if items == nil {
		return nil
	}
	ret := make([]T, 0, len(items))
	for _, item := range items {
		ret = append(ret, cloneFn(item))
	}
	return ret
}
