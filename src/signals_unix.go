//go:build !windows

package main

import (
	"os"
	"syscall"
)

// shutdownSignals are the signals that make the manager stop Factorio (so it
// saves) and exit: SIGTERM from docker stop or systemd, SIGINT from Ctrl+C.
func shutdownSignals() []os.Signal {
	return []os.Signal{syscall.SIGTERM, os.Interrupt}
}
