package appservice

import (
	magicevent "github.com/muidea/magicCommon/event"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/appmodelcore"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/readmodelports"
	workorchdeventmapping "github.com/muidea/workorch/internal/modules/application/workorchd/pkg/eventmapping"
	workorchdevents "github.com/muidea/workorch/internal/modules/application/workorchd/pkg/events"
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/workorchdefinitioncontract"
	port "github.com/muidea/workorch/internal/pkg/workorchport"
	projectioncontract "github.com/muidea/workorch/internal/pkg/workorchprojectioncontract"
)

// source: cli_typed_configuration.go

func (d *CLICommandDispatcher) handleTypedCLIConfiguration(event magicevent.Event, result magicevent.Result) {
	switch event.Data().(type) {
	case workorchdevents.CLIConfigurationRefreshChatModelsCommand:
		if _, err := RefreshLLMModelCatalog(event.Context(), d.EventHub()); setTypedCLIError(result, err) {
			return
		}
		item, err := ReadServiceConfigurationWithCatalog(event.Context(), d.EventHub())
		if setTypedCLIError(result, err) {
			return
		}
		result.Set(workorchdevents.CLIConfigurationRefreshChatModelsResult{Configuration: port.ServiceConfigFromConfiguration(item)}, nil)
	default:
		setInvalidTypedCLICommand(result)
	}
}

// source: cli_typed_context_registry.go

func (d *CLICommandDispatcher) handleTypedCLIContextRegistry(event magicevent.Event, result magicevent.Result) {
	ctx := ContextWithCommandHub(event.Context(), d.EventHub())
	switch command := event.Data().(type) {
	case workorchdevents.CLISoulCreateCommand:
		item, err := CreateSoulWithSession(ctx, d.borrow(), command.Soul)
		if setTypedCLIError(result, err) {
			return
		}
		result.Set(workorchdevents.CLISoulCreateResult{Soul: item}, nil)
	case workorchdevents.CLISoulUpdateCommand:
		item, err := UpdateSoulWithSession(ctx, d.borrow(), string(command.SoulID), command.Soul)
		if setTypedCLIError(result, err) {
			return
		}
		result.Set(workorchdevents.CLISoulUpdateResult{Soul: item}, nil)
	case workorchdevents.CLISoulDeleteCommand:
		err := DeleteSoulWithSession(ctx, d.borrow(), string(command.SoulID))
		if setTypedCLIError(result, err) {
			return
		}
		result.Set(workorchdevents.CLISoulDeleteResult{Deleted: true}, nil)
	case workorchdevents.CLISkillCreateCommand:
		item, err := CreateSkillWithSession(ctx, d.borrow(), command.Skill)
		if setTypedCLIError(result, err) {
			return
		}
		result.Set(workorchdevents.CLISkillCreateResult{Skill: item}, nil)
	case workorchdevents.CLIMCPServerCreateCommand:
		mutation, err := workorchdeventmapping.MCPServerMutation(command.Server)
		if setTypedCLIError(result, err) {
			return
		}
		item, err := CreateMCPServerWithSession(ctx, d.borrow(), mutation)
		if setTypedCLIError(result, err) {
			return
		}
		result.Set(workorchdevents.CLIMCPServerCreateResult{Server: workorchdeventmapping.MCPServerDTO(item)}, nil)
	case workorchdevents.CLIMCPServerUpdateCommand:
		mutation, err := workorchdeventmapping.MCPServerMutation(command.Server)
		if setTypedCLIError(result, err) {
			return
		}
		item, err := UpdateMCPServerWithSession(ctx, d.borrow(), string(command.ServerID), mutation)
		if setTypedCLIError(result, err) {
			return
		}
		result.Set(workorchdevents.CLIMCPServerUpdateResult{Server: workorchdeventmapping.MCPServerDTO(item)}, nil)
	default:
		setInvalidTypedCLICommand(result)
	}
}

// source: cli_typed_governance.go

