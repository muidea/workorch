package events

import (
	"fmt"
	"reflect"
	"strings"

	"github.com/muidea/workorch/internal/pkg/common"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

const (
	RuntimeValidationReadDependencyMaxFiles      = 8192
	RuntimeValidationReadDependencyMaxBatchItems = 512
)

// QueryRuntimeValidationReadDependenciesItem identifies one read-only original
// copied-input selector in a batched dependency query. The owner independently
// obtains the directory and reverse-proves ReadSource.
type QueryRuntimeValidationReadDependenciesItem struct {
	runtimecontract.RuntimeOperationExecutionContext
	Operation             runtimecontract.RuntimeOperation
	RequestID             string
	IssuedAtStateRevision uint64
	SourceReceiptHash     string
	OriginalDependencies  runtimecontract.RuntimeOwnerRevisionSet
	ApplicabilitySource   *runtimecontract.RuntimeEvidenceApplicabilityDependencies
}

type QueryRuntimeValidationReadDependenciesCommand struct {
	WorkspaceID common.WorkspaceID
	RunID       common.RunID
	Items       []QueryRuntimeValidationReadDependenciesItem
}

type QueryRuntimeValidationReadDependenciesItemResult struct {
	RequestID             string
	IssuedAtStateRevision uint64
	SourceReceiptHash     string
	Missing               bool
	CurrentDependencies   *runtimecontract.RuntimeOwnerRevisionSet
}

type QueryRuntimeValidationReadDependenciesResult struct {
	Items []QueryRuntimeValidationReadDependenciesItemResult
}

func (c QueryRuntimeValidationReadDependenciesItem) Validate() error {
	if c.RequestID == "" || c.RequestID != strings.TrimSpace(c.RequestID) || c.IssuedAtStateRevision == 0 ||
		c.SourceReceiptHash == "" || c.SourceReceiptHash != strings.TrimSpace(c.SourceReceiptHash) ||
		c.Operation.Kind != runtimecontract.RuntimeBlockKindManagedValidationSession || c.Operation.ID != c.OperationID ||
		runtimecontract.ValidateRuntimeOperationContract(c.Operation) != nil || runtimecontract.ValidateRuntimeOperationExecutionContextScope(c.RuntimeOperationExecutionContext) != nil ||
		c.Execution.OperationHash != runtimecontract.StableRuntimeOperationHash(c.Operation) ||
		!reflect.DeepEqual(c.Operation.TargetRefs, c.TargetRefs) || !reflect.DeepEqual(c.Operation.CoverageWorkItemIDs, c.CoverageWorkItemIDs) ||
		c.EvidenceKind != runtimecontract.EvidenceKindValidation || c.ApplicabilitySource == nil ||
		len(c.OriginalDependencies.Entries) == 0 || len(c.OriginalDependencies.Entries) > RuntimeValidationReadDependencyMaxFiles {
		return fmt.Errorf("Shell copied-input query requires exact original managed-validation source")
	}
	if err := runtimecontract.ValidateRuntimeEvidenceDependencyPair(&c.OriginalDependencies, c.ApplicabilitySource, c.Transaction.DefinitionRevision); err != nil {
		return err
	}
	if !reflect.DeepEqual(c.OriginalDependencies, c.ApplicabilitySource.OwnerRevisionSet) {
		return fmt.Errorf("Shell copied-input applicability must preserve original selector snapshot")
	}
	for _, entry := range c.OriginalDependencies.Entries {
		if entry.OwnerKind != "capability" || entry.OwnerInstanceID != runtimecontract.RuntimeModuleShell+"/"+string(c.WorkspaceID) || entry.ResourceKind != string(runtimecontract.RuntimeResourceWorkspaceTarget) {
			return fmt.Errorf("Shell copied-input selector owner/resource mismatch")
		}
	}
	return nil
}

func (c QueryRuntimeValidationReadDependenciesCommand) Validate() error {
	if c.WorkspaceID == "" || string(c.WorkspaceID) != strings.TrimSpace(string(c.WorkspaceID)) ||
		c.RunID == "" || string(c.RunID) != strings.TrimSpace(string(c.RunID)) {
		return fmt.Errorf("Shell copied-input batch query requires workspace and run scope")
	}
	if len(c.Items) == 0 || len(c.Items) > RuntimeValidationReadDependencyMaxBatchItems {
		return fmt.Errorf("Shell copied-input batch query requires 1..%d items", RuntimeValidationReadDependencyMaxBatchItems)
	}
	seenRequestIDs := make(map[string]struct{}, len(c.Items))
	for _, item := range c.Items {
		if err := item.Validate(); err != nil {
			return err
		}
		if item.WorkspaceID != c.WorkspaceID || item.RunID != c.RunID {
			return fmt.Errorf("Shell copied-input batch item crossed workspace/run scope")
		}
		if _, dup := seenRequestIDs[item.RequestID]; dup {
			return fmt.Errorf("Shell copied-input batch item repeats RequestID %q", item.RequestID)
		}
		seenRequestIDs[item.RequestID] = struct{}{}
	}
	return nil
}

func (r QueryRuntimeValidationReadDependenciesItemResult) ValidateFor(c QueryRuntimeValidationReadDependenciesItem) (*runtimecontract.RuntimeOwnerRevisionSet, bool, error) {
	if err := c.Validate(); err != nil {
		return nil, false, err
	}
	if r.RequestID != c.RequestID || r.IssuedAtStateRevision != c.IssuedAtStateRevision || r.SourceReceiptHash != c.SourceReceiptHash || r.Missing == (r.CurrentDependencies != nil) {
		return nil, false, fmt.Errorf("Shell copied-input observation fence/body mismatch")
	}
	if r.Missing {
		return nil, false, nil
	}
	set := r.CurrentDependencies
	if set.Validate() != nil || !reflect.DeepEqual(*set, set.Normalized()) || set.DefinitionRevision != c.Transaction.DefinitionRevision || len(set.Entries) != len(c.OriginalDependencies.Entries) {
		return nil, false, fmt.Errorf("Shell copied-input observation requires complete canonical set")
	}
	for index, original := range c.OriginalDependencies.Entries {
		current := set.Entries[index]
		original.Revision, original.DependencyHash = "", ""
		current.Revision, current.DependencyHash = "", ""
		if !reflect.DeepEqual(original, current) {
			return nil, false, fmt.Errorf("Shell copied-input observation changed selector identity")
		}
	}
	return runtimecontract.CloneRuntimeOwnerRevisionSet(set), true, nil
}

func (r QueryRuntimeValidationReadDependenciesResult) ValidateFor(c QueryRuntimeValidationReadDependenciesCommand) ([]QueryRuntimeValidationReadDependenciesItemResult, error) {
	if err := c.Validate(); err != nil {
		return nil, err
	}
	if len(r.Items) != len(c.Items) {
		return nil, fmt.Errorf("Shell copied-input batch result count %d != %d", len(r.Items), len(c.Items))
	}
	validated := make([]QueryRuntimeValidationReadDependenciesItemResult, len(c.Items))
	for i, item := range c.Items {
		deps, observed, err := r.Items[i].ValidateFor(item)
		if err != nil {
			return nil, err
		}
		validated[i] = QueryRuntimeValidationReadDependenciesItemResult{
			RequestID:             r.Items[i].RequestID,
			IssuedAtStateRevision: r.Items[i].IssuedAtStateRevision,
			SourceReceiptHash:     r.Items[i].SourceReceiptHash,
			Missing:               !observed,
			CurrentDependencies:   deps,
		}
	}
	return validated, nil
}
