package configcore

import (
	"fmt"
	"strings"
	"time"

	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/dialoglanguage"
	"github.com/muidea/workorch/internal/pkg/workorchconfig"
	"github.com/muidea/workorch/internal/pkg/workorchprojectioncontract"
)

// source: runtime_configuration.go

func runtimeShellCommandTimeout(configured string) string {
	configured = strings.TrimSpace(configured)
	if configured != "" {
		return configured
	}
	return "60s"
}

func runtimeGitConfiguration(cfg workorchconfig.GitRuntimeConfig) workorchprojectioncontract.RuntimeGitConfiguration {
	return workorchprojectioncontract.RuntimeGitConfiguration{
		DefaultTimeout: strings.TrimSpace(cfg.DefaultTimeout),
	}
}

func runtimeLLMOutputConfiguration(cfg workorchconfig.LLMOutputRuntimeConfig) workorchconfig.LLMOutputRuntimeConfig {
	normalized, err := workorchconfig.NormalizeLLMOutputRuntimeConfig(cfg)
	if err != nil {
		normalized = workorchconfig.DefaultLLMOutputRuntimeConfig()
	}
	return normalized
}

// source: runtime_update.go

func UpdateRuntimeConfiguration(cmd UpdateRuntimeConfigurationCommand) (workorchprojectioncontract.ServiceConfiguration, error) {
	cfg, err := workorchconfig.Persisted()
	if err != nil {
		return workorchprojectioncontract.ServiceConfiguration{}, err
	}
	if cmd.MaxRuntimeRepairAttempts != nil {
		if *cmd.MaxRuntimeRepairAttempts <= 0 {
			return workorchprojectioncontract.ServiceConfiguration{}, fmt.Errorf("%w: maxRuntimeRepairAttempts must be greater than zero", common.ErrInvalidArgument)
		}
		cfg.Runtime.MaxRuntimeRepairAttempts = *cmd.MaxRuntimeRepairAttempts
	}
	if cmd.MaxProviderRetryAttempts != nil {
		if *cmd.MaxProviderRetryAttempts <= 0 {
			return workorchprojectioncontract.ServiceConfiguration{}, fmt.Errorf("%w: maxProviderRetryAttempts must be greater than zero", common.ErrInvalidArgument)
		}
		cfg.Runtime.MaxProviderRetryAttempts = *cmd.MaxProviderRetryAttempts
	}
	if cmd.MaxContractViolationRetriesPerStep != nil {
		if *cmd.MaxContractViolationRetriesPerStep <= 0 {
			return workorchprojectioncontract.ServiceConfiguration{}, fmt.Errorf("%w: maxContractViolationRetriesPerStep must be greater than zero", common.ErrInvalidArgument)
		}
		cfg.Runtime.MaxContractViolationRetriesPerStep = *cmd.MaxContractViolationRetriesPerStep
	}
	if cmd.MaxContractViolationRetriesPerRun != nil {
		if *cmd.MaxContractViolationRetriesPerRun <= 0 {
			return workorchprojectioncontract.ServiceConfiguration{}, fmt.Errorf("%w: maxContractViolationRetriesPerRun must be greater than zero", common.ErrInvalidArgument)
		}
		cfg.Runtime.MaxContractViolationRetriesPerRun = *cmd.MaxContractViolationRetriesPerRun
	}
	if cmd.MaxRepeatedContractViolationSignature != nil {
		if *cmd.MaxRepeatedContractViolationSignature <= 0 {
			return workorchprojectioncontract.ServiceConfiguration{}, fmt.Errorf("%w: maxRepeatedContractViolationSignature must be greater than zero", common.ErrInvalidArgument)
		}
		cfg.Runtime.MaxRepeatedContractViolationSignature = *cmd.MaxRepeatedContractViolationSignature
	}
	if cmd.MaxConsecutiveContractViolationNoShapeChange != nil {
		if *cmd.MaxConsecutiveContractViolationNoShapeChange <= 0 {
			return workorchprojectioncontract.ServiceConfiguration{}, fmt.Errorf("%w: maxConsecutiveContractViolationNoShapeChange must be greater than zero", common.ErrInvalidArgument)
		}
		cfg.Runtime.MaxConsecutiveContractViolationNoShapeChange = *cmd.MaxConsecutiveContractViolationNoShapeChange
	}
	if cmd.ShellCommandTimeout != nil {
		timeout := strings.TrimSpace(*cmd.ShellCommandTimeout)
		if timeout != "" {
			parsed, err := time.ParseDuration(timeout)
			if err != nil || parsed <= 0 {
				return workorchprojectioncontract.ServiceConfiguration{}, fmt.Errorf("%w: shellCommandTimeout must be a positive duration", common.ErrInvalidArgument)
			}
		}
		cfg.Runtime.ShellCommandTimeout = timeout
	}
	if cmd.LLMOutput != nil {
		cfg.Runtime.LLMOutput = applyRuntimeLLMOutputUpdate(cfg.Runtime.LLMOutput, *cmd.LLMOutput)
		normalized, err := workorchconfig.NormalizeLLMOutputRuntimeConfig(cfg.Runtime.LLMOutput)
		if err != nil {
			return workorchprojectioncontract.ServiceConfiguration{}, err
		}
		cfg.Runtime.LLMOutput = normalized
	}
	if err := workorchconfig.Save(cfg); err != nil {
		return workorchprojectioncontract.ServiceConfiguration{}, err
	}
	if err := workorchconfig.Reload(); err != nil {
		return workorchprojectioncontract.ServiceConfiguration{}, err
	}
	return ReadServiceConfiguration()
}

