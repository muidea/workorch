package configcore

import (
	"sort"
	"strings"

	webproviderconfig "github.com/muidea/workorch/internal/modules/blocks/web/pkg/providerconfig"
	"github.com/muidea/workorch/internal/pkg/workorchconfig"
	"github.com/muidea/workorch/internal/pkg/workorchdefinitioncontract"
	"github.com/muidea/workorch/internal/pkg/workorchprojectioncontract"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
	"github.com/muidea/workorch/internal/pkg/workorchruntimepolicy"
)

// source: read_configuration.go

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

// source: read_configuration_sections.go

func serverConfiguration(cfg workorchconfig.Config) workorchconfig.ServerConfig {
	return workorchconfig.ServerConfig{
		Addr:                  cfg.Server.Addr,
		ReadHeaderTimeout:     cfg.Server.ReadHeaderTimeout,
		ReadTimeout:           cfg.Server.ReadTimeout,
		WriteTimeout:          cfg.Server.WriteTimeout,
		IdleTimeout:           cfg.Server.IdleTimeout,
		ShutdownTimeout:       cfg.Server.ShutdownTimeout,
		DefaultDialogLanguage: strings.TrimSpace(cfg.Server.DefaultDialogLanguage),
	}
}

func repositoryConfiguration(cfg workorchconfig.Config) workorchconfig.RepositoryConfig {
	return workorchconfig.RepositoryConfig{
		Backend: cfg.Repository.Backend,
		DataDir: cfg.Repository.DataDir,
	}
}

func runtimeConfiguration(cfg workorchconfig.Config) workorchprojectioncontract.RuntimeConfiguration {
	policy := workorchruntimepolicy.NormalizeRuntimePolicy(workorchruntimepolicy.RuntimePolicy{
		MaxRuntimeRepairAttempts:                     cfg.Runtime.MaxRuntimeRepairAttempts,
		MaxProviderRetryAttempts:                     cfg.Runtime.MaxProviderRetryAttempts,
		MaxContractViolationRetriesPerStep:           cfg.Runtime.MaxContractViolationRetriesPerStep,
		MaxContractViolationRetriesPerRun:            cfg.Runtime.MaxContractViolationRetriesPerRun,
		MaxRepeatedContractViolationSignature:        cfg.Runtime.MaxRepeatedContractViolationSignature,
		MaxConsecutiveContractViolationNoShapeChange: cfg.Runtime.MaxConsecutiveContractViolationNoShapeChange,
	})
	return workorchprojectioncontract.RuntimeConfiguration{
		DefaultSoulID:                                strings.TrimSpace(cfg.Runtime.DefaultSoulID),
		MaxRuntimeRepairAttempts:                     policy.MaxRuntimeRepairAttempts,
		MaxProviderRetryAttempts:                     policy.MaxProviderRetryAttempts,
		MaxContractViolationRetriesPerStep:           policy.MaxContractViolationRetriesPerStep,
		MaxContractViolationRetriesPerRun:            policy.MaxContractViolationRetriesPerRun,
		MaxRepeatedContractViolationSignature:        policy.MaxRepeatedContractViolationSignature,
		MaxConsecutiveContractViolationNoShapeChange: policy.MaxConsecutiveContractViolationNoShapeChange,
		ShellCommandTimeout:                          runtimeShellCommandTimeout(cfg.Runtime.ShellCommandTimeout),
		Git:                                          runtimeGitConfiguration(cfg.Runtime.Git),
		LLMOutput:                                    runtimeLLMOutputConfiguration(cfg.Runtime.LLMOutput),
	}
}

func governanceConfiguration(cfg workorchconfig.Config) workorchprojectioncontract.GovernanceConfiguration {
	return workorchprojectioncontract.GovernanceConfiguration{
		AutoTicket: workorchprojectioncontract.GovernanceAutoTicketConfiguration{
			Enabled:       isEnabled(cfg.Governance.AutoTicket.Enabled),
			MinConfidence: cfg.Governance.AutoTicket.MinConfidence,
			MaxPerRun:     cfg.Governance.AutoTicket.MaxPerRun,
		},
		AutoApproval: workorchprojectioncontract.GovernanceAutoApprovalConfiguration{
			Enabled:             isEnabled(cfg.Governance.AutoApproval.Enabled),
			MinConfidence:       cfg.Governance.AutoApproval.MinConfidence,
			MaxPerRun:           cfg.Governance.AutoApproval.MaxPerRun,
			AllowReadOnly:       isEnabled(cfg.Governance.AutoApproval.AllowReadOnly),
			AllowWorkspaceWrite: isEnabled(cfg.Governance.AutoApproval.AllowWorkspaceWrite),
			RequireHumanFor:     append([]string(nil), cfg.Governance.AutoApproval.RequireHumanFor...),
		},
		Budget: cfg.Governance.Budget,
	}
}

// source: read_configuration_websearch_providers.go

func webSearchProviderConfigurations(cfg workorchconfig.Config) (string, []workorchprojectioncontract.WebSearchProviderConfiguration, error) {
	defaultProviderID, providerConfigs, err := webproviderconfig.LoadProviderConfigs(cfg.WebSearch.DefaultProvider, cfg.WebSearchProviderValueSets())
	if err != nil {
		return "", nil, err
	}
	providers := make([]workorchprojectioncontract.WebSearchProviderConfiguration, 0, len(providerConfigs))
	for id, providerConfig := range providerConfigs {
		rawProvider := cfg.WebSearch.Providers[id]
		providers = append(providers, workorchprojectioncontract.WebSearchProviderConfiguration{
			ID:               id,
			Provider:         providerConfig.Provider,
			SearchEndpoint:   providerConfig.SearchEndpoint,
			Headers:          cloneStringMap(rawProvider.Headers),
			Timeout:          rawProvider.Timeout,
			MaxResults:       rawProvider.MaxResults,
			MaxFetchBytes:    rawProvider.MaxFetchBytes,
			MaxRedirects:     rawProvider.MaxRedirects,
			AllowDomains:     append([]string(nil), rawProvider.AllowDomains...),
			DenyDomains:      append([]string(nil), rawProvider.DenyDomains...),
			Disabled:         rawProvider.Disabled != nil && *rawProvider.Disabled,
			Ready:            !providerConfig.Unavailable,
			Reason:           providerConfig.UnavailableReason,
			Default:          id == defaultProviderID,
			APIKeyConfigured: rawProvider.APIKey != "",
		})
	}
	sort.Slice(providers, func(i, j int) bool {
		if providers[i].Default != providers[j].Default {
			return providers[i].Default
		}
		return providers[i].ID < providers[j].ID
	})
	return defaultProviderID, providers, nil
}
