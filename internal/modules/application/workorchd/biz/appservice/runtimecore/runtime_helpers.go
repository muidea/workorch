package runtimecore

import (
	"fmt"
	"strings"
	"sync"
	"sync/atomic"

	magicevent "github.com/muidea/magicCommon/event"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/appmodelcore"
	modulecommon "github.com/muidea/workorch/internal/modules/application/workorchd/pkg/common"
	"github.com/muidea/workorch/internal/modules/application/workorchd/pkg/observed"
	basebiz "github.com/muidea/workorch/internal/modules/base/biz"
	eventstreamcommon "github.com/muidea/workorch/internal/modules/blocks/eventstream/pkg/common"
	eventstreamevents "github.com/muidea/workorch/internal/modules/blocks/eventstream/pkg/events"
	runmodel "github.com/muidea/workorch/internal/modules/blocks/run/pkg/models"
	"github.com/muidea/workorch/internal/pkg/common"
	projectioncontract "github.com/muidea/workorch/internal/pkg/workorchprojectioncontract"
)

// source: recovery_helpers.go

func IsTerminalRunState(state common.RunState) bool {
	switch state {
	case common.RunStateCompleted, common.RunStateFailed, common.RunStateCancelled, common.RunStateSuperseded:
		return true
	default:
		return false
	}
}

// source: recovery_memory_trace_compaction.go

func CompactMemoryIDs(input []common.MemoryID) []common.MemoryID {
	if len(input) == 0 {
		return nil
	}
	ret := make([]common.MemoryID, 0, len(input))
	seen := map[common.MemoryID]struct{}{}
	for _, item := range input {
		if item == "" {
			continue
		}
		if _, ok := seen[item]; ok {
			continue
		}
		seen[item] = struct{}{}
		ret = append(ret, item)
	}
	return ret
}

func CompactStringRefs(input []string) []string {
	if len(input) == 0 {
		return nil
	}
	ret := make([]string, 0, len(input))
	seen := map[string]struct{}{}
	for _, item := range input {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		if _, ok := seen[item]; ok {
			continue
		}
		seen[item] = struct{}{}
		ret = append(ret, item)
	}
	return ret
}

// source: event_collector.go

const maxCollectedEventRecords = 256

var collectorObserverSequence atomic.Uint64

// eventCollector is a WorkOrchd Biz-owned derived read model. It is not a
// formal runtime authority and is released before the command hub terminates.
type eventCollector struct {
	basebiz.Base
	mu         sync.RWMutex
	published  []eventstreamevents.EventRecordData
	observerID string
}

func newEventCollector(hub magicevent.Hub) *eventCollector {
	collector := &eventCollector{Base: basebiz.New(modulecommon.ModuleID, hub, nil)}
	if hub == nil {
		return collector
	}
	observerID := fmt.Sprintf("/eventstream/consumers/application/workorchd/observed/%d", collectorObserverSequence.Add(1))
	collector.observerID = observerID
	collector.SubscribeMatchedFunc(observerID, observerID, eventstreamevents.TopicEventStreamRecordAppended, func(event magicevent.Event, _ magicevent.Result) {
		data, ok := event.Data().(eventstreamevents.EventRecordAppendedData)
		if !ok || event.Source() != eventstreamcommon.ModuleID || data.Record.Validate() != nil || !observed.ValidWorkorchEventRecord(data.Record) {
			return
		}
		collector.mu.Lock()
		collector.published = append(collector.published, observed.CloneEventRecordData(data.Record))
		if len(collector.published) > maxCollectedEventRecords {
			copy(collector.published, collector.published[len(collector.published)-maxCollectedEventRecords:])
			collector.published = collector.published[:maxCollectedEventRecords]
		}
		collector.mu.Unlock()
	})
	return collector
}

func (c *eventCollector) PublishedEventRecords() []eventstreamevents.EventRecordData {
	if c == nil {
		return nil
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	out := make([]eventstreamevents.EventRecordData, 0, len(c.published))
	for _, item := range c.published {
		out = append(out, observed.CloneEventRecordData(item))
	}
	return out
}

func (c *eventCollector) Close() {
	if c == nil {
		return
	}
	c.mu.Lock()
	observerID := c.observerID
	c.observerID = ""
	c.mu.Unlock()
	if observerID != "" {
		c.UnsubscribeMatchedFunc(observerID, eventstreamevents.TopicEventStreamRecordAppended)
	}
}

// source: run_helpers.go

func ContextIDs(items []map[string]any, key string) []string {
	ret := make([]string, 0, len(items))
	for _, item := range items {
		if id, _ := item[key].(string); strings.TrimSpace(id) != "" {
			ret = append(ret, strings.TrimSpace(id))
		}
	}
	return ret
}

func StringSliceFromAny(value any) []string {
	switch typed := value.(type) {
	case []string:
		return append([]string(nil), typed...)
	case []any:
		ret := make([]string, 0, len(typed))
		for _, item := range typed {
			text := strings.TrimSpace(fmt.Sprint(item))
			if text != "" {
				ret = append(ret, text)
			}
		}
		return ret
	default:
		return nil
	}
}

func ContainsString(items []string, target string) bool {
	for _, item := range items {
		if item == target {
			return true
		}
	}
	return false
}

func CloneContextMap(input map[string]any) map[string]any {
	if input == nil {
		return nil
	}
	ret := make(map[string]any, len(input))
	for key, value := range input {
		ret[key] = value
	}
	return ret
}

func MapRun(item *runmodel.Run) appmodelcore.Run {
	if item == nil {
		return appmodelcore.Run{}
	}
	ret := appmodelcore.Run{
		ID:          string(item.ID),
		WorkspaceID: string(item.WorkspaceID),
		GoalID:      string(item.GoalID),
		DoDID:       string(item.DoDID),
		Lineage: projectioncontract.RunLineage{
			PredecessorRunID:    string(item.Lineage.PredecessorRunID),
			PredecessorResultID: string(item.Lineage.PredecessorResultID),
			SuccessorRunID:      string(item.Lineage.SuccessorRunID),
			LineageState:        string(item.Lineage.LineageState),
		},
		DefinitionRevision:     item.DefinitionRevision,
		StartupInputHash:       item.StartupInputHash,
		TerminalResultID:       string(item.TerminalResultID),
		WorkspaceRunGeneration: item.WorkspaceRunGeneration,
		InitialStepKind:        item.InitialStepKind,
		State:                  string(common.CanonicalRunState(item.State)),
		BlockingTicketID:       string(item.BlockingTicketID),
		BlockingApprovalID:     string(item.BlockingApprovalID),
		FailureReason:          item.FailureReason,
		CreatedAt:              item.CreatedAt,
		StartedAt:              item.StartedAt,
		EndedAt:                item.EndedAt,
	}
	if item.RuntimeBootstrap != nil {
		selection := item.RuntimeBootstrap.Activation.ProviderSelection.Normalized()
		if selection.Validate() == nil {
			ret.SealedLLMSelection = &selection
		}
	}
	return ret
}

// MapRunInventory preserves all Run list fields, including the historical
// provider selection, without synthesizing an execution Bootstrap.
func MapRunInventory(item runmodel.RunInventoryItem) appmodelcore.Run {
	ret := MapRun(item.ListItem())
	if item.SealedLLMSelection != nil {
		selection := *item.SealedLLMSelection
		ret.SealedLLMSelection = &selection
	}
	return ret
}
