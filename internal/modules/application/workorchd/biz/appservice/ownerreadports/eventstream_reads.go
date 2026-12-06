package ownerreadports

import (
	"context"

	magicevent "github.com/muidea/magicCommon/event"
	eventstreamevents "github.com/muidea/workorch/internal/modules/blocks/eventstream/pkg/events"
	eventstreammodel "github.com/muidea/workorch/internal/modules/blocks/eventstream/pkg/models"
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/workorchdeps"
	"github.com/muidea/workorch/internal/pkg/workorchprojectioncontract"
)

func ListEventRecordsByOwnerCommand(ctx context.Context, hub magicevent.Hub, query workorchprojectioncontract.EventRecordQuery) ([]*eventstreammodel.EventRecord, error) {
	if hub == nil {
		return nil, common.ErrInvalidArgument
	}
	views, err := workorchdeps.ResolveDisplayReadViews(hub, workorchdeps.ConsumerWorkorchD)
	if err != nil {
		return nil, err
	}
	if views.EventStream == nil {
		return nil, common.ErrNotFound
	}
	records, err := views.EventStream.ListEvents(ctx, query.Normalized())
	if err != nil {
		return nil, err
	}
	items := make([]*eventstreammodel.EventRecord, 0, len(records))
	for _, record := range records {
		data := eventstreamevents.EventRecordData(record)
		items = append(items, data.Model())
	}
	return items, nil
}
