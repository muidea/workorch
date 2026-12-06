package workorchdeps

import (
	"fmt"
	"reflect"
	"sync"

	magicevent "github.com/muidea/magicCommon/event"
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/workorchprojectioncontract"
)

const (
	// ConsumerWorkorchD is the sole authorized consumer of DisplayReadViews.
	ConsumerWorkorchD = "application/workorchd"
	// ConsumerWorkorchService is the sole authorized consumer of ApplicationReadView.
	ConsumerWorkorchService = "services/workorch"
)

type hubReadViews struct {
	mu           sync.RWMutex
	eventStream  workorchprojectioncontract.EventStreamReadView
	result       workorchprojectioncontract.ResultReadView
	run          workorchprojectioncontract.RunReadView
	catalog      workorchprojectioncontract.CatalogReadView
	governance   workorchprojectioncontract.GovernanceReadView
	orchestrator workorchprojectioncontract.OrchestratorReadView
	workspace    workorchprojectioncontract.WorkspaceReadView
	application  workorchprojectioncontract.ApplicationReadView
}

var hubReadViewRegistry sync.Map

type hubUnwrapper interface {
	UnwrapHub() magicevent.Hub
}

func comparableHubKey(hub magicevent.Hub) (magicevent.Hub, bool) {
	if hub == nil {
		return nil, false
	}
	hubType := reflect.TypeOf((*magicevent.Hub)(nil)).Elem()
	for range 16 {
		if unwrapper, ok := hub.(hubUnwrapper); ok {
			next := unwrapper.UnwrapHub()
			if next == nil {
				break
			}
			hub = next
			continue
		}
		typ := reflect.TypeOf(hub)
		if typ == nil || !typ.Comparable() {
			return nil, false
		}
		val := reflect.ValueOf(hub)
		if val.Kind() == reflect.Ptr {
			if val.IsNil() {
				return nil, false
			}
			val = val.Elem()
		}
		if val.Kind() != reflect.Struct {
			break
		}
		var next magicevent.Hub
		structType := val.Type()
		for i := 0; i < structType.NumField(); i++ {
			field := structType.Field(i)
			if !field.Anonymous || !field.IsExported() || !field.Type.Implements(hubType) {
				continue
			}
			fv := val.Field(i)
			switch fv.Kind() {
			case reflect.Interface, reflect.Ptr, reflect.Map, reflect.Slice, reflect.Chan, reflect.Func:
				if fv.IsNil() {
					continue
				}
			}
			if unwrapped, ok := fv.Interface().(magicevent.Hub); ok && unwrapped != nil {
				next = unwrapped
				break
			}
		}
		if next == nil {
			break
		}
		hub = next
	}
	typ := reflect.TypeOf(hub)
	if typ == nil || !typ.Comparable() {
		return nil, false
	}
	val := reflect.ValueOf(hub)
	if val.Kind() == reflect.Ptr && val.IsNil() {
		return nil, false
	}
	return hub, true
}

func getOrCreateHubReadViews(hub magicevent.Hub) *hubReadViews {
	key, ok := comparableHubKey(hub)
	if !ok {
		return nil
	}
	if existing, loaded := hubReadViewRegistry.Load(key); loaded {
		return existing.(*hubReadViews)
	}
	created := &hubReadViews{}
	actual, _ := hubReadViewRegistry.LoadOrStore(key, created)
	return actual.(*hubReadViews)
}

func lookupHubReadViews(hub magicevent.Hub) *hubReadViews {
	key, ok := comparableHubKey(hub)
	if !ok {
		return nil
	}
	existing, loaded := hubReadViewRegistry.Load(key)
	if !loaded {
		return nil
	}
	return existing.(*hubReadViews)
}

func RegisterEventStreamReadView(hub magicevent.Hub, view workorchprojectioncontract.EventStreamReadView) {
	entry := getOrCreateHubReadViews(hub)
	if entry == nil {
		return
	}
	entry.mu.Lock()
	entry.eventStream = view
	entry.mu.Unlock()
}

func UnregisterEventStreamReadView(hub magicevent.Hub) {
	entry := lookupHubReadViews(hub)
	if entry == nil {
		return
	}
	entry.mu.Lock()
	entry.eventStream = nil
	entry.mu.Unlock()
}

func RegisterResultReadView(hub magicevent.Hub, view workorchprojectioncontract.ResultReadView) {
	entry := getOrCreateHubReadViews(hub)
	if entry == nil {
		return
	}
	entry.mu.Lock()
	entry.result = view
	entry.mu.Unlock()
}

func UnregisterResultReadView(hub magicevent.Hub) {
	entry := lookupHubReadViews(hub)
	if entry == nil {
		return
	}
	entry.mu.Lock()
	entry.result = nil
	entry.mu.Unlock()
}

func RegisterRunReadView(hub magicevent.Hub, view workorchprojectioncontract.RunReadView) {
	entry := getOrCreateHubReadViews(hub)
	if entry == nil {
		return
	}
	entry.mu.Lock()
	entry.run = view
	entry.mu.Unlock()
}

func UnregisterRunReadView(hub magicevent.Hub) {
	entry := lookupHubReadViews(hub)
	if entry == nil {
		return
	}
	entry.mu.Lock()
	entry.run = nil
	entry.mu.Unlock()
}