func (d *CLICommandDispatcher) handleTypedCLIGovernance(event magicevent.Event, result magicevent.Result) {
	ctx := ContextWithCommandHub(event.Context(), d.EventHub())
	switch command := event.Data().(type) {
	case workorchdevents.CLIDecisionResolveCommand:
		ctx = common.ContextWithRuntimeWorkspaceID(ctx, command.Request.WorkspaceID)
		item, err := ResolveDecisionWithSession(ctx, d.borrow(), string(command.Request.TicketID), appmodelcore.ResolveDecisionCommand{ResolutionType: command.Request.ResolutionType, ResolutionPayload: command.Request.Payload.Clone()})
		if setTypedCLIError(result, err) {
			return
		}
		result.Set(workorchdevents.CLIDecisionResolveResult{Decision: projectioncontract.CloneDecision(item)}, nil)
	case workorchdevents.CLIDecisionBatchResolveCommand:
		ctx = common.ContextWithRuntimeWorkspaceID(ctx, command.WorkspaceID)
		ids := make([]string, 0, len(command.TicketIDs))
		for _, id := range command.TicketIDs {
			ids = append(ids, string(id))
		}
		items, err := BatchResolveDecisionsWithSession(ctx, d.borrow(), appmodelcore.BatchResolveDecisionCommand{TicketIDs: ids, ResolutionType: command.ResolutionType, ResolutionPayload: command.Payload.Clone()})
		if setTypedCLIError(result, err) {
			return
		}
		result.Set(workorchdevents.CLIDecisionBatchResolveResult{Decisions: projectioncontract.CloneDecisions(items)}, nil)
	case workorchdevents.CLIApprovalApproveCommand:
		ctx = common.ContextWithRuntimeWorkspaceID(ctx, command.WorkspaceID)
		item, err := ResolveApprovalWithSession(ctx, d.borrow(), string(command.ApprovalID), appmodelcore.ResolveApprovalCommand{Action: "approve", Payload: command.Payload.Clone()})
		if setTypedCLIError(result, err) {
			return
		}
		result.Set(workorchdevents.CLIApprovalApproveResult{Approval: projectioncontract.CloneApproval(item)}, nil)
	case workorchdevents.CLIApprovalRejectCommand:
		ctx = common.ContextWithRuntimeWorkspaceID(ctx, command.WorkspaceID)
		item, err := ResolveApprovalWithSession(ctx, d.borrow(), string(command.ApprovalID), appmodelcore.ResolveApprovalCommand{Action: "reject", Payload: command.Payload.Clone()})
		if setTypedCLIError(result, err) {
			return
		}
		result.Set(workorchdevents.CLIApprovalRejectResult{Approval: projectioncontract.CloneApproval(item)}, nil)
	case workorchdevents.CLIApprovalBatchResolveCommand:
		ctx = common.ContextWithRuntimeWorkspaceID(ctx, command.WorkspaceID)
		ids := make([]string, 0, len(command.ApprovalIDs))
		for _, id := range command.ApprovalIDs {
			ids = append(ids, string(id))
		}
		items, err := BatchResolveApprovalsWithSession(ctx, d.borrow(), appmodelcore.BatchResolveApprovalCommand{ApprovalIDs: ids, Action: command.Action, Payload: command.Payload.Clone()})
		if setTypedCLIError(result, err) {
			return
		}
		result.Set(workorchdevents.CLIApprovalBatchResolveResult{Approvals: projectioncontract.CloneApprovals(items)}, nil)
	default:
		setInvalidTypedCLICommand(result)
	}
}

// source: cli_typed_memory.go

func (d *CLICommandDispatcher) handleTypedCLIMemory(event magicevent.Event, result magicevent.Result) {
	ctx := ContextWithCommandHub(event.Context(), d.EventHub())
	switch command := event.Data().(type) {
	case workorchdevents.CLIMemoryCreateCommand:
		item, err := CreateMemoryItemWithSession(ctx, d.borrow(), string(command.WorkspaceID), command.Memory)
		if setTypedCLIError(result, err) {
			return
		}
		result.Set(workorchdevents.CLIMemoryCreateResult{Memory: item}, nil)
	case workorchdevents.CLIMemoryUpdateCommand:
		ctx = common.ContextWithRuntimeWorkspaceID(ctx, command.WorkspaceID)
		item, err := UpdateMemoryItemWithSession(ctx, d.borrow(), string(command.MemoryID), command.Memory)
		if setTypedCLIError(result, err) {
			return
		}
		result.Set(workorchdevents.CLIMemoryUpdateResult{Memory: item}, nil)
	case workorchdevents.CLIMemoryDeleteCommand:
		ctx = common.ContextWithRuntimeWorkspaceID(ctx, command.WorkspaceID)
		err := DeleteMemoryItemWithSession(ctx, d.borrow(), string(command.MemoryID))
		if setTypedCLIError(result, err) {
			return
		}
		result.Set(workorchdevents.CLIMemoryDeleteResult{Deleted: true}, nil)
	default:
		setInvalidTypedCLICommand(result)
	}
}

// source: cli_typed_template.go

