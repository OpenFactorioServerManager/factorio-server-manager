package api

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/OpenFactorioServerManager/factorio-server-manager/factorio"
	"github.com/stretchr/testify/require"
)

// fakeRconConn records the commands sent to the game.
type fakeRconConn struct {
	mu   sync.Mutex
	sent []string
	quit chan struct{}
}

func (f *fakeRconConn) Write(cmd string) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sent = append(f.sent, cmd)
	return 1, nil
}
func (f *fakeRconConn) Read() (string, int, error) { <-f.quit; return "", 0, http.ErrServerClosed }
func (f *fakeRconConn) Close() error               { return nil }
func (f *fakeRconConn) commands() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.sent...)
}

func TestServerSaveRequiresRunningServer(t *testing.T) {
	s := newSecEnv(t)
	rec := s.do(t, "POST", "/api/saves/server-save/foo", "", nil)
	require.Equal(t, http.StatusConflict, rec.Code, rec.Body.String())
}

func TestServerSaveUsesRconAndValidatesName(t *testing.T) {
	s := newSecEnv(t)
	old := serverSaveWait
	serverSaveWait = 50 * time.Millisecond
	defer func() { serverSaveWait = old }()

	rc := &fakeRconConn{quit: make(chan struct{})}
	defer close(rc.quit)
	factorio.SetFactorioServer(factorio.Server{Running: true, Rcon: rc, Version: factorio.Version{1, 1, 6, 0}})
	defer factorio.SetFactorioServer(factorio.Server{Version: factorio.Version{1, 1, 6, 0}, BaseModVersion: "1.1.6"})

	for _, bad := range []string{"a%5Cb", "x%0Aquit", strings.Repeat("a", 300)} {
		rec := s.do(t, "POST", "/api/saves/server-save/"+bad, "", nil)
		require.Equal(t, http.StatusBadRequest, rec.Code, "%s: %s", bad, rec.Body.String())
	}
	require.Empty(t, rc.commands(), "invalid names must not reach the game")

	rec := s.do(t, "POST", "/api/saves/server-save/after-boss", "", nil)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.Equal(t, []string{"/server-save after-boss"}, rc.commands())
	require.Contains(t, rec.Body.String(), "still writing")

	// once the game wrote the file the handler reports success
	require.NoError(t, os.MkdirAll(s.SavesDir, 0o755))
	go func() {
		time.Sleep(20 * time.Millisecond)
		os.WriteFile(filepath.Join(s.SavesDir, "done.zip"), []byte("zip"), 0o644)
	}()
	serverSaveWait = 3 * time.Second
	rec = s.do(t, "POST", "/api/saves/server-save/done", "", nil)
	require.Equal(t, http.StatusOK, rec.Code)
	require.Contains(t, rec.Body.String(), "Game saved as done")
}

// the new route sits behind the auth middleware like every other API route
func TestServerSaveRequiresLogin(t *testing.T) {
	s := newSecEnv(t)
	rec := s.doReader(t, "POST", "/api/saves/server-save/foo", nil, nil, false)
	require.Equal(t, http.StatusUnauthorized, rec.Code, rec.Body.String())
}
