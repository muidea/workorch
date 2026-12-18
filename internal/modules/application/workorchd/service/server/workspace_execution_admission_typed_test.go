package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	cd "github.com/muidea/magicCommon/def"
	magicevent "github.com/muidea/magicCommon/event"
	workorchdevents "github.com/muidea/workorch/internal/modules/application/workorchd/pkg/events"
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/workorchdefinitioncontract"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

type recordingWorkspaceExecutionSubmitter struct {
	commands []workorchdevents.WorkspaceRunRequestedCommand
}

type fixedWorkspaceExecutionAdmission struct {
	outcome runtimecontract.RuntimeExecutionIntentOutcome
	reason  runtimecontract.RuntimeExecutionIntentReason
	calls   []workorchdevents.WorkspaceRunRequestedCommand
	failure error
}

func (a *fixedWorkspaceExecutionAdmission) AdmitWorkspaceExecution(_ context.Context, _ string, command workorchdevents.WorkspaceRunRequestedCommand) (workorchdevents.WorkspaceRunRequestedResult, error) {
	a.calls = append(a.calls, command)
	if a.failure != nil {
		return workorchdevents.WorkspaceRunRequestedResult{}, a.failure
	}
	if a.outcome == runtimecontract.RuntimeExecutionIntentFreshUnresolved {
		return workorchdevents.WorkspaceRunRequestedResult{WorkspaceID: command.WorkspaceID, RequestID: command.RequestID,
			Kind: runtimecontract.RuntimeExecutionIntentRestart, Outcome: a.outcome, Reason: a.reason,
			PendingRequestID: "original-request", PendingStartupInputHash: "startup", PendingPayloadHash: strings.Repeat("a", 64)}, nil
	}
	return workorchdevents.WorkspaceRunRequestedResult{
		WorkspaceID: command.WorkspaceID,
		RunID:       "run-typed-http",
		RequestID:   command.RequestID,
		Kind:        runtimecontract.RuntimeExecutionIntentKind(command.Intent),
		Outcome:     a.outcome,
		Reason:      a.reason,
	}, nil
}

func (a *fixedWorkspaceExecutionAdmission) AbortUnresolvedWorkspaceExecution(_ context.Context, workspaceID common.WorkspaceID, req workorchdefinitioncontract.WorkspaceAbortUnresolvedExecutionRequest) (workorchdevents.WorkspaceRunRequestedResult, error) {
	if a.failure != nil {
		return workorchdevents.WorkspaceRunRequestedResult{}, a.failure
	}
	return workorchdevents.WorkspaceRunRequestedResult{
		WorkspaceID: workspaceID,
		RequestID:   req.PendingRequestID,
		Kind:        runtimecontract.RuntimeExecutionIntentRestart,
		Outcome:     runtimecontract.RuntimeExecutionIntentFreshAborted,
		Reason:      runtimecontract.RuntimeExecutionIntentReasonFreshIntentAbortedByOperator,
	}, nil
}

func TestWorkspaceExecutionHTTPReportsSourceConflictBeforeAnyRunExists(t *testing.T) {
	profiles := []runtimecontract.RuntimeProfileContract{{ID: "original", DeliverableExpectations: []runtimecontract.RuntimeDeliverableExpectation{{ID: "delivery", Required: true, Description: "原义务\r\n全文", RequiredEvidencePurposeContractRef: runtimecontract.RuntimeProfileDeliverableEvidencePurpose}}}}
	failure := runtimecontract.ValidateRuntimeSourceObligationApplicability(nil, profiles)
	if failure == nil {
		t.Fatal("fixture must fail required source gate")
	}
	state := newTestServerState(t, normalizeConfig(Config{Backend: "memory"}))
	port := &fixedWorkspaceExecutionAdmission{failure: failure}
	state.workspaceExecutionAdmission = port
	request := httptest.NewRequest(http.MethodPost, "/api/v1/workorch/workspaces/ws-no-run/execution-activations", strings.NewReader(`{"intent":"restart","requestId":"original-request"}`))
	request.Header.Set("Content-Type", "application/json")
	recorder := httptest.NewRecorder()
	newMuxWithState(state).ServeHTTP(recorder, request)
	var response errorResponse
	if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if recorder.Code != http.StatusConflict || response.Code != runtimecontract.RuntimeSourceObligationConflictCode || response.Stage != "current_source_applicability" || response.Error != failure.Error() || len(port.calls) != 1 {
		t.Fatalf("source conflict lost code, stage or original error: status=%d response=%+v calls=%d", recorder.Code, response, len(port.calls))
	}
}

