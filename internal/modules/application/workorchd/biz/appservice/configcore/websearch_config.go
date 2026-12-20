package configcore

import (
	"fmt"
	"strings"

	webcommon "github.com/muidea/workorch/internal/modules/blocks/web/pkg/common"
	webproviderconfig "github.com/muidea/workorch/internal/modules/blocks/web/pkg/providerconfig"
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/workorchconfig"
	"github.com/muidea/workorch/internal/pkg/workorchprojectioncontract"
)

// source: websearch_clone_helpers.go

func cloneWebSearchProviderConfigs(source map[string]workorchconfig.WebSearchProviderConfig) map[string]workorchconfig.WebSearchProviderConfig {
	if len(source) == 0 {
		return map[string]workorchconfig.WebSearchProviderConfig{}
	}
	ret := make(map[string]workorchconfig.WebSearchProviderConfig, len(source))
	for id, provider := range source {
		ret[id] = cloneWebSearchProviderConfig(provider)
	}
	return ret
}

func cloneWebSearchProviderConfig(source workorchconfig.WebSearchProviderConfig) workorchconfig.WebSearchProviderConfig {
	return workorchconfig.WebSearchProviderConfig{
		Provider:       source.Provider,
		SearchEndpoint: source.SearchEndpoint,
		APIKey:         source.APIKey,
		Headers:        cloneStringMap(source.Headers),
		Timeout:        source.Timeout,
		MaxResults:     source.MaxResults,
		MaxFetchBytes:  source.MaxFetchBytes,
		MaxRedirects:   source.MaxRedirects,
		AllowDomains:   append([]string(nil), source.AllowDomains...),
		DenyDomains:    append([]string(nil), source.DenyDomains...),
		Disabled:       cloneBoolPtr(source.Disabled),
	}
}

func cloneStringMap(input map[string]string) map[string]string {
	if len(input) == 0 {
		return nil
	}
	ret := make(map[string]string, len(input))
	for key, value := range input {
		ret[key] = value
	}
	return ret
}

// source: websearch_provider_templates.go

func DefaultWebSearchProviderTemplates() []workorchprojectioncontract.WebSearchProviderTemplate {
	return []workorchprojectioncontract.WebSearchProviderTemplate{
		{
			TemplateID:    webcommon.ProviderHTTP,
			Name:          "HTTP Web Search Provider",
			Description:   "web/search 使用同源 HTTP provider；web/fetch 由 Web owner 在 DNS/redirect/SSRF 治理后直接读取并生成有界证据。",
			ID:            "web-http-main",
			Provider:      webcommon.ProviderHTTP,
			Timeout:       "20s",
			MaxResults:    8,
			MaxFetchBytes: 262144,
			MaxRedirects:  3,
		},
	}
}

// source: websearch_provider_update_fields.go

func applyWebSearchProviderUpdateFields(next *workorchconfig.WebSearchProviderConfig, update UpdateWebSearchProviderConfiguration) {
	if update.Provider != nil {
		next.Provider = strings.TrimSpace(*update.Provider)
	}
	if update.SearchEndpoint != nil {
		next.SearchEndpoint = strings.TrimSpace(*update.SearchEndpoint)
	}
	if update.APIKey != nil {
		if apiKey := strings.TrimSpace(*update.APIKey); apiKey != "" {
			next.APIKey = apiKey
		}
	}
	if update.Headers != nil {
		next.Headers = cloneStringMap(update.Headers)
	}
	if update.Timeout != nil {
		next.Timeout = strings.TrimSpace(*update.Timeout)
	}
	if update.MaxResults != nil {
		next.MaxResults = *update.MaxResults
	}
	if update.MaxFetchBytes != nil {
		next.MaxFetchBytes = *update.MaxFetchBytes
	}
	if update.MaxRedirects != nil {
		next.MaxRedirects = *update.MaxRedirects
	}
	if update.AllowDomains != nil {
		next.AllowDomains = normalizedProviderOperations(update.AllowDomains)
	}
	if update.DenyDomains != nil {
		next.DenyDomains = normalizedProviderOperations(update.DenyDomains)
	}
	if update.Disabled != nil {
		next.Disabled = boolPtr(*update.Disabled)
	} else if next.Disabled == nil {
		next.Disabled = boolPtr(false)
	}
}

// source: websearch_provider_updates.go

