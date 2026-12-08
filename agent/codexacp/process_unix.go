//go:build !windows

package codexacp

import (
	"os/exec"
	"syscall"
)

func configureProcess(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}

func terminateProcessTree(cmd *exec.Cmd) {
	if cmd.Process == nil {
		return
	}
	// The ACP adapter launches Codex App Server as a child. Kill the process
	// group so a manager restart cannot leave the old thread writer alive and
	// make the persisted session look busy to the replacement adapter.
	if err := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL); err != nil {
		_ = cmd.Process.Kill()
	}
}
