package events

import "github.com/muidea/workorch/internal/pkg/eventcontract"

const contractOwner = "governance"

func Contracts() []eventcontract.Contract {
	ret := []eventcontract.Contract{}
	ret = append(ret, eventcontract.Build(contractOwner, eventcontract.CommandClassNotify, eventcontract.LanePolicyState,
		TopicGovernanceAutoEvaluated,
		TopicGovernanceAutoResolved,
		TopicGovernanceAutoEscalated,
		TopicGovernanceAutoBlocked,
		TopicTicketCreated,
		TopicTicketResolved,
		TopicApprovalResolved,
	)...)
	ret = append(ret, eventcontract.Build(contractOwner, eventcontract.CommandClassRead, eventcontract.LanePolicyQuery,
		TopicAcquireRuntimeCapabilities,
		TopicDecisionCommandGetTicket,
		TopicQueryWorkspaceDefinitionClarificationFact,
	)...)
	ret = append(ret, eventcontract.Build(contractOwner, eventcontract.CommandClassWrite, eventcontract.LanePolicyState,
		TopicRegisterContractChangeProposal,
		TopicDecisionCommandEnsureResolved,
		TopicOpenRuntimeGovernanceRequest,
		TopicOpenWorkspaceDefinitionClarification,
		TopicReconcileWorkspaceDefinitionClarificationCandidate,
		TopicResolveWorkspaceDefinitionClarificationByAdmission,
		TopicOpenRuntimeDefinitionClarification,
		TopicResolveRuntimeDefinitionClarificationByReplacement,
		TopicApprovalCommandEnsureApproved,
		TopicApprovalCommandEnsureRejected,
		TopicOpenRuntimeApprovalRequest,
	)...)
	ret = eventcontract.Annotate(ret, eventcontract.RuntimeMetadata(eventcontract.CommandClassRead, eventcontract.StateMachineSM2, eventcontract.ScopePolicyWorkspaceRun, eventcontract.IdentityPolicyRuntimeAuthority, true), TopicAcquireRuntimeCapabilities)
	ret = eventcontract.Annotate(ret, eventcontract.RuntimeMetadata(eventcontract.CommandClassWrite, eventcontract.StateMachineSM2, eventcontract.ScopePolicyWorkspaceRun, eventcontract.IdentityPolicyRuntimeAuthority, true), TopicOpenRuntimeGovernanceRequest, TopicOpenRuntimeApprovalRequest)
	ret = eventcontract.Annotate(ret, eventcontract.RuntimeMetadata(eventcontract.CommandClassWrite, eventcontract.StateMachineSM3, eventcontract.ScopePolicyWorkspaceRun, eventcontract.IdentityPolicyRuntimeAuthority, true), TopicOpenRuntimeDefinitionClarification)
	ret = eventcontract.Annotate(ret, eventcontract.RuntimeMetadata(eventcontract.CommandClassWrite, eventcontract.StateMachineSM1, eventcontract.ScopePolicyWorkspaceRun, eventcontract.IdentityPolicyRuntimeAuthority, true), TopicResolveRuntimeDefinitionClarificationByReplacement)
	return ret
}
