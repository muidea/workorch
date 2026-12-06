package events

const (
	NotificationDestination         = "/governance/consumers/#"
	DecisionNotificationDestination = "/decision/consumers/#"
	ApprovalNotificationDestination = "/approval/consumers/#"
)

const (
	TopicGovernanceAutoEvaluated = "/governance/auto/evaluated"
	TopicGovernanceAutoResolved  = "/governance/auto/resolved"
	TopicGovernanceAutoEscalated = "/governance/auto/escalated"
	TopicGovernanceAutoBlocked   = "/governance/auto/blocked"

	TopicAcquireRuntimeCapabilities = "/governance/runtime-prerequisite/acquire-capabilities"

	TopicRegisterContractChangeProposal                     = "/decision/contract-change/register-proposal"
	TopicTicketCreated                                      = "/ticket/created"
	TopicTicketResolved                                     = "/ticket/resolved"
	TopicDecisionCommandGetTicket                           = "/decision/command/get-ticket"
	TopicDecisionCommandEnsureResolved                      = "/decision/command/ensure-resolved"
	TopicOpenRuntimeGovernanceRequest                       = "/decision/runtime-governance/open-request"
	TopicOpenWorkspaceDefinitionClarification               = "/decision/definition-clarification/workspace/open"
	TopicReconcileWorkspaceDefinitionClarificationCandidate = "/decision/definition-clarification/workspace/reconcile-candidate"
	TopicResolveWorkspaceDefinitionClarificationByAdmission = "/decision/definition-clarification/workspace/resolve-by-admission"
	TopicQueryWorkspaceDefinitionClarificationFact          = "/decision/definition-clarification/workspace/query-persisted-fact"
	TopicOpenRuntimeDefinitionClarification                 = "/decision/definition-clarification/runtime/open"
	TopicResolveRuntimeDefinitionClarificationByReplacement = "/decision/definition-clarification/runtime/resolve-by-replacement"

	TopicApprovalResolved              = "/approval/resolved"
	TopicApprovalCommandEnsureApproved = "/approval/command/ensure-approved"
	TopicApprovalCommandEnsureRejected = "/approval/command/ensure-rejected"
	TopicOpenRuntimeApprovalRequest    = "/approval/runtime-governance/open-request"
)
