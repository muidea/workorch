package events

import "github.com/muidea/workorch/internal/pkg/eventcontract"

func Contracts() []eventcontract.Contract {
	ret := []eventcontract.Contract{}
	ret = append(ret, eventcontract.Build("eventstream", eventcontract.CommandClassWrite, eventcontract.LanePolicyState,
		TopicEventStreamCommandRecordApprovalResolution,
	)...)
	ret = append(ret, eventcontract.Build("eventstream", eventcontract.CommandClassNotify, eventcontract.LanePolicyState,
		TopicEventStreamRecordAppended,
	)...)
	return ret
}
