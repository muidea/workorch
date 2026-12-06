package repository

import (
	"context"

	memorymodel "github.com/muidea/workorch/internal/modules/blocks/catalog/pkg/models"
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/workorchprojectioncontract"
)

type MemoryRecallTraceRepository interface {
	Create(context.Context, *memorymodel.MemoryRecallTrace) error
	Upsert(context.Context, *memorymodel.MemoryRecallTrace) error
	Get(context.Context, common.MemoryRecallTraceID) (*memorymodel.MemoryRecallTrace, error)
	List(context.Context, workorchprojectioncontract.MemoryRecallTraceQuery) ([]*memorymodel.MemoryRecallTrace, error)
	Delete(context.Context, common.MemoryRecallTraceID) error
}
