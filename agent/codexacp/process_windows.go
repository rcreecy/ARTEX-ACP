//go:build windows

package codexacp

import "os/exec"

func configureProcess(_ *exec.Cmd) {}

func terminateProcessTree(cmd *exec.Cmd) {
	if cmd.Process != nil {
		_ = cmd.Process.Kill()
	}
}
