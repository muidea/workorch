package readmodelports

import (
	"context"

	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/readmodelcore"
	runmodel "github.com/muidea/workorch/internal/modules/blocks/run/pkg/models"
)

type runSnapshotLoadMode string

const (
	runSnapshotLoadProjection    runSnapshotLoadMode = "projection"
	runSnapshotLoadCompact       runSnapshotLoadMode = "compact"
	runSnapshotLoadViewCompact   runSnapshotLoadMode = "view_compact"
	runSnapshotLoadObservability runSnapshotLoadMode = "observability"
)

func loadRunSnapshotModels(ctx context.Context, readers RunSnapshotReaders, item *runmodel.Run, loadMode runSnapshotLoadMode, recovery bool) (runSnapshotModels, error) {
	var models runSnapshotModels
	tasks := []func() error{
		namedLoadTask("runSnapshot.workspace", func() error {
			var err error
			models.Workspace, err = readers.Workspaces.Get(ctx, item.WorkspaceID)
			return err
		}),
		namedLoadTask("runSnapshot.results", func() error {
			var err error
			models.Results, err = readers.Results.ListByRun(ctx, item.ID)
			return err
		}),
		namedLoadTask("runSnapshot.artifacts", func() error {
			var err error
			models.Artifacts, err = readers.Artifacts.ListByRun(ctx, item.ID)
			return err
		}),
		namedLoadTask("runSnapshot.artifactContinuations", func() error {
			var err error
			models.ArtifactContinuations, err = readers.ArtifactContinuations.ListByRun(ctx, item.ID)
			return err
		}),
	}
	tasks = appendRunSnapshotObservabilityTasks(ctx, tasks, readers, item, loadMode, &models)
	tasks = appendRunSnapshotGovernanceTasks(ctx, tasks, readers, item, &models)
	tasks = appendRunSnapshotCapabilityTasks(ctx, tasks, readers, recovery, &models)
	if err := readmodelcore.RunTasks(tasks...); err != nil {
		return runSnapshotModels{}, err
	}
	return models, nil
}