func (d *CLICommandDispatcher) handleTypedCLITemplate(event magicevent.Event, result magicevent.Result) {
	ctx := ContextWithCommandHub(event.Context(), d.EventHub())
	switch command := event.Data().(type) {
	case workorchdevents.CLITemplateCreateCommand:
		template, mapErr := cliWorkspaceTemplate(command.Template)
		if setTypedCLIError(result, mapErr) {
			return
		}
		item, err := CreateWorkspaceTemplateWithSession(ctx, d.borrow(), template)
		if setTypedCLIError(result, err) {
			return
		}
		dto, err := workorchdeventmapping.TemplateDTO(item)
		if setTypedCLIError(result, err) {
			return
		}
		result.Set(workorchdevents.CLITemplateCreateResult{Template: dto}, nil)
	case workorchdevents.CLITemplateUpdateCommand:
		template, mapErr := cliWorkspaceTemplate(command.Template)
		if setTypedCLIError(result, mapErr) {
			return
		}
		item, err := UpdateWorkspaceTemplateWithSession(ctx, d.borrow(), command.TemplateID, template)
		if setTypedCLIError(result, err) {
			return
		}
		dto, err := workorchdeventmapping.TemplateDTO(item)
		if setTypedCLIError(result, err) {
			return
		}
		result.Set(workorchdevents.CLITemplateUpdateResult{Template: dto}, nil)
	case workorchdevents.CLITemplateDeleteCommand:
		err := DeleteWorkspaceTemplateWithSession(ctx, d.borrow(), command.TemplateID)
		if setTypedCLIError(result, err) {
			return
		}
		result.Set(workorchdevents.CLITemplateDeleteResult{Deleted: true}, nil)
	default:
		setInvalidTypedCLICommand(result)
	}
}

func cliWorkspaceTemplate(template workorchdevents.CLITemplateInfo) (workorchdefinitioncontract.WorkspaceTemplate, error) {
	return workorchdeventmapping.TemplateManagement(template)
}

// source: cli_typed_workspace.go

func (d *CLICommandDispatcher) handleTypedCLIWorkspace(event magicevent.Event, result magicevent.Result) {
	ctx := ContextWithCommandHub(event.Context(), d.EventHub())
	switch command := event.Data().(type) {
	case workorchdevents.CLIWorkspaceCreateCommand:
		setRetiredDefinitionWrite(result)
	case workorchdevents.CLIWorkspaceDeleteCommand:
		if command.WorkspaceID == "" {
			setInvalidTypedCLICommand(result)
			return
		}
		ctx = common.ContextWithRuntimeWorkspaceID(ctx, command.WorkspaceID)
		err := DeleteWorkspaceWithSession(ctx, d.borrow(), string(command.WorkspaceID), appmodelcore.DeleteWorkspaceCommand{Purge: command.Purge})
		if setTypedCLIError(result, err) {
			return
		}
		result.Set(workorchdevents.CLIWorkspaceDeleteResult{Deleted: true}, nil)
	case workorchdevents.CLIWorkspaceUpdateLLMSelectionCommand:
		if command.WorkspaceID == "" {
			setInvalidTypedCLICommand(result)
			return
		}
		ctx = common.ContextWithRuntimeWorkspaceID(ctx, command.WorkspaceID)
		item, err := UpdateWorkspaceLLMSelectionWithHub(ctx, d.EventHub(), string(command.WorkspaceID), command.Selection, command.ExpectedRevision)
		if setTypedCLIError(result, err) {
			return
		}
		workspace, mapErr := workorchdeventmapping.WorkspaceDTO(appmodelcore.ProjectWorkspace(item))
		if setTypedCLIError(result, mapErr) {
			return
		}
		result.Set(workorchdevents.CLIWorkspaceUpdateLLMSelectionResult{Workspace: workspace}, nil)
	default:
		setInvalidTypedCLICommand(result)
	}
}

func (d *CLICommandDispatcher) handleTypedWorkspaceRuntimeView(event magicevent.Event, result magicevent.Result) {
	command, ok := event.Data().(workorchdevents.ReadWorkspaceRuntimeViewCommand)
	if !ok {
		setInvalidTypedCLICommand(result)
		return
	}
	query := command.Query.Normalized()
	if query.WorkspaceID == "" || d.viewReader == nil {
		setInvalidTypedCLICommand(result)
		return
	}
	ctx := ContextWithCommandHub(event.Context(), d.EventHub())
	ctx = common.ContextWithRuntimeWorkspaceID(ctx, query.WorkspaceID)
	item, err := d.viewReader.ReadWorkspaceViewSnapshot(ctx, string(query.WorkspaceID))
	if setTypedCLIError(result, err) {
		return
	}
	item = readmodelports.ProjectWorkspaceSnapshotDetail(item)
	activity, hasActivity, activityErr := d.viewReader.ReadWorkspaceActivity(ctx, string(query.WorkspaceID))
	if setTypedCLIError(result, activityErr) {
		return
	}
	view := readmodelports.ProjectWorkspaceRuntimeViewWithActivity(item, activity, hasActivity, query.ActivityLimit, query.BeforeCursor)
	dto, mapErr := workorchdeventmapping.RuntimeViewDTO(view)
	if setTypedCLIError(result, mapErr) {
		return
	}
	result.Set(workorchdevents.ReadWorkspaceRuntimeViewResult{View: dto}, nil)
}
