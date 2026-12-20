package shell

import (
	"os"
	"strings"
	"time"

	"github.com/muidea/workorch/internal/modules/blocks/shell/biz/toolchain"
)

func shellBaseOutput(request toolchain.CommandRequest, command string, args []string, workingDir string, commandNormalization string, execCommand string) toolchain.CommandResult {
	return toolchain.BaseOutput(request, command, args, workingDir, commandNormalization, execCommand)
}

func newLimitedOutputBuffer(limit int) *toolchain.LimitedOutputBuffer {
	return toolchain.NewLimitedOutputBuffer(limit)
}

func normalizeShellExecutionCommand(command string, args []string) (string, []string, string) {
	return toolchain.NormalizeExecutionCommand(command, args)
}

func shellCommandTimeout(timeoutMillis int64, defaultTimeout time.Duration) (time.Duration, error) {
	return toolchain.CommandTimeout(timeoutMillis, defaultTimeout)
}

func (a *RuntimeAdapter) filteredEnv() []string {
	if a == nil || len(a.envAllowlist) == 0 {
		return nil
	}
	out := make([]string, 0, len(a.envAllowlist))
	for _, item := range os.Environ() {
		key, _, ok := strings.Cut(item, "=")
		if !ok {
			continue
		}
		if _, allowed := a.envAllowlist[key]; allowed {
			out = append(out, item)
		}
	}
	return out
}

// validateShellValidationPreflight performs domain-neutral executability checks for validation-like shell commands.
// It does not encode product-domain test frameworks beyond generic package/tool presence signals.
