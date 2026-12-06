package catalog

import (
	magicevent "github.com/muidea/magicCommon/event"
	catalogevents "github.com/muidea/workorch/internal/modules/blocks/catalog/pkg/events"
	"github.com/muidea/workorch/internal/pkg/common"
)

type memoryCommandFamily uint8

const (
	memoryCommandFamilyItem memoryCommandFamily = iota + 1
	memoryCommandFamilyRecallTrace
)

func memoryCommandTopics() []string {
	return []string{
		catalogevents.TopicMemoryCommandCreate,
		catalogevents.TopicObservePreparationInventory,
		catalogevents.TopicMemoryCommandListByWorkspace,
		catalogevents.TopicMemoryCommandUpdate,
		catalogevents.TopicMemoryCommandDelete,
		catalogevents.TopicMemoryRecallTraceCommandUpsert,
	}
}

func memoryCommandFamilyForTopic(topic string) (memoryCommandFamily, bool) {
	switch topic {
	case catalogevents.TopicMemoryCommandCreate,
		catalogevents.TopicObservePreparationInventory,
		catalogevents.TopicMemoryCommandListByWorkspace,
		catalogevents.TopicMemoryCommandUpdate,
		catalogevents.TopicMemoryCommandDelete:
		return memoryCommandFamilyItem, true
	case catalogevents.TopicMemoryRecallTraceCommandUpsert:
		return memoryCommandFamilyRecallTrace, true
	default:
		return 0, false
	}
}

func (m *Biz) handleMemoryCommand(ev magicevent.Event, result magicevent.Result) {
	if result == nil {
		return
	}
	_ = m.executeMemoryCommand(ev, result)
}

func (m *Biz) executeMemoryCommand(ev magicevent.Event, result magicevent.Result) error {
	if m == nil || m.memorySvc == nil || ev == nil {
		setMagicResult(result, struct{}{}, common.ErrInvalidArgument)
		return common.ErrInvalidArgument
	}
	ctx := ev.Context()
	workspaceID := memoryCommandWorkspaceID(ev.Data())
	if workspaceID == "" {
		setMagicResult(result, struct{}{}, common.ErrInvalidArgument)
		return common.ErrInvalidArgument
	}
	var err error
	ctx, err = common.BindRuntimeWorkspaceContext(ctx, workspaceID)
	if err != nil {
		setMagicResult(result, struct{}{}, err)
		return err
	}
	unlock := m.lockWorkspaceMutation(workspaceID)
	defer unlock()
	family, ok := memoryCommandFamilyForTopic(ev.ID())
	if !ok {
		setMagicResult(result, struct{}{}, common.ErrInvalidArgument)
		return common.ErrInvalidArgument
	}
	switch family {
	case memoryCommandFamilyItem:
		return m.executeMemoryItemCommand(ctx, ev, result)
	case memoryCommandFamilyRecallTrace:
		return m.executeMemoryRecallTraceCommand(ctx, ev, result)
	default:
		setMagicResult(result, struct{}{}, common.ErrInvalidArgument)
		return common.ErrInvalidArgument
	}
}

// memoryCommandWorkspaceID extracts only the durable command scope. It does
// not inspect component state, so the shared owner can serve concurrent
// Workspace lanes without a mutable "current workspace" field.
func memoryCommandWorkspaceID(data any) common.WorkspaceID {
	switch cmd := data.(type) {
	case catalogevents.CreateMemoryCommand:
		return cmd.WorkspaceID
	case catalogevents.ObservePreparationInventoryCommand:
		return cmd.WorkspaceID
	case catalogevents.ListMemoryByWorkspaceCommand:
		return cmd.WorkspaceID
	case catalogevents.UpdateMemoryCommand:
		return cmd.WorkspaceID
	case catalogevents.DeleteMemoryCommand:
		return cmd.WorkspaceID
	case catalogevents.UpsertMemoryRecallTraceCommand:
		return cmd.WorkspaceID
	default:
		return ""
	}
}
