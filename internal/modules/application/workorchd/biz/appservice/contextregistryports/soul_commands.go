package contextregistryports

import (
	"context"
	"strings"

	magicevent "github.com/muidea/magicCommon/event"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/contextregistrycore"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/ownerevent"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/ownerreadports"
	soulevents "github.com/muidea/workorch/internal/modules/blocks/catalog/pkg/events"
	soulmodel "github.com/muidea/workorch/internal/modules/blocks/catalog/pkg/models"
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/workorchdefinitioncontract"
	"github.com/muidea/workorch/internal/pkg/workorchdeps"
	"github.com/muidea/workorch/internal/pkg/workorchprojectioncontract"
)

func CreateSoul(ctx context.Context, hub magicevent.Hub, cmd workorchdefinitioncontract.SoulMutation) (workorchdefinitioncontract.Soul, error) {
	if hub == nil {
		return workorchdefinitioncontract.Soul{}, common.ErrInvalidArgument
	}
	event := magicevent.NewEventWithContext(soulevents.TopicSoulCommandCreate, sourceModule, soulevents.CommandDestination, magicevent.NewHeader(), ctx, soulevents.CreateSoulCommand(soulCommandFromMutation(cmd)))
	ownerevent.BindLane(event, soulevents.Contracts(), soulevents.TopicSoulCommandCreate, "soul", cmd.ID, "", "", "")
	result, err := ownerevent.Result[soulevents.CreateSoulResult](hub.Send(event), soulevents.TopicSoulCommandCreate)
	if err != nil {
		return workorchdefinitioncontract.Soul{}, err
	}
	return soulFromRecord(result.Soul)
}

func UpdateSoul(ctx context.Context, hub magicevent.Hub, cmd workorchdefinitioncontract.SoulMutation) (workorchdefinitioncontract.Soul, error) {
	if hub == nil {
		return workorchdefinitioncontract.Soul{}, common.ErrInvalidArgument
	}
	event := magicevent.NewEventWithContext(soulevents.TopicSoulCommandUpdate, sourceModule, soulevents.CommandDestination, magicevent.NewHeader(), ctx, soulevents.UpdateSoulCommand(soulCommandFromMutation(cmd)))
	ownerevent.BindLane(event, soulevents.Contracts(), soulevents.TopicSoulCommandUpdate, "soul", cmd.ID, "", "", "")
	result, err := ownerevent.Result[soulevents.UpdateSoulResult](hub.Send(event), soulevents.TopicSoulCommandUpdate)
	if err != nil {
		return workorchdefinitioncontract.Soul{}, err
	}
	return soulFromRecord(result.Soul)
}

func UpdateSoulByID(ctx context.Context, hub magicevent.Hub, soulID string, cmd workorchdefinitioncontract.SoulMutation) (workorchdefinitioncontract.Soul, error) {
	soulID = strings.TrimSpace(soulID)
	cmd.ID = strings.TrimSpace(cmd.ID)
	if soulID == "" {
		return workorchdefinitioncontract.Soul{}, common.ErrInvalidArgument
	}
	if cmd.ID != "" && cmd.ID != soulID {
		return workorchdefinitioncontract.Soul{}, common.ErrInvalidArgument
	}
	cmd.ID = soulID
	return UpdateSoul(ctx, hub, cmd)
}

func DeleteSoul(ctx context.Context, hub magicevent.Hub, soulID string) error {
	soulID = strings.TrimSpace(soulID)
	if hub == nil || soulID == "" {
		return common.ErrInvalidArgument
	}
	event := magicevent.NewEventWithContext(soulevents.TopicSoulCommandDelete, sourceModule, soulevents.CommandDestination, magicevent.NewHeader(), ctx, soulevents.DeleteSoulCommand{SoulID: common.SoulID(soulID)})
	ownerevent.BindLane(event, soulevents.Contracts(), soulevents.TopicSoulCommandDelete, "soul", soulID, "", "", "")
	result, err := ownerevent.Result[soulevents.DeleteSoulResult](hub.Send(event), soulevents.TopicSoulCommandDelete)
	if err != nil {
		return err
	}
	if !result.Deleted || result.SoulID != common.SoulID(soulID) {
		return common.ErrConflict
	}
	return nil
}

func ReadSoul(ctx context.Context, hub magicevent.Hub, soulID string) (workorchdefinitioncontract.Soul, error) {
	if hub == nil {
		return workorchdefinitioncontract.Soul{}, common.ErrInvalidArgument
	}
	views, err := workorchdeps.ResolveDisplayReadViews(hub, workorchdeps.ConsumerWorkorchD)
	if err != nil {
		return workorchdefinitioncontract.Soul{}, err
	}
	if views.Catalog == nil {
		return workorchdefinitioncontract.Soul{}, common.ErrNotFound
	}
	item, err := views.Catalog.GetSoul(ctx, common.SoulID(soulID))
	if err != nil {
		return workorchdefinitioncontract.Soul{}, err
	}
	return soulFromReadRecord(item), nil
}

func ReadSoulRecord(ctx context.Context, hub magicevent.Hub, soulID common.SoulID) (*soulmodel.Soul, error) {
	return ownerreadports.ReadSoulByOwnerCommand(ctx, hub, soulID)
}

func ListSouls(ctx context.Context, hub magicevent.Hub) ([]workorchdefinitioncontract.Soul, error) {
	if hub == nil {
		return nil, common.ErrInvalidArgument
	}
	views, err := workorchdeps.ResolveDisplayReadViews(hub, workorchdeps.ConsumerWorkorchD)
	if err != nil {
		return nil, err
	}
	if views.Catalog == nil {
		return nil, common.ErrNotFound
	}
	items, err := views.Catalog.ListSouls(ctx)
	if err != nil {
		return nil, err
	}
	ret := make([]workorchdefinitioncontract.Soul, 0, len(items))
	for _, item := range items {
		ret = append(ret, soulFromReadRecord(item))
	}
	return ret, nil
}

func soulFromReadRecord(item workorchprojectioncontract.SoulRecord) workorchdefinitioncontract.Soul {
	cloned := item.Clone()
	return workorchdefinitioncontract.Soul{
		ID:                          string(cloned.ID),
		Revision:                    cloned.Revision,
		ContentHash:                 cloned.ContentHash,
		SourceProvenance:            cloned.SourceProvenance,
		Name:                        cloned.Name,
		Description:                 cloned.Description,
		BusinessDomains:             cloned.BusinessDomains,
		SoulMD:                      cloned.SoulMD,
		AllowedSkillRefs:            cloned.AllowedSkillRefs,
		AllowedMCPServerRefs:        cloned.AllowedMCPServerRefs,
		AllowedCapabilityRefs:       cloned.AllowedCapabilityRefs,
		AllowedCapabilityCategories: cloned.AllowedCapabilityCategories,
		AllowedToolKinds:            cloned.AllowedToolKinds,
	}
}

func soulFromRecord(item *soulmodel.Soul) (workorchdefinitioncontract.Soul, error) {
	if item == nil {
		return workorchdefinitioncontract.Soul{}, common.ErrInvalidArgument
	}
	return contextregistrycore.MapSoul(item), nil
}
