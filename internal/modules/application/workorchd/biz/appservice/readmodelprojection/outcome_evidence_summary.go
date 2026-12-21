package readmodelprojection

import (
	"github.com/muidea/workorch/internal/pkg/common"
	projectioncontract "github.com/muidea/workorch/internal/pkg/workorchprojectioncontract"
)

// WD5 mechanical consolidation: same import contract; source list follows.

// source: run_outcome_result.go

func applyRunOutcomeTerminalResult(ret *projectioncontract.RunDisplayOutcome, result projectioncontract.Result) {
	if result.State == string(common.ResultStateAccepted) {
		ret.State = "accepted"
		ret.Accepted = true
	} else {
		ret.State = "failed"
		ret.Reason = result.Summary
	}
	ret.Terminal = true
	ret.ResultID = result.ID
	ret.Summary = result.Summary
	ret.EvidenceRefs = compactUniqueStrings(result.EvidenceRefs)
	ret.ArtifactRefs = compactUniqueStrings(result.ArtifactRefs)
}
