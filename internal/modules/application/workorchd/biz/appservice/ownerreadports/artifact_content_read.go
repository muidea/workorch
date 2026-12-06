package ownerreadports

import (
	"context"
	"strings"

	magicevent "github.com/muidea/magicCommon/event"
	resultevents "github.com/muidea/workorch/internal/modules/blocks/result/pkg/events"
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/workorchdeps"
)

func ReadArtifactContentByResultOwnerCommand(ctx context.Context, hub magicevent.Hub, workspaceID common.WorkspaceID, runID common.RunID, uri string) (resultevents.ReadArtifactContentResult, error) {
	uri = strings.TrimSpace(uri)
	if hub == nil || workspaceID == "" || runID == "" || uri == "" {
		return resultevents.ReadArtifactContentResult{}, common.ErrInvalidArgument
	}
	commandCtx, err := common.BindRuntimeWorkspaceContext(ctx, workspaceID)
	if err != nil {
		return resultevents.ReadArtifactContentResult{}, err
	}
	views, err := workorchdeps.ResolveDisplayReadViews(hub, workorchdeps.ConsumerWorkorchD)
	if err != nil {
		return resultevents.ReadArtifactContentResult{}, err
	}
	if views.Result == nil {
		return resultevents.ReadArtifactContentResult{}, common.ErrNotFound
	}
	read, err := views.Result.ReadArtifactContent(commandCtx, workspaceID, runID, uri)
	if err != nil {
		return resultevents.ReadArtifactContentResult{}, err
	}
	response := resultevents.ReadArtifactContentResult{
		ArtifactID:    read.ArtifactID,
		WorkspaceID:   read.WorkspaceID,
		RunID:         read.RunID,
		URI:           read.URI,
		FileName:      read.FileName,
		ContentType:   read.ContentType,
		Content:       append([]byte(nil), read.Content...),
		ContentSHA256: read.ContentSHA256,
	}
	if err := response.Validate(); err != nil {
		return resultevents.ReadArtifactContentResult{}, err
	}
	if response.WorkspaceID != workspaceID || response.RunID != runID || response.URI != uri {
		return resultevents.ReadArtifactContentResult{}, common.ErrConflict
	}
	return response.Clone(), nil
}
