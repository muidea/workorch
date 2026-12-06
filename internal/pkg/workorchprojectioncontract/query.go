// Package workorchquerycontract contains owner-neutral, immutable query values
// shared by owner EventHub commands and repository implementations. It defines
// no topic, command/result root, repository behavior, or state transition.
package workorchprojectioncontract

import (
	"fmt"
	"strings"
	"time"

	"github.com/muidea/workorch/internal/pkg/common"
)

// RunResourcePageQuery is the canonical immutable cursor query shared by all
// application read projections scoped to one Workspace and Run.
type RunResourcePageQuery struct {
	WorkspaceID   common.WorkspaceID
	RunID         common.RunID
	CursorAfterID string
	Limit         int
}

func (q RunResourcePageQuery) Normalized(defaultLimit, maxLimit int) RunResourcePageQuery {
	q.WorkspaceID = common.WorkspaceID(strings.TrimSpace(string(q.WorkspaceID)))
	q.RunID = common.RunID(strings.TrimSpace(string(q.RunID)))
	q.CursorAfterID = strings.TrimSpace(q.CursorAfterID)
	if q.Limit <= 0 {
		q.Limit = defaultLimit
	}
	if maxLimit > 0 && q.Limit > maxLimit {
		q.Limit = maxLimit
	}
	return q
}

type MemorySearchQuery struct {
	WorkspaceID common.WorkspaceID
	Query       string
	Tags        []string
	Types       []string
	Vector      []float64
	MinScore    float64
	Limit       int
}

// WorkspaceRuntimeViewQuery is the canonical immutable query for one
// workspace Runtime view. EventHub owners may embed it in owner-local command
// roots, while local and remote ports share the same query value.
type WorkspaceRuntimeViewQuery struct {
	WorkspaceID   common.WorkspaceID
	ActivityLimit int
	BeforeCursor  string
}

func (q WorkspaceRuntimeViewQuery) Normalized() WorkspaceRuntimeViewQuery {
	q.WorkspaceID = common.WorkspaceID(strings.TrimSpace(string(q.WorkspaceID)))
	q.BeforeCursor = strings.TrimSpace(q.BeforeCursor)
	return q
}

func (q MemorySearchQuery) Clone() MemorySearchQuery {
	q.Tags = append([]string(nil), q.Tags...)
	q.Types = append([]string(nil), q.Types...)
	q.Vector = append([]float64(nil), q.Vector...)
	return q
}

func (q MemorySearchQuery) Normalized() MemorySearchQuery {
	q = q.Clone()
	q.WorkspaceID = common.WorkspaceID(strings.TrimSpace(string(q.WorkspaceID)))
	q.Query = strings.TrimSpace(q.Query)
	q.Tags = normalizeStrings(q.Tags)
	q.Types = normalizeStrings(q.Types)
	return q
}

type MemoryRecallTraceQuery struct {
	WorkspaceID   common.WorkspaceID
	RunID         common.RunID
	StepID        common.StepID
	Stage         string
	Source        string
	Status        string
	CursorAfterID common.MemoryRecallTraceID
	Limit         int
}

func (q MemoryRecallTraceQuery) Normalized() MemoryRecallTraceQuery {
	q.WorkspaceID = common.WorkspaceID(strings.TrimSpace(string(q.WorkspaceID)))
	q.RunID = common.RunID(strings.TrimSpace(string(q.RunID)))
	q.StepID = common.StepID(strings.TrimSpace(string(q.StepID)))
	q.Stage = strings.TrimSpace(q.Stage)
	q.Source = strings.TrimSpace(q.Source)
	q.Status = strings.TrimSpace(q.Status)
	q.CursorAfterID = common.MemoryRecallTraceID(strings.TrimSpace(string(q.CursorAfterID)))
	return q
}

type AutoGovernanceTraceQuery struct {
	WorkspaceID common.WorkspaceID
	RunID       common.RunID
	StepID      common.StepID
	ItemType    string
	ItemID      string
	Status      string
	Limit       int
}

type EventRecordQuery struct {
	WorkspaceID    common.WorkspaceID
	RunID          common.RunID
	Topic          string
	ExcludeTopics  []string
	SubjectType    string
	SubjectID      string
	CursorAfterID  common.EventRecordID
	OccurredAfter  string
	OccurredBefore string
	Limit          int
	IncludePayload bool
}

func (q EventRecordQuery) Clone() EventRecordQuery {
	q.ExcludeTopics = append([]string(nil), q.ExcludeTopics...)
	return q
}

func (q EventRecordQuery) Normalized() EventRecordQuery {
	q = q.Clone()
	q.WorkspaceID = common.WorkspaceID(strings.TrimSpace(string(q.WorkspaceID)))
	q.RunID = common.RunID(strings.TrimSpace(string(q.RunID)))
	q.Topic = strings.TrimSpace(q.Topic)
	q.ExcludeTopics = normalizeStrings(q.ExcludeTopics)
	q.SubjectType = strings.TrimSpace(q.SubjectType)
	q.SubjectID = strings.TrimSpace(q.SubjectID)
	q.CursorAfterID = common.EventRecordID(strings.TrimSpace(string(q.CursorAfterID)))
	q.OccurredAfter = strings.TrimSpace(q.OccurredAfter)
	q.OccurredBefore = strings.TrimSpace(q.OccurredBefore)
	return q
}

// Canonicalized normalizes an internal EventRecord query and turns both time
// bounds into comparable UTC RFC3339 values. Repository implementations call
// this method even when the query did not originate at the Eventstream
// EventHub boundary, so malformed or reversed time ranges cannot fall back to
// lexical string comparison.
func (q EventRecordQuery) Canonicalized() (EventRecordQuery, error) {
	q = q.Normalized()
	after, afterTime, err := canonicalEventRecordTime(q.OccurredAfter)
	if err != nil {
		return EventRecordQuery{}, err
	}
	before, beforeTime, err := canonicalEventRecordTime(q.OccurredBefore)
	if err != nil {
		return EventRecordQuery{}, err
	}
	if after != "" && before != "" && afterTime.After(beforeTime) {
		return EventRecordQuery{}, fmt.Errorf("%w: event occurred-after bound must not follow occurred-before bound", common.ErrInvalidArgument)
	}
	q.OccurredAfter = after
	q.OccurredBefore = before
	return q, nil
}

func canonicalEventRecordTime(value string) (string, time.Time, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return "", time.Time{}, nil
	}
	parsed, err := time.Parse(time.RFC3339Nano, value)
	if err != nil {
		return "", time.Time{}, fmt.Errorf("%w: invalid event RFC3339 time bound", common.ErrInvalidArgument)
	}
	parsed = parsed.UTC()
	return parsed.Format(time.RFC3339Nano), parsed, nil
}

func normalizeStrings(input []string) []string {
	if len(input) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(input))
	ret := make([]string, 0, len(input))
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
