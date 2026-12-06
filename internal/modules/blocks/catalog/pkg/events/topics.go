package events

const NotificationDestination = "/memory/consumers/#"

const (
	TopicSoulCommandCreate             = "/soul/command/create"
	TopicSoulCommandUpdate             = "/soul/command/update"
	TopicSoulCommandDelete             = "/soul/command/delete"
	TopicSoulCommandValidateCapability = "/soul/command/validate-capability"
	TopicSoulCommandEnsureDefaults     = "/soul/command/ensure-defaults"

	TopicSkillCommandCreate = "/skill/command/create"

	TopicMCPCommandCreateServer         = "/mcp/command/create-server"
	TopicMCPCommandGetServer            = "/mcp/command/get-server"
	TopicMCPCommandUpdateServer         = "/mcp/command/update-server"
	TopicMCPCommandCreateCapability     = "/mcp/command/create-capability"
	TopicMCPCommandUpdateCapability     = "/mcp/command/update-capability"
	TopicMCPCommandReadRegistrySnapshot = "/mcp/query/registry-snapshot"
	TopicMCPCommandEnsureDefaults       = "/mcp/command/ensure-defaults"

	TopicMemoryCreated        = "/memory/created"
	TopicMemoryUpdated        = "/memory/updated"
	TopicMemoryDeleted        = "/memory/deleted"
	TopicMemoryRecallRecorded = "/memory/recall/recorded"

	TopicMemoryCommandCreate            = "/memory/command/create"
	TopicMemoryCommandListByWorkspace   = "/memory/command/list-by-workspace"
	TopicMemoryCommandUpdate            = "/memory/command/update"
	TopicMemoryCommandDelete            = "/memory/command/delete"
	TopicMemoryRecallTraceCommandUpsert = "/memory/recall/command/upsert"
)
