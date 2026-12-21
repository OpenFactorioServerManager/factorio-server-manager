package api

import (
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/OpenFactorioServerManager/factorio-server-manager/factorio"
	"github.com/stretchr/testify/require"
)

// Two start requests at the same moment launch Factorio once. The other one
// gets 409 from the start claim, or 423 from ServerOffMiddleware when it
// arrives after Factorio already runs, instead of starting a second process.
func TestStartServerConcurrentRequestsLaunchOnce(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses a /bin/sh stub as factorio binary")
	}
	s := newSecEnv(t)
	t.Cleanup(func() { resetServer(t) })
	bin, runs := stubBinary(t, s.Dir)
	require.NoError(t, os.WriteFile(filepath.Join(s.SavesDir, "start.zip"), []byte("x"), 0o644))
	reconfigure(t, s, "--bin", bin)
	factorio.SetFactorioServer(factorio.Server{Version: factorio.Version{1, 1, 6, 0}, BaseModVersion: "1.1.6", Settings: map[string]interface{}{}})
	server := factorio.GetFactorioServer()
	t.Cleanup(func() {
		server.Shutdown(5 * time.Second)
		time.Sleep(300 * time.Millisecond) // let Run() return before the next test replaces the server
	})

	body := `{"savefile":"start.zip","bindip":"127.0.0.1","port":34197}`
	codes := make([]int, 2)
	var wg sync.WaitGroup
	for i := range codes {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			codes[i] = s.do(t, "POST", "/api/server/start", body, nil).Code
		}(i)
	}
	wg.Wait()

	require.Contains(t, codes, http.StatusOK)
	loser := codes[0] + codes[1] - http.StatusOK
	require.Contains(t, []int{http.StatusConflict, http.StatusLocked}, loser, "codes %v", codes)
	require.True(t, server.GetRunning())
	data, err := os.ReadFile(runs)
	require.NoError(t, err)
	require.Len(t, strings.Split(strings.TrimSpace(string(data)), "\n"), 1, "factorio was launched more than once")

	// a start while it runs is refused too
	require.NotEqual(t, http.StatusOK, s.do(t, "POST", "/api/server/start", body, nil).Code)
}

// A start that fails right away reports the error at once and frees the
// server for the next start.
func TestStartServerFailureReleasesClaim(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses a /bin/sh stub as factorio binary")
	}
	s := newSecEnv(t)
	t.Cleanup(func() { resetServer(t) })
	require.NoError(t, os.WriteFile(filepath.Join(s.SavesDir, "start.zip"), []byte("x"), 0o644))
	reconfigure(t, s, "--bin", filepath.Join(s.Dir, "does-not-exist"))
	factorio.SetFactorioServer(factorio.Server{Version: factorio.Version{1, 1, 6, 0}, BaseModVersion: "1.1.6", Settings: map[string]interface{}{}})
	server := factorio.GetFactorioServer()

	body := `{"savefile":"start.zip","bindip":"127.0.0.1","port":34197}`
	began := time.Now()
	rec := s.do(t, "POST", "/api/server/start", body, nil)
	require.Equal(t, http.StatusInternalServerError, rec.Code, rec.Body.String())
	require.NotContains(t, rec.Body.String(), "<nil>")
	require.Less(t, time.Since(began), startWait, "a failed start should not wait for the timeout")

	_, ok := server.ClaimStart()
	require.True(t, ok, "the failed start kept the server claimed")
}

// Shutdown (used on SIGTERM) stops a running server and waits for it to exit.
func TestShutdownStopsRunningServer(t *testing.T) {
	s := newSecEnv(t)
	t.Cleanup(func() { resetServer(t) })
	server, resp := startStub(t, s, `{"savefile":"start.zip","bindip":"127.0.0.1","port":34197}`)
	require.Equal(t, http.StatusOK, resp.Code, resp.Body)
	require.True(t, server.GetRunning())

	require.True(t, server.Shutdown(5*time.Second))
	require.False(t, server.GetRunning())
	require.False(t, server.RestartPending(), "a shutdown must not schedule a restart")
}
