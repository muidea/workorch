package mcp

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"

	mcpevents "github.com/muidea/workorch/internal/modules/blocks/mcp/pkg/events"
	"github.com/muidea/workorch/internal/pkg/common"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

// attachMCPToolValidationObservation records the narrow owner fact that an
// authorized MCP tool call completed successfully. The proof identity is the
// exact sealed server/tool pair, never the candidate summary, tool input or
// returned body. This lets SM-2 match a C12 binding without granting the MCP
// owner any coverage or Runtime-state authority.
//
// Resource reads and prompt retrieval intentionally remain non-proof
// diagnostics. Rejected calls and non-validation calls likewise cannot obtain
// a validation observation merely from an MCP transport success.
func attachMCPToolValidationObservation(
	evidence *runtimecontract.RuntimeOperationEvidence,
	status runtimecontract.RuntimeOperationExecutionStatus,
	operationKind, evidenceKind, serverID, tool string,
	surface *runtimecontract.RuntimeValidationSurface,
) {
	if evidence == nil || status != runtimecontract.RuntimeOperationExecutionStatusAccepted ||
		runtimecontract.CanonicalRuntimeBlockKind(operationKind) != runtimecontract.StepKindMCPToolCall ||
		strings.TrimSpace(evidenceKind) != runtimecontract.EvidenceKindValidation || surface == nil {
		return
	}
	recipeID := runtimecontract.RuntimeMCPToolValidationRecipeID(serverID, tool)
	value := surface.Normalized()
	if recipeID == "" || value.ID != recipeID || value.OwnerModuleID != ModuleID || value.OperationKind != runtimecontract.StepKindMCPToolCall ||
		value.Readiness != runtimecontract.RuntimeValidationSurfaceReady || value.ProofApplicability != runtimecontract.RuntimeValidationProofDirect || value.InputBindingRef == "" {
		return
	}
	evidence.Quality = common.EvidenceQualityValid
	evidence.Validation = &runtimecontract.RuntimeValidationObservation{
		RecipeID: recipeID, ExecutedChecks: []string{recipeID}, PassedChecks: []string{recipeID},
	}
}

func mcpOperationOwnerDependencies(
	definition string,
	workspaceID common.WorkspaceID,
	operationKind string,
	authorization mcpevents.RuntimeExecutionAuthorization,
) (*runtimecontract.RuntimeOwnerRevisionSet, error) {
	definition = strings.TrimSpace(definition)
	workspace := strings.TrimSpace(string(workspaceID))
	operationKind = runtimecontract.CanonicalRuntimeBlockKind(operationKind)
	revision := strings.TrimSpace(authorization.RegistryRevision)
	capabilityID := strings.TrimSpace(string(authorization.Capability.ID))
	serverID := strings.TrimSpace(string(authorization.Capability.ServerID))
	if definition == "" || workspace == "" || operationKind == "" || revision == "" || capabilityID == "" || serverID == "" {
		return nil, fmt.Errorf("%w: MCP operation owner dependencies require sealed definition, workspace, operation and registry identity", common.ErrInvalidArgument)
	}
	preimage := struct {
		WorkspaceID      string `json:"workspaceId"`
		OperationKind    string `json:"operationKind"`
		ServerID         string `json:"serverId"`
		CapabilityID     string `json:"capabilityId"`
		CapabilityName   string `json:"capabilityName"`
		RegistryRevision string `json:"registryRevision"`
	}{
		WorkspaceID:      workspace,
		OperationKind:    operationKind,
		ServerID:         serverID,
		CapabilityID:     capabilityID,
		CapabilityName:   strings.TrimSpace(authorization.Capability.Name),
		RegistryRevision: revision,
	}
	encoded, err := json.Marshal(preimage)
	if err != nil {
		return nil, err
	}
	digest := sha256.Sum256(append([]byte("mcp-operation-capability-read/v1\x00"), encoded...))
	set := (runtimecontract.RuntimeOwnerRevisionSet{
		DefinitionRevision: definition,
		Entries: []runtimecontract.RuntimeOwnerRevisionRef{{
			OwnerKind:       "capability",
			OwnerInstanceID: ModuleID + "/" + workspace,
			ResourceKind:    string(runtimecontract.RuntimeResourceOwnerCatalog),
			ResourceID:      capabilityID,
			Revision:        revision,
			DependencyHash:  hex.EncodeToString(digest[:]),
		}},
	}).WithHash()
	if err := set.Validate(); err != nil {
		return nil, err
	}
	return &set, nil
}
