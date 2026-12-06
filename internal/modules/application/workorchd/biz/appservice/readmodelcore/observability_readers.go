package readmodelcore

import (
	"context"

	memorymodel "github.com/muidea/workorch/internal/modules/blocks/catalog/pkg/models"
	eventstreammodel "github.com/muidea/workorch/internal/modules/blocks/eventstream/pkg/models"
	"github.com/muidea/workorch/internal/pkg/workorchprojectioncontract"
)

type EventRecordReader interface {
	List(context.Context, workorchprojectioncontract.EventRecordQuery) ([]*eventstreammodel.EventRecord, error)
}

type MemoryRecallTraceReader interface {
	List(context.Context, workorchprojectioncontract.MemoryRecallTraceQuery) ([]*memorymodel.MemoryRecallTrace, error)
}
