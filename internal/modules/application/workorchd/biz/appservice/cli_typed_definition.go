package appservice

import (
	magicevent "github.com/muidea/magicCommon/event"
	workorchdevents "github.com/muidea/workorch/internal/modules/application/workorchd/pkg/events"
)

func (d *CLICommandDispatcher) handleTypedCLIDefinition(event magicevent.Event, result magicevent.Result) {
	switch event.Data().(type) {
	case workorchdevents.CLIGoalDefineCommand, workorchdevents.CLIGoalUpdateCommand,
		workorchdevents.CLIDoDDefineCommand, workorchdevents.CLIDoDUpdateCommand:
		setRetiredDefinitionWrite(result)
	default:
		setInvalidTypedCLICommand(result)
	}
}
