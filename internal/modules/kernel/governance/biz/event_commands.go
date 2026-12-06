package governance

import "github.com/muidea/workorch/internal/pkg/workorcheventpayload"

const (
	resolutionPayloadWorkspaceID = "workspaceId"
	resolutionPayloadRunID       = "runId"
	resolutionPayloadStepID      = "stepId"
)

func stringFromPayload(payload workorcheventpayload.Payload, key string) string {
	value, _ := payload.String(key)
	return value
}
