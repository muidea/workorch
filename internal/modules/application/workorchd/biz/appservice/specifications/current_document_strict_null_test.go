package specifications

import (
	"strings"
	"testing"
)

func TestCurrentDocumentStrictOptionalNullVsRequiredNull(t *testing.T) {
	// Optional review.Issues as null when PASS must succeed.
	passReview := []byte(`{"review":{"Kind":"regression","Status":"PASS","SpecificationHash":"hash","Reason":"依据","EvidenceRefs":[],"RequirementIDs":[],"Issues":null}}`)
	reviewShapeRoot := objectShape(map[string]documentShape{"review": reviewShape})
	if err := validateCurrentDocument(passReview, reviewShapeRoot); err != nil {
		t.Fatalf("PASS review with Issues=null rejected: %v", err)
	}

	// Optional proposal fields as null (and inapplicable ConsumerGoalText / HistoricalProfile* as null) must succeed.
	validProposal := []byte(`{"specification":{
		"Version":1,"GoalItemRef":"goal","GoalTextHash":"hash",
		"Resources":[],"Dimensions":[{"ID":"d","Required":true,"Activated":false,"ResourceIDs":[]}],
		"Requirements":[],"Obligations":[],"Verifications":[],
		"DesignDecisions":null,
		"ExecutionProofMappings":[{"ContractRef":"runtime/dod-source-execution-proof","ConsumerItemRef":"c","RuleRef":"r","SourceItemRef":"s","ConsumerGoalText":null}],
		"EvidencePurposeMappings":[{"ContractRef":"runtime/cross-cwi-evidence-purpose","HistoricalItemRef":"h","AcceptanceItemRef":"a","HistoricalProfileID":null,"HistoricalDeliverableID":null,"HistoricalProfileHash":null,"HistoricalText":null}],
		"Reviews":[{"Kind":"regression","Status":"PASS","SpecificationHash":"hash","Reason":"依据","EvidenceRefs":[],"RequirementIDs":[],"Issues":null}]
	}}`)
	if err := validateCurrentDocument(validProposal, proposalShape); err != nil {
		t.Fatalf("proposal with optional null fields rejected: %v", err)
	}

	// Required field or array element null must reject with null_not_allowed.
	negatives := []struct {
		name    string
		payload []byte
		shape   documentShape
		wantErr string
	}{
		{
			name:    "null element in Issues array",
			payload: []byte(`{"review":{"Kind":"regression","Status":"FAIL","SpecificationHash":"hash","Reason":"依据","EvidenceRefs":[],"RequirementIDs":[],"Issues":[null]}}`),
			shape:   reviewShapeRoot,
			wantErr: "null_not_allowed",
		},
		{
			name:    "null ConsumerGoalText on goal-source execution proof mapping",
			payload: []byte(`{"specification":{"Version":1,"GoalItemRef":"goal","GoalTextHash":"hash","Resources":[],"Dimensions":[],"Requirements":[],"Obligations":[],"Verifications":[],"ExecutionProofMappings":[{"ContractRef":"runtime/goal-source-execution-proof","ConsumerItemRef":"goal","RuleRef":"r","SourceItemRef":"s","ConsumerGoalText":null}],"Reviews":[]}}`),
			shape:   proposalShape,
			wantErr: "mismatch",
		},
		{
			name:    "null HistoricalProfileID on profile-deliverable evidence mapping",
			payload: []byte(`{"specification":{"Version":1,"GoalItemRef":"goal","GoalTextHash":"hash","Resources":[],"Dimensions":[],"Requirements":[],"Obligations":[],"Verifications":[],"EvidencePurposeMappings":[{"ContractRef":"runtime/profile-deliverable-evidence-purpose","HistoricalItemRef":"profile/p/deliverable/d","AcceptanceItemRef":"a","HistoricalProfileID":null,"HistoricalDeliverableID":"d","HistoricalProfileHash":"h","HistoricalText":"t"}],"Reviews":[]}}`),
			shape:   proposalShape,
			wantErr: "presence",
		},
	}
	for _, tc := range negatives {
		t.Run(tc.name, func(t *testing.T) {
			err := validateCurrentDocument(tc.payload, tc.shape)
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("expected %q error for %s, got: %v", tc.wantErr, tc.name, err)
			}
		})
	}
}
