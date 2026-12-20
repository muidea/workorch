package shell

import "github.com/muidea/workorch/internal/modules/blocks/shell/biz/toolchain"

const (
	DefaultCommandTimeout         = toolchain.DefaultCommandTimeout
	MaxCommandTimeout             = toolchain.MaxCommandTimeout
	MaxCommandOutputBytes         = toolchain.MaxCommandOutputBytes
	maxObservedWorkspaceFiles     = toolchain.MaxObservedWorkspaceFiles
	maxObservedWorkspaceBytes     = toolchain.MaxObservedWorkspaceBytes
	shellValidationTargetSelector = toolchain.ValidationTargetSelector
	shellProjectRawOutputMaxBytes = toolchain.ProjectRawOutputMaxBytes
)
