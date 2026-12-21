//go:build !windows

package factorio

import (
	"os/exec"
	"syscall"
)

// setProcessGroup starts Factorio in its own process group. Ctrl+C in a
// terminal then reaches only the manager, which stops Factorio once (a second
// SIGINT could make Factorio quit without finishing its save).
func setProcessGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}
