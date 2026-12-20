package readmodelprojection

import (
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/readmodelcore"
	resultmodel "github.com/muidea/workorch/internal/modules/blocks/result/pkg/models"
	"github.com/muidea/workorch/internal/pkg/workorchprojectioncontract"
)

// evidenceProjector is a typed, stateless read-only facade table.
type evidenceProjector struct {
	PageResults   func([]*resultmodel.Result, workorchprojectioncontract.RunResourcePageQuery) readmodelcore.ResultPage
	PageArtifacts func([]*resultmodel.Artifact, workorchprojectioncontract.RunResourcePageQuery) readmodelcore.ArtifactPage
}

// EvidenceProjection returns the one typed application-facing evidence page
// facade. It only maps already-read owner facts and never issues a command.
func EvidenceProjection() evidenceProjector {
	return evidenceProjector{
		PageResults:   pageRunResults,
		PageArtifacts: pageRunArtifacts,
	}
}
