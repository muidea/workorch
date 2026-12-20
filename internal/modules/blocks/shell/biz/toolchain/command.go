package toolchain

import (
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/muidea/workorch/internal/pkg/common"
)

func CommandSpec(command string, args []string) (string, []string, error) {
	command = strings.TrimSpace(command)
	if command == "" {
		return "", nil, common.ErrInvalidArgument
	}
	return command, append([]string(nil), args...), nil
}

func CommandTimeout(timeoutMillis int64, defaultTimeout time.Duration) (time.Duration, error) {
	if defaultTimeout <= 0 {
		defaultTimeout = DefaultCommandTimeout
	}
	if timeoutMillis == 0 {
		return defaultTimeout, nil
	}
	if timeoutMillis < 1000 {
		return 0, fmt.Errorf("%w: timeoutMillis must be at least 1000", common.ErrInvalidArgument)
	}
	if timeoutMillis > int64(MaxCommandTimeout/time.Millisecond) {
		return 0, fmt.Errorf("%w: timeoutMillis must not exceed %d", common.ErrInvalidArgument, MaxCommandTimeout/time.Millisecond)
	}
	return time.Duration(timeoutMillis) * time.Millisecond, nil
}

func BaseOutput(request CommandRequest, command string, args []string, workingDir string, commandNormalization string, execCommand string) CommandResult {
	var copiedInputs []CopiedInput
	if request.ValidationCopiedInputs != nil {
		copiedInputs = append(make([]CopiedInput, 0, len(request.ValidationCopiedInputs)), request.ValidationCopiedInputs...)
	}
	output := CommandResult{
		Command:                command,
		ValidationRecipeID:     strings.TrimSpace(request.ValidationRecipeID),
		Args:                   append([]string(nil), args...),
		WorkingDirectory:       workingDir,
		TargetRefs:             NormalizeStrings(request.TargetRefs),
		ValidationEvidence:     CloneRuntimeValidationEvidence(request.ValidationEvidence),
		ManagedValidation:      request.ManagedValidation,
		ValidationCopiedInputs: copiedInputs,
	}
	if commandNormalization != "" {
		output.ActualCommand = filepath.Base(execCommand)
		output.CommandNormalization = commandNormalization
	}
	return output
}

func NormalizeExecutionCommand(command string, args []string) (string, []string, string) {
	if shellCommandRequiresInlineShell(command, args) {
		return "sh", []string{"-c", shellCommandInlineScript(command, args)}, "compound_command_wrapped_with_sh_c"
	}
	bashReason := shellCommandBashNormalizationReason(command, args)
	if bashReason == "" {
		return command, args, ""
	}
	bashPath, err := exec.LookPath("bash")
	if err != nil {
		return command, args, ""
	}
	return bashPath, args, bashReason
}

func shellCommandRequiresInlineShell(command string, args []string) bool {
	base := filepath.Base(strings.TrimSpace(command))
	if base == "" || base == "sh" || base == "bash" || base == "zsh" {
		return false
	}
	if shellCommandIsShellBuiltin(base) && len(args) > 0 {
		return true
	}
	for _, arg := range args {
		if shellCommandArgIsShellOperator(arg) {
			return true
		}
	}
	return false
}

func shellCommandIsShellBuiltin(command string) bool {
	switch strings.TrimSpace(command) {
	case "cd", "export", "alias", "source", ".":
		return true
	default:
		return false
	}
}

func shellCommandArgIsShellOperator(arg string) bool {
	switch strings.TrimSpace(arg) {
	case "&&", "||", ";", "|", ">", ">>", "<", "2>", "2>>":
		return true
	default:
		return false
	}
}

func shellCommandInlineScript(command string, args []string) string {
	parts := []string{shellQuoteCommandToken(command)}
	for _, arg := range args {
		if shellCommandArgIsShellOperator(arg) {
			parts = append(parts, strings.TrimSpace(arg))
			continue
		}
		parts = append(parts, shellQuoteCommandToken(arg))
	}
	return strings.TrimSpace(strings.Join(parts, " "))
}

func shellQuoteCommandToken(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return "''"
	}
	if strings.IndexFunc(value, func(r rune) bool {
		return !(r == '/' || r == '.' || r == '_' || r == '-' || r == ':' || r == '=' ||
			(r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9'))
	}) == -1 {
		return value
	}
	return "'" + strings.ReplaceAll(value, "'", "'\"'\"'") + "'"
}

func shellCommandBashNormalizationReason(command string, args []string) string {
	if filepath.Base(strings.TrimSpace(command)) != "sh" {
		return ""
	}
	script, ok := inlineShellScript(args)
	if !ok {
		return ""
	}
	normalized := strings.ToLower(script)
	if strings.Contains(normalized, "pipefail") {
		return "sh_script_requires_bash_pipefail"
	}
	if strings.Contains(script, "${PIPESTATUS") || strings.Contains(script, "${PIPESTATUS[") {
		return "sh_script_requires_bash_pipestatus"
	}
	return ""
}

func inlineShellScript(args []string) (string, bool) {
	for idx, arg := range args {
		if arg == "-c" && idx+1 < len(args) {
			return args[idx+1], true
		}
	}
	return "", false
}
