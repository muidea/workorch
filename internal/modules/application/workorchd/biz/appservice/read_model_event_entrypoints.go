package appservice

import (
	"context"

	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/readmodelports"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/runtimecore"
	projectioncontract "github.com/muidea/workorch/internal/pkg/workorchprojectioncontract"
)

func ListMemoryRecallTracesWithSession(ctx context.Context, session *runtimecore.Session, query projectioncontract.MemoryRecallTraceQuery) (ret []projectioncontract.MemoryRecallTrace, err error) {
	return withReadModelSession(ctx, session, func(ctx context.Context, deps readModelDependencies) ([]projectioncontract.MemoryRecallTrace, error) {
		return readmodelports.MemoryRecallTraces(ctx, deps.memoryRecalls, query)
	})
}

func ListEventRecordsWithSession(ctx context.Context, session *runtimecore.Session, query projectioncontract.EventRecordQuery) (ret []projectioncontract.EventRecord, err error) {
	return withReadModelSession(ctx, session, func(ctx context.Context, deps readModelDependencies) ([]projectioncontract.EventRecord, error) {
		return readmodelports.EventRecords(ctx, deps.eventRecords, query)
	})
}
