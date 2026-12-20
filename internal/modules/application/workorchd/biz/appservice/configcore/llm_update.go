package configcore

import (
	"context"
	"fmt"
	"strings"

	magicevent "github.com/muidea/magicCommon/event"
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/workorchconfig"
	"github.com/muidea/workorch/internal/pkg/workorchprojectioncontract"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

// source: llm_update.go

func UpdateLLMConfiguration(cmd UpdateLLMConfigurationCommand) (workorchprojectioncontract.ServiceConfiguration, error) {
	cfg, err := workorchconfig.Persisted()
	if err != nil {
		return workorchprojectioncontract.ServiceConfiguration{}, err
	}
	next := cfg.LLM
	if cmd.APIKey != nil && strings.TrimSpace(*cmd.APIKey) != "" {
		next.AIProxy.APIKey = strings.TrimSpace(*cmd.APIKey)
	}
	if cmd.DefaultChatModelID != nil {
		modelID := strings.TrimSpace(*cmd.DefaultChatModelID)
		if modelID == "" {
			return workorchprojectioncontract.ServiceConfiguration{}, fmt.Errorf("%w: defaultChatModelId is required when supplied", common.ErrInvalidArgument)
		}
		next.DefaultChat = workorchconfig.ProviderModelTargetConfig{
			ProviderID: runtimecontract.BuiltinAIProxyProviderID,
			ModelID:    modelID,
		}
	}
	if cmd.ClearDefaultEmbedding {
		if cmd.DefaultEmbeddingModelID != nil && strings.TrimSpace(*cmd.DefaultEmbeddingModelID) != "" {
			return workorchprojectioncontract.ServiceConfiguration{}, fmt.Errorf("%w: clearDefaultEmbedding cannot be combined with defaultEmbeddingModelId", common.ErrInvalidArgument)
		}
		next.DefaultEmbedding = nil
	} else if cmd.DefaultEmbeddingModelID != nil {
		modelID := strings.TrimSpace(*cmd.DefaultEmbeddingModelID)
		if modelID == "" {
			return workorchprojectioncontract.ServiceConfiguration{}, fmt.Errorf("%w: defaultEmbeddingModelId is required when supplied", common.ErrInvalidArgument)
		}
		target := workorchconfig.ProviderModelTargetConfig{
			ProviderID: runtimecontract.BuiltinAIProxyProviderID,
			ModelID:    modelID,
		}
		next.DefaultEmbedding = &target
	}
	if cmd.Budget != nil {
		if cmd.Budget.ContextUtilizationRatio != nil {
			next.Budget.ContextUtilizationRatio = *cmd.Budget.ContextUtilizationRatio
		}
		if cmd.Budget.EstimatedTokensPerByte != nil {
			next.Budget.EstimatedTokensPerByte = *cmd.Budget.EstimatedTokensPerByte
		}
	}
	normalized, err := workorchconfig.NormalizeLLMConfig(next)
	if err != nil {
		return workorchprojectioncontract.ServiceConfiguration{}, err
	}
	cfg.LLM = normalized
	if err := workorchconfig.Save(cfg); err != nil {
		return workorchprojectioncontract.ServiceConfiguration{}, err
	}
	if err := workorchconfig.Reload(); err != nil {
		return workorchprojectioncontract.ServiceConfiguration{}, err
	}
	return ReadServiceConfiguration()
}

func UpdateLLMConfigurationWithHub(ctx context.Context, hub magicevent.Hub, cmd UpdateLLMConfigurationCommand) (workorchprojectioncontract.ServiceConfiguration, error) {
	item, err := UpdateLLMConfiguration(cmd)
	if err != nil {
		return workorchprojectioncontract.ServiceConfiguration{}, err
	}
	if hub == nil {
		return item, nil
	}
	if _, err := ReloadLLMConfiguration(ctx, hub); err != nil {
		return workorchprojectioncontract.ServiceConfiguration{}, err
	}
	return ReadServiceConfigurationWithCatalog(ctx, hub)
}

// source: llm_update_types.go

type UpdateLLMConfigurationCommand struct {
	// The configuration plane owns one provider only: ai-proxy. Endpoint and
	// transport settings remain file-configured and are deliberately absent.
	APIKey                  *string                        `json:"apiKey,omitempty"`
	DefaultChatModelID      *string                        `json:"defaultChatModelId,omitempty"`
	DefaultEmbeddingModelID *string                        `json:"defaultEmbeddingModelId,omitempty"`
	ClearDefaultEmbedding   bool                           `json:"clearDefaultEmbedding,omitempty"`
	Budget                  *UpdateLLMContextBudgetCommand `json:"budget,omitempty"`
}

type UpdateLLMContextBudgetCommand struct {
	ContextUtilizationRatio *float64 `json:"contextUtilizationRatio,omitempty"`
	EstimatedTokensPerByte  *float64 `json:"estimatedTokensPerByte,omitempty"`
}
