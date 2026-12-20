package readmodelprojection

import (
	"strings"
	"unicode"

	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/readmodelcore"
	projectioncontract "github.com/muidea/workorch/internal/pkg/workorchprojectioncontract"
	"github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

// source: execution_dod_items.go

func runDoDItems(snapshot readmodelcore.RunSnapshotState) []string {
	if snapshot.Run.DoDID == "" {
		return nil
	}
	for _, item := range snapshot.Results {
		if item.DoDID != snapshot.Run.DoDID || item.DoDAssessment == nil {
			continue
		}
		ret := make([]string, 0, len(item.DoDAssessment.Items))
		for _, assessmentItem := range item.DoDAssessment.Items {
			if strings.TrimSpace(assessmentItem.Item) != "" {
				ret = append(ret, assessmentItem.Item)
			}
		}
		if len(ret) > 0 {
			return ret
		}
	}
	return nil
}

// source: dod_text_normalization.go

func readModelDoDItemIsLeaf(value string) bool {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return false
	}
	if strings.HasPrefix(trimmed, "#") {
		return false
	}
	content := trimReadModelDoDItemText(trimmed)
	return !(content == "" || strings.HasSuffix(content, ":") || strings.HasSuffix(content, "："))
}

func normalizeReadModelDoDText(value string) string {
	value = trimReadModelDoDItemText(value)
	value = strings.NewReplacer("**", "", "__", "", "`", "", "（", "(", "）", ")").Replace(value)
	var builder strings.Builder
	for _, r := range strings.ToLower(value) {
		if unicode.IsSpace(r) || unicode.IsPunct(r) || unicode.IsSymbol(r) {
			continue
		}
		builder.WriteRune(r)
	}
	return builder.String()
}

// source: dod_evidence_item.go

func dodEvidenceItemFromAssessment(assessmentItem workorchruntimecontract.DoDAssessmentItem, evidenceIndex map[string]struct{}) projectioncontract.DoDEvidenceItem {
	refs := compactUniqueStrings(cloneReadModelStringSlice(assessmentItem.EvidenceRefs))
	missing := make([]string, 0)
	for _, ref := range refs {
		if _, ok := evidenceIndex[ref]; !ok {
			missing = append(missing, ref)
		}
	}
	status := "missing"
	if len(refs) > 0 && len(missing) == 0 {
		status = "linked"
	} else if len(refs) > 0 && len(missing) < len(refs) {
		status = "partial"
	}
	return projectioncontract.DoDEvidenceItem{
		Item:                assessmentItem.Item,
		State:               assessmentItem.State,
		FailureReason:       assessmentItem.FailureReason,
		Confidence:          assessmentItem.Confidence,
		SourceNote:          assessmentItem.SourceNote,
		EvidenceRefs:        refs,
		EvidenceStatus:      status,
		MissingEvidenceRefs: missing,
	}
}

// source: dod_leaf_missing.go

func missingRequiredDoDLeafItems(required []string, assessed []workorchruntimecontract.DoDAssessmentItem) []string {
	if len(required) == 0 {
		return nil
	}
	covered := coveredDoDLeafItems(assessed)
	missing := make([]string, 0)
	for _, raw := range required {
		requiredNormalized := normalizeReadModelDoDText(raw)
		if requiredNormalized == "" {
			continue
		}
		if !isDoDLeafCovered(requiredNormalized, covered) {
			missing = append(missing, raw)
		}
	}
	return compactUniqueStrings(missing)
}

func coveredDoDLeafItems(assessed []workorchruntimecontract.DoDAssessmentItem) []string {
	covered := make([]string, 0, len(assessed))
	for _, item := range assessed {
		if strings.TrimSpace(item.State) != "satisfied" {
			continue
		}
		normalized := normalizeReadModelDoDText(item.Item)
		if normalized != "" {
			covered = append(covered, normalized)
		}
	}
	return covered
}

// source: dod_assessment_projection.go

// WD5 mechanical consolidation: same import contract; source list follows.

// source: dod_assessment.go

