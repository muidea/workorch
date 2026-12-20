package content

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/workorcheventpayload"
)

func (r *Reader) ReadRuntimeRaw(ctx context.Context, ref string) (RuntimeRawContent, error) {
	if r == nil || r.eventHub == nil {
		return RuntimeRawContent{}, common.ErrNotFound
	}
	parsed, err := ParseRuntimeRawRef(ref)
	if err != nil {
		return RuntimeRawContent{}, fmt.Errorf("parse runtime payload ref: %w", err)
	}
	readCtx, err := common.BindRuntimeWorkspaceContext(ctx, parsed.WorkspaceID)
	if err != nil {
		return RuntimeRawContent{}, err
	}
	switch parsed.Collection {
	case "results":
		return r.readResultRaw(readCtx, parsed)
	case "validation-output":
		return r.readRuntimeValidationOutput(readCtx, parsed)
	default:
		return RuntimeRawContent{}, common.ErrInvalidArgument
	}
}

func runtimePayloadContent(parsed RuntimeRawRef, payload workorcheventpayload.Payload) (RuntimeRawContent, error) {
	body, err := json.Marshal(payload)
	if err != nil {
		return RuntimeRawContent{}, err
	}
	return newRuntimeRawContent(parsed, body)
}
