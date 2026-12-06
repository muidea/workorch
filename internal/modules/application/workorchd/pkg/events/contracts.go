package events

import "github.com/muidea/workorch/internal/pkg/eventcontract"

func Contracts() []eventcontract.Contract {
	ret := eventcontract.Build("workorchd.service", eventcontract.CommandClassNotify, eventcontract.LanePolicyTopic,
		TopicWorkorchDServiceStopped,
	)
	ret = append(ret, eventcontract.Build("workorchd.execution_admission", eventcontract.CommandClassWrite, eventcontract.LanePolicyState,
		TopicWorkorchDCommandWorkspaceRunRequested,
	)...)
	ret = append(ret, eventcontract.Build("workorchd.workspace_runtime_view", eventcontract.CommandClassRead, eventcontract.LanePolicyQuery,
		TopicWorkorchDCommandReadWorkspaceRuntimeView,
	)...)
	ret = append(ret, eventcontract.Build("workorchd.workspace_projection", eventcontract.CommandClassNotify, eventcontract.LanePolicyState,
		TopicWorkspaceProjectionChanged,
	)...)
	ret = append(ret, eventcontract.Build("cli.workspace", eventcontract.CommandClassFacade, eventcontract.LanePolicyTopic, TopicCLIWorkspaceDelete, TopicCLIWorkspaceUpdateLLMSelection)...)
	ret = append(ret, eventcontract.Build("cli.decision", eventcontract.CommandClassFacade, eventcontract.LanePolicyTopic, TopicCLIDecisionResolve, TopicCLIDecisionBatchResolve)...)
	ret = append(ret, eventcontract.Build("cli.approval", eventcontract.CommandClassFacade, eventcontract.LanePolicyTopic, TopicCLIApprovalApprove, TopicCLIApprovalReject, TopicCLIApprovalBatchResolve)...)
	ret = append(ret, eventcontract.Build("cli.soul", eventcontract.CommandClassFacade, eventcontract.LanePolicyTopic, TopicCLISoulCreate, TopicCLISoulUpdate, TopicCLISoulDelete)...)
	ret = append(ret, eventcontract.Build("cli.skill", eventcontract.CommandClassFacade, eventcontract.LanePolicyTopic, TopicCLISkillCreate)...)
	ret = append(ret, eventcontract.Build("cli.mcp", eventcontract.CommandClassFacade, eventcontract.LanePolicyTopic, TopicCLIMCPServerCreate, TopicCLIMCPServerUpdate)...)
	ret = append(ret, eventcontract.Build("cli.memory", eventcontract.CommandClassFacade, eventcontract.LanePolicyTopic, TopicCLIMemoryCreate, TopicCLIMemoryUpdate, TopicCLIMemoryDelete)...)
	ret = append(ret, eventcontract.Build("cli.template", eventcontract.CommandClassFacade, eventcontract.LanePolicyTopic, TopicCLITemplateCreate, TopicCLITemplateUpdate, TopicCLITemplateDelete)...)
	ret = append(ret, eventcontract.Build("cli.configuration", eventcontract.CommandClassFacade, eventcontract.LanePolicyTopic, TopicCLIConfigurationRefreshChatModels)...)
	ret = eventcontract.Annotate(ret, eventcontract.RuntimeMetadata(eventcontract.CommandClassWrite, eventcontract.StateMachineSM1, eventcontract.ScopePolicyWorkspaceRun, eventcontract.IdentityPolicyRuntimeAuthority, true), TopicWorkorchDCommandWorkspaceRunRequested)
	ret = eventcontract.Annotate(ret, eventcontract.RuntimeMetadata(eventcontract.CommandClassRead, eventcontract.StateMachineSM4, eventcontract.ScopePolicyWorkspaceRun, eventcontract.IdentityPolicyRuntimeAuthority, false), TopicWorkorchDCommandReadWorkspaceRuntimeView)
	ret = eventcontract.Annotate(ret, eventcontract.RuntimeMetadata(eventcontract.CommandClassNotify, eventcontract.StateMachineSM4, eventcontract.ScopePolicyWorkspaceRun, eventcontract.IdentityPolicyRuntimeAuthority, false), TopicWorkspaceProjectionChanged)
	return ret
}
