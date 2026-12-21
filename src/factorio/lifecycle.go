package factorio

import (
	"errors"
	"log"
	"time"
)

// startClaims numbers the claims handed out by ClaimStart.
var startClaims int

// errExiting is returned by a start that comes after Shutdown.
var errExiting = errors.New("the server manager is shutting down")

// launchHook, when set by a test, runs while a start is launching Factorio:
// after the start is committed and before the process is started.
var launchHook func()

// ClaimStart reserves the server for one start. It fails while Factorio runs
// or while another start is still launching it, so two quick start requests
// (or a request during autostart) cannot launch two processes. A successful
// claim ends when Factorio reports that it runs, or with ReleaseStart.
func (server *Server) ClaimStart() (claim int, ok bool) {
	supMu.Lock()
	defer supMu.Unlock()
	if server.Running || server.startClaim != 0 || server.exiting {
		return 0, false
	}
	startClaims++
	server.startClaim = startClaims
	return startClaims, true
}

// ReleaseStart ends the claim if it is still held, for a start that failed or
// returned. A newer claim is left alone.
func (server *Server) ReleaseStart(claim int) {
	supMu.Lock()
	defer supMu.Unlock()
	if server.startClaim == claim {
		server.startClaim = 0
	}
}

// beginLaunch commits a start to launching Factorio, unless the manager is
// shutting down. Until the process runs (SetRunning) or fails to start
// (endLaunch), Shutdown waits for it, so it cannot miss a process that is
// about to appear.
func (server *Server) beginLaunch() bool {
	supMu.Lock()
	defer supMu.Unlock()
	if server.exiting {
		return false
	}
	server.launching = true
	return true
}

func (server *Server) endLaunch() {
	supMu.Lock()
	server.launching = false
	supMu.Unlock()
}

func (server *Server) isLaunching() bool {
	supMu.Lock()
	defer supMu.Unlock()
	return server.launching
}

// StartInBackground runs the server with a claim from ClaimStart. The returned
// channel receives nil as soon as Factorio runs, or the error that stopped the
// start before that. Run keeps going in the background while Factorio runs.
func (server *Server) StartInBackground(claim int) <-chan error {
	result := make(chan error, 1)
	go func() {
		err := server.Run()
		server.ReleaseStart(claim)
		if err != nil {
			log.Printf("Error starting Factorio server: %+v", err)
		}
		result <- err
	}()
	started := make(chan error, 1)
	go func() {
		tick := time.NewTicker(100 * time.Millisecond)
		defer tick.Stop()
		for {
			select {
			case err := <-result:
				started <- err
				return
			case <-tick.C:
				if server.GetRunning() {
					started <- nil
					return
				}
			}
		}
	}()
	return started
}

// Shutdown stops Factorio for the manager's own exit (SIGTERM from docker stop
// or systemd, Ctrl+C) and waits until the process has exited, so the map is
// saved. A pending automatic restart is cancelled and no new start (user,
// autostart or automatic restart) is launched after it. A start that is
// launching Factorio at that moment is waited for and its process stopped.
// It returns false if Factorio was still running when the timeout ran out.
func (server *Server) Shutdown(timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	supMu.Lock()
	server.exiting = true
	supMu.Unlock()
	server.RequestStop()
	for server.isLaunching() {
		if time.Now().After(deadline) {
			log.Printf("The Factorio server was still starting after %s", timeout)
			return false
		}
		time.Sleep(20 * time.Millisecond)
	}
	if !server.GetRunning() {
		return true
	}
	log.Printf("Stopping the Factorio server before exiting (waiting up to %s for it to save)", timeout)
	if err := server.Stop(); err != nil {
		log.Printf("Could not stop the Factorio server: %s", err)
	}
	for server.GetRunning() {
		if time.Now().After(deadline) {
			log.Printf("The Factorio server did not exit within %s", timeout)
			return false
		}
		time.Sleep(100 * time.Millisecond)
	}
	log.Printf("The Factorio server has exited")
	return true
}
