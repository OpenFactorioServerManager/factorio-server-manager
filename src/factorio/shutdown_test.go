package factorio

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestIsClosedLine(t *testing.T) {
	for _, l := range []string{
		"  19.892 Info ServerMultiplayerManager.cpp:808: updateTick(0) changing state from(Disconnected) to(Closed)",
		"  19.892 Info ServerMultiplayerManager.cpp:783: updateTick(0) changing state from(Disconnected) to(Closed)",
	} {
		if !isClosedLine(l) {
			t.Errorf("not recognized: %s", l)
		}
	}
	if isClosedLine("  19.857 Info ServerMultiplayerManager.cpp:808: updateTick(0) changing state from(Disconnecting) to(Disconnected)") {
		t.Error("Disconnected is not Closed")
	}
}

func TestSaveTracker(t *testing.T) {
	var tr saveTracker
	if s, _, _ := tr.state(); s {
		t.Fatal("saving without a log line")
	}
	tr.observe("  76.981 Info MainLoop.cpp:447: Saving progress: 100.000000%") // without a start: ignored
	if _, c, _ := tr.state(); c {
		t.Fatal("progress without start must be ignored")
	}
	tr.observe(`  76.981 Info MainLoop.cpp:436: Saving map as C:\Users\x\saves\_autosave1.zip`)
	tr.observe("  78.175 Info MainLoop.cpp:447: Saving progress: 34.647438%")
	if s, c, p := tr.state(); !s || c || p != `C:\Users\x\saves\_autosave1.zip` {
		t.Fatalf("state = %v %v %q", s, c, p)
	}
	tr.observe("  78.978 Info MainLoop.cpp:447: Saving progress: 100.000000%")
	if _, c, _ := tr.state(); !c {
		t.Fatal("not complete at 100%")
	}
	tr.reset()
	if s, _, _ := tr.state(); s {
		t.Fatal("reset")
	}
}

var fast = saveWait{Timeout: 3 * time.Second, StableFor: 150 * time.Millisecond, Poll: 10 * time.Millisecond}

func TestWaitForSaveWithoutSave(t *testing.T) {
	var tr saveTracker
	start := time.Now()
	waitForSave(&tr, fast)
	if time.Since(start) > 100*time.Millisecond {
		t.Fatal("waited although no save is in progress")
	}
}

// the process must not be killed while the save is still being written
func TestWaitForSaveWaitsUntilFileIsStable(t *testing.T) {
	var tr saveTracker
	file := filepath.Join(t.TempDir(), "_autosave1.zip")
	tr.observe("Info MainLoop.cpp:436: Saving map as " + file)

	writerDone := make(chan time.Time, 1)
	go func() {
		os.WriteFile(file, []byte("a"), 0o644)
		time.Sleep(100 * time.Millisecond)
		tr.observe("Info MainLoop.cpp:447: Saving progress: 100.000000%")
		// the file keeps growing a bit after the 100% line
		for i := 0; i < 5; i++ {
			time.Sleep(60 * time.Millisecond)
			f, _ := os.OpenFile(file, os.O_APPEND|os.O_WRONLY, 0o644)
			f.WriteString("more")
			f.Close()
		}
		writerDone <- time.Now()
	}()

	reason := waitForSave(&tr, fast)
	returned := time.Now()
	lastWrite := <-writerDone
	if reason != "save complete" {
		t.Fatalf("reason = %s", reason)
	}
	if returned.Before(lastWrite) {
		t.Fatal("returned while the file was still being written")
	}
}

func TestWaitForSaveTimesOut(t *testing.T) {
	var tr saveTracker
	tr.observe("Info MainLoop.cpp:436: Saving map as /nonexistent/x.zip")
	w := fast
	w.Timeout = 200 * time.Millisecond
	if reason := waitForSave(&tr, w); reason != "timeout waiting for save" {
		t.Fatalf("reason = %s", reason)
	}
}

func TestWaitForSaveMissingFileDoesNotHang(t *testing.T) {
	var tr saveTracker
	tr.observe("Info MainLoop.cpp:436: Saving map as /nonexistent/x.zip")
	tr.observe("Info MainLoop.cpp:447: Saving progress: 100.000000%")
	if reason := waitForSave(&tr, fast); reason != "save complete" {
		t.Fatalf("reason = %s", reason)
	}
}

func TestFinishShutdownKillsOnceAfterSave(t *testing.T) {
	resetForcedExit()
	shutdownSave.observe("Info MainLoop.cpp:436: Saving map as /nonexistent/x.zip")

	old := defaultSaveWait
	defaultSaveWait = fast
	defer func() { defaultSaveWait = old }()

	killed := make(chan time.Time, 4)
	s := &Server{}
	start := time.Now()
	s.finishShutdown(func() { killed <- time.Now() })
	s.finishShutdown(func() { killed <- time.Now() }) // a second "Closed" line must not kill twice

	time.Sleep(50 * time.Millisecond)
	select {
	case <-killed:
		t.Fatal("killed before the save completed")
	default:
	}
	shutdownSave.observe("Info MainLoop.cpp:447: Saving progress: 100.000000%")
	select {
	case at := <-killed:
		if at.Sub(start) < fast.StableFor {
			t.Fatal("killed too early")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("never killed")
	}
	select {
	case <-killed:
		t.Fatal("killed twice")
	case <-time.After(200 * time.Millisecond):
	}
	resetForcedExit()
}
