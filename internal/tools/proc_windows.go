//go:build windows

package tools

import (
	"os/exec"
	"strconv"
	"syscall"
)

func configureProcessGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: syscall.CREATE_NEW_PROCESS_GROUP}
}

func killProcessGroup(cmd *exec.Cmd) {
	if cmd == nil || cmd.Process == nil {
		return
	}
	if err := exec.Command("taskkill", "/T", "/F", "/PID", strconv.Itoa(cmd.Process.Pid)).Run(); err != nil {
		_ = cmd.Process.Kill()
	}
}

func defaultShellCommand(command string) (string, []string) {
	if pwsh, err := exec.LookPath("pwsh"); err == nil {
		return pwsh, []string{"-NoProfile", "-NonInteractive", "-Command", command}
	}
	if ps, err := exec.LookPath("powershell"); err == nil {
		return ps, []string{"-NoProfile", "-NonInteractive", "-Command", command}
	}
	return "cmd", []string{"/C", command}
}
