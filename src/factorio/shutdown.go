package factorio

import (
	"log"
	"os"
	"strings"
	"sync"
	"time"
)

// On shutdown Factorio logs the save it writes:
//
//	Info MainLoop.cpp:436: Saving map as C:\...\saves\_autosave1.zip
//	Info MainLoop.cpp:447: Saving progress: 34.647438%
//	Info MainLoop.cpp:447: Saving progress: 100.000000%
//
// and a bit later "changing state from(Disconnected) to(Closed)". On Windows
// the process has to be killed after that line, so the save must be known to
// be complete before that happens.
const (
	savingMarker       = "Saving map as "
	savingProgressMark = "Saving progress: "
)

// isClosedLine reports whether the line says that the multiplayer server closed.
func isClosedLine(text string) bool {
	return strings.Contains(text, "changing state from(Disconnected) to(Closed)")
}

// saveTracker follows the save progress reported in the game log.
type saveTracker struct {
	mu       sync.Mutex
	saving   bool // a save was started
	complete bool // it reported 100%
	path     string
}

var shutdownSave saveTracker

func (t *saveTracker) reset() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.saving, t.complete, t.path = false, false, ""
}

func (t *saveTracker) observe(line string) {
	if i := strings.Index(line, savingMarker); i >= 0 {
		t.mu.Lock()
		t.saving, t.complete = true, false
		t.path = strings.TrimSpace(line[i+len(savingMarker):])
		t.mu.Unlock()
		return
	}
	if i := strings.Index(line, savingProgressMark); i >= 0 {
		rest := strings.TrimSpace(line[i+len(savingProgressMark):])
		t.mu.Lock()
		if t.saving && strings.HasPrefix(rest, "100") {
			t.complete = true
		}
		t.mu.Unlock()
	}
}

func (t *saveTracker) state() (saving, complete bool, path string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.saving, t.complete, t.path
}

type saveWait struct {
	Timeout   time.Duration // give up after this long
	StableFor time.Duration // the save file must be unchanged this long
	Poll      time.Duration
}

var defaultSaveWait = saveWait{Timeout: 3 * time.Minute, StableFor: 2 * time.Second, Poll: 250 * time.Millisecond}

// waitForSave blocks until the save that is being written is complete: the
// game reported 100% and the file does not change any more. It returns a
// short description of why it returned. Without a save in progress it returns
// at once.
func waitForSave(t *saveTracker, w saveWait) string {
	saving, _, _ := t.state()
	if !saving {
		return "no save in progress"
	}

	deadline := time.Now().Add(w.Timeout)
	var lastSize int64 = -1
	var lastMod time.Time
	stableSince := time.Time{}
	for time.Now().Before(deadline) {
		_, complete, path := t.state()
		if complete {
			size, mod := int64(-1), time.Time{}
			if info, err := os.Stat(path); err == nil {
				size, mod = info.Size(), info.ModTime()
			}
			// a missing file (e.g. already renamed) counts as "unchanged" so that
			// we are never stuck on something we cannot observe
			if size != lastSize || !mod.Equal(lastMod) || stableSince.IsZero() {
				lastSize, lastMod, stableSince = size, mod, time.Now()
			} else if time.Since(stableSince) >= w.StableFor {
				return "save complete"
			}
		}
		time.Sleep(w.Poll)
	}
	return "timeout waiting for save"
}

var forcedExitMu sync.Mutex
var forcedExitStarted bool

// finishShutdown is called when the game logged that it closed, but the
// process does not exit by itself (Windows). It waits for the save in the
// background, then calls kill.
func (server *Server) finishShutdown(kill func()) {
	forcedExitMu.Lock()
	if forcedExitStarted {
		forcedExitMu.Unlock()
		return
	}
	forcedExitStarted = true
	forcedExitMu.Unlock()

	go func() {
		reason := waitForSave(&shutdownSave, defaultSaveWait)
		log.Printf("Factorio closed (%s), terminating the process", reason)
		kill()
	}()
}

func resetForcedExit() {
	forcedExitMu.Lock()
	forcedExitStarted = false
	forcedExitMu.Unlock()
	shutdownSave.reset()
}
