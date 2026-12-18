package workorchruntimecontract

import (
	"net/http"
	"strings"
	"testing"
)

func TestPresentAdmissionClassifiesAllCanonicalOutcomes(t *testing.T) {
	tests := []struct {
		outcome  RuntimeExecutionIntentOutcome
		reason   RuntimeExecutionIntentReason
		accepted bool
		status   int
		display  string
	}{
		{RuntimeExecutionIntentReconciliationRequested, RuntimeExecutionIntentReasonCurrentRunContinuationAccepted, true, http.StatusAccepted, AdmissionDisplayAccepted},
		{RuntimeExecutionIntentReplacementPending, RuntimeExecutionIntentReasonDuplicateRestart, true, http.StatusAccepted, AdmissionDisplayAccepted},
		{RuntimeExecutionIntentRestartRequired, RuntimeExecutionIntentReasonRunNotResumable, false, http.StatusConflict, AdmissionDisplayRejected},
		{RuntimeExecutionIntentFreshActivationRequired, RuntimeExecutionIntentReasonRuntimeBootstrapMissing, false, http.StatusConflict, AdmissionDisplayRejected},
		{RuntimeExecutionIntentDefinitionChanged, RuntimeExecutionIntentReasonDefinitionChanged, false, http.StatusConflict, AdmissionDisplayRejected},
		{RuntimeExecutionIntentGovernanceRequired, RuntimeExecutionIntentReasonGovernancePending, false, http.StatusConflict, AdmissionDisplayRejected},
		{RuntimeExecutionIntentGovernanceRequired, RuntimeExecutionIntentReasonDefinitionClarificationPending, false, http.StatusConflict, AdmissionDisplayRejected},
	}
	for _, test := range tests {
		t.Run(string(test.outcome), func(t *testing.T) {
			got, err := PresentAdmission(RuntimeExecutionIntentAdmission{
				WorkspaceID: "ws-1", RequestID: "request-1", Kind: RuntimeExecutionIntentResume,
				Outcome: test.outcome, Reason: test.reason,
			})
			if err != nil {
				t.Fatalf("present admission: %v", err)
			}
			if got.Accepted != test.accepted || got.HTTPStatusCode != test.status || got.Display != test.display {
				t.Fatalf("presentation = %+v, want accepted=%t status=%d display=%q", got, test.accepted, test.status, test.display)
			}
		})
	}
	for _, reason := range []RuntimeExecutionIntentReason{
		RuntimeExecutionIntentReasonFreshIntentAbortedByOperator,
		RuntimeExecutionIntentReasonRunPreconditionRejected,
	} {
		got, err := PresentAdmission(RuntimeExecutionIntentAdmission{
			WorkspaceID: "ws-1", RequestID: "request-1", Kind: RuntimeExecutionIntentRestart,
			Outcome: RuntimeExecutionIntentFreshAborted, Reason: reason,
		})
		if err != nil {
			t.Fatalf("present aborted admission %q: %v", reason, err)
		}
		if got.Accepted || got.HTTPStatusCode != http.StatusConflict || got.Display != AdmissionDisplayRejected {
			t.Fatalf("aborted presentation = %+v", got)
		}
	}
}

func TestUnresolvedAdmissionRoundTripPreservesBothRequestIdentities(t *testing.T) {
	a := RuntimeExecutionIntentAdmission{WorkspaceID: "ws", RequestID: "current", Kind: RuntimeExecutionIntentRestart,
		Outcome: RuntimeExecutionIntentFreshUnresolved, Reason: RuntimeExecutionIntentReasonFreshResultUnknown,
		PendingRequestID: "original", PendingStartupInputHash: "startup", PendingPayloadHash: strings.Repeat("a", 64)}
	r, status, err := NewWorkspaceExecutionAdmissionResponse("workorch", "memory", "", "execution-activation", "", "", a)
	if err != nil || status != http.StatusConflict || r.Accepted || r.State != AdmissionDisplayPending || r.RunID != "" {
		t.Fatalf("unresolved was misclassified: %+v %d %v", r, status, err)
	}
	got, err := r.Admission()
	if err != nil || got != a {
		t.Fatalf("lost original identity: %+v %v", got, err)
	}
	r.State = AdmissionDisplayRejected
	if _, err := r.Admission(); err == nil {
		t.Fatal("pending was relabeled rejected")
	}
}
