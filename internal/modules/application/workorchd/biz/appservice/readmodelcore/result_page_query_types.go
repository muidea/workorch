package readmodelcore

import projectioncontract "github.com/muidea/workorch/internal/pkg/workorchprojectioncontract"

type ResultPage struct {
	RunID   string                      `json:"runId"`
	Results []projectioncontract.Result `json:"results,omitempty"`
	projectioncontract.CursorPage
}

type ArtifactPage struct {
	RunID     string                        `json:"runId"`
	Artifacts []projectioncontract.Artifact `json:"artifacts,omitempty"`
	projectioncontract.CursorPage
}