func TestWorkspaceExecutionHTTPUnresolvedIsNotAcceptedOrRejected(t *testing.T) {
	state := newTestServerState(t, normalizeConfig(Config{Backend: "memory"}))
	port := &fixedWorkspaceExecutionAdmission{outcome: runtimecontract.RuntimeExecutionIntentFreshUnresolved, reason: runtimecontract.RuntimeExecutionIntentReasonFreshResultUnknown}
	state.workspaceExecutionAdmission = port
	req := httptest.NewRequest(http.MethodPost, "/api/v1/workorch/workspaces/ws-pending/execution-activations", strings.NewReader(`{"intent":"restart","requestId":"current-request"}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	newMuxWithState(state).ServeHTTP(rec, req)
	var response runtimecontract.WorkspaceExecutionAdmissionResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusConflict || response.Accepted || response.State != runtimecontract.AdmissionDisplayPending || response.RequestID != "current-request" || response.PendingRequestID != "original-request" || response.RunID != "" || len(port.calls) != 1 {
		t.Fatalf("lost pending facts: status=%d response=%+v calls=%d", rec.Code, response, len(port.calls))
	}
	if _, err := response.Admission(); err != nil {
		t.Fatal(err)
	}
}

func TestWorkspaceExecutionHTTPClassifiesAllOwnerOutcomesWithoutLosingIdentity(t *testing.T) {
	tests := []struct {
		outcome runtimecontract.RuntimeExecutionIntentOutcome
		reason  runtimecontract.RuntimeExecutionIntentReason
		status  int
		state   string
	}{
		{runtimecontract.RuntimeExecutionIntentReconciliationRequested, runtimecontract.RuntimeExecutionIntentReasonCurrentRunContinuationAccepted, http.StatusAccepted, runtimecontract.AdmissionDisplayAccepted},
		{runtimecontract.RuntimeExecutionIntentReplacementPending, runtimecontract.RuntimeExecutionIntentReasonDuplicateRestart, http.StatusAccepted, runtimecontract.AdmissionDisplayAccepted},
		{runtimecontract.RuntimeExecutionIntentRestartRequired, runtimecontract.RuntimeExecutionIntentReasonRunNotResumable, http.StatusConflict, runtimecontract.AdmissionDisplayRejected},
		{runtimecontract.RuntimeExecutionIntentFreshActivationRequired, runtimecontract.RuntimeExecutionIntentReasonRuntimeBootstrapMissing, http.StatusConflict, runtimecontract.AdmissionDisplayRejected},
		{runtimecontract.RuntimeExecutionIntentDefinitionChanged, runtimecontract.RuntimeExecutionIntentReasonDefinitionChanged, http.StatusConflict, runtimecontract.AdmissionDisplayRejected},
		{runtimecontract.RuntimeExecutionIntentGovernanceRequired, runtimecontract.RuntimeExecutionIntentReasonGovernancePending, http.StatusConflict, runtimecontract.AdmissionDisplayRejected},
		{runtimecontract.RuntimeExecutionIntentGovernanceRequired, runtimecontract.RuntimeExecutionIntentReasonDefinitionClarificationPending, http.StatusConflict, runtimecontract.AdmissionDisplayRejected},
	}
	state := newTestServerState(t, normalizeConfig(Config{Backend: "memory"}))
	admissionPort := &fixedWorkspaceExecutionAdmission{}
	state.workspaceExecutionAdmission = admissionPort
	handler := newMuxWithState(state)
	for index, test := range tests {
		t.Run(string(test.outcome), func(t *testing.T) {
			admissionPort.outcome = test.outcome
			admissionPort.reason = test.reason
			requestID := "request-outcome-" + string(rune('a'+index))
			req := httptest.NewRequest(http.MethodPost, "/api/v1/workorch/workspaces/ws-typed-http/execution-activations", strings.NewReader(`{"intent":"resume","requestId":"`+requestID+`","reason":"operator_request","source":"test"}`))
			req.Header.Set("Content-Type", "application/json")
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			if rec.Code != test.status {
				t.Fatalf("status = %d, want %d, body=%s", rec.Code, test.status, rec.Body.String())
			}
			var response runtimecontract.WorkspaceExecutionAdmissionResponse
			if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil {
				t.Fatalf("decode response: %v", err)
			}
			if response.State != test.state || response.Outcome != test.outcome || response.Reason != test.reason || response.WorkspaceID != "ws-typed-http" || response.RequestID != requestID || response.Intent != runtimecontract.RuntimeExecutionIntentResume {
				t.Fatalf("response = %+v, want exact owner admission", response)
			}
		})
	}
	if len(admissionPort.calls) != len(tests) {
		t.Fatalf("owner commands = %d, want exactly one per request", len(admissionPort.calls))
	}
}

func TestWorkspaceExecutionHTTPRetiresCallerRunPriority(t *testing.T) {
	state := newTestServerState(t, normalizeConfig(Config{Backend: "memory"}))
	admissionPort := &fixedWorkspaceExecutionAdmission{
		outcome: runtimecontract.RuntimeExecutionIntentReconciliationRequested,
		reason:  runtimecontract.RuntimeExecutionIntentReasonCurrentRunContinuationAccepted,
	}
	state.workspaceExecutionAdmission = admissionPort
	handler := newMuxWithState(state)

	bodyPriority := httptest.NewRequest(http.MethodPost, "/api/v1/workorch/workspaces/ws-priority-retired/execution-activations", strings.NewReader(`{"intent":"resume","requestId":"request-body-priority","priority":9}`))
	bodyPriority.Header.Set("Content-Type", "application/json")
	bodyPriorityRecorder := httptest.NewRecorder()
	handler.ServeHTTP(bodyPriorityRecorder, bodyPriority)
	if bodyPriorityRecorder.Code != http.StatusBadRequest || len(admissionPort.calls) != 0 {
		t.Fatalf("body priority status=%d owner calls=%d, want 400 and zero owner commands", bodyPriorityRecorder.Code, len(admissionPort.calls))
	}

	queryAndHeader := httptest.NewRequest(http.MethodPost, "/api/v1/workorch/workspaces/ws-priority-retired/execution-activations?priority=7", strings.NewReader(`{"intent":"resume","requestId":"request-query-header-priority"}`))
	queryAndHeader.Header.Set("Content-Type", "application/json")
	queryAndHeader.Header.Set("X-Workorch-Run-Priority", "8")
	queryAndHeaderRecorder := httptest.NewRecorder()
	handler.ServeHTTP(queryAndHeaderRecorder, queryAndHeader)
	if queryAndHeaderRecorder.Code != http.StatusAccepted || len(admissionPort.calls) != 1 {
		t.Fatalf("query/header priority status=%d owner calls=%d, want normal typed admission with no priority surface", queryAndHeaderRecorder.Code, len(admissionPort.calls))
	}
}

func (s *recordingWorkspaceExecutionSubmitter) SubmitWorkspaceRun(_ context.Context, command workorchdevents.WorkspaceRunRequestedCommand) (workorchdevents.WorkspaceRunRequestedResult, error) {
	s.commands = append(s.commands, command)
	return workorchdevents.WorkspaceRunRequestedResult{WorkspaceID: command.WorkspaceID, RequestID: command.RequestID, Kind: "resume", Outcome: "reconciliation_requested", Reason: "current_run_continuation_accepted"}, nil
}

func TestWorkorchDExecutionAdmissionConsumesTypedWorkspaceRunCommand(t *testing.T) {
	rawHub := magicevent.NewHub(16)
	t.Cleanup(func() { rawHub.Terminate(context.Background()) })
	submitter := &recordingWorkspaceExecutionSubmitter{}
	registerTestWorkspaceExecutionAdmission(t, rawHub, submitter)
	command := workorchdevents.WorkspaceRunRequestedCommand{
		WorkspaceID: "ws-typed-admission",
		Intent:      "resume",
		Source:      "test",
		RequestID:   "request-typed-admission",
	}
	event := magicevent.NewEventWithContext(workorchdevents.TopicWorkorchDCommandWorkspaceRunRequested, "test", workorchdevents.CommandDestination, magicevent.NewHeader(), context.Background(), command)
	response := rawHub.Send(event)
	if response == nil {
		t.Fatal("execution admission response is nil")
	}
	if err := response.Error(); err != nil {
		t.Fatalf("execution admission response error = %v", err)
	}
	data, err := response.Get()
	if err != nil {
		t.Fatalf("execution admission result: %v", err)
	}
	result, ok := data.(workorchdevents.WorkspaceRunRequestedResult)
	if !ok || result.WorkspaceID != command.WorkspaceID || result.RequestID != command.RequestID {
		t.Fatalf("execution admission result = %#v, want accepted typed result", data)
	}

	if len(submitter.commands) != 1 || submitter.commands[0].WorkspaceID != command.WorkspaceID || submitter.commands[0].RequestID != command.RequestID {
		t.Fatalf("workspace intent ingress = %+v, want one immutable admission request", submitter.commands)
	}
}

func TestWorkorchDExecutionAdmissionRejectsInvalidTypedWorkspaceRunCommand(t *testing.T) {
	rawHub := magicevent.NewHub(16)
	t.Cleanup(func() { rawHub.Terminate(context.Background()) })
	state := newTestServerStateWithCommandHubAndBackground(normalizeConfig(Config{Backend: "memory"}), rawHub, &recordingBackgroundRoutine{})
	submitter := directWorkspaceExecutionSubmitter{state: state}
	registerTestWorkspaceExecutionAdmission(t, rawHub, submitter)
	event := magicevent.NewEventWithContext(workorchdevents.TopicWorkorchDCommandWorkspaceRunRequested, "test", workorchdevents.CommandDestination, magicevent.NewHeader(), context.Background(), workorchdevents.WorkspaceRunRequestedCommand{
		WorkspaceID: common.WorkspaceID("ws-invalid-typed-admission"),
	})
	response := rawHub.Send(event)
	if response == nil || response.Error() == nil {
		t.Fatalf("execution admission response = %v, want invalid command error", response)
	}
}

// registerTestWorkspaceExecutionAdmission models the application Biz subscription
// that owns this command in production. It deliberately lives in the server
// test fixture so the HTTP adapter itself remains free of EventHub observers.
func registerTestWorkspaceExecutionAdmission(t *testing.T, hub magicevent.Hub, submitter testWorkspaceRunSubmitter) {
	t.Helper()
	observer := magicevent.NewSimpleObserver(workorchdevents.CommandDestination, hub)
	observer.Subscribe(workorchdevents.TopicWorkorchDCommandWorkspaceRunRequested, func(event magicevent.Event, result magicevent.Result) {
		command, ok := event.Data().(workorchdevents.WorkspaceRunRequestedCommand)
		if !ok {
			if result != nil {
				result.Set(nil, cd.NewError(cd.IllegalParam, common.ErrInvalidArgument.Error()))
			}
			return
		}
		outcome, err := submitter.SubmitWorkspaceRun(event.Context(), command)
		if err != nil {
			if result != nil {
				result.Set(nil, cd.NewError(cd.Unexpected, err.Error()))
			}
			return
		}
		if result != nil {
			result.Set(outcome, nil)
		}
	})
	t.Cleanup(func() { observer.Unsubscribe(workorchdevents.TopicWorkorchDCommandWorkspaceRunRequested) })
}

func TestWorkspaceExecutionHTTPAbortUnresolved(t *testing.T) {
	state := newTestServerState(t, normalizeConfig(Config{Backend: "memory"}))
	port := &fixedWorkspaceExecutionAdmission{}
	state.workspaceExecutionAdmission = port
	handler := newMuxWithState(state)

	req := httptest.NewRequest(http.MethodPost, "/api/v1/workorch/workspaces/ws-abort-http/execution-activations/abort-unresolved",
		strings.NewReader(`{"pendingRequestId":"pending-req-1","pendingPayloadHash":"`+strings.Repeat("a", 64)+`","reason":"operator_abort"}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("abort-unresolved status = %d, want 200, body=%s", rec.Code, rec.Body.String())
	}
	var resp runtimecontract.WorkspaceExecutionAdmissionResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	admission, err := resp.Admission()
	if err != nil || resp.Action != "abort-unresolved" || resp.Accepted || resp.State != runtimecontract.AdmissionDisplayRejected ||
		admission.Outcome != runtimecontract.RuntimeExecutionIntentFreshAborted ||
		admission.Reason != runtimecontract.RuntimeExecutionIntentReasonFreshIntentAbortedByOperator ||
		admission.RequestID != "pending-req-1" {
		t.Fatalf("unexpected abort-unresolved response = %+v err=%v", resp, err)
	}

	// Conflict propagates as 409.
	port.failure = common.ErrConflict
	conflictReq := httptest.NewRequest(http.MethodPost, "/api/v1/workorch/workspaces/ws-abort-http/execution-activations/abort-unresolved",
		strings.NewReader(`{"pendingRequestId":"pending-req-1","pendingPayloadHash":"`+strings.Repeat("a", 64)+`"}`))
	conflictReq.Header.Set("Content-Type", "application/json")
	conflictRec := httptest.NewRecorder()
	handler.ServeHTTP(conflictRec, conflictReq)
	if conflictRec.Code != http.StatusConflict {
		t.Fatalf("conflict status = %d, want 409", conflictRec.Code)
	}
}
