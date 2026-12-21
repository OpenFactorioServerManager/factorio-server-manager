//go:build !windows

package factorio

import (
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/OpenFactorioServerManager/factorio-server-manager/bootstrap"
)

// prepareStub configures a stub factorio binary like startStubServer, without
// starting it. withSave adds a save to load.
func prepareStub(t *testing.T, body string, withSave bool) (*Server, string) {
	t.Helper()
	captureConsole(t)
	fastPolicy(t)
	dir := setupSavesDir(t)
	bin := stub(t, dir, body)
	if withSave {
		writeFile(t, filepath.Join(dir, "saves", "a.zip"), "x")
	}
	writeFile(t, filepath.Join(dir, "conf.json"), `{"rcon_port": 45002}`)
	bootstrap.NewConfig([]string{"--dir", dir, "--conf", filepath.Join(dir, "conf.json"), "--bin", bin})
	return &Server{BindIP: "127.0.0.1", Port: 34124, Savefile: "a.zip", Settings: map[string]interface{}{}}, dir
}

func launched(dir string) int {
	n := 0
	for _, r := range runs(dir) {
		if r != "" {
			n++
		}
	}
	return n
}

// A shutdown that comes while a start is launching Factorio (claimed, process
// not running yet) waits for the process and stops it, instead of returning
// at once and leaving it behind.
func TestShutdownWaitsForStartThatIsLaunching(t *testing.T) {
	inWindow := make(chan struct{})
	release := make(chan struct{})
	launchHook = func() { close(inWindow); <-release }
	t.Cleanup(func() { launchHook = nil })

	s, dir, done := startStubServer(t, "exec sleep 30")
	select {
	case <-inWindow:
	case <-time.After(5 * time.Second):
		t.Fatal("the start did not reach the launch")
	}

	shut := make(chan bool, 1)
	go func() { shut <- s.Shutdown(10 * time.Second) }()
	select {
	case <-shut:
		t.Fatal("Shutdown returned while a start was launching Factorio")
	case <-time.After(200 * time.Millisecond):
	}

	close(release)
	select {
	case ok := <-shut:
		if !ok {
			t.Fatal("Shutdown reported that Factorio did not exit")
		}
	case <-time.After(10 * time.Second):
		t.Fatal("Shutdown did not return")
	}
	if s.GetRunning() {
		t.Fatal("Factorio still runs after Shutdown")
	}
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not return after Shutdown")
	}
	// At most once, not exactly once: Shutdown stops the process as soon as it
	// starts, which can be before the stub has written its line to runs.
	if n := launched(dir); n > 1 {
		t.Fatalf("launched %d times", n)
	}
}

// After Shutdown nothing launches Factorio: no new claim, and no start that
// was already past its claim (or an automatic restart) when it came.
func TestNoStartAfterShutdown(t *testing.T) {
	s, dir := prepareStub(t, "exec sleep 30", true)
	if !s.Shutdown(time.Second) {
		t.Fatal("Shutdown of an idle server failed")
	}
	if _, ok := s.ClaimStart(); ok {
		t.Fatal("claim granted after Shutdown")
	}
	if err := s.Run(); !errors.Is(err, errExiting) {
		t.Fatalf("Run after Shutdown: %v", err)
	}
	if n := launched(dir); n != 0 {
		t.Fatalf("Factorio launched %d times after Shutdown", n)
	}
	if s.GetRunning() {
		t.Fatal("running after Shutdown")
	}
}

// Autostart takes the start claim like a start from the UI, so it never runs
// next to one, and gives it back when its start fails.
func TestAutostartClaim(t *testing.T) {
	s, dir := prepareStub(t, "exit 0", false)

	// a start from the UI is launching: autostart leaves it alone
	claim, ok := s.ClaimStart()
	if !ok {
		t.Fatal("claim refused")
	}
	s.autostart()
	if n := launched(dir); n != 0 {
		t.Fatal("autostart launched Factorio while another start held the claim")
	}
	s.ReleaseStart(claim)

	// Factorio runs already: autostart leaves it alone too
	s.Running = true
	s.autostart()
	if n := launched(dir); n != 0 {
		t.Fatal("autostart launched Factorio while it runs")
	}
	s.Running = false

	// no save to load: the autostart fails and frees the server
	s.autostart()
	if _, ok := s.ClaimStart(); !ok {
		t.Fatal("a failed autostart kept the server claimed")
	}
}

// Autostart holds the claim while it launches Factorio, so a start from the UI
// at that moment is refused instead of launching a second process.
func TestStartRefusedWhileAutostartLaunches(t *testing.T) {
	s, dir := prepareStub(t, "exec sleep 30", true)
	inWindow := make(chan struct{})
	release := make(chan struct{})
	launchHook = func() { close(inWindow); <-release }
	t.Cleanup(func() { launchHook = nil })

	go s.autostart()
	select {
	case <-inWindow:
	case <-time.After(5 * time.Second):
		t.Fatal("autostart did not reach the launch")
	}
	if _, ok := s.ClaimStart(); ok {
		t.Fatal("a start was granted while autostart launched Factorio")
	}
	close(release)
	// Wait for the stub to log its launch too: GetRunning turns true before the
	// script runs, and a Shutdown in between stops it before it writes to runs.
	for i := 0; (!s.GetRunning() || launched(dir) == 0) && i < 500; i++ {
		time.Sleep(10 * time.Millisecond)
	}
	if !s.Shutdown(10 * time.Second) {
		t.Fatal("Shutdown failed")
	}
	if n := launched(dir); n != 1 {
		t.Fatalf("launched %d times", n)
	}
}
