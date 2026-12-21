package factorio

import "os/exec"

// setProcessGroup does nothing on Windows: Stop sends Ctrl+C to the shared
// console, so Factorio has to stay attached to it.
func setProcessGroup(cmd *exec.Cmd) {}