func updatedWebSearchProviders(existing map[string]workorchconfig.WebSearchProviderConfig, updates []UpdateWebSearchProviderConfiguration) (map[string]workorchconfig.WebSearchProviderConfig, error) {
	ret := make(map[string]workorchconfig.WebSearchProviderConfig, len(updates))
	for _, update := range updates {
		id := strings.TrimSpace(update.ID)
		if id == "" {
			return nil, fmt.Errorf("%w: Web Search provider id is required", common.ErrInvalidArgument)
		}
		if _, exists := ret[id]; exists {
			return nil, fmt.Errorf("%w: duplicate Web Search provider id %q", common.ErrInvalidArgument, id)
		}
		next := cloneWebSearchProviderConfig(existing[id])
		applyWebSearchProviderUpdateFields(&next, update)
		ret[id] = next
	}
	return ret, nil
}

// source: websearch_update.go

func UpdateWebSearchConfiguration(cmd UpdateWebSearchConfigurationCommand) (workorchprojectioncontract.ServiceConfiguration, error) {
	cfg, err := workorchconfig.Persisted()
	if err != nil {
		return workorchprojectioncontract.ServiceConfiguration{}, err
	}
	providers := cloneWebSearchProviderConfigs(cfg.WebSearch.Providers)
	if cmd.Providers != nil {
		providers, err = updatedWebSearchProviders(cfg.WebSearch.Providers, *cmd.Providers)
		if err != nil {
			return workorchprojectioncontract.ServiceConfiguration{}, err
		}
	}
	if len(providers) == 0 {
		cfg.WebSearch.DefaultProvider = ""
		cfg.WebSearch.Providers = map[string]workorchconfig.WebSearchProviderConfig{}
		if err := workorchconfig.Save(cfg); err != nil {
			return workorchprojectioncontract.ServiceConfiguration{}, err
		}
		if err := workorchconfig.Reload(); err != nil {
			return workorchprojectioncontract.ServiceConfiguration{}, err
		}
		return ReadServiceConfiguration()
	}
	defaultProviderID, err := validatedDefaultWebSearchProviderID(cfg.WebSearch.DefaultProvider, cmd.DefaultProviderID, providers)
	if err != nil {
		return workorchprojectioncontract.ServiceConfiguration{}, err
	}
	cfg.WebSearch.DefaultProvider = defaultProviderID
	cfg.WebSearch.Providers = providers
	if err := workorchconfig.Save(cfg); err != nil {
		return workorchprojectioncontract.ServiceConfiguration{}, err
	}
	if err := workorchconfig.Reload(); err != nil {
		return workorchprojectioncontract.ServiceConfiguration{}, err
	}
	return ReadServiceConfiguration()
}

// source: websearch_update_defaults.go

func validatedDefaultWebSearchProviderID(existing string, update *string, providers map[string]workorchconfig.WebSearchProviderConfig) (string, error) {
	defaultProviderID := strings.TrimSpace(existing)
	if update != nil {
		defaultProviderID = strings.TrimSpace(*update)
	}
	if defaultProviderID == "" {
		return "", fmt.Errorf("%w: defaultProviderId is required", common.ErrInvalidArgument)
	}
	if _, ok := providers[defaultProviderID]; !ok {
		return "", fmt.Errorf("%w: defaultProviderId must reference a Web Search provider", common.ErrInvalidArgument)
	}
	if _, loaded, err := webproviderconfig.LoadProviderConfigs(defaultProviderID, workorchconfig.Config{
		WebSearch: workorchconfig.WebSearchConfig{
			DefaultProvider: defaultProviderID,
			Providers:       providers,
		},
	}.WebSearchProviderValueSets()); err != nil {
		return "", err
	} else if provider := loaded[defaultProviderID]; provider.Unavailable {
		return "", fmt.Errorf("%w: defaultProviderId references an unavailable Web Search provider: %s", common.ErrInvalidArgument, provider.UnavailableReason)
	}
	return defaultProviderID, nil
}

// source: websearch_update_types.go

type UpdateWebSearchConfigurationCommand struct {
	DefaultProviderID *string                                 `json:"defaultProviderId,omitempty"`
	Providers         *[]UpdateWebSearchProviderConfiguration `json:"providers,omitempty"`
}

type UpdateWebSearchProviderConfiguration struct {
	ID             string            `json:"id"`
	Provider       *string           `json:"provider,omitempty"`
	SearchEndpoint *string           `json:"searchEndpoint,omitempty"`
	Headers        map[string]string `json:"headers,omitempty"`
	APIKey         *string           `json:"apiKey,omitempty"`
	Timeout        *string           `json:"timeout,omitempty"`
	MaxResults     *int              `json:"maxResults,omitempty"`
	MaxFetchBytes  *int64            `json:"maxFetchBytes,omitempty"`
	MaxRedirects   *int              `json:"maxRedirects,omitempty"`
	AllowDomains   []string          `json:"allowDomains,omitempty"`
	DenyDomains    []string          `json:"denyDomains,omitempty"`
	Disabled       *bool             `json:"disabled,omitempty"`
}
