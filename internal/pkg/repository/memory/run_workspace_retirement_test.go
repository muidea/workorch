package memory

import (
	"context"
	"testing"

	runmodel "github.com/muidea/workorch/internal/modules/blocks/run/pkg/models"
)

func TestRunOwnerCanonicalBundleDoesNotExposePartialPurgeLanes(t *testing.T) {
	owner := NewRunOwnerRepositorySet()
	if _, ok := owner.Runs().(interface {
		PurgeWorkspaceRuns(context.Context, runmodel.WorkspaceRetirementFence) error
	}); ok {
		t.Fatal("Run repository exposes a partial Workspace purge lane")
	}
}
