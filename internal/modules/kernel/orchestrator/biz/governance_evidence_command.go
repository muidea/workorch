package orchestrator

// Governance evidence handling is internal to the Runtime owner Biz.

import (
	"context"
	"fmt"
	"strings"

	cd "github.com/muidea/magicCommon/def"
	magicevent "github.com/muidea/magicCommon/event"
	orchestratorevents "github.com/muidea/workorch/internal/modules/kernel/orchestrator/pkg/events"
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/repository"
	"github.com/muidea/workorch/internal/pkg/workorcheventpayload"
	orchestratormodel "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

func (m *Biz) handleDecisionEvidenceCommand(ev magicevent.Event, result magicevent.Result) {
	if m == nil || ev == nil || ev.Source() != "kernel/governance" {
		setDecisionEvidenceResult(result, orchestratorevents.RecordDecisionEvidenceResult{}, common.ErrInvalidArgument)
		return
	}
	m.lifecycleMu.RLock()
	defer m.lifecycleMu.RUnlock()
	command, ok := ev.Data().(orchestratorevents.RecordDecisionEvidenceCommand)
	if !ok {
		setDecisionEvidenceResult(result, orchestratorevents.RecordDecisionEvidenceResult{}, common.ErrInvalidArgument)
		return
	}
	response, err := m.recordDecisionEvidence(ev.Context(), command)
	setDecisionEvidenceResult(result, response, err)
}

func (m *Biz) recordDecisionEvidence(ctx context.Context, command orchestratorevents.RecordDecisionEvidenceCommand) (orchestratorevents.RecordDecisionEvidenceResult, error) {
	if m == nil || m.evidenceRecords == nil || command.EvidenceRecordID == "" || command.WorkspaceID == "" || command.RunID == "" || command.TicketID == "" || command.ResolutionID == "" {
		return orchestratorevents.RecordDecisionEvidenceResult{}, common.ErrInvalidArgument
	}
	payload, err := decisionEvidenceFieldsToPayload(command.ResolutionPayload)
	if err != nil {
		return orchestratorevents.RecordDecisionEvidenceResult{}, err
	}
	metadataFields := []workorcheventpayload.Field{
		workorcheventpayload.StringField("ticketId", string(command.TicketID)),
		workorcheventpayload.StringField("resolutionId", string(command.ResolutionID)),
		workorcheventpayload.StringField("resolutionType", strings.TrimSpace(command.ResolutionType)),
		workorcheventpayload.StringField("decisionKind", strings.TrimSpace(command.DecisionKind)),
	}
	if command.Reason != "" {
		metadataFields = append(metadataFields, workorcheventpayload.StringField("reason", strings.TrimSpace(command.Reason)))
	}
	if command.Question != "" {
		metadataFields = append(metadataFields, workorcheventpayload.StringField("question", strings.TrimSpace(command.Question)))
	}
	if len(payload.Fields) > 0 {
		metadataFields = append(metadataFields, workorcheventpayload.ObjectField("resolutionPayload", payload))
	}
	if command.ContinuationAction != "" {
		metadataFields = append(metadataFields, workorcheventpayload.StringField("continuationAction", strings.TrimSpace(command.ContinuationAction)))
	}
	if command.ResumeRunID != "" {
		metadataFields = append(metadataFields, workorcheventpayload.StringField("resumeRunId", string(command.ResumeRunID)))
	}
	if command.SuccessorRunID != "" {
		metadataFields = append(metadataFields, workorcheventpayload.StringField("successorRunId", string(command.SuccessorRunID)))
	}
	record := &orchestratormodel.EvidenceRecord{
		ID:          command.EvidenceRecordID,
		WorkspaceID: command.WorkspaceID,
		RunID:       command.RunID,
		StepID:      command.StepID,
		Kind:        orchestratormodel.EvidenceKindDecision,
		Status:      orchestratormodel.EvidenceStatusAccepted,
		SourceType:  "decision_resolution",
		SourceRef:   string(command.ResolutionID),
		SubjectType: "decision_ticket",
		SubjectID:   string(command.TicketID),
		CreatedAt:   command.Timestamp,
		UpdatedAt:   command.Timestamp,
		Metadata:    workorcheventpayload.New(metadataFields...),
	}
	ctx, err = common.BindRuntimeWorkspaceContext(ctx, command.WorkspaceID)
	if err != nil {
		return orchestratorevents.RecordDecisionEvidenceResult{}, err
	}
	if err := m.withOrchestratorEvidenceMutation(ctx, command.WorkspaceID, func(guarded context.Context) error {
		return repository.CreateOrVerifyImmutableEvidenceRecord(guarded, m.evidenceRecords, record)
	}); err != nil {
		return orchestratorevents.RecordDecisionEvidenceResult{}, err
	}
	return orchestratorevents.RecordDecisionEvidenceResult{EvidenceRecordID: command.EvidenceRecordID}, nil
}

func setDecisionEvidenceResult(result magicevent.Result, response orchestratorevents.RecordDecisionEvidenceResult, err error) {
	if result == nil {
		return
	}
	if err != nil {
		result.Set(nil, &cd.Error{Code: cd.Unexpected, Message: err.Error(), Cause: err})
		return
	}
	result.Set(response, nil)
}

func (m *Biz) handleApprovalEvidenceCommand(ev magicevent.Event, result magicevent.Result) {
	if m == nil || ev == nil || ev.Source() != "kernel/governance" {
		setApprovalEvidenceResult(result, orchestratorevents.RecordApprovalEvidenceResult{}, common.ErrInvalidArgument)
		return
	}
	m.lifecycleMu.RLock()
	defer m.lifecycleMu.RUnlock()
	command, ok := ev.Data().(orchestratorevents.RecordApprovalEvidenceCommand)
	if !ok {
		setApprovalEvidenceResult(result, orchestratorevents.RecordApprovalEvidenceResult{}, common.ErrInvalidArgument)
		return
	}
	response, err := m.recordApprovalEvidence(ev.Context(), command)
	setApprovalEvidenceResult(result, response, err)
}

func (m *Biz) recordApprovalEvidence(ctx context.Context, command orchestratorevents.RecordApprovalEvidenceCommand) (orchestratorevents.RecordApprovalEvidenceResult, error) {
	if m == nil || m.evidenceRecords == nil || command.EvidenceRecordID == "" || command.WorkspaceID == "" || command.RunID == "" || command.ApprovalID == "" || command.ResolutionID == "" || command.Principal.Validate() != nil {
		return orchestratorevents.RecordApprovalEvidenceResult{}, common.ErrInvalidArgument
	}
	status := ""
	switch command.ApprovalState {
	case common.ApprovalStateApproved:
		status = orchestratormodel.EvidenceStatusAccepted
	case common.ApprovalStateRejected:
		status = orchestratormodel.EvidenceStatusRejected
	default:
		return orchestratorevents.RecordApprovalEvidenceResult{}, common.ErrInvalidArgument
	}
	approvalContext, err := approvalEvidenceFieldsToPayload(command.Context)
	if err != nil {
		return orchestratorevents.RecordApprovalEvidenceResult{}, err
	}
	resolutionContext, err := approvalEvidenceFieldsToPayload(command.ResolutionContext)
	if err != nil {
		return orchestratorevents.RecordApprovalEvidenceResult{}, err
	}
	metadataFields := []workorcheventpayload.Field{
		workorcheventpayload.StringField("approvalId", string(command.ApprovalID)),
		workorcheventpayload.StringField("approvalState", string(command.ApprovalState)),
		workorcheventpayload.StringField("resolutionId", string(command.ResolutionID)),
		workorcheventpayload.StringField("resolvedByKind", string(command.Principal.Kind)),
		workorcheventpayload.StringField("resolvedBy", command.Principal.SubjectID),
	}
	if command.Reason != "" {
		metadataFields = append(metadataFields, workorcheventpayload.StringField("reason", strings.TrimSpace(command.Reason)))
	}
	if command.Action != "" {
		metadataFields = append(metadataFields, workorcheventpayload.StringField("action", strings.TrimSpace(command.Action)))
	}
	if len(approvalContext.Fields) > 0 {
		metadataFields = append(metadataFields, workorcheventpayload.ObjectField("context", approvalContext))
	}
	if len(resolutionContext.Fields) > 0 {
		metadataFields = append(metadataFields, workorcheventpayload.ObjectField("resolutionContext", resolutionContext))
	}
	record := &orchestratormodel.EvidenceRecord{
		ID:          command.EvidenceRecordID,
		WorkspaceID: command.WorkspaceID,
		RunID:       command.RunID,
		StepID:      command.StepID,
		Kind:        orchestratormodel.EvidenceKindApproval,
		Status:      status,
		SourceType:  "approval",
		SourceRef:   string(command.ResolutionID),
		SubjectType: "approval",
		SubjectID:   string(command.ApprovalID),
		CreatedAt:   command.Timestamp,
		UpdatedAt:   command.Timestamp,
		Metadata:    workorcheventpayload.New(metadataFields...),
	}
	ctx, err = common.BindRuntimeWorkspaceContext(ctx, command.WorkspaceID)
	if err != nil {
		return orchestratorevents.RecordApprovalEvidenceResult{}, err
	}
	if err := m.withOrchestratorEvidenceMutation(ctx, command.WorkspaceID, func(guarded context.Context) error {
		return repository.CreateOrVerifyImmutableEvidenceRecord(guarded, m.evidenceRecords, record)
	}); err != nil {
		return orchestratorevents.RecordApprovalEvidenceResult{}, err
	}
	return orchestratorevents.RecordApprovalEvidenceResult{
		EvidenceRecordID: command.EvidenceRecordID, WorkspaceID: command.WorkspaceID, RunID: command.RunID,
		ApprovalID: command.ApprovalID, ResolutionID: command.ResolutionID, ApprovalState: command.ApprovalState,
	}, nil
}

func setApprovalEvidenceResult(result magicevent.Result, response orchestratorevents.RecordApprovalEvidenceResult, err error) {
	if result == nil {
		return
	}
	if err != nil {
		result.Set(nil, &cd.Error{Code: cd.Unexpected, Message: err.Error(), Cause: err})
		return
	}
	result.Set(response, nil)
}

func decisionEvidenceFieldsToPayload(fields []workorcheventpayload.Field) (workorcheventpayload.Payload, error) {
	if len(fields) == 0 {
		return workorcheventpayload.Payload{}, nil
	}
	ret := make([]workorcheventpayload.Field, 0, len(fields))
	for _, field := range fields {
		if strings.TrimSpace(field.Name) == "" {
			return workorcheventpayload.Payload{}, common.ErrInvalidArgument
		}
		value, err := decisionEvidenceValueToPayloadValue(field.Value)
		if err != nil {
			return workorcheventpayload.Payload{}, fmt.Errorf("decision evidence field %s: %w", field.Name, err)
		}
		ret = append(ret, workorcheventpayload.Field{Name: field.Name, Value: value})
	}
	return workorcheventpayload.New(ret...), nil
}

func decisionEvidenceValueToPayloadValue(value workorcheventpayload.Value) (workorcheventpayload.Value, error) {
	switch value.Kind {
	case workorcheventpayload.ValueNull:
		return workorcheventpayload.Value{Kind: workorcheventpayload.ValueNull}, nil
	case workorcheventpayload.ValueString:
		return workorcheventpayload.Value{Kind: workorcheventpayload.ValueString, String: value.String}, nil
	case workorcheventpayload.ValueBool:
		return workorcheventpayload.Value{Kind: workorcheventpayload.ValueBool, Bool: value.Bool}, nil
	case workorcheventpayload.ValueInt:
		return workorcheventpayload.Value{Kind: workorcheventpayload.ValueInt, Int: value.Int}, nil
	case workorcheventpayload.ValueUint:
		return workorcheventpayload.Value{Kind: workorcheventpayload.ValueUint, Uint: value.Uint}, nil
	case workorcheventpayload.ValueFloat:
		return workorcheventpayload.Value{Kind: workorcheventpayload.ValueFloat, Float: value.Float}, nil
	case workorcheventpayload.ValueObject:
		payload, err := decisionEvidenceFieldsToPayload(value.Object)
		return workorcheventpayload.Value{Kind: workorcheventpayload.ValueObject, Object: payload.Fields}, err
	case workorcheventpayload.ValueArray:
		items := make([]workorcheventpayload.Value, 0, len(value.Array))
		for _, item := range value.Array {
			converted, err := decisionEvidenceValueToPayloadValue(item)
			if err != nil {
				return workorcheventpayload.Value{}, err
			}
			items = append(items, converted)
		}
		return workorcheventpayload.Value{Kind: workorcheventpayload.ValueArray, Array: items}, nil
	default:
		return workorcheventpayload.Value{}, common.ErrInvalidArgument
	}
}

func approvalEvidenceFieldsToPayload(fields []workorcheventpayload.Field) (workorcheventpayload.Payload, error) {
	if len(fields) == 0 {
		return workorcheventpayload.Payload{}, nil
	}
	ret := make([]workorcheventpayload.Field, 0, len(fields))
	for _, field := range fields {
		if strings.TrimSpace(field.Name) == "" {
			return workorcheventpayload.Payload{}, common.ErrInvalidArgument
		}
		value, err := approvalEvidenceValueToPayloadValue(field.Value)
		if err != nil {
			return workorcheventpayload.Payload{}, fmt.Errorf("approval evidence field %s: %w", field.Name, err)
		}
		ret = append(ret, workorcheventpayload.Field{Name: field.Name, Value: value})
	}
	return workorcheventpayload.New(ret...), nil
}

func approvalEvidenceValueToPayloadValue(value workorcheventpayload.Value) (workorcheventpayload.Value, error) {
	switch value.Kind {
	case workorcheventpayload.ValueNull:
		return workorcheventpayload.Value{Kind: workorcheventpayload.ValueNull}, nil
	case workorcheventpayload.ValueString:
		return workorcheventpayload.Value{Kind: workorcheventpayload.ValueString, String: value.String}, nil
	case workorcheventpayload.ValueBool:
		return workorcheventpayload.Value{Kind: workorcheventpayload.ValueBool, Bool: value.Bool}, nil
	case workorcheventpayload.ValueInt:
		return workorcheventpayload.Value{Kind: workorcheventpayload.ValueInt, Int: value.Int}, nil
	case workorcheventpayload.ValueUint:
		return workorcheventpayload.Value{Kind: workorcheventpayload.ValueUint, Uint: value.Uint}, nil
	case workorcheventpayload.ValueFloat:
		return workorcheventpayload.Value{Kind: workorcheventpayload.ValueFloat, Float: value.Float}, nil
	case workorcheventpayload.ValueObject:
		payload, err := approvalEvidenceFieldsToPayload(value.Object)
		return workorcheventpayload.Value{Kind: workorcheventpayload.ValueObject, Object: payload.Fields}, err
	case workorcheventpayload.ValueArray:
		items := make([]workorcheventpayload.Value, 0, len(value.Array))
		for _, item := range value.Array {
			converted, err := approvalEvidenceValueToPayloadValue(item)
			if err != nil {
				return workorcheventpayload.Value{}, err
			}
			items = append(items, converted)
		}
		return workorcheventpayload.Value{Kind: workorcheventpayload.ValueArray, Array: items}, nil
	default:
		return workorcheventpayload.Value{}, common.ErrInvalidArgument
	}
}
