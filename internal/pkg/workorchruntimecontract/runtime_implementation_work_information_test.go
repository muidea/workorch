package workorchruntimecontract

import (
	"slices"
	"strings"
	"testing"

	"github.com/muidea/workorch/internal/pkg/common"
)

func TestRuntimeImplementationWorkInformationScopingValidationAndHash(t *testing.T) {
	cwi := common.CoverageWorkItemID("cwi-v2")
	otherCWI := common.CoverageWorkItemID("cwi-other")

	info := RuntimeImplementationWorkInformation{
		CoverageWorkItemID: cwi,
		PurposeRef:         "implementation-work-info/cwi-v2/abc",
		TicketID:           "ticket-1",
		ResolutionID:       "resolution-1",
		Summary:            "Use direct local HTTP server rather than userns helper.",
	}
	if err := info.Validate(); err != nil {
		t.Fatalf("valid info rejected: %v", err)
	}

	for name, bad := range map[string]RuntimeImplementationWorkInformation{
		"empty CWI":      {PurposeRef: info.PurposeRef, TicketID: info.TicketID, ResolutionID: info.ResolutionID, Summary: info.Summary},
		"empty ref":      {CoverageWorkItemID: cwi, TicketID: info.TicketID, ResolutionID: info.ResolutionID, Summary: info.Summary},
		"empty ticket":   {CoverageWorkItemID: cwi, PurposeRef: info.PurposeRef, ResolutionID: info.ResolutionID, Summary: info.Summary},
		"empty res":      {CoverageWorkItemID: cwi, PurposeRef: info.PurposeRef, TicketID: info.TicketID, Summary: info.Summary},
		"empty summary":  {CoverageWorkItemID: cwi, PurposeRef: info.PurposeRef, TicketID: info.TicketID, ResolutionID: info.ResolutionID},
		"whitespace sum": {CoverageWorkItemID: cwi, PurposeRef: info.PurposeRef, TicketID: info.TicketID, ResolutionID: info.ResolutionID, Summary: " untrimmed"},
		"oversized sum":  {CoverageWorkItemID: cwi, PurposeRef: info.PurposeRef, TicketID: info.TicketID, ResolutionID: info.ResolutionID, Summary: strings.Repeat("a", RuntimeValidationInputReviewMaxReasonBytes+1)},
	} {
		if err := bad.Validate(); err == nil {
			t.Fatalf("%s unexpectedly accepted", name)
		}
	}

	obligations := []RuntimeSemanticProofObligation{
		{CoverageWorkItemID: cwi, ImplementationWork: &RuntimeSemanticImplementationWork{}},
		{CoverageWorkItemID: otherCWI}, // not implementation work
	}
	filtered := RuntimeSemanticImplementationWorkInformationForObligations([]RuntimeImplementationWorkInformation{
		{CoverageWorkItemID: otherCWI, PurposeRef: "p-other", TicketID: "t-2", ResolutionID: "res-2", Summary: "ignored"},
		{CoverageWorkItemID: cwi, PurposeRef: "p-2", TicketID: "t-1b", ResolutionID: "res-b", Summary: "second fact"},
		info,
	}, obligations)
	if len(filtered) != 2 || filtered[0].ResolutionID != "res-b" || filtered[1].ResolutionID != "resolution-1" {
		t.Fatalf("unexpected CWI filter/sort result: %+v", filtered)
	}

	// Empty ImplementationWorkInformation leaves base manifest hash unchanged.
	baseManifest := RuntimeSemanticPlanManifest{
		SchemaVersion:             RuntimeSemanticPlanManifestSchemaCurrent,
		WorkspaceID:               "ws",
		RunID:                     "run",
		DefinitionRevision:        "def",
		DefinitionSeedHash:        "seed",
		OperationContractRevision: "op",
		CoverageItems:             []RuntimeCoverageItem{{ID: cwi}},
		ProofObligations:          obligations,
	}
	baseHash := StableRuntimeSemanticPlanManifestHash(baseManifest)
	withInfo := baseManifest.Clone()
	withInfo.ImplementationWorkInformation = []RuntimeImplementationWorkInformation{info}
	infoHash := StableRuntimeSemanticPlanManifestHash(withInfo)
	if infoHash == baseHash {
		t.Fatal("ImplementationWorkInformation did not change manifest hash")
	}
	withInfo.Hash = infoHash
	if err := validateRuntimeSemanticImplementationWorkInformation(withInfo); err != nil {
		t.Fatalf("manifest validation failed: %v", err)
	}

	// Budget limit enforcement per CWI and duplicate ResolutionID rejection.
	overBudget := withInfo.Clone()
	overBudget.ImplementationWorkInformation = append(overBudget.ImplementationWorkInformation,
		RuntimeImplementationWorkInformation{CoverageWorkItemID: cwi, PurposeRef: "p-2", TicketID: "t-2", ResolutionID: "res-2", Summary: "second"},
		RuntimeImplementationWorkInformation{CoverageWorkItemID: cwi, PurposeRef: "p-3", TicketID: "t-3", ResolutionID: "res-3", Summary: "third"},
	)
	if err := validateRuntimeSemanticImplementationWorkInformation(overBudget); err == nil {
		t.Fatal("exceeding MaxImplementationWorkInformationResolutionsPerCWI unexpectedly succeeded")
	}

	dupRes := withInfo.Clone()
	dupRes.ImplementationWorkInformation = append(dupRes.ImplementationWorkInformation, info)
	if err := validateRuntimeSemanticImplementationWorkInformation(dupRes); err == nil {
		t.Fatal("duplicate resolution unexpectedly succeeded")
	}

	// Cloning isolates slice storage.
	cloned := genCloneRuntimeSemanticPlanManifest(withInfo)
	cloned.ImplementationWorkInformation[0].Summary = "mutated"
	if withInfo.ImplementationWorkInformation[0].Summary != info.Summary {
		t.Fatal("genCloneRuntimeSemanticPlanManifest aliased ImplementationWorkInformation")
	}

	// Verify retirement validation rejects non-matching reasons carrying ImplementationWorkResolutionID.
	badGen := RuntimeSemanticPlanningGeneration{
		RetiredAtStateRevision:         2,
		Reason:                         RuntimeSemanticPlanningRetirementImplementationPurpose,
		ImplementationWorkResolutionID: "res-1",
	}
	if err := badGen.Validate(); err == nil {
		t.Fatal("non-info retirement accepted ImplementationWorkResolutionID")
	}

	// Verify budget constant invariant stays within reasonable small positive bound.
	if MaxImplementationWorkInformationResolutionsPerCWI <= 0 || !slices.Contains([]RuntimeSemanticPlanningRetirementReason{RuntimeSemanticPlanningRetirementImplementationWorkInformation}, "implementation_work_information") {
		t.Fatal("unexpected contract constants")
	}
}
