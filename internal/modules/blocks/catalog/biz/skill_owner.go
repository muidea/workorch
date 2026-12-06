package catalog

import (
	magicevent "github.com/muidea/magicCommon/event"
	catalogevents "github.com/muidea/workorch/internal/modules/blocks/catalog/pkg/events"
	"github.com/muidea/workorch/internal/pkg/common"
)

func (m *Biz) handleSkillCommand(ev magicevent.Event, result magicevent.Result) {
	// All Skill topics are synchronous commands. In particular, the create
	// command must never mutate state when accidentally delivered through Post.
	if result == nil {
		return
	}
	if m == nil || m.skillSvc == nil {
		setMagicResult(result, struct{}{}, common.ErrInvalidArgument)
		return
	}
	if ev == nil || !skillCommandSourceAllowed(ev.ID(), ev.Source()) {
		setSkillCommandInvalidResult(ev, result)
		return
	}
	ctx := ev.Context()
	switch ev.ID() {
	case catalogevents.TopicObserveRegistryCatalog:
		cmd, ok := ev.Data().(catalogevents.ObserveRegistryCatalogCommand)
		if !ok {
			setMagicResult(result, catalogevents.ObserveRegistryCatalogResult{}, common.ErrInvalidArgument)
			return
		}
		value, err := m.observeRegistryCatalog(ctx, cmd)
		setMagicResult(result, value.Clone(), err)
	case catalogevents.TopicSkillCommandCreate:
		cmd, ok := ev.Data().(catalogevents.CreateSkillCommand)
		if !ok {
			setMagicResult(result, catalogevents.CreateSkillResult{}, common.ErrInvalidArgument)
			return
		}
		item, err := m.skillSvc.createSkill(ctx, cmd)
		if err != nil {
			setMagicResult(result, catalogevents.CreateSkillResult{}, err)
			return
		}
		setMagicResult(result, (catalogevents.CreateSkillResult{Skill: item}).Clone(), nil)
	default:
		setMagicResult(result, struct{}{}, common.ErrInvalidArgument)
	}
}

func skillCommandSourceAllowed(topic, source string) bool {
	switch topic {
	case catalogevents.TopicObserveRegistryCatalog:
		return source == applicationPreparationSource
	case catalogevents.TopicSkillCommandCreate:
		return source == applicationContextRegistrySource
	default:
		return false
	}
}

func setSkillCommandInvalidResult(ev magicevent.Event, result magicevent.Result) {
	topic := ""
	if ev != nil {
		topic = ev.ID()
	}
	switch topic {
	case catalogevents.TopicObserveRegistryCatalog:
		setMagicResult(result, catalogevents.ObserveRegistryCatalogResult{}, common.ErrInvalidArgument)
	case catalogevents.TopicSkillCommandCreate:
		setMagicResult(result, catalogevents.CreateSkillResult{}, common.ErrInvalidArgument)
	default:
		setMagicResult(result, struct{}{}, common.ErrInvalidArgument)
	}
}