func mapDoDAssessment(item workorchruntimecontract.DoDAssessment) *workorchruntimecontract.DoDAssessment {
	if item.Summary == "" &&
		len(item.Items) == 0 &&
		item.GoalCoverage == nil &&
		item.AcceptanceDimensions == nil &&
		item.DeliverableCoverage == nil &&
		!item.Satisfied {
		return nil
	}
	ret := &workorchruntimecontract.DoDAssessment{
		Satisfied:            item.Satisfied,
		Summary:              item.Summary,
		GoalCoverage:         mapDoDCoverage(item.GoalCoverage),
		AcceptanceDimensions: mapDoDCoverage(item.AcceptanceDimensions),
		DeliverableCoverage:  mapDoDCoverage(item.DeliverableCoverage),
	}
	if len(item.Items) > 0 {
		ret.Items = make([]workorchruntimecontract.DoDAssessmentItem, 0, len(item.Items))
		for _, assessmentItem := range item.Items {
			ret.Items = append(ret.Items, mapDoDAssessmentItem(assessmentItem))
		}
	}
	return ret
}

// source: dod_assessment_item.go

func mapDoDAssessmentItem(item workorchruntimecontract.DoDAssessmentItem) workorchruntimecontract.DoDAssessmentItem {
	return workorchruntimecontract.DoDAssessmentItem{
		Item:          item.Item,
		State:         item.State,
		EvidenceRefs:  cloneReadModelStringSlice(item.EvidenceRefs),
		FailureReason: item.FailureReason,
		Confidence:    item.Confidence,
		SourceNote:    item.SourceNote,
	}
}

// source: dod_coverage_mapping.go

func mapDoDCoverage(item *workorchruntimecontract.DoDCoverage) *workorchruntimecontract.DoDCoverage {
	if item == nil {
		return nil
	}
	ret := &workorchruntimecontract.DoDCoverage{
		Satisfied: item.Satisfied,
		Summary:   item.Summary,
	}
	if len(item.Items) > 0 {
		ret.Items = make([]workorchruntimecontract.DoDCoverageItem, 0, len(item.Items))
		for _, coverageItem := range item.Items {
			ret.Items = append(ret.Items, mapDoDCoverageItem(coverageItem))
		}
	}
	return ret
}

func mapDoDCoverageItem(item workorchruntimecontract.DoDCoverageItem) workorchruntimecontract.DoDCoverageItem {
	return workorchruntimecontract.DoDCoverageItem{
		ID:           item.ID,
		Deliverable:  item.Deliverable,
		Name:         item.Name,
		Path:         item.Path,
		Goal:         item.Goal,
		GoalItem:     item.GoalItem,
		Item:         item.Item,
		Requirement:  item.Requirement,
		State:        item.State,
		EvidenceRefs: cloneReadModelStringSlice(item.EvidenceRefs),
		ArtifactRefs: dodCoverageArtifactRefs(item),
	}
}

// source: result_summary.go

func mapResultSummary(item workorchruntimecontract.ResultSummary) *workorchruntimecontract.ResultSummary {
	if item.GoalOutcome == "" &&
		len(item.DoDItems) == 0 &&
		item.ImplementationSummary == "" &&
		item.VerificationSummary == "" &&
		len(item.EvidenceRefs) == 0 &&
		len(item.ArtifactRefs) == 0 &&
		len(item.KnownLimitations) == 0 &&
		len(item.ResidualRisks) == 0 &&
		len(item.NextActions) == 0 &&
		len(item.Diagnostics.Fields) == 0 {
		return nil
	}
	ret := &workorchruntimecontract.ResultSummary{
		GoalOutcome:           item.GoalOutcome,
		ImplementationSummary: item.ImplementationSummary,
		VerificationSummary:   item.VerificationSummary,
		EvidenceRefs:          cloneReadModelStringSlice(item.EvidenceRefs),
		ArtifactRefs:          resultSummaryArtifactRefs(item),
		KnownLimitations:      cloneReadModelStringSlice(item.KnownLimitations),
		ResidualRisks:         cloneReadModelStringSlice(item.ResidualRisks),
		NextActions:           cloneReadModelStringSlice(item.NextActions),
		Diagnostics:           item.Diagnostics.Clone(),
	}
	ret.DoDItems = resultSummaryDoDItems(item)
	return ret
}
