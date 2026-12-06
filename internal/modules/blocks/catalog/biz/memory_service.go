package catalog

import (
	"context"
	"errors"
	"math"
	"strings"

	modulecommon "github.com/muidea/workorch/internal/modules/blocks/catalog/pkg/common"
	catalogevents "github.com/muidea/workorch/internal/modules/blocks/catalog/pkg/events"
	catalogmodel "github.com/muidea/workorch/internal/modules/blocks/catalog/pkg/models"
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/repository"
	"github.com/muidea/workorch/internal/pkg/workorchprojectioncontract"
)

type memoryService struct {
	items  repository.MemoryItemRepository
	traces repository.MemoryRecallTraceRepository
}

func newMemoryService(items repository.MemoryItemRepository) *memoryService {
	return &memoryService{items: items}
}

func newMemoryServiceWithRecallTraces(items repository.MemoryItemRepository, traces repository.MemoryRecallTraceRepository) *memoryService {
	return &memoryService{items: items, traces: traces}
}

func (s *memoryService) createMemoryItem(ctx context.Context, cmd catalogevents.CreateMemoryCommand) error {
	if err := validateMemoryCommand(cmd); err != nil {
		return err
	}
	return s.items.Create(ctx, memoryItemFromCommand(cmd))
}

func (s *memoryService) updateMemoryItem(ctx context.Context, cmd catalogevents.CreateMemoryCommand) error {
	if err := validateMemoryCommand(cmd); err != nil {
		return err
	}
	return s.items.Update(ctx, memoryItemFromCommand(cmd))
}

func (s *memoryService) getMemoryItem(ctx context.Context, id common.MemoryID) (*catalogmodel.MemoryItem, error) {
	if id == "" {
		return nil, common.ErrInvalidArgument
	}
	return s.items.Get(ctx, id)
}

func (s *memoryService) getMemoryItemScoped(ctx context.Context, workspaceID common.WorkspaceID, id common.MemoryID) (*catalogmodel.MemoryItem, error) {
	if workspaceID == "" || id == "" {
		return nil, common.ErrInvalidArgument
	}
	item, err := s.getMemoryItem(ctx, id)
	if err != nil {
		return nil, err
	}
	if item.WorkspaceID != workspaceID {
		return nil, common.ErrConflict
	}
	return item, nil
}

func (s *memoryService) deleteMemoryItem(ctx context.Context, id common.MemoryID) error {
	if id == "" {
		return common.ErrInvalidArgument
	}
	return s.items.Delete(ctx, id)
}

func (s *memoryService) listMemoryByWorkspace(ctx context.Context, workspaceID common.WorkspaceID, cursorAfterID common.MemoryID, limit int) ([]*catalogmodel.MemoryItem, common.MemoryID, error) {
	if workspaceID == "" {
		return nil, "", common.ErrInvalidArgument
	}
	limit = normalizedLimit(limit, modulecommon.MemoryListDefaultLimit, modulecommon.MemoryListMaxLimit)
	items, err := s.items.ListByWorkspaceID(ctx, workspaceID)
	if err != nil {
		return nil, "", err
	}
	page := make([]*catalogmodel.MemoryItem, 0, min(limit+1, len(items)))
	for _, item := range items {
		if item == nil || item.WorkspaceID != workspaceID || (cursorAfterID != "" && string(item.ID) <= string(cursorAfterID)) {
			continue
		}
		page = append(page, item)
		if len(page) > limit {
			break
		}
	}
	var nextCursor common.MemoryID
	if len(page) > limit {
		nextCursor = page[limit-1].ID
		page = page[:limit]
	}
	return catalogmodel.CloneMemoryItems(page), nextCursor, nil
}

func (s *memoryService) searchMemory(ctx context.Context, query workorchprojectioncontract.MemorySearchQuery) ([]*catalogmodel.MemoryItem, error) {
	query = query.Normalized()
	query.Limit = normalizedLimit(query.Limit, modulecommon.MemorySearchDefaultLimit, modulecommon.MemorySearchMaxLimit)
	if query.WorkspaceID == "" || len(query.Vector) > modulecommon.MemoryVectorMaxDimension || math.IsNaN(query.MinScore) || math.IsInf(query.MinScore, 0) || query.MinScore < -1 || query.MinScore > 1 {
		return nil, common.ErrInvalidArgument
	}
	for _, value := range query.Vector {
		if math.IsNaN(value) || math.IsInf(value, 0) {
			return nil, common.ErrInvalidArgument
		}
	}
	for _, memoryType := range query.Types {
		if !modulecommon.IsSupportedMemoryType(memoryType) {
			return nil, common.ErrInvalidArgument
		}
	}
	items, err := s.items.Search(ctx, query.Clone())
	if err != nil {
		return nil, err
	}
	if len(items) > query.Limit {
		items = items[:query.Limit]
	}
	return catalogmodel.CloneMemoryItems(items), nil
}

func (s *memoryService) recordMemoryRecallTrace(ctx context.Context, trace *catalogmodel.MemoryRecallTrace) (catalogevents.MemoryRecallTraceWriteDisposition, error) {
	if s == nil || s.traces == nil || trace == nil || trace.ID == "" || trace.WorkspaceID == "" || trace.RunID == "" {
		return "", common.ErrInvalidArgument
	}
	if err := s.traces.Create(ctx, catalogmodel.CloneMemoryRecallTrace(trace)); err == nil {
		return catalogevents.MemoryRecallTraceRecorded, nil
	} else if !errors.Is(err, common.ErrConflict) {
		return "", err
	}
	existing, err := s.traces.Get(ctx, trace.ID)
	if err != nil {
		return "", err
	}
	if !catalogmodel.SameMemoryRecallTrace(existing, trace) {
		return "", common.ErrConflict
	}
	return catalogevents.MemoryRecallTraceDuplicate, nil
}

