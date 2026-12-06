package catalog

import (
	"context"

	catalogbiz "github.com/muidea/workorch/internal/modules/blocks/catalog/biz"
	modulecommon "github.com/muidea/workorch/internal/modules/blocks/catalog/pkg/common"
	"github.com/muidea/workorch/internal/pkg/common"
)

const ModuleID = modulecommon.ModuleID

type Module struct {
	bizPtr *catalogbiz.Biz
}

func New() *Module                                          { return &Module{} }
func (m *Module) ID() string                                { return ModuleID }
func (m *Module) Configure(d catalogbiz.Dependencies) error { return m.configure(d) }

func (m *Module) configure(d catalogbiz.Dependencies) error {
	if m == nil || d.EventHub == nil || d.Souls == nil || d.Skills == nil || d.MCPRegistry == nil {
		return common.ErrInvalidArgument
	}
	if err := d.MemoryOwner.Validate(); err != nil {
		return err
	}
	if m.bizPtr != nil {
		return common.ErrConflict
	}
	bizPtr, err := catalogbiz.New(d.EventHub, d.BackgroundRoutine, d)
	if err != nil {
		return err
	}
	m.bizPtr = bizPtr
	return nil
}

func (m *Module) Start() error {
	if m == nil || m.bizPtr == nil {
		return common.ErrInvalidArgument
	}
	return m.bizPtr.Start()
}

func (m *Module) Stop(ctx context.Context) error {
	if m != nil && m.bizPtr != nil {
		if err := m.bizPtr.Teardown(ctx); err != nil {
			return err
		}
		m.bizPtr = nil
	}
	return nil
}
