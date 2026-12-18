package factorio

import (
	"log"
	"sync"
	"time"
)

// Restart state reported to the UI.
const (
	RestartNone    = ""
	RestartWaiting = "waiting" // crashed, a restart is scheduled
	RestartGaveUp  = "gave_up" // too many crashes in a row
)

// restartPolicy describes how often and how fast a crashed server is restarted.
type restartPolicy struct {
	MaxAttempts int           // consecutive restarts before giving up
	BaseDelay   time.Duration // delay before the first restart, doubled for every further one
	MaxDelay    time.Duration // upper bound of the delay
	StableAfter time.Duration // a run at least this long resets the attempt counter
}

var defaultRestartPolicy = restartPolicy{
	MaxAttempts: 5,
	BaseDelay:   5 * time.Second,
	MaxDelay:    5 * time.Minute,
	StableAfter: 10 * time.Minute,
}

// delay is the time to wait before restart number attempt (1 based).
func (p restartPolicy) delay(attempt int) time.Duration {
	d := p.BaseDelay
	for i := 1; i < attempt; i++ {
		d *= 2
		if d >= p.MaxDelay {
			return p.MaxDelay
		}
	}
	if d > p.MaxDelay {
		return p.MaxDelay
	}
	return d
}

// runOutcome is the result of one run of the game process.
type runOutcome struct {
	Err         error         // exit error (non zero exit, killed by a signal) or start error
	NotStarted  bool          // the process could not be started at all
	UserStopped bool          // the user asked for the stop (Stop or Kill)
	Uptime      time.Duration // how long the process ran
}

type superviseHooks struct {
	// run starts the process and blocks until it exits. restart is false for
	// the first start and true for the automatic ones.
	run func(restart bool) runOutcome
	// wait sleeps for d. It returns false if the wait was cancelled (the user
	// stopped or started the server in the meantime).
	wait func(d time.Duration) bool
	// state reports changes to the UI: attempt/delay are set while waiting.
	state func(state string, attempt int, delay time.Duration)
}

// supervise runs the process and restarts it after a crash: an exit with an
// error that was not asked for by the user. A clean exit and a user stop never
// restart. The delay doubles with every consecutive crash, after
// policy.MaxAttempts restarts in a row it gives up.
func supervise(p restartPolicy, h superviseHooks) error {
	attempt := 0
	for restart := false; ; restart = true {
		out := h.run(restart)

		if out.NotStarted && !restart {
			// nothing ever ran, the user has to fix the problem
			return out.Err
		}
		if out.UserStopped || (out.Err == nil && !out.NotStarted) {
			h.state(RestartNone, 0, 0)
			return out.Err
		}

		if out.Uptime >= p.StableAfter {
			attempt = 0
		}
		attempt++
		if attempt > p.MaxAttempts {
			h.state(RestartGaveUp, p.MaxAttempts, 0)
			return out.Err
		}

		d := p.delay(attempt)
		h.state(RestartWaiting, attempt, d)
		if !h.wait(d) {
			h.state(RestartNone, 0, 0)
			return nil
		}
	}
}

// Server side state of the restart handling.
var supMu sync.Mutex

// beginSession is called when the user starts the server: forget everything
// about earlier stops and pending restarts.
func (server *Server) beginSession() int {
	supMu.Lock()
	server.sessionGen++
	gen := server.sessionGen
	server.stopRequested = false
	cancel := server.restartCancel
	server.restartCancel = nil
	supMu.Unlock()
	if cancel != nil {
		close(cancel)
	}
	server.setRestartState(RestartNone, 0, server.RestartMax, 0)
	return gen
}

// sessionEnded reports whether the user stopped, or started anew, since gen.
func (server *Server) sessionEnded(gen int) bool {
	supMu.Lock()
	defer supMu.Unlock()
	return server.stopRequested || server.sessionGen != gen
}

// clearStop undoes RequestStop when the stop signal could not be delivered.
func (server *Server) clearStop() {
	supMu.Lock()
	server.stopRequested = false
	supMu.Unlock()
}

// RequestStop records that the user wants the server down, so that an exit
// is not treated as a crash, and cancels a scheduled restart.
func (server *Server) RequestStop() {
	supMu.Lock()
	server.stopRequested = true
	supMu.Unlock()
	server.CancelRestart()
}

func (server *Server) stopWasRequested() bool {
	supMu.Lock()
	defer supMu.Unlock()
	return server.stopRequested
}

// RestartPending reports whether a restart is scheduled.
func (server *Server) RestartPending() bool {
	supMu.Lock()
	defer supMu.Unlock()
	return server.restartCancel != nil
}

// CancelRestart drops a scheduled restart (and a "gave up" notice).
func (server *Server) CancelRestart() {
	supMu.Lock()
	cancel := server.restartCancel
	server.restartCancel = nil
	supMu.Unlock()
	if cancel != nil {
		close(cancel)
	}
	supMu.Lock()
	needReset := server.RestartState != RestartNone
	supMu.Unlock()
	if needReset {
		server.setRestartState(RestartNone, 0, server.RestartMax, 0)
	}
}

func (server *Server) waitForRestart(d time.Duration) bool {
	supMu.Lock()
	if server.stopRequested {
		supMu.Unlock()
		return false
	}
	cancel := make(chan struct{})
	server.restartCancel = cancel
	supMu.Unlock()

	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-timer.C:
		supMu.Lock()
		// the user may have cancelled right now
		stillMine := server.restartCancel == cancel
		if stillMine {
			server.restartCancel = nil
		}
		supMu.Unlock()
		return stillMine
	case <-cancel:
		return false
	}
}

func (server *Server) setRestartState(state string, attempt, max int, delay time.Duration) {
	supMu.Lock()
	server.RestartState = state
	server.RestartAttempt = attempt
	server.RestartMax = max
	server.RestartIn = int(delay.Round(time.Second) / time.Second)
	supMu.Unlock()
	switch state {
	case RestartWaiting:
		log.Printf("Factorio crashed, automatic restart %d/%d in %s", attempt, max, delay)
	case RestartGaveUp:
		log.Printf("Factorio crashed %d times in a row, not restarting it again", max)
	}
	server.broadcastStatus()
}
