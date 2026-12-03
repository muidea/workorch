package bootstrapcompiler

import (
	"reflect"
	"testing"

	"github.com/muidea/workorch/internal/pkg/common"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

func TestAssignRuntimeCoverageBucketsMatchesBySpecificityThenEmitsByPriority(t *testing.T) {
	goal := &GoalInput{ID: "goal", WorkspaceID: "ws", Text: "deliver service"}
	dod := &DoDInput{ID: "dod", WorkspaceID: "ws", Items: []string{"leaf endpoint test", "template closeout summary"}}
	profiles := []runtimecontract.RuntimeProfileContract{{
		ID: "software-dev",
		DeliverableExpectations: []runtimecontract.RuntimeDeliverableExpectation{
			{ID: "source_change", Required: true, EvidenceRole: "primary_state_change", Description: "source change"},
			{ID: "validation_report", Required: true, EvidenceRole: "supplemental_evidence", Description: "validation report"},
			{ID: "version_control_snapshot", Required: true, EvidenceRole: "supplemental_evidence", Description: "git snapshot"},
		},
		EvidenceRequirements: []runtimecontract.RuntimeProfileEvidenceRequirement{
			{ID: "*", Scope: "dodItem", RequiredEvidenceKinds: []string{runtimecontract.EvidenceKindValidation}, AcceptedStepKinds: []string{runtimecontract.RuntimeBlockKindManagedValidationSession}},
			{ID: "dod-002", Scope: "dodItem", EvidenceRole: "template_closeout", RequiredEvidenceKinds: []string{runtimecontract.EvidenceKindValidation}, AcceptedStepKinds: []string{runtimecontract.RuntimeBlockKindManagedValidationSession}},
			{ID: "source_change", Scope: "deliverable", EvidenceRole: "primary_state_change", RequiredEvidenceKinds: []string{runtimecontract.EvidenceKindStateChange}, AcceptedStepKinds: []string{runtimecontract.StepKindFileWrite}},
			{ID: "validation_report", Scope: "deliverable", EvidenceRole: "supplemental_evidence", RequiredEvidenceKinds: []string{runtimecontract.EvidenceKindValidation}, AcceptedStepKinds: []string{runtimecontract.RuntimeBlockKindManagedValidationSession}},
			{ID: "version_control_snapshot", Scope: "deliverable", EvidenceRole: "supplemental_evidence", RequiredEvidenceKinds: []string{runtimecontract.EvidenceKindStateChange}, AcceptedStepKinds: []string{"git/write"}},
		},
	}}
	activation := runtimecontract.RuntimeActivationContext{
		ExecutionContract: runtimecontract.RuntimeExecutionContract{
			ProfileContracts: profiles,
			AcceptanceSlicePolicy: &runtimecontract.RuntimeAcceptanceSlicePolicy{
				SchemaVersion:            runtimecontract.RuntimeAcceptanceSlicePolicySchemaCurrent,
				MaxWorkItems:             16,
				MaxFocuses:               128,
				MaxCandidateContextItems: 16,
				CompletionPolicy:         runtimecontract.RuntimeAcceptanceSliceCompletionAll,
				ResultPolicy:             runtimecontract.RuntimeAcceptanceSliceResultAllowed,
				Groups: []runtimecontract.RuntimeAcceptanceSliceGroupPolicy{
					{ID: "slice-primary-state-change", Title: "Primary", Scope: "primary_state_change", Priority: 10, MaxWorkItems: 2, Match: runtimecontract.RuntimeAcceptanceSliceMatch{EvidenceRoles: []string{"primary_state_change"}}},
					{ID: "slice-direct-validation", Title: "Direct", Scope: "direct_validation", Priority: 20, MaxWorkItems: 16, Match: runtimecontract.RuntimeAcceptanceSliceMatch{MissingEvidenceKinds: []string{runtimecontract.EvidenceKindValidation}}},
					{ID: "slice-template-closeout", Title: "Template", Scope: "template_closeout", Priority: 25, MaxWorkItems: 16, Match: runtimecontract.RuntimeAcceptanceSliceMatch{EvidenceRoles: []string{"template_closeout"}}},
					{ID: "slice-supplemental-evidence", Title: "Supplemental", Scope: "supplemental_evidence", Priority: 30, MaxWorkItems: 12, Match: runtimecontract.RuntimeAcceptanceSliceMatch{EvidenceRoles: []string{"supplemental_evidence"}}},
					{ID: "slice-version-control-snapshot", Title: "Snapshot", Scope: "version_control_snapshot", Priority: 40, MaxWorkItems: 2, Match: runtimecontract.RuntimeAcceptanceSliceMatch{SourceRequirementIDs: []string{"version_control_snapshot"}}},
					{ID: "slice-remaining-acceptance", Title: "Remaining", Scope: "remaining_acceptance", Priority: 90, MaxWorkItems: 16, Match: runtimecontract.RuntimeAcceptanceSliceMatch{All: true}},
				},
			},
		},
	}

	compiled, err := CompileCoverage(goal, dod, activation)
	if err != nil {
		t.Fatalf("CompileCoverage: %v", err)
	}
	gotSlices := make([]string, 0, len(compiled.Slices))
	itemsBySlice := map[string][]common.CoverageWorkItemID{}
	for _, slice := range compiled.Slices {
		gotSlices = append(gotSlices, slice.ID)
		itemsBySlice[slice.ID] = slice.CoverageWorkItemIDs
	}
	wantSlices := []string{
		"slice-primary-state-change-001",
		"slice-direct-validation-001",
		"slice-template-closeout-001",
		"slice-supplemental-evidence-001",
		"slice-version-control-snapshot-001",
	}
	if !reflect.DeepEqual(gotSlices, wantSlices) {
		t.Fatalf("compiled slice order = %v, want %v", gotSlices, wantSlices)
	}
	if !reflect.DeepEqual(itemsBySlice["slice-direct-validation-001"], []common.CoverageWorkItemID{"cwi-001"}) {
		t.Fatalf("leaf item bucket = %v, want [cwi-001]", itemsBySlice["slice-direct-validation-001"])
	}
	if !reflect.DeepEqual(itemsBySlice["slice-template-closeout-001"], []common.CoverageWorkItemID{"cwi-002"}) {
		t.Fatalf("template closeout bucket = %v, want [cwi-002]", itemsBySlice["slice-template-closeout-001"])
	}
	if !reflect.DeepEqual(itemsBySlice["slice-supplemental-evidence-001"], []common.CoverageWorkItemID{"cwi-004"}) {
		t.Fatalf("validation_report bucket = %v, want [cwi-004]", itemsBySlice["slice-supplemental-evidence-001"])
	}
	if !reflect.DeepEqual(itemsBySlice["slice-version-control-snapshot-001"], []common.CoverageWorkItemID{"cwi-005"}) {
		t.Fatalf("version_control_snapshot bucket = %v, want [cwi-005]", itemsBySlice["slice-version-control-snapshot-001"])
	}
}
