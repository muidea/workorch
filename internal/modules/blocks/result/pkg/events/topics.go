package events

const NotificationDestination = "/result/consumers/#"

const (
	TopicResultCreated    = "/result/created"
	TopicResultAccepted   = "/result/accepted"
	TopicResultRejected   = "/result/rejected"
	TopicResultSuperseded = "/result/superseded"

	// RUNTIME-SMO terminal delivery: Result owner records sealed outcome.
	TopicResultFactTerminalDelivery = "/result/fact/terminal-delivery"
)
