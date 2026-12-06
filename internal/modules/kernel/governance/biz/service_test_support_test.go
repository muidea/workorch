package governance

import (
	magicevent "github.com/muidea/magicCommon/event"
	magictask "github.com/muidea/magicCommon/task"
	"github.com/muidea/workorch/internal/pkg/repository"
	"github.com/muidea/workorch/internal/pkg/repository/memory"
	"github.com/muidea/workorch/internal/pkg/workorchconfig"
)

var governanceTestNotificationHub = magicevent.NewHub(256)

// newTestGovernanceBiz is intentionally test-only. Production Governance
// assembly must use New so owner reads and cross-component commands cannot
// bypass owner boundaries.
func newTestGovernanceBiz(deps servicePorts) *Biz {
	if deps.NotificationHub == nil {
		deps.NotificationHub = governanceTestNotificationHub
	}
	return newBizWithPorts(deps)
}

func disabledGovernanceTestConfig() func() (workorchconfig.Config, error) {
	return func() (workorchconfig.Config, error) {
		cfg := workorchconfig.Config{}
		disabled := false
		cfg.Governance.AutoTicket.Enabled = &disabled
		cfg.Governance.AutoApproval.Enabled = &disabled
		return cfg, nil
	}
}

func newDecisionTestBiz(hub magicevent.Hub, background magictask.BackgroundRoutine, decisionOwner repository.DecisionOwnerRepositories, eventHub magicevent.Hub) (*Biz, error) {
	if eventHub == nil {
		eventHub = hub
	}
	appRepos := memory.NewApprovalOwnerRepositorySet()
	return New(Dependencies{
		DecisionOwner:        decisionOwner,
		ApprovalOwner:        appRepos.OwnerRepositories(),
		AutoGovernanceTraces: memory.NewAutoGovernanceTraceRepository(),
		EventHub:             eventHub,
		LoadConfig:           disabledGovernanceTestConfig(),
		BackgroundRoutine:    background,
	})
}

func newApprovalTestBiz(hub magicevent.Hub, background magictask.BackgroundRoutine, approvalOwner repository.ApprovalOwnerRepositories, eventHub magicevent.Hub) (*Biz, error) {
	if eventHub == nil {
		eventHub = hub
	}
	decRepos := memory.NewDecisionOwnerRepositorySet()
	return New(Dependencies{
		DecisionOwner:        decRepos.OwnerRepositories(),
		ApprovalOwner:        approvalOwner,
		AutoGovernanceTraces: memory.NewAutoGovernanceTraceRepository(),
		EventHub:             eventHub,
		LoadConfig:           disabledGovernanceTestConfig(),
		BackgroundRoutine:    background,
	})
}
