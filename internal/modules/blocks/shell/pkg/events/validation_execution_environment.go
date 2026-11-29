package events

import (
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	modulecommon "github.com/muidea/workorch/internal/modules/blocks/shell/pkg/common"
	"github.com/muidea/workorch/internal/pkg/common"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

const ValidationExecutionEnvironmentAdapterLimit = 32

// QueryValidationExecutionEnvironmentCommand queries Shell's read-only
// execution environment and adapter boundary facts before definition sealing.
type QueryValidationExecutionEnvironmentCommand struct {
	WorkspaceID common.WorkspaceID
	AdapterRefs []string
}

func (c QueryValidationExecutionEnvironmentCommand) Validate() error {
	id := strings.TrimSpace(string(c.WorkspaceID))
	if id == "" || id != string(c.WorkspaceID) || len(id) > 256 || len(c.AdapterRefs) > ValidationExecutionEnvironmentAdapterLimit {
		return fmt.Errorf("%w: validation environment query requires valid workspaceId and bounded adapterRefs", common.ErrInvalidArgument)
	}
	for _, ref := range c.AdapterRefs {
		trimmed := strings.TrimSpace(ref)
		if trimmed == "" || trimmed != ref || len(ref) > 512 || !utf8.ValidString(ref) ||
			strings.IndexFunc(ref, func(r rune) bool { return r < 32 || r == 127 }) >= 0 {
			return fmt.Errorf("%w: validation environment query contains invalid adapterRef", common.ErrInvalidArgument)
		}
		if !modulecommon.IsKnownValidationRecipeAdapter(ref) {
			return fmt.Errorf("%w: unknown shell validation adapter %q", common.ErrInvalidArgument, ref)
		}
	}
	return nil
}

// ValidationAdapterBoundaryFact describes one Shell validation adapter's
// execution stages, coverage requirements, timeouts, and environment facts.
type ValidationAdapterBoundaryFact struct {
	AdapterRef               string
	ExecutionEnvironment     runtimecontract.RuntimeValidationExecutionEnvironment
	StageIDs                 []string
	RequiresBehaviorCoverage bool
	DefaultTimeoutMillis     int64
	MaxTimeoutMillis         int64
}

func (f ValidationAdapterBoundaryFact) Clone() ValidationAdapterBoundaryFact {
	f.StageIDs = slices.Clone(f.StageIDs)
	return f
}

func (f ValidationAdapterBoundaryFact) Validate() error {
	trimmed := strings.TrimSpace(f.AdapterRef)
	if trimmed == "" || trimmed != f.AdapterRef || !modulecommon.IsKnownValidationRecipeAdapter(f.AdapterRef) {
		return fmt.Errorf("%w: validation adapter boundary has invalid adapterRef", common.ErrInvalidArgument)
	}
	if err := f.ExecutionEnvironment.Validate(); err != nil {
		return err
	}
	if len(f.StageIDs) == 0 || len(f.StageIDs) > runtimecontract.RuntimeValidationExecutionMaxStages {
		return fmt.Errorf("%w: validation adapter boundary requires bounded stageIDs", common.ErrInvalidArgument)
	}
	for _, stageID := range f.StageIDs {
		s := strings.TrimSpace(stageID)
		if s == "" || s != stageID || len(s) > 512 {
			return fmt.Errorf("%w: validation adapter boundary contains invalid stageID", common.ErrInvalidArgument)
		}
	}
	if f.DefaultTimeoutMillis <= 0 || f.MaxTimeoutMillis < f.DefaultTimeoutMillis {
		return fmt.Errorf("%w: validation adapter boundary requires valid timeout bounds", common.ErrInvalidArgument)
	}
	return nil
}

// QueryValidationExecutionEnvironmentResult carries Shell-owned execution
// environment and validation boundary facts for read-only authoring consumers.
type QueryValidationExecutionEnvironmentResult struct {
	OwnerModuleID        string
	ExecutionEnvironment runtimecontract.RuntimeValidationExecutionEnvironment
	AdapterBoundaries    []ValidationAdapterBoundaryFact
}

func (r QueryValidationExecutionEnvironmentResult) Clone() QueryValidationExecutionEnvironmentResult {
	r.AdapterBoundaries = slices.Clone(r.AdapterBoundaries)
	for i := range r.AdapterBoundaries {
		r.AdapterBoundaries[i] = r.AdapterBoundaries[i].Clone()
	}
	return r
}

func (r QueryValidationExecutionEnvironmentResult) ValidateFor(cmd QueryValidationExecutionEnvironmentCommand) error {
	if err := cmd.Validate(); err != nil {
		return err
	}
	if r.OwnerModuleID != modulecommon.ModuleID {
		return fmt.Errorf("%w: validation environment result owner mismatch", common.ErrConflict)
	}
	if err := r.ExecutionEnvironment.Validate(); err != nil {
		return err
	}
	seen := make(map[string]struct{}, len(r.AdapterBoundaries))
	for _, boundary := range r.AdapterBoundaries {
		if err := boundary.Validate(); err != nil {
			return err
		}
		if _, dup := seen[boundary.AdapterRef]; dup {
			return fmt.Errorf("%w: duplicate adapter boundary %q", common.ErrConflict, boundary.AdapterRef)
		}
		seen[boundary.AdapterRef] = struct{}{}
	}
	for _, requested := range cmd.AdapterRefs {
		if _, ok := seen[requested]; !ok {
			return fmt.Errorf("%w: validation environment result omitted requested adapter %q", common.ErrConflict, requested)
		}
	}
	return nil
}
