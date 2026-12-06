package common

const (
	ModuleID = "blocks/catalog"

	SoulListDefaultLimit = 100
	SoulListMaxLimit     = 200

	SoulIDMaxBytes          = 256
	SoulNameMaxBytes        = 256
	SoulDescriptionMaxBytes = 4 * 1024
	SoulInstructionMaxBytes = 64 * 1024
	SoulListValueMaxBytes   = 2 * 1024
	SoulListValueMaxCount   = 64
	SoulContentMaxBytes     = 96 * 1024

	SkillListDefaultLimit = 100
	SkillListMaxLimit     = 200

	SkillIDMaxBytes          = 256
	SkillNameMaxBytes        = 256
	SkillVersionMaxBytes     = 128
	SkillDescriptionMaxBytes = 4 * 1024
	SkillInstructionMaxBytes = 64 * 1024
	SkillListValueMaxBytes   = 2 * 1024
	SkillListValueMaxCount   = 64
	SkillContentMaxBytes     = 96 * 1024

	DefaultListLimit         = 100
	MaxListLimit             = 200
	MaxRegistryServers       = 256
	MaxRegistryCapabilities  = 4096
	MaxSelectionServers      = 64
	MaxSelectionCapabilities = 256

	MaxIDBytes         = 512
	MaxNameBytes       = 512
	MaxTextBytes       = 16 * 1024
	MaxSchemaBytes     = 64 * 1024
	MaxStringListItems = 512
	MaxStringItemBytes = 4 * 1024
	MaxQueryBytes      = 4 * 1024
	MaxEnvironmentRefs = 64

	MemoryListDefaultLimit       = 100
	MemoryListMaxLimit           = 200
	MemorySearchDefaultLimit     = 20
	MemorySearchMaxLimit         = 100
	MemoryRecallListDefaultLimit = 100
	MemoryRecallListMaxLimit     = 200
	MemoryVectorMaxDimension     = 16384
)

const (
	MemoryTypeDecision        = "decision"
	MemoryTypeExecutionLesson = "execution_lesson"
	MemoryTypeProjectContext  = "project_context"
	MemoryTypeDoDFeedback     = "dod_feedback"
	MemoryTypeUserPreference  = "user_preference"
	MemoryTypeSkillFeedback   = "skill_feedback"
	MemoryTypeToolFeedback    = "tool_feedback"
	MemoryTypeRunSummary      = "run_summary"
)

const (
	MemorySourceUser             = "user"
	MemorySourceRun              = "run"
	MemorySourceDecision         = "decision"
	MemorySourceApproval         = "approval"
	MemorySourceValidationResult = "validation_result"
	MemorySourcePatch            = "patch"
	MemorySourceToolCall         = "tool_call"
)

func IsSupportedMemoryType(value string) bool {
	switch value {
	case MemoryTypeDecision,
		MemoryTypeExecutionLesson,
		MemoryTypeProjectContext,
		MemoryTypeDoDFeedback,
		MemoryTypeUserPreference,
		MemoryTypeSkillFeedback,
		MemoryTypeToolFeedback,
		MemoryTypeRunSummary:
		return true
	default:
		return false
	}
}

func IsSupportedSourceType(value string) bool {
	switch value {
	case MemorySourceUser,
		MemorySourceRun,
		MemorySourceDecision,
		MemorySourceApproval,
		MemorySourceValidationResult,
		MemorySourcePatch,
		MemorySourceToolCall:
		return true
	default:
		return false
	}
}
