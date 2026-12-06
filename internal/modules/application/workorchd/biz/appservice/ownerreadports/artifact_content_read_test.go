package ownerreadports

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"testing"

	magicevent "github.com/muidea/magicCommon/event"
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/workorchdeps"
	"github.com/muidea/workorch/internal/pkg/workorchprojectioncontract"
)

type stubArtifactContentResultReadView struct {
	workorchprojectioncontract.ResultReadView
	readFn func(context.Context, common.WorkspaceID, common.RunID, string) (workorchprojectioncontract.ArtifactContentRead, error)
}

func (s stubArtifactContentResultReadView) ReadArtifactContent(ctx context.Context, workspaceID common.WorkspaceID, runID common.RunID, uri string) (workorchprojectioncontract.ArtifactContentRead, error) {
	return s.readFn(ctx, workspaceID, runID, uri)
}

func TestReadArtifactContentByResultOwnerCommandValidatesScopeHashAndCopy(t *testing.T) {
	workspaceID := common.WorkspaceID("ws-artifact-content-port")
	runID := common.RunID("run-artifact-content-port")
	uri := "workorch://workspaces/ws-artifact-content-port/artifacts/run-artifact-content-port/result.txt"
	body := []byte("owner content\n")
	hash := sha256.Sum256(body)
	ownerResult := workorchprojectioncontract.ArtifactContentRead{
		ArtifactID: "artifact-content-port", WorkspaceID: workspaceID, RunID: runID,
		URI: uri, FileName: "result.txt", ContentType: "text/plain; charset=utf-8",
		Content: body, ContentSHA256: hex.EncodeToString(hash[:]),
	}
	responseValue := ownerResult.Clone()

	hub := magicevent.NewHub(8)
	t.Cleanup(func() { hub.Terminate(context.Background()) })
	workorchdeps.RegisterResultReadView(hub, stubArtifactContentResultReadView{
		readFn: func(readCtx context.Context, gotWorkspace common.WorkspaceID, gotRun common.RunID, gotURI string) (workorchprojectioncontract.ArtifactContentRead, error) {
			if gotWorkspace != workspaceID || gotRun != runID || gotURI != uri || common.RuntimeWorkspaceIDFromContext(readCtx) != workspaceID {
				t.Fatalf("read content args = %q/%q/%q scope=%q", gotWorkspace, gotRun, gotURI, common.RuntimeWorkspaceIDFromContext(readCtx))
			}
			return responseValue, nil
		},
	})
	t.Cleanup(func() { workorchdeps.UnregisterResultReadView(hub) })

	ctx := common.ContextWithRuntimeWorkspaceID(context.Background(), workspaceID)
	got, err := ReadArtifactContentByResultOwnerCommand(ctx, hub, workspaceID, runID, uri)
	if err != nil {
		t.Fatal(err)
	}
	got.Content[0] = 'X'
	if string(ownerResult.Content) != "owner content\n" {
		t.Fatalf("caller content aliases owner response: %q", ownerResult.Content)
	}

	drifted := ownerResult.Clone()
	drifted.Content[0] = 'X'
	responseValue = drifted
	if _, err := ReadArtifactContentByResultOwnerCommand(ctx, hub, workspaceID, runID, uri); !errors.Is(err, common.ErrInvalidArgument) {
		t.Fatalf("hash drift err = %v, want invalid argument", err)
	}

	responseValue = ownerResult.Clone()
	responseValue.RunID = "run-other"
	if _, err := ReadArtifactContentByResultOwnerCommand(ctx, hub, workspaceID, runID, uri); !errors.Is(err, common.ErrConflict) {
		t.Fatalf("scope mismatch err = %v, want conflict", err)
	}
}