func applyRuntimeLLMOutputUpdate(current workorchconfig.LLMOutputRuntimeConfig, update UpdateRuntimeLLMOutputConfiguration) workorchconfig.LLMOutputRuntimeConfig {
	applyInt := func(target *int, value *int) {
		if value != nil {
			*target = *value
		}
	}
	applyInt(&current.MaxDocumentRecoveryAttempts, update.MaxDocumentRecoveryAttempts)
	return current
}

// source: runtime_update_types.go

type UpdateRuntimeConfigurationCommand struct {
	MaxRuntimeRepairAttempts                     *int                                 `json:"maxRuntimeRepairAttempts,omitempty"`
	MaxProviderRetryAttempts                     *int                                 `json:"maxProviderRetryAttempts,omitempty"`
	MaxContractViolationRetriesPerStep           *int                                 `json:"maxContractViolationRetriesPerStep,omitempty"`
	MaxContractViolationRetriesPerRun            *int                                 `json:"maxContractViolationRetriesPerRun,omitempty"`
	MaxRepeatedContractViolationSignature        *int                                 `json:"maxRepeatedContractViolationSignature,omitempty"`
	MaxConsecutiveContractViolationNoShapeChange *int                                 `json:"maxConsecutiveContractViolationNoShapeChange,omitempty"`
	ShellCommandTimeout                          *string                              `json:"shellCommandTimeout,omitempty"`
	LLMOutput                                    *UpdateRuntimeLLMOutputConfiguration `json:"llmOutput,omitempty"`
}

type UpdateRuntimeLLMOutputConfiguration struct {
	MaxDocumentRecoveryAttempts *int `json:"maxDocumentRecoveryAttempts,omitempty"`
}

// source: server_update.go

func UpdateServerConfiguration(cmd UpdateServerConfigurationCommand) (workorchprojectioncontract.ServiceConfiguration, error) {
	cfg, err := workorchconfig.Persisted()
	if err != nil {
		return workorchprojectioncontract.ServiceConfiguration{}, err
	}
	if cmd.DefaultDialogLanguage == nil {
		return ReadServiceConfiguration()
	}
	language := strings.TrimSpace(*cmd.DefaultDialogLanguage)
	if language != "" {
		if !dialoglanguage.IsSupported(language) {
			return workorchprojectioncontract.ServiceConfiguration{}, fmt.Errorf("%w: defaultDialogLanguage only supports zh-CN or en", common.ErrInvalidArgument)
		}
		language = dialoglanguage.NormalizeTag(language)
	}
	cfg.Server.DefaultDialogLanguage = language
	if err := workorchconfig.Save(cfg); err != nil {
		return workorchprojectioncontract.ServiceConfiguration{}, err
	}
	if err := workorchconfig.Reload(); err != nil {
		return workorchprojectioncontract.ServiceConfiguration{}, err
	}
	return ReadServiceConfiguration()
}

// source: server_update_types.go

type UpdateServerConfigurationCommand struct {
	DefaultDialogLanguage *string `json:"defaultDialogLanguage,omitempty"`
}
