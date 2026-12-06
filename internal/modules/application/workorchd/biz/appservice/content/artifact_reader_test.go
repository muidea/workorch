package content

import (
	"context"
	"errors"
	"testing"

	magicevent "github.com/muidea/magicCommon/event"
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/workorchdeps"
	"github.com/muidea/workorch/internal/pkg/workorchprojectioncontract"
)

type stubResultContentReadView struct {
	workorchprojectioncontract.ResultReadView
	readFn func(context.Context, common.WorkspaceID, common.RunID, string) (workorchprojectioncontract.ArtifactContentRead, error)
}

func (s stubResultContentReadView) ReadArtifactContent(ctx context.Context, workspaceID common.WorkspaceID, runID common.RunID, uri string) (workorchprojectioncontract.ArtifactContentRead, error) {
	return s.readFn(ctx, workspaceID, runID, uri)
}

func TestReadArtifactUsesResultOwnerContentCommandWithURIWorkspaceScope(t *testing.T) {
	rawHub := magicevent.NewHub(8)
	defer rawHub.Terminate(context.Background())
	var capturedWorkspace common.WorkspaceID
	var capturedArgWorkspace common.WorkspaceID
	var capturedRun common.RunID
	var capturedURI string
	workorchdeps.RegisterResultReadView(rawHub, stubResultContentReadView{
		readFn: func(readCtx context.Context, workspaceID common.WorkspaceID, runID common.RunID, uri string) (workorchprojectioncontract.ArtifactContentRead, error) {
			capturedWorkspace = common.RuntimeWorkspaceIDFromContext(readCtx)
			capturedArgWorkspace = workspaceID
			capturedRun = runID
			capturedURI = uri
			return workorchprojectioncontract.ArtifactContentRead{}, common.ErrNotFound
		},
	})
	defer workorchdeps.UnregisterResultReadView(rawHub)

	reader := NewReader(rawHub)
	_, err := reader.ReadArtifact(context.Background(), "workorch://workspaces/ws-artifact-scope/artifacts/run-001/result-summary.txt")
	if !errors.Is(err, common.ErrNotFound) {
		t.Fatalf("ReadArtifact err = %v, want not found after scoped owner list", err)
	}
	if capturedWorkspace != "ws-artifact-scope" || capturedArgWorkspace != "ws-artifact-scope" || capturedRun != "run-001" || capturedURI == "" {
		t.Fatalf("captured scope = workspace:%q arg:%q run:%q, want URI workspace/run", capturedWorkspace, capturedArgWorkspace, capturedRun)
	}
}
