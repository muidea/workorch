package appservice

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/muidea/workorch/internal/pkg/workorchdefinitioncontract"
)

func TestReadWorkspaceTemplateWithBackendUsesFocusedWorkspacePort(t *testing.T) {
	ctx := context.Background()
	dataRoot := t.TempDir()
	created, err := CreateWorkspaceTemplateWithSession(ctx, mustTestRuntimeSession(ctx, "file", dataRoot), workorchdefinitioncontract.WorkspaceTemplate{
		ID:       " template-read ",
		Name:     " Template Read ",
		GoalText: "ship it",
		DoDItems: []string{"done"},
	})
	if err != nil {
		t.Fatalf("CreateWorkspaceTemplateWithBackend: %v", err)
	}

	read, err := ReadWorkspaceTemplateWithSession(ctx, mustTestRuntimeSession(ctx, "file", dataRoot), " template-read ")
	if err != nil {
		t.Fatalf("ReadWorkspaceTemplateWithBackend: %v", err)
	}
	if read.ID != created.ID || read.Name != created.Name || read.GoalText != "ship it" {
		t.Fatalf("read = %+v, want created template %+v", read, created)
	}
}

func TestBuiltinWorkspaceTemplatesUseProgramContentWithoutCatalogWrites(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	for attempt := 0; attempt < 2; attempt++ {
		templates, err := ListWorkspaceTemplatesWithSession(ctx, mustTestRuntimeSession(ctx, "file", root))
		if err != nil || len(templates) == 0 {
			t.Fatalf("templates: %d %v", len(templates), err)
		}
		for _, template := range templates {
			if !template.Builtin {
				t.Fatalf("missing read-only provenance for %s", template.ID)
			}
		}
		software, err := ReadWorkspaceTemplateWithSession(ctx, mustTestRuntimeSession(ctx, "file", root), "software-dev")
		if err != nil || !software.Builtin {
			t.Fatalf("builtin read: %v", err)
		}
		if _, err := os.Stat(filepath.Join(root, "catalog", "workspace_templates.json")); !os.IsNotExist(err) {
			t.Fatalf("builtin catalog persisted: %v", err)
		}
	}
}