func RegisterCatalogReadView(hub magicevent.Hub, view workorchprojectioncontract.CatalogReadView) {
	entry := getOrCreateHubReadViews(hub)
	if entry == nil {
		return
	}
	entry.mu.Lock()
	entry.catalog = view
	entry.mu.Unlock()
}

func UnregisterCatalogReadView(hub magicevent.Hub) {
	entry := lookupHubReadViews(hub)
	if entry == nil {
		return
	}
	entry.mu.Lock()
	entry.catalog = nil
	entry.mu.Unlock()
}

func RegisterGovernanceReadView(hub magicevent.Hub, view workorchprojectioncontract.GovernanceReadView) {
	entry := getOrCreateHubReadViews(hub)
	if entry == nil {
		return
	}
	entry.mu.Lock()
	entry.governance = view
	entry.mu.Unlock()
}

func UnregisterGovernanceReadView(hub magicevent.Hub) {
	entry := lookupHubReadViews(hub)
	if entry == nil {
		return
	}
	entry.mu.Lock()
	entry.governance = nil
	entry.mu.Unlock()
}

func RegisterOrchestratorReadView(hub magicevent.Hub, view workorchprojectioncontract.OrchestratorReadView) {
	entry := getOrCreateHubReadViews(hub)
	if entry == nil {
		return
	}
	entry.mu.Lock()
	entry.orchestrator = view
	entry.mu.Unlock()
}

func UnregisterOrchestratorReadView(hub magicevent.Hub) {
	entry := lookupHubReadViews(hub)
	if entry == nil {
		return
	}
	entry.mu.Lock()
	entry.orchestrator = nil
	entry.mu.Unlock()
}

func RegisterWorkspaceReadView(hub magicevent.Hub, view workorchprojectioncontract.WorkspaceReadView) {
	entry := getOrCreateHubReadViews(hub)
	if entry == nil {
		return
	}
	entry.mu.Lock()
	entry.workspace = view
	entry.mu.Unlock()
}

func UnregisterWorkspaceReadView(hub magicevent.Hub) {
	entry := lookupHubReadViews(hub)
	if entry == nil {
		return
	}
	entry.mu.Lock()
	entry.workspace = nil
	entry.mu.Unlock()
}

func RegisterApplicationReadView(hub magicevent.Hub, view workorchprojectioncontract.ApplicationReadView) {
	entry := getOrCreateHubReadViews(hub)
	if entry == nil {
		return
	}
	entry.mu.Lock()
	entry.application = view
	entry.mu.Unlock()
}

func UnregisterApplicationReadView(hub magicevent.Hub) {
	entry := lookupHubReadViews(hub)
	if entry == nil {
		return
	}
	entry.mu.Lock()
	entry.application = nil
	entry.mu.Unlock()
}

// ResolveDisplayReadViews resolves the Hub-scoped owner ReadViews for
// application/workorchd display/projection reads only.
func ResolveDisplayReadViews(hub magicevent.Hub, consumer string) (workorchprojectioncontract.DisplayReadViews, error) {
	if _, ok := comparableHubKey(hub); !ok {
		return workorchprojectioncontract.DisplayReadViews{}, fmt.Errorf("%w: display read view requires valid hub", common.ErrInvalidArgument)
	}
	if consumer != ConsumerWorkorchD {
		return workorchprojectioncontract.DisplayReadViews{}, fmt.Errorf("%w: display read views are restricted to %s, got %q", common.ErrInvalidArgument, ConsumerWorkorchD, consumer)
	}
	entry := lookupHubReadViews(hub)
	if entry == nil {
		return workorchprojectioncontract.DisplayReadViews{}, nil
	}
	entry.mu.RLock()
	defer entry.mu.RUnlock()
	return workorchprojectioncontract.DisplayReadViews{
		EventStream:  entry.eventStream,
		Result:       entry.result,
		Run:          entry.run,
		Catalog:      entry.catalog,
		Governance:   entry.governance,
		Orchestrator: entry.orchestrator,
		Workspace:    entry.workspace,
	}, nil
}

// ResolveApplicationReadView resolves the Hub-scoped application ReadView for
// services/workorch local EventHub backends only.
func ResolveApplicationReadView(hub magicevent.Hub, consumer string) (workorchprojectioncontract.ApplicationReadView, error) {
	if _, ok := comparableHubKey(hub); !ok {
		return nil, fmt.Errorf("%w: application read view requires valid hub", common.ErrInvalidArgument)
	}
	if consumer != ConsumerWorkorchService {
		return nil, fmt.Errorf("%w: application read view is restricted to %s, got %q", common.ErrInvalidArgument, ConsumerWorkorchService, consumer)
	}
	entry := lookupHubReadViews(hub)
	if entry == nil {
		return nil, fmt.Errorf("%w: application read view is unavailable on hub", common.ErrNotFound)
	}
	entry.mu.RLock()
	defer entry.mu.RUnlock()
	if entry.application == nil {
		return nil, fmt.Errorf("%w: application read view is not registered on hub", common.ErrNotFound)
	}
	return entry.application, nil
}
