package catalog

import (
	"context"

	cd "github.com/muidea/magicCommon/def"
	magicevent "github.com/muidea/magicCommon/event"
	basebiz "github.com/muidea/workorch/internal/modules/base/biz"
	catalogevents "github.com/muidea/workorch/internal/modules/blocks/catalog/pkg/events"
)

// BeginShutdown stops new catalog mutations while draining already-admitted read,
// validation, snapshot, and recall operations before teardown.
func (m *Biz) BeginShutdown(context.Context) {
	if m != nil {
		m.lifecycle.BeginShutdown()
	}
}

func (m *Biz) Quiesce(ctx context.Context) error {
	if m == nil {
		return nil
	}
	return m.lifecycle.Quiesce(ctx)
}

func (m *Biz) enterOwner(drain bool) (func(), error) {
	m.shutdownMu.Lock()
	defer m.shutdownMu.Unlock()
	if m.releasing || m.released {
		return nil, basebiz.ErrLifecycleClosing
	}
	if drain {
		return m.lifecycle.EnterDrain()
	}
	return m.lifecycle.Enter()
}

func isCatalogDrainTopic(topic string) bool {
	switch topic {
	case catalogevents.TopicSoulCommandValidateCapability,
		catalogevents.TopicObserveRegistryCatalog,
		catalogevents.TopicMCPCommandGetServer,
		catalogevents.TopicMCPCommandReadRegistrySnapshot,
		catalogevents.TopicObservePreparationInventory,
		catalogevents.TopicMemoryCommandListByWorkspace,
		catalogevents.TopicMemoryRecallTraceCommandUpsert:
		return true
	default:
		return false
	}
}

func (m *Biz) subscribeOwner(topic string, handler magicevent.ObserverFunc) error {
	drain := isCatalogDrainTopic(topic)
	err := m.SubscribeFuncChecked(topic, func(ev magicevent.Event, result magicevent.Result) {
		if ev == nil || result == nil {
			return
		}
		leave, err := m.enterOwner(drain)
		if err != nil {
			result.Set(nil, cd.WrapError(cd.ServiceUnavailable, err, "catalog owner is shutting down"))
			return
		}
		defer leave()
		handler(ev, result)
	})
	if err != nil {
		return err
	}
	m.topics = append(m.topics, topic)
	return nil
}
