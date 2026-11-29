package events

import "github.com/muidea/workorch/internal/pkg/eventcontract"

func Contracts() []eventcontract.Contract {
	ret := eventcontract.Build("shell", eventcontract.CommandClassRead, eventcontract.LanePolicyQuery, TopicAcquireRuntimeCapabilities, TopicAcquireRuntimeOperationAdmissibility, TopicProbeRuntimeOperationFeasibility, TopicProbeRuntimeSemanticProofFeasibility, TopicProbeRuntimeOwnerFactProspectiveSatisfaction, TopicQueryRuntimeCWIReconciliation, TopicQueryRuntimeCWIReconciliationBatch)
	ret = append(ret, eventcontract.Build("shell", eventcontract.CommandClassRead, eventcontract.LanePolicyQuery, TopicQueryRuntimeValidationRawOutput, TopicQueryRuntimeValidationReadDependencies, TopicQueryValidationExecutionEnvironment, TopicInspectRuntimeValidationInputStructure)...)
	rawRead := eventcontract.DefaultMetadata(eventcontract.CommandClassRead)
	rawRead.ScopePolicy = eventcontract.ScopePolicyWorkspaceRunStep
	rawRead.IdentityPolicy = eventcontract.IdentityPolicyRuntimeOperation
	rawRead.TransitionTarget = eventcontract.TransitionTargetNone
	ret = eventcontract.Annotate(ret, rawRead, TopicQueryRuntimeValidationRawOutput, TopicQueryRuntimeValidationReadDependencies)
	envRead := eventcontract.DefaultMetadata(eventcontract.CommandClassRead)
	envRead.ScopePolicy = eventcontract.ScopePolicyWorkspace
	envRead.TransitionTarget = eventcontract.TransitionTargetNone
	ret = eventcontract.Annotate(ret, envRead, TopicQueryValidationExecutionEnvironment)
	ret = append(ret, eventcontract.Build("shell", eventcontract.CommandClassExecute, eventcontract.LanePolicyExecute, TopicExecuteOperation)...)
	ret = eventcontract.Annotate(ret, eventcontract.RuntimeMetadata(eventcontract.CommandClassRead, eventcontract.StateMachineSM2, eventcontract.ScopePolicyWorkspaceRun, eventcontract.IdentityPolicyRuntimeAuthority, true), TopicAcquireRuntimeCapabilities, TopicAcquireRuntimeOperationAdmissibility, TopicProbeRuntimeOperationFeasibility, TopicProbeRuntimeSemanticProofFeasibility, TopicProbeRuntimeOwnerFactProspectiveSatisfaction, TopicQueryRuntimeCWIReconciliation, TopicQueryRuntimeCWIReconciliationBatch)
	ret = eventcontract.Annotate(ret, eventcontract.RuntimeMetadata(eventcontract.CommandClassRead, eventcontract.StateMachineSM3, eventcontract.ScopePolicyWorkspaceRun, eventcontract.IdentityPolicyRuntimeAuthority, true), TopicInspectRuntimeValidationInputStructure)
	return eventcontract.Annotate(ret, eventcontract.RuntimeMetadata(eventcontract.CommandClassExecute, eventcontract.StateMachineSM3, eventcontract.ScopePolicyWorkspaceRunStep, eventcontract.IdentityPolicyRuntimeOperation, true), TopicExecuteOperation)
}
