package shell

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/muidea/workorch/internal/modules/blocks/shell/biz/toolchain"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

func shellValidationOwnerDependencies(definition string, request toolchain.CommandRequest, inputs []toolchain.CopiedInput) (runtimecontract.RuntimeOwnerRevisionSet, error) {
	if definition == "" || definition != strings.TrimSpace(definition) || request.WorkspaceID == "" || string(request.WorkspaceID) != strings.TrimSpace(string(request.WorkspaceID)) || !toolchain.InputHasManagedValidation(request) || inputs == nil {
		return runtimecontract.RuntimeOwnerRevisionSet{}, fmt.Errorf("Shell validation dependencies require exact definition, workspace and managed execution")
	}
	set := runtimecontract.RuntimeOwnerRevisionSet{DefinitionRevision: definition}
	for _, input := range inputs {
		if input.TargetRef == "" || input.TargetRef != strings.TrimSpace(input.TargetRef) || input.ContentHash == "" || input.ContentHash != strings.TrimSpace(input.ContentHash) || input.Size < 0 {
			return runtimecontract.RuntimeOwnerRevisionSet{}, fmt.Errorf("Shell validation dependencies require actual copied input")
		}
		preimage := struct {
			WorkspaceID         string
			Input               toolchain.CopiedInput
			CopyProtocol        string
			ExcludedDirectories []string
			MaxFiles            int
			MaxBytes            int64
		}{string(request.WorkspaceID), input, "shell-managed-workspace-copy/v1", managedValidationSandboxExcludedDirectories(), maxObservedWorkspaceFiles, maxObservedWorkspaceBytes}
		encoded, err := json.Marshal(preimage)
		if err != nil {
			return runtimecontract.RuntimeOwnerRevisionSet{}, err
		}
		// Copy reads the same full file regardless of recipe/check/argv. Those
		// execution identities remain independently bound by the original receipt.
		// Historical v1 observations remain immutable; only new copies use v2.
		digest := sha256.Sum256(append([]byte("shell-validation-copied-input/v2\x00"), encoded...))
		set.Entries = append(set.Entries, runtimecontract.RuntimeOwnerRevisionRef{
			OwnerKind: "capability", OwnerInstanceID: ModuleID + "/" + string(request.WorkspaceID),
			ResourceKind: string(runtimecontract.RuntimeResourceWorkspaceTarget), ResourceID: input.TargetRef,
			Revision: input.ContentHash, DependencyHash: hex.EncodeToString(digest[:]),
		})
	}
	set = set.WithHash()
	if err := set.Validate(); err != nil {
		return runtimecontract.RuntimeOwnerRevisionSet{}, err
	}
	return set, nil
}
