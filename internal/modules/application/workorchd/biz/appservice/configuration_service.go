package appservice

import (
	"context"

	magicevent "github.com/muidea/magicCommon/event"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/configcore"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/runtimecore"
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/workorchdefinitioncontract"
	"github.com/muidea/workorch/internal/pkg/workorchprojectioncontract"
)

func ReadServiceConfiguration() (workorchprojectioncontract.ServiceConfiguration, error) {
	return configcore.ReadServiceConfiguration()
}

func DefaultWebSearchProviderTemplates() []workorchprojectioncontract.WebSearchProviderTemplate {
	return configcore.DefaultWebSearchProviderTemplates()
}

func UpdateServerConfiguration(cmd configcore.UpdateServerConfigurationCommand) (workorchprojectioncontract.ServiceConfiguration, error) {
	return configcore.UpdateServerConfiguration(cmd)
}

func UpdateRuntimeConfiguration(cmd configcore.UpdateRuntimeConfigurationCommand) (workorchprojectioncontract.ServiceConfiguration, error) {
	return configcore.UpdateRuntimeConfiguration(cmd)
}

func UpdateLLMConfiguration(cmd configcore.UpdateLLMConfigurationCommand) (workorchprojectioncontract.ServiceConfiguration, error) {
	return configcore.UpdateLLMConfiguration(cmd)
}

func UpdateLLMConfigurationWithHub(ctx context.Context, hub magicevent.Hub, cmd configcore.UpdateLLMConfigurationCommand) (workorchprojectioncontract.ServiceConfiguration, error) {
	return configcore.UpdateLLMConfigurationWithHub(ctx, hub, cmd)
}

func UpdateLLMConfigurationWithSession(ctx context.Context, session *runtimecore.Session, cmd configcore.UpdateLLMConfigurationCommand) (workorchprojectioncontract.ServiceConfiguration, error) {
	if session == nil {
		return workorchprojectioncontract.ServiceConfiguration{}, common.ErrInvalidArgument
	}
	hub, err := session.RequiredCommandHub()
	if err != nil {
		return workorchprojectioncontract.ServiceConfiguration{}, err
	}
	return UpdateLLMConfigurationWithHub(ctx, hub, cmd)
}

func UpdateWebSearchConfiguration(cmd configcore.UpdateWebSearchConfigurationCommand) (workorchprojectioncontract.ServiceConfiguration, error) {
	return configcore.UpdateWebSearchConfiguration(cmd)
}

func GetLLMModelCatalog(ctx context.Context, hub magicevent.Hub) (workorchdefinitioncontract.ProviderCatalogSummary, error) {
	return configcore.GetLLMModelCatalog(ctx, hub)
}

func GetLLMModelCatalogWithSession(ctx context.Context, session *runtimecore.Session) (workorchdefinitioncontract.ProviderCatalogSummary, error) {
	if session == nil {
		return workorchdefinitioncontract.ProviderCatalogSummary{}, common.ErrInvalidArgument
	}
	hub, err := session.RequiredCommandHub()
	if err != nil {
		return workorchdefinitioncontract.ProviderCatalogSummary{}, err
	}
	return GetLLMModelCatalog(ctx, hub)
}

func RefreshLLMModelCatalog(ctx context.Context, hub magicevent.Hub) (workorchdefinitioncontract.ProviderCatalogSummary, error) {
	return configcore.RefreshLLMModelCatalog(ctx, hub)
}

func RefreshLLMModelCatalogWithSession(ctx context.Context, session *runtimecore.Session) (workorchdefinitioncontract.ProviderCatalogSummary, error) {
	if session == nil {
		return workorchdefinitioncontract.ProviderCatalogSummary{}, common.ErrInvalidArgument
	}
	hub, err := session.RequiredCommandHub()
	if err != nil {
		return workorchdefinitioncontract.ProviderCatalogSummary{}, err
	}
	return RefreshLLMModelCatalog(ctx, hub)
}

func ReadServiceConfigurationWithCatalog(ctx context.Context, hub magicevent.Hub) (workorchprojectioncontract.ServiceConfiguration, error) {
	return configcore.ReadServiceConfigurationWithCatalog(ctx, hub)
}

func ReadServiceConfigurationWithCatalogWithSession(ctx context.Context, session *runtimecore.Session) (workorchprojectioncontract.ServiceConfiguration, error) {
	if session == nil {
		return workorchprojectioncontract.ServiceConfiguration{}, common.ErrInvalidArgument
	}
	hub, err := session.RequiredCommandHub()
	if err != nil {
		return workorchprojectioncontract.ServiceConfiguration{}, err
	}
	return ReadServiceConfigurationWithCatalog(ctx, hub)
}