func (s *memoryService) loadMemoryRecallTrace(ctx context.Context, workspaceID common.WorkspaceID, id common.MemoryRecallTraceID) (*catalogmodel.MemoryRecallTrace, error) {
	if s == nil || s.traces == nil || workspaceID == "" || id == "" {
		return nil, common.ErrInvalidArgument
	}
	item, err := s.traces.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	if item == nil || item.ID != id || item.WorkspaceID != workspaceID {
		return nil, common.ErrConflict
	}
	return catalogmodel.CloneMemoryRecallTrace(item), nil
}

func (s *memoryService) listMemoryRecallTraces(ctx context.Context, query workorchprojectioncontract.MemoryRecallTraceQuery) ([]*catalogmodel.MemoryRecallTrace, common.MemoryRecallTraceID, error) {
	query = query.Normalized()
	if s == nil || s.traces == nil || query.WorkspaceID == "" {
		return nil, "", common.ErrInvalidArgument
	}
	query.Limit = normalizedLimit(query.Limit, modulecommon.MemoryRecallListDefaultLimit, modulecommon.MemoryRecallListMaxLimit)
	repositoryQuery := query
	repositoryQuery.Limit = query.Limit + 1
	items, err := s.traces.List(ctx, repositoryQuery)
	if err != nil {
		return nil, "", err
	}
	var nextCursor common.MemoryRecallTraceID
	if len(items) > query.Limit {
		nextCursor = items[query.Limit-1].ID
		items = items[:query.Limit]
	}
	ret := make([]*catalogmodel.MemoryRecallTrace, 0, len(items))
	for _, item := range items {
		if item == nil || item.WorkspaceID != query.WorkspaceID {
			return nil, "", common.ErrConflict
		}
		ret = append(ret, catalogmodel.CloneMemoryRecallTrace(item))
	}
	return ret, nextCursor, nil
}

func normalizedLimit(value, defaultLimit, maxLimit int) int {
	if value <= 0 {
		return defaultLimit
	}
	if value > maxLimit {
		return maxLimit
	}
	return value
}

func validateMemoryCommand(cmd catalogevents.CreateMemoryCommand) error {
	if cmd.MemoryID == "" ||
		cmd.WorkspaceID == "" ||
		strings.TrimSpace(cmd.SourceType) == "" ||
		strings.TrimSpace(cmd.MemoryType) == "" ||
		strings.TrimSpace(cmd.Summary) == "" {
		return common.ErrInvalidArgument
	}
	if !modulecommon.IsSupportedSourceType(cmd.SourceType) || !modulecommon.IsSupportedMemoryType(cmd.MemoryType) {
		return common.ErrInvalidArgument
	}
	if !modulecommon.IsWritableMemoryTypeForSource(cmd.SourceType, cmd.MemoryType) {
		return common.ErrInvalidArgument
	}
	if hasBlank(cmd.Tags) {
		return common.ErrInvalidArgument
	}
	if len(cmd.Vector) > modulecommon.MemoryVectorMaxDimension {
		return common.ErrInvalidArgument
	}
	for _, value := range cmd.Vector {
		if math.IsNaN(value) || math.IsInf(value, 0) {
			return common.ErrInvalidArgument
		}
	}
	if cmd.SourceType != modulecommon.MemorySourceUser && strings.TrimSpace(cmd.SourceRef) == "" {
		return common.ErrInvalidArgument
	}
	if cmd.SourceType == modulecommon.MemorySourceUser &&
		strings.TrimSpace(cmd.SourceRef) == "" &&
		cmd.MemoryType != modulecommon.MemoryTypeProjectContext &&
		cmd.MemoryType != modulecommon.MemoryTypeUserPreference {
		return common.ErrInvalidArgument
	}
	if modulecommon.ContainsSensitiveMemoryText(cmd.Summary, cmd.Content, cmd.EmbeddingText, strings.Join(cmd.Tags, " ")) {
		return common.ErrInvalidArgument
	}
	return nil
}

func memoryItemFromCommand(cmd catalogevents.CreateMemoryCommand) *catalogmodel.MemoryItem {
	return &catalogmodel.MemoryItem{
		ID:                  cmd.MemoryID,
		WorkspaceID:         cmd.WorkspaceID,
		RunID:               cmd.RunID,
		SourceType:          cmd.SourceType,
		SourceRef:           cmd.SourceRef,
		MemoryType:          cmd.MemoryType,
		Content:             cmd.Content,
		Summary:             cmd.Summary,
		Tags:                cloneStrings(cmd.Tags),
		Importance:          cmd.Importance,
		Confidence:          cmd.Confidence,
		Visibility:          cmd.Visibility,
		EmbeddingProviderID: cmd.EmbeddingProviderID,
		EmbeddingModel:      cmd.EmbeddingModel,
		EmbeddingText:       cmd.EmbeddingText,
		Vector:              cloneFloats(cmd.Vector),
	}
}

func cloneFloats(input []float64) []float64 {
	if input == nil {
		return nil
	}
	return append([]float64(nil), input...)
}
