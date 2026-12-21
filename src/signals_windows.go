package main

import "os"

// shutdownSignals is empty on Windows: Stop works by sending Ctrl+C to the
// shared console, which the manager must not treat as its own shutdown, so
// Windows keeps its current behaviour.
func shutdownSignals() []os.Signal {
	return nil
}
