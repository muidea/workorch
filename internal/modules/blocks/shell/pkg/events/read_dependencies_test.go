package events

import (
	"reflect"
	"testing"

	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

func TestShellCopiedInputQueryResultRequiresExactCompleteSource(t *testing.T) {
	op, _, _, _, context := shellSealFixture(t)
	context.Transaction = runtimecontract.AuthorityTransaction{AuthoritySnapshotID: "authority", DefinitionRevision: "definition"}
	context.EvidenceKind = runtimecontract.EvidenceKindValidation
	set := (runtimecontract.RuntimeOwnerRevisionSet{DefinitionRevision: context.Transaction.DefinitionRevision, Entries: []runtimecontract.RuntimeOwnerRevisionRef{{OwnerKind: "capability", OwnerInstanceID: runtimecontract.RuntimeModuleShell + "/" + string(context.WorkspaceID), ResourceKind: string(runtimecontract.RuntimeResourceWorkspaceTarget), ResourceID: "input.go", Revision: "actual-bytes", DependencyHash: "actual-selector"}}}).WithHash()
	item := QueryRuntimeValidationReadDependenciesItem{RuntimeOperationExecutionContext: context, Operation: op, RequestID: "query", IssuedAtStateRevision: 7, SourceReceiptHash: "original-receipt", OriginalDependencies: set, ApplicabilitySource: &runtimecontract.RuntimeEvidenceApplicabilityDependencies{ProtocolRef: runtimecontract.RuntimeEvidenceApplicabilityDependenciesProtocol, OwnerRevisionSet: set}}
	command := QueryRuntimeValidationReadDependenciesCommand{WorkspaceID: context.WorkspaceID, RunID: context.RunID, Items: []QueryRuntimeValidationReadDependenciesItem{item}}
	if err := command.Validate(); err != nil {
		t.Fatal(err)
	}
	itemResult := QueryRuntimeValidationReadDependenciesItemResult{RequestID: item.RequestID, IssuedAtStateRevision: item.IssuedAtStateRevision, SourceReceiptHash: item.SourceReceiptHash, CurrentDependencies: runtimecontract.CloneRuntimeOwnerRevisionSet(&set)}
	result := QueryRuntimeValidationReadDependenciesResult{Items: []QueryRuntimeValidationReadDependenciesItemResult{itemResult}}
	validated, err := result.ValidateFor(command)
	if err != nil || len(validated) != 1 || validated[0].Missing || !reflect.DeepEqual(validated[0].CurrentDependencies, &set) {
		t.Fatalf("exact result: %v", err)
	}
	validated[0].CurrentDependencies.Entries[0].Revision = "caller-mutation"
	if result.Items[0].CurrentDependencies.Entries[0].Revision != "actual-bytes" {
		t.Fatal("result shared entries with caller")
	}
	for _, name := range []string{"request", "revision", "receipt", "missing-set", "empty", "definition", "resource", "hash", "raw", "item-count"} {
		t.Run(name, func(t *testing.T) {
			badItem := itemResult
			badItem.CurrentDependencies = runtimecontract.CloneRuntimeOwnerRevisionSet(itemResult.CurrentDependencies)
			bad := QueryRuntimeValidationReadDependenciesResult{Items: []QueryRuntimeValidationReadDependenciesItemResult{badItem}}
			switch name {
			case "request":
				bad.Items[0].RequestID = "wrong"
			case "revision":
				bad.Items[0].IssuedAtStateRevision++
			case "receipt":
				bad.Items[0].SourceReceiptHash = "wrong"
			case "missing-set":
				bad.Items[0].Missing = true
			case "empty":
				bad.Items[0].CurrentDependencies.Entries = nil
				*bad.Items[0].CurrentDependencies = bad.Items[0].CurrentDependencies.WithHash()
			case "definition":
				bad.Items[0].CurrentDependencies.DefinitionRevision = "other"
				*bad.Items[0].CurrentDependencies = bad.Items[0].CurrentDependencies.WithHash()
			case "resource":
				bad.Items[0].CurrentDependencies.Entries[0].ResourceID = "other.go"
				*bad.Items[0].CurrentDependencies = bad.Items[0].CurrentDependencies.WithHash()
			case "hash":
				bad.Items[0].CurrentDependencies.SetHash = "wrong"
			case "raw":
				bad.Items[0].CurrentDependencies.Entries[0].Revision = " actual-bytes"
			case "item-count":
				bad.Items = append(bad.Items, itemResult)
			}
			if _, err := bad.ValidateFor(command); err == nil {
				t.Fatal("malformed response accepted")
			}
		})
	}
	result.Items[0].Missing, result.Items[0].CurrentDependencies = true, nil
	if validated, err := result.ValidateFor(command); err != nil || len(validated) != 1 || !validated[0].Missing || validated[0].CurrentDependencies != nil {
		t.Fatalf("actual missing: %v", err)
	}

	// Batch command validation failures: empty items, duplicate RequestID, cross-workspace item.
	for _, name := range []string{"empty-items", "dup-request-id", "cross-workspace"} {
		t.Run(name, func(t *testing.T) {
			badCmd := command
			switch name {
			case "empty-items":
				badCmd.Items = nil
			case "dup-request-id":
				second := item
				second.OperationID = "other-op"
				badCmd.Items = []QueryRuntimeValidationReadDependenciesItem{item, second}
			case "cross-workspace":
				other := item
				other.WorkspaceID = "other-ws"
				badCmd.Items = []QueryRuntimeValidationReadDependenciesItem{other}
			}
			if err := badCmd.Validate(); err == nil {
				t.Fatalf("invalid batch command %s accepted", name)
			}
		})
	}
}
