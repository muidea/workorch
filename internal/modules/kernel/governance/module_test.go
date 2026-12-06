package governance

import (
	"context"
	"errors"
	"testing"

	governancebiz "github.com/muidea/workorch/internal/modules/kernel/governance/biz"

	magicevent "github.com/muidea/magicCommon/event"
	governancemodel "github.com/muidea/workorch/internal/modules/kernel/governance/pkg/models"
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/repository"
	"github.com/muidea/workorch/internal/pkg/repository/memory"
	"github.com/muidea/workorch/internal/pkg/workorchconfig"
	"github.com/muidea/workorch/internal/pkg/workorchdeps"
	"github.com/muidea/workorch/internal/pkg/workorchprojectioncontract"
)

func TestModuleIdentityConfigureStartStopContract(t *testing.T) {
	module := New()
	if module.ID() != ModuleID {
		t.Fatalf("ID = %q, want %q", module.ID(), ModuleID)
	}
	if err := module.Start(); !errors.Is(err, common.ErrInvalidArgument) {
		t.Fatalf("Start before Configure err = %v, want invalid argument", err)
	}

	if err := module.Configure(governanceModuleContractDependencies()); err != nil {
		t.Fatalf("Configure: %v", err)
	}
	if module.bizPtr == nil {
		t.Fatalf("module not fully configured: %+v", module)
	}
	if err := module.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	if err := module.Start(); err != nil {
		t.Fatalf("second Start: %v", err)
	}
	if err := module.Stop(context.Background()); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	if module.bizPtr != nil {
		t.Fatalf("module was not cleared after Stop: %+v", module)
	}
	if err := module.Stop(context.Background()); err != nil {
		t.Fatalf("second Stop: %v", err)
	}
}

func TestModuleConfigureRequiresCoreDependencies(t *testing.T) {
	base := governanceModuleContractDependencies()
	tests := []struct {
		name string
		deps governancebiz.Dependencies
	}{
		{name: "missing decision owner", deps: func() governancebiz.Dependencies { d := base; d.DecisionOwner = zeroDecisionOwner(); return d }()},
		{name: "missing approval owner", deps: func() governancebiz.Dependencies { d := base; d.ApprovalOwner = zeroApprovalOwner(); return d }()},
		{name: "missing traces", deps: func() governancebiz.Dependencies { d := base; d.AutoGovernanceTraces = nil; return d }()},
		{name: "missing event hub", deps: func() governancebiz.Dependencies { d := base; d.EventHub = nil; return d }()},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if err := New().Configure(tc.deps); !errors.Is(err, common.ErrInvalidArgument) {
				t.Fatalf("Configure err = %v, want invalid argument", err)
			}
		})
	}
}

func TestModuleListTracesCommandUsesRepositoryQueryContract(t *testing.T) {
	ctx := context.Background()
	rawHub := magicevent.NewHub(16)
	traces := memory.NewAutoGovernanceTraceRepository()
	if err := traces.Create(ctx, &governancemodel.AutoGovernanceTrace{
		ID:          "trace-owner-a",
		WorkspaceID: "ws-governance-owner-a",
		RunID:       "run-governance-owner-a",
		StepID:      "step-governance-owner-a",
		ItemType:    "decision",
		ItemID:      "ticket-a",
		Status:      "resolved",
	}); err != nil {
		t.Fatalf("create trace a: %v", err)
	}
	if err := traces.Create(ctx, &governancemodel.AutoGovernanceTrace{
		ID:          "trace-owner-b",
		WorkspaceID: "ws-governance-owner-b",
		RunID:       "run-governance-owner-b",
		StepID:      "step-governance-owner-b",
		ItemType:    "approval",
		ItemID:      "approval-b",
		Status:      "blocked",
	}); err != nil {
		t.Fatalf("create trace b: %v", err)
	}
	module := New()
	deps := governanceModuleContractDependencies()
	deps.AutoGovernanceTraces = traces
	deps.EventHub = rawHub
	if err := module.Configure(deps); err != nil {
		t.Fatalf("Configure: %v", err)
	}
	if err := module.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(func() {
		if err := module.Stop(ctx); err != nil {
			t.Errorf("Stop: %v", err)
		}
	})

	views, err := workorchdeps.ResolveDisplayReadViews(rawHub, workorchdeps.ConsumerWorkorchD)
	if err != nil || views.Governance == nil {
		t.Fatalf("ResolveDisplayReadViews err=%v views=%+v", err, views)
	}
	items, err := views.Governance.ListAutoGovernanceTraces(ctx, workorchprojectioncontract.AutoGovernanceTraceQuery{
		WorkspaceID: "ws-governance-owner-a",
		RunID:       "run-governance-owner-a",
		ItemType:    "decision",
		Status:      "resolved",
		Limit:       10,
	})
	if err != nil {
		t.Fatalf("list traces err = %v, want response", err)
	}
	if len(items) != 1 || items[0].ID != "trace-owner-a" {
		t.Fatalf("items = %+v, want scoped governance trace", items)
	}
}

func zeroDecisionOwner() (ret repository.DecisionOwnerRepositories) { return ret }
func zeroApprovalOwner() (ret repository.ApprovalOwnerRepositories) { return ret }

func governanceModuleContractDependencies() governancebiz.Dependencies {
	decRepos := memory.NewDecisionOwnerRepositorySet()
	appRepos := memory.NewApprovalOwnerRepositorySet()
	return governancebiz.Dependencies{
		DecisionOwner:        decRepos.OwnerRepositories(),
		ApprovalOwner:        appRepos.OwnerRepositories(),
		AutoGovernanceTraces: memory.NewAutoGovernanceTraceRepository(),
		EventHub:             magicevent.NewHub(16),
		LoadConfig: func() (workorchconfig.Config, error) {
			return workorchconfig.Config{}, nil
		},
	}
}
