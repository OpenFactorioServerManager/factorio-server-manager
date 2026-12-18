package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/OpenFactorioServerManager/factorio-server-manager/bootstrap"
	"github.com/OpenFactorioServerManager/factorio-server-manager/factorio"
	"github.com/OpenFactorioServerManager/factorio-server-manager/internal/testenv"
	"github.com/stretchr/testify/require"
)

// reconfigure reloads the global config of the test environment with extra flags.
func reconfigure(t *testing.T, s *secEnv, extra ...string) {
	t.Helper()
	// the config of this test is restored by newSecEnv (testenv.Restore)
	_, err := testenv.Setup(s.Dir, extra...)
	require.NoError(t, err)
}

func serverStatus(t *testing.T, s *secEnv) map[string]interface{} {
	t.Helper()
	rec := s.do(t, "GET", "/api/server/status", "", nil)
	require.Equal(t, http.StatusOK, rec.Code)
	var st map[string]interface{}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &st))
	return st
}

func resetServer(t *testing.T) {
	factorio.SetFactorioServer(factorio.Server{Version: factorio.Version{1, 1, 6, 0}, BaseModVersion: "1.1.6"})
}

func TestStartServerValidatesInput(t *testing.T) {
	s := newSecEnv(t)
	t.Cleanup(func() { resetServer(t) })
	for name, body := range map[string]string{
		"invalid json":   `{`,
		"no save":        `{"bindip":"127.0.0.1","port":34197}`,
		"bad save name":  `{"savefile":"../../etc/passwd","bindip":"127.0.0.1","port":34197}`,
		"bad ip":         `{"savefile":"Load Latest","bindip":"not-an-ip","port":34197}`,
		"port too large": `{"savefile":"Load Latest","bindip":"127.0.0.1","port":70000}`,
		"negative port":  `{"savefile":"Load Latest","bindip":"127.0.0.1","port":-1}`,
		"port missing":   `{"savefile":"Load Latest","bindip":"127.0.0.1"}`,
	} {
		rec := s.do(t, "POST", "/api/server/start", body, nil)
		require.Equal(t, http.StatusBadRequest, rec.Code, "%s: %s", name, rec.Body.String())
	}
	// nothing of the rejected requests was kept
	st := serverStatus(t, s)
	require.Equal(t, false, st["running"])
	require.Equal(t, "", st["savefile"])
}

func TestStopAndKillWhenNotRunning(t *testing.T) {
	s := newSecEnv(t)
	t.Cleanup(func() { resetServer(t) })
	require.Equal(t, http.StatusConflict, s.do(t, "GET", "/api/server/stop", "", nil).Code)
	require.Equal(t, http.StatusBadRequest, s.do(t, "GET", "/api/server/kill", "", nil).Code)
}

// Creating a new map needs the server to be off; saving the running game does not.
func TestCreateSaveBlockedWhileRunning(t *testing.T) {
	s := newSecEnv(t)
	t.Cleanup(func() { resetServer(t) })
	factorio.SetFactorioServer(factorio.Server{Running: true, Version: factorio.Version{1, 1, 6, 0}})
	require.Equal(t, http.StatusLocked, s.do(t, "GET", "/api/saves/create/foo", "", nil).Code)
}

func TestStatusReportsFormDefaultsFromConfig(t *testing.T) {
	s := newSecEnv(t)
	t.Cleanup(func() { resetServer(t) })
	reconfigure(t, s, "--game-bind-address", "10.1.2.3", "--game-port", "34100", "--game-port-lock", "true", "--auto-restart", "true")
	var srv factorio.Server
	cfg := bootstrap.GetConfig()
	srv.BindIP, srv.Port, srv.PortLock, srv.AutoRestart = cfg.FactorioIP, cfg.FactorioPort, bool(cfg.FactorioPortLock), bool(cfg.AutoRestart)
	factorio.SetFactorioServer(srv)

	st := serverStatus(t, s)
	require.Equal(t, "10.1.2.3", st["bindip"])
	require.EqualValues(t, 34100, st["port"])
	require.Equal(t, true, st["port_lock"])
	require.Equal(t, true, st["auto_restart"])
	require.Equal(t, "", st["restart_state"])
}

