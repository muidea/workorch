package bootstrap

import (
	"context"
	"fmt"

	cd "github.com/muidea/magicCommon/def"
	"github.com/muidea/magicCommon/event"
	modulecommon "github.com/muidea/workorch/internal/modules/application/workorchd/pkg/common"
	catalogevents "github.com/muidea/workorch/internal/modules/blocks/catalog/pkg/events"
	workspaceevents "github.com/muidea/workorch/internal/modules/kernel/workspace/pkg/events"
	"github.com/muidea/workorch/internal/pkg/common"
)

// EnsureStartupDefaults synchronously verifies program built-in defaults with
// Soul, WorkspaceTemplate, and MCPRegistry in exact startup order.
func EnsureStartupDefaults(ctx context.Context, hub event.Hub) error {
	if hub == nil {
		return common.ErrInvalidArgument
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ensureSoulDefaults(ctx, hub); err != nil {
		return err
	}
	if err := ensureWorkspaceTemplateDefaults(ctx, hub); err != nil {
		return err
	}
	return ensureMCPDefaults(ctx, hub)
}

func ensureSoulDefaults(ctx context.Context, hub event.Hub) error {
	result, err := sendEnsure(hub, event.NewEventWithContext(
		catalogevents.TopicSoulCommandEnsureDefaults,
		modulecommon.StartupDefaultsSource,
		catalogevents.CommandDestination,
		event.NewHeader(),
		ctx,
		catalogevents.EnsureSoulDefaultsCommand{},
	))
	if err != nil {
		return err
	}
	data, resultErr := result.Get()
	if resultErr != nil {
		return resultCause(resultErr)
	}
	response, ok := data.(catalogevents.EnsureSoulDefaultsResult)
	if !ok || !response.Ensured {
		return common.ErrInvalidArgument
	}
	return nil
}

func ensureWorkspaceTemplateDefaults(ctx context.Context, hub event.Hub) error {
	command := workspaceevents.EnsureWorkspaceTemplateDefaultsCommand{}
	result, err := sendEnsure(hub, event.NewEventWithContext(
		workspaceevents.TopicWorkspaceTemplateCommandEnsureDefaults,
		modulecommon.StartupDefaultsSource,
		workspaceevents.CommandDestination,
		event.NewHeader(),
		ctx,
		command,
	))
	if err != nil {
		return err
	}
	data, resultErr := result.Get()
	if resultErr != nil {
		return resultCause(resultErr)
	}
	response, ok := data.(workspaceevents.EnsureWorkspaceTemplateDefaultsResult)
	if !ok {
		return common.ErrInvalidArgument
	}
	return response.ValidateFor(command)
}

func ensureMCPDefaults(ctx context.Context, hub event.Hub) error {
	result, err := sendEnsure(hub, event.NewEventWithContext(
		catalogevents.TopicMCPCommandEnsureDefaults,
		modulecommon.StartupDefaultsSource,
		catalogevents.CommandDestination,
		event.NewHeader(),
		ctx,
		catalogevents.EnsureMCPDefaultsCommand{},
	))
	if err != nil {
		return err
	}
	data, resultErr := result.Get()
	if resultErr != nil {
		return resultCause(resultErr)
	}
	response, ok := data.(catalogevents.EnsureMCPDefaultsResult)
	if !ok || !response.Ensured {
		return common.ErrInvalidArgument
	}
	return nil
}

func sendEnsure(hub event.Hub, value event.Event) (event.Result, error) {
	result := hub.Send(value)
	if result == nil {
		return nil, fmt.Errorf("startup defaults command returned no result")
	}
	if err := result.Error(); err != nil {
		return nil, resultCause(err)
	}
	return result, nil
}

func resultCause(err *cd.Error) error {
	if err.Cause != nil {
		return err.Cause
	}
	return err
}
