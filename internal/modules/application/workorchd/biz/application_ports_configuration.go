package biz

import (
	"context"
	"errors"

	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/configcore"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/runtimecore"
	"github.com/muidea/workorch/internal/pkg/workorchdefinitioncontract"
	"github.com/muidea/workorch/internal/pkg/workorchprojectioncontract"
)

func (p *runtimeApplicationPorts) configureConfigurationPorts() {
	ports := &p.ports
	ports.Configuration.ReadConfiguration = appservice.ReadServiceConfiguration
	ports.Configuration.UpdateServerConfiguration = appservice.UpdateServerConfiguration
	ports.Configuration.UpdateRuntimeConfiguration = appservice.UpdateRuntimeConfiguration
	ports.Configuration.UpdateLLMConfiguration = func(ctx context.Context, cmd configcore.UpdateLLMConfigurationCommand) (workorchprojectioncontract.ServiceConfiguration, error) {
		var ret workorchprojectioncontract.ServiceConfiguration
		err := p.withSession(ctx, func(session *runtimecore.Session) error {
			var err error
			ret, err = appservice.UpdateLLMConfigurationWithSession(ctx, session, cmd)
			return err
		})
		if errors.Is(err, errRuntimeComponentUnavailable) {
			return appservice.UpdateLLMConfiguration(cmd)
		}
		return ret, err
	}
	ports.Configuration.UpdateWebSearchConfiguration = appservice.UpdateWebSearchConfiguration
	ports.Configuration.GetLLMModelCatalog = func(ctx context.Context) (workorchdefinitioncontract.ProviderCatalogSummary, error) {
		var ret workorchdefinitioncontract.ProviderCatalogSummary
		err := p.withSession(ctx, func(session *runtimecore.Session) error {
			var err error
			ret, err = appservice.GetLLMModelCatalogWithSession(ctx, session)
			return err
		})
		return ret, err
	}
	ports.Configuration.RefreshLLMModelCatalog = func(ctx context.Context) (workorchdefinitioncontract.ProviderCatalogSummary, error) {
		var ret workorchdefinitioncontract.ProviderCatalogSummary
		err := p.withSession(ctx, func(session *runtimecore.Session) error {
			var err error
			ret, err = appservice.RefreshLLMModelCatalogWithSession(ctx, session)
			return err
		})
		return ret, err
	}
	ports.Configuration.ReadConfigurationWithCatalog = func(ctx context.Context) (workorchprojectioncontract.ServiceConfiguration, error) {
		var ret workorchprojectioncontract.ServiceConfiguration
		err := p.withSession(ctx, func(session *runtimecore.Session) error {
			var err error
			ret, err = appservice.ReadServiceConfigurationWithCatalogWithSession(ctx, session)
			return err
		})
		return ret, err
	}
	ports.Workspace.Validate = func(ctx context.Context, _, _ string) error {
		return p.withSession(ctx, func(session *runtimecore.Session) error {
			_, err := session.Exports()
			return err
		})
	}
}
