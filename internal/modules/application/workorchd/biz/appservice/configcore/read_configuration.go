package configcore

import (
	"strings"

	"github.com/muidea/workorch/internal/pkg/workorchconfig"
	"github.com/muidea/workorch/internal/pkg/workorchdefinitioncontract"
	"github.com/muidea/workorch/internal/pkg/workorchprojectioncontract"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

func ReadServiceConfiguration() (workorchprojectioncontract.ServiceConfiguration, error) {
	cfg, err := workorchconfig.Current()
	if err != nil {
		return workorchprojectioncontract.ServiceConfiguration{}, err
	}
	persisted, err := workorchconfig.Persisted()
	if err != nil {
		return workorchprojectioncontract.ServiceConfiguration{}, err
	}
	cfg.LLM = persisted.LLM
	defaultWebProviderID, webProviders, err := webSearchProviderConfigurations(cfg)
	if err != nil {
		return workorchprojectioncontract.ServiceConfiguration{}, err
	}
	item := workorchprojectioncontract.ServiceConfiguration{
		Server:     serverConfiguration(cfg),
		Repository: repositoryConfiguration(cfg),
		Runtime:    runtimeConfiguration(cfg),
		LLM:        llmConfigurationView(cfg.LLM, workorchdefinitioncontract.ProviderCatalogSummary{ProviderID: runtimecontract.BuiltinAIProxyProviderID, State: "empty"}),
		WebSearch: workorchprojectioncontract.WebSearchConfiguration{
			DefaultProviderID: defaultWebProviderID,
			Providers:         webProviders,
			ProviderTemplates: DefaultWebSearchProviderTemplates(),
		},
		Governance: governanceConfiguration(cfg),
	}
	return item, nil
}

func llmConfigurationView(cfg workorchconfig.LLMConfig, catalog workorchdefinitioncontract.ProviderCatalogSummary) workorchprojectioncontract.LLMConfiguration {
	var defaultEmbedding *runtimecontract.ProviderModelTarget
	if cfg.DefaultEmbedding != nil {
		target := cfg.DefaultEmbedding.ToRuntimeTarget()
		defaultEmbedding = &target
	}
	return workorchprojectioncontract.LLMConfiguration{
		AIProxy: workorchprojectioncontract.AIProxyConfigurationView{
			BaseURL:                 cfg.AIProxy.BaseURL,
			APIKeyConfigured:        strings.TrimSpace(cfg.AIProxy.APIKey) != "",
			Timeout:                 cfg.AIProxy.Timeout,
			CatalogRequestTimeout:   cfg.AIProxy.CatalogRequestTimeout,
			CatalogTTL:              cfg.AIProxy.CatalogTTL,
			CatalogMaxStaleAge:      cfg.AIProxy.CatalogMaxStaleAge,
			MaxCatalogResponseBytes: cfg.AIProxy.MaxCatalogResponseBytes,
			MaxCatalogModels:        cfg.AIProxy.MaxCatalogModels,
		},
		DefaultChat:      cfg.DefaultChat.ToRuntimeTarget(),
		DefaultEmbedding: defaultEmbedding,
		Budget:           cfg.Budget,
		Catalog:          catalog,
	}
}