// stubBinary writes a fake factorio that records its arguments and keeps running.
func stubBinary(t *testing.T, dir string) (bin, runs string) {
	t.Helper()
	bin = filepath.Join(dir, "stub-factorio")
	runs = filepath.Join(dir, "runs")
	script := "#!/bin/sh\necho \"$@\" >> " + runs + "\nexec sleep 30\n"
	require.NoError(t, os.WriteFile(bin, []byte(script), 0o755))
	return bin, runs
}

func startStub(t *testing.T, s *secEnv, body string, extra ...string) (*factorio.Server, *stubResponse) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("uses a /bin/sh stub as factorio binary")
	}
	bin, _ := stubBinary(t, s.Dir)
	require.NoError(t, os.WriteFile(filepath.Join(s.SavesDir, "start.zip"), []byte("x"), 0o644))
	reconfigure(t, s, append([]string{"--bin", bin}, extra...)...)
	factorio.SetFactorioServer(factorio.Server{Version: factorio.Version{1, 1, 6, 0}, BaseModVersion: "1.1.6", Settings: map[string]interface{}{}})

	rec := s.do(t, "POST", "/api/server/start", body, nil)
	server := factorio.GetFactorioServer()
	t.Cleanup(func() {
		if server.GetRunning() {
			server.Kill()
		}
		for i := 0; i < 100 && server.GetRunning(); i++ {
			time.Sleep(50 * time.Millisecond)
		}
		time.Sleep(300 * time.Millisecond) // let Run() return before the next test replaces the server
	})
	return server, &stubResponse{rec.Code, rec.Body.String()}
}

type stubResponse struct {
	Code int
	Body string
}

// Only savefile, bindip and port may be set by the client; the rest of the
// server struct (running, version, latency ...) is not writable.
func TestStartServerAcceptsOnlySavefileBindIPPort(t *testing.T) {
	s := newSecEnv(t)
	t.Cleanup(func() { resetServer(t) })
	_, runs := stubBinary(t, s.Dir)
	server, rec := startStub(t, s,
		`{"savefile":"start.zip","bindip":"127.0.0.1","port":34321,"latency":99,"fac_version":"9.9.9","base_mod_version":"evil","auto_restart":true,"port_lock":true,"restart_state":"gave_up"}`)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body)
	require.True(t, server.GetRunning())

	st := serverStatus(t, s)
	require.Equal(t, "start.zip", st["savefile"])
	require.Equal(t, "127.0.0.1", st["bindip"])
	require.EqualValues(t, 34321, st["port"])
	require.EqualValues(t, 0, st["latency"])
	require.Equal(t, "1.1.6.0", st["fac_version"])
	require.Equal(t, "1.1.6", st["base_mod_version"])
	require.Equal(t, false, st["auto_restart"])
	require.Equal(t, false, st["port_lock"])
	require.Equal(t, "", st["restart_state"])

	// the game was started with these values and the configured mods dir
	b, err := os.ReadFile(runs)
	require.NoError(t, err)
	require.Contains(t, string(b), "--bind 127.0.0.1 --port 34321")
	require.Contains(t, string(b), "--mod-directory "+s.ModsDir)
}

// ... and the bind address and port are remembered for the next start.
func TestStartServerRemembersBindAndPort(t *testing.T) {
	s := newSecEnv(t)
	t.Cleanup(func() { resetServer(t) })
	_, rec := startStub(t, s, `{"savefile":"start.zip","bindip":"127.0.0.1","port":34322}`)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body)

	require.Equal(t, "127.0.0.1", bootstrap.GetConfig().FactorioIP)
	require.Equal(t, 34322, bootstrap.GetConfig().FactorioPort)
	raw, err := os.ReadFile(filepath.Join(s.Dir, "conf.json"))
	require.NoError(t, err)
	require.Contains(t, string(raw), `"factorio_port": 34322`)
	require.Contains(t, string(raw), `"factorio_ip": "127.0.0.1"`)
}

