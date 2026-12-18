package factorio

import (
	"errors"
	"testing"
	"time"
)

var errCrash = errors.New("exit status 1")

func testPolicy() restartPolicy {
	return restartPolicy{MaxAttempts: 3, BaseDelay: time.Second, MaxDelay: 5 * time.Second, StableAfter: time.Minute}
}

type fakeRunner struct {
	outcomes []runOutcome // consumed in order, the last one repeats
	calls    []bool       // the restart argument of each call
	waits    []time.Duration
	states   []string
	cancelAt int // cancel the wait with this number (1 based), 0 = never
}

func (f *fakeRunner) hooks() superviseHooks {
	return superviseHooks{
		run: func(restart bool) runOutcome {
			f.calls = append(f.calls, restart)
			i := len(f.calls) - 1
			if i >= len(f.outcomes) {
				i = len(f.outcomes) - 1
			}
			return f.outcomes[i]
		},
		wait: func(d time.Duration) bool {
			f.waits = append(f.waits, d)
			return f.cancelAt == 0 || len(f.waits) != f.cancelAt
		},
		state: func(state string, attempt int, delay time.Duration) {
			f.states = append(f.states, state)
		},
	}
}

func TestBackoffDelays(t *testing.T) {
	p := restartPolicy{BaseDelay: 5 * time.Second, MaxDelay: 60 * time.Second}
	want := []time.Duration{5, 10, 20, 40, 60, 60}
	for i, w := range want {
		if got := p.delay(i + 1); got != w*time.Second {
			t.Errorf("attempt %d: got %s want %s", i+1, got, w*time.Second)
		}
	}
}

func TestRestartAfterCrashWithBackoffThenGivesUp(t *testing.T) {
	f := &fakeRunner{outcomes: []runOutcome{{Err: errCrash, Uptime: time.Second}}}
	err := supervise(testPolicy(), f.hooks())
	if err != errCrash {
		t.Fatalf("err = %v", err)
	}
	// the first run plus 3 restarts, then it gives up
	if len(f.calls) != 4 || f.calls[0] || !f.calls[1] || !f.calls[3] {
		t.Fatalf("calls = %v", f.calls)
	}
	want := []time.Duration{time.Second, 2 * time.Second, 4 * time.Second}
	if len(f.waits) != 3 || f.waits[0] != want[0] || f.waits[1] != want[1] || f.waits[2] != want[2] {
		t.Fatalf("waits = %v want %v", f.waits, want)
	}
	if f.states[len(f.states)-1] != RestartGaveUp {
		t.Fatalf("states = %v", f.states)
	}
}

func TestNoRestartAfterUserStop(t *testing.T) {
	f := &fakeRunner{outcomes: []runOutcome{{Err: errCrash, UserStopped: true}}}
	supervise(testPolicy(), f.hooks())
	if len(f.calls) != 1 || len(f.waits) != 0 {
		t.Fatalf("calls=%v waits=%v", f.calls, f.waits)
	}
}

func TestNoRestartAfterCleanExit(t *testing.T) {
	f := &fakeRunner{outcomes: []runOutcome{{Err: nil, Uptime: time.Hour}}}
	if err := supervise(testPolicy(), f.hooks()); err != nil {
		t.Fatal(err)
	}
	if len(f.calls) != 1 {
		t.Fatalf("calls=%v", f.calls)
	}
}

func TestStartFailureIsNotRetried(t *testing.T) {
	f := &fakeRunner{outcomes: []runOutcome{{Err: errors.New("no save"), NotStarted: true}}}
	if err := supervise(testPolicy(), f.hooks()); err == nil {
		t.Fatal("expected the start error")
	}
	if len(f.calls) != 1 {
		t.Fatalf("calls=%v", f.calls)
	}
}

func TestRestartRecoversAndStopsRestarting(t *testing.T) {
	f := &fakeRunner{outcomes: []runOutcome{{Err: errCrash}, {Err: errCrash}, {Err: nil}}}
	if err := supervise(testPolicy(), f.hooks()); err != nil {
		t.Fatal(err)
	}
	if len(f.calls) != 3 || len(f.waits) != 2 {
		t.Fatalf("calls=%v waits=%v", f.calls, f.waits)
	}
	if f.states[len(f.states)-1] != RestartNone {
		t.Fatalf("states = %v", f.states)
	}
}

func TestRestartOfRestartThatFailsToStart(t *testing.T) {
	f := &fakeRunner{outcomes: []runOutcome{{Err: errCrash}, {Err: errors.New("cannot exec"), NotStarted: true}}}
	supervise(testPolicy(), f.hooks())
	// counts as an attempt: 1 + 3 restarts
	if len(f.calls) != 4 {
		t.Fatalf("calls=%v", f.calls)
	}
}

func TestStableRunResetsAttempts(t *testing.T) {
	p := testPolicy()
	f := &fakeRunner{outcomes: []runOutcome{
		{Err: errCrash, Uptime: time.Second},
		{Err: errCrash, Uptime: time.Second},
		{Err: errCrash, Uptime: 2 * time.Minute}, // ran long enough: the counter starts over
		{Err: errCrash, Uptime: time.Second},
		{Err: nil},
	}}
	supervise(p, f.hooks())
	want := []time.Duration{time.Second, 2 * time.Second, time.Second, 2 * time.Second}
	if len(f.waits) != len(want) {
		t.Fatalf("waits = %v want %v", f.waits, want)
	}
	for i := range want {
		if f.waits[i] != want[i] {
			t.Fatalf("waits = %v want %v", f.waits, want)
		}
	}
}

func TestCancelledWaitStopsRestarting(t *testing.T) {
	f := &fakeRunner{outcomes: []runOutcome{{Err: errCrash}}, cancelAt: 2}
	supervise(testPolicy(), f.hooks())
	if len(f.calls) != 2 {
		t.Fatalf("calls=%v", f.calls)
	}
	if f.states[len(f.states)-1] != RestartNone {
		t.Fatalf("states = %v", f.states)
	}
}

func TestWaitForRestartCancel(t *testing.T) {
	captureConsole(t)
	s := &Server{}
	res := make(chan bool, 1)
	go func() { res <- s.waitForRestart(time.Minute) }()
	for i := 0; !s.RestartPending() && i < 200; i++ {
		time.Sleep(5 * time.Millisecond)
	}
	if !s.RestartPending() {
		t.Fatal("restart not pending")
	}
	s.RequestStop()
	select {
	case ok := <-res:
		if ok {
			t.Fatal("wait should report cancellation")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("wait not cancelled")
	}
	if s.RestartPending() {
		t.Fatal("still pending")
	}
	// a stop that happened before the wait makes it return at once
	if s.waitForRestart(time.Minute) {
		t.Fatal("restart scheduled after stop")
	}
}

func TestWaitForRestartElapses(t *testing.T) {
	s := &Server{}
	if !s.waitForRestart(10 * time.Millisecond) {
		t.Fatal("expected the wait to finish")
	}
}
