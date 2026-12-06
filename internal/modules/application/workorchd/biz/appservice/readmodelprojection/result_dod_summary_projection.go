package readmodelprojection

import (
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

// WD5 mechanical consolidation: same import contract; source list follows.

// source: dod_coverage_artifact_refs.go

func dodCoverageArtifactRefs(item workorchruntimecontract.DoDCoverageItem) []common.ArtifactID {
	artifactRefs := make([]common.ArtifactID, 0, len(item.ArtifactRefs))
	for _, ref := range item.ArtifactRefs {
		if ref != "" {
			artifactRefs = append(artifactRefs, ref)
		}
	}
	return artifactRefs
}

// source: result_summary_items.go

func resultSummaryArtifactRefs(item workorchruntimecontract.ResultSummary) []common.ArtifactID {
	if len(item.ArtifactRefs) == 0 {
		return nil
	}
	ret := make([]common.ArtifactID, 0, len(item.ArtifactRefs))
	for _, ref := range item.ArtifactRefs {
		if ref != "" {
			ret = append(ret, ref)
		}
	}
	return ret
}

func resultSummaryDoDItems(item workorchruntimecontract.ResultSummary) []workorchruntimecontract.DoDAssessmentItem {
	if len(item.DoDItems) == 0 {
		return nil
	}
	ret := make([]workorchruntimecontract.DoDAssessmentItem, 0, len(item.DoDItems))
	for _, assessmentItem := range item.DoDItems {
		ret = append(ret, mapDoDAssessmentItem(assessmentItem))
	}
	return ret
}