func TestStartServerPortLockOverridesRequest(t *testing.T) {
	s := newSecEnv(t)
	t.Cleanup(func() { resetServer(t) })
	_, runs := stubBinary(t, s.Dir)
	server, rec := startStub(t, s, `{"savefile":"start.zip","bindip":"127.0.0.1","port":34999}`,
		"--game-port", "34100", "--game-port-lock", "true")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body)
	require.True(t, server.GetRunning())
	require.EqualValues(t, 34100, serverStatus(t, s)["port"])
	b, _ := os.ReadFile(runs)
	require.Contains(t, string(b), "--port 34100")
	require.False(t, strings.Contains(string(b), "34999"))
}

// Stop and Kill through the API never lead to a restart, even with auto restart on.
func TestStopAndKillDoNotRestart(t *testing.T) {
	for _, action := range []string{"stop", "kill"} {
		t.Run(action, func(t *testing.T) {
			s := newSecEnv(t)
			t.Cleanup(func() { resetServer(t) })
			_, runs := stubBinary(t, s.Dir)
			server, rec := startStub(t, s, `{"savefile":"start.zip","bindip":"127.0.0.1","port":34323}`, "--auto-restart", "true")
			require.Equal(t, http.StatusOK, rec.Code, rec.Body)
			require.True(t, server.GetRunning())

			require.Equal(t, http.StatusOK, s.do(t, "GET", "/api/server/"+action, "", nil).Code)
			for i := 0; i < 100 && server.GetRunning(); i++ {
				time.Sleep(50 * time.Millisecond)
			}
			require.False(t, server.GetRunning())
			// the first restart would come after 5 seconds
			time.Sleep(300 * time.Millisecond)
			b, _ := os.ReadFile(runs)
			require.Equal(t, 1, strings.Count(string(b), "\n"), "restarted after %s: %s", action, b)
			require.Equal(t, "", serverStatus(t, s)["restart_state"])
		})
	}
}

// A failed server init answers 503 before anything of the request is used.
func TestStartServerInitFailureIs503AndChangesNothing(t *testing.T) {
	s := newSecEnv(t)
	require.Error(t, factorio.NewFactorioServer(), "no factorio install in the test env")
	t.Cleanup(func() {
		resetServer(t)
		factorio.ResetInitErrorForTesting()
	})

	rec := s.do(t, "POST", "/api/server/start", `{"savefile":"start.zip","bindip":"127.0.0.1","port":34400}`, nil)
	require.Equal(t, http.StatusServiceUnavailable, rec.Code, rec.Body.String())
	st := serverStatus(t, s)
	require.Equal(t, "", st["savefile"])
	require.NotEqual(t, "127.0.0.1", st["bindip"])
}

// Game ports below 1024 are privileged and rejected with a clear message.
func TestStartServerRejectsInvalidGamePorts(t *testing.T) {
	s := newSecEnv(t)
	t.Cleanup(func() { resetServer(t) })
	for _, port := range []string{"0", "80", "1023", "65536"} {
		rec := s.do(t, "POST", "/api/server/start", `{"savefile":"Load Latest","bindip":"127.0.0.1","port":`+port+`}`, nil)
		require.Equal(t, http.StatusBadRequest, rec.Code, "port %s: %s", port, rec.Body.String())
		require.Contains(t, rec.Body.String(), "between 1024 and 65535", "port %s", port)
	}
	require.Equal(t, "", serverStatus(t, s)["savefile"])
}

func TestStartServerAcceptsValidGamePorts(t *testing.T) {
	for _, port := range []int{1024, 34197, 65535} {
		t.Run(strconv.Itoa(port), func(t *testing.T) {
			s := newSecEnv(t)
			t.Cleanup(func() { resetServer(t) })
			server, rec := startStub(t, s, fmt.Sprintf(`{"savefile":"start.zip","bindip":"127.0.0.1","port":%d}`, port))
			require.Equal(t, http.StatusOK, rec.Code, rec.Body)
			require.True(t, server.GetRunning())
			require.EqualValues(t, port, serverStatus(t, s)["port"])
		})
	}
}
