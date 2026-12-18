package api

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/OpenFactorioServerManager/factorio-server-manager/factorio"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func zipOf(t *testing.T, name string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, err := zw.Create(name + "/info.json")
	require.NoError(t, err)
	w.Write([]byte(`{"name":"` + name + `","version":"2.0.0","title":"t","author":"a","factorio_version":"1.1"}`))
	require.NoError(t, zw.Close())
	return buf.Bytes()
}

// portal starts a fake TLS mod portal and points the download code at it.
func portal(t *testing.T, h http.HandlerFunc) {
	t.Helper()
	srv := httptest.NewTLSServer(h)
	u, _ := url.Parse(srv.URL)
	restore := factorio.UseModPortalForTesting(u.Host)
	t.Cleanup(func() { restore(); srv.Close() })
}

// inDir runs the test with the working directory in the test env (credentials
// are cwd relative) and valid portal credentials saved.
func (s *secEnv) withCredentials(t *testing.T) {
	t.Helper()
	t.Chdir(s.Dir)
	require.NoError(t, (&factorio.Credentials{Username: "user", Userkey: "key"}).Save())
}

type updateResult struct {
	Name    string `json:"modName"`
	Success bool   `json:"success"`
	Error   string `json:"error"`
}

func modListState(t *testing.T, dir string) map[string]bool {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, "mod-list.json"))
	require.NoError(t, err)
	var l struct {
		Mods []struct {
			Name    string `json:"name"`
			Enabled bool   `json:"enabled"`
		} `json:"mods"`
	}
	require.NoError(t, json.Unmarshal(data, &l), "mod-list.json must stay valid JSON")
	out := map[string]bool{}
	for _, m := range l.Mods {
		out[m.Name] = m.Enabled
	}
	return out
}

func TestModUpdateAllHandler(t *testing.T) {
	const id = "/5fc1aca2bfe1b005c6943bf1"
	body := `[
	  {"modName":"a","downloadUrl":"/download/a` + id + `","fileName":"a_2.0.0.zip"},
	  {"modName":"broken","downloadUrl":"/download/broken` + id + `","fileName":"broken_2.0.0.zip"},
	  {"modName":"c","downloadUrl":"/download/c` + id + `","fileName":"c_2.0.0.zip"},
	  {"modName":"evil","downloadUrl":"/download/evil` + id + `","fileName":"../evil.zip"}
	]`

	t.Run("auth required", func(t *testing.T) {
		s := newSecEnv(t)
		rec := s.doReader(t, "POST", "/api/mods/update/all", strings.NewReader(body), nil, false)
		assert.Equal(t, http.StatusUnauthorized, rec.Code)
	})

	t.Run("bad body", func(t *testing.T) {
		s := newSecEnv(t)
		assert.Equal(t, http.StatusBadRequest, s.do(t, "POST", "/api/mods/update/all", `{"not":"a list"}`, nil).Code)
		assert.Equal(t, http.StatusBadRequest, s.do(t, "POST", "/api/mods/update/all", `[`, nil).Code)
	})

	t.Run("empty list", func(t *testing.T) {
		s := newSecEnv(t)
		rec := s.do(t, "POST", "/api/mods/update/all", `[]`, nil)
		assert.Equal(t, http.StatusOK, rec.Code)
		assert.JSONEq(t, `[]`, rec.Body.String())
	})

	t.Run("sequential with per-mod results", func(t *testing.T) {
		s := newSecEnv(t)
		s.withCredentials(t)

		var inFlight, maxInFlight int32
		var order []string
		var mu sync.Mutex
		portal(t, func(w http.ResponseWriter, r *http.Request) {
			n := atomic.AddInt32(&inFlight, 1)
			for {
				m := atomic.LoadInt32(&maxInFlight)
				if n <= m || atomic.CompareAndSwapInt32(&maxInFlight, m, n) {
					break
				}
			}
			defer atomic.AddInt32(&inFlight, -1)
			time.Sleep(30 * time.Millisecond) // widen the window for overlapping requests
			name := strings.Split(r.URL.Path, "/")[2]
			mu.Lock()
			order = append(order, name)
			mu.Unlock()
			if name == "broken" {
				http.Error(w, "nope", http.StatusInternalServerError)
				return
			}
			w.Write(zipOf(t, name))
		})

		// "a" is installed and was disabled by the user
		require.NoError(t, os.WriteFile(filepath.Join(s.ModsDir, "a_1.0.0.zip"), zipOf(t, "a"), 0o644))
		require.NoError(t, os.WriteFile(filepath.Join(s.ModsDir, "mod-list.json"),
			[]byte(`{"mods":[{"name":"base","enabled":true},{"name":"a","enabled":false}]}`), 0o644))

		rec := s.do(t, "POST", "/api/mods/update/all", body, nil)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())

		var results []updateResult
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &results))
		require.Len(t, results, 4)
		assert.Equal(t, []string{"a", "broken", "c"}, order, "requests must run in order, rejected names never reach the portal")
		assert.EqualValues(t, 1, atomic.LoadInt32(&maxInFlight), "downloads must not overlap")

		assert.Equal(t, updateResult{Name: "a", Success: true}, results[0])
		assert.Equal(t, "broken", results[1].Name)
		assert.False(t, results[1].Success)
		assert.NotEmpty(t, results[1].Error)
		assert.Equal(t, updateResult{Name: "c", Success: true}, results[2])
		assert.False(t, results[3].Success, "path traversal in file name")
		assert.NotEmpty(t, results[3].Error)

		state := modListState(t, s.ModsDir)
		assert.Equal(t, map[string]bool{"base": true, "a": false, "c": true}, state,
			"partial failure keeps mod-list.json consistent and a disabled mod stays disabled")

		var files []string
		entries, _ := os.ReadDir(s.ModsDir)
		for _, e := range entries {
			files = append(files, e.Name())
		}
		sort.Strings(files)
		assert.Equal(t, "a_2.0.0.zip,c_2.0.0.zip,mod-list.json", strings.Join(files, ","))
		_, err := os.Stat(filepath.Join(filepath.Dir(s.ModsDir), "evil.zip"))
		assert.Error(t, err)
	})
}

