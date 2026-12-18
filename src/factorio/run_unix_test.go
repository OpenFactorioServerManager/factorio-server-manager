//go:build !windows

package factorio

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/OpenFactorioServerManager/factorio-server-manager/bootstrap"
)

// stub writes a fake factorio binary: it logs its arguments to <dir>/runs and
// then runs body.
func stub(t *testing.T, dir, body string) string {
	t.Helper()
	bin := filepath.Join(dir, "stub-factorio")
	script := "#!/bin/sh\necho \"$@\" >> " + filepath.Join(dir, "runs") + "\n" + body + "\n"
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return bin
}

func runs(dir string) []string {
	b, _ := os.ReadFile(filepath.Join(dir, "runs"))
	return strings.Split(strings.TrimSpace(string(b)), "\n")
}

func fastPolicy(t *testing.T) {
	old := defaultRestartPolicy
	defaultRestartPolicy = restartPolicy{MaxAttempts: 2, BaseDelay: 20 * time.Millisecond, MaxDelay: time.Second, StableAfter: time.Hour}
	t.Cleanup(func() { defaultRestartPolicy = old })
}

func startStubServer(t *testing.T, body string, extra ...string) (*Server, string, chan error) {
	t.Helper()
	captureConsole(t)
	fastPolicy(t)
	dir := setupSavesDir(t)
	bin := stub(t, dir, body)
	writeFile(t, filepath.Join(dir, "saves", "a.zip"), "x")
	writeFile(t, filepath.Join(dir, "conf.json"), `{"rcon_port": 45001, "auto_restart_max_attempts": 2}`)
	bootstrap.NewConfig(append([]string{"--dir", dir, "--conf", filepath.Join(dir, "conf.json"), "--bin", bin}, extra...))

	s := &Server{BindIP: "127.0.0.1", Port: 34123, Savefile: "a.zip", Settings: map[string]interface{}{}}
	done := make(chan error, 1)
	go func() { done <- s.Run() }()
	return s, dir, done
}

func TestRunRestartsCrashingServer(t *testing.T) {
	s, dir, done := startStubServer(t, "exit 1", "--auto-restart", "true")
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("expected the crash error")
		}
	case <-time.After(10 * time.Second):
		t.Fatal("Run did not return")
	}
	r := runs(dir)
	if len(r) != 3 { // first start + 2 restarts
		t.Fatalf("runs: %q", r)
	}
	if !strings.Contains(r[0], "--start-server "+filepath.Join(dir, "saves", "a.zip")) {
		t.Fatalf("first run: %s", r[0])
	}
	for _, line := range r[1:] {
		if !strings.Contains(line, "--start-server-load-latest") {
			t.Fatalf("restart run: %s", line)
		}
	}
	if !strings.Contains(r[0], "--mod-directory "+filepath.Join(dir, "mods")) {
		t.Fatalf("no --mod-directory: %s", r[0])
	}
	if s.RestartState != RestartGaveUp || s.GetRunning() {
		t.Fatalf("state=%q running=%v", s.RestartState, s.GetRunning())
	}
}

func TestRunDoesNotRestartWhenDisabled(t *testing.T) {
	_, dir, done := startStubServer(t, "exit 1")
	<-done
	time.Sleep(200 * time.Millisecond)
	if r := runs(dir); len(r) != 1 {
		t.Fatalf("runs: %q", r)
	}
}

func TestRunDoesNotRestartAfterStop(t *testing.T) {
	s, dir, done := startStubServer(t, "exec sleep 30", "--auto-restart", "true")
	for i := 0; !s.GetRunning() && i < 200; i++ {
		time.Sleep(10 * time.Millisecond)
	}
	if !s.GetRunning() {
		t.Fatal("stub did not start")
	}
	if err := s.Stop(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("Run did not return after Stop")
	}
	time.Sleep(300 * time.Millisecond)
	if r := runs(dir); len(r) != 1 {
		t.Fatalf("restarted after a user stop: %q", r)
	}
	if s.RestartState != RestartNone {
		t.Fatalf("state=%q", s.RestartState)
	}
}

func TestRunRemembersBindAndPort(t *testing.T) {
	s, dir, done := startStubServer(t, "exit 0")
	<-done
	_ = s
	cfg := bootstrap.GetConfig()
	if cfg.FactorioIP != "127.0.0.1" || cfg.FactorioPort != 34123 {
		t.Fatalf("config: %s %d", cfg.FactorioIP, cfg.FactorioPort)
	}
	raw, _ := os.ReadFile(filepath.Join(dir, "conf.json"))
	if !strings.Contains(string(raw), `"factorio_port": 34123`) || !strings.Contains(string(raw), `"factorio_ip": "127.0.0.1"`) {
		t.Fatalf("conf.json: %s", raw)
	}
}

// A failed init is a start failure: nothing is started and nothing is retried.
func TestRunRefusesAfterFailedInit(t *testing.T) {
	captureConsole(t)
	fastPolicy(t)
	dir := setupSavesDir(t, "--auto-restart", "true")
	writeFile(t, filepath.Join(dir, "saves", "a.zip"), "x")
	initErr = os.ErrInvalid
	t.Cleanup(ResetInitErrorForTesting)

	s := &Server{BindIP: "127.0.0.1", Port: 34123, Savefile: "a.zip", Settings: map[string]interface{}{}}
	if err := s.Run(); err == nil || !strings.Contains(err.Error(), "initialization failed") {
		t.Fatalf("err = %v", err)
	}
	if s.GetRunning() {
		t.Fatal("running")
	}
}
