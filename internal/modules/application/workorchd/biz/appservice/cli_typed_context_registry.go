package appservice

import (
	magicevent "github.com/muidea/magicCommon/event"
	workorchdeventmapping "github.com/muidea/workorch/internal/modules/application/workorchd/pkg/eventmapping"
	workorchdevents "github.com/muidea/workorch/internal/modules/application/workorchd/pkg/events"
)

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
