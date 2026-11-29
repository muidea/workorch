package specifications

import (
	"fmt"
	"slices"
	"sort"
	"strings"

	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

// AuthoringValidationAdapterBoundary captures one capability-owner validation
// adapter's execution stages, behavior requirement, timeout bounds, and observed
// execution environment for read-only authoring proposal and critic review.
type AuthoringValidationAdapterBoundary struct {
	AdapterRef               string                                                 `json:"adapterRef"`
	ExecutionEnvironment     *runtimecontract.RuntimeValidationExecutionEnvironment `json:"executionEnvironment,omitempty"`
	StageIDs                 []string                                               `json:"stageIds,omitempty"`
	RequiresBehaviorCoverage bool                                                   `json:"requiresBehaviorCoverage"`
	DefaultTimeoutMillis     int64                                                  `json:"defaultTimeoutMillis,omitempty"`
	MaxTimeoutMillis         int64                                                  `json:"maxTimeoutMillis,omitempty"`
}

// Clone returns a deep copy of AuthoringValidationAdapterBoundary.
func (b AuthoringValidationAdapterBoundary) Clone() AuthoringValidationAdapterBoundary {
	b.ExecutionEnvironment = b.ExecutionEnvironment.Clone()
	b.StageIDs = slices.Clone(b.StageIDs)
	return b
}

// Validate verifies closed-enum and boundary invariants for one adapter boundary.
func (b AuthoringValidationAdapterBoundary) Validate() error {
	trimmed := strings.TrimSpace(b.AdapterRef)
	if trimmed == "" || trimmed != b.AdapterRef || len(trimmed) > 512 {
		return fmt.Errorf("authoring validation adapter boundary has invalid adapterRef")
	}
	if b.ExecutionEnvironment != nil {
		if err := b.ExecutionEnvironment.Validate(); err != nil {
			return fmt.Errorf("authoring validation adapter %s environment invalid: %w", b.AdapterRef, err)
		}
	}
	for _, stageID := range b.StageIDs {
		s := strings.TrimSpace(stageID)
		if s == "" || s != stageID || len(s) > 512 {
			return fmt.Errorf("authoring validation adapter %s contains invalid stageId", b.AdapterRef)
		}
	}
	if b.DefaultTimeoutMillis < 0 || b.MaxTimeoutMillis < 0 ||
		(b.MaxTimeoutMillis > 0 && b.DefaultTimeoutMillis > b.MaxTimeoutMillis) ||
		(b.DefaultTimeoutMillis > 0 && b.MaxTimeoutMillis == 0) {
		return fmt.Errorf("authoring validation adapter %s contains invalid timeout bounds", b.AdapterRef)
	}
	return nil
}

// AuthoringCapabilityEnvironment holds read-only capability-owner execution
// environment facts observed during authoring specification compilation.
type AuthoringCapabilityEnvironment struct {
	OwnerModuleID      string                                                 `json:"ownerModuleId"`
	DefaultEnvironment *runtimecontract.RuntimeValidationExecutionEnvironment `json:"defaultEnvironment,omitempty"`
	AdapterBoundaries  []AuthoringValidationAdapterBoundary                   `json:"adapterBoundaries,omitempty"`
}

// Clone returns a deep copy of AuthoringCapabilityEnvironment.
func (e AuthoringCapabilityEnvironment) Clone() AuthoringCapabilityEnvironment {
	e.DefaultEnvironment = e.DefaultEnvironment.Clone()
	e.AdapterBoundaries = slices.Clone(e.AdapterBoundaries)
	for i := range e.AdapterBoundaries {
		e.AdapterBoundaries[i] = e.AdapterBoundaries[i].Clone()
	}
	return e
}

// Validate checks owner identity, default environment, and adapter boundaries.
func (e AuthoringCapabilityEnvironment) Validate() error {
	trimmed := strings.TrimSpace(e.OwnerModuleID)
	if trimmed == "" || trimmed != e.OwnerModuleID || len(trimmed) > 256 {
		return fmt.Errorf("authoring capability environment has invalid ownerModuleId")
	}
	if e.DefaultEnvironment != nil {
		if err := e.DefaultEnvironment.Validate(); err != nil {
			return fmt.Errorf("authoring capability environment %s default invalid: %w", e.OwnerModuleID, err)
		}
	}
	seenAdapters := make(map[string]struct{}, len(e.AdapterBoundaries))
	for _, boundary := range e.AdapterBoundaries {
		if err := boundary.Validate(); err != nil {
			return err
		}
		if _, dup := seenAdapters[boundary.AdapterRef]; dup {
			return fmt.Errorf("authoring capability environment %s contains duplicate adapterRef %q", e.OwnerModuleID, boundary.AdapterRef)
		}
		seenAdapters[boundary.AdapterRef] = struct{}{}
	}
	return nil
}

// NormalizeAuthoringCapabilityEnvironments validates, clones, and deterministically
// orders capability environments and their nested adapter boundaries.
func NormalizeAuthoringCapabilityEnvironments(values []AuthoringCapabilityEnvironment) ([]AuthoringCapabilityEnvironment, error) {
	if len(values) == 0 {
		return nil, nil
	}
	ret := make([]AuthoringCapabilityEnvironment, 0, len(values))
	seenOwners := make(map[string]struct{}, len(values))
	for _, value := range values {
		if err := value.Validate(); err != nil {
			return nil, err
		}
		if _, dup := seenOwners[value.OwnerModuleID]; dup {
			return nil, fmt.Errorf("duplicate authoring capability environment ownerModuleId %q", value.OwnerModuleID)
		}
		seenOwners[value.OwnerModuleID] = struct{}{}
		cloned := value.Clone()
		sort.Slice(cloned.AdapterBoundaries, func(i, j int) bool {
			return cloned.AdapterBoundaries[i].AdapterRef < cloned.AdapterBoundaries[j].AdapterRef
		})
		ret = append(ret, cloned)
	}
	sort.Slice(ret, func(i, j int) bool {
		return ret[i].OwnerModuleID < ret[j].OwnerModuleID
	})
	return ret, nil
}
