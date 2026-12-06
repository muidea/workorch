package backend

import (
	"fmt"

	cd "github.com/muidea/magicCommon/def"
	magicevent "github.com/muidea/magicCommon/event"
	workorchdevents "github.com/muidea/workorch/internal/modules/application/workorchd/pkg/events"
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/eventcontract"
	"github.com/muidea/workorch/internal/pkg/events"
)

func bindCLIEvent(event magicevent.Event, topic string, subjectType string, subjectID string, workspaceID common.WorkspaceID, runID common.RunID) {
	event.BindLaneKey(events.EventHubLaneKeyFor(workorchdevents.Contracts(), topic, eventcontract.LaneScope{
		SubjectType: subjectType,
		SubjectID:   subjectID,
		WorkspaceID: string(workspaceID),
		RunID:       string(runID),
	}))
}

func decodeTypedCLIResult[T any](response magicevent.Result, label string) (T, error) {
	var zero T
	if response == nil {
		return zero, common.ErrInvalidArgument
	}
	if err := cd.ToStdError(response.Error()); err != nil {
		return zero, err
	}
	data, resultErr := response.Get()
	if err := cd.ToStdError(resultErr); err != nil {
		return zero, err
	}
	result, ok := data.(T)
	if !ok {
		return zero, fmt.Errorf("%w: %s type %T", common.ErrInvalidArgument, label, data)
	}
	return result, nil
}

func cliWorkspaceRuntimeViewResponse(response magicevent.Result) (workorchdevents.ReadWorkspaceRuntimeViewResult, error) {
	return decodeTypedCLIResult[workorchdevents.ReadWorkspaceRuntimeViewResult](response, "workspace runtime view result")
}

func cliWorkspaceDeleteResponse(response magicevent.Result) (workorchdevents.CLIWorkspaceDeleteResult, error) {
	return decodeTypedCLIResult[workorchdevents.CLIWorkspaceDeleteResult](response, "workspace delete result")
}

func cliWorkspaceUpdateLLMSelectionResponse(response magicevent.Result) (workorchdevents.CLIWorkspaceUpdateLLMSelectionResult, error) {
	return decodeTypedCLIResult[workorchdevents.CLIWorkspaceUpdateLLMSelectionResult](response, "workspace llm selection update result")
}

func cliDecisionResolveResponse(response magicevent.Result) (workorchdevents.CLIDecisionResolveResult, error) {
	return decodeTypedCLIResult[workorchdevents.CLIDecisionResolveResult](response, "decision resolve result")
}

func cliDecisionBatchResolveResponse(response magicevent.Result) (workorchdevents.CLIDecisionBatchResolveResult, error) {
	return decodeTypedCLIResult[workorchdevents.CLIDecisionBatchResolveResult](response, "decision batch resolve result")
}

func cliApprovalApproveResponse(response magicevent.Result) (workorchdevents.CLIApprovalApproveResult, error) {
	return decodeTypedCLIResult[workorchdevents.CLIApprovalApproveResult](response, "approval approve result")
}

func cliApprovalRejectResponse(response magicevent.Result) (workorchdevents.CLIApprovalRejectResult, error) {
	return decodeTypedCLIResult[workorchdevents.CLIApprovalRejectResult](response, "approval reject result")
}

func cliApprovalBatchResolveResponse(response magicevent.Result) (workorchdevents.CLIApprovalBatchResolveResult, error) {
	return decodeTypedCLIResult[workorchdevents.CLIApprovalBatchResolveResult](response, "approval batch resolve result")
}

func cliSoulCreateResponse(response magicevent.Result) (workorchdevents.CLISoulCreateResult, error) {
	return decodeTypedCLIResult[workorchdevents.CLISoulCreateResult](response, "soul create result")
}

func cliSoulUpdateResponse(response magicevent.Result) (workorchdevents.CLISoulUpdateResult, error) {
	return decodeTypedCLIResult[workorchdevents.CLISoulUpdateResult](response, "soul update result")
}

func cliSoulDeleteResponse(response magicevent.Result) (workorchdevents.CLISoulDeleteResult, error) {
	return decodeTypedCLIResult[workorchdevents.CLISoulDeleteResult](response, "soul delete result")
}

func cliSkillCreateResponse(response magicevent.Result) (workorchdevents.CLISkillCreateResult, error) {
	return decodeTypedCLIResult[workorchdevents.CLISkillCreateResult](response, "skill create result")
}

func cliMCPServerCreateResponse(response magicevent.Result) (workorchdevents.CLIMCPServerCreateResult, error) {
	return decodeTypedCLIResult[workorchdevents.CLIMCPServerCreateResult](response, "mcp server create result")
}

func cliMCPServerUpdateResponse(response magicevent.Result) (workorchdevents.CLIMCPServerUpdateResult, error) {
	return decodeTypedCLIResult[workorchdevents.CLIMCPServerUpdateResult](response, "mcp server update result")
}

func cliMemoryCreateResponse(response magicevent.Result) (workorchdevents.CLIMemoryCreateResult, error) {
	return decodeTypedCLIResult[workorchdevents.CLIMemoryCreateResult](response, "memory create result")
}

func cliMemoryUpdateResponse(response magicevent.Result) (workorchdevents.CLIMemoryUpdateResult, error) {
	return decodeTypedCLIResult[workorchdevents.CLIMemoryUpdateResult](response, "memory update result")
}

func cliMemoryDeleteResponse(response magicevent.Result) (workorchdevents.CLIMemoryDeleteResult, error) {
	return decodeTypedCLIResult[workorchdevents.CLIMemoryDeleteResult](response, "memory delete result")
}

func cliTemplateCreateResponse(response magicevent.Result) (workorchdevents.CLITemplateCreateResult, error) {
	return decodeTypedCLIResult[workorchdevents.CLITemplateCreateResult](response, "template create result")
}

func cliTemplateUpdateResponse(response magicevent.Result) (workorchdevents.CLITemplateUpdateResult, error) {
	return decodeTypedCLIResult[workorchdevents.CLITemplateUpdateResult](response, "template update result")
}

func cliTemplateDeleteResponse(response magicevent.Result) (workorchdevents.CLITemplateDeleteResult, error) {
	return decodeTypedCLIResult[workorchdevents.CLITemplateDeleteResult](response, "template delete result")
}

func cliConfigurationRefreshChatModelsResponse(response magicevent.Result) (workorchdevents.CLIConfigurationRefreshChatModelsResult, error) {
	return decodeTypedCLIResult[workorchdevents.CLIConfigurationRefreshChatModelsResult](response, "configuration refresh chat models result")
}
