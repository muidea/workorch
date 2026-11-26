package workspace

import (
	"encoding/json"
	"strings"
	"testing"

	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

func TestAuthoringOptionalNullAcceptanceVsRequiredNullRejection(t *testing.T) {
	_, mapping, _ := fullSizeMappingFixture(t)
	mapping.ExecutionProofMappings = []GoalExecutionProofMapping{
		{
			ContractRef:     runtimecontract.RuntimeDoDSourceExecutionProof,
			ConsumerItemRef: "consumer",
			RuleRef:         "rule",
			SourceItemRef:   "source",
		},
		{
			ContractRef:      runtimecontract.RuntimeGoalSourceExecutionProof,
			ConsumerItemRef:  DefinitionAuthoringGoalItemRef,
			RuleRef:          "goal-rule",
			SourceItemRef:    "source",
			ConsumerGoalText: "goal text",
		},
	}
	mapping.EvidencePurposeMappings = []GoalEvidencePurposeMapping{
		{
			ContractRef:       runtimecontract.RuntimeCrossCWIEvidencePurpose,
			HistoricalItemRef: "history",
			AcceptanceItemRef: "current",
		},
		{
			ContractRef:             runtimecontract.RuntimeProfileDeliverableEvidencePurpose,
			HistoricalItemRef:       "profile/p/deliverable/d",
			AcceptanceItemRef:       "current",
			HistoricalProfileID:     "p",
			HistoricalDeliverableID: "d",
			HistoricalProfileHash:   "h",
			HistoricalText:          "deliverable text",
		},
	}
	mapping.ProfileAcceptanceSelections = []DefinitionProfileAcceptanceSelection{{SourceRef: "profile", AcceptanceItemRef: "item"}}
	mapping.DesignDecisions = []GoalSpecificationDesignDecision{{CandidateItemRef: "item", Decision: "decision", VerificationBasis: "basis"}}
	mapping.IssueResolutions = []DefinitionAuthoringIssueResolution{{IssueRef: "issue", Change: "changed"}}

	audit := mappingAuditFixture(t, mapping)
	var root map[string]any
	if err := json.Unmarshal(audit.Document.Content, &root); err != nil {
		t.Fatal(err)
	}
	m := root["mapping"].(map[string]any)
	// Set every optional top-level extension and inapplicable conditional field to explicit null.
	m["DesignDecisions"] = nil
	m["IssueResolutions"] = nil
	m["ProfileAcceptanceSelections"] = nil
	execMappings := m["ExecutionProofMappings"].([]any)
	execMappings[0].(map[string]any)["ConsumerGoalText"] = nil // DoD mapping allows ConsumerGoalText=null
	evidMappings := m["EvidencePurposeMappings"].([]any)
	cross := evidMappings[0].(map[string]any) // cross-cwi allows 4 HistoricalProfile*=null
	cross["HistoricalProfileID"] = nil
	cross["HistoricalDeliverableID"] = nil
	cross["HistoricalProfileHash"] = nil
	cross["HistoricalText"] = nil

	validBytes, err := json.Marshal(root)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := decodeCurrentMappingFixture(validBytes)
	if err != nil {
		t.Fatalf("optional null fields rejected: %v", err)
	}
	if len(decoded.DesignDecisions) != 0 || len(decoded.IssueResolutions) != 0 || len(decoded.ProfileAcceptanceSelections) != 0 {
		t.Fatalf("expected empty optional slices after null decode: %+v", decoded)
	}

	// Whole optional array fields set to null must also succeed.
	m["ExecutionProofMappings"] = nil
	m["EvidencePurposeMappings"] = nil
	allOptNull, _ := json.Marshal(root)
	if _, err := decodeCurrentMappingFixture(allOptNull); err != nil {
		t.Fatalf("optional array fields as null rejected: %v", err)
	}

	// Conditionally required fields and required array items must reject null.
	negatives := []struct {
		name   string
		mutate func(map[string]any)
	}{
		{
			name: "ConsumerGoalText null on goal-source mapping",
			mutate: func(r map[string]any) {
				r["mapping"].(map[string]any)["ExecutionProofMappings"].([]any)[1].(map[string]any)["ConsumerGoalText"] = nil
			},
		},
		{
			name: "HistoricalProfileID null on profile-deliverable mapping",
			mutate: func(r map[string]any) {
				r["mapping"].(map[string]any)["EvidencePurposeMappings"].([]any)[1].(map[string]any)["HistoricalProfileID"] = nil
			},
		},
		{
			name: "null item inside DesignDecisions array",
			mutate: func(r map[string]any) {
				r["mapping"].(map[string]any)["DesignDecisions"] = []any{nil}
			},
		},
	}
	for _, tc := range negatives {
		t.Run(tc.name, func(t *testing.T) {
			var copyRoot map[string]any
			_ = json.Unmarshal(audit.Document.Content, &copyRoot)
			tc.mutate(copyRoot)
			raw, _ := json.Marshal(copyRoot)
			if _, err := decodeCurrentMappingFixture(raw); err == nil || (!strings.Contains(err.Error(), "null_not_allowed") && !strings.Contains(err.Error(), "mismatch") && !strings.Contains(err.Error(), "presence")) {
				t.Fatalf("expected rejection for %s, got: %v", tc.name, err)
			}
		})
	}
}
