package events

import (
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/eventcontract"
	"github.com/muidea/workorch/internal/pkg/workorchdefinitioncontract"
	"github.com/muidea/workorch/internal/pkg/workorcheventpayload"
	workorchport "github.com/muidea/workorch/internal/pkg/workorchport"
	projectioncontract "github.com/muidea/workorch/internal/pkg/workorchprojectioncontract"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

type CLIWorkspaceCreateCommand struct {
	Request workorchdefinitioncontract.WorkspaceCreateRequest
}
type CLIWorkspaceCreateResult struct{ Workspace CLIWorkspaceInfo }
type CLIWorkspaceDeleteCommand struct {
	WorkspaceID common.WorkspaceID
	Purge       bool
}
type CLIWorkspaceDeleteResult struct{ Deleted bool }
type CLIWorkspaceUpdateLLMSelectionCommand struct {
	WorkspaceID      common.WorkspaceID
	Selection        *runtimecontract.ProviderInferenceSelection
	ExpectedRevision uint64
}
type CLIWorkspaceUpdateLLMSelectionResult struct{ Workspace CLIWorkspaceInfo }

type CLIGoalDefineCommand struct {
	WorkspaceID common.WorkspaceID
	Text        string
}
type CLIGoalDefineResult struct {
	Goal workorchdefinitioncontract.Goal
}
type CLIGoalUpdateCommand struct {
	WorkspaceID common.WorkspaceID
	GoalID      common.GoalID
	Text        string
}
type CLIGoalUpdateResult struct {
	Goal workorchdefinitioncontract.Goal
}

type CLIDoDDefineCommand struct {
	WorkspaceID common.WorkspaceID
	Items       []string
}
type CLIDoDDefineResult struct {
	DoD workorchdefinitioncontract.DoD
}
type CLIDoDUpdateCommand struct {
	WorkspaceID common.WorkspaceID
	DoDID       common.DoDID
	Items       []string
}
type CLIDoDUpdateResult struct {
	DoD workorchdefinitioncontract.DoD
}

type CLIDecisionResolveCommand struct {
	RequestID string
	Request   workorchport.ResolveDecisionRequest
}
type CLIDecisionResolveResult struct{ Decision projectioncontract.Decision }
type CLIDecisionBatchResolveCommand struct {
	RequestID      string
	WorkspaceID    common.WorkspaceID
	TicketIDs      []common.TicketID
	ResolutionType string
	Payload        workorcheventpayload.Payload
}
type CLIDecisionBatchResolveResult struct{ Decisions []projectioncontract.Decision }

type CLIApprovalApproveCommand struct {
	RequestID   string
	WorkspaceID common.WorkspaceID
	ApprovalID  common.ApprovalID
	Payload     workorcheventpayload.Payload
}
type CLIApprovalApproveResult struct{ Approval projectioncontract.Approval }
type CLIApprovalRejectCommand struct {
	RequestID   string
	WorkspaceID common.WorkspaceID
	ApprovalID  common.ApprovalID
	Payload     workorcheventpayload.Payload
}
type CLIApprovalRejectResult struct{ Approval projectioncontract.Approval }
type CLIApprovalBatchResolveCommand struct {
	RequestID   string
	WorkspaceID common.WorkspaceID
	ApprovalIDs []common.ApprovalID
	Action      string
	Payload     workorcheventpayload.Payload
}
type CLIApprovalBatchResolveResult struct{ Approvals []projectioncontract.Approval }

type CLISoulCreateCommand struct {
	Soul workorchdefinitioncontract.SoulMutation
}
type CLISoulCreateResult struct {
	Soul workorchdefinitioncontract.Soul
}
type CLISoulUpdateCommand struct {
	SoulID common.SoulID
	Soul   workorchdefinitioncontract.SoulMutation
}
type CLISoulUpdateResult struct {
	Soul workorchdefinitioncontract.Soul
}
type CLISoulDeleteCommand struct{ SoulID common.SoulID }
type CLISoulDeleteResult struct{ Deleted bool }

type CLISkillCreateCommand struct {
	Skill workorchdefinitioncontract.SkillMutation
}
type CLISkillCreateResult struct {
	Skill workorchdefinitioncontract.Skill
}

type CLIMCPServerCreateCommand struct{ Server CLIMCPServerMutation }
type CLIMCPServerCreateResult struct{ Server CLIMCPServer }
type CLIMCPServerUpdateCommand struct {
	ServerID common.MCPServerID
	Server   CLIMCPServerMutation
}
type CLIMCPServerUpdateResult struct{ Server CLIMCPServer }

type CLIMemoryCreateCommand struct {
	WorkspaceID common.WorkspaceID
	Memory      workorchdefinitioncontract.MemoryMutation
}
type CLIMemoryCreateResult struct {
	Memory workorchdefinitioncontract.MemoryItem
}
type CLIMemoryUpdateCommand struct {
	WorkspaceID common.WorkspaceID
	MemoryID    common.MemoryID
	Memory      workorchdefinitioncontract.MemoryMutation
}
type CLIMemoryUpdateResult struct {
	Memory workorchdefinitioncontract.MemoryItem
}
type CLIMemoryDeleteCommand struct {
	WorkspaceID common.WorkspaceID
	MemoryID    common.MemoryID
}
type CLIMemoryDeleteResult struct{ Deleted bool }

type CLITemplateCreateCommand struct{ Template CLITemplateInfo }
type CLITemplateCreateResult struct{ Template CLITemplateInfo }
type CLITemplateUpdateCommand struct {
	TemplateID string
	Template   CLITemplateInfo
}
type CLITemplateUpdateResult struct{ Template CLITemplateInfo }
type CLITemplateDeleteCommand struct{ TemplateID string }
type CLITemplateDeleteResult struct{ Deleted bool }

type CLIConfigurationRefreshChatModelsCommand struct{}
type CLIConfigurationRefreshChatModelsResult struct{ Configuration workorchport.ServiceConfig }

func CLIMessageContracts() []eventcontract.MessageContract {
	return eventcontract.MessageContracts(
		eventcontract.FacadeTopic[CLIWorkspaceDeleteCommand, CLIWorkspaceDeleteResult]("cli.workspace", definitionPackage, TopicCLIWorkspaceDelete),
		eventcontract.FacadeTopic[CLIWorkspaceUpdateLLMSelectionCommand, CLIWorkspaceUpdateLLMSelectionResult]("cli.workspace", definitionPackage, TopicCLIWorkspaceUpdateLLMSelection),
		eventcontract.FacadeTopic[CLIDecisionResolveCommand, CLIDecisionResolveResult]("cli.decision", definitionPackage, TopicCLIDecisionResolve),
		eventcontract.FacadeTopic[CLIDecisionBatchResolveCommand, CLIDecisionBatchResolveResult]("cli.decision", definitionPackage, TopicCLIDecisionBatchResolve),
		eventcontract.FacadeTopic[CLIApprovalApproveCommand, CLIApprovalApproveResult]("cli.approval", definitionPackage, TopicCLIApprovalApprove),
		eventcontract.FacadeTopic[CLIApprovalRejectCommand, CLIApprovalRejectResult]("cli.approval", definitionPackage, TopicCLIApprovalReject),
		eventcontract.FacadeTopic[CLIApprovalBatchResolveCommand, CLIApprovalBatchResolveResult]("cli.approval", definitionPackage, TopicCLIApprovalBatchResolve),
		eventcontract.FacadeTopic[CLISoulCreateCommand, CLISoulCreateResult]("cli.soul", definitionPackage, TopicCLISoulCreate),
		eventcontract.FacadeTopic[CLISoulUpdateCommand, CLISoulUpdateResult]("cli.soul", definitionPackage, TopicCLISoulUpdate),
		eventcontract.FacadeTopic[CLISoulDeleteCommand, CLISoulDeleteResult]("cli.soul", definitionPackage, TopicCLISoulDelete),
		eventcontract.FacadeTopic[CLISkillCreateCommand, CLISkillCreateResult]("cli.skill", definitionPackage, TopicCLISkillCreate),
		eventcontract.FacadeTopic[CLIMCPServerCreateCommand, CLIMCPServerCreateResult]("cli.mcp", definitionPackage, TopicCLIMCPServerCreate),
		eventcontract.FacadeTopic[CLIMCPServerUpdateCommand, CLIMCPServerUpdateResult]("cli.mcp", definitionPackage, TopicCLIMCPServerUpdate),
		eventcontract.FacadeTopic[CLIMemoryCreateCommand, CLIMemoryCreateResult]("cli.memory", definitionPackage, TopicCLIMemoryCreate),
		eventcontract.FacadeTopic[CLIMemoryUpdateCommand, CLIMemoryUpdateResult]("cli.memory", definitionPackage, TopicCLIMemoryUpdate),
		eventcontract.FacadeTopic[CLIMemoryDeleteCommand, CLIMemoryDeleteResult]("cli.memory", definitionPackage, TopicCLIMemoryDelete),
		eventcontract.FacadeTopic[CLITemplateCreateCommand, CLITemplateCreateResult]("cli.template", definitionPackage, TopicCLITemplateCreate),
		eventcontract.FacadeTopic[CLITemplateUpdateCommand, CLITemplateUpdateResult]("cli.template", definitionPackage, TopicCLITemplateUpdate),
		eventcontract.FacadeTopic[CLITemplateDeleteCommand, CLITemplateDeleteResult]("cli.template", definitionPackage, TopicCLITemplateDelete),
		eventcontract.FacadeTopic[CLIConfigurationRefreshChatModelsCommand, CLIConfigurationRefreshChatModelsResult]("cli.configuration", definitionPackage, TopicCLIConfigurationRefreshChatModels),
	)
}

func CLITopics() []string {
	return []string{
		TopicCLIWorkspaceDelete, TopicCLIWorkspaceUpdateLLMSelection,
		TopicCLIDecisionResolve, TopicCLIDecisionBatchResolve,
		TopicCLIApprovalApprove, TopicCLIApprovalReject, TopicCLIApprovalBatchResolve,
		TopicCLISoulCreate, TopicCLISoulUpdate, TopicCLISoulDelete,
		TopicCLISkillCreate,
		TopicCLIMCPServerCreate, TopicCLIMCPServerUpdate,
		TopicCLIMemoryCreate, TopicCLIMemoryUpdate, TopicCLIMemoryDelete,
		TopicCLITemplateCreate, TopicCLITemplateUpdate, TopicCLITemplateDelete,
		TopicCLIConfigurationRefreshChatModels,
	}
}
