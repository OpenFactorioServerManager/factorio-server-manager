//go:build !windows

package main

import (
	"os"
	"syscall"
)

// shutdownSignals are the signals that make the manager stop Factorio (so it
// saves) and exit: SIGTERM from docker stop or systemd, SIGINT from Ctrl+C and
// SIGHUP when its terminal closes. Factorio runs in its own process group, so
// it gets none of these from the terminal and would otherwise outlive the
// manager.
func shutdownSignals() []os.Signal {
	return []os.Signal{syscall.SIGTERM, os.Interrupt, syscall.SIGHUP}
}
