package workorchclient

import (
	"context"

	"github.com/muidea/workorch/internal/pkg/workorchdefinitioncontract"
)

// CreateDefinitionAuthoring 创建持久草稿，不物化正式定义或启动 Run。
func (c *Client) CreateDefinitionAuthoring(ctx context.Context, request workorchdefinitioncontract.DefinitionAuthoringCreate) (*workorchdefinitioncontract.DefinitionAuthoringView, error) {
	return c.definitionAuthoringRequest(ctx, "POST", "/api/v1/workorch/workspace-authoring", request)
}

func (c *Client) ReadDefinitionAuthoring(ctx context.Context, workspaceID string) (*workorchdefinitioncontract.DefinitionAuthoringView, error) {
	return c.definitionAuthoringRequest(ctx, "GET", authoringPath(workspaceID), nil)
}

func (c *Client) SaveDefinitionAuthoring(ctx context.Context, workspaceID string, request workorchdefinitioncontract.DefinitionAuthoringSave) (*workorchdefinitioncontract.DefinitionAuthoringView, error) {
	return c.definitionAuthoringRequest(ctx, "PUT", authoringPath(workspaceID), request)
}

// CompileDefinitionAuthoring 的接受回执不是持久编译成功状态。
func (c *Client) CompileDefinitionAuthoring(ctx context.Context, workspaceID string, request workorchdefinitioncontract.DefinitionAuthoringCompile) (*workorchdefinitioncontract.DefinitionAuthoringView, error) {
	return c.definitionAuthoringRequest(ctx, "POST", authoringPath(workspaceID)+"/compile", request)
}

func (c *Client) ConfirmDefinitionAuthoring(ctx context.Context, workspaceID string, request workorchdefinitioncontract.DefinitionAuthoringConfirm) (*workorchdefinitioncontract.DefinitionAuthoringView, error) {
	return c.definitionAuthoringRequest(ctx, "POST", authoringPath(workspaceID)+"/confirm", request)
}

func (c *Client) ReadDefinitionAuthoringDiagnostic(ctx context.Context, workspaceID, permitID string) (*workorchdefinitioncontract.DefinitionAuthoringDiagnosticView, error) {
	response, err := c.do(ctx, "GET", authoringPath(workspaceID)+"/diagnostics/"+escapePath(permitID), nil)
	if err != nil {
		return nil, err
	}
	return decodeEnvelope[workorchdefinitioncontract.DefinitionAuthoringDiagnosticView](response, "diagnostic")
}

func (c *Client) ReadDefinitionAuthoringPreparationDiagnostic(ctx context.Context, workspaceID, diagnosticID string) (*workorchdefinitioncontract.DefinitionAuthoringPreparationDiagnosticView, error) {
	response, err := c.do(ctx, "GET", authoringPath(workspaceID)+"/preparation-diagnostics/"+escapePath(diagnosticID), nil)
	if err != nil {
		return nil, err
	}
	return decodeEnvelope[workorchdefinitioncontract.DefinitionAuthoringPreparationDiagnosticView](response, "diagnostic")
}

func authoringPath(workspaceID string) string {
	return "/api/v1/workorch/workspaces/" + escapePath(workspaceID) + "/authoring"
}

func (c *Client) definitionAuthoringRequest(ctx context.Context, method, path string, request any) (*workorchdefinitioncontract.DefinitionAuthoringView, error) {
	response, err := c.do(ctx, method, path, request)
	if err != nil {
		return nil, err
	}
	return decodeEnvelope[workorchdefinitioncontract.DefinitionAuthoringView](response, "authoring")
}
