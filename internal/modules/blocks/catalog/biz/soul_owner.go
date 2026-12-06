package catalog

import (
	cd "github.com/muidea/magicCommon/def"
	magicevent "github.com/muidea/magicCommon/event"
	catalogevents "github.com/muidea/workorch/internal/modules/blocks/catalog/pkg/events"
	"github.com/muidea/workorch/internal/pkg/common"
)

func (m *Biz) handleSystemDefaultsCommand(ev magicevent.Event, result magicevent.Result) {
	// All Soul topics are synchronous commands. A fire-and-forget Post has no
	// result channel and must never mutate owner state.
	if result == nil {
		return
	}
	if ev == nil || ev.Source() != systemCommandSource || m == nil || m.soulSvc == nil {
		setSystemSoulDefaultsResult(result, common.ErrInvalidArgument)
		return
	}
	if _, ok := ev.Data().(catalogevents.EnsureSoulDefaultsCommand); !ok {
		setSystemSoulDefaultsResult(result, common.ErrInvalidArgument)
		return
	}
	setSystemSoulDefaultsResult(result, m.soulSvc.ensureCurrentBuiltinSoulDefaults(ev.Context()))
}

func setSystemSoulDefaultsResult(result magicevent.Result, err error) {
	if result == nil {
		return
	}
	if err != nil {
		result.Set(nil, &cd.Error{Code: cd.Unexpected, Message: err.Error(), Cause: err})
		return
	}
	result.Set(catalogevents.EnsureSoulDefaultsResult{Ensured: true}, nil)
}

func (m *Biz) handleSoulCommand(ev magicevent.Event, result magicevent.Result) {
	if result == nil {
		return
	}
	if m == nil || m.soulSvc == nil {
		setMagicResult(result, struct{}{}, common.ErrInvalidArgument)
		return
	}
	if ev == nil || !soulCommandSourceAllowed(ev.ID(), ev.Source()) {
		setSoulCommandInvalidResult(ev, result)
		return
	}
	ctx := ev.Context()
	switch ev.ID() {
	case catalogevents.TopicSoulCommandCreate:
		cmd, ok := ev.Data().(catalogevents.CreateSoulCommand)
		if !ok {
			setMagicResult(result, catalogevents.CreateSoulResult{}, common.ErrInvalidArgument)
			return
		}
		item, err := m.soulSvc.createSoulCommand(ctx, cmd)
		if err != nil {
			setMagicResult(result, catalogevents.CreateSoulResult{}, err)
			return
		}
		setMagicResult(result, (catalogevents.CreateSoulResult{Soul: item}).Clone(), nil)
	case catalogevents.TopicSoulCommandUpdate:
		cmd, ok := ev.Data().(catalogevents.UpdateSoulCommand)
		if !ok {
			setMagicResult(result, catalogevents.UpdateSoulResult{}, common.ErrInvalidArgument)
			return
		}
		item, err := m.soulSvc.updateSoul(ctx, catalogevents.CreateSoulCommand(cmd))
		if err != nil {
			setMagicResult(result, catalogevents.UpdateSoulResult{}, err)
			return
		}
		setMagicResult(result, (catalogevents.UpdateSoulResult{Soul: item}).Clone(), nil)
	case catalogevents.TopicSoulCommandDelete:
		cmd, ok := ev.Data().(catalogevents.DeleteSoulCommand)
		if !ok {
			setMagicResult(result, catalogevents.DeleteSoulResult{}, common.ErrInvalidArgument)
			return
		}
		if err := m.soulSvc.deleteSoul(ctx, cmd.SoulID); err != nil {
			setMagicResult(result, catalogevents.DeleteSoulResult{}, err)
			return
		}
		setMagicResult(result, catalogevents.DeleteSoulResult{SoulID: cmd.SoulID, Deleted: true}, nil)
	case catalogevents.TopicSoulCommandValidateCapability:
		cmd, ok := ev.Data().(catalogevents.ValidateCapabilitySelectionCommand)
		if !ok {
			setMagicResult(result, catalogevents.ValidateCapabilitySelectionResult{}, common.ErrInvalidArgument)
			return
		}
		if err := m.soulSvc.validateCapabilitySelection(ctx, cmd); err != nil {
			setMagicResult(result, catalogevents.ValidateCapabilitySelectionResult{}, err)
			return
		}
		setMagicResult(result, catalogevents.ValidateCapabilitySelectionResult{SoulID: cmd.SoulID, Validated: true}, nil)
	default:
		setMagicResult(result, struct{}{}, common.ErrInvalidArgument)
	}
}

func soulCommandSourceAllowed(topic, source string) bool {
	switch topic {
	case catalogevents.TopicSoulCommandCreate,
		catalogevents.TopicSoulCommandUpdate,
		catalogevents.TopicSoulCommandDelete,
		catalogevents.TopicSoulCommandValidateCapability:
		return source == applicationContextRegistrySource
	default:
		return false
	}
}

func setSoulCommandInvalidResult(ev magicevent.Event, result magicevent.Result) {
	topic := ""
	if ev != nil {
		topic = ev.ID()
	}
	switch topic {
	case catalogevents.TopicSoulCommandCreate:
		setMagicResult(result, catalogevents.CreateSoulResult{}, common.ErrInvalidArgument)
	case catalogevents.TopicSoulCommandUpdate:
		setMagicResult(result, catalogevents.UpdateSoulResult{}, common.ErrInvalidArgument)
	case catalogevents.TopicSoulCommandDelete:
		setMagicResult(result, catalogevents.DeleteSoulResult{}, common.ErrInvalidArgument)
	case catalogevents.TopicSoulCommandValidateCapability:
		setMagicResult(result, catalogevents.ValidateCapabilitySelectionResult{}, common.ErrInvalidArgument)
	default:
		setMagicResult(result, struct{}{}, common.ErrInvalidArgument)
	}
}