func readZipNames(t *testing.T, data []byte) []string {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	require.NoError(t, err)
	var names []string
	for _, f := range zr.File {
		names = append(names, f.Name)
	}
	sort.Strings(names)
	return names
}

func TestDownloadHandlersHideInternalFiles(t *testing.T) {
	s := newSecEnv(t)
	for _, dir := range []string{s.ModsDir, filepath.Join(s.ModPackDir, "p")} {
		require.NoError(t, os.MkdirAll(filepath.Join(dir, ".modpack-load-1"), 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(dir, ".modpack-load-1", "staged.zip"), []byte("x"), 0o644))
		require.NoError(t, os.WriteFile(filepath.Join(dir, ".mod-list-123.tmp"), []byte("x"), 0o644))
		require.NoError(t, os.WriteFile(filepath.Join(dir, "good_1.0.0.zip"), zipOf(t, "good"), 0o644))
	}

	rec := s.do(t, "GET", "/api/mods/download", "", nil)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, []string{"good_1.0.0.zip"}, readZipNames(t, rec.Body.Bytes()))

	rec = s.do(t, "GET", "/api/mods/packs/p/download", "", nil)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, []string{"good_1.0.0.zip", "mod-list.json"}, readZipNames(t, rec.Body.Bytes()))
}

func TestDownloadWalkErrorsDoNotPanic(t *testing.T) {
	if os.Geteuid() == 0 || runtime.GOOS == "windows" {
		t.Skip("file permissions are not enforced here")
	}
	s := newSecEnv(t)
	locked := filepath.Join(s.ModsDir, "locked")
	require.NoError(t, os.MkdirAll(locked, 0o755))
	require.NoError(t, os.Chmod(locked, 0))
	t.Cleanup(func() { os.Chmod(locked, 0o755) })

	// used to dereference the nil FileInfo of the failed entry: now a clean error
	rec := s.do(t, "GET", "/api/mods/download", "", nil)
	assert.NotEqual(t, http.StatusOK, rec.Code)

	// the listing skips the unreadable dir and still answers
	rec = s.do(t, "GET", "/api/mods/list", "", nil)
	assert.Equal(t, http.StatusOK, rec.Code)
}

func TestInvalidZipsDoNotBreakModListEndpoint(t *testing.T) {
	s := newSecEnv(t)
	data, err := os.ReadFile("../factorio_testfiles/invalid_mod.zip")
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(s.ModsDir, "invalid_mod.zip"), data, 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(s.ModsDir, "garbage.zip"), []byte("nope"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(s.ModsDir, "good_1.0.0.zip"), zipOf(t, "good"), 0o644))
	rec := s.do(t, "GET", "/api/mods/list", "", nil)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var mods []struct{ Name string }
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &mods))
	require.Len(t, mods, 1)
	assert.Equal(t, "good", mods[0].Name)
}

func TestDeleteAllAndLoadModPackHandlers(t *testing.T) {
	s := newSecEnv(t)
	require.NoError(t, os.WriteFile(filepath.Join(s.ModsDir, "old_1.0.0.zip"), zipOf(t, "old"), 0o644))
	before, err := os.Stat(s.ModsDir)
	require.NoError(t, err)

	rec := s.do(t, "POST", "/api/mods/delete/all", "", nil)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	entries, _ := os.ReadDir(s.ModsDir)
	assert.Empty(t, entries)
	after, err := os.Stat(s.ModsDir)
	require.NoError(t, err)
	assert.True(t, os.SameFile(before, after), "mods dir itself must be kept (it may be a mount)")

	pack := filepath.Join(s.ModPackDir, "p")
	require.NoError(t, os.MkdirAll(pack, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(pack, "new_1.0.0.zip"), zipOf(t, "new"), 0o644))
	rec = s.do(t, "POST", "/api/mods/packs/p/load", "", nil)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	names := []string{}
	entries, _ = os.ReadDir(s.ModsDir)
	for _, e := range entries {
		names = append(names, e.Name())
	}
	sort.Strings(names)
	assert.Equal(t, []string{"mod-list.json", "new_1.0.0.zip"}, names)
}

// ---- failed server init

func TestFailedServerInit(t *testing.T) {
	s := newSecEnv(t)
	require.Error(t, factorio.NewFactorioServer(), "no factorio install in the test env")
	t.Cleanup(func() {
		factorio.SetFactorioServer(factorio.Server{Version: factorio.Version{1, 1, 6, 0}, BaseModVersion: "1.1.6"})
		factorio.ResetInitErrorForTesting()
	})

	rec := s.do(t, "POST", "/api/server/start", `{"savefile":"Load Latest"}`, nil)
	assert.Equal(t, http.StatusServiceUnavailable, rec.Code)
	assert.Contains(t, rec.Body.String(), "initialization failed")

	// the web UI is still served
	appDir := filepath.Join(t.TempDir(), "app")
	require.NoError(t, os.MkdirAll(appDir, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(appDir, "index.html"), []byte("<html>ui</html>"), 0o644))
	t.Chdir(filepath.Dir(appDir))
	rec = s.doReader(t, "GET", "/", nil, nil, false)
	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), "ui")

	// api handlers touching the server settings do not crash on the placeholder
	rec = s.do(t, "GET", "/api/server/status", "", nil)
	assert.Less(t, rec.Code, 500)
}
